// Streaming sliding window + sentinel-driven loading (jixoai/keel#681).
//
// The stress fixture is 500 turns, so the 100-turn default window leaves 400
// turns on the older side. The harness logs every window state change
// (`win:<loadedTurns>:<hasOlder>:<hasNewer>:<tailBoundarySeq>`), which these
// cases read together with the rendered transcript:
//   - initial paint is the newest 100-turn page (loadedTurns 100, hasOlder);
//   - jumping to the top puts the head sentinel in the viewport; while it stays
//     visible it keeps loading 100-turn pages until turn 1 (hasOlder false, the
//     sentinel row disappears);
//   - jumping to the end puts the tail sentinel in the viewport and pages newer
//     turns back in after the older prepends slid them out, until turn 500
//     (hasNewer false, the sentinel row disappears);
//   - a short session loads one page and mounts no sentinel.
import { expect, open, test } from "nsh/test";

const stressApp = async () =>
  open("../embed/chat-view.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { session: "stress-1000", fixture: true, stress: 1000, switch: true } },
  });

const hasText = (app: Awaited<ReturnType<typeof open>>, marker: string) =>
  app.texts().some((text) => text.startsWith(marker));

const winLogs = (app: Awaited<ReturnType<typeof open>>) =>
  app
    .texts()
    .filter((text) => text.startsWith("win:"))
    .map((text) => {
      const [, loaded, hasOlder, hasNewer, tail] = text.split(":");
      return { loaded: Number(loaded), hasOlder: hasOlder === "true", hasNewer: hasNewer === "true", tail: Number(tail) };
    });

test("TUI window: initial paint is the newest 100-turn page (401..500)", async () => {
  const app = await stressApp();
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.waitFor("text:/压测消息 500：/", { timeout: 10_000 });
  // First loaded window state: 100 loaded turns, older history exists, no
  // newer page. (A `win:0:false:false:0` placeholder is logged on close.)
  await app.waitFor("text:/win:100:true:false:0/", { timeout: 10_000 });
  expect(winLogs(app).find((row) => row.loaded > 0)).toEqual({ loaded: 100, hasOlder: true, hasNewer: false, tail: 0 });
  // Turn 1 is not loaded on first paint: the first loaded page is turns
  // 401..500 (the data-layer test pins the exact request; here the mounted
  // tail rows are the newest turns and turn 1 is absent).
  expect(hasText(app, "压测消息 1：")).toBe(false);
  // The head sentinel loads while visible: at the top it keeps paging until
  // the session start is reached and then the sentinel row disappears.
  await app.press("id:transcript-keyboard-hint");
  await app.keyboard.press("home");
  await app.waitFor("text:/压测消息 1：/", { timeout: 30_000 });
  await app.waitFor("id:conversation-sentinel-head", { state: "gone", timeout: 10_000 });
  expect(hasText(app, "压测消息 1：")).toBe(true);
}, 60_000);

test("TUI window: head sentinel stays in viewport and keeps loading older pages to turn 1", async () => {
  const app = await stressApp();
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.waitFor("text:/win:100:true:false:0/", { timeout: 10_000 });
  await app.waitFor("text:/压测消息 500：/", { timeout: 10_000 });

  // At the top the head sentinel is inside the viewport. While it remains
  // there, each 100-turn page load re-fires the viewability latch and the next
  // older page loads, until the session start is reached.
  await app.press("id:transcript-keyboard-hint");
  await app.keyboard.press("home");
  await app.waitFor("text:/压测消息 1：/", { timeout: 30_000 });
  // Older pages arrived in 100-turn steps; the window stayed capped at 300.
  const logs = winLogs(app);
  expect(logs.some((row) => row.loaded === 200 && row.hasOlder)).toBe(true);
  expect(logs.every((row) => row.loaded <= 300)).toBe(true);
  // Exhausted: hasOlder=false and the head sentinel row is gone.
  await app.waitFor("text:/win:300:false:true:/", { timeout: 10_000 });
  await app.waitFor("id:conversation-sentinel-head", { state: "gone", timeout: 10_000 });
  expect(app.texts()).not.toContain("正在加载更早的消息…");
}, 90_000);

test("TUI window: tail sentinel pages newer turns back in after older prepends slid them out", async () => {
  const app = await stressApp();
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.waitFor("text:/win:100:true:false:0/", { timeout: 10_000 });
  await app.press("id:transcript-keyboard-hint");
  await app.keyboard.press("home");
  await app.waitFor("text:/压测消息 1：/", { timeout: 30_000 });
  await app.waitFor("text:/win:300:false:true:/", { timeout: 10_000 });
  // The retained sliding window holds the oldest 300 turns; turn 500 is out.
  expect(hasText(app, "压测消息 500：")).toBe(false);
  // Jump to the end: the tail sentinel enters the viewport and loads the next
  // newer page; while it remains visible it keeps loading until the live tail
  // (500), where hasNewer=false and the sentinel disappears.
  await app.keyboard.press("end");
  await app.waitFor("text:/压测消息 500：/", { timeout: 30_000 });
  const logs = winLogs(app);
  // A newer-page load happened (tailBoundarySeq appeared) and the live tail
  // then cleared hasNewer (300:true:false:0 or the pre-load -> tail states).
  expect(logs.some((row) => row.tail > 0)).toBe(true);
  await app.waitFor("text:/win:300:true:false:0/", { timeout: 15_000 });
  await app.waitFor("id:conversation-sentinel-tail", { state: "gone", timeout: 10_000 });
  expect(app.texts()).not.toContain("正在加载更新的消息…");
}, 90_000);

test("TUI window: short session loads one page and mounts no sentinel", async () => {
  const app = await open("../embed/chat-view.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { session: "demo-chat", fixture: true } },
  });
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.waitFor("text:/帮我总结一下这周的发布准备情况/", { timeout: 10_000 });
  // The short session's only window state: hasOlder=false, hasNewer=false.
  await app.waitFor("text:/win:\\d+:false:false:0/", { timeout: 10_000 });
  const logs = winLogs(app);
  expect(logs.every((row) => row.hasOlder === false && row.hasNewer === false)).toBe(true);
  expect(app.shows("id:conversation-sentinel-head")).toBe(false);
  expect(app.shows("id:conversation-sentinel-tail")).toBe(false);
}, 60_000);
