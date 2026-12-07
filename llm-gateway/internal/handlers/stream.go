package handlers

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/connector"
)

type (
	completionChunk struct {
		ID      string        `json:"id"`
		Object  string        `json:"object"`
		Created int64         `json:"created"`
		Model   string        `json:"model"`
		Choices []chunkChoice `json:"choices"`
		Usage   *api.Usage    `json:"usage,omitempty"`
	}
	chunkChoice struct {
		Index        int               `json:"index"`
		Delta        chunkDelta        `json:"delta"`
		FinishReason *connector.Finish `json:"finish_reason"`
	}
	chunkDelta struct {
		Role    api.Role `json:"role,omitempty"`
		Content string   `json:"content,omitempty"`
	}
)

// streamResponse calls the model while the response is being written.
type streamResponse struct {
	ctx     context.Context
	model   connector.Connector
	req     *api.ChatCompletionRequest
	traceID string
}

// VisitCreateChatCompletionResponse sends a normal error response if the model
// fails before its first event. After that the status is already sent, so a
// failure becomes an error event and the stream ends without [DONE].
func (s streamResponse) VisitCreateChatCompletionResponse(w http.ResponseWriter) error {
	if s.model == nil {
		return writeModelError(w, errNoModel, s.traceID)
	}
	ctx, cancel := context.WithTimeout(s.ctx, ModelTimeout)
	defer cancel()

	chunk := completionChunk{
		ID:      "chatcmpl_" + rand.Text(),
		Object:  "chat.completion.chunk",
		Created: time.Now().Unix(),
		Model:   s.req.Model,
	}
	started := false
	send := func(v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if !started {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Accel-Buffering", "no") // nginx would hold events back
			w.WriteHeader(http.StatusOK)
			started = true
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			return err
		}
		return http.NewResponseController(w).Flush()
	}

	err := connector.ErrIncomplete
	for ev, streamErr := range s.model.Stream(ctx, connectorRequest(s.req)) {
		if err = streamErr; err != nil {
			break
		}
		chunk.Model = cmp.Or(ev.Model, chunk.Model)
		choice := chunkChoice{Delta: chunkDelta{Content: ev.Text}}
		if !started {
			choice.Delta.Role = api.Assistant
		}
		if ev.Finish != "" {
			choice.FinishReason = &ev.Finish
			chunk.Usage = apiUsage(ev.Usage)
		}
		chunk.Choices = []chunkChoice{choice}
		if werr := send(chunk); werr != nil {
			log.Info().Err(werr).Str("trace_id", s.traceID).Msg("client left during stream")
			return nil
		}
		if ev.Finish != "" {
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return nil
		}
		err = connector.ErrIncomplete
	}
	if !started {
		return writeModelError(w, err, s.traceID)
	}
	if s.ctx.Err() != nil {
		return nil // the client has gone
	}
	log.Warn().Err(err).Str("trace_id", s.traceID).Msg("model stream failed")
	_ = send(apiError(s.traceID, "upstream_error", "provider_unavailable", "The model provider stopped before finishing the answer"))
	return nil
}

func writeModelError(w http.ResponseWriter, err error, traceID string) error {
	resp, err := modelError(err, traceID)
	if err != nil {
		return nil // the client has gone
	}
	return resp.VisitCreateChatCompletionResponse(w)
}
