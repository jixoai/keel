package harnessapi

// Durable plugin action API (change keel-plugin-runtime, task 3.1):
//
//	POST /v1/plugins/{id}/actions          enqueue a mutating action
//	GET  /v1/plugin-actions/{task}         read task state/result
//	POST /v1/plugin-actions/{task}/resolve settle an unknown task
//
// The routes never execute the action inline. Enqueue persists a task, status
// reads it, and resolve asks the plugin for its stored outcome. The tenant is
// the request identity (X-Tenant-ID injected by the auth edge); a body field
// can never select another tenant. Access is owner-level: plugin.invoke at
// tenant scope for the two writes, plugin.read for the status read.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginaction"
)

// PluginActionService is the durable action surface the host wires.
// *pluginaction.Service satisfies it.
type PluginActionService interface {
	TenantID() uuid.UUID
	Enqueue(ctx context.Context, req pluginaction.EnqueueRequest) (pluginaction.Task, bool, error)
	Status(ctx context.Context, taskID uuid.UUID) (pluginaction.Task, error)
	Resolve(ctx context.Context, taskID uuid.UUID) (pluginaction.Task, error)
}

// maxPluginActionBody bounds the JSON envelope above the task payload limit.
const maxPluginActionBody = pluginaction.MaxPayloadBytes + (64 << 10)

func (s *Server) pluginActionRoutes() {
	s.mux.HandleFunc("POST /v1/plugins/{id}/actions", s.enqueuePluginAction)
	s.mux.HandleFunc("GET /v1/plugin-actions/{task}", s.pluginActionStatus)
	s.mux.HandleFunc("POST /v1/plugin-actions/{task}/resolve", s.resolvePluginAction)
}

type pluginActionEnqueueRequest struct {
	Method         string          `json:"method"`
	Capability     string          `json:"capability,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
	RetrySafe      bool            `json:"retrySafe,omitempty"`
}

func (s *Server) enqueuePluginAction(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if !s.pluginActionTenant(w, tenantID) {
		return
	}
	pluginID := strings.TrimSpace(r.PathValue("id"))
	if pluginID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("plugin id is required"))
		return
	}
	var body pluginActionEnqueueRequest
	if err := decodeBody(w, r, maxPluginActionBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	task, created, err := s.cfg.PluginActions.Enqueue(r.Context(), pluginaction.EnqueueRequest{
		PluginID: pluginID, Method: body.Method, Capability: body.Capability,
		Payload: body.Payload, IdempotencyKey: body.IdempotencyKey, RetrySafe: body.RetrySafe,
	})
	if err != nil {
		writePluginActionError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusAccepted
	}
	writeJSON(w, status, pluginaction.TaskJSON(task))
}

func (s *Server) pluginActionStatus(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if !s.pluginActionTenant(w, tenantID) {
		return
	}
	taskID, ok := pluginActionID(w, r)
	if !ok {
		return
	}
	task, err := s.cfg.PluginActions.Status(r.Context(), taskID)
	if err != nil {
		writePluginActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pluginaction.TaskJSON(task))
}

func (s *Server) resolvePluginAction(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if !s.pluginActionTenant(w, tenantID) {
		return
	}
	taskID, ok := pluginActionID(w, r)
	if !ok {
		return
	}
	task, err := s.cfg.PluginActions.Resolve(r.Context(), taskID)
	if err != nil {
		if errors.Is(err, pluginaction.ErrOutcomeUnknown) {
			// The plugin still cannot classify the outcome. The task stays
			// unknown; 202 is the honest "accepted, not settled yet".
			body := pluginaction.TaskJSON(task)
			body["outcomeUnknown"] = true
			writeJSON(w, http.StatusAccepted, body)
			return
		}
		writePluginActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pluginaction.TaskJSON(task))
}

func (s *Server) pluginActionTenant(w http.ResponseWriter, tenantID uuid.UUID) bool {
	if s.cfg.PluginActions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("plugin actions are not wired"))
		return false
	}
	if tenantID != s.cfg.PluginActions.TenantID() {
		// The service is bound to one tenant; another tenant's task would be a
		// cross-tenant read/write.
		writeErr(w, http.StatusNotFound, errors.New("plugin actions are not available for this tenant"))
		return false
	}
	return true
}

func pluginActionID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("task")))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("task id must be a UUID"))
		return uuid.Nil, false
	}
	return taskID, true
}

func writePluginActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, pluginaction.ErrUnknownPlugin):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, pluginaction.ErrTaskNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, pluginaction.ErrCapabilityNotDeclared):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, pluginaction.ErrInvalidTask):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, pluginaction.ErrPayloadTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err)
	case errors.Is(err, pluginaction.ErrIdempotencyConflict):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, pluginaction.ErrNotResolvable):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, pluginaction.ErrPluginUnavailable):
		writeErr(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, pluginaction.ErrOutcomeUnknown):
		writeErr(w, http.StatusServiceUnavailable, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
