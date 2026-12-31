package tasklog

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// SQLiteProjection is the SQLite implementation of Projection. It maps the
// store's row types onto the tasklog domain types and translates the store's
// not-found sentinel, so callers only ever branch on tasklog errors. SQLite
// (github.com/liustack/sqlite) is the only storage backend (issue #749).
type SQLiteProjection struct {
	store *store.Store
}

// NewSQLiteProjection wraps the application store.
func NewSQLiteProjection(st *store.Store) *SQLiteProjection {
	return &SQLiteProjection{store: st}
}

func cardFromRow(row store.TaskCardRow) Card {
	return Card{
		TenantID:       row.TenantID,
		SessionID:      row.SessionID,
		TaskID:         row.TaskID,
		ParentTaskID:   row.ParentTaskID,
		Title:          row.Title,
		Status:         row.Status,
		Origin:         row.Origin,
		OriginSeq:      row.OriginSeq,
		CreatedSeq:     row.CreatedSeq,
		UpdatedSeq:     row.UpdatedSeq,
		ClosedSeq:      row.ClosedSeq,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
		IdempotencyKey: row.IdempotencyKey,
	}
}

func cardToRow(card Card) store.TaskCardRow {
	return store.TaskCardRow{
		TenantID:       card.TenantID,
		SessionID:      card.SessionID,
		TaskID:         card.TaskID,
		ParentTaskID:   card.ParentTaskID,
		Title:          card.Title,
		Status:         card.Status,
		Origin:         card.Origin,
		OriginSeq:      card.OriginSeq,
		CreatedSeq:     card.CreatedSeq,
		UpdatedSeq:     card.UpdatedSeq,
		ClosedSeq:      card.ClosedSeq,
		IdempotencyKey: card.IdempotencyKey,
	}
}

func eventFromRow(row store.TaskEventRow) Event {
	return Event{
		TaskID:    row.TaskID,
		Kind:      row.Kind,
		Seq:       row.Seq,
		Payload:   row.Payload,
		CreatedAt: row.CreatedAt,
	}
}

// GetCard reads one card of a session.
func (p *SQLiteProjection) GetCard(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) (Card, error) {
	row, err := p.store.GetTaskCardRow(ctx, tenantID, sessionID, taskID)
	if errors.Is(err, store.ErrTaskCardNotFound) {
		return Card{}, ErrTaskNotFound
	}
	if err != nil {
		return Card{}, err
	}
	return cardFromRow(row), nil
}

// GetCardByID reads a card by its tenant-wide id.
func (p *SQLiteProjection) GetCardByID(ctx context.Context, tenantID, taskID uuid.UUID) (Card, error) {
	row, err := p.store.GetTaskCardRowByID(ctx, tenantID, taskID)
	if errors.Is(err, store.ErrTaskCardNotFound) {
		return Card{}, ErrTaskNotFound
	}
	if err != nil {
		return Card{}, err
	}
	return cardFromRow(row), nil
}

// ListCards lists cards with the optional filters.
func (p *SQLiteProjection) ListCards(ctx context.Context, tenantID uuid.UUID, sessionID, parentTaskID *uuid.UUID, status string) ([]Card, error) {
	rows, err := p.store.ListTaskCardRows(ctx, tenantID, sessionID, parentTaskID, status)
	if err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(rows))
	for _, row := range rows {
		out = append(out, cardFromRow(row))
	}
	return out, nil
}

// ListPanelCards reads a bounded page of the session's cards in creation order.
func (p *SQLiteProjection) ListPanelCards(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]Card, error) {
	rows, err := p.store.ListTaskCardRowsInCreationOrder(ctx, tenantID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(rows))
	for _, row := range rows {
		out = append(out, cardFromRow(row))
	}
	return out, nil
}

// ListChildCards reads the cards linked to any card of the named session.
func (p *SQLiteProjection) ListChildCards(ctx context.Context, tenantID, parentSessionID uuid.UUID, limit int, afterUpdatedAt *time.Time, afterTaskID *uuid.UUID) ([]Card, error) {
	rows, err := p.store.ListChildTaskCardRows(ctx, tenantID, parentSessionID, limit, afterUpdatedAt, afterTaskID)
	if err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(rows))
	for _, row := range rows {
		out = append(out, cardFromRow(row))
	}
	return out, nil
}

// ListEvents reads one card's projected events in ledger order.
func (p *SQLiteProjection) ListEvents(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) ([]Event, error) {
	rows, err := p.store.ListTaskEventRows(ctx, tenantID, sessionID, taskID)
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventFromRow(row))
	}
	return out, nil
}

// ListSessionEvents reads the newest limit projected task events, in ledger
// order (limit <= 0 reads the whole stream).
func (p *SQLiteProjection) ListSessionEvents(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]Event, error) {
	rows, err := p.store.ListSessionTaskEventRows(ctx, tenantID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventFromRow(row))
	}
	return out, nil
}

// ListSessionAttachmentEvents reads the newest limit attach/detach events, in
// ledger order (limit <= 0 reads every one).
func (p *SQLiteProjection) ListSessionAttachmentEvents(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]Event, error) {
	rows, err := p.store.ListSessionTaskAttachmentEventRows(ctx, tenantID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventFromRow(row))
	}
	return out, nil
}

// CountEvents reports the projection size (consistency assertions).
func (p *SQLiteProjection) CountEvents(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	return p.store.CountTaskEvents(ctx, tenantID, sessionID)
}

// ProjectedSeq reports the newest sequence this projection materialized.
func (p *SQLiteProjection) ProjectedSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	return p.store.TaskProjectionSeq(ctx, tenantID, sessionID)
}

// ApplyEvent materializes one committed event and, when it changes a card, that
// card row — in one store transaction.
func (p *SQLiteProjection) ApplyEvent(ctx context.Context, tenantID, sessionID uuid.UUID, event Event, card *Card) error {
	var row *store.TaskCardRow
	if card != nil {
		converted := cardToRow(*card)
		row = &converted
	}
	return p.store.ApplyTaskProjection(ctx, tenantID, sessionID, store.TaskEventRow{
		TenantID:  tenantID,
		SessionID: sessionID,
		Seq:       event.Seq,
		TaskID:    event.TaskID,
		Kind:      event.Kind,
		Payload:   event.Payload,
	}, row)
}

// InsertEvent materializes one committed event row only (fixtures).
func (p *SQLiteProjection) InsertEvent(ctx context.Context, tenantID, sessionID uuid.UUID, event Event) error {
	return p.store.InsertTaskEventRow(ctx, store.TaskEventRow{
		TenantID:  tenantID,
		SessionID: sessionID,
		Seq:       event.Seq,
		TaskID:    event.TaskID,
		Kind:      event.Kind,
		Payload:   event.Payload,
	})
}

// ReplaceSession swaps one session's projection for a rebuilt one.
func (p *SQLiteProjection) ReplaceSession(ctx context.Context, tenantID, sessionID uuid.UUID, cards []Card, events []Event) error {
	rows := make([]store.TaskCardRow, 0, len(cards))
	for _, card := range cards {
		rows = append(rows, cardToRow(card))
	}
	eventRows := make([]store.TaskEventRow, 0, len(events))
	for _, event := range events {
		eventRows = append(eventRows, store.TaskEventRow{
			TenantID:  tenantID,
			SessionID: sessionID,
			Seq:       event.Seq,
			TaskID:    event.TaskID,
			Kind:      event.Kind,
			Payload:   event.Payload,
		})
	}
	return p.store.ReplaceTaskSessionProjection(ctx, tenantID, sessionID, rows, eventRows)
}

var _ Projection = (*SQLiteProjection)(nil)

// TaskPointers implementation: the active-task pointer is session row state in
// internal/store, so the production projection doubles as the pointer seam.
var _ TaskPointers = (*SQLiteProjection)(nil)

// GetSessionActiveTaskID reads sessions.active_task_id.
func (p *SQLiteProjection) GetSessionActiveTaskID(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	return p.store.GetSessionActiveTaskID(ctx, tenantID, sessionID)
}

// SetSessionActiveTask rotates sessions.active_task_id after verifying the card
// belongs to the session.
func (p *SQLiteProjection) SetSessionActiveTask(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) error {
	return p.store.SetSessionActiveTask(ctx, tenantID, sessionID, taskID)
}
