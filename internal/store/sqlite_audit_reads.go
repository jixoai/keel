//go:build sqlite

// SQLite implementation of the bounded audit read projection (audit_reads.go,
// change keel-bot-identity-access A4.4c).
//
// The PostgreSQL projection joins the actor/subject accounts and the
// bot/team-bot/group object a row's detail names, with one shared SELECT. The
// SQLite form keeps the same one-query shape:
//
//   - detail is TEXT JSON, so `json_extract(e.detail, '$.field')` replaces
//     PostgreSQL's `->>` operator;
//   - the effective result is computed from detail.result for bot.invoked rows,
//     exactly like auditEffectiveResultSQL;
//   - filters use IN(...) placeholders (SQLite has no = ANY(array)) and
//     `instr(lower(...), $n) > 0` for the substring search;
//   - the cursor is the same opaque (created_at micros, event_id) keyset.
//
// Unknown-tenant reads answer the PostgreSQL empty-database shape: an empty
// page for the list, ErrNotFound for the single row, an empty map for the
// grantable-group hint.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

const sqliteAuditEffectiveResultSQL = `CASE
    WHEN e.kind = 'bot.invoked'
     AND json_extract(e.detail, '$.result') IN ('ok', 'failed', 'denied', 'refused')
    THEN json_extract(e.detail, '$.result')
    ELSE e.result
  END`

const sqliteAuditReadSelect = `
SELECT e.tenant_id, e.event_id, e.account_id, e.actor_account_id,
       e.kind, ` + sqliteAuditEffectiveResultSQL + ` AS result, e.detail, e.created_at,
       COALESCE(actor.account_id, ''), COALESCE(actor.username, ''),
       COALESCE(actor.display_name, ''), COALESCE(actor.kind, ''),
       COALESCE(subject.account_id, ''), COALESCE(subject.username, ''),
       COALESCE(subject.display_name, ''), COALESCE(subject.kind, ''),
       COALESCE(bot.name, ''), COALESCE(tb.name, ''), COALESCE(pg.name, ''),
       COALESCE(owner.account_id, ''), COALESCE(owner.username, ''),
       COALESCE(owner.display_name, ''), COALESCE(owner.kind, '')
  FROM auth_events e
  LEFT JOIN accounts actor
         ON actor.tenant_id = e.tenant_id AND actor.account_id = e.actor_account_id
  LEFT JOIN accounts subject
         ON subject.tenant_id = e.tenant_id AND subject.account_id = e.account_id
  LEFT JOIN bots bot
         ON bot.tenant_id = e.tenant_id
        AND bot.bot_id = COALESCE(
              json_extract(e.detail, '$.bot_id'),
              CASE WHEN json_extract(e.detail, '$.resource_type') = 'bot'
                   THEN json_extract(e.detail, '$.resource_id') END)
  LEFT JOIN team_bots tb
         ON tb.tenant_id = e.tenant_id
        AND tb.team_bot_id = COALESCE(
              json_extract(e.detail, '$.team_bot_id'),
              CASE WHEN json_extract(e.detail, '$.resource_type') = 'team_bot'
                   THEN json_extract(e.detail, '$.resource_id') END)
  LEFT JOIN permission_groups pg
         ON pg.tenant_id = e.tenant_id
        AND pg.group_id = json_extract(e.detail, '$.group_id')
  LEFT JOIN profiles profile
         ON profile.tenant_id = bot.tenant_id AND profile.profile_id = bot.profile_id
  LEFT JOIN accounts owner
         ON owner.tenant_id = profile.tenant_id AND owner.account_id = profile.account_id`

func (b *sqliteBackend) queryAuditEvents(ctx context.Context, tenantID uuid.UUID, filter AuditReadFilter) (AuditEventPage, error) {
	if tenantID == uuid.Nil {
		return AuditEventPage{}, invalidIdentity("query audit events", "tenant id is required")
	}
	limit := filter.Limit
	switch {
	case limit <= 0:
		limit = defaultAuditReadLimit
	case limit > maxAuditReadLimit:
		limit = maxAuditReadLimit
	}
	afterTime, afterID, err := decodeAuditCursor(filter.After)
	if err != nil {
		return AuditEventPage{}, err
	}

	args := []any{tenantID.String()}
	where := []string{"e.tenant_id = $1"}
	addArg := func(value any) int {
		args = append(args, value)
		return len(args)
	}
	addIn := func(column string, values []string) {
		placeholders := make([]string, 0, len(values))
		for _, value := range values {
			args = append(args, value)
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		where = append(where, column+" IN ("+strings.Join(placeholders, ",")+")")
	}
	if !filter.From.IsZero() {
		where = append(where, fmt.Sprintf("e.created_at >= $%d", addArg(filter.From.UTC().UnixMicro())))
	}
	if !filter.To.IsZero() {
		where = append(where, fmt.Sprintf("e.created_at < $%d", addArg(filter.To.UTC().UnixMicro())))
	}
	if len(filter.Kinds) > 0 {
		addIn("e.kind", filter.Kinds)
	}
	if len(filter.Results) > 0 {
		addIn("("+sqliteAuditEffectiveResultSQL+")", filter.Results)
	}
	if filter.AccountID != uuid.Nil {
		placeholder := addArg(filter.AccountID.String())
		where = append(where, fmt.Sprintf(
			"(e.account_id = $%d OR e.actor_account_id = $%d)", placeholder, placeholder))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		placeholder := addArg(strings.ToLower(q))
		where = append(where, fmt.Sprintf(`(
		    instr(lower(e.kind), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.username'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.key'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.required_key'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.bot_id'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.team_bot_id'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.group_id'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.group'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.resource_type'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.resource_id'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.action'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.session_id'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.request_id'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(json_extract(e.detail, '$.reason'), '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(actor.username, '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(actor.display_name, '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(subject.username, '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(subject.display_name, '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(bot.name, '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(tb.name, '')), $%[1]d) > 0
		 OR instr(lower(COALESCE(pg.name, '')), $%[1]d) > 0
		)`, placeholder))
	}
	if !afterTime.IsZero() {
		timePlaceholder := addArg(afterTime.UTC().UnixMicro())
		idPlaceholder := addArg(afterID)
		where = append(where, fmt.Sprintf(
			"(e.created_at < $%d OR (e.created_at = $%d AND e.event_id < $%d))",
			timePlaceholder, timePlaceholder, idPlaceholder))
	}
	limitPlaceholder := addArg(limit + 1)

	query := sqliteAuditReadSelect +
		"\n WHERE " + strings.Join(where, "\n   AND ") +
		"\n ORDER BY e.created_at DESC, e.event_id DESC" +
		"\n LIMIT $" + strconv.Itoa(limitPlaceholder)

	var records []AuditEventRecord
	err = b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		records = make([]AuditEventRecord, 0, limit+1)
		for rows.Next() {
			record, err := scanAuditEventRecordSQLite(rows)
			if err != nil {
				return err
			}
			records = append(records, record)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return AuditEventPage{Events: []AuditEventRecord{}}, nil
	}
	if err != nil {
		return AuditEventPage{}, identityWriteError("query audit events", err)
	}

	page := AuditEventPage{HasMore: len(records) > limit}
	if page.HasMore {
		records = records[:limit]
	}
	page.Events = records
	if page.HasMore && len(records) > 0 {
		last := records[len(records)-1]
		page.NextCursor = encodeAuditCursor(last.CreatedAt, last.EventID)
	}
	return page, nil
}

func (b *sqliteBackend) getAuditEventByID(ctx context.Context, tenantID uuid.UUID, eventID int64) (AuditEventRecord, error) {
	if tenantID == uuid.Nil || eventID <= 0 {
		return AuditEventRecord{}, invalidIdentity("get audit event", "tenant id and event id are required")
	}
	var record AuditEventRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		record, err = scanAuditEventRecordSQLite(q.QueryRow(ctx,
			sqliteAuditReadSelect+"\n WHERE e.tenant_id = $1 AND e.event_id = $2",
			tenantID.String(), eventID))
		return err
	})
	if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNotFound) {
		return AuditEventRecord{}, identityWriteError("get audit event", ErrNotFound)
	}
	if err != nil {
		return AuditEventRecord{}, identityWriteError("get audit event", err)
	}
	return record, nil
}

func (b *sqliteBackend) auditGrantableGroups(ctx context.Context, tenantID uuid.UUID, keys []string) (map[string][]string, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("audit grantable groups", "tenant id is required")
	}
	keys = uniqueTrimmed(keys)
	if len(keys) == 0 {
		return map[string][]string{}, nil
	}
	out := make(map[string][]string, len(keys))
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		args := []any{tenantID.String()}
		placeholders := make([]string, 0, len(keys))
		for _, key := range keys {
			args = append(args, key)
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		rows, err := q.Query(ctx,
			`SELECT g.permission_key, pg.name
			   FROM permission_group_grants g
			   JOIN permission_groups pg
			     ON pg.tenant_id = g.tenant_id AND pg.group_id = g.group_id
			  WHERE g.tenant_id = $1 AND g.permission_key IN (`+strings.Join(placeholders, ",")+`)
			  ORDER BY g.permission_key, pg.name`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := make(map[string]map[string]bool, len(keys))
		for rows.Next() {
			var key, name string
			if err := rows.Scan(&key, &name); err != nil {
				return err
			}
			if seen[key] == nil {
				seen[key] = map[string]bool{}
			}
			if seen[key][name] {
				continue
			}
			seen[key][name] = true
			out[key] = append(out[key], name)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, identityWriteError("audit grantable groups", err)
	}
	return out, nil
}

func scanAuditEventRecordSQLite(row storage.Row) (AuditEventRecord, error) {
	var (
		record     AuditEventRecord
		rawTenant  string
		accountID  sql.NullString
		actorID    sql.NullString
		raw        []byte
		createdAt  int64
		actorIDJ   string
		actorName  string
		actorDisp  string
		actorKind  string
		subjectID  string
		subjectNam string
		subjectDsp string
		subjectKnd string
		botName    string
		teamName   string
		groupName  string
		ownerID    string
		ownerName  string
		ownerDisp  string
		ownerKind  string
	)
	if err := row.Scan(
		&rawTenant, &record.EventID, &accountID, &actorID,
		&record.Kind, &record.Result, &raw, &createdAt,
		&actorIDJ, &actorName, &actorDisp, &actorKind,
		&subjectID, &subjectNam, &subjectDsp, &subjectKnd,
		&botName, &teamName, &groupName,
		&ownerID, &ownerName, &ownerDisp, &ownerKind,
	); err != nil {
		return AuditEventRecord{}, err
	}
	tenantID, err := parseSQLiteUUID(rawTenant)
	if err != nil {
		return AuditEventRecord{}, err
	}
	record.TenantID = tenantID
	if accountID.Valid && accountID.String != "" {
		parsed, err := parseSQLiteUUID(accountID.String)
		if err != nil {
			return AuditEventRecord{}, err
		}
		record.AccountID = &parsed
	}
	if actorID.Valid && actorID.String != "" {
		parsed, err := parseSQLiteUUID(actorID.String)
		if err != nil {
			return AuditEventRecord{}, err
		}
		record.ActorAccountID = &parsed
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &record.Detail); err != nil {
			return AuditEventRecord{}, err
		}
	}
	if record.Detail == nil {
		record.Detail = map[string]any{}
	}
	record.CreatedAt = microTime(createdAt)
	record.Actor = auditAccountRef(actorIDJ, actorName, actorDisp, actorKind)
	record.Subject = auditAccountRef(subjectID, subjectNam, subjectDsp, subjectKnd)
	record.BotName = botName
	record.TeamBotName = teamName
	record.GroupName = groupName
	record.BotOwner = auditAccountRef(ownerID, ownerName, ownerDisp, ownerKind)
	return record, nil
}
