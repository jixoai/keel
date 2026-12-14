// The icon renderer (change keel-icon-image-storage): a composed recipe becomes
// a real image blob. In the headless test engine NSH renders no offscreen
// canvas, so the documented fallback is a self-contained SVG document.
import { expect, test } from "nsh/test";
import { iconSvg, iconSvgDataUrl, renderIconImage, type IconPalette } from "./icon-image";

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

test("renderIconImage: returns an image blob; the canvas-less host degrades to SVG", async () => {
  const blob = await renderIconImage({ text: "售", shape: "square" }, palette);
  expect(blob.type === "image/png" || blob.type === "image/svg+xml").toBe(true);
  expect(blob.size > 0).toBe(true);
  if (blob.type === "image/svg+xml") {
    const text = await blob.text();
    expect(text.includes("<svg")).toBe(true);
    expect(text.includes(">售<")).toBe(true);
  }
});
