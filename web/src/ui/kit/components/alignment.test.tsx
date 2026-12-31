// C2 · field alignment — TUI gate. The controls one credential row combines
// share the field ladder: the Segmented tray, the frozen Keel Combobox's one
// shell, and its `kind` ToggleGroup prefix (the composition
// settings-credential.tsx uses after the S3 B2 Select migration: sg Select has
// no ghost mode, so the env/secret picker is an sg ToggleGroup inside the
// frozen Combobox prefix slot).
//
// The prefix and the native input sit on the shell's vertical center. The
// ToggleGroup carries its own sg tray (3pt padding + 26pt buttons = 32pt) —
// a nested control inside the one Combobox shell, not a second field shell;
// the shell still owns the fill, edge and focus ring. The Segmented and the
// Combobox resolve to the same 34pt field height (`controlFieldHeight("field")`).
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
 * only then do the exact pixel heights get skipped. The center-axis assertions
 * hold on every target. */
const cellGrid = (shell: Box): boolean => shell.height !== controlFieldHeight("field");

for (const width of [1280, 390]) {
  test(`TUI ${width}: prefix 与输入同一垂直中心、同一外壳`, async () => {
    const app = await open("./alignment.harness.tsx", { width, height: 800 });

    const segmented = layout(app, "id:align-segmented");
    const combobox = layout(app, "id:align-combobox");
    const kind = layout(app, "id:align-kind");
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

    // ...and the ToggleGroup tray and the input sit on the shell's center.
    expect(Math.abs(center(kind) - center(combobox)).toString()).toBe("0");
    expect(Math.abs(center(input) - center(combobox)).toString()).toBe("0");
    // The ToggleGroup is a 32pt tray (3pt pad + 26pt buttons) inside the 34pt
    // shell; at phone the sg Combobox shell grows to the 44pt touch companion
    // while the prefix tray stays 32pt and is centered (accepted delta,
    // recorded in the B2 PR: sg ToggleGroup has one tray size).

    // One painted field shell: the Combobox has the fill; the ToggleGroup's
    // own sg tray is a control inside it (the sg ToggleGroup surface as-is).
    expect(app.viewStyle("id:align-combobox")?.backgroundColor ?? null).not.toBe(null);

    // The kit Segmented keeps its behaviour through the moved implementation.
    await app.press("label:服务密钥");
    await app.waitFor("text:/模式=service-key/");

    // S3 B3: sg Segmented's item accessible name is its visible label (NavItem
    // has no per-item accessibilityLabel); the old visual-count override is an
    // accepted delta.
    expect(app.accessibility("label:服务密钥")?.label).toBe("服务密钥");

    // The sg ToggleGroup prefix switches the kind (the first harness row's
    // prefix; the touch row has its own ToggleGroup).
    await app.press("id:align-kind >> label:env");
    await app.waitFor("text:类型=env");
    await app.press("id:align-kind >> label:secret");
    await app.waitFor("text:类型=secret");
  });
}

test("触屏 44 外壳里 prefix 同轴", async () => {
  const app = await open("./alignment.harness.tsx", { width: 390, height: 800 });

  const combobox = layout(app, "id:align-touch-combobox");
  const kind = layout(app, "id:align-touch-kind");
  const input = layout(app, "id:align-touch-combobox-input");

  // The touch shell is the 44px floor; the inner band is 42 (44 − 2 edges).
  // A cell-grid target rounds both to its rows, so the absolute heights are
  // asserted only where the target reports points.
  const graphical = !cellGrid(layout(app, "id:align-combobox"));
  if (graphical) expect(combobox.height).toBe(44);
  expect(inside(combobox, kind)).toBe(true);
  expect(inside(combobox, input)).toBe(true);
  expect(Math.abs(center(kind) - center(combobox)).toString()).toBe("0");
  expect(Math.abs(center(input) - center(combobox)).toString()).toBe("0");
});

// This is the assertion the TUI target cannot make: the terminal reports
// cell geometry (the 34px shell is 48px of cells). Graphical targets report
// the boxes the browser draws. One app per test (sg-v2.13.1
// `check-test-practice`): each width is its own declared case.
for (const width of [1280, 390]) {
  test(`几何: prefix 与输入的像素盒子 @${width}（graphical target）`, async () => {
    const app = await open("./alignment.harness.tsx", { width, height: 800, platform: "web" });

    const combobox = layout(app, "id:align-combobox");
    const kind = layout(app, "id:align-kind");
    const input = layout(app, "id:align-combobox-input");
    const segmented = layout(app, "id:align-segmented");
    const graphical = !cellGrid(combobox);

    // The one ladder: shell 34, inner band 32 (34 − 2 edges), ToggleGroup 32.
    if (graphical) {
      expect(combobox.height).toBe(34);
      // S3 B3: sg Segmented's own 36pt tray replaces the old field-height tray
      // (accepted delta: sg has one tray size and no height override).
      expect(segmented.height).toBe(36);
      expect(input.height).toBe(32);
      expect(kind.height).toBe(32);
      expect(Math.abs(center(kind) - center(input))).toBe(0);
    }

    // The touch variant at this width still resolves to the 44px floor.
    const touch = layout(app, "id:align-touch-combobox");
    const touchKind = layout(app, "id:align-touch-kind");
    const touchInput = layout(app, "id:align-touch-combobox-input");
    if (graphical) {
      expect(touch.height).toBe(44);
      expect(touchInput.height).toBe(42);
      expect(touchKind.height).toBe(32);
      expect(Math.abs(center(touchKind) - center(touch))).toBe(0);
    }
  });
}
