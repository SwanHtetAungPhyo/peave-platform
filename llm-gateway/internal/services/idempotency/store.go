package idempotency

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	DefaultTTL     = 24 * time.Hour
	DefaultLockTTL = 5 * time.Minute

	keyPrefix = "idem:"
)

type State int

const (
	Started State = iota
	Replay
	InProgress
	Mismatch
)

func (s State) String() string {
	return [...]string{"started", "replay", "in_progress", "mismatch"}[s]
}

type Result struct {
	State    State
	Response []byte
}

type record struct {
	Done        bool            `json:"done"`
	Fingerprint string          `json:"fp"`
	Response    json.RawMessage `json:"resp,omitempty"`
}

type Store struct {
	rdb     redis.Cmdable
	ttl     time.Duration
	lockTTL time.Duration
}

func New(rdb redis.Cmdable, ttl, lockTTL time.Duration) *Store {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if lockTTL <= 0 {
		lockTTL = DefaultLockTTL
	}
	return &Store{rdb: rdb, ttl: ttl, lockTTL: lockTTL}
}

func Fingerprint(body any) (string, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("idempotency: fingerprint: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Store) Begin(ctx context.Context, team, key, fingerprint string) (Result, error) {
	k := redisKey(team, key)
	pending, _ := json.Marshal(record{Fingerprint: fingerprint})
	for range 2 {
		ok, err := s.rdb.SetNX(ctx, k, pending, s.lockTTL).Result()
		if err != nil {
			return Result{}, fmt.Errorf("idempotency: begin: %w", err)
		}
		if ok {
			return Result{State: Started}, nil
		}
		raw, err := s.rdb.Get(ctx, k).Bytes()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			return Result{}, fmt.Errorf("idempotency: read: %w", err)
		}
		var rec record
		if err := json.Unmarshal(raw, &rec); err != nil {
			return Result{}, fmt.Errorf("idempotency: decode: %w", err)
		}
		switch {
		case rec.Fingerprint != fingerprint:
			return Result{State: Mismatch}, nil
		case !rec.Done:
			return Result{State: InProgress}, nil
		default:
			return Result{State: Replay, Response: rec.Response}, nil
		}
	}
	return Result{State: InProgress}, nil
}

func (s *Store) Complete(ctx context.Context, team, key, fingerprint string, response []byte) error {
	b, err := json.Marshal(record{Done: true, Fingerprint: fingerprint, Response: response})
	if err != nil {
		return fmt.Errorf("idempotency: encode: %w", err)
	}
	if err := s.rdb.Set(ctx, redisKey(team, key), b, s.ttl).Err(); err != nil {
		return fmt.Errorf("idempotency: complete: %w", err)
	}
	return nil
}

func (s *Store) Release(ctx context.Context, team, key string) error {
	if err := s.rdb.Del(ctx, redisKey(team, key)).Err(); err != nil {
		return fmt.Errorf("idempotency: release: %w", err)
	}
	return nil
}

func redisKey(team, key string) string {
	sum := sha256.Sum256([]byte(key))
	return keyPrefix + "{" + team + "}:" + hex.EncodeToString(sum[:16])
}
