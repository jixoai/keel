# Proposal: keel-plugin-ecosystem

## Why

Keel ships a real plugin package contract (`plugin.yaml`, validation, lifecycle,
permissions, audit, sidecars, slots) and four official packages, but there is no
single answer to three user questions:

1. **What official plugins can I install?** The only machine-readable list today
   is the DSH coverage matrix (`plugins/keel.plugin-market/catalog.json`), which
   answers "which capability is covered", not "which package can I install, at
   what version, with what tools and permissions".
2. **How do I write a plugin the host will accept?** The rules are spread across
   `docs/PLUGIN-EXTENSIBILITY.md`, the manifest validator, package READMEs and a
   prompt section inside creation mode. There is no authoring standard with a
   validation command, packaging rules and test expectations.
3. **How does a third-party author contribute or get listed?** There is no
   contribution path, no review policy, and no way to distinguish a
   community-maintained plugin from an official one without implying
   endorsement.

The reference ecosystem (Magpie, <https://github.com/yetone/magpie>, and its
community plugin repo, <https://github.com/magpie-community/plugins>) solves
these with concrete mechanics: a generated/curated registry that the product
reads, per-kind package manifests with tests and a `check` script in PR CI, a
`community` flag on listings, an explicit "writing a package" section, and
dist/npm publication with a recorded sha512 that the installer verifies. This
change adopts the mechanics that fit Keel and rejects the ones that would create
a second runtime or an unverified download path.

## What Changes

- **Official/community catalog.** `plugins/catalog.json` becomes the single
  machine-readable plugin index: `official[]` is generated from
  `plugins/*/plugin.yaml` (id, name, version, description, kind, layer,
  availability, engines, requires, capabilities/tools, permissions, source,
  package-tree sha256), `community[]` is curated separately with pinned
  provenance, `artifact {url,name,size}`, a publisher-reported checksum and
  present `endorsed: false`. `keel plugin catalog --write` regenerates official entries
  and preserves community; `--check` is the CI gate. There is no second
  hand-maintained inventory: official entries cannot be edited by hand.
- **Listing surfaces.** `GET /v1/plugins/catalog` returns the catalog (read-only,
  available without a plugin manager); `keel plugin list [--json|--community|--all]`
  prints it locally from the embedded copy. `GET /v1/plugins` remains the live
  installed/enabled inventory; the catalog is distribution data.
- **Authoring standard.** Add `name` and official-only `availability` /
  `availability_note` to `plugin.yaml`; document the full manifest, tool/action
  and command naming, permission budget and enforcement boundary, compatibility
  rules, packaging/integrity, and test expectations in
  `docs/PLUGIN-AUTHORING.md`. Add `keel plugin validate` using the same parser,
  field rules and `engines.keel` gate as install; `--official` adds the display
  name and extensibility-document gates. The scaffold template, creation-mode
  prompt and official packages follow the same standard.
- **Community path.** Add `docs/COMMUNITY-PLUGINS.md` and a plugin section in
  `CONTRIBUTING.md`: external repository layout, `community[]` entry schema,
  PR/review requirements, CI gates, security/review policy, provenance and
  signing expectations, and how community listings stay separate from official
  ones without implying endorsement. No third-party code is vendored into this
  repository and nothing is auto-installed from the community list.
- **Gates and evidence.** CI runs `keel plugin catalog --check` after `go build`;
  tests cover catalog generation/integrity, manifest fields, permission
  projection, version rejection, official/community separation and documentation
  links. Evidence lives in `evidence/`.

## Impact

- New packages: `internal/plugincatalog` (generator/validator) and a root
  `plugins` Go package that embeds `catalog.json`.
- New CLI: `keel plugin list|validate|catalog`; new API route
  `GET /v1/plugins/catalog` and access-matrix rule `plugin.read`.
- Manifest schema additions are optional for third-party packages and required
  by the official gate; alpha keeps no compatibility shim for older manifests
  that would need one (none do).
- The DSH coverage matrix (`plugins/keel.plugin-market/catalog.json`) and its
  validator are unchanged; it is a capability map, not the installable catalog.
- Community listings do not change installation: the existing approval-bound
  local package path is still the only installer.
