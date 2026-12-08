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

- [ ] 4.1 Isolated `KEEL_HOME`: start the real `keel serve` binary with the
      packaged web build on a free port (13610–13799), add a provider through
      the Settings API (base URL and key from `KEEL_AITEST_*`, never logged),
      and assert `POST /v1/providers/{id}/test` answers 365 models with
      `modelDetails` and `group/free` ctx/output/image/tools/reasoning/source.
      Evidence: E2E script log + probe JSON (redacted).
- [ ] 4.2 UI evidence: a screenshot of Add Provider's fourth step showing
      `group/free` with image/tools/levels facts and its upstream label.
- [ ] 4.3 A real `group/free` completion (max_tokens 600) after saving the
      provider through the Settings write path returns non-empty content.
      Evidence: response JSON (content only; no request headers).

## 5. Docs and archive

- [ ] 5.1 `docs/MODEL-CATALOG.md` §4.1 documents the object modality form,
      `tool_call`, and display-name resolution; fixture README records the
      recording and redaction rules.
- [ ] 5.2 Archive this change after 4.1–4.3 pass.
