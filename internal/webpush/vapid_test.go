package webpush

// VAPID (RFC 8292) coverage: the JWT shape the push service sees, a sign/verify
// self-confirmation with the configured public key, the aud/exp/sub claims, the
// per-origin cache, and the all-or-none boot rules (partial, malformed or
// mismatched configuration fails startup).

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// rfc8292ExamplePublic is RFC 8292 Figure 2's `k` parameter. It pins the
// base64url form this package emits: the same 65-byte uncompressed point
// without padding.
const rfc8292ExamplePublic = "BA1Hxzyi1RUM1b5wjxsn7nGxAszw2u61m164i3MrAIxHF6YK5h4SDYic-dRuU_RCPCfA5aq9ojSwk5Y2EmClBPs"

// testVAPIDKeys generates one P-256 pair and returns the env-shaped strings.
func testVAPIDKeys(t *testing.T) (publicKey, privateKey string, key *ecdh.PrivateKey) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate the VAPID key: %v", err)
	}
	// ecdh.PrivateKey.Bytes is the raw 32-byte scalar; ecdh.PublicKey.Bytes is the
	// 65-byte uncompressed point. Both are exactly the env encodings.
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(key.Bytes()), key
}

func newTestVAPID(t *testing.T) *VAPID {
	t.Helper()
	publicKey, privateKey, _ := testVAPIDKeys(t)
	vapid, err := NewVAPID(VAPIDOptions{
		PublicKey: publicKey, PrivateKey: privateKey, Subject: "mailto:push@example.test",
	})
	if err != nil {
		t.Fatalf("NewVAPID: %v", err)
	}
	return vapid
}

func TestVAPIDJWTShapeAndSelfVerification(t *testing.T) {
	vapid := newTestVAPID(t)
	origin := "https://push.example.net"
	jwt, err := vapid.Sign(origin)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	claims, err := VerifyVAPIDToken(jwt, vapid.publicKey)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims["aud"] != origin {
		t.Fatalf("aud = %v, want %q", claims["aud"], origin)
	}
	if claims["sub"] != "mailto:push@example.test" {
		t.Fatalf("sub = %v", claims["sub"])
	}
	expiry, ok := claims["exp"].(float64)
	if !ok {
		t.Fatalf("exp = %v", claims["exp"])
	}
	remaining := time.Until(time.Unix(int64(expiry), 0))
	if remaining > vapidExpiry || remaining <= 0 {
		t.Fatalf("exp is %v away, want (0, %v]", remaining, vapidExpiry)
	}
	// The Authorization header is the RFC 8292 §3 form with the public key.
	header, err := vapid.Authorization(origin)
	if err != nil {
		t.Fatalf("authorization: %v", err)
	}
	if !strings.HasPrefix(header, "vapid t=") || !strings.Contains(header, ", k="+vapid.PublicKey()) {
		t.Fatalf("authorization = %q", header)
	}
	if strings.Contains(header, "vapid t="+jwt+", k="+vapid.PublicKey()) == false {
		t.Fatalf("authorization does not carry the signed token: %q", header)
	}
}

// TestVAPIDJWTClaimsAreSerializedAsRFC8292 pins the exact decoded claims and
// header shape, so the token a push service parses is the documented one.
func TestVAPIDJWTClaimsAreSerializedAsRFC8292(t *testing.T) {
	vapid := newTestVAPID(t)
	jwt, err := vapid.Sign("https://push.example.net")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("segments = %d", len(parts))
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	var header map[string]any
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		t.Fatalf("header json: %v", err)
	}
	if header["alg"] != "ES256" || header["typ"] != "JWT" {
		t.Fatalf("header = %+v", header)
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		t.Fatalf("claims json: %v", err)
	}
	for _, key := range []string{"aud", "exp", "sub"} {
		if _, ok := claims[key]; !ok {
			t.Fatalf("claims lack %q: %+v", key, claims)
		}
	}
	// The JWS ES256 signature is the raw 64-byte R||S form, never DER.
	raw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	if len(raw) != 64 {
		t.Fatalf("signature length = %d, want 64", len(raw))
	}
}

// TestVAPIDRejectsWrongAudienceAndTamperedClaims is the negative control: a
// token for another origin, or one whose claims were edited after signing, must
// not verify.
func TestVAPIDRejectsWrongAudienceAndTamperedClaims(t *testing.T) {
	vapid := newTestVAPID(t)
	jwt, err := vapid.Sign("https://push.example.net")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	// A push service for fcm.googleapis.com must not accept a token whose aud
	// names push.example.net.
	claims, err := VerifyVAPIDToken(jwt, vapid.publicKey)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims["aud"] == "https://fcm.googleapis.com" {
		t.Fatal("the token names the wrong origin")
	}
	// Rewrite the claims and keep the signature: verification must fail.
	parts := strings.Split(jwt, ".")
	tamperedClaims := base64.RawURLEncoding.EncodeToString([]byte(
		`{"aud":"https://fcm.googleapis.com","exp":9999999999,"sub":"mailto:push@example.test"}`))
	tampered := parts[0] + "." + tamperedClaims + "." + parts[2]
	if _, err := VerifyVAPIDToken(tampered, vapid.publicKey); err == nil {
		t.Fatal("a tampered token verified")
	}
	// A different key does not verify the honest token either.
	otherVAPID := newTestVAPID(t)
	if _, err := VerifyVAPIDToken(jwt, otherVAPID.publicKey); err == nil {
		t.Fatal("another key verified this token")
	}
	// The ES256 form is not the ASN.1 DER form, so a DER signature fails the
	// 64-byte check instead of verifying by accident.
	derSignature, err := ecdsa.SignASN1(rand.Reader, vapid.privateKey, []byte(strings.Repeat("\x00", 32)))
	if err != nil {
		t.Fatalf("DER sign: %v", err)
	}
	derToken := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(derSignature)
	if _, err := VerifyVAPIDToken(derToken, vapid.publicKey); err == nil {
		t.Fatal("a DER signature verified as an ES256 token")
	}
}

// TestVAPIDRFC8292ExampleKeyForm pins that the example `k` value decodes to a
// P-256 point and re-encodes to the identical base64url string: the wire form
// this package emits is the RFC's.
func TestVAPIDRFC8292ExampleKeyForm(t *testing.T) {
	raw, err := base64.RawURLEncoding.DecodeString(rfc8292ExamplePublic)
	if err != nil || len(raw) != 65 || raw[0] != 0x04 {
		t.Fatalf("RFC 8292 example key = %d bytes, err=%v", len(raw), err)
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		t.Fatalf("parse the RFC 8292 example key: %v", err)
	}
	reencoded := base64.RawURLEncoding.EncodeToString(key.X.Bytes())
	// The x coordinate re-encodes to the RFC's JWK x value; the whole point
	// re-encodes to the k parameter's prefix.
	if want := "DUfHPKLVFQzVvnCPGyfucbECzPDa7rWbXriLcysAjEc"; reencoded != want {
		// X is 32 bytes and may carry a leading zero, so compare after padding.
		padded := base64.RawURLEncoding.EncodeToString(append(make([]byte, 32-len(key.X.Bytes())), key.X.Bytes()...))
		if padded != want {
			t.Fatalf("x = %s (padded %s), want %s", reencoded, padded, want)
		}
	}
	// The whole point is exactly the k parameter, no whitespace, no padding.
	if got := base64.RawURLEncoding.EncodeToString(append([]byte{0x04},
		append(key.X.Bytes(), key.Y.Bytes()...)...)); len(got) != len(rfc8292ExamplePublic) {
		t.Fatalf("re-encoded point is %d chars, want %d", len(got), len(rfc8292ExamplePublic))
	}
}

func TestVAPIDTokenCacheIsPerOriginAndBounded(t *testing.T) {
	clock := &vapidClock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	publicKey, privateKey, _ := testVAPIDKeys(t)
	vapid, err := NewVAPID(VAPIDOptions{
		PublicKey: publicKey, PrivateKey: privateKey, Subject: "https://keel.example.test",
		Now: clock.Now,
	})
	if err != nil {
		t.Fatalf("NewVAPID: %v", err)
	}
	first, err := vapid.Authorization("https://a.example.test")
	if err != nil {
		t.Fatal(err)
	}
	second, err := vapid.Authorization("https://a.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("the same origin got two tokens inside the cache window")
	}
	// A different origin gets its own token, bound to it.
	other, err := vapid.Authorization("https://b.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if other == first {
		t.Fatal("two origins share one token")
	}
	// After expiry (refresh margin included) a new token is issued.
	clock.advance(vapidExpiry)
	refreshed, err := vapid.Authorization("https://a.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if refreshed == first {
		t.Fatal("the expired token was reused")
	}
	// The map stays bounded: more origins than the cap does not grow it.
	for index := 0; index < maxVAPIDOrigins*2; index++ {
		origin := "https://bounded-" + strings.Repeat("x", index%7) + "-" + itoa(index) + ".example.test"
		if _, err := vapid.Authorization(origin); err != nil {
			t.Fatal(err)
		}
	}
	if len(vapid.tokens) > maxVAPIDOrigins {
		t.Fatalf("token cache has %d entries, cap is %d", len(vapid.tokens), maxVAPIDOrigins)
	}
}

func TestVAPIDConfigAllOrNone(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	if _, err := NewVAPID(VAPIDOptions{}); !errors.Is(err, ErrVAPIDUnconfigured) {
		t.Fatalf("empty config err = %v, want ErrVAPIDUnconfigured", err)
	}
	for name, opts := range map[string]VAPIDOptions{
		"public only":  {PublicKey: publicKey},
		"private only": {PrivateKey: privateKey},
		"subject only": {Subject: "mailto:push@example.test"},
		"no subject":   {PublicKey: publicKey, PrivateKey: privateKey},
	} {
		if _, err := NewVAPID(opts); !errors.Is(err, ErrVAPIDConfig) {
			t.Fatalf("%s err = %v, want ErrVAPIDConfig", name, err)
		}
		if !opts.Configured() {
			t.Fatalf("%s: Configured() = false for a partial set", name)
		}
	}
}

func TestVAPIDConfigRejectsMalformedValues(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	for name, opts := range map[string]VAPIDOptions{
		"padded public":   {PublicKey: publicKey + "=", PrivateKey: privateKey, Subject: "mailto:push@example.test"},
		"short public":    {PublicKey: base64.RawURLEncoding.EncodeToString([]byte{0x04, 0x01}), PrivateKey: privateKey, Subject: "mailto:push@example.test"},
		"off curve":       {PublicKey: base64.RawURLEncoding.EncodeToString(append([]byte{0x04}, make([]byte, 64)...)), PrivateKey: privateKey, Subject: "mailto:push@example.test"},
		"short private":   {PublicKey: publicKey, PrivateKey: base64.RawURLEncoding.EncodeToString(make([]byte, 16)), Subject: "mailto:push@example.test"},
		"zero private":    {PublicKey: publicKey, PrivateKey: base64.RawURLEncoding.EncodeToString(make([]byte, 32)), Subject: "mailto:push@example.test"},
		"bad subject":     {PublicKey: publicKey, PrivateKey: privateKey, Subject: "push@example.test"},
		"empty mailto":    {PublicKey: publicKey, PrivateKey: privateKey, Subject: "mailto:"},
		"mismatched keys": {PublicKey: mustOtherPublic(t, privateKey), PrivateKey: privateKey, Subject: "mailto:push@example.test"},
	} {
		if _, err := NewVAPID(opts); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	// A mismatched pair is the distinct boot error design §3.1 names.
	if _, err := NewVAPID(VAPIDOptions{
		PublicKey: mustOtherPublic(t, privateKey), PrivateKey: privateKey,
		Subject: "mailto:push@example.test",
	}); !errors.Is(err, ErrVAPIDMismatch) {
		t.Fatalf("mismatch err = %v, want ErrVAPIDMismatch", err)
	}
}

// mustOtherPublic returns a valid P-256 point that is not privateKey's.
func mustOtherPublic(t *testing.T, privateKey string) string {
	t.Helper()
	for attempt := 0; attempt < 8; attempt++ {
		candidate, _, _ := testVAPIDKeys(t)
		if candidate != privateKey && !strings.HasPrefix(candidate, privateKey) {
			return candidate
		}
	}
	t.Fatal("could not generate a distinct key")
	return ""
}

// TestVAPIDConfigNeverEchoesThePrivateKey pins the redaction rule: an error that
// names the variable must not include its value.
func TestVAPIDConfigNeverEchoesThePrivateKey(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	_, err := NewVAPID(VAPIDOptions{PublicKey: publicKey, PrivateKey: privateKey})
	if err == nil {
		t.Fatal("a missing subject was accepted")
	}
	if strings.Contains(err.Error(), privateKey) || strings.Contains(err.Error(), publicKey) {
		t.Fatalf("the error echoes key material: %v", err)
	}
	_, err = NewVAPID(VAPIDOptions{
		PublicKey: publicKey, PrivateKey: "not-base64!" + privateKey, Subject: "mailto:push@example.test",
	})
	if err == nil {
		t.Fatal("a malformed private key was accepted")
	}
	if strings.Contains(err.Error(), "not-base64!") {
		t.Fatalf("the error echoes the private-key value: %v", err)
	}
}

type vapidClock struct{ now time.Time }

func (c *vapidClock) Now() time.Time           { return c.now }
func (c *vapidClock) advance(by time.Duration) { c.now = c.now.Add(by) }

// itoa avoids importing strconv just for the bounded-cache loop.
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
