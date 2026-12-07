package handlers

import (
	"context"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/router"
)

// autoModel asks the gateway to choose. Any other name is left alone.
const autoModel = "auto"

// resolveModel returns the request with a concrete model. It copies the request
// when it changes it, so the caller's original stays intact.
func (h *Handler) resolveModel(ctx context.Context, req *api.ChatCompletionRequest, traceID string) *api.ChatCompletionRequest {
	if model, ok := h.Aliases[req.Model]; ok {
		aliased := *req
		aliased.Model = model
		req = &aliased
	}
	if h.Router == nil || req.Model != autoModel {
		return req
	}
	d, err := h.Router.Route(ctx, routeInput(req.Messages))
	if err != nil {
		log.Warn().Err(err).Str("trace_id", traceID).Msg("complexity agent failed, using default tier")
	}
	resolved := *req
	resolved.Model = h.Router.Model(d.Tier)
	log.Info().
		Str("trace_id", traceID).
		Str("tier", d.Tier.String()).
		Str("model", resolved.Model).
		Str("source", string(d.Source)).
		Str("rule", d.RuleID).
		Float64("confidence", d.Confidence).
		Bool("raised", d.Raised).
		Str("rules_version", d.Version).
		Msg("model routed")
	return &resolved
}

func routeInput(msgs []api.ChatMessage) router.Input {
	var in router.Input
	var users []string
	for _, m := range msgs {
		switch m.Role {
		case api.System:
			if in.System != "" {
				in.System += "\n"
			}
			in.System += m.Content
		case api.User:
			users = append(users, m.Content)
		}
	}
	if n := len(users); n > 0 {
		in.Prompt, in.History = users[n-1], users[:n-1]
	}
	return in
}
