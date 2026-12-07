package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"peave.ai.llm.gateway/internal/services/limiter"

	"peave.ai.llm.gateway/internal/api"
)

const (
	traceHeader  = "X-Trace-Id"
	traceCtxKey  = "trace_id"
	teamCtxKey   = "team"
	limitCtxKey  = "limit"
	maxBodyBytes = 2 << 20

	statusClientClosed = 499 // only for the log, as in nginx
)

func limitBody(c *gin.Context) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		abortError(c, http.StatusRequestEntityTooLarge, "invalid_request_error", "the request body is larger than 2 MB")
		return
	}

	if err != nil {
		abortError(c, http.StatusBadRequest, "invalid_request_error", "cannot read the request body")
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Next()
}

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

// internalError logs err and hides it from the caller, because it can contain
// internal details. The trace ID connects the two.
func internalError(c *gin.Context, err error) {
	if c.Request.Context().Err() != nil {
		c.AbortWithStatus(statusClientClosed) // nobody is left to answer
		return
	}
	log.Printf("internal error: %s %s trace=%s: %v", c.Request.Method, c.FullPath(), c.GetString(traceCtxKey), err)
	abortError(c, http.StatusInternalServerError, "internal_error", "internal error")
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
