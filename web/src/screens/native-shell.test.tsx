// Native-shell smoke (issue #189).
//
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-shell.test.tsx
//
// On the macOS native host the launcher's grant makes `nativeShell` true; the
// harness then proves the store auto-claims the local-admin session and the
// settings card has no logout control. Under TUI/headless the same file proves
// the Web fallback: the login gate stays, no settings card.
//
// The full-page visual evidence is `native-settings.test.tsx` on the same host.
import { expect, open, test } from "nsh/test";
import { isNativeShell } from "../data/native-origin";

test("原生壳冒烟：检测来自启动契约，自动进入本机管理员且无退出控件", async () => {
  const app = await open("./native-shell.harness.tsx");
  const page = () => app.texts().join("\n");

  if (!isNativeShell()) {
    // TUI/headless: the same harness must keep the Web behavior.
    await app.waitFor("id:login-gate");
    expect(app.shows("id:settings-account")).toBe(false);
    expect(page()).toContain("进入 Keel（本机模式）");
    return;
  }

  await app.waitFor("id:settings-account");
  expect(app.shows("id:login-gate")).toBe(false);
  expect(app.shows("id:settings-logout")).toBe(false);
  expect(page()).toContain("本机管理员");
  expect(page()).toContain("本机会话（无需密码）");
});
