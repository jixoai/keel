# Design: keel-search-panel

## 1. The surface is the command palette

The #178 screenshot shows a floating rounded card with a search icon, the
「会话」 section header, and session rows whose text draws over its neighbours.
That is the global command palette (Mod+K → `CommandPalette`), not the session
list's search: the session list is a sidebar column with a plain `Input` and no
search icon, and the message hits live under a 「消息结果」 header. Reproduced
at 390×844 with four sessions at the live server's 60-rune title limit
(`?fixture=1&longTitles=1`): each 28px row's label wraps to two lines and
overlaps the rows above and below — byte-for-byte the screenshot's failure.

## 2. One line per row, one height for the box and the content

The native command pins each virtualized row to the height in `itemStyle`. The
kit's `CommandRow` was unconstrained text in that box. A server title is the
first user message cut at 60 runes (`internal/sessiontitle`, `Limit = 60`), so
it is wider than a 560px card by design — the row must ellipsize, not grow.

- `numberOfLines: 1` + `textOverflow: "ellipsis"`, `flex: 1`, `minWidth: 0`.
- `lineHeight` = `round(typeScale.base × lineHeight.snug)` (19px) so the 17px
  text box sits on one optical line.
- Row height: `rowHeight.compact` (32) on a pointer layout, `touchTarget` (44)
  below 768. The native item and the drawn row read the same function.
- `command-row-<id>` test ids make the geometry assertable in TUI and browser
  evidence without scraping text.

## 3. One search surface

`glassField()` is the shell of a form field. Inside a search bar it became a
second fill + border + inset rim (the screenshot's grey pill). The bar keeps
one bottom rule, token padding and the prefix icon; the native input is
transparent, borderless, `flex: 1`, and takes the bar's height (32 pointer /
44 phone). The Dialog's inter-slot gap is cleared for the palette because a
palette has no header row: the bar starts at the card's top edge (1px border),
not 17px below it.

## 4. States

| state | face |
|---|---|
| idle | every group, first row highlighted |
| typing | native label + keyword filter, first match highlighted |
| results | the filtered rows, sections without a match gone |
| loading | catalog spinner in the search suffix + busy list; session rows stay |
| empty | kit `Empty` with a search disc and the query advice, compact padding |
| error | the 命令 group's disabled status row (catalog read failed) |

No new data path: the rows are still `paletteActions()`, one source for the
list and the handlers. The session list's own local filter and the 250ms
debounce around `sessionQueryAccess.search` are untouched.

## 5. Keyboard and touch

- autoFocus: the field owns the keys on open (existing native behavior).
- Up/Down: the native command moves the highlight; the kit's wash paints it
  because the web host does not carry projected focus states.
- Escape: with a query, the native command clears it; the next press reports
  cancel and closes. One press close needs an nsh change (documented in the
  palette's header) and is out of scope.
- Touch: at 390 the search field and every row are 44px; a row keeps its
  full-width press target.

## 6. Evidence

`scripts/search-panel-evidence.mjs` serves each packaged build, opens
`?fixture=1&longTitles=1`, presses Mod+K, types 「发」 (the screenshot's query)
and measures:

- card bounds inside the viewport and no document horizontal overflow;
- search field inside the card, focused, height ≥44 at 390 / ≥32 elsewhere;
- every row's height (32/44), its text box inside the row, and no row
  starting before its predecessor ends (the screenshot's overlap);
- one highlighted row; ArrowDown moves it, ArrowUp moves it back;
- empty state visible for a no-match query, field still focused;
- Escape clears the query, the second Escape closes (after the 350ms exit).

Both phases are recorded; the after phase must pass every gate. The report is
HTML generated from `report.json`, with a coverage matrix of the six states ×
four widths and `UNCOVERED=0` (a state not driven in a width is uncovered and
fails the report).
