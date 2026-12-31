// MCP OAuth persistence (internal/mcp/oauth): encrypted credentials, pending
// browser steps, and the refresh lock.
//
// The runtime replacement for PI's JSON files and proper-lockfile: credentials
// are AES-256-GCM ciphertext keyed by (tenant, server) and bound to that pair as
// additional authenticated data, pending rows make a sign-in completable in
// another request, and a per-(tenant, server) in-process FIFO lock keeps
// concurrent refreshes from rotating the same refresh token twice (SQLite is
// single-process: CrossProcessLeases stays false).

package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/google/uuid"
)

// ErrSecretKeyMissing means KEEL_SECRET_KEY is not configured. MCP OAuth
// features must fail with this error instead of storing plaintext.
var ErrSecretKeyMissing = errors.New("store: KEEL_SECRET_KEY is required for MCP OAuth")

// ErrMCPOAuthNotFound means no row exists for the tenant/server (or the state).
var ErrMCPOAuthNotFound = errors.New("store: MCP OAuth record not found")

// ErrMCPOAuthRefreshLockBusy means another process held the refresh lock (or
// the lock pool had no free connection) for the whole wait.
var ErrMCPOAuthRefreshLockBusy = errors.New("store: another process is refreshing the MCP server's tokens")

const (
	// secretPayloadVersion is the envelope version. A future key rotation writes
	// a new version and key id, so old payloads stay readable.
	secretPayloadVersion byte = 1
	secretKeyIDSize           = 8
	secretHeaderSize          = 1 + secretKeyIDSize
)

// SecretBox seals and opens MCP OAuth payloads with AES-256-GCM. The envelope is
// version || key id || nonce || ciphertext; the caller supplies additional
// authenticated data (tenant id + server) so a ciphertext cannot be moved
// between rows.
type SecretBox struct {
	aead  cipher.AEAD
	keyID [secretKeyIDSize]byte
}

// NewSecretBox builds a box from a 32-byte key.
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("store: MCP OAuth secret key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("store: MCP OAuth cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("store: MCP OAuth GCM: %w", err)
	}
	digest := sha256.Sum256(key)
	box := &SecretBox{aead: aead}
	copy(box.keyID[:], digest[:secretKeyIDSize])
	return box, nil
}

// SecretKeyFromEnv reads KEEL_SECRET_KEY.
func SecretKeyFromEnv(lookup func(string) string) ([]byte, error) {
	if lookup == nil {
		lookup = func(string) string { return "" }
	}
	raw := lookup("KEEL_SECRET_KEY")
	if raw == "" {
		return nil, ErrSecretKeyMissing
	}
	return ParseSecretKey(raw)
}

// ParseSecretKey decodes a configured key. Only 32-byte keys encoded as base64
// (standard or URL, padded or not) or hex are accepted: a 32-character raw
// string would be an ambiguous, likely weak passphrase.
func ParseSecretKey(raw string) ([]byte, error) {
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := encoding.DecodeString(raw); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("store: KEEL_SECRET_KEY must be a 32-byte key encoded as base64 or hex")
}

// Seal encrypts payload with a fresh nonce. aad must be the same value at Open;
// see MCPOAuthAAD.
func (b *SecretBox) Seal(payload, aad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, secretHeaderSize+len(nonce)+len(payload)+b.aead.Overhead())
	out = append(out, secretPayloadVersion)
	out = append(out, b.keyID[:]...)
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, payload, aad), nil
}

// Open decrypts a sealed payload and verifies its version, key id, and AAD.
func (b *SecretBox) Open(sealed, aad []byte) ([]byte, error) {
	nonceSize := b.aead.NonceSize()
	if len(sealed) < secretHeaderSize+nonceSize {
		return nil, errors.New("store: MCP OAuth payload is truncated")
	}
	if sealed[0] != secretPayloadVersion {
		return nil, fmt.Errorf("store: unsupported MCP OAuth payload version %d", sealed[0])
	}
	if !hmac.Equal(sealed[1:secretHeaderSize], b.keyID[:]) {
		return nil, errors.New("store: MCP OAuth payload was sealed with a different key (rotate KEEL_SECRET_KEY deliberately)")
	}
	nonce := sealed[secretHeaderSize : secretHeaderSize+nonceSize]
	plaintext, err := b.aead.Open(nil, nonce, sealed[secretHeaderSize+nonceSize:], aad)
	if err != nil {
		return nil, fmt.Errorf("store: MCP OAuth payload cannot be decrypted: %w", err)
	}
	return plaintext, nil
}

// MCPOAuthAAD binds a sealed payload to its tenant and server.
func MCPOAuthAAD(tenantID uuid.UUID, server string) []byte {
	aad := make([]byte, 0, len(tenantID)+1+len(server))
	aad = append(aad, tenantID[:]...)
	aad = append(aad, 0)
	aad = append(aad, server...)
	return aad
}

// MCPOAuthCredentials is one encrypted OAuth state document.
type MCPOAuthCredentials struct {
	TenantID uuid.UUID
	Server   string
	// Payload is plaintext JSON in memory and ciphertext at rest.
	Payload   []byte
	Scopes    string
	ExpiresAt *time.Time
	Version   int
	UpdatedAt time.Time
}

// LoadMCPOAuthCredentials reads and decrypts one server's credentials. It
// returns ErrMCPOAuthNotFound when no row exists and ErrSecretKeyMissing when
// box is nil (OAuth is not configured, so nothing is ever stored plaintext).
func (s *Store) LoadMCPOAuthCredentials(ctx context.Context, tenantID uuid.UUID, server string, box *SecretBox) (MCPOAuthCredentials, error) {
	if box == nil {
		return MCPOAuthCredentials{}, ErrSecretKeyMissing
	}

	return s.sqlite.loadMCPOAuthCredentials(ctx, tenantID, server, box)

}

// SaveMCPOAuthCredentials encrypts and upserts one server's credentials.
func (s *Store) SaveMCPOAuthCredentials(ctx context.Context, credentials MCPOAuthCredentials, box *SecretBox) error {
	if box == nil {
		return ErrSecretKeyMissing
	}
	if credentials.Server == "" {
		return errors.New("store: MCP OAuth server name is required")
	}

	return s.sqlite.saveMCPOAuthCredentials(ctx, credentials, box)

}

// DeleteMCPOAuthCredentials drops one server's credentials (sign-out).
func (s *Store) DeleteMCPOAuthCredentials(ctx context.Context, tenantID uuid.UUID, server string) error {

	return s.sqlite.deleteMCPOAuthCredentials(ctx, tenantID, server)

}

// TenantExists reports whether the tenant row exists. Sign-in refuses unknown
// tenants instead of creating credential rows for arbitrary ids.
func (s *Store) TenantExists(ctx context.Context, tenantID uuid.UUID) (bool, error) {

	return s.sqlite.tenantExists(ctx, tenantID)

}

// MCPOAuthPending is one pending browser step.
type MCPOAuthPending struct {
	TenantID         uuid.UUID
	Server           string
	State            string
	CodeVerifier     string
	RedirectURL      string
	AuthorizationURL string
	Scopes           string
	ExpiresAt        time.Time
	ConsumedAt       *time.Time
	CreatedAt        time.Time
}

// StartMCPOAuthPending supersedes the server's active pending steps and inserts
// this one. The SQLite write coordinator queues concurrent writers, and a
// partial unique index allows at most one active row.
func (s *Store) StartMCPOAuthPending(ctx context.Context, pending MCPOAuthPending) error {
	if pending.State == "" || pending.CodeVerifier == "" || pending.RedirectURL == "" {
		return errors.New("store: MCP OAuth pending needs state, verifier, and redirect URI")
	}

	return s.sqlite.startMCPOAuthPending(ctx, pending)

}

// GetMCPOAuthPending reads one pending step, consumed or not.
func (s *Store) GetMCPOAuthPending(ctx context.Context, tenantID uuid.UUID, server, state string) (MCPOAuthPending, error) {

	return s.sqlite.getMCPOAuthPending(ctx, tenantID, server, state)

}

// FindMCPOAuthPendingByState finds a pending step by its unguessable state. The
// browser callback route has no tenant header, so state is the capability.
func (s *Store) FindMCPOAuthPendingByState(ctx context.Context, state string) (MCPOAuthPending, error) {

	return s.sqlite.findMCPOAuthPendingByState(ctx, state)

}

// ConsumeMCPOAuthPending atomically marks the pending step used and returns it.
// Exactly one concurrent caller receives the row; the others get
// ErrMCPOAuthNotFound. Consume before exchanging the code so only one caller
// can spend it.
func (s *Store) ConsumeMCPOAuthPending(ctx context.Context, tenantID uuid.UUID, server, state string) (MCPOAuthPending, error) {

	return s.sqlite.consumeMCPOAuthPending(ctx, tenantID, server, state)

}

// PruneMCPOAuthPending deletes browser steps that can no longer complete:
// consumed rows (finished or superseded) and rows past their expiry, both only
// once they are older than the caller's cutoff. The cutoff is a retention
// window: a recent row stays readable for duplicate-callback diagnostics, and
// an unexpired, unconsumed row is never deleted because a browser callback may
// still arrive for it. It returns the number of rows removed.
//
// This is housekeeping, not authentication: pruning a consumed row only loses
// the audit of the browser step; credentials live in mcp_oauth_credentials.
// The SQLite write coordinator serializes writers.
func (s *Store) PruneMCPOAuthPending(ctx context.Context, before time.Time) (int64, error) {
	if before.IsZero() {
		before = time.Now()
	}

	return s.sqlite.pruneMCPOAuthPending(ctx, before)

}

// WithMCPOAuthRefreshLock runs fn while holding the per-(tenant, server)
// refresh lock: an in-process FIFO keyed by (tenant, server), released when fn
// returns. A wait longer than wait reports ErrMCPOAuthRefreshLockBusy. The lock
// is not reentrant.
func (s *Store) WithMCPOAuthRefreshLock(ctx context.Context, tenantID uuid.UUID, server string, wait time.Duration, fn func(ctx context.Context) error) error {
	if fn == nil {
		return nil
	}
	if wait <= 0 {
		wait = 30 * time.Second
	}

	// SQLite is embedded and single-process; the refresh lock is an in-process
	// FIFO keyed by (tenant, server). Cross-process exclusivity is not claimed
	// (CrossProcessLeases stays false), and a second process on the same files
	// is outside the supported profile.
	return s.sqlite.withMCPOAuthRefreshLock(ctx, tenantID, server, wait, fn)
}

// mcpOAuthLockKey derives the in-process FIFO key for one (tenant, server)
// refresh lock. It names a hash, never a secret.
func mcpOAuthLockKey(tenantID uuid.UUID, server string) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte("keel:mcp-oauth\x00"))
	_, _ = hash.Write([]byte(tenantID.String()))
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write([]byte(server))
	return int64(hash.Sum64())
}
