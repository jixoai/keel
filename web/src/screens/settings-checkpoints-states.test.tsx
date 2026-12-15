// 检查点 page states (issue #145 review P2): permission, empty, loading and
// error are the faces the page owns; success is the App fixture test.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const HARNESS = "./settings-checkpoints.harness.tsx";

const openCheckpoints = (scenario: string) => {
  setLocale("zh-CN");
  return open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

test("TUI: 检查点——缺 session.read 时权限面点名键", async () => {
  const app = await openCheckpoints("permission");
  await app.waitFor("id:settings-checkpoint-permission");
  expect(app.texts().join("\n")).toContain("session.read");
  expect(app.shows("id:settings-checkpoint-form")).toBe(false);
});

test("TUI: 检查点——没有会话时是空态", async () => {
  const app = await openCheckpoints("empty");
  await app.waitFor("id:settings-checkpoint-empty");
  expect(app.shows("id:settings-checkpoint-form")).toBe(false);
});

test("TUI: 检查点——首读未落时是加载态", async () => {
  const app = await openCheckpoints("loading");
  await app.waitFor("id:settings-checkpoint-loading");
  expect(app.shows("id:settings-checkpoint-form")).toBe(false);
});

test("TUI: 检查点——读取失败显示错误与重试", async () => {
  const app = await openCheckpoints("error");
  await app.waitFor("id:settings-checkpoint-error");
  expect(app.texts().join("\n")).toContain("checkpoint policy unavailable");
  expect(app.shows("id:settings-checkpoint-retry")).toBe(true);
});
