package store

// UpdateAccountDisplayNameAudited on both backends (change keel-admin-parity).
// The plain write already has coverage inside each backend's identity test;
// this file pins the audited variant: the account.updated row, its actor, and
// that a refused input writes nothing.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestUpdateAccountDisplayNameAuditedSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, Config{
		Backend: BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "audited.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "audited-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "actor-" + tenant.String()[:8],
		DisplayName: "Actor", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create actor: %v", err)
	}
	target, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "target-" + tenant.String()[:8],
		DisplayName: "Target", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	renamed, err := st.UpdateAccountDisplayNameAudited(ctx, tenant, target.ID, "  Target Two  ", actor.ID)
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.DisplayName != "Target Two" {
		t.Fatalf("trimmed display name = %q", renamed.DisplayName)
	}
	events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountUpdated}, 0)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("account.updated rows = %d, want 1", len(events))
	}
	event := events[0]
	if event.AccountID == nil || *event.AccountID != target.ID {
		t.Fatalf("event subject = %v", event.AccountID)
	}
	if event.ActorAccountID == nil || *event.ActorAccountID != actor.ID {
		t.Fatalf("event actor = %v", event.ActorAccountID)
	}
	if event.Detail["username"] != target.Username || event.Detail["display_name"] != "Target Two" {
		t.Fatalf("event detail = %+v", event.Detail)
	}

	// A refused input writes neither the row nor an event.
	for name, display := range map[string]string{"empty": "", "whitespace": "   "} {
		if _, err := st.UpdateAccountDisplayNameAudited(ctx, tenant, target.ID, display, actor.ID); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := st.UpdateAccountDisplayNameAudited(ctx, uuid.Nil, target.ID, "X", actor.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil tenant err = %v, want ErrInvalid", err)
	}
	stored, err := st.GetAccount(ctx, tenant, target.ID)
	if err != nil || stored.DisplayName != "Target Two" {
		t.Fatalf("stored after refusals = %+v err=%v", stored, err)
	}
	if events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountUpdated}, 0); err != nil || len(events) != 1 {
		t.Fatalf("refusals wrote events: %d err=%v", len(events), err)
	}

	// A different tenant's id is not a row: nothing is written.
	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "audited-other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	if _, err := st.UpdateAccountDisplayNameAudited(ctx, otherTenant, target.ID, "Cross", actor.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant err = %v, want ErrNotFound", err)
	}
	if stored, err := st.GetAccount(ctx, tenant, target.ID); err != nil || stored.DisplayName != "Target Two" {
		t.Fatalf("cross-tenant write leaked: %+v err=%v", stored, err)
	}
}

// TestUpdateAccountDisplayNameAuditedPG is the PostgreSQL half. readyTestStore
// skips without KEEL_TEST_DSN, so this case is reported as skipped rather than
// silently passing.
func TestUpdateAccountDisplayNameAuditedPG(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "audited-pg-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	actor, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "actor-" + tenant.String()[:8],
		DisplayName: "Actor", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create actor: %v", err)
	}
	target, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "target-" + tenant.String()[:8],
		DisplayName: "Target", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	renamed, err := st.UpdateAccountDisplayNameAudited(ctx, tenant, target.ID, "Target Two", actor.ID)
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.DisplayName != "Target Two" || renamed.Username != target.Username {
		t.Fatalf("renamed = %+v", renamed)
	}
	events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountUpdated}, 0)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("account.updated rows = %d, want 1", len(events))
	}
	if events[0].Detail["display_name"] != "Target Two" ||
		events[0].Detail["username"] != target.Username {
		t.Fatalf("event detail = %+v", events[0].Detail)
	}
	if events[0].ActorAccountID == nil || *events[0].ActorAccountID != actor.ID {
		t.Fatalf("event actor = %v", events[0].ActorAccountID)
	}

	// A foreign tenant id is a missing row and writes nothing.
	otherTenant := uuid.New()
	if err := st.CreateTenant(ctx, otherTenant, "audited-pg-other-"+otherTenant.String()[:8]); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if _, err := st.UpdateAccountDisplayNameAudited(ctx, otherTenant, target.ID, "Cross", actor.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant err = %v, want ErrNotFound", err)
	}
	if events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountUpdated}, 0); err != nil || len(events) != 1 {
		t.Fatalf("cross-tenant wrote events: %d err=%v", len(events), err)
	}
}
