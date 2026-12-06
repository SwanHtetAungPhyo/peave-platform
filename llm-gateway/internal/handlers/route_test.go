package handlers

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/services/guardrail"
	"peave.ai.llm.gateway/internal/services/router"
	semanticcache "peave.ai.llm.gateway/internal/services/semantic-cache"
)

type fakeClassifier struct {
	out router.Classification
	err error
}

func (f fakeClassifier) Classify(context.Context, router.Input) (router.Classification, error) {
	return f.out, f.err
}

func TestAutoModel(t *testing.T) {
	engine, err := router.Default()
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		model, prompt string
		agent         fakeClassifier
		want          string
	}{
		"rule":          {"auto", "Debug this service", fakeClassifier{}, "big"},
		"agent":         {"auto", "Can you help?", fakeClassifier{out: router.Classification{Tier: router.Small, Confidence: 1}}, "tiny"},
		"agent failure": {"auto", "Can you help?", fakeClassifier{err: errors.New("down")}, "mid"},
		"named model":   {"smart", "Debug this service", fakeClassifier{}, "smart"},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := router.NewRouter(engine, tc.agent, router.Models{Small: "tiny", Medium: "mid", Large: "big"})
			if err != nil {
				t.Fatal(err)
			}
			cache := &fakeCache{entries: map[semanticcache.Scope]string{}}
			h := New(guardrail.NewGuards(), nil, nil, cache, r, echo{})
			req := request(tc.prompt)
			req.Model = tc.model
			ctx := context.WithValue(context.Background(), teamCtxKey, "acme")
			resp, err := h.CreateChatCompletion(ctx, api.CreateChatCompletionRequestObject{Body: &req})
			if err != nil {
				t.Fatal(err)
			}
			if got := resp.(api.CreateChatCompletion200JSONResponse).Body.Model; got != tc.want {
				t.Errorf("response model %q, want %q", got, tc.want)
			}
			for scope := range cache.entries {
				if scope.Model != tc.want {
					t.Errorf("cache scope model %q, want %q", scope.Model, tc.want)
				}
			}
			if cache.puts != 1 || req.Model != tc.model {
				t.Errorf("puts=%d, original model now %q", cache.puts, req.Model)
			}
		})
	}
}

func TestRouteInput(t *testing.T) {
	got := routeInput([]api.ChatMessage{
		{Role: api.System, Content: "sys"}, {Role: api.User, Content: "one"},
		{Role: api.Assistant, Content: "reply"}, {Role: api.User, Content: "two"},
	})
	if want := (router.Input{System: "sys", History: []string{"one"}, Prompt: "two"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
