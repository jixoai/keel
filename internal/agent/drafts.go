package agent

// Durable incremental streaming write (issue #680).
//
// While a model response streams, the runner persists its text/thinking/tool
// output as bounded draft chunks (≤ draftChunkBytes each) through the kernel's
// DraftStore seam. The draft is recovery evidence only: it is never read into
// the model context, the transcript, a checkpoint or SSE replay. When the
// assistant.message commits (MessageEndEvent), the attempt's drafts are
// deleted — the committed message is the only visible truth ("提交即可见").
// A later attempt starts by discarding drafts of any stale attempt (a process
// that died mid-stream leaves rows that are never resumed as visible text), and
// a per-session byte cap (DefaultDraftMaxBytes) bounds storage.
//
// Draft persistence is strictly best-effort: a store failure logs once and
// disables drafting for that attempt; it never blocks or fails the model
// stream.

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
)

// draftChunkBytes bounds one persisted draft chunk.
const draftChunkBytes = 64 << 10

// draftWriteTimeout bounds one draft write so the consumer loop is never held
// hostage by a slow store.
const draftWriteTimeout = 2 * time.Second

// attemptDraftID names the draft attempt: the durable attempt id when the
// lease carries one, otherwise the fencing token identity (unique per claim).
func attemptDraftID(lease kernel.Lease) string {
	if lease.AttemptID.String() != "" && lease.AttemptID != (kernel.Lease{}).AttemptID {
		return lease.AttemptID.String()
	}
	return lease.Token.String()
}

// draftWriter persists one attempt's streaming chunks.
type draftWriter struct {
	store     kernel.DraftStore
	scope     kernel.Scope
	attemptID string
	maxBytes  int64
	logger    *slog.Logger

	seq       int64
	last      map[string]string
	disabled  bool
	warned    bool
	bytesSent int64
}

func (r *Runner) newDraftWriter(lease kernel.Lease) *draftWriter {
	if r == nil || r.Drafts == nil {
		return nil
	}
	maxBytes := r.DraftMaxBytes
	if maxBytes <= 0 {
		maxBytes = kernel.DefaultDraftMaxBytes
	}
	return &draftWriter{
		store:     r.Drafts,
		scope:     lease.Scope,
		attemptID: attemptDraftID(lease),
		maxBytes:  maxBytes,
		logger:    r.Logger,
		last:      map[string]string{},
	}
}

// begin discards stale attempts' drafts and enforces the per-session cap.
func (d *draftWriter) begin(ctx context.Context) {
	if d == nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), draftWriteTimeout)
	defer cancel()
	if _, err := d.store.DeleteDraftAttemptsExcept(writeCtx, d.scope, d.attemptID); err != nil {
		d.warn("discard stale drafts", err)
		return
	}
	if _, err := d.store.PruneDrafts(writeCtx, d.scope, d.maxBytes); err != nil {
		d.warn("prune drafts", err)
	}
}

// observe inspects one loop event and persists any streamed delta.
func (d *draftWriter) observe(ctx context.Context, ev agentcore.AgentEvent) {
	if d == nil || d.disabled {
		return
	}
	switch e := ev.(type) {
	case agentcore.MessageUpdateEvent:
		partial, ok := e.Message.(agentcore.AssistantMessage)
		if !ok {
			return
		}
		if text := draftAssistantText(partial); text != "" {
			d.appendDelta(ctx, "text", text)
		}
		if thinking := draftAssistantThinking(partial); thinking != "" {
			d.appendDelta(ctx, "thinking", thinking)
		}
	case agentcore.ToolExecutionUpdateEvent:
		if text := ContentText(e.PartialResult.Content); text != "" {
			d.appendDeltaKey(ctx, "tool:"+e.ToolCallID, "tool", text)
		}
	}
}

// finalizeCommitted clears the attempt's drafts once an assistant message has
// been committed: the committed fact supersedes every partial frame.
func (d *draftWriter) finalizeCommitted(ctx context.Context) {
	if d == nil || d.disabled {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), draftWriteTimeout)
	defer cancel()
	if _, err := d.store.DeleteDraftAttempt(writeCtx, d.scope, d.attemptID); err != nil {
		d.warn("clear committed drafts", err)
		return
	}
	// A new assistant message within the same attempt starts a fresh delta
	// baseline (the provider's next partial begins from empty).
	d.last = map[string]string{}
	d.seq = 0
}

// end clears the attempt's remaining drafts on every exit path (a clean end,
// a cancellation after partial output, or a commit error). A process crash
// skips end by definition; the next attempt's begin discards those stale rows.
func (d *draftWriter) end() {
	if d == nil || d.disabled {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), draftWriteTimeout)
	defer cancel()
	if _, err := d.store.DeleteDraftAttempt(ctx, d.scope, d.attemptID); err != nil {
		d.warn("clear attempt drafts", err)
	}
}

// appendDelta stores the suffix of a cumulative text/thinking partial.
func (d *draftWriter) appendDelta(ctx context.Context, kind, full string) {
	d.appendDeltaKey(ctx, kind, kind, full)
}

func (d *draftWriter) appendDeltaKey(ctx context.Context, key, kind, full string) {
	if d == nil || d.disabled {
		return
	}
	previous := d.last[key]
	if full == previous {
		return
	}
	delta := full
	if strings.HasPrefix(full, previous) {
		delta = full[len(previous):]
	}
	// A rewrite (non-prefix partial) sends the whole new text: the recovery
	// reader treats each chunk as opaque recovery evidence, so storing the new
	// full text is the honest record.
	d.last[key] = full
	if delta == "" {
		return
	}
	for len(delta) > 0 {
		cut := draftChunkCut(delta)
		chunk := delta[:cut]
		delta = delta[cut:]
		d.writeChunk(ctx, kind, chunk)
		if d.disabled {
			return
		}
	}
}

// draftChunkCut returns the byte length of the next draft chunk: at most
// draftChunkBytes and never splitting a UTF-8 rune (PostgreSQL TEXT rejects
// invalid UTF-8, so a raw slice would disable drafting on a long CJK/emoji
// stream after its first 64 KiB boundary). A rune larger than the whole budget
// still advances one full rune so the loop always makes progress.
func draftChunkCut(s string) int {
	if len(s) <= draftChunkBytes {
		return len(s)
	}
	cut := draftChunkBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if cut == 0 {
		// The first rune alone exceeds the budget (malformed/impossible in
		// practice): advance past it rather than stalling the loop.
		_, width := utf8.DecodeRuneInString(s)
		if width <= 0 {
			width = 1
		}
		return width
	}
	return cut
}

func (d *draftWriter) writeChunk(ctx context.Context, kind, payload string) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), draftWriteTimeout)
	defer cancel()
	d.seq++
	chunk := kernel.DraftChunk{
		AttemptID: d.attemptID,
		Seq:       d.seq,
		Kind:      kind,
		Payload:   payload,
		CreatedAt: time.Now().UTC(),
	}
	if err := d.store.AppendDraft(writeCtx, d.scope, chunk); err != nil {
		d.warn("append draft chunk", err)
		return
	}
	d.bytesSent += int64(len(payload))
	// The per-session cap is enforced on begin and (opportunistically) when the
	// attempt's own draft crosses it, so a single runaway stream stays bounded
	// even before the next attempt.
	if d.bytesSent > d.maxBytes {
		if _, err := d.store.PruneDrafts(writeCtx, d.scope, d.maxBytes); err != nil {
			d.warn("prune oversized draft", err)
		}
		d.bytesSent = 0
	}
}

func (d *draftWriter) warn(op string, err error) {
	if d.warned {
		return
	}
	d.warned = true
	d.disabled = true
	if d.logger != nil {
		d.logger.Warn("streaming draft persistence disabled after failure",
			"op", op, "attempt_id", d.attemptID, "err", err)
	}
}

func draftAssistantText(m agentcore.AssistantMessage) string {
	var b strings.Builder
	for _, c := range m.Content {
		if t, ok := c.(agentcore.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func draftAssistantThinking(m agentcore.AssistantMessage) string {
	var b strings.Builder
	for _, c := range m.Content {
		if t, ok := c.(agentcore.ThinkingContent); ok {
			b.WriteString(t.Thinking)
		}
	}
	return b.String()
}
