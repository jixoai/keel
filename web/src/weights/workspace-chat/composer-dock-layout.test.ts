// The composer dock controls' tier boundaries (issue #775): a pure layout so
// the narrow/mid/wide split is asserted on every target, and the rendered
// rectangles are asserted where `layout()` reports them in
// composer-dock-layout-geometry.test.tsx.
import { expect, test } from "nsh/test";
import {
  composerDockLayout,
  DOCK_NARROW_MAX_PX,
  DOCK_WIDE_MIN_PX,
} from "./composer-dock-layout";

test("composer dock layout: 0 (pre-measure) takes the wide face", () => {
  expect(composerDockLayout(0)).toEqual({
    tier: "wide",
    modelIconOnly: false,
    contextLayout: "inline",
    contextWidth: "fill",
  });
});

test("composer dock layout: narrow keeps the icon model and a stacked readout", () => {
  for (const width of [1, 264, 289, 334, DOCK_NARROW_MAX_PX]) {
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
