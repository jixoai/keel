// TUI acceptance for the settings account card (issue #189): the native shell
// has no logout/switch-account control, the Web page keeps it.
import { expect, open, test } from "nsh/test";

const openCard = (scenario: string) => open("./settings-account.harness.tsx", { host: { params: { scenario } } });

test("原生壳：账号卡只标注本机管理员，不出现退出/切换账号", async () => {
  const app = await openCard("native");
  await app.waitFor("id:settings-account");

  const page = app.texts().join("\n");
  expect(page).toContain("本机管理员");
  expect(page).toContain("不需要登录");
  expect(page).toContain("也没有退出登录或切换账号");
  expect(app.shows("id:settings-logout")).toBe(false);
  expect(page).not.toContain("退出 / 切换账号");
  // The copy may say there is no logout; the control must not exist.
  expect(app.shows("id:settings-logout-pending")).toBe(false);
});

test("Web 本机部署：账号卡保留退出 / 切换账号", async () => {
  const app = await openCard("web-local");
  await app.waitFor("id:settings-account");

  expect(app.shows("id:settings-logout")).toBe(true);
  expect(app.texts().join("\n")).toContain("退出 / 切换账号");
});

test("Web 远程部署：账号卡保留退出登录", async () => {
  const app = await openCard("web-remote");
  await app.waitFor("id:settings-account");

  const page = app.texts().join("\n");
  expect(page).toContain("Operator");
  expect(app.shows("id:settings-logout")).toBe(true);
  expect(page).toContain("退出登录");
});
