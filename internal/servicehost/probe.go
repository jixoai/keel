package servicehost

// Provider health probing: `keel model provider test` (and the `--refresh`
// mode of `keel model catalog`) asks the hosting process to make one real but
// minimal upstream request with the provider's resolved credential.
//
// Why the probe lives here: the credential never leaves the server. The CLI is
// a thin HTTP client and the probe endpoint answers a measured result, not a
// secret; a client-side probe would have to hold the key and would duplicate
// the credential ordering this package already owns.
//
// The request is the provider's model-catalog GET (`/models`, or `/v1/models`
// for Anthropic): it is the cheapest request every wire protocol exposes, it
// authenticates the same way a generation would, and it returns the live
// lineup the catalog command can print. A provider whose endpoint does not
// implement it fails honestly (unreachable) instead of a fabricated success.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/provider"
)

// ProbeProvider implements the harnessapi.ProviderProber seam.
//
// The ordering is deliberate: a provider that is incomplete on paper is
// reported as invalid_config without a request; a provider whose credential
// cannot be resolved is needs_auth without a request (the credential ordering
// is the same credentialDecision an attempt uses); only then is one GET sent.
// Every answer carries references and field paths, never a credential value.
func (m *modelsService) ProbeProvider(ctx context.Context, providerID string) (modelcfg.ProviderProbe, bool, error) {
	id := strings.TrimSpace(providerID)
	var view modelcfg.ProviderView
	found := false
	for _, candidate := range m.ProviderViews() {
		if candidate.ProviderID == id {
			view = candidate
			found = true
			break
		}
	}
	if !found {
		return modelcfg.ProviderProbe{}, false, nil
	}
	probe := modelcfg.ProviderProbe{
		ProviderID:   view.ProviderID,
		ProviderType: view.ProviderType,
		APIType:      view.API.Type,
		Endpoint:     view.API.BaseURL,
	}
	if !view.Executable {
		probe.Status = modelcfg.ProbeStatusInvalidConfig
		probe.Error = "the provider configuration is incomplete; no request was sent"
		probe.Issues = append([]modelcfg.Issue{}, view.Issues...)
		return probe, true, nil
	}
	decision := m.credentialDecision(view.Access)
	if !decision.found {
		issue, _ := m.credentialIssue(view.Access)
		probe.Status = modelcfg.ProbeStatusNeedsAuth
		probe.Error = "no credential could be resolved; no request was sent"
		probe.Issues = []modelcfg.Issue{issue}
		return probe, true, nil
	}
	if view.API.Type == modelcfg.APITypeDemo {
		// The demo protocol is in-process by construction: there is no endpoint
		// to reach, and inventing a network request would be the fake success
		// this probe exists to prevent.
		probe.OK = true
		probe.Status = modelcfg.ProbeStatusReady
		return probe, true, nil
	}
	protocol, err := probeProtocol(view.API.Type)
	if err != nil {
		probe.Status = modelcfg.ProbeStatusInvalidConfig
		probe.Error = err.Error()
		probe.Issues = []modelcfg.Issue{{Field: "api.type", Message: err.Error()}}
		return probe, true, nil
	}
	if strings.TrimSpace(view.API.BaseURL) == "" {
		probe.Status = modelcfg.ProbeStatusInvalidConfig
		probe.Error = "the provider declares no upstream base URL; no request was sent"
		probe.Issues = []modelcfg.Issue{{Field: "api.baseUrl", Message: "a probe needs an upstream endpoint"}}
		return probe, true, nil
	}

	started := time.Now()
	models, hasMore, err := provider.FetchRemoteModels(ctx, view.API.BaseURL, protocol, decision.value)
	probe.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		probe.Error = probeFailureMessage(err)
		probe.Status = modelcfg.ProbeStatusUnreachable
		if probeAuthRejected(probe.Error) {
			// The request reached the endpoint and the endpoint rejected the
			// credential. That is the health vocabulary's needs_auth, not a
			// transport failure: the fix is the reference or the key.
			probe.Status = modelcfg.ProbeStatusNeedsAuth
			probe.Issues = []modelcfg.Issue{{
				Field:   "access",
				Message: "the provider rejected the resolved credential; update the reference or the key",
			}}
		}
		return probe, true, nil
	}
	probe.OK = true
	probe.Status = modelcfg.ProbeStatusReady
	probe.Models = make([]string, 0, len(models))
	inputs := make([]modelcfg.ProbeModelInput, 0, len(models))
	for _, model := range models {
		probe.Models = append(probe.Models, model.ID)
		inputs = append(inputs, modelcfg.ProbeModelInput{
			ModelID:     model.ID,
			DisplayName: model.DisplayName,
			Upstream:    probeFactsOf(model.Properties),
			Declared:    m.declaredFactsOf(view.ProviderID, model.ID),
			Declaration: modelcfg.ExactModelDeclaration(m.document, view.ProviderID, view.API.Type, view.API.BaseURL, model.ID),
		})
	}
	probe.ModelDetails = modelcfg.BuildProbeModels(view.ProviderID, view.API.Type, inputs)
	probe.ModelCount = len(models)
	probe.HasMore = hasMore
	// A modelIds entry that names a display name rather than the wire id is a
	// configuration mistake this probe can now see (issue #82): the upstream
	// publishes `display_name: "free"` beside `id: "group/free"`, and a document
	// that saved the label would probe fine and then fail at execution with
	// `unknown model "free"`. Reporting it here — as a field-path issue on the
	// provider's modelIds entry — is the one place that answers before the save
	// executes nothing; resolution itself stays by id (the display name is a
	// label, not an identity).
	for _, modelID := range view.Models {
		id := strings.TrimSpace(modelID.ModelID)
		if id == "" {
			continue
		}
		resolved, matchedBy, err := provider.ResolveRemoteModel(models, id)
		if err == nil {
			if matchedBy == "display_name" {
				probe.Issues = append(probe.Issues, modelcfg.Issue{
					Field: providerField(view.ProviderID, "modelIds"),
					Message: fmt.Sprintf(
						"modelIds entry %q is the upstream's display name; the wire id is %q — save the id, or every run on it fails with an unknown model",
						id, resolved.ID),
				})
			}
			continue
		}
		if errors.Is(err, provider.ErrRemoteModelNotFound) {
			message := fmt.Sprintf(
				"modelIds entry %q is not served by this upstream (see the discovered list); a run on it fails with an unknown model",
				id)
			if hasMore {
				// The catalog is paginated and discovery reads one page: an id
				// absent from this page may still be served on a later one.
				message = fmt.Sprintf(
					"modelIds entry %q is not in the discovered page; the upstream reports more results (has_more=true) and this probe reads one page — verify the id against the full catalog",
					id)
			}
			probe.Issues = append(probe.Issues, modelcfg.Issue{
				Field:   providerField(view.ProviderID, "modelIds"),
				Message: message,
			})
			continue
		}
		probe.Issues = append(probe.Issues, modelcfg.Issue{
			Field:   providerField(view.ProviderID, "modelIds"),
			Message: err.Error() + fmt.Sprintf(": %q", id),
		})
	}
	return probe, true, nil
}

// probeFactsOf maps the wire discovery slice onto the modelcfg capability
// vocabulary. A nil slice (the entry published nothing) stays nil so the
// merge layer can tell "not published" from "published as text-only".
func probeFactsOf(properties *provider.RemoteModelProperties) *modelcfg.ProbeModelFacts {
	if properties == nil {
		return nil
	}
	facts := modelcfg.ProbeModelFacts{
		ContextWindow:   properties.ContextWindow,
		MaxOutputTokens: properties.MaxOutputTokens,
	}
	if properties.InputModalities != nil {
		facts.InputModalities = append([]string{}, properties.InputModalities...)
	}
	if properties.SupportsTools != nil {
		value := *properties.SupportsTools
		facts.SupportsTools = &value
	}
	if properties.SupportsReasoning != nil || len(properties.ReasoningLevels) > 0 {
		reasoning := &modelcfg.ReasoningFacts{Levels: append([]string{}, properties.ReasoningLevels...)}
		if properties.SupportsReasoning != nil {
			reasoning.Supported = *properties.SupportsReasoning
		} else {
			reasoning.Supported = true
		}
		facts.Reasoning = reasoning
	}
	return &facts
}

// declaredFactsOf returns the resolved capability facts of a model the
// document already declares exactly, so the probe reports what would execute
// today rather than a catalog guess. A model absent from the resolution (a
// brand-new upstream id the document does not list) returns nil: there is
// nothing declared about it.
//
// The Declaration built beside these facts is the group gate: it names the
// groups the document's exact rules state, so facts a baseline wildcard merely
// filled are never credited to the user layer. Baseline is not that gate and
// must not be used as one: it only says some rule named the model, while an
// exact rule that states one group leaves the other groups to the baseline
// (and a matching non-glob site rule now clears Baseline without stating every
// group). The declaration alone decides which groups are user facts.
func (m *modelsService) declaredFactsOf(providerID, modelID string) *modelcfg.ProbeModelFacts {
	view, ok := m.resolution.Find(providerID, modelID)
	if !ok {
		return nil
	}
	return &modelcfg.ProbeModelFacts{
		ContextWindow:   view.Properties.ContextWindow,
		MaxOutputTokens: view.Options.MaxOutputTokens.Max,
		Reasoning: &modelcfg.ReasoningFacts{
			Supported: len(view.Options.ReasoningLevel.Values) > 0,
			Levels:    append([]string{}, view.Options.ReasoningLevel.Values...),
		},
		InputModalities: declaredModalities(view.Properties.InputFormat),
		SupportsTools:   &view.Properties.SupportsToolCall,
	}
}

// declaredModalities reads the resolved input-modality set. It is always
// non-nil because the resolved view IS a declaration: an all-false set means
// text-only, not "unknown".
func declaredModalities(format modelcfg.MediaIn) []string {
	modalities := make([]string, 0, 5)
	for _, row := range []struct {
		name    string
		enabled bool
	}{
		{"text", format.Text},
		{"image", format.Image},
		{"audio", format.Audio},
		{"video", format.Video},
		{"pdf", format.PDF},
	} {
		if row.enabled {
			modalities = append(modalities, row.name)
		}
	}
	return modalities
}

// probeProtocol maps the document's canonical API type onto the wire
// protocol provider.FetchRemoteModels understands.
func probeProtocol(apiType string) (string, error) {
	switch apiType {
	case modelcfg.APITypeOpenAIChatCompletions:
		return provider.ProtocolOpenAI, nil
	case modelcfg.APITypeOpenAIResponses:
		return provider.ProtocolOpenAIResponses, nil
	case modelcfg.APITypeAnthropicMessages:
		return provider.ProtocolAnthropic, nil
	default:
		return "", fmt.Errorf("api type %q has no probe request", apiType)
	}
}

// probeFailureMessage renders a discovery failure without the request URL.
// A *url.Error repeats the full URL (which may carry query parameters), and
// the probe's contract is that no configured value leaks through the failure
// text; the transport cause alone is enough to act on.
func probeFailureMessage(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return "model discovery request failed: " + urlErr.Err.Error()
	}
	return err.Error()
}

// probeAuthRejected reports whether the discovery failure was the endpoint
// refusing the credential (401/403). FetchRemoteModels reports a non-200 as
// "model discovery: GET /models returned N"; the status code is the only
// signal it exposes, and matching it is what lets the probe answer needs_auth
// instead of a generic unreachable.
func probeAuthRejected(message string) bool {
	return strings.Contains(message, "returned 401") || strings.Contains(message, "returned 403")
}
