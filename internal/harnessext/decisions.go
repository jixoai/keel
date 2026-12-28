package harnessext

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/approval"
)

// Decision lifecycle: approval/clarify questions an agent asks a human. The
// kernel does not know about decisions (they are not event kinds); this package
// owns the primitive end to end:
//
//   - a decision has exactly one terminal state: answered, timed_out or
//     cancelled;
//   - an answer is idempotent (same answer twice is one fact, not two) and
//     conflicting answers are refused;
//   - every transition appends one journal entry, so the answer is event-ized
//     in the product layer without inventing a kernel event kind;
//   - the row is durable (projected onto the existing tasks bookkeeping table),
//     so an answer committed before a crash survives it; the *waiter* is
//     process-local by construction (the run that asked lives in this process).
type DecisionStatus string

const (
	DecisionOpen      DecisionStatus = "open"
	DecisionAnswered  DecisionStatus = "answered"
	DecisionTimedOut  DecisionStatus = "timed_out"
	DecisionCancelled DecisionStatus = "cancelled"
)

// Decision journal entry types. They are also the decision stream event kinds;
// the SSE event name is "decision." + type.
const (
	DecisionEventOpened           = "opened"
	DecisionEventAnswered         = "answered"
	DecisionEventQuestionAnswered = "question_answered"
	DecisionEventTimedOut         = "timed_out"
	DecisionEventCancelled        = "cancelled"
	DecisionEventPaused           = "paused"
	DecisionEventResumed          = "resumed"
	DecisionEventExtended         = "extended"
)

// Countdown adjustment modes of AdjustDecisionDeadline.
const (
	DecisionDeadlinePause  = "pause"
	DecisionDeadlineResume = "resume"
	DecisionDeadlineExtend = "extend"
)

// decisionDeadlineEventType maps an adjustment mode to its journal/stream type.
func decisionDeadlineEventType(mode string) string {
	switch mode {
	case DecisionDeadlinePause:
		return DecisionEventPaused
	case DecisionDeadlineResume:
		return DecisionEventResumed
	case DecisionDeadlineExtend:
		return DecisionEventExtended
	}
	return ""
}

// Terminal reports whether the status is final.
func (s DecisionStatus) Terminal() bool { return s != DecisionOpen }

// DecisionOption is one selectable answer.
type DecisionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
}

// DecisionQuestion is one question of a multi-question decision. A
// single-question decision (no questions list, or a one-element list) keeps
// the legacy top-level prompt/options/allowFreeText fields; a batch decision
// answers each question by QuestionID.
type DecisionQuestion struct {
	QuestionID    string           `json:"questionId"`
	Prompt        string           `json:"prompt"`
	Options       []DecisionOption `json:"options,omitempty"`
	AllowFreeText bool             `json:"allowFreeText"`
	SkipAllowed   bool             `json:"skipAllowed"`
}

// sameDecisionOptions compares the menu a retry asks for with the menu already
// stored under its requestId. Order matters: the UI renders the stored order.
func sameDecisionOptions(a, b []DecisionOption) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Label != b[i].Label || a[i].Description != b[i].Description {
			return false
		}
	}
	return true
}

// sameDecisionQuestions compares the batch questions a retry asks for with the
// stored question list. Order matters (the UI renders the stored order), and
// option menus must match per question.
func sameDecisionQuestions(a, b []DecisionQuestion) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].QuestionID != b[i].QuestionID ||
			a[i].Prompt != b[i].Prompt ||
			a[i].AllowFreeText != b[i].AllowFreeText ||
			a[i].SkipAllowed != b[i].SkipAllowed ||
			!sameDecisionOptions(a[i].Options, b[i].Options) {
			return false
		}
	}
	return true
}

func copyDecisionQuestions(in []DecisionQuestion) []DecisionQuestion {
	if in == nil {
		return nil
	}
	out := make([]DecisionQuestion, len(in))
	for i, q := range in {
		out[i] = q
		out[i].Options = append([]DecisionOption(nil), q.Options...)
	}
	return out
}

func copyDecisionAnswers(in map[string]DecisionAnswer) map[string]DecisionAnswer {
	if in == nil {
		return nil
	}
	out := make(map[string]DecisionAnswer, len(in))
	for id, answer := range in {
		out[id] = answer
	}
	return out
}

// decisionKindAllowsSkip reports whether a decision kind may be answered with
// the skip primitive. Approval-class questions (the default approval kind, the
// approve plugin's approval.* kinds and the sandbox guardian) and server-owned
// action gates must use an explicit deny option instead: skipping them would
// be a third state no gate can interpret. Any other question kind (clarify,
// plan, prompt, a product-defined question) may be skipped.
func decisionKindAllowsSkip(kind string) bool {
	if kind == "" || kind == "approval" || approval.IsApprovalKind(kind) {
		return false
	}
	switch {
	case strings.HasPrefix(kind, "plugin."),
		strings.HasPrefix(kind, "policy."),
		strings.HasPrefix(kind, "command."),
		strings.HasPrefix(kind, "mcp-app."):
		return false
	}
	return true
}

func validateDecisionOptions(options []DecisionOption) error {
	seen := make(map[string]struct{}, len(options))
	for _, option := range options {
		if option.ID == "" {
			return fmt.Errorf("%w: every option needs an id", ErrInvalidDecision)
		}
		if _, dup := seen[option.ID]; dup {
			return fmt.Errorf("%w: duplicate option id %q", ErrInvalidDecision, option.ID)
		}
		seen[option.ID] = struct{}{}
	}
	return nil
}

// DecisionAnswer is the recorded answer: an option for a menu, free text for a
// clarify question, or both when the decision allows free text. Skipped marks a
// deliberate skip (empty option/text); QuestionID names the question of a
// batch decision. AnsweredBy* names the authenticated approver (account id or
// the operator label) and its principal kind; it is the audit attribution of
// "who answered".
type DecisionAnswer struct {
	OptionID       string    `json:"optionId,omitempty"`
	Text           string    `json:"text,omitempty"`
	Skipped        bool      `json:"skipped,omitempty"`
	QuestionID     string    `json:"questionId,omitempty"`
	At             time.Time `json:"at"`
	AnsweredBy     string    `json:"answeredBy,omitempty"`
	AnsweredByKind string    `json:"answeredByKind,omitempty"`
}

// Decision is the wire/state document of one approval question.
type Decision struct {
	DecisionID string `json:"decisionId"`
	TenantID   string `json:"tenantId,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
	// RunID/AttemptID are the durable execution identities the opener attributed
	// the question to. A stop uses them to cancel only the target Run's open
	// questions; legacy rows may leave them empty.
	RunID     string `json:"runId,omitempty"`
	AttemptID string `json:"attemptId,omitempty"`
	// RequestID is the opener's idempotency key: opening twice with the same
	// key returns the same decision.
	RequestID     string             `json:"requestId,omitempty"`
	Kind          string             `json:"kind"`
	Prompt        string             `json:"prompt"`
	Options       []DecisionOption   `json:"options,omitempty"`
	Questions     []DecisionQuestion `json:"questions,omitempty"`
	AllowFreeText bool               `json:"allowFreeText"`
	// SkipAllowed is the derived skip affordance: true for a single
	// non-approval question that permits skip, and for a batch whose every
	// question permits it. Approval/action kinds are always false.
	SkipAllowed bool `json:"skipAllowed"`
	// Sensitive marks a free-text answer the opener declared secret (a
	// password, an API key). It is the only masking signal: clients must not
	// infer it from Kind, prompt text or option ids. Default false.
	Sensitive bool           `json:"sensitive"`
	Status    DecisionStatus `json:"status"`
	CreatedAt time.Time      `json:"createdAt"`
	Deadline  time.Time      `json:"deadline"`
	// Paused freezes the countdown: the remaining time is
	// deadline - pausedAt, and a paused row never expires until resumed.
	Paused     bool            `json:"paused"`
	PausedAt   *time.Time      `json:"pausedAt,omitempty"`
	AnsweredAt *time.Time      `json:"answeredAt,omitempty"`
	Answer     *DecisionAnswer `json:"answer,omitempty"`
	// Answers is the per-question answer set of a multi-question decision
	// (keyed by questionId). Single-question decisions use Answer instead.
	Answers map[string]DecisionAnswer `json:"answers,omitempty"`
	// Remaining is the number of questions still needing an answer (1 for an
	// open single-question decision; 0 for any terminal decision).
	Remaining int `json:"remaining"`
	// Seq is the per-decision decision-journal sequence of the latest entry.
	Seq    int64           `json:"seq"`
	Events []DecisionEvent `json:"events,omitempty"`
}

// DecisionEvent is one journal entry of a decision.
type DecisionEvent struct {
	Seq        int64           `json:"seq"`
	DecisionID string          `json:"decisionId"`
	Type       string          `json:"type"`
	At         time.Time       `json:"at"`
	Answer     *DecisionAnswer `json:"answer,omitempty"`
	Detail     string          `json:"detail,omitempty"`
	// RequestID is the caller's idempotency key for a countdown adjustment
	// (pause/resume/extend). A retried extend with the same key is one fact.
	RequestID string `json:"requestId,omitempty"`
	// RemainingMS records the remaining countdown when the entry was written
	// (the audit trail of a pause/resume/extend).
	RemainingMS int64 `json:"remainingMs,omitempty"`
	// Actor/ActorKind attribute a countdown adjustment to the caller that made
	// it. They are audit facts, never used to authorize.
	Actor     string `json:"actor,omitempty"`
	ActorKind string `json:"actorKind,omitempty"`
}

// Errors of the decision primitive. The HTTP layer maps them onto 404/409/400.
var (
	ErrDecisionNotFound = errors.New("harnessext: decision not found")
	ErrDecisionClosed   = errors.New("harnessext: decision is already terminal")
	ErrDecisionConflict = errors.New("harnessext: decision was already answered differently")
	ErrInvalidDecision  = errors.New("harnessext: invalid decision request")
	// ErrDecisionSkipNotAllowed reports that skip is refused for this decision
	// kind or question. It wraps ErrInvalidDecision so the HTTP layer's 400
	// mapping still applies; callers may test either sentinel.
	ErrDecisionSkipNotAllowed = fmt.Errorf("%w: skip is not allowed for this decision or question (use the deny option)", ErrInvalidDecision)
	// ErrDecisionAdjustmentLimit reports that a decision has used its bounded
	// countdown-adjustment journal. The decision stays answerable; only further
	// pause/resume/extend entries are refused.
	ErrDecisionAdjustmentLimit = errors.New("harnessext: decision countdown adjustment limit reached")
	// ErrDecisionStreamSaturated reports the per-session subscriber budget.
	ErrDecisionStreamSaturated = errors.New("harnessext: decision stream subscriber limit reached")
	// ErrDecisionBrokerClosed reports a stream request after the broker stopped.
	ErrDecisionBrokerClosed = errors.New("harnessext: decision broker is closed")
)

// WireView returns the decision without its journal. Stream frames and
// countdown responses carry render fields only; the journal stays on the
// decisions read endpoints (which are bounded by the adjustment cap).
func (d Decision) WireView() Decision {
	d.Events = nil
	return d
}

// OpenDecisionRequest asks for a new decision.
type OpenDecisionRequest struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	// RunID/AttemptID are the durable execution identities the opener wants the
	// decision/journal to carry. Empty is allowed for non-run questions and
	// legacy callers.
	RunID     string
	AttemptID string
	RequestID string
	Kind      string
	Prompt    string
	Options   []DecisionOption
	// Questions carries a multi-question decision's list. Empty means the
	// legacy single-question shape; one entry is normalized back to the
	// single-question wire (and still exposes its questionId/skipAllowed).
	Questions     []DecisionQuestion
	AllowFreeText bool
	// Sensitive marks a free-text answer whose value is secret. It is declared
	// by the opener (approve's `sensitive`, an elicitation schema's
	// `format: password` / `writeOnly: true`); nothing infers it. Default
	// false means a plain input.
	Sensitive bool
	// Timeout bounds the wait (default 5 minutes, capped at 24 hours).
	Timeout time.Duration
}

// AnswerDecisionRequest submits an answer.
type AnswerDecisionRequest struct {
	TenantID   uuid.UUID
	SessionID  uuid.UUID
	DecisionID uuid.UUID
	OptionID   string
	Text       string
	// Skip records a deliberate skip with an empty optionId/text.
	Skip bool
	// QuestionID targets one question of a multi-question decision. It may be
	// omitted (or must match the only question) for a single-question decision.
	QuestionID string
	// Deadline, when non-zero, is an additional caller-side deadline. An answer
	// arriving at/after it is refused while the decision's keyed lock is held
	// (and the row is expired), so the answer and the caller's timeout settle
	// are linearizable. The row's own Deadline is still enforced by normalize.
	Deadline time.Time
	// Actor is the authenticated approver (an account id or operator label) and
	// ActorKind its principal kind. They are recorded on the answer, never used
	// to authorize.
	Actor     string
	ActorKind string
}

// AdjustDecisionDeadlineRequest changes the countdown of an open decision.
type AdjustDecisionDeadlineRequest struct {
	TenantID   uuid.UUID
	SessionID  uuid.UUID
	DecisionID uuid.UUID
	// Mode is pause, resume or extend.
	Mode string
	// Seconds is required for extend: it is added to the remaining countdown.
	Seconds int64
	// RequestID is the idempotency key of an extend (optional; pause/resume are
	// naturally idempotent).
	RequestID string
	// Actor/ActorKind are the audit attribution of the caller changing the
	// countdown; they are recorded, never used to authorize.
	Actor     string
	ActorKind string
}

// DecisionRow is the durable projection of one decision. Events is the answer
// journal; it is stored in the same row so a read reconstructs the whole
// lifecycle without a second table.
type DecisionRow struct {
	TenantID      uuid.UUID
	SessionID     uuid.UUID
	DecisionID    uuid.UUID
	RequestID     string
	RunID         string
	AttemptID     string
	Kind          string
	Prompt        string
	Options       []DecisionOption
	Questions     []DecisionQuestion
	AllowFreeText bool
	// Sensitive is the opener-declared masking marker; it is durable with the
	// question and never derived from Kind.
	Sensitive  bool
	Status     DecisionStatus
	CreatedAt  time.Time
	Deadline   time.Time
	Paused     bool
	PausedAt   *time.Time
	AnsweredAt *time.Time
	Answer     *DecisionAnswer
	// Answers persists the per-question answers of a multi-question decision.
	Answers map[string]DecisionAnswer
	Events  []DecisionEvent
}

// DecisionStore persists decision rows and their journals. Two
// implementations exist: MemoryDecisionStore (tests, and a degraded
// no-database mode) and TasksDecisionStore (PostgreSQL, over the existing
// tasks bookkeeping table).
type DecisionStore interface {
	// Create inserts a row. An existing (tenant, session, decision) is left
	// untouched; the caller reads it back to answer with the stored value.
	Create(ctx context.Context, row DecisionRow) error
	Get(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (DecisionRow, error)
	Save(ctx context.Context, row DecisionRow) error
	List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]DecisionRow, error)
}

// DecisionBrokerOptions configures the broker.
type DecisionBrokerOptions struct {
	Store DecisionStore
	Hooks *HookBus
	// DefaultTimeout applies when OpenDecisionRequest.Timeout is zero.
	DefaultTimeout time.Duration
	Logger         *slog.Logger
	// Now overrides the clock (tests).
	Now func() time.Time
}

const (
	defaultDecisionTimeout = 5 * time.Minute
	maxDecisionTimeout     = 24 * time.Hour
	decisionNamespaceSeed  = "keel.decision.v1"
	// maxDecisionsPerSession bounds the in-process answer journal lookups and
	// the waiter bookkeeping; the durable rows are unbounded but a session that
	// opens thousands of decisions is a bug.
	maxDecisionsPerSession = 512
	// maxDecisionAdjustments bounds one decision's pause/resume/extend journal.
	// The journal is part of every decision read and must stay small; a client
	// can always re-open a question if it needs more control than this.
	maxDecisionAdjustments = 64
	// maxDecisionQuestions bounds one batch decision's question list. The
	// questions and their answers live in the task row's JSON documents, so a
	// buggy client cannot grow a row without bound.
	maxDecisionQuestions = 32
	// maxDecisionQuestionIDLen bounds one question's stable id.
	maxDecisionQuestionIDLen = 128
	// maxDecisionRequestIDLen bounds the opener key a pause/resume/extend may
	// record. The adjustment cap counts entries but not their size, so without
	// this bound 64 entries could each carry an arbitrarily large requestId
	// (the HTTP body cap is per request, not per journal). 128 bytes matches
	// the plugin approval opener key.
	maxDecisionRequestIDLen = 128
	// decisionStreamRing bounds the replay a reconnecting client can request.
	// Beyond it the stream answers a fresh snapshot (replacement state), so a
	// long disconnect cannot grow memory without bound.
	decisionStreamRing = 512
	// decisionStreamSubscriberBuffer is one subscriber's live queue. A decision
	// transition is sparse; a client that falls this far behind is resumed from
	// a snapshot instead of growing the queue forever.
	decisionStreamSubscriberBuffer = 256
	// maxDecisionStreamSubscribers bounds one session's live readers. The web
	// client needs one; the budget leaves room for a native/embedded viewer
	// without letting a bug hold unbounded streams.
	maxDecisionStreamSubscribers = 8
	// decisionCallbackTimeout bounds one timer callback's store read/write. The
	// callback derives from the broker context, so Close can cancel it sooner.
	decisionCallbackTimeout = 5 * time.Second
	// decisionCloseWait bounds Close's drain of running timer callbacks when the
	// caller has no deadline. A callback still running at the budget is recorded
	// as abandoned, never waited on without bound.
	decisionCloseWait = 5 * time.Second
)

// DecisionStreamEvent is one transition on a session's decision stream. Seq is
// the session-level stream sequence (the SSE id cursor); Type is the journal
// entry type and the SSE event suffix.
type DecisionStreamEvent struct {
	Seq      int64     `json:"seq"`
	Type     string    `json:"type"`
	At       time.Time `json:"at"`
	Decision Decision  `json:"decision"`
	// Answer is the answer recorded by this transition (a batch lock carries
	// its questionId; a terminal answer carries the final/single answer).
	Answer *DecisionAnswer `json:"answer,omitempty"`
}

// DecisionStreamCursor is a client's resume position: the stream instance
// epoch (session-bound and recreated with the stream) and the last sequence it
// received.
type DecisionStreamCursor struct {
	Epoch string
	Seq   int64
}

// decisionSessionStream is one session's in-process fan-out: the epoch, the
// last issued sequence, a bounded replay ring and the live subscribers.
type decisionSessionStream struct {
	epoch string
	seq   int64
	ring  []DecisionStreamEvent
	subs  map[chan DecisionStreamEvent]struct{}
}

// DecisionStreamSubscription is one open stream reader. A fresh/expired cursor
// yields Snapshot; a live cursor yields Replay. Events is the live channel; it
// closes when the subscriber overflowed, and the handler then re-subscribes for
// a snapshot.
type DecisionStreamSubscription struct {
	epoch       string
	ch          chan DecisionStreamEvent
	replay      []DecisionStreamEvent
	snapshot    []Decision
	hasSnapshot bool
	closeOnce   sync.Once
	unsubscribe func()
}

// Epoch is the session-bound stream epoch that issued the sequence.
func (s *DecisionStreamSubscription) Epoch() string { return s.epoch }

// HasSnapshot reports whether the subscription carries replacement state.
func (s *DecisionStreamSubscription) HasSnapshot() bool { return s.hasSnapshot }

// Events is the live event channel. A close means the subscriber overflowed and
// the reader must resynchronize from a fresh snapshot.
func (s *DecisionStreamSubscription) Events() <-chan DecisionStreamEvent { return s.ch }

// Replay is the ring tail after the resume cursor (empty for a snapshot).
func (s *DecisionStreamSubscription) Replay() []DecisionStreamEvent { return s.replay }

// Snapshot is the durable decision list for a fresh or expired cursor.
func (s *DecisionStreamSubscription) Snapshot() []Decision { return s.snapshot }

// Close releases the subscription. It is idempotent.
func (s *DecisionStreamSubscription) Close() {
	if s.unsubscribe != nil {
		s.closeOnce.Do(s.unsubscribe)
	}
}

// DecisionBroker implements the decision primitive: open, answer (idempotent),
// wait (bounded), timeout and cancellation.
type DecisionBroker struct {
	store   DecisionStore
	hooks   *HookBus
	log     *slog.Logger
	now     func() time.Time
	timeout time.Duration

	locks keyedMutex

	// epoch is the broker-wide prefix. Each session's stream epoch binds the
	// session id, so a cursor from another session cannot replay this one.
	epoch string

	mu      sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
	timers  map[string]*time.Timer
	closed  bool
	// closeDone closes when the first CloseContext finishes its timer drain and
	// stream teardown; a concurrent second caller waits for it instead of
	// returning while the first close is still in flight.
	closeDone chan struct{}
	// timerCtx is the parent of every timeout callback's store operation. Close
	// cancels it, so a callback blocked in the store is released instead of
	// writing after the broker closed.
	timerCtx    context.Context
	timerCancel context.CancelFunc
	// callbacks tracks timeout callbacks (armed or running) so Close can wait
	// for the running ones. A callback added by scheduleTimeout runs or the
	// stopper calls Done; the WaitGroup is never reused after Close.
	callbacks          sync.WaitGroup
	activeCallbacks    atomic.Int64
	abandonedCallbacks atomic.Int64

	streamMu     sync.Mutex
	streams      map[string]*decisionSessionStream
	streamClosed bool
}

// NewDecisionBroker builds a broker. A nil store keeps the primitive available
// in memory (degraded: restart loses rows); production wires TasksDecisionStore.
func NewDecisionBroker(opts DecisionBrokerOptions) *DecisionBroker {
	if opts.Store == nil {
		opts.Store = NewMemoryDecisionStore()
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.DefaultTimeout <= 0 {
		opts.DefaultTimeout = defaultDecisionTimeout
	}
	if opts.DefaultTimeout > maxDecisionTimeout {
		opts.DefaultTimeout = maxDecisionTimeout
	}
	timerCtx, timerCancel := context.WithCancel(context.Background())
	b := &DecisionBroker{
		store:       opts.Store,
		hooks:       opts.Hooks,
		log:         opts.Logger,
		now:         opts.Now,
		timeout:     opts.DefaultTimeout,
		locks:       keyedMutex{locks: make(map[string]*lockEntry)},
		epoch:       uuid.NewString(),
		waiters:     make(map[string]map[chan struct{}]struct{}),
		timers:      make(map[string]*time.Timer),
		streams:     make(map[string]*decisionSessionStream),
		timerCtx:    timerCtx,
		timerCancel: timerCancel,
	}
	return b
}

// sessionStreamKey names one session's decision stream (the tenant is part of
// the key so a session id can never leak across tenants).
func sessionStreamKey(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + ":" + sessionID.String()
}

// newStreamEpoch binds the broker epoch to one session and one stream
// instance. A cursor from session A cannot replay against session B, and a
// cursor from a stream that was reclaimed and recreated cannot skip the new
// instance's snapshot.
func (b *DecisionBroker) newStreamEpoch(sessionID uuid.UUID) string {
	return b.epoch + "-" + sessionID.String() + "-" + uuid.NewString()
}

// DecisionIDFor derives the idempotent decision id of an opener request. The
// same (tenant, session, requestId) always names the same decision, so a retried
// open cannot duplicate the question and a restarted process can find it again.
func DecisionIDFor(tenantID, sessionID uuid.UUID, requestID string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(decisionNamespaceSeed+"|"+
		tenantID.String()+"|"+sessionID.String()+"|"+requestID))
}

func decisionKey(tenantID, sessionID, decisionID uuid.UUID) string {
	return tenantID.String() + ":" + sessionID.String() + ":" + decisionID.String()
}

// normalizeOpenDecisionRequest validates the question shape and normalizes a
// one-element questions list back to the legacy single-question wire fields.
// The request is a value copy, so every slice is cloned before mutation and the
// caller's memory is never touched.
func normalizeOpenDecisionRequest(req *OpenDecisionRequest) error {
	if len(req.Questions) == 0 {
		if req.Prompt == "" && len(req.Options) == 0 {
			return fmt.Errorf("%w: prompt or options are required", ErrInvalidDecision)
		}
		return validateDecisionOptions(req.Options)
	}
	req.Questions = copyDecisionQuestions(req.Questions)
	if len(req.Questions) > maxDecisionQuestions {
		return fmt.Errorf("%w: at most %d questions are allowed", ErrInvalidDecision, maxDecisionQuestions)
	}
	if len(req.Questions) > 1 && !decisionKindAllowsSkip(req.Kind) {
		return fmt.Errorf("%w: multi-question decisions are not allowed for approval or server action kinds", ErrInvalidDecision)
	}
	if len(req.Questions) == 1 {
		q := &req.Questions[0]
		if q.Prompt == "" {
			q.Prompt = req.Prompt
		}
		if len(q.Options) == 0 && len(req.Options) > 0 {
			q.Options = append([]DecisionOption(nil), req.Options...)
		}
		if req.AllowFreeText {
			q.AllowFreeText = true
		}
		if !decisionKindAllowsSkip(req.Kind) {
			q.SkipAllowed = false
		}
		// The single-question wire is the legacy top-level fields: derive them
		// from the one question so an old client sees the same decision.
		req.Prompt = q.Prompt
		req.Options = append([]DecisionOption(nil), q.Options...)
		req.AllowFreeText = q.AllowFreeText
	} else {
		if len(req.Options) > 0 {
			return fmt.Errorf("%w: a multi-question decision carries options per question", ErrInvalidDecision)
		}
		if req.AllowFreeText {
			return fmt.Errorf("%w: a multi-question decision carries allowFreeText per question", ErrInvalidDecision)
		}
		for i := range req.Questions {
			req.Questions[i].SkipAllowed = req.Questions[i].SkipAllowed && decisionKindAllowsSkip(req.Kind)
		}
	}
	seen := make(map[string]struct{}, len(req.Questions))
	for i := range req.Questions {
		q := &req.Questions[i]
		if strings.TrimSpace(q.QuestionID) == "" {
			return fmt.Errorf("%w: every question needs a questionId", ErrInvalidDecision)
		}
		if len(q.QuestionID) > maxDecisionQuestionIDLen {
			return fmt.Errorf("%w: questionId must be at most %d bytes", ErrInvalidDecision, maxDecisionQuestionIDLen)
		}
		if _, dup := seen[q.QuestionID]; dup {
			return fmt.Errorf("%w: duplicate questionId %q", ErrInvalidDecision, q.QuestionID)
		}
		seen[q.QuestionID] = struct{}{}
		if q.Prompt == "" && len(q.Options) == 0 {
			return fmt.Errorf("%w: question %q needs a prompt or options", ErrInvalidDecision, q.QuestionID)
		}
		if err := validateDecisionOptions(q.Options); err != nil {
			return fmt.Errorf("question %q: %w", q.QuestionID, err)
		}
	}
	return nil
}

// Open creates (or returns) a decision and starts its timeout. created reports
// whether this call inserted the row.
func (b *DecisionBroker) Open(ctx context.Context, req OpenDecisionRequest) (Decision, bool, error) {
	if req.TenantID == uuid.Nil || req.SessionID == uuid.Nil {
		return Decision{}, false, fmt.Errorf("%w: tenant and session are required", ErrInvalidDecision)
	}
	if req.Kind == "" {
		req.Kind = "approval"
	}
	if err := normalizeOpenDecisionRequest(&req); err != nil {
		return Decision{}, false, err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = b.timeout
	}
	if timeout > maxDecisionTimeout {
		timeout = maxDecisionTimeout
	}
	requestID := req.RequestID
	if requestID == "" {
		requestID = uuid.NewString()
	}
	decisionID := DecisionIDFor(req.TenantID, req.SessionID, requestID)
	key := decisionKey(req.TenantID, req.SessionID, decisionID)
	unlock := b.locks.Lock(key)
	defer unlock()

	if row, err := b.store.Get(ctx, req.TenantID, req.SessionID, decisionID); err == nil {
		// Already opened: the retry gets the stored decision (with whatever
		// terminal state it reached meanwhile). The identity of the question is
		// (requestId, kind, prompt, options, questions, sensitive): a different
		// question cannot reuse an existing row, or a caller could squat an
		// approval's derived id with a harmless-looking prompt and then answer
		// it. An omitted options list is the API's "re-address the same
		// question" shape, so it reuses the stored menu instead of conflicting.
		// The sensitivity marker belongs to the question shape: silently
		// turning a masked question into a plain one under the same id would
		// change the contract.
		optionsMatch := len(req.Options) == 0 || sameDecisionOptions(row.Options, req.Options)
		questionsMatch := sameDecisionQuestions(row.Questions, req.Questions)
		if !questionsMatch && len(req.Questions) == 0 && len(row.Questions) == 1 {
			// A single-question decision was opened through questions[] and an
			// older/simpler retry re-addresses it with the legacy top-level
			// fields. They name the same one question.
			q := row.Questions[0]
			questionsMatch = q.Prompt == req.Prompt && q.AllowFreeText == req.AllowFreeText &&
				(len(req.Options) == 0 || sameDecisionOptions(q.Options, req.Options))
		}
		if row.Kind != req.Kind || row.Prompt != req.Prompt || row.Sensitive != req.Sensitive ||
			!optionsMatch || !questionsMatch {
			return Decision{}, false, fmt.Errorf(
				"%w: requestId %q was already opened with a different kind/prompt", ErrDecisionConflict, requestID)
		}
		row = b.normalize(ctx, row)
		return rowToDecision(row), false, nil
	} else if !errors.Is(err, ErrDecisionNotFound) {
		return Decision{}, false, err
	}

	now := b.now()
	row := DecisionRow{
		TenantID:      req.TenantID,
		SessionID:     req.SessionID,
		DecisionID:    decisionID,
		RequestID:     requestID,
		RunID:         strings.TrimSpace(req.RunID),
		AttemptID:     strings.TrimSpace(req.AttemptID),
		Kind:          req.Kind,
		Prompt:        req.Prompt,
		Options:       append([]DecisionOption(nil), req.Options...),
		Questions:     copyDecisionQuestions(req.Questions),
		AllowFreeText: req.AllowFreeText,
		Sensitive:     req.Sensitive,
		Status:        DecisionOpen,
		CreatedAt:     now,
		Deadline:      now.Add(timeout),
		Events: []DecisionEvent{{
			Seq:        1,
			DecisionID: decisionID.String(),
			Type:       DecisionEventOpened,
			At:         now,
		}},
	}
	if err := b.store.Create(ctx, row); err != nil {
		return Decision{}, false, err
	}
	b.scheduleTimeout(key, req.TenantID, req.SessionID, decisionID, timeout)
	decision := rowToDecision(row)
	b.emit(HookDecisionOpened, decision, "open")
	b.publishDecision(req.TenantID, req.SessionID, decision, DecisionEventOpened, now)
	return decision, true, nil
}

// resolveAnswerQuestion resolves the question an answer targets. batch is true
// for a multi-question decision (where questionId is required and every
// question has its own answer slot). A single-question decision (legacy or a
// one-element questions list) accepts an empty questionId and uses the legacy
// row.Answer slot.
func resolveAnswerQuestion(row DecisionRow, requested string) (question DecisionQuestion, batch bool, err error) {
	if len(row.Questions) == 0 {
		if requested != "" {
			return DecisionQuestion{}, false, fmt.Errorf("%w: decision has no questionId %q", ErrInvalidDecision, requested)
		}
		return DecisionQuestion{
			Prompt:        row.Prompt,
			Options:       row.Options,
			AllowFreeText: row.AllowFreeText,
			SkipAllowed:   decisionSkipAllowed(row),
		}, false, nil
	}
	if len(row.Questions) == 1 {
		q := row.Questions[0]
		if requested != "" && requested != q.QuestionID {
			return DecisionQuestion{}, false, fmt.Errorf("%w: unknown questionId %q", ErrInvalidDecision, requested)
		}
		// A single question and a legacy single decision share one skip
		// affordance: the decision-level derivation, so a row written by an
		// older version (or a hand-built test row) cannot advertise a skip that
		// the answer path refuses.
		q.SkipAllowed = decisionSkipAllowed(row)
		return q, false, nil
	}
	if requested == "" {
		return DecisionQuestion{}, false, fmt.Errorf("%w: questionId is required for a multi-question decision", ErrInvalidDecision)
	}
	for _, q := range row.Questions {
		if q.QuestionID == requested {
			return q, true, nil
		}
	}
	return DecisionQuestion{}, false, fmt.Errorf("%w: unknown questionId %q", ErrInvalidDecision, requested)
}

// Answer records an answer idempotently. duplicate reports that this exact
// answer was already recorded (no new journal entry, no new hook). A
// multi-question decision locks one question at a time and stays open until
// every question has an answer (including skip); only the last answer settles
// the decision and wakes waiters.
func (b *DecisionBroker) Answer(ctx context.Context, req AnswerDecisionRequest) (Decision, bool, error) {
	if req.TenantID == uuid.Nil || req.SessionID == uuid.Nil || req.DecisionID == uuid.Nil {
		return Decision{}, false, fmt.Errorf("%w: tenant, session and decision are required", ErrInvalidDecision)
	}
	key := decisionKey(req.TenantID, req.SessionID, req.DecisionID)
	unlock := b.locks.Lock(key)
	defer unlock()

	row, err := b.store.Get(ctx, req.TenantID, req.SessionID, req.DecisionID)
	if err != nil {
		return Decision{}, false, err
	}
	row = b.normalize(ctx, row)
	if row.Status == DecisionOpen && !req.Deadline.IsZero() && !b.now().Before(req.Deadline) {
		// The caller's own deadline has fired. Expire under the same keyed lock
		// so an answer and the caller's timeout settle cannot both win: either
		// this answer is recorded before the deadline, or the row is timed_out
		// and the answer is refused.
		expired, err := b.expireLocked(ctx, row, "deadline passed")
		if err != nil {
			return Decision{}, false, err
		}
		return rowToDecision(expired), false, ErrDecisionClosed
	}
	switch row.Status {
	case DecisionAnswered:
		question, batch, resolveErr := resolveAnswerQuestion(row, req.QuestionID)
		if resolveErr != nil {
			return rowToDecision(row), false, resolveErr
		}
		existing := row.Answer
		if batch {
			answer, ok := row.Answers[question.QuestionID]
			if !ok {
				existing = nil
			} else {
				existing = &answer
			}
		}
		if existing != nil && sameAnswer(*existing, req) {
			return rowToDecision(row), true, nil
		}
		return rowToDecision(row), false, ErrDecisionConflict
	case DecisionTimedOut, DecisionCancelled:
		return rowToDecision(row), false, ErrDecisionClosed
	}

	question, batch, err := resolveAnswerQuestion(row, req.QuestionID)
	if err != nil {
		return rowToDecision(row), false, err
	}
	if batch {
		if existing, ok := row.Answers[question.QuestionID]; ok {
			if sameAnswer(existing, req) {
				return rowToDecision(row), true, nil
			}
			return rowToDecision(row), false, ErrDecisionConflict
		}
	}

	answer := DecisionAnswer{
		OptionID: req.OptionID, Text: req.Text, Skipped: req.Skip,
		QuestionID: question.QuestionID, At: b.now(),
		AnsweredBy: strings.TrimSpace(req.Actor), AnsweredByKind: strings.TrimSpace(req.ActorKind),
	}
	if answer.Skipped {
		if answer.OptionID != "" || answer.Text != "" {
			return rowToDecision(row), false, fmt.Errorf("%w: skip cannot be combined with optionId or text", ErrInvalidDecision)
		}
		if !decisionQuestionAllowsSkip(row, question) {
			return rowToDecision(row), false, fmt.Errorf(
				"%w: kind %q does not allow skip; answer the deny option instead", ErrDecisionSkipNotAllowed, row.Kind)
		}
	} else {
		if answer.OptionID == "" && answer.Text == "" {
			return rowToDecision(row), false, fmt.Errorf("%w: optionId, text or skip is required", ErrInvalidDecision)
		}
		if answer.OptionID != "" {
			found := false
			for _, option := range question.Options {
				if option.ID == answer.OptionID {
					found = true
					break
				}
			}
			if !found {
				return rowToDecision(row), false, fmt.Errorf("%w: unknown optionId %q", ErrInvalidDecision, answer.OptionID)
			}
		}
		if answer.Text != "" && !question.AllowFreeText {
			return rowToDecision(row), false, fmt.Errorf("%w: free text is not allowed for this decision", ErrInvalidDecision)
		}
	}

	settled := true
	eventType := DecisionEventQuestionAnswered
	if batch {
		if row.Answers == nil {
			row.Answers = make(map[string]DecisionAnswer, len(row.Questions))
		}
		row.Answers[question.QuestionID] = answer
		settled = len(row.Answers) >= len(row.Questions)
	} else {
		row.Answer = &answer
	}
	if settled {
		row.Status = DecisionAnswered
		row.Paused = false
		row.PausedAt = nil
		answeredAt := answer.At
		row.AnsweredAt = &answeredAt
		eventType = DecisionEventAnswered
	}
	row.Events = append(row.Events, DecisionEvent{
		Seq:        nextDecisionSeq(row.Events),
		DecisionID: row.DecisionID.String(),
		Type:       eventType,
		At:         answer.At,
		Answer:     &answer,
	})
	if err := b.store.Save(ctx, row); err != nil {
		return Decision{}, false, err
	}
	if settled {
		b.cancelTimeout(key)
		b.notifyWaiters(key)
	}
	decision := rowToDecision(row)
	if settled {
		b.emit(HookDecisionAnswered, decision, "answered")
	}
	b.publishDecision(req.TenantID, req.SessionID, decision, eventType, answer.At, &answer)
	return decision, false, nil
}

// Wait blocks until the decision reaches a terminal state or ctx ends.
func (b *DecisionBroker) Wait(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (Decision, error) {
	key := decisionKey(tenantID, sessionID, decisionID)
	if row, err := b.store.Get(ctx, tenantID, sessionID, decisionID); err != nil {
		return Decision{}, err
	} else {
		row = b.expireRow(ctx, row)
		if row.Status.Terminal() {
			return rowToDecision(row), nil
		}
	}
	ch := b.addWaiter(key)
	defer b.removeWaiter(key, ch)
	// Re-check after registering: a settle that saved the terminal row and
	// notified waiters between the initial read and addWaiter found no waiter
	// to wake. If this read still sees open, the settle's save has not happened
	// yet and its notify runs after registration; extra Gets are accepted.
	if row, err := b.store.Get(ctx, tenantID, sessionID, decisionID); err != nil {
		return Decision{}, err
	} else {
		row = b.expireRow(ctx, row)
		if row.Status.Terminal() {
			return rowToDecision(row), nil
		}
	}
	select {
	case <-ctx.Done():
		return Decision{}, ctx.Err()
	case <-ch:
		row, err := b.store.Get(ctx, tenantID, sessionID, decisionID)
		if err != nil {
			return Decision{}, err
		}
		return rowToDecision(b.expireRow(ctx, row)), nil
	}
}

// Get reads one decision; the second result reports existence.
func (b *DecisionBroker) Get(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (Decision, bool) {
	row, err := b.store.Get(ctx, tenantID, sessionID, decisionID)
	if err != nil {
		return Decision{}, false
	}
	return rowToDecision(b.expireRow(ctx, row)), true
}

// List returns the session's decisions, newest first.
func (b *DecisionBroker) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]Decision, error) {
	rows, err := b.store.List(ctx, tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		// A fresh clock per row: the deadline may pass between two reads, and
		// ensureTimeout re-reads the clock.
		now := b.now()
		if rows[i].Status == DecisionOpen && !rows[i].Paused && !now.Before(rows[i].Deadline) {
			rows[i] = b.expireRow(ctx, rows[i])
			continue
		}
		if rows[i].Status == DecisionOpen && !rows[i].Paused {
			// A read (including a stream snapshot) re-arms the durable deadline:
			// a broker restarted while the row was open has no timer yet, and a
			// connected client must still observe the timeout without polling.
			// ensureTimeout reports false when the deadline has passed since the
			// loop's now; expireRow then applies the durable rule with a fresh
			// clock instead of leaving the row open without a timer.
			if !b.ensureTimeout(rows[i]) {
				rows[i] = b.expireRow(ctx, rows[i])
			}
		}
	}
	out := make([]Decision, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToDecision(row))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].DecisionID > out[j].DecisionID
	})
	if len(out) > maxDecisionsPerSession {
		out = out[:maxDecisionsPerSession]
	}
	return out, nil
}

// DecisionCancelTarget is one stop target's decision-cancellation identity.
// Terminal is the Run's current terminal state: a terminal target cancels an
// open decision even when its recorded attempt no longer matches.
type DecisionCancelTarget struct {
	RunID     string
	AttemptID string
	Terminal  bool
}

// CancelSession cancels every open decision of a session. It is kept for
// explicit session-wide operations (the approve tool's own timeout/cancel
// fallback uses CancelDecision instead, and stop uses CancelTargets).
func (b *DecisionBroker) CancelSession(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) int {
	return b.cancelOpenDecisions(ctx, tenantID, sessionID, nil, reason)
}

// CancelTargets cancels open decisions attributable to one stop batch's
// targets. A decision matches only when its run_id equals the target Run (a
// legacy row with no run_id never matches), and when the decision carries an
// attempt it must either equal the target attempt or the target Run must be
// terminal. Newer same-session Runs therefore keep their open approvals.
func (b *DecisionBroker) CancelTargets(ctx context.Context, tenantID, sessionID uuid.UUID, targets []DecisionCancelTarget, reason string) int {
	if len(targets) == 0 {
		return 0
	}
	return b.cancelOpenDecisions(ctx, tenantID, sessionID, func(row DecisionRow) bool {
		for _, target := range targets {
			if target.RunID == "" || row.RunID != target.RunID {
				continue
			}
			if row.AttemptID == "" || target.Terminal {
				return true
			}
			if target.AttemptID != "" && row.AttemptID == target.AttemptID {
				return true
			}
		}
		return false
	}, reason)
}

// CancelDecision cancels exactly one open decision. It is the run-local
// fallback the approve tool uses when its wait context is cancelled, so it
// never touches a newer Run's question in the same session.
func (b *DecisionBroker) CancelDecision(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, reason string) bool {
	return b.cancelOpenDecisions(ctx, tenantID, sessionID, func(row DecisionRow) bool {
		return row.DecisionID == decisionID
	}, reason) > 0
}

// openDecisionLister is implemented by decision stores that can enumerate a
// tenant's open rows after a keyset cursor. It is optional: a store without
// tenant-wide reads simply has no recovery sweep (the normal stop path already
// cancels by target).
type openDecisionLister interface {
	ListOpenDecisions(ctx context.Context, tenantID uuid.UUID, afterCreated time.Time, afterID uuid.UUID, limit int) ([]DecisionRow, error)
}

// maxDecisionReconcilePages bounds one tenant's recovery sweep. The page loop
// makes progress past long-lived open decisions instead of starving on the first
// page; 64 pages is a hard cap per tick, and the next tick resumes from the
// beginning after its own cancellations have shrunk the set.
const maxDecisionReconcilePages = 64

// ReconcileCanceledRunDecisions is the bounded crash-recovery backstop for stop
// requests that committed run.canceled after their process had already opened a
// decision but before the target-scoped cancellation ran. It pages through
// tenant's open rows, asks runCanceled about each row's Run (rows with no RunID
// are left alone: they belong to a session, not to a Run), and cancels only
// rows whose Run is already terminal-canceled. A newer Run's decision is never
// touched because the callback is evaluated per Run id.
//
// It returns the number of decisions cancelled. Lookup failures are logged and
// skipped so one transient read cannot abort the rest of the sweep.
func (b *DecisionBroker) ReconcileCanceledRunDecisions(ctx context.Context, tenantID uuid.UUID, limit int, runCanceled func(context.Context, uuid.UUID) (bool, error)) (int, error) {
	if b == nil || tenantID == uuid.Nil || limit <= 0 || runCanceled == nil {
		return 0, nil
	}
	lister, ok := b.store.(openDecisionLister)
	if !ok {
		return 0, nil
	}
	cancelled := 0
	var cursorCreated time.Time
	var cursorID uuid.UUID
	for page := 0; page < maxDecisionReconcilePages; page++ {
		rows, err := lister.ListOpenDecisions(ctx, tenantID, cursorCreated, cursorID, limit)
		if err != nil {
			return cancelled, err
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			if row.Status != DecisionOpen || row.RunID == "" {
				continue
			}
			runID, err := uuid.Parse(row.RunID)
			if err != nil {
				continue
			}
			stop, err := runCanceled(ctx, runID)
			if err != nil {
				b.log.Warn("reconcile canceled run decisions: read run",
					"run_id", row.RunID, "decision_id", row.DecisionID, "err", err)
				continue
			}
			if !stop {
				continue
			}
			if b.CancelDecision(ctx, tenantID, row.SessionID, row.DecisionID,
				"the run was canceled while this decision was open") {
				cancelled++
			}
		}
		last := rows[len(rows)-1]
		cursorCreated, cursorID = last.CreatedAt, last.DecisionID
		if len(rows) < limit {
			break
		}
	}
	return cancelled, nil
}

func (b *DecisionBroker) cancelOpenDecisions(ctx context.Context, tenantID, sessionID uuid.UUID, match func(DecisionRow) bool, reason string) int {
	rows, err := b.store.List(ctx, tenantID, sessionID)
	if err != nil {
		b.log.Warn("cancel session decisions", "session_id", sessionID, "err", err)
		return 0
	}
	changed := 0
	for _, candidate := range rows {
		if candidate.Status != DecisionOpen {
			continue
		}
		if match != nil && !match(candidate) {
			continue
		}
		key := decisionKey(tenantID, sessionID, candidate.DecisionID)
		unlock := b.locks.Lock(key)
		row, err := b.store.Get(ctx, tenantID, sessionID, candidate.DecisionID)
		if err != nil || row.Status != DecisionOpen || (match != nil && !match(row)) {
			unlock()
			continue
		}
		row.Status = DecisionCancelled
		row.Paused = false
		row.PausedAt = nil
		now := b.now()
		row.Events = append(row.Events, DecisionEvent{
			Seq:        nextDecisionSeq(row.Events),
			DecisionID: row.DecisionID.String(),
			Type:       DecisionEventCancelled,
			At:         now,
			Detail:     reason,
		})
		if err := b.store.Save(ctx, row); err != nil {
			unlock()
			b.log.Warn("cancel decision", "session_id", sessionID, "decision_id", candidate.DecisionID, "err", err)
			continue
		}
		b.cancelTimeout(key)
		b.notifyWaiters(key)
		decision := rowToDecision(row)
		unlock()
		b.publishDecision(tenantID, sessionID, decision, DecisionEventCancelled, now)
		changed++
	}
	return changed
}

// AdjustDecisionDeadline pauses, resumes or extends the countdown of an open
// decision. The state is durable (the row's Input document plus a journal
// entry), so a restarted broker reconstructs it. duplicate reports an
// idempotent retry (a pause on a paused row, a resume on an armed row, or an
// operation already recorded under the same requestId).
func (b *DecisionBroker) AdjustDecisionDeadline(ctx context.Context, req AdjustDecisionDeadlineRequest) (Decision, bool, error) {
	if req.TenantID == uuid.Nil || req.SessionID == uuid.Nil || req.DecisionID == uuid.Nil {
		return Decision{}, false, fmt.Errorf("%w: tenant, session and decision are required", ErrInvalidDecision)
	}
	switch req.Mode {
	case DecisionDeadlinePause, DecisionDeadlineResume:
	case DecisionDeadlineExtend:
		if req.Seconds <= 0 {
			return Decision{}, false, fmt.Errorf("%w: seconds must be positive", ErrInvalidDecision)
		}
		maxSeconds := int64(maxDecisionTimeout / time.Second)
		if req.Seconds > maxSeconds {
			req.Seconds = maxSeconds
		}
	default:
		return Decision{}, false, fmt.Errorf("%w: mode must be pause, resume or extend", ErrInvalidDecision)
	}
	req.RequestID = strings.TrimSpace(req.RequestID)
	if len(req.RequestID) > maxDecisionRequestIDLen {
		return Decision{}, false, fmt.Errorf(
			"%w: requestId must be at most %d bytes", ErrInvalidDecision, maxDecisionRequestIDLen)
	}

	key := decisionKey(req.TenantID, req.SessionID, req.DecisionID)
	unlock := b.locks.Lock(key)
	defer unlock()

	row, err := b.store.Get(ctx, req.TenantID, req.SessionID, req.DecisionID)
	if err != nil {
		return Decision{}, false, err
	}
	row = b.normalize(ctx, row)
	if row.Status != DecisionOpen {
		return rowToDecision(row), false, ErrDecisionClosed
	}
	// An operation recorded under this idempotency key is one fact, even if a
	// later transition moved the row on (for example pause then resume).
	if req.RequestID != "" {
		eventType := decisionDeadlineEventType(req.Mode)
		for _, event := range row.Events {
			if event.RequestID == req.RequestID && event.Type == eventType {
				return rowToDecision(row), true, nil
			}
		}
	}

	now := b.now()
	switch req.Mode {
	case DecisionDeadlinePause:
		if row.Paused {
			return rowToDecision(row), true, nil
		}
		if decisionAdjustmentCount(row.Events) >= maxDecisionAdjustments {
			return rowToDecision(row), false, ErrDecisionAdjustmentLimit
		}
		remaining := row.Deadline.Sub(now)
		if remaining <= 0 {
			row = b.expireIfDue(ctx, row, false)
			return rowToDecision(row), false, ErrDecisionClosed
		}
		pausedAt := now
		row.Paused = true
		row.PausedAt = &pausedAt
		row.Events = append(row.Events, DecisionEvent{
			Seq:         nextDecisionSeq(row.Events),
			DecisionID:  row.DecisionID.String(),
			Type:        DecisionEventPaused,
			At:          now,
			Detail:      "countdown paused",
			RequestID:   req.RequestID,
			RemainingMS: remaining.Milliseconds(),
			Actor:       strings.TrimSpace(req.Actor),
			ActorKind:   strings.TrimSpace(req.ActorKind),
		})
		if err := b.store.Save(ctx, row); err != nil {
			return Decision{}, false, err
		}
		b.cancelTimeout(key)
		decision := rowToDecision(row)
		b.publishDecision(req.TenantID, req.SessionID, decision, DecisionEventPaused, now)
		return decision, false, nil

	case DecisionDeadlineResume:
		if !row.Paused || row.PausedAt == nil {
			return rowToDecision(row), true, nil
		}
		// Resume is deliberately exempt from the adjustment cap: refusing it at
		// the cap would leave a paused decision frozen forever. It may write the
		// one over-cap entry that re-arms the timeout; the row stays bounded.
		remaining := row.Deadline.Sub(*row.PausedAt)
		if remaining <= 0 {
			// Defensive: a paused countdown can only have a non-positive
			// remainder if the clock moved backwards. Resume expires at once
			// rather than arming a timer that would never fire.
			remaining = time.Millisecond
		}
		row.Paused = false
		row.PausedAt = nil
		row.Deadline = now.Add(remaining)
		row.Events = append(row.Events, DecisionEvent{
			Seq:         nextDecisionSeq(row.Events),
			DecisionID:  row.DecisionID.String(),
			Type:        DecisionEventResumed,
			At:          now,
			Detail:      "countdown resumed",
			RequestID:   req.RequestID,
			RemainingMS: remaining.Milliseconds(),
			Actor:       strings.TrimSpace(req.Actor),
			ActorKind:   strings.TrimSpace(req.ActorKind),
		})
		if err := b.store.Save(ctx, row); err != nil {
			return Decision{}, false, err
		}
		b.scheduleTimeout(key, req.TenantID, req.SessionID, req.DecisionID, remaining)
		decision := rowToDecision(row)
		b.publishDecision(req.TenantID, req.SessionID, decision, DecisionEventResumed, now)
		return decision, false, nil

	case DecisionDeadlineExtend:
		if decisionAdjustmentCount(row.Events) >= maxDecisionAdjustments {
			return rowToDecision(row), false, ErrDecisionAdjustmentLimit
		}
		var remaining time.Duration
		if row.Paused && row.PausedAt != nil {
			remaining = row.Deadline.Sub(*row.PausedAt)
		} else {
			remaining = row.Deadline.Sub(now)
		}
		if remaining < 0 {
			remaining = 0
		}
		remaining += time.Duration(req.Seconds) * time.Second
		if remaining > maxDecisionTimeout {
			remaining = maxDecisionTimeout
		}
		if row.Paused && row.PausedAt != nil {
			row.Deadline = row.PausedAt.Add(remaining)
		} else {
			row.Deadline = now.Add(remaining)
		}
		row.Events = append(row.Events, DecisionEvent{
			Seq:         nextDecisionSeq(row.Events),
			DecisionID:  row.DecisionID.String(),
			Type:        DecisionEventExtended,
			At:          now,
			Detail:      "countdown extended",
			RequestID:   req.RequestID,
			RemainingMS: remaining.Milliseconds(),
			Actor:       strings.TrimSpace(req.Actor),
			ActorKind:   strings.TrimSpace(req.ActorKind),
		})
		if err := b.store.Save(ctx, row); err != nil {
			return Decision{}, false, err
		}
		if !row.Paused {
			b.scheduleTimeout(key, req.TenantID, req.SessionID, req.DecisionID, remaining)
		}
		decision := rowToDecision(row)
		b.publishDecision(req.TenantID, req.SessionID, decision, DecisionEventExtended, now)
		return decision, false, nil
	}
	return Decision{}, false, fmt.Errorf("%w: mode must be pause, resume or extend", ErrInvalidDecision)
}

// Close stops the timers and releases every stream reader. It is idempotent;
// rows are left as they are. It bounds the callback drain with
// decisionCloseWait when the caller has no deadline.
func (b *DecisionBroker) Close() { b.CloseContext(context.Background()) }

// CloseContext stops the timers and releases every stream reader, drawing the
// callback drain from the caller's teardown deadline (or decisionCloseWait when
// ctx has none). A timer callback that already started is cancelled through
// timerCtx and joined; one still running at the budget is recorded as abandoned
// and left behind instead of blocking the teardown. A write that already
// started before Close returned may complete; the closed gate in expireLocked
// keeps a later expiry write from starting.
func (b *DecisionBroker) CloseContext(ctx context.Context) {
	b.mu.Lock()
	if b.closed {
		done := b.closeDone
		b.mu.Unlock()
		if done != nil {
			b.waitCloseDone(ctx, done)
		}
		return
	}
	b.closed = true
	b.closeDone = make(chan struct{})
	done := b.closeDone
	timers := make([]*time.Timer, 0, len(b.timers))
	for _, timer := range b.timers {
		timers = append(timers, timer)
	}
	b.timers = make(map[string]*time.Timer)
	b.mu.Unlock()
	defer close(done)

	// Cancel first: a callback blocked in the store is released before the
	// bounded join. Stop then accounts for every armed timer that never fired.
	b.timerCancel()
	for _, timer := range timers {
		if timer.Stop() {
			b.callbacks.Done()
		}
	}
	b.drainCallbacks(ctx)

	b.streamMu.Lock()
	if !b.streamClosed {
		b.streamClosed = true
		for _, stream := range b.streams {
			for ch := range stream.subs {
				delete(stream.subs, ch)
				close(ch)
			}
		}
		b.streams = make(map[string]*decisionSessionStream)
	}
	b.streamMu.Unlock()
}

// waitCloseDone lets a concurrent second Close caller join the first close,
// bounded by its own deadline (decisionCloseWait when it has none).
func (b *DecisionBroker) waitCloseDone(ctx context.Context, done <-chan struct{}) {
	wait := decisionCloseWait
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < wait {
			wait = remaining
		} else if remaining <= 0 {
			wait = time.Nanosecond
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-ctx.Done():
	case <-timer.C:
	}
}

// drainCallbacks joins the timeout callbacks that already started, bounded by
// ctx's deadline (decisionCloseWait when it has none). A callback still active
// at the budget is counted and warned; an already-cancelled ctx with no active
// callback is not a callback abandonment (the WaitGroup can still hold an armed
// timer that the stopper is accounting for).
func (b *DecisionBroker) drainCallbacks(ctx context.Context) {
	joined := make(chan struct{})
	go func() {
		b.callbacks.Wait()
		close(joined)
	}()
	wait := decisionCloseWait
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < wait {
			wait = remaining
		} else if remaining <= 0 {
			wait = time.Nanosecond
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-joined:
		return
	case <-ctx.Done():
	case <-timer.C:
	}
	select {
	case <-joined:
	default:
		active := b.activeCallbacks.Load()
		if active == 0 {
			return
		}
		b.abandonedCallbacks.Add(1)
		b.log.Warn("decision timer callbacks abandoned after the close budget",
			"active_callbacks", active,
			"abandoned_callbacks", b.abandonedCallbacks.Load())
	}
}

// AbandonedCallbacks reports how many closes expired with a timer callback still
// running. The counter plus the warning log is the record; the callback's own
// closed-gate re-check keeps a later expiry write from starting after close.
func (b *DecisionBroker) AbandonedCallbacks() int64 { return b.abandonedCallbacks.Load() }

// normalize applies the durable timeout rule to a row read from the store: an
// open decision past its deadline becomes timed_out. A paused decision is frozen
// (its deadline is not a promise to fire) and is never expired here. Doing it
// lazily on read makes the timeout survive a restart even when the in-process
// timer died.
func (b *DecisionBroker) normalize(ctx context.Context, row DecisionRow) DecisionRow {
	if row.Status != DecisionOpen || row.Paused || b.now().Before(row.Deadline) {
		return row
	}
	return b.expireIfDue(ctx, row, false)
}

func (b *DecisionBroker) expireRow(ctx context.Context, row DecisionRow) DecisionRow {
	return b.expireIfDue(ctx, row, true)
}

// Expire marks an open decision timed_out now, regardless of its stored
// deadline. It is the deterministic settle for a caller whose own deadline has
// already fired (the sandbox guardian): the caller must not report a deny while
// the durable row is still answerable. A terminal row is returned unchanged
// (changed=false); a paused open row is expired too, because the caller has
// already denied. detail is recorded on the timed_out journal entry.
func (b *DecisionBroker) Expire(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, detail string) (Decision, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil || decisionID == uuid.Nil {
		return Decision{}, false, fmt.Errorf("%w: tenant, session and decision are required", ErrInvalidDecision)
	}
	detail = strings.TrimSpace(detail)
	if detail == "" {
		detail = "deadline passed"
	}
	key := decisionKey(tenantID, sessionID, decisionID)
	unlock := b.locks.Lock(key)
	defer unlock()

	row, err := b.store.Get(ctx, tenantID, sessionID, decisionID)
	if err != nil {
		return Decision{}, false, err
	}
	if row.Status != DecisionOpen {
		return rowToDecision(row), false, nil
	}
	expired, err := b.expireLocked(ctx, row, detail)
	if err != nil {
		return Decision{}, false, err
	}
	return rowToDecision(expired), true, nil
}

// expireLocked applies the timeout transition. The caller holds the decision's
// keyed lock (the keyed mutex is not reentrant).
func (b *DecisionBroker) expireLocked(ctx context.Context, row DecisionRow, detail string) (DecisionRow, error) {
	if b.isClosed() {
		// The broker closed while this expiry was in flight. Do not start a new
		// store write: the durable timeout rule is applied on the next read.
		return row, fmt.Errorf("%w: decision broker is closed", ErrDecisionBrokerClosed)
	}
	now := b.now()
	row.Status = DecisionTimedOut
	row.Paused = false
	row.PausedAt = nil
	row.Events = append(row.Events, DecisionEvent{
		Seq:        nextDecisionSeq(row.Events),
		DecisionID: row.DecisionID.String(),
		Type:       DecisionEventTimedOut,
		At:         now,
		Detail:     detail,
	})
	if err := b.store.Save(ctx, row); err != nil {
		return row, err
	}
	key := decisionKey(row.TenantID, row.SessionID, row.DecisionID)
	b.cancelTimeout(key)
	b.notifyWaiters(key)
	decision := rowToDecision(row)
	b.publishDecision(row.TenantID, row.SessionID, decision, DecisionEventTimedOut, now)
	return row, nil
}

// expireIfDue applies the durable timeout rule. takeLock is false when the
// caller already holds the decision's keyed lock (the keyed mutex is not
// reentrant).
func (b *DecisionBroker) expireIfDue(ctx context.Context, row DecisionRow, takeLock bool) DecisionRow {
	key := decisionKey(row.TenantID, row.SessionID, row.DecisionID)
	if takeLock {
		unlock := b.locks.Lock(key)
		defer unlock()
	}
	current, err := b.store.Get(ctx, row.TenantID, row.SessionID, row.DecisionID)
	if err != nil {
		return row
	}
	if current.Status != DecisionOpen || current.Paused || b.now().Before(current.Deadline) {
		return current
	}
	expired, err := b.expireLocked(ctx, current, "deadline passed")
	if err != nil {
		if !errors.Is(err, ErrDecisionBrokerClosed) {
			b.log.Warn("expire decision", "decision_id", current.DecisionID, "err", err)
		}
		return current
	}
	return expired
}

func (b *DecisionBroker) scheduleTimeout(key string, tenantID, sessionID, decisionID uuid.UUID, after time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if timer, ok := b.timers[key]; ok {
		if timer.Stop() {
			b.callbacks.Done()
		}
	}
	b.timers[key] = b.newTimeoutTimer(key, tenantID, sessionID, decisionID, after)
}

// ensureTimeout arms a timer for an open, non-paused row only when none is
// armed. Periodic reads (the one-second client polls, stream snapshots) must
// not reset a live deadline; a broker restarted while the row was open has no
// timer yet, and this is what re-arms it. It reports false when the deadline
// has already passed (the caller then applies the durable expiry rule with a
// fresh clock).
func (b *DecisionBroker) ensureTimeout(row DecisionRow) bool {
	key := decisionKey(row.TenantID, row.SessionID, row.DecisionID)
	after := row.Deadline.Sub(b.now())
	if after <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return true
	}
	if _, ok := b.timers[key]; ok {
		return true
	}
	b.timers[key] = b.newTimeoutTimer(key, row.TenantID, row.SessionID, row.DecisionID, after)
	return true
}

// newTimeoutTimer builds the expiry callback. The caller holds b.mu, so a
// callback that fires immediately blocks until the timer pointer is published;
// it only deletes the map entry when that entry is still this timer, never a
// replacement armed by a later extend/resume.
func (b *DecisionBroker) newTimeoutTimer(key string, tenantID, sessionID, decisionID uuid.UUID, after time.Duration) *time.Timer {
	b.callbacks.Add(1)
	var timer *time.Timer
	timer = time.AfterFunc(after, func() {
		defer b.callbacks.Done()
		b.activeCallbacks.Add(1)
		defer b.activeCallbacks.Add(-1)
		if b.isClosed() {
			// Close won before the callback started: the durable row is left for
			// the next process to normalize on read instead of writing after close.
			return
		}
		ctx, cancel := context.WithTimeout(b.timerCtx, decisionCallbackTimeout)
		defer cancel()
		row, err := b.store.Get(ctx, tenantID, sessionID, decisionID)
		if err == nil && !b.isClosed() {
			// Close may have started while the read was blocked. The durable
			// timeout rule is re-applied on the next read; writing now would race
			// the store close, so the callback abandons this expiry.
			b.expireRow(ctx, row)
		}
		b.mu.Lock()
		if b.timers[key] == timer {
			delete(b.timers, key)
		}
		b.mu.Unlock()
	})
	return timer
}

func (b *DecisionBroker) isClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *DecisionBroker) cancelTimeout(key string) {
	b.mu.Lock()
	timer := b.timers[key]
	delete(b.timers, key)
	b.mu.Unlock()
	if timer != nil && timer.Stop() {
		b.callbacks.Done()
	}
}

func (b *DecisionBroker) addWaiter(key string) chan struct{} {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	if b.waiters[key] == nil {
		b.waiters[key] = make(map[chan struct{}]struct{})
	}
	b.waiters[key][ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *DecisionBroker) removeWaiter(key string, ch chan struct{}) {
	b.mu.Lock()
	delete(b.waiters[key], ch)
	if len(b.waiters[key]) == 0 {
		delete(b.waiters, key)
	}
	b.mu.Unlock()
}

func (b *DecisionBroker) notifyWaiters(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.waiters[key] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (b *DecisionBroker) emit(event HookEvent, decision Decision, status string) {
	if b.hooks == nil {
		return
	}
	payload := HookPayload{
		Event:      event,
		TenantID:   decision.TenantID,
		SessionID:  decision.SessionID,
		DecisionID: decision.DecisionID,
		RequestID:  decision.RequestID,
		Status:     status,
		At:         b.now(),
	}
	payload.SetData("kind", decision.Kind)
	b.hooks.Emit(payload)
}

// SubscribeDecisionStream registers one reader for a session's decision stream.
// after is nil for a fresh connect (the reader gets Snapshot); otherwise the
// subscription replays the ring after the cursor, or falls back to Snapshot
// when the cursor belongs to another process epoch or has been evicted.
//
// The subscriber is registered BEFORE the snapshot is read, so a transition that
// commits between the snapshot and the live channel cannot be lost. A
// transition reflected in both the snapshot and a queued live event is
// deduplicated by the caller: the snapshot row carries the same per-decision
// journal seq.
func (b *DecisionBroker) SubscribeDecisionStream(ctx context.Context, tenantID, sessionID uuid.UUID, after *DecisionStreamCursor) (*DecisionStreamSubscription, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return nil, fmt.Errorf("%w: tenant and session are required", ErrInvalidDecision)
	}
	key := sessionStreamKey(tenantID, sessionID)
	b.streamMu.Lock()
	if b.streamClosed {
		b.streamMu.Unlock()
		return nil, ErrDecisionBrokerClosed
	}
	stream := b.streams[key]
	if stream == nil {
		stream = &decisionSessionStream{epoch: b.newStreamEpoch(sessionID), subs: make(map[chan DecisionStreamEvent]struct{})}
		b.streams[key] = stream
	}
	if len(stream.subs) >= maxDecisionStreamSubscribers {
		b.streamMu.Unlock()
		return nil, ErrDecisionStreamSaturated
	}
	snapshot := true
	var replay []DecisionStreamEvent
	if after != nil && after.Seq > 0 && after.Epoch == stream.epoch && after.Seq <= stream.seq {
		switch {
		case after.Seq == stream.seq:
			snapshot = false
		case len(stream.ring) == 0 || stream.ring[0].Seq > after.Seq+1:
			// The cursor is older than the retained ring: a replay would skip
			// transitions, so the reader gets replacement state instead.
			snapshot = true
		default:
			snapshot = false
			for _, event := range stream.ring {
				if event.Seq > after.Seq {
					replay = append(replay, event)
				}
			}
		}
	}
	ch := make(chan DecisionStreamEvent, decisionStreamSubscriberBuffer)
	stream.subs[ch] = struct{}{}
	epoch := stream.epoch
	b.streamMu.Unlock()

	sub := &DecisionStreamSubscription{
		epoch:  epoch,
		ch:     ch,
		replay: replay,
		unsubscribe: func() {
			b.streamMu.Lock()
			if current := b.streams[key]; current != nil {
				delete(current.subs, ch)
				// The ring only exists for live readers: releasing the last
				// subscriber releases the session's stream memory too.
				if len(current.subs) == 0 {
					delete(b.streams, key)
				}
			}
			b.streamMu.Unlock()
		},
	}
	if snapshot {
		// List also expires a due row and re-arms a surviving open deadline;
		// its timeout transition is queued on ch and deduplicated against the
		// snapshot by the HTTP writer. The snapshot carries render fields only.
		decisions, err := b.List(ctx, tenantID, sessionID)
		if err != nil {
			sub.Close()
			return nil, err
		}
		for i := range decisions {
			decisions[i] = decisions[i].WireView()
		}
		sub.snapshot = decisions
		sub.hasSnapshot = true
	}
	return sub, nil
}

// publishDecision appends one transition to the session stream and fans it out.
// It runs after the transition is durable, so a reader never sees a state the
// store does not hold. A session with no live reader has no ring: a later
// reader gets a snapshot instead, so an idle session costs no stream memory.
func (b *DecisionBroker) publishDecision(tenantID, sessionID uuid.UUID, decision Decision, eventType string, at time.Time, answer ...*DecisionAnswer) {
	key := sessionStreamKey(tenantID, sessionID)
	b.streamMu.Lock()
	defer b.streamMu.Unlock()
	if b.streamClosed {
		return
	}
	stream := b.streams[key]
	if stream == nil {
		return
	}
	stream.seq++
	var recorded *DecisionAnswer
	if len(answer) > 0 {
		recorded = answer[0]
	}
	event := DecisionStreamEvent{Seq: stream.seq, Type: eventType, At: at, Decision: decision.WireView(), Answer: recorded}
	stream.ring = append(stream.ring, event)
	if len(stream.ring) > decisionStreamRing {
		stream.ring = append(stream.ring[:0], stream.ring[len(stream.ring)-decisionStreamRing:]...)
	}
	for ch := range stream.subs {
		select {
		case ch <- event:
		default:
			// The slow subscriber is resumed from a snapshot by the HTTP
			// handler: close its channel under the lock, never grow the queue.
			delete(stream.subs, ch)
			close(ch)
			if len(stream.subs) == 0 {
				delete(b.streams, key)
			}
		}
	}
}

func nextDecisionSeq(events []DecisionEvent) int64 {
	if len(events) == 0 {
		return 1
	}
	return events[len(events)-1].Seq + 1
}

// decisionAdjustmentCount counts the bounded pause/resume/extend entries.
func decisionAdjustmentCount(events []DecisionEvent) int {
	count := 0
	for _, event := range events {
		switch event.Type {
		case DecisionEventPaused, DecisionEventResumed, DecisionEventExtended:
			count++
		}
	}
	return count
}

func sameAnswer(answer DecisionAnswer, req AnswerDecisionRequest) bool {
	return answer.OptionID == req.OptionID && answer.Text == req.Text && answer.Skipped == req.Skip
}

// decisionRemaining derives the remaining count: an open single-question
// decision needs one answer; an open batch counts unanswered questions; any
// terminal decision is 0 (no further answer can be accepted).
func decisionRemaining(row DecisionRow) int {
	if row.Status != DecisionOpen {
		return 0
	}
	if len(row.Questions) > 1 {
		remaining := len(row.Questions)
		for _, q := range row.Questions {
			if _, ok := row.Answers[q.QuestionID]; ok {
				remaining--
			}
		}
		if remaining < 0 {
			remaining = 0
		}
		return remaining
	}
	return 1
}

// decisionQuestionAllowsSkip is the single source of the skip affordance for
// one question of a row: the kind must permit skip and the question must still
// permit it. A legacy single-question row (no questions[]) has no per-question
// flag, so the kind is the whole answer.
func decisionQuestionAllowsSkip(row DecisionRow, question DecisionQuestion) bool {
	if !decisionKindAllowsSkip(row.Kind) {
		return false
	}
	if len(row.Questions) == 0 {
		return true
	}
	return question.SkipAllowed
}

// decisionSkipAllowed derives the decision-level skip affordance from the same
// per-question predicate: true for a single non-approval question that permits
// skip, and for a batch whose every question permits it. Approval/action kinds
// are always false.
func decisionSkipAllowed(row DecisionRow) bool {
	if len(row.Questions) == 0 {
		return decisionQuestionAllowsSkip(row, DecisionQuestion{})
	}
	for _, q := range row.Questions {
		if !decisionQuestionAllowsSkip(row, q) {
			return false
		}
	}
	return true
}

func rowToDecision(row DecisionRow) Decision {
	decision := Decision{
		DecisionID:    row.DecisionID.String(),
		TenantID:      row.TenantID.String(),
		SessionID:     row.SessionID.String(),
		RequestID:     row.RequestID,
		RunID:         row.RunID,
		AttemptID:     row.AttemptID,
		Kind:          row.Kind,
		Prompt:        row.Prompt,
		Options:       append([]DecisionOption(nil), row.Options...),
		Questions:     copyDecisionQuestions(row.Questions),
		AllowFreeText: row.AllowFreeText,
		SkipAllowed:   decisionSkipAllowed(row),
		Sensitive:     row.Sensitive,
		Status:        row.Status,
		CreatedAt:     row.CreatedAt,
		Deadline:      row.Deadline,
		Paused:        row.Paused,
		PausedAt:      row.PausedAt,
		AnsweredAt:    row.AnsweredAt,
		Answer:        row.Answer,
		Remaining:     decisionRemaining(row),
		Events:        append([]DecisionEvent(nil), row.Events...),
	}
	if len(row.Questions) > 1 {
		decision.Answers = copyDecisionAnswers(row.Answers)
	}
	if len(row.Events) > 0 {
		decision.Seq = row.Events[len(row.Events)-1].Seq
	}
	return decision
}

// keyedMutex serializes work per logical key without one global lock. Entries
// are dropped when the last holder unlocks.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*lockEntry
}

type lockEntry struct {
	mu   sync.Mutex
	refs int
}

// Lock locks key and returns the unlock function.
func (k *keyedMutex) Lock(key string) func() {
	k.mu.Lock()
	entry := k.locks[key]
	if entry == nil {
		entry = &lockEntry{}
		k.locks[key] = entry
	}
	entry.refs++
	k.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
