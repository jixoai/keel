package main

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDesktopExitRecordsAbandonedHTTPHandler(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	opts.teardownBudget = time.Second
	var logs bytes.Buffer
	opts.Log = slog.New(slog.NewTextHandler(&logs, nil))
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	var once sync.Once
	testWrapHandler = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/__test/hang" {
				once.Do(func() { close(entered) })
				<-release
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	t.Cleanup(func() { testWrapHandler = nil })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	exit := newDesktopExit(desktopExitOptions{
		Token:       desktopTestTokenForE2E,
		Stop:        cancel,
		Log:         opts.Log,
		Grace:       opts.teardownBudget + 2*time.Second,
		NativeGrace: 100 * time.Millisecond,
	})
	opts.DesktopExit = exit.HTTPExit()
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() {
		serveErr := runServe(ctx, opts)
		exit.ServeReturned(serveErr)
		done <- serveErr
	}()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	go func() {
		req, err := http.NewRequest(http.MethodGet, "http://"+opts.Addr+"/__test/hang", nil)
		if err != nil {
			return
		}
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("blocked handler was never reached")
	}
	request, err := http.NewRequest(http.MethodPost, "http://"+opts.Addr+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("exit request status = %d, want 202", response.StatusCode)
	}
	select {
	case serveErr := <-done:
		drained = true
		if serveErr != nil {
			t.Fatalf("serve returned %v after a quit request", serveErr)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop with a hanging handler")
	}
	exit.Wait()
	for _, want := range []string{"shutdown", "http handlers abandoned after the teardown budget", "store closed"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, logs.String())
		}
	}
	for _, unwanted := range []string{"desktop exit timeout", "forced=true"} {
		if strings.Contains(logs.String(), unwanted) {
			t.Fatalf("blocked handler forced the host (%q); log:\n%s", unwanted, logs.String())
		}
	}
}
