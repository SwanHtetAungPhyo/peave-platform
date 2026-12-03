package handlers

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/guardrail"
	"peave.ai.llm.gateway/internal/services/prompt_judge"
)

const judgeTokenThreshold = 512

var _ api.StrictServerInterface = (*Handler)(nil)

type Handler struct {
	Guard *guardrail.Guards
	Judge *prompt_judge.Judge
}

func New(g *guardrail.Guards, j *prompt_judge.Judge) *Handler {
	return &Handler{
		Guard: g,
		Judge: j,
	}
}

func (h *Handler) CreateChatCompletion(ctx context.Context, req api.CreateChatCompletionRequestObject) (api.CreateChatCompletionResponseObject, error) {
	traceID := ""
	if req.Params.XTraceId != nil {
		traceID = *req.Params.XTraceId
	}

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

	last := req.Body.Messages[len(req.Body.Messages)-1]

	return api.CreateChatCompletion200JSONResponse{
		Headers: api.CreateChatCompletion200ResponseHeaders{XTraceId: &traceID},
		Body: api.ChatCompletionResponse{
			Id:      "chatcmpl_placeholder",
			Object:  "chat.completion",
			Created: time.Now().Unix(),
			Model:   req.Body.Model,
			Choices: []api.ChatCompletionChoice{{
				Index:        0,
				FinishReason: "stop",
				Message: api.ChatMessage{
					Role:    "assistant",
					Content: "placeholder: " + last.Content,
				},
			}},
		},
	}, nil
}

func estimateTokens(s string) int {
	return (utf8.RuneCountInString(s) + 3) / 4
}

func injectionDetected(traceID string) api.CreateChatCompletion400JSONResponse {
	code := "prompt_injection"
	resp := api.CreateChatCompletion400JSONResponse{}
	resp.Error.Code = &code
	resp.Error.Message = "Prompt injection detected"
	resp.Error.TraceId = &traceID
	resp.Error.Type = "invalid_request_error"
	return resp
}
