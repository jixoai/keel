// P1 Batch 2 kit coverage (#433) — TUI gate for Toolbar and the Item family,
// extracted from shadcn-nsh v0.20.0. The tests drive the native toolbar's
// items (buttons and toggles), read the overflow trigger's accessible name,
// and read the Item family through the list role and the rendered texts.
import { expect, open, test } from "nsh/test";

/** Target probe (same pattern as b2-forms.test.tsx): the TUI host renders no
 * node for a blank hairline view (no text cell), while headless/web lays the
 * ItemSeparator out; the packaged web evidence asserts its height and place. */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../../../screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

test("TUI: Toolbar exposes one toolbar, presses its items and honors disabled", async () => {
  const app = await open("./harness-p1-batch2.tsx", { platform: "macos", reducedMotion: true });
  expect(app.accessibility("label:编辑器工具栏")?.role).toBe("toolbar");
  expect(app.texts()).toContain("bold=false undo=0");

  await app.press("id:toolbar-undo");
  await app.waitFor("text:bold=false undo=1");
  await app.press("id:toolbar-bold");
  await app.waitFor("text:bold=true undo=1");
  expect(String(app.accessibility("id:toolbar-bold")?.pressed)).toBe("true");

  // A disabled item rejects its press; a disabled bar disables every item.
  await expect(app.press("id:toolbar-redo")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.accessibility("label:禁用工具栏")?.role).toBe("toolbar");
  await expect(app.press("id:toolbar-disabled-button")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
});

test("TUI: ToolbarOverflow keeps a permanent trigger and honors disabled", async () => {
  const app = await open("./harness-p1-batch2.tsx", { platform: "macos", reducedMotion: true });
  expect(app.accessibility("id:toolbar-overflow")?.label).toBe("更多操作");
  expect(app.enabled("id:toolbar-overflow")).toBe(true);
  // The bar's disabled state reaches the overflow trigger.
  await expect(app.press("id:toolbar-overflow-disabled")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
});

test("TUI: sg Item row, ItemGroup heading and ItemSeparator", async () => {
  const terminal = await targetTerminal();
  const app = await open("./harness-p1-batch2.tsx", { platform: "macos", reducedMotion: true });
  // ItemGroup is a role=group with the optional heading; the heading is a
  // role=header level-3 row, not a list item.
  expect(app.accessibility("id:item-group")?.role).toBe("group");
  expect(app.texts()).toContain("今日");
  expect(app.texts()).toContain("模型配置");
  expect(app.texts()).toContain("本地推理已启用");
  expect(app.texts()).toContain("工作区同步");
  // The separator is a blank hairline: the TUI host renders no node for a view
  // with no text cell (shows=false), while headless/web lays it out
  // (shows=true; the packaged web evidence asserts its height and place between
  // the rows). Assert the target's truth instead of a vacuous constant.
  expect(app.shows("id:item-separator")).toBe(terminal ? false : true);
  expect(app.texts()).not.toContain("item-separator");

  // The row is a pressable role=button named by its title (or explicit
  // accessibilityLabel) carrying selected/disabled state.
  expect(app.accessibility("id:item-row")?.role).toBe("button");
  expect(app.accessibility("id:item-row")?.label).toBe("模型配置");
  expect(app.accessibility("id:item-row")?.selected).toBe(true);
  expect(app.accessibility("id:item-row-plain")?.label).toBe("工作区同步行");
  expect(app.accessibility("id:item-row-plain")?.selected).toBe(false);

  expect(app.texts()).toContain("opened=0");
  await app.press("id:item-row");
  await app.waitFor("text:opened=1");

  // A disabled row reports its state and refuses its press (the handler never
  // runs, so the opened count stays at 1).
  expect(app.accessibility("id:item-row-disabled")?.disabled).toBe(true);
  await expect(app.press("id:item-row-disabled")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.texts()).toContain("opened=1");
});
