// RFC 8291 `aes128gcm` payload encryption.
//
// The record layout (RFC 8188 §2.1) is:
//
//   salt (16 bytes) | rs (4 bytes, big-endian) | idlen (1 byte) | keyid (idlen bytes) | ciphertext
//
// For Web Push the keyid is the application server's uncompressed P-256
// public key (65 bytes) and rs is 4096, so the header is 86 bytes. The
// plaintext is the JSON payload with a 0x02 padding delimiter appended
// (RFC 8188 §2: the last record is padded with a delimiter, not zeros).
//
// Key derivation (RFC 8291 §3.3/§3.4):
//
//	ecdh_secret = ECDH(as_private, ua_public)
//	PRK_key     = HKDF-Extract(salt=auth_secret, IKM=ecdh_secret)
//	IKM         = HKDF-Expand(PRK_key, info="WebPush: info" || 0x00 || ua_public || as_public, L=32)
//	PRK         = HKDF-Extract(salt=salt, IKM=IKM)
//	CEK         = HKDF-Expand(PRK, info="Content-Encoding: aes128gcm" || 0x00, L=16)
//	NONCE       = HKDF-Expand(PRK, info="Content-Encoding: nonce" || 0x00, L=12)
//
// Appendix A of RFC 8291 is a required unit test (encrypt_test.go), so the
// derivation cannot silently drift.

package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	// recordSize is the RFC 8188 record size Web Push uses (4096).
	recordSize = 4096
	// saltLength is the per-message salt length.
	saltLength = 16
	// ceKeyLength and nonceLength are the aes128gcm key and nonce sizes.
	ceKeyLength = 16
	nonceLength = 12
	// paddingDelimiter is the RFC 8188 §2 last-record padding delimiter. A
	// value other than 0x02 must make the receiver discard the message.
	paddingDelimiter = 0x02
	// maxPlaintext is design §3.3's cap: the JSON payload never exceeds 3072
	// bytes so the encrypted record stays under the 4 KiB push-service limit.
	maxPlaintext = 3072
	// truncationSuffix is appended when the text was cut, so the receiver can
	// tell a complete message from a shortened one even without the flag.
	truncationSuffix = "…"
)

// Web Push key-derivation info strings (RFC 8291 §3.3/§3.4). The trailing
// 0x00 is the RFC 8188 context separator; the byte must be present.
const (
	keyInfoPrefix   = "WebPush: info"
	ceKeyInfo       = "Content-Encoding: aes128gcm"
	ceNonceInfo     = "Content-Encoding: nonce"
	infoSuffixOctet = 0x00
)

// ErrPayload reports a payload the sender refuses to encrypt.
var ErrPayload = errors.New("webpush: invalid push payload")

// Payload is the plaintext document a service worker receives (design §3.3).
type Payload struct {
	NotificationID string `json:"notificationId"`
	SessionID      string `json:"sessionId"`
	Title          string `json:"title,omitempty"`
	Text           string `json:"text"`
	URL            string `json:"url,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`
}

// marshalPayload serializes the document and enforces the 3072-byte cap by
// truncating `text` at a UTF-8 rune boundary. It never emits invalid UTF-8 and
// never splits a rune: it removes whole runes until the encoded document fits.
// `truncated:true` tells the receiver the text was shortened (design §3.3).
func marshalPayload(payload Payload) ([]byte, Payload, error) {
	payload.Truncated = false
	raw, err := encodePayload(payload)
	if err != nil {
		return nil, Payload{}, err
	}
	if len(raw) <= maxPlaintext {
		return raw, payload, nil
	}
	// Cut the text, not the envelope: the identifiers are what the client
	// deep-links with, so they stay intact.
	text := []rune(payload.Text)
	for len(text) > 0 {
		// Drop a quarter of the remaining runes at a time (at least one), so a
		// long body converges in a handful of encodes instead of one per rune.
		drop := (len(text) + 3) / 4
		if drop < 1 {
			drop = 1
		}
		text = text[:len(text)-drop]
		payload.Text = strings.TrimRight(string(text), " \t\r\n") + truncationSuffix
		payload.Truncated = true
		raw, err = encodePayload(payload)
		if err != nil {
			return nil, Payload{}, err
		}
		if len(raw) <= maxPlaintext {
			return raw, payload, nil
		}
	}
	// Even an empty text does not fit: the envelope alone is over the cap, which
	// means the identifiers are too large (they are lengths the caller controls
	// and the caller validates). Report it instead of sending an unlinkable
	// message.
	return nil, Payload{}, fmt.Errorf("%w: the envelope alone exceeds %d bytes", ErrPayload, maxPlaintext)
}

func encodePayload(payload Payload) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: encode payload: %v", ErrPayload, err)
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("%w: payload is not valid UTF-8", ErrPayload)
	}
	return raw, nil
}

// EncryptOptions carries the inputs a caller may pin in a test. The production
// path leaves them nil and GenerateKey/rand.Reader supply them.
type EncryptOptions struct {
	// Keys are the subscription keys (parsed by ParseKeys).
	Keys SubscriptionKeys
	// Salt pins the per-message salt (tests); nil generates 16 random bytes.
	Salt []byte
	// Ephemeral pins the application server key pair (tests); nil generates a
	// fresh P-256 pair per message, which is the RFC 8291 requirement.
	Ephemeral *ecdh.PrivateKey
	// Random is the entropy source for the salt and the ephemeral key.
	Random io.Reader
}

// Encrypt produces the complete `aes128gcm` body (header and ciphertext) for
// one device. The returned body is what goes on the wire with
// `Content-Encoding: aes128gcm`; no other framing is needed.
func Encrypt(payload []byte, opts EncryptOptions) ([]byte, error) {
	if opts.Keys.Public == nil {
		return nil, fmt.Errorf("%w: a subscription public key is required", ErrPayload)
	}
	if len(opts.Keys.Auth) < 16 {
		return nil, fmt.Errorf("%w: the auth secret is too short", ErrPayload)
	}
	if len(payload) > maxPlaintext {
		return nil, fmt.Errorf("%w: plaintext exceeds %d bytes", ErrPayload, maxPlaintext)
	}
	if !utf8.Valid(payload) {
		return nil, fmt.Errorf("%w: plaintext is not valid UTF-8", ErrPayload)
	}
	random := opts.Random
	if random == nil {
		random = rand.Reader
	}
	salt := opts.Salt
	if salt == nil {
		salt = make([]byte, saltLength)
		if _, err := io.ReadFull(random, salt); err != nil {
			return nil, fmt.Errorf("webpush: generate salt: %w", err)
		}
	}
	if len(salt) != saltLength {
		return nil, fmt.Errorf("%w: the salt must be %d bytes", ErrPayload, saltLength)
	}
	ephemeral := opts.Ephemeral
	if ephemeral == nil {
		key, err := ecdh.P256().GenerateKey(random)
		if err != nil {
			return nil, fmt.Errorf("webpush: generate the ephemeral key: %w", err)
		}
		ephemeral = key
	}
	shared, err := ephemeral.ECDH(opts.Keys.Public)
	if err != nil {
		return nil, fmt.Errorf("%w: ECDH with the subscription key: %v", ErrPayload, err)
	}
	cek, nonce, err := deriveContentEncryption(shared, opts.Keys, ephemeral.PublicKey(), salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, fmt.Errorf("webpush: AES key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("webpush: AES-GCM: %w", err)
	}
	// RFC 8188 §2: the last (only) record carries the padding delimiter and no
	// extra zeros, so the plaintext is `payload || 0x02`.
	padded := make([]byte, 0, len(payload)+1)
	padded = append(padded, payload...)
	padded = append(padded, paddingDelimiter)
	ciphertext := aead.Seal(nil, nonce, padded, nil)

	asPublic := ephemeral.PublicKey().Bytes()
	if len(asPublic) != 65 {
		return nil, fmt.Errorf("webpush: unexpected application-server point length %d", len(asPublic))
	}
	body := make([]byte, 0, saltLength+4+1+len(asPublic)+len(ciphertext))
	body = append(body, salt...)
	body = binary.BigEndian.AppendUint32(body, recordSize)
	body = append(body, byte(len(asPublic)))
	body = append(body, asPublic...)
	body = append(body, ciphertext...)
	return body, nil
}

// deriveContentEncryption is RFC 8291 §3.4. It is separate so a test can pin
// Appendix A's intermediate values without re-implementing the record layout.
func deriveContentEncryption(shared []byte, keys SubscriptionKeys, asPublic *ecdh.PublicKey, salt []byte) ([]byte, []byte, error) {
	prkKey, err := hkdf.Extract(sha256.New, shared, keys.Auth)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: HKDF extract with the auth secret: %w", err)
	}
	uaPublic := keys.Public.Bytes()
	info := make([]byte, 0, len(keyInfoPrefix)+1+len(uaPublic)+len(asPublic.Bytes()))
	info = append(info, keyInfoPrefix...)
	info = append(info, infoSuffixOctet)
	info = append(info, uaPublic...)
	info = append(info, asPublic.Bytes()...)
	ikm, err := hkdf.Expand(sha256.New, prkKey, string(info), 32)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: HKDF expand the input keying material: %w", err)
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: HKDF extract the content key: %w", err)
	}
	cek, err := hkdf.Expand(sha256.New, prk, ceKeyInfo+"\x00", ceKeyLength)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: HKDF expand the content encryption key: %w", err)
	}
	nonce, err := hkdf.Expand(sha256.New, prk, ceNonceInfo+"\x00", nonceLength)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: HKDF expand the nonce: %w", err)
	}
	return cek, nonce, nil
}
