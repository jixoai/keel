# Proposal: keel-sg-v2.13.1-bump

## Why

Upstream `jixoai/nsh-solid-glass` released **`sg-v2.13.1`** (PR #200 release,
tag `sg-v2.13.1` → commit
`989bed52c954e6d1fd733fc3e087e787440dc866`, annotated tag object
`df0bbca7f7db6ea6b34206a074eea20312699501`, published
2026-12-30T22:48:34Z): a patch on `sg-v2.13.0` (no breaking change, no
`src/sg/**` product change, no theme/motion/runtime change; `theme/` and
`scripts/lint-solid-glass.mjs` diffs empty; `src/sg/index.ts` diff empty — no
new export; `SG_VERSION` `"2.13.0"` → `"2.13.1"`; `src/sg/**` diff is only
`src/sg/version.ts` plus test files). It supersedes `sg-v2.13.0` and is a
superset of `sg-v2.12.0` + `sg-v2.13.0`: cumulative `sg-v2.12.0..sg-v2.13.1`
is 17 commits / 65 files +3296/−558. This bump closes the Owner 2026-12-29
complaint (jixoai/keel#746) and adopts the new consumer test-practice gate:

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
3. **PR #197 (`feat-sg-testing-best-practice`, issue #196; upstream
   longbridge/nsh#9240) — the `sg-v2.13.1` addition** — the repository adopts
   the "one app per test" practice: every `test(...)`/`it(...)` callback calls
   `open(` at most once; matrices declare `for (...) test(...)` cases; no
   `open(` in `beforeAll`/`afterAll`; `beforeEach` may open once. New token
   scanner gate `scripts/check-test-practice.mjs` (+ `--self-test` 31 checks;
   rules `[multi-open]`, `[loop-open]` for `for`/`for await`/`while`/`do`/
   `.forEach`/`.map`/`.reduce`, `[block-open]`, `[hook-open]`; real-path
   invocation guard; missing-root exit 2) with **consumer mode**
   `--root <consumer-root>` mirroring `lint-solid-glass.mjs --root` — it skips
   `node_modules`/`.git`/`.worktrees`/`.nsh`/`dist`/`build`/`target`/`coverage`/
   `.next`/`out` and any pinned sg public-layer copy (a directory holding
   `src/sg/version.ts` at its top level, e.g. `third_party/nsh-solid-glass`).
   Upstream refactored its own suite from base `fd32d9d` 78 files / 731 tests
   to 1001 tests / 79 files (no assertion removed). Docs:
   `research/testing-practice.md` + `INTEGRATION.md` "Testing practice for
   consumer apps".

Upstream counts at the tag: 1001 tests / 79 files, contract gate 804
self-checks, 140 Preview entries / 280 components / 39 modules, state matrix
61/99/160, ai-parity 114 unchanged, contrast gate 85 unchanged.

Keel's pinned gitlink was still `sg-v2.12.0` (`fd32d9d7…`) on main and
`sg-v2.13.0` on the prior bump branch, so the Windows client still rendered the
top nav strip (`native-nav-strip`) and no left sidebar — the Owner complaint
jixoai/keel#746 tracks — and the new consumer test-practice gate was absent.

## What Changes

- Bump `third_party/nsh-solid-glass` gitlink
  `fd32d9d7fefdae4096f728d504c0e00458bce9db4` (`sg-v2.12.0`) →
  `989bed52c954e6d1fd733fc3e087e787440dc866` (`sg-v2.13.1`, annotated tag
  object `df0bbca7f7db6ea6b34206a074eea20312699501`). On top of `sg-v2.13.0`
  (`379cf1c6…`, annotated tag `6562936b…`) this adds the testing-practice gate
  (`scripts/check-test-practice.mjs` + `--root` consumer mode) and the upstream
  suite refactor (1001 tests / 79 files) — patch-only, no `src/sg/**` product
  change.
- **No Keel call-site change**: no Keel code consumes the narrowed
  `nativeToolbarBrandShown` / `toolbarControlInset` / `ShellMode` mode union
  (grep `web/src` + `web/kit` = 0), renders `native-nav-strip` (grep = 0),
  passes a shell `onBack`, or renders a product `NavPage` (only the kit harness
  and the preview specimen). The Windows left sidebar and the NavPage back
  contract arrive purely through the pinned submodule.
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
- **Consumer test-practice gate (sg-v2.13.1)**: `.github/workflows/ci.yml`
  `gates` job gains `node third_party/nsh-solid-glass/scripts/check-test-practice.mjs
  --self-test` and `--root .` right after the existing solid-glass import /
  disposition gates. Locally `--root .` first reported **25 problems in 258
  files** (multi-open and loop-open violations in `app-shell-s2a.tui.test.tsx`,
  `KitGallery.test.tsx`, `ComponentsPreviewShell.test.tsx`,
  `conversation.tui/web.test.tsx`, `settings-ia.tui.test.tsx`,
  `motion.test.tsx`, `alignment.test.tsx`, `board.i18n.test.tsx`,
  `books.tui.test.tsx`, `bots-teams.tui.test.tsx`, `plugin-top-panels.test.tsx`,
  `speech.test.tsx`, `preview/overlay-control.test.ts`,
  `preview/preview-canvas-full.test.tsx`); **all 25 are fixed in this bump**
  by splitting each multi-open test into one `test(...)` per scenario and each
  loop-open into `for (...) test(...)` declared cases (no assertion removed),
  so `--root .` scans clean (258 files, pinned sg copy skipped).
- **Smoke test probes** (`web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/ui/solid-glass.navpage-back.harness.tsx`): `SG_VERSION`/`sgVersion`
  `2.13.1`; `nativeToolbarBrandShown` narrowed four-member probes; a new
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
- **CI + shards**: `.github/workflows/ci.yml` gains the test-practice gate
  steps and keeps the `web-extras` headless `windows-nav.tui.test.tsx` step
  (added in the prior sg-v2.13.0 head); `scripts/web-tests-shards.json`
  regenerated (244 → 247 files; the test-practice edits add/remove no test
  file; a=84, b=84, c=79).
- **Evidence**: `openspec/changes/keel-sg-v2.13.1-bump/evidence/capture.mjs` +
  `evidence/20261231-sg-v2.13.1/` — pin/source/test-practice/contract captures
  (see Tasks 4.4). **26/26 checks, 8 PNGs** on clean head `8e620bcea`, dist built
  fresh at that commit (`build.indexSha256 f49d648f…`). `capture.mjs` requires
  an explicit `--dist` built fresh at `--build-commit` (equal to HEAD, clean
  tree; fails otherwise) and records the build commit + `index.html` sha256 so
  the dist↔source binding is checkable.

## Known boundaries / residual

- Windows behavior is verified via `platform: "windows"` headless simulation
  only (no real Windows host run, no Windows screenshot); the TUI target
  cannot express a Windows platform (`platform.os` stays `"macos"` there).
- The test-practice gate is syntactic within a file (as documented upstream):
  an app opened only through a module-level helper that calls `open(` is
  invisible, template-literal interpolations are not scanned, `.filter(`/
  `.find(` callbacks are not loop ranges, and a module-scope `open(` outside a
  loop is not flagged except via the block/hook rules. **Alias-defined suites
  are a scanner blind spot**: the scanner matches only literal
  `test`/`it`/`test.skip`/`test.only` calls, so a helper such as
  `const pixelTest = … ? test.skip : test` or `const nativeSuite = … ?
  describe : describe.skip` (Keel has ~12 such aliases: `pixelTest` in
  `b2-forms`/`session-index-layout`/`approval-layout`/`approval-answered-layout`/
  `conversation-welcome.layout`, `nativeSuite` in the five `native-*` files and
  `webFallbackSuite` in `native-shell`, `rendererVisibleTest` in
  `open-intelligent-render`) declares tests the scanner does not see. Keel does
  not add multi-open code behind those aliases; `windows-nav.tui.test.tsx` uses
  literal `test(...)`/`test.skip(...)` calls so the gate sees its three cases.
  Upstream issue jixoai/nsh-solid-glass#203 tracks making the scanner follow
  alias bindings (filed 2026-12-31 from this PR).
- Android predictive-back preview / real-device back is not run in Keel;
  `longbridge/nsh#9242` (nsh 0.12.0 false-return suppression) is upstream; Keel
  stays on nsh 0.11.1 and passes no shell `onBack`.
- No product `NavPage` call site exists in Keel; the back contract is asserted
  through the kit barrel harness only.
- No theme/motion/runtime/version change; no `web/nsh.lock`/`web/kit/nsh.lock`
  change (nsh pin untouched).

## Impact

- Affected specs: `ui-kit` (Windows left-sidebar navigation contract, the
  NavPage back-contract boundary at the pin, and the consumer test-practice
  contract), `app-shell` (current pin line).
- Affected code: `third_party/nsh-solid-glass` gitlink,
  `web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/ui/solid-glass.navpage-back.harness.tsx` (new),
  `web/src/screens/windows-nav.tui.test.tsx` (new), test-practice-refactored
  test files (`web/kit/{ComponentsPreviewShell,KitGallery}.test.tsx`,
  `web/kit/preview/{overlay-control.test.ts,preview-canvas-full.test.tsx}`,
  `web/src/screens/{app-shell-s2a.tui.test.tsx,conversation.tui.test.tsx,conversation.web.test.tsx,settings-ia.tui.test.tsx}`,
  `web/src/screens/board/board.i18n.test.tsx`,
  `web/src/screens/books/{books.tui,bots-teams.tui,plugin-top-panels}.test.tsx`,
  `web/src/ui/kit/components/{alignment,motion}.test.tsx`, `web/speech.test.tsx`),
  `.github/workflows/ci.yml`, `scripts/web-tests-shards.json`, pin text files
  listed above.
- No backend/API/CLI change; no theme/nsh pin/version bump.
