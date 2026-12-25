package harnessext_test

// SQLite parity for multi-question decisions and skip (change
// keel-decision-batch-skip): a partially locked decision and a skipped answer
// live in the same tasks row (Input/Outcome JSON), so closing the broker, the
// store, or the whole process must leave the unanswered decision resumable.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

func openSQLiteBatchStore(t *testing.T) (*store.Store, string, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "decisions-batch.db")
	dsn := "sqlite:" + path
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: dsn})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "batch-"+tenant.String()[:8]); err != nil {
		st.Close()
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		st.Close()
		t.Fatalf("create session: %v", err)
	}
	return st, dsn, tenant, session
}

func batchQuestionsForSQLite() []harnessext.DecisionQuestion {
	return []harnessext.DecisionQuestion{
		{
			QuestionID: "q1", Prompt: "First?",
			Options:     []harnessext.DecisionOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
			SkipAllowed: true,
		},
		{
			QuestionID: "q2", Prompt: "Second?",
			Options:     []harnessext.DecisionOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
			SkipAllowed: true,
		},
	}
}

func TestSQLiteDecisionBatchPartialLockAndSkipSurviveRestart(t *testing.T) {
	ctx := context.Background()
	st, dsn, tenant, session := openSQLiteBatchStore(t)
	broker1 := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	decision, created, err := broker1.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-batch",
		Kind: "clarify", Questions: batchQuestionsForSQLite(), Timeout: time.Hour,
	})
	if err != nil || !created {
		t.Fatalf("open batch: err=%v created=%v", err, created)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	partial, duplicate, err := broker1.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", Skip: true,
	})
	if err != nil || duplicate || partial.Status != harnessext.DecisionOpen || partial.Remaining != 1 {
		t.Fatalf("partial skip on SQLite: err=%v duplicate=%v decision=%+v", err, duplicate, partial)
	}
	if !partial.Answers["q1"].Skipped || partial.Answers["q1"].QuestionID != "q1" {
		t.Fatalf("skipped q1 was not recorded: %+v", partial.Answers)
	}

	// A fresh broker over the same durable store (the restart surface) sees the
	// partial lock and can continue without any in-process state from broker1.
	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloaded, found := restarted.Get(ctx, tenant, session, decisionID)
	if !found || reloaded.Status != harnessext.DecisionOpen || reloaded.Remaining != 1 ||
		len(reloaded.Questions) != 2 || len(reloaded.Answers) != 1 || !reloaded.Answers["q1"].Skipped {
		t.Fatalf("restart lost the partial lock: %+v found=%v", reloaded, found)
	}
	// Replaying the locked skip after restart is still idempotent.
	if _, duplicate, err := restarted.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", Skip: true,
	}); err != nil || !duplicate {
		t.Fatalf("duplicate skip after restart: err=%v duplicate=%v", err, duplicate)
	}
	settled, duplicate, err := restarted.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "b",
	})
	if err != nil || duplicate || settled.Status != harnessext.DecisionAnswered || settled.Remaining != 0 ||
		!settled.Answers["q1"].Skipped || settled.Answers["q2"].OptionID != "b" {
		t.Fatalf("final answer after restart: err=%v duplicate=%v decision=%+v", err, duplicate, settled)
	}

	// Reopen the SQLite file itself (a full process restart): the settled answer
	// set, including skipped, must still be there.
	broker1.Close()
	restarted.Close()
	st.Close()
	st2, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: dsn})
	if err != nil {
		t.Fatalf("reopen sqlite store: %v", err)
	}
	defer st2.Close()
	broker2 := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st2), Logger: testLogger(),
	})
	defer broker2.Close()
	final, found := broker2.Get(ctx, tenant, session, decisionID)
	if !found || final.Status != harnessext.DecisionAnswered || final.Remaining != 0 ||
		len(final.Answers) != 2 || !final.Answers["q1"].Skipped || final.Answers["q2"].OptionID != "b" {
		t.Fatalf("sqlite file lost the batch answer set: %+v found=%v", final, found)
	}
}

// TestSQLiteDecisionSkipApprovalRefusedOnDurableStore proves the classification
// is enforced before the durable write: an approval row on SQLite stays open.
func TestSQLiteDecisionSkipApprovalRefusedOnDurableStore(t *testing.T) {
	ctx := context.Background()
	st, _, tenant, session := openSQLiteBatchStore(t)
	defer st.Close()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer broker.Close()
	opened, _, err := broker.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sqlite-approval-skip",
		Kind: "approval.confirm", Prompt: "Approve?",
		Options: []harnessext.DecisionOption{{ID: "allow"}, {ID: "deny"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(opened.DecisionID), Skip: true,
	}); !errors.Is(err, harnessext.ErrDecisionSkipNotAllowed) {
		t.Fatalf("approval skip on SQLite = %v, want ErrDecisionSkipNotAllowed", err)
	}
	unchanged, found := broker.Get(ctx, tenant, session, uuid.MustParse(opened.DecisionID))
	if !found || unchanged.Status != harnessext.DecisionOpen || len(unchanged.Events) != 1 {
		t.Fatalf("refused skip changed the durable row: %+v found=%v", unchanged, found)
	}
}
