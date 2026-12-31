// Durable notifications: the row behind the `notify` aggregate tool (change
// keel-harness-v2, requirement "通知与审批是持久事实").
//
// internal/notify owns the notification vocabulary, the three-state truth table
// and the token/push state machine; this file owns the SQL for both backends.
// The package's SQLiteStore is a thin adapter over these methods, so notify
// never holds a PostgreSQL pool and the same code runs on PostgreSQL and on a
// SQLite tenant file.
//
// PostgreSQL keeps the exact previous statements: jsonb consumers/push,
// ON CONFLICT DO NOTHING on the notification key, created_at DESC /
// notification_id DESC listing, the global due selection ordered by deadline
// and the compare-and-set ClaimPush. SQLite stores the same values in the
// tenant file (TEXT UUID/JSON, INTEGER Unix microseconds, tenant v6;
// sqlite_notifications.go); every tenant-scoped query carries tenant_id.
//
// GetNotificationAny and ListDueNotifications are operator reads whose
// PostgreSQL SQL has no tenant predicate (a capability URL supplies only the
// notification id; the sweeper sees every tenant). The SQLite implementation
// scans the catalog's initialized tenant files one at a time, and every
// per-file statement still filters tenant_id.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// NotificationRow is one durable notification.
type NotificationRow struct {
	TenantID       uuid.UUID
	NotificationID uuid.UUID
	SessionID      uuid.UUID
	Title          string
	// Text is the notification body (the body column).
	Text string
	// Status is one of created, delivered, consumed.
	Status    string
	CreatedAt time.Time
	Deadline  time.Time
	// Consumers is the JSON array of durable consumer records. An empty value
	// is stored as 'null', exactly like marshaling a nil consumer slice did.
	Consumers json.RawMessage
	// PushAttemptedAt is the durable "one push was already attempted" mark.
	PushAttemptedAt *time.Time
	// Push is the one recorded push result (JSON object); nil keeps it NULL.
	Push      json.RawMessage
	UpdatedAt time.Time
}

const notificationColumns = `tenant_id, notification_id, session_id, title, body, status,
	created_at, deadline, consumers, push_attempted_at, push, updated_at`

// CreateNotification inserts a row unless the notification id exists. It
// returns the stored row (the existing one on conflict) and whether this call
// inserted it.
func (s *Store) CreateNotification(ctx context.Context, row NotificationRow) (NotificationRow, bool, error) {

	return s.sqlite.createNotification(ctx, row)

}

// GetNotification reads one row of a tenant.
func (s *Store) GetNotification(ctx context.Context, tenantID, notificationID uuid.UUID) (NotificationRow, error) {

	return s.sqlite.getNotification(ctx, tenantID, notificationID)

}

// GetNotificationAny reads one row by id alone. It is the capability-URL path:
// possession of the unguessable token, not a tenant header, is the authority,
// and the row supplies the tenant it belongs to.
func (s *Store) GetNotificationAny(ctx context.Context, notificationID uuid.UUID) (NotificationRow, error) {

	return s.sqlite.getNotificationAny(ctx, notificationID)

}

// ListNotifications returns a tenant's rows, newest first, optionally filtered
// by session. limit is clamped exactly like the previous SQL (0/negative -> 20,
// above 100 -> 100).
func (s *Store) ListNotifications(ctx context.Context, tenantID uuid.UUID, sessionID *uuid.UUID, limit int) ([]NotificationRow, error) {

	return s.sqlite.listNotifications(ctx, tenantID, sessionID, limit)

}

// ListDueNotifications returns notifications whose window passed without a
// push, plus notifications claimed by a process that died before recording the
// result. The read is global in PostgreSQL (every tenant); the SQLite
// implementation merges the initialized tenant files by deadline.
func (s *Store) ListDueNotifications(ctx context.Context, now time.Time, limit int) ([]NotificationRow, error) {

	return s.sqlite.listDueNotifications(ctx, now, limit)

}

// SaveNotification rewrites an existing row.
func (s *Store) SaveNotification(ctx context.Context, row NotificationRow) error {

	return s.sqlite.saveNotification(ctx, row)

}

// ClaimNotificationPush marks the notification's single push attempt
// atomically. A missing, consumed, already-claimed or already-pushed row is
// simply not claimed (false, nil), exactly like the previous UPDATE.
func (s *Store) ClaimNotificationPush(ctx context.Context, tenantID, notificationID uuid.UUID, at time.Time) (bool, error) {

	return s.sqlite.claimNotificationPush(ctx, tenantID, notificationID, at)

}

// notificationJSON normalizes the two JSON columns: PostgreSQL stored "null"
// when a nil consumer slice was marshaled, and NULL for a missing push.
func notificationJSON(row NotificationRow) (consumers, push []byte) {
	consumers = row.Consumers
	if len(consumers) == 0 {
		consumers = []byte("null")
	}
	if len(row.Push) == 0 {
		return consumers, nil
	}
	return consumers, row.Push
}

func scanNotification(row interface{ Scan(dest ...any) error }) (NotificationRow, error) {
	var (
		out       NotificationRow
		consumers []byte
		push      []byte
	)
	if err := row.Scan(&out.TenantID, &out.NotificationID, &out.SessionID, &out.Title,
		&out.Text, &out.Status, &out.CreatedAt, &out.Deadline, &consumers,
		&out.PushAttemptedAt, &push, &out.UpdatedAt); err != nil {
		return NotificationRow{}, err
	}
	out.Consumers = append(json.RawMessage(nil), consumers...)
	out.Push = append(json.RawMessage(nil), push...)
	return out, nil
}

func scanNotificationRows(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}) ([]NotificationRow, error) {
	defer rows.Close()
	out := make([]NotificationRow, 0)
	for rows.Next() {
		row, err := scanNotification(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan notification: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list notifications: %w", err)
	}
	return out, nil
}

func clampNotificationLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}
