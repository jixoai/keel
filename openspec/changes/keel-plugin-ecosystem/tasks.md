# Tasks: keel-plugin-ecosystem

Evidence: `evidence/verification.txt`, `evidence/magpie-research.md`.

## 0. Discovery and contract

- [x] Inspect existing plugin seams: `plugin.yaml`/`internal/pluginpkg`, manager/lifecycle, sidecar loader, permissions, API, UI hosting, creation mode, official packages, coverage catalog
- [x] Research Magpie core and community plugin repository mechanics (registry, per-kind manifests, PR checks, dist/npm integrity)
- [x] Freeze decisions in `design.md`: one generated catalog, embedded read path, no auto-install, community separated

## 1. Manifest standard

- [x] Add optional `name`, official-only `availability`/`availability_note` to `plugin.yaml` with field-level validation
- [x] Add `Environment.RequireName`; wire it into the official package gate (`keel plugin validate --official`, official test, verifypkg, catalog builder)
- [x] Add official package names and mark `keel.oar` deferred with a note
- [x] Update the scaffold template and creation-mode plugin standard prompt
- [x] Tests: name/availability field errors, official name gate, deferred note

## 2. Official/community catalog

- [x] Implement `internal/plugincatalog`: schema, projection (published tools/commands/CLI/providers/slots), validation, deterministic marshal, atomic write, Build/Check, community validation
- [x] Generate `plugins/catalog.json` from the four official packages; `keel.oar` is `deferred`
- [x] Embed the catalog in the root `plugins` package and expose `Catalog()`/`CatalogJSON()`
- [x] Tests: real-tree check, stale-entry detection, version rejection, official/community separation, deterministic round trip, embedded copy

## 3. Listing surfaces

- [x] `keel plugin list [--json|--community|--all]` with official table, deferred note and community "not endorsed" banner
- [x] `keel plugin validate <dir>... [--official|--json|--keel-version]` with field-level and JSON output
- [x] `keel plugin catalog --check|--write` generation gate that preserves the community array
- [x] `GET /v1/plugins/catalog` (no manager needed) + `plugins.catalog` capability + `plugin.read` access-matrix rule
- [x] Tests: CLI list/validate/check/write, API route/capability, route matrix

## 4. Authoring and community docs

- [x] `docs/PLUGIN-AUTHORING.md`: layout, full manifest fields, naming, permissions, compatibility, validate/test, packaging/integrity, official vs community checklist
- [x] `docs/COMMUNITY-PLUGINS.md`: separate listing, external repo layout, entry schema, PR/review/CI, security/provenance/signing, update/delist
- [x] `CONTRIBUTING.md` plugin section; clarify `docs/PLUGIN-CATALOG.md` §0 and the market README that the coverage matrix is not the installable catalog
- [x] Update `docs/PLUGIN-EXTENSIBILITY.md` for the new manifest fields
- [x] Tests: docs files exist and keep naming the executable gates; catalog document location

## 5. Gates and evidence

- [x] Add `plugin catalog` CI step after `go build`
- [x] Run `gofmt -l .`, `go vet ./...`, affected `go test`, full `go test ./...`
- [x] Run `keel plugin catalog --check`, `keel plugin validate` on official packages, `verifypkg`
- [x] Run `openspec validate keel-plugin-ecosystem --strict` and `openspec validate --specs --strict`
- [x] Capture exact commands/exit codes in `evidence/verification.txt`; capture Magpie sources/mechanics in `evidence/magpie-research.md`
- [x] Self-review of the full diff for P0/P1 (none found); independent headless reviewer attempts were blocked by the local model auth (zcode 401; claude unrecognized model) — an independent reviewer is still required before merge
- [x] Archive readiness: tasks complete, specs/design/proposal consistent

## 6. Independent review fixes (2026-11-29)

Review of `8e49e629` returned FAIL with two P1s; both are fixed with regressions.

- [x] P1-1: share the closed hook-event set in `internal/hookset`; `plugincatalog.Build`,
  `verifypkg`, `keel plugin validate` and the official package test use the same predicate as install;
  regression tests refuse `provides.hooks: [bogus.event]` via catalog Build, Check and CLI `--write/--check`
- [x] P1-2: template renders a separate quoted `name` capped/validated at 80 runes; creation caps
  title/defaulted title at 80, quotes YAML scalars; tests cover an 81-rune title and an omitted title
  with a 120-rune purpose (including `:`/`#`)
- [x] P2: community entries carry `artifact {url,name,size}`; checksum documented as publisher-reported
  and not independently verified (no "verifiable" claim)
- [x] P2: community spoofing hardening: tools namespaced under the normalized id, commands/slots/triggers
  under the entry namespace, parsed https URLs without credentials, C0/C1/bidi controls rejected,
  exact `keel` reserved
- [x] P2: `engines.keel` syntax validated with an empty host version; CLI `plugin list` validates the
  embedded catalog; official `source.path` equals `plugins/<id>` and URLs pin `source.ref`
- [x] P2: count assertions no longer hard-code 4/0; `verifypkg` has `-official` and only requires the
  official name/extensibility gate for the default `plugins` root; docs aligned; CI step renamed

## 7. Source-ref review fixes (2026-11-29)

Review of `69f00724` found the catalog `source.ref` was the host version
(`v0.6.2`) while the hashed package trees were later commits.

- [x] `plugincatalog.Build` takes an explicit `sourceRef` separate from the host
  version; every official entry's `Source.Ref` is that ref and the URL is exact
- [x] `keel plugin catalog --write` requires `--source-ref <tag|commit>`;
  `--check` reads the ref recorded in the catalog, rebuilds against the current
  tree and uses `--keel-version` only for the engines gate
- [x] Documented the order: commit package changes without the catalog, run
  `keel plugin catalog --write --source-ref $(git rev-parse HEAD)`, commit the
  catalog; the ref points at the parent commit whose tree was hashed
- [x] Tests: explicit ref/URL, ref shape, git fixture commit↔tree hash, and the
  embedded-catalog test uses its own host-version constant instead of deriving
  it from `Source.Ref`
- [x] P2s: UI title 128 vs name 80 preserved; exact namespace suffix and exact
  source URL; invisible/format controls rejected; exact `keel` documented;
  two-catalog hash coupling documented; official-field lockstep documented;
  `verifypkg -official` explicit tri-state; custom `--plugins` root documented
  as keeping canonical `plugins/<id>` source paths
