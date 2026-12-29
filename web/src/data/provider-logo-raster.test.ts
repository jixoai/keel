// Provider logo rasterization geometry + mono ink contrast (issue #710): the
// 128×128 transparent PNG pipeline shared by builtin marks and uploads.
import { expect, test } from "nsh/test";
import {
  PROVIDER_LOGO_MONO_INK,
  PROVIDER_LOGO_RASTER_SIZE,
  providerLogoContainBox,
  renderProviderLogoBlob,
  setProviderLogoRasterForTest,
} from "./provider-logo-raster";

test("logo raster: the persisted box is 128×128", () => {
  expect(PROVIDER_LOGO_RASTER_SIZE).toBe(128);
});

test("logo raster: contain + centre fits wide, tall and square sources", () => {
  // 1024×512: scale 1/8 -> 128×64, centred vertically (dy 32).
  expect(providerLogoContainBox({ width: 1024, height: 512 }, 128)).toEqual({
    dx: 0, dy: 32, dw: 128, dh: 64,
  });
  // 512×1024: scale 1/8 -> 64×128, centred horizontally.
  expect(providerLogoContainBox({ width: 512, height: 1024 }, 128)).toEqual({
    dx: 32, dy: 0, dw: 64, dh: 128,
  });
  // A 24px builtin asset scales up 128/24 into the whole box.
  expect(providerLogoContainBox({ width: 24, height: 24 }, 128)).toEqual({
    dx: 0, dy: 0, dw: 128, dh: 128,
  });
  // Odd sizes stay centred, inside the box and never zero.
  const fit = providerLogoContainBox({ width: 300, height: 201 }, 128);
  expect(fit.dx).toBeGreaterThanOrEqual(0);
  expect(fit.dy).toBeGreaterThanOrEqual(0);
  expect(fit.dx + fit.dw).toBeLessThanOrEqual(128.0001);
  expect(fit.dy + fit.dh).toBeLessThanOrEqual(128.0001);
  expect(fit.dw).toBeCloseTo(128, 5);
  expect(fit.dx).toBeCloseTo(0, 5);
  // Degenerate sizes never divide by zero or produce an empty box.
  expect(providerLogoContainBox({ width: 0, height: 0 }, 128)).toEqual({
    dx: 0, dy: 0, dw: 128, dh: 128,
  });
});

// Independent WCAG maths (not the production helper) so a regression in the
// chosen ink cannot hide behind shared code.
function contrastRatio(hex: string, other: string): number {
  const parse = (value: string) => {
    const n = Number.parseInt(value.replace("#", ""), 16);
    return { r: (n >> 16) & 0xff, g: (n >> 8) & 0xff, b: n & 0xff };
  };
  const luminance = (c: { r: number; g: number; b: number }) => {
    const lin = (v: number) => {
      const u = v / 255;
      return u <= 0.03928 ? u / 12.92 : ((u + 0.055) / 1.055) ** 2.4;
    };
    return 0.2126 * lin(c.r) + 0.7152 * lin(c.g) + 0.0722 * lin(c.b);
  };
  const a = luminance(parse(hex));
  const b = luminance(parse(other));
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
}

test("logo raster: the mono ink clears 3:1 on both the light and dark surfaces", () => {
  expect(contrastRatio(PROVIDER_LOGO_MONO_INK, "#ffffff")).toBeGreaterThanOrEqual(3);
  expect(contrastRatio(PROVIDER_LOGO_MONO_INK, "#0b0b0b")).toBeGreaterThanOrEqual(3);
});

// Issue #710 review P1-1: the upload blob URL must stay alive until
// `convertToBlob` settles. The NSH web host's OffscreenCanvas re-loads the
// blob URI while encoding; revoking it in the drawImage finally (the old
// shape) makes convert read a revoked URL and yields an empty transparent PNG.
test("logo raster: upload blob URL stays alive through convertToBlob, then revokes", async () => {
  const revoked: string[] = [];
  const seen: { url: string; revokedDuringImageLoad: boolean } = { url: "", revokedDuringImageLoad: false };
  let revokedBeforeConvert = false;
  let revokedAtConvert: boolean | null = null;
  setProviderLogoRasterForTest({
    canvas: () => ({
      getContext: () => ({
        fillStyle: "",
        globalCompositeOperation: "source-over",
        drawImage: (image: string | object) => {
          if (typeof image === "string") seen.url = image;
        },
        fillRect: () => {},
      }),
      convertToBlob: async () => {
        // This is the moment the real host re-loads the URI. If the URL was
        // already revoked, the encode would draw nothing.
        revokedAtConvert = revoked.includes(seen.url);
        return new Blob([Uint8Array.from([0x89, 0x50, 0x4e, 0x47])], { type: "image/png" });
      },
    }),
    image: async (src) => {
      if (typeof src === "string") {
        seen.url = src;
        // Loading inside the image seam must also see a live URL.
        seen.revokedDuringImageLoad = revoked.includes(src);
      }
      return { width: 32, height: 16 };
    },
    revokeObjectURL: (url) => {
      if (seen.url === "") revokedBeforeConvert = true;
      revoked.push(url);
    },
  });
  try {
    const blob = new Blob([Uint8Array.from([1, 2, 3, 4])], { type: "image/png" });
    const png = await renderProviderLogoBlob({ kind: "upload", blob });
    expect(png.type).toBe("image/png");
    expect(seen.url.startsWith("blob:")).toBe(true);
    expect(seen.revokedDuringImageLoad).toBe(false);
    // The convert happened while the URL was still live, and only then revoked.
    expect(revokedAtConvert).toBe(false);
    expect(revokedBeforeConvert).toBe(false);
    expect(revoked).toEqual([seen.url]);
  } finally {
    setProviderLogoRasterForTest(null);
  }
});

test("logo raster: a failing convertToBlob still releases the upload blob URL", async () => {
  const revoked: string[] = [];
  setProviderLogoRasterForTest({
    canvas: () => ({
      getContext: () => ({
        fillStyle: "",
        globalCompositeOperation: "source-over",
        drawImage: () => {},
        fillRect: () => {},
      }),
      convertToBlob: async () => {
        throw new Error("encode failed");
      },
    }),
    image: async () => ({ width: 8, height: 8 }),
    revokeObjectURL: (url) => revoked.push(url),
  });
  try {
    const blob = new Blob([Uint8Array.from([1])], { type: "image/png" });
    await expect(renderProviderLogoBlob({ kind: "upload", blob })).rejects.toThrow(/encode failed/);
    expect(revoked.length).toBe(1);
    expect(revoked[0].startsWith("blob:")).toBe(true);
  } finally {
    setProviderLogoRasterForTest(null);
  }
});
