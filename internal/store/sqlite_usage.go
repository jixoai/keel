package store

// Provider token usage ledger on SQLite (tenant schema v34). It mirrors
// PostgreSQL's usage_ledger semantics exactly:
//
//   - the key is (tenant_id, session_id, request_id), so a replay is a no-op;
//   - a settled record is immutable: a settled replay never changes values;
//   - an "unaccounted" row is upgraded in place when real usage arrives, and
//     only that unaccounted -> settled transition changes a row;
//   - token counts are non-negative and status is settled|unaccounted.
//
// Each write is one BEGIN IMMEDIATE transaction on the tenant log file (the
// tenant write coordinator serializes writers in Go) and every statement
// carries tenant_id.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) appendUsage(ctx context.Context, record UsageRecord) (bool, error) {
	if record.TenantID == uuid.Nil {
		return false, ErrNoTenant
	}
	now := microsNow()
	var recorded bool
	err := b.withTenantWrite(ctx, record.TenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO usage_ledger (
			     tenant_id, session_id, request_id, seq, provider, model,
			     input_tokens, output_tokens, cache_read_tokens,
			     cache_write_tokens, reasoning_tokens, web_search_requests, status, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14)
			 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
			 SET seq = EXCLUDED.seq,
			     provider = EXCLUDED.provider,
			     model = EXCLUDED.model,
			     input_tokens = EXCLUDED.input_tokens,
			     output_tokens = EXCLUDED.output_tokens,
			     cache_read_tokens = EXCLUDED.cache_read_tokens,
			     cache_write_tokens = EXCLUDED.cache_write_tokens,
			     reasoning_tokens = EXCLUDED.reasoning_tokens,
			     web_search_requests = EXCLUDED.web_search_requests,
			     status = EXCLUDED.status,
			     created_at = EXCLUDED.created_at
			 WHERE usage_ledger.status = 'unaccounted' AND EXCLUDED.status = 'settled'`,
			record.TenantID.String(), record.SessionID.String(), record.RequestID,
			record.Seq, record.Provider, record.Model,
			record.InputTokens, record.OutputTokens, record.CacheReadTokens,
			record.CacheWriteTokens, record.ReasoningTokens, record.WebSearchRequests, record.Status, now)
		if err != nil {
			return fmt.Errorf("store: append usage: %w", err)
		}
		recorded = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return recorded, nil
}

func (b *sqliteBackend) sumUsage(ctx context.Context, query UsageQuery) ([]UsageTotals, error) {
	if query.TenantID == uuid.Nil {
		return nil, ErrNoTenant
	}
	conditions := []string{"tenant_id = ?1"}
	args := []any{query.TenantID.String()}
	next := 2
	add := func(column string, value any) {
		conditions = append(conditions, fmt.Sprintf("%s = ?%d", column, next))
		args = append(args, value)
		next++
	}
	if query.SessionID != nil {
		add("session_id", query.SessionID.String())
	}
	if query.Provider != "" {
		add("provider", query.Provider)
	}
	if query.Model != "" {
		add("model", query.Model)
	}
	out := make([]UsageTotals, 0, 8)
	err := b.tenantRead(ctx, query.TenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT tenant_id, session_id, provider, model, COUNT(*),
			        COUNT(*) FILTER (WHERE status = 'unaccounted'),
			        COALESCE(SUM(input_tokens), 0),
			        COALESCE(SUM(output_tokens), 0),
			        COALESCE(SUM(cache_read_tokens), 0),
			        COALESCE(SUM(cache_write_tokens), 0),
			        COALESCE(SUM(reasoning_tokens), 0),
			        COALESCE(SUM(web_search_requests), 0)
			 FROM usage_ledger
			 WHERE `+strings.Join(conditions, " AND ")+`
			 GROUP BY tenant_id, session_id, provider, model
			 ORDER BY session_id, provider, model`, args...)
		if err != nil {
			return fmt.Errorf("store: sum usage: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var rawTenant, rawSession string
			var totals UsageTotals
			if err := rows.Scan(
				&rawTenant, &rawSession, &totals.Provider, &totals.Model,
				&totals.Entries, &totals.UnaccountedEntries, &totals.InputTokens,
				&totals.OutputTokens, &totals.CacheReadTokens,
				&totals.CacheWriteTokens, &totals.ReasoningTokens, &totals.WebSearchRequests,
			); err != nil {
				return fmt.Errorf("store: scan usage: %w", err)
			}
			if totals.TenantID, err = uuid.Parse(rawTenant); err != nil {
				return fmt.Errorf("store: scan usage tenant: %w", err)
			}
			if totals.SessionID, err = uuid.Parse(rawSession); err != nil {
				return fmt.Errorf("store: scan usage session: %w", err)
			}
			out = append(out, totals)
		}
		return rows.Err()
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			out = nil
		} else {
			return nil, err
		}
	}
	return out, nil
}
