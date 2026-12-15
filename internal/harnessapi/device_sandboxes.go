// Device-bound Sandbox HTTP surface (change keel-work-ia, C.3b).
//
// Three routes: list, create and delete. They are a thin translation of the
// store methods added by the C.1/C.2 data layer; every rule (one device per
// sandbox, acyclic parent chains terminating at the device root, delete
// refusals while children or sessions exist) lives in the store, so the CLI and
// the future UI answer with the same sentences.
//
// The path is /v1/device-sandboxes on purpose: /v1/sandboxes is the older
// keel-sandbox read surface for virtual sandbox definitions. The two models are
// distinct (a device-bound sandbox is configuration, not a shell definition),
// and this slice must not silently redefine the existing route.
//
// Grants are not here: a project grant already has its route under
// /v1/projects/{id}/sandboxes (B.4), and Bot/Session associations are deferred
// with their data layer.

package harnessapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

// deviceSandboxView is one row of the device-bound sandbox tree.
type deviceSandboxView struct {
	SandboxID     string    `json:"sandboxId"`
	DeviceID      string    `json:"deviceId"`
	ParentAddress string    `json:"parentAddress"`
	OwnerBotID    string    `json:"ownerBotId"`
	Access        string    `json:"access"`
	AllowPaths    []string  `json:"allowPaths"`
	DenyPaths     []string  `json:"denyPaths"`
	AllowCommands []string  `json:"allowCommands"`
	DenyCommands  []string  `json:"denyCommands"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func deviceSandboxViewOf(record store.SandboxRecord) deviceSandboxView {
	return deviceSandboxView{
		SandboxID:     record.SandboxID,
		DeviceID:      record.DeviceID,
		ParentAddress: record.ParentAddress,
		OwnerBotID:    record.OwnerBotID,
		Access:        record.Access,
		AllowPaths:    record.AllowPaths,
		DenyPaths:     record.DenyPaths,
		AllowCommands: record.AllowCommands,
		DenyCommands:  record.DenyCommands,
		CreatedAt:     record.CreatedAt.UTC(),
		UpdatedAt:     record.UpdatedAt.UTC(),
	}
}

func (s *Server) deviceSandboxRoutes() {
	s.mux.HandleFunc("GET /v1/device-sandboxes", s.listDeviceSandboxes)
	s.mux.HandleFunc("GET /v1/device-sandboxes/{sandboxId}", s.showDeviceSandbox)
	s.mux.HandleFunc("POST /v1/device-sandboxes", s.createDeviceSandbox)
	s.mux.HandleFunc("DELETE /v1/device-sandboxes/{sandboxId}", s.deleteDeviceSandbox)
}

// sandboxCaller is the row-visibility fact of this request. The route has
// already required sandbox.read; a caller who also holds sandbox.manage at
// tenant scope administers the tree, and a Bot principal is the subject of the
// owner/grant/session dimensions. No key is re-checked here: Effective is the
// materialized permission set, so a read-only caller simply has Manage=false.
func (s *Server) sandboxCaller(r *http.Request, principal access.Principal, tenantID uuid.UUID) (store.SandboxCaller, error) {
	grants, err := s.cfg.Access.Effective(r.Context(), principal)
	if err != nil {
		return store.SandboxCaller{}, err
	}
	return store.SandboxCaller{
		Manage: grants.Covers(access.KeySandboxManage, access.ScopeTenant),
		BotID:  principal.BotID,
	}, nil
}

func (s *Server) listDeviceSandboxes(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeySandboxRead)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	caller, err := s.sandboxCaller(r, principal, tenantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	records, err := s.cfg.Identity.ListSandboxes(r.Context(), tenantID, store.SandboxListFilter{
		DeviceID:      strings.TrimSpace(r.URL.Query().Get("device")),
		ParentAddress: strings.TrimSpace(r.URL.Query().Get("parent")),
		Caller:        caller,
	}, limit)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	views := make([]deviceSandboxView, 0, len(records))
	for _, record := range records {
		views = append(views, deviceSandboxViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxes": views})
}

// deviceSandboxProfileView is the redacted profile summary. It carries mount
// points, rule counts/modes, command names, ENV keys, quota and the revision;
// never an absolute host path and never an ENV value. No binding exists yet
// (slice 3), so the show handler always emits `"profile": null`.
type deviceSandboxProfileView struct {
	Kind              string         `json:"kind"`
	MountPoints       []string       `json:"mountPoints"`
	FileDefault       string         `json:"fileDefault"`
	FileRules         int            `json:"fileRules"`
	CommandDefault    string         `json:"commandDefault"`
	Commands          []string       `json:"commands"`
	EnvKeys           []string       `json:"envKeys"`
	Quota             map[string]any `json:"quota"`
	GuardianTimeoutMs int64          `json:"guardianTimeoutMs"`
	Revision          int64          `json:"revision"`
}

type deviceSandboxProjectGrantView struct {
	ProjectID string `json:"projectId"`
	Access    string `json:"access"`
}

type deviceSandboxBotGrantView struct {
	BotID  string `json:"botId"`
	Access string `json:"access"`
}

type deviceSandboxSessionGrantView struct {
	SessionID string `json:"sessionId"`
}

type deviceSandboxGrantsView struct {
	Projects []deviceSandboxProjectGrantView `json:"projects"`
	Bots     []deviceSandboxBotGrantView     `json:"bots"`
	Sessions []deviceSandboxSessionGrantView `json:"sessions"`
}

func deviceSandboxGrantsViewOf(records []store.SandboxGrantRow) deviceSandboxGrantsView {
	view := deviceSandboxGrantsView{
		Projects: []deviceSandboxProjectGrantView{},
		Bots:     []deviceSandboxBotGrantView{},
		Sessions: []deviceSandboxSessionGrantView{},
	}
	for _, record := range records {
		switch record.GranteeType {
		case store.SandboxGrantProject:
			view.Projects = append(view.Projects, deviceSandboxProjectGrantView{
				ProjectID: record.GranteeID, Access: record.Access,
			})
		case store.SandboxGrantBot:
			view.Bots = append(view.Bots, deviceSandboxBotGrantView{
				BotID: record.GranteeID, Access: record.Access,
			})
		case store.SandboxGrantSession:
			view.Sessions = append(view.Sessions, deviceSandboxSessionGrantView{
				SessionID: record.GranteeID,
			})
		}
	}
	return view
}

// deviceSandboxDetailView is the show document: the address row's identity
// fields + the profile summary + grants + the caller's effective access. It
// deliberately omits the row's allow/deny rule arrays: those are policy input
// to the profile, and republishing them would create a second policy
// representation that can drift from the bound profile.
type deviceSandboxDetailView struct {
	SandboxID       string                    `json:"sandboxId"`
	DeviceID        string                    `json:"deviceId"`
	ParentAddress   string                    `json:"parentAddress"`
	OwnerBotID      string                    `json:"ownerBotId"`
	Access          string                    `json:"access"`
	Profile         *deviceSandboxProfileView `json:"profile"`
	Grants          deviceSandboxGrantsView   `json:"grants"`
	EffectiveAccess string                    `json:"effectiveAccess"`
	CreatedAt       time.Time                 `json:"createdAt"`
	UpdatedAt       time.Time                 `json:"updatedAt"`
}

// showDeviceSandbox is the only way to read one address. An invisible address
// and a missing address answer the same 404 sandbox_not_found: no existence
// leak precedes the visibility decision, and the row is read by the store's
// visibility query rather than filtered after the fact.
func (s *Server) showDeviceSandbox(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeySandboxRead)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	sandboxID := strings.TrimSpace(r.PathValue("sandboxId"))
	if sandboxID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sandbox id is required")
		return
	}
	caller, err := s.sandboxCaller(r, principal, tenantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	record, err := s.cfg.Identity.GetSandboxVisible(r.Context(), tenantID, sandboxID, caller)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	grants, err := s.cfg.Identity.ListSandboxGrants(r.Context(), tenantID, sandboxID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// Effective access is a Bot fact. A human/service account that holds
	// sandbox.manage administers the row, but it has no Bot principal to union:
	// the field stays empty rather than inventing owner access.
	effectiveAccess := ""
	if principal.BotID != "" {
		effectiveAccess, err = s.cfg.Identity.EffectiveSandboxAccess(r.Context(), tenantID, principal.BotID, sandboxID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandbox": deviceSandboxDetailView{
		SandboxID:     record.SandboxID,
		DeviceID:      record.DeviceID,
		ParentAddress: record.ParentAddress,
		OwnerBotID:    record.OwnerBotID,
		Access:        record.Access,
		// No address→profile binding exists in this slice (task 4.1). The field
		// is null; the address row's allow/deny lists are NOT republished as a
		// profile, because that would be a second policy representation.
		Profile:         nil,
		Grants:          deviceSandboxGrantsViewOf(grants),
		EffectiveAccess: effectiveAccess,
		CreatedAt:       record.CreatedAt.UTC(),
		UpdatedAt:       record.UpdatedAt.UTC(),
	}})
}

// createDeviceSandboxRequest is the POST body. Address and device are the
// identity; parent is empty only for the device root. OwnerBot is explicit
// because the store requires an owner and refuses an unknown Bot by name.
type createDeviceSandboxRequest struct {
	DeviceID      string `json:"deviceId"`
	Address       string `json:"address"`
	ParentAddress string `json:"parentAddress"`
	OwnerBotID    string `json:"ownerBotId"`
	Access        string `json:"access"`
}

func (s *Server) createDeviceSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxManage)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	var body createDeviceSandboxRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if deviceID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "deviceId is required")
		return
	}
	address := strings.TrimSpace(body.Address)
	if address == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "address is required")
		return
	}
	ownerBotID := strings.TrimSpace(body.OwnerBotID)
	if ownerBotID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "ownerBotId is required")
		return
	}
	record, err := s.cfg.Identity.CreateSandbox(r.Context(), store.SandboxRecord{
		TenantID:      tenantID,
		SandboxID:     address,
		DeviceID:      deviceID,
		ParentAddress: strings.TrimSpace(body.ParentAddress),
		OwnerBotID:    ownerBotID,
		Access:        body.Access,
	})
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"sandbox": deviceSandboxViewOf(record)})
}

func (s *Server) deleteDeviceSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxManage)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	sandboxID := strings.TrimSpace(r.PathValue("sandboxId"))
	if sandboxID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sandbox id is required")
		return
	}
	if err := s.cfg.Identity.DeleteSandbox(r.Context(), tenantID, sandboxID); err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxId": sandboxID, "removed": true})
}
