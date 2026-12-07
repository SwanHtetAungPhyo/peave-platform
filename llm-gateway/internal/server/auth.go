package server

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-contrib/cache/persistence"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/services/apikey"
	"peave.ai.llm.gateway/internal/services/limiter"
)

// auth accepts stored, live keys, and takes the team and its request limit from
// the key, so a caller cannot choose them.
//
// Keys are read from memory, or from Postgres and then remembered. A revoked key
// or an old limit therefore lasts until the cached copy expires.
func auth(store db.Querier, memCache *persistence.InMemoryStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		unauthorized := func() {
			abortError(c, http.StatusUnauthorized, "authentication_error", "missing or invalid gateway key")
		}
		unavailable := func() {
			abortError(c, http.StatusServiceUnavailable, "unavailable", "the gateway cannot check keys right now")
		}
		token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		id, secret, ok := apikey.Parse(token)
		if !ok {
			unauthorized()
			return
		}

		ctx := c.Request.Context()
		var row db.GetAPIKeyWithTeamRow
		cached := memCache.Get(id, &row) == nil
		if !cached {
			if store == nil {
				unavailable()
				return
			}
			var err error
			row, err = store.GetAPIKeyWithTeam(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				unauthorized()
				return
			}
			if err != nil {
				log.Printf("auth: cannot read key: trace=%s: %v", c.GetString(traceCtxKey), err)
				unavailable()
				return
			}
		}
		// Cached keys need this too: the cache finds them by ID, not by secret.
		if !apikey.Usable(row.ApiKey, secret) {
			unauthorized()
			return
		}
		if !cached {
			if err := memCache.Set(id, row, persistence.DEFAULT); err != nil {
				log.Printf("auth: cannot cache key: %v", err)
			}
			if err := store.TouchAPIKey(ctx, id); err != nil {
				log.Printf("auth: cannot record key use: %v", err)
			}
		}

		perMinute := float64(row.RequestsPerMinute)
		c.Set(teamCtxKey, row.ApiKey.TeamID)
		c.Set(limitCtxKey, limiter.Limit{Capacity: perMinute, PerSec: perMinute / 60})
		c.Next()
	}
}
