// Bot/Session ↔ Sandbox association HTTP surface (change keel-work-ia,
// C.2/C.4 prerequisites).
//
// Six routes: list/add/remove for each of the two independent association
// tables. The grant routes take the tenant-level `sandbox.read` / `sandbox.manage`
// keys, not the project keys: a direct Bot grant is a Sandbox authorization
// fact, not project management. Project grants keep their own routes and keys.
//
// The Bot list is the effective set (project groups ∪ Bot extra grant ∪ device
// root owner-bot capability) with the contributing sources, because that is what
// the authorization panel renders. Adding/removing still edits only the Bot's
// own `bot_sandboxes` row. The Session list is the explicit selection with the
// effective access that made each row selectable; adding enforces that subset.

package harnessapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

type botSandboxView struct {
	SandboxID     string   `json:"sandboxId"`
	Access        string   `json:"access"`
	DeviceID      string   `json:"deviceId"`
	ParentAddress string   `json:"parentAddress"`
	OwnerBotID    string   `json:"ownerBotId"`
	Sources       []string `json:"sources"`
}

func botSandboxViewOf(record store.EffectiveBotSandboxRecord) botSandboxView {
	sources := record.Sources
	if sources == nil {
		sources = []string{}
	}
	return botSandboxView{
		SandboxID:     record.SandboxID,
		Access:        record.Access,
		DeviceID:      record.DeviceID,
		ParentAddress: record.ParentAddress,
		OwnerBotID:    record.OwnerBotID,
		Sources:       sources,
	}
}

type sessionSandboxView struct {
	SandboxID     string    `json:"sandboxId"`
	DeviceID      string    `json:"deviceId"`
	ParentAddress string    `json:"parentAddress"`
	OwnerBotID    string    `json:"ownerBotId"`
	Access        string    `json:"access"`
	Sources       []string  `json:"sources"`
	CreatedAt     time.Time `json:"createdAt"`
}

func sessionSandboxViewOf(record store.SessionSandboxRecord) sessionSandboxView {
	sources := record.Sources
	if sources == nil {
		sources = []string{}
	}
	return sessionSandboxView{
		SandboxID:     record.SandboxID,
		DeviceID:      record.DeviceID,
		ParentAddress: record.ParentAddress,
		OwnerBotID:    record.OwnerBotID,
		Access:        record.Access,
		Sources:       sources,
		CreatedAt:     record.CreatedAt.UTC(),
	}
}

func (s *Server) botSessionSandboxRoutes() {
	s.mux.HandleFunc("GET /v1/bots/{id}/sandboxes", s.listBotSandboxes)
	s.mux.HandleFunc("POST /v1/bots/{id}/sandboxes", s.addBotSandbox)
	s.mux.HandleFunc("DELETE /v1/bots/{id}/sandboxes/{sandboxId}", s.removeBotSandbox)
	s.mux.HandleFunc("GET /v1/sessions/{id}/sandboxes", s.listSessionSandboxes)
	s.mux.HandleFunc("POST /v1/sessions/{id}/sandboxes", s.addSessionSandbox)
	s.mux.HandleFunc("DELETE /v1/sessions/{id}/sandboxes/{sandboxId}", s.removeSessionSandbox)
}

func (s *Server) listBotSandboxes(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxRead)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "bot id is required")
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	records, err := s.cfg.Identity.ListEffectiveBotSandboxes(r.Context(), tenantID, botID, limit)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	views := make([]botSandboxView, 0, len(records))
	for _, record := range records {
		views = append(views, botSandboxViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxes": views})
}

func (s *Server) addBotSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxManage)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "bot id is required")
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
	created, err := s.cfg.Identity.AddBotSandbox(r.Context(), tenantID, botID, sandboxID, accessValue)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"botId": botID, "sandboxId": sandboxID,
		"access": accessValue, "created": created,
	})
}

func (s *Server) removeBotSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxManage)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	sandboxID := strings.TrimSpace(r.PathValue("sandboxId"))
	if botID == "" || sandboxID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "bot and sandbox id are required")
		return
	}
	if err := s.cfg.Identity.RemoveBotSandbox(r.Context(), tenantID, botID, sandboxID); err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"botId": botID, "sandboxId": sandboxID, "removed": true,
	})
}

func (s *Server) listSessionSandboxes(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxRead)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	records, err := s.cfg.Identity.ListSessionSandboxes(r.Context(), tenantID, sessionID, limit)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	views := make([]sessionSandboxView, 0, len(records))
	for _, record := range records {
		views = append(views, sessionSandboxViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxes": views})
}

func (s *Server) addSessionSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxManage)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	var body struct {
		SandboxID string `json:"sandboxId"`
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
	created, err := s.cfg.Identity.AddSessionSandbox(r.Context(), tenantID, sessionID, sandboxID)
	if err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"sessionId": sessionID.String(), "sandboxId": sandboxID, "created": created,
	})
}

func (s *Server) removeSessionSandbox(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeySandboxManage)
	if !ok {
		return
	}
	if s.cfg.Identity == nil {
		notWired(w, "sandbox storage is not wired in this deployment")
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	sandboxID := strings.TrimSpace(r.PathValue("sandboxId"))
	if sandboxID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sandbox id is required")
		return
	}
	if err := s.cfg.Identity.RemoveSessionSandbox(r.Context(), tenantID, sessionID, sandboxID); err != nil {
		writeSandboxStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": sessionID.String(), "sandboxId": sandboxID, "removed": true,
	})
}
