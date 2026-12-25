// A provider's custom logo reference (#144/#145/#161 follow-up).
//
// The persisted fact is a `fileId`: the provider document carries
// `logo: { fileId }` and the bytes live in the platform blob store (the same
// `uploadIconBlob` + `StoredIcon` pipeline the project logo and Bot avatar
// use). This module owns the document shape, so the editor, the list and the
// tests agree on one parser and one writer; it never touches the network or a
// store.
//
// The builtin vendor mark is the default: an absent or malformed `logo` is
// "no custom logo", never an error, so an unknown relay keeps its neutral
// placeholder (docs/PROVIDER-LOGOS.md).

/** One raster image upload; the only persisted shape. */
export interface ProviderLogoRef {
  fileId: string;
}

/** The largest image the picker reads (the composer's image bound). */
export const PROVIDER_LOGO_MAX_BYTES = 2 * 1024 * 1024;

/** The raster types the identity-image pipeline accepts; SVG is refused
 * (script-bearing and explicitly not an identity image on the server). */
export const PROVIDER_LOGO_TYPES: ReadonlySet<string> = new Set([
  "image/png",
  "image/jpeg",
  "image/webp",
  "image/gif",
]);

const asRecord = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};

/** Parse a provider entry's `logo`; a malformed shape means "no custom logo". */
export function parseProviderLogo(value: unknown): ProviderLogoRef | null {
  const logo = asRecord(value);
  const fileId = typeof logo.fileId === "string" ? logo.fileId.trim() : "";
  return fileId ? { fileId } : null;
}

/** The custom logo's file id for a provider entry, or "" when it has none. */
export function providerLogoFileIdOf(provider: unknown): string {
  return parseProviderLogo(asRecord(provider).logo)?.fileId ?? "";
}

/** Write the reference onto a provider entry (returns a copy). An empty
 * `fileId` deletes the key: the builtin vendor mark applies again. */
export function withProviderLogo<T extends Record<string, unknown>>(
  provider: T,
  fileId: string | null | undefined,
): T {
  const next = { ...provider } as Record<string, unknown>;
  const trimmed = (fileId ?? "").trim();
  if (trimmed) next.logo = { fileId: trimmed };
  else delete next.logo;
  return next as T;
}

/** Why a picked file cannot be a provider logo, or null when it can. Pure, so
 * the picker's failure messages are testable without a native dialog. */
export function providerLogoPickError(file: {
  name: string;
  type: string;
  size: number;
  status: "read" | "tooLarge";
  file: unknown;
}): "tooLarge" | "invalidType" | "unreadable" | null {
  if (file.status === "tooLarge" || file.size > PROVIDER_LOGO_MAX_BYTES) return "tooLarge";
  if (file.file === null || file.file === undefined) return "unreadable";
  if (!PROVIDER_LOGO_TYPES.has(file.type)) return "invalidType";
  return null;
}
