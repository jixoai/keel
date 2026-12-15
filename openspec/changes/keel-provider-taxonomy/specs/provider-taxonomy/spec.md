# Spec delta: provider-taxonomy (keel-provider-taxonomy)

> Change `keel-provider-taxonomy`, issue #372. Adds one capability: the seven-kind
> provider taxonomy with its closed subcategory vocabulary, the derivation table,
> the optional document declaration and the published HTTP vocabulary.
>
> Field matrix, first-class/deferred evidence and the alias table live in
> `docs/PROVIDER-TAXONOMY.md` (§2–§5). This delta states only requirements.

## ADDED Requirements

### Requirement: Seven provider kinds are a closed vocabulary

The taxonomy MUST consist of exactly `llm`, `realtime`, `image`, `audio`,
`embedding`, `systemone`, `video`. Parsing MUST refuse an unknown, missing,
padded or differently-cased token and MUST name the allowed set. `ProviderKinds()`
MUST publish the vocabulary in display order and return a fresh slice.

#### Scenario: unknown kind

- **WHEN** a declaration names `kind: "hologram"`
- **THEN** the document is refused and the error lists all seven kinds

#### Scenario: padded or cased token

- **WHEN** a declaration names `kind: " audio"` or `kind: "Audio"`
- **THEN** the document is refused, naming the whitespace or casing defect

#### Scenario: vocabulary is not mutable

- **WHEN** a caller mutates the slice returned by `ProviderKinds()`
- **THEN** a later call still returns the seven original tokens

### Requirement: A provider kind is a classification axis, not a family token

The provider family token MUST stay the open routing vocabulary: a plugin family
MUST keep every execution path it has and MUST NOT be rejected. The taxonomy MUST
be the closed classification beside it.

#### Scenario: plugin family still executes

- **WHEN** a provider declares the family `hologram`
- **THEN** it stays executable and keeps the generic surface
- **AND** its taxonomy publishes `kind: ""`, `source: "unclassified"`

### Requirement: Each kind owns a closed subcategory vocabulary

Every subcategory MUST belong to exactly one kind. The sets MUST be:
llm=chat|reasoning|code|vision|ocr; realtime=voice|omni;
image=t2i|i2i|inpaint|upscale; audio=asr|tts|voice-clone|music;
embedding=text|multimodal;
systemone=moderation|guardrail|classification|rerank|scoring;
video=t2v|i2v|v2v|lip-sync. A foreign-kind token, a duplicate and an unknown
token MUST be refused.

#### Scenario: wrong kind

- **WHEN** a declaration names `kind: "audio"` with `subcategories: ["t2i"]`
- **THEN** the document is refused, naming `image` as the owning kind

#### Scenario: duplicate

- **WHEN** a declaration repeats a subcategory (`["tts","tts"]`)
- **THEN** the document is refused

#### Scenario: every kind owns at least one

- **WHEN** the per-kind vocabulary is read
- **THEN** no kind returns an empty list, and an unknown kind returns none

### Requirement: Subcategories are first-class or deferred

Each subcategory MUST be exactly one of first-class (a wire, capability field or
request shape carries it) or deferred. The deferred set MUST be `ocr`, `omni`,
`inpaint`, `upscale`, `voice-clone`, `music`, `multimodal`, `v2v`, `lip-sync`.

#### Scenario: the split is total

- **WHEN** every published subcategory is inspected
- **THEN** each is first-class xor deferred, never both and never neither

#### Scenario: reading a deferred token

- **WHEN** a caller parses `voice-clone` without declaring it for a document
- **THEN** the token is accepted, because the vocabulary is complete

### Requirement: A declaration of a deferred subcategory is refused

A document that declares a deferred subcategory MUST be refused, and the refusal
MUST name the declarable set of that kind. The deferred tokens MUST still be
published, so a client can render them as not-yet-available.

#### Scenario: deferred declaration

- **WHEN** a provider declares `kind: "audio"`, `subcategories: ["voice-clone"]`
- **THEN** the document is refused as "not implemented by this build"
- **AND** the refusal lists the declarable audio subcategories

#### Scenario: deferred token is published

- **WHEN** the taxonomy vocabulary is published
- **THEN** `voice-clone` appears with `firstClass: false` and `tts` with `true`

### Requirement: The document declaration is optional

A provider entry and a model rule's `config` MAY carry
`taxonomy: {kind, subcategories?}`. Absent MUST mean "derive from the family",
which is what every document written before the taxonomy does. The block MUST be
strictly decoded (unknown members refused) and a missing `kind` MUST be refused.
The tenant provider patch path MUST apply the same rules.

#### Scenario: unknown member

- **WHEN** a declaration carries `source: "declared"` or `tier: "free"`
- **THEN** the document is refused as `unknown field`

#### Scenario: absent block

- **WHEN** a document declares no taxonomy block
- **THEN** it loads and every entry derives its position from its family

#### Scenario: kind-only declaration

- **WHEN** a declaration carries `kind: "video"` and no subcategories
- **THEN** it loads and publishes the kind with no subcategory

### Requirement: The family derivation table contains only existing tokens

The table MUST be exactly: llm|text→llm; realtime; image; video; audio;
tts→audio/tts; stt|asr→audio/asr; embedding; decision|systemone;
rerank→systemone/rerank. The absent family MUST derive `llm`. The client dialect
(`chat`, `voice`, `t2i`, `t2v`, `text-to-speech`, …) MUST NOT be a server token.

#### Scenario: audio family splits by token

- **WHEN** a provider's family is `tts` and it declares nothing
- **THEN** its taxonomy is `audio`/`tts` with source `derived`
- **WHEN** the family is `stt`
- **THEN** the subcategory is `asr`

#### Scenario: absent family

- **WHEN** a provider declares no family token
- **THEN** its taxonomy is `llm` with no subcategory (the legacy default)

### Requirement: Resolution publishes the taxonomy

Every resolved provider view and model view MUST carry `kind`, the declared or
family-implied `subcategories`, and `source: declared|derived|unclassified`.
A model that declares nothing MUST inherit its provider's resolved taxonomy; a
model that overrides its family without declaring one MUST derive from that
family; a model that declares one MUST use it.

#### Scenario: model overrides its family

- **WHEN** an `llm` provider has one model declaring `providerType: "image"`
- **THEN** that model's taxonomy is `image` (source `derived`)
- **AND** its siblings keep the provider's taxonomy

#### Scenario: declared wins over inheritance

- **WHEN** a model declares `kind: "audio"`, `subcategories: ["asr"]`
- **THEN** its taxonomy carries that block and not the provider's

#### Scenario: shipped catalogs keep executing

- **WHEN** the embedded catalog and the demo provider are resolved
- **THEN** every provider and model stays executable and carries a taxonomy block

### Requirement: A taxonomy contradiction is an issue, not a downgrade

A declared kind that contradicts a classified family MUST keep the family-derived
taxonomy, MUST record the contradiction as an issue at field `taxonomy.kind`, and
MUST NOT clear `Executable` or `Selectable`.

#### Scenario: contradicting declaration

- **WHEN** a `tts` provider declares `kind: "video"`
- **THEN** the provider stays executable and selectable
- **AND** the settings view carries the issue at `taxonomy.kind`
- **AND** the published taxonomy is the family answer (`audio`)

### Requirement: The vocabulary is published over the existing HTTP surface

`GET /v1/models` MUST publish a `taxonomy` block: the seven kinds in display
order with a `firstClass` flag per subcategory, plus a deterministically sorted
derivation table. No new route and no new permission key are added.

#### Scenario: vocabulary on the wire

- **WHEN** a caller reads `GET /v1/models` under `model.read`
- **THEN** the response carries all seven kinds and every subcategory token
- **AND** each subcategory row states `firstClass`

#### Scenario: deterministic table

- **WHEN** the same deployment answers twice
- **THEN** the derivation rows are identical and sorted

### Requirement: Sibling provider vocabularies are pinned

The taxonomy MUST be pinned against the packages that own provider vocabularies:
every v2 model kind MUST map to a provider kind, every provider kind MUST be
reachable, and every `Family*` and `BuiltinTypeIDs()` token MUST classify.

#### Scenario: new model kind without a mapping

- **WHEN** a model kind is added with no provider-kind mapping
- **THEN** `TestProviderKindCoversEveryModelKind` fails

#### Scenario: adapter family without a kind

- **WHEN** a media adapter family the taxonomy does not classify is added
- **THEN** `TestAdapterFamiliesClassifyInTheProviderTaxonomy` fails

#### Scenario: speech families stay distinguishable

- **WHEN** `tts` and `stt` are classified
- **THEN** both are `audio` and their subcategories differ
