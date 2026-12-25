package store

// Bot and Session Sandbox associations and the effective-access union
// (change keel-work-ia, slice C.2/C.4 prerequisites).
//
// The three association tables are independent authorization groups: a Project
// grant, a Bot extra grant and a Session's explicit Bash set never derive one
// another. Effective access for a Bot on one Sandbox is the union of
//
//  1. every project_sandboxes grant of a project the Bot is a member of,
//  2. its own bot_sandboxes grant, and
//  3. full read/write/delete when the Bot is the owner of that Device's root
//     Sandbox.
//
// The union is computed by one statement (UNION ALL of the three sources) and
// aggregated in Go, so an HTTP caller cannot accidentally implement only two of
// the three branches. Deleting a grant deletes only that row: the Sandbox, the
// other association tables and the owner-bot fact stay untouched.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrBotNotFound is a missing Bot, including a foreign-tenant handle.
	ErrBotNotFound = errors.New("store: bot not found")
	// ErrSessionNotFound is a missing Session, including a foreign-tenant id.
	ErrSessionNotFound = errors.New("store: session not found")
	// ErrBotSandboxNotFound reports a grant removal that matched no row.
	ErrBotSandboxNotFound = errors.New("store: sandbox is not granted to the bot")
	// ErrSessionSandboxNotFound reports a session selection removal that matched
	// no row.
	ErrSessionSandboxNotFound = errors.New("store: sandbox is not selected for the session")
	// ErrSandboxNotAuthorized reports a Session selection outside the Bot's
	// effective access. A Session's Bash set is an explicit subset, not a place
	// to acquire access the Bot does not have.
	ErrSandboxNotAuthorized = errors.New("store: sandbox is outside the bot's effective authorization")
)

// Effective-access source labels. They are part of the Bot panel's projection:
// a row states why the Sandbox is in the effective set.
const (
	SandboxSourceProject  = "project"
	SandboxSourceBot      = "bot"
	SandboxSourceOwnerBot = "owner_bot"
)

// sandboxFullAccess is the owner-Bot capability on the current device.
const sandboxFullAccess = SandboxAccessRead + "," + SandboxAccessWrite + "," + SandboxAccessDelete

// BotSandboxRecord is one bot_sandboxes grant joined with the sandbox row it
// authorizes.
type BotSandboxRecord struct {
	TenantID      uuid.UUID
	BotID         string
	SandboxID     string
	Access        string
	DeviceID      string
	ParentAddress string
	OwnerBotID    string
	CreatedAt     time.Time
}

// SessionSandboxRecord is one session_sandboxes selection joined with the
// sandbox row. Access and Sources describe the effective access that made the
// Sandbox selectable; they are empty when the Session is unowned.
type SessionSandboxRecord struct {
	TenantID      uuid.UUID
	SessionID     uuid.UUID
	SandboxID     string
	DeviceID      string
	ParentAddress string
	OwnerBotID    string
	Access        string
	Sources       []string
	CreatedAt     time.Time
}

// EffectiveBotSandboxRecord is one Sandbox in a Bot's effective set. Access is
// the canonical union of every source; Sources names the sources that
// contributed (project, bot, owner_bot).
type EffectiveBotSandboxRecord struct {
	TenantID      uuid.UUID
	BotID         string
	SandboxID     string
	DeviceID      string
	ParentAddress string
	OwnerBotID    string
	Access        string
	Sources       []string
}

// sandboxAccessUnion merges two canonical access strings. Unknown/empty tokens
// are ignored: every stored grant was normalized on write, so the union only
// has to combine known tokens, never re-validate caller input.
func sandboxAccessUnion(base, add string) string {
	seen := make(map[string]bool, 3)
	for _, raw := range strings.Split(base+","+add, ",") {
		switch token := strings.TrimSpace(raw); token {
		case SandboxAccessRead, SandboxAccessWrite, SandboxAccessDelete:
			seen[token] = true
		}
	}
	ordered := make([]string, 0, 3)
	for _, token := range []string{SandboxAccessRead, SandboxAccessWrite, SandboxAccessDelete} {
		if seen[token] {
			ordered = append(ordered, token)
		}
	}
	return strings.Join(ordered, ",")
}

func appendSandboxSource(sources []string, source string) []string {
	for _, existing := range sources {
		if existing == source {
			return sources
		}
	}
	return append(sources, source)
}

// sandboxBotExists reports a missing Bot in this tenant.
func (s *Store) sandboxBotExists(ctx context.Context, db projectDB, tenantID uuid.UUID, botID string) error {
	var one int
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT 1 FROM bots WHERE tenant_id = ? AND bot_id = ?`),
		s.projectIDArg(tenantID), botID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return ErrBotNotFound
	}
	if err != nil {
		return fmt.Errorf("store: sandbox bot exists: %w", err)
	}
	return nil
}

// sandboxSessionBot reads the Bot a Session is owned by. A missing Session is
// ErrSessionNotFound; an unowned Session (pre-A4 row) returns an empty Bot and
// no error, and its selection set cannot pass the authorization check.
func (s *Store) sandboxSessionBot(ctx context.Context, db projectDB, tenantID, sessionID uuid.UUID) (string, error) {
	var botID sql.NullString
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT bot_id FROM sessions WHERE tenant_id = ? AND session_id = ?`),
		s.projectIDArg(tenantID), s.projectIDArg(sessionID)).Scan(&botID)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return "", ErrSessionNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: read session bot: %w", err)
	}
	return strings.TrimSpace(botID.String), nil
}

// AddBotSandbox grants one Sandbox to a Bot. The grant is upserted: a second
// add with a different access updates the row instead of duplicating it.
// created reports whether the grant row is new.
func (s *Store) AddBotSandbox(ctx context.Context, tenantID uuid.UUID, botID, sandboxID, access string) (bool, error) {
	botID = strings.TrimSpace(botID)
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || botID == "" || sandboxID == "" {
		return false, invalidIdentity("add bot sandbox", "tenant, bot and sandbox id are required")
	}
	access, err := NormalizeSandboxAccess(access)
	if err != nil {
		return false, err
	}
	created := false
	err = s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.sandboxBotExists(ctx, db, tenantID, botID); err != nil {
			return err
		}
		if _, err := s.lookupSandbox(ctx, db, tenantID, sandboxID); err != nil {
			return err
		}
		var existing int
		probeErr := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM bot_sandboxes WHERE tenant_id = ? AND bot_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), botID, sandboxID).Scan(&existing)
		switch {
		case errors.Is(probeErr, sql.ErrNoRows) || errors.Is(probeErr, ErrNotFound):
			created = true
			_, insertErr := db.Exec(ctx, s.projectQuery(`
				INSERT INTO bot_sandboxes (tenant_id, bot_id, sandbox_id, access)
				VALUES (?, ?, ?, ?)`),
				s.projectIDArg(tenantID), botID, sandboxID, access)
			if insertErr == nil {
				return nil
			}
			if !errors.Is(insertErr, ErrConflict) {
				return identityWriteError("add bot sandbox", insertErr)
			}
			// A concurrent writer inserted first; the upsert intent wins and the
			// update below states this call's access.
			created = false
		case probeErr != nil:
			return fmt.Errorf("store: add bot sandbox: %w", probeErr)
		}
		if _, err := db.Exec(ctx, s.projectQuery(`
			UPDATE bot_sandboxes SET access = ?
			 WHERE tenant_id = ? AND bot_id = ? AND sandbox_id = ?`),
			access, s.projectIDArg(tenantID), botID, sandboxID); err != nil {
			return identityWriteError("update bot sandbox", err)
		}
		return nil
	})
	return created, err
}

// RemoveBotSandbox deletes only the Bot's extra-grant row. The Sandbox, project
// grants and Session selections are independent and stay untouched.
func (s *Store) RemoveBotSandbox(ctx context.Context, tenantID uuid.UUID, botID, sandboxID string) error {
	botID = strings.TrimSpace(botID)
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || botID == "" || sandboxID == "" {
		return invalidIdentity("remove bot sandbox", "tenant, bot and sandbox id are required")
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.sandboxBotExists(ctx, db, tenantID, botID); err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM bot_sandboxes WHERE tenant_id = ? AND bot_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), botID, sandboxID)
		if err != nil {
			return identityWriteError("remove bot sandbox", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrBotSandboxNotFound
		}
		return nil
	})
}

// ListBotSandboxes lists a Bot's direct extra grants joined with the sandbox
// description they authorize. It does not include project-group or owner-bot
// rows: those are effective access, not an editable bot_sandboxes grant.
func (s *Store) ListBotSandboxes(ctx context.Context, tenantID uuid.UUID, botID string, limit int) ([]BotSandboxRecord, error) {
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return nil, invalidIdentity("list bot sandboxes", "tenant and bot id are required")
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []BotSandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if err := s.sandboxBotExists(ctx, db, tenantID, botID); err != nil {
			return err
		}
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT bs.sandbox_id, bs.access, sb.device_id, sb.parent_address, sb.owner_bot_id,
			       `+s.projectTime("bs.created_at")+`
			  FROM bot_sandboxes bs
			  JOIN sandboxes sb ON sb.tenant_id = bs.tenant_id AND sb.sandbox_id = bs.sandbox_id
			 WHERE bs.tenant_id = ? AND bs.bot_id = ?
			 ORDER BY bs.created_at ASC, bs.sandbox_id ASC
			 LIMIT ?`), s.projectIDArg(tenantID), botID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record BotSandboxRecord
			var created sql.NullInt64
			if err := rows.Scan(&record.SandboxID, &record.Access, &record.DeviceID,
				&record.ParentAddress, &record.OwnerBotID, &created); err != nil {
				return err
			}
			record.TenantID = tenantID
			record.BotID = botID
			if created.Valid {
				record.CreatedAt = time.UnixMicro(created.Int64).UTC()
			}
			records = append(records, record)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// AddSessionSandbox selects one Sandbox for a Session's Bash set. The Sandbox
// must be inside the Session's Bot effective authorization; the row is the
// explicit selection, not a derived one. created reports whether the row is new.
func (s *Store) AddSessionSandbox(ctx context.Context, tenantID, sessionID uuid.UUID, sandboxID string) (bool, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || sessionID == uuid.Nil || sandboxID == "" {
		return false, invalidIdentity("add session sandbox", "tenant, session and sandbox id are required")
	}
	created := false
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if _, err := s.lookupSandbox(ctx, db, tenantID, sandboxID); err != nil {
			return err
		}
		botID, err := s.sandboxSessionBot(ctx, db, tenantID, sessionID)
		if err != nil {
			return err
		}
		if botID == "" {
			return fmt.Errorf("%w: session %s has no owning bot", ErrSandboxNotAuthorized, sessionID)
		}
		access, err := s.effectiveSandboxAccess(ctx, db, tenantID, botID, sandboxID)
		if err != nil {
			return err
		}
		if access == "" {
			return fmt.Errorf("%w: bot %s has no access to %s", ErrSandboxNotAuthorized, botID, sandboxID)
		}
		tag, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO session_sandboxes (tenant_id, session_id, sandbox_id)
			VALUES (?, ?, ?)
			ON CONFLICT (tenant_id, session_id, sandbox_id) DO NOTHING`),
			s.projectIDArg(tenantID), s.projectIDArg(sessionID), sandboxID)
		if err != nil {
			return identityWriteError("add session sandbox", err)
		}
		created = tag.RowsAffected() > 0
		return nil
	})
	return created, err
}

// RemoveSessionSandbox deletes only the Session's selection row. The Sandbox
// and every other association stay untouched.
func (s *Store) RemoveSessionSandbox(ctx context.Context, tenantID, sessionID uuid.UUID, sandboxID string) error {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || sessionID == uuid.Nil || sandboxID == "" {
		return invalidIdentity("remove session sandbox", "tenant, session and sandbox id are required")
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if _, err := s.sandboxSessionBot(ctx, db, tenantID, sessionID); err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM session_sandboxes
			  WHERE tenant_id = ? AND session_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(sessionID), sandboxID)
		if err != nil {
			return identityWriteError("remove session sandbox", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrSessionSandboxNotFound
		}
		return nil
	})
}

// ListSessionSandboxes lists a Session's explicit Bash set joined with the
// effective access of the Session's Bot. A selection whose Bot lost the grant
// after it was written is still listed (the selection is durable data); Access
// is then empty rather than silently promoted.
func (s *Store) ListSessionSandboxes(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]SessionSandboxRecord, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return nil, invalidIdentity("list session sandboxes", "tenant and session ids are required")
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []SessionSandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		botID, err := s.sandboxSessionBot(ctx, db, tenantID, sessionID)
		if err != nil {
			return err
		}
		effective := map[string]EffectiveBotSandboxRecord{}
		if botID != "" {
			rows, err := s.effectiveSandboxRows(ctx, db, tenantID, botID, "")
			if err != nil {
				return err
			}
			for _, record := range aggregateEffectiveSandboxes(tenantID, botID, rows) {
				effective[record.SandboxID] = record
			}
		}
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT ss.sandbox_id, sb.device_id, sb.parent_address, sb.owner_bot_id,
			       `+s.projectTime("ss.created_at")+`
			  FROM session_sandboxes ss
			  JOIN sandboxes sb ON sb.tenant_id = ss.tenant_id AND sb.sandbox_id = ss.sandbox_id
			 WHERE ss.tenant_id = ? AND ss.session_id = ?
			 ORDER BY ss.created_at ASC, ss.sandbox_id ASC
			 LIMIT ?`), s.projectIDArg(tenantID), s.projectIDArg(sessionID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record SessionSandboxRecord
			var created sql.NullInt64
			if err := rows.Scan(&record.SandboxID, &record.DeviceID, &record.ParentAddress,
				&record.OwnerBotID, &created); err != nil {
				return err
			}
			record.TenantID = tenantID
			record.SessionID = sessionID
			if created.Valid {
				record.CreatedAt = time.UnixMicro(created.Int64).UTC()
			}
			if effectiveRecord, ok := effective[record.SandboxID]; ok {
				record.Access = effectiveRecord.Access
				record.Sources = effectiveRecord.Sources
			}
			records = append(records, record)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// effectiveSandboxRow is one source row of the effective-access union before
// aggregation. Exactly one of project/bot/owner_bot produced it.
type effectiveSandboxRow struct {
	SandboxID     string
	DeviceID      string
	ParentAddress string
	OwnerBotID    string
	Source        string
	Access        string
}

// effectiveSandboxRows runs the one union statement. sandboxID narrows the
// result to one Sandbox (the per-resource helper); an empty value returns the
// whole effective set (the list projection).
func (s *Store) effectiveSandboxRows(ctx context.Context, db projectDB, tenantID uuid.UUID, botID, sandboxID string) ([]effectiveSandboxRow, error) {
	filter := ""
	if sandboxID != "" {
		filter = " AND sb.sandbox_id = ?"
	}
	args := []any{s.projectIDArg(tenantID), botID}
	if sandboxID != "" {
		args = append(args, sandboxID)
	}
	args = append(args, s.projectIDArg(tenantID), botID)
	if sandboxID != "" {
		args = append(args, sandboxID)
	}
	args = append(args, sandboxFullAccess, s.projectIDArg(tenantID), botID)
	if sandboxID != "" {
		args = append(args, sandboxID)
	}
	rows, err := db.Query(ctx, s.projectQuery(`
		SELECT sb.sandbox_id, sb.device_id, sb.parent_address, sb.owner_bot_id,
		       '`+SandboxSourceProject+`', ps.access
		  FROM sandboxes sb
		  JOIN project_sandboxes ps
		    ON ps.tenant_id = sb.tenant_id AND ps.sandbox_id = sb.sandbox_id
		  JOIN project_members pm
		    ON pm.tenant_id = ps.tenant_id AND pm.project_id = ps.project_id
		 WHERE sb.tenant_id = ? AND pm.bot_id = ?`+filter+`
		UNION ALL
		SELECT sb.sandbox_id, sb.device_id, sb.parent_address, sb.owner_bot_id,
		       '`+SandboxSourceBot+`', bs.access
		  FROM sandboxes sb
		  JOIN bot_sandboxes bs
		    ON bs.tenant_id = sb.tenant_id AND bs.sandbox_id = sb.sandbox_id
		 WHERE sb.tenant_id = ? AND bs.bot_id = ?`+filter+`
		UNION ALL
		SELECT sb.sandbox_id, sb.device_id, sb.parent_address, sb.owner_bot_id,
		       '`+SandboxSourceOwnerBot+`', ?
		  FROM sandboxes sb
		  JOIN sandboxes root
		    ON root.tenant_id = sb.tenant_id
		   AND root.device_id = sb.device_id
		   AND root.parent_address = ''
		 WHERE sb.tenant_id = ? AND root.owner_bot_id = ?`+filter+`
		ORDER BY 1 ASC, 5 ASC`), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []effectiveSandboxRow
	for rows.Next() {
		var row effectiveSandboxRow
		if err := rows.Scan(&row.SandboxID, &row.DeviceID, &row.ParentAddress,
			&row.OwnerBotID, &row.Source, &row.Access); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// aggregateEffectiveSandboxes folds the source rows into one record per
// Sandbox: union of access tokens and the deduped source labels in first-seen
// order.
func aggregateEffectiveSandboxes(tenantID uuid.UUID, botID string, rows []effectiveSandboxRow) []EffectiveBotSandboxRecord {
	index := make(map[string]int, len(rows))
	out := make([]EffectiveBotSandboxRecord, 0, len(rows))
	for _, row := range rows {
		position, ok := index[row.SandboxID]
		if !ok {
			index[row.SandboxID] = len(out)
			out = append(out, EffectiveBotSandboxRecord{
				TenantID:      tenantID,
				BotID:         botID,
				SandboxID:     row.SandboxID,
				DeviceID:      row.DeviceID,
				ParentAddress: row.ParentAddress,
				OwnerBotID:    row.OwnerBotID,
			})
			position = len(out) - 1
		}
		record := &out[position]
		record.Access = sandboxAccessUnion(record.Access, row.Access)
		record.Sources = appendSandboxSource(record.Sources, row.Source)
	}
	return out
}

// effectiveSandboxAccess is the transaction-scoped form of the union helper.
func (s *Store) effectiveSandboxAccess(ctx context.Context, db projectDB, tenantID uuid.UUID, botID, sandboxID string) (string, error) {
	rows, err := s.effectiveSandboxRows(ctx, db, tenantID, botID, sandboxID)
	if err != nil {
		return "", err
	}
	records := aggregateEffectiveSandboxes(tenantID, botID, rows)
	if len(records) == 0 {
		return "", nil
	}
	return records[0].Access, nil
}

// EffectiveSandboxAccess returns the canonical union of access a Bot has on one
// Sandbox: project groups ∪ its own grant ∪ the device root owner's full
// capability. No grant yields an empty string, never the Sandbox default.
func (s *Store) EffectiveSandboxAccess(ctx context.Context, tenantID uuid.UUID, botID, sandboxID string) (string, error) {
	botID = strings.TrimSpace(botID)
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || botID == "" || sandboxID == "" {
		return "", invalidIdentity("effective sandbox access", "tenant, bot and sandbox id are required")
	}
	var access string
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if _, err := s.lookupSandbox(ctx, db, tenantID, sandboxID); err != nil {
			return err
		}
		var err error
		access, err = s.effectiveSandboxAccess(ctx, db, tenantID, botID, sandboxID)
		return err
	})
	return access, err
}

// ListEffectiveBotSandboxes returns every Sandbox a Bot can reach, one row per
// Sandbox with the union access and the contributing sources. This is the Bot
// authorization panel's projection; the direct grants editable by the panel are
// ListBotSandboxes.
func (s *Store) ListEffectiveBotSandboxes(ctx context.Context, tenantID uuid.UUID, botID string, limit int) ([]EffectiveBotSandboxRecord, error) {
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return nil, invalidIdentity("list effective bot sandboxes", "tenant and bot id are required")
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []EffectiveBotSandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if err := s.sandboxBotExists(ctx, db, tenantID, botID); err != nil {
			return err
		}
		rows, err := s.effectiveSandboxRows(ctx, db, tenantID, botID, "")
		if err != nil {
			return err
		}
		records = aggregateEffectiveSandboxes(tenantID, botID, rows)
		if len(records) > limit {
			records = records[:limit]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}
