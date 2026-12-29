package harnessapi

// The product's settings surface (change keel-model-settings): the tenant's
// model configuration write path, its secret storage and the plugin inventory.
// It is deliberately separate from the workspace routes (sessions, chat,
// decisions) — settings is its own page in the client, and its endpoints are
// their own /v1/settings/* subtree here.
//
// Tenant scoping: every route reads the tenant from the session middleware's
// injected X-Tenant-ID. No route accepts a tenant id from a body or a query,
// and a body that carries one is refused rather than stored.
//
// Credential discipline: a stored secret value is never echoed, never logged
// and never part of an error. The model write path only ever reports field
// paths and messages; the secret list only reports names and timestamps.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

// Model settings sources: where the effective models document comes from.
const (
	modelSettingsSourceStored     = "stored"
	modelSettingsSourceDeployment = "deployment"
)

// secretNamePattern is the secret name grammar, kept identical to the one a
// models document can reference (`secret:NAME` in modelcfg). A wider grammar
// would let the settings surface store a secret that no provider can ever
// reference — a footgun the API refuses instead of documenting.
var secretNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// providerIDPattern is the direct-credential route's own provider-id grammar:
// one to 128 characters of letters, digits, '.', '_' or '-', starting with an
// alphanumeric. It is deliberately narrower than the models document's
// identifier grammar (modelcfg.validateIdentifier: any non-whitespace token),
// because the route derives a tenant-secret name from the id and a secret name
// is a closed, referencable grammar. A document id outside this shape is a
// valid provider identity but cannot use the paste-a-key convenience.
var providerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ModelSettingsStore is the persistence seam of the tenant models override. It
// is the store package's model-settings API verbatim, so *store.Store satisfies
// it without an adapter; the typed errors
// (store.ModelSettingsConflictError / store.ErrModelSettingsConflict /
// store.ErrNoModelSettings) travel through unchanged.
type ModelSettingsStore interface {
	GetModelSettings(ctx context.Context, tenantID uuid.UUID) (json.RawMessage, int64, time.Time, bool, error)
	SetModelSettings(ctx context.Context, tenantID uuid.UUID, expectedRevision int64, document json.RawMessage) (int64, error)
	DeleteModelSettings(ctx context.Context, tenantID uuid.UUID, expectedRevision int64) (int64, error)
}

// ModelSettingsRuntime is the live-runtime seam of the settings path. The
// implementation lives in the hosting process (cmd/keel over
// servicehost.Runtime), so this package never depends on the service assembly.
type ModelSettingsRuntime interface {
	// DeploymentModels is the deployment-level models document (the boot
	// configuration), nil when the deployment declares none.
	DeploymentModels() json.RawMessage
	// ValidateModelsDocument resolves a candidate document exactly as the next
	// generation would (the same construction an attempt uses). A document the
	// runtime would refuse comes back as field-path issues; error is reserved
	// for a runtime that cannot answer at all.
	ValidateModelsDocument(document json.RawMessage) (ModelCandidate, []modelcfg.Issue, error)
	// ApplyModels reassembles the runtime on the given document; a nil document
	// restores the deployment document. The previous generation keeps serving
	// when the candidate cannot be assembled.
	ApplyModels(ctx context.Context, document json.RawMessage) error
	// RejectedModelsOverride reports a stored override this process refused at
	// boot because its credentials no longer resolve: the deployment document
	// is what is serving, and the read points the operator at the row to fix or
	// delete. ok=false when what is stored is what is running.
	RejectedModelsOverride() (revision int64, reason string, ok bool)
}

// ModelCandidate is the validated summary the PUT response publishes: the
// default selection the next generation would execute, how many providers and
// models this process could actually serve, and the provider ids that
// generation serves (the write path's deletion protection compares them with
// what is serving now).
type ModelCandidate struct {
	Selection           modelcfg.Selection
	ProvidersExecutable int
	ModelsSelectable    int
	// ProviderIDs are the ids of every provider the candidate resolves to (the
	// projection GET /v1/providers would serve), in resolution order. A provider
	// missing here is not served by the candidate at all — which is the fact the
	// removal protection needs.
	ProviderIDs []string
}

// ProviderReferences is the registry read behind provider deletion protection:
// which agents and teams name a provider instance in a model binding. It is the
// store package's query verbatim, so *store.Store satisfies it without an
// adapter; the implementation lives in the hosting process, so this package
// never depends on the agent/team domain. Nil skips the protection (a
// deployment without the registry surface).
type ProviderReferences interface {
	ProvidersReferencingProvider(ctx context.Context, tenantID uuid.UUID, providerID string) ([]store.ProviderReference, error)
}

// ProviderReference is one registry document referencing a provider instance,
// as the refusal publishes it: id/name first (what a person acts on), the
// referencing domain and the field path carrying the reference.
type ProviderReference struct {
	// ProviderID is the provider the document references.
	ProviderID string `json:"providerId"`
	// Kind is the referencing domain: "agent" or "team".
	Kind string `json:"kind"`
	// ID is the referencing document's identity.
	ID string `json:"id"`
	// Name is the referencing document's display name ("" when it carries none).
	Name string `json:"name,omitempty"`
	// Field is the document field carrying the reference ("defaultModel",
	// "defaults.modelOverride", ...).
	Field string `json:"field"`
}

// SecretStore is the tenant secret storage seam (PUT/GET/DELETE
// /v1/settings/secrets). The implementation needs the KEEL_SECRET_KEY-backed
// cipher, so it lives in the hosting process. Nil means this deployment has no
// secret storage: reads report it as unavailable and writes are refused.
type SecretStore interface {
	List(ctx context.Context, tenantID uuid.UUID) ([]SecretMeta, error)
	Put(ctx context.Context, tenantID uuid.UUID, name string, value []byte) (time.Time, error)
	Delete(ctx context.Context, tenantID uuid.UUID, name string) (bool, error)
}

// SecretMeta is what a secret list may show: the name, the masked preview
// computed at write time, and the timestamps. Preview is never the value: it is
// first6 + "…" + last6 for a credential longer than 18 runes, a fixed mask
// otherwise (store.SecretPreview). An empty preview means the stored row
// predates the preview column; a reader shows "已保存" rather than inventing one.
type SecretMeta struct {
	Name      string    `json:"name"`
	Preview   string    `json:"preview,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// --- routes --------------------------------------------------------------

func (s *Server) settingsRoutes() {
	s.mux.HandleFunc("GET /v1/settings/models", s.getModelSettings)
	s.mux.HandleFunc("PUT /v1/settings/models", s.putModelSettings)
	s.mux.HandleFunc("DELETE /v1/settings/models", s.deleteModelSettings)
	// The model reference table lookup (change keel-model-taxonomy) sits in the
	// models subtree but is a pure repo-catalog read: same `model.read` key as
	// GET /v1/models, no tenant document, no credential. It is registered here
	// rather than in routes() so no cited source line moves.
	s.mux.HandleFunc("GET /v1/models/reference", s.referenceModel)
	// The models.csv catalog lookup + refresh status (issue #669): a read-only
	// public catalog surface beside the reference table, under model.read.
	s.mux.HandleFunc("GET /v1/models/catalog", s.lookupModelCatalog)
	s.mux.HandleFunc("GET /v1/models/catalog/status", s.catalogStatus)
	s.mux.HandleFunc("GET /v1/settings/secrets", s.listSecrets)
	s.mux.HandleFunc("PUT /v1/settings/secrets/{name}", s.putSecret)
	s.mux.HandleFunc("DELETE /v1/settings/secrets/{name}", s.deleteSecret)
	s.mux.HandleFunc("PUT /v1/settings/providers/{id}/credential", s.putProviderCredential)
	s.mux.HandleFunc("GET /v1/settings/plugins", s.settingsPlugins)
}

// --- model settings ------------------------------------------------------

// modelSettingsResponse is the GET /v1/settings/models body. selection is the
// additive field the settings page needs to show the effective default even
// when the document itself declares none (a deployment whose default comes from
// the flat agent fields): it is the current generation's default selection, the
// one a run without a selection of its own resolves.
type modelSettingsResponse struct {
	Revision  int64              `json:"revision"`
	Source    string             `json:"source"`
	Document  json.RawMessage    `json:"document"`
	Selection modelcfg.Selection `json:"selection"`
	Issues    []modelcfg.Issue   `json:"issues"`
}

// modelSettingsWriteResponse is the PUT /v1/settings/models body.
type modelSettingsWriteResponse struct {
	Revision            int64              `json:"revision"`
	Source              string             `json:"source"`
	Selection           modelcfg.Selection `json:"selection"`
	ProvidersExecutable int                `json:"providersExecutable"`
	ModelsSelectable    int                `json:"modelsSelectable"`
}

// modelSettingsResetResponse is the DELETE /v1/settings/models body.
type modelSettingsResetResponse struct {
	Revision int64  `json:"revision"`
	Source   string `json:"source"`
}

// modelSettingsWired reports whether the model settings path has both seams.
func (s *Server) modelSettingsWired() bool {
	return s.cfg.ModelSettingsStore != nil && s.cfg.ModelSettingsRuntime != nil
}

// getModelSettings implements GET /v1/settings/models: the effective models
// document, where it comes from, and the resolution diagnostics of the
// generation that is serving right now.
func (s *Server) getModelSettings(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if !s.modelSettingsWired() {
		notWired(w, "model settings are not wired")
		return
	}
	document, revision, _, found, err := s.cfg.ModelSettingsStore.GetModelSettings(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	source := modelSettingsSourceDeployment
	rejectedRevision, rejectedReason, rejected := s.cfg.ModelSettingsRuntime.RejectedModelsOverride()
	if found && !rejected {
		source = modelSettingsSourceStored
	} else {
		// What is serving is the runtime's boot document, not a re-read of the
		// file: the runtime is the authority. A stored override this process
		// refused at boot is not serving; the read says so below.
		document = s.cfg.ModelSettingsRuntime.DeploymentModels()
	}
	if len(document) == 0 {
		document = json.RawMessage("{}")
	}
	var selection modelcfg.Selection
	if catalog := s.catalog(); catalog != nil {
		selection = catalog.DefaultSelection()
	}
	issues := s.modelResolutionIssues()
	if rejected {
		issues = append(issues, modelcfg.Issue{
			Field: "storedOverride",
			Message: fmt.Sprintf(
				"the saved override at revision %d cannot be served and is not in effect: %s. The deployment document is serving; save a working document or reset to the deployment default.",
				rejectedRevision, rejectedReason),
		})
	}
	writeJSON(w, http.StatusOK, modelSettingsResponse{
		Revision:  revision,
		Source:    source,
		Document:  document,
		Selection: selection,
		Issues:    issues,
	})
}

// modelResolutionIssues is the resolution-level diagnostic set of the current
// generation: the same facts GET /v1/providers publishes, so the settings view
// and the registry view cannot disagree about the state being served.
func (s *Server) modelResolutionIssues() []modelcfg.Issue {
	catalog := s.catalog()
	if catalog == nil {
		return []modelcfg.Issue{noProvidersIssue()}
	}
	return resolutionIssues(catalog, visibleProviderViews(catalog.ProviderViews()))
}

// putModelSettings implements PUT /v1/settings/models. The composition (validate
// with the runtime's own construction, persist, apply) lives in
// applyModelSettings; this handler only shapes the wire.
func (s *Server) putModelSettings(w http.ResponseWriter, r *http.Request) {
	// One settings write at a time: a write is a read-modify-apply sequence and
	// two of them interleaving can leave the stored revision and the serving
	// generation disagreeing.
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()

	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if !s.modelSettingsWired() {
		notWired(w, "model settings are not wired")
		return
	}
	document, expectedRevision, err := s.readSettingsDocument(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.applyModelSettings(r.Context(), tenantID, expectedRevision, document)
	if err != nil {
		s.writeSettingsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, modelSettingsWriteResponse{
		Revision:            result.revision,
		Source:              modelSettingsSourceStored,
		Selection:           result.candidate.Selection,
		ProvidersExecutable: result.candidate.ProvidersExecutable,
		ModelsSelectable:    result.candidate.ModelsSelectable,
	})
}

// settingsWriteResult is one accepted models write.
type settingsWriteResult struct {
	revision  int64
	candidate ModelCandidate
}

// applyModelSettings is the PUT composition: validate through the runtime's own
// construction (so a stored document can never be one an attempt would deny),
// refuse a write that would remove a referenced provider, persist, then apply.
// A write the runtime refuses to assemble is compensated — the store returns to
// its previous state — so the stored override never lies about what is serving,
// and the client gets the reload error.
func (s *Server) applyModelSettings(ctx context.Context, tenantID uuid.UUID, expectedRevision int64, document json.RawMessage) (settingsWriteResult, error) {
	// Ownership first: a malformed or foreign provider logo is a field issue on
	// the provider row, not a generic document decode error. The runtime's own
	// decode then sees an already-verified logo shape.
	if err := s.validateProviderLogos(ctx, tenantID, document); err != nil {
		return settingsWriteResult{}, err
	}
	runtime := s.cfg.ModelSettingsRuntime
	candidate, issues, err := runtime.ValidateModelsDocument(document)
	if err != nil {
		return settingsWriteResult{}, err
	}
	if len(issues) > 0 {
		return settingsWriteResult{}, &settingsValidationError{issues: issues}
	}
	if err := s.protectReferencedProviders(ctx, tenantID, document, candidate); err != nil {
		return settingsWriteResult{}, err
	}
	previous, _, _, hadOverride, err := s.cfg.ModelSettingsStore.GetModelSettings(ctx, tenantID)
	if err != nil {
		return settingsWriteResult{}, err
	}
	revision, err := s.cfg.ModelSettingsStore.SetModelSettings(ctx, tenantID, expectedRevision, document)
	if err != nil {
		return settingsWriteResult{}, err
	}
	if err := runtime.ApplyModels(ctx, document); err != nil {
		s.rollbackModelSettings(ctx, tenantID, revision, previous, hadOverride)
		return settingsWriteResult{}, &settingsReloadError{err: err}
	}
	// The generation now serves the validated default selection. Converge
	// rows that mirror it (the seeded Owner Bot placeholder) on the serving
	// runtime; this never fails or rolls back the accepted write.
	s.notifyModelSettingsApplied(ctx, tenantID)
	return settingsWriteResult{revision: revision, candidate: candidate}, nil
}

// notifyModelSettingsApplied invokes the optional post-apply hook after an
// accepted models write or reset. The hook reads the live runtime itself, so
// the wiring never depends on this package knowing the identity domain.
func (s *Server) notifyModelSettingsApplied(ctx context.Context, tenantID uuid.UUID) {
	if s.cfg.ModelSettingsApplied == nil {
		return
	}
	s.cfg.ModelSettingsApplied(ctx, tenantID)
}

// protectReferencedProviders is the provider registry's deletion protection on
// this surface (specs/provider-registry: a provider referenced by an agent or a
// team is not hard-deleted; the refusal names the referrers). The models
// document is the only provider write path this deployment serves, so "removing
// a provider" here means "an entry the serving document declares, the candidate
// no longer declares, and the candidate no longer resolves" — there is
// deliberately no way to delete a built-in catalog provider by omitting it (the
// catalog still ships it), so omitting one that stays resolvable is not a
// removal and is not refused. A referenced provider that would really
// disappear is refused with the referrers, and the operator can disable it
// (status/visibility) instead.
func (s *Server) protectReferencedProviders(ctx context.Context, tenantID uuid.UUID, candidate json.RawMessage, summary ModelCandidate) error {
	if s.cfg.ProviderReferences == nil {
		return nil
	}
	serving, err := s.effectiveModelsDocument(ctx, tenantID)
	if err != nil {
		return err
	}
	stillServed := make(map[string]struct{}, len(summary.ProviderIDs))
	for _, id := range summary.ProviderIDs {
		stillServed[id] = struct{}{}
	}
	candidateDeclares := declaredProviderIDs(candidate)
	removed := make([]string, 0)
	for id := range declaredProviderIDs(serving) {
		if _, served := stillServed[id]; served {
			continue
		}
		if _, declared := candidateDeclares[id]; declared {
			continue
		}
		removed = append(removed, id)
	}
	if len(removed) == 0 {
		return nil
	}
	sort.Strings(removed)
	references := make([]ProviderReference, 0)
	for _, providerID := range removed {
		found, err := s.cfg.ProviderReferences.ProvidersReferencingProvider(ctx, tenantID, providerID)
		if err != nil {
			return err
		}
		for _, reference := range found {
			references = append(references, ProviderReference{
				ProviderID: providerID,
				Kind:       reference.Kind,
				ID:         reference.ID,
				Name:       reference.Name,
				Field:      reference.Field,
			})
		}
	}
	if len(references) == 0 {
		return nil
	}
	return &settingsProviderInUseError{references: references}
}

// declaredProviderIDs indexes a models document's own providers[] entries by
// id. A document that declares none (or is not an object) answers an empty
// index — the candidate's resolvability, not this function, decides what is
// really served.
func declaredProviderIDs(document json.RawMessage) map[string]string {
	index := map[string]string{}
	trimmed := bytes.TrimSpace(document)
	if len(trimmed) == 0 {
		return index
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return index
	}
	var entries []struct {
		ID string `json:"id"`
	}
	if raw, ok := fields["providers"]; ok {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return index
		}
	}
	for _, entry := range entries {
		if id := strings.TrimSpace(entry.ID); id != "" {
			index[id] = id
		}
	}
	return index
}

// effectiveModelsDocument is the document serving right now, exactly the one
// GET /v1/settings/models reports: the stored override when it is in effect,
// the deployment document otherwise (including a stored override this process
// refused at boot).
func (s *Server) effectiveModelsDocument(ctx context.Context, tenantID uuid.UUID) (json.RawMessage, error) {
	document, _, _, found, err := s.cfg.ModelSettingsStore.GetModelSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	_, _, rejected := s.cfg.ModelSettingsRuntime.RejectedModelsOverride()
	if found && !rejected {
		return document, nil
	}
	return s.cfg.ModelSettingsRuntime.DeploymentModels(), nil
}

// rollbackModelSettings restores the stored state a rejected write replaced:
// the previous override, or no override at all. Both compensations are guarded
// by the revision of the write being undone, so a concurrent accepted write is
// never clobbered. A failed rollback is logged (never the document): the stored
// state and the applied generation would then disagree until the next write,
// which is exactly what a restart resolves.
func (s *Server) rollbackModelSettings(ctx context.Context, tenantID uuid.UUID, revision int64, previous json.RawMessage, hadOverride bool) {
	var err error
	if hadOverride {
		_, err = s.cfg.ModelSettingsStore.SetModelSettings(ctx, tenantID, revision, previous)
	} else {
		_, err = s.cfg.ModelSettingsStore.DeleteModelSettings(ctx, tenantID, revision)
	}
	if err != nil {
		s.cfg.Logger.Error("model settings rollback failed",
			"tenant_id", tenantID, "revision", revision, "error", err)
	}
}

// deleteModelSettings implements DELETE /v1/settings/models: clear the override
// and go back to the deployment document. A tenant with no override is already
// in the requested state, so the reset is idempotent: it answers 200 with the
// current revision and source=deployment instead of failing a repeated click.
func (s *Server) deleteModelSettings(w http.ResponseWriter, r *http.Request) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()

	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if !s.modelSettingsWired() {
		notWired(w, "model settings are not wired")
		return
	}
	expectedRevision, err := settingsExpectedRevision(r.URL.Query().Get("expectedRevision"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	document, revision, _, found, err := s.cfg.ModelSettingsStore.GetModelSettings(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, modelSettingsResetResponse{
			Revision: revision, Source: modelSettingsSourceDeployment,
		})
		return
	}
	if expectedRevision > 0 && expectedRevision != revision {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    fmt.Sprintf("model settings revision conflict: the current revision is %d", revision),
			"revision": revision,
		})
		return
	}
	// The delete is guarded by the revision just read: a concurrent write between
	// the read and the delete is refused instead of silently discarded.
	newRevision, err := s.cfg.ModelSettingsStore.DeleteModelSettings(r.Context(), tenantID, revision)
	if err != nil {
		s.writeSettingsError(w, err)
		return
	}
	if err := s.cfg.ModelSettingsRuntime.ApplyModels(r.Context(), nil); err != nil {
		// The reset could not be applied: put the override back, guarded by the
		// revision the delete produced.
		if restored, restoreErr := s.cfg.ModelSettingsStore.SetModelSettings(r.Context(), tenantID, newRevision, document); restoreErr != nil {
			// restored is 0 on error; name the revision the rollback tried to
			// write instead of reporting a number that never existed.
			s.cfg.Logger.Error("model settings reset rollback failed",
				"tenant_id", tenantID, "expected_revision", newRevision, "written_revision", restored, "error", restoreErr)
		}
		s.writeSettingsError(w, &settingsReloadError{err: err})
		return
	}
	// The reset applied the deployment document; converge rows that mirror
	// the default on the serving runtime. A deployment with no model leaves
	// the hook a no-op, so the seeded identity is never damaged.
	s.notifyModelSettingsApplied(r.Context(), tenantID)
	writeJSON(w, http.StatusOK, modelSettingsResetResponse{
		Revision: newRevision, Source: modelSettingsSourceDeployment,
	})
}

// settingsValidationError is a rejected models document: the field-path issues
// the settings view renders.
type settingsValidationError struct{ issues []modelcfg.Issue }

func (e *settingsValidationError) Error() string {
	parts := make([]string, 0, len(e.issues))
	for _, issue := range e.issues {
		if issue.Field == "" {
			parts = append(parts, issue.Message)
			continue
		}
		parts = append(parts, issue.Field+": "+issue.Message)
	}
	if len(parts) == 0 {
		return "models document rejected"
	}
	return "models document rejected: " + strings.Join(parts, "; ")
}

// settingsReloadError is a document the runtime validated but could not
// assemble. The store has been compensated by the time it is reported.
type settingsReloadError struct{ err error }

func (e *settingsReloadError) Error() string {
	return "the runtime could not apply the models document: " + e.err.Error()
}
func (e *settingsReloadError) Unwrap() error { return e.err }

// settingsProviderInUseError is a refused provider removal: the write would
// drop providers that registry documents still reference. It carries the
// referrers verbatim, so the caller can offer "repoint that agent/team first,
// or disable the provider instead" without parsing prose.
type settingsProviderInUseError struct{ references []ProviderReference }

func (e *settingsProviderInUseError) Error() string {
	providers := make([]string, 0, len(e.references))
	seen := map[string]bool{}
	names := make([]string, 0, len(e.references))
	for _, reference := range e.references {
		if !seen[reference.ProviderID] {
			seen[reference.ProviderID] = true
			providers = append(providers, reference.ProviderID)
		}
		name := reference.ID
		if reference.Name != "" {
			name = reference.ID + " " + reference.Name
		}
		names = append(names, fmt.Sprintf("%s %s (field %s)", reference.Kind, name, reference.Field))
	}
	return fmt.Sprintf(
		"provider %s is referenced by %s; repoint those bindings or disable the provider instead of removing it",
		strings.Join(providers, ", "), strings.Join(names, "; "))
}

// providerLogoWire is the only accepted provider-logo document shape:
// {"fileId":"<uuid>"}. It mirrors store.ProjectLogo / a Bot image avatar.
type providerLogoWire struct {
	FileID string `json:"fileId"`
}

// validateProviderLogos refuses a models document whose providers carry a
// custom logo that is not this tenant's complete raster image upload. It runs
// before the store write, so a refused document never becomes the stored
// override (and is never applied). A missing/absent logo is not an error; a
// malformed one, a foreign or incomplete blob, and an SVG are.
//
// This is deliberately the same check as validatedProjectLogo / validateBotAvatar:
// the store's blob metadata is the authority for ownership + completion, and
// identityRasterMime is the one raster vocabulary (SVG carries script and is
// not an identity image). Without an identity store this fails closed: a
// document that names a logo is refused rather than stored unverified.
func (s *Server) validateProviderLogos(ctx context.Context, tenantID uuid.UUID, document json.RawMessage) error {
	trimmed := bytes.TrimSpace(document)
	if len(trimmed) == 0 {
		return nil
	}
	var envelope struct {
		Providers []struct {
			ID   string          `json:"id"`
			Logo json.RawMessage `json:"logo"`
		} `json:"providers"`
	}
	// Fail closed: a document whose provider envelope cannot be read is not a
	// document this check can verify. The runtime would reject most such shapes
	// too, but a logo must never pass unverified because the envelope decoded
	// poorly.
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return &settingsValidationError{issues: []modelcfg.Issue{{
			Field:   "document",
			Message: "providers must be an array of objects: " + err.Error(),
		}}}
	}
	issues := make([]modelcfg.Issue, 0)
	refuse := func(providerID, field, message string) {
		path := "providers[]." + field
		if providerID != "" {
			path = "providers[" + providerID + "]." + field
		}
		issues = append(issues, modelcfg.Issue{Field: path, Message: message})
	}
	for _, provider := range envelope.Providers {
		raw := bytes.TrimSpace(provider.Logo)
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var logo providerLogoWire
		if err := dec.Decode(&logo); err != nil {
			refuse(provider.ID, "logo", `logo must be {"fileId":"<uuid>"}; text/pattern/gradient recipes are not accepted`)
			continue
		}
		if err := dec.Decode(new(struct{})); err != io.EOF {
			refuse(provider.ID, "logo", "logo must be one JSON object")
			continue
		}
		fileIDText := strings.TrimSpace(logo.FileID)
		if fileIDText == "" {
			refuse(provider.ID, "logo.fileId", "fileId is required")
			continue
		}
		fileID, err := uuid.Parse(fileIDText)
		if err != nil || fileID == uuid.Nil {
			refuse(provider.ID, "logo.fileId", "fileId must be a UUID")
			continue
		}
		if s.cfg.Identity == nil {
			refuse(provider.ID, "logo.fileId", identityImageRefRefusal)
			continue
		}
		meta, err := s.cfg.Identity.BlobMetaOf(ctx, tenantID, fileID)
		if errors.Is(err, store.ErrNoBlob) {
			refuse(provider.ID, "logo.fileId", identityImageRefRefusal)
			continue
		}
		if err != nil {
			return err
		}
		if !meta.Complete || !identityRasterMime(meta.Mime) {
			refuse(provider.ID, "logo.fileId", identityImageRefRefusal)
		}
	}
	if len(issues) > 0 {
		return &settingsValidationError{issues: issues}
	}
	return nil
}

// writeSettingsError maps the write path's failures onto the wire: a rejected
// document is 400 with its issues, a revision guard failure is 409 with the
// revision that won, a document the runtime refuses to assemble is 422 (it
// passed validation, so this is the runtime refusing, not the client — 409 is
// reserved for the optimistic-concurrency guard), everything else 500.
func (s *Server) writeSettingsError(w http.ResponseWriter, err error) {
	var validation *settingsValidationError
	if errors.As(err, &validation) {
		issues := validation.issues
		if issues == nil {
			issues = []modelcfg.Issue{}
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  validation.Error(),
			"issues": issues,
		})
		return
	}
	var conflict *store.ModelSettingsConflictError
	if errors.As(err, &conflict) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    err.Error(),
			"revision": conflict.Current,
		})
		return
	}
	// A referenced provider is not removed: 409 with the registry shape the
	// agent deletion refusal uses (code + references), plus the field paths a
	// form highlights. See protectReferencedProviders for why "removed" is
	// decided against what the candidate still resolves.
	var inUse *settingsProviderInUseError
	if errors.As(err, &inUse) {
		fields := make([]map[string]any, 0, len(inUse.references))
		seen := map[string]bool{}
		for _, reference := range inUse.references {
			if seen[reference.ProviderID] {
				continue
			}
			seen[reference.ProviderID] = true
			fields = append(fields, map[string]any{
				"field":   "providers[" + reference.ProviderID + "]",
				"code":    "provider_in_use",
				"message": fmt.Sprintf("provider %s is still referenced by a registry document", reference.ProviderID),
			})
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":      inUse.Error(),
			"code":       "provider_in_use",
			"fields":     fields,
			"references": inUse.references,
		})
		return
	}
	if errors.Is(err, store.ErrModelSettingsConflict) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error()})
		return
	}
	var reload *settingsReloadError
	if errors.As(err, &reload) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": reload.Error()})
		return
	}
	writeErr(w, http.StatusInternalServerError, err)
}

// readSettingsDocument reads the PUT body: the models document plus the
// optional expectedRevision sibling. expectedRevision is stripped and never
// persisted; every other key travels verbatim (the resolver owns the
// vocabulary). A body that names a tenant is refused: the tenant comes from the
// session, never from the document.
func (s *Server) readSettingsDocument(w http.ResponseWriter, r *http.Request) (json.RawMessage, int64, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.cfg.MaxBody))
	if err != nil {
		return nil, 0, fmt.Errorf("read body: %w", err)
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, 0, errors.New("a models document is required")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, 0, errors.New("the models document must be a JSON object")
	}
	if _, ok := fields["tenantId"]; ok {
		return nil, 0, errors.New("the models document must not carry a tenantId: the tenant comes from the session")
	}
	var expectedRevision int64
	if raw, ok := fields["expectedRevision"]; ok {
		if err := json.Unmarshal(raw, &expectedRevision); err != nil || expectedRevision < 0 {
			return nil, 0, errors.New("expectedRevision must be a non-negative integer")
		}
		delete(fields, "expectedRevision")
	}
	document, err := json.Marshal(fields)
	if err != nil {
		return nil, 0, fmt.Errorf("encode document: %w", err)
	}
	return document, expectedRevision, nil
}

// settingsExpectedRevision parses the optional expectedRevision query parameter
// of a reset. 0 (absent) means "no expectation".
func settingsExpectedRevision(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return 0, errors.New("expectedRevision must be a non-negative integer")
	}
	return value, nil
}

// --- secrets -------------------------------------------------------------

// secretsResponse is the GET /v1/settings/secrets body. available=false means
// this deployment has no secret storage (KEEL_SECRET_KEY is not configured);
// writes answer 503 with the same reason. The list never carries a value, a
// length or any other datum about one.
type secretsResponse struct {
	Secrets   []SecretMeta `json:"secrets"`
	Available bool         `json:"available"`
	Reason    string       `json:"reason,omitempty"`
}

// secretWriteResponse is the PUT /v1/settings/secrets/{name} body. Preview is
// the masked form of the just-written value (store.SecretPreview) — the same
// rule the list publishes — and never the value itself.
type secretWriteResponse struct {
	Name      string    `json:"name"`
	Preview   string    `json:"preview,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// secretDeleteResponse is the DELETE /v1/settings/secrets/{name} body.
type secretDeleteResponse struct {
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}

// providerCredentialRequest is the PUT
// /v1/settings/providers/{id}/credential body: the credential value, sent once.
// It is the direct-entry convenience the Provider editor offers; the value goes
// straight to the encrypted tenant secret store and is never echoed, logged or
// written into the models document.
type providerCredentialRequest struct {
	Value string `json:"value"`
}

// providerCredentialResponse is the answer of a direct credential write. The
// value is gone: the caller receives the reference to put in the document,
// the stored name and its masked preview.
type providerCredentialResponse struct {
	ProviderID string `json:"providerId"`
	// SecretName is the stable name the value was stored under
	// (provider_<providerId>, sanitized to the secret-name grammar).
	SecretName string `json:"secretName"`
	// SecretRef is the reference to declare in the models document
	// (`secret:<SecretName>`). The document never carries the value.
	SecretRef string    `json:"secretRef"`
	Preview   string    `json:"preview"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// secretsUnavailableReason is the operator-facing explanation rendered whenever
// the secret store is missing. It names the configuration, never a value.
func (s *Server) secretsUnavailableReason() string {
	if strings.TrimSpace(s.cfg.SecretStoreReason) != "" {
		return s.cfg.SecretStoreReason
	}
	return "tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured"
}

// listSecrets implements GET /v1/settings/secrets.
func (s *Server) listSecrets(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.SecretStore == nil {
		writeJSON(w, http.StatusOK, secretsResponse{
			Secrets:   []SecretMeta{},
			Available: false,
			Reason:    s.secretsUnavailableReason(),
		})
		return
	}
	secrets, err := s.cfg.SecretStore.List(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if secrets == nil {
		secrets = []SecretMeta{}
	}
	writeJSON(w, http.StatusOK, secretsResponse{Secrets: secrets, Available: true})
}

// putSecret implements PUT /v1/settings/secrets/{name}: write or overwrite one
// named secret. The value travels one way only — it is never echoed, never
// logged and never part of an error.
func (s *Server) putSecret(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !secretNamePattern.MatchString(name) {
		writeErr(w, http.StatusBadRequest,
			errors.New("secret name must match [A-Za-z_][A-Za-z0-9_]{0,63} (the grammar a models document can reference)"))
		return
	}
	if s.cfg.SecretStore == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New(s.secretsUnavailableReason()))
		return
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Value == "" {
		writeErr(w, http.StatusBadRequest, errors.New("value is required"))
		return
	}
	updatedAt, err := s.cfg.SecretStore.Put(r.Context(), tenantID, name, []byte(body.Value))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, secretWriteResponse{
		Name:      name,
		Preview:   store.SecretPreview([]byte(body.Value)),
		UpdatedAt: updatedAt,
	})
}

// deleteSecret implements DELETE /v1/settings/secrets/{name}. It is idempotent:
// deleting a name that is not stored answers 200 with deleted=false.
func (s *Server) deleteSecret(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !secretNamePattern.MatchString(name) {
		writeErr(w, http.StatusBadRequest,
			errors.New("secret name must match [A-Za-z_][A-Za-z0-9_]{0,63} (the grammar a models document can reference)"))
		return
	}
	if s.cfg.SecretStore == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New(s.secretsUnavailableReason()))
		return
	}
	// A stored models document may reference this secret. Deleting it would
	// leave the next boot with an override that cannot resolve its credential
	// (the boot falls back to the deployment document and says so, but the
	// honest move is to refuse the delete while the reference exists).
	if s.cfg.ModelSettingsStore != nil {
		if document, revision, _, found, err := s.cfg.ModelSettingsStore.GetModelSettings(r.Context(), tenantID); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		} else if found && documentReferencesSecret(document, name) {
			writeErr(w, http.StatusConflict, fmt.Errorf(
				"secret %q is referenced by the stored models document at revision %d; save a document that does not reference it (or reset to the deployment default) before deleting it",
				name, revision))
			return
		}
	}
	deleted, err := s.cfg.SecretStore.Delete(r.Context(), tenantID, name)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, secretDeleteResponse{Name: name, Deleted: deleted})
}

// maxSecretNameLength is the secret-name grammar's bound (secretNamePattern).
const maxSecretNameLength = 64

// providerIDDigest is a stable short digest of the original provider id, used
// to keep two ids that sanitize to the same fragment (`a.b` and `a-b` both
// become `a_b`) on distinct secret rows. It is a 32-bit FNV-1a digest — enough
// for accidental collisions between configured ids, not a security boundary.
// The client mirrors it (web/src/data/model-catalog.ts) so the editor's
// fallback reference names the same row.
func providerIDDigest(providerID string) string {
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	hash := uint32(offset32)
	for i := 0; i < len(providerID); i++ {
		hash ^= uint32(providerID[i])
		hash *= prime32
	}
	return fmt.Sprintf("%08x", hash)
}

// providerCredentialSecretName derives the stable tenant-secret name a
// provider's directly entered credential is stored under: `provider_<id>`, with
// every character the secret-name grammar refuses replaced by `_`. The name is
// stable (the same provider always overwrites the same row), so a re-paste
// rotates the value instead of accumulating rows.
//
// Sanitization is not injective, so an id that had to be changed (or truncated
// to the grammar's bound) gets a short digest suffix: `provider_<sanitized>_
// <digest>`. Otherwise `a.b` and `a-b` would share one row and a re-paste for
// one provider would silently rotate the other's credential. An id the grammar
// already accepts keeps the bare `provider_<id>` name.
func providerCredentialSecretName(providerID string) string {
	const prefix = "provider_"
	var builder strings.Builder
	builder.Grow(len(prefix) + len(providerID))
	for _, r := range providerID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			builder.WriteRune(r)
			continue
		}
		builder.WriteRune('_')
	}
	sanitized := builder.String()
	if sanitized == providerID && len(prefix)+len(sanitized) <= maxSecretNameLength {
		return prefix + sanitized
	}
	suffix := "_" + providerIDDigest(providerID)
	room := maxSecretNameLength - len(prefix) - len(suffix)
	if len(sanitized) > room {
		sanitized = sanitized[:room]
	}
	return prefix + sanitized + suffix
}

// putProviderCredential implements PUT /v1/settings/providers/{id}/credential:
// the Provider editor's direct-entry path. It writes the value to the encrypted
// tenant secret store under the provider's stable name, and answers the
// reference (`secret:<name>`) plus its masked preview. The models document is
// NOT touched here: the client puts the returned reference into the document's
// access.ref and saves the document through PUT /v1/settings/models, so a
// credential can never end up embedded in configuration. A blank value is
// refused (a blank field must never erase a stored credential; forgetting one
// is the explicit DELETE /v1/settings/secrets/{name}).
func (s *Server) putProviderCredential(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	providerID := strings.TrimSpace(r.PathValue("id"))
	if providerID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("provider id is required"))
		return
	}
	if !providerIDPattern.MatchString(providerID) {
		writeErr(w, http.StatusBadRequest,
			errors.New("provider id must be 1-128 characters of letters, digits, '.', '_' or '-', starting with a letter or digit (the direct-credential route's grammar)"))
		return
	}
	if s.cfg.SecretStore == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New(s.secretsUnavailableReason()))
		return
	}
	var body providerCredentialRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	value := strings.TrimSpace(body.Value)
	if value == "" {
		writeErr(w, http.StatusBadRequest,
			errors.New("value is required: a blank field never erases a stored credential (delete the secret to forget it)"))
		return
	}
	name := providerCredentialSecretName(providerID)
	if !secretNamePattern.MatchString(name) {
		// Unreachable for a valid provider id (sanitization is idempotent), but
		// the store's grammar is the authority; fail rather than store a name
		// nothing can reference.
		writeErr(w, http.StatusBadRequest,
			errors.New("the provider id produces a secret name the reference grammar refuses"))
		return
	}
	updatedAt, err := s.cfg.SecretStore.Put(r.Context(), tenantID, name, []byte(value))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, providerCredentialResponse{
		ProviderID: providerID,
		SecretName: name,
		SecretRef:  "secret:" + name,
		Preview:    store.SecretPreview([]byte(value)),
		UpdatedAt:  updatedAt,
	})
}

// documentReferencesSecret reports whether a models document names the tenant
// secret anywhere. Documents are data: every string shaped like a reference is
// one the resolver may try, so the walk is over the whole document rather than
// a list of known fields.
func documentReferencesSecret(document json.RawMessage, name string) bool {
	ref := "secret:" + name
	var walk func(value any) bool
	walk = func(value any) bool {
		switch typed := value.(type) {
		case string:
			return typed == ref
		case []any:
			for _, item := range typed {
				if walk(item) {
					return true
				}
			}
		case map[string]any:
			for _, item := range typed {
				if walk(item) {
					return true
				}
			}
		}
		return false
	}
	var parsed any
	if err := json.Unmarshal(document, &parsed); err != nil {
		// An unreadable document cannot be shown to reference anything; the
		// boot path rejects it on its own terms.
		return false
	}
	return walk(parsed)
}

// --- plugins -------------------------------------------------------------

// settingsPluginsResponse is the GET /v1/settings/plugins body: the settings
// page's plugin section, backed by the plugin manager — the lifecycle authority
// — instead of a boot-time snapshot.
//
// The distinction the old shape got wrong: plugins are managed at runtime now
// (install/enable/disable/uninstall/update through /v1/plugins, each
// install/enable/update approved through a durable decision), so the page must
// render live state — the inventory rows with their state, revision and
// declared surface — not a boot-time list with a "plugin code is not configured
// here" note. Firing a registered trigger stays on
// POST /v1/triggers/{id}/fire: its 200 body already carries the FireResult the
// page shows.
type settingsPluginsResponse struct {
	// Root is the managed plugins directory; Revision is the inventory's change
	// identity (it advances on every install/enable/disable/uninstall/update) and
	// Generation the runtime assembly's, so a page detects a hot change without
	// polling every row.
	Root       string `json:"root,omitempty"`
	Revision   int64  `json:"revision"`
	Generation int64  `json:"generation"`
	// Lifecycle is "dynamic": the inventory below is changeable at runtime.
	Lifecycle string `json:"lifecycle"`
	// Plugins is the inventory: each row carries state, kind, version, the
	// declared surface (provides/permissions) and the live one (tools/hooks/
	// triggers), which is what a management UI renders.
	Plugins   []harnessext.PluginView    `json:"plugins"`
	Tools     []string                   `json:"tools"`
	Enabled   []string                   `json:"enabled"`
	Hooks     harnessext.StatsSummary    `json:"hooks"`
	HookStats []harnessext.HookStat      `json:"hookStats,omitempty"`
	Triggers  []harnessext.TriggerStatus `json:"triggers"`
	Limits    map[string]int             `json:"limits,omitempty"`
	// ApprovalRequired states the write policy (installing, enabling or upgrading
	// executes code, so it is a durable question, never a default);
	// ApprovalsWired states whether this deployment can ask it. They differ only
	// when the decision primitive is missing — and then lifecycle writes are
	// refused rather than silently unapproved.
	ApprovalRequired bool             `json:"approvalRequired"`
	ApprovalsWired   bool             `json:"approvalsWired"`
	Audit            settingsAuditRef `json:"audit"`
	Description      string           `json:"description"`
}

// settingsAuditRef points the page at the lifecycle audit trail.
type settingsAuditRef struct {
	URL      string `json:"url"`
	PageMax  int    `json:"pageMax"`
	Approval string `json:"approvalUrl,omitempty"`
}

// settingsPlugins implements GET /v1/settings/plugins: the settings page's one
// request for the plugin section.
func (s *Server) settingsPlugins(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.PluginManager == nil {
		// The section reports the *managed* lifecycle; a deployment without the
		// manager (a host that only compiles plugins in) has nothing live to report
		// here — GET /v1/plugins still answers its assembled snapshot.
		notWired(w, "the plugin manager is not wired in this deployment")
		return
	}
	if tenantID != s.cfg.PluginManager.TenantID() {
		writeErr(w, http.StatusNotFound, errors.New("plugin management is not available for this tenant"))
		return
	}
	inventory := s.cfg.PluginManager.Snapshot()
	body := settingsPluginsResponse{
		Root:             inventory.Root,
		Revision:         inventory.Revision,
		Generation:       inventory.Generation,
		Lifecycle:        "dynamic",
		Plugins:          inventory.Plugins,
		Tools:            inventory.Tools,
		Enabled:          inventory.Enabled,
		Hooks:            inventory.Hooks,
		Triggers:         []harnessext.TriggerStatus{},
		Limits:           map[string]int{"auditPageMax": pluginAuditMaxLimit},
		ApprovalRequired: true,
		ApprovalsWired:   s.cfg.Decisions != nil,
		Audit: settingsAuditRef{
			URL:      "/v1/plugins/audit",
			PageMax:  pluginAuditMaxLimit,
			Approval: "/v1/plugin-approvals/{decisionId}",
		},
		Description: "plugins are managed at runtime: install, enable, disable, uninstall and update through " +
			"/v1/plugins; installing, enabling and updating are approved through a durable decision " +
			"(answered at /v1/plugin-approvals/{decisionId}), and the trail is GET /v1/plugins/audit",
	}
	if s.cfg.Hooks != nil {
		body.HookStats = s.cfg.Hooks.Stats()
	}
	if s.cfg.Triggers != nil {
		body.Triggers = s.cfg.Triggers.List()
	}
	if body.Plugins == nil {
		body.Plugins = []harnessext.PluginView{}
	}
	if body.Tools == nil {
		body.Tools = []string{}
	}
	if body.Enabled == nil {
		body.Enabled = []string{}
	}
	if body.Triggers == nil {
		body.Triggers = []harnessext.TriggerStatus{}
	}
	writeJSON(w, http.StatusOK, body)
}
