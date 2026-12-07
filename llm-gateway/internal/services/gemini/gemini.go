package gemini

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"strings"
	"time"

	"google.golang.org/genai"
	"peave.ai.llm.gateway/internal/services/connector"
)

var _ connector.Connector = (*Connector)(nil)

type Connector struct {
	client *genai.Client
}

func New(client *genai.Client) *Connector { return &Connector{client: client} }

func (c *Connector) Stream(ctx context.Context, req connector.Request) iter.Seq2[connector.Event, error] {
	return func(yield func(connector.Event, error) bool) {
		contents, cfg, err := translate(req)
		if err != nil {
			yield(connector.Event{}, &connector.Error{Kind: connector.InvalidRequest, Err: err})
			return
		}

		// Usage can arrive with or after the finish reason, so the last event
		// waits until the provider's stream ends.
		var last connector.Event
		for chunk, err := range c.client.Models.GenerateContentStream(ctx, req.Model, contents, cfg) {
			if err != nil {
				yield(connector.Event{}, classify(ctx, err))
				return
			}
			if u := chunk.UsageMetadata; u != nil {
				last.Usage = &connector.Usage{
					PromptTokens: int64(u.PromptTokenCount),
					// Thinking is billed as output.
					CompleteToken: int64(u.CandidatesTokenCount) + int64(u.ThoughtsTokenCount),
				}
			}
			if f := chunk.PromptFeedback; f != nil && f.BlockReason != "" {
				last.Finish = connector.Filtered
			}
			if len(chunk.Candidates) == 0 {
				continue
			}
			candidate := chunk.Candidates[0]
			if text := visibleText(candidate.Content); text != "" {
				if !yield(connector.Event{Text: text}, nil) {
					return
				}
			}
			if candidate.FinishReason != "" {
				if last.Finish, err = finish(candidate.FinishReason); err != nil {
					yield(connector.Event{}, &connector.Error{Kind: connector.Unavailable, Err: err})
					return
				}
			}
		}
		if err := ctx.Err(); err != nil {
			yield(connector.Event{}, err)
			return
		}
		if last.Finish == "" {
			yield(connector.Event{}, connector.ErrIncomplete)
			return
		}
		yield(last, nil)
	}
}
func translate(req connector.Request) ([]*genai.Content, *genai.GenerateContentConfig, error) {
	if len(req.Tools) > 0 {
		return nil, nil, errors.New("gemini: tools are not supported yet")
	}
	if len(req.OutPutSchema) > 0 {
		return nil, nil, errors.New("gemini: output schemas are not supported yet")
	}
	if req.MaxToken < 0 || req.MaxToken > math.MaxInt32 {
		return nil, nil, fmt.Errorf("gemini: max token %d is out of range", req.MaxToken)
	}
	cfg := &genai.GenerateContentConfig{
		MaxOutputTokens: int32(req.MaxToken),
		HTTPOptions: &genai.HTTPOptions{
			RetryOptions: &genai.HTTPRetryOptions{
				Attempts: genai.Ptr[int32](1),
			},
		},
	}
	if req.Temperature != nil {
		cfg.Temperature = genai.Ptr(float32(*req.Temperature))
	}
	if req.Effort != "" {
		level, err := thinkingLevel(req.Model, req.Effort)
		if err != nil {
			return nil, nil, err
		}
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: level}
	}
	var system []*genai.Part
	var contents []*genai.Content
	for i, m := range req.Message {
		if len(m.ToolCalls) > 0 {
			return nil, nil, fmt.Errorf("gemini: message %d: tool calls are not supported yet", i)
		}
		switch m.Role {
		case connector.System:
			system = append(system, genai.NewPartFromText(m.Text))
		case connector.User:
			contents = append(contents, genai.NewContentFromText(m.Text, genai.RoleUser))
		case connector.Assistant:
			contents = append(contents, genai.NewContentFromText(m.Text, genai.RoleModel))
		default:
			return nil, nil, fmt.Errorf("gemini: message %d: role %q is not supported", i, m.Role)
		}
	}
	if len(contents) == 0 {
		return nil, nil, errors.New("gemini: at least one user or assistant message is required")
	}
	if len(system) > 0 {
		cfg.SystemInstruction = &genai.Content{Parts: system}
	}
	return contents, cfg, nil
}

// thinkingLevel uses the levels in https://aistudio.google.com/docs/thinking
func thinkingLevel(model string, e connector.Effort) (genai.ThinkingLevel, error) {
	switch e {
	case connector.EffortLow:
		return genai.ThinkingLevelLow, nil
	case connector.EffortMedium:
		return genai.ThinkingLevelMedium, nil
	case connector.EffortHigh:
		return genai.ThinkingLevelHigh, nil
	case connector.EffortMax:
		if strings.HasPrefix(model, "gemini-4-neon") || strings.HasPrefix(model, "gemini-4-hydrogen") {
			return genai.ThinkingLevelXhigh, nil
		}
		return genai.ThinkingLevelHigh, nil
	}
	return "", fmt.Errorf("gemini: unknown effort %q", e)
}

func visibleText(c *genai.Content) string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range c.Parts {
		if p != nil && !p.Thought {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}
func finish(r genai.FinishReason) (connector.Finish, error) {
	switch r {
	case genai.FinishReasonStop:
		return connector.Stop, nil
	case genai.FinishReasonMaxTokens:
		return connector.Length, nil
	case genai.FinishReasonSafety, genai.FinishReasonRecitation, genai.FinishReasonBlocklist,
		genai.FinishReasonProhibitedContent, genai.FinishReasonSPII, genai.FinishReasonModelArmor:
		return connector.Filtered, nil
	default:
		return "", fmt.Errorf("gemini: unexpected finish reason %q", r)
	}
}
func classify(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	out := &connector.Error{Kind: connector.Unavailable, Err: err}
	var api genai.APIError
	if !errors.As(err, &api) {
		return out
	}
	switch {
	case api.Code == 429:
		out.Kind, out.RetryAfter = connector.RateLimited, retryAfter(api)
	case api.Code == 401, api.Code == 403, hasDetail(api, "reason", "API_KEY_INVALID"):
		out.Kind = connector.Unauthorized
	case api.Code == 400 && strings.Contains(api.Message, "token count") && strings.Contains(api.Message, "exceeds"):
		out.Kind = connector.ContextTooLong
	case api.Code >= 400 && api.Code < 500 && api.Code != 408:
		out.Kind = connector.InvalidRequest
	}
	return out
}
func hasDetail(e genai.APIError, key, want string) bool {
	for _, d := range e.Details {
		if d[key] == want {
			return true
		}
	}
	return false
}
func retryAfter(e genai.APIError) time.Duration {
	for _, d := range e.Details {
		if s, ok := d["retryDelay"].(string); ok {
			if wait, err := time.ParseDuration(s); err == nil && wait > 0 {
				return wait
			}
		}
	}
	return 0
}
