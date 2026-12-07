package server

import (
	"fmt"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-contrib/cache/persistence"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"peave.ai.llm.gateway/internal/services/limiter"

	"peave.ai.llm.gateway/internal/api"
	"peave.ai.llm.gateway/internal/db"
)

// New builds the gin engine with the generated routes registered on it.
//
// Without a store, chat and /admin return 503. memCache holds recently used chat keys.
//
// Middleware order: trace -> auth -> rate limit -> OpenAPI validation -> strict handler.
func New(h api.StrictServerInterface, rl *limiter.Limiter, limit *limiter.Limits, store db.Querier, memCache *persistence.InMemoryStore) (*gin.Engine, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load embedded openapi spec: %w", err)
	}

	r := gin.New()
	r.ContextWithFallback = true

	r.Use(gin.Logger(), gin.Recovery())

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v := r.Group("",
		traceID(),
		auth(store, memCache),
		rateLimit(rl, *limit),
		limitBody,
		validate(spec),
	)

	strict := api.NewStrictHandlerWithOptions(h, nil, api.StrictGinServerOptions{
		RequestErrorHandlerFunc: func(c *gin.Context, err error) {
			abortError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		},
		HandlerErrorFunc: func(c *gin.Context, err error) {
			abortError(c, http.StatusInternalServerError, "internal_error", err.Error())
		},
		ResponseErrorHandlerFunc: func(c *gin.Context, err error) {
			abortError(c, http.StatusInternalServerError, "internal_error", err.Error())
		},
	})
	api.RegisterHandlers(v, strict)

	if err := registerAdmin(r, store, rl, *limit); err != nil {
		return nil, err
	}
	return r, nil
}

// validate checks requests against spec.
func validate(spec *openapi3.T) gin.HandlerFunc {
	// The validator matches the Host header against `servers`; clear it so
	// requests are matched on path only.
	spec.Servers = nil
	return ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{
		Options: openapi3filter.Options{
			// The auth middleware already checked the key; skip the validator's own security check.
			AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
		},
		ErrorHandler: func(c *gin.Context, msg string, status int) {
			errType := "invalid_request_error"
			if status == http.StatusNotFound {
				errType = "not_found"
			}
			abortError(c, status, errType, msg)
		},
	})
}
