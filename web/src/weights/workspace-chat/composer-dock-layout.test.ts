// The composer dock controls' tier boundaries (issue #775): a pure layout so
// the narrow/mid/wide split is asserted on every target, and the rendered
// rectangles are asserted where `layout()` reports them in
// composer-dock-layout-geometry.test.tsx.
import { expect, test } from "nsh/test";
import {
  composerDockAccessCompact,
  composerDockLayout,
  DOCK_COMPACT_ACCESS_MAX_PX,
  DOCK_NARROW_MAX_PX,
  DOCK_WIDE_MIN_PX,
} from "./composer-dock-layout";

// Issue #781: 0 is the pre-measurement frame. It takes the NARROW face so a
// narrow device (390/768) never flashes the wide one-row layout before its
// first measurement; a desktop shows the compact face for one frame and
// settles into its measured tier on the next.
test("composer dock layout: 0 (pre-measure) takes the narrow face", () => {
  expect(composerDockLayout(0)).toEqual({
    tier: "narrow",
    modelIconOnly: true,
    contextLayout: "stacked",
    contextWidth: "fill",
  });
});

test("composer dock layout: narrow keeps the icon model and a stacked readout", () => {
  // 380–399 stay narrow after #781: the English mid row 1 needs 360 px, and
  // the 380/384 composer band only has 354/358 px controls (it overflowed by
  // 6 px before the boundary moved from 379 to 399).
  for (const width of [1, 264, 289, 334, 363, 380, 384, 395, DOCK_NARROW_MAX_PX]) {
    expect(composerDockLayout(width)).toEqual({
      tier: "narrow",
      modelIconOnly: true,
      contextLayout: "stacked",
      contextWidth: "fill",
    });
  }
});

test("composer dock layout: mid splits into two rows with the inline usage line", () => {
  for (const width of [DOCK_NARROW_MAX_PX + 1, 420, 424, 479, 555, DOCK_WIDE_MIN_PX - 1]) {
    expect(composerDockLayout(width)).toEqual({
      tier: "mid",
      modelIconOnly: false,
      contextLayout: "inline",
      contextWidth: "fill",
    });
  }
});

test("composer dock layout: wide is one balanced row with the inline usage line", () => {
  for (const width of [DOCK_WIDE_MIN_PX, 655, 688, 735, 1200]) {
    expect(composerDockLayout(width)).toEqual({
      tier: "wide",
      modelIconOnly: false,
      contextLayout: "inline",
      contextWidth: "fill",
    });
  }
});

test("composer dock access label: compact under a 300 px composer, full from 300 (and pre-measure)", () => {
  // Pre-measure is narrow, so its access label is compact too (first frame fits).
  expect(composerDockAccessCompact(0)).toBe(true);
  for (const width of [1, 264, 289, DOCK_COMPACT_ACCESS_MAX_PX]) {
    expect(composerDockAccessCompact(width)).toBe(true);
  }
  for (const width of [DOCK_COMPACT_ACCESS_MAX_PX + 1, 334, 380, 399, 400, 424, 479, 735]) {
    expect(composerDockAccessCompact(width)).toBe(false);
  }
});
