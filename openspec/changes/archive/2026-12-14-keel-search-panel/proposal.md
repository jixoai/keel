# Proposal: keel-search-panel

## Why

Issue #178 item 3 (T2): the search panel's layout is broken and its styling is
wrong; #186 carries the screenshot. The panel is the global command palette
(Mod+K): a Dialog card whose `Command` lists sessions, commands, routes and
plugin rows. Reproduced on `origin/main` (562bb869) with the fixture's
60-rune session titles (`?fixture=1&longTitles=1`, the live server's own title
limit):

- `CommandRow` had no line bound (`numberOfLines`/`textOverflow`), while the
  native command pins every row to 28px. A derived session title is the first
  user message cut at 60 runes, so it wraps to two lines inside its 28px row
  and draws over the row above and below — the screenshot's stacked text.
- The search field was a `glassField()` (fill + border + inset rim) inside a
  bordered search bar: two shells for one input, and the fill read as a grey
  pill floating in the card.
- The Dialog's 16px header/body gap survived the palette's `padding: 0`, so
  the search bar floated 17px below the card's top edge while the card's
  bottom had a second, different inset. A 28px row is also below the 44px
  touch floor the app uses on a phone.
- The empty state used the page-level `Empty` padding (32px) inside a 560px
  popup, and the command catalog's loading read had no visible face in the
  palette.

## What Changes

- `web/src/ui/kit/components/command.tsx`: rows are one line — `numberOfLines:
  1`, `textOverflow: "ellipsis"`, a named row height (32px pointer / 44px at
  ≤767), and the same height on the native item so the box and the content
  agree. The search bar is one surface: a transparent, borderless input inside
  a 32/44px bar with the one bottom rule; prefix icon at `iconSize.md`. Group
  headers read `typeScale.xs` with token spacing. Every row carries a stable
  `command-row-<id>` test id, and the kit exposes `searchSuffix` (the loading
  face) without drawing it.
- `web/src/screens/command-palette.tsx`: the card's inter-slot gap is cleared
  so the search bar meets the top edge (one surface); the empty state is the
  kit's `Empty` in its compact popup form (`EmptyMedia` search disc); the
  command catalog's `loading` is passed through and shown as a spinner in the
  search bar. The palette's own states stay: idle, typing/filter, results,
  empty, and the catalog's loading/error rows.
- `web/src/data/fixture.ts` / `store.ts`: an evidence-only
  `?fixture=1&longTitles=1` launch seeds four sessions at the server's
  60-rune title limit. The default fixture is unchanged; the knob exists so
  the real title shape is measurable at every width.
- Tests: `web/src/screens/command-palette.tui.test.tsx` asserts the one-line
  row geometry (32/44, not clipped), the empty state, and the two-stage
  Escape. Browser evidence (`scripts/search-panel-evidence.mjs`) photographs
  before/after at 1440/1024/768/390, asserts panel bounds, no horizontal
  overflow, one-line rows that never overlap, focus in the field, arrow-key
  highlight movement, empty state and Escape, and writes an HTML report whose
  coverage matrix has no uncovered cell.

## Impact

- `web/src/ui/kit/components/command.tsx`,
  `web/src/screens/command-palette.tsx`
- `web/src/data/fixture.ts`, `web/src/data/store.ts` (evidence-only launch
  knob)
- `web/src/screens/command-palette.tui.test.tsx`,
  `scripts/search-panel-evidence.mjs`
- `openspec/changes/keel-search-panel/**`
- No API, data-flow or search-semantics change: the session list keeps its
  local filter and the 250ms bounded message-search debounce exactly as it
  is; the palette keeps the native command's label/keyword filter. No other
  surface is touched.
