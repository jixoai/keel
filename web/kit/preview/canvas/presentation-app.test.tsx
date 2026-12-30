// Isolated Presentation World (`web/kit/preview/canvas/presentation/App.tsx`):
// Dialog / AlertDialog / Sheet open on the real native window layer (the sg
// default `layer="window"`), NOT inside a canvas card's contained stage. The
// canvas container stage (`layer="container"`) belongs only to the canvas cards
// (ComponentsCanvas / world player); the Presentation World keeps its promise
// that the real Modal opens at the real layer.
import { expect, open, test } from "nsh/test";

const hasText = (texts: string[], value: string) => texts.some((text) => text.includes(value));

test("TUI: Presentation World opens Dialog/AlertDialog/Sheet on the real window layer, not a canvas container stage", async () => {
  const app = await open("./presentation/App.tsx", { width: 1280, height: 800 });

  // No canvas container stage is mounted: the real window-layer modal lives in
  // the hero stage's subtree, with the sg default window layer.
  await app.host.send("preview.present", { entryId: "Dialog", open: true });
  await app.waitFor("id:presentation-hero-stage >> role:dialog[对话框]");
  expect(app.count("id:canvas-overlay-stage-Dialog")).toBe(0);
  expect(app.count("id:layer-specimen-dialog-stage")).toBe(0);
  expect(app.accessibility("id:presentation-hero-stage >> role:dialog[对话框]")?.description).toBe("说明文字");
  expect(hasText(app.texts(), "对话框内容")).toBe(true);
  await app.press("role:dialog[对话框] >> label:关闭");
  await app.waitFor("role:dialog[对话框]", { state: "gone" });

  await app.host.send("preview.present", { entryId: "AlertDialog", open: true });
  await app.waitFor("id:presentation-hero-stage >> role:alertdialog[删除这个会话？]");
  expect(app.count("id:canvas-overlay-stage-AlertDialog")).toBe(0);
  expect(app.count("id:layer-specimen-alert-stage")).toBe(0);
  await app.press("role:alertdialog[删除这个会话？] >> label:取消");
  await app.waitFor("role:alertdialog[删除这个会话？]", { state: "gone" });

  await app.host.send("preview.present", { entryId: "Sheet", open: true });
  await app.waitFor("id:presentation-hero-stage >> role:dialog[筛选]");
  expect(app.count("id:canvas-overlay-stage-Sheet")).toBe(0);
  expect(app.count("id:layer-specimen-sheet-stage")).toBe(0);
  expect(hasText(app.texts(), "抽屉内容")).toBe(true);
  await app.press("role:dialog[筛选] >> label:关闭");
  await app.waitFor("role:dialog[筛选]", { state: "gone" });
});

test("TUI: Presentation World non-forced entry keeps its real trigger and opens the window-layer modal on press", async () => {
  const app = await open("./presentation/App.tsx", { width: 1280, height: 800 });
  await app.host.send("preview.present", { entryId: "Dialog", open: false });
  await app.waitFor("id:presentation-hero-stage");
  // The Presentation World renders the hero plus variant/state replay stages
  // (each a real adapter trigger); press the hero's own trigger.
  await app.waitFor("id:presentation-hero-stage >> id:canvas-overlay-trigger-Dialog >> nth=0");
  // Not forced open: closed shows no role dialog and no container stage.
  expect(app.count("role:dialog[对话框]")).toBe(0);
  expect(app.count("id:canvas-overlay-stage-Dialog")).toBe(0);
  // The trigger is the real window-layer path (no canvas container stage).
  await app.press("id:presentation-hero-stage >> id:canvas-overlay-trigger-Dialog >> nth=0");
  await app.waitFor("id:presentation-hero-stage >> role:dialog[对话框]");
  expect(app.count("id:canvas-overlay-stage-Dialog")).toBe(0);
  await app.press("role:dialog[对话框] >> label:关闭");
  await app.waitFor("role:dialog[对话框]", { state: "gone" });
  // The Presentation World replay button reopens the same real modal.
  await app.press("id:presentation-layer-open");
  await app.waitFor("id:presentation-hero-stage >> role:dialog[对话框]");
  expect(app.count("id:canvas-overlay-stage-Dialog")).toBe(0);
});
