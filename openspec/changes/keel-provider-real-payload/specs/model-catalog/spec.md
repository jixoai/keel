# Delta: model-catalog — real upstream payload shapes (issue #82)

> Extends the model-catalog capability installed by
> keel-provider-probe-capabilities. The probe must read the shapes a real
> OpenAI-compatible gateway publishes, not only the shapes invented for its
> tests.

## MODIFIED Requirements

### Requirement: Discovery reads the three mainstream catalog shapes and ignores the rest

Discovery MUST read recognized capability fields from OpenAI-compatible
`/models` extensions, Anthropic `/v1/models` official fields, and Ollama
`details`/`model_info`. An unrecognized field or entry MUST be ignored without
failing discovery. A response with no model array MUST be an error rather than
an empty success.

The OpenAI-compatible context window MUST also be read from OpenRouter's
`context_length` spelling (the entry-level key and its provider-scoped twin
`top_provider.context_length`), as a fallback only: an explicit
`context_window` / `max_input_tokens` key wins wherever it appears.

Anthropic's `/v1/models` publishes a fixed capability set — `batch`,
`citations`, `code_execution`, `context_management`, `effort`, `image_input`,
`pdf_input`, `server_tools`, `structured_outputs`, `thinking`. It carries NO
client-tool capability key: `tool_use` is not official (a third-party alias MAY
still be read). For an official Anthropic answer tool support MUST stay
unpublished and be supplied by the catalog or the conservative default.

Discovery reads one page per provider: it does not follow Anthropic's
`after_id`/`before_id` cursor and does not call Ollama's `/api/show`; both are
documented follow-ups, not supported shapes. The response's `has_more` MUST be
carried out of discovery. When `has_more` is true the answered list is known to
be incomplete: an unseen `modelIds` entry MUST NOT be reported as "not served";
the probe MUST say it is "not in the discovered page" and name the pagination
boundary instead.

The OpenAI-compatible input-modality declaration MUST be read in both shapes in
circulation: a flat array (`modalities: ["text","image"]`, `input_modalities`,
`supported_modalities`) and the gateway object
`modalities: {input: […], output: […]}`. The object's `input` key is the
declared input set; `output` and unknown keys are ignored (output modalities are
not a probe field). A declaration that is present but names an empty input list
MUST NOT become a fabricated text-only set.

For an OpenAI-compatible answer, tool support MUST be read from the boolean
`tool_call` key as well as the `supports_tool_*` spellings, nested
`{supported: …}` objects and `supported_parameters`. A `tool_call: false` and an
explicit `supports_tool_calling: false` are published facts; the narrower
spelling wins over `tool_call` even when the narrower key lives in a different
capability scope than the broader one (`capabilities.supports_tool_calling`
beats an entry-level `tool_call`).

`display_name` MUST be read as the entry's human label beside its id, never
merged into the id: `models` stays the plain id array and capability rows stay
keyed by id. The parser MUST NOT treat `name` as a second label (it is an id
spelling).

#### Scenario: anthropic official fields

- **WHEN** `/v1/models` answers `max_input_tokens`, `max_tokens` and the
  official capability object (`image_input`, `pdf_input`, `thinking`,
  `structured_outputs`, `effort`, …)
- **THEN** the row reports those limits and input modalities with
  `source: upstream`
- **AND** an explicit `supported: false` is a reported fact, not an absent one
- **AND** client tool support stays unpublished (the official set has no
  `tool_use` key), so the catalog or the conservative default supplies it

#### Scenario: openrouter catalog entry

- **WHEN** an entry answers `context_length`, `top_provider.context_length`,
  `top_provider.max_completion_tokens` and `architecture.input_modalities`
- **THEN** the row reports that window, output cap and modality set with
  `source: upstream`
- **AND** an entry that also publishes `context_window` or `max_input_tokens`
  keeps that explicit value over `context_length`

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

#### Scenario: object modalities declare image input

- **WHEN** an entry answers `modalities: {input: ["text","image"], output: ["text"]}`
- **THEN** the row reports the input set `text,image` (not text-only)
- **AND** the ignored `output` key does not fail or alter discovery

#### Scenario: tool_call alone declares tools

- **WHEN** an entry answers only `tool_call: true` (no `supported_parameters`)
- **THEN** the row reports tool support
- **AND** `tool_call: false` is a published false, not an absent fact

#### Scenario: id and label differ

- **WHEN** an entry answers `id: "group/free"` with `display_name: "free"`
- **THEN** the row carries modelId `group/free` and displayName `free`
- **AND** the id list still carries `group/free`

#### Scenario: pagination makes an unseen id uncertain, not absent

- **WHEN** an Anthropic-compatible answer carries `has_more: true` and a
  document `modelIds` entry is absent from that page
- **THEN** the probe reports `hasMore: true`
- **AND** the issue says the entry is "not in the discovered page" instead of
  claiming the upstream does not serve it

### Requirement: Add Provider's model step shows and edits the facts without inventing any

The Add Provider flow's model step MUST display each discovered model's facts
and its source in the reader's words, and MUST offer an editor for those facts.
A model with no discovered row MUST show an explicit empty state; the editor
MUST NOT pre-fill a fabricated capability.

A save MUST write only the capability groups the reader changed, as one exact
`providerModelRules` entry per changed model. An untouched form MUST write
nothing at all.

The step MUST show the upstream's published display name beside the wire id (the
id remains visible as the identity), and its search MUST match both the id and
the label. A reference the reader typed into the seed field MUST be resolved
against the probed lineup before it becomes a selection: a unique display name
resolves to its wire id (and the save carries the id), while a label several
entries share is refused with the id requested. A resolved id MUST be selected
whenever it is in the live set, including an exact id, a case-insensitive id
(`GROUP/FREE`) and a display name; the confirmation is shown when the resolved
id differs from the typed reference or matched by display name.

The probe MUST report a `providers[<id>].modelIds` issue when a saved entry is
the upstream's display name (naming the wire id) or an id absent from a complete
catalog. When the catalog declares `has_more: true`, an absent entry MUST NOT be
called "not served"; the issue MUST say it is not in the discovered page.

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

#### Scenario: the label resolves to the id that will execute

- **WHEN** the reader types the display name `free` and the probe answers
  `group/free` with that label
- **THEN** the model step selects `group/free`
- **AND** the saved document, the selection fact and the request carry
  `group/free`, never `free`

#### Scenario: a case-insensitive id is normalized and selected

- **WHEN** the reader types `GROUP/FREE` and the probe answers the id
  `group/free`
- **THEN** the model step selects `group/free`
- **AND** the saved document carries `group/free`

#### Scenario: a saved label is reported before it runs

- **WHEN** a document `modelIds` entry is the upstream's display name
- **THEN** the probe reports a `providers[<id>].modelIds` issue naming the wire
  id the entry should carry

#### Scenario: a complete-catalog miss is not served

- **WHEN** the probe read a complete catalog (`has_more` absent/false) and a
  `modelIds` entry is absent
- **THEN** the issue says the upstream does not serve it and names the run
  failure (unknown model)

#### Scenario: an ambiguous label is not guessed

- **WHEN** two discovered entries share the typed display name
- **THEN** the flow asks for the wire id instead of picking one
