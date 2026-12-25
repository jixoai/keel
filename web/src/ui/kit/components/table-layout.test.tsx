// The table column template's mechanism test — issue #94 / #103.
//
// The TUI engine lays six equal cells out, so a flex table and a template
// table both look aligned there; the packaged web page is where the 221px
// drift appears. This file pins the mechanism instead of the symptom:
// the row receives the declared track list, a template cell carries no flex or
// width, a cell width beside `columns` throws, and a track/cell-count mismatch
// throws. `scripts/table-columns.mjs` pins that the components and the five
// screens actually call these helpers.
import { expect, test } from "nsh/test";
import {
  assertTemplateFitsRow,
  tableCellCount,
  tableCellLayout,
  tableRowLayout,
  tableTrackCount,
} from "./table-layout";

test("模板表：表头行/数据行收到同一条轨道，单元格不再自带宽", () => {
  const columns = "minmax(0, 1fr) 150px 86px 170px 136px 110px";
  expect(tableRowLayout(columns)).toEqual({ display: "grid", gridTemplateColumns: columns });
  expect(tableRowLayout(null)).toEqual({ flexDirection: "row" });

  // The template owns the width; a template cell carries no style at all.
  // NSH does not widen an `fr` track from a child's min-content (packaged
  // 1024/1280/1440 geometry is identical with or without `minWidth: 0`).
  expect(tableCellLayout(columns, undefined, "Th")).toEqual({});
  expect(tableCellLayout(columns, undefined, "Td")).toEqual({});

  // The legacy flex fallback still carries the old per-cell width.
  expect(tableCellLayout(null, undefined, "Th")).toEqual({ flex: 1, width: undefined });
  expect(tableCellLayout(null, 150, "Td")).toEqual({ flex: undefined, width: 150 });
});

test("模板表：columns 与单元格 width 互斥，轨道数必须等于单元格数", () => {
  expect(() => tableCellLayout("minmax(0, 1fr) 150px", 150, "Th")).toThrow(/width=\{150\}.*ignored/);
  expect(() => tableCellLayout("minmax(0, 1fr) 150px", "26%", "Td")).toThrow(/width=\{26%\}/);

  expect(tableTrackCount("minmax(0, 1fr) 150px 86px 170px 136px 110px")).toBe(6);
  expect(tableTrackCount("repeat(3, 1fr)")).toBe(3);
  expect(tableTrackCount("110px minmax(0, 1fr) 120px 150px 130px")).toBe(5);
  expect(tableTrackCount("repeat(auto-fill, minmax(120px, 1fr))")).toBe(null);
  expect(tableTrackCount("[full-start] 1fr [content-start] 2fr")).toBe(null);

  expect(tableCellCount([null, undefined, false])).toBe(0);
  expect(tableCellCount(["a", "b", "c"])).toBe(3);
  expect(tableCellCount(() => null)).toBe(null);

  expect(() => assertTemplateFitsRow("minmax(0, 1fr) 150px", ["a", "b"], "TableHeaderRow")).not.toThrow();
  expect(() => assertTemplateFitsRow("minmax(0, 1fr) 150px", ["a"], "TableBodyRow")).toThrow(/2 track\(s\).*1 cell\(s\)/);
  expect(() => assertTemplateFitsRow(null, ["a"], "TableBodyRow")).not.toThrow();
});
