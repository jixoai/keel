// TUI gate for the three Sandbox grant panels (change keel-work-ia C.4).
//
// The harness answers the real `KeelHttp` parsing path. What is pinned:
//   - the five states of each panel (loading, empty, error, permission,
//     read-only, success);
//   - the source vocabulary of the Bot panel: only a `bot` row is editable;
//   - the Session panel's candidates are the Bot's effective set, and the
//     server's `sandbox_not_authorized` refusal is a sentence;
//   - a write re-reads the server's list (no local mutation stands in).
import { expect, open, test } from "nsh/test";

const HARNESS = "./sandbox-grants.harness.tsx";
const joined = (app: { texts(): string[] }): string => app.texts().join("\n");

const openScenario = (scenario: string) => open(HARNESS, { host: { params: { scenario } } });

test("TUI: 项目 Sandbox——成功态列出授权、设备与所有者，并可移除", async () => {
  const app = await openScenario("project");
  await app.waitFor("id:project-sandboxes-list");
  const text = joined(app);
  expect(text).toContain("sandbox://local/support");
  expect(text).toContain("Device local");
  expect(text).toContain("Owner owner");
  expect(text).toContain("Read · Write");
  await app.press("id:project-sandbox-sandbox://local/support-remove");
  await app.waitFor("id:project-sandboxes-empty");
  expect(app.shows("id:project-sandbox-sandbox://local/support")).toBe(false);
});

test("TUI: 项目 Sandbox——添加一个 Sandbox 走服务端并重读列表", async () => {
  const app = await openScenario("project");
  await app.waitFor("id:project-sandboxes-list");
  await app.press("id:project-sandboxes-add-value");
  await app.press("label:sandbox://local/kb");
  await app.press("id:project-sandboxes-add-submit");
  await app.waitFor("id:project-sandbox-sandbox://local/kb");
  expect(joined(app)).toContain("sandbox://local/kb");
});

test("TUI: 项目 Sandbox——空态、错误态、权限态、只读态", async () => {
  const empty = await openScenario("project-empty");
  await empty.waitFor("id:project-sandboxes-empty");
  expect(joined(empty)).toContain("No Sandboxes linked");

  const failed = await openScenario("project-error");
  await failed.waitFor("id:project-sandboxes-error");
  expect(failed.shows("id:project-sandboxes-retry")).toBe(true);

  const denied = await openScenario("project-permission");
  await denied.waitFor("id:project-sandboxes-permission");
  expect(joined(denied)).toContain("project.read");
  expect(denied.shows("id:project-sandboxes-empty")).toBe(false);

  const readonly = await openScenario("project-readonly");
  await readonly.waitFor("id:project-sandboxes-readonly");
  expect(joined(readonly)).toContain("project.manage");
  expect(readonly.shows("id:project-sandboxes-add-submit")).toBe(false);
});

test("TUI: 项目 Sandbox——有 project.manage 但无 sandbox.read 时 Add 说出缺的键", async () => {
  // The candidate list IS the sandbox tree: without `sandbox.read` the picker
  // must not read as "no Sandboxes exist"; it names the missing key and offers
  // no Add at all.
  const app = await openScenario("project-grant-only");
  await app.waitFor("id:project-sandboxes-add-permission");
  expect(joined(app)).toContain("sandbox.read");
  expect(app.shows("id:project-sandboxes-add-submit")).toBe(false);
  expect(app.shows("id:project-sandboxes-add-value")).toBe(false);
});

test("TUI: Bot 面板——有效集合带来源，只有 bot 行可改", async () => {
  const app = await openScenario("bot");
  await app.waitFor("id:bot-sandboxes-list");
  const text = joined(app);
  expect(text).toContain("Owner / OwnerBot");
  expect(text).toContain("Project group");
  expect(text).toContain("Bot extra grant");
  // The owner row and the project row are read-only: no remove action.
  expect(app.shows("id:bot-sandbox-device://local-remove")).toBe(false);
  expect(app.shows("id:bot-sandbox-sandbox://local/support-remove")).toBe(false);
  // The bot row is editable.
  expect(app.shows("id:bot-sandbox-sandbox://local/kb-remove")).toBe(true);
  await app.press("id:bot-sandbox-sandbox://local/kb-remove");
  await app.waitFor("id:bot-sandboxes-list");
  expect(app.shows("id:bot-sandbox-sandbox://local/kb-remove")).toBe(false);
  // The effective row remains through its other source.
  expect(app.shows("id:bot-sandbox-sandbox://local/picked")).toBe(false);
});

test("TUI: Bot 面板——五态齐全", async () => {
  const empty = await openScenario("bot-empty");
  await empty.waitFor("id:bot-sandboxes-empty");
  expect(joined(empty)).toContain("This Bot has no Sandbox grants");

  const failed = await openScenario("bot-error");
  await failed.waitFor("id:bot-sandboxes-error");

  const denied = await openScenario("bot-permission");
  await denied.waitFor("id:bot-sandboxes-permission");
  expect(joined(denied)).toContain("sandbox.read");

  const readonly = await openScenario("bot-readonly");
  await readonly.waitFor("id:bot-sandboxes-readonly");
  expect(joined(readonly)).toContain("sandbox.manage");
});

test("TUI: 会话 Bash Sandbox——候选只来自 Bot 有效授权", async () => {
  const app = await openScenario("session");
  await app.waitFor("id:session-sandboxes-list");
  expect(joined(app)).toContain("sandbox://local/support");
  await app.press("id:session-sandboxes-add-value");
  // The candidate list is the Bot's effective set minus the selection: the
  // owner root and the bot-only child are offered.
  expect(app.shows("label:device://local")).toBe(true);
  expect(app.shows("label:sandbox://local/kb")).toBe(true);
  expect(app.shows("label:sandbox://local/support")).toBe(false);
  await app.press("label:sandbox://local/kb");
  await app.press("id:session-sandboxes-add-submit");
  await app.waitFor("id:session-sandbox-sandbox://local/kb");
});

test("TUI: 会话 Bash Sandbox——超出有效授权时显示服务端句子", async () => {
  const app = await openScenario("session-unauthorized");
  await app.waitFor("id:session-sandboxes-list");
  await app.press("id:session-sandboxes-add-value");
  await app.press("label:device://local");
  await app.press("id:session-sandboxes-add-submit");
  await app.waitFor("id:session-sandboxes-action-error");
  expect(joined(app)).toContain("outside the Bot's effective authorization");
});

test("TUI: 会话 Bash Sandbox——空态、错误态、权限态、只读态", async () => {
  const empty = await openScenario("session-empty");
  await empty.waitFor("id:session-sandboxes-empty");
  expect(joined(empty)).toContain("This session has no Bash Sandbox");

  const failed = await openScenario("session-error");
  await failed.waitFor("id:session-sandboxes-error");

  const denied = await openScenario("session-permission");
  await denied.waitFor("id:session-sandboxes-permission");
  expect(joined(denied)).toContain("sandbox.read");

  const readonly = await openScenario("session-readonly");
  await readonly.waitFor("id:session-sandboxes-readonly");
  expect(readonly.shows("id:session-sandboxes-add-submit")).toBe(false);
});

test("TUI: Bot 授权 Sheet——sg-v2.1.0 单次构造，面板只读一次 (#111)", async () => {
  // Pinned sg-v2.1.0 memoizes Sheet's lazy children with `computed()`, so one
  // open constructs the panel once and its mount effect reads the Bot list and
  // the device list once each (the earlier pin constructed twice: bot=2/device=2).
  const app = await openScenario("bot-sheet");
  await app.waitFor("id:open-bot-sheet");
  expect(joined(app)).toContain("bot=0 device=0");
  await app.press("id:open-bot-sheet");
  await app.waitFor("id:bot-sandboxes-empty");
  await app.wait(400);
  expect(joined(app)).toContain("bot=1 device=1");
  // A second open builds once more: 2, never 4.
  await app.press("label:关闭");
  await app.waitFor("id:bot-sandboxes-empty", { state: "gone" });
  await app.press("id:open-bot-sheet");
  await app.waitFor("id:bot-sandboxes-empty");
  await app.wait(400);
  expect(joined(app)).toContain("bot=2 device=2");
});
