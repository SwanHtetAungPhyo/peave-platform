package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestWait(t *testing.T) {
	var out strings.Builder
	w := wait(&out, "m", time.Millisecond)
	fmt.Fprint(w, "")
	time.Sleep(20 * time.Millisecond)
	fmt.Fprint(w, "Hel")
	fmt.Fprint(w, "lo")
	w.stop()
	got := out.String()
	if strings.Count(got, "Waiting for m") < 2 || !strings.HasSuffix(got, "\r\x1b[KHello") {
		t.Errorf("got %q", got)
	}
}
