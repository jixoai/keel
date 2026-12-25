// SQLite placement store. It implements exactly the Store contract in
// store.go, and deliberately mirrors the PostgreSQL transitions in pg.go one
// for one: the epoch compare-and-set and live-lease checks of a claim, the
// counted run-slot admission, the durable FIFO queue and its single guarded
// queued -> pending promotion, the memory ceiling and the observed-duration
// ETA.
//
// The difference is the concurrency boundary. PostgreSQL serializes a tenant's
// admissions with an advisory lock because its control database holds every
// tenant. SQLite keeps one file per tenant, and every placement operation is
// one BEGIN IMMEDIATE transaction on that file (plus the tenant FIFO write
// slot held by Store.TenantTransaction), so the writer lock is the
// serialization point: two admissions cannot interleave, the tenant quota
// cannot be oversold across groups, and a queue head is promoted exactly once
// without an advisory lock or a FOR UPDATE.
//
// The SQL is SQLite SQL: TEXT UUIDs, INTEGER Unix-microsecond instants, a
// per-tenant counter row instead of nextval, and the sample_id autoincrement
// as the PostgreSQL ctid tie-breaker. The store never uses raw handles: every
// write goes through the tenant transaction boundary and its coordinator.
package placement

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	keelstore "github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// TenantStore is the tenant-boundary surface the SQLite placement store
// consumes. *store.Store implements it (TenantTransaction, TenantQuery,
// ListInitializedTenantIDs) without placement importing package store.
type TenantStore interface {
	// TenantTransaction runs fn inside one tenant-scoped write transaction.
	TenantTransaction(ctx context.Context, tenantID uuid.UUID, fn func(storage.Tx) error) error
	// TenantQuery runs fn against one tenant database without a write
	// transaction (a WAL read on SQLite). Its first call for a catalogued tenant
	// cold-opens that tenant file (migration + tenant_meta pin), the same
	// side effect TenantTransaction has; a read never creates a file for an
	// uncatalogued tenant.
	TenantQuery(ctx context.Context, tenantID uuid.UUID, fn func(storage.Queryer, storage.RowQueryer) error) error
	// ListInitializedTenantIDs names the tenant files a cross-tenant operator
	// scan may read.
	ListInitializedTenantIDs(ctx context.Context) ([]uuid.UUID, error)
}

// SQLiteStore is the per-tenant-file Store implementation.
type SQLiteStore struct {
	tenants   TenantStore
	txRetries int
}

// NewSQLiteStore wraps the store's tenant boundary. The caller opens and
// migrates the tenant files through internal/store first; schema v10 owns the
// placement DDL.
func NewSQLiteStore(tenants TenantStore) *SQLiteStore {
	return &SQLiteStore{tenants: tenants, txRetries: 4}
}

var _ Store = (*SQLiteStore)(nil)

func sqliteNowMicros() int64 { return time.Now().UnixMicro() }

func sqliteTime(micros int64) time.Time { return time.UnixMicro(micros).UTC() }

// --- groups ---------------------------------------------------------------

const sqliteGroupSelect = `SELECT tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes,
                                  status, created_at, updated_at
                             FROM groups`

func scanSQLiteGroup(row storage.Row) (Group, error) {
	var (
		group              Group
		rawTenant, rawID   string
		createdAt, updated int64
	)
	if err := row.Scan(&rawTenant, &rawID, &group.Name, &group.MaxConcurrentRuns,
		&group.MemoryLimitBytes, &group.Status, &createdAt, &updated); err != nil {
		return Group{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return Group{}, err
	}
	groupID, err := uuid.Parse(rawID)
	if err != nil {
		return Group{}, err
	}
	group.TenantID, group.GroupID = tenantID, groupID
	group.CreatedAt, group.UpdatedAt = sqliteTime(createdAt), sqliteTime(updated)
	return group, nil
}

func sqliteGroupByID(r storage.RowQueryer, ctx context.Context, tenantID, groupID uuid.UUID) (Group, error) {
	return scanSQLiteGroup(r.QueryRow(ctx, sqliteGroupSelect+`
		 WHERE tenant_id = ?1 AND group_id = ?2`, tenantID.String(), groupID.String()))
}

func (s *SQLiteStore) CreateGroup(ctx context.Context, spec GroupSpec) (Group, error) {
	if err := validateGroupSpec(spec); err != nil {
		return Group{}, err
	}
	now := sqliteNowMicros()
	var group Group
	err := s.inTx(ctx, spec.TenantID, func(tx storage.Tx) error {
		created, err := scanSQLiteGroup(tx.QueryRow(ctx,
			`INSERT INTO groups (tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes,
			                     status, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, 'active', ?6, ?6)
			 RETURNING tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes,
			           status, created_at, updated_at`,
			spec.TenantID.String(), spec.GroupID.String(), spec.Name,
			spec.MaxConcurrentRuns, spec.MemoryLimitBytes, now))
		if err != nil {
			if errors.Is(err, storage.ErrConflict) {
				return fmt.Errorf("%w: %s", ErrGroupExists, spec.Name)
			}
			return fmt.Errorf("placement: create group: %w", err)
		}
		group = created
		return nil
	})
	if err != nil {
		return Group{}, err
	}
	return group, nil
}

func (s *SQLiteStore) EnsureGroup(ctx context.Context, spec GroupSpec) (Group, error) {
	if err := validateGroupSpec(spec); err != nil {
		return Group{}, err
	}
	now := sqliteNowMicros()
	var group Group
	err := s.inTx(ctx, spec.TenantID, func(tx storage.Tx) error {
		row := tx.QueryRow(ctx,
			`INSERT INTO groups (tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes,
			                     status, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, 'active', ?6, ?6)
			 ON CONFLICT (tenant_id, name) DO NOTHING
			 RETURNING tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes,
			           status, created_at, updated_at`,
			spec.TenantID.String(), spec.GroupID.String(), spec.Name,
			spec.MaxConcurrentRuns, spec.MemoryLimitBytes, now)
		var err error
		group, err = scanSQLiteGroup(row)
		if err == nil {
			return nil
		}
		if !errors.Is(err, storage.ErrNotFound) {
			return err
		}
		// Another writer created it (or it existed before). The same BEGIN
		// IMMEDIATE transaction sees the committed winner.
		group, err = scanSQLiteGroup(tx.QueryRow(ctx, sqliteGroupSelect+`
			 WHERE tenant_id = ?1 AND name = ?2`, spec.TenantID.String(), spec.Name))
		if errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("placement: ensure group: %w", ErrGroupNotFound)
		}
		return err
	})
	if err != nil {
		return Group{}, err
	}
	return group, nil
}

func (s *SQLiteStore) GetGroup(ctx context.Context, tenantID, groupID uuid.UUID) (Group, error) {
	var group Group
	err := s.read(ctx, tenantID, func(_ storage.Queryer, r storage.RowQueryer) error {
		var err error
		group, err = sqliteGroupByID(r, ctx, tenantID, groupID)
		return err
	})
	if errors.Is(err, storage.ErrNotFound) {
		return Group{}, fmt.Errorf("placement: get group: %w", ErrGroupNotFound)
	}
	if err != nil {
		return Group{}, fmt.Errorf("placement: get group: %w", err)
	}
	return group, nil
}

func (s *SQLiteStore) ListGroups(ctx context.Context, tenantID uuid.UUID) ([]Group, error) {
	var groups []Group
	err := s.read(ctx, tenantID, func(q storage.Queryer, _ storage.RowQueryer) error {
		rows, err := q.Query(ctx, sqliteGroupSelect+`
			 WHERE tenant_id = ?1 ORDER BY name`, tenantID.String())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			group, err := scanSQLiteGroup(rows)
			if err != nil {
				return err
			}
			groups = append(groups, group)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("placement: list groups: %w", err)
	}
	return groups, nil
}

func (s *SQLiteStore) SetGroupStatus(ctx context.Context, tenantID, groupID uuid.UUID, status string) (Group, error) {
	if err := ValidateGroupStatus(status); err != nil {
		return Group{}, err
	}
	now := sqliteNowMicros()
	var group Group
	err := s.inTx(ctx, tenantID, func(tx storage.Tx) error {
		updated, err := scanSQLiteGroup(tx.QueryRow(ctx,
			`UPDATE groups SET status = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND group_id = ?2 AND status <> 'retired'
			  RETURNING tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes,
			            status, created_at, updated_at`,
			tenantID.String(), groupID.String(), status, now))
		if errors.Is(err, storage.ErrNotFound) {
			if _, getErr := sqliteGroupByID(tx, ctx, tenantID, groupID); getErr != nil {
				if errors.Is(getErr, storage.ErrNotFound) {
					return fmt.Errorf("placement: get group: %w", ErrGroupNotFound)
				}
				return getErr
			}
			return &Conflict{
				Reason: ReasonGroupUnavailable, TenantID: tenantID, GroupID: groupID,
				Detail: fmt.Sprintf("retired group cannot become %q", status),
			}
		}
		if err != nil {
			return fmt.Errorf("placement: set group status: %w", err)
		}
		group = updated
		return nil
	})
	if err != nil {
		return Group{}, err
	}
	return group, nil
}

// --- placements -----------------------------------------------------------

const sqlitePlacementSelect = `SELECT tenant_id, session_id, group_id, worker_id, epoch, lease_until, updated_at
                                 FROM session_placement`

func scanSQLitePlacement(row storage.Row) (Placement, error) {
	var (
		placement                     Placement
		rawTenant, rawSession, rawGrp string
		leaseUntil, updatedAt         int64
	)
	if err := row.Scan(&rawTenant, &rawSession, &rawGrp, &placement.WorkerID,
		&placement.Epoch, &leaseUntil, &updatedAt); err != nil {
		return Placement{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return Placement{}, err
	}
	sessionID, err := uuid.Parse(rawSession)
	if err != nil {
		return Placement{}, err
	}
	groupID, err := uuid.Parse(rawGrp)
	if err != nil {
		return Placement{}, err
	}
	placement.TenantID, placement.SessionID, placement.GroupID = tenantID, sessionID, groupID
	placement.LeaseUntil, placement.UpdatedAt = sqliteTime(leaseUntil), sqliteTime(updatedAt)
	return placement, nil
}

func sqlitePlacementBySession(r storage.RowQueryer, ctx context.Context, tenantID, sessionID uuid.UUID) (Placement, error) {
	return scanSQLitePlacement(r.QueryRow(ctx, sqlitePlacementSelect+`
		 WHERE tenant_id = ?1 AND session_id = ?2`, tenantID.String(), sessionID.String()))
}

func (s *SQLiteStore) GetPlacement(ctx context.Context, tenantID, sessionID uuid.UUID) (Placement, error) {
	var placement Placement
	err := s.read(ctx, tenantID, func(_ storage.Queryer, r storage.RowQueryer) error {
		var err error
		placement, err = sqlitePlacementBySession(r, ctx, tenantID, sessionID)
		return err
	})
	if errors.Is(err, storage.ErrNotFound) {
		return Placement{}, fmt.Errorf("placement: get placement: %w", ErrPlacementNotFound)
	}
	if err != nil {
		return Placement{}, fmt.Errorf("placement: get placement: %w", err)
	}
	return placement, nil
}

func (s *SQLiteStore) ClaimPlacement(ctx context.Context, req claimWrite) (Placement, error) {
	ttl := req.ttl
	if ttl <= 0 {
		ttl = DefaultLeaseTTL
	}
	var out Placement
	err := s.inTx(ctx, req.tenantID, func(tx storage.Tx) error {
		now := sqliteNowMicros()
		current, err := sqlitePlacementBySession(tx, ctx, req.tenantID, req.sessionID)
		found := err == nil
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("placement: lock placement: %w", err)
		}
		live := found && current.LeaseUntil.UnixMicro() > now
		if !found && req.expectedEpoch != 0 {
			return &Conflict{
				Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
				ExpectedEpoch: req.expectedEpoch, Detail: "session has no placement",
			}
		}
		if found && current.Epoch != req.expectedEpoch {
			return &Conflict{
				Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
				GroupID: current.GroupID, ExpectedEpoch: req.expectedEpoch,
				CurrentEpoch: current.Epoch, Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
			}
		}

		group := current.GroupID
		epoch := int64(1)
		if found {
			epoch = current.Epoch + 1
			if req.groupID != nil && *req.groupID != current.GroupID {
				if live {
					return &Conflict{
						Reason: req.moveReason, TenantID: req.tenantID, SessionID: req.sessionID,
						GroupID: current.GroupID, ExpectedEpoch: req.expectedEpoch,
						CurrentEpoch: current.Epoch, Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
						Detail: "live placement in another group must drain or expire before a move",
					}
				}
				group = *req.groupID
			}
			if live && current.WorkerID != req.workerID {
				return &Conflict{
					Reason: ReasonLeaseHeld, TenantID: req.tenantID, SessionID: req.sessionID,
					GroupID: current.GroupID, ExpectedEpoch: req.expectedEpoch,
					CurrentEpoch: current.Epoch, Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
				}
			}
		} else {
			if req.groupID == nil {
				return &Conflict{
					Reason: ReasonGroupUnavailable, TenantID: req.tenantID, SessionID: req.sessionID,
					Detail: "no group resolved for an unplaced session",
				}
			}
			group = *req.groupID
		}
		if err := sqliteCheckGroupTx(ctx, tx, req.tenantID, group, found && group == current.GroupID); err != nil {
			return err
		}

		leaseUntil := now + ttl.Microseconds()
		if !found {
			out, err = scanSQLitePlacement(tx.QueryRow(ctx,
				`INSERT INTO session_placement
				        (tenant_id, session_id, group_id, worker_id, epoch, lease_until, updated_at)
				 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
				 RETURNING tenant_id, session_id, group_id, worker_id, epoch, lease_until, updated_at`,
				req.tenantID.String(), req.sessionID.String(), group.String(), req.workerID,
				epoch, leaseUntil, now))
			if err != nil {
				if errors.Is(err, storage.ErrConflict) {
					// A concurrent writer created the placement.
					return &Conflict{
						Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
						ExpectedEpoch: req.expectedEpoch, CurrentEpoch: 1,
						Detail: "a concurrent claim created the placement",
					}
				}
				return fmt.Errorf("placement: insert placement: %w", err)
			}
			return nil
		}

		// The write carries both fences: the epoch guard and the lease state.
		// Within BEGIN IMMEDIATE no other writer can interleave, so the Go checks
		// above are authoritative; the predicate is defence in depth.
		tag, err := tx.Exec(ctx,
			`UPDATE session_placement
			    SET group_id = ?3, worker_id = ?4, epoch = ?5, lease_until = ?6, updated_at = ?7
			  WHERE tenant_id = ?1 AND session_id = ?2 AND epoch = ?8
			    AND (lease_until <= ?7 OR worker_id = ?4)`,
			req.tenantID.String(), req.sessionID.String(), group.String(), req.workerID,
			epoch, leaseUntil, now, req.expectedEpoch)
		if err != nil {
			return fmt.Errorf("placement: claim placement: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return &Conflict{
				Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
				GroupID: current.GroupID, ExpectedEpoch: req.expectedEpoch,
				CurrentEpoch: current.Epoch, Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
			}
		}
		out, err = sqlitePlacementBySession(tx, ctx, req.tenantID, req.sessionID)
		if err != nil {
			return fmt.Errorf("placement: read claimed placement: %w", err)
		}
		return nil
	})
	if err != nil {
		return Placement{}, err
	}
	return out, nil
}

func (s *SQLiteStore) AdoptPlacement(ctx context.Context, req adoptWrite) (Placement, error) {
	ttl := req.ttl
	if ttl <= 0 {
		ttl = DefaultLeaseTTL
	}
	var out Placement
	err := s.inTx(ctx, req.tenantID, func(tx storage.Tx) error {
		now := sqliteNowMicros()
		current, err := sqlitePlacementBySession(tx, ctx, req.tenantID, req.sessionID)
		found := err == nil
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("placement: lock placement: %w", err)
		}
		live := found && current.LeaseUntil.UnixMicro() > now

		group := current.GroupID
		if found {
			if req.epoch < current.Epoch {
				return &Conflict{
					Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
					GroupID: current.GroupID, ExpectedEpoch: req.epoch, CurrentEpoch: current.Epoch,
					Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
					Detail: "kernel epoch is older than the stored placement",
				}
			}
			if req.groupID != nil && *req.groupID != current.GroupID {
				if live {
					return &Conflict{
						Reason: ReasonLeaseHeld, TenantID: req.tenantID, SessionID: req.sessionID,
						GroupID: current.GroupID, ExpectedEpoch: req.epoch, CurrentEpoch: current.Epoch,
						Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
						Detail: "live placement in another group must drain or expire before a move",
					}
				}
				group = *req.groupID
			}
			if live && current.WorkerID != req.workerID {
				return &Conflict{
					Reason: ReasonLeaseHeld, TenantID: req.tenantID, SessionID: req.sessionID,
					GroupID: current.GroupID, ExpectedEpoch: req.epoch, CurrentEpoch: current.Epoch,
					Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
				}
			}
		} else {
			if req.epoch <= 0 {
				return &Conflict{
					Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
					ExpectedEpoch: req.epoch, Detail: "adopt requires a positive kernel epoch",
				}
			}
			if req.groupID == nil {
				return &Conflict{
					Reason: ReasonGroupUnavailable, TenantID: req.tenantID, SessionID: req.sessionID,
					Detail: "no group resolved for an unplaced session",
				}
			}
			group = *req.groupID
		}
		if err := sqliteCheckGroupTx(ctx, tx, req.tenantID, group, found && group == current.GroupID); err != nil {
			return err
		}

		leaseUntil := now + ttl.Microseconds()
		if !found {
			out, err = scanSQLitePlacement(tx.QueryRow(ctx,
				`INSERT INTO session_placement
				        (tenant_id, session_id, group_id, worker_id, epoch, lease_until, updated_at)
				 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
				 RETURNING tenant_id, session_id, group_id, worker_id, epoch, lease_until, updated_at`,
				req.tenantID.String(), req.sessionID.String(), group.String(), req.workerID,
				req.epoch, leaseUntil, now))
			if err != nil {
				if errors.Is(err, storage.ErrConflict) {
					return &Conflict{
						Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
						ExpectedEpoch: req.epoch, Detail: "a concurrent claim created the placement",
					}
				}
				return fmt.Errorf("placement: insert adopted placement: %w", err)
			}
			return nil
		}

		tag, err := tx.Exec(ctx,
			`UPDATE session_placement
			    SET group_id = ?3, worker_id = ?4, epoch = ?5, lease_until = ?6, updated_at = ?7
			  WHERE tenant_id = ?1 AND session_id = ?2 AND epoch = ?8
			    AND (lease_until <= ?7 OR worker_id = ?4)`,
			req.tenantID.String(), req.sessionID.String(), group.String(), req.workerID,
			req.epoch, leaseUntil, now, current.Epoch)
		if err != nil {
			return fmt.Errorf("placement: adopt placement: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return &Conflict{
				Reason: ReasonEpochMismatch, TenantID: req.tenantID, SessionID: req.sessionID,
				GroupID: current.GroupID, ExpectedEpoch: req.epoch,
				CurrentEpoch: current.Epoch, Holder: current.WorkerID, LeaseUntil: current.LeaseUntil,
			}
		}
		out, err = sqlitePlacementBySession(tx, ctx, req.tenantID, req.sessionID)
		if err != nil {
			return fmt.Errorf("placement: read adopted placement: %w", err)
		}
		return nil
	})
	if err != nil {
		return Placement{}, err
	}
	return out, nil
}

func (s *SQLiteStore) ReleasePlacement(ctx context.Context, tenantID, sessionID uuid.UUID, workerID string, expectedEpoch int64) error {
	return s.inTx(ctx, tenantID, func(tx storage.Tx) error {
		// The PG store expresses "any worker" as $4 = ''. Keep the same
		// predicate so a caller that omits the holder behaves identically.
		tag, err := tx.Exec(ctx,
			`DELETE FROM session_placement
			  WHERE tenant_id = ?1 AND session_id = ?2 AND epoch = ?3
			    AND (?4 = '' OR worker_id = ?4)`,
			tenantID.String(), sessionID.String(), expectedEpoch, workerID)
		if err != nil {
			return fmt.Errorf("placement: release placement: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		current, err := sqlitePlacementBySession(tx, ctx, tenantID, sessionID)
		if errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("placement: get placement: %w", ErrPlacementNotFound)
		}
		if err != nil {
			return fmt.Errorf("placement: read left placement: %w", err)
		}
		return &Conflict{
			Reason: ReasonEpochMismatch, TenantID: tenantID, SessionID: sessionID, GroupID: current.GroupID,
			ExpectedEpoch: expectedEpoch, CurrentEpoch: current.Epoch, Holder: current.WorkerID,
			LeaseUntil: current.LeaseUntil,
		}
	})
}

func (s *SQLiteStore) ExpireWorkerPlacements(ctx context.Context, workerID string) (int64, error) {
	if workerID == "" {
		return 0, errors.New("placement: expire worker placements requires a worker id")
	}
	if s.tenants == nil {
		return 0, fmt.Errorf("placement: SQLite store is not wired: %w", storage.ErrUnsupported)
	}
	tenants, err := s.tenants.ListInitializedTenantIDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("placement: list tenants for placement expiry: %w", err)
	}
	var (
		total int64
		errs  []error
	)
	for _, tenantID := range tenants {
		tenantID := tenantID
		err := s.inTx(ctx, tenantID, func(tx storage.Tx) error {
			now := sqliteNowMicros()
			expired := now - int64(time.Second/time.Microsecond)
			tag, err := tx.Exec(ctx,
				`UPDATE session_placement
				    SET lease_until = ?2, updated_at = ?3
				  WHERE tenant_id = ?4 AND worker_id = ?1 AND lease_until > ?2`,
				workerID, expired, now, tenantID.String())
			if err != nil {
				return fmt.Errorf("placement: expire worker placements: %w", err)
			}
			total += tag.RowsAffected()
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", tenantID, err))
		}
	}
	return total, errors.Join(errs...)
}

// sqliteCheckGroupTx refuses a group that cannot take the write. Retired and
// missing are the same refusal (there is no target); draining is distinct
// because the group comes back after its sessions finish.
func sqliteCheckGroupTx(ctx context.Context, tx storage.Tx, tenantID, groupID uuid.UUID, allowDraining bool) error {
	var status string
	err := tx.QueryRow(ctx,
		`SELECT status FROM groups WHERE tenant_id = ?1 AND group_id = ?2`,
		tenantID.String(), groupID.String()).Scan(&status)
	if errors.Is(err, storage.ErrNotFound) || status == StatusRetired {
		return &Conflict{Reason: ReasonGroupUnavailable, TenantID: tenantID, GroupID: groupID}
	}
	if err != nil {
		return fmt.Errorf("placement: read group status: %w", err)
	}
	if status == StatusDraining && !allowDraining {
		return &Conflict{Reason: ReasonGroupDraining, TenantID: tenantID, GroupID: groupID,
			Detail: "group is draining and takes no new placements"}
	}
	return nil
}

// --- run admission and queue ---------------------------------------------

// sqliteNextQueueSeqTx allocates the next FIFO key in the same transaction
// that writes the queued row. The counter is per tenant file and monotonic:
// unlike max(queue_seq)+1 it never reuses a key after a promotion clears one.
func sqliteNextQueueSeqTx(ctx context.Context, tx storage.Tx, tenantID uuid.UUID) (int64, error) {
	var seq int64
	err := tx.QueryRow(ctx,
		`INSERT INTO placement_sequence (tenant_id, next_seq) VALUES (?1, 1)
		 ON CONFLICT (tenant_id) DO UPDATE SET next_seq = placement_sequence.next_seq + 1
		 RETURNING next_seq`, tenantID.String()).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("placement: allocate queue sequence: %w", err)
	}
	return seq, nil
}

// sqliteActiveCountsTx reports (activeGroup, activeTenant, usedMemory) for one
// group. Active is the shared store.ActiveSlotSQL predicate: pending/running
// plus canceling Runs holding a live Attempt lease; queued rows hold no slot.
func sqliteActiveCountsTx(ctx context.Context, tx storage.Tx, tenantID, groupID uuid.UUID, nowMicros int64) (int, int, int64, error) {
	var (
		activeTenant int
		activeGroup  int
		usedMemory   int64
	)
	activeSlot := keelstore.ActiveSlotSQL("r.", "?3")
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(CASE WHEN `+activeSlot+` THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN `+activeSlot+` AND r.group_id = ?2 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN `+activeSlot+` AND r.group_id = ?2
		                          THEN r.memory_bytes ELSE 0 END), 0)
		   FROM runs r WHERE r.tenant_id = ?1`,
		tenantID.String(), groupID.String(), nowMicros).Scan(&activeTenant, &activeGroup, &usedMemory); err != nil {
		return 0, 0, 0, fmt.Errorf("placement: count active runs: %w", err)
	}
	return activeGroup, activeTenant, usedMemory, nil
}

// sqliteGroupHasQueuedTx reports whether the group still has a queued run
// after the promotion pass. A new admission must join the tail behind it even
// when a slot looks free: the head may be blocked by the memory budget, and a
// newcomer taking that slot would break FIFO.
func sqliteGroupHasQueuedTx(ctx context.Context, tx storage.Tx, tenantID, groupID uuid.UUID) (bool, error) {
	var queued bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM runs
		                 WHERE tenant_id = ?1 AND group_id = ?2 AND status = 'queued')`,
		tenantID.String(), groupID.String()).Scan(&queued); err != nil {
		return false, fmt.Errorf("placement: probe queued head: %w", err)
	}
	return queued, nil
}

// sqliteQueuePositionQuery is the 1-based FIFO position of one session's head
// placement-queued Run inside its group (0 when the session has no queued
// placement head).
const sqliteQueuePositionQuery = `SELECT count(*) FROM runs r
	 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
	                AND s.head_run_id = r.run_id
	 WHERE r.tenant_id = ?1 AND r.group_id = ?2
	   AND r.status = 'queued' AND r.queue_reason = 'placement'
	   AND r.queue_seq <= COALESCE(
	       (SELECT cur.queue_seq FROM runs cur
	         JOIN sessions cs ON cs.tenant_id = cur.tenant_id AND cs.session_id = cur.session_id
	                         AND cs.head_run_id = cur.run_id
	        WHERE cur.tenant_id = ?1 AND cur.session_id = ?3
	          AND cur.status = 'queued' AND cur.queue_reason = 'placement'), 0)`

// sqliteQueueETATx builds the explainable wait from observed attempts. No
// history is QueueETA{Known:false}, never a fabricated zero.
func sqliteQueueETATx(ctx context.Context, tx storage.Tx, tenantID, groupID uuid.UUID, position, limit int) (QueueETA, error) {
	avg, samples, basis, err := sqliteAverageDurationTx(ctx, tx, tenantID, groupID)
	if err != nil {
		return QueueETA{}, err
	}
	if samples == 0 || avg <= 0 {
		return QueueETA{}, nil
	}
	return QueueETA{Known: true, Wait: etcWait(position, limit, avg), Samples: samples, Basis: basis}, nil
}

// sqliteAverageDurationTx reads the rolling average of observed attempt
// durations: the group window first, then the tenant window as documented
// fallback. Both are the newest ETASampleWindow samples; sample_id breaks
// observed_at ties exactly where PostgreSQL uses ctid.
func sqliteAverageDurationTx(ctx context.Context, tx storage.Tx, tenantID, groupID uuid.UUID) (time.Duration, int, string, error) {
	var (
		avg     sql.NullFloat64
		samples int
	)
	if err := tx.QueryRow(ctx,
		`SELECT avg(duration_ms), count(*) FROM (
		   SELECT duration_ms FROM run_duration_samples
		    WHERE tenant_id = ?1 AND group_id = ?2
		    ORDER BY observed_at DESC, sample_id DESC
		    LIMIT ?3
		 ) recent`, tenantID.String(), groupID.String(), ETASampleWindow).Scan(&avg, &samples); err != nil {
		return 0, 0, "", fmt.Errorf("placement: read group duration samples: %w", err)
	}
	if samples > 0 && avg.Valid {
		return time.Duration(avg.Float64 * float64(time.Millisecond)), samples, "group", nil
	}
	if err := tx.QueryRow(ctx,
		`SELECT avg(duration_ms), count(*) FROM (
		   SELECT duration_ms FROM run_duration_samples
		    WHERE tenant_id = ?1
		    ORDER BY observed_at DESC, sample_id DESC
		    LIMIT ?2
		 ) recent`, tenantID.String(), ETASampleWindow).Scan(&avg, &samples); err != nil {
		return 0, 0, "", fmt.Errorf("placement: read tenant duration samples: %w", err)
	}
	if samples > 0 && avg.Valid {
		return time.Duration(avg.Float64 * float64(time.Millisecond)), samples, "tenant", nil
	}
	return 0, 0, "", nil
}

// sqliteCapacityErrorTx builds the typed 429. RetryAfter comes from the
// nearest running lease in the refused scope (at least DefaultRetryAfter), so
// a client retry is explainable rather than a blind backoff.
func sqliteCapacityErrorTx(ctx context.Context, tx storage.Tx, req admitWrite, groupID uuid.UUID, reason CapacityReason, limit, active int, byGroup bool) error {
	query := `SELECT COALESCE(MIN(la.lease_until), 0)
	            FROM runs r
	            JOIN run_attempts la ON la.tenant_id = r.tenant_id AND la.run_id = r.run_id
	           WHERE r.tenant_id = ?1 AND r.status = 'running'
	             AND la.status IN ('running', 'canceling') AND la.lease_until IS NOT NULL`
	args := []any{req.tenantID.String()}
	if byGroup {
		query += ` AND r.group_id = ?2`
		args = append(args, groupID.String())
	}
	var nearest int64
	if err := tx.QueryRow(ctx, query, args...).Scan(&nearest); err != nil {
		nearest = 0
	}
	wait := time.Duration(0)
	if nearest > 0 {
		wait = sqliteTime(nearest).Sub(sqliteTime(sqliteNowMicros()))
	}
	if wait < DefaultRetryAfter {
		wait = DefaultRetryAfter
	}
	return &CapacityError{
		Reason:     reason,
		Resource:   capacityResource(reason),
		TenantID:   req.tenantID,
		SessionID:  req.sessionID,
		GroupID:    groupID,
		Limit:      limit,
		Active:     active,
		RetryAfter: wait,
	}
}

// sqliteMemoryErrorTx is the typed refusal of a group whose memory budget has
// no headroom; the wait is the nearest running attempt in the group.
func sqliteMemoryErrorTx(ctx context.Context, tx storage.Tx, req admitWrite, groupID uuid.UUID, used int64, active int) error {
	var (
		limit   int64
		nearest int64
	)
	if err := tx.QueryRow(ctx,
		`SELECT memory_limit_bytes FROM groups WHERE tenant_id = ?1 AND group_id = ?2`,
		req.tenantID.String(), groupID.String()).Scan(&limit); err != nil {
		return fmt.Errorf("placement: read group memory limit: %w", err)
	}
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(MIN(la.lease_until), 0)
		   FROM runs r
		   JOIN run_attempts la ON la.tenant_id = r.tenant_id AND la.run_id = r.run_id
		  WHERE r.tenant_id = ?1 AND r.group_id = ?2 AND r.status = 'running'
		    AND la.status IN ('running', 'canceling') AND la.lease_until IS NOT NULL`,
		req.tenantID.String(), groupID.String()).Scan(&nearest); err != nil {
		nearest = 0
	}
	wait := time.Duration(0)
	if nearest > 0 {
		wait = sqliteTime(nearest).Sub(sqliteTime(sqliteNowMicros()))
	}
	if wait < DefaultRetryAfter {
		wait = DefaultRetryAfter
	}
	return &CapacityError{
		Reason:     CapacityGroupMemory,
		Resource:   capacityResource(CapacityGroupMemory),
		TenantID:   req.tenantID,
		SessionID:  req.sessionID,
		GroupID:    groupID,
		Active:     active,
		RetryAfter: wait,
		LimitBytes: limit,
		UsedBytes:  used,
	}
}

func (s *SQLiteStore) AdmitRun(ctx context.Context, req admitWrite) (Admission, error) {
	var out Admission
	err := s.inTx(ctx, req.tenantID, func(tx storage.Tx) error {
		now := sqliteNowMicros()
		current, err := sqlitePlacementBySession(tx, ctx, req.tenantID, req.sessionID)
		if errors.Is(err, storage.ErrNotFound) {
			return &Conflict{Reason: ReasonPlacementNotFound, TenantID: req.tenantID, SessionID: req.sessionID}
		}
		if err != nil {
			return fmt.Errorf("placement: lock placement for admission: %w", err)
		}
		if req.groupID != nil && *req.groupID != current.GroupID {
			return &Conflict{
				Reason: ReasonAlreadyPlaced, TenantID: req.tenantID, SessionID: req.sessionID,
				GroupID: current.GroupID,
				Detail:  "run admission names a group other than the session's placement",
			}
		}
		group, err := sqliteGroupByID(tx, ctx, req.tenantID, current.GroupID)
		if errors.Is(err, storage.ErrNotFound) {
			return &Conflict{Reason: ReasonGroupUnavailable, TenantID: req.tenantID,
				SessionID: req.sessionID, GroupID: current.GroupID}
		}
		if err != nil {
			return fmt.Errorf("placement: read admission group: %w", err)
		}
		if group.Status == StatusRetired {
			return &Conflict{Reason: ReasonGroupUnavailable, TenantID: req.tenantID,
				SessionID: req.sessionID, GroupID: group.GroupID}
		}
		if group.Status == StatusDraining {
			return &Conflict{Reason: ReasonGroupDraining, TenantID: req.tenantID,
				SessionID: req.sessionID, GroupID: group.GroupID,
				Detail: "group is draining and takes no new runs"}
		}

		// A row may already exist for the session. "Already active" alone is not
		// the admission fact: the row's group_id is. A pending row written by the
		// kernel's edge wake has a NULL group_id and must not bypass every group
		// slot; a queued row is waiting, not active.
		var (
			selfRunID  string
			selfStatus string
			selfGroup  uuid.UUID
			selfHasRun bool
		)
		err = tx.QueryRow(ctx,
			`SELECT r.run_id, r.status, COALESCE(r.group_id, '')
			   FROM sessions s
			   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
			  WHERE s.tenant_id = ?1 AND s.session_id = ?2`,
			req.tenantID.String(), req.sessionID.String()).
			Scan(&selfRunID, &selfStatus, &sqliteRawUUID{target: &selfGroup})
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("placement: read self run: %w", err)
		}
		selfHasRun = err == nil
		selfActive := selfHasRun && runActive(selfStatus)
		selfQueued := selfHasRun && selfStatus == RunStatusQueued
		selfAdmitted := selfActive && selfGroup == group.GroupID
		wasActive, wasQueued := selfActive, selfQueued
		if selfActive && !selfAdmitted && selfStatus == RunStatusRunning {
			return &Conflict{
				Reason: ReasonAlreadyPlaced, TenantID: req.tenantID, SessionID: req.sessionID,
				GroupID: selfGroup, Detail: "the session is already running in another group",
			}
		}

		if selfQueued && selfGroup != group.GroupID {
			// The placement moved while the run waited: the queued row follows
			// the placement and joins the target group's queue at its tail. The
			// estimate is resolved for the target group, so a bounded target
			// without one is the same typed refusal as a new admission.
			if group.MemoryLimitBytes > 0 && (!req.memoryKnown || req.memoryEstimate <= 0) {
				return &UnsupportedError{
					Reason: ReasonMemoryEstimateUnavailable, TenantID: req.tenantID,
					SessionID: req.sessionID, GroupID: group.GroupID,
					Detail: "the target group defines a memory budget but no memory estimate is configured",
				}
			}
			seq, err := sqliteNextQueueSeqTx(ctx, tx, req.tenantID)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`UPDATE runs
				    SET group_id = ?3, queue_seq = ?4, memory_bytes = ?5, updated_at = ?6
				  WHERE tenant_id = ?1 AND run_id = ?2 AND status = 'queued'`,
				req.tenantID.String(), selfRunID, group.GroupID.String(),
				seq, req.memoryEstimate, now); err != nil {
				return fmt.Errorf("placement: re-home queued run: %w", err)
			}
			selfGroup = group.GroupID
		}

		// Count first: only a group with a free slot can receive a promoted head.
		// A full target group sends this admission to the queue directly; the
		// settlement/release/sweeper triggers still promote other groups.
		activeGroup, activeTenant, usedMemory, err := sqliteActiveCountsTx(ctx, tx, req.tenantID, group.GroupID, now)
		if err != nil {
			return err
		}
		if group.MaxConcurrentRuns == 0 || activeGroup < group.MaxConcurrentRuns {
			// FIFO fairness: a queued head is offered the free slot before a new
			// admission can take it. Promotion is the same guarded transition
			// ReleaseRun uses, under this same transaction, so it is safe and
			// idempotent here.
			if _, err := s.sqlitePromoteQueuedTx(ctx, tx, req.tenantID, req.tenantLimit); err != nil {
				return err
			}
			// Promotion may have promoted this session's own queued row. Re-read
			// the head row so the admission decision is made against live status.
			err := tx.QueryRow(ctx,
				`SELECT r.run_id, r.status, COALESCE(r.group_id, '')
				   FROM sessions s
				   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
				  WHERE s.tenant_id = ?1 AND s.session_id = ?2`,
				req.tenantID.String(), req.sessionID.String()).Scan(&selfRunID, &selfStatus, &sqliteRawUUID{target: &selfGroup})
			if err != nil && !errors.Is(err, storage.ErrNotFound) {
				return fmt.Errorf("placement: re-read self run: %w", err)
			}
			selfHasRun = err == nil
			selfActive = selfHasRun && runActive(selfStatus)
			selfQueued = selfHasRun && selfStatus == RunStatusQueued
			selfAdmitted = selfActive && selfGroup == group.GroupID
			activeGroup, activeTenant, usedMemory, err = sqliteActiveCountsTx(ctx, tx, req.tenantID, group.GroupID, now)
			if err != nil {
				return err
			}
		}
		newAdmission := !selfActive && !selfQueued && !selfAdmitted
		if !selfAdmitted && !selfQueued {
			// The tenant quota is a hard refusal, never a queue bypass. A queued
			// row already has its place and is not re-charged.
			if !selfActive && req.tenantLimit > 0 && activeTenant >= req.tenantLimit {
				return sqliteCapacityErrorTx(ctx, tx, req, group.GroupID, CapacityTenant,
					req.tenantLimit, activeTenant, false)
			}
			// Memory is a hard ceiling too. An unknown estimate is a typed
			// unsupported failure, not a zero.
			if group.MemoryLimitBytes > 0 {
				if !req.memoryKnown || req.memoryEstimate <= 0 {
					return &UnsupportedError{
						Reason: ReasonMemoryEstimateUnavailable, TenantID: req.tenantID,
						SessionID: req.sessionID, GroupID: group.GroupID,
						Detail: "the group defines a memory budget but no memory estimate is configured",
					}
				}
				if usedMemory+req.memoryEstimate > group.MemoryLimitBytes {
					return sqliteMemoryErrorTx(ctx, tx, req, group.GroupID, usedMemory, activeGroup)
				}
			}
			// A new run queues when the group is full, and also when a queued head
			// remains after the promotion pass: the head keeps its place, so a
			// smaller newcomer must not slip past it.
			headWaiting := false
			if newAdmission {
				if headWaiting, err = sqliteGroupHasQueuedTx(ctx, tx, req.tenantID, group.GroupID); err != nil {
					return err
				}
			}
			if (group.MaxConcurrentRuns > 0 && activeGroup >= group.MaxConcurrentRuns) || headWaiting {
				// The queued row is the durable FIFO entry. An existing queued row
				// keeps its queue_seq, so a repeated input does not jump the line.
				if err := sqliteAdmitRunRowTx(ctx, tx, req.tenantID, req.sessionID, group.GroupID,
					true, req.memoryEstimate, now); err != nil {
					return err
				}
				var position int
				if err := tx.QueryRow(ctx, sqliteQueuePositionQuery,
					req.tenantID.String(), group.GroupID.String(), req.sessionID.String()).
					Scan(&position); err != nil {
					return fmt.Errorf("placement: read queue position: %w", err)
				}
				eta, err := sqliteQueueETATx(ctx, tx, req.tenantID, group.GroupID, position, group.MaxConcurrentRuns)
				if err != nil {
					return err
				}
				out = Admission{
					TenantID:      req.tenantID,
					SessionID:     req.sessionID,
					GroupID:       group.GroupID,
					ActiveGroup:   activeGroup,
					LimitGroup:    group.MaxConcurrentRuns,
					ActiveTenant:  activeTenant,
					LimitTenant:   req.tenantLimit,
					Created:       !wasActive && !wasQueued,
					Queued:        true,
					QueuePosition: position,
					ETA:           eta,
					MemoryBytes:   req.memoryEstimate,
				}
				return nil
			}
		}

		if !selfQueued {
			if err := sqliteAdmitRunRowTx(ctx, tx, req.tenantID, req.sessionID, group.GroupID,
				false, req.memoryEstimate, now); err != nil {
				return err
			}
		}
		var finalStatus string
		if err := tx.QueryRow(ctx,
			`SELECT r.status FROM sessions s
			   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
			  WHERE s.tenant_id = ?1 AND s.session_id = ?2`,
			req.tenantID.String(), req.sessionID.String()).Scan(&finalStatus); err != nil {
			return fmt.Errorf("placement: read admitted run: %w", err)
		}
		activeGroup, activeTenant, _, err = sqliteActiveCountsTx(ctx, tx, req.tenantID, group.GroupID, now)
		if err != nil {
			return err
		}
		if finalStatus == RunStatusQueued {
			position := 0
			if err := tx.QueryRow(ctx, sqliteQueuePositionQuery,
				req.tenantID.String(), group.GroupID.String(), req.sessionID.String()).
				Scan(&position); err != nil {
				return fmt.Errorf("placement: read queue position: %w", err)
			}
			eta, err := sqliteQueueETATx(ctx, tx, req.tenantID, group.GroupID, position, group.MaxConcurrentRuns)
			if err != nil {
				return err
			}
			out = Admission{
				TenantID:      req.tenantID,
				SessionID:     req.sessionID,
				GroupID:       group.GroupID,
				ActiveGroup:   activeGroup,
				LimitGroup:    group.MaxConcurrentRuns,
				ActiveTenant:  activeTenant,
				LimitTenant:   req.tenantLimit,
				Created:       !wasActive && !wasQueued,
				Queued:        true,
				QueuePosition: position,
				ETA:           eta,
				MemoryBytes:   req.memoryEstimate,
			}
			return nil
		}
		out = Admission{
			TenantID:      req.tenantID,
			SessionID:     req.sessionID,
			GroupID:       group.GroupID,
			ActiveGroup:   activeGroup,
			LimitGroup:    group.MaxConcurrentRuns,
			ActiveTenant:  activeTenant,
			LimitTenant:   req.tenantLimit,
			AlreadyActive: wasActive,
			Created:       !wasActive && !wasQueued,
			MemoryBytes:   req.memoryEstimate,
		}
		return nil
	})
	if err != nil {
		return Admission{}, err
	}
	return out, nil
}

// sqliteRawUUID scans a nullable/empty TEXT UUID into a *uuid.UUID, mapping
// ” to uuid.Nil. It keeps the COALESCE(group_id, ”) read from needing a
// second nullable type at every call site.
type sqliteRawUUID struct {
	target *uuid.UUID
}

func (s *sqliteRawUUID) Scan(src any) error {
	switch value := src.(type) {
	case nil:
		*s.target = uuid.Nil
		return nil
	case string:
		if value == "" {
			*s.target = uuid.Nil
			return nil
		}
		parsed, err := uuid.Parse(value)
		if err != nil {
			return err
		}
		*s.target = parsed
		return nil
	default:
		return fmt.Errorf("placement: unsupported UUID column type %T", src)
	}
}

// sqlitePromoteQueuedTx promotes FIFO queue heads for one tenant while
// capacity permits. The caller holds the tenant transaction (BEGIN IMMEDIATE),
// so no other writer can change the counts mid-sweep. The write is guarded by
// status='queued': a row is promoted exactly once even if two paths reach it.
//
// A head that does not fit the group's memory budget (or whose estimate is
// unknown) stops that group's promotion (head-of-line): letting a later entry
// jump the queue would silently break FIFO.
func (s *SQLiteStore) sqlitePromoteQueuedTx(ctx context.Context, tx storage.Tx, tenantID uuid.UUID, tenantLimit int) ([]Promotion, error) {
	if tenantLimit < 0 {
		return nil, nil
	}
	now := sqliteNowMicros()
	var queued bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM runs WHERE tenant_id = ?1 AND status = 'queued' AND queue_reason = 'placement')`,
		tenantID.String()).Scan(&queued); err != nil {
		return nil, fmt.Errorf("placement: probe queued runs: %w", err)
	}
	if !queued {
		return nil, nil
	}
	rows, err := tx.Query(ctx,
		`SELECT group_id, max_concurrent_runs, memory_limit_bytes
		   FROM groups
		  WHERE tenant_id = ?1 AND status = 'active'
		  ORDER BY name`, tenantID.String())
	if err != nil {
		return nil, fmt.Errorf("placement: list promotable groups: %w", err)
	}
	type promotableGroup struct {
		groupID uuid.UUID
		maxRuns int
		memory  int64
	}
	var groups []promotableGroup
	for rows.Next() {
		var (
			group promotableGroup
			rawID string
		)
		if err := rows.Scan(&rawID, &group.maxRuns, &group.memory); err != nil {
			rows.Close()
			return nil, fmt.Errorf("placement: scan promotable group: %w", err)
		}
		group.groupID, err = uuid.Parse(rawID)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("placement: scan promotable group: %w", err)
		}
		groups = append(groups, group)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("placement: list promotable groups: %w", err)
	}
	if len(groups) == 0 {
		return nil, nil
	}

	activeSlot := keelstore.ActiveSlotSQL("r.", "?2")
	var activeTenant int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM runs r WHERE r.tenant_id = ?1 AND `+activeSlot,
		tenantID.String(), now).Scan(&activeTenant); err != nil {
		return nil, fmt.Errorf("placement: count tenant runs: %w", err)
	}
	startingActive := activeTenant
	type groupUsage struct{ active, used int64 }
	usage := make(map[uuid.UUID]groupUsage, len(groups))
	usageRows, err := tx.Query(ctx,
		`SELECT r.group_id, count(*), COALESCE(sum(r.memory_bytes), 0)
		   FROM runs r
		  WHERE r.tenant_id = ?1 AND `+activeSlot+` AND r.group_id IS NOT NULL
		  GROUP BY r.group_id`, tenantID.String(), now)
	if err != nil {
		return nil, fmt.Errorf("placement: count group runs: %w", err)
	}
	for usageRows.Next() {
		var (
			rawID string
			entry groupUsage
		)
		if err := usageRows.Scan(&rawID, &entry.active, &entry.used); err != nil {
			usageRows.Close()
			return nil, fmt.Errorf("placement: scan group runs: %w", err)
		}
		groupID, err := uuid.Parse(rawID)
		if err != nil {
			usageRows.Close()
			return nil, fmt.Errorf("placement: scan group runs: %w", err)
		}
		usage[groupID] = entry
	}
	usageRows.Close()
	if err := usageRows.Err(); err != nil {
		return nil, fmt.Errorf("placement: count group runs: %w", err)
	}

	promoted := make([]Promotion, 0)
	for _, group := range groups {
		entry := usage[group.groupID]
		for {
			if group.maxRuns > 0 && entry.active >= int64(group.maxRuns) {
				break
			}
			if tenantLimit > 0 {
				// Re-read the tenant aggregate on every iteration. The write
				// transaction already excludes other placement writers; a kernel
				// wake that committed before this transaction started is visible
				// here and stops the pass at the quota.
				if err := tx.QueryRow(ctx,
					`SELECT count(*) FROM runs r
					  WHERE r.tenant_id = ?1 AND `+activeSlot,
					tenantID.String(), now).Scan(&activeTenant); err != nil {
					return nil, fmt.Errorf("placement: re-count tenant runs: %w", err)
				}
				if activeTenant >= tenantLimit {
					break
				}
			}
			var (
				rawRun, rawSession string
				memory             int64
			)
			err := tx.QueryRow(ctx,
				`SELECT r.run_id, r.session_id, r.memory_bytes
				   FROM runs r
				   JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
				                  AND s.head_run_id = r.run_id
				   JOIN session_placement p ON p.tenant_id = r.tenant_id AND p.session_id = r.session_id
				                           AND p.group_id = ?2
				  WHERE r.tenant_id = ?1
				    AND r.status = 'queued' AND r.queue_reason = 'placement'
				  ORDER BY r.queue_seq
				  LIMIT 1`, tenantID.String(), group.groupID.String()).
				Scan(&rawRun, &rawSession, &memory)
			if errors.Is(err, storage.ErrNotFound) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("placement: read queue head: %w", err)
			}
			sessionID, err := uuid.Parse(rawSession)
			if err != nil {
				return nil, fmt.Errorf("placement: read queue head: %w", err)
			}
			runID, err := uuid.Parse(rawRun)
			if err != nil {
				return nil, fmt.Errorf("placement: read queue head: %w", err)
			}
			if group.memory > 0 {
				if memory <= 0 || entry.used+memory > group.memory {
					break
				}
			}
			// The guarded UPDATE re-checks the quota and head/queue state in the
			// same statement, so promotion/stop cannot both win.
			activeSlotNow := keelstore.ActiveSlotSQL("r.", "?4")
			tag, err := tx.Exec(ctx,
				`UPDATE runs SET status = 'pending', queue_reason = NULL,
				        queue_block_reason = NULL, group_id = ?5, updated_at = ?4
				  WHERE tenant_id = ?1 AND run_id = ?2
				    AND status = 'queued' AND queue_reason = 'placement'
				    AND EXISTS (SELECT 1 FROM sessions s
				                 WHERE s.tenant_id = runs.tenant_id AND s.session_id = runs.session_id
				                   AND s.head_run_id = runs.run_id)
				    AND EXISTS (SELECT 1 FROM session_placement p
				                 WHERE p.tenant_id = runs.tenant_id AND p.session_id = runs.session_id
				                   AND p.group_id = ?5)
				    AND (?3 = 0 OR (SELECT count(*) FROM runs r
				                     WHERE r.tenant_id = ?1 AND `+activeSlotNow+`) < ?3)`,
				tenantID.String(), runID.String(), tenantLimit, now, group.groupID.String())
			if err != nil {
				return nil, fmt.Errorf("placement: promote queued run: %w", err)
			}
			if tag.RowsAffected() == 0 {
				var status string
				err := tx.QueryRow(ctx,
					`SELECT status FROM runs WHERE tenant_id = ?1 AND run_id = ?2`,
					tenantID.String(), runID.String()).Scan(&status)
				if errors.Is(err, storage.ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, fmt.Errorf("placement: re-read queue head: %w", err)
				}
				if status == RunStatusQueued {
					break
				}
				continue
			}
			entry.active++
			entry.used += memory
			activeTenant++
			promoted = append(promoted, Promotion{
				TenantID: tenantID, GroupID: group.groupID, SessionID: sessionID,
			})
		}
	}
	if tenantLimit > 0 {
		var active int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM runs r
			  WHERE r.tenant_id = ?1 AND `+activeSlot,
			tenantID.String(), now).Scan(&active); err != nil {
			return nil, fmt.Errorf("placement: verify tenant runs: %w", err)
		}
		if active > tenantLimit && active > startingActive {
			return nil, errPromotionContention
		}
	}
	return promoted, nil
}

// QueueState reads one session's durable queue entry.
func (s *SQLiteStore) QueueState(ctx context.Context, tenantID, sessionID uuid.UUID) (QueueState, error) {
	state := QueueState{TenantID: tenantID, SessionID: sessionID}
	err := s.read(ctx, tenantID, func(_ storage.Queryer, r storage.RowQueryer) error {
		var (
			status  string
			groupID uuid.UUID
			rawGrp  string
		)
		err := r.QueryRow(ctx,
			`SELECT r.status, COALESCE(r.group_id, '')
			   FROM sessions s
			   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
			  WHERE s.tenant_id = ?1 AND s.session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&status, &rawGrp)
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if rawGrp != "" {
			groupID, err = uuid.Parse(rawGrp)
			if err != nil {
				return err
			}
		}
		if status != RunStatusQueued || groupID == uuid.Nil {
			return nil
		}
		group, err := sqliteGroupByID(r, ctx, tenantID, groupID)
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		var position int
		if err := r.QueryRow(ctx, sqliteQueuePositionQuery,
			tenantID.String(), groupID.String(), sessionID.String()).Scan(&position); err != nil {
			return err
		}
		if position == 0 {
			// The row was promoted between the status read and the position read:
			// report it as admitted instead of a stale position 0.
			return nil
		}
		var active int
		if err := r.QueryRow(ctx,
			`SELECT count(*) FROM runs r
			  WHERE r.tenant_id = ?1 AND r.group_id = ?2 AND `+keelstore.ActiveSlotSQL("r.", "?3"),
			tenantID.String(), groupID.String(), sqliteNowMicros()).Scan(&active); err != nil {
			return err
		}
		avg, samples, basis, err := sqliteAverageDurationQuery(ctx, r, tenantID, groupID)
		if err != nil {
			return err
		}
		var eta QueueETA
		if samples > 0 && avg > 0 {
			eta = QueueETA{Known: true, Wait: etcWait(position, group.MaxConcurrentRuns, avg),
				Samples: samples, Basis: basis}
		}
		state = QueueState{
			TenantID: tenantID, SessionID: sessionID, GroupID: groupID,
			Queued: true, Position: position, Limit: group.MaxConcurrentRuns,
			Active: active, ETA: eta,
		}
		return nil
	})
	if err != nil {
		return QueueState{}, fmt.Errorf("placement: read queue state: %w", err)
	}
	return state, nil
}

// sqliteAverageDurationQuery is the non-transactional twin of
// sqliteAverageDurationTx for the QueueState read path.
func sqliteAverageDurationQuery(ctx context.Context, r storage.RowQueryer, tenantID, groupID uuid.UUID) (time.Duration, int, string, error) {
	var (
		avg     sql.NullFloat64
		samples int
	)
	if err := r.QueryRow(ctx,
		`SELECT avg(duration_ms), count(*) FROM (
		   SELECT duration_ms FROM run_duration_samples
		    WHERE tenant_id = ?1 AND group_id = ?2
		    ORDER BY observed_at DESC, sample_id DESC
		    LIMIT ?3
		 ) recent`, tenantID.String(), groupID.String(), ETASampleWindow).Scan(&avg, &samples); err != nil {
		return 0, 0, "", fmt.Errorf("placement: read group duration samples: %w", err)
	}
	if samples > 0 && avg.Valid {
		return time.Duration(avg.Float64 * float64(time.Millisecond)), samples, "group", nil
	}
	if err := r.QueryRow(ctx,
		`SELECT avg(duration_ms), count(*) FROM (
		   SELECT duration_ms FROM run_duration_samples
		    WHERE tenant_id = ?1
		    ORDER BY observed_at DESC, sample_id DESC
		    LIMIT ?2
		 ) recent`, tenantID.String(), ETASampleWindow).Scan(&avg, &samples); err != nil {
		return 0, 0, "", fmt.Errorf("placement: read tenant duration samples: %w", err)
	}
	if samples > 0 && avg.Valid {
		return time.Duration(avg.Float64 * float64(time.Millisecond)), samples, "tenant", nil
	}
	return 0, 0, "", nil
}

func (s *SQLiteStore) ReleaseRun(ctx context.Context, tenantID, sessionID uuid.UUID, tenantLimit int) error {
	return s.inTx(ctx, tenantID, func(tx storage.Tx) error {
		// Only an unstarted head reservation with no unread input is dropped;
		// the store helper normalizes the now-terminal head so a queued
		// successor is promoted (or head cleared) in this transaction.
		if _, err := keelstore.ReleasePlacementHeadRunTx(ctx, tx, true, tenantID, sessionID,
			time.UnixMicro(sqliteNowMicros()).UTC()); err != nil {
			return fmt.Errorf("placement: release run: %w", err)
		}
		// The slot may have freed: promote in the same transaction so a release
		// cannot leave the queue waiting for the next sweep.
		if _, err := s.sqlitePromoteQueuedTx(ctx, tx, tenantID, tenantLimit); err != nil {
			return err
		}
		return nil
	})
}

func (s *SQLiteStore) PromoteQueued(ctx context.Context, tenantID uuid.UUID, tenantLimit int) ([]Promotion, error) {
	if tenantLimit < 0 {
		return nil, nil
	}
	var promoted []Promotion
	err := s.inTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		promoted, err = s.sqlitePromoteQueuedTx(ctx, tx, tenantID, tenantLimit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return promoted, nil
}

func (s *SQLiteStore) ObserveRunDuration(ctx context.Context, tenantID, groupID uuid.UUID, duration time.Duration) error {
	if duration <= 0 {
		return nil
	}
	ms := duration.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return s.inTx(ctx, tenantID, func(tx storage.Tx) error {
		now := sqliteNowMicros()
		if _, err := tx.Exec(ctx,
			`INSERT INTO run_duration_samples (tenant_id, group_id, duration_ms, observed_at)
			 VALUES (?1, ?2, ?3, ?4)`, tenantID.String(), groupID.String(), ms, now); err != nil {
			return fmt.Errorf("placement: record run duration: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM run_duration_samples
			  WHERE tenant_id = ?1 AND group_id = ?2
			    AND sample_id NOT IN (
			        SELECT sample_id FROM run_duration_samples
			         WHERE tenant_id = ?1 AND group_id = ?2
			         ORDER BY observed_at DESC, sample_id DESC
			         LIMIT ?3)`,
			tenantID.String(), groupID.String(), ETASampleRetention); err != nil {
			return fmt.Errorf("placement: prune run durations: %w", err)
		}
		return nil
	})
}

func (s *SQLiteStore) GroupUsage(ctx context.Context, tenantID uuid.UUID) (map[uuid.UUID]GroupUsage, error) {
	usage := map[uuid.UUID]GroupUsage{}
	err := s.read(ctx, tenantID, func(q storage.Queryer, _ storage.RowQueryer) error {
		rows, err := q.Query(ctx,
			`SELECT r.group_id, count(*), COALESCE(sum(r.memory_bytes), 0)
			   FROM runs r
			  WHERE r.tenant_id = ?1 AND r.group_id IS NOT NULL
			    AND `+keelstore.ActiveSlotSQL("r.", "?2")+`
			  GROUP BY r.group_id`, tenantID.String(), sqliteNowMicros())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rawID string
				entry GroupUsage
			)
			if err := rows.Scan(&rawID, &entry.Runs, &entry.MemoryBytes); err != nil {
				return err
			}
			groupID, err := uuid.Parse(rawID)
			if err != nil {
				return err
			}
			usage[groupID] = entry
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("placement: group usage: %w", err)
	}
	return usage, nil
}

func (s *SQLiteStore) QueuedTenants(ctx context.Context) ([]uuid.UUID, error) {
	if s.tenants == nil {
		return nil, fmt.Errorf("placement: SQLite store is not wired: %w", storage.ErrUnsupported)
	}
	tenantIDs, err := s.tenants.ListInitializedTenantIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("placement: list initialized tenants: %w", err)
	}
	var tenants []uuid.UUID
	for _, tenantID := range tenantIDs {
		var queued bool
		err := s.tenants.TenantQuery(ctx, tenantID, func(_ storage.Queryer, r storage.RowQueryer) error {
			return r.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM runs
				  WHERE tenant_id = ?1 AND status = 'queued' AND queue_reason = 'placement')`,
				tenantID.String()).Scan(&queued)
		})
		if err != nil {
			return nil, fmt.Errorf("placement: probe queued tenant %s: %w", tenantID, err)
		}
		if queued {
			tenants = append(tenants, tenantID)
		}
	}
	sort.Slice(tenants, func(i, j int) bool { return tenants[i].String() < tenants[j].String() })
	return tenants, nil
}

// --- plumbing -------------------------------------------------------------

// inTx runs fn in one tenant write transaction, retrying only transient
// concurrency failures (SQLite busy/locked). Typed conflicts and capacity
// refusals are decisions, not transient errors: they return immediately.
func (s *SQLiteStore) inTx(ctx context.Context, tenantID uuid.UUID, fn func(storage.Tx) error) error {
	if s.tenants == nil {
		return fmt.Errorf("placement: SQLite store is not wired: %w", storage.ErrUnsupported)
	}
	attempts := s.txRetries
	if attempts <= 0 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		err := s.tenants.TenantTransaction(ctx, tenantID, fn)
		if err == nil {
			return nil
		}
		lastErr = err
		if !isTransientTx(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(10+attempt*25) * time.Millisecond):
		}
	}
	return lastErr
}

func (s *SQLiteStore) read(ctx context.Context, tenantID uuid.UUID, fn func(storage.Queryer, storage.RowQueryer) error) error {
	if s.tenants == nil {
		return fmt.Errorf("placement: SQLite store is not wired: %w", storage.ErrUnsupported)
	}
	return s.tenants.TenantQuery(ctx, tenantID, fn)
}
