// P1 Batch 2 kit coverage (#433) — TUI gate for Toolbar and the Item family,
// extracted from shadcn-nsh v0.20.0. The tests drive the native toolbar's
// items (buttons and toggles), read the overflow trigger's accessible name,
// and read the Item family through the list role and the rendered texts.
import { expect, open, test } from "nsh/test";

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

test("TUI: Item family renders a list, titles, descriptions and actions", async () => {
  const app = await open("./harness-p1-batch2.tsx", { platform: "macos", reducedMotion: true });
  expect(app.accessibility("id:item-group")?.role).toBe("list");
  expect(app.texts()).toContain("模型配置");
  expect(app.texts()).toContain("本地推理已启用");
  expect(app.texts()).toContain("工作区同步");
  expect(app.shows("id:item-media")).toBe(true);
  // The separator is a blank hairline: the TUI host renders no node for a
  // view with no text cell. The packaged web evidence asserts its height and
  // place between the rows instead.

  expect(app.texts()).toContain("opened=0");
  await app.press("id:item-open");
  await app.waitFor("text:opened=1");
});
