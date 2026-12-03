package main

// Service-key behaviour at the serving edge (change keel-account-api-keys).
// These are real HTTP requests through the auth middleware, not handlers with
// an injected principal.

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

func TestServiceKeyEdgeBehaviour(t *testing.T) {
	env := newAuthTestEnvWithMux(t, authModeRequired, uuid.Nil, func(mux *http.ServeMux, _ *store.Store) {
		mux.HandleFunc("GET /v1/edge-meta", func(w http.ResponseWriter, r *http.Request) {
			principal, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				writeAuthError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
				return
			}
			writeAuthJSON(w, http.StatusOK, map[string]any{
				"kind":      principal.Kind,
				"accountId": principal.AccountID.String(),
				"botId":     principal.BotID,
				"keyId":     principal.KeyID.String(),
				"keyPrefix": principal.KeyPrefix,
			})
		})
	})
	ctx := context.Background()
	account, err := env.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: env.tenantID, ID: uuid.New(), Username: "svc-edge-" + env.tenantID.String()[:8],
		DisplayName: "Service Edge", Kind: "service",
	})
	if err != nil {
		t.Fatal(err)
	}
	minted, err := auth.MintServiceKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.CreateAccountAPIKey(ctx, env.tenantID, uuid.New(), minted.Hash,
		minted.Prefix, account.ID, "edge"); err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Authorization": "Bearer " + minted.Plaintext}

	status, body, _ := env.do(env.client, http.MethodGet, "/v1/edge-meta", nil, headers)
	if status != http.StatusOK {
		t.Fatalf("edge meta = %d %v", status, body)
	}
	if body["kind"] != auth.PrincipalService || body["accountId"] != account.ID.String() {
		t.Fatalf("edge principal = %v", body)
	}
	if body["botId"] != "" || body["keyId"] == "" || body["keyPrefix"] != minted.Prefix {
		t.Fatalf("service key metadata = %v, want no bot and its own key id/prefix", body)
	}

	// whoami is the one browser-auth route a machine credential may read.
	status, body, _ = env.do(env.client, http.MethodGet, "/v1/auth/whoami", nil, headers)
	if status != http.StatusOK || body["botId"] != "" {
		t.Fatalf("service whoami = %d %v", status, body)
	}

	// The login/session/password/bootstrap surface is browser-only.
	status, body, _ = env.do(env.client, http.MethodPost, "/v1/auth/login",
		map[string]any{"username": "x", "password": "y"}, headers)
	if status != http.StatusForbidden || body["code"] != "machine_browser_forbidden" {
		t.Fatalf("service login = %d %v", status, body)
	}

	// A service key has no Bot identity; claiming one is refused, not ignored.
	claimed := map[string]string{
		"Authorization": "Bearer " + minted.Plaintext,
		"X-Bot-ID":      "bot-other",
	}
	status, body, _ = env.do(env.client, http.MethodGet, "/v1/edge-meta", nil, claimed)
	if status != http.StatusForbidden || body["code"] != "bot_mismatch" {
		t.Fatalf("service X-Bot-ID = %d %v", status, body)
	}
}
