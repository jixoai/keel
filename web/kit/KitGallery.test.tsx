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
  expect(app.shows("id:sg-shell-fill")).toBe(true);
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

test("TUI: inventory counts appear once (status dock only; no subtitle or summary copy)", async () => {
  const app = await open("./KitGalleryHarness.tsx", { width: 1440, height: 900 });
  const counts = app.accessibility("id:kit-status-counts")?.name ?? "";
  const runtime = app.accessibility("id:kit-status-runtime")?.name ?? "";
  const summary = app.accessibility("id:kit-gallery-summary")?.name ?? "";
  // One source, one printed count: the status dock prints the inventory once,
  // the AppShell bar has no group-count subtitle, and the metadata card repeats
  // no count or runtime line. The card must still exist and carry its
  // barrel/state facts — removing it entirely cannot satisfy this test.
  expect(app.shows("id:kit-gallery-summary")).toBe(true);
  expect(summary).toContain("公共出口：web/src/ui/kit");
  expect(summary).toContain("状态：每组");
  expect(counts).toContain("组件清单");
  expect(counts).toContain("缺件 0");
  expect(runtime).toContain("公开 runtime");
  expect(app.texts().filter((line) => line.startsWith("组件清单") || line.startsWith("组件 ")).length).toBe(1);
  expect(app.texts().filter((line) => line.includes("公开 runtime")).length).toBe(1);
  expect(app.shows("id:sg-shell-subtitle")).toBe(false);
  expect(summary.includes("组件清单")).toBe(false);
  expect(summary.includes("公开 runtime")).toBe(false);
});
