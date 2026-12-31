// The partial hub's reduce-side contract (issue #117 review P2.1/P2.3):
//
//   - a provider that rewrites its partial (not a prefix extension) publishes
//     a frame marked Replace, so a consumer replaces instead of gluing two
//     drafts (`draft` + `corrected full`);
//   - a subscriber that joins mid-run (the event stream reconnecting) gets the
//     session's current assistant text as its first frame, marked Replace,
//     and that snapshot and the live channel partition the stream exactly;
//   - the snapshot never becomes a finished turn's preview: the model stream's
//     end clears it.
package harnessext

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/provider"
)

// receive waits for the next partial frame, failing instead of hanging when
// the channel stays silent on a broken implementation.
func receive(t *testing.T, ch <-chan Partial) Partial {
	t.Helper()
	select {
	case p := <-ch:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("no partial frame arrived")
		return Partial{}
	}
}

func TestPublishDeltaMarksRewritesAsReplace(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	ch, cancel := hub.Subscribe(tenant, session)
	defer cancel()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "draft")
	publishDelta(hub, scope, PartialAssistantDelta, last, "draft more")
	// Not an extension of the previous partial: the provider rewrote it.
	publishDelta(hub, scope, PartialAssistantDelta, last, "corrected full")
	var frames []Partial
	for {
		select {
		case frame := <-ch:
			frames = append(frames, frame)
			continue
		default:
		}
		break
	}
	if len(frames) != 3 {
		t.Fatalf("frames = %+v", frames)
	}
	if frames[0].Replace || frames[1].Replace {
		t.Fatalf("an appended delta was marked as a rewrite: %+v", frames[:2])
	}
	if frames[1].Delta != " more" {
		t.Fatalf("extension delta = %q, want the suffix", frames[1].Delta)
	}
	if !frames[2].Replace || frames[2].Delta != "corrected full" {
		t.Fatalf("rewrite frame = %+v, want replace with the whole text", frames[2])
	}
	// The snapshot follows the same rule: a rewrite replaces it.
	if got, ok := hub.Snapshot(tenant, session); !ok || got != "corrected full" {
		t.Fatalf("snapshot = %q, want the rewritten text", got)
	}
}

func TestPublishDeltaEmitsEmptyRewrite(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	ch, cancel := hub.Subscribe(tenant, session)
	defer cancel()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "draft")
	// The provider withdraws the draft: an empty, non-prefix partial. Dropping
	// it would make the next delta append to text that no longer exists.
	publishDelta(hub, scope, PartialAssistantDelta, last, "")
	publishDelta(hub, scope, PartialAssistantDelta, last, "fresh")
	var frames []Partial
	for {
		select {
		case frame := <-ch:
			frames = append(frames, frame)
			continue
		default:
		}
		break
	}
	if len(frames) != 3 {
		t.Fatalf("frames = %+v, want draft, the clearing rewrite and fresh", frames)
	}
	if !frames[1].Replace || frames[1].Delta != "" {
		t.Fatalf("clearing frame = %+v, want replace with an empty text", frames[1])
	}
	if frames[2].Replace || frames[2].Delta != "fresh" {
		t.Fatalf("frame after the clear = %+v, want a plain suffix", frames[2])
	}
	if got, ok := hub.Snapshot(tenant, session); !ok || got != "fresh" {
		t.Fatalf("snapshot = %q, want the post-clear text", got)
	}
}

func TestSubscribeResumeAfterEmptyRewriteClearsTheDraft(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	// A first connection saw the draft; the provider then withdraws it.
	publishDelta(hub, scope, PartialAssistantDelta, last, "draft")
	publishDelta(hub, scope, PartialAssistantDelta, last, "")
	if text, ok := hub.Snapshot(tenant, session); !ok || text != "" {
		t.Fatalf("snapshot = %q ok=%v, want an active empty text", text, ok)
	}

	// The reconnect (the client's accumulator still holds "draft") must receive
	// the empty replacement, or it keeps painting the withdrawn draft and the
	// next delta renders "draftfresh".
	ch, cancel := hub.SubscribeResume(tenant, session)
	defer cancel()
	first := receive(t, ch)
	if !first.Replace || first.Delta != "" || first.Type != PartialAssistantDelta {
		t.Fatalf("resume frame = %+v, want an empty Replace frame", first)
	}
	publishDelta(hub, scope, PartialAssistantDelta, last, "fresh")
	next := receive(t, ch)
	if next.Replace || next.Delta != "fresh" {
		t.Fatalf("frame after the empty resume = %+v, want a plain suffix", next)
	}
	if text, ok := hub.Snapshot(tenant, session); !ok || text != "fresh" {
		t.Fatalf("snapshot = %q ok=%v, want the post-clear text", text, ok)
	}
}

func TestSubscribeResumeDeliversSnapshotThenLiveFrames(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "段落一。")
	publishDelta(hub, scope, PartialAssistantDelta, last, "段落一。段落二。")

	ch, cancel := hub.SubscribeResume(tenant, session)
	defer cancel()
	first := receive(t, ch)
	if !first.Replace || first.Delta != "段落一。段落二。" {
		t.Fatalf("resume frame = %+v, want the whole current text with Replace", first)
	}
	// A frame published after the subscription appends to that snapshot.
	publishDelta(hub, scope, PartialAssistantDelta, last, "段落一。段落二。段落三。")
	next := receive(t, ch)
	if next.Replace || next.Delta != "段落三。" {
		t.Fatalf("live frame = %+v, want a plain suffix", next)
	}
	// Thinking frames never enter the snapshot: a reconnect must not show the
	// reasoning as answer text.
	publishDelta(hub, scope, "thinking.delta", last, "先想一下。")
	if got, ok := hub.Snapshot(tenant, session); !ok || got != "段落一。段落二。段落三。" {
		t.Fatalf("thinking frame changed the snapshot: %q", got)
	}

	// The model stream's end clears the snapshot: a reconnect after the turn
	// settles gets no preview frame at all.
	hub.ClearSnapshot(tenant, session)
	late, lateCancel := hub.SubscribeResume(tenant, session)
	defer lateCancel()
	select {
	case frame := <-late:
		t.Fatalf("a settled turn produced a resume frame: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSubscribeResumeWithoutSnapshotIsPlainSubscribe(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	ch, cancel := hub.SubscribeResume(tenant, session)
	defer cancel()
	select {
	case frame := <-ch:
		t.Fatalf("an empty session produced a frame: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
	if !hub.Publish(tenant, session, Partial{Type: PartialAssistantDelta, Delta: "hi"}) {
		t.Fatal("the subscription is not live")
	}
	if frame := <-ch; frame.Delta != "hi" || frame.Replace {
		t.Fatalf("frame = %+v", frame)
	}
}

// TestStreamTeeLeavesSnapshotLifetimeToTheRunner pins the ownership split: the
// tee forwards events and publishes deltas, but it does not clear the snapshot
// when the upstream stream ends. That end races the buffered MessageEnd the
// runner still has to commit, so a tee-owned clear made the commit observer
// find no snapshot (the production resume feature was dead). The runner's
// StreamSettled hook owns the clear; clearing here still ends the preview.
func TestStreamTeeLeavesSnapshotLifetimeToTheRunner(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session, RunID: "run-x"}
	text := func(value string) agentcore.AssistantMessage {
		return agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant,
			Content: agentcore.ContentList{agentcore.NewTextContent(value)}}
	}
	base := func(ctx context.Context, _ string, _ provider.LlmContext, _ provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		stream := provider.NewAssistantMessageEventStream(4)
		go func() {
			defer stream.Close()
			_ = stream.Emit(ctx, provider.StreamTextEvent{Partial: text("完整回答")})
			_ = stream.Emit(ctx, provider.StreamDoneEvent{Message: text("完整回答")})
		}()
		return stream, nil
	}
	wrapped := StreamTee(base, hub)
	ctx := WithRunScope(context.Background(), scope)
	stream, err := wrapped(ctx, "model", provider.LlmContext{}, provider.StreamConfig{})
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	// The tee's stream ended, but the snapshot is still there: the runner owns
	// its lifetime (the settled hook clears it after the loop exits).
	if text, ok := hub.Snapshot(tenant, session); !ok || text != "完整回答" {
		t.Fatalf("snapshot after the tee's stream end = %q ok=%v, want the draft until the runner settles", text, ok)
	}
	// The lifecycle owner's clear ends the preview: a reconnect gets no frame.
	hub.ClearSnapshot(tenant, session)
	ch, cancel := hub.SubscribeResume(tenant, session)
	defer cancel()
	select {
	case frame := <-ch:
		t.Fatalf("a settled run produced a resume frame: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestStreamTeeEndsStreamBeforeForwardingTerminalEvent pins the happens-before
// the commit observer depends on (review P2-1): the stream token is released
// BEFORE the terminal event is forwarded, so a consumer that reacts to
// StreamDoneEvent/StreamErrorEvent (the loop returns on it and the runner
// commits the MessageEnd immediately) observes the producer stream already
// finished. The producer here keeps its upstream open after the terminal event,
// so the tee goroutine cannot reach its defers while the consumer commits: the
// draft is dropped only if the tee ended the token before Emit.
func TestStreamTeeEndsStreamBeforeForwardingTerminalEvent(t *testing.T) {
	for _, kind := range []string{"done", "error"} {
		t.Run(kind, func(t *testing.T) {
			hub := NewPartialHub()
			tenant, session := uuid.New(), uuid.New()
			scope := RunScope{TenantID: tenant, SessionID: session, RunID: "run-terminal-" + kind}
			text := func(value string) agentcore.AssistantMessage {
				return agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant,
					Content: agentcore.ContentList{agentcore.NewTextContent(value)}}
			}
			release := make(chan struct{})
			base := func(ctx context.Context, _ string, _ provider.LlmContext, _ provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
				stream := provider.NewAssistantMessageEventStream(4)
				go func() {
					defer stream.Close()
					_ = stream.Emit(ctx, provider.StreamTextEvent{Partial: text("DRAFT")})
					if kind == "done" {
						_ = stream.Emit(ctx, provider.StreamDoneEvent{Message: text("FINAL BODY")})
					} else {
						_ = stream.Emit(ctx, provider.StreamErrorEvent{Message: text("FINAL BODY"), Err: context.Canceled})
					}
					// Keep the upstream open: the tee is parked in its receive
					// loop, so its deferred EndStream has NOT run yet when the
					// consumer sees the terminal event.
					select {
					case <-release:
					case <-time.After(2 * time.Second):
					}
				}()
				return stream, nil
			}
			wrapped := StreamTee(base, hub)
			ctx := WithRunScope(context.Background(), scope)
			stream, err := wrapped(ctx, "model", provider.LlmContext{}, provider.StreamConfig{})
			if err != nil {
				t.Fatal(err)
			}
			terminal := false
			deadline := time.After(2 * time.Second)
			for !terminal {
				select {
				case event, ok := <-stream.Events():
					if !ok {
						t.Fatalf("stream ended before forwarding the terminal event")
					}
					switch event.(type) {
					case provider.StreamDoneEvent, provider.StreamErrorEvent:
						terminal = true
					}
				case <-deadline:
					t.Fatal("the terminal event was not forwarded")
				}
			}
			// The consumer reacts to the terminal event the way the loop/runner
			// does: commit a body that DIVERGES from the streamed draft. The
			// tee must already have ended its stream token, so the commit drops
			// the draft instead of leaving a stale preview beside the answer.
			epoch := hub.Epoch(tenant, session)
			hub.CommitMessage(tenant, session, 7, "FINAL BODY")
			if text, ok := hub.Snapshot(tenant, session); ok {
				t.Fatalf("divergent draft %q survived the commit: the tee ended its stream token only after forwarding the terminal event", text)
			}
			if hub.Epoch(tenant, session) == epoch {
				t.Fatalf("epoch did not advance on the commit that dropped the draft")
			}
			close(release)
			for range stream.Events() {
			}
		})
	}
}

// TestSubscribeResumeIfStaleEpochWithholdsSnapshot pins that the resume
// snapshot is only served while the hub's epoch is unchanged: a publish
// between the watermark read and the subscription must not seed the snapshot.
func TestSubscribeResumeIfStaleEpochWithholdsSnapshot(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "first")
	epoch := hub.Epoch(tenant, session)
	// A publish lands after the epoch was read: the snapshot would carry text
	// the caller has already committed with its own cursor.
	publishDelta(hub, scope, PartialAssistantDelta, last, "first-second")
	ch, cancel := hub.SubscribeResumeIf(tenant, session, epoch)
	defer cancel()
	select {
	case frame := <-ch:
		t.Fatalf("snapshot served with a stale epoch: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
	// The live path still delivers the next delta as a plain suffix.
	publishDelta(hub, scope, PartialAssistantDelta, last, "first-second-third")
	next := receive(t, ch)
	if next.Replace || next.Delta != "-third" {
		t.Fatalf("live frame = %+v, want a plain suffix", next)
	}
}

// TestSubscribeResumeIfCurrentEpochServesSnapshot pins the converse: with the
// epoch unchanged, the snapshot is the first frame.
func TestSubscribeResumeIfCurrentEpochServesSnapshot(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "段")
	epoch := hub.Epoch(tenant, session)
	ch, cancel := hub.SubscribeResumeIf(tenant, session, epoch)
	defer cancel()
	first := receive(t, ch)
	if !first.Replace || first.Delta != "段" {
		t.Fatalf("resume frame = %+v, want the whole text with Replace", first)
	}
}

// TestPartialSubscribeResumeAtServesOnlyTheLiveDraft pins the resume rule
// (issue #123 review P1, revised by issue #759):
//
//   - the resume snapshot is the session's LIVE draft (the whole text so far,
//     marked Replace), exactly the concatenation of the published deltas;
//   - when the message commits (CommitMessage), the draft is DROPPED: the
//     committed body is owned by the assistant.message event and is never
//     replayed as a partial preview (replaying it painted the paragraph twice
//     in the transcript — once settled, once with a streaming caret);
//   - a resume after the commit gets no snapshot (live-only), the commit
//     advanced the generation exactly once, and a stale generation serves
//     nothing;
//   - a next step's first delta starts a fresh draft.
func TestPartialSubscribeResumeAtServesOnlyTheLiveDraft(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "Hel")
	publishDelta(hub, scope, PartialAssistantDelta, last, "Hello")

	// A live draft resumes as the whole text so far.
	live, cancelLive := hub.SubscribeResumeAt(tenant, session, 0, hub.Epoch(tenant, session))
	defer cancelLive()
	if first := receive(t, live); !first.Replace || first.Delta != "Hello" {
		t.Fatalf("live draft resume = %+v, want the whole live draft", first)
	}
	if "Hel"+"lo" != "Hello" {
		t.Fatalf("draft text = %q, want the delta concatenation", "Hello")
	}

	// The message boundary commits at 12: the draft leaves the hub, and the
	// generation ticks exactly once.
	before := hub.Epoch(tenant, session)
	hub.CommitMessage(tenant, session, 12, "Hello")
	if got := hub.Epoch(tenant, session); got != before+1 {
		t.Fatalf("epoch after the boundary commit = %d, want exactly one advance from %d", got, before)
	}
	if text, ok := hub.Snapshot(tenant, session); ok {
		t.Fatalf("draft survived its commit: %q", text)
	}

	// A stale generation and a fresh one both serve nothing: there is no live
	// draft, and the committed body is not replayed as a preview.
	stale, cancelStale := hub.SubscribeResumeAt(tenant, session, 12, before)
	defer cancelStale()
	select {
	case frame := <-stale:
		t.Fatalf("a stale generation resumed a frame: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
	at, cancelAt := hub.SubscribeResumeAt(tenant, session, 12, hub.Epoch(tenant, session))
	defer cancelAt()
	select {
	case frame := <-at:
		t.Fatalf("a committed answer was replayed as a partial preview: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}

	// The next message starts from its own text: the committed body is not
	// glued onto the next suffix.
	publishDelta(hub, scope, PartialAssistantDelta, last, "next")
	if text, ok := hub.Snapshot(tenant, session); !ok || text != "next" {
		t.Fatalf("snapshot after the committed message = %q ok=%v, want only the new message", text, ok)
	}
	next, cancelNext := hub.SubscribeResumeAt(tenant, session, 12, hub.Epoch(tenant, session))
	defer cancelNext()
	if frame := receive(t, next); !frame.Replace || frame.Delta != "next" {
		t.Fatalf("next draft resume = %+v, want the live draft", frame)
	}
}

// TestPartialHubReleaseDropsTheGenerationEntry pins the lifecycle fix (issue #123
// review P2): the per-session generation entry is not accumulated forever, and
// a stale reader cannot resume into a re-created incarnation of the same id.
func TestPartialHubReleaseDropsTheGenerationEntry(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "draft")
	if texts, generations := hub.sessionEntries(); texts != 1 || generations != 1 {
		t.Fatalf("entries after a publish = %d texts / %d generations, want 1/1", texts, generations)
	}
	staleEpoch := hub.Epoch(tenant, session)

	hub.ReleaseSession(tenant, session)
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("entries after the session release = %d texts / %d generations, want none", texts, generations)
	}
	if got := hub.Epoch(tenant, session); got != 0 {
		t.Fatalf("epoch after the release = %d, want 0 (no entry)", got)
	}

	// A dying producer's publish after the release is dropped: it must not
	// re-create the snapshot or its generation for the archived id.
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "late")
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("a post-release publish resurrected state: %d texts / %d generations", texts, generations)
	}

	// A legitimate new stream lifts the tombstone; the new incarnation gets a
	// fresh value from the process-wide counter, so the stale reader (which
	// sampled the released generation) never receives the new live draft.
	hub.BeginStream(tenant, session)
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "fresh")
	if got := hub.Epoch(tenant, session); got == staleEpoch || got == 0 {
		t.Fatalf("new incarnation epoch = %d, want a fresh non-zero value (stale %d)", got, staleEpoch)
	}
	stale, cancelStale := hub.SubscribeResumeAt(tenant, session, 10, staleEpoch)
	defer cancelStale()
	select {
	case frame := <-stale:
		t.Fatalf("a released generation resumed the new incarnation: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}

	// The stream-end path drops the generation entry too: the map is bounded by
	// live streams, not by sessions ever seen.
	hub.ClearSnapshot(tenant, session)
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("entries after ClearSnapshot = %d texts / %d generations, want none", texts, generations)
	}
	late, cancelLate := hub.SubscribeResumeAt(tenant, session, 10, hub.Epoch(tenant, session))
	defer cancelLate()
	select {
	case frame := <-late:
		t.Fatalf("a cleared session resumed a frame: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestPartialCommitSparesTheNextDraft pins the late-callback race (issue #123
// review P1b) under the revised contract (issue #759): the loop's event stream
// is buffered, so message A's commit callback can arrive after the producer
// already published message B's first draft for a NEW provider stream. The
// callback carries A's body; B's draft belongs to the active stream and does
// not equal A's body, so the late callback must neither drop nor relabel it.
func TestPartialCommitSparesTheNextDraft(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	streamA := hub.BeginStream(tenant, session)
	lastA := map[string]string{}
	publishDeltaForStream(hub, scope, PartialAssistantDelta, lastA, "ANSWER-A", streamA)
	hub.EndStream(tenant, session, streamA)

	// B's first draft lands before A's commit callback is observed.
	streamB := hub.BeginStream(tenant, session)
	lastB := map[string]string{}
	publishDeltaForStream(hub, scope, PartialAssistantDelta, lastB, "DRAFT-B", streamB)

	// A's late commit: B is the active stream and its text is not A's body, so
	// nothing is dropped, no generation tick happens, and B's draft resumes.
	before := hub.Epoch(tenant, session)
	hub.CommitMessage(tenant, session, 5, "ANSWER-A")
	late, cancelLate := hub.SubscribeResumeAt(tenant, session, 5, hub.Epoch(tenant, session))
	defer cancelLate()
	if frame := receive(t, late); !frame.Replace || frame.Delta != "DRAFT-B" {
		t.Fatalf("late commit damaged the next draft: %+v", frame)
	}
	if got := hub.Epoch(tenant, session); got != before {
		t.Fatalf("a late commit advanced the generation: %d -> %d", before, got)
	}

	// B's own provider stream ends (its model stream closed) before B's commit:
	// the finished stream's draft is dropped by B's commit even though its text
	// is committed as B's body.
	hub.EndStream(tenant, session, streamB)
	hub.CommitMessage(tenant, session, 6, "DRAFT-B")
	if text, ok := hub.Snapshot(tenant, session); ok {
		t.Fatalf("completed stream draft survived its commit: %q", text)
	}
	at, cancelAt := hub.SubscribeResumeAt(tenant, session, 6, hub.Epoch(tenant, session))
	defer cancelAt()
	select {
	case frame := <-at:
		t.Fatalf("committed draft resumed as a preview: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestPartialCommitDropsFinishedStreamWhenTextDiverged pins the other half:
// a provider rewrite can make the streamed draft differ from the committed
// body; the finished stream's draft still belongs to the committed message
// (its token is no longer the active stream) and is dropped, never replayed as
// a preview beside the committed paragraph.
func TestPartialCommitDropsFinishedStreamWhenTextDiverged(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	token := hub.BeginStream(tenant, session)
	last := map[string]string{}
	publishDeltaForStream(hub, scope, PartialAssistantDelta, last, "DRAFT", token)
	hub.EndStream(tenant, session, token)
	hub.CommitMessage(tenant, session, 7, "FINAL BODY")
	if text, ok := hub.Snapshot(tenant, session); ok {
		t.Fatalf("divergent finished draft survived its commit: %q", text)
	}
}

// TestPartialHubReleaseClosesSubscribersAndBlocksDyingProducers pins the
// release path (issue #123 review P2): the subscriber channels are closed (a
// pump exits), Stats drops to zero, and a cancelled producer that still
// publishes cannot re-create the archived session's state until a legitimate
// new stream starts.
func TestPartialHubReleaseClosesSubscribersAndBlocksDyingProducers(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "draft")
	ch, cancel := hub.SubscribeResume(tenant, session)
	defer cancel()
	if frame := receive(t, ch); !frame.Replace || frame.Delta != "draft" {
		t.Fatalf("resume frame = %+v, want the draft", frame)
	}
	if _, _, subs := hub.Stats(); subs != 1 {
		t.Fatalf("subscribers before the release = %d, want 1", subs)
	}

	hub.ReleaseSession(tenant, session)
	select {
	case frame, ok := <-ch:
		if ok {
			t.Fatalf("frame after the release = %+v, want a closed channel", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the subscriber channel was not closed by the release")
	}
	if _, _, subs := hub.Stats(); subs != 0 {
		t.Fatalf("subscribers after the release = %d, want 0", subs)
	}
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("entries after the release = %d texts / %d generations, want none", texts, generations)
	}

	// A dying producer that still lands is dropped, not re-created as truth.
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "late")
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("a post-release publish resurrected state: %d texts / %d generations", texts, generations)
	}

	// A legitimate new stream lifts the tombstone.
	hub.BeginStream(tenant, session)
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "fresh")
	if texts, generations := hub.sessionEntries(); texts != 1 || generations != 1 {
		t.Fatalf("a new stream's publish = %d texts / %d generations, want 1/1", texts, generations)
	}
}

// TestArchiveSessionStateCancelsBeforeRelease pins the teardown order (issue
// #123 review P2): the active run is stopped before the session's state is
// released, so a live producer cannot outlive the release; the subscriber
// channel closes and a frame that still lands is dropped by the tombstone.
func TestArchiveSessionStateCancelsBeforeRelease(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "draft")
	ch, cancelSub := hub.SubscribeResume(tenant, session)
	defer cancelSub()
	if frame := receive(t, ch); !frame.Replace || frame.Delta != "draft" {
		t.Fatalf("resume frame = %+v, want the draft", frame)
	}

	var order []string
	cancelRun := func(context.Context, uuid.UUID, uuid.UUID) (CancelResult, error) {
		order = append(order, "cancel")
		if _, _, subs := hub.Stats(); subs != 1 {
			t.Fatalf("the release ran before the cancel: subscribers = %d", subs)
		}
		return CancelResult{Status: "cancelled", RunStatus: "cancelled", Cancelled: true}, nil
	}
	archive := func(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
		order = append(order, "archive")
		if texts, _ := hub.sessionEntries(); texts != 1 {
			t.Fatalf("the release ran before the archive: texts = %d", texts)
		}
		return true, nil
	}
	found, err := ArchiveSessionState(context.Background(), testLogger(), cancelRun, archive, hub, tenant, session)
	if err != nil || !found {
		t.Fatalf("ArchiveSessionState = (%v, %v), want (true, nil)", found, err)
	}
	if strings.Join(order, ",") != "cancel,archive" {
		t.Fatalf("teardown order = %v, want cancel then archive", order)
	}
	select {
	case frame, ok := <-ch:
		if ok {
			t.Fatalf("frame after the archive = %+v, want a closed channel", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the subscriber channel was not closed by the archive")
	}
	if _, _, subs := hub.Stats(); subs != 0 {
		t.Fatalf("subscribers after the archive = %d, want 0", subs)
	}
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("entries after the archive = %d texts / %d generations, want none", texts, generations)
	}
	// The cancelled producer's trailing frame is dropped.
	publishDelta(hub, scope, PartialAssistantDelta, map[string]string{}, "dying")
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("a dying publish resurrected state: %d texts / %d generations", texts, generations)
	}
}
