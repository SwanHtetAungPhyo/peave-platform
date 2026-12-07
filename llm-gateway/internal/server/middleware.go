package server

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"peave.ai.llm.gateway/internal/services/limiter"

	"peave.ai.llm.gateway/internal/api"
)

const (
	traceHeader = "X-Trace-Id"
	traceCtxKey = "trace_id"
	teamCtxKey  = "team"
	limitCtxKey = "limit"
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

// rateLimit uses the limit that auth found for the team, or else limits.
func rateLimit(rl *limiter.Limiter, limits limiter.Limits) gin.HandlerFunc {
	return func(c *gin.Context) {
		team := c.GetString(teamCtxKey)
		limit, ok := c.Value(limitCtxKey).(limiter.Limit)
		if !ok {
			limit = limits.Get(team)
		}
		d, err := rl.Allow(c.Request.Context(), team, limit, 1)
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
