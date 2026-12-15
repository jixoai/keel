// Issue #381 item 1: the shell's material plan and its fallback's contrast.
//
// These are pure cases (no app), so they run on every `nsh test` target. The
// contrast case reads the real theme tokens, so a retune that breaks WCAG AA
// fails here instead of shipping an unreadable sidebar.
import { setColorScheme, token } from "nsh";
import { expect, test } from "nsh/test";
import {
  contrastRatio,
  majorVersion,
  materialHost,
  relativeLuminance,
  resolveShellMaterial,
  shellHost,
  shellWindowSurface,
} from "./materials";

test("macOS 26 and later resolves Liquid Glass", () => {
  const nav = resolveShellMaterial({ host: "macos", surface: "nav", version: "26.0" });
  expect(nav.kind).toBe("liquid-glass");
  expect(nav.glassEffect).toBe("regular");
  expect(nav.macos).toBe(undefined);
  expect(nav.gradient).toBe(false);
  expect(nav.window).toEqual({ transparent: true, backdrop: "none" });
  const later = resolveShellMaterial({ host: "macos", surface: "nav", version: "27.4" });
  expect(later.kind).toBe("liquid-glass");
});

test("macOS before 26 resolves Vibrancy with the AppKit role per surface", () => {
  const nav = resolveShellMaterial({ host: "macos", surface: "nav", version: "15.6" });
  expect(nav.kind).toBe("vibrancy");
  expect(nav.macos).toEqual({
    backdrop: { material: "sidebar", blending: "behindWindow", state: "followsWindowActiveState" },
  });
  expect(nav.gradient).toBe(false);
  const topbar = resolveShellMaterial({ host: "macos", surface: "topbar", version: "14.0" });
  expect(topbar.macos?.backdrop.material).toBe("headerView");
  // An unreadable version is the pre-26 path, never Liquid Glass.
  const unknown = resolveShellMaterial({ host: "macos", surface: "nav", version: undefined });
  expect(unknown.kind).toBe("vibrancy");
});

test("Windows resolves the window's Mica backdrop", () => {
  const plan = resolveShellMaterial({ host: "windows", surface: "nav", version: "10.0.22631" });
  expect(plan.kind).toBe("mica");
  expect(plan.window).toEqual({ transparent: true, backdrop: "window" });
  expect(plan.macos).toBe(undefined);
  expect(plan.gradient).toBe(false);
});

test("Web, Linux and mobile fall back to the gradient", () => {
  for (const host of ["web", "linux", "ios", "android"] as const) {
    const plan = resolveShellMaterial({ host, surface: "nav", version: "0.0" });
    expect(plan.kind).toBe("gradient");
    expect(plan.gradient).toBe(true);
    expect(plan.window).toBe(null);
    expect(plan.macos).toBe(undefined);
  }
});

test("a terminal keeps the theme's flat chrome colours, not a gradient", () => {
  const plan = resolveShellMaterial({ host: "terminal", surface: "nav", version: "15.0" });
  expect(plan.kind).toBe("terminal");
  expect(plan.gradient).toBe(false);
  expect(plan.window).toBe(null);
});

test("the host and the window surface follow the idiom, not the machine's OS", () => {
  expect(shellHost("terminal", "macos")).toBe("terminal");
  expect(shellHost("desktop", "macos")).toBe("macos");
  expect(shellWindowSurface("macos")).toBe("material");
  expect(shellWindowSurface("windows")).toBe("material");
  expect(shellWindowSurface("linux")).toBe("theme");
  expect(shellWindowSurface("web")).toBe("theme");
  expect(materialHost("ios")).toBe(false);
});

test("majorVersion reads the leading integer only", () => {
  expect(majorVersion("26.1.2")).toBe(26);
  expect(majorVersion("15")).toBe(15);
  expect(majorVersion(" 14.7 ")).toBe(14);
  expect(majorVersion("")).toBe(0);
  expect(majorVersion(undefined)).toBe(0);
  expect(majorVersion("beta")).toBe(0);
});

test("relative luminance and contrast are WCAG's", () => {
  expect(relativeLuminance("#000000")).toBe(0);
  expect(Math.round(relativeLuminance("#ffffff") * 1000)).toBe(1000);
  expect(Math.abs(contrastRatio("#000000", "#ffffff") - 21) < 0.01).toBe(true);
  expect(Math.abs(contrastRatio("#ffffff", "#000000") - 21) < 0.01).toBe(true);
  // The order of the arguments never changes the ratio.
  expect(contrastRatio("#123456", "#abcdef")).toBe(contrastRatio("#abcdef", "#123456"));
});

test("the gradient fallback keeps foreground and muted text at WCAG AA", () => {
  for (const scheme of ["light", "dark"] as const) {
    setColorScheme(scheme);
    const from = token("shell-surface-from");
    const to = token("shell-surface-to");
    for (const ink of [token("foreground"), token("muted-foreground")]) {
      expect(contrastRatio(ink, from)).toBeGreaterThanOrEqual(4.5);
      expect(contrastRatio(ink, to)).toBeGreaterThanOrEqual(4.5);
    }
    // "Bright but not white" / its dark analogue: the fallback is a real
    // gradient, not the theme's flat page colour.
    expect(from).not.toBe(to);
    expect(from).not.toBe(token("background"));
    expect(to).not.toBe(token("background"));
  }
  setColorScheme("dark");
});

test("the material tint keeps the chrome ink at WCAG AA over white and black", () => {
  for (const scheme of ["light", "dark"] as const) {
    setColorScheme(scheme);
    const tint = token("shell-surface-tint");
    // `token()` normalizes the theme's rgba() to 8-digit hex (#rrggbbaa).
    const value = tint.replace("#", "");
    expect(value.length === 6 || value.length === 8).toBe(true);
    const [r, g, b] = [0, 2, 4].map((index) => parseInt(value.slice(index, index + 2), 16));
    const alpha = value.length === 8 ? parseInt(value.slice(6, 8), 16) / 255 : 1;
    for (const backdrop of [[255, 255, 255], [0, 0, 0]]) {
      const composed = `rgb(${[r, g, b].map((channel, index) => Math.round(alpha * channel + (1 - alpha) * backdrop[index])).join(", ")})`;
      for (const ink of [token("foreground"), token("shell-material-muted")]) {
        expect(contrastRatio(ink, composed)).toBeGreaterThanOrEqual(4.5);
      }
    }
  }
  setColorScheme("dark");
});
