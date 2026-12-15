// Notification delivery devices (change keel-notify-devices, #349 stage 1).
//
// A row is one browser installation's Web Push subscription. The notification
// row remains the durable truth for "one fallback push was attempted"; this
// table is the durable truth for "where can this account be reached". The
// package that owns the notification vocabulary (internal/notify) calls these
// methods through its DeviceStore seam.
//
// The two PostgreSQL keys are deliberate:
//
//   - (tenant_id, device_id) is the stable identity a client generates;
//   - (tenant_id, endpoint) is the physical push channel, which the browser
//     may keep while the device id rotates. It is unique, so a different
//     account logging in on the same browser profile rebinds the row to the
//     newest subscriber instead of creating a second row that would let the
//     previous account push to a browser it no longer owns.
//
// Upsert reads both keys in one transaction and applies exactly one of four
// branches (both rows, endpoint only, device only, neither). The both-rows
// branch deletes the endpoint row before updating the device row because the
// endpoint unique index would otherwise be violated mid-update.
//
// PostgreSQL lives here; SQLite mirrors the statements in
// sqlite_notification_devices.go through withTenantWrite, exactly like
// notifications. Every query carries tenant_id, and the account predicate is
// applied by the caller-facing methods (uuid.Nil means the operator/all
// accounts read the HTTP layer gates separately).

package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/pgadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// NotificationDeviceRecord is one notification_devices row. Endpoint, P256DH
// and Auth are capability material: they are stored for delivery and never
// serialized by an HTTP response.
type NotificationDeviceRecord struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	DeviceID  string
	Platform  string
	Endpoint  string
	P256DH    string
	Auth      string
	UserAgent string
	Label     string
	// CreatedAt is preserved across re-subscribe and is the immutable keyset
	// sort key. LastSeenAt moves on subscribe and on throttled presence touch.
	CreatedAt      time.Time
	LastSeenAt     time.Time
	DisabledAt     *time.Time
	DisabledReason string
}

// NotificationDeviceCursor is the keyset position of a device list: the
// immutable created_at plus the device id tie-breaker. It is encoded opaquely
// for the HTTP cursor parameter.
type NotificationDeviceCursor struct {
	CreatedAt time.Time
	DeviceID  string
}

// notificationDeviceCursorWire is the JSON form inside the opaque cursor. It
// uses Unix microseconds so the value round-trips exactly through PostgreSQL
// timestamptz and SQLite INTEGER columns.
type notificationDeviceCursorWire struct {
	At       int64  `json:"t"`
	DeviceID string `json:"d"`
}

// EncodeNotificationDeviceCursor renders a cursor for the next page query.
func EncodeNotificationDeviceCursor(cursor NotificationDeviceCursor) string {
	raw, err := json.Marshal(notificationDeviceCursorWire{
		At: cursor.CreatedAt.UTC().UnixMicro(), DeviceID: cursor.DeviceID,
	})
	if err != nil {
		// The wire struct is fixed; a marshal failure would be a code bug, and
		// returning an empty cursor degrades to "first page" rather than a panic.
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeNotificationDeviceCursor parses an opaque cursor. A malformed value is
// ErrInvalid so the HTTP layer answers 400 instead of silently restarting.
func DecodeNotificationDeviceCursor(raw string) (NotificationDeviceCursor, error) {
	if raw == "" {
		return NotificationDeviceCursor{}, fmt.Errorf("%w: empty notification device cursor", ErrInvalid)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return NotificationDeviceCursor{}, fmt.Errorf("%w: notification device cursor is not base64url: %v", ErrInvalid, err)
	}
	var wire notificationDeviceCursorWire
	if err := json.Unmarshal(decoded, &wire); err != nil {
		return NotificationDeviceCursor{}, fmt.Errorf("%w: notification device cursor is not JSON: %v", ErrInvalid, err)
	}
	if wire.At <= 0 || wire.DeviceID == "" {
		return NotificationDeviceCursor{}, fmt.Errorf("%w: notification device cursor is incomplete", ErrInvalid)
	}
	return NotificationDeviceCursor{CreatedAt: microTime(wire.At), DeviceID: wire.DeviceID}, nil
}

const notificationDeviceColumns = `tenant_id, account_id, device_id, platform, endpoint,
	p256dh, auth, user_agent, label, created_at, last_seen_at, disabled_at, disabled_reason`

// UpsertNotificationDevice stores one subscription and returns the stored row.
// The four branches of design §1.2 are applied in one transaction; a concurrent
// duplicate insert is retried (the unique keys are the serialization point).
// A repeated identical request leaves exactly one row and preserves created_at.
func (s *Store) UpsertNotificationDevice(ctx context.Context, record NotificationDeviceRecord) (NotificationDeviceRecord, error) {
	if record.TenantID == uuid.Nil || record.AccountID == uuid.Nil {
		return NotificationDeviceRecord{}, fmt.Errorf("%w: notification device requires tenant and account ids", ErrInvalid)
	}
	if record.DeviceID == "" {
		return NotificationDeviceRecord{}, fmt.Errorf("%w: notification device id is required", ErrInvalid)
	}
	if record.Platform == "" {
		record.Platform = "web"
	}
	if record.CreatedAt.IsZero() {
		return NotificationDeviceRecord{}, fmt.Errorf("%w: notification device created_at is required", ErrInvalid)
	}
	if record.LastSeenAt.IsZero() {
		record.LastSeenAt = record.CreatedAt
	}
	if s.sqlite != nil {
		return s.sqlite.upsertNotificationDevice(ctx, record)
	}
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		stored, err := s.upsertNotificationDevicePG(ctx, record)
		if err == nil {
			return stored, nil
		}
		lastErr = err
		if !isNotificationDeviceRetryable(err) {
			break
		}
		select {
		case <-ctx.Done():
			return NotificationDeviceRecord{}, ctx.Err()
		case <-time.After(time.Duration(10+attempt*20) * time.Millisecond):
		}
	}
	return NotificationDeviceRecord{}, fmt.Errorf("store: upsert notification device: %w", lastErr)
}

// isNotificationDeviceRetryable reports the races a concurrent subscribe
// produces: a unique-key collision (the other subscriber inserted first) and a
// serialization/deadlock abort (two rebinds touched the same two rows in
// opposite order). Both are resolved by re-running the whole four-branch read.
func isNotificationDeviceRetryable(err error) bool {
	if isRetryableTx(err) {
		return true
	}
	switch pgadapter.SQLState(err) {
	case "23505", "40001", "40P01":
		return true
	}
	return false
}

func (s *Store) upsertNotificationDevicePG(ctx context.Context, record NotificationDeviceRecord) (NotificationDeviceRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	defer tx.Rollback(ctx)

	deviceRow, deviceFound, err := notificationDeviceForUpdate(ctx, tx, record.TenantID, `device_id = $2`, record.DeviceID)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	endpointRow, endpointFound, err := notificationDeviceForUpdate(ctx, tx, record.TenantID,
		`endpoint = $2 AND device_id <> $3`, record.Endpoint, record.DeviceID)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}

	stored, err := applyNotificationDeviceUpsertPG(ctx, tx, record, deviceRow, deviceFound, endpointRow, endpointFound)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return NotificationDeviceRecord{}, err
	}
	return stored, nil
}

func notificationDeviceForUpdate(ctx context.Context, tx storage.Tx, tenantID uuid.UUID, predicate string, args ...any) (NotificationDeviceRecord, bool, error) {
	queryArgs := append([]any{tenantID}, args...)
	row, err := scanNotificationDevice(tx.QueryRow(ctx,
		`SELECT `+notificationDeviceColumns+` FROM notification_devices
		  WHERE tenant_id = $1 AND `+predicate+` FOR UPDATE`, queryArgs...))
	if errors.Is(err, ErrNotFound) {
		return NotificationDeviceRecord{}, false, nil
	}
	if err != nil {
		return NotificationDeviceRecord{}, false, fmt.Errorf("store: read notification device: %w", err)
	}
	return row, true, nil
}

func applyNotificationDeviceUpsertPG(ctx context.Context, tx storage.Tx, record NotificationDeviceRecord,
	deviceRow NotificationDeviceRecord, deviceFound bool,
	endpointRow NotificationDeviceRecord, endpointFound bool) (NotificationDeviceRecord, error) {
	switch {
	case deviceFound && endpointFound:
		// Branch 1: the browser rotated its device id while the push service
		// kept the same endpoint. The endpoint row is the physical channel; the
		// device row is the stable identity. Delete the endpoint row first so the
		// unique endpoint index stays satisfied, then rewrite the device row.
		if _, err := tx.Exec(ctx,
			`DELETE FROM notification_devices WHERE tenant_id = $1 AND device_id = $2`,
			record.TenantID, endpointRow.DeviceID); err != nil {
			return NotificationDeviceRecord{}, fmt.Errorf("store: merge notification device: %w", err)
		}
		return updateNotificationDevicePG(ctx, tx, record, record.DeviceID)
	case endpointFound:
		// Branch 2: only the physical channel is known; re-key it to the
		// presented device id. created_at survives on the endpoint row.
		return updateNotificationDevicePG(ctx, tx, record, endpointRow.DeviceID)
	case deviceFound:
		// Branch 3: re-subscribe on the same device (possibly a rotated endpoint
		// or a different account). created_at survives.
		return updateNotificationDevicePG(ctx, tx, record, deviceRow.DeviceID)
	default:
		// Branch 4: first subscribe.
		stored, err := scanNotificationDevice(tx.QueryRow(ctx,
			`INSERT INTO notification_devices
			   (tenant_id, account_id, device_id, platform, endpoint, p256dh, auth,
			    user_agent, label, created_at, last_seen_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			 RETURNING `+notificationDeviceColumns,
			record.TenantID, record.AccountID, record.DeviceID, record.Platform, record.Endpoint,
			record.P256DH, record.Auth, record.UserAgent, record.Label,
			record.CreatedAt.UTC(), record.LastSeenAt.UTC()))
		if err != nil {
			return NotificationDeviceRecord{}, fmt.Errorf("store: insert notification device: %w", err)
		}
		return stored, nil
	}
}

// updateNotificationDevicePG rewrites one row in place, keeping created_at and
// re-keying device_id when the matched row is the endpoint row. Clearing the
// disabled fields is the re-subscribe re-enable rule.
func updateNotificationDevicePG(ctx context.Context, tx storage.Tx, record NotificationDeviceRecord, currentDeviceID string) (NotificationDeviceRecord, error) {
	stored, err := scanNotificationDevice(tx.QueryRow(ctx,
		`UPDATE notification_devices
		    SET device_id = $2, account_id = $3, platform = $4, endpoint = $5,
		        p256dh = $6, auth = $7, user_agent = $8, label = $9,
		        last_seen_at = $10, disabled_at = NULL, disabled_reason = ''
		  WHERE tenant_id = $1 AND device_id = $11
		  RETURNING `+notificationDeviceColumns,
		record.TenantID, record.DeviceID, record.AccountID, record.Platform, record.Endpoint,
		record.P256DH, record.Auth, record.UserAgent, record.Label,
		record.LastSeenAt.UTC(), currentDeviceID))
	if err != nil {
		return NotificationDeviceRecord{}, fmt.Errorf("store: update notification device: %w", err)
	}
	return stored, nil
}

// ListNotificationDevices returns one keyset page ordered by created_at DESC,
// device_id DESC. accountID == uuid.Nil lists every account of the tenant (the
// operator/`all=1` view; the HTTP layer gates that permission). The returned
// cursor is empty on the last page. created_at is the sort key because it never
// moves; last_seen_at moves on presence touches and would let a row drift
// between pages.
func (s *Store) ListNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID,
	includeDisabled bool, after *NotificationDeviceCursor, limit int) ([]NotificationDeviceRecord, string, error) {
	if tenantID == uuid.Nil {
		return nil, "", fmt.Errorf("%w: notification device list requires a tenant id", ErrInvalid)
	}
	if s.sqlite != nil {
		return s.sqlite.listNotificationDevices(ctx, tenantID, accountID, includeDisabled, after, limit)
	}
	limit = clampNotificationDeviceLimit(limit)
	args := []any{tenantID}
	query := `SELECT ` + notificationDeviceColumns + ` FROM notification_devices WHERE tenant_id = $1`
	if accountID != uuid.Nil {
		args = append(args, accountID)
		query += fmt.Sprintf(" AND account_id = $%d", len(args))
	}
	if !includeDisabled {
		query += " AND disabled_at IS NULL"
	}
	if after != nil {
		args = append(args, after.CreatedAt.UTC(), after.DeviceID)
		query += fmt.Sprintf(" AND (created_at < $%d OR (created_at = $%d AND device_id < $%d))",
			len(args)-1, len(args)-1, len(args))
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC, device_id DESC LIMIT %d", limit+1)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("store: list notification devices: %w", err)
	}
	records, err := scanNotificationDeviceRows(rows)
	if err != nil {
		return nil, "", err
	}
	return notificationDevicePage(records, limit)
}

// ListActiveNotificationDevices returns the account's active subscriptions,
// newest first. It is the delivery-target read: a row disabled by a 410/404 is
// absent here and is therefore never retried (design §4.1). A tenant-wide
// accountID (uuid.Nil) is not accepted: every delivery belongs to one account.
func (s *Store) ListActiveNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID) ([]NotificationDeviceRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, fmt.Errorf("%w: active notification device list requires tenant and account ids", ErrInvalid)
	}
	if s.sqlite != nil {
		return s.sqlite.listActiveNotificationDevices(ctx, tenantID, accountID)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+notificationDeviceColumns+` FROM notification_devices
		  WHERE tenant_id = $1 AND account_id = $2 AND disabled_at IS NULL
		  ORDER BY created_at DESC, device_id DESC`, tenantID, accountID)
	if err != nil {
		return nil, fmt.Errorf("store: list active notification devices: %w", err)
	}
	records, err := scanNotificationDeviceRows(rows)
	if err != nil {
		return nil, err
	}
	return records, nil
}

// MarkNotificationDeviceGone disables the device a push service refused with
// 404/410. It writes only when the row is still active, so a later unrelated
// disable reason is never overwritten, and a missing row is not an error (the
// device may have been removed by an operator). It is deliberately not scoped to
// an account: the push service answer names the physical channel, and a rebound
// row is still the row that must stop receiving.
func (s *Store) MarkNotificationDeviceGone(ctx context.Context, tenantID uuid.UUID, deviceID string, at time.Time) error {
	if tenantID == uuid.Nil || deviceID == "" {
		return fmt.Errorf("%w: mark notification device gone requires tenant and device ids", ErrInvalid)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if s.sqlite != nil {
		return s.sqlite.markNotificationDeviceGone(ctx, tenantID, deviceID, at)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE notification_devices
		    SET disabled_at = $3, disabled_reason = 'push_gone'
		  WHERE tenant_id = $1 AND device_id = $2 AND disabled_at IS NULL`,
		tenantID, deviceID, at.UTC()); err != nil {
		return fmt.Errorf("store: mark notification device gone: %w", err)
	}
	return nil
}

// DisableNotificationDevice writes disabled_at/disabled_reason and returns the
// current row. It is idempotent: an already-disabled row is returned unchanged,
// and re-subscribe is the only path that re-enables it. A missing row in the
// visible account scope is ErrNotFound (the route answers 404).
func (s *Store) DisableNotificationDevice(ctx context.Context, tenantID, accountID uuid.UUID,
	deviceID string, at time.Time, reason string) (NotificationDeviceRecord, error) {
	if tenantID == uuid.Nil || deviceID == "" {
		return NotificationDeviceRecord{}, fmt.Errorf("%w: disable notification device requires tenant and device ids", ErrInvalid)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if reason == "" {
		return NotificationDeviceRecord{}, fmt.Errorf("%w: disable notification device requires a reason", ErrInvalid)
	}
	if s.sqlite != nil {
		return s.sqlite.disableNotificationDevice(ctx, tenantID, accountID, deviceID, at, reason)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationDeviceRecord{}, err
	}
	defer tx.Rollback(ctx)
	query := `SELECT ` + notificationDeviceColumns + ` FROM notification_devices
	           WHERE tenant_id = $1 AND device_id = $2`
	args := []any{tenantID, deviceID}
	if accountID != uuid.Nil {
		args = append(args, accountID)
		query += ` AND account_id = $3`
	}
	row, err := scanNotificationDevice(tx.QueryRow(ctx, query+` FOR UPDATE`, args...))
	if errors.Is(err, ErrNotFound) {
		return NotificationDeviceRecord{}, ErrNotFound
	}
	if err != nil {
		return NotificationDeviceRecord{}, fmt.Errorf("store: read notification device: %w", err)
	}
	if row.DisabledAt == nil {
		disabled := at.UTC()
		if _, err := tx.Exec(ctx,
			`UPDATE notification_devices
			    SET disabled_at = $3, disabled_reason = $4
			  WHERE tenant_id = $1 AND device_id = $2 AND disabled_at IS NULL`,
			tenantID, deviceID, disabled, reason); err != nil {
			return NotificationDeviceRecord{}, fmt.Errorf("store: disable notification device: %w", err)
		}
		row.DisabledAt = &disabled
		row.DisabledReason = reason
	}
	if err := tx.Commit(ctx); err != nil {
		return NotificationDeviceRecord{}, err
	}
	return row, nil
}

// notificationDeviceTouchInterval is the presence-touch throttle window. A
// touch writes only when the stored last_seen_at is older than this window, so
// a reconnect storm produces at most one write per device per five minutes
// (design §2.2).
const notificationDeviceTouchInterval = 5 * time.Minute

// TouchNotificationDeviceLastSeen advances last_seen_at when the stored value
// is older than the throttle window. The account predicate keeps a connection
// authenticated as one account from moving another account's row after an
// endpoint rebind. A missing row is not an error: the device may not have
// subscribed yet. The boolean reports whether this call wrote the row.
func (s *Store) TouchNotificationDeviceLastSeen(ctx context.Context, tenantID, accountID uuid.UUID,
	deviceID string, at time.Time) (bool, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil || deviceID == "" {
		return false, fmt.Errorf("%w: touch notification device requires tenant, account and device ids", ErrInvalid)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	at = at.UTC()
	cutoff := at.Add(-notificationDeviceTouchInterval)
	if s.sqlite != nil {
		return s.sqlite.touchNotificationDeviceLastSeen(ctx, tenantID, accountID, deviceID, at, cutoff)
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE notification_devices
		    SET last_seen_at = $4
		  WHERE tenant_id = $1 AND account_id = $2 AND device_id = $3
		    AND last_seen_at < $5`,
		tenantID, accountID, deviceID, at, cutoff)
	if err != nil {
		return false, fmt.Errorf("store: touch notification device: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func clampNotificationDeviceLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

// notificationDevicePage trims the LIMIT+1 probe to the page and derives the
// next cursor from the last returned row. A page that exactly fills the limit
// has no nextCursor, so clients stop without a duplicate empty page.
func notificationDevicePage(records []NotificationDeviceRecord, limit int) ([]NotificationDeviceRecord, string, error) {
	if len(records) <= limit {
		return records, "", nil
	}
	records = records[:limit]
	last := records[len(records)-1]
	return records, EncodeNotificationDeviceCursor(NotificationDeviceCursor{
		CreatedAt: last.CreatedAt, DeviceID: last.DeviceID,
	}), nil
}

func scanNotificationDevice(row interface{ Scan(dest ...any) error }) (NotificationDeviceRecord, error) {
	var out NotificationDeviceRecord
	if err := row.Scan(&out.TenantID, &out.AccountID, &out.DeviceID, &out.Platform, &out.Endpoint,
		&out.P256DH, &out.Auth, &out.UserAgent, &out.Label, &out.CreatedAt, &out.LastSeenAt,
		&out.DisabledAt, &out.DisabledReason); err != nil {
		return NotificationDeviceRecord{}, err
	}
	return out, nil
}

func scanNotificationDeviceRows(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}) ([]NotificationDeviceRecord, error) {
	defer rows.Close()
	out := make([]NotificationDeviceRecord, 0)
	for rows.Next() {
		row, err := scanNotificationDevice(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan notification device: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list notification devices: %w", err)
	}
	return out, nil
}
