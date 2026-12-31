package store

import (
	"context"
	"encoding/json"

	"fmt"
	"time"

	"github.com/google/uuid"
)

// Plugin inventory and lifecycle audit (changes keel-plugin-core and
// keel-creation). Both are tenant-scoped: a plugin install is a fact of the
// tenant that installed it, and the manager that owns it is bound to one
// tenant. A single-tenant deployment is still exactly one tenant, so there is
// no deployment-level branch or second write path.
//
// The manifest and source documents are opaque JSON here (their vocabulary
// lives in internal/pluginpkg); the state string is the lifecycle state machine
// the manager owns. The store never interprets either.

// Plugin states as persisted. The lifecycle is
// installed -> enabled -> disabled -> uninstalled, plus failed (an enable that
// fell over) and invalid (the package on disk no longer validates).
const (
	PluginStateInstalled   = "installed"
	PluginStateEnabled     = "enabled"
	PluginStateDisabled    = "disabled"
	PluginStateFailed      = "failed"
	PluginStateInvalid     = "invalid"
	PluginStateUninstalled = "uninstalled"
)

// Plugin audit actions.
const (
	PluginActionInstall   = "install"
	PluginActionEnable    = "enable"
	PluginActionDisable   = "disable"
	PluginActionUninstall = "uninstall"
	PluginActionUpdate    = "update"
	PluginActionDiscover  = "discover"
	// PluginActionPurge records an explicit deletion of a retained project data
	// root (the plugin row may already be gone).
	PluginActionPurge = "purge"
	// PluginActionConfigure records a plugin applying a configuration change
	// (keel.telemetry: exporter/signals/sampling). It is an audit action only;
	// no new lifecycle state is implied.
	PluginActionConfigure = "configure"
)

// Plugin audit results.
const (
	PluginResultOK      = "ok"
	PluginResultFailed  = "failed"
	PluginResultRefused = "refused"
)

// PluginRecord is one row of the plugin inventory.
type PluginRecord struct {
	// TenantID is the owning tenant (required).
	TenantID uuid.UUID
	// ID is the plugin id (the manifest id, or the directory name for a package
	// whose manifest never parsed).
	ID string
	// Version is the manifest version.
	Version string
	// Kind is in-process|sidecar|webview.
	Kind string
	// State is the lifecycle state (PluginState*).
	State string
	// Bundled marks a plugin compiled into the binary.
	Bundled bool
	// Source is the provenance document ({"type":...,...}).
	Source json.RawMessage
	// Manifest is the raw manifest document.
	Manifest json.RawMessage
	// ContentHash is the package tree hash (empty for bundled plugins).
	ContentHash string
	// Path is the managed package directory (empty for bundled plugins).
	Path string
	// Diagnostics are the operator-facing reasons attached to the row.
	Diagnostics []string
	// InstalledAt, UpdatedAt and the state timestamps are UTC.
	InstalledAt time.Time
	UpdatedAt   time.Time
	EnabledAt   *time.Time
	DisabledAt  *time.Time
}

// PluginAuditEntry is one audit row. TenantID is always the owning tenant; the
// retired deployment-level form (nil tenant) is not representable.
type PluginAuditEntry struct {
	AuditID  int64           `json:"auditId"`
	TS       time.Time       `json:"ts"`
	TenantID uuid.UUID       `json:"tenantId"`
	Actor    string          `json:"actor"`
	PluginID string          `json:"pluginId"`
	Version  string          `json:"version,omitempty"`
	Action   string          `json:"action"`
	Result   string          `json:"result"`
	Detail   json.RawMessage `json:"detail,omitempty"`
}

// UpsertPlugin writes the inventory row, preserving installed_at (the age of an
// installation is not reset by a state change). The row is keyed by
// (tenant_id, id).
func (s *Store) UpsertPlugin(ctx context.Context, record PluginRecord) error {

	return s.sqlite.upsertPlugin(ctx, record)

}

// GetPlugin reads one inventory row of a tenant. found=false means the id is
// unknown to that tenant (the same answer a cross-tenant caller gets).
func (s *Store) GetPlugin(ctx context.Context, tenantID uuid.UUID, id string) (PluginRecord, bool, error) {

	return s.sqlite.getPlugin(ctx, tenantID, id)

}

// ListPlugins returns one tenant's inventory, ordered by id.
func (s *Store) ListPlugins(ctx context.Context, tenantID uuid.UUID) ([]PluginRecord, error) {

	return s.sqlite.listPlugins(ctx, tenantID)

}

// DeletePlugin removes one tenant's inventory row. found=false means it was
// already gone (or belongs to another tenant).
func (s *Store) DeletePlugin(ctx context.Context, tenantID uuid.UUID, id string) (bool, error) {

	return s.sqlite.deletePlugin(ctx, tenantID, id)

}

const pluginColumns = `tenant_id, id, version, kind, state, bundled, source, manifest, content_hash, path, diagnostics,
	installed_at, updated_at, enabled_at, disabled_at`

// rowScanner is the shared surface of storage.Row and storage.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanPlugin(row rowScanner) (PluginRecord, error) {
	var (
		record      PluginRecord
		source      []byte
		manifest    []byte
		diagnostics []byte
	)
	if err := row.Scan(&record.TenantID, &record.ID, &record.Version, &record.Kind, &record.State, &record.Bundled,
		&source, &manifest, &record.ContentHash, &record.Path, &diagnostics, &record.InstalledAt, &record.UpdatedAt,
		&record.EnabledAt, &record.DisabledAt); err != nil {
		return PluginRecord{}, err
	}
	record.Source = json.RawMessage(source)
	record.Manifest = json.RawMessage(manifest)
	if len(diagnostics) > 0 {
		if err := json.Unmarshal(diagnostics, &record.Diagnostics); err != nil {
			return PluginRecord{}, fmt.Errorf("decode diagnostics: %w", err)
		}
	}
	return record, nil
}

// AppendPluginAudit writes one audit row and returns it with its cursor. The
// tenant is required: every lifecycle fact belongs to exactly one tenant.
func (s *Store) AppendPluginAudit(ctx context.Context, entry PluginAuditEntry) (PluginAuditEntry, error) {

	return s.sqlite.appendPluginAudit(ctx, entry)

}

// ListPluginAudit lists one tenant's audit rows after the cursor audit_id
// (audit_id > after), optionally narrowed to one plugin. There is no
// deployment-wide read: a caller that does not name a tenant has no
// cross-tenant view.
func (s *Store) ListPluginAudit(ctx context.Context, tenantID uuid.UUID, pluginID string, after int64, limit int) ([]PluginAuditEntry, error) {

	return s.sqlite.listPluginAudit(ctx, tenantID, pluginID, after, limit)

}
