package main

import (
	"context"
	"maps"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisLogin(t *testing.T) {
	srv := miniredis.RunT(t)
	srv.RequireAuth("default-pass")
	srv.RequireUserAuth("gateway", "user-pass")
	t.Setenv("REDIS_ADDR", srv.Addr())
	for name, tc := range map[string]struct {
		user, pass string
		ok         bool
	}{
		"default user":   {"", "default-pass", true},
		"named user":     {"gateway", "user-pass", true},
		"wrong password": {"gateway", "nope", false},
		"no password":    {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("REDIS_USERNAME", tc.user)
			t.Setenv("REDIS_PASSWORD", tc.pass)
			rdb := redis.NewClient(redisOptions())
			defer rdb.Close()
			if err := rdb.Ping(context.Background()).Err(); (err == nil) != tc.ok {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestRedisTLS(t *testing.T) {
	for value, want := range map[string]bool{"": false, "false": false, "true": true} {
		t.Setenv("REDIS_TLS", value)
		if got := redisOptions().TLSConfig != nil; got != want {
			t.Errorf("REDIS_TLS=%q: TLS %v, want %v", value, got, want)
		}
	}
}

func TestModelMap(t *testing.T) {
	t.Setenv("MODEL_ALIASES", "smart=gemini-x, fast = glm-y,")
	got := modelMap("MODEL_ALIASES")
	if want := map[string]string{"smart": "gemini-x", "fast": "glm-y"}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	t.Setenv("MODEL_ALIASES", "")
	if got := modelMap("MODEL_ALIASES"); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}
