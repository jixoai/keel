// TUI gate for the Books/chrome Weight state rendering (issue #717).
//
// Each case mounts the production Weight in a state declared by its machine
// (see weights.harness.tsx) and asserts the visible face of that state. The
// negative control proves the assertions can actually fail.
import { expect, open, test } from "nsh/test";

const openWeight = (weight: string, state: string) =>
  open("./weights.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { weight, state } },
  });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

test("TUI: negative control — a missing selector fails", async () => {
  const app = await openWeight("native-admin-gate", "native-checking");
  await app.waitFor("id:weights-harness");
  expect(app.shows("id:does-not-exist")).toBe(false);
  let threw = false;
  try {
    await app.waitFor("id:does-not-exist", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
}, 60_000);

test("TUI: NativeAdminGate — checking / offline / unavailable", async () => {
  const checking = await openWeight("native-admin-gate", "native-checking");
  await checking.waitFor("id:native-admin-loading");
  expect(screenOf(checking)).toContain("正在以本机管理员进入");
  expect(checking.shows("id:login-username")).toBe(false);

  const offline = await openWeight("native-admin-gate", "native-offline");
  await offline.waitFor("id:native-admin-offline");
  expect(screenOf(offline)).toContain("无法连接本机 Keel 服务");
  expect(offline.shows("id:native-admin-retry")).toBe(true);

  const unavailable = await openWeight("native-admin-gate", "native-unavailable");
  await unavailable.waitFor("id:native-admin-unavailable");
  expect(screenOf(unavailable)).toContain("本机管理员入口不可用");
  expect(unavailable.shows("id:native-admin-retry")).toBe(true);
}, 120_000);

test("TUI: ConnectionNotice — connecting / reconnecting / closed / hidden", async () => {
  const connecting = await openWeight("connection-notice", "connecting");
  await connecting.waitFor("id:app-chrome-connection");
  expect(screenOf(connecting)).toContain("连接中");

  const reconnecting = await openWeight("connection-notice", "reconnecting");
  await reconnecting.waitFor("id:app-chrome-connection");
  expect(screenOf(reconnecting)).toContain("正在重连");

  const closed = await openWeight("connection-notice", "closed");
  await closed.waitFor("id:app-chrome-connection");
  expect(screenOf(closed)).toContain("连接已断开");

  const hidden = await openWeight("connection-notice", "hidden");
  await hidden.waitFor("id:weights-harness");
  expect(hidden.shows("id:app-chrome-connection")).toBe(false);
}, 120_000);

test("TUI: LiveBadge — live / degraded / offline derive from transport facts", async () => {
  const live = await openWeight("live-badge", "live");
  await live.waitFor("id:books-live");
  expect(screenOf(live)).toContain("实时");

  const degraded = await openWeight("live-badge", "degraded");
  await degraded.waitFor("id:books-live");
  expect(screenOf(degraded)).toContain("重连中");

  const offline = await openWeight("live-badge", "offline");
  await offline.waitFor("id:books-live");
  expect(screenOf(offline)).toContain("离线");
}, 120_000);

test("TUI: ConfirmDialog — open / busy / failed / closed render distinct faces", async () => {
  const openState = await openWeight("confirm-dialog", "open");
  await openState.waitFor("id:weights-confirm-dialog");
  expect(screenOf(openState)).toContain("删除会话？");
  expect(openState.shows("id:weights-confirm-dialog-busy")).toBe(false);
  expect(openState.shows("id:weights-confirm-dialog-failure")).toBe(false);
  expect(openState.enabled("id:weights-confirm-dialog-confirm")).toBe(true);

  // busy: spinner + retrying line; the busy face is distinct from open.
  const busy = await openWeight("confirm-dialog", "busy");
  await busy.waitFor("id:weights-confirm-dialog-busy");
  expect(screenOf(busy)).toContain("重试中");
  expect(busy.shows("id:weights-confirm-dialog-failure")).toBe(false);

  // failed: the error Alert shows and the confirm becomes a retry.
  const failed = await openWeight("confirm-dialog", "failed");
  await failed.waitFor("id:weights-confirm-dialog-failure");
  expect(screenOf(failed)).toContain("服务暂时没有响应");
  expect(screenOf(failed)).toContain("重试");
  expect(failed.shows("id:weights-confirm-dialog-busy")).toBe(false);

  // closed: nothing renders.
  const closed = await openWeight("confirm-dialog", "closed");
  await closed.waitFor("id:weights-harness");
  expect(closed.shows("id:weights-confirm-dialog")).toBe(false);
}, 120_000);

test("TUI: ConfirmDialog — pressing confirm closes the dialog on the success path", async () => {
  const ok = await openWeight("confirm-dialog", "open");
  await ok.waitFor("id:weights-confirm-dialog-confirm");
  await ok.press("id:weights-confirm-dialog-confirm");
  await ok.waitFor("id:weights-confirm-dialog", { state: "gone" });
}, 120_000);
