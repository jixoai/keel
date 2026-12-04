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
	if s.sqlite != nil {
		return s.sqlite.recordBrowserPortJournal(ctx, row)
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO browser_port_journal
		 (tenant_id, journal_id, request_id, caller_kind, caller_id, bot_id, account_id,
		  session_id, tool_call_id, account_ref, profile_ref, lease_id, command, outcome,
		  phase, attempted, html_sha256, text_sha256, snapshot_sha256, screenshot_sha256,
		  download_sha256, created_at, purge_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,
		         $20,$21,$22,$23)`,
		row.TenantID, row.JournalID, row.RequestID, row.CallerKind, row.CallerID,
		row.BotID, row.AccountID, row.SessionID, row.ToolCallID, row.AccountRef,
		row.ProfileRef, row.LeaseID, row.Command, row.Outcome, row.Phase, row.Attempted,
		row.HTMLSHA256, row.TextSHA256, row.SnapshotSHA256, row.ScreenshotSHA256,
		row.DownloadSHA256, row.CreatedAt, row.PurgeAt)
	if errors.Is(err, ErrConflict) {
		return fmt.Errorf("%w: %s", ErrBrowserPortJournalExists, row.JournalID)
	}
	if err != nil {
		return fmt.Errorf("store: record browser port journal: %w", err)
	}
	return nil
}

// GetBrowserPortJournal reads one entry by tenant + journalId. It is the
// operator read; a trusted caller uses GetBrowserPortJournalForCaller so the
// five identity fields are checked in the same query.
func (s *Store) GetBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, journalID string) (BrowserPortJournalRow, error) {
	if s.sqlite != nil {
		return s.sqlite.getBrowserPortJournal(ctx, tenantID, journalID)
	}
	if tenantID == uuid.Nil || !validBrowserPortJournalID(journalID) {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: tenant and journalId are required", ErrBrowserPortJournalInvalid)
	}
	row, err := scanBrowserPortJournal(s.pool.QueryRow(ctx,
		`SELECT `+browserPortJournalColumns+` FROM browser_port_journal
		 WHERE tenant_id=$1 AND journal_id=$2`, tenantID, journalID))
	if errors.Is(err, ErrNotFound) {
		return BrowserPortJournalRow{}, ErrBrowserPortJournalNotFound
	}
	if err != nil {
		return BrowserPortJournalRow{}, fmt.Errorf("store: get browser port journal: %w", err)
	}
	return row, nil
}

// GetBrowserPortJournalForCaller reads an entry only when the verified caller
// binding matches the stored row. Every identity field is a predicate, so a
// caller cannot read another Bot/account/session/tool-call row even inside its
// own tenant.
func (s *Store) GetBrowserPortJournalForCaller(ctx context.Context, tenantID uuid.UUID, journalID, botID string, accountID, sessionID uuid.UUID, toolCallID string) (BrowserPortJournalRow, error) {
	if s.sqlite != nil {
		return s.sqlite.getBrowserPortJournalForCaller(ctx, tenantID, journalID, botID, accountID, sessionID, toolCallID)
	}
	if tenantID == uuid.Nil || accountID == uuid.Nil || sessionID == uuid.Nil ||
		!validBrowserPortJournalID(journalID) || strings.TrimSpace(botID) == "" ||
		strings.TrimSpace(toolCallID) == "" {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: tenant, journalId, bot, account, session and toolCallId are required", ErrBrowserPortJournalInvalid)
	}
	row, err := scanBrowserPortJournal(s.pool.QueryRow(ctx,
		`SELECT `+browserPortJournalColumns+` FROM browser_port_journal
		 WHERE tenant_id=$1 AND journal_id=$2 AND bot_id=$3 AND account_id=$4
		   AND session_id=$5 AND tool_call_id=$6`,
		tenantID, journalID, botID, accountID, sessionID, toolCallID))
	if errors.Is(err, ErrNotFound) {
		return BrowserPortJournalRow{}, ErrBrowserPortJournalNotFound
	}
	if err != nil {
		return BrowserPortJournalRow{}, fmt.Errorf("store: get browser port journal for caller: %w", err)
	}
	return row, nil
}

// ListBrowserPortJournal is the operator time-range read. from is inclusive and
// to is exclusive; a zero bound is open. Rows are newest first.
func (s *Store) ListBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, from, to time.Time, limit int) ([]BrowserPortJournalRow, error) {
	if s.sqlite != nil {
		return s.sqlite.listBrowserPortJournal(ctx, tenantID, from, to, limit)
	}
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("%w: tenant is required", ErrBrowserPortJournalInvalid)
	}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return nil, fmt.Errorf("%w: from must be before to", ErrBrowserPortJournalInvalid)
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	query := `SELECT ` + browserPortJournalColumns + ` FROM browser_port_journal WHERE tenant_id=$1`
	args := []any{tenantID}
	if !from.IsZero() {
		args = append(args, from)
		query += fmt.Sprintf(" AND created_at >= $%d", len(args))
	}
	if !to.IsZero() {
		args = append(args, to)
		query += fmt.Sprintf(" AND created_at < $%d", len(args))
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY created_at DESC, journal_id LIMIT $%d", len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list browser port journal: %w", err)
	}
	defer rows.Close()
	var out []BrowserPortJournalRow
	for rows.Next() {
		row, err := scanBrowserPortJournal(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan browser port journal: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ReconcileBrowserPortJournal records the result of a human/read path that
// resolved an unknown outcome. It updates the existing unknown row; a second
// reconciliation is a typed conflict.
func (s *Store) ReconcileBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, journalID, reconciliation string, reconciledAt time.Time) (BrowserPortJournalRow, error) {
	if s.sqlite != nil {
		return s.sqlite.reconcileBrowserPortJournal(ctx, tenantID, journalID, reconciliation, reconciledAt)
	}
	if tenantID == uuid.Nil || !validBrowserPortJournalID(journalID) {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: tenant and journalId are required", ErrBrowserPortJournalInvalid)
	}
	if !browserPortJournalReconciliationSet[reconciliation] {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: reconciliation %q", ErrBrowserPortJournalInvalid, reconciliation)
	}
	if reconciledAt.IsZero() {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: reconciledAt is required", ErrBrowserPortJournalInvalid)
	}
	row, err := scanBrowserPortJournal(s.pool.QueryRow(ctx,
		`UPDATE browser_port_journal SET reconciled_at=$3, reconciliation=$4
		  WHERE tenant_id=$1 AND journal_id=$2 AND reconciled_at IS NULL
		  RETURNING `+browserPortJournalColumns,
		tenantID, journalID, reconciledAt, reconciliation))
	if errors.Is(err, ErrNotFound) {
		if _, getErr := s.GetBrowserPortJournal(ctx, tenantID, journalID); getErr == nil {
			return BrowserPortJournalRow{}, ErrBrowserPortJournalReconciled
		} else if !errors.Is(getErr, ErrBrowserPortJournalNotFound) {
			return BrowserPortJournalRow{}, getErr
		}
		return BrowserPortJournalRow{}, ErrBrowserPortJournalNotFound
	}
	if err != nil {
		return BrowserPortJournalRow{}, fmt.Errorf("store: reconcile browser port journal: %w", err)
	}
	return row, nil
}

// PurgeBrowserPortJournal deletes the tenant's expired entries. Deletion is by
// (tenant_id, purge_at) and is identical on PostgreSQL and SQLite; the store
// never builds this statement outside the adapter.
func (s *Store) PurgeBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, now time.Time) (int64, error) {
	if s.sqlite != nil {
		return s.sqlite.purgeBrowserPortJournal(ctx, tenantID, now)
	}
	if tenantID == uuid.Nil || now.IsZero() {
		return 0, fmt.Errorf("%w: tenant and now are required", ErrBrowserPortJournalInvalid)
	}
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM browser_port_journal WHERE tenant_id=$1 AND purge_at <= $2`, tenantID, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge browser port journal: %w", err)
	}
	return tag.RowsAffected(), nil
}
