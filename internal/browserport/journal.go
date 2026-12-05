package browserport

// Host-side journal for unknown_outcome (change keel-browser-port, task 3.3).
//
// The journal is a host facility, not an adapter feature and not a model-facing
// tool. It exists because an unknown_outcome is terminal for automation: the
// caller must be able to reconcile it later without the host ever retrying the
// side effect. This file owns the business rules:
//
//   - only unknown_outcome is stored; an ordinary ok/failed/timeout result is
//     refused before the store sees it;
//   - the host assigns the journalId (bpj_...), never the adapter or the model;
//   - a row keeps identity, command/outcome/phase/attempted, the five evidence
//     digests and timestamps; page bodies, form values, blob refs, cookies and
//     credentials have no representation at all;
//   - retention defaults to 30 days and is bounded to 7-90; purge_at is
//     created_at + retention;
//   - a trusted caller reads only its own row (tenant + Bot + account + session
//     + tool-call), while an operator reads by tenant + journalId or a tenant
//     time range. There is no anonymous or model-facing read.
//
// Persistence is behind JournalStore; internal/browserport/storeadapter binds
// it to internal/store. The business layer never builds SQL.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Journal retention bounds. The host may configure 7-90 days; the zero value
// selects the 30-day default. A value outside the range is a configuration
// error, never silently clamped.
const (
	JournalDefaultRetention = 30 * 24 * time.Hour
	JournalMinRetention     = 7 * 24 * time.Hour
	JournalMaxRetention     = 90 * 24 * time.Hour
)

// Journal errors. A host maps these to its own HTTP status when the read
// routes land; the important part is that not_found covers a foreign caller's
// row as well as a missing one.
var (
	// ErrJournalUnavailable reports a Journal with no store configured.
	ErrJournalUnavailable = errors.New("browserport: journal store is not configured")
	// ErrJournalNotFound reports a row that does not exist for the requested
	// tenant/caller scope.
	ErrJournalNotFound = errors.New("browserport: journal entry not found")
	// ErrJournalExists reports a duplicate host-assigned journalId.
	ErrJournalExists = errors.New("browserport: journal entry already exists")
	// ErrJournalOutcome reports an attempt to journal an ordinary result.
	ErrJournalOutcome = errors.New("browserport: only unknown_outcome is journalled")
	// ErrJournalReconciled reports a second reconciliation of one entry.
	ErrJournalReconciled = errors.New("browserport: journal entry is already reconciled")
	// ErrJournalRequest reports malformed identity, refs or query bounds.
	ErrJournalRequest = errors.New("browserport: invalid journal request")
)

// Reconciliation is the closed result vocabulary of a reconciled unknown
// outcome. The store repeats it as a database CHECK constraint.
type Reconciliation string

// Reconciliation results.
const (
	ReconciliationOK         Reconciliation = "ok"
	ReconciliationFailed     Reconciliation = "failed"
	ReconciliationNeedsHuman Reconciliation = "needs_human"
	ReconciliationAbandoned  Reconciliation = "abandoned"
)

var reconciliationSet = map[Reconciliation]bool{
	ReconciliationOK: true, ReconciliationFailed: true,
	ReconciliationNeedsHuman: true, ReconciliationAbandoned: true,
}

// Valid reports whether r is in the closed reconciliation vocabulary.
func (r Reconciliation) Valid() bool { return reconciliationSet[r] }

// ReconciliationNames returns the closed reconciliation vocabulary.
func ReconciliationNames() []Reconciliation {
	return []Reconciliation{ReconciliationOK, ReconciliationFailed, ReconciliationNeedsHuman, ReconciliationAbandoned}
}

// JournalEntry is the durable, non-secret record of one unknown_outcome and
// its later reconciliation. It is safe to return to the trusted caller or an
// operator: it contains evidence digests only, never evidence bytes, refs,
// form values, cookies or credentials.
type JournalEntry struct {
	TenantID  string `json:"tenantId"`
	JournalID string `json:"journalId"`
	RequestID string `json:"requestId"`
	// CallerKind/CallerID are audit metadata for the trusted sidecar/plugin.
	CallerKind string `json:"callerKind,omitempty"`
	CallerID   string `json:"callerId,omitempty"`

	BotID            string       `json:"botId"`
	AccountID        string       `json:"accountId"`
	SessionID        string       `json:"sessionId"`
	ToolCallID       string       `json:"toolCallId"`
	AccountRef       AccountRef   `json:"accountRef"`
	ProfileRef       ProfileRef   `json:"profileRef"`
	LeaseID          string       `json:"leaseId,omitempty"`
	Command          Command      `json:"command"`
	Outcome          Outcome      `json:"outcome"`
	Phase            TimeoutPhase `json:"phase,omitempty"`
	Attempted        bool         `json:"attempted"`
	HTMLSHA256       string       `json:"htmlSha256,omitempty"`
	TextSHA256       string       `json:"textSha256,omitempty"`
	SnapshotSHA256   string       `json:"snapshotSha256,omitempty"`
	ScreenshotSHA256 string       `json:"screenshotSha256,omitempty"`
	DownloadSHA256   string       `json:"downloadSha256,omitempty"`

	CreatedAt      time.Time      `json:"createdAt"`
	PurgeAt        time.Time      `json:"purgeAt"`
	ReconciledAt   *time.Time     `json:"reconciledAt,omitempty"`
	Reconciliation Reconciliation `json:"reconciliation,omitempty"`
}

// JournalStore is the persistence seam. internal/browserport/storeadapter
// implements it over the dialect-neutral core store; a test fake can implement
// it without a database. Every method is tenant-explicit.
type JournalStore interface {
	// Record inserts one unknown_outcome entry. A duplicate journalId is
	// ErrJournalExists; an entry that is not unknown_outcome is rejected.
	Record(ctx context.Context, entry JournalEntry) error
	// Get reads one entry by tenant + journalId (operator path).
	Get(ctx context.Context, tenantID, journalID string) (JournalEntry, error)
	// GetForCaller reads an entry only when all five verified identity fields
	// match the stored row.
	GetForCaller(ctx context.Context, tenantID, journalID, botID, accountID, sessionID, toolCallID string) (JournalEntry, error)
	// List returns a tenant's entries created in [from, to), newest first. Zero
	// bounds are open.
	List(ctx context.Context, tenantID string, from, to time.Time, limit int) ([]JournalEntry, error)
	// Reconcile updates an existing unknown entry. A second reconciliation is
	// ErrJournalReconciled.
	Reconcile(ctx context.Context, tenantID, journalID string, reconciliation Reconciliation, reconciledAt time.Time) (JournalEntry, error)
	// PurgeExpired deletes the tenant's entries whose purge_at is <= now.
	PurgeExpired(ctx context.Context, tenantID string, now time.Time) (int64, error)
}

// Journal applies the host-side journal rules over a JournalStore.
type Journal struct {
	store     JournalStore
	retention time.Duration
	now       func() time.Time
	newID     func() string
	// audit writes one browser_port.journal row per record/read/reconcile/purge
	// operation. The production wiring installs it; a nil auditor is a test
	// configuration, never the serving graph.
	audit *Auditor
}

// SetAuditor installs the audit writer for journal operations. It is a setter
// rather than a constructor argument so existing Journal callers keep the
// narrow (store, retention) contract.
func (j *Journal) SetAuditor(auditor *Auditor) {
	if j == nil {
		return
	}
	j.audit = auditor
}

// recordAudit forwards one journal audit event. A nil auditor is a no-op (test
// wiring); production always sets one before serving.
func (j *Journal) recordAudit(ctx context.Context, event AuditEvent) error {
	if j == nil || j.audit == nil {
		return nil
	}
	return j.audit.Record(ctx, event)
}

// journalAuditErrorCode maps a journal storage error onto the closed audit
// error vocabulary. A foreign/missing row is not_found; a duplicate
// reconciliation is a policy refusal; malformed input is invalid_request;
// anything else means the durable journal is unavailable.
func journalAuditErrorCode(err error) ErrorCode {
	switch {
	case errors.Is(err, ErrJournalNotFound):
		return CodeNotFound
	case errors.Is(err, ErrJournalRequest):
		return CodeInvalidRequest
	case errors.Is(err, ErrJournalReconciled):
		return CodePolicyDenied
	case errors.Is(err, ErrJournalUnavailable):
		return CodeAdapterUnavailable
	default:
		return CodeAdapterUnavailable
	}
}

// journalWithAuditError joins the operation error with its audit-write error.
// Both remain inspectable through errors.Is; a failure-path audit is not
// allowed to silently replace the original reason.
func journalWithAuditError(operationErr, auditErr error) error {
	if auditErr == nil {
		return operationErr
	}
	return errors.Join(operationErr, auditErr)
}

// journalEntryAuditEvent projects a journal record attempt (durable row or
// refusal) onto the browser_port.journal row shape.
func journalEntryAuditEvent(entry JournalEntry, outcome Outcome, code ErrorCode, at time.Time) AuditEvent {
	return AuditEvent{
		At:               at,
		Kind:             AuditKindJournal,
		Operation:        AuditOperationRecord,
		Scope:            AuditScopeCaller,
		TenantID:         entry.TenantID,
		BotID:            entry.BotID,
		AccountID:        entry.AccountID,
		SessionID:        entry.SessionID,
		ToolCallID:       entry.ToolCallID,
		PluginID:         entry.CallerID,
		AccountRef:       entry.AccountRef,
		ProfileRef:       entry.ProfileRef,
		LeaseID:          entry.LeaseID,
		JournalID:        entry.JournalID,
		RequestID:        entry.RequestID,
		Command:          entry.Command,
		Outcome:          outcome,
		ErrorCode:        code,
		Phase:            entry.Phase,
		Attempted:        entry.Attempted,
		HTMLSHA256:       entry.HTMLSHA256,
		TextSHA256:       entry.TextSHA256,
		SnapshotSHA256:   entry.SnapshotSHA256,
		ScreenshotSHA256: entry.ScreenshotSHA256,
		DownloadSHA256:   entry.DownloadSHA256,
	}
}

// NewJournal validates the wiring and retention. A zero retention selects the
// 30-day default; a configured value must be within 7-90 days.
func NewJournal(store JournalStore, retention time.Duration) (*Journal, error) {
	if store == nil {
		return nil, ErrJournalUnavailable
	}
	normalized, err := NormalizeJournalRetention(retention)
	if err != nil {
		return nil, err
	}
	return &Journal{
		store:     store,
		retention: normalized,
		now:       time.Now,
		newID:     NewJournalID,
	}, nil
}

// NormalizeJournalRetention applies the default and enforces the 7-90 day
// window. It is exported so the host can validate configuration before
// constructing a Journal.
func NormalizeJournalRetention(retention time.Duration) (time.Duration, error) {
	if retention == 0 {
		return JournalDefaultRetention, nil
	}
	if retention < JournalMinRetention || retention > JournalMaxRetention {
		return 0, fmt.Errorf("%w: retention %s is outside [7d, 90d]", ErrJournalRequest, retention)
	}
	return retention, nil
}

// NewJournalID returns a host-assigned journalId. The `bpj_` prefix is part of
// the contract's spelling; the suffix is unguessable. crypto/rand panics only
// when the process cannot mint any secure identifier at all.
func NewJournalID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("browserport: cannot mint a journal id: " + err.Error())
	}
	return "bpj_" + hex.EncodeToString(raw[:])
}

// Retention reports the normalized retention this Journal uses.
func (j *Journal) Retention() time.Duration {
	if j == nil {
		return 0
	}
	return j.retention
}

// RecordUnknown journals one unknown_outcome result and returns the entry with
// its host-assigned journalId. It refuses every other outcome, a partial
// invocation, malformed refs and an invalid timeout phase. Evidence bodies and
// refs are never copied; only the five SHA-256 digests travel.
func (j *Journal) RecordUnknown(ctx context.Context, invocation Invocation, requestID string, request Request, result Result) (JournalEntry, error) {
	if j == nil || j.store == nil {
		return JournalEntry{}, ErrJournalUnavailable
	}
	// A journal row is the durable record of a terminal outcome whose side
	// effect may already have happened; a canceled request must not suppress it.
	writeCtx, cancel := auditWriteContext(ctx)
	defer cancel()
	if failure := invocation.Validate(); failure != nil {
		return JournalEntry{}, fmt.Errorf("%w: %s", ErrJournalRequest, failure.Message)
	}
	if !validJournalToken(requestID, 128) {
		return JournalEntry{}, fmt.Errorf("%w: requestId is required", ErrJournalRequest)
	}
	if !request.Command.Valid() {
		return JournalEntry{}, fmt.Errorf("%w: command %q", ErrJournalRequest, request.Command)
	}
	if failure := request.AccountRef.Validate(); failure != nil {
		return JournalEntry{}, fmt.Errorf("%w: %s", ErrJournalRequest, failure.Message)
	}
	if failure := request.ProfileRef.Validate(); failure != nil {
		return JournalEntry{}, fmt.Errorf("%w: %s", ErrJournalRequest, failure.Message)
	}
	if result.Outcome != OutcomeUnknownOutcome {
		return JournalEntry{}, fmt.Errorf("%w: outcome %q", ErrJournalOutcome, result.Outcome)
	}
	phase := TimeoutPhase("")
	attempted := result.Attempted
	if result.Timeout != nil {
		if !result.Timeout.Phase.Valid() {
			return JournalEntry{}, fmt.Errorf("%w: timeout phase %q", ErrJournalRequest, result.Timeout.Phase)
		}
		phase = result.Timeout.Phase
		attempted = attempted || result.Timeout.Attempted
	}
	leaseID := result.LeaseID
	if leaseID == "" {
		leaseID = request.LeaseID
	}
	callerKind := ""
	if invocation.PluginID != "" {
		callerKind = "plugin"
	}
	now := j.now().UTC().Truncate(time.Microsecond)
	entry := JournalEntry{
		TenantID:         invocation.TenantID,
		RequestID:        requestID,
		CallerKind:       callerKind,
		CallerID:         invocation.PluginID,
		BotID:            invocation.BotID,
		AccountID:        invocation.AccountID,
		SessionID:        invocation.SessionID,
		ToolCallID:       invocation.ToolCallID,
		AccountRef:       request.AccountRef,
		ProfileRef:       request.ProfileRef,
		LeaseID:          leaseID,
		Command:          request.Command,
		Outcome:          OutcomeUnknownOutcome,
		Phase:            phase,
		Attempted:        attempted,
		HTMLSHA256:       result.Evidence.HTMLSha256,
		TextSHA256:       result.Evidence.TextSha256,
		SnapshotSHA256:   result.Evidence.SnapshotSha256,
		ScreenshotSHA256: result.Evidence.ScreenshotSha256,
		DownloadSHA256:   result.Evidence.DownloadSha256,
		CreatedAt:        now,
		PurgeAt:          now.Add(j.retention),
	}
	// A collision is practically impossible, but a retry keeps a bad ID
	// generator from turning a durable unknown outcome into a lost command.
	for attempt := 0; attempt < 3; attempt++ {
		entry.JournalID = j.newID()
		if !validJournalToken(entry.JournalID, 256) {
			return JournalEntry{}, fmt.Errorf("%w: generated journalId is invalid", ErrJournalRequest)
		}
		err := j.store.Record(writeCtx, entry)
		if errors.Is(err, ErrJournalExists) {
			continue
		}
		if err != nil {
			auditErr := j.recordAudit(writeCtx, journalEntryAuditEvent(entry, OutcomeFailed, journalAuditErrorCode(err), now))
			return JournalEntry{}, journalWithAuditError(err, auditErr)
		}
		if err := j.recordAudit(writeCtx, journalEntryAuditEvent(entry, OutcomeUnknownOutcome, CodeUnknownOutcome, entry.CreatedAt)); err != nil {
			// The durable row exists; the caller must still see the failure so
			// it does not treat the outcome as reconciled or audited.
			return entry, err
		}
		return entry, nil
	}
	auditErr := j.recordAudit(writeCtx, journalEntryAuditEvent(entry, OutcomeFailed, CodeAdapterUnavailable, now))
	return JournalEntry{}, journalWithAuditError(ErrJournalExists, auditErr)
}

// ForCaller reads one entry for the verified caller. The tenant and all four
// caller identity fields are predicates, so a foreign row is ErrJournalNotFound
// even inside the same tenant.
func (j *Journal) ForCaller(ctx context.Context, invocation Invocation, journalID string) (JournalEntry, error) {
	if j == nil || j.store == nil {
		return JournalEntry{}, ErrJournalUnavailable
	}
	if failure := invocation.Validate(); failure != nil {
		return JournalEntry{}, fmt.Errorf("%w: %s", ErrJournalRequest, failure.Message)
	}
	if !validJournalToken(journalID, 256) {
		return JournalEntry{}, fmt.Errorf("%w: journalId is required", ErrJournalRequest)
	}
	entry, err := j.store.GetForCaller(ctx, invocation.TenantID, journalID, invocation.BotID,
		invocation.AccountID, invocation.SessionID, invocation.ToolCallID)
	if err != nil {
		auditErr := j.recordAudit(ctx, AuditEvent{
			At:         j.now().UTC().Truncate(time.Microsecond),
			Kind:       AuditKindJournal,
			Operation:  AuditOperationRead,
			Scope:      AuditScopeCaller,
			TenantID:   invocation.TenantID,
			BotID:      invocation.BotID,
			AccountID:  invocation.AccountID,
			SessionID:  invocation.SessionID,
			ToolCallID: invocation.ToolCallID,
			PluginID:   invocation.PluginID,
			JournalID:  journalID,
			Outcome:    OutcomeFailed,
			ErrorCode:  journalAuditErrorCode(err),
		})
		return JournalEntry{}, journalWithAuditError(err, auditErr)
	}
	if err := j.recordAudit(ctx, AuditEvent{
		At:         j.now().UTC().Truncate(time.Microsecond),
		Kind:       AuditKindJournal,
		Operation:  AuditOperationRead,
		Scope:      AuditScopeCaller,
		TenantID:   invocation.TenantID,
		BotID:      invocation.BotID,
		AccountID:  invocation.AccountID,
		SessionID:  invocation.SessionID,
		ToolCallID: invocation.ToolCallID,
		PluginID:   invocation.PluginID,
		AccountRef: entry.AccountRef,
		ProfileRef: entry.ProfileRef,
		LeaseID:    entry.LeaseID,
		JournalID:  journalID,
		Command:    entry.Command,
		Outcome:    OutcomeOK,
	}); err != nil {
		return JournalEntry{}, err
	}
	return entry, nil
}

// ForOperator reads one entry by tenant + journalId. The host admin surface
// calls this after authenticating an operator; it is not a model-facing tool.
func (j *Journal) ForOperator(ctx context.Context, tenantID, journalID string) (JournalEntry, error) {
	if j == nil || j.store == nil {
		return JournalEntry{}, ErrJournalUnavailable
	}
	if strings.TrimSpace(tenantID) == "" || !validJournalToken(journalID, 256) {
		return JournalEntry{}, fmt.Errorf("%w: tenant and journalId are required", ErrJournalRequest)
	}
	entry, err := j.store.Get(ctx, tenantID, journalID)
	if err != nil {
		auditErr := j.recordAudit(ctx, AuditEvent{
			At:        j.now().UTC().Truncate(time.Microsecond),
			Kind:      AuditKindJournal,
			Operation: AuditOperationRead,
			Scope:     AuditScopeOperator,
			TenantID:  tenantID,
			JournalID: journalID,
			Outcome:   OutcomeFailed,
			ErrorCode: journalAuditErrorCode(err),
		})
		return JournalEntry{}, journalWithAuditError(err, auditErr)
	}
	if err := j.recordAudit(ctx, AuditEvent{
		At:         j.now().UTC().Truncate(time.Microsecond),
		Kind:       AuditKindJournal,
		Operation:  AuditOperationRead,
		Scope:      AuditScopeOperator,
		TenantID:   tenantID,
		JournalID:  journalID,
		AccountRef: entry.AccountRef,
		ProfileRef: entry.ProfileRef,
		LeaseID:    entry.LeaseID,
		Command:    entry.Command,
		Outcome:    OutcomeOK,
	}); err != nil {
		return JournalEntry{}, err
	}
	return entry, nil
}

// ListForOperator reads a tenant's entries in a time window for an operator.
// The window is [from, to); a zero bound is open. limit outside 1..1000 selects
// 100.
func (j *Journal) ListForOperator(ctx context.Context, tenantID string, from, to time.Time, limit int) ([]JournalEntry, error) {
	if j == nil || j.store == nil {
		return nil, ErrJournalUnavailable
	}
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("%w: tenant is required", ErrJournalRequest)
	}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return nil, fmt.Errorf("%w: from must be before to", ErrJournalRequest)
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	entries, err := j.store.List(ctx, tenantID, from, to, limit)
	if err != nil {
		auditErr := j.recordAudit(ctx, AuditEvent{
			At:        j.now().UTC().Truncate(time.Microsecond),
			Kind:      AuditKindJournal,
			Operation: AuditOperationRead,
			Scope:     AuditScopeOperator,
			TenantID:  tenantID,
			List:      true,
			Limit:     limit,
			Outcome:   OutcomeFailed,
			ErrorCode: journalAuditErrorCode(err),
		})
		return nil, journalWithAuditError(err, auditErr)
	}
	if err := j.recordAudit(ctx, AuditEvent{
		At:        j.now().UTC().Truncate(time.Microsecond),
		Kind:      AuditKindJournal,
		Operation: AuditOperationRead,
		Scope:     AuditScopeOperator,
		TenantID:  tenantID,
		List:      true,
		Limit:     limit,
		Outcome:   OutcomeOK,
	}); err != nil {
		return nil, err
	}
	return entries, nil
}

// Reconcile records the result of reconciling an unknown outcome. The row's
// outcome stays unknown_outcome; only reconciled_at/reconciliation change. A
// second reconciliation is ErrJournalReconciled.
func (j *Journal) Reconcile(ctx context.Context, tenantID, journalID string, reconciliation Reconciliation) (JournalEntry, error) {
	if j == nil || j.store == nil {
		return JournalEntry{}, ErrJournalUnavailable
	}
	if strings.TrimSpace(tenantID) == "" || !validJournalToken(journalID, 256) {
		return JournalEntry{}, fmt.Errorf("%w: tenant and journalId are required", ErrJournalRequest)
	}
	if !reconciliation.Valid() {
		return JournalEntry{}, fmt.Errorf("%w: reconciliation %q", ErrJournalRequest, reconciliation)
	}
	reconciledAt := j.now().UTC().Truncate(time.Microsecond)
	entry, err := j.store.Reconcile(ctx, tenantID, journalID, reconciliation, reconciledAt)
	if err != nil {
		auditErr := j.recordAudit(ctx, AuditEvent{
			At:             reconciledAt,
			Kind:           AuditKindJournal,
			Operation:      AuditOperationReconcile,
			Scope:          AuditScopeOperator,
			TenantID:       tenantID,
			JournalID:      journalID,
			Reconciliation: reconciliation,
			Outcome:        OutcomeFailed,
			ErrorCode:      journalAuditErrorCode(err),
		})
		return JournalEntry{}, journalWithAuditError(err, auditErr)
	}
	if err := j.recordAudit(ctx, AuditEvent{
		At:             reconciledAt,
		Kind:           AuditKindJournal,
		Operation:      AuditOperationReconcile,
		Scope:          AuditScopeOperator,
		TenantID:       tenantID,
		JournalID:      journalID,
		AccountRef:     entry.AccountRef,
		ProfileRef:     entry.ProfileRef,
		LeaseID:        entry.LeaseID,
		Reconciliation: reconciliation,
		Outcome:        OutcomeOK,
	}); err != nil {
		return JournalEntry{}, err
	}
	return entry, nil
}

// PurgeExpired deletes the tenant's entries whose purge_at is <= the current
// time. A host schedules it; this package does not run a background loop.
func (j *Journal) PurgeExpired(ctx context.Context, tenantID string) (int64, error) {
	if j == nil || j.store == nil {
		return 0, ErrJournalUnavailable
	}
	if strings.TrimSpace(tenantID) == "" {
		return 0, fmt.Errorf("%w: tenant is required", ErrJournalRequest)
	}
	now := j.now().UTC().Truncate(time.Microsecond)
	deleted, err := j.store.PurgeExpired(ctx, tenantID, now)
	if err != nil {
		auditErr := j.recordAudit(ctx, AuditEvent{
			At:        now,
			Kind:      AuditKindJournal,
			Operation: AuditOperationPurge,
			Scope:     AuditScopeSystem,
			TenantID:  tenantID,
			Outcome:   OutcomeFailed,
			ErrorCode: journalAuditErrorCode(err),
		})
		return 0, journalWithAuditError(err, auditErr)
	}
	if err := j.recordAudit(ctx, AuditEvent{
		At:        now,
		Kind:      AuditKindJournal,
		Operation: AuditOperationPurge,
		Scope:     AuditScopeSystem,
		TenantID:  tenantID,
		Purged:    deleted,
		Outcome:   OutcomeOK,
	}); err != nil {
		return deleted, err
	}
	return deleted, nil
}

func validJournalToken(value string, max int) bool {
	return value != "" && len(value) <= max && !strings.ContainsAny(value, " \t\r\n")
}
