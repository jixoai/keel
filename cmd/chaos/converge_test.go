//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeRunStates is a scripted runStateSource. Each session has a queue of
// convergence facts returned in order (the last entry repeats once exhausted);
// latestRun answers the last entry's watermark/pending flag.
type fakeRunStates struct {
	// sessions maps session id -> scripted facts sequence.
	sessions map[string][]convergenceFacts
	// factCalls counts sessionFacts calls per session.
	factCalls map[string]int
	// factsErr, when set, is returned by sessionFacts for every session.
	factsErr error
	// factsErrBySession, when set for a session, is returned only for it.
	factsErrBySession map[string]error
	// latestCalls counts latestRun calls per session.
	latestCalls map[string]int
}

func newFakeRunStates(sessions ...string) *fakeRunStates {
	m := map[string][]convergenceFacts{}
	for _, s := range sessions {
		m[s] = nil
	}
	return &fakeRunStates{sessions: m, factCalls: map[string]int{}, latestCalls: map[string]int{}}
}

func (f *fakeRunStates) script(session string, facts ...convergenceFacts) {
	f.sessions[session] = facts
}

func (f *fakeRunStates) latestRun(_ context.Context, _, session string) (int64, bool, error) {
	f.latestCalls[session]++
	seq := f.sessions[session]
	if len(seq) == 0 {
		return 0, false, nil
	}
	cur := seq[len(seq)-1]
	return cur.LatestWatermark, cur.LatestPending, nil
}

func (f *fakeRunStates) sessionFacts(_ context.Context, _, session string) (convergenceFacts, error) {
	if f.factsErr != nil {
		return convergenceFacts{}, f.factsErr
	}
	if err := f.factsErrBySession[session]; err != nil {
		return convergenceFacts{}, err
	}
	f.factCalls[session]++
	seq := f.sessions[session]
	if len(seq) == 0 {
		return convergenceFacts{}, nil
	}
	i := f.factCalls[session] - 1
	if i >= len(seq) {
		i = len(seq) - 1
	}
	return seq[i], nil
}

func TestConvergenceFactsConverged(t *testing.T) {
	cases := []struct {
		name  string
		facts convergenceFacts
		want  bool
	}{
		{"empty session converges", convergenceFacts{}, true},
		{"fully settled session converges", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 10}, true},
		{"watermark ahead of newest input still converges", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 12}, true},
		{"pending input flag blocks convergence", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 10, LatestPending: true}, false},
		{"watermark behind newest input blocks convergence", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 9}, false},
		{"active run blocks convergence", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 10, ActiveRuns: 1}, false},
		{"queued run blocks convergence", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 10, ActiveRuns: 1}, false},
		{"queued queue row blocks convergence", convergenceFacts{NewestUserSeq: 10, LatestWatermark: 10, QueueRows: 1}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.facts.converged(); got != tc.want {
				t.Fatalf("converged(%+v) = %v, want %v", tc.facts, got, tc.want)
			}
		})
	}
}

// TestWaitForConvergencePollsUntilSettled is the #673 regression: a session
// still draining after the writers stop is polled until its durable state
// settles, instead of sampling mid-drain. The scripted session reports an
// active run twice and then converges; the wait must return converged only
// after the settling pass.
func TestWaitForConvergencePollsUntilSettled(t *testing.T) {
	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	states := newFakeRunStates("11111111-1111-1111-1111-111111111111")
	states.script("11111111-1111-1111-1111-111111111111",
		convergenceFacts{NewestUserSeq: 20, ActiveRuns: 1, LatestPending: true, LatestWatermark: 14},
		convergenceFacts{NewestUserSeq: 20, ActiveRuns: 1, LatestPending: true, LatestWatermark: 17},
		convergenceFacts{NewestUserSeq: 20, ActiveRuns: 0, LatestPending: false, LatestWatermark: 20},
	)
	h := &harness{states: states}
	sessions := []*sessionState{{tenant: "t", session: "11111111-1111-1111-1111-111111111111"}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	converged, waited, err := h.waitForConvergence(ctx, sessions)
	if err != nil {
		t.Fatalf("waitForConvergence returned error: %v", err)
	}
	if !converged {
		t.Fatal("waitForConvergence reported not converged although the scripted state settled")
	}
	if waited <= 0 {
		t.Fatalf("waited = %s, want > 0", waited)
	}
	if calls := states.factCalls["11111111-1111-1111-1111-111111111111"]; calls < 3 {
		t.Fatalf("sessionFacts called %d times, want >= 3 (must not accept a pre-settle sample)", calls)
	}
}

// TestWaitForConvergenceTimeoutNamesStuckSession proves a genuinely stuck run
// is not masked by the longer wait: the wait ends with converged=false and an
// error naming the session and its durable counters, which verify turns into a
// failing verdict. It is deterministic under -race: the final observation runs
// detached from the expired wait context, so the summary is always named.
func TestWaitForConvergenceTimeoutNamesStuckSession(t *testing.T) {
	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	states := newFakeRunStates("22222222-2222-2222-2222-222222222222")
	states.script("22222222-2222-2222-2222-222222222222",
		convergenceFacts{NewestUserSeq: 30, ActiveRuns: 1, LatestPending: true, LatestWatermark: 24},
	)
	h := &harness{states: states}
	sessions := []*sessionState{{tenant: "t", session: "22222222-2222-2222-2222-222222222222"}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	converged, waited, err := h.waitForConvergence(ctx, sessions)
	if converged {
		t.Fatal("waitForConvergence reported converged for a stuck run")
	}
	if err == nil {
		t.Fatal("waitForConvergence returned nil error on timeout")
	}
	if !strings.Contains(err.Error(), "22222222") {
		t.Fatalf("timeout error %q does not name the unfinished session", err)
	}
	if !strings.Contains(err.Error(), "activeRuns=1") {
		t.Fatalf("timeout error %q does not include the durable counters", err)
	}
	if waited <= 0 {
		t.Fatalf("waited = %s, want > 0", waited)
	}
}

// TestWaitForConvergencePreExpiredContextNamesSession is the P1 regression: a
// context that is already expired BEFORE the first poll (the exact window
// where the old code returned a bare "context deadline exceeded") must still
// name the unfinished session and its counters via the detached final
// observation.
func TestWaitForConvergencePreExpiredContextNamesSession(t *testing.T) {
	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	states := newFakeRunStates("44444444-4444-4444-4444-444444444444")
	states.script("44444444-4444-4444-4444-444444444444",
		convergenceFacts{NewestUserSeq: 40, ActiveRuns: 2, LatestPending: true, LatestWatermark: 31},
	)
	h := &harness{states: states}
	sessions := []*sessionState{{tenant: "t", session: "44444444-4444-4444-4444-444444444444"}}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	converged, _, err := h.waitForConvergence(ctx, sessions)
	if converged {
		t.Fatal("waitForConvergence reported converged with a pre-expired context and non-converged state")
	}
	if err == nil {
		t.Fatal("waitForConvergence returned nil error")
	}
	for _, want := range []string{"context deadline exceeded", "44444444", "activeRuns=2", "readWatermark=31"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("pre-expired error %q missing %q", err, want)
		}
	}
}

// TestWaitForConvergenceReadErrorNamesSession proves a state read failure is
// wrapped with the session id, keeps polling until the budget ends, and keeps
// the last known counters when one was observed before the error.
func TestWaitForConvergenceReadErrorNamesSession(t *testing.T) {
	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	t.Run("error names session", func(t *testing.T) {
		states := newFakeRunStates("33333333-3333-3333-3333-333333333333")
		states.factsErr = fmt.Errorf("database down")
		h := &harness{states: states}
		sessions := []*sessionState{{tenant: "t", session: "33333333-3333-3333-3333-333333333333"}}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		converged, _, err := h.waitForConvergence(ctx, sessions)
		if converged {
			t.Fatal("waitForConvergence reported converged on a state read error")
		}
		if err == nil {
			t.Fatal("waitForConvergence returned nil error on a state read error")
		}
		for _, want := range []string{"33333333", "database down"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("read-error error %q missing %q", err, want)
			}
		}
		if calls := states.factCalls["33333333-3333-3333-3333-333333333333"]; calls != 0 {
			t.Fatalf("factCalls = %d, want 0 on persistent error", calls)
		}
	})

	t.Run("last known counters survive a later read error", func(t *testing.T) {
		session := "55555555-5555-5555-5555-555555555555"
		states := newFakeRunStates(session)
		states.script(session,
			convergenceFacts{NewestUserSeq: 50, ActiveRuns: 1, LatestPending: true, LatestWatermark: 44},
		)
		// First poll returns the stuck facts; then reads start failing.
		var calls int
		statesWithLateErr := &lateErrState{fake: states, session: session, failAfterCalls: 1, calls: &calls}
		h := &harness{states: statesWithLateErr}
		sessions := []*sessionState{{tenant: "t", session: session}}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		converged, _, err := h.waitForConvergence(ctx, sessions)
		if converged {
			t.Fatal("waitForConvergence reported converged")
		}
		if err == nil {
			t.Fatal("waitForConvergence returned nil error")
		}
		for _, want := range []string{session[:8], "boom", "activeRuns=1", "readWatermark=44"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("late read error %q missing %q", err, want)
			}
		}
	})
}

// lateErrState returns scripted facts for the first failAfterCalls reads and a
// persistent error afterwards.
type lateErrState struct {
	fake           *fakeRunStates
	session        string
	failAfterCalls int
	calls          *int
}

func (l *lateErrState) latestRun(ctx context.Context, tenant, session string) (int64, bool, error) {
	return l.fake.latestRun(ctx, tenant, session)
}

func (l *lateErrState) sessionFacts(ctx context.Context, tenant, session string) (convergenceFacts, error) {
	*l.calls++
	if *l.calls > l.failAfterCalls {
		return convergenceFacts{}, fmt.Errorf("boom")
	}
	return l.fake.sessionFacts(ctx, tenant, session)
}

// TestWaitForConvergenceStuckWithReadErrorKeepsSummary covers a timeout whose
// final observation fails: the error still carries the last known summary.
func TestWaitForConvergenceStuckWithReadErrorKeepsSummary(t *testing.T) {
	old := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = old }()

	session := "66666666-6666-6666-6666-666666666666"
	states := newFakeRunStates(session)
	states.script(session,
		convergenceFacts{NewestUserSeq: 60, ActiveRuns: 3, LatestPending: true, LatestWatermark: 52},
	)
	var calls int
	state := &lateErrState{fake: states, session: session, failAfterCalls: 1, calls: &calls}
	h := &harness{states: state}
	sessions := []*sessionState{{tenant: "t", session: session}}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	converged, _, err := h.waitForConvergence(ctx, sessions)
	if converged || err == nil {
		t.Fatalf("converged=%v err=%v, want failure", converged, err)
	}
	for _, want := range []string{session[:8], "activeRuns=3", "readWatermark=52"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing last-known %q", err, want)
		}
	}
}

// auditStub serves the two read endpoints verify calls: /events and /run.
func auditStub(t *testing.T, events []event, runStatus string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		after := int64(0)
		if v := r.URL.Query().Get("after"); v != "" {
			_, _ = fmt.Sscanf(v, "%d", &after)
		}
		page := make([]event, 0, len(events))
		for _, ev := range events {
			if ev.Seq > after {
				page = append(page, ev)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"events": page})
	})
	mux.HandleFunc("GET /v1/sessions/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": runStatus})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// staticState is a minimal runStateSource answering constant facts. Every
// call is counted so tests can assert the audit read state from the seam.
type staticState struct {
	facts       convergenceFacts
	latestW     int64
	latestP     bool
	latestCalls int
	tenantSeen  string
}

func (s *staticState) latestRun(_ context.Context, tenant, _ string) (int64, bool, error) {
	s.latestCalls++
	s.tenantSeen = tenant
	return s.latestW, s.latestP, nil
}
func (s *staticState) sessionFacts(context.Context, string, string) (convergenceFacts, error) {
	return s.facts, nil
}

// TestVerifyFailsWhenConvergenceTimedOut proves a timed-out convergence wait is
// an explicit failure even when the events and run status look clean, so a slow
// drain can never be reported as PASS.
func TestVerifyFailsWhenConvergenceTimedOut(t *testing.T) {
	srv := auditStub(t, nil, "done")
	h := &harness{
		cfg:              config{mode: "kill"},
		baseURL:          srv.URL,
		states:           &staticState{facts: convergenceFacts{}},
		convergeTimedOut: true,
		convergeErr:      fmt.Errorf("context deadline exceeded (session abcdefgh: activeRuns=1)"),
		convergeWaited:   5 * time.Minute,
	}
	sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
	res := h.verify(context.Background(), sessions)
	if res.Pass {
		t.Fatal("verify passed although the convergence wait timed out")
	}
	if !res.ConvergeTimedOut {
		t.Fatal("ConvergeTimedOut not set on the result")
	}
	if res.ConvergeWaitMs != (5 * time.Minute).Milliseconds() {
		t.Fatalf("ConvergeWaitMs = %d, want %d", res.ConvergeWaitMs, (5 * time.Minute).Milliseconds())
	}
	found := false
	for _, f := range res.Failures {
		if strings.Contains(f, "convergence wait timed out") {
			found = true
		}
	}
	if !found {
		t.Fatalf("failures %v do not mention the convergence timeout", res.Failures)
	}
}

// TestVerifyStillCatchesStuckRunAndUnreadInput proves the audit itself keeps
// its invariants: a run genuinely left running with unread input still fails
// even without a convergence timeout (the bounded wait must not weaken them).
func TestVerifyStillCatchesStuckRunAndUnreadInput(t *testing.T) {
	events := []event{
		{Seq: 1, Kind: "user.message", Payload: json.RawMessage(`{"text":"alpha"}`)},
	}
	srv := auditStub(t, events, "running")
	state := &staticState{
		facts:   convergenceFacts{NewestUserSeq: 1, ActiveRuns: 1, LatestPending: true, LatestWatermark: 0},
		latestW: 0, latestP: true,
	}
	h := &harness{
		cfg:     config{mode: "kill"},
		baseURL: srv.URL,
		states:  state,
	}
	sessions := []*sessionState{{tenant: "tenant-abc", session: "abcdefgh-0000-0000-0000-000000000000"}}
	res := h.verify(context.Background(), sessions)
	if res.Pass {
		t.Fatal("verify passed for a stuck running run with unread input")
	}
	if res.StuckRuns != 1 {
		t.Fatalf("StuckRuns = %d, want 1", res.StuckRuns)
	}
	if res.UnreadAfterSettle < 2 {
		t.Fatalf("UnreadAfterSettle = %d, want >= 2 (pending flag + watermark behind newest input)", res.UnreadAfterSettle)
	}
	if res.UnansweredNewest != 1 {
		t.Fatalf("UnansweredNewest = %d, want 1", res.UnansweredNewest)
	}
	if state.latestCalls != 1 || state.tenantSeen != "tenant-abc" {
		t.Fatalf("latestRun calls=%d tenant=%q, want 1/tenant-abc (read state must be tenant-scoped)", state.latestCalls, state.tenantSeen)
	}
}

// TestVerifyCountsFinalRepliesLinearly keeps the per-input accounting identical
// after parsing every assistant payload once: a duplicate final reply is still
// counted, a single answer per input still passes, and substring-overlapping
// text labels do not cross-count.
func TestVerifyCountsFinalRepliesLinearly(t *testing.T) {
	mkEvent := func(seq int64, kind, payload string) event {
		return event{Seq: seq, Kind: kind, Payload: json.RawMessage(payload)}
	}
	verifyEvents := func(t *testing.T, events []event, latestW int64) result {
		t.Helper()
		srv := auditStub(t, events, "done")
		h := &harness{
			cfg:     config{mode: "kill"},
			baseURL: srv.URL,
			states:  &staticState{facts: convergenceFacts{NewestUserSeq: latestW, LatestWatermark: latestW}, latestW: latestW},
		}
		sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
		return h.verify(context.Background(), sessions)
	}
	t.Run("unique answers pass accounting", func(t *testing.T) {
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha"}]}`),
			mkEvent(3, "user.message", `{"text":"beta"}`),
			mkEvent(4, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: beta"}]}`),
		}
		res := verifyEvents(t, events, 4)
		if res.DuplicateFinalReplies != 0 || res.UnansweredNewest != 0 {
			t.Fatalf("DuplicateFinalReplies=%d UnansweredNewest=%d, want 0/0", res.DuplicateFinalReplies, res.UnansweredNewest)
		}
		if !res.Pass {
			t.Fatalf("verify failed unexpectedly: %v", res.Failures)
		}
	})
	t.Run("duplicate newest reply is counted", func(t *testing.T) {
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha"}]}`),
			mkEvent(3, "user.message", `{"text":"beta"}`),
			mkEvent(4, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: beta"}]}`),
			mkEvent(5, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: beta"}]}`),
		}
		res := verifyEvents(t, events, 5)
		if res.Pass {
			t.Fatal("verify passed with a duplicated final reply")
		}
		// One extra final for the newest input (duplicate reply) plus finals>users
		// (3 finals vs 2 users) is also counted as a duplicate final.
		if res.DuplicateFinalReplies < 1 {
			t.Fatalf("DuplicateFinalReplies = %d, want >= 1", res.DuplicateFinalReplies)
		}
		if res.UnansweredNewest != 1 {
			t.Fatalf("UnansweredNewest = %d, want 1 (newest input has 2 answers, not 1)", res.UnansweredNewest)
		}
	})
	t.Run("text overlap does not cross count", func(t *testing.T) {
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "user.message", `{"text":"alpha2"}`),
			mkEvent(3, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha2"}]}`),
		}
		res := verifyEvents(t, events, 3)
		if res.DuplicateFinalReplies != 0 {
			t.Fatalf("DuplicateFinalReplies = %d, want 0", res.DuplicateFinalReplies)
		}
		if !res.Pass {
			t.Fatalf("verify failed unexpectedly: %v", res.Failures)
		}
	})
	// P3.2 mutation gap: removing the per-input duplicate loop would leave the
	// earlier tests green because finals>users also fires. Here finals == users
	// (2 and 2), so ONLY the per-input duplicate accounting can catch input 1
	// being answered twice while input 2 is unanswered.
	t.Run("duplicate with finals equal users", func(t *testing.T) {
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha"}]}`),
			mkEvent(3, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha"}]}`),
			mkEvent(4, "user.message", `{"text":"beta"}`),
		}
		res := verifyEvents(t, events, 4)
		if res.Pass {
			t.Fatal("verify passed when input 1 was answered twice and input 2 was unanswered")
		}
		if res.DuplicateFinalReplies != 1 {
			t.Fatalf("DuplicateFinalReplies = %d, want exactly 1 (input 1 twice; finals==users so no finals>users contribution)", res.DuplicateFinalReplies)
		}
		if res.UnansweredNewest != 1 {
			t.Fatalf("UnansweredNewest = %d, want exactly 1 (newest input beta has no answer)", res.UnansweredNewest)
		}
	})
	// P3.2 mutation gap: ignoring afterSeq would count the earlier alpha answer
	// as answering the later alpha input, hiding UnansweredNewest.
	t.Run("earlier matching final does not answer a later input", func(t *testing.T) {
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha"}]}`),
			mkEvent(3, "user.message", `{"text":"alpha"}`),
		}
		res := verifyEvents(t, events, 3)
		if res.Pass {
			t.Fatal("verify passed although the later alpha input has no answer after its seq")
		}
		if res.UnansweredNewest != 1 {
			t.Fatalf("UnansweredNewest = %d, want 1 (the seq-2 final precedes the seq-3 input)", res.UnansweredNewest)
		}
		if res.DuplicateFinalReplies != 0 {
			t.Fatalf("DuplicateFinalReplies = %d, want 0 (seq-2 final must not count for the seq-3 input)", res.DuplicateFinalReplies)
		}
	})
}

// TestPostSoakAuditWiring covers the P2 wiring gap: the post-soak block used
// to be inline in main() and could be replaced by the old
// `time.Sleep(settleFor); verify(soakCtx)` without any test failing.
func TestPostSoakAuditWiring(t *testing.T) {
	oldNow, oldSleep := postSoakNow, postSoakSleep
	defer func() { postSoakNow, postSoakSleep = oldNow, oldSleep }()
	oldInterval := convergencePollInterval
	convergencePollInterval = 2 * time.Millisecond
	defer func() { convergencePollInterval = oldInterval }()

	t.Run("waits for convergence before verify and audits under fresh context", func(t *testing.T) {
		session := "77777777-7777-7777-7777-777777777777"
		states := newFakeRunStates(session)
		states.script(session,
			convergenceFacts{NewestUserSeq: 5, ActiveRuns: 1, LatestPending: true, LatestWatermark: 3},
			convergenceFacts{NewestUserSeq: 5, LatestWatermark: 5},
		)
		h := &harness{
			cfg:    config{mode: "kill", settleFor: 20 * time.Second, convergeWait: time.Second, verifyTimeout: 7 * time.Second},
			states: states,
		}
		sessions := []*sessionState{{tenant: "t", session: session}}

		// Pin the clock: quietStart is 25s in the past, so the settle floor is
		// already elapsed and no sleep should happen.
		quietStart := time.Unix(1000, 0)
		postSoakNow = func() time.Time { return quietStart.Add(25 * time.Second) }
		var slept time.Duration
		postSoakSleep = func(d time.Duration) { slept += d }

		var (
			verifyCalls int
			ctxDeadline time.Time
			ctxErr      error
			callsAtVer  int
		)
		res := h.postSoakAudit(quietStart, sessions, func(ctx context.Context, got []*sessionState) result {
			verifyCalls++
			ctxDeadline, _ = ctx.Deadline()
			ctxErr = ctx.Err()
			callsAtVer = states.factCalls[session]
			return result{Pass: true}
		})
		if verifyCalls != 1 {
			t.Fatalf("verify calls = %d, want 1", verifyCalls)
		}
		if callsAtVer < 2 {
			t.Fatalf("convergence polls before verify = %d, want >= 2 (verify must run AFTER convergence)", callsAtVer)
		}
		if ctxErr != nil {
			t.Fatalf("audit context already done: %v", ctxErr)
		}
		if deadline := time.Until(ctxDeadline); deadline <= 0 || deadline > 7*time.Second {
			t.Fatalf("audit deadline = %s from now, want a fresh ~7s verifyTimeout context (not the soak context)", deadline)
		}
		if slept != 0 {
			t.Fatalf("slept = %s, want 0 when settle floor already elapsed", slept)
		}
		if res.ConvergeTimedOut || !res.Pass {
			t.Fatalf("result convergeTimedOut=%v pass=%v, want false/true", res.ConvergeTimedOut, res.Pass)
		}
	})

	t.Run("settle floor clamps elapsed quiet time", func(t *testing.T) {
		session := "88888888-8888-8888-8888-888888888888"
		states := newFakeRunStates(session)
		h := &harness{
			cfg:    config{mode: "kill", settleFor: 20 * time.Second, convergeWait: time.Second, verifyTimeout: time.Second},
			states: states,
		}
		sessions := []*sessionState{{tenant: "t", session: session}}

		quietStart := time.Unix(1000, 0)
		postSoakNow = func() time.Time { return quietStart.Add(4 * time.Second) }
		var slept time.Duration
		postSoakSleep = func(d time.Duration) { slept += d }
		res := h.postSoakAudit(quietStart, sessions, func(context.Context, []*sessionState) result {
			return result{Pass: true}
		})
		if slept != 16*time.Second {
			t.Fatalf("slept = %s, want 16s (settleFor 20s - 4s elapsed since quietStart)", slept)
		}
		if !res.Pass {
			t.Fatalf("result = %+v, want pass", res)
		}
	})

	t.Run("convergence timeout propagates to the result and fails verify", func(t *testing.T) {
		session := "99999999-9999-9999-9999-999999999999"
		states := newFakeRunStates(session)
		states.script(session, convergenceFacts{NewestUserSeq: 9, ActiveRuns: 1, LatestPending: true, LatestWatermark: 6})
		h := &harness{
			cfg:    config{mode: "kill", settleFor: 0, convergeWait: 20 * time.Millisecond, verifyTimeout: time.Second},
			states: states,
		}
		sessions := []*sessionState{{tenant: "t", session: session}}
		postSoakNow = func() time.Time { return time.Unix(1000, 0) }
		postSoakSleep = func(time.Duration) {}
		res := h.postSoakAudit(time.Unix(1000, 0), sessions, func(context.Context, []*sessionState) result {
			// Simulate verify using the harness flags: the timeout must be read.
			r := result{Pass: true}
			if h.convergeTimedOut {
				r.Pass = false
				r.Failures = append(r.Failures, "convergence wait timed out")
			}
			return r
		})
		if res.ConvergeTimedOut != true {
			t.Fatalf("result.ConvergeTimedOut = %v, want true", res.ConvergeTimedOut)
		}
		if res.Pass {
			t.Fatal("result passed although the convergence wait timed out")
		}
		if res.ConvergeWaitMs < 20 {
			t.Fatalf("ConvergeWaitMs = %d, want >= 20", res.ConvergeWaitMs)
		}
	})

	t.Run("sub-millisecond wait still reports convergeWaitMs field", func(t *testing.T) {
		// The JSON tag has no omitempty: 0 must be present in the result JSON.
		session := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		h := &harness{cfg: config{mode: "kill"}, states: newFakeRunStates(session)}
		sessions := []*sessionState{{tenant: "t", session: session}}
		postSoakNow = func() time.Time { return time.Unix(1000, 0) }
		postSoakSleep = func(time.Duration) {}
		res := h.postSoakAudit(time.Unix(1000, 0), sessions, func(context.Context, []*sessionState) result {
			return result{Pass: true}
		})
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if !strings.Contains(string(raw), `"convergeWaitMs":`) {
			t.Fatalf("result JSON %s omits convergeWaitMs (must always be reported)", raw)
		}
	})
}

// TestVerifyPassesAfterConvergedState proves the full post-soak + verify path
// is green on a converged session (so the wiring test cannot pass by always
// failing).
func TestVerifyPassesAfterConvergedState(t *testing.T) {
	events := []event{
		{Seq: 1, Kind: "user.message", Payload: json.RawMessage(`{"text":"alpha"}`)},
		{Seq: 2, Kind: "assistant.message", Payload: json.RawMessage(`{"content":[{"type":"text","text":"fake provider received: alpha"}]}`)},
	}
	srv := auditStub(t, events, "done")
	h := &harness{
		cfg:     config{mode: "kill", settleFor: 0, convergeWait: time.Second, verifyTimeout: time.Second},
		baseURL: srv.URL,
		states:  &staticState{facts: convergenceFacts{NewestUserSeq: 1, LatestWatermark: 2}, latestW: 2},
	}
	sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
	oldNow, oldSleep := postSoakNow, postSoakSleep
	defer func() { postSoakNow, postSoakSleep = oldNow, oldSleep }()
	postSoakNow = func() time.Time { return time.Unix(1000, 0) }
	postSoakSleep = func(time.Duration) {}
	res := h.postSoakAudit(time.Unix(1000, 0), sessions, h.verify)
	if !res.Pass {
		t.Fatalf("postSoakAudit + verify failed on a converged session: %v", res.Failures)
	}
}
