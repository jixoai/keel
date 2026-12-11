// TUI acceptance for the outer gate split (issue #189).
//
// The harness runs the real store and the real `AuthGate`: the native launch
// must claim the local administrator and never render the Web login form; a
// Web page must keep the login gate; a native launch whose deployment has no
// local entry must show an honest retry face, still without credential fields.
import { expect, open, test } from "nsh/test";

const openGate = (scenario: string) => open("./auth-gate.harness.tsx", { host: { params: { scenario } } });

test("原生壳：登录门不渲染，自动以本机管理员进入", async () => {
  const app = await openGate("native");
  await app.waitFor("id:harness-signed-in");

  const page = app.texts().join("\n");
  expect(app.shows("id:login-gate")).toBe(false);
  expect(app.shows("id:login-username")).toBe(false);
  expect(app.shows("id:login-local-admin")).toBe(false);
  expect(page).not.toContain("登录 Keel");
  expect(page).not.toContain("进入 Keel（本机模式）");
});

test("Web（非原生）：保留登录门与凭据表单", async () => {
  const app = await openGate("web");
  await app.waitFor("id:login-gate");

  expect(app.shows("id:login-username")).toBe(true);
  expect(app.shows("id:harness-signed-in")).toBe(false);
  expect(app.texts().join("\n")).toContain("登录 Keel");
});

test("原生壳：服务没有本机入口时是重试面，不是密码表单", async () => {
  const app = await openGate("native-unavailable");
  await app.waitFor("id:native-admin-unavailable");

  expect(app.shows("id:login-gate")).toBe(false);
  expect(app.shows("id:login-username")).toBe(false);
  expect(app.shows("id:native-admin-retry")).toBe(true);
  expect(app.texts().join("\n")).toContain("本机管理员入口不可用");
});
