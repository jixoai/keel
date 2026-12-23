package harnessapi

// Operator BrowserPort journal read route (change keel-browser-port, design §1
// and task 3.3 follow-up).
//
// GET /v1/admin/browser-port/journal/{journalId} is the host admin surface an
// operator uses to read one unknown_outcome journal entry. It is not reachable
// with the sidecar secret: the deployment operator credential (KEEL_ADMIN_KEY
// Bearer, or the wired AdminKey seam) is required, exactly like the other
// /v1/admin/* operator routes. The tenant is the request's X-Tenant-ID (the
// edge injects it for the operator principal) or an explicit ?tenantId= UUID.
//
// The handler owns no journal logic: it authenticates the operator, resolves
// the tenant and calls Journal.ForOperator, which enforces tenant scoping,
// writes the operator-scoped browser_port.journal read audit row and refuses to
// return data when that audit row cannot be written. The response carries only
// the identifier/hash JournalEntry: never page content, form values, cookies,
// credentials or the service secret.

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
)

const browserPortJournalAdminRoute = "GET /v1/admin/browser-port/journal/{journalId}"

// BrowserPortJournalReader is the narrow operator read seam
// *browserport.Journal satisfies. Keeping it an interface here avoids importing
// the browserport package into api.go and keeps the Config surface explicit.
type BrowserPortJournalReader interface {
	ForOperator(ctx context.Context, tenantID, journalID string) (browserport.JournalEntry, error)
}

func (s *Server) registerBrowserPortJournalRoute() {
	s.mux.HandleFunc(browserPortJournalAdminRoute, s.getBrowserPortJournal)
}

// getBrowserPortJournal reads one tenant-scoped journal entry for an operator.
func (s *Server) getBrowserPortJournal(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminCredential(w, r) {
		return
	}
	journal := s.cfg.BrowserPortJournal
	if journal == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, "journal_unavailable",
			"the browser port journal is not wired in this deployment")
		return
	}
	tenantID, ok := s.browserPortJournalTenant(w, r)
	if !ok {
		return
	}
	journalID := strings.TrimSpace(r.PathValue("journalId"))
	if journalID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_journal_id", "journalId is required")
		return
	}
	entry, err := journal.ForOperator(r.Context(), tenantID.String(), journalID)
	if err != nil {
		switch {
		case errors.Is(err, browserport.ErrJournalNotFound):
			writeIdentityError(w, http.StatusNotFound, "not_found", "the journal entry was not found")
		case errors.Is(err, browserport.ErrJournalRequest):
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "the journal request is invalid")
		default:
			if s.cfg.Logger != nil {
				s.cfg.Logger.Warn("browser port journal operator read failed", "err", err, "tenantId", tenantID.String())
			}
			writeIdentityError(w, http.StatusServiceUnavailable, "journal_unavailable",
				"the browser port journal is unavailable")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"v":       1,
		"journal": entry,
	})
}

// browserPortJournalTenant resolves the tenant the operator names: the
// explicit ?tenantId= parameter wins, otherwise the request's X-Tenant-ID
// header (injected by the auth edge). An absent or malformed tenant fails
// closed instead of falling back to a default tenant.
func (s *Server) browserPortJournalTenant(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("tenantId"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
	}
	if raw == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_tenant_id", "tenantId is required")
		return uuid.Nil, false
	}
	tenantID, err := uuid.Parse(raw)
	if err != nil || tenantID == uuid.Nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_tenant_id", "tenantId must be a UUID")
		return uuid.Nil, false
	}
	return tenantID, true
}
