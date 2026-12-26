// Focused TUI coverage for the queue preview. TUI asserts visibility and
// content only; the terminal engine does not certify pixel heights.
//
// The queue is the server projection (`pendingInputs[]`, #238): the preview
// presents what the projection answers. The fixture transport keeps the
// optimistic stack, so this suite proves the presentation surface, not the
// server read (store.cards.test.ts). The card's title is asserted; its
// description deliberately is not, because the composer's idle hint renders the
// same sentence and a text match would not tell the two apart.
import { expect, open, test } from "nsh/test";

test("TUI: the running-session queue preview presents the pending cards", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 会议纪要整理", { timeout: 30_000 });
  // The row press must open the conversation (the terminal row menu is a
  // short text button at the right edge; it must not cover the row centre —
  // CI run 49990426821 caught a wide terminal menu swallowing this press).
  await app.press("label:打开会话 会议纪要整理");
  await app.waitFor("id:conversation-panel", { timeout: 30_000 });
  await app.waitFor("id:composer-input");
  await app.waitFor("id:composer-stop");
  const runningStop = app.layout("id:composer-stop");
  expect(runningStop).toBeDefined();
  expect(runningStop!.hidden).toBe(false);
  expect(runningStop!.clipped).toBe(false);
  expect(app.shows("id:composer-send")).toBe(true);

  await app.type("id:composer-input", "queue preview boundary check");
  await app.press("id:composer-send");
  await app.waitFor("id:composer-queue-item-1");

  expect(app.texts()).toContain("待发送");
  expect(app.texts()).toContain("queue preview boundary check");
  for (const id of ["composer-queue", "composer-queue-count", "composer-queue-item-1"]) {
    const box = app.layout(`id:${id}`);
    expect(box).toBeDefined();
    expect(box!.hidden).toBe(false);
    expect(box!.clipped).toBe(false);
  }
  // While the queue preview is present the run is still active: Stop and
  // Send both stay mounted and visible (taste review P1: busy composer must
  // never lose its primary controls).
  for (const id of ["composer-stop", "composer-send"]) {
    const box = app.layout(`id:${id}`);
    expect(box).toBeDefined();
    expect(box!.hidden).toBe(false);
    expect(box!.clipped).toBe(false);
  }
  // Owner #604: the toolbar row is sg ComposerFooter/ComposerFooterEnd with
  // the mode Tabs inside; switching Guide flips the selected tab and back to
  // Queue restores it (the delivery control stays functional).
  expect(app.shows("id:composer-footer")).toBe(true);
  expect(app.shows("id:composer-footer-end")).toBe(true);
  expect(app.shows("id:composer-mode-queue")).toBe(true);
  expect(app.shows("id:composer-mode-guide")).toBe(true);
  expect(app.accessibility("id:composer-mode-queue")?.selected).toBe(true);
  await app.press("id:composer-mode-guide");
  await app.waitUntil(() => app.accessibility("id:composer-mode-guide")?.selected === true, { timeout: 5000 });
  expect(app.accessibility("id:composer-mode-queue")?.selected).toBe(false);
  await app.press("id:composer-mode-queue");
  await app.waitUntil(() => app.accessibility("id:composer-mode-queue")?.selected === true, { timeout: 5000 });
  expect(app.accessibility("id:composer-mode-guide")?.selected).toBe(false);
});

test("TUI: the running turn's input is not presented as a 待发送 card (#656)", async () => {
  // The view is the real projection's: the server's `pendingInputs[]` lists the
  // running (unconsumed) input `你好` and the queued `later`. Only `later` is a
  // card; if hydratePending regresses, both texts render here.
  const app = await open("./composer-queue-truth.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:composer-queue");
  await app.waitFor("id:composer-queue-item-1");
  expect(app.texts()).toContain("later");
  expect(app.texts()).not.toContain("你好");
  expect(app.shows("text:你好")).toBe(false);
  // One card only: the queued input. The running input is not a second row.
  expect(app.shows("id:composer-queue-item-2")).toBe(false);
  const item = app.layout("id:composer-queue-item-1");
  expect(item).toBeDefined();
  expect(item!.hidden).toBe(false);
  expect(item!.clipped).toBe(false);
});
