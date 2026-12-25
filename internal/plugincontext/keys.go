package plugincontext

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// keySalt and keyInfo domain-separate the invocation signing key from every
// other use of the deployment secret (cookies, CSRF, board claims, secret
// storage). A leak of one derived key must not yield another.
const (
	keySalt = "keel.plugin-context.salt.v1"
	keyInfo = "keel.invocation.v1"
)

// MinSecretBytes is the minimum deployment secret length. KEEL_SECRET_KEY is
// 32 bytes; a shorter value is refused instead of silently stretching entropy.
const MinSecretBytes = 32

// DeriveKey derives the 32-byte HMAC-SHA256 key from the deployment secret.
// The derivation is one-way and domain-separated; the deployment secret itself
// never leaves the host process.
func DeriveKey(secret []byte) ([]byte, error) {
	if len(secret) < MinSecretBytes {
		return nil, fail(CodeWeakSecret, ErrWeakSecret,
			"the deployment secret is %d bytes; at least %d are required", len(secret), MinSecretBytes)
	}
	key, err := hkdf.Key(sha256.New, secret, []byte(keySalt), keyInfo, 32)
	if err != nil {
		return nil, fail(CodeWeakSecret, ErrWeakSecret, "derive the invocation key: %v", err)
	}
	return key, nil
}

// KeyRegistry is the closed host permission registry: the only keys a
// `keel.invocation` envelope may carry. It is immutable after construction and
// intentionally exposes no registration method, so a plugin (or a code path
// acting for one) cannot widen the host's permission vocabulary at runtime.
type KeyRegistry struct {
	keys map[string]struct{}
}

// NewKeyRegistry builds the registry from the host's permission catalog. An
// empty list is valid and denies every key (fail closed).
func NewKeyRegistry(keys []string) *KeyRegistry {
	registry := &KeyRegistry{keys: make(map[string]struct{}, len(keys))}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		registry.keys[key] = struct{}{}
	}
	return registry
}

// Has reports whether key is in the closed registry.
func (r *KeyRegistry) Has(key string) bool {
	if r == nil {
		return false
	}
	_, ok := r.keys[key]
	return ok
}

// Keys returns the registry contents, sorted. It is a copy: callers cannot
// mutate the registry through it.
func (r *KeyRegistry) Keys() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.keys))
	for key := range r.keys {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// Len is the number of registered keys.
func (r *KeyRegistry) Len() int {
	if r == nil {
		return 0
	}
	return len(r.keys)
}

// ReplayRegistry is a bounded nonce store. Signing adds a nonce with the
// envelope's expiry; verification consumes it. Expired entries are pruned on
// every write, and a registry that is still full refuses new nonces instead of
// growing without bound.
type ReplayRegistry struct {
	mu      sync.Mutex
	entries map[string]int64
	max     int
	now     func() time.Time
}

// DefaultReplayCapacity bounds a registry a deployment does not size itself.
const DefaultReplayCapacity = 8192

// NewReplayRegistry builds a registry with at most max live nonces. A max <= 0
// uses DefaultReplayCapacity.
func NewReplayRegistry(max int) *ReplayRegistry {
	if max <= 0 {
		max = DefaultReplayCapacity
	}
	return &ReplayRegistry{
		entries: make(map[string]int64, max/4+1),
		max:     max,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// SetClock replaces the registry's clock (tests only; a registry is otherwise
// safe for concurrent use).
func (r *ReplayRegistry) SetClock(now func() time.Time) {
	if r == nil || now == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

// Add records a freshly issued nonce. A duplicate is a replay, and a full
// registry of live entries is a capacity refusal: both fail closed.
func (r *ReplayRegistry) Add(nonce string, exp int64) error {
	if r == nil {
		return fail(CodeReplayCapacity, ErrReplayCapacity, "no replay registry is configured")
	}
	if nonce == "" {
		return fail(CodeMalformed, ErrMalformed, "the nonce is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	if _, exists := r.entries[nonce]; exists {
		return fail(CodeReplay, ErrReplay, "the nonce was already issued")
	}
	if len(r.entries) >= r.max {
		return fail(CodeReplayCapacity, ErrReplayCapacity,
			"the registry holds %d live nonces (max %d)", len(r.entries), r.max)
	}
	r.entries[nonce] = exp
	return nil
}

// Has reports whether nonce is still held (issued and unexpired).
func (r *ReplayRegistry) Has(nonce string) bool {
	if r == nil || nonce == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	_, ok := r.entries[nonce]
	return ok
}

// Consume atomically removes nonce and reports whether it was live. The second
// verification of one token therefore fails.
func (r *ReplayRegistry) Consume(nonce string) bool {
	if r == nil || nonce == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	if _, ok := r.entries[nonce]; !ok {
		return false
	}
	delete(r.entries, nonce)
	return true
}

// Len is the number of live entries after pruning.
func (r *ReplayRegistry) Len() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	return len(r.entries)
}

// pruneLocked drops entries whose expiry has passed.
func (r *ReplayRegistry) pruneLocked() {
	now := r.now().UnixMilli()
	for nonce, exp := range r.entries {
		if exp < now {
			delete(r.entries, nonce)
		}
	}
}

// canonicalPermissions returns a sorted, de-duplicated copy of permissions.
func canonicalPermissions(permissions []string) []string {
	seen := make(map[string]struct{}, len(permissions))
	out := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		permission = strings.TrimSpace(permission)
		if permission == "" {
			continue
		}
		if _, exists := seen[permission]; exists {
			continue
		}
		seen[permission] = struct{}{}
		out = append(out, permission)
	}
	sort.Strings(out)
	return out
}

// validatePermissions refuses a key outside the closed registry. A nil registry
// refuses every non-empty key (fail closed); a deployment that wants to sign
// permissions must pass the host catalog.
func validatePermissions(registry *KeyRegistry, permissions []string, scopes map[string]string) error {
	inPermissions := make(map[string]struct{}, len(permissions))
	for _, permission := range permissions {
		if !registry.Has(permission) {
			return fail(CodeUnknownPermission, ErrUnknownPermission,
				"permission %q is outside the closed host registry", permission)
		}
		inPermissions[permission] = struct{}{}
	}
	for key := range scopes {
		if _, ok := inPermissions[key]; !ok {
			return fail(CodeUnknownPermission, ErrUnknownPermission,
				"scope key %q is not in the envelope's permission list", key)
		}
		if !registry.Has(key) {
			return fail(CodeUnknownPermission, ErrUnknownPermission,
				"scope key %q is outside the closed host registry", key)
		}
	}
	return nil
}

var errNoRegistry = errors.New("plugincontext: the closed permission registry is required")
