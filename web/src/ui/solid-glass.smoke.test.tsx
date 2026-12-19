// Slice 1 smoke: the vendored Solid Glass layer renders through its barrel and
// its theme file is the stock one nsh loads (upstream brand, radii 14/11).
// The import gate is `scripts/solid-glass-imports.mjs`; this test is the render
// half of the same door.
import { setColorScheme, token } from "nsh";
import { expect, open, test } from "nsh/test";

const STOCK_BRAND = { light: "#2eb184", dark: "#54d2a4" } as const;

const brandOf = (scheme: "light" | "dark") => {
  setColorScheme(scheme);
  return String(token("brand")).replace(/ff$/, "");
};

test("TUI: vendored Solid Glass renders through the barrel and loads the stock theme in both schemes", async () => {
  // Scheme coverage is asserted through token(), the same read the harness does.
  // A single default-scheme render cannot pass this: each scheme is checked.
  expect(brandOf("light")).toBe(STOCK_BRAND.light);
  expect(brandOf("dark")).toBe(STOCK_BRAND.dark);
  expect(STOCK_BRAND.light).not.toBe(STOCK_BRAND.dark);

  setColorScheme("dark");
  const app = await open("./solid-glass.smoke.harness.tsx", { colorScheme: "dark" });
  const texts = app.texts();
  expect(texts).toContain("solid-glass smoke");
  expect(texts).toContain("Solid Glass Btn");
  // Stock Solid Glass dark brand; nsh normalises to 8-digit hex, so accept both.
  const brand = texts.find((text) => text.startsWith("brand="));
  expect([STOCK_BRAND.dark, `${STOCK_BRAND.dark}ff`].some((hex) => brand === `brand=${hex}`)).toBe(true);
  // Solid Glass's own radii (14 card / 11 control).
  expect(texts.find((text) => text.startsWith("radii="))).toBe("radii=14/11");
  // `sg-v1.4.0` publishes both layout entries and the generic kit: the barrel
  // must forward them, but this slice does not render or replace the shell
  // (slice 3) or migrate components (slice 2).
  expect(texts).toContain("appShell=function");
  expect(texts).toContain("nativeShell=function");
  expect(texts).toContain("button=function");
  expect(texts).toContain("badge=function");
  expect(texts).toContain("sgVersion=1.4.0");
  setColorScheme("dark");
});
