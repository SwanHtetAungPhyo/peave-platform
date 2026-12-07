package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"peave.ai.llm.gateway/internal/adminapi"
	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/handlers"
	"peave.ai.llm.gateway/internal/services/apikey"
	"peave.ai.llm.gateway/internal/services/limiter"
)

// registerAdmin adds the /admin routes. A nil store turns them off.
func registerAdmin(r *gin.Engine, store db.Querier, rl *limiter.Limiter, limits limiter.Limits) error {
	spec, err := adminapi.GetSpec()
	if err != nil {
		return fmt.Errorf("load embedded admin openapi spec: %w", err)
	}
	g := r.Group("", traceID(), adminAuth(store), rateLimit(rl, limits), validate(spec))
	adminapi.RegisterHandlers(g, adminapi.NewStrictHandlerWithOptions(&handlers.Admin{DB: store}, nil, adminapi.StrictGinServerOptions{
		RequestErrorHandlerFunc: func(c *gin.Context, err error) {
			abortError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		},
		HandlerErrorFunc:         adminError,
		ResponseErrorHandlerFunc: adminError,
	}))
	return nil
}

// adminError hides unexpected errors, which can contain database details.
func adminError(c *gin.Context, err error) {
	if e, ok := errors.AsType[*handlers.StatusError](err); ok {
		abortError(c, e.Status, e.Type, e.Message)
		return
	}
	log.Printf("admin: %s %s trace=%s: %v", c.Request.Method, c.FullPath(), c.GetString(traceCtxKey), err)
	abortError(c, http.StatusInternalServerError, "internal_error", "internal error")
}

// adminAuth accepts only stored, live keys with the admin scope.
func adminAuth(store db.Querier) gin.HandlerFunc {
	return func(c *gin.Context) {
		if store == nil {
			abortError(c, http.StatusServiceUnavailable, "unavailable", "admin endpoints need a database")
			return
		}
		unauthorized := func() {
			abortError(c, http.StatusUnauthorized, "authentication_error", "missing or invalid gateway key")
		}
		token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		id, secret, ok := apikey.Parse(token)
		if !ok {
			unauthorized()
			return
		}
		ctx := c.Request.Context()
		key, err := store.GetAPIKey(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			adminError(c, err)
			return
		}
		if err != nil || !apikey.Matches(secret, key.SecretHash) || key.RevokedAt != nil ||
			(key.ExpiresAt != nil && !key.ExpiresAt.After(time.Now())) {
			unauthorized()
			return
		}
		if key.Scope != string(adminapi.Admin) {
			abortError(c, http.StatusForbidden, "permission_error", "this needs a key with the admin scope")
			return
		}
		if err := store.TouchAPIKey(ctx, id); err != nil {
			log.Printf("admin: cannot record key use: %v", err)
		}
		// Each admin key has its own rate limit, apart from its team's chat limit.
		c.Set(teamCtxKey, "admin:"+id)
		c.Next()
	}
}
