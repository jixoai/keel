// The desktop shell's close-to-hide and wake policy — issue #774.
//
// On Windows a plain root's implicit main window is an app window of its own
// (NSH window model v2). The shell used to read `windows()[0]` at module
// evaluation time, before `mount(App)` created that window, so the close
// policy was never wired: `closeOnPress` stayed true, the close button
// destroyed the window, and the tray's 显示 Keel / a second launch (reopen)
// had nothing to show. These tests pin the fixed order: after the root opens,
// the main window hides on close and is shown and focused again by reopen.
//
// Target matrix (honest):
//   · headless `nsh test` (no --target, the CI `web-extras` headless run):
//     a desktop window exists and `platform: "windows" | "macos"` is honoured,
//     so the assertions below have real teeth (fail on the old shell.ts:
//     `expected [] to equal ["main"]`).
//   · `--target tui` (the sharded CI suite): the terminal host has no windows
//     (`windowIds()` is `[]`) and forces platform.os = "macos", so the cases
//     register as literal `test.skip` there instead of a vacuous pass.
//   · `--target web`: no desktop window either.
import { expect, open, test } from "nsh/test";

// `probeNativeTarget` resolves its harness relative to the screens directory,
// so this file opens the probe harness itself with its own relative path.
async function desktopTargetIdiom(): Promise<string> {
  const probe = await open("../screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  const facts = JSON.parse(probe.texts().join("\n")) as { idiom?: string };
  return facts.idiom ?? "";
}

const desktopWindowHonored = (await desktopTargetIdiom()) !== "terminal";

if (!desktopWindowHonored) console.log("shell: desktop windows are not honoured on this target host (TUI); shell cases skipped");

if (desktopWindowHonored) {
  for (const platform of ["windows", "macos"] as const) {
    test(`${platform}: closing the main window hides it and reopen shows it again`, async () => {
      const app = await open("./shell.harness.tsx", { platform });
      expect(app.windowIds()).toEqual(["main"]);
      expect(app.quit()).toBe(false);

      await app.window("main").pressClose();
      // The close button hid the window instead of destroying it: it is still
      // open (windows() lists it), simply not visible.
      expect(app.windowIds()).toEqual(["main"]);
      expect(app.window("main").state()?.visible).toBe(false);
      expect(app.quit()).toBe(false);

      // A later launch (second instance) and the tray's 显示 Keel both ask the
      // app to show itself; the same window comes back, not a new one.
      await app.reopen();
      expect(app.windowIds()).toEqual(["main"]);
      expect(app.window("main").state()?.visible).toBe(true);
      expect(app.window("main").state()?.focused).toBe(true);
      expect(app.quit()).toBe(false);

      // A second close/reopen cycle keeps the same policy wired.
      await app.window("main").pressClose();
      expect(app.windowIds()).toEqual(["main"]);
      expect(app.window("main").state()?.visible).toBe(false);
      await app.reopen();
      expect(app.window("main").state()?.visible).toBe(true);
      expect(app.quit()).toBe(false);

      // P2-1: the cleanup removes the close-to-hide listener and clears the
      // wired set, so a stale listener (and the window handle it holds) does
      // not outlive installDesktopShell's cleanup. With `closeOnPress: false`
      // and no listener, a close press reaches the app and hides nothing: the
      // window stays visible. Re-installing wires it again and close hides.
      await app.press("id:shell-cleanup");
      await app.window("main").pressClose();
      expect(app.windowIds()).toEqual(["main"]);
      expect(app.window("main").state()?.visible).toBe(true);
      await app.press("id:shell-reinstall");
      await app.window("main").pressClose();
      expect(app.windowIds()).toEqual(["main"]);
      expect(app.window("main").state()?.visible).toBe(false);
    });
  }
} else {
  // Honest skip on the terminal grid: no desktop windows to close or reopen.
  test.skip("windows: closing the main window hides it and reopen shows it again", async () => {});
  test.skip("macos: closing the main window hides it and reopen shows it again", async () => {});
}
