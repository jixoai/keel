# Tasks: keel-settings-nav-tree (#672)

> A task is checked only when its evidence exists in the tree and the gates named on it were run.
> Unchecked tasks are not implemented and MUST NOT be claimed in a PR or status report.

## 0. Planning and contract freeze

- [x] 0.1 Read issue #672 and its acceptance口径; record baseline `origin/main`
      `e31f57613`, pinned nsh 0.11.0 + sg-v2.9.13, and the Owner 2026-12-28
      verbatim brief. Evidence: `proposal.md` header, `design.md` §1.
- [x] 0.2 Audit current settings navigation: `settings-nav.ts` (6 groups / 14
      sections), `settings-frame.tsx` (`SectionTabs`, `SettingsHomeGroups`,
      `settingsPhoneLayout`), `settings-secondary-nav.ts`, `App.tsx:713-717`,
      pinned sg `NativeShell.secondaryNav` (flat) and `Tree` (nested, keyboard,
      `aria-expanded`) contracts. Evidence: `design.md` §§1–2.
- [x] 0.3 Record the layout decision: page-owned two-level tree on sg `Tree`;
      ≥1280 docked `settings-nav` column + content; <1280 same tree as single-
      column home / left `Sheet` drawer; remove `SectionTabs` and
      `secondaryNav` settings wiring; one IA table. Evidence: `design.md` §2,
      `proposal.md` What Changes.
- [x] 0.4 Spec delta written as MODIFIED「设置面」+ REMOVED「设置二级导航在浮层
      卡片内保持原生 slot」in `specs/app-shell/spec.md` and validated with
      `openspec validate keel-settings-nav-tree --strict` (valid).

## 1. Pure IA and persistence helpers (`settings-nav.ts`, `settings-frame.tsx`)

- [x] 1.1 `settings-nav.ts`: tree id helpers (`settingsTreeGroupId`,
      `settingsTreeSectionId`, `parseSettingsTreeId`), `settingsTreeNodeRows()`,
      expanded-set normalization/parse/serialize (`TREE` storage key
      `keel:settings:nav-expanded-groups`), `settingsNavRevealGroup`.
      Evidence: `settings-nav.test.ts` (pure cases).
- [x] 1.2 `settings-frame.tsx`: `settingsNavDocked(viewportWidthPx)` (1280 wide
      breakpoint) beside the existing `settingsPhoneLayout`.
      Evidence: `settings-nav.test.ts`.

## 2. Tree component and frame (`settings-nav-tree.tsx`, `settings-frame.tsx`)

- [x] 2.1 `SettingsNavTree` over pinned sg `Tree`: groups expandable with
      sections nested; active section highlighted (`aria-selected`, current
      check); owning group shows active path; permission-known-missing section
      carries lock mark (`settings-nav-locked-<section>`) and stays pressable;
      rows 44px touch / 38px pointer; keyboard via sg `Tree` (Up/Down, Left/
      Right, Enter/Space, `aria-expanded`, focus-visible); group press toggles
      (no navigation), section press opens, Enter on section opens; testIDs
      `settings-nav-tree`, `settings-nav-group-<g>`, `settings-nav-section-<s>`.
- [x] 2.2 Expanded state: module signal persisted to `Storage`; storage read
      merges after mount; deep link expands owning group; user toggle before the
      read wins (token bump). Reset-once reveal per active section.
- [x] 2.3 `SettingsFrame`: ≥1280 renders docked `settings-nav` column +
      `settings-content`; <1280 section page renders `settings-nav-button` and
      `settings-nav-sheet` (sg `Sheet` left, focus trap/Escape from sg);
      <1280 home renders `settings-home-nav` (same tree) instead of
      `SettingsHomeGroups`; `SettingsHomeGroups` remains the ≥1280 landing.
      `SectionTabs` / `settings-section-tabs` deleted.
- [x] 2.4 Remove `settings-secondary-nav.ts` and the settings `secondaryNav`
      wiring/imports in `web/App.tsx`; add `SETTINGS_NAV_WIDTH_PX` to kit tokens
      and the new locale keys to `web/locales/{en,zh-CN}.json`.

## 3. Tests

- [x] 3.1 Pure tests: tree rows (6 groups, 14 sections, order, one group each),
      id parse/format (group vs section ids that share a name), expanded-set
      parse/normalize/serialize (`[]` honoured, invalid → null), reveal group,
      docked breakpoint (1280 true, 1024/768 false).
- [x] 3.2 TUI IA tests: tree at 1280/1440 docked in the card left of content;
      expand/collapse by press and by keyboard (Enter/Right/Left), `expanded`
      in accessibility tree, section press changes content and URL-memory,
      768/1024/390 home is `settings-home-nav`, drawer opens/closes and selects,
      no `settings-section-tabs` or settings `native-secondary-nav` at any width,
      light/dark contrast AA of tree ink.
- [x] 3.3 Web/browser geometry: docked tree + content inside the floating card,
      one inner scroll, no card spills, drawer sheet inside the card at
      768/1024/390, touch row height ≥44 on phone, selected row fill vs plain,
      AA contrast, persistence across reload (`keel:settings:nav-expanded-groups`),
      360/390/768/1024/1280/1440 widths.
- [x] 3.4 Permission tests: denied section row carries the lock mark and is
      pressable; entering it shows the page-level permission face and sends no
      section read (extend `settings-page-gate` / fixture `denyModelRead`).
- [x] 3.5 Update helpers/tests that used the removed selectors:
      `settings-test-helpers.ts`, `settings-models.web.test.tsx`,
      `native-floating.test.tsx`, plus `scripts/web-tests-shards.json` for any
      new/changed test file.

## 4. Gates and evidence

- [x] 4.1 `nsh check`; `nsh test --target tui` for settings suites; browser
      `nsh test --target web src/screens/settings-nav-floating.web.test.tsx`;
      `scripts/kit-imports.mjs`, `kit-size-lint.mjs`, `sg-no-style-override.mjs`,
      `solid-glass-imports.mjs`, `ui-doctrine-lint.mjs`, `ui-alignment.mjs`,
      `kit-disposition.mjs`, `web-tests-shards.mjs --check`, `git diff --check`.
      Evidence: gate transcript in the PR/report; TUI 13/13 IA, 13/13 web
      geometry, 10/10 pure, 10/10 models web, 10/10 secrets, 3/3 about, 40/40
      books, 35/36+ page-gate/models, all static gates clean.
- [x] 4.2 Script-generated design board `design/672-settings-nav-tree/index.html`
      + before/after `shots/` at 360/390/768/1024/1280/1440 dark+light; change
      evidence `openspec/changes/keel-settings-nav-tree/evidence/` report
      (script-generated, UNCOVERED=0) with before/after package builds.
      Evidence: `scripts/settings-nav-tree-evidence.mjs` run — 69 captures,
      203 assertions, 0 failed, UNCOVERED=0; `coverage.json` validated by
      `scripts/s3-evidence-template.mjs --check` PASS — 90 changed files,
      UNCOVERED=0, clean capture (`evidence/coverage.json`).
- [x] 4.3 Commit(s) with `🤖jixoai/keel@meadow672⌨️`, push branch
      `feat/settings-nav-tree`, report (no PR, no archive, no merge).

## 5. Residuals (recorded, not claimed)

- Native macOS/Windows host rendering of the tree is not captured here (packaged
  web build + TUI host provide the coverage).
- Visual review is evidence-based (scripted board + screenshots), no claimed
  vision PASS.
