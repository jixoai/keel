// Native-shell smoke (issue #189) and the Web fallback it must not replace
// (test debt #198). Issue #207 makes the registration target-driven: a TUI
// run with KEEL_AGENT_URL exported must not execute the native suite, and a
// macOS run without it must fail instead of reporting a skipped 0-passed green.
//
//   env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-shell.test.tsx
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-shell.test.tsx
//
// On the macOS native host the launcher's grant makes `nativeLaunch` true; the
// harness then proves the store auto-claims the local-admin session and the
// settings card has no logout control. Under TUI/headless the same harness
// proves the Web fallback: the login gate stays, no settings card.
//
// The two suites are mutually exclusive registrations chosen by the probed
// target, not by `isNativeShell()` alone: the native suite is `describe.skip`
// off the macOS target, and the Web-fallback suite is `describe.skip` on it.
// Neither target can report the other's cases as a passing 0ms no-op (#198).
// The full-page visual evidence is `native-settings.test.tsx` on the same host.
import { describe, expect, open, test } from "nsh/test";
import { processEnv } from "../data/native-origin";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
// The test file itself runs in the headless engine, so its own
// `isNativeShell()` cannot see the target. The native launch contract is the
// probed macOS target plus the launcher variable; the app under test proves
// the resulting behavior.
const launcherEnv = processEnv();
const launcherEnvPresent = !!launcherEnv && "KEEL_AGENT_URL" in launcherEnv;
const nativeLaunch = target.macos && launcherEnvPresent;
const nativeSuite = target.macos ? describe : describe.skip;
const webFallbackSuite = target.macos ? describe.skip : describe;

nativeSuite("native-only（KEEL_AGENT_URL + --target macos）", () => {
  test("原生壳冒烟：启动契约命中，自动以本机管理员进入且无退出控件", async () => {
    if (!nativeLaunch) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await open("./native-shell.harness.tsx", {
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
    });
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
    if (launcherEnvPresent) {
      throw new Error(
        "KEEL_AGENT_URL is exported on a non-macOS target; rerun with " +
          "`env -u KEEL_AGENT_URL` so the Web fallback is exercised.",
      );
    }
    const app = await open("./native-shell.harness.tsx", {
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
    });
    const page = () => app.texts().join("\n");

    await app.waitFor("id:login-gate");
    expect(app.shows("id:settings-account")).toBe(false);
    expect(page()).toContain("进入 Keel（本机模式）");
  });
});
