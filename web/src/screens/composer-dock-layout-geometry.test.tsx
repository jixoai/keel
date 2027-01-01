// Headless pixel geometry for the composer dock controls' adaptive layout
// (issue #775). The TUI lays out terminal cells and has no pixel rectangles;
// these cases run headless where `layout()` reports real boxes, and they
// report as skipped on the terminal grid instead of passing vacuously.
//
// Before #775 (base 308ad37c6) every case below fails on the old one-row
// layout: a `flex:1` void pushed the fixed 150 px context readout and the
// access mode to the right edge (a 460+ px empty gap at 1024/1280), the
// context block's two rows split its facts across unrelated lines, and at
// 320/390/768 the widest access label (完全访问) overflowed the composer.
//
//   cd web && nsh test src/screens/composer-dock-layout-geometry.test.tsx
import { expect, open, test } from "nsh/test";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;

/** The fixture `发布准备周报` session through the real App shell at a window
 * width (the composer width is measured inside the shell: 390→334, 480→424,
 * 768→289 two-pane, 1024→479, 1280→735). */
async function openFixtureComposer(width: number, height: number) {
  const app = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions", { timeout: 90_000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布准备周报", { timeout: 90_000 });
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-dock-controls", { timeout: 60_000 });
  await app.waitFor("id:composer-context-meter", { timeout: 30_000 });
  return app;
}

/** Every dock control stays inside the composer shell, unclipped, with no
 * horizontal overflow of the page. */
function expectInsideComposer(app: Awaited<ReturnType<typeof openFixtureComposer>>) {
  const composer = app.layout("id:composer-surface");
  expect(composer).toBeDefined();
  expect(app.layout("id:composer-dock-controls")).toBeDefined();
  for (const id of ["composer-model-chip", "composer-context", "composer-access-mode", "composer-context-meter"]) {
    const box = app.layout(`id:${id}`);
    expect(box).toBeDefined();
    expect(box!.hidden).toBe(false);
    expect(box!.clipped).toBe(false);
    expect(box!.x).toBeGreaterThanOrEqual(composer!.x - 1);
    expect(right(box!)).toBeLessThanOrEqual(right(composer!) + 1);
    expect(box!.y).toBeGreaterThanOrEqual(composer!.y - 1);
    expect(bottom(box!)).toBeLessThanOrEqual(bottom(composer!) + 1);
  }
  const shell = app.layout("id:native-shell");
  expect(shell).toBeDefined();
  expect(shell!.width).toBeLessThanOrEqual(1280 + 1);
  return composer!;
}

/** The controls never overlap each other horizontally at the same height. */
function expectNoOverlap(
  app: Awaited<ReturnType<typeof openFixtureComposer>>,
  a: string,
  b: string,
) {
  const one = app.layout(`id:${a}`);
  const two = app.layout(`id:${b}`);
  expect(one).toBeDefined();
  expect(two).toBeDefined();
  const sameBand = one!.y < bottom(two!) - 1 && two!.y < bottom(one!) - 1;
  if (sameBand) {
    expect(right(one!)).toBeLessThanOrEqual(two!.x + 1);
  }
}

pixelTest("HEADLESS: 390 narrow composer keeps one 44px dock row, no overlap, and 完全访问 fits", async () => {
  const app = await openFixtureComposer(390, 844);
  const composer = expectInsideComposer(app);
  const controls = app.layout("id:composer-dock-controls")!;
  // Narrow (< 380 composer width) stays one compact row that clears touch.
  expect(controls.height).toBeLessThanOrEqual(44);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  expect(model.height).toBeGreaterThanOrEqual(44);
  expect(access.height).toBeGreaterThanOrEqual(44);
  // All three controls share the band.
  const sameBand = (one: typeof model, two: typeof model) => one.y < bottom(two) - 1 && two.y < bottom(one) - 1;
  expect(sameBand(model, context)).toBe(true);
  expect(sameBand(context, access)).toBe(true);
  expectNoOverlap(app, "composer-model-chip", "composer-context");
  expectNoOverlap(app, "composer-context", "composer-access-mode");
  // The gap between neighbours is the row gap, never a void: the context
  // block fills the space between the model control and the access mode.
  expect(context.x - right(model)).toBeLessThanOrEqual(8);
  expect(access.x - right(context)).toBeLessThanOrEqual(8);
  // The context keeps its two stacked lines at 390: value + percent share the
  // first line and meter + remaining the second.
  const value = app.layout("id:composer-context-value")!;
  const percent = app.layout("id:composer-context-percent")!;
  const meter = app.layout("id:composer-context-meter")!;
  const remaining = app.layout("id:composer-context-remaining")!;
  expect(percent.x).toBeGreaterThan(right(value) - 1);
  expect(Math.abs(percent.y - value.y)).toBeLessThanOrEqual(4);
  expect(remaining.y).toBeGreaterThanOrEqual(value.y);
  expect(right(remaining)).toBeLessThanOrEqual(right(context) + 1);
  expect(percent.x).toBeGreaterThan(right(value) - 1);
  // Widest access label still fits the narrow row inside the composer.
  await app.press("id:composer-access-mode");
  await app.waitFor("id:composer-access-mode-full", { timeout: 15_000 });
  await app.press("id:composer-access-mode-full");
  await app.waitFor("text:完全访问", { timeout: 15_000 });
  const full = app.layout("id:composer-access-mode")!;
  expect(right(full)).toBeLessThanOrEqual(right(composer) + 1);
  expect(right(full)).toBeLessThanOrEqual(right(controls) + 1);
  expect(app.layout("id:composer-context")!.x).toBeGreaterThan(right(model));
  expectNoOverlap(app, "composer-context", "composer-access-mode");
}, 120_000);

pixelTest("HEADLESS: 768 two-pane narrow composer (289px) stays one dock row without overflow", async () => {
  const app = await openFixtureComposer(768, 900);
  const composer = expectInsideComposer(app);
  const controls = app.layout("id:composer-dock-controls")!;
  expect(controls.height).toBeLessThanOrEqual(44);
  expect(composer.width).toBeLessThanOrEqual(320);
  expectNoOverlap(app, "composer-model-chip", "composer-context");
  expectNoOverlap(app, "composer-context", "composer-access-mode");
  // The context fills between them: no right-edge pile-up.
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  expect(context.x - right(model)).toBeLessThanOrEqual(8);
  expect(access.x - right(context)).toBeLessThanOrEqual(8);
}, 120_000);

pixelTest("HEADLESS: 480 mid composer uses two rows — model + access above, inline usage line below", async () => {
  const app = await openFixtureComposer(480, 900);
  const composer = expectInsideComposer(app);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  const rowTop = app.layout("id:composer-dock-row-top")!;
  // Row 1: model left, access right, same band.
  expect(model.y < bottom(access) - 1 && access.y < bottom(model) - 1).toBe(true);
  expect(model.x).toBeLessThan(composer.x + composer.width / 2);
  expect(right(access)).toBeLessThanOrEqual(right(composer) + 1);
  // Row 2: the context block below row 1, full width.
  expect(context.y).toBeGreaterThanOrEqual(bottom(rowTop) - 1);
  expect(context.x).toBeLessThanOrEqual(composer.x + 20);
  expect(right(context)).toBeGreaterThanOrEqual(right(composer) - 20);
  // Inline usage line: value, meter, percent and remaining share ONE line
  // (value and remaining vertically overlapping, meter between them).
  const value = app.layout("id:composer-context-value")!;
  const percent = app.layout("id:composer-context-percent")!;
  const meter = app.layout("id:composer-context-meter")!;
  const remaining = app.layout("id:composer-context-remaining")!;
  expect(value.y < bottom(remaining) - 1 && remaining.y < bottom(value) - 1).toBe(true);
  expect(percent.y < bottom(remaining) - 1 && remaining.y < bottom(percent) - 1).toBe(true);
  expect(percent.x).toBeLessThan(remaining.x);
  expect(meter.x).toBeGreaterThanOrEqual(right(value) - 1);
  expect(right(meter)).toBeLessThanOrEqual(percent.x + 1);
  expect(meter.width).toBeGreaterThan(60);
  // No overlap between rows and no page overflow.
  expect(bottom(rowTop)).toBeLessThanOrEqual(context.y + 1);
  const shell = app.layout("id:native-shell")!;
  expect(shell.width).toBeLessThanOrEqual(481);
}, 120_000);

pixelTest("HEADLESS: 1024 mid composer has no void — the usage line spans the dock width", async () => {
  const app = await openFixtureComposer(1024, 900);
  expectInsideComposer(app);
  const composer = app.layout("id:composer-surface")!;
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  // Mid tier: two rows (model + access above, context below), so there is no
  // horizontal model→context gap at all.
  expect(model.y < bottom(access) - 1 && access.y < bottom(model) - 1).toBe(true);
  expect(context.y).toBeGreaterThan(bottom(model) - 1);
  expect(context.x).toBeLessThanOrEqual(composer.x + 20);
  expect(right(context)).toBeGreaterThanOrEqual(right(composer) - 20);
  // Old layout's symptom gone: no empty horizontal span larger than 16 px
  // between the model and the context block on the same row.
  const sameRowVoid = context.y < bottom(model) - 1 ? context.x - right(model) : 0;
  expect(sameRowVoid).toBeLessThanOrEqual(16);
}, 120_000);

pixelTest("HEADLESS: 1280 wide composer is one balanced row — model left, inline usage fills, access right", async () => {
  const app = await openFixtureComposer(1280, 900);
  const composer = expectInsideComposer(app);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  const controls = app.layout("id:composer-dock-controls")!;
  // One row: all three share the band.
  const sameBand = (one: typeof model, two: typeof model) => one.y < bottom(two) - 1 && two.y < bottom(one) - 1;
  expect(sameBand(model, context)).toBe(true);
  expect(sameBand(context, access)).toBe(true);
  expect(controls.height).toBeLessThanOrEqual(32);
  expectNoOverlap(app, "composer-model-chip", "composer-context");
  expectNoOverlap(app, "composer-context", "composer-access-mode");
  // The old void: model right edge at 736, context left at 1017 → 281 px empty
  // span. Now the context block fills from the model's edge (<= 12 px gap).
  expect(context.x - right(model)).toBeLessThanOrEqual(12);
  expect(access.x - right(context)).toBeLessThanOrEqual(12);
  // The inline line: value, meter, percent and remaining adjacent on one line.
  const value = app.layout("id:composer-context-value")!;
  const percent = app.layout("id:composer-context-percent")!;
  const meter = app.layout("id:composer-context-meter")!;
  const remaining = app.layout("id:composer-context-remaining")!;
  expect(value.y < bottom(remaining) - 1 && remaining.y < bottom(value) - 1).toBe(true);
  expect(meter.x).toBeGreaterThanOrEqual(right(value) - 1);
  expect(right(meter)).toBeLessThanOrEqual(percent.x + 1);
  expect(percent.x).toBeLessThan(remaining.x);
  expect(meter.width).toBeGreaterThan(100);
  // Right edge stays inside the composer.
  expect(right(access)).toBeLessThanOrEqual(right(composer) + 1);
  expect(right(controls)).toBeLessThanOrEqual(right(composer) + 1);
}, 120_000);
