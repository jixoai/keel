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
brings the three existing columns onto one splitter behavior without touching
the conversation panel.

## What Changes

- New kit layout block `ResizablePane` (`web/src/ui/kit/layout/resizable-pane.tsx`):
  one container with up to three adjustable columns around the main content —
  `leftNav` (the chapter rail), `secondaryNav` (the session list) and
  `extensionRail` (the status pane). It is the navigation-layer container: the
  books chapter rail is its left column in the wide band (≥1280, where the
  reference draws the labelled rail), and #145's
  settings secondary navigation becomes its second column.
  - Pointer drag on the splitter: NSH's native `ResizablePanelGroup` moves the
    panel in the core, frame by frame (no JS round trip, no layout transition
    during a drag). The drawn band's feedback is opacity/transform only, read
    through `useMotion()`.
  - Keyboard: a focused splitter takes Left/Right (16px step), Shift+Left/Right
    (64px coarse step), Alt+Left/Right (4px fine step), Home/End (min/max). The
    band is `role="adjustable"` with `accessibilityValue` min/max/now, so the
    web emits `aria-valuemin`/`aria-valuemax`/`aria-valuenow` on the range
    role NSH maps `adjustable` to.
  - Double-click / double-tap on the splitter's own center resets the column to
    its default width.
  - Widths persist in the device store (`Storage`, localStorage on the web)
    under one `keel:pane:*` key per column. Alpha is zero-compat: no old
    `zcode:workspace-shell:*` key and no migration shim.
    Persistence is capability-neutral: no `can()` gate, no server read.
  - Min/max clamps derive from named token roles (`paneWidth`, `paneMaxRatio`),
    the shell's main-column floor and the room the other columns leave; no call
    site writes a pixel. A step's committed width is always a width the split
    can draw, so `aria-valuenow` never disagrees with the drawing.
  - Four named breakpoints (1280 / 1024 / 768 / 390). The container's own rule
    is the rail above 1024 and the secondary above 768; the app's rail gate is
    the named 1024 breakpoint (strictly above it), since below 1280 the chapter
    rail is the compact 60px form.
- The workspace shell keeps its own native split (session list + main + status
  pane) and gains the kit's grip, keyboard, reset, persistence and accessible
  value on its two adjustable panels. It stays the shell because NSH 0.9.0 lays
  a generic group directly above the conversation viewport an order of
  magnitude slower (the long-conversation TUI guard regressed 3s → 36s); the
  conversation's component tree is untouched. The shell restores the rail's
  stored width before its mount auto-collapse policy judges the layout (a
  breakpoint trip's remount previously judged the 45% default and closed the
  rail and sidebar).
- `BooksChrome` exports `ChapterRail` and hosts it as `ResizablePane`'s
  `leftNav` from 1280px up (the labelled rail); below that the tablet band keeps
  the reference's compact rail, and the phone keeps the bottom bar. The other
  chapters keep the same shell; no route owns the rail through a prop.
- The right extension rail gains width persistence, keyboard (inverted arrows),
  double-click reset and an invert-aware aria value; the secondary navigation
  moves to `keel:pane:secondary-nav-width-px` (the old `zcode:` key and the
  legacy ratio migration are removed) and gains the grip, reset, modified
  arrows and a 400px token ceiling; the left navigation (the chapter rail) gains
  drag, keyboard, reset and persistence in the container band.
- Token additions: `paneWidth` (default/min/max for the three roles) and
  `paneMaxRatio` (the secondary 50% and rail 65% ceilings).

No change to the conversation panel's tree, dock, scroll or lazy props; only
the widths of the panes around it change. Its ledger rows are memoized per
projection view: one render asked for `rowsOf` several times (draft, empty,
list), and a 1000-row session paid the map/sort each time — under the full
suite's parallel load that single JS call crossed the host's 2000ms budget.
The targeted long-conversation guard is back at baseline speed (~3.3s) and the
full suite's only delta versus origin/main is expected to disappear with it.

## Impact

- `web/src/ui/kit/layout/resizable-pane.tsx` (new), `resizable.tsx`,
  `workspace-shell.tsx`, `sidebar.tsx`, `layout/index.ts`
- `web/src/ui/kit/tokens.ts` (`paneWidth`, `paneMaxRatio`)
- `web/src/screens/books/shell.tsx` (`ChapterRail` export, the container in the
  wide band, ≥1280)
- `web/App.tsx` (the rail's fit gate and open flag)
- `docs/UI-ALIGNMENT.md` §10 (the component and the #145/#144 reuse note)
- Evidence: `scripts/pane-resize-evidence.mjs` (before/after at
  1280/1025/1024/768/390; same-page trips; overflow, containment, column-sum,
  three-column height — including the chapter rail against `books-shell`;
  splitter counts; aria after every action; chapter/session/rail grip-center
  resets; session-list drag, persistence and reload; the TUI guard recorded in
  the report) and the change's `evidence/` directory
- No Go code, no API, no storage schema.
