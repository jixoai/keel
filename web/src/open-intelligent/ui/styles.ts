// Kit-internal style helpers. The solid-glass material is built from theme
// tokens only: rim light, inner edge, contact shadow, shade. Every value is
// read inside a function so an appearance switch re-renders the finish.
import type { StyleProp, ViewStyle } from "nsh";
import { alpha, color, radius, space } from "./tokens";

export type ControlSize = "sm" | "default" | "lg" | "field";

export const controlHeight = (size: ControlSize): number =>
  size === "sm" ? 24 : size === "lg" ? 32 : size === "field" ? 34 : 28;

export const controlIconSize = (size: ControlSize): number =>
  size === "sm" ? 12 : size === "lg" ? 16 : 14;

export const controlRadius = (size: ControlSize): number =>
  size === "sm" ? radius.sm : size === "lg" ? radius.lg : radius.md;

export const controlPadding = (size: ControlSize): number =>
  size === "sm" ? space.md : size === "lg" ? space.lg : space.md;

export const disabledOpacity = 0.5;

/** Drop keys whose value is undefined so a later style entry cannot reset a
 * default with an explicit `undefined`. */
export const withoutUndefined = <T extends object>(style: StyleProp<T>): StyleProp<T> => {
  if (!style) return style;
  if (Array.isArray(style)) return style.map((entry) => withoutUndefined(entry)) as StyleProp<T>;
  if (typeof style !== "object") return style;
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(style as Record<string, unknown>)) {
    if (value !== undefined) out[key] = value;
  }
  return out as T;
};

export const focusRing = (): ViewStyle => ({
  borderColor: color.ring,
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.foreground, 0.65),
  outlineOffset: 0,
});

export const invalidRing = (): ViewStyle => ({
  borderColor: color.destructive,
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.destructive, 0.45),
  outlineOffset: 0,
});

export const fieldShell = (size: ControlSize = "default"): ViewStyle => ({
  height: controlHeight(size),
  borderRadius: controlRadius(size),
  paddingHorizontal: controlPadding(size),
  ...glassField(),
});

export const hairline = (): ViewStyle => ({ height: 1, backgroundColor: color.border });

export const row = (): ViewStyle => ({ flexDirection: "row", alignItems: "center" });

export const GLASS_BLUR = "blur(26px) saturate(180%)";
export const GLASS_BLUR_CONTROL = "blur(14px)";

export const glassPanel = (): ViewStyle => ({
  backgroundColor: color.panel,
  borderWidth: 1,
  borderColor: color.glassEdge,
  backdropFilter: GLASS_BLUR,
  boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 0 0 1px ${color.glassInner}`,
});

export const glassCard = (): ViewStyle => ({
  backgroundColor: color.card,
  borderWidth: 1,
  borderColor: color.glassEdge,
  backdropFilter: GLASS_BLUR,
  boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 0 0 1px ${color.glassInner}, 0 1px 2px ${color.glassContact}`,
});

export const glassPopover = (): ViewStyle => ({
  backgroundColor: color.popover,
  borderWidth: 1,
  borderColor: color.popoverEdge,
  backdropFilter: GLASS_BLUR,
  boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 -1px 0 ${color.popoverUnder}, 0 24px 60px -18px ${color.glassShade}, 0 6px 16px -6px ${color.glassLift}`,
});

export const glassControl = (): ViewStyle => ({
  backgroundColor: color.glassControl,
  borderWidth: 1,
  borderColor: color.glassControlRim,
  backdropFilter: GLASS_BLUR_CONTROL,
  boxShadow: `inset 0 1px 0 ${color.glassRim}, 0 1px 2px ${color.glassContact}`,
});

export const glassField = (): ViewStyle => ({
  backgroundColor: color.field,
  borderWidth: 1,
  borderColor: color.fieldEdge,
  boxShadow: `inset 0 1px 0 ${color.fieldRim}`,
});

export const glassState = (): ViewStyle => ({
  backgroundColor: color.glassState,
  borderWidth: 1,
  borderColor: color.glassStateEdge,
  boxShadow: `inset 0 1px 0 ${color.glassStateRim}`,
});

export const glassStateFill = (): ViewStyle => ({
  backgroundColor: color.glassState,
  boxShadow: `inset 0 1px 0 ${color.glassStateRim}, 0 0 0 1px ${color.glassStateEdge}`,
});

export const glassPrimary = (): ViewStyle => ({
  backgroundColor: color.primary,
  borderWidth: 1,
  borderColor: color.primaryEdge,
  backdropFilter: GLASS_BLUR_CONTROL,
  boxShadow: `inset 0 1px 0 ${color.primaryRim}, inset 0 -1px 0 ${color.primaryUnder}, inset 0 0 0 1px ${color.primaryInner}, 0 1px 2px ${color.glassContact}`,
});

export const glassGroove = (): ViewStyle => ({
  backgroundColor: color.muted,
  borderWidth: 1,
  borderColor: color.glassEdge,
  boxShadow: `inset 0 1px 1.5px ${color.wellShade}, inset 0 -1px 0 ${color.wellRim}`,
});

export const glassKnob = (): ViewStyle => ({
  backgroundColor: color.knob,
  boxShadow: `inset 0 1px 0 ${alpha(color.knob, 0.9)}, inset 0 -1px 0 ${alpha(color.foreground, 0.14)}, 0 1px 2px ${color.knobShade}`,
});

export const glassTabsTray = (): ViewStyle => ({
  backgroundColor: color.muted,
  boxShadow: `inset 0 1px 2px ${color.wellShade}, inset 0 -1px 0 ${color.wellRim}`,
});

export const glassTabsActive = (): ViewStyle => ({
  backgroundColor: color.glassControl,
  borderWidth: 1,
  borderColor: color.glassEdge,
  boxShadow: `inset 0 1px 0 ${color.glassControlRim}, 0 1px 2px ${color.glassContact}`,
});

export const popupSurface = (r: number = radius.lg): ViewStyle => ({
  ...glassPopover(),
  borderRadius: r,
  padding: space.xs,
});

export const menuRow = (): ViewStyle => ({
  flexDirection: "row",
  alignItems: "center",
  gap: space.md,
  height: controlHeight("default"),
  paddingHorizontal: space.sm,
  borderRadius: radius.sm,
});
