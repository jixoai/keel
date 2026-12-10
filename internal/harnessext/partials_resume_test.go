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

// TestStreamTeeEndsPreviewOnStreamEnd is the teardown half: once the model
// stream ends (the tee's goroutine exits), a reconnect must not receive the
// finished answer as a live partial.
func TestStreamTeeEndsPreviewOnStreamEnd(t *testing.T) {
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
	// The stream ended; its goroutine runs the deferred ClearSnapshot when it
	// returns. Wait for the snapshot to disappear rather than assuming the
	// scheduler order.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if text, ok := hub.Snapshot(tenant, session); !ok || text == "" {
			break
		}
		if time.Now().After(deadline) {
			text, _ := hub.Snapshot(tenant, session)
			t.Fatalf("the finished run left a preview snapshot: %q", text)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// A reconnect after that end gets no resume frame.
	ch, cancel := hub.SubscribeResume(tenant, session)
	defer cancel()
	select {
	case frame := <-ch:
		t.Fatalf("a settled run produced a resume frame: %+v", frame)
	case <-time.After(50 * time.Millisecond):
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

// TestPartialSubscribeResumeAtBindsTheDraftToItsBoundary pins the resume/watermark
// pairing rule (issue #123 review P1):
//
//   - a live draft is never served as text: its assistant.message boundary is
//     not committed through the client's watermark yet, so the client gets the
//     id-less empty replacement and the boundary event replays the body;
//   - once the draft's message commits, the text is served only to a client
//     whose watermark already covers that seq;
//   - the committed body is exactly the concatenation of the published
//     deltas, with no duplication and no missing tail.
func TestPartialSubscribeResumeAtBindsTheDraftToItsBoundary(t *testing.T) {
	hub := NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session}
	last := map[string]string{}
	publishDelta(hub, scope, PartialAssistantDelta, last, "Hel")
	publishDelta(hub, scope, PartialAssistantDelta, last, "Hello")

	epoch := hub.Epoch(tenant, session)
	live, cancelLive := hub.SubscribeResumeAt(tenant, session, 0, epoch)
	defer cancelLive()
	if first := receive(t, live); !first.Replace || first.Delta != "" {
		t.Fatalf("live draft resume = %+v, want an empty replacement (its boundary is uncommitted)", first)
	}

	// The message boundary commits at 12. The generation must tick exactly
	// once: a resume that sampled the pre-commit generation is stale, so the
	// handler re-fixes its watermark instead of pairing the new snapshot with
	// the old one.
	before := hub.Epoch(tenant, session)
	hub.CommitMessage(tenant, session, 12)
	if got := hub.Epoch(tenant, session); got != before+1 {
		t.Fatalf("epoch after the boundary commit = %d, want exactly one advance from %d", got, before)
	}
	stale, cancelStale := hub.SubscribeResumeAt(tenant, session, 12, before)
	defer cancelStale()
	select {
	case frame := <-stale:
		t.Fatalf("a stale generation resumed a committed message: %+v", frame)
	case <-time.After(50 * time.Millisecond):
	}

	// A watermark below the boundary gets no text: the boundary event that
	// carries the same body is still in the client's future.
	behind, cancelBehind := hub.SubscribeResumeAt(tenant, session, 11, hub.Epoch(tenant, session))
	defer cancelBehind()
	if frame := receive(t, behind); !frame.Replace || frame.Delta != "" {
		t.Fatalf("resume below the boundary = %+v, want an empty replacement", frame)
	}

	// A watermark at or past the boundary may receive the committed body; the
	// text is exactly the concatenation of the published deltas, with no
	// duplication and no missing tail.
	at, cancelAt := hub.SubscribeResumeAt(tenant, session, 12, hub.Epoch(tenant, session))
	defer cancelAt()
	frame := receive(t, at)
	if !frame.Replace || frame.Delta != "Hello" {
		t.Fatalf("resume at the boundary = %+v, want the whole committed text", frame)
	}
	if "Hel"+"lo" != frame.Delta {
		t.Fatalf("resume text = %q, want the delta concatenation", frame.Delta)
	}

	// The next message starts from its own text: the committed body is not
	// glued onto the next suffix, and it is withheld until its own boundary is
	// committed (the replayed boundary carries it).
	publishDelta(hub, scope, PartialAssistantDelta, last, "next")
	if text, ok := hub.Snapshot(tenant, session); !ok || text != "next" {
		t.Fatalf("snapshot after the committed message = %q ok=%v, want only the new message", text, ok)
	}
	next, cancelNext := hub.SubscribeResumeAt(tenant, session, 12, hub.Epoch(tenant, session))
	defer cancelNext()
	if frame := receive(t, next); !frame.Replace || frame.Delta != "" {
		t.Fatalf("next draft resume = %+v, want an empty replacement", frame)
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

	// A new incarnation gets a fresh value from the process-wide counter, so
	// the stale reader can never match it. The text is withheld (empty
	// replacement, not a draft for the stale cursor).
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
