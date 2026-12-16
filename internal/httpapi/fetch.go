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

// URLFetchLimiter is the optional budget seam: a fetcher that can describe the
// limits it enforces implements it, and `keel serve` publishes them through
// /v1/capabilities (see cmd/keel/serve.go). A test fake without it keeps the
// capability bit false, which is the honest answer for a deployment that
// cannot state its numbers.
type URLFetchLimiter interface {
	Limits() fetchurl.Limits
}

const maxFetchRequestBody = 16 << 10

// Stable failure codes of POST /v1/files/fetch (issue #404).
//
// They are the discriminating contract: a client must be able to tell "the
// origin file is too big" from "this tenant is out of storage" without parsing
// prose, because the two 413s have opposite user remedies (compress vs
// delete/expand). The same holds for the three 400 classes (bad url / private
// address / redirect). Codes are additive; a rename is a breaking change.
const (
	codeFetchInvalidRequest = "invalid_request"
	codeFetchInvalidURL     = "invalid_url"
	codeFetchBlockedAddress = "address_blocked"
	codeFetchRedirect       = "redirect_not_allowed"
	codeFetchTooLarge       = "response_too_large"
	codeFetchStorageQuota   = "storage_quota"
	codeFetchUnsupported    = "unsupported_media"
	codeFetchBusy           = "fetch_busy"
	codeFetchRateLimited    = "fetch_rate_limited"
	codeFetchTimeout        = "fetch_timeout"
	codeFetchUpstream       = "upstream_fetch_failed"
	codeFetchInternal       = "fetch_failed"
)

type fetchURLRequest struct {
	URL string `json:"url"`
}

// fetchURL handles POST /v1/files/fetch: download a public https URL through
// the SSRF stack, store it as a tenant blob and return the fileId handle.
//
// Every failure carries `{error, code}`: the prose is for humans, the code is
// the contract (see the code constants above).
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
			writeErrCode(w, http.StatusRequestEntityTooLarge, codeFetchInvalidRequest, err)
			return
		}
		writeErrCode(w, http.StatusBadRequest, codeFetchInvalidRequest, err)
		return
	}
	if req.URL == "" {
		writeErrCode(w, http.StatusBadRequest, codeFetchInvalidRequest, errors.New("url is required"))
		return
	}
	result, err := s.cfg.URLFetch.Fetch(r.Context(), tenantID, req.URL)
	if err != nil {
		writeFetchURLError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// writeFetchURLError maps a fetch failure to (status, code). The status keeps
// the historical HTTP semantics; the code carries the distinction the status
// cannot (413 has two meanings, 400 has three).
func writeFetchURLError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fetchurl.ErrInvalidURL):
		writeErrCode(w, http.StatusBadRequest, codeFetchInvalidURL, err)
	case errors.Is(err, fetchurl.ErrBlockedAddress):
		writeErrCode(w, http.StatusBadRequest, codeFetchBlockedAddress, err)
	case errors.Is(err, fetchurl.ErrRedirect):
		writeErrCode(w, http.StatusBadRequest, codeFetchRedirect, err)
	case errors.Is(err, fetchurl.ErrTooLarge):
		writeErrCode(w, http.StatusRequestEntityTooLarge, codeFetchTooLarge, err)
	case errors.Is(err, quota.ErrStorageQuota):
		// Deliberately the same status as ErrTooLarge with a different code:
		// the bytes did not exceed the fetch budget, the tenant's stored bytes
		// hit its quota. A client that only sees 413 would tell the user to
		// compress a file that is already within limits.
		writeErrCode(w, http.StatusRequestEntityTooLarge, codeFetchStorageQuota, err)
	case errors.Is(err, fetchurl.ErrUnsupportedMedia):
		writeErrCode(w, http.StatusUnsupportedMediaType, codeFetchUnsupported, err)
	case errors.Is(err, fetchurl.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErrCode(w, http.StatusTooManyRequests, codeFetchBusy, err)
	case errors.Is(err, fetchurl.ErrRateLimited):
		w.Header().Set("Retry-After", "1")
		writeErrCode(w, http.StatusTooManyRequests, codeFetchRateLimited, err)
	case errors.Is(err, fetchurl.ErrTimeout):
		writeErrCode(w, http.StatusGatewayTimeout, codeFetchTimeout, err)
	case errors.Is(err, fetchurl.ErrUpstream):
		writeErrCode(w, http.StatusBadGateway, codeFetchUpstream, err)
	default:
		writeErrCode(w, http.StatusInternalServerError, codeFetchInternal, err)
	}
}
