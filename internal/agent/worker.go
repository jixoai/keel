package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/capturepolicy"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// RunObserver is the optional metrics seam of a Worker. It keeps the worker
// free of a metrics implementation; *metrics.Set satisfies it. Attempt metrics
// cover every execution; RunFinished is called only for a committed terminal
// state (done/failed).
type RunObserver interface {
	RunStarted()
	RunAttempt(outcome string, duration time.Duration)
	RunFinished(status string)
	FinishFailed()
	LeaseExpired()
}

// RunMirror reads the legacy run-row mirror (status, attempts, cursor). The
// kernel keeps that mirror in sync inside the same transactions it settles with,
// so it is safe to read, but it is not the write path: leases and run state are
// owned by kernel.LeaseManager. *store.Store satisfies it.
type RunMirror interface {
	GetRun(ctx context.Context, tenantID, sessionID uuid.UUID) (store.Run, error)
}

// LoadoutRef identifies the immutable service loadout a run pinned: the
// snapshot header plus the in-process generation that served it. It is run
// metadata (recorded with the settled run), never a routing input.
type LoadoutRef struct {
	ID         string
	Revision   int64
	Generation int64
	// ConfigHash is the configuration identity derived from (ID, Revision). It
	// is written into run.finished as the attempt's configHash, so the ledger
	// itself answers which configuration the run executed under.
	ConfigHash string
}

// BoundRun is one run's pinned service generation: the loop/coordinator
// instance the run must use, the loadout it pinned, and the reference that
// keeps a retiring generation alive until the attempt settles.
type BoundRun interface {
	// Runner is the loop+coordinator instance of the pinned generation.
	Runner() *Runner
	// Loadout is the snapshot identity recorded with the run.
	Loadout() LoadoutRef
	// Release drops the pin. It is idempotent and must be called when the
	// attempt settles (or is abandoned).
	Release(ctx context.Context) error
}

// LoadoutPinner records the pinned loadout on the claim, the way the handoff
// audit expects it (kernel.Kernel implements it). It is optional: a store
// without run pins simply leaves the metadata to the settle.
type LoadoutPinner interface {
	PinRunLoadout(ctx context.Context, lease kernel.Lease, loadoutID string, revision int64) error
}

// RunBinding pins a service generation for each run. A hosting process that
// assembles its services through a graph supplies this so a run started before
// a reassembly keeps the instances it began with; a run started afterwards
// gets the new generation. Without a binding the worker uses its fixed Runner.
type RunBinding interface {
	Acquire(ctx context.Context) (BoundRun, error)
}

// SettlementObserver is told when an attempt settled or was abandoned. It is
// the placement layer's seam: a settled attempt frees a group slot, so the FIFO
// queue head is promoted now. The duration is the attempt's elapsed time; the
// observer records it as ETA history only for a completed (done) attempt, never
// for an abandoned, failed, cancelled or finish-error path. The observer runs
// after the settle and owns its errors: a failure there must never change the
// run's outcome (the recovery sweep converges).
type SettlementObserver interface {
	RunSettled(ctx context.Context, scope kernel.Scope, status string, duration time.Duration)
}

// DrainGate is the worker's drain seam (internal/handoff's Coordinator
// satisfies it). Claiming() is checked before every claim, so a draining
// runtime stops picking up work without killing the runs already executing;
// RunStarted/RunFinished report the in-flight count so a handoff drain can wait
// for it (bounded by the drain deadline) instead of guessing.
type DrainGate interface {
	Claiming() bool
	RunStarted()
	RunFinished()
}

// RunController is the optional seam that lets an external caller stop a
// locally executing attempt (the product layer's cancel endpoint). The worker
// registers every attempt; the returned context is cancelled by the caller, and
// finish must be called exactly once with the attempt outcome ("done",
// "failed", "cancelled" or "abandoned"). The interface is deliberately one
// method: the kernel side stays unaware of what a cancel means.
type RunController interface {
	BeginRun(parent context.Context, scope kernel.Scope, runID string) (context.Context, func(outcome string))
}

// AttemptRunController is the durable-identity registration extension. A
// controller that implements it receives both the immutable Run id and the
// durable run_attempts id, so a stop can cancel exactly the target attempt (and
// approvals can attribute themselves to the Run, not a random per-attempt
// bookkeeping id). Controllers without it keep the old BeginRun path.
type AttemptRunController interface {
	BeginAttemptRun(parent context.Context, scope kernel.Scope, runID, attemptID string) (context.Context, func(outcome string))
}

// Worker claims runs through the contract kernel and executes them with a
// bounded concurrency. The bound is what keeps 1000 online sessions from
// turning into 1000 simultaneous model streams.
//
// Claim / Renew / Finish / Release are the kernel's lease verbs: store.ClaimRun,
// store.RenewLease and store.FinishRun are retired from the production path
// (they do not take the session lock and do not check the fencing token; the
// deprecated stubs remain only for legacy readers and tests).
type Worker struct {
	// Leases is the kernel lease seam. Required.
	Leases kernel.LeaseManager
	// Runs reads the run-row mirror for logs and metrics only.
	Runs   RunMirror
	Runner *Runner
	// Binding, when set, pins the service generation per run and supplies the
	// loop instance of that generation. Runner is the fallback for hosts that
	// do not assemble services through a graph.
	Binding RunBinding
	// Owner is the runtime identity written into every claim (the fencing owner
	// and the audit trail). It is stable for the lifetime of the process.
	Owner       string
	Concurrency int
	Lease       time.Duration
	Poll        time.Duration
	MaxAttempts int
	Logger      *slog.Logger
	// Metrics, when set, observes claimed/finished/failed runs and expired
	// leases.
	Metrics RunObserver
	// DrainGate, when set, closes the claim path during a drain and reports
	// in-flight runs. Nil keeps the ungated behavior.
	DrainGate DrainGate
	// Control, when set, registers each executing attempt so an external caller
	// can stop it (the product's cancel endpoint). Nil means no cancel seam.
	Control RunController
	// Committer, when set, records the attempt summary as run.finished under the
	// run's lease right before the settle. Nil keeps the worker summary-free.
	Committer kernel.Committer
	// Settlements, when set, observes the end of an attempt (the placement
	// queue's promotion trigger and ETA history). Nil disables the hook; the
	// runtime's recovery sweep still converges a queue left behind.
	Settlements SettlementObserver
}

// NewWorker builds a worker with defaults sized for a 2GB host. leases is the
// contract kernel's lease seam, runs the run-row mirror used for logs/metrics,
// and owner the runtime identity recorded in every claim.
func NewWorker(leases kernel.LeaseManager, runs RunMirror, runner *Runner, owner string, concurrency int, logger *slog.Logger) *Worker {
	if concurrency <= 0 {
		concurrency = 64
	}
	if logger == nil {
		logger = slog.Default()
	}
	if owner == "" {
		hostname, _ := os.Hostname()
		owner = hostname + "-" + strconv.Itoa(os.Getpid())
	}
	lease := 30 * time.Second
	if ms, _ := strconv.Atoi(os.Getenv("KEEL_LEASE_MS")); ms > 0 {
		lease = time.Duration(ms) * time.Millisecond
	}
	return &Worker{
		Leases:      leases,
		Runs:        runs,
		Runner:      runner,
		Owner:       owner,
		Concurrency: concurrency,
		Lease:       lease,
		Poll:        200 * time.Millisecond,
		MaxAttempts: 3,
		Logger:      logger,
	}
}

// Run blocks until ctx is cancelled. Each claim runs in its own goroutine; the
// semaphore is the only queue (the database is the durable queue).
func (w *Worker) Run(ctx context.Context) {
	sem := make(chan struct{}, w.Concurrency)
	ticker := time.NewTicker(w.Poll)
	defer ticker.Stop()
	// slotFreed wakes the claim loop as soon as an attempt returns its slot:
	// waiting for the next Poll tick capped throughput at Concurrency/Poll and
	// left a freed slot idle while runnable work was waiting (jixoai/keel#538).
	slotFreed := make(chan struct{}, 1)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-slotFreed:
		}
		// Drain the claim queue on this tick: Claim takes one run per call, and
		// with one Run per accepted input a session FIFO can hold a long backlog.
		// Claiming only once per Poll tick capped the worker at 1/Poll runs/s
		// regardless of free concurrency slots (jixoai/keel#538). The drain loop
		// stops when nothing is runnable, every slot is busy, the drain gate
		// closes, the context is cancelled, or Claim errors.
	drain:
		for {
			if ctx.Err() != nil {
				return
			}
			// A draining runtime stops claiming new work immediately: the gate is
			// the handoff promise ("the old runtime stops taking work while the new
			// one takes over"). Without this check the drain waits forever on runs
			// the draining process itself keeps starting.
			if w.DrainGate != nil && !w.DrainGate.Claiming() {
				break
			}
			select {
			case sem <- struct{}{}:
			default:
				break drain // all slots busy; do not claim more work
			}
			lease, err := w.Leases.Claim(ctx, w.Owner, w.Lease)
			if err != nil {
				<-sem
				if !errors.Is(err, kernel.ErrNoRunnable) && ctx.Err() == nil {
					w.Logger.Warn("claim run", "err", err)
				}
				break drain
			}
			if lease.Reclaimed {
				w.countLeaseExpired()
			}
			go func(lease kernel.Lease) {
				defer func() {
					select {
					case slotFreed <- struct{}{}:
					default:
					}
				}()
				w.execute(ctx, sem, lease)
			}(lease)
		}
	}
}

func (w *Worker) countLeaseExpired() {
	if w.Metrics != nil {
		w.Metrics.LeaseExpired()
	}
}

// isFenceError reports whether err means the claim is no longer ours: another
// owner claimed the session (stale epoch), the lease expired, or it was
// released. A run that sees this must stop and discard its local results
// instead of retrying — the new owner is responsible for the session.
func isFenceError(err error) bool {
	return errors.Is(err, kernel.ErrStaleEpoch) ||
		errors.Is(err, kernel.ErrLeaseExpired) ||
		errors.Is(err, kernel.ErrLeaseLost)
}

func (w *Worker) execute(ctx context.Context, sem chan struct{}, lease kernel.Lease) {
	defer func() { <-sem }()
	// runID remains the per-attempt bookkeeping id used by the existing
	// run.finished summary (attempt-scoped ownership is a later task). The
	// durable Run/Attempt identities ride the local control seam separately.
	runID := uuid.NewString()
	durableRunID, durableAttemptID := "", ""
	if lease.RunID != uuid.Nil {
		durableRunID = lease.RunID.String()
	}
	if lease.AttemptID != uuid.Nil {
		durableAttemptID = lease.AttemptID.String()
	}
	started := time.Now()
	attempts := w.attemptOf(ctx, lease.Scope)
	if w.Metrics != nil {
		w.Metrics.RunStarted()
	}
	if w.DrainGate != nil {
		w.DrainGate.RunStarted()
		defer w.DrainGate.RunFinished()
	}
	settled := false
	defer func() {
		if w.Metrics != nil && !settled {
			w.Metrics.RunAttempt("abandoned", time.Since(started))
		}
	}()

	// Pin the service generation this run executes under. The run keeps the
	// instances it began with even if the host reassembles services later; a
	// retiring generation stays alive until this attempt settles.
	runner := w.Runner
	var pinned LoadoutRef
	if w.Binding != nil {
		bound, err := w.Binding.Acquire(ctx)
		if err != nil {
			if ctx.Err() != nil {
				w.Logger.Info("run abandoned for shutdown", "run_id", runID,
					"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "attempt", attempts)
				w.releaseAbandoned(lease, time.Since(started))
				return
			}
			settled = true
			w.Logger.Error("pin service loadout", "run_id", runID,
				"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "err", err)
			if finishErr := w.Leases.Finish(ctx, kernel.FinishRequest{
				Lease:       lease,
				Err:         fmt.Errorf("pin service loadout: %w", err),
				MaxAttempts: w.MaxAttempts,
			}); finishErr != nil {
				w.Logger.Warn("finish unpinned run", "run_id", runID, "err", finishErr)
			} else {
				w.notifySettled(ctx, lease.Scope, kernel.RunSummaryFailed, time.Since(started))
			}
			if w.Metrics != nil {
				w.Metrics.RunAttempt("finish_error", time.Since(started))
			}
			return
		}
		// Register the pin release before any later step can abandon: a failed
		// pin (fence or error) must not leak the generation reference either.
		defer func() {
			// Release even when the attempt is abandoned: the pin must not
			// outlive the run, and a retiring generation drains on it.
			if err := bound.Release(context.WithoutCancel(ctx)); err != nil {
				w.Logger.Warn("release service loadout", "run_id", runID, "err", err)
			}
		}()
		runner = bound.Runner()
		pinned = bound.Loadout()
		if pinner, ok := w.Leases.(LoadoutPinner); ok && pinned.ID != "" {
			if err := pinner.PinRunLoadout(ctx, lease, pinned.ID, pinned.Revision); err != nil {
				if isFenceError(err) {
					w.Logger.Info("run abandoned, claim lost while pinning loadout", "run_id", runID,
						"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "err", err)
					w.releaseAbandoned(lease, time.Since(started))
					return
				}
				settled = true
				w.Logger.Error("pin run loadout", "run_id", runID,
					"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "err", err)
				if finishErr := w.Leases.Finish(ctx, kernel.FinishRequest{
					Lease:       lease,
					Err:         fmt.Errorf("pin run loadout: %w", err),
					MaxAttempts: w.MaxAttempts,
				}); finishErr != nil {
					w.Logger.Warn("finish unpinned run", "run_id", runID, "err", finishErr)
				}
				if w.Metrics != nil {
					w.Metrics.RunAttempt("finish_error", time.Since(started))
				}
				return
			}
		}
	}

	// The capture policy is resolved once, at attempt start, and pinned on the
	// tool-execution context below. A configuration rotation therefore affects
	// only later attempts; an in-flight run keeps the policy it began with.
	// Resolving before any tool can execute also makes a mode whose trigger is
	// not wired a typed attempt failure instead of a silently swallowed capture.
	if ctx.Err() != nil {
		// Process shutdown: give the claim back instead of starting work under a
		// policy read that is already racing the shutdown.
		w.releaseAbandoned(lease, time.Since(started))
		return
	}
	capture, captureErr := runner.ResolveCapturePolicy(ctx, lease.Scope)
	if captureErr != nil {
		settled = true
		w.Logger.Error("resolve capture policy", "run_id", runID,
			"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "err", captureErr)
		if finishErr := w.Leases.Finish(ctx, kernel.FinishRequest{
			Lease:       lease,
			Err:         fmt.Errorf("resolve capture policy: %w", captureErr),
			MaxAttempts: w.MaxAttempts,
		}); finishErr != nil {
			w.Logger.Warn("finish run with capture policy failure", "run_id", runID, "err", finishErr)
		}
		if w.Metrics != nil {
			w.Metrics.RunAttempt("finish_error", time.Since(started))
		}
		return
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Register the attempt with the product's cancel seam (optional). The
	// outcome is reported exactly once, when the attempt is done touching the
	// session — settle, abandon or supersede.
	outcome := "abandoned"
	if w.Control != nil {
		var controlled context.Context
		var finishControl func(string)
		if attemptControl, ok := w.Control.(AttemptRunController); ok && durableAttemptID != "" {
			controlled, finishControl = attemptControl.BeginAttemptRun(runCtx, lease.Scope, durableRunID, durableAttemptID)
		} else {
			controlled, finishControl = w.Control.BeginRun(runCtx, lease.Scope, runID)
		}
		if controlled != nil {
			runCtx = controlled
		}
		if finishControl != nil {
			defer func() { finishControl(outcome) }()
		}
	}
	// The durable attempt id rides the run context into every tool execution so
	// tool.started can name the run that produced it (jixoai/keel#524).
	attemptContextID := durableAttemptID
	if attemptContextID == "" {
		attemptContextID = runID
	}
	runCtx = agentcore.WithRunAttempt(runCtx, attemptContextID)
	// The pinned mode travels with the run context into every tool call. The
	// bash backend copies it into the session identity; the workspace provider
	// resolves it at mount time and never re-reads configuration at close time.
	runCtx = capturepolicy.WithCaptureMode(runCtx, capture.Mode)
	// Keep the lease alive while the model/tools run. A crash stops the renewal,
	// so the lease expires and another worker takes over. A rejection means the
	// claim is gone (taken over or expired): stop the run so it cannot write
	// with a stale token.
	//
	// The goroutine is joined before Finish clears the lease: a tick that fires
	// after the settle would renew a lease that Finish just cleared and log a
	// spurious "lease lost, abandoning run" (jixoai/keel#538: 607/652 of the
	// soak's lease-lost lines landed within 200ms after that same attempt
	// settled). Stopping and waiting here keeps the renewer from outliving the
	// ownership it was guarding.
	renewDone := make(chan struct{})
	stopRenew, stopRenewCancel := context.WithCancel(runCtx)
	defer func() {
		// Every exit path (including early shutdown abandons) joins the
		// renewer: it must never outlive the ownership it guards.
		stopRenewCancel()
		<-renewDone
	}()
	go func() {
		defer close(renewDone)
		t := time.NewTicker(w.Lease / 3)
		defer t.Stop()
		for {
			select {
			case <-stopRenew.Done():
				return
			case <-t.C:
				if _, err := w.Leases.Renew(stopRenew, lease, w.Lease); err != nil && stopRenew.Err() == nil {
					if isFenceError(err) {
						w.Logger.Info("lease lost, abandoning run", "run_id", runID,
							"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID,
							"token", lease.Token.String(), "err", err)
						// Cancel the attempt context, not the renewer's own
						// context, so the worker's settle path still runs.
						cancel()
						return
					}
					w.Logger.Warn("renew lease", "run_id", runID,
						"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "err", err)
				}
			}
		}
	}()

	result, runErr := runner.RunAttempt(runCtx, lease)
	// Run-completion capture: the checkpoint mode's one trigger. It runs after
	// the loop has stopped and before run.finished/settle, so the settlement is
	// still fenced by this attempt's live lease. The attempt context may be
	// canceled by the product's cancel seam while the process keeps running; the
	// writes are still facts, so the hook gets a non-canceled context and owns
	// its own deadline. A capture failure is logged, not promoted to a run
	// failure: the file service has already committed its fs.capture_failed fact
	// and the model's work is not invalid because persistence failed.
	if capture.Mode == capturepolicy.CaptureModeCheckpoint && ctx.Err() == nil {
		if err := capture.Checkpoint(context.WithoutCancel(runCtx), lease.Scope, "run:"+runID); err != nil {
			w.Logger.Warn("run completion checkpoint failed", "run_id", runID,
				"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "err", err)
		}
	}
	cursor, readThrough := result.Cursor, result.ReadThrough
	// The run snapshot's configHash comes from the loadout this attempt pinned,
	// not from process memory: the configuration revision is immutable for the
	// generation, so before and after are the same value by construction. This
	// overwrites the runner's static fallback with the authoritative identity.
	if pinned.ConfigHash != "" {
		result.Summary.ConfigHashBefore = pinned.ConfigHash
		result.Summary.ConfigHashAfter = pinned.ConfigHash
	}
	// The capture policy was resolved before any tool ran; record the mode and
	// its source so an audit can tell which document governed this attempt.
	result.Summary.CaptureMode = string(capture.Mode)
	result.Summary.CaptureSource = capture.Source
	// A cancel from the product seam reaches the attempt as a cancelled runCtx
	// (the parent ctx is untouched). It is a deliberate stop, not a failure: the
	// attempt settles through the same policy (unread input re-queues) and the
	// summary says so.
	// A cancel only matters if it actually cut the attempt short: a cancel that
	// lands after the last answer was committed must not rewrite a completed run
	// as cancelled (the runner returned no error, so the work is done and the
	// cancel seam will report the settlement as such).
	cancelled := ctx.Err() == nil && runCtx.Err() != nil && runErr != nil
	if !cancelled && runErr == nil && result.Summary.Status == kernel.RunSummaryFailed {
		// The loop reports a provider failure as a terminal assistant message
		// (stopReason=error), not as a Go error. The attempt failed all the same:
		// settle it through the failure policy so the input is retried and the
		// run row records why.
		runErr = modelTurnFailure(result.Summary.ErrorMessage)
	}
	if ctx.Err() != nil {
		// Process is shutting down: give the claim back instead of recording a
		// failure. Release clears the lease and returns the run to pending, so
		// the next process can claim it immediately (and the tenant's admission
		// slot is returned; leaving the lease to expire would leak it).
		w.Logger.Info("run abandoned for shutdown", "run_id", runID,
			"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID, "attempt", attempts)
		w.releaseAbandoned(lease, time.Since(started))
		return
	}
	elapsed := time.Since(started)
	// The attempt summary is committed under the lease, BEFORE the settle: it is
	// a fact about this attempt (the run row only carries the session-level
	// status), so it cannot be written after the lease is cleared, and a later
	// fence failure cannot make it false. A summary failure never changes the
	// run's terminal state — it only costs observability.
	if cancelled {
		result.Summary.Status = kernel.RunSummaryCancelled
		result.Summary.StopReason = agentcore.StopReasonAborted
	}
	if w.Committer != nil {
		if payload, err := json.Marshal(result.Summary); err != nil {
			w.Logger.Warn("marshal run summary", "run_id", runID, "err", err)
		} else if receipt, err := w.Committer.Commit(ctx, kernel.CommitRequest{
			Scope: lease.Scope, Token: lease.Token, Kind: kernel.KindRunFinished, Payload: payload,
			RunID: runID,
		}); err != nil {
			w.Logger.Warn("commit run summary", "run_id", runID, "err", err)
		} else {
			cursor = receipt.Seq
		}
	}
	// Stop and join the lease renewer before Finish clears the lease. Without
	// the join a tick already in flight can renew after Finish and log a
	// concern that never happened (the attempt owned the lease to the end).
	stopRenewCancel()
	<-renewDone
	if err := w.Leases.Finish(ctx, kernel.FinishRequest{
		Lease: lease,
		// The read-through watermark is what makes input that arrived mid-run
		// re-queue the session: the cursor alone has already been pushed past
		// it by this run's own commits.
		Cursor:      cursor,
		ReadThrough: readThrough,
		Err:         runErr,
		MaxAttempts: w.MaxAttempts,
		// A deliberate stop settles the attempt terminally instead of re-queuing
		// the input it did not answer.
		Cancelled: cancelled,
		// The loadout the run pinned is written with the settle, so an audit
		// can answer which revision/generation finished the run. The kernel
		// fills the fencing epoch from the lease token.
		Loadout: kernel.RunLoadout{ID: pinned.ID, Revision: pinned.Revision, Generation: pinned.Generation},
	}); err != nil {
		settled = true
		if isFenceError(err) {
			// Our lease was taken over (or the run already settled): the
			// result is a no-op. Do not touch terminal metrics.
			if w.Metrics != nil {
				w.Metrics.RunAttempt("abandoned", elapsed)
			}
			w.Logger.Info("run attempt superseded", "run_id", runID,
				"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID,
				"token", lease.Token.String(), "attempt", attempts,
				"duration_ms", elapsed.Milliseconds(), "err", err)
			return
		}
		if w.Metrics != nil {
			w.Metrics.RunAttempt("finish_error", elapsed)
			w.Metrics.FinishFailed()
		}
		w.Logger.Error("finish run", "run_id", runID,
			"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID,
			"duration_ms", elapsed.Milliseconds(), "err", err)
		return
	}
	settled = true
	// The outcome the cancel seam remembers: cancelled is the deliberate stop,
	// a failed attempt is reported as failed, anything else that settled
	// cleanly is done.
	switch {
	case cancelled:
		outcome = kernel.RunSummaryCancelled
	case runErr != nil:
		outcome = kernel.RunSummaryFailed
	default:
		outcome = kernel.RunSummaryDone
	}
	// The settle freed a group slot: tell the placement layer now (FIFO
	// promotion) and hand it the observed duration for the ETA. The committed
	// row status is read for metrics after the hook, because the hook may
	// promote this very session's next input.
	w.notifySettled(ctx, lease.Scope, outcome, elapsed)
	// The kernel settled the run; the run-row mirror carries the committed
	// status (done / pending / failed) for the terminal metrics and the log.
	// A row a newer claim already took over reads as running: that status
	// belongs to the new attempt, not to this one, so it is reported as
	// superseded instead of a bogus "running" attempt.
	status := w.settledStatus(ctx, lease.Scope)
	if status == store.RunRunning {
		status = "superseded"
	}
	if w.Metrics != nil {
		w.Metrics.RunAttempt(status, elapsed)
		if status == store.RunDone || status == store.RunFailed {
			w.Metrics.RunFinished(status)
		}
	}
	level := slog.LevelInfo
	if runErr != nil {
		level = slog.LevelWarn
	}
	w.Logger.Log(ctx, level, "run attempt settled", "run_id", runID,
		"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID,
		"cursor", cursor, "attempt", attempts, "duration_ms", elapsed.Milliseconds(),
		"run_status", status, "token", lease.Token.String(), "err", runErr)
}

// modelTurnFailure converts the loop's terminal error message into the settle's
// error. The message comes from the provider and is recorded on the run row;
// an empty message still fails the attempt.
func modelTurnFailure(message string) error {
	if message == "" {
		return errors.New("agent: the model turn ended in an error")
	}
	return fmt.Errorf("agent: model turn failed: %s", message)
}

// releaseAbandoned returns a claim and its admission slot when an attempt is
// abandoned without a settle (shutdown, or a claim lost while pinning). Release
// is fenced: a stale token fails, but the kernel returns the admission slot
// either way, so repeated abandons cannot starve the tenant's run budget.
// duration is the attempted work (0 when unknown); the observer promotes the
// queue because the slot is free, but does not feed this abandoned duration into
// the ETA average.
func (w *Worker) releaseAbandoned(lease kernel.Lease, duration time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.Leases.Release(ctx, lease); err != nil && !isFenceError(err) {
		w.Logger.Warn("release abandoned run",
			"tenant_id", lease.Scope.TenantID, "session_id", lease.Scope.SessionID,
			"token", lease.Token.String(), "err", err)
	}
	w.notifySettled(ctx, lease.Scope, "abandoned", duration)
}

// notifySettled reports the end of an attempt to the settlement observer. A
// live context is used (the caller may already be shutting down): promotion is
// a short, independent write and the observer owns its errors.
func (w *Worker) notifySettled(ctx context.Context, scope kernel.Scope, status string, duration time.Duration) {
	if w.Settlements == nil {
		return
	}
	w.Settlements.RunSettled(ctx, scope, status, duration)
}

// attemptOf reads the run-row mirror for logging. Best effort: a mirror read
// failure must not affect the run.
func (w *Worker) attemptOf(ctx context.Context, scope kernel.Scope) int {
	if w.Runs == nil {
		return 0
	}
	run, err := w.Runs.GetRun(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return 0
	}
	return run.Attempts
}

// settledStatus reads the committed run status from the mirror for terminal
// metrics. The work itself is settled by the kernel; this read only observes it.
func (w *Worker) settledStatus(ctx context.Context, scope kernel.Scope) string {
	if w.Runs == nil {
		return "unknown"
	}
	run, err := w.Runs.GetRun(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		w.Logger.Warn("read settled run status",
			"tenant_id", scope.TenantID, "session_id", scope.SessionID, "err", err)
		return "unknown"
	}
	return run.Status
}
