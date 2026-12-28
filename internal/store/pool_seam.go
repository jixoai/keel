package store

// PostgreSQL pool/cross-process seams that production callers may use without
// reaching a *pgxpool.Pool. Both are PostgreSQL-only and fail typed elsewhere:
//
//   - PoolStats is the read-only stats projection the metrics registry scrapes;
//   - ListenNotifications is the SSE LISTEN loop (the only consumer of the pgx
//     WaitForNotification call).
//
// Neither returns nor accepts a pgx type, so a caller cannot build a parallel
// store API around the driver. Store.PoolForTest is the remaining pgx-typed
// escape hatch and is only used by tests.

import (
	"context"
	"fmt"
	"regexp"
	"time"
)

// PoolStats is the read-only PostgreSQL pool statistics surface. It mirrors the
// method set of *pgxpool.Stat so the metrics package's own interface is
// satisfied structurally, without this package exposing the driver type.
type PoolStats interface {
	AcquiredConns() int32
	IdleConns() int32
	TotalConns() int32
	MaxConns() int32
	ConstructingConns() int32
	AcquireCount() int64
	EmptyAcquireCount() int64
	CanceledAcquireCount() int64
	NewConnsCount() int64
	MaxLifetimeDestroyCount() int64
	MaxIdleDestroyCount() int64
}

// PoolStats reports a point-in-time snapshot of the PostgreSQL pool, or nil on
// a non-PostgreSQL backend (the metrics registry reports a zero series set).
func (s *Store) PoolStats() PoolStats {
	pool := pgxPool(s.pool)
	if pool == nil {
		return nil
	}
	return pool.Stat()
}

// notifyChannelPattern is the LISTEN channel grammar. The channel is internal
// (a constant at the call site), but a parameter must never be concatenated into
// SQL unchecked.
var notifyChannelPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ListenNotifications opens one PostgreSQL connection, LISTENs on channel and
// calls deliver for every notification payload until ctx is done or the
// connection fails. It is the store-owned replacement for the hub's direct
// Pool().Acquire()/WaitForNotification loop; SQLite declares ListenNotify=false
// and the SSE path uses the liustack cdc/queue watcher instead.
func (s *Store) ListenNotifications(ctx context.Context, channel string, deliver func(payload string)) error {
	if !notifyChannelPattern.MatchString(channel) {
		return fmt.Errorf("store: invalid notification channel %q", channel)
	}
	pool := pgxPool(s.pool)
	if pool == nil {
		return fmt.Errorf("%w: LISTEN requires a PostgreSQL backend", ErrUnsupported)
	}
	timeout := s.acquireTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	acquireCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := pool.Acquire(acquireCtx)
	if err != nil {
		return fmt.Errorf("store: acquire notification connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN "+channel); err != nil {
		return fmt.Errorf("store: LISTEN %s: %w", channel, err)
	}
	for {
		notification, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		if deliver != nil {
			deliver(notification.Payload)
		}
	}
}
