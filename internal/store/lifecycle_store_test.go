package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// lifecycleBackends runs the store-level lifecycle suite on SQLite always and
// additionally on PostgreSQL when KEEL_TEST_DSN points at a test database.
func lifecycleBackends(t *testing.T) map[string]*Store {
	t.Helper()
	backends := map[string]*Store{
		"sqlite": openSQLiteTestStore(t, filepath.Join(t.TempDir(), "lifecycle.db")),
	}
	if dsn := os.Getenv("KEEL_TEST_DSN"); dsn != "" {
		st, err := Open(context.Background(), Config{DSN: dsn})
		if err != nil {
			t.Fatalf("open postgres store: %v", err)
		}
		t.Cleanup(st.Close)
		backends["postgres"] = st
	}
	return backends
}

func lcTenant(t *testing.T, st *Store) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "lifecycle-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	epoch, err := st.GetTenantStopEpoch(ctx, tenant)
	if err != nil || epoch != 0 {
		t.Fatalf("tenant stop epoch = %d err=%v, want 0", epoch, err)
	}
	return tenant
}

func lcSession(t *testing.T, st *Store, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	session := uuid.New()
	if err := st.CreateSession(context.Background(), tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return session
}

func lcSessionWithCard(t *testing.T, st *Store, tenant uuid.UUID) (uuid.UUID, TaskCardRow) {
	t.Helper()
	session := lcSession(t, st, tenant)
	card, err := st.EnsureTaskCard(context.Background(), tenant, session, "")
	if err != nil {
		t.Fatalf("ensure task card: %v", err)
	}
	return session, card
}

func lcExec(t *testing.T, st *Store, tenant uuid.UUID, fn func(ctx context.Context, e *lcEngine) error) {
	t.Helper()
	ctx := context.Background()
	if err := st.runLifecycleTx(ctx, tenant, func(e *lcEngine) error { return fn(ctx, e) }); err != nil {
		t.Fatalf("lifecycle exec: %v", err)
	}
}

func lcExecErr(t *testing.T, st *Store, tenant uuid.UUID, fn func(ctx context.Context, e *lcEngine) error) error {
	t.Helper()
	ctx := context.Background()
	return st.runLifecycleTx(ctx, tenant, func(e *lcEngine) error { return fn(ctx, e) })
}

func lcScalarInt(t *testing.T, st *Store, tenant uuid.UUID, query func(e *lcEngine) (string, []any)) int64 {
	t.Helper()
	ctx := context.Background()
	var n int64
	if err := st.runLifecycleTx(ctx, tenant, func(e *lcEngine) error {
		q, args := query(e)
		return e.tx.QueryRow(ctx, q, args...).Scan(&n)
	}); err != nil {
		t.Fatalf("lifecycle scalar: %v", err)
	}
	return n
}

func lcScalarString(t *testing.T, st *Store, tenant uuid.UUID, query func(e *lcEngine) (string, []any)) string {
	t.Helper()
	ctx := context.Background()
	var out string
	if err := st.runLifecycleTx(ctx, tenant, func(e *lcEngine) error {
		q, args := query(e)
		return e.tx.QueryRow(ctx, q, args...).Scan(&out)
	}); err != nil {
		t.Fatalf("lifecycle scalar: %v", err)
	}
	return out
}

func lcSetRun(t *testing.T, st *Store, tenant, runID uuid.UUID, status string, attemptCount int, updatedAt *time.Time) {
	t.Helper()
	lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
		now := time.Now().UTC()
		if updatedAt != nil {
			now = *updatedAt
		}
		q := fmt.Sprintf(`UPDATE runs SET status = %s, attempt_count = %s, updated_at = %s
			WHERE tenant_id = %s AND run_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5))
		_, err := e.tx.Exec(ctx, q, status, attemptCount, e.d.timeArg(now),
			e.d.uuidArg(tenant), e.d.uuidArg(runID))
		return err
	})
}

func lcInsertAttempt(t *testing.T, st *Store, tenant uuid.UUID, att RunAttemptRecord) {
	t.Helper()
	lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
		started := att.StartedAt
		if started.IsZero() {
			started = time.Now().UTC()
		}
		q := fmt.Sprintf(`INSERT INTO run_attempts (tenant_id, attempt_id, run_id, owner,
			lease_epoch, status, lease_until, outcome, started_at, ended_at)
			VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6),
			e.d.p(7), e.d.p(8), e.d.p(9), e.d.p(10))
		_, err := e.tx.Exec(ctx, q,
			e.d.uuidArg(tenant), e.d.uuidArg(att.AttemptID), e.d.uuidArg(att.RunID),
			att.Owner, att.LeaseEpoch, att.Status, e.d.timePtrArg(att.LeaseUntil),
			att.Outcome, e.d.timeArg(started), e.d.timePtrArg(att.EndedAt))
		return err
	})
}

func lcEvents(t *testing.T, st *Store, tenant, session uuid.UUID, kind string) []map[string]any {
	t.Helper()
	events, err := st.LoadEvents(context.Background(), tenant, session, 0, 1000)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var out []map[string]any
	for _, ev := range events {
		if ev.Kind != kind {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("decode %s payload: %v", kind, err)
		}
		out = append(out, payload)
	}
	return out
}

func lcTargetsByRun(res StopResult) map[uuid.UUID]StopTarget {
	out := make(map[uuid.UUID]StopTarget, len(res.Targets))
	for _, target := range res.Targets {
		out[target.RunID] = target
	}
	return out
}

func TestLifecycleTaskIdentityRunQueueAndHead(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session := lcSession(t, st, tenant)

			first, err := st.EnsureTaskCard(ctx, tenant, session, "")
			if err != nil {
				t.Fatalf("ensure initial card: %v", err)
			}
			second, err := st.EnsureTaskCard(ctx, tenant, session, "")
			if err != nil {
				t.Fatalf("ensure initial card again: %v", err)
			}
			if first.TaskID == uuid.Nil || first.TaskID == session || second.TaskID != first.TaskID {
				t.Fatalf("initial cards = %s / %s, want one minted id distinct from session", first.TaskID, second.TaskID)
			}
			if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf("SELECT count(*) FROM task_cards WHERE tenant_id = %s AND session_id = %s", e.d.p(1), e.d.p(2)),
					[]any{e.d.uuidArg(tenant), e.d.uuidArg(session)}
			}); n != 1 {
				t.Fatalf("initial card rows = %d, want 1", n)
			}
			if active, found, err := st.GetSessionActiveTaskID(ctx, tenant, session); err != nil || !found || active != first.TaskID {
				t.Fatalf("active task = %s found=%v err=%v, want %s", active, found, err, first.TaskID)
			}

			// Missing and closed cards are typed refusals.
			missingSession := lcSession(t, st, tenant)
			if _, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: missingSession, TaskID: uuid.New()}); !errors.Is(err, ErrTaskCardMissing) {
				t.Fatalf("missing card run = %v, want ErrTaskCardMissing", err)
			}
			closedSession, closedCard := lcSessionWithCard(t, st, tenant)
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE task_cards SET status = 'closed' WHERE tenant_id = %s AND task_id = %s`, e.d.p(1), e.d.p(2))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(closedCard.TaskID))
				return err
			})
			if _, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: closedSession, TaskID: closedCard.TaskID}); !errors.Is(err, ErrTaskCardClosed) {
				t.Fatalf("closed card run = %v, want ErrTaskCardClosed", err)
			}

			// The first Run binds the active card, is pending head, and is its own root.
			created1, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, Kind: RunKindUserTurn})
			if err != nil {
				t.Fatalf("create run 1: %v", err)
			}
			r1 := created1.Run
			if r1.Status != RunStatusPending || created1.Queued || r1.TaskID != first.TaskID ||
				r1.ParentRunID != nil || r1.RootRunID != r1.RunID || r1.CreatedEpoch != 0 {
				t.Fatalf("run 1 = %+v created=%+v", r1, created1)
			}
			state, err := st.GetSessionRunState(ctx, tenant, session)
			if err != nil {
				t.Fatalf("session state: %v", err)
			}
			if state.HeadRunID == nil || *state.HeadRunID != r1.RunID || state.LastRunID == nil ||
				*state.LastRunID != r1.RunID || state.LineageRootRunID != nil {
				t.Fatalf("session state after run 1 = %+v", state)
			}

			// While the head is active, new runs queue with durable FIFO seq.
			created2, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, Kind: RunKindTrigger, StartSeq: 4})
			if err != nil {
				t.Fatalf("create run 2: %v", err)
			}
			r2 := created2.Run
			if !created2.Queued || r2.Status != RunStatusQueued || r2.QueueReason != QueueReasonSession ||
				r2.QueueSeq == nil || *r2.QueueSeq != 1 || r2.RootRunID != r2.RunID || r2.ParentRunID != nil {
				t.Fatalf("run 2 = %+v created=%+v", r2, created2)
			}
			created3, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, Kind: RunKindCompaction})
			if err != nil {
				t.Fatalf("create run 3: %v", err)
			}
			r3 := created3.Run
			if !created3.Queued || r3.QueueSeq == nil || *r3.QueueSeq != 2 {
				t.Fatalf("run 3 = %+v created=%+v", r3, created3)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, session)
			if state.HeadRunID == nil || *state.HeadRunID != r1.RunID || state.NextRunQueueSeq != 2 ||
				state.LastRunID == nil || *state.LastRunID != r3.RunID {
				t.Fatalf("session state with queue = %+v", state)
			}
			if orphans := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM runs r
					WHERE r.tenant_id = %s AND NOT EXISTS (
					      SELECT 1 FROM task_cards c
					       WHERE c.tenant_id = r.tenant_id
					         AND c.session_id = r.session_id
					         AND c.task_id = r.task_id)`, e.d.p(1)), []any{e.d.uuidArg(tenant)}
			}); orphans != 0 {
				t.Fatalf("runs without a task card = %d, want 0", orphans)
			}
			if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM session_run_queue WHERE tenant_id = %s AND session_id = %s AND status = 'queued'`, e.d.p(1), e.d.p(2)),
					[]any{e.d.uuidArg(tenant), e.d.uuidArg(session)}
			}); n != 2 {
				t.Fatalf("queued queue rows = %d, want 2", n)
			}

			// Finish the head; the oldest queue row is promoted in the same tx.
			lcSetRun(t, st, tenant, r1.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: r1.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: ptrTime(time.Now().UTC().Add(time.Minute)),
			})
			status, err := st.FinishRun(ctx, tenant, session, 4, nil, 3, 1)
			if err != nil || status != RunDone {
				t.Fatalf("finish head = %q err=%v", status, err)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, session)
			if state.HeadRunID == nil || *state.HeadRunID != r2.RunID {
				t.Fatalf("promoted head = %+v, want %s", state, r2.RunID)
			}
			h2, err := st.GetRunRecord(ctx, tenant, r2.RunID)
			if err != nil || h2.Status != RunStatusPending || h2.QueueReason != "" {
				t.Fatalf("promoted run 2 = %+v err=%v", h2, err)
			}
			q2status := lcScalarString(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT status FROM session_run_queue WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2)),
					[]any{e.d.uuidArg(tenant), e.d.uuidArg(r2.RunID)}
			})
			if q2status != "promoted" {
				t.Fatalf("promoted queue row status = %q, want promoted", q2status)
			}

			// Stopping the promoted head cancels it and promotes run 3.
			res, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-r2", Reason: "operator",
				Scope: StopScope{Kind: StopScopeRun, RunID: &r2.RunID},
			})
			if err != nil {
				t.Fatalf("stop run 2: %v", err)
			}
			if res.Replayed || res.Epoch != 1 || len(res.Targets) != 1 {
				t.Fatalf("stop result = %+v", res)
			}
			target := res.Targets[0]
			if target.StatusBefore != RunStatusPending || target.StatusAfter != RunStatusCanceled || !target.Terminal || target.AttemptID != nil {
				t.Fatalf("stop target = %+v", target)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, session)
			if state.HeadRunID == nil || *state.HeadRunID != r3.RunID {
				t.Fatalf("head after stop = %+v, want run 3", state)
			}
			canceledEvents := lcEvents(t, st, tenant, session, EventRunCanceled)
			if len(canceledEvents) != 1 {
				t.Fatalf("run.canceled events = %d, want 1", len(canceledEvents))
			}
			if canceledEvents[0]["outcome"] != CancelOutcomeQueuedCanceled || canceledEvents[0]["statusBefore"] != RunStatusPending ||
				canceledEvents[0]["statusAfter"] != RunStatusCanceled || canceledEvents[0]["stopId"] != res.StopID.String() {
				t.Fatalf("run.canceled payload = %+v", canceledEvents[0])
			}
			if _, hasAttempt := canceledEvents[0]["attemptId"]; hasAttempt {
				t.Fatalf("queued/pending cancel payload fabricated attemptId: %+v", canceledEvents[0])
			}

			// Schema constraints fail closed on the durable vocabulary.
			for label, fn := range map[string]func(ctx context.Context, e *lcEngine) error{
				"invalid status": func(ctx context.Context, e *lcEngine) error {
					_, err := e.tx.Exec(ctx, fmt.Sprintf(`UPDATE runs SET status = 'bogus' WHERE tenant_id = %s AND run_id = %s`,
						e.d.p(1), e.d.p(2)), e.d.uuidArg(tenant), e.d.uuidArg(r3.RunID))
					return err
				},
				"queued without reason": func(ctx context.Context, e *lcEngine) error {
					_, err := e.tx.Exec(ctx, fmt.Sprintf(`UPDATE runs SET status = 'queued' WHERE tenant_id = %s AND run_id = %s`,
						e.d.p(1), e.d.p(2)), e.d.uuidArg(tenant), e.d.uuidArg(r3.RunID))
					return err
				},
				"block reason on pending": func(ctx context.Context, e *lcEngine) error {
					_, err := e.tx.Exec(ctx, fmt.Sprintf(`UPDATE runs SET queue_block_reason = 'tenant_quota' WHERE tenant_id = %s AND run_id = %s`,
						e.d.p(1), e.d.p(2)), e.d.uuidArg(tenant), e.d.uuidArg(r3.RunID))
					return err
				},
				"second initial card": func(ctx context.Context, e *lcEngine) error {
					_, err := e.tx.Exec(ctx, fmt.Sprintf(`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin)
						VALUES (%s,%s,%s,'second','open','session')`,
						e.d.p(1), e.d.p(2), e.d.p(3)), e.d.uuidArg(tenant), e.d.uuidArg(session), e.d.uuidArg(uuid.New()))
					return err
				},
			} {
				if err := lcExecErr(t, st, tenant, fn); err == nil {
					t.Fatalf("%s was accepted", label)
				}
			}

			// Key validation is fail-closed and never truncates.
			if err := ValidateTaskIdempotencyKey(""); err != nil {
				t.Fatalf("empty key = %v", err)
			}
			if err := ValidateTaskIdempotencyKey("http:create-1"); err != nil {
				t.Fatalf("normal key = %v", err)
			}
			if err := ValidateTaskIdempotencyKey("   "); !errors.Is(err, ErrTaskIdempotencyKeyInvalid) {
				t.Fatalf("whitespace key = %v", err)
			}
			if err := ValidateTaskIdempotencyKey(string(make([]byte, 201))); err == nil {
				t.Fatal("201-byte key was accepted")
			}
		})
	}
}

func TestLifecyclePlacementQueueReasonBlockAndStop(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)
			run, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatalf("create run: %v", err)
			}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE runs SET status = 'queued', queue_reason = 'placement',
					queue_block_reason = 'tenant_quota', queue_seq = 7
					WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(run.Run.RunID))
				return err
			})
			// A new input while a placement-queued run is head queues behind it
			// with the session reason; it never bypasses the placement queue.
			next, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatalf("second create: %v", err)
			}
			if !next.Queued || next.Run.Status != RunStatusQueued || next.Run.QueueReason != QueueReasonSession ||
				next.Run.QueueSeq == nil || *next.Run.QueueSeq != 1 {
				t.Fatalf("queued-behind run = %+v created=%+v", next.Run, next)
			}
			head, err := st.GetRunRecord(ctx, tenant, run.Run.RunID)
			if err != nil || head.Status != RunStatusQueued || head.QueueReason != QueueReasonPlacement ||
				head.QueueBlockReason != QueueBlockTenantQuota {
				t.Fatalf("placement head = %+v err=%v", head, err)
			}
			stop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-placement-queue",
				Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
			})
			if err != nil {
				t.Fatalf("stop placement queue: %v", err)
			}
			targets := lcTargetsByRun(stop)
			if len(targets) != 2 {
				t.Fatalf("stop targets = %+v, want placement head and queued successor", targets)
			}
			for _, id := range []uuid.UUID{run.Run.RunID, next.Run.RunID} {
				target, ok := targets[id]
				if !ok || target.StatusBefore != RunStatusQueued || target.StatusAfter != RunStatusCanceled ||
					target.AttemptID != nil {
					t.Fatalf("target %s = %+v", id, target)
				}
				row, err := st.GetRunRecord(ctx, tenant, id)
				if err != nil || row.QueueReason != "" || row.QueueBlockReason != "" {
					t.Fatalf("canceled run %s = %+v err=%v, queue fields must clear", id, row, err)
				}
			}
			// An invalid block vocabulary value still fails closed.
			if err := lcExecErr(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE runs SET status = 'queued', queue_reason = 'placement',
					queue_block_reason = 'not_in_vocab' WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(next.Run.RunID))
				return err
			}); err == nil {
				t.Fatal("invalid queue_block_reason was accepted")
			}
		})
	}
}

func TestLifecycleSpawnPlaceholderAttachTimeoutAndStop(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parentRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID})
			if err != nil {
				t.Fatalf("create parent run: %v", err)
			}
			rootID := parentRun.Run.RunID

			newPlaceholder := func(session uuid.UUID) (TaskCardRow, RunRecord) {
				card, err := st.EnsureTaskCard(ctx, tenant, session, "")
				if err != nil {
					t.Fatalf("ensure child card: %v", err)
				}
				run, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
					TenantID: tenant, SessionID: session, TaskID: card.TaskID,
					Kind: RunKindSubagent, SpawnParentSessionID: parentSession,
					SpawnParentRunID: rootID, SpawnRootRunID: rootID,
				})
				if err != nil {
					t.Fatalf("create placeholder: %v", err)
				}
				return card, run
			}

			// Spawn placeholder writes head/task/four lineage columns atomically.
			childSession := lcSession(t, st, tenant)
			childCard, placeholder := newPlaceholder(childSession)
			if placeholder.Status != RunStatusQueued || placeholder.QueueReason != QueueReasonSpawn ||
				placeholder.TaskID != childCard.TaskID || placeholder.ParentRunID == nil ||
				*placeholder.ParentRunID != rootID || placeholder.RootRunID != rootID {
				t.Fatalf("placeholder = %+v", placeholder)
			}
			state, err := st.GetSessionRunState(ctx, tenant, childSession)
			if err != nil {
				t.Fatalf("child state: %v", err)
			}
			if state.HeadRunID == nil || *state.HeadRunID != placeholder.RunID ||
				state.ActiveTaskID == nil || *state.ActiveTaskID != childCard.TaskID ||
				state.LineageRootRunID == nil || *state.LineageRootRunID != rootID ||
				state.SpawnParentSessionID == nil || *state.SpawnParentSessionID != parentSession ||
				state.SpawnParentRunID == nil || *state.SpawnParentRunID != rootID ||
				state.SpawnRootRunID == nil || *state.SpawnRootRunID != rootID ||
				state.SpawnState != SpawnStatePending {
				t.Fatalf("child spawn state = %+v", state)
			}
			if _, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID}); !errors.Is(err, ErrSpawnAttachRequired) {
				t.Fatalf("run before attach = %v, want ErrSpawnAttachRequired", err)
			}
			attached, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: childSession, InputSeq: 7})
			if err != nil {
				t.Fatalf("attach spawn input: %v", err)
			}
			if attached.RunID != placeholder.RunID || attached.Status != RunStatusPending ||
				attached.QueueReason != "" || attached.StartSeq != 7 || attached.CursorSeq != 6 || attached.PendingInput != true {
				t.Fatalf("attached placeholder = %+v", attached)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, childSession)
			if state.SpawnState != SpawnStateConsumed {
				t.Fatalf("spawn state after attach = %q, want consumed", state.SpawnState)
			}
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: childSession, InputSeq: 8}); !errors.Is(err, ErrNoSpawnPlaceholder) {
				t.Fatalf("second attach = %v, want ErrNoSpawnPlaceholder", err)
			}
			// The child's later turn keeps the spawn root but is not a child of the placeholder.
			lcSetRun(t, st, tenant, placeholder.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: placeholder.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: ptrTime(time.Now().UTC().Add(time.Minute)),
			})
			if status, err := st.FinishRun(ctx, tenant, childSession, 7, nil, 3, 1); err != nil || status != RunDone {
				t.Fatalf("finish placeholder = %q err=%v", status, err)
			}
			later, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID})
			if err != nil {
				t.Fatalf("child later run: %v", err)
			}
			if later.Run.ParentRunID != nil || later.Run.RootRunID != rootID || later.Run.TaskID != childCard.TaskID {
				t.Fatalf("child later run = %+v, want root %s and parent nil", later.Run, rootID)
			}

			// Timeout cancels an unstarted placeholder and applies the head rule.
			timeoutSession := lcSession(t, st, tenant)
			_, timeoutPlaceholder := newPlaceholder(timeoutSession)
			canceled, err := st.CancelSpawnTimeout(ctx, tenant, timeoutSession)
			if err != nil {
				t.Fatalf("cancel spawn timeout: %v", err)
			}
			if canceled.RunID != timeoutPlaceholder.RunID || canceled.Status != RunStatusCanceled {
				t.Fatalf("timeout canceled run = %+v", canceled)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, timeoutSession)
			if state.SpawnState != SpawnStateCanceled || state.HeadRunID != nil {
				t.Fatalf("timeout session state = %+v", state)
			}
			timeoutEvents := lcEvents(t, st, tenant, timeoutSession, EventRunCanceled)
			if len(timeoutEvents) != 1 || timeoutEvents[0]["outcome"] != CancelOutcomeSpawnTimeout {
				t.Fatalf("timeout events = %+v", timeoutEvents)
			}
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: timeoutSession, InputSeq: 1}); !errors.Is(err, ErrRunCanceled) {
				t.Fatalf("attach after timeout = %v, want ErrRunCanceled", err)
			}

			// A deterministic attach failure terminalizes the placeholder in a
			// separate transaction and refuses retries.
			failSession := lcSession(t, st, tenant)
			failCard, failPlaceholder := newPlaceholder(failSession)
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE task_cards SET status = 'closed' WHERE tenant_id = %s AND task_id = %s`, e.d.p(1), e.d.p(2))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(failCard.TaskID))
				return err
			})
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: failSession, InputSeq: 1}); !errors.Is(err, ErrSpawnAttachFailed) {
				t.Fatalf("attach closed card = %v, want ErrSpawnAttachFailed", err)
			}
			failedRun, err := st.GetRunRecord(ctx, tenant, failPlaceholder.RunID)
			if err != nil || failedRun.Status != RunStatusCanceled {
				t.Fatalf("failed placeholder = %+v err=%v", failedRun, err)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, failSession)
			if state.SpawnState != SpawnStateCanceled || state.HeadRunID != nil {
				t.Fatalf("failed attach session state = %+v", state)
			}
			failEvents := lcEvents(t, st, tenant, failSession, EventRunCanceled)
			if len(failEvents) != 1 || failEvents[0]["outcome"] != CancelOutcomeSpawnAttachFail {
				t.Fatalf("failed attach events = %+v", failEvents)
			}
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: failSession, InputSeq: 1}); !errors.Is(err, ErrRunCanceled) {
				t.Fatalf("retry failed attach = %v, want ErrRunCanceled", err)
			}

			// Stop between link and first input cancels the placeholder and refuses attach.
			stopSession := lcSession(t, st, tenant)
			_, stopPlaceholder := newPlaceholder(stopSession)
			stopRes, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-placeholder", Scope: StopScope{Kind: StopScopeSession, SessionID: &stopSession},
			})
			if err != nil {
				t.Fatalf("stop placeholder session: %v", err)
			}
			if len(stopRes.Targets) != 1 || stopRes.Targets[0].RunID != stopPlaceholder.RunID ||
				stopRes.Targets[0].StatusAfter != RunStatusCanceled {
				t.Fatalf("stop placeholder targets = %+v", stopRes.Targets)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, stopSession)
			if state.SpawnState != SpawnStateCanceled || state.HeadRunID != nil {
				t.Fatalf("stopped placeholder state = %+v", state)
			}
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: stopSession, InputSeq: 1}); !errors.Is(err, ErrRunCanceled) {
				t.Fatalf("attach after stop = %v, want ErrRunCanceled", err)
			}

			// Spawn validation rejects a parent session that does not own the
			// parent run (lineage cannot cross sessions).
			validateSession := lcSession(t, st, tenant)
			validateCard, err := st.EnsureTaskCard(ctx, tenant, validateSession, "")
			if err != nil {
				t.Fatal(err)
			}
			otherParent := lcSession(t, st, tenant)
			if _, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
				TenantID: tenant, SessionID: validateSession, TaskID: validateCard.TaskID,
				Kind: RunKindSubagent, SpawnParentSessionID: otherParent,
				SpawnParentRunID: rootID, SpawnRootRunID: rootID,
			}); !errors.Is(err, ErrStopRouteMismatch) {
				t.Fatalf("spawn with mismatched parent session = %v, want ErrStopRouteMismatch", err)
			}

			// A corrupted pending spawn_state with no placeholder commits the
			// canceled state without touching an unrelated head Run.
			unrelatedSession, unrelatedCard := lcSessionWithCard(t, st, tenant)
			unrelatedRun, err := st.CreateRun(ctx, CreateRunRequest{
				TenantID: tenant, SessionID: unrelatedSession, TaskID: unrelatedCard.TaskID,
			})
			if err != nil {
				t.Fatal(err)
			}
			lcExec(t, st, tenant, func(ctx context.Context, e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE sessions SET spawn_state = 'pending'
					WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2))
				_, err := e.tx.Exec(ctx, q, e.d.uuidArg(tenant), e.d.uuidArg(unrelatedSession))
				return err
			})
			if _, err := st.CancelSpawnTimeout(ctx, tenant, unrelatedSession); !errors.Is(err, ErrNoSpawnPlaceholder) {
				t.Fatalf("timeout without placeholder = %v, want ErrNoSpawnPlaceholder", err)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, unrelatedSession)
			if state.SpawnState != SpawnStateCanceled || state.HeadRunID == nil || *state.HeadRunID != unrelatedRun.Run.RunID {
				t.Fatalf("no-placeholder timeout state = %+v, want canceled spawn_state and unrelated head kept", state)
			}
			if row, err := st.GetRunRecord(ctx, tenant, unrelatedRun.Run.RunID); err != nil || row.Status != RunStatusPending {
				t.Fatalf("unrelated head after timeout = %+v err=%v, want pending", row, err)
			}
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{
				TenantID: tenant, SessionID: unrelatedSession, InputSeq: 1,
			}); !errors.Is(err, ErrRunCanceled) {
				t.Fatalf("attach after no-placeholder timeout = %v, want ErrRunCanceled", err)
			}
			if row, err := st.GetRunRecord(ctx, tenant, unrelatedRun.Run.RunID); err != nil || row.Status != RunStatusPending {
				t.Fatalf("unrelated head after refused attach = %+v err=%v, want pending", row, err)
			}
		})
	}
}

func TestLifecycleBeginStopTargetsAndAttemptRules(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			past := time.Now().UTC().Add(-time.Minute)
			future := time.Now().UTC().Add(time.Minute)

			// pending -> canceled, queued_canceled, no attempt.
			pendingSession, pendingCard := lcSessionWithCard(t, st, tenant)
			pendingRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: pendingSession, TaskID: pendingCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			stopPending, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-pending", Reason: "stop",
				Scope: StopScope{Kind: StopScopeRun, RunID: &pendingRun.Run.RunID},
			})
			if err != nil {
				t.Fatalf("stop pending: %v", err)
			}
			tp := lcTargetsByRun(stopPending)[pendingRun.Run.RunID]
			if tp.StatusBefore != RunStatusPending || tp.StatusAfter != RunStatusCanceled || !tp.Terminal ||
				tp.AttemptID != nil {
				t.Fatalf("pending target = %+v", tp)
			}
			if row, err := st.GetRunRecord(ctx, tenant, pendingRun.Run.RunID); err != nil || row.LastError != "" {
				t.Fatalf("stopped run last_error = %q err=%v, want empty", row.LastError, err)
			}
			if recs, err := st.ListRunCancels(ctx, tenant, stopPending.StopID); err != nil || len(recs) != 1 ||
				recs[0].AttemptID != nil || recs[0].StatusBefore != RunStatusPending || recs[0].StatusAfter != RunStatusCanceled {
				t.Fatalf("pending cancel rows = %+v err=%v", recs, err)
			}
			ev := lcEvents(t, st, tenant, pendingSession, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeQueuedCanceled || ev[0]["stopId"] != stopPending.StopID.String() ||
				ev[0]["scopeKind"] != StopScopeRun || ev[0]["statusBefore"] != RunStatusPending || ev[0]["statusAfter"] != RunStatusCanceled {
				t.Fatalf("pending canceled event = %+v", ev)
			}
			if len(lcEvents(t, st, tenant, pendingSession, EventRunCancelRequested)) != 0 {
				t.Fatal("pending cancel wrote run.cancel_requested")
			}

			// running + live attempt -> canceling, run.cancel_requested, attempt canceling.
			liveSession, liveCard := lcSessionWithCard(t, st, tenant)
			liveRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: liveSession, TaskID: liveCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			liveAttemptID := uuid.New()
			lcSetRun(t, st, tenant, liveRun.Run.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: liveAttemptID, RunID: liveRun.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: &future,
			})
			stopLive, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-live", Reason: "stop",
				Scope: StopScope{Kind: StopScopeRun, RunID: &liveRun.Run.RunID},
			})
			if err != nil {
				t.Fatalf("stop live: %v", err)
			}
			tl := lcTargetsByRun(stopLive)[liveRun.Run.RunID]
			if tl.StatusBefore != RunStatusRunning || tl.StatusAfter != RunStatusCanceling || tl.Terminal ||
				tl.AttemptID == nil || *tl.AttemptID != liveAttemptID || tl.Status != RunStatusCanceling {
				t.Fatalf("live target = %+v", tl)
			}
			runLive, _ := st.GetRunRecord(ctx, tenant, liveRun.Run.RunID)
			if runLive.Status != RunStatusCanceling {
				t.Fatalf("live run status = %q, want canceling", runLive.Status)
			}
			attempts, err := st.RunAttempts(ctx, tenant, liveRun.Run.RunID)
			if err != nil || len(attempts) != 1 || attempts[0].Status != AttemptStatusCanceling {
				t.Fatalf("live attempts = %+v err=%v", attempts, err)
			}
			reqEvents := lcEvents(t, st, tenant, liveSession, EventRunCancelRequested)
			if len(reqEvents) != 1 || reqEvents[0]["stopId"] != stopLive.StopID.String() ||
				reqEvents[0]["attemptId"] != liveAttemptID.String() || reqEvents[0]["statusBefore"] != RunStatusRunning ||
				reqEvents[0]["statusAfter"] != RunStatusCanceling || reqEvents[0]["epoch"] == nil {
				t.Fatalf("run.cancel_requested payload = %+v", reqEvents)
			}
			if len(lcEvents(t, st, tenant, liveSession, EventRunCanceled)) != 0 {
				t.Fatal("live stop wrote run.canceled")
			}
			replay, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-live", Reason: "stop",
				Scope: StopScope{Kind: StopScopeRun, RunID: &liveRun.Run.RunID},
			})
			if err != nil || !replay.Replayed || replay.StopID != stopLive.StopID || replay.Epoch != stopLive.Epoch ||
				len(replay.Targets) != 1 {
				t.Fatalf("stop replay = %+v err=%v", replay, err)
			}
			tr := replay.Targets[0]
			if tr.StatusBefore != RunStatusRunning || tr.StatusAfter != RunStatusCanceling || tr.Status != RunStatusCanceling {
				t.Fatalf("replayed target = %+v", tr)
			}
			if _, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-live",
				Scope: StopScope{Kind: StopScopeRun, RunID: &pendingRun.Run.RunID},
			}); !errors.Is(err, ErrStopRequestConflict) {
				t.Fatalf("reused request id with other scope = %v, want ErrStopRequestConflict", err)
			}

			// running + expired active attempt -> abandoned + canceled, attempt_expired.
			expiredSession, expiredCard := lcSessionWithCard(t, st, tenant)
			expiredRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: expiredSession, TaskID: expiredCard.TaskID})
			expiredAttemptID := uuid.New()
			lcSetRun(t, st, tenant, expiredRun.Run.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: expiredAttemptID, RunID: expiredRun.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: &past,
			})
			stopExpired, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-expired", Scope: StopScope{Kind: StopScopeRun, RunID: &expiredRun.Run.RunID},
			})
			if err != nil {
				t.Fatalf("stop expired: %v", err)
			}
			te := lcTargetsByRun(stopExpired)[expiredRun.Run.RunID]
			if te.StatusBefore != RunStatusRunning || te.StatusAfter != RunStatusCanceled || !te.Terminal ||
				te.AttemptID == nil || *te.AttemptID != expiredAttemptID {
				t.Fatalf("expired target = %+v", te)
			}
			attempts, _ = st.RunAttempts(ctx, tenant, expiredRun.Run.RunID)
			if len(attempts) != 1 || attempts[0].Status != AttemptStatusAbandoned || attempts[0].Outcome != "attempt_expired" ||
				attempts[0].EndedAt == nil {
				t.Fatalf("expired attempt = %+v", attempts)
			}
			ev = lcEvents(t, st, tenant, expiredSession, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeAttemptExpired || ev[0]["attemptId"] != expiredAttemptID.String() {
				t.Fatalf("expired canceled event = %+v", ev)
			}

			// running + no active attempt: latest historical attempt (max lease_epoch,
			// tie attempt_id) is snapshotted, never rewritten.
			histSession, histCard := lcSessionWithCard(t, st, tenant)
			histRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: histSession, TaskID: histCard.TaskID})
			lcSetRun(t, st, tenant, histRun.Run.RunID, RunStatusRunning, 2, nil)
			oldAttempt := uuid.MustParse("00000000-0000-0000-0000-000000000001")
			newAttempt := uuid.MustParse("00000000-0000-0000-0000-000000000002")
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: oldAttempt, RunID: histRun.Run.RunID, Owner: "w1", LeaseEpoch: 5,
				Status: AttemptStatusSettled, Outcome: "done",
			})
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: newAttempt, RunID: histRun.Run.RunID, Owner: "w2", LeaseEpoch: 4,
				Status: AttemptStatusFailed, Outcome: "boom",
			})
			stopHist, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-hist", Scope: StopScope{Kind: StopScopeRun, RunID: &histRun.Run.RunID},
			})
			if err != nil {
				t.Fatalf("stop historical: %v", err)
			}
			th := lcTargetsByRun(stopHist)[histRun.Run.RunID]
			if th.StatusAfter != RunStatusCanceled || th.AttemptID == nil || *th.AttemptID != oldAttempt {
				t.Fatalf("historical target = %+v, want snapshot of max lease_epoch %s", th, oldAttempt)
			}
			attempts, _ = st.RunAttempts(ctx, tenant, histRun.Run.RunID)
			if len(attempts) != 2 || attempts[0].AttemptID != newAttempt || attempts[0].Status != AttemptStatusFailed ||
				attempts[1].AttemptID != oldAttempt || attempts[1].Status != AttemptStatusSettled ||
				attempts[0].EndedAt != nil || attempts[1].EndedAt != nil {
				t.Fatalf("historical attempts were rewritten: %+v", attempts)
			}
			ev = lcEvents(t, st, tenant, histSession, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeAttemptTerminal {
				t.Fatalf("historical event = %+v, want attempt_terminal", ev)
			}

			// already canceling with no active attempt and a terminal historical
			// attempt: still a target, terminalizes canceled with attempt_terminal.
			cancelingSession, cancelingCard := lcSessionWithCard(t, st, tenant)
			cancelingRun, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: cancelingSession, TaskID: cancelingCard.TaskID})
			lcSetRun(t, st, tenant, cancelingRun.Run.RunID, RunStatusCanceling, 1, nil)
			cancelAttemptID := uuid.New()
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: cancelAttemptID, RunID: cancelingRun.Run.RunID, Owner: "w1", LeaseEpoch: 2,
				Status: AttemptStatusCanceled, Outcome: "canceled",
			})
			stopCanceling, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-canceling", Scope: StopScope{Kind: StopScopeRun, RunID: &cancelingRun.Run.RunID},
			})
			if err != nil {
				t.Fatalf("stop canceling: %v", err)
			}
			tc := lcTargetsByRun(stopCanceling)[cancelingRun.Run.RunID]
			if tc.StatusBefore != RunStatusCanceling || tc.StatusAfter != RunStatusCanceled || !tc.Terminal ||
				tc.AttemptID == nil || *tc.AttemptID != cancelAttemptID {
				t.Fatalf("canceling target = %+v", tc)
			}
			ev = lcEvents(t, st, tenant, cancelingSession, EventRunCanceled)
			if len(ev) != 1 || ev[0]["outcome"] != CancelOutcomeAttemptTerminal || ev[0]["statusBefore"] != RunStatusCanceling {
				t.Fatalf("canceling canceled event = %+v", ev)
			}
			if len(lcEvents(t, st, tenant, cancelingSession, EventRunCancelRequested)) != 0 {
				t.Fatal("attemptless canceling stop wrote run.cancel_requested")
			}

			// Missing scope resource is a typed 404.
			missing := uuid.New()
			if _, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "stop-missing", Scope: StopScope{Kind: StopScopeRun, RunID: &missing},
			}); !errors.Is(err, ErrStopScopeNotFound) {
				t.Fatalf("missing stop scope = %v, want ErrStopScopeNotFound", err)
			}
			if _, err := st.BeginStop(ctx, BeginStopRequest{TenantID: tenant, Scope: StopScope{Kind: StopScopeTenant}}); !errors.Is(err, ErrStopRequestIDRequired) {
				t.Fatalf("empty request id = %v, want ErrStopRequestIDRequired", err)
			}
		})
	}
}

func TestLifecycleStopScopesLineageAndFork(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)

			// Top-level turn 2 is its own root; a root stop of turn 1 never covers it.
			session, card := lcSessionWithCard(t, st, tenant)
			turn1, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			lcSetRun(t, st, tenant, turn1.Run.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: turn1.Run.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: ptrTime(time.Now().UTC().Add(time.Minute)),
			})
			if status, err := st.FinishRun(ctx, tenant, session, 0, nil, 3, 1); err != nil || status != RunDone {
				t.Fatalf("finish turn1 = %q err=%v", status, err)
			}
			turn2, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			if turn2.Run.RootRunID != turn2.Run.RunID || turn2.Run.ParentRunID != nil {
				t.Fatalf("turn2 lineage = %+v, want self root and nil parent", turn2.Run)
			}
			rootStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "root-turn1", Scope: StopScope{Kind: StopScopeRootRun, RunID: &turn1.Run.RunID},
			})
			if err != nil {
				t.Fatalf("root stop turn1: %v", err)
			}
			if len(rootStop.Targets) != 0 {
				t.Fatalf("root stop of finished turn1 targets = %+v, want none", rootStop.Targets)
			}
			if row, err := st.GetRunRecord(ctx, tenant, turn2.Run.RunID); err != nil || row.Status != RunStatusPending {
				t.Fatalf("turn2 after turn1 root stop = %+v err=%v", row, err)
			}

			// Build a parent -> child -> grandchild tree, a sibling child, and a fork.
			parentSession, parentCard := lcSessionWithCard(t, st, tenant)
			parentRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			rootID := parentRun.Run.RunID
			newChild := func() (uuid.UUID, TaskCardRow, RunRecord) {
				child := lcSession(t, st, tenant)
				childCard, err := st.EnsureTaskCard(ctx, tenant, child, "")
				if err != nil {
					t.Fatal(err)
				}
				ph, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
					TenantID: tenant, SessionID: child, TaskID: childCard.TaskID,
					Kind: RunKindSubagent, SpawnParentSessionID: parentSession,
					SpawnParentRunID: rootID, SpawnRootRunID: rootID,
				})
				if err != nil {
					t.Fatalf("spawn child: %v", err)
				}
				return child, childCard, ph
			}
			child1, child1Card, child1PH := newChild()
			// Attach + finish child1 placeholder, then create its later turn.
			if _, err := st.AttachSpawnInput(ctx, SpawnAttachRequest{TenantID: tenant, SessionID: child1, InputSeq: 1}); err != nil {
				t.Fatal(err)
			}
			lcSetRun(t, st, tenant, child1PH.RunID, RunStatusRunning, 1, nil)
			lcInsertAttempt(t, st, tenant, RunAttemptRecord{
				AttemptID: uuid.New(), RunID: child1PH.RunID, Owner: "w1", LeaseEpoch: 1,
				Status: AttemptStatusRunning, LeaseUntil: ptrTime(time.Now().UTC().Add(time.Minute)),
			})
			if status, err := st.FinishRun(ctx, tenant, child1, 1, nil, 3, 1); err != nil || status != RunDone {
				t.Fatalf("finish child1 placeholder = %q err=%v", status, err)
			}
			child1Later, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: child1, TaskID: child1Card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			if child1Later.Run.RootRunID != rootID || child1Later.Run.ParentRunID != nil {
				t.Fatalf("child1 later run lineage = %+v", child1Later.Run)
			}
			// Grandchild placeholder linked to child1's later run.
			grandchild := lcSession(t, st, tenant)
			grandchildCard, err := st.EnsureTaskCard(ctx, tenant, grandchild, "")
			if err != nil {
				t.Fatal(err)
			}
			grandchildPH, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
				TenantID: tenant, SessionID: grandchild, TaskID: grandchildCard.TaskID,
				Kind: RunKindSubagent, SpawnParentSessionID: child1,
				SpawnParentRunID: child1Later.Run.RunID, SpawnRootRunID: rootID,
			})
			if err != nil {
				t.Fatalf("spawn grandchild: %v", err)
			}
			// Sibling placeholder attached directly to the parent run.
			sibling, _, siblingPH := newChild()
			// Fork session: independent root, no spawn lineage.
			forkSession, forkCard := lcSessionWithCard(t, st, tenant)
			forkRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: forkSession, TaskID: forkCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			if forkRun.Run.RootRunID != forkRun.Run.RunID || forkRun.Run.ParentRunID != nil {
				t.Fatalf("fork run lineage = %+v", forkRun.Run)
			}

			// root_run scope on a non-root Run is a route mismatch.
			if _, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "root-mismatch", Scope: StopScope{Kind: StopScopeRootRun, RunID: &child1Later.Run.RunID},
			}); !errors.Is(err, ErrStopRouteMismatch) {
				t.Fatalf("non-root root_run stop = %v, want ErrStopRouteMismatch", err)
			}

			// session_subtree covers parent, child later turn, sibling placeholder,
			// and grandchild placeholder; it excludes the fork.
			subtreeStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: tenant, RequestID: "subtree", Scope: StopScope{Kind: StopScopeSessionSubtree, SessionID: &parentSession},
			})
			if err != nil {
				t.Fatalf("subtree stop: %v", err)
			}
			targets := lcTargetsByRun(subtreeStop)
			want := []uuid.UUID{rootID, child1Later.Run.RunID, siblingPH.RunID, grandchildPH.RunID}
			if len(targets) != len(want) {
				t.Fatalf("subtree targets = %+v, want %v", targets, want)
			}
			for _, id := range want {
				if _, ok := targets[id]; !ok {
					t.Fatalf("subtree targets miss %s: %+v", id, targets)
				}
			}
			if _, ok := targets[forkRun.Run.RunID]; ok {
				t.Fatal("subtree stop included the fork session's run")
			}
			if _, ok := targets[turn2.Run.RunID]; ok {
				t.Fatal("subtree stop included an unrelated session")
			}
			for _, sid := range []uuid.UUID{sibling, grandchild} {
				state, _ := st.GetSessionRunState(ctx, tenant, sid)
				if state.SpawnState != SpawnStateCanceled {
					t.Fatalf("spawn state of %s = %q, want canceled", sid, state.SpawnState)
				}
			}
			forkRow, _ := st.GetRunRecord(ctx, tenant, forkRun.Run.RunID)
			if forkRow.Status != RunStatusPending {
				t.Fatalf("fork run was stopped: %+v", forkRow)
			}

			// Session scope only covers that session, not children.
			sessionScopeTenant := lcTenant(t, st)
			sp, sc := lcSessionWithCard(t, st, sessionScopeTenant)
			sr, _ := st.CreateRun(ctx, CreateRunRequest{TenantID: sessionScopeTenant, SessionID: sp, TaskID: sc.TaskID})
			childSession := lcSession(t, st, sessionScopeTenant)
			childCard, err := st.EnsureTaskCard(ctx, sessionScopeTenant, childSession, "")
			if err != nil {
				t.Fatal(err)
			}
			childPH, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
				TenantID: sessionScopeTenant, SessionID: childSession, TaskID: childCard.TaskID,
				Kind: RunKindSubagent, SpawnParentSessionID: sp,
				SpawnParentRunID: sr.Run.RunID, SpawnRootRunID: sr.Run.RunID,
			})
			if err != nil {
				t.Fatalf("spawn child for session scope: %v", err)
			}
			sessionStop, err := st.BeginStop(ctx, BeginStopRequest{
				TenantID: sessionScopeTenant, RequestID: "session-scope", Scope: StopScope{Kind: StopScopeSession, SessionID: &sp},
			})
			if err != nil {
				t.Fatalf("session stop: %v", err)
			}
			stTargets := lcTargetsByRun(sessionStop)
			if len(stTargets) != 1 {
				t.Fatalf("session targets = %+v, want only parent run %s", stTargets, sr.Run.RunID)
			}
			if _, ok := stTargets[sr.Run.RunID]; !ok {
				t.Fatalf("session targets = %+v, missing %s", stTargets, sr.Run.RunID)
			}
			if childRow, err := st.GetRunRecord(ctx, sessionScopeTenant, childPH.RunID); err != nil || childRow.Status != RunStatusQueued {
				t.Fatalf("child placeholder after parent session stop = %+v err=%v, want queued", childRow, err)
			}
		})
	}
}

func TestLifecycleFailRunAdmission(t *testing.T) {
	for name, st := range lifecycleBackends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tenant := lcTenant(t, st)
			session, card := lcSessionWithCard(t, st, tenant)

			head, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			successor, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			failed, err := st.FailRunAdmission(ctx, tenant, head.Run.RunID, "memory_estimate_unavailable")
			if err != nil {
				t.Fatalf("fail admission: %v", err)
			}
			if failed.Status != RunStatusFailed || failed.LastError != "memory_estimate_unavailable" {
				t.Fatalf("failed run = %+v", failed)
			}
			state, _ := st.GetSessionRunState(ctx, tenant, session)
			if state.HeadRunID == nil || *state.HeadRunID != successor.Run.RunID {
				t.Fatalf("head after admission failure = %+v, want successor %s", state, successor.Run.RunID)
			}
			next, err := st.GetRunRecord(ctx, tenant, successor.Run.RunID)
			if err != nil || next.Status != RunStatusPending || next.QueueReason != "" {
				t.Fatalf("successor after admission failure = %+v err=%v", next, err)
			}
			if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM run_attempts WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2)),
					[]any{e.d.uuidArg(tenant), e.d.uuidArg(head.Run.RunID)}
			}); n != 0 {
				t.Fatalf("admission failure stamped %d attempts, want 0", n)
			}
			if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
				return fmt.Sprintf(`SELECT count(*) FROM events WHERE tenant_id = %s AND session_id = %s AND kind = 'run.finished'`, e.d.p(1), e.d.p(2)),
					[]any{e.d.uuidArg(tenant), e.d.uuidArg(session)}
			}); n != 0 {
				t.Fatalf("admission failure wrote %d run.finished events, want 0", n)
			}
			ev := lcEvents(t, st, tenant, session, EventRunAdmissionFailed)
			if len(ev) != 1 {
				t.Fatalf("run.admission_failed events = %d, want 1", len(ev))
			}
			if ev[0]["runId"] != head.Run.RunID.String() || ev[0]["taskId"] != card.TaskID.String() ||
				ev[0]["status"] != RunStatusFailed || ev[0]["outcome"] != "admission_unschedulable" ||
				ev[0]["reason"] != "memory_estimate_unavailable" {
				t.Fatalf("admission failure payload = %+v", ev[0])
			}
			if _, hasAttempt := ev[0]["attemptId"]; hasAttempt {
				t.Fatalf("admission failure payload fabricated attemptId: %+v", ev[0])
			}
			// Replay is idempotent.
			if replayed, err := st.FailRunAdmission(ctx, tenant, head.Run.RunID, "other"); err != nil || replayed.Status != RunStatusFailed {
				t.Fatalf("replay admission failure = %+v err=%v", replayed, err)
			}
			if len(lcEvents(t, st, tenant, session, EventRunAdmissionFailed)) != 1 {
				t.Fatal("replayed admission failure wrote a second event")
			}

			// Direct pending head with no queue row: fail clears the head.
			directSession, directCard := lcSessionWithCard(t, st, tenant)
			direct, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: directSession, TaskID: directCard.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.FailRunAdmission(ctx, tenant, direct.Run.RunID, "no_slot"); err != nil {
				t.Fatalf("direct admission failure: %v", err)
			}
			state, _ = st.GetSessionRunState(ctx, tenant, directSession)
			if state.HeadRunID != nil {
				t.Fatalf("head after direct admission failure = %+v, want nil", state)
			}
			if row, err := st.GetRunRecord(ctx, tenant, direct.Run.RunID); err != nil || row.Status != RunStatusFailed {
				t.Fatalf("direct failed run = %+v err=%v", row, err)
			}
		})
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

// TestLifecycleNewTablesRLSAndReadiness pins the tenant-boundary contract for
// the lifecycle tables: each new table is in the readiness table list (the
// store opened successfully and readiness passes), in rlsTenantTables, carries
// ENABLE+FORCE RLS with the tenant_isolation policy on PostgreSQL, and a
// tenant-scoped transaction cannot read or write another tenant's rows.
func TestLifecycleNewTablesRLSAndReadiness(t *testing.T) {
	st := tenancyStore(t)
	// Readiness requires the kernel and handoff boot migrations, exactly as a
	// running process applies them before serving.
	applyKernelSchema(t, st)
	applyHandoffSchema(t, st)
	ctx := context.Background()
	tables := []string{
		"runs", "run_attempts", "session_run_queue", "tenant_stop_epochs",
		"stop_batches", "run_cancels", "cu_action_ledger",
	}
	registered := make(map[string]bool, len(rlsTenantTables))
	for _, table := range rlsTenantTables {
		registered[table] = true
	}
	required := make(map[string]bool, len(requiredTables))
	for _, table := range requiredTables {
		required[table] = true
	}
	for _, table := range tables {
		if !registered[table] {
			t.Fatalf("%s is missing from rlsTenantTables", table)
		}
		if !required[table] {
			t.Fatalf("%s is missing from readiness requiredTables", table)
		}
		if !st.RLSEnabled() {
			continue
		}
		var enabled, forced bool
		var policies int
		if err := st.PoolForTest().QueryRow(ctx,
			`SELECT c.relrowsecurity, c.relforcerowsecurity,
			        (SELECT count(*) FROM pg_policy p
			          WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation')
			   FROM pg_class c WHERE c.oid = to_regclass($1)`, table).
			Scan(&enabled, &forced, &policies); err != nil {
			t.Fatalf("probe RLS on %s: %v", table, err)
		}
		if !enabled || !forced || policies != 1 {
			t.Fatalf("%s RLS enabled=%v forced=%v policies=%d, want true/true/1", table, enabled, forced, policies)
		}
	}
	if err := st.CheckReady(ctx); err != nil {
		t.Fatalf("readiness with lifecycle schema: %v", err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	ids := map[uuid.UUID]struct {
		session uuid.UUID
		run     uuid.UUID
	}{}
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if err := st.CreateTenant(ctx, tenant, "lifecycle-rls-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
		session, card := lcSessionWithCard(t, st, tenant)
		created, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: session, TaskID: card.TaskID})
		if err != nil {
			t.Fatalf("create run for RLS: %v", err)
		}
		ids[tenant] = struct {
			session uuid.UUID
			run     uuid.UUID
		}{session, created.Run.RunID}
	}
	if !st.RLSEnabled() {
		t.Skip("RLS is disabled for this store (KEEL_TEST_DSN cluster cannot create roles)")
	}
	if err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM runs WHERE tenant_id = $1`, tenantA).Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			t.Fatalf("tenant A sees %d own runs, want 1", n)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM runs WHERE tenant_id = $1`, tenantB).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatalf("tenant A sees %d foreign runs", n)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenantB).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatalf("tenant A sees %d foreign task cards", n)
		}
		return nil
	}); err != nil {
		t.Fatalf("tenant-scoped lifecycle read: %v", err)
	}
	if err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx, `INSERT INTO cu_action_ledger
			(tenant_id, task_id, logical_action_id, idempotency_key, state)
			VALUES ($1, $2, 'cross-tenant', 'rls-cross', 'unknown')`, tenantB, uuid.New())
		return err
	}); err == nil {
		t.Fatal("cross-tenant cu_action_ledger insert was accepted")
	}
}
