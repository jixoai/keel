# Proposal: keel-pane-resize

## Why

Issue #147 (the first step of the UI track #161): the app's columns do not
resize alike. The workspace's session list (secondary navigation) drags and
persists, the right extension rail drags but forgets its width on reload, and
the left navigation (the chapter rail) cannot be resized at all. The three
columns also disagree about where they collapse: the right rail is closed by a
conversation-width policy, the secondary navigation by the single-column
breakpoint, and the left rail by its own compact branch. Nothing names the
1280 / 1024 / 768 / 390 breakpoints, nothing exposes a splitter's value to
assistive technology, and only one column supports the keyboard.

#145 (the settings secondary navigation) and #144 (provider logos) are blocked
on a reusable container: the settings page's second column must be the same
resizable pane, not a fourth bespoke rail. This change lands that container and
moves the three existing columns onto it without touching the conversation
panel.

## What Changes

- New kit layout block `ResizablePane` (`web/src/ui/kit/layout/resizable-pane.tsx`):
  one container with up to three adjustable columns around the main content —
  `leftNav` (the chapter rail), `secondaryNav` (the session list) and
  `extensionRail` (the status pane).
  - Pointer drag on the splitter: NSH's native `ResizablePanelGroup` moves the
    panel in the core, frame by frame (no JS round trip, no layout transition
    during a drag). The drawn band's feedback is opacity/transform only, read
    through `useMotion()`.
  - Keyboard: a focused splitter takes Left/Right (16px step), Shift+Left/Right
    (64px coarse step), Alt+Left/Right (4px fine step), Home/End (min/max). The
    band is `role="adjustable"` with `accessibilityValue` min/max/now, so the
    web emits `aria-valuemin`/`aria-valuemax`/`aria-valuenow` on the range
    role NSH maps `adjustable` to.
  - Double-click / double-tap on the splitter resets the column to its default
    width.
  - Widths persist in the device store (`Storage`, localStorage on the web)
    under one key per column; a legacy sidebar key is adopted on first read.
    Persistence is capability-neutral: no `can()` gate, no server read.
  - Min/max clamps derive from named token roles (`paneWidth`, `paneMaxRatio`)
    and the shell's main-column floor; no call site writes a pixel.
  - Four named breakpoints (1280 / 1024 / 768 / 390) with fixed collapse rules:
    the right extension rail is not a column below 1024, the secondary
    navigation collapses below 768, and the left navigation never collapses
    (below 768 the books shell keeps it as the phone's bottom bar).
- `WorkspaceShell` composes the wide branch from `ResizablePane` (secondary
  navigation + main + extension rail) and gains an optional `leftNav` slot, so
  the workspace route can host the chapter rail inside the same three-column
  container. Its single-column branch, drawer, collapse strip, auto-collapse
  policy and header are unchanged.
- `BooksChrome` can hand its chapter rail to the route (`rail={false}` +
  exported `ChapterRail`), so the workspace's left navigation is the resizable
  pane instead of a fixed 208/60px column; the other chapters keep the fixed
  rail. The rail is fluid inside the pane (labels at every width) and keeps its
  existing fixed form everywhere else.
- The right extension rail gains width persistence, keyboard adjustment and
  double-click reset; the secondary navigation keeps its persisted key and
  gains reset plus modified arrow steps; the left navigation gains drag,
  keyboard, reset and persistence.
- Token additions: `paneWidth` (default/min/max for the three roles) and
  `paneMaxRatio` (the secondary 50% and rail 65% ceilings).

No change to the conversation panel: its column, dock, scroll and lazy guards
are untouched; only the widths of the panes around it change.

## Impact

- `web/src/ui/kit/layout/resizable-pane.tsx` (new), `resizable.tsx`,
  `workspace-shell.tsx`, `sidebar.tsx`, `layout/index.ts`
- `web/src/ui/kit/tokens.ts` (`paneWidth`, `paneMaxRatio`)
- `web/src/screens/books/shell.tsx` (`ChapterRail` export, `rail` prop)
- `web/App.tsx` (the left navigation slot, the rail's open flag)
- `docs/UI-ALIGNMENT.md` §9 (the component and the #145/#144 reuse note)
- Evidence: `scripts/pane-resize-evidence.mjs` (before/after at
  1280/1024/768/390 + an HTML report) and the change's `evidence/` directory
- No Go code, no API, no storage schema.
