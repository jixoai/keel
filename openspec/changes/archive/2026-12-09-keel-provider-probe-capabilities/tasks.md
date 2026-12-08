# Tasks: keel-provider-probe-capabilities

> Scope: per-model capability discovery through the provider probe, read from
> the three mainstream `/models` shapes, merged with a documented fallback
> chain, and shown/editable in Add Provider's fourth step. No request-path
> reasoning mapping change; no online evaluation; no external catalog service.

## 1. Discovery layer

- [x] 1.1 `provider.FetchRemoteModels` returns structured entries (`id`,
      `displayName`, optional properties) instead of bare ids; the sorted,
      deduplicated id list remains available to existing callers. Evidence:
      `internal/provider/modelfetch.go`.
- [x] 1.2 Parse OpenAI-compatible extensions (`context_window`,
      `max_output_tokens`, `capabilities`, `supports_reasoning`, modality lists,
      `supported_parameters`), Anthropic official fields (`max_input_tokens`,
      `max_tokens`, `capabilities.image_input/thinking/tool_use`), and Ollama
      `details`/`model_info` `context_length` under `data` or `models` arrays.
      Unrecognized fields ignored; no model array is an error. Evidence:
      `internal/provider/modelfetch_test.go` (6 cases).

## 2. Probe contract and fallback

- [x] 2.1 `modelcfg.ProviderProbe` gains `modelDetails[]` (`contextWindow`,
      `maxOutputTokens`, `supportsReasoning`, `reasoningLevels`,
      `supportsImage`, `supportsTools`, `source`); existing fields unchanged.
      Evidence: `internal/modelcfg/probe.go`.
- [x] 2.2 Deterministic group-by-group merge: exact document declaration
      (`user`) → upstream (`upstream`) → built-in catalog by provider id then
      same-protocol same-id (`catalog`) → conservative default 128K/4K/no
      reasoning/text-only/no tools (`heuristic`). Evidence:
      `modelcfg.BuildProbeModels`, `CatalogModelFacts`,
      `ExactModelDeclaration`; `internal/modelcfg/probe_test.go` (9 cases).
- [x] 2.3 `servicehost.ProbeProvider` wires the document's exact declarations
      and the merge into the probe; the demo protocol keeps answering with no
      fabricated rows. Evidence: `internal/servicehost/probe.go`,
      `internal/servicehost/probe_test.go` (6 new cases over three upstream
      shapes plus an unknown model).

## 3. Surfaces

- [x] 3.1 `keel model provider test` prints the per-model table (id, context,
      output, reasoning, image, tools, source). Evidence:
      `cmd/keel/model.go`, `cmd/keel/model_test.go`.
- [x] 3.2 Add Provider's fourth step shows each model's facts summary and source
      badge in the reader's words; an unrecognized row says so explicitly.
      Evidence: `web/src/screens/settings.tsx`, `ProviderAddCapabilityPanel`.
- [x] 3.3 The parameter panel edits context window, output cap, tools, image,
      reasoning and levels, with a live preview; an undiscovered model shows the
      "no parameters discovered" empty state instead of a fabricated seed.
      Evidence: same file; `web/src/data/probe-capabilities.ts`.
- [x] 3.4 The final save writes only changed groups as one exact
      `providerModelRules` entry per changed model; an untouched form writes
      nothing; a blanked limit is `null` and reasoning-off is the single `off`
      level. Evidence: `web/src/data/probe-capabilities.test.ts` (7 cases).

## 4. Web data layer

- [x] 4.1 `ProviderProbeView` gains `modelDetails?: ProbeModelView[]` and the
      `ProbeModelSource` vocabulary; the HTTP parser drops id-less rows and
      normalizes a missing/unknown source to `heuristic`. Evidence:
      `web/src/data/contract.ts`, `web/src/data/http.ts`.
- [x] 4.2 The development fixture answers a `modelDetails` line-up covering
      catalog, upstream and heuristic rows, so every source state and the
      empty-capability state are reachable in tests and evidence. Evidence:
      `web/src/data/fixture.ts` (`demoProbeModel`).

## 5. Tests

- [x] 5.1 Go: discovery shapes, merge precedence, source labeling, servicehost
      end-to-end over httptest OpenAI/Anthropic/Ollama + unknown model, demo
      no-fabrication, CLI table.
- [x] 5.2 Web: pure rules (`src/data/probe-capabilities.test.ts`) and the TUI
      flow (`src/screens/settings-provider-add.test.tsx`: facts/source display,
      editable panel and preview, save-writes-only-changed, empty state).
- [x] 5.3 Existing suites stay green: `internal/servicehost/probe_test.go`,
      `internal/harnessapi/provider_bootstrap_test.go`,
      `web/src/screens/settings-models.test.tsx`,
      `web/src/screens/settings-provider-add.test.tsx`.

## 6. Docs and spec

- [x] 6.1 `docs/MODEL-CATALOG.md` gains §4.1 (parse priority, recognized
      upstream fields, heuristic boundary, UI behavior), the ZCode/DSH
      comparison row, and the test list.
- [x] 6.2 OpenSpec change (proposal + model-catalog delta + this tasks list)
      validates with `openspec validate --strict`.

## Known gaps (P2)

- [ ] 6.3 The upstream vocabulary is the mainstream set; a vendor-specific
      capability object outside it is ignored (by design) and the row falls
      back to catalog/heuristic. Extending the list is a follow-up when a real
      gateway publishes something new.
- [ ] 6.4 `reasoningLevels` are runtime levels only; a vendor level vocabulary
      outside the closed set (for example `none|minimal|standard|deep`) is
      filtered. Mapping vendor vocabularies onto runtime levels belongs to the
      request-path work this change explicitly leaves alone.
- [ ] 6.5 `/api/show` (Ollama's richer per-model endpoint) is not called: one
      request per probe is the cost boundary. If Ollama deployments need
      parameter sizes, a follow-up may add a single-model request.
