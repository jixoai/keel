// Project, project membership, project↔session and account-scoped pins
// (change keel-work-ia, T0 S.2).
//
// Project is a session container, never a Board parent. Membership is an
// explicit row: adding/removing a member does not touch project_sessions, and
// linking a session whose Bot is not a member succeeds without adding that Bot
// (create-from-session pre-selects, never hardens). addMember=true is the
// explicit opt-in that also adds membership. Pin ordering is account-scoped;
// reorder carries the owner's sort_version and a stale token is a typed
// conflict that leaves the stored order untouched.
//
// The SQL is shared by PostgreSQL and SQLite through a tiny dialect seam:
// placeholders are rebound, timestamps are selected as Unix microseconds, and
// ids are selected as text. Writes run in one tenant transaction (RLS on
// PostgreSQL, the guarded tenant file on SQLite).
package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

var (
	// ErrProjectNotFound is a missing project, including a foreign-tenant id.
	ErrProjectNotFound = errors.New("store: project not found")
	// ErrProjectMemberExists reports a duplicate explicit member.
	ErrProjectMemberExists = errors.New("store: project member already exists")
	// ErrProjectSessionExists reports a duplicate session link.
	ErrProjectSessionExists = errors.New("store: session already linked to project")
	// ErrPinVersionConflict is the optimistic-reorder refusal.
	ErrPinVersionConflict = errors.New("store: pin sort version conflict")
)

// PinVersionConflictError carries the authoritative order so the HTTP layer
// can answer 409 with the same body a GET would return.
type PinVersionConflictError struct {
	CurrentVersion int64
	Pins           []SessionPinRecord
}

func (e *PinVersionConflictError) Error() string {
	return fmt.Sprintf("%v: current version %d", ErrPinVersionConflict, e.CurrentVersion)
}

// Unwrap makes errors.Is(err, ErrPinVersionConflict) true.
func (e *PinVersionConflictError) Unwrap() error { return ErrPinVersionConflict }

// ProjectLogo is the persisted project mark (change keel-icon-image-storage):
// an image reference, never a composition recipe. Whether FileID names a real
// upload is the HTTP layer's store check; this type owns the document shape.
type ProjectLogo struct {
	FileID string `json:"fileId"`
}

// NormalizeProjectLogo validates the logo document shape: empty (or {}) is the
// empty logo, otherwise exactly {"fileId":"<uuid>"}. Retired recipe keys
// (text/fontSize/pattern/gradient*/shape) are refused rather than ignored, so a
// project cannot persist a drawing recipe again.
func NormalizeProjectLogo(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return json.RawMessage(`{}`), nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	var logo ProjectLogo
	if err := dec.Decode(&logo); err != nil {
		return nil, invalidIdentity("project logo",
			`logo must be {"fileId":"<uuid>"}; the retired text/pattern/gradient recipe is not accepted`)
	}
	// json.Decoder stops at the first value; a second token is a malformed
	// document, not a logo.
	if err := dec.Decode(new(struct{})); err != io.EOF {
		return nil, invalidIdentity("project logo", "logo must be one JSON object")
	}
	logo.FileID = strings.TrimSpace(logo.FileID)
	if logo.FileID == "" {
		// An explicit {} is the same fact as an omitted logo. A recipe document
		// never reaches this branch: unknown keys already failed above.
		return json.RawMessage(`{}`), nil
	}
	id, err := uuid.Parse(logo.FileID)
	if err != nil || id == uuid.Nil {
		return nil, invalidIdentity("project logo", "logo fileId must be a UUID")
	}
	out, err := json.Marshal(ProjectLogo{FileID: id.String()})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ProjectRecord is one projects row.
type ProjectRecord struct {
	TenantID    uuid.UUID
	ProjectID   uuid.UUID
	Name        string
	Description string
	Logo        json.RawMessage
	ArchivedAt  *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProjectMemberRecord is one explicit project_members row.
type ProjectMemberRecord struct {
	TenantID  uuid.UUID
	ProjectID uuid.UUID
	BotID     string
	CreatedAt time.Time
}

// ProjectSessionRecord is one project_sessions row.
type ProjectSessionRecord struct {
	TenantID  uuid.UUID
	ProjectID uuid.UUID
	SessionID uuid.UUID
	CreatedAt time.Time
}

// SessionPinRecord is one account-scoped session_pins row.
type SessionPinRecord struct {
	TenantID       uuid.UUID
	OwnerAccountID uuid.UUID
	SessionID      uuid.UUID
	PinnedAt       time.Time
	SortKey        int64
	SortVersion    int64
}

// ProjectChip is the compact Project projection embedded in a session row.
type ProjectChip struct {
	ProjectID uuid.UUID       `json:"projectId"`
	Name      string          `json:"name"`
	Logo      json.RawMessage `json:"logo"`
	Archived  bool            `json:"archived"`
}

// projectDB is the statement surface shared by storage.DB, storage.Tx,
// TenantTx and TenantQuerier.
type projectDB interface {
	Query(ctx context.Context, sql string, args ...any) (storage.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) storage.Row
	Exec(ctx context.Context, sql string, args ...any) (storage.Result, error)
}

// projectDBFuncs adapts the repository's concrete storage handles to the
// small statement surface the project SQL needs.
type projectDBFuncs struct {
	query func(context.Context, string, ...any) (storage.Rows, error)
	row   func(context.Context, string, ...any) storage.Row
	exec  func(context.Context, string, ...any) (storage.Result, error)
}

func (f projectDBFuncs) Query(ctx context.Context, q string, args ...any) (storage.Rows, error) {
	return f.query(ctx, q, args...)
}
func (f projectDBFuncs) QueryRow(ctx context.Context, q string, args ...any) storage.Row {
	return f.row(ctx, q, args...)
}
func (f projectDBFuncs) Exec(ctx context.Context, q string, args ...any) (storage.Result, error) {
	return f.exec(ctx, q, args...)
}

func adaptProjectDB(v any) projectDB {
	switch db := v.(type) {
	case storage.DB:
		return projectDBFuncs{query: db.Query, row: db.QueryRow, exec: db.Exec}
	case storage.Tx:
		return projectDBFuncs{query: db.Query, row: db.QueryRow, exec: db.Exec}
	case TenantTx:
		return projectDBFuncs{query: db.Tx.Query, row: db.Tx.QueryRow, exec: db.Tx.Exec}
	case TenantQuerier:
		return projectDBFuncs{
			query: db.Query,
			row:   db.QueryRow,
			exec: func(context.Context, string, ...any) (storage.Result, error) {
				return nil, fmt.Errorf("%w: read-only project query", ErrUnsupported)
			},
		}
	default:
		panic(fmt.Sprintf("store: unsupported project query handle %T", v))
	}
}

func rebindProjectSQL(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 16)
	arg := 0
	inQuote := false
	for _, r := range query {
		switch r {
		case '\'':
			b.WriteRune(r)
			if inQuote {
				inQuote = false
			} else {
				inQuote = true
			}
		case '?':
			if inQuote {
				b.WriteRune(r)
				continue
			}
			arg++
			b.WriteByte('$')
			b.WriteString(fmt.Sprintf("%d", arg))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Store) projectIDArg(id uuid.UUID) any {
	if s.sqlite != nil {
		return id.String()
	}
	return id
}

func (s *Store) projectTextID(column string) string {
	if s.sqlite != nil {
		return column
	}
	return column + "::text"
}

func (s *Store) projectTime(column string) string {
	if s.sqlite != nil {
		return column
	}
	return "CAST(EXTRACT(EPOCH FROM " + column + ")*1000000 AS bigint)"
}

func (s *Store) projectTimeArg(at time.Time) any {
	if s.sqlite != nil {
		return at.UTC().UnixMicro()
	}
	return at.UTC()
}

func (s *Store) projectLogoText() string {
	if s.sqlite != nil {
		return "logo"
	}
	return "logo::text"
}

// projectSharedSessionExists is the SQL predicate for "this session has a
// viewer/editor share". Bots/Projects projections and project activity must
// ignore those rows. A creator's own editor relation restates ownership (its
// created_by equals its subject id) and is not a share (#715).
func (s *Store) projectSharedSessionExists(sessionAlias string) string {
	idExpr := sessionAlias + ".session_id"
	createdByExpr := "rr.created_by"
	if s.sqlite == nil {
		idExpr += "::text"
		// PostgreSQL stores subject_id as text and created_by as uuid.
		createdByExpr = "rr.created_by::text"
	}
	return `EXISTS (
		SELECT 1 FROM resource_relations rr
		 WHERE rr.tenant_id = ` + sessionAlias + `.tenant_id
		   AND rr.resource_type = 'session'
		   AND rr.resource_id = ` + idExpr + `
		   AND rr.relation IN ('viewer', 'editor')
		   AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = ` + createdByExpr + `))`
}

func (s *Store) projectQuery(query string) string {
	if s.sqlite != nil {
		return query
	}
	return rebindProjectSQL(query)
}

// projectRead runs one read in the tenant's scope.
func (s *Store) projectRead(ctx context.Context, tenantID uuid.UUID, fn func(projectDB) error) error {
	if s.sqlite != nil {
		return s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
			return fn(adaptProjectDB(q))
		})
	}
	if s.tenantPool != nil {
		return s.TenantScoped(ctx, tenantID, func(tx TenantTx) error {
			return fn(adaptProjectDB(tx))
		})
	}
	return fn(adaptProjectDB(s.pool))
}

// projectWrite runs one transaction in the tenant's scope.
func (s *Store) projectWrite(ctx context.Context, tenantID uuid.UUID, fn func(projectDB) error) error {
	if s.sqlite != nil || s.tenantPool != nil {
		return s.TenantScoped(ctx, tenantID, func(tx TenantTx) error {
			return fn(adaptProjectDB(tx))
		})
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin project write: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(adaptProjectDB(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit project write: %w", err)
	}
	return nil
}

func projectMicros(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	utc := at.UTC()
	return &utc
}

func scanProject(scanner storage.Row, sqlite bool) (ProjectRecord, error) {
	var (
		record                ProjectRecord
		id                    string
		logo                  string
		archived, created, up sql.NullInt64
	)
	_ = sqlite
	if err := scanner.Scan(&id, &record.Name, &record.Description, &logo, &archived, &created, &up); err != nil {
		return ProjectRecord{}, err
	}
	projectID, err := uuid.Parse(id)
	if err != nil {
		return ProjectRecord{}, fmt.Errorf("store: parse project id: %w", err)
	}
	record.ProjectID = projectID
	record.Logo = json.RawMessage(logo)
	if archived.Valid {
		record.ArchivedAt = projectMicros(time.UnixMicro(archived.Int64))
	}
	if created.Valid {
		record.CreatedAt = time.UnixMicro(created.Int64).UTC()
	}
	if up.Valid {
		record.UpdatedAt = time.UnixMicro(up.Int64).UTC()
	}
	return record, nil
}

func normalizeProjectRecord(record ProjectRecord) (ProjectRecord, error) {
	record.Name = strings.TrimSpace(record.Name)
	record.Description = strings.TrimSpace(record.Description)
	logo, err := NormalizeProjectLogo(record.Logo)
	if err != nil {
		return ProjectRecord{}, err
	}
	record.Logo = logo
	return record, nil
}

// CreateProject inserts one project. The caller supplies TenantID/ProjectID.
func (s *Store) CreateProject(ctx context.Context, record ProjectRecord) (ProjectRecord, error) {
	record, err := normalizeProjectRecord(record)
	if err != nil {
		return ProjectRecord{}, err
	}
	if record.TenantID == uuid.Nil || record.ProjectID == uuid.Nil || record.Name == "" {
		return ProjectRecord{}, invalidIdentity("create project", "tenant, project id and name are required")
	}
	err = s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		_, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO projects (tenant_id, project_id, name, description, logo)
			VALUES (?, ?, ?, ?, ?)`),
			s.projectIDArg(record.TenantID), s.projectIDArg(record.ProjectID),
			record.Name, record.Description, string(record.Logo))
		if err != nil {
			return identityWriteError("create project", err)
		}
		if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, db, record.TenantID,
			resourceTypeProject, record.ProjectID.String(), uuid.Nil, projectLogoBlobID(record.Logo)); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return ProjectRecord{}, err
	}
	return s.GetProject(ctx, record.TenantID, record.ProjectID)
}

// CreateProjectBundle creates a project with its explicit members and an
// optional source session in one transaction. The source session is linked, but
// its Bot is not added to project_members: membership is exactly memberBotIDs.
func (s *Store) CreateProjectBundle(ctx context.Context, record ProjectRecord, memberBotIDs []string, sourceSessionID *uuid.UUID) (ProjectRecord, error) {
	record, err := normalizeProjectRecord(record)
	if err != nil {
		return ProjectRecord{}, err
	}
	if record.TenantID == uuid.Nil || record.ProjectID == uuid.Nil || record.Name == "" {
		return ProjectRecord{}, invalidIdentity("create project", "tenant, project id and name are required")
	}
	unique := make(map[string]bool, len(memberBotIDs))
	for _, raw := range memberBotIDs {
		botID := strings.TrimSpace(raw)
		if botID != "" {
			unique[botID] = true
		}
	}
	err = s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		if _, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO projects (tenant_id, project_id, name, description, logo)
			VALUES (?, ?, ?, ?, ?)`),
			s.projectIDArg(record.TenantID), s.projectIDArg(record.ProjectID),
			record.Name, record.Description, string(record.Logo)); err != nil {
			return identityWriteError("create project", err)
		}
		if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, db, record.TenantID,
			resourceTypeProject, record.ProjectID.String(), uuid.Nil, projectLogoBlobID(record.Logo)); err != nil {
			return err
		}
		for botID := range unique {
			var one int
			err := db.QueryRow(ctx, s.projectQuery(
				`SELECT 1 FROM bots WHERE tenant_id = ? AND bot_id = ?`),
				s.projectIDArg(record.TenantID), botID).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
				return invalidIdentity("create project", "member bot %s does not exist", botID)
			}
			if err != nil {
				return err
			}
			if _, err := db.Exec(ctx, s.projectQuery(`
				INSERT INTO project_members (tenant_id, project_id, bot_id) VALUES (?, ?, ?)`),
				s.projectIDArg(record.TenantID), s.projectIDArg(record.ProjectID), botID); err != nil {
				return identityWriteError("create project member", err)
			}
		}
		if sourceSessionID == nil {
			return nil
		}
		var one int
		err := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM sessions WHERE tenant_id = ? AND session_id = ?`),
			s.projectIDArg(record.TenantID), s.projectIDArg(*sourceSessionID)).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO project_sessions (tenant_id, session_id, project_id) VALUES (?, ?, ?)`),
			s.projectIDArg(record.TenantID), s.projectIDArg(*sourceSessionID),
			s.projectIDArg(record.ProjectID)); err != nil {
			return identityWriteError("create project source session", err)
		}
		return nil
	})
	if err != nil {
		return ProjectRecord{}, err
	}
	return s.GetProject(ctx, record.TenantID, record.ProjectID)
}

// GetProject reads one project. A missing/foreign project is ErrProjectNotFound.
func (s *Store) GetProject(ctx context.Context, tenantID, projectID uuid.UUID) (ProjectRecord, error) {
	var record ProjectRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		row := db.QueryRow(ctx, s.projectQuery(`
			SELECT `+s.projectTextID("project_id")+`, name, description, `+s.projectLogoText()+`,
			       `+s.projectTime("archived_at")+`, `+s.projectTime("created_at")+`, `+s.projectTime("updated_at")+`
			  FROM projects WHERE tenant_id = ? AND project_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID))
		scanned, err := scanProject(row, s.sqlite != nil)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return ErrProjectNotFound
		}
		if err != nil {
			return fmt.Errorf("store: get project: %w", err)
		}
		record = scanned
		return nil
	})
	if err != nil {
		return ProjectRecord{}, err
	}
	record.TenantID = tenantID
	return record, nil
}

// ListProjects lists a tenant's projects. Ordering is server-authoritative:
// active before archived, projects with sessions before empty ones, then the
// newest session activity, then project id.
func (s *Store) ListProjects(ctx context.Context, tenantID uuid.UUID, includeArchived bool, limit int) ([]ProjectRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	archiveClause := ""
	if !includeArchived {
		archiveClause = " AND archived_at IS NULL"
	}
	var records []ProjectRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT `+s.projectTextID("p.project_id")+`, p.name, p.description, `+s.projectLogoText()+`,
			       `+s.projectTime("p.archived_at")+`, `+s.projectTime("p.created_at")+`, `+s.projectTime("p.updated_at")+`
			  FROM projects p
			 WHERE p.tenant_id = ?`+archiveClause+`
			 ORDER BY CASE WHEN p.archived_at IS NULL THEN 0 ELSE 1 END,
			          CASE WHEN EXISTS (
			              SELECT 1 FROM project_sessions ps
			                JOIN sessions s ON s.tenant_id = ps.tenant_id AND s.session_id = ps.session_id
			               WHERE ps.tenant_id = p.tenant_id AND ps.project_id = p.project_id
			                 AND NOT `+s.projectSharedSessionExists("s")+`)
			          THEN 0 ELSE 1 END,
			          COALESCE((
			              SELECT MAX(s.updated_at) FROM project_sessions ps
			                JOIN sessions s ON s.tenant_id = ps.tenant_id AND s.session_id = ps.session_id
			               WHERE ps.tenant_id = p.tenant_id AND ps.project_id = p.project_id
			                 AND NOT `+s.projectSharedSessionExists("s")+`), p.created_at) DESC,
			          p.project_id ASC
			 LIMIT ?`), s.projectIDArg(tenantID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			record, err := scanProject(rows, s.sqlite != nil)
			if err != nil {
				return err
			}
			record.TenantID = tenantID
			records = append(records, record)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// UpdateProject replaces name/description/logo.
func (s *Store) UpdateProject(ctx context.Context, record ProjectRecord) (ProjectRecord, error) {
	record, err := normalizeProjectRecord(record)
	if err != nil {
		// A row written before keel-icon-image-storage can still hold the retired
		// recipe. Refuse the update explicitly instead of answering a generic
		// "invalid logo": the caller must clear the logo or set a rendered image.
		return ProjectRecord{}, invalidIdentity("update project",
			"the stored project logo predates image storage; clear the logo ({\"logo\":{}}) or set a rendered image before updating the project")
	}
	if record.TenantID == uuid.Nil || record.ProjectID == uuid.Nil || record.Name == "" {
		return ProjectRecord{}, invalidIdentity("update project", "tenant, project id and name are required")
	}
	err = s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		oldLogo, err := s.lockedProjectLogo(ctx, db, record.TenantID, record.ProjectID)
		if err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(`
			UPDATE projects
			   SET name = ?, description = ?, logo = ?, updated_at = ?
			 WHERE tenant_id = ? AND project_id = ?`),
			record.Name, record.Description, string(record.Logo), s.projectTimeArg(time.Now()),
			s.projectIDArg(record.TenantID), s.projectIDArg(record.ProjectID))
		if err != nil {
			return identityWriteError("update project", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrProjectNotFound
		}
		return syncIdentityResourceBlob(ctx, s.sqlite != nil, db, record.TenantID,
			resourceTypeProject, record.ProjectID.String(),
			projectLogoBlobID(oldLogo), projectLogoBlobID(record.Logo))
	})
	if err != nil {
		return ProjectRecord{}, err
	}
	return s.GetProject(ctx, record.TenantID, record.ProjectID)
}

// SetProjectArchived archives or restores a project.
func (s *Store) SetProjectArchived(ctx context.Context, tenantID, projectID uuid.UUID, archived bool) error {
	var archivedArg any
	if archived {
		archivedArg = s.projectTimeArg(time.Now())
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		tag, err := db.Exec(ctx, s.projectQuery(`
			UPDATE projects SET archived_at = ?, updated_at = ?
			 WHERE tenant_id = ? AND project_id = ?`),
			archivedArg, s.projectTimeArg(time.Now()), s.projectIDArg(tenantID), s.projectIDArg(projectID))
		if err != nil {
			return identityWriteError("archive project", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrProjectNotFound
		}
		return nil
	})
}

// DeleteProject removes a project. Members and links cascade; sessions and
// Sandboxes are untouched.
func (s *Store) DeleteProject(ctx context.Context, tenantID, projectID uuid.UUID) error {
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		oldLogo, err := s.lockedProjectLogo(ctx, db, tenantID, projectID)
		if err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM projects WHERE tenant_id = ? AND project_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID))
		if err != nil {
			return identityWriteError("delete project", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrProjectNotFound
		}
		return syncIdentityResourceBlob(ctx, s.sqlite != nil, db, tenantID,
			resourceTypeProject, projectID.String(), projectLogoBlobID(oldLogo), uuid.Nil)
	})
}

// lockedProjectLogo reads the current logo inside a project write transaction.
// PG takes a row lock so two concurrent updates serialize their old/new blob
// pair; SQLite's tenant write transaction is already exclusive.
func (s *Store) lockedProjectLogo(ctx context.Context, db projectDB, tenantID, projectID uuid.UUID) (json.RawMessage, error) {
	lock := ""
	if s.sqlite == nil {
		lock = " FOR UPDATE"
	}
	var raw []byte
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT logo FROM projects
		  WHERE tenant_id = ? AND project_id = ?`+lock),
		s.projectIDArg(tenantID), s.projectIDArg(projectID)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return nil, ErrProjectNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: read project logo: %w", err)
	}
	return json.RawMessage(raw), nil
}

func (s *Store) projectExists(ctx context.Context, db projectDB, tenantID, projectID uuid.UUID) error {
	var one int
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT 1 FROM projects WHERE tenant_id = ? AND project_id = ?`),
		s.projectIDArg(tenantID), s.projectIDArg(projectID)).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return ErrProjectNotFound
	}
	if err != nil {
		return fmt.Errorf("store: project exists: %w", err)
	}
	return nil
}

// AddProjectMember adds an explicit member. created=false means the row was
// already there.
func (s *Store) AddProjectMember(ctx context.Context, tenantID, projectID uuid.UUID, botID string) (bool, error) {
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return false, invalidIdentity("add project member", "bot id is required")
	}
	var created bool
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		var one int
		err := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM bots WHERE tenant_id = ? AND bot_id = ?`),
			s.projectIDArg(tenantID), botID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return invalidIdentity("add project member", "bot does not exist in this tenant")
		}
		if err != nil {
			return fmt.Errorf("store: add project member: %w", err)
		}
		tag, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO project_members (tenant_id, project_id, bot_id)
			VALUES (?, ?, ?)
			ON CONFLICT (tenant_id, project_id, bot_id) DO NOTHING`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID), botID)
		if err != nil {
			return identityWriteError("add project member", err)
		}
		created = tag.RowsAffected() > 0
		return nil
	})
	return created, err
}

// RemoveProjectMember deletes only the member row. Existing links stay.
func (s *Store) RemoveProjectMember(ctx context.Context, tenantID, projectID uuid.UUID, botID string) error {
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM project_members WHERE tenant_id = ? AND project_id = ? AND bot_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID), strings.TrimSpace(botID))
		if err != nil {
			return identityWriteError("remove project member", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListProjectMembers lists explicit members.
func (s *Store) ListProjectMembers(ctx context.Context, tenantID, projectID uuid.UUID, limit int) ([]ProjectMemberRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var records []ProjectMemberRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT `+s.projectTextID("project_id")+`, bot_id, `+s.projectTime("created_at")+`
			  FROM project_members
			 WHERE tenant_id = ? AND project_id = ?
			 ORDER BY created_at ASC, bot_id ASC
			 LIMIT ?`), s.projectIDArg(tenantID), s.projectIDArg(projectID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record ProjectMemberRecord
			var id string
			var created sql.NullInt64
			if err := rows.Scan(&id, &record.BotID, &created); err != nil {
				return err
			}
			parsed, err := uuid.Parse(id)
			if err != nil {
				return err
			}
			record.TenantID = tenantID
			record.ProjectID = parsed
			if created.Valid {
				record.CreatedAt = time.UnixMicro(created.Int64).UTC()
			}
			records = append(records, record)
		}
		return rows.Err()
	})
	return records, err
}

// LinkProjectSession links a session. A Bot that is not a member does not block
// the link; it is shown as a non-member (badge) by the projection. addMember is
// the explicit opt-in that also adds the session's Bot to project_members.
func (s *Store) LinkProjectSession(ctx context.Context, tenantID, projectID, sessionID uuid.UUID, addMember bool) (bool, error) {
	var created bool
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		var botID sql.NullString
		err := db.QueryRow(ctx, s.projectQuery(
			`SELECT bot_id FROM sessions WHERE tenant_id = ? AND session_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(sessionID)).Scan(&botID)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: link project session: %w", err)
		}
		if addMember && botID.Valid && strings.TrimSpace(botID.String) != "" {
			if _, err := db.Exec(ctx, s.projectQuery(`
				INSERT INTO project_members (tenant_id, project_id, bot_id)
				VALUES (?, ?, ?)
				ON CONFLICT (tenant_id, project_id, bot_id) DO NOTHING`),
				s.projectIDArg(tenantID), s.projectIDArg(projectID), botID.String); err != nil {
				return identityWriteError("link project session member", err)
			}
		}
		tag, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO project_sessions (tenant_id, session_id, project_id)
			VALUES (?, ?, ?)
			ON CONFLICT (tenant_id, session_id, project_id) DO NOTHING`),
			s.projectIDArg(tenantID), s.projectIDArg(sessionID), s.projectIDArg(projectID))
		if err != nil {
			return identityWriteError("link project session", err)
		}
		created = tag.RowsAffected() > 0
		return nil
	})
	return created, err
}

// UnlinkProjectSession removes one session from a project.
func (s *Store) UnlinkProjectSession(ctx context.Context, tenantID, projectID, sessionID uuid.UUID) error {
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM project_sessions WHERE tenant_id = ? AND project_id = ? AND session_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID), s.projectIDArg(sessionID))
		if err != nil {
			return identityWriteError("unlink project session", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListProjectSessions lists a project's sessions in L2 order: newest created
// first, then session id. This is the server authority for the project tree.
func (s *Store) ListProjectSessions(ctx context.Context, tenantID, projectID uuid.UUID, limit int) ([]ProjectSessionRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []ProjectSessionRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT `+s.projectTextID("session_id")+`, `+s.projectTime("created_at")+`
			  FROM project_sessions
			 WHERE tenant_id = ? AND project_id = ?
			 ORDER BY created_at DESC, session_id DESC
			 LIMIT ?`), s.projectIDArg(tenantID), s.projectIDArg(projectID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record ProjectSessionRecord
			var id string
			var created sql.NullInt64
			if err := rows.Scan(&id, &created); err != nil {
				return err
			}
			sessionID, err := uuid.Parse(id)
			if err != nil {
				return err
			}
			record.TenantID = tenantID
			record.ProjectID = projectID
			record.SessionID = sessionID
			if created.Valid {
				record.CreatedAt = time.UnixMicro(created.Int64).UTC()
			}
			records = append(records, record)
		}
		return rows.Err()
	})
	return records, err
}

// ListSessionProjects lists the projects containing one session.
func (s *Store) ListSessionProjects(ctx context.Context, tenantID, sessionID uuid.UUID) ([]ProjectRecord, error) {
	var records []ProjectRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT `+s.projectTextID("p.project_id")+`, p.name, p.description, `+s.projectLogoText()+`,
			       `+s.projectTime("p.archived_at")+`, `+s.projectTime("p.created_at")+`, `+s.projectTime("p.updated_at")+`
			  FROM projects p
			  JOIN project_sessions ps ON ps.tenant_id = p.tenant_id AND ps.project_id = p.project_id
			 WHERE p.tenant_id = ? AND ps.session_id = ?
			 ORDER BY p.updated_at DESC, p.project_id ASC`),
			s.projectIDArg(tenantID), s.projectIDArg(sessionID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			record, err := scanProject(rows, s.sqlite != nil)
			if err != nil {
				return err
			}
			record.TenantID = tenantID
			records = append(records, record)
		}
		return rows.Err()
	})
	return records, err
}

// ListProjectChipsForSessions resolves chips for a page of sessions in one
// query. The result is keyed by session id; projects are ordered by their
// latest session activity, then id.
func (s *Store) ListProjectChipsForSessions(ctx context.Context, tenantID uuid.UUID, sessionIDs []uuid.UUID) (map[uuid.UUID][]ProjectChip, error) {
	out := make(map[uuid.UUID][]ProjectChip, len(sessionIDs))
	if len(sessionIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(sessionIDs))
	args := make([]any, 0, len(sessionIDs)+1)
	args = append(args, s.projectIDArg(tenantID))
	for i, id := range sessionIDs {
		placeholders[i] = "?"
		args = append(args, s.projectIDArg(id))
	}
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT `+s.projectTextID("ps.session_id")+`, `+s.projectTextID("p.project_id")+`,
			       p.name, `+s.projectLogoText()+`,
			       CASE WHEN p.archived_at IS NULL THEN 0 ELSE 1 END,
			       COALESCE((
			           SELECT MAX(s2.updated_at) FROM project_sessions ps2
			             JOIN sessions s2 ON s2.tenant_id = ps2.tenant_id AND s2.session_id = ps2.session_id
			            WHERE ps2.tenant_id = p.tenant_id AND ps2.project_id = p.project_id
			              AND NOT `+s.projectSharedSessionExists("s2")+`), p.updated_at) AS activity
			  FROM project_sessions ps
			  JOIN projects p ON p.tenant_id = ps.tenant_id AND p.project_id = ps.project_id
			 WHERE ps.tenant_id = ? AND ps.session_id IN (`+strings.Join(placeholders, ",")+`)
			 ORDER BY ps.session_id ASC, activity DESC, p.project_id ASC`), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sessionID, projectID, name, logo string
			var archived int
			var activity any
			if err := rows.Scan(&sessionID, &projectID, &name, &logo, &archived, &activity); err != nil {
				return err
			}
			sid, err := uuid.Parse(sessionID)
			if err != nil {
				return err
			}
			pid, err := uuid.Parse(projectID)
			if err != nil {
				return err
			}
			out[sid] = append(out[sid], ProjectChip{
				ProjectID: pid, Name: name, Logo: json.RawMessage(logo), Archived: archived != 0,
			})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// lockPinOwner serializes one account's pin mutations on PostgreSQL. SQLite
// already serializes writers with BEGIN IMMEDIATE, so it needs no extra lock.
func (s *Store) lockPinOwner(ctx context.Context, db projectDB, tenantID, owner uuid.UUID) error {
	if s.sqlite != nil {
		return nil
	}
	_, err := db.Exec(ctx, s.projectQuery(
		`SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))`), tenantID.String(), owner.String())
	return err
}

// currentPinVersion reports the account's authoritative pin-order version: the
// number the last mutation issued. It is monotonic and never derived from the
// live rows, so removing every pin cannot reset it (change keel-pin-version).
// On first use it is seeded from the highest version already on disk, and the
// seed is written down so the next mutation continues above it.
func (s *Store) currentPinVersion(ctx context.Context, db projectDB, tenantID, owner uuid.UUID) (int64, error) {
	var version sql.NullInt64
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT version FROM pin_sort_state WHERE tenant_id = ? AND owner_account_id = ?`),
		s.projectIDArg(tenantID), s.projectIDArg(owner)).Scan(&version)
	if err == nil {
		return version.Int64, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	// No counter yet: seed from whatever the rows carry, so an upgraded
	// database keeps handing out increasing numbers instead of restarting.
	seeded, seedErr := s.pinVersion(ctx, db, tenantID, owner)
	if seedErr != nil {
		return 0, seedErr
	}
	if _, err := db.Exec(ctx, s.projectQuery(`
		INSERT INTO pin_sort_state (tenant_id, owner_account_id, version, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT (tenant_id, owner_account_id) DO NOTHING`),
		s.projectIDArg(tenantID), s.projectIDArg(owner), seeded); err != nil {
		return 0, identityWriteError("seed pin version", err)
	}
	return seeded, nil
}

// issuePinVersion advances the counter and returns the new token. The caller
// holds the owner advisory lock, so the read-modify-write is serialised.
func (s *Store) issuePinVersion(ctx context.Context, db projectDB, tenantID, owner uuid.UUID) (int64, error) {
	current, err := s.currentPinVersion(ctx, db, tenantID, owner)
	if err != nil {
		return 0, err
	}
	next := current + 1
	if _, err := db.Exec(ctx, s.projectQuery(
		`UPDATE pin_sort_state SET version = ?, updated_at = CURRENT_TIMESTAMP
		  WHERE tenant_id = ? AND owner_account_id = ?`),
		next, s.projectIDArg(tenantID), s.projectIDArg(owner)); err != nil {
		return 0, identityWriteError("issue pin version", err)
	}
	return next, nil
}

// pinVersion reports the highest version recorded on the pin rows. It is the
// seed for `issuePinVersion`, never the authority.
// PinSortVersion reports the account's authoritative pin-order version for
// read-only callers (the list route). It seeds the counter on first use exactly
// like a mutation would, so the first list answer and the first mutation agree.
func (s *Store) PinSortVersion(ctx context.Context, tenantID, ownerAccountID uuid.UUID) (int64, error) {
	var version int64
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.lockPinOwner(ctx, db, tenantID, ownerAccountID); err != nil {
			return err
		}
		var inner error
		version, inner = s.currentPinVersion(ctx, db, tenantID, ownerAccountID)
		return inner
	})
	return version, err
}

func (s *Store) pinVersion(ctx context.Context, db projectDB, tenantID, owner uuid.UUID) (int64, error) {
	var version sql.NullInt64
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT MAX(sort_version) FROM session_pins WHERE tenant_id = ? AND owner_account_id = ?`),
		s.projectIDArg(tenantID), s.projectIDArg(owner)).Scan(&version)
	if err != nil {
		return 0, err
	}
	if !version.Valid {
		return 0, nil
	}
	return version.Int64, nil
}

func (s *Store) listPinsTx(ctx context.Context, db projectDB, tenantID, owner uuid.UUID) ([]SessionPinRecord, error) {
	rows, err := db.Query(ctx, s.projectQuery(`
		SELECT `+s.projectTextID("session_id")+`, `+s.projectTime("pinned_at")+`, sort_key, sort_version
		  FROM session_pins
		 WHERE tenant_id = ? AND owner_account_id = ?
		 ORDER BY sort_key DESC, pinned_at DESC, session_id ASC`),
		s.projectIDArg(tenantID), s.projectIDArg(owner))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pins []SessionPinRecord
	for rows.Next() {
		var pin SessionPinRecord
		var id string
		var pinned sql.NullInt64
		if err := rows.Scan(&id, &pinned, &pin.SortKey, &pin.SortVersion); err != nil {
			return nil, err
		}
		sessionID, err := uuid.Parse(id)
		if err != nil {
			return nil, err
		}
		pin.TenantID = tenantID
		pin.OwnerAccountID = owner
		pin.SessionID = sessionID
		if pinned.Valid {
			pin.PinnedAt = time.UnixMicro(pinned.Int64).UTC()
		}
		pins = append(pins, pin)
	}
	return pins, rows.Err()
}

// ListSessionPins returns the account's pin order.
func (s *Store) ListSessionPins(ctx context.Context, tenantID, ownerAccountID uuid.UUID) ([]SessionPinRecord, error) {
	var pins []SessionPinRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		var err error
		pins, err = s.listPinsTx(ctx, db, tenantID, ownerAccountID)
		return err
	})
	if pins == nil {
		pins = []SessionPinRecord{}
	}
	return pins, err
}

// PinSession pins a session at the top of the owner's pin list and returns the
// new list version. Pinning an already-pinned session is idempotent.
func (s *Store) PinSession(ctx context.Context, tenantID, ownerAccountID, sessionID uuid.UUID) (SessionPinRecord, int64, error) {
	var pin SessionPinRecord
	var version int64
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.lockPinOwner(ctx, db, tenantID, ownerAccountID); err != nil {
			return err
		}
		var one int
		err := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM sessions WHERE tenant_id = ? AND session_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(sessionID)).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		existing, err := s.listPinsTx(ctx, db, tenantID, ownerAccountID)
		if err != nil {
			return err
		}
		for _, candidate := range existing {
			if candidate.SessionID == sessionID {
				pin = candidate
				version = candidate.SortVersion
				return nil
			}
		}
		version, err = s.issuePinVersion(ctx, db, tenantID, ownerAccountID)
		if err != nil {
			return err
		}
		var top int64
		if len(existing) > 0 {
			top = existing[0].SortKey + 1
		}
		if err := s.bumpPinVersion(ctx, db, tenantID, ownerAccountID, version); err != nil {
			return err
		}
		now := time.Now().UTC()
		if _, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO session_pins (tenant_id, owner_account_id, session_id, pinned_at, sort_key, sort_version)
			VALUES (?, ?, ?, ?, ?, ?)`),
			s.projectIDArg(tenantID), s.projectIDArg(ownerAccountID), s.projectIDArg(sessionID),
			s.projectTimeArg(now), top, version); err != nil {
			return identityWriteError("pin session", err)
		}
		pin = SessionPinRecord{
			TenantID: tenantID, OwnerAccountID: ownerAccountID, SessionID: sessionID,
			PinnedAt: now, SortKey: top, SortVersion: version,
		}
		return nil
	})
	return pin, version, err
}

func (s *Store) bumpPinVersion(ctx context.Context, db projectDB, tenantID, owner uuid.UUID, version int64) error {
	_, err := db.Exec(ctx, s.projectQuery(
		`UPDATE session_pins SET sort_version = ? WHERE tenant_id = ? AND owner_account_id = ?`),
		version, s.projectIDArg(tenantID), s.projectIDArg(owner))
	return err
}

// UnpinSession removes a pin and bumps the remaining version.
func (s *Store) UnpinSession(ctx context.Context, tenantID, ownerAccountID, sessionID uuid.UUID) (bool, error) {
	removed := false
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.lockPinOwner(ctx, db, tenantID, ownerAccountID); err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM session_pins WHERE tenant_id = ? AND owner_account_id = ? AND session_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(ownerAccountID), s.projectIDArg(sessionID))
		if err != nil {
			return identityWriteError("unpin session", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		removed = true
		// Advance the counter, then stamp the remaining rows with it so the list
		// route (which reads the rows) reports the same version the next
		// mutation will demand. Without the stamp, unpinning one of several
		// pins left the list answering a stale token, and every reorder built
		// from that token got a false 409.
		issued, err := s.issuePinVersion(ctx, db, tenantID, ownerAccountID)
		if err != nil {
			return err
		}
		return s.bumpPinVersion(ctx, db, tenantID, ownerAccountID, issued)
	})
	return removed, err
}

// ReorderSessionPins applies an ordered id list. A stale sort_version returns
// *PinVersionConflictError with the authoritative order; the stored rows are
// not modified.
func (s *Store) ReorderSessionPins(ctx context.Context, tenantID, ownerAccountID uuid.UUID, ordered []uuid.UUID, expectedVersion int64) ([]SessionPinRecord, int64, error) {
	var pins []SessionPinRecord
	var version int64
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.lockPinOwner(ctx, db, tenantID, ownerAccountID); err != nil {
			return err
		}
		current, err := s.listPinsTx(ctx, db, tenantID, ownerAccountID)
		if err != nil {
			return err
		}
		current_version, err := s.currentPinVersion(ctx, db, tenantID, ownerAccountID)
		if err != nil {
			return err
		}
		if current_version != expectedVersion {
			return &PinVersionConflictError{CurrentVersion: current_version, Pins: current}
		}
		if len(current) == 0 && len(ordered) == 0 {
			pins = []SessionPinRecord{}
			return nil
		}
		if len(current) != len(ordered) {
			return invalidIdentity("reorder pins", "ordered session ids must contain every pin exactly once")
		}
		known := make(map[uuid.UUID]bool, len(current))
		for _, pin := range current {
			known[pin.SessionID] = true
		}
		for _, id := range ordered {
			if !known[id] {
				return invalidIdentity("reorder pins", "ordered session ids must contain every pin exactly once")
			}
			delete(known, id)
		}
		if len(known) != 0 {
			return invalidIdentity("reorder pins", "ordered session ids must contain every pin exactly once")
		}
		version, err = s.issuePinVersion(ctx, db, tenantID, ownerAccountID)
		if err != nil {
			return err
		}
		for index, sessionID := range ordered {
			sortKey := int64(len(ordered) - index)
			if _, err := db.Exec(ctx, s.projectQuery(`
				UPDATE session_pins SET sort_key = ?, sort_version = ?
				 WHERE tenant_id = ? AND owner_account_id = ? AND session_id = ?`),
				sortKey, version, s.projectIDArg(tenantID), s.projectIDArg(ownerAccountID),
				s.projectIDArg(sessionID)); err != nil {
				return identityWriteError("reorder pins", err)
			}
		}
		pins, err = s.listPinsTx(ctx, db, tenantID, ownerAccountID)
		return err
	})
	if err != nil {
		return nil, version, err
	}
	if pins == nil {
		pins = []SessionPinRecord{}
	}
	return pins, version, nil
}
