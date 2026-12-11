# Tasks: keel-pane-resize

- [x] 1.1 Add the named pane roles to `web/src/ui/kit/tokens.ts`: `paneWidth`
      (left nav / secondary nav / extension rail default, floor, ceiling) and
      `paneMaxRatio` (secondary 50%, rail 65%). No call site writes a pixel.
- [x] 1.2 Land `web/src/ui/kit/layout/resizable-pane.tsx`: the three-column
      container (left nav / secondary nav / main / extension rail) with the
      pure policy — `paneStep` (1280/1024/768/390), `paneCollapseBelowPx`
      (rail above 1024, secondary 768, left nav never), `clampPaneWidth` (token
      floors/ceilings, the main-column reserve and the 1px-per-boundary
      splitters).
- [x] 1.3 Drag: NSH's native `ResizablePanelGroup` moves the width in the core;
      the drawn band uses `useMotion()` and animates only opacity/transform. A
      drag end commits (clamped) and persists; a group squeeze never persists
      (the non-consuming drag-end latch plus the size-change check, so a fixed
      neighbour cannot swallow the dragged column's report).
- [x] 1.4 Keyboard: the focused grip takes Left/Right (16px),
      Shift+Left/Right (64px), Alt+Left/Right (4px), Home/End (min/max), with
      the rail's arrows inverted; the grip carries `role="adjustable"` plus a
      reactive `accessibilityValue` (aria-valuemin/max/now), and its handle
      index/aria are getters so they follow a breakpoint renumbering.
- [x] 1.5 Double-click / double-tap on the grip's own center (outside the
      native 9pt band, inset 5px) resets the column to its default width and
      persists the reset.
- [x] 1.6 Persistence: one `keel:pane:*` device-storage key per column,
      capability-neutral (no `can()`, no server read). Alpha zero-compat: the
      old `zcode:workspace-shell:sidebar-width-px` key and the legacy ratio
      migration are removed.
- [x] 1.7 BooksChrome hosts the chapter rail as `ResizablePane`'s `leftNav`
      from 1280px up (the labelled wide rail); below it the tablet band keeps the
      compact rail and the phone keeps the bottom bar.
- [x] 1.8 The workspace shell keeps its own native split (NSH's generic group
      above the conversation viewport regressed the long-conversation guard
      3s → 36s) and its session list / status pane gain the same grip,
      keyboard (inverted for the rail), reset, persistence and aria value. The
      rail's room is a function of the other columns and the conversation
      floor, so Home/End/reset never ask the split to squeeze. The shell
      restores the rail's stored width before its mount auto-collapse policy
      judges the layout.
- [x] 1.9 Fix the same-page trip: crossing 1024 removes/restores the books
      container; the splitter count and pane widths return, the rail keeps its
      full height, and the shell's `ResizableGroupWidth` frozen-context issue
      is worked around with the shell's own measured width.
- [x] 1.10 Tests: headless policy/clamp/persistence/drag/breakpoint cases; the
      conversation TUI guard (3 tests) stays green at ~6s; the browser evidence
      script drives drag, keyboard, Home/End, reset, reload persistence, the
      five widths and same-page trips (1280→1023→1280, 768→1280).
- [x] 1.11 Evidence: `scripts/pane-resize-evidence.mjs` captures before/after
      at 1280/1025/1024/768/390; asserts overflow, containment, the shell's
      column sum, the rail's full height, the splitter count, aria-valuenow
      after every action, the grip center's reachability and the trip return;
      records the captured head SHA and runs the TUI guard into the report;
      writes `report.json` + `index.html` (script generated, never hand-written).
- [x] 1.12 Gates: `nsh check`, the kit size/icon/imports lints, `openspec
      validate keel-pane-resize --strict`; the existing chat-scroll/lazy TUI
      guards stay green.
- [x] 1.13 Docs: `docs/UI-ALIGNMENT.md` §10 documents `ResizablePane`, its
      parameters, the shell's parity path, the NSH 0.9.0 limitations and that
      #145 (settings secondary navigation) and #144 (provider logos' layout)
      reuse it.
- [x] 1.14 Full-suite margin: memoize the conversation's `rowsOf` per
      projection view (the draft/empty/list reads each rebuilt the 1000-row
      map/sort; under the full suite's parallel load one JS call crossed the
      host's 2000ms budget). No test budget raised.
- [x] 1.15 Evidence round 2: assert the chapter rail's full height against
      `books-shell`, the session list's drag/persistence/reload, and the
      chapter/session-list grip-center double-click resets; keep the rail's
      240px trip.
- [x] 1.16 Review follow-ups: derive the sidebar/rail constants from the
      `paneWidth`/`paneMaxRatio` tokens (no second copy), give the grip 8px
      `hitSlop` (24px target; precision-control exception documented), state
      the intended 1025–1279 compact-rail contract, and guarantee only the
      integrated app path's viewport trip (the gallery's component-level trip
      is NSH-stale and documented).
- [x] 1.17 Rebase onto current `origin/main` (a1351f25; #196 added §10) and
      renumber the UI-ALIGNMENT section to §11.
