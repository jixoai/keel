// The motion gate: reduced motion collapses durations and transform feedback,
// while every interaction still works. The probe prints what `useMotion()`
// returns; the interaction cases mount the real kit components with the same
// platform setting.
//
// One app per test (sg-v2.13.1 `check-test-practice`): each scenario has its
// own `test(...)` so the runner closes its app before the next test starts.
import { expect, open, test } from "nsh/test";

test("TUI: motion tokens — normal face", async () => {
  const normal = await open("./harness-motion.tsx");
  expect(normal.texts()).toContain("false|120|scale(0.98)|translateY(-1px)|fade");
});

test("TUI: motion tokens — reduced face", async () => {
  const reduced = await open("./harness-motion.tsx", { reducedMotion: true });
  expect(reduced.texts()).toContain("true|0|none|none|none");
});

test("TUI: reduced motion — a basic button press still works", async () => {
  const basic = await open("./harness-basic.tsx", { reducedMotion: true });
  await basic.press("id:btn-default");
  await basic.waitFor("text:/计数 1/");
});

test("TUI: reduced motion — dialog and sheet still open and close", async () => {
  const overlays = await open("./harness-overlay.tsx", { reducedMotion: true });
  await overlays.press("id:open-dialog");
  await overlays.waitFor("text:对话框内容");
  await overlays.press("id:dialog-cancel");
  await overlays.waitFor("text:对话框内容", { state: "gone" });

  await overlays.press("id:open-sheet");
  await overlays.waitFor("text:抽屉内容");
  await overlays.press("label:关闭");
  await overlays.waitFor("text:抽屉内容", { state: "gone" });
});
