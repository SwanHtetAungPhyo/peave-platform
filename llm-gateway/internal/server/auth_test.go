package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-contrib/cache/persistence"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/services/apikey"
	"peave.ai.llm.gateway/internal/services/limiter"
)

// fakeKeys is a key table in memory.
type fakeKeys struct {
	db.Querier
	rows          map[string]db.GetAPIKeyWithTeamRow
	gets, touches int
	err           error
}

func newFakeKeys() *fakeKeys { return &fakeKeys{rows: map[string]db.GetAPIKeyWithTeamRow{}} }

// add stores a new key and returns it.
func (f *fakeKeys) add(team string, perMinute int32, expires *time.Time) string {
	key, id, hash := apikey.New()
	f.rows[id] = db.GetAPIKeyWithTeamRow{
		ApiKey:            db.ApiKey{ID: id, TeamID: team, SecretHash: hash, ExpiresAt: expires},
		RequestsPerMinute: perMinute,
	}
	return key
}

func (f *fakeKeys) GetAPIKeyWithTeam(_ context.Context, id string) (db.GetAPIKeyWithTeamRow, error) {
	f.gets++
	if f.err != nil {
		return db.GetAPIKeyWithTeamRow{}, f.err
	}
	row, ok := f.rows[id]
	if !ok {
		return row, pgx.ErrNoRows
	}
	return row, nil
}

func (f *fakeKeys) TouchAPIKey(context.Context, string) error {
	f.touches++
	return nil
}

// whoami runs the auth and rate limit middleware, then answers with the team.
func whoami(t *testing.T, store db.Querier) (get func(key string) (int, string), mem *persistence.InMemoryStore) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	mem = persistence.NewInMemoryStore(time.Minute)
	r := gin.New()
	r.GET("/", auth(store, mem), rateLimit(limiter.New(rdb), limiter.Limits{}), func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(teamCtxKey))
	})
	return func(key string) (int, string) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Team-Id", "victim") // must have no effect
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}, mem
}

func TestKeyIsReadOnceThenCached(t *testing.T) {
	store := newFakeKeys()
	key := store.add("acme", 100, nil)
	get, mem := whoami(t, store)
	for range 3 {
		if code, team := get(key); code != http.StatusOK || team != "acme" {
			t.Fatalf("got %d %q", code, team)
		}
	}
	if store.gets != 1 || store.touches != 1 {
		t.Errorf("gets=%d touches=%d, want 1 and 1", store.gets, store.touches)
	}
	// Knowing a cached key's ID is not enough.
	if code, _ := get(key[:len(key)-26] + strings.Repeat("A", 26)); code != http.StatusUnauthorized {
		t.Errorf("wrong secret: got %d", code)
	}

	// A revoked key stops working once its cached copy is gone.
	now := time.Now()
	for id, row := range store.rows {
		row.ApiKey.RevokedAt = &now
		store.rows[id] = row
	}
	_ = mem.Flush()
	if code, _ := get(key); code != http.StatusUnauthorized {
		t.Errorf("revoked: got %d", code)
	}
}

func TestRejectedKeys(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	store, down := newFakeKeys(), newFakeKeys()
	down.err = errors.New("down")
	unknown := newFakeKeys().add("acme", 100, nil)
	for name, tc := range map[string]struct {
		store db.Querier
		key   string
		want  int
	}{
		"missing":       {store, "", http.StatusUnauthorized},
		"malformed":     {store, "gk_dev", http.StatusUnauthorized},
		"unknown":       {store, unknown, http.StatusUnauthorized},
		"expired":       {store, store.add("acme", 100, &past), http.StatusUnauthorized},
		"database down": {down, unknown, http.StatusServiceUnavailable},
		"no database":   {nil, unknown, http.StatusServiceUnavailable},
	} {
		get, _ := whoami(t, tc.store)
		if code, _ := get(tc.key); code != tc.want {
			t.Errorf("%s: got %d, want %d", name, code, tc.want)
		}
	}
}

func TestLimitIsSharedByTheTeamsKeys(t *testing.T) {
	store := newFakeKeys()
	a, b, other := store.add("acme", 2, nil), store.add("acme", 2, nil), store.add("globex", 2, nil)
	get, _ := whoami(t, store)
	for i, tc := range []struct {
		key  string
		want int
	}{{a, 200}, {b, 200}, {a, 429}, {b, 429}, {other, 200}} {
		if code, _ := get(tc.key); code != tc.want {
			t.Errorf("request %d: got %d, want %d", i+1, code, tc.want)
		}
	}
}

func TestLargeBodiesAreRejected(t *testing.T) {
	store := newFakeKeys()
	key := store.add("acme", 100, nil)
	h := engine(t, store)
	for _, path := range []string{"/v1/chat/completions", "/admin/login"} {
		for size, want := range map[int]int{10: http.StatusBadRequest, maxBodyBytes + 1: http.StatusRequestEntityTooLarge} {
			r := httptest.NewRequest("POST", path, strings.NewReader(strings.Repeat("a", size)))
			r.Header.Set("Authorization", "Bearer "+key)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != want {
				t.Errorf("%s with %d bytes: got %d, want %d", path, size, w.Code, want)
			}
		}
	}
}

type brokenHandler struct{ api.StrictServerInterface }

func (brokenHandler) CreateChatCompletion(context.Context, api.CreateChatCompletionRequestObject) (api.CreateChatCompletionResponseObject, error) {
	return nil, errors.New("dial 10.0.0.7: secret detail")
}

func TestUnexpectedErrorsStayPrivate(t *testing.T) {
	store := newFakeKeys()
	key := store.add("acme", 100, nil)
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	h, err := New(brokenHandler{}, limiter.New(rdb), &limiter.Limits{}, store, persistence.NewInMemoryStore(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != http.StatusInternalServerError || strings.Contains(body, "secret") || !strings.Contains(body, `"trace_id":"tr_`) {
		t.Errorf("got %d: %s", w.Code, body)
	}
}
