package pluginaction

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// memoryStore is the in-memory reference implementation used by unit tests and
// only by them. The serving graph always wires the durable adapter; there is
// no in-memory fallback in product code.
type memoryStore struct {
	mu    sync.Mutex
	now   func() time.Time
	tasks map[uuid.UUID]*Task
}

func newMemoryStore(now func() time.Time) *memoryStore {
	if now == nil {
		now = time.Now
	}
	return &memoryStore{now: now, tasks: make(map[uuid.UUID]*Task)}
}

func cloneTask(task Task) Task {
	task.Payload = append(json.RawMessage(nil), task.Payload...)
	task.Result = append(json.RawMessage(nil), task.Result...)
	if task.LeaseExpiresAt != nil {
		value := *task.LeaseExpiresAt
		task.LeaseExpiresAt = &value
	}
	if task.SettledAt != nil {
		value := *task.SettledAt
		task.SettledAt = &value
	}
	return task
}

func (m *memoryStore) Enqueue(_ context.Context, task Task) (Task, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.tasks {
		if existing.TenantID == task.TenantID && existing.PluginID == task.PluginID &&
			existing.Method == task.Method && existing.IdempotencyKey == task.IdempotencyKey {
			if existing.PayloadSHA256 != task.PayloadSHA256 {
				return Task{}, false, ErrIdempotencyConflict
			}
			return cloneTask(*existing), false, nil
		}
	}
	now := m.now().UTC()
	task.State = StatePending
	task.Attempts = 0
	task.CreatedAt = now
	task.UpdatedAt = now
	stored := cloneTask(task)
	m.tasks[task.ID] = &stored
	return cloneTask(stored), true, nil
}

func (m *memoryStore) Get(_ context.Context, tenantID, taskID uuid.UUID) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID {
		return Task{}, ErrTaskNotFound
	}
	return cloneTask(*task), nil
}

func (m *memoryStore) Claim(_ context.Context, tenantID uuid.UUID, owner string, lease time.Duration) (Task, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	candidates := make([]Task, 0)
	for _, task := range m.tasks {
		if task.TenantID == tenantID && task.State == StatePending {
			candidates = append(candidates, *task)
		}
	}
	if len(candidates) == 0 {
		return Task{}, false, nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].ID.String() < candidates[j].ID.String()
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	task := m.tasks[candidates[0].ID]
	now := m.now().UTC()
	expires := now.Add(lease)
	task.State = StateRunning
	task.Attempts++
	task.LeaseOwner = owner
	task.LeaseExpiresAt = &expires
	task.UpdatedAt = now
	return cloneTask(*task), true, nil
}

func (m *memoryStore) Renew(_ context.Context, tenantID, taskID uuid.UUID, owner string, lease time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State != StateRunning || task.LeaseOwner != owner {
		return false, nil
	}
	now := m.now().UTC()
	if task.LeaseExpiresAt == nil || !task.LeaseExpiresAt.After(now) {
		return false, nil
	}
	expires := now.Add(lease)
	task.LeaseExpiresAt = &expires
	task.UpdatedAt = now
	return true, nil
}

func (m *memoryStore) Settle(_ context.Context, tenantID, taskID uuid.UUID, owner string, outcome Outcome) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State != StateRunning || task.LeaseOwner != owner {
		return false, nil
	}
	now := m.now().UTC()
	if task.LeaseExpiresAt == nil || !task.LeaseExpiresAt.After(now) {
		return false, nil
	}
	task.State = outcome.State
	task.Result = append(json.RawMessage(nil), outcome.Result...)
	task.ErrorCode = outcome.ErrorCode
	task.ErrorMessage = outcome.ErrorMessage
	task.LeaseOwner = ""
	task.LeaseExpiresAt = nil
	task.SettledAt = &now
	task.UpdatedAt = now
	return true, nil
}

func (m *memoryStore) MarkUnknown(_ context.Context, tenantID, taskID uuid.UUID, owner, reason string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State != StateRunning || task.LeaseOwner != owner {
		return false, nil
	}
	now := m.now().UTC()
	task.State = StateUnknown
	task.PreviousOwner = task.LeaseOwner
	task.LeaseOwner = ""
	task.LeaseExpiresAt = nil
	task.ErrorCode = "outcome_unknown"
	task.ErrorMessage = reason
	task.UpdatedAt = now
	return true, nil
}

func (m *memoryStore) Retry(_ context.Context, tenantID, taskID uuid.UUID, owner string, maxAttempts int) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State != StateRunning || task.LeaseOwner != owner {
		return Task{}, ErrNotOwned
	}
	now := m.now().UTC()
	task.LeaseOwner = ""
	task.LeaseExpiresAt = nil
	task.UpdatedAt = now
	if task.Attempts < maxAttempts {
		task.State = StatePending
		task.ErrorCode = ""
		task.ErrorMessage = ""
		task.SettledAt = nil
	} else {
		task.State = StateFailed
		task.ErrorCode = "attempts_exhausted"
		task.ErrorMessage = "the task exceeded its retry budget without a stored outcome"
		task.SettledAt = &now
	}
	return cloneTask(*task), nil
}

func (m *memoryStore) RequeueUnknown(_ context.Context, tenantID, taskID uuid.UUID, maxAttempts int) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State != StateUnknown {
		return Task{}, ErrNotResolvable
	}
	now := m.now().UTC()
	task.LeaseOwner = ""
	task.LeaseExpiresAt = nil
	task.UpdatedAt = now
	switch {
	case task.RetrySafe && task.Attempts < maxAttempts:
		task.State = StatePending
		task.ErrorCode = ""
		task.ErrorMessage = ""
		task.SettledAt = nil
	case task.RetrySafe:
		task.State = StateFailed
		task.ErrorCode = "attempts_exhausted"
		task.ErrorMessage = "the task exceeded its retry budget without a stored outcome"
		task.SettledAt = &now
	default:
		task.State = StateFailed
		task.ErrorCode = "outcome_unknown"
		task.ErrorMessage = "the plugin has no record of this action and it is not retry-safe"
		task.SettledAt = &now
	}
	return cloneTask(*task), nil
}

func (m *memoryStore) ResolveSettle(_ context.Context, tenantID, taskID uuid.UUID, outcome Outcome) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State != StateUnknown {
		return Task{}, ErrNotResolvable
	}
	now := m.now().UTC()
	task.State = outcome.State
	task.Result = append(json.RawMessage(nil), outcome.Result...)
	task.ErrorCode = outcome.ErrorCode
	task.ErrorMessage = outcome.ErrorMessage
	task.LeaseOwner = ""
	task.LeaseExpiresAt = nil
	task.SettledAt = &now
	task.UpdatedAt = now
	return cloneTask(*task), nil
}

func (m *memoryStore) Fail(_ context.Context, tenantID, taskID uuid.UUID, code, message string) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.tasks[taskID]
	if !ok || task.TenantID != tenantID || task.State.Terminal() {
		return Task{}, ErrNotResolvable
	}
	now := m.now().UTC()
	task.State = StateFailed
	task.ErrorCode = code
	task.ErrorMessage = message
	task.LeaseOwner = ""
	task.LeaseExpiresAt = nil
	task.SettledAt = &now
	task.UpdatedAt = now
	return cloneTask(*task), nil
}

func (m *memoryStore) ExpireLeases(_ context.Context, tenantID uuid.UUID, now time.Time) ([]Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Task
	for _, task := range m.tasks {
		if task.TenantID != tenantID || task.State != StateRunning ||
			task.LeaseExpiresAt == nil || !task.LeaseExpiresAt.Before(now) {
			continue
		}
		task.State = StateUnknown
		task.PreviousOwner = task.LeaseOwner
		task.LeaseOwner = ""
		task.LeaseExpiresAt = nil
		task.ErrorCode = "lease_expired"
		task.ErrorMessage = "the dispatcher lease expired before the task settled"
		task.UpdatedAt = now
		out = append(out, cloneTask(*task))
	}
	return out, nil
}

func (m *memoryStore) RecoverRunning(_ context.Context, tenantID uuid.UUID, reason string) ([]Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now().UTC()
	var out []Task
	for _, task := range m.tasks {
		if task.TenantID != tenantID || task.State != StateRunning {
			continue
		}
		task.State = StateUnknown
		task.PreviousOwner = task.LeaseOwner
		task.LeaseOwner = ""
		task.LeaseExpiresAt = nil
		task.ErrorCode = "kernel_restart"
		task.ErrorMessage = reason
		task.UpdatedAt = now
		out = append(out, cloneTask(*task))
	}
	return out, nil
}

func (m *memoryStore) ListByState(_ context.Context, tenantID uuid.UUID, state State, limit int) ([]Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 200
	}
	var out []Task
	for _, task := range m.tasks {
		if task.TenantID == tenantID && task.State == state {
			out = append(out, cloneTask(*task))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memoryStore) List(_ context.Context, tenantID uuid.UUID, limit int) ([]Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 200
	}
	var out []Task
	for _, task := range m.tasks {
		if task.TenantID == tenantID {
			out = append(out, cloneTask(*task))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

var _ Store = (*memoryStore)(nil)

// errTestDependency is returned by a fake runtime that cannot be reached.
var errTestDependency = errors.New("test: dependency unavailable")
