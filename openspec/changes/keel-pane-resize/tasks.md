# Tasks: keel-pane-resize

- [x] 1.1 Add the named pane roles to `web/src/ui/kit/tokens.ts`: `paneWidth`
      (left nav / secondary nav / extension rail default, floor, ceiling) and
      `paneMaxRatio` (secondary 50%, rail 65%). No call site writes a pixel.
- [x] 1.2 Land `web/src/ui/kit/layout/resizable-pane.tsx`: the three-column
      container (left nav / secondary nav / main / extension rail) with the
      pure policy — `paneStep` (1280/1024/768/390), `paneCollapseBelowPx`
      (rail 1024, secondary 768, left nav never), `clampPaneWidth` (token
      floors/ceilings + the main-column reserve) and the keyboard command map.
- [x] 1.3 Drag: NSH's native `ResizablePanelGroup` moves the width in the core;
      the drawn band uses `useMotion()` and animates only opacity/transform. A
      drag end commits (clamped) and persists.
- [x] 1.4 Keyboard: the focused splitter takes Left/Right (16px),
      Shift+Left/Right (64px), Alt+Left/Right (4px), Home/End (min/max); the
      band carries `role="adjustable"` plus `accessibilityValue` min/max/now
      (the web emits aria-valuemin/aria-valuemax/aria-valuenow).
- [x] 1.5 Double-click / double-tap on the splitter resets the column to its
      default width and persists the reset.
- [x] 1.6 Persistence: one device-storage key per column (secondary nav adopts
      the legacy `zcode:workspace-shell:sidebar-width-px`), capability-neutral
      (no `can()`, no server read).
- [x] 1.7 Wire `WorkspaceShell`'s wide branch through `ResizablePane` and add
      its optional `leftNav` slot; keep the single-column branch, drawer,
      collapse strip, auto-collapse policy and header behavior unchanged.
- [x] 1.8 Export `ChapterRail` and add `BooksChrome rail={false}`; App.tsx
      passes the chapter rail into the workspace's `leftNav` slot, so the left
      navigation is the resizable pane (fluid, labelled) instead of 208/60px.
- [x] 1.9 Tests: headless policy/clamp/persistence/drag/breakpoint cases; a TUI
      case for the four breakpoints and restore; the browser evidence script
      drives keyboard (Tab + arrows/shift/alt/Home/End), double-click reset,
      drag, reload persistence and the four breakpoints.
- [x] 1.10 Evidence: `scripts/pane-resize-evidence.mjs` captures before/after
      at 1280/1024/768/390, asserts no horizontal overflow and the named
      collapse rules, and writes `report.json` + `index.html` (script
      generated, never hand-written).
- [x] 1.11 Gates: `nsh check`, `nsh test --target tui`, `kit-size-lint`,
      `kit-icon-lint`, `kit-imports`, `openspec validate keel-pane-resize
      --strict`; the existing chat-scroll/lazy TUI guards stay green.
- [x] 1.12 Docs: `docs/UI-ALIGNMENT.md` §9 documents `ResizablePane`, its
      parameters and that #145 (settings secondary navigation) and #144
      (provider logos' layout) reuse it.
