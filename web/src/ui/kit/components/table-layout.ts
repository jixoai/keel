// The table column template's pure layout contract — issue #94 / #103.
//
// NSH does not render CSS grid boxes: `display: "grid"` + `gridTemplateColumns`
// are layout *inputs*, and the engine lays every child out as an absolutely
// positioned box. That is why the geometry test must read the rendered boxes
// (`app.layout`) or the packaged page, not `getComputedStyle(...).display`.
//
// The contract this module pins:
//   - a row with a template receives the one track list the Table declared;
//   - a cell in template mode carries no `flex`/`width` of its own;
//   - `columns` and a cell `width` are mutually exclusive (a silent ignore is
//     how issue #94's header/body drift went unnoticed);
//   - the template's track count and the row's direct cell count agree.
import type { JSX, ViewStyle } from "nsh";

/** Split a track list at top-level whitespace, keeping `minmax(0, 1fr)` whole. */
const topLevelTracks = (template: string): string[] | null => {
  const tokens: string[] = [];
  let depth = 0;
  let start = 0;
  for (let index = 0; index < template.length; index += 1) {
    const char = template[index];
    if (char === "(" || char === "[") depth += 1;
    else if (char === ")" || char === "]") depth -= 1;
    else if (depth === 0 && /\s/.test(char)) {
      if (index > start) tokens.push(template.slice(start, index));
      start = index + 1;
    }
  }
  if (start < template.length) tokens.push(template.slice(start));
  return depth === 0 ? tokens : null;
};

/** How many columns a track list declares, or `null` when the syntax is not
 * countable statically (`repeat(auto-fill, …)`, line names). `repeat(3, 1fr)`
 * expands; `minmax(0, 1fr)` is one track. */
export const tableTrackCount = (template: string): number | null => {
  const tokens = topLevelTracks(template);
  if (tokens === null) return null;
  let count = 0;
  for (const token of tokens) {
    if (token.startsWith("[")) return null;
    if (token.startsWith("repeat(")) {
      const repeat = /^repeat\(\s*(\d+)\s*,([\s\S]*)\)$/.exec(token);
      if (!repeat) return null;
      const inner = tableTrackCount(repeat[2]);
      if (inner === null) return null;
      count += Number(repeat[1]) * inner;
    } else {
      count += 1;
    }
  }
  return count;
};

/** The row's direct cells. A function child is lazy content the component
 * cannot count until it renders, so it skips the check instead of guessing. */
export const tableCellCount = (children: JSX.Element): number | null => {
  if (children === null || children === undefined || children === false) return 0;
  if (Array.isArray(children)) {
    let count = 0;
    for (const child of children) {
      const part = tableCellCount(child);
      if (part === null) return null;
      count += part;
    }
    return count;
  }
  if (typeof children === "function") return null;
  return 1;
};

/** A template table fails at its first render when the declared tracks and the
 * row's cells disagree: a silent mismatch is exactly the drift #94 reported. */
export const assertTemplateFitsRow = (columns: string | null, children: JSX.Element, row: string): void => {
  if (columns === null) return;
  const tracks = tableTrackCount(columns);
  const cells = tableCellCount(children);
  if (tracks !== null && cells !== null && tracks !== cells) {
    throw new Error(
      `${row}: <Table columns="${columns}"> declares ${tracks} track(s) but the row has ${cells} cell(s); ` +
        "add the missing track or cell so every row lays out on the one template.",
    );
  }
};

/** A template table owns every column width. A cell `width` beside `columns`
 * used to be silently ignored; that is a programming error, not a fallback. */
export const assertCellWidth = (columns: string | null, width: number | `${number}%` | undefined, cell: string): void => {
  if (columns !== null && width !== undefined) {
    throw new Error(
      `${cell}: width={${String(width)}} is ignored inside a <Table columns="…">; ` +
        "declare the track on the Table and remove the cell width.",
    );
  }
};

/** The row's layout input. Without a template the legacy flex row remains: a
 * cell without `width` shares the row's room. */
export const tableRowLayout = (columns: string | null): ViewStyle =>
  columns === null
    ? { flexDirection: "row" }
    : { display: "grid", gridTemplateColumns: columns };

/** A cell in template mode must not impose its own width. NSH's grid engine
 * resolves the tracks without CSS grid's `min-width: auto` item minimum; the
 * packaged 1024/1280/1440 geometry is identical with or without an explicit
 * `minWidth: 0`, so the cell carries no style and the template owns the box. */
export const tableCellLayout = (
  columns: string | null,
  width: number | `${number}%` | undefined,
  cell: string,
): ViewStyle => {
  assertCellWidth(columns, width, cell);
  return columns === null ? { flex: width === undefined ? 1 : undefined, width } : {};
};
