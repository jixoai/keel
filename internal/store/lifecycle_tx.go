package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// lifecycleTxAttempts bounds the whole-transaction replay for transient SQLite
// busy / PostgreSQL deadlock failures (the durable operations are conditional
// and idempotent: an aborted attempt leaves nothing behind).
const lifecycleTxAttempts = 8

func lifecycleRetryable(err error) bool {
	return errors.Is(err, storage.ErrTransient) || errors.Is(err, ErrTransient)
}

func lifecycleBackoff(attempt int) time.Duration {
	return time.Duration(5+attempt*10) * time.Millisecond
}

// beginLifecycleTx opens one transaction for the lifecycle engine. On SQLite
// the transaction is BEGIN IMMEDIATE on the tenant file (store.BeginTenantTransaction);
// on PostgreSQL it is a READ COMMITTED transaction with the tenant RLS setting
// pinned for its lifetime. The returned cleanup is always safe to call after
// Commit/Rollback.
func (s *Store) beginLifecycleTx(ctx context.Context, tenantID uuid.UUID) (lcTx, bool, func(), error) {
	if s == nil {
		return nil, false, nil, fmt.Errorf("%w: nil store", ErrUnsupported)
	}
	if s.sqlite != nil {
		tx, err := s.sqlite.beginTenantTransaction(ctx, tenantID)
		if err != nil {
			return nil, true, nil, err
		}
		return tx, true, func() { _ = tx.Close() }, nil
	}
	if s.backend == BackendSQLite {
		return nil, true, nil, fmt.Errorf("%w: SQLite backend selected but store was not opened", ErrUnsupported)
	}
	db := s.tenantPool
	if db == nil {
		db = s.pool
	}
	if db == nil {
		return nil, false, nil, fmt.Errorf("%w: no PostgreSQL handle", ErrUnsupported)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, false, nil, err
	}
	// Explicit READ COMMITTED: a stop waiting on the epoch lock must see Runs
	// committed while it waited (a repeatable-read snapshot would miss them).
	if _, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL READ COMMITTED"); err != nil {
		_ = tx.Rollback(ctx)
		return nil, false, nil, fmt.Errorf("store: set lifecycle isolation: %w", err)
	}
	if s.tenantPool != nil {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
			_ = tx.Rollback(ctx)
			return nil, false, nil, fmt.Errorf("store: set lifecycle tenant scope: %w", err)
		}
	}
	return tx, false, nil, nil
}

// runLifecycleTx runs fn in one lifecycle transaction, replaying the whole
// transaction on transient failures. The transaction is committed only when fn
// returns nil.
func (s *Store) runLifecycleTx(ctx context.Context, tenantID uuid.UUID, fn func(e *lcEngine) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	var lastErr error
	for attempt := 0; attempt < lifecycleTxAttempts; attempt++ {
		err := s.runLifecycleTxOnce(ctx, tenantID, fn)
		if err == nil {
			return nil
		}
		if !lifecycleRetryable(err) {
			return err
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("store: lifecycle transaction: %w", ctx.Err())
		case <-time.After(lifecycleBackoff(attempt)):
		}
	}
	return lastErr
}

func (s *Store) runLifecycleTxOnce(ctx context.Context, tenantID uuid.UUID, fn func(e *lcEngine) error) error {
	tx, sqlite, cleanup, err := s.beginLifecycleTx(ctx, tenantID)
	if err != nil {
		return err
	}
	if cleanup != nil {
		defer cleanup()
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := fn(e); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}

// withRunCreationTx opens a transaction that first takes the tenant epoch
// shared lock, then locks the session row, and hands the engine + epoch to fn.
// This is the lock-order-safe creation seam: epoch (S) -> session (X).
func (s *Store) withRunCreationTx(ctx context.Context, tenantID, sessionID uuid.UUID, fn func(e *lcEngine, epoch int64, state *SessionRunState) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	if sessionID == uuid.Nil {
		return ErrNoSession
	}
	var lastErr error
	for attempt := 0; attempt < lifecycleTxAttempts; attempt++ {
		err := s.runLifecycleTxOnce(ctx, tenantID, func(e *lcEngine) error {
			epoch, err := e.lockEpochShared(ctx)
			if err != nil {
				return err
			}
			state, err := e.lockSession(ctx, sessionID)
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			if err != nil {
				return err
			}
			return fn(e, epoch, &state)
		})
		if err == nil {
			return nil
		}
		if !lifecycleRetryable(err) {
			return err
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("store: create run transaction: %w", ctx.Err())
		case <-time.After(lifecycleBackoff(attempt)):
		}
	}
	return lastErr
}

// BeginSessionCreatingRun opens the lock-order-safe live transaction for a
// blocking that may create a Run (kernel Commit user.message / trigger fact).
// Steps: ensure tenant_stop_epochs row, SELECT epoch ... FOR SHARE (SQLite
// BEGIN IMMEDIATE already holds the write lock), then lock the session row.
// The caller appends the triggering fact and creates the Run in this same
// transaction, then Commit/Rollback. Non-Run commits keep BeginSession and do
// not take the epoch lock.
type RunCreationTxn struct {
	s        *Store
	e        *lcEngine
	tx       lcTx
	cleanup  func()
	state    SessionRunState
	epoch    int64
	done     bool
	commited bool
}

// BeginSessionCreatingRun opens the epoch-shared + session-locked transaction.
func (s *Store) BeginSessionCreatingRun(ctx context.Context, tenantID, sessionID uuid.UUID) (*RunCreationTxn, error) {
	tx, sqlite, cleanup, err := s.beginLifecycleTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rollback := func() {
		_ = tx.Rollback(context.Background())
		if cleanup != nil {
			cleanup()
		}
	}
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, time.Now().UTC())
	if err != nil {
		rollback()
		return nil, err
	}
	epoch, err := e.lockEpochShared(ctx)
	if err != nil {
		rollback()
		return nil, err
	}
	state, err := e.lockSession(ctx, sessionID)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		rollback()
		return nil, ErrNoSession
	}
	if err != nil {
		rollback()
		return nil, err
	}
	return &RunCreationTxn{s: s, e: e, tx: tx, cleanup: cleanup, state: state, epoch: epoch}, nil
}

// Epoch is the tenant stop epoch read under the shared lock.
func (t *RunCreationTxn) Epoch() int64 { return t.epoch }

// SessionState is the session pointers read under the session lock.
func (t *RunCreationTxn) SessionState() SessionRunState { return t.state }

// CreateRun inserts a Run inside this transaction using the frozen epoch and
// session lock.
func (t *RunCreationTxn) CreateRun(ctx context.Context, req CreateRunRequest) (CreatedRun, error) {
	if t.done {
		return CreatedRun{}, ErrTenantTransactionClosed
	}
	req.TenantID, req.SessionID = t.e.tenantID, t.state.SessionID
	created, err := t.e.createRunLocked(ctx, req, t.epoch, &t.state)
	if err != nil {
		return CreatedRun{}, err
	}
	return created, nil
}

// AttachSpawnInput attaches the child's first input inside this transaction.
func (t *RunCreationTxn) AttachSpawnInput(ctx context.Context, inputSeq int64) (RunRecord, error) {
	if t.done {
		return RunRecord{}, ErrTenantTransactionClosed
	}
	return t.e.attachSpawnInputLocked(ctx, t.state.SessionID, inputSeq, &t.state)
}

// Commit commits the transaction; subsequent calls are no-ops.
func (t *RunCreationTxn) Commit(ctx context.Context) error {
	if t.done {
		return nil
	}
	t.done = true
	defer func() {
		if t.cleanup != nil {
			t.cleanup()
		}
	}()
	if err := t.tx.Commit(ctx); err != nil {
		return err
	}
	t.commited = true
	return nil
}

// Rollback discards the transaction; safe after Commit.
func (t *RunCreationTxn) Rollback(ctx context.Context) error {
	if t.done {
		return nil
	}
	t.done = true
	defer func() {
		if t.cleanup != nil {
			t.cleanup()
		}
	}()
	return t.tx.Rollback(ctx)
}

// IsCommitted reports whether Commit succeeded (diagnostics/tests).
func (t *RunCreationTxn) IsCommitted() bool { return t.commited }
