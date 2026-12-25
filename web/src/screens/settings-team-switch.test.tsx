// Issue #368 (the P2 PR #363's review left open; the P1/P2 round from PR #379's
// review): the 团队与权限 page's read guard and its failure face must belong to
// the principal on screen.
//
// The reported holes, each pinned below:
//   1. the read guard was a module-level boolean that `botAccess.clearSession`
//      never resets, so a logout/login the page did not observe (it was
//      unmounted during the switch) skipped both reads for the new account and
//      drew its cleared rows as a false empty;
//   2. with the page mounted, the teardown bumped the generation synchronously
//      while the ending account's permission answer was still loaded, so the
//      page marked the new generation as requested with the old doors and the
//      next sign-in with the same doors read nothing;
//   3. the guard key ignored which doors were held, so a same-session whoami
//      that granted team_bot.read never read teams;
//   4. `failure()` read the shared stores' errors, so another surface's error
//      on a held door became this page's failure.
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

interface SwitchState {
  account: string | null;
  bot: number;
  team: number;
  botReads: number;
  teamReads: number;
  ensures: string;
  joined: string;
}

const stateOf = (app: { texts(): string[] }): SwitchState => {
  const line = app.texts().find((text) => text.startsWith("state="));
  if (!line) throw new Error("harness team state is not on screen");
  return JSON.parse(line.slice("state=".length)) as SwitchState;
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

test("TUI: 团队与权限——页面挂载期间切换账号，teardown 的同步唤醒不吞掉新 principal 的读取", async () => {
  const app = await openSwitch("mounted-switch");
  await app.waitFor("id:settings-todo-team-team-a");
  const before = stateOf(app);
  expect(before.account).toBeNull();
  expect(before.botReads).toBe(1);
  expect(before.teamReads).toBe(1);

  // The section stays mounted: `resetAuthForTest` runs the real teardown, whose
  // generation bump wakes this page's effect synchronously. With the ending
  // account's permission answer still loaded, the old guard marked the new
  // generation as requested with the old doors and B never re-read.
  await app.host.send("settings-team:switch-account-mounted");
  await app.waitFor("id:settings-todo-team-team-b", { timeout: 10_000 });

  expect(app.shows("id:settings-todo-team-team-a")).toBe(false);
  const after = stateOf(app);
  expect(after.account).toBe("owner-b");
  // Two reads each: A's own and B's own. A teardown wake-up that requested
  // with the ending account's doors would make these 3/3 and leave B's rows
  // discarded, so the count also pins "no read while the answer is unloaded".
  expect(after.botReads).toBe(2);
  expect(after.teamReads).toBe(2);
  expect(app.texts().join("\n")).toContain("名单里的一个 Bot 不在可见范围里");
  expect(app.shows("id:settings-chapters")).toBe(true);
  expect(app.shows("id:settings-team-loading")).toBe(false);
  expect(app.shows("id:settings-team-error")).toBe(false);
}, 30_000);

test("TUI: 团队与权限——同一会话新授予 team_bot.read 后读取团队索引", async () => {
  const app = await openSwitch("grant-change");
  // Only bot.read is held: the page reads Bots, never teams, so its queue is
  // empty (the team list is not on screen).
  await app.waitFor("id:settings-todo");
  const before = stateOf(app);
  expect(before.botReads).toBe(1);
  expect(before.teamReads).toBe(0);

  // A same-session whoami adds the team door. The guard key must change with
  // the held doors, or the page keeps the old "already requested" mark and
  // draws an empty it never read for.
  await app.host.send("settings-team:grant-team");
  await app.waitFor("id:settings-todo-team-team-a", { timeout: 10_000 });

  const after = stateOf(app);
  expect(after.botReads).toBe(1); // the Bot door was already read; not re-read
  expect(after.teamReads).toBe(1);
  expect(app.shows("id:settings-team-error")).toBe(false);
  expect(app.shows("id:settings-chapters")).toBe(true);
}, 30_000);

test("TUI: 团队与权限——共享 store 上别的界面的错误不是本页的失败", async () => {
  const app = await openSwitch("foreign-error");
  // This page's own Bot read lands; the queue is the success body.
  await app.waitFor("id:settings-todo");
  const before = stateOf(app);
  expect(before.botReads).toBe(1);

  // Another surface re-reads the shared Bot index and fails. The store now
  // carries an error, but this page never asked for that read.
  await app.host.send("settings-team:foreign-bot-error");
  await app.waitFor("id:harness-store-bot-error");
  const text = app.texts().join("\n");
  expect(text).toContain("foreign bot read failed");

  expect(app.shows("id:settings-team-error")).toBe(false);
  expect(app.shows("id:settings-team-loading")).toBe(false);
  expect(app.shows("id:settings-chapters")).toBe(true);
}, 30_000);

test("TUI: 团队与权限——错误面的重试发出一次新读取（不是 no-op ensure）", async () => {
  const app = await openSwitch("retry");
  await app.waitFor("id:settings-team-error", { timeout: 10_000 });
  const failed = stateOf(app);
  expect(failed.botReads).toBe(1);
  expect(failed.joined).toBe("1/0");

  // The transport recovers; 重试 must re-read, not reuse the consumed ensure.
  await app.host.send("settings-team:retry-recover");
  await app.press("text:重试");
  await app.waitFor("id:settings-todo", { timeout: 10_000 });

  const after = stateOf(app);
  expect(after.botReads).toBe(2); // a fresh load, not the settled index
  expect(after.ensures).toBe("1/0"); // the retry went through loadBots, not ensure
  expect(app.shows("id:settings-team-error")).toBe(false);
  expect(app.shows("id:settings-chapters")).toBe(true);
}, 30_000);

test("TUI: 团队与权限——A 的失败不跨 principal 存活（no-op ensure 也不暴露旧失败）", async () => {
  const app = await openSwitch("stale-error");
  // A's own page read fails: the error face is A's.
  await app.waitFor("id:settings-team-error", { timeout: 10_000 });
  const failed = stateOf(app);
  expect(failed.botReads).toBe(1); // A's page's own read, which failed
  expect(failed.joined).toBe("1/0"); // called, but failed — still a joined read

  // A logs out, B signs in, another surface has already settled B's Bot index.
  // The page's own `ensureBots` is therefore a no-op: it writes nothing, so a
  // failure record that merely survived in a module signal would be rendered
  // as B's error face.
  await app.host.send("settings-team:switch-account");
  await app.waitFor("id:settings-todo", { timeout: 10_000 });

  const after = stateOf(app);
  expect(after.account).toBe("owner-b");
  // B's ensure was called but joined no read (the index was already settled):
  // `ensures` counts both page calls, `joined` only the one that read.
  expect(after.ensures).toBe("2/0");
  expect(after.joined).toBe("1/0");
  expect(after.botReads).toBe(2); // A's failed read + the stand-in read; no page read
  // B's own face, not A's failure: no error text, and the body is mounted.
  const text = app.texts().join("\n");
  expect(text).not.toContain("A bot read failed");
  expect(app.shows("id:settings-team-error")).toBe(false);
  expect(app.shows("id:settings-team-loading")).toBe(false);
  expect(app.shows("id:settings-chapters")).toBe(true);
}, 30_000);
