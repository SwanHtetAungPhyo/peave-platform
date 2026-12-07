package handlers

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/connector"
	"peave.ai.llm.gateway/internal/services/guardrail"
	semantic_cache "peave.ai.llm.gateway/internal/services/semantic-cache"
)

type fakeCache struct {
	entries    map[semantic_cache.Scope]string
	err        error
	gets, puts int
}

// Get treats every prompt in a scope as similar.
func (f *fakeCache) Get(_ context.Context, s semantic_cache.Scope, _ string) (*semantic_cache.Hit, []float32, error) {
	f.gets++
	if f.err != nil {
		return nil, nil, f.err
	}
	if r, ok := f.entries[s]; ok {
		return &semantic_cache.Hit{Response: r, Similarity: 1}, []float32{1}, nil
	}
	return nil, []float32{1}, nil
}

func (f *fakeCache) Put(_ context.Context, in *semantic_cache.CachePutInput) error {
	f.puts++
	f.entries[in.Scope] = in.Response
	return nil
}

func ask(t *testing.T, h *Handler, team string, req api.ChatCompletionRequest) string {
	t.Helper()
	ctx := context.WithValue(context.Background(), teamCtxKey, team)
	resp, err := h.CreateChatCompletion(ctx, api.CreateChatCompletionRequestObject{Body: &req})
	if err != nil {
		t.Fatal(err)
	}
	ok, isOK := resp.(api.CreateChatCompletion200JSONResponse)
	if !isOK {
		t.Fatalf("got %T, want 200", resp)
	}
	return ok.Body.Choices[0].Message.Content
}

func request(contents ...string) api.ChatCompletionRequest {
	req := api.ChatCompletionRequest{Model: "smart"}
	for _, c := range contents {
		req.Messages = append(req.Messages, api.ChatMessage{Role: api.User, Content: c})
	}
	return req
}

func TestSemanticCacheHitAndScope(t *testing.T) {
	f := &fakeCache{entries: map[semantic_cache.Scope]string{}}
	h := New(guardrail.NewGuards(), nil, nil, f, nil, echo{})

	first := ask(t, h, "acme", request("What is Go?"))
	if got := ask(t, h, "acme", request("Explain Go")); got != first {
		t.Fatalf("similar prompt should hit: got %q, want %q", got, first)
	}

	temp, effort := float32(0.2), api.Max
	withTemp, withEffort, otherModel := request("Explain Go"), request("Explain Go"), request("Explain Go")
	withTemp.Temperature = &temp
	withEffort.Effort = &effort
	otherModel.Model = "fast"
	for name, tc := range map[string]struct {
		team string
		req  api.ChatCompletionRequest
	}{
		"team":        {"globex", request("Explain Go")},
		"history":     {"acme", request("earlier turn", "Explain Go")},
		"temperature": {"acme", withTemp},
		"effort":      {"acme", withEffort},
		"model":       {"acme", otherModel},
	} {
		if got := ask(t, h, tc.team, tc.req); got == first {
			t.Errorf("different %s must not share the cached answer", name)
		}
	}
}

func TestSemanticCacheBypass(t *testing.T) {
	for name, tc := range map[string]struct {
		team string
		req  api.ChatCompletionRequest
	}{
		"no team":     {"", request("hi")},
		"long prompt": {"acme", request(strings.Repeat("a", maxCachePromptBytes+1))},
	} {
		f := &fakeCache{entries: map[semantic_cache.Scope]string{}}
		ask(t, New(guardrail.NewGuards(), nil, nil, f, nil, echo{}), tc.team, tc.req)
		if f.gets != 0 || f.puts != 0 {
			t.Errorf("%s: cache used: gets=%d puts=%d", name, f.gets, f.puts)
		}
	}
}

func TestSemanticCacheFailureIsMiss(t *testing.T) {
	f := &fakeCache{entries: map[semantic_cache.Scope]string{}, err: errors.New("down")}
	if got := ask(t, New(guardrail.NewGuards(), nil, nil, f, nil, echo{}), "acme", request("hi")); got != "echo: hi" {
		t.Fatalf("got %q", got)
	}
	if f.puts != 0 {
		t.Fatal("must not store without an embedding")
	}
}

// failing fails for the model "smart" only.
type failing struct{ echo }

func (f failing) Stream(ctx context.Context, req connector.Request) iter.Seq2[connector.Event, error] {
	if req.Model == "smart" {
		return broken{&connector.Error{Kind: connector.Unauthorized}}.Stream(ctx, req)
	}
	return f.echo.Stream(ctx, req)
}

func TestFallbackAnswer(t *testing.T) {
	f := &fakeCache{entries: map[semantic_cache.Scope]string{}}
	h := New(guardrail.NewGuards(), nil, nil, f, nil, &connector.Resilient{Next: failing{}, Fallbacks: map[string]string{"smart": "backup"}})
	req := request("hi")
	ctx := context.WithValue(context.Background(), teamCtxKey, "acme")
	body, err := h.cachedCompletion(ctx, &req, "")
	if err != nil || body.Model != "backup" {
		t.Errorf("got model %q, %v", body.Model, err)
	}
	if f.gets != 1 || f.puts != 0 {
		t.Errorf("gets=%d puts=%d, want a lookup and nothing stored", f.gets, f.puts)
	}
	w := stream(t, h, api.CreateChatCompletionParams{})
	if s := w.Body.String(); !strings.Contains(s, `"model":"backup"`) || strings.Contains(s, `"model":"smart"`) {
		t.Errorf("got %s", s)
	}
}
