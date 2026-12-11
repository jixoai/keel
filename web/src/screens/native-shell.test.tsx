// Native-shell smoke (issue #189) and the Web fallback it must not replace
// (test debt #198).
//
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-shell.test.tsx
//
// On the macOS native host the launcher's grant makes `nativeShell` true; the
// harness then proves the store auto-claims the local-admin session and the
// settings card has no logout control. Under TUI/headless the same harness
// proves the Web fallback: the login gate stays, no settings card.
//
// The two suites are mutually exclusive registrations: the native suite is
// `describe.skip` off a native launch, and the Web-fallback suite is
// `describe.skip` on one. Neither target can report the other's cases as a
// passing 0ms no-op (#198). The full-page visual evidence is
// `native-settings.test.tsx` on the same host.
import { describe, expect, open, test } from "nsh/test";
import { isNativeShell } from "../data/native-origin";

const nativeLaunch = isNativeShell();
const nativeSuite = nativeLaunch ? describe : describe.skip;
const webFallbackSuite = nativeLaunch ? describe.skip : describe;

nativeSuite("native-only（KEEL_AGENT_URL + --target macos）", () => {
  test("原生壳冒烟：启动契约命中，自动以本机管理员进入且无退出控件", async () => {
    const app = await open("./native-shell.harness.tsx");
    const page = () => app.texts().join("\n");

    await app.waitFor("id:settings-account");
    expect(app.shows("id:login-gate")).toBe(false);
    expect(app.shows("id:settings-logout")).toBe(false);
    expect(page()).toContain("本机管理员");
    expect(page()).toContain("本机会话（无需密码）");
  });
});

webFallbackSuite("Web 回退（TUI/headless 非原生宿主）", () => {
  test("保持登录门，不渲染设置卡", async () => {
    const app = await open("./native-shell.harness.tsx");
    const page = () => app.texts().join("\n");

    await app.waitFor("id:login-gate");
    expect(app.shows("id:settings-account")).toBe(false);
    expect(page()).toContain("进入 Keel（本机模式）");
  });
});
