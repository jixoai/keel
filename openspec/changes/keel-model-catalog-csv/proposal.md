# Proposal: keel-model-catalog-csv

> Issue [#669](https://github.com/jixoai/keel/issues/669): Owner request 2026-12-28.
> Integrate `github.com/jixoai/models-json` `dist/models.csv` (and its icon service)
> into Keel. Baseline `origin/main` @ `e31f57613`. Pinned upstream
> `models-json` main `df47dbd9e3fc16cab2e09978bb608f3fa9aac996` (release
> `v2026.12.27.2`): `dist/models.csv` 199,507 B / 41 columns / 700 rows (42
> creator provider ids), deterministic gzip 19,191 B (<30 KB); sidecar
> `dist/models.csv.columns.json` 11,536 B; icon registry
> `https://models.jixoai.com/icons/manifest.json` (16 brand creator marks + agent
> marks; LobeHub MIT attribution).

## Why

Keel today embeds a stale full `models.json` snapshot
(`internal/modelcfg/catalog/models-json.snapshot.json.gz`, 557,624 B gzip; 332
providers / 10,381 models, pinned 2026-12-17). Upstream is now creator-only and
publishes a compact CSV (gzip under 30 KB) plus an icon service. The old
snapshot is too large to refresh every 8 hours, has no model-ID matching /
defaults experience, and no icon linkage. The Owner asked for:

1. embed `models.csv` (gzip) + columns contract offline with manifest + sync
   script + CI drift gate;
2. match a typed model ID to the closest catalog model and offer its parameters
   as defaults (context, max output, modalities, tool/structured output,
   reasoning modes/effort/budget, web search, system messages, baseline/tiers
   pricing, taxonomy) in the model parameter dialog and provider-add flow;
3. query a model and apply its parameters as `providerModelRules` config (API +
   CLI + UI);
4. refresh from models-json in the background every 8 hours, with atomic swap,
   last-good local persistence, non-blocking startup and honest status;
5. map model/provider IDs to embedded creator marks.

## What Changes

- **Alpha zero compatibility (old catalog removed)**: delete the embedded
  `models.json` snapshot, its manifest/patch example, `LoadModelSnapshot`,
  `ApplyPatch` / `ModelCatalogSnapshot`, `snapshotModelConfig`,
  `snapshotProbeFacts`, and the tenant `catalogPatch` (models-json patch v1).
  The CSV catalog replaces them in place. `catalogPatch` is no longer in the
  models-document vocabulary; a document that still carries it fails closed
  naming the removal (no silent shim). Per-model overrides continue via exact
  `providerModelRules`.
- **S1 Embedded CSV catalog**: `scripts/sync-model-catalog.mjs` pins the
  upstream commit/release, fetches `dist/models.csv` + sidecar columns contract
  + icon manifest, writes deterministic gzip
  `internal/modelcfg/catalog/models.csv.gz`, exact
  `models.csv.columns.json`, `icons.manifest.json`, generated
  `web/src/data/models-json-icons.ts`, the icon SVGs for new creator marks, and
  a manifest (repo/commit/release, source path/URL/sha256/bytes, columns
  sha256/bytes, artifact sha256/bytes, row/column/provider counts, kind counts,
  icon manifest provenance). `--check` validates offline and fails closed on
  drift; CI runs it in the existing gate.
- **S2 Parser + catalog**: RFC 4180 CSV parser with strict column-contract
  validation (sidecar version/dialect, exact 41-column vocabulary, required /
  nullable / type checks, strict JSON cells, empty = null, one row per
  `(provider,id)`, modality/kind/subcategory/taxonomy validation, pricing
  baseline+tiers rules). The catalog builds exact `(provider,id)` and normalized
  lookup indexes and exposes the same config/probe fact shapes the old snapshot
  module produced, now derived from CSV columns (`webSearch`, `systemMessages`,
  `midConversationSystemMessages`, `reasoningModes/effort/budget`,
  `avgCacheHitRatePct` retained). Resolution/probe use the active catalog;
  approx matches never enter resolution as facts.
- **S2 Matching + lookup**: deterministic matcher: exact ID → case-insensitive
  → normalized separators/provider prefix (`openai/gpt-x` vs `gpt-x`) →
  family/ID prefix on token boundaries → token-overlap (Jaccard ≥0.6, ≥2 shared
  tokens, ≥1 non-numeric, mirroring `modelkind.Lookup`). Returns `matchedBy`
  (`exact|case-insensitive|normalized|family-prefix|token-overlap`), `confidence`
  (`confirmed` for exact, `reference` for approximate) and `approximate`.
  `GET /v1/models/catalog?modelId=…[&modelId=…][&providerId=…][&kind=…]`
  (permission `model.read`, batch ≤64, stable 400 `invalid_request`) returns
  the matched model facts, `iconName`, and a ready-to-save `config`; it is a
  dedicated endpoint and does not extend the 37-entry
  `GET /v1/models/reference`. CLI: `keel model lookup <modelId>` (declared in
  `keel.model.yaml`).
- **S3 UI defaults**: `ModelMetadataDialog`, the provider-add models step /
  capability panel, and the provider editor's model-ID add flow query the
  lookup endpoint, show a catalog match card (ProviderLogo creator mark,
  display name, provider, matchedBy, 参考值 badge) and let the reader apply its
  parameters to the dialog/provider-add draft or write an exact
  `providerModelRules` config (explicit action, never silently written; the
  "only write changed fields" rule is preserved). All new copy uses `t()` with
  zh-CN + en key parity; only existing kit/sg components.
- **S4 8-hour refresh + persistence**: `internal/modelcatalog.Refresher`
  (started by `keel serve`, non-blocking, interval default 8h with jitter;
  `KEEL_MODEL_CATALOG_REFRESH_INTERVAL` for tests/operators) resolves the latest
  release tag, fetches `SHA256SUMS.txt`, `models.csv` and
  `models.csv.columns.json` from the release, verifies digests + contract +
  catalog counts, atomically swaps the process catalog
  (`modelcfg.InstallModelCatalog`), and persists the last-good copy under
  `$KEEL_HOME/model-catalog/` (`models.csv`, columns, `meta.json`, atomic rename;
  never in the DB). Startup loads the persisted copy synchronously (disk only,
  no network) and falls back to embedded on corruption; failures keep the
  previous copy, log and never fail boot. `GET /v1/models/catalog/status`
  (permission `model.read`) reports source (embedded/persisted/refreshed),
  release/commit, sha256s, counts, last attempt/success and last error.
- **S4 Icons**: icon manifest (16 brand creator marks; `kind: brand` vendorIds)
  is embedded (`internal/modelcfg/catalog/icons.manifest.json`) and validated
  (unique brand vendorIds; unknown provider falls back, never borrows another
  mark). Lookup results carry `iconName`; the generated
  `web/src/data/models-json-icons.ts` is the pure manifest→mapping table; the
  UI uses existing `ProviderLogo`. Missing creator marks from the manifest
  (bytedance, cohere, meta, minimax, mistral, perplexity, stepfun, tencent,
  xai) are added under `web/assets/provider-logos/` with LobeHub MIT
  attribution and source hashes; existing light/dark semantics stay. No
  per-model logo is fabricated (the registry has creator marks only); no
  runtime fetch of `models.jixoai.com`.
- **Docs**: `docs/MODEL-CATALOG.md` §9, `docs/PROVIDER-TAXONOMY.md` §9,
  `docs/PROVIDER-LOGOS.md`, `NOTICE` reproduce the new contract, refresh/
  persistence, matching, lookup, icons and provenance.

## Capabilities

### Modified Capabilities

- `model-catalog`: replaces the embedded models.json snapshot and its patch
  contract with the pinned CSV catalog, deterministic model-ID matcher, lookup
  endpoint/CLI, UI catalog defaults, 8-hour refresh + persistence + status, and
  embedded creator icon mapping. Pricing baseline/tiers, taxonomy mapping and
  exact catalog enrichment remain (now sourced from CSV).

## Impact

- New: `internal/modelcfg/{csv_catalog,csv_match,csv_config}.go` (+ tests),
  `internal/modelcatalog/` (refresher + persistence + tests),
  `internal/harnessapi/model_catalog.go` (+ tests),
  `internal/modelcfg/catalog/models.csv.gz`, `models.csv.columns.json`,
  `icons.manifest.json`, `models.csv.manifest.json`,
  `web/src/data/{models-json-icons,model-catalog-lookup}.ts` (+ tests),
  `web/assets/provider-logos/{bytedance,cohere,meta,minimax,mistral,perplexity,
  stepfun,tencent,xai,xai-dark}.svg`, CLI `lookup`, endpoint rules.
- Removed: `internal/modelcfg/snapshot.go` (+ old tests),
  `catalog/models-json.snapshot.json.gz`, `models-json.example.patch.json`,
  `catalogPatch` support, old snapshot artifacts.
- Modified: `internal/modelcfg/{resolver,probe,overlay,tenant}.go`,
  `internal/loadout/{tenant,assembly}.go`, `internal/servicehost/{host,models}.go`,
  `internal/harnessapi/{settings,api}.go`, `internal/accessgate/matrix.go`,
  `cmd/keel/{serve,model}.go`, `internal/pluginpkg/builtin/keel.model.yaml`,
  `internal/harnessext/plugin_builtin_test.go`,
  `web/src/{data/{contract,http,fixture,store,model-catalog,provider-logos},
  screens/settings}.ts`, locales, scripts, CI gate step, docs, `site/citations.lock.json`.
- No new runtime dependencies; network refresh is background only (no startup
  network I/O) and tests use `httptest`/local servers. No submodule pointer bump,
  no archived change edits, no release notes.

## Decisions for the main agent

1. Use a dedicated `GET /v1/models/catalog` (+ `/v1/models/catalog/status`)
   with `model.read`, leaving `GET /v1/models/reference` untouched for the
   hand-written 37-entry modelkind table.
2. Cache location is `$KEEL_HOME/model-catalog/` (files + `meta.json`), not the
   DB; keelHome resolution matches existing serve paths.
3. Runtime refresh validates against the release `SHA256SUMS.txt` (release
   assets verified to carry `models.csv`, `models.csv.columns.json`,
   `SHA256SUMS.txt`); the release tag is resolved from the
   `releases/latest` redirect, with digest/count checks recorded.
4. `catalogPatch` is removed fail-closed (Alpha zero compatibility); overrides
   are exact `providerModelRules` config.
5. Icons are creator-level marks only (no per-model logo); unknown vendors get
   the neutral placeholder.
