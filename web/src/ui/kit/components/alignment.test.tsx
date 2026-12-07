// C2 · field alignment — TUI gate. The controls one credential row combines
// share the field ladder: the Segmented tray, the Combobox's one shell and its
// ghost prefix Select. The prefix and the native input sit on the shell's
// vertical center; the prefix paints no second fill.
//
// The TUI lays text out in one terminal row, so it pins composition and the
// shared center axis; the 34px/32px pixel geometry is asserted by the lint and
// the browser evidence (both derive from controlHeight).
import { expect, open, test } from "nsh/test";
import { controlFieldHeight } from "./styles";

type Box = { x: number; y: number; width: number; height: number };
const layout = (app: { layout: (selector: string) => Box | null }, testID: string): Box => {
  const box = app.layout(`id:${testID}`);
  if (!box) throw new Error(`no layout for ${testID}`);
  return box;
};
const inside = (outer: Box, inner: Box): boolean =>
  inner.x >= outer.x &&
  inner.y >= outer.y &&
  inner.x + inner.width <= outer.x + outer.width &&
  inner.y + inner.height <= outer.y + outer.height;
const center = (box: Box): number => box.y + box.height / 2;

test("TUI: field 控件同一外壳与同一垂直中心", async () => {
  const app = await open("./alignment.harness.tsx", { width: 1280, height: 800 });

  const segmented = layout(app, "align-segmented");
  const combobox = layout(app, "align-combobox");
  const kind = layout(app, "align-kind");
  const input = layout(app, "align-combobox-input");

  // The stacked controls share one left edge; the mode switch is its own row.
  expect(segmented.x).toBe(combobox.x);
  expect(segmented.y + segmented.height).toBeLessThanOrEqual(combobox.y);

  // Both outer controls resolve to the same `field` height (34px). The TUI
  // reports text-row geometry (16px for the tray, 48px for the composite's
  // input row), so the equal-height pixel assertion lives in the browser
  // evidence; this pins the one shared source the two components read.
  expect(controlFieldHeight("field")).toBe(34);

  // The prefix and the input live inside the one Combobox shell.
  expect(inside(combobox, kind)).toBe(true);
  expect(inside(combobox, input)).toBe(true);
  expect(Math.abs(center(kind) - center(combobox))).toBeLessThanOrEqual(1);
  expect(Math.abs(center(input) - center(combobox))).toBeLessThanOrEqual(1);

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
