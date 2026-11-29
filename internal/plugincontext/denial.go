package plugincontext

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrDenied is the sentinel of a sidecar's own refusal of a trusted call. The
// sidecar authorizes its domain (a Lens SourceAccount, a BU profile) against the
// envelope's principal and reports a typed denial; the host records it with the
// same correlation ids.
var ErrDenied = errors.New("plugincontext: the sidecar denied the trusted call")

// Denial is the sidecar's refusal document. It travels as the `data` member of
// a JSON-RPC error response. It never carries the envelope or its signature.
type Denial struct {
	// Code is the sidecar's stable reason (for example
	// "source_account_forbidden").
	Code string `json:"code"`
	// Message is a short human-readable explanation.
	Message string `json:"message,omitempty"`
	// PluginID, Tool and ToolCallID identify the call the host made. The host
	// overwrites them with its own call ids before recording the denial, so a
	// mismatched or forged denial cannot choose the row it is attributed to.
	PluginID   string `json:"pluginId,omitempty"`
	Tool       string `json:"tool,omitempty"`
	ToolCallID string `json:"toolCallId,omitempty"`
}

// DenialError is a correlated sidecar denial.
type DenialError struct {
	Denial
	// At is when the host received the denial.
	At time.Time
}

// Error renders the denial without any envelope material.
func (e *DenialError) Error() string {
	if e == nil {
		return "plugincontext: nil denial"
	}
	code := e.Code
	if code == "" {
		code = "denied"
	}
	if e.ToolCallID != "" {
		return fmt.Sprintf("sidecar denied the trusted call (code=%s toolCallId=%s)", code, e.ToolCallID)
	}
	return fmt.Sprintf("sidecar denied the trusted call (code=%s)", code)
}

// Unwrap exposes ErrDenied for errors.Is.
func (e *DenialError) Unwrap() error { return ErrDenied }

// ParseDenial parses a JSON-RPC error `data` payload. Both the direct denial
// object and the namespaced {"keel.denial": {...}} form are accepted, so a
// sidecar can share one error data document with other keel extensions.
func ParseDenial(raw json.RawMessage) (*DenialError, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, false
	}
	member := raw
	if nested, ok := fields["keel.denial"]; ok {
		member = nested
	}
	var denial Denial
	if err := json.Unmarshal(member, &denial); err != nil {
		return nil, false
	}
	if strings.TrimSpace(denial.Code) == "" {
		return nil, false
	}
	return &DenialError{Denial: denial, At: time.Now().UTC()}, true
}

// DeniedCode is the JSON-RPC reserved "unavailable" code a sidecar is expected
// to use for a trusted-context denial. The host accepts any error code and
// classifies by the presence of a denial document.
const DeniedCode = -32003
