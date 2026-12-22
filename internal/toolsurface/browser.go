package toolsurface

// Model-facing `browser` product extra (change keel-model-browser-tool S2.2/S2.3).
//
// The browser capability is one product-extra aggregate tool named `browser`,
// registered by the product layer in host ExtraTools beside `owner` and
// `sandbox`. It is not one of the eleven builtin tools. The harness owns the
// closed action set and argument matrix; the product backend owns trusted
// context resolution, the default-profile binding, the BrowserPort executor and
// the fail-closed adapter selection.
//
// The model never supplies identity or refs: `accountRef`, `profileRef`,
// `tenantId`, `botId`, `accountId`, `sessionId`, `toolCallId`, `pluginId`,
// `authMethod` and the host-derived `requestId` are not schema fields and are
// refused as `invalid_arguments` before dispatch. Per-action fields equal the
// BrowserPort v1 argument matrix plus the host-returned `leaseId`.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
)

// Browser is the product extra tool behind the browser capability. It is not
// one of the constant eleven builtin tools: the product layer registers it, and
// the permission map gates every action with browser.use.
const Browser = "browser"

// Browser action names: the closed BrowserPort v1 command set in contract order
// (internal/browserport errors.go CommandNames). `heartbeat` is a wire-level
// control operation and is NOT a model action.
const (
	BrowserActionOpen       = "open"
	BrowserActionRead       = "read"
	BrowserActionSnapshot   = "snapshot"
	BrowserActionClick      = "click"
	BrowserActionFill       = "fill"
	BrowserActionPress      = "press"
	BrowserActionScroll     = "scroll"
	BrowserActionWaitFor    = "waitFor"
	BrowserActionUpload     = "upload"
	BrowserActionDownload   = "download"
	BrowserActionScreenshot = "screenshot"
	BrowserActionGetState   = "getState"
	BrowserActionResume     = "resume"
	BrowserActionRelease    = "release"
	BrowserActionClose      = "close"
)

var browserActions = []string{
	BrowserActionOpen, BrowserActionRead, BrowserActionSnapshot,
	BrowserActionClick, BrowserActionFill, BrowserActionPress,
	BrowserActionScroll, BrowserActionWaitFor, BrowserActionUpload,
	BrowserActionDownload, BrowserActionScreenshot, BrowserActionGetState,
	BrowserActionResume, BrowserActionRelease, BrowserActionClose,
}

// BrowserActions returns the browser tool's closed action set. The returned
// slice is a copy.
func BrowserActions() []string {
	return append([]string(nil), browserActions...)
}

// BrowserBackend is the product-layer adapter behind the model-facing `browser`
// tool.
type BrowserBackend interface {
	Invoke(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error)
}

// Browser model-side argument bounds. timeoutMs is a stricter model-side bound
// (1000..300000 ms) than the wire's negative-only check; the host clamps it to
// its request deadline (default 30 s).
const (
	MaxBrowserURLBytes      = 2048
	MaxBrowserSelectorBytes = 512
	MaxBrowserValueBytes    = 16 << 10
	MaxBrowserKeyBytes      = 64
	MaxBrowserTextBytes     = 2048
	MaxBrowserLeaseIDBytes  = 128
	MaxBrowserFileRefBytes  = 512
	MinBrowserTimeoutMs     = 1000
	MaxBrowserTimeoutMs     = 300000
	MaxBrowserScrollOffset  = 100000
)

// BrowserArgs is the closed, validated argument document one browser action
// accepts. Identity, refs and requestId are never members; the backend binds
// them from trusted context.
type BrowserArgs struct {
	LeaseID   string
	URL       string
	Selector  string
	Ref       string
	Value     string
	Format    string
	Key       string
	DX        int
	DY        int
	Text      string
	TimeoutMs int
	FileRef   string
	FullPage  bool
}

// BrowserArgsError is the typed invalid_arguments failure of the closed browser
// argument matrix. It is produced before any BrowserPort dispatch.
type BrowserArgsError struct {
	// Field names the offending argument when one field is at fault.
	Field string
	// Message is the model-facing explanation.
	Message string
}

func (e *BrowserArgsError) Error() string { return e.Message }

func browserArgsError(field, format string, args ...any) *BrowserArgsError {
	return &BrowserArgsError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// browserForbiddenFields are model-supplied keys that are never schema fields:
// trusted identity, opaque refs, the plugin id, the host-derived requestId and
// the browser port's authMethod (CA/USB flows are unsupported and cannot be
// requested by the model).
var browserForbiddenFields = map[string]string{
	"accountRef": "is not a model argument; the account binding comes from the trusted session principal",
	"profileRef": "is not a model argument; the profile binding comes from the trusted session principal",
	"tenantId":   "is not a model argument; the tenant comes from the trusted run scope",
	"botId":      "is not a model argument; the Bot comes from the trusted session principal",
	"accountId":  "is not a model argument; the account comes from the trusted session principal",
	"sessionId":  "is not a model argument; the session comes from the trusted run scope",
	"toolCallId": "is not a model argument; the tool call id comes from the trusted context",
	"pluginId":   "is not a model argument; model calls have no plugin id",
	"requestId":  "is host-derived and cannot be supplied by the model",
	"authMethod": "is not supported on the model browser tool; CA certificate and USB key flows are unsupported",
}

// browserArgsAllowedFields is the closed per-action field matrix. It mirrors
// internal/browserport/wire.go argsAllowedFields with two deliberate
// differences: authMethod is absent (not a model field), and `leaseId` is
// handled globally (open rejects a lease id; every other action requires one).
func browserArgsAllowedFields(action string) map[string]bool {
	allow := func(names ...string) map[string]bool {
		set := make(map[string]bool, len(names)+2)
		set["action"] = true
		set["leaseId"] = true
		for _, name := range names {
			set[name] = true
		}
		return set
	}
	switch action {
	case BrowserActionOpen:
		return allow("url", "timeoutMs")
	case BrowserActionRead:
		return allow("selector", "format", "timeoutMs")
	case BrowserActionSnapshot:
		return allow("timeoutMs")
	case BrowserActionClick:
		return allow("selector", "ref", "timeoutMs")
	case BrowserActionFill:
		return allow("selector", "value", "timeoutMs")
	case BrowserActionPress:
		return allow("selector", "key", "timeoutMs")
	case BrowserActionScroll:
		return allow("dx", "dy", "timeoutMs")
	case BrowserActionWaitFor:
		return allow("selector", "text", "url", "timeoutMs")
	case BrowserActionUpload:
		// upload has no snapshot ref: mirror wire.go argsAllowedFields exactly.
		return allow("selector", "fileRef", "timeoutMs")
	case BrowserActionDownload:
		return allow("selector", "ref", "timeoutMs")
	case BrowserActionScreenshot:
		return allow("fullPage", "timeoutMs")
	case BrowserActionGetState, BrowserActionResume, BrowserActionRelease, BrowserActionClose:
		return allow("timeoutMs")
	default:
		return map[string]bool{}
	}
}

// IsBrowserAction reports whether action is in the closed browser action set.
func IsBrowserAction(action string) bool {
	for _, candidate := range browserActions {
		if candidate == action {
			return true
		}
	}
	return false
}

// ParseBrowserArgs validates one browser action's raw argument object against
// the closed per-action matrix and bounds. Identity/ref keys, out-of-matrix
// fields, wrong types, missing required fields, out-of-range values and
// path-shaped fileRef values are all returned as *BrowserArgsError before any
// adapter call. The action field itself is accepted and must match action when
// supplied.
func ParseBrowserArgs(action string, raw json.RawMessage) (BrowserArgs, error) {
	var out BrowserArgs
	if !IsBrowserAction(action) {
		return out, browserArgsError("action", "unknown action %q", action)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return out, browserArgsError("", "browser arguments must be a JSON object")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return out, browserArgsError("", "browser arguments are not valid JSON: %s", err.Error())
	}
	if fields == nil {
		return out, browserArgsError("", "browser arguments must be a JSON object")
	}
	allowed := browserArgsAllowedFields(action)
	// Reject identity/ref/requestId/authMethod fields first: they are never
	// allowed, even when they happen to equal the caller's binding.
	for _, name := range sortedFieldNames(fields) {
		if reason, forbidden := browserForbiddenFields[name]; forbidden {
			return out, browserArgsError(name, "%s %s", name, reason)
		}
		if name == "action" {
			continue
		}
		if !allowed[name] {
			return out, browserArgsError(name, "%s is not valid for browser action %q", name, action)
		}
	}
	if rawAction, ok := fields["action"]; ok {
		value, err := browserStringField("action", rawAction)
		if err != nil {
			return out, err
		}
		if value != action {
			return out, browserArgsError("action", "action %q does not match the dispatched action %q", value, action)
		}
	}
	var err error
	if out.LeaseID, err = browserOptionalString(fields, "leaseId", MaxBrowserLeaseIDBytes, true); err != nil {
		return out, err
	}
	if out.TimeoutMs, err = browserOptionalTimeout(fields); err != nil {
		return out, err
	}
	switch action {
	case BrowserActionOpen:
		if out.LeaseID != "" {
			return out, browserArgsError("leaseId", "open must not carry a leaseId")
		}
		if out.URL, err = browserRequiredString(fields, "url", MaxBrowserURLBytes, false); err != nil {
			return out, err
		}
		if err := validateBrowserURL(out.URL); err != nil {
			return out, err
		}
	default:
		if out.LeaseID == "" {
			return out, browserArgsError("leaseId", "%s requires the leaseId returned by open", action)
		}
	}
	switch action {
	case BrowserActionOpen:
		// validated above
	case BrowserActionRead:
		if out.Selector, err = browserOptionalToken(fields, "selector", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		if out.Format, err = browserOptionalString(fields, "format", 16, false); err != nil {
			return out, err
		}
		if out.Format != "" && out.Format != "text" && out.Format != "html" {
			return out, browserArgsError("format", "format must be \"text\" or \"html\"")
		}
	case BrowserActionSnapshot:
		// timeoutMs only
	case BrowserActionClick, BrowserActionDownload:
		if out.Selector, err = browserOptionalToken(fields, "selector", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		if out.Ref, err = browserOptionalToken(fields, "ref", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		if out.Selector == "" && out.Ref == "" {
			return out, browserArgsError("selector", "%s requires a selector or a snapshot ref", action)
		}
	case BrowserActionFill:
		if out.Selector, err = browserRequiredToken(fields, "selector", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		// fill's value is the command's purpose: it is required and bounded at
		// 16 KiB. The model is told to enter non-secret values only.
		if out.Value, err = browserRequiredString(fields, "value", MaxBrowserValueBytes, false); err != nil {
			return out, err
		}
	case BrowserActionPress:
		if out.Selector, err = browserOptionalToken(fields, "selector", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		if out.Key, err = browserRequiredString(fields, "key", MaxBrowserKeyBytes, false); err != nil {
			return out, err
		}
		if strings.TrimSpace(out.Key) == "" {
			return out, browserArgsError("key", "key must not be empty")
		}
	case BrowserActionScroll:
		if out.DX, err = browserOptionalInt(fields, "dx", -MaxBrowserScrollOffset, MaxBrowserScrollOffset); err != nil {
			return out, err
		}
		if out.DY, err = browserOptionalInt(fields, "dy", -MaxBrowserScrollOffset, MaxBrowserScrollOffset); err != nil {
			return out, err
		}
	case BrowserActionWaitFor:
		if out.Selector, err = browserOptionalToken(fields, "selector", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		if out.Text, err = browserOptionalString(fields, "text", MaxBrowserTextBytes, false); err != nil {
			return out, err
		}
		if out.URL, err = browserOptionalString(fields, "url", MaxBrowserURLBytes, true); err != nil {
			return out, err
		}
		if out.Selector == "" && out.Text == "" && out.URL == "" {
			return out, browserArgsError("selector", "waitFor requires at least one of selector, text or url")
		}
	case BrowserActionUpload:
		if out.Selector, err = browserRequiredToken(fields, "selector", MaxBrowserSelectorBytes); err != nil {
			return out, err
		}
		if out.FileRef, err = browserRequiredString(fields, "fileRef", MaxBrowserFileRefBytes, true); err != nil {
			return out, err
		}
		if !validBrowserFileRef(out.FileRef) {
			return out, browserArgsError("fileRef", "fileRef must be an opaque adapter-local file reference token, never a host path")
		}
	case BrowserActionScreenshot:
		if out.FullPage, err = browserOptionalBool(fields, "fullPage"); err != nil {
			return out, err
		}
	case BrowserActionGetState, BrowserActionResume, BrowserActionRelease, BrowserActionClose:
		// timeoutMs and leaseId only
	}
	return out, nil
}

// sortedFieldNames makes the identity/out-of-matrix refusal order deterministic.
func sortedFieldNames(fields map[string]json.RawMessage) []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func validateBrowserURL(value string) error {
	if strings.TrimSpace(value) == "" {
		return browserArgsError("url", "url must not be empty")
	}
	if strings.ContainsAny(value, " \t\r\n") {
		return browserArgsError("url", "url must not contain whitespace")
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return browserArgsError("url", "open requires an absolute http(s) url")
	}
	return nil
}

// validBrowserToken is the conservative token check for selector/ref/leaseId
// fields: non-empty, bounded and free of whitespace or control characters.
func validBrowserToken(value string, max int) bool {
	if value == "" || len(value) > max || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// validBrowserFileRef enforces that fileRef is an adapter-local opaque token,
// not a host path: bounded, no whitespace/control, no slash or backslash, no
// `..`, no `file:` scheme and no Windows drive prefix. The adapter owns its
// resolution; Keel never resolves it to a host path.
func validBrowserFileRef(value string) bool {
	if !validBrowserToken(value, MaxBrowserFileRefBytes) {
		return false
	}
	if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return false
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "file:") {
		return false
	}
	if len(value) >= 2 && ((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) && value[1] == ':' {
		return false
	}
	return true
}

func browserStringField(name string, raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '"' {
		return "", browserArgsError(name, "%s must be a string", name)
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", browserArgsError(name, "%s must be a string", name)
	}
	return value, nil
}

func browserRequiredString(fields map[string]json.RawMessage, name string, max int, token bool) (string, error) {
	raw, ok := fields[name]
	if !ok {
		return "", browserArgsError(name, "%s is required", name)
	}
	value, err := browserStringField(name, raw)
	if err != nil {
		return "", err
	}
	if len(value) > max {
		return "", browserArgsError(name, "%s is longer than %d bytes", name, max)
	}
	if token {
		if !validBrowserToken(value, max) {
			return "", browserArgsError(name, "%s must be one non-empty token without whitespace", name)
		}
	} else if name == "value" {
		if value == "" {
			return "", browserArgsError(name, "value must not be empty")
		}
	} else if strings.TrimSpace(value) == "" {
		return "", browserArgsError(name, "%s must not be empty", name)
	}
	return value, nil
}

func browserOptionalString(fields map[string]json.RawMessage, name string, max int, token bool) (string, error) {
	if _, ok := fields[name]; !ok {
		return "", nil
	}
	return browserRequiredString(fields, name, max, token)
}

// browserRequiredToken reads an optional selector/ref token; an empty string is
// treated as absent, mirroring the wire's string-presence semantics while still
// rejecting whitespace-carrying values.
func browserOptionalToken(fields map[string]json.RawMessage, name string, max int) (string, error) {
	raw, ok := fields[name]
	if !ok {
		return "", nil
	}
	value, err := browserStringField(name, raw)
	if err != nil {
		return "", err
	}
	if value == "" {
		return "", nil
	}
	if len(value) > max {
		return "", browserArgsError(name, "%s is longer than %d bytes", name, max)
	}
	if !validBrowserToken(value, max) {
		return "", browserArgsError(name, "%s must be one non-empty token without whitespace", name)
	}
	return value, nil
}

func browserRequiredToken(fields map[string]json.RawMessage, name string, max int) (string, error) {
	value, err := browserRequiredString(fields, name, max, true)
	if err != nil {
		return "", err
	}
	return value, nil
}

func browserOptionalInt(fields map[string]json.RawMessage, name string, min, max int) (int, error) {
	raw, ok := fields[name]
	if !ok {
		return 0, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, browserArgsError(name, "%s must be an integer", name)
	}
	var value int64
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return 0, browserArgsError(name, "%s must be an integer", name)
	}
	if value < int64(min) || value > int64(max) {
		return 0, browserArgsError(name, "%s must be between %d and %d", name, min, max)
	}
	return int(value), nil
}

func browserOptionalTimeout(fields map[string]json.RawMessage) (int, error) {
	if _, ok := fields["timeoutMs"]; !ok {
		return 0, nil
	}
	return browserOptionalInt(fields, "timeoutMs", MinBrowserTimeoutMs, MaxBrowserTimeoutMs)
}

func browserOptionalBool(fields map[string]json.RawMessage, name string) (bool, error) {
	raw, ok := fields[name]
	if !ok {
		return false, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false, browserArgsError(name, "%s must be a boolean", name)
	}
	var value bool
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return false, browserArgsError(name, "%s must be a boolean", name)
	}
	return value, nil
}

const browserSchemaExtra = `, "leaseId":{"type":"string","description":"The host-returned lease id; required for every action except open (open must not carry one)."}, ` +
	`"url":{"type":"string","description":"open: absolute http(s) url to open; waitFor: url substring predicate."}, ` +
	`"selector":{"type":"string","description":"Page element selector (click/fill/press/read/upload/download/waitFor)."}, ` +
	`"ref":{"type":"string","description":"Snapshot element ref from the last snapshot of this lease (click/download)."}, ` +
	`"value":{"type":"string","description":"Non-secret fill value; never enter credentials or one-time codes via fill."}, ` +
	`"format":{"type":"string","enum":["text","html"],"description":"read representation; default text."}, ` +
	`"key":{"type":"string","description":"Key to press (press)."}, ` +
	`"dx":{"type":"integer","minimum":-100000,"maximum":100000,"description":"Horizontal scroll offset."}, ` +
	`"dy":{"type":"integer","minimum":-100000,"maximum":100000,"description":"Vertical scroll offset."}, ` +
	`"text":{"type":"string","description":"waitFor text predicate."}, ` +
	`"timeoutMs":{"type":"integer","minimum":1000,"maximum":300000,"description":"Model-side deadline bound (1000-300000 ms), clamped to the host deadline."}, ` +
	`"fileRef":{"type":"string","description":"upload: opaque adapter-local file reference token, never a host path."}, ` +
	`"fullPage":{"type":"boolean","description":"screenshot: capture the full page."}`

func browserSchema() json.RawMessage {
	return schemaWithActions(browserActions, browserSchemaExtra)
}

// browserValidationSchema is what the harness enforces. Action stays a plain
// string so an out-of-set call reaches the tool's typed unknown_action envelope
// (availableActions) instead of a generic validation error; argument closedness,
// bounds and identity-field refusal are enforced by the product backend through
// ParseBrowserArgs before any dispatch.
func browserValidationSchema() json.RawMessage {
	return schema(browserSchemaExtra)
}

const browserToolDescription = "Browser automation over a closed BrowserPort action set: " +
	"open, read, snapshot, click, fill, press, scroll, waitFor, upload, download, screenshot, getState, " +
	"resume, release, close. These are the ONLY supported actions (heartbeat is not a model action). " +
	"Identity and refs (accountRef, profileRef, tenantId, botId, accountId, sessionId, toolCallId, pluginId) " +
	"come from the trusted run/session context, never from arguments, and the default profile is bound per account; " +
	"supplying any identity/ref key or requestId is refused as invalid_arguments before dispatch. " +
	"open {url} returns a leaseId with the chosen profile; every other action requires that leaseId. " +
	"Arguments are closed per action: click/download take selector or a snapshot ref; fill takes selector+value " +
	"(non-secret values only, never credentials or one-time codes); press takes key (+optional selector); " +
	"scroll takes dx/dy; waitFor takes selector/text/url; upload takes selector+fileRef (an opaque adapter-local " +
	"token, never a host path, and no ref); screenshot takes optional fullPage; getState/resume/release/close take " +
	"only leaseId (+optional timeoutMs). timeoutMs is bounded 1000-300000 ms and clamped to the host deadline. " +
	"A needs_human result is NOT an error: a human must act in the visible browser window (human.windowVisible), " +
	"relay human.instructions and do not type credentials or one-time codes into fill; after the user confirms, call " +
	"browser {action:\"resume\", leaseId} and re-observe. unknown_outcome is terminal: do NOT retry a side-effecting " +
	"action; report journalId and use getState to observe the current page. Evidence is bounded and redacted; " +
	"screenshot/download return metadata and content-addressed refs only, never bytes."

// NewBrowserTool builds the aggregate browser tool. The backend may be nil in a
// deployment that does not serve the product layer; the tool then answers
// not_wired instead of disappearing and opens no profile.
func NewBrowserTool(backend BrowserBackend) agentcore.AgentTool {
	return &actionTool{
		name:             Browser,
		description:      browserToolDescription,
		schema:           browserSchema(),
		validationSchema: browserValidationSchema(),
		actions:          browserActions,
		// Browser state is ordered within one model turn: open -> click -> read
		// must not race inside a batch.
		sequential: true,
		// An out-of-set action returns the generic typed unknown_action with
		// availableActions and never runs the backend.
		unknownToRun: false,
		run: func(ctx context.Context, action string, raw json.RawMessage) (agentcore.AgentToolResult, error) {
			if backend == nil {
				return notWired(Browser, "no browser backend is wired in this deployment")
			}
			return backend.Invoke(ctx, action, raw)
		},
	}
}
