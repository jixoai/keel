package hotrestart

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func mustBind(t *testing.T, id string) *Owner {
	t.Helper()
	owner, err := Bind("127.0.0.1:0", WithListenerID(id))
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	t.Cleanup(func() { _ = owner.Close() })
	return owner
}

// acceptTimeout fails the test instead of hanging when a connection never
// arrives.
func acceptTimeout(t *testing.T, ln net.Listener, timeout time.Duration) net.Conn {
	t.Helper()
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		conn, err := ln.Accept()
		ch <- result{conn: conn, err: err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatalf("accept: %v", r.err)
		}
		return r.conn
	case <-time.After(timeout):
		t.Fatalf("accept did not return within %s", timeout)
		return nil
	}
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// rawGET performs one HTTP/1.1 GET on a fresh connection. It deliberately does
// not retry: a dropped connection is a test failure, not a hidden retry.
func rawGET(addr, path string, timeout time.Duration) (status int, body string, err error) {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return 0, "", err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return 0, "", err
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+path, nil)
	if err != nil {
		return 0, "", err
	}
	req.Close = true
	if err := req.Write(conn); err != nil {
		return 0, "", err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(b), nil
}

// recorder counts which runtime served which request id.
type recorder struct {
	mu      sync.Mutex
	byID    map[string]int
	byName  map[string]int
	unknown int
}

func newRecorder() *recorder {
	return &recorder{byID: make(map[string]int), byName: make(map[string]int)}
}

func (r *recorder) add(runtimeName, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byName[runtimeName]++
	if id == "" {
		r.unknown++
		return
	}
	r.byID[id]++
}

func (r *recorder) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byID) + r.unknown
}

func (r *recorder) count(id string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byID[id]
}

func (r *recorder) servedBy(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byName[name]
}

// httpRuntime is the test runtime: http.Server implements the Drain contract
// through Shutdown and the Close contract through Close.
type httpRuntime struct {
	name string
	srv  *http.Server
}

func newHTTPRuntime(name string, handler http.Handler) *httpRuntime {
	mux := http.NewServeMux()
	mux.Handle("/", handler)
	return &httpRuntime{
		name: name,
		srv:  &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second},
	}
}

func newEchoRuntime(name string, rec *recorder) *httpRuntime {
	return newHTTPRuntime(name, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec != nil {
			rec.add(name, r.URL.Query().Get("id"))
		}
		w.Header().Set("X-Runtime", name)
		_, _ = io.WriteString(w, name)
	}))
}

func (r *httpRuntime) Serve(_ context.Context, ln net.Listener) error {
	return r.srv.Serve(ln)
}

func (r *httpRuntime) Drain(ctx context.Context) error {
	return r.srv.Shutdown(ctx)
}

func (r *httpRuntime) Close() error {
	return r.srv.Close()
}

// newHTTPCoordinator builds a bound owner, gate and coordinator.
func newHTTPCoordinator(t *testing.T, drainTimeout time.Duration) (*Owner, *Coordinator) {
	t.Helper()
	owner := mustBind(t, "coordinator-"+t.Name())
	gate, err := NewGate(owner.Listener(), GateOptions{Logger: discardLogger()})
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	coord, err := NewCoordinator(CoordinatorConfig{
		Gate:         gate,
		DrainTimeout: drainTimeout,
		Logger:       discardLogger(),
	})
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), drainTimeout+2*time.Second)
		defer cancel()
		_ = coord.Stop(stopCtx)
		_ = owner.Close()
	})
	return owner, coord
}

// shortSocketPath keeps the Unix socket under the platform path limit, which
// t.TempDir does not guarantee on macOS.
func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "keel-hs-")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "listener.sock")
}

func startControl(t *testing.T, owner *Owner, token string) (*ControlServer, context.CancelFunc) {
	t.Helper()
	ctl, err := NewControlServer(owner, ControlConfig{
		SocketPath: shortSocketPath(t),
		Token:      token,
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("control server: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ctl.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("control serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("control server did not stop")
		}
	})
	return ctl, cancel
}

func echoOnce(t *testing.T, conn net.Conn) {
	t.Helper()
	defer conn.Close()
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := conn.Write(buf); err != nil {
		t.Fatalf("write: %v", err)
	}
}
