package handlers

import (
	"context"
	"encoding/json"
	"time"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	semanticcache "peave.ai.llm.gateway/internal/services/semantic-cache"
)

const (
	cacheLookupTimeout = 500 * time.Millisecond
	cacheStoreTimeout  = 500 * time.Millisecond

	// Embedding models cap their input (2048 tokens for gemini-embedding-001).
	// Longer prompts could be truncated and match on their opening alone.
	// Counted in bytes to stay conservative for non-Latin scripts.
	maxCachePromptBytes = 4096
)

type ResponseCache interface {
	Get(ctx context.Context, scope semanticcache.Scope, prompt string) (*semanticcache.Hit, []float32, error)
	Put(ctx context.Context, input *semanticcache.CachePutInput) error
}

var _ ResponseCache = (*semanticcache.Cache)(nil)

// cachedCompletion answers from the semantic cache when it can and calls the
// model otherwise. Cache failures count as a miss and never fail the request.
func (h *Handler) cachedCompletion(ctx context.Context, req *api.ChatCompletionRequest, traceID string) (api.ChatCompletionResponse, error) {
	team, _ := ctx.Value(teamCtxKey).(string)
	scope, prompt, ok := cacheScope(team, req)
	if h.Cache == nil || !ok {
		return h.complete(ctx, req)
	}
	logger := log.With().Str("trace_id", traceID).Str("team", team).Logger()

	lookupCtx, cancel := context.WithTimeout(ctx, cacheLookupTimeout)
	hit, vec, err := h.Cache.Get(lookupCtx, scope, prompt)
	cancel()
	if err != nil {
		logger.Warn().Err(err).Msg("semantic cache lookup failed, calling model")
	} else if hit != nil {
		var body api.ChatCompletionResponse
		if err := json.Unmarshal([]byte(hit.Response), &body); err == nil {
			logger.Info().Float64("similarity", hit.Similarity).Msg("served from semantic cache")
			return body, nil
		}
		logger.Warn().Str("key", hit.Key).Msg("semantic cache entry unreadable, calling model")
	}

	body, err := h.complete(ctx, req)
	if err != nil {
		return body, err
	}
	// Without a vector the embedding call failed, so don't retry it here.
	// A fallback's answer must not replace the real model's once that works again.
	if len(vec) == 0 || !cacheable(body) || body.Model != req.Model {
		return body, nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		logger.Warn().Err(err).Msg("semantic cache encode failed")
		return body, nil
	}
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cacheStoreTimeout)
	defer cancel()
	if err := h.Cache.Put(storeCtx, &semanticcache.CachePutInput{
		Scope:     scope,
		Prompt:    prompt,
		Response:  string(raw),
		Embedding: vec,
	}); err != nil {
		logger.Warn().Err(err).Msg("semantic cache store failed")
	}
	return body, nil
}

// cacheScope splits a request into the final user message, which is matched by
// meaning, and everything else that shapes the answer, which must match exactly.
// It reports false for requests that must not be cached.
func cacheScope(team string, req *api.ChatCompletionRequest) (semanticcache.Scope, string, bool) {
	n := len(req.Messages)
	if team == "" || n == 0 || (req.Stream != nil && *req.Stream) {
		return semanticcache.Scope{}, "", false
	}
	last := req.Messages[n-1]
	if last.Role != api.User || last.Content == "" || len(last.Content) > maxCachePromptBytes {
		return semanticcache.Scope{}, "", false
	}
	exact := *req
	exact.Messages = req.Messages[:n-1]
	exact.Stream = nil
	raw, err := json.Marshal(exact)
	if err != nil {
		return semanticcache.Scope{}, "", false
	}
	return semanticcache.Scope{TeamID: team, Model: req.Model, Context: string(raw)}, last.Content, true
}

// cacheable rejects truncated and filtered answers.
func cacheable(body api.ChatCompletionResponse) bool {
	for _, c := range body.Choices {
		if c.FinishReason != api.Stop {
			return false
		}
	}
	return len(body.Choices) > 0
}
