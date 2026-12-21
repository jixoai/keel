// The gallery's own TUI test: the same KitGallery.tsx on NSH's terminal host.
//
// It asserts the one thing the door promises at every stage of the kit's
// landing: every manifest entry is on the page, either rendered by a real
// component or marked with its own placeholder ("missing: <name>" /
// "compound: <name>"). The web side of the same assertion is the gate's
// three-viewport text check (scripts/kit-gate.sh).
import { expect, open, test } from "nsh/test";
import { KIT_MANIFEST } from "./kit-manifest";

test("TUI: gallery renders the grid and every manifest entry is accounted for", async () => {
  // No mode defaults to the ComponentsPreview single-item surface; `?mode=kit` is the historical gallery contract.
  const app = await open("./KitGalleryHarness.tsx");
  const page = app.texts().join("\n");
  expect(page).toContain("Keel UI Kit Gallery");
  // S2-D: KitGallery owns exactly one full-bleed sg AppShell (no NativeShell
  // wrapper, no outer shell scroll; the gallery's own Scroll is the only one).
  expect(app.count("id:sg-shell")).toBe(1);
  expect(app.shows("id:sg-shell-fullbleed")).toBe(true);
  expect(app.shows("id:sg-shell-scroll")).toBe(false);
  expect(app.shows("id:kit-gallery-scroll")).toBe(true);
  expect(app.shows("id:native-shell")).toBe(false);
  // The rail carries the six KIT_GROUPS and the status dock the counts.
  for (const label of ["C1 · 基础件", "C2 · 表单件", "C3 · 容器件", "C4 · 浮层与导航", "C5 · 布局原语", "L · 布局块"]) expect(page).toContain(label);
  expect(app.shows("id:kit-status-counts")).toBe(true);
  expect(app.shows("id:kit-status-runtime")).toBe(true);
  for (const entry of KIT_MANIFEST) {
    const accounted =
      page.includes(entry.name) ||
      page.includes(`missing: ${entry.name}`) ||
      page.includes(`compound: ${entry.name}`);
    expect(`${entry.name}: ${accounted}`).toContain("true");
  }
});
