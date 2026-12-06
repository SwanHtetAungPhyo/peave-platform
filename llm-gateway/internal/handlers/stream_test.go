package handlers

import (
	"context"
	"errors"
	"iter"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/connector"
	"peave.ai.llm.gateway/internal/services/guardrail"
	"peave.ai.llm.gateway/internal/services/idempotency"
	semanticcache "peave.ai.llm.gateway/internal/services/semantic-cache"
)

// cutOff sends some text and then fails, or just ends if err is nil.
type cutOff struct{ err error }

func (c cutOff) Stream(context.Context, connector.Request) iter.Seq2[connector.Event, error] {
	return func(yield func(connector.Event, error) bool) {
		if yield(connector.Event{Text: "Hel"}, nil) && c.err != nil {
			yield(connector.Event{}, c.err)
		}
	}
}

func stream(t *testing.T, h *Handler, params api.CreateChatCompletionParams) *httptest.ResponseRecorder {
	t.Helper()
	on := true
	req := request("hi")
	req.Stream = &on
	ctx := context.WithValue(context.Background(), teamCtxKey, "acme")
	resp, err := h.CreateChatCompletion(ctx, api.CreateChatCompletionRequestObject{Params: params, Body: &req})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := resp.VisitCreateChatCompletionResponse(w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestStreamEvents(t *testing.T) {
	cache := &fakeCache{entries: map[semanticcache.Scope]string{}}
	w := stream(t, New(guardrail.NewGuards(), nil, nil, cache, nil, echo{}), api.CreateChatCompletionParams{})
	got := regexp.MustCompile(`"id":"chatcmpl_\w+","object":"chat.completion.chunk","created":\d+,"model":"smart",`).ReplaceAllString(w.Body.String(), "")
	want := `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"echo: "},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"completion_tokens":4,"prompt_tokens":3,"total_tokens":7}}

data: [DONE]

`
	if got != want || w.Header().Get("Content-Type") != "text/event-stream" || !w.Flushed {
		t.Errorf("got %v\n%s", w.Header(), got)
	}
	if cache.gets != 0 || cache.puts != 0 {
		t.Error("streams must not use the cache")
	}
}

func TestStreamFailures(t *testing.T) {
	limited := &connector.Error{Kind: connector.RateLimited, Err: errors.New("secret")}
	for name, tc := range map[string]struct {
		model  connector.Connector
		status int
		text   bool
	}{
		"before the first event": {broken{limited}, 429, false},
		"not configured":         {nil, 502, false},
		"part way":               {cutOff{limited}, 200, true},
		"ended early":            {cutOff{}, 200, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := stream(t, New(guardrail.NewGuards(), nil, nil, nil, nil, tc.model), api.CreateChatCompletionParams{})
			body := w.Body.String()
			if w.Code != tc.status || strings.Contains(body, "Hel") != tc.text || !strings.Contains(body, `"error":`) ||
				strings.Contains(body, "[DONE]") || strings.Contains(body, "secret") {
				t.Errorf("got %d: %s", w.Code, body)
			}
		})
	}
}

func TestStreamRejectsIdempotencyKey(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	key := "k1"
	w := stream(t, New(guardrail.NewGuards(), nil, idempotency.New(rdb, 0, 0), nil, nil, echo{}), api.CreateChatCompletionParams{IdempotencyKey: &key})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "idempotency_stream_unsupported") {
		t.Errorf("got %d: %s", w.Code, w.Body)
	}
}
