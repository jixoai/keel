package notify

// Subscription validation coverage for change keel-notify-devices #349 stage 1.
// The validators are the gate before the store write; a rejected request must
// not create a row, and the error must not echo the endpoint or the keys.

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// fakeDeviceStore records upserts so a test can assert that a rejected
// subscription never reached the store. The delivery-target methods (stage 3)
// report the configured active list and record gone writes.
type fakeDeviceStore struct {
	upserted []store.NotificationDeviceRecord
	listed   []store.NotificationDeviceRecord
	active   []store.NotificationDeviceRecord
	gone     []string
}

func (f *fakeDeviceStore) UpsertNotificationDevice(_ context.Context, record store.NotificationDeviceRecord) (store.NotificationDeviceRecord, error) {
	f.upserted = append(f.upserted, record)
	return record, nil
}

func (f *fakeDeviceStore) ListNotificationDevices(context.Context, uuid.UUID, uuid.UUID,
	bool, *store.NotificationDeviceCursor, int) ([]store.NotificationDeviceRecord, string, error) {
	return f.listed, "", nil
}

func (f *fakeDeviceStore) DisableNotificationDevice(context.Context, uuid.UUID, uuid.UUID,
	string, time.Time, string) (store.NotificationDeviceRecord, error) {
	return store.NotificationDeviceRecord{}, store.ErrNotFound
}

func (f *fakeDeviceStore) ListActiveNotificationDevices(context.Context, uuid.UUID, uuid.UUID) ([]store.NotificationDeviceRecord, error) {
	return f.active, nil
}

func (f *fakeDeviceStore) MarkNotificationDeviceGone(_ context.Context, _ uuid.UUID, deviceID string, _ time.Time) error {
	f.gone = append(f.gone, deviceID)
	return nil
}

func validDeviceSubscription(t *testing.T) DeviceSubscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return DeviceSubscription{
		DeviceID:  "device-a",
		Platform:  "web",
		Label:     "Chrome on macOS",
		UserAgent: "Mozilla/5.0",
		Endpoint:  "https://1.1.1.1/push/abc",
		P256DH:    base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 16)),
	}
}

func TestValidateDeviceSubscriptionAcceptsAValidRequest(t *testing.T) {
	sub, err := ValidateDeviceSubscription(context.Background(), validDeviceSubscription(t))
	if err != nil {
		t.Fatalf("valid subscription rejected: %v", err)
	}
	if sub.Platform != "web" {
		t.Fatalf("platform = %q", sub.Platform)
	}
}

func TestValidateDeviceSubscriptionDefaultsPlatform(t *testing.T) {
	sub := validDeviceSubscription(t)
	sub.Platform = ""
	validated, err := ValidateDeviceSubscription(context.Background(), sub)
	if err != nil {
		t.Fatalf("default platform rejected: %v", err)
	}
	if validated.Platform != "web" {
		t.Fatalf("default platform = %q, want web", validated.Platform)
	}
}

func TestValidateDeviceSubscriptionRejectsBadDeviceIDs(t *testing.T) {
	for _, deviceID := range []string{
		"",
		strings.Repeat("a", 129),
		"device\nid",
		"device\x00id",
	} {
		sub := validDeviceSubscription(t)
		sub.DeviceID = deviceID
		if _, err := ValidateDeviceSubscription(context.Background(), sub); !errors.Is(err, ErrDeviceInvalid) {
			t.Fatalf("deviceId %q err = %v, want ErrDeviceInvalid", deviceID, err)
		}
	}
	// Exactly 128 bytes is allowed.
	sub := validDeviceSubscription(t)
	sub.DeviceID = strings.Repeat("a", 128)
	if _, err := ValidateDeviceSubscription(context.Background(), sub); err != nil {
		t.Fatalf("128-byte deviceId rejected: %v", err)
	}
}

func TestValidateDeviceSubscriptionRejectsUnknownPlatform(t *testing.T) {
	sub := validDeviceSubscription(t)
	sub.Platform = "toaster"
	if _, err := ValidateDeviceSubscription(context.Background(), sub); !errors.Is(err, ErrDeviceInvalid) {
		t.Fatalf("platform err = %v", err)
	}
}

func TestValidateDeviceSubscriptionRejectsOverlongLabelAndUserAgent(t *testing.T) {
	sub := validDeviceSubscription(t)
	sub.Label = strings.Repeat("x", 121)
	if _, err := ValidateDeviceSubscription(context.Background(), sub); !errors.Is(err, ErrDeviceInvalid) {
		t.Fatalf("label err = %v", err)
	}
	sub = validDeviceSubscription(t)
	sub.UserAgent = strings.Repeat("x", 513)
	if _, err := ValidateDeviceSubscription(context.Background(), sub); !errors.Is(err, ErrDeviceInvalid) {
		t.Fatalf("userAgent err = %v", err)
	}
	// The 120/512 boundaries are inclusive.
	sub = validDeviceSubscription(t)
	sub.Label = strings.Repeat("x", 120)
	sub.UserAgent = strings.Repeat("x", 512)
	if _, err := ValidateDeviceSubscription(context.Background(), sub); err != nil {
		t.Fatalf("boundary label/userAgent rejected: %v", err)
	}
}

func TestValidateDeviceSubscriptionRejectsUnsafeEndpoints(t *testing.T) {
	for name, endpoint := range map[string]string{
		"http":            "http://1.1.1.1/push",
		"no host":         "https:///push",
		"userinfo":        "https://user:pass@1.1.1.1/push",
		"fragment":        "https://1.1.1.1/push#frag",
		"loopback v4":     "https://127.0.0.1/push",
		"loopback v6":     "https://[::1]/push",
		"private 10/8":    "https://10.1.2.3/push",
		"private 192.168": "https://192.168.1.9/push",
		"link-local":      "https://169.254.169.254/push",
		"unique local v6": "https://[fc00::1]/push",
		"unspecified":     "https://0.0.0.0/push",
		"mapped loopback": "https://[::ffff:127.0.0.1]/push",
	} {
		sub := validDeviceSubscription(t)
		sub.Endpoint = endpoint
		_, err := ValidateDeviceSubscription(context.Background(), sub)
		if !errors.Is(err, ErrDeviceInvalid) {
			t.Fatalf("%s endpoint %q err = %v, want ErrDeviceInvalid", name, endpoint, err)
		}
		// The validation error is logged/returned; it must not echo the URL.
		if err != nil && strings.Contains(err.Error(), "push") {
			t.Fatalf("%s error echoed the endpoint: %v", name, err)
		}
	}
}

func TestValidateDeviceSubscriptionRejectsBadKeys(t *testing.T) {
	valid := validDeviceSubscription(t)
	key := valid.P256DH
	auth := valid.Auth

	cases := map[string]struct {
		p256dh string
		auth   string
	}{
		"empty p256dh":        {"", auth},
		"padded p256dh":       {key + "=", auth},
		"standard alphabet":   {"+/" + key[2:], auth},
		"short point":         {base64.RawURLEncoding.EncodeToString([]byte{0x04, 0x01}), auth},
		"missing 0x04":        {base64.RawURLEncoding.EncodeToString(append([]byte{0x05}, make([]byte, 64)...)), auth},
		"off curve":           {base64.RawURLEncoding.EncodeToString(append([]byte{0x04}, make([]byte, 64)...)), auth},
		"auth empty":          {key, ""},
		"auth short":          {key, base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 15))},
		"auth long":           {key, base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 65))},
		"auth standard b64":   {key, "+/" + auth[2:]},
		"auth with newline":   {key, auth[:4] + "\n" + auth[4:]},
		"p256dh control char": {key[:4] + "\t" + key[4:], auth},
	}
	for name, tc := range cases {
		sub := validDeviceSubscription(t)
		sub.P256DH, sub.Auth = tc.p256dh, tc.auth
		if _, err := ValidateDeviceSubscription(context.Background(), sub); !errors.Is(err, ErrDeviceInvalid) {
			t.Fatalf("%s err = %v, want ErrDeviceInvalid", name, err)
		}
	}
	// 64-byte auth is the upper bound and accepted.
	sub := validDeviceSubscription(t)
	sub.Auth = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 64))
	if _, err := ValidateDeviceSubscription(context.Background(), sub); err != nil {
		t.Fatalf("64-byte auth rejected: %v", err)
	}
}

func TestDeviceServiceWithoutStoreAnswersUnwired(t *testing.T) {
	service := NewService(Options{Now: func() time.Time { return time.Unix(0, 0).UTC() }})
	tenant, account := uuid.New(), uuid.New()
	if _, err := service.SubscribeDevice(context.Background(), tenant, account, validDeviceSubscription(t)); !errors.Is(err, ErrDeviceStoreUnwired) {
		t.Fatalf("subscribe err = %v, want ErrDeviceStoreUnwired", err)
	}
	if _, _, err := service.ListDevices(context.Background(), tenant, account, true, nil, 20); !errors.Is(err, ErrDeviceStoreUnwired) {
		t.Fatalf("list err = %v, want ErrDeviceStoreUnwired", err)
	}
	if _, err := service.DisableDevice(context.Background(), tenant, account, "device-a"); !errors.Is(err, ErrDeviceStoreUnwired) {
		t.Fatalf("disable err = %v, want ErrDeviceStoreUnwired", err)
	}
}

func TestValidatePublicEndpointIPRejectsSpecialUseRanges(t *testing.T) {
	denied := map[string][]string{
		"ipv4": {
			"0.1.2.3",         // 0.0.0.0/8
			"10.1.2.3",        // 10/8
			"100.64.1.1",      // 100.64/10 CGNAT
			"127.0.0.1",       // loopback
			"169.254.169.254", // link-local
			"172.16.5.5",      // 172.16/12
			"192.0.0.5",       // IETF protocol assignments
			"192.0.2.5",       // TEST-NET-1
			"192.168.1.5",     // 192.168/16
			"198.18.0.5",      // benchmarking
			"198.51.100.5",    // TEST-NET-2
			"203.0.113.5",     // TEST-NET-3
			"224.0.0.5",       // multicast
			"240.0.0.5",       // reserved
			"255.255.255.255", // broadcast
		},
		"ipv6": {
			"::",                // unspecified
			"::1",               // loopback
			"fc00::1",           // ULA
			"fd12:3456:789a::1", // ULA
			"fe80::1",           // link-local
			"fec0::1",           // site-local
			"2001:db8::1",       // documentation
			"ff02::1",           // multicast
			"64:ff9b::a00:1",    // NAT64 well-known prefix
			"64:ff9b:1::a00:1",  // NAT64 local-use prefix
			"2002:a00:1::1",     // 6to4 embedding 10.0.0.1
			"2002:808:808::1",   // 6to4 is refused as a form even with a public v4
			"2001::1",           // Teredo
			"::a00:1",           // IPv4-compatible 10.0.0.1
			"::ffff:0:a00:1",    // IPv4-translated (RFC 2765) 10.0.0.1
			"::ffff:127.0.0.1",  // IPv4-mapped loopback
			"::ffff:10.0.0.1",   // IPv4-mapped private
		},
	}
	for family, addresses := range denied {
		for _, raw := range addresses {
			ip := net.ParseIP(raw)
			if ip == nil {
				t.Fatalf("%s sample %q does not parse", family, raw)
			}
			if err := validatePublicEndpointIP(ip); !errors.Is(err, ErrDeviceInvalid) {
				t.Fatalf("%s %s err = %v, want ErrDeviceInvalid", family, raw, err)
			}
		}
	}
	for _, raw := range []string{
		"1.1.1.1", "8.8.8.8", "2606:4700::1111", "2001:4860:4860::8888",
	} {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("public sample %q does not parse", raw)
		}
		if err := validatePublicEndpointIP(ip); err != nil {
			t.Fatalf("public %s rejected: %v", raw, err)
		}
	}
}

func TestValidateDeviceSubscriptionRejectsNonDefaultPort(t *testing.T) {
	for _, endpoint := range []string{
		"https://1.1.1.1:8443/push",
		"https://example.com:8443/push",
		"https://1.1.1.1:80/push",
	} {
		sub := validDeviceSubscription(t)
		sub.Endpoint = endpoint
		if _, err := ValidateDeviceSubscription(context.Background(), sub); !errors.Is(err, ErrDeviceInvalid) {
			t.Fatalf("endpoint %q err = %v, want ErrDeviceInvalid", endpoint, err)
		}
	}
	// An explicit 443 is the same as the default and is accepted.
	sub := validDeviceSubscription(t)
	sub.Endpoint = "https://1.1.1.1:443/push"
	if _, err := ValidateDeviceSubscription(context.Background(), sub); err != nil {
		t.Fatalf("explicit 443 rejected: %v", err)
	}
}

func TestSubscribeDeviceUsesInjectedResolver(t *testing.T) {
	cases := []struct {
		name      string
		answers   []string
		lookupErr error
		rejected  bool
	}{
		{name: "private answer", answers: []string{"10.0.0.1"}, rejected: true},
		{name: "public answer", answers: []string{"1.1.1.1"}},
		{name: "mixed answer", answers: []string{"1.1.1.1", "10.0.0.1"}, rejected: true},
		{name: "resolver error", lookupErr: errors.New("dns is down"), rejected: true},
		{name: "empty answer", rejected: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			devices := &fakeDeviceStore{}
			lookedUp := ""
			service := NewService(Options{
				Devices: devices,
				ResolveEndpointHost: func(_ context.Context, host string) ([]net.IPAddr, error) {
					lookedUp = host
					if tc.lookupErr != nil {
						return nil, tc.lookupErr
					}
					addresses := make([]net.IPAddr, 0, len(tc.answers))
					for _, raw := range tc.answers {
						addresses = append(addresses, net.IPAddr{IP: net.ParseIP(raw)})
					}
					return addresses, nil
				},
				Now: func() time.Time { return time.Unix(0, 0).UTC() },
			})
			sub := validDeviceSubscription(t)
			sub.Endpoint = "https://push.example.test/push/abc"
			_, err := service.SubscribeDevice(context.Background(), uuid.New(), uuid.New(), sub)
			if lookedUp != "push.example.test" {
				t.Fatalf("resolver saw %q, want the endpoint host", lookedUp)
			}
			if tc.rejected {
				if !errors.Is(err, ErrDeviceInvalid) {
					t.Fatalf("err = %v, want ErrDeviceInvalid", err)
				}
				if len(devices.upserted) != 0 {
					t.Fatalf("rejected subscription wrote %d rows", len(devices.upserted))
				}
				return
			}
			if err != nil {
				t.Fatalf("public answer rejected: %v", err)
			}
			if len(devices.upserted) != 1 {
				t.Fatalf("upserted %d rows, want 1", len(devices.upserted))
			}
		})
	}
}

// fakePresence is the hub stand-in for the management list projection.
type fakePresence struct {
	online map[string]bool
}

func devicePresenceKey(tenantID, accountID uuid.UUID, deviceID string) string {
	return tenantID.String() + ":" + accountID.String() + ":" + deviceID
}

func (f *fakePresence) DeviceOnline(tenantID, accountID uuid.UUID, deviceID string) bool {
	return f.online[devicePresenceKey(tenantID, accountID, deviceID)]
}

func TestListDevicesProjectsPresenceOnline(t *testing.T) {
	tenant, account, otherAccount := uuid.New(), uuid.New(), uuid.New()
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	devices := &fakeDeviceStore{listed: []store.NotificationDeviceRecord{
		{TenantID: tenant, AccountID: account, DeviceID: "device-a",
			Platform: "web", CreatedAt: base, LastSeenAt: base},
		{TenantID: tenant, AccountID: otherAccount, DeviceID: "device-b",
			Platform: "web", CreatedAt: base, LastSeenAt: base},
	}}
	presence := &fakePresence{online: map[string]bool{
		devicePresenceKey(tenant, account, "device-a"): true,
	}}
	service := NewService(Options{Devices: devices, Presence: presence})
	views, _, err := service.ListDevices(context.Background(), tenant, uuid.Nil, true, nil, 10)
	if err != nil {
		t.Fatalf("list devices: %v", err)
	}
	if len(views) != 2 {
		t.Fatalf("views = %d, want 2", len(views))
	}
	online := map[string]bool{}
	for _, view := range views {
		online[view.DeviceID] = view.Online
	}
	if !online["device-a"] {
		t.Fatal("described device did not report online")
	}
	if online["device-b"] {
		t.Fatal("a device with no live stream reported online")
	}

	// Without a presence seam the list stays offline (the stage 1 answer).
	unwired := NewService(Options{Devices: devices})
	views, _, err = unwired.ListDevices(context.Background(), tenant, account, true, nil, 10)
	if err != nil {
		t.Fatalf("list devices without presence: %v", err)
	}
	for _, view := range views {
		if view.Online {
			t.Fatalf("device %s reported online without a presence seam", view.DeviceID)
		}
	}
}
