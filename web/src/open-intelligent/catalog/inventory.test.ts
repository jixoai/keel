// P1-3 (change keel-open-intelligent-plugin): the visible inventory is the
// single count source. A rail/terminal count that disagrees with the listed
// entries is a drift bug, not a display choice.
import { expect, test } from "nsh/test";
import {
  CATALOG_ENTRIES,
  CATALOG_SECTIONS,
  PORTED_ENTRIES,
  sectionCount,
  sectionEntries,
} from "./inventory";

test("catalog: every section count equals its visible entries", () => {
  let total = 0;
  for (const section of CATALOG_SECTIONS) {
    expect(sectionCount(section.id)).toBe(sectionEntries(section.id).length);
    total += sectionCount(section.id);
  }
  expect(total).toBe(CATALOG_ENTRIES.length);
  expect(CATALOG_ENTRIES.length).toBe(PORTED_ENTRIES.length + 3);
});

test("catalog: every entry appears once and every section is non-empty", () => {
  const names = CATALOG_ENTRIES.map((entry) => entry.name);
  expect(new Set(names).size).toBe(names.length);
  for (const section of CATALOG_SECTIONS) {
    expect(sectionCount(section.id)).toBeGreaterThan(0);
  }
});
