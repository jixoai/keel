// Provider logo → one raster artifact (issue #710).
//
// Choosing a builtin mark, letting the auto-match pick one, or uploading an
// image are all just shortcuts to the same final step: render a 128×128
// transparent PNG through NSH's public OffscreenCanvas, upload it via
// `uploadIconBlob`, and persist only `logo: { fileId }`.
//
//   · builtin mark -> the SVG asset scaled into the 128 box; mono marks are
//     recoloured to one neutral ink legible on both the light (#ffffff) and
//     dark (#0b0b0b) scheme (contrast >= 3:1);
//   · upload -> the image contained and centred in the same 128 box;
//   · hosts without an OffscreenCanvas (terminal, headless) refuse visibly with
//     the existing `IconRenderUnavailableError`; there is no SVG fallback.
//
// A test seam (`setProviderLogoRasterForTest`) replaces only the canvas and
// image-size primitives, so the geometry, mono ink and blob path are the real
// product code on the headless test target too.
import { Image, OffscreenCanvas, platform } from "nsh";
import type { ImageAsset, PixelSize } from "nsh";
import { IconRenderUnavailableError } from "./icon-image";
import { providerLogoEntryOf, type ProviderLogoScheme } from "./provider-logos";

export const PROVIDER_LOGO_RASTER_SIZE = 128;

/** The single neutral ink a mono mark is baked with: ~#8a8a8a. It clears
 * WCAG 3:1 on both white (#ffffff, ~3.45:1) and the dark canvas (#0b0b0b,
 * ~5.7:1), so one persisted raster stays legible in either scheme. */
export const PROVIDER_LOGO_MONO_INK = "#8a8a8a";

export interface ProviderLogoFit {
  readonly dx: number;
  readonly dy: number;
  readonly dw: number;
  readonly dh: number;
}

/** Contain + centre a natural size inside a square box. Pure geometry, tested. */
export function providerLogoContainBox(natural: PixelSize, box: number): ProviderLogoFit {
  const width = Math.max(1, Number.isFinite(natural.width) ? natural.width : 1);
  const height = Math.max(1, Number.isFinite(natural.height) ? natural.height : 1);
  const scale = Math.min(box / width, box / height);
  const dw = width * scale;
  const dh = height * scale;
  return { dx: (box - dw) / 2, dy: (box - dh) / 2, dw, dh };
}

/** What the reader chose: a bundled mark or an uploaded image. */
export type ProviderLogoSource =
  | { readonly kind: "builtin"; readonly key: string; readonly scheme?: ProviderLogoScheme }
  | { readonly kind: "upload"; readonly blob: Blob };

/** The minimal 2D-context surface this module draws through (the platform
 * context satisfies it; a test fixture records the same calls). */
export interface ProviderLogoCanvasContext {
  fillStyle: string;
  globalCompositeOperation: string;
  drawImage(image: string | ImageAsset, ...args: number[]): void;
  fillRect(x: number, y: number, width: number, height: number): void;
}

/** The minimal canvas surface this module draws through. */
export interface ProviderLogoCanvas {
  getContext(contextId: "2d"): ProviderLogoCanvasContext;
  convertToBlob(options?: { type?: string; scale?: number }): Promise<Blob>;
}

type CanvasFactory = (width: number, height: number) => ProviderLogoCanvas;
type ImageLoader = (src: string | ImageAsset) => Promise<PixelSize>;

type UrlRevoker = (url: string) => void;

export interface ProviderLogoRasterTestDeps {
  /** Replace the OffscreenCanvas constructor (records ops, returns a fixture PNG). */
  canvas?: CanvasFactory | null;
  /** Replace Image.prefetch + Image.getSize (natural size of a URL/asset). */
  image?: ImageLoader | null;
  /** Replace URL.revokeObjectURL (records when the blob URL is released). */
  revokeObjectURL?: UrlRevoker | null;
}

let testCanvasFactory: CanvasFactory | null = null;
let testImageLoader: ImageLoader | null = null;
let testUrlRevoker: UrlRevoker | null = null;

/** Harness seam, following the repo's `...ForTest` convention. Only tests (the
 * settings harness) call it; product code never sets it. `null` restores the
 * platform primitives. */
export function setProviderLogoRasterForTest(deps: ProviderLogoRasterTestDeps | null): void {
  testCanvasFactory = deps?.canvas ?? null;
  testImageLoader = deps?.image ?? null;
  testUrlRevoker = deps?.revokeObjectURL ?? null;
}

function revokeBlobUrl(url: string): void {
  if (testUrlRevoker !== null) testUrlRevoker(url);
  else URL.revokeObjectURL(url);
}

/** Whether this host can produce the raster logo upload. A terminal or a host
 * without OffscreenCanvas cannot; the editor refuses visibly. */
export function providerLogoRasterAvailable(): boolean {
  if (testCanvasFactory !== null) return true;
  return platform.idiom !== "terminal" && typeof OffscreenCanvas !== "undefined";
}

function canvasOf(width: number, height: number): ProviderLogoCanvas {
  if (testCanvasFactory !== null) return testCanvasFactory(width, height);
  return new OffscreenCanvas(width, height) as unknown as ProviderLogoCanvas;
}

async function loadImage(src: string | ImageAsset): Promise<PixelSize> {
  if (testImageLoader !== null) return testImageLoader(src);
  await Image.prefetch(src);
  return Image.getSize(src);
}

/** Render one logo source into the persisted 128×128 transparent PNG.
 * Throws `IconRenderUnavailableError` when the host cannot render pixels. */
export async function renderProviderLogoBlob(
  source: ProviderLogoSource,
  size = PROVIDER_LOGO_RASTER_SIZE,
): Promise<Blob> {
  if (!providerLogoRasterAvailable()) throw new IconRenderUnavailableError();
  let blobUrl: string | null = null;
  try {
    const canvas = canvasOf(size, size);
    const context = canvas.getContext("2d");
    if (source.kind === "builtin") {
      const entry = providerLogoEntryOf(source.key);
      if (entry === undefined) throw new Error(`unknown builtin mark: ${source.key}`);
      const asset = source.scheme === "dark" ? entry.dark : entry.light;
      // Load ahead so convertToBlob renders the asset, not an empty frame.
      await loadImage(asset);
      context.drawImage(asset, 0, 0, size, size);
      if (entry.kind === "mono") {
        // Recolour the drawn silhouette itself: source-in keeps its alpha and
        // replaces every colour with the neutral ink.
        context.globalCompositeOperation = "source-in";
        context.fillStyle = PROVIDER_LOGO_MONO_INK;
        context.fillRect(0, 0, size, size);
        context.globalCompositeOperation = "source-over";
      }
    } else {
      // The URL MUST stay alive until convertToBlob settles: the NSH web host's
      // OffscreenCanvas re-loads the blob URI while encoding pixels, so
      // revoking before the convert produces a transparent empty PNG.
      blobUrl = URL.createObjectURL(source.blob);
      const natural = await loadImage(blobUrl);
      const fit = providerLogoContainBox(natural, size);
      context.drawImage(blobUrl, fit.dx, fit.dy, fit.dw, fit.dh);
    }
    return await canvas.convertToBlob({ type: "image/png", scale: 1 });
  } catch (error) {
    if (error instanceof IconRenderUnavailableError) throw error;
    const code = (error as { code?: string } | null)?.code;
    const message = error instanceof Error ? error.message : String(error);
    if (code === "ERR_FEATURE_UNAVAILABLE_ON_PLATFORM" || /ERR_FEATURE_UNAVAILABLE_ON_PLATFORM/i.test(message)) {
      throw new IconRenderUnavailableError();
    }
    throw error;
  } finally {
    // Released on every path — success, failure or a throw from convertToBlob —
    // but only after the encode has finished.
    if (blobUrl !== null) revokeBlobUrl(blobUrl);
  }
}
