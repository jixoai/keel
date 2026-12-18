package mediawiring

// Vision grounding assembly (change keel-cu-ownerbot-team, task 4.2a).
//
// The provider is tenant configuration, never a model argument:
//
//  1. the tenant's default selection when it names a usable vision target;
//  2. the first TypeSafe/Jev decision model (box answers are native);
//  3. the first llm model declaring image input on an OpenAI-compatible wire.
//
// A decision candidate is called through the existing System One adapter with
// a box question and a streamed image. An llm candidate is called through the
// OpenAI chat-completions wire with one image_url data URL. A missing
// credential keeps the tool and fails with typed missing_credentials; a
// missing base URL or unsupported wire omits the tool and records an issue.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/modelcfg"
)

type visionCandidate struct {
	provider modelcfg.ProviderView
	model    modelcfg.ModelView
	// kind is "decision" or "chat" (OpenAI-compatible vision chat).
	kind string
}

type visionIdentity struct {
	providerID string
	modelID    string
}

// declaredModelIdentities returns the provider/model pairs the tenant document
// explicitly declares. The embedded catalog supplies baseline facts for many
// model ids; those are not a deployment choice and must not silently turn on
// vision_ground.
func declaredModelIdentities(raw json.RawMessage) map[visionIdentity]bool {
	out := map[visionIdentity]bool{}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return out
	}
	var document struct {
		Providers []struct {
			ID       string   `json:"id"`
			ModelIDs []string `json:"modelIds"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return out
	}
	for _, provider := range document.Providers {
		for _, modelID := range provider.ModelIDs {
			out[visionIdentity{providerID: strings.TrimSpace(provider.ID), modelID: strings.TrimSpace(modelID)}] = true
		}
	}
	return out
}

// visionCandidates returns the tenant's grounding providers in preference
// order. Selection is never taken from the model: the tool schema has no model
// argument. Only tenant-declared provider/model identities are eligible.
func visionCandidates(resolved resolved, opts Options) []visionCandidate {
	declared := declaredModelIdentities(opts.Models)
	seen := map[visionIdentity]bool{}
	out := make([]visionCandidate, 0, 2)
	add := func(candidate modelCandidate) {
		vision, ok := visionCandidateFor(candidate, declared)
		if !ok {
			return
		}
		identity := visionIdentity{providerID: vision.provider.ProviderID, modelID: vision.model.ModelID}
		if seen[identity] {
			return
		}
		seen[identity] = true
		out = append(out, vision)
	}
	if resolved.selection.ProviderID != "" || resolved.selection.ModelID != "" {
		if candidate, ok := findAnyModel(resolved, resolved.selection.ProviderID, resolved.selection.ModelID); ok {
			add(candidate)
		}
	}
	for _, provider := range resolved.resolution.Providers {
		if provider.API.Type == modelcfg.APITypeDemo || !provider.Executable {
			continue
		}
		for _, model := range provider.Models {
			if model.Enabled && model.ProviderType == FamilyDecision {
				add(modelCandidate{provider: provider, model: model})
			}
		}
	}
	for _, provider := range resolved.resolution.Providers {
		if provider.API.Type == modelcfg.APITypeDemo || !provider.Executable {
			continue
		}
		for _, model := range provider.Models {
			if model.Enabled && model.ProviderType == modelcfg.ProviderTypeLLM {
				add(modelCandidate{provider: provider, model: model})
			}
		}
	}
	return out
}

func visionCandidateFor(candidate modelCandidate, declared map[visionIdentity]bool) (visionCandidate, bool) {
	if !candidate.model.Enabled {
		return visionCandidate{}, false
	}
	if !declared[visionIdentity{providerID: candidate.provider.ProviderID, modelID: candidate.model.ModelID}] {
		return visionCandidate{}, false
	}
	if candidate.model.ProviderType == FamilyDecision {
		config := candidate.provider.Decision
		if config == nil || strings.TrimSpace(config.Adapter) == "" {
			return visionCandidate{}, false
		}
		if !decisionSupportsBox(config.Adapter, candidate.model.ModelID) {
			return visionCandidate{}, false
		}
		return visionCandidate{provider: candidate.provider, model: candidate.model, kind: "decision"}, true
	}
	if candidate.model.ProviderType != modelcfg.ProviderTypeLLM {
		return visionCandidate{}, false
	}
	if !candidate.model.Properties.InputFormat.Image {
		return visionCandidate{}, false
	}
	if candidate.model.API.Type != modelcfg.APITypeOpenAIChatCompletions {
		return visionCandidate{}, false
	}
	return visionCandidate{provider: candidate.provider, model: candidate.model, kind: "chat"}, true
}

func decisionSupportsBox(adapter, model string) bool {
	descriptor, err := mediaadapter.DecisionCapabilities(adapter, model)
	if err != nil {
		return false
	}
	for _, questionType := range descriptor.QuestionTypes {
		if questionType == mediaadapter.QuestionBox {
			return true
		}
	}
	return false
}

// findAnyModel resolves one exact provider/model identity in any family.
func findAnyModel(resolved resolved, providerID, modelID string) (modelCandidate, bool) {
	for _, provider := range resolved.resolution.Providers {
		if providerID != "" && provider.ProviderID != providerID {
			continue
		}
		for _, model := range provider.Models {
			if modelID != "" && model.ModelID != modelID {
				continue
			}
			if model.ProviderType != FamilyDecision && model.ProviderType != modelcfg.ProviderTypeLLM {
				continue
			}
			if model.Enabled {
				return modelCandidate{provider: provider, model: model}, true
			}
		}
	}
	return modelCandidate{}, false
}

type failingVisionProvider struct {
	reason string
}

func (p *failingVisionProvider) Ground(context.Context, mediaadapter.VisionRequest) (*mediaadapter.VisionResult, error) {
	return nil, missingCredential(FamilyVision, "ground", p.reason)
}

func buildVisionTool(resolved resolved, opts Options) (agentcore.AgentTool, FamilyState, []modelcfg.Issue) {
	candidates := visionCandidates(resolved, opts)
	if len(candidates) == 0 {
		return nil, FamilyState{Family: FamilyVision}, nil
	}
	var issues []modelcfg.Issue
	var last FamilyState
	for _, candidate := range candidates {
		tool, state, candidateIssues := buildVisionCandidate(candidate, opts)
		last = state
		if tool != nil {
			return tool, state, candidateIssues
		}
		issues = append(issues, candidateIssues...)
	}
	return nil, last, issues
}

func buildVisionCandidate(candidate visionCandidate, opts Options) (agentcore.AgentTool, FamilyState, []modelcfg.Issue) {
	state := FamilyState{Family: FamilyVision}
	state.Configured = true
	state.ProviderID, state.ModelID = candidate.provider.ProviderID, candidate.model.ModelID

	var provider mediaadapter.VisionProvider
	switch candidate.kind {
	case "decision":
		config := candidate.provider.Decision
		if config == nil || strings.TrimSpace(config.Adapter) == "" {
			state.Reason = "decision provider must declare an adapter"
			return nil, state, []modelcfg.Issue{issue(candidate.provider.ProviderID, "decision.adapter",
				"decision provider must declare an adapter (typesafe also provides box answers)")}
		}
		key, reason := credential(opts, candidate.provider)
		if reason != "" {
			state.Reason = reason
			provider = &failingVisionProvider{reason: reason}
			break
		}
		client, err := mediaadapter.NewDecisionClient(mediaadapter.DecisionConfig{
			Adapter:         config.Adapter,
			BaseURL:         candidate.provider.API.BaseURL,
			APIKey:          key,
			Model:           candidate.model.ModelID,
			ProtocolVersion: config.ProtocolVersion,
			Client:          httpClient(opts),
			AllowAnonymous:  candidate.provider.Access.CredentialFree(),
		})
		if err != nil {
			state.Reason = err.Error()
			return nil, state, []modelcfg.Issue{issue(candidate.provider.ProviderID, "vision", err.Error())}
		}
		provider = &mediaadapter.DecisionVisionProvider{Client: client, Store: opts.Artifacts}
	case "chat":
		if strings.TrimSpace(candidate.provider.API.BaseURL) == "" {
			state.Reason = "provider has no base URL"
			return nil, state, []modelcfg.Issue{issue(candidate.provider.ProviderID, "api.baseUrl", "base URL is required")}
		}
		key, reason := credential(opts, candidate.provider)
		if reason != "" {
			state.Reason = reason
			provider = &failingVisionProvider{reason: reason}
			break
		}
		client, err := mediaadapter.NewVisionChatProvider(mediaadapter.VisionChatConfig{
			BaseURL:        candidate.provider.API.BaseURL,
			APIKey:         key,
			Model:          candidate.model.ModelID,
			Store:          opts.Artifacts,
			Client:         httpClient(opts),
			AllowAnonymous: candidate.provider.Access.CredentialFree(),
		})
		if err != nil {
			state.Reason = err.Error()
			return nil, state, []modelcfg.Issue{issue(candidate.provider.ProviderID, "vision", err.Error())}
		}
		provider = client
	default:
		return nil, state, nil
	}
	adapter := &mediaadapter.VisionAdapter{
		Provider:   provider,
		References: references(opts),
		DeskFrames: opts.DeskFrames,
		MaxBytes:   opts.MaxAssetBytes,
	}
	state.Wired = true
	return mediaadapter.NewVisionGroundTool(adapter), state, nil
}
