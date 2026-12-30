// Board Filters' close path (Slice 5 P2): every close remembers the query the
// sheet held, so the overlay's own history pop cannot revert a filter chosen
// inside it. The page's Escape used to set `filterSheetOpen` directly and skip
// this, which made Escape differ from Done.
import { expect, test } from "nsh/test";
import type { BoardQuery } from "../../data/board";
import { filterCloseQuery, filterSheet, requestFilterSheetClose, takeFilterCloseQuery } from "./state";

const query = (archived: boolean): BoardQuery => ({
  state: "all",
  channel: "work",
  labelKey: "",
  labelValue: "",
  owner: "",
  for: "all",
  archived,
  project: "",
});

test("Filters close remembers the query exactly once", () => {
  filterSheet.show();
  filterCloseQuery.set(null);
  requestFilterSheetClose(query(true));
  expect(filterSheet.open()).toBe(false);
  expect(takeFilterCloseQuery()).toEqual(query(true));
  expect(takeFilterCloseQuery()).toBeNull();
});

test("a second close signal cannot overwrite the first query", () => {
  filterSheet.show();
  filterCloseQuery.set(null);
  requestFilterSheetClose(query(true));
  // The native sheet can report a second close after its history pop already
  // reverted the address; that value must not replace the kept one.
  requestFilterSheetClose(query(false));
  expect(takeFilterCloseQuery()).toEqual(query(true));
});
