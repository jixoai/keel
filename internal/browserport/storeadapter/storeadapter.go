// Package storeadapter binds browserport.Journal to the dialect-neutral core
// store (internal/store). It is the only adapter the serving graph should wire:
// PostgreSQL and the SQLite tenant file answer the same JournalStore contract
// through the core store, so this package never holds a driver handle or a SQLite
// handle and never builds SQL.
package storeadapter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/store"
)

// Store adapts *store.Store to browserport.JournalStore.
type Store struct {
	core *store.Store
}

var _ browserport.JournalStore = (*Store)(nil)

// New builds the adapter over an opened store.
func New(core *store.Store) *Store { return &Store{core: core} }

// Record implements browserport.JournalStore.
func (s *Store) Record(ctx context.Context, entry browserport.JournalEntry) error {
	row, err := rowOf(entry)
	if err != nil {
		return err
	}
	if err := s.core.RecordBrowserPortJournal(ctx, row); err != nil {
		return contractError(err)
	}
	return nil
}

// Get implements browserport.JournalStore.
func (s *Store) Get(ctx context.Context, tenantID, journalID string) (browserport.JournalEntry, error) {
	tenant, err := parseID(tenantID, "tenantId")
	if err != nil {
		return browserport.JournalEntry{}, err
	}
	row, err := s.core.GetBrowserPortJournal(ctx, tenant, journalID)
	if err != nil {
		return browserport.JournalEntry{}, contractError(err)
	}
	return entryOf(row), nil
}

// GetForCaller implements browserport.JournalStore.
func (s *Store) GetForCaller(ctx context.Context, tenantID, journalID, botID, accountID, sessionID, toolCallID string) (browserport.JournalEntry, error) {
	tenant, err := parseID(tenantID, "tenantId")
	if err != nil {
		return browserport.JournalEntry{}, err
	}
	account, err := parseID(accountID, "accountId")
	if err != nil {
		return browserport.JournalEntry{}, err
	}
	session, err := parseID(sessionID, "sessionId")
	if err != nil {
		return browserport.JournalEntry{}, err
	}
	row, err := s.core.GetBrowserPortJournalForCaller(ctx, tenant, journalID, botID, account, session, toolCallID)
	if err != nil {
		return browserport.JournalEntry{}, contractError(err)
	}
	return entryOf(row), nil
}

// List implements browserport.JournalStore.
func (s *Store) List(ctx context.Context, tenantID string, from, to time.Time, limit int) ([]browserport.JournalEntry, error) {
	tenant, err := parseID(tenantID, "tenantId")
	if err != nil {
		return nil, err
	}
	rows, err := s.core.ListBrowserPortJournal(ctx, tenant, from, to, limit)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]browserport.JournalEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryOf(row))
	}
	return out, nil
}

// Reconcile implements browserport.JournalStore.
func (s *Store) Reconcile(ctx context.Context, tenantID, journalID string, reconciliation browserport.Reconciliation, reconciledAt time.Time) (browserport.JournalEntry, error) {
	tenant, err := parseID(tenantID, "tenantId")
	if err != nil {
		return browserport.JournalEntry{}, err
	}
	row, err := s.core.ReconcileBrowserPortJournal(ctx, tenant, journalID, string(reconciliation), reconciledAt)
	if err != nil {
		return browserport.JournalEntry{}, contractError(err)
	}
	return entryOf(row), nil
}

// PurgeExpired implements browserport.JournalStore.
func (s *Store) PurgeExpired(ctx context.Context, tenantID string, now time.Time) (int64, error) {
	tenant, err := parseID(tenantID, "tenantId")
	if err != nil {
		return 0, err
	}
	deleted, err := s.core.PurgeBrowserPortJournal(ctx, tenant, now)
	if err != nil {
		return 0, contractError(err)
	}
	return deleted, nil
}

func rowOf(entry browserport.JournalEntry) (store.BrowserPortJournalRow, error) {
	tenant, err := parseID(entry.TenantID, "tenantId")
	if err != nil {
		return store.BrowserPortJournalRow{}, err
	}
	account, err := parseID(entry.AccountID, "accountId")
	if err != nil {
		return store.BrowserPortJournalRow{}, err
	}
	session, err := parseID(entry.SessionID, "sessionId")
	if err != nil {
		return store.BrowserPortJournalRow{}, err
	}
	return store.BrowserPortJournalRow{
		TenantID:         tenant,
		JournalID:        entry.JournalID,
		RequestID:        entry.RequestID,
		CallerKind:       entry.CallerKind,
		CallerID:         entry.CallerID,
		BotID:            entry.BotID,
		AccountID:        account,
		SessionID:        session,
		ToolCallID:       entry.ToolCallID,
		AccountRef:       string(entry.AccountRef),
		ProfileRef:       string(entry.ProfileRef),
		LeaseID:          entry.LeaseID,
		Command:          string(entry.Command),
		Outcome:          string(entry.Outcome),
		Phase:            string(entry.Phase),
		Attempted:        entry.Attempted,
		HTMLSHA256:       entry.HTMLSHA256,
		TextSHA256:       entry.TextSHA256,
		SnapshotSHA256:   entry.SnapshotSHA256,
		ScreenshotSHA256: entry.ScreenshotSHA256,
		DownloadSHA256:   entry.DownloadSHA256,
		CreatedAt:        entry.CreatedAt,
		PurgeAt:          entry.PurgeAt,
		ReconciledAt:     entry.ReconciledAt,
		Reconciliation:   string(entry.Reconciliation),
	}, nil
}

func entryOf(row store.BrowserPortJournalRow) browserport.JournalEntry {
	return browserport.JournalEntry{
		TenantID:         row.TenantID.String(),
		JournalID:        row.JournalID,
		RequestID:        row.RequestID,
		CallerKind:       row.CallerKind,
		CallerID:         row.CallerID,
		BotID:            row.BotID,
		AccountID:        row.AccountID.String(),
		SessionID:        row.SessionID.String(),
		ToolCallID:       row.ToolCallID,
		AccountRef:       browserport.AccountRef(row.AccountRef),
		ProfileRef:       browserport.ProfileRef(row.ProfileRef),
		LeaseID:          row.LeaseID,
		Command:          browserport.Command(row.Command),
		Outcome:          browserport.Outcome(row.Outcome),
		Phase:            browserport.TimeoutPhase(row.Phase),
		Attempted:        row.Attempted,
		HTMLSHA256:       row.HTMLSHA256,
		TextSHA256:       row.TextSHA256,
		SnapshotSHA256:   row.SnapshotSHA256,
		ScreenshotSHA256: row.ScreenshotSHA256,
		DownloadSHA256:   row.DownloadSHA256,
		CreatedAt:        row.CreatedAt,
		PurgeAt:          row.PurgeAt,
		ReconciledAt:     row.ReconciledAt,
		Reconciliation:   browserport.Reconciliation(row.Reconciliation),
	}
}

func parseID(value, field string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %s is not a UUID", browserport.ErrJournalRequest, field)
	}
	return parsed, nil
}

func contractError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrBrowserPortJournalNotFound):
		return browserport.ErrJournalNotFound
	// SQLite has no shared catalog: an operator reading a tenant that was never
	// created hits ErrNoTenant while PostgreSQL's row query simply finds no row.
	// Both dialects answer the same not_found instead of a 503 for a foreign
	// tenant.
	case errors.Is(err, store.ErrNoTenant):
		return browserport.ErrJournalNotFound
	case errors.Is(err, store.ErrBrowserPortJournalExists):
		return browserport.ErrJournalExists
	case errors.Is(err, store.ErrBrowserPortJournalReconciled):
		return browserport.ErrJournalReconciled
	case errors.Is(err, store.ErrBrowserPortJournalOutcome):
		return browserport.ErrJournalOutcome
	case errors.Is(err, store.ErrBrowserPortJournalInvalid):
		return fmt.Errorf("%w: %v", browserport.ErrJournalRequest, err)
	default:
		return err
	}
}
