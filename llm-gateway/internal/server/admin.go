package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"peave.ai.llm.gateway/internal/adminapi"
	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/handlers"
	"peave.ai.llm.gateway/internal/services/adminsession"
	"peave.ai.llm.gateway/internal/services/limiter"
)

const (
	loginPath       = "/admin/login"
	loginsPerMinute = 30
)

// registerAdmin adds the /admin routes. A nil store turns them off.
func registerAdmin(r *gin.Engine, store db.Querier, rl *limiter.Limiter, limits limiter.Limits) error {
	spec, err := adminapi.GetSpec()
	if err != nil {
		return fmt.Errorf("load embedded admin openapi spec: %w", err)
	}
	g := r.Group("", traceID(), adminAuth(store), rateLimit(rl, limits), limitBody, validate(spec))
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

// adminAuth accepts only the sessions of signed-in admins, and never API keys.
// Postgres is read every time, so signing out works at once.
func adminAuth(store db.Querier) gin.HandlerFunc {
	return func(c *gin.Context) {
		if store == nil {
			abortError(c, http.StatusServiceUnavailable, "unavailable", "admin endpoints need a database")
			return
		}
		if c.FullPath() == loginPath {
			// One limit for all sign-ins slows down password guessing, and bounds
			// the time spent on hashing.
			c.Set(teamCtxKey, "login:admin")
			c.Set(limitCtxKey, limiter.Limit{Capacity: loginsPerMinute, PerSec: loginsPerMinute / 60.0})
			c.Next()
			return
		}
		token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		hash := adminsession.Hash(token)
		userID, err := store.GetAdminSessionUser(c.Request.Context(), hash)
		if errors.Is(err, pgx.ErrNoRows) {
			abortError(c, http.StatusUnauthorized, "authentication_error", "sign in as an admin first")
			return
		}
		if err != nil {
			adminError(c, err)
			return
		}
		c.Request = c.Request.WithContext(adminsession.With(c.Request.Context(), userID, hash))
		c.Set(teamCtxKey, "admin:"+userID)
		c.Next()
	}
}
