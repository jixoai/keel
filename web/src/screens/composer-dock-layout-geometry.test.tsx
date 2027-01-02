// Headless pixel geometry for the composer dock controls' adaptive layout
// (issue #775). The TUI lays out terminal cells and has no pixel rectangles;
// these cases run headless where `layout()` reports real boxes, and they
// report as skipped on the terminal grid instead of passing vacuously.
//
// Before #775 (base 308ad37c6) the five #775 cases below failed on the old
// one-row layout: a `flex:1` void pushed the fixed 150 px context readout and
// the access mode to the right edge (a 460+ px empty gap at 1024/1280), the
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
 * width (the composer width is measured inside the shell: 320→264, 390→334,
 * 480→424, 768→289 two-pane, 1024→479, 1280→735). English keeps the fixture's
 * session title and only localizes the a11y label of its row. */
async function openFixtureComposer(width: number, height: number, locale: "zh-CN" | "en" = "zh-CN") {
  const label = locale === "en" ? "Open session 发布准备周报" : "打开会话 发布准备周报";
  const app = await open("../../App.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width,
    height,
    host: { params: { fixture: true } },
  });
  if (locale === "zh-CN") {
    await app.waitFor("id:work-mode-sessions", { timeout: 90_000 });
    await app.press("id:work-mode-sessions");
  } else {
    // The English work-mode tabs can be clipped in a narrow left column; the
    // session list may already be open (a wide layout or a settled 768 pane),
    // so only switch when the list is not showing.
    try {
      await app.waitFor(`label:${label}`, { timeout: 8_000 });
    } catch {
      await app.waitFor("id:work-mode-sessions", { timeout: 90_000 });
      if (!app.shows("id:session-list")) await app.press("id:work-mode-sessions >> nth=0");
    }
  }
  await app.waitFor(`label:${label}`, { timeout: 60_000 });
  await app.press(`label:${label}`);
  await app.waitFor("id:composer-dock-controls", { timeout: 60_000 });
  await app.waitFor("id:composer-context-meter", { timeout: 30_000 });
  return app;
}

/** Choose Full access in the access-mode menu. `waitFor("label:…")` watches
 * the trigger's accessible name, which stays the full mode label even when the
 * narrow dock shows its compact visible label ("Full"). */
async function chooseFullAccess(app: Awaited<ReturnType<typeof openFixtureComposer>>, locale: "zh-CN" | "en") {
  await app.press("id:composer-access-mode");
  await app.waitFor("id:composer-access-mode-full", { timeout: 15_000 });
  await app.press("id:composer-access-mode-full");
  await app.waitFor(locale === "en" ? "label:Access mode: Full access" : "label:访问模式：完全访问", { timeout: 15_000 });
}

/** Every dock control stays inside the composer shell, unclipped, and the
 * page does not overflow the requested window width. */
function expectInsideComposer(app: Awaited<ReturnType<typeof openFixtureComposer>>, width: number) {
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
  expect(shell!.width).toBeLessThanOrEqual(width + 1);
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

/** Two boxes share a horizontal row (their vertical bands overlap). */
function sameBand(one: { y: number; height: number }, two: { y: number; height: number }) {
  return one.y < bottom(two) - 1 && two.y < bottom(one) - 1;
}

pixelTest("HEADLESS: 390 narrow composer keeps one 44px dock row, no overlap, and 完全访问 fits", async () => {
  const app = await openFixtureComposer(390, 844);
  const composer = expectInsideComposer(app, 390);
  const controls = app.layout("id:composer-dock-controls")!;
  // Narrow (< 380 composer width) stays one compact row that clears touch.
  expect(controls.height).toBeLessThanOrEqual(44);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  expect(model.height).toBeGreaterThanOrEqual(44);
  expect(access.height).toBeGreaterThanOrEqual(44);
  // All three controls share the band.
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
  const composer = expectInsideComposer(app, 768);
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
  const composer = expectInsideComposer(app, 480);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  const rowTop = app.layout("id:composer-dock-row-top")!;
  // Row 1: model left, access right, same band.
  expect(sameBand(model, access)).toBe(true);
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
  expect(sameBand(value, remaining)).toBe(true);
  expect(sameBand(percent, remaining)).toBe(true);
  expect(percent.x).toBeLessThan(remaining.x);
  expect(meter.x).toBeGreaterThanOrEqual(right(value) - 1);
  expect(right(meter)).toBeLessThanOrEqual(percent.x + 1);
  expect(meter.width).toBeGreaterThan(60);
  // No overlap between rows and no page overflow.
  expect(bottom(rowTop)).toBeLessThanOrEqual(context.y + 1);
}, 120_000);

pixelTest("HEADLESS: 1024 mid composer has no void — the usage line spans the dock width", async () => {
  const app = await openFixtureComposer(1024, 900);
  expectInsideComposer(app, 1024);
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
  const composer = expectInsideComposer(app, 1280);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  const controls = app.layout("id:composer-dock-controls")!;
  // One row: all three share the band.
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
  expect(sameBand(value, remaining)).toBe(true);
  expect(meter.x).toBeGreaterThanOrEqual(right(value) - 1);
  expect(right(meter)).toBeLessThanOrEqual(percent.x + 1);
  expect(percent.x).toBeLessThan(remaining.x);
  expect(meter.width).toBeGreaterThan(100);
  // Right edge stays inside the composer.
  expect(right(access)).toBeLessThanOrEqual(right(composer) + 1);
  expect(right(controls)).toBeLessThanOrEqual(right(composer) + 1);
}, 120_000);

// ---------------------------------------------------------------------------
// English locale (issue #781, PR #780 follow-up)
//
// Before the fix the zh-CN-only geometry cases hid two en defects:
//   · 320 + Full access: the en label is 115 px in headless (106 browser), so
//     the stacked context block was only 71 px and "2%" (x 166..179) overlapped
//     the access button (x 164..279);
//   · the composer 380–384 mid boundary: row 1 needs model 237 + gap 8 +
//     access 115 = 360 px while the controls are only 354 px (6 px overflow).
// The after layout narrows to a compact Full label below a 300 px composer and
// keeps the whole 380–399 band on the fit-proven narrow tier (mid opens at
// 400 px with 14 px headroom). Measured negative control on the old layout
// (eabaec896 code, these same 6 new en cases): 3 of 6 fail — en 320 first
// fails on `expected "Full access" to be "Full"` (the compact label assertion
// below), en 380/384 fail on `expected 401 <= 396/400` (row 1 overflow); en
// 390 (composer 334, full label fits) and en 395/400 pass on the old layout.
// ---------------------------------------------------------------------------

pixelTest("HEADLESS: en 320 narrow composer with Full access keeps context, percent and access inside without overlap", async () => {
  const app = await openFixtureComposer(320, 844, "en");
  const composer = expectInsideComposer(app, 320);
  const controls = app.layout("id:composer-dock-controls")!;
  expect(controls.height).toBeLessThanOrEqual(44);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  // Narrow touch row: icon-only model and the access control clear 44 px.
  expect(model.height).toBeGreaterThanOrEqual(44);
  expect(access.height).toBeGreaterThanOrEqual(44);
  expect(model.width).toBeLessThanOrEqual(44);
  expect(sameBand(model, context)).toBe(true);
  expect(sameBand(context, access)).toBe(true);
  expectNoOverlap(app, "composer-model-chip", "composer-context");
  await chooseFullAccess(app, "en");
  expect(app.accessibility("id:composer-access-mode")?.label).toContain("Full access");
  // The context block fills between the model and the access control: no
  // overlap and no overflow into the control or past the composer.
  const fullAccess = app.layout("id:composer-access-mode")!;
  const fullContext = app.layout("id:composer-context")!;
  expectNoOverlap(app, "composer-model-chip", "composer-context");
  expectNoOverlap(app, "composer-context", "composer-access-mode");
  expect(fullContext.x - right(model)).toBeLessThanOrEqual(8);
  expect(fullAccess.x - right(fullContext)).toBeLessThanOrEqual(8);
  expect(right(fullAccess)).toBeLessThanOrEqual(right(controls) + 1);
  expect(right(fullAccess)).toBeLessThanOrEqual(right(composer) + 1);
  // The stacked facts stay together and inside the context block: value +
  // percent on the first line, meter + remaining on the second.
  const value = app.layout("id:composer-context-value")!;
  const percent = app.layout("id:composer-context-percent")!;
  const meter = app.layout("id:composer-context-meter")!;
  const remaining = app.layout("id:composer-context-remaining")!;
  expect(app.texts("id:composer-access-mode").join(" ")).toBe("Full");
  expect(value.hidden).toBe(false);
  expect(percent.hidden).toBe(false);
  expect(percent.x).toBeGreaterThan(right(value) - 1);
  expect(Math.abs(percent.y - value.y)).toBeLessThanOrEqual(4);
  expect(right(percent)).toBeLessThanOrEqual(right(fullContext) + 1);
  expect(percent.x).toBeGreaterThanOrEqual(fullContext.x - 1);
  expect(remaining.y).toBeGreaterThanOrEqual(value.y);
  expect(right(remaining)).toBeLessThanOrEqual(right(fullContext) + 1);
  expect(meter.width).toBeGreaterThan(20);
  // P3-4 (#781 review): the compact trigger shows "Full", but the accessible
  // name and the menu rows keep the full Owner-facing words "Full access".
  expect(app.texts("id:composer-access-mode").join(" ")).toBe("Full");
  await app.press("id:composer-access-mode");
  await app.waitFor("id:composer-access-mode-full", { timeout: 15_000 });
  expect(app.accessibility("id:composer-access-mode-full")?.label).toBe("Full access");
  expect(app.texts("id:composer-access-mode-full").join(" ")).toContain("Full access");
  expect(app.texts("id:composer-access-mode").join(" ")).toBe("Full");
  await app.keyboard.press("escape");
  await app.waitFor("id:composer-access-mode-full", { state: "gone", timeout: 10_000 });
  expect(app.texts("id:composer-access-mode").join(" ")).toBe("Full");
}, 120_000);

pixelTest("HEADLESS: en 390 narrow composer with Full access keeps one 44px row and the usage readout intact", async () => {
  const app = await openFixtureComposer(390, 844, "en");
  const composer = expectInsideComposer(app, 390);
  const controls = app.layout("id:composer-dock-controls")!;
  expect(controls.height).toBeLessThanOrEqual(44);
  const model = app.layout("id:composer-model-chip")!;
  const context = app.layout("id:composer-context")!;
  const access = app.layout("id:composer-access-mode")!;
  expect(model.height).toBeGreaterThanOrEqual(44);
  expect(access.height).toBeGreaterThanOrEqual(44);
  expect(sameBand(model, context)).toBe(true);
  expect(sameBand(context, access)).toBe(true);
  expectNoOverlap(app, "composer-model-chip", "composer-context");
  expectNoOverlap(app, "composer-context", "composer-access-mode");
  expect(context.x - right(model)).toBeLessThanOrEqual(8);
  expect(access.x - right(context)).toBeLessThanOrEqual(8);
  await chooseFullAccess(app, "en");
  expect(app.accessibility("id:composer-access-mode")?.label).toContain("Full access");
  // 390 has room for the full label (composer 334 >= compact threshold 300);
  // the visible trigger keeps the Owner-facing words.
  expect(app.texts("id:composer-access-mode").join(" ")).toContain("Full access");
  const fullAccess = app.layout("id:composer-access-mode")!;
  const fullContext = app.layout("id:composer-context")!;
  expectNoOverlap(app, "composer-context", "composer-access-mode");
  expect(right(fullAccess)).toBeLessThanOrEqual(right(controls) + 1);
  expect(right(fullAccess)).toBeLessThanOrEqual(right(composer) + 1);
  const value = app.layout("id:composer-context-value")!;
  const percent = app.layout("id:composer-context-percent")!;
  const meter = app.layout("id:composer-context-meter")!;
  const remaining = app.layout("id:composer-context-remaining")!;
  expect(percent.x).toBeGreaterThan(right(value) - 1);
  expect(Math.abs(percent.y - value.y)).toBeLessThanOrEqual(4);
  expect(remaining.y).toBeGreaterThanOrEqual(value.y);
  expect(right(remaining)).toBeLessThanOrEqual(right(fullContext) + 1);
  expect(meter.width).toBeGreaterThan(20);
}, 120_000);

// Window widths whose composer lands on the mid-boundary band (composer =
// window - 56 below the 480 phone/desktop split): 436→380, 440→384, 451→395,
// 456→400. 380–384 overflowed on the old 379 mid boundary in en; 400 is the
// first mid composer after the fix and must hold row 1 with room to spare.
// Both locales run this band: zh-CN has no en mid-row overflow, but #781 moves
// 380–399 from mid to narrow for it too, so the zh fixtures pin that the band
// stays narrow one-row and 400 opens mid without regression.
for (const locale of ["en", "zh-CN"] as const) {
  for (const [windowWidth, composerWidth] of [
    [436, 380],
    [440, 384],
    [451, 395],
    [456, 400],
  ] as const) {
    pixelTest(`HEADLESS: ${locale} composer ${composerWidth}px (window ${windowWidth}) with Full access keeps model and access inside the controls`, async () => {
      const app = await openFixtureComposer(windowWidth, 900, locale);
      const composer = expectInsideComposer(app, windowWidth);
      expect(composer.width).toBe(composerWidth);
      const controls = app.layout("id:composer-dock-controls")!;
      const model = app.layout("id:composer-model-chip")!;
      const access = app.layout("id:composer-access-mode")!;
      await chooseFullAccess(app, locale);
      const fullLabel = locale === "en" ? "Full access" : "完全访问";
      expect(app.accessibility("id:composer-access-mode")?.label).toContain(fullLabel);
      expect(app.texts("id:composer-access-mode").join(" ")).toContain(fullLabel);
      const finalModel = app.layout("id:composer-model-chip")!;
      const finalAccess = app.layout("id:composer-access-mode")!;
      const context = app.layout("id:composer-context")!;
      expect(right(finalModel)).toBeLessThanOrEqual(right(controls) + 1);
      expect(right(finalAccess)).toBeLessThanOrEqual(right(controls) + 1);
      expect(right(finalAccess)).toBeLessThanOrEqual(right(composer) + 1);
      const rowTop = app.layout("id:composer-dock-row-top");
      if (composerWidth >= 400) {
        // Mid tier (400 is the first mid composer after the fix): row 1 holds
        // the model and the access mode with a real gap; row 2 is the inline
        // usage line spanning the dock width.
        expect(rowTop).toBeDefined();
        expect(sameBand(finalModel, finalAccess)).toBe(true);
        expect(finalAccess.x - right(finalModel)).toBeGreaterThanOrEqual(8);
        expect(sameBand(model, access)).toBe(true);
        expect(context.y).toBeGreaterThanOrEqual(bottom(rowTop!) - 1);
        expect(context.x).toBeLessThanOrEqual(composer.x + 20);
        expect(right(context)).toBeGreaterThanOrEqual(right(composer) - 20);
        const value = app.layout("id:composer-context-value")!;
        const percent = app.layout("id:composer-context-percent")!;
        const meter = app.layout("id:composer-context-meter")!;
        const remaining = app.layout("id:composer-context-remaining")!;
        expect(sameBand(value, remaining)).toBe(true);
        expect(meter.width).toBeGreaterThan(60);
        expect(percent.x).toBeLessThan(remaining.x);
        expect(right(meter)).toBeLessThanOrEqual(percent.x + 1);
      } else {
        // Narrow tier below the 400 px mid opening: one compact row, the model
        // icon-only, the context filling between and no control overflow.
        expect(rowTop).toBeNull();
        expect(controls.height).toBeLessThanOrEqual(44);
        expect(finalModel.width).toBeLessThanOrEqual(44);
        expect(finalModel.height).toBeGreaterThanOrEqual(44);
        expect(finalAccess.height).toBeGreaterThanOrEqual(44);
        expect(sameBand(finalModel, context)).toBe(true);
        expect(sameBand(context, finalAccess)).toBe(true);
        expectNoOverlap(app, "composer-model-chip", "composer-context");
        expectNoOverlap(app, "composer-context", "composer-access-mode");
        expect(context.x - right(finalModel)).toBeLessThanOrEqual(8);
        expect(finalAccess.x - right(context)).toBeLessThanOrEqual(8);
        const percent = app.layout("id:composer-context-percent")!;
        expect(right(percent)).toBeLessThanOrEqual(right(context) + 1);
      }
    }, 120_000);
  }
}

// Mid defensive branch (issue #781 review P3-3): a model name wider than the
// mid row must yield before the access control. The harness mounts the real
// dock at composerWidth 400 (a mid composer) in a 390 px window, so the dock
// is 374 px wide — the same controls width the 400 px composer in the App
// shell measures (evidence after/en/456: composer 400, controls 374). The
// model label (`DeepSeek V4.1 Flash Preview Experimental 2027 · High`, 358 px
// headless / 337 px zh-CN) is wider than the 251 px (en) / 299 px (zh-CN)
// model wrapper: the wrapper must shrink (`flexShrink: 1, minWidth: 0`) and
// the model button must clip/left-align its label (`overflow: hidden`,
// `justifyContent: flex-start`) instead of painting the text under the access
// button; the access control keeps its own width inside the dock controls.
for (const [locale, label, accessLabel, chipA11y] of [
  ["zh-CN", "DeepSeek V4.1 Flash Preview Experimental 2027 · 高", "完全访问", "本会话模型：DeepSeek V4.1 Flash Preview Experimental 2027 · 高"],
  ["en", "DeepSeek V4.1 Flash Preview Experimental 2027 · High", "Full access", "Session model: DeepSeek V4.1 Flash Preview Experimental 2027 · High"],
] as const) {
  pixelTest(`HEADLESS: mid composer 400 with an overlong model name (${locale}) clips the model label and keeps access inside controls`, async () => {
    const app = await open("../weights/workspace-chat/weights.harness.tsx", {
      locale,
      localeSettings: { languages: [locale] },
      width: 390,
      height: 260,
      host: { params: { weight: "composer-dock", state: "mid-long-model" } },
    });
    await app.waitFor("id:composer-dock-controls", { timeout: 60_000 });
    const controls = app.layout("id:composer-dock-controls")!;
    expect(controls.width).toBe(374);
    const rowTop = app.layout("id:composer-dock-row-top");
    expect(rowTop).toBeDefined();
    const model = app.layout("id:composer-model-chip")!;
    const access = app.layout("id:composer-access-mode")!;
    const labelBox = app.layout(`text:${label}`)!;
    // The model control yields: it is narrower than its own label text, the
    // label starts inside the control and is clipped at its edge, and the
    // access button keeps a real gap inside the controls.
    expect(labelBox.width).toBeGreaterThan(model.width);
    expect(labelBox.x).toBeGreaterThan(model.x);
    expect(labelBox.clipped).toBe(true);
    expect(right(model)).toBeLessThanOrEqual(access.x - 8 + 1);
    expect(right(access)).toBeLessThanOrEqual(right(controls) + 1);
    expect(right(model)).toBeLessThanOrEqual(right(controls) + 1);
    expectNoOverlap(app, "composer-model-chip", "composer-access-mode");
    // Access stays the full (non-compact) label and the full accessible name.
    expect(app.texts("id:composer-access-mode").join(" ")).toBe(accessLabel);
    expect(app.accessibility("id:composer-access-mode")?.label).toContain(accessLabel);
    expect(app.accessibility("id:composer-model-chip")?.label).toBe(chipA11y);
    // The usage line remains the second row and keeps a readable inline meter.
    const context = app.layout("id:composer-context")!;
    expect(context.y).toBeGreaterThanOrEqual(bottom(rowTop!) - 1);
    expect(app.layout("id:composer-context-meter")!.width).toBeGreaterThan(60);
    expect(right(context)).toBeLessThanOrEqual(right(controls) + 1);
  }, 120_000);
}
