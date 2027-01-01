# Tasks: chore-sg-v2.14.1-bump

## 1. Pin bump

- [x] 1.1 `third_party/nsh-solid-glass` gitlink
      `b28e1663d7bff7edcadee96025259c80652b3b0a` (sg-v2.14.0) →
      `443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9` (sg-v2.14.1, annotated tag
      object `6edba2a987262cc8e00b7a73670aeae487c13e8d`; GitHub release
      published 2027-01-01T11:23:03Z; assets macos 21882829 sha256
      `497dd107…`, web 20167002 sha256 `15d621c9…`, SHA256SUMS 188 sha256
      `c9ceeeec…`). Delta: `sg-v2.14.0..sg-v2.14.1` 12 commits / 54 files
      +1859/−419; `SG_VERSION` `"2.14.0"` → `"2.14.1"`; `src/sg/index.ts` adds
      `previewVariantState`; theme/ and `scripts/lint-solid-glass.mjs` diffs
      empty.
- [x] 1.2 `web/nsh.lock` / `web/kit/nsh.lock` restored unchanged after local
      0.11.1 checks; nsh pin untouched (`nsh-extra ^0.11.0`).

## 2. Keel wiring (sg#214 / sg#215)

- [x] 2.1 Brand: product NativeShell keeps `brandMode="logo"`
      (`web/App.tsx` `ProductShell`, `web/src/screens/board/harness.tsx`);
      comments updated — under sg-v2.14.1 the brand draws in the main toolbar
      row on every mode and the sidebar `TitleBar` pane keeps only the collapse
      toggle + `sidebarHeader` slot. No new prop.
- [x] 2.2 #215: `web/kit/ComponentsPreview.tsx` passes `syncStateToVariant` to
      the public `PreviewPanel`; `web/kit/preview/weight-catalog.tsx` keeps
      `resolveWeightSelection` as the fallback for unmapped/undeclared states
      and pins without the sync, comments updated.
- [x] 2.3 Grep audit: no Keel source renders `native-sidebar-brand` /
      `native-toolbar-brand` selectors except tests; no Keel call-site change is
      needed for the capsule pill radius (sg applies it to every `Btn`/`Button`/
      `IconButton` inside `toolbarActions`/`toolbarLeading`; Keel's
      `AppGlobalActions` `IconButton` selected state follows the pill).

## 3. Tests

- [x] 3.1 `web/src/ui/solid-glass.smoke.test.tsx`: `SG_VERSION`/`sgVersion`
      `2.14.1`; `nativeToolbarBrandShown` true for every mode; pure
      `previewVariantState` assertions (`loading`, unknown string, non-string,
      missing props, undefined); sg-v2.14.1 notes.
- [x] 3.2 `web/src/screens/header-layout.test.tsx`: 1280/768
      `native-toolbar >> native-toolbar-brand` true, sidebar pane/body brand
      false, `native-sidebar-header >> native-brand-mark` false, no `Keel` name
      text; 390 toolbar brand mark only.
- [x] 3.3 `web/src/screens/windows-nav.tui.test.tsx`: full mode toolbar brand
      (not sidebar pane); Windows sidebar band toggle x − bar.x = 8 (no macOS
      inset); collapse/drawer/phone assertions kept + no sidebar pane brand.
- [x] 3.4 `web/kit/WeightPreview.test.tsx`: Variant picks now sync the State
      tab (`loading → loading · loading`, `offline → disabled · disabled`,
      `submitting → loading · loading`, `failed → error · error`); State-pick
      priority, entry-switch reset and URL deep link unchanged; `weight-catalog`
      pure tests unchanged.

## 4. Pin text and OpenSpec docs

- [x] 4.1 `NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
      `scripts/kit-disposition.mjs`, kit comment pin wording,
      `web/src/ui/kit/test/s3-b0-form-contract.ts`,
      `openspec/specs/app-shell/spec.md` (1 line).
- [x] 4.2 `keel-sg-component-migration` design header + current coverage status
      + §9.9.23, proposal, tasks X.33, s3-b0-* current-pin text, spec delta;
      `keel-native-header-actions/design.md` current pin;
      `keel-preview-738-residual` proposal/tasks note (#215 upstream in
      sg-v2.14.1, Keel now uses `syncStateToVariant`).
- [x] 4.3 New change `chore-sg-v2.14.1-bump` (proposal + tasks + ui-kit spec
      delta), `openspec validate --strict` clean.

## 5. Gates

- [x] 5.1 `cd web && nsh check` clean; baseline pin-only reds recorded (smoke
      `sgVersion=2.14.0`/`SG_VERSION` 2.14.0; `header-layout` 1280/768 sidebar
      brand assertions; `windows-nav` 1280 sidebar brand assertion; smoke
      `nativeToolbarBrandShown("full")` false).
- [x] 5.2 Targeted tests after edits: smoke 4/4, `header-layout` 4/4,
      `windows-nav` 3/3 headless (+ honest TUI skips), `app-shell-s2a` 20/20
      TUI, `WeightPreview` 10/10, `weight-catalog` 6/6,
      `ComponentsPreviewShell` 22/22, `preview-canvas-overlay-keys` 2+1 skipped,
      `preview-canvas-full` 1/1.
- [x] 5.3 Gates: `check-test-practice.mjs --root .` clean,
      `kit-disposition.mjs --web web` clean, `solid-glass-imports.mjs --web web`
      clean, `theme-stock-equivalence.test.mjs` PASS,
      `sg-no-style-override.mjs --web web` clean, `gen-weight-registry --check`,
      `gen-weight-renderers --check`, `site/scripts/check-citations.mjs`,
      `i18n-lint.mjs --web web`, `web-tests-shards.mjs --check`,
      `git diff --check`.
- [ ] 5.4 Real Windows/macOS host smoke + visual recapture — NOT-RUN in this
      bump (headless Windows/macOS-sim only; Windows `titleBar().left` is a
      runtime contract); upstream README screenshot recapture pending;
      `#760` header evidence remains stale pending recapture on the pinned sg.
