// Package wiring assembles the placement admission gate for a runtime process.
//
// It is the one place the production edge gets its gate: the placement store,
// the strategy, the tenant run-quota resolver and the kernel edge committer are
// bound together here, so `cmd/runtime` and `cmd/keel serve` cannot drift into
// two different admission semantics. Tests build the same Runtime over a test
// database, which is why the HTTP end-to-end covers the shipped wiring rather
// than a parallel test-only path.
package wiring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// Config wires one runtime's placement gate.
type Config struct {
	// Store is the process store (required): placement takes its control-database
	// contract handle (ControlDB) and the gate reads the session owner through
	// the same tenant boundary.
	Store *store.Store
	// Kernel is the edge committer the gate decorates (required).
	Kernel kernel.Committer
	// Quota resolves the tenant run-concurrency limit; nil means unlimited. It
	// is the same quota document the kernel used, so the durable gate and the
	// configuration speak one vocabulary.
	Quota *quota.Limits
	// WorkerID names this runtime in a placement it creates (required).
	WorkerID string
	// Strategy is the default placement policy (pack when empty).
	Strategy placement.Strategy
	// PinGroupID is the configured pin target (pin strategy only).
	PinGroupID *uuid.UUID
	// DefaultMaxConcurrentRuns / DefaultMemoryLimitBytes configure groups the
	// automatic strategies create on demand. Zero means unlimited.
	DefaultMaxConcurrentRuns int
	DefaultMemoryLimitBytes  int64
	// MemoryEstimator is the ONLY source of a session's memory estimate. A
	// memory-bounded pack group without one fails with a typed
	// *placement.UnsupportedError (FromEnv additionally refuses to boot when the
	// default group is memory-bounded and no estimator is wired).
	MemoryEstimator placement.MemoryEstimator
	// LeaseTTL bounds the placement lease; zero uses the placement default.
	LeaseTTL time.Duration
	// QueueInterval is the crash-recovery sweep interval. Zero uses
	// DefaultQueueInterval.
	QueueInterval time.Duration
	Logger        *slog.Logger
}

// DefaultQueueInterval is how often the recovery sweep promotes queued runs
// that no in-process settlement will wake (a crash between a run's settle and
// its promotion, or a queue inherited from a previous process).
const DefaultQueueInterval = 5 * time.Second

// DefaultRunMemoryEstimateBytes is the production per-run admission memory
// estimate when the application does not provide a more precise estimator. It
// is an explicit, operator-visible constant (not a magic zero) so a
// memory-bounded group can schedule durable input Runs; deployments that need
// tighter accounting inject Config.MemoryEstimator instead.
const DefaultRunMemoryEstimateBytes int64 = 1 << 20

// StaticMemoryEstimator returns a placement MemoryEstimator that always
// resolves bytes. Zero/non-positive bytes returns nil (unknown/fail-closed).
func StaticMemoryEstimator(bytes int64) placement.MemoryEstimator {
	if bytes <= 0 {
		return nil
	}
	return func(context.Context, uuid.UUID, uuid.UUID) (int64, error) {
		return bytes, nil
	}
}

// Runtime is the wired placement surface.
type Runtime struct {
	// Gate prepares placement facts and is the worker's settlement observer (a
	// settled attempt promotes the queue). Claim-time admission is the sole
	// reservation point; no pre-input committer wrapper exists.
	Gate *placement.Gate
	// Service exposes the placement policy for diagnostics and tests.
	Service *placement.Service
	// Edge is the raw kernel committer for native input. It is not wrapped by
	// placement: the kernel commit creates the Run and its triggering input in
	// one transaction, and claim admission reserves the placement slot.
	Edge kernel.Committer
	// QueueInterval is the recovery sweep interval.
	QueueInterval time.Duration
}

// New validates the config and builds the gate.
func New(cfg Config) (*Runtime, error) {
	if cfg.Store == nil {
		return nil, errors.New("placement wiring: store is required")
	}
	if cfg.Kernel == nil {
		return nil, errors.New("placement wiring: kernel committer is required")
	}
	if strings.TrimSpace(cfg.WorkerID) == "" {
		return nil, errors.New("placement wiring: worker id is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	// Pin never guesses a group: a deployment that selects it without naming one
	// would refuse every first run with a 409, so fail the boot instead.
	if cfg.Strategy == placement.Pin && cfg.PinGroupID == nil {
		return nil, errors.New("placement wiring: the pin strategy requires a group id")
	}
	var tenantLimit func(context.Context, uuid.UUID) (int, error)
	if cfg.Quota != nil {
		limits := cfg.Quota
		tenantLimit = func(ctx context.Context, tenantID uuid.UUID) (int, error) {
			quota, err := limits.Quota(ctx, tenantID)
			if err != nil {
				// Fail closed: a quota that cannot be resolved must not admit.
				return 0, fmt.Errorf("placement wiring: resolve tenant quota: %w", err)
			}
			return quota.RunConcurrency, nil
		}
	}
	// The PostgreSQL path is unchanged: its placement SQL needs advisory locks,
	// SET LOCAL, ::interval and ctid, and the admission accounting needs a
	// durable, cross-process lease authority. A lite (SQLite) project uses the
	// tenant-file implementation instead: one BEGIN IMMEDIATE transaction per
	// operation, the per-file write coordinator as the serialization point, and
	// the same Store contract. Both branches fail closed at boot for a backend
	// missing the capability they actually need. A nil control handle is the
	// historical zero-value Store seam used by the FromEnv unit tests, which
	// build the gate without a database; shipped commands open and gate a real
	// store first.
	control := cfg.Store.ControlDB()
	var placementStore placement.Store
	switch cfg.Store.Backend() {
	case store.BackendSQLite:
		if err := cfg.Store.RequireSQLiteTenantAccess(); err != nil {
			return nil, fmt.Errorf("placement wiring: %w", err)
		}
		if control != nil {
			if err := control.Capabilities().Require(storage.Capabilities{
				Durable: true, Migrations: true,
			}); err != nil {
				return nil, fmt.Errorf("placement wiring: %w", err)
			}
		}
		placementStore = placement.NewSQLiteStore(cfg.Store)
	default:
		if control != nil {
			if err := control.Capabilities().Require(storage.Capabilities{
				Durable: true, CrossProcessLeases: true,
			}); err != nil {
				return nil, fmt.Errorf("placement wiring: %w", err)
			}
		}
		placementStore = placement.NewPGStore(control)
	}
	service, err := placement.New(placement.Options{
		Store:                    placementStore,
		Strategy:                 cfg.Strategy,
		PinGroupID:               cfg.PinGroupID,
		DefaultMaxConcurrentRuns: cfg.DefaultMaxConcurrentRuns,
		DefaultMemoryLimitBytes:  cfg.DefaultMemoryLimitBytes,
		MemoryEstimator:          cfg.MemoryEstimator,
		TenantRunLimit:           tenantLimit,
	})
	if err != nil {
		return nil, err
	}
	// Claim-time admission persists the estimate on the Run row for a
	// memory-bounded group; the kernel store must use the same estimator the
	// placement Service resolves with (one source, no drift).
	if cfg.MemoryEstimator != nil {
		if setter, ok := cfg.Kernel.(interface {
			SetPlacementMemoryEstimator(func(context.Context, uuid.UUID, uuid.UUID) (int64, error))
		}); ok {
			estimate := cfg.MemoryEstimator
			setter.SetPlacementMemoryEstimator(func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
				return estimate(ctx, tenantID, sessionID)
			})
		}
	}
	gate, err := placement.NewGate(placement.GateOptions{
		Service:      service,
		WorkerID:     cfg.WorkerID,
		Strategy:     cfg.Strategy,
		TTL:          cfg.LeaseTTL,
		SessionState: sessionState(cfg.Store),
		Logger:       cfg.Logger,
	})
	if err != nil {
		return nil, err
	}
	queueInterval := cfg.QueueInterval
	if queueInterval <= 0 {
		queueInterval = DefaultQueueInterval
	}
	return &Runtime{Gate: gate, Service: service, Edge: cfg.Kernel, QueueInterval: queueInterval}, nil
}

// sessionState is the gate's session check over the store's tenant boundary.
// It is deliberately a function: the placement package must not import the
// store, and an external session must never get a placement or run row.
//
// SQLite has no control-database sessions table (each tenant owns its file),
// so the check reads the tenant file directly through the same tenant
// boundary. PostgreSQL keeps SessionOwner's operator read unchanged.
func sessionState(st *store.Store) placement.SessionStateFunc {
	if st.Backend() == store.BackendSQLite {
		return func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, bool, error) {
			var owner string
			err := st.TenantQuery(ctx, tenantID, func(_ storage.Queryer, r storage.RowQueryer) error {
				return r.QueryRow(ctx,
					`SELECT COALESCE(state_owner, 'keel') FROM sessions
					  WHERE tenant_id = ?1 AND session_id = ?2`,
					tenantID.String(), sessionID.String()).Scan(&owner)
			})
			if errors.Is(err, storage.ErrNotFound) {
				return false, false, nil
			}
			if err != nil {
				return false, false, err
			}
			return true, owner == store.StateOwnerExternal, nil
		}
	}
	return func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, bool, error) {
		owner, exists, err := st.SessionOwner(ctx, tenantID, sessionID)
		if err != nil {
			return false, false, err
		}
		return exists, exists && owner == store.StateOwnerExternal, nil
	}
}
