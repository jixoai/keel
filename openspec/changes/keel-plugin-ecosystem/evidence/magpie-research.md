# Magpie plugin ecosystem research

Inspected 2026-11-29. Two repositories were relevant:

- `yetone/magpie` (core product) — <https://github.com/yetone/magpie>, main
  `de3953996f24ab8d4a75f1d334b5a2a0ceff4a90`.
- `magpie-community/plugins` (community listing + packages) —
  <https://github.com/magpie-community/plugins>, main
  `ab3b1942f080bf925964431931961f4b3ecdb7f0`.

The core repository's `plugins/` tree is its **built-in** plugin runtime
(`internal/pluginrt`, `docs/subsystems/plugin-runtime.md`). The community
repository is the **third-party ecosystem** (`registry.json` + `packages/`).
They are different mechanisms; conflating them would copy the wrong part.

## What the community repository actually does

| Concern | Mechanism (file) | Detail |
|---|---|---|
| Listing | `registry.json` (~98 KB) | `{version: 1, plugins: [{package, name, icon, providers, community, replaces, kind, summary:{en,zh}}]}`. A provider entry has no `kind`; middleware/hooks/agent/tools/page set one. |
| Community flag | `registry.json` `community: true` | Magpie's reader says a non-community entry is an author's own package, shown only on search under its publisher, never browsed; community entries are the community-maintained list (`internal/plugin/market.go`, `Listing.Community`). |
| Fetch/offline | `internal/plugin/market.go` `MarketURL` + embedded `market.json` | Fetches `https://raw.githubusercontent.com/magpie-community/plugins/main/registry.json`, keeps a built-in copy for when GitHub is unreachable; refreshes every few hours. |
| Package manifest | `packages/<name>/package.json` | Name namespaced by kind (`@magpie-community/tools-<name>`, `.../middleware-<name>`, `.../agent-<name>`, `.../page-<name>`, `.../opencode-<name>-auth`); a `magpie` object declares the entry (`middleware`, `gateway`, `agent`, `page`, `hooks`, `options`), no runtime dependencies unless needed. |
| Per-package tests | `*.test.mjs` beside the entry | The repo's PR runs `HOME=$(mktemp -d) bun test` (tests refuse a real home; no real sign-in is read) plus `bun scripts/check.mjs`. |
| Listing check | `scripts/registry.mjs` | Reproduces Magpie's `parseMarket` rules: unknown fields, wrong types, duplicate package, bad `kind`, non-boolean `community`, non-https icon, missing en/zh summary all fail. The comment explains that one wrong type would empty the whole market in the typed reader. |
| Package shape check | `scripts/check.mjs` | Checks `registry.json` first, then imports every package the way OpenCode/Magpie does, checks the returned hooks (`auth`, tools, etc.), and never signs in or sends a request. Each package gets its own temp directory. |
| PR CI | `.github/workflows/pr.yml` | `test`: checkout, Bun + Node 24, `HOME=$(mktemp -d) bun test`, `bun scripts/check.mjs`. `on-npm`: informational only; a package new to npm does not hold the merge. |
| Publication/integrity | `.github/workflows/publish.yml`, `scripts/dist.mjs` | Every version is packed to a `dist` branch: `tgz/<file>` + `index.json` with each version's tarball name and **sha512**; Magpie installs a tarball only when the sha512 matches. npm publication uses trusted publishing (OIDC); first versions need an owner's 2FA. |
| Contribution docs | README "Writing a package", "Write your own", "Checking a package", "The market", "Publishing" | Starts from an existing package of the same kind; documents `magpie plugin add ./packages/<name>` in a sandbox HOME (`scripts/try.sh`); duplicate channels need a stated difference in PR, README and registry summary. |
| Security/review docs | No `SECURITY.md`, no `.github/pull_request_template.md` at this revision | Review policy is implicit in the README + maintainer review; the checks are executable but there is no written security process. |

## Adopted in Keel

1. **One listing document read by the product.** Keel uses one
   `plugins/catalog.json`; official entries are generated, community entries are
   curated in the same document. It is embedded so it works offline, like
   Magpie's built-in `market.json`, but there is no network fetch/fallback copy
   to drift.
2. **An explicit support/provenance flag.** `community: true` becomes
   `support: "official"|"community"` + `endorsed: false`, plus separate arrays.
   Keel adds hard rejections: community ids cannot use `keel.*`, and
   `endorsed: true` is invalid.
3. **Executable listing checks in PR CI.** Magpie's `bun test` +
   `scripts/check.mjs` becomes `keel plugin validate`, the Go test suite and
   `keel plugin catalog --check`. Neither side needs a real account or network.
4. **An artifact integrity value.** Magpie's sha512 becomes Keel's package-tree
   SHA-256 for official packages (the same hash install approval binds) and a
   publisher release-archive SHA-256 for community entries.
5. **A package-authoring section with a starting point.** The README's
   "start from the package of the same kind" becomes
   `docs/PLUGIN-AUTHORING.md` + the existing `plugins/templates` scaffold.
6. **An explicit differentiation rule for duplicate channels.** Keel's
   `docs/COMMUNITY-PLUGINS.md` §5 copies the idea (judge by channel, require a
   stated difference in PR/README/summary).

## Rejected (and why)

1. **The npm + `dist` branch publication channels.** Keel plugins are installed
   as local directories by the host with a durable approval; adding an npm/dist
   downloader would create an install path that bypasses the approval and the
   tree hash. Keel records integrity but keeps one installer.
2. **Fetching the registry every few hours.** Keel has no hosted market service
   in this change; a CI-gated, embedded document is deterministic and offline.
   A future hosted market can replace the provider port without changing the
   schema.
3. **The built-in plugin runtime (`internal/pluginrt`).** Keel already has
   `harnessext`/`pluginruntime` with its own lifecycle, permissions and
   generation semantics; copying a second runtime would violate the
   single-runtime rule.
4. **Six plugin kinds / OpenCode provider packages.** Magpie's ecosystem covers
   auth providers, gateway middleware, pages, agents, tools and skills. Keel's
   closed kinds stay `in-process|sidecar|webview`; cataloging another product's
   kinds would be a second contract.
5. **Implicit review/security policy.** The reference has executable checks but
   no written SECURITY/PR policy. Keel writes the policy
   (`docs/COMMUNITY-PLUGINS.md`) because "listed" must not be read as
   "audited/endorsed".

## Real URL list used

- <https://github.com/yetone/magpie>
- <https://github.com/yetone/magpie/blob/main/docs/subsystems/plugin-runtime.md>
- <https://github.com/yetone/magpie/blob/main/docs/subsystems/provider-plugins.md>
- <https://github.com/yetone/magpie/blob/main/internal/plugin/market.go>
- <https://github.com/magpie-community/plugins>
- <https://github.com/magpie-community/plugins/blob/main/registry.json>
- <https://github.com/magpie-community/plugins/blob/main/scripts/check.mjs>
- <https://github.com/magpie-community/plugins/blob/main/scripts/registry.mjs>
- <https://github.com/magpie-community/plugins/blob/main/scripts/dist.mjs>
- <https://github.com/magpie-community/plugins/blob/main/.github/workflows/pr.yml>
- <https://github.com/magpie-community/plugins/blob/main/.github/workflows/publish.yml>
- <https://github.com/magpie-community/plugins/tree/main/packages/calc>
