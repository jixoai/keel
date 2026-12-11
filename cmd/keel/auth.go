// Account authentication at the serving edge.
//
// The edge is header-authenticated, with no ambient API cookie:
//
//   - humans log in with username+password and receive a `keel_sess_` bearer;
//     the token names a row in auth_sessions and every request re-checks it;
//   - bots present a key bound to (account, bot); they never get a session;
//   - API writes need no CSRF token: a cross-site page cannot set the
//     Authorization header;
//   - `/plugins/<id>/` static assets keep the signed `keel_plugin_session` cookie
//     because a WebView module graph cannot attach a header; that cookie is not
//     accepted on `/v1`;
//   - auth=required|local-only|off. local-only and off answer loopback only and
//     map anonymous requests to the built-in local-admin super admin; off
//     additionally needs an explicit --insecure at boot.
//
// Old cookies fail the "v1." signature format; old passphrase bearers and old
// keel_tenant_/keel_admin_ API keys are rejected before any store lookup.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

// authMode is the deployment authentication policy.
type authMode string

const (
	authModeRequired  authMode = "required"
	authModeLocalOnly authMode = "local-only"
	authModeOff       authMode = "off"

	// Local-only and off map anonymous requests to this built-in super admin.
	// The ids are fixed so several replicas converge on one row.
	localTenantIDString = "00000000-0000-0000-0000-00000000a001"
	localAdminIDString  = "00000000-0000-0000-0000-00000000a002"
	localAdminUsername  = "local-admin"
)

var (
	localTenantID = uuid.MustParse(localTenantIDString)
	localAdminID  = uuid.MustParse(localAdminIDString)
)

func parseAuthMode(raw string) (authMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(authModeRequired):
		return authModeRequired, nil
	case string(authModeLocalOnly):
		return authModeLocalOnly, nil
	case string(authModeOff):
		return authModeOff, nil
	default:
		return "", fmt.Errorf("auth mode %q (want required, local-only or off)", raw)
	}
}

func (m authMode) usesLocalAdmin() bool { return m == authModeLocalOnly || m == authModeOff }

// validateAuthBinding refuses a configuration that would expose a no-password
// mode beyond loopback. It checks the planned address before net.Listen and the
// actual listener afterwards (validateListener).
func validateAuthBinding(mode authMode, insecure bool, addr string) error {
	if mode == authModeOff && !insecure {
		return errors.New("auth=off requires server.insecure = true (loopback only, never expose it)")
	}
	if !mode.usesLocalAdmin() {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("auth=%s requires a host:port loopback address: %w", mode, err)
	}
	if !loopbackHost(host) {
		return fmt.Errorf("auth=%s refuses to bind %q: only loopback addresses are allowed", mode, addr)
	}
	return nil
}

// validateListener re-checks the resolved listener: a hostname that passed the
// textual check must not resolve to a wildcard interface.
func validateListener(mode authMode, ln net.Listener) error {
	if !mode.usesLocalAdmin() {
		return nil
	}
	tcp, ok := ln.Addr().(*net.TCPAddr)
	if !ok || tcp.IP == nil || !tcp.IP.IsLoopback() {
		return fmt.Errorf("auth=%s listener %s is not loopback", mode, ln.Addr())
	}
	return nil
}

// authConfig is the resolved edge policy. SecretKey is the 32-byte
// KEEL_SECRET_KEY (or an ephemeral key in local-only/off when it is unset).
type authConfig struct {
	Mode       authMode
	Store      *store.Store
	TenantID   uuid.UUID
	SecretKey  []byte
	SessionTTL time.Duration
	Now        func() time.Time
	// LocalAdmin is the principal a local-only/off request receives when it has
	// no session. ensureLocalIdentity builds it at boot.
	LocalAdmin auth.Principal
	// BrowserPortEnabled mounts the BrowserPort edge-bypass route. It is true
	// only when the wire handler was built with a verifier; an unarmed host
	// leaves the path on the normal machinePrincipal/session path.
	BrowserPortEnabled bool
	// OnBootstrap runs after the first super admin is committed. It is the
	// host's chance to seed the owner identity; it must not change the bootstrap
	// result.
	OnBootstrap func(context.Context, store.AccountRecord)
}

// localSessionTTL is the built-in local administrator's session lifetime. The
// desktop entry has no credential to re-enter, so it outlives a human password
// session; the controller configures the service with this value so the
// expiresAt it reports and the auth_sessions row agree.
const localSessionTTL = 30 * 24 * time.Hour

// authController is the serving middleware plus the /v1/auth route set. The
// routes share one policy object, so a handler can never be mounted behind a
// different authentication mode than the middleware.
type authController struct {
	cfg     authConfig
	logger  *slog.Logger
	service *auth.Service
	cookie  *auth.SessionCookie
	token   *auth.SessionToken
	tickets *auth.WebTicket
	// localEntry is the local desktop's auto-entry switch (change
	// keel-local-admin). It is true while an anonymous loopback request may
	// still be served as the built-in local admin. The durable fact is the
	// newest local.session.* row in auth_events; this copy is the hot-path
	// read and is updated by claim/logout/password-login under localEntryMu.
	localEntry atomic.Bool
	// localEntryGen advances on every opt-out. A local-session request reads
	// it before minting and claimLocalEntry refuses the claim if it moved, so
	// a logout or password switch that lands while the request is in flight
	// always wins.
	localEntryGen atomic.Uint64
	localEntryMu  sync.Mutex
	// localSessionTestHook is a test-only rendezvous after the session row is
	// minted and before the claim; production leaves it nil.
	localSessionTestHook func(uuid.UUID)
	// localRevokeTestHook is a test-only fault seam for the opt-out's
	// account-wide revocation; production leaves it nil.
	localRevokeTestHook func(context.Context) error
}

// localEntryEnabled reports the current local-admin auto-entry state.
func (a *authController) localEntryEnabled() bool { return a.localEntry.Load() }

// loadLocalEntryState derives the switch from the append-only ledger: the
// newest local.session.claimed / local.session.opted_out row wins, and a
// deployment with neither is a fresh install (enabled). This is the same
// pattern the bootstrap token and must-change facts use.
func loadLocalEntryState(ctx context.Context, st *store.Store, tenantID uuid.UUID) (bool, error) {
	if st == nil || tenantID == uuid.Nil {
		return true, nil
	}
	claimed, err := st.ListAuthEvents(ctx, tenantID,
		store.AuthEventFilter{Kind: store.AuthEventLocalSessionClaimed}, 1)
	if err != nil {
		return false, fmt.Errorf("read local session claimed state: %w", err)
	}
	optedOut, err := st.ListAuthEvents(ctx, tenantID,
		store.AuthEventFilter{Kind: store.AuthEventLocalSessionOptOut}, 1)
	if err != nil {
		return false, fmt.Errorf("read local session opted-out state: %w", err)
	}
	switch {
	case len(optedOut) == 0:
		return true, nil
	case len(claimed) == 0:
		return false, nil
	default:
		// Event ids are monotonic (both dialects order by event_id DESC).
		return claimed[0].EventID > optedOut[0].EventID, nil
	}
}

func newAuthController(cfg authConfig, log *slog.Logger) (*authController, error) {
	if cfg.Store == nil {
		return nil, errors.New("auth controller requires a store")
	}
	if cfg.TenantID == uuid.Nil {
		return nil, errors.New("auth controller requires a tenant id")
	}
	if len(cfg.SecretKey) != 32 {
		return nil, errors.New("auth controller requires a 32-byte secret key")
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 12 * time.Hour
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	service := auth.NewService(cfg.Store, cfg.TenantID)
	service.SessionTTL = cfg.SessionTTL
	service.Now = cfg.Now
	if cfg.Mode.usesLocalAdmin() && cfg.LocalAdmin.AccountID == uuid.Nil {
		return nil, errors.New("auth local-only/off requires the local-admin principal")
	}
	if cfg.Mode.usesLocalAdmin() {
		// Only the local administrator may hold a session while its account
		// kind is service. auth=required leaves this zero.
		service.LocalAdminAccountID = cfg.LocalAdmin.AccountID
		// The reported expiry and the auth_sessions row must use the same
		// lifetime; the local session is the desktop's own credential.
		service.LocalSessionTTL = localSessionTTL
	}
	cookie, err := auth.NewSessionCookie(cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	token, err := auth.NewSessionToken(cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	tickets, err := auth.NewWebTicket(cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	control := &authController{
		cfg: cfg, logger: log, service: service, cookie: cookie, token: token, tickets: tickets,
	}
	// off is the explicitly-insecure development profile and always answers
	// loopback anonymously; local-only derives its switch from the ledger so
	// an explicit logout/switch survives a restart; required has no local
	// administrator at all.
	if cfg.Mode == authModeLocalOnly {
		enabled, err := loadLocalEntryState(context.Background(), cfg.Store, cfg.TenantID)
		if err != nil {
			return nil, err
		}
		control.localEntry.Store(enabled)
	} else if cfg.Mode == authModeOff {
		control.localEntry.Store(true)
	}
	return control, nil
}

// register mounts the auth surface on the API mux.
func (a *authController) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/auth/login", a.login)
	mux.HandleFunc("POST /v1/auth/logout", a.logout)
	mux.HandleFunc("GET /v1/auth/session", a.session)
	mux.HandleFunc("POST /v1/auth/password", a.changePassword)
	mux.HandleFunc("POST /v1/auth/bootstrap", a.bootstrap)
	mux.HandleFunc("POST /v1/auth/webticket", a.webTicket)
	mux.HandleFunc("POST /v1/auth/local-session", a.localSession)
	// Bot credentials live under /v1/bots/{id}/keys (A4.1). The A2 bridge routes
	// were removed with no alias: the old paths answer 404.
}

// wrap returns the edge middleware around next (the quota edge + dispatcher).
func (a *authController) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.serve(w, r, next)
	})
}

// boardBridgeRoute is the one /v1 route a Chat SDK sidecar calls without a keel
// session. The board's bridge handler owns HMAC, nonce and tenant-switch checks.
func boardBridgeRoute(method, path string) bool {
	return method == http.MethodPost &&
		strings.HasPrefix(path, "/v1/board/sync/bridge/") &&
		strings.HasSuffix(path, "/events")
}

// pluginBridgeRoute is the platform's plugin HTTP surface namespace
// (change keel-plugin-network-bridge). It is a capability surface, not a
// session surface: the plugin's own token authorizes the request, and Keel
// holds no copy of it. The middleware therefore forwards without a session but
// removes every identity and credential header it would otherwise have trusted,
// so a caller cannot smuggle a platform credential (or a forged tenant) into a
// plugin process.
func pluginBridgeRoute(path string) bool {
	return strings.HasPrefix(path, "/plugin/")
}

// mode is the boot log and doctor label.
func (a *authController) mode() string { return string(a.cfg.Mode) }

func (a *authController) serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	path := r.URL.Path
	if a.cfg.Mode.usesLocalAdmin() && !loopbackRequest(r) {
		writeAuthError(w, http.StatusForbidden, "loopback_only", "auth="+string(a.cfg.Mode)+" only answers loopback requests")
		return
	}
	// /plugins/<id>/... is a plugin's hosted UI, not the public static app. It
	// carries code and state, so it needs the same session as /v1 and the
	// middleware (not a client header) decides the tenant. A browser's module
	// import sends cookies automatically; it cannot send X-Tenant-ID.
	protectedPluginUI := strings.HasPrefix(path, "/plugins/")
	// The plugin network bridge (`/plugin/<id>/...`, change
	// keel-plugin-network-bridge) is not a session surface: the plugin's own
	// token authorizes the request, Keel holds no copy of it, and the netbridge
	// forwarder strips every identity header Keel would have injected. It is its
	// own branch (rather than left to the non-/v1 catch-all below) so that a
	// future narrowing of the static pass-through cannot lock the capability out.
	if pluginBridgeRoute(path) {
		next.ServeHTTP(w, r)
		return
	}
	// Probes and the public static app do not require a session: the login form
	// must be able to load, a container liveness probe has no credential, and a
	// readiness probe must be reachable exactly when the auth layer itself may
	// be unhealthy. /metrics follows the pre-existing operator contract.
	if !protectedPluginUI &&
		(path == "/v1/health" || path == "/v1/live" || path == "/v1/ready" || path == "/metrics" || !strings.HasPrefix(path, "/v1")) {
		next.ServeHTTP(w, r)
		return
	}
	// Notification capability links are token-authoritative: they bypass session,
	// CSRF and must-change handling entirely so a stale cookie cannot shadow a
	// valid link. The handler validates the token and answers 401 for a missing
	// or invalid one (never 404, which would disclose existence).
	if notificationTokenRoute(path) {
		next.ServeHTTP(w, r)
		return
	}
	// The tray client's product-exit request is token-authoritative (the
	// per-launch capability in its environment) and has no session: the native
	// client is a child process, not a signed-in account. The handler verifies
	// the token, the loopback peer and whether this launch has a desktop at
	// all; letting the session middleware answer first would turn "Quit Keel"
	// into a 401 in any deployment that is not auth=local-only.
	if desktopExitRoute(r.Method, path) {
		next.ServeHTTP(w, r)
		return
	}
	// A Chat SDK bridge sidecar is not a keel session: it authenticates with
	// HMAC v1 on the board's bridge route (design §14.4). The board handler
	// verifies the signature, replay nonce and the deployment tenant's switches;
	// letting the session middleware answer first would make the route
	// unreachable from a sidecar.
	if boardBridgeRoute(r.Method, path) {
		next.ServeHTTP(w, r)
		return
	}
	// The BrowserPort wire is another pre-session exception, in the same shape
	// as the board bridge: the handler owns the per-process secret and the
	// signed invocation envelope. The edge adds a Host+peer loopback check so a
	// DNS-rebinding or proxied request never reaches that handler; it never
	// resolves a session, bot key or CSRF token for this route.
	if a.cfg.BrowserPortEnabled && browserPortRoute(r.Method, path) {
		if !loopbackRequest(r) {
			writeAuthError(w, http.StatusForbidden, "loopback_only", "the browser port is loopback-only")
			return
		}
		next.ServeHTTP(w, r)
		return
	}

	if principal, handled := a.machinePrincipal(w, r, next); handled {
		if principal != nil {
			a.servePrincipal(w, r, *principal, next)
		}
		return
	}

	principal, ok, err := a.sessionPrincipal(r)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return
	}
	if ok {
		a.servePrincipal(w, r, principal, next)
		return
	}
	// Browser loads that cannot attach a header (an iframe document, an <Image>
	// source, a WebSocket handshake, a plugin WebView's module fetch) carry a
	// short-lived audience-bound ticket instead. It is not a general bearer:
	// only the four named subresource families accept it, and the ticket must
	// name that exact resource. The session row still decides revocation.
	if r.Header.Get("Authorization") == "" {
		if principal, handled := a.webTicketPrincipal(w, r); handled {
			if principal != nil {
				a.servePrincipal(w, r, *principal, next)
			}
			return
		}
	}

	if a.cfg.Mode == authModeRequired {
		if !anonymousAuthRoute(path) {
			// A plugin UI is an authenticated resource even when the deployment
			// still needs bootstrap: answer 401, never a bootstrap page that cannot
			// authenticate a module import.
			if protectedPluginUI {
				w.Header().Set("WWW-Authenticate", `Bearer realm="keel"`)
				writeAuthError(w, http.StatusUnauthorized, "authentication_required", "authentication required")
				return
			}
			required, err := a.service.BootstrapRequired(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "auth_unavailable", "authentication is not ready")
				return
			}
			if required {
				writeAuthError(w, http.StatusServiceUnavailable, "bootstrap_required",
					"no super admin exists: run `keel admin bootstrap` and complete setup")
				return
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="keel"`)
			writeAuthError(w, http.StatusUnauthorized, "authentication_required", "authentication required")
			return
		}
		next.ServeHTTP(w, r)
		return
	}

	// local-only / off: an unauthenticated loopback request is the local admin
	// while the local entry is enabled (change keel-local-admin). An explicit
	// logout or a password login disables it; from then on anonymous requests
	// answer exactly like auth=required and only the entry points below stay
	// reachable, so a reload cannot silently re-claim the local administrator.
	if a.cfg.Mode == authModeOff || a.localEntryEnabled() {
		a.servePrincipal(w, r, a.cfg.LocalAdmin, next)
		return
	}
	if anonymousLocalEntryRoute(path) {
		next.ServeHTTP(w, r)
		return
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="keel"`)
	writeAuthError(w, http.StatusUnauthorized, "authentication_required", "authentication required")
}

// servePrincipal applies the principal's restrictions, injects the identity
// headers and forwards. Client-supplied identity headers are always replaced.
func (a *authController) servePrincipal(w http.ResponseWriter, r *http.Request, principal auth.Principal, next http.Handler) {
	if principal.IsMachine() {
		// A machine credential never drives the browser auth surface (login/
		// session/password/bootstrap), but whoami is identity introspection and
		// must answer for a key too (A4.1).
		if strings.HasPrefix(r.URL.Path, "/v1/auth/") && r.URL.Path != "/v1/auth/whoami" {
			writeAuthError(w, http.StatusForbidden, "machine_browser_forbidden", "an API key cannot use the browser auth surface")
			return
		}
		if principal.IsBot() {
			if target := botIDFromPath(r.URL.Path); target != "" && target != principal.BotID {
				writeAuthError(w, http.StatusForbidden, "bot_mismatch", "this key is bound to another bot")
				return
			}
			if claimed := strings.TrimSpace(r.Header.Get("X-Bot-ID")); claimed != "" && claimed != principal.BotID {
				writeAuthError(w, http.StatusForbidden, "bot_mismatch", "this key is bound to another bot")
				return
			}
		} else if claimed := strings.TrimSpace(r.Header.Get("X-Bot-ID")); claimed != "" {
			// A service key has no Bot identity; refusing a claimed one keeps a
			// client from believing it can act as a Bot through this credential.
			writeAuthError(w, http.StatusForbidden, "bot_mismatch", "this key is not bound to a bot")
			return
		}
	} else {
		if principal.MustChangePassword && !passwordChangeAllowed(r) {
			writeAuthError(w, http.StatusForbidden, "password_change_required",
				"change the password before using the API")
			return
		}
	}
	setIdentityHeaders(r, principal)
	r = r.WithContext(withPrincipal(r.Context(), principal))
	next.ServeHTTP(w, r)
}

// machinePrincipal resolves X-API-Key / Bearer keel_bot_* or keel_svc_*.
// handled=false means no machine credential was present and the session path
// still owns the request. Every other Authorization value is rejected rather
// than forwarded: the old passphrase and old api_keys must not reach a
// handler.
func (a *authController) machinePrincipal(w http.ResponseWriter, r *http.Request, next http.Handler) (*auth.Principal, bool) {
	if value := strings.TrimSpace(r.Header.Get("X-API-Key")); value != "" {
		principal, ok := a.authenticateMachineKey(r, value)
		if !ok {
			writeAuthError(w, http.StatusUnauthorized, "invalid_api_key", "invalid api key")
			return nil, true
		}
		r.Header.Del("X-API-Key")
		r.Header.Del("Authorization")
		return &principal, true
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return nil, false
	}
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		writeAuthError(w, http.StatusUnauthorized, "invalid_credential", "invalid credentials")
		return nil, true
	}
	token = strings.TrimSpace(token)
	if auth.LooksLikeSessionToken(token) {
		// A human session bearer is resolved by sessionPrincipal; it is not a
		// machine key, and the machine path must not reject it as unknown.
		return nil, false
	}
	switch {
	case auth.LooksLikeBotKey(token) || strings.HasPrefix(token, auth.BotKeyScheme):
		principal, err := a.service.AuthenticateBotKey(r.Context(), token)
		if err != nil {
			writeAuthError(w, http.StatusUnauthorized, "invalid_api_key", "invalid api key")
			return nil, true
		}
		r.Header.Del("Authorization")
		return &principal, true
	case auth.LooksLikeServiceKey(token) || strings.HasPrefix(token, auth.ServiceKeyScheme):
		principal, err := a.service.AuthenticateServiceKey(r.Context(), token)
		if err != nil {
			writeAuthError(w, http.StatusUnauthorized, "invalid_api_key", "invalid api key")
			return nil, true
		}
		r.Header.Del("Authorization")
		return &principal, true
	case strings.HasPrefix(token, auth.KeyScheme):
		// keel_tenant_* / keel_admin_* are the retired api_keys shape (L19).
		writeAuthError(w, http.StatusUnauthorized, "invalid_api_key", "invalid api key")
		return nil, true
	}
	// The operator provisioning surface keeps KEEL_ADMIN_KEY as a deployment
	// credential. It is not a human or bot login: it reaches only the routes the
	// accessgate matrix declares ModeOperator (/v1/admin/*, the /v1/tenants
	// configuration API, /v1/metrics), and each handler re-checks it in constant
	// time. Binding the check to the matrix keeps this edge from drifting from
	// the route policy.
	if operatorAdminRoute(r.Method, r.URL.Path) && adminKeyMatches(token) {
		principal := auth.Principal{
			Kind: auth.PrincipalLocal, TenantID: a.cfg.TenantID, IsSuperAdmin: true,
		}
		setIdentityHeaders(r, principal)
		// Keep the Authorization header: the provisioning handler is the one
		// that re-checks the operator key. This path is a deployment credential,
		// not a human/bot login, so no CSRF is involved
		// apply.
		next.ServeHTTP(w, r)
		return nil, true
	}
	// Any other bearer is the retired passphrase or an unknown credential.
	writeAuthError(w, http.StatusUnauthorized, "invalid_credential", "invalid credentials")
	return nil, true
}

// authenticateMachineKey dispatches an X-API-Key header by credential shape.
// The prefix is the authority boundary: a bot key only reaches the bot table,
// a service key only the account table.
func (a *authController) authenticateMachineKey(r *http.Request, value string) (auth.Principal, bool) {
	switch {
	case auth.LooksLikeBotKey(value) || strings.HasPrefix(value, auth.BotKeyScheme):
		principal, err := a.service.AuthenticateBotKey(r.Context(), value)
		return principal, err == nil
	case auth.LooksLikeServiceKey(value) || strings.HasPrefix(value, auth.ServiceKeyScheme):
		principal, err := a.service.AuthenticateServiceKey(r.Context(), value)
		return principal, err == nil
	default:
		return auth.Principal{}, false
	}
}

// operatorAdminRoute reports whether (method, path) is an accessgate ModeOperator
// route. KEEL_ADMIN_KEY is accepted on exactly these routes; a bearer on any
// other route is never forwarded to a handler.
func operatorAdminRoute(method, path string) bool {
	match, ok := accessgate.Match(method, path)
	return ok && match.Rule.Mode == accessgate.ModeOperator
}

// adminKeyMatches is the constant-time KEEL_ADMIN_KEY comparison.
func adminKeyMatches(token string) bool {
	expected := strings.TrimSpace(os.Getenv("KEEL_ADMIN_KEY"))
	if expected == "" || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
}

func (a *authController) sessionPrincipal(r *http.Request) (auth.Principal, bool, error) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header != "" {
		scheme, value, ok := strings.Cut(header, " ")
		if !ok || !strings.EqualFold(scheme, "bearer") {
			return auth.Principal{}, false, nil
		}
		value = strings.TrimSpace(value)
		if !auth.LooksLikeSessionToken(value) {
			// A machine key was already resolved (or rejected) by
			// machinePrincipal; this path owns only human session bearers.
			return auth.Principal{}, false, nil
		}
		sessionID, err := a.token.Verify(value)
		if err != nil {
			return auth.Principal{}, false, err
		}
		principal, err := a.service.AuthenticateSession(r.Context(), sessionID)
		if err != nil {
			return auth.Principal{}, false, err
		}
		return principal, true, nil
	}
	// Plugin WebView assets cannot attach an Authorization header to their
	// module graph. The signed cookie is accepted only on /plugins/, never on
	// /v1; API requests must use the bearer.
	if !strings.HasPrefix(r.URL.Path, pluginUIPrefix) {
		return auth.Principal{}, false, nil
	}
	cookie, err := r.Cookie(auth.PluginSessionCookieName)
	if err != nil {
		return auth.Principal{}, false, nil
	}
	sessionID, err := a.cookie.Verify(cookie.Value)
	if err != nil {
		return auth.Principal{}, false, err
	}
	principal, err := a.service.AuthenticateSession(r.Context(), sessionID)
	if err != nil {
		return auth.Principal{}, false, err
	}
	return principal, true, nil
}

// --- browser subresource tickets -------------------------------------------

const (
	webTicketPluginPrefix   = "plugin:"
	webTicketMCPAppPrefix   = "mcpapp:"
	webTicketFilePrefix     = "file:"
	webTicketRealtimePrefix = "realtime:"
)

var (
	webTicketPluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	webTicketAppIDPattern    = regexp.MustCompile(`^mcpapp_[0-9a-f]{16}$`)
)

type webTicketRequest struct {
	Audience string `json:"audience"`
}

type webTicketResponse struct {
	Ticket    string `json:"ticket"`
	Audience  string `json:"audience"`
	ExpiresAt string `json:"expiresAt"`
}

// webTicketTTL is per audience family: a document load or WebSocket handshake
// happens immediately after minting, a file URL may sit in an attachment row
// for a while, and a plugin page's ticket stays short because it also
// authorizes bridge writes. All are far shorter than the session itself.
func webTicketTTL(audience string) time.Duration {
	switch {
	case strings.HasPrefix(audience, webTicketFilePrefix):
		return 15 * time.Minute
	case strings.HasPrefix(audience, webTicketPluginPrefix):
		return 15 * time.Minute
	default:
		return 5 * time.Minute
	}
}

// canonicalWebTicketAudience validates and normalizes the one audience shape
// the mint endpoint accepts. It never accepts a bare path or URL: the ticket
// names a resource kind and id, and the edge independently derives the same
// audience from the request it authorizes.
func canonicalWebTicketAudience(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(raw, webTicketPluginPrefix):
		id := strings.TrimPrefix(raw, webTicketPluginPrefix)
		if !webTicketPluginIDPattern.MatchString(id) {
			return "", false
		}
		return webTicketPluginPrefix + id, true
	case strings.HasPrefix(raw, webTicketMCPAppPrefix):
		id := strings.TrimPrefix(raw, webTicketMCPAppPrefix)
		if !webTicketAppIDPattern.MatchString(id) {
			return "", false
		}
		return webTicketMCPAppPrefix + id, true
	case strings.HasPrefix(raw, webTicketFilePrefix):
		id := strings.TrimPrefix(raw, webTicketFilePrefix)
		parsed, err := uuid.Parse(id)
		if err != nil || parsed.String() != id {
			return "", false
		}
		return webTicketFilePrefix + id, true
	case strings.HasPrefix(raw, webTicketRealtimePrefix):
		id := strings.TrimPrefix(raw, webTicketRealtimePrefix)
		parsed, err := uuid.Parse(id)
		if err != nil || parsed.String() != id {
			return "", false
		}
		return webTicketRealtimePrefix + id, true
	default:
		return "", false
	}
}

// webTicket mints a short-lived browser-subresource credential for the calling
// session. Minting does not authorize the resource: the handler still applies
// its own permission predicate and the session row still decides revocation.
func (a *authController) webTicket(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok || !principal.IsHuman() || principal.SessionID == uuid.Nil {
		writeAuthError(w, http.StatusUnauthorized, "session_required", "a browser session is required to mint a web ticket")
		return
	}
	var body webTicketRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	audience, ok := canonicalWebTicketAudience(body.Audience)
	if !ok {
		writeAuthError(w, http.StatusBadRequest, "invalid_audience",
			"audience must be plugin:<id>, mcpapp:<id>, file:<uuid> or realtime:<uuid>")
		return
	}
	now := a.cfg.Now()
	expires := now.Add(webTicketTTL(audience))
	writeAuthJSON(w, http.StatusOK, webTicketResponse{
		Ticket:    a.tickets.Sign(principal.SessionID, audience, expires),
		Audience:  audience,
		ExpiresAt: expires.UTC().Format(time.RFC3339),
	})
}

// webTicketPrincipal resolves a ticket presented on a browser-subresource
// route. handled=false means the request carried no ticket and the ordinary
// auth policy still owns the answer. A presented ticket that is invalid, or
// names a route family it was not minted for, is answered here.
func (a *authController) webTicketPrincipal(w http.ResponseWriter, r *http.Request) (*auth.Principal, bool) {
	value := strings.TrimSpace(r.Header.Get(auth.WebTicketHeaderName))
	if value == "" {
		value = strings.TrimSpace(r.URL.Query().Get(auth.WebTicketQueryName))
	}
	if value == "" {
		return nil, false
	}
	audience, ok := webTicketAudienceFor(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "invalid_web_ticket", "a web ticket cannot be used on this route")
		return nil, true
	}
	sessionID, err := a.tickets.Verify(value, audience, a.cfg.Now())
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "invalid_web_ticket", "authentication required")
		return nil, true
	}
	principal, err := a.service.AuthenticateSession(r.Context(), sessionID)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "invalid_web_ticket", "authentication required")
		return nil, true
	}
	return &principal, true
}

// webTicketAudienceFor derives the exact audience a ticketable request needs.
// The list is deliberately closed:
//
//	/v1/plugins/{id}/bridge/...        plugin:<id>      (state/subscribe/call/approve)
//	/v1/mcp/apps/{id}/view             mcpapp:<id>      (the iframe document)
//	/v1/files/{id}[/thumbnail|/meta]   file:<id>        (<Image> and downloads)
//	/v1/sessions/{sid}/attachments/{fileId}/part  file:<fileId>
//	/v1/realtime?session_id=<sid>      realtime:<sid>   (WebSocket upgrade)
//
// Any other path has no ticket audience, so a ticket can never authenticate a
// general API call.
func webTicketAudienceFor(r *http.Request) (string, bool) {
	path := r.URL.Path
	if rest, ok := strings.CutPrefix(path, "/v1/plugins/"); ok {
		id, tail, ok := strings.Cut(rest, "/")
		if !ok || id == "" || !strings.HasPrefix(tail, "bridge/") {
			return "", false
		}
		return webTicketPluginPrefix + id, true
	}
	if rest, ok := strings.CutPrefix(path, "/v1/mcp/apps/"); ok {
		if r.Method != http.MethodGet {
			return "", false
		}
		id, tail, ok := strings.Cut(rest, "/")
		if ok && id != "" && tail == "view" {
			return webTicketMCPAppPrefix + id, true
		}
		return "", false
	}
	if rest, ok := strings.CutPrefix(path, "/v1/files/"); ok {
		if r.Method != http.MethodGet {
			return "", false
		}
		id, tail, _ := strings.Cut(rest, "/")
		if id == "" {
			return "", false
		}
		if tail != "" && tail != "thumbnail" && tail != "meta" {
			return "", false
		}
		if _, err := uuid.Parse(id); err != nil {
			return "", false
		}
		return webTicketFilePrefix + id, true
	}
	if rest, ok := strings.CutPrefix(path, "/v1/sessions/"); ok {
		if r.Method != http.MethodGet {
			return "", false
		}
		parts := strings.Split(rest, "/")
		if len(parts) != 4 || parts[1] != "attachments" || parts[3] != "part" || parts[2] == "" {
			return "", false
		}
		if _, err := uuid.Parse(parts[2]); err != nil {
			return "", false
		}
		return webTicketFilePrefix + parts[2], true
	}
	if path == "/v1/realtime" && r.Method == http.MethodGet {
		sessionID, err := uuid.Parse(strings.TrimSpace(r.URL.Query().Get("session_id")))
		if err != nil {
			return "", false
		}
		return webTicketRealtimePrefix + sessionID.String(), true
	}
	return "", false
}

// --- handlers ---------------------------------------------------------------

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (a *authController) login(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode == authModeRequired {
		required, err := a.service.BootstrapRequired(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "auth_unavailable", "authentication is not ready")
			return
		}
		if required {
			writeAuthError(w, http.StatusUnauthorized, "bootstrap_required",
				"no super admin exists: complete `keel admin bootstrap` first")
			return
		}
	}
	var body loginRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Username) == "" || body.Password == "" {
		writeAuthError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	result, err := a.service.Login(r.Context(), auth.LoginInput{
		Username: body.Username, Password: body.Password,
		UserAgent: r.UserAgent(), IP: remoteIP(r),
	})
	if err != nil {
		a.writeLoginError(w, err)
		return
	}
	// A successful password login on a local-only deployment is an explicit
	// account switch (change keel-local-admin): end the local administrator
	// entry and its sessions so a reload or a held local token cannot silently
	// take the deployment back.
	if a.cfg.Mode == authModeLocalOnly {
		actor := result.Principal.AccountID
		if err := a.optOutLocalEntry(r.Context(), "password_login", &actor); err != nil {
			// The password session must not appear successful while the local
			// entry could not be closed: revoke the fresh session and tell the
			// caller, so a later reload cannot silently fall back to the local
			// administrator.
			_ = a.service.Logout(r.Context(), result.Principal)
			a.logger.Error("close local entry on password login", "err", err)
			writeAuthError(w, http.StatusInternalServerError, "local_opt_out_failed",
				"the local administrator entry could not be closed")
			return
		}
	}
	a.writeSessionResult(w, r, result, http.StatusOK)
}

func (a *authController) writeLoginError(w http.ResponseWriter, err error) {
	var limited *auth.RateLimitedError
	switch {
	case errors.As(err, &limited):
		seconds := int(limited.RetryAfter.Round(time.Second).Seconds())
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", fmt.Sprint(seconds))
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "too many login attempts")
	case errors.Is(err, auth.ErrTenantNotConfigured):
		writeAuthError(w, http.StatusServiceUnavailable, "tenant_not_configured", "the deployment tenant is not configured")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeAuthError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
	default:
		a.logger.Error("login", "err", err)
		writeAuthError(w, http.StatusInternalServerError, "internal_error", "login failed")
	}
}

func (a *authController) logout(w http.ResponseWriter, r *http.Request) {
	principal, hadPrincipal := principalFrom(r.Context())
	if hadPrincipal && principal.SessionID != uuid.Nil {
		if err := a.service.Logout(r.Context(), principal); err != nil {
			a.logger.Error("logout", "err", err)
			writeAuthError(w, http.StatusInternalServerError, "internal_error", "logout failed")
			return
		}
	}
	// Local mode: an explicit logout also ends the local administrator entry
	// (change keel-local-admin). The next anonymous request is 401 and a reload
	// shows the gate with the explicit "continue as local administrator"
	// action instead of silently re-entering as the super admin.
	if a.cfg.Mode == authModeLocalOnly {
		var actor *uuid.UUID
		if hadPrincipal && principal.AccountID != uuid.Nil && principal.Kind != auth.PrincipalLocal {
			accountID := principal.AccountID
			actor = &accountID
		}
		if err := a.optOutLocalEntry(r.Context(), "logout", actor); err != nil {
			// A logout that could not persist the opt-out would let the next
			// reload silently re-enter as the local administrator. Report the
			// failure instead of answering success.
			a.logger.Error("close local entry on logout", "err", err)
			writeAuthError(w, http.StatusInternalServerError, "local_opt_out_failed",
				"the local administrator entry could not be closed")
			return
		}
	}
	clearPluginSessionCookie(w, r)
	writeAuthJSON(w, http.StatusOK, map[string]any{
		"authenticated":       false,
		"mode":                string(a.cfg.Mode),
		"localEntryAvailable": a.cfg.Mode.usesLocalAdmin(),
	})
}

// localSession mints the local desktop's own administrator session (change
// keel-local-admin). It exists only in local-only/off mode and only answers a
// loopback transport: the built-in local admin is the machine's identity, not
// a credential that travels over a network. The response is the standard
// session document so the client stores the bearer exactly like a login.
func (a *authController) localSession(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.Mode.usesLocalAdmin() {
		writeAuthError(w, http.StatusConflict, "local_session_unavailable",
			"auth="+string(a.cfg.Mode)+" has no local administrator")
		return
	}
	// The middleware already refuses non-loopback requests in these modes;
	// re-checking here keeps the route safe if it is ever mounted behind a
	// different edge.
	if !loopbackRequest(r) {
		writeAuthError(w, http.StatusForbidden, "loopback_only",
			"the local administrator session is loopback only")
		return
	}
	// A custom header makes this request non-simple: a cross-site form or
	// fetch cannot set it without a CORS preflight, which this server never
	// approves. A retained Origin/Sec-Fetch-Site is checked too, so a
	// same-site page that can reach the loopback host still cannot opt the
	// desktop back in.
	if !localSessionRequest(r) {
		writeAuthError(w, http.StatusForbidden, "local_session_preflight_required",
			"the local administrator session requires X-Keel-Local-Session: 1 from a same-origin request")
		return
	}
	// The generation read happens before the session row is minted. An opt-out
	// that lands while this request is in flight advances it and makes the
	// claim below fail, so logout/password-login always wins the race.
	generation := a.localEntryGen.Load()
	result, err := a.service.IssueLocalSession(r.Context(), a.cfg.LocalAdmin, r.UserAgent(), remoteIP(r))
	if err != nil {
		a.logger.Error("local session", "err", err)
		writeAuthError(w, http.StatusInternalServerError, "internal_error", "local session failed")
		return
	}
	if hook := a.localSessionTestHook; hook != nil {
		hook(result.Session.SessionID)
	}
	if err := a.claimLocalEntry(r.Context(), result.Session.SessionID, generation); err != nil {
		// The entry was closed while this request was in flight, or the claim
		// could not be persisted. Revoke only the row this request minted: a
		// concurrent explicit re-entry may already hold a legitimate session.
		if revokeErr := a.revokeLocalSession(r.Context(), result.Session.SessionID); revokeErr != nil {
			a.logger.Error("revoke superseded local session", "err", revokeErr)
		}
		if errors.Is(err, errLocalEntrySuperseded) {
			writeAuthError(w, http.StatusConflict, "local_session_superseded",
				"a logout or account switch ended the local administrator entry")
			return
		}
		a.logger.Error("claim local session", "err", err)
		writeAuthError(w, http.StatusInternalServerError, "internal_error", "local session failed")
		return
	}
	// An explicit switch replaces a password session the caller still holds;
	// end it so the old bearer cannot outlive the switch.
	if previous, ok := principalFrom(r.Context()); ok && previous.Kind == auth.PrincipalHuman &&
		previous.SessionID != uuid.Nil && previous.SessionID != result.Session.SessionID {
		_ = a.service.Logout(r.Context(), previous)
	}
	a.writeSessionResult(w, r, result, http.StatusOK)
}

// errLocalEntrySuperseded means a logout or password switch closed the local
// entry after a local-session request started but before its claim landed.
var errLocalEntrySuperseded = errors.New("local administrator entry was closed in flight")

// claimLocalEntry records a local administrator entry: the durable
// local.session.claimed fact plus the in-process switch. The audit row names
// the session, so the ledger can tell a local bootstrap from a password login.
// generation is the value the caller observed before minting; an opt-out in
// between means the exit won and the claim must not resurrect the entry.
func (a *authController) claimLocalEntry(ctx context.Context, sessionID uuid.UUID, generation uint64) error {
	a.localEntryMu.Lock()
	defer a.localEntryMu.Unlock()
	if a.localEntryGen.Load() != generation {
		return errLocalEntrySuperseded
	}
	accountID := a.cfg.LocalAdmin.AccountID
	_, err := a.cfg.Store.RecordAuthEvent(ctx, store.AuthEvent{
		TenantID: a.cfg.TenantID, AccountID: &accountID,
		Kind: store.AuthEventLocalSessionClaimed,
		Detail: map[string]any{
			"mode": string(a.cfg.Mode), "transport": "loopback",
			"session_id": sessionID.String(),
		},
	})
	if err != nil {
		return fmt.Errorf("record local session claim: %w", err)
	}
	a.localEntry.Store(true)
	return nil
}

// optOutLocalEntry disables the local administrator entry: the durable
// local.session.opted_out row wins over an older claim, so the switch survives
// a restart, and live local sessions are revoked so a held local token cannot
// keep acting. Every successful call advances the generation, including an
// already-off entry, so an in-flight local-session claim can never land after
// an exit. The caller must not report a successful logout/switch when this
// returns an error: either the fact was not persisted, or some live local
// sessions could not be revoked.
func (a *authController) optOutLocalEntry(ctx context.Context, reason string, actor *uuid.UUID) error {
	a.localEntryMu.Lock()
	defer a.localEntryMu.Unlock()
	accountID := a.cfg.LocalAdmin.AccountID
	event := store.AuthEvent{
		TenantID: a.cfg.TenantID, AccountID: &accountID,
		Kind: store.AuthEventLocalSessionOptOut,
		Detail: map[string]any{
			"reason": reason, "mode": string(a.cfg.Mode),
		},
	}
	if actor != nil && *actor != uuid.Nil {
		event.ActorAccountID = actor
	}
	if _, err := a.cfg.Store.RecordAuthEvent(ctx, event); err != nil {
		a.logger.Error("record local session opt-out", "err", err)
		return fmt.Errorf("record local session opt-out: %w", err)
	}
	a.localEntryGen.Add(1)
	a.localEntry.Store(false)
	if err := a.revokeLocalAdminSessions(ctx); err != nil {
		// The switch is durable, but a held local token may still be live; the
		// caller must answer the failure so the client retries instead of
		// believing the logout completed.
		a.logger.Error("revoke local administrator sessions", "err", err)
		return fmt.Errorf("revoke local administrator sessions: %w", err)
	}
	return nil
}

// revokeLocalAdminSessions ends every session held by the built-in local
// administrator. It is safe to call repeatedly.
func (a *authController) revokeLocalAdminSessions(ctx context.Context) error {
	if hook := a.localRevokeTestHook; hook != nil {
		return hook(ctx)
	}
	accountID := a.cfg.LocalAdmin.AccountID
	if accountID == uuid.Nil {
		return nil
	}
	if _, err := a.cfg.Store.RevokeAuthSessionsForAccount(ctx, a.cfg.TenantID, accountID); err != nil {
		return fmt.Errorf("revoke local administrator sessions: %w", err)
	}
	return nil
}

// revokeLocalSession ends exactly one session row. The superseded-claim path
// uses it instead of the account-wide revoke so a concurrent legitimate local
// re-entry keeps its session.
func (a *authController) revokeLocalSession(ctx context.Context, sessionID uuid.UUID) error {
	if sessionID == uuid.Nil {
		return nil
	}
	if err := a.cfg.Store.RevokeAuthSession(ctx, a.cfg.TenantID, sessionID); err != nil {
		return fmt.Errorf("revoke local session: %w", err)
	}
	return nil
}

// localSessionRequest is the CSRF guard for POST /v1/auth/local-session. The
// custom header forces a CORS preflight for any cross-site caller (a simple
// form POST cannot set it), and a retained Origin must be the same origin and
// a retained Sec-Fetch-Site must not be cross-site or same-site.
func localSessionRequest(r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("X-Keel-Local-Session")) != "1" {
		return false
	}
	if site := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); site != "" &&
		site != "same-origin" && site != "none" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func (a *authController) session(w http.ResponseWriter, r *http.Request) {
	required := false
	if a.cfg.Mode == authModeRequired {
		var err error
		required, err = a.service.BootstrapRequired(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "auth_unavailable", "authentication is not ready")
			return
		}
	}
	principal, ok, err := a.sessionPrincipal(r)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return
	}
	if !ok && a.cfg.Mode.usesLocalAdmin() && (a.cfg.Mode == authModeOff || a.localEntryEnabled()) {
		principal, ok = a.cfg.LocalAdmin, true
	}
	if !ok {
		body := map[string]any{
			"authenticated": false, "mode": string(a.cfg.Mode),
			"bootstrapRequired": required,
		}
		if a.cfg.Mode.usesLocalAdmin() {
			// The gate may offer an explicit local entry; it never mints a
			// session from a read.
			body["localEntryAvailable"] = true
		}
		writeAuthJSON(w, http.StatusOK, body)
		return
	}
	writeAuthJSON(w, http.StatusOK, a.sessionBody(principal, "", principal.MustChangePassword))
}

type passwordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (a *authController) changePassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok || !principal.IsHuman() || principal.Kind == auth.PrincipalLocal {
		writeAuthError(w, http.StatusForbidden, "forbidden", "a human session is required")
		return
	}
	var body passwordRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	result, err := a.service.ChangePassword(r.Context(), principal,
		body.CurrentPassword, body.NewPassword, r.UserAgent(), remoteIP(r))
	var limited *auth.RateLimitedError
	switch {
	case err == nil:
		a.writeSessionResult(w, r, result, http.StatusOK)
	case errors.As(err, &limited):
		seconds := int(limited.RetryAfter.Round(time.Second).Seconds())
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", fmt.Sprint(seconds))
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "too many password change attempts")
	case errors.Is(err, auth.ErrPasswordPolicy):
		writeAuthError(w, http.StatusBadRequest, "weak_password",
			fmt.Sprintf("password must be at least %d characters and at most %d bytes", auth.MinPasswordChars, auth.MaxPasswordBytes))
	case errors.Is(err, auth.ErrPasswordReused):
		writeAuthError(w, http.StatusBadRequest, "password_reused", "the new password must differ from the current one")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeAuthError(w, http.StatusUnauthorized, "invalid_credentials", "the current password is not valid")
	case errors.Is(err, auth.ErrSessionInvalid):
		writeAuthError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
	default:
		a.logger.Error("change password", "err", err)
		writeAuthError(w, http.StatusInternalServerError, "internal_error", "password change failed")
	}
}

type bootstrapRequest struct {
	Token       string `json:"token"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
}

func (a *authController) bootstrap(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != authModeRequired {
		writeAuthError(w, http.StatusConflict, "bootstrap_not_needed",
			"auth="+string(a.cfg.Mode)+" maps anonymous requests to the local admin")
		return
	}
	var body bootstrapRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	account, err := a.service.Bootstrap(r.Context(), body.Token, body.Username, body.Password, body.DisplayName)
	switch {
	case err == nil:
		a.logger.Info("super admin bootstrapped", "account", account.ID.String(), "username", account.Username)
		if a.cfg.OnBootstrap != nil {
			a.cfg.OnBootstrap(r.Context(), account)
		}
		writeAuthJSON(w, http.StatusOK, map[string]any{
			// Bootstrap sets the final credential: the web store auto-logs in
			// with it and must land directly in the app, not on a second
			// password screen.
			"bootstrapped": true, "mustChangePassword": false,
			"account": map[string]any{"id": account.ID.String(), "username": account.Username},
		})
	case errors.Is(err, auth.ErrBootstrapComplete):
		writeAuthError(w, http.StatusConflict, "bootstrap_complete", "a super admin already exists")
	case errors.Is(err, auth.ErrUsernameTaken):
		writeAuthError(w, http.StatusConflict, "username_taken", "the username is already taken")
	case errors.Is(err, auth.ErrBootstrapTokenInvalid):
		writeAuthError(w, http.StatusUnauthorized, "invalid_setup_token", "the setup token is invalid, expired or already used")
	case errors.Is(err, auth.ErrPasswordPolicy):
		writeAuthError(w, http.StatusBadRequest, "weak_password",
			fmt.Sprintf("password must be at least %d characters and at most %d bytes", auth.MinPasswordChars, auth.MaxPasswordBytes))
	case errors.Is(err, auth.ErrTenantNotConfigured):
		writeAuthError(w, http.StatusServiceUnavailable, "tenant_not_configured", "the deployment tenant is not configured")
	default:
		a.logger.Error("bootstrap", "err", err)
		writeAuthError(w, http.StatusInternalServerError, "internal_error", "bootstrap failed")
	}
}

// --- response/cookie helpers ------------------------------------------------

// cookieSecure reports whether auth cookies must carry Secure. HTTPS always
// qualifies. Plain HTTP qualifies only when the request is not loopback:
// browsers special-case localhost for Secure cookies, but the packaged native
// shell fetches over http://127.0.0.1 and NSURLSession follows RFC 6265
// strictly, discarding a Secure cookie received over cleartext. Non-loopback
// HTTP keeps Secure, preserving the previous policy for every remote client.
// X-Forwarded-Proto is deliberately not consulted: this edge has never trusted
// forwarding headers (see internal/httpapi/mcp_oauth.go).
func cookieSecure(r *http.Request) bool {
	return r.TLS != nil || !loopbackRequest(r)
}

func (a *authController) writeSessionResult(w http.ResponseWriter, r *http.Request, result auth.SessionResult, status int) {
	principal := result.Principal
	token := ""
	if result.Session.SessionID != uuid.Nil {
		token = a.token.Sign(result.Session.SessionID)
	}
	a.setPluginSessionCookie(w, r, result.Session)
	body := a.sessionBody(principal, token, principal.MustChangePassword)
	body["expiresAt"] = result.Session.ExpiresAt.UTC()
	writeAuthJSON(w, status, body)
}

func (a *authController) sessionBody(principal auth.Principal, token string, mustChange bool) map[string]any {
	body := map[string]any{
		"authenticated": true,
		"mode":          string(a.cfg.Mode),
		"tenantId":      principal.TenantID.String(),
		"account": map[string]any{
			"id": principal.AccountID.String(), "username": principal.Username,
			"displayName": principal.DisplayName, "isSuperAdmin": principal.IsSuperAdmin,
		},
		"mustChangePassword": mustChange,
	}
	if token != "" {
		body["token"] = token
	}
	if principal.IsBot() {
		body["botId"] = principal.BotID
	}
	if principal.IsMachine() {
		body["keyId"] = principal.KeyID.String()
		body["keyPrefix"] = principal.KeyPrefix
	}
	if principal.SessionID != uuid.Nil {
		body["sessionId"] = principal.SessionID.String()
		ttl := a.cfg.SessionTTL
		if principal.Kind == auth.PrincipalLocal && a.service.LocalSessionTTL > 0 {
			ttl = a.service.LocalSessionTTL
		}
		body["expiresAt"] = a.cfg.Now().Add(ttl).UTC()
	}
	if principal.Kind == auth.PrincipalLocal {
		body["localAdmin"] = true
	}
	// A local-only deployment can always be re-entered explicitly, whatever
	// the current switch says; auth=required never advertises the entry.
	if a.cfg.Mode.usesLocalAdmin() {
		body["localEntryAvailable"] = true
	}
	return body
}

// setPluginSessionCookie is only for /plugins/<id>/ WebView assets. API
// authentication is the `token` in the response body; this cookie is never
// accepted on /v1.
func (a *authController) setPluginSessionCookie(w http.ResponseWriter, r *http.Request, session store.AuthSession) {
	maxAge := int(session.ExpiresAt.Sub(a.cfg.Now()).Seconds())
	if maxAge < 1 {
		maxAge = int(a.cfg.SessionTTL.Seconds())
	}
	http.SetCookie(w, &http.Cookie{
		Name: auth.PluginSessionCookieName, Value: a.cookie.Sign(session.SessionID),
		Path: "/plugins/", MaxAge: maxAge, HttpOnly: true, Secure: cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
	expireLegacyAuthCookies(w, r)
}

func clearPluginSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.PluginSessionCookieName, Value: "", Path: "/plugins/", MaxAge: -1,
		Expires: time.Unix(0, 0), HttpOnly: true,
		Secure: cookieSecure(r), SameSite: http.SameSiteLaxMode,
	})
	expireLegacyAuthCookies(w, r)
}

// expireLegacyAuthCookies removes the pre-header-auth cookie pair. The old
// keel_session was signed with a different key label, but browsers may still
// hold it at Path=/, so login and logout delete both path variants (and the
// old readable CSRF cookie) instead of leaving a stale credential behind.
func expireLegacyAuthCookies(w http.ResponseWriter, r *http.Request) {
	for _, path := range []string{"/", "/plugins/"} {
		http.SetCookie(w, &http.Cookie{
			Name: auth.LegacySessionCookieName, Value: "", Path: path, MaxAge: -1,
			Expires: time.Unix(0, 0), HttpOnly: true,
			Secure: cookieSecure(r), SameSite: http.SameSiteLaxMode,
		})
	}
	http.SetCookie(w, &http.Cookie{
		Name: "keel_csrf", Value: "", Path: "/", MaxAge: -1,
		Expires: time.Unix(0, 0), HttpOnly: false,
		Secure: cookieSecure(r), SameSite: http.SameSiteLaxMode,
	})
}

// --- request helpers ---------------------------------------------------------

// withPrincipal uses the shared auth carrier so product handlers above the edge
// read the same identity the middleware resolved.
func withPrincipal(ctx context.Context, principal auth.Principal) context.Context {
	return auth.WithPrincipal(ctx, principal)
}

func principalFrom(ctx context.Context) (auth.Principal, bool) {
	return auth.PrincipalFromContext(ctx)
}

func setIdentityHeaders(r *http.Request, principal auth.Principal) {
	r.Header.Del("X-Tenant-ID")
	r.Header.Del("X-Account-ID")
	r.Header.Del("X-Bot-ID")
	if principal.TenantID != uuid.Nil {
		r.Header.Set("X-Tenant-ID", principal.TenantID.String())
	}
	if principal.AccountID != uuid.Nil {
		r.Header.Set("X-Account-ID", principal.AccountID.String())
	}
	if principal.BotID != "" {
		r.Header.Set("X-Bot-ID", principal.BotID)
	}
}

func anonymousAuthRoute(path string) bool {
	switch path {
	case "/v1/auth/login", "/v1/auth/logout", "/v1/auth/session", "/v1/auth/bootstrap":
		return true
	}
	// In auth=required this route has no local administrator to mint; letting
	// it through answers a typed 409 instead of the generic 401, so a client
	// that probes it learns the deployment is not local.
	if path == "/v1/auth/local-session" {
		return true
	}
	// Notification capability links are addressable without a session: the
	// single-use token in the query is the authority, and the handler answers
	// 401 for a missing/invalid token (never 404, which would disclose whether
	// the notification exists). serve() has a dedicated early bypass for these
	// paths; repeating the fact here keeps a future refactor of the anonymous
	// branch from silently requiring a session.
	return notificationTokenRoute(path)
}

// anonymousLocalEntryRoute is the local-only counterpart of
// anonymousAuthRoute: when the local administrator entry is disabled, these
// are the only routes an unauthenticated client may still reach. The gate
// itself (login, logout, session read) and the explicit local-session
// bootstrap must stay reachable or the switch could never be undone.
func anonymousLocalEntryRoute(path string) bool {
	switch path {
	case "/v1/auth/login", "/v1/auth/logout", "/v1/auth/session",
		"/v1/auth/bootstrap", "/v1/auth/local-session":
		return true
	}
	return false
}

// notificationTokenRoute reports whether path is one of the two
// token-addressed notification routes: GET /v1/notifications/{uuid}/open or
// /pixel. It is deliberately exact; a broader prefix would open unrelated
// notification subroutes to anonymous callers.
func notificationTokenRoute(path string) bool {
	rest, ok := strings.CutPrefix(path, "/v1/notifications/")
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		return false
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		return false
	}
	return parts[1] == "open" || parts[1] == "pixel"
}

// desktopExitRoute reports the tray client's product-exit request. Its
// authority is the per-launch token the HTTP handler verifies, so the auth
// edge forwards it without a session (the native client is a child process, not
// a signed-in account). The token is that launch's product exit right and
// nothing else: the handler still requires loopback and a wired desktop, and a
// missing/wrong token answers 401 without starting teardown.
func desktopExitRoute(method, path string) bool {
	return method == http.MethodPost && path == "/v1/runtime/shutdown"
}

func passwordChangeAllowed(r *http.Request) bool {
	switch r.URL.Path {
	case "/v1/auth/session", "/v1/auth/password", "/v1/auth/logout":
		return true
	}
	return false
}

// botIDFromPath extracts {id} from /v1/bots/{id}[/...]. A key bound to another
// bot is a 403, never a silent substitution.
func botIDFromPath(path string) string {
	const prefix = "/v1/bots/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(path, prefix)
	if rest == "" {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

// loopbackRequest requires both the Host header and the transport peer to be
// loopback, so a DNS-rebinding page and a proxied connection are both refused.
func loopbackRequest(r *http.Request) bool {
	if !loopbackHost(r.Host) {
		return false
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func remoteIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.Trim(host, "[]")
}

// errAuthConfig marks an unusable authentication configuration at boot.
var errAuthConfig = errors.New("invalid authentication configuration")

func parseTenant(raw string) (uuid.UUID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return uuid.Nil, nil
	}
	tenantID, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: KEEL_SERVE_TENANT %q is not a UUID", errAuthConfig, raw)
	}
	return tenantID, nil
}

// envBool reads a boolean environment flag ("1"/"true" enable).
func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// loopbackHost reports whether a host (with or without port) names the local
// machine. Used by local-only/off mode admission, never as a credential.
func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, body any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(body); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeAuthError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return false
	}
	return true
}

func writeAuthJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	writeAuthJSON(w, status, map[string]any{"error": message, "code": code})
}

// --- boot helpers ------------------------------------------------------------

// ensureAuthSecret reads KEEL_SECRET_KEY. In required mode the deployment must
// configure it; in local-only/off an ephemeral key keeps zero-config
// development working but logs that sessions do not survive a restart.
func ensureAuthSecret(mode authMode, log *slog.Logger) ([]byte, error) {
	key, err := store.SecretKeyFromEnv(os.Getenv)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, store.ErrSecretKeyMissing) {
		return nil, err
	}
	if mode == authModeRequired {
		return nil, errors.New("KEEL_SECRET_KEY is required for auth=required (32 bytes, base64 or hex)")
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate ephemeral auth key: %w", err)
	}
	log.Warn("KEEL_SECRET_KEY is unset: using an ephemeral key (session tokens expire on restart)")
	return key, nil
}

// ensureLocalIdentity provisions the tenant and the built-in local-admin super
// admin for local-only/off. It never creates a super admin in required mode:
// "the first visitor becomes super admin" must not exist.
func ensureLocalIdentity(ctx context.Context, st *store.Store, tenantID uuid.UUID, log *slog.Logger) (auth.Principal, error) {
	if tenantID == uuid.Nil {
		tenantID = localTenantID
	}
	if _, err := st.CreateTenantReport(ctx, tenantID, "local"); err != nil {
		return auth.Principal{}, err
	}
	account, err := st.GetAccountByUsername(ctx, tenantID, localAdminUsername)
	if errors.Is(err, store.ErrNotFound) {
		account, err = st.CreateAccountAudited(ctx, store.AccountRecord{
			TenantID: tenantID, ID: localAdminID, Username: localAdminUsername,
			DisplayName: "Local Admin", Kind: "service", IsSuperAdmin: true,
		}, uuid.Nil)
		if errors.Is(err, store.ErrConflict) {
			account, err = st.GetAccountByUsername(ctx, tenantID, localAdminUsername)
		}
	}
	if err != nil {
		return auth.Principal{}, err
	}
	if !account.IsSuperAdmin || account.DisabledAt != nil {
		return auth.Principal{}, errors.New("the built-in local-admin account is not an enabled super admin")
	}
	log.Info("local authentication mode", "mode", "local-only/off", "account", account.ID.String(), "tenant", tenantID.String())
	return auth.Principal{
		Kind: auth.PrincipalLocal, TenantID: tenantID, AccountID: account.ID,
		Username: account.Username, DisplayName: account.DisplayName, IsSuperAdmin: true,
	}, nil
}

// ensureServeTenant materializes the tenant row for auth=required. The CLI
// (`keel admin tenant create` / `keel admin bootstrap`) used to be the only
// writer, but the container path starts from an empty database with just
// KEEL_SERVE_TENANT. Without the row, the first session placement write fails
// on `groups_tenant_fk` after bootstrap succeeded. Idempotent: an existing
// tenant keeps its provisioned name.
func ensureServeTenant(ctx context.Context, st *store.Store, tenantID uuid.UUID, log *slog.Logger) error {
	if tenantID == uuid.Nil {
		return errors.New("a tenant id is required")
	}
	created, err := st.CreateTenantReport(ctx, tenantID, "default")
	if err != nil {
		return err
	}
	if created {
		log.Info("tenant provisioned from KEEL_SERVE_TENANT", "tenant", tenantID.String())
	}
	return nil
}

// ensureBootstrapEnvToken installs KEEL_BOOTSTRAP_TOKEN as a one-time setup
// token. It is the container-friendly alternative to running the CLI inside the
// container; the plaintext still lives only in the environment and the hash in
// auth_events.
func ensureBootstrapEnvToken(ctx context.Context, st *store.Store, tenantID uuid.UUID, log *slog.Logger) error {
	token := strings.TrimSpace(os.Getenv("KEEL_BOOTSTRAP_TOKEN"))
	if token == "" || tenantID == uuid.Nil {
		return nil
	}
	has, err := st.HasSuperAdmin(ctx)
	if err != nil {
		return err
	}
	if has {
		log.Info("KEEL_BOOTSTRAP_TOKEN ignored: a super admin already exists")
		return nil
	}
	created, err := st.EnsureLiveBootstrapToken(ctx, tenantID, auth.HashToken(token),
		time.Now().UTC(), store.BootstrapEnvTokenTTL)
	if err != nil {
		return err
	}
	if created {
		log.Info("bootstrap token configured from environment", "ttl", store.BootstrapEnvTokenTTL.String())
	}
	return nil
}
