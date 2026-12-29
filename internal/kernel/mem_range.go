package kernel

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// LoadEventsReverse reads up to limit events with seq < beforeSeq, returned
// in ascending seq order.
func (m *MemStore) LoadEventsReverse(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64, limit int) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit == 0 {
		return []Event{}, nil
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
		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		out = append(out, cloneEvent(ev))
		if len(out) >= limit {
			break
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// LoadTurnBoundaries returns up to limit user.message seqs in ascending order.
func (m *MemStore) LoadTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq, beforeSeq int64, limit int, reverse bool) ([]int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return []int64{}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return nil, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	out := make([]int64, 0, limit)
	if reverse {
		for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
			ev := s.events[i]
			if !isTurnBoundaryEvent(ev) {
				continue
			}
			if afterSeq > 0 && ev.Seq <= afterSeq {
				continue
			}
			if beforeSeq > 0 && ev.Seq >= beforeSeq {
				continue
			}
			out = append(out, ev.Seq)
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out, nil
	}
	for _, ev := range s.events {
		if !isTurnBoundaryEvent(ev) {
			continue
		}
		if afterSeq > 0 && ev.Seq <= afterSeq {
			continue
		}
		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		out = append(out, ev.Seq)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// isTurnBoundaryEvent reports whether an event starts a chat turn segment: a
// committed user.message that is not a guide/steer input. Guide inputs merge
// into the running turn (the chat surface opens no turn for them), so they are
// not boundaries (jixoai/keel#687 review).
func isTurnBoundaryEvent(ev Event) bool {
	return ev.Kind == KindUserMessage && kernelInputDelivery(ev.Payload) != DeliveryGuide
}

// CountTurnBoundaries counts user.message boundaries with seq < beforeSeq
// in the session.
func (m *MemStore) CountTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return 0, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	count := 0
	for _, ev := range s.events {
		if !isTurnBoundaryEvent(ev) {
			continue
		}
		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		count++
	}
	return count, nil
}
