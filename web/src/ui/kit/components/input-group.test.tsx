// C2 · InputGroup + Combobox slots — TUI gate (sg-v2.2.0 direct re-exports,
// #528 retained migration). The inline orientation is one 36pt row frame with
// prefix/suffix addons and a borderless control; the stacked orientation keeps
// the composer frame with block addons; the group button keeps its own press
// and Return submits; disabled must be passed to the parts as well (recorded
// gap: sg InputGroup.disabled only dims the frame). Combobox's default/custom
// inline-start slot stays the text field's one editable control.
import { expect, open, test } from "nsh/test";

/** Target probe (same pattern as b2-forms.test.tsx): the TUI host lays rows
 * out on a character grid — the inline frame and its control report 16px
 * cells — so the sg 36pt frame / stacked-frame pixel heights are asserted on
 * headless/web; the terminal asserts the same containment/radius/surface
 * contract on its measured grid (16px frame, 32px stacked frame). */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../../../screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

const inside = (
  outer: { x: number; y: number; width: number; height: number },
  inner: { x: number; y: number; width: number; height: number },
) =>
  inner.x >= outer.x &&
  inner.y >= outer.y &&
  inner.x + inner.width <= outer.x + outer.width &&
  inner.y + inner.height <= outer.y + outer.height;

test("TUI: C2 sg InputGroup inline 是 36pt 单行框——控件与前后缀在同一行", async () => {
  const terminal = await targetTerminal();
  const app = await open("./harness-input-group.tsx");
  const group = app.layout("id:group-search");
  const input = app.layout("id:group-search-input");
  // sg InputGroupAddon/InputGroupText carry no testID prop (recorded gap): the
  // prefix/suffix are located by their visible text, which is how the user sees them.
  const prefix = app.layout("text:搜");
  const suffix = app.layout("text:个");
  if (!group || !input || !prefix || !suffix) throw new Error("input group 未布局");

  // sg-v2.2.0 inline frame: one row, 36pt height on a pixel target (one
  // 16px cell row on the terminal grid), control radius 11.
  expect(group.height).toBe(terminal ? 16 : 36);
  expect(app.viewStyle("id:group-search")?.cornerRadii).toEqual([11, 11, 11, 11]);
  expect(app.viewStyle("id:group-search")?.backgroundColor ?? null).not.toBe(null);
  // The borderless control sits inside the frame and left of the suffix.
  expect(inside(group, input)).toBe(true);
  expect(inside(group, prefix)).toBe(true);
  expect(inside(group, suffix)).toBe(true);
  expect(app.viewStyle("id:group-search-input")?.backgroundColor ?? null).toBe(null);
  expect(prefix.x).toBeLessThan(input.x);
  expect(suffix.x).toBeGreaterThan(input.x);

  // Stacked (the default) keeps the composer frame: taller than 36 and the
  // block-end addon takes its own line below the textarea.
  const note = app.layout("id:group-note-input");
  const noteAddon = app.layout("text:最多 200 字");
  const noteFrame = app.layout("id:group-note");
  if (!note || !noteAddon || !noteFrame) throw new Error("block-end addon 未布局");
  expect(noteFrame.height).toBeGreaterThan(terminal ? 16 : 36);
  expect(noteAddon.y).toBeGreaterThanOrEqual(note.y + note.height);
  expect(inside(noteFrame, noteAddon)).toBe(true);
});

test("TUI: C2 InputGroup 输入、按钮与返回键提交", async () => {
  const app = await open("./harness-input-group.tsx");
  await app.waitFor("text:/查询=空/");
  // The control is the single editable element; typing drives the readout.
  await app.type("id:group-search-input", "abc");
  await app.waitFor("text:/查询=abc/");

  await app.waitFor("text:/操作=空 按钮=0 提交=0/");
  // The sg InputGroupButton is an icon-only IconButton named by its label.
  expect(app.accessibility("id:group-action-button")?.label).toBe("检查");
  await app.press("id:group-action-button");
  await app.waitFor("text:/操作=空 按钮=1 提交=0/");
  await app.type("id:group-action-input", "xyz");
  await app.waitFor("text:/操作=xyz 按钮=1 提交=0/");
  // Return reports through onSubmit (the inline InputSurface uses
  // blurAndSubmit; the handler runs once).
  await app.submit("id:group-action-input");
  await app.waitFor("text:/操作=xyz 按钮=1 提交=1/");
});

test("TUI: C2 InputGroup disabled 外框变暗；内部控件按 gap 约定由调用点禁用", async () => {
  const app = await open("./harness-input-group.tsx");
  expect(app.viewStyle("id:group-disabled")?.effectiveOpacity).toBeLessThan(1);
  // sg InputGroup.disabled does NOT propagate into the parts: the harness
  // passes disabled to the control and the button explicitly (call-site gap).
  expect(app.enabled("id:group-disabled-input")).toBe(false);
  await expect(app.press("id:group-disabled-button")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
});

test("TUI: C2 Combobox 默认前缀行为不变", async () => {
  const app = await open("./harness-input-group.tsx");
  await app.waitFor("text:/默认=无/");
  await app.type("id:combo-default", "pro");
  await app.press("text:deepseek-pro");
  await app.waitFor("text:/默认=pro/");
});

test("TUI: C2 Combobox 自定义 prefix/suffix 槽位", async () => {
  const app = await open("./harness-input-group.tsx");
  const combo = app.layout("id:combo-prefix");
  const prefix = app.layout("id:combo-prefix-slot");
  const suffix = app.layout("id:combo-suffix-slot");
  if (!combo || !prefix || !suffix) throw new Error("combobox 槽位未布局");

  expect(app.texts()).toContain("型号");
  expect(app.texts()).toContain("单位");
  // Both slots sit inside the native row; the prefix is before the suffix.
  expect(inside(combo, prefix)).toBe(true);
  expect(inside(combo, suffix)).toBe(true);
  expect(prefix.x).toBeLessThan(suffix.x);

  // The text field stays the single editable control beside the slots.
  await app.type("id:combo-prefix", "fla");
  await app.press("text:deepseek-flash");
  await app.waitFor("text:/自定义=flash/");
});
