// Native settings-page evidence (issue #189).
//
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-settings.test.tsx
//
// Runs only on a native launch (the same launch contract as the packaged app);
// TUI/headless keep the Web settings page and this file makes no native claim.
import { expect, open, test } from "nsh/test";
import { isNativeShell } from "../data/native-origin";

const NATIVE_SHOT =
  "../openspec/changes/archive/2026-12-11-keel-native-admin/evidence/native-settings-after.png";

test("原生设置页：本机管理员没有退出/切换账号", async () => {
  if (!isNativeShell()) return;
  const app = await open("./native-settings.harness.tsx", { width: 1280, height: 900 });
  await app.waitFor("id:settings-account", { timeout: 30_000 });

  const page = app.texts().join("\n");
  expect(page).toContain("本机管理员");
  expect(page).toContain("本机会话（无需密码）");
  expect(app.shows("id:settings-logout")).toBe(false);
  expect(page).not.toContain("退出 / 切换账号");
  await app.screenshot(NATIVE_SHOT);
}, 120_000);
