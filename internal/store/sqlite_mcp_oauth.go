//go:build sqlite

// MCP OAuth persistence on SQLite (tenant schema v13).
//
// The state document is AES-256-GCM ciphertext keyed by (tenant, server) and
// bound to that pair, exactly like the PostgreSQL path; pending browser steps,
// the supersede rule and the one-active-step invariant are the same. All rows
// are tenant-local, so credentials and pending steps live in the tenant file and
// no OAuth transaction spans files.
//
// Two operations are global in PostgreSQL and become bounded scans over the
// catalog's initialized tenant files here, because their SQL has no tenant
// predicate: a pending row looked up by state alone (the browser callback's
// capability) and the retention sweep. Every per-file statement still filters
// tenant_id and no transaction spans files.
//
// The refresh lock is the one semantic difference: PostgreSQL uses a session
// advisory lock across processes. SQLite's supported profile is a single
// process, so the lock here is an in-process FIFO keyed by (tenant, server). It
// serializes concurrent refreshes in one process and makes no cross-process
// claim (storage.Capabilities.CrossProcessLeases stays false).

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

const mcpOAuthPendingColumns = `tenant_id, server, state, code_verifier, redirect_uri,
	authorization_url, COALESCE(scopes, ''), expires_at, consumed_at, created_at`

func (b *sqliteBackend) loadMCPOAuthCredentials(ctx context.Context, tenantID uuid.UUID, server string, box *SecretBox) (MCPOAuthCredentials, error) {
	if box == nil {
		return MCPOAuthCredentials{}, ErrSecretKeyMissing
	}
	var (
		row       MCPOAuthCredentials
		sealed    []byte
		scopes    sql.NullString
		expiresAt sql.NullInt64
		updatedAt int64
	)
	found := false
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		err := db.QueryRow(ctx,
			`SELECT payload, scopes, expires_at, version, updated_at
			 FROM mcp_oauth_credentials WHERE tenant_id = $1 AND server = $2`,
			tenantID.String(), server).Scan(&sealed, &scopes, &expiresAt, &row.Version, &updatedAt)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: load MCP OAuth credentials: %w", err)
		}
		found = true
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return MCPOAuthCredentials{}, ErrMCPOAuthNotFound
	}
	if err != nil {
		return MCPOAuthCredentials{}, err
	}
	if !found {
		return MCPOAuthCredentials{}, ErrMCPOAuthNotFound
	}
	plaintext, err := box.Open(sealed, MCPOAuthAAD(tenantID, server))
	if err != nil {
		return MCPOAuthCredentials{}, err
	}
	row.TenantID = tenantID
	row.Server = server
	row.Payload = plaintext
	if scopes.Valid {
		row.Scopes = scopes.String
	}
	if expiresAt.Valid {
		at := microTime(expiresAt.Int64)
		row.ExpiresAt = &at
	}
	row.UpdatedAt = microTime(updatedAt)
	return row, nil
}

func (b *sqliteBackend) saveMCPOAuthCredentials(ctx context.Context, credentials MCPOAuthCredentials, box *SecretBox) error {
	if box == nil {
		return ErrSecretKeyMissing
	}
	if credentials.Server == "" {
		return errors.New("store: MCP OAuth server name is required")
	}
	sealed, err := box.Seal(credentials.Payload, MCPOAuthAAD(credentials.TenantID, credentials.Server))
	if err != nil {
		return err
	}
	version := credentials.Version
	if version <= 0 {
		version = 1
	}
	var scopes any
	if credentials.Scopes != "" {
		scopes = credentials.Scopes
	}
	now := microsNow()
	return b.withTenantWriteTx(ctx, credentials.TenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO mcp_oauth_credentials
			 (tenant_id, server, payload, scopes, expires_at, version, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
			 ON CONFLICT (tenant_id, server) DO UPDATE
			 SET payload = excluded.payload, scopes = excluded.scopes,
			     expires_at = excluded.expires_at, version = excluded.version,
			     updated_at = excluded.updated_at`,
			credentials.TenantID.String(), credentials.Server, sealed, scopes,
			nullableMicros(credentials.ExpiresAt), version, now); err != nil {
			return fmt.Errorf("store: save MCP OAuth credentials: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) deleteMCPOAuthCredentials(ctx context.Context, tenantID uuid.UUID, server string) error {
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`DELETE FROM mcp_oauth_credentials WHERE tenant_id = $1 AND server = $2`,
			tenantID.String(), server); err != nil {
			return fmt.Errorf("store: delete MCP OAuth credentials: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) startMCPOAuthPending(ctx context.Context, pending MCPOAuthPending) error {
	if pending.State == "" || pending.CodeVerifier == "" || pending.RedirectURL == "" {
		return errors.New("store: MCP OAuth pending needs state, verifier, and redirect URI")
	}
	var scopes any
	if pending.Scopes != "" {
		scopes = pending.Scopes
	}
	now := microsNow()
	return b.withTenantWriteTx(ctx, pending.TenantID, func(tx storage.Tx) error {
		// Supersede the server's active step in the same transaction; the partial
		// unique index is the backstop.
		if _, err := tx.Exec(ctx,
			`UPDATE mcp_oauth_pending SET consumed_at = $3
			 WHERE tenant_id = $1 AND server = $2 AND consumed_at IS NULL`,
			pending.TenantID.String(), pending.Server, now); err != nil {
			return fmt.Errorf("store: supersede MCP OAuth pending: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO mcp_oauth_pending
			 (tenant_id, server, state, code_verifier, redirect_uri, authorization_url, scopes, expires_at, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			pending.TenantID.String(), pending.Server, pending.State, pending.CodeVerifier,
			pending.RedirectURL, pending.AuthorizationURL, scopes,
			pending.ExpiresAt.UTC().UnixMicro(), now); err != nil {
			return fmt.Errorf("store: insert MCP OAuth pending: %w", err)
		}
		return nil
	})
}

func scanMCPOAuthPendingSQLite(row storage.Row) (MCPOAuthPending, error) {
	var (
		pending   MCPOAuthPending
		rawTenant string
		expiresAt int64
		consumed  sql.NullInt64
		createdAt int64
	)
	err := row.Scan(&rawTenant, &pending.Server, &pending.State, &pending.CodeVerifier,
		&pending.RedirectURL, &pending.AuthorizationURL, &pending.Scopes,
		&expiresAt, &consumed, &createdAt)
	if errors.Is(err, ErrNotFound) {
		return MCPOAuthPending{}, ErrMCPOAuthNotFound
	}
	if err != nil {
		return MCPOAuthPending{}, err
	}
	parsed, err := uuid.Parse(rawTenant)
	if err != nil {
		return MCPOAuthPending{}, fmt.Errorf("store: scan MCP OAuth pending tenant: %w", err)
	}
	pending.TenantID = parsed
	pending.ExpiresAt = microTime(expiresAt)
	if consumed.Valid {
		at := microTime(consumed.Int64)
		pending.ConsumedAt = &at
	}
	pending.CreatedAt = microTime(createdAt)
	return pending, nil
}

func (b *sqliteBackend) getMCPOAuthPending(ctx context.Context, tenantID uuid.UUID, server, state string) (MCPOAuthPending, error) {
	var pending MCPOAuthPending
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		row, err := scanMCPOAuthPendingSQLite(db.QueryRow(ctx,
			`SELECT `+mcpOAuthPendingColumns+` FROM mcp_oauth_pending
			 WHERE tenant_id = $1 AND server = $2 AND state = $3`,
			tenantID.String(), server, state))
		if err != nil {
			return err
		}
		pending = row
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return MCPOAuthPending{}, ErrMCPOAuthNotFound
	}
	if err != nil {
		if errors.Is(err, ErrMCPOAuthNotFound) {
			return MCPOAuthPending{}, err
		}
		return MCPOAuthPending{}, fmt.Errorf("store: get MCP OAuth pending: %w", err)
	}
	return pending, nil
}

func (b *sqliteBackend) findMCPOAuthPendingByState(ctx context.Context, state string) (MCPOAuthPending, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return MCPOAuthPending{}, fmt.Errorf("store: find MCP OAuth pending: %w", err)
	}
	for _, tenantID := range tenants {
		var pending MCPOAuthPending
		found := false
		err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
			row, err := scanMCPOAuthPendingSQLite(db.QueryRow(ctx,
				`SELECT `+mcpOAuthPendingColumns+` FROM mcp_oauth_pending WHERE state = $1 AND tenant_id = $2`, state, tenantID.String()))
			if errors.Is(err, ErrMCPOAuthNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			pending = row
			found = true
			return nil
		})
		if err != nil {
			return MCPOAuthPending{}, fmt.Errorf("store: find MCP OAuth pending: %w", err)
		}
		if found {
			return pending, nil
		}
	}
	return MCPOAuthPending{}, ErrMCPOAuthNotFound
}

func (b *sqliteBackend) consumeMCPOAuthPending(ctx context.Context, tenantID uuid.UUID, server, state string) (MCPOAuthPending, error) {
	var pending MCPOAuthPending
	now := microsNow()
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		row, err := scanMCPOAuthPendingSQLite(tx.QueryRow(ctx,
			`UPDATE mcp_oauth_pending SET consumed_at = $4
			 WHERE tenant_id = $1 AND server = $2 AND state = $3 AND consumed_at IS NULL
			 RETURNING `+mcpOAuthPendingColumns,
			tenantID.String(), server, state, now))
		if err != nil {
			return err
		}
		pending = row
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return MCPOAuthPending{}, ErrMCPOAuthNotFound
	}
	if err != nil {
		if errors.Is(err, ErrMCPOAuthNotFound) {
			return MCPOAuthPending{}, err
		}
		return MCPOAuthPending{}, fmt.Errorf("store: consume MCP OAuth pending: %w", err)
	}
	return pending, nil
}

func (b *sqliteBackend) pruneMCPOAuthPending(ctx context.Context, before time.Time) (int64, error) {
	if before.IsZero() {
		before = time.Now()
	}
	cutoff := before.UTC().UnixMicro()
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: prune MCP OAuth pending: %w", err)
	}
	var total int64
	for _, tenantID := range tenants {
		err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
			tag, err := tx.Exec(ctx,
				`DELETE FROM mcp_oauth_pending
				 WHERE tenant_id = $1
				   AND ((consumed_at IS NOT NULL AND consumed_at <= $2) OR expires_at <= $2)`,
				tenantID.String(), cutoff)
			if err != nil {
				return fmt.Errorf("store: prune MCP OAuth pending: %w", err)
			}
			total += tag.RowsAffected()
			return nil
		})
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// withMCPOAuthRefreshLock runs fn under the in-process (tenant, server) refresh
// lock. A wait longer than wait reports ErrMCPOAuthRefreshLockBusy. The lock is
// not reentrant.
func (b *sqliteBackend) withMCPOAuthRefreshLock(ctx context.Context, tenantID uuid.UUID, server string, wait time.Duration, fn func(ctx context.Context) error) error {
	if fn == nil {
		return nil
	}
	if wait <= 0 {
		wait = 30 * time.Second
	}
	key := mcpOAuthLockKey(tenantID, server)
	acquireCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	release, err := b.oauthLocks.acquire(acquireCtx, key)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return ErrMCPOAuthRefreshLockBusy
		}
		return err
	}
	defer release()
	return fn(ctx)
}

// keyedLockSet is a cancellation-aware FIFO mutex keyed by an int64. It
// serializes refreshes inside one process; it is not a cross-process lock.
type keyedLockSet struct {
	mu    sync.Mutex
	locks map[int64]*keyedLock
}

type keyedLock struct {
	held    bool
	waiters []chan struct{}
}

func (s *keyedLockSet) acquire(ctx context.Context, key int64) (func(), error) {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = make(map[int64]*keyedLock)
	}
	lock := s.locks[key]
	if lock == nil {
		lock = &keyedLock{}
		s.locks[key] = lock
	}
	if !lock.held {
		lock.held = true
		s.mu.Unlock()
		return s.releaser(key, lock), nil
	}
	granted := make(chan struct{})
	lock.waiters = append(lock.waiters, granted)
	s.mu.Unlock()
	select {
	case <-granted:
		// Ownership was handed over by the previous holder; held stays true.
		return s.releaser(key, lock), nil
	case <-ctx.Done():
		s.mu.Lock()
		queued := false
		for i, waiter := range lock.waiters {
			if waiter == granted {
				lock.waiters = append(lock.waiters[:i], lock.waiters[i+1:]...)
				queued = true
				break
			}
		}
		s.mu.Unlock()
		if queued {
			return nil, ctx.Err()
		}
		// A concurrent release granted the slot just as we canceled; we own it
		// now, so release it and report the cancellation to this caller.
		release := s.releaser(key, lock)
		release()
		return nil, ctx.Err()
	}
}

func (s *keyedLockSet) releaser(key int64, lock *keyedLock) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if len(lock.waiters) > 0 {
				next := lock.waiters[0]
				lock.waiters = lock.waiters[1:]
				close(next)
				return
			}
			lock.held = false
			delete(s.locks, key)
		})
	}
}
