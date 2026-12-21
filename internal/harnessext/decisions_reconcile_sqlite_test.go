package harnessext_test

// SQLite parity for the run-canceled recovery sweep: the sweep scans one
// tenant's open decision rows across sessions, consults the owning Run, and
// cancels only questions whose Run is already terminal-canceled.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
)

func TestSQLiteReconcileCanceledRunDecisions(t *testing.T) {
	ctx := context.Background()
	st, _, tenant, session := openSQLiteBatchStore(t)
	t.Cleanup(func() { st.Close() })
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	t.Cleanup(broker.Close)

	open := func(requestID string, runID string) harnessext.Decision {
		t.Helper()
		decision, _, err := broker.Open(ctx, harnessext.OpenDecisionRequest{
			TenantID: tenant, SessionID: session, RunID: runID,
			RequestID: requestID, Kind: "clarify", Prompt: "Proceed?",
			Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}},
			Timeout: time.Hour,
		})
		if err != nil {
			t.Fatalf("open %s: %v", requestID, err)
		}
		return decision
	}
	canceledRun := uuid.NewString()
	newerRun := uuid.NewString()
	canceled := open("reconcile-canceled", canceledRun)
	newer := open("reconcile-newer", newerRun)
	sessionScoped := open("reconcile-session-scoped", "")

	calls := map[string]int{}
	runCanceled := func(_ context.Context, runID uuid.UUID) (bool, error) {
		calls[runID.String()]++
		return runID.String() == canceledRun, nil
	}
	// limit=1 forces the keyset page loop: the canceled row must be found even
	// when it is not on the first page.
	changed, err := broker.ReconcileCanceledRunDecisions(ctx, tenant, 1, runCanceled)
	if err != nil || changed != 1 {
		t.Fatalf("first reconcile = %d, %v; want one cancellation", changed, err)
	}
	if calls[canceledRun] != 1 || calls[newerRun] != 1 {
		t.Fatalf("run lookups = %+v, want one lookup per attributed decision", calls)
	}
	assertDecisionStatus(t, broker, tenant, session, canceled.DecisionID, harnessext.DecisionCancelled)
	assertDecisionStatus(t, broker, tenant, session, newer.DecisionID, harnessext.DecisionOpen)
	assertDecisionStatus(t, broker, tenant, session, sessionScoped.DecisionID, harnessext.DecisionOpen)

	// Idempotent: the canceled row is no longer open and the newer Run's answer
	// path is untouched.
	if changed, err := broker.ReconcileCanceledRunDecisions(ctx, tenant, 1, runCanceled); err != nil || changed != 0 {
		t.Fatalf("second reconcile = %d, %v; want no change", changed, err)
	}
	settled, duplicate, err := broker.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(newer.DecisionID), OptionID: "yes",
	})
	if err != nil || duplicate || settled.Status != harnessext.DecisionAnswered {
		t.Fatalf("newer decision answer = %+v duplicate=%v err=%v", settled, duplicate, err)
	}
}

func assertDecisionStatus(t *testing.T, broker *harnessext.DecisionBroker, tenant, session uuid.UUID, decisionID string, want harnessext.DecisionStatus) {
	t.Helper()
	decision, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(decisionID))
	if !found || decision.Status != want {
		t.Fatalf("decision %s = %+v found=%v, want %s", decisionID, decision, found, want)
	}
}
