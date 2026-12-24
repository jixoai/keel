// TUI acceptance for Slice B's pinned sg AI Elements on the composer,
// attachment row and welcome surface (Owner #604 / change
// keel-ai-elements-adoption). Each assertion reads the app a reader sees:
// sg `ComposerFooter`/`ComposerFooterEnd` wrapping the toolbar with every
// `composer-*` selector kept, sg `Attachment` row root + terminal face on the
// fixture attachment (the five projection states are pinned by
// attachment-row.tui.test.tsx + the web harness), sg `Suggestion` rows on the
// welcome surface with prefill-only semantics.
import { expect, open, test } from "nsh/test";

const openApp = async (width = 1280) => {
  const app = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  return app;
};

test("TUI: 工具栏位于 sg ComposerFooter/ComposerFooterEnd，控件与 testID 保持", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 会议纪要整理");
  await app.press("label:打开会话 会议纪要整理");
  await app.waitFor("id:composer-input");
  await app.waitFor("id:composer-stop");

  // The toolbar row is the sg ComposerFooter root with the trailing cluster in
  // ComposerFooterEnd; the controls inside keep their ids/roles.
  expect(app.shows("id:composer-footer")).toBe(true);
  expect(app.shows("id:composer-footer-end")).toBe(true);
  expect(app.shows("id:composer-attach")).toBe(true);
  expect(app.shows("id:composer-mode")).toBe(true);
  expect(app.shows("id:composer-mode-queue")).toBe(true);
  expect(app.shows("id:composer-mode-guide")).toBe(true);
  expect(app.shows("id:composer-stop")).toBe(true);
  expect(app.shows("id:composer-send")).toBe(true);
  // The footer is INSIDE the composer shell (ComposerSurface) and the shell's
  // testID is kept.
  expect(app.shows("id:composer-surface")).toBe(true);
  const shell = app.layout("id:composer-surface");
  const footer = app.layout("id:composer-footer");
  expect(shell).toBeDefined();
  expect(footer).toBeDefined();
  expect(footer!.y).toBeGreaterThanOrEqual(shell!.y);
  expect(footer!.y + footer!.height).toBeLessThanOrEqual(shell!.y + shell!.height + 1);

  // Mode switch still flips the selected delivery control in both directions
  // (the effective mode is a control for an active run only; the sending
  // path itself is pinned by conversation.tui.test.tsx "运行中的队列、引导与停止
  // 保留明确状态" — here the toolbar row keeps the Tabs contract).
  await app.press("id:composer-mode-guide");
  expect(app.accessibility("id:composer-mode-guide")?.selected).toBe(true);
  expect(app.accessibility("id:composer-mode-queue")?.selected).toBe(false);
  await app.press("id:composer-mode-queue");
  expect(app.accessibility("id:composer-mode-queue")?.selected).toBe(true);
  expect(app.accessibility("id:composer-mode-guide")?.selected).toBe(false);
});

test("TUI: 附件行使用 sg Attachment 家族并保留五态/权限面/缩略图占位", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 发布审批");
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:approval-card", { timeout: 15_000 });

  // The root carries `attachment-<id>` with the sg Attachment state mapping:
  // a ready fixture row is `done` (no error edge), and the facts (title,
  // size, mime, download action) stay rendered inside AttachmentContent.
  expect(app.shows("id:attachment-local-0")).toBe(true);
  expect(app.shows("label:附件 demo-shot.png")).toBe(true);
  expect(app.shows("text:demo-shot.png")).toBe(true);
  expect(app.shows("text:38 KB")).toBe(true);
  expect(app.shows("text:image/png")).toBe(true);
  expect(app.shows("label:下载附件 demo-shot.png")).toBe(true);
  expect(app.shows("id:attachment-delivery")).toBe(true);

  // The terminal target keeps the Keel text face (the same five states reach
  // both hosts) and draws no thumbnail block; the pending-thumb skeleton is
  // absent because the fixture's demo-shot asset is already a ready source.
  expect(app.shows("id:attachment-terminal-face")).toBe(true);
  expect(app.shows("id:attachment-thumb-pending")).toBe(false);
  expect(app.shows("id:attachment-thumb-failed")).toBe(false);
});

test("TUI: 欢迎建议使用 sg Suggestion rows 且只预填不发送", async () => {
  const app = await openApp();
  await app.waitFor("id:session-row-demo-empty");
  await app.press("id:session-row-demo-empty");
  await app.waitFor("id:conversation-welcome");
  await app.waitFor("id:composer-input");
  expect(app.shows("id:conversation-welcome-title")).toBe(true);

  // Each row is the sg Suggestion row with its per-item testID; its accessible
  // name is the suggestion text itself (sg's option label), no longer Keel's
  // old "填入建议，不会发送：" sentence.
  const first = "先问我几句，再帮我梳理今天的优先事项";
  expect(app.accessibility("id:conversation-welcome-suggestion-1")?.name).toBe(first);
  expect(app.accessibility("id:conversation-welcome-suggestion-2")?.role).toBe("button");
  expect(app.accessibility("id:conversation-welcome-suggestion-3")?.role).toBe("button");
  // Rows are stacked full width, not wrapped pills: three rows occupy three
  // distinct bands inside the welcome column.
  const rows = [1, 2, 3].map((i) => app.layout(`id:conversation-welcome-suggestion-${i}`));
  expect(rows.every((row) => row !== null)).toBe(true);
  expect(rows[0]!.y).toBeLessThan(rows[1]!.y);
  expect(rows[1]!.y).toBeLessThan(rows[2]!.y);
  expect(rows[0]!.width).toBeGreaterThanOrEqual(rows[0]!.height);

  // Prefill only: press a row, the draft becomes its text, nothing is sent and
  // the welcome stays mounted.
  await app.press("id:conversation-welcome-suggestion-1");
  await app.waitFor(`text:/${first}/`);
  expect(app.value("id:composer-input")).toBe(first);
  expect(app.shows("id:conversation-welcome")).toBe(true);
  expect(app.texts()).not.toContain("发送中");
});
