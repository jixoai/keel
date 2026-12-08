# Proposal: keel-provider-real-payload

## Why

Issue #82: the provider probe shipped by #79 was built and tested against
invented payloads, so it reads the shapes its tests imagined rather than the
shapes a real OpenAI-compatible gateway publishes. A real Magpie deployment
(`GET /v1/models`, HTTP 200, 365 entries) exposed three gaps in one request:

1. `modalities` is an object — `{input: ["text","image"], output: ["text"]}`
   on 358 of 365 entries (177 carry only the `input` key). The parser read
   `modalities` with `jsonList`, so an object was ignored: `InputModalities`
   stayed empty and every model that declares image input (294 entries in the
   real catalog) fell back to text-only. The probe said "this model cannot
   take images" about models that published the opposite.
2. Tool support is published as the boolean `tool_call` on 365/365 entries.
   The boolean key list did not carry it; the rows survived only because
   `supported_parameters: ["tools", …]` happened to be accepted as a fallback.
   A gateway that publishes `tool_call` alone would lose the fact.
3. The wire id and the human label differ. The catalog serves `group/free`
   with `display_name: "free"`. An operator (and the project's own test
   account convention, `KEEL_AITEST_MODEL=free`) holds the label, but the
   saved modelIds entry, the selection fact and the request body all carry the
   id. Nothing resolved the label, so a reader who typed it got no model.

The real payload also confirmed the parser's other fields work: `context_window`
983040 / `max_output_tokens` 65536 on `group/free`, `reasoning: true`,
`reasoning_levels: ["high"]`, `supported_parameters: ["tools","tool_choice",
"reasoning"]`, and 365/365 `tool_call: true`.

## What Changes

- `provider.modalitiesOf` reads the object form `{input:[…], output:[…]}` in
  addition to the flat array forms (`input_modalities`, `modalities`,
  `supported_modalities`). Only the input key is a probe fact; `output` and any
  unknown key are ignored, and a declaration present but empty stays "not
  published" rather than becoming a fabricated text-only set.
- The OpenAI-compatible context window also reads OpenRouter's catalog spelling
  `context_length` (entry level and `top_provider.context_length`) as a
  fallback behind `context_window`/`max_input_tokens`; without it a 1M-context
  entry fell back to 128K. `top_provider.max_completion_tokens` and
  `architecture.input_modalities` were already in the key tables and are now
  pinned by a fixture-shaped test.
- The Anthropic claim is corrected: the official `ModelCapabilities` set is
  batch, citations, code_execution, context_management, effort, image_input,
  pdf_input, server_tools, structured_outputs, thinking — there is no
  `tool_use`, and the endpoint publishes no client-tool fact at all. `pdf_input`
  joins the modality set; `tool_use` stays only as a third-party alias; tool
  support for an official answer is left unpublished and the catalog/heuristic
  layers supply it. The docs and the model-catalog spec are corrected
  accordingly (they previously called `tool_use` official).
- Discovery states its boundary: one page per provider, no Anthropic
  `after_id`/`before_id` cursor and no Ollama `/api/show`; both are follow-ups,
  documented in the spec and MODEL-CATALOG rather than implied by the parser.
- The development transport's probe fixture no longer labels
  `claude-sonnet-5` `catalog`: the built-in catalog does not name that id (it
  lists `claude-sonnet-4-5`), so the row is the demo upstream's answer and
  carries the real Anthropic effort vocabulary (low/medium/high).
- `remoteModelPropertiesOf` adds `tool_call` to the boolean key list (after the
  narrower `supports_tool_*` spellings, before the bare `tools` key), keeping
  `supported_parameters` as the last fallback. An explicit
  `supports_tool_calling: false` still wins over `tool_call: true`.
- New `provider.ResolveRemoteModel(models, query)` maps a model reference onto
  one discovered entry: exact id, case-insensitive id, exact `display_name`,
  case-insensitive `display_name`; a label several ids share is
  `ErrRemoteModelAmbiguous` (never a guess) and an unmatched reference is
  `ErrRemoteModelNotFound`. It reports how it matched (`id` | `display_name`).
  The parser keeps reading `name` as an id spelling, never as a second label.
- The Add Provider flow resolves the operator's typed seed against the probed
  lineup: a display name becomes the wire id in the selection (with a visible
  confirmation), an ambiguous label asks for the id, and the models step
  filters and labels by both id and published label (the id stays a mono
  detail line beside the label).
- A recorded regression fixture: `testdata/provider-fixtures/models/`
  `magpie-models.json` is the real 365-entry body with the credential-irrelevant
  fields removed (`pricing`, timestamps) and nothing else changed — no key, no
  base URL. Tests replay it through `parseRemoteModels` and through the real
  `servicehost.ProbeProvider`, asserting `group/free` (ctx 983040, out 65536,
  image true, tools true, reasoning true, level high, source upstream), 294
  image-capable rows and 365 tool-capable rows.
- `providers`'s public contract (`models` stays a plain id array) and the
  merge/source vocabulary are unchanged.

## Capabilities

### Modified Capabilities

- `model-catalog`: discovery MUST read the object modality form and the
  `tool_call` boolean, MUST resolve a display-name reference onto its wire id
  (refusing an ambiguous label), and the Add Provider surface MUST show and
  search by the upstream's published label while saving the id.

## Impact

- `internal/provider/modelfetch.go` (modalities object form, `tool_call`,
  `ResolveRemoteModel`; new tests).
- `internal/servicehost/probe_test.go` (the recorded payload through the real
  probe seam).
- `testdata/provider-fixtures/models/magpie-models.json` (recorded fixture;
  redacted).
- `web/src/data/probe-capabilities.ts` + tests (`resolveProbeReference`,
  `probeModelLabel`, `probeModelMatchesQuery`).
- `web/src/screens/settings.tsx` (seed resolution, models-step filter/label).
- `docs/MODEL-CATALOG.md` §4.1 (object modalities, `tool_call`, display-name
  resolution), fixture README.

## Server-side resolution contract (P2 from review)

Display-name normalization is a **surface convenience**, not an identity rule:

- the models document, a selection fact, the CLI and every API caller MUST
  write the wire id;
- the probe reads the whole answered lineup once, so it can report a `modelIds`
  entry that names a label as a `providers[<id>].modelIds` issue naming the id
  (and an entry the upstream does not serve at all as a "not served" issue).
  That answer arrives before the first run, which would otherwise fail with
  `unknown model "<label>"`;
- resolution (`modelcfg.Factory`, `/v1/models`, the picker) stays id-only: there
  is no second label lookup in the serving path, so a saved label can never
  silently execute a different model than the document names.

## Non-goals

- No change to the request-sending path, no new probe field for output
  modalities (output modalities are not reported).
- No pagination cursor: discovery still reads one page. The page's `has_more`
  is carried out so an unseen id is reported as "not in the discovered page",
  never as "not served".
- No upstream-specific special-casing: the parser reads documented shapes, not
  vendor names.
