// The icon renderer (change keel-icon-image-storage): a composed recipe becomes
// a PNG identity image. The SVG helpers are fixture/offline art only; a host
// without an offscreen canvas refuses the save rather than writing SVG.
import { expect, test } from "nsh/test";
import { iconSvg, iconSvgDataUrl, IconRenderUnavailableError, renderIconImage, type IconPalette } from "./icon-image";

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
