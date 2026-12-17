// Frozen chat surface (change keel-session-freeze): the composer is replaced
// by a lock banner naming actor + reason, history/queue stay readable, and the
// freeze/unfreeze action is gated by can("session.freeze") plus ownership.
import { expect, open, test } from "nsh/test";

/** Wait for a state that arrives asynchronously (the harness clears the lock
 * after a tick). Fails with a clear message instead of hanging the suite. */
async function waitUntil(predicate: () => boolean, timeoutMs = 4000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  throw new Error("state did not settle in time");
}

const screenOf = (view: { texts: () => string[] }) => view.texts().join("\n");

const openHarness = (scenario: string) =>
  open("./session-freeze.harness.tsx", {
    width: 1200,
    // The suite drives the product by its Chinese labels; the host default is
    // en-US, so pin the copy under test instead of matching either language.
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });

test("冻结空会话：空态仍在，锁在下方，不出现 composer", async () => {
  const app = await openHarness("frozen");
  await app.waitFor("id:session-frozen-banner");
  await app.waitFor("id:frozen-queue");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:session-unfreeze")).toBe(true);
  expect(app.texts().join("\n")).toContain("冻结者 · 等待安全复核");
  expect(app.texts().join("\n")).toContain("冻结前排队的输入");
});

test("冻结有历史的会话：transcript 仍在，消息文本可读，输入被锁替代", async () => {
  const app = await openHarness("history");
  await app.waitFor("id:conversation-list");
  await app.waitFor("id:session-frozen-banner");

  expect(app.texts().join("\n")).toContain("冻结前的历史问题");
  expect(app.texts().join("\n")).toContain("冻结前的历史回答");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:session-frozen-banner")).toBe(true);
});

test("冻结不替代权限态：缺少 session.freeze 只隐藏动作，锁和历史仍在", async () => {
  const app = await openHarness("no-permission");
  await app.waitFor("id:session-frozen-banner");

  expect(app.shows("id:session-unfreeze")).toBe(false);
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.texts().join("\n")).toContain("会话已冻结");
  expect(app.texts().join("\n")).not.toContain("无权限读取会话");
});

test("会话列表：冻结会话留在列表并带只读锁标记", async () => {
  const app = await openHarness("list");
  await app.waitFor("id:session-list");
  await app.waitFor("id:session-frozen-s-frozen");

  expect(app.texts().join("\n")).toContain("冻结会话");
  expect(app.texts().join("\n")).toContain("只读");
});
// P1-A (change keel-session-freeze): a frozen session accepts no action, so the
// settled turn must not offer 重试 at all — the server would answer 409
// session_frozen, and "entry point that errors" is the dishonest shape. The
// control returns when the lock clears.
test("冻结时重试控件不出现，解冻后恢复", async () => {
  const app = await openHarness("history-unfrozen");
  await app.waitFor("id:conversation-list");
  await app.waitFor("id:session-frozen-banner");

  // Frozen: the lock is in force, the retry control is absent.
  expect(app.shows("label:重试本回合")).toBe(false);
  expect(screenOf(app)).not.toContain("重试");

  // Unfreeze (the harness clears the projection after 400ms): the control
  // returns without a reload, and the lock banner is gone.
  await waitUntil(() => app.shows("label:重试本回合"));
  expect(app.shows("id:session-frozen-banner")).toBe(false);
  expect(screenOf(app)).toContain("重试");
});
