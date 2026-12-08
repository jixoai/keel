# Delta: model-catalog — provider probe capability backfill

> Change keel-provider-probe-capabilities (issue #76). Extends the existing
> model-catalog capability: the provider probe answers per-model facts and
> their provenance, reads the three upstream catalog shapes, and falls back
> conservatively without fabricating anything.

## ADDED Requirements

### Requirement: Provider probe reports per-model capability facts with their source

`POST /v1/providers/{id}/test` MUST answer, in addition to the existing
`ok`/`status`/`latencyMs`/`modelCount`/`models` fields, a per-model capability
list carrying at least the context window, the maximum output tokens, reasoning
support (a boolean plus the runtime level vocabulary when known), image-input
support, tool-calling support, and a `source` value naming where the facts came
from. `models` MUST stay a plain id array so callers that only need ids keep
working.

`source` MUST be one of `user` | `upstream` | `catalog` | `heuristic` and MUST
name the strongest layer that contributed a fact to the row. A row nobody
described MUST be reported with the conservative default and `heuristic`.

#### Scenario: capable upstream is read

- **WHEN** an OpenAI-compatible upstream answers `/models` with `context_window`,
  `max_output_tokens`, `supports_reasoning` and a capability object naming
  vision and tools
- **THEN** the probe answers one row for that model with those facts and
  `source: upstream`
- **AND** `models` still carries the plain id list for existing callers

#### Scenario: unknown model is not fabricated

- **WHEN** an upstream answers a model id that publishes no capability field and
  the built-in catalog does not name it
- **THEN** the probe answers the conservative default (128000 context, 4096
  output, no reasoning, no image, no tools) with `source: heuristic`
- **AND** the settings surface MUST present that row as unrecognized/editable

#### Scenario: an exact declaration is what would execute

- **WHEN** the models document already carries an exact capability rule for that
  model that states a context window and reasoning levels
- **THEN** the probe reports those declared values with `source: user`
- **AND** the groups the rule does not state still fall through to the stronger
  lower layers rather than being reported as declared

### Requirement: Discovery reads the three mainstream catalog shapes and ignores the rest

Discovery MUST read recognized capability fields from OpenAI-compatible
`/models` extensions, Anthropic `/v1/models` official fields, and Ollama
`details`/`model_info`. An unrecognized field or entry MUST be ignored without
failing discovery. A response with no model array MUST be an error rather than
an empty success.

Enumeration MUST NOT depend on a model-name pattern to decide a capability: a
name-derived guess is only the final conservative fallback and MUST be labeled
`source: heuristic`.

#### Scenario: anthropic official fields

- **WHEN** `/v1/models` answers `max_input_tokens`, `max_tokens` and
  `capabilities{image_input,thinking,tool_use}`
- **THEN** the row reports those limits with `source: upstream`
- **AND** an explicit `supported: false` is a reported fact, not an absent one

#### Scenario: ollama local gateway

- **WHEN** a local gateway answers `details.context_length` or
  `model_info.<arch>.context_length`
- **THEN** the row reports that context window with `source: upstream`
- **AND** the facts Ollama does not publish are filled from the catalog or the
  conservative default, not invented as published ones

#### Scenario: unrecognized fields do not fail discovery

- **WHEN** an upstream entry carries only vendor-specific keys and no recognized
  capability field
- **THEN** discovery succeeds and that row reports no upstream facts

### Requirement: Fallback chain is deterministic and conservative

The facts of a row MUST be merged group by group in this order: an exact
capability declaration already in the document (`user`), the upstream's
published fields (`upstream`), the built-in catalog's facts for a model it
names (`catalog`), and the conservative default (`heuristic`). The catalog
match MUST be by provider id first, then by a catalog provider of the same wire
protocol that lists the same model id.

#### Scenario: catalog fills upstream gaps

- **WHEN** the upstream publishes only a context window for a catalog-named
  model
- **THEN** the row reports that context window as `upstream` and the remaining
  groups from the catalog

#### Scenario: heuristic boundary

- **WHEN** neither the upstream nor the catalog describes the model
- **THEN** the row is the conservative default and `source: heuristic`, and the
  library MUST NOT report a reasoning level vocabulary or tool support for it

### Requirement: Add Provider's model step shows and edits the facts without inventing any

The Add Provider flow's model step MUST display each discovered model's facts
and its source in the reader's words, and MUST offer an editor for those facts.
A model with no discovered row MUST show an explicit empty state; the editor
MUST NOT pre-fill a fabricated capability.

A save MUST write only the capability groups the reader changed, as one exact
`providerModelRules` entry per changed model. An untouched form MUST write
nothing at all.

#### Scenario: source is visible

- **WHEN** a probe answers a catalog-derived row and a heuristic row
- **THEN** the model step marks the first as a catalog source and the second as
  unrecognized
- **AND** the unrecognized row carries the explicit "not discovered" explanation

#### Scenario: an edited limit is written, nothing else is

- **WHEN** the reader raises one model's context window and leaves the other
  groups untouched
- **THEN** the saved document carries one exact rule whose properties restate
  only that context window

#### Scenario: an untouched form writes nothing

- **WHEN** the reader finishes the flow without editing any parameter
- **THEN** the saved document gains no capability rule for the new provider
