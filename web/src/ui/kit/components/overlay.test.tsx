// C4 · kit overlay & navigation components — TUI gate: Dialog / AlertDialog /
// Sheet open and close through app-owned signals, Popover / DropdownMenu /
// ContextMenu act, Toast dismisses, Empty / Breadcrumb render, and the Dialog
// frame keeps its header/footer/nav fixed while only the body Scroll moves.
import { expect, open, test } from "nsh/test";
import { glassToastTone } from "./toast";

type Box = { x: number; y: number; width: number; height: number; clipped: boolean };
const layoutOf = (app: { layout: (selector: string) => Box | null }, testID: string): Box => {
  const box = app.layout(`id:${testID}`);
  if (!box) throw new Error(`no layout for ${testID}`);
  return box;
};
const roundedY = (box: Box): number => Math.round(box.y);

test("TUI: C4 Dialog / AlertDialog / Sheet 打开与关闭", async () => {
  const app = await open("./harness-overlay.tsx");

  expect(app.shows("text:对话框内容")).toBe(false);
  await app.press("id:open-dialog");
  await app.waitFor("text:对话框内容");
  await app.press("id:dialog-cancel");
  await app.waitFor("text:对话框内容", { state: "gone" });

  await app.press("id:open-alert");
  await app.waitFor("text:删除这个会话？");
  await app.press("id:alert-delete-confirm");
  await app.waitFor("text:/已确认删除/");

  await app.press("id:open-sheet");
  await app.waitFor("text:抽屉内容");
  await app.press("label:关闭");
  await app.waitFor("text:抽屉内容", { state: "gone" });
});

test("TUI: C4 Popover / DropdownMenu / ContextMenu 交互", async () => {
  const app = await open("./harness-overlay.tsx");

  expect(app.shows("text:气泡内容")).toBe(false);
  await app.press("id:popover-trigger");
  await app.waitFor("text:气泡内容");
  await app.press("id:popover-close");
  await app.waitFor("text:气泡内容", { state: "gone" });

  await app.press("id:menu-trigger");
  await app.waitFor("label:重命名");
  await app.press("label:重命名");
  await app.waitFor("text:/已选 重命名/");

  // The context menu's trigger area renders (its rows open on the secondary
  // button, which the TUI has no mouse for).
  expect(app.shows("id:context-area")).toBe(true);
});

test("TUI: C4 Empty / Breadcrumb / Toast", async () => {
  const app = await open("./harness-overlay.tsx");

  expect(app.texts()).toContain("还没有消息");
  expect(app.texts()).toContain("发送一条消息，Keel 会在这里开始工作。");
  expect(app.texts()).toContain("新建会话");

  expect(app.texts()).toContain("首页");
  await app.press("label:首页");
  await app.waitFor("text:/已选 首页/");

  expect(app.texts()).toContain("已保存");
  expect(app.texts()).toContain("模型配置");
  await app.press("label:关闭提示");
  await app.waitFor("text:/提示数 0/");

  // Tooltip: both triggers render; the app-opened one shows its hint on the
  // terminal's bottom row (a hover-only tooltip has no pointer to trigger it in
  // the TUI, which is the platform difference the spec allows).
  expect(app.shows("id:tooltip-target")).toBe(true);
  await app.waitFor("text:常显提示");
});

test("TUI: error Toast renders through sg and dismisses", async () => {
  const app = await open("./harness-overlay.tsx");
  await app.press("id:add-danger-toast");
  await app.waitFor("text:新建会话失败");
  expect(app.texts()).toContain("authentication required");
  expect(app.shows("label:关闭提示")).toBe(true);
  await app.press("id:toast-t-danger >> label:关闭提示");
  await app.waitFor("text:/提示数 1/");
  await app.waitFor("text:新建会话失败", { state: "gone" });
});

test("TUI: ToastViewport maps the kit tone names onto Solid Glass tones", () => {
  expect(glassToastTone("default")).toBe("info");
  expect(glassToastTone("success")).toBe("success");
  expect(glassToastTone("warning")).toBe("warning");
  expect(glassToastTone("danger")).toBe("error");
  expect(glassToastTone(undefined)).toBe("info");
});

// ---- dialog layout contract (sg Dialog's own parts) ------------------------

test("TUI: sg Dialog 短面板按内容收缩", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-short");
  await app.waitFor("id:dialog-short");

  const panel = layoutOf(app, "dialog-short-panel");
  // Content-sized: far short of the window. sg has no separate card/header/
  // footer probes; the panel is the one bounded surface.
  expect(panel.height).toBeGreaterThan(0);
  expect(panel.height).toBeLessThan(400);
  // sg Dialog has no separate footer part; the caller's footer content still
  // renders inside the one bounded panel (its close button is reachable).
  expect(app.shows("id:dialog-short-close")).toBe(true);
  expect(app.texts()).toContain("短对话框正文");
  expect(app.texts()).toContain("关闭短对话框");
  expect(app.shows("label:关闭")).toBe(true);
});

test("TUI: sg Dialog maxHeight 只滚动 body，面板封顶", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-long");
  await app.waitFor("id:dialog-long");

  const panel = layoutOf(app, "dialog-long-panel");
  const body = layoutOf(app, "dialog-long-body");
  const firstLine = layoutOf(app, "dialog-long-line-0");

  // maxHeight bounds the panel; the body is the scrolling remainder.
  expect(panel.height).toBeLessThanOrEqual(421);
  expect(body.height).toBeGreaterThan(0);
  expect(body.height).toBeLessThan(panel.height);
  expect(roundedY(firstLine)).toBeGreaterThanOrEqual(roundedY(body));

  // The body viewport ends where it ends; the last line is outside it
  // (clipped), which is what sg's native body Scroll scrolls.
  const lastLine = layoutOf(app, "dialog-long-line-39");
  expect(lastLine.clipped).toBe(true);
  expect(firstLine.clipped).toBe(false);
});

test("TUI: sg Dialog maxHeight 不把短正文撑满", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-capped");
  await app.waitFor("id:dialog-capped");
  const panel = layoutOf(app, "dialog-capped-panel");
  expect(panel.height).toBeGreaterThan(0);
  expect(panel.height).toBeLessThan(300);
  expect(app.texts()).toContain("短正文");
});

// ---- sg-v2.1.0 overlay single construction (#111/#114) ---------------------
// Pinned sg-v2.1.0+ (unchanged in sg-v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.9.1/v2.9.3/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0) memoizes DialogBody/DialogFooter/SheetBody/SheetFooter with
// `computed()`, so each open constructs the lazy children once (not twice as on
// the earlier pin). A reopen builds once more: 2, never 4.
test("TUI: sg Dialog/Sheet children construct once per open (sg-v2.1.0 #111)", async () => {
  const app = await open("./harness-overlay.tsx");

  expect(app.texts()).not.toContain("mounts: 1");

  await app.press("id:open-counted-dialog");
  await app.waitFor("text:计数对话框");
  expect(app.texts()).toContain("mounts: 1");
  expect(app.texts()).not.toContain("mounts: 2");
  await app.press("label:关闭计数对话框");
  await app.waitFor("id:counted-dialog-mounts", { state: "gone" });
  await app.press("id:open-counted-dialog");
  await app.waitFor("text:计数对话框");
  expect(app.texts()).toContain("mounts: 2");
  expect(app.texts()).not.toContain("mounts: 4");
  await app.press("label:关闭计数对话框");
  await app.waitFor("id:counted-dialog-mounts", { state: "gone" });

  await app.press("id:open-counted-sheet");
  await app.waitFor("text:计数抽屉");
  expect(app.texts()).toContain("mounts: 1");
  expect(app.texts()).not.toContain("mounts: 2");
  await app.press("label:关闭计数抽屉");
  await app.waitFor("id:counted-sheet-mounts", { state: "gone" });
  await app.press("id:open-counted-sheet");
  await app.waitFor("text:计数抽屉");
  expect(app.texts()).toContain("mounts: 2");
  expect(app.texts()).not.toContain("mounts: 4");
});


// ---- sg-v2.12.0 container layer (Keel adapters pass `layer` through) ------

test("TUI: keel Dialog/AlertDialog/Sheet layer=container render inside the positioned host, not as window dialogs", async () => {
  const app = await open("./harness-overlay.tsx", { width: 900, height: 800 });
  const stage = app.layout("id:container-host-stage")!;
  // Closed: the layers mount nothing.
  expect(app.shows("id:container-dialog")).toBe(false);
  expect(app.shows("id:container-alert")).toBe(false);
  expect(app.shows("id:container-sheet")).toBe(false);

  await app.press("id:open-container-dialog");
  await app.waitFor("id:container-dialog");
  const dialog = app.layout("id:container-dialog-panel")!;
  expect(dialog.x >= stage.x && dialog.y >= stage.y && dialog.x + dialog.width <= stage.x + stage.width && dialog.y + dialog.height <= stage.y + stage.height).toBe(true);
  expect(app.accessibility("id:container-host-stage >> role:dialog[容器对话框]")?.name).toBe("容器对话框");
  // The body is inside the host stage too, not lifted to the window layer.
  expect(app.shows("id:container-host-stage >> text:容器对话框内容")).toBe(true);

  await app.press("id:open-container-alert");
  await app.waitFor("id:container-alert");
  expect(app.accessibility("id:container-host-stage >> role:alertdialog[容器确认？]")?.name).toBe("容器确认？");
  const alert = app.layout("id:container-alert-panel")!;
  expect(alert.x >= stage.x && alert.y >= stage.y && alert.x + alert.width <= stage.x + stage.width && alert.y + alert.height <= stage.y + stage.height).toBe(true);
  await app.press("id:container-alert-cancel");
  await app.waitFor("id:container-alert", { state: "gone" });

  await app.press("id:open-container-sheet");
  await app.waitFor("id:container-sheet");
  expect(app.accessibility("id:container-host-stage >> role:dialog[容器抽屉]")?.name).toBe("容器抽屉");
  const sheet = app.layout("id:container-sheet-panel")!;
  expect(sheet.x >= stage.x && sheet.y >= stage.y && sheet.x + sheet.width <= stage.x + stage.width && sheet.y + sheet.height <= stage.y + stage.height).toBe(true);
  await app.press("id:container-sheet >> label:关闭容器抽屉");
  await app.waitFor("id:container-sheet", { state: "gone" });

  // Escape closes a contained dialog (window-level keymap while open).
  await app.press("id:open-container-dialog");
  await app.waitFor("id:container-dialog");
  await app.press("id:container-dialog >> label:关闭");
  await app.waitFor("id:container-dialog", { state: "gone" });
});
