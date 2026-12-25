// File-backed provider import: one intake for the picker, drag/drop and the
// import step's preview. The bytes always come from the platform's file
// chooser (`Picker.pickFiles` in the screen): this module never reads a path
// and the screen never grows an `<input type="file">` of its own, so the same
// information architecture runs on desktop, mobile and the web.
//
// Parsing stays in provider-presets.ts (`parseProviderImport`): a picked file
// only replaces the textarea's text, and the existing parse/preview/duplicate
// pipeline runs unchanged. These functions are pure enough for unit tests.

/** The most bytes one provider file may carry. A provider document is a few
 * kilobytes; the bound keeps a mis-picked database dump out of memory. */
export const PROVIDER_IMPORT_MAX_BYTES = 2 * 1024 * 1024;

/** The picker's filter: JSON files are offered first, other files stay
 * selectable where a platform's picker allows it (the parser then rejects
 * them with a visible error). */
export const PROVIDER_IMPORT_FILE_FILTERS = [{ name: "Provider JSON", extensions: ["json"] }];

/** The fields the picker and a drop both provide (a superset of `PickedFile`). */
export interface ProviderImportPickedFile {
  file: File | null;
  name: string;
  size: number;
  status: "read" | "tooLarge";
}

export interface ProviderImportFileRead {
  /** The decoded text; empty when `error` is set. */
  text: string;
  /** A reader-facing reason the file could not become import text, or null. */
  error: string | null;
}

const readError = (error: string): ProviderImportFileRead => ({ text: "", error });

/** A compact byte count for a reader-facing limit ("2 MB", "512 B"). */
export function byteSizeLabel(bytes: number): string {
  if (bytes >= 1024 * 1024) {
    const mb = bytes / (1024 * 1024);
    return `${Number.isInteger(mb) ? mb : mb.toFixed(1)} MB`;
  }
  if (bytes >= 1024) {
    const kb = bytes / 1024;
    return `${Number.isInteger(kb) ? kb : kb.toFixed(1)} KB`;
  }
  return `${Math.max(0, Math.round(bytes))} B`;
}

/** Decode the bytes of a provider JSON file. UTF-8 is the common case; a
 * BOM-led UTF-16 file (Windows editors) is decoded as the BOM says, so a
 * perfectly valid configuration does not fail on its encoding. */
function decodeProviderImportBytes(bytes: Uint8Array): string {
  let encoding = "utf-8";
  let start = 0;
  if (bytes.length >= 3 && bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf) {
    start = 3;
  } else if (bytes.length >= 2 && bytes[0] === 0xff && bytes[1] === 0xfe) {
    encoding = "utf-16le";
    start = 2;
  } else if (bytes.length >= 2 && bytes[0] === 0xfe && bytes[1] === 0xff) {
    encoding = "utf-16be";
    start = 2;
  }
  const text = new TextDecoder(encoding).decode(bytes.subarray(start));
  // A decoder that leaves a BOM (or a file that starts with one after the
  // bytes above) must not make JSON.parse reject an otherwise valid document.
  return text.replace(/^\uFEFF/, "");
}

/** Turn one picked (or dropped) file into import text. The size check is here
 * as well as at the picker: a `read`-status file (a web drop, say) has not
 * passed `maxSize`, so this intake owns the same bound for every source. */
export async function readProviderImportFile(
  picked: ProviderImportPickedFile,
): Promise<ProviderImportFileRead> {
  if (picked.status === "tooLarge" || picked.size > PROVIDER_IMPORT_MAX_BYTES) {
    return readError(
      `「${picked.name}」有 ${byteSizeLabel(picked.size)}，超过单次读取上限 ${byteSizeLabel(PROVIDER_IMPORT_MAX_BYTES)}；请换一个更小的 JSON 文件，或直接粘贴内容。`,
    );
  }
  if (!picked.file) {
    return readError(
      `「${picked.name}」没有可读取的内容；请重新选择文件，或直接粘贴内容。`,
    );
  }
  let bytes: Uint8Array;
  try {
    bytes = new Uint8Array(await picked.file.arrayBuffer());
  } catch (cause) {
    const message = cause instanceof Error && cause.message ? cause.message : String(cause ?? "");
    return readError(`无法读取「${picked.name}」：${message || "读取失败"}。请重试，或直接粘贴内容。`);
  }
  const text = decodeProviderImportBytes(bytes);
  if (!text.trim()) {
    return readError(`「${picked.name}」是空文件；请选择包含 Provider JSON 的文件，或直接粘贴内容。`);
  }
  return { text, error: null };
}

function errorCodeOf(cause: unknown): string {
  if (cause && typeof cause === "object" && "code" in cause) {
    const code = (cause as { code?: unknown }).code;
    return typeof code === "string" ? code : "";
  }
  return "";
}

function errorMessageOf(cause: unknown): string {
  if (cause instanceof Error) return cause.message;
  if (typeof cause === "string") return cause;
  return "";
}

/** The reader-facing reason a picker call failed. Cancelling is not a failure
 * (the picker resolves with no files); this covers a build that does not
 * grant `picker`, a host without a picker, and anything else the platform
 * reports. The paste path stays available in every case. */
export function providerImportPickFailure(cause: unknown): string {
  const code = errorCodeOf(cause);
  const message = errorMessageOf(cause);
  if (
    code === "ERR_ACCESS_DENIED" ||
    /picker.*not granted|not granted.*picker/i.test(message)
  ) {
    return "没有文件选择权限：这个构建没有授予 picker 能力。仍可粘贴 JSON。";
  }
  if (code === "ERR_FEATURE_UNAVAILABLE_ON_PLATFORM") {
    return "当前宿主不支持文件选择；仍可粘贴 JSON。";
  }
  if (code === "ERR_NSH_TEST_UNSUPPORTED" || cause instanceof RangeError) {
    return "文件选择参数不被当前宿主接受；仍可粘贴 JSON。";
  }
  return `无法打开文件选择器：${message || "未知原因"}。仍可粘贴 JSON。`;
}
