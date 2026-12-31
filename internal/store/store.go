// Package store is Keel's persistence layer. It speaks the dialect-neutral
// storage contract (internal/store/storage) and opens exactly one adapter:
// SQLite through internal/store/sqliteadapter, backed by
// github.com/liustack/sqlite. PostgreSQL is gone (issue #749): there is no
// other compiled engine, no other backend and no DSN path.
//
// The runtime process holds no conversation state. Events are the sole truth;
// checkpoints are projections; blobs are stored as 64KiB chunk rows so a read
// never materialises a whole image.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// Config tunes the one storage engine: SQLite (github.com/liustack/sqlite).
// Every field is honored; nothing here is ignored by a second backend because
// there is no second backend.
type Config struct {
	// DSN names the control database (tenant registry + catalog):
	// sqlite:<path> (or a bare path when Backend=sqlite) is the accepted form,
	// and tenant files live under SQLiteTenantDir. A postgres:// DSN is
	// refused with ErrBackendUnsupported.
	DSN string
	// Backend selects the dialect explicitly. Only sqlite is supported; empty
	// infers it from the DSN scheme. An unknown value (including "postgres"),
	// or a value that contradicts the DSN scheme, fails Open with
	// ErrBackendUnsupported; there is no fallback.
	Backend        Backend
	AcquireTimeout time.Duration // default 300ms
	// SQLiteBusyTimeout bounds a SQLite writer's wait for the writer lock.
	// Zero uses 5s. When it expires the adapter returns
	// ErrTransient rather than waiting forever.
	SQLiteBusyTimeout time.Duration
	// SQLiteSynchronous selects SQLite's synchronous policy: NORMAL, FULL or
	// EXTRA. Zero uses NORMAL (WAL+NORMAL survives a process restart; FULL adds
	// power-loss durability). OFF is refused because it would make the Durable
	// capability false.
	SQLiteSynchronous string
	// SQLiteTenantDir is the directory holding one file per tenant. Zero uses
	// "<control-db-path>.tenants" (control-specific, so two control databases in
	// one directory never share tenant files). The control database is the file
	// named by DSN; sessions/events/checkpoints/tasks live in the tenant files.
	SQLiteTenantDir string
	// SQLiteMaxOpenTenants bounds open tenant files. Zero uses 16. Idle files
	// are closed by the LRU janitor; busy files are never evicted.
	SQLiteMaxOpenTenants int
	// SQLiteTenantIdleTimeout closes a tenant file idle for this long. Zero
	// uses 5m.
	SQLiteTenantIdleTimeout time.Duration
	// SQLiteTenantConns bounds each tenant file's database/sql pool. Zero uses
	// 2; values above 2 are clamped to 2 so the process-level FD/page-cache
	// cost stays bounded by the LRU.
	SQLiteTenantConns int
	// SQLiteWALLimit is the WAL size in bytes that triggers a RESTART
	// checkpoint after a write slot is released. Nil uses 64 MiB; 0 disables
	// the size-triggered path (close still truncates).
	SQLiteWALLimit *int64
	// SQLiteFailClosedOnSyncError latches a SQLite file after a detected
	// sync/I-O failure, so every later call returns a typed transient error
	// until the handle is closed and reopened. Nil uses true.
	SQLiteFailClosedOnSyncError *bool
	// SQLiteObserver receives fixed-cardinality SQLite engine metrics. Nil
	// disables reporting without changing behavior.
	SQLiteObserver storage.SQLiteObserver
	// MountName names the storage mount this Store is the core handle of. It is
	// metadata: errors and logs can name the mount and a caller holding several
	// handles can tell them apart. Empty means the caller opened a store without
	// the mount model (the legacy KEEL_DSN path and most tests).
	MountName string
}

func (c *Config) applyDefaults() {
	if c.AcquireTimeout == 0 {
		c.AcquireTimeout = 300 * time.Millisecond
	}
}

// Store is the persistence API. It holds the SQLite backend handle (sqlite)
// and the control-file contract handle (pool, a failClosedDB that refuses
// direct PostgreSQL-shaped SQL).
type Store struct {
	pool           storage.DB
	acquireTimeout time.Duration
	// backend is the dialect selected at Open. It is always BackendSQLite:
	// github.com/liustack/sqlite is the only compiled engine.
	backend Backend
	// sqlite is the one storage implementation: github.com/liustack/sqlite is
	// the only compiled engine (issue #749). It implements both the core subset
	// (sqlite_subset.go) and the identity/auth/bot/role/profile/grant/quota/
	// API-key surface (identity_sqlite_dispatch.go); the two interfaces are
	// merged into sqliteStore so every Store method delegates to this one field.
	sqlite sqliteStore
	// closeErr records adapter close/checkpoint failures. Close has no return
	// value (the public API predates this), so callers that need the signal use
	// CloseError after Close.
	closeErr error
	// observer, when set, receives the kind of every committed event. It is an
	// observability seam (metrics), not durable state; nil disables it.
	observer atomic.Pointer[EventObserver]
	// sessionMu/sessionSubs hold the in-process fanout of cdc/queue session
	// wakeups (cdc_watch.go); every wake originates from cdc/queue Follow, never
	// from a commit-time publish in this process.
	sessionMu   sync.Mutex
	sessionSubs map[string]map[*sessionEventSub]struct{}
	// cdcMu/cdcWatches manage the per-tenant liustack cdc/queue Follow watchers
	// (cdc_watch.go). cdcFail and cdcRetrySleep are test seams only.
	cdcMu         sync.Mutex
	cdcWatches    map[uuid.UUID]*tenantSessionCDCWatch
	cdcFail       map[uuid.UUID]error
	cdcRetrySleep func(attempt int)
	// identityEventInit/identityEvents back the in-process identity wakeup bus.
	identityEventInit sync.Once
	identityEvents    *identityEventBus
	// watchMu guards watchTenants, the per-tenant cdc/queue watchers that wake
	// identity subscribers after any identity-table commit (tenant_watch.go).
	// failWatch and retrySleep are the test seams for a failed start and its
	// backoff (nil in production).
	watchMu      sync.Mutex
	watchTenants map[uuid.UUID]*tenantIdentityWatch
	failWatch    map[uuid.UUID]error
	retrySleep   func(attempt int)
	// deviceRemoveFail is the Device removal rollback seam (issue #252): when a
	// test sets it, DeleteDevice calls it after the association and Sandbox
	// deletes and before the devices delete, and an error aborts the
	// transaction. Production leaves it nil, so the removal has no extra step.
	deviceRemoveFail func() error
	// deviceRemoveLocked is the Device removal concurrency seam (issue #252):
	// DeleteDevice calls it after locking the device/sandbox rows and loading
	// the plan, before the hash comparison and deletes. Production leaves it
	// nil.
	deviceRemoveLocked func()
	// botDeleteGuardLocked is the Bot delete concurrency seam (issue #66):
	// DeleteBot calls it after locking the Bot row and checking the sandbox and
	// TeamBot-roster guards, before deleting the row. Production leaves it nil.
	botDeleteGuardLocked func()
}

// Open connects, tunes the handles and returns the SQLite-backed store. The
// schema is applied separately by Migrate (idempotent, safe on every start).
// Backend is sqlite only: an unknown value (including the removed "postgres")
// or a PostgreSQL DSN fails with ErrBackendUnsupported before anything opens.
func Open(ctx context.Context, cfg Config) (*Store, error) {
	cfg.applyDefaults()
	backend, err := cfg.resolveBackend()
	if err != nil {
		return nil, err
	}
	if backend != BackendSQLite {
		// resolveBackend only ever returns BackendSQLite; this is a defensive
		// fail-closed branch.
		return nil, unsupportedBackend("unknown backend %q", backend)
	}
	return openSQLite(ctx, cfg)
}

// Close releases the SQLite backend. Cross-process watchers are stopped first:
// each owns a goroutine and a dedicated handle the backend's own close cannot
// reach.
func (s *Store) Close() {
	s.stopTenantWatches()
	s.stopSessionCDCWatches()
	var errs []error
	if s.sqlite != nil {
		if err := s.sqlite.close(); err != nil {
			errs = append(errs, err)
		}
	}
	s.closeErr = errors.Join(errs...)
}

// CloseError reports adapter close/checkpoint failures observed by Close. It is
// nil for a clean SQLite shutdown. It is safe to call after Close; calling it
// before Close reports nil.
func (s *Store) CloseError() error { return s.closeErr }

// Backend reports the dialect selected at Open. It is always BackendSQLite
// (github.com/liustack/sqlite is the only compiled engine).
func (s *Store) Backend() Backend {
	if s == nil {
		return ""
	}
	if s.backend != "" {
		return s.backend
	}
	if s.sqlite != nil {
		return BackendSQLite
	}
	return ""
}

// ControlDB exposes the control-database contract handle: the SQLite control
// file's adapter. It never returns a tenant-file handle. Callers that own
// control-level tables (the handoff audit) take this handle.
func (s *Store) ControlDB() storage.DB {
	if s == nil {
		return nil
	}
	if s.sqlite != nil {
		return s.sqlite.controlDB()
	}
	return s.pool
}

// Migrate applies the adapter-owned SQLite schema. It is safe to run on every
// start: the migrations run in one BEGIN IMMEDIATE transaction on the control
// file.
func (s *Store) Migrate(ctx context.Context) error {
	if s == nil || s.sqlite == nil {
		return fmt.Errorf("%w: store is not opened", ErrUnsupported)
	}
	return s.sqlite.migrate(ctx)
}

func isRetryableTx(err error) bool {
	return errors.Is(err, storage.ErrTransient)
}

// CreateTenant inserts a tenant (idempotent by id).
func (s *Store) CreateTenant(ctx context.Context, tenantID uuid.UUID, name string) error {
	_, err := s.CreateTenantReport(ctx, tenantID, name)
	return err
}

// CreateTenantReport is CreateTenant with the outcome: created=false means the
// tenant already existed (the provisioning surface reports it instead of
// silently overwriting a tenant's name).
func (s *Store) CreateTenantReport(ctx context.Context, tenantID uuid.UUID, name string) (bool, error) {

	return s.sqlite.createTenantReport(ctx, tenantID, name)
}

// CreateSession inserts a session (idempotent).
func (s *Store) CreateSession(ctx context.Context, tenantID, sessionID uuid.UUID) error {

	return s.sqlite.createSession(ctx, tenantID, sessionID)
}

// ArchiveSession marks a session archived (the soft delete behind DELETE
// /v1/sessions/{id}). The event ledger is never touched: events, runs and
// usage rows stay — the ledger is the metering and audit truth. The result
// reports whether the session exists in this tenant, so a foreign or missing
// id is a 404 rather than a silent success. Idempotent: archiving an
// already-archived session reports true again.
func (s *Store) ArchiveSession(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {

	return s.archiveSessionSQLite(ctx, tenantID, sessionID)

	// No row updated: the session is either already archived or absent. The
	// caller needs existence, not change, so ask that question directly.

}

// SessionBinding is the execution binding projection of a session: the Bot the
// session belongs to and the optional TeamBot mission snapshot. Since A4.2b3a
// these are the ownership columns themselves (sessions.bot_id / team_bot_id),
// not a separate newest-selection index: a Session belongs to exactly one Bot,
// and an input cannot move that ownership.
type SessionBinding struct {
	// BotID is the owning Bot handle ("" for a never-owned pre-A4 session).
	BotID string
	// TeamBotID is the TeamBot mission snapshot ("" when none).
	TeamBotID string
}

// SetSessionBinding checks a committed input's selection projection against the
// session's ownership. The ownership columns are immutable after creation, so
// this is a consistency projection: a selection naming the session's own
// Bot/TeamBot is applied; a selection naming another Bot is a surface-only
// delegation (a child session may name a member Bot for its prompt/tools while
// keeping the parent's ownership) and is not applied; a session with no Bot
// owner (pre-A4) is refused — it is not runnable.
//
// applied=false is a normal outcome for a surface-only binding and for an
// unowned (pre-A4) session: the input is a ledger fact either way, and the run
// path refuses the unowned session when it resolves the attempt. ErrNoSession
// means the session row does not exist for this tenant.
func (s *Store) SetSessionBinding(ctx context.Context, tenantID, sessionID uuid.UUID,
	botID, teamBotID string) (bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, errors.New("store: session binding requires tenant and session ids")
	}
	botID = strings.TrimSpace(botID)
	teamBotID = strings.TrimSpace(teamBotID)

	return s.setSessionBindingSQLite(ctx, tenantID, sessionID, botID, teamBotID)
}

// GetSessionBinding reads the session's ownership projection. found=false means
// the session does not exist for this tenant; a found session with no Bot owner
// returns the zero value.
func (s *Store) GetSessionBinding(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionBinding, bool, error) {

	return s.getSessionBindingSQLite(ctx, tenantID, sessionID)
}

// Event is one committed fact.
type Event struct {
	Seq     int64           `json:"seq"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// AppendEvent commits one event and returns its per-session sequence. The
// sequence is allocated under the session row lock, so two writers on the same
// session cannot interleave but different sessions never contend.
func (s *Store) AppendEvent(ctx context.Context, tenantID, sessionID uuid.UUID, kind string, payload any) (int64, error) {
	seq, _, err := s.AppendEventDedup(ctx, tenantID, sessionID, kind, payload, "")
	return seq, err
}

// AppendEventDedup is AppendEvent with an optional idempotency key. A non-empty
// key that already exists returns the existing sequence with inserted=false and
// writes nothing. The check and the allocation happen under the same session
// row lock, so concurrent retries cannot create a gap or a duplicate.
func (s *Store) AppendEventDedup(ctx context.Context, tenantID, sessionID uuid.UUID, kind string, payload any, dedupeKey string) (int64, bool, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, false, fmt.Errorf("store: marshal event: %w", err)
	}

	// Parity with the PostgreSQL retry loop: a bounded retry on the
	// normalized transient class (SQLite busy/locked after busy_timeout),
	// then the typed error. The observer fires only for a newly inserted
	// event, after commit.
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		seq, inserted, err := s.sqlite.appendEvent(ctx, tenantID, sessionID, kind, raw, dedupeKey)
		if err == nil {
			if inserted {
				s.notifyEvent(kind)
			}
			return seq, inserted, nil
		}
		lastErr = err
		if !isRetryableTx(err) {
			return 0, false, err
		}
		select {
		case <-ctx.Done():
			return 0, false, ctx.Err()
		case <-time.After(time.Duration(10+attempt*20) * time.Millisecond):
		}
	}
	return 0, false, lastErr

}

// ErrNoSession is returned when the session does not exist for the tenant.
var ErrNoSession = errors.New("store: session not found")

// LoadEvents returns up to limit events with seq > afterSeq, in order.
func (s *Store) LoadEvents(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}

	return s.sqlite.loadEvents(ctx, tenantID, sessionID, afterSeq, limit)
}

// LatestEventSeq returns the highest committed sequence visible in a session's
// ledger, or 0 when the session has no events. The query carries tenant_id, so
// a foreign session reads as empty rather than revealing another tenant's
// sequence. It is the read counterpart of AppendEvent's allocated seq.
func (s *Store) LatestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {

	return s.sqlite.latestEventSeq(ctx, tenantID, sessionID)
}

// Checkpoint is one compaction projection row. UptoSeq is the seq of the
// compaction event that produced it; KeptFromSeq is the seq of the first event
// the compaction retained (0 when the row cannot be anchored to events yet);
// Summary is the event's summary; TokensBefore/TokensAfter and PolicyVersion
// record the accounting and policy identity; RequestID is the manual
// compaction's idempotency key. The event log itself is never modified.
type Checkpoint struct {
	UptoSeq       int64
	KeptFromSeq   int64
	Summary       string
	TokensBefore  int
	TokensAfter   int
	PolicyVersion string
	SummaryHash   string
	RequestID     string
	CreatedAt     time.Time
}

// CheckpointRecord is one durable checkpoint save.
type CheckpointRecord struct {
	UptoSeq       int64
	KeptFromSeq   int64
	Summary       string
	TokensBefore  int
	TokensAfter   int
	PolicyVersion string
	SummaryHash   string
	RequestID     string
}

// checkpointSummaryHash is the durable identity of a checkpoint summary. It is
// duplicated from kernel (store is below kernel and cannot import it).
func checkpointSummaryHash(summary string) string {
	sum := sha256.Sum256([]byte(summary))
	return hex.EncodeToString(sum[:])
}

// SaveCheckpoint stores a compaction projection. Events are never deleted.
// A replay of the same compaction (same upto_seq) updates the row instead of
// inserting a second one, and a later refinement that knows the retained tail
// fills kept_from_seq without clearing an already-known value. A non-empty
// requestId is unique per session: a replayed manual compaction for a different
// seq fails instead of creating a second projection.
func (s *Store) SaveCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID, rec CheckpointRecord) error {
	summaryHash := checkpointSummaryHash(rec.Summary)
	if rec.SummaryHash == "" {
		rec.SummaryHash = summaryHash
	} else if rec.SummaryHash != summaryHash {
		return fmt.Errorf("store: checkpoint summary hash does not match the summary")
	}

	return s.sqlite.saveCheckpoint(ctx, tenantID, sessionID, rec)

}

// LoadCheckpoint returns the session's newest checkpoint (the largest
// upto_seq). found=false means the session has no checkpoint; the event log is
// then the only projection.
func (s *Store) LoadCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID) (Checkpoint, bool, error) {

	return s.sqlite.loadCheckpoint(ctx, tenantID, sessionID)

}

// CheckpointByRequest resolves a manual-compaction requestId from the
// idempotency ledger, not the prunable projection.
func (s *Store) CheckpointByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Checkpoint, bool, error) {

	return s.sqlite.checkpointByRequest(ctx, tenantID, sessionID, requestID)

}

// PruneCheckpoints deletes old checkpoint projections. The newest row is always
// kept; events are never touched.
func (s *Store) PruneCheckpoints(ctx context.Context, tenantID, sessionID uuid.UUID, maxCheckpoints int, ttl time.Duration) (int64, error) {
	if maxCheckpoints == 0 && ttl == 0 {
		return 0, nil
	}
	var ttlSeconds int64
	if ttl > 0 {
		ttlSeconds = int64(ttl / time.Second)
		if ttlSeconds == 0 {
			ttlSeconds = 1
		}
	}

	return s.sqlite.pruneCheckpoints(ctx, tenantID, sessionID, maxCheckpoints, ttlSeconds)

}

// Submission is the idempotent result of a client request.
type Submission struct {
	ID     uuid.UUID
	Seq    *int64
	Status string
}

// SubmissionOf reads the submission row for one (tenant, session, requestId)
// key without creating one. The shared input path uses it to recognize an
// idempotent replay before re-validating attachments: the bytes and quota were
// accepted when the input was first committed, and a later quota change must
// not turn the same requestId into a new refusal.
func (s *Store) SubmissionOf(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Submission, bool, error) {

	return s.submissionOfSQLite(ctx, tenantID, sessionID, requestID)

}

// Submit records a request idempotently. The key is (tenant, session,
// requestId), mirroring the event log's dedupe scope: a replay in the same
// session returns the existing row (and never creates a second user message),
// while the same requestId in another session is an independent submission. A
// tenant-wide key would leak the first session's submission/seq to the second
// (M3).
func (s *Store) Submit(ctx context.Context, tenantID uuid.UUID, requestID string, sessionID uuid.UUID, submissionID uuid.UUID) (Submission, bool, error) {

	return s.submitSQLite(ctx, tenantID, requestID, sessionID, submissionID)

}

// SetSubmissionStatus updates the submission state and the sequence at which it
// became visible. The session is part of the key: a requestId reused by another
// session has its own row.
func (s *Store) SetSubmissionStatus(ctx context.Context, tenantID, sessionID uuid.UUID, requestID, status string, seq int64) error {

	return s.setSubmissionStatusSQLite(ctx, tenantID, sessionID, requestID, status, seq)

}
