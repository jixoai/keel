package harnessext

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// HookEvent is one name of the first-phase hook closed set. The set only grows
// (additive changes are compatible; renaming or removing is a breaking change
// and needs a new event name).
type HookEvent string

const (
	HookSubagentStarted  HookEvent = "subagent.started"
	HookSubagentFinished HookEvent = "subagent.finished"
	HookTriggerBefore    HookEvent = "trigger.before"
	HookTriggerAfter     HookEvent = "trigger.after"
	HookTurnStarted      HookEvent = "turn.started"
	HookTurnFinished     HookEvent = "turn.finished"
	HookDecisionOpened   HookEvent = "decision.opened"
	HookDecisionAnswered HookEvent = "decision.answered"
	// HookMCPSurfaceChanged is the MCP registration surface republish (P4.4).
	// It is informational: a running attempt keeps the tool set it started
	// with, the event only makes the change observable (closed set: append
	// only).
	HookMCPSurfaceChanged HookEvent = "mcp.surface.changed"
)

// HookEvents returns the closed set in declaration order.
func HookEvents() []HookEvent {
	return []HookEvent{
		HookSubagentStarted,
		HookSubagentFinished,
		HookTriggerBefore,
		HookTriggerAfter,
		HookTurnStarted,
		HookTurnFinished,
		HookDecisionOpened,
		HookDecisionAnswered,
		HookMCPSurfaceChanged,
	}
}

// ValidHookEvent reports whether name belongs to the closed set.
func ValidHookEvent(name string) bool {
	for _, event := range HookEvents() {
		if string(event) == name {
			return true
		}
	}
	return false
}

// HookPayload is the document a hook handler receives. It carries identifiers
// only: tenant/session/run plus the related trigger/decision/subagent ids. It is
// built from enum/status/identifier fields, so it can never carry a transcript
// body, a secret or a credential. Data is reserved for short scalar metadata
// (bounded by DataValueLimit at emit time).
type HookPayload struct {
	Event             HookEvent         `json:"event"`
	TenantID          string            `json:"tenantId"`
	SessionID         string            `json:"sessionId,omitempty"`
	RunID             string            `json:"runId,omitempty"`
	ParentSessionID   string            `json:"parentSessionId,omitempty"`
	SubagentSessionID string            `json:"subagentSessionId,omitempty"`
	TriggerID         string            `json:"triggerId,omitempty"`
	DecisionID        string            `json:"decisionId,omitempty"`
	RequestID         string            `json:"requestId,omitempty"`
	Status            string            `json:"status,omitempty"`
	At                time.Time         `json:"at"`
	Data              map[string]string `json:"data,omitempty"`
}

// DataValueLimit bounds every Data value so a hook payload stays small and
// cannot smuggle a body through the metadata channel.
const DataValueLimit = 256

// SetData writes one bounded scalar into the payload metadata.
func (p *HookPayload) SetData(key, value string) {
	if key == "" || value == "" {
		return
	}
	if len(value) > DataValueLimit {
		value = value[:DataValueLimit]
	}
	if p.Data == nil {
		p.Data = make(map[string]string, 2)
	}
	p.Data[key] = value
}

// HookHandler handles one event. It runs on the hook worker pool; the payload is
// immutable. A returned error is retried once and then recorded.
type HookHandler func(ctx context.Context, payload HookPayload) error

// HookOptions configures one subscription.
type HookOptions struct {
	Event   HookEvent
	Handler HookHandler
	// Timeout bounds one handler invocation (default 5s).
	Timeout time.Duration
}

// HookStat is the observable state of one subscription. A failed hook is
// visible here (and in the log) without failing the ledger that triggered it.
type HookStat struct {
	Owner     string     `json:"owner"`
	Event     HookEvent  `json:"event"`
	Handler   string     `json:"handler"`
	Invoked   int64      `json:"invoked"`
	Failed    int64      `json:"failed"`
	Retries   int64      `json:"retries"`
	LastError string     `json:"lastError,omitempty"`
	LastAt    *time.Time `json:"lastAt,omitempty"`
	Timeout   string     `json:"timeout"`
}

// HookBusOptions configures the bus.
type HookBusOptions struct {
	// Queue is the dispatch queue depth (default 1024). Emit is non-blocking:
	// a full queue drops and counts, it never applies back-pressure to the
	// ledger.
	Queue int
	// Workers is the dispatch concurrency (default 2).
	Workers int
	// RetryDelay is the pause before the single retry of a failed handler
	// (default 25ms).
	RetryDelay time.Duration
	// CloseWait bounds Close's join of the dispatch workers when the caller has
	// no deadline (default 5s). A handler still running at the budget is
	// recorded as abandoned, never waited on without bound.
	CloseWait time.Duration
	Logger    *slog.Logger
}

// maxHookRetries is the bounded retry budget of one handler invocation. Hooks
// are advisory: retrying forever would turn a broken plugin into an unbounded
// background load, so one retry is the contract.
const maxHookRetries = 1

// defaultHookCloseWait bounds Close's worker join when the caller has no
// deadline. A handler that ignores cancellation past this budget is recorded
// and abandoned; the desktop teardown must not be held hostage by a plugin.
const defaultHookCloseWait = 5 * time.Second

type hookSubscription struct {
	owner   string
	name    string
	event   HookEvent
	handler HookHandler
	timeout time.Duration

	invoked atomic.Int64
	failed  atomic.Int64
	retries atomic.Int64

	mu        sync.Mutex
	lastError string
	lastAt    time.Time
}

func (s *hookSubscription) recordError(err error, at time.Time) {
	s.failed.Add(1)
	s.mu.Lock()
	s.lastError = err.Error()
	s.lastAt = at
	s.mu.Unlock()
}

func (s *hookSubscription) recordSuccess(at time.Time) {
	s.mu.Lock()
	s.lastAt = at
	s.mu.Unlock()
}

func (s *hookSubscription) stat() HookStat {
	s.mu.Lock()
	lastError, lastAt := s.lastError, s.lastAt
	s.mu.Unlock()
	var lastAtPtr *time.Time
	if !lastAt.IsZero() {
		at := lastAt
		lastAtPtr = &at
	}
	return HookStat{
		Owner:     s.owner,
		Event:     s.event,
		Handler:   s.name,
		Invoked:   s.invoked.Load(),
		Failed:    s.failed.Load(),
		Retries:   s.retries.Load(),
		LastError: lastError,
		LastAt:    lastAtPtr,
		Timeout:   s.timeout.String(),
	}
}

// HookBus fans out hook payloads to declarative subscriptions. Dispatch is
// asynchronous and bounded: Emit never blocks the caller (the ledger commit
// path), a full queue is visible as dropped events, and handler failures are
// per-subscription counters with the last error.
type HookBus struct {
	log        *slog.Logger
	queue      chan job
	retryDelay time.Duration
	closeWait  time.Duration

	mu        sync.RWMutex
	subs      map[HookEvent][]*hookSubscription
	nextID    uint64
	closed    bool
	closeDone chan struct{}
	workers   sync.WaitGroup

	dropped   atomic.Int64
	emitted   atomic.Int64
	delivered atomic.Int64
	// active counts handlers running right now; abandoned counts closes that
	// expired with a handler still running (the recorded cost of a plugin that
	// ignores cancellation).
	active    atomic.Int64
	abandoned atomic.Int64

	ctx    context.Context
	cancel context.CancelFunc
}

type job struct {
	payload  HookPayload
	enqueued time.Time
}

// NewHookBus starts the dispatch workers. Call Close to stop them.
func NewHookBus(opts HookBusOptions) *HookBus {
	if opts.Queue <= 0 {
		opts.Queue = 1024
	}
	if opts.Workers <= 0 {
		opts.Workers = 2
	}
	if opts.RetryDelay <= 0 {
		opts.RetryDelay = 25 * time.Millisecond
	}
	if opts.CloseWait <= 0 {
		opts.CloseWait = defaultHookCloseWait
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &HookBus{
		log:        opts.Logger,
		queue:      make(chan job, opts.Queue),
		retryDelay: opts.RetryDelay,
		closeWait:  opts.CloseWait,
		subs:       make(map[HookEvent][]*hookSubscription),
		ctx:        ctx,
		cancel:     cancel,
	}
	for i := 0; i < opts.Workers; i++ {
		b.workers.Add(1)
		go b.work()
	}
	return b
}

// Subscribe registers a handler. The returned function removes the
// subscription; it is safe to call more than once. An invalid event name or a
// nil handler is an error (the closed set is part of the contract).
func (b *HookBus) Subscribe(owner string, opts HookOptions) (func(), error) {
	if opts.Handler == nil {
		return nil, fmt.Errorf("harnessext: hook handler is required")
	}
	if !ValidHookEvent(string(opts.Event)) {
		return nil, fmt.Errorf("harnessext: %q is not in the first-phase hook set", opts.Event)
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Second
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, fmt.Errorf("harnessext: hook bus is closed")
	}
	b.nextID++
	sub := &hookSubscription{
		owner:   owner,
		name:    fmt.Sprintf("%s#%d", owner, b.nextID),
		event:   opts.Event,
		handler: opts.Handler,
		timeout: opts.Timeout,
	}
	b.subs[opts.Event] = append(b.subs[opts.Event], sub)
	b.mu.Unlock()

	var once sync.Once
	remove := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			list := b.subs[opts.Event]
			for i, candidate := range list {
				if candidate == sub {
					b.subs[opts.Event] = append(list[:i:i], list[i+1:]...)
					break
				}
			}
			if len(b.subs[opts.Event]) == 0 {
				delete(b.subs, opts.Event)
			}
		})
	}
	return remove, nil
}

// Emit queues one payload for asynchronous delivery. It never blocks: a full
// queue drops the payload and increments the dropped counter (visible through
// Stats). It reports whether the payload was queued.
func (b *HookBus) Emit(payload HookPayload) bool {
	if payload.Event == "" {
		return false
	}
	if payload.At.IsZero() {
		payload.At = time.Now().UTC()
	}
	b.emitted.Add(1)
	select {
	case b.queue <- job{payload: payload, enqueued: time.Now()}:
		return true
	default:
		n := b.dropped.Add(1)
		// Log the first few drops loudly, then sample: a broken hook consumer
		// must not turn into a log flood.
		if n <= 5 || n%1000 == 0 {
			b.log.Warn("hook queue full, dropping payload", "event", payload.Event,
				"session_id", payload.SessionID, "trigger_id", payload.TriggerID, "dropped", n)
		}
		return false
	}
}

func (b *HookBus) work() {
	defer b.workers.Done()
	for {
		select {
		case <-b.ctx.Done():
			return
		case j := <-b.queue:
			b.dispatch(j.payload)
		}
	}
}

func (b *HookBus) dispatch(payload HookPayload) {
	b.mu.RLock()
	list := b.subs[payload.Event]
	subs := append([]*hookSubscription(nil), list...)
	b.mu.RUnlock()
	for _, sub := range subs {
		b.invoke(sub, payload)
	}
}

func (b *HookBus) invoke(sub *hookSubscription, payload HookPayload) {
	sub.invoked.Add(1)
	var lastErr error
	for attempt := 0; attempt <= maxHookRetries; attempt++ {
		if attempt > 0 {
			sub.retries.Add(1)
			select {
			case <-b.ctx.Done():
				return
			case <-time.After(b.retryDelay):
			}
		}
		ctx, cancel := context.WithTimeout(b.ctx, sub.timeout)
		b.active.Add(1)
		err := sub.handler(ctx, payload)
		b.active.Add(-1)
		cancel()
		if err == nil {
			lastErr = nil
			break
		}
		lastErr = err
	}
	now := time.Now().UTC()
	b.delivered.Add(1)
	if lastErr != nil {
		sub.recordError(lastErr, now)
		b.log.Warn("hook failed", "event", payload.Event, "owner", sub.owner,
			"session_id", payload.SessionID, "trigger_id", payload.TriggerID, "err", lastErr)
		return
	}
	sub.recordSuccess(now)
}

// Stats returns every subscription's counters sorted by owner+event.
func (b *HookBus) Stats() []HookStat {
	b.mu.RLock()
	out := make([]HookStat, 0, len(b.subs))
	for _, list := range b.subs {
		for _, sub := range list {
			out = append(out, sub.stat())
		}
	}
	b.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Owner != out[j].Owner {
			return out[i].Owner < out[j].Owner
		}
		if out[i].Event != out[j].Event {
			return out[i].Event < out[j].Event
		}
		return out[i].Handler < out[j].Handler
	})
	return out
}

// StatsSummary is the aggregate hook health exposed by GET /v1/capabilities and
// GET /v1/plugins.
type StatsSummary struct {
	Subscriptions int   `json:"subscriptions"`
	Emitted       int64 `json:"emitted"`
	Delivered     int64 `json:"delivered"`
	Dropped       int64 `json:"dropped"`
	Failed        int64 `json:"failed"`
	Queued        int   `json:"queued"`
	Capacity      int   `json:"capacity"`
}

// Summary aggregates the bus counters.
func (b *HookBus) Summary() StatsSummary {
	b.mu.RLock()
	subs := 0
	for _, list := range b.subs {
		subs += len(list)
	}
	b.mu.RUnlock()
	var failed int64
	for _, stat := range b.Stats() {
		failed += stat.Failed
	}
	return StatsSummary{
		Subscriptions: subs,
		Emitted:       b.emitted.Load(),
		Delivered:     b.delivered.Load(),
		Dropped:       b.dropped.Load(),
		Failed:        failed,
		Queued:        len(b.queue),
		Capacity:      cap(b.queue),
	}
}

// Close stops the workers with the default close budget. It is idempotent.
func (b *HookBus) Close() { b.CloseContext(context.Background()) }

// CloseContext stops the workers. It cancels the dispatch context first (a
// handler honoring ctx is released), then joins the worker goroutines within
// the caller's teardown deadline (closeWait when ctx has none). A handler still
// running at the budget is counted and warned as abandoned: Close returns, the
// worker goroutine is left behind, and the teardown continues instead of
// waiting without bound. It is idempotent; a second caller waits for the first
// close's completion with the same bound.
func (b *HookBus) CloseContext(ctx context.Context) {
	b.mu.Lock()
	if b.closed {
		done := b.closeDone
		b.mu.Unlock()
		if done != nil {
			wait := b.closeBudget(ctx)
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-done:
			case <-ctx.Done():
			case <-timer.C:
			}
		}
		return
	}
	b.closed = true
	b.closeDone = make(chan struct{})
	done := b.closeDone
	b.mu.Unlock()

	b.cancel()
	workersDone := make(chan struct{})
	go func() {
		b.workers.Wait()
		close(workersDone)
	}()
	wait := b.closeBudget(ctx)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-workersDone:
	case <-ctx.Done():
	case <-timer.C:
	}
	select {
	case <-workersDone:
	default:
		if active := b.active.Load(); active > 0 {
			b.abandoned.Add(1)
			b.log.Warn("hook workers abandoned after the close budget",
				"active_handlers", active,
				"budget", wait,
				"abandoned_closes", b.abandoned.Load())
		}
	}
	close(done)
}

// closeBudget resolves the bounded wait: the caller's remaining deadline when
// it is shorter than the configured default, otherwise the default.
func (b *HookBus) closeBudget(ctx context.Context) time.Duration {
	wait := b.closeWait
	if wait <= 0 {
		wait = defaultHookCloseWait
	}
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < wait {
			wait = remaining
		} else if remaining <= 0 {
			wait = time.Nanosecond
		}
	}
	return wait
}

// AbandonedWorkers reports how many closes expired with a dispatch worker still
// running a handler. The counter plus the warning log is the record; the
// handler keeps the context it was given and its eventual result is still
// counted on the subscription.
func (b *HookBus) AbandonedWorkers() int64 { return b.abandoned.Load() }
