package harnessapi

// The models.csv catalog lookup and refresh-status surface (issue #669).
//
// Two read-only endpoints beside GET /v1/models/reference (which stays the
// small hand-written modelkind table):
//
//   GET /v1/models/catalog?modelId=<id>[&modelId=<id>][&providerId=<id>][&kind=<kind>]
//   GET /v1/models/catalog/status
//
// Permission: model.read — the same key GET /v1/models and GET /v1/providers
// carry. The lookup reveals no tenant document, credential or provider
// instance: it answers from the embedded/refreshed public catalog. Exact
// matches return confidence=confirmed; approximate matches return
// confidence=reference and approximate=true so a consumer labels them 参考值.
// A miss is a successful read with matched=false, never 404.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/modelcfg"
)

// modelCatalogBatchLimit bounds one catalog lookup request (same cap as the
// reference endpoint).
const modelCatalogBatchLimit = 64

// modelCatalogStatusResponse is the GET /v1/models/catalog/status body. It is
// process-wide catalog state (source, provenance and refresh counters), carried
// under the same tenant-gated read as the lookup.
type modelCatalogStatusResponse struct {
	Source          string `json:"source"`
	Release         string `json:"release,omitempty"`
	Commit          string `json:"commit,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	Rows            int    `json:"rows"`
	Columns         int    `json:"columns"`
	Providers       int    `json:"providers"`
	EmbeddedSHA256  string `json:"embeddedSha256,omitempty"`
	LastAttemptAt   string `json:"lastAttemptAt,omitempty"`
	LastSuccessAt   string `json:"lastSuccessAt,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	RefreshInterval string `json:"refreshInterval,omitempty"`
}

// modelCatalogLookupResult is one result row of GET /v1/models/catalog. The
// wire shape deliberately flattens the matched model facts so a client renders
// a match card without importing modelcfg, while Config is the ready-to-save
// providerModelRules config.
type modelCatalogLookupResult struct {
	Query        string                 `json:"query"`
	ModelID      string                 `json:"modelId"`
	ProviderID   string                 `json:"providerId,omitempty"`
	DisplayName  string                 `json:"displayName,omitempty"`
	Family       string                 `json:"family,omitempty"`
	Kind         string                 `json:"kind,omitempty"`
	Matched      bool                   `json:"matched"`
	MatchedBy    string                 `json:"matchedBy,omitempty"`
	Confidence   string                 `json:"confidence,omitempty"`
	Approximate  bool                   `json:"approximate"`
	KindMatched  bool                   `json:"kindMatched"`
	IconName     string                 `json:"iconName,omitempty"`
	IconMarkKind string                 `json:"iconMarkKind,omitempty"`
	IconLicense  string                 `json:"iconLicense,omitempty"`
	Facts        *modelCatalogFacts     `json:"facts,omitempty"`
	Config       map[string]any         `json:"config,omitempty"`
	Source       modelCatalogProvenance `json:"source"`
}

// modelCatalogFacts carries the CSV facts a UI shows for a matched model.
type modelCatalogFacts struct {
	ContextWindow                 *int                         `json:"contextWindow,omitempty"`
	MaxOutput                     *int                         `json:"maxOutput,omitempty"`
	InputModalities               []string                     `json:"inputModalities,omitempty"`
	OutputModalities              []string                     `json:"outputModalities,omitempty"`
	Reasoning                     *bool                        `json:"reasoning,omitempty"`
	ToolCall                      *bool                        `json:"toolCall,omitempty"`
	StructuredOutput              *bool                        `json:"structuredOutput,omitempty"`
	WebSearch                     *bool                        `json:"webSearch,omitempty"`
	SystemMessages                *bool                        `json:"systemMessages,omitempty"`
	MidConversationSystemMessages *bool                        `json:"midConversationSystemMessages,omitempty"`
	ReasoningModes                []string                     `json:"reasoningModes,omitempty"`
	ReasoningEffort               *modelcfg.CSVReasoningEffort `json:"reasoningEffort,omitempty"`
	ReasoningBudget               *modelcfg.CSVReasoningBudget `json:"reasoningBudget,omitempty"`
	Pricing                       *modelcfg.Pricing            `json:"pricing,omitempty"`
	AvgCacheHitRatePct            *float64                     `json:"avgCacheHitRatePct,omitempty"`
	Subcategories                 []string                     `json:"subcategories,omitempty"`
	Sources                       []string                     `json:"sources,omitempty"`
}

// modelCatalogProvenance is the catalog source metadata attached to every
// lookup result (and shown by the status endpoint).
type modelCatalogProvenance struct {
	Source  string `json:"source"`
	Release string `json:"release,omitempty"`
	Commit  string `json:"commit,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

// modelCatalogResponse is the GET /v1/models/catalog body.
type modelCatalogResponse struct {
	Query   string                     `json:"query"`
	Results []modelCatalogLookupResult `json:"results"`
}

// ModelCatalogRefreshStatus mirrors the refresher's status payload without
// making harnessapi depend on internal/modelcatalog. The hosting process wires
// it through Config.ModelCatalogStatus; nil reports the embedded catalog.
type ModelCatalogRefreshStatus struct {
	Source          string
	Release         string
	Commit          string
	SHA256          string
	EmbeddedSHA256  string
	Rows            int
	Columns         int
	Providers       int
	LastAttemptAt   string
	LastSuccessAt   string
	LastError       string
	RefreshInterval string
}

// lookupModelCatalog implements GET /v1/models/catalog.
func (s *Server) lookupModelCatalog(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	query := r.URL.Query()
	queries := query["modelId"]
	if len(queries) == 0 {
		writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("modelId is required"))
		return
	}
	if len(queries) > modelCatalogBatchLimit {
		writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest,
			fmt.Errorf("at most %d modelId parameters are accepted per request", modelCatalogBatchLimit))
		return
	}
	providerID := ""
	if raw := query["providerId"]; len(raw) > 0 {
		if len(raw) > 1 {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("at most one providerId parameter is accepted per request"))
			return
		}
		providerID = strings.TrimSpace(raw[0])
		if providerID == "" {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("providerId must not be empty"))
			return
		}
	}
	var kind modelcfg.ProviderKind
	if raw := query["kind"]; len(raw) > 0 {
		if len(raw) > 1 {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("at most one kind parameter is accepted per request"))
			return
		}
		value := raw[0]
		if strings.TrimSpace(value) == "" {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("kind must not be empty"))
			return
		}
		parsed, err := modelcfg.ParseProviderKind(value)
		if err != nil {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, fmt.Errorf("kind: %w", err))
			return
		}
		kind = parsed
	}
	catalog := modelcfg.ActiveCSVCatalog()
	results := make([]modelCatalogLookupResult, 0, len(queries))
	trimmed := make([]string, 0, len(queries))
	for _, raw := range queries {
		modelID := strings.TrimSpace(raw)
		if modelID == "" {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("modelId must not be empty"))
			return
		}
		trimmed = append(trimmed, modelID)
		match := catalog.MatchModelByID(modelID, modelcfg.MatchOptions{ProviderID: providerID, Kind: kind})
		results = append(results, s.modelCatalogResult(catalog, match))
	}
	writeJSON(w, http.StatusOK, modelCatalogResponse{Query: trimmed[0], Results: results})
}

func (s *Server) modelCatalogResult(catalog *modelcfg.CSVCatalog, match modelcfg.CatalogMatch) modelCatalogLookupResult {
	provenance := modelCatalogProvenance{Source: "embedded", SHA256: catalog.CSVSHA256()}
	if manifest, ok := catalog.Manifest(); ok {
		provenance.Release = manifest.Source.Release
		provenance.Commit = manifest.Source.Commit
	}
	status := s.modelCatalogStatus()
	if status.Source != "" && status.SHA256 == provenance.SHA256 {
		provenance.Source = status.Source
		provenance.Release = firstNonEmpty(status.Release, provenance.Release)
		provenance.Commit = firstNonEmpty(status.Commit, provenance.Commit)
	}
	result := modelCatalogLookupResult{
		Query:       match.Query,
		ModelID:     match.Query,
		Matched:     match.Matched,
		MatchedBy:   match.MatchedBy,
		Confidence:  match.Confidence,
		Approximate: match.Approximate,
		KindMatched: match.KindMatched,
		Source:      provenance,
	}
	if !match.Matched || match.Model == nil {
		return result
	}
	model := *match.Model
	result.ModelID = model.ID
	result.ProviderID = model.Provider
	result.DisplayName = model.DisplayName
	result.Family = model.Family
	result.Kind = string(model.Kind)
	result.IconName = match.IconName
	if match.IconName != "" {
		result.IconMarkKind = "brand"
		result.IconLicense = "MIT"
	}
	result.Facts = &modelCatalogFacts{
		ContextWindow:                 model.Capabilities.ContextWindow,
		MaxOutput:                     model.Capabilities.MaxOutput,
		InputModalities:               append([]string(nil), model.Capabilities.InputModalities...),
		OutputModalities:              append([]string(nil), model.Capabilities.OutputModalities...),
		Reasoning:                     model.Capabilities.Reasoning,
		ToolCall:                      model.Capabilities.ToolCall,
		StructuredOutput:              model.Capabilities.StructuredOutput,
		WebSearch:                     catalogWebSearchFacts(model),
		SystemMessages:                model.Capabilities.SystemMessages,
		MidConversationSystemMessages: model.Capabilities.MidConversationSystemMessages,
		ReasoningModes:                append([]string(nil), model.Capabilities.ReasoningModes...),
		ReasoningEffort:               model.Capabilities.ReasoningEffort,
		ReasoningBudget:               model.Capabilities.ReasoningBudget,
		Pricing:                       model.KeelPricing(),
		AvgCacheHitRatePct:            model.AvgCacheHitRatePct,
		Subcategories:                 subcategoryStrings(model.Subcategories),
		Sources:                       append([]string(nil), model.Sources...),
	}
	result.Config = catalog.CSVModelConfig(model)
	return result
}

// catalogWebSearchFacts reports the CSV webSearch cell when present, falling
// back to the native search evidence rules (issue #761) so a catalog lookup
// for a model the snapshot omits the cell for still answers the capability.
func catalogWebSearchFacts(model modelcfg.CSVModel) *bool {
	// The facts answer the wire-whitelisted capability, not the raw CSV cell: a
	// Google/xAI/Moonshot/Meta row whose webSearch=true describes the vendor's
	// own API (grounding/live search) is not encodable by any Keel driver, so
	// the lookup reports false instead of claiming a capability the runtime
	// cannot send. A model the whitelist recognizes from family evidence
	// (Claude, OpenAI Responses/Chat search, Perplexity) reports true.
	supported, provided := modelcfg.NativeWebSearchSupportForID(model.Provider, model.ID, "", model, true)
	if !provided {
		return nil
	}
	value := supported
	return &value
}

func subcategoryStrings(values []modelcfg.Subcategory) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return out
}

// modelCatalogStatus reads the process-wide status (refresher injected by
// cmd/keel; nil falls back to the embedded catalog facts).
func (s *Server) modelCatalogStatus() ModelCatalogRefreshStatus {
	if s.cfg.ModelCatalogStatus != nil {
		return s.cfg.ModelCatalogStatus()
	}
	catalog := modelcfg.EmbeddedCSVCatalog()
	rows, providers := catalog.Counts()
	status := ModelCatalogRefreshStatus{
		Source:         "embedded",
		EmbeddedSHA256: catalog.CSVSHA256(),
		SHA256:         catalog.CSVSHA256(),
		Rows:           rows,
		Providers:      providers,
		Columns:        41,
	}
	if manifest, ok := catalog.Manifest(); ok {
		status.Release = manifest.Source.Release
		status.Commit = manifest.Source.Commit
		status.Columns = manifest.Catalog.Columns
	}
	return status
}

// catalogStatus implements GET /v1/models/catalog/status.
func (s *Server) catalogStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	status := s.modelCatalogStatus()
	writeJSON(w, http.StatusOK, modelCatalogStatusResponse{
		Source:          status.Source,
		Release:         status.Release,
		Commit:          status.Commit,
		SHA256:          status.SHA256,
		Rows:            status.Rows,
		Columns:         status.Columns,
		Providers:       status.Providers,
		EmbeddedSHA256:  status.EmbeddedSHA256,
		LastAttemptAt:   status.LastAttemptAt,
		LastSuccessAt:   status.LastSuccessAt,
		LastError:       logsafe.Redact(status.LastError),
		RefreshInterval: status.RefreshInterval,
	})
}
