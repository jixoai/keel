// The desktop shell: single-instance wake-up, keel:// links, the tray icon and
// the global wake-up shortcut. Everything here is absent on the web and in a
// terminal (`isAvailable` is false), so the app keeps one code path.
//
// The shell never navigates by itself: it parses a link and hands a valid
// KeelLink to the app's handler. An invalid link is reported, not followed.

import { UrlScheme } from "nsh";
import { Application, GlobalShortcut, isAvailable, Tray, windows } from "nsh/desktop";
import trayStar from "../../assets/tray-star.svg";
import { installDesktopExit } from "./exit";
import { type KeelLink, parseKeelLink } from "./links";

export interface DesktopShellHandlers {
  openLink(link: KeelLink): void;
  invalidLink(raw: string): void;
}

const WAKE_SHORTCUT = "mod+shift+k";

const focusMain = () => {
  const win = windows()[0];
  if (!win) return;
  win.show();
  win.focus();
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
  let offClosePress = () => {};
  const mainWindow = windows()[0];
  if (mainWindow) {
    mainWindow.set({ closeOnPress: false });
    offClosePress = mainWindow.on("closePress", () => mainWindow.hide());
  }

  void GlobalShortcut.register(WAKE_SHORTCUT, focusMain).catch(() => {
    /* another app may hold it; the tray and the window still work */
  });

  // Tray "退出 Keel" (the quit role), the quit key and the Dock's Quit all
  // reach this listener under NSH's explicit quit mode. It asks the Go host to
  // exit first, so quitting the window cannot leave the server, supervisor and
  // listener running with no way back (issue #75).
  const offExit = installDesktopExit();

  return () => {
    offReopen();
    offSecond();
    offLink();
    offClosePress();
    offExit();
    GlobalShortcut.unregisterAll();
    Tray.set(null);
  };
}
