// Slice 1 smoke: the vendored Solid Glass layer renders through its barrel and
// its theme file is the stock one nsh loads (upstream brand, radii 14/11).
// The import gate is `scripts/solid-glass-imports.mjs`; this test is the render
// half of the same door.
import { setColorScheme, token } from "nsh";
import { expect, open, test } from "nsh/test";
import * as solidGlass from "./solid-glass";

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
  // `sg-v1.7.0` publishes the three layout entries and the generic kit: the
  // barrel must forward them, but this smoke only checks availability; the S2
  // shell migration consumes them later.
  expect(texts).toContain("appShell=function");
  expect(texts).toContain("nativeShell=function");
  expect(texts).toContain("unifiedShell=function");
  expect(texts).toContain("button=function");
  expect(texts).toContain("badge=function");
  expect(texts).toContain("sgVersion=1.7.0");
  setColorScheme("dark");
});

test("TUI: the Solid Glass barrel forwards the upstream public export surface", () => {
  // `export *` mirrors the upstream public index, so version metadata, the AI
  // kit and the effects kit are transitively available through Keel's barrel.
  // Assert one representative per group (not an exhaustive name list) so a
  // dropped public re-export fails without tying the test to every upstream
  // symbol.
  expect(typeof solidGlass.SG_VERSION).toBe("string");
  expect(solidGlass.SG_RELEASE).toBe(`sg-v${solidGlass.SG_VERSION}`);
  expect(typeof solidGlass.SG_RELEASES_URL).toBe("string");
  expect(typeof solidGlass.Bubble).toBe("function");
  expect(typeof solidGlass.Aurora).toBe("function");
});
