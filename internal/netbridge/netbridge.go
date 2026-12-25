// Package netbridge is the platform-provided loopback HTTP surface of a plugin
// (change keel-plugin-network-bridge).
//
// The model Owner fixed on 2026-12-05: a plugin listens on a loopback port and
// nothing else; Keel is the platform that owns the public origin, so a plugin's
// HTTP surface is exposed at `<deployment origin>/plugin/<plugin-id>/<path>` and
// reverse-proxied to the plugin's loopback port. A plugin never creates a public
// domain, a vhost or a certificate, and a manifest can never ask for one.
//
// Three pieces:
//
//	Registry  assigns a loopback port before a sidecar spawns and publishes it
//	          under the plugin id with an allocation sequence; releasing by
//	          sequence keeps a re-activated plugin's new registration from being
//	          deleted by its predecessor's teardown.
//	Resolve   the one spelling of "public URL for a loopback path", shared by the
//	          host (the injected environment) and a plugin's own helper. The
//	          plugin's helper re-implements it in its language; the host-side
//	          test pins the algorithm.
//	Wrap      the forwarding handler: segment-aware prefix allowlist, method
//	          allowlist, body ceiling, per-plugin rate/concurrency bounds, and a
//	          httputil.ReverseProxy tuned for streaming and WebSocket upgrades.
//
// Security boundary: the plugin's own capability token authorizes the request
// (Keel does not hold plugin credentials). The platform strips every identity
// header it injected for its own API and every Keel credential shape, rewrites
// the upstream Host to loopback (the plugin's DNS-rebinding guard rejects
// anything else), and deletes Set-Cookie from responses so a plugin can never
// write state on the platform's origin.
package netbridge

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/jixoai/keel/internal/pluginpkg"
)

// Environment variable names the host injects into a sidecar whose manifest
// declares `provides.network_bridge`. The manifest names them in `entry.env`;
// the values are host-generated (a manifest can ask for a name, never supply a
// value), the same discipline as plugincontext's callback URL/secret.
const (
	// EnvPort is the assigned integer loopback port.
	EnvPort = "KEEL_NETWORK_BRIDGE_PORT"
	// EnvLoopback is `http://127.0.0.1:<port>`.
	EnvLoopback = "KEEL_NETWORK_BRIDGE_LOOPBACK"
	// EnvPublic is `<deployment origin>/plugin/<plugin-id>`, or "" when the
	// deployment declares no public origin.
	EnvPublic = "KEEL_NETWORK_BRIDGE_PUBLIC"
	// EnvRunID is the per-allocation nonce; a sidecar that caches a URL across a
	// restart can compare it and notice the value is stale.
	EnvRunID = "KEEL_NETWORK_BRIDGE_RUN_ID"
)

// Defaults and ceilings of the forwarding boundary.
const (
	// DefaultMaxBodyBytes is the body ceiling when neither the manifest nor the
	// deployment narrows it.
	DefaultMaxBodyBytes int64 = 1 << 20
	// HardMaxBodyBytes is the deployment's absolute ceiling; a manifest may only
	// tighten it.
	HardMaxBodyBytes int64 = 4 << 20
	// DefaultRPS and DefaultBurst are the per-plugin token bucket.
	DefaultRPS   = 10
	DefaultBurst = 20
	// DefaultConcurrent bounds in-flight forwarded requests per plugin.
	DefaultConcurrent = 64
	// KeyPrefix marks every platform refusal so a client can tell it from the
	// plugin's own response.
	KeyPrefix = "keel-plugin-network-bridge"
)

// Errors callers may match.
var (
	// ErrNoBridge means the plugin has no registered bridge surface (unknown,
	// not enabled, or the deployment switch is off).
	ErrNoBridge = errors.New("netbridge: no bridge surface for this plugin")
	// ErrNoPublicBase means the deployment declares no public origin; the bridge
	// can still serve loopback URLs but cannot hand out a public one.
	ErrNoPublicBase = errors.New("netbridge: the deployment declares no public base URL")
)

// Decl is the resolved declaration of one bridge surface: the manifest's
// provides.network_bridge plus the deployment facts that shape the forwarding.
type Decl struct {
	Prefixes     []string
	Methods      map[string]bool
	WebSocket    bool
	MaxBodyBytes int64
	// PublicBase is `<deployment origin>/plugin/<plugin-id>`; empty when the
	// deployment has no origin.
	PublicBase string
}

// DeclFromManifest resolves the manifest block plus deployment facts into a
// Decl. It returns (Decl{}, false) for a manifest without the block. The
// manifest was already validated at install, so this only applies defaults and
// the deployment ceiling (a manifest narrows, never widens).
func DeclFromManifest(decl *pluginpkg.NetworkBridgeDecl, pluginID, publicBaseURL string) (Decl, bool) {
	if decl == nil || decl.Empty() {
		return Decl{}, false
	}
	limit := decl.MaxBodyBytes
	switch {
	case limit <= 0:
		limit = DefaultMaxBodyBytes
	case limit > HardMaxBodyBytes:
		limit = HardMaxBodyBytes
	}
	methods := make(map[string]bool, len(decl.Methods)+2)
	for _, method := range decl.Methods {
		methods[method] = true
	}
	// A GET declaration covers HEAD (the same resource, no body expected), and
	// OPTIONS is always answered locally for a browser's CORS preflight.
	if methods[http.MethodGet] {
		methods[http.MethodHead] = true
	}
	methods[http.MethodOptions] = true
	return Decl{
		Prefixes:     append([]string(nil), decl.Prefixes...),
		Methods:      methods,
		WebSocket:    decl.WebSocket,
		MaxBodyBytes: limit,
		PublicBase:   pluginpkg.NetworkBridgePublicBase(publicBaseURL, pluginID),
	}, true
}

// Surface is one registered bridge: the plugin id, the assigned loopback port,
// the allocation sequence and the declaration.
type Surface struct {
	PluginID string `json:"pluginId"`
	Port     int    `json:"port"`
	Seq      uint64 `json:"seq"`
	RunID    string `json:"runId"`
	Public   string `json:"public,omitempty"`
	Decl     Decl   `json:"-"`
}

// LocalBase is the loopback base URL of the surface.
func (s Surface) LocalBase() string { return "http://" + loopbackHostPort(s.Port) }

// PickFreePort binds a loopback port and closes it again, returning the number.
// Design D1-B: the sidecar protocol stays frozen (no port back-channel), so the
// host reserves nothing and the plugin binds the handed port itself; the window
// between close and the plugin's bind is observable as a 502 at the bridge
// (`E_BRIDGE_UPSTREAM`), never as a silent success.
func PickFreePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("netbridge: reserve a loopback port: %w", err)
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("netbridge: the reserved listener is not TCP")
	}
	return addr.Port, nil
}

// Registry is the process-in-memory table of bridge surfaces. It is a
// projection, never a durable fact: the truth is the plugin's lifecycle state
// (enabled or not), so a process restart starts empty and the assembly
// re-registers.
type Registry struct {
	log *slog.Logger
	// secrets are the deployment's own credentials (see deploymentCredentialValues);
	// captured once so every surface strips the same set.
	secrets  []string
	mu       sync.RWMutex
	seq      uint64
	entries  map[string]Surface
	limiters map[string]*limiterEntry
}

// limiterEntry is the per-plugin rate bucket and concurrency semaphore. It is
// recreated on allocation so a re-enabled plugin does not inherit the previous
// process's exhausted budget.
type limiterEntry struct {
	bucket   *rate.Limiter
	inflight chan struct{}
	// upgrades is the WebSocket sub-gate: an upgraded connection lives until the
	// peer closes it, so it must not be able to occupy the whole in-flight budget
	// and starve ordinary API calls (review P1-4).
	upgrades chan struct{}
	// deploymentSecrets are the platform's own credentials (KEEL_ADMIN_KEY,
	// KEEL_BOOTSTRAP_TOKEN): forwarded requests never carry them.
	deploymentSecrets []string
}

// NewRegistry builds an empty registry.
func NewRegistry(log *slog.Logger) *Registry {
	if log == nil {
		log = slog.Default()
	}
	return &Registry{log: log, secrets: deploymentCredentialValues(),
		entries: make(map[string]Surface), limiters: make(map[string]*limiterEntry)}
}

// randomRunID returns 16 hex characters from crypto/rand.
func randomRunID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("netbridge: generate run id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// Allocate registers a surface for a plugin: it picks a free loopback port, mints
// a run id and stores the declaration. A previous registration for the same id is
// released first (one plugin id serves one surface), and the returned sequence
// identifies this allocation for Release.
func (r *Registry) Allocate(pluginID string, decl *pluginpkg.NetworkBridgeDecl, publicBaseURL string) (Surface, error) {
	declResolved, ok := DeclFromManifest(decl, pluginID, publicBaseURL)
	if !ok {
		return Surface{}, fmt.Errorf("netbridge: plugin %s declares no network_bridge", pluginID)
	}
	port, err := PickFreePort()
	if err != nil {
		return Surface{}, err
	}
	runID, err := randomRunID()
	if err != nil {
		return Surface{}, err
	}
	r.mu.Lock()
	r.seq++
	surface := Surface{
		PluginID: pluginID,
		Port:     port,
		Seq:      r.seq,
		RunID:    runID,
		Public:   declResolved.PublicBase,
		Decl:     declResolved,
	}
	r.entries[pluginID] = surface
	r.limiters[pluginID] = &limiterEntry{
		bucket:            rate.NewLimiter(rate.Limit(DefaultRPS), DefaultBurst),
		inflight:          make(chan struct{}, DefaultConcurrent),
		upgrades:          make(chan struct{}, DefaultConcurrent/4),
		deploymentSecrets: r.secrets,
	}
	r.mu.Unlock()
	r.log.Info("plugin network bridge registered", "plugin", pluginID, "port", port,
		"public", declResolved.PublicBase != "", "ws", declResolved.WebSocket, "seq", surface.Seq)
	return surface, nil
}

// Release removes the registration when it still belongs to seq. A stale
// teardown (an older instance stopping after a newer one registered) is a no-op,
// so a re-enabled plugin keeps its new surface.
func (r *Registry) Release(pluginID string, seq uint64) {
	r.mu.Lock()
	entry, present := r.entries[pluginID]
	if !present || entry.Seq != seq {
		r.mu.Unlock()
		return
	}
	delete(r.entries, pluginID)
	delete(r.limiters, pluginID)
	r.mu.Unlock()
	r.log.Info("plugin network bridge released", "plugin", pluginID, "port", entry.Port, "seq", seq)
}

// Lookup returns the current surface of a plugin.
func (r *Registry) Lookup(pluginID string) (Surface, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	surface, ok := r.entries[pluginID]
	return surface, ok
}

// Len reports how many surfaces are registered (diagnostics).
func (r *Registry) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.entries)
}

// Environment renders the four host-generated variables for a surface. It
// returns the full NAME→value map; the caller injects only the names the
// manifest declared in entry.env (SidecarLoader.environment).
func (s Surface) Environment() map[string]string {
	env := map[string]string{
		EnvPort:     fmt.Sprintf("%d", s.Port),
		EnvLoopback: s.LocalBase(),
		EnvPublic:   s.Public,
		EnvRunID:    s.RunID,
	}
	return env
}

// loopbackHostPort renders 127.0.0.1:port (a plain IPv4 literal, so a Host
// header is unambiguous).
func loopbackHostPort(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// Resolve is the single spelling of "the URL of a loopback path": the host
// computes it for the injected environment and a plugin's helper computes the
// same value from the same environment. An empty publicBase means "no public
// origin": the answer is the loopback URL, never a fabricated public one.
func Resolve(publicBase string, port int, rawPath string) (string, error) {
	clean, err := CleanPath(rawPath)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(publicBase) == "" {
		return "http://" + loopbackHostPort(port) + "/" + clean, nil
	}
	return strings.TrimRight(publicBase, "/") + "/" + clean, nil
}

// CleanPath normalizes a plugin-relative path: a leading "/" is optional, the
// result has no leading slash, and the path is never empty (a bare origin
// request becomes ""). A "." or ".." segment is refused outright instead of
// being collapsed: a request that tries to climb is a mistake worth surfacing,
// not a path worth silently rewriting.
func CleanPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/" {
		return "", nil
	}
	if strings.ContainsAny(raw, "?#") {
		return "", fmt.Errorf("netbridge: path %q must not carry a query or fragment", raw)
	}
	for _, segment := range strings.Split(raw, "/") {
		if segment == "." || segment == ".." {
			return "", fmt.Errorf("netbridge: path %q carries a %q segment", raw, segment)
		}
	}
	// Collapse duplicate slashes only; the segment check above already refused
	// every climbing request.
	clean := path.Clean("/" + strings.TrimPrefix(raw, "/"))
	if clean == "/" {
		return "", nil
	}
	return strings.TrimPrefix(clean, "/"), nil
}

// RegistryHandler serves `/plugin/<plugin-id>/<path>`. It answers 404 for an
// unknown surface and dispatches the forwarding handler otherwise, so a plugin
// without `network_bridge` never reaches an upstream.
func (r *Registry) RegistryHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rest := strings.TrimPrefix(req.URL.Path, "/plugin/")
		if rest == "" || rest == req.URL.Path {
			writeGatewayError(w, http.StatusNotFound, "E_NO_BRIDGE", "no plugin bridge at this path", nil)
			return
		}
		id, sub, _ := strings.Cut(rest, "/")
		if !pluginpkg.ValidatePluginID(id) {
			writeGatewayError(w, http.StatusNotFound, "E_NO_BRIDGE", "no plugin bridge at this path", nil)
			return
		}
		surface, ok := r.Lookup(id)
		if !ok {
			// Same wording as an out-of-prefix refusal: a probing client must not
			// learn whether a plugin exists but declared another surface (P2-1).
			writeGatewayError(w, http.StatusNotFound, "E_NO_BRIDGE", pathRefusalMessage(), nil)
			return
		}
		r.limiterFor(id).serve(w, req, surface, "/"+sub)
	})
}

// newLimiter builds one plugin's budget. Callers pass the deployment secrets so a
// limiter created lazily (ProxyFor, a surface registered before the registry knew
// the plugin) strips the same values as every other surface.
func newLimiter(deploymentSecrets []string) *limiterEntry {
	return &limiterEntry{
		bucket:            rate.NewLimiter(rate.Limit(DefaultRPS), DefaultBurst),
		inflight:          make(chan struct{}, DefaultConcurrent),
		upgrades:          make(chan struct{}, DefaultConcurrent/4),
		deploymentSecrets: deploymentSecrets,
	}
}

// limiterFor returns the current per-plugin budget, creating a default one for a
// surface registered before the registry knew the plugin (tests).
func (r *Registry) limiterFor(pluginID string) *limiterEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.limiters[pluginID]
	if !ok || entry == nil {
		entry = &limiterEntry{
			bucket:            rate.NewLimiter(rate.Limit(DefaultRPS), DefaultBurst),
			inflight:          make(chan struct{}, DefaultConcurrent),
			upgrades:          make(chan struct{}, DefaultConcurrent/4),
			deploymentSecrets: r.secrets,
		}
		r.limiters[pluginID] = entry
	}
	return entry
}

// serve applies the declaration's allowlist and the resource bounds, then
// forwards. Every refusal happens before the reverse proxy runs.
func (l *limiterEntry) serve(w http.ResponseWriter, req *http.Request, surface Surface, subPath string) {
	decl := surface.Decl
	if !pathAllowed(decl.Prefixes, subPath) {
		writeGatewayError(w, http.StatusNotFound, "E_NO_BRIDGE",
			pathRefusalMessage(), nil)
		return
	}
	cleanSub, err := CleanPath(subPath)
	if err != nil {
		writeGatewayError(w, http.StatusBadRequest, "E_BAD_PATH", err.Error(), nil)
		return
	}
	upgradeType := requestUpgradeType(req)
	// An Upgrade is an HTTP GET (RFC 9110 §13.1.3): a POST/PUT/DELETE carrying
	// Upgrade/Connection must not become a second, unaudited transport. This also
	// closes the "any Upgrade token" tunnel: the stdlib ReverseProxy bridges 101
	// for every token (h2c, ...), so only the declared websocket token passes.
	if upgradeType != "" && (upgradeType != "websocket" || !decl.WebSocket || req.Method != http.MethodGet) {
		writeGatewayError(w, http.StatusForbidden, "E_NO_BRIDGE",
			upgradeRefusalMessage(upgradeType, decl.WebSocket), nil)
		return
	}
	if !decl.Methods[req.Method] {
		allow := methodAllowList(decl.Methods)
		w.Header().Set("Allow", allow)
		writeGatewayError(w, http.StatusMethodNotAllowed, "E_METHOD",
			fmt.Sprintf("method %s is not declared by the plugin", req.Method), map[string]any{"allow": allow})
		return
	}
	// Every request pays the same budget, upgrades included: a handshake is one
	// token and one in-flight slot, not a bypass. Upgrades additionally take the
	// smaller sub-gate, because an upgraded connection stays open and must not be
	// able to occupy the whole ordinary budget (review P0-1/P1-4).
	if !l.bucket.Allow() {
		w.Header().Set("Retry-After", "1")
		writeGatewayError(w, http.StatusTooManyRequests, "E_RATE_LIMITED",
			"the plugin's bridge budget is exhausted; retry shortly", nil)
		return
	}
	select {
	case l.inflight <- struct{}{}:
		defer func() { <-l.inflight }()
	default:
		writeGatewayError(w, http.StatusServiceUnavailable, "E_BUSY",
			"the plugin bridge has too many in-flight requests", nil)
		return
	}
	if upgradeType != "" {
		select {
		case l.upgrades <- struct{}{}:
			defer func() { <-l.upgrades }()
		default:
			writeGatewayError(w, http.StatusServiceUnavailable, "E_BUSY",
				"the plugin bridge has too many open upgrades", nil)
			return
		}
	}
	if req.Body != nil {
		// The body ceiling applies to every method, upgrade or not.
		req.Body = http.MaxBytesReader(w, req.Body, decl.MaxBodyBytes)
	}
	proxy := newProxy(surface, cleanSub, decl.MaxBodyBytes, l.deploymentSecrets)
	proxy.ServeHTTP(w, req)
}

// requestUpgradeType returns the Upgrade token a request asks for ("" when it
// asks for none). The token must also be named by Connection: upgrade, which is
// what the stdlib ReverseProxy requires before it bridges a 101.
//
// Connection is checked across ALL header values: Header.Get returns only the
// first one, so "Connection: keep-alive" followed by "Connection: Upgrade" used
// to read as a plain request while the stdlib's own header check
// (HeaderValuesContainsToken over every value) still bridged a 101 — the gate
// and the bridge disagreed, and the gate lost (review P2).
func requestUpgradeType(req *http.Request) string {
	token := strings.TrimSpace(req.Header.Get("Upgrade"))
	if token == "" || !headerValuesContainToken(req.Header.Values("Connection"), "upgrade") {
		return ""
	}
	return token
}

// pathRefusalMessage keeps one constant wording for "outside the declared
// surface" and "no bridge at all": a probing client must not learn whether a
// plugin exists but declared another prefix (review P2-1). The path is deliberately
// not echoed — the client already knows what it asked for.
func pathRefusalMessage() string {
	return "no plugin bridge answers this path (unknown plugin, not enabled, or outside its declared prefixes)"
}

// upgradeRefusalMessage words an upgrade refusal without echoing a token the
// platform does not accept.
func upgradeRefusalMessage(upgradeType string, declared bool) string {
	if upgradeType != "websocket" {
		return fmt.Sprintf("upgrade token %q is not a declared WebSocket upgrade", upgradeType)
	}
	if !declared {
		return "the plugin did not declare WebSocket upgrades"
	}
	return "a WebSocket upgrade must be a GET"
}

// headerContainsToken reports whether a comma-separated header contains token
// (case-insensitive).
func headerContainsToken(header, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

// headerValuesContainToken is the multi-value form: a header sent twice must be
// read as the union of its values, never as just the first (review P2).
func headerValuesContainToken(values []string, token string) bool {
	for _, value := range values {
		if headerContainsToken(value, token) {
			return true
		}
	}
	return false
}

// pathAllowed matches a sub path against the declared prefixes segment-aware:
// "/link" covers "/link" and "/link/xyz" but not "/linkx". The prefixes were
// validated at install (leading "/", no "..", no query), so this is a pure match.
func pathAllowed(prefixes []string, subPath string) bool {
	clean, err := CleanPath(subPath)
	if err != nil {
		return false
	}
	candidate := "/" + clean
	for _, prefix := range prefixes {
		if candidate == prefix || strings.HasPrefix(candidate, prefix+"/") {
			return true
		}
	}
	return false
}

// methodAllowList renders the declared methods for a 405's Allow header.
func methodAllowList(methods map[string]bool) string {
	ordered := []string{}
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		if methods[method] {
			ordered = append(ordered, method)
		}
	}
	return strings.Join(ordered, ", ")
}

// droppedHeaders are removed from the upstream request before forwarding: the
// identity headers Keel's own middleware injects (never meant for a plugin) and
// any client-supplied copy that could impersonate another tenant.
var droppedHeaders = []string{
	"Cookie",
	"X-Tenant-ID",
	"X-Bot-ID",
	"X-Account-ID",
	"X-API-Key",
	"X-Keel-CSRF",
	// The browser-subresource ticket, header and query forms (review P1-1).
	"X-Keel-Ticket",
}

// keelCredentialPrefix is the one prefix every Keel credential carries
// (keel_bot_/keel_svc_/keel_sess_/keel_wvt_/keel_setup_/...). Authorization is
// forwarded only when it is a Bearer token that does not carry it: a deny-by-
// default allowlist means a new Keel credential scheme can never leak by
// omission (review P1-1).
const keelCredentialPrefix = "keel_"

// droppedResponseHeaders are response headers a plugin may not set on the
// platform origin: they change what the browser will let that origin do, and the
// origin belongs to the platform (review P1-2).
var droppedResponseHeaders = []string{
	"Service-Worker-Allowed",
	"Clear-Site-Data",
	"Content-Security-Policy",
	"Content-Security-Policy-Report-Only",
	"Strict-Transport-Security",
}

// droppedQueryParams are query parameters removed before forwarding: the
// browser-subresource ticket is a Keel credential shape and must not reach a
// plugin process (review P1-1).
var droppedQueryParams = []string{"ticket"}

// deploymentCredentialValues are the deployment's own secrets that carry no
// recognisable prefix: the operator key (KEEL_ADMIN_KEY) and the one-time
// bootstrap token (KEEL_BOOTSTRAP_TOKEN). An Authorization header equal to one
// of them is the platform's credential, not a plugin capability token, so it is
// never forwarded. Read once at registry construction (a plugin must not be
// handed a credential that could reach the operator surface).
func deploymentCredentialValues() []string {
	values := make([]string, 0, 2)
	for _, name := range []string{"KEEL_ADMIN_KEY", "KEEL_BOOTSTRAP_TOKEN"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// forwardableAuthorization returns the Authorization value to forward ("" means
// drop it). Only "Bearer <token>" where the token is not a Keel credential and
// not a deployment secret travels; anything else (Basic, a bare keel_ token, a
// session/ticket bearer, the operator key) is platform material the plugin has
// no business holding.
func forwardableAuthorization(value string, deploymentSecrets []string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	scheme, token, ok := strings.Cut(trimmed, " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.HasPrefix(token, keelCredentialPrefix) {
		return ""
	}
	for _, secret := range deploymentSecrets {
		if token == secret {
			return ""
		}
	}
	return "Bearer " + token
}

// stripQueryParams removes the platform's own query parameters from a raw query
// (review P1-1). Everything else, including its encoding, is preserved verbatim.
func stripQueryParams(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	parts := strings.Split(rawQuery, "&")
	kept := parts[:0]
	for _, part := range parts {
		name, _, _ := strings.Cut(part, "=")
		// Compare the decoded name but keep the original segment text: a client
		// could percent-encode the parameter name, and the plugin would decode it
		// on arrival (review P1-1).
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}
		drop := false
		for _, dropped := range droppedQueryParams {
			if name == dropped {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "&")
}

// upstreamTransport is the bridge's own transport: no environment proxy can
// re-route a loopback target (the target is a literal 127.0.0.1), and a slow
// plugin cannot hold a forwarded request forever before it answers (review P2-5).
// A WebSocket upgrade is exempt after the 101: the streaming phase is unbounded
// by design.
var upstreamTransport = http.RoundTripper(interimSanitizingTransport{
	inner: func() *http.Transport {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		transport.ResponseHeaderTimeout = 30 * time.Second
		return transport
	}(),
})

// interimSanitizingTransport strips the platform's forbidden response headers
// from every non-terminal 1xx block before it leaves the bridge.
//
// httputil.ReverseProxy forwards 1xx itself: it installs a Got1xxResponse trace
// that copies the interim header block into the client's ResponseWriter and
// writes the status, and it does so BEFORE ModifyResponse (which only ever sees
// the final response). A plugin could therefore put Set-Cookie / Clear-Site-Data
// / Service-Worker-Allowed / CSP into a 103 and have the browser apply them on
// the platform origin (review P1).
//
// The seam is RoundTrip: tracing composes new handlers in front of existing ones
// (httptrace.ClientTrace.compose runs the newly added callback first), so the
// sanitizer mutates the interim header map in place before the proxy's own
// handler copies it. 101 is skipped here — it goes through ModifyResponse.
type interimSanitizingTransport struct {
	inner http.RoundTripper
}

func (t interimSanitizingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	trace := &httptrace.ClientTrace{
		Got1xxResponse: func(code int, header textproto.MIMEHeader) error {
			if code != http.StatusSwitchingProtocols {
				sanitizeInterimHeader(http.Header(header))
			}
			// Never fail the round trip: a refused hint would turn a plugin's
			// cosmetic 103 into a 502 for the client.
			return nil
		},
	}
	return t.inner.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
}

// CloseIdleConnections keeps the wrapped transport's capability visible: a
// wrapper that hides it would silently turn an explicit shutdown into a no-op
// (http.Client.CloseIdleConnections probes for this method).
func (t interimSanitizingTransport) CloseIdleConnections() {
	if closer, ok := t.inner.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// sanitizeInterimHeader applies the same response policy as ModifyResponse.
// Only the platform-owned headers are removed; a 103's Link preload hints stay,
// because forwarding early hints is the feature, not the risk.
func sanitizeInterimHeader(header http.Header) {
	header.Del("Set-Cookie")
	for _, name := range droppedResponseHeaders {
		header.Del(name)
	}
}

// sanitizeTrailers applies the same delete set to a response's trailer names and,
// when called after a body is drained, its trailer values.
//
// Two call sites, because the map fills in two stages: the NAMES are known as
// soon as the headers arrive (ModifyResponse can prune the announcement), but the
// VALUES only appear when the body reaches EOF — which happens inside the
// stdlib's body copy, after ModifyResponse returned. Dropping values through a
// body wrapper is what actually stops a trailer-borne Set-Cookie (self-review,
// same class as the 1xx finding: the stdlib copies trailers outside
// ModifyResponse).
func sanitizeTrailers(response *http.Response) {
	dropped := droppedResponseName
	// Trailer values (populated once the body is drained).
	for name := range response.Trailer {
		if dropped(name) {
			delete(response.Trailer, name)
		}
	}
	// The announcement (known up front). Naming a refused trailer would still tell
	// the browser to expect it, and the value would then simply vanish — a broken
	// plugin rather than a refusal, and some proxies act on the name alone.
	//
	// The header is dropped rather than rewritten: once the values are swept, the
	// stdlib rebuilds the announcement from the surviving keys (it only emits
	// "Trailer" when res.Trailer is non-empty), so rewriting here would emit the
	// same header twice.
	if announced := response.Header.Get("Trailer"); announced != "" {
		for _, name := range strings.Split(announced, ",") {
			if dropped(strings.TrimSpace(name)) {
				response.Header.Del("Trailer")
				break
			}
		}
	}
}

// droppedResponseName reports whether a response header/trailer name is one the
// platform refuses to let a plugin set on its origin.
func droppedResponseName(name string) bool {
	if strings.EqualFold(name, "Set-Cookie") {
		return true
	}
	for _, header := range droppedResponseHeaders {
		if strings.EqualFold(name, header) {
			return true
		}
	}
	return false
}

// trailerSanitizingBody wraps a response body so the trailer map is swept once
// the body hits EOF, immediately before the stdlib proxy copies it to the client.
type trailerSanitizingBody struct {
	io.ReadCloser
	response *http.Response
}

func (b trailerSanitizingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		// EOF is the moment the transport fills Trailer with values: sanitize
		// before the proxy copies them into the client's header/trailer map.
		sanitizeTrailers(b.response)
	}
	return n, err
}

// newProxy builds the reverse proxy for one surface and one cleaned sub path.
func newProxy(surface Surface, cleanSub string, maxBody int64, deploymentSecrets []string) *httputil.ReverseProxy {
	target := &url.URL{Scheme: "http", Host: loopbackHostPort(surface.Port)}
	proxy := &httputil.ReverseProxy{
		Transport: upstreamTransport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			// The upstream target is always loopback and the Host header names it:
			// a plugin's own DNS-rebinding guard (the BU bridge's 421 path) accepts
			// only a loopback Host, and the deployment vhost used to rewrite this
			// by hand — the platform now owns that.
			pr.Out.URL.Scheme = target.Scheme
			pr.Out.URL.Host = target.Host
			pr.Out.Host = target.Host
			pr.Out.URL.Path = "/" + cleanSub
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = stripQueryParams(pr.In.URL.RawQuery)
			originalHost := pr.In.Host
			for _, name := range droppedHeaders {
				pr.Out.Header.Del(name)
			}
			// Deny-by-default: only a plugin's own Bearer token travels (review P1-1).
			// Header values are handled one by one: joining them would let a second
			// header smuggle a Keel credential inside the forwarded value.
			if values := pr.Out.Header.Values("Authorization"); len(values) > 0 {
				pr.Out.Header.Del("Authorization")
				if len(values) == 1 {
					if forwarded := forwardableAuthorization(values[0], deploymentSecrets); forwarded != "" {
						pr.Out.Header.Set("Authorization", forwarded)
					}
				}
			}
			// X-Forwarded-* are set from facts, never copied from the client.
			pr.Out.Header.Set("X-Forwarded-Host", originalHost)
			pr.Out.Header.Set("X-Forwarded-Proto", forwardedProto(pr.In))
			if remoteIP := remoteHost(pr.In.RemoteAddr); remoteIP != "" {
				pr.Out.Header.Set("X-Forwarded-For", remoteIP)
			}
			// The plugin bridge is not a general proxy: it must not follow the
			// client's Accept-Encoding into a compressed body the platform would
			// have to decode, and it must not inherit cache directives.
			pr.Out.Header.Del("Accept-Encoding")
			pr.Out.Header.Del("If-None-Match")
		},
		ModifyResponse: func(response *http.Response) error {
			// A plugin must never write a cookie on the platform's origin (it
			// could shadow the session cookie), and every forwarded body is
			// opaque to the browser's sniffing heuristics.
			response.Header.Del("Set-Cookie")
			// A plugin must not be able to widen its own browser privileges on the
			// platform origin: Service-Worker-Allowed would let a /plugin/ script
			// register a whole-origin service worker (which could then see /v1
			// traffic), and the state/CSP headers are the platform's to set on this
			// origin, not the plugin's (review P1-2).
			for _, name := range droppedResponseHeaders {
				response.Header.Del(name)
			}
			// Trailers are copied to the client AFTER ModifyResponse (and after the
			// body), so their names are pruned here and their values are swept by
			// the body wrapper below once the body reaches EOF — otherwise a plugin
			// smuggles Set-Cookie/Clear-Site-Data as a trailer (self-review, same
			// class as the 1xx finding).
			sanitizeTrailers(response)
			// A 101's body IS the upgraded connection: the stdlib hijacks it and
			// asserts io.ReadWriteCloser, so it must not be wrapped (an upgraded
			// stream carries no trailers anyway).
			if response.Body != nil && response.StatusCode != http.StatusSwitchingProtocols {
				response.Body = trailerSanitizingBody{ReadCloser: response.Body, response: response}
			}
			if response.Header.Get("X-Content-Type-Options") == "" {
				response.Header.Set("X-Content-Type-Options", "nosniff")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			// An oversized body is the client's mistake, not an unreachable plugin:
			// MaxBytesReader surfaces as *http.MaxBytesError through the transport's
			// url.Error wrapper, so answer the documented 413 instead of a 502.
			var maxBytes *http.MaxBytesError
			if errors.As(err, &maxBytes) {
				writeGatewayError(w, http.StatusRequestEntityTooLarge, "E_BODY_TOO_LARGE",
					fmt.Sprintf("the request body exceeds the plugin's %d byte bridge ceiling", maxBody), nil)
				return
			}
			// Never leak the upstream address or the plugin's stack: the client
			// learns that the bridge is down, nothing else.
			writeGatewayError(w, http.StatusBadGateway, "E_BRIDGE_UPSTREAM",
				"the plugin's bridge listener is not reachable", nil)
		},
		BufferPool:    nil,
		FlushInterval: -1, // stream every write immediately (SSE/长轮询)
	}
	return proxy
}

// forwardedProto reports the scheme the client used (the platform terminates
// TLS in front of Keel).
func forwardedProto(req *http.Request) string {
	if req.TLS != nil {
		return "https"
	}
	if proto := req.Header.Get("X-Forwarded-Proto"); proto == "https" || proto == "http" {
		return proto
	}
	return "http"
}

// remoteHost strips the port from RemoteAddr.
func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

// writeGatewayError writes the platform's own refusal shape. The `gateway` field
// is how a client tells a platform 404 from the plugin's own 404 (the BU
// extension treats an unknown link as a plain 404 JSON).
func writeGatewayError(w http.ResponseWriter, status int, code, message string, extra map[string]any) {
	body := map[string]any{
		"code":    code,
		"error":   message,
		"gateway": KeyPrefix,
	}
	for key, value := range extra {
		body[key] = value
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ProxyFor builds a standalone forwarding handler for one surface (tests and
// embedders that already resolved the plugin id). It applies the same boundary
// as RegistryHandler.
func ProxyFor(surface Surface) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		limiter := newLimiter(deploymentCredentialValues())
		limiter.serve(w, req, surface, req.URL.Path)
	})
}
