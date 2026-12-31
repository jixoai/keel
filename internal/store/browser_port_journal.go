package store

// BrowserPort unknown-outcome journal (change keel-browser-port, task 3.3).
//
// The table is deliberately narrow: it only ever holds `unknown_outcome` rows
// and their reconciliation. An ordinary ok/failed/timeout command never
// reaches this file, and the database CHECK constraint is the second line of
// defence. A reconciliation updates the existing row; it never inserts a
// second row kind.
//
// A row stores identity (tenant/Bot/account/session/tool-call), the opaque
// account/profile refs, the command, the typed outcome, the timeout phase and
// attempted flag, the five evidence SHA-256 digests, and the created/purge/
// reconciled timestamps. It never stores a page body, HTML/text/snapshot bytes,
// form values, blob refs, cookies or credentials; there is no column for any of
// them.
//
// PostgreSQL SQL lives here; the SQLite implementation is
// sqlite_browser_port_journal.go and dispatches from the same methods. Retention
// is a host/business decision (internal/browserport defaults to 30 days and
// accepts 7-90); the store only persists the resulting purge_at and deletes by
// (tenant_id, purge_at). The caller/operator read paths filter tenant_id here,
// never by string-concatenated SQL in a business layer.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// BrowserPortJournalUnknownOutcome is the only outcome the journal accepts.
const BrowserPortJournalUnknownOutcome = "unknown_outcome"

// Reconciliation is the closed vocabulary a reconciliation result must use.
// The database repeats it as a CHECK constraint on both dialects.
var browserPortJournalReconciliationSet = map[string]bool{
	"ok":          true,
	"failed":      true,
	"needs_human": true,
	"abandoned":   true,
}

// Typed journal errors. The browserport storeadapter maps them to the
// contract's own sentinels; callers should use errors.Is.
var (
	// ErrBrowserPortJournalNotFound reports a missing row for the requested
	// tenant/caller scope.
	ErrBrowserPortJournalNotFound = errors.New("store: browser port journal entry not found")
	// ErrBrowserPortJournalExists reports a duplicate host-assigned journalId.
	ErrBrowserPortJournalExists = errors.New("store: browser port journal entry already exists")
	// ErrBrowserPortJournalReconciled reports a second reconciliation of an
	// already reconciled entry.
	ErrBrowserPortJournalReconciled = errors.New("store: browser port journal entry is already reconciled")
	// ErrBrowserPortJournalOutcome reports an attempt to journal an ordinary
	// result. Only unknown_outcome is durable.
	ErrBrowserPortJournalOutcome = errors.New("store: browser port journal accepts only unknown_outcome")
	// ErrBrowserPortJournalInvalid reports a malformed row or query argument.
	ErrBrowserPortJournalInvalid = errors.New("store: browser port journal entry is invalid")
)

// BrowserPortJournalRow is one durable unknown_outcome entry. It carries only
// identity, typed outcome metadata and evidence hashes.
type BrowserPortJournalRow struct {
	TenantID  uuid.UUID
	JournalID string
	RequestID string
	// CallerKind/CallerID name the trusted caller (the sidecar/plugin). They are
	// audit metadata, not identity the caller can choose.
	CallerKind string
	CallerID   string

	BotID          string
	AccountID      uuid.UUID
	SessionID      uuid.UUID
	ToolCallID     string
	AccountRef     string
	ProfileRef     string
	LeaseID        string
	Command        string
	Outcome        string
	Phase          string
	Attempted      bool
	HTMLSHA256     string
	TextSHA256     string
	SnapshotSHA256 string
	// ScreenshotSHA256 and DownloadSHA256 are evidence digests, never bytes or
	// refs.
	ScreenshotSHA256 string
	DownloadSHA256   string

	CreatedAt    time.Time
	PurgeAt      time.Time
	ReconciledAt *time.Time
	// Reconciliation is empty until the row is reconciled; then it is one of
	// ok, failed, needs_human or abandoned.
	Reconciliation string
}

// browserPortJournalColumns is the exact projection both dialects scan. Keep it
// in sync with scanBrowserPortJournal and the SQLite scanner.
const browserPortJournalColumns = `tenant_id, journal_id, request_id, caller_kind, caller_id,
	bot_id, account_id, session_id, tool_call_id, account_ref, profile_ref, lease_id,
	command, outcome, phase, attempted, html_sha256, text_sha256, snapshot_sha256,
	screenshot_sha256, download_sha256, created_at, purge_at, reconciled_at, reconciliation`

func (r BrowserPortJournalRow) validateNew() error {
	if r.Outcome != BrowserPortJournalUnknownOutcome {
		return fmt.Errorf("%w: outcome %q", ErrBrowserPortJournalOutcome, r.Outcome)
	}
	if r.TenantID == uuid.Nil || r.AccountID == uuid.Nil || r.SessionID == uuid.Nil {
		return fmt.Errorf("%w: tenant/account/session ids are required", ErrBrowserPortJournalInvalid)
	}
	required := []struct{ name, value string }{
		{"journalId", r.JournalID},
		{"requestId", r.RequestID},
		{"botId", r.BotID},
		{"toolCallId", r.ToolCallID},
		{"accountRef", r.AccountRef},
		{"profileRef", r.ProfileRef},
		{"command", r.Command},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("%w: %s is required", ErrBrowserPortJournalInvalid, field.name)
		}
		if strings.ContainsAny(field.value, " \t\r\n") {
			return fmt.Errorf("%w: %s must be one token", ErrBrowserPortJournalInvalid, field.name)
		}
	}
	if r.CreatedAt.IsZero() || r.PurgeAt.IsZero() {
		return fmt.Errorf("%w: created_at and purge_at are required", ErrBrowserPortJournalInvalid)
	}
	if !r.PurgeAt.After(r.CreatedAt) {
		return fmt.Errorf("%w: purge_at must be after created_at", ErrBrowserPortJournalInvalid)
	}
	if r.ReconciledAt != nil || r.Reconciliation != "" {
		return fmt.Errorf("%w: a new journal entry cannot already be reconciled", ErrBrowserPortJournalInvalid)
	}
	return nil
}

func validBrowserPortJournalID(journalID string) bool {
	return journalID != "" && len(journalID) <= 256 && !strings.ContainsAny(journalID, " \t\r\n")
}

func scanBrowserPortJournal(row storage.Row) (BrowserPortJournalRow, error) {
	var (
		out          BrowserPortJournalRow
		reconciledAt *time.Time
	)
	err := row.Scan(&out.TenantID, &out.JournalID, &out.RequestID, &out.CallerKind, &out.CallerID,
		&out.BotID, &out.AccountID, &out.SessionID, &out.ToolCallID, &out.AccountRef,
		&out.ProfileRef, &out.LeaseID, &out.Command, &out.Outcome, &out.Phase,
		&out.Attempted, &out.HTMLSHA256, &out.TextSHA256, &out.SnapshotSHA256,
		&out.ScreenshotSHA256, &out.DownloadSHA256, &out.CreatedAt, &out.PurgeAt,
		&reconciledAt, &out.Reconciliation)
	if err != nil {
		return BrowserPortJournalRow{}, err
	}
	out.ReconciledAt = reconciledAt
	return out, nil
}

// RecordBrowserPortJournal inserts one unknown_outcome entry. The host assigns
// journalId; a duplicate is a typed conflict. An ordinary outcome is refused
// before any SQL runs.
func (s *Store) RecordBrowserPortJournal(ctx context.Context, row BrowserPortJournalRow) error {
	if err := row.validateNew(); err != nil {
		return err
	}

	return s.sqlite.recordBrowserPortJournal(ctx, row)

}

// GetBrowserPortJournal reads one entry by tenant + journalId. It is the
// operator read; a trusted caller uses GetBrowserPortJournalForCaller so the
// five identity fields are checked in the same query.
func (s *Store) GetBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, journalID string) (BrowserPortJournalRow, error) {

	return s.sqlite.getBrowserPortJournal(ctx, tenantID, journalID)

}

// GetBrowserPortJournalForCaller reads an entry only when the verified caller
// binding matches the stored row. Every identity field is a predicate, so a
// caller cannot read another Bot/account/session/tool-call row even inside its
// own tenant.
func (s *Store) GetBrowserPortJournalForCaller(ctx context.Context, tenantID uuid.UUID, journalID, botID string, accountID, sessionID uuid.UUID, toolCallID string) (BrowserPortJournalRow, error) {

	return s.sqlite.getBrowserPortJournalForCaller(ctx, tenantID, journalID, botID, accountID, sessionID, toolCallID)

}

// ListBrowserPortJournal is the operator time-range read. from is inclusive and
// to is exclusive; a zero bound is open. Rows are newest first.
func (s *Store) ListBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, from, to time.Time, limit int) ([]BrowserPortJournalRow, error) {

	return s.sqlite.listBrowserPortJournal(ctx, tenantID, from, to, limit)

}

// ReconcileBrowserPortJournal records the result of a human/read path that
// resolved an unknown outcome. It updates the existing unknown row; a second
// reconciliation is a typed conflict.
func (s *Store) ReconcileBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, journalID, reconciliation string, reconciledAt time.Time) (BrowserPortJournalRow, error) {

	return s.sqlite.reconcileBrowserPortJournal(ctx, tenantID, journalID, reconciliation, reconciledAt)

}

// PurgeBrowserPortJournal deletes the tenant's expired entries. Deletion is by
// (tenant_id, purge_at) and is identical on PostgreSQL and SQLite; the store
// never builds this statement outside the adapter.
func (s *Store) PurgeBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, now time.Time) (int64, error) {

	return s.sqlite.purgeBrowserPortJournal(ctx, tenantID, now)

}
