// The icon renderer (change keel-icon-image-storage): a composed recipe becomes
// a PNG identity image. The SVG helpers are fixture/offline art only; a host
// without an offscreen canvas refuses the save rather than writing SVG.
//
// Issue #327: the identity palette is theme-neutral. The web `nsh test` target
// is blocked by the documented nsh 0.9.0 defect, so this suite runs on the TUI
// target and asserts the shared render projection (SVG bytes) while switching
// the appearance context. The PNG branch uses the same palette and drawing
// helpers; only the encoder differs.
import { setColorScheme, token } from "nsh";
import { expect, test } from "nsh/test";
import {
  iconSvg,
  iconSvgDataUrl,
  identityIconPalette,
  IconRenderUnavailableError,
  renderIconImage,
  type IconPalette,
} from "./icon-image";

const palette: IconPalette = { background: "#0f172a", foreground: "#f8fafc", pattern: "#94a3b8" };

test("icon svg: gradient, pattern, shape clip and text are self-contained", () => {
  const svg = iconSvg({
    text: "🚀发", fontSize: 20, displaySize: 48, pattern: "dots",
    gradientStart: "#2563eb", gradientEnd: "#14b8a6", gradientAngle: 135, shape: "circle",
  }, palette);
  expect(svg.startsWith("<svg ")).toBe(true);
  expect(svg.includes("<linearGradient")).toBe(true);
  expect(svg.includes("<pattern")).toBe(true);
  expect(svg.includes("<clipPath")).toBe(true);
  expect(svg.includes('clip-path="url(#clip)"')).toBe(true);
  expect(svg.includes("🚀发")).toBe(true);
  // A self-contained document references no external resource or script.
  expect(/<script|<image|href=/.test(svg)).toBe(false);
});

test("icon svg: text is XML-escaped and the data URL is a real image source", () => {
  const svg = iconSvg({ text: "<&>\"" }, palette);
  expect(svg.includes("&lt;&amp;&gt;&quot;")).toBe(true);
  expect(iconSvgDataUrl({ text: "售" }, palette).startsWith("data:image/svg+xml;charset=utf-8,")).toBe(true);
});

test("renderIconImage: a canvas-less host refuses the identity-image write", async () => {
  let failure: unknown;
  try {
    await renderIconImage({ text: "售", shape: "square" }, palette);
  } catch (error) {
    failure = error;
  }
  expect(failure instanceof IconRenderUnavailableError).toBe(true);
  expect((failure as IconRenderUnavailableError).code).toBe("ERR_ICON_RENDER_UNAVAILABLE");
});

// ---- issue #327: one theme-neutral, contrast-aware palette -----------------

const recipe = {
  text: "🚀发", fontSize: 20, displaySize: 48, pattern: "dots" as const,
  gradientStart: "#2563eb", gradientEnd: "#14b8a6", gradientAngle: 135, shape: "circle" as const,
};

test("identity palette: switching light/dark produces byte-identical image bytes", () => {
  setColorScheme("light");
  const lightForegroundToken = token("foreground");
  const lightPalette = identityIconPalette(recipe);
  const lightBytes = iconSvg(recipe, lightPalette);
  setColorScheme("dark");
  // The context really changed: the theme token moved, the identity bytes did not.
  expect(token("foreground")).not.toBe(lightForegroundToken);
  const darkPalette = identityIconPalette(recipe);
  const darkBytes = iconSvg(recipe, darkPalette);
  setColorScheme("dark");
  expect(darkPalette).toEqual(lightPalette);
  expect(darkBytes).toBe(lightBytes);
});

test("identity palette: midpoint contrast meets 3:1 with the better glyph", () => {
  const solid = identityIconPalette({ text: "售" });
  expect(contrastRatio(solid.foreground, solid.background)).toBeGreaterThanOrEqual(7);
  expect(solid.pattern).toBe(solid.foreground);

  const lightGlyph = "#f8fafc";
  const darkGlyph = "#111827";
  // The glyph is centered, so its background is the gradient midpoint, not
  // either stop. The extremes below keep the assertion honest for pairs that
  // cannot be readable at every point (e.g. black→white is ~1.18:1 at a stop).
  const gradients: Array<[string, string]> = [
    ["#2563eb", "#14b8a6"],
    ["#f59e0b", "#ef4444"],
    ["#0ea5e9", "#6366f1"],
    ["#ffffff", "#f8fafc"],
    ["#000000", "#ffffff"],
    ["#ff0000", "#00ff00"],
  ];
  for (const [start, end] of gradients) {
    const gradient = identityIconPalette({ text: "售", gradientStart: start, gradientEnd: end });
    const midpoint = mixHex(start, end);
    const chosen = contrastRatio(gradient.foreground, midpoint);
    const alternate = contrastRatio(
      gradient.foreground === lightGlyph ? darkGlyph : lightGlyph,
      midpoint,
    );
    expect(chosen).toBeGreaterThanOrEqual(alternate);
    expect(chosen).toBeGreaterThanOrEqual(3);
    expect(gradient.background).toBe(midpoint);
    expect(gradient.pattern).toBe(gradient.foreground);
  }
});

test("identity palette: shipped recipes do not regress below the pre-#327 palettes", () => {
  // Scoped to the representative recipes the editors ship. This is not a
  // universal end-stop invariant: the glyph sits at the midpoint, so an
  // extreme pair like #000000→#ffffff is ~1.18:1 at the black stop while its
  // midpoint glyph is ~4.4:1. The regression check below is for these recipes.
  const shipped: Array<[string, string]> = [
    ["#2563eb", "#14b8a6"],
    ["#f59e0b", "#ef4444"],
    ["#0ea5e9", "#6366f1"],
    ["#ffffff", "#f8fafc"],
  ];
  for (const [start, end] of shipped) {
    const gradient = identityIconPalette({ text: "售", gradientStart: start, gradientEnd: end });
    const worst = (foreground: string) => Math.min(
      contrastRatio(foreground, start),
      contrastRatio(foreground, end),
    );
    const previousBest = Math.max(worst("#e7ece7"), worst("#242b27"));
    expect(worst(gradient.foreground)).toBeGreaterThanOrEqual(previousBest);
  }
});

// Independent WCAG maths for the test's readability assertion (not the
// production helper, so a regression in the palette cannot hide behind shared
// code).
function parseHex(value: string): { r: number; g: number; b: number } {
  const hex = value.replace("#", "");
  const full = hex.length === 3 ? hex.split("").map((digit) => digit + digit).join("") : hex;
  const packed = Number.parseInt(full, 16);
  return { r: (packed >> 16) & 0xff, g: (packed >> 8) & 0xff, b: packed & 0xff };
}

function luminance(value: { r: number; g: number; b: number }): number {
  const linear = (channel: number): number => {
    const unit = channel / 255;
    return unit <= 0.03928 ? unit / 12.92 : ((unit + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * linear(value.r) + 0.7152 * linear(value.g) + 0.0722 * linear(value.b);
}

function contrastRatio(foreground: string, background: string): number {
  const first = luminance(parseHex(foreground));
  const second = luminance(parseHex(background));
  return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05);
}

function mixHex(first: string, second: string): string {
  const a = parseHex(first);
  const b = parseHex(second);
  return `#${[a.r + b.r, a.g + b.g, a.b + b.b]
    .map((sum) => Math.round(sum / 2).toString(16).padStart(2, "0"))
    .join("")}`;
}
