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
});
