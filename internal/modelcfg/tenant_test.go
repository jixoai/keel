package modelcfg

import (
	"testing"
)

// TestTenantAddsModelToCatalogProvider pins the membership union: a tenant adds
// a model to a shipped provider without restating its endpoint or access.
func TestTenantAddsModelToCatalogProvider(t *testing.T) {
	cat := newTestCatalog(t, nil)
	overlay := mustOverlay(t, map[string]any{
		"providers": []any{
			map[string]any{"id": "chat", "modelIds": []any{"chat-extra-model"}},
		},
		"providerModelRules": []any{
			map[string]any{
				"providerId": "chat",
				"modelId":    "chat-extra-model",
				"config":     baselineModelRule()["config"],
			},
		},
	}, LegacyAgent{})
	resolution := resolveFrom(t, cat, overlay)
	provider := mustFindProvider(t, resolution, "chat")
	ids := make([]string, 0, len(provider.Models))
	for _, model := range provider.Models {
		ids = append(ids, model.ModelID)
	}
	if len(ids) != 2 || ids[0] != "deepseek-v4.1-flash" || ids[1] != "chat-extra-model" {
		t.Fatalf("chat models = %v, want catalog member first then the tenant addition", ids)
	}
	model := mustFindModel(t, resolution, "chat", "chat-extra-model")
	if !model.Executable || !model.Selectable {
		t.Fatalf("tenant-added model must be executable, issues: %v", issueMessages(model.Issues))
	}
}

// TestTenantRuleAppendsAfterCatalogRule pins the priority rule: tenant rules are
// appended, so inside their layer they patch over the shipped rule.
func TestTenantRuleAppendsAfterCatalogRule(t *testing.T) {
	cat := newTestCatalog(t, nil)
	overlay := mustOverlay(t, map[string]any{
		"modelRules": []any{
			map[string]any{
				"match":  "deepseek-v4.1-flash",
				"config": map[string]any{"properties": map[string]any{"contextWindow": 64000}},
			},
		},
	}, LegacyAgent{})
	resolution := resolveFrom(t, cat, overlay)
	model := mustFindModel(t, resolution, "chat", "deepseek-v4.1-flash")
	if model.Properties.ContextWindow != 64000 {
		t.Fatalf("contextWindow = %d, want the tenant rule's 64000", model.Properties.ContextWindow)
	}
	// The tenant rule did not delete the shipped rule: a field it does not
	// mention keeps the catalog value.
	if !model.Properties.SupportsToolCall {
		t.Fatalf("appending a rule must not drop the catalog baseline: %#v", model.Properties)
	}
}

// TestTenantProviderPatchRequiresID pins the shape check on sparse entries.
func TestTenantProviderPatchRequiresID(t *testing.T) {
	if _, err := OverlayFromDocument([]byte(`{"providers":[{"api":{"baseUrl":"https://x"}}]}`), LegacyAgent{}); err == nil {
		t.Fatal("a provider patch without an id must be rejected")
	}
	if _, err := OverlayFromDocument([]byte(`{"providers":[{"id":"chat","api":{"type":"bogus"}}]}`), LegacyAgent{}); err == nil {
		t.Fatal("an unknown api.type must be rejected")
	}
}

// TestAPIMediaWireVocabulary pins the task-job wire selector: the token is
// accepted on an image/video provider, omitted keeps the legacy OpenAI-shaped
// behaviour, and an unknown token or a non-media family is refused rather than
// guessed.
func TestAPIMediaWireVocabulary(t *testing.T) {
	valid := []string{
		`{"providers":[{"id":"img","type":"image","api":{"type":"openai-chat-completions","baseUrl":"https://apib.example/v1","wire":"task-job"},"access":{"type":"api-key","env":"K"},"modelIds":["m"]}]}`,
		`{"providers":[{"id":"vid","type":"video","api":{"type":"openai-chat-completions","baseUrl":"https://apib.example/v1","wire":"task-job"},"access":{"type":"api-key","env":"K"},"modelIds":["m"]}]}`,
		// An absent wire is the existing behaviour and stays valid.
		`{"providers":[{"id":"img","type":"image","api":{"type":"openai-chat-completions","baseUrl":"https://apib.example/v1"},"access":{"type":"api-key","env":"K"},"modelIds":["m"]}]}`,
	}
	for _, document := range valid {
		if _, err := OverlayFromDocument([]byte(document), LegacyAgent{}); err != nil {
			t.Fatalf("document must be accepted: %s (%v)", document, err)
		}
	}
	invalid := []string{
		// Unknown wire token: refused, never aliased.
		`{"providers":[{"id":"img","type":"image","api":{"type":"openai-chat-completions","baseUrl":"https://apib.example/v1","wire":"magic"},"access":{"type":"api-key","env":"K"},"modelIds":["m"]}]}`,
	}
	for _, document := range invalid {
		if _, err := OverlayFromDocument([]byte(document), LegacyAgent{}); err == nil {
			t.Fatalf("document must be refused: %s", document)
		}
	}
	// A media wire on a chat family is a configuration error. The family is
	// known only after the tenant patch merges into a provider view, so the
	// check runs during resolution (validateProviderConfig).
	overlay := mustOverlay(t, map[string]any{
		"providers": []any{
			map[string]any{
				"id":       "chat",
				"type":     "llm",
				"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": "https://apib.example/v1", "wire": "task-job"},
				"access":   map[string]any{"type": "none"},
				"modelIds": []any{"m"},
			},
		},
	}, LegacyAgent{})
	if _, err := NewResolver(newTestCatalog(t, nil), overlay); err == nil {
		t.Fatal("a media wire on a chat provider must be refused during resolution")
	}
}

// TestAPIMediaWireResolvesToTheProviderView pins that the selected wire travels
// with the resolved provider, so the media wiring reads one fact.
func TestAPIMediaWireResolvesToTheProviderView(t *testing.T) {
	cat := newTestCatalog(t, nil)
	overlay := mustOverlay(t, map[string]any{
		"providers": []any{
			map[string]any{
				"id":       "task-img",
				"type":     "image",
				"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": "https://apib.example/v1", "wire": "task-job"},
				"access":   map[string]any{"type": "none"},
				"modelIds": []any{"task-image-model"},
			},
		},
	}, LegacyAgent{})
	resolution := resolveFrom(t, cat, overlay)
	provider := mustFindProvider(t, resolution, "task-img")
	if provider.API.Wire != MediaWireTaskJob {
		t.Fatalf("provider api.wire = %q, want %q", provider.API.Wire, MediaWireTaskJob)
	}
	if !provider.Executable {
		t.Fatalf("a task-job provider without a credential must stay executable, issues: %v", issueMessages(provider.Issues))
	}
}
