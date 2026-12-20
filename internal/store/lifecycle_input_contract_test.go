package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func lcCountSession(t *testing.T, st *Store, tenant, session uuid.UUID, fromWhere string) int64 {
	t.Helper()
	var n int64
	lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
		q := fmt.Sprintf(`SELECT count(*) FROM `+fromWhere+
			` WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2))
		return e.tx.QueryRow(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(session)).Scan(&n)
	})
	return n
}

// TestLifecycleInputCardReusesLedgerEventIdentity is the P1-4 regression: a
// crash after the task.created event was appended but before its projection
// existed must materialize the exact ledger card id/metadata, never mint a
// second id or insert a conflicting card row.
func TestLifecycleInputCardReusesLedgerEventIdentity(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			tenant := lcTenant(t, st)
			session := lcSession(t, st, tenant)
			ledgerCard := uuid.New()
			now := time.Now().UTC()
			payload, err := json.Marshal(map[string]any{
				"taskId":         ledgerCard.String(),
				"title":          "Ledger title",
				"status":         "open",
				"origin":         "session",
				"originSeq":      0,
				"idempotencyKey": "ledger/card-id",
			})
			if err != nil {
				t.Fatal(err)
			}
			var eventSeq int64
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				var err error
				eventSeq, err = e.insertEventLocked(ctx, session, EventTaskCreated, payload,
					session.String()+":init", now)
				return err
			})
			if n := lcCountSession(t, st, tenant, session, `task_cards`); n != 0 {
				t.Fatalf("seed task_cards = %d, want 0", n)
			}
			card := TaskCardRow{}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				var err error
				card, err = EnsureInputTaskCardTx(ctx, e.tx, e.d.sqlite, tenant, session, "ignored title", now)
				return err
			})
			if card.TaskID != ledgerCard || card.Title != "Ledger title" ||
				card.Status != "open" || card.Origin != "session" ||
				card.CreatedSeq != eventSeq || card.UpdatedSeq != eventSeq ||
				card.IdempotencyKey != "ledger/card-id" {
				t.Fatalf("materialized card = %+v, want ledger id %s seq %d", card, ledgerCard, eventSeq)
			}
			card2 := TaskCardRow{}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				var err error
				card2, err = EnsureInputTaskCardTx(ctx, e.tx, e.d.sqlite, tenant, session, "ignored again", now)
				return err
			})
			if card2.TaskID != ledgerCard || card2.CreatedSeq != eventSeq {
				t.Fatalf("second ensure card = %+v, want stable ledger card", card2)
			}
			if n := lcCountSession(t, st, tenant, session, `task_cards`); n != 1 {
				t.Fatalf("task_cards = %d, want 1", n)
			}
			if n := lcCountSession(t, st, tenant, session, `events`); n != 1 {
				t.Fatalf("events = %d, want 1", n)
			}
			var projectionSeq int64
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`SELECT seq FROM task_events WHERE tenant_id = %s AND session_id = %s AND seq = %s AND task_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
				return e.tx.QueryRow(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(session),
					eventSeq, e.d.uuidArg(ledgerCard)).Scan(&projectionSeq)
			})
			if projectionSeq != eventSeq {
				t.Fatalf("task_events seq = %d, want %d", projectionSeq, eventSeq)
			}
		})
	}
}

// TestLifecycleInputCardSuccessorChainWalksClosedSuccessors is P2-3: an active
// pointer left on a closed card whose successor is also closed keeps walking
// the successor chain instead of returning the closed successor forever.
func TestLifecycleInputCardSuccessorChainWalksClosedSuccessors(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session := lcSession(t, st, tenant)
			now := time.Now().UTC()
			ensure := func() TaskCardRow {
				t.Helper()
				var card TaskCardRow
				lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
					var err error
					card, err = EnsureInputTaskCardTx(ctx, e.tx, e.d.sqlite, tenant, session, "work", now)
					return err
				})
				return card
			}
			closeCard := func(card TaskCardRow) {
				t.Helper()
				lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
					q := fmt.Sprintf(`UPDATE task_cards SET status = 'closed' WHERE tenant_id = %s AND task_id = %s`,
						e.d.p(1), e.d.p(2))
					_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(card.TaskID))
					return err
				})
			}
			first := ensure()
			closeCard(first)
			second := ensure()
			if second.TaskID == first.TaskID || second.ParentTaskID == nil || *second.ParentTaskID != first.TaskID {
				t.Fatalf("second card = %+v, want successor of %s", second, first.TaskID)
			}
			closeCard(second)
			// Simulate a stale active pointer left on the first closed card while
			// its successor is also already closed.
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				return e.setActiveTaskPointer(ctx, session, first.TaskID)
			})
			third := ensure()
			if third.TaskID == first.TaskID || third.TaskID == second.TaskID ||
				third.ParentTaskID == nil || *third.ParentTaskID != second.TaskID {
				t.Fatalf("third card = %+v, want open successor of %s", third, second.TaskID)
			}
			if n := lcCountSession(t, st, tenant, session, `task_cards`); n != 3 {
				t.Fatalf("task_cards = %d, want 3", n)
			}
			state, err := st.GetSessionRunState(ctx, tenant, session)
			if err != nil || state.ActiveTaskID == nil || *state.ActiveTaskID != third.TaskID {
				t.Fatalf("active task after chain = %+v err=%v, want %s", state, err, third.TaskID)
			}
		})
	}
}

// TestLifecycleGuideInputWatermarkGuardReturnsNotJoined is P3-2: when the
// pending head's read_watermark already covers the guide seq the guarded UPDATE
// affects no row, and the helper must report joined=false so the kernel falls
// back to the normal append/queue path instead of silently dropping the input.
func TestLifecycleGuideInputWatermarkGuardReturnsNotJoined(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: tenant, SessionID: session, TaskID: card.TaskID,
			})
			if err != nil {
				t.Fatal(err)
			}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE runs SET read_watermark = 5, pending_input = %s
					WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				_, err := e.tx.Exec(ctx, q, e.d.boolArg(false), e.d.uuidArg(tenant), e.d.uuidArg(run.Run.RunID))
				return err
			})
			now := time.Now().UTC()
			var joined bool
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				var err error
				joined, err = JoinGuideInputTx(ctx, e.tx, e.d.sqlite, tenant, session, 5, now)
				return err
			})
			if joined {
				t.Fatal("guide input at/below read_watermark reported joined")
			}
			var pendingFlag bool
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`SELECT pending_input FROM runs WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2))
				return e.tx.QueryRow(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(run.Run.RunID)).Scan(&pendingFlag)
			})
			if pendingFlag {
				t.Fatal("rejected guide input still set pending_input")
			}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				var err error
				joined, err = JoinGuideInputTx(ctx, e.tx, e.d.sqlite, tenant, session, 6, now)
				return err
			})
			if !joined {
				t.Fatal("guide input past read_watermark did not join the pending head")
			}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`SELECT pending_input FROM runs WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2))
				return e.tx.QueryRow(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(run.Run.RunID)).Scan(&pendingFlag)
			})
			if !pendingFlag {
				t.Fatal("joined guide input did not set pending_input")
			}
		})
	}
}
