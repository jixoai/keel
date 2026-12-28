package store

// Executable permission policies (change keel-bash-host-exec, #621; Slice S1).
//
// One typed executable-view document per (tenant, subject_kind, subject_id,
// kind). The rule language and evaluator live in internal/execpolicy and the
// domain validation in internal/access; this file stores the row, keeps a
// monotonic revision and appends a `permission_policy.write` audit row (actor,
// subject, before/after revision, reason) in the same transaction as the write.
//
// The SQL reuses the projects.go dialect seam (projectQuery / projectIDArg /
// projectTime) so PostgreSQL and SQLite run one statement set. Public reads
// return the domain row or (found=false, nil error) when a scope has no policy:
// absence is the deployment default (all-open), not an error.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/execpolicy"
)

// Policy subject and kind vocabulary (mirrors internal/access; the store
// checks the closed sets so a corrupted row cannot enter through SQL).
const (
	PermissionPolicyKindShellHostExec = "shell.host_exec"

	PermissionPolicySubjectTenant  = execpolicy.SubjectTenant
	PermissionPolicySubjectAccount = execpolicy.SubjectAccount
	PermissionPolicySubjectBot     = execpolicy.SubjectBot
	PermissionPolicySubjectSession = execpolicy.SubjectSession
)

var (
	// ErrPermissionPolicyNotFound is a missing policy row (including a
	// foreign-tenant id). It wraps ErrNotFound so HTTP handlers map it to 404.
	ErrPermissionPolicyNotFound = fmt.Errorf("%w: permission policy not found", ErrNotFound)
	// ErrPermissionPolicyExists is a create whose (tenant, subject, kind) already
	// has a row. It wraps ErrConflict.
	ErrPermissionPolicyExists = fmt.Errorf("%w: a permission policy already exists for this subject and kind", ErrConflict)
	// ErrPermissionPolicyRevisionConflict is a compare-and-swap write whose
	// expected revision no longer matches the stored row (a concurrent write
	// moved it). It wraps ErrConflict.
	ErrPermissionPolicyRevisionConflict = fmt.Errorf("%w: permission policy revision moved", ErrConflict)
)

// PermissionPolicyRecord is one permission_policies row.
type PermissionPolicyRecord struct {
	TenantID      uuid.UUID
	ID            uuid.UUID
	SubjectKind   string
	SubjectID     string
	Kind          string
	Policy        execpolicy.Policy
	Revision      int64
	CreatedBy     uuid.UUID
	UpdatedBy     uuid.UUID
	UpdatedReason string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	// ConsentDecisionID and ApprovedBy are not stored columns: they carry the
	// operator approval attribution of an approved loosening write into the
	// permission_policy.write audit row (change keel-bash-host-exec, #621; S3).
	ConsentDecisionID uuid.UUID
	ApprovedBy        string
}

// PermissionPolicyFilter narrows ListPermissionPolicies. A zero field is "any".
type PermissionPolicyFilter struct {
	Kind        string
	SubjectKind string
	SubjectID   string
}

// ValidPermissionPolicyKind reports whether kind is in the closed kind set.
func ValidPermissionPolicyKind(kind string) bool {
	return kind == PermissionPolicyKindShellHostExec
}

// ValidPermissionPolicySubjectKind reports whether kind is one of the four
// subject scopes.
func ValidPermissionPolicySubjectKind(kind string) bool {
	switch kind {
	case PermissionPolicySubjectTenant, PermissionPolicySubjectAccount,
		PermissionPolicySubjectBot, PermissionPolicySubjectSession:
		return true
	}
	return false
}

// normalizePermissionPolicyRecord trims and validates the row's addressable
// fields, canonicalizes uuid subject ids (so a uuid written upper-case matches
// the lower-case form on both dialects) and validates the policy document
// through the shared rule language. It does not run executable containment:
// the access layer validates that before the store write; a stored executable
// path is opaque here.
func normalizePermissionPolicyRecord(record PermissionPolicyRecord) (PermissionPolicyRecord, error) {
	record.SubjectKind = strings.TrimSpace(record.SubjectKind)
	record.SubjectID = strings.TrimSpace(record.SubjectID)
	record.Kind = strings.TrimSpace(record.Kind)
	record.UpdatedReason = strings.TrimSpace(record.UpdatedReason)
	switch {
	case record.TenantID == uuid.Nil:
		return PermissionPolicyRecord{}, invalidIdentity("permission policy", "tenant id is required")
	case !ValidPermissionPolicySubjectKind(record.SubjectKind):
		return PermissionPolicyRecord{}, invalidIdentity("permission policy", "unknown subject kind %q (want tenant, account, bot or session)", record.SubjectKind)
	case record.SubjectID == "":
		return PermissionPolicyRecord{}, invalidIdentity("permission policy", "subject id is required")
	case !ValidPermissionPolicyKind(record.Kind):
		return PermissionPolicyRecord{}, invalidIdentity("permission policy", "unknown policy kind %q (want %s)", record.Kind, PermissionPolicyKindShellHostExec)
	}
	if record.SubjectKind != PermissionPolicySubjectBot {
		parsed, err := uuid.Parse(record.SubjectID)
		if err != nil || parsed == uuid.Nil {
			return PermissionPolicyRecord{}, invalidIdentity("permission policy", "subject id %q is not a uuid for subject kind %s", record.SubjectID, record.SubjectKind)
		}
		record.SubjectID = parsed.String()
	}
	if record.ID == uuid.Nil {
		record.ID = uuid.New()
	}
	if record.Policy.Default != execpolicy.ModeAllow && record.Policy.Default != execpolicy.ModeDeny {
		return PermissionPolicyRecord{}, invalidIdentity("permission policy", "default must be allow or deny, got %q", record.Policy.Default)
	}
	if len(record.Policy.Rules) > execpolicy.MaxRules {
		return PermissionPolicyRecord{}, invalidIdentity("permission policy", "at most %d rules are allowed", execpolicy.MaxRules)
	}
	// The shared validator is the one rule language: mode/alias/pattern/
	// default-deny invariants and the tenant-scope guardian refusal. Executable
	// containment is the access layer's job at write time; accept the path as
	// stored here.
	normalized, err := execpolicy.NormalizeAndValidate(record.Policy, execpolicy.ValidateOptions{
		SubjectKind:     record.SubjectKind,
		AllowPatterns:   true,
		RequireToken:    true,
		AllowExecutable: true,
		CheckExecutable: func(_ int, path string) (string, error) { return path, nil },
	})
	if err != nil {
		return PermissionPolicyRecord{}, fmt.Errorf("permission policy: %w", err)
	}
	record.Policy = normalized
	return record, nil
}

// permissionPolicyColumns is the one column list every read shares; JSON and
// uuid columns are cast to text on PostgreSQL, times to integer microseconds.
func (s *Store) permissionPolicyColumns() string {
	return s.projectTextID("policy_id") + `, subject_kind, subject_id, kind, ` +
		s.permissionPolicyJSON("policy") + `, revision, ` +
		s.projectTextID("created_by") + `, ` + s.projectTextID("updated_by") + `, updated_reason, ` +
		s.projectTime("created_at") + `, ` + s.projectTime("updated_at")
}

// projectNowExpr is the dialect current-time expression for a timestamp
// column: now() on PostgreSQL, integer microseconds on SQLite.
func (s *Store) projectNowExpr() string {
	if s.sqlite != nil {
		return "CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)"
	}
	return "now()"
}

// projectJSONArgCast appends the jsonb cast PostgreSQL needs for a JSON
// parameter; SQLite stores TEXT verbatim.
func (s *Store) projectJSONArgCast() string {
	if s.sqlite != nil {
		return ""
	}
	return "::jsonb"
}

// permissionPolicyJSON reads a jsonb column as text on PostgreSQL; SQLite
// returns the TEXT column verbatim.
func (s *Store) permissionPolicyJSON(column string) string {
	if s.sqlite != nil {
		return column
	}
	return column + "::text"
}

// scanPermissionPolicy reads one permission_policies row from the shared
// column list.
func scanPermissionPolicy(scanner interface{ Scan(...any) error }, tenantID uuid.UUID) (PermissionPolicyRecord, error) {
	var (
		record                     PermissionPolicyRecord
		policyID, createdBy, updBy string
		rawPolicy                  string
		created, updated           sql.NullInt64
	)
	if err := scanner.Scan(&policyID, &record.SubjectKind, &record.SubjectID, &record.Kind,
		&rawPolicy, &record.Revision, &createdBy, &updBy, &record.UpdatedReason, &created, &updated); err != nil {
		return PermissionPolicyRecord{}, err
	}
	record.TenantID = tenantID
	parsedID, err := uuid.Parse(policyID)
	if err != nil {
		return PermissionPolicyRecord{}, fmt.Errorf("store: parse permission policy id: %w", err)
	}
	record.ID = parsedID
	if createdBy != "" {
		if parsed, err := uuid.Parse(createdBy); err != nil {
			return PermissionPolicyRecord{}, fmt.Errorf("store: parse permission policy created_by: %w", err)
		} else {
			record.CreatedBy = parsed
		}
	}
	if updBy != "" {
		if parsed, err := uuid.Parse(updBy); err != nil {
			return PermissionPolicyRecord{}, fmt.Errorf("store: parse permission policy updated_by: %w", err)
		} else {
			record.UpdatedBy = parsed
		}
	}
	if created.Valid {
		record.CreatedAt = time.UnixMicro(created.Int64).UTC()
	}
	if updated.Valid {
		record.UpdatedAt = time.UnixMicro(updated.Int64).UTC()
	}
	if err := json.Unmarshal([]byte(rawPolicy), &record.Policy); err != nil {
		// A stored policy document that no longer decodes is a corrupt row: fail
		// closed rather than silently evaluating the all-open default.
		return PermissionPolicyRecord{}, fmt.Errorf("store: decode permission policy %s: %w", policyID, err)
	}
	return record, nil
}

// policyJSON encodes the policy document canonically (compact JSON).
func policyJSON(policy execpolicy.Policy) (string, error) {
	raw, err := json.Marshal(policy)
	if err != nil {
		return "", fmt.Errorf("store: encode permission policy: %w", err)
	}
	return string(raw), nil
}

// lookupPermissionPolicyByID reads one row inside an existing scope.
func (s *Store) lookupPermissionPolicyByID(ctx context.Context, db projectDB, tenantID, policyID uuid.UUID) (PermissionPolicyRecord, error) {
	record, err := scanPermissionPolicy(db.QueryRow(ctx, s.projectQuery(
		`SELECT `+s.permissionPolicyColumns()+`
		   FROM permission_policies WHERE tenant_id = ? AND policy_id = ?`),
		s.projectIDArg(tenantID), s.projectIDArg(policyID)), tenantID)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return PermissionPolicyRecord{}, fmt.Errorf("lookup permission policy: %w", ErrPermissionPolicyNotFound)
	}
	if err != nil {
		return PermissionPolicyRecord{}, fmt.Errorf("lookup permission policy: %w", err)
	}
	return record, nil
}

// lookupPermissionPolicyBySubject reads the row for one (subject, kind) scope.
func (s *Store) lookupPermissionPolicyBySubject(ctx context.Context, db projectDB, tenantID uuid.UUID, kind, subjectKind, subjectID string) (PermissionPolicyRecord, error) {
	record, err := scanPermissionPolicy(db.QueryRow(ctx, s.projectQuery(
		`SELECT `+s.permissionPolicyColumns()+`
		   FROM permission_policies
		  WHERE tenant_id = ? AND subject_kind = ? AND subject_id = ? AND kind = ?`),
		s.projectIDArg(tenantID), subjectKind, subjectID, kind), tenantID)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return PermissionPolicyRecord{}, fmt.Errorf("lookup permission policy: %w", ErrPermissionPolicyNotFound)
	}
	if err != nil {
		return PermissionPolicyRecord{}, fmt.Errorf("lookup permission policy: %w", err)
	}
	return record, nil
}

// insertPermissionPolicyAudit appends the `permission_policy.write` audit row
// in the same tenant transaction as the policy write. The detail carries the
// action, subject, before/after revision and reason; the actor lands in
// actor_account_id.
func (s *Store) insertPermissionPolicyAudit(ctx context.Context, db projectDB, record PermissionPolicyRecord, actor uuid.UUID, action string, beforeRevision int64, reason string) error {
	detail := map[string]any{
		"action":          action,
		"policy_id":       record.ID.String(),
		"kind":            record.Kind,
		"subject_kind":    record.SubjectKind,
		"subject_id":      record.SubjectID,
		"before_revision": beforeRevision,
		"after_revision":  record.Revision,
	}
	if reason != "" {
		detail["reason"] = reason
	}
	if actor != uuid.Nil {
		detail["actor_account_id"] = actor.String()
	}
	if record.ConsentDecisionID != uuid.Nil {
		detail["consent_decision_id"] = record.ConsentDecisionID.String()
	}
	if approvedBy := strings.TrimSpace(record.ApprovedBy); approvedBy != "" {
		detail["approved_by"] = approvedBy
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode permission policy audit: %w", err)
	}
	var actorArg any
	if actor != uuid.Nil {
		actorArg = s.projectIDArg(actor)
	}
	if _, err := db.Exec(ctx, s.projectQuery(
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES (?, NULL, ?, ?, ?, ?`+s.projectJSONArgCast()+`)`),
		s.projectIDArg(record.TenantID), actorArg, AuthEventPermissionPolicyWrite, AuthResultOK, string(raw)); err != nil {
		return identityWriteError("append permission policy audit", err)
	}
	return nil
}

// CreatePermissionPolicy inserts a new policy row at revision 1 and audits the
// create. A duplicate (tenant, subject, kind) is ErrPermissionPolicyExists.
func (s *Store) CreatePermissionPolicy(ctx context.Context, record PermissionPolicyRecord) (PermissionPolicyRecord, error) {
	record, err := normalizePermissionPolicyRecord(record)
	if err != nil {
		return PermissionPolicyRecord{}, err
	}
	policyText, err := policyJSON(record.Policy)
	if err != nil {
		return PermissionPolicyRecord{}, err
	}
	createdBy := record.CreatedBy
	updatedBy := record.UpdatedBy
	if updatedBy == uuid.Nil {
		updatedBy = createdBy
	}
	if createdBy == uuid.Nil {
		createdBy = updatedBy
	}
	var stored PermissionPolicyRecord
	err = s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		if _, err := s.lookupPermissionPolicyBySubject(ctx, db, record.TenantID, record.Kind, record.SubjectKind, record.SubjectID); err == nil {
			return ErrPermissionPolicyExists
		} else if !errors.Is(err, ErrPermissionPolicyNotFound) {
			return err
		}
		var insertErr error
		_, insertErr = db.Exec(ctx, s.projectQuery(
			`INSERT INTO permission_policies
			    (tenant_id, policy_id, subject_kind, subject_id, kind, policy,
			     revision, created_by, updated_by, updated_reason)
			 VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`),
			s.projectIDArg(record.TenantID), s.projectIDArg(record.ID),
			record.SubjectKind, record.SubjectID, record.Kind, policyText,
			s.projectIDArg(createdBy), s.projectIDArg(updatedBy), record.UpdatedReason)
		if insertErr != nil {
			if errors.Is(insertErr, ErrConflict) {
				return ErrPermissionPolicyExists
			}
			return identityWriteError("create permission policy", insertErr)
		}
		inserted, insertErr := s.lookupPermissionPolicyByID(ctx, db, record.TenantID, record.ID)
		if insertErr != nil {
			return insertErr
		}
		if insertErr := s.insertPermissionPolicyAudit(ctx, db, inserted, createdBy, "create", 0, record.UpdatedReason); insertErr != nil {
			return insertErr
		}
		stored = inserted
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return PermissionPolicyRecord{}, ErrPermissionPolicyExists
		}
		return PermissionPolicyRecord{}, err
	}
	return stored, nil
}

// UpsertPermissionPolicy inserts by (tenant, subject, kind) or updates the
// existing row, bumping its revision and audit on update. It returns the stored
// row and whether it was created.
func (s *Store) UpsertPermissionPolicy(ctx context.Context, record PermissionPolicyRecord) (PermissionPolicyRecord, bool, error) {
	return s.upsertPermissionPolicy(ctx, record, nil)
}

// UpsertPermissionPolicyCAS is UpsertPermissionPolicy with an expected-revision
// compare-and-swap: expectedRevision 0 means the subject must have no row yet
// (create); a positive value must equal the stored row's current revision. A
// mismatch is ErrPermissionPolicyRevisionConflict (wrapping ErrConflict), so
// two concurrent replays of an approved loosening cannot both apply.
func (s *Store) UpsertPermissionPolicyCAS(ctx context.Context, record PermissionPolicyRecord, expectedRevision int64) (PermissionPolicyRecord, bool, error) {
	if expectedRevision < 0 {
		return PermissionPolicyRecord{}, false, invalidIdentity("upsert permission policy", "expected revision must be non-negative")
	}
	return s.upsertPermissionPolicy(ctx, record, &expectedRevision)
}

func (s *Store) upsertPermissionPolicy(ctx context.Context, record PermissionPolicyRecord, expectedRevision *int64) (PermissionPolicyRecord, bool, error) {
	record, err := normalizePermissionPolicyRecord(record)
	if err != nil {
		return PermissionPolicyRecord{}, false, err
	}
	policyText, err := policyJSON(record.Policy)
	if err != nil {
		return PermissionPolicyRecord{}, false, err
	}
	actor := record.UpdatedBy
	createdBy := record.CreatedBy
	if actor == uuid.Nil {
		actor = createdBy
	}
	if createdBy == uuid.Nil {
		createdBy = actor
	}
	var (
		stored  PermissionPolicyRecord
		created bool
	)
	err = s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		existing, lookupErr := s.lookupPermissionPolicyBySubject(ctx, db, record.TenantID, record.Kind, record.SubjectKind, record.SubjectID)
		switch {
		case lookupErr == nil:
			if expectedRevision != nil {
				if *expectedRevision == 0 {
					return ErrPermissionPolicyExists
				}
				if existing.Revision != *expectedRevision {
					return ErrPermissionPolicyRevisionConflict
				}
			}
			updateQuery := `UPDATE permission_policies
				    SET policy = ?, updated_by = ?, updated_reason = ?,
				        revision = revision + 1, updated_at = ` + s.projectNowExpr() + `
				  WHERE tenant_id = ? AND policy_id = ?`
			updateArgs := []any{policyText, s.projectIDArg(actor), record.UpdatedReason,
				s.projectIDArg(record.TenantID), s.projectIDArg(existing.ID)}
			if expectedRevision != nil {
				updateQuery += ` AND revision = ?`
				updateArgs = append(updateArgs, existing.Revision)
			}
			tag, err := db.Exec(ctx, s.projectQuery(updateQuery), updateArgs...)
			if err != nil {
				return identityWriteError("update permission policy", err)
			}
			if tag.RowsAffected() == 0 {
				return ErrPermissionPolicyRevisionConflict
			}
			updated, err := s.lookupPermissionPolicyByID(ctx, db, record.TenantID, existing.ID)
			if err != nil {
				return err
			}
			updated.ConsentDecisionID = record.ConsentDecisionID
			updated.ApprovedBy = record.ApprovedBy
			if err := s.insertPermissionPolicyAudit(ctx, db, updated, actor, "update", existing.Revision, record.UpdatedReason); err != nil {
				return err
			}
			stored = updated
			return nil
		case !errors.Is(lookupErr, ErrPermissionPolicyNotFound):
			return lookupErr
		}
		if expectedRevision != nil && *expectedRevision != 0 {
			return ErrPermissionPolicyRevisionConflict
		}
		_, insertErr := db.Exec(ctx, s.projectQuery(
			`INSERT INTO permission_policies
			    (tenant_id, policy_id, subject_kind, subject_id, kind, policy,
			     revision, created_by, updated_by, updated_reason)
			 VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`),
			s.projectIDArg(record.TenantID), s.projectIDArg(record.ID),
			record.SubjectKind, record.SubjectID, record.Kind, policyText,
			s.projectIDArg(createdBy), s.projectIDArg(actor), record.UpdatedReason)
		if insertErr != nil {
			if errors.Is(insertErr, ErrConflict) {
				return ErrPermissionPolicyExists
			}
			return identityWriteError("create permission policy", insertErr)
		}
		inserted, err := s.lookupPermissionPolicyByID(ctx, db, record.TenantID, record.ID)
		if err != nil {
			return err
		}
		inserted.ConsentDecisionID = record.ConsentDecisionID
		inserted.ApprovedBy = record.ApprovedBy
		if err := s.insertPermissionPolicyAudit(ctx, db, inserted, actor, "create", 0, record.UpdatedReason); err != nil {
			return err
		}
		stored = inserted
		created = true
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrPermissionPolicyRevisionConflict) {
			return PermissionPolicyRecord{}, false, ErrPermissionPolicyRevisionConflict
		}
		if errors.Is(err, ErrConflict) {
			return PermissionPolicyRecord{}, false, ErrPermissionPolicyExists
		}
		return PermissionPolicyRecord{}, false, err
	}
	return stored, created, nil
}

// UpdatePermissionPolicy replaces the policy document of one row by id,
// incrementing the revision and recording the audit row (actor, before/after
// revision, reason). A missing or foreign-tenant id is
// ErrPermissionPolicyNotFound.
func (s *Store) UpdatePermissionPolicy(ctx context.Context, tenantID, policyID uuid.UUID,
	policy execpolicy.Policy, actor uuid.UUID, reason string) (PermissionPolicyRecord, error) {
	if tenantID == uuid.Nil || policyID == uuid.Nil {
		return PermissionPolicyRecord{}, invalidIdentity("update permission policy", "tenant and policy ids are required")
	}
	reason = strings.TrimSpace(reason)
	// Validate the document shape independent of the stored subject: the real
	// subject comes from the existing row below.
	normalized, err := normalizePolicyDocument(policy)
	if err != nil {
		return PermissionPolicyRecord{}, err
	}
	policyText, err := policyJSON(normalized)
	if err != nil {
		return PermissionPolicyRecord{}, err
	}
	var stored PermissionPolicyRecord
	err = s.projectWrite(ctx, tenantID, func(db projectDB) error {
		existing, lookupErr := s.lookupPermissionPolicyByID(ctx, db, tenantID, policyID)
		if lookupErr != nil {
			if errors.Is(lookupErr, ErrPermissionPolicyNotFound) {
				return ErrPermissionPolicyNotFound
			}
			return lookupErr
		}
		// Re-check the tenant-scope guardian rule with the row's real subject.
		if err := validatePolicyForSubject(normalized, existing.SubjectKind); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, s.projectQuery(
			`UPDATE permission_policies
			    SET policy = ?, updated_by = ?, updated_reason = ?,
			        revision = revision + 1, updated_at = `+s.projectNowExpr()+`
			  WHERE tenant_id = ? AND policy_id = ?`),
			policyText, s.projectIDArg(actor), reason,
			s.projectIDArg(tenantID), s.projectIDArg(policyID)); err != nil {
			return identityWriteError("update permission policy", err)
		}
		updated, err := s.lookupPermissionPolicyByID(ctx, db, tenantID, policyID)
		if err != nil {
			return err
		}
		if err := s.insertPermissionPolicyAudit(ctx, db, updated, actor, "update", existing.Revision, reason); err != nil {
			return err
		}
		stored = updated
		return nil
	})
	if err != nil {
		return PermissionPolicyRecord{}, err
	}
	return stored, nil
}

// DeletePermissionPolicy removes one policy row by id and audits the delete
// (before/after revision, actor, reason). A missing or foreign-tenant id is
// ErrPermissionPolicyNotFound.
func (s *Store) DeletePermissionPolicy(ctx context.Context, tenantID, policyID uuid.UUID, actor uuid.UUID, reason string) error {
	return s.DeletePermissionPolicyApproved(ctx, tenantID, policyID, actor, reason, uuid.Nil, "")
}

// DeletePermissionPolicyApproved is DeletePermissionPolicy with the operator
// consent attribution of an approved loosening delete (change
// keel-bash-host-exec, #621; S3). consentDecisionID and approvedBy are recorded
// in the permission_policy.write audit row; zero values keep the plain delete.
func (s *Store) DeletePermissionPolicyApproved(ctx context.Context, tenantID, policyID uuid.UUID, actor uuid.UUID, reason string, consentDecisionID uuid.UUID, approvedBy string) error {
	return s.DeletePermissionPolicyApprovedIfRevision(ctx, tenantID, policyID, 0, actor, reason, consentDecisionID, approvedBy)
}

// DeletePermissionPolicyApprovedIfRevision deletes with an optional
// compare-and-swap on the stored revision (expectedRevision 0 skips the check;
// a positive value must match the row's current revision or the delete is
// ErrPermissionPolicyRevisionConflict). It keeps the approved consent
// attribution in the audit row like DeletePermissionPolicyApproved.
func (s *Store) DeletePermissionPolicyApprovedIfRevision(ctx context.Context, tenantID, policyID uuid.UUID, expectedRevision int64, actor uuid.UUID, reason string, consentDecisionID uuid.UUID, approvedBy string) error {
	if tenantID == uuid.Nil || policyID == uuid.Nil {
		return invalidIdentity("delete permission policy", "tenant and policy ids are required")
	}
	reason = strings.TrimSpace(reason)
	approvedBy = strings.TrimSpace(approvedBy)
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		existing, err := s.lookupPermissionPolicyByID(ctx, db, tenantID, policyID)
		if err != nil {
			if errors.Is(err, ErrPermissionPolicyNotFound) {
				return ErrPermissionPolicyNotFound
			}
			return err
		}
		if expectedRevision > 0 && existing.Revision != expectedRevision {
			return ErrPermissionPolicyRevisionConflict
		}
		deleteQuery := `DELETE FROM permission_policies WHERE tenant_id = ? AND policy_id = ?`
		deleteArgs := []any{s.projectIDArg(tenantID), s.projectIDArg(policyID)}
		if expectedRevision > 0 {
			deleteQuery += ` AND revision = ?`
			deleteArgs = append(deleteArgs, existing.Revision)
		}
		tag, err := db.Exec(ctx, s.projectQuery(deleteQuery), deleteArgs...)
		if err != nil {
			return identityWriteError("delete permission policy", err)
		}
		affected := tag.RowsAffected()
		if affected == 0 {
			if expectedRevision > 0 {
				return ErrPermissionPolicyRevisionConflict
			}
			return ErrPermissionPolicyNotFound
		}
		// after_revision 0 marks the removal; before_revision is the deleted row.
		removed := existing
		removed.Revision = 0
		removed.UpdatedReason = reason
		removed.ConsentDecisionID = consentDecisionID
		removed.ApprovedBy = approvedBy
		return s.insertPermissionPolicyAudit(ctx, db, removed, actor, "delete", existing.Revision, reason)
	})
}

// GetPermissionPolicy returns one subject scope's policy row; found=false with
// a nil error means the scope has no policy (deployment default applies).
func (s *Store) GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind, subjectKind, subjectID string) (PermissionPolicyRecord, bool, error) {
	kind = strings.TrimSpace(kind)
	subjectKind = strings.TrimSpace(subjectKind)
	subjectID = strings.TrimSpace(subjectID)
	if tenantID == uuid.Nil {
		return PermissionPolicyRecord{}, false, invalidIdentity("get permission policy", "tenant id is required")
	}
	if !ValidPermissionPolicyKind(kind) || !ValidPermissionPolicySubjectKind(subjectKind) || subjectID == "" {
		return PermissionPolicyRecord{}, false, invalidIdentity("get permission policy", "kind, subject kind and subject id are required")
	}
	if subjectKind != PermissionPolicySubjectBot {
		if parsed, err := uuid.Parse(subjectID); err != nil {
			return PermissionPolicyRecord{}, false, invalidIdentity("get permission policy", "subject id %q is not a uuid", subjectID)
		} else {
			subjectID = parsed.String()
		}
	}
	var (
		record PermissionPolicyRecord
		found  bool
	)
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		scanned, err := s.lookupPermissionPolicyBySubject(ctx, db, tenantID, kind, subjectKind, subjectID)
		if errors.Is(err, ErrPermissionPolicyNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		record = scanned
		found = true
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return PermissionPolicyRecord{}, false, nil
	}
	if err != nil {
		return PermissionPolicyRecord{}, false, err
	}
	return record, found, nil
}

// GetPermissionPolicyByID returns one policy row by id. A missing or
// foreign-tenant id is ErrPermissionPolicyNotFound (which wraps ErrNotFound).
func (s *Store) GetPermissionPolicyByID(ctx context.Context, tenantID, policyID uuid.UUID) (PermissionPolicyRecord, error) {
	if tenantID == uuid.Nil || policyID == uuid.Nil {
		return PermissionPolicyRecord{}, invalidIdentity("get permission policy", "tenant and policy ids are required")
	}
	var record PermissionPolicyRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		scanned, err := s.lookupPermissionPolicyByID(ctx, db, tenantID, policyID)
		if err != nil {
			if errors.Is(err, ErrPermissionPolicyNotFound) {
				return ErrPermissionPolicyNotFound
			}
			return err
		}
		record = scanned
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNotFound) {
			return PermissionPolicyRecord{}, ErrPermissionPolicyNotFound
		}
		return PermissionPolicyRecord{}, err
	}
	return record, nil
}

// ListPermissionPolicies returns a bounded list of a tenant's policy rows,
// optionally narrowed by kind/subject. Order is subject kind, subject id, kind,
// policy id so the listing is deterministic.
func (s *Store) ListPermissionPolicies(ctx context.Context, tenantID uuid.UUID, filter PermissionPolicyFilter, limit int) ([]PermissionPolicyRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list permission policies", "tenant id is required")
	}
	bounded := identityListLimit(limit)
	query := `SELECT ` + s.permissionPolicyColumns() + `
		   FROM permission_policies WHERE tenant_id = ?`
	args := []any{s.projectIDArg(tenantID)}
	if kind := strings.TrimSpace(filter.Kind); kind != "" {
		if !ValidPermissionPolicyKind(kind) {
			return nil, invalidIdentity("list permission policies", "unknown policy kind %q", kind)
		}
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	if subjectKind := strings.TrimSpace(filter.SubjectKind); subjectKind != "" {
		if !ValidPermissionPolicySubjectKind(subjectKind) {
			return nil, invalidIdentity("list permission policies", "unknown subject kind %q", subjectKind)
		}
		query += ` AND subject_kind = ?`
		args = append(args, subjectKind)
	}
	if subjectID := strings.TrimSpace(filter.SubjectID); subjectID != "" {
		if filter.SubjectKind != PermissionPolicySubjectBot {
			if parsed, err := uuid.Parse(subjectID); err == nil {
				subjectID = parsed.String()
			}
		}
		query += ` AND subject_id = ?`
		args = append(args, subjectID)
	}
	query += ` ORDER BY subject_kind, subject_id, kind, policy_id LIMIT ?`
	args = append(args, bounded)
	var out []PermissionPolicyRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(query), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionPolicyRecord, 0, 8)
		for rows.Next() {
			record, err := scanPermissionPolicy(rows, tenantID)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return []PermissionPolicyRecord{}, nil
	}
	if err != nil {
		return nil, identityWriteError("list permission policies", err)
	}
	return out, nil
}

// normalizePolicyDocument validates a policy document without a subject
// (kind/grammar checks only); the caller supplies the subject constraints.
// The shared validator runs with the strict tenant subject so the tenant
// guardian refusal is never lost on this path; validatePolicyForSubject
// re-checks the real subject's constraint below.
func normalizePolicyDocument(policy execpolicy.Policy) (execpolicy.Policy, error) {
	if policy.Default != execpolicy.ModeAllow && policy.Default != execpolicy.ModeDeny {
		return execpolicy.Policy{}, invalidIdentity("permission policy", "default must be allow or deny, got %q", policy.Default)
	}
	if len(policy.Rules) > execpolicy.MaxRules {
		return execpolicy.Policy{}, invalidIdentity("permission policy", "at most %d rules are allowed", execpolicy.MaxRules)
	}
	normalized, err := execpolicy.NormalizeAndValidate(policy, execpolicy.ValidateOptions{
		AllowPatterns:   true,
		RequireToken:    true,
		AllowExecutable: true,
		CheckExecutable: func(_ int, path string) (string, error) { return path, nil },
	})
	if err != nil {
		return execpolicy.Policy{}, fmt.Errorf("permission policy: %w", err)
	}
	return normalized, nil
}

// validatePolicyForSubject re-applies the subject-specific constraint (the
// tenant-scope guardian refusal) to a normalized document.
func validatePolicyForSubject(policy execpolicy.Policy, subjectKind string) error {
	if subjectKind != PermissionPolicySubjectTenant {
		return nil
	}
	for _, rule := range policy.Rules {
		if rule.Mode == execpolicy.ModeGuardian {
			return &execpolicy.ValidationError{
				Code:    execpolicy.TenantGuardian,
				Index:   -1,
				Detail:  "a tenant-scope policy cannot declare a guardian rule",
				Subject: rule.Name,
			}
		}
	}
	return nil
}
