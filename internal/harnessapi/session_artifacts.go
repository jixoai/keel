package harnessapi

// Session artifact readback (issue #133, PR4).
//
// A media tool returns a durable layerfs reference (blobId "sha256:<hex>") in
// its tool result; the bytes stay in the content-addressed store. This route is
// the matching read: GET /v1/sessions/{id}/artifacts/{blobRef} answers the
// object only when the named tenant+session produced it and its layerfs
// retention still references it, with the MIME type the adapter declared when
// it stored the bytes. The route is a session.read resource read (the same
// relation as the neighboring file reads), so a foreign tenant/session answers
// 404/403 without leaking whether the blob exists.
//
// Range/HEAD behavior is net/http's ServeContent: single byte ranges
// (start-end, start-, -suffix) answer 206 with Content-Range; an unsatisfiable
// range answers 416 with Content-Range: bytes */size; a malformed range is also
// 416 (without that header). HEAD returns the same headers with no body.
// ServeContent streams the layerfs object (a bounded copy buffer); the handler
// never reads the file whole into memory.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/artifactstore"
)

// ErrArtifactNotFound is the honest 404 of the artifact route: the blob is not
// referenced by this session, or it has no readable metadata. A caller that
// cannot read the session sees the same answer.
var ErrArtifactNotFound = errors.New("harnessapi: artifact not found for this session")

// SessionArtifact is the open handle plus the metadata the route serves.
// artifactstore.Reader is the production implementation.
type SessionArtifact = artifactstore.SessionArtifact

// SessionArtifactReader opens one artifact for one session. The implementation
// must enforce the tenant+session ownership marker; the handler has already
// checked that the session exists in the caller's tenant. Nil answers 501 (the
// deployment has no layerfs artifact store).
type SessionArtifactReader interface {
	OpenSessionArtifact(ctx context.Context, tenantID, sessionID uuid.UUID, blobRef string) (SessionArtifact, error)
}

func (s *Server) sessionArtifactRoutes() {
	// GET also reaches HEAD in net/http's ServeMux, but the route matrix
	// contract is bidirectional (the drift test rejects a declared route the
	// mux does not register), so HEAD is registered explicitly with the same
	// handler. ServeContent omits the body while keeping the headers.
	s.mux.HandleFunc("GET /v1/sessions/{id}/artifacts/{blobRef}", s.readSessionArtifact)
	s.mux.HandleFunc("HEAD /v1/sessions/{id}/artifacts/{blobRef}", s.readSessionArtifact)
}

// readSessionArtifact streams one artifact the session references.
func (s *Server) readSessionArtifact(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.SessionArtifacts == nil {
		notWired(w, "the session artifact reader is not wired in this deployment")
		return
	}
	// The tenant/session lookup is the isolation boundary: a foreign or missing
	// session is the same 404 the neighboring session reads answer, before any
	// blob reference is examined.
	if !s.requireSession(w, r, tenantID, sessionID) {
		return
	}
	artifact, err := s.cfg.SessionArtifacts.OpenSessionArtifact(r.Context(), tenantID, sessionID, r.PathValue("blobRef"))
	if err != nil {
		s.writeArtifactError(w, err)
		return
	}
	if artifact.Content == nil {
		s.cfg.Logger.Error("session artifact reader returned no content handle", "session", sessionID)
		writeErr(w, http.StatusInternalServerError, errors.New("the artifact could not be read"))
		return
	}
	defer func() { _ = artifact.Content.Close() }()

	header := w.Header()
	// The adapter's declared MIME is the only Content-Type source. The reader
	// refuses a missing/invalid/non-media type, so this cannot fall back to
	// sniffing the bytes.
	header.Set("Content-Type", artifact.Mime)
	// The bytes are provider-influenced; do not let a browser re-interpret them
	// as an active type, and keep a document-navigated SVG/HTML-shaped payload
	// from running script.
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// The response is private and may be stored, but no-cache forces
	// revalidation on every reuse. The representation ETag below then decides
	// 304 vs 200, so a metadata change cannot be masked by a still-fresh cache
	// entry.
	header.Set("Cache-Control", "private, no-cache")
	if artifact.ETag != "" {
		// Representation-level strong validator (owner + blob + canonical MIME
		// + size), not the bare blob id: identical bytes with different metadata
		// are different representations.
		header.Set("ETag", artifact.ETag)
	}
	// ServeContent streams (bounded buffer), handles Range/206/Content-Range,
	// 416 for an unsatisfiable range, and HEAD with no body. A zero modtime
	// omits Last-Modified (CAS mtimes are not artifact facts).
	http.ServeContent(w, r, "", time.Time{}, artifact.Content)
}

// writeArtifactError maps the artifact store's typed failures to the product
// API. Internal I/O/corruption details are logged, never returned: a caller
// only learns "not readable" or "the request shape is wrong".
func (s *Server) writeArtifactError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, artifactstore.ErrInvalidBlobRef):
		writeErr(w, http.StatusBadRequest, errors.New("artifact reference must be sha256:<64 hex>"))
	case errors.Is(err, artifactstore.ErrNotFound):
		writeErr(w, http.StatusNotFound, ErrArtifactNotFound)
	default:
		s.cfg.Logger.Error("read session artifact", "err", err)
		writeErr(w, http.StatusInternalServerError, errors.New("the artifact could not be read"))
	}
}
