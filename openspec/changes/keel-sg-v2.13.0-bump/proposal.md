# Proposal: keel-sg-v2.13.0-bump

## Why

Upstream `jixoai/nsh-solid-glass` released **`sg-v2.13.0`** (PR #200 release,
tag `sg-v2.13.0` → commit
`379cf1c6b3700feaf0e67f97bdcc862da8176c7c`, annotated tag object
`6562936b78a30e7f54a09f206c00d97670addba9`, published 2026-12-30T21:23:32Z):
an additive minor bump on top of the pinned `sg-v2.12.0` (delta 6 commits /
38 files +1179/−302; no breaking change, no theme/motion/runtime change;
`theme/` and `scripts/lint-solid-glass.mjs` diffs empty; `src/sg/index.ts` diff
empty — no new export; `SG_VERSION` `"2.12.0"` → `"2.13.0"`). It carries two
upstream changes and closes the Owner 2026-12-29 complaint (jixoai/keel#746):

1. **PR #199 (`fix-native-windows-left-rail`, issue #198 / jixoai/keel#746)** —
   the Owner rule: on Windows the first-level navigation MUST be in the left
   sidebar, never a top strip. `NativeShell`'s `mode()` in
   `src/sg/native-shell.tsx` no longer returns `"horizontal"` for
   `platform.os === "windows"`; Windows desktop windows now use the same left
   sidebar modes as macOS — `full` (pinned), `collapsed` (rail hidden, 31 pt
   toolbar toggle) and `drawer` below 760 pt / compact size class; the phone
   layout keeps the bottom bar (`mobile`). `ShellMode` drops `"horizontal"`;
   the `stripButton`/`navStrip` component, the `native-nav-strip` testID and
   the toolbar-toggle `mode() !== "horizontal"` exclusion are removed.
   Windows chrome is unchanged (split two-pane `TitleBar` with the sidebar band
   owning `titleBar().left`, frameless `WindowCaptionControls` at the toolbar's
   right end with the 138 pt reserve, the framed Mica path
   `windowBackdrop="window"` + `chromeWindowsBlur(mica())`).
   **Public TS type narrowing:** `nativeToolbarBrandShown(mode, compactToolbar,
   drawerOpen)` (`src/sg/window.ts`, barrel-exported) drops its `"horizontal"`
   mode member — its first parameter union narrows 5→4 (`"full" | "collapsed" |
   "drawer" | "mobile"`).
2. **PR #195 (`refactor-navpage-back`, issue #194)** — `src/sg/layout.tsx`,
   `native-shell.tsx`, `unified-shell.tsx`: the three shells register their
   `nsh/mobile` `BackHandler.on("press")` listener in an `effect` only while the
   shell may take the press — its own overlay (AppShell/NativeShell drawer,
   UnifiedShell overlay sidebar) is open OR `props.onBack` is provided — so with
   neither no listener exists and nsh's default back (top `NavStack` pop, else
   app exit) and Android's predictive-back preview stay untouched. Page-level
   back interception belongs to the kit `NavPage` (`src/sg/kit/layout.tsx`),
   whose doc comment now states the official contract
   (`https://nsh.dev/docs/navigation/`): `popOnBack` (reactive boolean prop,
   default true), `onBackPress` (reports every back press whether or not the
   route popped), `onDismiss` (after the route is removed), `popOnSwipe` (the
   gesture only); desktop/web draw the app-owned `header` slot with a back
   control calling `state.pop()`, iOS/Android draw the system header back
   button. All props pass through `{...props}` — no API change.

Upstream counts at the tag: 735 tests / 79 files, contract gate 804
self-checks (rule (x) 782→800; rule (ab) 800→804), 140 Preview entries / 280
components / 39 modules, state matrix 61/99/160, ai-parity 114 unchanged,
contrast gate 85 unchanged.

Keel's pinned gitlink was still `sg-v2.12.0` (`fd32d9d7…`), so the Windows
client still rendered the top nav strip (`native-nav-strip`) and no left
sidebar — the Owner complaint jixoai/keel#746 tracks.

## What Changes

- Bump `third_party/nsh-solid-glass` gitlink
  `fd32d9d7fefdae4096f728d504c0e00458bce9db4` (`sg-v2.12.0`) →
  `379cf1c6b3700feaf0e67f97bdcc862da8176c7c` (`sg-v2.13.0`, annotated tag
  object `6562936b78a30e7f54a09f206c00d97670addba9`).
- **No Keel call-site change**: no Keel code consumes the narrowed
  `nativeToolbarBrandShown` / `toolbarControlInset` mode union (grep
  `web/src` + `web/kit` = 0), renders `native-nav-strip` (grep = 0), passes a
  shell `onBack`, or renders a product `NavPage` (only the kit harness and the
  preview specimen). The Windows left sidebar and the NavPage back contract
  arrive purely through the pinned submodule.
- **New Keel Windows navigation test**
  (`web/src/screens/windows-nav.tui.test.tsx`): opens the real product
  `App.tsx` with `platform: "windows"` — at 1280 the left `native-sidebar` is
  mounted at x 0 / width 192 with `native-sidebar-bar`, `native-nav-strip` is
  absent, `native-toolbar` starts at x 192 / width 1088, `native-toolbar-brand`
  is absent (the sidebar owns the brand), the workspace row is present,
  collapse (`收起侧栏`) hides the sidebar and expands the toolbar to 1280, and
  expand restores it; the shell harness at 700 opens the drawer
  (`Open menu` → `native-drawer`) and navigates from it; the 390 Windows
  layout keeps the phone bottom bar (`native-mobile-nav`, no sidebar). Under
  `--target tui` the terminal host forces `platform.os = "macos"` and ignores
  the `platform` option, so the file probes the target and registers its cases
  as an explicit skip there (honest skip, not a vacuous pass); a new
  `web-extras` headless CI step runs the file so the gate has teeth in CI (it
  fails on `sg-v2.12.0`).
- **Smoke test probes** (`web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/ui/solid-glass.navpage-back.harness.tsx`): `SG_VERSION`/`sgVersion`
  `2.13.0`; `nativeToolbarBrandShown` narrowed four-member probes; a new
  `NavPage` back-contract test through the Keel barrel — a two-page
  `NavStack` + `NavPage(popOnBack, onBackPress, onDismiss)` keeps the route
  and reports the blocked press while `popOnBack={false}`, then pops and fires
  `onDismiss` after re-enabling (the upstream `navpage-back.test.tsx`
  contract at the released tag).
- **Pin text**: `NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
  `scripts/kit-disposition.mjs`, kit component comment headers,
  `s3-b0-form-contract.ts`, `openspec/specs/app-shell/spec.md` (current pin
  line), `keel-sg-component-migration` (design header + §9.9.21 + coverage
  status, proposal, tasks X.31, s3-b0-* current-pin text, spec delta),
  `keel-native-header-actions/design.md` (current pin). Historical release
  notes (`docs/releases/*`) and archived changes untouched; the
  `sg-v2.12.0`-origin comments for the additive `layer` prop / `ChartStatCard`
  stay as feature-origin notes.
- **CI + shards**: `.github/workflows/ci.yml` gains a `web-extras` headless
  step for `src/screens/windows-nav.tui.test.tsx`; `scripts/web-tests-shards.json`
  regenerated and now declares the new test file (plus the two tracked
  `src/weights/books/misc*.test.ts` files that were auto-assigned but
  undeclared; 244 → 247 files, a=84, b=84, c=79).
- **Evidence**: `openspec/changes/keel-sg-v2.13.0-bump/evidence/capture.mjs` +
  `evidence/20261231-sg-v2.13.0/{report.json,report.html,screenshots/}` —
  20/20 checks on clean head `0f492d75f`: pin facts (submodule HEAD, tag
  object, SG_VERSION/nsh.json 2.13.0, delta 6 commits / 38 files +1179/−302,
  theme/lint/barrel diffs empty), Keel source audit (no product code consumes
  the narrowed union, renders `native-nav-strip`, passes shell `onBack`, or
  renders a product `NavPage`), packaged `web/preview-app.tsx` NavStack/NavPage
  entries at 1280/390 dark/light (PreviewPanel bay 170..420, zero page errors,
  8 PNGs).

## Known boundaries / residual

- Windows behavior is verified via `platform: "windows"` headless simulation
  only (no real Windows host run, no Windows screenshot); the TUI target
  cannot express a Windows platform (`platform.os` stays `"macos"` there).
- Android predictive-back preview / real-device back is not run in Keel;
  `longbridge/nsh#9242` (nsh 0.12.0 false-return suppression) is upstream; Keel
  stays on nsh 0.11.1 and passes no shell `onBack`.
- No product `NavPage` call site exists in Keel; the back contract is asserted
  through the kit barrel harness only.
- No theme/motion/runtime/version change; no `web/nsh.lock`/`web/kit/nsh.lock`
  change (nsh pin untouched).

## Impact

- Affected specs: `ui-kit` (Windows left-sidebar navigation contract + the
  NavPage back-contract boundary at the pin), `app-shell` (current pin line).
- Affected code: `third_party/nsh-solid-glass` gitlink,
  `web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/ui/solid-glass.navpage-back.harness.tsx` (new),
  `web/src/screens/windows-nav.tui.test.tsx` (new),
  `.github/workflows/ci.yml`, `scripts/web-tests-shards.json`, pin text files
  listed above.
- No backend/API/CLI change; no theme/nsh pin/version bump.
