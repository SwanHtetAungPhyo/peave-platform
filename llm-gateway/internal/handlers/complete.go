package handlers

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"math"
	"time"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/connector"
)

// ModelTimeout is the longest a model may take to answer. It must stay below idempotency.DefaultLockTTL, or a retry could
// start a second model call while the first is still running.
const ModelTimeout = 2 * time.Minute

var errNoModel = errors.New("no model provider is configured")

// complete calls the model and waits for the whole answer.
func (h *Handler) complete(ctx context.Context, req *api.ChatCompletionRequest) (api.ChatCompletionResponse, error) {
	if h.Model == nil {
		return api.ChatCompletionResponse{}, errNoModel
	}
	ctx, cancel := context.WithTimeout(ctx, ModelTimeout)
	defer cancel()
	res, err := connector.Collect(h.Model.Stream(ctx, connectorRequest(req)))
	if err != nil {
		return api.ChatCompletionResponse{}, err
	}

	body := api.ChatCompletionResponse{
		Id:      "chatcmpl_" + rand.Text(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   cmp.Or(res.Model, req.Model),
		Choices: []api.ChatCompletionChoice{{
			FinishReason: api.ChatCompletionChoiceFinishReason(res.Finish),
			Message:      api.ChatMessage{Role: api.Assistant, Content: res.Text},
		}},
	}
	body.Usage = apiUsage(res.Usage)
	return body, nil
}

func apiUsage(u *connector.Usage) *api.Usage {
	if u == nil {
		return nil
	}
	return &api.Usage{
		PromptTokens:     int(u.PromptTokens),
		CompletionTokens: int(u.CompleteToken),
		TotalTokens:      int(u.PromptTokens + u.CompleteToken),
	}
}

func connectorRequest(req *api.ChatCompletionRequest) connector.Request {
	out := connector.Request{Model: req.Model}
	if req.Temperature != nil {
		t := float64(*req.Temperature)
		out.Temperature = &t
	}
	if req.Effort != nil {
		out.Effort = connector.Effort(*req.Effort)
	}
	for _, m := range req.Messages {
		out.Message = append(out.Message, connector.Message{Role: connector.Role(m.Role), Text: m.Content})
	}
	return out
}

// modelError maps a failed model call to an API response. Provider details are
// logged and never sent to the caller.
func modelError(err error, traceID string) (api.CreateChatCompletionResponseObject, error) {
	if errors.Is(err, context.Canceled) {
		return nil, err // the client has gone
	}
	var ce *connector.Error
	if !errors.As(err, &ce) {
		ce = &connector.Error{Kind: connector.Unavailable, Err: err}
	}
	log.Warn().AnErr("cause", ce.Err).Str("kind", string(ce.Kind)).Str("trace_id", traceID).Msg("model call failed")

	switch ce.Kind {
	case connector.RateLimited:
		resp := api.CreateChatCompletion429JSONResponse{}
		resp.Body = apiError(traceID, "rate_limit_error", "provider_rate_limited", "The model provider is rate limiting requests")
		if ce.RetryAfter > 0 {
			secs := int(math.Ceil(ce.RetryAfter.Seconds()))
			resp.Headers.RetryAfter = &secs
		}
		return resp, nil
	case connector.ContextTooLong:
		return badRequest(traceID, "context_length_exceeded", "The messages are too long for this model"), nil
	case connector.UnknownModel:
		return badRequest(traceID, "model_not_found", "This model does not exist or is not configured"), nil
	case connector.NoEffort:
		return badRequest(traceID, "effort_unsupported", "This model does not support effort"), nil
	case connector.InvalidRequest:
		return badRequest(traceID, "provider_rejected_request", "The model provider rejected the request. Check the model name and messages"), nil
	}
	resp := api.CreateChatCompletion502JSONResponse{}
	resp.Error = apiError(traceID, "upstream_error", "provider_unavailable", "The model provider could not answer").Error
	return resp, nil
}

func badRequest(traceID, code, message string) api.CreateChatCompletion400JSONResponse {
	resp := api.CreateChatCompletion400JSONResponse{}
	resp.Error = apiError(traceID, "invalid_request_error", code, message).Error
	return resp
}
