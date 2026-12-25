// Kit-internal style helpers. Not a component: the shared fragments the kit's
// components compose from, so a focus ring / hairline / control shell is written
// once and stays token-only.
//
// Every value here is read *inside* a function: kit style fragments never
// snapshot a token at module load, so an appearance switch re-renders them.
import type { OS, StyleProp, ViewStyle } from "nsh";
import { platform } from "nsh";
import { alpha, color, radius, space, touchTarget } from "../tokens";

/** Rounded surfaces ease their corners into the edges (iOS's continuous
 * curvature). NSH maps `borderCurve: "continuous"` to CSS `corner-shape:
 * superellipse(...)` on the web and to the native curve elsewhere; browsers
 * without `corner-shape` keep circular corners, so a pill stays a pill.
 * Every kit component with a `borderRadius` spreads this, and
 * `scripts/kit-size-lint.mjs` fails a rounded skin that omits it. */
export const corners = (): Pick<ViewStyle, "borderCurve"> => ({ borderCurve: "continuous" });

/** The 44px touch floor, for a control whose own ladder height sits under it.
 * Pages never compare window widths themselves: `compact` is the call site's
 * one layout fact (the kit's own breakpoints already read `windowSize`). */
export const touchFloor = (compact: boolean): number => (compact ? touchTarget : controlHeight("default"));

/** The `style` spread that puts a control on the 44px floor: a floor, not a
 * cap — `minHeight` lets a taller control keep its own height and a shorter
 * one grow to the touch target. A `height` would freeze a two-line button at
 * 44px and clip it. Nothing (the component's own size) on a pointer layout. */
export const touchStyle = (compact: boolean): StyleProp<ViewStyle> =>
  compact ? { minHeight: touchTarget } : null;

/** A 44 × 44 square press target (a phone's icon button): `minWidth` and
 * `minHeight`, so a wider label still lays out and a square icon clears the
 * floor without being capped at it. */
export const touchTargetStyle = (compact: boolean): StyleProp<ViewStyle> =>
  compact ? { minWidth: touchTarget, minHeight: touchTarget } : null;

/** The touch floor for a control that takes an explicit height (Input,
 * Select, Combobox, InputGroup, Segmented): `undefined` leaves the size
 * ladder in charge on a pointer layout. */
export const touchHeightProp = (compact: boolean): number | undefined => (compact ? touchTarget : undefined);

/** The dense control ladder the kit uses for sm/default/lg sizes, plus the
 * shell's one *field* size. `field` is the height every toolbar, filter row and
 * form control shares (34px), so a search box, a Select trigger and a range
 * segment sit on one baseline; `sm`/`default`/`lg` stay for dense chrome
 * (menus, icon buttons, inline actions). Touch layouts override the height to
 * the 44px floor at the call site. */
export type ControlSize = "sm" | "default" | "lg" | "field";

/** Height of a control at each size (shadcn radix-mira: 24 / 28 / 32; the
 * product's field shell: 34). */
export const controlHeight = (size: ControlSize): number =>
  size === "sm" ? 24 : size === "lg" ? 32 : size === "field" ? 34 : 28;

/** The resolved height of a control: a call site's explicit height (the touch
 * floor) wins, otherwise the size ladder decides. Every field control reads
 * this instead of writing its own height literal. */
export const controlFieldHeight = (size: ControlSize, height?: number): number => height ?? controlHeight(size);

/** Icon box of a control at each size. */
export const controlIconSize = (size: ControlSize): number => (size === "sm" ? 12 : size === "lg" ? 16 : 14);

/** Radius of a control at each size. */
export const controlRadius = (size: ControlSize): number =>
  size === "sm" ? radius.sm : size === "lg" ? radius.lg : radius.md;

/** Horizontal padding of a control at each size. */
export const controlPadding = (size: ControlSize): number => (size === "sm" ? space.md : size === "lg" ? space.lg : space.md);

/** A style object with its `undefined` entries removed. NSH merges a style
 * array by later-wins, and an explicit `height: undefined` overwrites the
 * default the component set first (the input then collapsed to its 19px text
 * line). Call sites keep passing conditional values; this makes an absent one
 * absent, not a reset. */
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

/** Flatten a `StyleProp` into the single object Solid Glass's component props
 * take (`style?: ViewStyle`), dropping absent entries. Kit call sites pass
 * arrays with conditional `null`s; the vendored sg props do not accept the
 * array form, so the facade normalises once at its boundary. Later parts win,
 * exactly as an nsh style array does. */
export const mergeStyle = (...parts: Array<StyleProp<ViewStyle> | null | undefined>): ViewStyle => {
  const out: Record<string, unknown> = {};
  const walk = (part: StyleProp<ViewStyle> | null | undefined) => {
    if (!part) return;
    if (Array.isArray(part)) {
      for (const entry of part) walk(entry as StyleProp<ViewStyle>);
      return;
    }
    if (typeof part !== "object") return;
    for (const [key, value] of Object.entries(part as Record<string, unknown>)) {
      if (value !== undefined) out[key] = value;
    }
  };
  for (const part of parts) walk(part);
  return out as ViewStyle;
};

/** The keyboard focus ring (shadcn's `ring-2 ring-ring/35`, at a contrast the
 * WCAG non-text floor actually sees).
 *
 * `color.ring` is a translucent wash meant for a resting border: in the dark
 * appearance it is the theme's white at 0.15 alpha, and multiplying it by
 * `0.35` again
 * left an effective alpha of 0.0525 — measured 1.14:1 against the background,
 * where 1.4.11 asks for 3:1. The ring therefore derives from the foreground
 * token at `0.65`: measured 5.78:1 on the dark background (5.44 on the panel,
 * 4.96 on a popover) and 3.73:1 on the light background (3.66 panel, 3.80
 * popover), so one value clears the floor on every surface a control sits on.
 * The resting border keeps `color.ring` — only the ring's contrast changes. */
export const focusRing = (): StyleProp<ViewStyle> => ({
  borderColor: color.ring,
  // An outline, not a box-shadow: the focus ring must survive the web target's
  // style pipeline (a box-shadow set through `focusStyle` reached the element as
  // `none` in the browser, so keyboard users saw no ring at all). The outline is
  // a first-class style property on every platform and paints outside the border
  // box, which is exactly the 2px halo the spec asks for.
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.foreground, 0.65),
  outlineOffset: 0,
});

/** The in-transcript focus ring: the same 2px halo as `focusRing`, with
 * `outline-offset: -2` so the stroke is drawn INSIDE the control's border box.
 * The transcript viewport clips at its top edge (`overflow: hidden`); an
 * outset ring on a control flush with that edge would lose its top stroke.
 * Screens use this on every control that can sit against the clip line. */
export const focusRingInset = (): StyleProp<ViewStyle> => ({ outlineOffset: -2 });

/** The invalid/error ring (shadcn's `aria-invalid:ring-destructive/25`). */
export const invalidRing = (): StyleProp<ViewStyle> => ({
  borderColor: color.destructive,
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.destructive, 0.45),
  outlineOffset: 0,
});

/** The shell of an input-like field (Input, Select trigger, Combobox). */
export const fieldShell = (size: ControlSize = "default"): StyleProp<ViewStyle> => ({
  height: controlHeight(size),
  borderRadius: controlRadius(size),
  ...corners(),
  paddingHorizontal: controlPadding(size),
  ...glassField(),
});

/** A 1px hairline in the border token. */
export const hairline = (): StyleProp<ViewStyle> => ({ height: 1, backgroundColor: color.border });

/** A row that centers its children. */
export const row = (): StyleProp<ViewStyle> => ({ flexDirection: "row", alignItems: "center" });

/** The opacity a disabled control takes (shadcn's `disabled:opacity-50`). */
export const disabledOpacity = 0.5;

// ---- Solid Glass materials -------------------------------------------------
//
// The vendor stylesheet (`solid-glass.css`) paints the finish at the edge:
// a line of light along the top, a hairline round the outside, a shadow
// gathered underneath. Keel reads those values from `theme.solid-glass.json` (no
// colour is written here) and paints the same four legs through NSH's style props.
// The order is always rim → inner edge → contact → shade, so every pane in
// the app belongs to one material.

/** The two blur radii the vendor sheet uses (`--glass-blur` / control). */
export const GLASS_BLUR = "blur(26px) saturate(180%)";
export const GLASS_BLUR_CONTROL = "blur(14px)";

/** Backdrop blur is a web-only finish: the native renderer samples the window
 * material instead of the app background, which washes every glass surface
 * toward light grey and destroys the dark theme's contrast. Native keeps the
 * translucent fill, rim and shadow, so the surface composites over the app
 * background; the web keeps the configured blur unchanged. */
export const glassBlurFor = (os: OS, value: string = GLASS_BLUR): string | undefined =>
  os === "web" ? value : undefined;

/** The platform the app is running on, through the same gate. */
export const glassBlur = (value: string = GLASS_BLUR): string | undefined => glassBlurFor(platform.os, value);

/** The thinnest pane: the panels a page is laid out in (`--panel`). */
export const glassPanel = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.panel,
  borderWidth: 1,
  borderColor: color.glassEdge,
  backdropFilter: glassBlur(),
  boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 0 0 1px ${color.glassInner}`,
});

/** A card pane (`--card`): thicker than a panel, same rim and hairline. */
export const glassCard = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.card,
  borderWidth: 1,
  borderColor: color.glassEdge,
  backdropFilter: glassBlur(),
  boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 0 0 1px ${color.glassInner}, 0 1px 2px ${color.glassContact}`,
});

/** The thickest pane: menus, popovers, dialogs (`--popover`). */
export const glassPopover = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.popover,
  borderWidth: 1,
  borderColor: color.popoverEdge,
  backdropFilter: glassBlur(),
  boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 -1px 0 ${color.popoverUnder}, 0 24px 60px -18px ${color.glassShade}, 0 6px 16px -6px ${color.glassLift}`,
});

/** Small things made of clear glass: a glass button, a quiet chip. */
export const glassControl = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.glassControl,
  borderWidth: 1,
  borderColor: color.glassControlRim,
  backdropFilter: glassBlur(GLASS_BLUR_CONTROL),
  boxShadow: `inset 0 1px 0 ${color.glassRim}, 0 1px 2px ${color.glassContact}`,
});

/** The field a value is typed into: a pane of clear glass to type on. */
export const glassField = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.field,
  borderWidth: 1,
  borderColor: color.fieldEdge,
  boxShadow: `inset 0 1px 0 ${color.fieldRim}`,
});

/** The one chosen / held-open / keyboard-cursor state. */
export const glassState = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.glassState,
  borderWidth: 1,
  borderColor: color.glassStateEdge,
  boxShadow: `inset 0 1px 0 ${color.glassStateRim}`,
});

/** The one state without a border of its own: a menu row, a command row. */
export const glassStateFill = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.glassState,
  boxShadow: `inset 0 1px 0 ${color.glassStateRim}, 0 0 0 1px ${color.glassStateEdge}`,
});

/** A solid primary pane: the ink button, a checked box, a chosen day. */
export const glassPrimary = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.primary,
  borderWidth: 1,
  borderColor: color.primaryEdge,
  backdropFilter: glassBlur(GLASS_BLUR_CONTROL),
  boxShadow: `inset 0 1px 0 ${color.primaryRim}, inset 0 -1px 0 ${color.primaryUnder}, inset 0 0 0 1px ${color.primaryInner}, 0 1px 2px ${color.glassContact}`,
});

/** A groove cut into the surface (an empty switch track, an unchecked box). */
export const glassGroove = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.muted,
  borderWidth: 1,
  borderColor: color.glassEdge,
  boxShadow: `inset 0 1px 1.5px ${color.wellShade}, inset 0 -1px 0 ${color.wellRim}`,
});

/** A knob (a switch thumb, a slider thumb): the brightest small pane. */
export const glassKnob = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.knob,
  boxShadow: `inset 0 1px 0 ${alpha(color.knob, 0.9)}, inset 0 -1px 0 ${alpha(color.foreground, 0.14)}, 0 1px 2px ${color.knobShade}`,
});

/** The tray a row of tabs sits in. */
export const glassTabsTray = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.muted,
  boxShadow: `inset 0 1px 2px ${color.wellShade}, inset 0 -1px 0 ${color.wellRim}`,
});

/** The tab lying open in that tray. */
export const glassTabsActive = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.glassControl,
  borderWidth: 1,
  borderColor: color.glassEdge,
  boxShadow: `inset 0 1px 0 ${color.glassControlRim}, 0 1px 2px ${color.glassContact}`,
});

/** A surfaced popup: popover face + border + radius (menus, popovers, dialogs). */
export const popupSurface = (r: number = radius.lg): StyleProp<ViewStyle> => ({
  ...glassPopover(),
  borderRadius: r,
  ...corners(),
  padding: space.xs,
});

/** The row styling every menu-like list shares (Select, Menu, Command). */
export const menuRow = (): StyleProp<ViewStyle> => ({
  flexDirection: "row",
  alignItems: "center",
  gap: space.md,
  height: controlHeight("default"),
  paddingHorizontal: space.sm,
  borderRadius: radius.sm,
  ...corners(),
});
