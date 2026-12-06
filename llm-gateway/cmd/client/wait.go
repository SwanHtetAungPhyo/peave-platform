package main

import (
	"fmt"
	"io"
	"sync"
	"time"
)

// waiter counts the seconds on screen until the first write or stop.
type waiter struct {
	out        io.Writer
	once       sync.Once
	quit, done chan struct{}
}

func wait(out io.Writer, model string, every time.Duration) *waiter {
	w := &waiter{out: out, quit: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		tick := time.NewTicker(every)
		defer tick.Stop()
		for start := time.Now(); ; {
			fmt.Fprintf(out, "\r\x1b[KWaiting for %s... %ds (Ctrl+C to stop)", model, int(time.Since(start).Seconds()))
			select {
			case <-w.quit:
				fmt.Fprint(out, "\r\x1b[K") // clear the line
				return
			case <-tick.C:
			}
		}
	}()
	return w
}

func (w *waiter) stop() {
	w.once.Do(func() { close(w.quit) })
	<-w.done
}

func (w *waiter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil // an event without text
	}
	w.stop()
	return w.out.Write(p)
}
