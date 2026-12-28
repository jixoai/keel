package kernel

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

//go:embed schema/*.sql
var kernelSchemaFS embed.FS

// PGStore is the legacy PostgreSQL LogStore, kept only as a test-only seam for
// the existing KEEL_TEST_DSN integration suite (see NewPGTestOnly). It is NOT
// a production kernel backend: the kernel binds only github.com/liustack/sqlite
// (SQLiteStore is the production implementation). PostgreSQL remains supported
// only as an external storage mount provider for non-core namespaces
// (board/superagent/plugins). It consumes the storage contract (storage.DB)
// instead of a driver pool: the store's control-database handle
// (store.Store.ControlDB) is what callers pass. The SQL, locks and state
// machine remain PostgreSQL-specific, so the constructor requires the
// cross-process-lease capability and fails closed on a backend that does not
// declare it.
//
// PGStore owns its own transactions and treats the session row as the single
// linearization point:
//
//   - the sessions row carries owner / owner_epoch / lease_until, so the lease
//     authority sits on the same row whose lock already serializes sequence
//     allocation;
//   - Commit locks the session row (BeginSession) and re-reads the epoch there;
//   - Claim / Renew / Finish / Release take the session row lock first and only
//     then touch the runs row, so every transaction follows the fixed lock
//     order sessions -> runs (no claim/finish deadlock);
//   - the runs columns of the same names are a mirror for the legacy queue
//     scan and for run-status readers, written only under the session lock;
//   - every claim validates the run state in the claim write itself
//     (claimablePredicate), so a run settled between the candidate snapshot and
//     the write can never be resurrected;
//   - every write transaction is replayed on transient failures (deadlock /
//     serialization / lock unavailable) with the store's retry budget.
type PGStore struct {
	db      storage.DB
	retries atomic.Int64 // transient failures replayed (evidence for tests)
	// blobRefs is the reference projection sink (Store.AddRefTx). Nil means the
	// deployment did not wire blob lifecycle; commits then record no refs.
	blobRefs BlobRefSink
	// placementEnabled turns the claim-time placement admission contract on.
	// Production wires it when the placement module is enabled; tests and
	// deployments without placement keep the ungrouped claim path.
	placementEnabled bool
	tenantRunLimit   func(ctx context.Context, tenantID uuid.UUID) (int, error)
	// placementMemoryEstimator resolves a Run's memory estimate at claim
	// admission when the Run row carries none (memory-bounded groups).
	placementMemoryEstimator func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)
}

var _ LogStore = (*PGStore)(nil)

// PGOption configures optional PGStore seams.
type PGOption func(*PGStore)

// WithBlobRefs attaches the blob reference projection. It is a construction
// option (not mutable state) so a running store cannot silently switch sinks.
// Wire it with the same *store.Store whose ControlDB() handle was passed to
// NewPGTestOnly.
func WithBlobRefs(sink BlobRefSink) PGOption {
	return func(s *PGStore) { s.blobRefs = sink }
}

// WithPlacementAdmission enables claim-time placement admission using limit to
// resolve the tenant's run-concurrency quota (0 = unlimited). It is the
// production wiring; without it a claim only checks the lifecycle cancel/head
// invariants.
func WithPlacementAdmission(limit func(ctx context.Context, tenantID uuid.UUID) (int, error)) PGOption {
	return func(s *PGStore) { s.placementEnabled = true; s.tenantRunLimit = limit }
}

// WithPlacementMemoryEstimator wires the claim-time memory estimate resolver
// for memory-bounded placement groups (the same estimator the placement
// Service uses). Nil keeps unknown estimates fail-closed.
func WithPlacementMemoryEstimator(estimator func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)) PGOption {
	return func(s *PGStore) { s.placementMemoryEstimator = estimator }
}

// SetPlacementMemoryEstimator lets the composition root wire the estimator
// after the kernel store is constructed (wiring.New installs the placement
// service's estimator here). It is a startup-time setter.
func (s *PGStore) SetPlacementMemoryEstimator(estimator func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)) {
	s.placementMemoryEstimator = estimator
}

// NewPGTestOnly wraps a control-database handle and applies the kernel's
// additive migrations. It is a legacy integration-test seam, NOT a production
// constructor: `keel serve` and `cmd/runtime` bind only SQLite. Pass
// store.Store.ControlDB() — never a tenant-file handle; the database must
// already carry the base schema (store.Open migrates it). The handle must
// declare CrossProcessLeases, which is what makes the kernel's fenced session
// leases meaningful; other backends fail closed with storage.ErrUnsupported
// before any SQL runs. The architecture gate
// (internal/architecture/kernel_sqlite_only_test.go) rejects any production
// reference to this constructor.
func NewPGTestOnly(ctx context.Context, db storage.DB, opts ...PGOption) (*PGStore, error) {
	if db == nil {
		return nil, fmt.Errorf("kernel: PostgreSQL log store requires a storage handle")
	}
	if err := db.Capabilities().Require(storage.Capabilities{CrossProcessLeases: true}); err != nil {
		return nil, fmt.Errorf("kernel: PostgreSQL log store: %w", err)
	}
	s := &PGStore{db: db}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.Migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Migrate applies every file in schema/ in lexical order. It takes the same
// advisory lock store.Migrate takes, so the two migrations never run
// concurrently, and retries transient deadlock/serialization failures like the
// store does.
func (s *PGStore) Migrate(ctx context.Context) error {
	entries, err := fs.ReadDir(kernelSchemaFS, "schema")
	if err != nil {
		return fmt.Errorf("kernel: read migrations: %w", err)
	}
	var lastErr error
	for attempt := 0; attempt < retryBudget; attempt++ {
		if err := s.migrateOnce(ctx, entries); err != nil {
			lastErr = err
			if !isRetryableStorage(err) {
				return err
			}
			if waitErr := waitRetry(ctx, attempt); waitErr != nil {
				return waitErr
			}
			continue
		}
		return nil
	}
	return lastErr
}

func (s *PGStore) migrateOnce(ctx context.Context, entries []fs.DirEntry) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("kernel: migrate begin: %w", err)
	}
	defer tx.Rollback(ctx)
	// Same discipline as store.Migrate: SET LOCAL so the timeout-free session
	// never leaks into pooled connections; lock_timeout keeps a lock wait
	// bounded (55P03 is retried by the caller).
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"); err != nil {
		return fmt.Errorf("kernel: migrate settings: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(714322)"); err != nil {
		return fmt.Errorf("kernel: migrate lock: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		sql, err := kernelSchemaFS.ReadFile("schema/" + entry.Name())
		if err != nil {
			return fmt.Errorf("kernel: read %s: %w", entry.Name(), err)
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("kernel: migrate %s: %w", entry.Name(), err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: migrate commit: %w", err)
	}
	return nil
}

// isRetryableStorage reports a failure the storage contract classified as safe
// to replay (serialization failure, deadlock, lock unavailable). The adapter
// attaches storage.ErrTransient while keeping the driver error in the chain.
func isRetryableStorage(err error) bool {
	return errors.Is(err, storage.ErrTransient)
}

// retryTx replays a whole transaction on transient failures. Each attempt
// starts from a fresh transaction; the operations are conditional (owner+epoch
// guarded) so a replay can never double-apply.
func (s *PGStore) retryTx(ctx context.Context, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt < retryBudget; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err
		if !isRetryableTx(err) && !isRetryableStorage(err) {
			return err
		}
		s.retries.Add(1)
		if waitErr := waitRetry(ctx, attempt); waitErr != nil {
			return waitErr
		}
	}
	return lastErr
}

// pgFail normalizes a storage failure, marking transient transaction failures
// so the kernel's Commit retry loop can replay the whole attempt.
func pgFail(err error) error {
	if err == nil {
		return nil
	}
	if isRetryableStorage(err) {
		return markRetryable(err)
	}
	return err
}

// BeginSession opens the session transaction: it takes the tenant stop-epoch
// shared lock before locking the session row (the BeginStop lock order), then
// locks the session — the linearization point shared with Claim / Renew /
// Finish — and fails with ErrNotFound for a pair that does not exist.
func (s *PGStore) BeginSession(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionTxn, error) {
	return s.beginSession(ctx, tenantID, sessionID, true)
}

// BeginSessionForKind preserves the lock contract per commit kind: a
// user.message may create a Run and therefore takes the shared stop epoch;
// other commits do not need the epoch (task 2.2). BeginSession remains the
// safe default for direct when tests call it.
func (s *PGStore) BeginSessionForKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (SessionTxn, error) {
	return s.beginSession(ctx, tenantID, sessionID, kind == KindUserMessage)
}

func (s *PGStore) beginSession(ctx context.Context, tenantID, sessionID uuid.UUID, lockEpoch bool) (SessionTxn, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("kernel: begin session: %w", pgFail(err))
	}
	var epoch int64
	if lockEpoch {
		epoch, err = store.LockStopEpochSharedTx(ctx, tx, false, tenantID, time.Now().UTC())
		if err != nil {
			tx.Rollback(ctx)
			return nil, fmt.Errorf("kernel: lock stop epoch: %w", pgFail(err))
		}
	}
	var (
		next       int64
		stateOwner string
		extStatus  string
	)
	err = tx.QueryRow(ctx,
		`SELECT next_seq, COALESCE(state_owner, 'keel'), COALESCE(external_status, '')
		 FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&next, &stateOwner, &extStatus)
	if errors.Is(err, storage.ErrNotFound) {
		tx.Rollback(ctx)
		return nil, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
	}
	if err != nil {
		tx.Rollback(ctx)
		return nil, fmt.Errorf("kernel: lock session: %w", pgFail(err))
	}
	return &pgTxn{
		tx: tx, tenantID: tenantID, sessionID: sessionID, nextSeq: next,
		stateOwner: stateOwner, externalStatus: extStatus, blobRefs: s.blobRefs,
		epoch: epoch, epochLocked: lockEpoch,
	}, nil
}

// pgTxn is one session transaction; it holds the session row lock.
type pgTxn struct {
	tx          storage.Tx
	done        bool // Commit or Rollback already closed the transaction
	tenantID    uuid.UUID
	sessionID   uuid.UUID
	nextSeq     int64
	epoch       int64
	epochLocked bool
	// stateOwner and externalStatus are read by the same locking SELECT that
	// BeginSession already runs, so the external-lane check costs no extra
	// query.
	stateOwner     string
	externalStatus string
	// blobRefs records the event's blob references inside this transaction.
	blobRefs BlobRefSink
}

func (t *pgTxn) Lease(ctx context.Context) (LeaseState, error) {
	scope := Scope{TenantID: t.tenantID, SessionID: t.sessionID}
	state, _, err := sessionLease(ctx, t.tx, scope)
	return state, err
}

// CheckOwnerFence refuses an owner commit once the head Run is canceling or
// canceled, or carries a durable run_cancels tombstone. It runs under the
// session lock the commit transaction already holds.
func (t *pgTxn) CheckOwnerFence(ctx context.Context, token OwnerToken) error {
	_ = token
	var (
		runID  uuid.UUID
		status string
		tomb   bool
	)
	err := t.tx.QueryRow(ctx,
		`SELECT r.run_id, r.status, EXISTS (
		        SELECT 1 FROM run_cancels c
		         WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id)
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = $1 AND r.session_id = $2`,
		t.tenantID, t.sessionID).Scan(&runID, &status, &tomb)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("kernel: check run fence: %w", pgFail(err))
	}
	if tomb || status == RunStatusCanceling || status == RunStatusCanceled {
		return ErrRunCanceled
	}
	return nil
}

func (t *pgTxn) ExternalState(context.Context) (ExternalState, error) {
	return ExternalState{StateOwner: t.stateOwner, Status: t.externalStatus}, nil
}

func (t *pgTxn) Dedupe(ctx context.Context, key string) (Event, bool, error) {
	if key == "" {
		return Event{}, false, nil
	}
	var ev Event
	err := t.tx.QueryRow(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2 AND dedupe_key = $3`,
		t.tenantID, t.sessionID, key).Scan(&ev.Seq, &ev.Kind, &ev.Payload)
	if errors.Is(err, storage.ErrNotFound) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("kernel: dedupe lookup: %w", pgFail(err))
	}
	return ev, true, nil
}

// FindToolCall answers the pairing check with one indexed lookup: the partial
// GIN index on assistant payloads (schema/0002) lets the jsonpath probe find
// the newest message carrying the call without scanning the log. Should the
// index be missing the query still answers correctly (filtered reverse scan),
// which is what the README records as the degraded mode.
func (t *pgTxn) FindToolCall(ctx context.Context, callID string) (ToolCallRef, bool, error) {
	path, err := toolCallPath(callID)
	if err != nil {
		return ToolCallRef{}, false, err
	}
	var (
		seq     int64
		payload []byte
	)
	err = t.tx.QueryRow(ctx,
		`SELECT seq, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2 AND kind = $3 AND payload @? $4::jsonpath
		 ORDER BY seq DESC LIMIT 1`,
		t.tenantID, t.sessionID, string(KindAssistantMessage), path).Scan(&seq, &payload)
	if errors.Is(err, storage.ErrNotFound) {
		return ToolCallRef{}, false, nil
	}
	if err != nil {
		return ToolCallRef{}, false, fmt.Errorf("kernel: tool call lookup: %w", pgFail(err))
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

// HasInputEdit answers whether the session has any input.edit marker using an
// existence probe: no payload is read or parsed, so the cost is one session
// range scan under the lock the transaction already holds.
func (t *pgTxn) HasInputEdit(ctx context.Context) (bool, error) {
	var exists bool
	if err := t.tx.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM events
		    WHERE tenant_id = $1 AND session_id = $2 AND kind = $3)`,
		t.tenantID, t.sessionID, string(KindInputEdit)).Scan(&exists); err != nil {
		return false, fmt.Errorf("kernel: input edit probe: %w", pgFail(err))
	}
	return exists, nil
}

// InputFacts reads the ledger rows the pending-input projection folds: the
// submissions, the consumption facts, and the edit/withdraw markers. The scan is
// bounded to those four kinds and by seq inside the session transaction.
func (t *pgTxn) InputFacts(ctx context.Context) ([]PendingInputFact, error) {
	rows, err := t.tx.Query(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2
		   AND kind IN ($3, $4, $5, $6)
		 ORDER BY seq`,
		t.tenantID, t.sessionID,
		string(KindUserMessage), string(KindAssistantMessage),
		string(KindInputEdit), string(KindInputWithdraw))
	if err != nil {
		return nil, fmt.Errorf("kernel: input facts: %w", pgFail(err))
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
			return nil, fmt.Errorf("kernel: scan input fact: %w", pgFail(err))
		}
		out = append(out, PendingInputFact{Seq: seq, Kind: kind, Payload: payload})
	}
	return out, rows.Err()
}

// toolCallPath builds the jsonpath matching a toolCall block with this id. The
// id is JSON-escaped, so any id is safe, and the path travels as a bind
// parameter (never string-concatenated into SQL).
func toolCallPath(callID string) (string, error) {
	quoted, err := json.Marshal(callID)
	if err != nil {
		return "", fmt.Errorf("kernel: cannot encode tool call id: %w", err)
	}
	return `$.content[*] ? (@.type == "toolCall" && @.id == ` + string(quoted) + `)`, nil
}

func (t *pgTxn) Append(ctx context.Context, kind EventKind, payload json.RawMessage, dedupeKey string) (int64, error) {
	seq := t.nextSeq
	if _, err := t.tx.Exec(ctx,
		`UPDATE sessions SET next_seq = next_seq + 1, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`,
		t.tenantID, t.sessionID); err != nil {
		return 0, fmt.Errorf("kernel: allocate seq: %w", pgFail(err))
	}
	if _, err := t.tx.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key)
		 VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))`,
		t.tenantID, t.sessionID, seq, string(kind), []byte(payload), dedupeKey); err != nil {
		return 0, fmt.Errorf("kernel: insert event: %w", pgFail(err))
	}
	t.nextSeq = seq + 1
	if kind == KindUserMessage && t.stateOwner != StateOwnerExternal {
		now := time.Now().UTC()
		if kernelInputDelivery(payload) == DeliveryGuide {
			joined, err := store.JoinGuideInputTx(ctx, t.tx, false, t.tenantID, t.sessionID, seq, now)
			if err != nil {
				return 0, fmt.Errorf("kernel: join guide input: %w", pgFail(err))
			}
			if joined {
				return seq, nil
			}
		}
		card, err := store.EnsureInputTaskCardTx(ctx, t.tx, false, t.tenantID, t.sessionID, kernelInputTitle(payload), now)
		if err != nil {
			return 0, fmt.Errorf("kernel: ensure input task card: %w", pgFail(err))
		}
		// The card helper may have appended task.created (allocating a seq);
		// synchronize the in-memory allocator with the session row.
		if err := t.tx.QueryRow(ctx,
			`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
			t.tenantID, t.sessionID).Scan(&t.nextSeq); err != nil {
			return 0, fmt.Errorf("kernel: refresh next_seq after task card: %w", pgFail(err))
		}
		if !t.epochLocked {
			return 0, fmt.Errorf("kernel: input run creation requires the shared stop-epoch lock: %w", ErrInvalidRequest)
		}
		if _, err := store.CreateRunForInputTx(ctx, t.tx, false, t.tenantID, t.sessionID, t.epoch,
			store.CreateRunRequest{TaskID: card.TaskID, Kind: store.RunKindUserTurn, StartSeq: seq, PendingInput: true},
			now); err != nil {
			return 0, fmt.Errorf("kernel: create input run: %w", pgFail(err))
		}
	}
	return seq, nil
}

// AddBlobRefs projects the staged event's blob references through the sink,
// inside the append transaction. A nil sink is a deployment without blob
// lifecycle: the append still succeeds and no refs are recorded.
func (t *pgTxn) AddBlobRefs(ctx context.Context, eventSeq int64, blobIDs []uuid.UUID) error {
	if t.blobRefs == nil {
		return nil
	}
	for _, blobID := range blobIDs {
		// The kernel's transaction already is the storage contract's Tx, so the
		// sink records the reference without any driver adaptation.
		if err := t.blobRefs.AddRefTx(ctx, t.tx, t.tenantID, blobID, t.sessionID, eventSeq); err != nil {
			return fmt.Errorf("kernel: record blob ref: %w", pgFail(err))
		}
	}
	return nil
}

func (t *pgTxn) Commit(ctx context.Context) error {
	t.done = true
	if err := t.tx.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: commit event: %w", pgFail(err))
	}
	return nil
}

func (t *pgTxn) Rollback(ctx context.Context) error {
	if t.done {
		return nil
	}
	t.done = true
	return t.tx.Rollback(ctx)
}

// sessionLeaseSQL reads the lease authority from the session row.
const sessionLeaseSQL = `SELECT COALESCE(owner, ''), owner_epoch,
	       COALESCE(owner IS NOT NULL AND lease_until IS NOT NULL, false),
	       COALESCE(lease_until > now(), false),
	       COALESCE(lease_until, 'epoch'::timestamptz)
	FROM sessions WHERE tenant_id = $1 AND session_id = $2`

// sessionLease reads the lease authority of one session. found=false means the
// session row itself does not exist.
func sessionLease(ctx context.Context, q storage.RowQueryer, scope Scope) (LeaseState, bool, error) {
	var (
		owner string
		epoch int64
		until time.Time
	)
	state := LeaseState{}
	err := q.QueryRow(ctx, sessionLeaseSQL, scope.TenantID, scope.SessionID).
		Scan(&owner, &epoch, &state.Found, &state.Live, &until)
	if errors.Is(err, storage.ErrNotFound) {
		return LeaseState{}, false, nil
	}
	if err != nil {
		return LeaseState{}, false, fmt.Errorf("kernel: session lease: %w", pgFail(err))
	}
	state.Lease = Lease{Scope: scope, Token: OwnerToken{Owner: owner, Epoch: epoch}, Until: until}
	return state, true, nil
}

// LoadEvents reads a page of the log; an empty page is checked against the
// sessions row so a foreign or missing session answers ErrNotFound.
func (s *PGStore) LoadEvents(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq int64, limit int) ([]Event, error) {
	rows, err := s.db.Query(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2 AND seq > $3
		 ORDER BY seq LIMIT $4`, tenantID, sessionID, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel: load events: %w", err)
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.Payload); err != nil {
			return nil, fmt.Errorf("kernel: scan event: %w", err)
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		exists, err := s.SessionExists(ctx, tenantID, sessionID)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return out, nil
}

// TaskLedgerSeq is the ledger's newest task.* sequence. The partial index
// events_task_seq (schema.sql) keeps the MAX on the task rows; the query
// validates the (tenant, session) pair with a non-empty answer, so a session
// that has no task event yet answers 0 only when it exists (a missing one
// answers ErrNotFound).
func (s *PGStore) TaskLedgerSeq(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int64, error) {
	var seq int64
	err := s.db.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM events
		  WHERE tenant_id = $1 AND session_id = $2
		    AND ($3 <= 0 OR seq < $3)
		    AND kind IN ('task.created','task.updated','task.attached',
		                 'task.detached','task.closed','task.note')`,
		tenantID, sessionID, beforeSeq).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("kernel: task ledger seq: %w", pgFail(err))
	}
	if seq == 0 {
		// A non-zero task sequence proves the session exists; only the empty
		// answer needs the existence probe to tell "no task event yet" from
		// "no such session".
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return seq, nil
}

// SaveCheckpoint upserts a compaction projection. The event log is untouched;
// a retry of the same compaction (same event seq) updates rather than
// duplicates, and a later tail anchor fills kept_from_seq without clearing a
// value already recorded. A missing (or foreign) session answers ErrNotFound:
// the guarded INSERT cannot create a projection for a session that does not
// exist, matching the in-memory implementation and every other write path. A
// non-empty requestId is unique per session (partial unique index), so a
// replayed manual compaction for a different seq fails instead of creating a
// second projection.
func (s *PGStore) SaveCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID, rec CheckpointRecord) error {
	summaryHash := CheckpointSummaryHash(rec.Summary)
	if rec.SummaryHash == "" {
		rec.SummaryHash = summaryHash
	} else if rec.SummaryHash != summaryHash {
		return fmt.Errorf("kernel: checkpoint summary hash does not match the summary")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("kernel: save checkpoint: %w", pgFail(err))
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx,
		`INSERT INTO checkpoints (tenant_id, session_id, upto_seq, kept_from_seq, summary,
		                          tokens_before, tokens_after, policy_version, summary_hash, request_id)
		 SELECT $1, $2, $3, NULLIF($4, 0), $5, $6, $7, $8, $9, NULLIF($10, '')
		 WHERE EXISTS (SELECT 1 FROM sessions WHERE tenant_id = $1 AND session_id = $2)
		 ON CONFLICT (tenant_id, session_id, upto_seq) DO UPDATE
		 SET summary = EXCLUDED.summary,
		     summary_hash = EXCLUDED.summary_hash,
		     kept_from_seq = COALESCE(EXCLUDED.kept_from_seq, checkpoints.kept_from_seq),
		     tokens_before = CASE WHEN EXCLUDED.tokens_before <> 0 OR checkpoints.tokens_before = 0
		                          THEN EXCLUDED.tokens_before ELSE checkpoints.tokens_before END,
		     tokens_after = CASE WHEN EXCLUDED.tokens_after <> 0 OR checkpoints.tokens_after = 0
		                         THEN EXCLUDED.tokens_after ELSE checkpoints.tokens_after END,
		     policy_version = CASE WHEN EXCLUDED.policy_version <> '' THEN EXCLUDED.policy_version
		                           ELSE checkpoints.policy_version END,
		     request_id = COALESCE(EXCLUDED.request_id, checkpoints.request_id)`,
		tenantID, sessionID, rec.UptoSeq, rec.KeptFromSeq, rec.Summary,
		rec.TokensBefore, rec.TokensAfter, rec.PolicyVersion, rec.SummaryHash, rec.RequestID)
	if err != nil {
		return fmt.Errorf("kernel: save checkpoint: %w", pgFail(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
	}
	if rec.RequestID != "" {
		// The idempotency ledger copies the final projection row (the upsert may
		// have preserved an earlier tail anchor/accounting) and is independent of
		// checkpoint pruning. A reused requestId for a different seq updates
		// nothing and fails the transaction.
		tag, err := tx.Exec(ctx,
			`INSERT INTO checkpoint_requests
			     (tenant_id, session_id, request_id, upto_seq, kept_from_seq, summary, summary_hash,
			      tokens_before, tokens_after, policy_version, created_at)
			 SELECT tenant_id, session_id, $3,
			        upto_seq, COALESCE(kept_from_seq, 0), summary, summary_hash,
			        tokens_before, tokens_after, policy_version, now()
			   FROM checkpoints
			  WHERE tenant_id = $1 AND session_id = $2 AND upto_seq = $4
			 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
			 SET upto_seq = EXCLUDED.upto_seq,
			     kept_from_seq = EXCLUDED.kept_from_seq,
			     summary = EXCLUDED.summary,
			     summary_hash = EXCLUDED.summary_hash,
			     tokens_before = EXCLUDED.tokens_before,
			     tokens_after = EXCLUDED.tokens_after,
			     policy_version = EXCLUDED.policy_version
			 WHERE checkpoint_requests.upto_seq = EXCLUDED.upto_seq`,
			tenantID, sessionID, rec.RequestID, rec.UptoSeq)
		if err != nil {
			return fmt.Errorf("kernel: save checkpoint request: %w", pgFail(err))
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("kernel: checkpoint requestId already produced a different checkpoint")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: save checkpoint: %w", pgFail(err))
	}
	return nil
}

// LoadCheckpoint returns the newest checkpoint of the session. A missing row
// answers found=false; a missing session answers ErrNotFound, mirroring
// LoadEvents.
func (s *PGStore) LoadCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID) (Checkpoint, bool, error) {
	var cp Checkpoint
	err := s.db.QueryRow(ctx,
		`SELECT upto_seq, COALESCE(kept_from_seq, 0), summary,
		        tokens_before, tokens_after, policy_version, summary_hash, COALESCE(request_id, ''), created_at
		 FROM checkpoints
		 WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
		 ORDER BY upto_seq DESC LIMIT 1`, tenantID, sessionID).
		Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &cp.TokensBefore, &cp.TokensAfter,
			&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &cp.CreatedAt)
	if errors.Is(err, storage.ErrNotFound) {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return Checkpoint{}, false, existsErr
		}
		if !exists {
			return Checkpoint{}, false, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("kernel: load checkpoint: %w", pgFail(err))
	}
	return cp, true, nil
}

// CheckpointByRequest resolves a manual-compaction requestId to its projection.
func (s *PGStore) CheckpointByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Checkpoint, bool, error) {
	var cp Checkpoint
	err := s.db.QueryRow(ctx,
		`SELECT upto_seq, kept_from_seq, summary,
		        tokens_before, tokens_after, policy_version, summary_hash, request_id, created_at
		 FROM checkpoint_requests
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID).
		Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &cp.TokensBefore, &cp.TokensAfter,
			&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &cp.CreatedAt)
	if errors.Is(err, storage.ErrNotFound) {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return Checkpoint{}, false, existsErr
		}
		if !exists {
			return Checkpoint{}, false, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("kernel: checkpoint by request: %w", pgFail(err))
	}
	return cp, true, nil
}

// PruneCheckpoints deletes old checkpoint projections. The newest projection is
// always kept (it is the session's only recovery anchor); events are never
// touched. A missing session answers ErrNotFound like every other write.
func (s *PGStore) PruneCheckpoints(ctx context.Context, tenantID, sessionID uuid.UUID, req PruneRequest) (int64, error) {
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
	tag, err := s.db.Exec(ctx,
		`WITH ranked AS (
		     SELECT upto_seq, created_at,
		            row_number() OVER (ORDER BY upto_seq DESC) AS rn
		     FROM checkpoints
		     WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
		 ),
		 newest AS (
		     SELECT max(upto_seq) AS seq FROM checkpoints
		     WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
		 )
		 DELETE FROM checkpoints c
		 WHERE c.tenant_id = $1 AND c.session_id = $2
		   AND (
		       c.kept_from_seq IS NULL
		       OR (
		           c.upto_seq <> COALESCE((SELECT seq FROM newest), -1)
		           AND (
		               ($3 > 0 AND c.upto_seq IN (SELECT upto_seq FROM ranked WHERE rn > $3))
		               OR
		               ($4 > 0 AND c.created_at < now() - make_interval(secs => $4))
		           )
		       )
		   )`,
		tenantID, sessionID, req.MaxCheckpoints, ttlSeconds)
	if err != nil {
		return 0, fmt.Errorf("kernel: prune checkpoints: %w", pgFail(err))
	}
	if tag.RowsAffected() == 0 {
		// Distinguish "nothing to prune" from a missing session without failing
		// the caller: the guarded DELETE cannot tell them apart.
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return tag.RowsAffected(), nil
}

// PruneCheckpointRequests bounds the manual-compaction idempotency ledger
// independently of the checkpoint projection. A missing session answers
// ErrNotFound; an empty ledger answers 0.
func (s *PGStore) PruneCheckpointRequests(ctx context.Context, tenantID, sessionID uuid.UUID, req CheckpointRequestPruneRequest) (int64, error) {
	var ttlSeconds int64
	if req.TTL > 0 {
		ttlSeconds = int64(req.TTL / time.Second)
		if ttlSeconds == 0 {
			ttlSeconds = 1
		}
	}
	tag, err := s.db.Exec(ctx,
		`WITH ranked AS (
		     SELECT request_id, created_at,
		            row_number() OVER (ORDER BY created_at DESC, request_id DESC) AS rn
		     FROM checkpoint_requests
		     WHERE tenant_id = $1 AND session_id = $2
		 )
		 DELETE FROM checkpoint_requests c
		 WHERE c.tenant_id = $1 AND c.session_id = $2
		   AND (
		       ($3 > 0 AND c.request_id IN (SELECT request_id FROM ranked WHERE rn > $3))
		       OR
		       ($4 > 0 AND c.created_at < now() - make_interval(secs => $4))
		   )`,
		tenantID, sessionID, req.MaxRequests, ttlSeconds)
	if err != nil {
		return 0, fmt.Errorf("kernel: prune checkpoint requests: %w", pgFail(err))
	}
	if tag.RowsAffected() == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return tag.RowsAffected(), nil
}

// SaveCompactionTask upserts one in-flight task checkpoint keyed by request
// ID. A missing (or foreign) session answers ErrNotFound: the guarded INSERT
// cannot create recovery state for a session that does not exist.
func (s *PGStore) SaveCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, checkpoint CompactionTaskCheckpoint) error {
	var retryUntil any
	if !checkpoint.RetryUntil.IsZero() {
		retryUntil = checkpoint.RetryUntil
	}
	tag, err := s.db.Exec(ctx,
		`INSERT INTO compaction_tasks (
		     tenant_id, session_id, request_id, phase, first_kept_seq, tail_seq,
		     tokens_before, policy_version, attempt, retry_until)
		 SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		 WHERE EXISTS (SELECT 1 FROM sessions WHERE tenant_id = $1 AND session_id = $2)
		 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
		 SET phase = EXCLUDED.phase,
		     first_kept_seq = EXCLUDED.first_kept_seq,
		     tail_seq = EXCLUDED.tail_seq,
		     tokens_before = EXCLUDED.tokens_before,
		     policy_version = EXCLUDED.policy_version,
		     attempt = EXCLUDED.attempt,
		     retry_until = EXCLUDED.retry_until,
		     updated_at = now()`,
		tenantID, sessionID, checkpoint.RequestID, checkpoint.Phase,
		checkpoint.FirstKeptSeq, checkpoint.TailSeq, checkpoint.TokensBefore,
		checkpoint.PolicyVersion, checkpoint.Attempt, retryUntil)
	if err != nil {
		return fmt.Errorf("kernel: save compaction task: %w", pgFail(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
	}
	return nil
}

// LoadCompactionTask returns one in-flight task checkpoint.
func (s *PGStore) LoadCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (CompactionTaskCheckpoint, bool, error) {
	var (
		checkpoint CompactionTaskCheckpoint
		retryUntil *time.Time
	)
	err := s.db.QueryRow(ctx,
		`SELECT request_id, phase, first_kept_seq, tail_seq, tokens_before,
		        policy_version, attempt, retry_until
		 FROM compaction_tasks
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID).
		Scan(&checkpoint.RequestID, &checkpoint.Phase, &checkpoint.FirstKeptSeq,
			&checkpoint.TailSeq, &checkpoint.TokensBefore, &checkpoint.PolicyVersion,
			&checkpoint.Attempt, &retryUntil)
	if errors.Is(err, storage.ErrNotFound) {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return CompactionTaskCheckpoint{}, false, existsErr
		}
		if !exists {
			return CompactionTaskCheckpoint{}, false, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
		return CompactionTaskCheckpoint{}, false, nil
	}
	if err != nil {
		return CompactionTaskCheckpoint{}, false, fmt.Errorf("kernel: load compaction task: %w", pgFail(err))
	}
	if retryUntil != nil {
		checkpoint.RetryUntil = *retryUntil
	}
	return checkpoint, true, nil
}

// ListCompactionTasks returns every in-flight task of one session.
func (s *PGStore) ListCompactionTasks(ctx context.Context, tenantID, sessionID uuid.UUID) ([]CompactionTaskCheckpoint, error) {
	rows, err := s.db.Query(ctx,
		`SELECT request_id, phase, first_kept_seq, tail_seq, tokens_before,
		        policy_version, attempt, retry_until
		 FROM compaction_tasks
		 WHERE tenant_id = $1 AND session_id = $2
		 ORDER BY updated_at DESC, request_id`, tenantID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("kernel: list compaction tasks: %w", pgFail(err))
	}
	defer rows.Close()
	var out []CompactionTaskCheckpoint
	for rows.Next() {
		var (
			checkpoint CompactionTaskCheckpoint
			retryUntil *time.Time
		)
		if err := rows.Scan(&checkpoint.RequestID, &checkpoint.Phase, &checkpoint.FirstKeptSeq,
			&checkpoint.TailSeq, &checkpoint.TokensBefore, &checkpoint.PolicyVersion,
			&checkpoint.Attempt, &retryUntil); err != nil {
			return nil, fmt.Errorf("kernel: scan compaction task: %w", pgFail(err))
		}
		if retryUntil != nil {
			checkpoint.RetryUntil = *retryUntil
		}
		out = append(out, checkpoint)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("kernel: list compaction tasks: %w", pgFail(err))
	}
	if len(out) == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return nil, existsErr
		}
		if !exists {
			return nil, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return out, nil
}

// DeleteCompactionTask removes a finished or abandoned task. A missing row is
// a no-op; a missing session answers ErrNotFound.
func (s *PGStore) DeleteCompactionTask(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) error {
	tag, err := s.db.Exec(ctx,
		`DELETE FROM compaction_tasks
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID)
	if err != nil {
		return fmt.Errorf("kernel: delete compaction task: %w", pgFail(err))
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
	if existsErr != nil {
		return existsErr
	}
	if !exists {
		return fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
	}
	return nil
}

// PruneCompactionTasks keeps the newest MaxTasks task rows of one session. A
// missing session answers ErrNotFound; an empty set answers 0.
func (s *PGStore) PruneCompactionTasks(ctx context.Context, tenantID, sessionID uuid.UUID, req CompactionTaskPruneRequest) (int64, error) {
	if req.MaxTasks == 0 {
		return 0, nil
	}
	tag, err := s.db.Exec(ctx,
		`DELETE FROM compaction_tasks c
		 WHERE c.tenant_id = $1 AND c.session_id = $2
		   AND c.request_id NOT IN (
		       SELECT request_id FROM compaction_tasks
		        WHERE tenant_id = $1 AND session_id = $2
		        ORDER BY updated_at DESC, request_id DESC
		        LIMIT $3
		   )`,
		tenantID, sessionID, req.MaxTasks)
	if err != nil {
		return 0, fmt.Errorf("kernel: prune compaction tasks: %w", pgFail(err))
	}
	if tag.RowsAffected() == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return 0, existsErr
		}
		if !exists {
			return 0, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return tag.RowsAffected(), nil
}

// FindDedupe looks up one committed event by its namespaced dedupe key.
func (s *PGStore) FindDedupe(ctx context.Context, tenantID, sessionID uuid.UUID, key string) (Event, bool, error) {
	if key == "" {
		return Event{}, false, nil
	}
	var ev Event
	err := s.db.QueryRow(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2 AND dedupe_key = $3`,
		tenantID, sessionID, key).Scan(&ev.Seq, &ev.Kind, &ev.Payload)
	if errors.Is(err, storage.ErrNotFound) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("kernel: dedupe lookup: %w", err)
	}
	return ev, true, nil
}

// SessionExists reports whether the (tenant, session) pair exists.
func (s *PGStore) SessionExists(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = $1 AND session_id = $2)`,
		tenantID, sessionID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("kernel: session probe: %w", err)
	}
	return exists, nil
}

// claimablePredicate builds the predicate that makes a run claimable: pending,
// or running with an expired (or never set) lease. alias qualifies every column
// for the joined candidate scan ("" for the single-table guard write). The
// predicate is used both to pick a candidate and to guard the claim write
// itself, so a run settled between the candidate snapshot and the write cannot
// be resurrected. The lease columns here are the runs mirror; the authority is
// the session row, which the claim holds.
func claimablePredicate(alias string) string {
	return alias + `status IN ('pending', 'running') AND NOT EXISTS (
		SELECT 1 FROM run_cancels c
		 WHERE c.tenant_id = ` + alias + `tenant_id AND c.run_id = ` + alias + `run_id) AND (` + alias + `status = 'pending' OR (` + alias + `status = 'running' AND NOT EXISTS (
		SELECT 1 FROM run_attempts la
		 WHERE la.tenant_id = ` + alias + `tenant_id AND la.run_id = ` + alias + `run_id
		   AND la.status IN ('running', 'canceling')
		   AND la.lease_until IS NOT NULL AND la.lease_until > now())))`
}

// claimCandidate picks one runnable run without locking its session row. The
// claim transaction first takes the tenant placement advisory lock (task 3.9),
// then locks the session; the runs row is only a hint here and re-validated by
// the guarded claim.
var claimCandidate = `SELECT r.tenant_id, r.session_id
	FROM runs r
	JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
	                AND s.head_run_id = r.run_id
	WHERE (` + claimablePredicate("r.") + `)
	  AND (s.lease_until IS NULL OR s.lease_until < now())
	  AND s.state_owner <> 'external'
	ORDER BY r.updated_at
	LIMIT 1`

// claimCandidateWithPlacement filters the global scan to Runs this worker can
// advance under the placement lease: a missing placement (claim admission
// records placement_unavailable and the reconciler owns assigning it), an
// expired placement (claim adopts it), or a live placement held by this worker.
// Another worker's live placement is skipped so the global loop cannot bounce
// the Run between queued and pending.
var claimCandidateWithPlacement = `SELECT r.tenant_id, r.session_id
	FROM runs r
	JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
	                AND s.head_run_id = r.run_id
	LEFT JOIN session_placement p ON p.tenant_id = r.tenant_id AND p.session_id = r.session_id
	WHERE (` + claimablePredicate("r.") + `)
	  AND (s.lease_until IS NULL OR s.lease_until < now())
	  AND s.state_owner <> 'external'
	  AND (p.session_id IS NULL OR p.lease_until <= now() OR p.worker_id = $1)
	ORDER BY r.updated_at
	LIMIT 1`

// errClaimCandidateLost means the candidate stopped being claimable between the
// scan and the guarded write (another writer settled or re-leased it). The
// caller rolls back and re-scans.
var errClaimCandidateLost = errors.New("kernel: claim candidate lost")

// errClaimPlacementBlocked means claim admission moved the pending head into
// the placement queue (or terminalized it as admission-failed). The transaction
// must commit that transition; the caller answers ErrNoRunnable.
var errClaimPlacementBlocked = errors.New("kernel: claim blocked by placement admission")

// lockPlacementTenantForClaim takes the per-tenant placement advisory lock
// BEFORE the session/run locks (lock order: placement -> session -> run ->
// attempt). Promotion uses the same key.
func lockPlacementTenantForClaim(ctx context.Context, tx storage.Tx, tenantID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '1s'`); err != nil {
		return fmt.Errorf("kernel: claim placement lock timeout: %w", pgFail(err))
	}
	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"keel-placement-admission:"+tenantID.String()); err != nil {
		return fmt.Errorf("kernel: claim placement lock: %w", pgFail(err))
	}
	return nil
}

func (s *PGStore) placementTenantLimit(ctx context.Context, tenantID uuid.UUID) (int, error) {
	if !s.placementEnabled || s.tenantRunLimit == nil {
		return 0, nil
	}
	limit, err := s.tenantRunLimit(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("kernel: resolve tenant run limit: %w", err)
	}
	return limit, nil
}

// claimScanAttempts bounds the re-scan loop of a global claim.
const claimScanAttempts = 4

// ClaimLease claims any runnable run: it locks the candidate's session row,
// increments the epoch there, then claims the run row under the claimable
// predicate. A candidate that stopped being claimable is re-scanned.
func (s *PGStore) ClaimLease(ctx context.Context, owner string, ttl time.Duration) (Lease, error) {
	var lease Lease
	err := s.retryTx(ctx, func() error {
		var err error
		lease, err = s.claimLease(ctx, owner, ttl)
		return err
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

func (s *PGStore) claimLease(ctx context.Context, owner string, ttl time.Duration) (Lease, error) {
	var lastErr error
	for attempt := 0; attempt < claimScanAttempts; attempt++ {
		lease, err := s.claimCandidateOnce(ctx, owner, ttl)
		switch {
		case err == nil:
			return lease, nil
		case errors.Is(err, errClaimCandidateLost):
			lastErr = err
			continue
		default:
			return Lease{}, err
		}
	}
	return Lease{}, fmt.Errorf("kernel: claim: %w (candidate kept changing: %v)", ErrNoRunnable, lastErr)
}

func (s *PGStore) claimCandidateOnce(ctx context.Context, owner string, ttl time.Duration) (Lease, error) {
	var lease Lease
	err := func() error {
		var scope Scope
		query := claimCandidate
		var args []any
		if s.placementEnabled {
			query = claimCandidateWithPlacement
			args = []any{owner}
		}
		if err := s.db.QueryRow(ctx, query, args...).Scan(&scope.TenantID, &scope.SessionID); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				return fmt.Errorf("kernel: claim: %w", ErrNoRunnable)
			}
			return fmt.Errorf("kernel: claim candidate: %w", pgFail(err))
		}
		tx, err := s.db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("kernel: claim begin: %w", pgFail(err))
		}
		defer tx.Rollback(ctx)
		if err := lockPlacementTenantForClaim(ctx, tx, scope.TenantID); err != nil {
			return err
		}
		// Lock the session AFTER the placement lock and re-validate the
		// candidate's session facts under the lock.
		var (
			stateOwner string
			live       bool
		)
		err = tx.QueryRow(ctx,
			`SELECT COALESCE(state_owner, 'keel'),
			        COALESCE(lease_until > now(), false)
			 FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
			scope.TenantID, scope.SessionID).Scan(&stateOwner, &live)
		if errors.Is(err, storage.ErrNotFound) {
			return errClaimCandidateLost
		}
		if err != nil {
			return fmt.Errorf("kernel: lock claim session: %w", pgFail(err))
		}
		if stateOwner == StateOwnerExternal || live {
			return errClaimCandidateLost
		}
		tenantLimit, err := s.placementTenantLimit(ctx, scope.TenantID)
		if err != nil {
			return err
		}
		lease, err = s.claimLocked(ctx, tx, scope, owner, ttl, tenantLimit)
		if errors.Is(err, errClaimPlacementBlocked) {
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return fmt.Errorf("kernel: claim commit: %w", pgFail(commitErr))
			}
			return fmt.Errorf("kernel: claim: %w", ErrNoRunnable)
		}
		if err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: claim commit: %w", pgFail(err))
		}
		return nil
	}()
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

// ClaimScope claims one specific session. It takes the tenant placement
// advisory lock first, then locks the session row (placement -> sessions ->
// runs), checks the authority, then claims the run row under the same
// claimable predicate as the global path.
func (s *PGStore) ClaimScope(ctx context.Context, scope Scope, owner string, ttl time.Duration) (Lease, error) {
	var lease Lease
	err := s.retryTx(ctx, func() error {
		var err error
		lease, err = s.claimScope(ctx, scope, owner, ttl)
		return err
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

func (s *PGStore) claimScope(ctx context.Context, scope Scope, owner string, ttl time.Duration) (Lease, error) {
	var lease Lease
	err := func() error {
		tx, err := s.db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("kernel: claim scope begin: %w", pgFail(err))
		}
		defer tx.Rollback(ctx)
		if err := lockPlacementTenantForClaim(ctx, tx, scope.TenantID); err != nil {
			return err
		}

		var (
			next       int64
			stateOwner string
		)
		err = tx.QueryRow(ctx,
			`SELECT next_seq, COALESCE(state_owner, 'keel') FROM sessions
			 WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
			scope.TenantID, scope.SessionID).Scan(&next, &stateOwner)
		if errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("kernel: claim scope: %w", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("kernel: lock session: %w", pgFail(err))
		}
		// Fail closed even if a dirty run row exists: an external session is
		// never claimable, whatever the queue table says.
		if stateOwner == StateOwnerExternal {
			return fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
		}
		state, _, err := sessionLease(ctx, tx, scope)
		if err != nil {
			return err
		}
		if state.Live {
			return fmt.Errorf("kernel: claim scope: %w", ErrLeaseHeld)
		}
		// The mirror on the run row is written under this same session lock, so
		// in a healthy database it agrees with the authority; checking it as well
		// fails closed instead of overwriting a run some writer still holds.
		var mirrorLive bool
		err = tx.QueryRow(ctx,
			`SELECT COALESCE(r.status = 'running' AND EXISTS (
			         SELECT 1 FROM run_attempts la
			          WHERE la.tenant_id = r.tenant_id AND la.run_id = r.run_id
			            AND la.status IN ('running', 'canceling')
			            AND la.lease_until IS NOT NULL AND la.lease_until > now()
			     ), false)
			 FROM runs r
			 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
			                AND s.head_run_id = r.run_id
			 WHERE r.tenant_id = $1 AND r.session_id = $2`,
			scope.TenantID, scope.SessionID).Scan(&mirrorLive)
		if errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
		}
		if err != nil {
			return fmt.Errorf("kernel: claim scope run: %w", pgFail(err))
		}
		if mirrorLive {
			return fmt.Errorf("kernel: claim scope: %w", ErrLeaseHeld)
		}
		tenantLimit, err := s.placementTenantLimit(ctx, scope.TenantID)
		if err != nil {
			return err
		}
		lease, err = s.claimLocked(ctx, tx, scope, owner, ttl, tenantLimit)
		if errors.Is(err, errClaimPlacementBlocked) {
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return fmt.Errorf("kernel: claim scope commit: %w", pgFail(commitErr))
			}
			return fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
		}
		if errors.Is(err, errClaimCandidateLost) {
			// Not claimable after all (settled meanwhile).
			return fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
		}
		if err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: claim scope commit: %w", pgFail(err))
		}
		return nil
	}()
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

// claimLocked performs the claim inside an open transaction that already holds
// the session row lock and the tenant placement advisory lock: for a pending
// head it runs placement admission first (4.6), then bumps the session epoch
// and claims the run row under the claimable predicate. A blocked admission
// commits the queued/placement transition without touching the session lease.
func (s *PGStore) claimLocked(ctx context.Context, tx storage.Tx, scope Scope, owner string, ttl time.Duration, tenantLimit int) (Lease, error) {
	var (
		runID         uuid.UUID
		previous      string
		pendingInput  bool
		readWatermark int64
	)
	// Read the unread-input fact and run identity under the session lock. A
	// missing head run means the candidate vanished.
	err := tx.QueryRow(ctx,
		`SELECT r.run_id, r.status, r.pending_input, r.read_watermark
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = $1 AND r.session_id = $2
		 FOR UPDATE OF r`,
		scope.TenantID, scope.SessionID).Scan(&runID, &previous, &pendingInput, &readWatermark)
	if errors.Is(err, storage.ErrNotFound) {
		return Lease{}, errClaimCandidateLost
	}
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim pending input: %w", pgFail(err))
	}
	if previous == RunStatusPending && s.placementEnabled {
		decision, err := store.AdmitPendingRunAtClaimTx(ctx, tx, false,
			scope.TenantID, scope.SessionID, runID, owner, 0, tenantLimit, time.Now().UTC(),
			store.ClaimAdmissionOptions{PlacementTTL: ttl, MemoryEstimator: s.placementMemoryEstimator})
		if err != nil {
			return Lease{}, fmt.Errorf("kernel: placement admission: %w", err)
		}
		if decision.Blocked {
			return Lease{}, errClaimPlacementBlocked
		}
		if decision.GroupID != nil {
			if _, err := tx.Exec(ctx,
				`UPDATE runs SET group_id = $3 WHERE tenant_id = $1 AND run_id = $2`,
				scope.TenantID, runID, *decision.GroupID); err != nil {
				return Lease{}, fmt.Errorf("kernel: stamp placement group: %w", pgFail(err))
			}
		}
	}
	var (
		epoch int64
		until time.Time
	)
	if err := tx.QueryRow(ctx,
		`UPDATE sessions SET owner = $3, owner_epoch = owner_epoch + 1,
		                     lease_until = now() + $4::interval, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2
		 RETURNING owner_epoch, lease_until`,
		scope.TenantID, scope.SessionID, owner, ttl.String()).Scan(&epoch, &until); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim epoch: %w", pgFail(err))
	}
	tag, err := tx.Exec(ctx,
		`UPDATE runs AS r SET status = 'running', attempt_count = attempt_count + 1, updated_at = now()
		 WHERE r.tenant_id = $1 AND r.run_id = $2 AND (`+claimablePredicate("r.")+`)`,
		scope.TenantID, runID)
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim run: %w", pgFail(err))
	}
	if tag.RowsAffected() == 0 {
		return Lease{}, errClaimCandidateLost
	}
	// Takeover abandons the expired active attempt before inserting the new one
	// (one-active-attempt partial unique + historical audit).
	if _, err := tx.Exec(ctx,
		`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
		        lease_until = NULL, ended_at = now()
		  WHERE tenant_id = $1 AND run_id = $2 AND status IN ('running', 'canceling')`,
		scope.TenantID, runID); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim abandon attempt: %w", pgFail(err))
	}
	var maxAttemptEpoch int64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(lease_epoch), 0) FROM run_attempts
		  WHERE tenant_id = $1 AND run_id = $2`,
		scope.TenantID, runID).Scan(&maxAttemptEpoch); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim next attempt epoch: %w", pgFail(err))
	}
	attemptEpoch := epoch
	if attemptEpoch <= maxAttemptEpoch {
		attemptEpoch = maxAttemptEpoch + 1
	}
	attemptID := uuid.New()
	if _, err := tx.Exec(ctx,
		`INSERT INTO run_attempts (tenant_id, attempt_id, run_id, owner, lease_epoch,
		        status, lease_until, started_at)
		 VALUES ($1, $2, $3, $4, $5, 'running', $6, now())`,
		scope.TenantID, attemptID, runID, owner, attemptEpoch, until); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim attempt (session=%s run=%s epoch=%d): %w", scope.SessionID, runID, attemptEpoch, pgFail(err))
	}
	return Lease{Scope: scope, Token: OwnerToken{Owner: owner, Epoch: epoch}, Until: until,
		RunID: runID, AttemptID: attemptID, LeaseEpoch: attemptEpoch,
		Reclaimed: previous == RunStatusRunning, PendingInput: pendingInput,
		ReadWatermark: readWatermark}, nil
}

// RenewLease conditionally extends the lease on owner+epoch and mirrors it.
func (s *PGStore) RenewLease(ctx context.Context, lease Lease, ttl time.Duration) (Lease, error) {
	var renewed Lease
	err := s.retryTx(ctx, func() error {
		var err error
		renewed, err = s.renew(ctx, lease, ttl)
		return err
	})
	if err != nil {
		return Lease{}, err
	}
	return renewed, nil
}

func (s *PGStore) renew(ctx context.Context, lease Lease, ttl time.Duration) (Lease, error) {
	var renewed Lease
	err := func() error {
		tx, err := s.db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("kernel: renew begin: %w", pgFail(err))
		}
		defer tx.Rollback(ctx)
		var until time.Time
		err = tx.QueryRow(ctx,
			`UPDATE sessions SET lease_until = now() + $3::interval, updated_at = now()
			 WHERE tenant_id = $1 AND session_id = $2
			   AND owner = $4 AND owner_epoch = $5 AND lease_until > now()
			 RETURNING lease_until`,
			lease.Scope.TenantID, lease.Scope.SessionID, ttl.String(),
			lease.Token.Owner, lease.Token.Epoch).Scan(&until)
		if errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("kernel: renew: %w", s.classifyLeaseFailure(ctx, tx, lease.Scope, lease.Token))
		}
		if err != nil {
			return fmt.Errorf("kernel: renew: %w", pgFail(err))
		}
		if _, err := tx.Exec(ctx,
			`UPDATE run_attempts SET lease_until = $3
			 WHERE tenant_id = $1 AND status IN ('running', 'canceling')
			   AND run_id = (SELECT s.head_run_id FROM sessions s
			                  WHERE s.tenant_id = $1 AND s.session_id = $2)`,
			lease.Scope.TenantID, lease.Scope.SessionID, until); err != nil {
			return fmt.Errorf("kernel: renew attempt: %w", pgFail(err))
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: renew commit: %w", pgFail(err))
		}
		renewed = Lease{Scope: lease.Scope, Token: lease.Token, Until: until,
			RunID: lease.RunID, AttemptID: lease.AttemptID, LeaseEpoch: lease.LeaseEpoch}
		return nil
	}()
	if err != nil {
		return Lease{}, err
	}
	return renewed, nil
}

// FinishLease settles the run in one transaction: lock the session row, check
// the token against the authority, apply the store's outcome policy, clear the
// lease on both rows.
func (s *PGStore) FinishLease(ctx context.Context, req FinishRequest) error {
	return s.retryTx(ctx, func() error { return s.finish(ctx, req) })
}

func (s *PGStore) finish(ctx context.Context, req FinishRequest) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("kernel: finish begin: %w", pgFail(err))
	}
	defer tx.Rollback(ctx)
	state, ok, err := lockSessionLease(ctx, tx, req.Lease.Scope)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: finish: %w", ErrNotFound)
	}
	if err := checkToken(state, req.Lease.Token); err != nil {
		return fmt.Errorf("kernel: finish: %w", err)
	}
	var (
		runID        uuid.UUID
		runStatus    string
		tombstone    bool
		attempts     int
		flagNow      bool
		oldWatermark int64
	)
	err = tx.QueryRow(ctx,
		`SELECT r.run_id, r.status, EXISTS (
		        SELECT 1 FROM run_cancels c
		         WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id),
		        r.attempt_count, r.pending_input, r.read_watermark
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = $1 AND r.session_id = $2`,
		req.Lease.Scope.TenantID, req.Lease.Scope.SessionID).Scan(&runID, &runStatus, &tombstone, &attempts, &flagNow, &oldWatermark)
	if errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("kernel: finish: %w", ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("kernel: finish run read: %w", pgFail(err))
	}
	if tombstone || runStatus == RunStatusCanceling || runStatus == RunStatusCanceled {
		reason := "canceled"
		if req.Err != nil {
			reason = req.Err.Error()
		}
		if err := store.FinalizeCanceledRunTx(ctx, tx, false, req.Lease.Scope.TenantID, req.Lease.Scope.SessionID,
			store.CanceledRunFinalizeRequest{RunID: runID, AttemptStatus: store.AttemptStatusCanceled,
				AttemptOutcome: store.CancelOutcomeAttemptCanceled, Reason: reason}, time.Now().UTC()); err != nil {
			return fmt.Errorf("kernel: finish canceled run: %w", pgFail(err))
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: finish commit: %w", pgFail(err))
		}
		return nil
	}
	moreInput := false
	if !req.Cancelled {
		// A cancelled attempt is terminal: the input it did not answer is not a
		// re-queue trigger (see FinishRequest.Cancelled).
		moreInput = unreadInput(ctx, tx, req, flagNow)
	}
	status := finishStatus(req.Err, attempts, req.MaxAttempts, moreInput, req.Cancelled)
	lastError := ""
	if req.Err != nil {
		lastError = req.Err.Error()
	}
	// The attempt's read point is a fact about what it LOADED, so a finish
	// writes it whether or not the attempt succeeded (adversarial review N1): a
	// failed attempt that committed an answer must still hand its watermark to
	// the successor, or the unread input is invisible (the cursor has moved
	// past it). Only a caller that supplies no watermark at all falls back to
	// its cursor, and only on success.
	readWatermark := oldWatermark
	switch {
	case req.ReadThrough > 0:
		readWatermark = req.ReadThrough
	case req.Err == nil:
		readWatermark = req.probeAfter()
	}
	if readWatermark < oldWatermark {
		// The record is monotonic: a delayed or coarse write never rewinds it.
		readWatermark = oldWatermark
	}
	if err := settleLocked(ctx, tx, req.Lease.Scope, status, req.Cursor, lastError, moreInput, readWatermark); err != nil {
		return err
	}
	if err := recordRunLoadoutLocked(ctx, tx, req.Lease.Scope, req.Loadout); err != nil {
		return err
	}
	if status == RunStatusDone || status == RunStatusFailed {
		if err := store.PromoteTerminalHeadTx(ctx, tx, false, req.Lease.Scope.TenantID, req.Lease.Scope.SessionID, time.Now().UTC()); err != nil {
			return fmt.Errorf("kernel: promote terminal head: %w", pgFail(err))
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: finish commit: %w", pgFail(err))
	}
	return nil
}

// recordRunLoadoutLocked writes the loadout identity the run finished under.
// It runs in the same transaction (and under the same session lock) as the
// settle, so the metadata cannot describe a different attempt than the one
// that settled the run. A zero snapshot id/revision is left untouched; the
// epoch is always refreshed.
func recordRunLoadoutLocked(ctx context.Context, tx storage.Tx, scope Scope, ref RunLoadout) error {
	if _, err := tx.Exec(ctx,
		`UPDATE run_attempts
		    SET loadout_id = COALESCE(NULLIF($3, ''), loadout_id),
		        loadout_revision = CASE WHEN $4 <> 0 THEN $4 ELSE loadout_revision END,
		        loadout_generation = CASE WHEN $5 <> 0 THEN $5 ELSE loadout_generation END
		  WHERE tenant_id = $1
		    AND attempt_id = (
		        SELECT a.attempt_id FROM run_attempts a
		         WHERE a.tenant_id = $1
		           AND a.run_id = (SELECT s.head_run_id FROM sessions s
		                            WHERE s.tenant_id = $1 AND s.session_id = $2)
		         ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1)`,
		scope.TenantID, scope.SessionID, ref.ID, ref.Revision, ref.Generation); err != nil {
		return fmt.Errorf("kernel: record run loadout: %w", pgFail(err))
	}
	return nil
}

// unreadInput decides whether the next attempt must read input this one did
// not:
//
//   - the read-through watermark (FinishRequest.ReadThrough) is the precise read
//     boundary: input with a higher seq was never part of the transcript;
//   - a caller that supplies none falls back to its cursor, the legacy contract
//     — the cursor is the caller's assertion of how far it read, and the worker
//     always supplies the watermark (Runner.RunWithWatermark);
//   - a failed attempt leaves the flag set: the input may be unanswered even
//     though the log holds nothing newer. The next attempt runs under the same
//     generationId dedupe, so an extra turn cannot duplicate a final reply.
func unreadInput(ctx context.Context, q storage.RowQueryer, req FinishRequest, flagNow bool) bool {
	if req.Err != nil {
		return true
	}
	// The consumption fact is authoritative when the log carries it: a guide
	// input consumed inside the run sits above the read watermark but IS
	// answered (an assistant message lists it in inputSeqs), so a watermark-only
	// probe would re-queue a session that owes nothing. A user message no later
	// assistant references is unread — that is exactly the runner's owedTurn
	// rule, evaluated against the committed log. Legacy logs (no inputSeqs
	// anywhere) fall back to the watermark probe by construction: no later
	// assistant references anything, so every input above the watermark counts.
	var more bool
	if err := q.QueryRow(ctx,
		`SELECT EXISTS (
		    SELECT 1 FROM events u
		    WHERE u.tenant_id = $1 AND u.session_id = $2
		      AND u.seq > $3 AND u.kind = $4
		      AND NOT EXISTS (
		          SELECT 1 FROM runs other
		          WHERE other.tenant_id = u.tenant_id AND other.session_id = u.session_id
		            AND other.start_seq = u.seq
		            AND other.run_id <> (SELECT s.head_run_id FROM sessions s
		                                  WHERE s.tenant_id = u.tenant_id AND s.session_id = u.session_id))
		      AND NOT EXISTS (
		          SELECT 1 FROM events a
		          WHERE a.tenant_id = u.tenant_id AND a.session_id = u.session_id
		            AND a.kind = $5 AND a.seq > u.seq
		            AND a.payload->'inputSeqs' @> to_jsonb(u.seq)
		            AND COALESCE(a.payload->>'stopReason', '') NOT IN ('error', 'aborted')
		      ))`,
		req.Lease.Scope.TenantID, req.Lease.Scope.SessionID,
		req.probeAfter(), string(KindUserMessage), string(KindAssistantMessage)).Scan(&more); err != nil {
		// The probe failed: keep the flag rather than clear it — an unread
		// input is stranded forever, a redundant turn is not.
		return flagNow
	}
	return more
}

// ReleaseLease gives a claim back without settling the run.
func (s *PGStore) ReleaseLease(ctx context.Context, scope Scope, token OwnerToken) error {
	return s.retryTx(ctx, func() error { return s.release(ctx, scope, token) })
}

func (s *PGStore) release(ctx context.Context, scope Scope, token OwnerToken) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("kernel: release begin: %w", pgFail(err))
	}
	defer tx.Rollback(ctx)
	state, ok, err := lockSessionLease(ctx, tx, scope)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: release: %w", ErrNotFound)
	}
	if err := checkToken(state, token); err != nil {
		return fmt.Errorf("kernel: release: %w", err)
	}
	var (
		runID         uuid.UUID
		runStatus     string
		tombstone     bool
		pendingInput  bool
		readWatermark int64
	)
	if err := tx.QueryRow(ctx,
		`SELECT r.run_id, r.status, EXISTS (
		        SELECT 1 FROM run_cancels c
		         WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id),
		        r.pending_input, r.read_watermark
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = $1 AND r.session_id = $2`,
		scope.TenantID, scope.SessionID).Scan(&runID, &runStatus, &tombstone, &pendingInput, &readWatermark); err != nil {
		return fmt.Errorf("kernel: release pending input: %w", pgFail(err))
	}
	if tombstone || runStatus == RunStatusCanceling || runStatus == RunStatusCanceled {
		if err := store.FinalizeCanceledRunTx(ctx, tx, false, scope.TenantID, scope.SessionID,
			store.CanceledRunFinalizeRequest{RunID: runID, AttemptStatus: store.AttemptStatusAbandoned,
				AttemptOutcome: store.CancelOutcomeAttemptAbandoned, Reason: "released"}, time.Now().UTC()); err != nil {
			return fmt.Errorf("kernel: release canceled run: %w", pgFail(err))
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: release commit: %w", pgFail(err))
		}
		return nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
		        lease_until = NULL, ended_at = now()
		  WHERE tenant_id = $1 AND status IN ('running', 'canceling')
		    AND run_id = (SELECT s.head_run_id FROM sessions s
		                   WHERE s.tenant_id = $1 AND s.session_id = $2)`,
		scope.TenantID, scope.SessionID); err != nil {
		return fmt.Errorf("kernel: release abandon attempt: %w", pgFail(err))
	}
	if err := settleLocked(ctx, tx, scope, RunStatusPending, 0, "", pendingInput, readWatermark); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: release commit: %w", pgFail(err))
	}
	return nil
}

// lockSessionLease locks the session row and reads the authority.
func lockSessionLease(ctx context.Context, tx storage.Tx, scope Scope) (LeaseState, bool, error) {
	var next int64
	err := tx.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		scope.TenantID, scope.SessionID).Scan(&next)
	if errors.Is(err, storage.ErrNotFound) {
		return LeaseState{}, false, nil
	}
	if err != nil {
		return LeaseState{}, false, fmt.Errorf("kernel: lock session: %w", pgFail(err))
	}
	return sessionLease(ctx, tx, scope)
}

// settleLocked clears the lease on both rows and settles the run state.
// pendingInput is the settled unread-input flag: a run that goes back to
// pending with unread input hands that fact to the next claim.
func settleLocked(ctx context.Context, tx storage.Tx, scope Scope, status string, cursor int64, lastError string, pendingInput bool, readWatermark int64) error {
	if _, err := tx.Exec(ctx,
		`UPDATE runs SET status = $3, cursor_seq = GREATEST(cursor_seq, $4),
		                 last_error = NULLIF($5, ''), pending_input = $6,
		                 read_watermark = $7, updated_at = now()
		 WHERE tenant_id = $1
		   AND run_id = (SELECT s.head_run_id FROM sessions s
		                  WHERE s.tenant_id = $1 AND s.session_id = $2)`,
		scope.TenantID, scope.SessionID, status, cursor, lastError, pendingInput, readWatermark); err != nil {
		return fmt.Errorf("kernel: settle run: %w", pgFail(err))
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET lease_until = NULL, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`,
		scope.TenantID, scope.SessionID); err != nil {
		return fmt.Errorf("kernel: clear lease: %w", pgFail(err))
	}
	attemptStatus := "settled"
	outcome := "done"
	switch status {
	case RunStatusFailed:
		attemptStatus, outcome = "failed", "failed"
	case RunStatusPending:
		if lastError != "" {
			attemptStatus, outcome = "failed", "failed"
		} else {
			attemptStatus, outcome = "settled", "pending"
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE run_attempts SET status = $3, outcome = $4,
		        lease_until = NULL, ended_at = now()
		  WHERE tenant_id = $1 AND status IN ('running', 'canceling')
		    AND run_id = (SELECT s.head_run_id FROM sessions s
		                   WHERE s.tenant_id = $1 AND s.session_id = $2)`,
		scope.TenantID, scope.SessionID, attemptStatus, outcome); err != nil {
		return fmt.Errorf("kernel: settle attempt: %w", pgFail(err))
	}
	return nil
}

// FindLease reads the session's fencing state.
func (s *PGStore) FindLease(ctx context.Context, scope Scope) (LeaseState, error) {
	state, ok, err := sessionLease(ctx, s.db, scope)
	if err != nil {
		return LeaseState{}, err
	}
	if !ok {
		return LeaseState{}, nil
	}
	return state, nil
}

// classifyLeaseFailure explains why a guarded update matched no row.
func (s *PGStore) classifyLeaseFailure(ctx context.Context, q storage.RowQueryer, scope Scope, token OwnerToken) error {
	state, ok, err := sessionLease(ctx, q, scope)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return checkToken(state, token)
}
