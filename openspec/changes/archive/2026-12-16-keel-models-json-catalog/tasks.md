# Tasks: keel-models-json-catalog

> Issue #386. Baseline: `origin/main` @ `c304d33f`. Pinned snapshot:
> `github.com/jixoai/models-json` commit `738a1da72b0e2793fb9228814681eb6286908b4b`.

## 1. Embedded snapshot and reproducible sync

- [x] 1.1 `scripts/sync-model-catalog.mjs` fetches/accepts the pinned
      `dist/models.json`, verifies its SHA-256, writes the deterministic gzip
      artifact + manifest, and `--check` fails closed on drift. Two runs are
      byte-identical.
      Evidence: `scripts/sync-model-catalog.mjs`;
      `internal/modelcfg/catalog/models-json.snapshot.json.gz` (557,624 bytes,
      sha256 `237164c7…`); `models-json.manifest.json` (commit
      `738a1da72b0e2793fb9228814681eb6286908b4b`, source sha256 `2c4c8c80…`,
      332 providers / 10,381 models / 7 kinds).
- [x] 1.2 `EmbeddedModelSnapshot()` embeds the artifact + manifest, verifies
      digest/bytes/counts once, and parses/validates strictly; no network I/O at
      runtime or startup.
      Evidence: `internal/modelcfg/snapshot.go`; `snapshot_test.go:
      TestEmbeddedModelSnapshotMatchesPinnedManifest`,
      `TestEmbeddedSnapshotRawRoundTripThroughValidator`.

## 2. Patch contract and local override location

- [x] 2.1 `ApplyPatch` implements models-json patch v1: RFC 7386 merge,
      `overrides[]` target `provider` + `id`, structural fields immutable,
      duplicate/unknown targets and unknown fields refused, merged models
      revalidated against snapshot semantics.
      Evidence: `internal/modelcfg/snapshot.go` (`ApplyPatch`,
      `mergeSnapshotModel`); `snapshot_test.go:
      TestSnapshotPatchExampleValidatesAndMerges`,
      `TestSnapshotPatchMergeSemanticsAndImmutableFields`,
      `TestSnapshotPatchBadPatchesFailClosed`.
- [x] 2.2 Local overrides live in the tenant models document under
      `catalogPatch`; `OverlayFromDocument` validates/applies fail-closed.
      Documented in `docs/MODEL-CATALOG.md` §9.3; example patch committed at
      `internal/modelcfg/catalog/models-json.example.patch.json`.
      Evidence: `overlay.go`, `tenant.go`; `snapshot_pricing_test.go:
      TestCatalogPatchInTenantDocumentChangesResolvedModel`,
      `TestBadCatalogPatchInOverlayFailsClosed`.

## 3. Pricing baseline + context-size tiers

- [x] 3.1 `Pricing` keeps legacy fields and adds `unit`, `baseline`, `tiers[]`
      (`minContextTokens`, `source`), `source`, `raw`; validation accepts the
      shape while still refusing unknown keys; missing upstream price stays
      null/absent; raw provenance retained.
      Evidence: `internal/modelcfg/types.go`, `catalog.go`,
      `snapshot_pricing_test.go: TestSnapshotPricingShapeAndTierBoundaries`,
      `TestSnapshotMissingPriceStaysAbsent`,
      `TestPricingShapeValidationAcceptsModelsJSONAndRejectsBadValues`.
- [x] 3.2 `Pricing.EffectivePrice(contextTokens)` / `ModelView.EffectivePrice`
      choose the highest tier with `minContextTokens <= contextTokens` and fall
      back field-by-field to lower tiers and baseline; legacy flat-only pricing
      resolves unchanged.
      Evidence: `internal/modelcfg/pricing.go`; `snapshot_pricing_test.go:
      TestEffectivePriceFieldFallbackAndLegacyFlat`.

## 4. Taxonomy and resolution integration

- [x] 4.1 Snapshot kinds/subcategories map into the existing seven-kind
      `Taxonomy` with `source: declared`; every imported model validates.
      Evidence: `snapshot.go` (`SnapshotModel.Taxonomy`); `snapshot_test.go:
      TestSnapshotTaxonomyMapsToSevenKinds`.
- [x] 4.2 Snapshot exact model facts enrich resolution (capabilities/pricing/
      taxonomy/max output) beneath exact user rules; `catalogPatch` changes the
      resolved model; probe catalog facts use snapshot exact matches.
      Evidence: `resolver.go` (`evaluateModelConfigWithSnapshot`),
      `probe.go`; `snapshot_pricing_test.go:
      TestSnapshotFactsEnrichResolvedModelAndExactRulesWin`,
      `TestSnapshotModelFeedsProbeCatalogFacts`.

## 5. End-to-end tests

- [x] 5.1 `internal/servicehost/snapshot_catalog_test.go` resolves a snapshot
      model with tenant `catalogPatch` through `newModelsService` and fails boot
      on bad patches.
- [x] 5.2 `internal/harnessapi/snapshot_catalog_test.go` serves the same
      resolution through `/v1/models` and `/v1/providers` with baseline + tiers +
      taxonomy + raw provenance.

## 6. Docs and gates

- [x] 6.1 `docs/MODEL-CATALOG.md` §9 and `docs/PROVIDER-TAXONOMY.md` §9 document
      snapshot provenance, sync/check, local patch location, pricing tiers and
      taxonomy mapping.
- [x] 6.2 `go test ./internal/modelcfg/... ./internal/servicehost/...
      ./internal/harnessapi/... -count=1`; focused `-count=3`; `go vet`,
      `gofmt -l`, `go build ./...`; `node site/scripts/check-citations.mjs`;
      `node scripts/race-shards.mjs --check`; `openspec validate
      keel-models-json-catalog --strict`.
- [x] 6.3 Mutation checks: removing snapshot enrichment, disabling immutability
      or the structural merge guard, making the tier boundary exclusive, and
      disabling `catalogPatch` application each turned the named tests red;
      `node scripts/sync-model-catalog.mjs --source …` twice was byte-identical,
      a tampered artifact made `--check` exit 1, and `--check`/`.test.mjs` pass
      on the restored tree. CI gates job runs the snapshot drift gate.
      Evidence: `scripts/sync-model-catalog.test.mjs`, `.github/workflows/ci.yml`.
