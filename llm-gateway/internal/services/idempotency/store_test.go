package idempotency

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestStoreLifecycle(t *testing.T) {
	mr := miniredis.RunT(t)
	s := New(redis.NewClient(&redis.Options{Addr: mr.Addr()}), time.Hour, time.Minute)
	ctx := context.Background()

	r, err := s.Begin(ctx, "acme", "k1", "fp1")
	if err != nil || r.State != Started {
		t.Fatalf("first begin: %+v %v", r, err)
	}
	if r, _ := s.Begin(ctx, "acme", "k1", "fp1"); r.State != InProgress {
		t.Fatalf("concurrent retry: want in_progress, got %v", r.State)
	}
	if r, _ := s.Begin(ctx, "acme", "k1", "fp2"); r.State != Mismatch {
		t.Fatalf("different body: want mismatch, got %v", r.State)
	}
	if r, _ := s.Begin(ctx, "globex", "k1", "fp1"); r.State != Started {
		t.Fatalf("other team, same key: want started, got %v", r.State)
	}

	if err := s.Complete(ctx, "acme", "k1", "fp1", []byte(`{"id":"x"}`)); err != nil {
		t.Fatal(err)
	}
	r, _ = s.Begin(ctx, "acme", "k1", "fp1")
	if r.State != Replay || string(r.Response) != `{"id":"x"}` {
		t.Fatalf("after complete: %+v", r)
	}

	if err := s.Release(ctx, "globex", "k1"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Begin(ctx, "globex", "k1", "fp9"); r.State != Started {
		t.Fatalf("after release: want started, got %v", r.State)
	}

	mr.FastForward(2 * time.Hour)
	if r, _ := s.Begin(ctx, "acme", "k1", "fp1"); r.State != Started {
		t.Fatalf("after ttl: want started, got %v", r.State)
	}
}
