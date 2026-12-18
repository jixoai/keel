// The library's design-token surface. Every value comes from the product theme
// (web/theme.solid-glass.json) through
// token(), so the whole catalog follows one appearance switch. Scale constants
// (space / type / radius / motion) live here because they never vary by theme.
//
// The solid-glass visual language is a style reference from Keel; the token
// values are reproduced as design data, not copied component code.
import { token } from "nsh";

export const color = {
  get accent() { return token("accent"); },
  get accentForeground() { return token("accent-foreground"); },
  get background() { return token("background"); },
  get border() { return token("border"); },
  get brand() { return token("brand"); },
  get brandForeground() { return token("brand-foreground"); },
  get brandMuted() { return token("brand-muted"); },
  get brandTint() { return token("brand-muted"); },
  get card() { return token("card"); },
  get cardForeground() { return token("card-foreground"); },
  get chart1() { return token("chart-1"); },
  get chart2() { return token("chart-2"); },
  get chart3() { return token("chart-3"); },
  get chart4() { return token("chart-4"); },
  get chart5() { return token("chart-5"); },
  get codeInline() { return token("code-inline"); },
  get danger() { return token("destructive"); },
  get dangerTint() { return alpha(token("destructive"), 0.12); },
  get destructive() { return token("destructive"); },
  get destructiveForeground() { return token("primary-foreground"); },
  get field() { return token("field"); },
  get fieldEdge() { return token("field-edge"); },
  get fieldRim() { return token("field-rim"); },
  get focusLine() { return token("focus-line"); },
  get foreground() { return token("foreground"); },
  get glassContact() { return token("glass-contact"); },
  get glassControl() { return token("glass-control"); },
  get glassControlRim() { return token("glass-control-rim"); },
  get glassEdge() { return token("glass-edge"); },
  get glassInner() { return token("glass-inner"); },
  get glassLift() { return token("glass-lift"); },
  get glassRim() { return token("glass-rim"); },
  get glassShade() { return token("glass-shade"); },
  get glassState() { return token("glass-state"); },
  get glassStateArmed() { return token("glass-state-armed"); },
  get glassStateEdge() { return token("glass-state-edge"); },
  get glassStateRim() { return token("glass-state-rim"); },
  get headerBorder() { return token("border"); },
  get hover() { return token("hover"); },
  get hoverFaint() { return token("hover-faint"); },
  get info() { return token("link"); },
  get infoTint() { return alpha(token("link"), 0.12); },
  get input() { return token("input"); },
  get knob() { return token("knob"); },
  get knobShade() { return token("knob-shade"); },
  get link() { return token("link"); },
  get mark() { return token("brand-muted"); },
  get markForeground() { return token("foreground"); },
  get muted() { return token("muted"); },
  get mutedForeground() { return token("muted-foreground"); },
  get panel() { return token("panel"); },
  get popover() { return token("popover"); },
  get popoverEdge() { return token("popover-edge"); },
  get popoverForeground() { return token("popover-foreground"); },
  get popoverUnder() { return token("popover-under"); },
  get primary() { return token("primary"); },
  get primaryEdge() { return token("primary-edge"); },
  get primaryForeground() { return token("primary-foreground"); },
  get primaryInner() { return token("primary-inner"); },
  get primaryRim() { return token("primary-rim"); },
  get primaryUnder() { return token("primary-under"); },
  get ring() { return token("ring"); },
  get secondary() { return token("secondary"); },
  get secondaryForeground() { return token("secondary-foreground"); },
  get selected() { return token("accent"); },
  get sidebar() { return token("sidebar"); },
  get sidebarAccent() { return token("sidebar-accent"); },
  get sidebarAccentForeground() { return token("sidebar-accent-foreground"); },
  get sidebarBorder() { return token("sidebar-border"); },
  get sidebarForeground() { return token("sidebar-foreground"); },
  get sidebarPrimary() { return token("sidebar-primary"); },
  get sidebarPrimaryForeground() { return token("sidebar-primary-foreground"); },
  get sidebarRing() { return token("sidebar-ring"); },
  get statusDone() { return token("status-done"); },
  get statusInterrupted() { return token("status-interrupted"); },
  get statusRunning() { return token("status-running"); },
  get success() { return token("success"); },
  get successTint() { return alpha(token("success"), 0.12); },
  get warning() { return token("status-interrupted"); },
  get warningTint() { return alpha(token("status-interrupted"), 0.12); },
  get wellRim() { return token("well-rim"); },
  get wellShade() { return token("well-shade"); },
};

/** The 4pt spacing ladder used across the catalog. */
export const space = {
  none: 0,
  xxs: 2,
  xs: 4,
  sm: 6,
  md: 8,
  lg: 12,
  xl: 16,
  "2xl": 24,
  "3xl": 32,
  "4xl": 40,
} as const;

export const radius = {
  none: 0,
  xs: 4,
  sm: 6,
  md: 8,
  lg: 12,
  xl: 16,
  "2xl": 20,
  pill: 9999,
  get inset() { return token("radius"); },
  get card() { return token("radius-card"); },
  get control() { return token("radius-control"); },
} as const;

export const typeScale = {
  "2xs": 9,
  xs: 10,
  key: 11,
  sm: 12,
  caption: 13,
  base: 14,
  lg: 16,
  xl: 18,
  section: 20,
  "2xl": 24,
  "3xl": 30,
} as const;

export const lineHeight = {
  tight: 1.2,
  snug: 1.35,
  normal: 1.5,
  relaxed: 1.65,
} as const;

export const weight = {
  regular: 400,
  medium: 500,
  semibold: 600,
  bold: 700,
} as const;

export const iconSize = {
  xs: 12,
  sm: 14,
  md: 16,
  lg: 18,
  xl: 20,
  "2xl": 24,
} as const;

export const zIndex = {
  base: 0,
  content: 10,
  header: 20,
  sticky: 30,
  backdrop: 40,
  sheet: 50,
  dialog: 60,
  popover: 70,
  dropdown: 80,
  tooltip: 90,
  toast: 100,
} as const;

export const motion = {
  instant: 0,
  fast: 120,
  base: 180,
  slow: 260,
  stream: 90,
  ease: {
    standard: "cubic-bezier(0.2, 0, 0, 1)",
    emphasis: "cubic-bezier(0.3, 0, 0, 1.1)",
    exit: "cubic-bezier(0.4, 0, 1, 1)",
  },
} as const;

export const font = {
  get mono() { return token("font-mono"); },
} as const;

/** `color` at opacity `a`: the sanctioned way to derive a color. */
export const alpha = (c: string, a: number) =>
  `color-mix(in srgb, ${c} ${Math.round(a * 100)}%, transparent)`;
