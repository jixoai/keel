# Tasks — keel-ui-sg-migration (slice 1)

Issue #488 under #485. Slice 1 is infrastructure only: submodule, barrel, theme,
import gate, CI fetch and smoke. Slices 2–5 (component migration, shell,
old-kit deletion) are tracked on #485 and are NOT part of this change.

> **State update (2026-12-20, issue #531):** §1 records the Slice 1 baseline pin
> `sg-v1.2.0` (`30b40c0`). The current submodule pin is `sg-v1.5.3` (`7f7ddfb`,
> PR #537); those baseline lines are history, not the live pin.

## 1. Pin and vendoring

- [x] 1.1 Added `third_party/nsh-solid-glass` as a git submodule at
  `https://github.com/jixoai/nsh-solid-glass.git`, checked out public tag
  `sg-v1.2.0` (commit `30b40c0b288a7a722705fcdc6e00dc097309d5dd`, superseding
  `sg-v1.1.1`), committed `.gitmodules` and the gitlink. Upstream PR
  jixoai/nsh-solid-glass#31 (issues #17/#22/#30) adds the public
  `AppShell`/`NativeShell` layout entry, the native sidebar material fix and the
  generic component kit.
- [x] 1.2 `git submodule status` reports `30b40c0… third_party/nsh-solid-glass
  (sg-v1.2.0)`; a fresh `git submodule update --init` checks out that commit.
- [x] 1.3 No `.gitignore` exception: `third_party/` is tracked normally. The
  location is deliberately not a root `vendor/`: any root vendor/ flips Go into
  vendor mode and `go vet ./...` fails with a missing `vendor/modules.txt`.
- [x] 1.4 Place the submodule at `third_party/nsh-solid-glass`, not under
  `web/`: `nsh test` discovers every `*.test.ts(x)` under an app root regardless
  of tsconfig or `.gitignore`, so `web/vendor` would run upstream demo tests in
  Keel's suite and make `scripts/web-tests-shards.mjs --check` report untracked
  files. `nsh check` still compiles `src/sg/**` by following the barrel import.

## 2. One barrel

- [x] 2.1 Add `web/src/ui/solid-glass.ts` exporting only
  `../../../third_party/nsh-solid-glass/src/sg/index`.
- [x] 2.2 Add `scripts/solid-glass-imports.mjs`: reject every direct
  `third_party/nsh-solid-glass/src/sg/**` importer outside the barrel and a barrel
  that exports any other path; include a negative-control `--self-test`.
- [x] 2.3 Wire the gate into `scripts/kit-gate.sh` (self-test + web scan) and the
  CI `kit hygiene lint` step.

## 3. Theme

- [x] 3.1 Generate `web/theme.solid-glass.json` from the pinned tag's
  `theme/solid-glass.json`: copy every `cssVars` value verbatim (stock
  `brand`, `brand-foreground`, `brand-muted`, `link`, `status-*`/`success`
  included). Do not change `glass-*`; keep radii 14/11. The v1.1.1 tag leaves
  the theme and `src/sg/index.ts` unchanged from v1.1.0; only INTEGRATION.md and
  the native shell/material implementation changed.
- [x] 3.2 No Keel color keys and no legacy color tokens are carried. The old
  kit's legacy getters now read the stock token they mean
  (`brand-tint`→`brand-muted`, `danger`→`destructive`,
  `destructive-foreground`→`primary-foreground`, `header-border`→`border`,
  `info`→`link`, `mark`→`brand-muted`, `mark-foreground`→`foreground`,
  `selected`→`accent`, `warning`→`status-interrupted`), and the shell material
  paints from `sidebar`/`popover`. The semantic tints use `alpha()` color-mix
  over `destructive`/`link`/`success`/`status-interrupted` instead of `muted`.
  The theme file keeps only the non-color technical tokens `radius-card`,
  `radius-pill`, `font-sans` and `font-mono`.
- [x] 3.3 Point `web/nsh.json` and the independent `web/kit/nsh.json` gallery at
  `theme.solid-glass.json`; keep `web/theme.json` as rollback. The kit gallery's
  `nsh check` (61 tests) is green on the new theme because the old kit's getters
  map onto stock tokens. The four preview canvas apps
  (`web/kit/preview/canvas/{apple,shell,world,chrome,presentation}`) stay on
  `../theme.json` until their own slice; they are isolated harnesses, not the
  product shell.

- [x] 3.4 Update `scripts/package-web.sh` to publish
  `web/theme.solid-glass.json` as `Keel/theme.json`, the document
  `loadHostTheme` hands to plugin/MCP UIs; the destination name stays
  `theme.json` so the Go bridge contract is unchanged. Verify the packaged
  document carries the stock Solid Glass brand and 14px radius, with no Keel
  brand override.

- [x] 3.5 Slice 1b: 使用 sg 开箱即用主题（Owner 2026-12-19）. Replaced the
  Keel brand overrides with the upstream `theme/solid-glass.json` verbatim
  (stock brand `oklch(0.68 0.13 165)` light / `oklch(0.78 0.13 166)` dark,
  nsh-normalized to `#2eb184` / `#54d2a4`), deleting every Keel color override
  and every Keel-only color key. Only `radius-card`, `radius-pill`, `font-sans`
  and `font-mono` remain in `cssVars.theme`. The smoke test now asserts the
  stock brand, and the old-kit token getters were remapped to stock tokens so
  `nsh check` and the kit suites stay green.

- [x] 3.6 Vision review P1/P2 (2026-12-19). Regenerated every brand SVG, PNG,
  `web/assets/tray-star.svg` and `web/icon.png` from the stock mint through
  `scripts/keel-brand.mjs` (which now reads `web/theme.solid-glass.json`);
  removed the old hex from the generator. Pointed every preview canvas,
  `web/evidence-nav/nsh.json` and the brand manifest at
  `theme.solid-glass.json`; `theme.json` remains rollback-only. Restored the
  semantic alert/status tints with the existing `alpha()` color-mix helper over
  stock tokens. Evidence re-recorded with static-asset text and pixel assertions.

## 4. CI and smoke

- [x] 4.1 `submodules: true` on the CI checkouts that run NSH (`gates`,
  `web-tests`, `web-extras`, `kit`) and on the release jobs that package the
  web/native client (`web-client`, `native-macos`, `native-windows`).
- [x] 4.2 Add `web/src/ui/solid-glass.smoke.test.tsx` + harness: render
  `Btn`/`Panel` through the barrel, assert the label, stock Solid Glass brand and
  14/11 radii.
- [x] 4.3 `sg-v1.2.0` exports `AppShell`, `NativeShell`, `groupItems`, the layout
  types and the generic kit (`Button`, `Badge`, …) from `src/sg/index`. The
  smoke imports `AppShell`/`NativeShell` and the new `Button`/`Badge` composites
  through the barrel and asserts they are functions; it does not render or
  replace either shell (slice 3) and does not migrate components (slice 2).
- [x] 4.4 Ran and recorded the gates below; exact commands/results are in the
  PR body.

## 2+ scope (recorded for #485)

Slice 2+ replaces the old kit with sg's base primitives and generic composites;
Keel keeps only business composites (composer dock, workspace/settings shells,
conversation column, DataTable/editor wrappers). Slice 1 only vendors and proves
the import surface.

## 5. Delivery

- [x] 5.1 Commit with `🤖jixoai/keel@dune105⌨️`, open PR #490 referencing #488
  and #485, and do not merge before independent review returns P0/P1 = 0.
  At PR #490 time CI was blocked at submodule checkout because the upstream
  repo was private; the PR body records the two access remediations.

## Verification record (2026-12-18, worktree `keel-488-sg-slice1`)

- `cd web && nsh check` — exit 0 on the `sg-v1.2.0` pin.
- `cd web && nsh test src/ui/solid-glass.smoke.test.tsx` — 1 passed, 0 failed.
- `cd web && nsh test --target tui src/ui/solid-glass.smoke.test.tsx` — 1 passed, 0 failed.
- `cd web/kit && nsh check` — exit 0; `nsh test` — 61 passed, 0 failed.
- `cd web/kit/preview/canvas/apple && nsh check` — exit 0.
- `node scripts/solid-glass-imports.mjs --self-test` — PASS; `--web web` — clean.
  An injected direct import exits 1 with `web/src/ui/_gate-probe.ts:1`.
- `node scripts/kit-imports.mjs --web web` and the size/icon/alignment/table/
  preview-boundary/registry gates — clean.
- `node scripts/web-tests-shards.mjs --check` — 183 files (a=60, b=62, c=61),
  union matches `git ls-files` and the tree.
- Full `cd web && nsh test --target tui` (same theme, before the v1.1.0+ layout
  and component-kit implementation; those tags change only `src/sg/**` and
  INTEGRATION.md) — 1407 tests:
  1397 passed, 0 failed, 10 skipped (28m14s).
- `./scripts/package-web.sh <tmp>` — exit 0; the 2026-12-18 build published the
  then-current Keel-branded theme, superseded by slice 1b.
- Theme audit against the tag base — 0 `glass-*` changes, 0 missing base keys.
- `cd web && nsh test --target web src/screens/board/board.web.test.tsx` —
  14 passed, 0 failed; the 390 underline color now derives from
  `token("foreground")`, and the old hardcoded palette was removed.
- `cd web && nsh test src/screens/conversation.mounts.test.tsx` — 1 passed.
- `go vet ./...` and `go build ./...` — exit 0 (the submodule is at
  `third_party/`, so Go does not flip into vendor mode).
- `pnpm exec openspec validate keel-ui-sg-migration --strict` — valid;
  `git diff --check` — clean.

## Verification record (2026-12-19, worktree `keel-stock-theme`)

- Stock theme audit — every `cssVars.light`/`cssVars.dark` key and value equals
  the pinned tag's `theme/solid-glass.json`; the only extra keys are
  `radius-card`, `radius-pill`, `font-sans` and `font-mono` in `cssVars.theme`.
  No Keel brand or legacy color key remains.
- `cd web && nsh check` — exit 0.
- `cd web && nsh test src/ui/solid-glass.smoke.test.tsx` — 1 passed, 0 failed;
  stock brand normalizes to `#2eb184` (light) / `#54d2a4` (dark).
- `cd web && nsh test src/ui/kit/layout/materials.test.ts` — 13 passed,
  0 failed.
- `node scripts/solid-glass-imports.mjs --self-test` — PASS; `--web web` —
  clean.
- `pnpm exec openspec validate keel-ui-sg-migration --strict` — valid.
- Evidence: `openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-stock-theme/`.

## Verification record (2026-12-19, P1/P2 after vision review)

- Brand assets: `node scripts/keel-brand.mjs --self-test` and `--check` pass;
  the generator reads `web/theme.solid-glass.json`, so SVG/PNG/tray/icon are
  stock mint (`#2eb184` light / `#54d2a4` dark) and the app tile uses
  `#54d2a4` with the stock dark foreground `#071a13`. `keel-mono.svg` stays
  `#000000`.
- `node --test scripts/theme-stock-equivalence.test.mjs` — 1 passed; light
  (83 keys) and dark (82 keys) are token-identical to the pinned tag, and the
  only extra `cssVars.theme` keys are `radius-card`, `radius-pill`,
  `font-sans`, `font-mono`.
- `cd web && nsh test src/ui/solid-glass.smoke.test.tsx` — 1 passed; both
  schemes are asserted (`#2eb184` light, `#54d2a4` dark), so a single-scheme
  regression cannot pass.
- `cd web && nsh check` — exit 0; `web/kit` `nsh check` — exit 0.
- `cd web && nsh test src/ui/kit/layout/materials.test.ts` — 13 passed.
- `./scripts/package-web.sh <tmp>` — published `Keel/theme.json` is
  byte-identical to `web/theme.solid-glass.json`.
- Runtime theme refs: every preview canvas, `web/evidence-nav/nsh.json` and
  `web/assets/brand/manifest.json` point at `theme.solid-glass.json`;
  `theme.json` is rollback-only.
- Evidence re-recorded: 64 matrix captures + 2 tone swatches; 324 assertions,
  0 failed, UNCOVERED=0, `sourceDirtyAtCapture=[]`. Whole-build-root scan: 0 old
  hex in `web/assets` and the after build; the before build still has 6 hits.
  Logo pixel samples: 16 source/build samples equal stock mint; after build
  icons have 0 old-hex pixels, before build icons have 267,462.
- Tone swatches cover danger/info/success/warning in light/dark with distinct
  12% `alpha()` faces (not `muted`).
- CI/local wiring: the `gates` job checks out the pinned submodule
  (`fetch-depth: 0` + `submodules: true`) and runs
  `node scripts/theme-stock-equivalence.test.mjs`; `scripts/kit-gate.sh` has
  the same deterministic step, so the test is not dead.

## 6. Issue #506 — the page language follows the copy

Follow-up found by the stock-theme evidence matrix: Chinese copy was captured
with `document.documentElement.lang=en`. The requirement lives in
`specs/interface-language/spec.md`.

- [x] 6.1 Mount `nsh/web`'s `<Head lang>` in `web/App.tsx` with the language the
  interface shows; the web runtime owns `<html lang>` and rewrites it from the
  mounted head. Keep a guarded `documentElement.lang` write for hosts outside
  the NSH page runtime; TUI/native stay no-ops.
- [x] 6.2 Resolve the tag the way `t` does: an explicit `zh-CN`/`en`
  preference, or the first system language with a bundled table. Only a
  matched `zh-CN` table reports `zh-CN`; `zh-TW`, `zh-Hant`, `zh` and `zh-Hans`
  fall back to English copy and report `en`.
- [x] 6.3 Tests cover the fallback cases and the first-language rule
  (`zh-Hant`+`en-US`, `de-DE`+`zh-CN`, `zh-TW` alone) on headless, TUI and web
  targets; the pre-fix write removal and the missing `Head lang` both fail.
- [x] 6.4 Evidence `evidence/2026-12-19-document-lang/` records
  `en`/`zh-CN`/`zh-TW` against the packaged build (en and zh-TW copy stay
  English, zh-CN copy is Chinese), with a pre-fix control. The stock-theme
  capture's lang assertion is phase-aware (before expects `en`, after `zh-CN`).
- [x] 6.5 `cd web && nsh check`; `nsh test src/ui/locale.test.ts`; the same on
  `--target tui` and `--target web`; `nsh test --target tui App.tui.test.tsx`;
  `git diff --check` — green.
