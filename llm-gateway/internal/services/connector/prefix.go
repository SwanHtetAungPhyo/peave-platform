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

func (b ByPrefix) Stream(ctx context.Context, req Request) iter.Seq2[Event, error] {
	for prefix, c := range b {
		if strings.HasPrefix(req.Model, prefix) {
			return c.Stream(ctx, req)
		}
	}
	return func(yield func(Event, error) bool) {
		yield(Event{}, &Error{Kind: InvalidRequest, Err: fmt.Errorf("no configured provider serves model %q", req.Model)})
	}
}
