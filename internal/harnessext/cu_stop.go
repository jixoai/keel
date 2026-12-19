// Desk CU stop latch and in-flight call registry (change keel-cu-ownerbot-team,
// task 4.4).
//
// Desk owns input ownership. When its SSE stream reports user_takeover/stop (or
// becomes untrusted through a gap/event_overrun), Keel must stop injecting
// immediately: the supervisor cancels the owning Captain/Team run, and this
// controller latches the affected tenant/session so every act.* call fails
// closed with a readable E_STOPPED result instead of reaching the sidecar.
//
// The stop sweep is durable-cancel based:
//
//   - BeginSweepForTenant synchronously installs a tenant-scoped pause/latch,
//     before any durable query. Every act call in that tenant is refused while
//     the sweep is pending.
//   - The supervisor then reads the tenant's non-terminal run scopes, narrows
//     them to CU lineage, and durably cancels each scope (queued/pending/
//     running). The gate is released only when every scope is confirmed
//     terminal by a successful cancel or a re-read of non-terminal rows.
//   - A failed or still-cancelling scope keeps the gate; the supervisor
//     re-reads/retries with backoff, so a recovered store releases the gate
//     without a restart.
//   - Runs started after the latch are not marked as suspects. They simply wait
//     behind the gate and act normally after a successful sweep. This avoids
//     the session-first guess that permanently rejected a same-session new task
//     when a queued pre-stop root had never started.
//
// Read-only observe.*/meta.* calls remain usable while a session is latched.
// There is deliberately no automatic clear on a Desk resume: the contract
// reserves stop/resume for local CLI/UI and exposes no HTTP resume signal.

package harnessext

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
)

// CUStop codes are the Desk contract's two cancellation signal names.
const (
	CUStopUserTakeover = "user_takeover"
	CUStopStopped      = "stopped"
)

// CUStop is the readable, durable-in-audit stop fact attached to a cancelled
// run and to every later refused computer_use call. It carries no token and no
// input text.
type CUStop struct {
	Code     string    `json:"code"`
	Reason   string    `json:"reason,omitempty"`
	Provider string    `json:"provider"`
	Scope    string    `json:"scope,omitempty"`
	WindowID *int64    `json:"windowId,omitempty"`
	Epoch    int64     `json:"epoch,omitempty"`
	TaskID   string    `json:"taskId,omitempty"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

func (s CUStop) normalized() CUStop {
	if s.Provider == "" {
		s.Provider = "desk"
	}
	if s.At.IsZero() {
		s.At = time.Now().UTC()
	}
	if s.Message == "" {
		switch s.Code {
		case CUStopUserTakeover:
			s.Message = "Desk reported a user takeover; the task was stopped and Keel will not inject further input. No automatic retry will occur; re-observe only after the user explicitly continues."
		case CUStopStopped:
			s.Message = "Desk reported a stop; the task was stopped and Keel will not inject further input. No automatic retry will occur until a new run/task is started."
		default:
			s.Message = "Desk reported that this task was stopped; Keel will not inject further input."
		}
	}
	return s
}

func (s CUStop) withTask(taskID string) CUStop {
	if s.TaskID == "" {
		s.TaskID = taskID
	}
	return s
}

// CUCallController is the sidecar boundary used for every computer_use call.
// BeginCall is atomic with the sweep gate and the in-flight registry: a call
// either starts before a stop (and is cancelled by the sweep) or sees the gate
// and fails closed. readOnly marks observe.*/meta.*; those calls remain usable
// while latched.
type CUCallController interface {
	BeginCall(ctx context.Context, taskID string, readOnly bool) (*CUStop, func())
	Check(ctx context.Context) *CUStop
}

// CUStopController tracks computer_use calls by session and holds the stop
// gate. It is safe for concurrent use.
type CUStopController struct {
	mu       sync.Mutex
	sessions map[cuSessionKey]*cuSessionState
	order    []cuSessionKey
	runs     map[cuRunKey]uint64
	runOrder []cuRunKey
	// finished remembers local attempt IDs that were already stopped before a
	// later sweep latch. It is not a gate: it only lets the supervisor recognize
	// a known CU attempt that ended locally without leaving a live entry.
	finished      map[cuRunKey]bool
	finishedOrder []cuRunKey
	sweeps        map[uint64]*cuSweep

	// pauses counts pending sweeps per tenant (pauseAll for a sweep with no
	// tenant). Every act call in that tenant is refused while >0.
	pauses   map[uuid.UUID]int
	pauseAll int
	// unstable is the deployment-wide gap gate for unscoped calls;
	// tenantUnstable is the same gate per tenant for scoped calls.
	unstable       bool
	tenantUnstable map[uuid.UUID]bool
	unstableStop   CUStop
	// globalStop/tenantStop gate unscoped/tenant calls until a genuinely new run
	// starts. They are not cleared by a successful sweep: only a new run/task
	// means new input is allowed.
	globalStop    *CUStop
	globalStopGen uint64
	tenantStop    map[uuid.UUID]*CUStop
	tenantStopGen map[uuid.UUID]uint64

	sweepSeq   uint64
	generation uint64
	lastStop   CUStop
	lastSweep  uint64
	now        func() time.Time
	max        int
	maxRuns    int
}

type cuSessionKey struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
}

type cuRunKey struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	RunID     string
}

type cuSessionState struct {
	scope        RunScope
	taskID       string
	active       int
	stop         *CUStop
	stopGen      uint64
	stoppedRunID string
	lastUsed     time.Time
}

// cuSweep is one stop/gap sweep. Its scopes and generation are independent
// from other overlapping sweeps; completing one never releases another's gate
// or latch.
type cuSweep struct {
	id         uint64
	tenant     uuid.UUID
	stop       CUStop
	unstable   bool
	generation uint64
	scopes     map[cuSessionKey]bool
}

// Bounds keep the in-memory maps strictly bounded. Entries with a latch,
// pause or active call are never evicted silently; when the session bound is
// full and nothing is evictable, a new act call fails closed.
const (
	maxCUSessions = 4096
	maxCURuns     = 4096
)

// NewCUStopController builds an empty controller.
func NewCUStopController() *CUStopController {
	return &CUStopController{
		sessions:       make(map[cuSessionKey]*cuSessionState),
		runs:           make(map[cuRunKey]uint64),
		finished:       make(map[cuRunKey]bool),
		sweeps:         make(map[uint64]*cuSweep),
		pauses:         make(map[uuid.UUID]int),
		tenantUnstable: make(map[uuid.UUID]bool),
		tenantStop:     make(map[uuid.UUID]*CUStop),
		tenantStopGen:  make(map[uuid.UUID]uint64),
		now:            func() time.Time { return time.Now().UTC() },
		max:            maxCUSessions,
		maxRuns:        maxCURuns,
	}
}

// BeginSweepForTenant synchronously installs the tenant-scoped pause and
// session latch, returning a sweep token plus the known CU scopes. It performs
// no durable query. The gate blocks every act call in the tenant until
// CompleteSweep confirms the sweep's scopes are terminal.
func (c *CUStopController) BeginSweepForTenant(stop CUStop, unstable bool, tenantID uuid.UUID) (uint64, []RunScope) {
	stop = stop.normalized()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	c.lastStop = stop
	c.sweepSeq++
	sweepID := c.sweepSeq
	c.lastSweep = sweepID
	c.sweeps[sweepID] = &cuSweep{
		id:         sweepID,
		tenant:     tenantID,
		stop:       stop,
		unstable:   unstable,
		generation: c.generation,
		scopes:     make(map[cuSessionKey]bool),
	}
	if tenantID == uuid.Nil {
		c.pauseAll++
		if unstable {
			c.unstable = true
			c.unstableStop = stop
		} else {
			c.globalStop = &stop
			c.globalStopGen = c.generation
		}
	} else {
		c.pauses[tenantID]++
		if unstable {
			c.tenantUnstable[tenantID] = true
			if c.unstableStop.Code == "" {
				c.unstableStop = stop
			}
		} else {
			c.tenantStop[tenantID] = &stop
			c.tenantStopGen[tenantID] = c.generation
		}
	}
	scopes := make([]RunScope, 0, len(c.sessions))
	for _, key := range c.order {
		if tenantID != uuid.Nil && key.TenantID != tenantID {
			continue
		}
		state := c.sessions[key]
		if state == nil {
			continue
		}
		perSession := stop
		if perSession.TaskID == "" {
			perSession.TaskID = state.taskID
		}
		state.stop = &perSession
		state.stopGen = c.generation
		state.stoppedRunID = state.scope.RunID
		c.sweeps[sweepID].scopes[key] = true
		scopes = append(scopes, state.scope)
	}
	return sweepID, scopes
}

// AttachSweep adds the durable pre-stop scopes to a sweep. It does not release
// the gate and does not quarantine a session-first guess; the supervisor
// cancels these scopes and CompleteSweep releases only after success.
func (c *CUStopController) AttachSweep(sweepID uint64, preStop []RunScope) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sweep := c.sweeps[sweepID]
	if sweep == nil {
		return
	}
	for _, scope := range preStop {
		if scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
			continue
		}
		if sweep.tenant != uuid.Nil && scope.TenantID != sweep.tenant {
			continue
		}
		key := cuSessionKey{TenantID: scope.TenantID, SessionID: scope.SessionID}
		sweep.scopes[key] = true
	}
}

// DetachSweep removes a scope that turned out to be a genuinely new post-latch
// task. It is not a success outcome: the scope simply stops blocking this
// sweep. Old durable targets stay attached and wait for confirmation.
func (c *CUStopController) DetachSweep(sweepID uint64, tenantID, sessionID uuid.UUID) {
	if c == nil || tenantID == uuid.Nil || sessionID == uuid.Nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	sweep := c.sweeps[sweepID]
	if sweep == nil {
		return
	}
	delete(sweep.scopes, cuSessionKey{TenantID: tenantID, SessionID: sessionID})
}

// MarkStopped is the synchronous latch used by tests and callers without a
// durable snapshot. The pause gate is released immediately because there is no
// cancellation to confirm; the global/session latch remains until a new run.
func (c *CUStopController) MarkStopped(stop CUStop) []RunScope {
	sweepID, known := c.BeginSweepForTenant(stop, false, uuid.Nil)
	c.AttachSweep(sweepID, nil)
	c.releaseSweepPauseOnly(sweepID)
	return known
}

// MarkStoppedWithScopes is MarkStopped with a pre-stop snapshot.
func (c *CUStopController) MarkStoppedWithScopes(stop CUStop, preStop []RunScope) []RunScope {
	sweepID, known := c.BeginSweepForTenant(stop, false, uuid.Nil)
	c.AttachSweep(sweepID, preStop)
	return known
}

// MarkUnstable is the latch for a gap/event_overrun.
func (c *CUStopController) MarkUnstable(stop CUStop) []RunScope {
	sweepID, known := c.BeginSweepForTenant(stop, true, uuid.Nil)
	c.AttachSweep(sweepID, nil)
	c.releaseSweepPauseOnly(sweepID)
	return known
}

func (c *CUStopController) releaseSweepPauseOnly(sweepID uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sweep := c.sweeps[sweepID]
	if sweep == nil {
		return
	}
	delete(c.sweeps, sweepID)
	// Latch-only wrappers release the pause but keep the stop latch: the stop
	// remains until a genuinely new run rotates it.
	if sweep.tenant == uuid.Nil {
		if c.pauseAll > 0 {
			c.pauseAll--
		}
		return
	}
	if c.pauses[sweep.tenant] > 0 {
		c.pauses[sweep.tenant]--
	}
	if c.pauses[sweep.tenant] == 0 {
		delete(c.pauses, sweep.tenant)
	}
}

// MarkUnstableWithScopes is MarkUnstable with a pre-stop snapshot.
func (c *CUStopController) MarkUnstableWithScopes(stop CUStop, preStop []RunScope) []RunScope {
	sweepID, known := c.BeginSweepForTenant(stop, true, uuid.Nil)
	c.AttachSweep(sweepID, preStop)
	return known
}

// LastSweepID is the most recent sweep token (tests/diagnostics).
func (c *CUStopController) LastSweepID() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastSweep
}

// SweepGeneration reports the latch generation of a sweep. A local attempt that
// started at/after this generation is not a pre-stop target.
func (c *CUStopController) SweepGeneration(sweepID uint64) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if sweep := c.sweeps[sweepID]; sweep != nil {
		return sweep.generation
	}
	return c.generation
}

// RunStartGeneration reports the stop generation at which a local run started.
func (c *CUStopController) RunStartGeneration(scope RunScope) (uint64, bool) {
	if c == nil || scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
		return 0, false
	}
	key := cuRunKey{TenantID: scope.TenantID, SessionID: scope.SessionID, RunID: scope.RunID}
	c.mu.Lock()
	defer c.mu.Unlock()
	generation, ok := c.runs[key]
	return generation, ok
}

// RunStarted records a run's start generation for new-task latch rotation and
// first-call race detection. It never releases a pending sweep.
func (c *CUStopController) RunStarted(scope RunScope) {
	if c == nil || scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
		return
	}
	key := cuRunKey{TenantID: scope.TenantID, SessionID: scope.SessionID, RunID: scope.RunID}
	sessionKey := cuSessionKey{TenantID: scope.TenantID, SessionID: scope.SessionID}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.finished, key)
	c.removeFinishedOrderLocked(key)
	generation, exists := c.runs[key]
	if !exists {
		generation = c.generation
		if c.registerRunLocked(key) {
			c.runs[key] = generation
			c.runOrder = append(c.runOrder, key)
		}
	}
	if generation < c.generation {
		return
	}
	if scope.Automatic {
		// Retry/requeue/lease-takeover is the same task: it must not rotate a
		// stop latch installed for the previous attempt.
		return
	}
	// The run began at/after the latest stop: it is a new task, not a pre-stop
	// run. Rotate the latch even while a sweep pause still gates its acts.
	if c.globalStopGen <= generation {
		c.globalStop = nil
	}
	if c.tenantStopGen[scope.TenantID] <= generation {
		delete(c.tenantStop, scope.TenantID)
		delete(c.tenantStopGen, scope.TenantID)
	}
	if state := c.sessions[sessionKey]; state != nil && state.stopGen <= generation {
		state.stop = nil
		state.stopGen = 0
		state.stoppedRunID = ""
	}
}

// RunFinished removes a run's start generation. It deliberately does not
// release a session/sweep gate: a queued pre-stop root that never started has
// no RunFinished, and a run that did start is released only by the sweep's
// durable-cancel completion.
func (c *CUStopController) RunFinished(scope RunScope) {
	if c == nil || scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
		return
	}
	key := cuRunKey{TenantID: scope.TenantID, SessionID: scope.SessionID, RunID: scope.RunID}
	c.mu.Lock()
	delete(c.runs, key)
	if scope.RunID != "" {
		if !c.finished[key] {
			c.finished[key] = true
			c.finishedOrder = append(c.finishedOrder, key)
		}
		c.evictFinishedLocked()
	}
	c.mu.Unlock()
}

// LocalRunFinished reports whether this exact local attempt finished before the
// current sweep latch. A known CU call whose local attempt ended is already
// stopped; a run that never had a local entry is not covered and stays a
// durable-confirmation target.
func (c *CUStopController) LocalRunFinished(scope RunScope) bool {
	if c == nil || scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil || scope.RunID == "" {
		return false
	}
	key := cuRunKey{TenantID: scope.TenantID, SessionID: scope.SessionID, RunID: scope.RunID}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finished[key]
}

func (c *CUStopController) evictFinishedLocked() {
	limit := c.maxRuns
	if limit <= 0 {
		limit = maxCURuns
	}
	if len(c.finished) <= limit {
		return
	}
	remove := len(c.finished) - limit
	if remove > len(c.finishedOrder) {
		remove = len(c.finishedOrder)
	}
	for _, key := range c.finishedOrder[:remove] {
		delete(c.finished, key)
	}
	c.finishedOrder = c.finishedOrder[remove:]
}

func (c *CUStopController) removeFinishedOrderLocked(key cuRunKey) {
	for index, existing := range c.finishedOrder {
		if existing == key {
			c.finishedOrder = append(c.finishedOrder[:index], c.finishedOrder[index+1:]...)
			return
		}
	}
}

// BeginCall records one computer_use call. A non-nil stop means the call must
// be refused without contacting the sidecar. A nil stop returns a release that
// must be called when the call settles. Read-only calls pass the gate and are
// still tracked.
func (c *CUStopController) BeginCall(ctx context.Context, taskID string, readOnly bool) (*CUStop, func()) {
	noop := func() {}
	scope, ok := RunScopeFromContext(ctx)
	if !ok || scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
		// Out-of-run dispatch (plugin UI/sessionless): observation is safe, but
		// act is refused while any stop/pause is active so it cannot bypass the
		// gate.
		if readOnly {
			return nil, noop
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pauseAll > 0 || c.pausedAnyLocked() {
			stop := c.lastStop.withTask(taskID)
			return &stop, noop
		}
		if c.unstable {
			stop := c.unstableStopFor(uuid.Nil).withTask(taskID)
			return &stop, noop
		}
		if c.globalStop != nil {
			stop := c.globalStop.withTask(taskID)
			return &stop, noop
		}
		// An unscoped call has no tenant identity, so any active tenant stop/gap
		// must fail closed: releasing the pause must not let it bypass the latch.
		if stop := c.anyTenantStopLocked(); stop != nil {
			latched := stop.withTask(taskID)
			return &latched, noop
		}
		if c.anyTenantUnstableLocked() {
			stop := c.unstableStop.withTask(taskID)
			return &stop, noop
		}
		for _, state := range c.sessions {
			if state.stop != nil {
				stop := state.stop.withTask(taskID)
				return &stop, noop
			}
		}
		return nil, noop
	}

	runKey := cuRunKey{TenantID: scope.TenantID, SessionID: scope.SessionID, RunID: scope.RunID}
	sessionKey := cuSessionKey{TenantID: scope.TenantID, SessionID: scope.SessionID}

	c.mu.Lock()
	runGeneration, hasRun := c.runs[runKey]
	if !readOnly && (c.pauseAll > 0 || c.pauses[scope.TenantID] > 0) {
		stop := c.lastStop.withTask(taskID)
		c.mu.Unlock()
		return &stop, noop
	}
	state := c.sessions[sessionKey]
	// A new run in a latched session is a new task; rotate the latch even if
	// this is its first call and RunStarted was not observed. An automatic
	// retry/requeue/takeover is the same task and must not rotate it.
	if state != nil && state.stop != nil {
		newRun := !scope.Automatic && ((hasRun && runGeneration >= c.generation) ||
			(state.stoppedRunID != "" && state.stoppedRunID != scope.RunID))
		if newRun {
			state.stop = nil
			state.stopGen = 0
			state.stoppedRunID = ""
			if c.globalStopGen <= runGeneration {
				c.globalStop = nil
			}
			if c.tenantStopGen[scope.TenantID] <= runGeneration {
				delete(c.tenantStop, scope.TenantID)
				delete(c.tenantStopGen, scope.TenantID)
			}
		}
	}
	if !scope.Automatic && hasRun && runGeneration >= c.generation {
		if c.globalStopGen <= runGeneration {
			c.globalStop = nil
		}
		if c.tenantStopGen[scope.TenantID] <= runGeneration {
			delete(c.tenantStop, scope.TenantID)
			delete(c.tenantStopGen, scope.TenantID)
		}
	}

	if state == nil {
		// First-call race: this run began before the latest stop event, so the
		// call is stale even though the session was not known then.
		if !readOnly && hasRun && runGeneration < c.generation {
			stop := c.staleStopLocked(taskID)
			c.mu.Unlock()
			return &stop, noop
		}
		if !readOnly && c.tenantStop[scope.TenantID] != nil {
			stop := c.tenantStop[scope.TenantID].withTask(taskID)
			c.mu.Unlock()
			return &stop, noop
		}
		if !readOnly && c.globalStop != nil {
			stop := c.globalStop.withTask(taskID)
			c.mu.Unlock()
			return &stop, noop
		}
		if !readOnly && (c.unstable || c.tenantUnstable[scope.TenantID]) {
			stop := c.unstableStopFor(scope.TenantID).withTask(taskID)
			c.mu.Unlock()
			return &stop, noop
		}
		// Strict bound: never grow past max. A read-only probe may proceed
		// untracked; an act call fails closed.
		if c.max > 0 && len(c.sessions) >= c.max {
			if !c.evictLocked() {
				c.mu.Unlock()
				if readOnly {
					return nil, noop
				}
				stop := (CUStop{Code: CUStopStopped, Reason: "activity_registry_full"}).normalized().withTask(taskID)
				return &stop, noop
			}
		}
		state = &cuSessionState{scope: scope}
		c.sessions[sessionKey] = state
		c.order = append(c.order, sessionKey)
	}
	state.scope = scope
	state.lastUsed = c.now()
	if taskID != "" {
		state.taskID = taskID
	}
	if !readOnly && state.stop != nil {
		stop := state.stop.withTask(taskID)
		c.mu.Unlock()
		return &stop, noop
	}
	if !readOnly && c.tenantStop[scope.TenantID] != nil {
		stop := c.tenantStop[scope.TenantID].withTask(taskID)
		c.mu.Unlock()
		return &stop, noop
	}
	if !readOnly && c.globalStop != nil {
		stop := c.globalStop.withTask(taskID)
		c.mu.Unlock()
		return &stop, noop
	}
	if !readOnly && (c.unstable || c.tenantUnstable[scope.TenantID]) {
		stop := c.unstableStopFor(scope.TenantID).withTask(taskID)
		c.mu.Unlock()
		return &stop, noop
	}
	if !readOnly && hasRun && runGeneration < c.generation {
		stop := c.staleStopLocked(taskID)
		c.mu.Unlock()
		return &stop, noop
	}
	state.active++
	c.mu.Unlock()

	var once sync.Once
	release := func() {
		once.Do(func() {
			c.mu.Lock()
			if current := c.sessions[sessionKey]; current != nil {
				if current.active > 0 {
					current.active--
				}
				current.lastUsed = c.now()
			}
			c.mu.Unlock()
		})
	}
	return nil, release
}

// Check reports the session's gate without mutating it. It applies the same
// new-run rotation rules as BeginCall.
func (c *CUStopController) Check(ctx context.Context) *CUStop {
	scope, ok := RunScopeFromContext(ctx)
	if !ok || scope.TenantID == uuid.Nil || scope.SessionID == uuid.Nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pauseAll > 0 || c.pausedAnyLocked() {
			stop := c.lastStop
			return &stop
		}
		if c.unstable {
			stop := c.unstableStopFor(uuid.Nil)
			return &stop
		}
		if c.globalStop != nil {
			stop := *c.globalStop
			return &stop
		}
		if stop := c.anyTenantStopLocked(); stop != nil {
			return stop
		}
		if c.anyTenantUnstableLocked() {
			stop := c.unstableStop
			return &stop
		}
		return nil
	}
	key := cuSessionKey{TenantID: scope.TenantID, SessionID: scope.SessionID}
	runKey := cuRunKey{TenantID: scope.TenantID, SessionID: scope.SessionID, RunID: scope.RunID}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pauseAll > 0 || c.pauses[scope.TenantID] > 0 {
		stop := c.lastStop
		return &stop
	}
	generation, hasRun := c.runs[runKey]
	state := c.sessions[key]
	if c.unstable || c.tenantUnstable[scope.TenantID] {
		stop := c.unstableStopFor(scope.TenantID)
		return &stop
	}
	newRun := !scope.Automatic && ((hasRun && generation >= c.generation) ||
		(state != nil && state.stoppedRunID != "" && state.stoppedRunID != scope.RunID))
	if !newRun {
		if state != nil && state.stop != nil {
			stop := *state.stop
			if stop.TaskID == "" {
				stop.TaskID = state.taskID
			}
			return &stop
		}
		if c.tenantStop[scope.TenantID] != nil {
			stop := *c.tenantStop[scope.TenantID]
			return &stop
		}
		if c.globalStop != nil {
			stop := *c.globalStop
			return &stop
		}
		if hasRun && generation < c.generation {
			stop := c.staleStopLocked("")
			return &stop
		}
	}
	return nil
}

// CompleteSweep settles one sweep. It releases its tenant/session gate only
// when every scope has a terminal success outcome with no FailedIDs/Error.
// Failed, not-wired, cancelling and nil/empty outcomes keep the pause and
// re-latch the affected sessions; the supervisor re-reads/cancels and calls
// CompleteSweep again until the sweep is fully confirmed.
func (c *CUStopController) CompleteSweep(sweepID uint64, outcomes []CUCancelOutcome) {
	success := make(map[cuSessionKey]bool, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.Error != "" || len(outcome.FailedIDs) > 0 || outcome.Status == "not_wired" || outcome.Status == "cancelling" {
			continue
		}
		if outcome.Status != "cancelled" && outcome.Status != "settled" && !outcome.Cancelled {
			continue
		}
		success[cuSessionKey{TenantID: outcome.TenantID, SessionID: outcome.SessionID}] = true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	sweep := c.sweeps[sweepID]
	if sweep == nil {
		return
	}
	allSuccess := true
	for key := range sweep.scopes {
		if success[key] {
			// Keep the session stop latch: the cancelled run must stay blocked
			// until a genuinely new run rotates it. The pause alone is what lets
			// a new task proceed after this sweep.
			continue
		}
		allSuccess = false
		if state := c.sessions[key]; state != nil && state.stopGen <= sweep.generation {
			perSession := sweep.stop
			if perSession.TaskID == "" {
				perSession.TaskID = state.taskID
			}
			state.stop = &perSession
			state.stopGen = sweep.generation
			state.stoppedRunID = state.scope.RunID
		}
	}
	if !allSuccess {
		// Keep the pause and sweep; the supervisor retries this same token.
		return
	}
	delete(c.sweeps, sweepID)
	c.releasePauseLocked(sweep)
}

func (c *CUStopController) releasePauseLocked(sweep *cuSweep) {
	// Release only the pause count. globalStop/tenantStop are stop latches and
	// remain until a new run; clearing them here would let the old run act.
	if sweep.tenant == uuid.Nil {
		if c.pauseAll > 0 {
			c.pauseAll--
		}
		return
	}
	if c.pauses[sweep.tenant] > 0 {
		c.pauses[sweep.tenant]--
	}
	if c.pauses[sweep.tenant] == 0 {
		delete(c.pauses, sweep.tenant)
	}
}

// MarkStable clears the deployment/tenant gap gate after a verified Desk hello
// (gap=false). It never releases a pause or a pre-cancellation session latch
// that the durable sweep has not confirmed terminal.
func (c *CUStopController) MarkStable() {
	c.mu.Lock()
	c.unstable = false
	c.tenantUnstable = make(map[uuid.UUID]bool)
	c.mu.Unlock()
}

// Unstable reports the deployment-wide fail-closed state.
func (c *CUStopController) Unstable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unstable || len(c.tenantUnstable) > 0
}

// Generation reports the stop generation (diagnostics/tests).
func (c *CUStopController) Generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

// ActiveCalls reports the number of in-flight computer_use calls.
func (c *CUStopController) ActiveCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	total := 0
	for _, state := range c.sessions {
		total += state.active
	}
	return total
}

// KnownSessions reports the number of tracked sessions.
func (c *CUStopController) KnownSessions() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sessions)
}

// KnownScopes snapshots the CU-known sessions. The supervisor uses it to filter
// a tenant-wide durable snapshot down to CU lineage.
func (c *CUStopController) KnownScopes() []RunScope {
	c.mu.Lock()
	defer c.mu.Unlock()
	scopes := make([]RunScope, 0, len(c.sessions))
	for key, state := range c.sessions {
		scope := RunScope{TenantID: key.TenantID, SessionID: key.SessionID}
		if state != nil {
			scope.RunID = state.scope.RunID
		}
		scopes = append(scopes, scope)
	}
	return scopes
}

// SweepScopes returns a sweep's scope set (diagnostics/tests).
func (c *CUStopController) SweepScopes(sweepID uint64) []RunScope {
	c.mu.Lock()
	defer c.mu.Unlock()
	sweep := c.sweeps[sweepID]
	if sweep == nil {
		return nil
	}
	out := make([]RunScope, 0, len(sweep.scopes))
	for key := range sweep.scopes {
		out = append(out, RunScope{TenantID: key.TenantID, SessionID: key.SessionID})
	}
	return out
}

// ClearSession removes a latch and the tracking entry. It exists for an
// explicit future resume/new-task hook; no Desk event clears the latch
// automatically.
func (c *CUStopController) ClearSession(tenantID, sessionID uuid.UUID) {
	key := cuSessionKey{TenantID: tenantID, SessionID: sessionID}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.sessions[key]; !exists {
		return
	}
	delete(c.sessions, key)
	if len(c.order) > 0 {
		remaining := c.order[:0]
		for _, entry := range c.order {
			if entry != key {
				remaining = append(remaining, entry)
			}
		}
		c.order = remaining
	}
}

// Reset clears all state. It is a test seam.
func (c *CUStopController) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessions = make(map[cuSessionKey]*cuSessionState)
	c.order = nil
	c.runs = make(map[cuRunKey]uint64)
	c.runOrder = nil
	c.sweeps = make(map[uint64]*cuSweep)
	c.pauses = make(map[uuid.UUID]int)
	c.pauseAll = 0
	c.unstable = false
	c.tenantUnstable = make(map[uuid.UUID]bool)
	c.unstableStop = CUStop{}
	c.globalStop = nil
	c.globalStopGen = 0
	c.tenantStop = make(map[uuid.UUID]*CUStop)
	c.tenantStopGen = make(map[uuid.UUID]uint64)
	c.sweepSeq = 0
	c.generation = 0
	c.lastStop = CUStop{}
	c.lastSweep = 0
}

func (c *CUStopController) pausedAnyLocked() bool {
	if len(c.pauses) > 0 {
		return true
	}
	for _, state := range c.sessions {
		if state.stop != nil {
			return true
		}
	}
	return false
}

func (c *CUStopController) anyTenantStopLocked() *CUStop {
	for _, stop := range c.tenantStop {
		if stop != nil {
			return stop
		}
	}
	return nil
}

func (c *CUStopController) anyTenantUnstableLocked() bool {
	for _, unstable := range c.tenantUnstable {
		if unstable {
			return true
		}
	}
	return false
}

func (c *CUStopController) unstableStopFor(tenantID uuid.UUID) CUStop {
	if c.tenantUnstable[tenantID] && c.unstableStop.Code != "" {
		stop := c.unstableStop
		stop.Reason = "event_gap"
		return stop
	}
	stop := c.unstableStop
	if stop.Code == "" {
		stop = CUStop{Code: CUStopStopped, Reason: "event_gap"}
	}
	return stop.normalized()
}

func (c *CUStopController) staleStopLocked(taskID string) CUStop {
	stop := c.lastStop
	if stop.Code == "" {
		stop = CUStop{Code: CUStopStopped, Reason: "stale_run"}
	}
	return stop.normalized().withTask(taskID)
}

// registerRunLocked reserves a run-generation slot. Pre-stop generations are
// kept; at the bound an older post-stop generation is evicted. If every slot
// is pre-stop, registration is refused (the run still executes; a stop then
// relies on the synchronous gate).
func (c *CUStopController) registerRunLocked(key cuRunKey) bool {
	limit := c.maxRuns
	if limit <= 0 {
		limit = maxCURuns
	}
	if len(c.runs) >= limit && !c.evictRunLocked() {
		return false
	}
	return true
}

func (c *CUStopController) evictRunLocked() bool {
	limit := c.maxRuns
	if limit <= 0 {
		limit = maxCURuns
	}
	if len(c.runs) < limit {
		return true
	}
	// First pass: evict a post-stop generation (not needed for first-call race).
	for index, key := range c.runOrder {
		if c.runs[key] < c.generation {
			continue
		}
		delete(c.runs, key)
		c.runOrder = append(c.runOrder[:index], c.runOrder[index+1:]...)
		return true
	}
	return false
}

func (c *CUStopController) evictLocked() bool {
	if c.max <= 0 {
		return true
	}
	for index, key := range c.order {
		state := c.sessions[key]
		if state == nil {
			delete(c.sessions, key)
			c.order = append(c.order[:index], c.order[index+1:]...)
			return true
		}
		if state.active > 0 || state.stop != nil {
			continue
		}
		delete(c.sessions, key)
		c.order = append(c.order[:index], c.order[index+1:]...)
		return true
	}
	return false
}

// stoppedToolResult is the typed, readable computer_use result returned when
// the stop gate refuses a call. It keeps the sidecar's ActionReply envelope
// shape (so the model reads a normal receipt) and maps both takeover and stop
// to the contract's E_STOPPED code.
func stoppedToolResult(callID string, stop CUStop) agentcore.AgentToolResult {
	stop = stop.normalized()
	id := "cmd-" + callID
	if callID == "" {
		id = "cmd-stop-gate"
	}
	envelope := map[string]any{
		"id":          id,
		"protocol":    "computer-adapter/0.1",
		"ok":          false,
		"action":      "",
		"message":     stop.Message,
		"code":        "E_STOPPED",
		"retryable":   false,
		"disposition": map[string]any{"delivery": "not_delivered", "retry": "unsafe"},
		"detail": map[string]any{
			"keel": map[string]any{"stop": stop},
		},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		raw = []byte(fmt.Sprintf(`{"ok":false,"code":"E_STOPPED","message":%q}`, stop.Message))
	}
	isError := true
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(raw))},
		StructuredContent: envelope,
		IsError:           &isError,
	}
}
