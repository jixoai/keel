// C2 · InputGroup + Combobox slots — TUI gate. One frame around the control
// (the group paints the field, the inner input paints none), addon presses that
// focus the control, a button's own press, the invalid state staying usable,
// and the Combobox's default/custom inline-start slot with the text field still
// the only editable control.
import { expect, open, test } from "nsh/test";

const inside = (
  outer: { x: number; y: number; width: number; height: number },
  inner: { x: number; y: number; width: number; height: number },
) =>
  inner.x >= outer.x &&
  inner.y >= outer.y &&
  inner.x + inner.width <= outer.x + outer.width &&
  inner.y + inner.height <= outer.y + outer.height;

test("TUI: C2 InputGroup 一个外框——控件在框内且透明", async () => {
  const app = await open("./harness-input-group.tsx");
  const group = app.layout("id:group-search");
  const input = app.layout("id:group-search-input");
  const addon = app.layout("id:group-search-addon");
  if (!group || !input || !addon) throw new Error("input group 未布局");

  // One frame: the group paints the field; the control inside paints no
  // background of its own (no second shell), and sits inside the group's box.
  expect(inside(group, input)).toBe(true);
  expect(inside(group, addon)).toBe(true);
  expect(app.viewStyle("id:group-search")?.backgroundColor ?? null).not.toBe(null);
  expect(app.viewStyle("id:group-search-input")?.backgroundColor ?? null).toBe(null);

  // A block-end addon takes its own line below the textarea.
  const note = app.layout("id:group-note-input");
  const noteAddon = app.layout("id:group-note-addon");
  if (!note || !noteAddon) throw new Error("block-end addon 未布局");
  expect(noteAddon.y).toBeGreaterThanOrEqual(note.y + note.height);
  expect(inside(app.layout("id:group-note")!, noteAddon)).toBe(true);
});

test("TUI: C2 InputGroup 文本 addon 聚焦输入", async () => {
  const app = await open("./harness-input-group.tsx");
  await app.waitFor("text:/查询=空/");
  // A press on the addon's word is the field's: it puts the keys in the input.
  await app.press("id:group-search-text");
  await app.keyboard.press("a");
  await app.waitFor("text:/查询=a/");
  // The control remains the single editable element; typing through it works.
  await app.type("id:group-search-input", "bc");
  await app.waitFor("text:/查询=abc/");
});

test("TUI: C2 InputGroup 按钮保留自己的按键", async () => {
  const app = await open("./harness-input-group.tsx");
  await app.waitFor("text:/操作=空 按钮=0/");
  await app.press("id:group-action-button");
  await app.waitFor("text:/操作=空 按钮=1/");
  // The addon did not take the press for the input: the keys go nowhere, so
  // the controlled value is unchanged.
  await app.keyboard.press("b");
  await app.waitFor("text:/操作=空 按钮=1/");
  expect(app.value("id:group-action-input")).toBe("");
});

test("TUI: C2 InputGroup invalid 仍可输入", async () => {
  const app = await open("./harness-input-group.tsx");
  const group = app.accessibility("id:group-invalid");
  expect(group?.role).toBe("group");
  expect(group?.label).toBe("无效字段组");
  // TUI cells draw no border/outline, so the destructive ring is not visible
  // here; the state is carried by accessibilityState.invalid (aria-invalid on
  // the web) and the group stays usable rather than disabled.
  expect(app.enabled("id:group-invalid-input")).toBe(true);
  await app.type("id:group-invalid-input", "已填写");
  expect(app.value("id:group-invalid-input")).toBe("已填写");
});

test("TUI: C2 InputGroup disabled 一次变暗并禁用内部控件", async () => {
  const app = await open("./harness-input-group.tsx");
  expect(app.enabled("id:group-disabled-input")).toBe(false);
  expect(app.viewStyle("id:group-disabled")?.effectiveOpacity).toBe(0.5);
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
