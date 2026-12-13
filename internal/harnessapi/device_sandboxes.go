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
	s.mux.HandleFunc("POST /v1/device-sandboxes", s.createDeviceSandbox)
	s.mux.HandleFunc("DELETE /v1/device-sandboxes/{sandboxId}", s.deleteDeviceSandbox)
}

func (s *Server) listDeviceSandboxes(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxRead)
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
	deviceID := strings.TrimSpace(r.URL.Query().Get("device"))
	records, err := s.cfg.Identity.ListSandboxes(r.Context(), tenantID, deviceID, limit)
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
