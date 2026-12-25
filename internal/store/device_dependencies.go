package store

// Device removal dependencies (change keel-work-ia, C.2/C.3b; issue #252).
//
// Device → Sandbox is the first real source → derived pair. Removing a Device
// necessarily removes every Sandbox on it: the root Sandbox is part of the
// device admission, and child Sandboxes plus Project/Bot/Session associations
// are derived objects that would change with it. The conservative default
// refuses when a derived object beyond the root would change, and the typed
// refusal carries the same list the force path deletes. One list, two readers
// (the CLI refusal / the GUI AlertDialog and the force transaction), so the
// answer shown and the rows removed cannot drift.
//
// Reading the list is a pure read: no row is written and no event is emitted.
// That is the "source unchanged ⇒ derived silent" half of the contract — only
// the ultimate removal changes derived state.
//
// The SQL reuses the projects.go dialect seam (projectQuery/projectIDArg and
// the per-dialect text casts), so PostgreSQL and SQLite run one statement set.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Stable dependency roles and reasons. The role names the object's place in
// the tree; the reason is the machine token a client localizes, so the server
// never ships display prose that a UI has to trust.
const (
	// DeviceDependencyRoleRoot is the Sandbox written by device admission.
	DeviceDependencyRoleRoot = "root"
	// DeviceDependencyRoleChild is every other Sandbox on the device.
	DeviceDependencyRoleChild = "child"

	// DeviceDependencyReasonDeviceRoot: the root Sandbox is removed with its
	// Device.
	DeviceDependencyReasonDeviceRoot = "device_root"
	// DeviceDependencyReasonChildSandbox: a child Sandbox lives on the Device.
	DeviceDependencyReasonChildSandbox = "child_sandbox"
	// DeviceDependencyReasonSessionUsesSandbox: a Session selected one of the
	// Device's Sandboxes; the selection row is removed with them (the Session
	// itself is not deleted).
	DeviceDependencyReasonSessionUsesSandbox = "session_uses_sandbox"
	// DeviceDependencyReasonProjectGrant: a Project authorizes one of the
	// Device's Sandboxes.
	DeviceDependencyReasonProjectGrant = "project_grant"
	// DeviceDependencyReasonBotGrant: a Bot has an extra grant on one of the
	// Device's Sandboxes.
	DeviceDependencyReasonBotGrant = "bot_grant"
)

// DeviceSandboxDependency is one Sandbox the removal would delete.
type DeviceSandboxDependency struct {
	SandboxID     string `json:"sandboxId"`
	ParentAddress string `json:"parentAddress"`
	OwnerBotID    string `json:"ownerBotId"`
	Access        string `json:"access"`
	// Role is root or child; Reason is the localizable token above.
	Role   string `json:"role"`
	Reason string `json:"reason"`
}

// DeviceSessionDependency is one Session→Sandbox selection the removal would
// delete. The Session row itself survives; only the selection disappears.
type DeviceSessionDependency struct {
	SessionID string `json:"sessionId"`
	SandboxID string `json:"sandboxId"`
	Reason    string `json:"reason"`
}

// DeviceProjectGrantDependency is one project_sandboxes row the removal would
// cascade.
type DeviceProjectGrantDependency struct {
	ProjectID string `json:"projectId"`
	SandboxID string `json:"sandboxId"`
	Access    string `json:"access"`
	Reason    string `json:"reason"`
}

// DeviceBotGrantDependency is one bot_sandboxes row the removal would cascade.
type DeviceBotGrantDependency struct {
	BotID     string `json:"botId"`
	SandboxID string `json:"sandboxId"`
	Access    string `json:"access"`
	Reason    string `json:"reason"`
}

// DeviceDependencies is the complete set of derived objects a Device removal
// changes, plus whether the conservative default refuses.
//
// Blocking is true when a child Sandbox or a Session selection exists: those
// are the objects that force the operator to decide. The root Sandbox and
// Project/Bot grants never block on their own — the root is part of the
// device, and a grant is authorization, not usage.
type DeviceDependencies struct {
	DeviceID      string                         `json:"deviceId"`
	Blocking      bool                           `json:"blocking"`
	Sandboxes     []DeviceSandboxDependency      `json:"sandboxes"`
	Sessions      []DeviceSessionDependency      `json:"sessions"`
	ProjectGrants []DeviceProjectGrantDependency `json:"projectGrants"`
	BotGrants     []DeviceBotGrantDependency     `json:"botGrants"`
	// PlanHash pins this exact list. A force removal MUST present the hash it
	// read, so the transaction can prove the list did not change between the
	// dialog (or CLI read) and the delete. It is computed over every field
	// except itself, so a new/removed selection changes the hash.
	PlanHash string `json:"planHash"`
}

// fingerprintDeviceDependencies is the stable hash of one plan. JSON field
// order is the struct order and every list is query-ordered, so two reads of
// the same rows produce the same hash; a changed row produces a different one.
func fingerprintDeviceDependencies(dependencies DeviceDependencies) string {
	dependencies.PlanHash = ""
	raw, err := json.Marshal(dependencies)
	if err != nil {
		// Every field is a string/bool/slice of structs; marshal cannot fail.
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// DeviceDependencyError is the conservative refusal. Unwrap keeps the existing
// store.ErrDeviceHasSandboxes sentinel true for callers that only need the
// class; the typed value carries the list a client renders.
type DeviceDependencyError struct {
	Dependencies DeviceDependencies
}

func (e *DeviceDependencyError) Error() string {
	children := 0
	for _, sandbox := range e.Dependencies.Sandboxes {
		if sandbox.Role == DeviceDependencyRoleChild {
			children++
		}
	}
	return fmt.Sprintf(
		"%v: %d child sandbox(es) and %d session selection(s) depend on device %s; pass force to remove the device and every listed object in one transaction",
		ErrDeviceHasSandboxes, children, len(e.Dependencies.Sessions), e.Dependencies.DeviceID)
}

// Unwrap makes errors.Is(err, ErrDeviceHasSandboxes) true.
func (e *DeviceDependencyError) Unwrap() error { return ErrDeviceHasSandboxes }

// ErrDeviceDependenciesChanged is the force-path refusal: the plan the caller
// confirmed no longer matches the plan the transaction recomputed. It is not
// the conservative dependency refusal; the caller must re-read and re-confirm.
var ErrDeviceDependenciesChanged = errors.New("store: device dependencies changed since they were read")

// DeviceDependenciesChangedError carries the fresh plan with the changed
// refusal, so a dialog refreshes from the same response and never replans
// silently.
type DeviceDependenciesChangedError struct {
	Dependencies DeviceDependencies
}

func (e *DeviceDependenciesChangedError) Error() string {
	return fmt.Sprintf("%v: device %s now has %d sandbox(es) and %d session selection(s); nothing was removed",
		ErrDeviceDependenciesChanged, e.Dependencies.DeviceID,
		len(e.Dependencies.Sandboxes), len(e.Dependencies.Sessions))
}

// Unwrap makes errors.Is(err, ErrDeviceDependenciesChanged) true.
func (e *DeviceDependenciesChangedError) Unwrap() error { return ErrDeviceDependenciesChanged }

// GetDeviceDependencies reads the removal plan without changing anything.
func (s *Store) GetDeviceDependencies(ctx context.Context, tenantID uuid.UUID, deviceID string) (DeviceDependencies, error) {
	deviceID = strings.TrimSpace(deviceID)
	if tenantID == uuid.Nil || deviceID == "" {
		return DeviceDependencies{}, invalidIdentity("device dependencies", "tenant and device id are required")
	}
	var dependencies DeviceDependencies
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		if err := s.deviceExistsIn(ctx, db, tenantID, deviceID); err != nil {
			return err
		}
		var loadErr error
		dependencies, loadErr = s.loadDeviceDependencies(ctx, db, tenantID, deviceID)
		return loadErr
	})
	if err != nil {
		return DeviceDependencies{}, err
	}
	return dependencies, nil
}

// deviceExistsIn reports a missing device inside the caller's transaction.
func (s *Store) deviceExistsIn(ctx context.Context, db projectDB, tenantID uuid.UUID, deviceID string) error {
	var one int
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT 1 FROM devices WHERE tenant_id = ? AND device_id = ?`),
		s.projectIDArg(tenantID), deviceID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return ErrDeviceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: device exists: %w", err)
	}
	return nil
}

// lockDeviceRemovalRows serializes a removal against every writer that could
// add derived objects. PostgreSQL takes FOR UPDATE on the device row and then
// on all current sandbox rows in sandbox_id order; the device lock blocks new
// sandboxes (the sandboxes FK's KEY SHARE waits on it), and the sandbox locks
// block new session selections/project grants/bot grants (their FKs also take
// KEY SHARE). A writer that already committed before these locks appears in the
// plan and changes the hash; a writer that arrives during the transaction waits
// and then fails because the rows are gone. SQLite's tenant write transaction
// already excludes other writers, so it needs no explicit lock.
func (s *Store) lockDeviceRemovalRows(ctx context.Context, db projectDB, tenantID uuid.UUID, deviceID string) error {
	lock := ""
	if s.sqlite == nil {
		lock = " FOR UPDATE"
	}
	var one int
	err := db.QueryRow(ctx, s.projectQuery(
		`SELECT 1 FROM devices WHERE tenant_id = ? AND device_id = ?`+lock),
		s.projectIDArg(tenantID), deviceID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return ErrDeviceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: lock device for removal: %w", err)
	}
	// Stable order: two removals of the same device serialize on the device row
	// first, and a future multi-device operation cannot invert sandbox order.
	rows, err := db.Query(ctx, s.projectQuery(
		`SELECT sandbox_id FROM sandboxes
		  WHERE tenant_id = ? AND device_id = ?
		  ORDER BY sandbox_id`+lock),
		s.projectIDArg(tenantID), deviceID)
	if err != nil {
		return fmt.Errorf("store: lock device sandboxes for removal: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sandboxID string
		if err := rows.Scan(&sandboxID); err != nil {
			return fmt.Errorf("store: scan locked sandbox: %w", err)
		}
	}
	return rows.Err()
}

// loadDeviceDependencies collects the plan inside one transaction. Every slice
// is initialized so the wire answer is [] rather than null.
func (s *Store) loadDeviceDependencies(ctx context.Context, db projectDB, tenantID uuid.UUID, deviceID string) (DeviceDependencies, error) {
	dependencies := DeviceDependencies{
		DeviceID:      deviceID,
		Sandboxes:     []DeviceSandboxDependency{},
		Sessions:      []DeviceSessionDependency{},
		ProjectGrants: []DeviceProjectGrantDependency{},
		BotGrants:     []DeviceBotGrantDependency{},
	}
	rows, err := db.Query(ctx, s.projectQuery(`
		SELECT sandbox_id, parent_address, owner_bot_id, access
		  FROM sandboxes
		 WHERE tenant_id = ? AND device_id = ?
		 ORDER BY CASE WHEN parent_address = '' THEN 0 ELSE 1 END, sandbox_id`),
		s.projectIDArg(tenantID), deviceID)
	if err != nil {
		return DeviceDependencies{}, fmt.Errorf("store: list device dependency sandboxes: %w", err)
	}
	for rows.Next() {
		var sandbox DeviceSandboxDependency
		if err := rows.Scan(&sandbox.SandboxID, &sandbox.ParentAddress, &sandbox.OwnerBotID, &sandbox.Access); err != nil {
			rows.Close()
			return DeviceDependencies{}, fmt.Errorf("store: scan device dependency sandbox: %w", err)
		}
		if sandbox.ParentAddress == "" {
			sandbox.Role = DeviceDependencyRoleRoot
			sandbox.Reason = DeviceDependencyReasonDeviceRoot
		} else {
			sandbox.Role = DeviceDependencyRoleChild
			sandbox.Reason = DeviceDependencyReasonChildSandbox
			dependencies.Blocking = true
		}
		dependencies.Sandboxes = append(dependencies.Sandboxes, sandbox)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return DeviceDependencies{}, fmt.Errorf("store: iterate device dependency sandboxes: %w", err)
	}
	rows.Close()

	sessionRows, err := db.Query(ctx, s.projectQuery(`
		SELECT `+s.projectTextID("ss.session_id")+`, ss.sandbox_id
		  FROM session_sandboxes ss
		  JOIN sandboxes sb ON sb.tenant_id = ss.tenant_id AND sb.sandbox_id = ss.sandbox_id
		 WHERE ss.tenant_id = ? AND sb.device_id = ?
		 ORDER BY ss.session_id ASC, ss.sandbox_id ASC`),
		s.projectIDArg(tenantID), deviceID)
	if err != nil {
		return DeviceDependencies{}, fmt.Errorf("store: list device dependency sessions: %w", err)
	}
	for sessionRows.Next() {
		var session DeviceSessionDependency
		if err := sessionRows.Scan(&session.SessionID, &session.SandboxID); err != nil {
			sessionRows.Close()
			return DeviceDependencies{}, fmt.Errorf("store: scan device dependency session: %w", err)
		}
		session.Reason = DeviceDependencyReasonSessionUsesSandbox
		dependencies.Sessions = append(dependencies.Sessions, session)
		dependencies.Blocking = true
	}
	if err := sessionRows.Err(); err != nil {
		sessionRows.Close()
		return DeviceDependencies{}, fmt.Errorf("store: iterate device dependency sessions: %w", err)
	}
	sessionRows.Close()

	projectRows, err := db.Query(ctx, s.projectQuery(`
		SELECT `+s.projectTextID("ps.project_id")+`, ps.sandbox_id, ps.access
		  FROM project_sandboxes ps
		  JOIN sandboxes sb ON sb.tenant_id = ps.tenant_id AND sb.sandbox_id = ps.sandbox_id
		 WHERE ps.tenant_id = ? AND sb.device_id = ?
		 ORDER BY ps.project_id ASC, ps.sandbox_id ASC`),
		s.projectIDArg(tenantID), deviceID)
	if err != nil {
		return DeviceDependencies{}, fmt.Errorf("store: list device dependency project grants: %w", err)
	}
	for projectRows.Next() {
		var grant DeviceProjectGrantDependency
		if err := projectRows.Scan(&grant.ProjectID, &grant.SandboxID, &grant.Access); err != nil {
			projectRows.Close()
			return DeviceDependencies{}, fmt.Errorf("store: scan device dependency project grant: %w", err)
		}
		grant.Reason = DeviceDependencyReasonProjectGrant
		dependencies.ProjectGrants = append(dependencies.ProjectGrants, grant)
	}
	if err := projectRows.Err(); err != nil {
		projectRows.Close()
		return DeviceDependencies{}, fmt.Errorf("store: iterate device dependency project grants: %w", err)
	}
	projectRows.Close()

	botRows, err := db.Query(ctx, s.projectQuery(`
		SELECT bs.bot_id, bs.sandbox_id, bs.access
		  FROM bot_sandboxes bs
		  JOIN sandboxes sb ON sb.tenant_id = bs.tenant_id AND sb.sandbox_id = bs.sandbox_id
		 WHERE bs.tenant_id = ? AND sb.device_id = ?
		 ORDER BY bs.bot_id ASC, bs.sandbox_id ASC`),
		s.projectIDArg(tenantID), deviceID)
	if err != nil {
		return DeviceDependencies{}, fmt.Errorf("store: list device dependency bot grants: %w", err)
	}
	for botRows.Next() {
		var grant DeviceBotGrantDependency
		if err := botRows.Scan(&grant.BotID, &grant.SandboxID, &grant.Access); err != nil {
			botRows.Close()
			return DeviceDependencies{}, fmt.Errorf("store: scan device dependency bot grant: %w", err)
		}
		grant.Reason = DeviceDependencyReasonBotGrant
		dependencies.BotGrants = append(dependencies.BotGrants, grant)
	}
	if err := botRows.Err(); err != nil {
		botRows.Close()
		return DeviceDependencies{}, fmt.Errorf("store: iterate device dependency bot grants: %w", err)
	}
	botRows.Close()

	dependencies.PlanHash = fingerprintDeviceDependencies(dependencies)
	return dependencies, nil
}
