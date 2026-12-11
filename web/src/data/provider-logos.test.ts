// Provider logos: the one mapping every surface reads, and the one placeholder
// an unknown provider gets. These tests are pure decisions, so they run on the
// TUI target and name exactly what a screen can rely on.
import { expect, test } from "nsh/test";
import {
  PROVIDER_LOGOS,
  PROVIDER_LOGOS_UNBRANDED,
  PROVIDER_LOGO_ALIASES,
  providerLogoAssetOf,
  providerLogoEntryOf,
  providerLogoKeyOf,
} from "./provider-logos";
import { PROVIDER_PRESETS } from "./provider-presets";
import { providerLogoBox, providerLogoView } from "../ui/provider-logo";

test("logo mapping: every bundled provider preset is branded or explicitly unbranded", () => {
  const presetIds = new Set(PROVIDER_PRESETS.map((preset) => preset.id));
  for (const preset of PROVIDER_PRESETS) {
    const entry = providerLogoEntryOf(preset.id);
    if (PROVIDER_LOGOS_UNBRANDED.includes(preset.id)) {
      // A relay with no public mark keeps the one neutral placeholder; it must
      // not borrow another vendor's brand.
      expect(entry).toBe(undefined);
      continue;
    }
    expect(entry).toBeDefined();
    expect(entry?.name.length).toBeGreaterThan(0);
    expect(entry?.light.url.length).toBeGreaterThan(0);
    expect(entry?.license).toBe("MIT");
    expect(entry?.source).toContain("@lobehub/icons-static-svg@1.107.0/icons/");
  }
  for (const id of PROVIDER_LOGOS_UNBRANDED) {
    expect(presetIds.has(id)).toBe(true);
  }
  for (const id of Object.keys(PROVIDER_LOGOS)) {
    expect(presetIds.has(id)).toBe(true);
  }
});

test("logo mapping: aliases resolve to a catalog entry, never shadow a real id", () => {
  for (const [alias, key] of Object.entries(PROVIDER_LOGO_ALIASES)) {
    expect(PROVIDER_LOGOS[key]).toBeDefined();
    expect(PROVIDER_LOGOS[alias]).toBe(undefined);
    expect(providerLogoKeyOf(alias)).toBe(key);
    expect(providerLogoAssetOf(alias, "light")?.asset.url).toBe(providerLogoAssetOf(key, "light")?.asset.url);
  }
  // Case is not identity: the document may keep an upper-case id.
  expect(providerLogoKeyOf(" OpenAI ")).toBe("openai");
});

test("logo mapping: an unknown id is the neutral placeholder, never a wrong brand", () => {
  for (const id of ["s2api", "a6api", "magpie", "openai-compatible", "my-gateway", "", null, undefined]) {
    expect(providerLogoKeyOf(id as string | undefined)).toBe(undefined);
    const view = providerLogoView(id as string | undefined, "light", "md");
    expect(view.kind).toBe("placeholder");
    expect(view.asset).toBe(undefined);
    expect(view.name).toBe("");
  }
  // The fixture transport's real providers are relays — no borrowed OpenAI mark.
  expect(providerLogoEntryOf("s2api")).toBe(undefined);
  // A protocol name is not a vendor name.
  expect(providerLogoEntryOf("openai-compatible")).toBe(undefined);
});

test("logo mapping: mono entries carry one ink per scheme; brand marks keep their colours", () => {
  for (const [id, entry] of Object.entries(PROVIDER_LOGOS)) {
    expect(entry.light.url.length).toBeGreaterThan(0);
    expect(entry.dark.url.length).toBeGreaterThan(0);
    if (entry.kind === "mono") {
      expect(entry.light.url).not.toBe(entry.dark.url);
    } else {
      expect(entry.dark.url).toBe(entry.light.url);
    }
  }
  expect(providerLogoAssetOf("openai", "light")?.asset.url).not.toBe(providerLogoAssetOf("openai", "dark")?.asset.url);
  expect(providerLogoAssetOf("deepseek", "light")?.asset.url).toBe(providerLogoAssetOf("deepseek", "dark")?.asset.url);
});

test("logo fallback: a failed asset renders the placeholder in the same box (no layout shift)", () => {
  for (const id of Object.keys(PROVIDER_LOGOS)) {
    for (const scheme of ["light", "dark"] as const) {
      for (const size of ["sm", "md", "lg"] as const) {
        const normal = providerLogoView(id, scheme, size);
        expect(normal.kind).toBe("logo");
        const broken = providerLogoView(id, scheme, size, () => true);
        expect(broken.kind).toBe("placeholder");
        expect(broken.box).toBe(normal.box);
        expect(broken.box).toBe(providerLogoBox(size));
        expect(broken.name).toBe(providerLogoEntryOf(id)?.name);
        expect(broken.asset).toBe(undefined);
      }
    }
  }
  // The three roles are distinct squares and never zero.
  expect(providerLogoBox("sm")).toBeLessThan(providerLogoBox("md"));
  expect(providerLogoBox("md")).toBeLessThan(providerLogoBox("lg"));
  expect(providerLogoBox("sm")).toBeGreaterThan(0);
});
