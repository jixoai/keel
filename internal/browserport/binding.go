package browserport

// Browser profile binding resolution (change keel-model-browser-tool, S1.3).
//
// The model never supplies identity or profile refs: the host resolves the
// canonical default binding from the trusted principal only. An explicit
// binding table or a future product override can replace the default resolver
// through the BrowserBindingResolver seam without changing the model schema.
// The adapter owns the opaque-ref-to-profile mapping; Keel never interprets
// the refs.

import (
	"context"
	"errors"
	"strings"
)

// Canonical default binding constants.
const (
	// DefaultProfileKey is the only profile key v1 resolves by default.
	DefaultProfileKey = "default"
	// AccountRefPrefix prefixes the account id in the opaque account reference.
	AccountRefPrefix = "keel-account:"
	// ProfileRefPrefix prefixes the account id in the opaque profile reference.
	ProfileRefPrefix = "keel-profile:"
)

// BindingPrincipal is the trusted caller identity a binding may be resolved
// from. It carries no model arguments, headers or query parameters by
// construction; callers derive it from the verified session/run principal.
type BindingPrincipal struct {
	TenantID  string
	BotID     string
	AccountID string
	SessionID string
}

// BrowserBinding is the opaque account/profile binding for one trusted caller.
type BrowserBinding struct {
	// ProfileKey is the logical profile key ("default" in v1).
	ProfileKey string
	AccountRef AccountRef
	ProfileRef ProfileRef
}

// BrowserBindingResolver resolves the browser binding for a trusted principal.
// Implementations must read only principal (never request data) and must fail
// closed when the principal cannot be bound to a profile.
type BrowserBindingResolver interface {
	Resolve(ctx context.Context, principal BindingPrincipal) (BrowserBinding, error)
}

// DefaultBrowserBindingResolver is the canonical default binding:
// profile key "default", accountRef "keel-account:<accountId>" and profileRef
// "keel-profile:<accountId>:default".
type DefaultBrowserBindingResolver struct{}

// Resolve implements BrowserBindingResolver. It requires a trusted tenant, Bot
// and account identity; a partial principal fails closed rather than producing
// an anonymous or shared profile binding.
func (DefaultBrowserBindingResolver) Resolve(_ context.Context, principal BindingPrincipal) (BrowserBinding, error) {
	for _, field := range []struct{ name, value string }{
		{"tenantId", principal.TenantID},
		{"botId", principal.BotID},
		{"accountId", principal.AccountID},
	} {
		if strings.TrimSpace(field.value) == "" {
			return BrowserBinding{}, errors.New("browserport: the trusted principal is missing " + field.name)
		}
		if !validBindingToken(field.value) {
			return BrowserBinding{}, errors.New("browserport: the trusted principal " + field.name + " must be one printable token")
		}
	}
	if principal.SessionID != "" && !validBindingToken(principal.SessionID) {
		return BrowserBinding{}, errors.New("browserport: the trusted principal sessionId must be one printable token")
	}
	accountRef := AccountRef(AccountRefPrefix + principal.AccountID)
	profileRef := ProfileRef(ProfileRefPrefix + principal.AccountID + ":" + DefaultProfileKey)
	if len(accountRef) > 256 {
		return BrowserBinding{}, errors.New("browserport: the derived accountRef is longer than 256 bytes")
	}
	if len(profileRef) > 256 {
		return BrowserBinding{}, errors.New("browserport: the derived profileRef is longer than 256 bytes")
	}
	return BrowserBinding{
		ProfileKey: DefaultProfileKey,
		AccountRef: accountRef,
		ProfileRef: profileRef,
	}, nil
}

// validBindingToken matches the audit token shape: non-empty, no whitespace and
// no control characters.
func validBindingToken(value string) bool {
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}
