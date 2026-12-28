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
	// factsErr, when set, is returned by sessionFacts.
	factsErr error
}

func newFakeRunStates(sessions ...string) *fakeRunStates {
	m := map[string][]convergenceFacts{}
	for _, s := range sessions {
		m[s] = nil
	}
	return &fakeRunStates{sessions: m, factCalls: map[string]int{}}
}

func (f *fakeRunStates) script(session string, facts ...convergenceFacts) {
	f.sessions[session] = facts
}

func (f *fakeRunStates) latestRun(_ context.Context, session string) (int64, bool, error) {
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
// failing verdict.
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

func TestWaitForConvergenceReportsStateReadError(t *testing.T) {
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
	if err == nil || !strings.Contains(err.Error(), "database down") {
		t.Fatalf("err = %v, want the state read failure", err)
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

// staticState is a minimal runStateSource answering constant facts.
type staticState struct {
	facts   convergenceFacts
	latestW int64
	latestP bool
}

func (s staticState) latestRun(context.Context, string) (int64, bool, error) {
	return s.latestW, s.latestP, nil
}
func (s staticState) sessionFacts(context.Context, string, string) (convergenceFacts, error) {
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
		states:           staticState{facts: convergenceFacts{}},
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
	h := &harness{
		cfg:     config{mode: "kill"},
		baseURL: srv.URL,
		states: staticState{
			facts:   convergenceFacts{NewestUserSeq: 1, ActiveRuns: 1, LatestPending: true, LatestWatermark: 0},
			latestW: 0, latestP: true,
		},
	}
	sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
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
}

// TestVerifyCountsFinalRepliesLinearly keeps the per-input accounting identical
// after parsing every assistant payload once: a duplicate final reply is still
// counted, a single answer per input still passes, and substring-overlapping
// text labels do not cross-count.
func TestVerifyCountsFinalRepliesLinearly(t *testing.T) {
	mkEvent := func(seq int64, kind, payload string) event {
		return event{Seq: seq, Kind: kind, Payload: json.RawMessage(payload)}
	}
	t.Run("unique answers pass accounting", func(t *testing.T) {
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha"}]}`),
			mkEvent(3, "user.message", `{"text":"beta"}`),
			mkEvent(4, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: beta"}]}`),
		}
		srv := auditStub(t, events, "done")
		h := &harness{cfg: config{mode: "kill"}, baseURL: srv.URL, states: staticState{facts: convergenceFacts{NewestUserSeq: 3, LatestWatermark: 4}, latestW: 4}}
		sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
		res := h.verify(context.Background(), sessions)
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
		srv := auditStub(t, events, "done")
		h := &harness{cfg: config{mode: "kill"}, baseURL: srv.URL, states: staticState{facts: convergenceFacts{NewestUserSeq: 3, LatestWatermark: 5}, latestW: 5}}
		sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
		res := h.verify(context.Background(), sessions)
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
		// "alpha" is a prefix of "alpha2": alpha2's answer contains both texts,
		// so it is after alpha and mentions "alpha", but the old and new
		// algorithms both count it (strings.Contains); the assertion here pins
		// the exact same semantics after the parse-once refactor.
		events := []event{
			mkEvent(1, "user.message", `{"text":"alpha"}`),
			mkEvent(2, "user.message", `{"text":"alpha2"}`),
			mkEvent(3, "assistant.message", `{"content":[{"type":"text","text":"fake provider received: alpha2"}]}`),
		}
		srv := auditStub(t, events, "done")
		h := &harness{cfg: config{mode: "kill"}, baseURL: srv.URL, states: staticState{facts: convergenceFacts{NewestUserSeq: 2, LatestWatermark: 3}, latestW: 3}}
		sessions := []*sessionState{{tenant: "t", session: "abcdefgh-0000-0000-0000-000000000000"}}
		res := h.verify(context.Background(), sessions)
		// Input seq 1 ("alpha") has one final after it (seq 3, contains "alpha").
		// Input seq 2 ("alpha2") has one final after it.
		if res.DuplicateFinalReplies != 0 {
			t.Fatalf("DuplicateFinalReplies = %d, want 0", res.DuplicateFinalReplies)
		}
		if !res.Pass {
			t.Fatalf("verify failed unexpectedly: %v", res.Failures)
		}
	})
}
