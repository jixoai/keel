package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHandlerGateWaitsForInFlightHandler(t *testing.T) {
	gate := newHandlerGate()
	entered := make(chan struct{})
	release := make(chan struct{})
	handler := gate.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	}))
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		close(done)
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	waited := make(chan int, 1)
	go func() { waited <- gate.wait(ctx) }()
	select {
	case n := <-waited:
		t.Fatalf("wait returned %d while handler was still running", n)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case n := <-waited:
		if n != 0 {
			t.Fatalf("wait returned %d, want 0 after release", n)
		}
	case <-time.After(time.Second):
		t.Fatal("wait did not return after handler finished")
	}
	<-done
}

func TestHandlerGateWaitReportsRemainingAtDeadline(t *testing.T) {
	gate := newHandlerGate()
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	handler := gate.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	}))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if n := gate.wait(ctx); n != 1 {
		t.Fatalf("wait at deadline = %d, want 1 active handler", n)
	}
}
