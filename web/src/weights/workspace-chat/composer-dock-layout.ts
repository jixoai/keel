// The composer dock controls' adaptive layout (issue #775). The dock row is a
// usage readout, not a table: one fixed-width row put the model left, a
// `flex:1` void, the context block at the right edge and the access mode far
// right, and a fixed 150 px context block could not hold its own two rows
// cleanly or fit beside "完全访问" at narrow widths. The row is split into
// three tiers by the composer's measured width (never the window width: a
// right status pane or the 768 two-pane workspace leaves the composer 289 px):
//
//   · narrow (< 380 px, e.g. 320's 264 px composer, 390's 334 px and 768's
//     289 px column): ONE compact row that still clears the 44 px touch floor
//     — icon-only model, the context block as a flexible stacked readout
//     (value + percent together on the first line, meter + remaining on the
//     second), access mode. The context block fills the space between the two
//     controls, so no void opens and "完全访问" fits without overflowing;
//   · mid (380–639 px, e.g. 480's 424 px, 900's 363 px, 1024's 479 px,
//     1100's 555 px): TWO deliberate rows — row 1 model + access mode
//     (space-between), row 2 the context block as one inline usage line
//     (used/window, a flexible meter, percent and remaining adjacent), which
//     reads as one usage unit and removes the mid-width overflow;
//   · wide (>= 640 px, e.g. 1200's 655 px, 1280's 735 px, 1440's 688 px): ONE
//     balanced row — model left, the inline usage line filling the middle (its
//     meter absorbs the free width), access mode right.
//
// Pure and token-backed so the tier boundary is asserted on every target
// (composer-dock-layout.test.ts) and the rendered rectangles are asserted where
// `layout()` reports them (composer-dock-layout-geometry.test.tsx).
/** Below this composer width the dock is one compact row. */
export const DOCK_NARROW_MAX_PX = 379;
/** At and above this composer width the dock is one balanced three-zone row. */
export const DOCK_WIDE_MIN_PX = 640;

export type ComposerDockTier = "narrow" | "mid" | "wide";

export interface ComposerDockLayout {
  tier: ComposerDockTier;
  /** The model control shows only its icon (the compact touch face). */
  modelIconOnly: boolean;
  /** The context block is a stacked two-line readout or one inline usage line. */
  contextLayout: "stacked" | "inline";
  /** How the context block takes width: always the free space between the
   * model control and the access mode at this version. */
  contextWidth: "fill";
}

/** The dock layout for a measured composer width. `0` is the pre-measurement
 * default (a settled layout measures on the next frame): it takes the wide
 * face so a desktop window never flashes the compact one. */
export function composerDockLayout(width: number): ComposerDockLayout {
  if (width > 0 && width <= DOCK_NARROW_MAX_PX) {
    return { tier: "narrow", modelIconOnly: true, contextLayout: "stacked", contextWidth: "fill" };
  }
  if (width > 0 && width < DOCK_WIDE_MIN_PX) {
    return { tier: "mid", modelIconOnly: false, contextLayout: "inline", contextWidth: "fill" };
  }
  return { tier: "wide", modelIconOnly: false, contextLayout: "inline", contextWidth: "fill" };
}
