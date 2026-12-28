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
import { gunzipSync } from "node:zlib";
import {
  brandIcons,
  catalogSummary,
  gzipDeterministic,
  normalizedIconSvg,
  parseCSV,
  renderIconsModule,
} from "./sync-model-catalog.mjs";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");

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
assert.equal(manifestDoc.icons.bundledAssets.length, 9);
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

// Every bundled creator mark file exists and matches its recorded hash.
for (const asset of manifestDoc.icons.bundledAssets) {
  assert.equal(asset.license, "MIT");
  assert.match(asset.sourceSha256, /^[0-9a-f]{64}$/);
  for (const file of asset.files) {
    const bytes = readFileSync(join(root, "web/assets/provider-logos", file.file));
    assert.equal(bytes.length, file.bytes, `${file.file} bytes`);
    assert.equal(sha256(bytes), file.sha256, `${file.file} sha256`);
  }
}

// The icon manifest embedded in the tree carries the same brand set as the
// generated module and the bundled assets (manifest -> mapping provenance).
const iconsManifest = JSON.parse(iconsRaw.toString("utf8"));
assert.equal(brandIcons(iconsManifest).length, manifestDoc.icons.brandIcons);
assert.equal(renderIconsModule(iconsManifest), readFileSync(join(root, "web/src/data/models-json-icons.ts"), "utf8"));

// --check verifies the working tree offline and passes on the committed tree.
const run = (args, cwd = root) =>
  spawnSync(process.execPath, ["scripts/sync-model-catalog.mjs", ...args], { cwd, encoding: "utf8" });
const check = run(["--check"]);
assert.equal(check.status, 0, check.stderr || check.stdout);
assert.match(check.stdout, /current \(42 providers \/ 700 rows \/ 41 columns \/ 16 brand icons/);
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
  // A clean copy passes again.
  const clean = run(["--check", "--root", copy]);
  assert.equal(clean.status, 0, clean.stderr || clean.stdout);
} finally {
  rmSync(copy, { recursive: true, force: true });
}

console.log("sync-model-catalog test: ok");
