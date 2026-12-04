package netbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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
func (u *echoUpstream) record() (host, path, method, body string, headers http.Header) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lastHost, u.lastPath, u.lastMethod, u.lastBody, u.lastHeaders.Clone()
}

// lastRequest is a convenience for the common "read everything" assertions.
func (u *echoUpstream) lastRequest() echoRecord {
	host, path, method, body, headers := u.record()
	return echoRecord{host: host, path: path, method: method, body: body, headers: headers}
}

type echoRecord struct {
	host    string
	path    string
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
