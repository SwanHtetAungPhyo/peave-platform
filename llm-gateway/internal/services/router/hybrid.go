package router

import (
	"context"
	"errors"
	"time"
)

const (
	classifyTimeout = 2 * time.Second
	minConfidence   = 0.7
)

type (
	Classification struct {
		Tier       Tier
		Confidence float64 // 0 to 1
	}

	// Classifier rates requests that no rule could settle.
	Classifier interface {
		Classify(ctx context.Context, in Input) (Classification, error)
	}

	// Models names the concrete model for each tier.
	Models struct {
		Small, Medium, Large string
	}

	// Router settles clear requests with rules and asks a classifier about the rest.
	Router struct {
		engine     *Engine
		classifier Classifier
		models     Models
	}
)

// NewRouter builds a router. A nil classifier leaves unclear requests on the
// default tier.
func NewRouter(e *Engine, c Classifier, m Models) (*Router, error) {
	if e == nil {
		return nil, errors.New("router: engine is required")
	}
	if m.Small == "" || m.Medium == "" || m.Large == "" {
		return nil, errors.New("router: a model is required for every tier")
	}
	return &Router{engine: e, classifier: c, models: m}, nil
}

// Route always returns a usable decision. A non-nil error only reports that the
// classifier failed and the default tier was used.
func (r *Router) Route(ctx context.Context, in Input) (Decision, error) {
	d := r.engine.Decide(in)
	if d.Source != FromDefault || r.classifier == nil {
		return d, nil
	}
	ctx, cancel := context.WithTimeout(ctx, classifyTimeout)
	defer cancel()
	c, err := r.classifier.Classify(ctx, in)
	if err != nil {
		return d, err
	}
	d.Tier, d.Source, d.Confidence, d.Raised = c.Tier, FromAgent, c.Confidence, false
	// Too weak a model costs more than too strong a one, so doubt goes up.
	// Doubt and Costly together still raise by a single tier.
	if (in.Costly || c.Confidence < minConfidence) && d.Tier < Large {
		d.Tier, d.Raised = d.Tier.Up(), true
	}
	return d, nil
}

func (r *Router) Model(t Tier) string {
	switch t {
	case Small:
		return r.models.Small
	case Large:
		return r.models.Large
	default:
		return r.models.Medium
	}
}
