// Headless pixel geometry for the Editorial Workshop session index.
//
// The TUI host lays rows out on a terminal cell grid (a row measures one cell
// line, 32px here) and draws no side rail, so it cannot certify a 56px row or a
// 3px rail: the branch's own NEEDS records that TUI covers row presence and
// interactions, not pixel sizes. Registration is target-driven (#207's
// pattern): these cases run headless, where `layout()` reports real pixels, and
// report as skipped on a terminal target — never as a vacuous green.
//
//   cd web && nsh test src/screens/session-index-layout.test.tsx
import { expect, open, test } from "nsh/test";
import { box } from "../ui/kit";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

const openIndex = (width: number) =>
  open("../../App.tsx", {
    width,
    height: 844,
    host: { params: { fixture: true } },
  });

pixelTest("HEADLESS: desktop session index rows are 56px and the selected rail stays in place", async () => {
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

pixelTest("HEADLESS: phone session index preserves the 56px row and touch-size create action", async () => {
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
