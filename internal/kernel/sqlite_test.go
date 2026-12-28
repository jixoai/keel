package kernel

// SQLite core session-log tests. They run in the default suite
// (`go test ./internal/kernel`), because every build links the SQLite driver.
// The PostgreSQL suite in kernel_test.go stays the
// reference for the full LogStore contract; this file pins the subset the
// SQLite backend implements and the typed refusals of everything else.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// sqliteLogSubset is the supported surface of SQLiteStore as a compile-time
// contract. It excludes the prune/compaction methods this slice deliberately
// refuses; a signature drift fails here.
type sqliteLogSubset interface {
	BeginSession(context.Context, uuid.UUID, uuid.UUID) (SessionTxn, error)
	LoadEvents(context.Context, uuid.UUID, uuid.UUID, int64, int) ([]Event, error)
	SaveCheckpoint(context.Context, uuid.UUID, uuid.UUID, CheckpointRecord) error
	LoadCheckpoint(context.Context, uuid.UUID, uuid.UUID) (Checkpoint, bool, error)
	CheckpointByRequest(context.Context, uuid.UUID, uuid.UUID, string) (Checkpoint, bool, error)
	FindDedupe(context.Context, uuid.UUID, uuid.UUID, string) (Event, bool, error)
	SessionExists(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	ClaimLease(context.Context, string, time.Duration) (Lease, error)
	ClaimScope(context.Context, Scope, string, time.Duration) (Lease, error)
	RenewLease(context.Context, Lease, time.Duration) (Lease, error)
	FinishLease(context.Context, FinishRequest) error
	ReleaseLease(context.Context, Scope, OwnerToken) error
	FindLease(context.Context, Scope) (LeaseState, error)
}

var (
	_ LogStore        = (*SQLiteStore)(nil)
	_ sqliteLogSubset = (*SQLiteStore)(nil)
)

type sqliteLogFixture struct {
	ctx     context.Context
	path    string
	st      *store.Store
	log     *SQLiteStore
	tenant  uuid.UUID
	session uuid.UUID
}

func openSQLiteKernelStore(t *testing.T, path string) (*store.Store, *SQLiteStore) {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	log, err := NewSQLite(st)
	if err != nil {
		st.Close()
		t.Fatalf("new sqlite kernel log: %v", err)
	}
	return st, log
}

func newSQLiteLogFixture(t *testing.T) *sqliteLogFixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kernel-log.db")
	st, log := openSQLiteKernelStore(t, path)
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "kernel-sqlite"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return &sqliteLogFixture{ctx: ctx, path: path, st: st, log: log, tenant: tenant, session: session}
}

func (f *sqliteLogFixture) scope() Scope {
	return Scope{TenantID: f.tenant, SessionID: f.session}
}

func sqliteUserPayload(t *testing.T, text string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"text": text})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func sqliteAssistantCallPayload(t *testing.T, callID, name string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"content": []map[string]any{{"type": "toolCall", "id": callID, "name": name}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSQLiteLogBeginAppendCommitLoad(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	// Lease/ExternalState come from the same session row. A fresh SQLite row
	// has no live lease (the lease verbs are not implemented), and the state
	// owner is the native default.
	lease, err := txn.Lease(ctx)
	if err != nil {
		t.Fatalf("lease: %v", err)
	}
	if lease.Found || lease.Live || lease.Lease.Token.Owner != "" || lease.Lease.Token.Epoch != 0 {
		t.Fatalf("lease state = %+v, want Found=false Live=false empty token", lease)
	}
	ext, err := txn.ExternalState(ctx)
	if err != nil {
		t.Fatalf("external state: %v", err)
	}
	if ext.StateOwner != StateOwnerKeel || ext.Status != "" {
		t.Fatalf("external state = %+v, want keel/empty", ext)
	}

	seq, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "one"), "")
	if err != nil || seq != 1 {
		t.Fatalf("append 1: seq=%d err=%v", seq, err)
	}
	seq, err = txn.Append(ctx, KindAssistantMessage, sqliteAssistantCallPayload(t, "call-1", "echo"), "")
	if err != nil || seq != 3 {
		t.Fatalf("append 2: seq=%d err=%v", seq, err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	events, err := f.log.LoadEvents(ctx, f.tenant, f.session, 0, 10)
	if err != nil || len(events) != 3 {
		t.Fatalf("load events: %d err=%v", len(events), err)
	}
	if events[0].Seq != 1 || events[0].Kind != KindUserMessage || events[1].Seq != 2 || events[1].Kind != KindTaskCreated || events[2].Seq != 3 {
		t.Fatalf("events = %+v", events)
	}
	var payload map[string]string
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil || payload["text"] != "one" {
		t.Fatalf("payload = %s err=%v", events[0].Payload, err)
	}
	tail, err := f.log.LoadEvents(ctx, f.tenant, f.session, 1, 10)
	if err != nil || len(tail) != 2 || tail[0].Seq != 2 || tail[1].Seq != 3 {
		t.Fatalf("tail page = %+v err=%v", tail, err)
	}

	// The next transaction continues the sequence (the committed next_seq
	// update is visible).
	txn, err = f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin again: %v", err)
	}
	seq, err = txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "two"), "")
	if err != nil || seq != 4 {
		t.Fatalf("append 3: seq=%d err=%v", seq, err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit 3: %v", err)
	}
}

func TestSQLiteLogRollbackDiscards(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "discarded"), ""); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("second rollback = %v, want nil", err)
	}
	events, err := f.log.LoadEvents(ctx, f.tenant, f.session, 0, 10)
	if err != nil || len(events) != 0 {
		t.Fatalf("events after rollback = %d err=%v", len(events), err)
	}

	// A rolled-back allocation leaves no gap: the next append is seq 1.
	txn, err = f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin after rollback: %v", err)
	}
	seq, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "first"), "")
	if err != nil || seq != 1 {
		t.Fatalf("append after rollback: seq=%d err=%v", seq, err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	events, err = f.log.LoadEvents(ctx, f.tenant, f.session, 0, 10)
	if err != nil || len(events) != 2 || events[0].Seq != 1 || events[0].Kind != KindUserMessage || events[1].Seq != 2 || events[1].Kind != KindTaskCreated {
		t.Fatalf("events after commit = %+v err=%v", events, err)
	}
}

func TestSQLiteLogDedupeReplay(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	k := New(f.log, Options{})

	first, err := k.Commit(ctx, CommitRequest{
		Scope:     f.scope(),
		Kind:      KindUserMessage,
		Payload:   sqliteUserPayload(t, "hello"),
		RequestID: "req-1",
	})
	if err != nil || first.Seq != 1 || first.Deduped {
		t.Fatalf("first commit = %+v err=%v", first, err)
	}
	replay, err := k.Commit(ctx, CommitRequest{
		Scope:     f.scope(),
		Kind:      KindUserMessage,
		Payload:   sqliteUserPayload(t, "hello"),
		RequestID: "req-1",
	})
	if err != nil || replay.Seq != 1 || !replay.Deduped {
		t.Fatalf("replay = %+v err=%v, want deduped seq 1", replay, err)
	}
	if _, err := k.Commit(ctx, CommitRequest{
		Scope:     f.scope(),
		Kind:      KindUserMessage,
		Payload:   sqliteUserPayload(t, "different"),
		RequestID: "req-1",
	}); !errors.Is(err, ErrKeyConflict) {
		t.Fatalf("same key different payload = %v, want ErrKeyConflict", err)
	}

	key := KeyRef{Kind: KeyRequest, Value: "req-1"}
	ev, found, err := f.log.FindDedupe(ctx, f.tenant, f.session, key.dedupeKey())
	if err != nil || !found || ev.Seq != 1 {
		t.Fatalf("find dedupe = %+v found=%v err=%v", ev, found, err)
	}
	receipt, found, err := k.Lookup(ctx, f.scope(), key)
	if err != nil || !found || receipt.Seq != 1 {
		t.Fatalf("lookup = %+v found=%v err=%v", receipt, found, err)
	}
	if _, found, err := k.Lookup(ctx, f.scope(), KeyRef{Kind: KeyRequest, Value: "missing"}); err != nil || found {
		t.Fatalf("missing lookup found=%v err=%v", found, err)
	}

	// The session transaction dedupe read runs under the same lock as Append.
	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer txn.Rollback(ctx)
	inTxn, found, err := txn.Dedupe(ctx, key.dedupeKey())
	if err != nil || !found || inTxn.Seq != 1 {
		t.Fatalf("txn dedupe = %+v found=%v err=%v", inTxn, found, err)
	}
	if ev, found, err := f.log.FindDedupe(ctx, f.tenant, f.session, ""); err != nil || found || len(ev.Payload) != 0 {
		t.Fatalf("empty key = %+v found=%v err=%v", ev, found, err)
	}
	events, err := f.log.LoadEvents(ctx, f.tenant, f.session, 0, 10)
	if err != nil || len(events) != 2 || events[1].Kind != KindTaskCreated {
		t.Fatalf("events after replay = %d err=%v, want user.message + task.created", len(events), err)
	}
}

func TestSQLiteLogToolCallLookup(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	appendAssistant := func(callID, name string) int64 {
		t.Helper()
		txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		seq, err := txn.Append(ctx, KindAssistantMessage, sqliteAssistantCallPayload(t, callID, name), "")
		if err != nil {
			t.Fatalf("append assistant: %v", err)
		}
		if err := txn.Commit(ctx); err != nil {
			t.Fatalf("commit assistant: %v", err)
		}
		return seq
	}

	appendAssistant("call-1", "echo")
	appendAssistant("call-1", "echo-v2") // newest match wins

	weird := `call-"quoted"\1`
	appendAssistant(weird, "weird")

	// A malformed assistant row (written outside the kernel) must not abort
	// the lookup: json_valid filters it before json_each parses.
	if err := f.st.TenantScoped(ctx, f.tenant, func(tx store.TenantTx) error {
		now := time.Now().UnixMicro()
		if _, err := tx.Exec(ctx,
			`INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at)
			 VALUES (?1,?2,4,'assistant.message',?3,?4)`,
			f.tenant.String(), f.session.String(), `{"content":[`, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET next_seq = 5 WHERE tenant_id = ?1 AND session_id = ?2`,
			f.tenant.String(), f.session.String())
		return err
	}); err != nil {
		t.Fatalf("insert malformed row: %v", err)
	}

	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer txn.Rollback(ctx)

	ref, found, err := txn.FindToolCall(ctx, "call-1")
	if err != nil || !found || ref.Seq != 2 || ref.ToolName != "echo-v2" {
		t.Fatalf("call-1 = %+v found=%v err=%v, want newest seq 2/echo-v2", ref, found, err)
	}
	ref, found, err = txn.FindToolCall(ctx, weird)
	if err != nil || !found || ref.Seq != 3 || ref.ToolName != "weird" {
		t.Fatalf("weird id = %+v found=%v err=%v", ref, found, err)
	}
	if ref, found, err := txn.FindToolCall(ctx, "missing"); err != nil || found {
		t.Fatalf("missing call = %+v found=%v err=%v", ref, found, err)
	}
}

func TestSQLiteLogCheckpoints(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, fmt.Sprintf("e%d", i)), ""); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	rec := CheckpointRecord{
		UptoSeq: 2, KeptFromSeq: 1, Summary: "sum-1",
		TokensBefore: 100, TokensAfter: 40, PolicyVersion: "policy-1",
		RequestID: "req-1",
	}
	if err := f.log.SaveCheckpoint(ctx, f.tenant, f.session, rec); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	cp, found, err := f.log.LoadCheckpoint(ctx, f.tenant, f.session)
	if err != nil || !found {
		t.Fatalf("load checkpoint found=%v err=%v", found, err)
	}
	if cp.UptoSeq != 2 || cp.KeptFromSeq != 1 || cp.Summary != "sum-1" ||
		cp.TokensBefore != 100 || cp.TokensAfter != 40 || cp.PolicyVersion != "policy-1" ||
		cp.SummaryHash != CheckpointSummaryHash("sum-1") || cp.RequestID != "req-1" || cp.CreatedAt.IsZero() {
		t.Fatalf("checkpoint = %+v", cp)
	}
	byReq, found, err := f.log.CheckpointByRequest(ctx, f.tenant, f.session, "req-1")
	if err != nil || !found || byReq.UptoSeq != 2 || byReq.Summary != "sum-1" {
		t.Fatalf("checkpoint by request = %+v found=%v err=%v", byReq, found, err)
	}

	// Replaying the same compaction updates the projection; a zero tail anchor
	// and zero accounting do not clear what the earlier save recorded.
	rec2 := CheckpointRecord{UptoSeq: 2, Summary: "sum-2"}
	if err := f.log.SaveCheckpoint(ctx, f.tenant, f.session, rec2); err != nil {
		t.Fatalf("save replay: %v", err)
	}
	cp, found, err = f.log.LoadCheckpoint(ctx, f.tenant, f.session)
	if err != nil || !found || cp.Summary != "sum-2" || cp.KeptFromSeq != 1 ||
		cp.TokensBefore != 100 || cp.TokensAfter != 40 || cp.PolicyVersion != "policy-1" || cp.RequestID != "req-1" {
		t.Fatalf("replayed checkpoint = %+v found=%v err=%v", cp, found, err)
	}

	// Same requestId for a different seq is refused.
	if err := f.log.SaveCheckpoint(ctx, f.tenant, f.session, CheckpointRecord{
		UptoSeq: 3, KeptFromSeq: 2, Summary: "sum-3", RequestID: "req-1",
	}); err == nil {
		t.Fatal("reused requestId for a different seq must fail")
	}
	// A mismatched summary hash is refused before SQL.
	if err := f.log.SaveCheckpoint(ctx, f.tenant, f.session, CheckpointRecord{
		UptoSeq: 3, Summary: "sum-3", SummaryHash: "not-the-hash",
	}); err == nil {
		t.Fatal("mismatched summary hash must fail")
	}

	// A session with no projection answers found=false, not an error.
	otherSession := uuid.New()
	if err := f.st.CreateSession(ctx, f.tenant, otherSession); err != nil {
		t.Fatalf("create other session: %v", err)
	}
	if cp, found, err := f.log.LoadCheckpoint(ctx, f.tenant, otherSession); err != nil || found {
		t.Fatalf("empty session checkpoint = %+v found=%v err=%v", cp, found, err)
	}
}

func TestSQLiteLogTenantIsolation(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	tenantB := uuid.New()
	if created, err := f.st.CreateTenantReport(ctx, tenantB, "tenant-b"); err != nil || !created {
		t.Fatalf("create tenant b: created=%v err=%v", created, err)
	}
	// The same session id in two tenants is two independent sessions.
	if err := f.st.CreateSession(ctx, tenantB, f.session); err != nil {
		t.Fatalf("create b session: %v", err)
	}

	txnA, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin a: %v", err)
	}
	if _, err := txnA.Append(ctx, KindUserMessage, sqliteUserPayload(t, "secret-a"), "tool:shared-key"); err != nil {
		t.Fatalf("append a: %v", err)
	}
	if err := txnA.Commit(ctx); err != nil {
		t.Fatalf("commit a: %v", err)
	}

	if events, err := f.log.LoadEvents(ctx, tenantB, f.session, 0, 10); err != nil || len(events) != 0 {
		t.Fatalf("tenant b sees %d events err=%v, want 0", len(events), err)
	}
	if ev, found, err := f.log.FindDedupe(ctx, tenantB, f.session, "tool:shared-key"); err != nil || found || len(ev.Payload) != 0 {
		t.Fatalf("tenant b dedupe = %+v found=%v err=%v", ev, found, err)
	}
	if err := f.log.SaveCheckpoint(ctx, tenantB, f.session, CheckpointRecord{
		UptoSeq: 1, KeptFromSeq: 1, Summary: "b-summary",
	}); err != nil {
		t.Fatalf("save b checkpoint: %v", err)
	}
	if cp, found, err := f.log.LoadCheckpoint(ctx, f.tenant, f.session); err != nil || found {
		t.Fatalf("tenant a checkpoint = %+v found=%v err=%v, want none", cp, found, err)
	}

	// Tenant B's sequence is its own.
	txnB, err := f.log.BeginSession(ctx, tenantB, f.session)
	if err != nil {
		t.Fatalf("begin b: %v", err)
	}
	seq, err := txnB.Append(ctx, KindUserMessage, sqliteUserPayload(t, "b"), "")
	if err != nil || seq != 1 {
		t.Fatalf("append b: seq=%d err=%v", seq, err)
	}
	if err := txnB.Commit(ctx); err != nil {
		t.Fatalf("commit b: %v", err)
	}
	eventsA, err := f.log.LoadEvents(ctx, f.tenant, f.session, 0, 10)
	if err != nil || len(eventsA) != 2 || eventsA[1].Kind != KindTaskCreated {
		t.Fatalf("tenant a events = %d err=%v, want 2 (user + task.created)", len(eventsA), err)
	}
	eventsB, err := f.log.LoadEvents(ctx, tenantB, f.session, 0, 10)
	if err != nil || len(eventsB) != 2 || eventsB[1].Kind != KindTaskCreated {
		t.Fatalf("tenant b events = %d err=%v, want 2 (user + task.created)", len(eventsB), err)
	}

	// A session that exists only in tenant A is indistinguishable from missing
	// in tenant B.
	sessionOnlyA := uuid.New()
	if err := f.st.CreateSession(ctx, f.tenant, sessionOnlyA); err != nil {
		t.Fatalf("create a-only session: %v", err)
	}
	if _, err := f.log.BeginSession(ctx, tenantB, sessionOnlyA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant begin = %v, want ErrNotFound", err)
	}
	if _, err := f.log.LoadEvents(ctx, tenantB, sessionOnlyA, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant load = %v, want ErrNotFound", err)
	}
}

func TestSQLiteLogUnknownSessionAndTenant(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	missing := uuid.New()

	if _, err := f.log.BeginSession(ctx, f.tenant, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("begin missing = %v, want ErrNotFound", err)
	}
	if _, err := f.log.LoadEvents(ctx, f.tenant, missing, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load missing = %v, want ErrNotFound", err)
	}
	if err := f.log.SaveCheckpoint(ctx, f.tenant, missing, CheckpointRecord{
		UptoSeq: 1, KeptFromSeq: 1, Summary: "s",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("save missing = %v, want ErrNotFound", err)
	}
	if _, _, err := f.log.LoadCheckpoint(ctx, f.tenant, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load checkpoint missing = %v, want ErrNotFound", err)
	}
	if _, _, err := f.log.CheckpointByRequest(ctx, f.tenant, missing, "req"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("checkpoint by request missing = %v, want ErrNotFound", err)
	}
	if exists, err := f.log.SessionExists(ctx, f.tenant, missing); err != nil || exists {
		t.Fatalf("missing exists = %v err=%v", exists, err)
	}

	unknownTenant := uuid.New()
	if _, err := f.log.BeginSession(ctx, unknownTenant, f.session); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown tenant begin = %v, want ErrNotFound", err)
	}
	if _, err := f.log.LoadEvents(ctx, unknownTenant, f.session, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown tenant load = %v, want ErrNotFound", err)
	}
	if exists, err := f.log.SessionExists(ctx, unknownTenant, f.session); err != nil || exists {
		t.Fatalf("unknown tenant exists = %v err=%v", exists, err)
	}
	if ev, found, err := f.log.FindDedupe(ctx, unknownTenant, f.session, "any"); err != nil || found || len(ev.Payload) != 0 {
		t.Fatalf("unknown tenant dedupe = %+v found=%v err=%v", ev, found, err)
	}
	if _, _, err := f.log.LoadCheckpoint(ctx, unknownTenant, f.session); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown tenant checkpoint = %v, want ErrNotFound", err)
	}
	if _, _, err := f.log.CheckpointByRequest(ctx, unknownTenant, f.session, "req"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown tenant checkpoint request = %v, want ErrNotFound", err)
	}

	// A nil tenant cannot own a session; reads answer like a missing pair.
	if _, err := f.log.BeginSession(ctx, uuid.Nil, f.session); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil tenant begin = %v, want ErrNotFound", err)
	}
	if exists, err := f.log.SessionExists(ctx, uuid.Nil, f.session); err != nil || exists {
		t.Fatalf("nil tenant exists = %v err=%v", exists, err)
	}
}

func TestSQLiteLogRestartDurability(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kernel-restart.db")

	st, log := openSQLiteKernelStore(t, path)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "restart"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	txn, err := log.BeginSession(ctx, tenant, session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, fmt.Sprintf("before-%d", i)), ""); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := log.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
		UptoSeq: 3, KeptFromSeq: 1, Summary: "before-restart", RequestID: "req-restart",
	}); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	st.Close()

	reopened, log2 := openSQLiteKernelStore(t, path)
	defer reopened.Close()
	events, err := log2.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil || len(events) != 3 {
		t.Fatalf("events after restart = %d err=%v", len(events), err)
	}
	cp, found, err := log2.LoadCheckpoint(ctx, tenant, session)
	if err != nil || !found || cp.Summary != "before-restart" {
		t.Fatalf("checkpoint after restart = %+v found=%v err=%v", cp, found, err)
	}
	byReq, found, err := log2.CheckpointByRequest(ctx, tenant, session, "req-restart")
	if err != nil || !found || byReq.UptoSeq != 3 {
		t.Fatalf("checkpoint request after restart = %+v found=%v err=%v", byReq, found, err)
	}
	// The sequence continues from the committed next_seq, not from 1.
	txn, err = log2.BeginSession(ctx, tenant, session)
	if err != nil {
		t.Fatalf("begin after restart: %v", err)
	}
	seq, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "after"), "")
	if err != nil || seq != 4 {
		t.Fatalf("append after restart: seq=%d err=%v", seq, err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit after restart: %v", err)
	}
}

func TestSQLiteLogConcurrentAppendSerialized(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	// Hold the writer lock through one open SessionTxn, then prove a second
	// BeginSession cannot enter until the first commits. This is SQLite's
	// BEGIN IMMEDIATE doing the work PostgreSQL's SELECT ... FOR UPDATE does.
	first, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin first: %v", err)
	}
	type appendResult struct {
		seq int64
		err error
	}
	second := make(chan appendResult, 1)
	go func() {
		txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
		if err != nil {
			second <- appendResult{err: err}
			return
		}
		seq, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "second"), "")
		if err == nil {
			err = txn.Commit(ctx)
		} else {
			_ = txn.Rollback(ctx)
		}
		second <- appendResult{seq: seq, err: err}
	}()
	select {
	case res := <-second:
		t.Fatalf("second transaction completed while the first held the writer lock: %+v", res)
	case <-time.After(200 * time.Millisecond):
	}
	seq, err := first.Append(ctx, KindUserMessage, sqliteUserPayload(t, "first"), "")
	if err != nil || seq != 1 {
		t.Fatalf("append first: seq=%d err=%v", seq, err)
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatalf("commit first: %v", err)
	}
	select {
	case res := <-second:
		if res.err != nil || res.seq != 3 {
			t.Fatalf("second transaction = %+v, want seq 3 (seq 2 is the first input task.created)", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second transaction did not proceed after the first committed")
	}

	// Many concurrent appends on one session all get distinct, contiguous
	// sequences; the log has no gap and no duplicate.
	const writers = 8
	seqs := make(chan int64, writers)
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
			if err != nil {
				errs <- err
				return
			}
			seq, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, fmt.Sprintf("w%d", i)), "")
			if err == nil {
				err = txn.Commit(ctx)
			} else {
				_ = txn.Rollback(ctx)
			}
			if err != nil {
				errs <- err
				return
			}
			seqs <- seq
		}(i)
	}
	wg.Wait()
	close(seqs)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent append: %v", err)
	}
	got := make([]int64, 0, writers)
	for seq := range seqs {
		got = append(got, seq)
	}
	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	for i, seq := range got {
		if seq != int64(i+4) {
			t.Fatalf("concurrent seqs = %v, want contiguous 4..%d", got, writers+3)
		}
	}
	events, err := f.log.LoadEvents(ctx, f.tenant, f.session, 0, 100)
	if err != nil || len(events) != writers+3 {
		t.Fatalf("events = %d err=%v, want %d", len(events), err, writers+3)
	}
}

// TestSQLiteLogProjectionMethodsAreImplemented pins the parity slice's kernel
// seam: the checkpoint and compaction-task projection methods now run on the
// tenant file. Their retention and recovery contracts are asserted in
// sqlite_checkpoint_prune_test.go and sqlite_compaction_task_test.go; this test
// is the typed-answer smoke check that no method still answers a raw refusal.
func TestSQLiteLogProjectionMethodsAreImplemented(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	if _, err := f.log.PruneCheckpoints(ctx, f.tenant, f.session, PruneRequest{MaxCheckpoints: 1}); err != nil {
		t.Fatalf("PruneCheckpoints = %v, want a supported prune", err)
	}
	if _, err := f.log.PruneCheckpointRequests(ctx, f.tenant, f.session, CheckpointRequestPruneRequest{MaxRequests: 1}); err != nil {
		t.Fatalf("PruneCheckpointRequests = %v, want a supported prune", err)
	}
	// The compaction-task ledger is implemented on the tenant file now (tenant
	// schema v18); its recovery contract is asserted in
	// sqlite_compaction_task_test.go.
	if err := f.log.SaveCompactionTask(ctx, f.tenant, f.session, CompactionTaskCheckpoint{
		RequestID: "r", Phase: CompactionPhaseSelect,
	}); err != nil {
		t.Fatalf("SaveCompactionTask = %v, want a supported write", err)
	}
	if _, found, err := f.log.LoadCompactionTask(ctx, f.tenant, f.session, "r"); err != nil || !found {
		t.Fatalf("LoadCompactionTask = found=%v err=%v", found, err)
	}
	if tasks, err := f.log.ListCompactionTasks(ctx, f.tenant, f.session); err != nil || len(tasks) != 1 {
		t.Fatalf("ListCompactionTasks = %v err=%v", tasks, err)
	}
	if err := f.log.DeleteCompactionTask(ctx, f.tenant, f.session, "r"); err != nil {
		t.Fatalf("DeleteCompactionTask = %v", err)
	}
	if _, err := f.log.PruneCompactionTasks(ctx, f.tenant, f.session, CompactionTaskPruneRequest{MaxTasks: 1}); err != nil {
		t.Fatalf("PruneCompactionTasks = %v, want a supported prune", err)
	}

	// AddBlobRefs is implemented in the append transaction now: an empty set is
	// a no-op and is covered by the blob-ref tests.
	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer txn.Rollback(ctx)
	if err := txn.AddBlobRefs(ctx, 1, nil); err != nil {
		t.Fatalf("empty blob refs = %v, want nil", err)
	}
}

func TestSQLiteCommitWakesThroughCDCSubscription(t *testing.T) {
	f := newSQLiteLogFixture(t)
	wake, cancel := f.st.SubscribeSessionEvents(f.tenant, f.session)
	defer cancel()
	// The watcher is asynchronous: wait for it to start, then consume its
	// startup coarse wake so the next wake is the append's own cdc change.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if f.st.CDCWatchActiveForTest() == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cdc session watcher did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("cdc watcher did not publish its startup wake")
	}

	txn, err := f.log.BeginSession(f.ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := txn.Append(f.ctx, KindUserMessage, sqliteUserPayload(t, "wake"), ""); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := txn.Commit(f.ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("committed SQLite append did not wake the cdc subscriber")
	}
}

func TestNewSQLiteRequiresSQLiteStore(t *testing.T) {
	if _, err := NewSQLite(nil); err == nil {
		t.Fatal("NewSQLite(nil) must fail")
	}
	// A zero-value Store reports no backend; the constructor must refuse it
	// rather than let a later query fail on a nil handle.
	if _, err := NewSQLite(&store.Store{}); err == nil {
		t.Fatal("NewSQLite(non-SQLite store) must fail")
	}
}
