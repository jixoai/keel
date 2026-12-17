// The attachment projection's client-side state machine (change
// keel-plugin-attachment, task 3.1/3.3). The route is not exercised here; the
// loader is injected, so the five states and the local degradation are pinned
// without a server.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import type { AttachmentPart } from "./contract";
import {
  appendWebTicket,
  attachmentKind,
  attachmentPartKey,
  attachmentPartState,
  attachmentProbeUrl,
  cachedFileWebTicket,
  fileIdFromUrl,
  fileWebTicket,
  formatAttachmentSize,
  loadAttachmentPart,
  localAttachmentPart,
  prefetchFileTickets,
  resetAttachmentParts,
  resetFileTickets,
  refreshAttachmentPart,
  retryAttachmentPart,
} from "./attachments";
import { thumbnailSource, uniqueAttachments } from "../screens/attachment-row";
import { KeelApiError } from "./http";

// The local-degradation and refusal reasons are product copy; the pure suite
// pins the Chinese wording it asserts instead of the host's default language.
setLocale("zh-CN");

const part: AttachmentPart = {
  fileId: "11111111-1111-4111-8111-111111111111",
  name: "shot.png",
  mime: "image/png",
  size: 2048,
  kind: "image",
  thumbStatus: "ready",
  thumbnailUrl: "/v1/files/11111111-1111-4111-8111-111111111111/thumbnail",
  downloadUrl: "/v1/files/11111111-1111-4111-8111-111111111111",
  delivery: { native: false, reason: "not stored" },
};

test("local part: display facts only, with an explicit not-persisted reason", () => {
  const local = localAttachmentPart({ name: "fig.png", mime: "image/png", size: 1024, url: "asset:/fig.png" });
  expect(local.kind).toBe("image");
  expect(local.thumbStatus).toBe("ready");
  expect(local.thumbnailUrl).toBe("asset:/fig.png");
  expect(local.downloadUrl).toBe("asset:/fig.png");
  expect(local.delivery.native).toBe(false);
  expect(local.delivery.reason).toContain("fileId");
  expect(localAttachmentPart({ name: "报告.pdf", mime: "application/pdf" }).kind).toBe("pdf");
});

test("kind and size: MIME authoritative, name only when the record has none", () => {
  expect(attachmentKind("image/webp")).toBe("image");
  expect(attachmentKind("application/pdf", "x.png")).toBe("pdf");
  expect(attachmentKind("", "photo.JPG")).toBe("image");
  expect(attachmentKind("text/plain", "photo.png")).toBe("file");
  expect(formatAttachmentSize(0)).toBe("");
  expect(formatAttachmentSize(2048)).toBe("2 KB");
  expect(formatAttachmentSize(2 * 1024 * 1024)).toBe("2.0 MB");
});

test("projection states: loading → ready, forbidden, error, retry", async () => {
  resetAttachmentParts();
  const key = attachmentPartKey("session-1", 3, part.fileId);
  const pending = loadAttachmentPart(key, () => Promise.resolve(part));
  expect(attachmentPartState(key)?.status).toBe("loading");
  await pending;
  expect(attachmentPartState(key)?.status).toBe("ready");
  expect(attachmentPartState(key)?.part?.mime).toBe("image/png");

  const forbiddenKey = attachmentPartKey("session-1", 4, "forbidden");
  await loadAttachmentPart(forbiddenKey, () => Promise.reject(new KeelApiError(403, "no file.read")));
  expect(attachmentPartState(forbiddenKey)?.status).toBe("forbidden");
  expect(attachmentPartState(forbiddenKey)?.code).toBe(403);

  const missingKey = attachmentPartKey("session-1", 5, "missing");
  await loadAttachmentPart(missingKey, () => Promise.reject(new KeelApiError(404, "not found")));
  expect(attachmentPartState(missingKey)?.status).toBe("error");
  expect(attachmentPartState(missingKey)?.reason).toContain("不存在");

  retryAttachmentPart(missingKey);
  expect(attachmentPartState(missingKey)).toBe(undefined);
  await loadAttachmentPart(missingKey, () => Promise.resolve(part));
  expect(attachmentPartState(missingKey)?.status).toBe("ready");
});

test("projection cache: a ready read is not repeated for the same identity", async () => {
  resetAttachmentParts();
  const key = attachmentPartKey("session-1", 9, part.fileId);
  let calls = 0;
  await loadAttachmentPart(key, () => {
    calls += 1;
    return Promise.resolve(part);
  });
  await loadAttachmentPart(key, () => {
    calls += 1;
    return Promise.resolve(part);
  });
  expect(calls).toBe(1);
});

test("refresh: a pending-thumbnail refresh never blanks a good projection", async () => {
  resetAttachmentParts();
  const key = attachmentPartKey("session-1", 11, part.fileId);
  await loadAttachmentPart(key, () => Promise.resolve(part));
  await refreshAttachmentPart(key, () => Promise.reject(new Error("transient")));
  expect(attachmentPartState(key)?.status).toBe("ready");
  expect(attachmentPartState(key)?.part?.thumbStatus).toBe("ready");
  const pending = { ...part, thumbStatus: "pending" as const, thumbnailUrl: undefined };
  await refreshAttachmentPart(key, () => Promise.resolve(pending));
  expect(attachmentPartState(key)?.status).toBe("ready");
  expect(attachmentPartState(key)?.part?.thumbStatus).toBe("pending");
});

test("dedupe: the same fileId (or the same local identity) renders once", () => {
  expect(
    uniqueAttachments([
      { fileId: "f-1", name: "a.png", mime: "image/png", size: 10 },
      { fileId: "f-1", name: "a.png", mime: "image/png", size: 10 },
      { fileId: "f-2", name: "b.pdf", mime: "application/pdf", size: 20 },
      { name: "local.png", mime: "image/png", size: 30 },
      { name: "local.png", mime: "image/png", size: 30 },
    ]).length,
  ).toBe(3);
  expect(uniqueAttachments([])).toEqual([]);
  expect(uniqueAttachments(undefined)).toEqual([]);
});

test("thumbnail source: only a ready thumbnail; pending/failed/none never fall back to the original", () => {
  expect(thumbnailSource(part)).toBe(part.thumbnailUrl);
  expect(thumbnailSource({ ...part, thumbStatus: "pending", thumbnailUrl: undefined })).toBe("");
  expect(thumbnailSource({ ...part, thumbStatus: "failed", thumbnailUrl: undefined })).toBe("");
  expect(thumbnailSource({ ...part, thumbStatus: "none", thumbnailUrl: undefined })).toBe("");
  expect(thumbnailSource({ ...part, kind: "pdf" })).toBe("");
});

test("access probe URL: same-origin on web, absolute on the native shell", () => {
  // The web page (and the TUI/test hosts) resolve the metadata route against
  // its own origin, exactly as before.
  expect(attachmentProbeUrl(part.downloadUrl, "")).toBe(
    "/v1/files/11111111-1111-4111-8111-111111111111/meta",
  );
  expect(attachmentProbeUrl(part.thumbnailUrl!, "")).toBe(
    "/v1/files/11111111-1111-4111-8111-111111111111/meta",
  );
  // The native shell's NSURLSession only accepts absolute URLs: the same path
  // starts from the launcher's kernel origin instead.
  expect(attachmentProbeUrl(part.downloadUrl, "http://127.0.0.1:13750")).toBe(
    "http://127.0.0.1:13750/v1/files/11111111-1111-4111-8111-111111111111/meta",
  );
  // An existing `/meta` is not doubled, and a query is dropped.
  expect(attachmentProbeUrl("/v1/files/a/meta?x=1", "http://127.0.0.1:13750")).toBe(
    "http://127.0.0.1:13750/v1/files/a/meta",
  );
  // A fixture asset / optimistic blob is local and never probed.
  expect(attachmentProbeUrl("asset:/fig.png", "http://127.0.0.1:13750")).toBe("");
  expect(attachmentProbeUrl("blob:http://x/y", "http://127.0.0.1:13750")).toBe("");
});

test("web ticket: query form keeps existing params and file ids resolve", async () => {
  expect(appendWebTicket("/v1/files/f/thumbnail", "")).toBe("/v1/files/f/thumbnail");
  expect(appendWebTicket("/v1/files/f/thumbnail", "keel_wvt_x")).toBe(
    "/v1/files/f/thumbnail?ticket=keel_wvt_x",
  );
  expect(appendWebTicket("/v1/files/f/thumbnail?v=1", "keel_wvt_x")).toBe(
    "/v1/files/f/thumbnail?v=1&ticket=keel_wvt_x",
  );
  expect(fileIdFromUrl("/v1/files/11111111-1111-4111-8111-111111111111/thumbnail")).toBe(
    "11111111-1111-4111-8111-111111111111",
  );
  expect(fileIdFromUrl("http://127.0.0.1:13750/v1/files/11111111-1111-4111-8111-111111111111")).toBe(
    "11111111-1111-4111-8111-111111111111",
  );
  expect(fileIdFromUrl("asset:/fig.png")).toBe("");
});

test("file ticket: cached per file, refreshed after a reset (logout/401)", async () => {
  resetFileTickets();
  let mints = 0;
  const mint = async (audience: string) => {
    mints += 1;
    return `ticket-${audience}-${mints}`;
  };
  const fileId = "11111111-1111-4111-8111-111111111111";
  const first = await fileWebTicket(fileId, mint);
  const second = await fileWebTicket(fileId, mint);
  expect(first).toBe(second);
  expect(mints).toBe(1);
  resetFileTickets();
  const third = await fileWebTicket(fileId, mint);
  expect(third).not.toBe(first);
  expect(mints).toBe(2);
});

test("file ticket: sibling icons that mount together share one mint", async () => {
  resetFileTickets();
  let mints = 0;
  let release: ((value: string) => void) | undefined;
  const mint = (_audience: string) => {
    mints += 1;
    return new Promise<string>((resolve) => {
      release = resolve;
    });
  };
  const fileId = "22222222-2222-4222-8222-222222222222";
  const siblings = Promise.all([
    fileWebTicket(fileId, mint),
    fileWebTicket(fileId, mint),
    fileWebTicket(fileId, mint),
  ]);
  await Promise.resolve();
  expect(mints).toBe(1);
  release?.("ticket-shared");
  expect(await siblings).toEqual(["ticket-shared", "ticket-shared", "ticket-shared"]);
  // A later reader starts from the cache, not a second mint.
  expect(await fileWebTicket(fileId, mint)).toBe("ticket-shared");
  expect(mints).toBe(1);
});

test("file ticket: prefetch warms the synchronous cache once per id", async () => {
  resetFileTickets();
  const audiences: string[] = [];
  const mint = async (audience: string) => {
    audiences.push(audience);
    return `ticket-for-${audience}`;
  };
  const first = "33333333-3333-4333-8333-333333333333";
  const second = "44444444-4444-4444-8444-444444444444";
  expect(cachedFileWebTicket(first)).toBe("");
  await prefetchFileTickets([first, second, first], mint);
  expect(audiences).toEqual([`file:${first}`, `file:${second}`]);
  expect(cachedFileWebTicket(first)).toBe(`ticket-for-file:${first}`);
  expect(cachedFileWebTicket(second)).toBe(`ticket-for-file:${second}`);
  await expect(fileWebTicket(first, mint)).resolves.toBe(`ticket-for-file:${first}`);
  expect(audiences).toHaveLength(2);
});
