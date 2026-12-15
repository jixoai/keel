// The window's shell material (issue #381 item 1).
//
// A view-level material (macOS `macos={{ backdrop }}`, Windows Mica) only has
// what the window lets through: the window must be transparent and, on
// Windows, carry the system backdrop itself. This runs once at boot, before
// the first paint, and is a no-op on the web and in a terminal (`isAvailable`
// is false there). The attributes come from the one material plan, so the
// window and the surfaces cannot disagree.
import { platform } from "nsh";
import { currentWindow, isAvailable } from "nsh/desktop";
import { shellHost, shellWindowBackdrop } from "../ui/kit";

/** Applies the current host's window backdrop. */
export function installWindowMaterial(): void {
  if (!isAvailable) return;
  const backdrop = shellWindowBackdrop(shellHost(platform.idiom, platform.os));
  if (!backdrop) return;
  try {
    currentWindow().set({ transparent: backdrop.transparent, backdrop: backdrop.backdrop });
  } catch {
    /* A host without the attribute keeps the system's own window surface; the
       surfaces still fall back to their resolved tints and gradients. */
  }
}
