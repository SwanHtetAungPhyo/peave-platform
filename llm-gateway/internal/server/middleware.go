package server

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"peave.ai.llm.gateway/internal/services/limiter"

	"peave.ai.llm.gateway/internal/api"
)

const (
	traceHeader = "X-Trace-Id"
	traceCtxKey = "trace_id"
	teamCtxKey  = "team"
)

// traceID uses the caller's X-Trace-Id or generates one, writes it back onto
// the request (so the handler sees it in Params.XTraceId) and the response.
func traceID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(traceHeader)
		if id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = "tr_" + hex.EncodeToString(b) // must match the spec pattern ^tr_[A-Za-z0-9]+$
			c.Request.Header.Set(traceHeader, id)
		}
		c.Set(traceCtxKey, id)
		c.Header(traceHeader, id)
		c.Next()
	}
}

// auth is a placeholder bearer check. Replace the prefix check with a real
// key lookup and stash the resolved key/team on the context for handlers.
func auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		teamName := c.GetHeader("X-Team-Id")
		if !ok || !strings.HasPrefix(token, "gk_") {
			abortError(c, http.StatusUnauthorized, "authentication_error", "missing or invalid gateway key")
			return
		}
		// TODO: look up token, c.Set("gateway_key", key)
		c.Set(teamCtxKey, teamName)
		c.Next()
	}
}

// abortError writes the spec's Error shape and stops the chain.
func abortError(c *gin.Context, status int, errType, msg string) {
	var body api.Error
	body.Error.Type = errType
	body.Error.Message = msg
	if id := c.GetString(traceCtxKey); id != "" {
		body.Error.TraceId = &id
	}
	c.AbortWithStatusJSON(status, body)
}

func rateLimit(rl *limiter.Limiter, limits limiter.Limits) gin.HandlerFunc {
	return func(c *gin.Context) {
		team := c.GetString(teamCtxKey)
		d, err := rl.Allow(c.Request.Context(), team, limits.Get(team), 1)
		if err != nil {
			// d is the in-memory fallback's answer; keep serving.
			log.Printf("ratelimit: redis unavailable, using local bucket: %v", err)
		}
		c.Header("X-RateLimit-Limit", strconv.FormatInt(d.Limit, 10))
		c.Header("X-RateLimit-Remaining", strconv.FormatInt(d.Remaining, 10))
		if !d.Allowed {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(d.RetryAfter.Seconds()))))
			abortError(c, http.StatusTooManyRequests, "rate_limit_error", "rate limit exceeded")
			return
		}
		c.Next()
	}
}
