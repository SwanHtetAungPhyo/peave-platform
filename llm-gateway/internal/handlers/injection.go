package handlers

import (
	"context"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/guardrail"
	"peave.ai.llm.gateway/internal/services/prompt_judge"
)

const (
	// Longer messages go to the judge even if the guardrail finds nothing.
	judgeTokenThreshold = 512

	// judgeTimeout covers all messages of a request together.
	judgeTimeout = 2 * time.Second
)

// PromptJudge decides about prompts that patterns cannot settle.
type PromptJudge interface {
	Classify(ctx context.Context, prompt string) (prompt_judge.Verdict, error)
}

var _ PromptJudge = (*prompt_judge.Judge)(nil)

// injected reports whether a user message is a prompt injection. System messages
// come from the app and assistant messages from a model, so it skips them.
//
// Without a working judge, suspicious messages pass: the patterns also match
// ordinary questions.
func (h *Handler) injected(ctx context.Context, msgs []api.ChatMessage, traceID string) bool {
	logger := log.With().Str("trace_id", traceID).Logger()
	judgeCtx, cancel := context.WithTimeout(ctx, judgeTimeout)
	defer cancel()
	// Newest first, so that old messages cannot use up the judge's time.
	for _, msg := range slices.Backward(msgs) {
		if msg.Role != api.User {
			continue
		}
		found := h.Guard.Check(msg.Content)
		if found == guardrail.Blocked {
			logger.Info().Msg("guardrail blocked request")
			return true
		}
		suspicious := found == guardrail.Suspicious
		if !suspicious && estimateTokens(msg.Content) <= judgeTokenThreshold {
			continue
		}
		if h.Judge == nil {
			if suspicious {
				logger.Warn().Msg("suspicious prompt passed, no prompt judge")
			}
			continue
		}
		verdict, err := h.Judge.Classify(judgeCtx, msg.Content)
		if err != nil {
			logger.Warn().Err(err).Bool("suspicious", suspicious).Msg("prompt judge failed, prompt passed")
			continue
		}
		if verdict.Malicious {
			logger.Info().Str("category", verdict.Category).Float64("confidence", verdict.Confidence).Msg("prompt judge blocked request")
			return true
		}
	}
	return false
}

func estimateTokens(s string) int {
	return (utf8.RuneCountInString(s) + 3) / 4
}

func injectionDetected(traceID string) api.CreateChatCompletion400JSONResponse {
	resp := api.CreateChatCompletion400JSONResponse{}
	resp.Error = apiError(traceID, "invalid_request_error", "prompt_injection", "Prompt injection detected").Error
	return resp
}
