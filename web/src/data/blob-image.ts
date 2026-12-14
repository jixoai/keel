// Stored icon blobs (change keel-icon-image-storage).
//
// Saving an icon renders a Blob (icon-image.ts) and uploads it through the
// platform blob endpoint. Consumers resolve the persisted `fileId` back to a
// display URL:
//
//   · live:            /v1/files/<fileId> (the caller adds a file web ticket)
//   · fixture (`?fixture=1`): the data/blob URL the fixture registered when it
//     seeded or uploaded the image.
//
// The fixture uploader is installed by the development transport because a
// fixture launch has no HTTP server. Nothing in the product selects it.
import { HttpCommands, KeelHttp } from "./http";
import { apiBase } from "./native-origin";

type IconUploader = (blob: Blob) => Promise<{ fileId: string }>;

let fixtureUploader: IconUploader | null = null;
let testUploader: IconUploader | null = null;
const fixtureBlobUrls = new Map<string, string>();

/** Install a harness uploader (a screen test with a scripted transport). It is
 * consulted before the fixture/live paths and is never set by product code. */
export function setIconUploaderForTest(uploader: IconUploader | null): void {
  testUploader = uploader;
}

/** Install/clear the development transport's uploader. Called by FixtureClient
 * when it boots; a live launch never sets it. */
export function registerFixtureIconUploader(uploader: IconUploader | null): void {
  fixtureUploader = uploader;
}

/** Register the image URL for a fixture blob id (a seed or an upload). */
export function registerFixtureBlob(fileId: string, url: string): void {
  if (fileId && url) fixtureBlobUrls.set(fileId, url);
}

/** The fixture URL for a blob id, or undefined when this launch does not know
 * the id. */
export function fixtureBlobUrl(fileId: string): string | undefined {
  return fixtureBlobUrls.get(fileId);
}

/** Upload one rendered icon and return the platform `fileId`. The live path is
 * the same `upload(file)` the composer uses; the request carries the current
 * session bearer through KeelHttp. */
export async function uploadIconBlob(blob: Blob): Promise<{ fileId: string }> {
  if (testUploader) return testUploader(blob);
  if (fixtureUploader) return fixtureUploader(blob);
  const commands = new HttpCommands(new KeelHttp(apiBase()), "icon-image");
  if (!commands.upload) throw new Error("当前传输不支持图片上传");
  const uploaded = await commands.upload(blob);
  if (!uploaded?.fileId) throw new Error("上传没有返回 fileId");
  return uploaded;
}

/** The display URL for a stored icon. Fixture ids resolve to their registered
 * image bytes; a live id resolves to the platform blob route. `base` is the
 * launch's API origin: `""` on the web page (same-origin relative), an absolute
 * origin on the native shell whose Image/fetch accepts absolute URLs only. */
export function iconBlobUrl(fileId: string, base = apiBase()): string {
  const fixture = fixtureBlobUrl(fileId);
  if (fixture) return fixture;
  if (/^(?:https?:|data:|blob:|asset:)/.test(fileId)) return fileId;
  return `${base}/v1/files/${encodeURIComponent(fileId)}`;
}

/** Whether a resolved URL needs the platform `file:<id>` ticket. Both the
 * same-origin path and the native shell's absolute origin qualify. */
export function requiresFileTicket(url: string): boolean {
  return url.startsWith("/v1/files/") || /^https?:\/\/[^/]+\/v1\/files\//.test(url);
}
