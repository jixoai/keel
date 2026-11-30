//go:build sqlite

// Durable notifications on SQLite (tenant schema v6).
//
// Every row lives in the owning tenant's file. UUIDs are TEXT, consumers and
// the optional push record are JSON in TEXT, and every timestamp is INTEGER
// Unix microseconds. The columns, defaults and status set mirror PostgreSQL's
// notifications, so the PostgreSQL SQL in notification.go and this file
// answer the same contract (internal/notify.Store).
//
// GetNotification and ListNotifications resolve exactly one tenant file.
// GetNotificationAny (a capability URL supplies only the notification id) and
// ListDueNotifications (the sweeper sees every tenant) are global in
// PostgreSQL; here they scan the control catalog's initialized tenant files
// one at a time. Each per-file statement still filters tenant_id, and no
// transaction spans files.

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) createNotification(ctx context.Context, row NotificationRow) (NotificationRow, bool, error) {
	consumers, push := notificationJSON(row)
	var created bool
	err := b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO notifications
			   (tenant_id, notification_id, session_id, title, body, status,
			    created_at, deadline, consumers, push_attempted_at, push, updated_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			 ON CONFLICT (tenant_id, notification_id) DO NOTHING`,
			row.TenantID.String(), row.NotificationID.String(), row.SessionID.String(), row.Title,
			row.Text, row.Status, row.CreatedAt.UnixMicro(), row.Deadline.UnixMicro(),
			string(consumers), nullableMicros(row.PushAttemptedAt), nullableText(push),
			row.UpdatedAt.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: create notification: %w", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return NotificationRow{}, false, err
	}
	stored, err := b.getNotification(ctx, row.TenantID, row.NotificationID)
	if err != nil {
		return NotificationRow{}, false, err
	}
	return stored, created, nil
}

func (b *sqliteBackend) getNotification(ctx context.Context, tenantID, notificationID uuid.UUID) (NotificationRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return NotificationRow{}, fmt.Errorf("store: read notification: %w", err)
	}
	defer release()
	row, err := scanSQLiteNotification(db.QueryRow(ctx,
		`SELECT `+notificationColumns+` FROM notifications
		 WHERE tenant_id = $1 AND notification_id = $2`,
		tenantID.String(), notificationID.String()))
	if errors.Is(err, ErrNotFound) {
		return NotificationRow{}, ErrNotFound
	}
	if err != nil {
		return NotificationRow{}, fmt.Errorf("store: read notification: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) getNotificationAny(ctx context.Context, notificationID uuid.UUID) (NotificationRow, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return NotificationRow{}, fmt.Errorf("store: read notification: select tenants: %w", err)
	}
	for _, tenantID := range tenants {
		row, err := b.getNotification(ctx, tenantID, notificationID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return NotificationRow{}, err
		}
		return row, nil
	}
	return NotificationRow{}, ErrNotFound
}

func (b *sqliteBackend) listNotifications(ctx context.Context, tenantID uuid.UUID, sessionID *uuid.UUID, limit int) ([]NotificationRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list notifications: %w", err)
	}
	defer release()
	query := `SELECT ` + notificationColumns + ` FROM notifications WHERE tenant_id = $1`
	args := []any{tenantID.String()}
	if sessionID != nil {
		query += ` AND session_id = $2`
		args = append(args, sessionID.String())
	}
	query += fmt.Sprintf(` ORDER BY created_at DESC, notification_id DESC LIMIT %d`, clampNotificationLimit(limit))
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list notifications: %w", err)
	}
	defer rows.Close()
	out := make([]NotificationRow, 0)
	for rows.Next() {
		row, err := scanSQLiteNotification(rows)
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

func (b *sqliteBackend) listDueNotifications(ctx context.Context, now time.Time, limit int) ([]NotificationRow, error) {
	limit = clampNotificationLimit(limit)
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list due notifications: select tenants: %w", err)
	}
	nowMicros := now.UnixMicro()
	out := make([]NotificationRow, 0)
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("store: list due notifications: %w", err)
		}
		rows, err := db.Query(ctx,
			`SELECT `+notificationColumns+` FROM notifications
			  WHERE tenant_id = $1
			    AND status <> 'consumed'
			    AND ((push_attempted_at IS NULL AND deadline <= $2)
			      OR (push_attempted_at IS NOT NULL AND push IS NULL))
			  ORDER BY deadline ASC LIMIT $3`,
			tenantID.String(), nowMicros, limit)
		if err != nil {
			release()
			return nil, fmt.Errorf("store: list due notifications: %w", err)
		}
		for rows.Next() {
			row, err := scanSQLiteNotification(rows)
			if err != nil {
				rows.Close()
				release()
				return nil, fmt.Errorf("store: scan due notification: %w", err)
			}
			out = append(out, row)
		}
		err = rows.Err()
		rows.Close()
		release()
		if err != nil {
			return nil, fmt.Errorf("store: list due notifications: %w", err)
		}
	}
	// One file contributes at most `limit` rows ordered by deadline, so the
	// global LIMIT is the first `limit` of the merged candidates. The stable
	// sort keeps the catalog's tenant order for equal deadlines.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Deadline.Before(out[j].Deadline)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (b *sqliteBackend) saveNotification(ctx context.Context, row NotificationRow) error {
	consumers, push := notificationJSON(row)
	return b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE notifications
			    SET session_id = $3, title = $4, body = $5, status = $6, created_at = $7,
			        deadline = $8, consumers = $9, push_attempted_at = $10, push = $11, updated_at = $12
			  WHERE tenant_id = $1 AND notification_id = $2`,
			row.TenantID.String(), row.NotificationID.String(), row.SessionID.String(), row.Title,
			row.Text, row.Status, row.CreatedAt.UnixMicro(), row.Deadline.UnixMicro(),
			string(consumers), nullableMicros(row.PushAttemptedAt), nullableText(push),
			row.UpdatedAt.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: save notification: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (b *sqliteBackend) claimNotificationPush(ctx context.Context, tenantID, notificationID uuid.UUID, at time.Time) (bool, error) {
	var claimed bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE notifications
			    SET push_attempted_at = $3, updated_at = $3
			  WHERE tenant_id = $1 AND notification_id = $2
			    AND status <> 'consumed' AND push_attempted_at IS NULL AND push IS NULL`,
			tenantID.String(), notificationID.String(), at.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: claim notification push: %w", err)
		}
		claimed = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return claimed, nil
}

func scanSQLiteNotification(row interface{ Scan(dest ...any) error }) (NotificationRow, error) {
	var (
		out                                    NotificationRow
		rawTenant, rawNotification, rawSession string
		rawConsumers                           string
		pushAttemptedAt                        sql.NullInt64
		rawPush                                sql.NullString
		createdAt, deadline, updatedAt         int64
	)
	if err := row.Scan(&rawTenant, &rawNotification, &rawSession, &out.Title, &out.Text,
		&out.Status, &createdAt, &deadline, &rawConsumers, &pushAttemptedAt, &rawPush,
		&updatedAt); err != nil {
		return NotificationRow{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return NotificationRow{}, fmt.Errorf("notification has an invalid tenant id %q: %w", rawTenant, err)
	}
	notificationID, err := uuid.Parse(rawNotification)
	if err != nil {
		return NotificationRow{}, fmt.Errorf("notification has an invalid notification id %q: %w", rawNotification, err)
	}
	sessionID, err := uuid.Parse(rawSession)
	if err != nil {
		return NotificationRow{}, fmt.Errorf("notification has an invalid session id %q: %w", rawSession, err)
	}
	out.TenantID = tenantID
	out.NotificationID = notificationID
	out.SessionID = sessionID
	out.CreatedAt = microTime(createdAt)
	out.Deadline = microTime(deadline)
	out.UpdatedAt = microTime(updatedAt)
	out.Consumers = json.RawMessage(rawConsumers)
	out.PushAttemptedAt = microPointer(pushAttemptedAt)
	if rawPush.Valid {
		out.Push = json.RawMessage(rawPush.String)
	}
	return out, nil
}

// nullableText binds a TEXT column, keeping an empty JSON document distinct
// from SQL NULL (a missing push).
func nullableText(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
