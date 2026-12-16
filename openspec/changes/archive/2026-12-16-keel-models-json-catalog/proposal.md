# Proposal: keel-models-json-catalog

> Issue [#386](https://github.com/jixoai/keel/issues/386): Owner approved direction A
> and the pricing/patch answers on 2026-12-16. The public catalog repository
> `github.com/jixoai/models-json` delivered schema v1 at commit
> `738a1da72b0e2793fb9228814681eb6286908b4b` (`dist/models.json`, 332 providers /
> 10,381 models; `dist` sha256 `2c4c8c80…`). Baseline `origin/main` @ `c304d33f`.
>
> Field contract and provenance: `docs/MODEL-CATALOG.md` §9 and
> `docs/PROVIDER-TAXONOMY.md` §9. The snapshot stays a build-time producer input:
> Keel embeds a pinned copy and performs no network I/O at runtime or startup.

## Why

Keel's runtime catalog currently ships eight hand-maintained providers; model
capabilities, pricing and taxonomy for the wider ecosystem are missing or
guessed from probe heuristics. `jixoai/models-json` now publishes a versioned
public snapshot (providers, models, capabilities, seven-kind taxonomy,
baseline token price with context-size tiers, raw upstream pricing provenance,
and a local patch contract). Keel needs to consume that snapshot without turning
it into a runtime dependency, and local differences (negotiated prices,
regional edits) need a validated override path that cannot silently corrupt the
snapshot.

## What Changes

- **Embedded pinned snapshot**: `internal/modelcfg/catalog/models-json.snapshot.json.gz`
  is the exact pinned `dist/models.json` bytes in a deterministic gzip envelope
  (fixed header, level 9, mtime 0, OS 255). `models-json.manifest.json` records
  the repository, commit, source path/SHA-256/bytes, artifact SHA-256/bytes and
  snapshot counts/kinds. `modelcfg.EmbeddedModelSnapshot()` verifies the digest
  and validates the snapshot once; no runtime/startup network fetch exists.
- **Reproducible sync**: `scripts/sync-model-catalog.mjs` pins the commit,
  verifies the source digest, writes the deterministic artifact and manifest,
  and `--check` fails closed when the working tree no longer matches the pinned
  snapshot (with a local `--source` path for offline builds/tests). Two runs are
  byte-identical.
- **Patch contract / local overrides**: `ModelCatalogSnapshot.ApplyPatch`
  implements the models-json patch v1 contract: RFC 7386 merge patch over
  `overrides[]` targeting `provider` + `id`, structural fields
  (`provider`, `id`, `sources`) immutable, duplicate targets/unknown targets/
  unknown fields rejected, and every merged model strictly revalidated. Local
  overrides live in the **tenant models document** under top-level
  `catalogPatch` (a patch v1 object); `OverlayFromDocument` validates/applies it
  fail-closed before resolution, so a bad patch cannot boot or save. The
  embedded catalog directory carries an example patch
  (`models-json.example.patch.json`).
- **Pricing baseline + context tiers**: `modelcfg.Pricing` keeps the existing
  fields (`currency`, `input`, `output`, `cacheRead`, `cacheWrite`, `free`,
  `notes`) and gains the models-json shape (`unit`, `baseline`, `tiers[]` with
  `minContextTokens`, `source`, `raw`). Missing upstream prices stay null/
  absent (no invented numbers); raw upstream pricing provenance is retained.
  `Pricing.EffectivePrice(contextTokens)` / `ModelView.EffectivePrice` resolve
  the highest tier at or below the context size with field-level fallback to
  lower tiers and the baseline; existing flat-only pricing still works.
- **Taxonomy mapping**: snapshot `kind` / `subcategories` map directly into the
  existing seven-kind `ProviderKind` / `Subcategory` taxonomy with
  `source: declared`; every imported model validates against the closed sets.
  Snapshot models enrich resolution as a precise catalog layer (exact user
  rules remain strongest; wildcard/baseline rules sit beneath it), and the
  provider probe reports snapshot catalog facts for exact matches.
- **Tests**: deterministic import/artifact; snapshot/manifest equivalence and
  counts; strict snapshot and patch validation (immutability, RFC 7386 merge,
  bad patches fail closed); price tier boundaries and missing-price absence;
  taxonomy mapping counts; real `modelcfg` resolution plus servicehost and
  harnessapi end-to-end tests where the existing catalog tests live.

## Capabilities

### New Capabilities

<!-- None: the embedded snapshot and pricing/patch rules extend model-catalog. -->

### Modified Capabilities

- `model-catalog`: adds the pinned embedded models-json snapshot, the local
  `catalogPatch` override contract, the baseline + context-tier pricing shape
  and resolution helper, and the snapshot taxonomy/resolution bridge while
  preserving the existing per-model document vocabulary.

## Impact

- New: `scripts/sync-model-catalog.mjs`,
  `internal/modelcfg/catalog/models-json.{snapshot.json.gz,manifest.json,example.patch.json}`,
  `internal/modelcfg/snapshot.go`, `internal/modelcfg/pricing.go`, and their tests.
- Modified: `internal/modelcfg/{types,catalog,resolver,overlay,tenant,probe}.go`
  (pricing types/validation, snapshot layer in resolution, `catalogPatch` in the
  tenant document, snapshot probe fallback).
- Docs: `docs/MODEL-CATALOG.md`, `docs/PROVIDER-TAXONOMY.md`.
- No runtime network access, no new HTTP route/permission key, no web change.
  The embedded artifact adds ~558 KB compressed to the binary (well under the
  8192 KiB size gate).
