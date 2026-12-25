// Equivalence guard for the consumer theme: web/theme.solid-glass.json must be
// the pinned nsh-solid-glass theme plus only the four non-color technical
// tokens. Any Keel color override or extra color key fails here.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const stock = JSON.parse(readFileSync(resolve(ROOT, "third_party/nsh-solid-glass/theme/solid-glass.json"), "utf8")).cssVars;
const theme = JSON.parse(readFileSync(resolve(ROOT, "web/theme.solid-glass.json"), "utf8")).cssVars;
const ALLOWED_EXTRA_THEME = ["font-mono", "font-sans", "radius-card", "radius-pill"];

test("the consumer theme is the pinned Solid Glass cssVars plus technical tokens only", () => {
  for (const scheme of ["light", "dark"]) {
    assert.deepEqual(
      Object.keys(theme[scheme]).sort(),
      Object.keys(stock[scheme]).sort(),
      `${scheme} key set differs from the pinned tag`,
    );
    for (const key of Object.keys(stock[scheme])) {
      assert.equal(theme[scheme][key], stock[scheme][key], `${scheme}.${key} is not the stock value`);
    }
  }
  const extra = Object.keys(theme.theme)
    .filter((key) => !(key in stock.theme))
    .sort();
  assert.deepEqual(extra, ALLOWED_EXTRA_THEME, "unexpected cssVars.theme key");
  for (const key of Object.keys(stock.theme)) {
    assert.equal(theme.theme[key], stock.theme[key], `theme.${key} is not the stock value`);
  }
  assert.equal(JSON.stringify(theme).includes("#286247"), false, "old Keel hex remains");
  assert.equal(JSON.stringify(theme).includes("#b5d8bf"), false, "old Keel hex remains");
});
