// Browser-target geometry for the conversation viewport (batch3 P1-1).
//
// The TUI host lays content out on a cell grid and never clips at a pixel
// edge, so a message that bleeds into the header is "visible" there and the
// TUI cases cannot tell the broken layout from the fixed one. These cases run
// the same app in a real browser viewport, where `overflow: hidden` cuts the
// transcript at the header's bottom edge and `layout()` reports the real
// rectangles:
//
//   cd web && nsh test --target web src/screens/conversation.web.test.tsx
//
// Other targets return at once (`forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED); their green is VACUOUS, only the web run above
// proves the clipping.
import { expect, open, test } from "nsh/test";

const app = (width: number) =>
  open("../../App.tsx", {
    width,
    height: width <= 390 ? 844 : 900,
    host: { params: { fixture: true, stress: 1000 } },
  });

/** Only `--target web` has a forward history and a real pixel viewport. */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

const bottom = (box: { y: number; height: number }) => box.y + box.height;
const right = (box: { x: number; width: number }) => box.x + box.width;

async function openSession(view: Awaited<ReturnType<typeof open>>, title: string) {
  await view.waitFor(`label:打开会话 ${title}`, { timeout: 30_000 });
  await view.press(`label:打开会话 ${title}`);
  await view.waitFor("id:conversation-viewport", { timeout: 30_000 });
  await view.wait(600);
}

/** The stress fixture's visible message leaves. Message 500 is also the
 * session-list preview, so it is not a unique `text:` selector. */
function messageTexts(view: Awaited<ReturnType<typeof open>>): string[] {
  return view
    .texts()
    .filter((text) => /^压测消息 \d+：/.test(text) && !text.startsWith("压测消息 500"));
}

/** No unclipped message leaf may intersect the header's rectangle, and every
 * unclipped leaf must sit inside the viewport. */
function expectNoHeaderBleed(view: Awaited<ReturnType<typeof open>>, label: string) {
  const header = view.layout("id:workspace-header");
  const viewport = view.layout("id:conversation-viewport");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  // P11-02: the clip box starts at (or below) the header's bottom edge.
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  let visible = 0;
  for (const text of messageTexts(view)) {
    const box = view.layout(`text:${text}`);
    if (!box || box.clipped) continue;
    visible += 1;
    // P11-01: zero intersection with the header's rectangle.
    const intersects = box.y < bottom(header!) && bottom(box) > header!.y;
    expect({ label, text, intersects }).toEqual({ label, text, intersects: false });
    // The clip box is the only viewport a message may paint in.
    expect({ label, text, aboveViewport: box.clipped, y: box.y >= viewport!.y - 0.5 }).toEqual({
      label,
      text,
      aboveViewport: box.clipped,
      y: true,
    });
  }
  expect(visible).toBeGreaterThan(0);
  return { header: header!, viewport: viewport! };
}

test("WEB: 1280 长会话——底部与上滚后的消息文字都不进入表头", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");
  const bottomState = expectNoHeaderBleed(view, "bottom");
  // The long session is taller than its viewport: the list is the scroller.
  const list = view.layout("id:conversation-list");
  expect(list).toBeDefined();
  expect(list!.height).toBeLessThanOrEqual(bottomState.viewport.height);

  // A real gesture up: the list must stay clipped while the reader is detached.
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  expectNoHeaderBleed(view, "scrolled up");
  // The top fade is a hint for a long session away from the top; it must not
  // become a hit target (the messages under it stay selectable/pressable).
  expect(view.shows("id:conversation-top-collar")).toBe(true);
}, 120_000);

test("WEB: 390 长会话——视口与表头同宽对齐，无横向滚动、无表头叠字", async () => {
  const view = await app(390);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");
  const { header, viewport } = expectNoHeaderBleed(view, "390 bottom");
  expect(header.x).toBe(0);
  expect(header.width).toBe(390);
  expect(viewport.x).toBe(0);
  expect(viewport.width).toBe(390);
  // P11-05: no horizontal overflow, and every visible message leaf stays in
  // the viewport's width.
  for (const text of messageTexts(view).slice(0, 6)) {
    const box = view.layout(`text:${text}`);
    if (!box || box.clipped) continue;
    expect(box.x).toBeGreaterThanOrEqual(-1);
    expect(right(box)).toBeLessThanOrEqual(391);
  }
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  expectNoHeaderBleed(view, "390 scrolled up");
}, 120_000);

test("WEB: 短会话——贴底、无滚动条替代物、无回到底部，表头仍实底", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布准备周报");
  const header = view.layout("id:workspace-header");
  const viewport = view.layout("id:conversation-viewport");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  // P11-09: a short session has no "back to bottom" and no top fade.
  expect(view.shows("id:composer-back-to-bottom")).toBe(false);
  expect(view.shows("id:conversation-top-collar")).toBe(false);
  // The content is pinned to the bottom: its last row sits above the composer.
  const dock = view.layout("id:composer-dock");
  expect(dock).toBeDefined();
  const lastReply = view.layout("text:本周发布准备已基本就绪");
  if (lastReply) {
    expect(bottom(lastReply)).toBeLessThanOrEqual(dock!.y + 1);
  }
  expect(view.shows("id:composer-input")).toBe(true);
}, 120_000);

test("WEB: 返回会话——锚点行回到离开前的位置（±1px）", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  const anchor = messageTexts(view).find((text) => {
    const box = view.layout(`text:${text}`);
    return !!box && !box.clipped;
  });
  expect(anchor).toBeDefined();
  const before = view.layout(`text:${anchor!}`);
  expect(before).toBeDefined();

  // Leave for another session and come back: the store's per-session scroll
  // memory must restore the reader's place, not the bottom.
  await openSession(view, "发布准备周报");
  await view.wait(300);
  await openSession(view, "1000 条消息（压测）");
  await view.wait(700);
  const after = view.layout(`text:${anchor!}`);
  expect(after).toBeDefined();
  // P11-07: same anchor, same place within a pixel.
  expect(Math.abs(after!.y - before!.y)).toBeLessThanOrEqual(1);
  expectNoHeaderBleed(view, "restored");
}, 120_000);

test("WEB: 失败横幅——视口下移而不把正文顶进表头", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "生成发布说明");
  const header = view.layout("id:workspace-header");
  const viewport = view.layout("id:conversation-viewport");
  const banners = view.layout("id:conversation-banners");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  // P11-08 (static form): the banner dock sits below the viewport and the
  // viewport still starts at the header's bottom edge.
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  if (banners) expect(banners.y).toBeGreaterThanOrEqual(bottom(viewport!) - 1);
  expect(view.texts()).toContain("这次运行失败了");
  // The banner and the history sentence are below the clip box; nothing the
  // reader can read sits between the header's bottom and the viewport's top.
  for (const text of ["模型服务限流，约 30 秒后可重试。", "这次运行没有完成；原因与重试见失败横幅。"]) {
    const box = view.layout(`text:${text}`);
    expect(box).toBeDefined();
    expect(box!.y).toBeGreaterThanOrEqual(viewport!.y - 1);
  }
}, 120_000);

test("WEB: 只读会话——裁剪盒与滚动照常，表头下显示只读徽标", async () => {
  const view = await open("../embed/chat-view.harness.tsx", {
    width: 390,
    height: 844,
    host: { params: { scenario: "readonly", session: "stress-1000", fixture: true, stress: 1000 } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:conversation-readonly", { timeout: 30_000 });
  await view.waitFor("id:conversation-viewport", { timeout: 30_000 });
  const badge = view.layout("id:conversation-readonly");
  const viewport = view.layout("id:conversation-viewport");
  expect(badge).toBeDefined();
  expect(viewport).toBeDefined();
  // The read-only statement is above the clip box, not inside the scroll.
  expect(badge!.y + badge!.height).toBeLessThanOrEqual(viewport!.y + 1);
  expect(view.texts()).toContain("只读");
  expect(view.shows("id:composer-input")).toBe(false);
  // The history is still a scrolling surface: the same viewport and list.
  expect(view.shows("id:conversation-list")).toBe(true);
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  const headerLike = badge!;
  for (const text of messageTexts(view)) {
    const box = view.layout(`text:${text}`);
    if (!box || box.clipped) continue;
    expect(box.y).toBeGreaterThanOrEqual(headerLike.y + headerLike.height - 1);
  }
  // Script-generated evidence for the one changed surface that only exists in
  // the embed host (the app never mounts a read-only session).
  await view.screenshot(
    "../openspec/changes/keel-conversation-clipping/evidence/shots/after/readonly-390.png",
  );
}, 120_000);
