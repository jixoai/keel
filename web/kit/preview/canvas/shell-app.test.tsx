// S2-D #528: `?mode=shell` is the separate preview-only ShellCanvasApp entry
// (web/kit/preview/canvas/shell/App.tsx → ShellCanvasApp → ShellPreview). It is
// not re-skinned and never claims the sg AppShell; this pins that boundary.
import { expect, open, test } from "nsh/test";

test("TUI: ?mode=shell stays the preview-only ShellPreview, never an sg or product shell", async () => {
  const app = await open("./shell/App.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:shell-app-root");
  expect(app.shows("id:shell-preview")).toBe(true);
  expect(app.shows("id:sg-shell")).toBe(false);
  expect(app.shows("id:native-shell")).toBe(false);
});

test("TUI: 390 shell preview stacks list rows instead of one-character columns", async () => {
  const app = await open("./shell/App.tsx", { width: 390, height: 844 });
  await app.waitFor("id:list-preview-row-select-anchor");
  // The narrow ListPreview row (measured container width < 520px) stacks the
  // checkbox row above the avatar/copy/status row. A single-row layout cannot
  // satisfy the stacked structure below: per-row heights near 73-80px and the
  // second row's checkbox+copy y-order, plus the row fills the content width.
  const row = app.layout("id:list-preview-row-select-anchor");
  expect(row).not.toBeNull();
  expect(row!.width).toBeGreaterThan(300);
  expect(row!.height).toBeGreaterThan(60);
  const row2 = app.layout("id:list-preview-row-presentation-review");
  expect(row2).not.toBeNull();
  expect(row2!.y).toBeGreaterThan(row!.y + row!.height - 1);
  // The stacked layout keeps the full row height for every row (not a single
  // 43px line): the 390 shell preview renders stacked rows.
  const rows = ["select-anchor", "presentation-review", "preview-build"].map((id) => {
    const box = app.layout(`id:list-preview-row-${id}`);
    if (!box) throw new Error(`no layout for list-preview-row-${id}`);
    return box;
  });
  expect(rows.every((box) => box.height >= 60 && box.height <= 120)).toBe(true);
  expect(rows.every((box) => box.width >= 300)).toBe(true);
  expect(rows[1].y).toBeGreaterThanOrEqual(rows[0].y + rows[0].height - 1);
  expect(rows[2].y).toBeGreaterThanOrEqual(rows[1].y + rows[1].height - 1);
  expect(app.shows("text:修复 Select 弹层锚定")).toBe(true);
});
