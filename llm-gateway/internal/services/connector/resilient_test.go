package connector

import (
	"context"
	"errors"
	"iter"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type reply struct {
	text string
	err  error         // after the text; nil finishes the answer
	wait time.Duration // before the text, and again before the end
}

// script gives each model its replies in order, then repeats the last one.
type script struct {
	replies map[string][]reply
	calls   []string
}

func (s *script) Stream(ctx context.Context, req Request) iter.Seq2[Event, error] {
	return func(yield func(Event, error) bool) {
		s.calls = append(s.calls, req.Model)
		rs := s.replies[req.Model]
		r := rs[0]
		if len(rs) > 1 {
			s.replies[req.Model] = rs[1:]
		}
		wait := func() bool {
			select {
			case <-ctx.Done():
				yield(Event{}, ctx.Err())
				return false
			case <-time.After(r.wait):
				return true
			}
		}
		if !wait() {
			return
		}
		if r.text != "" && !yield(Event{Text: r.text}, nil) {
			return
		}
		if !wait() {
			return
		}
		if r.err != nil {
			yield(Event{}, r.err)
			return
		}
		yield(Event{Finish: Stop}, nil)
	}
}

func TestResilient(t *testing.T) {
	fault := func(k Kind) reply { return reply{err: &Error{Kind: k}} }
	limited := func(d time.Duration) reply { return reply{err: &Error{Kind: RateLimited, RetryAfter: d}} }
	good, down := reply{text: "ok"}, fault(Unavailable)
	for name, tc := range map[string]struct {
		a, b  []reply
		calls []string
		model string // that answered; empty for an error
		kind  Kind
	}{
		"works":                {[]reply{good}, nil, []string{"a"}, "a", ""},
		"retry works":          {[]reply{down, good}, nil, []string{"a", "a"}, "a", ""},
		"empty stream":         {[]reply{{err: ErrIncomplete}, good}, nil, []string{"a", "a"}, "a", ""},
		"fallback works":       {[]reply{down}, []reply{good}, []string{"a", "a", "b"}, "b", ""},
		"fallback retries":     {[]reply{down}, []reply{down, good}, []string{"a", "a", "b", "b"}, "b", ""},
		"first error is kept":  {[]reply{down}, []reply{fault(NoEffort)}, []string{"a", "a", "b"}, "", Unavailable},
		"short rate limit":     {[]reply{limited(time.Second), good}, nil, []string{"a", "a"}, "a", ""},
		"long rate limit":      {[]reply{limited(time.Minute)}, []reply{good}, []string{"a", "b"}, "b", ""},
		"unknown rate limit":   {[]reply{limited(0)}, []reply{good}, []string{"a", "b"}, "b", ""},
		"bad provider key":     {[]reply{fault(Unauthorized)}, []reply{good}, []string{"a", "b"}, "b", ""},
		"bad request":          {[]reply{fault(InvalidRequest)}, []reply{good}, []string{"a"}, "", InvalidRequest},
		"too long":             {[]reply{fault(ContextTooLong)}, []reply{good}, []string{"a"}, "", ContextTooLong},
		"silent":               {[]reply{{text: "ok", wait: time.Hour}}, []reply{good}, []string{"a", "b"}, "b", ""},
		"silent, then refused": {[]reply{{wait: time.Hour}}, []reply{fault(InvalidRequest)}, []string{"a", "b"}, "", Unavailable},
		"slow after a start":   {[]reply{{text: "ok", wait: SilenceLimit - time.Second}}, []reply{good}, []string{"a"}, "a", ""},
		"after some text":      {[]reply{{text: "par", err: &Error{Kind: Unavailable}}, good}, []reply{good}, []string{"a"}, "", Unavailable},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &script{replies: map[string][]reply{"a": tc.a, "b": tc.b}}
				r := &Resilient{Next: s, Fallbacks: map[string]string{"a": "b"}}
				res, err := Collect(r.Stream(t.Context(), Request{Model: "a"}))
				if !slices.Equal(s.calls, tc.calls) || res.Model != tc.model {
					t.Errorf("calls %v, answered by %q; want %v, %q", s.calls, res.Model, tc.calls, tc.model)
				}
				if (err == nil) != (tc.kind == "") || err != nil && kindOf(err) != tc.kind {
					t.Errorf("got error %v, want %q", err, tc.kind)
				}
			})
		})
	}
}

func TestResilientStopsWithTheCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), retryPause/2)
		defer cancel()
		s := &script{replies: map[string][]reply{"a": {{err: &Error{Kind: Unavailable}}}, "b": {{text: "ok"}}}}
		r := &Resilient{Next: s, Fallbacks: map[string]string{"a": "b"}}
		if _, err := Collect(r.Stream(ctx, Request{Model: "a"})); !errors.Is(err, context.DeadlineExceeded) || len(s.calls) != 1 {
			t.Errorf("got %v after calls %v", err, s.calls)
		}

		s = &script{replies: map[string][]reply{"a": {{text: "ok"}}}}
		for range (&Resilient{Next: s}).Stream(t.Context(), Request{Model: "a"}) {
			break
		}
		if len(s.calls) != 1 {
			t.Errorf("calls %v after the caller stopped", s.calls)
		}
	})
}
