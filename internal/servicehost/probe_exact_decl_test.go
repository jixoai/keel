package servicehost

// Provider probe declaration tests for issue #100 (P1-1): the probe's
// source=user claim must describe the rules that would execute, whichever
// layer (global modelRules, modelApiRules, siteRules, providerModelRules)
// supplies them. Before the fix the declaration scan read only
// providerModelRules, so a provider whose model was configured by a global
// rule was labeled catalog/heuristic with facts the executor would never use.
//
// The siteRules cases pin the second half of the contract: a rule without a
// glob names the model (it must clear the resolver's Baseline so the attempt
// uses the window), while a rule with a glob names a family and must not be
// reported as an exact declaration. The cleared-group cases pin the executed
// value on a user-sourced row.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/kernel"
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
	// The attempt is the other half of the contract: a context window the
	// resolver treats as baseline-derived is withheld from compaction, so a
	// user-labeled row must match what the attempt actually uses. This is the
	// check that catches a rule layer (siteRules) declaring facts without
	// clearing Baseline.
	active, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(fmt.Sprintf(`{"providerId":"gw","modelId":%q}`, modelID)))
	if err != nil {
		t.Fatalf("Resolve %s: %v", modelID, err)
	}
	if row.ContextWindow != active.ContextWindow {
		t.Fatalf("contextWindow = %d, the attempt would use %d", row.ContextWindow, active.ContextWindow)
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
	// A site rule without a glob names the model, so the resolver must not keep
	// treating the model as baseline-derived (that is what withheld the window
	// from the attempt before this fix).
	if view, ok := service.resolution.Find("gw", exactDeclModelID); !ok || view.Baseline {
		t.Fatalf("a non-glob site rule must clear Baseline: view=%+v found=%v", view, ok)
	}
}

// TestProviderProbeGlobSiteRuleIsNotAUserDeclaration: a site rule with a model
// glob names a family, not the model. It must not label the row user, and the
// resolver must keep the model baseline-derived (so the attempt withholds the
// window instead of compacting at a family guess).
func TestProviderProbeGlobSiteRuleIsNotAUserDeclaration(t *testing.T) {
	upstream := exactDeclUpstream(t, exactDeclModelID)
	probe, service := exactDeclProbeAt(t, upstream.URL+"/v1", map[string]any{
		"siteRules": []any{map[string]any{
			"match":   "*",
			"baseUrl": upstream.URL + "/v1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow": 32000,
			}},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source == modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q; a glob site rule names a family, not this model", row.Source)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if !view.Baseline {
		t.Fatalf("a glob site rule must leave the model baseline-derived: %#v", view)
	}
	active, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(fmt.Sprintf(`{"providerId":"gw","modelId":%q}`, exactDeclModelID)))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if active.ContextWindow != 0 {
		t.Fatalf("attempt contextWindow = %d, want the baseline window withheld", active.ContextWindow)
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
	// The cleared group must show the executed value, not the catalog's 128K:
	// this row is labeled user, so 128000 would contradict "保存后按它执行".
	if row.ContextWindow != 0 {
		t.Fatalf("contextWindow = %d; a cleared group must report the executed 0, not a lower layer's guess", row.ContextWindow)
	}
	if view.Baseline {
		t.Fatal("the provider rule names the model, so it must not be baseline-derived")
	}
	// With the window cleared the model is not executable (the view carries the
	// contextWindow issue); there is no attempt to compare against, and the
	// row's 0 is the resolved view's value.
	if view.Executable {
		t.Fatal("a model whose context window is cleared must not be executable")
	}
	if row.SupportsTools != view.Properties.SupportsToolCall || row.SupportsTools {
		t.Fatalf("cleared declaration must not fabricate tools: row=%v executed=%v", row.SupportsTools, view.Properties.SupportsToolCall)
	}
}

// TestProviderProbeClearOnlyDocumentFallsBack: a document whose only statement
// is a null clear declares no group, so the row is not user-sourced and falls
// through the fallback chain (issue #100's second example). This is the
// documented boundary of the P1-1 fix: the row says catalog, it does not claim
// the configured model's facts.
func TestProviderProbeClearOnlyDocumentFallsBack(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow": nil,
			}},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceCatalog {
		t.Fatalf("source = %q; a clear-only document declares nothing", row.Source)
	}
	if row.ContextWindow != 128000 {
		t.Fatalf("contextWindow = %d, want the catalog's 128000 fallback", row.ContextWindow)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Baseline {
		t.Fatal("a providerModelRules entry names the model, so it must not be baseline-derived")
	}
	if view.Properties.ContextWindow != 0 {
		t.Fatalf("executed contextWindow = %d, want the clear (0)", view.Properties.ContextWindow)
	}
}
