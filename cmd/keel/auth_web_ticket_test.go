package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// TestWebTicketE2E exercises the browser-subresource ticket over the real auth
// edge: the same principal a bearer resolves, but presented as the query/header
// form an iframe, <Image> or WebSocket handshake can carry.
func TestWebTicketE2E(t *testing.T) {
	env := newAuthTestEnvWithMux(t, authModeRequired, uuid.Nil, func(mux *http.ServeMux, _ *store.Store) {
		echo := func(w http.ResponseWriter, r *http.Request) {
			writeAuthJSON(w, http.StatusOK, map[string]string{
				"path":    r.URL.Path,
				"tenant":  r.Header.Get("X-Tenant-ID"),
				"account": r.Header.Get("X-Account-ID"),
			})
		}
		mux.HandleFunc("GET /v1/plugins/{id}/bridge/state", echo)
		mux.HandleFunc("POST /v1/plugins/{id}/bridge/call", echo)
		mux.HandleFunc("GET /v1/mcp/apps/{id}/view", echo)
		mux.HandleFunc("GET /v1/files/{id}", echo)
		mux.HandleFunc("GET /v1/files/{id}/thumbnail", echo)
		mux.HandleFunc("GET /v1/sessions/{id}/attachments/{fileId}/part", echo)
		mux.HandleFunc("GET /v1/realtime", echo)
	})
	accountID, _ := env.bootstrapAdmin("admin-password-123")

	mint := func(audience string) (int, map[string]any) {
		t.Helper()
		status, body, _ := env.do(env.client, http.MethodPost, "/v1/auth/webticket",
			map[string]any{"audience": audience}, nil)
		return status, body
	}

	// Anonymous mint is refused: a ticket always names a session.
	if status, _, _ := env.do(env.newClient(), http.MethodPost, "/v1/auth/webticket",
		map[string]any{"audience": "plugin:vendor.panel"}, nil); status != http.StatusUnauthorized {
		t.Fatalf("anonymous mint = %d, want 401", status)
	}

	pluginAudience := "plugin:vendor.panel"
	status, body := mint(pluginAudience)
	if status != http.StatusOK || body["ticket"] == "" {
		t.Fatalf("mint plugin ticket: %d %v", status, body)
	}
	ticket := body["ticket"].(string)
	if body["audience"] != pluginAudience {
		t.Fatalf("minted audience = %v", body["audience"])
	}

	// The header form (a WebView host can set it) authenticates the bridge and
	// the edge injects the tenant/account, never the caller's own headers.
	status, bridge, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/plugins/vendor.panel/bridge/state?tenant=evicted",
		nil, map[string]string{"X-Keel-Ticket": ticket, "X-Tenant-ID": "evicted"})
	if status != http.StatusOK {
		t.Fatalf("bridge state with ticket: %d %v", status, bridge)
	}
	if bridge["tenant"] != env.tenantID.String() || bridge["account"] != accountID.String() {
		t.Fatalf("ticket identity = %v/%v, want %s/%s", bridge["tenant"], bridge["account"], env.tenantID, accountID)
	}

	// The query form authenticates the bridge's writes too.
	status, bridge, _ = env.do(env.newClient(), http.MethodPost,
		"/v1/plugins/vendor.panel/bridge/call?ticket="+ticket, map[string]any{"tool": "x"}, nil)
	if status != http.StatusOK {
		t.Fatalf("bridge call with ticket: %d %v", status, bridge)
	}

	// The MCP App document ticket is a different audience.
	appID := "mcpapp_0123456789abcdef"
	status, body = mint("mcpapp:" + appID)
	if status != http.StatusOK {
		t.Fatalf("mint app ticket: %d %v", status, body)
	}
	appTicket := body["ticket"].(string)
	status, _, _ = env.do(env.newClient(), http.MethodGet,
		"/v1/mcp/apps/"+appID+"/view?v="+repeat64("a")+"&ticket="+appTicket, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("app view with ticket: %d", status)
	}
	// An app ticket cannot read a file or another app.
	fileID := uuid.NewString()
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/files/"+fileID+"/thumbnail?ticket="+appTicket, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("app ticket opened a file: %d", status)
	}
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/mcp/apps/mcpapp_ffffffffffffffff/view?ticket="+appTicket, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("app ticket opened another app: %d", status)
	}

	// A file ticket opens the bytes/thumbnail form and the message-scoped part
	// projection, whose audience is the file id either way.
	status, body = mint("file:" + fileID)
	if status != http.StatusOK {
		t.Fatalf("mint file ticket: %d %v", status, body)
	}
	fileTicket := body["ticket"].(string)
	for _, path := range []string{
		"/v1/files/" + fileID + "?ticket=" + fileTicket,
		"/v1/files/" + fileID + "/thumbnail?ticket=" + fileTicket,
		"/v1/sessions/" + uuid.NewString() + "/attachments/" + fileID + "/part?seq=1&ticket=" + fileTicket,
	} {
		if status, _, _ := env.do(env.newClient(), http.MethodGet, path, nil, nil); status != http.StatusOK {
			t.Fatalf("%s with file ticket: %d", path, status)
		}
	}

	// Realtime binds the ticket to the named session.
	voiceSession := uuid.NewString()
	status, body = mint("realtime:" + voiceSession)
	if status != http.StatusOK {
		t.Fatalf("mint realtime ticket: %d %v", status, body)
	}
	realtimeTicket := body["ticket"].(string)
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/realtime?session_id="+voiceSession+"&model=m&ticket="+realtimeTicket, nil, nil); status != http.StatusOK {
		t.Fatalf("realtime with ticket: %d", status)
	}
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/realtime?session_id="+uuid.NewString()+"&ticket="+realtimeTicket, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("realtime ticket opened another session: %d", status)
	}

	// A ticket never authenticates a general API route.
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/sessions?ticket="+ticket, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("ticket opened /v1/sessions: %d", status)
	}
	// A ticket bound to an unknown session is refused even with a valid HMAC.
	ghost := env.ctl.tickets.Sign(uuid.New(), pluginAudience, time.Now().Add(time.Minute))
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/plugins/vendor.panel/bridge/state?ticket="+ghost, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("ghost session ticket: %d", status)
	}
	// Expired before the audience check.
	expired := env.ctl.tickets.Sign(uuid.New(), pluginAudience, time.Now().Add(-time.Minute))
	if status, _, _ := env.do(env.newClient(), http.MethodGet,
		"/v1/plugins/vendor.panel/bridge/state?ticket="+expired, nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("expired ticket: %d", status)
	}
	// An audience the mint endpoint cannot name is a 400, never a signed path.
	if status, _ := mint("https://evil.example/v1/plugins"); status != http.StatusBadRequest {
		t.Fatalf("mint arbitrary audience = %d, want 400", status)
	}
}

func repeat64(value string) string {
	out := ""
	for len(out) < 64 {
		out += value
	}
	return out[:64]
}

// TestPluginAssetCookieEdgeScope proves the retained cookie is a hosting
// credential, not API auth: it authenticates the /plugins/ asset path through
// the real edge and is rejected on /v1 even when the browser sends it there.
func TestPluginAssetCookieEdgeScope(t *testing.T) {
	env := newAuthTestEnvWithMux(t, authModeRequired, uuid.Nil, func(mux *http.ServeMux, _ *store.Store) {
		mux.HandleFunc("GET /plugins/{id}/page.js", func(w http.ResponseWriter, r *http.Request) {
			writeAuthJSON(w, http.StatusOK, map[string]string{
				"path":    r.URL.Path,
				"tenant":  r.Header.Get("X-Tenant-ID"),
				"account": r.Header.Get("X-Account-ID"),
			})
		})
	})
	accountID, _ := env.bootstrapAdmin("admin-password-123")

	client := env.newClient()
	if status, body := env.login(client, "root", "admin-password-123"); status != http.StatusOK {
		t.Fatalf("login: %d %v", status, body)
	}
	// Keep the cookie jar, drop the bearer map entry: the asset request must
	// authenticate through the cookie alone, exactly like a WebView module
	// import. A /v1 request with the same jar must stay anonymous.
	delete(env.tokens, client)

	status, body, _ := env.do(client, http.MethodGet, "/plugins/vendor.panel/page.js", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("plugin asset with cookie: %d %v", status, body)
	}
	if body["tenant"] != env.tenantID.String() || body["account"] != accountID.String() {
		t.Fatalf("plugin asset identity = %v/%v", body["tenant"], body["account"])
	}
	if status, _, _ := env.do(client, http.MethodGet, "/v1/sessions", nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("/v1 with only the plugin cookie = %d, want 401", status)
	}

	// The retired cookie name is never accepted, even at the plugin path.
	legacy := env.newClient()
	req, err := http.NewRequest(http.MethodGet, env.server.URL+"/plugins/vendor.panel/page.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "keel_session", Value: "v1.legacy"})
	res, err := legacy.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("legacy keel_session on /plugins/ = %d, want 401", res.StatusCode)
	}
}
