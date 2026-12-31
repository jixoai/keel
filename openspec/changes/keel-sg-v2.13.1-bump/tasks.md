# Tasks: keel-sg-v2.13.1-bump

## 1. Pin bump

- [x] 1.1 `third_party/nsh-solid-glass` gitlink `fd32d9d7…` (sg-v2.12.0) →
      `989bed52c954e6d1fd733fc3e087e787440dc866` (sg-v2.13.1, annotated tag
      object `df0bbca7f7db6ea6b34206a074eea20312699501`, tagger
      `2026-12-30T22:47:28Z`, release `2026-12-30T22:48:34Z`; assets: macos
      20754139 sha256 `1b3d166a…`, web 20152074 sha256 `7388a31d…`,
      SHA256SUMS 188 sha256 `4458720e…`). Patch on `sg-v2.13.0`
      (`379cf1c6…`, annotated tag `6562936b…`): adds PR #197
      `feat-sg-testing-best-practice` (`scripts/check-test-practice.mjs` +
      `--self-test` 31 checks + `--root` consumer mode; suite refactor to 1001
      tests / 79 files); patch-only, no `src/sg/**` product change (only
      `src/sg/version.ts` + test files), theme/lint/barrel diffs empty;
      cumulative `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files +3296/−558;
      `SG_VERSION` `"2.12.0"` → `"2.13.1"`; upstream counts 1001 tests / 79
      files, contract gate 804, 140 entries / 280 components / 39 modules.
- [x] 1.2 `web/nsh.lock` / `web/kit/nsh.lock` restored unchanged; nsh pin
      untouched (0.11.x).

## 2. Keel #746 wiring (Windows left sidebar + NavPage back contract)

- [x] 2.1 Grep audit: no Keel code consumes `nativeToolbarBrandShown` /
      `toolbarControlInset` / `ShellMode` (0 hits `web/src` + `web/kit`), no
      `native-nav-strip` (0 hits), no shell `onBack`, no product `NavPage` —
      so the sg bump needs no Keel call-site change.
- [x] 2.2 New Keel Windows navigation test
      `web/src/screens/windows-nav.tui.test.tsx`: product `App.tsx` with
      `platform: "windows"` at 1280 (sidebar x 0/192, `native-sidebar-bar`,
      no `native-nav-strip`, toolbar x 192/1088, no `native-toolbar-brand`,
      active workspace row, collapse/expand) and the shell harness at 700
      (drawer `Open menu` → `native-drawer`, navigate closes it) + phone 390
      bottom bar. Under `--target tui`/`web` the platform option is ignored
      (`platform.os` is `"macos"`/`"web"`), so the file probes the target and
      registers explicit skips there; a headless `web-extras` CI step runs it
      (negative control: `sg-v2.12.0` fails both cases headless).
- [x] 2.3 Smoke test probes: `SG_VERSION`/`sgVersion` `2.13.1`;
      `nativeToolbarBrandShown` narrowed four-member assertions; new
      `NavPage` back-contract test through the Keel barrel using the new
      `web/src/ui/solid-glass.navpage-back.harness.tsx` (guard blocks back +
      reports press, unguard pops + `onDismiss`).

## 3. sg-v2.13.1 consumer test-practice gate (one app per test)

- [x] 3.1 `scripts/check-test-practice.mjs` present in pinned sg-v2.13.1
      (absent in sg-v2.13.0); `--self-test` 31 checks pass; `--self-test`
      ignores `--root` (repo-wide fixture run); `--root <root>` walks the
      consumer tree and skips pinned sg copies.
- [x] 3.2 First `--root .` on the rebased tree reported **25 problems in 258
      files**: `ComponentsPreviewShell.test.tsx` (4 loop + 1 multi),
      `KitGallery.test.tsx` (3 loop + 1 multi), `overlay-control.test.ts`
      (1 loop), `preview-canvas-full.test.tsx` (1 loop in retry helper),
      `speech.test.tsx` (1 multi), `app-shell-s2a.tui.test.tsx` (2 loop + 1
      multi), `conversation.tui.test.tsx` (1 loop), `conversation.web.test.tsx`
      (1 loop), `settings-ia.tui.test.tsx` (1 loop), `alignment.test.tsx`
      (1 loop), `board.i18n.test.tsx` (1 multi), `books.tui.test.tsx` (1 multi),
      `bots-teams.tui.test.tsx` (1 multi), `plugin-top-panels.test.tsx`
      (1 multi), `motion.test.tsx` (2 multi).
- [x] 3.3 All 25 fixed: multi-open tests split into one `test(...)` per
      scenario; loop-open and loop-declared matrices converted to top-level
      `for (...) test(...)` cases (one `open(` per callback; no assertion
      removed); `preview-canvas-full` retry helper made recursive (one `open(`
      expression); `continue` → `return` inside converted callbacks;
      `settings-ia`/`books` split tests re-apply their `setLocale`.
- [x] 3.4 `node third_party/nsh-solid-glass/scripts/check-test-practice.mjs
      --root .` clean — 258 test files, 1 sg public-layer copy skipped
      (`third_party/nsh-solid-glass`).
- [x] 3.5 `.github/workflows/ci.yml` `gates` job: `--self-test` and
      `--root .` steps added beside the existing solid-glass import /
      disposition / no-style-override gates (`gates` checks out submodules).

## 4. Pin text, smoke test, OpenSpec migration docs, evidence

- [x] 4.1 `NOTICE` (`sg-v2.13.1`, commit `989bed52…`),
      `design/PRODUCT-DESIGN.md`, `web/README.md`, `scripts/kit-disposition.mjs`
      pinned lists, kit comment current-pin headers,
      `s3-b0-form-contract.ts`, `openspec/specs/app-shell/spec.md`.
- [x] 4.2 `web/src/ui/solid-glass.smoke.test.tsx`: `SG_VERSION`/`sgVersion`
      2.13.1; sg-v2.13.1 comment + `nativeToolbarBrandShown` probes + NavPage
      back-contract test.
- [x] 4.3 `keel-sg-component-migration` design header + §9.9.21 + coverage
      status, proposal, tasks X.31, s3-b0-* current-pin updates, spec delta;
      `keel-native-header-actions/design.md` current pin; historical
      `docs/releases/*` and archived changes untouched. Reviewer P2/P3 fixes:
      the Windows test file name (`windows-nav.tui.test.tsx`, opens
      `chat-view.harness` with `shell:true`, label `Open menu`), "TUI test"
      wording → headless `web-extras` test, upstream "latest release" vs HEAD
      wording, evidence check wording softened (does not overclaim).
- [x] 4.4 Evidence: `openspec/changes/keel-sg-v2.13.1-bump/evidence/capture.mjs`
      + `evidence/20261231-sg-v2.13.1/{report.json,report.html,screenshots/}` —
      **26/26 checks, 0 page errors, 8 PNGs**, captured on clean head
      `8e620bcea` (`sourceDirty: []`), dist built fresh at that commit
      (`--dist /tmp/keel-preview-v213-fresh/Keel --build-commit 8e620bcea`),
      `build.indexSha256 f49d648f…` (the previous run's `d624d7e2…` was the
      pre-rebase build — fixed), including the two dist↔source provenance
      checks: pin facts (HEAD `989bed52…`, tag
      `df0bbca7…`, SG_VERSION/nsh.json 2.13.1, cumulative delta 17/65/+3296−558,
      patch src/sg product diff only `version.ts`, theme/lint/barrel diffs empty,
      `check-test-practice.mjs` present); Keel source audit (no product code
      consumes the narrowed union, renders `native-nav-strip`, passes shell
      `onBack`, or renders a product `NavPage`); test-practice gate
      (`--self-test` 31 checks, `--root .` clean — 258 files, 1 sg copy skipped);
      packaged `web/preview-app.tsx` NavStack/NavPage entries at 1280/390
      dark/light (PreviewPanel + bounded bay 170..420, no missing renderer).
      The 8 preview checks are chrome/bay checks only — the specimen body text
      is not asserted (packaged-web text layout is a pre-existing upstream
      observation, not this bump's claim).
- [x] 4.5 `scripts/web-tests-shards.json` regenerated (+ `windows-nav.tui.test.tsx`
      and two tracked auto-assigned `src/weights/books/misc*.test.ts` files;
      244 → 247 files; the test-practice edits add/remove no test file).

## 5. Gates

- [x] 5.1 `cd web && nsh check` clean; `cd web/kit && nsh check` clean.
- [x] 5.2 `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` (4 tests
      pass; negative control: pre-bump 2.12.0 assertion fails on 2.13.0/2.13.1).
- [x] 5.3 Targeted tests: `src/screens/windows-nav.tui.test.tsx` headless 3/3
      (TUI 3 skipped honestly, literal `test.skip` calls; one `open(` per test
      callback); `src/screens/app-shell-s2a.tui.test.tsx` 20/20;
      kit tests 57/57; edited web tests; lint gates recorded in PR body.
- [x] 5.4 Remaining gates (see PR body): `kit-size-lint`, `kit-icon-lint`,
      `kit-imports`, `solid-glass-imports`, `sg-no-style-override`,
      `ui-doctrine-lint`, `ui-composition-lint`, `ui-alignment`,
      `table-columns`, `i18n-lint`, `gen-weight-registry --check`,
      `gen-weight-renderers --check`, `pages-coverage --check`,
      `web/kit/gen-registry.mjs --check`, `kit-disposition` (+ self-test),
      `site/scripts/check-citations.mjs`, `web-tests-shards --check`,
      `check-test-practice --self-test` + `--root .`, `git diff --check`,
      `openspec validate keel-sg-v2.13.1-bump --strict`.

## 5b. Review round (NO-MERGE at e3661b968) fixes

- [x] 5b.1 **P2 dist↔source provenance**: re-packaged `preview-app.tsx` at the
      clean code commit and re-ran capture against that fresh dist;
      `capture.mjs` now REQUIRES `--dist` + `--build-commit`, fails on a
      non-HEAD build commit or a dirty tree, and records the build commit +
      `index.html` sha256 (the previous report recorded `d624d7e2…`, a dist
      built at the pre-rebase head `0f492d75f`).
- [x] 5b.2 **P2 one-app-per-test in windows-nav**: split the double-`open`
      double case into three literal `test(...)` cases (1280 sidebar,
      700 drawer, 390 bottom bar), each one `open(`; the honest skip branch uses
      literal `test.skip(...)` calls (no alias suite). `--root .` still clean.
- [x] 5b.3 **P3 doc fixes**: ci.yml comment `sg-v2.13.0` → `sg-v2.13.1`;
      proposal evidence pointer → Tasks 4.4; report paths scrubbed to `<repo>`;
      upstream main/HEAD wording corrected; kit suite count 160/160 in the body.
- [x] 5b.4 Alias-defined suite note: Keel has ~12 alias suites (`pixelTest`
      ×5, `nativeSuite` ×6, `webFallbackSuite`, `rendererVisibleTest`) that the
      upstream scanner does not recognize; documented in the proposal/PR body as
      an upstream boundary — upstream issue jixoai/nsh-solid-glass#203 filed
      for alias-binding recognition (2026-12-31).

## 6. Not covered / follow-ups

- Real Windows host run / screenshot (headless `platform: "windows"` only).
- Android predictive-back preview / real-device back; `longbridge/nsh#9242`
  upstream, Keel stays on nsh 0.11.1.
- No Keel product `NavPage` call site (kit barrel harness covers the contract);
  no shell `onBack` passed.
- Test-practice gate boundaries (syntactic within a file; module-level helper
  `open(` invisible; template interpolation not scanned; `.filter`/`.find`
  not loops) are documented upstream and not re-implemented in Keel.
