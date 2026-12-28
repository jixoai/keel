package kernel

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// Turn-aligned range reads (jixoai/keel#681).
//
// A chat transcript is paged by turns, not by raw event counts: a turn
// boundary is a committed user.message (the chat surface derives t_<seq> from
// it when no explicit turnId is present). A segment starts at a user.message
// and includes every event up to (excluding) the next one; a session with no
// user.message is one implicit segment from seq 1. A running/open turn is
// simply the last segment (it has no terminator); compaction and bookkeeping
// events stay in the segment their seq falls in.
//
// The read is a QueryDB -> PIPE -> SSE pipeline: the boundary lookup is a
// small indexed keyset query (LoadTurnBoundaries) and the rows are scanned in
// bounded pages (ScanPage, 200 by default), each page emitted through the
// callback before the next is read. Nothing here materializes the whole
// session log.

// Default/Max bounds for the turn-aligned range page and the internal scan.
const (
	DefaultRangeTurns    = 100
	MaxRangeTurns        = 500
	DefaultRangeScanPage = 200
	MaxRangeScanPage     = 500
)

// EventRangeQuery describes one turn-aligned range read. Before and After are
// exclusive cursors; at most one may be non-zero (both zero = newest tail
// page). Emit is called once per returned event in ascending seq order; an
// Emit error aborts the read.
type EventRangeQuery struct {
	Before   int64
	After    int64
	Turns    int
	ScanPage int
	Emit     func(Event) error
}

// EventRangeResult is the metadata of one range page.
type EventRangeResult struct {
	// NextBeforeSeq is the first event seq emitted (0 when the page is
	// empty): pass it as before= for the next older page.
	NextBeforeSeq int64
	// NextAfterSeq is the last event seq emitted (0 when the page is
	// empty): pass it as after= for the next newer page.
	NextAfterSeq int64
	HasOlder     bool
	HasNewer     bool
	Count        int
	// FirstOrdinal is the 1-based ordinal of the page's first turn (0 when
	// the page is empty). Derived from the turn boundaries before the page's
	// first event, so a client window keeps true display ordinals without
	// hand-fed state (jixoai/keel#687).
	FirstOrdinal int
	// LastOrdinal is the 1-based ordinal of the page's last turn (0 when the
	// page is empty).
	LastOrdinal int
}

// turnBoundaryCounter is the optional store capability the range read uses to
// label a page with absolute turn ordinals. It is declared here (not on the
// LogStore seam) so adding ordinal metadata does not widen every store fake.
type turnBoundaryCounter interface {
	CountTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int, error)
}

func normalizeRangeQuery(q EventRangeQuery) (EventRangeQuery, error) {
	if q.Before < 0 || q.After < 0 {
		return q, fmt.Errorf("%w: before/after must be non-negative", ErrInvalidRequest)
	}
	if q.Before > 0 && q.After > 0 {
		return q, fmt.Errorf("%w: before and after cannot be combined", ErrInvalidRequest)
	}
	if q.Turns < 0 || q.Turns > MaxRangeTurns {
		return q, fmt.Errorf("%w: turns must be between 0 and %d", ErrInvalidRequest, MaxRangeTurns)
	}
	if q.Turns == 0 {
		q.Turns = DefaultRangeTurns
	}
	if q.ScanPage < 0 || q.ScanPage > MaxRangeScanPage {
		return q, fmt.Errorf("%w: scan page must be between 0 and %d", ErrInvalidRequest, MaxRangeScanPage)
	}
	if q.ScanPage == 0 {
		q.ScanPage = DefaultRangeScanPage
	}
	if q.Emit == nil {
		q.Emit = func(Event) error { return nil }
	}
	return q, nil
}

// LoadEventsRange serves one turn-aligned range page through the kernel's
// tenant boundary: a foreign or missing session answers ErrNotFound exactly
// like LoadEvents.
func (k *Kernel) LoadEventsRange(ctx context.Context, scope Scope, q EventRangeQuery) (EventRangeResult, error) {
	if scope.IsZero() {
		return EventRangeResult{}, k.reject(ReasonInvalidRequest, OpRead, scope, "", OwnerToken{}, "tenant and session are required", ErrInvalidRequest)
	}
	normalized, err := normalizeRangeQuery(q)
	if err != nil {
		return EventRangeResult{}, k.reject(ReasonInvalidRequest, OpRead, scope, "", OwnerToken{}, err.Error(), ErrInvalidRequest)
	}
	result, err := k.rangeEvents(ctx, scope, normalized)
	if err != nil {
		if err == ErrInvalidRequest {
			return EventRangeResult{}, k.reject(ReasonInvalidRequest, OpRead, scope, "", OwnerToken{}, err.Error(), ErrInvalidRequest)
		}
		return EventRangeResult{}, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return result, nil
}

func (k *Kernel) rangeEvents(ctx context.Context, scope Scope, q EventRangeQuery) (EventRangeResult, error) {
	tenantID, sessionID := scope.TenantID, scope.SessionID
	counter, hasCounter := k.log.(turnBoundaryCounter)
	// turnOrdinal returns the 1-based ordinal of the turn containing seq: the
	// number of user.message boundaries at or before seq (1 when the session
	// has no boundary yet). It is display metadata only.
	turnOrdinal := func(seq int64) (int, error) {
		if !hasCounter || seq <= 0 {
			return 0, nil
		}
		count, err := counter.CountTurnBoundaries(ctx, tenantID, sessionID, seq+1)
		if err != nil {
			return 0, err
		}
		if count == 0 {
			return 1, nil
		}
		return count, nil
	}

	// streamPage emits rows with startExclusive <= seq < endExclusive (a zero
	// endExclusive means "to the tail"), page by page via the bounded keyset
	// read (LoadEvents), calling q.Emit per row.
	streamPage := func(startExclusive, endExclusive int64) (first, last int64, count int, err error) {
		cursor := startExclusive
		for {
			if err := ctx.Err(); err != nil {
				return first, last, count, err
			}
			page, loadErr := k.log.LoadEvents(ctx, tenantID, sessionID, cursor, q.ScanPage)
			if loadErr != nil {
				return first, last, count, loadErr
			}
			if len(page) == 0 {
				return first, last, count, nil
			}
			stopped := false
			for _, ev := range page {
				if endExclusive > 0 && ev.Seq >= endExclusive {
					stopped = true
					break
				}
				if emitErr := q.Emit(ev); emitErr != nil {
					return first, last, count, emitErr
				}
				if first == 0 {
					first = ev.Seq
				}
				last = ev.Seq
				count++
				cursor = ev.Seq
			}
			if stopped || len(page) < q.ScanPage {
				return first, last, count, nil
			}
		}
	}

	hasRowBefore := func(beforeExclusive int64) (bool, error) {
		if beforeExclusive <= 0 {
			return false, nil
		}
		rows, err := k.log.LoadEventsReverse(ctx, tenantID, sessionID, beforeExclusive, 1)
		if err != nil {
			return false, err
		}
		return len(rows) > 0, nil
	}
	hasRowAfter := func(afterExclusive int64) (bool, error) {
		rows, err := k.log.LoadEvents(ctx, tenantID, sessionID, afterExclusive, 1)
		if err != nil {
			return false, err
		}
		return len(rows) > 0, nil
	}

	var result EventRangeResult
	switch {
	case q.After > 0:
		// Newer page: collect up to Turns+1 boundaries after the cursor; the
		// extra boundary closes the page when it exists, keeping a running
		// turn at the tail whole (endExclusive = 0).
		boundaries, err := k.log.LoadTurnBoundaries(ctx, tenantID, sessionID, q.After, 0, q.Turns+1, false)
		if err != nil {
			return EventRangeResult{}, err
		}
		end := int64(0)
		if len(boundaries) > q.Turns {
			end = boundaries[q.Turns]
		}
		first, last, count, err := streamPage(q.After, end)
		if err != nil {
			return EventRangeResult{}, err
		}
		result.NextBeforeSeq, result.NextAfterSeq, result.Count = first, last, count
		if count == 0 {
			// An empty newer page (cursor at/past the tail) has no newer work
			// and no page edge to probe: both existence flags are false so a
			// client cannot loop on a sentinel forever (design.md:109).
			return result, nil
		}
		result.HasNewer, err = hasRowAfter(last)
		if err != nil {
			return EventRangeResult{}, err
		}
		result.HasOlder, err = hasRowBefore(q.After + 1)
		if err != nil {
			return EventRangeResult{}, err
		}
		if result.FirstOrdinal, err = turnOrdinal(first); err != nil {
			return EventRangeResult{}, err
		}
		if result.LastOrdinal, err = turnOrdinal(last); err != nil {
			return EventRangeResult{}, err
		}
		return result, nil

	case q.Before > 0:
		// Older page: the newest Turns boundaries strictly below before. One
		// extra boundary (oldest of the result) proves older history exists
		// and is dropped from the page so the page holds exactly Turns
		// segments.
		boundaries, err := k.log.LoadTurnBoundaries(ctx, tenantID, sessionID, 0, q.Before, q.Turns+1, true)
		if err != nil {
			return EventRangeResult{}, err
		}
		start := int64(0)
		if len(boundaries) > q.Turns {
			start = boundaries[1]
		} else if len(boundaries) > 0 {
			start = boundaries[0]
		}
		first, last, count, err := streamPage(start-1, q.Before)
		if err != nil {
			return EventRangeResult{}, err
		}
		result.NextBeforeSeq, result.NextAfterSeq, result.Count = first, last, count
		if count == 0 {
			// before at/below the first row: no page edge, no sentinels.
			return result, nil
		}
		result.HasOlder, err = hasRowBefore(start)
		if err != nil {
			return EventRangeResult{}, err
		}
		result.HasNewer, err = hasRowAfter(q.Before - 1)
		if err != nil {
			return EventRangeResult{}, err
		}
		if result.FirstOrdinal, err = turnOrdinal(first); err != nil {
			return EventRangeResult{}, err
		}
		if result.LastOrdinal, err = turnOrdinal(last); err != nil {
			return EventRangeResult{}, err
		}
		return result, nil

	default:
		// Newest tail page: the newest Turns boundaries; the page runs from
		// the oldest of them (or the previous boundary if one more exists) to
		// the current tail, so a running turn is included as the last segment.
		boundaries, err := k.log.LoadTurnBoundaries(ctx, tenantID, sessionID, 0, 0, q.Turns+1, true)
		if err != nil {
			return EventRangeResult{}, err
		}
		start := int64(0)
		if len(boundaries) > q.Turns {
			start = boundaries[1]
		} else if len(boundaries) > 0 {
			start = boundaries[0]
		}
		first, last, count, err := streamPage(start-1, 0)
		if err != nil {
			return EventRangeResult{}, err
		}
		result.NextBeforeSeq, result.NextAfterSeq, result.Count = first, last, count
		if count == 0 {
			return result, nil
		}
		result.HasOlder, err = hasRowBefore(start)
		if err != nil {
			return EventRangeResult{}, err
		}
		// A tail page has nothing newer by definition.
		result.HasNewer = false
		if result.FirstOrdinal, err = turnOrdinal(first); err != nil {
			return EventRangeResult{}, err
		}
		if result.LastOrdinal, err = turnOrdinal(last); err != nil {
			return EventRangeResult{}, err
		}
		return result, nil
	}
}
