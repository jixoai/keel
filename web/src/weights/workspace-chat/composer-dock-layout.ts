// The composer dock controls' adaptive layout (issue #775; en widths and the
// first frame rework are issue #781). The dock row is a usage readout, not a
// table: one fixed-width row put the model left, a `flex:1` void, the context
// block at the right edge and the access mode far right, and a fixed 150 px
// context block could not hold its own two rows cleanly or fit beside
// "完全访问" at narrow widths. The row is split into three tiers by the
// composer's measured width (never the window width: a right status pane or
// the 768 two-pane workspace leaves the composer 289 px):
//
//   · narrow (<= 399 px, e.g. 320's 264 px composer, 390's 334 px, 768's
//     289 px column, and 900's 363 px): ONE compact row that still clears the
//     44 px touch floor — icon-only model, the context block as a flexible
//     stacked readout (value + percent together on the first line, meter +
//     remaining on the second), access mode. The context block fills the space
//     between the two controls, so no void opens and the widest labels
//     (完全访问 / "Full access") fit without overflowing. The tier reaches
//     399 rather than 379 because the English mid row 1 needs 237 (model) +
//     8 (gap) + 115 ("Full access") = 360 px: the old 380–384 composer band
//     only has 354–358 px and overflowed the controls by 6 px (issue #781).
//     Below a 300 px composer the access control also drops to its compact
//     "Full" label, so 320's 264 px composer keeps the context readout out of
//     the access control;
//   · mid (400–639 px, e.g. 480's 424 px, 1024's 479 px, 1100's 555 px): TWO
//     deliberate rows — row 1 model + access mode (space-between; the model
//     box yields width first, `flexShrink: 1`, rather than pushing the access
//     control out), row 2 the context block as one inline usage line
//     (used/window, a flexible meter, percent and remaining adjacent), which
//     reads as one usage unit and removes the mid-width overflow. Mid opens at
//     400: en row 1 needs 360 px headless, so 386 is its zero-headroom edge and
//     380/384 overflowed by 6 px; 400 leaves 14 px headroom;
//   · wide (>= 640 px, e.g. 1200's 655 px, 1280's 735 px, 1440's 688 px): ONE
//     balanced row — model left, the inline usage line filling the middle (its
//     meter absorbs the free width), access mode right.
//
// Before the composer width is measured (`0`), the dock takes the narrow tier.
// A narrow device (390/768) must not flash the wide one-row layout on its
// first frame; a desktop that has not measured yet shows the compact row for
// one frame and settles into its measured tier on the next. The full-label
// threshold is also pure so the compact label is asserted beside the tiers.
//
// Pure and token-backed so the tier boundary is asserted on every target
// (composer-dock-layout.test.ts) and the rendered rectangles are asserted where
// `layout()` reports them (composer-dock-layout-geometry.test.tsx).
/** At and below this composer width the dock is one compact row. */
export const DOCK_NARROW_MAX_PX = 399;
/** At and above this composer width the dock is one balanced three-zone row. */
export const DOCK_WIDE_MIN_PX = 640;
/** At and below this composer width the access control's visible label is the
 * compact short form ("Full" for "Full access"); the accessible name and the
 * menu rows keep the full words. A 320 window leaves the composer 264 px,
 * where the full en label (headless 115 px, browser 106 px) squeezed the
 * stacked context block below its own "2.2k / 128k" + "2%" line. */
export const DOCK_COMPACT_ACCESS_MAX_PX = 299;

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
 * default (a settled layout measures on the next frame): it takes the NARROW
 * face. A narrow device (390/768) must not flash the wide one-row layout
 * before its first measurement; the desktop cost is one compact frame that
 * settles into the measured tier on the next (issue #781, the opposite of
 * issue #775's wide default). */
export function composerDockLayout(width: number): ComposerDockLayout {
  if (width <= DOCK_NARROW_MAX_PX) {
    return { tier: "narrow", modelIconOnly: true, contextLayout: "stacked", contextWidth: "fill" };
  }
  if (width < DOCK_WIDE_MIN_PX) {
    return { tier: "mid", modelIconOnly: false, contextLayout: "inline", contextWidth: "fill" };
  }
  return { tier: "wide", modelIconOnly: false, contextLayout: "inline", contextWidth: "fill" };
}

/** Whether the access control should render its compact visible label for a
 * measured composer width. `0` (pre-measurement, narrow) is compact: the first
 * frame must fit the narrow dock, and the control widens on the next frame
 * when the measured composer has room. */
export function composerDockAccessCompact(width: number): boolean {
  return width <= DOCK_COMPACT_ACCESS_MAX_PX;
}
