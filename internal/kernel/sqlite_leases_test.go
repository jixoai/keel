package kernel

// Fenced lease tests for the SQLite kernel store. They run in the default
// suite (`go test ./internal/kernel`). The PostgreSQL suite in
// kernel_test.go stays the full-contract reference; this file pins the same
// state machine over tenant files: claim scope/global fan-out, renew, expiry
// and steal, stale tokens, finish outcomes, release, find, concurrency,
// restart durability and tenant isolation.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

type sqliteLeaseFixture struct {
	ctx     context.Context
	path    string
	st      *store.Store
	log     *SQLiteStore
	tenant  uuid.UUID
	session uuid.UUID
}

func newSQLiteLeaseFixture(t *testing.T) *sqliteLeaseFixture {
	t.Helper()
	base := newSQLiteLogFixture(t)
	f := &sqliteLeaseFixture{
		ctx: base.ctx, path: base.path, st: base.st, log: base.log,
		tenant: base.tenant, session: base.session,
	}
	if err := f.st.EnqueueRun(f.ctx, f.tenant, f.session); err != nil {
		t.Fatalf("enqueue run: %v", err)
	}
	return f
}

func (f *sqliteLeaseFixture) scope() Scope {
	return Scope{TenantID: f.tenant, SessionID: f.session}
}

func (f *sqliteLeaseFixture) claim(t *testing.T, scope Scope, owner string, ttl time.Duration) Lease {
	t.Helper()
	lease, err := f.log.ClaimScope(f.ctx, scope, owner, ttl)
	if err != nil {
		t.Fatalf("claim scope %s: %v", owner, err)
	}
	return lease
}

func (f *sqliteLeaseFixture) claimErr(scope Scope, owner string, ttl time.Duration) error {
	_, err := f.log.ClaimScope(f.ctx, scope, owner, ttl)
	return err
}

func (f *sqliteLeaseFixture) find(t *testing.T, scope Scope) LeaseState {
	t.Helper()
	state, err := f.log.FindLease(f.ctx, scope)
	if err != nil {
		t.Fatalf("find lease: %v", err)
	}
	return state
}

func (f *sqliteLeaseFixture) runRow(t *testing.T, scope Scope) store.Run {
	t.Helper()
	run, err := f.st.GetRun(f.ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	return run
}

// pendingInput reads the durable unread-input flag (store.Run does not expose
// it).
func (f *sqliteLeaseFixture) pendingInput(t *testing.T, scope Scope) bool {
	t.Helper()
	pending, _, _ := f.runReadState(t, scope)
	return pending
}

// runReadState reads the three durable read facts the lease path maintains.
func (f *sqliteLeaseFixture) runReadState(t *testing.T, scope Scope) (pending bool, cursor, watermark int64) {
	t.Helper()
	var flag int64
	if err := f.st.TenantRead(f.ctx, scope.TenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT pending_input, cursor_seq, read_watermark FROM runs
			 WHERE tenant_id = ?1 AND session_id = ?2`,
			scope.TenantID.String(), scope.SessionID.String()).Scan(&flag, &cursor, &watermark)
	}); err != nil {
		t.Fatalf("read run state: %v", err)
	}
	return flag != 0, cursor, watermark
}

func (f *sqliteLeaseFixture) enqueue(t *testing.T, scope Scope) {
	t.Helper()
	if err := f.st.EnqueueRun(f.ctx, scope.TenantID, scope.SessionID); err != nil {
		t.Fatalf("enqueue run: %v", err)
	}
}

// newTenantSession creates a tenant with one session and one pending run.
func (f *sqliteLeaseFixture) newTenantSession(t *testing.T, name string) Scope {
	t.Helper()
	tenantID, sessionID := uuid.New(), uuid.New()
	if created, err := f.st.CreateTenantReport(f.ctx, tenantID, name); err != nil || !created {
		t.Fatalf("create tenant %s: created=%v err=%v", name, created, err)
	}
	if err := f.st.CreateSession(f.ctx, tenantID, sessionID); err != nil {
		t.Fatalf("create session %s: %v", name, err)
	}
	if err := f.st.EnqueueRun(f.ctx, tenantID, sessionID); err != nil {
		t.Fatalf("enqueue %s: %v", name, err)
	}
	return Scope{TenantID: tenantID, SessionID: sessionID}
}

// newSessionInTenant creates another session (with a pending run) in an
// existing tenant.
func (f *sqliteLeaseFixture) newSessionInTenant(t *testing.T, tenantID uuid.UUID) Scope {
	t.Helper()
	sessionID := uuid.New()
	if err := f.st.CreateSession(f.ctx, tenantID, sessionID); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := f.st.EnqueueRun(f.ctx, tenantID, sessionID); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	return Scope{TenantID: tenantID, SessionID: sessionID}
}

func (f *sqliteLeaseFixture) appendUser(t *testing.T, scope Scope, text string) int64 {
	t.Helper()
	return f.appendUserPayload(t, scope, sqliteUserPayload(t, text))
}

// appendGuide appends a guide-delivery user.message: it joins the head Run in
// pending/running rather than creating a queued successor Run.
func (f *sqliteLeaseFixture) appendGuide(t *testing.T, scope Scope, text string) int64 {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"text": text, "delivery": DeliveryGuide})
	if err != nil {
		t.Fatalf("encode guide payload: %v", err)
	}
	return f.appendUserPayload(t, scope, payload)
}

func (f *sqliteLeaseFixture) appendUserPayload(t *testing.T, scope Scope, payload json.RawMessage) int64 {
	t.Helper()
	txn, err := f.log.BeginSession(f.ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	seq, err := txn.Append(f.ctx, KindUserMessage, payload, "")
	if err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := txn.Commit(f.ctx); err != nil {
		t.Fatalf("commit user: %v", err)
	}
	return seq
}

func (f *sqliteLeaseFixture) appendAssistantRaw(t *testing.T, scope Scope, payload json.RawMessage) int64 {
	t.Helper()
	txn, err := f.log.BeginSession(f.ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	seq, err := txn.Append(f.ctx, KindAssistantMessage, payload, "")
	if err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	if err := txn.Commit(f.ctx); err != nil {
		t.Fatalf("commit assistant: %v", err)
	}
	return seq
}

func (f *sqliteLeaseFixture) execTenant(t *testing.T, tenantID uuid.UUID, query string, args ...any) {
	t.Helper()
	if err := f.st.TenantScoped(f.ctx, tenantID, func(tx store.TenantTx) error {
		_, err := tx.Exec(f.ctx, query, args...)
		return err
	}); err != nil {
		t.Fatalf("tenant exec: %v", err)
	}
}

// expire forces the lease past its deadline in both rows (authority and
// mirror), keeping the owner/epoch so a stale token still compares equal.
func (f *sqliteLeaseFixture) expire(t *testing.T, scope Scope, token OwnerToken) {
	t.Helper()
	past := time.Now().Add(-time.Minute).UnixMicro()
	f.execTenant(t, scope.TenantID,
		`UPDATE sessions SET lease_until = ?3
		 WHERE tenant_id = ?1 AND session_id = ?2 AND owner = ?4 AND owner_epoch = ?5`,
		scope.TenantID.String(), scope.SessionID.String(), past, token.Owner, token.Epoch)
	f.execTenant(t, scope.TenantID,
		`UPDATE run_attempts SET lease_until = ?3
		 WHERE tenant_id = ?1 AND status IN ('running', 'canceling')
		   AND run_id = (SELECT s.head_run_id FROM sessions s
		                  WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		scope.TenantID.String(), scope.SessionID.String(), past)
}

func (f *sqliteLeaseFixture) setRunUpdatedAt(t *testing.T, scope Scope, micros int64) {
	t.Helper()
	f.execTenant(t, scope.TenantID,
		`UPDATE runs SET updated_at = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), micros)
}

func (f *sqliteLeaseFixture) markExternal(t *testing.T, scope Scope) {
	t.Helper()
	f.execTenant(t, scope.TenantID,
		`UPDATE sessions SET state_owner = 'external' WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String())
}

func sqliteAssistantPayload(t *testing.T, text string, extra map[string]any) json.RawMessage {
	t.Helper()
	doc := map[string]any{
		"role":    "assistant",
		"content": []map[string]any{{"type": "text", "text": text}},
	}
	for key, value := range extra {
		doc[key] = value
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSQLiteLeaseClaimScopeFind(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	state := f.find(t, scope)
	if state.Found || state.Live || state.Lease.Token.Owner != "" || state.Lease.Token.Epoch != 0 {
		t.Fatalf("fresh lease state = %+v, want Found=false Live=false empty token", state)
	}

	lease := f.claim(t, scope, "runtime-a", time.Minute)
	if lease.Scope != scope || lease.Token.Owner != "runtime-a" || lease.Token.Epoch != 1 {
		t.Fatalf("lease = %+v", lease)
	}
	if !lease.Until.After(time.Now()) || lease.PendingInput || lease.ReadWatermark != 0 || lease.Reclaimed {
		t.Fatalf("lease fields = %+v", lease)
	}
	state = f.find(t, scope)
	if !state.Found || !state.Live || state.Lease.Token != lease.Token || !state.Lease.Until.Equal(lease.Until) {
		t.Fatalf("find after claim = %+v", state)
	}
	run := f.runRow(t, scope)
	if run.Status != RunStatusRunning || run.Attempts != 1 || run.CursorSeq != 0 {
		t.Fatalf("run after claim = %+v", run)
	}

	// A live lease is held: another owner is refused and nothing is rewritten.
	if err := f.claimErr(scope, "runtime-b", time.Minute); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("second claim = %v, want ErrLeaseHeld", err)
	}
	if run = f.runRow(t, scope); run.Attempts != 1 {
		t.Fatalf("refused claim changed attempts: %+v", run)
	}

	// Kernel.LeaseState sees the same authority.
	k := New(f.log, Options{})
	kstate, err := k.LeaseState(ctx, scope)
	if err != nil || !kstate.Found || !kstate.Live || kstate.Lease.Token != lease.Token {
		t.Fatalf("kernel lease state = %+v err=%v", kstate, err)
	}
	if _, err := k.LeaseState(ctx, Scope{TenantID: scope.TenantID, SessionID: uuid.New()}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("kernel lease state missing session = %v, want ErrNotFound", err)
	}

	// A session that never had a run row is not claimable.
	bare := Scope{TenantID: f.tenant, SessionID: uuid.New()}
	if err := f.st.CreateSession(ctx, bare.TenantID, bare.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := f.claimErr(bare, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("claim without run = %v, want ErrNoRunnable", err)
	}
	// Unknown session and uncatalogued tenant are indistinguishable.
	if err := f.claimErr(Scope{TenantID: f.tenant, SessionID: uuid.New()}, "runtime-a", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim unknown session = %v, want ErrNotFound", err)
	}
	unknownTenant := Scope{TenantID: uuid.New(), SessionID: f.session}
	if err := f.claimErr(unknownTenant, "runtime-a", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim unknown tenant = %v, want ErrNotFound", err)
	}
	if state := f.find(t, unknownTenant); state.Found || state.Live {
		t.Fatalf("find unknown tenant = %+v", state)
	}
}

func TestSQLiteLeaseClaimRefusesLiveMirror(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	scope := f.scope()

	leaseA := f.claim(t, scope, "runtime-a", time.Minute)
	// Divergent state: the authority lease already lapsed but the runs mirror
	// still says the run is held live. The claim must fail closed.
	f.execTenant(t, scope.TenantID,
		`UPDATE sessions SET lease_until = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), time.Now().Add(-time.Minute).UnixMicro())

	if err := f.claimErr(scope, "runtime-b", time.Minute); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("claim with live mirror = %v, want ErrLeaseHeld", err)
	}
	if run := f.runRow(t, scope); run.Attempts != 1 || run.Status != RunStatusRunning {
		t.Fatalf("refused claim modified run: %+v", run)
	}
	state := f.find(t, scope)
	if state.Live || state.Lease.Token != leaseA.Token {
		t.Fatalf("refused claim changed authority: %+v", state)
	}
}

func TestSQLiteLeaseRenewAndExpiry(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	lease := f.claim(t, scope, "runtime-a", time.Minute)
	renewed, err := f.log.RenewLease(ctx, lease, 2*time.Minute)
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if renewed.Token != lease.Token || !renewed.Until.After(lease.Until) {
		t.Fatalf("renewed = %+v, want same token and a later deadline", renewed)
	}
	if state := f.find(t, scope); !state.Live || !state.Lease.Until.Equal(renewed.Until) {
		t.Fatalf("state after renew = %+v", state)
	}

	// Wrong owner or epoch is a stale token; the live lease is untouched.
	if _, err := f.log.RenewLease(ctx, Lease{Scope: scope, Token: OwnerToken{Owner: "runtime-b", Epoch: renewed.Token.Epoch}}, time.Minute); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("renew other owner = %v, want ErrStaleEpoch", err)
	}
	if _, err := f.log.RenewLease(ctx, Lease{Scope: scope, Token: OwnerToken{Owner: renewed.Token.Owner, Epoch: renewed.Token.Epoch + 1}}, time.Minute); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("renew wrong epoch = %v, want ErrStaleEpoch", err)
	}

	// Expiry alone invalidates renewal: the record exists and the token matches,
	// but the deadline passed.
	f.expire(t, scope, renewed.Token)
	if state := f.find(t, scope); !state.Found || state.Live {
		t.Fatalf("expired state = %+v, want Found=true Live=false", state)
	}
	if _, err := f.log.RenewLease(ctx, renewed, time.Minute); !errors.Is(err, ErrLeaseExpired) {
		t.Fatalf("renew expired = %v, want ErrLeaseExpired", err)
	}

	// A released (or finished) session has no record: the token is lost. The
	// expired claim above cannot be released (checkToken rejects an expired
	// lease), so use a fresh session.
	other := f.newSessionInTenant(t, f.tenant)
	fresh := f.claim(t, other, "runtime-a", time.Minute)
	if err := f.log.ReleaseLease(ctx, other, fresh.Token); err != nil {
		t.Fatalf("release fresh claim: %v", err)
	}
	if _, err := f.log.RenewLease(ctx, fresh, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("renew after release = %v, want ErrLeaseLost", err)
	}
	if _, err := f.log.RenewLease(ctx, Lease{Scope: Scope{TenantID: uuid.New(), SessionID: uuid.New()}, Token: renewed.Token}, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("renew unknown session = %v, want ErrNotFound", err)
	}
}

func TestSQLiteLeaseRealTimeExpiry(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	lease := f.claim(t, scope, "runtime-a", 25*time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if state := f.find(t, scope); !state.Live {
			if _, err := f.log.RenewLease(ctx, lease, time.Minute); !errors.Is(err, ErrLeaseExpired) {
				t.Fatalf("renew after real expiry = %v, want ErrLeaseExpired", err)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("25ms lease never expired")
}

func TestSQLiteLeaseStealAfterExpiry(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	leaseA := f.claim(t, scope, "runtime-a", time.Minute)
	f.expire(t, scope, leaseA.Token)

	leaseB := f.claim(t, scope, "runtime-b", time.Minute)
	if leaseB.Token.Epoch != leaseA.Token.Epoch+1 {
		t.Fatalf("epoch %d, want %d", leaseB.Token.Epoch, leaseA.Token.Epoch+1)
	}
	if !leaseB.Reclaimed {
		t.Fatalf("takeover did not report Reclaimed: %+v", leaseB)
	}
	if run := f.runRow(t, scope); run.Attempts != 2 || run.Status != RunStatusRunning {
		t.Fatalf("run after takeover = %+v", run)
	}

	// The drained owner is a zombie on every lease verb and its commit.
	if _, err := f.log.RenewLease(ctx, leaseA, time.Minute); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale renew = %v, want ErrStaleEpoch", err)
	}
	if err := f.log.FinishLease(ctx, FinishRequest{Lease: leaseA}); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale finish = %v, want ErrStaleEpoch", err)
	}
	if err := f.log.ReleaseLease(ctx, scope, leaseA.Token); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale release = %v, want ErrStaleEpoch", err)
	}
	state := f.find(t, scope)
	if !state.Live || state.Lease.Token != leaseB.Token {
		t.Fatalf("stale verbs damaged B's claim: %+v", state)
	}

	k := New(f.log, Options{})
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindAssistantMessage, Token: leaseA.Token, GenerationID: "g-a",
		Payload: assistantPayload("late"),
	}); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale commit = %v, want ErrStaleEpoch", err)
	}
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindAssistantMessage, Token: leaseB.Token, GenerationID: "g-b",
		Payload: assistantPayload("mine"),
	}); err != nil {
		t.Fatalf("current owner commit: %v", err)
	}
}

func TestSQLiteLeaseFinishOutcomes(t *testing.T) {
	t.Run("clean finish settles done", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()
		lease := f.claim(t, scope, "runtime-a", time.Minute)

		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: 0}); err != nil {
			t.Fatalf("finish: %v", err)
		}
		run := f.runRow(t, scope)
		if run.Status != RunStatusDone || run.CursorSeq != 0 || run.Attempts != 1 || run.LastError != "" {
			t.Fatalf("run after clean finish = %+v", run)
		}
		state := f.find(t, scope)
		if state.Found || state.Live {
			t.Fatalf("lease survived finish: %+v", state)
		}
		// The last holder remains readable on a settled row.
		if state.Lease.Token != lease.Token {
			t.Fatalf("settled token = %+v, want %+v", state.Lease.Token, lease.Token)
		}
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease}); !errors.Is(err, ErrLeaseLost) {
			t.Fatalf("second finish = %v, want ErrLeaseLost", err)
		}
		if err := f.claimErr(scope, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
			t.Fatalf("claim of a done run = %v, want ErrNoRunnable", err)
		}
	})

	t.Run("newer input requeues and claim delivers it", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()
		lease := f.claim(t, scope, "runtime-a", time.Minute)
		seq := f.appendGuide(t, scope, "mid-run")

		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: 0}); err != nil {
			t.Fatalf("finish: %v", err)
		}
		run := f.runRow(t, scope)
		if run.Status != RunStatusPending || !f.pendingInput(t, scope) {
			t.Fatalf("run with newer input = %+v, want pending+pending_input", run)
		}
		next := f.claim(t, scope, "runtime-a", time.Minute)
		if !next.PendingInput || next.ReadWatermark != 0 {
			t.Fatalf("next claim = %+v, want PendingInput=true watermark=0", next)
		}
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: next, Cursor: seq, ReadThrough: seq}); err != nil {
			t.Fatalf("finish after reading: %v", err)
		}
		run = f.runRow(t, scope)
		if run.Status != RunStatusDone || f.pendingInput(t, scope) || run.CursorSeq != seq {
			t.Fatalf("run after reading input = %+v", run)
		}
	})

	t.Run("failed attempts retry then exhaust", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()

		lease := f.claim(t, scope, "runtime-a", time.Minute)
		boom := errors.New("boom")
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Err: boom, MaxAttempts: 5}); err != nil {
			t.Fatalf("finish under budget: %v", err)
		}
		run := f.runRow(t, scope)
		if run.Status != RunStatusPending || !f.pendingInput(t, scope) || run.LastError != "boom" {
			t.Fatalf("run under attempt budget = %+v", run)
		}
		lease = f.claim(t, scope, "runtime-a", time.Minute)
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Err: boom, MaxAttempts: 2}); err != nil {
			t.Fatalf("finish over budget: %v", err)
		}
		run = f.runRow(t, scope)
		if run.Status != RunStatusFailed || run.Attempts != 2 || run.LastError != "boom" {
			t.Fatalf("run over attempt budget = %+v", run)
		}
		if err := f.claimErr(scope, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
			t.Fatalf("claim of a failed run = %v, want ErrNoRunnable", err)
		}
	})

	t.Run("cancelled attempt is terminal", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()
		lease := f.claim(t, scope, "runtime-a", time.Minute)

		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Err: context.Canceled, Cancelled: true, MaxAttempts: 5}); err != nil {
			t.Fatalf("cancel finish: %v", err)
		}
		run := f.runRow(t, scope)
		if run.Status != RunStatusFailed || run.LastError != context.Canceled.Error() {
			t.Fatalf("cancelled run = %+v, want failed", run)
		}
	})

	t.Run("proven read-through answers consumed input", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()
		lease := f.claim(t, scope, "runtime-a", time.Minute)
		_ = f.appendAssistantRaw(t, scope, sqliteAssistantPayload(t, "start", nil))
		guide := f.appendGuide(t, scope, "guide")
		answer := f.appendAssistantRaw(t, scope, sqliteAssistantPayload(t, "answer", map[string]any{
			"inputSeqs": []int64{guide}, "stopReason": "end_turn",
		}))
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: answer, ReadThrough: 1}); err != nil {
			t.Fatalf("finish: %v", err)
		}
		run := f.runRow(t, scope)
		if run.Status != RunStatusDone || f.pendingInput(t, scope) {
			t.Fatalf("input listed in inputSeqs is answered: %+v", run)
		}
	})

	t.Run("terminal stopReason leaves input unread", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()
		lease := f.claim(t, scope, "runtime-a", time.Minute)
		_ = f.appendAssistantRaw(t, scope, sqliteAssistantPayload(t, "start", nil))
		guide := f.appendGuide(t, scope, "guide")
		answer := f.appendAssistantRaw(t, scope, sqliteAssistantPayload(t, "failed", map[string]any{
			"inputSeqs": []int64{guide}, "stopReason": "error",
		}))
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: answer, ReadThrough: 1}); err != nil {
			t.Fatalf("finish: %v", err)
		}
		run := f.runRow(t, scope)
		if run.Status != RunStatusPending || !f.pendingInput(t, scope) {
			t.Fatalf("aborted answer must leave the input unread: %+v", run)
		}
	})

	t.Run("cursor never rewinds", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		ctx := f.ctx
		scope := f.scope()
		lease := f.claim(t, scope, "runtime-a", time.Minute)
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: 5, Err: errors.New("boom"), MaxAttempts: 5}); err != nil {
			t.Fatalf("finish: %v", err)
		}
		lease = f.claim(t, scope, "runtime-a", time.Minute)
		if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: 1, ReadThrough: 1}); err != nil {
			t.Fatalf("finish low cursor: %v", err)
		}
		if run := f.runRow(t, scope); run.CursorSeq != 5 {
			t.Fatalf("cursor rewound: %+v", run)
		}
	})
}

// TestSQLiteLeaseReadWatermarkRegression pins the P1 review finding: the first
// attempt loads seq1, input seq2 arrives while it runs, and it finishes with
// Cursor=3/ReadThrough=1. The finish must store cursor_seq=3 and
// read_watermark=1 independently, and the next claim must deliver
// PendingInput=true + ReadWatermark=1 (not the cursor). That is exactly the
// state the runner's owedTurn rule reads: the answer only references seq1, so
// seq2 is still owed.
func TestSQLiteLeaseReadWatermarkRegression(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()
	lease := f.claim(t, scope, "runtime-a", time.Minute)

	loaded := f.appendGuide(t, scope, "loaded")
	arrived := f.appendGuide(t, scope, "arrived")
	if loaded != 2 || arrived != 3 {
		t.Fatalf("setup seqs = loaded %d arrived %d, want 2/3 (seq 1 is the initial task.created)", loaded, arrived)
	}
	cursor := f.appendAssistantRaw(t, scope, sqliteAssistantPayload(t, "answer", map[string]any{
		"inputSeqs": []int64{loaded}, "stopReason": "end_turn",
	}))
	if cursor != 4 {
		t.Fatalf("cursor = %d, want 4", cursor)
	}

	if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Cursor: cursor, ReadThrough: loaded}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	pending, gotCursor, watermark := f.runReadState(t, scope)
	if !pending {
		t.Fatal("input seq2 arrived after the read point and must stay pending")
	}
	if gotCursor != cursor {
		t.Fatalf("cursor_seq = %d, want %d", gotCursor, cursor)
	}
	if watermark != loaded {
		t.Fatalf("read_watermark = %d, want %d (the cursor must not be folded in)", watermark, loaded)
	}
	if run := f.runRow(t, scope); run.Status != RunStatusPending || run.CursorSeq != cursor {
		t.Fatalf("run after finish = %+v, want pending cursor=%d", run, cursor)
	}

	next := f.claim(t, scope, "runtime-a", time.Minute)
	if !next.PendingInput {
		t.Fatalf("next claim = %+v, want PendingInput=true", next)
	}
	if next.ReadWatermark != loaded {
		t.Fatalf("next claim ReadWatermark = %d, want %d (not the cursor %d)", next.ReadWatermark, loaded, cursor)
	}
	if next.ReadWatermark == cursor {
		t.Fatalf("next claim delivered cursor_seq as the read point: %+v", next)
	}

	// The successor answers both inputs; the proven read point advances
	// independently of the cursor and the run settles done.
	answer := f.appendAssistantRaw(t, scope, sqliteAssistantPayload(t, "final", map[string]any{
		"inputSeqs": []int64{loaded, arrived}, "stopReason": "end_turn",
	}))
	if err := f.log.FinishLease(ctx, FinishRequest{Lease: next, Cursor: answer, ReadThrough: arrived}); err != nil {
		t.Fatalf("finish successor: %v", err)
	}
	pending, gotCursor, watermark = f.runReadState(t, scope)
	if pending || gotCursor != answer || watermark != arrived {
		t.Fatalf("final run state = pending=%v cursor=%d watermark=%d, want false/%d/%d",
			pending, gotCursor, watermark, answer, arrived)
	}
	if run := f.runRow(t, scope); run.Status != RunStatusDone {
		t.Fatalf("status after successor = %s, want done", run.Status)
	}
}

func TestSQLiteLeaseReclaimAfterRequeue(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	first := f.claim(t, scope, "runtime-a", time.Minute)
	seq := f.appendGuide(t, scope, "mid-run")
	if err := f.log.FinishLease(ctx, FinishRequest{Lease: first, Cursor: 0}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if run := f.runRow(t, scope); run.Status != RunStatusPending {
		t.Fatalf("run after requeue = %+v, want pending", run)
	}

	second := f.claim(t, scope, "runtime-b", time.Minute)
	if second.Token.Epoch != first.Token.Epoch+1 || second.Reclaimed || second.Token.Owner != "runtime-b" {
		t.Fatalf("re-claim = %+v, want epoch+1 by runtime-b and Reclaimed=false", second)
	}
	if !second.PendingInput {
		t.Fatalf("re-claim = %+v, want PendingInput=true", second)
	}
	if run := f.runRow(t, scope); run.Attempts != 2 || run.Status != RunStatusRunning {
		t.Fatalf("run after re-claim = %+v", run)
	}
	if err := f.log.FinishLease(ctx, FinishRequest{Lease: second, Cursor: seq, ReadThrough: seq}); err != nil {
		t.Fatalf("finish re-claim: %v", err)
	}
	if run := f.runRow(t, scope); run.Status != RunStatusDone || run.Attempts != 2 {
		t.Fatalf("run after re-claim finish = %+v", run)
	}
}

func TestSQLiteLeaseFinishPersistsLoadout(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()
	lease := f.claim(t, scope, "runtime-a", time.Minute)

	// The claim pins the loadout it is running under.
	if err := f.log.PinRunLoadout(ctx, lease, "default", 2); err != nil {
		t.Fatalf("pin loadout: %v", err)
	}
	pin, found, err := f.log.ReadRunPin(ctx, scope)
	if err != nil || !found || pin.LoadoutID != "default" || pin.LoadoutRevision != 2 {
		t.Fatalf("pin after PinRunLoadout = %+v found=%v err=%v", pin, found, err)
	}

	// The settle records the loadout identity in the same transaction. A zero
	// id/revision/generation keeps the pinned values; the owner epoch is always
	// refreshed from the settled token.
	if err := f.log.FinishLease(ctx, FinishRequest{
		Lease:   lease,
		Loadout: RunLoadout{ID: "default", Revision: 3, Generation: 4, OwnerEpoch: lease.Token.Epoch},
	}); err != nil {
		t.Fatalf("finish with loadout: %v", err)
	}
	pin, found, err = f.log.ReadRunPin(ctx, scope)
	if err != nil || !found {
		t.Fatalf("run pin after finish = %+v found=%v err=%v", pin, found, err)
	}
	if pin.Status != RunStatusDone || pin.LoadoutID != "default" || pin.LoadoutRevision != 3 ||
		pin.LoadoutGeneration != 4 || pin.LoadoutOwnerEpoch != lease.Token.Epoch {
		t.Fatalf("settled loadout = %+v, want done default/3/4 epoch %d", pin, lease.Token.Epoch)
	}

	// OwnerEpoch alone is the kernel's fence echo, not a pin: Kernel.Finish
	// fills it on every call and must not be mistaken for a zero snapshot.
	f.enqueue(t, scope)
	lease = f.claim(t, scope, "runtime-a", time.Minute)
	if err := f.log.PinRunLoadout(ctx, lease, "tenant-loadout", 7); err != nil {
		t.Fatalf("pin second attempt: %v", err)
	}
	k := New(f.log, Options{})
	if err := k.Finish(ctx, FinishRequest{Lease: lease}); err != nil {
		t.Fatalf("kernel finish (fence-echo loadout only): %v", err)
	}
	pin, found, err = f.log.ReadRunPin(ctx, scope)
	if err != nil || !found {
		t.Fatalf("run pin after kernel finish = %+v found=%v err=%v", pin, found, err)
	}
	// A zero FinishRequest.Loadout keeps the pinned id/revision/generation
	// (PG recordRunLoadoutLocked's COALESCE) and refreshes the epoch.
	if pin.LoadoutID != "tenant-loadout" || pin.LoadoutRevision != 7 || pin.LoadoutGeneration != 0 {
		t.Fatalf("zero loadout finish dropped the pin: %+v", pin)
	}
	if pin.LoadoutOwnerEpoch != lease.Token.Epoch {
		t.Fatalf("settle epoch = %d, want %d", pin.LoadoutOwnerEpoch, lease.Token.Epoch)
	}
}

// TestSQLiteLeaseClaimClearsLoadoutPin pins PG's claim rule: a new claim
// invalidates the previous owner's pin before the new owner writes its own.
func TestSQLiteLeaseClaimClearsLoadoutPin(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	lease := f.claim(t, scope, "runtime-a", time.Minute)
	if err := f.log.PinRunLoadout(ctx, lease, "old-loadout", 9); err != nil {
		t.Fatalf("pin: %v", err)
	}
	if err := f.log.ReleaseLease(ctx, scope, lease.Token); err != nil {
		t.Fatalf("release: %v", err)
	}
	// Release (like PG settleLocked) leaves the old pin in place; the next
	// claim is what invalidates it.
	pin, found, err := f.log.ReadRunPin(ctx, scope)
	if err != nil || !found || pin.LoadoutID != "old-loadout" || pin.LoadoutRevision != 9 {
		t.Fatalf("pin after release = %+v found=%v err=%v", pin, found, err)
	}
	next := f.claim(t, scope, "runtime-b", time.Minute)
	if next.Token.Epoch != lease.Token.Epoch+1 {
		t.Fatalf("re-claim token = %+v", next.Token)
	}
	pin, found, err = f.log.ReadRunPin(ctx, scope)
	if err != nil || !found {
		t.Fatalf("pin after re-claim = %+v found=%v err=%v", pin, found, err)
	}
	if pin.LoadoutID != "" || pin.LoadoutRevision != 0 || pin.LoadoutGeneration != 0 || pin.LoadoutOwnerEpoch != 0 {
		t.Fatalf("new claim inherited the old pin: %+v", pin)
	}
	if pin.Status != RunStatusRunning || pin.Owner != "runtime-b" || pin.Epoch != next.Token.Epoch {
		t.Fatalf("run pin after re-claim = %+v", pin)
	}
}

func TestSQLiteLeaseRelease(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	leaseA := f.claim(t, scope, "runtime-a", time.Minute)
	if err := f.log.ReleaseLease(ctx, scope, leaseA.Token); err != nil {
		t.Fatalf("release: %v", err)
	}
	run := f.runRow(t, scope)
	if run.Status != RunStatusPending || run.Attempts != 1 {
		t.Fatalf("run after release = %+v, want pending attempts=1", run)
	}
	if state := f.find(t, scope); state.Found || state.Live {
		t.Fatalf("lease survived release: %+v", state)
	}
	if err := f.log.ReleaseLease(ctx, scope, leaseA.Token); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("second release = %v, want ErrLeaseLost", err)
	}

	leaseB := f.claim(t, scope, "runtime-b", time.Minute)
	if leaseB.Token.Epoch != leaseA.Token.Epoch+1 || leaseB.Reclaimed {
		t.Fatalf("claim after release = %+v (want epoch+1, Reclaimed=false)", leaseB)
	}
	if err := f.log.ReleaseLease(ctx, scope, leaseA.Token); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale release = %v, want ErrStaleEpoch", err)
	}
	if state := f.find(t, scope); !state.Live || state.Lease.Token != leaseB.Token {
		t.Fatalf("stale release damaged B: %+v", state)
	}

	unknown := Scope{TenantID: uuid.New(), SessionID: uuid.New()}
	if err := f.log.ReleaseLease(ctx, unknown, leaseB.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("release unknown = %v, want ErrNotFound", err)
	}
	if err := f.log.ReleaseLease(ctx, scope, leaseB.Token); err != nil {
		t.Fatalf("release b: %v", err)
	}

	// Unread input survives the release and is delivered to the next claimant.
	lease := f.claim(t, scope, "runtime-a", time.Minute)
	_ = f.appendUser(t, scope, "pending")
	if err := f.log.FinishLease(ctx, FinishRequest{Lease: lease, Err: errors.New("boom"), MaxAttempts: 5}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	lease = f.claim(t, scope, "runtime-a", time.Minute)
	if !lease.PendingInput {
		t.Fatalf("claim after failed finish = %+v, want PendingInput", lease)
	}
	if err := f.log.ReleaseLease(ctx, scope, lease.Token); err != nil {
		t.Fatalf("release with pending input: %v", err)
	}
	if run := f.runRow(t, scope); !f.pendingInput(t, scope) {
		t.Fatalf("release dropped pending_input: %+v", run)
	}
}

func TestSQLiteLeaseGlobalFanOut(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx

	tenantA := f.tenant
	older := f.scope()
	middle := f.newSessionInTenant(t, tenantA)
	newer := f.newTenantSession(t, "lease-tenant-b")
	f.setRunUpdatedAt(t, older, 1000)
	f.setRunUpdatedAt(t, middle, 1500)
	f.setRunUpdatedAt(t, newer, 2000)

	claimed := make([]Lease, 0, 3)
	for i := 0; i < 3; i++ {
		lease, err := f.log.ClaimLease(ctx, fmt.Sprintf("runtime-%d", i), time.Minute)
		if err != nil {
			t.Fatalf("global claim %d: %v", i, err)
		}
		claimed = append(claimed, lease)
	}
	want := []Scope{older, middle, newer}
	for i, lease := range claimed {
		if lease.Scope != want[i] {
			t.Fatalf("claim order[%d] = %s, want %s (all: %+v)", i, lease.Scope, want[i], claimed)
		}
		if lease.Token.Owner != fmt.Sprintf("runtime-%d", i) || lease.Token.Epoch != 1 {
			t.Fatalf("claim[%d] token = %+v", i, lease.Token)
		}
	}
	// Exactly one claim per call and no double claim: nothing is left.
	if lease, err := f.log.ClaimLease(ctx, "runtime-late", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("claim after queue drained = %+v err=%v, want ErrNoRunnable", lease, err)
	}
	for _, scope := range want {
		run := f.runRow(t, scope)
		if run.Status != RunStatusRunning || run.Attempts != 1 {
			t.Fatalf("run %s after one claim = %+v", scope, run)
		}
	}

	// A released run returns to the global queue; with the other runs still
	// running, it is the only claimable row.
	if err := f.log.ReleaseLease(ctx, middle, claimed[1].Token); err != nil {
		t.Fatalf("release middle: %v", err)
	}
	next, err := f.log.ClaimLease(ctx, "runtime-global", time.Minute)
	if err != nil || next.Scope != middle {
		t.Fatalf("claim after release = %+v err=%v, want %s", next, err, middle)
	}
	if next.Token.Epoch != 2 || next.Reclaimed {
		t.Fatalf("released run re-claim = %+v, want epoch 2 and not reclaimed", next)
	}
}

func TestSQLiteLeaseGlobalSkipsExternalSessions(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx

	external := f.newTenantSession(t, "lease-external")
	normal := f.newTenantSession(t, "lease-normal")
	f.markExternal(t, external)
	// The external session's run row is older: a scan that trusted the queue
	// alone would claim it first.
	f.setRunUpdatedAt(t, external, 100)
	f.setRunUpdatedAt(t, normal, 200)
	f.setRunUpdatedAt(t, f.scope(), 300)

	if err := f.claimErr(external, "runtime-ext", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("claim scope external = %v, want ErrNoRunnable", err)
	}
	lease, err := f.log.ClaimLease(ctx, "runtime-global", time.Minute)
	if err != nil || lease.Scope != normal {
		t.Fatalf("global claim = %+v err=%v, want %s (external must be skipped)", lease, err, normal)
	}
	if run := f.runRow(t, external); run.Status != RunStatusPending || run.Attempts != 0 || run.LeaseUntil != nil {
		t.Fatalf("external run was touched: %+v", run)
	}
}

// TestSQLiteLeaseGlobalReclaimsExpiredRun pins the global takeover path: the
// scan must treat a running run with an expired lease as claimable, report
// Reclaimed, and advance the epoch and attempt count.
func TestSQLiteLeaseGlobalReclaimsExpiredRun(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	leaseA := f.claim(t, scope, "runtime-a", time.Minute)
	f.expire(t, scope, leaseA.Token)

	reclaimed, err := f.log.ClaimLease(ctx, "runtime-global", time.Minute)
	if err != nil {
		t.Fatalf("global reclaim: %v", err)
	}
	if reclaimed.Scope != scope || !reclaimed.Reclaimed {
		t.Fatalf("global reclaim = %+v, want scope %s with Reclaimed=true", reclaimed, scope)
	}
	if reclaimed.Token.Epoch != leaseA.Token.Epoch+1 || reclaimed.Token.Owner != "runtime-global" {
		t.Fatalf("global reclaim token = %+v", reclaimed.Token)
	}
	if run := f.runRow(t, scope); run.Status != RunStatusRunning || run.Attempts != 2 {
		t.Fatalf("run after global reclaim = %+v", run)
	}
	if _, err := f.log.ClaimLease(ctx, "runtime-late", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("second global claim = %v, want ErrNoRunnable", err)
	}
}

// TestSQLiteLeaseGlobalRescanAfterLostCandidate pins PG's lost-candidate
// behavior: a claim snapshot that names an already-claimed run must not try a
// staler entry from that snapshot; it re-scans and claims the new global
// oldest.
func TestSQLiteLeaseGlobalRescanAfterLostCandidate(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx

	first := f.scope()
	second := f.newTenantSession(t, "lease-lost-candidate")
	f.setRunUpdatedAt(t, first, 1000)
	f.setRunUpdatedAt(t, second, 2000)

	// Hold first's writer lock while the claim scans. The claim's non-
	// transactional read sees first as claimable, then blocks on the writer
	// lock; the simulated winner commits before the claim can enter.
	txn, err := f.st.BeginTenantTransaction(ctx, first.TenantID)
	if err != nil {
		t.Fatalf("hold first tenant: %v", err)
	}
	defer func() { _ = txn.Rollback(ctx) }()

	type outcome struct {
		lease Lease
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		lease, err := f.log.ClaimLease(ctx, "runtime-global", time.Minute)
		done <- outcome{lease, err}
	}()
	time.Sleep(250 * time.Millisecond)

	now := time.Now().UnixMicro()
	leaseUntil := now + time.Minute.Microseconds()
	for _, statement := range []string{
		`UPDATE sessions SET owner = 'runtime-other', owner_epoch = 1, lease_until = ?3, updated_at = ?4
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		`UPDATE runs SET status = 'running', attempt_count = attempt_count + 1, updated_at = ?4
		 WHERE tenant_id = ?1 AND session_id = ?2`,
	} {
		if _, err := txn.Exec(ctx, statement,
			first.TenantID.String(), first.SessionID.String(), leaseUntil, now); err != nil {
			t.Fatalf("simulate competing claim: %v", err)
		}
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit competing claim: %v", err)
	}

	res := <-done
	if res.err != nil {
		t.Fatalf("global claim after lost candidate: %v", res.err)
	}
	if res.lease.Scope != second {
		t.Fatalf("claim = %+v, want the re-scanned candidate %s (first was taken)", res.lease, second)
	}
	if run := f.runRow(t, first); run.Status != RunStatusRunning || run.Attempts != 1 {
		t.Fatalf("lost candidate was double-claimed: %+v", run)
	}
}

// TestSQLiteLeaseGlobalMissingTenantFileFails pins the data-loss rule: an
// initialized tenant whose file disappeared fails the global scan instead of
// being treated as an empty queue, and no other tenant is claimed.
func TestSQLiteLeaseGlobalMissingTenantFileFails(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "missing-tenant.db")
	st, log := openSQLiteKernelStore(t, path)
	t.Cleanup(st.Close)

	makeScope := func(name string) Scope {
		tenant, session := uuid.New(), uuid.New()
		if created, err := st.CreateTenantReport(ctx, tenant, name); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", name, created, err)
		}
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session %s: %v", name, err)
		}
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatalf("enqueue %s: %v", name, err)
		}
		return Scope{TenantID: tenant, SessionID: session}
	}
	keep := makeScope("missing-file-keep")
	lost := makeScope("missing-file-lost")
	if _, err := log.FindLease(ctx, keep); err != nil {
		t.Fatalf("warm keep tenant: %v", err)
	}
	st.Close()

	lostFile := filepath.Join(path+".tenants", lost.TenantID.String()+".db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(lostFile + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("remove tenant file: %v", err)
		}
	}

	reopened, log2 := openSQLiteKernelStore(t, path)
	defer reopened.Close()
	_, err := log2.ClaimLease(ctx, "runtime-global", time.Minute)
	if err == nil {
		t.Fatal("global claim with a missing initialized tenant file succeeded")
	}
	if errors.Is(err, ErrNoRunnable) {
		t.Fatalf("missing tenant file was treated as an empty queue: %v", err)
	}
	if !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing tenant file error = %v, want the missing-file refusal", err)
	}
	run, err := reopened.GetRun(ctx, keep.TenantID, keep.SessionID)
	if err != nil || run.Status != RunStatusPending || run.Attempts != 0 {
		t.Fatalf("surviving tenant was claimed despite the scan failure: %+v err=%v", run, err)
	}
}

func TestSQLiteLeaseConcurrentClaimsHaveOneWinner(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()

	const workers = 8
	var (
		wg      sync.WaitGroup
		winners int32
		mu      sync.Mutex
		others  []error
		winner  Lease
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lease, err := f.log.ClaimScope(ctx, scope, fmt.Sprintf("runtime-%d", i), time.Minute)
			if err == nil {
				atomic.AddInt32(&winners, 1)
				mu.Lock()
				winner = lease
				mu.Unlock()
				return
			}
			mu.Lock()
			others = append(others, err)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("winners = %d, want exactly 1", winners)
	}
	if winner.Token.Owner == "" || winner.Token.Epoch != 1 {
		t.Fatalf("winner token = %+v", winner.Token)
	}
	for _, err := range others {
		if !errors.Is(err, ErrLeaseHeld) {
			t.Fatalf("loser error = %v, want ErrLeaseHeld", err)
		}
	}
	if run := f.runRow(t, scope); run.Attempts != 1 {
		t.Fatalf("attempts after one winner = %d, want 1", run.Attempts)
	}
}

func TestSQLiteLeaseConcurrentGlobalClaimsNoDoubleClaim(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx

	first := f.scope()
	second := f.newSessionInTenant(t, f.tenant)
	f.setRunUpdatedAt(t, first, 1000)
	f.setRunUpdatedAt(t, second, 2000)

	const workers = 6
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []Lease
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lease, err := f.log.ClaimLease(ctx, fmt.Sprintf("runtime-%d", i), time.Minute)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				winners = append(winners, lease)
				return
			}
			if !errors.Is(err, ErrNoRunnable) {
				t.Errorf("claim error = %v, want ErrNoRunnable", err)
			}
		}(i)
	}
	wg.Wait()
	if len(winners) != 2 {
		t.Fatalf("winners = %d (%+v), want exactly 2", len(winners), winners)
	}
	seen := map[uuid.UUID]int{}
	for _, lease := range winners {
		seen[lease.Scope.SessionID]++
	}
	if seen[first.SessionID] != 1 || seen[second.SessionID] != 1 {
		t.Fatalf("double claim: winners = %+v", winners)
	}
	for _, scope := range []Scope{first, second} {
		if run := f.runRow(t, scope); run.Attempts != 1 {
			t.Fatalf("run %s attempts = %d, want 1", scope, run.Attempts)
		}
	}
}

func TestSQLiteLeaseRestartDurability(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/kernel-leases.db"

	st, log := openSQLiteKernelStore(t, path)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "lease-restart"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	scope := Scope{TenantID: tenant, SessionID: session}
	lease, err := log.ClaimScope(ctx, scope, "runtime-a", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := log.RenewLease(ctx, lease, 2*time.Minute); err != nil {
		t.Fatalf("renew: %v", err)
	}
	st.Close()

	reopened, log2 := openSQLiteKernelStore(t, path)
	defer reopened.Close()
	state, err := log2.FindLease(ctx, scope)
	if err != nil || !state.Found || !state.Live || state.Lease.Token != lease.Token {
		t.Fatalf("lease after restart = %+v err=%v", state, err)
	}
	if _, err := log2.ClaimScope(ctx, scope, "runtime-b", time.Minute); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("claim after restart = %v, want ErrLeaseHeld", err)
	}
	if _, err := log2.RenewLease(ctx, state.Lease, time.Minute); err != nil {
		t.Fatalf("renew after restart: %v", err)
	}
	if err := log2.FinishLease(ctx, FinishRequest{Lease: lease}); err != nil {
		t.Fatalf("finish after restart: %v", err)
	}
	run, err := reopened.GetRun(ctx, tenant, session)
	if err != nil || run.Status != RunStatusDone || run.Attempts != 1 {
		t.Fatalf("run after restart finish = %+v err=%v", run, err)
	}
	if _, err := log2.ClaimScope(ctx, scope, "runtime-b", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("claim settled run after restart = %v, want ErrNoRunnable", err)
	}
	if err := reopened.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("re-enqueue: %v", err)
	}
	next, err := log2.ClaimScope(ctx, scope, "runtime-b", time.Minute)
	if err != nil || next.Token.Epoch != 2 {
		t.Fatalf("claim re-enqueued run = %+v err=%v, want epoch 2", next, err)
	}
}

func TestSQLiteLeaseTenantIsolation(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scopeA := f.scope()

	tenantB := uuid.New()
	if created, err := f.st.CreateTenantReport(ctx, tenantB, "lease-isolation-b"); err != nil || !created {
		t.Fatalf("create tenant b: created=%v err=%v", created, err)
	}
	// The same session id in two tenants is two independent sessions.
	if err := f.st.CreateSession(ctx, tenantB, f.session); err != nil {
		t.Fatalf("create b session: %v", err)
	}
	if err := f.st.EnqueueRun(ctx, tenantB, f.session); err != nil {
		t.Fatalf("enqueue b: %v", err)
	}
	scopeB := Scope{TenantID: tenantB, SessionID: f.session}

	leaseA := f.claim(t, scopeA, "runtime-a", time.Minute)
	if state := f.find(t, scopeB); state.Found || state.Live {
		t.Fatalf("tenant b sees tenant a's lease: %+v", state)
	}
	leaseB := f.claim(t, scopeB, "runtime-b", time.Minute)
	if leaseB.Token.Epoch != 1 {
		t.Fatalf("tenant b first epoch = %d, want 1", leaseB.Token.Epoch)
	}
	if leaseA.Token == leaseB.Token {
		t.Fatalf("cross-tenant tokens collided: %+v", leaseA.Token)
	}
	if err := f.log.FinishLease(ctx, FinishRequest{Lease: leaseA}); err != nil {
		t.Fatalf("finish a: %v", err)
	}
	if state := f.find(t, scopeB); !state.Live || state.Lease.Token != leaseB.Token {
		t.Fatalf("finishing tenant a changed tenant b: %+v", state)
	}
}
