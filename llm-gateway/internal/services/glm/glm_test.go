package glm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"peave.ai.llm.gateway/internal/services/connector"
)

func connect(t *testing.T, h http.HandlerFunc) *Connector {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(srv.Client(), srv.URL+"/v4/", "test-key")
}

func sse(events ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for _, e := range events {
			fmt.Fprintf(w, "data: %s\n\n", e)
		}
	}
}

func fail(status int, code string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"error":{"code":%s,"message":"m"}}`, code)
	}
}

func end(reason string) string {
	return `{"choices":[{"delta":{"content":""},"finish_reason":"` + reason + `"}],"usage":{"prompt_tokens":3,"completion_tokens":7}}`
}

const hel = `{"choices":[{"delta":{"content":"Hel"},"finish_reason":null}]}`

var hello = connector.Request{Model: "glm-test", Message: []connector.Message{{Role: connector.User, Text: "hi"}}}

func TestStream(t *testing.T) {
	const thought = `{"choices":[{"delta":{"reasoning_content":"hmm"}}]}`
	usage := &connector.Usage{PromptTokens: 3, CompleteToken: 7}
	for name, tc := range map[string]struct {
		h      http.HandlerFunc
		events []connector.Event
		err    error
	}{
		"text":           {sse(thought, hel, `{"choices":[{"delta":{"content":"lo"}}]}`, end("stop"), "[DONE]"), []connector.Event{{Text: "Hel"}, {Text: "lo"}, {Finish: connector.Stop, Usage: usage}}, nil},
		"late usage":     {sse(`{"choices":[{"finish_reason":"length"}]}`, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":7}}`, "[DONE]"), []connector.Event{{Finish: connector.Length, Usage: usage}}, nil},
		"unsafe answer":  {sse(end("sensitive"), "[DONE]"), []connector.Event{{Finish: connector.Filtered, Usage: usage}}, nil},
		"unsafe prompt":  {fail(400, `"1301"`), []connector.Event{{Finish: connector.Filtered}}, nil},
		"window ran out": {sse(hel, end("model_context_window_exceeded")), []connector.Event{{Text: "Hel"}, {Finish: connector.Length, Usage: usage}}, nil},
		"cut off":        {sse(hel), []connector.Event{{Text: "Hel"}}, connector.ErrIncomplete},
		"done too early": {sse(hel, "[DONE]"), []connector.Event{{Text: "Hel"}}, connector.ErrIncomplete},
	} {
		t.Run(name, func(t *testing.T) {
			var got []connector.Event
			var last error
			for ev, err := range connect(t, tc.h).Stream(context.Background(), hello) {
				if err != nil {
					last = err
					continue
				}
				got = append(got, ev)
			}
			if !reflect.DeepEqual(got, tc.events) || !errors.Is(last, tc.err) {
				t.Fatalf("got %+v, %v", got, last)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		kind connector.Kind
		wait time.Duration
	}{
		"rate limited":   {fail(429, `"1302"`), connector.RateLimited, 7 * time.Second},
		"usage limit":    {fail(429, `1308`), connector.RateLimited, 7 * time.Second},
		"no balance":     {fail(429, `"1113"`), connector.Unauthorized, 0},
		"wrong key type": {fail(429, `"1315"`), connector.Unauthorized, 0},
		"overloaded":     {fail(429, `"1305"`), connector.Unavailable, 0},
		"bad key":        {fail(401, `"1000"`), connector.Unauthorized, 0},
		"too long":       {fail(400, `"1261"`), connector.ContextTooLong, 0},
		"no model":       {fail(400, `"1211"`), connector.InvalidRequest, 0},
		"server error":   {fail(500, `"1234"`), connector.Unavailable, 0},
		"not json": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(502)
			io.WriteString(w, "<html>")
		}, connector.Unavailable, 0},
		"window full":    {sse(end("model_context_window_exceeded")), connector.ContextTooLong, 0},
		"network error":  {sse(hel, end("network_error")), connector.Unavailable, 0},
		"error event":    {sse(hel, `{"error":{"code":"1234","message":"m"}}`), connector.Unavailable, 0},
		"garbled stream": {sse("{"), connector.Unavailable, 0},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := connector.Collect(connect(t, tc.h).Stream(context.Background(), hello))
			var ce *connector.Error
			if !errors.As(err, &ce) || ce.Kind != tc.kind || ce.RetryAfter != tc.wait {
				t.Fatalf("got %#v", err)
			}
		})
	}
}

func TestRequest(t *testing.T) {
	var got, path, auth string
	c := connect(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got, path, auth = string(raw), r.URL.Path, r.Header.Get("Authorization")
		sse(end("stop"))(w, r)
	})
	temp := 0.0
	if _, err := connector.Collect(c.Stream(context.Background(), connector.Request{
		Model: "glm-test", MaxToken: 50, Temperature: &temp,
		Message: []connector.Message{{Role: connector.System, Text: "s"}, {Role: connector.User, Text: "u"}, {Role: connector.Assistant, Text: "a"}},
	})); err != nil {
		t.Fatal(err)
	}
	want := `{"model":"glm-test","messages":[{"role":"system","content":"s"},{"role":"user","content":"u"},{"role":"assistant","content":"a"}],"stream":true,"max_tokens":50,"temperature":0}`
	if got != want || path != "/v4/chat/completions" || auth != "Bearer test-key" {
		t.Fatalf("got %s %s %s", path, auth, got)
	}
}

func TestRejectsBeforeCalling(t *testing.T) {
	c := connect(t, func(http.ResponseWriter, *http.Request) { t.Error("provider was called") })
	for name, change := range map[string]func(*connector.Request){
		"tools":       func(r *connector.Request) { r.Tools = []connector.Tool{{Name: "x"}} },
		"tool role":   func(r *connector.Request) { r.Message = []connector.Message{{Role: connector.ToolRole}} },
		"no messages": func(r *connector.Request) { r.Message = nil },
		"schema":      func(r *connector.Request) { r.OutPutSchema = json.RawMessage(`{}`) },
		"max tokens":  func(r *connector.Request) { r.MaxToken = -1 },
	} {
		req := hello
		change(&req)
		_, err := connector.Collect(c.Stream(context.Background(), req))
		var ce *connector.Error
		if !errors.As(err, &ce) || ce.Kind != connector.InvalidRequest {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// Stopping must close the provider connection, whichever way the caller stops.
func TestStoppingReleasesProvider(t *testing.T) {
	for _, how := range []string{"cancel", "break"} {
		t.Run(how, func(t *testing.T) {
			closed := make(chan struct{})
			c := connect(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				sse(hel)(w, r)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				close(closed)
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var last error
			for _, err := range c.Stream(ctx, hello) {
				if last = err; err != nil || how == "break" {
					break
				}
				cancel()
			}
			if how == "cancel" && !errors.Is(last, context.Canceled) {
				t.Errorf("got %v, want context.Canceled", last)
			}
			select {
			case <-closed:
			case <-time.After(2 * time.Second):
				t.Fatal("provider connection still open")
			}
		})
	}
}

func TestErrorTextOmitsKey(t *testing.T) {
	c := New(http.DefaultClient, "http://127.0.0.1:1", "test-key")
	_, err := connector.Collect(c.Stream(context.Background(), hello))
	var ce *connector.Error
	if !errors.As(err, &ce) || strings.Contains(ce.Err.Error(), "test-key") {
		t.Fatalf("got %v", err)
	}
}

func TestEffort(t *testing.T) {
	for _, tc := range []struct {
		model  string
		effort connector.Effort
		want   any // nil for no reasoning_effort
	}{
		{"glm-5.4", "", nil},
		{"glm-4.6", "", nil},
		{"glm-5.4", connector.EffortLow, "low"},
		{"glm-5.4", connector.EffortMedium, "high"},
		{"glm-5.3-flash", connector.EffortHigh, "high"},
		{"glm-5.2", connector.EffortMax, "max"},
	} {
		var sent map[string]any
		c := connect(t, func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&sent)
			sse(end("stop"))(w, r)
		})
		req := hello
		req.Model, req.Effort = tc.model, tc.effort
		if _, err := connector.Collect(c.Stream(context.Background(), req)); err != nil || sent["reasoning_effort"] != tc.want {
			t.Errorf("%s %q: sent %v, %v; want %v", tc.model, tc.effort, sent["reasoning_effort"], err, tc.want)
		}
	}
	for _, model := range []string{"glm-4.7", "glm-4v", "glm-5", "glm-5-turbo", "glm-5.1"} {
		req := hello
		req.Model, req.Effort = model, connector.EffortHigh
		_, err := connector.Collect(connect(t, sse(end("stop"))).Stream(context.Background(), req))
		var ce *connector.Error
		if !errors.As(err, &ce) || ce.Kind != connector.NoEffort {
			t.Errorf("%s: got %v", model, err)
		}
	}
}
