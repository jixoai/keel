// The system bar's window-chrome metrics, away from the views so the hidden
// title bar contract is testable without a native window.
//
// `titleBar()` reports the area the host's hidden title bar takes: its height
// and the width the system's own controls take at each end. macOS keeps its
// traffic lights on the left, Windows and GTK their caption buttons on the
// right. The app draws its own controls only when a hidden bar exists and the
// host reserves no width for the system's (the full-screen case), never on the
// web, in a terminal, or with the system title bar.

/** The part of `nsh/desktop`'s `TitleBarArea` these metrics read. */
export interface SystemBarArea {
  height: number;
  left: number;
  right: number;
}

/** A host without a window (web, terminal) reports no title bar area. */
export const NO_TITLE_BAR: SystemBarArea = { height: 0, left: 0, right: 0 };

/** How the bar pads its two ends: the system control width plus one gap on the
 * side that has controls, the kit's own gutter elsewhere. */
export function systemBarInsets(
  area: SystemBarArea,
  options: { desktop: boolean; base: number; gap: number },
): { left: number; right: number } {
  if (!options.desktop) return { left: options.base, right: options.base };
  return {
    left: area.left > 0 ? area.left + options.gap : options.base,
    right: area.right > 0 ? area.right + options.gap : options.base,
  };
}

/** Whether this host leaves the window buttons to the app: a hidden title bar
 * exists and the system keeps no controls in it. */
export function windowControlsAvailableFor(area: SystemBarArea, desktop: boolean): boolean {
  return desktop && area.height > 0 && area.left === 0 && area.right === 0;
}
