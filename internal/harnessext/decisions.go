package harnessext

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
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
	DecisionEventOpened    = "opened"
	DecisionEventAnswered  = "answered"
	DecisionEventTimedOut  = "timed_out"
	DecisionEventCancelled = "cancelled"
	DecisionEventPaused    = "paused"
	DecisionEventResumed   = "resumed"
	DecisionEventExtended  = "extended"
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

// DecisionAnswer is the recorded answer: an option for a menu, free text for a
// clarify question, or both when the decision allows free text. AnsweredBy*
// names the authenticated approver (account id or the operator label) and its
// principal kind; it is the audit attribution of "who answered".
type DecisionAnswer struct {
	OptionID       string    `json:"optionId,omitempty"`
	Text           string    `json:"text,omitempty"`
	At             time.Time `json:"at"`
	AnsweredBy     string    `json:"answeredBy,omitempty"`
	AnsweredByKind string    `json:"answeredByKind,omitempty"`
}

// Decision is the wire/state document of one approval question.
type Decision struct {
	DecisionID string `json:"decisionId"`
	TenantID   string `json:"tenantId,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
	// RequestID is the opener's idempotency key: opening twice with the same
	// key returns the same decision.
	RequestID     string           `json:"requestId,omitempty"`
	Kind          string           `json:"kind"`
	Prompt        string           `json:"prompt"`
	Options       []DecisionOption `json:"options,omitempty"`
	AllowFreeText bool             `json:"allowFreeText"`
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
	TenantID      uuid.UUID
	SessionID     uuid.UUID
	RequestID     string
	Kind          string
	Prompt        string
	Options       []DecisionOption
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
	Kind          string
	Prompt        string
	Options       []DecisionOption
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
	Events     []DecisionEvent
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
)

// DecisionStreamEvent is one transition on a session's decision stream. Seq is
// the session-level stream sequence (the SSE id cursor); Type is the journal
// entry type and the SSE event suffix.
type DecisionStreamEvent struct {
	Seq      int64     `json:"seq"`
	Type     string    `json:"type"`
	At       time.Time `json:"at"`
	Decision Decision  `json:"decision"`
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
	b := &DecisionBroker{
		store:   opts.Store,
		hooks:   opts.Hooks,
		log:     opts.Logger,
		now:     opts.Now,
		timeout: opts.DefaultTimeout,
		locks:   keyedMutex{locks: make(map[string]*lockEntry)},
		epoch:   uuid.NewString(),
		waiters: make(map[string]map[chan struct{}]struct{}),
		timers:  make(map[string]*time.Timer),
		streams: make(map[string]*decisionSessionStream),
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

// Open creates (or returns) a decision and starts its timeout. created reports
// whether this call inserted the row.
func (b *DecisionBroker) Open(ctx context.Context, req OpenDecisionRequest) (Decision, bool, error) {
	if req.TenantID == uuid.Nil || req.SessionID == uuid.Nil {
		return Decision{}, false, fmt.Errorf("%w: tenant and session are required", ErrInvalidDecision)
	}
	if req.Kind == "" {
		req.Kind = "approval"
	}
	if req.Prompt == "" && len(req.Options) == 0 {
		return Decision{}, false, fmt.Errorf("%w: prompt or options are required", ErrInvalidDecision)
	}
	seen := make(map[string]struct{}, len(req.Options))
	for _, option := range req.Options {
		if option.ID == "" {
			return Decision{}, false, fmt.Errorf("%w: every option needs an id", ErrInvalidDecision)
		}
		if _, dup := seen[option.ID]; dup {
			return Decision{}, false, fmt.Errorf("%w: duplicate option id %q", ErrInvalidDecision, option.ID)
		}
		seen[option.ID] = struct{}{}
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
		// (requestId, kind, prompt, options, sensitive): a different question
		// cannot reuse an existing row, or a caller could squat an approval's
		// derived id with a harmless-looking prompt and then answer it. An
		// omitted options list is the API's "re-address the same question" shape,
		// so it reuses the stored menu instead of conflicting. The sensitivity
		// marker belongs to the question shape: silently turning a masked
		// question into a plain one under the same id would change the contract.
		optionsMatch := len(req.Options) == 0 || sameDecisionOptions(row.Options, req.Options)
		if row.Kind != req.Kind || row.Prompt != req.Prompt || row.Sensitive != req.Sensitive || !optionsMatch {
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
		Kind:          req.Kind,
		Prompt:        req.Prompt,
		Options:       append([]DecisionOption(nil), req.Options...),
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

// Answer records an answer idempotently. duplicate reports that this exact
// answer was already recorded (no new journal entry, no new hook).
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
		if row.Answer != nil && sameAnswer(*row.Answer, req) {
			return rowToDecision(row), true, nil
		}
		return rowToDecision(row), false, ErrDecisionConflict
	case DecisionTimedOut, DecisionCancelled:
		return rowToDecision(row), false, ErrDecisionClosed
	}

	answer := DecisionAnswer{OptionID: req.OptionID, Text: req.Text, At: b.now(),
		AnsweredBy: strings.TrimSpace(req.Actor), AnsweredByKind: strings.TrimSpace(req.ActorKind)}
	if answer.OptionID == "" && answer.Text == "" {
		return rowToDecision(row), false, fmt.Errorf("%w: optionId or text is required", ErrInvalidDecision)
	}
	if answer.OptionID != "" {
		found := false
		for _, option := range row.Options {
			if option.ID == answer.OptionID {
				found = true
				break
			}
		}
		if !found {
			return rowToDecision(row), false, fmt.Errorf("%w: unknown optionId %q", ErrInvalidDecision, answer.OptionID)
		}
	}
	if answer.Text != "" && !row.AllowFreeText {
		return rowToDecision(row), false, fmt.Errorf("%w: free text is not allowed for this decision", ErrInvalidDecision)
	}

	row.Status = DecisionAnswered
	row.Answer = &answer
	row.Paused = false
	row.PausedAt = nil
	answeredAt := answer.At
	row.AnsweredAt = &answeredAt
	row.Events = append(row.Events, DecisionEvent{
		Seq:        nextDecisionSeq(row.Events),
		DecisionID: row.DecisionID.String(),
		Type:       DecisionEventAnswered,
		At:         answer.At,
		Answer:     &answer,
	})
	if err := b.store.Save(ctx, row); err != nil {
		return Decision{}, false, err
	}
	b.cancelTimeout(key)
	b.notifyWaiters(key)
	decision := rowToDecision(row)
	b.emit(HookDecisionAnswered, decision, "answered")
	b.publishDecision(req.TenantID, req.SessionID, decision, DecisionEventAnswered, answer.At)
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

// CancelSession cancels every open decision of a session (called by the session
// cancel endpoint). It returns how many decisions changed state.
func (b *DecisionBroker) CancelSession(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) int {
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
		key := decisionKey(tenantID, sessionID, candidate.DecisionID)
		unlock := b.locks.Lock(key)
		row, err := b.store.Get(ctx, tenantID, sessionID, candidate.DecisionID)
		if err != nil || row.Status != DecisionOpen {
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
// rows are left as they are.
func (b *DecisionBroker) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	timers := make([]*time.Timer, 0, len(b.timers))
	for _, timer := range b.timers {
		timers = append(timers, timer)
	}
	b.timers = make(map[string]*time.Timer)
	b.mu.Unlock()
	for _, timer := range timers {
		timer.Stop()
	}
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
		b.log.Warn("expire decision", "decision_id", current.DecisionID, "err", err)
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
		timer.Stop()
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
	var timer *time.Timer
	timer = time.AfterFunc(after, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		row, err := b.store.Get(ctx, tenantID, sessionID, decisionID)
		if err == nil {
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

func (b *DecisionBroker) cancelTimeout(key string) {
	b.mu.Lock()
	timer := b.timers[key]
	delete(b.timers, key)
	b.mu.Unlock()
	if timer != nil {
		timer.Stop()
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
func (b *DecisionBroker) publishDecision(tenantID, sessionID uuid.UUID, decision Decision, eventType string, at time.Time) {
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
	event := DecisionStreamEvent{Seq: stream.seq, Type: eventType, At: at, Decision: decision.WireView()}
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
	return answer.OptionID == req.OptionID && answer.Text == req.Text
}

func rowToDecision(row DecisionRow) Decision {
	decision := Decision{
		DecisionID:    row.DecisionID.String(),
		TenantID:      row.TenantID.String(),
		SessionID:     row.SessionID.String(),
		RequestID:     row.RequestID,
		Kind:          row.Kind,
		Prompt:        row.Prompt,
		Options:       append([]DecisionOption(nil), row.Options...),
		AllowFreeText: row.AllowFreeText,
		Sensitive:     row.Sensitive,
		Status:        row.Status,
		CreatedAt:     row.CreatedAt,
		Deadline:      row.Deadline,
		Paused:        row.Paused,
		PausedAt:      row.PausedAt,
		AnsweredAt:    row.AnsweredAt,
		Answer:        row.Answer,
		Events:        append([]DecisionEvent(nil), row.Events...),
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
