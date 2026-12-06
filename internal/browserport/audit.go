package browserport

// Host audit for every BrowserPort operation (change keel-browser-port, task
// 3.5).
//
// The audit row is written through the host's existing audit ledger
// (auth_events), never a second browser-port log table. This file owns the
// business rules; internal/browserport/storeadapter binds AuditStore to
// internal/store exactly as it binds the journal.
//
// The row is deliberately identifier-only: tenant/Bot/account/session/tool-call
// identity, the trusted plugin, the opaque refs, command/outcome/error code,
// leaseId/journalId/requestId, duration and the five evidence SHA-256 digests.
// Page bodies, HTML/text evidence, form values, blob refs, cookies and
// credentials have no representation in AuditEvent at all.
//
// Fail-closed: the wire writes the terminal row before releasing a result. A
// failed audit write is returned to the caller and the result is withheld
// (adapter_unavailable, non-retryable); it is never silently swallowed. Lease
// expiry has no call to refuse, so its write failure is surfaced to the host
// logger by the wiring and the next command still fails closed.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Audit ledger kinds. They are raw auth_events.kind tokens; the existing audit
// read surface accepts them through its raw-kind filter.
type AuditKind string

// The three BrowserPort audit kinds.
const (
	AuditKindCommand AuditKind = "browser_port.command"
	AuditKindLease   AuditKind = "browser_port.lease"
	AuditKindJournal AuditKind = "browser_port.journal"
)

// AuditOperation names the operation inside a kind. A command row's operation
// is the wire command itself, so it is compared with that command.
type AuditOperation string

// Lease and journal operations. Wire page commands use their Command value.
const (
	AuditOperationAcquire   AuditOperation = "acquire"
	AuditOperationHeartbeat AuditOperation = "heartbeat"
	AuditOperationRelease   AuditOperation = "release"
	AuditOperationClose     AuditOperation = "close"
	AuditOperationExpiry    AuditOperation = "expiry"

	AuditOperationRecord    AuditOperation = "record"
	AuditOperationReconcile AuditOperation = "reconcile"
	AuditOperationPurge     AuditOperation = "purge"
	AuditOperationRead      AuditOperation = "read"
)

var auditLeaseOperationSet = map[AuditOperation]bool{
	AuditOperationAcquire: true, AuditOperationHeartbeat: true,
	AuditOperationRelease: true, AuditOperationClose: true,
	AuditOperationExpiry: true,
}

var auditJournalOperationSet = map[AuditOperation]bool{
	AuditOperationRecord: true, AuditOperationReconcile: true,
	AuditOperationPurge: true, AuditOperationRead: true,
}

// AuditScope says whose operation a journal row describes: the verified
// trusted caller, an operator read/reconcile, or the host's purge.
type AuditScope string

// Audit scopes.
const (
	AuditScopeCaller   AuditScope = "caller"
	AuditScopeOperator AuditScope = "operator"
	AuditScopeSystem   AuditScope = "system"
)

// Audit errors. The wire maps any error from Auditor.Record to a fail-closed
// refusal; the store adapter maps its own persistence error to these.
var (
	// ErrAuditUnavailable reports an Auditor with no store configured.
	ErrAuditUnavailable = errors.New("browserport: audit store is not configured")
	// ErrAuditInvalid reports a malformed audit event.
	ErrAuditInvalid = errors.New("browserport: invalid audit event")
)

// AuditWriteTimeout bounds a terminal audit/journal write. Such a write is a
// durable effect of an operation that may already have happened, so it runs on
// a context detached from the caller's request: a sidecar disconnecting or the
// wire deadline expiring must not suppress the row. The bound stays generous
// because the row lands on the host's shared ledger after a cold tenant open
// (catalog read, handle open, tenant-guard install, ping), which can take
// seconds on a loaded disk. 30s is the outer bound that still fails a genuinely
// hung store instead of detaching the write forever.
const AuditWriteTimeout = 30 * time.Second

// auditWriteContext detaches a terminal audit/journal write from request
// cancellation while keeping a hard upper bound. Values (not cancellation) are
// preserved.
func auditWriteContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), AuditWriteTimeout)
}

// AuditEvent is one durable, non-secret BrowserPort audit row. It is the
// complete input to the audit adapter: adding a page body or form value would
// require a new field here and is therefore an explicit, reviewable change.
type AuditEvent struct {
	// At is the observation time. The Auditor defaults it to now.
	At        time.Time      `json:"at"`
	Kind      AuditKind      `json:"kind"`
	Operation AuditOperation `json:"operation"`
	Scope     AuditScope     `json:"scope,omitempty"`
	// Adapter names the bound adapter ("mock", "unavailable", a real adapter).
	// It never names a vendor command.
	Adapter string `json:"adapter,omitempty"`

	// Trusted identity. The five caller fields are mandatory for every
	// command/lease row and for caller-scoped journal rows.
	TenantID   string `json:"tenantId"`
	BotID      string `json:"botId,omitempty"`
	AccountID  string `json:"accountId,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
	ToolCallID string `json:"toolCallId,omitempty"`
	PluginID   string `json:"pluginId,omitempty"`

	// Opaque caller refs. They are bound and compared, never interpreted.
	AccountRef AccountRef `json:"accountRef,omitempty"`
	ProfileRef ProfileRef `json:"profileRef,omitempty"`

	LeaseID   string `json:"leaseId,omitempty"`
	JournalID string `json:"journalId,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	// LeaseReason distinguishes idle expiry, absolute-lifetime loss and an
	// adapter restart on a lease expiry row.
	LeaseReason LeaseState `json:"leaseReason,omitempty"`

	// Command is the wire command for a command row; empty for lease/journal
	// rows. Outcome/ErrorCode are the typed result class and reason.
	Command   Command       `json:"command,omitempty"`
	Outcome   Outcome       `json:"outcome,omitempty"`
	ErrorCode ErrorCode     `json:"errorCode,omitempty"`
	Phase     TimeoutPhase  `json:"phase,omitempty"`
	Attempted bool          `json:"attempted,omitempty"`
	Duration  time.Duration `json:"duration,omitempty"`

	// Journal extras.
	Reconciliation Reconciliation `json:"reconciliation,omitempty"`
	Purged         int64          `json:"purged,omitempty"`
	List           bool           `json:"list,omitempty"`
	Limit          int            `json:"limit,omitempty"`

	// Evidence digests only. Never the captured bytes or their refs.
	HTMLSHA256       string `json:"htmlSha256,omitempty"`
	TextSHA256       string `json:"textSha256,omitempty"`
	SnapshotSHA256   string `json:"snapshotSha256,omitempty"`
	ScreenshotSHA256 string `json:"screenshotSha256,omitempty"`
	DownloadSHA256   string `json:"downloadSha256,omitempty"`
}

// AuditStore is the persistence seam. internal/browserport/storeadapter
// implements it over auth_events; a test fake can implement it in memory.
type AuditStore interface {
	// RecordAudit appends one row. It must not write a row with a field this
	// event does not carry.
	RecordAudit(ctx context.Context, event AuditEvent) error
}

// Auditor validates and writes BrowserPort audit events. It is safe for
// concurrent use.
type Auditor struct {
	store AuditStore
	now   func() time.Time
}

// NewAuditor validates the wiring. A nil store is a configuration error, not a
// silent no-op: an un-auditable browser port must not serve commands.
func NewAuditor(store AuditStore) (*Auditor, error) {
	if store == nil {
		return nil, ErrAuditUnavailable
	}
	return &Auditor{store: store, now: func() time.Time { return time.Now().UTC() }}, nil
}

// Record validates one event and appends it to the ledger. The write runs on a
// detached bounded context: a canceled request or expired deadline must not
// drop a terminal audit row. Any real store error is returned to the caller so
// the wire can withhold the command result.
func (a *Auditor) Record(ctx context.Context, event AuditEvent) error {
	if a == nil || a.store == nil {
		return ErrAuditUnavailable
	}
	if event.At.IsZero() {
		event.At = a.now()
	}
	event.At = event.At.UTC().Truncate(time.Microsecond)
	if err := event.validate(); err != nil {
		return err
	}
	writeCtx, cancel := auditWriteContext(ctx)
	defer cancel()
	return a.store.RecordAudit(writeCtx, event)
}

// AuditEventOfResult projects one command execution into the terminal command
// row. The caller fills identity/refs from the verified request; evidence
// digests are the only page-derived values that travel.
func AuditEventOfResult(request Request, requestID, adapter string, result Result, duration time.Duration, at time.Time) AuditEvent {
	leaseID := result.LeaseID
	if leaseID == "" && result.Lease != nil {
		leaseID = result.Lease.LeaseID
	}
	if leaseID == "" {
		leaseID = request.LeaseID
	}
	event := AuditEvent{
		At:               at,
		Kind:             AuditKindCommand,
		Operation:        AuditOperation(request.Command),
		Scope:            AuditScopeCaller,
		Adapter:          adapter,
		TenantID:         request.Invocation.TenantID,
		BotID:            request.Invocation.BotID,
		AccountID:        request.Invocation.AccountID,
		SessionID:        request.Invocation.SessionID,
		ToolCallID:       request.Invocation.ToolCallID,
		PluginID:         request.Invocation.PluginID,
		AccountRef:       request.AccountRef,
		ProfileRef:       request.ProfileRef,
		LeaseID:          leaseID,
		JournalID:        result.JournalID,
		RequestID:        requestID,
		Command:          request.Command,
		Outcome:          result.Outcome,
		Duration:         duration,
		HTMLSHA256:       result.Evidence.HTMLSha256,
		TextSHA256:       result.Evidence.TextSha256,
		SnapshotSHA256:   result.Evidence.SnapshotSha256,
		ScreenshotSHA256: result.Evidence.ScreenshotSha256,
		DownloadSHA256:   result.Evidence.DownloadSha256,
	}
	if result.Error != nil {
		event.ErrorCode = result.Error.Code
	}
	if result.Timeout != nil {
		event.Phase = result.Timeout.Phase
		event.Attempted = result.Timeout.Attempted
	}
	if result.Attempted {
		event.Attempted = true
	}
	return event
}

// AuditEventOfHeartbeat projects one heartbeat control operation. A successful
// heartbeat is a lease renewal; a refused one still records the attempt.
func AuditEventOfHeartbeat(invocation Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID, requestID, adapter string, lease LeaseInfo, failure *Error, duration time.Duration, at time.Time) AuditEvent {
	event := AuditEvent{
		At:         at,
		Kind:       AuditKindLease,
		Operation:  AuditOperationHeartbeat,
		Scope:      AuditScopeCaller,
		Adapter:    adapter,
		TenantID:   invocation.TenantID,
		BotID:      invocation.BotID,
		AccountID:  invocation.AccountID,
		SessionID:  invocation.SessionID,
		ToolCallID: invocation.ToolCallID,
		PluginID:   invocation.PluginID,
		AccountRef: accountRef,
		ProfileRef: profileRef,
		LeaseID:    leaseID,
		RequestID:  requestID,
		Duration:   duration,
	}
	if failure != nil {
		event.Outcome = OutcomeFailed
		event.ErrorCode = failure.Code
		return event
	}
	event.Outcome = OutcomeOK
	if lease.LeaseID != "" {
		event.LeaseID = lease.LeaseID
	}
	return event
}

// AuditEventOfLeaseEvent projects a registry expiry/lost notification. There is
// no wire caller to refuse; the event is attributed to the lease's recorded
// trusted identity.
func AuditEventOfLeaseEvent(leaseEvent LeaseEvent, adapter string) AuditEvent {
	return AuditEvent{
		At:          leaseEvent.At,
		Kind:        AuditKindLease,
		Operation:   AuditOperationExpiry,
		Scope:       AuditScopeSystem,
		Adapter:     adapter,
		TenantID:    leaseEvent.TenantID,
		BotID:       leaseEvent.BotID,
		AccountID:   leaseEvent.AccountID,
		SessionID:   leaseEvent.SessionID,
		ToolCallID:  leaseEvent.ToolCallID,
		PluginID:    leaseEvent.PluginID,
		AccountRef:  leaseEvent.AccountRef,
		ProfileRef:  leaseEvent.ProfileRef,
		LeaseID:     leaseEvent.LeaseID,
		LeaseReason: leaseEvent.Reason,
		Outcome:     OutcomeFailed,
		ErrorCode:   CodeLeaseLost,
	}
}

// EvidenceHashes returns the five digests in contract order. It is a test and
// adapter helper; it never returns evidence bytes.
func (e Evidence) EvidenceHashes() [5]string {
	return [5]string{e.HTMLSha256, e.TextSha256, e.SnapshotSha256, e.ScreenshotSha256, e.DownloadSha256}
}

// MemoryAudit is an in-memory AuditStore for tests and development. It is not
// durable and never the production binding.
type MemoryAudit struct {
	mu     sync.Mutex
	events []AuditEvent
	fail   error
}

// NewMemoryAudit returns an empty in-memory audit store.
func NewMemoryAudit() *MemoryAudit { return &MemoryAudit{} }

// RecordAudit implements AuditStore.
func (m *MemoryAudit) RecordAudit(_ context.Context, event AuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.events = append(m.events, event)
	return nil
}

// Events returns a copy of the recorded events in append order.
func (m *MemoryAudit) Events() []AuditEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AuditEvent, len(m.events))
	copy(out, m.events)
	return out
}

// Reset drops every recorded event and clears an injected failure.
func (m *MemoryAudit) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = nil
	m.fail = nil
}

// SetFailure makes every subsequent RecordAudit call fail with err. nil clears
// the failure. It is the fail-closed test seam.
func (m *MemoryAudit) SetFailure(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

// validate rejects an event the ledger must not persist. It is deliberately
// strict: a missing identity field or a non-hex digest is a host bug, and a
// browser command must not be released with an unattributable row.
func (e AuditEvent) validate() error {
	if err := validAuditToken(string(e.Kind), 64); err != nil {
		return auditInvalid("kind", err)
	}
	if err := validAuditToken(string(e.Operation), 64); err != nil {
		return auditInvalid("operation", err)
	}
	if err := validAuditToken(e.TenantID, 256); err != nil {
		return auditInvalid("tenantId", err)
	}
	if e.Duration < 0 {
		return auditInvalid("duration", errors.New("must be non-negative"))
	}
	for _, field := range []struct {
		name  string
		value string
		max   int
	}{
		{"botId", e.BotID, 256}, {"accountId", e.AccountID, 256},
		{"sessionId", e.SessionID, 256}, {"toolCallId", e.ToolCallID, 256},
		{"pluginId", e.PluginID, 256}, {"adapter", e.Adapter, 128},
		{"leaseId", e.LeaseID, 256}, {"journalId", e.JournalID, 256},
		{"requestId", e.RequestID, 128},
	} {
		if err := validOptionalAuditToken(field.value, field.max); err != nil {
			return auditInvalid(field.name, err)
		}
	}
	for _, hash := range []struct {
		name  string
		value string
	}{
		{"htmlSha256", e.HTMLSHA256}, {"textSha256", e.TextSHA256},
		{"snapshotSha256", e.SnapshotSHA256},
		{"screenshotSha256", e.ScreenshotSHA256},
		{"downloadSha256", e.DownloadSHA256},
	} {
		if err := validAuditSHA256(hash.value); err != nil {
			return auditInvalid(hash.name, err)
		}
	}
	if e.Outcome != "" && !e.Outcome.Valid() {
		return auditInvalid("outcome", fmt.Errorf("unknown %q", e.Outcome))
	}
	if e.ErrorCode != "" && !e.ErrorCode.Valid() {
		return auditInvalid("errorCode", fmt.Errorf("unknown %q", e.ErrorCode))
	}
	if e.Phase != "" && !e.Phase.Valid() {
		return auditInvalid("phase", fmt.Errorf("unknown %q", e.Phase))
	}
	if e.LeaseReason != "" {
		switch e.LeaseReason {
		case LeaseExpired, LeaseLost, LeaseReleased:
		default:
			return auditInvalid("leaseReason", fmt.Errorf("unknown %q", e.LeaseReason))
		}
	}
	switch e.Kind {
	case AuditKindCommand:
		return e.validateCommand()
	case AuditKindLease:
		return e.validateLease()
	case AuditKindJournal:
		return e.validateJournal()
	default:
		return auditInvalid("kind", fmt.Errorf("unknown %q", e.Kind))
	}
}

func (e AuditEvent) validateCommand() error {
	if !e.Command.Valid() || e.Operation != AuditOperation(e.Command) {
		return auditInvalid("command", fmt.Errorf("%q is not the command operation", e.Operation))
	}
	if err := e.validateCaller(); err != nil {
		return err
	}
	if err := e.validateRefs(); err != nil {
		return err
	}
	if !e.Outcome.Valid() {
		return auditInvalid("outcome", errors.New("a command row requires a typed outcome"))
	}
	return e.validateOutcomeError()
}

func (e AuditEvent) validateLease() error {
	if !auditLeaseOperationSet[e.Operation] {
		return auditInvalid("operation", fmt.Errorf("%q is not a lease operation", e.Operation))
	}
	if err := e.validateCaller(); err != nil {
		return err
	}
	if err := e.validateRefs(); err != nil {
		return err
	}
	if err := validAuditToken(e.LeaseID, 256); err != nil {
		return auditInvalid("leaseId", err)
	}
	if !e.Outcome.Valid() {
		return auditInvalid("outcome", errors.New("a lease row requires a typed outcome"))
	}
	return e.validateOutcomeError()
}

func (e AuditEvent) validateJournal() error {
	if !auditJournalOperationSet[e.Operation] {
		return auditInvalid("operation", fmt.Errorf("%q is not a journal operation", e.Operation))
	}
	switch e.Operation {
	case AuditOperationRecord:
		if err := e.validateCaller(); err != nil {
			return err
		}
		if !e.Command.Valid() {
			return auditInvalid("command", errors.New("a journal record requires a command"))
		}
		if err := e.validateRefs(); err != nil {
			return err
		}
		if err := validAuditToken(e.JournalID, 256); err != nil {
			return auditInvalid("journalId", err)
		}
		if err := validAuditToken(e.RequestID, 128); err != nil {
			return auditInvalid("requestId", err)
		}
		if e.Outcome != OutcomeUnknownOutcome && e.Outcome != OutcomeFailed {
			return auditInvalid("outcome", errors.New("a journal record must be unknown_outcome or a failed attempt"))
		}
		return e.validateOutcomeError()
	case AuditOperationRead:
		switch e.Scope {
		case AuditScopeCaller:
			if err := e.validateCaller(); err != nil {
				return err
			}
			if err := validAuditToken(e.JournalID, 256); err != nil {
				return auditInvalid("journalId", err)
			}
		case AuditScopeOperator:
			if !e.List {
				if err := validAuditToken(e.JournalID, 256); err != nil {
					return auditInvalid("journalId", err)
				}
			}
		default:
			return auditInvalid("scope", fmt.Errorf("journal read scope %q", e.Scope))
		}
		return e.validateJournalOutcome()
	case AuditOperationReconcile:
		if e.Scope != AuditScopeOperator && e.Scope != AuditScopeSystem {
			return auditInvalid("scope", fmt.Errorf("reconcile scope %q", e.Scope))
		}
		if err := validAuditToken(e.JournalID, 256); err != nil {
			return auditInvalid("journalId", err)
		}
		if !e.Reconciliation.Valid() {
			return auditInvalid("reconciliation", fmt.Errorf("unknown %q", e.Reconciliation))
		}
		return e.validateJournalOutcome()
	case AuditOperationPurge:
		if e.Scope != AuditScopeSystem && e.Scope != AuditScopeOperator {
			return auditInvalid("scope", fmt.Errorf("purge scope %q", e.Scope))
		}
		if e.Purged < 0 {
			return auditInvalid("purged", errors.New("must be non-negative"))
		}
		return e.validateJournalOutcome()
	}
	return nil
}

// validateJournalOutcome makes an optional journal outcome use the same typed
// vocabulary as a command: a failed journal operation must name its closed
// error code.
func (e AuditEvent) validateJournalOutcome() error {
	if e.Outcome == "" {
		return nil
	}
	if !e.Outcome.Valid() {
		return auditInvalid("outcome", fmt.Errorf("unknown %q", e.Outcome))
	}
	return e.validateOutcomeError()
}

func (e AuditEvent) validateRefs() error {
	if err := e.AccountRef.Validate(); err != nil {
		return auditInvalid("accountRef", errors.New(err.Message))
	}
	if err := e.ProfileRef.Validate(); err != nil {
		return auditInvalid("profileRef", errors.New(err.Message))
	}
	if len(e.AccountRef) > 256 {
		return auditInvalid("accountRef", errors.New("is longer than 256 bytes"))
	}
	if len(e.ProfileRef) > 256 {
		return auditInvalid("profileRef", errors.New("is longer than 256 bytes"))
	}
	return nil
}

func (e AuditEvent) validateCaller() error {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"botId", e.BotID}, {"accountId", e.AccountID},
		{"sessionId", e.SessionID}, {"toolCallId", e.ToolCallID},
	} {
		if err := validAuditToken(field.value, 256); err != nil {
			return auditInvalid(field.name, err)
		}
	}
	return nil
}

func (e AuditEvent) validateOutcomeError() error {
	switch e.Outcome {
	case OutcomeOK:
		if e.ErrorCode != "" {
			return auditInvalid("errorCode", errors.New("an ok outcome carries no error code"))
		}
	case OutcomeNeedsHuman, OutcomeTimeout, OutcomeCancelled, OutcomeUnknownOutcome, OutcomeFailed:
		if !e.ErrorCode.Valid() {
			return auditInvalid("errorCode", fmt.Errorf("outcome %q requires a typed error code", e.Outcome))
		}
	}
	return nil
}

func auditInvalid(field string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrAuditInvalid, field, err)
}

func validOptionalAuditToken(value string, max int) error {
	if value == "" {
		return nil
	}
	return validAuditToken(value, max)
}

func validAuditToken(value string, max int) error {
	if value == "" {
		return errors.New("is required")
	}
	if len(value) > max {
		return fmt.Errorf("is longer than %d bytes", max)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return errors.New("contains a control character")
		}
	}
	if strings.ContainsAny(value, " \t\r\n") {
		return errors.New("must be one token")
	}
	return nil
}

func validAuditSHA256(value string) error {
	if value == "" {
		return nil
	}
	if len(value) != 64 {
		return errors.New("must be 64 hex characters")
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return errors.New("must be hexadecimal")
		}
	}
	return nil
}
