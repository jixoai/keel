// The 团队与权限 page's five states (issue #145 review P1): the page has four
// different management keys, so it draws its own loading/permission/error
// faces (and does not mount the doors/queue behind them). Success is the
// shell's books fixture test; these cases pin the faces the page owns,
// including its empty queue.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const HARNESS = "./settings-team.harness.tsx";

const openTeam = (scenario: string) => {
  setLocale("zh-CN");
  return open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

test("TUI: 团队与权限——权限未读时是加载态，不挂载页面正文", async () => {
  const app = await openTeam("loading");
  await app.waitFor("id:settings-team-loading");
  expect(app.shows("id:settings-chapters")).toBe(false);
  expect(app.shows("id:settings-team-permission")).toBe(false);
});

test("TUI: 团队与权限——没有任何管理能力时点名权限键，不挂载正文", async () => {
  const app = await openTeam("permission");
  await app.waitFor("id:settings-team-permission");
  const text = app.texts().join("\n");
  for (const key of [
    "account.read",
    "permission.read",
    "audit.read",
    "bot.read",
    "bot.manage",
    "team_bot.read",
    "team_bot.manage",
  ]) {
    expect(text).toContain(key);
  }
  expect(app.shows("id:settings-chapters")).toBe(false);
  expect(app.shows("id:settings-team-loading")).toBe(false);
});

test("TUI: 团队与权限——没有待处理项时给出空态文案，正文仍可用", async () => {
  const app = await openTeam("empty");
  await app.waitFor("id:settings-todo");
  const text = app.texts().join("\n");
  expect(text).toContain("现在没有需要你处理的事");
  expect(app.shows("id:settings-chapters")).toBe(true);
  expect(app.shows("id:settings-team-loading")).toBe(false);
  expect(app.shows("id:settings-team-permission")).toBe(false);
  expect(app.shows("id:settings-team-error")).toBe(false);
});

test("TUI: 团队与权限——读取失败显示错误面与重试，不挂载正文", async () => {
  const app = await openTeam("error");
  await app.waitFor("id:settings-team-error");
  const text = app.texts().join("\n");
  expect(text).toContain("团队与权限数据读取失败");
  expect(text).toContain("bot index unavailable");
  expect(app.shows("id:settings-chapters")).toBe(false);
  expect(app.shows("id:settings-team-permission")).toBe(false);
});

test("TUI: 团队与权限——权限答案未落（pending）时不发读取，停在加载面", async () => {
  // Issue #368 round 3 P2: `pending` is half the guard key. A page that
  // requests on an unloaded answer would read on an empty, denied-looking key
  // set; the loading face is the honest one, and no read may go out.
  const app = await openTeam("pending");
  await app.waitFor("id:settings-team-loading");
  const reads = app.texts().find((line) => line.startsWith("reads="));
  expect(reads).toBe("reads=0/0");
  expect(app.shows("id:settings-chapters")).toBe(false);
  expect(app.shows("id:settings-team-permission")).toBe(false);
});
