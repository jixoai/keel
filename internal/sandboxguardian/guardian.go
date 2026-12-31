// Package sandboxguardian implements the guardian decision chain of the
// sandbox capability (change keel-sandbox, slice 2).
//
// A guardian rule in internal/sandbox intercepts one command, builtin or file
// request. This package turns that interception into a real, durable
// harnessext decision on the owning (parent) Bot's session:
//
//   - the session is resolved from the run's session up the sub-agent parent
//     chain to the highest session owned by the sandbox owner. The decision is
//     opened there, so the parent conversation (the free session) is the one
//     asked, not the blocked child that made the request;
//   - the decision carries a bounded prompt, Allow/Deny options, free text for
//     a reason, and the sandbox's guardian deadline; it is the same primitive
//     the approve tool and the HTTP decision routes use, so it is listed by
//     GET /v1/sessions/{id}/decisions and emitted on the decision SSE stream;
//   - the answer is accepted only from that exact session and the sandbox
//     owner principal (bot or account). A child, a sibling, another tenant or
//     the owner's other session is refused;
//   - no answer, a deadline, a cancelled run, a missing transport or a missing
//     parent session is a denial with a stable reason. A late answer after the
//     deadline is refused as stale; it never resurrects the request.
//
// The decision row is the durable guardian record (request, prompt, deadline,
// answer, answeredBy). The approval provenance row (when wired) records who
// answered and over which channel; the sandbox service's structured
// `sandbox.guardian` log row records the requester, rule, resolved command or
// path and the decision.
//
// Authority: in this slice the authoritative object is the sandbox.Definition
// profile the service executes (name-keyed and process-local). The guardian
// request carries that definition's Owner; the transport never reads the
// device-sandbox address row or a grant table, so it adds no second identity
// surface. When keel-bash-modules binds the address row to the profile, that
// binding decides which owner is authoritative; GuardianRequest.Owner is the
// only input the guardian chain needs to change. For a project/Bot-granted
// sandbox the parent Bot is the sandbox OWNER (bot handle, else owning
// account), never the caller and never the grantee: a grant authorizes a run,
// it does not transfer the decision. A session-less run cannot ask
// (guardian_unavailable), matching the nil-Guardian default.
package sandboxguardian

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accessmode"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/sandbox"
)

// Decision vocabulary. The kind is the dedicated guardian kind on the existing
// approval decision family: the HTTP answer route records who answered
// (approval provenance) exactly like a human confirm, while the kind keeps the
// guardian identity explicit.
const (
	// GuardianKind is the decision kind a guardian question is opened with.
	GuardianKind = approval.KindGuardian
	// AllowOption and DenyOption are the only options a guardian decision
	// carries. Anything else is a denial.
	AllowOption = "allow"
	DenyOption  = "deny"

	guardianPromptLimit       = 2048
	guardianReasonLimit       = 512
	guardianProvenanceTimeout = 5 * time.Second
	defaultPendingTTL         = 10 * time.Minute
	maxPendingRequests        = 1024
)

// Transport failures. They are wrapped by the calls below; the sandbox runner
// maps sandbox.ErrGuardianTimeout and sandbox.ErrGuardianUnavailable onto its
// stable denial vocabulary, every other error is a denial too.
var (
	// ErrNotBound reports that the product layer has not installed the decision
	// broker yet. The request is denied (fail closed), never allowed.
	ErrNotBound = errors.New("sandboxguardian: the decision broker is not wired")
	// ErrRequestNotFound reports an unknown request id. It is also the answer
	// for a foreign tenant, so one tenant cannot probe another's requests.
	ErrRequestNotFound = errors.New("sandboxguardian: guardian request not found")
	// ErrNotOwner reports a caller that is not the sandbox owner.
	ErrNotOwner = errors.New("sandboxguardian: only the sandbox owner may decide")
	// ErrNotParent reports a caller whose session is not the session the
	// decision was opened on. The parent Bot's other sessions are refused too:
	// the answer is bound to exactly one decision conversation.
	ErrNotParent = errors.New("sandboxguardian: only the owning parent session may decide")
	// ErrStale reports a request that already reached a terminal state (an
	// answer, a timeout or a cancellation). A late answer must not revive it.
	ErrStale = errors.New("sandboxguardian: guardian request is already settled")
	// ErrInvalidDecision reports an answer outside the allow/deny vocabulary.
	ErrInvalidDecision = errors.New("sandboxguardian: decision must be allow or deny")
)

// Options configures a Transport.
type Options struct {
	// Sessions resolves the owning parent session of a request. Nil denies
	// every request with sandbox.ErrGuardianUnavailable.
	Sessions SessionResolver
	// AccessModes reads the owning session's per-session access mode (change
	// keel-composer-model-context-access, #745). Nil keeps `ask`: every guardian
	// request opens a human decision, exactly as before the change.
	AccessModes accessmode.Reader
	Logger      *slog.Logger
	// Now overrides the clock (tests). It is used only for pending-entry
	// bookkeeping; decision deadlines are the broker's.
	Now func() time.Time
}

// Transport implements sandbox.Guardian over the harnessext decision broker.
// It is safe for concurrent use. Bind installs the product-layer services after
// boot; before Bind (or with a nil broker) it refuses every request.
type Transport struct {
	sessions    SessionResolver
	accessModes accessmode.Reader
	logger      *slog.Logger
	now         func() time.Time

	mu        sync.Mutex
	decisions *harnessext.DecisionBroker
	approvals *approval.Service
	pending   map[string]*pendingRequest

	// beforeExpire is a test seam: it runs before the durable expiry settles a
	// wait the caller already ended, so a test can deterministically make an
	// answer win the broker key first. afterOpen runs before Decide waits, so a
	// test can cancel the wait deterministically. afterOpenReturned runs right
	// after decisions.Open returns, before Decide parses the decision id: it
	// pins the window where the durable row exists while the pending entry must
	// already be answerable. Production leaves all three nil.
	beforeExpire      func()
	afterOpen         func()
	afterOpenReturned func()
	// beforeOpen, when set, runs BEFORE decisions.Open: an answer (built from
	// the deterministic decision id) can race ahead of the durable write, which
	// must be refused as ErrRequestNotFound by the broker path rather than as an
	// internal error. Production leaves it nil.
	beforeOpen func()
}

type pendingRequest struct {
	request    sandbox.GuardianRequest
	decisionID uuid.UUID
	sessionID  uuid.UUID
	settled    bool
	outcome    sandbox.GuardianDecision
	err        error
	settledAt  time.Time
}

// New builds a transport. It has no decision broker until Bind is called; that
// is intentional, because the broker is assembled by the product layer after
// the sandbox service and its tool are constructed.
func New(opts Options) *Transport {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Transport{
		sessions:    opts.Sessions,
		accessModes: opts.AccessModes,
		logger:      opts.Logger,
		now:         opts.Now,
		pending:     make(map[string]*pendingRequest),
	}
}

// Bind installs the product-layer decision broker (and, when available, the
// approval provenance service). It is idempotent; a later call replaces the
// previous deps (a rebooted product layer). A nil broker keeps the transport
// fail closed.
func (t *Transport) Bind(decisions *harnessext.DecisionBroker, approvals *approval.Service, logger *slog.Logger) {
	if t == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.decisions = decisions
	t.approvals = approvals
	t.logger = logger
}

// Decide implements sandbox.Guardian. It opens one durable decision on the
// owning parent session and waits for its terminal state. Every error path is a
// denial: a missing broker/session, an open failure, a wait failure, a timeout
// or a non-answer all return without allowing the intercepted action.
func (t *Transport) Decide(ctx context.Context, request sandbox.GuardianRequest) (sandbox.GuardianDecision, error) {
	if t == nil {
		return sandbox.GuardianDecision{}, sandbox.ErrGuardianUnavailable
	}
	decisions, sessions := t.deps()
	if decisions == nil || sessions == nil {
		return sandbox.GuardianDecision{}, fmt.Errorf("%w: %v", sandbox.ErrGuardianUnavailable, ErrNotBound)
	}
	if request.TenantID == uuid.Nil || request.CallerSessionID == uuid.Nil || request.SandboxID == uuid.Nil {
		return sandbox.GuardianDecision{}, fmt.Errorf("%w: the request has no tenant, sandbox or caller session", sandbox.ErrGuardianUnavailable)
	}
	deadline := request.Deadline
	timeout := time.Until(deadline)
	if timeout <= 0 {
		return sandbox.GuardianDecision{
			Reason: "the guardian deadline had already passed",
		}, sandbox.ErrGuardianTimeout
	}
	sessionID, err := sessions.GuardianSession(ctx, request.TenantID, request.CallerSessionID, request.Owner)
	if err != nil {
		return sandbox.GuardianDecision{}, fmt.Errorf("%w: resolve the owning parent session: %v",
			sandbox.ErrGuardianUnavailable, err)
	}
	// Session access mode (change keel-composer-model-context-access, #745):
	// full auto-allows every guardian request; auto auto-allows only a
	// non-destructive file action (read/stat/lstat/readlink/readdir). Both still
	// run after the sandbox rule evaluation, so a deny rule is already refused.
	if mode := accessmode.ModeOf(ctx, t.accessModes, request.TenantID, sessionID); mode != accessmode.Ask {
		if mode == accessmode.Full || autoAllowableFileAction(request) {
			outcome := sandbox.GuardianDecision{
				Allowed:   true,
				DecidedBy: accessModeDecidedBy(mode),
				Reason:    "session access mode is " + mode,
			}
			// Fail closed: an auto-allow without its durable completed provenance
			// row is refused rather than allowed silently (change
			// keel-composer-model-context-access, #745 P1-2).
			if err := t.recordAccessModeAllow(request, sessionID, mode, outcome); err != nil {
				t.settle(request.ID, sandbox.GuardianDecision{Reason: "access-mode allow provenance failed"}, err)
				return sandbox.GuardianDecision{}, fmt.Errorf("%w: access-mode allow provenance: %v", sandbox.ErrGuardianUnavailable, err)
			}
			return outcome, nil
		}
	}
	// Register the pending request BEFORE the durable decision is opened. The
	// decision id is deterministic (DecisionIDFor), so the entry can be recorded
	// up front: as soon as the durable row is visible to any answerer, Answer and
	// AuthorizeGuardianAnswer already find the pending request (no
	// answer-before-remember window). An answer that races ahead of the write
	// gets a well-defined not-found refusal from the broker path.
	var pending *pendingRequest
	var expectedID uuid.UUID
	if request.ID != "" {
		expectedID = harnessext.DecisionIDFor(request.TenantID, sessionID, request.ID)
		pending = t.registerPending(request, expectedID, sessionID)
	}
	rollback := func() {
		if pending != nil {
			t.forgetPending(request.ID, pending)
		}
	}
	if t.beforeOpen != nil {
		t.beforeOpen()
	}
	runScope, _ := harnessext.RunScopeFromContext(ctx)
	decision, _, err := decisions.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID:      request.TenantID,
		SessionID:     sessionID,
		RunID:         runScope.RunID,
		AttemptID:     runScope.AttemptID,
		RequestID:     request.ID,
		Kind:          GuardianKind,
		Prompt:        guardianPrompt(request),
		Options:       []harnessext.DecisionOption{{ID: AllowOption, Label: "Allow"}, {ID: DenyOption, Label: "Deny"}},
		AllowFreeText: true,
		// A guardian prompt carries sandbox layout and command text, never a
		// secret; the masking marker stays false explicitly.
		Sensitive: false,
		Timeout:   timeout,
	})
	if err != nil {
		rollback()
		return sandbox.GuardianDecision{}, fmt.Errorf("open guardian decision: %w", err)
	}
	if t.afterOpenReturned != nil {
		t.afterOpenReturned()
	}
	decisionID, err := uuid.Parse(decision.DecisionID)
	if err != nil {
		rollback()
		return sandbox.GuardianDecision{}, fmt.Errorf("invalid guardian decision id: %w", err)
	}
	if pending != nil {
		if decisionID != expectedID {
			rollback()
			return sandbox.GuardianDecision{}, fmt.Errorf("invalid guardian decision id: %s does not match request %q", decisionID, request.ID)
		}
	} else {
		// A request without an id cannot be pre-registered on a stable key; fall
		// back to the post-open registration.
		t.remember(request, decisionID, sessionID)
	}
	t.recordOpen(request, decision, sessionID)
	if t.afterOpen != nil {
		t.afterOpen()
	}

	settled, waitErr := decisions.Wait(ctx, request.TenantID, sessionID, decisionID)
	if waitErr != nil {
		if errors.Is(waitErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// The broker's in-process timer can lag under load. Settle the durable
			// row before reporting the deny; an answer may have won the broker key
			// first, in which case the row is answered and that answer stands.
			return t.settleWaitFailure(decisions, request, sessionID, decisionID, decision,
				"guardian deadline passed",
				"the guardian request timed out",
				fmt.Errorf("%w after %s", sandbox.ErrGuardianTimeout, timeout))
		}
		// A cancelled wait must leave a terminal row (or honor an answer that won
		// the broker key first): an open decision would otherwise stay answerable
		// after the run stopped waiting. The same answered-row rule as the timeout
		// branch applies, so Decide never returns a denial while the row is
		// answered.
		return t.settleWaitFailure(decisions, request, sessionID, decisionID, decision,
			"guardian wait cancelled",
			"the guardian wait ended: "+waitErr.Error(),
			fmt.Errorf("guardian wait: %w", waitErr))
	}
	if settled.Status == harnessext.DecisionAnswered && settled.Answer == nil {
		return t.failUnsettled(request, decisionID, errors.New("the durable decision is answered without an answer"))
	}
	if settled.Status != harnessext.DecisionAnswered {
		reason := "the guardian decision reached " + string(settled.Status)
		outcome := sandbox.GuardianDecision{Reason: reason}
		if settled.Status == harnessext.DecisionTimedOut {
			t.settle(request.ID, outcome, sandbox.ErrGuardianTimeout)
			t.recordOutcome(decision, approval.StatusTimedOut)
			return outcome, fmt.Errorf("%w: %s", sandbox.ErrGuardianTimeout, reason)
		}
		if settled.Status == harnessext.DecisionCancelled {
			t.recordOutcome(decision, approval.StatusCancelled)
		}
		t.settle(request.ID, outcome, ErrStale)
		return outcome, errors.New(reason)
	}
	outcome := guardianDecisionFromAnswer(settled.Answer)
	t.settle(request.ID, outcome, nil)
	return outcome, nil
}

// settleWaitFailure settles the durable decision after Wait ended without an
// answer. Expire is the arbitration point: it either transitions an open row to
// timed_out, reports an answer that won the key first, or reports a terminal
// row unchanged. A successful answer is returned; only a terminal row may be
// denied. If Expire fails twice the row is read back so an answered row is
// still honored; an open or unreadable row fails closed instead of returning a
// denial that contradicts it.
func (t *Transport) settleWaitFailure(decisions *harnessext.DecisionBroker, request sandbox.GuardianRequest, sessionID, decisionID uuid.UUID, opened harnessext.Decision, detail, reason string, denial error) (sandbox.GuardianDecision, error) {
	if t.beforeExpire != nil {
		t.beforeExpire()
	}
	expired, _, expireErr := t.expireDurable(decisions, request, sessionID, decisionID, detail)
	if expireErr != nil {
		current, found, readErr := t.readDurable(decisions, request.TenantID, sessionID, decisionID)
		switch {
		case readErr != nil:
			return t.failUnsettled(request, decisionID, fmt.Errorf("expire failed (%v) and the read-back failed: %w", expireErr, readErr))
		case !found:
			return t.failUnsettled(request, decisionID, fmt.Errorf("expire failed (%v) and the decision was not found", expireErr))
		}
		expired = current
		t.logger.Warn("guardian decision expiry failed; read back the durable row", "decision_id", decisionID, "status", current.Status, "err", expireErr)
	}
	switch expired.Status {
	case harnessext.DecisionAnswered:
		if expired.Answer == nil {
			return t.failUnsettled(request, decisionID, errors.New("the durable decision is answered without an answer"))
		}
		outcome := guardianDecisionFromAnswer(expired.Answer)
		t.settle(request.ID, outcome, nil)
		return outcome, nil
	case harnessext.DecisionTimedOut, harnessext.DecisionCancelled:
		outcome := sandbox.GuardianDecision{Reason: reason}
		t.settle(request.ID, outcome, denial)
		t.recordDurableOutcome(expired, opened)
		return outcome, denial
	default:
		return t.failUnsettled(request, decisionID, fmt.Errorf("the durable decision is still %s after expiry (%v)", expired.Status, expireErr))
	}
}

// readDurable reads the decision back after an Expire failure. List (unlike Get)
// reports a store error, so a read failure is never mistaken for a missing row.
func (t *Transport) readDurable(decisions *harnessext.DecisionBroker, tenantID, sessionID, decisionID uuid.UUID) (harnessext.Decision, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), guardianProvenanceTimeout)
	defer cancel()
	rows, err := decisions.List(ctx, tenantID, sessionID)
	if err != nil {
		return harnessext.Decision{}, false, err
	}
	for _, row := range rows {
		if row.DecisionID == decisionID.String() {
			return row, true, nil
		}
	}
	return harnessext.Decision{}, false, nil
}

// failUnsettled refuses a request whose durable row cannot be shown terminal (or
// answered). It never reports a timeout/deny while the row may still say
// answered: the caller gets guardian_unavailable and the pending entry is
// settled with the error, so a later answer is stale.
func (t *Transport) failUnsettled(request sandbox.GuardianRequest, decisionID uuid.UUID, cause error) (sandbox.GuardianDecision, error) {
	outcome := sandbox.GuardianDecision{Reason: "the guardian decision could not be settled"}
	err := fmt.Errorf("%w: guardian decision %s: %w", sandbox.ErrGuardianUnavailable, decisionID, cause)
	t.settle(request.ID, outcome, err)
	t.logger.Warn("guardian decision left undecided", "request_id", request.ID, "decision_id", decisionID, "err", err)
	return outcome, err
}

// guardianDecisionFromAnswer maps one recorded answer onto the runner's
// decision. Any option other than "allow" is a denial; free text alone (an HTTP
// client that typed a note without selecting an option) is a denial too.
func guardianDecisionFromAnswer(answer *harnessext.DecisionAnswer) sandbox.GuardianDecision {
	if answer == nil {
		return sandbox.GuardianDecision{}
	}
	return sandbox.GuardianDecision{
		Allowed:   answer.OptionID == AllowOption,
		DecidedBy: answer.AnsweredBy,
		Reason:    strings.TrimSpace(answer.Text),
	}
}

// Answer records the owning parent session's decision for one pending request.
// It is idempotent for the same answer and refuses a conflicting or late one.
// The caller must be the sandbox owner AND run in the exact session the
// decision was opened on; a different session of the same owner is refused.
func (t *Transport) Answer(ctx context.Context, caller sandbox.Caller, requestID, decision, reason string) (sandbox.GuardianDecision, error) {
	if t == nil {
		return sandbox.GuardianDecision{}, ErrNotBound
	}
	option := strings.ToLower(strings.TrimSpace(decision))
	if option != AllowOption && option != DenyOption {
		return sandbox.GuardianDecision{}, ErrInvalidDecision
	}
	reason = boundedText(strings.TrimSpace(reason), guardianReasonLimit)
	decisions, _ := t.deps()
	if decisions == nil {
		return sandbox.GuardianDecision{}, ErrNotBound
	}
	pending := t.lookup(requestID)
	if pending == nil || pending.request.TenantID != caller.TenantID {
		// A foreign tenant learns nothing: the request is reported as unknown.
		return sandbox.GuardianDecision{}, ErrRequestNotFound
	}
	if !ownerMatches(pending.request.Owner, caller) {
		return sandbox.GuardianDecision{}, ErrNotOwner
	}
	if caller.SessionID == uuid.Nil || caller.SessionID != pending.sessionID {
		return sandbox.GuardianDecision{}, ErrNotParent
	}

	t.mu.Lock()
	settled, outcome, settleErr := pending.settled, pending.outcome, pending.err
	t.mu.Unlock()
	if settled {
		if settleErr != nil {
			return outcome, ErrStale
		}
		if outcome.Allowed == (option == AllowOption) {
			return outcome, nil
		}
		return outcome, ErrStale
	}

	actor, actorKind := callerActor(caller)
	answered, _, err := decisions.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID:   caller.TenantID,
		SessionID:  pending.sessionID,
		DecisionID: pending.decisionID,
		OptionID:   option,
		Text:       reason,
		// The guardian deadline is enforced by the broker under the decision's
		// keyed lock, so a tool answer and the transport's expiry cannot both win.
		Deadline:  pending.request.Deadline,
		Actor:     actor,
		ActorKind: actorKind,
	})
	if err != nil {
		switch {
		case errors.Is(err, harnessext.ErrDecisionNotFound):
			// The pending entry is visible before the durable row exists; an answer
			// that arrives in that short window is a not-found request.
			return sandbox.GuardianDecision{}, ErrRequestNotFound
		case errors.Is(err, harnessext.ErrDecisionClosed),
			errors.Is(err, harnessext.ErrDecisionConflict):
			stale := sandbox.GuardianDecision{Reason: "the guardian request is already settled"}
			t.settle(requestID, stale, ErrStale)
			return stale, ErrStale
		default:
			return sandbox.GuardianDecision{}, fmt.Errorf("answer guardian decision: %w", err)
		}
	}
	t.recordAnswer(answered, option, reason, actor, actorKind)
	decided := sandbox.GuardianDecision{Allowed: option == AllowOption, DecidedBy: actor, Reason: reason}
	t.settle(requestID, decided, nil)
	return decided, nil
}

// AuthorizeGuardianAnswer implements sandbox.GuardianAnswerAuthorizer for the
// HTTP decision route. The route's own gate is session.write; this check adds
// the sandbox owner rule and the exact parent-session binding the tool path
// already enforces, and returns the strict caller deadline the broker enforces
// under its keyed lock. It only authorizes: the HTTP handler then records the
// answer through the broker, so the decision row keeps the same durability.
func (t *Transport) AuthorizeGuardianAnswer(_ context.Context, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error) {
	if t == nil {
		return time.Time{}, ErrRequestNotFound
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, entry := range t.pending {
		if entry.decisionID != decisionID {
			continue
		}
		if entry.request.TenantID != tenantID {
			// A foreign tenant learns nothing about the request.
			return time.Time{}, ErrRequestNotFound
		}
		if entry.settled && entry.err != nil {
			// The transport already denied (timeout/cancel). A late HTTP answer
			// must not flip the decision for a run that already failed; the
			// durable row is settled separately by expireDurable.
			return time.Time{}, ErrStale
		}
		if !entry.settled && !entry.request.Deadline.IsZero() && !t.now().Before(entry.request.Deadline) {
			// The deadline has passed and no answer won yet. The broker enforces
			// the same deadline atomically; this is the fast refusal.
			return time.Time{}, ErrStale
		}
		if entry.sessionID != sessionID {
			return time.Time{}, ErrNotParent
		}
		if !ownerMatches(entry.request.Owner, caller) {
			return time.Time{}, ErrNotOwner
		}
		return entry.request.Deadline, nil
	}
	return time.Time{}, ErrRequestNotFound
}

func (t *Transport) deps() (*harnessext.DecisionBroker, SessionResolver) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.decisions, t.sessions
}

func (t *Transport) lookup(requestID string) *pendingRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pending[strings.TrimSpace(requestID)]
}

// remember registers a pending request after its durable decision was opened.
func (t *Transport) remember(request sandbox.GuardianRequest, decisionID, sessionID uuid.UUID) {
	t.registerPending(request, decisionID, sessionID)
}

// registerPending records the pending request and prunes the settled entries
// that are past the TTL. A flood of guardians must not grow the process
// forever; the cap drops the oldest settled entries first and never an open
// one. The returned entry is the one registered, so a failed open can roll it
// back.
func (t *Transport) registerPending(request sandbox.GuardianRequest, decisionID, sessionID uuid.UUID) *pendingRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked()
	if len(t.pending) >= maxPendingRequests {
		var oldestID string
		var oldest time.Time
		for id, entry := range t.pending {
			if !entry.settled {
				continue
			}
			if oldestID == "" || entry.settledAt.Before(oldest) {
				oldestID, oldest = id, entry.settledAt
			}
		}
		if oldestID != "" {
			delete(t.pending, oldestID)
		}
	}
	entry := &pendingRequest{
		request:    request,
		decisionID: decisionID,
		sessionID:  sessionID,
	}
	t.pending[request.ID] = entry
	return entry
}

// forgetPending removes a pre-registered entry whose durable open failed. It
// only touches the exact entry it registered while it is still unsettled, so a
// concurrent answer (which settles it) or a newer registration is never
// clobbered.
func (t *Transport) forgetPending(requestID string, entry *pendingRequest) {
	t.mu.Lock()
	defer t.mu.Unlock()
	current, ok := t.pending[requestID]
	if !ok || current != entry || entry.settled {
		return
	}
	delete(t.pending, requestID)
}

func (t *Transport) settle(requestID string, outcome sandbox.GuardianDecision, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.pending[requestID]
	if entry == nil || entry.settled {
		return
	}
	entry.settled = true
	entry.outcome = outcome
	entry.err = err
	entry.settledAt = t.now()
}

func (t *Transport) pruneLocked() {
	cutoff := t.now().Add(-defaultPendingTTL)
	for id, entry := range t.pending {
		if entry.settled && entry.settledAt.Before(cutoff) {
			delete(t.pending, id)
		}
	}
}

// accessModeDecidedBy names the auto-allow authority in the decision outcome
// and the audit row: the mode that allowed the request, never a human.
func accessModeDecidedBy(mode string) string { return "session:access_mode:" + mode }

// autoAllowableFileAction reports whether a request is a non-destructive file
// action (an `auto` mode auto-allows these; commands and writes still ask).
func autoAllowableFileAction(request sandbox.GuardianRequest) bool {
	if request.Kind != "file" {
		return false
	}
	switch request.Action {
	case "read", "stat", "lstat", "readlink", "readdir":
		return true
	}
	return false
}

// recordAccessModeAllow audits an access-mode auto-allow. No decision row is
// opened; the approval provenance row records the auto-allow with
// Actor=access_mode and the mode in its context so "who let this through"
// stays answerable. The derived decision id makes a repeat one fact.
func (t *Transport) recordAccessModeAllow(request sandbox.GuardianRequest, sessionID uuid.UUID, mode string, outcome sandbox.GuardianDecision) error {
	approvals := t.approvalService()
	if approvals == nil {
		return errors.New("the approval provenance service is not wired")
	}
	ctx, cancel := context.WithTimeout(context.Background(), guardianProvenanceTimeout)
	defer cancel()
	requestID := request.ID
	if requestID == "" {
		requestID = uuid.NewString()
	}
	decisionID := harnessext.DecisionIDFor(request.TenantID, sessionID, requestID)
	_, _, err := approvals.RecordAutoAllow(ctx, approval.Record{
		TenantID:   request.TenantID.String(),
		SessionID:  sessionID.String(),
		DecisionID: decisionID.String(),
		Kind:       GuardianKind,
		Mode:       approval.Mode(GuardianKind),
		OptionID:   AllowOption,
		Actor:      "access_mode",
		Channel:    approval.ChannelMode,
		Context: map[string]string{
			"kind":          request.Kind,
			"subject":       request.Subject,
			"resolved":      request.Resolved,
			"rule":          request.Rule,
			"action":        request.Action,
			"sandbox":       request.SandboxName,
			"callerSession": request.CallerSessionID.String(),
			"parentSession": sessionID.String(),
			"requestId":     request.ID,
			"accessMode":    mode,
			"decision":      "allow",
			"decidedBy":     outcome.DecidedBy,
		},
	})
	if err != nil {
		return err
	}
	return nil
}

func (t *Transport) recordOpen(request sandbox.GuardianRequest, decision harnessext.Decision, sessionID uuid.UUID) {
	approvals := t.approvalService()
	if approvals == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), guardianProvenanceTimeout)
	defer cancel()
	_, _, err := approvals.Open(ctx, approval.Record{
		TenantID:   request.TenantID.String(),
		SessionID:  sessionID.String(),
		DecisionID: decision.DecisionID,
		RunID:      decision.RunID,
		AttemptID:  decision.AttemptID,
		Kind:       decision.Kind,
		Mode:       approval.Mode(decision.Kind),
		Actor:      "sandbox",
		Channel:    approval.ChannelTool,
		Context: map[string]string{
			"sandboxId":     request.SandboxID.String(),
			"sandbox":       request.SandboxName,
			"kind":          request.Kind,
			"subject":       request.Subject,
			"resolved":      request.Resolved,
			"rule":          request.Rule,
			"action":        request.Action,
			"callerBot":     request.CallerBot,
			"callerAccount": request.CallerAccount.String(),
			"callerSession": request.CallerSessionID.String(),
			"parentSession": sessionID.String(),
			"requestId":     request.ID,
			"deadline":      request.Deadline.UTC().Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.logger.Warn("guardian provenance (open) failed", "decision_id", decision.DecisionID, "err", err)
	}
}

func (t *Transport) recordAnswer(decision harnessext.Decision, option, reason, actor, actorKind string) {
	approvals := t.approvalService()
	if approvals == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), guardianProvenanceTimeout)
	defer cancel()
	optionIDs := make([]string, 0, len(decision.Options))
	for _, candidate := range decision.Options {
		optionIDs = append(optionIDs, candidate.ID)
	}
	validated, escape := approval.Compute(approval.Mode(decision.Kind), optionIDs, option, reason)
	record := approval.Record{
		TenantID:   decision.TenantID,
		SessionID:  decision.SessionID,
		DecisionID: decision.DecisionID,
		RunID:      decision.RunID,
		AttemptID:  decision.AttemptID,
		Kind:       decision.Kind,
		Mode:       approval.Mode(decision.Kind),
		Status:     approval.StatusAnswered,
		OptionID:   option,
		Text:       reason,
		Validated:  validated,
		Escape:     escape,
		Actor:      actor,
		Channel:    approval.ChannelTool,
		Context: map[string]string{
			"actorKind": actorKind,
			"requestId": decision.RequestID,
		},
	}
	if decision.Answer != nil {
		record.AnsweredAt = &decision.Answer.At
	}
	if _, _, err := approvals.RecordAnswer(ctx, record); err != nil && !errors.Is(err, approval.ErrClosed) {
		t.logger.Warn("guardian provenance (answer) failed", "decision_id", decision.DecisionID, "err", err)
	}
}

// expireDurable forces the durable decision to a terminal state before Decide
// reports its timeout/cancel denial. The broker's in-process timer can lag, and
// its keyed lock is the arbitration point: if an answer won first, Expire says
// changed=false and the caller can honor that answer. The call is retried once
// on a transient store error; a caller that still fails is logged and reported
// so the failure is never silently treated as settled.
func (t *Transport) expireDurable(decisions *harnessext.DecisionBroker, request sandbox.GuardianRequest, sessionID, decisionID uuid.UUID, detail string) (harnessext.Decision, bool, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), guardianProvenanceTimeout)
		decision, changed, err := decisions.Expire(ctx, request.TenantID, sessionID, decisionID, detail)
		cancel()
		if err == nil {
			return decision, changed, nil
		}
		lastErr = err
	}
	t.logger.Warn("guardian decision expiry failed", "decision_id", decisionID, "detail", detail, "err", lastErr)
	return harnessext.Decision{}, false, lastErr
}

// recordDurableOutcome records the provenance outcome of a terminal expiry,
// preferring the row Expire returned. When Expire failed (zero row) it records
// the timeout against the opened decision; the pending entry is already settled
// so no late answer can flip it.
func (t *Transport) recordDurableOutcome(expired, opened harnessext.Decision) {
	switch {
	case expired.DecisionID == "":
		t.recordOutcome(opened, approval.StatusTimedOut)
	case expired.Status == harnessext.DecisionCancelled:
		t.recordOutcome(expired, approval.StatusCancelled)
	case expired.Status == harnessext.DecisionTimedOut:
		t.recordOutcome(expired, approval.StatusTimedOut)
	}
}

func (t *Transport) recordOutcome(decision harnessext.Decision, status string) {
	approvals := t.approvalService()
	if approvals == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), guardianProvenanceTimeout)
	defer cancel()
	if _, _, err := approvals.RecordOutcome(ctx, approval.Record{
		TenantID:   decision.TenantID,
		SessionID:  decision.SessionID,
		DecisionID: decision.DecisionID,
		RunID:      decision.RunID,
		AttemptID:  decision.AttemptID,
		Kind:       decision.Kind,
		Mode:       approval.Mode(decision.Kind),
		Status:     status,
		Context:    map[string]string{"requestId": decision.RequestID},
	}); err != nil && !errors.Is(err, approval.ErrClosed) {
		t.logger.Warn("guardian provenance (outcome) failed", "decision_id", decision.DecisionID, "err", err)
	}
}

func (t *Transport) approvalService() *approval.Service {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.approvals
}

// callerActor is the audit attribution of a decision answer. A Bot session is
// attributed to the Bot handle; a legacy account session to the account id.
func callerActor(caller sandbox.Caller) (string, string) {
	if caller.BotID != "" {
		return caller.BotID, "bot"
	}
	if caller.AccountID != uuid.Nil {
		return caller.AccountID.String(), "account"
	}
	return "", ""
}

// ownerMatches is the sandbox's own owner rule (bot handle OR owning account),
// kept here so the answer gate and the definition agree.
func ownerMatches(owner sandbox.Owner, caller sandbox.Caller) bool {
	if owner.TenantID != uuid.Nil && owner.TenantID != caller.TenantID {
		return false
	}
	if owner.BotID != "" && owner.BotID == caller.BotID {
		return true
	}
	if owner.AccountID != uuid.Nil && owner.AccountID == caller.AccountID {
		return true
	}
	return false
}

// guardianPrompt is the bounded question the parent Bot sees. It names the
// sandbox, the guardian rule, the resolved command/path and the requester; a
// decision is never a bare "allow?" without those facts.
func guardianPrompt(request sandbox.GuardianRequest) string {
	var builder strings.Builder
	builder.WriteString("Allow this sandbox guardian request?\n")
	fmt.Fprintf(&builder, "Sandbox: %s (%s)\n", request.SandboxName, request.SandboxID)
	if request.SourceSandboxName != "" {
		// An inherited protection was declared by another definition over the
		// same host root; name it so the declaring owner knows why it is asked.
		fmt.Fprintf(&builder, "Declared by sandbox: %s (%s)\n", request.SourceSandboxName, request.SourceSandboxID)
	}
	fmt.Fprintf(&builder, "Rule: guardian %s %q\n", request.Kind, request.Rule)
	fmt.Fprintf(&builder, "Requested: %s %q", request.Kind, request.Subject)
	if request.Action != "" {
		fmt.Fprintf(&builder, " (%s)", request.Action)
	}
	builder.WriteString("\n")
	if request.Resolved != "" && request.Resolved != request.Subject {
		fmt.Fprintf(&builder, "Resolved: %s\n", request.Resolved)
	}
	fmt.Fprintf(&builder, "Requested by: bot %q in session %s\n", request.CallerBot, request.CallerSessionID)
	fmt.Fprintf(&builder, "Request id: %s\n", request.ID)
	builder.WriteString("No answer before the deadline denies the request; a deny is the default.")
	return boundedText(builder.String(), guardianPromptLimit)
}

func boundedText(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return value
}
