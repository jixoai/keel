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
import { MODELS_JSON_ICONS } from "./models-json-icons";
import { providerLogoBox, providerLogoTerminalView, providerLogoView } from "../ui/provider-logo";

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
  // Every catalog entry is either a bundled preset or a models-json creator
  // mark (the manifest's brand icon names are the authority for the latter).
  const creatorMarks = new Set(MODELS_JSON_ICONS.map((icon) => icon.iconName));
  for (const id of Object.keys(PROVIDER_LOGOS)) {
    expect(presetIds.has(id) || creatorMarks.has(id)).toBe(true);
  }
});

test("logo mapping: every models-json manifest creator mark resolves to a bundled mark", () => {
  expect(MODELS_JSON_ICONS.length).toBe(16);
  for (const icon of MODELS_JSON_ICONS) {
    const entry = providerLogoEntryOf(icon.iconName);
    expect(entry).toBeDefined();
    expect(entry?.license).toBe("MIT");
    expect(entry?.name.length).toBeGreaterThan(0);
    expect(entry?.light.url.length).toBeGreaterThan(0);
    expect(entry?.dark.url.length).toBeGreaterThan(0);
    // Provenance is either the original LobeHub pin or the models-json icon
    // registry carrying the manifest source hash.
    expect(
      entry?.source.includes("@lobehub/icons-static-svg@1.107.0/icons/") === true ||
        entry?.source.includes(`models.jixoai.com/icons/${icon.iconName}/vector.svg`) === true,
    ).toBe(true);
  }
  // A provider id no manifest creator claims — or a CSV spelling the manifest
  // does not list — keeps the neutral placeholder rather than borrowing.
  for (const id of ["bytedance-seed", "byteplus", "qwen", "z-ai", "bailing", "unknown-creator"]) {
    expect(providerLogoEntryOf(id)).toBe(undefined);
    expect(providerLogoView(id, "light", "md").kind).toBe("placeholder");
  }
  // CSV spelling variants fold to the creator mark only where documented;
  // x-ai is the xAI spelling in models.csv.
  expect(providerLogoKeyOf("x-ai")).toBe("xai");
  expect(providerLogoKeyOf("mistralai")).toBe("mistral");
  expect(providerLogoKeyOf("stepfun-ai")).toBe("stepfun");
  expect(providerLogoKeyOf("moonshotai")).toBe("moonshot");
  expect(providerLogoKeyOf("tencent-tokenhub")).toBe("tencent");
  expect(providerLogoKeyOf("alibaba-cn")).toBe("dashscope");
});

test("logo mapping: inherited Object.prototype names are unknown ids, not catalog entries", () => {
  // `constructor` is a legal provider id (PROVIDER_ID_PATTERN) and every name
  // here is an own-looking property read: a plain `map[id]` would return the
  // prototype member and the component would dereference its undefined inks.
  for (const id of ["constructor", "toString", "hasOwnProperty", "valueOf", "__proto__"]) {
    expect(providerLogoKeyOf(id)).toBe(undefined);
    expect(providerLogoEntryOf(id)).toBe(undefined);
    expect(providerLogoAssetOf(id, "light")).toBe(undefined);
    expect(providerLogoAssetOf(id, "dark")).toBe(undefined);
    const view = providerLogoView(id, "light", "md");
    expect(view.kind).toBe("placeholder");
    expect(view.name).toBe("");
    expect(view.asset).toBe(undefined);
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

test("terminal branch: a surface's previous lucide mark is the fallback; without one, nothing", () => {
  // The two settings surfaces pass their old marks; a surface that never drew
  // one (the new provider-card leading slot) draws nothing rather than a glyph.
  expect(providerLogoTerminalView(undefined)).toEqual({ kind: "none" });
  const fallback = { name: "brain" as const, size: 16, tint: "#ffffff" };
  expect(providerLogoTerminalView(fallback)).toEqual({ kind: "fallback", fallback });
  expect(providerLogoTerminalView({ name: "spark", tint: "#ffffff" }).kind).toBe("fallback");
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
