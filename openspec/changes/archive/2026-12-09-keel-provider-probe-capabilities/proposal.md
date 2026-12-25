# Proposal: keel-provider-probe-capabilities

## Why

Owner feedback on the Windows acceptance run (issue #8, 2026-08-12) and issue
#76: adding a Provider never sniffed the models' parameters. `POST
/v1/providers/{id}/test` answers only `models: [id…]` and `modelCount`, so the
Add Provider flow's fourth step asks a reader to type every model's context
window, output cap, reasoning levels and image/tool support by hand, seeded
from the demo catalog rather than from the upstream. ZCode and the DSH /
OpenAI-compatible ecosystem solve this by reading the capability fields
providers publish on `/models`, falling back to a built-in model profile and
then to a conservative default, and labeling each model with where its facts
came from. Keel should do the same: backfill what can be established and say
plainly which facts were not.

## What Changes

- `ProviderProbe` gains `modelDetails[]`: one entry per discovered model with
  `contextWindow`, `maxOutputTokens`, `supportsReasoning`, `reasoningLevels[]`,
  `supportsImage`, `supportsTools` and `source`. The existing `ok`/`status`/
  `latencyMs`/`modelCount`/`models` fields are unchanged, and `models` stays a
  plain id array, so every current caller keeps working.
- `provider.FetchRemoteModels` returns structured entries (`id` + optional
  properties) instead of bare ids. It reads recognized capability fields from:
  OpenAI-compatible `/models` extensions (`context_window`,
  `max_output_tokens`, `capabilities`, `supports_reasoning`,
  `supported_parameters`, modality lists and their common spellings);
  Anthropic's official `/v1/models` fields (`max_input_tokens`, `max_tokens`,
  `capabilities.image_input/thinking/tool_use`); and Ollama's
  `details`/`model_info` (`context_length`) under either a `data` or `models`
  array. An unrecognized field is ignored; discovery never fails because a
  vendor invented a key.
- Fallback chain, merged group by group: an exact capability declaration
  already in the models document (`user`) → the upstream's published fields
  (`upstream`) → the built-in catalog's facts for a named model (`catalog`)
  → a conservative default of 128K context / 4K output / no reasoning /
  text-only / no tools (`heuristic`). The row's `source` is the strongest
  contributor; a `heuristic` row is the conservative default and must be
  presented as unrecognized/editable, never as a discovery.
- Add Provider's fourth step shows each model's facts and source, with an
  editable parameter panel. A model the probe did not describe gets an explicit
  "no parameters discovered" empty state. Saving writes only the groups the
  reader changed as one exact `providerModelRules` entry; an untouched form
  writes nothing.
- `keel model provider test` prints the same per-model table (id, limits,
  reasoning, image, tools, source).
- Docs: MODEL-CATALOG gains a capability-backfill section (parse priority,
  recognized upstream fields, the heuristic boundary, the UI behavior).
- Non-goals: no online model evaluation or benchmarking; no change to the
  request-sending reasoning mapping (the probe only supplies facts); no
  external network catalog service; nothing fabricated for an unknown model.

## Capabilities

### New Capabilities

None. The probe's existing contract is extended, and the new behavior belongs
to the model-catalog capability that already owns discovery and per-model facts.

### Modified Capabilities

- `model-catalog`: `POST /v1/providers/{id}/test` MUST answer per-model
  capability facts with their source, MUST read the three upstream shapes, MUST
  apply the catalog/heuristic fallback chain, and MUST NOT fabricate a model's
  facts; the Add Provider flow MUST show and allow editing them without writing
  an unchanged group.

## Impact

- `internal/provider/modelfetch.go` (structured discovery; new tests).
- `internal/modelcfg/probe.go` (probe/model vocabulary, merge and fallback;
  new tests).
- `internal/servicehost/probe.go` + `internal/servicehost/models.go` (probe
  wiring reads the generation's document for exact declarations).
- `cmd/keel/model.go` (probe table; test).
- `web/src/data/contract.ts`, `web/src/data/http.ts`,
  `web/src/data/fixture.ts`, new `web/src/data/probe-capabilities.ts`
  (view types, parsing, pure edit rules), `web/src/screens/settings.tsx`
  (step four and the panel; tests).
- `docs/MODEL-CATALOG.md`; `openspec/changes/keel-provider-probe-capabilities`.
