// Provider logo rasterization geometry + mono ink contrast (issue #710): the
// 128×128 transparent PNG pipeline shared by builtin marks and uploads.
import { expect, test } from "nsh/test";
import {
  PROVIDER_LOGO_MONO_INK,
  PROVIDER_LOGO_RASTER_SIZE,
  providerLogoContainBox,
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
