## ADDED Requirements

### Requirement: Embedded snapshot is pinned and offline

Keel MUST embed the `github.com/jixoai/models-json` v1 snapshot pinned to a
recorded commit and source SHA-256. The manifest MUST record commit, source
path/SHA-256/bytes, artifact SHA-256/bytes and counts. Startup and runtime MUST
NOT fetch the snapshot or any upstream over the network.

#### Scenario: source tampered or drifted
- **WHEN** the embedded artifact or manifest differs from the pinned source
  digest, byte count or recorded metadata
- **THEN** snapshot loading fails closed instead of resolving partial data

#### Scenario: snapshot equivalence
- **WHEN** the embedded artifact is decompressed
- **THEN** it equals the pinned `dist/models.json` bytes and reports the pinned
  provider/model/taxonomy counts

### Requirement: Reproducible snapshot sync

The sync script MUST generate the embedded artifact deterministically, verify
the pinned source digest, and refuse drift. `--check` MUST exit non-zero when
the working tree no longer matches the pinned snapshot.

#### Scenario: deterministic sync
- **WHEN** the sync script runs twice from the pinned source then `--check` runs
- **THEN** both artifacts are byte-identical and `--check` exits 0

#### Scenario: stale working tree
- **WHEN** the artifact or manifest is modified after generation
- **THEN** `--check` exits non-zero and names the stale files

### Requirement: Patch contract uses RFC 7386 and immutable provenance

Keel MUST support models-json patch v1: `patchVersion: "1"`, `overrides[]`
targeting one existing model by `provider` + `id`, and RFC 7386 merge
semantics. Structural fields `provider`, `id` and `sources` MUST be immutable.

#### Scenario: override merges fields and replaces arrays
- **WHEN** an override sets a baseline field and a new tier list
- **THEN** untouched baseline siblings remain, arrays replace wholesale, and
  null removes only an optional member

#### Scenario: structural edit refused
- **WHEN** a patch attempts to change `provider`, `id` or `sources`
- **THEN** the patch is rejected before any model is resolved

### Requirement: Bad patches and invalid merged models fail closed

Duplicate targets, missing targets, unknown fields, wrong patch versions and
merged models failing snapshot schema or semantic validation MUST be rejected.
Local overrides MUST live in the tenant models document under
`catalogPatch` and validate before resolution.

#### Scenario: bad patch at load
- **WHEN** a tenant models document carries a bad `catalogPatch`
- **THEN** overlay construction and service boot fail closed naming the patch

#### Scenario: merged model invalid
- **WHEN** an override produces an invalid kind, subcategory, negative price,
  unsorted tiers or deletes a required field
- **THEN** the patch is rejected and the original snapshot stays unchanged

### Requirement: Pricing keeps legacy fields and exposes baseline plus tiers

Pricing MUST preserve `currency`, `input`, `output`, `cacheRead`, `cacheWrite`,
`free` and `notes`, and expose the models-json shape: `unit`, `baseline`,
`tiers[]` keyed by `minContextTokens`, `source` and raw provenance `raw`.
Missing upstream price MUST stay null or absent, never invented as zero.

#### Scenario: missing upstream price
- **WHEN** a snapshot model's baseline is null
- **THEN** rates and baseline stay absent, tiers stay empty, no numeric price
  is fabricated, and raw provenance is retained when present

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

Snapshot `kind` and `subcategories` MUST map to Keel's `ProviderKind` and
closed first-class `Subcategory` vocabulary with `source: declared`, and every
imported model MUST validate against the taxonomy sets.

#### Scenario: imported snapshot taxonomy
- **WHEN** the embedded snapshot loads
- **THEN** all seven kinds and every model's kind/subcategories validate, and
  the resolved model taxonomy reports `source: declared`

### Requirement: Snapshot facts enrich resolution beneath exact rules

Exact snapshot `(provider, model)` facts MUST enrich resolved model views
(capabilities, pricing, taxonomy) as a precise catalog layer. Exact document
rules MUST remain strongest; wildcard and baseline rules sit beneath snapshot
facts. The probe MUST use exact snapshot matches as catalog facts.

#### Scenario: snapshot model resolves end to end
- **WHEN** a provider resolves a model named by the embedded snapshot, with or
  without a tenant `catalogPatch`
- **THEN** the resolved view carries snapshot context/modalities/pricing/tiers
  and taxonomy, and servicehost and harnessapi projections expose those values

#### Scenario: exact user rule wins
- **WHEN** an exact provider/model rule overrides a snapshot property or price
- **THEN** the resolved view uses the rule value while other groups keep the
  snapshot facts
