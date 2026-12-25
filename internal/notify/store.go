package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// MemoryStore is the test double and the degraded no-database mode.
type MemoryStore struct {
	mu   sync.Mutex
	rows map[string]Notification
}

// NewMemoryStore builds an empty in-memory notification store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{rows: make(map[string]Notification)}
}

// Create inserts a row unless the notification id exists.
func (s *MemoryStore) Create(_ context.Context, row Notification) (Notification, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := storeKey(row.TenantID, row.NotificationID)
	if existing, ok := s.rows[key]; ok {
		return copyNotification(existing), false, nil
	}
	s.rows[key] = copyNotification(row)
	return copyNotification(row), true, nil
}

// Get reads one row of a tenant.
func (s *MemoryStore) Get(_ context.Context, tenantID, notificationID uuid.UUID) (Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[storeKey(tenantID.String(), notificationID.String())]
	if !ok {
		return Notification{}, ErrNotFound
	}
	return copyNotification(row), nil
}

// GetAny reads one row by id alone.
func (s *MemoryStore) GetAny(_ context.Context, notificationID uuid.UUID) (Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.rows {
		if row.NotificationID == notificationID.String() {
			return copyNotification(row), nil
		}
	}
	return Notification{}, ErrNotFound
}

// List returns a tenant's rows, newest first.
func (s *MemoryStore) List(_ context.Context, tenantID uuid.UUID, sessionID *uuid.UUID, limit int) ([]Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Notification, 0)
	for _, row := range s.rows {
		if row.TenantID != tenantID.String() {
			continue
		}
		if sessionID != nil && row.SessionID != sessionID.String() {
			continue
		}
		out = append(out, copyNotification(row))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].NotificationID > out[j].NotificationID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ListDue returns due notifications and claimed-but-unrecorded pushes.
func (s *MemoryStore) ListDue(_ context.Context, now time.Time, limit int) ([]Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Notification, 0)
	for _, row := range s.rows {
		if row.Status == StatusConsumed {
			continue
		}
		due := row.PushAttemptedAt == nil && !now.Before(row.Deadline)
		unrecorded := row.PushAttemptedAt != nil && row.Push == nil
		if due || unrecorded {
			out = append(out, copyNotification(row))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deadline.Before(out[j].Deadline) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Save replaces a row.
func (s *MemoryStore) Save(_ context.Context, row Notification) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := storeKey(row.TenantID, row.NotificationID)
	if _, ok := s.rows[key]; !ok {
		return ErrNotFound
	}
	s.rows[key] = copyNotification(row)
	return nil
}

// ClaimPush marks the single push attempt atomically.
func (s *MemoryStore) ClaimPush(_ context.Context, tenantID, notificationID uuid.UUID, at time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := storeKey(tenantID.String(), notificationID.String())
	row, ok := s.rows[key]
	if !ok {
		return false, ErrNotFound
	}
	if row.Status == StatusConsumed || row.PushAttemptedAt != nil || row.Push != nil {
		return false, nil
	}
	row.PushAttemptedAt = &at
	row.UpdatedAt = at
	s.rows[key] = row
	return true, nil
}

// PostgresStore persists notifications through the core store, which owns the
// SQL for both PostgreSQL and SQLite. The historical name is kept because
// cmd/keel constructs it; it holds no pool and the same value serves a SQLite
// tenant file (internal/store/notification.go, tenant schema v6).
type PostgresStore struct {
	core *store.Store
}

// NewPostgresStore wraps an opened store. The store selects the dialect.
func NewPostgresStore(st *store.Store) *PostgresStore {
	return &PostgresStore{core: st}
}

// Create inserts a row unless the notification id exists.
func (s *PostgresStore) Create(ctx context.Context, row Notification) (Notification, bool, error) {
	tenantID, notificationID, sessionID, err := parseNotificationIDs(row)
	if err != nil {
		return Notification{}, false, err
	}
	consumers, err := marshalConsumers(row.Consumers)
	if err != nil {
		return Notification{}, false, err
	}
	push, err := marshalPush(row.Push)
	if err != nil {
		return Notification{}, false, err
	}
	stored, created, err := s.core.CreateNotification(ctx, store.NotificationRow{
		TenantID: tenantID, NotificationID: notificationID, SessionID: sessionID,
		Title: row.Title, Text: row.Text, Status: row.Status, CreatedAt: row.CreatedAt,
		Deadline: row.Deadline, Consumers: consumers, PushAttemptedAt: row.PushAttemptedAt,
		Push: push, UpdatedAt: row.UpdatedAt,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Notification{}, false, ErrNotFound
		}
		return Notification{}, false, fmt.Errorf("notify: create notification: %w", err)
	}
	out, err := notificationFromStore(stored)
	if err != nil {
		return Notification{}, false, err
	}
	return out, created, nil
}

// Get reads one row of a tenant.
func (s *PostgresStore) Get(ctx context.Context, tenantID, notificationID uuid.UUID) (Notification, error) {
	row, err := s.core.GetNotification(ctx, tenantID, notificationID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Notification{}, ErrNotFound
		}
		return Notification{}, fmt.Errorf("notify: read notification: %w", err)
	}
	return notificationFromStore(row)
}

// GetAny reads one row by id alone.
func (s *PostgresStore) GetAny(ctx context.Context, notificationID uuid.UUID) (Notification, error) {
	row, err := s.core.GetNotificationAny(ctx, notificationID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Notification{}, ErrNotFound
		}
		return Notification{}, fmt.Errorf("notify: read notification: %w", err)
	}
	return notificationFromStore(row)
}

// List returns a tenant's rows, newest first.
func (s *PostgresStore) List(ctx context.Context, tenantID uuid.UUID, sessionID *uuid.UUID, limit int) ([]Notification, error) {
	rows, err := s.core.ListNotifications(ctx, tenantID, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("notify: list notifications: %w", err)
	}
	out := make([]Notification, 0, len(rows))
	for _, row := range rows {
		notification, err := notificationFromStore(row)
		if err != nil {
			return nil, err
		}
		out = append(out, notification)
	}
	return out, nil
}

// ListDue returns due notifications and claimed-but-unrecorded pushes.
func (s *PostgresStore) ListDue(ctx context.Context, now time.Time, limit int) ([]Notification, error) {
	rows, err := s.core.ListDueNotifications(ctx, now, limit)
	if err != nil {
		return nil, fmt.Errorf("notify: list notifications: %w", err)
	}
	out := make([]Notification, 0, len(rows))
	for _, row := range rows {
		notification, err := notificationFromStore(row)
		if err != nil {
			return nil, err
		}
		out = append(out, notification)
	}
	return out, nil
}

// Save rewrites a row.
func (s *PostgresStore) Save(ctx context.Context, row Notification) error {
	tenantID, notificationID, sessionID, err := parseNotificationIDs(row)
	if err != nil {
		return err
	}
	consumers, err := marshalConsumers(row.Consumers)
	if err != nil {
		return err
	}
	push, err := marshalPush(row.Push)
	if err != nil {
		return err
	}
	if err := s.core.SaveNotification(ctx, store.NotificationRow{
		TenantID: tenantID, NotificationID: notificationID, SessionID: sessionID,
		Title: row.Title, Text: row.Text, Status: row.Status, CreatedAt: row.CreatedAt,
		Deadline: row.Deadline, Consumers: consumers, PushAttemptedAt: row.PushAttemptedAt,
		Push: push, UpdatedAt: row.UpdatedAt,
	}); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("notify: save notification: %w", err)
	}
	return nil
}

// ClaimPush marks the single push attempt atomically.
func (s *PostgresStore) ClaimPush(ctx context.Context, tenantID, notificationID uuid.UUID, at time.Time) (bool, error) {
	claimed, err := s.core.ClaimNotificationPush(ctx, tenantID, notificationID, at)
	if err != nil {
		return false, fmt.Errorf("notify: claim push: %w", err)
	}
	return claimed, nil
}

// notificationFromStore translates a store row into the package record,
// including the two JSON columns.
func notificationFromStore(row store.NotificationRow) (Notification, error) {
	out := Notification{
		NotificationID:  row.NotificationID.String(),
		TenantID:        row.TenantID.String(),
		SessionID:       row.SessionID.String(),
		Title:           row.Title,
		Text:            row.Text,
		Status:          row.Status,
		CreatedAt:       row.CreatedAt,
		Deadline:        row.Deadline,
		PushAttemptedAt: row.PushAttemptedAt,
		Push:            decodePush(row.Push),
		UpdatedAt:       row.UpdatedAt,
	}
	if err := decodeConsumers(row.Consumers, &out.Consumers); err != nil {
		return Notification{}, err
	}
	return out, nil
}

func decodeConsumers(raw json.RawMessage, out *[]Consumer) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("notify: decode consumers: %w", err)
	}
	return nil
}

func marshalConsumers(consumers []Consumer) (json.RawMessage, error) {
	raw, err := json.Marshal(consumers)
	if err != nil {
		return nil, fmt.Errorf("notify: encode consumers: %w", err)
	}
	return raw, nil
}

func marshalPush(push *PushRecord) (json.RawMessage, error) {
	if push == nil {
		return nil, nil
	}
	raw, err := json.Marshal(push)
	if err != nil {
		return nil, fmt.Errorf("notify: encode push: %w", err)
	}
	return raw, nil
}

func decodePush(raw json.RawMessage) *PushRecord {
	if len(raw) == 0 {
		return nil
	}
	var push PushRecord
	if err := json.Unmarshal(raw, &push); err != nil {
		return nil
	}
	return &push
}

func parseNotificationIDs(row Notification) (uuid.UUID, uuid.UUID, uuid.UUID, error) {
	tenantID, err := uuid.Parse(row.TenantID)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%w: tenantId must be a UUID", ErrInvalid)
	}
	notificationID, err := uuid.Parse(row.NotificationID)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%w: notificationId must be a UUID", ErrInvalid)
	}
	sessionID, err := uuid.Parse(row.SessionID)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%w: sessionId must be a UUID", ErrInvalid)
	}
	return tenantID, notificationID, sessionID, nil
}

func storeKey(tenantID, notificationID string) string {
	return tenantID + ":" + notificationID
}

func copyNotification(row Notification) Notification {
	if row.Consumers != nil {
		consumers := make([]Consumer, len(row.Consumers))
		copy(consumers, row.Consumers)
		for i := range consumers {
			if consumers[i].DeliveredAt != nil {
				at := *consumers[i].DeliveredAt
				consumers[i].DeliveredAt = &at
			}
			if consumers[i].AckedAt != nil {
				at := *consumers[i].AckedAt
				consumers[i].AckedAt = &at
			}
			if consumers[i].TokenExpiresAt != nil {
				at := *consumers[i].TokenExpiresAt
				consumers[i].TokenExpiresAt = &at
			}
		}
		row.Consumers = consumers
	}
	if row.PushAttemptedAt != nil {
		at := *row.PushAttemptedAt
		row.PushAttemptedAt = &at
	}
	if row.Push != nil {
		push := *row.Push
		push.Consumers = append([]string(nil), row.Push.Consumers...)
		push.Targets = append([]PushTarget(nil), row.Push.Targets...)
		row.Push = &push
	}
	return row
}
