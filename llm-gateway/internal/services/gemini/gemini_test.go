package gemini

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
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/genai"

	"peave.ai.llm.gateway/internal/services/connector"
)

func connect(t *testing.T, h http.HandlerFunc) *Connector {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey: "test", Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	return New(client)
}

func sse(chunks ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
	}
}

func fail(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		io.WriteString(w, body)
	}
}

var hello = connector.Request{Model: "test-model", Message: []connector.Message{{Role: connector.User, Text: "hi"}}}

func TestStream(t *testing.T) {
	const thought = `{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true}]}}]}`
	const hel = `{"candidates":[{"content":{"parts":[{"text":"Hel"}]}}]}`
	const usage = `"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":2,"thoughtsTokenCount":5}`
	want := &connector.Usage{PromptTokens: 3, CompleteToken: 7}
	for name, tc := range map[string]struct {
		chunks []string
		events []connector.Event
		err    error
	}{
		"text":         {[]string{thought, hel, `{"candidates":[{"content":{"parts":[{"text":"lo"}]},"finishReason":"STOP"}],` + usage + `}`}, []connector.Event{{Text: "Hel"}, {Text: "lo"}, {Finish: connector.Stop, Usage: want}}, nil},
		"late usage":   {[]string{hel, `{"candidates":[{"finishReason":"MAX_TOKENS"}]}`, `{` + usage + `}`}, []connector.Event{{Text: "Hel"}, {Finish: connector.Length, Usage: want}}, nil},
		"unsafe":       {[]string{`{"candidates":[{"finishReason":"SAFETY"}]}`}, []connector.Event{{Finish: connector.Filtered}}, nil},
		"blocked":      {[]string{`{"promptFeedback":{"blockReason":"SAFETY"}}`}, []connector.Event{{Finish: connector.Filtered}}, nil},
		"cut off":      {[]string{hel}, []connector.Event{{Text: "Hel"}}, connector.ErrIncomplete},
		"empty stream": {nil, nil, connector.ErrIncomplete},
	} {
		t.Run(name, func(t *testing.T) {
			var got []connector.Event
			var last error
			for ev, err := range connect(t, sse(tc.chunks...)).Stream(context.Background(), hello) {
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
		"rate limited": {fail(429, `{"error":{"code":429,"message":"quota","details":[{"retryDelay":"7s"}]}}`), connector.RateLimited, 7 * time.Second},
		"overloaded":   {fail(503, `{"error":{"code":503,"message":"overloaded"}}`), connector.Unavailable, 0},
		"bad key":      {fail(400, `{"error":{"code":400,"message":"bad key","details":[{"reason":"API_KEY_INVALID"}]}}`), connector.Unauthorized, 0},
		"too long":     {fail(400, `{"error":{"code":400,"message":"The input token count (9) exceeds the maximum (5)."}}`), connector.ContextTooLong, 0},
		"bad request":  {fail(400, `{"error":{"code":400,"message":"bad field"}}`), connector.InvalidRequest, 0},
		"no model":     {fail(404, `{"error":{"code":404,"message":"not found"}}`), connector.InvalidRequest, 0},
		"mid-stream":   {sse(`{"candidates":[{"content":{"parts":[{"text":"Hel"}]}}]}`, `{"error":{"code":503,"message":"overloaded"}}`), connector.Unavailable, 0},
		"odd finish":   {sse(`{"candidates":[{"finishReason":"MALFORMED_RESPONSE"}]}`), connector.Unavailable, 0},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			c := connect(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); tc.h(w, r) })
			_, err := connector.Collect(c.Stream(context.Background(), hello))
			var ce *connector.Error
			if !errors.As(err, &ce) || ce.Kind != tc.kind || ce.RetryAfter != tc.wait {
				t.Fatalf("got %#v", err)
			}
			if n := calls.Load(); n != 1 {
				t.Fatalf("provider called %d times, want 1", n)
			}
		})
	}
}

func TestRequestBody(t *testing.T) {
	var path string
	var body map[string]any
	c := connect(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		sse(`{"candidates":[{"finishReason":"STOP"}]}`)(w, r)
	})
	temp := 0.0
	_, err := connector.Collect(c.Stream(context.Background(), connector.Request{
		Model: "test-model", MaxToken: 50, Temperature: &temp,
		Message: []connector.Message{{Role: connector.System, Text: "be brief"}, {Role: connector.User, Text: "a"}, {Role: connector.Assistant, Text: "b"}, {Role: connector.User, Text: "c"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(body)
	for _, want := range []string{`"be brief"`, `"role":"model"`, `"maxOutputTokens":50`, `"temperature":0`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("request lacks %s: %s", want, got)
		}
	}
	if n := len(body["contents"].([]any)); n != 3 || !strings.HasSuffix(path, "/models/test-model:streamGenerateContent") {
		t.Errorf("contents=%d path=%s", n, path)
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
				sse(`{"candidates":[{"content":{"parts":[{"text":"Hel"}]}}]}`)(w, r)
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

func TestEffort(t *testing.T) {
	for _, tc := range []struct {
		model  string
		effort connector.Effort
		want   genai.ThinkingLevel // empty for no thinking config
	}{
		{"gemini-4-hydrogen", "", ""},
		{"gemini-4-hydrogen", connector.EffortLow, genai.ThinkingLevelLow},
		{"gemini-4-hydrogen", connector.EffortMedium, genai.ThinkingLevelMedium},
		{"gemini-4-hydrogen", connector.EffortHigh, genai.ThinkingLevelHigh},
		{"gemini-4-hydrogen", connector.EffortMax, genai.ThinkingLevelXhigh},
		{"gemini-3.5-flash-lite", connector.EffortMax, genai.ThinkingLevelHigh},
	} {
		req := hello
		req.Model, req.Effort = tc.model, tc.effort
		_, cfg, err := translate(req)
		if err != nil {
			t.Fatal(err)
		}
		var got genai.ThinkingLevel
		if cfg.ThinkingConfig != nil {
			got = cfg.ThinkingConfig.ThinkingLevel
		}
		if got != tc.want || (tc.want == "") != (cfg.ThinkingConfig == nil) {
			t.Errorf("%s %q: got %q, want %q", tc.model, tc.effort, got, tc.want)
		}
	}
}
