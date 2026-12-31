// Package hostexecguardian implements the session bash host-exec guardian
// decision chain (change keel-bash-host-exec, #621; Slice S2, task 2.7),
// mirroring internal/sandboxguardian for the session host-exec plane.
//
// A `shell.host_exec` policy guardian rule intercepts one command/builtin
// before any host process starts and opens a durable decision on the owning
// (parent) session:
//
//   - the declaring subject of the guardian rule is the authority:
//     bot-scope -> that bot's principal in the highest parent-chain session
//     owned by that bot; account-scope -> that account's principal in the
//     highest parent-chain session owned by that account; session-scope -> that
//     session's principal in the exact bound parent session. A tenant-scope
//     guardian is refused at write; if one surfaces here it fails closed.
//   - the decision carries a bounded prompt naming the command, rule and scope
//     (never a host path), Allow/Deny options, a reason field and the deadline
//     (default 5000 ms, bounded 50..60000); it is the shared harnessext
//     decision primitive, so it lists on GET /v1/sessions/{id}/decisions and
//     streams on the decision SSE;
//   - missing answer, transport, broker or authority session is a denial with a
//     stable reason (guardian_timeout / guardian_unavailable); a late answer is
//     stale and cannot resurrect the request;
//   - only the exact authority principal in the exact parent session may answer:
//     a child, a sibling, another session of the same owner or another tenant is
//     refused. The HTTP answer route and the `bash decide` tool use the same
//     pending/answer gate;
//   - every decision is audited with request, rule, resolved command, decision,
//     decider and deadline (tenant-safe fields only).
package hostexecguardian

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessmode"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/store"
)

// Bounds and defaults (design §4.5; same as the sandbox guardian).
const (
	defaultPendingTTL         = 10 * time.Minute
	maxPendingRequests        = 1024
	guardianPromptLimit       = 2048
	guardianReasonLimit       = 512
	guardianProvenanceTimeout = 5 * time.Second
	guardianChainDepth        = 64
)

// SessionResolver resolves the parent session a guardian decision opens on and
// the authority principal that may answer it.
type SessionResolver interface {
	// ResolveGuardianAuthority returns the session a decision opens on for the
	// declaring subject and the principal authorized to answer. An error means
	// no authority can be resolved (the request denies as unavailable).
	ResolveGuardianAuthority(ctx context.Context, tenantID, callerSessionID uuid.UUID, scope access.PolicySubject) (sessionID uuid.UUID, principal access.Principal, err error)
}

// ErrNoAuthoritySession reports that the caller's parent chain contains no
// session owned by the declaring subject's principal.
var ErrNoAuthoritySession = errors.New("hostexecguardian: no authority session in the parent chain")

// StoreSessions is the production resolver over durable session rows. It
// walks the sub-agent parent chain (caller first, root last) and picks the
// HIGHEST session whose ownership matches the declaring subject:
//
//   - bot subject: ownership.BotID == subject.ID (the bot's principal);
//   - account subject: ownership.AccountID == subject.ID (or the owner
//     relation for pre-A4 rows);
//   - session subject: the exact session subject.ID itself (must be in the
//     caller's chain and its ownership principal is the authority);
//   - tenant subject: refused (no concrete declaring authority).
type StoreSessions struct {
	Store *store.Store
}

// ResolveGuardianAuthority implements SessionResolver.
func (s StoreSessions) ResolveGuardianAuthority(ctx context.Context, tenantID, callerSessionID uuid.UUID, scope access.PolicySubject) (uuid.UUID, access.Principal, error) {
	if s.Store == nil || tenantID == uuid.Nil || callerSessionID == uuid.Nil {
		return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
	}
	switch scope.Kind {
	case execpolicy.SubjectBot:
		if strings.TrimSpace(scope.ID) == "" {
			return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
		}
	case execpolicy.SubjectAccount, execpolicy.SubjectSession:
		if _, err := uuid.Parse(scope.ID); err != nil {
			return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
		}
	default:
		// A tenant-scope guardian has no concrete declaring authority (refused at
		// write); it can never be answered here.
		return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
	}
	chain, err := s.chain(ctx, tenantID, callerSessionID)
	if err != nil {
		return uuid.Nil, access.Principal{}, err
	}
	if scope.Kind == execpolicy.SubjectSession {
		subjectSession, _ := uuid.Parse(scope.ID)
		for _, candidate := range chain {
			if candidate != subjectSession {
				continue
			}
			ownership, err := s.ownership(ctx, tenantID, candidate)
			if err != nil {
				return uuid.Nil, access.Principal{}, err
			}
			principal := access.Principal{
				TenantID: tenantID, AccountID: ownership.AccountID, BotID: ownership.BotID,
			}
			if principal.AccountID == uuid.Nil {
				return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
			}
			return candidate, principal, nil
		}
		return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
	}
	// bot/account subjects: highest matching parent-chain session wins.
	for index := len(chain) - 1; index >= 0; index-- {
		sessionID := chain[index]
		ownership, accountID, err := s.ownershipTuple(ctx, tenantID, sessionID)
		if err != nil {
			return uuid.Nil, access.Principal{}, err
		}
		if accountID == uuid.Nil && ownership.BotID == "" {
			continue
		}
		switch scope.Kind {
		case execpolicy.SubjectBot:
			if ownership.BotID != scope.ID {
				continue
			}
			return sessionID, access.Principal{TenantID: tenantID, AccountID: accountID, BotID: ownership.BotID}, nil
		case execpolicy.SubjectAccount:
			subjectAccount, _ := uuid.Parse(scope.ID)
			if accountID != subjectAccount {
				continue
			}
			return sessionID, access.Principal{TenantID: tenantID, AccountID: accountID, BotID: ownership.BotID}, nil
		}
	}
	return uuid.Nil, access.Principal{}, ErrNoAuthoritySession
}

func (s StoreSessions) chain(ctx context.Context, tenantID, callerSessionID uuid.UUID) ([]uuid.UUID, error) {
	chain := []uuid.UUID{callerSessionID}
	seen := map[uuid.UUID]bool{callerSessionID: true}
	current := callerSessionID
	for depth := 0; depth < guardianChainDepth; depth++ {
		link, found, err := s.Store.SubagentLink(ctx, tenantID, current)
		if err != nil {
			return nil, fmt.Errorf("read subagent link: %w", err)
		}
		if !found {
			break
		}
		parent := link.ParentSessionID
		if parent == uuid.Nil || seen[parent] {
			break
		}
		chain = append(chain, parent)
		seen[parent] = true
		current = parent
	}
	return chain, nil
}

func (s StoreSessions) ownership(ctx context.Context, tenantID, sessionID uuid.UUID) (store.SessionOwnership, error) {
	ownership, _, err := s.ownershipTuple(ctx, tenantID, sessionID)
	return ownership, err
}

func (s StoreSessions) ownershipTuple(ctx context.Context, tenantID, sessionID uuid.UUID) (store.SessionOwnership, uuid.UUID, error) {
	ownership, err := s.Store.GetSessionOwnership(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.SessionOwnership{}, uuid.Nil, nil
		}
		return store.SessionOwnership{}, uuid.Nil, fmt.Errorf("read session ownership: %w", err)
	}
	accountID := ownership.AccountID
	if accountID == uuid.Nil {
		owner, found, err := s.Store.SessionOwnerAccount(ctx, tenantID, sessionID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return ownership, uuid.Nil, nil
			}
			return store.SessionOwnership{}, uuid.Nil, fmt.Errorf("read session owner relation: %w", err)
		}
		if found {
			accountID = owner
		}
	}
	return ownership, accountID, nil
}

// Options configures a Transport.
type Options struct {
	// Sessions resolves the authority parent session of a request. Nil denies
	// every request with guardian_unavailable.
	Sessions SessionResolver
	// AccessModes reads the authority session's per-session access mode
	// (change keel-composer-model-context-access, #745). Nil keeps `ask`: every
	// guardian request opens a human decision, exactly as before the change.
	AccessModes accessmode.Reader
	Logger      *slog.Logger
	// Now overrides the clock (tests).
	Now func() time.Time
}

// Transport implements hostexec.Guardian over the harnessext decision broker.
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
	// wait the caller already ended.
	beforeExpire func()
	// afterOpen runs before Decide waits, so a test can answer deterministically.
	afterOpen func()
	// afterOpenReturned runs right after decisions.Open returns, before Decide
	// parses the decision id: it pins the window where the durable row exists
	// while the pending entry must already be answerable.
	afterOpenReturned func()
}

type pendingRequest struct {
	request    hostexec.GuardianRequest
	decisionID uuid.UUID
	sessionID  uuid.UUID
	authority  access.Principal
	settled    bool
	outcome    hostexec.GuardianDecision
	err        error
	settledAt  time.Time
}

// New builds a transport. It has no decision broker until Bind is called.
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
// approval provenance service). It is idempotent; a nil broker keeps the
// transport fail closed.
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

// Decide implements hostexec.Guardian. It opens one durable decision on the
// declaring authority's parent session and waits for its terminal state. Every
// error path is a denial: a missing broker/session, an open failure, a wait
// failure, a timeout or a non-answer all return without allowing the command.
func (t *Transport) Decide(ctx context.Context, request hostexec.GuardianRequest) (hostexec.GuardianDecision, error) {
	if t == nil {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianUnavailable
	}
	decisions, sessions := t.deps()
	if decisions == nil || sessions == nil {
		return hostexec.GuardianDecision{}, fmt.Errorf("%w: the decision broker is not wired", hostexec.ErrGuardianUnavailable)
	}
	if request.TenantID == uuid.Nil || request.CallerSessionID == uuid.Nil {
		return hostexec.GuardianDecision{}, fmt.Errorf("%w: the request has no tenant or caller session", hostexec.ErrGuardianUnavailable)
	}
	timeout := time.Until(request.Deadline)
	if timeout <= 0 {
		return hostexec.GuardianDecision{Reason: "the guardian deadline had already passed"}, hostexec.ErrGuardianTimeout
	}
	sessionID, authority, err := sessions.ResolveGuardianAuthority(ctx, request.TenantID, request.CallerSessionID, request.Scope)
	if err != nil {
		return hostexec.GuardianDecision{}, fmt.Errorf("%w: resolve the authority parent session: %v", hostexec.ErrGuardianUnavailable, err)
	}
	// Session access mode (change keel-composer-model-context-access, #745):
	// full auto-allows a guardian command without a human question. Deny rules
	// were evaluated before this transport was consulted, so a deny still wins.
	if mode := accessmode.ModeOf(ctx, t.accessModes, request.TenantID, sessionID); mode == accessmode.Full {
		outcome := hostexec.GuardianDecision{
			Allowed:   true,
			DecidedBy: accessModeDecidedBy,
			Reason:    "session access mode is full",
		}
		// Fail closed: an auto-allow without its durable completed provenance
		// row is refused rather than allowed silently (change
		// keel-composer-model-context-access, #745 P1-2).
		if err := t.recordAccessModeAllow(request, sessionID, outcome); err != nil {
			t.settle(request.ID, hostexec.GuardianDecision{Reason: "access-mode allow provenance failed"}, err)
			return hostexec.GuardianDecision{}, fmt.Errorf("%w: access-mode allow provenance: %v", hostexec.ErrGuardianUnavailable, err)
		}
		return outcome, nil
	}
	// Register the pending request BEFORE the durable decision is opened. The
	// decision id is deterministic (DecisionIDFor), so the entry can be recorded
	// up front: as soon as the durable row is visible to any answerer, Answer and
	// AuthorizeAnswer already find the pending request (no answer-before-remember
	// window). An answer that races ahead of the write gets a well-defined
	// not-found refusal from the broker path.
	var pending *pendingRequest
	var expectedID uuid.UUID
	if request.ID != "" {
		expectedID = harnessext.DecisionIDFor(request.TenantID, sessionID, request.ID)
		pending = t.registerPending(request, expectedID, sessionID, authority)
	}
	rollback := func() {
		if pending != nil {
			t.forgetPending(request.ID, pending)
		}
	}
	runScope, _ := harnessext.RunScopeFromContext(ctx)
	decision, _, err := decisions.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID:      request.TenantID,
		SessionID:     sessionID,
		RunID:         runScope.RunID,
		AttemptID:     runScope.AttemptID,
		RequestID:     request.ID,
		Kind:          hostexec.GuardianKind,
		Prompt:        guardianPrompt(request),
		Options:       []harnessext.DecisionOption{{ID: hostexec.AllowOption, Label: "Allow"}, {ID: hostexec.DenyOption, Label: "Deny"}},
		AllowFreeText: true,
		Sensitive:     false,
		Timeout:       timeout,
	})
	if err != nil {
		rollback()
		return hostexec.GuardianDecision{}, fmt.Errorf("open guardian decision: %w", err)
	}
	if t.afterOpenReturned != nil {
		t.afterOpenReturned()
	}
	decisionID, err := uuid.Parse(decision.DecisionID)
	if err != nil {
		rollback()
		return hostexec.GuardianDecision{}, fmt.Errorf("invalid guardian decision id: %w", err)
	}
	if pending != nil {
		if decisionID != expectedID {
			rollback()
			return hostexec.GuardianDecision{}, fmt.Errorf("invalid guardian decision id: %s does not match request %q", decisionID, request.ID)
		}
	} else {
		// A request without an id cannot be pre-registered on a stable key; fall
		// back to the post-open registration.
		t.remember(request, decisionID, sessionID, authority)
	}
	t.recordOpen(request, decision, sessionID)
	if t.afterOpen != nil {
		t.afterOpen()
	}

	settled, waitErr := decisions.Wait(ctx, request.TenantID, sessionID, decisionID)
	if waitErr != nil {
		if errors.Is(waitErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return t.settleWaitFailure(decisions, request, sessionID, decisionID, decision,
				"guardian deadline passed",
				"the guardian request timed out",
				fmt.Errorf("%w after %s", hostexec.ErrGuardianTimeout, timeout))
		}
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
		outcome := hostexec.GuardianDecision{Reason: reason}
		if settled.Status == harnessext.DecisionTimedOut {
			t.settle(request.ID, outcome, hostexec.ErrGuardianTimeout)
			t.recordOutcome(decision, approval.StatusTimedOut)
			return outcome, fmt.Errorf("%w: %s", hostexec.ErrGuardianTimeout, reason)
		}
		if settled.Status == harnessext.DecisionCancelled {
			t.recordOutcome(decision, approval.StatusCancelled)
		}
		t.settle(request.ID, outcome, hostexec.ErrGuardianStale)
		return outcome, errors.New(reason)
	}
	outcome := guardianDecisionFromAnswer(settled.Answer)
	t.settle(request.ID, outcome, nil)
	return outcome, nil
}

func (t *Transport) settleWaitFailure(decisions *harnessext.DecisionBroker, request hostexec.GuardianRequest, sessionID, decisionID uuid.UUID, opened harnessext.Decision, detail, reason string, denial error) (hostexec.GuardianDecision, error) {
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
		t.logger.Warn("host-exec guardian decision expiry failed; read back the durable row", "decision_id", decisionID, "status", current.Status, "err", expireErr)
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
		outcome := hostexec.GuardianDecision{Reason: reason}
		t.settle(request.ID, outcome, denial)
		t.recordDurableOutcome(expired, opened)
		return outcome, denial
	default:
		return t.failUnsettled(request, decisionID, fmt.Errorf("the durable decision is still %s after expiry (%v)", expired.Status, expireErr))
	}
}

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

func (t *Transport) failUnsettled(request hostexec.GuardianRequest, decisionID uuid.UUID, cause error) (hostexec.GuardianDecision, error) {
	outcome := hostexec.GuardianDecision{Reason: "the guardian decision could not be settled"}
	err := fmt.Errorf("%w: guardian decision %s: %w", hostexec.ErrGuardianUnavailable, decisionID, cause)
	t.settle(request.ID, outcome, err)
	t.logger.Warn("host-exec guardian decision left undecided", "request_id", request.ID, "decision_id", decisionID, "err", err)
	return outcome, err
}

func guardianDecisionFromAnswer(answer *harnessext.DecisionAnswer) hostexec.GuardianDecision {
	if answer == nil {
		return hostexec.GuardianDecision{}
	}
	return hostexec.GuardianDecision{
		Allowed:   answer.OptionID == hostexec.AllowOption,
		DecidedBy: answer.AnsweredBy,
		Reason:    strings.TrimSpace(answer.Text),
	}
}

// Answer records the declaring authority's decision for one pending request.
// It is idempotent for the same answer and refuses a conflicting or late one.
// The caller must be the authority principal AND run in the exact session the
// decision was opened on; a child, sibling, other session of the same owner or
// another tenant is refused.
func (t *Transport) Answer(ctx context.Context, caller hostexec.Caller, requestID, decision, reason string) (hostexec.GuardianDecision, error) {
	if t == nil {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianNotBound
	}
	option := strings.ToLower(strings.TrimSpace(decision))
	if option != hostexec.AllowOption && option != hostexec.DenyOption {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianInvalidDecision
	}
	reason = boundedText(strings.TrimSpace(reason), guardianReasonLimit)
	decisions, _ := t.deps()
	if decisions == nil {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianNotBound
	}
	pending := t.lookup(requestID)
	if pending == nil || pending.request.TenantID != caller.TenantID {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianRequestNotFound
	}
	if !authorityMatches(pending.authority, pending.request.Scope, caller) {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianNotAuthorized
	}
	if caller.SessionID == uuid.Nil || caller.SessionID != pending.sessionID {
		return hostexec.GuardianDecision{}, hostexec.ErrGuardianNotParent
	}

	t.mu.Lock()
	settled, outcome, settleErr := pending.settled, pending.outcome, pending.err
	t.mu.Unlock()
	if settled {
		if settleErr != nil {
			return outcome, hostexec.ErrGuardianStale
		}
		if outcome.Allowed == (option == hostexec.AllowOption) {
			return outcome, nil
		}
		return outcome, hostexec.ErrGuardianStale
	}

	actor, actorKind := callerActor(caller)
	answered, _, err := decisions.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID:   caller.TenantID,
		SessionID:  pending.sessionID,
		DecisionID: pending.decisionID,
		OptionID:   option,
		Text:       reason,
		Deadline:   pending.request.Deadline,
		Actor:      actor,
		ActorKind:  actorKind,
	})
	if err != nil {
		switch {
		case errors.Is(err, harnessext.ErrDecisionNotFound):
			// The pending entry is visible before the durable row exists; an answer
			// that arrives in that short window is a not-found request.
			return hostexec.GuardianDecision{}, hostexec.ErrGuardianRequestNotFound
		case errors.Is(err, harnessext.ErrDecisionClosed), errors.Is(err, harnessext.ErrDecisionConflict):
			stale := hostexec.GuardianDecision{Reason: "the guardian request is already settled"}
			t.settle(requestID, stale, hostexec.ErrGuardianStale)
			return stale, hostexec.ErrGuardianStale
		default:
			return hostexec.GuardianDecision{}, fmt.Errorf("answer guardian decision: %w", err)
		}
	}
	t.recordAnswer(answered, option, reason, actor, actorKind)
	decided := hostexec.GuardianDecision{Allowed: option == hostexec.AllowOption, DecidedBy: actor, Reason: reason, RequestID: pending.request.ID}
	t.settle(requestID, decided, nil)
	return decided, nil
}

// AuthorizeAnswer implements the HTTP route's answer gate. It authorizes one
// HTTP decision answer against the pending request's declaring authority and
// exact parent session; the route then records the answer through the broker.
// The returned deadline is passed to the broker so a post-deadline answer is
// refused atomically.
func (t *Transport) AuthorizeAnswer(_ context.Context, tenantID, sessionID, decisionID uuid.UUID, caller hostexec.Caller) (time.Time, error) {
	if t == nil {
		return time.Time{}, hostexec.ErrGuardianRequestNotFound
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, entry := range t.pending {
		if entry.decisionID != decisionID {
			continue
		}
		if entry.request.TenantID != tenantID {
			return time.Time{}, hostexec.ErrGuardianRequestNotFound
		}
		if entry.settled && entry.err != nil {
			return time.Time{}, hostexec.ErrGuardianStale
		}
		if !entry.settled && !entry.request.Deadline.IsZero() && !t.now().Before(entry.request.Deadline) {
			return time.Time{}, hostexec.ErrGuardianStale
		}
		if entry.sessionID != sessionID {
			return time.Time{}, hostexec.ErrGuardianNotParent
		}
		if !authorityMatches(entry.authority, entry.request.Scope, caller) {
			return time.Time{}, hostexec.ErrGuardianNotAuthorized
		}
		return entry.request.Deadline, nil
	}
	return time.Time{}, hostexec.ErrGuardianRequestNotFound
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
func (t *Transport) remember(request hostexec.GuardianRequest, decisionID, sessionID uuid.UUID, authority access.Principal) {
	t.registerPending(request, decisionID, sessionID, authority)
}

// registerPending records the pending request and prunes settled entries. The
// returned entry is the one registered, so a failed open can roll it back.
func (t *Transport) registerPending(request hostexec.GuardianRequest, decisionID, sessionID uuid.UUID, authority access.Principal) *pendingRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	cutoff := t.now().Add(-defaultPendingTTL)
	for id, candidate := range t.pending {
		if candidate.settled && candidate.settledAt.Before(cutoff) {
			delete(t.pending, id)
		}
	}
	if len(t.pending) >= maxPendingRequests {
		var oldestID string
		var oldest time.Time
		for id, candidate := range t.pending {
			if !candidate.settled {
				continue
			}
			if oldestID == "" || candidate.settledAt.Before(oldest) {
				oldestID, oldest = id, candidate.settledAt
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
		authority:  authority,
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

func (t *Transport) settle(requestID string, outcome hostexec.GuardianDecision, err error) {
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

// accessModeDecidedBy names the auto-allow authority in the decision outcome
// and the audit row (the mode read at decision time, never a human principal).
const accessModeDecidedBy = "session:access_mode:full"

// recordAccessModeAllow audits a full-mode auto-allow. The decision row is not
// opened; the approval provenance row records the auto-allow with
// Actor=access_mode so "who let this through" stays answerable, keyed by a
// derived decision id (tenant, session, request) so a repeat is one fact.
func (t *Transport) recordAccessModeAllow(request hostexec.GuardianRequest, sessionID uuid.UUID, outcome hostexec.GuardianDecision) error {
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
		Kind:       hostexec.GuardianKind,
		Mode:       approval.Mode(hostexec.GuardianKind),
		OptionID:   hostexec.AllowOption,
		Actor:      "access_mode",
		Channel:    approval.ChannelMode,
		Context: map[string]string{
			"kind":          "host_exec",
			"command":       request.Command,
			"resolved":      request.Resolved,
			"rule":          request.Rule,
			"scopeKind":     request.Scope.Kind,
			"scopeId":       request.Scope.ID,
			"callerSession": request.CallerSessionID.String(),
			"parentSession": sessionID.String(),
			"requestId":     request.ID,
			"accessMode":    accessmode.Full,
			"decision":      "allow",
			"decidedBy":     outcome.DecidedBy,
		},
	})
	if err != nil {
		return err
	}
	return nil
}

func (t *Transport) recordOpen(request hostexec.GuardianRequest, decision harnessext.Decision, sessionID uuid.UUID) {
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
		Actor:      "bash",
		Channel:    approval.ChannelTool,
		Context: map[string]string{
			"kind":          "host_exec",
			"command":       request.Command,
			"resolved":      request.Resolved,
			"rule":          request.Rule,
			"scopeKind":     request.Scope.Kind,
			"scopeId":       request.Scope.ID,
			"callerBot":     request.CallerBot,
			"callerAccount": request.CallerAccount.String(),
			"callerSession": request.CallerSessionID.String(),
			"parentSession": sessionID.String(),
			"requestId":     request.ID,
			"deadline":      request.Deadline.UTC().Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.logger.Warn("host-exec guardian provenance (open) failed", "decision_id", decision.DecisionID, "err", err)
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
		t.logger.Warn("host-exec guardian provenance (answer) failed", "decision_id", decision.DecisionID, "err", err)
	}
}

func (t *Transport) expireDurable(decisions *harnessext.DecisionBroker, request hostexec.GuardianRequest, sessionID, decisionID uuid.UUID, detail string) (harnessext.Decision, bool, error) {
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
	t.logger.Warn("host-exec guardian decision expiry failed", "decision_id", decisionID, "detail", detail, "err", lastErr)
	return harnessext.Decision{}, false, lastErr
}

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
		t.logger.Warn("host-exec guardian provenance (outcome) failed", "decision_id", decision.DecisionID, "err", err)
	}
}

func (t *Transport) approvalService() *approval.Service {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.approvals
}

// callerActor is the audit attribution of a decision answer: the Bot handle
// for a bot principal, the account id for a human/service principal.
func callerActor(caller hostexec.Caller) (string, string) {
	if caller.BotID != "" {
		return caller.BotID, "bot"
	}
	if caller.AccountID != uuid.Nil {
		return caller.AccountID.String(), "account"
	}
	return "", ""
}

// authorityMatches checks the declaring authority rule:
//
//   - tenant must match;
//   - a bot-scope rule requires the authority principal to be that bot (the
//     principal's account may be the bot's owning account);
//   - an account-scope rule requires the authority account;
//   - a session-scope rule requires the session's owning principal (bot or
//     account) recorded as the authority.
func authorityMatches(authority access.Principal, scope access.PolicySubject, caller hostexec.Caller) bool {
	if caller.TenantID == uuid.Nil || authority.TenantID != uuid.Nil && authority.TenantID != caller.TenantID {
		return false
	}
	switch scope.Kind {
	case execpolicy.SubjectBot:
		// The declaring bot itself (its account is the owning account).
		return caller.BotID == scope.ID && (authority.AccountID == uuid.Nil || caller.AccountID == authority.AccountID)
	case execpolicy.SubjectAccount:
		// That account's principal (a bot principal acting through that account
		// or the account itself).
		subjectAccount, err := uuid.Parse(scope.ID)
		if err != nil {
			return false
		}
		return caller.AccountID == subjectAccount
	default:
		// Session scope: the session's owning principal (bot or account).
		if authority.BotID != "" {
			return caller.BotID == authority.BotID && caller.AccountID == authority.AccountID
		}
		if authority.AccountID != uuid.Nil {
			return caller.AccountID == authority.AccountID && caller.BotID == ""
		}
		return false
	}
}

// guardianPrompt is the bounded question the declaring authority sees. It names
// the command, resolved identity, rule and scope (never a host path).
func guardianPrompt(request hostexec.GuardianRequest) string {
	var builder strings.Builder
	builder.WriteString("Allow this session bash host command guardian request?\n")
	fmt.Fprintf(&builder, "Command: %s\n", request.Command)
	if request.Resolved != "" && request.Resolved != request.Command {
		fmt.Fprintf(&builder, "Resolved: %s\n", request.Resolved)
	}
	fmt.Fprintf(&builder, "Rule: guardian %s\n", request.Rule)
	fmt.Fprintf(&builder, "Declared by: %s %s\n", request.Scope.Kind, request.Scope.ID)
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
