package main

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestDesktopExitEndsServeEndToEnd drives the whole desktop exit chain with the
// real runServe graph: the lite SQLite project, the real HTTP route, the real
// state machine and the real serve teardown. It is the acceptance that a quit
// request ends the host instead of leaving a listener behind.
func TestDesktopExitEndsServeEndToEnd(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener

	ctx, cancel := context.WithCancel(context.Background())
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	exit := newDesktopExit(desktopExitOptions{
		Token: desktopTestTokenForE2E,
		Stop:  cancel,
		Log:   log,
		Grace: 20 * time.Second,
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
	// The exit request consumes done; a failure path still needs a stop, so this
	// cleanup cancels and only drains the channel when the test did not.
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	base := "http://" + opts.Addr
	client := &http.Client{Timeout: 5 * time.Second}

	// A wrong token must not end the host.
	request, err := http.NewRequest(http.MethodPost, base+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", "wrong")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", response.StatusCode)
	}
	select {
	case <-done:
		t.Fatal("a rejected request stopped the host")
	default:
	}

	// The real token ends the host: the route answers 202, serve returns and the
	// listener is released.
	request, err = http.NewRequest(http.MethodPost, base+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err = client.Do(request)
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
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not stop after the quit request")
	}
	exit.Wait()

	// The port must be free: a fresh bind is the operator-visible truth.
	rebound, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		t.Fatalf("port %s still bound after exit: %v", opts.Addr, err)
	}
	_ = rebound.Close()

	for _, want := range []string{
		"desktop exit requested", "source=native-request",
		"step=1/3", "step=2/3", "serve-stopped",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("log missing %q; log:\n%s", want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "desktop exit timeout") {
		t.Fatalf("clean exit reported a timeout; log:\n%s", buf.String())
	}
}

const desktopTestTokenForE2E = "e2e-desktop-exit-token-0123456789"

// TestDesktopExitWithoutNativeStillStopsHost pins the browser-fallback branch of
// the seed: a desktop launch with no client (nil observation) still ends on the
// request, so an embedder or a build without a payload keeps one exit semantic.
func TestDesktopExitWithoutNativeStillStopsHost(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	opts := project.opts
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	exit := newDesktopExit(desktopExitOptions{
		Token: desktopTestTokenForE2E,
		Stop:  cancel,
		Log:   slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		Grace: 20 * time.Second,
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
	// The exit request consumes done; a failure path still needs a stop.
	var drained bool
	t.Cleanup(func() {
		if drained {
			cancel()
			return
		}
		run.stop(t)
	})
	waitLiteReady(t, run)

	request, err := http.NewRequest(http.MethodPost, "http://"+opts.Addr+"/v1/runtime/shutdown", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Desktop-Token", desktopTestTokenForE2E)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", response.StatusCode)
	}
	select {
	case <-done:
		drained = true
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not stop")
	}
	exit.Wait()
}
