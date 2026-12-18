package httpapi

// External media job API (jixoai/keel#487).
//
// The first version is deliberately video-only: submit returns a job handle,
// the caller polls the status route, and the worker executes the existing
// video_generate tool with the job's durable (tenant, session, jobId) scope.
// Jobs are persisted by internal/mediajobs before the request returns; this
// file is a thin wire adapter and owns no job state.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/mediajobs"
)

// MediaJobService is the runtime seam behind the external job routes.
type MediaJobService interface {
	Submit(ctx context.Context, tenant string, request mediajobs.SubmitRequest) (mediajobs.Job, error)
	Get(ctx context.Context, tenant, jobID string) (mediajobs.Job, error)
	Cancel(ctx context.Context, tenant, jobID string) (mediajobs.Job, error)
}

func (s *Server) registerMediaJobRoutes() {
	s.mux.HandleFunc("POST /v1/media/jobs", s.submitMediaJob)
	s.mux.HandleFunc("GET /v1/media/jobs/{id}", s.getMediaJob)
	s.mux.HandleFunc("POST /v1/media/jobs/{id}/cancel", s.cancelMediaJob)
}

// mediaJobTenant applies the media surface tenant contract: the header must be
// a UUID (tenantFrom parses it), and a missing header is 401 before any job
// path is touched.
func mediaJobTenant(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	tenant, ok := tenantFrom(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, errors.New("X-Tenant-ID is required"))
		return uuid.Nil, false
	}
	return tenant, true
}

func (s *Server) submitMediaJob(w http.ResponseWriter, r *http.Request) {
	tenant, ok := mediaJobTenant(w, r)
	if !ok {
		return
	}
	if s.cfg.MediaJobs == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "media_jobs_unavailable",
			errors.New("the media job service is not wired in this deployment"))
		return
	}
	var body mediajobs.SubmitRequest
	if err := decodeBody(w, r, mediaMaxBody, &body); err != nil {
		writeErrCode(w, http.StatusBadRequest, "invalid_arguments", err)
		return
	}
	job, err := s.cfg.MediaJobs.Submit(r.Context(), tenant.String(), body)
	if err != nil {
		writeMediaJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, mediaJobSubmitResponse{
		JobID:     job.ID,
		Kind:      job.Kind,
		Status:    job.Status,
		CreatedAt: job.CreatedAt,
	})
}

func (s *Server) getMediaJob(w http.ResponseWriter, r *http.Request) {
	tenant, ok := mediaJobTenant(w, r)
	if !ok {
		return
	}
	if s.cfg.MediaJobs == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "media_jobs_unavailable",
			errors.New("the media job service is not wired in this deployment"))
		return
	}
	job, err := s.cfg.MediaJobs.Get(r.Context(), tenant.String(), r.PathValue("id"))
	if err != nil {
		writeMediaJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mediaJobResponseFor(job))
}

func (s *Server) cancelMediaJob(w http.ResponseWriter, r *http.Request) {
	tenant, ok := mediaJobTenant(w, r)
	if !ok {
		return
	}
	if s.cfg.MediaJobs == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "media_jobs_unavailable",
			errors.New("the media job service is not wired in this deployment"))
		return
	}
	job, err := s.cfg.MediaJobs.Cancel(r.Context(), tenant.String(), r.PathValue("id"))
	if err != nil {
		writeMediaJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mediaJobResponseFor(job))
}

// writeMediaJobError maps the service's stable sentinels to the API contract.
// Provider messages are already sanitized by mediaadapter; writeErrCode runs
// the final credential-shape redaction.
func writeMediaJobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, mediajobs.ErrUnsupportedKind):
		writeErrCode(w, http.StatusBadRequest, "unsupported_kind", err)
	case errors.Is(err, mediajobs.ErrInvalidInput):
		writeErrCode(w, http.StatusBadRequest, "invalid_arguments", err)
	case errors.Is(err, mediajobs.ErrNotFound):
		writeErrCode(w, http.StatusNotFound, "job_not_found", errors.New("media job not found"))
	case errors.Is(err, mediajobs.ErrNotCancellable):
		writeErrCode(w, http.StatusConflict, "cancel_not_supported",
			errors.New("a running media job cannot be cancelled; the provider has no cancel API"))
	case errors.Is(err, mediajobs.ErrTenantNotServed):
		writeErrCode(w, http.StatusForbidden, "tenant_not_served",
			errors.New("this instance does not serve the requested tenant"))
	default:
		writeErrCode(w, http.StatusInternalServerError, "media_job_failed",
			errors.New("the media job could not be completed"))
	}
}

type mediaJobSubmitResponse struct {
	JobID     string    `json:"jobId"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

type mediaJobResponse struct {
	JobID     string                  `json:"jobId"`
	Kind      string                  `json:"kind"`
	Status    string                  `json:"status"`
	Model     string                  `json:"model,omitempty"`
	Usage     *mediaadapter.Usage     `json:"usage,omitempty"`
	Artifacts []mediaadapter.Artifact `json:"artifacts"`
	Error     *mediajobs.Error        `json:"error,omitempty"`
	CreatedAt time.Time               `json:"createdAt"`
	UpdatedAt time.Time               `json:"updatedAt"`
}

func mediaJobResponseFor(job mediajobs.Job) mediaJobResponse {
	artifacts := job.Artifacts
	if artifacts == nil {
		artifacts = []mediaadapter.Artifact{}
	}
	return mediaJobResponse{
		JobID:     job.ID,
		Kind:      job.Kind,
		Status:    job.Status,
		Model:     job.Model,
		Usage:     job.Usage,
		Artifacts: artifacts,
		Error:     job.Error,
		CreatedAt: job.CreatedAt,
		UpdatedAt: job.UpdatedAt,
	}
}
