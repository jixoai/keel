// NativeShell header actions on the native macOS target (issue #603).
//
// TUI tests press `app-chrome-*` under the terminal host and pass, but the
// native macOS window never fires those presses: every top-right control in
// NativeShell's headerMeta/headerActions slots is inert in the real window.
//
//   env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-header.test.tsx
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-header.test.tsx
//
// Runs only on the macOS native target: TUI/headless register the suite as
// skipped (a skipped native suite is not evidence, #198/#207). The app opens
// with the fixture transport so the shell and its overlays need no server.
import { describe, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { processEnv } from "../data/native-origin";
import { probeNativeTarget, writeNativeEvidence } from "./native-target";

const target = await probeNativeTarget();
const launcherEnv = processEnv();
const launcherEnvPresent = !!launcherEnv && "KEEL_AGENT_URL" in launcherEnv;
const nativeSuite = target.macos ? describe : describe.skip;

// Screenshots land in the unarchived change's evidence directory; when the
// change is archived, update this path to the archived location (see
// evidence/README.md).
const EVIDENCE = "../openspec/changes/keel-native-header-actions/evidence";

nativeSuite("native-only（--target macos）：NativeShell 顶部按钮可用", () => {
  test("headerMeta 与 headerActions 的每个按钮都打开对应面板", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    setLocale("zh-CN");
    const app = await open("../../App.tsx", {
      width: 1440,
      height: 900,
      platform: "macos",
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
      host: { params: { fixture: true } },
    });
    await app.waitFor("id:native-shell", { timeout: 30_000 });
    await app.waitFor("id:app-chrome-notifications", { timeout: 15_000 });
    await app.waitFor("id:app-chrome-command");

    const openAndShoot = async (control: string, panel: string, shot: string) => {
      await app.press(`id:${control}`);
      await app.waitFor(panel, { timeout: 8_000 });
      await writeNativeEvidence(app, `${EVIDENCE}/${shot}`, target);
      await app.keyboard.press("escape");
      await app.waitFor(panel, { state: "gone", timeout: 8_000 });
    };

    // headerMeta: notifications panel, command palette, sound menu.
    await openAndShoot("app-chrome-notifications", "id:notifications-panel", "native-header-notifications.png");
    await openAndShoot("app-chrome-command", "id:command-palette", "native-header-command.png");
    await app.press("id:app-chrome-sound");
    await app.waitFor("text:/提示音/", { timeout: 8_000 });
    await writeNativeEvidence(app, `${EVIDENCE}/native-header-sound-menu.png`, target);
    await app.keyboard.press("escape");

    // headerActions: model picker, share dialog, right status pane. A session
    // is opened from the fixture's list so the slot renders its controls.
    await app.press("id:work-mode-sessions");
    await app.waitFor("label:打开会话 发布审批", { timeout: 8_000 });
    await app.press("label:打开会话 发布审批");
    await app.waitFor("id:composer-input", { timeout: 8_000 });
    await app.waitFor("id:workspace-header-actions", { timeout: 8_000 });

    await app.press("id:composer-model-chip");
    await app.waitFor("id:session-model-picker", { timeout: 8_000 });
    await writeNativeEvidence(app, `${EVIDENCE}/native-header-model-picker.png`, target);
    await app.keyboard.press("escape");
    await app.waitFor("id:session-model-picker", { state: "gone", timeout: 8_000 });

    await app.press("id:workspace-header-share");
    await app.waitFor("id:share-dialog", { timeout: 8_000 });
    await writeNativeEvidence(app, `${EVIDENCE}/native-header-share.png`, target);
    await app.press("id:share-dialog-close");
    await app.waitFor("id:share-dialog", { state: "gone", timeout: 8_000 });

    expect(app.shows("id:session-status-pane")).toBe(false);
    await app.press("id:workspace-header-side-pane");
    await app.waitFor("id:session-status-pane", { timeout: 8_000 });
    await writeNativeEvidence(app, `${EVIDENCE}/native-header-side-pane.png`, target);
    expect(app.shows("id:session-status-pane")).toBe(true);
  }, 180_000);
});
