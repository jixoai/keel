// Headless/web geometry for the Editorial Workshop session index.
// TUI is reserved for row presence and interactions; pixel sizes are asserted here.
import { expect, open, test } from "nsh/test";
import { box } from "../ui/kit";

const openIndex = (width: number) =>
  open("../../App.tsx", {
    width,
    height: 844,
    host: { params: { fixture: true } },
  });

test("HEADLESS: desktop session index rows are 56px and the selected rail stays in place", async () => {
  const app = await openIndex(1280);
  await app.waitFor("id:session-row-demo-chat", { timeout: 30_000 });

  const rowBefore = app.layout("id:session-row-demo-chat");
  expect(rowBefore).toBeDefined();
  expect(rowBefore!.height).toBeGreaterThanOrEqual(56);
  expect(rowBefore!.hidden).toBe(false);
  expect(rowBefore!.clipped).toBe(false);

  await app.press("id:session-row-demo-chat");
  await app.waitFor("id:conversation-viewport");
  const selectedRow = app.layout("id:session-row-demo-chat");
  const selectedRail = app.layout("id:session-row-rail-demo-chat");
  expect(selectedRow).toBeDefined();
  expect(selectedRail).toBeDefined();
  expect(selectedRow!.height).toBeGreaterThanOrEqual(56);
  expect(selectedRail!.width).toBe(box.selectionRail);
  expect(selectedRail!.height).toBeGreaterThan(0);
  expect(selectedRow!.hidden).toBe(false);
  expect(selectedRow!.clipped).toBe(false);
});

test("HEADLESS: phone session index preserves the 56px row and touch-size create action", async () => {
  const app = await openIndex(390);
  await app.waitFor("id:session-row-demo-chat", { timeout: 30_000 });

  const row = app.layout("id:session-row-demo-chat");
  const create = app.layout("id:session-new");
  expect(row).toBeDefined();
  expect(create).toBeDefined();
  expect(row!.height).toBeGreaterThanOrEqual(56);
  expect(row!.hidden).toBe(false);
  expect(row!.clipped).toBe(false);
  expect(create!.height).toBeGreaterThanOrEqual(44);
  expect(create!.hidden).toBe(false);
  expect(create!.clipped).toBe(false);
});
