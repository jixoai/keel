// L · Shell materials — what a chrome surface is made of, per host.
//
// Issue #381 (0.2x shell report) item 1: the primary navigation, the secondary
// navigation and the top bar belong to the window, not to a painted panel. The
// runtime already exposes every material this app may ask for, so this module
// is one explicit plan instead of a component-level mix of tints and blurs:
//
//   | host                    | material                                      | API |
//   |-------------------------|-----------------------------------------------|-----|
//   | macOS 26+               | Liquid Glass                                  | `glassEffect` + `glassTintColor` |
//   | macOS < 26              | Vibrancy                                      | `macos.backdrop` (`NSVisualEffectView`) |
//   | Windows 11              | Mica (the window's system backdrop)           | window `transparent` + `backdrop` |
//   | Linux, web, iOS, Android| none: the gradient fallback                   | `backgroundImage` |
//   | terminal                | none: the gradient plan, drawn as the host's  | – |
//   |                         | own background (no colours in a terminal)     |   |
//
// The `sidebar` / `headerView` roles are AppKit's `NSVisualEffectMaterial`
// names (the roles AppKit documents for a sidebar and a header). On Windows the
// runtime's `Backdrop` is window-wide; `"window"` is its Mica family backdrop
// (Mica Alt / Acrylic are not separately addressable through 0.9.0's typed
// API, and this module never claims they are). The five-view `windows.backdrop`
// material (`{ material: "blur" }`) is only the transparent-window blur; with a
// window backdrop in place it would blur the material itself, so it is not
// requested here.
//
// Fallback: web and Linux get a two-stop gradient, not an opaque colour and not
// a blur pretending to be glass. The stops are theme tokens
// (`shell-surface-from` / `shell-surface-to`); the shell-material test measures
// the foreground and muted-foreground contrast against both stops in both
// appearances (WCAG AA, 4.5:1), so a future retune fails the gate instead of
// silently shipping an unreadable sidebar.
//
// Native never declares `backdropFilter`: the native renderer samples the
// window material for a backdrop blur and washes every glass surface toward
// grey (see `glassBlurFor` in `../components/styles`). A view-level
// `macos.backdrop` and `glassEffect` are the supported paths instead.
import type { OS, StyleProp, ViewStyle } from "nsh";
import { platform, token } from "nsh";

/** The two chrome surfaces this change gives a material. */
export type ShellSurface = "nav" | "topbar";

/** The host the surface is resolved for; `terminal` is a drawn host with no
 * colours of its own (the plan still names the fallback, the terminal host
 * draws none of it). */
export type ShellHost = OS | "terminal";

/** What the surface resolves to. */
export type ShellMaterialKind = "liquid-glass" | "vibrancy" | "mica" | "gradient" | "terminal";

/** The `macos` view prop a vibrancy surface spreads. */
export interface ShellMacosBackdrop {
  backdrop: {
    material: "sidebar" | "headerView";
    blending: "behindWindow";
    state: "followsWindowActiveState";
  };
}

/** The window attributes a material host sets once at boot. */
export interface ShellWindowBackdrop {
  transparent: true;
  backdrop: "none" | "window";
}

/** One surface's resolved material. Pure: every field is computed from the
 * host, the surface and the OS version, so the test can pin each branch. */
export interface ShellMaterialPlan {
  surface: ShellSurface;
  kind: ShellMaterialKind;
  /** The window's own material (null on a fallback host). */
  window: ShellWindowBackdrop | null;
  /** Spread as `macos={{ backdrop }}` (vibrancy only). */
  macos?: ShellMacosBackdrop;
  /** The style's `glassEffect` value (Liquid Glass only). */
  glassEffect?: "regular";
  /** The fallback is the two-stop gradient (no window material). */
  gradient: boolean;
}

/** The first integer of an OS version (`"26.1.2"` → 26, `"15.5"` → 15,
 * missing/odd → 0: the pre-Liquid-Glass path, which is the safe default). */
export function majorVersion(version: string | undefined): number {
  if (!version) return 0;
  const match = /^(\d+)/.exec(version.trim());
  if (!match) return 0;
  const value = Number(match[1]);
  return Number.isFinite(value) ? value : 0;
}

/** Whether the host draws a system material behind this app (macOS, Windows).
 * A terminal on macOS is still a terminal: the machine's OS proves nothing
 * about the host's materials, so the caller passes `terminal` for it. */
export function materialHost(host: ShellHost): boolean {
  return host === "macos" || host === "windows";
}

/** Whether the app's root should let the window's material show through
 * (`"material"`) or paint the theme's own background (`"theme"`). */
export function shellWindowSurface(host: ShellHost): "material" | "theme" {
  return materialHost(host) ? "material" : "theme";
}

/** The host, as the material resolver sees it: a terminal never has materials
 * even when the machine's OS is macOS. */
export function shellHost(idiom: string, os: OS): ShellHost {
  return idiom === "terminal" ? "terminal" : os;
}

/** Resolve one surface's material. `version` is required (it may still be
 * `undefined` when the host has no version): a caller must pass the host's
 * version rather than let an omission fall back to the pre-26 path. */
export function resolveShellMaterial(input: {
  host: ShellHost;
  surface: ShellSurface;
  version: string | undefined;
}): ShellMaterialPlan {
  const { host, surface } = input;
  if (host === "macos") {
    if (majorVersion(input.version) >= 26) {
      return {
        surface,
        kind: "liquid-glass",
        window: { transparent: true, backdrop: "none" },
        glassEffect: "regular",
        gradient: false,
      };
    }
    return {
      surface,
      kind: "vibrancy",
      window: { transparent: true, backdrop: "none" },
      macos: {
        backdrop: {
          material: surface === "nav" ? "sidebar" : "headerView",
          blending: "behindWindow",
          state: "followsWindowActiveState",
        },
      },
      gradient: false,
    };
  }
  if (host === "windows") {
    // The window carries Mica; the views above it stay transparent. Only the
    // main column paints its own background, so Mica shows at the chrome.
    return {
      surface,
      kind: "mica",
      window: { transparent: true, backdrop: "window" },
      gradient: false,
    };
  }
  if (host === "terminal") {
    // A terminal cannot draw a gradient. It keeps the theme's flat colour (the
    // roles its chrome had before this change); an unpainted panel also made
    // the terminal host reserve 8 cells, narrowing the session column
    // (measured, 2026-12-16).
    return { surface, kind: "terminal", window: null, gradient: false };
  }
  return { surface, kind: "gradient", window: null, gradient: true };
}

/** The style a resolved surface paints. Theme reads happen here (inside the
 * function), so an appearance switch re-renders the gradient and tint. */
export function shellSurfaceStyle(plan: ShellMaterialPlan): StyleProp<ViewStyle> {
  if (plan.kind === "terminal") {
    return { backgroundColor: plan.surface === "nav" ? token("sidebar") : token("background") };
  }
  if (plan.gradient) {
    return {
      backgroundColor: "transparent",
      backgroundImage: `linear-gradient(180deg, ${token("shell-surface-from")} 0%, ${token("shell-surface-to")} 100%)`,
    };
  }
  if (plan.kind === "liquid-glass") {
    // The glass is clear over a light backdrop; the tint paints the surface
    // over it so the ink's contrast does not depend on the wallpaper (the
    // tint test composites it over white and black). `glassTintColor` alone
    // was not enough on macOS 27 (measured: a white backdrop came through at
    // ~#b0b0b0 with light ink).
    return {
      backgroundColor: token("shell-surface-tint"),
      glassEffect: plan.glassEffect ?? "regular",
      glassTintColor: token("shell-surface-tint"),
    };
  }
  // Vibrancy and Mica are drawn by the system behind the view; the tint is the
  // legibility floor over an arbitrary wallpaper. Native never asks for a
  // backdrop blur (see the header note).
  return {
    backgroundColor: token("shell-surface-tint"),
    backdropFilter: undefined,
  };
}

/** The host the app is running on, for the callers that cannot pass one. */
export function currentShellHost(): ShellHost {
  return shellHost(platform.idiom, platform.os);
}

/** The window attributes the current host's material needs, or null on a
 * fallback host. The desktop shell applies this once at boot; the kit never
 * calls the window API itself. */
export function shellWindowBackdrop(host: ShellHost = currentShellHost()): ShellWindowBackdrop | null {
  return resolveShellMaterial({ host, surface: "nav", version: platform.version }).window;
}

// ---- WCAG contrast --------------------------------------------------------

/** The RGB channels of a hex (`#rgb`, `#rrggbb`, `#rrggbbaa`) or `rgb()` /
 * `rgba()` colour, or null for anything else (a named colour, a gradient). */
function rgbChannels(color: string): [number, number, number] | null {
  const value = color.trim();
  const functional = /^rgba?\(([^)]+)\)$/i.exec(value);
  if (functional) {
    const parts = functional[1].split(/[\s,/]+/).filter((part) => part.length > 0);
    if (parts.length < 3) return null;
    const channels = parts.slice(0, 3).map((part) =>
      part.endsWith("%") ? (Number(part.slice(0, -1)) / 100) * 255 : Number(part),
    );
    if (channels.some((channel) => !Number.isFinite(channel))) return null;
    return [channels[0], channels[1], channels[2]];
  }
  const hex = value.replace(/^#/, "");
  const full =
    hex.length === 3 || hex.length === 4
      ? hex
          .slice(0, 3)
          .split("")
          .map((part) => part + part)
          .join("")
      : hex.slice(0, 6);
  if (!/^[0-9a-fA-F]{6}$/.test(full)) return null;
  return [0, 2, 4].map((index) => parseInt(full.slice(index, index + 2), 16)) as [number, number, number];
}

/** Relative luminance of a hex or `rgb()` colour (WCAG 2.1's formula);
 * `NaN` for a colour this cannot read. */
export function relativeLuminance(color: string): number {
  const rgb = rgbChannels(color);
  if (!rgb) return Number.NaN;
  const linear = rgb.map((channel) => {
    const normalized = Math.max(0, Math.min(255, channel)) / 255;
    return normalized <= 0.03928 ? normalized / 12.92 : Math.pow((normalized + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
}

/** WCAG 2.1 contrast ratio between two `#rrggbb` colours. */
export function contrastRatio(a: string, b: string): number {
  const [lighter, darker] = [relativeLuminance(a), relativeLuminance(b)].sort((left, right) => right - left);
  return (lighter + 0.05) / (darker + 0.05);
}
