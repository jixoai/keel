package main

import (
	"context"
	"net/http"
	"sync"
)

// handlerGate tracks in-flight HTTP handler executions so the teardown can
// give them a bounded join after http.Server.Close: Shutdown waits for
// handlers only while its deadline holds, and Close drops connections without
// joining the handler goroutines.
type handlerGate struct {
	mu     sync.Mutex
	active int
	idle   chan struct{}
}

func newHandlerGate() *handlerGate {
	idle := make(chan struct{})
	close(idle)
	return &handlerGate{idle: idle}
}

func (g *handlerGate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		if g.active == 0 {
			g.idle = make(chan struct{})
		}
		g.active++
		g.mu.Unlock()
		defer g.leave()
		next.ServeHTTP(w, r)
	})
}

func (g *handlerGate) leave() {
	g.mu.Lock()
	g.active--
	if g.active == 0 {
		close(g.idle)
	}
	g.mu.Unlock()
}

func (g *handlerGate) activeCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active
}

// wait blocks until no handler is active or ctx ends. It returns the number of
// handlers still active (0 when joined).
func (g *handlerGate) wait(ctx context.Context) int {
	for {
		g.mu.Lock()
		active := g.active
		idle := g.idle
		g.mu.Unlock()
		if active == 0 {
			return 0
		}
		select {
		case <-idle:
		case <-ctx.Done():
			return g.activeCount()
		}
	}
}

// testWrapHandler is the test-only seam for injecting a blocking route around
// the final product handler; production leaves it nil.
var testWrapHandler func(http.Handler) http.Handler

// instrumentHandler applies the test seam (if any) and wraps the final handler
// with the in-flight gate the teardown bounded-joins.
func instrumentHandler(handler http.Handler) (http.Handler, *handlerGate) {
	if testWrapHandler != nil {
		handler = testWrapHandler(handler)
	}
	gate := newHandlerGate()
	return gate.wrap(handler), gate
}
