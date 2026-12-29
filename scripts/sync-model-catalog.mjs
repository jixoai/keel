#!/usr/bin/env node
// sync-model-catalog.mjs — pin and embed the jixoai/models-json CSV catalog.
//
// The public catalog repository (github.com/jixoai/models-json) is a build-time
// data producer, never a runtime dependency. This script pins one commit's
// `dist/models.csv` + its column contract `dist/models.csv.columns.json` and
// the models.jixoai.com icon manifest, verifies their SHA-256 digests, writes
// the deterministic gzip artifact, the exact columns contract copy, the icon
// manifest, the generated web mapping module and the bundled creator-mark SVGs
// under `internal/modelcfg/catalog/` / `web/`, and writes the provenance
// manifest. `--check` validates the whole working tree offline (no network).
//
// Usage (cwd-independent):
//   node scripts/sync-model-catalog.mjs                 # fetch pinned commit + regenerate
//   node scripts/sync-model-catalog.mjs --check         # fail if working tree is stale
//   node scripts/sync-model-catalog.mjs --repin --commit <sha> --release <tag>
//   node scripts/sync-model-catalog.mjs --source <models.csv> --columns-source <columns.json> --icons-source <manifest.json> --icons-zip <icons-svg.zip>
//   node scripts/sync-model-catalog.mjs --icons-zip <icons-svg.zip>   # pinned tree + local pack zip
//   node scripts/sync-model-catalog.mjs --check --root <dir>   # test fixture root
//
// Why gzip the exact upstream CSV bytes instead of reserializing:
//   - the decompressed artifact is byte-identical to the pinned dist/models.csv
//     (sha256 proves it);
//   - the artifact is deterministic (fixed gzip header, level 9, mtime 0, OS
//     255); two runs are byte-identical;
//   - the creator-only catalog is <30 KB gzipped.
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { deflateRawSync, gunzipSync, inflateRawSync } from "node:zlib";

const SCRIPT_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const ROOT = (() => {
  const index = process.argv.indexOf("--root");
  return index >= 0 && process.argv[index + 1] ? resolve(process.argv[index + 1]) : SCRIPT_ROOT;
})();
const CATALOG_DIR = join(ROOT, "internal", "modelcfg", "catalog");
const ARTIFACT_REL = "internal/modelcfg/catalog/models.csv.gz";
const COLUMNS_REL = "internal/modelcfg/catalog/models.csv.columns.json";
const ICONS_REL = "internal/modelcfg/catalog/icons.manifest.json";
const MANIFEST_REL = "internal/modelcfg/catalog/models.csv.manifest.json";
const ICONS_MODULE_REL = "web/src/data/models-json-icons.ts";
const LOGO_DIR_REL = "web/assets/provider-logos";
const SOURCE_REPOSITORY = "https://github.com/jixoai/models-json";
const SOURCE_PATH = "dist/models.csv";
const COLUMNS_PATH = "dist/models.csv.columns.json";
const ICONS_URL = "https://models.jixoai.com/icons/manifest.json";
const DEFAULT_COMMIT = "df47dbd9e3fc16cab2e09978bb608f3fa9aac996";
const DEFAULT_RELEASE = "v2026.12.27.2";
const MANIFEST_VERSION = 2;
const KINDS = ["llm", "realtime", "image", "audio", "embedding", "systemone", "video"];

// The models-json icon pack (release v2026.12.29, issue #710). The pack is a
// build-time input only: the release ZIP is validated against the embedded
// icon manifest (`icons.manifest.json` sourceSha256 values) and never fetched
// at runtime. These constants pin the pack provenance `--check` verifies
// offline; moving the pack means updating them and regenerating.
const ICONS_PACK_NAME = "models-json-icons-svg.zip";
const ICONS_PACK_RELEASE = "v2026.12.29";
const ICONS_PACK_ZIP_SHA256 = "13e1ed74a3780ed9e607096cb75c1f009a6c7d0651eb8dad5f0ab3e44432b85f";
const ICONS_PACK_ZIP_BYTES = 38193;
const ICONS_PACK_MANIFEST_SHA256 = "0c27d296b3771286d4d96bbe5c41c1b76bf6d3a955b762f8adc44846867da153";
const ICONS_PACK_MANIFEST_BYTES = 12890;
const iconsPackURL = (release) => `https://github.com/jixoai/models-json/releases/download/${release}/${ICONS_PACK_NAME}`;

// Brand creator marks the models-json manifest publishes that Keel bundles
// from the icon pack. Existing marks (openai/anthropic/deepseek/google/
// moonshot/zhipu/alibaba) keep their current normalized assets; the pack's
// normalized bytes for these nine are verified against the existing files so
// the pack pin and the tree cannot drift apart.
const BUNDLED_BRAND_MARKS = [
  { iconName: "bytedance", title: "ByteDance" },
  { iconName: "cohere", title: "Cohere" },
  { iconName: "meta", title: "Meta" },
  { iconName: "minimax", title: "MiniMax" },
  { iconName: "mistral", title: "Mistral" },
  { iconName: "perplexity", title: "Perplexity" },
  { iconName: "stepfun", title: "StepFun" },
  { iconName: "tencent", title: "Tencent" },
  { iconName: "xai", title: "xAI" },
  // `alibaba` (the pack's Alibaba brand mark, distinct from the existing
  // Alibaba Cloud `dashscope` asset) is bundled as its own entry (issue #710)
  // so the builtin picker lists all 41 manifest icons without an alias.
  { iconName: "alibaba", title: "Alibaba" },
];
// The 9 pack-derived brand assets that already existed before the pack; their
// bytes MUST match the pack-normalized files exactly and are never rewritten.
const EXISTING_BRAND_MARK_SET = new Set(BUNDLED_BRAND_MARKS.slice(0, 9).map((mark) => mark.iconName));
const LIGHT_INK = "#404040";
const DARK_INK = "#d4d4d4";

// The pinned icon pack (issue #710): the models-json release ZIP and its
// manifest digest. `--check` recomputes the manifest from these constants, so
// tampering with `icons.pack` in the tree is a drift failure.
const ICONS_PACK_PIN = {
  name: ICONS_PACK_NAME,
  release: ICONS_PACK_RELEASE,
  url: iconsPackURL(ICONS_PACK_RELEASE),
  sha256: ICONS_PACK_ZIP_SHA256,
  bytes: ICONS_PACK_ZIP_BYTES,
  manifestSha256: ICONS_PACK_MANIFEST_SHA256,
  manifestBytes: ICONS_PACK_MANIFEST_BYTES,
};

const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");

// CRC-32 (IEEE 802.3), kept local so the script has no Node-version-specific
// zlib.crc32 dependency.
const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let n = 0; n < 256; n += 1) {
    let c = n;
    for (let k = 0; k < 8; k += 1) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[n] = c >>> 0;
  }
  return table;
})();

function crc32(bytes) {
  let crc = 0xffffffff;
  for (let i = 0; i < bytes.length; i += 1) {
    crc = CRC_TABLE[(crc ^ bytes[i]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

/** Deterministic gzip: fixed 10-byte header (mtime=0, XFL=9, OS=255) + raw
 * deflate level 9 + CRC-32/ISIZE trailer. */
export function gzipDeterministic(bytes) {
  const header = Buffer.from([0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x02, 0xff]);
  const body = deflateRawSync(bytes, { level: 9, memLevel: 9, strategy: 0 });
  const trailer = Buffer.alloc(8);
  trailer.writeUInt32LE(crc32(bytes), 0);
  trailer.writeUInt32LE(bytes.length >>> 0, 4);
  return Buffer.concat([header, body, trailer]);
}

function parseArgs(argv) {
  const args = { check: false, repin: false, source: "", columnsSource: "", iconsSource: "", iconsZip: "", commit: "", release: "", root: "", help: false };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--check") args.check = true;
    else if (arg === "--repin") args.repin = true;
    else if (arg === "--help" || arg === "-h") args.help = true;
    else if (arg === "--root") { i += 1; args.root = required(argv, i, arg); }
    else if (["--source", "--columns-source", "--icons-source", "--icons-zip", "--commit", "--release"].includes(arg)) {
      i += 1;
      const value = required(argv, i, arg);
      if (arg === "--source") args.source = value;
      else if (arg === "--columns-source") args.columnsSource = value;
      else if (arg === "--icons-source") args.iconsSource = value;
      else if (arg === "--icons-zip") args.iconsZip = value;
      else if (arg === "--commit") args.commit = value;
      else if (arg === "--release") args.release = value;
    } else {
      throw new Error("unknown argument: " + arg);
    }
  }
  return args;
}

function required(argv, index, flag) {
  const value = argv[index];
  if (!value || value.startsWith("--")) throw new Error(flag + " requires a value");
  return value;
}

function csvURL(commit) {
  return `https://raw.githubusercontent.com/jixoai/models-json/${commit}/${SOURCE_PATH}`;
}
function columnsURL(commit) {
  return `https://raw.githubusercontent.com/jixoai/models-json/${commit}/${COLUMNS_PATH}`;
}

async function fetchBytes(url) {
  const response = await fetch(url, { signal: AbortSignal.timeout(60000) });
  if (!response.ok) throw new Error(`GET ${url} -> HTTP ${response.status}`);
  return Buffer.from(await response.arrayBuffer());
}

function readManifest() {
  if (!existsSync(join(ROOT, MANIFEST_REL))) return null;
  return JSON.parse(readFileSync(join(ROOT, MANIFEST_REL), "utf8"));
}

// ---- CSV summary (RFC 4180) ------------------------------------------------

/** Minimal strict RFC 4180 parser for the sync-time summary: CRLF records,
 * quoted fields with doubled quotes, no unquoted CR/LF. */
export function parseCSV(text) {
  const rows = [];
  let row = [];
  let field = "";
  let quoted = false;
  let i = 0;
  const pushField = () => { row.push(field); field = ""; };
  const pushRow = () => { pushField(); rows.push(row); row = []; };
  while (i < text.length) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"') {
        if (text[i + 1] === '"') { field += '"'; i += 2; continue; }
        quoted = false;
        i += 1;
        continue;
      }
      field += ch;
      i += 1;
      continue;
    }
    if (ch === '"') {
      if (field.length > 0) throw new Error("quote inside an unquoted field");
      quoted = true;
      i += 1;
      continue;
    }
    if (ch === ",") { pushField(); i += 1; continue; }
    if (ch === "\r") {
      if (text[i + 1] !== "\n") throw new Error("bare CR outside a quoted field");
      pushRow();
      i += 2;
      continue;
    }
    if (ch === "\n") throw new Error("bare LF outside a quoted field (contract requires CRLF)");
    field += ch;
    i += 1;
  }
  if (quoted) throw new Error("unterminated quoted field");
  if (field.length > 0 || row.length > 0) pushRow();
  return rows;
}

export function catalogSummary(csvBytes, columnsText) {
  const contract = JSON.parse(columnsText);
  if (!contract || !Array.isArray(contract.columns)) throw new Error("columns contract must carry columns[]");
  const names = contract.columns.map((column) => column.name);
  const rows = parseCSV(csvBytes.toString("utf8"));
  if (rows.length < 2) throw new Error("models.csv has no data rows");
  const header = rows[0];
  if (header.length !== names.length || header.some((name, index) => name !== names[index])) {
    throw new Error("models.csv header does not match the columns contract exactly");
  }
  let kindIndex = header.indexOf("kind");
  const providerIndex = header.indexOf("provider");
  if (kindIndex < 0 || providerIndex < 0) throw new Error("models.csv lacks provider/kind columns");
  const providers = new Set();
  const counts = new Map(KINDS.map((kind) => [kind, 0]));
  for (let r = 1; r < rows.length; r += 1) {
    const row = rows[r];
    if (row.length !== header.length) throw new Error(`row ${r + 1} has ${row.length} columns, want ${header.length}`);
    providers.add(row[providerIndex]);
    const kind = row[kindIndex];
    if (!counts.has(kind)) throw new Error(`row ${r + 1} has unknown kind ${JSON.stringify(kind)}`);
    counts.set(kind, counts.get(kind) + 1);
  }
  return {
    rows: rows.length - 1,
    columns: header.length,
    providers: providers.size,
    kinds: KINDS.map((kind) => ({ kind, count: counts.get(kind) })),
  };
}

// ---- icons manifest + generated mapping / bundled SVGs --------------------

const ICON_TOKEN = /^[a-z0-9][a-z0-9._-]*$/;

/** Validate the models.jixoai.com icon manifest and return the brand creator
 * entries. Only `kind: "brand"` entries are creator marks; agent marks are not
 * mapped to creators. Duplicate brand vendorIds are rejected fail-closed. */
export function brandIcons(manifest) {
  if (!manifest || typeof manifest !== "object" || Array.isArray(manifest)) throw new Error("icon manifest must be an object");
  if (manifest.schemaVersion !== "1" && manifest.schemaVersion !== 1) throw new Error(`icon manifest schemaVersion = ${JSON.stringify(manifest.schemaVersion)}, want 1`);
  if (!Array.isArray(manifest.icons)) throw new Error("icon manifest must carry icons[]");
  const entries = [];
  const iconNames = new Set();
  const vendorIds = new Set();
  for (const icon of manifest.icons) {
    if (!icon || typeof icon !== "object" || icon.kind !== "brand") continue;
    if (typeof icon.iconName !== "string" || !ICON_TOKEN.test(icon.iconName)) throw new Error(`iconName ${JSON.stringify(icon.iconName)} is not a token`);
    if (iconNames.has(icon.iconName)) throw new Error(`duplicate brand iconName ${JSON.stringify(icon.iconName)}`);
    iconNames.add(icon.iconName);
    if (typeof icon.displayName !== "string" || icon.displayName.trim() === "") throw new Error(`icon ${icon.iconName} has no displayName`);
    if (!Array.isArray(icon.vendorIds) || icon.vendorIds.length === 0) throw new Error(`icon ${icon.iconName} must declare vendorIds[]`);
    for (const vendorId of icon.vendorIds) {
      if (typeof vendorId !== "string" || !ICON_TOKEN.test(vendorId)) throw new Error(`icon ${icon.iconName} vendorId ${JSON.stringify(vendorId)} is not a token`);
      if (vendorIds.has(vendorId)) throw new Error(`duplicate brand vendorId ${JSON.stringify(vendorId)}`);
      vendorIds.add(vendorId);
    }
    if (typeof icon.sourceSha256 !== "string" || !/^[0-9a-f]{64}$/.test(icon.sourceSha256)) throw new Error(`icon ${icon.iconName} sourceSha256 is not a sha256`);
    if (icon.license !== "MIT") throw new Error(`icon ${icon.iconName} license ${JSON.stringify(icon.license)} is not MIT`);
    entries.push({
      iconName: icon.iconName,
      displayName: icon.displayName,
      vendorIds: [...icon.vendorIds],
      sourceSha256: icon.sourceSha256,
      manifestPath: typeof icon.manifest === "string" ? icon.manifest : "",
    });
  }
  if (entries.length === 0) throw new Error("icon manifest has no brand icons");
  return entries;
}

/** Validate the models.jixoai.com icon manifest's agent marks. Agent marks are
 * not creator marks: they feed the builtin logo picker and auto-match only.
 * Their vendorIds may repeat (e.g. xai) and are not part of the brand lookup. */
export function agentIcons(manifest) {
  if (!manifest || typeof manifest !== "object" || Array.isArray(manifest)) throw new Error("icon manifest must be an object");
  if (manifest.schemaVersion !== "1" && manifest.schemaVersion !== 1) throw new Error(`icon manifest schemaVersion = ${JSON.stringify(manifest.schemaVersion)}, want 1`);
  if (!Array.isArray(manifest.icons)) throw new Error("icon manifest must carry icons[]");
  const entries = [];
  const iconNames = new Set();
  const vendorIds = new Set();
  for (const icon of manifest.icons) {
    if (!icon || typeof icon !== "object" || icon.kind !== "agent") continue;
    if (typeof icon.iconName !== "string" || !ICON_TOKEN.test(icon.iconName)) throw new Error(`iconName ${JSON.stringify(icon.iconName)} is not a token`);
    if (iconNames.has(icon.iconName)) throw new Error(`duplicate agent iconName ${JSON.stringify(icon.iconName)}`);
    iconNames.add(icon.iconName);
    if (typeof icon.displayName !== "string" || icon.displayName.trim() === "") throw new Error(`icon ${icon.iconName} has no displayName`);
    if (!Array.isArray(icon.vendorIds) || icon.vendorIds.length === 0) throw new Error(`icon ${icon.iconName} must declare vendorIds[]`);
    for (const vendorId of icon.vendorIds) {
      if (typeof vendorId !== "string" || !ICON_TOKEN.test(vendorId)) throw new Error(`icon ${icon.iconName} vendorId ${JSON.stringify(vendorId)} is not a token`);
      if (vendorIds.has(vendorId)) throw new Error(`duplicate agent vendorId ${JSON.stringify(vendorId)}`);
      vendorIds.add(vendorId);
    }
    if (icon.ink !== "mono" && icon.ink !== "color") throw new Error(`icon ${icon.iconName} ink ${JSON.stringify(icon.ink)} is not mono|color`);
    if (typeof icon.sourceSha256 !== "string" || !/^[0-9a-f]{64}$/.test(icon.sourceSha256)) throw new Error(`icon ${icon.iconName} sourceSha256 is not a sha256`);
    if (icon.license !== "MIT") throw new Error(`icon ${icon.iconName} license ${JSON.stringify(icon.license)} is not MIT`);
    entries.push({
      iconName: icon.iconName,
      displayName: icon.displayName,
      vendorIds: [...icon.vendorIds],
      ink: icon.ink,
      sourceSha256: icon.sourceSha256,
    });
  }
  return entries;
}

function quote(value) {
  return JSON.stringify(value);
}

/** Deterministic TypeScript mapping module generated from the brand icons. */
export function renderIconsModule(manifest) {
  const entries = brandIcons(manifest);
  const mapping = {};
  for (const entry of entries) {
    for (const vendorId of entry.vendorIds) mapping[vendorId] = entry.iconName;
  }
  const lines = [];
  lines.push("// Generated by scripts/sync-model-catalog.mjs from the models-json icon manifest. Do not edit.");
  lines.push("// Creator marks are LobeHub Icons (MIT, @lobehub/icons-static-svg@1.107.0); agent marks are not creator marks.");
  lines.push("");
  lines.push("export interface ModelsJSONIconEntry {");
  lines.push("  readonly iconName: string;");
  lines.push("  readonly displayName: string;");
  lines.push("  readonly vendorIds: readonly string[];");
  lines.push("  readonly sourceSha256: string;");
  lines.push("}");
  lines.push("");
  lines.push("export const MODELS_JSON_ICONS: readonly ModelsJSONIconEntry[] = [");
  for (const entry of entries) {
    lines.push(`  { iconName: ${quote(entry.iconName)}, displayName: ${quote(entry.displayName)}, vendorIds: [${entry.vendorIds.map(quote).join(", ")}], sourceSha256: ${quote(entry.sourceSha256)} },`);
  }
  lines.push("];");
  lines.push("");
  lines.push("export const MODELS_JSON_ICON_BY_VENDOR: Readonly<Record<string, string>> = {");
  for (const [vendorId, iconName] of Object.entries(mapping)) {
    lines.push(`  ${quote(vendorId)}: ${quote(iconName)},`);
  }
  lines.push("};");
  lines.push("");
  lines.push("/** Parse a raw icon manifest (already decoded) into validated brand creator entries.");
  lines.push(" * Rejects a malformed manifest and duplicate brand vendorIds; agent marks are ignored. */");
  lines.push("export function modelsJSONIconEntriesFromManifest(raw: unknown): ModelsJSONIconEntry[] {");
  lines.push("  if (!raw || typeof raw !== \"object\" || Array.isArray(raw)) throw new Error(\"icon manifest must be an object\");");
  lines.push("  const manifest = raw as { schemaVersion?: unknown; icons?: unknown };");
  lines.push("  if (manifest.schemaVersion !== \"1\" && manifest.schemaVersion !== 1) throw new Error(\"icon manifest schemaVersion must be 1\");");
  lines.push("  if (!Array.isArray(manifest.icons)) throw new Error(\"icon manifest must carry icons[]\");");
  lines.push("  const token = /^[a-z0-9][a-z0-9._-]*$/;");
  lines.push("  const entries: ModelsJSONIconEntry[] = [];");
  lines.push("  const iconNames = new Set<string>();");
  lines.push("  const vendorIds = new Set<string>();");
  lines.push("  for (const item of manifest.icons) {");
  lines.push("    if (!item || typeof item !== \"object\" || Array.isArray(item)) continue;");
  lines.push("    const icon = item as Record<string, unknown>;");
  lines.push("    if (icon.kind !== \"brand\") continue;");
  lines.push("    const iconName = typeof icon.iconName === \"string\" ? icon.iconName : \"\";");
  lines.push("    if (!token.test(iconName)) throw new Error(`iconName ${JSON.stringify(icon.iconName)} is not a token`);");
  lines.push("    if (iconNames.has(iconName)) throw new Error(`duplicate brand iconName ${JSON.stringify(iconName)}`);");
  lines.push("    iconNames.add(iconName);");
  lines.push("    const displayName = typeof icon.displayName === \"string\" ? icon.displayName.trim() : \"\";");
  lines.push("    if (!displayName) throw new Error(`icon ${iconName} has no displayName`);");
  lines.push("    if (!Array.isArray(icon.vendorIds) || icon.vendorIds.length === 0) throw new Error(`icon ${iconName} must declare vendorIds[]`);");
  lines.push("    const ids: string[] = [];");
  lines.push("    for (const value of icon.vendorIds) {");
  lines.push("      if (typeof value !== \"string\" || !token.test(value)) throw new Error(`icon ${iconName} vendorId ${JSON.stringify(value)} is not a token`);");
  lines.push("      if (vendorIds.has(value)) throw new Error(`duplicate brand vendorId ${JSON.stringify(value)}`);");
  lines.push("      vendorIds.add(value);");
  lines.push("      ids.push(value);");
  lines.push("    }");
  lines.push("    if (typeof icon.sourceSha256 !== \"string\" || !/^[0-9a-f]{64}$/.test(icon.sourceSha256)) throw new Error(`icon ${iconName} sourceSha256 is not a sha256`);");
  lines.push("    if (icon.license !== \"MIT\") throw new Error(`icon ${iconName} license must be MIT`);");
  lines.push("    entries.push({ iconName, displayName, vendorIds: ids, sourceSha256: icon.sourceSha256 });");
  lines.push("  }");
  lines.push("  if (entries.length === 0) throw new Error(\"icon manifest has no brand icons\");");
  lines.push("  return entries;");
  lines.push("}");
  lines.push("");
  lines.push("/** Agent marks from the same icon pack (Claude Code, Codex CLI, Cursor, …).");
  lines.push(" * They are NOT creator marks: models.csv lookups never map a model to one.");
  lines.push(" * The builtin logo picker and the provider auto-match read them directly. */");
  lines.push("export interface ModelsJSONAgentIconEntry {");
  lines.push("  readonly iconName: string;");
  lines.push("  readonly displayName: string;");
  lines.push("  readonly vendorIds: readonly string[];");
  lines.push("  readonly ink: \"mono\" | \"color\";");
  lines.push("  readonly sourceSha256: string;");
  lines.push("}");
  lines.push("");
  lines.push("export const MODELS_JSON_AGENT_ICONS: readonly ModelsJSONAgentIconEntry[] = [");
  for (const entry of agentIcons(manifest)) {
    lines.push(`  { iconName: ${quote(entry.iconName)}, displayName: ${quote(entry.displayName)}, vendorIds: [${entry.vendorIds.map(quote).join(", ")}], ink: ${quote(entry.ink)}, sourceSha256: ${quote(entry.sourceSha256)} },`);
  }
  lines.push("];");
  lines.push("");
  lines.push("export const MODELS_JSON_AGENT_ICON_BY_VENDOR: Readonly<Record<string, string>> = {");
  const agentMapping = {};
  for (const entry of agentIcons(manifest)) {
    for (const vendorId of entry.vendorIds) agentMapping[vendorId] = entry.iconName;
  }
  for (const [vendorId, iconName] of Object.entries(agentMapping)) {
    lines.push(`  ${quote(vendorId)}: ${quote(iconName)},`);
  }
  lines.push("};");
  lines.push("");
  lines.push("/** The agent mark iconName for a provider id/alias, or undefined for an unknown id. */");
  lines.push("export function modelsJSONAgentIconNameFor(providerId: string | null | undefined): string | undefined {");
  lines.push("  const id = providerId?.trim().toLowerCase();");
  lines.push("  if (!id || !Object.hasOwn(MODELS_JSON_AGENT_ICON_BY_VENDOR, id)) return undefined;");
  lines.push("  return MODELS_JSON_AGENT_ICON_BY_VENDOR[id];");
  lines.push("}");
  lines.push("");
  lines.push("/** The creator mark iconName for a models.csv provider id, or undefined for an unknown id. */");
  lines.push("export function modelsJSONIconNameFor(providerId: string | null | undefined): string | undefined {");
  lines.push("  const id = providerId?.trim().toLowerCase();");
  lines.push("  if (!id || !Object.hasOwn(MODELS_JSON_ICON_BY_VENDOR, id)) return undefined;");
  lines.push("  return MODELS_JSON_ICON_BY_VENDOR[id];");
  lines.push("}");
  lines.push("");
  return lines.join("\n");
}

/** Normalize one upstream SVG into Keel's bounded, script-free asset shape.
 * Mono marks get the light and dark inks the existing provider logos use;
 * brand marks keep their published colours. */
// The six brand marks that predate the models-json icon pack (issue #710
// review P2-1). Their drawings come from the existing @lobehub/icons-static-svg
// sources (docs/PROVIDER-LOGOS.md §2), NOT from the pack's normalized vector
// (the pack's own files differ for these six: e.g. pack `anthropic` is the
// colour mark, the committed file is the mono mark). `--check` still validates
// them: the pinned bytes/sha256 below, the manifest's sourceSha256, and the
// complete 41-entry coverage (35 bundledAssets + 6 legacyAssets).
const LEGACY_BRAND_MARKS = ["anthropic", "deepseek", "google", "moonshot", "openai", "zhipu"];
const LEGACY_BRAND_MARK_SET = new Set(LEGACY_BRAND_MARKS);
// The legacy brand files predate the pack and come from the existing
// @lobehub/icons-static-svg sources; the pack's normalized vector for these
// six differs and is never written over them. The manifest records their
// actual pinned file hashes and this provenance string, so `--check` verifies
// all 41 manifest entries without weakening the legacy assets.
const LEGACY_BRAND_PROVENANCE = "legacy @lobehub/icons-static-svg@1.107.0 source (pre-pack; not the icon-pack vector)";
const LEGACY_BRAND_ASSETS = [
  {
    iconName: "openai",
    title: "OpenAI",
    files: [
      { file: "openai.svg", bytes: 1649, sha256: "c954214bdbf38c598a8d57468962c1c247605d3ab9e57f95179ceae34a8002f0" },
      { file: "openai-dark.svg", bytes: 1649, sha256: "1f4cded41a85ef572c9541cfd4d558fd3802aeaee95d22aaccea0f9ec341094f" },
    ],
  },
  {
    iconName: "anthropic",
    title: "Anthropic (Claude)",
    files: [
      { file: "anthropic.svg", bytes: 330, sha256: "c4d62d2c1f38dadbdec5e2b4081c31c8260ba1973a69524ce7ff5576ce86c202" },
      { file: "anthropic-dark.svg", bytes: 330, sha256: "940769734a35d8f444f50fd4033b2ba8418a48f34a27b51d179f45334a5855ea" },
    ],
  },
  {
    iconName: "google",
    title: "Google",
    files: [{ file: "google.svg", bytes: 2803, sha256: "e8ec80613779d25269891a46caeb9dea83b0a4b7b939a1fbf7daeb85a97069d2" }],
  },
  {
    iconName: "deepseek",
    title: "DeepSeek",
    files: [{ file: "deepseek.svg", bytes: 2131, sha256: "69b52977a0c7b5e38930d785362bdc42fa5eb51feb45a29f6cf848b59828153c" }],
  },
  {
    iconName: "moonshot",
    title: "Moonshot (Kimi)",
    files: [
      { file: "moonshot.svg", bytes: 3990, sha256: "3e160ed4a33e0596769d50fcad06dacf11d7751f94c8eb857b5c113bd7e5f42e" },
      { file: "moonshot-dark.svg", bytes: 3990, sha256: "51022240c6aa9c5f99a197730f9d53aef326e72562f2eedaf64dc4b2d1100a59" },
    ],
  },
  {
    iconName: "zhipu",
    title: "Zhipu",
    files: [{ file: "zhipu.svg", bytes: 3563, sha256: "8e470379f1000a843b734b07b930aba0a15a9bd82f8d88666ec81fc88988e26e" }],
  },
];

// ---- minimal ZIP reader (central directory + stored/deflate, CRC checked; no deps) ----

/** Read every file of a ZIP archive into a Map<name, Buffer>. Only the two
 * standard compression methods are accepted (0 stored, 8 deflate), encrypted
 * entries and path traversal are rejected fail-closed, and every entry's
 * uncompressed size and CRC-32 are verified. */
export function readZipEntries(zipBytes) {
  const bytes = Buffer.isBuffer(zipBytes) ? zipBytes : Buffer.from(zipBytes);
  // End of central directory: scan back for the signature (comment <= 65535).
  const min = Math.max(0, bytes.length - 22 - 0xffff);
  let eocd = -1;
  for (let i = bytes.length - 22; i >= min; i -= 1) {
    if (bytes.readUInt32LE(i) === 0x06054b50) { eocd = i; break; }
  }
  if (eocd < 0) throw new Error("icons zip: end of central directory not found");
  const totalEntries = bytes.readUInt16LE(eocd + 10);
  const cdSize = bytes.readUInt32LE(eocd + 12);
  const cdOffset = bytes.readUInt32LE(eocd + 16);
  if (cdOffset + cdSize > bytes.length) throw new Error("icons zip: central directory out of range");
  const entries = new Map();
  let cursor = cdOffset;
  for (let index = 0; index < totalEntries; index += 1) {
    if (cursor + 46 > bytes.length || bytes.readUInt32LE(cursor) !== 0x02014b50) throw new Error("icons zip: bad central directory header");
    const flags = bytes.readUInt16LE(cursor + 8);
    const method = bytes.readUInt16LE(cursor + 10);
    const crc = bytes.readUInt32LE(cursor + 16);
    const compressedSize = bytes.readUInt32LE(cursor + 20);
    const uncompressedSize = bytes.readUInt32LE(cursor + 24);
    const nameLen = bytes.readUInt16LE(cursor + 28);
    const extraLen = bytes.readUInt16LE(cursor + 30);
    const commentLen = bytes.readUInt16LE(cursor + 32);
    const localOffset = bytes.readUInt32LE(cursor + 42);
    const name = bytes.subarray(cursor + 46, cursor + 46 + nameLen).toString("utf8");
    cursor += 46 + nameLen + extraLen + commentLen;
    if (flags & 0x1) throw new Error(`icons zip: encrypted entry ${name}`);
    if (!name || name.startsWith("/") || name.split("/").includes("..")) throw new Error(`icons zip: unsafe entry name ${JSON.stringify(name)}`);
    if (entries.has(name)) throw new Error(`icons zip: duplicate entry ${name}`);
    if (localOffset + 30 > bytes.length || bytes.readUInt32LE(localOffset) !== 0x04034b50) throw new Error(`icons zip: bad local header for ${name}`);
    const localNameLen = bytes.readUInt16LE(localOffset + 26);
    const localExtraLen = bytes.readUInt16LE(localOffset + 28);
    const dataStart = localOffset + 30 + localNameLen + localExtraLen;
    if (dataStart + compressedSize > bytes.length) throw new Error(`icons zip: truncated entry ${name}`);
    const raw = bytes.subarray(dataStart, dataStart + compressedSize);
    let data;
    if (method === 0) data = Buffer.from(raw);
    else if (method === 8) data = inflateRawSync(raw);
    else throw new Error(`icons zip: unsupported compression method ${method} for ${name}`);
    if (data.length !== uncompressedSize) throw new Error(`icons zip: size mismatch for ${name}`);
    if (crc32(data) !== crc) throw new Error(`icons zip: CRC mismatch for ${name}`);
    entries.set(name, data);
  }
  return entries;
}

const PACK_ICON_FILES = (iconName) => [`${iconName}/vector.svg`];
const PACK_EXTRA_ENTRIES = new Set(["manifest.json", "NOTICE", "LICENSE-lobe-icons"]);

/** Validate one models-json icons ZIP against the embedded icon manifest
 * (which carries the full 64-hex sourceSha256). The zip manifest is checked
 * for schemaVersion 1, pack "icons-svg", MIT license, bundle kind/ink,
 * per-icon 8-hex sourceHash == sha256(SVG)[:8], and both directions of the
 * manifest ↔ archive entry mapping. Every SVG's full sha256 MUST equal the
 * embedded manifest entry's sourceSha256 (fail closed otherwise). */
export function validateIconsPackZip(zipBytes, embeddedManifest) {
  if (!embeddedManifest || !Array.isArray(embeddedManifest.icons)) throw new Error("embedded icon manifest must carry icons[]");
  const embedded = new Map();
  for (const icon of embeddedManifest.icons) {
    if (!icon || typeof icon.iconName !== "string" || !ICON_TOKEN.test(icon.iconName)) throw new Error("embedded icon manifest has an invalid iconName");
    if (embedded.has(icon.iconName)) throw new Error(`embedded icon manifest has duplicate iconName ${icon.iconName}`);
    embedded.set(icon.iconName, icon);
  }
  const entries = readZipEntries(zipBytes);
  const manifestBytes = entries.get("manifest.json");
  if (!manifestBytes) throw new Error("icons zip: manifest.json is missing");
  let manifest;
  try {
    manifest = JSON.parse(manifestBytes.toString("utf8"));
  } catch (error) {
    throw new Error(`icons zip: manifest.json is not valid JSON: ${error.message}`);
  }
  if (!manifest || typeof manifest !== "object" || Array.isArray(manifest)) throw new Error("icons pack manifest must be an object");
  if (manifest.schemaVersion !== 1 && manifest.schemaVersion !== "1") throw new Error(`icons pack manifest schemaVersion = ${JSON.stringify(manifest.schemaVersion)}, want 1`);
  if (manifest.pack !== "icons-svg") throw new Error(`icons pack manifest pack = ${JSON.stringify(manifest.pack)}, want "icons-svg"`);
  if (manifest.format !== "svg") throw new Error(`icons pack manifest format = ${JSON.stringify(manifest.format)}, want "svg"`);
  if (typeof manifest.sourceVersion !== "string" || manifest.sourceVersion.trim() === "") throw new Error("icons pack manifest has no sourceVersion");
  if (typeof manifest.license !== "string" || !manifest.license.includes("LICENSE-lobe-icons")) throw new Error(`icons pack manifest license = ${JSON.stringify(manifest.license)}, want the LobeHub license`);
  if (!Array.isArray(manifest.icons) || manifest.icons.length === 0) throw new Error("icons pack manifest must carry icons[]");
  const svgs = new Map();
  const seen = new Set();
  const expectedEntries = new Set(PACK_EXTRA_ENTRIES);
  for (const icon of manifest.icons) {
    if (!icon || typeof icon !== "object" || Array.isArray(icon)) throw new Error("icons pack manifest has a non-object icon entry");
    if (typeof icon.iconName !== "string" || !ICON_TOKEN.test(icon.iconName)) throw new Error(`icons pack iconName ${JSON.stringify(icon.iconName)} is not a token`);
    if (seen.has(icon.iconName)) throw new Error(`icons pack duplicate iconName ${icon.iconName}`);
    seen.add(icon.iconName);
    if (typeof icon.displayName !== "string" || icon.displayName.trim() === "") throw new Error(`icons pack icon ${icon.iconName} has no displayName`);
    if (icon.kind !== "brand" && icon.kind !== "agent") throw new Error(`icons pack icon ${icon.iconName} kind ${JSON.stringify(icon.kind)} is not brand|agent`);
    if (icon.ink !== "mono" && icon.ink !== "color") throw new Error(`icons pack icon ${icon.iconName} ink ${JSON.stringify(icon.ink)} is not mono|color`);
    if (icon.license !== "MIT") throw new Error(`icons pack icon ${icon.iconName} license ${JSON.stringify(icon.license)} is not MIT`);
    if (icon.viewBox !== "0 0 24 24") throw new Error(`icons pack icon ${icon.iconName} viewBox ${JSON.stringify(icon.viewBox)} is not 0 0 24 24`);
    if (!Array.isArray(icon.vendorIds) || icon.vendorIds.length === 0) throw new Error(`icons pack icon ${icon.iconName} must declare vendorIds[]`);
    for (const vendorId of icon.vendorIds) {
      if (typeof vendorId !== "string" || !ICON_TOKEN.test(vendorId)) throw new Error(`icons pack icon ${icon.iconName} vendorId ${JSON.stringify(vendorId)} is not a token`);
    }
    if (typeof icon.sourceHash !== "string" || !/^[0-9a-f]{8}$/.test(icon.sourceHash)) throw new Error(`icons pack icon ${icon.iconName} sourceHash is not 8 hex`);
    const expectedFiles = PACK_ICON_FILES(icon.iconName);
    if (!Array.isArray(icon.files) || icon.files.length !== expectedFiles.length || icon.files.some((file, i) => file !== expectedFiles[i])) {
      throw new Error(`icons pack icon ${icon.iconName} files must be [${expectedFiles.join(", ")}]`);
    }
    for (const file of expectedFiles) expectedEntries.add(file);
    const svg = entries.get(expectedFiles[0]);
    if (!svg) throw new Error(`icons zip: missing ${expectedFiles[0]}`);
    const digest = sha256(svg);
    if (digest !== embedded.get(icon.iconName)?.sourceSha256) {
      throw new Error(`icons pack icon ${icon.iconName} source SVG sha256 ${digest} does not match the embedded manifest ${embedded.get(icon.iconName)?.sourceSha256 ?? "(missing)"}`);
    }
    if (digest.slice(0, 8) !== icon.sourceHash) {
      throw new Error(`icons pack icon ${icon.iconName} sourceHash ${icon.sourceHash} does not match sha256(svg)[:8] ${digest.slice(0, 8)}`);
    }
    svgs.set(icon.iconName, svg);
  }
  for (const iconName of embedded.keys()) {
    if (!seen.has(iconName)) throw new Error(`icons zip manifest is missing embedded icon ${iconName}`);
  }
  for (const [iconName, embeddedIcon] of embedded) {
    const packIcon = manifest.icons.find((icon) => icon.iconName === iconName);
    if (!packIcon) throw new Error(`icons zip manifest is missing embedded icon ${iconName}`);
    if (packIcon.kind !== embeddedIcon.kind || packIcon.ink !== embeddedIcon.ink) throw new Error(`icons pack icon ${iconName} kind/ink differs from the embedded manifest`);
    if (packIcon.displayName !== embeddedIcon.displayName) throw new Error(`icons pack icon ${iconName} displayName differs from the embedded manifest`);
    if (JSON.stringify(packIcon.vendorIds) !== JSON.stringify(embeddedIcon.vendorIds)) throw new Error(`icons pack icon ${iconName} vendorIds differ from the embedded manifest`);
  }
  for (const name of entries.keys()) {
    if (!expectedEntries.has(name)) throw new Error(`icons zip: unexpected entry ${name}`);
  }
  for (const name of expectedEntries) {
    if (!entries.has(name)) throw new Error(`icons zip: missing entry ${name}`);
  }
  return { manifest, manifestBytes, svgs, entries };
}

export function normalizedIconSvg(rawSvg, title, ink) {
  const source = rawSvg
    .replace(/<\?xml[^>]*\?>/g, "")
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<script[\s\S]*?<\/script>/gi, "")
    .replace(/<foreignObject[\s\S]*?<\/foreignObject>/gi, "")
    .trim();
  if (!source.startsWith("<svg") || !source.endsWith("</svg>")) throw new Error("icon SVG must be a single <svg> document");
  if (/\son[a-z]+\s*=/i.test(source) || /\bhref\s*=/i.test(source) || /<image[\s>]/i.test(source)) {
    throw new Error("icon SVG carries unsafe attributes or embedded resources");
  }
  let out = source;
  if (ink) {
    if (!out.includes("currentColor")) throw new Error("mono icon SVG must declare currentColor");
    out = out.replaceAll("currentColor", ink);
  }
  if (!/\sviewBox="0 0 24 24"/.test(out)) throw new Error("icon SVG must use the 24px viewBox");
  if (!/\sheight="/.test(out)) out = out.replace(/^<svg\b/, "<svg height=\"24\"");
  if (!/\swidth="/.test(out)) out = out.replace(/^<svg\b/, "<svg width=\"24\"");
  if (!out.includes("<title>")) {
    const escaped = title.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
    out = out.replace(/^(<svg\b[^>]*>)/, `$1<title>${escaped}</title>`);
  }
  return `${out}\n`;
}

/** The pack-derived bundled set: the 9 bundle-pinned brand marks followed by
 * every agent mark of the icon manifest, in manifest order. The generation
 * and the offline `--check` coverage rules both read this list. */
function expectedPackedMarks(iconsManifest) {
  const list = [];
  for (const mark of BUNDLED_BRAND_MARKS) {
    list.push({ iconName: mark.iconName, title: mark.title, kind: "brand" });
  }
  for (const icon of iconsManifest.icons || []) {
    if (!icon || icon.kind !== "agent") continue;
    list.push({ iconName: icon.iconName, title: icon.displayName, kind: "agent" });
  }
  return list;
}

/** Normalize one pack mark into its light/dark asset files. Mono marks get
 * LIGHT_INK/DARK_INK; brand-colour marks keep the vendor colours. */
function normalizedPackMark(icon, title) {
  const raw = icon.raw;
  if (!raw) throw new Error(`icons pack is missing the SVG for ${icon.iconName}`);
  const mono = icon.ink === "mono";
  const light = normalizedIconSvg(raw.toString("utf8"), title, mono ? LIGHT_INK : undefined);
  const out = [[`${icon.iconName}.svg`, Buffer.from(light)]];
  const files = [{ file: `${icon.iconName}.svg`, bytes: Buffer.byteLength(light), sha256: sha256(Buffer.from(light)) }];
  if (mono) {
    const dark = normalizedIconSvg(raw.toString("utf8"), title, DARK_INK);
    out.push([`${icon.iconName}-dark.svg`, Buffer.from(dark)]);
    files.push({ file: `${icon.iconName}-dark.svg`, bytes: Buffer.byteLength(dark), sha256: sha256(Buffer.from(dark)) });
  }
  return { files, out };
}

/** Build the bundled assets from the validated pack zip. The 9 existing
 * pack-derived brand assets are NEVER overwritten: the pack-normalized bytes
 * must equal the files already committed (a difference fails closed). The 25
 * agent marks are new files returned in `generated`. */
function buildBundledAssetsFromPack(iconsManifest, pack) {
  const byName = new Map((iconsManifest.icons || []).map((icon) => [icon.iconName, icon]));
  const packIcons = new Map(pack.manifest.icons.map((icon) => [icon.iconName, icon]));
  const assets = [];
  const generated = new Map();
  for (const mark of BUNDLED_BRAND_MARKS) {
    const icon = byName.get(mark.iconName);
    const packIcon = packIcons.get(mark.iconName);
    if (!icon || icon.kind !== "brand" || !packIcon) throw new Error(`bundled creator mark ${mark.iconName} is missing from the icon pack`);
    const { files, out } = normalizedPackMark({ iconName: icon.iconName, ink: icon.ink, raw: pack.svgs.get(icon.iconName) }, mark.title);
    if (EXISTING_BRAND_MARK_SET.has(mark.iconName)) {
      for (const [name, bytes] of out) {
        const path = join(ROOT, LOGO_DIR_REL, name);
        if (!existsSync(path)) throw new Error(`existing bundled brand asset ${LOGO_DIR_REL}/${name} is missing; the pack never regenerates it`);
        const existing = readFileSync(path);
        if (!existing.equals(bytes)) throw new Error(`pack-normalized ${name} differs from the existing bundled brand asset ${LOGO_DIR_REL}/${name} (refusing to overwrite)`);
      }
    } else {
      for (const [name, bytes] of out) generated.set(name, bytes);
    }
    assets.push({ iconName: mark.iconName, title: mark.title, sourceSha256: icon.sourceSha256, license: "MIT", files });
  }
  const brandKeys = new Set([...LEGACY_BRAND_MARKS, ...BUNDLED_BRAND_MARKS.map((mark) => mark.iconName)]);
  for (const icon of iconsManifest.icons || []) {
    if (!icon || icon.kind !== "agent") continue;
    if (brandKeys.has(icon.iconName)) throw new Error(`agent mark ${icon.iconName} collides with an existing brand asset key`);
    const { files, out } = normalizedPackMark({ iconName: icon.iconName, ink: icon.ink, raw: pack.svgs.get(icon.iconName) }, icon.displayName);
    for (const [name, bytes] of out) generated.set(name, bytes);
    assets.push({ iconName: icon.iconName, title: icon.displayName, sourceSha256: icon.sourceSha256, license: "MIT", files });
  }
  return { assets, generated };
}

/** Offline coverage rule for `--check`: the committed manifest's bundledAssets
 * MUST be exactly the 10 bundle-pinned brand marks + all agent marks, and the
 * legacyAssets MUST be the six pre-pack brand marks with the pinned file
 * provenance; together they cover all 41 icon-manifest entries exactly once.
 * File bytes/sha256 are verified against the files separately (main). */
function validateBundledCoverage(bundledAssets, legacyAssets, iconsManifest) {
  const expected = expectedPackedMarks(iconsManifest);
  if (!Array.isArray(bundledAssets) || bundledAssets.length !== expected.length) {
    throw new Error(`icons.bundledAssets has ${Array.isArray(bundledAssets) ? bundledAssets.length : "no"} entries, want ${expected.length} (10 bundle-pinned brand + ${expected.length - BUNDLED_BRAND_MARKS.length} agent marks)`);
  }
  if (!Array.isArray(legacyAssets) || legacyAssets.length !== LEGACY_BRAND_ASSETS.length) {
    throw new Error(`icons.legacyAssets has ${Array.isArray(legacyAssets) ? legacyAssets.length : "no"} entries, want ${LEGACY_BRAND_ASSETS.length} (the pre-pack brand marks)`);
  }
  const byName = new Map();
  for (const asset of bundledAssets) {
    if (!asset || typeof asset.iconName !== "string") throw new Error("icons.bundledAssets has a malformed entry");
    if (byName.has(asset.iconName)) throw new Error(`icons.bundledAssets has duplicate ${asset.iconName}`);
    byName.set(asset.iconName, asset);
  }
  const byIcon = new Map((iconsManifest.icons || []).map((icon) => [icon.iconName, icon]));
  const expectedNames = new Set();
  for (const mark of expected) {
    expectedNames.add(mark.iconName);
    const asset = byName.get(mark.iconName);
    if (!asset) throw new Error(`icons.bundledAssets is missing ${mark.iconName}`);
    const icon = byIcon.get(mark.iconName);
    if (!icon) throw new Error(`icons manifest is missing ${mark.iconName}`);
    if (asset.title !== mark.title) throw new Error(`icons.bundledAssets ${mark.iconName} title ${JSON.stringify(asset.title)} != ${JSON.stringify(mark.title)}`);
    if (asset.sourceSha256 !== icon.sourceSha256) throw new Error(`icons.bundledAssets ${mark.iconName} sourceSha256 differs from the icon manifest`);
    if (asset.license !== "MIT") throw new Error(`icons.bundledAssets ${mark.iconName} license is not MIT`);
    const mono = icon.ink === "mono";
    const wantFiles = mono ? [`${mark.iconName}.svg`, `${mark.iconName}-dark.svg`] : [`${mark.iconName}.svg`];
    if (!Array.isArray(asset.files) || asset.files.length !== wantFiles.length || asset.files.some((file, i) => file.file !== wantFiles[i])) {
      throw new Error(`icons.bundledAssets ${mark.iconName} files must be [${wantFiles.join(", ")}]`);
    }
  }
  for (const name of byName.keys()) {
    if (!expectedNames.has(name)) throw new Error(`icons.bundledAssets has unexpected ${name}`);
  }
  // Legacy brand marks: the pin is the script's own table, so tampering with
  // both the manifest entry and the file fails here.
  const legacyPins = new Map(LEGACY_BRAND_ASSETS.map((mark) => [mark.iconName, mark]));
  const legacySeen = new Set();
  for (const asset of legacyAssets) {
    if (!asset || typeof asset.iconName !== "string") throw new Error("icons.legacyAssets has a malformed entry");
    if (legacySeen.has(asset.iconName)) throw new Error(`icons.legacyAssets has duplicate ${asset.iconName}`);
    legacySeen.add(asset.iconName);
    const pin = legacyPins.get(asset.iconName);
    if (!pin) throw new Error(`icons.legacyAssets has unexpected ${asset.iconName}`);
    const icon = byIcon.get(asset.iconName);
    if (!icon || icon.kind !== "brand") throw new Error(`icons.legacyAssets ${asset.iconName} is not a brand entry of the icon manifest`);
    if (asset.title !== pin.title) throw new Error(`icons.legacyAssets ${asset.iconName} title ${JSON.stringify(asset.title)} != ${JSON.stringify(pin.title)}`);
    if (asset.sourceSha256 !== icon.sourceSha256) throw new Error(`icons.legacyAssets ${asset.iconName} sourceSha256 differs from the icon manifest`);
    if (asset.license !== "MIT") throw new Error(`icons.legacyAssets ${asset.iconName} license is not MIT`);
    if (asset.provenance !== LEGACY_BRAND_PROVENANCE) throw new Error(`icons.legacyAssets ${asset.iconName} provenance must be ${JSON.stringify(LEGACY_BRAND_PROVENANCE)}`);
    if (!Array.isArray(asset.files) || asset.files.length !== pin.files.length ||
        asset.files.some((file, i) => file.file !== pin.files[i].file || file.bytes !== pin.files[i].bytes || file.sha256 !== pin.files[i].sha256)) {
      throw new Error(`icons.legacyAssets ${asset.iconName} files differ from the pinned legacy brand asset`);
    }
  }
  for (const name of legacyPins.keys()) {
    if (!legacySeen.has(name)) throw new Error(`icons.legacyAssets is missing ${name}`);
  }
  // Every one of the 41 manifest entries is covered by exactly one of the two
  // sets (spec: every manifest entry has a bundled file whose sha256 matches).
  for (const icon of iconsManifest.icons || []) {
    const inBundled = byName.has(icon.iconName);
    const inLegacy = legacySeen.has(icon.iconName);
    if (inBundled && inLegacy) throw new Error(`icons manifest entry ${icon.iconName} is declared in both bundledAssets and legacyAssets`);
    if (!inBundled && !inLegacy) throw new Error(`icons manifest entry ${icon.iconName} has no bundled file (neither bundledAssets nor legacyAssets)`);
  }
}

function iconManifestSummary(manifest) {
  return {
    schemaVersion: String(manifest.schemaVersion),
    sourceVersion: typeof manifest.sourceVersion === "string" ? manifest.sourceVersion : "",
    license: typeof manifest.license === "string" ? manifest.license : "",
    brandIcons: brandIcons(manifest).length,
    agentIcons: agentIcons(manifest).length,
  };
}

// ---- manifest ---------------------------------------------------------------

function buildManifest({ csvBytes, columnsBytes, iconsBytes, commit, release, bundledAssets, legacyAssets, summary, iconsSummary }) {
  return {
    manifestVersion: MANIFEST_VERSION,
    source: {
      repository: SOURCE_REPOSITORY,
      commit,
      release,
      path: SOURCE_PATH,
      url: csvURL(commit),
      sha256: sha256(csvBytes),
      bytes: csvBytes.length,
      columns: {
        path: COLUMNS_PATH,
        url: columnsURL(commit),
        sha256: sha256(columnsBytes),
        bytes: columnsBytes.length,
      },
    },
    icons: {
      url: ICONS_URL,
      schemaVersion: iconsSummary.schemaVersion,
      sourceVersion: iconsSummary.sourceVersion,
      license: iconsSummary.license,
      sha256: sha256(iconsBytes),
      bytes: iconsBytes.length,
      brandIcons: iconsSummary.brandIcons,
      agentIcons: iconsSummary.agentIcons,
      // The models-json icon pack (issue #710) the bundled agent marks and the
      // 9 pack-derived brand marks were validated against. `--check` recomputes
      // this block from the script's pin and fails on any drift.
      pack: {
        name: ICONS_PACK_PIN.name,
        release: ICONS_PACK_PIN.release,
        url: ICONS_PACK_PIN.url,
        sha256: ICONS_PACK_PIN.sha256,
        bytes: ICONS_PACK_PIN.bytes,
        manifestSha256: ICONS_PACK_PIN.manifestSha256,
        manifestBytes: ICONS_PACK_PIN.manifestBytes,
      },
      bundledAssets,
      // The six pre-pack brand marks (openai/anthropic/google/deepseek/
      // moonshot/zhipu): their file hashes + provenance fill the remaining
      // manifest entries so `--check` covers all 41 (issue #710 review P2-1).
      legacyAssets,
    },
    artifact: {
      path: ARTIFACT_REL,
      sha256: "",
      bytes: 0,
    },
    catalog: summary,
    generatedBy: "scripts/sync-model-catalog.mjs",
  };
}

function renderManifest(manifest) {
  return `${JSON.stringify(manifest, null, 2)}\n`;
}

function validateManifestShape(manifest) {
  if (!manifest || manifest.manifestVersion !== MANIFEST_VERSION) throw new Error(`manifestVersion must be ${MANIFEST_VERSION}`);
  const source = manifest.source || {};
  if (source.repository !== SOURCE_REPOSITORY) throw new Error("source.repository is not the pinned catalog repo");
  if (!/^[0-9a-f]{40}$/.test(source.commit || "")) throw new Error("source.commit is not a 40-hex commit");
  if (source.path !== SOURCE_PATH) throw new Error(`source.path must be ${SOURCE_PATH}`);
  if (source.url !== csvURL(source.commit)) throw new Error("source.url does not name the pinned commit");
  if (!/^[0-9a-f]{64}$/.test(source.sha256 || "")) throw new Error("source.sha256 is not a sha256");
  if (!(source.bytes > 0)) throw new Error("source.bytes must be positive");
  const columns = source.columns || {};
  if (columns.path !== COLUMNS_PATH) throw new Error(`source.columns.path must be ${COLUMNS_PATH}`);
  if (columns.url !== columnsURL(source.commit)) throw new Error("source.columns.url does not name the pinned commit");
  if (!/^[0-9a-f]{64}$/.test(columns.sha256 || "")) throw new Error("source.columns.sha256 is not a sha256");
  if (!(columns.bytes > 0)) throw new Error("source.columns.bytes must be positive");
  const icons = manifest.icons || {};
  if (icons.url !== ICONS_URL) throw new Error("icons.url is not the pinned icon service manifest");
  if (!/^[0-9a-f]{64}$/.test(icons.sha256 || "")) throw new Error("icons.sha256 is not a sha256");
  if (!(icons.bytes > 0)) throw new Error("icons.bytes must be positive");
  if (!Array.isArray(icons.bundledAssets)) throw new Error("icons.bundledAssets must be an array");
  if (!Array.isArray(icons.legacyAssets)) throw new Error("icons.legacyAssets must be an array");
  if (!(icons.agentIcons > 0)) throw new Error("icons.agentIcons must be positive");
  const pack = icons.pack || {};
  if (pack.name !== ICONS_PACK_PIN.name) throw new Error(`icons.pack.name must be ${ICONS_PACK_PIN.name}`);
  if (pack.release !== ICONS_PACK_PIN.release) throw new Error(`icons.pack.release must be ${ICONS_PACK_PIN.release}`);
  if (pack.url !== ICONS_PACK_PIN.url) throw new Error("icons.pack.url is not the pinned pack release URL");
  if (!/^[0-9a-f]{64}$/.test(pack.sha256 || "")) throw new Error("icons.pack.sha256 is not a sha256");
  if (!(pack.bytes > 0)) throw new Error("icons.pack.bytes must be positive");
  if (!/^[0-9a-f]{64}$/.test(pack.manifestSha256 || "")) throw new Error("icons.pack.manifestSha256 is not a sha256");
  if (!(pack.manifestBytes > 0)) throw new Error("icons.pack.manifestBytes must be positive");
  const artifact = manifest.artifact || {};
  if (artifact.path !== ARTIFACT_REL) throw new Error(`artifact.path must be ${ARTIFACT_REL}`);
  if (!/^[0-9a-f]{64}$/.test(artifact.sha256 || "")) throw new Error("artifact.sha256 is not a sha256");
  if (!(artifact.bytes > 0)) throw new Error("artifact.bytes must be positive");
  const catalog = manifest.catalog || {};
  if (!(catalog.rows > 0) || !(catalog.columns > 0) || !(catalog.providers > 0)) throw new Error("catalog counts must be positive");
  if (!Array.isArray(catalog.kinds) || catalog.kinds.length !== KINDS.length || catalog.kinds.some((row, i) => row.kind !== KINDS[i] || !(row.count > 0))) {
    throw new Error("catalog.kinds must list the seven kinds in canonical order");
  }
  return manifest;
}

function verifyManifestCounts(text) {
  const contract = JSON.parse(text);
  if (contract.sidecarVersion !== "1") throw new Error(`columns sidecarVersion must be "1", got ${JSON.stringify(contract.sidecarVersion)}`);
  if (!Array.isArray(contract.appliesTo) || !contract.appliesTo.includes("models.csv")) throw new Error("columns sidecar must apply to models.csv");
  const dialect = contract.dialect || {};
  const want = { rfc4180: true, encoding: "UTF-8", header: true, delimiter: ",", quote: "\"", quoteEscaping: "double-quote", lineEnding: "CRLF" };
  for (const [key, value] of Object.entries(want)) {
    if (dialect[key] !== value) throw new Error(`columns sidecar dialect.${key} must be ${JSON.stringify(value)}`);
  }
  return contract;
}

// ---- main -------------------------------------------------------------------

async function loadSources(args, manifest) {
  const zipPath = args.iconsZip || process.env.KEEL_MODELS_ICONS_ZIP || "";
  if (args.source || process.env.KEEL_MODELS_CSV_SOURCE) {
    const sourcePath = args.source || process.env.KEEL_MODELS_CSV_SOURCE;
    const csvPath = resolve(sourcePath);
    const columnsPath = args.columnsSource || process.env.KEEL_MODELS_COLUMNS_SOURCE;
    const iconsPath = args.iconsSource || process.env.KEEL_MODELS_ICONS_SOURCE;
    if (!columnsPath || !iconsPath) throw new Error("--source needs --columns-source and --icons-source (or KEEL_MODELS_*_SOURCE env)");
    const csvBytes = readFileSync(csvPath);
    const columnsBytes = readFileSync(resolve(columnsPath));
    const iconsBytes = readFileSync(resolve(iconsPath));
    const iconsManifest = JSON.parse(iconsBytes.toString("utf8"));
    let pack;
    if (zipPath) {
      const zipBytes = readFileSync(resolve(zipPath));
      pack = validateIconsPackZip(zipBytes, iconsManifest);
      if (sha256(zipBytes) !== ICONS_PACK_PIN.sha256) throw new Error(`icons zip sha256 ${sha256(zipBytes)} does not match the pinned pack ${ICONS_PACK_PIN.sha256}`);
      if (sha256(pack.manifestBytes) !== ICONS_PACK_PIN.manifestSha256) throw new Error(`icons zip manifest sha256 ${sha256(pack.manifestBytes)} does not match the pinned pack ${ICONS_PACK_PIN.manifestSha256}`);
      if (pack.manifestBytes.length !== ICONS_PACK_PIN.manifestBytes) throw new Error("icons zip manifest bytes do not match the pinned pack");
    }
    return { csvBytes, columnsBytes, iconsBytes, iconsManifest, pack, offline: true, origin: sourcePath };
  }
  // An explicit `--icons-zip <path>` is ALWAYS consumed (issue #710 review
  // P2-2): with a committed manifest it rebuilds the pack-derived assets from
  // that local zip against the pinned artifact CSV (never a silent no-op), and
  // a missing path fails here with exit 1.
  if (zipPath && manifest && !args.repin) {
    if (args.check) throw new Error("--check is offline and validates the committed tree; do not pass --icons-zip");
    const artifactPath = join(ROOT, ARTIFACT_REL);
    if (!existsSync(artifactPath)) throw new Error(`missing ${ARTIFACT_REL}`);
    const artifact = readFileSync(artifactPath);
    if (artifact.length !== manifest.artifact.bytes || sha256(artifact) !== manifest.artifact.sha256) {
      throw new Error(`${ARTIFACT_REL} differs from the pinned artifact (run node scripts/sync-model-catalog.mjs)`);
    }
    let csvBytes;
    try {
      csvBytes = gunzipSync(artifact);
    } catch (error) {
      throw new Error(`${ARTIFACT_REL} is not a valid gzip artifact: ${error.message}`);
    }
    const columnsBytes = readFileSync(join(ROOT, COLUMNS_REL));
    const iconsBytes = readFileSync(join(ROOT, ICONS_REL));
    const iconsManifest = JSON.parse(iconsBytes.toString("utf8"));
    const zipBytes = readFileSync(resolve(zipPath));
    if (sha256(zipBytes) !== ICONS_PACK_PIN.sha256) throw new Error(`icons zip sha256 ${sha256(zipBytes)} does not match the pinned pack ${ICONS_PACK_PIN.sha256}`);
    const pack = validateIconsPackZip(zipBytes, iconsManifest);
    if (sha256(pack.manifestBytes) !== ICONS_PACK_PIN.manifestSha256) throw new Error(`icons zip manifest sha256 ${sha256(pack.manifestBytes)} does not match the pinned pack ${ICONS_PACK_PIN.manifestSha256}`);
    if (pack.manifestBytes.length !== ICONS_PACK_PIN.manifestBytes) throw new Error("icons zip manifest bytes do not match the pinned pack");
    return { csvBytes, columnsBytes, iconsBytes, iconsManifest, pack, offline: true, origin: zipPath };
  }
  if (args.check || (manifest && !args.repin)) {
    const artifactPath = join(ROOT, ARTIFACT_REL);
    if (!existsSync(artifactPath)) throw new Error(`missing ${ARTIFACT_REL}`);
    const artifact = readFileSync(artifactPath);
    if (artifact.length !== manifest.artifact.bytes || sha256(artifact) !== manifest.artifact.sha256) {
      throw new Error(`${ARTIFACT_REL} differs from the pinned artifact (run node scripts/sync-model-catalog.mjs)`);
    }
    let csvBytes;
    try {
      csvBytes = gunzipSync(artifact);
    } catch (error) {
      throw new Error(`${ARTIFACT_REL} is not a valid gzip artifact: ${error.message}`);
    }
    const columnsBytes = readFileSync(join(ROOT, COLUMNS_REL));
    const iconsBytes = readFileSync(join(ROOT, ICONS_REL));
    return { csvBytes, columnsBytes, iconsBytes, iconsManifest: JSON.parse(iconsBytes.toString("utf8")), offline: true, origin: "artifact" };
  }
  const commit = args.commit || DEFAULT_COMMIT;
  const release = args.release || DEFAULT_RELEASE;
  const csvBytes = await fetchBytes(csvURL(commit));
  const columnsBytes = await fetchBytes(columnsURL(commit));
  const iconsBytes = await fetchBytes(ICONS_URL);
  const iconsManifest = JSON.parse(iconsBytes.toString("utf8"));
  let pack;
  let zipBytes;
  if (zipPath) {
    zipBytes = readFileSync(resolve(zipPath));
  } else {
    zipBytes = await fetchBytes(ICONS_PACK_PIN.url);
  }
  if (sha256(zipBytes) !== ICONS_PACK_PIN.sha256) throw new Error(`icons zip sha256 ${sha256(zipBytes)} does not match the pinned pack ${ICONS_PACK_PIN.sha256}`);
  pack = validateIconsPackZip(zipBytes, iconsManifest);
  if (sha256(pack.manifestBytes) !== ICONS_PACK_PIN.manifestSha256) throw new Error(`icons zip manifest sha256 ${sha256(pack.manifestBytes)} does not match the pinned pack ${ICONS_PACK_PIN.manifestSha256}`);
  return { csvBytes, columnsBytes, iconsBytes, iconsManifest, pack, offline: false, origin: csvURL(commit), commit, release };
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  if (args.help) {
    process.stdout.write("Usage: node scripts/sync-model-catalog.mjs [--check] [--root <dir>] [--source <csv> --columns-source <json> --icons-source <json> --icons-zip <icons-svg.zip>] [--icons-zip <path>] [--repin --commit <sha> --release <tag>]\n");
    return 0;
  }
  const manifest = readManifest();
  const commit = args.commit || manifest?.source?.commit || DEFAULT_COMMIT;
  const release = args.release || manifest?.source?.release || DEFAULT_RELEASE;
  if (manifest && !args.repin && manifest.source.commit !== commit) {
    throw new Error(`manifest pins commit ${manifest.source.commit}, but this script pins ${commit}; pass --repin --commit <sha> --release <tag> to move the pin`);
  }
  if (args.check && args.source) throw new Error("--check is offline; do not pass --source");
  if (args.check && (args.iconsZip || process.env.KEEL_MODELS_ICONS_ZIP)) throw new Error("--check is offline; do not pass --icons-zip");
  if (args.repin && args.check) throw new Error("--check cannot be combined with --repin");
  if (args.repin && !args.source && !args.commit) throw new Error("--repin needs --commit <sha> (and --release <tag>)");

  let loaded;
  try {
    loaded = await loadSources(args, manifest);
  } catch (error) {
    console.error(`sync-model-catalog: ${error.message}`);
    console.error("sync-model-catalog: pass --source/--columns-source/--icons-source/--icons-zip for an offline build");
    return 1;
  }
  const { csvBytes, columnsBytes, iconsBytes, iconsManifest, pack } = loaded;

  if (manifest && !args.repin && !args.source) {
    if (sha256(csvBytes) !== manifest.source.sha256) throw new Error(`decompressed CSV sha256 ${sha256(csvBytes)} does not match manifest ${manifest.source.sha256}`);
    if (csvBytes.length !== manifest.source.bytes) throw new Error(`decompressed CSV bytes ${csvBytes.length} do not match manifest ${manifest.source.bytes}`);
    if (sha256(columnsBytes) !== manifest.source.columns.sha256 || columnsBytes.length !== manifest.source.columns.bytes) {
      throw new Error(`${COLUMNS_REL} differs from the pinned contract (run node scripts/sync-model-catalog.mjs)`);
    }
    if (sha256(iconsBytes) !== manifest.icons.sha256 || iconsBytes.length !== manifest.icons.bytes) {
      throw new Error(`${ICONS_REL} differs from the pinned icon manifest (run node scripts/sync-model-catalog.mjs)`);
    }
  }

  const contract = verifyManifestCounts(columnsBytes.toString("utf8"));
  const summary = catalogSummary(csvBytes, columnsBytes.toString("utf8"));
  if (manifest && !args.repin && !args.source) {
    const want = manifest.catalog;
    if (summary.rows !== want.rows || summary.columns !== want.columns || summary.providers !== want.providers ||
        JSON.stringify(summary.kinds) !== JSON.stringify(want.kinds)) {
      throw new Error("models.csv summary does not match the manifest counts");
    }
  }
  const iconsSummary = iconManifestSummary(iconsManifest);
  const iconsModule = Buffer.from(renderIconsModule(iconsManifest));

  let bundledAssets;
  let legacyAssets;
  let generatedAssetBytes = new Map();
  if (args.check || (manifest && !args.repin && !args.source && !pack)) {
    bundledAssets = manifest.icons.bundledAssets;
    legacyAssets = manifest.icons.legacyAssets;
    validateBundledCoverage(bundledAssets, legacyAssets, iconsManifest);
    // The pack provenance block is recomputed from the script's pin below;
    // a manifest carrying a different release/zip digest fails here too.
    const packProvenance = manifest.icons.pack || {};
    if (packProvenance.release !== ICONS_PACK_PIN.release || packProvenance.sha256 !== ICONS_PACK_PIN.sha256 ||
        packProvenance.bytes !== ICONS_PACK_PIN.bytes || packProvenance.manifestSha256 !== ICONS_PACK_PIN.manifestSha256 ||
        packProvenance.manifestBytes !== ICONS_PACK_PIN.manifestBytes) {
      throw new Error("icons.pack provenance differs from the pinned icon pack (run node scripts/sync-model-catalog.mjs --icons-zip <path>)");
    }
    for (const asset of [...bundledAssets, ...legacyAssets]) {
      const icon = (iconsManifest.icons || []).find((row) => row.iconName === asset.iconName);
      if (!icon) throw new Error(`manifest bundles mark ${asset.iconName} missing from the icon manifest`);
      if (asset.sourceSha256 !== icon.sourceSha256) throw new Error(`bundled mark ${asset.iconName} sourceSha256 differs from the icon manifest`);
      if (asset.license !== "MIT") throw new Error(`bundled mark ${asset.iconName} license is not MIT`);
      for (const file of asset.files) {
        const path = join(ROOT, LOGO_DIR_REL, file.file);
        if (!existsSync(path)) throw new Error(`missing ${LOGO_DIR_REL}/${file.file}`);
        const bytes = readFileSync(path);
        if (bytes.length !== file.bytes || sha256(bytes) !== file.sha256) throw new Error(`${LOGO_DIR_REL}/${file.file} differs from the bundled mark`);
      }
    }
  } else {
    if (!pack) {
      throw new Error("the icon pack zip is required: pass --icons-zip <models-json-icons-svg.zip> (or KEEL_MODELS_ICONS_ZIP)");
    }
    const built = buildBundledAssetsFromPack(iconsManifest, pack);
    bundledAssets = built.assets;
    legacyAssets = LEGACY_BRAND_ASSETS.map((mark) => ({
      iconName: mark.iconName,
      title: mark.title,
      sourceSha256: (iconsManifest.icons || []).find((icon) => icon.iconName === mark.iconName)?.sourceSha256 ?? "",
      license: "MIT",
      provenance: LEGACY_BRAND_PROVENANCE,
      files: mark.files.map((file) => ({ ...file })),
    }));
    generatedAssetBytes = built.generated;
  }

  const artifactBytes = gzipDeterministic(csvBytes);
  const manifestDoc = buildManifest({
    csvBytes, columnsBytes, iconsBytes, commit, release, bundledAssets, legacyAssets, summary, iconsSummary,
  });
  manifestDoc.artifact.sha256 = sha256(artifactBytes);
  manifestDoc.artifact.bytes = artifactBytes.length;
  const manifestText = Buffer.from(renderManifest(validateManifestShape(manifestDoc)));

  if (args.check) {
    const expected = {
      artifact: artifactBytes,
      columns: columnsBytes,
      icons: iconsBytes,
      manifest: manifestText,
      iconsModule,
      assets: [...bundledAssets, ...legacyAssets].map((asset) => ({ files: asset.files })),
    };
    const problems = [];
    for (const [rel, bytes] of [[ARTIFACT_REL, expected.artifact], [COLUMNS_REL, expected.columns], [ICONS_REL, expected.icons], [MANIFEST_REL, expected.manifest], [ICONS_MODULE_REL, expected.iconsModule]]) {
      const path = join(ROOT, rel);
      if (!existsSync(path)) { problems.push(`missing ${rel}`); continue; }
      if (!readFileSync(path).equals(bytes)) problems.push(`${rel} differs from the generated file (run node scripts/sync-model-catalog.mjs)`);
    }
    if (readFileSync(join(ROOT, MANIFEST_REL), "utf8") !== manifestText.toString("utf8")) {
      if (!problems.some((problem) => problem.includes(MANIFEST_REL))) problems.push(`${MANIFEST_REL} differs from the generated manifest (run node scripts/sync-model-catalog.mjs)`);
    }
    if (problems.length > 0) {
      console.error("sync-model-catalog: stale working tree:");
      for (const problem of problems) console.error("  - " + problem);
      console.error("sync-model-catalog: fix: node scripts/sync-model-catalog.mjs [--source <csv> ...]");
      return 1;
    }
    console.log(`sync-model-catalog: current (${summary.providers} providers / ${summary.rows} rows / ${summary.columns} columns / ${iconsSummary.brandIcons} brand + ${iconsSummary.agentIcons} agent icons; source ${sha256(csvBytes).slice(0, 12)}…, artifact ${sha256(artifactBytes).slice(0, 12)}…; verified offline)`);
    return 0;
  }

  // A pin move or local source must not silently replace a different commit.
  if (manifest && !args.repin && !args.source && manifest.source.sha256 !== sha256(csvBytes)) {
    throw new Error("source sha256 does not match the pinned manifest");
  }
  mkdirSync(CATALOG_DIR, { recursive: true });
  mkdirSync(join(ROOT, LOGO_DIR_REL), { recursive: true });
  mkdirSync(join(ROOT, "web", "src", "data"), { recursive: true });
  writeFileSync(join(ROOT, ARTIFACT_REL), artifactBytes);
  writeFileSync(join(ROOT, COLUMNS_REL), columnsBytes);
  writeFileSync(join(ROOT, ICONS_REL), iconsBytes);
  writeFileSync(join(ROOT, MANIFEST_REL), manifestText);
  writeFileSync(join(ROOT, ICONS_MODULE_REL), iconsModule);
  for (const [file, bytes] of generatedAssetBytes) writeFileSync(join(ROOT, LOGO_DIR_REL, file), bytes);
  console.log(`sync-model-catalog: wrote ${ARTIFACT_REL} (${artifactBytes.length} bytes, sha256 ${manifestDoc.artifact.sha256}) for ${summary.providers} providers / ${summary.rows} rows / ${summary.columns} columns / ${iconsSummary.brandIcons} brand + ${iconsSummary.agentIcons} agent icons from commit ${commit} (${release})`);
  return 0;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().then(
    (code) => { process.exitCode = code; },
    (error) => {
      console.error("sync-model-catalog: " + (error && error.message ? error.message : error));
      process.exitCode = 1;
    },
  );
}
