package router

import (
	"context"
	"errors"
	"testing"
)

type fakeClassifier struct {
	out   Classification
	err   error
	calls int
}

func (f *fakeClassifier) Classify(ctx context.Context, _ Input) (Classification, error) {
	f.calls++
	if _, ok := ctx.Deadline(); !ok {
		return Classification{}, errors.New("no deadline set")
	}
	return f.out, f.err
}

func TestRoute(t *testing.T) {
	for name, tc := range map[string]struct {
		in     Input
		agent  fakeClassifier
		tier   Tier
		source Source
		raised bool
		calls  int
		failed bool
	}{
		"rule skips agent":    {Input{Prompt: "Debug this"}, fakeClassifier{}, Large, FromRule, false, 0, false},
		"history skips agent": {Input{Prompt: "ok", History: []string{"Debug this"}}, fakeClassifier{}, Large, FromHistory, false, 0, false},
		"agent decides":       {Input{Prompt: "help?"}, fakeClassifier{out: Classification{Small, 0.9}}, Small, FromAgent, false, 1, false},
		"unsure goes up":      {Input{Prompt: "help?"}, fakeClassifier{out: Classification{Small, 0.4}}, Medium, FromAgent, true, 1, false},
		"costly goes up":      {Input{Prompt: "help?", Costly: true}, fakeClassifier{out: Classification{Small, 0.9}}, Medium, FromAgent, true, 1, false},
		"raised once":         {Input{Prompt: "help?", Costly: true}, fakeClassifier{out: Classification{Small, 0.4}}, Medium, FromAgent, true, 1, false},
		"agent failure":       {Input{Prompt: "help?"}, fakeClassifier{err: errors.New("down")}, Medium, FromDefault, false, 1, true},
		"costly failure":      {Input{Prompt: "help?", Costly: true}, fakeClassifier{err: errors.New("down")}, Large, FromDefault, true, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := NewRouter(engine(t), &tc.agent, Models{"s", "m", "l"})
			if err != nil {
				t.Fatal(err)
			}
			d, err := r.Route(context.Background(), tc.in)
			if d.Tier != tc.tier || d.Source != tc.source || d.Raised != tc.raised || tc.agent.calls != tc.calls || (err != nil) != tc.failed {
				t.Fatalf("got %+v, calls=%d, err=%v", d, tc.agent.calls, err)
			}
		})
	}
}

func TestNewRouterNeedsEveryModel(t *testing.T) {
	if _, err := NewRouter(engine(t), nil, Models{Small: "s", Large: "l"}); err == nil {
		t.Fatal("want an error")
	}
}
