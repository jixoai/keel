package browserport

import (
	"context"
	"time"
)

// Evidence bounds. Inline HTML/text are capped; the full redacted capture is
// always content-addressed by a blob reference so nothing is silently lost.
const (
	// MaxEvidenceHTMLBytes bounds the inline HTML evidence.
	MaxEvidenceHTMLBytes = 256 << 10
	// MaxEvidenceTextBytes bounds the inline text evidence.
	MaxEvidenceTextBytes = 64 << 10
	// MaxEvidenceSnapshotBytes bounds the inline snapshot summary.
	MaxEvidenceSnapshotBytes = 64 << 10
	// RefPrefix is the content-addressed evidence reference scheme. A reference
	// is RefPrefix + the lowercase hex SHA-256 of the captured bytes.
	RefPrefix = "blob:sha256:"
)

// Evidence captures one immutable observation. It is the product of every
// page-bearing command, not an optional side channel:
//
//   - URL and title are redacted of query-string credentials;
//   - CapturedAt is the adapter's observation time, not the request time;
//   - HTML, Text and Snapshot are bounded inline views of the full redacted
//     capture; the full bytes are addressed by their SHA-256 reference;
//   - screenshot and download bytes are never inlined: only hashes, refs,
//     dimensions, filename and size travel.
type Evidence struct {
	URL        string    `json:"url"`
	Title      string    `json:"title"`
	CapturedAt time.Time `json:"capturedAt"`

	// HTML is the bounded redacted page HTML.
	HTML          string `json:"html,omitempty"`
	HTMLTruncated bool   `json:"htmlTruncated,omitempty"`
	HTMLSha256    string `json:"htmlSha256,omitempty"`
	HTMLRef       string `json:"htmlRef,omitempty"`

	// Text is the bounded redacted page text.
	Text          string `json:"text,omitempty"`
	TextTruncated bool   `json:"textTruncated,omitempty"`
	TextSha256    string `json:"textSha256,omitempty"`
	TextRef       string `json:"textRef,omitempty"`

	// Snapshot is the bounded accessibility/DOM summary.
	Snapshot          string `json:"snapshot,omitempty"`
	SnapshotTruncated bool   `json:"snapshotTruncated,omitempty"`
	SnapshotSha256    string `json:"snapshotSha256,omitempty"`
	SnapshotRef       string `json:"snapshotRef,omitempty"`

	// Screenshot metadata. The bytes live behind the content-addressed ref.
	ScreenshotSha256 string `json:"screenshotSha256,omitempty"`
	ScreenshotRef    string `json:"screenshotRef,omitempty"`
	ScreenshotWidth  int    `json:"screenshotWidth,omitempty"`
	ScreenshotHeight int    `json:"screenshotHeight,omitempty"`

	// Download metadata. The bytes live behind the content-addressed ref.
	DownloadSha256   string `json:"downloadSha256,omitempty"`
	DownloadRef      string `json:"downloadRef,omitempty"`
	DownloadFilename string `json:"downloadFilename,omitempty"`
	DownloadBytes    int64  `json:"downloadBytes,omitempty"`
}

// HumanRequest tells the caller that a visible browser window needs a human.
// Keel never receives the credentials the human types there.
type HumanRequest struct {
	Reason        HumanReason `json:"reason"`
	Instructions  string      `json:"instructions,omitempty"`
	WindowVisible bool        `json:"windowVisible"`
	ExpiresAt     time.Time   `json:"expiresAt"`
}

// TimeoutPhase is the closed phase vocabulary a timeout reports. It is shared
// with the v1 wire contract so a caller does not need a second mapping.
type TimeoutPhase string

// Timeout phases. waitFor timeouts are observation timeouts; connect, dispatch
// and download name the network/action phase; human names a human challenge.
const (
	TimeoutConnect  TimeoutPhase = "connect"
	TimeoutDispatch TimeoutPhase = "dispatch"
	TimeoutObserve  TimeoutPhase = "observe"
	TimeoutHuman    TimeoutPhase = "human"
	TimeoutDownload TimeoutPhase = "download"
)

var timeoutPhaseSet = map[TimeoutPhase]bool{
	TimeoutConnect: true, TimeoutDispatch: true, TimeoutObserve: true,
	TimeoutHuman: true, TimeoutDownload: true,
}

// TimeoutPhaseNames returns the closed timeout-phase vocabulary.
func TimeoutPhaseNames() []TimeoutPhase {
	return []TimeoutPhase{TimeoutConnect, TimeoutDispatch, TimeoutObserve, TimeoutHuman, TimeoutDownload}
}

// Valid reports whether p is in the closed timeout-phase vocabulary.
func (p TimeoutPhase) Valid() bool { return timeoutPhaseSet[p] }

// TimeoutDetail identifies a timed-out phase and whether a side effect may
// already have been dispatched. A timed-out side effect MUST NOT be
// automatically retried.
type TimeoutDetail struct {
	Phase     TimeoutPhase `json:"phase"`
	Attempted bool         `json:"attempted"`
}

// LeaseState is the state of a lease as observed by the caller.
type LeaseState string

// Lease states. A released or expired lease is reported as such only while the
// caller still holds its id; a command with it fails with lease_lost.
const (
	LeaseActive   LeaseState = "active"
	LeaseReleased LeaseState = "released"
	LeaseExpired  LeaseState = "expired"
	LeaseLost     LeaseState = "lost"
)

// LeaseInfo is the non-secret description of a profile lease.
type LeaseInfo struct {
	LeaseID  string `json:"leaseId"`
	TenantID string `json:"tenantId"`
	// PluginID is the sidecar/plugin whose accountRef domain the lease belongs
	// to. It is checked on lookup, but it is not part of the single-active key:
	// the lease key is (tenant, accountRef, profileRef).
	PluginID   string     `json:"pluginId,omitempty"`
	BotID      string     `json:"botId"`
	AccountID  string     `json:"accountId"`
	SessionID  string     `json:"sessionId"`
	AccountRef AccountRef `json:"accountRef"`
	ProfileRef ProfileRef `json:"profileRef"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	State      LeaseState `json:"state"`
}

// PageState is the observable state of the leased browser.
type PageState struct {
	URL    string        `json:"url"`
	Title  string        `json:"title"`
	PageID string        `json:"pageId"`
	Lease  LeaseInfo     `json:"lease"`
	Human  *HumanRequest `json:"human,omitempty"`
}

// ReadFormat is the representation a read asks for.
type ReadFormat string

// Read formats. The zero value means text.
const (
	ReadText ReadFormat = "text"
	ReadHTML ReadFormat = "html"
)

// Valid reports whether f is absent or a known read format.
func (f ReadFormat) Valid() bool { return f == "" || f == ReadText || f == ReadHTML }

// AuthMethod is the authentication flow an open may request. CA certificates
// and USB keys are explicit non-goals: an adapter returns unsupported rather
// than attempting a partial flow.
type AuthMethod string

// Authentication methods.
const (
	AuthPassword      AuthMethod = "password"
	AuthCACertificate AuthMethod = "ca_certificate"
	AuthUSBKey        AuthMethod = "usb_key"
)

// Valid reports whether m is absent or a known authentication method.
func (m AuthMethod) Valid() bool {
	return m == "" || m == AuthPassword || m == AuthCACertificate || m == AuthUSBKey
}

// WaitCondition is at least one condition waitFor polls. The adapter stops when
// every supplied condition holds; an adapter that cannot satisfy them within
// the deadline returns timeout with phase "observe".
type WaitCondition struct {
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text,omitempty"`
	URL      string `json:"url,omitempty"`
}

// Empty reports whether the condition has no predicate. An empty waitFor is an
// invalid request, never an immediate success.
func (w WaitCondition) Empty() bool {
	return w.Selector == "" && w.Text == "" && w.URL == ""
}

// Args carries command-specific inputs. It deliberately has no identity
// members: tenant, Bot, account, session, accountRef and profileRef live on the
// Request/Invocation and are never read from command arguments.
type Args struct {
	// URL is the open target. Only absolute http(s) URLs are accepted by the
	// mock; an adapter may support more schemes.
	URL string `json:"url,omitempty"`
	// AuthMethod selects the login flow; empty means password.
	AuthMethod AuthMethod `json:"authMethod,omitempty"`
	// Selector addresses a page element for click/fill/press/read/upload/
	// download.
	Selector string `json:"selector,omitempty"`
	// Ref addresses a snapshot element from the last snapshot of this lease.
	Ref string `json:"ref,omitempty"`
	// Value is the fill value. It is never echoed in evidence or audit.
	Value string `json:"value,omitempty"`
	// Format selects the read representation.
	Format ReadFormat `json:"format,omitempty"`
	// Key is the key to press.
	Key string `json:"key,omitempty"`
	// DX and DY scroll by a signed offset.
	DX int `json:"dx,omitempty"`
	DY int `json:"dy,omitempty"`
	// Text is the waitFor text predicate; Selector and URL are the other
	// waitFor predicates. They are flat on the wire and in-process.
	Text string `json:"text,omitempty"`
	// TimeoutMs bounds a command's deadline. Zero means the adapter default.
	TimeoutMs int `json:"timeoutMs,omitempty"`
	// FileRef is a Keel file reference for upload. An arbitrary host path is
	// never accepted.
	FileRef string `json:"fileRef,omitempty"`
	// FullPage requests a full-page screenshot.
	FullPage bool `json:"fullPage,omitempty"`
}

// Request is one browser operation. The invocation, accountRef and profileRef
// must come from the caller's trusted context and domain store; they are not
// model arguments. LeaseID is empty only for open.
type Request struct {
	Invocation Invocation `json:"invocation"`
	AccountRef AccountRef `json:"accountRef"`
	ProfileRef ProfileRef `json:"profileRef"`
	Command    Command    `json:"command"`
	LeaseID    string     `json:"leaseId,omitempty"`
	Args       Args       `json:"args"`
}

// Result is the typed result of one operation. Evidence is present for
// successful, timeout, cancelled, unknown and needs_human results whenever the
// adapter observed a page; a refusal that never touched a browser carries zero
// evidence.
type Result struct {
	Outcome  Outcome  `json:"outcome"`
	Evidence Evidence `json:"evidence"`
	Error    *Error   `json:"error,omitempty"`

	// LeaseID and PageID identify the browser context the result belongs to.
	LeaseID string `json:"leaseId,omitempty"`
	PageID  string `json:"pageId,omitempty"`
	// URL and Title are the observed page identity.
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`

	// Human is set when Outcome is needs_human.
	Human *HumanRequest `json:"human,omitempty"`
	// Timeout is set when Outcome is timeout.
	Timeout *TimeoutDetail `json:"timeout,omitempty"`
	// Attempted reports that a side-effecting action may have been dispatched
	// before the terminal outcome (unknown_outcome). A true value forbids an
	// automatic retry. TimeoutDetail carries the same flag with its phase.
	Attempted bool `json:"attempted,omitempty"`
	// State is set by getState and open.
	State *PageState `json:"state,omitempty"`
	// Lease is set by open, release, close and heartbeat.
	Lease *LeaseInfo `json:"lease,omitempty"`
	// JournalID is host-assigned only for unknown_outcome and its
	// reconciliation. An adapter returns an empty value.
	JournalID string `json:"journalId,omitempty"`
	// SnapshotRefs are the stable element references a snapshot produced.
	SnapshotRefs []SnapshotRef `json:"snapshotRefs,omitempty"`
}

// Failed reports whether the result is an ordinary failure or terminal
// non-success. needs_human is not a failure.
func (r Result) Failed() bool {
	return r.Outcome == OutcomeFailed || r.Outcome == OutcomeTimeout ||
		r.Outcome == OutcomeCancelled || r.Outcome == OutcomeUnknownOutcome
}

// SnapshotRef addresses one element of a snapshot. The reference is opaque to
// the model and valid only for the lease that produced it.
type SnapshotRef struct {
	Ref      string `json:"ref"`
	Selector string `json:"selector"`
	Label    string `json:"label,omitempty"`
}

// Port is the provider-neutral browser adapter contract. An implementation
// MUST bind identity only from the Request's Invocation and MUST never accept
// identity or refs from model-controlled arguments.
type Port interface {
	// Execute runs one command or control operation.
	Execute(ctx context.Context, request Request) Result
	// Heartbeat renews a lease within its bounded total lifetime. It is a
	// control operation, not a page command.
	Heartbeat(ctx context.Context, invocation Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) (LeaseInfo, *Error)
}
