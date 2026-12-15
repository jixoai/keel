# Tasks: keel-shell-nav-material

- [x] 1.1 Add `web/src/ui/kit/layout/materials.ts`: the pure
      `resolveShellMaterial(host, scheme, surface, version)` plan for macOS
      Liquid Glass / Vibrancy, Windows Mica, Linux/web gradient fallback; the
      style + platform-prop mapping; the window material boot. Export it from
      the kit barrel.
- [x] 1.2 Add the shell surface tokens to `web/theme.json` (light and dark):
      a translucent material tint and the gradient's two stops, with the
      foreground/muted-foreground contrast measured (≥ 4.5:1) for both
      schemes.
- [x] 1.3 Stop painting the system bar, the workspace header, the primary
      navigation and the secondary navigation opaque; compose them from the
      resolved plan. Keep the main column's opaque `color.background`.
- [x] 1.4 Make the app root (and the window) expose the material on macOS and
      Windows: transparent window + window backdrop at boot, transparent root
      there, opaque theme background on web/Linux/TUI.

- [x] 2.1 Add `web/src/screens/books/nav-model.ts`: one primary-nav table, the
      capability filter, the footer placement (settings) and the phone
      partition (`4 + 更多`).
- [x] 2.2 Add `web/src/screens/books/nav-state.ts`: the collapsed signal and
      its device-storage key, restored once per launch.
- [x] 2.3 Rebuild the desktop primary navigation as the Fig 2 labelled list
      (208px, section caption, icon + label rows, selected pill, scrollable,
      settings pinned at the bottom); preserve every existing
      `books-chapter-*` / `books-settings` test id.
- [x] 2.4 Implement the Fig 3 collapsed state: the primary list hides, the
      secondary navigation and the conversation remain, the system bar's
      toggle restores it; persisted; a 768–1023px desktop keeps it open at the
      168px floor; no route or capability changes.
- [x] 2.5 Rebuild the phone bottom bar as at most four entries + 「更多」;
      「更多」 opens a bottom sheet with the complete nav list (scrollable,
      unbounded), every row navigates and closes the sheet; safe-area inset and
      the 44px touch floor preserved.

- [x] 3.1 Tests: `materials.test.ts` (every host/scheme/surface resolution,
      the gradient contrast, no backdrop blur on native), `nav-model.test.ts`
      (visibility, 4 + 更多 partition, collapse gate), TUI cases for the
      collapsed desktop nav, the phone 4 + 更多 bar, the More sheet and the
      settings route through it; update the shard manifest.
- [x] 3.2 Run `nsh check`, the focused TUI suites and the full affected
      `nsh test --target tui` files; record the exact output.
- [x] 3.3 Repoint the docs/site citations that moved and lock them
      (`site/scripts/check-citations.mjs --update`), then run the check.
- [x] 3.4 `openspec validate keel-shell-nav-material --strict` → valid.

- [x] 4.1 Package the before (`origin/main`) and after builds for the web
      target and capture every changed file's before/after screenshot plus the
      E2E states (1280 and 390 × dark and light; nav expanded/collapsed; phone
      4 + 更多 and the More sheet) with a script-generated HTML report;
      `UNCOVERED=0`.
- [x] 4.2 Complete the five-state table for the changed surfaces (loading /
      empty / error / permission / success: chrome is not data-backed, the
      More sheet's overflow is) in the report without hand-written claims.

## Results (2026-12-16)

- `cd web && nsh check` → exit 0.
- Focused TUI suites, all green (231 cases): `App.tui.test.tsx` 28/28,
  `books.tui.test.tsx` 34/34, `board.tui.test.tsx` 43/43, `share.tui.test.tsx`
  3/3, `plugins/slots.tui.test.tsx` 3/3, `settings-ia.tui.test.tsx` 9/9,
  `settings-models.web.test.tsx` 10/10, `conversation.tui.test.tsx` 18/18,
  `books/i18n-english.tui.test.tsx` 10/10, `books/bots-teams.tui.test.tsx`
  30/30, `books/task-panel.tui.test.tsx` 9/9,
  `books/table-geometry.tui.test.tsx` 3/3, `settings-about.tui.test.tsx` 3/3,
  `open-intelligent.tui.test.tsx` 6/6, `resizable-pane.test.tsx` 10/10,
  `work-navigation.test.tsx` 12/12.
- New pure suites: `materials.test.ts` 10/10, `nav-model.test.ts` 7/7.
- `node scripts/web-tests-shards.mjs --check` → 164 files (a=58, b=55, c=51),
  union matches git ls-files and the tree, no duplicates. The script has no
  `--generate` mode (`--check` / `run <shard>` only), so the manifest was resolved
  by taking upstream's basis + membership (including #377's
  `src/data/sandboxes.test.ts` / `src/screens/sandbox-grants.tui.test.tsx`) and
  appending this branch's two entries; the `--check` gate verifies the result.
- `node site/scripts/check-citations.mjs` → 1500 citations OK.
- `openspec validate keel-shell-nav-material --strict` → valid.
- Evidence: `node scripts/keel-shell-nav-material-evidence.mjs --phase before|after`
  → 12 web shots (1280/390 × dark/light, expanded/collapsed, phone bar and
  更多 sheet), 26 checks passed, UNCOVERED=0; plus 2 native macOS 27.2
  Liquid Glass shots. Code head `4603dfd3ce96ecda38eb179b26f67f24a810e77d`; baseline
`fdb99532c48b30b608603c5c63ce5f71ad8ba88f` (the PR's merge base). Both are in
the branch history (the report records full SHAs, and the evidence was recaptured
after each rebase so it never binds to a commit outside the branch).
- `node scripts/kit-size-vocabulary.mjs --check --require-typings` → current (88
  members); `node scripts/kit-size-lint.mjs --web web` → clean (the More sheet's
  height reads the named `overlayHeight.scope` role, not a computed window share);
  `--self-test` → PASS; `kit-icon-lint` → clean; `kit-imports` → clean;
  `ui-alignment` → clean.

## Follow-up fixes (2026-12-16, post-merge review of PR #388 / issue #381)

- [x] 5.1 Pass `version: platform.version` at the sidebar, collapsed-strip and
      workspace-header material call sites. `resolveShellMaterial` now requires
      `version` (it may still be `undefined` at runtime), so an omitted version
      fails `nsh check`; `materials.test.ts` pins every shell surface at macOS
      26.0+ and guards every `resolveShellMaterial(` call in the shell sources.
- [x] 5.2 Document the native `ResizablePanel` gap honestly:
      `docs/UI-ALIGNMENT.md` §8 and `design/UI-DIRECTION.md` state that the
      session index/secondary nav carries only the material tint and cannot
      sample the window material; the primary list and top bar carry the real
      material. The spec's 原生可调整面板 scenario is now matched.
- [x] 5.3 Evidence capture waits for the boot crossfade to settle (no login
      ghost, shell opaque, no finite animations, content and zh-CN labels
      present) and asserts the rail's screenshot pixels against the theme stops
      (measured span 11, token span 11; a 2-unit crossfade image fails). Both
      before and after shots were recaptured; the report binds to code head
      `1cd432df109d2f1a66c4b5b996ca23715a244206` with 12 web shots, 32 checks
      and UNCOVERED=0. The native note now records the measured flat
      rgb(47, 49, 47) rail and no bright band.