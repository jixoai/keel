// C3 · Table — shadcn/ui `Table` (+ Header / Body / Footer / Row / Head /
// Cell / Caption) on NSH's native table parts (the table/row/columnheader/cell
// roles screen readers hear are native).
//
// Props — Table
// | prop | type | default | notes |
// |---|---|---|---|
// | children | JSX.Element? | – | Header / Body / Footer / Caption |
// | accessibilityLabel | string? | – | what screen readers call the table |
// | bare | boolean? | false | no card shell (a table inside a card) |
// | testID | string? | – | `id:` selector for tests |
// | columns | string? | – | the one column template every row shares |
//
// Column template: pass `columns` a CSS track list (`"minmax(0, 1fr) 150px
// 86px"`) and the header and every body row lay their cells out on that same
// `gridTemplateColumns`. Each row is its own grid, but they resolve the same
// tracks against the same width, so the header labels sit over their data —
// the failure issue #94 measured (a flex row per row sizes each column from
// that row's own contents). Without `columns` the rows keep the flex
// convention (a cell without `width` shares the row's room); a table not yet
// on a template still uses that.
//
// Props — rows and cells: `children` (+ `style`); `TableHead` takes
// `width` and `align` (`start` / `center` / `end`), and so does a body cell,
// so a numeric column's header and its numbers share one edge. `width` is the
// flex fallback: a table that passes `columns` takes every cell's width from
// that template instead.
// `TableRow` hovers and stripes via `striped`.
//
// States: header/body/footer groups · hovered row · empty body (pass an
// `Empty`/text row from the app) · caption present. TUI: cells render as their
// own rows of text, in order.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { context, View } from "nsh";
import {
  Table as NativeTable,
  TableBody,
  TableCaption,
  TableCell,
  TableFooter,
  TableHead,
  TableHeader,
  TableRow,
} from "nsh/base";
import { color, radius, space, typeScale, weight } from "../tokens";
import { glassCard } from "./styles";

export { TableBody, TableCaption, TableCell, TableFooter, TableHead, TableHeader, TableRow };

/** The column template of the table around a row (`null`: the flex fallback).
 * A table passes it to its header row and every body row, so both resolve the
 * one track list instead of each row sizing itself from its own cells. */
const TableColumns = context<string | null>(null);

export function Table(props: {
  children?: JSX.Element;
  accessibilityLabel?: string;
  bare?: boolean;
  testID?: string;
  /** CSS grid tracks shared by the header and every body row, for example
   * `"minmax(0, 1fr) 150px 86px"`; see the column-template note above. Fixed
   * pixel tracks keep every column's width on all viewport sizes, while the
   * `fr` track takes the room that is left. */
  columns?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID}
      style={[
        props.bare
          ? {}
          : {
              borderRadius: radius.lg,
              ...glassCard(),
              overflow: "hidden",
            },
        props.style ?? null,
      ]}
    >
      <TableColumns.Provider value={props.columns ?? null}>
        <NativeTable accessibilityLabel={props.accessibilityLabel} style={{ flexDirection: "column" }}>
          {props.children}
        </NativeTable>
      </TableColumns.Provider>
    </View>
  );
}

/** The row's layout: grid on the shared template, or the flex fallback. */
const rowLayout = (columns: string | null): ViewStyle =>
  columns === null
    ? { flexDirection: "row" }
    : { display: "grid", gridTemplateColumns: columns };

/** The cell's own box: the template owns the width, so a grid cell only needs
 * `minWidth: 0` (a grid item's default `auto` would let min-content widen a
 * `fr` track and push the other columns off the template). */
const cellLayout = (columns: string | null, width: number | `${number}%` | undefined): ViewStyle =>
  columns === null ? { flex: width === undefined ? 1 : undefined, width } : { minWidth: 0 };

/** Which edge a header or cell's content sits on. */
export type CellAlign = "start" | "center" | "end";

const cellAlign = (align: CellAlign | undefined): "stretch" | "center" | "flex-end" =>
  align === "center" ? "center" : align === "end" ? "flex-end" : "stretch";

/** A styled header cell: quiet, small, medium weight. */
export function Th(props: {
  children?: JSX.Element;
  width?: number | `${number}%`;
  align?: CellAlign;
  style?: StyleProp<ViewStyle>;
}) {
  const columns = TableColumns();
  return (
    <TableHead style={[cellLayout(columns, props.width), props.style ?? null]}>
      <View style={{ height: 34, justifyContent: "center", alignItems: cellAlign(props.align), paddingHorizontal: space.lg }}>
        {props.children}
      </View>
    </TableHead>
  );
}

/** A styled body cell. */
export function Td(props: {
  children?: JSX.Element;
  width?: number | `${number}%`;
  align?: CellAlign;
  style?: StyleProp<ViewStyle>;
}) {
  const columns = TableColumns();
  return (
    <TableCell style={[cellLayout(columns, props.width), props.style ?? null]}>
      <View style={{ minHeight: 36, justifyContent: "center", alignItems: cellAlign(props.align), paddingHorizontal: space.lg }}>
        {props.children}
      </View>
    </TableCell>
  );
}

/** The standard table header row: a muted band with a bottom hairline. */
export function TableHeaderRow(props: { children?: JSX.Element; testID?: string }) {
  const columns = TableColumns();
  return (
    <TableHeader>
      <TableRow
        testID={props.testID}
        style={{
          ...rowLayout(columns),
          alignItems: "stretch",
          backgroundColor: color.muted,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        }}
      >
        {props.children}
      </TableRow>
    </TableHeader>
  );
}

/** A body row with the kit's hover and the row separator. Row-level presses are
 * not native on a table row: put the control in a cell (`Button`, `Link`,
 * `Checkbox`), which keeps the row's own role intact. */
export function TableBodyRow(props: { children?: JSX.Element; striped?: boolean; testID?: string }) {
  const columns = TableColumns();
  return (
    <TableRow
      testID={props.testID}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        ...rowLayout(columns),
        alignItems: "stretch",
        borderBottomWidth: 1,
        borderBottomColor: color.border,
        backgroundColor: props.striped ? color.hoverFaint : undefined,
      }}
    >
      {props.children}
    </TableRow>
  );
}
