package server

import (
	"fmt"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"peave.ai.llm.gateway/internal/services/limiter"

	"peave.ai.llm.gateway/internal/api"
)

// New builds the gin engine with the generated routes registered on it.
//
// Middleware order: trace -> auth -> OpenAPI validation -> strict handler.
func New(h api.StrictServerInterface, rl *limiter.Limiter, limit *limiter.Limits) (*gin.Engine, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load embedded openapi spec: %w", err)
	}
	// The validator matches the Host header against `servers`; clear it so
	// requests are matched on path only.
	spec.Servers = nil

	r := gin.New()
	// Cancel model calls when the client disconnects.
	r.ContextWithFallback = true
	r.Use(gin.Logger(), gin.Recovery())

	// Unauthenticated, outside the OpenAPI spec: for load balancers / k8s probes.
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v := r.Group("",
		traceID(),
		auth(),
		rateLimit(rl, *limit),
		ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{
			Options: openapi3filter.Options{
				// auth() already checked the key; skip the validator's own security check.
				AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			},
			ErrorHandler: func(c *gin.Context, msg string, status int) {
				errType := "invalid_request_error"
				if status == http.StatusNotFound {
					errType = "not_found"
				}
				abortError(c, status, errType, msg)
			},
		}),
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

	return r, nil
}
