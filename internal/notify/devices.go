// Notification delivery devices: the service seam between the HTTP management
// face and the durable subscription table (change keel-notify-devices, #349
// stage 1).
//
// Stage 1 owns the subscription lifecycle and the management read face:
// subscribe/upsert, keyset list and single-device disable. Presence (the
// `online` flag), Web Push delivery and the VAPID boundary are later stages;
// `Online` therefore stays false here, which is the honest answer when no hub
// registration exists yet.
//
// Validation is deliberately done before the store write, so a rejected
// subscription never creates a row and the error text never echoes the
// endpoint or the key material. The endpoint check is registration-time only;
// the delivery-time and dial-time checks belong to internal/webpush (stage 3).

package notify

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// ErrDeviceStoreUnwired reports a deployment whose notification service has no
// device store. The device routes answer 503; they never pretend an empty list.
var ErrDeviceStoreUnwired = errors.New("notify: notification device store is not wired")

// ErrDeviceInvalid reports a subscription request that failed validation. The
// HTTP layer answers 400.
var ErrDeviceInvalid = errors.New("notify: invalid notification device")

// notificationDevicePlatforms is the closed platform set. It mirrors the
// database CHECK on both dialects.
var notificationDevicePlatforms = map[string]bool{
	"web": true, "macos": true, "windows": true, "ios": true, "android": true, "other": true,
}

// DeviceStore is the durable subscription seam. *store.Store satisfies it
// through CoreDeviceStore; a test may substitute a fake. It is separate from
// Store (the notification row seam) so the existing notification conformance
// suite stays valid.
type DeviceStore interface {
	UpsertNotificationDevice(ctx context.Context, record store.NotificationDeviceRecord) (store.NotificationDeviceRecord, error)
	ListNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID,
		includeDisabled bool, after *store.NotificationDeviceCursor, limit int) ([]store.NotificationDeviceRecord, string, error)
	DisableNotificationDevice(ctx context.Context, tenantID, accountID uuid.UUID,
		deviceID string, at time.Time, reason string) (store.NotificationDeviceRecord, error)
}

// CoreDeviceStore adapts the core store, which owns the SQL for both
// PostgreSQL and SQLite.
type CoreDeviceStore struct {
	core *store.Store
}

// NewDeviceStore wraps an opened store.
func NewDeviceStore(core *store.Store) *CoreDeviceStore {
	return &CoreDeviceStore{core: core}
}

// UpsertNotificationDevice stores one subscription.
func (d *CoreDeviceStore) UpsertNotificationDevice(ctx context.Context, record store.NotificationDeviceRecord) (store.NotificationDeviceRecord, error) {
	return d.core.UpsertNotificationDevice(ctx, record)
}

// ListNotificationDevices reads one keyset page.
func (d *CoreDeviceStore) ListNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID,
	includeDisabled bool, after *store.NotificationDeviceCursor, limit int) ([]store.NotificationDeviceRecord, string, error) {
	return d.core.ListNotificationDevices(ctx, tenantID, accountID, includeDisabled, after, limit)
}

// DisableNotificationDevice stops one device.
func (d *CoreDeviceStore) DisableNotificationDevice(ctx context.Context, tenantID, accountID uuid.UUID,
	deviceID string, at time.Time, reason string) (store.NotificationDeviceRecord, error) {
	return d.core.DisableNotificationDevice(ctx, tenantID, accountID, deviceID, at, reason)
}

// DeviceSubscription is one validated subscribe request. The account is a
// separate argument: the request body can never name another account.
type DeviceSubscription struct {
	DeviceID  string
	Platform  string
	Label     string
	UserAgent string
	Endpoint  string
	P256DH    string
	Auth      string
}

// DeviceView is the wire projection. Endpoint, P256DH and Auth are capability
// material and deliberately absent; EndpointHost is the only endpoint fact the
// API returns.
type DeviceView struct {
	DeviceID       string     `json:"deviceId"`
	AccountID      string     `json:"accountId"`
	Platform       string     `json:"platform"`
	Label          string     `json:"label"`
	EndpointHost   string     `json:"endpointHost"`
	UserAgent      string     `json:"userAgent"`
	CreatedAt      time.Time  `json:"createdAt"`
	LastSeenAt     time.Time  `json:"lastSeenAt"`
	Online         bool       `json:"online"`
	DisabledAt     *time.Time `json:"disabledAt"`
	DisabledReason string     `json:"disabledReason"`
}

// DeviceViewOf projects a stored row. EndpointHost is parsed server-side; a
// malformed stored endpoint degrades to an empty host rather than echoing the
// URL.
func DeviceViewOf(record store.NotificationDeviceRecord) DeviceView {
	host := ""
	if parsed, err := url.Parse(record.Endpoint); err == nil {
		host = parsed.Hostname()
	}
	var disabled *time.Time
	if record.DisabledAt != nil {
		at := record.DisabledAt.UTC()
		disabled = &at
	}
	return DeviceView{
		DeviceID: record.DeviceID, AccountID: record.AccountID.String(),
		Platform: record.Platform, Label: record.Label, EndpointHost: host,
		UserAgent: record.UserAgent, CreatedAt: record.CreatedAt.UTC(),
		LastSeenAt: record.LastSeenAt.UTC(), Online: false,
		DisabledAt: disabled, DisabledReason: record.DisabledReason,
	}
}

// SubscribeDevice validates and stores one subscription for the account. It is
// idempotent: a repeated identical request leaves one row and preserves
// created_at; a re-subscribe clears a previous disable.
func (s *Service) SubscribeDevice(ctx context.Context, tenantID, accountID uuid.UUID, sub DeviceSubscription) (DeviceView, error) {
	if s.devices == nil {
		return DeviceView{}, ErrDeviceStoreUnwired
	}
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return DeviceView{}, fmt.Errorf("%w: a subscription requires a tenant and an account", ErrDeviceInvalid)
	}
	validated, err := ValidateDeviceSubscription(ctx, sub)
	if err != nil {
		return DeviceView{}, err
	}
	now := s.now().UTC()
	stored, err := s.devices.UpsertNotificationDevice(ctx, store.NotificationDeviceRecord{
		TenantID: tenantID, AccountID: accountID,
		DeviceID: validated.DeviceID, Platform: validated.Platform,
		Endpoint: validated.Endpoint, P256DH: validated.P256DH, Auth: validated.Auth,
		UserAgent: validated.UserAgent, Label: validated.Label,
		CreatedAt: now, LastSeenAt: now,
	})
	if err != nil {
		return DeviceView{}, err
	}
	return DeviceViewOf(stored), nil
}

// ListDevices returns one keyset page of the account's devices. accountID ==
// uuid.Nil is the tenant-wide operator view; the HTTP layer gates that.
func (s *Service) ListDevices(ctx context.Context, tenantID, accountID uuid.UUID,
	includeDisabled bool, after *store.NotificationDeviceCursor, limit int) ([]DeviceView, string, error) {
	if s.devices == nil {
		return nil, "", ErrDeviceStoreUnwired
	}
	records, next, err := s.devices.ListNotificationDevices(ctx, tenantID, accountID, includeDisabled, after, limit)
	if err != nil {
		return nil, "", err
	}
	views := make([]DeviceView, 0, len(records))
	for _, record := range records {
		views = append(views, DeviceViewOf(record))
	}
	return views, next, nil
}

// DisableDevice stops one device for the visible account scope. It is
// idempotent; a missing row is store.ErrNotFound (the route answers 404).
func (s *Service) DisableDevice(ctx context.Context, tenantID, accountID uuid.UUID, deviceID string) (DeviceView, error) {
	if s.devices == nil {
		return DeviceView{}, ErrDeviceStoreUnwired
	}
	if strings.TrimSpace(deviceID) == "" {
		return DeviceView{}, fmt.Errorf("%w: a device id is required", ErrDeviceInvalid)
	}
	row, err := s.devices.DisableNotificationDevice(ctx, tenantID, accountID, deviceID, s.now().UTC(), "user")
	if err != nil {
		return DeviceView{}, err
	}
	return DeviceViewOf(row), nil
}

// ValidateDeviceSubscription applies design §3.2's registration-time checks.
// It returns the normalized request (platform defaulted to web).
func ValidateDeviceSubscription(ctx context.Context, sub DeviceSubscription) (DeviceSubscription, error) {
	if err := validateDeviceID(sub.DeviceID); err != nil {
		return DeviceSubscription{}, err
	}
	platform := strings.TrimSpace(sub.Platform)
	if platform == "" {
		platform = "web"
	}
	if !notificationDevicePlatforms[platform] {
		return DeviceSubscription{}, fmt.Errorf("%w: unknown platform", ErrDeviceInvalid)
	}
	if utf8.RuneCountInString(sub.Label) > 120 {
		return DeviceSubscription{}, fmt.Errorf("%w: label is longer than 120 characters", ErrDeviceInvalid)
	}
	if utf8.RuneCountInString(sub.UserAgent) > 512 {
		return DeviceSubscription{}, fmt.Errorf("%w: userAgent is longer than 512 characters", ErrDeviceInvalid)
	}
	if err := validateDeviceEndpoint(ctx, sub.Endpoint); err != nil {
		return DeviceSubscription{}, err
	}
	if err := validateDeviceKeys(sub.P256DH, sub.Auth); err != nil {
		return DeviceSubscription{}, err
	}
	sub.Platform = platform
	return sub, nil
}

func validateDeviceID(deviceID string) error {
	if deviceID == "" || len(deviceID) > 128 {
		return fmt.Errorf("%w: deviceId must be 1-128 bytes", ErrDeviceInvalid)
	}
	if !utf8.ValidString(deviceID) {
		return fmt.Errorf("%w: deviceId must be valid UTF-8", ErrDeviceInvalid)
	}
	for _, r := range deviceID {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: deviceId must not contain control characters", ErrDeviceInvalid)
		}
	}
	return nil
}

// validateDeviceEndpoint checks that the URL is an absolute https URL with no
// userinfo/fragment and that every address it resolves to is public unicast.
// Literal private addresses are rejected without a DNS lookup. A hostname that
// cannot be resolved is rejected: the server cannot prove it is public.
func validateDeviceEndpoint(ctx context.Context, endpoint string) error {
	if endpoint == "" || len(endpoint) > 2048 {
		return fmt.Errorf("%w: endpoint must be 1-2048 bytes", ErrDeviceInvalid)
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("%w: endpoint is not a valid URL", ErrDeviceInvalid)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("%w: endpoint must be an absolute https URL", ErrDeviceInvalid)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: endpoint must not carry userinfo", ErrDeviceInvalid)
	}
	if parsed.Fragment != "" {
		return fmt.Errorf("%w: endpoint must not carry a fragment", ErrDeviceInvalid)
	}
	host := parsed.Hostname()
	if host == "" {
		return fmt.Errorf("%w: endpoint must name a host", ErrDeviceInvalid)
	}
	if literal := net.ParseIP(host); literal != nil {
		return validatePublicEndpointIP(literal)
	}
	// The lookup is registration-time only. Bound it so a slow or hostile DNS
	// server cannot hold the HTTP request open indefinitely.
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil {
		return fmt.Errorf("%w: endpoint host does not resolve", ErrDeviceInvalid)
	}
	if len(addresses) == 0 {
		return fmt.Errorf("%w: endpoint host does not resolve", ErrDeviceInvalid)
	}
	for _, address := range addresses {
		if err := validatePublicEndpointIP(address.IP); err != nil {
			return err
		}
	}
	return nil
}

// validatePublicEndpointIP rejects loopback, private, link-local, multicast
// and unspecified addresses. IPv4-mapped IPv6 is unwrapped first so
// ::ffff:127.0.0.1 cannot slip through the loopback check.
func validatePublicEndpointIP(ip net.IP) error {
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	switch {
	case ip.IsLoopback(), ip.IsPrivate(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(),
		ip.IsInterfaceLocalMulticast(), ip.IsMulticast(), ip.IsUnspecified():
		return fmt.Errorf("%w: endpoint address is not public unicast", ErrDeviceInvalid)
	}
	if v4 := ip.To4(); v4 != nil && v4.Equal(net.IPv4bcast) {
		return fmt.Errorf("%w: endpoint address is not public unicast", ErrDeviceInvalid)
	}
	return nil
}

// validateDeviceKeys enforces strict base64url, the 65-byte uncompressed
// P-256 point (and that it is on the curve), and the 16-64 byte auth secret.
func validateDeviceKeys(p256dh, auth string) error {
	point, err := decodeStrictBase64URL(p256dh)
	if err != nil {
		return fmt.Errorf("%w: p256dh is not strict base64url", ErrDeviceInvalid)
	}
	if len(point) != 65 || point[0] != 0x04 {
		return fmt.Errorf("%w: p256dh must be a 65-byte uncompressed P-256 point", ErrDeviceInvalid)
	}
	if _, err := ecdh.P256().NewPublicKey(point); err != nil {
		return fmt.Errorf("%w: p256dh is not a point on P-256", ErrDeviceInvalid)
	}
	secret, err := decodeStrictBase64URL(auth)
	if err != nil {
		return fmt.Errorf("%w: auth is not strict base64url", ErrDeviceInvalid)
	}
	if len(secret) < 16 || len(secret) > 64 {
		return fmt.Errorf("%w: auth must be 16-64 bytes", ErrDeviceInvalid)
	}
	return nil
}

func decodeStrictBase64URL(raw string) ([]byte, error) {
	if raw == "" {
		return nil, errors.New("empty value")
	}
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return nil, fmt.Errorf("invalid base64url character %q", r)
		}
	}
	return base64.RawURLEncoding.DecodeString(raw)
}
