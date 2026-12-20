// Issue #381 item 1: the shell's material plan and its fallback's contrast.
//
// These are pure cases (no app), so they run on every `nsh test` target. The
// contrast case reads the real theme tokens, so a retune that breaks WCAG AA
// fails here instead of shipping an unreadable sidebar.
import { setColorScheme, token } from "nsh";
import { expect, test } from "nsh/test";
import booksShellSourceUrl from "../../../screens/books/shell.tsx?url";
import systemBarSourceUrl from "../../../screens/system-bar.tsx?url";
import materialsSourceUrl from "./materials.ts?url";
import sidebarSourceUrl from "./sidebar.tsx?url";
import workspaceShellSourceUrl from "./workspace-shell.tsx?url";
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

test("every shell surface is Liquid Glass from macOS 26.0", () => {
  for (const surface of ["nav", "topbar"] as const) {
    for (const version of ["26.0", "26.1.2", "27.4"]) {
      const plan = resolveShellMaterial({ host: "macos", surface, version });
      expect(plan.surface).toBe(surface);
      expect(plan.kind).toBe("liquid-glass");
      expect(plan.glassEffect).toBe("regular");
      expect(plan.macos).toBe(undefined);
      expect(plan.gradient).toBe(false);
      expect(plan.window).toEqual({ transparent: true, backdrop: "none" });
    }
  }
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

/** The call sites of `resolveShellMaterial(` in a source file, with the
 * argument object's text: enough to prove each call passes `version` without
 * a browser. */
function materialCalls(source: string): Array<{ line: number; args: string }> {
  const needle = "resolveShellMaterial(";
  const calls: Array<{ line: number; args: string }> = [];
  let index = source.indexOf(needle);
  while (index >= 0) {
    const open = index + needle.length;
    let cursor = open;
    let depth = 1;
    while (cursor < source.length && depth > 0) {
      const char = source[cursor];
      if (char === '"' || char === "'" || char === "`") {
        const quote = char;
        cursor += 1;
        while (cursor < source.length) {
          if (source[cursor] === "\\") {
            cursor += 2;
            continue;
          }
          if (source[cursor] === quote) {
            cursor += 1;
            break;
          }
          cursor += 1;
        }
        continue;
      }
      if (char === "/" && source[cursor + 1] === "/") {
        while (cursor < source.length && source[cursor] !== "\n") cursor += 1;
        continue;
      }
      if (char === "/" && source[cursor + 1] === "*") {
        cursor += 2;
        while (cursor < source.length && !(source[cursor] === "*" && source[cursor + 1] === "/")) cursor += 1;
        cursor += 2;
        continue;
      }
      if (char === "(") depth += 1;
      else if (char === ")") depth -= 1;
      cursor += 1;
    }
    calls.push({ line: source.slice(0, index).split("\n").length, args: source.slice(open, Math.max(open, cursor - 1)) });
    index = source.indexOf(needle, cursor);
  }
  return calls;
}

test("the material call guard notices an omitted version", () => {
  const [withoutVersion] = materialCalls('resolveShellMaterial({ host: "macos", surface: "nav" })');
  expect(/\bversion\s*:/.test(withoutVersion.args)).toBe(false);
  const [withVersion] = materialCalls('resolveShellMaterial({ host: "macos", surface: "nav", version: "26.0" })');
  expect(/\bversion\s*:/.test(withVersion.args)).toBe(true);
});

test("every resolveShellMaterial call passes the host's version", async () => {
  const sources = new Map([
    ["materials.ts", materialsSourceUrl],
    ["sidebar.tsx", sidebarSourceUrl],
    ["workspace-shell.tsx", workspaceShellSourceUrl],
  ]);
  for (const [name, url] of sources) {
    const response = await fetch(url);
    const source = await response.text();
    const calls = materialCalls(source);
    expect(calls.length).toBeGreaterThan(0);
    const missing = calls.filter((call) => !/\bversion\s*:/.test(call.args)).map((call) => `${name}:${call.line}`);
    expect(missing).toEqual([]);
  }
});

test("the deleted product bar/books shell files no longer resolve Keel shell materials", async () => {
  for (const [name, url] of [
    ["screens/books/shell.tsx", booksShellSourceUrl],
    ["screens/system-bar.tsx", systemBarSourceUrl],
  ] as const) {
    const response = await fetch(url);
    const source = await response.text();
    expect(`${name}:${source.includes("resolveShellMaterial(")}`).toBe(`${name}:false`);
    expect(`${name}:${source.includes("shellSurfaceStyle(")}`).toBe(`${name}:false`);
  }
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
    // Stock Solid Glass chrome surfaces: the sidebar stop and the popover stop.
    const from = token("sidebar");
    const to = token("popover");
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
    const tint = token("popover");
    // `token()` normalizes the theme's rgba() to 8-digit hex (#rrggbbaa).
    const value = tint.replace("#", "");
    expect(value.length === 6 || value.length === 8).toBe(true);
    const [r, g, b] = [0, 2, 4].map((index) => parseInt(value.slice(index, index + 2), 16));
    const alpha = value.length === 8 ? parseInt(value.slice(6, 8), 16) / 255 : 1;
    for (const backdrop of [[255, 255, 255], [0, 0, 0]]) {
      const composed = `rgb(${[r, g, b].map((channel, index) => Math.round(alpha * channel + (1 - alpha) * backdrop[index])).join(", ")})`;
      for (const ink of [token("foreground"), token("muted-foreground")]) {
        expect(contrastRatio(ink, composed)).toBeGreaterThanOrEqual(4.5);
      }
    }
  }
  setColorScheme("dark");
});
