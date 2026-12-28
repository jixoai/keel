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
// running). Verify also took ~150s because per-input answer accounting was
// O(inputs x events), and it shared the soak context (duration+3min), so the
// last sessions failed with `context deadline exceeded`.
//
// The harness therefore:
//   - waits (bounded by -converge-wait) until the DURABLE state of every
//     session converges: no queued/pending/running/canceling Run, no queued
//     session_run_queue row, the newest Run no longer flagged unread, and its
//     read watermark covering the newest user.message;
//   - never reports a timed-out wait as converged: verify records an explicit
//     failure and still audits the leftover state, so a genuinely stuck run
//     cannot be masked by the longer wait;
//   - audits under its own -verify-timeout context, independent of the soak
//     deadline.
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// convergencePollInterval is how often the bounded wait re-reads the durable
// state. It is a variable so tests can exercise the wait without real sleeps.
var convergencePollInterval = 2 * time.Second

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

// runStateSource reads the durable run facts the audit and the convergence
// wait rely on. pgRunState is the production implementation; tests inject a
// scripted fake.
type runStateSource interface {
	// latestRun returns the most recently updated Run's read watermark and
	// pending_input flag for a session.
	latestRun(ctx context.Context, session string) (watermark int64, pending bool, err error)
	// sessionFacts returns one session's convergence facts.
	sessionFacts(ctx context.Context, tenant, session string) (convergenceFacts, error)
}

// pgRunState reads the durable facts through the harness's database pool.
type pgRunState struct {
	pool *pgxpool.Pool
}

func (p pgRunState) latestRun(ctx context.Context, session string) (int64, bool, error) {
	var watermark int64
	var pending bool
	err := p.pool.QueryRow(ctx,
		`SELECT read_watermark, pending_input FROM runs
		 WHERE session_id = $1 ORDER BY updated_at DESC LIMIT 1`, session).
		Scan(&watermark, &pending)
	if err != nil {
		return 0, false, err
	}
	return watermark, pending, nil
}

func (p pgRunState) sessionFacts(ctx context.Context, tenant, session string) (convergenceFacts, error) {
	var f convergenceFacts
	err := p.pool.QueryRow(ctx,
		`SELECT
		   COALESCE((SELECT max(seq) FROM events
		              WHERE tenant_id = $1 AND session_id = $2 AND kind = 'user.message'), 0),
		   COALESCE((SELECT count(*) FROM runs
		              WHERE tenant_id = $1 AND session_id = $2
		                AND status IN ('queued', 'pending', 'running', 'canceling')), 0),
		   COALESCE((SELECT count(*) FROM session_run_queue
		              WHERE tenant_id = $1 AND session_id = $2 AND status = 'queued'), 0),
		   COALESCE((SELECT pending_input FROM runs
		              WHERE tenant_id = $1 AND session_id = $2
		              ORDER BY updated_at DESC LIMIT 1), false),
		   COALESCE((SELECT read_watermark FROM runs
		              WHERE tenant_id = $1 AND session_id = $2
		              ORDER BY updated_at DESC LIMIT 1), 0)`,
		tenant, session).
		Scan(&f.NewestUserSeq, &f.ActiveRuns, &f.QueueRows, &f.LatestPending, &f.LatestWatermark)
	if err != nil {
		return convergenceFacts{}, err
	}
	return f, nil
}

// runStates returns the harness's durable state source (the injected seam in
// tests, the database pool otherwise).
func (h *harness) runStates() runStateSource {
	if h.states != nil {
		return h.states
	}
	return pgRunState{pool: h.pool}
}

// waitForConvergence polls the durable run state until every session has
// converged (see convergenceFacts.converged) or ctx ends. It returns
// converged=true only after a full pass observed EVERY session converged; a
// timeout returns converged=false with an error naming the first unfinished
// session and its counters. A genuinely stuck run never converges, so the wait
// ends in an explicit failure instead of being masked by the longer budget.
func (h *harness) waitForConvergence(ctx context.Context, sessions []*sessionState) (bool, time.Duration, error) {
	start := time.Now()
	state := h.runStates()
	ticker := time.NewTicker(convergencePollInterval)
	defer ticker.Stop()
	for {
		all := true
		firstPending := ""
		var lastErr error
		for _, s := range sessions {
			if err := ctx.Err(); err != nil {
				lastErr = err
				all = false
				break
			}
			facts, err := state.sessionFacts(ctx, s.tenant, s.session)
			if err != nil {
				lastErr = err
				all = false
				break
			}
			if !facts.converged() {
				all = false
				if firstPending == "" {
					firstPending = fmt.Sprintf("session %s: newestInput=%d activeRuns=%d queueRows=%d pendingInput=%t readWatermark=%d",
						shortID(s.session), facts.NewestUserSeq, facts.ActiveRuns, facts.QueueRows,
						facts.LatestPending, facts.LatestWatermark)
				}
			}
		}
		if all {
			return true, time.Since(start), nil
		}
		err := ctx.Err()
		if err == nil {
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-ticker.C:
				continue
			}
		}
		if lastErr != nil && firstPending == "" {
			err = lastErr
		}
		if firstPending != "" {
			err = fmt.Errorf("%w (%s)", err, firstPending)
		}
		return false, time.Since(start), err
	}
}
