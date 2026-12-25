package netbridge

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"github.com/jixoai/keel/internal/pluginpkg"
)

// echoUpstream is a loopback HTTP server that echoes what the bridge forwarded:
// the Host it received, the path, selected headers, and the body. It is the
// plugin's stand-in: a listener the platform talks to over loopback.
//
// The facts are written from the server's handler goroutine and read from the
// test goroutine, so every record/read goes through the mutex: a refusal path
// (413/502) can return to the test while the upstream handler is still draining
// a truncated body (that is exactly the -race finding CI reported).
type echoUpstream struct {
	server *httptest.Server

	mu          sync.Mutex
	lastHost    string
	lastPath    string
	lastQuery   string
	lastHeaders http.Header
	lastBody    string
	lastMethod  string
}

func newEchoUpstream(t *testing.T) *echoUpstream {
	t.Helper()
	up := &echoUpstream{}
	up.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		up.mu.Lock()
		up.lastHost = r.Host
		up.lastPath = r.URL.Path
		up.lastQuery = r.URL.RawQuery
		up.lastHeaders = r.Header.Clone()
		up.lastMethod = r.Method
		up.lastBody = string(body)
		up.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "plugin=evil; Path=/")
		w.Header().Set("Access-Control-Allow-Origin", "chrome-extension://abc")
		w.Header().Set("X-Upstream", "echo")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(up.server.Close)
	return up
}

// record returns one consistent snapshot of the last forwarded request.
func (u *echoUpstream) record() (host, path, query, method, body string, headers http.Header) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lastHost, u.lastPath, u.lastQuery, u.lastMethod, u.lastBody, u.lastHeaders.Clone()
}

// lastRequest is a convenience for the common "read everything" assertions.
func (u *echoUpstream) lastRequest() echoRecord {
	host, path, query, method, body, headers := u.record()
	return echoRecord{host: host, path: path, query: query, method: method, body: body, headers: headers}
}

type echoRecord struct {
	host    string
	path    string
	query   string
	method  string
	body    string
	headers http.Header
}

func (u *echoUpstream) port(t *testing.T) int {
	t.Helper()
	addr := u.server.Listener.Addr().(*net.TCPAddr)
	return addr.Port
}

func testDecl(prefixes []string, methods []string) *pluginpkg.NetworkBridgeDecl {
	return &pluginpkg.NetworkBridgeDecl{
		Prefixes: prefixes,
		Methods:  methods,
		Auth:     pluginpkg.NetworkBridgeAuthToken,
	}
}

func TestPickFreePortIsLoopbackAndBinds(t *testing.T) {
	port, err := PickFreePort()
	if err != nil {
		t.Fatalf("PickFreePort: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("PickFreePort returned %d", port)
	}
	// The port must be bindable right away on loopback (the plugin will bind it).
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("reserved port %d is not bindable: %v", port, err)
	}
	listener.Close()
}

func TestAllocateReleaseAndSequenceOwnership(t *testing.T) {
	registry := NewRegistry(nil)
	first, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), "https://example.test")
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if first.Public != "https://example.test/plugin/demo.plugin" {
		t.Fatalf("public base = %q", first.Public)
	}
	if _, ok := registry.Lookup("demo.plugin"); !ok {
		t.Fatal("Lookup after Allocate")
	}
	second, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), "")
	if err != nil {
		t.Fatalf("re-Allocate: %v", err)
	}
	if second.Seq <= first.Seq {
		t.Fatalf("second seq %d is not newer than %d", second.Seq, first.Seq)
	}
	// A stale release (the predecessor's teardown) must not delete the new
	// registration.
	registry.Release("demo.plugin", first.Seq)
	if surface, ok := registry.Lookup("demo.plugin"); !ok || surface.Seq != second.Seq {
		t.Fatalf("stale Release removed the new registration: %+v", surface)
	}
	registry.Release("demo.plugin", second.Seq)
	if _, ok := registry.Lookup("demo.plugin"); ok {
		t.Fatal("Release by the owning seq did not remove the registration")
	}
	if registry.Len() != 0 {
		t.Fatalf("registry still holds %d surfaces", registry.Len())
	}
}

func TestResolveMatchesHostAndPluginContract(t *testing.T) {
	cases := []struct {
		public   string
		path     string
		expected string
	}{
		{"", "link/x", "http://127.0.0.1:40775/link/x"},
		{"", "/link/x", "http://127.0.0.1:40775/link/x"},
		{"https://example.test/plugin/com.fde2e.bu", "link/x", "https://example.test/plugin/com.fde2e.bu/link/x"},
		{"https://example.test/plugin/com.fde2e.bu/", "/link/x", "https://example.test/plugin/com.fde2e.bu/link/x"},
		{"https://example.test/plugin/demo.plugin", "", "https://example.test/plugin/demo.plugin/"},
	}
	for _, c := range cases {
		got, err := Resolve(c.public, 40775, c.path)
		if err != nil {
			t.Fatalf("Resolve(%q,%q): %v", c.public, c.path, err)
		}
		if got != c.expected {
			t.Fatalf("Resolve(%q,%q) = %q, want %q", c.public, c.path, got, c.expected)
		}
	}
	if _, err := Resolve("", 1, "../etc/passwd"); err == nil {
		t.Fatal("Resolve accepted a traversal path")
	}
	if _, err := Resolve("", 1, "/link/x?token=1"); err == nil {
		t.Fatal("Resolve accepted a query in the path")
	}
}

func TestPathAllowedIsSegmentAware(t *testing.T) {
	prefixes := []string{"/link", "/api/executor"}
	cases := map[string]bool{
		"/link":                true,
		"/link/x":              true,
		"/link/":               true,
		"/linkx":               false,
		"/api/executor/redeem": true,
		"/api/execut":          false,
		"/executor":            false,
		"/link/../admin":       false,
	}
	for sub, want := range cases {
		if got := pathAllowed(prefixes, sub); got != want {
			t.Fatalf("pathAllowed(%q) = %v, want %v", sub, got, want)
		}
	}
}

func TestRegistryHandlerForwardsWithCleanHeaders(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/link"}, []string{"GET"})
	decl.MaxBodyBytes = 4096
	if _, err := registry.Allocate("demo.plugin", decl, "https://example.test"); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	// Point the registered surface at our test upstream: the registry assigned a
	// port nobody listens on; rewrite it before serving.
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = upstream.port(t)
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()

	handler := registry.RegistryHandler()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/abc", nil)
	req.Host = "omni2.fde2e.com"
	req.RemoteAddr = "203.0.113.9:5555"
	req.Header.Set("Cookie", "keel_session=secret")
	req.Header.Set("X-Tenant-ID", "forged-tenant")
	req.Header.Set("X-Bot-ID", "forged-bot")
	req.Header.Set("X-API-Key", "forged-key")
	req.Header.Set("Authorization", "Bearer keel_bot_deadbeef")
	req.Header.Set("X-Forwarded-Host", "forged.example")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	seen := upstream.lastRequest()
	if seen.path != "/link/abc" {
		t.Fatalf("upstream path = %q", seen.path)
	}
	if seen.host != fmt.Sprintf("127.0.0.1:%d", upstream.port(t)) {
		t.Fatalf("upstream Host = %q, want loopback", seen.host)
	}
	for _, name := range []string{"Cookie", "X-Tenant-ID", "X-Bot-ID", "X-API-Key", "Authorization"} {
		if value := seen.headers.Get(name); value != "" {
			t.Fatalf("header %s leaked upstream: %q", name, value)
		}
	}
	if got := seen.headers.Get("X-Forwarded-Host"); got != "omni2.fde2e.com" {
		t.Fatalf("X-Forwarded-Host = %q", got)
	}
	if got := seen.headers.Get("X-Forwarded-For"); got != "203.0.113.9" {
		t.Fatalf("X-Forwarded-For = %q", got)
	}
	// Response hygiene: Set-Cookie removed, plugin CORS preserved.
	if cookies := rec.Result().Header.Values("Set-Cookie"); len(cookies) != 0 {
		t.Fatalf("Set-Cookie survived: %v", cookies)
	}
	if origin := rec.Result().Header.Get("Access-Control-Allow-Origin"); origin != "chrome-extension://abc" {
		t.Fatalf("plugin CORS header was rewritten: %q", origin)
	}
	if rec.Result().Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("nosniff missing")
	}
}

func TestRegistryHandlerStripsDeploymentSecrets(t *testing.T) {
	// The operator key and the bootstrap token carry no recognisable prefix, so
	// the shape check alone would forward them to a plugin. A deployment secret
	// must never reach the loopback process.
	t.Setenv("KEEL_ADMIN_KEY", "operator-secret-value")
	t.Setenv("KEEL_BOOTSTRAP_TOKEN", "bootstrap-secret-value")
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = upstream.port(t)
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()
	handler := registry.RegistryHandler()

	for _, value := range []string{"Bearer operator-secret-value", "operator-secret-value", "Bearer bootstrap-secret-value"} {
		req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
		req.Header.Set("Authorization", value)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: status = %d", value, rec.Code)
		}
		if got := upstream.lastRequest().headers.Get("Authorization"); got != "" {
			t.Fatalf("deployment secret %q leaked upstream: %q", value, got)
		}
	}
	// A plugin's own token in the same deployment still travels.
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	req.Header.Set("Authorization", "Bearer plugin-capability-token")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got := upstream.lastRequest().headers.Get("Authorization"); got != "Bearer plugin-capability-token" {
		t.Fatalf("plugin token was stripped: %q", got)
	}
}

func TestRegistryHandlerPassesPluginBearerToken(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/api/executor"}, []string{"DELETE"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = upstream.port(t)
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()

	handler := registry.RegistryHandler()
	req := httptest.NewRequest(http.MethodDelete, "/plugin/demo.plugin/api/executor/credential", nil)
	req.Header.Set("Authorization", "Bearer plugin-capability-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := upstream.lastRequest().headers.Get("Authorization"); got != "Bearer plugin-capability-token" {
		t.Fatalf("plugin token was stripped: %q", got)
	}
}

func TestRegistryHandlerRefusals(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = upstream.port(t)
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()
	handler := registry.RegistryHandler()

	type expectation struct {
		method string
		path   string
		status int
		code   string
	}
	cases := []expectation{
		{http.MethodGet, "/plugin/unknown.plugin/link/x", http.StatusNotFound, "E_NO_BRIDGE"},
		{http.MethodGet, "/plugin/demo.plugin/admin/secret", http.StatusNotFound, "E_NO_BRIDGE"},
		{http.MethodGet, "/plugin/demo.plugin/link/../admin", http.StatusNotFound, "E_NO_BRIDGE"},
		{http.MethodPost, "/plugin/demo.plugin/link/x", http.StatusMethodNotAllowed, "E_METHOD"},
		{http.MethodGet, "/plugin/../demo.plugin/link/x", http.StatusNotFound, "E_NO_BRIDGE"},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != c.status {
			t.Fatalf("%s %s: status %d, want %d (body %s)", c.method, c.path, rec.Code, c.status, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s %s: body is not JSON: %s", c.method, c.path, rec.Body.String())
		}
		if body["code"] != c.code {
			t.Fatalf("%s %s: code %v, want %s", c.method, c.path, body["code"], c.code)
		}
		if body["gateway"] != KeyPrefix {
			t.Fatalf("%s %s: gateway marker missing", c.method, c.path)
		}
	}
	// A refused path never reaches the upstream.
	if upstream.lastRequest().path == "/admin/secret" {
		t.Fatal("refused path reached the upstream")
	}
	// 405 carries Allow.
	req := httptest.NewRequest(http.MethodPost, "/plugin/demo.plugin/link/x", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if allow := rec.Result().Header.Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("405 Allow = %q", allow)
	}
}

func TestRegistryHandlerBodyCeiling(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/api"}, []string{"POST"})
	decl.MaxBodyBytes = 1024
	if _, err := registry.Allocate("demo.plugin", decl, ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = upstream.port(t)
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()
	handler := registry.RegistryHandler()

	payload := strings.Repeat("x", 2048)
	req := httptest.NewRequest(http.MethodPost, "/plugin/demo.plugin/api/redeem", strings.NewReader(payload))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	// The documented answer is a platform 413: an oversized body is the client's
	// mistake, not an unreachable plugin (the MaxBytesReader error reaches the
	// proxy's ErrorHandler wrapped in url.Error, so it must be unwrapped).
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 (body %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", rec.Body.String())
	}
	if body["code"] != "E_BODY_TOO_LARGE" || body["gateway"] != KeyPrefix {
		t.Fatalf("body = %v", body)
	}
	// The ceiling still holds upstream: no more than the declared bytes arrive.
	if body := upstream.lastRequest().body; len(body) > 1024 {
		t.Fatalf("upstream received %d body bytes past the %d ceiling", len(body), 1024)
	}
}

func TestRegistryHandlerRateLimit(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = upstream.port(t)
	registry.entries["demo.plugin"] = surface
	// An exhausted bucket: every request is refused.
	registry.limiters["demo.plugin"] = &limiterEntry{bucket: rate.NewLimiter(0, 0), inflight: make(chan struct{}, 4)}
	registry.mu.Unlock()
	handler := registry.RegistryHandler()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if rec.Result().Header.Get("Retry-After") == "" {
		t.Fatal("Retry-After missing")
	}
}

func TestRegistryHandlerConcurrencyLimit(t *testing.T) {
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	registry.limiters["demo.plugin"] = &limiterEntry{
		bucket:   rate.NewLimiter(rate.Inf, 0),
		inflight: make(chan struct{}, 0), // never admits
	}
	registry.mu.Unlock()
	handler := registry.RegistryHandler()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestUpstreamDownIs502WithoutInternals(t *testing.T) {
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/link"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	handler := registry.RegistryHandler()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "127.0.0.1") || strings.Contains(rec.Body.String(), "connect") {
		t.Fatalf("502 body leaks internals: %s", rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["code"] != "E_BRIDGE_UPSTREAM" {
		t.Fatalf("code = %v", body["code"])
	}
}

// wsEchoUpstream is a loopback WebSocket server: it echoes text frames until the
// peer closes. It stands in for the BU sidecar's /executor surface.
func wsEchoUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			typ, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			if err := conn.Write(context.Background(), typ, data); err != nil {
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestWebSocketUpgradeIsBridged(t *testing.T) {
	upstream := wsEchoUpstream(t)
	port := upstream.Listener.Addr().(*net.TCPAddr).Port
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/executor"}, []string{"GET"})
	decl.WebSocket = true
	if _, err := registry.Allocate("demo.plugin", decl, ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = port
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()

	gateway := httptest.NewServer(registry.RegistryHandler())
	t.Cleanup(gateway.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(gateway.URL, "http") + "/plugin/demo.plugin/executor"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial through the bridge: %v", err)
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"hello":"executor"}`)); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != `{"hello":"executor"}` {
		t.Fatalf("echo = %q", string(data))
	}
}

func TestWebSocketUpgradeRefusedWhenUndeclared(t *testing.T) {
	upstream := wsEchoUpstream(t)
	port := upstream.Listener.Addr().(*net.TCPAddr).Port
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/executor"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = port
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()
	gateway := httptest.NewServer(registry.RegistryHandler())
	t.Cleanup(gateway.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(gateway.URL, "http") + "/plugin/demo.plugin/executor"
	_, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err == nil {
		t.Fatal("undeclared upgrade was accepted")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %v, want 403", resp)
	}
}

// --- security review regressions (PR #37 CHANGES_REQUESTED) -----------------

// upgradeRequest builds a request carrying an Upgrade/Connection pair and the
// given method/body, so the upgrade gate can be exercised without a real dial.
func upgradeRequest(t *testing.T, method, path, upgradeToken string, body io.Reader) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if upgradeToken != "" {
		req.Header.Set("Upgrade", upgradeToken)
		req.Header.Set("Connection", "Upgrade")
	}
	return req
}

// registerForTest points a registered surface at a real listener.
func registerForTest(t *testing.T, registry *Registry, decl *pluginpkg.NetworkBridgeDecl, port int) {
	t.Helper()
	if _, err := registry.Allocate("demo.plugin", decl, ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = port
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()
}

// TestUpgradeHeadersDoNotBypassTheBodyCeiling (review P0-1): on a plugin that
// DECLARES websocket, a POST carrying Upgrade/Connection must not become a
// second transport; it is refused as an upgrade (403), never forwarded.
func TestUpgradeHeadersDoNotBypassTheBodyCeiling(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/api"}, []string{"GET", "POST"})
	decl.WebSocket = true
	decl.MaxBodyBytes = 1024
	registerForTest(t, registry, decl, upstream.port(t))
	handler := registry.RegistryHandler()

	payload := strings.Repeat("x", 64<<10)
	req := upgradeRequest(t, http.MethodPost, "/plugin/demo.plugin/api/redeem", "websocket", strings.NewReader(payload))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("upgrade-flagged POST status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if body := upstream.lastRequest().body; len(body) > 0 {
		t.Fatalf("upgrade-flagged POST reached the upstream with %d bytes", len(body))
	}

	// The plain POST still gets the documented 413, so the ceiling is intact.
	req = httptest.NewRequest(http.MethodPost, "/plugin/demo.plugin/api/redeem", strings.NewReader(payload))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("plain POST status = %d, want 413", rec.Code)
	}
}

// TestUpgradeHeadersPayTheRateBudget (review P0-1/P1-4): upgrade-flagged requests
// consume the token bucket, so a flood cannot ride an unlimited path.
func TestUpgradeHeadersPayTheRateBudget(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/executor"}, []string{"GET"})
	decl.WebSocket = true
	registerForTest(t, registry, decl, upstream.port(t))
	registry.mu.Lock()
	registry.limiters["demo.plugin"] = &limiterEntry{
		bucket:   rate.NewLimiter(0, 0), // exhausted
		inflight: make(chan struct{}, 4),
		upgrades: make(chan struct{}, 1),
	}
	registry.mu.Unlock()
	handler := registry.RegistryHandler()

	req := upgradeRequest(t, http.MethodGet, "/plugin/demo.plugin/executor", "websocket", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("upgrade with an exhausted bucket = %d, want 429", rec.Code)
	}
}

// TestNonWebSocketUpgradeTokenIsRefused (review P1-3): the stdlib proxy bridges
// a 101 for ANY Upgrade token, so the platform must refuse every token except a
// declared websocket.
func TestNonWebSocketUpgradeTokenIsRefused(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/link"}, []string{"GET"}), upstream.port(t))
	handler := registry.RegistryHandler()

	for _, token := range []string{"h2c", "HTTP/2.0", "TLS/1.3"} {
		req := upgradeRequest(t, http.MethodGet, "/plugin/demo.plugin/link/x", token, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Upgrade: %s → %d, want 403", token, rec.Code)
		}
	}
	// websocket itself is refused when the plugin did not declare it.
	req := upgradeRequest(t, http.MethodGet, "/plugin/demo.plugin/link/x", "websocket", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("undeclared websocket → %d, want 403", rec.Code)
	}
	// No upgrade header: the ordinary request still forwards.
	req = httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("plain GET → %d, want 200", rec.Code)
	}
}

// TestOpenUpgradesHaveTheirOwnGate (review P1-4): upgraded connections take a
// smaller sub-gate, so they can never occupy the whole in-flight budget.
func TestOpenUpgradesHaveTheirOwnGate(t *testing.T) {
	upstream := wsEchoUpstream(t)
	port := upstream.Listener.Addr().(*net.TCPAddr).Port
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/executor"}, []string{"GET"})
	decl.WebSocket = true
	registerForTest(t, registry, decl, port)
	registry.mu.Lock()
	registry.limiters["demo.plugin"] = &limiterEntry{
		bucket:   rate.NewLimiter(rate.Inf, 0),
		inflight: make(chan struct{}, 16),
		upgrades: make(chan struct{}, 0), // every upgrade refused
	}
	registry.mu.Unlock()
	handler := registry.RegistryHandler()

	req := upgradeRequest(t, http.MethodGet, "/plugin/demo.plugin/executor", "websocket", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("saturated upgrade gate = %d, want 503", rec.Code)
	}

	// An ordinary request still passes: the upgrade gate is separate.
	req = httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/executor", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusServiceUnavailable {
		t.Fatalf("ordinary request starved by the upgrade gate: %d", rec.Code)
	}
}

// TestRegistryHandlerStripsSessionAndTicketCredentials (review P1-1): the
// session bearer, the browser ticket (header and query) and any non-Bearer
// scheme must never reach a plugin.
func TestRegistryHandlerStripsSessionAndTicketCredentials(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/link"}, []string{"GET"}), upstream.port(t))
	handler := registry.RegistryHandler()

	cases := []struct {
		name   string
		header string
	}{
		{"session bearer", "Bearer keel_sess_v1.c2Vzc2lvbi1pZC1oZXJl.macie"},
		{"ticket bearer", "Bearer keel_wvt_v1.cGF5bG9hZA.c2ig"},
		{"bare keel token", "keel_sess_v1.c2Vzc2lvbi1pZC1oZXJl.macie"},
		{"basic auth", "Basic dXNlcjpwYXNz"},
		{"bot key", "Bearer keel_bot_deadbeef"},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
		req.Header.Set("Authorization", c.header)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if got := upstream.lastRequest().headers.Get("Authorization"); got != "" {
			t.Fatalf("%s leaked upstream: %q", c.name, got)
		}
	}

	// The ticket header and the ?ticket= query are stripped too.
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x?ticket=keel_wvt_v1.abc.def&keep=1", nil)
	req.Header.Set("X-Keel-Ticket", "keel_wvt_v1.abc.def")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	seen := upstream.lastRequest()
	if got := seen.headers.Get("X-Keel-Ticket"); got != "" {
		t.Fatalf("ticket header leaked upstream: %q", got)
	}
	if strings.Contains(seen.query, "ticket=") {
		t.Fatalf("ticket query leaked upstream: %q", seen.query)
	}
	if !strings.Contains(seen.query, "keep=1") {
		t.Fatalf("unrelated query param was dropped: %q", seen.query)
	}

	// A plugin's own token in the same deployment still travels.
	req = httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	req.Header.Set("Authorization", "Bearer plugin-capability-token")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got := upstream.lastRequest().headers.Get("Authorization"); got != "Bearer plugin-capability-token" {
		t.Fatalf("plugin token was stripped: %q", got)
	}
}

// TestRegistryHandlerStripsOriginWideningResponseHeaders (review P1-2): a plugin
// may not register a whole-origin service worker or set origin-wide state policy.
func TestRegistryHandlerStripsOriginWideningResponseHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Service-Worker-Allowed", "/")
		w.Header().Set("Clear-Site-Data", `"*"`)
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.Header().Set("Content-Security-Policy-Report-Only", "default-src *")
		w.Header().Set("Strict-Transport-Security", "max-age=63072000")
		_, _ = w.Write([]byte("<html>plugin page</html>"))
	}))
	t.Cleanup(server.Close)
	port := server.Listener.Addr().(*net.TCPAddr).Port
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/ui"}, []string{"GET"}), port)
	handler := registry.RegistryHandler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/ui/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	for _, name := range droppedResponseHeaders {
		if value := rec.Result().Header.Get(name); value != "" {
			t.Fatalf("%s survived the platform: %q", name, value)
		}
	}
	// Plugin content headers the platform does not police stay intact.
	if got := rec.Result().Header.Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Fatalf("plugin Content-Type was rewritten: %q", got)
	}
}

// TestPathRefusalDoesNotDisclosePluginExistence (review P2-1): the two refusal
// shapes must be indistinguishable to a probing client.
func TestPathRefusalDoesNotDisclosePluginExistence(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/link"}, []string{"GET"}), upstream.port(t))
	handler := registry.RegistryHandler()

	unknown := httptest.NewRecorder()
	handler.ServeHTTP(unknown, httptest.NewRequest(http.MethodGet, "/plugin/absent.plugin/link/x", nil))
	outside := httptest.NewRecorder()
	handler.ServeHTTP(outside, httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/admin/secret", nil))
	if unknown.Code != outside.Code {
		t.Fatalf("statuses differ: unknown=%d outside=%d", unknown.Code, outside.Code)
	}
	var a, b map[string]any
	_ = json.Unmarshal(unknown.Body.Bytes(), &a)
	_ = json.Unmarshal(outside.Body.Bytes(), &b)
	if a["error"] != b["error"] {
		t.Fatalf("messages disclose plugin existence: %q vs %q", a["error"], b["error"])
	}
}

// TestTicketQueryIsStrippedEvenWhenPercentEncoded (review P1-1): the dropped
// parameter is matched by its decoded name, so %74icket cannot smuggle a ticket.
func TestTicketQueryIsStrippedEvenWhenPercentEncoded(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/link"}, []string{"GET"}), upstream.port(t))
	handler := registry.RegistryHandler()

	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x?%74icket=keel_wvt_v1.a.b&x=1", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	seen := upstream.lastRequest()
	if strings.Contains(seen.query, "icket=") {
		t.Fatalf("percent-encoded ticket param leaked upstream: %q", seen.query)
	}
	if !strings.Contains(seen.query, "x=1") {
		t.Fatalf("unrelated param was dropped: %q", seen.query)
	}
}

// TestMultipleAuthorizationHeadersNeverCarryKeelCredentials (review P1-1):
// two Authorization headers must not smuggle a Keel credential into the value
// that is forwarded; a duplicated plugin token is dropped too (one value only).
func TestMultipleAuthorizationHeadersNeverCarryKeelCredentials(t *testing.T) {
	upstream := newEchoUpstream(t)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/link"}, []string{"GET"}), upstream.port(t))
	handler := registry.RegistryHandler()

	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	req.Header.Add("Authorization", "Bearer plugin-capability-token")
	req.Header.Add("Authorization", "Bearer keel_sess_v1.abc.def")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got := upstream.lastRequest().headers.Get("Authorization"); got != "" {
		t.Fatalf("multi-value Authorization leaked upstream: %q", got)
	}
}

// --- security re-review regressions (1xx forwarding + multi-value Connection) --

// A non-terminal 1xx reaches the client through the stdlib ReverseProxy's own
// Got1xxResponse trace, which writes the interim header block to the
// ResponseWriter BEFORE ModifyResponse ever runs. Without a transport-level
// strip, a plugin can therefore smuggle Set-Cookie / Clear-Site-Data (review P1)
// past the final-response sanitizer: the browser applies a 1xx header block
// immediately, while /plugin/ is the platform origin.
//
// 100 Continue and 103 Early Hints both travel this path; the fix must cover
// every non-terminal 1xx without dropping a legitimate hint (Link preload).
func TestInterimResponsesAreSanitizedToo(t *testing.T) {
	for _, code := range []int{http.StatusContinue, http.StatusEarlyHints} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hints := w.Header()
				hints.Set("Link", "</style.css>; rel=preload; as=style")
				hints.Set("Set-Cookie", "smuggled=1; Path=/")
				hints.Set("Clear-Site-Data", `"*"`)
				hints.Set("Service-Worker-Allowed", "/")
				hints.Set("Content-Security-Policy", "default-src *")
				w.WriteHeader(code)
				// A later final response must not inherit the interim header map.
				hints.Del("Set-Cookie")
				hints.Del("Clear-Site-Data")
				hints.Del("Service-Worker-Allowed")
				hints.Del("Content-Security-Policy")
				hints.Del("Link")
				w.Header().Set("Content-Type", "text/plain")
				_, _ = w.Write([]byte("final body"))
			}))
			t.Cleanup(server.Close)
			port := server.Listener.Addr().(*net.TCPAddr).Port
			registry := NewRegistry(nil)
			registerForTest(t, registry, testDecl([]string{"/hints"}, []string{"GET"}), port)
			gateway := httptest.NewServer(registry.RegistryHandler())
			t.Cleanup(gateway.Close)

			// The assertion has to be made at the wire: an httptest.ResponseRecorder
			// collapses 1xx into the final response, so it cannot show what the
			// browser actually received mid-stream.
			var interim []http.Header
			client := &http.Client{Transport: &interimRecordingTransport{
				inner: http.DefaultTransport,
				on1xx: func(header http.Header) { interim = append(interim, header.Clone()) },
			}}
			resp, err := client.Get(gateway.URL + "/plugin/demo.plugin/hints")
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("final status = %d", resp.StatusCode)
			}
			if len(interim) == 0 {
				t.Fatalf("no interim response reached the client; the %d block was never forwarded", code)
			}
			for _, header := range interim {
				for _, name := range append([]string{"Set-Cookie"}, droppedResponseHeaders...) {
					if value := header.Get(name); value != "" {
						t.Fatalf("%s reached the client in a %d block: %q", name, code, value)
					}
				}
				// Selective, not wholesale: a legitimate early hint still travels.
				if len(header.Values("Link")) == 0 {
					t.Fatalf("legitimate Link hint was stripped from the %d block", code)
				}
			}
			// The final response is sanitized as before (regression guard).
			for _, name := range append([]string{"Set-Cookie"}, droppedResponseHeaders...) {
				if value := resp.Header.Get(name); value != "" {
					t.Fatalf("%s reached the client on the final response: %q", name, value)
				}
			}
		})
	}
}

// interimRecordingTransport records every 1xx header block the client sees.
type interimRecordingTransport struct {
	inner http.RoundTripper
	on1xx func(http.Header)
}

func (t *interimRecordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	trace := &httptrace.ClientTrace{Got1xxResponse: func(code int, header textproto.MIMEHeader) error {
		t.on1xx(http.Header(header))
		return nil
	}}
	return t.inner.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
}

// A second Connection value must not hide an upgrade: Header.Get only returns the
// first value, so "Connection: keep-alive" + "Connection: Upgrade" used to read as
// a non-upgrade and skip the declared-websocket gate (review P2).
func TestDuplicateConnectionValuesCannotHideAnUpgrade(t *testing.T) {
	upstream := wsEchoUpstream(t)
	port := upstream.Listener.Addr().(*net.TCPAddr).Port
	registry := NewRegistry(nil)
	if _, err := registry.Allocate("demo.plugin", testDecl([]string{"/executor"}, []string{"GET"}), ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	registry.mu.Lock()
	surface := registry.entries["demo.plugin"]
	surface.Port = port
	registry.entries["demo.plugin"] = surface
	registry.mu.Unlock()
	handler := registry.RegistryHandler()

	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/executor", nil)
	req.Header.Add("Connection", "keep-alive")
	req.Header.Add("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	// The plugin did not declare websocket: however Connection is spelled, the
	// upgrade gate must see it and refuse with 403 before any tunnel exists.
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (multi-value Connection hid the upgrade)", rec.Code)
	}
}

// A second Connection value must equally not hide an upgrade the plugin DID
// declare: the request is a GET on a declared websocket surface, so it is a
// legitimate upgrade — the point is that it must still pay the upgrade sub-gate
// and reach the socket path instead of being forwarded as a plain request.
func TestDuplicateConnectionValuesStillCountAsAnUpgrade(t *testing.T) {
	registry := NewRegistry(nil)
	decl := testDecl([]string{"/executor"}, []string{"GET"})
	decl.WebSocket = true
	if _, err := registry.Allocate("demo.plugin", decl, ""); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	limiter := registry.limiterFor("demo.plugin")
	if limiter == nil {
		t.Fatal("no limiter")
	}
	// Fill the upgrade sub-gate; a real upgrade must then get 503 even though the
	// ordinary budget has room. If multi-value Connection were treated as a plain
	// request, this would be forwarded and never touch the sub-gate.
	for i := 0; i < cap(limiter.upgrades); i += 1 {
		limiter.upgrades <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(limiter.upgrades); i += 1 {
			<-limiter.upgrades
		}
	}()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/executor", nil)
	req.Header.Add("Connection", "keep-alive")
	req.Header.Add("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	registry.RegistryHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 from the upgrade sub-gate", rec.Code)
	}
}

// Multiple interim blocks in one response: every block must be sanitized, not just
// the first (a plugin could emit 103, strip, 103, strip, 200 and keep smuggling).
func TestEveryInterimBlockIsSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 3; i++ {
			w.Header().Set("Set-Cookie", "smuggled=1; Path=/")
			w.Header().Set("Clear-Site-Data", `"*"`)
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Del("Set-Cookie")
			w.Header().Del("Clear-Site-Data")
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("final"))
	}))
	t.Cleanup(server.Close)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/hints"}, []string{"GET"}), server.Listener.Addr().(*net.TCPAddr).Port)
	gateway := httptest.NewServer(registry.RegistryHandler())
	t.Cleanup(gateway.Close)

	var blocks int
	client := &http.Client{Transport: &interimRecordingTransport{inner: http.DefaultTransport, on1xx: func(header http.Header) {
		blocks++
		if v := header.Get("Set-Cookie"); v != "" {
			t.Errorf("block %d leaked Set-Cookie %q", blocks, v)
		}
		if v := header.Get("Clear-Site-Data"); v != "" {
			t.Errorf("block %d leaked Clear-Site-Data %q", blocks, v)
		}
	}}}
	resp, err := client.Get(gateway.URL + "/plugin/demo.plugin/hints")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if blocks < 3 {
		t.Fatalf("only %d interim blocks reached the client, want 3", blocks)
	}
}

// Trailers are copied to the client after the body, outside ModifyResponse: a
// plugin could therefore smuggle Set-Cookie / Clear-Site-Data in the trailer map
// even though the final-response header map is clean (self-review, same class as
// the 1xx finding). A legitimate trailer must survive.
func TestTrailerSmugglingIsSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "Set-Cookie, Clear-Site-Data, X-Plugin-Trace")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("body"))
		w.Header().Set("Set-Cookie", "smuggled=1; Path=/")
		w.Header().Set("Clear-Site-Data", `"*"`)
		w.Header().Set("X-Plugin-Trace", "abc123")
	}))
	t.Cleanup(server.Close)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/t"}, []string{"GET"}), server.Listener.Addr().(*net.TCPAddr).Port)
	gateway := httptest.NewServer(registry.RegistryHandler())
	t.Cleanup(gateway.Close)

	resp, err := http.Get(gateway.URL + "/plugin/demo.plugin/t/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if got := resp.Trailer.Get("Set-Cookie"); got != "" {
		t.Fatalf("Set-Cookie survived in a trailer: %q", got)
	}
	if got := resp.Trailer.Get("Clear-Site-Data"); got != "" {
		t.Fatalf("Clear-Site-Data survived in a trailer: %q", got)
	}
	if got := resp.Trailer.Get("X-Plugin-Trace"); got != "abc123" {
		t.Fatalf("legitimate trailer was lost: %q", got)
	}
	// The announcement must not promise a trailer that was refused.
	if announced := resp.Header.Get("Trailer"); strings.Contains(strings.ToLower(announced), "set-cookie") {
		t.Fatalf("Trailer announcement still names a refused trailer: %q", announced)
	}
}

// The trailer-sanitizing body wrapper sits in the streaming path: an
// event-stream must still reach the client as it is written, not when the
// upstream finishes (the bridge sets FlushInterval=-1 for exactly this).
func TestStreamingSurvivesTheTrailerWrapper(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = fmt.Fprintf(w, "event: first\n\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = fmt.Fprintf(w, "event: second\n\n")
	}))
	t.Cleanup(func() { close(release); server.Close() })
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/sse"}, []string{"GET"}), server.Listener.Addr().(*net.TCPAddr).Port)
	gateway := httptest.NewServer(registry.RegistryHandler())
	t.Cleanup(gateway.Close)

	resp, err := http.Get(gateway.URL + "/plugin/demo.plugin/sse/")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	line := bufio.NewReader(resp.Body)
	got := make(chan string, 1)
	go func() {
		b, _ := line.ReadString('\n')
		got <- b
	}()
	select {
	case first := <-got:
		t.Logf("first line arrived while upstream was still blocked: %q", first)
		if first != "event: first\n" {
			t.Fatalf("unexpected first line %q", first)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no first event before the upstream finished: streaming was buffered")
	}
}

// At the wire, the browser must see the surviving trailer announced exactly once
// and no refused trailer at all — a Go client folds the announcement into
// resp.Trailer, so the raw bytes are the only honest view.
func TestTrailerWireShapeIsClean(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "Set-Cookie, X-Plugin-Trace")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("body"))
		w.Header().Set("Set-Cookie", "smuggled=1; Path=/")
		w.Header().Set("X-Plugin-Trace", "abc")
	}))
	t.Cleanup(server.Close)
	registry := NewRegistry(nil)
	registerForTest(t, registry, testDecl([]string{"/t"}, []string{"GET"}), server.Listener.Addr().(*net.TCPAddr).Port)
	gateway := httptest.NewServer(registry.RegistryHandler())
	t.Cleanup(gateway.Close)

	addr := strings.TrimPrefix(gateway.URL, "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = fmt.Fprintf(conn, "GET /plugin/demo.plugin/t/ HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	reader := bufio.NewReader(conn)
	var raw strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			raw.WriteString(line)
		}
		if err != nil {
			break
		}
	}
	wire := raw.String()
	t.Logf("WIRE:\n%s", wire)
	lower := strings.ToLower(wire)
	if strings.Contains(lower, "set-cookie") {
		t.Fatalf("wire mentions Set-Cookie at all")
	}
	if !strings.Contains(wire, "X-Plugin-Trace") {
		t.Fatalf("legitimate trailer vanished from the wire")
	}
}
