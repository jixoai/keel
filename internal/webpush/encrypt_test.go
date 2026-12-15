package webpush

// RFC 8291 Appendix A is the hard gate of the encryption path: fixed keys,
// fixed salt and fixed plaintext must produce the exact record bytes of the
// RFC. A change to the HKDF info strings, the record layout, the padding
// delimiter or the key derivation fails here instead of failing at a push
// service in production.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// hkdfExtractSHA256 and hkdfExpandSHA256 are the two HKDF primitives the
// Appendix A intermediate-value test asserts independently of
// deriveContentEncryption. They keep the RFC's own step names (extract, then
// expand) so a failure message names the step that broke.
func hkdfExtractSHA256(secret, salt []byte) ([]byte, error) {
	return hkdf.Extract(sha256.New, secret, salt)
}

func hkdfExpandSHA256(prk []byte, info string, length int) ([]byte, error) {
	return hkdf.Expand(sha256.New, prk, info, length)
}

// rfc8291Vector is Appendix A's input set.
const (
	rfc8291UserAgentPrivate = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94" +
		""
	rfc8291UserAgentPublic  = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	rfc8291AppServerPrivate = "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"
	rfc8291AppServerPublic  = "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
	rfc8291Salt             = "DGv6ra1nlYgDCS1FRnbzlw"
	rfc8291AuthSecret       = "BTBZMqHH6r4Tts7J_aSIgg"
	rfc8291Plaintext        = "V2hlbiBJIGdyb3cgdXAsIEkgd2FudCB0byBiZSBhIHdhdGVybWVsb24"
	// rfc8291Body is Section 5's Content-Length:145 body: header and ciphertext.
	rfc8291Body = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIg" +
		"Dll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	// rfc8291Ciphertext is Appendix A's ciphertext (without the 86-byte header).
	rfc8291Ciphertext = "8pfeW0KbunFT06SuDKoJH9Ql87S1QUrdirN6GcG7sFz1y1sqLgVi1VhjVkHsUoEsbI_0LpXMuGvnzQ"
	// rfc8291ECDHSecret, PRK_key, IKM, CEK and NONCE are the intermediate values
	// Appendix A pins; asserting them localizes a failure to one derivation step.
	rfc8291ECDHSecret = "kyrL1jIIOHEzg3sM2ZWRHDRB62YACZhhSlknJ672kSs"
	rfc8291PRKKey     = "Snr3JMxaHVDXHWJn5wdC52WjpCtd2EIEGBykDcZW32k"
	rfc8291IKM        = "S4lYMb_L0FxCeq0WhDx813KgSYqU26kOyzWUdsXYyrg"
	rfc8291CEK        = "oIhVW04MRdy2XN9CiKLxTg"
	rfc8291Nonce      = "4h_95klXJ5E_qnoN"
)

func mustBase64URL(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode %q: %v", encoded, err)
	}
	return raw
}

func rfc8291Options(t *testing.T) EncryptOptions {
	t.Helper()
	userAgentPublic := mustBase64URL(t, rfc8291UserAgentPublic)
	userAgentKey, err := ecdh.P256().NewPublicKey(userAgentPublic)
	if err != nil {
		t.Fatalf("user agent public key: %v", err)
	}
	appServerPrivate := mustBase64URL(t, rfc8291AppServerPrivate)
	appServerKey, err := ecdh.P256().NewPrivateKey(appServerPrivate)
	if err != nil {
		t.Fatalf("application server private key: %v", err)
	}
	return EncryptOptions{
		Keys: SubscriptionKeys{
			Public: userAgentKey,
			Auth:   mustBase64URL(t, rfc8291AuthSecret),
		},
		Salt:      mustBase64URL(t, rfc8291Salt),
		Ephemeral: appServerKey,
	}
}

// TestRFC8291AppendixAVector is the mandatory encryption gate: the whole record
// must equal Appendix A byte for byte.
func TestRFC8291AppendixAVector(t *testing.T) {
	plaintext := mustBase64URL(t, rfc8291Plaintext)
	body, err := Encrypt(plaintext, rfc8291Options(t))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	want := mustBase64URL(t, rfc8291Body)
	if !bytes.Equal(body, want) {
		t.Fatalf("record mismatch\n got %s\nwant %s", base64.RawURLEncoding.EncodeToString(body), rfc8291Body)
	}
	if len(body) != 144 {
		// 86-byte header + 58-byte ciphertext: 41 plaintext bytes, the 0x02
		// delimiter byte and the 16-byte GCM tag. Section 5's declared
		// Content-Length is 145, one more than its own base64 body decodes to;
		// the byte comparison above is the authority.
		t.Fatalf("record length = %d, want 144 (86-byte header + 58-byte ciphertext)", len(body))
	}
	// The 86-octet header Appendix A names: salt(16) | rs(4) | idlen(1) | keyid(65).
	if len(body) != 86+len(mustBase64URL(t, rfc8291Ciphertext)) {
		t.Fatal("the record is not the Appendix A header plus ciphertext")
	}
	if got := base64.RawURLEncoding.EncodeToString(body[86:]); got != rfc8291Ciphertext {
		t.Fatalf("ciphertext = %s, want %s", got, rfc8291Ciphertext)
	}
}

// TestRFC8291IntermediateValues pins each derivation step, so a failure names
// the RFC section that broke instead of only reporting a byte mismatch.
func TestRFC8291IntermediateValues(t *testing.T) {
	opts := rfc8291Options(t)
	shared, err := opts.Ephemeral.ECDH(opts.Keys.Public)
	if err != nil {
		t.Fatalf("ECDH: %v", err)
	}
	if got := base64.RawURLEncoding.EncodeToString(shared); got != rfc8291ECDHSecret {
		t.Fatalf("ecdh_secret = %s, want %s", got, rfc8291ECDHSecret)
	}
	// The two derivation steps between the ECDH secret and the content key:
	// PRK_key (HKDF extract with the auth secret) and IKM (HKDF expand with the
	// "WebPush: info" context). Asserting them separately localizes a break to
	// RFC 8291 §3.3 or §3.4 instead of only reporting a byte mismatch.
	prkKey, err := hkdfExtractSHA256(shared, opts.Keys.Auth)
	if err != nil {
		t.Fatalf("HKDF extract: %v", err)
	}
	if got := base64.RawURLEncoding.EncodeToString(prkKey); got != rfc8291PRKKey {
		t.Fatalf("PRK_key = %s, want %s", got, rfc8291PRKKey)
	}
	userAgentPublic := opts.Keys.Public.Bytes()
	appServerPublic := opts.Ephemeral.PublicKey().Bytes()
	keyInfo := append(append([]byte("WebPush: info\x00"), userAgentPublic...), appServerPublic...)
	ikm, err := hkdfExpandSHA256(prkKey, string(keyInfo), 32)
	if err != nil {
		t.Fatalf("HKDF expand: %v", err)
	}
	if got := base64.RawURLEncoding.EncodeToString(ikm); got != rfc8291IKM {
		t.Fatalf("IKM = %s, want %s", got, rfc8291IKM)
	}
	cek, nonce, err := deriveContentEncryption(shared, opts.Keys, opts.Ephemeral.PublicKey(), opts.Salt)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if got := base64.RawURLEncoding.EncodeToString(cek); got != rfc8291CEK {
		t.Fatalf("CEK = %s, want %s", got, rfc8291CEK)
	}
	if got := base64.RawURLEncoding.EncodeToString(nonce); got != rfc8291Nonce {
		t.Fatalf("NONCE = %s, want %s", got, rfc8291Nonce)
	}
}

// TestDecryptRoundTrips proves the sender's output is what a user agent can
// decrypt with its own private key: the receiver half of RFC 8291 §3.1/§3.4 is
// implemented here as an independent check (a push service never decrypts, so
// nothing in production exercises this direction).
func TestDecryptRoundTrips(t *testing.T) {
	for _, plaintext := range []string{
		`{"notificationId":"n","sessionId":"s","text":"a task needs you"}`,
		`{"text":"` + strings.Repeat("水", 300) + `"}`,
	} {
		device := newReceiver(t)
		body, err := Encrypt([]byte(plaintext), EncryptOptions{Keys: device.keys})
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		decoded, err := device.decrypt(body)
		if err != nil {
			t.Fatalf("decrypt: %v", err)
		}
		if string(decoded) != plaintext {
			t.Fatalf("round trip mismatch\n got %q\nwant %q", decoded, plaintext)
		}
	}
}

// receiver is one user agent: its private key, its parsed subscription keys and
// the RFC 8291 record parser.
type receiver struct {
	private *ecdh.PrivateKey
	keys    SubscriptionKeys
}

func newReceiver(t *testing.T) receiver {
	t.Helper()
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate the user agent key: %v", err)
	}
	auth := make([]byte, 16)
	for index := range auth {
		auth[index] = byte(index + 1)
	}
	return receiver{private: private, keys: SubscriptionKeys{Public: private.PublicKey(), Auth: auth}}
}

func (r receiver) decrypt(body []byte) ([]byte, error) {
	if len(body) < 86 {
		return nil, fmt.Errorf("record is shorter than its 86-byte header: %d", len(body))
	}
	salt := body[:16]
	if recordSize := binary.BigEndian.Uint32(body[16:20]); recordSize != 4096 {
		return nil, fmt.Errorf("record size = %d, want 4096", recordSize)
	}
	keyIDLength := body[20]
	if keyIDLength != 65 {
		return nil, fmt.Errorf("keyid length = %d, want 65", keyIDLength)
	}
	headerLength := 21 + int(keyIDLength)
	appServerPublic, err := ecdh.P256().NewPublicKey(body[21:headerLength])
	if err != nil {
		return nil, err
	}
	shared, err := r.private.ECDH(appServerPublic)
	if err != nil {
		return nil, err
	}
	cek, nonce, err := deriveContentEncryption(shared, r.keys, appServerPublic, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, nonce, body[headerLength:], nil)
	if err != nil {
		return nil, err
	}
	if len(plaintext) == 0 || plaintext[len(plaintext)-1] != paddingDelimiter {
		return nil, fmt.Errorf("missing padding delimiter 0x02")
	}
	return plaintext[:len(plaintext)-1], nil
}

// generateSubscriptionKeys builds a fresh user-agent key pair in the parsed
// form the sender consumes.
func generateSubscriptionKeys(t *testing.T) (SubscriptionKeys, error) {
	t.Helper()
	return newReceiver(t).keys, nil
}

func TestPayloadTruncationStaysUnderTheCapAndValidUTF8(t *testing.T) {
	text := strings.Repeat("需要处理的紧急任务", 900) // well over 3072 bytes
	raw, payload, err := marshalPayload(Payload{
		NotificationID: "b7d1c2a4-0000-0000-0000-000000000000",
		SessionID:      "bbbbbbbb-2222-2222-2222-222222222222",
		Title:          "任务需要你",
		Text:           text,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if len(raw) > maxPlaintext {
		t.Fatalf("payload is %d bytes, over the %d cap", len(raw), maxPlaintext)
	}
	if !payload.Truncated {
		t.Fatal("a truncated payload must say so")
	}
	if !utf8.Valid(raw) {
		t.Fatal("the truncated payload is not valid UTF-8")
	}
	if !strings.HasSuffix(payload.Text, truncationSuffix) {
		t.Fatalf("truncated text does not end in the marker: %q", payload.Text[len(payload.Text)-8:])
	}
	// A payload that fits is never marked truncated.
	small, smallPayload, err := marshalPayload(Payload{
		NotificationID: "b7d1c2a4-0000-0000-0000-000000000000",
		SessionID:      "bbbbbbbb-2222-2222-2222-222222222222",
		Text:           "short",
	})
	if err != nil {
		t.Fatalf("marshal small: %v", err)
	}
	if len(small) > maxPlaintext || smallPayload.Truncated {
		t.Fatalf("small payload = %d bytes truncated=%v", len(small), smallPayload.Truncated)
	}
}

func TestEncryptRejectsBadInputs(t *testing.T) {
	keys, err := generateSubscriptionKeys(t)
	if err != nil {
		t.Fatal(err)
	}
	long := make([]byte, maxPlaintext+1)
	for index := range long {
		long[index] = 'a'
	}
	for name, tc := range map[string]struct {
		payload string
		opts    EncryptOptions
	}{
		"no keys":      {payload: `{"text":"x"}`, opts: EncryptOptions{}},
		"short auth":   {payload: `{"text":"x"}`, opts: EncryptOptions{Keys: SubscriptionKeys{Public: keys.Public, Auth: []byte{1}}}},
		"oversize":     {payload: string(long), opts: EncryptOptions{Keys: keys}},
		"invalid utf8": {payload: string([]byte{0xff, 0xfe}), opts: EncryptOptions{Keys: keys}},
		"bad salt":     {payload: `{"text":"x"}`, opts: EncryptOptions{Keys: keys, Salt: []byte{1, 2, 3}}},
	} {
		if _, err := Encrypt([]byte(tc.payload), tc.opts); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

func TestParseKeysRejectsBadMaterial(t *testing.T) {
	valid, err := generateSubscriptionKeys(t)
	if err != nil {
		t.Fatal(err)
	}
	point := base64.RawURLEncoding.EncodeToString(valid.Public.Bytes())
	auth := base64.RawURLEncoding.EncodeToString(valid.Auth)
	for name, tc := range map[string]struct{ p256dh, auth string }{
		"empty":        {"", auth},
		"padded":       {point + "=", auth},
		"standard b64": {"+/" + point[2:], auth},
		"short point":  {base64.RawURLEncoding.EncodeToString([]byte{0x04, 0x01}), auth},
		"off curve":    {base64.RawURLEncoding.EncodeToString(append([]byte{0x04}, make([]byte, 64)...)), auth},
		"auth short":   {point, base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 15))},
		"auth long":    {point, base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 65))},
	} {
		if _, err := ParseKeys(tc.p256dh, tc.auth); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	// The 16-byte and 64-byte auth bounds are accepted.
	for _, length := range []int{16, 64} {
		if _, err := ParseKeys(point, base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, length))); err != nil {
			t.Fatalf("%d-byte auth rejected: %v", length, err)
		}
	}
}
