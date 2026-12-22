// C3 · Table — issue #528 S3 B3: the Keel column-template contract kept as a
// documented **business layout wrapper** over NSH's native table parts, with
// the non-bare frame now the pinned Solid Glass `Table` panel.
//
// Why a wrapper instead of a direct re-export (B3.6 spike result): sg's
// `Table` is a flex-row table (`TableHead`/`TableCell` take `width`/`flex`)
// and has no column-template tracks; sg's `DataTable` is a virtualized data
// grid (sorting/selection/resize/virtual rows) that no Keel call site uses or
// needs. Keel's five product tables share one `columns` track list
// (`"minmax(0, 1fr) 150px 86px"`), which sg cannot express without a per-row
// width injection that NSH's render tree cannot do (children may be `Each`/
// `If`). The wrapper keeps that one layout contract (`table-layout.ts`) and
// removes every Keel surface helper: the old `glassCard` frame is gone; a
// **non-bare** table renders sg's `Table` outer panel, while `bare` removes
// only that outer frame (a native `Table` wrapper) — the header band is sg's
// `TableHeader` in both forms. Body rows keep their hairline/hover/striped
// tokens as row layout (no sg override).
//
// `DataTable` direction (recorded for Owner, not adopted here): if Keel later
// needs sorting/selection/virtualization/pinned rows, migrate those tables to
// sg `DataTable` wholesale instead of extending this wrapper. No `bare`
// residual: `bare` stays a no-paint native table.
//
// Props — Table: `children`, `accessibilityLabel?`, `bare?`, `testID?`,
// `columns?` (`style` is wrapper layout only). Rows/cells: `TableHeaderRow`,
// `TableBodyRow` (`striped`), `Th`/`Td` (`width`, `align`); `TableBody` etc.
// re-export NSH's native parts.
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
import { Table as GlassTable, TableHeader as GlassTableHeader } from "../../solid-glass";
import { color, space } from "../tokens";
import { assertTemplateFitsRow, tableCellLayout, tableRowLayout } from "./table-layout";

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
  /** The NSH layout tracks shared by the header and every body row, for
   * example `"minmax(0, 1fr) 150px 86px"`; see the column-template note above.
   * Fixed pixel tracks keep every column's width on all viewport sizes, while
   * the `fr` track takes the room that is left. */
  columns?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const table = () => (
    <TableColumns.Provider value={props.columns ?? null}>
      {props.children}
    </TableColumns.Provider>
  );
  return (
    <View testID={props.testID} style={props.style}>
      {props.bare ? (
        <NativeTable accessibilityLabel={props.accessibilityLabel} style={{ flexDirection: "column" }}>
          {table()}
        </NativeTable>
      ) : (
        <GlassTable accessibilityLabel={props.accessibilityLabel}>{table()}</GlassTable>
      )}
    </View>
  );
}

/** Which edge a header or cell's content sits on. */
export type CellAlign = "start" | "center" | "end";

const cellAlign = (align: CellAlign | undefined): "stretch" | "center" | "flex-end" =>
  align === "center" ? "center" : align === "end" ? "flex-end" : "stretch";

/** A header cell: the template (or the flex fallback) owns its box; the
 * wrapper owns only the row height, padding and alignment. */
export function Th(props: {
  children?: JSX.Element;
  width?: number | `${number}%`;
  align?: CellAlign;
  style?: StyleProp<ViewStyle>;
}) {
  const columns = TableColumns();
  return (
    <TableHead style={[tableCellLayout(columns, props.width, "Th"), props.style ?? null]}>
      <View style={{ height: 34, justifyContent: "center", alignItems: cellAlign(props.align), paddingHorizontal: space.lg }}>
        {props.children}
      </View>
    </TableHead>
  );
}

/** A body cell: same template/flex contract as `Th`. */
export function Td(props: {
  children?: JSX.Element;
  width?: number | `${number}%`;
  align?: CellAlign;
  style?: StyleProp<ViewStyle>;
}) {
  const columns = TableColumns();
  return (
    <TableCell style={[tableCellLayout(columns, props.width, "Td"), props.style ?? null]}>
      <View style={{ minHeight: 36, justifyContent: "center", alignItems: cellAlign(props.align), paddingHorizontal: space.lg }}>
        {props.children}
      </View>
    </TableCell>
  );
}

/** The standard table header row: sg's quiet band with a bottom hairline over
 * the shared track list. */
export function TableHeaderRow(props: { children?: JSX.Element; testID?: string }) {
  const columns = TableColumns();
  assertTemplateFitsRow(columns, props.children, "TableHeaderRow");
  return (
    <GlassTableHeader>
      <TableRow testID={props.testID} style={{ ...tableRowLayout(columns), alignItems: "stretch" }}>
        {props.children}
      </TableRow>
    </GlassTableHeader>
  );
}

/** A body row with the kit's hover and the row separator. Row-level presses are
 * not native on a table row: put the control in a cell (`Button`, `Link`,
 * `Checkbox`), which keeps the row's own role intact. */
export function TableBodyRow(props: { children?: JSX.Element; striped?: boolean; testID?: string }) {
  const columns = TableColumns();
  assertTemplateFitsRow(columns, props.children, "TableBodyRow");
  return (
    <TableRow
      testID={props.testID}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        ...tableRowLayout(columns),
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
