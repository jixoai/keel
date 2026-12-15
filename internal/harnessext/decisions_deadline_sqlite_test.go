package harnessext_test

// SQLite parity for countdown control (issue #308): the deadline semantics
// already proven on PostgreSQL must hold on the embedded store too. A paused
// row survives a restart with the same frozen deadline, resume re-arms the
// timer, and the requestId length bound is enforced on the durable path.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

// decisionRequestIDLimit mirrors harnessext's unexported
// maxDecisionRequestIDLen (128 bytes, the plugin approval opener-key bound).
// Keeping the number in the external test package makes a change to the
// production bound a deliberate test update on both backends.
const decisionRequestIDLimit = 128

func openSQLiteDecisionStore(t *testing.T) (*store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "decisions.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "deadline-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return st, tenant, session
}

func TestSQLiteDecisionPauseResumeSurvivesRestart(t *testing.T) {
	st, tenant, session := openSQLiteDecisionStore(t)
	first := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	decision, _, err := first.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-pause", Prompt: "Approve?",
		Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	paused, duplicate, err := first.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: harnessext.DecisionDeadlinePause,
	})
	if err != nil || duplicate || !paused.Paused || paused.PausedAt == nil {
		t.Fatalf("pause: %v duplicate=%v decision=%+v", err, duplicate, paused)
	}
	frozenDeadline := paused.Deadline
	time.Sleep(300 * time.Millisecond)
	if got, found := first.Get(context.Background(), tenant, session, decisionID); !found || got.Status != harnessext.DecisionOpen || !got.Paused {
		t.Fatalf("paused row expired on SQLite: %+v found=%v", got, found)
	}
	first.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloaded, found := restarted.Get(context.Background(), tenant, session, decisionID)
	if !found || !reloaded.Paused || reloaded.Status != harnessext.DecisionOpen {
		t.Fatalf("restart lost the paused state: %+v found=%v", reloaded, found)
	}
	if !reloaded.Deadline.Equal(frozenDeadline) || reloaded.PausedAt == nil {
		t.Fatalf("restart changed the frozen deadline: %+v", reloaded)
	}

	sub, err := restarted.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if !sub.HasSnapshot() || len(sub.Snapshot()) != 1 || !sub.Snapshot()[0].Paused {
		t.Fatalf("snapshot = %+v", sub.Snapshot())
	}
	resumed, duplicate, err := restarted.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: harnessext.DecisionDeadlineResume,
	})
	if err != nil || duplicate || resumed.Paused {
		t.Fatalf("resume: %v duplicate=%v decision=%+v", err, duplicate, resumed)
	}
	select {
	case event := <-sub.Events():
		if event.Type != harnessext.DecisionEventResumed || event.Decision.Paused {
			t.Fatalf("resumed event = %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no resumed event")
	}
	select {
	case event := <-sub.Events():
		if event.Type != harnessext.DecisionEventTimedOut || event.Decision.Status != harnessext.DecisionTimedOut {
			t.Fatalf("timeout event = %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no timed_out event after resume")
	}
}

func TestSQLiteDecisionAdjustmentRequestIDCap(t *testing.T) {
	st, tenant, session := openSQLiteDecisionStore(t)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	decision, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-cap", Prompt: "Approve?",
		Options: []harnessext.DecisionOption{{ID: "yes"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	overLimit := strings.Repeat("x", decisionRequestIDLimit+1)
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: harnessext.DecisionDeadlineExtend, Seconds: 1, RequestID: overLimit,
	}); !errors.Is(err, harnessext.ErrInvalidDecision) {
		t.Fatalf("over-long requestId on SQLite: %v, want ErrInvalidDecision", err)
	}
	unchanged, found := broker.Get(context.Background(), tenant, session, decisionID)
	if !found || unchanged.Seq != decision.Seq {
		t.Fatalf("an over-long requestId changed the SQLite row: %+v found=%v", unchanged, found)
	}
	atLimit := strings.Repeat("y", decisionRequestIDLimit)
	extended, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: harnessext.DecisionDeadlineExtend, Seconds: 1, RequestID: atLimit,
	})
	if err != nil || duplicate {
		t.Fatalf("extend at the requestId limit on SQLite: %v duplicate=%v", err, duplicate)
	}
	broker.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloaded, found := restarted.Get(context.Background(), tenant, session, decisionID)
	if !found || len(reloaded.Events) == 0 {
		t.Fatalf("restart lost the extended row: %+v found=%v", reloaded, found)
	}
	last := reloaded.Events[len(reloaded.Events)-1]
	if last.Type != harnessext.DecisionEventExtended || last.RequestID != atLimit || reloaded.Seq != extended.Seq {
		t.Fatalf("restart lost the at-limit adjustment: %+v", last)
	}
}
