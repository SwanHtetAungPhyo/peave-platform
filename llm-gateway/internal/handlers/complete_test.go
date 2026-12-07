package handlers

import (
	"context"
	"errors"
	"iter"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/connector"
	"peave.ai.llm.gateway/internal/services/guardrail"
)

// echo repeats the last message.
type echo struct{}

func (echo) Stream(_ context.Context, req connector.Request) iter.Seq2[connector.Event, error] {
	return func(yield func(connector.Event, error) bool) {
		_ = yield(connector.Event{Text: "echo: "}, nil) &&
			yield(connector.Event{Text: req.Message[len(req.Message)-1].Text}, nil) &&
			yield(connector.Event{Finish: connector.Stop, Usage: &connector.Usage{PromptTokens: 3, CompleteToken: 4}}, nil)
	}
}

type broken struct{ err error }

func (b broken) Stream(context.Context, connector.Request) iter.Seq2[connector.Event, error] {
	return func(yield func(connector.Event, error) bool) { yield(connector.Event{}, b.err) }
}

func TestComplete(t *testing.T) {
	h := New(guardrail.NewGuards(), nil, nil, nil, nil, echo{})
	req := request("hi")
	a, err := h.complete(context.Background(), &req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := h.complete(context.Background(), &req)
	if a.Id == b.Id {
		t.Error("completion ids must be unique")
	}
	c := a.Choices[0]
	if c.Message.Content != "echo: hi" || c.Message.Role != api.Assistant || c.FinishReason != api.Stop || *a.Usage != (api.Usage{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7}) {
		t.Errorf("got %+v, usage %+v", a, a.Usage)
	}
}

func TestConnectorRequest(t *testing.T) {
	temp := float32(0)
	got := connectorRequest(&api.ChatCompletionRequest{Model: "m", Temperature: &temp, Messages: []api.ChatMessage{
		{Role: api.System, Content: "s"}, {Role: api.User, Content: "u"}, {Role: api.Assistant, Content: "a"},
	}})
	if got.Model != "m" || got.Temperature == nil || *got.Temperature != 0 || len(got.Message) != 3 ||
		got.Message[0].Role != connector.System || got.Message[1].Role != connector.User || got.Message[2].Role != connector.Assistant {
		t.Fatalf("got %+v", got)
	}
}

func TestModelErrors(t *testing.T) {
	secret := errors.New("secret provider detail")
	fail := func(k connector.Kind, wait time.Duration) connector.Connector {
		return broken{&connector.Error{Kind: k, RetryAfter: wait, Err: secret}}
	}
	for name, tc := range map[string]struct {
		model  connector.Connector
		status int
		retry  string
	}{
		"rate limited":   {fail(connector.RateLimited, 1500*time.Millisecond), 429, "2"},
		"too long":       {fail(connector.ContextTooLong, 0), 400, ""},
		"invalid":        {fail(connector.InvalidRequest, 0), 400, ""},
		"bad key":        {fail(connector.Unauthorized, 0), 502, ""},
		"unavailable":    {fail(connector.Unavailable, 0), 502, ""},
		"timeout":        {broken{context.DeadlineExceeded}, 502, ""},
		"cut off":        {broken{connector.ErrIncomplete}, 502, ""},
		"not configured": {nil, 502, ""},
	} {
		t.Run(name, func(t *testing.T) {
			req := request("hi")
			resp, err := New(guardrail.NewGuards(), nil, nil, nil, nil, tc.model).
				CreateChatCompletion(context.Background(), api.CreateChatCompletionRequestObject{Body: &req})
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			if err := resp.VisitCreateChatCompletionResponse(w); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || w.Header().Get("Retry-After") != tc.retry || strings.Contains(w.Body.String(), "secret") {
				t.Errorf("got %d, Retry-After %q: %s", w.Code, w.Header().Get("Retry-After"), w.Body)
			}
		})
	}
}

func TestEffortReachesTheConnector(t *testing.T) {
	req := request("hi")
	if got := connectorRequest(&req).Effort; got != "" {
		t.Errorf("got %q without effort", got)
	}
	effort := api.Max
	req.Effort = &effort
	if got := connectorRequest(&req).Effort; got != connector.EffortMax {
		t.Errorf("got %q, want max", got)
	}
}

func TestFallbackHasTimeLeft(t *testing.T) {
	if ModelTimeout-connector.SilenceLimit < 30*time.Second {
		t.Error("a silent model leaves its fallback too little time")
	}
}
