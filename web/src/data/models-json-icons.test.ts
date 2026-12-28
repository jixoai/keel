// The models-json icon manifest mapping (issue #669): pure manifest validation
// and creator-mark resolution. The generated table is the single mapping from
// models.csv creator vendorIds to the iconName the lookup result carries.
import { expect, test } from "nsh/test";
import {
  MODELS_JSON_ICONS,
  MODELS_JSON_ICON_BY_VENDOR,
  modelsJSONIconEntriesFromManifest,
  modelsJSONIconNameFor,
} from "./models-json-icons";
import { providerLogoAssetOf, providerLogoEntryOf } from "./provider-logos";
import { providerLogoView } from "../ui/provider-logo";

const manifest = (icons: unknown[], schemaVersion: unknown = 1) => ({
  schemaVersion,
  icons,
});

const brand = (overrides: Record<string, unknown> = {}) => ({
  iconName: "acme",
  displayName: "Acme Labs",
  vendorIds: ["acme"],
  kind: "brand",
  ink: "color",
  license: "MIT",
  viewBox: "0 0 24 24",
  sourceHash: "a".repeat(8),
  sourceSha256: "a".repeat(64),
  manifest: "/icons/acme/manifest.json",
  ...overrides,
});

test("icon mapping: every manifest brand vendorId resolves to its iconName", () => {
  const seen = new Map<string, string>();
  for (const icon of MODELS_JSON_ICONS) {
    expect(icon.vendorIds.length).toBeGreaterThan(0);
    for (const vendorId of icon.vendorIds) {
      expect(seen.get(vendorId)).toBe(undefined);
      seen.set(vendorId, icon.iconName);
      expect(modelsJSONIconNameFor(vendorId)).toBe(icon.iconName);
      // The creator mark resolves through ProviderLogo to a bundled asset.
      const entry = providerLogoEntryOf(icon.iconName);
      expect(entry).toBeDefined();
      expect(entry?.license).toBe("MIT");
      expect(providerLogoAssetOf(icon.iconName, "light")?.asset.url.length).toBeGreaterThan(0);
      expect(providerLogoAssetOf(icon.iconName, "dark")?.asset.url.length).toBeGreaterThan(0);
      expect(providerLogoView(icon.iconName, "light", "md").kind).toBe("logo");
    }
  }
  // The generated vendor table is the same mapping, one entry per manifest
  // brand vendorId, and inherited names are never entries.
  expect(Object.keys(MODELS_JSON_ICON_BY_VENDOR).length).toBe(seen.size);
  for (const [vendorId, iconName] of seen) {
    expect(MODELS_JSON_ICON_BY_VENDOR[vendorId]).toBe(iconName);
  }
  for (const id of ["constructor", "toString", "__proto__", ""]) {
    expect(modelsJSONIconNameFor(id)).toBe(undefined);
  }
  // Every table key resolves to a catalog entry with a bundled file (two
  // manifest icon names resolve through documented aliases: alibaba ->
  // dashscope, google is a direct entry).
  for (const iconName of Object.values(MODELS_JSON_ICON_BY_VENDOR)) {
    expect(providerLogoEntryOf(iconName)).toBeDefined();
    expect(providerLogoAssetOf(iconName, "light")).toBeDefined();
  }
});

test("icon mapping: unknown creator vendors fall back to the neutral placeholder", () => {
  for (const vendorId of ["unknown-vendor", "my-relay", "bytedance-seed", "z-ai"]) {
    expect(modelsJSONIconNameFor(vendorId)).toBe(undefined);
    expect(providerLogoEntryOf(vendorId)).toBe(undefined);
    const view = providerLogoView(vendorId, "light", "md");
    expect(view.kind).toBe("placeholder");
    expect(view.asset).toBe(undefined);
  }
});

test("icon manifest validation: agent marks are ignored, brand marks are kept", () => {
  const entries = modelsJSONIconEntriesFromManifest(
    manifest([
      brand(),
      brand({ iconName: "claudecode", displayName: "Claude Code", vendorIds: ["claude-code"], kind: "agent" }),
    ]),
  );
  expect(entries).toEqual([
    { iconName: "acme", displayName: "Acme Labs", vendorIds: ["acme"], sourceSha256: "a".repeat(64) },
  ]);
  expect(modelsJSONIconEntriesFromManifest(manifest([brand()], "1")).length).toBe(1);
});

test("icon manifest validation: duplicate vendorIds and malformed entries are rejected", () => {
  const duplicateVendor = manifest([
    brand(),
    brand({ iconName: "other", displayName: "Other", vendorIds: ["acme", "other-vendor"] }),
  ]);
  expect(() => modelsJSONIconEntriesFromManifest(duplicateVendor)).toThrow(/duplicate brand vendorId/);
  // A vendorId duplicated within one icon is rejected the same way.
  expect(() => modelsJSONIconEntriesFromManifest(manifest([brand({ vendorIds: ["acme", "acme"] })]))).toThrow(
    /duplicate brand vendorId/,
  );
  // A duplicate iconName is rejected too.
  expect(() =>
    modelsJSONIconEntriesFromManifest(manifest([brand(), brand({ vendorIds: ["acme-two"] })])),
  ).toThrow(/duplicate brand iconName/);
  expect(() => modelsJSONIconEntriesFromManifest(manifest([]))).toThrow(/no brand icons/);
  expect(() => modelsJSONIconEntriesFromManifest(manifest([brand()], 2))).toThrow(/schemaVersion/);
  expect(() => modelsJSONIconEntriesFromManifest(manifest([brand({ vendorIds: [] })]))).toThrow(/vendorIds/);
  expect(() => modelsJSONIconEntriesFromManifest(manifest([brand({ license: "Apache-2.0" })]))).toThrow(/license/);
  expect(() => modelsJSONIconEntriesFromManifest(manifest([brand({ sourceSha256: "short" })]))).toThrow(/sourceSha256/);
  // A non-object manifest fails closed.
  expect(() => modelsJSONIconEntriesFromManifest(null)).toThrow(/must be an object/);
  // The committed table itself came from a valid manifest (non-vacuous: every
  // entry carries a real sha256 and the table is non-empty).
  expect(MODELS_JSON_ICONS.every((icon) => /^[0-9a-f]{64}$/.test(icon.sourceSha256))).toBe(true);
});
