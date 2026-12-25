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
	"net/netip"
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
//
// The last two methods are the delivery-target path (stage 3): the active list
// is what the webpush sender fans out to, and MarkNotificationDeviceGone
// records the push service's 404/410 answer.
type DeviceStore interface {
	UpsertNotificationDevice(ctx context.Context, record store.NotificationDeviceRecord) (store.NotificationDeviceRecord, error)
	ListNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID,
		includeDisabled bool, after *store.NotificationDeviceCursor, limit int) ([]store.NotificationDeviceRecord, string, error)
	DisableNotificationDevice(ctx context.Context, tenantID, accountID uuid.UUID,
		deviceID string, at time.Time, reason string) (store.NotificationDeviceRecord, error)
	ListActiveNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID) ([]store.NotificationDeviceRecord, error)
	MarkNotificationDeviceGone(ctx context.Context, tenantID uuid.UUID, deviceID string, at time.Time) error
}

// SessionPresence is the delivery reading of the hub (stage 2's
// DeviceOnlineForSession): a device is online for this notification only when it
// has a live stream for exactly this session. Nil reports every device offline,
// which is the conservative direction (a duplicate push beats a dropped one).
type SessionPresence interface {
	DeviceOnlineForSession(tenantID, accountID, sessionID uuid.UUID, deviceID string) bool
}

// Presence is the live-connection seam (change keel-notify-devices, #349
// stage 2). The hub satisfies it; a test may substitute a fake. It is the
// session-agnostic reading for the management list: any live stream for the
// account's device makes it online.
type Presence interface {
	DeviceOnline(tenantID, accountID uuid.UUID, deviceID string) bool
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

// ListActiveNotificationDevices reads the account's delivery targets.
func (d *CoreDeviceStore) ListActiveNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID) ([]store.NotificationDeviceRecord, error) {
	return d.core.ListActiveNotificationDevices(ctx, tenantID, accountID)
}

// MarkNotificationDeviceGone records a push service 404/410 answer.
func (d *CoreDeviceStore) MarkNotificationDeviceGone(ctx context.Context, tenantID uuid.UUID, deviceID string, at time.Time) error {
	return d.core.MarkNotificationDeviceGone(ctx, tenantID, deviceID, at)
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
	validated, err := validateDeviceSubscription(ctx, sub, s.resolveEndpointHost)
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
		view := DeviceViewOf(record)
		// online is a read-time projection of the hub's live streams; it is
		// never persisted. The row's own account is authoritative for the
		// tenant-wide (?all=1) page, where accountID is uuid.Nil.
		if s.presence != nil {
			view.Online = s.presence.DeviceOnline(tenantID, record.AccountID, record.DeviceID)
		}
		views = append(views, view)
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

// EndpointResolver resolves an endpoint hostname to addresses at
// registration time. It is a seam (not a package global) so tests can exercise
// the address policy without real DNS; net.DefaultResolver.LookupIPAddr is the
// production value.
type EndpointResolver func(ctx context.Context, host string) ([]net.IPAddr, error)

func defaultEndpointResolver(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// DefaultEndpointResolver is the production resolver for callers outside this
// package (internal/webpush). A test substitutes a fake instead.
func DefaultEndpointResolver(ctx context.Context, host string) ([]net.IPAddr, error) {
	return defaultEndpointResolver(ctx, host)
}

// ValidateDeviceSubscription applies design §3.2's registration-time checks.
// It returns the normalized request (platform defaulted to web). It is the
// process-resolver entry point; SubscribeDevice passes its injected resolver
// to validateDeviceSubscription so a deployment/test can substitute DNS.
func ValidateDeviceSubscription(ctx context.Context, sub DeviceSubscription) (DeviceSubscription, error) {
	return validateDeviceSubscription(ctx, sub, defaultEndpointResolver)
}

func validateDeviceSubscription(ctx context.Context, sub DeviceSubscription, resolve EndpointResolver) (DeviceSubscription, error) {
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
	if err := validateDeviceEndpoint(ctx, sub.Endpoint, resolve); err != nil {
		return DeviceSubscription{}, err
	}
	if err := validateDeviceKeys(sub.P256DH, sub.Auth); err != nil {
		return DeviceSubscription{}, err
	}
	sub.Platform = platform
	return sub, nil
}

// ValidateDeviceID reports whether an opaque client-generated device id is
// acceptable: 1-128 bytes, valid UTF-8, no control characters. The SSE
// presence path reuses it so a header/query id cannot smuggle control data
// into logs or the registry.
func ValidateDeviceID(deviceID string) error {
	return validateDeviceID(deviceID)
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

// validateDeviceEndpoint checks that the URL is an absolute https URL on the
// default port, with no userinfo/fragment, and that every address it resolves
// to is public unicast. Literal private addresses are rejected without a DNS
// lookup. A hostname that cannot be resolved is rejected: the server cannot
// prove it is public. resolve is injectable so tests (and stage 3's
// delivery-time check) exercise the policy without the process resolver.
func validateDeviceEndpoint(ctx context.Context, endpoint string, resolve EndpointResolver) error {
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
	// Push services publish on the default https port. Refusing every other
	// explicit port keeps the SSRF surface as narrow as the scheme: a push
	// endpoint never needs to name an internal https service's port.
	if port := parsed.Port(); port != "" && port != "443" {
		return fmt.Errorf("%w: endpoint must use the default https port", ErrDeviceInvalid)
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
	if resolve == nil {
		resolve = defaultEndpointResolver
	}
	// The lookup is registration-time only. Bound it so a slow or hostile DNS
	// server cannot hold the HTTP request open indefinitely.
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addresses, err := resolve(lookupCtx, host)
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

// endpointDeniedIPv4 is the registration-time IPv4 deny table. It mirrors the
// product BFF's push endpoint policy (apps/bff/push-endpoint.mjs): special-use
// ranges are refused even when they are technically unicast, because an https
// URL to one of them is still an internal-network probe.
var endpointDeniedIPv4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("10.0.0.0/8"),      // RFC 1918
	netip.MustParsePrefix("100.64.0.0/10"),   // RFC 6598 CGNAT
	netip.MustParsePrefix("127.0.0.0/8"),     // loopback
	netip.MustParsePrefix("169.254.0.0/16"),  // link-local
	netip.MustParsePrefix("172.16.0.0/12"),   // RFC 1918
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
	netip.MustParsePrefix("192.168.0.0/16"),  // RFC 1918
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
	netip.MustParsePrefix("224.0.0.0/4"),     // multicast
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved (includes broadcast)
	netip.MustParsePrefix("255.255.255.255/32"),
}

// endpointDeniedIPv6 covers loopback/unspecified, ULA, link-local, deprecated
// site-local, documentation, multicast, and the IPv4-embedding transition
// forms. Push services never use a transition form, so refusing the whole
// prefix is stricter (and simpler) than unwrapping the embedded address.
var endpointDeniedIPv6 = []netip.Prefix{
	netip.MustParsePrefix("::/128"),          // unspecified
	netip.MustParsePrefix("::1/128"),         // loopback
	netip.MustParsePrefix("fc00::/7"),        // unique local
	netip.MustParsePrefix("fe80::/10"),       // link-local
	netip.MustParsePrefix("fec0::/10"),       // site-local (RFC 3879, deprecated)
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("ff00::/8"),        // multicast
	netip.MustParsePrefix("::/96"),           // IPv4-compatible (:: / ::1 above)
	netip.MustParsePrefix("::ffff:0:0:0/96"), // IPv4-translated (RFC 2765)
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 well-known prefix
	netip.MustParsePrefix("64:ff9b:1::/48"),  // NAT64 local-use prefix
	netip.MustParsePrefix("2002::/16"),       // 6to4 (embeds an IPv4 address)
	netip.MustParsePrefix("2001::/32"),       // Teredo
}

// validatePublicEndpointIP rejects loopback, private, reserved, link-local,
// multicast and unspecified addresses. IPv4-mapped IPv6 is unwrapped first so
// ::ffff:127.0.0.1 is judged by the IPv4 table. The function is pure and has
// no side effects: stage 3 calls it again at delivery and dial time.
func validatePublicEndpointIP(ip net.IP) error {
	notPublic := fmt.Errorf("%w: endpoint address is not public unicast", ErrDeviceInvalid)
	if v4 := ip.To4(); v4 != nil {
		address, ok := netip.AddrFromSlice(v4)
		if !ok || endpointAddressDenied(address, endpointDeniedIPv4) {
			return notPublic
		}
		return nil
	}
	address, ok := netip.AddrFromSlice(ip)
	if !ok || !address.Is6() || endpointAddressDenied(address, endpointDeniedIPv6) {
		return notPublic
	}
	return nil
}

// ValidatePublicEndpointIP is the exported address predicate. internal/webpush
// calls it before a delivery request and from its dialer, so one table decides
// both the subscribe-time and the connection-time answer.
func ValidatePublicEndpointIP(ip net.IP) error {
	return validatePublicEndpointIP(ip)
}

// ValidateDeliveryEndpoint re-applies the registration-time endpoint policy
// before a delivery attempt (design §3.2: "delivery repeats the endpoint check
// before every HTTP request"). It is the exported seam for internal/webpush; a
// subscription whose endpoint later fails validation is reported as a failed
// target, never auto-disabled.
func ValidateDeliveryEndpoint(ctx context.Context, endpoint string, resolve EndpointResolver) error {
	return validateDeviceEndpoint(ctx, endpoint, resolve)
}

func endpointAddressDenied(address netip.Addr, table []netip.Prefix) bool {
	for _, prefix := range table {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// SubscriptionKeys is the validated capability material of one push
// subscription: the user agent's uncompressed P-256 point and the shared
// authentication secret. Both are never serialized to a client.
type SubscriptionKeys struct {
	// Public is the user agent's ECDH public key (the stored `p256dh`).
	Public *ecdh.PublicKey
	// Auth is the shared authentication secret (16-64 bytes; RFC 8291 requires
	// at least 16).
	Auth []byte
}

// ParseSubscriptionKeys applies design §3.2's key rules: strict base64url, a
// 65-byte uncompressed point that lies on P-256, and a 16-64 byte auth secret.
// Subscribe and delivery share this one implementation (stage 1 validated the
// shapes; stage 3 encrypts with the same parsed values), so a key accepted at
// subscribe can never be rejected at delivery for a different reason.
func ParseSubscriptionKeys(p256dh, auth string) (SubscriptionKeys, error) {
	point, err := decodeStrictBase64URL(p256dh)
	if err != nil {
		return SubscriptionKeys{}, fmt.Errorf("%w: p256dh is not strict base64url", ErrDeviceInvalid)
	}
	if len(point) != 65 || point[0] != 0x04 {
		return SubscriptionKeys{}, fmt.Errorf("%w: p256dh must be a 65-byte uncompressed P-256 point", ErrDeviceInvalid)
	}
	publicKey, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return SubscriptionKeys{}, fmt.Errorf("%w: p256dh is not a point on P-256", ErrDeviceInvalid)
	}
	secret, err := decodeStrictBase64URL(auth)
	if err != nil {
		return SubscriptionKeys{}, fmt.Errorf("%w: auth is not strict base64url", ErrDeviceInvalid)
	}
	if len(secret) < 16 || len(secret) > 64 {
		return SubscriptionKeys{}, fmt.Errorf("%w: auth must be 16-64 bytes", ErrDeviceInvalid)
	}
	return SubscriptionKeys{Public: publicKey, Auth: secret}, nil
}

// validateDeviceKeys enforces strict base64url, the 65-byte uncompressed
// P-256 point (and that it is on the curve), and the 16-64 byte auth secret.
func validateDeviceKeys(p256dh, auth string) error {
	_, err := ParseSubscriptionKeys(p256dh, auth)
	return err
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

// DecodeStrictBase64URL is the shared strict base64url decoder (no padding, no
// standard alphabet, no whitespace). internal/webpush reuses it for VAPID keys
// and JWTs so both packages accept exactly one encoding.
func DecodeStrictBase64URL(raw string) ([]byte, error) {
	return decodeStrictBase64URL(raw)
}
