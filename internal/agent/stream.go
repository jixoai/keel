package agent

// Bounded reads and streaming model-view reconstruction (issue #680).
//
// A session can live for decades; the run path must never materialise the whole
// event log. Every fact decision below comes from an indexed SQL query
// (kernel.BoundedReader) instead of a linear scan over []store.Event, and the
// model transcript is rebuilt page-by-page: events are decoded incrementally
// and each raw page is released, so resident memory is one page + the decoded
// messages of the retained tail (or, only when no checkpoint is usable, of the
// full transcript the model itself must see).
//
// A Reader that does not implement kernel.BoundedReader (only small test
// doubles) falls back to the legacy paged load; the production kernel always
// implements the bounded seam.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// boundedReader returns the bounded fact seam when the configured Reader is
// the production kernel (or any double implementing it).
func (r *Runner) boundedReader() (kernel.BoundedReader, bool) {
	br, ok := r.Events.(kernel.BoundedReader)
	return br, ok
}

// loadAllEventsLegacy loads the whole log page by page. It exists ONLY as the
// compatibility fallback for test doubles that implement kernel.Reader without
// the bounded seam; the production run path never calls it (see
// TestRunPathDoesNotLoadFullLog).
func (r *Runner) loadAllEventsLegacy(ctx context.Context, scope kernel.Scope) ([]store.Event, int64, error) {
	var all []store.Event
	var after int64
	for {
		page, err := r.Events.LoadEvents(ctx, scope, after, 500)
		if err != nil {
			return nil, after, err
		}
		if len(page) == 0 {
			break
		}
		for _, ev := range page {
			all = append(all, store.Event{Seq: ev.Seq, Kind: string(ev.Kind), Payload: ev.Payload})
		}
		after = page[len(page)-1].Seq
		if len(page) < 500 {
			break
		}
	}
	return all, after, nil
}

// latestEventSeqBounded returns the newest committed seq.
func (r *Runner) latestEventSeqBounded(ctx context.Context, scope kernel.Scope) (int64, error) {
	if br, ok := r.boundedReader(); ok {
		return br.LatestEventSeq(ctx, scope)
	}
	events, cursor, err := r.loadAllEventsLegacy(ctx, scope)
	if err != nil {
		return 0, err
	}
	if cursor > 0 {
		return cursor, nil
	}
	return lastEventSeq(events), nil
}

// eventAtBounded returns one committed event by sequence.
func (r *Runner) eventAtBounded(ctx context.Context, scope kernel.Scope, seq int64) (kernel.Event, bool, error) {
	if br, ok := r.boundedReader(); ok {
		return br.EventAt(ctx, scope, seq)
	}
	page, err := r.Events.LoadEvents(ctx, scope, seq-1, 1)
	if err != nil {
		return kernel.Event{}, false, err
	}
	if len(page) == 0 || page[0].Seq != seq {
		return kernel.Event{}, false, nil
	}
	return page[0], true, nil
}

// lastEventOfKindBounded returns the newest committed event of kind.
func (r *Runner) lastEventOfKindBounded(ctx context.Context, scope kernel.Scope, kind kernel.EventKind) (kernel.Event, bool, error) {
	if br, ok := r.boundedReader(); ok {
		return br.LastEventOfKind(ctx, scope, kind)
	}
	events, _, err := r.loadAllEventsLegacy(ctx, scope)
	if err != nil {
		return kernel.Event{}, false, err
	}
	for i := len(events) - 1; i >= 0; i-- {
		if kernel.EventKind(events[i].Kind) == kind {
			return kernel.Event{Seq: events[i].Seq, Kind: kernel.EventKind(events[i].Kind), Payload: events[i].Payload}, true, nil
		}
	}
	return kernel.Event{}, false, nil
}

// existsEventKindBetweenBounded reports whether an event of kind sits in
// (afterSeq, beforeSeq).
func (r *Runner) existsEventKindBetweenBounded(ctx context.Context, scope kernel.Scope, kind kernel.EventKind, afterSeq, beforeSeq int64) (bool, error) {
	if br, ok := r.boundedReader(); ok {
		return br.ExistsEventKindBetween(ctx, scope, kind, afterSeq, beforeSeq)
	}
	events, _, err := r.loadAllEventsLegacy(ctx, scope)
	if err != nil {
		return false, err
	}
	for _, ev := range events {
		if kernel.EventKind(ev.Kind) != kind || ev.Seq <= afterSeq {
			continue
		}
		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		return true, nil
	}
	return false, nil
}

// latestSelectionBounded returns the newest non-null selection fact.
func (r *Runner) latestSelectionBounded(ctx context.Context, scope kernel.Scope) (json.RawMessage, error) {
	if br, ok := r.boundedReader(); ok {
		return br.LatestSelection(ctx, scope)
	}
	events, _, err := r.loadAllEventsLegacy(ctx, scope)
	if err != nil {
		return nil, err
	}
	return runSelection(events), nil
}

// generationBaseBounded derives the attempt's generation identity: the newest
// user.message seq plus the number of assistant messages after it (or all
// assistant messages when no user input exists).
func (r *Runner) generationBaseBounded(ctx context.Context, scope kernel.Scope) (generation, error) {
	br, ok := r.boundedReader()
	if !ok {
		events, _, err := r.loadAllEventsLegacy(ctx, scope)
		if err != nil {
			return generation{}, err
		}
		return generationBase(events), nil
	}
	var g generation
	lastUser, found, err := br.LastEventOfKind(ctx, scope, kernel.KindUserMessage)
	if err != nil {
		return generation{}, err
	}
	if found {
		g.promptSeq = lastUser.Seq
	}
	count, err := br.CountEventsOfKindAfter(ctx, scope, kernel.KindAssistantMessage, g.promptSeq)
	if err != nil {
		return generation{}, err
	}
	g.ordinal = int(count)
	return g, nil
}

// unreadInputsBounded computes the consumption fold through the bounded seam.
func (r *Runner) unreadInputsBounded(ctx context.Context, scope kernel.Scope, readWatermark int64) (map[int64]bool, bool, error) {
	if br, ok := r.boundedReader(); ok {
		state, err := br.UnreadInputs(ctx, scope, readWatermark)
		if err != nil {
			return nil, false, err
		}
		return state.Unread, state.Known, nil
	}
	events, _, err := r.loadAllEventsLegacy(ctx, scope)
	if err != nil {
		return nil, false, err
	}
	unread, known := unreadInputs(events, readWatermark)
	return unread, known, nil
}

// owedTurnBounded is the bounded form of owedTurn: the same decisions, computed
// from the newest assistant message and the unread-input fold instead of a
// full-log scan.
//
//   - authoritative: unread inputs > 0, newest assistant carries tool calls, or
//     newest assistant is a terminal failure;
//   - legacy (no inputSeqs anywhere): input above the read watermark, or the
//     newest transcript kind is a user message, or the newest assistant carries
//     tool calls.
func (r *Runner) owedTurnBounded(ctx context.Context, scope kernel.Scope, readWatermark int64) (bool, error) {
	br, ok := r.boundedReader()
	if !ok {
		events, _, err := r.loadAllEventsLegacy(ctx, scope)
		if err != nil {
			return false, err
		}
		return owedTurn(events, readWatermark), nil
	}
	unread, known, err := r.unreadInputsBounded(ctx, scope, readWatermark)
	if err != nil {
		return false, err
	}
	if known {
		if len(unread) > 0 {
			return true, nil
		}
		failed, hasTools, err := r.newestAssistantFlags(ctx, scope)
		if err != nil {
			return false, err
		}
		return failed || hasTools, nil
	}
	return r.legacyOwedTurnBounded(ctx, br, scope, readWatermark)
}

// newestAssistantFlags reads the newest assistant.message and reports whether
// it is a terminal failure and whether it carries tool calls. A malformed
// payload reports false for both (the transcript decoder skips it with a
// diagnostic).
func (r *Runner) newestAssistantFlags(ctx context.Context, scope kernel.Scope) (terminallyFailed, hasToolCalls bool, err error) {
	ev, found, err := r.lastEventOfKindBounded(ctx, scope, kernel.KindAssistantMessage)
	if err != nil {
		return false, false, err
	}
	if !found {
		return false, false, nil
	}
	var payload struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(ev.Payload, &payload); err == nil {
		terminallyFailed = payload.StopReason == agentcore.StopReasonError || payload.StopReason == agentcore.StopReasonAborted
	}
	var m agentcore.AssistantMessage
	if err := json.Unmarshal(ev.Payload, &m); err == nil {
		hasToolCalls = len(m.ToolCalls()) > 0
	}
	return terminallyFailed, hasToolCalls, nil
}

// legacyOwedTurnBounded is the bounded pre-inputSeqs heuristic. It examines the
// newest event among the three transcript kinds (user/assistant/tool.result),
// mirroring the reverse scan's first-hit rule, plus the resulting newest
// assistant message.
func (r *Runner) legacyOwedTurnBounded(ctx context.Context, br kernel.BoundedReader, scope kernel.Scope, readWatermark int64) (bool, error) {
	if readWatermark > 0 {
		after, err := br.ExistsEventKindBetween(ctx, scope, kernel.KindUserMessage, readWatermark, 0)
		if err != nil {
			return false, err
		}
		if after {
			return true, nil
		}
	}
	var (
		lastKind kernel.EventKind
		lastSeq  int64
	)
	for _, kind := range []kernel.EventKind{kernel.KindUserMessage, kernel.KindAssistantMessage, kernel.KindToolResult} {
		ev, found, err := br.LastEventOfKind(ctx, scope, kind)
		if err != nil {
			return false, err
		}
		if found && ev.Seq > lastSeq {
			lastSeq = ev.Seq
			lastKind = kind
		}
	}
	switch lastKind {
	case kernel.KindUserMessage:
		return true, nil
	case kernel.KindAssistantMessage, kernel.KindToolResult:
		_, hasTools, err := r.newestAssistantFlags(ctx, scope)
		if err != nil {
			return false, err
		}
		return hasTools, nil
	}
	_, hasTools, err := r.newestAssistantFlags(ctx, scope)
	if err != nil {
		return false, err
	}
	return hasTools, nil
}

// runSnapshotAnchorBounded resolves the run snapshot anchor: the newest
// config.rotated event (with its configHash) or the run-start read-through.
func (r *Runner) runSnapshotAnchorBounded(ctx context.Context, scope kernel.Scope, readThrough int64) (int64, string, error) {
	ev, found, err := r.lastEventOfKindBounded(ctx, scope, kernel.KindConfigRotated)
	if err != nil {
		return 0, "", err
	}
	anchor := readThrough
	var configHash string
	if found {
		anchor = ev.Seq
		var payload struct {
			ConfigHash string `json:"configHash"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err == nil && payload.ConfigHash != "" {
			configHash = payload.ConfigHash
		}
	}
	return anchor, configHash, nil
}

// pendingLoadedSkillsBounded computes pending skills through indexed kind
// queries: the newest successful assistant answer bounds skill.loaded rows.
func (r *Runner) pendingLoadedSkillsBounded(ctx context.Context, scope kernel.Scope) ([]loadedSkill, error) {
	br, ok := r.boundedReader()
	if !ok {
		events, _, err := r.loadAllEventsLegacy(ctx, scope)
		if err != nil {
			return nil, err
		}
		return pendingLoadedSkills(events), nil
	}
	skillKind := kernel.EventKind(store.EventSkillLoaded)
	if ok, err := br.HasEventKind(ctx, scope, skillKind); err != nil || !ok {
		return nil, err
	}
	lastAnswer, err := br.LatestAssistantAnswerSeq(ctx, scope)
	if err != nil {
		return nil, err
	}
	order := make([]string, 0)
	byName := make(map[string]loadedSkill)
	var after int64 = lastAnswer
	for {
		page, err := br.EventsOfKindAfter(ctx, scope, skillKind, after, 200)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		for _, event := range page {
			var skill loadedSkill
			if err := json.Unmarshal(event.Payload, &skill); err != nil {
				continue
			}
			skill.Name = strings.TrimSpace(skill.Name)
			if skill.Name == "" || strings.TrimSpace(skill.Body) == "" {
				continue
			}
			if _, seen := byName[skill.Name]; !seen {
				order = append(order, skill.Name)
			}
			byName[skill.Name] = skill
		}
		after = page[len(page)-1].Seq
		if len(page) < 200 {
			break
		}
	}
	out := make([]loadedSkill, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out, nil
}

// streamModelView builds one attempt's model transcript without materialising
// the log: the newest anchored checkpoint (validated by indexed probes) stands
// in for the compacted prefix, and only pages from kept_from_seq onward are
// streamed and decoded incrementally. A missing, corrupt or unread-unsafe
// checkpoint fails closed to a page-by-page stream from seq 1 (decoded per
// page, raw events released).
//
// untilSeq > 0 restricts the view to events with seq < untilSeq (the
// pre-compaction mapping used by checkpointAnchor); the checkpoint must also
// sit below it.
func (r *Runner) streamModelView(ctx context.Context, scope kernel.Scope, readWatermark int64, guardUnread, observe bool, untilSeq int64) (agentcore.MessageList, []int64, *agentcore.CompactionMessage, int64, error) {
	msgs := make(agentcore.MessageList, 0)
	seqs := make([]int64, 0)
	fromSeq := int64(1)
	var (
		cpMsg     *agentcore.CompactionMessage
		cpSeq     int64
		cp        kernel.Checkpoint
		useCP     bool
		compEvent kernel.Event
	)
	if r.Checkpoints != nil {
		loaded, found, err := r.Checkpoints.LoadCheckpoint(ctx, scope)
		if err != nil {
			r.Logger.Warn("load checkpoint", "session_id", scope.SessionID, "err", err)
			if observe && r.CheckpointMetrics != nil {
				r.CheckpointMetrics.CheckpointFailed("load")
			}
		} else if found {
			problem, probeErr := r.checkpointProblemBounded(ctx, scope, loaded, readWatermark, guardUnread, untilSeq)
			if probeErr != nil {
				return nil, nil, nil, 0, probeErr
			}
			if problem != "" {
				r.Logger.Warn("checkpoint unusable; rebuilding from the event log",
					"session_id", scope.SessionID, "checkpoint_seq", loaded.UptoSeq, "reason", problem)
				if observe && r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointFailed("corrupt")
				}
			} else {
				cp = loaded
				useCP = true
				fromSeq = cp.KeptFromSeq
				// The compaction event supplies tokens-before/timestamp fallbacks.
				if ev, evFound, evErr := r.eventAtBounded(ctx, scope, cp.UptoSeq); evErr != nil {
					return nil, nil, nil, 0, evErr
				} else if evFound {
					compEvent = ev
				}
				msg := checkpointMessageEvent(cp, compEvent)
				cpMsg = &msg
				cpSeq = cp.UptoSeq
				if observe && r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointRecovered()
				}
				if observe {
					r.Logger.Info("checkpoint recovered",
						"tenant_id", scope.TenantID,
						"session_id", scope.SessionID,
						"checkpoint_seq", cp.UptoSeq,
						"kept_from_seq", cp.KeptFromSeq,
						"policy_version", cp.PolicyVersion,
						"tokens_before", cp.TokensBefore,
						"tokens_after", cp.TokensAfter)
				}
			}
		}
	}
	if useCP {
		msgs = append(msgs, *cpMsg)
		seqs = append(seqs, cpSeq)
	} else {
		fromSeq = 1
	}
	// Stream pages from the view boundary. Each page is decoded into the
	// transcript and released; raw event payloads are never accumulated.
	after := fromSeq - 1
	for {
		page, err := r.Events.LoadEvents(ctx, scope, after, 500)
		if err != nil {
			return nil, nil, nil, 0, fmt.Errorf("agent: stream model view: %w", err)
		}
		if len(page) == 0 {
			break
		}
		for _, ev := range page {
			if untilSeq > 0 && ev.Seq >= untilSeq {
				// The untilSeq bound is authoritative: stop adding events.
				continue
			}
			if useCP {
				// The checkpoint stands in for its own compaction event; older
				// compaction events in the retained range are folded into the same
				// summary and skipped as well.
				if kernel.EventKind(ev.Kind) == kernel.KindCompaction && ev.Seq <= cp.UptoSeq {
					continue
				}
				if ev.Seq < cp.KeptFromSeq {
					continue
				}
			}
			appendDecodedEvent(&msgs, &seqs, ev.Seq, string(ev.Kind), ev.Payload, func(seq int64, kind string, err error) {
				r.Logger.Warn("skipping unreadable event", "session_id", scope.SessionID,
					"seq", seq, "kind", kind, "err", err)
			})
		}
		after = page[len(page)-1].Seq
		if len(page) < 500 {
			break
		}
		if untilSeq > 0 && after >= untilSeq {
			break
		}
	}
	return msgs, seqs, cpMsg, cpSeq, nil
}

// checkpointProblemBounded validates a checkpoint projection using indexed
// probes instead of a log slice. It returns "" when the checkpoint is usable.
// The checks are the same as corruptCheckpointReason plus the unread-input
// guard.
func (r *Runner) checkpointProblemBounded(ctx context.Context, scope kernel.Scope, cp kernel.Checkpoint, readWatermark int64, guardUnread bool, untilSeq int64) (string, error) {
	if cp.UptoSeq <= 0 {
		return "missing compaction seq", nil
	}
	if untilSeq > 0 && cp.UptoSeq >= untilSeq {
		return "compaction event is out of the view range", nil
	}
	if strings.TrimSpace(cp.Summary) == "" {
		return "empty summary", nil
	}
	wantHash := kernel.CheckpointSummaryHash(cp.Summary)
	if cp.SummaryHash != "" && cp.SummaryHash != wantHash {
		return "summary hash does not match the summary", nil
	}
	if cp.KeptFromSeq <= 0 {
		return "missing tail anchor", nil
	}
	if cp.KeptFromSeq >= cp.UptoSeq {
		return "tail anchor is not before the compaction event", nil
	}
	comp, found, err := r.eventAtBounded(ctx, scope, cp.UptoSeq)
	if err != nil {
		return "", err
	}
	if !found || kernel.EventKind(comp.Kind) != kernel.KindCompaction {
		return "compaction event is missing", nil
	}
	var payload struct {
		SummaryHash string `json:"summaryHash"`
	}
	if err := json.Unmarshal(comp.Payload, &payload); err == nil && payload.SummaryHash != "" && payload.SummaryHash != wantHash {
		return "summary does not match the compaction event", nil
	}
	tail, tailFound, err := r.eventAtBounded(ctx, scope, cp.KeptFromSeq)
	if err != nil {
		return "", err
	}
	if !tailFound {
		return "retained tail anchor is missing", nil
	}
	if kernel.EventKind(tail.Kind) != kernel.KindUserMessage && kernel.EventKind(tail.Kind) != kernel.KindAssistantMessage {
		return "retained tail anchor is not a message boundary", nil
	}
	if guardUnread {
		unsafe, err := r.unreadBelowCheckpointBounded(ctx, scope, readWatermark, cp.KeptFromSeq)
		if err != nil {
			return "", err
		}
		if unsafe {
			return "checkpoint hides an unread input", nil
		}
	}
	return "", nil
}

// unreadBelowCheckpointBounded reports whether the checkpoint's retained tail
// begins after a committed user input the attempt has not read.
func (r *Runner) unreadBelowCheckpointBounded(ctx context.Context, scope kernel.Scope, readWatermark, keptFromSeq int64) (bool, error) {
	if keptFromSeq <= 0 {
		return false, nil
	}
	unread, known, err := r.unreadInputsBounded(ctx, scope, readWatermark)
	if err != nil {
		return false, err
	}
	if known {
		for seq := range unread {
			if seq > 0 && seq < keptFromSeq {
				return true, nil
			}
		}
		return false, nil
	}
	if readWatermark <= 0 {
		return false, nil
	}
	return r.existsEventKindBetweenBounded(ctx, scope, kernel.KindUserMessage, readWatermark, keptFromSeq)
}

// checkpointMessageEvent rebuilds the CompactionMessage a checkpoint stands
// for, preferring the projection's own token accounting and falling back to
// the committed compaction event for tokens-before and timestamp.
func checkpointMessageEvent(cp kernel.Checkpoint, ev kernel.Event) agentcore.CompactionMessage {
	msg := agentcore.CompactionMessage{
		RoleField:    agentcore.RoleCompaction,
		Summary:      cp.Summary,
		TokensBefore: cp.TokensBefore,
	}
	if ev.Seq == cp.UptoSeq && kernel.EventKind(ev.Kind) == kernel.KindCompaction {
		var p struct {
			TokensBefore int   `json:"tokensBefore"`
			Timestamp    int64 `json:"timestamp"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err == nil {
			if msg.TokensBefore == 0 {
				msg.TokensBefore = p.TokensBefore
			}
			msg.Timestamp = p.Timestamp
		}
	}
	return msg
}

// checkpointAnchorBounded resolves the seq of the first event retained by a
// compaction by streaming the pre-compaction model view (< uptoSeq) and
// mapping the in-memory cut index to committed child seqs. It no longer loads
// the whole log: the view is built by the same paged stream as a normal attempt
// with untilSeq bounding it. Zero means "not anchored".
func (r *Runner) checkpointAnchorBounded(ctx context.Context, scope kernel.Scope, firstKeptIndex int, uptoSeq int64) int64 {
	if firstKeptIndex <= 0 || uptoSeq <= 0 {
		return 0
	}
	// A forked session's in-memory view starts with the parent prefix, which is
	// not part of the child's event log. Remove it from the index before mapping
	// to committed child seqs; a cut inside the prefix has no child anchor.
	prefixMsgs, _, err := r.forkPrefixMessages(ctx, scope)
	if err != nil {
		r.Logger.Warn("resolve fork prefix for checkpoint anchor", "session_id", scope.SessionID, "err", err)
		return 0
	}
	prefixLen := len(prefixMsgs)
	if firstKeptIndex <= prefixLen {
		return 0
	}
	firstKeptIndex -= prefixLen
	// streamModelView already prepends the previous checkpoint message and its
	// seq when a usable checkpoint exists, which is exactly the loop's
	// pre-compaction view alignment.
	_, seqs, _, _, err := r.streamModelView(ctx, scope, 0, false, false, uptoSeq)
	if err != nil {
		r.Logger.Warn("resolve checkpoint anchor", "session_id", scope.SessionID, "err", err)
		return 0
	}
	if firstKeptIndex >= len(seqs) {
		return 0
	}
	anchor := seqs[firstKeptIndex]
	if anchor <= 0 || anchor >= uptoSeq {
		return 0
	}
	// The anchor is a message boundary, never a tool result. When unread inputs
	// were moved to the tail, the loop's index and the log order can disagree;
	// mapping without this check can retain a tool result whose call was
	// summarized away, which is not a context the provider accepts.
	ev, found, err := r.eventAtBounded(ctx, scope, anchor)
	if err != nil {
		r.Logger.Warn("resolve checkpoint anchor boundary", "session_id", scope.SessionID, "err", err)
		return 0
	}
	if !found {
		return 0
	}
	if kernel.EventKind(ev.Kind) != kernel.KindUserMessage && kernel.EventKind(ev.Kind) != kernel.KindAssistantMessage {
		return 0
	}
	return anchor
}
