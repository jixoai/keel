// C2 · field alignment — TUI gate. The controls one credential row combines
// share the field ladder: the Segmented tray, the Combobox's one shell and its
// ghost prefix Select. The prefix and the native input sit on the shell's
// vertical center; the prefix paints no second fill.
//
// Issue #77 measured the prefix's text row at the shell's top edge (9px above
// the input's center) because `nsh/base` places the trigger absolutely:
// `alignSelf: "stretch"` never reached it. The kit now gives the ghost trigger
// `height: "100%"` and a field-sized `minHeight`, so these assertions pin the
// real geometry (the same DOM geometry the browser draws), not a comment
// about pixels. Before the fix the prefix press row measured 14px against the
// input's 32px at both 1280 and 390.
import { expect, open, test } from "nsh/test";
import { controlFieldHeight } from "./styles";

type Box = { x: number; y: number; width: number; height: number };
const layout = (app: { layout: (selector: string) => Box | null }, selector: string): Box => {
  const box = app.layout(selector);
  if (!box) throw new Error(`no layout for ${selector}`);
  return box;
};
const inside = (outer: Box, inner: Box): boolean =>
  inner.x >= outer.x &&
  inner.y >= outer.y &&
  inner.x + inner.width <= outer.x + outer.width &&
  inner.y + inner.height <= outer.y + outer.height;
const center = (box: Box): number => box.y + box.height / 2;

/** A terminal lays out on a character grid: the 34px shell is 48px of cells,
 * and the 44px touch floor is 48 too. `nsh test` reports the standard shell
 * height, so a reporting target whose 34px shell is not 34 is a cell grid —
 * only then do the exact pixel heights get skipped. The center-axis and
 * equal-height assertions hold on every target. */
const cellGrid = (shell: Box): boolean => shell.height !== controlFieldHeight("field");

/** The one geometric contract of a composite field: the prefix and the input
 * share the vertical center, and their heights differ by at most 1px (the
 * shell's two 1px edges). A 9px offset is exactly the regression #77 reported,
 * so the test pins the center exactly and the height within the edge budget. */
const assertSameBand = (label: string, prefix: Box, input: Box) => {
  const deltaCenter = Math.abs(center(prefix) - center(input));
  const deltaHeight = Math.abs(prefix.height - input.height);
  // The message carries the measured numbers, so a failure names the amount
  // (9px is the issue #77 regression), not only "expected 0".
  expect(`${label} centerY delta ${deltaCenter}`).toBe(`${label} centerY delta 0`);
  expect(`${label} height delta ${deltaHeight}`).toBe(`${label} height delta ${deltaHeight <= 1 ? deltaHeight : ">1"}`);
};

for (const width of [1280, 390]) {
  test(`TUI ${width}: prefix 与输入同一垂直中心、同高`, async () => {
    const app = await open("./alignment.harness.tsx", { width, height: 800 });

    const segmented = layout(app, "id:align-segmented");
    const combobox = layout(app, "id:align-combobox");
    const kind = layout(app, "id:align-kind");
    // The press row the reader actually sees: the native Select trigger's row.
    const kindRow = layout(app, "id:align-kind >> role:combobox");
    const input = layout(app, "id:align-combobox-input");

    // The stacked controls share one left edge; the mode switch is its own row.
    expect(segmented.x).toBe(combobox.x);
    expect(segmented.y + segmented.height).toBeLessThanOrEqual(combobox.y);

    // Both outer controls resolve to the same `field` height (34px); the
    // assertion pins the one shared source the two components read.
    expect(controlFieldHeight("field")).toBe(34);

    // The prefix and the input live inside the one Combobox shell...
    expect(inside(combobox, kind)).toBe(true);
    expect(inside(combobox, input)).toBe(true);
    expect(inside(kind, kindRow)).toBe(true);

    // ...and the prefix's own box and its press row both sit on the input's
    // center at the input's height (issue #77: the row used to be 14px at the
    // shell's top edge).
    expect(Math.abs(center(kind) - center(combobox)).toString()).toBe("0");
    expect(Math.abs(center(input) - center(combobox)).toString()).toBe("0");
    assertSameBand("prefix box", kind, input);
    assertSameBand("prefix row", kindRow, input);

    // One painted field: the Combobox shell has a fill; the ghost Select does
    // not, so no second shell is drawn inside the row.
    expect(app.viewStyle("id:align-combobox")?.backgroundColor ?? null).not.toBe(null);
    expect(app.viewStyle("id:align-kind")?.backgroundColor ?? null).toBe(null);

    // The kit Segmented keeps its behaviour through the moved implementation.
    await app.press("id:align-segmented-service-key");
    await app.waitFor("text:/模式=service-key/");

    // An item's explicit accessibilityLabel wins over its visible label, so a
    // visual count is not lost to screen readers.
    expect(app.accessibility("id:align-segmented-service-key")?.label).toBe("服务密钥，2 条");
  });
}

test("触屏 44 外壳里 prefix 同轴、同高", async () => {
  const app = await open("./alignment.harness.tsx", { width: 390, height: 800 });

  const combobox = layout(app, "id:align-touch-combobox");
  const kind = layout(app, "id:align-touch-kind");
  const kindRow = layout(app, "id:align-touch-kind >> role:combobox");
  const input = layout(app, "id:align-touch-combobox-input");

  // The touch shell is the 44px floor; the inner band is 42 (44 − 2 edges).
  // A cell-grid target rounds both to its rows, so the absolute heights are
  // asserted only where the target reports points.
  const graphical = !cellGrid(layout(app, "id:align-combobox"));
  if (graphical) expect(combobox.height).toBe(44);
  expect(inside(combobox, kind)).toBe(true);
  expect(inside(kind, kindRow)).toBe(true);
  assertSameBand("touch prefix box", kind, input);
  assertSameBand("touch prefix row", kindRow, input);
});

test("几何: prefix 与输入的像素盒子（1280/390，graphical target）", async () => {
  // This is the assertion the TUI target cannot make: the terminal reports
  // cell geometry (the 34px shell is 48px of cells), so a 14px trigger row on
  // the shell's top edge still reads as "centered". Graphical targets report
  // the boxes the browser draws — the numbers issue #77 was measured with.
  for (const width of [1280, 390]) {
    const app = await open("./alignment.harness.tsx", { width, height: 800, platform: "web" });

    const combobox = layout(app, "id:align-combobox");
    const kind = layout(app, "id:align-kind");
    const kindRow = layout(app, "id:align-kind >> role:combobox");
    const input = layout(app, "id:align-combobox-input");
    const segmented = layout(app, "id:align-segmented");
    const graphical = !cellGrid(combobox);

    // The one ladder: shell 34, inner band 32 (34 − 2 edges).
    if (graphical) {
      expect(combobox.height).toBe(34);
      expect(segmented.height).toBe(34);
      expect(input.height).toBe(32);
      expect(kind.height).toBe(32);
      expect(kindRow.height).toBe(32);
    }
    assertSameBand(`${width}px prefix box`, kind, input);
    assertSameBand(`${width}px prefix row`, kindRow, input);

    // The touch variant at this width still resolves to the 44px floor.
    const touch = layout(app, "id:align-touch-combobox");
    const touchKind = layout(app, "id:align-touch-kind");
    const touchRow = layout(app, "id:align-touch-kind >> role:combobox");
    const touchInput = layout(app, "id:align-touch-combobox-input");
    if (graphical) {
      expect(touch.height).toBe(44);
      expect(touchInput.height).toBe(42);
    }
    assertSameBand(`${width}px touch prefix box`, touchKind, touchInput);
    assertSameBand(`${width}px touch prefix row`, touchRow, touchInput);
  }
});
