//go:build !windows

// Bounded post-soak convergence wait and durable state readers for the chaos
// audit.
//
// The nightly 2026-12-27 failure (jixoai/keel#673) was not a genuinely stuck
// run. On the loaded CI runner the 600s soak posted faster than the 16-slot
// worker could settle, so ~1.8k queued Runs were still draining when the old
// fixed 20s quiet sleep ended and verify started sampling sessions mid-drain:
// the per-session head at that instant was still one of the backlog Runs
// (creation watermark behind the newest input, pending_input=true, status
// running). Verify also took ~150s because per-input answer accounting re-parsed
// every assistant payload for every input, and it shared the soak context
// (duration+3min), so the last sessions failed with `context deadline exceeded`.
//
// The harness therefore:
//   - waits (bounded by -converge-wait) until the DURABLE state of every
//     session converges: no queued/pending/running/canceling Run, no queued
//     session_run_queue row, the newest Run no longer flagged unread, and its
//     read watermark covering the newest user.message;
//   - never reports a timed-out wait as converged: verify records an explicit
//     failure and still audits the leftover state, so a genuinely stuck run
//     cannot be masked by the longer wait; a timeout ALWAYS names the
//     unfinished session and its durable counters (a pre-expired or mid-read
//     context does one final detached observation and keeps the last summary);
//   - audits under its own -verify-timeout context, independent of the soak
//     deadline.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// convergencePollInterval is how often the bounded wait re-reads the durable
// state. It is a variable so tests can exercise the wait without real sleeps.
var convergencePollInterval = 2 * time.Second

// convergenceReadTimeout bounds the detached final observation made after the
// wait context expires, so a timeout error can still name the unfinished
// session and its counters (and a read error is reported with the last known
// facts) without hanging past the wait budget.
var convergenceReadTimeout = 5 * time.Second

// convergenceFacts is one session's durable convergence state read from the
// database (never from HTTP or process memory, so a loaded runtime cannot
// fake progress). The fields mirror what the audit checks, so "converged"
// means the audit's session verdict is final, not merely "not active now".
type convergenceFacts struct {
	// NewestUserSeq is the highest seq of a committed user.message (0 = none).
	NewestUserSeq int64
	// ActiveRuns counts Runs in a non-terminal state (queued, pending,
	// running, canceling).
	ActiveRuns int64
	// QueueRows counts session_run_queue rows still waiting (status queued).
	QueueRows int64
	// LatestPending is the newest updated Run's pending_input flag.
	LatestPending bool
	// LatestWatermark is the newest updated Run's read watermark.
	LatestWatermark int64
}

// converged reports whether this session has nothing left in flight and its
// newest Run covers every committed input. A session with no input yet
// converges trivially; any leftover non-terminal Run, queue row, unread flag,
// or a watermark behind the newest input is NOT converged.
func (f convergenceFacts) converged() bool {
	if f.ActiveRuns > 0 || f.QueueRows > 0 || f.LatestPending {
		return false
	}
	if f.NewestUserSeq > 0 && f.LatestWatermark < f.NewestUserSeq {
		return false
	}
	return true
}

// summary renders this session's durable counters for an error message.
func (f convergenceFacts) summary(session string) string {
	return fmt.Sprintf("session %s: newestInput=%d activeRuns=%d queueRows=%d pendingInput=%t readWatermark=%d",
		shortID(session), f.NewestUserSeq, f.ActiveRuns, f.QueueRows, f.LatestPending, f.LatestWatermark)
}

// runStateSource reads the durable run facts the audit and the convergence
// wait rely on. pgRunState is the production implementation; tests inject a
// scripted fake.
type runStateSource interface {
	// latestRun returns the most recently updated Run's read watermark and
	// pending_input flag for one tenant's session.
	latestRun(ctx context.Context, tenant, session string) (watermark int64, pending bool, err error)
	// sessionFacts returns one session's convergence facts.
	sessionFacts(ctx context.Context, tenant, session string) (convergenceFacts, error)
}

// sqliteRunState reads the durable facts from the SQLite tenant file the
// runtime wrote (the kernel binds only github.com/liustack/sqlite). Runs,
// events and session_run_queue all live in <control>.tenants/<tenant>.db;
// timestamps are integer Unix microseconds.
type sqliteRunState struct {
	audit *sqliteAudit
}

func (s sqliteRunState) tenantDB(tenant string) (*sql.DB, error) {
	if s.audit == nil {
		return nil, fmt.Errorf("sqlite run state: audit reader is not open")
	}
	return s.audit.tenantDB(tenant)
}

func (s sqliteRunState) latestRun(ctx context.Context, tenant, session string) (int64, bool, error) {
	if s.audit == nil {
		return 0, false, fmt.Errorf("sqlite run state: audit reader is not open")
	}
	return s.audit.runReadState(ctx, tenant, session)
}

func (s sqliteRunState) sessionFacts(ctx context.Context, tenant, session string) (convergenceFacts, error) {
	db, err := s.tenantDB(tenant)
	if err != nil {
		return convergenceFacts{}, err
	}
	defer db.Close()
	var f convergenceFacts
	var pending int64
	err = db.QueryRowContext(ctx,
		`SELECT
		   COALESCE((SELECT max(seq) FROM events
		              WHERE tenant_id = ?1 AND session_id = ?2 AND kind = 'user.message'), 0),
		   COALESCE((SELECT count(*) FROM runs
		              WHERE tenant_id = ?1 AND session_id = ?2
		                AND status IN ('queued', 'pending', 'running', 'canceling')), 0),
		   COALESCE((SELECT count(*) FROM session_run_queue
		              WHERE tenant_id = ?1 AND session_id = ?2 AND status = 'queued'), 0),
		   COALESCE((SELECT pending_input FROM runs
		              WHERE tenant_id = ?1 AND session_id = ?2
		              ORDER BY updated_at DESC LIMIT 1), 0),
		   COALESCE((SELECT read_watermark FROM runs
		              WHERE tenant_id = ?1 AND session_id = ?2
		              ORDER BY updated_at DESC LIMIT 1), 0)`,
		tenant, session).
		Scan(&f.NewestUserSeq, &f.ActiveRuns, &f.QueueRows, &pending, &f.LatestWatermark)
	if err != nil {
		return convergenceFacts{}, err
	}
	f.LatestPending = pending != 0
	return f, nil
}

// runStates returns the harness's durable state source (the injected seam in
// tests, the SQLite audit reader otherwise).
func (h *harness) runStates() runStateSource {
	if h.states != nil {
		return h.states
	}
	return sqliteRunState{audit: h.audit}
}

// waitForConvergence polls the durable run state until every session has
// converged (see convergenceFacts.converged) or ctx ends. It returns
// converged=true only after a full pass observed EVERY session converged.
//
// A non-converged return ALWAYS names the unfinished session and its durable
// counters (or, when state reads fail, the wrapped session read error plus the
// last known counters): the summary is hoisted across passes and a final
// observation is made under a detached read budget when ctx expires, so a
// pre-expired context or a read error just before the deadline cannot degrade
// the failure into a bare `context deadline exceeded`. Read errors do not abort
// the wait while the context is still live; it keeps polling until the budget
// ends with the last summary preserved.
func (h *harness) waitForConvergence(ctx context.Context, sessions []*sessionState) (bool, time.Duration, error) {
	start := time.Now()
	state := h.runStates()
	ticker := time.NewTicker(convergencePollInterval)
	defer ticker.Stop()

	lastFacts := make(map[string]convergenceFacts, len(sessions))
	lastSummary := ""
	var lastReadErr error

	// observe runs one full pass. It updates the hoisted last-known facts and
	// returns the first unfinished-session summary (or "" when all converged).
	observe := func(readCtx context.Context) (all bool, summary string, readErr error) {
		all = true
		for _, s := range sessions {
			if err := readCtx.Err(); err != nil {
				all = false
				if readErr == nil {
					readErr = fmt.Errorf("session %s: %w", shortID(s.session), err)
				}
				return
			}
			facts, err := state.sessionFacts(readCtx, s.tenant, s.session)
			if err != nil {
				all = false
				wrapped := fmt.Errorf("session %s: %w", shortID(s.session), err)
				if prev, ok := lastFacts[s.session]; ok {
					wrapped = fmt.Errorf("%w (last known %s)", wrapped, prev.summary(s.session))
				}
				if readErr == nil {
					readErr = wrapped
				}
				if summary == "" {
					if prev, ok := lastFacts[s.session]; ok {
						summary = prev.summary(s.session)
					}
				}
				continue
			}
			lastFacts[s.session] = facts
			if !facts.converged() {
				all = false
				if summary == "" {
					summary = facts.summary(s.session)
				}
			}
		}
		return
	}

	for {
		if ctx.Err() == nil {
			all, summary, readErr := observe(ctx)
			if summary != "" {
				lastSummary = summary
			}
			if readErr != nil {
				lastReadErr = readErr
			}
			if all {
				return true, time.Since(start), nil
			}
			select {
			case <-ctx.Done():
				// fall through to the detached final observation below
			case <-ticker.C:
				continue
			}
		}

		// The wait budget ended. Observe once more under a detached read budget
		// so the returned error always names the unfinished session and its
		// counters even when ctx expired before or between reads. A genuinely
		// stuck run still reads as non-converged here.
		readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(ctx), convergenceReadTimeout)
		all, summary, readErr := observe(readCtx)
		cancelRead()
		if summary != "" {
			lastSummary = summary
		}
		if readErr != nil {
			lastReadErr = readErr
		}
		waited := time.Since(start)
		if all {
			return true, waited, nil
		}
		err := ctx.Err()
		if err == nil {
			err = context.DeadlineExceeded
		}
		if lastReadErr != nil {
			err = fmt.Errorf("%w; last read error: %w", err, lastReadErr)
		}
		if lastSummary != "" {
			err = fmt.Errorf("%w (%s)", err, lastSummary)
		}
		return false, waited, err
	}
}

// postSoakSleep and postSoakNow are seams for testing the post-soak sequence
// (settle floor, independent audit context) without real sleeps or wall-clock
// races.
var (
	postSoakSleep = time.Sleep
	postSoakNow   = time.Now
)

// postSoakAudit is the complete post-soak sequence: a bounded durable
// convergence wait, the -settle quiet-period floor measured from quietStart
// (the moment writers stopped), and the audit under its own -verify-timeout
// context, independent of any soak context. A timed-out convergence wait is
// recorded on the harness and copied onto the result, so verify fails the run.
func (h *harness) postSoakAudit(quietStart time.Time, sessions []*sessionState, verify func(context.Context, []*sessionState) result) result {
	convergeCtx, cancelConverge := context.WithTimeout(context.Background(), h.cfg.convergeWait)
	converged, waited, convergeErr := h.waitForConvergence(convergeCtx, sessions)
	cancelConverge()
	h.convergeTimedOut = !converged
	h.convergeErr = convergeErr
	h.convergeWaited = waited
	if rest := h.cfg.settleFor - postSoakNow().Sub(quietStart); rest > 0 {
		postSoakSleep(rest)
	}
	auditCtx, cancelAudit := context.WithTimeout(context.Background(), h.cfg.verifyTimeout)
	defer cancelAudit()
	result := verify(auditCtx, sessions)
	result.ConvergeTimedOut = h.convergeTimedOut
	result.ConvergeWaitMs = h.convergeWaited.Milliseconds()
	return result
}
