# Tasks: keel-provider-real-payload

> Scope: make the provider probe read the real Magpie `/v1/models` payload —
> object modalities, the `tool_call` boolean, and display-name-vs-id
> resolution — with a recorded 365-entry fixture, and prove it against the
> real upstream end to end. No request-path change, no pagination, no vendor
> special-casing.

## 1. Discovery layer

- [x] 1.1 `provider.modalitiesOf` reads `modalities` as an object
      (`{input:[…], output:[…]}`) as well as the flat array forms; `output`
      and unknown keys are ignored, and a present-but-empty input list stays
      "not published". Evidence: `internal/provider/modelfetch.go`,
      `TestFetchRemoteModelsReadsModalityObjectForm`.
- [x] 1.2 `tool_call` joins the boolean key list (narrower spellings first,
      `supported_parameters` last). Evidence: same file,
      `TestFetchRemoteModelsReadsToolCallBoolean`.
- [x] 1.3 `provider.ResolveRemoteModel` resolves a reference by id (exact,
      case-insensitive) then by display name; ambiguous labels and unknown
      references are typed errors. Evidence: same file,
      `TestResolveRemoteModelPrefersTheID`.

## 2. Recorded payload regression

- [x] 2.1 Record the real 365-entry catalog as
      `testdata/provider-fixtures/models/magpie-models.json` (redacted: no key,
      no base URL, `pricing` and timestamps removed; every entry keeps its id,
      label, limits, modalities, reasoning and tool fields). Evidence:
      `TestParseRemoteModelsReadsMagpieFixture`.
- [x] 2.2 Replay the fixture through the real probe seam and assert
      `group/free` (ctx 983040, output 65536, image true, tools true,
      reasoning true, level high, source upstream), 294 image-capable rows and
      365 tool-capable rows; `models` stays a sorted plain id array. Evidence:
      `internal/servicehost/probe_test.go`,
      `TestProviderProbeReadsTheRealMagpiePayload`.

## 3. Add Provider surface

- [x] 3.1 The probe step resolves a typed display name against the answered
      lineup: a unique label becomes the wire id (visible confirmation),
      an ambiguous label asks for the id. Evidence:
      `web/src/data/probe-capabilities.ts` (`resolveProbeReference`),
      `web/src/screens/settings.tsx`, `probe-capabilities.test.ts`.
- [x] 3.2 The models step labels each model with the upstream's display name
      and keeps the wire id beside it; search matches both. Evidence: same
      files (`probeModelLabel`, `probeModelMatchesQuery`).

## 4. Real-upstream end-to-end

- [x] 4.1 Isolated `KEEL_HOME` + a binary rebuilt from the current source per
      run (headSha, Go version, build flags and artifact sha256 recorded) with
      the packaged web build: a provider added through the Settings API
      (`KEEL_AITEST_*` values, never logged) answers
      `POST /v1/providers/{id}/test` with 365 models, 365 `modelDetails`, 294
      image-capable and 365 tool-capable rows, and `group/free` ctx 983040 /
      output 65536 / image / tools / reasoning `high` / `source: upstream`.
      Evidence: `evidence/probe.json` (19/19 API checks, all labels+details);
      script `scripts/provider-real-payload-e2e.sh`.
- [x] 4.2 UI evidence: 9 screenshots of Add Provider's fourth step showing
      `free` (id `group/free`) with the upstream facts and the editable panel;
      the display-name assertion compares the whole label, and the search uses
      `latest` on `comcode/deepseek/deepseek-v4.1-flash` (a label absent from
      its id) instead of the `free` substring. `evidence/screens/`,
      `evidence/report.json` (16 checks, 0 failures). Script
      `scripts/provider-real-payload-e2e-ui.mjs`.
- [x] 4.3 A real `group/free` completion after saving the wire id (selected
      through the document, `reasoningLevel: high`, resolved `max_tokens` 8192
      ≥ 600) returns content `ok`, run `done`, 1 turn; the recording proxy
      proves the wire body carries `model: group/free`. Evidence:
      `evidence/probe.json` (`completion`, `wire`), `evidence/completion.json`,
      `evidence/wire.json`; `--wire` adds 5 assertions.
- [x] 4.4 The probe reports a `modelIds` entry that names a display name as a
      field-path issue naming the wire id (the P2 resolution: the label
      normalization is a UI convenience; the server resolves by id).
      Evidence: `TestProviderProbeReportsLabelInsteadOfID`.

## 5. Review round 2 (real upstream shapes)

- [x] 5.1 Anthropic official fields corrected: `pdf_input` is read into the
      modality set; `tool_use` is demoted to a third-party alias (the official
      `ModelCapabilities` set has no such key and publishes no client-tool
      fact); an official answer leaves tool support unpublished so the
      catalog/heuristic layers supply it. Evidence:
      `TestFetchRemoteModelsReadsAnthropicOfficialFields`,
      `TestFetchRemoteModelsReadsToolUseAsAThirdPartyAlias`,
      `TestProviderProbeReadsAnthropicOfficialFields`.
- [x] 5.2 OpenRouter's `context_length` (entry level and
      `top_provider.context_length`) is read as a window fallback; explicit
      `context_window`/`max_input_tokens` still win. Evidence:
      `TestFetchRemoteModelsReadsOpenRouterCatalogShape`,
      `TestFetchRemoteModelsPrefersExplicitWindowOverContextLength`.
- [x] 5.3 The demo probe fixture stops claiming `catalog` for
      `claude-sonnet-5` (not a catalog id); the row is the demo upstream's
      answer with the real effort levels, and the catalog badge stays on
      `deepseek-v4.1-flash`. Evidence: `web/src/data/fixture.ts`,
      `settings-provider-add.test.tsx` (31/31).
- [x] 5.5 The built-in catalog's Magpie entry names the real wire id
      (`group/free`), drops the id the gateway does not serve, and the free
      pricing rule follows the id; the demo fixture document and the settings
      test are synced. Evidence: `internal/modelcfg/catalog/builtin.json`,
      `TestEmbeddedCatalogResolves`, `web/src/data/fixture.ts`,
      `settings-models.test.tsx`.
- [x] 5.4 Spec and docs state the single-page boundary (Anthropic
      `after_id`/`before_id`, Ollama `/api/show`) instead of implying full
      pagination/detail support. Evidence: `openspec/specs/model-catalog`,
      the change delta, `docs/MODEL-CATALOG.md`.

## 6. Docs and archive

- [x] 6.1 `docs/MODEL-CATALOG.md` §4.1 documents the object modality form,
      `tool_call`, and display-name resolution (including the API/CLI
      contract: write the id); the fixture README records the recording and
      redaction rules.
- [ ] 6.2 Archive this change after merging to `main`. The live
      `openspec/specs/model-catalog` delta is applied at archive time: the
      object-modality, `tool_call` cross-scope precedence, `has_more` boundary,
      `display_name` and label/seed selection rules live in this change spec
      until then, so archive is not optional documentation cleanup.
