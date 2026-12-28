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
//   node scripts/sync-model-catalog.mjs --source <models.csv> --columns-source <columns.json> --icons-source <manifest.json> [--assets-dir <raw-svg-dir>]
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
import { deflateRawSync, gunzipSync } from "node:zlib";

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

// Creator marks the manifest publishes that Keel did not already bundle.
// Existing marks (openai/anthropic/deepseek/google/moonshot/zhipu/alibaba) keep
// their current normalized light/dark assets; only the missing creator marks
// are generated from the models-json icon service.
const BUNDLED_MARKS = [
  { iconName: "bytedance", title: "ByteDance" },
  { iconName: "cohere", title: "Cohere" },
  { iconName: "meta", title: "Meta" },
  { iconName: "minimax", title: "MiniMax" },
  { iconName: "mistral", title: "Mistral" },
  { iconName: "perplexity", title: "Perplexity" },
  { iconName: "stepfun", title: "StepFun" },
  { iconName: "tencent", title: "Tencent" },
  { iconName: "xai", title: "xAI" },
];
const LIGHT_INK = "#404040";
const DARK_INK = "#d4d4d4";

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
  const args = { check: false, repin: false, source: "", columnsSource: "", iconsSource: "", assetsDir: "", commit: "", release: "", root: "", help: false };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--check") args.check = true;
    else if (arg === "--repin") args.repin = true;
    else if (arg === "--help" || arg === "-h") args.help = true;
    else if (arg === "--root") { i += 1; args.root = required(argv, i, arg); }
    else if (["--source", "--columns-source", "--icons-source", "--assets-dir", "--commit", "--release"].includes(arg)) {
      i += 1;
      const value = required(argv, i, arg);
      if (arg === "--source") args.source = value;
      else if (arg === "--columns-source") args.columnsSource = value;
      else if (arg === "--icons-source") args.iconsSource = value;
      else if (arg === "--assets-dir") args.assetsDir = value;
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

function buildBundledAssets(manifest, rawSvgs) {
  const brandByIcon = new Map(brandIcons(manifest).map((entry) => [entry.iconName, entry]));
  const icons = new Map((manifest.icons || []).filter((icon) => icon.kind === "brand").map((icon) => [icon.iconName, icon]));
  const assets = [];
  for (const mark of BUNDLED_MARKS) {
    const brand = brandByIcon.get(mark.iconName);
    const icon = icons.get(mark.iconName);
    if (!brand || !icon) throw new Error(`bundled creator mark ${mark.iconName} is missing from the icon manifest`);
    const raw = rawSvgs[mark.iconName];
    if (!raw) throw new Error(`raw SVG for ${mark.iconName} is required`);
    if (sha256(raw) !== icon.sourceSha256) throw new Error(`icon ${mark.iconName} source SVG sha256 does not match the manifest`);
    const mono = icon.ink === "mono";
    const light = normalizedIconSvg(raw.toString("utf8"), mark.title, mono ? LIGHT_INK : undefined);
    const files = [{ file: `${mark.iconName}.svg`, bytes: Buffer.byteLength(light), sha256: sha256(Buffer.from(light)) }];
    if (mono) {
      const dark = normalizedIconSvg(raw.toString("utf8"), mark.title, DARK_INK);
      files.push({ file: `${mark.iconName}-dark.svg`, bytes: Buffer.byteLength(dark), sha256: sha256(Buffer.from(dark)) });
    }
    assets.push({ iconName: mark.iconName, title: mark.title, sourceSha256: icon.sourceSha256, license: "MIT", files });
  }
  return assets;
}

function iconManifestSummary(manifest) {
  return {
    schemaVersion: String(manifest.schemaVersion),
    sourceVersion: typeof manifest.sourceVersion === "string" ? manifest.sourceVersion : "",
    license: typeof manifest.license === "string" ? manifest.license : "",
    brandIcons: brandIcons(manifest).length,
  };
}

// ---- manifest ---------------------------------------------------------------

function buildManifest({ csvBytes, columnsBytes, iconsBytes, commit, release, bundledAssets, summary, iconsSummary }) {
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
      bundledAssets,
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
    const assetsDir = args.assetsDir || process.env.KEEL_MODELS_ASSETS_DIR;
    const rawSvgs = {};
    if (assetsDir) {
      for (const mark of BUNDLED_MARKS) {
        const file = join(resolve(assetsDir), `${mark.iconName}.svg`);
        rawSvgs[mark.iconName] = readFileSync(file);
      }
    }
    return { csvBytes, columnsBytes, iconsBytes, iconsManifest, rawSvgs, offline: true, origin: sourcePath };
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
  const rawSvgs = {};
  for (const mark of BUNDLED_MARKS) {
    rawSvgs[mark.iconName] = await fetchBytes(`https://models.jixoai.com/icons/${mark.iconName}/vector.svg`);
  }
  return { csvBytes, columnsBytes, iconsBytes, iconsManifest, rawSvgs, offline: false, origin: csvURL(commit), commit, release };
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  if (args.help) {
    process.stdout.write("Usage: node scripts/sync-model-catalog.mjs [--check] [--root <dir>] [--source <csv> --columns-source <json> --icons-source <json>] [--repin --commit <sha> --release <tag>]\n");
    return 0;
  }
  const manifest = readManifest();
  const commit = args.commit || manifest?.source?.commit || DEFAULT_COMMIT;
  const release = args.release || manifest?.source?.release || DEFAULT_RELEASE;
  if (manifest && !args.repin && manifest.source.commit !== commit) {
    throw new Error(`manifest pins commit ${manifest.source.commit}, but this script pins ${commit}; pass --repin --commit <sha> --release <tag> to move the pin`);
  }
  if (args.check && args.source) throw new Error("--check is offline; do not pass --source");
  if (args.repin && args.check) throw new Error("--check cannot be combined with --repin");
  if (args.repin && !args.source && !args.commit) throw new Error("--repin needs --commit <sha> (and --release <tag>)");

  let loaded;
  try {
    loaded = await loadSources(args, manifest);
  } catch (error) {
    console.error(`sync-model-catalog: ${error.message}`);
    console.error("sync-model-catalog: pass --source/--columns-source/--icons-source for an offline build");
    return 1;
  }
  const { csvBytes, columnsBytes, iconsBytes, iconsManifest, rawSvgs } = loaded;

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
  let generatedAssetBytes = new Map();
  if (args.check || (manifest && !args.repin && !args.source)) {
    bundledAssets = manifest.icons.bundledAssets;
    for (const asset of bundledAssets) {
      const icon = (iconsManifest.icons || []).find((row) => row.iconName === asset.iconName && row.kind === "brand");
      if (!icon) throw new Error(`manifest bundles creator mark ${asset.iconName} missing from the icon manifest`);
      if (asset.sourceSha256 !== icon.sourceSha256) throw new Error(`bundled creator mark ${asset.iconName} sourceSha256 differs from the icon manifest`);
      for (const file of asset.files) {
        const path = join(ROOT, LOGO_DIR_REL, file.file);
        if (!existsSync(path)) throw new Error(`missing ${LOGO_DIR_REL}/${file.file}`);
        const bytes = readFileSync(path);
        if (bytes.length !== file.bytes || sha256(bytes) !== file.sha256) throw new Error(`${LOGO_DIR_REL}/${file.file} differs from the bundled creator mark`);
      }
    }
  } else {
    bundledAssets = buildBundledAssets(iconsManifest, rawSvgs);
    for (const asset of bundledAssets) {
      const mark = BUNDLED_MARKS.find((item) => item.iconName === asset.iconName);
      const raw = rawSvgs[mark.iconName].toString("utf8");
      const mono = asset.files.length > 1;
      generatedAssetBytes.set(`${asset.iconName}.svg`, Buffer.from(normalizedIconSvg(raw, mark.title, mono ? LIGHT_INK : undefined)));
      if (mono) generatedAssetBytes.set(`${asset.iconName}-dark.svg`, Buffer.from(normalizedIconSvg(raw, mark.title, DARK_INK)));
    }
  }

  const artifactBytes = gzipDeterministic(csvBytes);
  const manifestDoc = buildManifest({
    csvBytes, columnsBytes, iconsBytes, commit, release, bundledAssets, summary, iconsSummary,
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
      assets: bundledAssets.map((asset) => ({ files: asset.files })),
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
    console.log(`sync-model-catalog: current (${summary.providers} providers / ${summary.rows} rows / ${summary.columns} columns / ${iconsSummary.brandIcons} brand icons; source ${sha256(csvBytes).slice(0, 12)}…, artifact ${sha256(artifactBytes).slice(0, 12)}…; verified offline)`);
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
  console.log(`sync-model-catalog: wrote ${ARTIFACT_REL} (${artifactBytes.length} bytes, sha256 ${manifestDoc.artifact.sha256}) for ${summary.providers} providers / ${summary.rows} rows / ${summary.columns} columns / ${iconsSummary.brandIcons} brand icons from commit ${commit} (${release})`);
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
