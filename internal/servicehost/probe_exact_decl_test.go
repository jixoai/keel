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

// exactDeclBaseURL reads the resolved provider's base URL from the service, so a
// test can recompute the declaration through the exact same key the probe used.
func exactDeclBaseURL(t *testing.T, service *modelsService, providerID string) string {
	t.Helper()
	for _, view := range service.resolution.Providers {
		if view.ProviderID == providerID {
			return view.API.BaseURL
		}
	}
	t.Fatalf("provider %s not resolved", providerID)
	return ""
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

// ---- declared zero and nested null clear (issue #106) -----------------------
//
// The probe seam end to end: the editor's clear path (`{max:null}`), an explicit
// zero declaration (`contextWindow: 0`, `max: 0`) and a cleared level vocabulary
// must all report what the resolver executes, and a clear-only nested max must
// keep #100's catalog fallback for the report.

// TestProviderProbeNestedMaxNullIsAClear: clearing the output cap writes
// `options.maxOutputTokens = {max:null}` while the same rule declares the
// context window. The probe MUST classify the cap as cleared (not declared).
//
// Which claim this pins: the declaration reading (declaredGroups) only. A
// cleared group reports the executed 0 under both the pre-#106 and the #106
// `pick`, because the clear is what the view executes either way; the
// declared-zero reporting is pinned by TestProviderProbeDeclaredZero*.
func TestProviderProbeNestedMaxNullIsAClear(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{
				"properties": map[string]any{"contextWindow": 64000},
				"options":    map[string]any{"maxOutputTokens": map[string]any{"max": nil}},
			},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q; the declared window keeps the row user", row.Source)
	}
	if row.ContextWindow != 64000 {
		t.Fatalf("contextWindow = %d, want the declared 64000", row.ContextWindow)
	}
	if row.MaxOutputTokens != 0 {
		t.Fatalf("maxOutputTokens = %d; a nested null is a clear, the row must report the executed 0", row.MaxOutputTokens)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Options.MaxOutputTokens.Max != 0 {
		t.Fatalf("executed maxOutputTokens = %d, want the clear (0)", view.Options.MaxOutputTokens.Max)
	}
	if view.Executable {
		t.Fatal("a model whose output cap is cleared must not be executable")
	}
	// The declaration view is what the row classification reads: the cap is a
	// clear, not a stated group. The document the service resolves is the same
	// one the probe read.
	declaration := modelcfg.ExactModelDeclaration(service.document, "gw",
		modelcfg.APITypeOpenAIChatCompletions, exactDeclBaseURL(t, service, "gw"), exactDeclModelID)
	if declaration.MaxOutputTokens {
		t.Fatalf("maxOutputTokens = {max:null} states no limit, yet it was declared: %+v", declaration)
	}
	if !declaration.Cleared.MaxOutputTokens {
		t.Fatalf("cleared set = %+v, want maxOutputTokens", declaration.Cleared)
	}
	if !declaration.ContextWindow || !declaration.Capability() {
		t.Fatalf("the declared window keeps the row user-sourced: %+v", declaration)
	}
}

// TestProviderProbeDeclaredZeroContextWindow: an exact rule that states
// `contextWindow: 0` declares the executed value. The row must report 0, not
// the catalog's 128000, and the source stays user.
func TestProviderProbeDeclaredZeroContextWindow(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    0,
				"supportsToolCall": false,
			}},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.ContextWindow != 0 {
		t.Fatalf("contextWindow = %d; a declared 0 is the executed value, not the catalog's 128000", row.ContextWindow)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Properties.ContextWindow != 0 {
		t.Fatalf("executed contextWindow = %d, want the declared 0", view.Properties.ContextWindow)
	}
	if row.SupportsTools != view.Properties.SupportsToolCall || row.SupportsTools {
		t.Fatalf("declared tools must match execution: row=%v executed=%v", row.SupportsTools, view.Properties.SupportsToolCall)
	}
	// The groups the rule does not state still fall through: the catalog's 8192
	// output cap and level vocabulary are not replaced by the zero window.
	if row.MaxOutputTokens != 8192 {
		t.Fatalf("maxOutputTokens = %d, want the catalog's 8192 (undeclared group)", row.MaxOutputTokens)
	}
}

// TestProviderProbeDeclaredZeroMaxOutputTokens: `max: 0` is a declared fact
// (a model that accepts no output), so the row reports 0 rather than the
// catalog's 8192.
func TestProviderProbeDeclaredZeroMaxOutputTokens(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{
				"properties": map[string]any{"contextWindow": 64000},
				"options":    map[string]any{"maxOutputTokens": map[string]any{"max": 0}},
			},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.MaxOutputTokens != 0 {
		t.Fatalf("maxOutputTokens = %d; a declared 0 is the executed value, not the catalog's 8192", row.MaxOutputTokens)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Options.MaxOutputTokens.Max != 0 {
		t.Fatalf("executed maxOutputTokens = %d, want the declared 0", view.Options.MaxOutputTokens.Max)
	}
	if row.ContextWindow != view.Properties.ContextWindow {
		t.Fatalf("contextWindow = %d, executed = %d", row.ContextWindow, view.Properties.ContextWindow)
	}
}

// TestProviderProbeReasoningLevelValuesNullIsAClear: clearing the level
// vocabulary with `values: null` is a clear; an empty array is a stated
// no-vocabulary fact. Both keep the surviving declared group user-sourced.
func TestProviderProbeReasoningLevelValuesNullIsAClear(t *testing.T) {
	levels := func(values any) []any {
		return []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{
				"properties": map[string]any{"contextWindow": 64000},
				"options":    map[string]any{"reasoningLevel": map[string]any{"values": values}},
			},
		}}
	}
	clearedProbe, clearedService := exactDeclProbe(t, map[string]any{"providerModelRules": levels(nil)})
	clearedRow := probeRow(t, clearedProbe, exactDeclModelID)
	if clearedRow.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q; the declared window keeps the row user", clearedRow.Source)
	}
	if clearedRow.SupportsReasoning || len(clearedRow.ReasoningLevels) != 0 {
		t.Fatalf("a cleared level vocabulary must report none: %+v", clearedRow)
	}
	clearedView, ok := clearedService.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if len(clearedView.Options.ReasoningLevel.Values) != 0 {
		t.Fatalf("executed levels = %v, want the clear (none)", clearedView.Options.ReasoningLevel.Values)
	}
	// Both shapes report "no reasoning" on the row, so the classification is what
	// distinguishes them: null is a clear, which the declaration view must say.
	clearedDeclaration := modelcfg.ExactModelDeclaration(clearedService.document, "gw",
		modelcfg.APITypeOpenAIChatCompletions, exactDeclBaseURL(t, clearedService, "gw"), exactDeclModelID)
	if clearedDeclaration.Reasoning {
		t.Fatalf("values:null states no level vocabulary, yet reasoning was declared: %+v", clearedDeclaration)
	}
	if !clearedDeclaration.Cleared.Reasoning {
		t.Fatalf("cleared set = %+v, want reasoning", clearedDeclaration.Cleared)
	}

	statedProbe, statedService := exactDeclProbe(t, map[string]any{"providerModelRules": levels([]any{})})
	row := probeRow(t, statedProbe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.SupportsReasoning || len(row.ReasoningLevels) != 0 {
		t.Fatalf("values:[] states an empty vocabulary: %+v", row)
	}
	view, ok := statedService.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Baseline {
		t.Fatal("an exact rule names the model, so it must not be baseline-derived")
	}
	if len(view.Options.ReasoningLevel.Values) != 0 {
		t.Fatalf("executed levels = %v, want the stated empty set", view.Options.ReasoningLevel.Values)
	}
	// An empty array is a stated group: the declaration claims it and reports no
	// clear, so a client can tell "no levels by declaration" from "cleared".
	statedDeclaration := modelcfg.ExactModelDeclaration(statedService.document, "gw",
		modelcfg.APITypeOpenAIChatCompletions, exactDeclBaseURL(t, statedService, "gw"), exactDeclModelID)
	if !statedDeclaration.Reasoning || statedDeclaration.Cleared.Reasoning {
		t.Fatalf("values:[] is a stated group, not a clear: %+v", statedDeclaration)
	}
}

// TestProviderProbeClearOnlyNestedMaxFallsBack: a document whose only statement
// for the model is a nested max clear declares nothing, so the report falls
// through to the catalog (8192) while execution carries the cleared 0. This is
// #100's second-example boundary, restated for the nested shape.
func TestProviderProbeClearOnlyNestedMaxFallsBack(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{"options": map[string]any{
				"maxOutputTokens": map[string]any{"max": nil},
			}},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	if row.Source != modelcfg.ProbeSourceCatalog {
		t.Fatalf("source = %q; a clear-only document declares nothing", row.Source)
	}
	if row.MaxOutputTokens != 8192 {
		t.Fatalf("maxOutputTokens = %d, want the catalog's 8192 fallback", row.MaxOutputTokens)
	}
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if view.Options.MaxOutputTokens.Max != 0 {
		t.Fatalf("executed maxOutputTokens = %d, want the clear (0)", view.Options.MaxOutputTokens.Max)
	}
	if view.Baseline {
		t.Fatal("a providerModelRules entry names the model, so it must not be baseline-derived")
	}
}

// TestProviderProbePatchOnlyContainerFallsThrough (review P1, issue #106): a
// tenant rule that only rewrites the output limit's request patch
// (`maxOutputTokens: {map: …}`) while declaring the context window must leave
// the output group to the catalog. The row and the resolved execution agree on
// the catalog's 8192 and its level vocabulary; before the fix the group was
// classified as cleared, so the row said 0 / no reasoning on a source=user row
// while the view executed 8192 / [off..high].
func TestProviderProbePatchOnlyContainerFallsThrough(t *testing.T) {
	probe, service := exactDeclProbe(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    exactDeclModelID,
			"config": map[string]any{
				"properties": map[string]any{"contextWindow": 64000},
				"options": map[string]any{"maxOutputTokens": map[string]any{
					// A patch-only container: how the limit is sent, not what it is.
					"map": map[string]any{"": map[string]any{}, "long": map[string]any{"max_tokens": 2048}},
				}},
			},
		}},
	})
	row := probeRow(t, probe, exactDeclModelID)
	view, ok := service.resolution.Find("gw", exactDeclModelID)
	if !ok {
		t.Fatalf("model %s not resolved", exactDeclModelID)
	}
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q; the declared window keeps the row user", row.Source)
	}
	if row.ContextWindow != 64000 || view.Properties.ContextWindow != 64000 {
		t.Fatalf("context window = %d / executed %d, want the declared 64000", row.ContextWindow, view.Properties.ContextWindow)
	}
	// The patch-only group falls through: both sides keep the catalog's limit.
	if view.Options.MaxOutputTokens.Max != 8192 {
		t.Fatalf("executed maxOutputTokens = %d, want the catalog's 8192", view.Options.MaxOutputTokens.Max)
	}
	if row.MaxOutputTokens != view.Options.MaxOutputTokens.Max {
		t.Fatalf("row maxOutputTokens = %d, executed = %d; the row must not report a clear", row.MaxOutputTokens, view.Options.MaxOutputTokens.Max)
	}
	if row.SupportsReasoning != (len(view.Options.ReasoningLevel.Values) > 0) ||
		strings.Join(row.ReasoningLevels, ",") != strings.Join(view.Options.ReasoningLevel.Values, ",") {
		t.Fatalf("row reasoning = %v %v, executed = %v", row.SupportsReasoning, row.ReasoningLevels, view.Options.ReasoningLevel.Values)
	}
	declaration := modelcfg.ExactModelDeclaration(service.document, "gw",
		modelcfg.APITypeOpenAIChatCompletions, exactDeclBaseURL(t, service, "gw"), exactDeclModelID)
	if declaration.MaxOutputTokens || declaration.Cleared.MaxOutputTokens || declaration.Cleared.Reasoning {
		t.Fatalf("a patch-only container states and clears nothing: %+v", declaration)
	}
	if !declaration.ContextWindow {
		t.Fatalf("the declared window must stay declared: %+v", declaration)
	}
}
