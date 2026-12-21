// S2-D #528: the review modes own one sg AppShell as-is.
//
// - default preview: AppShell rail = PREVIEW_SECTIONS + 全部, activeId =
//   sectionFilter, onNavigate = selectSection; the page fills the content
//   region and owns its one Scroll (no outer `sg-shell-scroll`).
// - ?mode=canvas: the same shell, with ComponentsCanvas mounted inside; the
//   rail's section selection filters the canvas groups.
// - ?mode=kit: KitGallery is returned directly and owns its own AppShell (one
//   `sg-shell`, never a nested one).
import { expect, open, test } from "nsh/test";

const shell = (app: Awaited<ReturnType<typeof open>>) => ({
  shells: app.count("id:sg-shell"),
  fullBleed: app.shows("id:sg-shell-fullbleed"),
  outerScroll: app.shows("id:sg-shell-scroll"),
  native: app.shows("id:native-shell"),
});

test("TUI: default preview is one full-bleed AppShell around the review surface", async () => {
  const app = await open("./ComponentsPreviewHarness.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:sg-shell");
  expect(shell(app)).toEqual({ shells: 1, fullBleed: true, outerScroll: false, native: false });
  const page = app.texts().join("\n");
  expect(page).toContain("Components Preview");
  for (const label of ["全部", "Pages · 页面", "Composites · 复合组件", "Components · 组件"]) expect(page).toContain(label);
  expect(app.shows("id:preview-review-controls")).toBe(true);
  expect(app.shows("id:preview-status-coverage")).toBe(true);
  expect(app.shows("id:preview-status-exports")).toBe(true);

  // The rail is the section switch (onNavigate = selectSection); the content
  // keeps one shell and shows the section's first entry.
  await app.press("label:Pages · 页面");
  await app.waitFor("id:preview-entry-card-Conversation");
  expect(app.texts().join("\n")).toContain("Conversation · page · page");
  expect(shell(app)).toEqual({ shells: 1, fullBleed: true, outerScroll: false, native: false });
});

test("TUI: ?mode=canvas is one AppShell and the rail section filters the canvas groups", async () => {
  const app = await open("./ComponentsPreviewCanvasHarness.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:canvas-root");
  expect(shell(app)).toEqual({ shells: 1, fullBleed: true, outerScroll: false, native: false });
  expect(app.shows("id:canvas-group-jump-base")).toBe(true);
  expect(app.shows("id:canvas-group-jump-pages")).toBe(true);

  await app.press("label:Pages · 页面");
  await app.waitFor("id:canvas-group-jump-base", { state: "gone" });
  expect(app.shows("id:canvas-group-jump-pages")).toBe(true);
  expect(app.shows("id:canvas-group-jump-form")).toBe(false);
  expect(shell(app)).toEqual({ shells: 1, fullBleed: true, outerScroll: false, native: false });
});
