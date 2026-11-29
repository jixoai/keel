# Design: keel-plugin-ecosystem

## 1. Goals and non-goals

**Goals**

- One machine-readable official/community plugin index, generated from the
  packages that really ship, with an integrity digest and a listing API/CLI.
- One authoring standard with executable gates (`keel plugin validate`,
  `keel plugin catalog --check`) and a contribution path a third party can
  follow without reading the Go source.
- Community listings that are visibly separate, carry pinned provenance and a
  publisher-reported artifact checksum, and are never presented as official
  support or as independently verified.

**Non-goals**

- No second plugin runtime, registry or installer. Installed state stays
  `GET /v1/plugins`; installation stays `POST /v1/plugins/install` with durable
  approval.
- No remote marketplace fetch, auto-download or auto-install. The catalog is
  shipped with the binary.
- No code signature infrastructure. Official packages carry a content hash;
  community listings carry a publisher checksum; neither is called a signature.
- No change to the DSH coverage matrix (`plugins/keel.plugin-market/catalog.json`)
  or its validator: it is a capability map, not an installable catalog.

## 2. Source-of-truth model

```
plugins/<id>/plugin.yaml          authoritative package declarations
        │
        │ keel plugin catalog --write   (internal/plugincatalog.Build)
        ▼
plugins/catalog.json              checked-in, reviewable, deterministic
  official[]  generated            community[]  curated + validated
        │
        ├── //go:embed (plugins/catalog.go) ──► keel plugin list
        │                                   └─► GET /v1/plugins/catalog
        │
        └── keel plugin catalog --check   (CI; rebuild + per-entry compare)
```

- **Official entries are generated.** `Build` takes an explicit `sourceRef`
  (the commit/tag whose package trees were hashed) separately from the host
  version, scans `<root>/*/plugin.yaml`, loads each package with
  `pluginpkg.LoadDir` (strict YAML, field validation, tree checks,
  extensibility cross-check), applies `Manifest.CheckEngines`, and projects the
  declaration into an entry. `--write` requires `--source-ref`; `--check` uses
  the ref recorded in the catalog and rebuilds against the current tree. A hand
  edit or an unregenerated package change fails CI.
- **Community entries are curated** in the same file and preserved by `--write`.
  They are validated by the same package, but not regenerated: their source is
  an external repository, not a local package.
- **The installed inventory is separate.** The catalog says what exists to
  install; `GET /v1/plugins` says what this host/tenant has installed and
  enabled. Neither is a projection of the other.
- **Why a checked-in generated file instead of runtime generation only:** it is
  reviewable in the PR that changes a package, diffable (hash drift is visible),
  available offline and embedded in the binary, and it gives the API/CLI one
  document without a repository checkout. The cost is the `--check` gate, which
  is the same pattern as the existing coverage-catalog gate.

## 3. Catalog schema (`keel.plugin-catalog/1`)

```json
{
  "schema": "keel.plugin-catalog/1",
  "official": [{
    "id": "keel.web-search",
    "name": "Web Search",
    "version": "1.0.0",
    "description": "One tool that searches the live web ...",
    "kind": "sidecar",
    "layer": "provider",
    "status": "available",
    "engines": { "keel": ">=0.1.0 <1.0.0" },
    "requires": [],
    "capabilities": {
      "tools": ["keel_web-search_search"],
      "hooks": [], "triggers": [], "commands": [], "cli": [],
      "providers": [], "slots": []
    },
    "permissions": { "net": ["www.bing.com", "..."] },
    "source": {
      "kind": "official-repository",
      "ref": "v0.6.2",
      "path": "plugins/keel.web-search",
      "url": "https://github.com/jixoai/keel/tree/v0.6.2/plugins/keel.web-search"
    },
    "integrity": {
      "algorithm": "sha256",
      "digest": "<64 hex>",
      "scope": "package-tree"
    },
    "support": "official"
  }],
  "community": []
}
```

- `capabilities.tools` is the **published** wire name (what the model calls),
  not the local sidecar name; `commands` is `<plugin>:<name>`; `cli` is the
  space-joined command path; `providers`/`slots` are the declared extension
  ports. This is one projection of `Manifest.PublishedTools`,
  `Manifest.PublishedCommands`, `provides.cli`, `provides.provider*` and
  `provides.slots`, so the catalog cannot invent a capability.
- `integrity.digest` is the package-tree hash (`pluginpkg.HashTree`), the same
  hash the install approval binds. Hidden/working files are not special-cased by
  the catalog; a package tree with an accidental file changes the hash and must
  be regenerated deliberately.
- `status: deferred` marks an official package that ships but cannot be used
  yet. `availability_note` explains why and names the supported path. It is
  never rendered as installable.
- Arrays are sorted and empty arrays are `[]` (not `null`), so the generated
  document is deterministic and diffable.
- Unknown JSON fields are refused on read (`DisallowUnknownFields`): an older
  binary must not silently truncate a newer catalog.

## 4. Manifest changes

- `name` (optional, official gate requires it): one line, ≤80 runes.
- `availability: available|deferred` (optional, default available) and
  `availability_note` (required when deferred, forbidden otherwise).
- Both are validated in `Manifest.Validate`; the official package gate
  (`Environment.RequireName` + `RequireExtensibility`) is used by
  `keel plugin validate --official`, the official package test, `verifypkg` and
  the catalog builder. The runtime install path leaves both gates off, so a
  third-party package without a name or docs still installs.
- The scaffold template now renders `name`; the creation-mode prompt states the
  display name, the corrected webview rule (iframe only), and the validate/list
  commands.

## 5. Listing surfaces

### CLI

```
keel plugin list [--json] [--community|--all]
keel plugin validate <dir>... [--official] [--json] [--keel-version v]
keel plugin catalog --check|--write [--plugins dir] [--path file] [--keel-version v]
```

- `list` reads the embedded catalog; default official, `--community` community,
  `--all` both, `--json` the whole document. Community output carries a
  "listed, not endorsed, not supported by Keel" banner.
- `validate` calls `pluginpkg.LoadDir` with `KnownHookEvent` and (for
  `--official`) both official gates, then `CheckEngines`; it prints field-level
  errors and exits 1 on any failure. It does not install or enable.
- `catalog` is the generation gate. `--write` preserves `community[]`; `--check`
  is the CI command.

### API

`GET /v1/plugins/catalog` returns the document as-is, status 200, protected by
the existing `plugin.read` access key. It does not require a plugin manager (a
deployment with no install surface still lists official packages), and it does
not project tenant state. A malformed embedded document is a 500 build defect,
not a partial list. `/v1/capabilities` reports `plugins.catalog: true`.

## 6. Community model

- One catalog file, two arrays. This is the Magpie `registry.json` model adapted
  to Keel: a single listing document, with a support flag instead of a second
  registry. It avoids two lists drifting while keeping official and community
  entries impossible to confuse.
- Community entries require: valid `id` (not `keel`/`keel.*`), semver, name,
  description, parsed https `source.repo`/`source.url` (no credentials, URL
  pointing at the pinned commit), full 40-char `commit`, `license`, `author`,
  `artifact {url,name,size}`, `integrity` (publisher-reported sha256, scope
  `release-archive`), status, `support: "community"`, and a present
  `endorsed: false`. Tools must be namespaced under the entry id; commands,
  slots and triggers must carry its namespace; text rejects C0/C1 and bidi
  controls.
- Listing is not review of code. `status: reviewed` means listing review
  completed; the docs and the CLI banner say plainly that Keel does not audit,
  sign or support the plugin.
- No auto-install. A user still installs a package directory through the
  approval-bound lifecycle; the catalog is not an installer.
- Delisting keeps the entry with `status: delisted` and a reason, so links do
  not disappear without a trace.

## 7. Magpie mechanics: adopted and rejected

Research inputs (inspected 2026-11-29):

- <https://github.com/yetone/magpie> — core product and built-in plugin runtime
  (`internal/pluginrt`, `docs/subsystems/plugin-runtime.md`), provider-plugin
  ownership (`docs/subsystems/provider-plugins.md`), market reader
  (`internal/plugin/market.go`).
- <https://github.com/magpie-community/plugins> — `registry.json`,
  `packages/<name>/package.json`, `scripts/check.mjs`, `scripts/registry.mjs`,
  `scripts/dist.mjs`, `.github/workflows/pr.yml`, `.github/workflows/publish.yml`,
  README "Writing a package" / "Write your own" / "Checking a package" / "The
  market".

| Mechanic | Magpie implementation | Keel decision |
|---|---|---|
| Single listing document the product reads | `registry.json` at the community repo root; Magpie fetches it (`MarketURL`) every few hours and embeds `market.json` as an offline fallback (`internal/plugin/market.go`) | **Adopted.** One `plugins/catalog.json`, embedded in the binary; no network fetch and no fallback copy to drift. |
| Explicit community/provenance flag | `community: true` on a registry entry; non-community entries are an author's own package and are not browsed as community | **Adopted, stronger.** `support: official|community` plus `endorsed: false`, separate arrays and a hard rejection of the exact `keel` id and the `keel.*` namespace in community. |
| Per-kind package manifest + options | `package.json` `magpie` block (`middleware`, `gateway`, `agent`, `page`, `hooks`, `options`) | **Adapted.** Keel already has `plugin.yaml`; the catalog projects its declared surface instead of adding a second package descriptor. |
| Load-and-shape check in PR CI | `scripts/check.mjs` loads every plugin the way OpenCode/Magpie does, checks hooks/registry shape, signs in to nothing; `pr.yml` runs `HOME=$(mktemp -d) bun test` and `bun scripts/check.mjs` | **Adopted in spirit.** `keel plugin validate` + `go test` + `keel plugin catalog --check`; tests never require a real host, account or network. |
| Registry reader mirrored by a validator | `scripts/registry.mjs` reproduces Magpie's `parseMarket` rules so a wrong type cannot silently empty the market | **Adopted.** One Go reader (`internal/plugincatalog`) is used by the CLI, API and tests; there is no JavaScript mirror to drift. |
| Integrity on the published artifact | `dist/index.json` records each tarball's sha512; Magpie installs only when it matches | **Adopted partially.** Official entries record the package-tree sha256 (the install approval hash); community entries record `artifact {url,name,size}` plus the publisher-reported release-archive sha256 (not independently verified). Keel does not add a dist branch/downloader. |
| Two publication channels (dist branch + npm trusted publishing/OIDC) | `publish.yml`, `dist.mjs`; npm trusted publishing with OIDC | **Rejected.** Keel plugins are Go/host packages with a local-directory install and a durable approval; adding npm/dist download paths would create an unapproved install channel. Publication is a GitHub Release; integrity is the tree hash. |
| Auto-fetch the market every few hours | `MarketURL` refresh + built-in copy | **Rejected.** Keel has no remote market service in this change; a shipped, CI-gated document is deterministic and works offline. A hosted market can replace the provider port later without changing the schema. |
| Built-in plugin runtime with slots/parts | `internal/pluginrt` registers in-process plugins, services, `parts`, settings schemas | **Not applicable.** Keel already has `harnessext`/`pluginruntime`; this change adds no runtime. |
| Very broad plugin kinds (provider, middleware, gateway hooks, page, agent, tools, skills) | Community packages for each kind | **Not adopted.** Keel's kinds remain `in-process|sidecar|webview`; cataloging a different product's kinds would be a second contract. |
| Repository policy docs / PR template / SECURITY.md | The community repo has a README contribution section; no PR template or SECURITY.md was found at the inspected revision | **Adopted with explicit policy.** Keel writes `docs/COMMUNITY-PLUGINS.md` + `CONTRIBUTING.md` with review, CI, provenance and security expectations, because the reference leaves them implicit. |

## 8. Failure modes and security

| Failure | Behavior |
|---|---|
| Package changes but catalog is stale | `keel plugin catalog --check` exits non-zero with the entry id; CI blocks. |
| Hand-edited official entry | `--check` rebuilds from manifests and reports the differing entry. |
| Manifest invalid / version gate fails | `--check` and `keel plugin validate` fail with field-level errors; no catalog entry is generated. |
| Catalog JSON malformed or unknown field | `Parse` fails; `plugins.Catalog()` returns an error; the API answers 500 instead of a partial list. |
| Community entry impersonates official or another package | `id` equal to `keel` or starting `keel.` is rejected; tools/commands/slots/triggers must carry the entry namespace; `support` must be community; missing or true `endorsed` is rejected. |
| Community source floats | `source.commit` must be a full SHA; `integrity.digest` must be a sha256. |
| Catalog used as an installer | Not possible in this change: there is no install-from-catalog route; installation remains local path + approval. |
| Integrity hash mismatch at install | The existing `ExpectedHash` approval binding refuses the package; the catalog does not weaken it. |

## 9. Alternatives considered

1. **Put official packages into the DSH coverage catalog.** Rejected: that file
   describes capability coverage, has different statuses/waves, and is already
   frozen with a validator; mixing installable packages into it would make both
   questions harder to answer.
2. **Generate the catalog only at runtime (no file).** Rejected: official
   packages would have to be embedded or present on disk, the API would depend
   on a repository layout, and PR review would lose the hash diff.
3. **A separate community registry repository.** Rejected for this change: it
   adds a second fetch/sync surface with no user yet. The single file with two
   arrays keeps the separation explicit and can grow into a hosted feed later.
4. **Include bundled in-process plugins in the catalog.** Rejected: they are
   core capabilities always present in the binary and already visible in
   `GET /v1/plugins` (`bundled: true`). The catalog is the optional official
   distribution list; including test/example built-ins would expose internals.
5. **Auto-download from the catalog.** Rejected: it bypasses the durable
   approval and introduces a remote code path; the existing installer is the
   only adoption path.

## 10. Compatibility and versioning

- `keel.plugin-catalog/1` changes only with an incompatible shape; there is no
  dual-read shim.
- Catalog entries are regenerated per release; `engines.keel` is enforced at
  generation and install. A package whose range excludes the running host is
  not installable even if listed.
- Community entries are immutable per version: a new version means a new commit
  and digest, not a silent edit of the existing row.
- The manifest additions are optional for third-party packages; no older
  manifest needs migration. `name` and `availability` are strict fields: a typo
  remains a field-level rejection.

## 11. Verification plan

- `go test ./internal/plugincatalog ./internal/pluginpkg ./plugins ./cmd/keel ./internal/harnessapi ./internal/accessgate ./internal/httpapi`
- `go test -race ./...` in the full CI matrix; `gofmt -l .` empty; `go vet ./...`
- `go run ./cmd/keel plugin catalog --check`
- `go run ./cmd/keel plugin validate plugins/keel.context-memory plugins/keel.plugin-market plugins/keel.web-search`
- `go run ./plugins/tools/verifypkg`
- `openspec validate keel-plugin-ecosystem --strict` and
  `openspec validate --specs --strict`
- `node site/scripts/check-citations.mjs` if site docs are touched
- Evidence: `openspec/changes/keel-plugin-ecosystem/evidence/verification.txt`
  and `evidence/magpie-research.md`.
