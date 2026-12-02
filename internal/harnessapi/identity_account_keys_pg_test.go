package harnessapi

// Account-level service key HTTP surface (change keel-account-api-keys):
// create-with-key, issue/list/revoke, permission and kind boundaries, audit and
// one-time plaintext. Uses the real PostgreSQL identity fixture.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func TestAccountKeysHTTPSurface(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	// Create a service account and its first key in one request.
	status, body := env.asAlice(http.MethodPost, "/v1/accounts", map[string]any{
		"username": "svc-one", "displayName": "Service One", "kind": "service", "issueKey": true,
	})
	wantStatus(t, status, body, http.StatusCreated, "create service account with key")
	account, _ := body["account"].(map[string]any)
	accountID, _ := uuid.Parse(stringOf(account["accountId"]))
	if accountID == uuid.Nil {
		t.Fatalf("created account = %v", body)
	}
	plaintext, _ := body["plaintext"].(string)
	if !strings.HasPrefix(plaintext, "keel_svc_") {
		t.Fatalf("plaintext = %q, want a keel_svc_ key", plaintext)
	}
	key, _ := body["key"].(map[string]any)
	if key["accountId"] != accountID.String() || strings.HasPrefix(stringOf(key["prefix"]), "keel_bot_") {
		t.Fatalf("key view = %v", key)
	}
	if _, leaked := key["keyHash"]; leaked {
		t.Fatal("key view carried a hash")
	}
	if body["notice"] == "" {
		t.Fatal("create-with-key response has no once-only notice")
	}

	// The issue is audited with the actor and prefix, never the plaintext/hash.
	issued, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: store.AuthEventAccountKeyIssued}, 0)
	if err != nil || len(issued) != 1 {
		t.Fatalf("account_key.issued events = %+v err=%v", issued, err)
	}
	detail := issued[0].Detail
	if detail["key_prefix"] != stringOf(key["prefix"]) || detail["key_id"] != stringOf(key["keyId"]) {
		t.Fatalf("audit detail = %+v", detail)
	}
	if rendered := fmt.Sprintf("%v", detail); strings.Contains(rendered, plaintext) ||
		strings.Contains(rendered, fmt.Sprintf("%x", store.AccountAPIKeyHash(plaintext))) {
		t.Fatalf("audit detail leaked the credential: %v", detail)
	}

	// List is metadata only.
	status, body = env.asAlice(http.MethodGet, "/v1/accounts/"+accountID.String()+"/keys", nil)
	wantStatus(t, status, body, http.StatusOK, "list account keys")
	keys := listField(body, "keys")
	if len(keys) != 1 {
		t.Fatalf("keys = %v", body)
	}
	listed, _ := keys[0].(map[string]any)
	if _, leaked := listed["plaintext"]; leaked {
		t.Fatal("list returned the plaintext")
	}
	if listed["prefix"] != key["prefix"] || listed["label"] != "initial" {
		t.Fatalf("listed key = %v", listed)
	}

	// A second issue is allowed and returns a fresh plaintext.
	status, body = env.asAlice(http.MethodPost, "/v1/accounts/"+accountID.String()+"/keys", map[string]any{
		"label": "rotation",
	})
	wantStatus(t, status, body, http.StatusCreated, "issue account key")
	second, _ := body["key"].(map[string]any)
	secondPlaintext := stringOf(body["plaintext"])
	if secondPlaintext == plaintext || second["label"] != "rotation" {
		t.Fatalf("second key = %v plaintext=%q", second, secondPlaintext)
	}

	// Revoke is immediate and idempotent.
	status, body = env.asAlice(http.MethodDelete,
		"/v1/accounts/"+accountID.String()+"/keys/"+stringOf(second["keyId"]), nil)
	wantStatus(t, status, body, http.StatusOK, "revoke account key")
	status, body = env.asAlice(http.MethodDelete,
		"/v1/accounts/"+accountID.String()+"/keys/"+stringOf(second["keyId"]), nil)
	wantStatus(t, status, body, http.StatusOK, "revoke account key twice")
	if _, err := env.st.LookupAccountAPIKey(ctx, store.AccountAPIKeyHash(secondPlaintext)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked key lookup = %v, want ErrNotFound", err)
	}
	revoked, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: store.AuthEventAccountKeyRevoked}, 0)
	if err != nil || len(revoked) != 1 {
		t.Fatalf("account_key.revoked events = %+v err=%v", revoked, err)
	}

	// A bot-kind or human account cannot use the account-key surface.
	for _, target := range []struct {
		name string
		id   uuid.UUID
	}{
		{"bot-kind", env.botAccount.ID},
		{"human", env.bob.ID},
	} {
		status, body = env.asAlice(http.MethodPost, "/v1/accounts/"+target.id.String()+"/keys", map[string]any{})
		wantStatus(t, status, body, http.StatusBadRequest, target.name+" account key issue")
		if body["code"] != "account_kind_not_service" {
			t.Fatalf("%s code = %v", target.name, body)
		}
		status, body = env.asAlice(http.MethodGet, "/v1/accounts/"+target.id.String()+"/keys", nil)
		wantStatus(t, status, body, http.StatusBadRequest, target.name+" account key list")
	}

	// Bob lacks account.manage; the same route answers the structured 403.
	status, body = env.do(http.MethodPost, "/v1/accounts/"+accountID.String()+"/keys", env.bob, false, map[string]any{})
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingGrant, "bob issues an account key")

	// issueKey is refused for human and bot kinds before any account is written.
	for _, kind := range []string{"human", "bot"} {
		status, body = env.asAlice(http.MethodPost, "/v1/accounts", map[string]any{
			"username": "issue-key-" + kind, "kind": kind,
			"password": func() string {
				if kind == "human" {
					return "initial-password-123"
				}
				return ""
			}(), "issueKey": true,
		})
		wantStatus(t, status, body, http.StatusBadRequest, kind+" issueKey")
		if body["code"] != "issue_key_kind_mismatch" {
			t.Fatalf("%s issueKey code = %v", kind, body)
		}
	}
}

func stringOf(value any) string {
	text, _ := value.(string)
	return text
}
