# Spec delta: provider-logos (keel-models-json-icons-raster)

## ADDED Requirements

### Requirement: Embedded models-json icon pack

The sync script MUST embed the full models-json icon pack (release
`v2026.12.29`, `models-json-icons-svg.zip`: 16 brand marks + 25 agent marks)
as normalized SVGs under `web/assets/provider-logos/`, with recorded
provenance (iconName, displayName, kind, vendorIds, ink, sourceSha256, file
sha256/bytes, MIT/LobeHub notice). `--check` MUST validate the pack offline;
no runtime fetch of models.jixoai.com is allowed. Creator lookup mappings stay
brand-only; agent marks are exported separately.

#### Scenario: all packed marks are bundled

- **WHEN** the sync script embeds the zip
- **THEN** every one of the 41 manifest entries has bundled SVG file(s) whose sha256 matches the manifest
- **AND** mono marks ship both light and dark inks
- **AND** `--check` fails on a missing or drifted file

#### Scenario: agent marks are not creator marks

- **WHEN** a catalog model is matched for a lookup
- **THEN** its `iconName` still comes only from brand vendorIds
- **AND** agent marks are available to the builtin logo picker and auto-match only

### Requirement: Auto-matched logo selection

The provider editor MUST resolve an automatic logo match: providerId (or its
alias, including agent ids such as `claude-code`, `gemini-cli`,
`github-copilot`) first, then the existing model catalog match `iconName` for
the provider's model ids. A unique match MUST be preselected and shown as
自动匹配; no match MUST leave the neutral placeholder — never another vendor's
mark. The resolver MUST be a pure function with table-driven tests.

#### Scenario: provider id matches

- **WHEN** the reader edits a provider whose id is `openai`, `x-ai` or `claude-code`
- **THEN** the logo field preselects the corresponding builtin mark and labels it 自动匹配

#### Scenario: model match fills an unknown provider

- **WHEN** the provider id has no mark but its model ids' catalog matches resolve to one creator `iconName`
- **THEN** the editor offers that creator mark as the automatic match

#### Scenario: no match stays placeholder

- **WHEN** neither the provider id nor any model resolves to a mark
- **THEN** the placeholder is drawn and no vendor mark is borrowed

### Requirement: Builtin logo picker and upload share one action

The provider editor MUST offer both a builtin logo picker (listing all bundled
brand and agent marks, searchable) and an image upload. Choosing a builtin
mark MUST preselect it as the source; uploading MUST replace it; clearing MUST
return to no custom logo. The picker MUST NOT inline SVG paths and MUST use the
existing kit components.

#### Scenario: pick a builtin mark

- **WHEN** the reader picks `deepseek` or `claudecode` from the picker
- **THEN** the logo preview shows that mark and the persisted document eventually carries its rasterized fileId

#### Scenario: terminal host

- **WHEN** the editor runs in a terminal
- **THEN** the picker and upload state that image selection is unavailable
- **AND** no fake button or fake save is shown

### Requirement: Unified rasterization to the persisted logo

Selecting a logo (auto-matched or builtin-picked) and uploading an image MUST
produce one artifact: a 128×128 transparent PNG uploaded via `uploadIconBlob`,
persisting only `logo: {fileId}`; `ProviderLogo` renders it via `StoredIcon`.
Builtin SVG scales into the box; uploads are contained and centered. A host
without OffscreenCanvas refuses visibly; no stored logo keeps the builtin SVG.

#### Scenario: builtin selection rasterizes

- **WHEN** the reader applies a builtin mark and saves
- **THEN** a 128×128 PNG blob is uploaded and the document stores only `logo.fileId`
- **AND** the provider card draws the stored raster via `StoredIcon`

#### Scenario: upload rasterizes through the same path

- **WHEN** the reader uploads a 1024×512 PNG
- **THEN** it is drawn into the same 128×128 transparent canvas (contain) before upload
- **AND** no original-size bytes bypass the pipeline

#### Scenario: rasterizer unavailable

- **WHEN** the host renders no OffscreenCanvas
- **THEN** the editor shows a visible refusal and does not write a fileId
