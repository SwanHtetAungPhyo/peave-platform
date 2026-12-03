package limiter

import (
	"context"
	_ "embed"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/time/rate"
)

//go:embed token_bucket.lua
var tokenBucketLua string

var tokenBucket = redis.NewScript(tokenBucketLua)

type Limit struct {
	Capacity, PerSec float64
}

type Limits struct {
	Default Limit
	PerTeam map[string]Limit
}

func (l Limits) Get(team string) Limit {
	if v, ok := l.PerTeam[team]; ok {
		return v
	}
	return l.Default
}

type (
	Decision struct {
		Allowed    bool
		Limit      int64
		Remaining  int64
		RetryAfter time.Duration
	}
	Limiter struct {
		rdb   redis.Scripter
		local *localLimiter
	}
	localLimiter struct {
		mu sync.Mutex
		m  map[string]*rate.Limiter
	}
)

func New(rdb redis.Scripter) *Limiter {
	return &Limiter{
		rdb: rdb,
		local: &localLimiter{
			m: map[string]*rate.Limiter{},
		},
	}
}
func (l *Limiter) Allow(ctx context.Context, team string, lim Limit, cost int) (Decision, error) {
	key := "rl:{" + team + "}:req"
	res, err := tokenBucket.Run(ctx, l.rdb, []string{key},
		lim.Capacity, lim.PerSec, cost).Int64Slice()
	if err != nil {
		return l.local.Allow(team, lim, cost), err
	}
	return Decision{
		Allowed:    res[0] == 1,
		Limit:      int64(lim.Capacity),
		Remaining:  res[1],
		RetryAfter: time.Duration(res[2]) * time.Millisecond,
	}, nil

}
func (l *localLimiter) Allow(team string, lim Limit, cost int) Decision {
	l.mu.Lock()
	rl, ok := l.m[team]
	if !ok || rl.Burst() != int(lim.Capacity) || float64(rl.Limit()) != lim.PerSec {
		rl = rate.NewLimiter(rate.Limit(lim.PerSec), int(lim.Capacity))
		l.m[team] = rl
	}

	l.mu.Unlock()

	now := time.Now()
	d := Decision{
		Limit: int64(lim.Capacity),
	}
	r := rl.ReserveN(now, cost)
	switch delay := r.DelayFrom(now); {
	case !r.OK():
		d.RetryAfter = time.Second
	case delay > 0:
		r.CancelAt(now)
		d.RetryAfter = delay
	default:
		d.Allowed = true
	}
	d.Remaining = int64(math.Max(0, math.Floor(rl.TokensAt(now))))
	return d
}
