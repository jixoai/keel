# Tasks: keel-model-catalog-csv

> Issue #669. Baseline `origin/main` @ `e31f57613`; pinned models-json commit
> `df47dbd9e3fc16cab2e09978bb608f3fa9aac996` (release `v2026.12.27.2`).

## 1. Embedded CSV catalog + sync script + CI

- [x] 1.1 `scripts/sync-model-catalog.mjs` pins the commit/release, fetches
      `dist/models.csv`, `dist/models.csv.columns.json` and the icons manifest,
      verifies digests, writes deterministic gzip artifact + exact contract +
      icons manifest + generated web mapping + manifest, and `--check` validates
      offline.
- [x] 1.2 Remove the old `models.json` snapshot, example patch and manifest;
      update `scripts/sync-model-catalog.test.mjs` and the CI gate step.
- [x] 1.3 Manifest records repo/commit/release/source path/URL/sha256/bytes,
      columns sha256/bytes, artifact sha256/bytes, row/column/provider counts,
      kind counts and icon manifest provenance.

## 2. CSV parser + catalog + matching

- [x] 2.1 RFC 4180 parser with strict column-contract validation, strict JSON
      cells, empty=null, duplicate `(provider,id)` rejection, taxonomy/modality/
      pricing validation and non-vacuous malformed-row tests.
- [x] 2.2 Catalog index keyed by exact `(provider,id)` and lookup keys; exposes
      facts in resolution/probe shapes (capabilities, pricing baseline+tiers+
      source, taxonomy, display name, family, iconName).
- [x] 2.3 Deterministic matcher exact → case-insensitive → normalized/provider
      prefix → family prefix → token-overlap with `matchedBy`, `confidence`,
      `approximate`; tests cover each step, ties, kind restriction and misses.
- [x] 2.4 Replace `EmbeddedModelSnapshot`/`snapshotModelConfig`/
      `snapshotProbeFacts`/`ApplyPatch`/`catalogPatch` with the CSV catalog;
      remove `catalogPatch` from the tenant document vocabulary fail-closed;
      update resolver/probe/overlay/tenant tests.

## 3. Lookup endpoint + CLI

- [x] 3.1 `GET /v1/models/catalog` (batch ≤64, `providerId`, `kind`, 400
      `invalid_request`) under `model.read`; returns matched model facts,
      `iconName` and ready-to-save `config`; accessgate rule + tests.
- [x] 3.2 `keel model lookup <modelId>` CLI declared in `keel.model.yaml` with
      usage/exit codes; tests with stub server; `/v1/models/reference` untouched.

## 4. 8-hour refresh + persistence + status

- [x] 4.1 `internal/modelcatalog.Refresher`: jittered 8h interval, non-blocking
      start, release tag + SHA256SUMS + CSV + columns fetch over HTTPS, digest/
      contract/count validation, atomic catalog swap, last-good persistence
      under `$KEEL_HOME/model-catalog/` with atomic rename and startup load.
- [x] 4.2 Tests: valid refresh swap, digest mismatch/contract invalid rejection,
      network failure fallback, concurrency under `-race`, restart persistence,
      no startup network I/O.
- [x] 4.3 `keel serve` wiring (no boot failure on refresh error) and
      `GET /v1/models/catalog/status` under `model.read` + accessgate rule.

## 5. UI catalog defaults + icons

- [x] 5.1 `ModelMetadataDialog` and provider-add / provider model-ID flows query
      the lookup, show catalog match card (ProviderLogo, display name, creator
      provider, matchedBy, 参考值) and apply defaults explicitly without silent
      writes; only changed fields saved; `t()` copy with zh-CN+en parity.
- [x] 5.2 Icons manifest embedded; generated `web/src/data/models-json-icons.ts`
      mapping; new creator marks added under `web/assets/provider-logos/` with
      LobeHub MIT provenance; unknown vendor → neutral placeholder; pure tests.
- [x] 5.3 UI tests: match card + apply defaults + approximate 参考值 badge +
      provider-add flow; full `nsh check` and targeted TUI tests.

## 6. Docs and gates

- [x] 6.1 Update `docs/MODEL-CATALOG.md`, `docs/PROVIDER-TAXONOMY.md`,
      `docs/PROVIDER-LOGOS.md`, `NOTICE`.
- [x] 6.2 Run Go gates (`gofmt -l .`, `git diff --check`, `go vet ./...`,
      targeted `go test -race -p 1`, `TMPDIR=/private/tmp go test ./cmd/keel`,
      `go test ./internal/architecture/...`, `GOOS=windows go vet` + `go test
      -c` on touched packages), web gates (`nsh check`, targeted `nsh test
      --target tui`), `openspec validate keel-model-catalog-csv --strict`,
      sync `--check` and CI gate tests.
