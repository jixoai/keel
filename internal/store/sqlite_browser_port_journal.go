//go:build sqlite

package store

// BrowserPort unknown-outcome journal on SQLite (tenant schema v16).
//
// Every row lives in the owning tenant's file. The SQL mirrors
// browser_port_journal.go one-for-one, with TEXT UUIDs and INTEGER Unix
// microseconds. Reads are plain WAL reads; writes and the reconciliation
// update run in one BEGIN IMMEDIATE transaction with the tenant's writer slot.
// The database's tenant guard rejects a row tagged with another tenant, and
// every statement still carries the explicit tenant_id predicate.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

type browserPortJournalScanner interface {
	Scan(dest ...any) error
}

func scanSQLiteBrowserPortJournal(scanner browserPortJournalScanner) (BrowserPortJournalRow, error) {
	var (
		out                BrowserPortJournalRow
		rawTenant          string
		rawAccount         string
		rawSession         string
		attempted          int64
		createdAt, purgeAt int64
		reconciledAt       sql.NullInt64
	)
	err := scanner.Scan(&rawTenant, &out.JournalID, &out.RequestID, &out.CallerKind, &out.CallerID,
		&out.BotID, &rawAccount, &rawSession, &out.ToolCallID, &out.AccountRef,
		&out.ProfileRef, &out.LeaseID, &out.Command, &out.Outcome, &out.Phase,
		&attempted, &out.HTMLSHA256, &out.TextSHA256, &out.SnapshotSHA256,
		&out.ScreenshotSHA256, &out.DownloadSHA256, &createdAt, &purgeAt,
		&reconciledAt, &out.Reconciliation)
	if err != nil {
		return BrowserPortJournalRow{}, err
	}
	if out.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return BrowserPortJournalRow{}, err
	}
	if out.AccountID, err = uuid.Parse(rawAccount); err != nil {
		return BrowserPortJournalRow{}, err
	}
	if out.SessionID, err = uuid.Parse(rawSession); err != nil {
		return BrowserPortJournalRow{}, err
	}
	out.Attempted = attempted != 0
	out.CreatedAt = microTime(createdAt)
	out.PurgeAt = microTime(purgeAt)
	if reconciledAt.Valid {
		value := microTime(reconciledAt.Int64)
		out.ReconciledAt = &value
	}
	return out, nil
}

func getBrowserPortJournalQuery(ctx context.Context, q storage.RowQueryer, tenantID uuid.UUID, journalID string) (BrowserPortJournalRow, error) {
	row, err := scanSQLiteBrowserPortJournal(q.QueryRow(ctx,
		`SELECT `+browserPortJournalColumns+` FROM browser_port_journal
		 WHERE tenant_id=$1 AND journal_id=$2`, tenantID.String(), journalID))
	if errors.Is(err, ErrNotFound) {
		return BrowserPortJournalRow{}, ErrBrowserPortJournalNotFound
	}
	if err != nil {
		return BrowserPortJournalRow{}, err
	}
	return row, nil
}

func (b *sqliteBackend) recordBrowserPortJournal(ctx context.Context, row BrowserPortJournalRow) error {
	return b.withTenantWrite(ctx, row.TenantID, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO browser_port_journal
			 (tenant_id, journal_id, request_id, caller_kind, caller_id, bot_id, account_id,
			  session_id, tool_call_id, account_ref, profile_ref, lease_id, command, outcome,
			  phase, attempted, html_sha256, text_sha256, snapshot_sha256, screenshot_sha256,
			  download_sha256, created_at, purge_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,
			         $20,$21,$22,$23)`,
			row.TenantID.String(), row.JournalID, row.RequestID, row.CallerKind, row.CallerID,
			row.BotID, row.AccountID.String(), row.SessionID.String(), row.ToolCallID,
			row.AccountRef, row.ProfileRef, row.LeaseID, row.Command, row.Outcome, row.Phase,
			sqliteBool(row.Attempted), row.HTMLSHA256, row.TextSHA256, row.SnapshotSHA256,
			row.ScreenshotSHA256, row.DownloadSHA256, row.CreatedAt.UnixMicro(), row.PurgeAt.UnixMicro())
		if errors.Is(err, ErrConflict) {
			return fmt.Errorf("%w: %s", ErrBrowserPortJournalExists, row.JournalID)
		}
		if err != nil {
			return fmt.Errorf("store: record browser port journal: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) getBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, journalID string) (BrowserPortJournalRow, error) {
	if tenantID == uuid.Nil || !validBrowserPortJournalID(journalID) {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: tenant and journalId are required", ErrBrowserPortJournalInvalid)
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return BrowserPortJournalRow{}, err
	}
	defer release()
	row, err := getBrowserPortJournalQuery(ctx, db, tenantID, journalID)
	if err != nil {
		return BrowserPortJournalRow{}, fmt.Errorf("store: get browser port journal: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) getBrowserPortJournalForCaller(ctx context.Context, tenantID uuid.UUID, journalID, botID string, accountID, sessionID uuid.UUID, toolCallID string) (BrowserPortJournalRow, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil || sessionID == uuid.Nil ||
		!validBrowserPortJournalID(journalID) || botID == "" || toolCallID == "" {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: tenant, journalId, bot, account, session and toolCallId are required", ErrBrowserPortJournalInvalid)
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return BrowserPortJournalRow{}, err
	}
	defer release()
	row, err := scanSQLiteBrowserPortJournal(db.QueryRow(ctx,
		`SELECT `+browserPortJournalColumns+` FROM browser_port_journal
		 WHERE tenant_id=$1 AND journal_id=$2 AND bot_id=$3 AND account_id=$4
		   AND session_id=$5 AND tool_call_id=$6`,
		tenantID.String(), journalID, botID, accountID.String(), sessionID.String(), toolCallID))
	if errors.Is(err, ErrNotFound) {
		return BrowserPortJournalRow{}, ErrBrowserPortJournalNotFound
	}
	if err != nil {
		return BrowserPortJournalRow{}, fmt.Errorf("store: get browser port journal for caller: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) listBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, from, to time.Time, limit int) ([]BrowserPortJournalRow, error) {
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("%w: tenant is required", ErrBrowserPortJournalInvalid)
	}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return nil, fmt.Errorf("%w: from must be before to", ErrBrowserPortJournalInvalid)
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	query := `SELECT ` + browserPortJournalColumns + ` FROM browser_port_journal WHERE tenant_id=$1`
	args := []any{tenantID.String()}
	if !from.IsZero() {
		args = append(args, from.UnixMicro())
		query += fmt.Sprintf(" AND created_at >= $%d", len(args))
	}
	if !to.IsZero() {
		args = append(args, to.UnixMicro())
		query += fmt.Sprintf(" AND created_at < $%d", len(args))
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY created_at DESC, journal_id LIMIT $%d", len(args))
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list browser port journal: %w", err)
	}
	defer rows.Close()
	var out []BrowserPortJournalRow
	for rows.Next() {
		row, err := scanSQLiteBrowserPortJournal(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan browser port journal: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) reconcileBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, journalID, reconciliation string, reconciledAt time.Time) (BrowserPortJournalRow, error) {
	if tenantID == uuid.Nil || !validBrowserPortJournalID(journalID) {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: tenant and journalId are required", ErrBrowserPortJournalInvalid)
	}
	if !browserPortJournalReconciliationSet[reconciliation] {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: reconciliation %q", ErrBrowserPortJournalInvalid, reconciliation)
	}
	if reconciledAt.IsZero() {
		return BrowserPortJournalRow{}, fmt.Errorf("%w: reconciledAt is required", ErrBrowserPortJournalInvalid)
	}
	var out BrowserPortJournalRow
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE browser_port_journal SET reconciled_at=$3, reconciliation=$4
			  WHERE tenant_id=$1 AND journal_id=$2 AND reconciled_at IS NULL`,
			tenantID.String(), journalID, reconciledAt.UnixMicro(), reconciliation)
		if err != nil {
			return fmt.Errorf("store: reconcile browser port journal: %w", err)
		}
		if tag.RowsAffected() != 1 {
			if _, getErr := getBrowserPortJournalQuery(ctx, tx, tenantID, journalID); getErr != nil {
				return getErr
			}
			return ErrBrowserPortJournalReconciled
		}
		var getErr error
		out, getErr = getBrowserPortJournalQuery(ctx, tx, tenantID, journalID)
		return getErr
	})
	if err != nil {
		return BrowserPortJournalRow{}, err
	}
	return out, nil
}

func (b *sqliteBackend) purgeBrowserPortJournal(ctx context.Context, tenantID uuid.UUID, now time.Time) (int64, error) {
	if tenantID == uuid.Nil || now.IsZero() {
		return 0, fmt.Errorf("%w: tenant and now are required", ErrBrowserPortJournalInvalid)
	}
	var deleted int64
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM browser_port_journal WHERE tenant_id=$1 AND purge_at <= $2`,
			tenantID.String(), now.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: purge browser port journal: %w", err)
		}
		deleted = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
