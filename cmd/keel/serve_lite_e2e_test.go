//go:build sqlite

package main

// The lite core acceptance: `keel serve --project` over SQLite with the
// config-selected core graph (sessions/events, identity, placement). No
// PostgreSQL DSN, process or schema is involved. The test drives the real
// runServe assembly and the real HTTP/SSE surface.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/store"
)

type liteProject struct {
	root string
	addr string
	opts serveOptions
}

// newLiteProject writes a keel.toml selecting the SQLite core graph and maps it
// through the same applyProjectConfig the CLI uses.
func newLiteProject(t *testing.T, dir string) liteProject {
	t.Helper()
	root := filepath.Join(dir, "project")
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	addr := freeLoopbackAddr(t)
	document := fmt.Sprintf(`
version = 1

[project]
name = "lite"

[server]
addr = %q
auth = "off"
insecure = true

[storage]
backend = "sqlite"
profile = "single"
sqlite_control = "./data/control.db"
sqlite_tenants = "./data/tenants"

[modules]
identity = true
placement = true
`, addr)
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(dir, "no-global.toml")
	project, err := deploymentconfig.LoadProject(root, deploymentconfig.WithGlobalPath(globalPath))
	if err != nil {
		t.Fatalf("load project: %v", err)
	}
	opts, err := applyProjectConfig(defaultServeOptions(), project)
	if err != nil {
		t.Fatalf("apply project config: %v", err)
	}
	webDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts.WebDir = webDir
	opts.CASDir = filepath.Join(dir, "cas")
	opts.NoSignal = true
	opts.NoWorker = true
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return liteProject{root: root, addr: addr, opts: opts}
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

type liteRun struct {
	cancel   context.CancelFunc
	done     chan error
	ready    chan struct{}
	stopOnce sync.Once
}

func startLiteServe(t *testing.T, opts serveOptions) *liteRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, opts) }()
	run := &liteRun{cancel: cancel, done: done, ready: ready}
	t.Cleanup(func() { run.stop(t) })
	return run
}

func (r *liteRun) stop(t *testing.T) {
	t.Helper()
	r.stopOnce.Do(func() {
		r.cancel()
		select {
		case err := <-r.done:
			if err != nil {
				t.Errorf("runServe stop: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("runServe did not stop within 20s")
		}
	})
}

func waitLiteReady(t *testing.T, run *liteRun, addr string) {
	t.Helper()
	select {
	case <-run.ready:
	case err := <-run.done:
		t.Fatalf("serve stopped before ready: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not become ready within 20s")
	}
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get("http://" + addr + "/v1/health")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("health did not become OK: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func liteDo(t *testing.T, client *http.Client, method, url string, body io.Reader, csrf string) (int, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}
	if csrf != "" {
		request.Header.Set("X-Keel-CSRF", csrf)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, payload
}

// liteCSRF reads the local session document, which issues the CSRF cookie and
// returns the matching header value for writes.
func liteCSRF(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/auth/session", nil, "")
	if status != http.StatusOK {
		t.Fatalf("auth session = %d %s", status, body)
	}
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.Unmarshal(body, &session); err != nil || session.CSRFToken == "" {
		t.Fatalf("auth session body: %v: %s", err, body)
	}
	return session.CSRFToken
}

func TestLiteServeCoreSQLiteE2E(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	base := "http://" + project.addr

	first := startLiteServe(t, project.opts)
	waitLiteReady(t, first, project.addr)
	csrf := liteCSRF(t, client, base)

	// Core readiness is control-schema-only.
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/ready", nil, "")
	if status != http.StatusOK {
		t.Fatalf("ready = %d %s", status, body)
	}
	var ready struct {
		Ready bool `json:"ready"`
	}
	if err := json.Unmarshal(body, &ready); err != nil || !ready.Ready {
		t.Fatalf("ready body: %v: %s", err, body)
	}

	// Identity surface is mounted (modules.identity=true).
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/accounts", nil, "")
	if status != http.StatusOK {
		t.Fatalf("identity surface = %d %s", status, body)
	}

	// Create a session and append one event through the real edge.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions", strings.NewReader(`{}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create session = %d %s", status, body)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SessionID == "" {
		t.Fatalf("create session body: %v: %s", err, body)
	}
	sessionID := created.SessionID

	// SSE subscribes before the append: the in-process SQLite commit bus must
	// wake the stream without a database LISTEN connection or a 5s poll.
	streamCtx, stopStream := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopStream()
	streamRequest, err := http.NewRequestWithContext(streamCtx, http.MethodGet,
		base+"/v1/sessions/"+sessionID+"/events/stream?after=0", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamResponse, err := client.Do(streamRequest)
	if err != nil {
		t.Fatalf("open SSE: %v", err)
	}
	defer streamResponse.Body.Close()
	if streamResponse.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", streamResponse.StatusCode)
	}
	streamLines := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(streamResponse.Body)
		for scanner.Scan() {
			streamLines <- scanner.Text()
		}
		close(streamLines)
	}()

	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions/"+sessionID+"/events",
		strings.NewReader(`{"kind":"user.message","payload":{"text":"hello lite"}}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("append event = %d %s", status, body)
	}
	select {
	case line := <-streamLines:
		if !strings.Contains(line, "user.message") && !strings.HasPrefix(line, "id:") {
			t.Fatalf("first SSE line = %q, want the appended event", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SSE did not wake for the appended event")
	}

	// The event is durable through the ordinary read path.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/sessions/"+sessionID+"/events", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "hello lite") {
		t.Fatalf("list events = %d %s", status, body)
	}

	// Stop and restart the same project: the SQLite tenant file keeps the
	// session and its event.
	first.stop(t)
	second := startLiteServe(t, project.opts)
	waitLiteReady(t, second, project.addr)
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/sessions/"+sessionID+"/events", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "hello lite") {
		t.Fatalf("events after restart = %d %s", status, body)
	}
	second.stop(t)

	// The graph selected SQLite and never opened a PostgreSQL pool.
	st, err := store.Open(context.Background(), store.Config{
		Backend:         store.BackendSQLite,
		DSN:             "sqlite:" + filepath.Join(project.root, "data", "control.db"),
		SQLiteTenantDir: filepath.Join(project.root, "data", "tenants"),
	})
	if err != nil {
		t.Fatalf("reopen SQLite store: %v", err)
	}
	defer st.Close()
	if st.Backend() != store.BackendSQLite || st.Pool() != nil {
		t.Fatalf("store backend = %q pool=%v, want sqlite with no PostgreSQL pool", st.Backend(), st.Pool())
	}
	if err := st.CheckReady(context.Background()); err != nil {
		t.Fatalf("sqlite readiness: %v", err)
	}
}

// TestLiteServeCoreModulesDisabled proves the config-driven booleans: with
// modules.identity and modules.placement off the core edge still serves
// sessions/events, the identity surface answers 503, and no placement gate is
// assembled.
func TestLiteServeCoreModulesDisabled(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	project.opts.Modules.Identity = false
	project.opts.Modules.Placement = false
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	base := "http://" + project.addr

	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run, project.addr)
	csrf := liteCSRF(t, client, base)

	if status, body := liteDo(t, client, http.MethodGet, base+"/v1/accounts", nil, ""); status != http.StatusServiceUnavailable {
		t.Fatalf("disabled identity surface = %d %s, want 503", status, body)
	}
	status, body := liteDo(t, client, http.MethodPost, base+"/v1/sessions", strings.NewReader(`{}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create session without identity module = %d %s", status, body)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SessionID == "" {
		t.Fatalf("create session body: %v: %s", err, body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions/"+created.SessionID+"/events",
		strings.NewReader(`{"kind":"user.message","payload":{"text":"no placement gate"}}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("append event without placement module = %d %s", status, body)
	}
}

// TestLiteServeFailsClosedForUnwiredModules pins the slice boundary: board and
// superagent are rejected with the typed build error before any store opens.
func TestLiteServeFailsClosedForUnwiredModules(t *testing.T) {
	for _, test := range []struct {
		name    string
		modules string
	}{
		{name: "board", modules: "[modules.board]\nenabled = true\nbackend = \"sqlite\"\nprofile = \"single\"\nsqlite_path = \"./data/board.db\"\n"},
		{name: "superagent", modules: "[modules.superagent]\nenabled = true\nsource = \"fixture\"\norchestrator_bot = \"orchestrator\"\nworker_bot = \"worker\"\n[modules.board]\nenabled = true\nbackend = \"sqlite\"\nprofile = \"single\"\nsqlite_path = \"./data/board.db\"\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(dir, "project")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			document := "version = 1\n[project]\nname = \"lite\"\n[storage]\nbackend = \"sqlite\"\nprofile = \"single\"\nsqlite_control = \"./data/control.db\"\nsqlite_tenants = \"./data/tenants\"\n" + test.modules
			if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
				t.Fatal(err)
			}
			project, err := deploymentconfig.LoadProject(root, deploymentconfig.WithGlobalPath(filepath.Join(dir, "none.toml")))
			if err != nil {
				t.Fatalf("load project: %v", err)
			}
			opts, err := applyProjectConfig(defaultServeOptions(), project)
			if err != nil {
				t.Fatalf("apply project config: %v", err)
			}
			opts.Addr = "127.0.0.1:0"
			opts.AuthMode = authModeOff
			opts.Insecure = true
			opts.NoSignal = true
			err = runServe(context.Background(), opts)
			if !errors.Is(err, ErrNotImplementedInBuild) {
				t.Fatalf("runServe(%s) = %v, want ErrNotImplementedInBuild", test.name, err)
			}
		})
	}
}
