// Project ↔ Sandbox grant HTTP surface (change keel-work-ia, B.4).
//
// Three routes only: list, add and remove a grant. A grant is an authorization
// group for the project's member Bots; it never owns the Sandbox and never
// derives Bot or Session rows. The Bot/Session association endpoints live in
// bot_session_sandboxes.go and write only their own tables.
package harnessapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

type projectSandboxView struct {
	SandboxID     string    `json:"sandboxId"`
	Access        string    `json:"access"`
	DeviceID      string    `json:"deviceId"`
	ParentAddress string    `json:"parentAddress"`
	OwnerBotID    string    `json:"ownerBotId"`
	CreatedAt     time.Time `json:"createdAt"`
}

func projectSandboxViewOf(record store.ProjectSandboxRecord) projectSandboxView {
	return projectSandboxView{
		SandboxID:     record.SandboxID,
		Access:        record.Access,
		DeviceID:      record.DeviceID,
		ParentAddress: record.ParentAddress,
		OwnerBotID:    record.OwnerBotID,
		CreatedAt:     record.CreatedAt.UTC(),
	}
}

func (s *Server) projectSandboxRoutes() {
	s.mux.HandleFunc("GET /v1/projects/{id}/sandboxes", s.listProjectSandboxes)
	s.mux.HandleFunc("POST /v1/projects/{id}/sandboxes", s.addProjectSandbox)
	s.mux.HandleFunc("DELETE /v1/projects/{id}/sandboxes/{sandboxId}", s.removeProjectSandbox)
}

// writeSandboxStoreError maps the device/sandbox store sentinels onto stable
// codes. The CLI slice reuses these names, so a code is part of the contract and
// not a convenient string.
func writeSandboxStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrProjectNotFound):
		writeIdentityError(w, http.StatusNotFound, "project_not_found", "project not found")
	case errors.Is(err, store.ErrSandboxNotFound):
		writeIdentityError(w, http.StatusNotFound, "sandbox_not_found", "sandbox not found")
	case errors.Is(err, store.ErrProjectSandboxNotFound):
		writeIdentityError(w, http.StatusNotFound, "project_sandbox_not_found", "sandbox is not granted to the project")
	case errors.Is(err, store.ErrBotNotFound):
		writeIdentityError(w, http.StatusNotFound, "bot_not_found", "bot not found")
	case errors.Is(err, store.ErrSessionNotFound):
		writeIdentityError(w, http.StatusNotFound, "session_not_found", "session not found")
	case errors.Is(err, store.ErrBotSandboxNotFound):
		writeIdentityError(w, http.StatusNotFound, "bot_sandbox_not_found", "sandbox is not granted to the bot")
	case errors.Is(err, store.ErrSessionSandboxNotFound):
		writeIdentityError(w, http.StatusNotFound, "session_sandbox_not_found", "sandbox is not selected for the session")
	case errors.Is(err, store.ErrSandboxNotAuthorized):
		writeIdentityError(w, http.StatusForbidden, "sandbox_not_authorized", err.Error())
	case errors.Is(err, store.ErrDeviceNotFound):
		writeIdentityError(w, http.StatusNotFound, "device_not_found", "device not found")
	case errors.Is(err, store.ErrSandboxExists):
		writeIdentityError(w, http.StatusConflict, "sandbox_exists", "a sandbox with this address already exists")
	case errors.Is(err, store.ErrSandboxParentNotFound):
		writeIdentityError(w, http.StatusNotFound, "sandbox_parent_not_found", "parent sandbox not found")
	case errors.Is(err, store.ErrSandboxParentCycle):
		writeIdentityError(w, http.StatusConflict, "sandbox_parent_cycle", "sandbox parent chain contains a cycle")
	case errors.Is(err, store.ErrSandboxParentNotDevice):
		writeIdentityError(w, http.StatusConflict, "sandbox_parent_not_device", "sandbox parent chain does not reach the device root")
	case errors.Is(err, store.ErrSandboxDeviceMismatch):
		writeIdentityError(w, http.StatusConflict, "sandbox_device_mismatch", "sandbox parent belongs to a different device")
	case errors.Is(err, store.ErrSandboxHasChildren):
		writeIdentityError(w, http.StatusConflict, "sandbox_has_children", err.Error())
	case errors.Is(err, store.ErrSandboxInUse):
		writeIdentityError(w, http.StatusConflict, "sandbox_in_use", err.Error())
	case errors.Is(err, store.ErrSandboxDeviceRoot):
		writeIdentityError(w, http.StatusConflict, "sandbox_device_root", err.Error())
	case errors.Is(err, store.ErrDeviceHasSandboxes):
		// One code for the device-dependency refusal, whether it came from the
		// device route or a store path that shares the sentinel (issue #252).
		writeIdentityError(w, http.StatusConflict, "device_has_dependencies", err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) listProjectSandboxes(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectRead)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	records, err := s.cfg.Identity.ListProjectSandboxes(r.Context(), tenantID, projectID, limit)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	views := make([]projectSandboxView, 0, len(records))
	for _, record := range records {
		views = append(views, projectSandboxViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxes": views})
}

func (s *Server) addProjectSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		SandboxID string `json:"sandboxId"`
		Access    string `json:"access"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sandboxID := strings.TrimSpace(body.SandboxID)
	if sandboxID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sandboxId is required")
		return
	}
	accessValue, err := store.NormalizeSandboxAccess(body.Access)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	created, err := s.cfg.Identity.AddProjectSandbox(r.Context(), tenantID, projectID, sandboxID, accessValue)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"projectId": projectID.String(), "sandboxId": sandboxID,
		"access": accessValue, "created": created,
	})
}

func (s *Server) removeProjectSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	sandboxID := strings.TrimSpace(r.PathValue("sandboxId"))
	if sandboxID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sandbox id is required")
		return
	}
	if err := s.cfg.Identity.RemoveProjectSandbox(r.Context(), tenantID, projectID, sandboxID); err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{
		"projectId": projectID.String(), "sandboxId": sandboxID, "removed": true,
	})
}
