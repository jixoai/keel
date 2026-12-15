package harnessapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jixoai/keel/internal/modelcfg"
)

// ModelCatalog is the product-layer seam between HarnessAPI and the resolved
// provider configuration (internal/modelcfg). The implementation lives in the
// hosting process (cmd/keel), so this package never depends on the service
// assembly. Both projections MUST come from the same resolution, or the
// settings view and the picker list drift apart.
type ModelCatalog interface {
	// ProviderViews returns the resolved provider settings for visible
	// providers only (a hidden provider is not part of the API surface). Every
	// visible provider keeps all of its member models, including incomplete or
	// disabled ones — the settings view is where their issues are read. A
	// provider whose credential this process cannot resolve stays visible with
	// an issue; only the picker list drops it.
	ProviderViews() []modelcfg.ProviderView
	// ModelViews returns the flat registry list of the models of visible
	// providers whose credential this process can resolve (the executable
	// registry projection). It includes complete, enabled models that are not
	// session-selectable — a decision model is a capability endpoint and carries
	// selectable=false — so the settings view can list it with its issue; the
	// picker is the client's `selectable !== false` filter.
	ModelViews() []modelcfg.ModelView
	// ResolutionIssues reports resolution-level diagnostics that no single
	// provider view can carry (an empty resolution, every provider hidden).
	ResolutionIssues() []modelcfg.Issue
	// DefaultSelection is the current generation's default selection — the
	// model a run that carries no selection of its own resolves. It is the
	// document's declared default (zero when it names none), reported by the
	// settings read view so a client can show the effective default even when
	// the deployment document itself is empty.
	DefaultSelection() modelcfg.Selection
}

// ProviderProber is the optional health-probe seam behind
// POST /v1/providers/{id}/test. The implementation lives in the hosting
// process, where the provider's credential can be resolved: the CLI never
// receives (or sends) a credential value.
//
// found is false when no visible provider of the current resolution carries
// the id. err is reserved for a probe that could not run at all; a probe that
// ran and failed is a successful call with OK=false, because the CLI renders
// the measured state instead of an opaque server error.
type ProviderProber interface {
	ProbeProvider(ctx context.Context, providerID string) (probe modelcfg.ProviderProbe, found bool, err error)
}

// providersResponse is the GET /v1/providers body. Top-level issues report
// resolution-level diagnostics; per-provider and per-model issues travel
// inside their views.
type providersResponse struct {
	Providers []modelcfg.ProviderView `json:"providers"`
	Issues    []modelcfg.Issue        `json:"issues"`
}

// modelsResponse is the GET /v1/models body.
type modelsResponse struct {
	Models []modelcfg.ModelView `json:"models"`
	Issues []modelcfg.Issue     `json:"issues"`
	// Enforcement says which published capability facts the server actually
	// enforces. A client MUST NOT promise behaviour from a declared fact alone:
	// v1 enforces the tool gate (a model declaring supportsToolCall=false never
	// receives tools) and the media gate (attachment dispatch reads the model's
	// declared inputFormat; a model that declares no modality is treated as
	// text-only). Keeping the answer in the response means a client reads it
	// instead of assuming it.
	Enforcement capabilityEnforcement `json:"enforcement"`
	// Taxonomy is the provider-taxonomy vocabulary (issue #372): the seven kinds
	// with their subcategories, each marked first-class or deferred, plus the
	// family-token derivation table. A client MUST render its kind picker from
	// this value rather than a hard-coded list, so adding a subcategory does not
	// require a UI release.
	Taxonomy modelcfg.TaxonomyVocabulary `json:"taxonomy"`
}

// capabilityEnforcement is the enforcement ledger of the published capabilities.
type capabilityEnforcement struct {
	ToolCall bool `json:"toolCall"`
	Media    bool `json:"media"`
}

// noProvidersIssue is the resolution-level diagnostic of a deployment with no
// provider configuration at all (an empty or builtin-less resolution): an
// empty list without a reason would look like a client bug. A resolution whose
// diagnostics the catalog supplied (for example every provider hidden) uses
// those instead, so the two cases never read alike.
func noProvidersIssue() modelcfg.Issue {
	return modelcfg.Issue{Field: "providers", Message: "no provider configuration is loaded"}
}

// resolutionIssues is the settings/list diagnostic set: the catalog's own
// resolution-level issues, with the generic "nothing loaded" message only when
// it explains an empty provider list.
func resolutionIssues(catalog ModelCatalog, providers []modelcfg.ProviderView) []modelcfg.Issue {
	issues := append([]modelcfg.Issue{}, catalog.ResolutionIssues()...)
	if len(providers) == 0 && len(issues) == 0 {
		issues = append(issues, noProvidersIssue())
	}
	if issues == nil {
		issues = []modelcfg.Issue{}
	}
	return issues
}

// notWired answers 501 in the shape the cancel seam established: the endpoint
// exists, but this deployment did not wire the capability. message is the
// complete error sentence.
func notWired(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusNotImplemented, map[string]any{
		"error":  message,
		"status": "not_wired",
	})
}

// visibleProviderViews drops hidden providers. The catalog contract already
// excludes them; the filter is repeated here so the response is correct no
// matter which side of the seam made the mistake (a hidden provider leaking
// into a settings response is a credential/inventory leak, not a cosmetic
// one).
func visibleProviderViews(views []modelcfg.ProviderView) []modelcfg.ProviderView {
	out := make([]modelcfg.ProviderView, 0, len(views))
	for _, view := range views {
		if view.Visibility == modelcfg.VisibilityHidden {
			continue
		}
		out = append(out, view)
	}
	return out
}

// catalog resolves the model catalog the registry endpoints read: ModelsLive
// wins when set — it re-reads the runtime's current generation on every call,
// so a settings write is visible without a restart — and Models is the static
// seam used by tests and embedded hosts. A nil result means this deployment has
// no provider configuration capability to report, which the endpoints answer
// with 501 rather than an empty list.
func (s *Server) catalog() ModelCatalog {
	if s.cfg.ModelsLive != nil {
		return s.cfg.ModelsLive()
	}
	return s.cfg.Models
}

// listProviders implements GET /v1/providers: the resolved settings view
// (Effective configurations, issues, executable/selectable flags). It is not a
// picker projection — incomplete and disabled entries stay visible with their
// issues so an operator can see why something cannot be chosen.
func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	catalog := s.catalog()
	if catalog == nil {
		notWired(w, "provider settings are not wired")
		return
	}
	providers := visibleProviderViews(catalog.ProviderViews())
	writeJSON(w, http.StatusOK, providersResponse{
		Providers: providers,
		Issues:    resolutionIssues(catalog, providers),
	})
}

// listModels implements GET /v1/models: the flat model registry a client
// consumes, derived from the same resolution as /v1/providers. Selectability is
// the seam's business (complete + enabled + usable provider + a session-capable
// family); this handler only enforces the visibility boundary, so a model of a
// hidden provider can never be picked. Non-selectable rows travel on purpose —
// a decision model is executable yet opens no session surface — and the client
// filters them out of the picker while the settings view renders them with
// their issues.
func (s *Server) listModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	catalog := s.catalog()
	if catalog == nil {
		notWired(w, "model listing is not wired")
		return
	}
	providers := visibleProviderViews(catalog.ProviderViews())
	visible := make(map[string]struct{}, len(providers))
	for _, view := range providers {
		visible[view.ProviderID] = struct{}{}
	}
	all := catalog.ModelViews()
	models := make([]modelcfg.ModelView, 0, len(all))
	for _, model := range all {
		if _, ok := visible[model.ProviderID]; !ok {
			continue
		}
		models = append(models, model)
	}
	writeJSON(w, http.StatusOK, modelsResponse{
		Models: models,
		Issues: resolutionIssues(catalog, providers),
		// v1: both gates are enforced — tools by the runtime, media by the
		// attachment dispatch (inputFormat decides whether a reference becomes a
		// native part or text; an undeclared model is text-only).
		Enforcement: capabilityEnforcement{ToolCall: true, Media: true},
		// The provider taxonomy vocabulary (issue #372) is published here so a
		// client renders the kind/subcategory picker from data instead of
		// hard-coding the list. Every resolved provider and model already carries
		// its own taxonomy block; this is the vocabulary those blocks draw from.
		Taxonomy: modelcfg.PublishTaxonomy(),
	})
}

// testProvider implements POST /v1/providers/{id}/test: a real but minimal
// upstream request through the hosting process's own credential resolution.
// The handler is a thin shape: a provider that ran and failed still answers
// 200 with OK=false (the CLI renders the measured state and exits nonzero), so
// "needs auth" never masquerades as a server bug.
func (s *Server) testProvider(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	if s.cfg.ProviderProber == nil {
		notWired(w, "provider probes are not wired")
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	if providerID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("provider id is required"))
		return
	}
	probe, found, err := s.cfg.ProviderProber.ProbeProvider(r.Context(), providerID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, fmt.Errorf("provider %q is not served by this deployment", providerID))
		return
	}
	writeJSON(w, http.StatusOK, probe)
}
