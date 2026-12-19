// Desk CU event supervisor (change keel-cu-ownerbot-team, task 4.4).
//
// It consumes the Desk event stream and, on user_takeover/stop (or a
// gap/event_overrun that makes the stream untrustworthy), installs a
// tenant-scoped pause/latch first (so a racing call cannot start), then durably
// cancels the CU-lineage non-terminal scopes through RunControl/CancelSubtree.
// The pause is released only when every scope is confirmed terminal by a
// successful cancel or a re-read of non-terminal rows; failed/cancelling scopes
// keep the pause and are retried with backoff.
//
// The run's context cancellation reaches the sidecar call, kills the CU CLI
// child, and therefore closes the Desk HTTP request — Desk's implicit-cancel
// path releases input ownership.
//
// It never retries a stopped action and never plans further: the cancelled run
// ends, and every later act.* call in a latched session/run is refused by
// CUStopController before the sidecar is contacted. observe.*/meta.* remain
// usable, and a genuinely new run/task rotates the latch.

package harnessext

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/kernel"
)

// DeskEventSource is the stream seam (EventStreamClient in production).
type DeskEventSource interface {
	Run(ctx context.Context, lastEventID string, onEvent func(deskcu.Event)) error
}

// SubtreeCanceller is the per-session stop seam. *SubagentRunner implements it:
// CancelSubtree stops the root run and every descendant, which covers active
// Team member calls and queued runs.
type SubtreeCanceller interface {
	CancelSubtree(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (CancelResult, error)
}

// AttemptSubtreeCanceller is the optional exact-attempt variant. When a sweep
// target carries a local run ID, the supervisor uses it so a newer same-session
// attempt is never cancelled.
type AttemptSubtreeCanceller interface {
	CancelSubtreeAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, runID, reason string) (CancelResult, error)
}

// SessionLineage resolves a session's durable parent link. The stop sweep uses
// it to restrict a tenant-wide durable snapshot to CU lineage: a Captain/Team
// root is included when only a member actually called computer_use, while an
// unrelated same-tenant task is not cancelled.
type SessionLineage interface {
	ParentSession(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error)
}

// CUCancelOutcome is one session's cancellation result, preserved for audit.
type CUCancelOutcome struct {
	TenantID     uuid.UUID         `json:"tenantId"`
	SessionID    uuid.UUID         `json:"sessionId"`
	Status       string            `json:"status"`
	Cancelled    bool              `json:"cancelled"`
	CancelledIDs []string          `json:"cancelledIds,omitempty"`
	SettledIDs   []string          `json:"settledIds,omitempty"`
	FailedIDs    []string          `json:"failedIds,omitempty"`
	Failures     map[string]string `json:"failures,omitempty"`
	Error        string            `json:"error,omitempty"`
}

// DeskEventSupervisorOptions wires the product seams. Source is required;
// Controller/Subagents/Control may be nil in a deployment without CU.
type DeskEventSupervisorOptions struct {
	Source     DeskEventSource
	Controller *CUStopController
	Control    *RunControl
	Subagents  SubtreeCanceller
	Log        *slog.Logger
	// TenantID scopes the no-known-CU fallback and pending-run scan to the
	// serving tenant, so a deployment with multiple tenant rows never cancels
	// or audits another tenant's work silently.
	TenantID uuid.UUID
	// PendingRuns returns the durable pending/running scopes to stop in addition
	// to the in-process active snapshot. It covers a queued Captain/Team root
	// that starts after the event and would otherwise look like a new run. The
	// supervisor narrows the result to CU lineage before gating/cancelling it.
	PendingRuns func(ctx context.Context) ([]RunScope, error)
	// Lineage resolves durable parent links for the CU-lineage filter. It may be
	// nil; the sweep then only considers sessions that already called CU.
	Lineage SessionLineage
	// OnStop receives the stop fact, the scopes that were latched/canceled, and
	// the truthful per-session cancellation results. The context is bounded by
	// the supervisor and must be honored by the callback.
	OnStop func(ctx context.Context, stop CUStop, scopes []RunScope, outcomes []CUCancelOutcome)
	// OnGap is called for hello.gap. The supervisor never replays stale events;
	// it also fail-closes known CU sessions until a verified re-subscribe.
	OnGap func(deskcu.Event)
	// OnStreamError is called for stream-level error events and a terminal
	// subscription error. It must not log tokens.
	OnStreamError func(error)
	// CancelTimeout bounds one stop's cancellation fan-out (default 10s).
	CancelTimeout time.Duration
}

// DeskEventSupervisorStatus is the redacted supervision state.
type DeskEventSupervisorStatus struct {
	Running        bool   `json:"running"`
	Gap            bool   `json:"gap"`
	Unstable       bool   `json:"unstable"`
	Stops          int    `json:"stops"`
	StopGeneration uint64 `json:"stopGeneration"`
	LastEventType  string `json:"lastEventType,omitempty"`
	LastError      string `json:"lastError,omitempty"`
}

// DeskEventSupervisor consumes the stream in a background goroutine.
type DeskEventSupervisor struct {
	opts DeskEventSupervisorOptions
	log  *slog.Logger

	mu            sync.Mutex
	running       bool
	gap           bool
	stops         int
	lastEventType string
	lastError     string
	lastStopEpoch int64
	streamSession string
	cancel        context.CancelFunc
	runCtx        context.Context
	done          chan struct{}
	closeOnce     sync.Once
	work          sync.WaitGroup
}

// NewDeskEventSupervisor builds the supervisor. It never contacts the network
// and never reads a token; Start is the only side-effecting call.
func NewDeskEventSupervisor(options DeskEventSupervisorOptions) *DeskEventSupervisor {
	log := options.Log
	if log == nil {
		log = slog.Default()
	}
	if options.CancelTimeout <= 0 {
		options.CancelTimeout = 10 * time.Second
	}
	return &DeskEventSupervisor{opts: options, log: log}
}

// Start launches the subscription. It returns immediately; a missing/failed
// Desk subscription is logged and never fails the host's startup.
func (s *DeskEventSupervisor) Start(parent context.Context) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.runCtx = runCtx
	s.running = true
	s.done = make(chan struct{})
	s.mu.Unlock()

	s.work.Add(1)
	go func() {
		defer s.work.Done()
		defer func() {
			s.mu.Lock()
			s.running = false
			close(s.done)
			s.mu.Unlock()
		}()
		if s.opts.Source == nil {
			s.noteError(errors.New("desk event supervisor: no stream source is configured"))
			return
		}
		err := s.opts.Source.Run(runCtx, "", s.handle)
		if err == nil || errors.Is(err, context.Canceled) {
			return
		}
		s.noteError(err)
		s.log.Warn("desk CU event supervisor stopped", "err", err)
	}()
}

// Close stops the subscription and waits (bounded) for the stream and any
// in-flight cancellation fan-out. It is idempotent.
func (s *DeskEventSupervisor) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		cancel := s.cancel
		done := s.done
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if done != nil {
			timer := time.NewTimer(5 * time.Second)
			select {
			case <-done:
				timer.Stop()
			case <-timer.C:
				s.log.Warn("desk CU event supervisor did not stop within the close budget")
			}
		}
		finished := make(chan struct{})
		go func() {
			s.work.Wait()
			close(finished)
		}()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-finished:
		case <-timer.C:
			s.log.Warn("desk CU event cancellation did not drain within the close budget")
		}
	})
}

// Status returns the redacted supervision state.
func (s *DeskEventSupervisor) Status() DeskEventSupervisorStatus {
	if s == nil {
		return DeskEventSupervisorStatus{}
	}
	s.mu.Lock()
	status := DeskEventSupervisorStatus{
		Running:       s.running,
		Gap:           s.gap,
		Stops:         s.stops,
		LastEventType: s.lastEventType,
		LastError:     s.lastError,
	}
	s.mu.Unlock()
	if s.opts.Controller != nil {
		status.Unstable = s.opts.Controller.Unstable()
		status.StopGeneration = s.opts.Controller.Generation()
	}
	return status
}

func (s *DeskEventSupervisor) noteError(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.lastError = err.Error()
	s.mu.Unlock()
	if s.opts.OnStreamError != nil {
		s.opts.OnStreamError(err)
	}
}

func (s *DeskEventSupervisor) handle(event deskcu.Event) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.lastEventType = event.Type
	if event.Type == deskcu.EventHello && event.Gap {
		s.gap = true
	}
	s.mu.Unlock()

	switch event.Type {
	case deskcu.EventHello:
		// A hello without the contract/server/session fields is not a verified
		// re-subscribe: JSON null/{}/missing fields must never clear the gap gate.
		if event.ContractVersion != deskcu.ContractVersion || event.ServerVersion == "" || event.SessionID == "" {
			s.noteError(fmt.Errorf("deskcu: hello missing/invalid identity contract_version=%d server_version=%q session_id=%q",
				event.ContractVersion, event.ServerVersion, event.SessionID))
			s.applyStop(CUStop{Code: CUStopStopped, Reason: "event_gap", Provider: "desk"}, true)
			return
		}
		// A non-resumed hello or a new Desk stream session means a restart: its
		// stop epoch may start over at 1, so do not suppress it as a replay.
		s.mu.Lock()
		if !event.Resume || (event.SessionID != "" && event.SessionID != s.streamSession) {
			s.lastStopEpoch = 0
			s.streamSession = event.SessionID
		}
		s.mu.Unlock()
		if event.Gap {
			// The stream missed events; a stop/takeover may have been lost. Treat
			// the stream as untrusted and fail closed until a verified re-subscribe.
			stop := CUStop{Code: CUStopStopped, Reason: "event_gap", Provider: "desk"}
			s.applyStop(stop, true)
			if s.opts.OnGap != nil {
				s.opts.OnGap(event)
			}
			return
		}
		s.mu.Lock()
		s.gap = false
		s.mu.Unlock()
		if s.opts.Controller != nil {
			s.opts.Controller.MarkStable()
		}
	case deskcu.EventError:
		// A stream-level error is not a takeover, but it makes the stream
		// untrustworthy: fail closed until the next verified hello.
		message := event.Message
		if message == "" {
			message = "stream error"
		}
		s.noteError(fmt.Errorf("deskcu: event stream %s: %s", event.Code, message))
		reason := strings.TrimSpace(event.Code)
		if reason == "" {
			reason = "stream_error"
		}
		s.applyStop(CUStop{Code: CUStopStopped, Reason: reason, Provider: "desk"}, true)
	case deskcu.EventUserTakeover:
		// Keel does not map Desk window ids to Captain sessions. A window-scoped
		// takeover is therefore handled conservatively: every known CU session is
		// stopped (Desk remains the final input-ownership gate for the rest).
		stop := CUStop{
			Code:     CUStopUserTakeover,
			Reason:   event.Reason,
			Provider: "desk",
			Scope:    event.Scope,
			WindowID: event.WindowID,
		}
		s.applyStop(stop, false)
	case deskcu.EventStop:
		// A replay after reconnect repeats the same epoch; process it once.
		if event.Epoch > 0 {
			s.mu.Lock()
			if event.Epoch == s.lastStopEpoch {
				s.mu.Unlock()
				return
			}
			s.lastStopEpoch = event.Epoch
			s.mu.Unlock()
		}
		stop := CUStop{
			Code:     CUStopStopped,
			Reason:   event.Reason,
			Provider: "desk",
			Epoch:    event.Epoch,
		}
		s.applyStop(stop, false)
	default:
		// window / focus / clipboard / profile_changed / unknown: observable but
		// never a cancellation signal (contract §7.2).
	}
}

func (s *DeskEventSupervisor) applyStop(stop CUStop, unstable bool) {
	if s.opts.Controller == nil {
		return
	}
	// The tenant pause/session latch is synchronous and atomic with BeginCall:
	// a call racing the event is refused before this method returns. The
	// durable snapshot is read afterwards; the pause blocks acts until every
	// sweep scope is confirmed terminal.
	sweepID, known := s.opts.Controller.BeginSweepForTenant(stop, unstable, s.opts.TenantID)
	s.mu.Lock()
	s.stops++
	s.mu.Unlock()

	runCtx := s.runCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	s.work.Add(1)
	go func() {
		defer s.work.Done()
		s.runSweep(runCtx, sweepID, known, stop)
	}()
}

// runSweep reads the durable scopes, cancels them, and re-reads non-terminal
// rows until every scope is confirmed terminal. A failed/still-cancelling
// scope keeps the tenant pause; the loop retries with backoff so a recovered
// store releases the gate without a restart.
func (s *DeskEventSupervisor) runSweep(ctx context.Context, sweepID uint64, known []RunScope, stop CUStop) {
	const (
		attemptBudget = 5 * time.Second
		maxBackoff    = 5 * time.Second
		maxAttempts   = 120
	)
	backoff := 100 * time.Millisecond
	notified := false
	knownDone := false
	var knownOutcomes []CUCancelOutcome
	sweepGen := s.opts.Controller.SweepGeneration(sweepID)

	targets := make(map[cuScopeKey]*sweepTarget)
	targetOrder := make([]*sweepTarget, 0, len(known)+8)
	preLatchEvidence := func(scope RunScope) bool {
		// Automatic is an explicit same-task origin. A snapshot row with a
		// durable identity and a stored updated_at is an existing durable row;
		// we intentionally do not compare clocks, so a row touched after the
		// latch is still treated as pre-existing. A row without either signal is
		// not assumed pre-latch.
		if scope.Automatic {
			return true
		}
		return !scope.UpdatedAt.IsZero() && (scope.AttemptID != "" || scope.RunGeneration != 0)
	}
	addTargets := func(scopes []RunScope, knownCU bool) []RunScope {
		added := make([]RunScope, 0, len(scopes))
		for _, scope := range scopes {
			if scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
				continue
			}
			key := cuScopeKey{tenant: scope.TenantID, session: scope.SessionID}
			if existing, ok := targets[key]; ok {
				if existing.scope.RunID == "" {
					existing.scope.RunID = scope.RunID
				}
				if existing.scope.AttemptID == "" {
					existing.scope.AttemptID = scope.AttemptID
				}
				if existing.scope.RunGeneration == 0 {
					existing.scope.RunGeneration = scope.RunGeneration
				}
				if !existing.scope.Automatic {
					existing.scope.Automatic = scope.Automatic
				}
				existing.knownCU = existing.knownCU || knownCU
				if knownCU || preLatchEvidence(scope) {
					existing.preLatch = true
				}
				continue
			}
			target := &sweepTarget{
				scope:    scope,
				knownCU:  knownCU,
				preLatch: knownCU || preLatchEvidence(scope),
				sweepID:  sweepID,
			}
			targets[key] = target
			targetOrder = append(targetOrder, target)
			added = append(added, scope)
		}
		return added
	}
	markOutcomes := func(outcomes []CUCancelOutcome) {
		for _, outcome := range outcomes {
			key := cuScopeKey{tenant: outcome.TenantID, session: outcome.SessionID}
			if target := targets[key]; target != nil && terminalSuccess(outcome) {
				target.cancelled = true
				if s.opts.PendingRuns == nil {
					target.done = true
				}
			}
		}
	}
	addTargets(known, true)
	// Freeze the known scopes' local targets before the durable read. A known
	// call with a post-latch replacement is skipped here, not session-cancelled
	// by the immediate goroutine below.
	for _, target := range targetOrder {
		s.enrichTarget(target, sweepGen)
	}
	knownScopes := make([]RunScope, 0, len(known))
	for _, scope := range known {
		key := cuScopeKey{tenant: scope.TenantID, session: scope.SessionID}
		if target := targets[key]; target != nil && !target.scope.SkipCancel {
			knownScopes = append(knownScopes, target.scope)
		}
	}

	// Cancel known in-memory CU scopes immediately, in parallel with the
	// durable snapshot/lineage read. A slow or failing store must not leave a
	// live sidecar call injecting.
	knownCh := make(chan []CUCancelOutcome, 1)
	go func() { knownCh <- s.cancelScopes(ctx, knownScopes, stop) }()
	collectKnown := func() []CUCancelOutcome {
		if !knownDone {
			knownOutcomes = <-knownCh
			knownDone = true
		}
		return knownOutcomes
	}
	defer func() {
		if knownDone {
			return
		}
		// A canceled/early-returned sweep must not leave the known-scope
		// cancellation goroutine detached from Close.
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-knownCh:
		case <-timer.C:
		}
	}()

	var preStop []RunScope
	var snapshotErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptBudget)
		preStop, snapshotErr = s.preStopSnapshot(attemptCtx, known)
		cancel()
		if snapshotErr == nil {
			break
		}
		s.log.Warn("desk CU stop: durable pre-stop snapshot failed; known CU scopes were cancelled, pause remains and will retry", "err", snapshotErr)
		if !notified {
			// Audit the known-scope cancellation even though the snapshot is
			// unavailable. Later retries do not emit duplicate audit rows.
			outcomes := collectKnown()
			markOutcomes(outcomes)
			s.notifyStop(ctx, stop, knownScopes, outcomes)
			notified = true
		}
		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, maxBackoff)
	}
	if snapshotErr != nil {
		collectKnown()
		return
	}

	s.opts.Controller.AttachSweep(sweepID, preStop)
	added := addTargets(preStop, false)
	// Freeze attempt identity now: never adopt a newer run's local ID later.
	for _, target := range targetOrder {
		s.enrichTarget(target, sweepGen)
	}
	enriched := make([]RunScope, 0, len(added))
	for _, scope := range added {
		key := cuScopeKey{tenant: scope.TenantID, session: scope.SessionID}
		if target := targets[key]; target != nil {
			if !target.scope.SkipCancel {
				enriched = append(enriched, target.scope)
			}
		} else if !scope.SkipCancel {
			enriched = append(enriched, scope)
		}
	}
	preOutcomes := s.cancelScopes(ctx, enriched, stop)
	knownOutcomes = collectKnown()
	// Record terminal local/durable outcomes once so the confirmation loop does
	// not repeat the same cancellation. Only a durable re-read (or the no-reader
	// fallback) may mark the target done.
	markOutcomes(knownOutcomes)
	markOutcomes(preOutcomes)
	if notified {
		// The snapshot-failure audit covered the known scopes. Record the
		// recovered pre-stop scopes once, without duplicating the known ones.
		if len(enriched) > 0 {
			s.notifyStop(ctx, stop, enriched, preOutcomes)
		}
	} else {
		allOutcomes := append(append([]CUCancelOutcome(nil), knownOutcomes...), preOutcomes...)
		s.notifyStop(ctx, stop, targetScopes(targetOrder), allOutcomes)
		notified = true
	}

	if s.opts.PendingRuns == nil {
		s.opts.Controller.CompleteSweep(sweepID, confirmedOutcomes(targets))
		return
	}

	backoff = 100 * time.Millisecond
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return
		}
		confirmCtx, cancel := context.WithTimeout(ctx, attemptBudget)
		rows, err := s.opts.PendingRuns(confirmCtx)
		cancel()
		if err != nil {
			s.log.Warn("desk CU stop: re-read of non-terminal scopes failed; pause remains", "err", err)
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}
		current := make(map[cuScopeKey]RunScope, len(rows))
		for _, row := range rows {
			current[cuScopeKey{tenant: row.TenantID, session: row.SessionID}] = row
		}
		var retry []RunScope
		for _, target := range targetOrder {
			key := cuScopeKey{tenant: target.scope.TenantID, session: target.scope.SessionID}
			row, exists := current[key]
			if target.done {
				// A local cancellation already succeeded. The only reason to
				// re-open the target is an automatic retry of the same task: its
				// origin says it is not a new task, so it must still be stopped.
				if !exists || !row.Automatic || row.RunGeneration == target.scope.RunGeneration {
					continue
				}
			}
			if !exists {
				target.done = true
				continue
			}
			if target.scope.RunGeneration != 0 {
				// The logical run generation is stable across queued->running and
				// changes for a new task or an automatic retry. A new task is a
				// replacement; an automatic retry is still the stopped task and
				// must be cancelled at its new generation.
				if row.RunGeneration != target.scope.RunGeneration {
					if !row.Automatic {
						target.done = true
						continue
					}
					target.scope.RunGeneration = row.RunGeneration
					target.scope.AttemptID = row.AttemptID
					target.scope.Automatic = true
					target.scope.RunID = ""
					target.scope.DurableOnly = true
					target.scope.SkipCancel = false
					target.done = false
					target.cancelled = false
					if target.detached {
						target.detached = false
						if target.sweepID != 0 {
							s.opts.Controller.AttachSweep(target.sweepID, []RunScope{target.scope})
						}
					}
					if s.opts.Control != nil {
						if local, ok := s.opts.Control.LocalRunScope(target.scope.TenantID, target.scope.SessionID); ok && local.Automatic {
							target.scope.RunID = local.RunID
							target.scope.DurableOnly = false
						}
					}
				}
			} else if target.scope.AttemptID != "" && row.AttemptID != target.scope.AttemptID {
				target.done = true
				continue
			}
			if target.scope.AttemptID == "" && target.scope.RunID == "" {
				// No attempt identity: hold the gate rather than guess and
				// cancel a possibly-new run.
				continue
			}
			if target.scope.SkipCancel {
				// A run started after the latch owns this session; hold the gate
				// and never cancel it.
				continue
			}
			if target.cancelled {
				// This identity already received a terminal cancellation outcome;
				// wait for the durable row instead of sending it again.
				continue
			}
			retry = append(retry, target.scope)
		}
		if len(retry) > 0 {
			markOutcomes(s.cancelScopes(ctx, retry, stop))
		}
		s.opts.Controller.CompleteSweep(sweepID, confirmedOutcomes(targets))
		if len(s.opts.Controller.SweepScopes(sweepID)) == 0 {
			return
		}
		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, maxBackoff)
	}
	s.log.Warn("desk CU stop: sweep could not confirm every target within its attempt budget; tenant pause remains fail-closed",
		"sweep_id", sweepID)
}

// sweepTarget is one frozen pre-stop cancellation target. Re-reads are
// confirmation only: they never add a new session, ancestor or sibling.
type sweepTarget struct {
	scope RunScope
	done  bool
	// cancelled records that the sweep already got a terminal cancellation
	// outcome for this identity. Confirmation still waits for the durable row,
	// but it must not send the same cancellation again.
	cancelled bool
	// knownCU marks a scope that was already known at the stop latch (a live CU
	// call or an active local attempt), not merely a row discovered afterwards.
	// It is pre-latch evidence; snapshot rows need UpdatedAt to prove the same.
	knownCU bool
	// preLatch marks a durable old target: known CU identity, explicit automatic
	// continuation, or an existing durable row with an updated_at. Only such rows
	// may be durably cancelled. No process/DB clock comparison is used.
	preLatch bool
	// detached marks a genuinely new post-latch task. Its scope is removed from
	// the sweep blocking set; it is not an old target and must not hold the pause.
	detached bool
	sweepID  uint64
}

func (s *DeskEventSupervisor) enrichTarget(target *sweepTarget, sweepGen uint64) {
	if target == nil || s.opts.Control == nil {
		return
	}
	local, ok := s.opts.Control.LocalRunScope(target.scope.TenantID, target.scope.SessionID)
	runID := local.RunID
	skipOld := func() {
		// Do not cancel the current local attempt or the durable row; keep the
		// old target unresolved. Only confirmation may resolve it.
		target.scope.RunID = ""
		target.scope.SkipCancel = true
		target.scope.DurableOnly = false
		target.detached = false
		target.done = false
	}
	durableTarget := func() bool {
		if target.scope.AttemptID == "" && target.scope.RunGeneration == 0 {
			skipOld()
			return false
		}
		wasDetached := target.detached
		target.scope.RunID = ""
		target.scope.SkipCancel = false
		target.scope.DurableOnly = true
		target.detached = false
		target.done = false
		if wasDetached && target.sweepID != 0 {
			s.opts.Controller.AttachSweep(target.sweepID, []RunScope{target.scope})
		}
		return true
	}
	detachNew := func() {
		// A genuinely new post-latch task is not an old target. Remove its scope
		// from the sweep blocking set instead of marking an old row resolved.
		target.scope.RunID = ""
		target.scope.SkipCancel = true
		target.scope.DurableOnly = false
		target.detached = true
		target.done = true
		if target.sweepID != 0 {
			s.opts.Controller.DetachSweep(target.sweepID, target.scope.TenantID, target.scope.SessionID)
		}
	}
	startGeneration := func(runID string) (uint64, bool) {
		return s.opts.Controller.RunStartGeneration(RunScope{
			TenantID: target.scope.TenantID, SessionID: target.scope.SessionID, RunID: runID,
		})
	}
	if target.scope.RunID != "" {
		if ok && runID == target.scope.RunID {
			target.scope.DurableOnly = false
			target.scope.SkipCancel = false
			target.detached = false
			return
		}
		if ok {
			// A different current local attempt may be a pre-latch replacement
			// (part of the same action) or a post-latch new task. Its start
			// generation decides; an automatic retry is always the same task.
			runGen, tracked := startGeneration(runID)
			if local.Automatic || (tracked && runGen < sweepGen) {
				target.scope.RunID = runID
				target.scope.DurableOnly = false
				target.scope.SkipCancel = false
				target.detached = false
				return
			}
			if tracked && target.preLatch {
				durableTarget()
			} else if tracked {
				detachNew()
			} else {
				skipOld()
			}
			return
		}
		if target.preLatch {
			durableTarget()
			return
		}
		skipOld()
		return
	}
	if !ok {
		if target.preLatch {
			durableTarget()
			return
		}
		// No local attempt and no pre-latch evidence: fail closed and keep the
		// gate rather than guessing a new task or cancelling a row.
		skipOld()
		return
	}
	runGen, tracked := startGeneration(runID)
	if local.Automatic || (tracked && runGen < sweepGen) {
		// A pre-latch local attempt (for example a Captain root with no CU call
		// of its own) or an automatic retry of the same task is the exact target
		// even when it is absent from known CU state.
		target.scope.RunID = runID
		target.scope.DurableOnly = false
		target.scope.SkipCancel = false
		target.detached = false
		return
	}
	if !tracked {
		skipOld()
		return
	}
	if target.preLatch {
		durableTarget()
		return
	}
	detachNew()
}

func targetScopes(targets []*sweepTarget) []RunScope {
	out := make([]RunScope, 0, len(targets))
	for _, target := range targets {
		out = append(out, target.scope)
	}
	return out
}

func terminalSuccess(outcome CUCancelOutcome) bool {
	if outcome.Error != "" || len(outcome.FailedIDs) > 0 ||
		outcome.Status == "not_wired" || outcome.Status == "cancelling" {
		return false
	}
	return outcome.Status == "cancelled" || outcome.Status == "settled" || outcome.Cancelled
}

func nextBackoff(current, max time.Duration) time.Duration {
	next := current * 2
	if next > max {
		next = max
	}
	return next
}

func sleepContext(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func confirmedOutcomes(targets map[cuScopeKey]*sweepTarget) []CUCancelOutcome {
	out := make([]CUCancelOutcome, 0, len(targets))
	for _, target := range targets {
		if target == nil || !target.done {
			continue
		}
		scope := target.scope
		out = append(out, CUCancelOutcome{
			TenantID: scope.TenantID, SessionID: scope.SessionID, Status: "settled",
			SettledIDs: []string{scope.SessionID.String()},
		})
	}
	return out
}

// notifyStop invokes the audit callback under a bounded context. The callback
// runs synchronously so no detached goroutine outlives the sweep; it must honor
// the context.
func (s *DeskEventSupervisor) notifyStop(ctx context.Context, stop CUStop, scopes []RunScope, outcomes []CUCancelOutcome) {
	if s.opts.OnStop == nil {
		return
	}
	auditCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s.opts.OnStop(auditCtx, stop, scopes, outcomes)
}

// preStopSnapshot reads the durable queued/pending/running scopes for the
// serving tenant and narrows them to CU lineage. A read or lineage failure is
// returned as a sweep error (fail-closed); the caller keeps the pause and
// retries.
func (s *DeskEventSupervisor) preStopSnapshot(ctx context.Context, known []RunScope) ([]RunScope, error) {
	if s.opts.PendingRuns == nil {
		return nil, nil
	}
	scopes, err := s.opts.PendingRuns(ctx)
	if err != nil {
		return nil, err
	}
	return s.filterCULineage(ctx, known, scopes)
}

// filterCULineage keeps only snapshot scopes that belong to a known CU session
// or one of its durable ancestors. A Captain/Team root is therefore covered
// when only a member called CU, while an unrelated same-tenant run is not.
// A lineage lookup error is returned, never silently truncated.
func (s *DeskEventSupervisor) filterCULineage(ctx context.Context, known, candidates []RunScope) ([]RunScope, error) {
	const maxCandidates = 4096
	if len(candidates) > maxCandidates {
		// A pathological tenant cannot make the stop path unbounded. Fail the
		// snapshot closed rather than truncating and guessing.
		return nil, fmt.Errorf("desk CU stop: %d non-terminal scopes exceed the %d candidate bound", len(candidates), maxCandidates)
	}
	tenants := make(map[uuid.UUID]bool, 2)
	if s.opts.TenantID != uuid.Nil {
		tenants[s.opts.TenantID] = true
	} else {
		for _, scope := range known {
			if scope.TenantID != uuid.Nil {
				tenants[scope.TenantID] = true
			}
		}
	}
	if len(tenants) == 0 {
		// No CU provenance: a gap/stop must not cancel unrelated work. A queued
		// root with no known CU session/lineage is therefore left for Desk's own
		// input-ownership gate rather than tenant-wide cancellation.
		return nil, nil
	}
	allowed := make(map[cuScopeKey]bool, len(known))
	for _, scope := range known {
		if tenant := scope.TenantID; tenants[tenant] && scope.SessionID != uuid.Nil {
			allowed[cuScopeKey{tenant: tenant, session: scope.SessionID}] = true
		}
	}
	if s.opts.Lineage != nil {
		for key := range allowed {
			current := key.session
			for depth := 0; depth < 16; depth++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				parent, ok, err := s.opts.Lineage.ParentSession(ctx, key.tenant, current)
				if err != nil {
					return nil, fmt.Errorf("lineage lookup for session %s: %w", current, err)
				}
				if !ok || parent == uuid.Nil || parent == current {
					break
				}
				parentKey := cuScopeKey{tenant: key.tenant, session: parent}
				if allowed[parentKey] {
					break
				}
				allowed[parentKey] = true
				current = parent
			}
		}
	}
	out := make([]RunScope, 0, len(candidates))
	for _, scope := range candidates {
		if !tenants[scope.TenantID] || scope.SessionID == uuid.Nil {
			continue
		}
		if !allowed[cuScopeKey{tenant: scope.TenantID, session: scope.SessionID}] {
			continue
		}
		out = append(out, scope)
	}
	return out, nil
}

type cuScopeKey struct {
	tenant  uuid.UUID
	session uuid.UUID
}

func (s *DeskEventSupervisor) cancelScopes(parent context.Context, scopes []RunScope, stop CUStop) []CUCancelOutcome {
	if len(scopes) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, s.opts.CancelTimeout)
	defer cancel()
	reason := stopReadableReason(stop)

	const maxConcurrent = 8
	semaphore := make(chan struct{}, maxConcurrent)
	var wait sync.WaitGroup
	var mu sync.Mutex
	outcomes := make([]CUCancelOutcome, 0, len(scopes))
	for _, scope := range scopes {
		scope := scope
		if scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil || scope.SkipCancel {
			continue
		}
		wait.Add(1)
		semaphore <- struct{}{}
		go func() {
			defer wait.Done()
			defer func() { <-semaphore }()
			outcome := CUCancelOutcome{TenantID: scope.TenantID, SessionID: scope.SessionID}
			if scope.DurableOnly {
				if s.opts.Control != nil {
					result, err := s.opts.Control.CancelRunAttempt(ctx,
						kernel.Scope{TenantID: scope.TenantID, SessionID: scope.SessionID},
						scope.RunGeneration, reason)
					outcome = cancellationOutcome(outcome, result, err)
					if err != nil {
						s.log.Warn("desk CU stop: cancel durable run attempt", "tenant_id", scope.TenantID,
							"session_id", scope.SessionID, "reason", reason, "err", err)
					}
				} else {
					outcome.Status = "not_wired"
					outcome.Error = "no durable attempt canceller is wired"
				}
			} else if s.opts.Subagents != nil {
				var (
					result CancelResult
					err    error
				)
				if attempt, ok := s.opts.Subagents.(AttemptSubtreeCanceller); ok && scope.RunID != "" {
					result, err = attempt.CancelSubtreeAttempt(ctx, scope.TenantID, scope.SessionID, scope.RunID, reason)
				} else {
					result, err = s.opts.Subagents.CancelSubtree(ctx, scope.TenantID, scope.SessionID, reason)
				}
				outcome = cancellationOutcome(outcome, result, err)
				if err != nil {
					s.log.Warn("desk CU stop: cancel subtree", "tenant_id", scope.TenantID,
						"session_id", scope.SessionID, "reason", reason, "err", err)
				}
			} else if s.opts.Control != nil {
				var (
					result CancelResult
					err    error
				)
				target := kernel.Scope{TenantID: scope.TenantID, SessionID: scope.SessionID}
				if scope.RunID != "" {
					result, err = s.opts.Control.CancelAttempt(ctx, target, scope.RunID, reason)
				} else {
					result, err = s.opts.Control.CancelWithReason(ctx, target, reason)
				}
				outcome = cancellationOutcome(outcome, result, err)
				if err != nil {
					s.log.Warn("desk CU stop: cancel run", "tenant_id", scope.TenantID,
						"session_id", scope.SessionID, "reason", reason, "err", err)
				}
			} else {
				outcome.Status = "not_wired"
				outcome.Error = "no cancellation seam is wired"
			}
			mu.Lock()
			outcomes = append(outcomes, outcome)
			mu.Unlock()
		}()
	}
	wait.Wait()
	return outcomes
}

func cancellationOutcome(outcome CUCancelOutcome, result CancelResult, err error) CUCancelOutcome {
	outcome.Status = result.Status
	outcome.Cancelled = result.Cancelled
	outcome.CancelledIDs = append([]string(nil), result.CancelledIDs...)
	outcome.SettledIDs = append([]string(nil), result.SettledIDs...)
	outcome.FailedIDs = append([]string(nil), result.FailedIDs...)
	outcome.Failures = result.Failures
	if err != nil {
		outcome.Error = err.Error()
	}
	return outcome
}

func stopReadableReason(stop CUStop) string {
	reason := "desk " + stop.Code
	if stop.Reason != "" {
		reason += ": " + stop.Reason
	}
	if stop.Epoch > 0 {
		reason += fmt.Sprintf(" (epoch %d)", stop.Epoch)
	}
	return reason + "; task stopped, no further input"
}
