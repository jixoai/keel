package harnessapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// openGuardTestStore gives write-route tests the real store the production
// guard requires. Tests must provision the sessions they write to; a missing
// SessionStore now fails closed instead of bypassing the freeze check.
func openGuardTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "write-guard.db"),
	})
	if err != nil {
		t.Fatalf("open guard store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func ensureGuardSession(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateTenant(ctx, tenant, "guard-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
}

// newGuardAutoServer is for suites whose subject is not session existence
// (MCP bridge, approvals). It runs the real guard over a real store and
// provisions the session named by the path/body, so those tests do not each
// repeat fixture plumbing. Dedicated guard tests still assert missing=404.
func newGuardAutoServer(t *testing.T, cfg Config) (*httptest.Server, *Server) {
	t.Helper()
	st := openGuardTestStore(t)
	cfg.SessionStore = st
	api := New(cfg)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenantID, _ := uuid.Parse(strings.TrimSpace(r.Header.Get("X-Tenant-ID")))
		sessionID := sessionIDFromPath(r.URL.Path)
		if sessionID == uuid.Nil {
			sessionID, _ = uuid.Parse(strings.TrimSpace(r.URL.Query().Get("parentSessionId")))
		}
		if sessionID == uuid.Nil && r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
			var body struct {
				SessionID string `json:"sessionId"`
			}
			if json.Unmarshal(raw, &body) == nil {
				sessionID, _ = uuid.Parse(strings.TrimSpace(body.SessionID))
			}
		}
		if tenantID != uuid.Nil && sessionID != uuid.Nil {
			ensureGuardSession(t, st, tenantID, sessionID)
		}
		api.ServeHTTP(w, r)
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, api
}

func sessionIDFromPath(path string) uuid.UUID {
	parts := strings.Split(path, "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] != "sessions" {
			continue
		}
		if id, err := uuid.Parse(parts[i+1]); err == nil {
			return id
		}
	}
	return uuid.Nil
}
