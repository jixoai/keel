// Slice 1 smoke: the vendored Solid Glass layer renders through its barrel and
// its theme file is the stock one nsh loads (upstream brand, radii 14/11).
// The import gate is `scripts/solid-glass-imports.mjs`; this test is the render
// half of the same door.
import { expect, open, test } from "nsh/test";

test("TUI: vendored Solid Glass renders through the barrel and loads the stock theme", async () => {
  const app = await open("./solid-glass.smoke.harness.tsx");
  const texts = app.texts();
  expect(texts).toContain("solid-glass smoke");
  expect(texts).toContain("Solid Glass Btn");
  // Stock Solid Glass brand: oklch(0.68 0.13 165) light,
  // oklch(0.78 0.13 166) dark. No Keel override remains.
  const brand = texts.find((text) => text.startsWith("brand="));
  // nsh normalises some CSS colours to 8-digit hex, so accept the alpha suffix.
  expect(["#2eb184", "#54d2a4"].some((hex) => brand === `brand=${hex}` || brand === `brand=${hex}ff`)).toBe(true);
  // Solid Glass's own radii (14 card / 11 control).
  expect(texts.find((text) => text.startsWith("radii="))).toBe("radii=14/11");
  // `sg-v1.2.0` publishes both layout entries and the generic kit: the barrel
  // must forward them, but this slice does not render or replace the shell
  // (slice 3) or migrate components (slice 2).
  expect(texts).toContain("appShell=function");
  expect(texts).toContain("nativeShell=function");
  expect(texts).toContain("button=function");
  expect(texts).toContain("badge=function");
});
