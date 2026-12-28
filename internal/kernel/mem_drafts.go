package kernel

// Durable streaming drafts on MemStore (issue #680).

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

func (m *MemStore) draftSession(tenantID, sessionID uuid.UUID) (*memSession, error) {
	s, ok := m.sessions[Scope{TenantID: tenantID, SessionID: sessionID}]
	if !ok {
		return nil, fmt.Errorf("memstore: session: %w", ErrNotFound)
	}
	return s, nil
}

// AppendDraft stores one bounded draft chunk.
func (m *MemStore) AppendDraft(ctx context.Context, tenantID, sessionID uuid.UUID, chunk DraftChunk) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.draftSession(tenantID, sessionID)
	if err != nil {
		return err
	}
	if s.drafts == nil {
		s.drafts = map[string][]DraftChunk{}
	}
	if chunk.CreatedAt.IsZero() {
		chunk.CreatedAt = m.now()
	}
	chunks := s.drafts[chunk.AttemptID]
	for i := range chunks {
		if chunks[i].Seq == chunk.Seq {
			chunks[i].Kind = chunk.Kind
			chunks[i].Payload = chunk.Payload
			return nil
		}
	}
	chunks = append(chunks, chunk)
	sort.SliceStable(chunks, func(i, j int) bool { return chunks[i].Seq < chunks[j].Seq })
	s.drafts[chunk.AttemptID] = chunks
	return nil
}

// DeleteDraftAttempt removes every chunk of one attempt.
func (m *MemStore) DeleteDraftAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.draftSession(tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	n := int64(len(s.drafts[attemptID]))
	delete(s.drafts, attemptID)
	return n, nil
}

// DeleteDraftAttemptsExcept removes every attempt's chunks except keep.
func (m *MemStore) DeleteDraftAttemptsExcept(ctx context.Context, tenantID, sessionID uuid.UUID, keep string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.draftSession(tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	var n int64
	for attempt, chunks := range s.drafts {
		if attempt == keep {
			continue
		}
		n += int64(len(chunks))
		delete(s.drafts, attempt)
	}
	return n, nil
}

// ListDraft returns one attempt's chunks in sequence order.
func (m *MemStore) ListDraft(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string, limit int) ([]DraftChunk, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.draftSession(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	chunks := s.drafts[attemptID]
	if len(chunks) > limit {
		chunks = chunks[:limit]
	}
	out := make([]DraftChunk, len(chunks))
	copy(out, chunks)
	return out, nil
}

// PruneDrafts deletes the oldest chunks until retained bytes fit maxBytes.
func (m *MemStore) PruneDrafts(ctx context.Context, tenantID, sessionID uuid.UUID, maxBytes int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if maxBytes <= 0 {
		return 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.draftSession(tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	type entry struct {
		attempt string
		chunk   DraftChunk
	}
	var all []entry
	var total int64
	for attempt, chunks := range s.drafts {
		for _, c := range chunks {
			all = append(all, entry{attempt, c})
			total += int64(len(c.Payload))
		}
	}
	if total <= maxBytes {
		return 0, nil
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].chunk.CreatedAt.Equal(all[j].chunk.CreatedAt) {
			return all[i].chunk.CreatedAt.Before(all[j].chunk.CreatedAt)
		}
		if all[i].attempt != all[j].attempt {
			return all[i].attempt < all[j].attempt
		}
		return all[i].chunk.Seq < all[j].chunk.Seq
	})
	excess := total - maxBytes
	var pruned int64
	var freed int64
	drop := map[string]map[int64]bool{}
	for _, e := range all {
		if freed >= excess {
			break
		}
		freed += int64(len(e.chunk.Payload))
		pruned++
		if drop[e.attempt] == nil {
			drop[e.attempt] = map[int64]bool{}
		}
		drop[e.attempt][e.chunk.Seq] = true
	}
	for attempt, seqs := range drop {
		chunks := s.drafts[attempt]
		kept := chunks[:0]
		for _, c := range chunks {
			if seqs[c.Seq] {
				continue
			}
			kept = append(kept, c)
		}
		if len(kept) == 0 {
			delete(s.drafts, attempt)
		} else {
			s.drafts[attempt] = kept
		}
	}
	return pruned, nil
}

var _ = time.Now
