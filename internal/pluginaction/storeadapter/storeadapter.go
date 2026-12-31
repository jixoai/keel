// Package storeadapter implements pluginaction.Store over the dialect-neutral
// core store (internal/store). It is the only adapter the serving graph wires:
// PostgreSQL and the SQLite tenant file answer the same contract through the
// core store, so this package never holds a driver handle or a SQLite handle.
package storeadapter

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginaction"
	"github.com/jixoai/keel/internal/store"
)

// Store adapts *store.Store to pluginaction.Store.
type Store struct {
	core *store.Store
}

var _ pluginaction.Store = (*Store)(nil)

// New builds the adapter over an opened store.
func New(core *store.Store) *Store { return &Store{core: core} }

// Enqueue implements pluginaction.Store.
func (s *Store) Enqueue(ctx context.Context, task pluginaction.Task) (pluginaction.Task, bool, error) {
	row, created, err := s.core.EnqueuePluginAction(ctx, rowOf(task))
	if err != nil {
		return pluginaction.Task{}, false, contractError(err)
	}
	return taskOf(row), created, nil
}

// Get implements pluginaction.Store.
func (s *Store) Get(ctx context.Context, tenantID, taskID uuid.UUID) (pluginaction.Task, error) {
	row, err := s.core.GetPluginAction(ctx, tenantID, taskID)
	if err != nil {
		return pluginaction.Task{}, contractError(err)
	}
	return taskOf(row), nil
}

// Claim implements pluginaction.Store.
func (s *Store) Claim(ctx context.Context, tenantID uuid.UUID, owner string, lease time.Duration) (pluginaction.Task, bool, error) {
	row, ok, err := s.core.ClaimPluginAction(ctx, tenantID, owner, lease)
	if err != nil {
		return pluginaction.Task{}, false, contractError(err)
	}
	return taskOf(row), ok, nil
}

// Renew implements pluginaction.Store.
func (s *Store) Renew(ctx context.Context, tenantID, taskID uuid.UUID, owner string, lease time.Duration) (bool, error) {
	ok, err := s.core.RenewPluginAction(ctx, tenantID, taskID, owner, lease)
	return ok, contractError(err)
}

// Settle implements pluginaction.Store.
func (s *Store) Settle(ctx context.Context, tenantID, taskID uuid.UUID, owner string, outcome pluginaction.Outcome) (bool, error) {
	ok, err := s.core.SettlePluginAction(ctx, tenantID, taskID, owner, string(outcome.State),
		outcome.Result, outcome.ErrorCode, outcome.ErrorMessage)
	return ok, contractError(err)
}

// MarkUnknown implements pluginaction.Store.
func (s *Store) MarkUnknown(ctx context.Context, tenantID, taskID uuid.UUID, owner, reason string) (bool, error) {
	ok, err := s.core.MarkPluginActionUnknown(ctx, tenantID, taskID, owner, reason)
	return ok, contractError(err)
}

// Retry implements pluginaction.Store.
func (s *Store) Retry(ctx context.Context, tenantID, taskID uuid.UUID, owner string, maxAttempts int) (pluginaction.Task, error) {
	row, err := s.core.RetryPluginAction(ctx, tenantID, taskID, owner, maxAttempts)
	if err != nil {
		return pluginaction.Task{}, contractError(err)
	}
	return taskOf(row), nil
}

// RequeueUnknown implements pluginaction.Store.
func (s *Store) RequeueUnknown(ctx context.Context, tenantID, taskID uuid.UUID, maxAttempts int) (pluginaction.Task, error) {
	row, err := s.core.RequeueUnknownPluginAction(ctx, tenantID, taskID, maxAttempts)
	if err != nil {
		return pluginaction.Task{}, contractError(err)
	}
	return taskOf(row), nil
}

// ResolveSettle implements pluginaction.Store.
func (s *Store) ResolveSettle(ctx context.Context, tenantID, taskID uuid.UUID, outcome pluginaction.Outcome) (pluginaction.Task, error) {
	row, err := s.core.ResolvePluginAction(ctx, tenantID, taskID, string(outcome.State),
		outcome.Result, outcome.ErrorCode, outcome.ErrorMessage)
	if err != nil {
		return pluginaction.Task{}, contractError(err)
	}
	return taskOf(row), nil
}

// Fail implements pluginaction.Store.
func (s *Store) Fail(ctx context.Context, tenantID, taskID uuid.UUID, code, message string) (pluginaction.Task, error) {
	row, err := s.core.FailPluginAction(ctx, tenantID, taskID, code, message)
	if err != nil {
		return pluginaction.Task{}, contractError(err)
	}
	return taskOf(row), nil
}

// ExpireLeases implements pluginaction.Store.
func (s *Store) ExpireLeases(ctx context.Context, tenantID uuid.UUID, now time.Time) ([]pluginaction.Task, error) {
	rows, err := s.core.ExpirePluginActionLeases(ctx, tenantID, now)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]pluginaction.Task, 0, len(rows))
	for _, row := range rows {
		out = append(out, taskOf(row))
	}
	return out, nil
}

// RecoverRunning implements pluginaction.Store.
func (s *Store) RecoverRunning(ctx context.Context, tenantID uuid.UUID, reason string) ([]pluginaction.Task, error) {
	rows, err := s.core.RecoverRunningPluginActions(ctx, tenantID, reason)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]pluginaction.Task, 0, len(rows))
	for _, row := range rows {
		out = append(out, taskOf(row))
	}
	return out, nil
}

// ListByState implements pluginaction.Store.
func (s *Store) ListByState(ctx context.Context, tenantID uuid.UUID, state pluginaction.State, limit int) ([]pluginaction.Task, error) {
	rows, err := s.core.ListPluginActionsByState(ctx, tenantID, string(state), limit)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]pluginaction.Task, 0, len(rows))
	for _, row := range rows {
		out = append(out, taskOf(row))
	}
	return out, nil
}

// List implements pluginaction.Store.
func (s *Store) List(ctx context.Context, tenantID uuid.UUID, limit int) ([]pluginaction.Task, error) {
	rows, err := s.core.ListPluginActions(ctx, tenantID, limit)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]pluginaction.Task, 0, len(rows))
	for _, row := range rows {
		out = append(out, taskOf(row))
	}
	return out, nil
}

func contractError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrPluginActionNotFound):
		return pluginaction.ErrTaskNotFound
	case errors.Is(err, store.ErrPluginActionConflict):
		return pluginaction.ErrIdempotencyConflict
	case errors.Is(err, store.ErrPluginActionNotOwned):
		return pluginaction.ErrNotOwned
	case errors.Is(err, store.ErrPluginActionWrongState):
		return pluginaction.ErrNotResolvable
	default:
		return err
	}
}

func rowOf(task pluginaction.Task) store.PluginActionTaskRow {
	return store.PluginActionTaskRow{
		ID:             task.ID,
		TenantID:       task.TenantID,
		PluginID:       task.PluginID,
		Method:         task.Method,
		Capability:     task.Capability,
		IdempotencyKey: task.IdempotencyKey,
		Payload:        task.Payload,
		PayloadSHA256:  task.PayloadSHA256,
		RetrySafe:      task.RetrySafe,
		State:          string(task.State),
		Attempts:       task.Attempts,
		LeaseOwner:     task.LeaseOwner,
		LeaseExpiresAt: task.LeaseExpiresAt,
		Result:         task.Result,
		ErrorCode:      task.ErrorCode,
		ErrorMessage:   task.ErrorMessage,
		PreviousOwner:  task.PreviousOwner,
		CreatedAt:      task.CreatedAt,
		UpdatedAt:      task.UpdatedAt,
		SettledAt:      task.SettledAt,
	}
}

func taskOf(row store.PluginActionTaskRow) pluginaction.Task {
	return pluginaction.Task{
		ID:             row.ID,
		TenantID:       row.TenantID,
		PluginID:       row.PluginID,
		Method:         row.Method,
		Capability:     row.Capability,
		IdempotencyKey: row.IdempotencyKey,
		Payload:        json.RawMessage(row.Payload),
		PayloadSHA256:  row.PayloadSHA256,
		RetrySafe:      row.RetrySafe,
		State:          pluginaction.State(row.State),
		Attempts:       row.Attempts,
		LeaseOwner:     row.LeaseOwner,
		LeaseExpiresAt: row.LeaseExpiresAt,
		Result:         json.RawMessage(row.Result),
		ErrorCode:      row.ErrorCode,
		ErrorMessage:   row.ErrorMessage,
		PreviousOwner:  row.PreviousOwner,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
		SettledAt:      row.SettledAt,
	}
}
