package browserport

// Shared host executor (change keel-model-browser-tool, S1.1).
//
// The wire handler and the future model-path runtime both dispatch through one
// pipeline: execute -> normalize -> journal unknown_outcome before release ->
// terminal command audit -> lease lifecycle audit -> adapter lease-event
// drain. Authentication stays outside this file: the wire keeps its loopback,
// secret and signed-envelope checks, while the host runtime derives the trusted
// Invocation from the session/run principal. The executor only accepts a
// host-derived requestId; it is validated as a journal token and the same value
// is used for the command audit row and any unknown-outcome journal row.

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// DefaultHumanRenewalInterval is the bounded ticker interval the host executor
// uses to renew a lease while a needs_human continuation is pending. Renewal is
// never used for ordinary commands or idle leases, so an abandoned open expires
// at the adapter's idle TTL.
const DefaultHumanRenewalInterval = 30 * time.Second

// ExecutorOptions wires the shared host pipeline. Port and Audit are mandatory:
// a browser command is never dispatched or released without a durable audit
// row. A nil Journal refuses unknown_outcome fail-closed, exactly as the wire
// does.
type ExecutorOptions struct {
	Port    Port
	Audit   *Auditor
	Journal *Journal
	// Adapter names the bound adapter in audit rows ("mock", "unavailable", a
	// real adapter). Empty keeps the field absent.
	Adapter string
	// Logger receives structured failures that have no caller to refuse, such
	// as a lease-expiry audit write that must stay queued. Nil discards them.
	Logger *slog.Logger
	// Now is the clock used for duration, audit timestamps and the 60-minute
	// max-lifetime guard. Nil uses time.Now UTC.
	Now func() time.Time
	// HumanRenewalInterval bounds the needs_human review ticker. <= 0 uses
	// DefaultHumanRenewalInterval (30s). Tests may inject a shorter interval.
	HumanRenewalInterval time.Duration
}

// Executor is the shared host-side BrowserPort pipeline. It is safe for
// concurrent use; lease-event draining is serialized so two concurrent callers
// cannot acknowledge each other's queued expiry events.
type Executor struct {
	port            Port
	audit           *Auditor
	journal         *Journal
	adapter         string
	log             *slog.Logger
	now             func() time.Time
	renewalInterval time.Duration
	// leaseAuditMu serializes peek/ack drain across concurrent callers.
	leaseAuditMu sync.Mutex
	// lifecycleCtx bounds the model-path human-renewal tickers. Close cancels it
	// and waits for every ticker to stop; no other code uses it as a parent.
	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	renewalMu       sync.Mutex
	renewals        map[string]*humanRenewal
	closeOnce       sync.Once
}

// humanRenewal is one pending needs_human continuation kept alive through
// Port.Heartbeat. It stops on resume/release/close that ends the challenge, a
// lease_lost/policy_denied result, the 60-minute max lifetime, session/run
// termination, or Close.
type humanRenewal struct {
	leaseID    string
	invocation Invocation
	accountRef AccountRef
	profileRef ProfileRef
	requestID  string
	// startedAt is the executor-clock instant renewal began. Renewal never runs
	// more than DefaultLeaseMaxLifetime past it; the adapter also refuses any
	// heartbeat past the lease's own absolute lifetime.
	startedAt time.Time
	cancel    context.CancelFunc
	done      chan struct{}
}

// NewExecutor validates the wiring. A missing port or audit writer fails at
// construction instead of degrading to an anonymous or un-auditable port.
func NewExecutor(opts ExecutorOptions) (*Executor, error) {
	if opts.Port == nil {
		return nil, errors.New("browserport: executor port is required")
	}
	if opts.Audit == nil {
		return nil, errors.New("browserport: executor audit writer is required")
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	interval := opts.HumanRenewalInterval
	if interval <= 0 {
		interval = DefaultHumanRenewalInterval
	}
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	return &Executor{
		port:            opts.Port,
		audit:           opts.Audit,
		journal:         opts.Journal,
		adapter:         opts.Adapter,
		log:             log,
		now:             now,
		renewalInterval: interval,
		lifecycleCtx:    lifecycleCtx,
		lifecycleCancel: lifecycleCancel,
		renewals:        make(map[string]*humanRenewal),
	}, nil
}

// Execution is the host outcome of one command. Err is non-nil when the result
// was withheld fail-closed (an audit or unknown-outcome journal write failed):
// callers MUST NOT release Result and must surface Err as a non-retryable
// adapter_unavailable failure. InvalidOutcome reports that the adapter returned
// a contract-violating result which normalization repaired; callers surface
// Result.Error as a typed failure instead of releasing the result.
type Execution struct {
	Result         Result
	InvalidOutcome bool
	Err            *Error
}

// auditFailureError is the fail-closed refusal for a result whose terminal
// audit trail could not be written. It is deliberately non-retryable: a side
// effect may already have happened and the caller must treat the outcome as
// unknown, not as a success.
func auditFailureError() *Error {
	return &Error{
		Code:      CodeAdapterUnavailable,
		Message:   "the browser port audit trail is unavailable; the command result was not released",
		Retryable: false,
	}
}

// invalidRequestIDError refuses a host-derivation bug before dispatch. The
// model never supplies a requestId; an invalid value is a host error, not a
// caller retry.
func invalidRequestIDError() *Error {
	return &Error{
		Code:      CodeAdapterUnavailable,
		Message:   "the browser request id is not a valid journal token",
		Retryable: false,
	}
}

// Execute runs one command/control operation through the shared host pipeline.
// requestID must be a valid journal token (non-empty, at most 128 bytes, no
// whitespace); it is the stable correlation id of this call and appears in the
// command audit row and, for unknown_outcome, the journal row. Execute never
// starts host lease renewal: the sidecar wire keeps its caller-driven heartbeat
// behavior unchanged.
func (e *Executor) Execute(ctx context.Context, request Request, requestID string) Execution {
	return e.execute(ctx, request, requestID, false)
}

// ExecuteModel is the model-path entry of the same pipeline. It is identical to
// Execute except that a needs_human result starts a bounded host renewal ticker
// for that lease (Port.Heartbeat only), and a terminating call stops it. The
// caller passes the same host-derived requestID used for audit and journal.
func (e *Executor) ExecuteModel(ctx context.Context, request Request, requestID string) Execution {
	return e.execute(ctx, request, requestID, true)
}

func (e *Executor) execute(ctx context.Context, request Request, requestID string, renewHuman bool) Execution {
	if !validJournalToken(requestID, 128) {
		return Execution{Err: invalidRequestIDError()}
	}
	started := e.now()
	result := e.port.Execute(ctx, request)
	duration := e.now().Sub(started)
	// A side effect may already have happened. Journal and terminal audit run
	// on a detached bounded context so request cancellation/deadline cannot be
	// used to suppress them; only a real store failure fails closed.
	persistCtx, persistCancel := auditWriteContext(ctx)
	defer persistCancel()
	result, invalidOutcome := normalizeWireResult(result)
	if result.Outcome == OutcomeUnknownOutcome {
		if e.journal == nil {
			// The host cannot durably record an unknown outcome without its
			// journal: refuse the result rather than release an unreconcilable
			// terminal outcome.
			if err := e.audit.Record(persistCtx, AuditEventOfResult(request, requestID, e.adapter, result, duration, started)); err != nil {
				return e.withheldExecution(result, invalidOutcome, auditFailureError(), renewHuman, request)
			}
			return e.withheldExecution(result, invalidOutcome, &Error{
				Code:      CodeAdapterUnavailable,
				Message:   "the unknown outcome cannot be journalled by this host",
				Retryable: false,
			}, renewHuman, request)
		}
		entry, journalErr := e.journal.RecordUnknown(persistCtx, request.Invocation, requestID, request, result)
		if journalErr != nil {
			// The durable journal write (or its own audit row) failed. The
			// command must not look like a reconciled success. Keep the id in
			// the command row when the durable row exists so an operator can
			// link the two even though the caller got a refusal.
			if entry.JournalID != "" {
				result.JournalID = entry.JournalID
			}
			if err := e.audit.Record(persistCtx, AuditEventOfResult(request, requestID, e.adapter, result, duration, started)); err != nil {
				return e.withheldExecution(result, invalidOutcome, auditFailureError(), renewHuman, request)
			}
			return e.withheldExecution(result, invalidOutcome, &Error{
				Code:      CodeAdapterUnavailable,
				Message:   "the unknown outcome could not be journalled",
				Retryable: false,
			}, renewHuman, request)
		}
		result.JournalID = entry.JournalID
	}
	if err := e.audit.Record(persistCtx, AuditEventOfResult(request, requestID, e.adapter, result, duration, started)); err != nil {
		return e.withheldExecution(result, invalidOutcome, auditFailureError(), renewHuman, request)
	}
	if err := e.auditLeaseLifecycle(persistCtx, request, requestID, result, started); err != nil {
		return e.withheldExecution(result, invalidOutcome, auditFailureError(), renewHuman, request)
	}
	if err := e.SweepLeaseAudits(persistCtx); err != nil {
		return e.withheldExecution(result, invalidOutcome, auditFailureError(), renewHuman, request)
	}
	if renewHuman {
		e.afterModelResult(request, result, requestID)
	}
	return Execution{Result: result, InvalidOutcome: invalidOutcome}
}

// withheldExecution returns a fail-closed refusal. A withheld result was never
// released to the caller, so any pending human renewal for the addressed lease
// is stopped rather than keeping an unknown lease alive.
func (e *Executor) withheldExecution(result Result, invalidOutcome bool, err *Error, renewHuman bool, request Request) Execution {
	if renewHuman {
		if leaseID := leaseIDOf(request, result); leaseID != "" {
			e.StopRenewal(leaseID)
		}
	}
	return Execution{Result: result, InvalidOutcome: invalidOutcome, Err: err}
}

// afterModelResult updates the pending human-renewal set from one model result.
// Only a needs_human outcome keeps/creates renewal; resume that resolves,
// release/close, lease_lost/policy_denied, a lost/expired/released lease, and
// run/session termination stop it.
func (e *Executor) afterModelResult(request Request, result Result, requestID string) {
	leaseID := leaseIDOf(request, result)
	if leaseID == "" {
		return
	}
	// Remember when this lease first entered pending-human renewal so a still
	// pending resume cannot reset the host's 60-minute renewal bound.
	previousStart := e.renewalStartedAt(leaseID)
	stop := false
	switch request.Command {
	case CommandResume, CommandRelease, CommandClose:
		stop = true
	}
	if result.Error != nil && (result.Error.Code == CodeLeaseLost || result.Error.Code == CodePolicyDenied) {
		stop = true
	}
	if result.Lease != nil && (result.Lease.State == LeaseLost || result.Lease.State == LeaseExpired || result.Lease.State == LeaseReleased) {
		stop = true
	}
	if result.Outcome == OutcomeTimeout || result.Outcome == OutcomeCancelled {
		stop = true
	}
	if stop {
		e.StopRenewal(leaseID)
	}
	// A needs_human result leaves a human continuation pending, so renewal
	// starts (or re-arms after a resume that is still pending). Ordinary
	// successful/failed commands never start renewal.
	if result.Outcome == OutcomeNeedsHuman {
		e.startHumanRenewal(request, leaseID, requestID, previousStart)
	}
}

// renewalStartedAt returns the current renewal start bound for leaseID, or the
// zero time when no renewal is pending.
func (e *Executor) renewalStartedAt(leaseID string) time.Time {
	e.renewalMu.Lock()
	defer e.renewalMu.Unlock()
	if renewal, ok := e.renewals[leaseID]; ok {
		return renewal.startedAt
	}
	return time.Time{}
}

func leaseIDOf(request Request, result Result) string {
	if result.LeaseID != "" {
		return result.LeaseID
	}
	if result.Lease != nil && result.Lease.LeaseID != "" {
		return result.Lease.LeaseID
	}
	if result.State != nil && result.State.Lease.LeaseID != "" {
		return result.State.Lease.LeaseID
	}
	return request.LeaseID
}

func (e *Executor) startHumanRenewal(request Request, leaseID, requestID string, previousStart time.Time) {
	e.renewalMu.Lock()
	if e.renewals == nil {
		e.renewalMu.Unlock()
		return
	}
	if existing, ok := e.renewals[leaseID]; ok {
		// Refresh the identity/request correlation; the ticker goroutine is
		// already running and its original start bound is kept.
		existing.invocation = request.Invocation
		existing.accountRef = request.AccountRef
		existing.profileRef = request.ProfileRef
		existing.requestID = requestID
		e.renewalMu.Unlock()
		return
	}
	startedAt := previousStart
	if startedAt.IsZero() {
		startedAt = e.now()
	}
	ctx, cancel := context.WithCancel(e.lifecycleCtx)
	renewal := &humanRenewal{
		leaseID:    leaseID,
		invocation: request.Invocation,
		accountRef: request.AccountRef,
		profileRef: request.ProfileRef,
		requestID:  requestID,
		startedAt:  startedAt,
		cancel:     cancel,
		done:       make(chan struct{}),
	}
	e.renewals[leaseID] = renewal
	e.renewalMu.Unlock()
	go e.runHumanRenewal(ctx, renewal)
}

func (e *Executor) runHumanRenewal(ctx context.Context, renewal *humanRenewal) {
	defer close(renewal.done)
	defer e.forgetRenewal(renewal)
	ticker := time.NewTicker(e.renewalInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !e.renewOnce(ctx, renewal) {
				return
			}
		}
	}
}

// renewOnce sends one bounded Port.Heartbeat and returns whether renewal should
// continue. A heartbeat that fails, loses the lease, or reaches the 60-minute
// maximum stops the ticker; the next model call then observes lease_lost from
// the adapter rather than a fabricated continuation.
func (e *Executor) renewOnce(ctx context.Context, renewal *humanRenewal) bool {
	if ctx.Err() != nil {
		return false
	}
	e.renewalMu.Lock()
	invocation, accountRef, profileRef, requestID, startedAt := renewal.invocation,
		renewal.accountRef, renewal.profileRef, renewal.requestID, renewal.startedAt
	e.renewalMu.Unlock()
	if !startedAt.IsZero() && !e.now().Before(startedAt.Add(DefaultLeaseMaxLifetime)) {
		return false
	}
	beatCtx, cancel := context.WithTimeout(ctx, DefaultWireDeadline)
	defer cancel()
	_, failure, auditErr := e.Heartbeat(beatCtx, invocation, accountRef, profileRef, renewal.leaseID, requestID)
	if auditErr != nil {
		e.log.Error("browser port human renewal audit write failed; renewal stopped",
			"tenant", invocation.TenantID, "lease_id", renewal.leaseID, "err", auditErr)
		return false
	}
	if failure != nil {
		e.log.Warn("browser port human renewal refused; renewal stopped",
			"tenant", invocation.TenantID, "lease_id", renewal.leaseID,
			"code", string(failure.Code))
		return false
	}
	return true
}

func (e *Executor) forgetRenewal(renewal *humanRenewal) {
	e.renewalMu.Lock()
	defer e.renewalMu.Unlock()
	if current, ok := e.renewals[renewal.leaseID]; ok && current == renewal {
		delete(e.renewals, renewal.leaseID)
	}
}

// RenewalCount reports the number of pending needs_human renewals. It is a
// host/test observability helper; callers only use it to verify stop paths.
func (e *Executor) RenewalCount() int {
	if e == nil {
		return 0
	}
	e.renewalMu.Lock()
	defer e.renewalMu.Unlock()
	return len(e.renewals)
}

// StopRenewal stops the pending needs_human renewal for one lease and waits for
// its ticker goroutine to exit. It is safe to call for a lease that has no
// pending renewal.
func (e *Executor) StopRenewal(leaseID string) {
	if leaseID == "" {
		return
	}
	e.renewalMu.Lock()
	renewal := e.renewals[leaseID]
	if renewal != nil {
		delete(e.renewals, leaseID)
	}
	e.renewalMu.Unlock()
	if renewal == nil {
		return
	}
	renewal.cancel()
	<-renewal.done
}

// StopSessionRenewals stops every pending human renewal belonging to one run's
// trusted session, for run/session termination. It waits for each ticker to
// exit.
func (e *Executor) StopSessionRenewals(tenantID, sessionID string) {
	var stopped []*humanRenewal
	e.renewalMu.Lock()
	for leaseID, renewal := range e.renewals {
		if renewal.invocation.TenantID == tenantID && renewal.invocation.SessionID == sessionID {
			delete(e.renewals, leaseID)
			stopped = append(stopped, renewal)
		}
	}
	e.renewalMu.Unlock()
	for _, renewal := range stopped {
		renewal.cancel()
	}
	for _, renewal := range stopped {
		<-renewal.done
	}
}

// Close stops every pending human renewal and releases the executor's lifecycle
// context. It is idempotent and is the host shutdown/run-termination path.
func (e *Executor) Close() {
	e.closeOnce.Do(func() {
		e.renewalMu.Lock()
		renewals := make([]*humanRenewal, 0, len(e.renewals))
		for leaseID, renewal := range e.renewals {
			delete(e.renewals, leaseID)
			renewals = append(renewals, renewal)
		}
		e.renewalMu.Unlock()
		e.lifecycleCancel()
		for _, renewal := range renewals {
			renewal.cancel()
		}
		for _, renewal := range renewals {
			<-renewal.done
		}
	})
}

// Heartbeat renews one lease through Port.Heartbeat and writes the heartbeat
// audit row plus queued lease transitions. The first return is the adapter's
// lease info or typed refusal; the final error is a host audit or requestId
// validation failure (the caller withholds the result as non-retryable
// adapter_unavailable). Wildcard requestId validation matches Execute.
func (e *Executor) Heartbeat(ctx context.Context, invocation Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID, requestID string) (LeaseInfo, *Error, error) {
	if !validJournalToken(requestID, 128) {
		return LeaseInfo{}, nil, invalidRequestIDError()
	}
	started := e.now()
	lease, failure := e.port.Heartbeat(ctx, invocation, accountRef, profileRef, leaseID)
	duration := e.now().Sub(started)
	// The terminal row is detached from the request: a disconnected caller or
	// expired deadline must not suppress the audit of a heartbeat that may
	// already have renewed a lease.
	persistCtx, persistCancel := auditWriteContext(ctx)
	defer persistCancel()
	if err := e.audit.Record(persistCtx, AuditEventOfHeartbeat(invocation, accountRef,
		profileRef, leaseID, requestID, e.adapter, lease, failure, duration, started)); err != nil {
		return LeaseInfo{}, failure, err
	}
	if err := e.SweepLeaseAudits(persistCtx); err != nil {
		return LeaseInfo{}, failure, err
	}
	return lease, failure, nil
}

// auditLeaseLifecycle records the acquire/release/close transitions that have a
// call of their own. Expiry/lost transitions are drained from the adapter
// because no caller observes them.
func (e *Executor) auditLeaseLifecycle(ctx context.Context, request Request, requestID string, result Result, at time.Time) error {
	leaseID := result.LeaseID
	if leaseID == "" && result.Lease != nil {
		leaseID = result.Lease.LeaseID
	}
	if leaseID == "" {
		leaseID = request.LeaseID
	}
	var operation AuditOperation
	switch request.Command {
	case CommandOpen:
		// A lease id means the adapter acquired the profile even when the
		// command later failed (for example a redaction failure); the acquire
		// transition is still attributable.
		if leaseID == "" {
			return nil
		}
		operation = AuditOperationAcquire
	case CommandRelease:
		if result.Outcome != OutcomeOK {
			return nil
		}
		operation = AuditOperationRelease
	case CommandClose:
		if result.Outcome != OutcomeOK {
			return nil
		}
		operation = AuditOperationClose
	default:
		return nil
	}
	return e.audit.Record(ctx, AuditEvent{
		At:         at,
		Kind:       AuditKindLease,
		Operation:  operation,
		Scope:      AuditScopeCaller,
		Adapter:    e.adapter,
		TenantID:   request.Invocation.TenantID,
		BotID:      request.Invocation.BotID,
		AccountID:  request.Invocation.AccountID,
		SessionID:  request.Invocation.SessionID,
		ToolCallID: request.Invocation.ToolCallID,
		PluginID:   request.Invocation.PluginID,
		AccountRef: request.AccountRef,
		ProfileRef: request.ProfileRef,
		LeaseID:    leaseID,
		RequestID:  requestID,
		Outcome:    OutcomeOK,
	})
}

// SweepLeaseAudits writes the expiry/lost transitions an adapter collected.
// It peeks first and acknowledges one event only after its audit row is
// durable, so a ledger failure cannot discard the failed or remaining events.
// The queue is adapter-owned; the executor serializes concurrent drains so two
// callers cannot acknowledge each other's events.
func (e *Executor) SweepLeaseAudits(ctx context.Context) error {
	drainer, ok := e.port.(LeaseEventDrainer)
	if !ok {
		return nil
	}
	e.leaseAuditMu.Lock()
	defer e.leaseAuditMu.Unlock()
	events := drainer.PeekLeaseEvents()
	for _, event := range events {
		if err := e.audit.Record(ctx, AuditEventOfLeaseEvent(event, e.adapter)); err != nil {
			if e.log != nil {
				e.log.Error("browser port lease audit write failed; event retained",
					"tenant", event.TenantID, "lease_id", event.LeaseID,
					"reason", string(event.Reason), "err", err)
			}
			return err
		}
		drainer.AckLeaseEvents(1)
	}
	return nil
}

// normalizeWireResult keeps the audit ledger truthful when an adapter returns a
// contract-violating result. It never turns a non-success into success: an
// invalid or missing outcome becomes failed/adapter_unavailable, and a typed
// non-ok outcome without an error code receives the matching closed code.
func normalizeWireResult(result Result) (Result, bool) {
	if !result.Outcome.Valid() {
		result.Outcome = OutcomeFailed
		if result.Error == nil || !result.Error.Code.Valid() {
			result.Error = &Error{Code: CodeAdapterUnavailable, Message: "the adapter returned no typed outcome"}
		}
		return result, true
	}
	if result.Outcome == OutcomeOK {
		if result.Error != nil {
			if result.Error.Code.Valid() {
				result.Outcome = OutcomeFailed
			} else {
				result.Error = nil
			}
		}
		return result, false
	}
	if result.Error == nil || !result.Error.Code.Valid() {
		code := CodeAdapterUnavailable
		switch result.Outcome {
		case OutcomeNeedsHuman:
			code = CodeNeedsHuman
		case OutcomeTimeout:
			code = CodeTimeout
		case OutcomeCancelled:
			code = CodeCancelled
		case OutcomeUnknownOutcome:
			code = CodeUnknownOutcome
		}
		result.Error = &Error{
			Code:      code,
			Message:   "the adapter returned a typed outcome without an error code",
			Retryable: false,
		}
	}
	return result, false
}
