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

	"fmt"
	"time"

	"github.com/google/uuid"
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
// The four branches of design §1.2 are applied in one transaction; the SQLite
// write coordinator serializes concurrent writers. A repeated identical request
// leaves exactly one row and preserves created_at.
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

	return s.sqlite.upsertNotificationDevice(ctx, record)

}

// ListNotificationDevices lists the tenant's (or account's) devices newest
// first with an opaque cursor. The cursor is empty on the last page. created_at
// is the sort key because it never moves; last_seen_at moves on presence
// touches and would let a row drift between pages.
func (s *Store) ListNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID,
	includeDisabled bool, after *NotificationDeviceCursor, limit int) ([]NotificationDeviceRecord, string, error) {
	if tenantID == uuid.Nil {
		return nil, "", fmt.Errorf("%w: notification device list requires a tenant id", ErrInvalid)
	}
	return s.sqlite.listNotificationDevices(ctx, tenantID, accountID, includeDisabled, after, limit)
}

// ListActiveNotificationDevices returns the account's active subscriptions,
// newest first. It is the delivery-target read: a row disabled by a 410/404 is
// absent here and is therefore never retried (design §4.1). A tenant-wide
// accountID (uuid.Nil) is not accepted: every delivery belongs to one account.
func (s *Store) ListActiveNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID) ([]NotificationDeviceRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, fmt.Errorf("%w: active notification device list requires tenant and account ids", ErrInvalid)
	}
	return s.sqlite.listActiveNotificationDevices(ctx, tenantID, accountID)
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
	return s.sqlite.markNotificationDeviceGone(ctx, tenantID, deviceID, at)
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
	return s.sqlite.disableNotificationDevice(ctx, tenantID, accountID, deviceID, at, reason)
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
	return s.sqlite.touchNotificationDeviceLastSeen(ctx, tenantID, accountID, deviceID, at, cutoff)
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
