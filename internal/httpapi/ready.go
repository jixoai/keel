// Readiness and liveness probes. Liveness (/v1/live) only proves the process
// and HTTP stack are up and never touches a store; readiness (/v1/ready) proves
// the core store is reachable and the schema this binary expects is present, so
// a load balancer can remove an instance before it serves errors.
//
// The readiness store probe is expensive under load (it reads the catalog), so
// a successful result is cached for a very short TTL and concurrent requests
// share one in-flight probe (singleflight). A failure is cached only for a
// much shorter window, so a real outage is never masked while a burst of
// consecutive failures still collapses onto one probe.

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/store"
)

// ReadyChecker verifies downstream dependencies. store.Store implements it; the
// handler uses ProbeReady when the checker provides it and falls back to the
// boolean CheckReady otherwise.
type ReadyChecker interface {
	CheckReady(ctx context.Context) error
}

// readyProber is the richer checker seam: it reports which step failed and how
// long each step took. store.Store implements it.
type readyProber interface {
	ProbeReady(ctx context.Context) store.ReadyReport
}

// Readiness cache windows. The success TTL is deliberately 1-2s: long enough to
// absorb an orchestrator's probe burst and a slow catalog read, short enough
// that a schema that appears or a database that starts failing is visible
// within a probe period. A failure is cached at most 200ms so a burst of
// concurrent failing probes still collapses, but a real outage is never masked.
const (
	readySuccessTTL = 1500 * time.Millisecond
	readyFailureTTL = 200 * time.Millisecond
	// readyTimeout bounds one real probe; it must stay shorter than a typical
	// orchestrator timeout (1-3s) even though the probe is now parallel.
	readyTimeout = 2 * time.Second
)

// ReadyMetrics is the observability seam. Nil disables reporting.
type ReadyMetrics interface {
	// Probe records one probe duration. probe is ping|schema|migration|total.
	// Only steps the probe actually timed are reported (store.ReadyReport
	// carries that list); a step that never ran is never published as a zero.
	Probe(probe string, d time.Duration)
	// Cached records how one /v1/ready request was answered: hit|miss|shared|stale.
	Cached(result string)
}

// readyProbe caches readiness results and collapses concurrent misses into one
// in-flight probe.
type readyProbe struct {
	checker ReadyChecker
	metrics ReadyMetrics
	// now is the clock seam: tests substitute a fake clock so the exact TTL
	// windows are asserted without sleeping.
	now func() time.Time

	mu     sync.Mutex
	cached store.ReadyReport
	valid  bool
	until  time.Time

	inflight *readyInflight
}

// readyInflight is one in-flight probe. done closes when the probe finished;
// result is read after done.
type readyInflight struct {
	done   chan struct{}
	result store.ReadyReport
}

// newReadyProbe builds the probe cache. now may be nil (wall clock).
func newReadyProbe(checker ReadyChecker, metrics ReadyMetrics, now func() time.Time) *readyProbe {
	if now == nil {
		now = time.Now
	}
	return &readyProbe{checker: checker, metrics: metrics, now: now}
}

// probe returns the readiness report, serving a cached success inside its TTL,
// a cached failure inside its short window, or the result of the single
// in-flight probe.
func (p *readyProbe) probe(ctx context.Context) (result store.ReadyReport) {
	if p == nil || p.checker == nil {
		return store.ReadyReport{State: store.ReadyOK}
	}
	p.mu.Lock()
	now := p.now()
	if p.valid && now.Before(p.until) {
		result := p.cached
		p.mu.Unlock()
		p.recordCached("hit")
		return result
	}
	if inflight := p.inflight; inflight != nil {
		p.mu.Unlock()
		select {
		case <-inflight.done:
			// The result came from a probe another request started: count it
			// separately from the request that missed the cache and ran it.
			p.recordCached("shared")
			return inflight.result
		case <-ctx.Done():
			// The caller gave up waiting; answer from the last known result
			// instead of blocking it further. A cold process (no completed
			// probe yet) reports starting: it has not proven readiness, and no
			// step has failed.
			p.recordCached("stale")
			return p.lastResult()
		}
	}
	inflight := &readyInflight{done: make(chan struct{})}
	p.inflight = inflight
	p.mu.Unlock()
	p.recordCached("miss")

	// The probe must outlive the initiating request: a client disconnect must
	// not cancel the one probe every other waiter depends on.
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readyTimeout)
	defer cancel()
	// A panic anywhere below must still publish a result, clear the singleflight
	// slot and wake every waiter. Without this defer a panicking checker (a
	// public seam, and sqliteBackend.probeReady dereferences a handle) would
	// leave the slot set forever: /v1/ready would wedge while the process kept
	// accepting connections, and every later request would leak a waiter.
	defer func() {
		if r := recover(); r != nil {
			result = panicReport(r)
		}
		p.finish(inflight, result)
	}()
	result = p.runProbe(probeCtx)
	return result
}

// runProbe calls the richer probe when the checker provides one, otherwise the
// boolean CheckReady (still reporting the measured total).
func (p *readyProbe) runProbe(ctx context.Context) store.ReadyReport {
	started := p.now()
	if prober, ok := p.checker.(readyProber); ok {
		return prober.ProbeReady(ctx)
	}
	err := p.checker.CheckReady(ctx)
	report := store.ReadyReport{
		State:     store.ReadyOK,
		Durations: store.ReadyDurations{Total: p.now().Sub(started)},
		Measured:  []store.ReadyStep{store.ReadyStepTotal},
	}
	if err != nil {
		report.State = store.ReadyPing
		report.Err = err
	}
	return report
}

// finish publishes the probe result and clears the singleflight slot. The cache
// publish and the waiter wakeup happen before any metric is recorded: the
// metric seam must never be able to keep waiters blocked.
func (p *readyProbe) finish(inflight *readyInflight, result store.ReadyReport) {
	p.mu.Lock()
	now := p.now()
	p.cached = result
	p.valid = true
	if result.Ready() {
		p.until = now.Add(readySuccessTTL)
	} else {
		// A failure is cached for at most the short window: a real outage is
		// reported on the next request once that window passes, while a burst
		// still collapses onto one probe.
		p.until = now.Add(readyFailureTTL)
	}
	if p.inflight == inflight {
		p.inflight = nil
	}
	p.mu.Unlock()
	inflight.result = result
	close(inflight.done)
	// Metrics last, and guarded: a panicking metrics seam must not turn into a
	// second panic that escapes the probe's deferred recover (the waiters are
	// already released above).
	if p.metrics != nil {
		func() {
			defer func() { _ = recover() }()
			for _, step := range result.Measured {
				duration, ok := result.DurationOf(step)
				if !ok {
					continue
				}
				p.metrics.Probe(string(step), duration)
			}
		}()
	}
}

// lastResult returns the most recent completed result, or a conservative
// not-ready answer when nothing has completed yet.
func (p *readyProbe) lastResult() store.ReadyReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.valid {
		return p.cached
	}
	return store.ReadyReport{State: store.ReadyStarting, Err: errProbePending}
}

// panicReport turns a recovered panic value into the reported failure. The
// process keeps running (an HTTP handler panic would otherwise take the
// connection and be logged as an internal error); the state is `internal`
// because the bug is in the checker, not in the database.
func panicReport(value any) store.ReadyReport {
	return store.ReadyReport{
		State: store.ReadyInternal,
		Err:   fmt.Errorf("%w: %v", errProbePanicked, value),
	}
}

var errProbePending = probePendingError{}

type probePendingError struct{}

func (probePendingError) Error() string { return "readiness probe is still running" }

// errProbePanicked marks a recovered checker panic. It is the only error the
// readiness path turns into a response state without a store step behind it.
var errProbePanicked = errors.New("readiness probe panicked")

// recordCached reports one cache outcome. A panicking metrics seam must not
// take down the request (or, on the miss path, leave the singleflight slot
// occupied), so the call is isolated.
func (p *readyProbe) recordCached(result string) {
	if p.metrics == nil {
		return
	}
	defer func() { _ = recover() }()
	p.metrics.Cached(result)
}

// ready serves GET /v1/ready: draining answers 503, a ready store answers 200.
// Every response carries ready_state and durations_ms, including the draining
// and no-store branches; the internal error detail stays in the log.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Drain != nil && s.cfg.Drain.Draining() {
		// No probe runs while draining, so every duration is a measured zero.
		// ready_state names the drain instead of pretending a store step
		// failed.
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"ready":        false,
			"draining":     true,
			"ready_state":  string(store.ReadyDraining),
			"durations_ms": skippedDurations(),
		})
		return
	}
	if s.cfg.Ready == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ready":        true,
			"draining":     false,
			"ready_state":  string(store.ReadyOK),
			"durations_ms": skippedDurations(),
		})
		return
	}
	result := s.readyProbe.probe(r.Context())
	if !result.Ready() {
		// The detail goes to the log, not the response: it can name internal
		// hosts or tables.
		if result.Err != nil {
			s.cfg.Logger.Warn("readiness probe failed", "err", result.Err, "ready_state", result.State)
		}
		w.Header().Set("Retry-After", "1")
		body := readyBody(result)
		body["ready"] = false
		body["draining"] = false
		writeJSON(w, http.StatusServiceUnavailable, body)
		return
	}
	body := readyBody(result)
	body["ready"] = true
	body["draining"] = false
	writeJSON(w, http.StatusOK, body)
}

// live serves GET /v1/live: it proves only that the process and HTTP stack are
// up. It never touches a store, so a database outage cannot make the container
// restart.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"live": true})
}

// readyBody renders the state and durations. Durations are integer
// milliseconds so a client never parses floats and a log line stays compact.
//
// A step the backend did not time separately is null, not zero: PostgreSQL's
// merged catalog query checks tables and migrated columns in one round trip,
// so it has no migration duration of its own; SQLite reads the version ledger
// with a separate PRAGMA and does. `total` is always present.
func readyBody(result store.ReadyReport) map[string]any {
	state := result.State
	if state == "" {
		state = store.ReadyOK
	}
	durations := map[string]any{"total": result.Durations.Total.Milliseconds()}
	recordStep := func(step store.ReadyStep) {
		if duration, ok := result.DurationOf(step); ok {
			durations[string(step)] = duration.Milliseconds()
			return
		}
		durations[string(step)] = nil
	}
	recordStep(store.ReadyStepPing)
	recordStep(store.ReadyStepSchema)
	recordStep(store.ReadyStepMigration)
	return map[string]any{
		"ready_state":  string(state),
		"durations_ms": durations,
	}
}

// skippedDurations is the duration object for a response that did not probe
// anything (draining, or no store wired): every step is a measured zero.
func skippedDurations() map[string]any {
	return map[string]any{
		"ping":      int64(0),
		"schema":    int64(0),
		"migration": int64(0),
		"total":     int64(0),
	}
}
