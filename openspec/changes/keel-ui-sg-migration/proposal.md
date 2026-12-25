# Proposal — Keel UI on nsh-solid-glass: Slice 1 infrastructure

> **State update (2026-12-20, issue #531):** the `sg-v1.2.0` (`30b40c0`) pin below
> is the Slice 1 baseline. The current submodule pin is `sg-v1.5.3` (`7f7ddfb`)
> (later bumps through PR #537 superseded `sg-v1.2.0`); the generic `sg-v1.x`
> contract in the spec delta still applies.

## Why

Issue #485 (Owner 2026-12-18) directs Keel's UI layer to adopt
`jixoai/nsh-solid-glass` instead of maintaining a second component library, and
issue #488 is the first slice. The integration contract is
`nsh-solid-glass/INTEGRATION.md`, shipped at the public tag. Keel currently has
no pinned consumption surface: the old kit in `web/src/ui/kit/**` and any future
Solid Glass primitives would otherwise grow as two independent sources with no
upgrade path.

Slice 1 lands only the infrastructure that makes one source possible: a pinned
git submodule, one import door, a consumer theme file, CI coverage and a smoke
proof. It deliberately does not replace components or the app shell; those are
slices 2–5.

## What Changes

- Vendor `jixoai/nsh-solid-glass` as a git submodule at `third_party/nsh-solid-glass`
  pinned to tag `sg-v1.2.0` (commit `30b40c0`, recorded by the gitlink). It sits at
  `third_party/`, not under `web/`: `nsh test` discovers every `*.test.ts(x)`
  under an app root regardless of tsconfig or `.gitignore`, so a copy under
  `web/` would run the upstream demo tests in Keel's suite and break
  `scripts/web-tests-shards.mjs --check`. It is not under `vendor/` either: Go
  treats any root `vendor/` as a vendored module tree and fails `go vet`/`go
  build` without `modules.txt`. The public `src/sg/**` is still compiled because
  `nsh check` follows the barrel import; the demo pages, shell and preview are
  never imported. `sg-v1.2.0` adds the generic component kit (base primitives + mark composed
  controls) and keeps the v1.1.1 native-sidebar material behavior. The Windows
  `window.transparent: true` requirement applies when a layout is adopted in
  slice 3, not in this slice. Slices 2+ adopt sg's base + generic composites and
  keep only Keel's business composites (composer dock, workspace/settings
  shells, conversation column, etc.).
- Add exactly one barrel, `web/src/ui/solid-glass.ts`, re-exporting
  `third_party/nsh-solid-glass/src/sg/index`. No other file may import
  `third_party/nsh-solid-glass/src/sg/**`.
- Add `scripts/solid-glass-imports.mjs`: it rejects a second importer and a
  barrel that exports anything but the public index, with a negative-control
  self-test. It runs in `scripts/kit-gate.sh` and the CI kit-hygiene step.
- Generate `web/theme.solid-glass.json` from the tag's `theme/solid-glass.json`
  as a verbatim copy of `cssVars` (stock Solid Glass colors, including the stock
  `brand`, `brand-foreground`, `brand-muted`, `link`, `status-*` and `success`
  tokens; `glass-*` unchanged; radii stay 14/11). Add ONLY the non-color
  technical tokens Keel code still reads in `cssVars.theme`: `radius-card`
  (12px), `radius-pill` (999px), `font-sans` and `font-mono`. No Keel color
  override of any kind remains. Point `web/nsh.json` and the independent
  `web/kit/nsh.json` gallery at it. Keep `web/theme.json` as the rollback
  reference.
- Map the old kit's legacy token getters onto the stock tokens they now mean:
  `brand-tint`→`brand-muted`, `danger`→`destructive`,
  `destructive-foreground`→`primary-foreground`, `header-border`→`border`,
  `info`→`link`, `mark`/`mark-foreground`→`brand-muted`/`foreground`,
  `selected`→`accent`, `warning`→`status-interrupted`, and the shell material
  stops to `sidebar`/`popover`. The semantic tints (`dangerTint`, `infoTint`,
  `successTint`, `warningTint`) use the existing `alpha()` color-mix helper over
  `destructive`/`link`/`success`/`status-interrupted` instead of collapsing to
  `muted`. The theme file therefore holds no Keel-only color keys, and
  `nsh check` stays green.
- Regenerate the static brand layer from the stock theme: `scripts/keel-brand.mjs`
  reads `web/theme.solid-glass.json` (stock mint #2eb184 / #54d2a4, stock dark
  brand-foreground) and rewrites `web/assets/brand/*`, `web/assets/tray-star.svg`
  and `web/icon.png`; `keel-mono.svg` stays monochrome. No old Keel hex remains
  in the assets or the packaged build.
- Fetch the submodule in the CI and release checkouts that bundle or type-check
  the web app, so `nsh check`, `nsh test` and `nsh package` compile the vendored
  layer.
- Add `web/src/ui/solid-glass.smoke.test.tsx` + harness: render `Btn`/`Panel`
  through the barrel and assert the stock Solid Glass brand and 14/11 radii are
  live.

## Capabilities

### New Capabilities

- `solid-glass-adoption`: the pinned consumer surface for the upstream Solid
  Glass layer — submodule pin, single barrel, stock theme consumption, import
  gate, CI fetch and smoke proof.

### Modified Capabilities

None. The old kit keeps its component API and rendering paths; only its token
getters now resolve the stock Solid Glass colors (slice 1b).

## Impact

- Repository: `.gitmodules`, `third_party/nsh-solid-glass` gitlink; the root
  `.gitignore` is unchanged (`vendor/` remains the Go vendor directory).
- Web build: `web/nsh.json` theme pointer, `web/theme.solid-glass.json`, and
  `scripts/package-web.sh` publishing that file as the runtime `theme.json`
  (the plugin/MCP bridge's host theme) so both surfaces agree.
- Gates: `scripts/solid-glass-imports.mjs`, `scripts/kit-gate.sh`,
  `.github/workflows/ci.yml`, `.github/workflows/release.yml`.
- Tests: the barrel smoke test and harness.
- Token surfaces: `web/src/ui/kit/tokens.ts` and
  `web/src/open-intelligent/ui/tokens.ts` now read stock Solid Glass tokens for
  the legacy names; `web/src/ui/kit/layout/materials.ts` paints from
  `sidebar`/`popover`.
- No API, schema, database, component or shell change. No old kit file is
  deleted or migrated here.

## Acceptance

`git submodule update --init` reproduces the pin; `cd web && nsh check` is
clean; `node scripts/solid-glass-imports.mjs --self-test` and `--web web` pass
(and the self-test fails its fixture); the smoke test renders through the barrel;
`git diff --check` is clean. Independent review must find no P0/P1 before merge.
