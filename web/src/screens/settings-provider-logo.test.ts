// The provider custom-logo document shape (#145/#161): one parser, one writer,
// one picker refusal vocabulary. The editor, the provider list and the tests
// read these functions, so a stored `logo.fileId` cannot mean one thing on the
// card and another in the dialog.
import { expect, test } from "nsh/test";
import {
  PROVIDER_LOGO_MAX_BYTES,
  PROVIDER_LOGO_TYPES,
  parseProviderLogo,
  providerLogoFileIdOf,
  providerLogoPickError,
  withProviderLogo,
} from "../data/provider-logo";

test("provider logo: the document carries only a fileId", () => {
  const provider = { id: "acme", logo: { fileId: " file-1 " } };
  expect(parseProviderLogo({ fileId: "file-1" })).toEqual({ fileId: "file-1" });
  expect(providerLogoFileIdOf(provider)).toBe("file-1");
  // A malformed or foreign shape is "no custom logo", never a throw.
  expect(providerLogoFileIdOf({ id: "acme", logo: { text: "A" } })).toBe("");
  expect(providerLogoFileIdOf({ id: "acme", logo: { fileId: 7 } })).toBe("");
  expect(providerLogoFileIdOf({ id: "acme" })).toBe("");
  expect(parseProviderLogo(null)).toBe(null);
});

test("provider logo: writing a fileId replaces it; an empty id removes the key", () => {
  const provider = { id: "acme", name: "Acme", logo: { fileId: "old" } };
  const next = withProviderLogo(provider, " file-2 ");
  expect(next.logo).toEqual({ fileId: "file-2" });
  // The original is untouched: the editor's draft is a copy.
  expect(provider.logo).toEqual({ fileId: "old" });
  const cleared = withProviderLogo(provider, "");
  expect(Object.hasOwn(cleared, "logo")).toBe(false);
  expect(cleared.name).toBe("Acme");
});

test("provider logo: only the raster identity-image types and 2 MB are accepted", () => {
  expect(PROVIDER_LOGO_MAX_BYTES).toBe(2 * 1024 * 1024);
  expect([...PROVIDER_LOGO_TYPES].sort()).toEqual([
    "image/gif",
    "image/jpeg",
    "image/png",
    "image/webp",
  ]);
  const file = (overrides: Partial<Parameters<typeof providerLogoPickError>[0]> = {}) => ({
    name: "mark.png",
    type: "image/png",
    size: 1024,
    status: "read" as const,
    file: {},
    ...overrides,
  });
  expect(providerLogoPickError(file())).toBe(null);
  expect(providerLogoPickError(file({ size: PROVIDER_LOGO_MAX_BYTES + 1 }))).toBe("tooLarge");
  expect(providerLogoPickError(file({ status: "tooLarge" }))).toBe("tooLarge");
  expect(providerLogoPickError(file({ type: "image/svg+xml" }))).toBe("invalidType");
  expect(providerLogoPickError(file({ file: null }))).toBe("unreadable");
});
