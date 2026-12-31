// The local self-update surface (Settings → About → 更新).
//
// All routes are behind the accessgate permission matrix (update.read /
// update.manage) and the same auth edge as every other /v1 route. The service
// is wired only for the local product (`keel start` / a local-only `keel
// serve`); a multi-tenant deployment answers 501 rather than letting a tenant
// administrator replace the host binary.
package harnessapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/jixoai/keel/internal/selfupdate"
)

// UpdateService is the self-update state machine the host wires for the local
// product. Nil keeps the routes registered and answering 501.
type UpdateService interface {
	Status() selfupdate.Status
	Check(ctx context.Context) (selfupdate.Status, error)
	Apply(ctx context.Context) (selfupdate.Status, error)
	SaveSettings(settings selfupdate.Settings) (selfupdate.Status, error)
	Settings() selfupdate.Settings
}

func (s *Server) updateRoutes() {
	s.mux.HandleFunc("GET /v1/settings/update", s.getUpdateStatus)
	// The progress read is the same bounded snapshot: a client polls this
	// while a download runs instead of holding an SSE stream open for a
	// short-lived, single-user operation.
	s.mux.HandleFunc("GET /v1/settings/update/progress", s.getUpdateStatus)
	s.mux.HandleFunc("POST /v1/settings/update/check", s.checkUpdate)
	s.mux.HandleFunc("POST /v1/settings/update/apply", s.applyUpdate)
	s.mux.HandleFunc("PUT /v1/settings/update/settings", s.putUpdateSettings)
}

func (s *Server) updateService(w http.ResponseWriter) (UpdateService, bool) {
	if s.cfg.Updates == nil {
		writeErr(w, http.StatusNotImplemented, errors.New("self-update is not wired in this deployment"))
		return nil, false
	}
	return s.cfg.Updates, true
}

func (s *Server) getUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	service, ok := s.updateService(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, service.Status())
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	service, ok := s.updateService(w)
	if !ok {
		return
	}
	status, err := service.Check(r.Context())
	if err != nil {
		if errors.Is(err, selfupdate.ErrBusy) {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) applyUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	service, ok := s.updateService(w)
	if !ok {
		return
	}
	status, err := service.Apply(r.Context())
	if err != nil {
		if errors.Is(err, selfupdate.ErrBusy) {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) putUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	service, ok := s.updateService(w)
	if !ok {
		return
	}
	var body struct {
		MirrorURL   *string `json:"mirrorUrl"`
		ManifestURL *string `json:"manifestUrl"`
		Channel     *string `json:"channel"`
	}
	if err := decodeBody(w, r, 64<<10, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	settings := service.Settings()
	if body.MirrorURL != nil {
		settings.MirrorURL = *body.MirrorURL
	}
	if body.ManifestURL != nil {
		settings.ManifestURL = *body.ManifestURL
	}
	if body.Channel != nil {
		settings.Channel = *body.Channel
	}
	if err := settings.Validate(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	status, err := service.SaveSettings(settings)
	if err != nil {
		if errors.Is(err, selfupdate.ErrBusy) {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}
