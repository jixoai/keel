// Issue #368 (the P2 PR #363's review left open): the 团队与权限 page's read
// guard and its failure face must belong to the principal on screen.
//
// The reported hole had two halves, and each case below pins one:
//   1. the read guard was a module-level boolean that `botAccess.clearSession`
//      never resets, so a logout/login the page did not observe (it was
//      unmounted during the switch) skipped both reads for the new account and
//      drew its cleared rows as a false empty;
//   2. `failure()` read the Bot and Team stores' errors regardless of which
//      keys the current account holds, so another surface's team error became
//      this page's failure on an account that cannot even read teams.
//
// The harness runs the real store teardown (`resetAuthForTest` runs every
// registered clearer) and counts the transport's reads, so "re-read for B" is
// a counted fact, not an inference from a rendering.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const HARNESS = "./settings-team-switch.harness.tsx";

const openSwitch = (scenario: string) => {
  setLocale("zh-CN");
  return open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

const stateOf = (app: { texts(): string[] }): { account: string | null; bot: number; team: number; botReads: number; teamReads: number } => {
  const line = app.texts().find((text) => text.startsWith("state="));
  if (!line) throw new Error("harness team state is not on screen");
  return JSON.parse(line.slice("state=".length)) as { account: string | null; bot: number; team: number; botReads: number; teamReads: number };
};

test("TUI: 团队与权限——切换账号后为新 principal 重新读取，并显示新账号的待处理项", async () => {
  const app = await openSwitch("switch");
  // A's page: its one pending item is the shell's own success body.
  await app.waitFor("id:settings-todo");
  await app.waitFor("id:settings-todo-team-team-a");
  const before = stateOf(app);
  expect(before.account).toBeNull();
  expect(before.botReads).toBe(1);
  expect(before.teamReads).toBe(1);

  // A signs out and B signs in while the section is unmounted: the page never
  // observes the permission dip, which is exactly the case the old guard
  // missed.
  await app.host.send("settings-team:switch-account");
  await app.waitFor("id:settings-todo-team-team-b", { timeout: 10_000 });

  // B's rows, not A's cleared ones: the page re-read both lists for the new
  // principal instead of drawing the previous account's empty as a false
  // empty. A's item is gone, B's own item is on screen.
  expect(app.shows("id:settings-todo-team-team-a")).toBe(false);
  expect(app.texts().join("\n")).toContain("名单里的一个 Bot 不在可见范围里");
  const after = stateOf(app);
  expect(after.account).toBe("owner-b");
  expect(after.botReads).toBe(2);
  expect(after.teamReads).toBe(2);
  // The success body is mounted (no loading, permission or error face).
  expect(app.shows("id:settings-chapters")).toBe(true);
  expect(app.shows("id:settings-team-loading")).toBe(false);
  expect(app.shows("id:settings-team-permission")).toBe(false);
  expect(app.shows("id:settings-team-error")).toBe(false);
}, 30_000);

test("TUI: 团队与权限——failure() 只反映当前 principal 持有的 key", async () => {
  const app = await openSwitch("partial-error");
  // This account holds bot.read, not team_bot.read: it reads Bots only, so the
  // team index's error (made by another surface) is not this page's failure.
  await app.waitFor("id:settings-todo");
  const text = app.texts().join("\n");
  expect(text).not.toContain("team index unavailable");
  expect(app.shows("id:settings-team-error")).toBe(false);
  expect(app.shows("id:settings-chapters")).toBe(true);
  const state = stateOf(app);
  expect(state.botReads).toBe(1);
  expect(state.teamReads).toBe(0);
});
