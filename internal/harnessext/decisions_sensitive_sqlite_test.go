package harnessext_test

// SQLite parity for the decision sensitivity marker (issue #307): it lives in
// the task row's Input document, so a restart through the real embedded store
// must return the same masking fact. The default stays false.

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteDecisionSensitiveSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "decisions.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	if st.Backend() != store.BackendSQLite {
		t.Fatalf("backend = %q, want sqlite", st.Backend())
	}
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "sensitive-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	first := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	secret, _, err := first.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-sensitive",
		Prompt: "API key?", AllowFreeText: true, Sensitive: true, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	plain, _, err := first.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-plain",
		Prompt: "Note?", AllowFreeText: true, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !secret.Sensitive || plain.Sensitive {
		t.Fatalf("opened secret=%v plain=%v", secret.Sensitive, plain.Sensitive)
	}
	first.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloadedSecret, found := restarted.Get(ctx, tenant, session, uuid.MustParse(secret.DecisionID))
	if !found || !reloadedSecret.Sensitive || !reloadedSecret.AllowFreeText {
		t.Fatalf("restart lost the sensitive marker: %+v found=%v", reloadedSecret, found)
	}
	reloadedPlain, found := restarted.Get(ctx, tenant, session, uuid.MustParse(plain.DecisionID))
	if !found || reloadedPlain.Sensitive {
		t.Fatalf("the default row became sensitive: %+v found=%v", reloadedPlain, found)
	}
	// The marker is part of the question identity: changing it under the same
	// requestId is a conflict, not a silent contract change.
	if _, _, err := restarted.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-sensitive",
		Prompt: "API key?", AllowFreeText: true, Sensitive: false,
	}); err == nil {
		t.Fatal("reopening with a different sensitivity marker must conflict")
	}
}
