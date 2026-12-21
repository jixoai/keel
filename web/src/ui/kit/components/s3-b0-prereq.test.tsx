// TUI gate for the S3 B0 selector/a11y/touch contract (B0.3).
//
// Mounts the pinned Solid Glass primitives directly (`harness-s3-b0-prereq.tsx`)
// and pins what the pinned Solid Glass layer (B0 audited sg-v1.8.1; current
// pin sg-v1.11.0) exposes as the stable test surface:
//
//   WITH testID: Input/Textarea/Select/Combobox (plus `-field` wrapper),
//   Tabs, Empty, Skeleton — `id:` selectors stay valid.
//   WITHOUT testID: Label, Checkbox, Switch, RadioGroup/Radio, Separator, menu
//   items, Progress — tests address role/accessible name/text or a no-paint
//   wrapper that carries only testID/a11y. No paint is added to any sg part.
//
// State is asserted the way a screen reader reads it: role, accessible name,
// disabled/selected/checked/expanded/pressed. The shared helpers in
// `sg-test-helpers.ts` are exercised here so B1–B4 import one spelling.
import { expect, open, test } from "nsh/test";
import {
  sgA11y,
  sgChildByRole,
  sgId,
  sgLabel,
  sgName,
  sgPressFirst,
  sgRole,
  sgRoles,
  sgStateOf,
  sgStateSummary,
  sgText,
  sgWithin,
} from "../test/sg-test-helpers";

test("TUI: sg testID-bearing parts keep id selectors, roles and accessible names", async () => {
  const app = await open("./harness-s3-b0-prereq.tsx", { platform: "macos", reducedMotion: true });

  // Input / Textarea: testID lands on the inner control; the wrapper is
  // `${testID}-field` (sg's documented pattern). The accessible name is the
  // caller's accessibilityLabel, not the placeholder.
  expect(app.shows(sgId("b0-input"))).toBe(true);
  expect(app.shows(sgId("b0-input-field"))).toBe(true);
  expect(sgName(app, sgLabel("输入标签"))).toBe("输入标签");
  expect(app.shows(sgLabel("文本域标签"))).toBe(true);
  expect(sgName(app, sgLabel("文本域标签"))).toBe("文本域标签");
  expect(app.shows(sgId("b0-textarea-field"))).toBe(true);

  // Select: role combobox + accessible name + current value + collapsed state.
  // Resolve a11y through role/name, not `id:`: the Linux TUI exposes the
  // select's a11y node for role/label selectors only, while `id:` still works
  // for press/waitFor (see `s3-b0-selector-a11y-touch.md` §1/§2).
  const select = sgA11y(app, sgRole("combobox", "选择标签"));
  expect(select?.role).toBe("combobox");
  expect(select?.label).toBe("选择标签");
  expect(sgStateSummary(select)).toContain("expanded=false");
  expect(String(select?.value)).toBe("甲选项");

  // Combobox: the wrapper carries the testID, the input the inputTestID; the
  // input is the combobox node with the accessible name and the selection.
  expect(app.shows(sgId("b0-combobox"))).toBe(true);
  expect(app.shows(sgId("b0-combobox-input"))).toBe(true);
  const comboInput = sgA11y(app, sgLabel("组合标签"));
  expect(comboInput?.role).toBe("combobox");
  expect(comboInput?.label).toBe("组合标签");
  expect(String(comboInput?.value)).toBe("选项甲");

  // Tabs: testID wraps a tablist whose tabs carry role tab + selected state.
  expect(app.shows(sgId("b0-tabs"))).toBe(true);
  const tabs = sgA11y(app, sgRole("tablist"));
  expect(sgRoles(tabs).includes("tablist")).toBe(true);
  expect(sgChildByRole(tabs, "tab")?.name).toBe("标签一");
  const tab2 = tabs?.children.flatMap((child) => [child, ...child.children]).find((node) => node.role === "tab" && node.name === "标签二");
  expect(tab2?.selected).toBe(false);

  // Empty and Skeleton: the wrapper testID exists; Empty has no role/label of
  // its own (accessible name is its text), Skeleton is hidden from AT.
  expect(app.shows(sgId("b0-empty"))).toBe(true);
  expect(sgName(app, sgId("b0-empty"))).toBe("空标题 空描述");
  expect(app.shows(sgId("b0-skeleton"))).toBe(true);
  expect(sgA11y(app, sgId("b0-skeleton"))).toBeNull();
});

test("TUI: sg parts without testID are addressed by role/label/text or a no-paint wrapper", async () => {
  const app = await open("./harness-s3-b0-prereq.tsx", { platform: "macos", reducedMotion: true });

  // Label has no role and no accessibilityLabel: a wrapper testID or its text
  // is the stable selector; `label:` cannot address it.
  expect(app.shows(sgId("b0-label-wrap"))).toBe(true);
  expect(app.shows(sgWithin(sgId("b0-label-wrap"), sgText("字段标签")))).toBe(true);
  expect(app.shows(sgLabel("字段标签"))).toBe(false);

  // Checkbox / Switch: role + accessible name from sg's own label; state is
  // checked=false then true after the press.
  const checkboxBefore = sgStateOf(sgA11y(app, sgRole("checkbox", "勾选标签")));
  expect(checkboxBefore.exists).toBe(true);
  expect(checkboxBefore.checked).toBe("false");
  const checkboxSel = await sgPressFirst(app, [sgLabel("勾选标签"), sgRole("checkbox", "勾选标签")]);
  expect(checkboxSel).toBe(sgLabel("勾选标签"));
  await app.waitFor("text:/checked=true/");
  expect(sgStateOf(sgA11y(app, sgRole("checkbox", "勾选标签"))).checked).toBe("true");

  const switchBefore = sgStateOf(sgA11y(app, sgRole("switch", "开关标签")));
  expect(switchBefore.exists).toBe(true);
  expect(switchBefore.checked).toBe("false");
  await app.press(sgRole("switch", "开关标签"));
  await app.waitFor("text:/switched=true/");
  expect(sgStateOf(sgA11y(app, sgRole("switch", "开关标签"))).checked).toBe("true");

  // RadioGroup / Radio: radiogroup accessible name, radios with role radio and
  // selected/checked state; pressing a radio chooses it.
  const group = sgA11y(app, sgRole("radiogroup", "单选组"));
  expect(group?.role).toBe("radiogroup");
  expect(sgStateOf(sgA11y(app, sgRole("radio", "选项一"))).selected).toBe(true);
  expect(sgStateOf(sgA11y(app, sgRole("radio", "选项二"))).selected).toBe(false);
  await app.press(sgRole("radio", "选项二"));
  await app.waitFor("text:/radio=two/");
  expect(sgStateOf(sgA11y(app, sgRole("radio", "选项二"))).selected).toBe(true);
  expect(sgStateOf(sgA11y(app, sgRole("radio", "选项一"))).selected).toBe(false);

  // Separator has no role/accessibilityLabel: text selector (or a wrapper) is
  // the only stable address; it must not announce itself as a separator.
  expect(app.shows(sgWithin(sgId("b0-separator-wrap"), sgText("分隔文字")))).toBe(true);
  expect(sgRoles(sgA11y(app, sgId("b0-separator-wrap"))).includes("separator")).toBe(false);

  // Progress carries role progressbar + accessible label from `label`.
  expect(sgA11y(app, sgRole("progressbar", "进度标签"))?.role).toBe("progressbar");

  // DropdownMenu: the trigger's accessible name and expanded state; the
  // opened menu items are menuitem nodes named by their label (no per-item
  // testID on sg's built-in MenuAction rows).
  const trigger = sgA11y(app, sgRole("button", "打开菜单"));
  expect(trigger?.role).toBe("button");
  expect(trigger?.expanded).toBe(false);
  await app.press(sgRole("button", "打开菜单"));
  await app.waitFor(sgRole("menuitem", "第一项"));
  expect(app.shows(sgRole("menuitem", "第一项"))).toBe(true);
  expect(app.shows(sgRole("menuitem", "第二项"))).toBe(true);
  // The opened menu is a menu node whose menuitem children are addressed by
  // role+name (their accessible name IS their label; the trigger's own label
  // is not shadowed by them).
  const menu = app.accessibility()?.children.find((child) => child.role === "menu") ?? null;
  expect(Boolean(menu)).toBe(true);
  expect(menu?.children.map((child) => `${child.role}[${child.name}]`).join(",")).toBe("menuitem[第一项],menuitem[第二项]");
});

test("TUI: sg Select opens, reports expanded and chooses", async () => {
  const app = await open("./harness-s3-b0-prereq.tsx", { platform: "macos", reducedMotion: true });
  await app.press(sgId("b0-select"));
  await app.waitFor("label:乙选项");
  const select = (): ReturnType<typeof sgA11y> => sgA11y(app, sgRole("combobox", "选择标签"));
  expect(sgStateOf(select()).expanded).toBe(true);
  // The open popup's rows are labelled by their title; choose the enabled row
  // and read the selection back on the trigger. (The disabled row is not
  // pressed here; its disabled state is covered by the type/contract matrix.)
  await app.press("label:甲选项");
  await app.waitFor("text:/select=a/");
  expect(sgStateOf(select()).expanded).toBe(false);
  expect(String(select()?.value)).toBe("甲选项");
});
