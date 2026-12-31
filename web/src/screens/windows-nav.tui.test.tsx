// Windows first-level navigation (Owner 2026-12-29, jixoai/keel#746 / sg#198).
//
// The Owner rule: on Windows the first-level navigation MUST be the left
// sidebar, never a top strip. Upstream `nsh-solid-glass` shipped that fix in
// `sg-v2.13.0` (PR #199 `fix-native-windows-left-rail`), carried by the
// `sg-v2.13.1` patch pin (`989bed52c`, PR #197 test-practice gate on top):
// `NativeShell`'s `mode()` no longer returns `"horizontal"` for
// `platform.os === "windows"`, the `native-nav-strip` strip and `ShellMode`'s
// `"horizontal"` member are removed, and `nativeToolbarBrandShown`'s mode union
// narrows 5→4. Keel's pin bump (`chore/sg-v2.13.1-bump`) brings it in purely
// through the pinned submodule; Keel has no call-site change.
//
// Target matrix (honest):
//   · headless `nsh test` (no `--target`, the CI `web-extras` headless run):
//     `platform: "windows"` is honoured (`platform.os === "windows"`), so the
//     assertions below have real teeth and fail on `sg-v2.12.0` (there Windows
//     rendered `native-nav-strip` and no sidebar).
//   · `--target tui` (the sharded CI suite): the terminal host forces
//     `platform.os = "macos"` and ignores the `platform` option, so a Windows
//     run cannot be expressed there. The file probes the target and registers
//     each case as an explicit `test.skip(...)` (literal call, not an alias) so
//     the suite reports skipped cases instead of a vacuous macos pass.
//   · `--target web`: the browser host forces `platform.os = "web"`.
//
// One app per test (sg-v2.13.1 `check-test-practice`): each case below opens
// exactly one app in its own literal `test(...)` callback.
import { setLocale } from "nsh/i18n";
import { expect, open, test } from "nsh/test";
import { sidebarItem } from "./shell-test-helpers";

setLocale("zh-CN");

/** The opened app's `platform.os`, probed with `platform: "windows"`. Headless
 * honours the option (`"windows"`); a real target host ignores it (`--target
 * tui` = `"macos"`, `--target web` = `"web"`). A Windows layout cannot be
 * expressed on those hosts, so each case is registered as a literal
 * `test.skip` there (an honest skipped case, never a vacuous macos pass). */
async function windowsPlatformHonored(): Promise<boolean> {
  const probe = await open("./native-target-probe.harness.tsx", { platform: "windows" });
  await probe.waitFor("id:native-target-probe");
  const facts = JSON.parse(probe.texts().join("\n")) as { os?: string };
  return facts.os === "windows";
}

const windowsHonored = await windowsPlatformHonored();
if (!windowsHonored) console.log("windows-nav: platform: \"windows\" is not honoured on this target host (TUI/Web); Windows shell cases skipped");

if (windowsHonored) {
  test("Windows keeps first-level nav in the left sidebar (no top strip) — 1280 collapse/expand", async () => {
    const app = await open("../../App.tsx", {
      width: 1280,
      height: 900,
      platform: "windows",
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
      host: { params: { fixture: true } },
    });
    await app.waitFor("id:native-shell", { timeout: 30_000 });

    // Left sidebar at x 0 / width 192 and the toolbar pane starting after it.
    const sidebar = app.layout("id:native-sidebar");
    const toolbar = app.layout("id:native-toolbar");
    expect(sidebar).toBeDefined();
    expect(sidebar!.x).toBe(0);
    expect(sidebar!.width).toBe(192);
    expect(toolbar).toBeDefined();
    expect(toolbar!.x).toBe(192);
    expect(toolbar!.width).toBe(1088);
    expect(app.shows("id:native-sidebar-bar")).toBe(true);
    // No horizontal top strip anywhere; the sidebar owns the brand, so the
    // toolbar carries none (nativeToolbarBrandShown's narrowed four-member union).
    expect(app.shows("id:native-nav-strip")).toBe(false);
    expect(app.shows("id:native-toolbar-brand")).toBe(false);
    // The active row is the workspace entry in the left sidebar.
    expect(app.shows(sidebarItem("workspace"))).toBe(true);

    // Collapse removes the left rail and moves the toggle into the toolbar; the
    // toolbar pane spans the window.
    await app.press("label:收起侧栏");
    expect(app.shows("id:native-sidebar")).toBe(false);
    expect(app.shows("label:展开侧栏")).toBe(true);
    expect(app.layout("id:native-toolbar")?.width).toBe(1280);
    await app.press("label:展开侧栏");
    expect(app.shows("id:native-sidebar")).toBe(true);
    expect(app.layout("id:native-sidebar")?.x).toBe(0);
    expect(app.layout("id:native-sidebar")?.width).toBe(192);
  }, 60_000);

  test("Windows narrow window keeps the drawer mode — 700 opens the drawer from Open menu", async () => {
    // The drawer seam lives in the sg NativeShell itself (the product App
    // forces the phone layout at ≤767, so the shell harness reaches the 760 pt
    // drawer threshold without `forceMobile`).
    const narrow = await open("../embed/chat-view.harness.tsx", {
      width: 700,
      height: 900,
      platform: "windows",
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
      host: { params: { session: "demo-chat", fixture: true, shell: true } },
    });
    await narrow.waitFor("id:native-shell", { timeout: 30_000 });

    // Left rail unmounted and no top strip; the drawer toggle is the only nav door.
    expect(narrow.shows("id:native-sidebar")).toBe(false);
    expect(narrow.shows("id:native-nav-strip")).toBe(false);
    expect(narrow.shows("id:native-mobile-nav")).toBe(false);
    expect(narrow.shows("label:Open menu")).toBe(true);
    await narrow.press("label:Open menu");
    await narrow.waitFor("id:native-drawer");
    expect(narrow.shows("id:native-drawer-sidebar")).toBe(true);
    await narrow.press("id:native-drawer >> label:工作台");
    await narrow.waitFor("id:native-drawer", { state: "gone" });
  }, 60_000);

  test("Windows phone width keeps the bottom bar — 390 has no sidebar or top strip", async () => {
    const phone = await open("../../App.tsx", {
      width: 390,
      height: 844,
      platform: "windows",
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
      host: { params: { fixture: true } },
    });
    await phone.waitFor("id:native-mobile-nav", { timeout: 30_000 });
    expect(phone.shows("id:native-sidebar")).toBe(false);
    expect(phone.shows("id:native-nav-strip")).toBe(false);
  }, 60_000);
} else {
  // Honest skip: the platform option is not honoured on this target host.
  // Literal `test.skip` calls (not an alias) so the suite reports skipped
  // cases and the test-practice scanner sees declared tests with no `open(`.
  test.skip("Windows keeps first-level nav in the left sidebar (no top strip) — 1280 collapse/expand", async () => {}, 60_000);
  test.skip("Windows narrow window keeps the drawer mode — 700 opens the drawer from Open menu", async () => {}, 60_000);
  test.skip("Windows phone width keeps the bottom bar — 390 has no sidebar or top strip", async () => {}, 60_000);
}
