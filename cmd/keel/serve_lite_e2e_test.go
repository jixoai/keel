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
	opts serveOptions
}

// newLiteProject writes a keel.toml selecting the SQLite core graph and maps it
// through the same applyProjectConfig the CLI uses.
func newLiteProject(t *testing.T, dir string) liteProject {
	t.Helper()
	return newLiteProjectWithModules(t, dir, "")
}

// newLiteProjectWithModules is newLiteProject with extra [modules.*] tables
// appended to the same document (board/superagent selection).
func newLiteProjectWithModules(t *testing.T, dir, modules string) liteProject {
	t.Helper()
	// Ambient KEEL_* and GITHUB_TOKEN values must not steer a test deployment.
	for _, entry := range os.Environ() {
		name := entry
		if index := strings.IndexByte(name, '='); index >= 0 {
			name = name[:index]
		}
		if strings.HasPrefix(name, "KEEL_") || name == "GITHUB_TOKEN" {
			t.Setenv(name, "")
		}
	}
	root := filepath.Join(dir, "project")
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	document := fmt.Sprintf(`
version = 1

[project]
name = "lite"

[server]
addr = "127.0.0.1:0"
auth = "off"
insecure = true

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"

[modules]
identity = true
placement = true
`) + modules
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
	return liteProject{root: root, opts: opts}
}

// reloadLiteProject re-reads the project document (keel.toml plus an optional
// keel.local.toml overlay) while keeping the test's listener and process
// settings. It is the layered-config path, not a direct struct mutation.
func reloadLiteProject(t *testing.T, project liteProject) liteProject {
	t.Helper()
	loaded, err := deploymentconfig.LoadProject(project.root,
		deploymentconfig.WithGlobalPath(filepath.Join(filepath.Dir(project.root), "no-global.toml")))
	if err != nil {
		t.Fatalf("reload project: %v", err)
	}
	opts, err := applyProjectConfig(defaultServeOptions(), loaded)
	if err != nil {
		t.Fatalf("reload project config: %v", err)
	}
	opts.WebDir = project.opts.WebDir
	opts.CASDir = project.opts.CASDir
	opts.NoSignal = true
	opts.NoWorker = true
	opts.Log = project.opts.Log
	return liteProject{root: project.root, opts: opts}
}

type liteRun struct {
	cancel   context.CancelFunc
	done     chan error
	ready    chan struct{}
	addr     string
	stopOnce sync.Once
}

func startLiteServe(t *testing.T, opts serveOptions) *liteRun {
	t.Helper()
	// A fresh pre-bound listener on a kernel-chosen port: serve uses exactly
	// this listener, so the test knows the real address with no rebind race.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts.Addr = listener.Addr().String()
	opts.Listener = listener
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	opts.OnReady = func() { close(ready) }
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, opts) }()
	run := &liteRun{cancel: cancel, done: done, ready: ready, addr: opts.Addr}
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

func waitLiteReady(t *testing.T, run *liteRun) {
	t.Helper()
	addr := run.addr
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
// waitSSEEvent consumes one SSE frame and asserts its event name (and an
// optional payload substring), instead of accepting any id: line.
func waitSSEEvent(t *testing.T, lines <-chan string, kind, payload string) {
	t.Helper()
	event := ""
	deadline := time.After(3 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("SSE closed before event %q", kind)
			}
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
				continue
			}
			if strings.HasPrefix(line, "data: ") && event == kind {
				if payload != "" && !strings.Contains(line, payload) {
					t.Fatalf("SSE %s payload = %q, want %q", kind, line, payload)
				}
				return
			}
		case <-deadline:
			t.Fatalf("SSE did not deliver event %q with payload %q; last event %q", kind, payload, event)
		}
	}
}

// liteCSRF is a compatibility name for the old fixture helper. Lite serve tests
// run local-only/off, where anonymous loopback requests are the local admin;
// there is no CSRF token or session cookie in the header-auth model.
func liteCSRF(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	return ""
}

func liteCapabilities(t *testing.T, client *http.Client, base string) map[string]bool {
	t.Helper()
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/capabilities", nil, "")
	if status != http.StatusOK {
		t.Fatalf("capabilities = %d %s", status, body)
	}
	var document struct {
		Features map[string]bool `json:"features"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("capabilities body: %v: %s", err, body)
	}
	return document.Features
}

func TestLiteServeCoreSQLiteE2E(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}

	first := startLiteServe(t, project.opts)
	base := "http://" + first.addr
	waitLiteReady(t, first)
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

	// The SQLite capability closure (change keel-storage-mounts, tasks 4.2-4.5):
	// the transcript search/export, the command invocation state machine and the
	// trigger catch-up cursor are real on the SQLite core now, so the document
	// advertises them. settings.secrets additionally requires KEEL_SECRET_KEY,
	// which this test clears.
	features := liteCapabilities(t, client, base)
	for _, name := range []string{"session.search", "session.export", "commands.execute", "triggers.catchup"} {
		value, ok := features[name]
		if !ok {
			t.Fatalf("capability %q is missing from the capability document: %v", name, features)
		}
		if !value {
			t.Fatalf("capability %q not advertised on SQLite after the parity slice: %v", name, features)
		}
	}
	if value, ok := features["settings.secrets"]; !ok || value {
		t.Fatalf("settings.secrets must stay false without KEEL_SECRET_KEY: %v", features)
	}
	if value, ok := features["triggers"]; !ok || !value {
		t.Fatalf("triggers must stay available on SQLite: %v", features)
	}
	for _, name := range []string{"settings.models", "plugins.audit", "mcp.apps.context"} {
		if !features[name] {
			t.Fatalf("capability %q missing on SQLite: %v", name, features)
		}
	}
	// The search route answers a real page (empty here: no event yet) instead of
	// the pre-parity 501.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/sessions/search?q=lite", nil, "")
	if status != http.StatusOK {
		t.Fatalf("session search = %d %s, want 200 with a real page", status, body)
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

	// The command execution route is wired on SQLite now: an unknown command
	// reaches the resolution step and answers the typed 404 instead of the
	// pre-parity 501 not_wired (the store check precedes resolution, so a 501
	// here would still mean the invocation state machine was missing).
	status, body = liteDo(t, client, http.MethodPost,
		base+"/v1/sessions/"+sessionID+"/commands/not-a-command",
		strings.NewReader(`{"requestId":"cap-unknown"}`), csrf)
	if status != http.StatusNotFound {
		t.Fatalf("command execute on SQLite = %d %s, want the typed 404 unknown_command", status, body)
	}
	if !strings.Contains(string(body), "unknown_command") {
		t.Fatalf("command execute body = %s, want code=unknown_command", body)
	}

	// A real command reaches execution on SQLite: `compact` claims the durable
	// invocation row (eventSeq proves the projection committed) and then runs
	// the manual-compaction seam. This bare session has no Bot owner, so the
	// seam legitimately refuses it (a product rule, not a missing wiring); the
	// parity claim under test is that the route executes and records the
	// durable state instead of answering 501 not_wired.
	status, body = liteDo(t, client, http.MethodPost,
		base+"/v1/sessions/"+sessionID+"/commands/compact",
		strings.NewReader(`{"requestId":"lite-e2e-compact"}`), csrf)
	if status == http.StatusNotImplemented || status == http.StatusServiceUnavailable {
		t.Fatalf("compact command on SQLite = %d %s, want the wired execution state machine", status, body)
	}
	var compactResult map[string]any
	if err := json.Unmarshal(body, &compactResult); err != nil {
		t.Fatalf("compact result body: %v: %s", err, body)
	}
	if compactResult["eventSeq"] == nil || compactResult["code"] == "not_wired" {
		t.Fatalf("compact result = %v, want the durable invocation state machine's projection", compactResult)
	}
	// The catalog lists the builtins on SQLite (commands is wired whenever the
	// access surface exists).
	status, body = liteDo(t, client, http.MethodGet,
		base+"/v1/sessions/"+sessionID+"/commands", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), `"compact"`) {
		t.Fatalf("command catalog on SQLite = %d %s, want the builtin compact entry", status, body)
	}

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

	// Product chat enters through POST /input (not a raw event append): the
	// submission row, session binding projection and kernel commit all run on
	// the SQLite tenant file.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions/"+sessionID+"/input",
		strings.NewReader(`{"text":"hello lite","requestId":"lite-e2e-input-1"}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated && status != http.StatusAccepted {
		t.Fatalf("input = %d %s", status, body)
	}
	var input struct {
		Seq       int64  `json:"seq"`
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(body, &input); err != nil || input.Seq <= 0 {
		t.Fatalf("input body: %v: %s", err, body)
	}
	waitSSEEvent(t, streamLines, "user.message", "hello lite")

	// The event is durable through the ordinary read path.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/sessions/"+sessionID+"/events", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "hello lite") {
		t.Fatalf("list events = %d %s", status, body)
	}

	// The transcript search and export reads are real over HTTP now: the
	// committed user.message is a hit, and the export page carries it.
	status, body = liteDo(t, client, http.MethodGet,
		base+"/v1/sessions/search?q=hello%20lite&scope=messages&sessionId="+sessionID, nil, "")
	if status != http.StatusOK {
		t.Fatalf("session search after input = %d %s", status, body)
	}
	if !strings.Contains(string(body), sessionID) || !strings.Contains(string(body), "hello lite") {
		t.Fatalf("session search body = %s, want the committed message hit", body)
	}
	status, body = liteDo(t, client, http.MethodGet,
		base+"/v1/sessions/"+sessionID+"/export?limit=10", nil, "")
	if status != http.StatusOK {
		t.Fatalf("session export = %d %s", status, body)
	}
	if !strings.Contains(string(body), "hello lite") {
		t.Fatalf("session export body = %s, want the committed message text", body)
	}

	// Retry the committed turn (the same submission/binding path).
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions/"+sessionID+"/retry",
		strings.NewReader(fmt.Sprintf(`{"turnId":"t_%d"}`, input.Seq)), csrf)
	if status != http.StatusOK && status != http.StatusCreated && status != http.StatusAccepted {
		t.Fatalf("retry = %d %s", status, body)
	}
	if !strings.Contains(string(body), "requestId") {
		t.Fatalf("retry body = %s", body)
	}

	// DELETE /v1/sessions/{id} archives the session: it leaves the list while
	// its ledger stays readable.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions", strings.NewReader(`{}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create archived session = %d %s", status, body)
	}
	var archived struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &archived); err != nil || archived.SessionID == "" {
		t.Fatalf("archived session body: %v: %s", err, body)
	}
	status, body = liteDo(t, client, http.MethodDelete, base+"/v1/sessions/"+archived.SessionID, nil, csrf)
	if status != http.StatusOK {
		t.Fatalf("archive session = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/sessions", nil, "")
	if status != http.StatusOK || strings.Contains(string(body), archived.SessionID) {
		t.Fatalf("session list after archive = %d %s", status, body)
	}

	// Stop and restart the same project: the SQLite tenant file keeps the
	// session and its event.
	first.stop(t)
	second := startLiteServe(t, project.opts)
	base = "http://" + second.addr
	waitLiteReady(t, second)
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
	if st.Backend() != store.BackendSQLite || st.PoolForTest() != nil {
		t.Fatalf("store backend = %q pool=%v, want sqlite with no PostgreSQL pool", st.Backend(), st.PoolForTest())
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
	// Disable the core modules through the layered local overlay, the same path
	// a deployment uses.
	if err := os.WriteFile(filepath.Join(project.root, "keel.local.toml"),
		[]byte("[modules]\nidentity = false\nplacement = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	project = reloadLiteProject(t, project)
	if project.opts.Modules.Identity || project.opts.Modules.Placement {
		t.Fatalf("local overlay did not disable the core modules: %+v", project.opts.Modules)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}

	run := startLiteServe(t, project.opts)
	base := "http://" + run.addr
	waitLiteReady(t, run)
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
