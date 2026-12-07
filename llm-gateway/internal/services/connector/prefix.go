package connector

import (
	"context"
	"fmt"
	"iter"
	"strings"
)

// ByPrefix picks the connector whose key starts the model name, such as "glm-".
// No key may be a prefix of another.
type ByPrefix map[string]Connector

// Serves reports whether a provider is configured for model.
func (b ByPrefix) Serves(model string) bool {
	for prefix := range b {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

func (b ByPrefix) Stream(ctx context.Context, req Request) iter.Seq2[Event, error] {
	for prefix, c := range b {
		if strings.HasPrefix(req.Model, prefix) {
			return c.Stream(ctx, req)
		}
	}
	return func(yield func(Event, error) bool) {
		yield(Event{}, &Error{Kind: UnknownModel, Err: fmt.Errorf("no configured provider serves model %q", req.Model)})
	}
}
