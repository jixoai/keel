// Turn ordinal header detail (jixoai/keel#687 review): the assistant header
// prints `#N` only for a positive session ordinal. Assistant-only continuation
// turns and extra implicit segments carry a non-positive (non-session) value
// and must omit the detail instead of rendering `#-1`.
import { expect, test } from "nsh/test";
import { ordinalDetail } from "./messages";

test("ordinalDetail prints #N only for positive session ordinals", () => {
  expect(ordinalDetail(1)).toBe("#1");
  expect(ordinalDetail(501)).toBe("#501");
  // Non-session values (manual_compact / assistant-only continuation) omit the
  // detail entirely so the header never shows `#-1`.
  expect(ordinalDetail(-1)).toBeUndefined();
  expect(ordinalDetail(-2)).toBeUndefined();
  expect(ordinalDetail(0)).toBeUndefined();
});
