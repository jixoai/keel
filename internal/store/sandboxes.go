package store

// Sandbox rows and the three association tables (change keel-work-ia, slice C;
// B.4 project grants).
//
// A Sandbox is pure configuration bound to exactly one Device. The Device is
// its own root Sandbox (`device://<device-id>`, empty parent_address); every
// other Sandbox is `sandbox://<device-id>/<name>` and its parent_address names
// another Sandbox on the same Device. The parent chain is validated inside the
// write transaction: it must be acyclic and terminate at that Device's root.
// SQL cannot express that walk as a CHECK, so the store is the guard; the
// partial unique index makes "one root per Device" a database fact as backstop.
//
// Deleting a grant is deliberately not deleting a Sandbox: project_sandboxes
// (and the Bot/Session tables) are independent authorization groups. Sandbox
// deletion is refused while children exist or a Session references it. Device
// removal is the first source → derived pair (issue #252): the default refuses
// when a child Sandbox or a Session selection would change, with a typed error
// that carries the exact list (see device_dependencies.go); force removes the
// device, every Sandbox on it and every association in one transaction, so a
// failure leaves no half-removed tree.
//
// The SQL reuses the projects.go dialect seam (projectQuery, projectIDArg,
// projectTime), so PostgreSQL and SQLite run one statement set.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

var (
	// ErrSandboxNotFound is a missing sandbox, including a foreign-tenant id.
	ErrSandboxNotFound = errors.New("store: sandbox not found")
	// ErrSandboxExists reports a duplicate sandbox address in this tenant.
	ErrSandboxExists = errors.New("store: a sandbox with this address already exists")
	// ErrSandboxParentNotFound reports a create whose parent address names no
	// sandbox in this tenant.
	ErrSandboxParentNotFound = errors.New("store: parent sandbox not found")
	// ErrSandboxParentCycle reports a parent chain that revisits a sandbox.
	ErrSandboxParentCycle = errors.New("store: sandbox parent chain contains a cycle")
	// ErrSandboxParentNotDevice reports a chain that is broken or does not end at
	// the Device root.
	ErrSandboxParentNotDevice = errors.New("store: sandbox parent chain does not reach the device root")
	// ErrSandboxDeviceMismatch reports a parent on a different Device. A Sandbox
	// belongs to exactly one Device, so a cross-device link is not a reparent
	// request; it is a contradiction of the row.
	ErrSandboxDeviceMismatch = errors.New("store: sandbox parent belongs to a different device")
	// ErrSandboxHasChildren reports a delete refused because child sandboxes
	// depend on the row.
	ErrSandboxHasChildren = errors.New("store: sandbox has child sandboxes")
	// ErrSandboxInUse reports a delete refused because a Session references the
	// sandbox.
	ErrSandboxInUse = errors.New("store: sandbox is in use by a session")
	// ErrSandboxDeviceRoot reports an operation that would detach or delete the
	// Device root Sandbox.
	ErrSandboxDeviceRoot = errors.New("store: the device root sandbox cannot be removed or re-parented")
	// ErrDeviceHasSandboxes reports a device removal refused because a child
	// sandbox exists or a Session uses one of its sandboxes.
	ErrDeviceHasSandboxes = errors.New("store: device has child sandboxes or a session using them")
	// ErrProjectSandboxNotFound reports a grant removal that matched no row.
	ErrProjectSandboxNotFound = errors.New("store: sandbox is not granted to the project")
)

// Sandbox access vocabulary. Access is read/write/delete; delete is never
// implicit, so an empty value means read,write.
const (
	SandboxAccessRead   = "read"
	SandboxAccessWrite  = "write"
	SandboxAccessDelete = "delete"

	sandboxAccessDefault = SandboxAccessRead + "," + SandboxAccessWrite
	// sandboxMaxDepth bounds the parent walk. A legitimate tree is shallow; a
	// chain this long means the stored rows are corrupt and the store must fail
	// closed rather than loop.
	sandboxMaxDepth = 64
)

// SandboxRecord is one sandboxes row. SandboxID is the product address:
// `device://<device-id>` for a root, `sandbox://<device-id>/<name>` otherwise.
type SandboxRecord struct {
	TenantID      uuid.UUID
	SandboxID     string
	DeviceID      string
	ParentAddress string
	OwnerBotID    string
	// Access is the sandbox's default grant, in canonical form.
	Access        string
	AllowPaths    []string
	DenyPaths     []string
	AllowCommands []string
	DenyCommands  []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ProjectSandboxRecord is one project_sandboxes grant joined with the sandbox
// row it authorizes. The grant is the access; the remaining fields describe the
// sandbox so a settings panel can render a row without a second query.
type ProjectSandboxRecord struct {
	TenantID      uuid.UUID
	ProjectID     uuid.UUID
	SandboxID     string
	Access        string
	DeviceID      string
	ParentAddress string
	OwnerBotID    string
	CreatedAt     time.Time
}

// SandboxCaller is the row-visibility fact of the caller asking for sandbox
// rows. It is not the authority decision: the route has already required
// sandbox.read. Manage is true only when the caller also holds sandbox.manage
// (and therefore administers the tenant's tree); BotID is the caller's Bot
// principal and is empty for a human or service account.
type SandboxCaller struct {
	Manage bool
	BotID  string
}

// SandboxListFilter narrows ListSandboxes. Device and parent are exact
// server-side filters; a truncated page therefore cannot hide matching rows.
type SandboxListFilter struct {
	DeviceID      string
	ParentAddress string
	Caller        SandboxCaller
}

// Sandbox grant kinds, as reported by ListSandboxGrants. They are the three
// independent authorization groups; a session selection carries no access of
// its own (its row is a selection, not a grant).
const (
	SandboxGrantProject = "project"
	SandboxGrantBot     = "bot"
	SandboxGrantSession = "session"
)

// SandboxGrantRow is one association row on a sandbox, without a join: the
// show projection names the grantee and its access.
type SandboxGrantRow struct {
	GranteeType string
	GranteeID   string
	Access      string
}

// NormalizeSandboxAccess canonicalizes read/write/delete. An empty value is the
// default read,write (delete is never implicit); an unknown token is invalid
// input rather than silently dropped, because a dropped "delete" would grant a
// weaker set than the caller asked for and a dropped typo would hide it.
func NormalizeSandboxAccess(access string) (string, error) {
	access = strings.TrimSpace(access)
	if access == "" {
		return sandboxAccessDefault, nil
	}
	seen := map[string]bool{}
	for _, raw := range strings.Split(access, ",") {
		token := strings.ToLower(strings.TrimSpace(raw))
		switch token {
		case SandboxAccessRead, SandboxAccessWrite, SandboxAccessDelete:
			seen[token] = true
		case "":
			// "read,,write" is a caller typo; refuse it instead of guessing.
			return "", invalidIdentity("sandbox access", "access contains an empty token")
		default:
			return "", invalidIdentity("sandbox access", "unknown access %q (want read, write, delete)", raw)
		}
	}
	ordered := make([]string, 0, 3)
	for _, token := range []string{SandboxAccessRead, SandboxAccessWrite, SandboxAccessDelete} {
		if seen[token] {
			ordered = append(ordered, token)
		}
	}
	if len(ordered) == 0 {
		return "", invalidIdentity("sandbox access", "access is empty")
	}
	return strings.Join(ordered, ","), nil
}

// sandboxRootAddress is the Device's root sandbox address.
func sandboxRootAddress(deviceID string) string { return "device://" + deviceID }

// sandboxChildPrefix is the address prefix of a Device's non-root sandboxes.
func sandboxChildPrefix(deviceID string) string { return "sandbox://" + deviceID + "/" }

func normalizeSandboxRecord(record SandboxRecord) (SandboxRecord, error) {
	record.SandboxID = strings.TrimSpace(record.SandboxID)
	record.DeviceID = strings.TrimSpace(record.DeviceID)
	record.ParentAddress = strings.TrimSpace(record.ParentAddress)
	record.OwnerBotID = strings.TrimSpace(record.OwnerBotID)
	if record.TenantID == uuid.Nil || record.SandboxID == "" || record.DeviceID == "" || record.OwnerBotID == "" {
		return SandboxRecord{}, invalidIdentity("sandbox", "tenant, sandbox id, device id and owner bot are required")
	}
	access, err := NormalizeSandboxAccess(record.Access)
	if err != nil {
		return SandboxRecord{}, err
	}
	record.Access = access
	for _, policy := range []struct {
		label string
		value *[]string
	}{
		{"allow paths", &record.AllowPaths},
		{"deny paths", &record.DenyPaths},
		{"allow commands", &record.AllowCommands},
		{"deny commands", &record.DenyCommands},
	} {
		normalized, err := normalizeSandboxPolicy(policy.label, *policy.value)
		if err != nil {
			return SandboxRecord{}, err
		}
		*policy.value = normalized
	}
	return record, nil
}

// normalizeSandboxPolicy trims and dedupes one policy list, preserving input
// order. An empty entry is caller input the store refuses rather than a rule
// that silently matches everything.
func normalizeSandboxPolicy(label string, values []string) ([]string, error) {
	if values == nil {
		return []string{}, nil
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return nil, invalidIdentity("sandbox", "%s contains an empty entry", label)
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out, nil
}

func encodeSandboxPolicy(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(values)
	if err != nil {
		// []string cannot fail to marshal; keep the column well-formed if it does.
		return "[]"
	}
	return string(raw)
}

func decodeSandboxPolicy(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("store: decode sandbox policy: %w", err)
	}
	if values == nil {
		values = []string{}
	}
	return values, nil
}

func (s *Store) sandboxColumns() string {
	return s.projectTextID("sandbox_id") + `, device_id, parent_address, owner_bot_id, access,
	       allow_paths, deny_paths, allow_commands, deny_commands,
	       ` + s.projectTime("created_at") + `, ` + s.projectTime("updated_at")
}

func scanSandbox(scanner storage.Row, tenantID uuid.UUID) (SandboxRecord, error) {
	var (
		record                            SandboxRecord
		id, device, parent, owner, access string
		allowPaths, denyPaths             string
		allowCommands, denyCommands       string
		created, updated                  sql.NullInt64
	)
	if err := scanner.Scan(&id, &device, &parent, &owner, &access,
		&allowPaths, &denyPaths, &allowCommands, &denyCommands, &created, &updated); err != nil {
		return SandboxRecord{}, err
	}
	record.TenantID = tenantID
	record.SandboxID = id
	record.DeviceID = device
	record.ParentAddress = parent
	record.OwnerBotID = owner
	record.Access = access
	var err error
	if record.AllowPaths, err = decodeSandboxPolicy(allowPaths); err != nil {
		return SandboxRecord{}, err
	}
	if record.DenyPaths, err = decodeSandboxPolicy(denyPaths); err != nil {
		return SandboxRecord{}, err
	}
	if record.AllowCommands, err = decodeSandboxPolicy(allowCommands); err != nil {
		return SandboxRecord{}, err
	}
	if record.DenyCommands, err = decodeSandboxPolicy(denyCommands); err != nil {
		return SandboxRecord{}, err
	}
	if created.Valid {
		record.CreatedAt = time.UnixMicro(created.Int64).UTC()
	}
	if updated.Valid {
		record.UpdatedAt = time.UnixMicro(updated.Int64).UTC()
	}
	return record, nil
}

// validateSandboxAddress keeps the address tied to the Device: a root must be
// exactly `device://<device-id>`, a child must live under
// `sandbox://<device-id>/`. Otherwise a row could claim one Device while its
// address names another, and the parent walk would be answering two questions.
func validateSandboxAddress(record SandboxRecord) error {
	if record.ParentAddress == "" {
		if record.SandboxID != sandboxRootAddress(record.DeviceID) {
			return invalidIdentity("create sandbox", "a root sandbox address must be device://%s", record.DeviceID)
		}
		return nil
	}
	prefix := sandboxChildPrefix(record.DeviceID)
	if !strings.HasPrefix(record.SandboxID, prefix) || strings.TrimPrefix(record.SandboxID, prefix) == "" {
		return invalidIdentity("create sandbox", "a child sandbox address must be %s<name>", prefix)
	}
	return nil
}

// lookupSandbox reads one sandbox row inside the caller's transaction.
func (s *Store) lookupSandbox(ctx context.Context, db projectDB, tenantID uuid.UUID, sandboxID string) (SandboxRecord, error) {
	record, err := scanSandbox(db.QueryRow(ctx, s.projectQuery(
		`SELECT `+s.sandboxColumns()+` FROM sandboxes WHERE tenant_id = ? AND sandbox_id = ?`),
		s.projectIDArg(tenantID), sandboxID), tenantID)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return SandboxRecord{}, ErrSandboxNotFound
	}
	if err != nil {
		return SandboxRecord{}, fmt.Errorf("store: get sandbox: %w", err)
	}
	return record, nil
}

// sandboxParentChain walks from parentAddress up to the Device root. forbidden
// is the sandbox being re-parented (empty on create): meeting it means the new
// parent is the sandbox itself or one of its descendants, i.e. a cycle. The
// walk rejects a parent on another Device, a broken chain (missing row) and a
// chain that ends at a non-root row.
func (s *Store) sandboxParentChain(ctx context.Context, db projectDB, tenantID uuid.UUID, deviceID, parentAddress, forbidden string) error {
	seen := make(map[string]bool, 8)
	current := parentAddress
	for depth := 0; depth < sandboxMaxDepth; depth++ {
		if current == "" {
			return ErrSandboxParentNotDevice
		}
		if current == forbidden || seen[current] {
			return ErrSandboxParentCycle
		}
		seen[current] = true
		var parent, device string
		err := db.QueryRow(ctx, s.projectQuery(
			`SELECT parent_address, device_id FROM sandboxes WHERE tenant_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), current).Scan(&parent, &device)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			if depth == 0 {
				return ErrSandboxParentNotFound
			}
			// A stored parent pointer that names no row is not a missing request;
			// it is a chain that no longer reaches the Device root.
			return ErrSandboxParentNotDevice
		}
		if err != nil {
			return fmt.Errorf("store: walk sandbox parent chain: %w", err)
		}
		if device != deviceID {
			return ErrSandboxDeviceMismatch
		}
		if parent == "" {
			if current != sandboxRootAddress(deviceID) {
				return ErrSandboxParentNotDevice
			}
			return nil
		}
		current = parent
	}
	return ErrSandboxParentNotDevice
}

// sandboxDeviceExists reports a missing device in this tenant.
func (s *Store) sandboxDeviceExists(ctx context.Context, db projectDB, tenantID uuid.UUID, deviceID string) error {
	var one int
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT 1 FROM devices WHERE tenant_id = ? AND device_id = ?`),
		s.projectIDArg(tenantID), deviceID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return ErrDeviceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: sandbox device exists: %w", err)
	}
	return nil
}

// sandboxOwnerExists reports an owner bot that does not exist in this tenant.
// PostgreSQL locks the Bot row FOR SHARE so a concurrent DeleteBot (which takes
// FOR UPDATE) either sees the new Sandbox or makes this writer fail after the
// delete commits; SQLite's tenant write transaction is already exclusive.
func (s *Store) sandboxOwnerExists(ctx context.Context, db projectDB, tenantID uuid.UUID, botID string) error {
	lock := ""
	if s.sqlite == nil {
		lock = " FOR SHARE"
	}
	var one int
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT 1 FROM bots WHERE tenant_id = ? AND bot_id = ?`+lock),
		s.projectIDArg(tenantID), botID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return invalidIdentity("create sandbox", "owner bot %s does not exist", botID)
	}
	if err != nil {
		return fmt.Errorf("store: sandbox owner exists: %w", err)
	}
	return nil
}

// insertDeviceRootSandbox writes the root Sandbox for a device inside the
// device's admission transaction. A root has no parent to walk, so the checks a
// general CreateSandbox performs reduce to the owner check: the device must not
// be admitted with a root naming a Bot that does not exist in this tenant. The
// partial unique index remains the backstop against a second root.
func (s *Store) insertDeviceRootSandbox(ctx context.Context, db projectDB, tenantID uuid.UUID, deviceID, ownerBotID string) error {
	if err := s.sandboxOwnerExists(ctx, db, tenantID, ownerBotID); err != nil {
		return err
	}
	_, err := db.Exec(ctx, s.projectQuery(`
		INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, parent_address, owner_bot_id,
		                       access, allow_paths, deny_paths, allow_commands, deny_commands)
		VALUES (?, ?, ?, '', ?, ?, '[]', '[]', '[]', '[]')`),
		s.projectIDArg(tenantID), sandboxRootAddress(deviceID), deviceID,
		ownerBotID, sandboxAccessDefault)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return fmt.Errorf("create device root sandbox: %w", ErrSandboxExists)
		}
		return identityWriteError("create device root sandbox", err)
	}
	return nil
}

// CreateSandbox inserts one sandbox after validating its Device binding and its
// parent chain in the same transaction. Creating a second root for a Device is
// ErrSandboxExists, not a raw unique-index violation.
func (s *Store) CreateSandbox(ctx context.Context, record SandboxRecord) (SandboxRecord, error) {
	record, err := normalizeSandboxRecord(record)
	if err != nil {
		return SandboxRecord{}, err
	}
	if err := validateSandboxAddress(record); err != nil {
		return SandboxRecord{}, err
	}
	err = s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		if err := s.sandboxDeviceExists(ctx, db, record.TenantID, record.DeviceID); err != nil {
			return err
		}
		var existing int
		dupErr := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM sandboxes WHERE tenant_id = ? AND sandbox_id = ?`),
			s.projectIDArg(record.TenantID), record.SandboxID).Scan(&existing)
		if dupErr == nil {
			return ErrSandboxExists
		}
		if !errors.Is(dupErr, sql.ErrNoRows) && !errors.Is(dupErr, ErrNotFound) {
			return dupErr
		}
		if err := s.sandboxOwnerExists(ctx, db, record.TenantID, record.OwnerBotID); err != nil {
			return err
		}
		if record.ParentAddress != "" {
			if err := s.sandboxParentChain(ctx, db, record.TenantID, record.DeviceID, record.ParentAddress, record.SandboxID); err != nil {
				return err
			}
		}
		if _, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, parent_address, owner_bot_id,
			                       access, allow_paths, deny_paths, allow_commands, deny_commands)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			s.projectIDArg(record.TenantID), record.SandboxID, record.DeviceID, record.ParentAddress,
			record.OwnerBotID, record.Access,
			encodeSandboxPolicy(record.AllowPaths), encodeSandboxPolicy(record.DenyPaths),
			encodeSandboxPolicy(record.AllowCommands), encodeSandboxPolicy(record.DenyCommands)); err != nil {
			// The pre-check answers a duplicate; this is the concurrent-writer
			// backstop, so it keeps the product error instead of a raw SQLSTATE.
			if errors.Is(err, ErrConflict) {
				return fmt.Errorf("create sandbox: %w", ErrSandboxExists)
			}
			return identityWriteError("create sandbox", err)
		}
		return nil
	})
	if err != nil {
		return SandboxRecord{}, err
	}
	return s.GetSandbox(ctx, record.TenantID, record.SandboxID)
}

// GetSandbox reads one sandbox by address.
func (s *Store) GetSandbox(ctx context.Context, tenantID uuid.UUID, sandboxID string) (SandboxRecord, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || sandboxID == "" {
		return SandboxRecord{}, invalidIdentity("get sandbox", "tenant and sandbox id are required")
	}
	var record SandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		var queryErr error
		record, queryErr = s.lookupSandbox(ctx, db, tenantID, sandboxID)
		return queryErr
	})
	if err != nil {
		return SandboxRecord{}, err
	}
	return record, nil
}

// ListSandboxes lists the sandboxes the caller can see, optionally narrowed to
// one device and/or one exact parent. Order is the tree order a management
// panel renders: device, parent, address.
//
// Row visibility is part of this query, never a post-read filter: a truncated
// page of a tenant-wide list must not reveal a foreign row that a caller-side
// filter would have dropped. See sandboxVisibilityWhere.
func (s *Store) ListSandboxes(ctx context.Context, tenantID uuid.UUID, filter SandboxListFilter, limit int) ([]SandboxRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	filter.DeviceID = strings.TrimSpace(filter.DeviceID)
	filter.ParentAddress = strings.TrimSpace(filter.ParentAddress)
	var records []SandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		query := `SELECT ` + s.sandboxColumns() + ` FROM sandboxes WHERE tenant_id = ?`
		args := []any{s.projectIDArg(tenantID)}
		if filter.DeviceID != "" {
			query += ` AND device_id = ?`
			args = append(args, filter.DeviceID)
		}
		if filter.ParentAddress != "" {
			query += ` AND parent_address = ?`
			args = append(args, filter.ParentAddress)
		}
		visibility, visibilityArgs := s.sandboxVisibilityWhere(tenantID, filter.Caller)
		query += visibility
		args = append(args, visibilityArgs...)
		query += ` ORDER BY device_id ASC, parent_address ASC, sandbox_id ASC LIMIT ?`
		args = append(args, limit)
		rows, err := db.Query(ctx, s.projectQuery(query), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			record, scanErr := scanSandbox(rows, tenantID)
			if scanErr != nil {
				return scanErr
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

// sandboxVisibilityWhere is the one row-visibility predicate. It mirrors the
// design's five dimensions: a sandbox.manage holder administers every row in
// the tenant; otherwise a row is visible through its owner Bot, a direct Bot
// grant, a project grant of a project the Bot belongs to, or a session
// selection of a session the Bot owns.
//
// It fails closed: an account without sandbox.manage and without a Bot
// principal matches no row (`1 = 0`), rather than degrading to a tenant-wide
// list. The caller still receives 200 with an empty page.
func (s *Store) sandboxVisibilityWhere(tenantID uuid.UUID, caller SandboxCaller) (string, []any) {
	if caller.Manage {
		return "", nil
	}
	botID := strings.TrimSpace(caller.BotID)
	if botID == "" {
		return " AND 1 = 0", nil
	}
	tenantArg := s.projectIDArg(tenantID)
	return ` AND (
		owner_bot_id = ?
		OR sandbox_id IN (
			SELECT sandbox_id FROM bot_sandboxes
			 WHERE tenant_id = ? AND bot_id = ?)
		OR sandbox_id IN (
			SELECT ps.sandbox_id
			  FROM project_sandboxes ps
			  JOIN project_members pm
			    ON pm.tenant_id = ps.tenant_id AND pm.project_id = ps.project_id
			 WHERE ps.tenant_id = ? AND pm.bot_id = ?)
		OR sandbox_id IN (
			SELECT ss.sandbox_id
			  FROM session_sandboxes ss
			  JOIN sessions se
			    ON se.tenant_id = ss.tenant_id AND se.session_id = ss.session_id
			 WHERE ss.tenant_id = ? AND se.bot_id = ?)
	)`, []any{
			botID,
			tenantArg, botID,
			tenantArg, botID,
			tenantArg, botID,
		}
}

// GetSandboxVisible reads one sandbox only if the caller may see it under the
// same predicate as ListSandboxes. An existing but invisible row and a missing
// row answer the same ErrSandboxNotFound, so show cannot confirm existence.
func (s *Store) GetSandboxVisible(ctx context.Context, tenantID uuid.UUID, sandboxID string, caller SandboxCaller) (SandboxRecord, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || sandboxID == "" {
		return SandboxRecord{}, invalidIdentity("get sandbox", "tenant and sandbox id are required")
	}
	var record SandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		visibility, visibilityArgs := s.sandboxVisibilityWhere(tenantID, caller)
		args := append([]any{s.projectIDArg(tenantID), sandboxID}, visibilityArgs...)
		row := db.QueryRow(ctx, s.projectQuery(
			`SELECT `+s.sandboxColumns()+` FROM sandboxes WHERE tenant_id = ? AND sandbox_id = ?`+visibility),
			args...)
		var queryErr error
		record, queryErr = scanSandbox(row, tenantID)
		if errors.Is(queryErr, sql.ErrNoRows) || errors.Is(queryErr, ErrNotFound) {
			return ErrSandboxNotFound
		}
		if queryErr != nil {
			return fmt.Errorf("store: get visible sandbox: %w", queryErr)
		}
		return nil
	})
	if err != nil {
		return SandboxRecord{}, err
	}
	return record, nil
}

// ListSandboxGrants lists every association on one sandbox: project grants,
// direct Bot grants and session selections. It is the show projection's grants
// section; it does not decide who may read the sandbox (GetSandboxVisible
// does), and it returns an empty slice for a missing address.
func (s *Store) ListSandboxGrants(ctx context.Context, tenantID uuid.UUID, sandboxID string) ([]SandboxGrantRow, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || sandboxID == "" {
		return nil, invalidIdentity("list sandbox grants", "tenant and sandbox id are required")
	}
	records := make([]SandboxGrantRow, 0, 4)
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT '`+SandboxGrantProject+`', `+s.projectTextID("project_id")+`, access
			  FROM project_sandboxes
			 WHERE tenant_id = ? AND sandbox_id = ?
			UNION ALL
			SELECT '`+SandboxGrantBot+`', bot_id, access
			  FROM bot_sandboxes
			 WHERE tenant_id = ? AND sandbox_id = ?
			UNION ALL
			SELECT '`+SandboxGrantSession+`', `+s.projectTextID("session_id")+`, ''
			  FROM session_sandboxes
			 WHERE tenant_id = ? AND sandbox_id = ?
			ORDER BY 1 ASC, 2 ASC`),
			s.projectIDArg(tenantID), sandboxID,
			s.projectIDArg(tenantID), sandboxID,
			s.projectIDArg(tenantID), sandboxID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record SandboxGrantRow
			if err := rows.Scan(&record.GranteeType, &record.GranteeID, &record.Access); err != nil {
				return err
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

// UpdateSandboxParent re-parents one non-root sandbox. The new parent must be
// on the same Device and its chain must reach the Device root without meeting
// the sandbox being moved (a cycle). The sandbox's address is its identity and
// does not change.
func (s *Store) UpdateSandboxParent(ctx context.Context, tenantID uuid.UUID, sandboxID, parentAddress string) error {
	sandboxID = strings.TrimSpace(sandboxID)
	parentAddress = strings.TrimSpace(parentAddress)
	if tenantID == uuid.Nil || sandboxID == "" {
		return invalidIdentity("update sandbox parent", "tenant and sandbox id are required")
	}
	if parentAddress == "" {
		return invalidIdentity("update sandbox parent", "a parent address is required; a child sandbox cannot become the device root")
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		current, err := s.lookupSandbox(ctx, db, tenantID, sandboxID)
		if err != nil {
			return err
		}
		if current.ParentAddress == "" {
			return ErrSandboxDeviceRoot
		}
		if err := s.sandboxParentChain(ctx, db, tenantID, current.DeviceID, parentAddress, sandboxID); err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(`
			UPDATE sandboxes SET parent_address = ?, updated_at = ?
			 WHERE tenant_id = ? AND sandbox_id = ?`),
			parentAddress, s.projectTimeArg(time.Now()), s.projectIDArg(tenantID), sandboxID)
		if err != nil {
			return identityWriteError("update sandbox parent", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrSandboxNotFound
		}
		return nil
	})
}

// DeleteSandbox removes one non-root sandbox. It is refused while children
// exist or a Session references it; the error names the dependency that blocked
// it. Associations are cascaded by the schema's foreign keys.
func (s *Store) DeleteSandbox(ctx context.Context, tenantID uuid.UUID, sandboxID string) error {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || sandboxID == "" {
		return invalidIdentity("delete sandbox", "tenant and sandbox id are required")
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		current, err := s.lookupSandbox(ctx, db, tenantID, sandboxID)
		if err != nil {
			return err
		}
		if current.ParentAddress == "" {
			return ErrSandboxDeviceRoot
		}
		var children int
		if err := db.QueryRow(ctx, s.projectQuery(
			`SELECT COUNT(*) FROM sandboxes WHERE tenant_id = ? AND parent_address = ?`),
			s.projectIDArg(tenantID), sandboxID).Scan(&children); err != nil {
			return fmt.Errorf("store: count sandbox children: %w", err)
		}
		if children > 0 {
			return fmt.Errorf("%w: %d child sandbox(es) still point at %s", ErrSandboxHasChildren, children, sandboxID)
		}
		var sessions int
		if err := db.QueryRow(ctx, s.projectQuery(
			`SELECT COUNT(*) FROM session_sandboxes WHERE tenant_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), sandboxID).Scan(&sessions); err != nil {
			return fmt.Errorf("store: count sandbox sessions: %w", err)
		}
		if sessions > 0 {
			return fmt.Errorf("%w: %d session(s) reference %s", ErrSandboxInUse, sessions, sandboxID)
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM sandboxes WHERE tenant_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), sandboxID)
		if err != nil {
			return identityWriteError("delete sandbox", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrSandboxNotFound
		}
		return nil
	})
}

// DeleteDevice removes a device and every Sandbox on it in one transaction.
//
// The conservative default (force=false) refuses when a child Sandbox or a
// Session selection exists; the refusal is *DeviceDependencyError, carrying the
// same plan GetDeviceDependencies returns. The root Sandbox and Project/Bot
// grants never block on their own: the root is part of the device admission and
// a grant is authorization, not usage.
//
// Force removal does not re-plan. The caller MUST present the plan hash it read
// (the dialog's list); the transaction recomputes the plan and compares. A
// mismatch is *DeviceDependenciesChangedError with the fresh plan, and nothing
// is removed — so an object that appeared after the dialog opened can never be
// deleted unlisted. A matching hash removes the device, all of its Sandboxes and
// the Project/Bot/Session association rows in the same transaction; a failure
// anywhere rolls the whole removal back.
//
// The returned plan is the one the transaction acted on, so the HTTP layer can
// echo exactly what was removed (and a test can prove the list equals the force
// set).
func (s *Store) DeleteDevice(ctx context.Context, tenantID uuid.UUID, deviceID string, force bool, expectedPlanHash string) (DeviceDependencies, error) {
	deviceID = strings.TrimSpace(deviceID)
	expectedPlanHash = strings.TrimSpace(expectedPlanHash)
	if tenantID == uuid.Nil || deviceID == "" {
		return DeviceDependencies{}, invalidIdentity("delete device", "tenant and device id are required")
	}
	if force && expectedPlanHash == "" {
		return DeviceDependencies{}, invalidIdentity("delete device", "force removal requires the plan hash read from the dependency list")
	}
	var dependencies DeviceDependencies
	err := s.projectWrite(ctx, tenantID, func(db projectDB) error {
		// TOCTOU: the hash comparison is only meaningful if the rows cannot
		// change between the read and the delete. Lock the device row and every
		// sandbox row (stable id order) before loading the plan; PostgreSQL FK
		// checks take KEY SHARE on the referenced rows, so a concurrent
		// sandbox/session/project/bot insert either commits before these locks
		// (and lands in the plan → hash mismatch) or waits until the removal
		// commits (and then fails because the rows are gone). SQLite's tenant
		// write transaction is already exclusive.
		if err := s.lockDeviceRemovalRows(ctx, db, tenantID, deviceID); err != nil {
			return err
		}
		plan, err := s.loadDeviceDependencies(ctx, db, tenantID, deviceID)
		if err != nil {
			return err
		}
		if s.deviceRemoveLocked != nil {
			// Test seam: the transaction holds the locks and the plan is in
			// memory; a concurrency test can drive an insert from here.
			s.deviceRemoveLocked()
		}
		if force {
			if plan.PlanHash != expectedPlanHash {
				return &DeviceDependenciesChangedError{Dependencies: plan}
			}
		} else if plan.Blocking {
			return &DeviceDependencyError{Dependencies: plan}
		}
		dependencies = plan
		// Explicit association deletes before the Sandboxes: the schema's
		// foreign keys would cascade them, but doing it here keeps the force
		// set identical to the plan on both dialects and makes a mid-way
		// failure roll back an obvious sequence.
		for _, table := range []string{"session_sandboxes", "project_sandboxes", "bot_sandboxes"} {
			if _, err := db.Exec(ctx, s.projectQuery(
				`DELETE FROM `+table+`
				  WHERE tenant_id = ? AND sandbox_id IN (
				        SELECT sandbox_id FROM sandboxes WHERE tenant_id = ? AND device_id = ?)`),
				s.projectIDArg(tenantID), s.projectIDArg(tenantID), deviceID); err != nil {
				return identityWriteError("delete device "+table, err)
			}
		}
		if _, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM sandboxes WHERE tenant_id = ? AND device_id = ?`),
			s.projectIDArg(tenantID), deviceID); err != nil {
			return identityWriteError("delete device sandboxes", err)
		}
		// Test seam: a failure injected here lands after every derived delete
		// and before the source delete, so a rollback test proves the whole
		// transaction unwound instead of only skipping the last statement.
		if s.deviceRemoveFail != nil {
			if err := s.deviceRemoveFail(); err != nil {
				return identityWriteError("delete device", err)
			}
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM devices WHERE tenant_id = ? AND device_id = ?`),
			s.projectIDArg(tenantID), deviceID)
		if err != nil {
			return identityWriteError("delete device", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrDeviceNotFound
		}
		return nil
	})
	if err != nil {
		var dependencyErr *DeviceDependencyError
		if errors.As(err, &dependencyErr) {
			// The refusal carries the plan; return it so a caller can render the
			// refused list without a second read that might race a writer.
			return dependencyErr.Dependencies, err
		}
		var changedErr *DeviceDependenciesChangedError
		if errors.As(err, &changedErr) {
			// The fresh plan is the refresh a dialog needs; return it with the
			// refusal so the client never has to guess what changed.
			return changedErr.Dependencies, err
		}
		return DeviceDependencies{}, err
	}
	return dependencies, nil
}

// AddProjectSandbox grants one sandbox to a project. The grant is upserted: a
// second add with a different access updates the group instead of duplicating
// the row. created reports whether the grant row is new.
func (s *Store) AddProjectSandbox(ctx context.Context, tenantID, projectID uuid.UUID, sandboxID, access string) (bool, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || projectID == uuid.Nil || sandboxID == "" {
		return false, invalidIdentity("add project sandbox", "tenant, project and sandbox id are required")
	}
	access, err := NormalizeSandboxAccess(access)
	if err != nil {
		return false, err
	}
	created := false
	err = s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		if _, err := s.lookupSandbox(ctx, db, tenantID, sandboxID); err != nil {
			return err
		}
		var existing int
		probeErr := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM project_sandboxes WHERE tenant_id = ? AND project_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID), sandboxID).Scan(&existing)
		if errors.Is(probeErr, sql.ErrNoRows) || errors.Is(probeErr, ErrNotFound) {
			created = true
			if _, err := db.Exec(ctx, s.projectQuery(`
				INSERT INTO project_sandboxes (tenant_id, project_id, sandbox_id, access)
				VALUES (?, ?, ?, ?)`),
				s.projectIDArg(tenantID), s.projectIDArg(projectID), sandboxID, access); err != nil {
				if !errors.Is(err, ErrConflict) {
					return identityWriteError("add project sandbox", err)
				}
				// Another writer created the grant between the probe and the
				// insert. The upsert intent is "this sandbox has this access".
				created = false
				if _, err := db.Exec(ctx, s.projectQuery(`
					UPDATE project_sandboxes SET access = ?
					 WHERE tenant_id = ? AND project_id = ? AND sandbox_id = ?`),
					access, s.projectIDArg(tenantID), s.projectIDArg(projectID), sandboxID); err != nil {
					return identityWriteError("update project sandbox", err)
				}
			}
			return nil
		}
		if probeErr != nil {
			return fmt.Errorf("store: add project sandbox: %w", probeErr)
		}
		if _, err := db.Exec(ctx, s.projectQuery(`
			UPDATE project_sandboxes SET access = ?
			 WHERE tenant_id = ? AND project_id = ? AND sandbox_id = ?`),
			access, s.projectIDArg(tenantID), s.projectIDArg(projectID), sandboxID); err != nil {
			return identityWriteError("update project sandbox", err)
		}
		return nil
	})
	return created, err
}

// RemoveProjectSandbox deletes only the grant row. The sandbox, the Bot grants
// and the Session rows are independent and stay untouched.
func (s *Store) RemoveProjectSandbox(ctx context.Context, tenantID, projectID uuid.UUID, sandboxID string) error {
	sandboxID = strings.TrimSpace(sandboxID)
	if tenantID == uuid.Nil || projectID == uuid.Nil || sandboxID == "" {
		return invalidIdentity("remove project sandbox", "tenant, project and sandbox id are required")
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		tag, err := db.Exec(ctx, s.projectQuery(
			`DELETE FROM project_sandboxes
			  WHERE tenant_id = ? AND project_id = ? AND sandbox_id = ?`),
			s.projectIDArg(tenantID), s.projectIDArg(projectID), sandboxID)
		if err != nil {
			return identityWriteError("remove project sandbox", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrProjectSandboxNotFound
		}
		return nil
	})
}

// ListProjectSandboxes lists a project's sandbox grants joined with the
// sandbox description they authorize.
func (s *Store) ListProjectSandboxes(ctx context.Context, tenantID, projectID uuid.UUID, limit int) ([]ProjectSandboxRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []ProjectSandboxRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if err := s.projectExists(ctx, db, tenantID, projectID); err != nil {
			return err
		}
		rows, err := db.Query(ctx, s.projectQuery(`
			SELECT ps.sandbox_id, ps.access, sb.device_id, sb.parent_address, sb.owner_bot_id,
			       `+s.projectTime("ps.created_at")+`
			  FROM project_sandboxes ps
			  JOIN sandboxes sb ON sb.tenant_id = ps.tenant_id AND sb.sandbox_id = ps.sandbox_id
			 WHERE ps.tenant_id = ? AND ps.project_id = ?
			 ORDER BY ps.created_at ASC, ps.sandbox_id ASC
			 LIMIT ?`), s.projectIDArg(tenantID), s.projectIDArg(projectID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record ProjectSandboxRecord
			var created sql.NullInt64
			if err := rows.Scan(&record.SandboxID, &record.Access, &record.DeviceID,
				&record.ParentAddress, &record.OwnerBotID, &created); err != nil {
				return err
			}
			record.TenantID = tenantID
			record.ProjectID = projectID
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
