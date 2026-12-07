package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-contrib/cache/persistence"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/handlers"
	"peave.ai.llm.gateway/internal/services/apikey"
	"peave.ai.llm.gateway/internal/services/limiter"
)

func engine(t *testing.T, store db.Querier) http.Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	r, err := New(&handlers.Handler{}, limiter.New(rdb), &limiter.Limits{Default: limiter.Limit{Capacity: 1000, PerSec: 1000}}, store, persistence.NewInMemoryStore(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// testStore loads the schema into its own Postgres schema and drops it after.
func testStore(t *testing.T) (*db.Queries, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("admin_test_%d", time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+name+" CASCADE")
		pool.Close()
	})
	ddl, err := os.ReadFile("../../db/schema/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"CREATE SCHEMA " + name, string(ddl)} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	return db.New(pool), pool
}

func TestAdminNeedsDatabase(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/admin/users", nil)
	r.Header.Set("Authorization", "Bearer gk_dev")
	engine(t, nil).ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("got %d: %s", w.Code, w.Body)
	}
}

func TestAdminCRUD(t *testing.T) {
	store, pool := testStore(t)
	h := engine(t, store)
	ctx := context.Background()

	if err := store.CreateTeamIfMissing(ctx, "platform"); err != nil {
		t.Fatal(err)
	}
	newKey := func(scope string) (string, string) {
		key, id, hash := apikey.New()
		if _, err := store.CreateAPIKey(ctx, db.CreateAPIKeyParams{ID: id, TeamID: "platform", Name: scope, Scope: scope, SecretHash: hash}); err != nil {
			t.Fatal(err)
		}
		return key, id
	}
	admin, adminID := newKey("admin")
	inference, _ := newKey("inference")

	callAs := func(key string, want int, method, path, body string) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		if strings.Contains(w.Body.String(), "SQLSTATE") || strings.Contains(w.Body.String(), "secret_hash") {
			t.Fatalf("%s %s leaks database details: %s", method, path, w.Body)
		}
		var out map[string]any
		if w.Body.Len() > 0 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	call := func(want int, method, path, body string) map[string]any {
		t.Helper()
		return callAs(admin, want, method, path, body)
	}

	// Access
	callAs("gk_dev", 401, "GET", "/admin/users", "")
	callAs("gk_"+adminID+"_"+strings.Repeat("A", 26), 401, "GET", "/admin/users", "")
	callAs(inference, 403, "GET", "/admin/users", "")

	// The chat lookup joins the team's limit.
	if row, err := store.GetAPIKeyWithTeam(ctx, adminID); err != nil || row.ApiKey.TeamID != "platform" || row.RequestsPerMinute != 60 {
		t.Errorf("got %+v, %v", row, err)
	}

	// Users
	ann := call(201, "POST", "/admin/users", `{"name":"Ann"}`)["id"].(string)
	bob := call(201, "POST", "/admin/users", `{"name":"Bob","is_admin":true}`)["id"].(string)
	call(400, "POST", "/admin/users", `{"name":""}`)
	call(400, "POST", "/admin/users", `{"name":"a\u0000b"}`)
	if u := call(200, "PUT", "/admin/users/"+ann, `{"name":"Anna","is_admin":true}`); u["name"] != "Anna" || u["is_admin"] != true {
		t.Errorf("got %v", u)
	}
	if u := call(200, "GET", "/admin/users/"+ann, ""); u["name"] != "Anna" {
		t.Errorf("got %v", u)
	}
	call(404, "GET", "/admin/users/nobody", "")
	call(404, "PUT", "/admin/users/nobody", `{"name":"x"}`)

	// Paging visits every user once.
	first := call(200, "GET", "/admin/users?limit=1", "")
	second := call(200, "GET", "/admin/users?limit=1&cursor="+first["next_cursor"].(string), "")
	seen := map[any]bool{}
	for _, p := range []map[string]any{first, second} {
		for _, u := range p["data"].([]any) {
			seen[u.(map[string]any)["id"]] = true
		}
	}
	if len(seen) != 2 || second["next_cursor"] != nil {
		t.Errorf("seen %v, last page %v", seen, second)
	}

	// Teams
	settings := call(200, "PUT", "/admin/teams/acme", `{"name":"Acme"}`)["settings"].(map[string]any)
	if _, limited := settings["allowed_models"]; limited || settings["requests_per_minute"] != 60.0 {
		t.Errorf("defaults: got %v", settings)
	}
	call(200, "PUT", "/admin/teams/acme", `{"name":"Acme","requests_per_minute":5,"allowed_models":[]}`)
	settings = call(200, "GET", "/admin/teams/acme", "")["settings"].(map[string]any)
	if m, ok := settings["allowed_models"].([]any); !ok || len(m) != 0 || settings["requests_per_minute"] != 5.0 {
		t.Errorf("an empty list must stay different from no list: %v", settings)
	}
	call(400, "PUT", "/admin/teams/Bad_ID", `{"name":"x"}`)
	if l := call(200, "GET", "/admin/teams", "")["data"].([]any); len(l) != 2 {
		t.Errorf("got %v", l)
	}

	// Members
	member := "/admin/teams/acme/members/" + ann
	call(404, "GET", member, "")
	added := call(200, "PUT", member, `{"position":"engineer"}`)
	changed := call(200, "PUT", member, `{"position":"lead","is_active_member":false}`)
	if added["is_active_member"] != true || changed["is_active_member"] != false || changed["position"] != "lead" || added["relation_id"] != changed["relation_id"] {
		t.Errorf("got %v then %v", added, changed)
	}
	call(404, "PUT", "/admin/teams/acme/members/nobody", `{"position":"x"}`)
	call(404, "PUT", "/admin/teams/none/members/"+ann, `{"position":"x"}`)
	call(404, "GET", "/admin/teams/none/members", "")
	call(200, "PUT", "/admin/teams/acme/members/"+bob, `{"position":"engineer"}`)
	call(204, "DELETE", "/admin/users/"+bob, "")
	call(404, "DELETE", "/admin/users/"+bob, "")
	if l := call(200, "GET", "/admin/teams/acme/members", "")["data"].([]any); len(l) != 1 {
		t.Errorf("a deleted user must leave the team: %v", l)
	}
	call(204, "DELETE", member, "")
	call(404, "DELETE", member, "")

	// Keys
	call(404, "POST", "/admin/keys", `{"team_id":"none","name":"k","scope":"admin"}`)
	call(400, "POST", "/admin/keys", `{"team_id":"acme","name":"k","scope":"root"}`)
	call(400, "POST", "/admin/keys", `{"team_id":"acme","name":"k","scope":"admin","expires_at":"2020-01-01T00:00:00Z"}`)
	created := call(201, "POST", "/admin/keys", `{"team_id":"acme","name":"k","scope":"admin"}`)
	secret, keyPath := created["secret"].(string), "/admin/keys/"+created["key"].(map[string]any)["id"].(string)
	callAs(secret, 200, "GET", "/admin/users", "")
	if k := call(200, "GET", keyPath, ""); k["last_used_at"] == nil || k["secret"] != nil {
		t.Errorf("got %v", k)
	}
	if l := call(200, "GET", "/admin/keys?team_id=acme", "")["data"].([]any); len(l) != 1 {
		t.Errorf("got %v", l)
	}
	call(200, "PUT", keyPath, `{"name":"renamed","expires_at":"2020-01-01T00:00:00Z"}`)
	callAs(secret, 401, "GET", "/admin/users", "")
	if k := call(200, "PUT", keyPath, `{"name":"renamed"}`); k["expires_at"] != nil || k["name"] != "renamed" {
		t.Errorf("got %v", k)
	}
	callAs(secret, 200, "GET", "/admin/users", "")

	// A team with a live key cannot be deleted.
	call(409, "DELETE", "/admin/teams/acme", "")
	call(204, "DELETE", keyPath, "")
	call(204, "DELETE", keyPath, "")
	callAs(secret, 401, "GET", "/admin/users", "")
	call(200, "PUT", keyPath, `{"name":"still revoked"}`)
	callAs(secret, 401, "GET", "/admin/users", "")
	call(204, "DELETE", "/admin/teams/acme", "")
	call(404, "DELETE", "/admin/teams/acme", "")
	call(404, "GET", keyPath, "")

	// Unexpected database errors stay private.
	if _, err := pool.Exec(ctx, "ALTER TABLE users RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	if e := call(500, "GET", "/admin/users", "")["error"].(map[string]any); e["message"] != "internal error" {
		t.Errorf("got %v", e)
	}
}
