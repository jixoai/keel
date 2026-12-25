package tasklog

// Projection freshness (jixoai/keel#137).
//
// A task write commits to the ledger first and materializes the projection
// after. A crash between the two leaves the projection behind the ledger: the
// card row still shows the previous title/status and the event stream is
// missing the committed fact. The ledger is intact, so the repair is a rebuild
// of exactly that session's projection from that same ledger — there is no
// second ledger, no second event store and no new write path (spec: 任务事件是
// 账本投影; 投影 MUST 可从账本重建).
//
// The probe is two session-scoped index lookups: the ledger's newest task.*
// sequence (partial index events_task_seq) and the projection's own newest
// sequence (task_events primary key). The projection is stale when its head is
// below the ledger's. The rebuild only runs when that is true; it reads the
// session ledger in replayChunk pages and replaces only that session's rows in
// one transaction (ReplaceSession), so it is bounded by the session, idempotent,
// and never a rewrite of other sessions' rows.
//
// The write path passes the sequence it just committed as the bound, so its own
// not-yet-projected event cannot mask an earlier gap; the read paths leave the
// bound open.

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
)

// ProjectionHealth is the evidence of one staleness probe: the two sequences
// the probe compared and, when the projection was behind, what the repair
// materialized. Tests assert on it; production only branches on Rebuilt.
type ProjectionHealth struct {
	// LedgerSeq is the newest committed task.* sequence the probe compared
	// against (bounded by the caller's beforeSeq on the write path).
	LedgerSeq int64
	// ProjectedSeq is the newest task.* sequence the projection held at probe
	// time, before any repair.
	ProjectedSeq int64
	// Rebuilt is true when the probe found the projection behind the ledger and
	// rebuilt it from the ledger.
	Rebuilt bool
	// Stats is the rebuild's row counts (zero when Rebuilt is false).
	Stats Stats
}

// VerifyProjection certifies one session's task projection against its ledger
// and rebuilds it from the ledger when it is behind. It is the same check every
// read and write gate runs; it exists as a named call for operators and tests
// that want the evidence (which sequences were compared, whether a rebuild ran,
// how many rows it wrote) without guessing from the rows.
func (s *Service) VerifyProjection(ctx context.Context, scope kernel.Scope) (ProjectionHealth, error) {
	if err := s.ready(); err != nil {
		return ProjectionHealth{}, err
	}
	return s.ensureProjectionFresh(ctx, scope, 0)
}

// ensureProjectionFresh compares one session's projection head with its ledger
// head and rebuilds the projection from the ledger when it is behind.
//
// beforeSeq bounds the ledger side of the comparison: 0 means "the newest task
// event", and the write path passes the sequence it just committed so an event
// that is in the ledger but not yet in the projection does not mask a real gap
// below it.
//
// The probe needs the ledger (Reader). A projection-only wiring (the panel's
// read-only service, tests) answers "nothing to compare": it has no ledger to
// repair from.
func (s *Service) ensureProjectionFresh(ctx context.Context, scope kernel.Scope, beforeSeq int64) (ProjectionHealth, error) {
	var health ProjectionHealth
	if s.reader == nil || s.projection == nil || scope.IsZero() {
		return health, nil
	}
	ledgerSeq, err := s.reader.TaskLedgerSeq(ctx, scope, beforeSeq)
	if err != nil {
		// A missing session has no task facts to certify; the caller's own
		// projection read answers its (not) found state without a repair.
		if errors.Is(err, kernel.ErrNotFound) {
			return health, nil
		}
		return health, fmt.Errorf("tasklog: freshness probe %s: %w", scope, err)
	}
	projectedSeq, err := s.projection.ProjectedSeq(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return health, err
	}
	health.LedgerSeq, health.ProjectedSeq = ledgerSeq, projectedSeq
	if projectedSeq >= ledgerSeq {
		return health, nil
	}
	stats, err := s.rebuildFromLedger(ctx, scope)
	if err != nil {
		return health, err
	}
	health.Rebuilt = true
	health.Stats = stats
	return health, nil
}

// findSessionCardByKey scans one session's cards for a caller idempotency key.
// The lookup runs after projection certification (or a rebuild on miss), so it
// also finds a card whose create event committed before its projection row.
func (s *Service) findSessionCardByKey(ctx context.Context, scope kernel.Scope, key string) (Card, bool, error) {
	if key == "" {
		return Card{}, false, nil
	}
	cards, err := s.projection.ListCards(ctx, scope.TenantID, &scope.SessionID, nil, "")
	if err != nil {
		return Card{}, false, err
	}
	for _, card := range cards {
		if card.IdempotencyKey == key {
			return card, true, nil
		}
	}
	return Card{}, false, nil
}

// findSessionCardByID searches the whole session for a card id (used when a
// concurrent caller won a minted id we did not choose).
func (s *Service) findSessionCardByID(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) (Card, bool, error) {
	cards, err := s.projection.ListCards(ctx, scope.TenantID, &scope.SessionID, nil, "")
	if err != nil {
		return Card{}, false, err
	}
	for _, card := range cards {
		if card.TaskID == taskID {
			return card, true, nil
		}
	}
	return Card{}, false, nil
}

// findSessionInitialCard returns the session's earliest initial card
// (origin=session, parent NULL), else the earliest existing card (legacy child
// card reuse), else not found. A newly minted initial card is never created
// when any card can serve the session.
func (s *Service) findSessionInitialCard(ctx context.Context, scope kernel.Scope) (Card, bool, error) {
	cards, err := s.projection.ListCards(ctx, scope.TenantID, &scope.SessionID, nil, "")
	if err != nil {
		return Card{}, false, err
	}
	if len(cards) == 0 {
		return Card{}, false, nil
	}
	sortCardsEarliest(cards)
	for _, card := range cards {
		if card.Origin == OriginSession && card.ParentTaskID == nil {
			return card, true, nil
		}
	}
	return cards[0], true, nil
}

func sortCardsEarliest(cards []Card) {
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].CreatedSeq != cards[j].CreatedSeq {
			return cards[i].CreatedSeq < cards[j].CreatedSeq
		}
		if !cards[i].CreatedAt.Equal(cards[j].CreatedAt) {
			return cards[i].CreatedAt.Before(cards[j].CreatedAt)
		}
		return cards[i].TaskID.String() < cards[j].TaskID.String()
	})
}

// rebuildFromLedger is RebuildSession without the writer requirement. The panel
// and the card gate repair the projection, and neither needs the commit seam:
// they derive rows from the ledger they can already read.
func (s *Service) rebuildFromLedger(ctx context.Context, scope kernel.Scope) (Stats, error) {
	if s.reader == nil || s.projection == nil {
		return Stats{}, ErrNoBackend
	}
	if scope.IsZero() {
		return Stats{}, fmt.Errorf("%w: tenant and session are required", ErrTaskRequired)
	}
	var ledger []kernel.Event
	var after int64
	for {
		page, err := s.reader.LoadEvents(ctx, scope, after, replayChunk)
		if err != nil {
			return Stats{}, fmt.Errorf("tasklog: rebuild read %s: %w", scope, err)
		}
		if len(page) == 0 {
			break
		}
		ledger = append(ledger, page...)
		after = page[len(page)-1].Seq
		if len(page) < replayChunk {
			break
		}
	}
	cards, events, err := buildProjection(scope, ledger, s.now)
	if err != nil {
		return Stats{}, err
	}
	if err := s.projection.ReplaceSession(ctx, scope.TenantID, scope.SessionID, cards, events); err != nil {
		return Stats{}, err
	}
	return Stats{Events: len(events), Cards: len(cards)}, nil
}
