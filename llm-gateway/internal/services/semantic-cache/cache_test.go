package semantic_cache

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func unit(dims int, hot ...int) []float32 {
	v := make([]float32, dims)
	for _, i := range hot {
		v[i] = 1
	}
	return normalize(v)
}

func TestCacheRedis(t *testing.T) {
	addr := os.Getenv("SEMCACHE_REDIS_ADDR")
	if addr == "" {
		t.Skip("set SEMCACHE_REDIS_ADDR to a Redis 8 / Redis Stack instance")
	}
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	const dims = 8
	c := NewCache(nil, "test", dims, rdb, time.Minute, 0.95)
	otherModel := NewCache(nil, "test-other", dims, rdb, time.Minute, 0.95)
	otherDims := NewCache(nil, "test", 2*dims, rdb, time.Minute, 0.95)
	drop := func() {
		for _, sc := range []*Cache{c, otherModel, otherDims} {
			rdb.FTDropIndexWithArgs(ctx, sc.indexName, &redis.FTDropIndexOptions{DeleteDocs: true})
		}
	}
	drop()
	t.Cleanup(func() {
		drop()
		rdb.Close()
	})
	if err := c.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureIndex(ctx); err != nil {
		t.Fatalf("second EnsureIndex should be a no-op: %v", err)
	}

	acme := Scope{TeamID: "acme", Model: "gpt", Context: "sys-a"}
	if err := c.Put(ctx, &CachePutInput{Scope: acme, UserID: "u1", Response: "cached answer", Embedding: unit(dims, 0)}); err != nil {
		t.Fatal(err)
	}

	hit, err := c.search(ctx, acme, unit(dims, 0))
	if err != nil || hit == nil || hit.Response != "cached answer" || hit.Similarity < 0.999 {
		t.Fatalf("exact match: hit=%+v err=%v", hit, err)
	}

	near := unit(dims, 0)
	near[1] = 0.2
	if hit, err := c.search(ctx, acme, normalize(near)); err != nil || hit == nil {
		t.Fatalf("near match should hit: hit=%+v err=%v", hit, err)
	}

	if hit, err := c.search(ctx, acme, unit(dims, 3)); err != nil || hit != nil {
		t.Fatalf("unrelated prompt should miss: hit=%+v err=%v", hit, err)
	}

	other := Scope{TeamID: "globex", Model: "gpt", Context: "sys-a"}
	if hit, err := c.search(ctx, other, unit(dims, 0)); err != nil || hit != nil {
		t.Fatalf("other team must not see acme's entry: hit=%+v err=%v", hit, err)
	}

	keys, _ := rdb.Keys(ctx, c.keyPrefix+"*").Result()
	if len(keys) != 1 {
		t.Fatalf("want 1 key, got %v", keys)
	}
	if ttl := rdb.TTL(ctx, keys[0]).Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("ttl not set: %v", ttl)
	}

	if err := otherModel.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if hit, err := otherModel.search(ctx, acme, unit(dims, 0)); err != nil || hit != nil {
		t.Fatalf("other embedding model must not see the entry: hit=%+v err=%v", hit, err)
	}

	if err := otherDims.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if err := otherDims.Put(ctx, &CachePutInput{Scope: acme, Response: "wide answer", Embedding: unit(2*dims, 0)}); err != nil {
		t.Fatal(err)
	}
	if hit, err := otherDims.search(ctx, acme, unit(2*dims, 0)); err != nil || hit == nil || hit.Response != "wide answer" {
		t.Fatalf("changed dimensions should still work: hit=%+v err=%v", hit, err)
	}
}
