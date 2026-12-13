// Native settings-page evidence (issue #189, test debt #198, issue #207).
//
//   env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-settings.test.tsx
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-settings.test.tsx
//
// Runs only on the macOS native target (the same launch contract as the
// packaged app); TUI/headless register it as skipped and make no native claim.
// A `return` inside a test would be reported as a 0ms pass, which is exactly
// the false green #198 removes. On `--target macos` without KEEL_AGENT_URL the
// suite is registered and fails explicitly: a skipped 0-passed native evidence
// run must never exit green (#207).
import { describe, expect, open, test } from "nsh/test";
import { processEnv } from "../data/native-origin";
import { probeNativeTarget, writeNativeEvidence } from "./native-target";

const NATIVE_SHOT =
  "../openspec/changes/archive/2026-12-11-keel-native-admin/evidence/native-settings-after.png";

const target = await probeNativeTarget();
// The test file itself runs in the headless engine, so its own
// `isNativeShell()` cannot see the target. The native launch contract is the
// probed macOS target plus the launcher variable; the app under test proves
// the resulting behavior.
const launcherEnv = processEnv();
const launcherEnvPresent = !!launcherEnv && "KEEL_AGENT_URL" in launcherEnv;
const nativeLaunch = target.macos && launcherEnvPresent;
const nativeSuite = target.macos ? describe : describe.skip;

nativeSuite("native-only（KEEL_AGENT_URL + --target macos）", () => {
  test("原生设置页：本机管理员没有退出/切换账号", async () => {
    if (!nativeLaunch) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await open("./native-settings.harness.tsx", { width: 1280, height: 900 });
    await app.waitFor("id:settings-account", { timeout: 30_000 });

    const page = app.texts().join("\n");
    expect(page).toContain("本机管理员");
    expect(page).toContain("本机会话（无需密码）");
    expect(app.shows("id:settings-logout")).toBe(false);
    expect(page).not.toContain("退出 / 切换账号");
    await writeNativeEvidence(app, NATIVE_SHOT, target);
  }, 120_000);
});
