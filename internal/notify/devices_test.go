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
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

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
