package harnessext

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/mcp"
	"github.com/jixoai/keel/internal/sessionstate"
	"github.com/jixoai/keel/internal/store"
)

// TeamStart is the team identity frozen when a captain session starts
// (jixoai/keel#525). It is product-layer data carried into the one append seam;
// the resulting team.started fact is parent-side bookkeeping.
type TeamStart struct {
	TeamID       string
	TeamRevision int64
	TeamHash     string
	CaptainBotID string
	Mission      string
}

// SessionGate is the narrow session seam the product layer needs: create an
// idempotent session row and classify it (external sessions never enter the
// native turn path). *store.Store satisfies both methods.
type SessionGate interface {
	CreateSession(ctx context.Context, tenantID, sessionID uuid.UUID) error
	SessionOwner(ctx context.Context, tenantID, sessionID uuid.UUID) (string, bool, error)
}

// SessionWriteGate is the durable archived/frozen seam StartTurn consults
// before appending a user.message to an EXISTING session. It reads the same row
// the HTTP write routes read, and its decision is the same one
// sessionstate.Check makes (missing → archived → frozen). The serve layer wires
// *store.Store, so every product-initiated input — bot invoke, team start,
// trigger fire, super-agent delivery, sub-agent spawn and fork — shares one
// refusal instead of each call site re-implementing it.
type SessionWriteGate interface {
	ReadSessionWriteState(ctx context.Context, tenantID, sessionID uuid.UUID) (store.SessionFreezeState, error)
}

// RunState is the run-row projection the product layer reads (status only; the
// event log remains the truth).
type RunState struct {
	Status    string `json:"status"`
	Attempts  int    `json:"attempts"`
	CursorSeq int64  `json:"cursorSeq"`
	LastError string `json:"lastError,omitempty"`
}

// RunStatusReader reads the run-row mirror.
type RunStatusReader interface {
	RunState(ctx context.Context, tenantID, sessionID uuid.UUID) (RunState, error)
}

// ErrNoRun reports that the session has no run row (nothing was ever queued).
var ErrNoRun = errors.New("harnessext: session has no run row")

// ErrCancelUnavailable reports that the cancel seam cannot reach the attempt
// (a run executing in another process, or no RunControl wiring at all).
var ErrCancelUnavailable = errors.New("harnessext: cancel seam is not wired for this run")

// StartTurnRequest is one product-initiated turn: a user.message committed
// through the kernel's edge seam (which also wakes the run in the same
// transaction) plus the optional session creation that precedes it.
type StartTurnRequest struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	Text      string
	// RequestID is the idempotency key of the turn (kernel KeyRequest). A
	// repeated start with the same key reuses the committed message.
	RequestID string
	// SessionID may be zero: a fresh session id is generated and returned.
	// Extras are merged into the user.message payload (e.g. sub-agent marks).
	Extras map[string]any
	// TeamStart, when set, commits the parent-side team.started fact after the
	// input lands (jixoai/keel#525). It is nil for every non-team turn.
	TeamStart *TeamStart
}

// StartTurnResult reports where the turn landed.
type StartTurnResult struct {
	TenantID  uuid.UUID `json:"-"`
	SessionID uuid.UUID `json:"sessionId"`
	Seq       int64     `json:"seq"`
	RequestID string    `json:"requestId"`
	Deduped   bool      `json:"deduped"`
}

// TurnStarter starts a turn through the kernel edge seam. This is the one code
// path triggers, sub-agents and the manual fire endpoint share: the durable log
// is the only truth and the kernel's requestId dedupe is the durable
// idempotency key.
// SessionBinder projects a committed user.message's selection onto the session
// binding index (session reference protection). harnessext keeps the seam narrow
// on purpose: it must not depend on the product's selection vocabulary
// (internal/sessionbinding -> internal/modelcfg), because modelcfg's own tests
// import host -> harnessext. The serve layer passes the concrete recorder.
type SessionBinder interface {
	Record(ctx context.Context, tenantID, sessionID uuid.UUID, payload json.RawMessage, seq int64, deduped bool) error
}

type TurnStarter struct {
	Gate  SessionGate
	Edge  kernel.Committer
	Hooks *HookBus
	Log   *slog.Logger
	Now   func() time.Time
	// Bindings projects a committed input's selection onto the session binding
	// index. It is shared by every StartTurn caller — triggers, sub-agent spawn
	// and manual fire — so a child session is never invisible to the registry's
	// delete/archive guard. Nil is a no-op.
	Bindings SessionBinder
	// Writes is the durable archived/frozen guard for an EXISTING session. It
	// is consulted on every StartTurn before the commit, so no product
	// path (bot invoke, team start, trigger, super-agent, sub-agent) can append
	// a turn to a read-only session. Nil keeps a new-session-only deployment
	// working; cmd/keel always wires it.
	Writes SessionWriteGate
	// Prepare is the placement preflight (EnsurePlacement only, separate
	// transaction). It never reserves a Run/slot; kernel Claim is the sole
	// admission point. Nil skips the preflight (deployments without placement).
	Prepare func(ctx context.Context, tenantID, sessionID uuid.UUID) error
}

// NewTurnStarter validates the inputs. Gate and Edge are required.
func NewTurnStarter(gate SessionGate, edge kernel.Committer, hooks *HookBus, log *slog.Logger) *TurnStarter {
	if log == nil {
		log = slog.Default()
	}
	return &TurnStarter{Gate: gate, Edge: edge, Hooks: hooks, Log: log,
		Now: func() time.Time { return time.Now().UTC() }}
}

// StartTurn commits the user.message (edge class, idempotent by requestId).
//
// It is the ONE append seam every product-initiated turn crosses (bot invoke,
// team start, trigger fire, super-agent delivery, sub-agent spawn/fork, and
// the manual routes that call it). The archived/frozen decision is therefore
// taken here: an existing read-only session refuses the append before
// anything is written. A new id is creation, not an append, so it is allowed
// and classified by CreateSession below.
func (s *TurnStarter) StartTurn(ctx context.Context, req StartTurnRequest) (StartTurnResult, error) {
	if s.Gate == nil || s.Edge == nil {
		return StartTurnResult{}, fmt.Errorf("%w: turn starter needs the session gate and the kernel commit seam", ErrCancelUnavailable)
	}
	if req.TenantID == uuid.Nil {
		return StartTurnResult{}, errors.New("harnessext: tenant is required")
	}
	if req.Text == "" {
		return StartTurnResult{}, errors.New("harnessext: turn text is required")
	}
	requestID := req.RequestID
	if requestID == "" {
		requestID = uuid.NewString()
	}
	sessionID := req.SessionID
	if sessionID == uuid.Nil {
		sessionID = uuid.New()
	}
	// The append decision, taken before anything is written: an EXISTING
	// archived or frozen session refuses every product-initiated turn here, so
	// bot invoke, team start, trigger fire, super-agent delivery and sub-agent
	// spawn/fork cannot bypass the lock by choosing a route whose permission key
	// is not session.write. A new id has no state to freeze: creation proceeds.
	if s.Writes != nil {
		state, err := s.Writes.ReadSessionWriteState(ctx, req.TenantID, sessionID)
		if err != nil {
			return StartTurnResult{}, fmt.Errorf("harnessext: read session write state: %w", err)
		}
		if err := sessionstate.Check(state); err != nil && !errors.Is(err, sessionstate.ErrSessionNotFound) {
			return StartTurnResult{}, fmt.Errorf("harnessext: %w", err)
		}
	}
	if err := s.Gate.CreateSession(ctx, req.TenantID, sessionID); err != nil {
		return StartTurnResult{}, fmt.Errorf("harnessext: create session: %w", err)
	}
	if s.Prepare != nil {
		if err := s.Prepare(ctx, req.TenantID, sessionID); err != nil {
			return StartTurnResult{}, err
		}
	}
	payload := map[string]any{"text": req.Text, "requestId": requestID}
	for key, value := range req.Extras {
		payload[key] = value
	}
	if _, present := payload["timestamp"]; !present {
		// Commit metadata for the timeline: the starter's clock (injectable in
		// tests) stamped the turn.
		now := time.Now().UTC()
		if s.Now != nil {
			now = s.Now()
		}
		payload["timestamp"] = now.UnixMilli()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return StartTurnResult{}, fmt.Errorf("harnessext: encode turn: %w", err)
	}
	receipt, err := s.Edge.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: req.TenantID, SessionID: sessionID},
		Kind:       kernel.KindUserMessage,
		RequestID:  requestID,
		Payload:    raw,
		NativeEdge: true,
	})
	if err != nil {
		return StartTurnResult{}, err
	}
	// The committed event is the truth; the projection is what makes a live
	// child session block a Bot/TeamBot delete or archive. StartTurn is the one
	// choke point triggers, sub-agent spawn and manual fire share, so every
	// product-initiated input gets the same treatment as POST /input.
	if s.Bindings != nil {
		if err := s.Bindings.Record(ctx, req.TenantID, sessionID, raw, receipt.Seq, receipt.Deduped); err != nil {
			return StartTurnResult{}, err
		}
	}
	// The parent-side team identity is durable before the client can observe a
	// captain turn (jixoai/keel#525). It is keyed by the turn's requestId, so a
	// replayed start dedupes and a genuinely new start on the same session adds
	// a new fact. System lane: no run exists yet and no fence applies.
	if req.TeamStart != nil {
		if err := s.commitTeamStarted(ctx, req.TenantID, sessionID, requestID, *req.TeamStart); err != nil {
			return StartTurnResult{}, err
		}
	}
	// No turn.started here: committing the input is a *submission*, not a start.
	// The attempt-level emitter (TurnTelemetry, wrapping the runner's span) is the
	// single source of the turn lifecycle, and it is the only one that can carry
	// the run identity the hook contract requires. Emitting here too would fire
	// turn.started twice per turn (and with an empty RunID).
	return StartTurnResult{
		TenantID:  req.TenantID,
		SessionID: sessionID,
		Seq:       receipt.Seq,
		RequestID: requestID,
		Deduped:   receipt.Deduped,
	}, nil
}

// commitTeamStarted writes the parent-side team.started fact. The mission is
// reduced to a digest; the team hash/revision identify the roster content the
// session started under.
func (s *TurnStarter) commitTeamStarted(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, team TeamStart) error {
	payload := map[string]any{
		"teamId":           team.TeamID,
		"teamRevision":     team.TeamRevision,
		"teamHash":         team.TeamHash,
		"captainSessionId": sessionID.String(),
		"captainBotId":     team.CaptainBotID,
		"at":               time.Now().UTC().UnixMilli(),
	}
	if team.Mission != "" {
		sum := sha256.Sum256([]byte(team.Mission))
		payload["missionSha256"] = hex.EncodeToString(sum[:])
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("harnessext: encode team.started: %w", err)
	}
	_, err = s.Edge.Commit(ctx, kernel.CommitRequest{
		Scope:        kernel.Scope{TenantID: tenantID, SessionID: sessionID},
		Kind:         kernel.KindTeamStarted,
		System:       true,
		TeamStartKey: requestID,
		Payload:      raw,
	})
	if err != nil {
		return fmt.Errorf("harnessext: commit team.started: %w", err)
	}
	return nil
}

// --- run control ---------------------------------------------------------

// CancelResult is the idempotent answer of a cancel request.
type CancelResult struct {
	// Status is one of: cancelled (a local attempt was stopped), cancelling
	// (cancel signalled, settlement still in flight), settled (no active
	// attempt: the durable run already reached a terminal state), idle (nothing
	// is running), not_wired (the attempt is not reachable from this process).
	Status    string `json:"status"`
	RunStatus string `json:"runStatus,omitempty"`
	// Cancelled is true only when the run will not execute: a local attempt was
	// stopped or a queued row was durably cancelled. An already-terminal run is
	// settled, not cancelled.
	Cancelled bool   `json:"cancelled"`
	Detail    string `json:"detail,omitempty"`
	// Subtree lists are filled by CancelSubtree: one entry per descendant that
	// was actually stopped, already terminal, or could not be stopped.
	CancelledIDs []string `json:"cancelledIds,omitempty"`
	SettledIDs   []string `json:"settledIds,omitempty"`
	FailedIDs    []string `json:"failedIds,omitempty"`
	// Failures carries the reason for each id in FailedIDs.
	Failures map[string]string `json:"failures,omitempty"`
}

// RunCanceller durably stops a run that has not started executing (queued or
// pending). The store implements it: the row becomes failed, so no worker will
// claim it. It reports (cancelled, finalStatus, err); cancelled=false with a
// terminal finalStatus means the run settled concurrently.
type RunCanceller interface {
	CancelQueuedRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, string, error)
}

// LocalAttemptStopper is the stop API's exact local-attempt seam. The HTTP
// stop route uses it after BeginStop: only an attempt registered by this
// process is cancelled/waited; a remote target answers 202 without waiting.
type LocalAttemptStopper interface {
	// CancelAttempt signals the local attempt matching the durable
	// (tenant, session, run, attempt) identity. found=false means this process
	// does not own it.
	CancelAttempt(tenantID, sessionID, runID, attemptID uuid.UUID) bool
	// WaitAttempt waits for that local attempt to settle or ctx to end. It
	// returns true only when the attempt settled.
	WaitAttempt(ctx context.Context, tenantID, sessionID, runID, attemptID uuid.UUID) bool
}

type attemptRunKey struct {
	tenantID  uuid.UUID
	sessionID uuid.UUID
	runID     uuid.UUID
	attemptID uuid.UUID
}

type localRun struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
	// outcome is the final outcome the worker reported; written before done is
	// closed, read only after <-done (the close is the happens-before edge).
	outcome   string
	scope     kernel.Scope
	runID     string
	attemptID string
	key       attemptRunKey
	hasKey    bool
}

type overlayEntry struct {
	status string
	at     time.Time
}

const (
	maxOverlayEntries = 2048
	cancelWait        = 5 * time.Second
)

// RunControl is the in-process cancellation seam.
//
// The kernel has no "cancel" lease verb: a run is stopped by the context that
// executes it. Whoever executes a run calls BeginRun, which returns a context
// Cancel will cancel and a finish func to call when the attempt settles. The
// HTTP cancel endpoint therefore answers truthfully:
//
//   - local attempt: cancel it and wait (bounded) for settlement;
//   - durable terminal run: settled (idempotent no-op);
//   - queued/pending run: idle (there is no active attempt to stop);
//   - running elsewhere: 501 (ErrCancelUnavailable) — never a fake success.
//
// The orchestrator's worker integration is one line in its claim loop
// (ctx, finish := runControl.BeginRun(ctx, lease.Scope, runID)); the seam stays
// opt-in so the product layer never guesses.
type RunControl struct {
	Runs RunStatusReader
	Log  *slog.Logger
	Now  func() time.Time
	// Canceller durably stops a queued/pending run. Nil keeps the pre-existing
	// "idle" answer for a run with no active attempt (a deployment that cannot
	// cancel queued work must say so instead of pretending).
	Canceller RunCanceller

	mu            sync.Mutex
	local         map[kernel.Scope]*localRun
	localAttempts map[attemptRunKey]*localRun
	overlay       map[kernel.Scope]overlayEntry
	order         []kernel.Scope
}

// NewRunControl builds the seam. Runs may be nil (the cancel endpoint then
// answers 501 for everything except local runs).
func NewRunControl(runs RunStatusReader, log *slog.Logger) *RunControl {
	return NewRunControlWithCanceller(runs, nil, log)
}

// NewRunControlWithCanceller builds the seam with a durable queued-run
// canceller. The store's CancelQueuedRun is the production implementation.
func NewRunControlWithCanceller(runs RunStatusReader, canceller RunCanceller, log *slog.Logger) *RunControl {
	if log == nil {
		log = slog.Default()
	}
	return &RunControl{
		Runs:          runs,
		Log:           log,
		Now:           func() time.Time { return time.Now().UTC() },
		Canceller:     canceller,
		local:         make(map[kernel.Scope]*localRun),
		localAttempts: make(map[attemptRunKey]*localRun),
		overlay:       make(map[kernel.Scope]overlayEntry),
	}
}

// BeginRun registers a locally executing run. The returned context is cancelled
// by Cancel; finish must be called exactly once when the attempt settles (it is
// idempotent and reports the final outcome).
func (c *RunControl) BeginRun(parent context.Context, scope kernel.Scope, runID string) (context.Context, func(outcome string)) {
	return c.beginLocalRun(parent, scope, runID, "")
}

// BeginAttemptRun registers the durable Run/Attempt identity a worker claimed.
// Stop uses this key so it can cancel exactly the target attempt and never a
// newer Run in the same session. runID is the immutable Run identity (the
// approval/agent tools attribute to it); attemptID is the run_attempts row.
func (c *RunControl) BeginAttemptRun(parent context.Context, scope kernel.Scope, runID, attemptID string) (context.Context, func(outcome string)) {
	return c.beginLocalRun(parent, scope, runID, attemptID)
}

func (c *RunControl) beginLocalRun(parent context.Context, scope kernel.Scope, runID, attemptID string) (context.Context, func(outcome string)) {
	// The run scope travels with the run context, so a model tool executing
	// inside this attempt can attribute its work (agent.spawn, approvals)
	// without extra worker plumbing.
	ctx, cancel := context.WithCancel(WithRunScope(parent, RunScope{
		TenantID: scope.TenantID, SessionID: scope.SessionID,
		RunID: runID, AttemptID: attemptID,
	}))
	entry := &localRun{
		cancel: cancel, done: make(chan struct{}), scope: scope,
		runID: runID, attemptID: attemptID,
	}
	var key attemptRunKey
	hasKey := false
	if attemptID != "" {
		if parsed, err := uuid.Parse(attemptID); err == nil && parsed != uuid.Nil {
			key = attemptRunKey{tenantID: scope.TenantID, sessionID: scope.SessionID,
				runID: parsedRunID(runID), attemptID: parsed}
			hasKey = true
		}
	}
	entry.key, entry.hasKey = key, hasKey
	var previous *localRun
	c.mu.Lock()
	previous = c.local[scope]
	if previous != nil {
		// A newer attempt replaced an old registration (should not happen with
		// the lease fence, but never leak the old one). Delete its exact-attempt
		// key here; close its waiters after unlocking so a concurrent finish
		// cannot deadlock on c.mu inside its own Once.
		if previous.hasKey && c.localAttempts[previous.key] == previous {
			delete(c.localAttempts, previous.key)
		}
	}
	c.local[scope] = entry
	if hasKey {
		c.localAttempts[key] = entry
	}
	delete(c.overlay, scope)
	c.mu.Unlock()
	if previous != nil {
		previous.once.Do(func() { close(previous.done) })
	}

	finish := func(outcome string) {
		entry.once.Do(func() {
			entry.outcome = outcome
			c.mu.Lock()
			if c.local[scope] == entry {
				delete(c.local, scope)
			}
			if hasKey && c.localAttempts[key] == entry {
				delete(c.localAttempts, key)
			}
			// Only the product-specific state is overlaid: a durable done/failed
			// must not be masked by a stale overlay while the run is re-queued.
			if outcome == "cancelled" {
				c.setOverlayLocked(scope, outcome)
			}
			c.mu.Unlock()
			close(entry.done)
		})
	}
	return ctx, finish
}

// parsedRunID parses an optional run id; an invalid/empty value is uuid.Nil.
func parsedRunID(raw string) uuid.UUID {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil
	}
	return parsed
}

// CancelAttempt signals the exact local attempt registered by BeginAttemptRun.
// found=false means the attempt is remote (or already settled), so the caller
// must not wait on it.
func (c *RunControl) CancelAttempt(tenantID, sessionID, runID, attemptID uuid.UUID) bool {
	if attemptID == uuid.Nil || runID == uuid.Nil {
		return false
	}
	key := attemptRunKey{tenantID: tenantID, sessionID: sessionID, runID: runID, attemptID: attemptID}
	c.mu.Lock()
	entry := c.localAttempts[key]
	c.mu.Unlock()
	if entry == nil {
		return false
	}
	entry.cancel()
	return true
}

// WaitAttempt waits for an exact local attempt to settle (or ctx to end).
// true means the local registration closed; false means it was remote or
// already gone when the waiter registered. The caller re-reads durable status
// either way.
func (c *RunControl) WaitAttempt(ctx context.Context, tenantID, sessionID, runID, attemptID uuid.UUID) bool {
	if attemptID == uuid.Nil || runID == uuid.Nil {
		return false
	}
	key := attemptRunKey{tenantID: tenantID, sessionID: sessionID, runID: runID, attemptID: attemptID}
	c.mu.Lock()
	entry := c.localAttempts[key]
	c.mu.Unlock()
	if entry == nil {
		return false
	}
	select {
	case <-entry.done:
		return true
	case <-ctx.Done():
		return false
	}
}

// Cancel stops the local attempt if this process owns it, otherwise reports the
// durable run state.
func (c *RunControl) Cancel(ctx context.Context, scope kernel.Scope) (CancelResult, error) {
	return c.CancelWithReason(ctx, scope, "cancelled")
}

// CancelWithReason is Cancel with the durable queued-run reason. A local
// attempt is still stopped by its context; the reason is the audit/run-row
// explanation for a queued row.
func (c *RunControl) CancelWithReason(ctx context.Context, scope kernel.Scope, reason string) (CancelResult, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "cancelled"
	}
	c.mu.Lock()
	entry := c.local[scope]
	c.mu.Unlock()
	if entry != nil {
		entry.cancel()
		timer := time.NewTimer(cancelWait)
		defer timer.Stop()
		select {
		case <-entry.done:
			// The attempt settled. Report what actually happened: a cancel that
			// raced a clean finish must not claim it stopped the run.
			if outcome := entry.outcome; outcome == "done" || outcome == "failed" {
				return CancelResult{Status: "settled", RunStatus: outcome, Cancelled: false,
					Detail: "the attempt settled before the cancel landed"}, nil
			}
			c.mu.Lock()
			c.setOverlayLocked(scope, "cancelled")
			c.mu.Unlock()
			return CancelResult{Status: "cancelled", RunStatus: "cancelled", Cancelled: true,
				Detail: "the in-process attempt was cancelled; committed events are kept"}, nil
		case <-ctx.Done():
			return CancelResult{Status: "cancelling", Cancelled: true,
				Detail: "cancel signalled; settlement is still in flight"}, nil
		case <-timer.C:
			return CancelResult{Status: "cancelling", Cancelled: true,
				Detail: "cancel signalled; the attempt has not settled yet"}, nil
		}
	}
	// A cancel this process already performed is an idempotent success even
	// after the attempt settled (the kernel policy would report "failed").
	if status, ok := c.Status(scope); ok && status == "cancelled" {
		return CancelResult{Status: "cancelled", RunStatus: "cancelled", Cancelled: true,
			Detail: "the run was already cancelled; committed events are kept"}, nil
	}
	if c.Runs == nil {
		return CancelResult{Status: "not_wired"}, ErrCancelUnavailable
	}
	state, err := c.Runs.RunState(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		if errors.Is(err, ErrNoRun) {
			return CancelResult{Status: "idle", Detail: "no run has been started for this session"}, nil
		}
		return CancelResult{}, err
	}
	switch state.Status {
	case "done", "failed", "cancelled", "canceled":
		return CancelResult{Status: "settled", RunStatus: state.Status, Cancelled: false,
			Detail: "the run already reached a terminal state"}, nil
	case "queued", "pending":
		// A queued run has no in-process attempt to interrupt, but it can still
		// be durably stopped. Without the canceller the honest answer stays
		// "idle" (the queued input will run when a worker claims it).
		if c.Canceller != nil {
			cancelled, finalStatus, err := c.Canceller.CancelQueuedRun(ctx, scope.TenantID, scope.SessionID, reason)
			if err != nil {
				return CancelResult{}, err
			}
			if cancelled {
				c.mu.Lock()
				c.setOverlayLocked(scope, "cancelled")
				c.mu.Unlock()
				return CancelResult{Status: "cancelled", RunStatus: finalStatus, Cancelled: true,
					Detail: "the queued run was durably cancelled; committed events are kept"}, nil
			}
			switch finalStatus {
			case "done", "failed", "cancelled", "canceled":
				return CancelResult{Status: "settled", RunStatus: finalStatus, Cancelled: false,
					Detail: "the run settled before the cancel landed"}, nil
			}
		}
		return CancelResult{Status: "idle", RunStatus: state.Status,
			Detail: "the run is queued but has no active attempt to stop; the queued input will run when a worker claims it"}, nil
	case "running":
		return CancelResult{Status: "not_wired", RunStatus: "running"}, ErrCancelUnavailable
	default:
		return CancelResult{Status: "idle", RunStatus: state.Status}, nil
	}
}

// Status reports the product-layer override of the durable run status (a run
// this process cancelled settles as failed in the kernel's policy table; the
// product snapshot remembers the cancellation).
func (c *RunControl) Status(scope kernel.Scope) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	overlay, ok := c.overlay[scope]
	return overlay.status, ok
}

func (c *RunControl) setOverlayLocked(scope kernel.Scope, status string) {
	if _, exists := c.overlay[scope]; !exists {
		c.order = append(c.order, scope)
	}
	c.overlay[scope] = overlayEntry{status: status, at: c.Now()}
	if len(c.order) > maxOverlayEntries {
		drop := len(c.order) - maxOverlayEntries
		for _, old := range c.order[:drop] {
			delete(c.overlay, old)
		}
		c.order = append([]kernel.Scope(nil), c.order[drop:]...)
	}
}

// --- partials ------------------------------------------------------------

// Partial is one token-level frame. It is a transport fact only: it is never
// stored in the event log, never replayed from it and never carries an SSE id,
// so it cannot move a client's Last-Event-ID cursor. (The hub may re-send its
// current text as an id-less replacement frame to a new subscriber, which is a
// preview snapshot, not an event replay.)
//
// MCP progress frames reuse the same channel (type "mcp.progress"): the
// advisory fields below are only set for those frames, MessageID is the
// toolCallId they belong to, and they are still never durable.
type Partial struct {
	Type      string    `json:"type"`
	MessageID string    `json:"messageId,omitempty"`
	Delta     string    `json:"delta,omitempty"`
	Seq       int64     `json:"seq,omitempty"`
	At        time.Time `json:"at"`
	// Replace marks a Delta that is the whole current text rather than a
	// suffix: a provider may rewrite a partial instead of extending it
	// (publishDelta's non-prefix branch), and a resume snapshot carries the
	// whole text too. A consumer appends every other Delta and replaces its
	// accumulation when this flag is set.
	Replace bool `json:"replace,omitempty"`
	// Progress and Total are the MCP notifications/progress counters (P4.5).
	Progress *float64 `json:"progress,omitempty"`
	Total    *float64 `json:"total,omitempty"`
	Message  string   `json:"message,omitempty"`
}

// PartialHub is the in-process broadcast bus of partial frames. Subscribers get
// a bounded channel; a slow subscriber drops frames instead of blocking the
// producer (partials are advisory by contract).
//
// The hub also keeps the session's latest assistant text. A subscriber that
// joins mid-run (a reconnect) receives that text as its first frame with
// Replace set, so an in-flight preview resumes instead of silently gluing the
// next suffix onto a stale prefix. The cache is cleared when the run's model
// stream ends, so a later subscription never sees a finished turn as a
// preview.
//
// "Active with empty text" and "no active text" are different states: an empty
// text is what a provider's rewrite-to-nothing publishes, and a reconnect must
// receive that empty replacement too, or a client that still shows the earlier
// draft would keep painting it. The map therefore holds the active text even
// when it is "", and presence in the map is the signal.
type PartialHub struct {
	mu   sync.Mutex
	subs map[string]map[*partialSub]struct{}
	// latest is the session's current assistant text, updated under the same
	// lock a Publish delivers under: the snapshot and the channel therefore
	// partition the stream exactly (a frame is in one or the other, never both
	// and never neither). A present entry with "" is an active empty text.
	latest map[string]snapshot
	// epoch advances whenever the session's snapshot state changes (an
	// assistant frame is published, the text is committed or cleared). A
	// resuming subscriber passes the epoch it observed before writing its
	// committed backlog; the snapshot is served only if the epoch is unchanged,
	// so a step that started (or ended) during the backlog's write is never
	// seeded from text the client has not seen the boundary for.
	//
	// Values come from a process-wide monotonic counter, never from a per-key
	// increment: this map's entries are deleted with the session's partial
	// state, and a stale reader that sampled a deleted value must see "no
	// generation" (0) instead of matching a re-created entry that restarted at
	// the same small number.
	epoch     map[string]uint64
	nextEpoch atomic.Uint64
	// released marks session ids whose partial state was released (session
	// archive/delete). A cancelled producer can still publish for a moment
	// while it drains; those frames must not re-create the snapshot and its
	// generation for an archived id. The map is bounded (oldest evicted) and a
	// legitimate new stream for the id clears the entry (BeginStream).
	released      map[string]struct{}
	releasedOrder []string

	published atomic.Int64
	dropped   atomic.Int64
	now       func() time.Time
}

// maxReleasedSessions bounds the released tombstones. It only has to cover the
// set of archives whose producers may still be draining; a bound this size is
// far above any such window and keeps the map from growing per archived id.
const maxReleasedSessions = 256

// snapshot is the resume state of one session: the assistant text and the
// committed boundary it belongs to.
type snapshot struct {
	text string
	// committed is the seq of the assistant.message event that committed this
	// text; 0 while the message is still streaming. Only committed text is
	// served as a resume replacement: a live text has an end boundary the
	// client's cursor does not cover yet, and the boundary event carries the
	// same body, so seeding it early either drops the boundary's tail or
	// double-applies the text.
	committed int64
}

type partialSub struct {
	ch chan Partial
	// closed is set under the hub lock before the channel is closed, so a
	// concurrent Publish (also under the lock) never sends on a closed channel
	// and removeSubscriber never closes it twice.
	closed bool
}

// closeLocked closes the subscriber channel exactly once. The caller holds the
// hub lock, which is also what Publish delivers under.
func (s *partialSub) closeLocked() {
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
}

const partialBuffer = 16

// NewPartialHub builds an empty hub.
func NewPartialHub() *PartialHub {
	return &PartialHub{subs: make(map[string]map[*partialSub]struct{}),
		latest:   make(map[string]snapshot),
		epoch:    make(map[string]uint64),
		released: make(map[string]struct{}),
		now:      func() time.Time { return time.Now().UTC() }}
}

func partialKey(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + ":" + sessionID.String()
}

// Publish broadcasts one partial to the session's subscribers and updates the
// resume snapshot. The snapshot only follows assistant text: thinking and MCP
// progress frames must not become a reconnecting client's preview.
func (h *PartialHub) Publish(tenantID, sessionID uuid.UUID, partial Partial) bool {
	if partial.At.IsZero() {
		partial.At = h.now()
	}
	h.published.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	key := partialKey(tenantID, sessionID)
	if _, released := h.released[key]; released {
		// The session was archived and the cancelled producer is still
		// draining: this frame must not resurrect the released state.
		return false
	}
	if partial.Type == PartialAssistantDelta {
		h.trackLocked(key, partial)
		h.tickLocked(key)
	}
	subs := h.subs[key]
	delivered := false
	for sub := range subs {
		if sub.closed {
			continue
		}
		select {
		case sub.ch <- partial:
			delivered = true
		default:
			h.dropped.Add(1)
		}
	}
	return delivered
}

// PartialAssistantDelta is the Partial.Type of the answer-text channel. It is
// the only kind the resume snapshot follows.
const PartialAssistantDelta = "assistant.delta"

// trackLocked applies one assistant frame to the session's snapshot.
func (h *PartialHub) trackLocked(key string, partial Partial) {
	snap := h.latest[key]
	if snap.committed != 0 {
		// The previous message was committed: its body is in the event log and
		// the next suffix belongs to a new message. Resetting here keeps a
		// committed answer from being glued onto the next step's first delta.
		snap = snapshot{}
	}
	switch {
	case partial.Replace:
		// A replace is authoritative even when it is empty: it records an
		// active empty text (the provider withdrew its draft), which a resume
		// must reproduce so the client's draft is cleared.
		snap.text = partial.Delta
	case snap.text != "":
		snap.text += partial.Delta
	default:
		snap.text = partial.Delta
	}
	h.latest[key] = snap
}

// tickLocked advances the session's snapshot generation.
func (h *PartialHub) tickLocked(key string) {
	h.epoch[key] = h.nextEpoch.Add(1)
}

// Snapshot returns the session's current assistant text and whether one is
// active. An active text may be empty (a rewrite to nothing): the caller must
// still deliver it as a replacement.
func (h *PartialHub) Snapshot(tenantID, sessionID uuid.UUID) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	snap, ok := h.latest[partialKey(tenantID, sessionID)]
	return snap.text, ok
}

// CommitMessage binds the session's live assistant text to the assistant.message
// boundary that just committed it, but only when the snapshot still IS that
// message: the current text must equal the committed body. The loop's event
// stream is buffered, so a commit callback can arrive after the producer has
// already started the next message's draft; binding by session+seq alone would
// label that draft as committed and pair its text with the old boundary. A
// mismatch is ignored — the snapshot gets the safe empty replacement and the
// committed event remains the truth for clients. A text that is already gone
// (the model stream's end cleared it first) is not re-created either.
func (h *PartialHub) CommitMessage(tenantID, sessionID uuid.UUID, seq int64, text string) {
	if seq <= 0 {
		return
	}
	h.mu.Lock()
	key := partialKey(tenantID, sessionID)
	if snap, ok := h.latest[key]; ok && snap.committed == 0 && snap.text == text {
		snap.committed = seq
		h.latest[key] = snap
		h.tickLocked(key)
	}
	h.mu.Unlock()
}

// ClearSnapshot drops the session's resume snapshot. The model stream's end
// calls it: a finished turn is not a live preview, and a reconnect after it
// must not paint the old text as one. The generation entry is removed with the
// text: the pair is the session's whole partial state, so keeping the counter
// alive per session would be the leak this path exists to prevent. A stale
// reader that sampled the old value then sees 0 ("no generation"), which never
// matches a live entry.
func (h *PartialHub) ClearSnapshot(tenantID, sessionID uuid.UUID) {
	h.mu.Lock()
	key := partialKey(tenantID, sessionID)
	delete(h.latest, key)
	delete(h.epoch, key)
	h.mu.Unlock()
}

// ReleaseSession drops every bit of a session's partial state: the live text,
// the generation entry and the subscriber registry. The session teardown path
// (archive/delete) calls it, so a long-lived hub does not accumulate one entry
// per session ever seen.
//
// Every subscriber channel is closed under the hub lock, so a pump reading the
// channel observes the end and exits; the released tombstone then drops any
// frame a cancelled producer still manages to publish until a legitimate new
// stream for the id starts (BeginStream).
func (h *PartialHub) ReleaseSession(tenantID, sessionID uuid.UUID) {
	h.mu.Lock()
	key := partialKey(tenantID, sessionID)
	delete(h.latest, key)
	delete(h.epoch, key)
	for sub := range h.subs[key] {
		sub.closeLocked()
	}
	delete(h.subs, key)
	h.markReleasedLocked(key)
	h.mu.Unlock()
}

// markReleasedLocked records the tombstone, evicting the oldest when the bound
// is reached. The caller holds the hub lock.
func (h *PartialHub) markReleasedLocked(key string) {
	if _, exists := h.released[key]; exists {
		return
	}
	if len(h.releasedOrder) >= maxReleasedSessions {
		oldest := h.releasedOrder[0]
		copy(h.releasedOrder, h.releasedOrder[1:])
		h.releasedOrder = h.releasedOrder[:len(h.releasedOrder)-1]
		delete(h.released, oldest)
	}
	h.released[key] = struct{}{}
	h.releasedOrder = append(h.releasedOrder, key)
}

// BeginStream clears a released tombstone: a new model stream is a legitimate
// new producer for the session id, so its frames may build snapshot state
// again. StreamTee calls it once per provider request, before forwarding.
func (h *PartialHub) BeginStream(tenantID, sessionID uuid.UUID) {
	h.mu.Lock()
	delete(h.released, partialKey(tenantID, sessionID))
	h.mu.Unlock()
}

// CancelSessionFunc is the product cancel seam (RunControl.Cancel).
type CancelSessionFunc func(ctx context.Context, tenantID, sessionID uuid.UUID) (CancelResult, error)

// ArchiveSessionState is the DELETE /v1/sessions/{id} teardown sequence: the
// active run is stopped first (best effort — a failure is logged and the
// archive still proceeds), then the row is archived and the session's partial
// state released. Cancelling first is what keeps a live producer from
// outliving the released state; a frame that still lands afterwards is dropped
// by the released tombstone (ReleaseSession).
func ArchiveSessionState(ctx context.Context, log *slog.Logger, cancel CancelSessionFunc, archive func(context.Context, uuid.UUID, uuid.UUID) (bool, error), hub *PartialHub, tenantID, sessionID uuid.UUID) (bool, error) {
	if cancel != nil {
		if _, err := cancel(ctx, tenantID, sessionID); err != nil && log != nil {
			log.Warn("archive session: cancel active run", "tenant_id", tenantID, "session_id", sessionID, "err", err)
		}
	}
	found, err := archive(ctx, tenantID, sessionID)
	if err != nil {
		return found, err
	}
	if found && hub != nil {
		hub.ReleaseSession(tenantID, sessionID)
	}
	return found, nil
}

// SubscribeResume is Subscribe plus the session's snapshot as the channel's
// first frame (Replace set). Registration and snapshot happen under one lock:
// a frame published before the subscription is in the snapshot, one published
// after is on the channel, so a reconnecting consumer loses nothing and
// duplicates nothing.
//
// A session with no assistant text yet gets only the channel.
func (h *PartialHub) SubscribeResume(tenantID, sessionID uuid.UUID) (<-chan Partial, func()) {
	return h.subscribe(tenantID, sessionID, true)
}

// SubscribeResumeIf is SubscribeResume gated on the source generation only. It
// is the epoch-only path for a caller with no committed watermark; the SSE
// resume uses SubscribeResumeAt, which also binds the text to its committed
// boundary.
func (h *PartialHub) SubscribeResumeIf(tenantID, sessionID uuid.UUID, epoch uint64) (<-chan Partial, func()) {
	return h.subscribeEpoch(tenantID, sessionID, epoch)
}

// SubscribeResumeAt is SubscribeResume gated on the complete resume pair the
// SSE handler fixed before writing its committed backlog: the process
// generation and the committed watermark.
//
// A text replacement is served only when the generation is still the sampled
// one AND the text has been committed at a seq at or below the watermark. A
// live (uncommitted) text, or one whose boundary is newer than the watermark,
// is delivered as an empty replacement instead: the client clears its stale
// draft and the boundary event replays the body. This is the pairing contract:
// no replacement partial snapshot may carry text unless every boundary event it
// was built on is already committed through the client's watermark.
func (h *PartialHub) SubscribeResumeAt(tenantID, sessionID uuid.UUID, watermark int64, epoch uint64) (<-chan Partial, func()) {
	return h.subscribeAt(tenantID, sessionID, watermark, epoch)
}

// Epoch returns the session's snapshot generation. It advances on every
// assistant frame that changes the resume text and on every committed message
// boundary (CommitMessage), so a watermark sampled with the generation can
// never be paired with a snapshot that a later boundary already superseded.
func (h *PartialHub) Epoch(tenantID, sessionID uuid.UUID) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.epoch[partialKey(tenantID, sessionID)]
}

// Subscribe returns the session's partial channel and a cancel function.
func (h *PartialHub) Subscribe(tenantID, sessionID uuid.UUID) (<-chan Partial, func()) {
	return h.subscribe(tenantID, sessionID, false)
}

// removeSubscriber unregisters one subscriber and drops the session's map when
// it empties.
func (h *PartialHub) removeSubscriber(key string, sub *partialSub) {
	h.mu.Lock()
	if set := h.subs[key]; set != nil {
		delete(set, sub)
		if len(set) == 0 {
			delete(h.subs, key)
		}
	}
	// The source owns the channel's lifetime (PartialSource contract): closing
	// it here lets a pump that is not the reason for the cancel observe the
	// end and exit. closeLocked is idempotent under the same lock.
	sub.closeLocked()
	h.mu.Unlock()
}

func (h *PartialHub) subscribe(tenantID, sessionID uuid.UUID, resume bool) (<-chan Partial, func()) {
	sub := &partialSub{ch: make(chan Partial, partialBuffer)}
	key := partialKey(tenantID, sessionID)
	h.mu.Lock()
	if h.subs[key] == nil {
		h.subs[key] = make(map[*partialSub]struct{})
	}
	h.subs[key][sub] = struct{}{}
	if resume {
		// A present entry is an active text, even when it is "": an empty
		// rewrite must reach the reconnecting client as an empty replacement,
		// or its earlier draft survives the reconnect and the next suffix
		// appends to it.
		if snap, ok := h.latest[key]; ok {
			// Delivered into the subscriber's bounded channel while still
			// holding the lock: no Publish can interleave between the
			// registration and this frame, so the snapshot is always the
			// channel's first entry.
			sub.ch <- Partial{Type: PartialAssistantDelta, Delta: snap.text, Replace: true, At: h.now()}
		}
	}
	h.mu.Unlock()
	return sub.ch, func() { h.removeSubscriber(key, sub) }
}

// subscribeEpoch is subscribe with the snapshot gated on the generation read
// with the watermark: the snapshot is only served while the epoch is
// unchanged, so a frame published after the read cannot seed it.
func (h *PartialHub) subscribeEpoch(tenantID, sessionID uuid.UUID, epoch uint64) (<-chan Partial, func()) {
	sub := &partialSub{ch: make(chan Partial, partialBuffer)}
	key := partialKey(tenantID, sessionID)
	h.mu.Lock()
	if h.subs[key] == nil {
		h.subs[key] = make(map[*partialSub]struct{})
	}
	h.subs[key][sub] = struct{}{}
	if snap, ok := h.latest[key]; ok && h.epoch[key] == epoch {
		// Delivered into the subscriber's bounded channel while still
		// holding the lock: no Publish can interleave between the
		// registration and this frame, so the snapshot is always the
		// channel's first entry.
		sub.ch <- Partial{Type: PartialAssistantDelta, Delta: snap.text, Replace: true, At: h.now()}
	}
	h.mu.Unlock()
	return sub.ch, func() { h.removeSubscriber(key, sub) }
}

// subscribeAt is subscribe with the snapshot gated on both the generation and
// the committed watermark (see SubscribeResumeAt).
func (h *PartialHub) subscribeAt(tenantID, sessionID uuid.UUID, watermark int64, epoch uint64) (<-chan Partial, func()) {
	sub := &partialSub{ch: make(chan Partial, partialBuffer)}
	key := partialKey(tenantID, sessionID)
	h.mu.Lock()
	if h.subs[key] == nil {
		h.subs[key] = make(map[*partialSub]struct{})
	}
	h.subs[key][sub] = struct{}{}
	if snap, ok := h.latest[key]; ok && h.epoch[key] == epoch {
		frame := Partial{Type: PartialAssistantDelta, Replace: true, At: h.now()}
		// Text is served only when the message it belongs to is committed at
		// or below the watermark: every boundary event the snapshot was built
		// on is then already through the client's cursor. An uncommitted draft
		// (or one whose boundary is newer than the watermark) is answered with
		// an id-less empty replacement instead, so the client clears its stale
		// draft and lets the boundary event replay the body.
		if snap.committed != 0 && snap.committed <= watermark {
			frame.Delta = snap.text
		}
		sub.ch <- frame
	}
	h.mu.Unlock()
	return sub.ch, func() { h.removeSubscriber(key, sub) }
}

// Stats reports published/dropped frame counters and the subscriber count.
func (h *PartialHub) Stats() (published, dropped int64, subscribers int) {
	h.mu.Lock()
	subs := 0
	for _, set := range h.subs {
		subs += len(set)
	}
	h.mu.Unlock()
	return h.published.Load(), h.dropped.Load(), subs
}

// sessionEntries reports how many sessions still hold partial state (a resume
// text and/or a generation entry). It is the teardown probe the tests use;
// production code never inspects it.
func (h *PartialHub) sessionEntries() (texts, generations int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.latest), len(h.epoch)
}

// PartialMCPProgress is the Partial.Type of a server progress frame. It is a
// transient channel kind, not an event-ledger kind: nothing about it is stored
// or replayed (spec mcp-events「账本零新增 kind」).
const PartialMCPProgress = "mcp.progress"

// PublishMCPProgress broadcasts one MCP notifications/progress frame for a tool
// call. Progress is advisory: a slow subscriber drops it, a dropped frame has
// no effect on the call, and an unknown session simply receives nothing.
func (h *PartialHub) PublishMCPProgress(tenantID, sessionID uuid.UUID, toolCallID string, progress mcp.ProgressNotification) bool {
	if h == nil || toolCallID == "" {
		return false
	}
	frame := Partial{
		Type:      PartialMCPProgress,
		MessageID: toolCallID,
		Progress:  &progress.Progress,
		Total:     progress.Total,
		// The message is server-controlled text on a transient channel: it is
		// bounded and stripped of control characters like every other frame
		// field (P2-c).
		Message: boundedProgressMessage(progress.Message, 256),
	}
	return h.Publish(tenantID, sessionID, frame)
}

// boundedProgressMessage removes control characters and cuts at a rune boundary
// with an ellipsis. It mirrors the registry's bounded detail rule so a server
// cannot grow the transient frame without limit.
func boundedProgressMessage(value string, max int) string {
	var builder strings.Builder
	count := 0
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == '\u2028' || r == '\u2029' {
			continue
		}
		size := len(string(r))
		if count+size > max {
			builder.WriteString("…")
			break
		}
		builder.WriteRune(r)
		count += size
	}
	return builder.String()
}
