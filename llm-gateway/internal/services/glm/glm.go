// Package glm connects the gateway to Z.ai's GLM chat API.
package glm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"peave.ai.llm.gateway/internal/services/connector"
)

const (
	DefaultBaseURL = "https://api.z.ai/api/paas/v4"

	maxEventBytes = 4 << 20
	maxErrorBytes = 64 << 10
)

var _ connector.Connector = (*Connector)(nil)

// Connector is safe for concurrent use.
type Connector struct {
	client      *http.Client
	url, apiKey string
}

func New(client *http.Client, baseURL, apiKey string) *Connector {
	return &Connector{client: client, url: strings.TrimRight(baseURL, "/") + "/chat/completions", apiKey: apiKey}
}

type (
	message struct {
		Role    connector.Role `json:"role"`
		Content string         `json:"content"`
	}
	request struct {
		Model       string    `json:"model"`
		Messages    []message `json:"messages"`
		Stream      bool      `json:"stream"`
		MaxTokens   int       `json:"max_tokens,omitempty"`
		Temperature *float64  `json:"temperature,omitempty"`
		Effort      string    `json:"reasoning_effort,omitempty"`
	}
	// chunk leaves out reasoning_content, the model's thinking.
	chunk struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
		Error *apiError `json:"error"`
	}
	apiError struct {
		Code    json.RawMessage `json:"code"` // documented as a string
		Message string          `json:"message"`
	}
)

func (e *apiError) code() string { return strings.Trim(string(e.Code), `"`) }
func (e *apiError) Error() string {
	return fmt.Sprintf("glm: code %s: %s", e.code(), e.Message)
}

func (c *Connector) Stream(ctx context.Context, req connector.Request) iter.Seq2[connector.Event, error] {
	return func(yield func(connector.Event, error) bool) {
		err := c.stream(ctx, req, func(ev connector.Event) bool { return yield(ev, nil) })
		switch {
		case err == nil || errors.Is(err, errStopped):
		case ctx.Err() != nil:
			yield(connector.Event{}, ctx.Err())
		default:
			yield(connector.Event{}, err)
		}
	}
}

var errStopped = errors.New("glm: caller stopped reading")

func (c *Connector) stream(ctx context.Context, req connector.Request, emit func(connector.Event) bool) error {
	if req.Effort != "" && !hasEffort(req.Model) {
		return &connector.Error{Kind: connector.NoEffort, Err: fmt.Errorf("glm: %s has no effort levels", req.Model)}
	}
	body, err := translate(req)
	if err != nil {
		return &connector.Error{Kind: connector.InvalidRequest, Err: err}
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return &connector.Error{Kind: connector.Unavailable, Err: err}
	}
	hr.Header.Set("Authorization", "Bearer "+c.apiKey)
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept-Language", "en-US,en")
	resp, err := c.client.Do(hr)
	if err != nil {
		return &connector.Error{Kind: connector.Unavailable, Err: err}
	}
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {

		}
	}(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return finishIfFiltered(readError(resp), emit)
	}

	// Usage can arrive with or after the finish reason, so the last event waits
	// until the provider's stream ends.
	var last connector.Event
	answered := false
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, maxEventBytes)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		if !ok {
			continue
		}
		if data = strings.TrimSpace(data); data == "[DONE]" {
			break
		}
		var ch chunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			return &connector.Error{Kind: connector.Unavailable, Err: fmt.Errorf("glm: unreadable event: %w", err)}
		}
		if ch.Error != nil {
			return finishIfFiltered(classify(0, ch.Error), emit)
		}
		if u := ch.Usage; u != nil {
			last.Usage = &connector.Usage{PromptTokens: u.PromptTokens, CompleteToken: u.CompletionTokens}
		}
		if len(ch.Choices) == 0 {
			continue
		}
		choice := ch.Choices[0]
		if text := choice.Delta.Content; text != "" {
			answered = true
			if !emit(connector.Event{Text: text}) {
				return errStopped
			}
		}
		if choice.FinishReason != "" {
			if last.Finish, err = finish(choice.FinishReason, answered); err != nil {
				return err
			}
		}
	}
	if err := lines.Err(); err != nil {
		return &connector.Error{Kind: connector.Unavailable, Err: err}
	}
	if last.Finish == "" {
		return connector.ErrIncomplete
	}
	emit(last)
	return nil
}

// translate rejects what this connector cannot express. It never drops it.
func translate(req connector.Request) ([]byte, error) {
	if len(req.Tools) > 0 {
		return nil, errors.New("glm: tools are not supported yet")
	}
	if len(req.OutPutSchema) > 0 {
		return nil, errors.New("glm: output schemas are not supported yet")
	}
	if req.MaxToken < 0 {
		return nil, fmt.Errorf("glm: max tokens %d is out of range", req.MaxToken)
	}
	if len(req.Message) == 0 {
		return nil, errors.New("glm: at least one message is required")
	}
	out := request{Model: req.Model, Stream: true, MaxTokens: req.MaxToken, Temperature: req.Temperature}
	switch req.Effort {
	case "", connector.EffortLow, connector.EffortHigh, connector.EffortMax:
		out.Effort = string(req.Effort)
	case connector.EffortMedium:
		out.Effort = string(connector.EffortHigh) // GLM has no level between low and high
	default:
		return nil, fmt.Errorf("glm: unknown effort %q", req.Effort)
	}
	for i, m := range req.Message {
		if len(m.ToolCalls) > 0 {
			return nil, fmt.Errorf("glm: message %d: tool calls are not supported yet", i)
		}
		switch m.Role {
		case connector.System, connector.User, connector.Assistant:
			out.Messages = append(out.Messages, message{Role: m.Role, Content: m.Text})
		default:
			return nil, fmt.Errorf("glm: message %d: role %q is not supported", i, m.Role)
		}
	}
	return json.Marshal(out)
}

// older matches the models before GLM-5.2, the first with effort levels.
// See https://docs.z.ai/api-reference/llm/chat-completion
var older = regexp.MustCompile(`^glm-([1-4](\D|$)|5(\.[01])?([^.\d]|$))`)

func hasEffort(model string) bool { return !older.MatchString(model) }

func finish(reason string, answered bool) (connector.Finish, error) {
	switch reason {
	case "stop":
		return connector.Stop, nil
	case "length":
		return connector.Length, nil
	case "sensitive":
		return connector.Filtered, nil
	case "model_context_window_exceeded":
		if answered {
			return connector.Length, nil
		}
		return "", &connector.Error{Kind: connector.ContextTooLong, Err: errors.New("glm: context window exceeded")}
	default: // including network_error
		return "", &connector.Error{Kind: connector.Unavailable, Err: fmt.Errorf("glm: finish reason %q", reason)}
	}
}

func readError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
	var body struct {
		Error *apiError `json:"error"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Error == nil {
		body.Error = &apiError{Message: http.StatusText(resp.StatusCode)}
	}
	err := classify(resp.StatusCode, body.Error)
	if secs, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil && secs > 0 && err.Kind == connector.RateLimited {
		err.RetryAfter = time.Duration(secs) * time.Second
	}
	return err
}

const codeUnsafe = "1301"

// classify turns a provider failure into one the gateway can act on. The status
// is 0 for an error inside a stream. Codes: https://docs.z.ai/api-reference/api-code
func classify(status int, e *apiError) *connector.Error {
	out := &connector.Error{Kind: connector.Unavailable, Err: e}
	switch e.code() {
	case "1261":
		out.Kind = connector.ContextTooLong
		return out
	case "1113", "1309", "1311", "1313", "1314", "1315":
		// Sent as 429, but the account or key needs fixing, so waiting won't help.
		out.Kind = connector.Unauthorized
		return out
	case "1302":
		out.Kind = connector.RateLimited
		return out
	case "1305": // overloaded
		return out
	}
	switch {
	case status == 429:
		out.Kind = connector.RateLimited
	case status == 401, status == 403:
		out.Kind = connector.Unauthorized
	case status >= 400 && status < 500 && status != 408:
		out.Kind = connector.InvalidRequest
	}
	return out
}

// finishIfFiltered reports a prompt blocked by GLM's safety check as a filtered
// answer, as the other connectors do.
func finishIfFiltered(err error, emit func(connector.Event) bool) error {
	var e *apiError
	if errors.As(err, &e) && e.code() == codeUnsafe {
		emit(connector.Event{Finish: connector.Filtered})
		return nil
	}
	return err
}
