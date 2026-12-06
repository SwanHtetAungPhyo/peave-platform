package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/connector"
	"peave.ai.llm.gateway/internal/services/guardrail"
	"peave.ai.llm.gateway/internal/services/idempotency"
	"peave.ai.llm.gateway/internal/services/prompt_judge"
	"peave.ai.llm.gateway/internal/services/router"
)

const (
	judgeTokenThreshold = 512
	teamCtxKey          = "team"
)

var _ api.StrictServerInterface = (*Handler)(nil)

type Handler struct {
	Guard  *guardrail.Guards
	Judge  *prompt_judge.Judge
	Idem   *idempotency.Store
	Cache  ResponseCache
	Router *router.Router
	Model  connector.Connector
}

// New builds the handler. A nil cache disables semantic caching, and a nil
// router disables the "auto" model. Without a model connector, requests that
// need a model fail with 502.
func New(g *guardrail.Guards, j *prompt_judge.Judge, idem *idempotency.Store, cache ResponseCache, rt *router.Router, model connector.Connector) *Handler {
	return &Handler{
		Guard:  g,
		Judge:  j,
		Idem:   idem,
		Cache:  cache,
		Router: rt,
		Model:  model,
	}
}

func (h *Handler) CreateChatCompletion(ctx context.Context, req api.CreateChatCompletionRequestObject) (api.CreateChatCompletionResponseObject, error) {
	traceID := ""
	if req.Params.XTraceId != nil {
		traceID = *req.Params.XTraceId
	}
	streaming := req.Body.Stream != nil && *req.Body.Stream
	if streaming && req.Params.IdempotencyKey != nil {
		return badRequest(traceID, "idempotency_stream_unsupported", "Idempotency-Key cannot be used with stream"), nil
	}
	if h.Idem == nil || req.Params.IdempotencyKey == nil {
		return h.createChatCompletion(ctx, req, traceID)
	}

	key := *req.Params.IdempotencyKey
	team, _ := ctx.Value(teamCtxKey).(string)
	logger := log.With().Str("trace_id", traceID).Str("team", team).Logger()

	fp, err := idempotency.Fingerprint(req.Body)
	if err != nil {
		return nil, err
	}
	res, err := h.Idem.Begin(ctx, team, key, fp)
	if err != nil {
		logger.Warn().Err(err).Msg("idempotency store unavailable, processing without it")
		return h.createChatCompletion(ctx, req, traceID)
	}

	switch res.State {
	case idempotency.InProgress:
		logger.Info().Msg("idempotency key in progress")
		resp := api.CreateChatCompletion409JSONResponse{}
		resp.Error = apiError(traceID, "conflict", "idempotency_in_progress", "A request with this Idempotency-Key is still being processed").Error
		return resp, nil
	case idempotency.Mismatch:
		logger.Info().Msg("idempotency key reused with different body")
		resp := api.CreateChatCompletion422JSONResponse{}
		resp.Error = apiError(traceID, "invalid_request_error", "idempotency_key_reused", "This Idempotency-Key was already used with a different request body").Error
		return resp, nil
	case idempotency.Replay:
		var body api.ChatCompletionResponse
		if err := json.Unmarshal(res.Response, &body); err != nil {
			return nil, fmt.Errorf("decode stored idempotent response: %w", err)
		}
		logger.Info().Str("completion_id", body.Id).Msg("idempotent response replayed")
		replayed := true
		return api.CreateChatCompletion200JSONResponse{
			Headers: api.CreateChatCompletion200ResponseHeaders{XTraceId: &traceID, IdempotentReplayed: &replayed},
			Body:    body,
		}, nil
	default:
		//panic("unhandled default case")
	}

	resp, err := h.createChatCompletion(ctx, req, traceID)
	bg := context.WithoutCancel(ctx)
	ok, isOK := resp.(api.CreateChatCompletion200JSONResponse)
	if err != nil || !isOK {
		if rerr := h.Idem.Release(bg, team, key); rerr != nil {
			logger.Warn().Err(rerr).Msg("idempotency release failed")
		}
		return resp, err
	}
	body, merr := json.Marshal(ok.Body)
	if merr == nil {
		merr = h.Idem.Complete(bg, team, key, fp, body)
	}
	if merr != nil {
		logger.Warn().Err(merr).Msg("idempotency store failed")
	}
	return resp, nil
}

func (h *Handler) createChatCompletion(ctx context.Context, req api.CreateChatCompletionRequestObject, traceID string) (api.CreateChatCompletionResponseObject, error) {
	for _, msg := range req.Body.Messages {
		if h.Guard.Check(msg.Content) {
			return injectionDetected(traceID), nil
		}
		if h.Judge == nil || estimateTokens(msg.Content) <= judgeTokenThreshold {
			continue
		}
		verdict, err := h.Judge.Classify(ctx, msg.Content)
		if err != nil {
			log.Warn().Err(err).Str("trace_id", traceID).Msg("prompt judge failed")
			continue
		}
		if verdict.Malicious {
			log.Info().Str("trace_id", traceID).Str("category", verdict.Category).Float64("confidence", verdict.Confidence).Msg("prompt judge blocked request")
			return injectionDetected(traceID), nil
		}
	}

	resolved := h.resolveModel(ctx, req.Body, traceID)
	if resolved.Stream != nil && *resolved.Stream {
		return streamResponse{ctx: ctx, model: h.Model, req: resolved, traceID: traceID}, nil
	}
	body, err := h.cachedCompletion(ctx, resolved, traceID)
	if err != nil {
		return modelError(err, traceID)
	}
	return api.CreateChatCompletion200JSONResponse{
		Headers: api.CreateChatCompletion200ResponseHeaders{XTraceId: &traceID},
		Body:    body,
	}, nil
}

func estimateTokens(s string) int {
	return (utf8.RuneCountInString(s) + 3) / 4
}

func injectionDetected(traceID string) api.CreateChatCompletion400JSONResponse {
	resp := api.CreateChatCompletion400JSONResponse{}
	resp.Error = apiError(traceID, "invalid_request_error", "prompt_injection", "Prompt injection detected").Error
	return resp
}

func apiError(traceID, errType, code, message string) api.Error {
	var e api.Error
	e.Error.Type = errType
	e.Error.Code = &code
	e.Error.Message = message
	e.Error.TraceId = &traceID
	return e
}
