package harnessext

import (
	"context"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/provider"
)

// StreamTee is the partial producer: it wraps the provider stream of a run and
// republishes its text/thinking deltas on the in-process hub while forwarding
// every event to the loop unchanged.
//
// Invariants:
//   - transport-only: nothing is persisted, and the loop sees the exact event
//     sequence (and the exact terminal result) it would have seen without the
//     tee;
//   - scope-bound: the run context carries the RunScope (RunControl.BeginRun
//     installs it), so a delta is published to the right session or not at all;
//   - non-blocking producers: a slow subscriber drops frames (PartialHub), so
//     model latency never depends on a UI consumer;
//   - cancellation is forwarding-honest: a cancelled request ends both streams;
//   - the tee does NOT own the snapshot's lifetime. The model stream's end
//     only closes the forwarded stream; the runner's settled hook clears the
//     preview after the run exits, i.e. after no further assistant.message can
//     be committed.
func StreamTee(base provider.StreamFn, hub *PartialHub) provider.StreamFn {
	if base == nil || hub == nil {
		return base
	}
	return func(ctx context.Context, model string, llm provider.LlmContext, cfg provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		scope, hasScope := RunScopeFromContext(ctx)
		if !hasScope {
			// A run that did not register with RunControl has no session to
			// attribute frames to; the request is served untouched.
			return base(ctx, model, llm, cfg)
		}
		upstream, err := base(ctx, model, llm, cfg)
		if err != nil {
			return nil, err
		}
		// A legitimate new model stream for the session lifts a released
		// tombstone and takes a stream token: the token tags this request's
		// frames so the commit observer can tell its draft from the next
		// message's live draft when a late callback arrives (issue #123 P1b),
		// and its end releases the token so the commit drops the draft even if
		// the provider's final text diverged from the streamed one.
		token := hub.BeginStream(scope.TenantID, scope.SessionID)
		out := provider.NewAssistantMessageEventStream(16)
		go func() {
			// The token is released when the provider stream really ends, and
			// BEFORE the terminal event is forwarded: the loop returns on
			// StreamDoneEvent/StreamErrorEvent as soon as it reads that event
			// and the runner may commit before this goroutine reaches its
			// defers. Releasing the token before out.Emit gives the commit a
			// strict happens-before: CommitMessage sees the producer stream as
			// finished and drops the draft even when the provider rewrote the
			// final text, so a divergent draft can never be served as a preview
			// beside the committed paragraph (issue #759; review P2-1). The
			// deferred release covers the cancel/cancel-error exits where no
			// terminal event is emitted.
			defer out.Close()
			defer hub.EndStream(scope.TenantID, scope.SessionID, token)
			last := map[string]string{}
			for event := range upstream.Events() {
				switch typed := event.(type) {
				case provider.StreamTextEvent:
					publishDeltaForStream(hub, scope, PartialAssistantDelta, last, messageText(typed.Partial), token)
				case provider.StreamThinkingEvent:
					publishDeltaForStream(hub, scope, "thinking.delta", last, messageThinking(typed.Partial), token)
				case provider.StreamDoneEvent:
					// Terminal event: release the stream token before the loop
					// can observe the message end and the runner commit.
					hub.EndStream(scope.TenantID, scope.SessionID, token)
				case provider.StreamErrorEvent:
					hub.EndStream(scope.TenantID, scope.SessionID, token)
				}
				if err := out.Emit(ctx, event); err != nil {
					return
				}
			}
		}()
		return out, nil
	}
}

// publishDelta computes the suffix a partial message added since the previous
// partial of the same kind. Providers emit cumulative partials, not deltas, so
// the difference is what a token-level consumer wants.
//
// A provider that rewrites the partial (the new text is not an extension of the
// previous one) still gets a frame, marked Replace: the frame carries the whole
// current text rather than a suffix, so a consumer that appended the earlier
// frames replaces its accumulation instead of gluing two drafts together.
func publishDelta(hub *PartialHub, scope RunScope, kind string, last map[string]string, full string) {
	publishDeltaForStream(hub, scope, kind, last, full, 0)
}

// publishDeltaForStream is publishDelta for a provider stream's frames: the
// token marks the draft's producer so a late commit callback spares a newer
// stream's live draft (see PartialHub.CommitMessage).
func publishDeltaForStream(hub *PartialHub, scope RunScope, kind string, last map[string]string, full string, stream uint64) {
	previous := last[kind]
	last[kind] = full
	var delta string
	replace := false
	switch {
	case full == previous:
		return
	case strings.HasPrefix(full, previous):
		delta = full[len(previous):]
	default:
		delta = full
		replace = true
	}
	if delta == "" && !replace {
		return
	}
	// A rewrite to an empty text still publishes (Replace with an empty Delta):
	// it withdraws the provider's draft, and dropping it would make the next
	// delta append to text that no longer exists.
	hub.Publish(scope.TenantID, scope.SessionID, Partial{Type: kind, Delta: delta, Replace: replace, stream: stream})
}

func messageText(message agentcore.AssistantMessage) string {
	var builder strings.Builder
	for _, content := range message.Content {
		if block, ok := content.(agentcore.TextContent); ok {
			builder.WriteString(block.Text)
		}
	}
	return builder.String()
}

func messageThinking(message agentcore.AssistantMessage) string {
	var builder strings.Builder
	for _, content := range message.Content {
		if block, ok := content.(agentcore.ThinkingContent); ok {
			builder.WriteString(block.Thinking)
		}
	}
	return builder.String()
}
