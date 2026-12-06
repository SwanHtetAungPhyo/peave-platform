package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAsk(t *testing.T) {
	const hel = `data: {"model":"m","choices":[{"delta":{"content":"Hel"},"finish_reason":null}]}` + "\n\n"
	for name, tc := range map[string]struct {
		status          int
		body            string
		answer, errText string
	}{
		"answer":    {200, hel + `data: {"model":"m","choices":[{"delta":{"content":"lo"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}` + "\n\ndata: [DONE]\n\n", "Hello", ""},
		"cut off":   {200, hel, "", "cut off"},
		"error":     {200, hel + `data: {"error":{"message":"broke","trace_id":"tr_1"}}` + "\n\n", "", "broke (tr_1)"},
		"bad token": {401, `{"error":{"message":"no key","trace_id":"tr_2"}}`, "", "no key (tr_2)"},
		"not json":  {502, `<html>`, "", "502"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			var out strings.Builder
			got, err := client{url: srv.URL}.ask(context.Background(), nil, &out)
			if got != tc.answer || (err == nil) != (tc.errText == "") || (err != nil && !strings.Contains(err.Error(), tc.errText)) {
				t.Fatalf("got %q, %v", got, err)
			}
			if tc.answer != "" && !strings.HasPrefix(out.String(), "Hello\n\n[m, 1 tokens in, 2 out]") {
				t.Errorf("printed %q", out.String())
			}
		})
	}
}
