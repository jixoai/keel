# model-catalog delta (keel-model-catalog-csv)

> Change keel-model-catalog-csv (issue #669). Replaces the embedded models.json
> snapshot and its patch v1 contract with the pinned models-json CSV catalog,
> deterministic model-ID matching + lookup, UI catalog defaults, the 8-hour
> refresh/persistence loop and embedded creator icon mapping.

## ADDED Requirements

### Requirement: Embedded CSV catalog is pinned, offline and manifest-backed

Keel MUST embed `dist/models.csv` as a deterministic gzip artifact with the
`dist/models.csv.columns.json` column contract and a manifest (repo, commit,
release, source/columns/artifact SHA-256+bytes, row/column/provider/kind
counts). Startup and resolution MUST NOT perform network I/O; the artifact MUST
decompress to the pinned CSV bytes and validate once, failing closed on defect.

#### Scenario: embedded manifest matches artifact

- **WHEN** the embedded CSV artifact, columns contract and manifest are read
- **THEN** the decompressed bytes SHA-256 equals the manifest source sha256
- **AND** the row, column, provider and kind counts match the manifest
- **AND** the parse/validation of all rows succeeds

#### Scenario: tampered embedded data fails closed

- **WHEN** the artifact, columns contract or manifest digest/count differs from
  the pinned values
- **THEN** catalog loading fails closed with an error naming the mismatch
- **AND** no partial catalog resolves

### Requirement: Reproducible CSV sync and offline drift check

`scripts/sync-model-catalog.mjs` MUST pin one models-json commit/release and
fetch `dist/models.csv`, the columns sidecar and the icon manifest, verify their
digests, write the deterministic gzip artifact, exact contract copy, icon
manifest, generated icon mapping module and manifest, and `--check` MUST
validate the whole working tree offline without network access and exit
non-zero naming every stale file.

#### Scenario: deterministic sync

- **WHEN** the sync script runs twice from the same pinned source then `--check`
  runs offline
- **THEN** both runs produce byte-identical artifacts and `--check` exits 0

#### Scenario: stale file fails the gate

- **WHEN** the gzip artifact, columns contract, manifest, icon manifest or the
  generated icon mapping is modified after generation
- **THEN** `--check` exits non-zero and names the stale file

### Requirement: CSV parser enforces the column contract strictly

The parser MUST implement RFC 4180 (CRLF, quoted fields, doubled quotes) and
require the exact 41-column header in contract order, rejecting bad columns,
sidecar version/dialect, required/nullable empties, malformed JSON, invalid
kinds/subcategories/modalities, duplicate `(provider, id)`, negative limits or
prices, unsorted tiers and baseline/source contradictions. Empty means
null/absent; zero stays a real value.

#### Scenario: malformed row rejected

- **WHEN** a row has a missing required cell, a malformed JSON cell, an unknown
  modality/kind/subcategory, a negative context/price or unsorted tiers
- **THEN** parsing fails naming the row/column/field and no catalog is built

#### Scenario: null vs zero stays distinct

- **WHEN** a price baseline output is `0` and another row has empty price cells
- **THEN** the first resolves with a real zero rate and the second resolves with
  no baseline and no invented numeric price

### Requirement: Catalog index keyed by exact and normalized identity

The validated CSV catalog MUST expose immutable model facts indexed by exact
`(provider, id)` and by lookup keys (normalized id, case-folded id, provider
prefix suffix, family prefix, tokens) while preserving CSV row order for
deterministic answers. Provider ids MUST be the CSV creator provider ids and
model ids MUST keep their original spelling (including `nvidia/…` ids).

#### Scenario: exact lookup

- **WHEN** a caller asks for a `(provider, id)` that exists in the CSV
- **THEN** the exact facts are returned (capabilities, limits, modalities,
  reasoning modes/effort/budget, web search/system messages, pricing baseline +
  tiers + source, taxonomy, display name, family, icon name)

#### Scenario: deterministic ordering

- **WHEN** two rows share the same normalized lookup key
- **THEN** row order from the CSV breaks the tie and repeated lookups return the
  same model

### Requirement: Model ID matching is deterministic and labels approximations

The matcher MUST resolve a bare or provider-prefixed id in fixed order: exact,
case-insensitive, normalized (separators folded, provider prefix stripped),
family/id prefix on token boundaries, token-overlap (Jaccard ≥ 0.6, ≥ 2 shared
tokens incl. one non-numeric, same kind only). Every match reports `matchedBy`,
`confidence` (`confirmed` only for exact, `reference` otherwise) and
`approximate`; a miss returns no facts.

#### Scenario: exact and provider-prefixed IDs match

- **WHEN** a caller queries `gpt-5.2` or `openai/gpt-5.2`
- **THEN** the exact model is returned with `matchedBy: exact`,
  `confidence: confirmed`, `approximate: false`

#### Scenario: approximate match is labeled reference

- **WHEN** a caller queries a similar but unknown ID (case/separator variant or
  family prefix)
- **THEN** the closest model is returned with `approximate: true`,
  `confidence: reference` and the matchedBy step that matched
- **AND** the UI labels those values 参考值 rather than confirmed facts

#### Scenario: no candidate is a miss

- **WHEN** a caller queries an ID sharing no tokens with any catalog model
- **THEN** the response reports matched=false and carries no facts

### Requirement: Catalog lookup endpoint and CLI apply parameters as config

`GET /v1/models/catalog?modelId=…[&modelId=…][&providerId=…][&kind=…]` MUST be a
read-only `model.read` endpoint (batch ≤ 64, 400 `invalid_request`, tenant-gated)
returning each query's facts, `iconName`, ready `providerModelRules`-shaped
`config` and source metadata. `keel model lookup <modelId>` MUST call it (exit 0
hit / 1 miss / 2 usage); `GET /v1/models/reference` stays separate.

#### Scenario: query returns ready config

- **WHEN** a reader queries a catalog model through the endpoint or CLI
- **THEN** the answer carries the model facts, the mapped reasoning levels,
  pricing and taxonomy, `iconName`, and a `config` that the models document can
  save as one exact rule

#### Scenario: malformed requests fail closed

- **WHEN** `modelId` is missing/blank/over the cap or `kind` is unknown/repeated
- **THEN** the endpoint answers 400 with code `invalid_request` and a message
  naming the field

### Requirement: UI shows catalog matches and applies defaults explicitly

The model parameter dialog and provider-add / provider model-ID flows MUST query
the lookup, render the match (display name, creator provider, `ProviderLogo`
mark, matchedBy, 参考值 badge when approximate), and let the reader explicitly
apply the parameters into the draft or write the catalog config. Applying MUST
NOT silently write; unchanged saves are no-ops and saves write only changed
fields; new copy uses `t()` in zh-CN and en.

#### Scenario: catalog match card in the dialog

- **WHEN** a model has no exact configured facts and a catalog match exists
- **THEN** the dialog shows the match card with mark, name, provider, matchedBy
  and 参考值 when approximate
- **AND** pressing apply prefills the draft fields without writing the document
  until the reader saves

#### Scenario: provider-add model ID defaults

- **WHEN** the reader types a new model ID in the provider-add flow and a
  catalog match exists
- **THEN** the model row / capability panel shows the catalog match and its
  parameters can be applied as the draft defaults, and the saved document writes
  only the fields actually changed

### Requirement: Background 8-hour refresh with atomic swap and persistence

`keel serve` MUST run a non-blocking 8h-jittered refresher (no startup network
I/O) fetching the latest release checksums, CSV and columns contract over HTTPS,
validating them, atomically swapping the runtime catalog and persisting the
last-good copy under `$KEEL_HOME/model-catalog/`. Startup loads that copy from
disk and falls back to embedded on corruption; failures keep the previous
catalog. `GET /v1/models/catalog/status` (`model.read`) reports source, counts
and last attempt/success/error.

#### Scenario: valid refresh swaps catalog

- **WHEN** the background fetcher validates a newer release
- **THEN** resolution/probe/lookup immediately use the new catalog and the
  persisted copy makes the same catalog active after restart
- **AND** the status endpoint reports the new release/sha/counts

#### Scenario: invalid or unavailable refresh keeps previous copy

- **WHEN** the download fails, a checksum mismatches, the contract/columns are
  invalid or a row fails validation
- **THEN** the previous catalog remains active, the error is recorded and logged,
  boot stays healthy and no partial catalog is swapped in

#### Scenario: concurrent swap is race-free

- **WHEN** resolution/probe/lookup run concurrently with a swap under
  `-race`
- **THEN** every reader sees either the old complete catalog or the new complete
  catalog, never a mix

### Requirement: Creator icon mapping is embedded and offline

The sync script MUST embed the models-json icon manifest and generate the pure
brand `vendorIds` → `iconName` mapping (rejecting duplicate brand vendorIds;
agent marks are not creators). Lookups carry `iconName`; the UI renders it via
`ProviderLogo`. Missing creator marks are bundled under
`web/assets/provider-logos/` with LobeHub MIT provenance and hashes; unknown
vendors render the neutral placeholder. No per-model logo is fabricated and no
runtime fetch of models.jixoai.com is allowed.

#### Scenario: manifest maps creators

- **WHEN** a catalog model of a manifest creator is matched
- **THEN** its lookup result carries the manifest `iconName` and the UI resolves
  the bundled mark via `ProviderLogo`

#### Scenario: unknown vendor falls back

- **WHEN** a provider id has no manifest creator entry or bundled asset
- **THEN** `ProviderLogo` renders the neutral placeholder and no other vendor's
  mark is used

## MODIFIED Requirements

### Requirement: Pricing keeps legacy fields and exposes baseline plus tiers

Pricing MUST preserve `currency`, `input`, `output`, `cacheRead`, `cacheWrite`,
`free` and `notes`, and expose the models-json shape: `unit`, `baseline`,
`tiers[]` keyed by `minContextTokens`, `source` and raw provenance `raw`.
Missing upstream price MUST stay null or absent, never invented as zero. The
CSV catalog supplies these values from `pricing.*` columns; `pricing.raw` is
retained when the CSV cell is present and absent otherwise.

#### Scenario: missing upstream price

- **WHEN** a CSV row has empty baseline price cells and empty `pricing.source`
- **THEN** rates and baseline stay absent, tiers stay empty, no numeric price
  is fabricated

#### Scenario: legacy flat pricing still resolves

- **WHEN** a model declares only the legacy flat price block
- **THEN** the existing fields round-trip unchanged and resolve as baseline

### Requirement: Effective price resolves context tiers at boundaries

A pricing helper MUST return the effective base price line for a context size:
the highest tier whose `minContextTokens` is at or below the size, falling back
field-by-field to lower tiers and finally the baseline.

#### Scenario: threshold boundary

- **WHEN** a model has a tier at `minContextTokens: 100000`
- **THEN** context 99999 resolves to baseline and context 100000 to the tier

#### Scenario: omitted tier fields fall back

- **WHEN** a higher tier sets only input and leaves output absent
- **THEN** output falls back to the previous tier then baseline, while input
  uses the higher tier

### Requirement: Snapshot taxonomy maps to the seven existing kinds

CSV `kind` and `subcategories` MUST map to Keel's `ProviderKind` and closed
first-class `Subcategory` vocabulary with `source: declared`, and every imported
model MUST validate against the taxonomy sets. A kind with an empty
subcategories array (for example systemone or an unclassified audio row) is
valid as a kind-only declaration.

#### Scenario: imported snapshot taxonomy

- **WHEN** the embedded CSV catalog loads
- **THEN** every model's kind/subcategories validate and the resolved model
  taxonomy reports `source: declared` for exact catalog matches

### Requirement: Snapshot facts enrich resolution beneath exact rules

Exact catalog `(provider, model)` facts MUST enrich resolved model views
(capabilities, pricing, taxonomy) as a precise catalog layer. Exact document
rules MUST remain strongest; wildcard and baseline rules sit beneath catalog
facts. The probe MUST use exact catalog matches as catalog facts; approximate
matches MUST NOT be used as resolution facts.

#### Scenario: snapshot model resolves end to end

- **WHEN** a provider resolves a model named by the embedded CSV catalog
- **THEN** the resolved view carries catalog context/modalities/pricing/tiers
  and taxonomy, and servicehost and harnessapi projections expose those values

#### Scenario: exact user rule wins

- **WHEN** an exact provider/model rule overrides a catalog property or price
- **THEN** the resolved view uses the rule value while other groups keep the
  catalog facts

## REMOVED Requirements

### Requirement: Embedded snapshot is pinned and offline

**Reason**: The 557 KB full models.json snapshot is replaced by the pinned
models.csv catalog (gzip <30 KB) and its columns contract; Alpha zero
compatibility keeps one catalog, not two.

**Migration**: Use the CSV catalog (`internal/modelcfg` csv catalog +
`models.csv.columns.json`) and its manifest; delete the old snapshot artifact
and loader.

### Requirement: Reproducible snapshot sync

**Reason**: The sync script now pins and generates the CSV catalog, columns
contract, icon manifest and generated mapping instead of a models.json gzip.

**Migration**: Run `node scripts/sync-model-catalog.mjs` / `--check`; the old
models.json artifacts are removed.

### Requirement: Patch contract uses RFC 7386 and immutable provenance

**Reason**: The models-json patch v1 contract over the full snapshot is not
meaningfully preserved over creator-only CSV rows; Alpha zero compatibility
removes it.

**Migration**: Per-model local overrides are written as exact
`providerModelRules` config entries (the model parameter dialog and lookup
`config` produce them). A document still carrying `catalogPatch` fails closed
naming the removal.

### Requirement: Bad patches and invalid merged models fail closed

**Reason**: `catalogPatch` is removed with the snapshot patch contract.

**Migration**: Remove `catalogPatch` from tenant models documents; use exact
`providerModelRules` entries (validated by the existing model-config rules).
