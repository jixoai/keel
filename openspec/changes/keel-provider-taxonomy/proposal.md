# Proposal: keel-provider-taxonomy

> Owner issue #372 (`gh issue view 372 -R jixoai/keel`): 定调 Provider 7 大种类。
> Baseline `origin/main` @ `dc15c0b4`. Lane: **provider/model taxonomy core** only —
> the model-settings UI (`web/src/screens/settings*`) belongs to another lane and is
> not touched here.
>
> Vocabulary, first-class/deferred split, alias table and the UI follow-up live in
> [`docs/PROVIDER-TAXONOMY.md`](../../../docs/PROVIDER-TAXONOMY.md) (single source).
> This change owns the requirements; that document owns the matrix.
>
> The capability delta adds the seven-kind provider taxonomy with its closed
> subcategory vocabulary, the derivation table, the optional document declaration
> and the published HTTP vocabulary. The delta in
> `specs/provider-taxonomy/spec.md` states only requirements; the field matrix,
> first-class/deferred evidence and the alias table stay in
> `docs/PROVIDER-TAXONOMY.md` §2–§5.

## Why

The repository grew three provider-family dialects and one model-kind dialect, none
of which is the Owner's taxonomy:

- `internal/modelcfg` (`ProviderConfig.Type`): an **open** family token
  (`llm|realtime|image|video|tts|stt|decision|generic` plus any plugin family),
  shape-checked only (`validateProviderType`, `providerTypePattern`), floored to the
  `generic` surface when unrecognized. It is the routing vocabulary the running
  service reads.
- `internal/modelprovider` (`TypeLLM`..`TypeSTT`): the same families as independent,
  plugin-declarable type ids, with its own closed *surface* vocabulary.
- `internal/mediaadapter` / `internal/mediawiring` (`FamilyImage|Video|TTS|STT|Decision`):
  the diagnostic/usage vocabulary of the media call paths.
- `internal/modelkind` (v2 document, `kind`): the **model** vocabulary
  (`text|image|video|realtime|decision|tts|asr|embedding|rerank`), closed and strict.
- `web/src/surfaces/registry.ts`: a client-side alias dialect (`chat`, `voice`, `t2i`,
  `t2v`, `text-to-speech`, ...) that the server has never accepted.

Consequences: "audio" is not a family at all (tts and stt are two unrelated families
on one surface); `decision` and `rerank` are two kinds of one capability family
(SystemOne) with no shared classification; no provider entry can say "I am an image
provider doing i2i" — the second level the Owner asked for in #372 has no
representation anywhere; and the settings UI must guess a taxonomy from a family
string. There is no single answer to "which of the seven kinds is this provider,
and which subcategory".

## What Changes

- **New closed taxonomy** in `internal/modelcfg` (`taxonomy.go`): `ProviderKind`
  with exactly seven tokens — `llm|realtime|image|audio|embedding|systemone|video` —
  each owning a closed `Subcategory` set (chat/reasoning/code/vision/ocr;
  voice/omni; t2i/i2i/inpaint/upscale; asr/tts/voice-clone/music;
  text/multimodal; moderation/guardrail/classification/rerank/scoring;
  t2v/i2v/v2v/lip-sync). Unknown kind, unknown subcategory, a subcategory of another
  kind, a duplicated subcategory and surrounding whitespace are **invalid** at decode
  time. `ParseProviderKind` / `ParseSubcategory` / `DeclaredSubcategory` are the only
  constructors.
- **First-class vs deferred** is data, not prose: `Subcategory.FirstClass()` /
  `.Deferred()` mark the nine subcategories this build cannot express (no wire,
  capability field or request shape). A *declaration* of a deferred subcategory is
  refused by name; the vocabulary still publishes it so a picker can show it as
  coming later.
- **Optional document declaration** `taxonomy: {kind, subcategories?}` on
  `providers[]` and inside a model rule's `config`. Strictly decoded
  (`DisallowUnknownFields`, so a `source` or `tier` member is `unknown field`).
  Absent means **derive from the family token** — every existing document keeps
  resolving exactly as before.
- **Derivation table** `ClassifyFamily`: only tokens this repository already uses
  classify (`llm|text→llm`, `realtime`, `image`, `video`, `audio`, `tts→audio/tts`,
  `stt|asr→audio/asr`, `embedding`, `decision|systemone`, `rerank→systemone/rerank`).
  `generic` and every plugin-declared family classify to nothing and keep executing
  (published as `kind:""` / `source:"unclassified"`), never downgraded to a made-up
  kind. The client dialect is deliberately **not** an alias: it stays a UI concern.
- **Resolution publishes it** on both views (`ProviderView.Taxonomy`,
  `ModelView.Taxonomy`) with `source: declared|derived|unclassified`; a model
  inherits its provider's resolved taxonomy unless it declares its own or overrides
  its family, in which case the model's effective family re-derives it.
- **Conflicts are issues, never downgrades**: a declared kind that contradicts a
  classified family keeps the family-derived taxonomy, appends an issue at
  `taxonomy.kind` on the settings view, and **does not** clear `Executable` or
  `Selectable`. Proven by `TestTaxonomyConflictKeepsTheEntryExecutable`.
- **Vocabulary published over HTTP**: `GET /v1/models` gains a `taxonomy` block (the
  seven kinds with per-subcategory `firstClass` flags, plus the sorted derivation
  table), so a client renders the picker from data instead of a hard-coded list.
  No new route, no new permission key.
- **Vocabulary pins** across packages: `internal/modelkind`'s external test pins
  `ProviderKindForModelKind` over the whole v2 kind set and the family-token table;
  `internal/mediaadapter` pins its `Family*` constants; `internal/modelprovider`
  pins `BuiltinTypeIDs()`. A new kind or family on either side fails a test.

## What this change does NOT do

- **No UI.** `web/src/screens/settings*` and `web/src/surfaces/registry.ts` are
  another lane's. The client dialect (`chat`, `voice`, `t2i`, ...) keeps working
  unchanged; the follow-up is to read the published `taxonomy` block and drop the
  alias map (see `docs/PROVIDER-TAXONOMY.md` §5).
- **No new subcategory implementation.** `ocr`, `omni`, `inpaint`, `upscale`,
  `voice-clone`, `music`, `multimodal`, `v2v` and `lip-sync` stay deferred: no wire,
  capability field or request shape carries them. Adding one is its own slice.
- **No v2 document change.** `internal/modelkind`'s `schemaVersion: 2` document keeps
  its `kind` axis untouched. The two vocabularies are bridged by
  `ProviderKindForModelKind` and pinned against each other; no v2 field is added.
- **No family renaming.** `tts`/`stt`/`decision` stay legal family tokens (every
  shipped document and every test uses them). The taxonomy *classifies* them; it does
  not rewrite them. Alpha zero-compat would permit a rename, but a rename buys
  nothing here and would churn the catalog, the media wiring and the demo provider.
- **No Codex review.** Project rule (Owner 2026-11-04): review uses independent
  subagents only.

## Impact

- New: `internal/modelcfg/taxonomy.go` (vocabulary, derivation, views),
  `internal/modelcfg/taxonomy_test.go`, `internal/mediaadapter/taxonomy_test.go`,
  `internal/modelprovider/taxonomy_test.go`,
  `internal/harnessapi/taxonomy_test.go`, `docs/PROVIDER-TAXONOMY.md`,
  `openspec/changes/keel-provider-taxonomy/`.
- Modified: `internal/modelcfg/{types,catalog,tenant,resolver}.go` (document field,
  strict validation, derivation, view projection, clone helpers),
  `internal/harnessapi/models.go` (published vocabulary),
  `internal/modelkind/vocabulary_test.go` (taxonomy pins).
- Compatibility: alpha zero-compat — a document that declares nothing keeps deriving
  its position from the family token, so **no stored document changes meaning**. A
  document that declares a deferred subcategory is now refused (it claimed a
  capability nothing serves). The new view fields are additive JSON.
- Gates: `go build ./...`; `go test ./internal/modelcfg/... ./internal/mediaadapter/...
  ./internal/harnessapi/... -count=1`; `gofmt -l`; `go vet`;
  `openspec validate keel-provider-taxonomy --strict`.
- Refs `#372` (no `Closes`: the taxonomy is complete only when the UI reads the
  published vocabulary and the deferred subcategories have shapes).
