// File intake for the Provider import step: decoding, size/empty guards and
// the picker's reader-facing failures. The screen's own behavior (auto-parse,
// duplicate validation, cancel) is covered by settings-provider-add.test.tsx.
import { expect, test } from "nsh/test";
import {
  PROVIDER_IMPORT_MAX_BYTES,
  byteSizeLabel,
  providerImportPickFailure,
  readProviderImportFile,
} from "./provider-import-file";

const utf8 = (text: string): File =>
  new File([new TextEncoder().encode(text)], "providers.json", { type: "application/json" });

const utf16le = (text: string): File => {
  const bytes = new Uint8Array(2 + text.length * 2);
  bytes[0] = 0xff;
  bytes[1] = 0xfe;
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index);
    bytes[2 + index * 2] = code & 0xff;
    bytes[3 + index * 2] = code >> 8;
  }
  return new File([bytes], "providers.json", { type: "application/json" });
};

const picked = (file: File | null, size = file?.size ?? 0, status: "read" | "tooLarge" = "read") => ({
  file,
  name: file?.name ?? "providers.json",
  size,
  status,
});

test("provider file: UTF-8 JSON is decoded, a BOM does not break parsing", async () => {
  const payload = '{"providers":[{"id":"local-gw"}]}';
  const plain = await readProviderImportFile(picked(utf8(payload)));
  expect(plain.error).toBeNull();
  expect(plain.text).toBe(payload);

  const bom = await readProviderImportFile(
    picked(new File([new Uint8Array([0xef, 0xbb, 0xbf]), new TextEncoder().encode(payload)], "bom.json")),
  );
  expect(bom.error).toBeNull();
  expect(bom.text).toBe(payload);
});

test("provider file: a UTF-16 file is decoded by its BOM", async () => {
  const payload = '{"providers":[{"id":"windows-gw"}]}';
  const read = await readProviderImportFile(picked(utf16le(payload)));
  expect(read.error).toBeNull();
  expect(read.text).toBe(payload);
});

test("provider file: empty and post-pick read failures give a visible reason", async () => {
  const empty = await readProviderImportFile(picked(utf8("  \n")));
  expect(empty.text).toBe("");
  expect(empty.error).toContain("空文件");

  // A native picker omits a file it cannot read (NSH logs it and answers
  // without it), so this arrives as a cancel, not here. A host that hands a
  // File over and fails to read it (the web) still gets a stated reason.
  const unreadable = await readProviderImportFile(
    picked({ name: "broken.json", size: 3, arrayBuffer: async () => Promise.reject(new Error("disk gone")) } as unknown as File),
  );
  expect(unreadable.text).toBe("");
  expect(unreadable.error).toContain("disk gone");
});

test("provider file: the size cap also guards a read-status file (drop intake)", async () => {
  let read = false;
  const readStatusOverLimit = await readProviderImportFile(
    picked(
      {
        name: "huge.json",
        size: PROVIDER_IMPORT_MAX_BYTES + 1,
        arrayBuffer: async () => {
          read = true;
          return new ArrayBuffer(0);
        },
      } as unknown as File,
      PROVIDER_IMPORT_MAX_BYTES + 1,
      "read",
    ),
  );
  expect(read).toBe(false);
  expect(readStatusOverLimit.text).toBe("");
  expect(readStatusOverLimit.error).toContain("超过单次读取上限");

  const noBytes = await readProviderImportFile(picked(null, 12, "read"));
  expect(noBytes.error).toContain("没有可读取的内容");
});

test("provider file: a file over the read limit is reported, not silently empty", async () => {
  const read = await readProviderImportFile(
    picked(null, PROVIDER_IMPORT_MAX_BYTES + 1, "tooLarge"),
  );
  expect(read.text).toBe("");
  expect(read.error).toContain("超过单次读取上限");
  expect(read.error).toContain(byteSizeLabel(PROVIDER_IMPORT_MAX_BYTES));
});

test("provider file: a denied picker and a host without a picker are reader-facing", () => {
  const denied = providerImportPickFailure(
    Object.assign(new Error("the picker is not granted: add `\"picker\": true` to capabilities in nsh.json"), {
      code: "ERR_ACCESS_DENIED",
    }),
  );
  expect(denied).toContain("没有文件选择权限");
  expect(denied).toContain("仍可粘贴 JSON");

  // A test host wraps a stand-in's throw; the platform's message still names
  // the missing capability, so the reader gets the same explanation.
  const wrapped = providerImportPickFailure(new Error("the picker is not granted"));
  expect(wrapped).toContain("没有文件选择权限");

  const unavailable = providerImportPickFailure(
    Object.assign(new Error("no picker here"), { code: "ERR_FEATURE_UNAVAILABLE_ON_PLATFORM" }),
  );
  expect(unavailable).toContain("不支持文件选择");

  const other = providerImportPickFailure(new Error("dialog crashed"));
  expect(other).toContain("dialog crashed");
  expect(other).toContain("仍可粘贴 JSON");
});
