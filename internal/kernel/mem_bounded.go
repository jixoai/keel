package kernel

// Bounded read facts on MemStore (the in-memory fake, issue #680). These
// mirror the SQL stores' semantics over the in-memory event slice; tests use
// them to prove the runner path reads bounded facts without loading the whole
// log.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// LatestEventSeq returns the newest committed sequence, or 0 when empty.
func (m *MemStore) LatestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return 0, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	if len(s.events) == 0 {
		return 0, nil
	}
	return s.events[len(s.events)-1].Seq, nil
}

// EventAt returns one event by sequence.
func (m *MemStore) EventAt(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (Event, bool, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return Event{}, false, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	for i := range s.events {
		if s.events[i].Seq == seq {
			return cloneEvent(s.events[i]), true, nil
		}
	}
	return Event{}, false, nil
}

// LastEventOfKind returns the newest event of kind.
func (m *MemStore) LastEventOfKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (Event, bool, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return Event{}, false, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	for i := len(s.events) - 1; i >= 0; i-- {
		if s.events[i].Kind == kind {
			return cloneEvent(s.events[i]), true, nil
		}
	}
	return Event{}, false, nil
}

// HasEventKind reports whether the session carries any event of kind.
func (m *MemStore) HasEventKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return false, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	for i := range s.events {
		if s.events[i].Kind == kind {
			return true, nil
		}
	}
	return false, nil
}

// CountEventsOfKindAfter counts events of kind with seq > afterSeq.
func (m *MemStore) CountEventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return 0, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	var n int64
	for i := range s.events {
		if s.events[i].Seq > afterSeq && s.events[i].Kind == kind {
			n++
		}
	}
	return n, nil
}

// EventsOfKindAfter returns a bounded ascending page of events of kind.
func (m *MemStore) EventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64, limit int) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return nil, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	out := make([]Event, 0, limit)
	for i := range s.events {
		if s.events[i].Seq <= afterSeq || s.events[i].Kind != kind {
			continue
		}
		out = append(out, cloneEvent(s.events[i]))
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// ExistsEventKindBetween reports whether an event of kind sits in
// (afterSeq, beforeSeq).
func (m *MemStore) ExistsEventKindBetween(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq, beforeSeq int64) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return false, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	for i := range s.events {
		ev := s.events[i]
		if ev.Kind != kind || ev.Seq <= afterSeq {
			continue
		}
		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		return true, nil
	}
	return false, nil
}

// UnreadInputs computes the consumption fold in memory.
func (m *MemStore) UnreadInputs(ctx context.Context, tenantID, sessionID uuid.UUID, readWatermark int64) (UnreadInputState, error) {
	if err := ctx.Err(); err != nil {
		return UnreadInputState{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return UnreadInputState{}, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	return foldUnreadInputs(s.events, readWatermark), nil
}

// LatestSelection returns the newest input selection fact.
func (m *MemStore) LatestSelection(ctx context.Context, tenantID, sessionID uuid.UUID) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return nil, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	for i := len(s.events) - 1; i >= 0; i-- {
		ev := s.events[i]
		if ev.Kind != KindUserMessage && ev.Kind != KindResumeAttempt {
			continue
		}
		var payload struct {
			Selection json.RawMessage `json:"selection"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			continue
		}
		trimmed := strings.TrimSpace(string(payload.Selection))
		if trimmed == "" || trimmed == "null" {
			continue
		}
		return json.RawMessage(trimmed), nil
	}
	return nil, nil
}

// LatestAssistantAnswerSeq returns the newest non-failed assistant seq.
func (m *MemStore) LatestAssistantAnswerSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return 0, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	for i := len(s.events) - 1; i >= 0; i-- {
		ev := s.events[i]
		if ev.Kind != KindAssistantMessage {
			continue
		}
		var payload struct {
			StopReason string `json:"stopReason"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err == nil &&
			(payload.StopReason == "error" || payload.StopReason == "aborted") {
			continue
		}
		return ev.Seq, nil
	}
	return 0, nil
}

// CompactionsByRequest returns compaction events naming requestID, newest
// first, bounded by beforeSeq and limit.
func (m *MemStore) CompactionsByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, beforeSeq int64, limit int) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return nil, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	out := make([]Event, 0, limit)
	for i := len(s.events) - 1; i >= 0; i-- {
		ev := s.events[i]
		if ev.Kind != KindCompaction {
			continue
		}
		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		var payload struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil || payload.RequestID != requestID {
			continue
		}
		out = append(out, cloneEvent(ev))
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
