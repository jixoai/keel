// The desktop shell: single-instance wake-up, keel:// links, the tray icon and
// the global wake-up shortcut. Everything here is absent on the web and in a
// terminal (`isAvailable` is false), so the app keeps one code path.
//
// The shell never navigates by itself: it parses a link and hands a valid
// KeelLink to the app's handler. An invalid link is reported, not followed.

import { effect, UrlScheme } from "nsh";
import { Application, GlobalShortcut, isAvailable, Tray, windows, type WindowRef } from "nsh/desktop";
import trayStar from "../../assets/tray-star.svg";
import { installDesktopExit } from "./exit";
import { type KeelLink, parseKeelLink } from "./links";

export interface DesktopShellHandlers {
  openLink(link: KeelLink): void;
  invalidLink(raw: string): void;
}

const WAKE_SHORTCUT = "mod+shift+k";

/** The window handles the shell has wired for close-to-hide, each with the
 * unlisten function its `closePress` listener returned. Identity (not id) so a
 * window that is closed and reopened with the same id is wired again; the
 * cleanup hands each unlisten back so no listener outlives the install. */
const wiredWindows = new Map<WindowRef, () => void>();

/** The main window the shell wakes and hides: the implicit first window
 * (`"main"`), else the first open window when it exists. `windows()` is a
 * tracked read, so a caller inside an effect re-runs when the list changes
 * (the window closed or reopened). On the Windows platform a plain root's
 * implicit window is an app window of its own, and a close button with
 * `closeOnPress: true` destroys it instead of hiding it. */
const mainWindow = () => {
  const list = windows();
  return list.find((win) => win.main) ?? list[0];
};

/** Shows and focuses the current main window, if it is open. */
const focusMain = () => {
  const win = mainWindow();
  if (!win) return;
  win.show();
  win.focus();
};

/** Wires one window for close-to-hide: the close button hides it so the tray,
 * the second instance and the wake shortcut can show the same window again.
 * Wiring is idempotent per window handle and runs again when the window list
 * changes, so a window that reopened after a real close gets the same policy. */
const wireMainWindow = (win: WindowRef) => {
  if (wiredWindows.has(win)) return;
  win.set({ closeOnPress: false });
  wiredWindows.set(
    win,
    win.on("closePress", () => win.hide()),
  );
};

/** Installs the desktop-only listeners; returns a cleanup for a host that
 * embeds the app rather than running it standalone. */
export function installDesktopShell(handlers: DesktopShellHandlers): () => void {
  if (!isAvailable) return () => {};

  const dispatch = (raw: string) => {
    const link = parseKeelLink(raw);
    if (!link) handlers.invalidLink(raw);
    else handlers.openLink(link);
  };

  Application.setQuitMode("explicit");
  const offReopen = Application.on("reopen", focusMain);
  const offSecond = Application.on("secondInstance", (launch) => {
    focusMain();
    const link = launch.args.find((arg) => arg.startsWith("keel://"));
    if (link) dispatch(link);
  });
  const offLink = UrlScheme.on("open", ({ url }) => {
    focusMain();
    dispatch(url);
  });

  Tray.set({
    // Explicit and bundled by the NSH packager: the app icon default is not
    // available to the Go-hosted runner, and a dedicated square SVG is both
    // template-safe on macOS and legible at 16-24 px in the Windows
    // notification area.
    icon: trayStar,
    tooltip: "Keel",
    menu: [
      { label: "显示 Keel", onSelect: focusMain },
      { label: "设置", onSelect: () => handlers.openLink({ kind: "settings" }) },
      { type: "separator" },
      { role: "quit", label: "退出 Keel" },
    ],
    onClick: focusMain,
  });

  // A tray app's close button hides the main window; destroying it would
  // leave the tray and the single-instance wake-up with nothing to show.
  // installDesktopShell runs before `mount(App)` (the implicit first window
  // is created by that mount), so the policy is wired from a root effect:
  // `windows()` tracks the window list, and wiring runs as soon as the window
  // opens and again if it ever reopens. A plain top-level read would have
  // found no window, leaving the default `closeOnPress: true`: closing the
  // window then destroyed it and the tray / second launch had nothing to show.
  // The effect outlives a host's cleanup (it has no component owner at module
  // evaluation), so a stopped install must stop rewiring: `active` gates it,
  // and the cleanup below unlistens every wired window and clears the set.
  let active = true;
  effect(() => {
    if (!active) return;
    const win = mainWindow();
    if (win) wireMainWindow(win);
  });

  void GlobalShortcut.register(WAKE_SHORTCUT, focusMain).catch(() => {
    /* another app may hold it; the tray and the window still work */
  });

  // Tray "退出 Keel" (the quit role), the quit key and the Dock's Quit all
  // reach this listener under NSH's explicit quit mode. It asks the Go host to
  // exit first, so quitting the window cannot leave the server, supervisor and
  // listener running with no way back (issue #75).
  const offExit = installDesktopExit();

  // The cleanup unlistens every wired window and clears the set; it leaves
  // `closeOnPress: false` on the handle (the install never reverts a window
  // attribute; the standard shell pattern), so a close after cleanup neither
  // hides nor destroys the window until a re-install wires it again.
  return () => {
    active = false;
    offReopen();
    offSecond();
    offLink();
    offExit();
    GlobalShortcut.unregisterAll();
    Tray.set(null);
    for (const offClose of wiredWindows.values()) offClose();
    wiredWindows.clear();
  };
}
