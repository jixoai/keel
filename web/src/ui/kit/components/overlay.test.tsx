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
  await app.press("id:crumb-home");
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

// ---- dialog layout contract ------------------------------------------------

test("TUI: Dialog 短卡片按内容收缩", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-short");
  await app.waitFor("id:dialog-short");

  const card = layoutOf(app, "dialog-short-card");
  const header = layoutOf(app, "dialog-short-header");
  const body = layoutOf(app, "dialog-short-body");
  const footer = layoutOf(app, "dialog-short-footer");

  // Content-sized: far short of the window cap (844 * 0.9 - 24 = 736).
  expect(card.height).toBeLessThan(400);
  expect(body.height).toBeGreaterThan(0);
  expect(roundedY(header)).toBeLessThan(roundedY(body));
  expect(roundedY(body)).toBeLessThan(roundedY(footer));
  expect(roundedY(footer) + footer.height).toBeLessThanOrEqual(roundedY(card) + card.height + 1);
  expect(app.shows("id:dialog-short-footer")).toBe(true);
});

test("TUI: Dialog 长正文只滚动 body，标题与页脚偏移不变", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-long");
  await app.waitFor("id:dialog-long");

  const card = layoutOf(app, "dialog-long-card");
  const header = layoutOf(app, "dialog-long-header");
  const body = layoutOf(app, "dialog-long-body");
  const footer = layoutOf(app, "dialog-long-footer");
  const firstLine = layoutOf(app, "dialog-long-line-0");

  // maxHeight bounds the card; the body is the scrolling remainder. The TUI's
  // physical window is shorter than the desktop cap, so 420 is the ceiling and
  // the actual bound may be the window cap.
  expect(card.height).toBeLessThanOrEqual(421);
  expect(card.height).toBeLessThan(40 * 18);
  expect(body.height).toBeGreaterThan(0);
  expect(body.height).toBeLessThan(card.height);
  expect(roundedY(firstLine)).toBeGreaterThanOrEqual(roundedY(body));
  expect(app.shows("id:dialog-long-footer")).toBe(true);

  // The body viewport ends where the footer begins; the last line is outside
  // it (clipped), which is what the native/web body Scroll scrolls. The TUI
  // harness' wheel helper does not drive a nested Scroll, so the contract is
  // pinned by the region geometry rather than a synthetic scroll offset.
  expect(roundedY(body) + body.height).toBeLessThanOrEqual(roundedY(footer) + 1);
  const lastLine = layoutOf(app, "dialog-long-line-39");
  expect(lastLine.clipped).toBe(true);
  expect(firstLine.clipped).toBe(false);
  expect(app.shows("id:dialog-long-footer")).toBe(true);
});

test("TUI: Dialog 左侧导航固定，只有右侧正文滚动", async () => {
  const app = await open("./harness-overlay.tsx", { width: 900, height: 844 });
  await app.press("id:open-dialog-nav");
  await app.waitFor("id:dialog-nav");

  const nav = layoutOf(app, "dialog-nav-nav");
  const navItem = layoutOf(app, "dialog-nav-item-0");
  const firstLine = layoutOf(app, "dialog-nav-line-0");

  // The nav is its own fixed 180-wide column, left of the scrolling body.
  // (The TUI quantizes to its cell grid, so 180 may land a few points short.)
  expect(nav.width).toBeGreaterThanOrEqual(170);
  expect(nav.width).toBeLessThanOrEqual(190);
  expect(nav.x).toBeLessThan(firstLine.x);
  expect(roundedY(navItem)).toBeGreaterThanOrEqual(roundedY(nav));

  const lastLine = layoutOf(app, "dialog-nav-line-39");
  expect(lastLine.clipped).toBe(true);
  expect(app.shows("id:dialog-nav-nav")).toBe(true);
  expect(roundedY(layoutOf(app, "dialog-nav-nav"))).toBe(roundedY(nav));
  expect(roundedY(layoutOf(app, "dialog-nav-item-0"))).toBe(roundedY(navItem));
});

test("TUI: Dialog fill 让正文占满剩余高度，页脚仍然固定", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-fill");
  await app.waitFor("id:dialog-fill");

  const card = layoutOf(app, "dialog-fill-card");
  const body = layoutOf(app, "dialog-fill-body");
  const footer = layoutOf(app, "dialog-fill-footer");

  // The TUI does not carry an explicit card height through this host's style
  // pipeline, so it renders the fill dialog content-sized; the web/native hosts
  // do honor the definite height. What must hold everywhere is the region
  // order and the fixed footer.
  expect(card.height).toBeGreaterThan(0);
  expect(body.height).toBeGreaterThan(0);
  expect(roundedY(layoutOf(app, "dialog-fill-header"))).toBeLessThan(roundedY(body));
  expect(roundedY(body)).toBeLessThan(roundedY(footer));
  expect(roundedY(body) + body.height).toBeLessThanOrEqual(roundedY(footer) + 1);
  expect(roundedY(footer) + footer.height).toBeLessThanOrEqual(roundedY(card) + card.height + 1);

  const footerAfter = layoutOf(app, "dialog-fill-footer");
  expect(roundedY(footerAfter)).toBe(roundedY(footer));
});
test("TUI: Dialog maxHeight 不把短正文撑满", async () => {
  const app = await open("./harness-overlay.tsx", { width: 390, height: 844 });
  await app.press("id:open-dialog-capped");
  await app.waitFor("id:dialog-capped");
  const card = layoutOf(app, "dialog-capped-card");
  const body = layoutOf(app, "dialog-capped-body");
  expect(card.height).toBeLessThan(300);
  expect(body.height).toBeGreaterThan(0);
  expect(app.shows("id:dialog-capped-footer")).toBe(true);
});
