package connector

import (
	"context"
	"errors"
	"iter"
	"testing"
)

type named string

func (n named) Stream(context.Context, Request) iter.Seq2[Event, error] {
	return func(yield func(Event, error) bool) { yield(Event{Text: string(n), Finish: Stop}, nil) }
}

func TestByPrefix(t *testing.T) {
	c := ByPrefix{"gemini-": named("gemini"), "glm-": named("glm")}
	for model, want := range map[string]string{"gemini-4-hydrogen": "gemini", "glm-5.4": "glm"} {
		if got, err := Collect(c.Stream(context.Background(), Request{Model: model})); err != nil || got.Text != want {
			t.Errorf("%s: got %q, %v", model, got.Text, err)
		}
	}
	for _, model := range []string{"", "auto", "my-glm-5.4"} {
		_, err := Collect(c.Stream(context.Background(), Request{Model: model}))
		var ce *Error
		if !errors.As(err, &ce) || ce.Kind != InvalidRequest {
			t.Errorf("%q: got %v", model, err)
		}
	}
}
