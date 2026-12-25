package harnessapi

// Plugin lifecycle API (change keel-plugin-core): the inventory
// (GET /v1/plugins), installation from a local package (POST /v1/plugins/install),
// the state machine (POST /v1/plugins/{id}/enable|disable|uninstall|update) and
// the audit trail (GET /v1/plugins/audit).
//
// The package does not implement any of it: every action is delegated to the
// plugin manager (internal/harnessext), which owns the state machine, the package
// store and the runtime assembly. This file is the HTTP shape: status codes,
// structured field-level errors and audit attribution (who asked).
//
// Status-code semantics:
//
//	400 the request or the package it names cannot be used (bad path, invalid
//	    manifest) — the client can fix it and retry;
//	404 the plugin id is not installed;
//	409 the state machine refuses the transition (already enabled, not enabled,
//	    enabled dependents, version gate, kind without a loader), or a durable
//	    approval was refused/left open;
//	202 install/enable/update answered with the durable approval question
//	    (plugin_approval.go): the action runs only once that decision is answered
//	    with `allow` and the request is repeated with its decisionId;
//	503 no plugin manager is wired in this deployment, or lifecycle writes have
//	    no decision primitive to ask through (they fail closed).

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/store"
)

// PluginManager is the lifecycle seam. *harnessext.Manager satisfies it; tests
// substitute a fake.
type PluginManager interface {
	// Snapshot renders the inventory and the effective tool surface.
	Snapshot() harnessext.PluginInventory
	// TenantID is the tenant the inventory belongs to. The manager is bound to
	// one tenant; a request naming another tenant is not served by it.
	TenantID() uuid.UUID
	Install(ctx context.Context, req harnessext.InstallRequest, audit harnessext.AuditContext) (harnessext.PluginView, error)
	Enable(ctx context.Context, id string, audit harnessext.AuditContext) (harnessext.PluginView, error)
	Disable(ctx context.Context, id string, audit harnessext.AuditContext) (harnessext.PluginView, error)
	Uninstall(ctx context.Context, id string, audit harnessext.AuditContext) (harnessext.PluginView, error)
	Update(ctx context.Context, id string, req harnessext.UpdateRequest, audit harnessext.AuditContext) (harnessext.PluginView, error)
	// ResolveUpdateTarget answers which package an update would stage, without
	// changing anything, so the approval can bind its content hash.
	ResolveUpdateTarget(id, path string) (dir, hash, version string, err error)
	Audit(ctx context.Context, tenantID *uuid.UUID, pluginID string, after int64, limit int) ([]store.PluginAuditEntry, error)
}

// PluginDataPurgeManager is the optional manager capability behind
// POST /v1/plugins/{id}/purge-data: delete a retained root even when the
// plugin row is gone.
type PluginDataPurgeManager interface {
	PurgePluginData(ctx context.Context, id string, audit harnessext.AuditContext) error
}

// PluginDataPurger is the optional manager capability behind `purge: true` on
// uninstall. A manager without it preserves the data root (the safe default).
type PluginDataPurger interface {
	UninstallWithOptions(ctx context.Context, id string, opts harnessext.UninstallOptions, audit harnessext.AuditContext) (harnessext.PluginView, error)
}

// pluginAuditMaxLimit bounds GET /v1/plugins/audit.
const pluginAuditMaxLimit = 200

func (s *Server) pluginRoutes() {
	s.mux.HandleFunc("GET /v1/plugins", s.pluginsInventory)
	s.mux.HandleFunc("POST /v1/plugins/install", s.installPlugin)
	s.mux.HandleFunc("GET /v1/plugins/audit", s.pluginAudit)
	s.mux.HandleFunc("POST /v1/plugins/{id}/enable", s.enablePlugin)
	s.mux.HandleFunc("POST /v1/plugins/{id}/disable", s.disablePlugin)
	s.mux.HandleFunc("POST /v1/plugins/{id}/uninstall", s.uninstallPlugin)
	s.mux.HandleFunc("POST /v1/plugins/{id}/purge-data", s.purgePluginData)
	s.mux.HandleFunc("POST /v1/plugins/{id}/update", s.updatePlugin)
	s.pluginApprovalRoutes()
	s.pluginBridgeRoutes()
	s.pluginActionRoutes()
}

// pluginInventoryResponse is the GET /v1/plugins body.
type pluginInventoryResponse struct {
	Root       string                  `json:"root,omitempty"`
	Revision   int64                   `json:"revision"`
	Generation int64                   `json:"generation"`
	Plugins    []harnessext.PluginView `json:"plugins"`
	Tools      []string                `json:"tools"`
	// Prompt is the effective prompt contribution of the enabled plugins: the
	// sections the host appends to the running system prompt. It mirrors the
	// per-plugin `prompt` fields at the top level, so a client reads the live
	// vocabulary without descending into each plugin.
	Prompt    []harnessext.PromptSection `json:"prompt"`
	Enabled   []string                   `json:"enabled"`
	Hooks     harnessext.StatsSummary    `json:"hooks"`
	HookStats []harnessext.HookStat      `json:"hookStats,omitempty"`
	Triggers  []harnessext.TriggerStatus `json:"triggers,omitempty"`
	// Static is the configured process-plugin assembly. A plugin that is
	// stopped, restarting or handshake-failed is present here with ready=false;
	// its capabilities are declaration, not availability.
	Static    []pluginassembly.Status `json:"static,omitempty"`
	Lifecycle string                  `json:"lifecycle"`
	Limits    map[string]int          `json:"limits,omitempty"`
}

// pluginsInventory implements GET /v1/plugins. Without a manager it answers the
// assembled snapshot exactly as before (a host that only compiles plugins in).
func (s *Server) pluginsInventory(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.PluginManager == nil {
		s.listPlugins(w, r)
		return
	}
	if tenantID != s.cfg.PluginManager.TenantID() {
		// The manager owns exactly one tenant. Answering another tenant's read (or
		// serving its inventory) would be a cross-tenant leak.
		writeErr(w, http.StatusNotFound, errors.New("plugin management is not available for this tenant"))
		return
	}
	inventory := s.cfg.PluginManager.Snapshot()
	body := pluginInventoryResponse{
		Root:       inventory.Root,
		Revision:   inventory.Revision,
		Generation: inventory.Generation,
		Plugins:    inventory.Plugins,
		Tools:      inventory.Tools,
		Prompt:     inventory.Prompt,
		Enabled:    inventory.Enabled,
		Hooks:      inventory.Hooks,
		Lifecycle:  "dynamic",
		Limits:     map[string]int{"auditPageMax": pluginAuditMaxLimit},
	}
	if s.cfg.Triggers != nil {
		body.Triggers = s.cfg.Triggers.List()
	}
	if s.cfg.Hooks != nil {
		body.HookStats = s.cfg.Hooks.Stats()
	}
	body.Static = s.staticPluginStatuses()
	if body.Plugins == nil {
		body.Plugins = []harnessext.PluginView{}
	}
	if body.Tools == nil {
		body.Tools = []string{}
	}
	if body.Prompt == nil {
		body.Prompt = []harnessext.PromptSection{}
	}
	if body.Enabled == nil {
		body.Enabled = []string{}
	}
	writeJSON(w, http.StatusOK, body)
}

// installPluginRequest is the POST /v1/plugins/install body.
type installPluginRequest struct {
	// Path is a local package directory. Its content is validated, hashed and
	// copied into the managed plugins root.
	Path string `json:"path"`
	// ExpectedHash binds the approval to the package content the client read.
	// The manager refuses a package whose hash no longer matches.
	ExpectedHash string `json:"expectedHash,omitempty"`
	// The durable approval of this install (see plugin_approval.go): without a
	// decisionId the call answers 202 with the question it opened.
	pluginApprovalRequest
}

func (s *Server) installPlugin(w http.ResponseWriter, r *http.Request) {
	var body installPluginRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ask := installApprovalAsk(body.Path, body.ExpectedHash)
	manager, audit, ok := s.pluginWriteContext(w, r, ask, body.pluginApprovalRequest)
	if !ok {
		return
	}
	// The manager verifies the hash the approval was actually bound to (the
	// server-computed one when the client sent none), not a client field.
	view, err := manager.Install(r.Context(), harnessext.InstallRequest{Path: body.Path, ExpectedHash: ask.ContentHash}, audit)
	if err != nil {
		s.writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plugin": view})
}

// enablePluginRequest is the POST /v1/plugins/{id}/enable body: only the
// durable approval travels here.
type enablePluginRequest struct {
	pluginApprovalRequest
}

func (s *Server) enablePlugin(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pluginIDFrom(w, r)
	if !ok {
		return
	}
	var body enablePluginRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	manager, audit, ok := s.pluginWriteContext(w, r, s.pluginIDApprovalAsk(store.PluginActionEnable, id), body.pluginApprovalRequest)
	if !ok {
		return
	}
	view, err := manager.Enable(r.Context(), id, audit)
	if err != nil {
		s.writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

func (s *Server) disablePlugin(w http.ResponseWriter, r *http.Request) {
	manager, audit, ok := s.pluginCallContext(w, r)
	if !ok {
		return
	}
	id, ok := s.pluginIDFrom(w, r)
	if !ok {
		return
	}
	view, err := manager.Disable(r.Context(), id, audit)
	if err != nil {
		s.writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

// uninstallPluginRequest is the optional POST /v1/plugins/{id}/uninstall body.
// The plugin's project data root is preserved unless purge is explicitly true.
type uninstallPluginRequest struct {
	Purge bool `json:"purge,omitempty"`
}

func (s *Server) uninstallPlugin(w http.ResponseWriter, r *http.Request) {
	manager, audit, ok := s.pluginCallContext(w, r)
	if !ok {
		return
	}
	id, ok := s.pluginIDFrom(w, r)
	if !ok {
		return
	}
	var body uninstallPluginRequest
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	var (
		view harnessext.PluginView
		err  error
	)
	if body.Purge {
		purger, ok := manager.(PluginDataPurger)
		if !ok {
			writeErr(w, http.StatusServiceUnavailable, errors.New("explicit data-root purge is not available in this deployment"))
			return
		}
		view, err = purger.UninstallWithOptions(r.Context(), id, harnessext.UninstallOptions{Purge: true}, audit)
	} else {
		view, err = manager.Uninstall(r.Context(), id, audit)
	}
	if err != nil {
		s.writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

// purgePluginDataRequest is POST /v1/plugins/{id}/purge-data. purge=true is
// mandatory: the route never deletes retained data by omission.
type purgePluginDataRequest struct {
	Purge bool `json:"purge"`
	pluginApprovalRequest
}

func (s *Server) purgePluginData(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pluginIDFrom(w, r)
	if !ok {
		return
	}
	var body purgePluginDataRequest
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if !body.Purge {
		writeErr(w, http.StatusBadRequest, errors.New("purge=true is required to delete retained plugin data"))
		return
	}
	manager, audit, ok := s.pluginWriteContext(w, r, s.pluginIDApprovalAsk(store.PluginActionPurge, id), body.pluginApprovalRequest)
	if !ok {
		return
	}
	purger, ok := manager.(PluginDataPurgeManager)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, errors.New("standalone plugin data purge is not available in this deployment"))
		return
	}
	if err := purger.PurgePluginData(r.Context(), id, audit); err != nil {
		s.writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purged": true, "plugin": id})
}

// updatePluginRequest is the POST /v1/plugins/{id}/update body. An empty path
// picks the highest installed version different from the current one from the
// plugins root (the multi-version layout).
type updatePluginRequest struct {
	Path string `json:"path"`
	// The durable approval of this update (see plugin_approval.go).
	pluginApprovalRequest
}

func (s *Server) updatePlugin(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pluginIDFrom(w, r)
	if !ok {
		return
	}
	var body updatePluginRequest
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	// Resolve the package before asking: the question must name the content the
	// caller is about to install, or an approval for "the update" could be
	// pointed at a different package after the human answered.
	if s.cfg.PluginManager == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("plugin management is not wired"))
		return
	}
	dir, hash, version, err := s.cfg.PluginManager.ResolveUpdateTarget(id, body.Path)
	if err != nil {
		s.writePluginError(w, err)
		return
	}
	ask := s.pluginIDApprovalAsk(store.PluginActionUpdate, id)
	ask.ContentHash = hash
	ask.Version = version
	// The question describes the package being updated TO, not the installed
	// surface: a new attachment claim or a new command must be visible before
	// approval.
	ask.Claims = attachmentClaimsFromPackage(dir)
	ask.Commands = commandApprovalPromptsFromPackage(dir)
	if version != "" {
		ask.Label = id + " " + version
	}
	manager, audit, ok := s.pluginWriteContext(w, r, ask, body.pluginApprovalRequest)
	if !ok {
		return
	}
	view, err := manager.Update(r.Context(), id, harnessext.UpdateRequest{Path: dir, ExpectedHash: hash}, audit)
	if err != nil {
		s.writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

// pluginAudit implements GET /v1/plugins/audit: the tenant's lifecycle trail in
// chronological order, keyset-paginated by `after` (an audit id).
func (s *Server) pluginAudit(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.PluginManager == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("plugin management is not wired"))
		return
	}
	if tenantID != s.cfg.PluginManager.TenantID() {
		// Cross-tenant read: answer exactly as an unknown deployment would, so a
		// caller cannot probe another tenant's plugin lifecycle.
		writeErr(w, http.StatusNotFound, errors.New("plugin management is not available for this tenant"))
		return
	}
	limit, err := queryInt(r, "limit", 50, 1, pluginAuditMaxLimit)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	after := int64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		parsed, err := parseAuditCursor(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		after = parsed
	}
	pluginID := strings.TrimSpace(r.URL.Query().Get("plugin"))
	if pluginID != "" && !pluginNameValid(pluginID) {
		writeErr(w, http.StatusBadRequest, errors.New("plugin must be a plugin id"))
		return
	}
	entries, err := s.cfg.PluginManager.Audit(r.Context(), &tenantID, pluginID, after, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	body := map[string]any{"entries": entries, "limit": limit}
	if len(entries) > 0 {
		body["next"] = entries[len(entries)-1].AuditID
	} else {
		body["next"] = after
	}
	writeJSON(w, http.StatusOK, body)
}

// --- helpers --------------------------------------------------------------

// pluginCallContext resolves the manager and the audit attribution (tenant plus
// actor) shared by every lifecycle write.
func (s *Server) pluginCallContext(w http.ResponseWriter, r *http.Request) (PluginManager, harnessext.AuditContext, bool) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return nil, harnessext.AuditContext{}, false
	}
	if s.cfg.PluginManager == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("plugin management is not wired"))
		return nil, harnessext.AuditContext{}, false
	}
	if tenantID != s.cfg.PluginManager.TenantID() {
		// Cross-tenant lifecycle write: the id is not a fact of the caller's
		// tenant, and no state is touched.
		writeErr(w, http.StatusNotFound, errors.New("plugin management is not available for this tenant"))
		return nil, harnessext.AuditContext{}, false
	}
	actor := strings.TrimSpace(r.Header.Get("X-Keel-Actor"))
	if actor == "" {
		actor = "tenant:" + tenantID.String()
	}
	if len(actor) > 128 {
		actor = actor[:128]
	}
	return s.cfg.PluginManager, harnessext.AuditContext{TenantID: &tenantID, Actor: actor}, true
}

// pluginIDFrom reads and validates the {id} path value.
func (s *Server) pluginIDFrom(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	// The same grammar the manifest enforces: refusing a malformed id here keeps
	// the 404/400 split clean (a malformed id cannot name an installed plugin).
	if !pluginNameValid(id) || strings.ContainsAny(id, "/\\") {
		writeErr(w, http.StatusBadRequest, errors.New("plugin id is malformed"))
		return "", false
	}
	return id, true
}

// writePluginError renders a manager failure as a structured, statused body.
func (s *Server) writePluginError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var pluginErr *harnessext.PluginError
	errors.As(err, &pluginErr)
	switch {
	case errors.Is(err, harnessext.ErrPluginNotFound):
		status = http.StatusNotFound
	case errors.Is(err, harnessext.ErrPluginExists),
		errors.Is(err, harnessext.ErrPluginState),
		errors.Is(err, harnessext.ErrPluginDependency),
		errors.Is(err, harnessext.ErrPluginKind),
		errors.Is(err, harnessext.ErrPluginBundled),
		errors.Is(err, harnessext.ErrPluginGate),
		errors.Is(err, harnessext.ErrPluginTrustedContext):
		status = http.StatusConflict
	case errors.Is(err, harnessext.ErrPluginTenant):
		// A cross-tenant lifecycle fact is indistinguishable from an unknown id.
		status = http.StatusNotFound
	case errors.Is(err, harnessext.ErrPluginHashMismatch):
		// The approved content is not the package on disk: ask again.
		status = http.StatusConflict
	case errors.Is(err, harnessext.ErrPluginInvalid), errors.Is(err, harnessext.ErrPluginPath):
		status = http.StatusBadRequest
		if pluginErr != nil && pluginErr.Op != "" && pluginErr.Op != "install" && pluginErr.Op != "update" {
			// The request was fine; the package it names is not usable in its
			// current state.
			status = http.StatusConflict
		}
	}
	body := map[string]any{"error": err.Error()}
	if pluginErr != nil {
		if pluginErr.Op != "" {
			body["op"] = pluginErr.Op
		}
		if pluginErr.ID != "" {
			body["pluginId"] = pluginErr.ID
		}
		if len(pluginErr.Fields) > 0 {
			body["fields"] = pluginErr.Fields
		}
		if len(pluginErr.Missing) > 0 {
			body["missing"] = pluginErr.Missing
		}
		if len(pluginErr.Dependents) > 0 {
			body["dependents"] = pluginErr.Dependents
		}
		if len(pluginErr.Diagnostics) > 0 {
			body["diagnostics"] = pluginErr.Diagnostics
		}
	}
	writeJSON(w, status, body)
}

// pluginNameValid reports whether a string matches the plugin-id grammar (the
// manifest's, from internal/pluginpkg) so a malformed path is a 400 before the
// manager is consulted.
func pluginNameValid(value string) bool { return pluginpkg.ValidatePluginID(value) }

// parseAuditCursor validates the `after` cursor.
func parseAuditCursor(raw string) (int64, error) {
	var value int64
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, errors.New("after must be an audit id")
		}
		value = value*10 + int64(raw[i]-'0')
	}
	return value, nil
}
