package kernel

// SQLiteStore is the SQLite implementation of the kernel's LogStore seam. It
// covers the session log (events, session row, checkpoint projection), the
// fenced session-lease authority (ClaimLease/ClaimScope/RenewLease/
// FinishLease/ReleaseLease/FindLease), the run-loadout pin
// (PinRunLoadout/ReadRunPin/RecordRead), the edge user.message run wake, the
// in-append blob-reference projection and checkpoint/checkpoint-request
// pruning. It deliberately does NOT implement placement admission/promotion or
// compaction tasks; those methods return storage.ErrUnsupported instead of a
// weaker success. The wake still honors an existing placement row (a terminal
// grouped run becomes queued with a fresh placement_sequence key).
//
// Layout: the store is multi-file. The control database holds the tenant
// catalog; a tenant's sessions/events/runs/checkpoints live in that tenant's
// own file. Every statement carries tenant_id and every transaction runs in
// exactly one tenant file (store.BeginTenantTransaction), so a commit never
// spans files. The global ClaimLease fans out over the control catalog's
// initialized tenant files and claims in one file (sqlite_leases.go).
//
// SessionTxn and the linearization point: store.TenantScoped is
// callback-shaped, but a session transaction must stay live across reads and
// an append. BeginSession therefore opens one store.TenantTransaction (one
// BEGIN IMMEDIATE on the tenant file), reads the session row under it, and
// returns a handle whose Commit/Rollback end that transaction. On SQLite the
// database writer lock is the cross-process serialization point that
// PostgreSQL's SELECT ... FOR UPDATE provides: two BeginSession calls on one
// session serialize before either reads next_seq, so a sequence can never be
// allocated twice and a reader never sees a gap. The lease verbs use the same
// lock for their owner+epoch checks.
//
// Supported: BeginSession (row read, LeaseState/ExternalState from that row),
// SessionTxn Append (including PostgreSQL's edge user.message run wake)/
// AddBlobRefs/Dedupe/FindToolCall/Commit/Rollback, LoadEvents,
// SaveCheckpoint/LoadCheckpoint/CheckpointByRequest, FindDedupe,
// SessionExists, PruneCheckpoints/PruneCheckpointRequests (projections only;
// the event ledger is never deleted), the six fenced lease verbs and the three
// RunPinStore verbs.
//
// Unsupported (typed storage.ErrUnsupported): every compaction-task method and
// placement admission/promotion (the placement package owns groups, slots,
// promotion and the queue sweeper). A user.message wake participates in the
// placement queue without implementing it: the tenant file carries runs.group_id/queue_seq
// (v10), so a settled (`done`/`failed`) run inside a group wakes to `queued`
// with a fresh placement_sequence key exactly like PostgreSQL, while an
// executing or already-queued run keeps its state and an ungrouped run wakes to
// `pending` (PostgreSQL's ungated path). The tenant file also carries
// runs.read_watermark (v8) and the loadout pin columns (v9). Do not read this as
// lite-serve or worker support.
//
// AddBlobRefs records the staged event's references inside the same tenant
// transaction, statement-for-statement PostgreSQL's admission rule: only a
// complete same-tenant blob admits a row, and the (blob, session, event seq)
// primary key makes a replay a no-op. The counter moves only when the INSERT
// created the row, so the blob TTL sweeper can never collect a blob a
// committed event references.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// SQLiteStore implements LogStore over a SQLite-backed store.Store. All
// supported methods run against one tenant file per operation; the store's
// tenant routing and reference counting are the only way a file handle is
// obtained.
type SQLiteStore struct {
	st *store.Store
}

// sqliteTaskStamp supplies the compaction ledger's write ordering.
//
// The ledger stores microseconds (unixepoch('subsec')); on a fast write loop
// two saves land in the same microsecond, and ordering only by updated_at would
// then fall back to the request id, which is not write order. A strictly
// increasing per-process stamp keeps "newest write first" true even when the
// wall clock is coarse or repeated: the value is max(now, last+1). It is shared
// by every handle in the process, so two stores over the same file cannot mint
// the same stamp either.
var sqliteTaskStamp atomic.Int64

// sqliteNextTaskStamp returns the next strictly increasing write stamp.
func sqliteNextTaskStamp() int64 {
	now := time.Now().UTC().UnixMicro()
	for {
		last := sqliteTaskStamp.Load()
		next := now
		if next <= last {
			next = last + 1
		}
		if sqliteTaskStamp.CompareAndSwap(last, next) {
			return next
		}
	}
}

var _ LogStore = (*SQLiteStore)(nil)

// NewSQLite builds the SQLite log store over a store opened with
// store.BackendSQLite. It fails closed for a
// nil store or a PostgreSQL-backed store: the PostgreSQL kernel keeps PGStore,
// and running SQLite SQL against PostgreSQL (or the control file against a
// tenant query) is never an option.
func NewSQLite(st *store.Store) (*SQLiteStore, error) {
	if st == nil {
		return nil, fmt.Errorf("kernel: SQLite log store requires a store")
	}
	if st.Backend() != store.BackendSQLite {
		return nil, fmt.Errorf("kernel: SQLite log store requires the SQLite backend, got %q", st.Backend())
	}
	return &SQLiteStore{st: st}, nil
}

// sqliteUnsupported is the typed refusal for a method this slice does not
// implement. Every such method returns it before reading or writing anything.
func sqliteUnsupported(method string) error {
	return fmt.Errorf("kernel: SQLite log store does not implement %s in this slice: %w", method, storage.ErrUnsupported)
}

// sqliteFail marks a transient storage failure so Kernel.Commit replays the
// whole transaction; every other failure keeps its identity.
func sqliteFail(err error) error {
	if err == nil {
		return nil
	}
	if isRetryableStorage(err) {
		return markRetryable(err)
	}
	return err
}

// sqliteSessionNotFound is the indistinguishable answer for a missing session
// and for another tenant's session.
func sqliteSessionNotFound(tenantID, sessionID uuid.UUID) error {
	return fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
}

// sqliteTenantAbsent reports a tenant the store could not route (uncatalogued
// or nil). A session under it cannot exist, so read paths treat it exactly like
// a missing session instead of leaking the routing failure.
func sqliteTenantAbsent(err error) bool {
	return errors.Is(err, store.ErrNoTenant) || errors.Is(err, store.ErrNoTenantScope)
}

// BeginSession opens one BEGIN IMMEDIATE transaction on the tenant file and
// reads the session row under it. The row read is the linearization point:
// next_seq, the lease authority and the external marks all come from it, so
// the transaction that authorizes an append is also the transaction that read
// the facts the append decision used.
func (s *SQLiteStore) BeginSession(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionTxn, error) {
	txn, err := s.st.BeginTenantTransaction(ctx, tenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: begin session: %w", sqliteFail(err))
	}
	var (
		next           int64
		stateOwner     string
		externalStatus string
		owner          string
		ownerEpoch     int64
		leaseUntil     sql.NullInt64
		leaseFound     int64
		leaseLive      int64
	)
	nowMicros := time.Now().UnixMicro()
	err = txn.QueryRow(ctx,
		`SELECT next_seq,
		        COALESCE(state_owner, 'keel'),
		        COALESCE(external_status, ''),
		        COALESCE(owner, ''),
		        owner_epoch,
		        lease_until,
		        COALESCE(owner IS NOT NULL AND lease_until IS NOT NULL, 0),
		        COALESCE(lease_until > ?3, 0)
		 FROM sessions
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String(), nowMicros).
		Scan(&next, &stateOwner, &externalStatus, &owner, &ownerEpoch, &leaseUntil, &leaseFound, &leaseLive)
	if errors.Is(err, storage.ErrNotFound) {
		_ = txn.Rollback(ctx)
		return nil, sqliteSessionNotFound(tenantID, sessionID)
	}
	if err != nil {
		_ = txn.Rollback(ctx)
		return nil, fmt.Errorf("kernel: lock session: %w", sqliteFail(err))
	}
	t := &sqliteTxn{
		txn: txn, st: s.st, tenantID: tenantID, sessionID: sessionID, nextSeq: next,
		stateOwner: stateOwner, externalStatus: externalStatus,
		owner: owner, ownerEpoch: ownerEpoch,
		leaseFound: leaseFound != 0, leaseLive: leaseLive != 0,
	}
	if leaseUntil.Valid {
		t.leaseUntil = time.UnixMicro(leaseUntil.Int64).UTC()
	}
	return t, nil
}

// sqliteTxn is one live session transaction on one tenant file. It holds
// SQLite's writer lock from BeginSession until Commit/Rollback.
type sqliteTxn struct {
	txn        *store.TenantTransaction
	st         *store.Store
	tenantID   uuid.UUID
	sessionID  uuid.UUID
	nextSeq    int64
	lastSeq    int64
	done       bool
	stateOwner string
	// externalStatus is the external lifecycle mark; "" for a native session.
	externalStatus string
	// The fencing authority as read by BeginSession. The lease verbs
	// (sqlite_leases.go) mutate the same columns under the same writer lock, so
	// a commit that requires a fence observes a claim made by another
	// transaction exactly once.
	owner      string
	ownerEpoch int64
	leaseUntil time.Time
	leaseFound bool
	leaseLive  bool
}

// Lease answers from the row BeginSession already read; no extra query and no
// mutation. Found is true only when a lease record exists (owner and
// lease_until are both set), matching the kernel contract and PGStore; Live is
// true only when that lease has not expired.
func (t *sqliteTxn) Lease(context.Context) (LeaseState, error) {
	return LeaseState{
		Found: t.leaseFound,
		Live:  t.leaseLive,
		Lease: Lease{
			Scope: Scope{TenantID: t.tenantID, SessionID: t.sessionID},
			Token: OwnerToken{Owner: t.owner, Epoch: t.ownerEpoch},
			Until: t.leaseUntil,
		},
	}, nil
}

// ExternalState answers from the row BeginSession already read.
func (t *sqliteTxn) ExternalState(context.Context) (ExternalState, error) {
	return ExternalState{StateOwner: t.stateOwner, Status: t.externalStatus}, nil
}

// Dedupe looks up a committed event by its namespaced dedupe key inside the
// session transaction.
func (t *sqliteTxn) Dedupe(ctx context.Context, key string) (Event, bool, error) {
	if key == "" {
		return Event{}, false, nil
	}
	var ev Event
	var payload []byte
	err := t.txn.QueryRow(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = ?1 AND session_id = ?2 AND dedupe_key = ?3`,
		t.tenantID.String(), t.sessionID.String(), key).Scan(&ev.Seq, &ev.Kind, &payload)
	if errors.Is(err, storage.ErrNotFound) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("kernel: dedupe lookup: %w", sqliteFail(err))
	}
	ev.Payload = payload
	return ev, true, nil
}

// FindToolCall locates the newest committed assistant message carrying the
// tool call id. SQLite has no jsonb path index, so the partial
// events_assistant_scan index (tenant schema v7) bounds the walk to assistant
// messages and the correlated json_each probe filters the payload. The
// newest-match rule and the malformed-payload tolerance match PGStore.
func (t *sqliteTxn) FindToolCall(ctx context.Context, callID string) (ToolCallRef, bool, error) {
	var (
		seq     int64
		payload []byte
	)
	err := t.txn.QueryRow(ctx,
		`SELECT seq, payload FROM events
		 WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
		   AND json_valid(payload)
		   AND EXISTS (
		       SELECT 1 FROM json_each(events.payload, '$.content') AS block
		       WHERE json_extract(block.value, '$.type') = 'toolCall'
		         AND json_extract(block.value, '$.id') = ?4
		   )
		 ORDER BY seq DESC LIMIT 1`,
		t.tenantID.String(), t.sessionID.String(), string(KindAssistantMessage), callID).Scan(&seq, &payload)
	if errors.Is(err, storage.ErrNotFound) {
		return ToolCallRef{}, false, nil
	}
	if err != nil {
		return ToolCallRef{}, false, fmt.Errorf("kernel: tool call lookup: %w", sqliteFail(err))
	}
	calls, err := toolCallBlocks(payload)
	if err != nil {
		// A malformed payload cannot back a pairing decision; treat the call as
		// absent instead of failing the commit on legacy-written data.
		return ToolCallRef{}, false, nil
	}
	for _, c := range calls {
		if c.ID == callID {
			return ToolCallRef{ToolCallID: c.ID, ToolName: c.Name, Seq: seq}, true, nil
		}
	}
	return ToolCallRef{}, false, nil
}

// InputFacts reads the ledger rows the pending-input projection folds, under
// the tenant writer lock the transaction already holds (the same serialization
// point PostgreSQL's FOR UPDATE provides).
func (t *sqliteTxn) InputFacts(ctx context.Context) ([]PendingInputFact, error) {
	rows, err := t.txn.Query(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = ?1 AND session_id = ?2
		   AND kind IN (?3, ?4, ?5, ?6)
		 ORDER BY seq`,
		t.tenantID.String(), t.sessionID.String(),
		string(KindUserMessage), string(KindAssistantMessage),
		string(KindInputEdit), string(KindInputWithdraw))
	if err != nil {
		return nil, fmt.Errorf("kernel: input facts: %w", sqliteFail(err))
	}
	defer rows.Close()
	var out []PendingInputFact
	for rows.Next() {
		var (
			seq     int64
			kind    string
			payload []byte
		)
		if err := rows.Scan(&seq, &kind, &payload); err != nil {
			return nil, fmt.Errorf("kernel: scan input fact: %w", sqliteFail(err))
		}
		out = append(out, PendingInputFact{Seq: seq, Kind: kind, Payload: payload})
	}
	return out, rows.Err()
}

// Append allocates the next sequence, inserts the event and stages the
// sessions.next_seq update in the open transaction. The sequence materializes
// only on Commit; a rollback leaves no gap because both writes disappear.
//
// A user.message also wakes the session's run row in the SAME transaction, as
// pgTxn.Append does: a run that already exists and is executing stays running
// (its finish probe decides whether the input needs another turn), a
// placement-queued run stays queued, a terminal (`done`/`failed`) run inside a
// placement group is re-queued with a fresh placement_sequence key (the wake
// must not create an active row outside the placement gate), and anything else
// becomes pending. An external session is never enqueued (it has no native
// run/lease flow). The wake only marks the input unread (`pending_input`), it
// never clears it.
func (t *sqliteTxn) Append(ctx context.Context, kind EventKind, payload json.RawMessage, dedupeKey string) (int64, error) {
	seq := t.nextSeq
	now := time.Now().UnixMicro()
	if _, err := t.txn.Exec(ctx,
		`UPDATE sessions SET next_seq = next_seq + 1, updated_at = ?3
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		t.tenantID.String(), t.sessionID.String(), now); err != nil {
		return 0, fmt.Errorf("kernel: allocate seq: %w", sqliteFail(err))
	}
	if _, err := t.txn.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, NULLIF(?6, ''), ?7)`,
		t.tenantID.String(), t.sessionID.String(), seq, string(kind), string(payload), dedupeKey, now); err != nil {
		return 0, fmt.Errorf("kernel: insert event: %w", sqliteFail(err))
	}
	if kind == KindUserMessage {
		if err := t.wakeRun(ctx, now); err != nil {
			return 0, err
		}
	}
	t.nextSeq++
	t.lastSeq = seq
	return seq, nil
}

// wakeRun applies pgTxn.Append's run-wake transition inside the open tenant
// transaction. SQLite cannot call nextval() from an ON CONFLICT CASE, so the
// placement branch is decided by one pre-read in the same transaction:
//
//   - no run row: the bare-commit wake inserts `pending` (the kernel cannot
//     invent a placement for a session that never had one);
//   - running or queued: keep the status, mark `pending_input`, keep the queue
//     key (the finish probe / promotion decides what happens next);
//   - done/failed with a non-null group_id: become `queued` with a fresh
//     placement_sequence key, exactly like PostgreSQL's
//     `nextval('runs_queue_seq')` branch. The kernel never makes such a row
//     pending: that would create an active row outside the placement gate and
//     could oversell the tenant quota while a promotion counted slots;
//   - anything else (pending, or a terminal run outside a group): `pending`.
//
// The external predicate stays in both statements as the second line of
// defence; this transaction's writer lock already excludes a concurrent
// state_owner change, so `t.stateOwner` is the authoritative pre-check.
func (t *sqliteTxn) wakeRun(ctx context.Context, now int64) error {
	if t.stateOwner == StateOwnerExternal {
		return nil
	}
	var (
		status   string
		rawGroup string
	)
	err := t.txn.QueryRow(ctx,
		`SELECT status, COALESCE(group_id, '') FROM runs
		  WHERE tenant_id = ?1 AND session_id = ?2`,
		t.tenantID.String(), t.sessionID.String()).Scan(&status, &rawGroup)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		// No row yet: fall through to the bare-commit upsert.
	case err != nil:
		return fmt.Errorf("kernel: read run for wake: %w", sqliteFail(err))
	case rawGroup != "" && (status == RunStatusDone || status == RunStatusFailed):
		queueSeq, err := sqliteAllocatePlacementQueueSeq(ctx, t.txn, t.tenantID)
		if err != nil {
			return err
		}
		tag, err := t.txn.Exec(ctx,
			`UPDATE runs
			    SET status = 'queued', queue_seq = ?3, pending_input = 1,
			        run_generation = run_generation + 1,
			        run_generation_assigned = 1,
			        run_wake_generation = run_generation + 1,
			        attempt_automatic = 0, updated_at = ?4
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND status IN ('done', 'failed') AND group_id IS NOT NULL
			    AND NOT EXISTS (
			        SELECT 1 FROM sessions
			        WHERE tenant_id = ?1 AND session_id = ?2 AND state_owner = 'external')`,
			t.tenantID.String(), t.sessionID.String(), queueSeq, now)
		if err != nil {
			return fmt.Errorf("kernel: wake run: %w", sqliteFail(err))
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		// A row changed status between the pre-read and the guarded update (only
		// another process on the same file could do that; this profile does not
		// support it). Fall through to the upsert, which re-reads the live status
		// and keeps a running/queued row intact.
	}
	// The wake is one upsert under the writer lock this transaction already
	// holds: there is no window where the client's message is committed but no
	// run is queued for it. The external predicate is repeated on the INSERT and
	// on the conflict update so a session that became external cannot be woken.
	if _, err := t.txn.Exec(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, pending_input, run_generation, attempt_automatic, run_generation_assigned, run_wake_generation, created_at, updated_at)
		 SELECT ?1, ?2, 'pending', 1, 1, 0, 1, 1, ?3, ?3
		 WHERE NOT EXISTS (
		     SELECT 1 FROM sessions
		     WHERE tenant_id = ?1 AND session_id = ?2 AND state_owner = 'external')
		 ON CONFLICT (tenant_id, session_id) DO UPDATE
		 SET status = CASE
		         WHEN runs.status = 'running' THEN 'running'
		         WHEN runs.status = 'queued' THEN 'queued'
		         ELSE 'pending' END,
		     run_generation = CASE
		         WHEN runs.status = 'running' THEN runs.run_generation
		         ELSE runs.run_generation + 1 END,
		     run_generation_assigned = 1,
		     run_wake_generation = CASE
		         WHEN runs.status = 'running' THEN runs.run_generation
		         ELSE runs.run_generation + 1 END,
		     attempt_automatic = CASE
		         WHEN runs.status = 'running' THEN runs.attempt_automatic
		         ELSE 0 END,
		     pending_input = 1,
		     updated_at = excluded.updated_at
		 WHERE NOT EXISTS (
		     SELECT 1 FROM sessions
		     WHERE tenant_id = ?1 AND session_id = ?2 AND state_owner = 'external')`,
		t.tenantID.String(), t.sessionID.String(), now); err != nil {
		return fmt.Errorf("kernel: wake run: %w", sqliteFail(err))
	}
	return nil
}

// sqliteAllocatePlacementQueueSeq allocates one durable FIFO key in the tenant
// file, using the same per-tenant counter row the placement store uses
// (tenant schema v10). The wake and the placement admission therefore share one
// arrival order; the value is only compared inside the tenant/group.
func sqliteAllocatePlacementQueueSeq(ctx context.Context, txn *store.TenantTransaction, tenantID uuid.UUID) (int64, error) {
	var seq int64
	if err := txn.QueryRow(ctx,
		`INSERT INTO placement_sequence (tenant_id, next_seq) VALUES (?1, 1)
		 ON CONFLICT (tenant_id) DO UPDATE SET next_seq = placement_sequence.next_seq + 1
		 RETURNING next_seq`, tenantID.String()).Scan(&seq); err != nil {
		return 0, fmt.Errorf("kernel: allocate placement queue sequence: %w", sqliteFail(err))
	}
	return seq, nil
}

// AddBlobRefs projects the staged event's blob references inside the open
// tenant transaction. It is pgTxn.AddBlobRefs's admission rule in SQLite SQL:
// the INSERT ... SELECT only sees a complete blob of this tenant, and the
// (blob, session, event seq) primary key makes a replay or a duplicated id a
// no-op. The counter moves only when the INSERT created the row, so an event
// and its ref_count contribution are one fact and a rolled-back append leaves
// neither behind. SQLite's writer lock already serializes this transaction
// against the TTL sweeper, so PostgreSQL's savepoint/KEY SHARE race handling is
// not needed; a deleted or foreign blob simply selects nothing.
func (t *sqliteTxn) AddBlobRefs(ctx context.Context, eventSeq int64, blobIDs []uuid.UUID) error {
	for _, blobID := range blobIDs {
		tag, err := t.txn.Exec(ctx,
			`INSERT INTO blob_refs (tenant_id, blob_id, session_id, event_seq)
			 SELECT ?1, ?2, ?3, ?4
			 FROM blobs b
			 WHERE b.tenant_id = ?1 AND b.blob_id = ?2 AND b.complete = 1
			 ON CONFLICT DO NOTHING`,
			t.tenantID.String(), blobID.String(), t.sessionID.String(), eventSeq)
		if err != nil {
			return fmt.Errorf("kernel: record blob ref: %w", sqliteFail(err))
		}
		if tag.RowsAffected() != 1 {
			continue
		}
		if _, err := t.txn.Exec(ctx,
			`UPDATE blobs SET ref_count = ref_count + 1
			 WHERE tenant_id = ?1 AND blob_id = ?2`,
			t.tenantID.String(), blobID.String()); err != nil {
			return fmt.Errorf("kernel: record blob ref: %w", sqliteFail(err))
		}
	}
	return nil
}

// Commit applies the staged append and releases the tenant-file reference.
func (t *sqliteTxn) Commit(ctx context.Context) error {
	if t.done {
		return nil
	}
	t.done = true
	if err := t.txn.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: commit event: %w", sqliteFail(err))
	}
	if t.lastSeq > 0 && t.st != nil {
		// SQLite is embedded: wake the in-process SSE subscribers directly
		// after the append commits. PostgreSQL keeps its LISTEN/NOTIFY trigger.
		t.st.PublishSessionEvent(t.tenantID, t.sessionID, t.lastSeq)
	}
	return nil
}

// Rollback discards the transaction. It is idempotent and a no-op after
// Commit.
func (t *sqliteTxn) Rollback(ctx context.Context) error {
	if t.done {
		return nil
	}
	t.done = true
	return t.txn.Rollback(ctx)
}

// LoadEvents reads up to limit events with seq > afterSeq in order, without
// taking the SQLite writer lock. An empty page is checked against the session
// row, so a foreign or missing session answers ErrNotFound.
func (s *SQLiteStore) LoadEvents(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq int64, limit int) ([]Event, error) {
	if limit < 0 {
		return nil, fmt.Errorf("kernel: load events: limit must be >= 0")
	}
	out := make([]Event, 0, limit)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT seq, kind, payload FROM events
			 WHERE tenant_id = ?1 AND session_id = ?2 AND seq > ?3
			 ORDER BY seq LIMIT ?4`,
			tenantID.String(), sessionID.String(), afterSeq, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				ev      Event
				payload []byte
			)
			if err := rows.Scan(&ev.Seq, &ev.Kind, &payload); err != nil {
				return err
			}
			ev.Payload = payload
			out = append(out, ev)
		}
		return rows.Err()
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: load events: %w", sqliteFail(err))
	}
	if len(out) == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return nil, existsErr
		}
		if !exists {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return out, nil
}

// TaskLedgerSeq is the SQLite form of PGStore.TaskLedgerSeq: the newest task.*
// sequence in the tenant file, guarded by the session-existence probe so a
// foreign or missing session answers ErrNotFound instead of 0.
func (s *SQLiteStore) TaskLedgerSeq(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int64, error) {
	var seq int64
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COALESCE(MAX(seq), 0) FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND (?3 <= 0 OR seq < ?3)
			    AND kind IN ('task.created','task.updated','task.attached',
			                 'task.detached','task.closed','task.note')`,
			tenantID.String(), sessionID.String(), beforeSeq).Scan(&seq)
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: task ledger seq: %w", sqliteFail(err))
	}
	if seq == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return seq, nil
}

// SaveCheckpoint upserts a compaction projection keyed by its upto_seq. The
// summary hash is validated exactly like PGStore, a missing session answers
// ErrNotFound, and a non-empty requestId is recorded in the independent
// idempotency ledger. The event log is untouched.
func (s *SQLiteStore) SaveCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID, rec CheckpointRecord) error {
	summaryHash := CheckpointSummaryHash(rec.Summary)
	if rec.SummaryHash == "" {
		rec.SummaryHash = summaryHash
	} else if rec.SummaryHash != summaryHash {
		return fmt.Errorf("kernel: checkpoint summary hash does not match the summary")
	}
	txn, err := s.st.BeginTenantTransaction(ctx, tenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return sqliteSessionNotFound(tenantID, sessionID)
		}
		return fmt.Errorf("kernel: save checkpoint: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	var exists int64
	if err := txn.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
		tenantID.String(), sessionID.String()).Scan(&exists); err != nil {
		return fmt.Errorf("kernel: save checkpoint: %w", sqliteFail(err))
	}
	if exists == 0 {
		return sqliteSessionNotFound(tenantID, sessionID)
	}
	now := time.Now().UnixMicro()
	if _, err := txn.Exec(ctx,
		`INSERT INTO checkpoints (tenant_id, session_id, upto_seq, kept_from_seq, summary,
		                          tokens_before, tokens_after, policy_version, summary_hash,
		                          request_id, created_at)
		 VALUES (?1, ?2, ?3, NULLIF(?4, 0), ?5, ?6, ?7, ?8, ?9, NULLIF(?10, ''), ?11)
		 ON CONFLICT (tenant_id, session_id, upto_seq) DO UPDATE SET
		     summary = excluded.summary,
		     summary_hash = excluded.summary_hash,
		     kept_from_seq = COALESCE(excluded.kept_from_seq, checkpoints.kept_from_seq),
		     tokens_before = CASE WHEN excluded.tokens_before <> 0 OR checkpoints.tokens_before = 0
		                          THEN excluded.tokens_before ELSE checkpoints.tokens_before END,
		     tokens_after = CASE WHEN excluded.tokens_after <> 0 OR checkpoints.tokens_after = 0
		                         THEN excluded.tokens_after ELSE checkpoints.tokens_after END,
		     policy_version = CASE WHEN excluded.policy_version <> '' THEN excluded.policy_version
		                           ELSE checkpoints.policy_version END,
		     request_id = COALESCE(excluded.request_id, checkpoints.request_id)`,
		tenantID.String(), sessionID.String(), rec.UptoSeq, rec.KeptFromSeq, rec.Summary,
		rec.TokensBefore, rec.TokensAfter, rec.PolicyVersion, rec.SummaryHash, rec.RequestID, now); err != nil {
		return fmt.Errorf("kernel: save checkpoint: %w", sqliteFail(err))
	}
	if rec.RequestID != "" {
		// The ledger copies the final projection row (the upsert may have kept
		// an earlier tail anchor) and is independent of checkpoint pruning. A
		// reused requestId for a different seq updates nothing and fails.
		tag, err := txn.Exec(ctx,
			`INSERT INTO checkpoint_requests
			     (tenant_id, session_id, request_id, upto_seq, kept_from_seq, summary,
			      summary_hash, tokens_before, tokens_after, policy_version, created_at)
			 SELECT tenant_id, session_id, ?3,
			        upto_seq, COALESCE(kept_from_seq, 0), summary, summary_hash,
			        tokens_before, tokens_after, policy_version, ?5
			   FROM checkpoints
			  WHERE tenant_id = ?1 AND session_id = ?2 AND upto_seq = ?4
			 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
			 SET upto_seq = excluded.upto_seq,
			     kept_from_seq = excluded.kept_from_seq,
			     summary = excluded.summary,
			     summary_hash = excluded.summary_hash,
			     tokens_before = excluded.tokens_before,
			     tokens_after = excluded.tokens_after,
			     policy_version = excluded.policy_version
			 WHERE checkpoint_requests.upto_seq = excluded.upto_seq`,
			tenantID.String(), sessionID.String(), rec.RequestID, rec.UptoSeq, now)
		if err != nil {
			return fmt.Errorf("kernel: save checkpoint request: %w", sqliteFail(err))
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("kernel: checkpoint requestId already produced a different checkpoint")
		}
	}
	if err := txn.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: save checkpoint: %w", sqliteFail(err))
	}
	return nil
}

// LoadCheckpoint returns the newest projection with a recorded tail anchor.
// A missing row answers found=false; a missing session answers ErrNotFound,
// mirroring LoadEvents.
func (s *SQLiteStore) LoadCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID) (Checkpoint, bool, error) {
	var (
		cp     Checkpoint
		found  bool
		rowErr error
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		var (
			tokensBefore, tokensAfter int64
			createdAt                 int64
		)
		rowErr = q.QueryRow(ctx,
			`SELECT upto_seq, COALESCE(kept_from_seq, 0), summary,
			        tokens_before, tokens_after, policy_version, summary_hash,
			        COALESCE(request_id, ''), created_at
			 FROM checkpoints
			 WHERE tenant_id = ?1 AND session_id = ?2 AND kept_from_seq IS NOT NULL
			 ORDER BY upto_seq DESC LIMIT 1`,
			tenantID.String(), sessionID.String()).
			Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &tokensBefore, &tokensAfter,
				&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &createdAt)
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		cp.TokensBefore = int(tokensBefore)
		cp.TokensAfter = int(tokensAfter)
		cp.CreatedAt = time.UnixMicro(createdAt).UTC()
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Checkpoint{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return Checkpoint{}, false, fmt.Errorf("kernel: load checkpoint: %w", sqliteFail(err))
	}
	if !found {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return Checkpoint{}, false, existsErr
		}
		if !exists {
			return Checkpoint{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return Checkpoint{}, false, nil
	}
	return cp, true, nil
}

// CheckpointByRequest resolves a manual-compaction requestId to the projection
// its earlier call produced. A missing session answers ErrNotFound.
func (s *SQLiteStore) CheckpointByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Checkpoint, bool, error) {
	var (
		cp     Checkpoint
		found  bool
		rowErr error
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		var (
			tokensBefore, tokensAfter int64
			createdAt                 int64
		)
		rowErr = q.QueryRow(ctx,
			`SELECT upto_seq, kept_from_seq, summary,
			        tokens_before, tokens_after, policy_version, summary_hash,
			        request_id, created_at
			 FROM checkpoint_requests
			 WHERE tenant_id = ?1 AND session_id = ?2 AND request_id = ?3`,
			tenantID.String(), sessionID.String(), requestID).
			Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &tokensBefore, &tokensAfter,
				&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &createdAt)
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		cp.TokensBefore = int(tokensBefore)
		cp.TokensAfter = int(tokensAfter)
		cp.CreatedAt = time.UnixMicro(createdAt).UTC()
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Checkpoint{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return Checkpoint{}, false, fmt.Errorf("kernel: checkpoint by request: %w", sqliteFail(err))
	}
	if !found {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return Checkpoint{}, false, existsErr
		}
		if !exists {
			return Checkpoint{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return Checkpoint{}, false, nil
	}
	return cp, true, nil
}

// FindDedupe looks up one committed event by its namespaced dedupe key without
// taking the writer lock. A missing key or session answers found=false; a
// session under an unroutable tenant cannot exist, so it answers found=false
// too (Kernel.Lookup follows with SessionExists, which reports ErrNotFound).
func (s *SQLiteStore) FindDedupe(ctx context.Context, tenantID, sessionID uuid.UUID, key string) (Event, bool, error) {
	if key == "" {
		return Event{}, false, nil
	}
	var (
		ev      Event
		payload []byte
		found   bool
		rowErr  error
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rowErr = q.QueryRow(ctx,
			`SELECT seq, kind, payload FROM events
			 WHERE tenant_id = ?1 AND session_id = ?2 AND dedupe_key = ?3`,
			tenantID.String(), sessionID.String(), key).Scan(&ev.Seq, &ev.Kind, &payload)
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		ev.Payload = payload
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Event{}, false, nil
		}
		return Event{}, false, fmt.Errorf("kernel: dedupe lookup: %w", sqliteFail(err))
	}
	if !found {
		return Event{}, false, nil
	}
	return ev, true, nil
}

// SessionExists reports whether the (tenant, session) pair exists. An
// unroutable tenant cannot own sessions, so it answers false, nil exactly as a
// PostgreSQL query over a missing tenant row would.
func (s *SQLiteStore) SessionExists(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
	var exists bool
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		var found int64
		if err := q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
			tenantID.String(), sessionID.String()).Scan(&found); err != nil {
			return err
		}
		exists = found != 0
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return false, nil
		}
		return false, fmt.Errorf("kernel: session probe: %w", sqliteFail(err))
	}
	return exists, nil
}

// PruneCheckpoints deletes old checkpoint projections on the tenant file. The
// newest anchored projection always survives (it is the session's only recovery
// anchor) and events are never touched. A missing session answers ErrNotFound.
func (s *SQLiteStore) PruneCheckpoints(ctx context.Context, tenantID, sessionID uuid.UUID, req PruneRequest) (int64, error) {
	if req.MaxCheckpoints == 0 && req.TTL == 0 {
		return 0, nil
	}
	var ttlSeconds int64
	if req.TTL > 0 {
		ttlSeconds = int64(req.TTL / time.Second)
		if ttlSeconds == 0 {
			ttlSeconds = 1
		}
	}
	now := time.Now().UTC().UnixMicro()
	var pruned int64
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM checkpoints
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND (
			        kept_from_seq IS NULL
			        OR (
			            upto_seq <> (
			                SELECT COALESCE(max(upto_seq), -1) FROM checkpoints
			                 WHERE tenant_id = ?1 AND session_id = ?2 AND kept_from_seq IS NOT NULL
			            )
			            AND (
			                (?3 > 0 AND upto_seq IN (
			                    SELECT upto_seq FROM (
			                        SELECT upto_seq, row_number() OVER (ORDER BY upto_seq DESC) AS rn
			                          FROM checkpoints
			                         WHERE tenant_id = ?1 AND session_id = ?2 AND kept_from_seq IS NOT NULL
			                    ) ranked WHERE rn > ?3
			                ))
			                OR
			                (?4 > 0 AND created_at < ?5)
			            )
			        )
			    )`,
			tenantID.String(), sessionID.String(), req.MaxCheckpoints, ttlSeconds, now-ttlSeconds*1_000_000)
		if err != nil {
			return sqliteFail(err)
		}
		pruned = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: prune checkpoints: %w", sqliteFail(err))
	}
	if pruned == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return pruned, nil
}

// PruneCheckpointRequests bounds the manual-compaction idempotency ledger
// independently of the projection, exactly like PostgreSQL. Events and
// checkpoints are never touched.
func (s *SQLiteStore) PruneCheckpointRequests(ctx context.Context, tenantID, sessionID uuid.UUID, req CheckpointRequestPruneRequest) (int64, error) {
	if req.MaxRequests == 0 && req.TTL == 0 {
		return 0, nil
	}
	var ttlSeconds int64
	if req.TTL > 0 {
		ttlSeconds = int64(req.TTL / time.Second)
		if ttlSeconds == 0 {
			ttlSeconds = 1
		}
	}
	now := time.Now().UTC().UnixMicro()
	var pruned int64
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM checkpoint_requests
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND (
			        (?3 > 0 AND request_id IN (
			            SELECT request_id FROM (
			                SELECT request_id, row_number() OVER (ORDER BY created_at DESC, request_id DESC) AS rn
			                  FROM checkpoint_requests
			                 WHERE tenant_id = ?1 AND session_id = ?2
			            ) ranked WHERE rn > ?3
			        ))
			        OR
			        (?4 > 0 AND created_at < ?5)
			    )`,
			tenantID.String(), sessionID.String(), req.MaxRequests, ttlSeconds, now-ttlSeconds*1_000_000)
		if err != nil {
			return sqliteFail(err)
		}
		pruned = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: prune checkpoint requests: %w", sqliteFail(err))
	}
	if pruned == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return pruned, nil
}

// SaveCompactionTask upserts one in-flight task row on the tenant file
// (tenant schema v18). The write is gated on the session row existing, exactly
// like PostgreSQL's INSERT ... WHERE EXISTS, so a foreign or missing session
// answers ErrNotFound instead of writing an orphan task.
func (s *SQLiteStore) SaveCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, checkpoint CompactionTaskCheckpoint) error {
	var retryUntil any
	if !checkpoint.RetryUntil.IsZero() {
		retryUntil = checkpoint.RetryUntil.UTC().UnixMicro()
	}
	var written bool
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		exists, err := sqliteSessionExistsTx(ctx, tx, tenantID, sessionID)
		if err != nil {
			return err
		}
		if !exists {
			return nil
		}
		// A strictly increasing stamp, not the raw clock: two saves in the same
		// microsecond still order by write order, so the list (and the prune
		// that keeps the newest rows) is deterministic.
		now := sqliteNextTaskStamp()
		if _, err := tx.Exec(ctx,
			`INSERT INTO compaction_tasks (
			     tenant_id, session_id, request_id, phase, first_kept_seq, tail_seq,
			     tokens_before, policy_version, attempt, retry_until, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?11)
			 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
			 SET phase = ?4, first_kept_seq = ?5, tail_seq = ?6, tokens_before = ?7,
			     policy_version = ?8, attempt = ?9, retry_until = ?10, updated_at = ?11`,
			tenantID.String(), sessionID.String(), checkpoint.RequestID, checkpoint.Phase,
			checkpoint.FirstKeptSeq, checkpoint.TailSeq, checkpoint.TokensBefore,
			checkpoint.PolicyVersion, checkpoint.Attempt, retryUntil, now); err != nil {
			return sqliteFail(err)
		}
		written = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return sqliteSessionNotFound(tenantID, sessionID)
		}
		return fmt.Errorf("kernel: save compaction task: %w", sqliteFail(err))
	}
	if !written {
		return sqliteSessionNotFound(tenantID, sessionID)
	}
	return nil
}

// LoadCompactionTask returns one in-flight task checkpoint.
func (s *SQLiteStore) LoadCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (CompactionTaskCheckpoint, bool, error) {
	var (
		checkpoint CompactionTaskCheckpoint
		retryUntil sql.NullInt64
		found      bool
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rowErr := q.QueryRow(ctx,
			`SELECT request_id, phase, first_kept_seq, tail_seq, tokens_before,
			        policy_version, attempt, retry_until
			   FROM compaction_tasks
			  WHERE tenant_id = ?1 AND session_id = ?2 AND request_id = ?3`,
			tenantID.String(), sessionID.String(), requestID).
			Scan(&checkpoint.RequestID, &checkpoint.Phase, &checkpoint.FirstKeptSeq,
				&checkpoint.TailSeq, &checkpoint.TokensBefore, &checkpoint.PolicyVersion,
				&checkpoint.Attempt, &retryUntil)
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		if retryUntil.Valid {
			checkpoint.RetryUntil = time.UnixMicro(retryUntil.Int64).UTC()
		}
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return CompactionTaskCheckpoint{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return CompactionTaskCheckpoint{}, false, fmt.Errorf("kernel: load compaction task: %w", sqliteFail(err))
	}
	if !found {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return CompactionTaskCheckpoint{}, false, existsErr
		}
		if !exists {
			return CompactionTaskCheckpoint{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return checkpoint, found, nil
}

// ListCompactionTasks returns every in-flight task of one session, newest
// first.
func (s *SQLiteStore) ListCompactionTasks(ctx context.Context, tenantID, sessionID uuid.UUID) ([]CompactionTaskCheckpoint, error) {
	out := make([]CompactionTaskCheckpoint, 0)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT request_id, phase, first_kept_seq, tail_seq, tokens_before,
			        policy_version, attempt, retry_until
			   FROM compaction_tasks
			  WHERE tenant_id = ?1 AND session_id = ?2
			  ORDER BY updated_at DESC, rowid DESC`,
			tenantID.String(), sessionID.String())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				checkpoint CompactionTaskCheckpoint
				retryUntil sql.NullInt64
			)
			if err := rows.Scan(&checkpoint.RequestID, &checkpoint.Phase, &checkpoint.FirstKeptSeq,
				&checkpoint.TailSeq, &checkpoint.TokensBefore, &checkpoint.PolicyVersion,
				&checkpoint.Attempt, &retryUntil); err != nil {
				return err
			}
			if retryUntil.Valid {
				checkpoint.RetryUntil = time.UnixMicro(retryUntil.Int64).UTC()
			}
			out = append(out, checkpoint)
		}
		return rows.Err()
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: list compaction tasks: %w", sqliteFail(err))
	}
	if len(out) == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return nil, existsErr
		}
		if !exists {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return out, nil
}

// DeleteCompactionTask removes a finished or abandoned task. A missing row is a
// no-op; a missing session answers ErrNotFound.
func (s *SQLiteStore) DeleteCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) error {
	var (
		pruned    bool
		absentChk bool
	)
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM compaction_tasks
			  WHERE tenant_id = ?1 AND session_id = ?2 AND request_id = ?3`,
			tenantID.String(), sessionID.String(), requestID)
		if err != nil {
			return sqliteFail(err)
		}
		if tag.RowsAffected() > 0 {
			pruned = true
			return nil
		}
		exists, err := sqliteSessionExistsTx(ctx, tx, tenantID, sessionID)
		if err != nil {
			return err
		}
		absentChk = !exists
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return sqliteSessionNotFound(tenantID, sessionID)
		}
		return fmt.Errorf("kernel: delete compaction task: %w", sqliteFail(err))
	}
	if !pruned && absentChk {
		return sqliteSessionNotFound(tenantID, sessionID)
	}
	return nil
}

// PruneCompactionTasks keeps the newest MaxTasks task rows of one session. A
// missing session answers ErrNotFound; an empty set answers 0.
func (s *SQLiteStore) PruneCompactionTasks(ctx context.Context, tenantID, sessionID uuid.UUID, req CompactionTaskPruneRequest) (int64, error) {
	if req.MaxTasks == 0 {
		return 0, nil
	}
	var (
		pruned    int64
		absentChk bool
	)
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM compaction_tasks
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND request_id NOT IN (
			        SELECT request_id FROM compaction_tasks
			         WHERE tenant_id = ?1 AND session_id = ?2
			         ORDER BY updated_at DESC, rowid DESC
			         LIMIT ?3
			    )`,
			tenantID.String(), sessionID.String(), req.MaxTasks)
		if err != nil {
			return sqliteFail(err)
		}
		pruned = tag.RowsAffected()
		if pruned > 0 {
			return nil
		}
		exists, err := sqliteSessionExistsTx(ctx, tx, tenantID, sessionID)
		if err != nil {
			return err
		}
		absentChk = !exists
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: prune compaction tasks: %w", sqliteFail(err))
	}
	if pruned == 0 && absentChk {
		return 0, sqliteSessionNotFound(tenantID, sessionID)
	}
	return pruned, nil
}

// sqliteSessionExistsTx probes the session row inside the caller's tenant
// transaction; the package already has sqliteTenantAbsent and
// sqliteSessionNotFound for the surrounding error mapping.
func sqliteSessionExistsTx(ctx context.Context, tx store.TenantTx, tenantID, sessionID uuid.UUID) (bool, error) {
	var exists int64
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
		tenantID.String(), sessionID.String()).Scan(&exists); err != nil {
		return false, fmt.Errorf("kernel: session probe: %w", sqliteFail(err))
	}
	return exists != 0, nil
}
