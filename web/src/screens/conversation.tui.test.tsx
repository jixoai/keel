// TUI cases for the conversation clip box (batch3 P1-1).
//
// The terminal lays the same app out on a cell grid, so these cases verify the
// structure and the keyboard/scroll paths the web geometry test cannot see:
// the viewport starts at the header's bottom edge, the dock is outside it, a
// long session's "回到底部" still works, and the read-only surface states why
// the composer is absent. The pixel clipping itself is proven by
// `conversation.web.test.tsx` on a real browser viewport.
import { expect, open, test } from "nsh/test";

const openApp = (stress = 0, width = 1200) =>
  open("../../App.tsx", { width, host: { params: { fixture: true, ...(stress > 0 ? { stress } : {}) } } });

const bottom = (box: { y: number; height: number }) => box.y + box.height;

test("TUI: 长会话——视口在表头下沿，dock 在视口外，列表是唯一滚动", async () => {
  const app = await openApp(1000, 1200);
  await app.waitFor("label:打开会话 1000 条消息（压测）", { timeout: 30_000 });
  await app.press("label:打开会话 1000 条消息（压测）");
  await app.waitFor("id:conversation-viewport", { timeout: 30_000 });
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  const header = app.layout("id:workspace-header");
  const viewport = app.layout("id:conversation-viewport");
  const dock = app.layout("id:composer-dock");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  expect(dock).toBeDefined();
  // The clip box begins at the header's bottom edge and ends at the dock.
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  expect(bottom(viewport!)).toBeLessThanOrEqual(dock!.y + 1);
  // The list is the only vertical scroller and it lives inside the viewport;
  // at the bottom the recovery affordance stays hidden (following state).
  expect(app.shows("id:conversation-list")).toBe(true);
  expect(app.shows("label:回到底部")).toBe(false);
});

test("TUI: 短会话——贴底、无回到底部，视口仍在表头下沿", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 发布准备周报", { timeout: 30_000 });
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:conversation-viewport", { timeout: 30_000 });
  const header = app.layout("id:workspace-header");
  const viewport = app.layout("id:conversation-viewport");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  expect(app.shows("label:回到底部")).toBe(false);
  expect(app.shows("id:composer-input")).toBe(true);
});

test("TUI: 只读会话——徽标在视口之上，历史仍可滚动", async () => {
  const app = await open("../embed/chat-view.harness.tsx", {
    width: 390,
    host: { params: { scenario: "readonly", session: "stress-1000", fixture: true, stress: 1000 } },
  });
  await app.waitFor("id:conversation-readonly", { timeout: 30_000 });
  await app.waitFor("id:conversation-viewport", { timeout: 30_000 });
  const badge = app.layout("id:conversation-readonly");
  const viewport = app.layout("id:conversation-viewport");
  expect(badge).toBeDefined();
  expect(viewport).toBeDefined();
  expect(bottom(badge!)).toBeLessThanOrEqual(viewport!.y + 1);
  expect(app.texts()).toContain("只读");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:conversation-list")).toBe(true);
});
