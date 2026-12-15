// Notification delivery devices on SQLite (tenant schema v28).
//
// Every row lives in the owning tenant's file. UUIDs are TEXT, every timestamp
// is INTEGER Unix microseconds, and the table constraints/indexes mirror
// PostgreSQL's notification_devices (internal/store/schema.sql). The four-key
// upsert from notification_devices.go runs here through withTenantWrite, so a
// subscribe is one BEGIN IMMEDIATE transaction and the tenant guard still
// rejects a foreign-tenant row. The keyset page predicate is the same expanded
// OR form as PostgreSQL so both dialects sort and page identically.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) upsertNotificationDevice(ctx context.Context, record NotificationDeviceRecord) (NotificationDeviceRecord, error) {
	var stored NotificationDeviceRecord
	err := b.withTenantWrite(ctx, record.TenantID, func(db *sqliteadapter.Tx) error {
		deviceRow, deviceFound, err := sqliteNotificationDeviceBy(ctx, db, record.TenantID,
			`device_id = ?2`, record.DeviceID)
		if err != nil {
			return err
		}
		endpointRow, endpointFound, err := sqliteNotificationDeviceBy(ctx, db, record.TenantID,
			`endpoint = ?2 AND device_id <> ?3`, record.Endpoint, record.DeviceID)
		if err != nil {
			return err
		}
		switch {
		case deviceFound && endpointFound:
			// Branch 1: delete the physical-channel row first so the unique
			// endpoint index stays satisfied, then rewrite the identity row.
			if _, err := db.Exec(ctx,
				`DELETE FROM notification_devices WHERE tenant_id = ?1 AND device_id = ?2`,
				record.TenantID.String(), endpointRow.DeviceID); err != nil {
				return fmt.Errorf("store: merge notification device: %w", err)
			}
			stored, err = updateSQLiteNotificationDevice(ctx, db, record, record.DeviceID)
			return err
		case endpointFound:
			// Branch 2: re-key the physical channel to the presented device id.
			stored, err = updateSQLiteNotificationDevice(ctx, db, record, endpointRow.DeviceID)
			return err
		case deviceFound:
			// Branch 3: re-subscribe on the same device.
			stored, err = updateSQLiteNotificationDevice(ctx, db, record, deviceRow.DeviceID)
			return err
		default:
			// Branch 4: first subscribe.
			if _, err := db.Exec(ctx,
				`INSERT INTO notification_devices
				   (tenant_id, account_id, device_id, platform, endpoint, p256dh, auth,
				    user_agent, label, created_at, last_seen_at)
				 VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11)`,
				record.TenantID.String(), record.AccountID.String(), record.DeviceID,
				record.Platform, record.Endpoint, record.P256DH, record.Auth,
				record.UserAgent, record.Label, record.CreatedAt.UnixMicro(),
				record.LastSeenAt.UnixMicro()); err != nil {
				return fmt.Errorf("store: insert notification device: %w", err)
			}
			row, found, err := sqliteNotificationDeviceBy(ctx, db, record.TenantID,
				`device_id = ?2`, record.DeviceID)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("store: insert notification device: row missing after insert")
			}
			stored = row
			return nil
		}
	})
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	return stored, nil
}

func updateSQLiteNotificationDevice(ctx context.Context, db *sqliteadapter.Tx,
	record NotificationDeviceRecord, currentDeviceID string) (NotificationDeviceRecord, error) {
	if _, err := db.Exec(ctx,
		`UPDATE notification_devices
		    SET device_id = ?2, account_id = ?3, platform = ?4, endpoint = ?5,
		        p256dh = ?6, auth = ?7, user_agent = ?8, label = ?9,
		        last_seen_at = ?10, disabled_at = NULL, disabled_reason = ''
		  WHERE tenant_id = ?1 AND device_id = ?11`,
		record.TenantID.String(), record.DeviceID, record.AccountID.String(), record.Platform,
		record.Endpoint, record.P256DH, record.Auth, record.UserAgent, record.Label,
		record.LastSeenAt.UnixMicro(), currentDeviceID); err != nil {
		return NotificationDeviceRecord{}, fmt.Errorf("store: update notification device: %w", err)
	}
	row, found, err := sqliteNotificationDeviceBy(ctx, db, record.TenantID,
		`device_id = ?2`, record.DeviceID)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	if !found {
		return NotificationDeviceRecord{}, fmt.Errorf("store: update notification device: row missing after update")
	}
	return row, nil
}

func (b *sqliteBackend) listNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID,
	includeDisabled bool, after *NotificationDeviceCursor, limit int) ([]NotificationDeviceRecord, string, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, "", fmt.Errorf("store: list notification devices: %w", err)
	}
	defer release()
	limit = clampNotificationDeviceLimit(limit)
	args := []any{tenantID.String()}
	query := `SELECT ` + notificationDeviceColumns + ` FROM notification_devices WHERE tenant_id = ?1`
	if accountID != uuid.Nil {
		args = append(args, accountID.String())
		query += fmt.Sprintf(" AND account_id = ?%d", len(args))
	}
	if !includeDisabled {
		query += " AND disabled_at IS NULL"
	}
	if after != nil {
		args = append(args, after.CreatedAt.UTC().UnixMicro(), after.DeviceID)
		query += fmt.Sprintf(" AND (created_at < ?%d OR (created_at = ?%d AND device_id < ?%d))",
			len(args)-1, len(args)-1, len(args))
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC, device_id DESC LIMIT %d", limit+1)
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("store: list notification devices: %w", err)
	}
	defer rows.Close()
	records := make([]NotificationDeviceRecord, 0)
	for rows.Next() {
		row, err := scanSQLiteNotificationDevice(rows)
		if err != nil {
			return nil, "", fmt.Errorf("store: scan notification device: %w", err)
		}
		records = append(records, row)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("store: list notification devices: %w", err)
	}
	return notificationDevicePage(records, limit)
}

// listActiveNotificationDevices is the SQLite delivery-target read: the
// account's active rows, newest first (design §6's ListActiveNotificationDevices).
func (b *sqliteBackend) listActiveNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID) ([]NotificationDeviceRecord, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list active notification devices: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT `+notificationDeviceColumns+` FROM notification_devices
		  WHERE tenant_id = ?1 AND account_id = ?2 AND disabled_at IS NULL
		  ORDER BY created_at DESC, device_id DESC`, tenantID.String(), accountID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list active notification devices: %w", err)
	}
	defer rows.Close()
	records := make([]NotificationDeviceRecord, 0)
	for rows.Next() {
		row, err := scanSQLiteNotificationDevice(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan notification device: %w", err)
		}
		records = append(records, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list active notification devices: %w", err)
	}
	return records, nil
}

// markNotificationDeviceGone is the SQLite half of the 404/410 auto-disable.
// Only an active row is written, so a later operator disable keeps its reason.
func (b *sqliteBackend) markNotificationDeviceGone(ctx context.Context, tenantID uuid.UUID, deviceID string, at time.Time) error {
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx,
			`UPDATE notification_devices
			    SET disabled_at = ?3, disabled_reason = 'push_gone'
			  WHERE tenant_id = ?1 AND device_id = ?2 AND disabled_at IS NULL`,
			tenantID.String(), deviceID, at.UTC().UnixMicro()); err != nil {
			return fmt.Errorf("store: mark notification device gone: %w", err)
		}
		return nil
	})
	return err
}

func (b *sqliteBackend) disableNotificationDevice(ctx context.Context, tenantID, accountID uuid.UUID,
	deviceID string, at time.Time, reason string) (NotificationDeviceRecord, error) {
	var stored NotificationDeviceRecord
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		query := `SELECT ` + notificationDeviceColumns + ` FROM notification_devices
		           WHERE tenant_id = ?1 AND device_id = ?2`
		args := []any{tenantID.String(), deviceID}
		if accountID != uuid.Nil {
			args = append(args, accountID.String())
			query += ` AND account_id = ?3`
		}
		row, found, err := scanSQLiteNotificationDeviceRow(db.QueryRow(ctx, query, args...))
		if err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		if row.DisabledAt == nil {
			disabled := at.UTC()
			if _, err := db.Exec(ctx,
				`UPDATE notification_devices
				    SET disabled_at = ?3, disabled_reason = ?4
				  WHERE tenant_id = ?1 AND device_id = ?2 AND disabled_at IS NULL`,
				tenantID.String(), deviceID, disabled.UnixMicro(), reason); err != nil {
				return fmt.Errorf("store: disable notification device: %w", err)
			}
			row.DisabledAt = &disabled
			row.DisabledReason = reason
		}
		stored = row
		return nil
	})
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	return stored, nil
}

// touchNotificationDeviceLastSeen is the SQLite half of the presence-touch
// throttle. The cutoff is computed in Go so both dialects compare the same
// instant; SQLite stores INTEGER Unix microseconds, matching the column.
func (b *sqliteBackend) touchNotificationDeviceLastSeen(ctx context.Context, tenantID, accountID uuid.UUID,
	deviceID string, at, cutoff time.Time) (bool, error) {
	var updated bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		result, err := db.Exec(ctx,
			`UPDATE notification_devices
			    SET last_seen_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2 AND device_id = ?3
			    AND last_seen_at < ?5`,
			tenantID.String(), accountID.String(), deviceID,
			at.UnixMicro(), cutoff.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: touch notification device: %w", err)
		}
		updated = result.RowsAffected() > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

// sqliteNotificationDeviceBy reads one row matched by predicate. tenant_id is
// always ?1 and the predicate uses the remaining numbered parameters.
func sqliteNotificationDeviceBy(ctx context.Context, db *sqliteadapter.Tx, tenantID uuid.UUID,
	predicate string, args ...any) (NotificationDeviceRecord, bool, error) {
	queryArgs := append([]any{tenantID.String()}, args...)
	row, found, err := scanSQLiteNotificationDeviceRow(db.QueryRow(ctx,
		`SELECT `+notificationDeviceColumns+` FROM notification_devices
		  WHERE tenant_id = ?1 AND `+predicate, queryArgs...))
	if err != nil {
		return NotificationDeviceRecord{}, false, fmt.Errorf("store: read notification device: %w", err)
	}
	return row, found, nil
}

func scanSQLiteNotificationDevice(row interface{ Scan(dest ...any) error }) (NotificationDeviceRecord, error) {
	record, found, err := scanSQLiteNotificationDeviceRow(row)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	if !found {
		return NotificationDeviceRecord{}, ErrNotFound
	}
	return record, nil
}

func scanSQLiteNotificationDeviceRow(row interface{ Scan(dest ...any) error }) (NotificationDeviceRecord, bool, error) {
	var (
		out                                 NotificationDeviceRecord
		rawTenant, rawAccount, rawDevice    string
		rawPlatform, rawEndpoint, rawP256DH string
		rawAuth, rawUserAgent, rawLabel     string
		rawReason                           string
		createdAt, lastSeenAt               int64
		disabledAt                          sql.NullInt64
	)
	if err := row.Scan(&rawTenant, &rawAccount, &rawDevice, &rawPlatform, &rawEndpoint,
		&rawP256DH, &rawAuth, &rawUserAgent, &rawLabel, &createdAt, &lastSeenAt,
		&disabledAt, &rawReason); err != nil {
		if errors.Is(err, ErrNotFound) {
			return NotificationDeviceRecord{}, false, nil
		}
		return NotificationDeviceRecord{}, false, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return NotificationDeviceRecord{}, false, fmt.Errorf("notification device has an invalid tenant id %q: %w", rawTenant, err)
	}
	accountID, err := uuid.Parse(rawAccount)
	if err != nil {
		return NotificationDeviceRecord{}, false, fmt.Errorf("notification device has an invalid account id %q: %w", rawAccount, err)
	}
	out = NotificationDeviceRecord{
		TenantID: tenantID, AccountID: accountID, DeviceID: rawDevice,
		Platform: rawPlatform, Endpoint: rawEndpoint, P256DH: rawP256DH, Auth: rawAuth,
		UserAgent: rawUserAgent, Label: rawLabel,
		CreatedAt: microTime(createdAt), LastSeenAt: microTime(lastSeenAt),
		DisabledAt: microPointer(disabledAt), DisabledReason: rawReason,
	}
	return out, true, nil
}
