// Icon composition → stored image (change keel-icon-image-storage).
//
// A project logo / Bot text avatar is an input, not a persisted drawing recipe.
// This module renders the composed mark to a real image blob:
//
//   · PNG through NSH's public OffscreenCanvas where the host renders one
//     (web page, native macOS/Windows/Android shells);
//   · a self-contained SVG document where the host has no offscreen canvas
//     (TUI, `nsh test` headless): gradient + pattern + shape clip + text, no
//     external font, image or script.
//
// The caller uploads the returned blob; only `{fileId}` is persisted. The
// drawing helpers are pure string/number work, so a fixture can register the
// same SVG without an upload.
import { OffscreenCanvas, platform } from "nsh";
import type { CanvasRenderingContext2D } from "nsh";

/** The editor's shape vocabulary. It is a draft, never a stored document. */
export type IconShape = "rounded" | "circle" | "square";
export type IconPattern = "none" | "lines" | "dots";

/** The composition the editor holds while the reader edits. It is exactly the
 * old persisted recipe, kept only as an input to `renderIconImage`. */
export interface IconRecipe {
  text?: string;
  /** Font size in the display box's points (the old 8–48 control). */
  fontSize?: number;
  /** The display box the font size was designed for (project mark 48, Bot
   * avatar 32). The renderer scales it to the image canvas. */
  displaySize?: number;
  pattern?: IconPattern;
  gradientStart?: string;
  gradientEnd?: string;
  gradientAngle?: number;
  shape?: IconShape;
}

/** The colours an icon is baked with. The image is fixed at save time, so the
 * caller passes the current theme tokens explicitly instead of the renderer
 * reading a live theme later. */
export interface IconPalette {
  background: string;
  foreground: string;
  pattern: string;
}

export const DEFAULT_ICON_SIZE = 128;

/** A host cannot render an identity image. The UI disables the save action and
 * shows this reason instead of writing a recipe or a non-image artifact. */
export class IconRenderUnavailableError extends Error {
  readonly code = "ERR_ICON_RENDER_UNAVAILABLE";
  constructor(message = "当前宿主不支持生成图片图标；请在网页或桌面端操作。") {
    super(message);
    this.name = "IconRenderUnavailableError";
  }
}

/** Whether this host can render the PNG an identity icon uploads. TUI and a
 * runtime without OffscreenCanvas cannot; the editor keeps the text input but
 * disables saving there. */
let saveAvailableOverride: boolean | null = null;
/** Harness seam: a screen test that injects a renderer also declares the host
 * capable. Product code never sets this. */
export function setIconSaveAvailableForTest(value: boolean | null): void {
  saveAvailableOverride = value;
}
export function iconImageSaveAvailable(): boolean {
  if (saveAvailableOverride !== null) return saveAvailableOverride;
  return platform.idiom !== "terminal" && typeof OffscreenCanvas !== "undefined";
}

const EMOJI_FONT = `"system-ui", "-apple-system", "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Color Emoji", "Apple Color Emoji", "Segoe UI Emoji", sans-serif`;

const clampFont = (value: number | undefined, fallback: number): number =>
  typeof value === "number" && Number.isFinite(value) ? Math.min(96, Math.max(6, value)) : fallback;

const normalizedAngle = (value: number | undefined): number =>
  typeof value === "number" && Number.isFinite(value) ? ((value % 360) + 360) % 360 : 135;

const glyphOf = (recipe: IconRecipe): string => (recipe.text ?? "").trim() || "?";

/** The direction a CSS `linear-gradient(<angle>deg, …)` travels: 0° points up,
 * 90° right. Returned in a y-down coordinate system. */
function gradientDirection(angle: number): { dx: number; dy: number } {
  const radians = (normalizedAngle(angle) * Math.PI) / 180;
  return { dx: Math.sin(radians), dy: -Math.cos(radians) };
}

function gradientStops(recipe: IconRecipe): { start: string; end: string } | null {
  const start = (recipe.gradientStart ?? "").trim();
  const end = (recipe.gradientEnd ?? "").trim();
  return start && end ? { start, end } : null;
}

function fontPx(recipe: IconRecipe, size: number): number {
  const display = recipe.displaySize && recipe.displaySize > 0 ? recipe.displaySize : 48;
  return clampFont(recipe.fontSize, display * 0.32) * (size / display);
}

function fontString(px: number): string {
  return `600 ${Math.round(px * 100) / 100}px ${EMOJI_FONT}`;
}

/** Shape clip in canvas/SVG coordinates. The rendered image owns its own shape,
 * so consumers display a plain image (transparent outside a circle/radius). */
function shapePath(context: CanvasRenderingContext2D, recipe: IconRecipe, size: number): void {
  const shape = recipe.shape ?? "rounded";
  context.beginPath();
  if (shape === "circle") context.arc(size / 2, size / 2, size / 2, 0, Math.PI * 2);
  else if (shape === "rounded") context.roundRect(0, 0, size, size, size * 0.22);
  else context.rect(0, 0, size, size);
}

function drawPattern(context: CanvasRenderingContext2D, recipe: IconRecipe, palette: IconPalette, size: number): void {
  const pattern = recipe.pattern ?? "none";
  if (pattern === "none") return;
  context.save();
  context.fillStyle = palette.pattern;
  context.strokeStyle = palette.pattern;
  context.globalAlpha = 0.32;
  if (pattern === "dots") {
    const step = Math.max(6, size / 16);
    for (let y = step / 2; y < size; y += step) {
      for (let x = step / 2; x < size; x += step) {
        context.beginPath();
        context.arc(x, y, Math.max(0.8, size / 96), 0, Math.PI * 2);
        context.fill();
      }
    }
  } else {
    const step = Math.max(7, size / 14);
    context.lineWidth = Math.max(1, size / 96);
    for (let offset = -size; offset < size * 2; offset += step) {
      context.beginPath();
      context.moveTo(offset, 0);
      context.lineTo(offset + size, size);
      context.stroke();
    }
  }
  context.restore();
}

/** Draw the composed mark onto one offscreen canvas and encode it. Throws the
 * platform's error when a different failure (quota, size) occurs; the caller
 * may decide it is fatal. */
async function renderPng(recipe: IconRecipe, palette: IconPalette, size: number): Promise<Blob> {
  const canvas = new OffscreenCanvas(size, size);
  const context = canvas.getContext("2d");
  context.save();
  shapePath(context, recipe, size);
  context.clip();

  context.fillStyle = palette.background;
  context.fillRect(0, 0, size, size);
  const stops = gradientStops(recipe);
  if (stops) {
    const { dx, dy } = gradientDirection(recipe.gradientAngle ?? 135);
    const reach = Math.abs(size * dx) + Math.abs(size * dy);
    const cx = size / 2;
    const cy = size / 2;
    const gradient = context.createLinearGradient(
      cx - (dx * reach) / 2, cy - (dy * reach) / 2,
      cx + (dx * reach) / 2, cy + (dy * reach) / 2,
    );
    gradient.addColorStop(0, stops.start);
    gradient.addColorStop(1, stops.end);
    context.fillStyle = gradient;
    context.fillRect(0, 0, size, size);
  }
  drawPattern(context, recipe, palette, size);

  const text = glyphOf(recipe);
  let px = fontPx(recipe, size);
  context.textAlign = "center";
  context.textBaseline = "middle";
  context.font = fontString(px);
  const width = context.measureText(text).width;
  const budget = size * 0.82;
  if (width > budget && width > 0) {
    px *= budget / width;
    context.font = fontString(px);
  }
  context.fillStyle = palette.foreground;
  context.fillText(text, size / 2, size / 2 + px * 0.03);
  context.restore();
  return canvas.convertToBlob({ type: "image/png", scale: 1 });
}

// ---- SVG fallback ---------------------------------------------------------

function escapeXml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

function svgShape(recipe: IconRecipe, size: number): { element: string; defs: string } {
  const shape = recipe.shape ?? "rounded";
  if (shape === "circle") {
    return {
      element: `<circle cx="${size / 2}" cy="${size / 2}" r="${size / 2}"/>`,
      defs: `<clipPath id="clip"><circle cx="${size / 2}" cy="${size / 2}" r="${size / 2}"/></clipPath>`,
    };
  }
  if (shape === "rounded") {
    return {
      element: `<rect width="${size}" height="${size}" rx="${size * 0.22}" ry="${size * 0.22}"/>`,
      defs: `<clipPath id="clip"><rect width="${size}" height="${size}" rx="${size * 0.22}" ry="${size * 0.22}"/></clipPath>`,
    };
  }
  return {
    element: `<rect width="${size}" height="${size}"/>`,
    defs: `<clipPath id="clip"><rect width="${size}" height="${size}"/></clipPath>`,
  };
}

/** A complete, self-contained SVG document. It is fixture/offline art only: it
 * never enters the identity-image write path, whose server-side allowlist
 * accepts raster types only (an SVG served on the app origin can carry script).
 * Deterministic for a recipe/palette pair, which is what makes fixtures cheap. */
export function iconSvg(recipe: IconRecipe, palette: IconPalette, size = DEFAULT_ICON_SIZE): string {
  const text = glyphOf(recipe);
  const stops = gradientStops(recipe);
  const shape = svgShape(recipe, size);
  const defs: string[] = [shape.defs];
  let background = `<rect width="${size}" height="${size}" fill="${escapeXml(palette.background)}"/>`;
  if (stops) {
    const { dx, dy } = gradientDirection(recipe.gradientAngle ?? 135);
    defs.push(
      `<linearGradient id="gradient" x1="${0.5 - dx / 2}" y1="${0.5 - dy / 2}" x2="${0.5 + dx / 2}" y2="${0.5 + dy / 2}">` +
        `<stop offset="0" stop-color="${escapeXml(stops.start)}"/>` +
        `<stop offset="1" stop-color="${escapeXml(stops.end)}"/>` +
      `</linearGradient>`,
    );
    background = `<rect width="${size}" height="${size}" fill="url(#gradient)"/>`;
  }
  let pattern = "";
  const patternColor = escapeXml(palette.pattern);
  if (recipe.pattern === "dots") {
    const step = Math.max(6, size / 16);
    defs.push(
      `<pattern id="pattern" width="${step}" height="${step}" patternUnits="userSpaceOnUse">` +
        `<circle cx="${step / 2}" cy="${step / 2}" r="${Math.max(0.8, size / 96)}" fill="${patternColor}" fill-opacity="0.32"/>` +
      `</pattern>`,
    );
    pattern = `<rect width="${size}" height="${size}" fill="url(#pattern)"/>`;
  } else if (recipe.pattern === "lines") {
    const step = Math.max(7, size / 14);
    defs.push(
      `<pattern id="pattern" width="${step}" height="${step}" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">` +
        `<line x1="0" y1="0" x2="0" y2="${step}" stroke="${patternColor}" stroke-opacity="0.32" stroke-width="${Math.max(1, size / 96)}"/>` +
      `</pattern>`,
    );
    pattern = `<rect width="${size}" height="${size}" fill="url(#pattern)"/>`;
  }
  const px = Math.round(fontPx(recipe, size) * 100) / 100;
  const textElement =
    `<text x="${size / 2}" y="${size / 2}" text-anchor="middle" dominant-baseline="central" ` +
    `font-family="${escapeXml(EMOJI_FONT)}" font-size="${px}" font-weight="600" ` +
    `fill="${escapeXml(palette.foreground)}">${escapeXml(text)}</text>`;
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">` +
      `<defs>${defs.join("")}</defs>` +
      `<g clip-path="url(#clip)">${background}${pattern}${textElement}</g>` +
    `</svg>`
  );
}

/** Render the composed mark to the PNG the identity-image write path uploads.
 * A host without an offscreen canvas gets `IconRenderUnavailableError`; there
 * is no SVG fallback here (SVG is fixture/offline art only). */
export async function renderIconImage(
  recipe: IconRecipe,
  palette: IconPalette,
  size = DEFAULT_ICON_SIZE,
): Promise<Blob> {
  if (!iconImageSaveAvailable()) throw new IconRenderUnavailableError();
  try {
    return await renderPng(recipe, palette, size);
  } catch (error) {
    const code = (error as { code?: string } | null)?.code;
    const message = error instanceof Error ? error.message : String(error);
    if (code === "ERR_FEATURE_UNAVAILABLE_ON_PLATFORM" || /ERR_FEATURE_UNAVAILABLE_ON_PLATFORM/i.test(message)) {
      throw new IconRenderUnavailableError();
    }
    throw error;
  }
}

/** A data URL for the fixture SVG. Test fixtures only; never uploaded as an
 * identity image. */
export function iconSvgDataUrl(recipe: IconRecipe, palette: IconPalette, size = DEFAULT_ICON_SIZE): string {
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(iconSvg(recipe, palette, size))}`;
}
