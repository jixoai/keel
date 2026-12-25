// Attachment projection reads (change keel-plugin-attachment, task 3.1).
//
// The conversation stores only a fileId plus display metadata. This module owns
// the one read of the canonical `AttachmentPart` (`GET
// /v1/sessions/{id}/attachments/{fileId}/part?seq=`), its per-attachment cache
// and its five-state face (loading / ready / error / forbidden / absent). A
// transport that predates the route (the fixture) degrades to a local part
// built from the event payload, explicitly marked as not persisted.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import type { AttachmentKind, AttachmentPart, AttachmentRef, AttachmentThumbStatus } from "./contract";
import { KeelApiError, withAuth } from "./http";
import { apiBase } from "./native-origin";
import { normalizeMime } from "../plugins/mime";

export type AttachmentPartStatus = "loading" | "ready" | "error" | "forbidden";

export interface AttachmentPartState {
  status: AttachmentPartStatus;
  part?: AttachmentPart;
  /** A human-readable reason for a non-ready state. */
  reason?: string;
  /** The HTTP status, when the refusal came from the part route. */
  code?: number;
}

const states = signal<Record<string, AttachmentPartState>>({});
const inFlight = new Map<string, Promise<void>>();

export function attachmentPartKey(sessionId: string, seq: number | undefined, fileId: string | undefined): string {
  return `${sessionId}\u0000${seq ?? 0}\u0000${fileId ?? ""}`;
}

export function attachmentPartState(key: string): AttachmentPartState | undefined {
  return states()[key];
}

/** The local degradation: what the event payload already says, never presented
 * as a server projection. The reason names the missing fact so the row can
 * explain itself instead of pretending. */
export function localAttachmentPart(ref: AttachmentRef): AttachmentPart {
  const mime = normalizeMime(ref.mime);
  const thumbStatus: AttachmentThumbStatus = ref.url ? "ready" : "none";
  const deliveryReason = ref.fileId
    ? t("attachment.delivery.unrecorded")
    : t("attachment.delivery.localOnly");
  return {
    fileId: ref.fileId ?? "",
    name: ref.name,
    mime,
    size: ref.size ?? 0,
    kind: attachmentKind(mime, ref.name),
    thumbStatus,
    ...(thumbStatus === "ready" && ref.url ? { thumbnailUrl: ref.url } : {}),
    downloadUrl: ref.url ?? "",
    delivery: { native: false, reason: deliveryReason },
  };
}

/** Classify by the stored MIME; the display name is consulted only when the
 * blob record carries no MIME at all (a name can lie, a stored type cannot). */
export function attachmentKind(mime: string, name?: string): AttachmentKind {
  const value = normalizeMime(mime);
  if (value) {
    if (value === "application/pdf") return "pdf";
    if (value.startsWith("image/")) return "image";
    if (value.startsWith("audio/")) return "audio";
    if (value.startsWith("video/")) return "video";
    return "file";
  }
  const lower = String(name ?? "").toLowerCase();
  const extension = lower.includes(".") ? lower.slice(lower.lastIndexOf(".")) : "";
  if ([".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".heif", ".bmp", ".tif", ".tiff"].includes(extension)) {
    return "image";
  }
  if (extension === ".pdf") return "pdf";
  if ([".wav", ".mp3", ".m4a", ".aac", ".ogg", ".flac"].includes(extension)) return "audio";
  if ([".mp4", ".mov", ".webm", ".mkv", ".avi", ".m4v"].includes(extension)) return "video";
  return "file";
}

export function formatAttachmentSize(size: number | undefined): string {
  if (!size || size <= 0) return "";
  if (size >= 1024 * 1024 * 1024) return `${(size / 1024 / 1024 / 1024).toFixed(1)} GB`;
  if (size >= 1024 * 1024) return `${(size / 1024 / 1024).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(size / 1024))} KB`;
}

const classify = (error: unknown): AttachmentPartState => {
  if (error instanceof KeelApiError) {
    if (error.status === 403) {
      return { status: "forbidden", code: 403, reason: t("attachment.part.forbidden") };
    }
    if (error.status === 404) {
      return { status: "error", code: 404, reason: t("attachment.part.missing") };
    }
    if (error.status === 409) {
      return { status: "error", code: 409, reason: t("attachment.part.uploading") };
    }
    return { status: "error", code: error.status, reason: error.message };
  }
  return { status: "error", reason: error instanceof Error ? error.message : String(error) };
};

/** Read one part once per (session, seq, fileId). A concurrent call joins the
 * in-flight read; a failed read stays failed until `retryAttachmentPart`. */
export async function loadAttachmentPart(
  key: string,
  loader: () => Promise<AttachmentPart>,
): Promise<void> {
  const existing = states()[key];
  if (existing && existing.status !== "loading") return;
  if (inFlight.has(key)) return inFlight.get(key);
  states.update((map) => ({ ...map, [key]: { status: "loading" } }));
  const run = (async () => {
    try {
      const part = await loader();
      states.update((map) => ({ ...map, [key]: { status: "ready", part } }));
    } catch (error) {
      states.update((map) => ({ ...map, [key]: classify(error) }));
    } finally {
      inFlight.delete(key);
    }
  })();
  inFlight.set(key, run);
  return run;
}

/** Refresh a ready projection in place (a pending thumbnail became ready).
 * Unlike `retryAttachmentPart`, this never drops the current part or flips the
 * row to `loading`: a failed refresh leaves the last good projection visible. */
export async function refreshAttachmentPart(
  key: string,
  loader: () => Promise<AttachmentPart>,
): Promise<void> {
  const current = states()[key];
  if (current?.status !== "ready") {
    await loadAttachmentPart(key, loader);
    return;
  }
  try {
    const part = await loader();
    states.update((map) => ({ ...map, [key]: { status: "ready", part } }));
  } catch {
    /* keep the last good projection; the row's pending wait is bounded */
  }
}

/** Seed the cache with the local degradation (no server route / no fileId). */
export function useLocalAttachmentPart(key: string, ref: AttachmentRef): void {
  const existing = states()[key];
  if (existing?.status === "ready" || existing?.status === "loading") return;
  states.update((map) => ({ ...map, [key]: { status: "ready", part: localAttachmentPart(ref) } }));
}

/** Forget one read so the row's retry can ask again. */
export function retryAttachmentPart(key: string): void {
  states.update((map) => {
    const next = { ...map };
    delete next[key];
    return next;
  });
}

/** Per-file web tickets. A thumbnail is an <Image> source and a download opens
 * outside the app, so neither can attach the session bearer; the server's
 * `file:<id>` ticket is the credential. The server TTL is 15 minutes, so the
 * cache refreshes a minute early. */
const fileTickets = new Map<string, { value: string; expiresAt: number }>();
/** A mint already in flight for a file id: sibling icons that mount in the same
 * batch await this instead of asking the server again. */
const fileTicketsInFlight = new Map<string, Promise<string>>();
/** Logout advances this: a mint that was in flight under the old session must
 * not land in the cache a later session reads. */
let fileTicketGeneration = 0;

export async function fileWebTicket(
  fileId: string,
  mint: (audience: string) => Promise<string>,
): Promise<string> {
  const now = Date.now();
  const hit = fileTickets.get(fileId);
  if (hit && hit.expiresAt - 60_000 > now) return hit.value;
  const pending = fileTicketsInFlight.get(fileId);
  if (pending) return pending;
  const generation = fileTicketGeneration;
  const minted = (async () => {
    try {
      const value = await mint(`file:${fileId}`);
      if (value && generation === fileTicketGeneration) {
        fileTickets.set(fileId, { value, expiresAt: Date.now() + 14 * 60_000 });
      }
      return value;
    } finally {
      fileTicketsInFlight.delete(fileId);
    }
  })();
  fileTicketsInFlight.set(fileId, minted);
  return minted;
}

/** The cached ticket for a file id, or "" when it is absent or about to
 * expire. Synchronous on purpose: `StoredIcon` reads it while building its
 * first frame, before any effect can set the image source. */
export function cachedFileWebTicket(fileId: string): string {
  const hit = fileTickets.get(fileId);
  if (!hit || hit.expiresAt - 60_000 <= Date.now()) return "";
  return hit.value;
}

/** Resolve the `file:` tickets a list is about to draw. One mint per id even
 * when sibling icons ask concurrently, and every resolved ticket lands in the
 * cache `StoredIcon` reads synchronously, so a prefetched row mounts its image
 * on the first frame. A failed id is left to that icon's own fallback; it must
 * not hold the list back. */
export async function prefetchFileTickets(
  fileIds: Iterable<string>,
  mint: (audience: string) => Promise<string>,
): Promise<void> {
  const ids = [...new Set([...fileIds].filter(Boolean))];
  await Promise.all(ids.map((fileId) => fileWebTicket(fileId, mint).catch(() => "")));
}

/** Append a query-form ticket to a relative or absolute URL. */
export function appendWebTicket(url: string, ticket: string): string {
  if (!url || !ticket) return url;
  return `${url}${url.includes("?") ? "&" : "?"}ticket=${encodeURIComponent(ticket)}`;
}

/** The file id a projection URL names (`/v1/files/<uuid>[/...]`), or "". */
export function fileIdFromUrl(url: string): string {
  const match = String(url ?? "").match(/^(?:https?:\/\/[^/]+)?\/v1\/files\/([0-9a-fA-F-]{36})(?:[/?]|$)/);
  return match ? match[1]! : "";
}

/** The read-access verdict for a blob URL. `HEAD` asks the server whether this
 * principal may read the blob (`file.read`) without transferring bytes. */
export type AttachmentAccess = "checking" | "ok" | "forbidden" | "error";

/** The metadata probe's address for a blob URL, or `""` when the URL is not a
 * kernel blob path (a fixture asset, an optimistic `blob:`). The base is the
 * launch's `apiBase()`: `""` (same-origin) on the web page/TUI/tests, absolute
 * on the native shell, whose fetch refuses relative URLs. Pure, so the base
 * resolution is unit-tested without a network. */
export function attachmentProbeUrl(url: string, base = apiBase()): string {
  if (!url || !url.startsWith("/v1/files/")) return "";
  const value = url.split("?", 1)[0]!;
  const metaUrl = value.endsWith("/meta") ? value : `${value.replace(/\/thumbnail$/, "")}/meta`;
  return `${base}${metaUrl}`;
}

/** Probe a kernel blob URL's read access. The metadata route carries the same
 * `file.read` predicate as the bytes route but returns no viewable bytes,
 * which is why the probe never downloads the attachment. The request goes to
 * the launch's API base, so the native shell's absolute-only fetch accepts it.
 * Non-`/v1/` URLs (a fixture's asset, an optimistic blob:) are local and need
 * no probe. */
export async function probeAttachmentAccess(url: string, base = apiBase()): Promise<AttachmentAccess> {
  const metaUrl = attachmentProbeUrl(url, base);
  if (!metaUrl) return "ok";
  try {
    const response = await fetch(metaUrl, {
      headers: withAuth(undefined),
    });
    if (response.status === 401 || response.status === 403) return "forbidden";
    if (response.status >= 400) return "error";
    return "ok";
  } catch {
    return "error";
  }
}

/** Tests and a tenant switch: drop every cached projection. */
export function resetAttachmentParts(): void {
  states.set({});
  inFlight.clear();
}

/** Logout/401: drop the per-file ticket cache so a later login cannot reuse a
 * revoked session's ticket. */
export function resetFileTickets(): void {
  fileTicketGeneration += 1;
  fileTickets.clear();
  fileTicketsInFlight.clear();
}
