package browserport

import "strings"

// Invocation is the trusted caller of a browser operation. Every field is set
// by the host from the verified `keel.invocation` envelope (change
// plugin-trusted-context); none of it is accepted from tool arguments or a
// request. A zero or partial Invocation is not an anonymous caller: the adapter
// fails closed with adapter_unavailable.
type Invocation struct {
	TenantID  string `json:"tenantId"`
	BotID     string `json:"botId"`
	AccountID string `json:"accountId"`
	SessionID string `json:"sessionId"`
	// ToolCallID identifies one command call. It is the correlation id used for
	// audit, idempotent cancellation and the no-retry ledger.
	ToolCallID string `json:"toolCallId"`
	// PluginID is optional; the host knows it when the caller is a sidecar.
	PluginID string `json:"pluginId,omitempty"`
}

// Validate checks the identity binding a trusted browser call requires. It
// rejects empty or whitespace-carrying values: an invocation is a set of
// tokens, not free text.
func (i Invocation) Validate() *Error {
	required := []struct{ name, value string }{
		{"tenantId", i.TenantID},
		{"botId", i.BotID},
		{"accountId", i.AccountID},
		{"sessionId", i.SessionID},
		{"toolCallId", i.ToolCallID},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return &Error{
				Code:    CodeAdapterUnavailable,
				Message: "the trusted invocation is missing " + field.name,
			}
		}
		if strings.ContainsAny(field.value, " \t\r\n") {
			return &Error{
				Code:    CodeAdapterUnavailable,
				Message: "the trusted invocation " + field.name + " must be one token",
			}
		}
	}
	if strings.ContainsAny(i.PluginID, " \t\r\n") {
		return &Error{
			Code:    CodeAdapterUnavailable,
			Message: "the trusted invocation pluginId must be one token",
		}
	}
	return nil
}

// AccountRef is an opaque reference to a Lens SourceAccount (or another
// caller's account domain object). Keel never interprets it. The calling
// plugin resolves it from the trusted principal and its own domain store; it is
// never model-visible tool input.
type AccountRef string

// ProfileRef is an opaque reference to one browser profile. It has the same
// provenance rule as AccountRef.
type ProfileRef string

// Validate checks that an opaque reference is present and is one token. It
// makes no attempt to interpret the value.
func (r AccountRef) Validate() *Error {
	if strings.TrimSpace(string(r)) == "" {
		return &Error{Code: CodePolicyDenied, Message: "the accountRef binding is missing"}
	}
	if strings.ContainsAny(string(r), " \t\r\n") {
		return &Error{Code: CodePolicyDenied, Message: "the accountRef must be one opaque token"}
	}
	return nil
}

// Validate checks that an opaque reference is present and is one token.
func (r ProfileRef) Validate() *Error {
	if strings.TrimSpace(string(r)) == "" {
		return &Error{Code: CodePolicyDenied, Message: "the profileRef binding is missing"}
	}
	if strings.ContainsAny(string(r), " \t\r\n") {
		return &Error{Code: CodePolicyDenied, Message: "the profileRef must be one opaque token"}
	}
	return nil
}

// Binding is the adapter's own account/profile binding: which profile belongs
// to which trusted tenant and account. A profile presented under another
// tenant/account is a policy denial, never a new browser context.
type Binding struct {
	TenantID   string     `json:"tenantId"`
	AccountID  string     `json:"accountId"`
	AccountRef AccountRef `json:"accountRef"`
	ProfileRef ProfileRef `json:"profileRef"`
}

// matches reports whether the binding is exactly the caller's trusted identity
// and the refs it presented. A missing binding is never a wildcard.
func (b Binding) matches(tenantID, accountID string, accountRef AccountRef, profileRef ProfileRef) bool {
	return b.TenantID == tenantID && b.AccountID == accountID &&
		b.AccountRef == accountRef && b.ProfileRef == profileRef
}
