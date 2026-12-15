package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/fetchurl"
	"github.com/jixoai/keel/internal/quota"
)

// URLFetcher is the server-side URL fetch seam behind POST /v1/files/fetch.
// *fetchurl.Service satisfies it. Nil answers 501.
type URLFetcher interface {
	Fetch(ctx context.Context, tenantID uuid.UUID, rawURL string) (fetchurl.Result, error)
}

const maxFetchRequestBody = 16 << 10

type fetchURLRequest struct {
	URL string `json:"url"`
}

// fetchURL handles POST /v1/files/fetch: download a public https URL through
// the SSRF stack, store it as a tenant blob and return the fileId handle.
func (s *Server) fetchURL(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, errors.New("X-Tenant-ID is required"))
		return
	}
	if s.cfg.URLFetch == nil {
		writeErr(w, http.StatusNotImplemented, errors.New("the url fetch capability is not wired in this deployment"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFetchRequestBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req fetchURLRequest
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErr(w, http.StatusRequestEntityTooLarge, errors.New("request body is too large"))
			return
		}
		writeErr(w, http.StatusBadRequest, errors.New("request body must be {\"url\":\"https://...\"}"))
		return
	}
	if req.URL == "" {
		writeErr(w, http.StatusBadRequest, errors.New("url is required"))
		return
	}
	result, err := s.cfg.URLFetch.Fetch(r.Context(), tenantID, req.URL)
	if err != nil {
		writeFetchURLError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func writeFetchURLError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fetchurl.ErrInvalidURL),
		errors.Is(err, fetchurl.ErrBlockedAddress),
		errors.Is(err, fetchurl.ErrRedirect):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, fetchurl.ErrTooLarge),
		errors.Is(err, quota.ErrStorageQuota):
		writeErr(w, http.StatusRequestEntityTooLarge, err)
	case errors.Is(err, fetchurl.ErrUnsupportedMedia):
		writeErr(w, http.StatusUnsupportedMediaType, err)
	case errors.Is(err, fetchurl.ErrBusy),
		errors.Is(err, fetchurl.ErrRateLimited):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, err)
	case errors.Is(err, fetchurl.ErrTimeout):
		writeErr(w, http.StatusGatewayTimeout, err)
	case errors.Is(err, fetchurl.ErrUpstream):
		writeErr(w, http.StatusBadGateway, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
