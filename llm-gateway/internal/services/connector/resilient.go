package connector

import (
	"context"
	"errors"
	"iter"
	"math/rand/v2"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

const (
	triesPerModel = 2
	retryPause    = 400 * time.Millisecond // up to twice as long, so that retries spread out
	maxRetryAfter = 2 * time.Second

	// SilenceLimit is how long a model with a fallback may take to send its first
	// text. Models can think for a while, so it is long. It must leave the fallback
	// enough of the handler's ModelTimeout.
	SilenceLimit = time.Minute
)

var errSilent = errors.New("connector: the model sent nothing in time")

// Resilient retries a model once after a short fault, and then does the same with
// the model's fallback. It does neither once part of the answer has been sent.
type Resilient struct {
	Next      Connector
	Fallbacks map[string]string // model to fallback model
}

// Stream sets Event.Model to the model that answered. If the fallback fails too,
// the error is the one from the model that was asked for.
func (r *Resilient) Stream(ctx context.Context, req Request) iter.Seq2[Event, error] {
	return func(yield func(Event, error) bool) {
		fallback, ok := r.Fallbacks[req.Model]
		first := r.model
		if ok {
			first = r.modelInTime
		}
		started, err := first(ctx, req, yield)
		if err == nil {
			return
		}
		if !ok || started || ctx.Err() != nil || !canFallBack(err) {
			yield(Event{}, err)
			return
		}
		logFault(ctx, req.Model, err).Str("fallback", fallback).Msg("model failed, using fallback")
		req.Model = fallback
		started, fallbackErr := r.model(ctx, req, yield)
		switch {
		case fallbackErr == nil:
		case started:
			yield(Event{}, fallbackErr)
		default:
			logFault(ctx, fallback, fallbackErr).Msg("fallback failed")
			yield(Event{}, err)
		}
	}
}

// modelInTime is model with SilenceLimit, which covers the retry too.
func (r *Resilient) modelInTime(ctx context.Context, req Request, yield func(Event, error) bool) (started bool, err error) {
	limited, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(SilenceLimit, cancel)
	defer timer.Stop()
	started, err = r.model(limited, req, func(ev Event, err error) bool {
		timer.Stop()
		return yield(ev, err)
	})
	if err != nil && !started && limited.Err() != nil && ctx.Err() == nil {
		err = &Error{Kind: Unavailable, Err: errSilent}
	}
	return started, err
}

// model returns nil when the answer is complete or the caller stopped reading.
func (r *Resilient) model(ctx context.Context, req Request, yield func(Event, error) bool) (started bool, err error) {
	for try := 1; ; try++ {
		err = ErrIncomplete
		for ev, streamErr := range r.Next.Stream(ctx, req) {
			if streamErr != nil {
				err = streamErr
				break
			}
			started = true
			ev.Model = req.Model
			if !yield(ev, nil) || ev.Finish != "" {
				return started, nil
			}
		}
		pause, ok := retryAfter(err)
		if started || !ok || try == triesPerModel || ctx.Err() != nil {
			return started, err
		}
		logFault(ctx, req.Model, err).Dur("pause", pause).Msg("model failed, retrying")
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(pause):
		}
	}
}

// kindOf counts errors without a kind, such as ErrIncomplete, as Unavailable.
func kindOf(err error) Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return Unavailable
}

// retryAfter reports whether the same model may soon work again, and when.
func retryAfter(err error) (time.Duration, bool) {
	switch kindOf(err) {
	case Unavailable:
		return retryPause + rand.N(retryPause), true
	case RateLimited:
		e, _ := errors.AsType[*Error](err)
		return e.RetryAfter, e.RetryAfter > 0 && e.RetryAfter <= maxRetryAfter
	}
	return 0, false
}

// canFallBack is false for faults in the request, which another model would
// also reject or which the caller should know about.
func canFallBack(err error) bool {
	switch kindOf(err) {
	case Unavailable, RateLimited, Unauthorized:
		return true
	}
	return false
}

func logFault(ctx context.Context, model string, err error) *zerolog.Event {
	traceID, _ := ctx.Value("trace_id").(string) // set by the server
	e := log.Warn().Str("trace_id", traceID).Str("model", model).Str("kind", string(kindOf(err)))
	if ce, ok := errors.AsType[*Error](err); ok {
		return e.AnErr("cause", ce.Err)
	}
	return e.AnErr("cause", err)
}
