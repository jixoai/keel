# Tasks: keel-sg-v2.13.0-bump

## 1. Pin bump

- [x] 1.1 `third_party/nsh-solid-glass` gitlink `fd32d9d7…` (sg-v2.12.0) →
      `379cf1c6b3700feaf0e67f97bdcc862da8176c7c` (sg-v2.13.0, annotated tag
      object `6562936b78a30e7f54a09f206c00d97670addba9`, tagger
      `2026-12-30T21:16:26Z`, release `2026-12-30T21:23:32Z`; assets: macos
      20766801 sha256 `b665bc7c…`, web 20138120 sha256 `2499bc20…`,
      SHA256SUMS 188 sha256 `f84a43d1…`). Delta 6 commits / 38 files
      +1179/−302; `SG_VERSION` `"2.12.0"` → `"2.13.0"`; `src/sg/index.ts` diff
      empty; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; upstream
      counts 735 tests / 79 files, contract gate 804, 140 entries / 280
      components / 39 modules.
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
      registers explicit skips there.
- [x] 2.3 `.github/workflows/ci.yml` `web-extras` headless step runs the
      Windows navigation test so the gate has teeth in CI; negative control:
      `sg-v2.12.0` fails both cases headless (`native-nav-strip` present, no
      sidebar).
- [x] 2.4 Smoke test probes: `SG_VERSION`/`sgVersion` `2.13.0`;
      `nativeToolbarBrandShown` narrowed four-member assertions; new
      `NavPage` back-contract test through the Keel barrel using the new
      `web/src/ui/solid-glass.navpage-back.harness.tsx` (guard blocks back +
      reports press, unguard pops + `onDismiss`).

## 3. Pin text, smoke test, OpenSpec migration docs, evidence

- [x] 3.1 `NOTICE` (`sg-v2.13.0`, commit `379cf1c6…`),
      `design/PRODUCT-DESIGN.md`, `web/README.md`, `scripts/kit-disposition.mjs`
      pinned lists, kit comment current-pin headers,
      `s3-b0-form-contract.ts`, `openspec/specs/app-shell/spec.md`.
- [x] 3.2 `web/src/ui/solid-glass.smoke.test.tsx`: `SG_VERSION`/`sgVersion`
      2.13.0; sg-v2.13.0 comment + `nativeToolbarBrandShown` probes + NavPage
      back-contract test.
- [x] 3.3 `keel-sg-component-migration` design header + §9.9.21 + coverage
      status, proposal, tasks X.31, s3-b0-* current-pin updates, spec delta;
      `keel-native-header-actions/design.md` current pin; historical
      `docs/releases/*` and archived changes untouched.
- [x] 3.4 Evidence: `openspec/changes/keel-sg-v2.13.0-bump/evidence/capture.mjs`
      + `evidence/20261231-sg-v2.13.0/{report.json,report.html,screenshots/}`
      (20/20 checks, 8 PNGs: pin facts — submodule HEAD, tag object,
      SG_VERSION/nsh.json, delta 6/38/+1179−302, theme/lint/barrel diffs empty);
      Keel source audit — no product code consumes the narrowed union, renders
      `native-nav-strip`, passes shell `onBack`, or renders a product
      `NavPage`; packaged `web/preview-app.tsx` NavStack/NavPage entries at
      1280/390 dark/light load the pinned specimen with the bay bounded
      170..420 and zero page errors. Captured on clean head `0f492d75f`
      (`sourceDirty: []`).
- [x] 3.5 `scripts/web-tests-shards.json` regenerated (+ `windows-nav.tui.test.tsx`
      and two tracked auto-assigned `src/weights/books/misc*.test.ts` files;
      244 → 247 files).

## 4. Gates

- [x] 4.1 `cd web && nsh check` clean.
- [x] 4.2 `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` (4 tests
      pass; negative control: pre-bump 2.12.0 assertion fails on 2.13.0).
- [x] 4.3 Targeted tests: `src/screens/windows-nav.tui.test.tsx` headless 2/2
      (TUI 2 skipped honestly); `src/screens/app-shell-s2a.tui.test.tsx` 12/12;
      kit/preview tests + lint gates recorded in PR body.
- [x] 4.4 Remaining gates (see PR body): `kit-size-lint`, `kit-icon-lint`,
      `kit-imports`, `solid-glass-imports`, `sg-no-style-override`,
      `ui-doctrine-lint`, `ui-composition-lint`, `ui-alignment`,
      `table-columns`, `i18n-lint`, `gen-weight-registry --check`,
      `gen-weight-renderers --check`, `pages-coverage --check`,
      `web/kit/gen-registry.mjs --check`, `kit-disposition` (+ self-test),
      `site/scripts/check-citations.mjs`, `web-tests-shards --check`,
      `git diff --check`, `openspec validate keel-sg-v2.13.0-bump --strict`.

## 5. Not covered / follow-ups

- Real Windows host run / screenshot (headless `platform: "windows"` only).
- Android predictive-back preview / real-device back; `longbridge/nsh#9242`
  upstream, Keel stays on nsh 0.11.1.
- No Keel product `NavPage` call site (kit barrel harness covers the contract);
  no shell `onBack` passed.
