package pluginaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginhost"
)

// DispatcherOptions wires the single-owner execution loop.
type DispatcherOptions struct {
	TenantID uuid.UUID
	Store    Store
	Plugins  PluginRuntime
	// Owner identifies this dispatcher process in lease_owner. It must be
	// unique per live process; a crashed process's leases expire and recover.
	Owner string
	// Lease bounds one claim. Default 30s.
	Lease time.Duration
	// RenewInterval renews the lease while the call is in flight. Default
	// Lease/3.
	RenewInterval time.Duration
	// PollInterval is the idle wait between claims. Default 250ms.
	PollInterval time.Duration
	// CallTimeout bounds one plugin call. Default 30s.
	CallTimeout time.Duration
	// MaxAttempts bounds retries. Zero uses DefaultMaxAttempts.
	MaxAttempts int
	Logger      *slog.Logger
}

// Dispatcher claims durable tasks and executes them one at a time. A task is
// never executed by an HTTP handler; the worker owns this loop.
type Dispatcher struct {
	tenantID      uuid.UUID
	store         Store
	plugins       PluginRuntime
	owner         string
	lease         time.Duration
	renewInterval time.Duration
	pollInterval  time.Duration
	callTimeout   time.Duration
	maxAttempts   int
	log           *slog.Logger

	closed atomic.Bool
	wg     sync.WaitGroup
}

// NewDispatcher validates the wiring.
func NewDispatcher(opts DispatcherOptions) (*Dispatcher, error) {
	if opts.TenantID == uuid.Nil {
		return nil, errors.New("pluginaction: a serving tenant is required")
	}
	if opts.Store == nil || opts.Plugins == nil {
		return nil, errors.New("pluginaction: dispatcher needs a store and a plugin runtime")
	}
	opts.Owner = strings.TrimSpace(opts.Owner)
	if opts.Owner == "" {
		return nil, errors.New("pluginaction: dispatcher needs a lease owner")
	}
	if opts.Lease <= 0 {
		opts.Lease = 30 * time.Second
	}
	if opts.RenewInterval <= 0 {
		opts.RenewInterval = opts.Lease / 3
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 250 * time.Millisecond
	}
	if opts.CallTimeout <= 0 {
		opts.CallTimeout = 30 * time.Second
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = DefaultMaxAttempts
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Dispatcher{
		tenantID: opts.TenantID, store: opts.Store, plugins: opts.Plugins,
		owner: opts.Owner, lease: opts.Lease, renewInterval: opts.RenewInterval,
		pollInterval: opts.PollInterval, callTimeout: opts.CallTimeout,
		maxAttempts: opts.MaxAttempts, log: opts.Logger,
	}, nil
}

// Run claims and executes until ctx is cancelled, then waits for the in-flight
// call to settle (the call context is derived from ctx, so a plugin call is
// cancelled too and reported unknown rather than silently retried).
func (d *Dispatcher) Run(ctx context.Context) {
	if d == nil {
		return
	}
	ticker := time.NewTicker(d.pollInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		worked, err := d.DispatchOnce(ctx)
		if err != nil {
			d.log.Warn("plugin action dispatch", "err", err)
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// DispatchOnce claims at most one task and executes it synchronously. It
// returns claimed=false when the queue is empty. Tests use it as the
// deterministic single-step driver.
func (d *Dispatcher) DispatchOnce(ctx context.Context) (bool, error) {
	if d == nil {
		return false, nil
	}
	if d.closed.Load() {
		return false, nil
	}
	task, ok, err := d.store.Claim(ctx, d.tenantID, d.owner, d.lease)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	d.execute(ctx, task)
	return true, nil
}

func (d *Dispatcher) execute(ctx context.Context, task Task) {
	callCtx, cancel := context.WithTimeout(ctx, d.callTimeout)
	defer cancel()

	var renewWG sync.WaitGroup
	done := make(chan struct{})
	var lost atomic.Bool
	renewWG.Add(1)
	go func() {
		defer renewWG.Done()
		ticker := time.NewTicker(d.renewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				owned, err := d.store.Renew(context.WithoutCancel(ctx), d.tenantID, task.ID, d.owner, d.lease)
				if err != nil {
					d.log.Warn("plugin action lease renewal failed", "task", task.ID, "err", err)
					continue
				}
				if !owned {
					// Another dispatcher owns the task (or the lease expired):
					// this worker must stop treating it as its own.
					lost.Store(true)
					cancel()
					return
				}
			}
		}
	}()

	result, callErr := d.plugins.Call(callCtx, task.PluginID, task.Method, task.Payload, task.ID.String())
	close(done)
	renewWG.Wait()

	if lost.Load() {
		d.log.Warn("plugin action lease was lost; not settling", "task", task.ID, "plugin", task.PluginID)
		return
	}
	if callErr != nil {
		d.handleCallError(ctx, task, callErr)
		return
	}
	settled, err := d.store.Settle(context.WithoutCancel(ctx), d.tenantID, task.ID, d.owner, Outcome{
		State: StateSucceeded, Result: result.Data,
	})
	d.reportSettle(task, settled, err, StateSucceeded)
}

func (d *Dispatcher) handleCallError(ctx context.Context, task Task, callErr error) {
	// Any error after the request was sent is ErrOutcomeUnknown (the pluginhost
	// client guarantees this). It must enter unknown, never retry silently.
	if errors.Is(callErr, pluginhost.ErrOutcomeUnknown) {
		ok, err := d.store.MarkUnknown(context.WithoutCancel(ctx), d.tenantID, task.ID, d.owner, truncateMessage(callErr.Error()))
		d.reportSettle(task, ok, err, StateUnknown)
		return
	}
	var pluginErr *pluginhost.PluginError
	if errors.As(callErr, &pluginErr) {
		ok, err := d.store.Settle(context.WithoutCancel(ctx), d.tenantID, task.ID, d.owner, Outcome{
			State: StateFailed, ErrorCode: "plugin_error", ErrorMessage: truncateMessage(pluginErr.Message),
		})
		d.reportSettle(task, ok, err, StateFailed)
		return
	}
	// A dial failure, a closed session before send or a cancelled context is a
	// known non-execution. Retry within the budget; Retry itself fails the task
	// with attempts_exhausted when the budget is gone.
	updated, err := d.store.Retry(context.WithoutCancel(ctx), d.tenantID, task.ID, d.owner, d.maxAttempts)
	if err != nil {
		if errors.Is(err, ErrNotOwned) {
			d.log.Warn("plugin action retry refused: lease no longer owned", "task", task.ID)
			return
		}
		d.log.Warn("plugin action retry failed", "task", task.ID, "err", err)
		return
	}
	d.log.Info("plugin action did not execute; retry recorded",
		"task", task.ID, "plugin", task.PluginID, "state", updated.State, "attempts", updated.Attempts)
}

func (d *Dispatcher) reportSettle(task Task, settled bool, err error, state State) {
	switch {
	case err != nil:
		d.log.Warn("plugin action settle failed", "task", task.ID, "wanted", state, "err", err)
	case !settled:
		d.log.Warn("plugin action settle refused: lease no longer owned", "task", task.ID, "wanted", state)
	default:
		d.log.Info("plugin action settled", "task", task.ID, "plugin", task.PluginID, "state", state)
	}
}

// Close stops accepting new claims. An in-flight execute is not interrupted;
// cancel the Run context for that.
func (d *Dispatcher) Close() {
	if d != nil {
		d.closed.Store(true)
	}
}

// ReclaimReport is the startup recovery answer.
type ReclaimReport struct {
	Expired  int `json:"expired"`
	Resolved int `json:"resolved"`
	Requeued int `json:"requeued"`
	Failed   int `json:"failed"`
	Deferred int `json:"deferred"`
	Errors   int `json:"errors"`
}

// Reclaimer performs the bounded startup recovery: expired leases become
// unknown, unknown tasks are settled from the plugin record (or requeued/
// failed), and pending tasks over the attempt budget fail explicitly.
type Reclaimer struct {
	TenantID    uuid.UUID
	Store       Store
	Service     *Service
	MaxAttempts int
	Logger      *slog.Logger
	Now         func() time.Time
}

// Reclaim runs one recovery pass. It is idempotent and tenant-scoped.
func (r *Reclaimer) Reclaim(ctx context.Context) (ReclaimReport, error) {
	report := ReclaimReport{}
	if r == nil || r.Store == nil || r.Service == nil {
		return report, errors.New("pluginaction: reclaimer is not wired")
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if r.Logger == nil {
		r.Logger = slog.Default()
	}
	if r.MaxAttempts <= 0 {
		r.MaxAttempts = DefaultMaxAttempts
	}
	expired, err := r.Store.ExpireLeases(ctx, r.TenantID, r.Now().UTC())
	if err != nil {
		return report, err
	}
	report.Expired = len(expired)
	for _, task := range expired {
		r.Logger.Warn("plugin action lease expired; task is unknown",
			"task", task.ID, "plugin", task.PluginID, "previous_owner", task.PreviousOwner)
	}
	unknown, err := r.Store.ListByState(ctx, r.TenantID, StateUnknown, 200)
	if err != nil {
		return report, err
	}
	for _, task := range unknown {
		settled, resolveErr := r.Service.Resolve(ctx, task.ID)
		switch {
		case resolveErr != nil && errors.Is(resolveErr, ErrOutcomeUnknown):
			report.Deferred++
		case resolveErr != nil:
			// The plugin may not be ready yet; leave the durable row unknown
			// for the operator or a later pass.
			report.Errors++
			r.Logger.Warn("plugin action could not be resolved", "task", task.ID, "err", resolveErr)
		default:
			switch settled.State {
			case StateSucceeded:
				report.Resolved++
			case StatePending:
				report.Requeued++
			case StateFailed:
				report.Failed++
			default:
				report.Deferred++
			}
		}
	}
	pending, err := r.Store.ListByState(ctx, r.TenantID, StatePending, 200)
	if err != nil {
		return report, err
	}
	for _, task := range pending {
		if task.Attempts < r.MaxAttempts {
			continue
		}
		failed, failErr := r.Store.Fail(ctx, r.TenantID, task.ID, "attempts_exhausted",
			"the task exceeded its retry budget without a stored outcome")
		if failErr != nil {
			report.Errors++
			r.Logger.Warn("plugin action attempts-exhausted failure", "task", task.ID, "err", failErr)
			continue
		}
		report.Failed++
		r.Logger.Warn("plugin action attempts exhausted", "task", failed.ID, "plugin", failed.PluginID)
	}
	return report, nil
}

// ResultJSON decodes a stored result for callers that need a typed value.
func ResultJSON(raw json.RawMessage) (any, error) {
	var value any
	if len(raw) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("pluginaction: result is not valid JSON: %w", err)
	}
	return value, nil
}
