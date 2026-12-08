package servicehost

// Provider probe declaration tests for issue #100 (P1-1): the probe's
// source=user claim must describe the rules that would execute, whichever
// layer (global modelRules, modelApiRules, siteRules, providerModelRules)
// supplies them. Before the fix the declaration scan read only
// providerModelRules, so a provider whose model was configured by a global
// rule was labeled catalog/heuristic with facts the executor would never use.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/modelcfg"
)

// exactDeclModelID is a builtin catalog id, so the non-declared groups (output
// cap, reasoning vocabulary, image) have a catalog fact to fall back to in both
// the probe and the resolver. The declared groups are what each test varies.
const exactDeclModelID = "deepseek-v4.1-flash"

// exactDeclUpstream serves the bare model id: the upstream publishes no
// capability field, so a fact on the probe row must come from the document or
// the catalog, never from the wire.
func exactDeclUpstream(t *testing.T, modelID string) *httptest.Server {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeProbeJSON(w, map[string]any{"data": []any{map[string]any{"id": modelID}}})
	}))
	t.Cleanup(upstream.Close)
	return upstream
}

// exactDeclProbe runs one probe against a tenant document that carries the
// supplied rule sections and one provider pointing at the fake upstream.
func exactDeclProbe(t *testing.T, rules map[string]any) (modelcfg.ProviderProbe, *modelsService) {
	t.Helper()
	upstream := exactDeclUpstream(t, exactDeclModelID)
	return exactDeclProbeAt(t, upstream.URL+"/v1", rules)
}

// exactDeclProbeAt is exactDeclProbe with an explicit provider base URL.
func exactDeclProbeAt(t *testing.T, baseURL string, rules map[string]any) (modelcfg.ProviderProbe, *modelsService) {
	t.Helper()
	document := map[string]any{
		"schemaVersion": 1,
		"providers": []any{map[string]any{
			"id":       "gw",
			"name":     "gw",
			"api":      map[string]any{"type": modelcfg.APITypeOpenAIChatCompletions, "baseUrl": baseURL},
			"access":   map[string]any{"type": "api-key", "env": "GW_KEY"},
			"modelIds": []any{exactDeclModelID},
		}},
	}
	for key, value := range rules {
		document[key] = value
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	service := buildProbeService(t, string(raw), map[string]string{"GW_KEY": "probe-key"})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || probe.Status != modelcfg.ProbeStatusReady {
		t.Fatalf("probe = %+v, want ready", probe)
	}
	return probe, service
}

// exactDeclAssertMatchesExecution compares every exported capability group of
// the probe row with the resolved view the executor would use. It is the
// end-to-end form of "an exact declaration is what would execute".
func exactDeclAssertMatchesExecution(t *testing.T, service *modelsService, probe modelcfg.ProviderProbe, modelID string) modelcfg.ProbeModel {
	t.Helper()
	row := probeRow(t, probe, modelID)
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q, want user (the declaration is what executes)", row.Source)
	}
	view, ok := service.resolution.Find("gw", modelID)
	if !ok {
		t.Fatalf("model %s not resolved", modelID)
	}
	if row.ContextWindow != view.Properties.ContextWindow {
		t.Fatalf("contextWindow = %d, executed = %d", row.ContextWindow, view.Properties.ContextWindow)
	}
	if row.MaxOutputTokens != view.Options.MaxOutputTokens.Max {
		t.Fatalf("maxOutputTokens = %d, executed = %d", row.MaxOutputTokens, view.Options.MaxOutputTokens.Max)
	}
	if row.SupportsReasoning != (len(view.Options.ReasoningLevel.Values) > 0) {
		t.Fatalf("supportsReasoning = %v, executed levels = %v", row.SupportsReasoning, view.Options.ReasoningLevel.Values)
	}
	if got, want := strings.Join(row.ReasoningLevels, ","), strings.Join(view.Options.ReasoningLevel.Values, ","); got != want {
		t.Fatalf("reasoningLevels = %q, executed = %q", got, want)
	}
	if row.SupportsImage != view.Properties.InputFormat.Image {
		t.Fatalf("supportsImage = %v, executed = %v", row.SupportsImage, view.Properties.InputFormat.Image)
	}
	if row.SupportsTools != view.Properties.SupportsToolCall {
		t.Fatalf("supportsTools = %v, executed = %v", row.SupportsTools, view.Properties.SupportsToolCall)
	}
	return row
}

// TestProviderProbeGlobalModelRuleIsUserSource: a non-glob global modelRules
// entry is an exact declaration, so the row is source=user carrying the
// executor's numbers rather than the catalog's baseline.
func TestProviderProbeGlobalModelRuleIsUserSource(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
	})
	row := exactDeclAssertMatchesExecution(t, service, probe, exactDeclModelID)
	if row.ContextWindow != 32000 || row.SupportsTools {
		t.Fatalf("declared facts not reported: %+v", row)
	}
}

// TestProviderProbeModelAPIRuleIsUserSource: a modelApiRules entry naming the
// model and the provider's API type declares the model.
func TestProviderProbeModelAPIRuleIsUserSource(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"modelApiRules": []any{map[string]any{
			"match":   exactDeclModelID,
			"apiType": modelcfg.APITypeOpenAIChatCompletions,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    48000,
				"supportsToolCall": false,
			}},
		}},
	})
	row := exactDeclAssertMatchesExecution(t, service, probe, exactDeclModelID)
	if row.ContextWindow != 48000 || row.SupportsTools {
		t.Fatalf("declared facts not reported: %+v", row)
	}
}

// TestProviderProbeSiteRuleIsUserSource: a siteRules entry matching the
// provider's base URL (normalized) declares the model.
func TestProviderProbeSiteRuleIsUserSource(t *testing.T) {
	upstream := exactDeclUpstream(t, exactDeclModelID)
	// The rule's URL is normalized (scheme/host case, trailing slash) before
	// the match, exactly as the resolver does it.
	ruleURL := "HTTP://" + strings.TrimPrefix(upstream.URL, "http://") + "/v1/"
	probe, service := exactDeclProbeAt(t, upstream.URL+"/v1", map[string]any{
		"siteRules": []any{map[string]any{
			"match":   exactDeclModelID,
			"baseUrl": ruleURL,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    52000,
				"supportsToolCall": false,
			}},
		}},
	})
	row := exactDeclAssertMatchesExecution(t, service, probe, exactDeclModelID)
	if row.ContextWindow != 52000 || row.SupportsTools {
		t.Fatalf("declared facts not reported: %+v", row)
	}
}

// TestProviderProbeProviderRuleOverridesGlobal: providerModelRules is the last
// layer, so its context window wins while a group only the global rule states
// survives.
func TestProviderProbeProviderRuleOverridesGlobal(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow": 64000,
			}},
		}},
	})
	row := exactDeclAssertMatchesExecution(t, service, probe, exactDeclModelID)
	if row.ContextWindow != 64000 || row.SupportsTools {
		t.Fatalf("provider rule must override the global max while the global tools survive: %+v", row)
	}
}

// TestProviderProbeNullClearDoesNotCountAsDeclaration: clearing the context
// window is an instruction, not a declared fact. The surviving global group
// still labels the row user (never catalog), and its value matches execution.
func TestProviderProbeNullClearDoesNotCountAsDeclaration(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow": nil,
			}},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q; the surviving exact group must keep the row out of catalog", row.Source)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Properties.ContextWindow != 0 {
		t.Fatalf("executed contextWindow = %d, want the null clear (0)", view.Properties.ContextWindow)
	}
	if row.SupportsTools != view.Properties.SupportsToolCall || row.SupportsTools {
		t.Fatalf("cleared declaration must not fabricate tools: row=%v executed=%v", row.SupportsTools, view.Properties.SupportsToolCall)
	}
}
