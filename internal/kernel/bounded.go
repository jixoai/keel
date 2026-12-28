package kernel

// Bounded read seam (issue #680, T0 architecture requirement).
//
// A decades-long session must not require the process to materialise the whole
// event log in memory. This file declares the additive, bounded read surface:
// single-row lookups, indexed existence/count probes and narrow semantic facts
// (unread inputs, selection, compaction recovery, assistant answer). Every
// method here answers from the SQL index (tenant, session, seq) or a partial
// kind index without building a full []Event slice; the runner and the product
// layer use these instead of paging the complete log and scanning it.
//
// The seam is additive: Reader stays unchanged so existing test doubles keep
// compiling, and *Kernel implements BoundedReader for production callers.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ErrUnreadInputScanTruncated reports that the bounded unread-input fold
// stopped at its hard page cap before it could prove the consumption state.
// It fails closed: the caller must not treat an incomplete fold as a fact
// (issue #680 review P3).
var ErrUnreadInputScanTruncated = errors.New("kernel: unread input scan exceeded its bounded page cap")

// unreadScanMaxPages bounds how many 500-row assistant pages UnreadInputs may
// walk. In practice the walk early-stops after the first answer that covers
// the user inputs; a session that needs more than 200 assistant pages (100k
// assistant messages) has no bounded answer and fails closed instead of
// silently returning an incomplete fold. It is a variable only so tests can
// lower the cap and exercise the fail-closed path.
var unreadScanMaxPages = 200

// UnreadInputState is the bounded result of the input-consumption fold: the
// user.message sequences that still owe an answer, and whether the log carries
// any consumption fact at all.
type UnreadInputState struct {
	Unread map[int64]bool
	Known  bool
}

// BoundedReader is the additive bounded fact seam implemented by *Kernel.
// A foreign or missing session answers ErrNotFound exactly like Reader.
type BoundedReader interface {
	// LatestEventSeq returns the newest committed seq, or 0 for an existing
	// empty session (ErrNotFound when the session does not exist).
	LatestEventSeq(ctx context.Context, scope Scope) (int64, error)

	// EventAt returns the committed event at seq, if any. found=false means
	// the session exists but has no event at that sequence.
	EventAt(ctx context.Context, scope Scope, seq int64) (Event, bool, error)

	// LastEventOfKind returns the newest event of kind, if any.
	LastEventOfKind(ctx context.Context, scope Scope, kind EventKind) (Event, bool, error)

	// HasEventKind reports whether the session carries any event of kind.
	HasEventKind(ctx context.Context, scope Scope, kind EventKind) (bool, error)

	// CountEventsOfKindAfter counts events of kind with seq > afterSeq.
	CountEventsOfKindAfter(ctx context.Context, scope Scope, kind EventKind, afterSeq int64) (int64, error)

	// EventsOfKindAfter returns up to limit events of kind with seq > afterSeq,
	// ascending.
	EventsOfKindAfter(ctx context.Context, scope Scope, kind EventKind, afterSeq int64, limit int) ([]Event, error)

	// ExistsEventKindBetween reports whether an event of kind exists with
	// afterSeq < seq and (beforeSeq <= 0 || seq < beforeSeq).
	ExistsEventKindBetween(ctx context.Context, scope Scope, kind EventKind, afterSeq, beforeSeq int64) (bool, error)

	// UnreadInputs computes the consumption fact fold with indexed SQL: the
	// user.message seqs still owed (not consumed, not withdrawn, not covered
	// by the pre-upgrade watermark rule).
	UnreadInputs(ctx context.Context, scope Scope, readWatermark int64) (UnreadInputState, error)

	// LatestSelection returns the selection fact of the newest user.message or
	// resume.attempt carrying a non-null selection (nil when none does).
	LatestSelection(ctx context.Context, scope Scope) (json.RawMessage, error)

	// LatestAssistantAnswerSeq returns the seq of the newest assistant.message
	// that is not a terminal failure (its stopReason is not error/aborted), or
	// 0 when none exists. A legacy/malformed payload counts as an answer, the
	// same rule the transcript pin scan uses.
	LatestAssistantAnswerSeq(ctx context.Context, scope Scope) (int64, error)

	// CompactionForRequest returns the newest committed compaction event whose
	// payload names requestID (and reason when reason != ""), carries a
	// non-empty summary and a positive keptFromSeq.
	CompactionForRequest(ctx context.Context, scope Scope, requestID, reason string) (Event, bool, error)
}

var _ BoundedReader = (*Kernel)(nil)

// scopeCheck validates the tenant/session boundary of a bounded read.
func (k *Kernel) scopeCheck(op string, scope Scope) error {
	if scope.IsZero() {
		return k.reject(ReasonInvalidRequest, OpRead, scope, "", OwnerToken{}, "tenant and session are required", ErrInvalidRequest)
	}
	return nil
}

// LatestEventSeq returns the newest committed sequence of the session.
func (k *Kernel) LatestEventSeq(ctx context.Context, scope Scope) (int64, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return 0, err
	}
	seq, err := k.log.LatestEventSeq(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return 0, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return seq, nil
}

// EventAt returns one committed event by sequence.
func (k *Kernel) EventAt(ctx context.Context, scope Scope, seq int64) (Event, bool, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return Event{}, false, err
	}
	if seq <= 0 {
		return Event{}, false, nil
	}
	ev, found, err := k.log.EventAt(ctx, scope.TenantID, scope.SessionID, seq)
	if err != nil {
		return Event{}, false, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return ev, found, nil
}

// LastEventOfKind returns the newest committed event of kind.
func (k *Kernel) LastEventOfKind(ctx context.Context, scope Scope, kind EventKind) (Event, bool, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return Event{}, false, err
	}
	ev, found, err := k.log.LastEventOfKind(ctx, scope.TenantID, scope.SessionID, kind)
	if err != nil {
		return Event{}, false, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return ev, found, nil
}

// HasEventKind reports whether the session carries any event of kind.
func (k *Kernel) HasEventKind(ctx context.Context, scope Scope, kind EventKind) (bool, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return false, err
	}
	ok, err := k.log.HasEventKind(ctx, scope.TenantID, scope.SessionID, kind)
	if err != nil {
		return false, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return ok, nil
}

// CountEventsOfKindAfter counts events of kind above afterSeq.
func (k *Kernel) CountEventsOfKindAfter(ctx context.Context, scope Scope, kind EventKind, afterSeq int64) (int64, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return 0, err
	}
	n, err := k.log.CountEventsOfKindAfter(ctx, scope.TenantID, scope.SessionID, kind, afterSeq)
	if err != nil {
		return 0, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return n, nil
}

// EventsOfKindAfter returns a bounded ascending page of events of kind.
func (k *Kernel) EventsOfKindAfter(ctx context.Context, scope Scope, kind EventKind, afterSeq int64, limit int) ([]Event, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxEventPage {
		limit = defaultEventPage
	}
	events, err := k.log.EventsOfKindAfter(ctx, scope.TenantID, scope.SessionID, kind, afterSeq, limit)
	if err != nil {
		return nil, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return events, nil
}

// ExistsEventKindBetween reports whether an event of kind sits in the open
// sequence interval.
func (k *Kernel) ExistsEventKindBetween(ctx context.Context, scope Scope, kind EventKind, afterSeq, beforeSeq int64) (bool, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return false, err
	}
	ok, err := k.log.ExistsEventKindBetween(ctx, scope.TenantID, scope.SessionID, kind, afterSeq, beforeSeq)
	if err != nil {
		return false, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return ok, nil
}

// UnreadInputs computes the bounded unread-input fold.
func (k *Kernel) UnreadInputs(ctx context.Context, scope Scope, readWatermark int64) (UnreadInputState, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return UnreadInputState{}, err
	}
	state, err := k.log.UnreadInputs(ctx, scope.TenantID, scope.SessionID, readWatermark)
	if err != nil {
		return UnreadInputState{}, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return state, nil
}

// LatestSelection returns the selection fact of the newest eligible input.
func (k *Kernel) LatestSelection(ctx context.Context, scope Scope) (json.RawMessage, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return nil, err
	}
	selection, err := k.log.LatestSelection(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return nil, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return selection, nil
}

// LatestAssistantAnswerSeq returns the newest non-failed assistant message seq.
func (k *Kernel) LatestAssistantAnswerSeq(ctx context.Context, scope Scope) (int64, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return 0, err
	}
	seq, err := k.log.LatestAssistantAnswerSeq(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return 0, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return seq, nil
}

// compactionRequestScanChunk bounds one page of compaction events scanned for a
// recovery lookup.
const compactionRequestScanChunk = 50

// CompactionForRequest returns the newest committed compaction event matching
// requestID/reason with a usable summary and tail anchor. It pages compaction
// rows newest-first by requestId (indexed) and validates each payload exactly
// like the runner's recovery scan, so memory stays bounded per page.
func (k *Kernel) CompactionForRequest(ctx context.Context, scope Scope, requestID, reason string) (Event, bool, error) {
	if err := k.scopeCheck("", scope); err != nil {
		return Event{}, false, err
	}
	if strings.TrimSpace(requestID) == "" {
		return Event{}, false, nil
	}
	var before int64
	for {
		page, err := k.log.CompactionsByRequest(ctx, scope.TenantID, scope.SessionID, requestID, before, compactionRequestScanChunk)
		if err != nil {
			return Event{}, false, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
		}
		if len(page) == 0 {
			return Event{}, false, nil
		}
		for _, ev := range page {
			var payload struct {
				Summary     string `json:"summary"`
				Reason      string `json:"reason"`
				KeptFromSeq int64  `json:"keptFromSeq"`
				RequestID   string `json:"requestId"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				continue
			}
			if payload.RequestID != requestID {
				continue
			}
			if reason != "" && payload.Reason != reason {
				continue
			}
			if strings.TrimSpace(payload.Summary) == "" || payload.KeptFromSeq <= 0 {
				continue
			}
			return ev, true, nil
		}
		before = page[len(page)-1].Seq
	}
}

// foldUnreadInputs is the in-memory implementation of the unread-input fold,
// matching the SQL predicates in the SQLite and PostgreSQL stores. It is used
// by MemStore and by parity tests.
func foldUnreadInputs(events []Event, readWatermark int64) UnreadInputState {
	withdrawn := map[string]bool{}
	var users []Event
	for _, ev := range events {
		switch ev.Kind {
		case KindInputWithdraw:
			var payload struct {
				RequestID string `json:"requestId"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err == nil && payload.RequestID != "" {
				withdrawn[payload.RequestID] = true
			}
		case KindUserMessage:
			users = append(users, ev)
		}
	}
	answered := map[int64]bool{}
	var boundary int64
	known := false
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Kind != KindAssistantMessage {
			continue
		}
		var payload struct {
			InputSeqs  []int64 `json:"inputSeqs"`
			StopReason string  `json:"stopReason"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			continue
		}
		if len(payload.InputSeqs) == 0 {
			continue
		}
		if !known || ev.Seq < boundary {
			boundary = ev.Seq
		}
		known = true
		if payload.StopReason == "error" || payload.StopReason == "aborted" {
			continue
		}
		for _, seq := range payload.InputSeqs {
			answered[seq] = true
		}
		wantMore := false
		for _, u := range users {
			if !answered[u.Seq] && u.Seq < ev.Seq {
				wantMore = true
				break
			}
		}
		if !wantMore {
			break
		}
	}
	if !known {
		return UnreadInputState{}
	}
	unread := map[int64]bool{}
	for _, ev := range users {
		if answered[ev.Seq] {
			continue
		}
		if len(withdrawn) > 0 {
			var payload struct {
				RequestID string `json:"requestId"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err == nil && payload.RequestID != "" && withdrawn[payload.RequestID] {
				continue
			}
		}
		if ev.Seq < boundary && readWatermark > 0 && ev.Seq <= readWatermark {
			continue
		}
		unread[ev.Seq] = true
	}
	return UnreadInputState{Unread: unread, Known: true}
}
