# Tasks: chore-sg-v2.14.0-bump

## 1. Pin bump

- [x] 1.1 `third_party/nsh-solid-glass` gitlink
      `989bed52c954e6d1fd733fc3e087e787440dc866` (sg-v2.13.1) →
      `b28e1663d7bff7edcadee96025259c80652b3b0a` (sg-v2.14.0, annotated tag
      object `04fd313025e90ffc7631ab1e7cc8eb865ad93631`; GitHub release
      published 2026-12-31T15:17:53Z; assets macos 21880201 sha256 `138e3771…`,
      web 20165982 sha256 `111864b7…`, SHA256SUMS 188 sha256 `831ad30c…`).
      Delta: `sg-v2.13.1..sg-v2.14.0` 35 commits / 118 files +11524/−645
      (includes `sg-v2.13.2` 12 commits / 37 files +1380/−79); `SG_VERSION`
      `"2.13.1"` → `"2.14.0"`; `src/sg/index.ts` adds `DEFAULT_BRAND_MODE` +
      `shellBrandMode`; theme/ and `scripts/lint-solid-glass.mjs` diffs empty.
- [x] 1.2 `web/nsh.lock` / `web/kit/nsh.lock` restored unchanged after local
      0.11.1 checks; nsh pin untouched (`nsh-extra ^0.11.0`).

## 2. Keel wiring (Owner 2027-01-01 brandMode decision)

- [x] 2.1 `web/App.tsx` `ProductShell` NativeShell and
      `web/src/screens/board/harness.tsx` NativeShell pass `brandMode="logo"`
      (mark only, top bar: sidebar `TitleBar` pane in `full`, toolbar pane in
      collapsed/drawer/phone; no `Keel` name text). Comment records the Owner
      rule and the sg#214 pending residuals.
- [x] 2.2 `web/kit/KitGallery.tsx` and `web/kit/ComponentsPreview.tsx` keep the
      default `brandMode` (`full`): internal tooling surfaces where the brand
      name helps and it proves the full block still has a consumer.
- [x] 2.3 Grep audit: no Keel product call site calls `liquidTint` / `liquid*`
      controls, `edgeFade` stays the default `false`, and no Keel source
      renders `native-sidebar-brand`/`native-toolbar-brand` selectors.

## 3. Tests

- [x] 3.1 `web/src/ui/solid-glass.smoke.test.tsx`: `SG_VERSION`/`sgVersion`
      `2.14.0`; `nativeToolbarBrandShown` updated to the v2.14 contract
      (`full` false, `collapsed` true, `drawer` open and closed true, `mobile`
      true); new pure assertions for `DEFAULT_BRAND_MODE`, `shellBrandMode`,
      `shellSidebarBrandForm`, `edgeFadeMask`, `edgeFadeMaskFor`,
      `edgeFadeViewStyle`, `LIQUID_TINT_TABLE`, `LIQUID_TINT_MAX/MAIN_MAX`,
      `liquidTintFor`, `liquidTint` semantic change, `liquidEdgeShadow`,
      `liquidButtonControl`.
- [x] 3.2 `web/src/screens/header-layout.test.tsx`: wide 1280 centered title in
      `native-title-region`, `native-sidebar-bar >> native-sidebar-brand` true,
      sidebar body brand false, `native-toolbar-brand` false, no `Keel` name
      text in the bar; 768 bar brand mark only; 390 `native-toolbar-brand` mark
      only.
- [x] 3.3 `web/src/screens/windows-nav.tui.test.tsx`: full mode sidebar-bar
      brand (no toolbar brand, no `Keel` text); collapse → `native-toolbar-brand`
      (mark only); 700 drawer toolbar brand; 390 phone toolbar brand.

## 4. Pin text and OpenSpec docs

- [x] 4.1 `NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
      `scripts/kit-disposition.mjs`, kit comment pin wording,
      `web/src/ui/kit/test/s3-b0-form-contract.ts`,
      `openspec/specs/app-shell/spec.md` (1 line).
- [x] 4.2 `keel-sg-component-migration` design header + §9.9.22 + coverage
      status, proposal, tasks X.32, s3-b0-* current-pin text, spec delta;
      `keel-native-header-actions/design.md` current pin.
- [x] 4.3 New change `chore-sg-v2.14.0-bump` (proposal + tasks + ui-kit spec
      delta), `openspec validate --strict` clean.

## 5. Gates

- [x] 5.1 `cd web && nsh check` clean (nsh 0.11.1 locally; sg-v2.14.0 measured
      clean on nsh 0.11.0 by SG in jixoai/keel#770 comment 8267694286).
- [x] 5.2 Targeted tests: smoke 4/4, `header-layout` 4/4,
      `approval-card-geometry` 5/5, `windows-nav` 3/3,
      `app-shell-s2a` 20/20, kit tests 41/41; TUI shard self-skips for the
      headless-only cases unchanged.
- [x] 5.3 Gates: `check-test-practice.mjs --self-test` (75) + `--root .` (263
      files clean), `kit-disposition.mjs --web web` + `--self-test`,
      `solid-glass-imports.mjs --web web`, `theme-stock-equivalence.test.mjs`,
      `gen-weight-registry --check`, `gen-weight-renderers --check`,
      `site/scripts/check-citations.mjs`, `i18n-lint.mjs --web web`,
      `web-tests-shards.mjs --check`, `git diff --check`.
- [ ] 5.4 `#760` header evidence recapture on `sg-v2.14.0`; real macOS/Windows
      host smoke — NOT-RUN in this bump. The evidence README is annotated
      (sg-v2.13.1 / commit 4140a3185; 1280 title x/w 202/864 → 407/455;
      `capture.mjs` `titleSpan.w >= 550` no longer holds); the staleness is
      recorded in jixoai/keel#770 and #760.
