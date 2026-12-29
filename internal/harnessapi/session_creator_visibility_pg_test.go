package harnessapi

// Real-PostgreSQL parity for the human-created Bot session visibility fix
// (#715): a session owned by a Bot's Account (support-1 → botAccount) but
// created by a human account (bob) must list for bob without sharedWithMe,
// stay readable/writable for bob, remain invisible/403 for an unrelated account
// (alice, even as tenant admin), and keep a true viewer share marked
// sharedWithMe. Skipped without KEEL_TEST_DSN like the rest of this suite.

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/sessionpolicy"
	"github.com/jixoai/keel/internal/store"
)

func TestHumanCreatedBotSessionCreatorVisibilityPG(t *testing.T) {
	env := newIdentityEnv(t)
	env.api.cfg.CheckpointPolicies = sessionpolicy.New(env.st, nil)
	ctx := context.Background()
	// bob is a plain human: only the session keys at own scope, no tenant-admin
	// preset. support-1 belongs to botAccount; alice is a tenant admin but holds
	// no relation to the new session.
	shareGrant(t, env, env.bob.ID, access.KeySessionRead, access.ScopeOwn)
	shareGrant(t, env, env.bob.ID, access.KeySessionWrite, access.ScopeOwn)
	shareGrant(t, env, env.alice.ID, access.KeySessionRead, access.ScopeTenant)

	sessionID := uuid.New()
	if err := env.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: env.tenant, SessionID: sessionID, BotID: env.supportBot.ID,
		AccountID: env.botAccount.ID, CreatedByAccountID: env.bob.ID,
	}); err != nil {
		t.Fatalf("CreateOwnedSession: %v", err)
	}

	// Ownership stays with the Bot's Account; the human creator gets a direct
	// editor relation (never owner).
	ownership, err := env.st.GetSessionOwnership(ctx, env.tenant, sessionID)
	if err != nil || ownership.BotID != env.supportBot.ID ||
		ownership.AccountID != env.botAccount.ID || ownership.CreatedByAccountID != env.bob.ID {
		t.Fatalf("ownership = %+v err=%v", ownership, err)
	}
	if owner, found, err := env.st.SessionOwnerAccount(ctx, env.tenant, sessionID); err != nil || !found || owner != env.botAccount.ID {
		t.Fatalf("owner relation = %s/%v err=%v", owner, found, err)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", sessionID.String(),
		store.RelationEditor, store.RelationSubjectAccount, env.bob.ID.String()); err != nil || !held {
		t.Fatalf("creator editor relation = %v err=%v", held, err)
	}
	if held, err := env.st.HasResourceRelation(ctx, env.tenant, "session", sessionID.String(),
		store.RelationOwner, store.RelationSubjectAccount, env.bob.ID.String()); err != nil || held {
		t.Fatalf("creator owner relation = %v err=%v, want false", held, err)
	}

	// The creator lists the row as their own work (not sharedWithMe) and the
	// Work bots projection includes it.
	status, body := env.do(http.MethodGet, "/v1/sessions", env.bob, false, nil)
	wantStatus(t, status, body, http.StatusOK, "creator lists sessions")
	rows := listField(body, "sessions")
	if len(rows) != 1 {
		t.Fatalf("creator sessions = %v", body["sessions"])
	}
	row, _ := rows[0].(map[string]any)
	if row["sessionId"] != sessionID.String() || row["ownerAccountId"] != env.botAccount.ID.String() ||
		row["createdByAccountId"] != env.bob.ID.String() {
		t.Fatalf("creator row = %v", row)
	}
	if row["sharedWithMe"] != false || row["shared"] != false {
		t.Fatalf("creator row share flags = %v", row)
	}
	status, body = env.do(http.MethodGet, "/v1/sessions?view=bots", env.bob, false, nil)
	wantStatus(t, status, body, http.StatusOK, "creator lists bots view")
	if bots := listField(body, "sessions"); len(bots) != 1 {
		t.Fatalf("creator bots view = %v", body["sessions"])
	}

	// The creator can read and continue-write (single-session routes authorize
	// through the creator's editor relation).
	policyPath := "/v1/sessions/" + sessionID.String() + "/checkpoint-policy"
	status, body = env.do(http.MethodGet, policyPath, env.bob, false, nil)
	wantStatus(t, status, body, http.StatusOK, "creator reads checkpoint policy")
	status, body = env.do(http.MethodPut, policyPath, env.bob, false, map[string]any{"maxCheckpoints": 1})
	wantStatus(t, status, body, http.StatusOK, "creator writes checkpoint policy")

	// An unrelated account with tenant-scoped session.read gets neither the
	// row nor the single-session route.
	status, body = env.do(http.MethodGet, "/v1/sessions", env.alice, false, nil)
	wantStatus(t, status, body, http.StatusOK, "alice lists sessions")
	if rows := listField(body, "sessions"); len(rows) != 0 {
		t.Fatalf("alice sessions leaked: %v", body["sessions"])
	}
	status, body = env.do(http.MethodGet, policyPath, env.alice, false, nil)
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingRelation, "alice reads checkpoint policy")

	// A true share to alice marks sharedWithMe and keeps Bots mode excluding the
	// row; the creator's own row is still not sharedWithMe.
	if _, err := env.st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: env.tenant, ResourceType: "session", ResourceID: sessionID.String(),
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: env.alice.ID.String(), CreatedBy: env.botAccount.ID,
	}); err != nil {
		t.Fatalf("share viewer: %v", err)
	}
	status, body = env.do(http.MethodGet, "/v1/sessions", env.alice, false, nil)
	wantStatus(t, status, body, http.StatusOK, "viewer lists sessions")
	sharedRows := listField(body, "sessions")
	if len(sharedRows) != 1 {
		t.Fatalf("viewer sessions = %v", body["sessions"])
	}
	shared, _ := sharedRows[0].(map[string]any)
	if shared["sharedWithMe"] != true || shared["shared"] != true {
		t.Fatalf("viewer shared row = %v", shared)
	}
	status, body = env.do(http.MethodGet, "/v1/sessions?view=bots", env.alice, false, nil)
	wantStatus(t, status, body, http.StatusOK, "viewer lists bots view")
	if bots := listField(body, "sessions"); len(bots) != 0 {
		t.Fatalf("viewer bots view must exclude the shared row: %v", body["sessions"])
	}
	status, body = env.do(http.MethodGet, "/v1/sessions", env.bob, false, nil)
	wantStatus(t, status, body, http.StatusOK, "creator lists after share")
	row, _ = listField(body, "sessions")[0].(map[string]any)
	if row["sharedWithMe"] != false || row["shared"] != true {
		t.Fatalf("creator row after share = %v", row)
	}

	// Sharing surface: the creator's own editor relation is not a listed share;
	// the owner (Bot's Account) can read/write through its owner relation, and
	// the creator's self-grant never appears in the share list.
	sharesPath := "/v1/sessions/" + sessionID.String() + "/shares"
	status, body = env.asSuper(http.MethodGet, sharesPath, nil)
	wantStatus(t, status, body, http.StatusOK, "super lists shares")
	shares, _ := body["shares"].([]any)
	if len(shares) != 1 {
		t.Fatalf("session shares = %v, want only the explicit alice viewer", body["shares"])
	}
	share, _ := shares[0].(map[string]any)
	if share["subjectId"] != env.alice.ID.String() || share["relation"] != "viewer" {
		t.Fatalf("share view = %v", share)
	}
}
