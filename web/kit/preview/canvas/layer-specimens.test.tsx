// The main canvas cards for Dialog / AlertDialog / Sheet render the REAL Keel
// adapters with the additive sg-v2.12.0 `layer="container"` inside a positioned
// bounded stage (not hand-drawn look-alike cards, and not the window layer).
import { expect, open, test } from "nsh/test";

test("TUI: main-canvas layer specimens render the real contained Dialog, AlertDialog and Sheet", async () => {
  const app = await open("./layer-specimens.harness.tsx", { width: 900, height: 800 });
  // Each stage hosts the contained layer's own pane/backdrop; the stage-scoped
  // role selectors prove the real component is inside the stage, not a look-alike
  // or the native window layer.
  await app.waitFor("id:layer-specimen-dialog-stage");
  const dialog = app.layout("id:layer-specimen-dialog-stage >> role:dialog[对话框]");
  const dialogStage = app.layout("id:layer-specimen-dialog-stage")!;
  expect(dialog).not.toBe(null);
  // The stage holds the whole real pane (220 pt), not a clipped look-alike:
  // the panel/footer must stay inside the stage bottom edge.
  expect(dialogStage.height).toBeGreaterThanOrEqual(220);
  const dialogPanel = app.layout("id:layer-specimen-dialog-panel")!;
  expect(dialogPanel.y + dialogPanel.height <= dialogStage.y + dialogStage.height + 1).toBe(true);
  expect(dialog!.x >= dialogStage.x && dialog!.y >= dialogStage.y && dialog!.x + dialog!.width <= dialogStage.x + dialogStage.width && dialog!.y + dialog!.height <= dialogStage.y + dialogStage.height).toBe(true);
  expect(app.accessibility("id:layer-specimen-dialog-stage >> role:dialog[对话框]")?.description).toBe("说明文字");
  const alert = app.layout("id:layer-specimen-alert-stage >> role:alertdialog[删除这个会话？]");
  const alertStage = app.layout("id:layer-specimen-alert-stage")!;
  expect(alert).not.toBe(null);
  const alertPanel = app.layout("id:layer-specimen-alert-panel")!;
  expect(alertPanel.y + alertPanel.height <= alertStage.y + alertStage.height + 1).toBe(true);
  expect(alert!.x >= alertStage.x && alert!.y >= alertStage.y && alert!.x + alert!.width <= alertStage.x + alertStage.width && alert!.y + alert!.height <= alertStage.y + alertStage.height).toBe(true);
  const sheet = app.layout("id:layer-specimen-sheet-stage >> role:dialog[筛选]");
  const sheetStage = app.layout("id:layer-specimen-sheet-stage")!;
  expect(sheet).not.toBe(null);
  const sheetPanel = app.layout("id:layer-specimen-sheet-panel")!;
  expect(sheetPanel.y + sheetPanel.height <= sheetStage.y + sheetStage.height + 1).toBe(true);
  expect(sheet!.x >= sheetStage.x && sheet!.y >= sheetStage.y && sheet!.x + sheet!.width <= sheetStage.x + sheetStage.width && sheet!.y + sheet!.height <= sheetStage.y + sheetStage.height).toBe(true);
  // The contained faces are not on a native modal window layer.
  expect(app.shows("id:layer-specimen-dialog-backdrop")).toBe(true);
  expect(app.shows("id:layer-specimen-sheet-backdrop")).toBe(true);
});
