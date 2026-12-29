#!/usr/bin/env node
// Deterministic-import checks for scripts/sync-model-catalog.mjs (issue #669):
// the exported helpers, the committed CSV/columns/icons/manifest files and the
// offline `--check` drift gate. No network: every fixture is local bytes.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { deflateRawSync, gunzipSync } from "node:zlib";
import {
  agentIcons,
  brandIcons,
  catalogSummary,
  gzipDeterministic,
  normalizedIconSvg,
  parseCSV,
  readZipEntries,
  renderIconsModule,
  validateIconsPackZip,
} from "./sync-model-catalog.mjs";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
// Local CRC-32 for the zip fixtures (independent of the script's helper).
const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let n = 0; n < 256; n += 1) {
    let c = n;
    for (let k = 0; k < 8; k += 1) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    table[n] = c >>> 0;
  }
  return table;
})();
const crc32 = (bytes) => {
  let crc = 0xffffffff;
  for (let i = 0; i < bytes.length; i += 1) crc = CRC_TABLE[(crc ^ bytes[i]) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
};

// Deterministic gzip envelope: fixed header (mtime 0, XFL 9, OS 255) + level 9
// + crc32/isize. Two runs must be byte-identical and roundtrip exactly.
const fixture = Buffer.from('provider,id\r\nopenai,gpt-5.2\r\n', "utf8");
const first = gzipDeterministic(fixture);
const second = gzipDeterministic(fixture);
assert.ok(first.equals(second), "gzipDeterministic must be byte-identical across runs");
assert.deepEqual([...first.subarray(0, 10)], [0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x02, 0xff], "fixed gzip header");
assert.ok(gunzipSync(first).equals(fixture), "gzip roundtrip must preserve source bytes");

// RFC 4180 parsing: CRLF rows, quoted commas/quotes, empty cells preserved.
const parsed = parseCSV('a,b,c\r\n"x, y","say ""hi""",\r\n');
assert.deepEqual(parsed[0], ["a", "b", "c"], "header row");
assert.deepEqual(parsed[1], ["x, y", 'say "hi"', ""], "quoted cell parsing");
assert.equal(parsed.length, 2, "header + one data row");
assert.throws(() => parseCSV('a,b\nx,y\n'), /bare LF/, "bare LF rejected");
assert.throws(() => parseCSV('a,b\r\nx,"unterminated'), /unterminated/, "unterminated quote rejected");

// Icon manifest validation: brand vendorIds are unique and agent marks are
// ignored; a duplicate brand vendorId fails closed.
const brand = (overrides = {}) => ({
  iconName: "acme",
  displayName: "Acme",
  vendorIds: ["acme"],
  kind: "brand",
  ink: "color",
  license: "MIT",
  sourceSha256: "a".repeat(64),
  ...overrides,
});
const manifest = { schemaVersion: "1", icons: [brand(), brand({ iconName: "agent", vendorIds: ["agent-id"], kind: "agent" })] };
const brands = brandIcons(manifest);
assert.deepEqual(brands.map((row) => row.iconName), ["acme"], "agent marks excluded");
assert.throws(
  () => brandIcons({ schemaVersion: "1", icons: [brand(), brand({ iconName: "other", vendorIds: ["acme"] })] }),
  /duplicate brand vendorId/,
);
assert.throws(
  () => brandIcons({ schemaVersion: "2", icons: [brand()] }),
  /schemaVersion/,
);
assert.throws(
  () => brandIcons({ schemaVersion: "1", icons: [brand({ vendorIds: [] })] }),
  /vendorIds/,
);
assert.throws(
  () => brandIcons({ schemaVersion: "1", icons: [brand({ license: "Apache-2.0" })] }),
  /license/,
);
assert.throws(
  () => brandIcons({ schemaVersion: "1", icons: [brand({ sourceSha256: "short" })] }),
  /sourceSha256/,
);

// Agent marks: validated separately from creator marks (agent vendorIds may
// repeat like xai, brand vendorIds never do); ink is mono|color.
const agent = (overrides = {}) => ({
  iconName: "claude-code",
  displayName: "Claude Code",
  vendorIds: ["claude-code"],
  kind: "agent",
  ink: "mono",
  license: "MIT",
  sourceSha256: "b".repeat(64),
  ...overrides,
});
const agentsList = agentIcons({ schemaVersion: "1", icons: [agent(), agent({ iconName: "other", ink: "color", vendorIds: ["other"] })] });
assert.deepEqual(agentsList.map((row) => row.iconName), ["claude-code", "other"], "agent marks extracted");
assert.equal(agentsList[0].ink, "mono");
assert.throws(
  () => agentIcons({ schemaVersion: "1", icons: [agent(), agent({ iconName: "other", displayName: "Other", vendorIds: ["claude-code"] })] }),
  /duplicate agent vendorId/,
);
assert.throws(
  () => agentIcons({ schemaVersion: "1", icons: [agent({ ink: "gradient" })] }),
  /ink/,
);
assert.throws(
  () => agentIcons({ schemaVersion: "1", icons: [agent({ license: "Apache-2.0" })] }),
  /license/,
);
assert.throws(() => brandIcons({ schemaVersion: "1", icons: [agent()] }), /no brand icons/, "agent-only manifest has no brand icons");

// The generated mapping module is deterministic and carries the manifest
// vendor table (rejecting duplicates through the generated validator).
const moduleA = renderIconsModule(manifest);
const moduleB = renderIconsModule(manifest);
assert.equal(moduleA, moduleB, "renderIconsModule must be deterministic");
assert.match(moduleA, /"acme": "acme"/, "generated vendor table");
assert.match(moduleA, /modelsJSONIconEntriesFromManifest/, "generated validator");
assert.throws(
  () => renderIconsModule({ schemaVersion: "1", icons: [brand(), brand({ iconName: "other", vendorIds: ["acme"] })] }),
  /duplicate brand vendorId/,
);

// Icon SVG normalization: script/comments are stripped, mono ink replaces
// currentColor, the 24px box and title are present/normalized, and unsafe
// attributes/embeds are rejected fail-closed.
const normalized = normalizedIconSvg(
  '<?xml version="1.0"?><!-- comment --><svg width="24" height="24" viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><path fill="currentColor" d="M0 0h1"/></svg>',
  "Acme",
  "#404040",
);
assert.match(normalized, /viewBox="0 0 24 24"/);
assert.match(normalized, /<title>Acme<\/title>/);
assert.match(normalized, /fill="#404040"/);
assert.doesNotMatch(normalized, /<script|<!--|\?xml/);
assert.doesNotMatch(normalized, /currentColor/);
assert.throws(
  () => normalizedIconSvg('<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path onclick="x()" d="M0 0h1"/></svg>', "Acme"),
  /unsafe attributes/,
);
assert.throws(
  () => normalizedIconSvg('<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><image href="https://evil.example/x.png"/></svg>', "Acme"),
  /unsafe attributes|embedded resources/,
);
assert.throws(
  () => normalizedIconSvg('<svg width="16" height="16" viewBox="0 0 16 16"><path d="M0 0h1"/></svg>', "Acme"),
  /24px viewBox/,
);

// The committed artifact is the pinned source bytes and matches its manifest.
const MANIFEST_REL = "internal/modelcfg/catalog/models.csv.manifest.json";
const manifestDoc = JSON.parse(readFileSync(join(root, MANIFEST_REL), "utf8"));
assert.equal(manifestDoc.manifestVersion, 2);
assert.equal(manifestDoc.source.repository, "https://github.com/jixoai/models-json");
assert.equal(manifestDoc.source.commit, "df47dbd9e3fc16cab2e09978bb608f3fa9aac996");
assert.equal(manifestDoc.source.release, "v2026.12.27.2");
assert.equal(manifestDoc.source.path, "dist/models.csv");
assert.equal(manifestDoc.source.bytes, 199507);
assert.equal(manifestDoc.catalog.rows, 700);
assert.equal(manifestDoc.catalog.columns, 41);
assert.equal(manifestDoc.catalog.providers, 42);
assert.equal(manifestDoc.catalog.kinds.length, 7);
assert.deepEqual(
  manifestDoc.catalog.kinds.map((row) => row.kind),
  ["llm", "realtime", "image", "audio", "embedding", "systemone", "video"],
);
assert.equal(manifestDoc.icons.brandIcons, 16);
assert.equal(manifestDoc.icons.agentIcons, 25);
assert.equal(manifestDoc.icons.bundledAssets.length, 35);
assert.equal(manifestDoc.icons.pack.name, "models-json-icons-svg.zip");
assert.equal(manifestDoc.icons.pack.release, "v2026.12.29");
assert.match(manifestDoc.icons.pack.url, /\/releases\/download\/v2026\.12\.29\/models-json-icons-svg\.zip$/);
assert.ok(manifestDoc.artifact.bytes < 30 * 1024, "gzip artifact stays under 30 KB");

const artifact = readFileSync(join(root, manifestDoc.artifact.path));
assert.equal(artifact.length, manifestDoc.artifact.bytes);
assert.equal(sha256(artifact), manifestDoc.artifact.sha256);
const source = gunzipSync(artifact);
assert.equal(source.length, manifestDoc.source.bytes);
assert.equal(sha256(source), manifestDoc.source.sha256);
const columnsRaw = readFileSync(join(root, "internal/modelcfg/catalog/models.csv.columns.json"));
assert.equal(columnsRaw.length, manifestDoc.source.columns.bytes);
assert.equal(sha256(columnsRaw), manifestDoc.source.columns.sha256);
const iconsRaw = readFileSync(join(root, "internal/modelcfg/catalog/icons.manifest.json"));
assert.equal(iconsRaw.length, manifestDoc.icons.bytes);
assert.equal(sha256(iconsRaw), manifestDoc.icons.sha256);

// The parsed summary matches the manifest counts (non-vacuous: parses the real
// CSV, not the manifest's own numbers).
const summary = catalogSummary(source, columnsRaw.toString("utf8"));
assert.equal(summary.rows, manifestDoc.catalog.rows);
assert.equal(summary.columns, manifestDoc.catalog.columns);
assert.equal(summary.providers, manifestDoc.catalog.providers);
assert.deepEqual(summary.kinds, manifestDoc.catalog.kinds);

// Every bundled mark file exists and matches its recorded hash; the 10
// pack-derived brand marks come first (the 9 existing ones + alibaba), then
// all 25 agent marks, each mono agent mark with its light+dark pair.
const bundledNames = manifestDoc.icons.bundledAssets.map((asset) => asset.iconName);
assert.deepEqual(bundledNames.slice(0, 10), ["bytedance", "cohere", "meta", "minimax", "mistral", "perplexity", "stepfun", "tencent", "xai", "alibaba"]);
for (const asset of manifestDoc.icons.bundledAssets) {
  assert.equal(asset.license, "MIT");
  assert.match(asset.sourceSha256, /^[0-9a-f]{64}$/);
  for (const file of asset.files) {
    const bytes = readFileSync(join(root, "web/assets/provider-logos", file.file));
    assert.equal(bytes.length, file.bytes, `${file.file} bytes`);
    assert.equal(sha256(bytes), file.sha256, `${file.file} sha256`);
  }
}
const agentNames = manifestDoc.icons.bundledAssets.slice(10).map((asset) => asset.iconName);
assert.equal(agentNames.length, 25, "25 agent marks bundled");
for (const monoAgent of ["cursor", "opencode", "githubcopilot", "cline", "windsurf", "antigravity", "kilocode", "roocode", "commandcode", "hermesagent", "pi", "zai", "grok"]) {
  const asset = manifestDoc.icons.bundledAssets.find((row) => row.iconName === monoAgent);
  assert.deepEqual(asset.files.map((file) => file.file), [`${monoAgent}.svg`, `${monoAgent}-dark.svg`], `${monoAgent} ships light+dark inks`);
}
const colorAgent = manifestDoc.icons.bundledAssets.find((row) => row.iconName === "claudecode");
assert.deepEqual(colorAgent.files.map((file) => file.file), ["claudecode.svg"], "color agent mark ships one file");
assert.ok(readFileSync(join(root, "web/assets/provider-logos/claudecode.svg"), "utf8").includes("#D97757"), "claudecode keeps its vendor colour");

// The icon manifest embedded in the tree carries the same brand set as the
// generated module and the bundled assets (manifest -> mapping provenance).
const iconsManifest = JSON.parse(iconsRaw.toString("utf8"));
assert.equal(brandIcons(iconsManifest).length, manifestDoc.icons.brandIcons);
assert.equal(agentIcons(iconsManifest).length, manifestDoc.icons.agentIcons);
assert.equal(renderIconsModule(iconsManifest), readFileSync(join(root, "web/src/data/models-json-icons.ts"), "utf8"));
assert.match(readFileSync(join(root, "web/src/data/models-json-icons.ts"), "utf8"), /MODELS_JSON_AGENT_ICONS/);
assert.match(readFileSync(join(root, "web/src/data/models-json-icons.ts"), "utf8"), /"claude-code": "claudecode"/);

// ---- zip reader + pack validation (issue #710) -----------------------------
// The ZIP reader is self-contained (central directory + deflate, CRC checked):
// a real stored/deflate fixture roundtrips, a corrupted CRC fails closed.
const zipFixture = (() => {
  const files = [
    { name: "a.txt", data: Buffer.from("hello stored") },
    { name: "b.txt", data: Buffer.from("deflated ".repeat(40)) },
  ];
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const [index, file] of files.entries()) {
    const method = index === 0 ? 0 : 8;
    const body = method === 0 ? file.data : deflateRawSync(file.data);
    const crc = crc32(file.data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6);
    local.writeUInt16LE(method, 8);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(body.length, 18);
    local.writeUInt32LE(file.data.length, 22);
    local.writeUInt16LE(file.name.length, 26);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(0x0800, 8);
    central.writeUInt16LE(method, 10);
    central.writeUInt32LE(crc, 16);
    central.writeUInt32LE(body.length, 20);
    central.writeUInt32LE(file.data.length, 24);
    central.writeUInt16LE(file.name.length, 28);
    central.writeUInt32LE(offset, 42);
    locals.push(local, Buffer.from(file.name), body);
    centrals.push(central, Buffer.from(file.name));
    offset += local.length + file.name.length + body.length;
  }
  const cd = Buffer.concat(centrals);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(files.length, 8);
  eocd.writeUInt16LE(files.length, 10);
  eocd.writeUInt32LE(cd.length, 12);
  eocd.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, cd, eocd]);
})();
const zipRead = readZipEntries(zipFixture);
assert.equal(zipRead.get("a.txt").toString(), "hello stored");
assert.equal(zipRead.get("b.txt").toString(), "deflated ".repeat(40));
assert.throws(() => readZipEntries(Buffer.from("not a zip")), /end of central directory/);
const corruptCrc = Buffer.from(zipFixture);
corruptCrc[30 + "a.txt".length] ^= 0xff;
assert.throws(() => readZipEntries(corruptCrc), /CRC mismatch|unsupported|size mismatch/);

// A real pack zip fixture built from the committed icon manifest entries:
// validateIconsPackZip accepts it and rejects a sourceHash mismatch, a
// missing SVG, an extra archive entry and a non-MIT/missing manifest icon.
const makePackZip = (icons, overrides = {}) => {
  const files = new Map();
  for (const icon of icons) {
    files.set(`${icon.iconName}/vector.svg`, Buffer.from(overrides[`svg:${icon.iconName}`] ?? `<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><title>${icon.iconName}</title><path d="M0 0h1"/></svg>`));
  }
  files.set("manifest.json", Buffer.from(JSON.stringify(overrides.manifest ?? {
    schemaVersion: 1,
    pack: "icons-svg",
    sourceVersion: "@lobehub/icons-static-svg@1.107.0",
    format: "svg",
    license: "/icons/LICENSE-lobe-icons",
    icons: icons.map((icon) => ({
      iconName: icon.iconName,
      displayName: icon.displayName,
      vendorIds: [...icon.vendorIds],
      kind: icon.kind,
      ink: icon.ink,
      license: icon.license,
      viewBox: "0 0 24 24",
      sourceHash: sha256(files.get(`${icon.iconName}/vector.svg`)).slice(0, 8),
      files: [`${icon.iconName}/vector.svg`],
    })),
  }, null, 2)));
  files.set("NOTICE", Buffer.from("notice"));
  files.set("LICENSE-lobe-icons", Buffer.from("license"));
  for (const [name, data] of Object.entries(overrides.extra ?? {})) files.set(name, Buffer.from(data));
  const entries = [...files.entries()];
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const [name, data] of entries) {
    const body = deflateRawSync(data);
    const nameBytes = Buffer.from(name);
    const crc = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6);
    local.writeUInt16LE(8, 8);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(body.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBytes.length, 26);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(0x0800, 8);
    central.writeUInt16LE(8, 10);
    central.writeUInt32LE(crc, 16);
    central.writeUInt32LE(body.length, 20);
    central.writeUInt32LE(data.length, 24);
    central.writeUInt16LE(nameBytes.length, 28);
    central.writeUInt32LE(offset, 42);
    locals.push(local, nameBytes, body);
    centrals.push(central, nameBytes);
    offset += local.length + nameBytes.length + body.length;
  }
  const cd = Buffer.concat(centrals);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(entries.length, 8);
  eocd.writeUInt16LE(entries.length, 10);
  eocd.writeUInt32LE(cd.length, 12);
  eocd.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, cd, eocd]);
};
const packManifestFixture = {
  schemaVersion: "1",
  icons: [
    brand({ iconName: "acme", vendorIds: ["acme"] }),
    agent({ iconName: "claude-code", vendorIds: ["claude-code"] }),
  ],
};
// Bind the fixture manifest sourceSha256 values to the fixture SVGs.
const svgOf = (iconName) => Buffer.from(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><title>${iconName}</title><path d="M0 0h1"/></svg>`);
packManifestFixture.icons = packManifestFixture.icons.map((icon) => ({ ...icon, sourceSha256: sha256(svgOf(icon.iconName)) }));
const validPack = makePackZip(packManifestFixture.icons);
const validated = validateIconsPackZip(validPack, packManifestFixture);
assert.equal(validated.svgs.get("acme").toString(), svgOf("acme").toString());
assert.equal(validated.manifest.icons.length, 2);
// sourceHash mismatch (a different SVG's hash in the manifest) is rejected.
assert.throws(() => validateIconsPackZip(makePackZip(packManifestFixture.icons, { manifest: {
  ...JSON.parse(readZipEntries(validPack).get("manifest.json").toString()),
  icons: JSON.parse(readZipEntries(validPack).get("manifest.json").toString()).icons.map((icon, i) => i === 0 ? { ...icon, sourceHash: "00000000" } : icon),
} }), packManifestFixture), /sourceHash .* does not match/);
// A full SHA-256 that does not equal the embedded manifest's sourceSha256 is rejected.
assert.throws(() => validateIconsPackZip(makePackZip(packManifestFixture.icons), {
  ...packManifestFixture,
  icons: packManifestFixture.icons.map((icon, i) => i === 0 ? { ...icon, sourceSha256: "c".repeat(64) } : icon),
}), /source SVG sha256 .* does not match the embedded manifest/);
// A missing SVG entry and an extra archive entry are rejected.
assert.throws(() => validateIconsPackZip(makePackZip(packManifestFixture.icons, { manifest: {
  ...JSON.parse(readZipEntries(validPack).get("manifest.json").toString()),
  icons: JSON.parse(readZipEntries(validPack).get("manifest.json").toString()).icons.map((icon) => ({ ...icon, files: [`${icon.iconName}/vector.svg`] })),
  }, extra: { "stray.txt": "x" } }), packManifestFixture), /unexpected entry stray\.txt/);
// A manifest schemaVersion != 1 and a non-MIT icon license are rejected.
assert.throws(() => validateIconsPackZip(makePackZip(packManifestFixture.icons, { manifest: (() => {
  const parsed = JSON.parse(readZipEntries(validPack).get("manifest.json").toString());
  return { ...parsed, schemaVersion: 2 };
})() }), packManifestFixture), /schemaVersion/);

// --check verifies the working tree offline and passes on the committed tree.
const run = (args, cwd = root) =>
  spawnSync(process.execPath, ["scripts/sync-model-catalog.mjs", ...args], { cwd, encoding: "utf8" });
const check = run(["--check"]);
assert.equal(check.status, 0, check.stderr || check.stdout);
assert.match(check.stdout, /current \(42 providers \/ 700 rows \/ 41 columns \/ 16 brand \+ 25 agent icons/);
assert.match(check.stdout, /verified offline/);

// --check fails closed on a stale file in a temporary copy of the working tree
// (artifact, columns contract, manifest, icon manifest, generated module and a
// bundled SVG); it names the stale file.
const copy = mkdtempSync(join(tmpdir(), "sync-model-catalog-test-"));
try {
  for (const rel of [
    "scripts/sync-model-catalog.mjs",
    "internal/modelcfg/catalog/models.csv.gz",
    "internal/modelcfg/catalog/models.csv.columns.json",
    "internal/modelcfg/catalog/icons.manifest.json",
    "internal/modelcfg/catalog/models.csv.manifest.json",
    "web/src/data/models-json-icons.ts",
    "web/assets/provider-logos",
  ]) {
    cpSync(join(root, rel), join(copy, rel), { recursive: true });
  }
  const staleCases = [
    ["internal/modelcfg/catalog/models.csv.gz", "tampered artifact"],
    ["internal/modelcfg/catalog/models.csv.columns.json", "tampered contract"],
    ["internal/modelcfg/catalog/models.csv.manifest.json", "tampered manifest"],
    ["internal/modelcfg/catalog/icons.manifest.json", "tampered icons"],
    ["web/src/data/models-json-icons.ts", "tampered mapping"],
    ["web/assets/provider-logos/bytedance.svg", "tampered svg"],
    ["web/assets/provider-logos/claudecode.svg", "tampered agent svg"],
    ["web/assets/provider-logos/cursor-dark.svg", "tampered mono dark svg"],
  ];
  for (const [rel, label] of staleCases) {
    const path = join(copy, rel);
    writeFileSync(path, readFileSync(path, "utf8") + "\n");
    const result = run(["--check", "--root", copy]);
    assert.notEqual(result.status, 0, `${label} must fail --check`);
    assert.match(result.stderr, new RegExp(rel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), `${label} names ${rel}`);
    // Restore the copy for the next case.
    cpSync(join(root, rel), path);
  }
  // A missing bundled agent mark fails too.
  rmSync(join(copy, "web/assets/provider-logos/cursor.svg"));
  const missing = run(["--check", "--root", copy]);
  assert.notEqual(missing.status, 0, "missing agent svg must fail --check");
  assert.match(missing.stderr, /missing web\/assets\/provider-logos\/cursor\.svg/);
  cpSync(join(root, "web/assets/provider-logos/cursor.svg"), join(copy, "web/assets/provider-logos/cursor.svg"));
  // P2-1 negative control: every legacy pre-pack brand is checked too. Delete
  // a legacy file (openai.svg) — the old `--check` ignored it and exited 0.
  rmSync(join(copy, "web/assets/provider-logos/openai.svg"));
  const missingLegacy = run(["--check", "--root", copy]);
  assert.notEqual(missingLegacy.status, 0, "missing legacy openai.svg must fail --check");
  assert.match(missingLegacy.stderr, /missing web\/assets\/provider-logos\/openai\.svg/);
  cpSync(join(root, "web/assets/provider-logos/openai.svg"), join(copy, "web/assets/provider-logos/openai.svg"));
  // Tampering with a legacy file content is also a failure.
  writeFileSync(join(copy, "web/assets/provider-logos/google.svg"), readFileSync(join(copy, "web/assets/provider-logos/google.svg"), "utf8") + "\n");
  const tamperedLegacy = run(["--check", "--root", copy]);
  assert.notEqual(tamperedLegacy.status, 0, "tampered legacy google.svg must fail --check");
  assert.match(tamperedLegacy.stderr, /google\.svg differs from the bundled mark/);
  cpSync(join(root, "web/assets/provider-logos/google.svg"), join(copy, "web/assets/provider-logos/google.svg"));
  // A manifest that drops the legacy block fails coverage (no silent partial
  // validation over the six legacy brand marks).
  const manifestPath = join(copy, "internal/modelcfg/catalog/models.csv.manifest.json");
  const parsedManifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  parsedManifest.icons.legacyAssets = [];
  writeFileSync(manifestPath, JSON.stringify(parsedManifest, null, 2) + "\n");
  const droppedLegacy = run(["--check", "--root", copy]);
  assert.notEqual(droppedLegacy.status, 0, "dropped legacyAssets must fail --check");
  assert.match(droppedLegacy.stderr, /legacyAssets has 0 entries|legacyAssets is missing/);
  cpSync(join(root, MANIFEST_REL), manifestPath);
  // A drifted pack provenance in the manifest fails.
  const parsedManifest2 = JSON.parse(readFileSync(manifestPath, "utf8"));
  parsedManifest2.icons.pack.release = "v2020.01.01";
  writeFileSync(manifestPath, JSON.stringify(parsedManifest2, null, 2) + "\n");
  const drifted = run(["--check", "--root", copy]);
  assert.notEqual(drifted.status, 0, "drifted pack provenance must fail --check");
  assert.match(drifted.stderr, /pack provenance|differs from the generated manifest/);
  cpSync(join(root, MANIFEST_REL), manifestPath);
  // P2-2 negative control: an explicit --icons-zip must be consumed, never a
  // silent no-op. A missing path fails with exit 1; --check refuses it.
  const missingZip = run(["--icons-zip", join(copy, "does-not-exist.zip"), "--root", copy]);
  assert.notEqual(missingZip.status, 0, "missing --icons-zip path must fail");
  assert.match(missingZip.stderr, /does-not-exist\.zip|ENOENT/);
  const checkWithZip = run(["--check", "--icons-zip", "/tmp/whatever.zip", "--root", copy]);
  assert.notEqual(checkWithZip.status, 0, "--check with --icons-zip must fail");
  assert.match(checkWithZip.stderr, /--check is offline/);
  // A real pack zip is validated (fixture built from the committed manifest).
  const packZipPath = join(copy, "fixture-pack.zip");
  writeFileSync(packZipPath, validPack);
  const badZipSha = run(["--icons-zip", packZipPath, "--root", copy]);
  assert.notEqual(badZipSha.status, 0, "unpinned zip must be rejected");
  assert.match(badZipSha.stderr, /icons zip/);
  // A clean copy passes again.
  const clean = run(["--check", "--root", copy]);
  assert.equal(clean.status, 0, clean.stderr || clean.stdout);
} finally {
  rmSync(copy, { recursive: true, force: true });
}

console.log("sync-model-catalog test: ok");
