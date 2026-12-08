// Contract tests for scripts/inject-web-version.mjs — Node-only, no NSH
// install. CI runs this so the packaging step is exercised before a release
// tag does it for the first time.
//
//   node scripts/inject-web-version.test.mjs
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import process from "node:process";
import { brotliDecompressSync, brotliCompressSync, gunzipSync, gzipSync } from "node:zlib";
import {
  BUILD_INFO_FILE,
  MARKER,
  buildInfoScript,
  injectHtml,
  injectWebVersion,
  resolveWebRoot,
} from "./inject-web-version.mjs";

const HTML = '<!doctype html>\n<html><head><meta charset="utf-8"></head><body><div id="app"></div></body></html>\n';

/** A throwaway repo root plus a packaged site, shaped like the real ones. */
function fixture({ mainVersion = "9.9.9", manifestVersion = mainVersion, nested = false } = {}) {
  const root = mkdtempSync(path.join(tmpdir(), "keel-inject-"));
  mkdirSync(path.join(root, "cmd/keel"), { recursive: true });
  writeFileSync(
    path.join(root, "cmd/keel/main.go"),
    `package main\n\n// version is the product version.\nvar version = "${mainVersion}"\n`,
  );
  mkdirSync(path.join(root, "web"), { recursive: true });
  writeFileSync(path.join(root, "web/nsh.json"), JSON.stringify({ name: "Keel", version: manifestVersion }));

  const outDir = path.join(root, "dist");
  const webRoot = nested ? path.join(outDir, "web", "keel", "Keel") : path.join(outDir, "Keel");
  mkdirSync(webRoot, { recursive: true });
  const index = path.join(webRoot, "index.html");
  writeFileSync(index, HTML);
  // Stale precompressed pages: the injector must replace them with the factful
  // page, not leave them for a CDN to serve.
  writeFileSync(`${index}.gz`, gzipSync(Buffer.from("<html>stale</html>")));
  writeFileSync(`${index}.br`, brotliCompressSync(Buffer.from("<html>stale</html>")));
  return { root, outDir, webRoot, index };
}

const withFixture = (options, run) => {
  const made = fixture(options);
  try {
    run(made);
  } finally {
    rmSync(made.root, { recursive: true, force: true });
  }
};

const count = (haystack, needle) => haystack.split(needle).length - 1;

const tests = [];
const test = (name, run) => tests.push({ name, run });

test("flat site: writes the external fact file, injects one script tag, rewrites gz/br", () =>
  withFixture({}, ({ root, outDir, webRoot, index }) => {
    const result = injectWebVersion({ root, outDir, nshVersion: "0.8.1" });
    assert.equal(result.productVersion, "9.9.9");
    assert.equal(result.nshVersion, "0.8.1");
    assert.equal(result.webRoot, webRoot);

    const html = readFileSync(index, "utf8");
    assert.equal(count(html, MARKER), 1);
    assert.match(html, /<script data-keel-build-info src="\/keel-build-info\.js"><\/script>/);
    assert.ok(html.indexOf(MARKER) < html.indexOf("</head>"));

    const facts = readFileSync(path.join(webRoot, BUILD_INFO_FILE), "utf8");
    assert.equal(facts, buildInfoScript({ version: "9.9.9", nshVersion: "0.8.1" }));
    assert.match(facts, /globalThis\.__KEEL_VERSION__="9\.9\.9"/);
    assert.match(facts, /globalThis\.__KEEL_NSH_VERSION__="0\.8\.1"/);

    assert.equal(gunzipSync(readFileSync(`${index}.gz`)).toString(), html);
    assert.equal(brotliDecompressSync(readFileSync(`${index}.br`)).toString(), html);
    assert.ok(!gunzipSync(readFileSync(`${index}.gz`)).toString().includes("stale"));
  }));

test("nested NSH layout: resolves <out>/web/<app>/<App>/index.html", () =>
  withFixture({ nested: true }, ({ root, outDir, webRoot, index }) => {
    assert.equal(resolveWebRoot(outDir), webRoot);
    injectWebVersion({ root, outDir, nshVersion: "0.8.1" });
    assert.match(readFileSync(index, "utf8"), /data-keel-build-info/);
  }));

test("idempotent: a second run replaces its own tag instead of stacking", () =>
  withFixture({}, ({ root, outDir, index }) => {
    injectWebVersion({ root, outDir, nshVersion: "0.8.1" });
    injectWebVersion({ root, outDir, nshVersion: "0.8.1" });
    const html = readFileSync(index, "utf8");
    assert.equal(count(html, MARKER), 1);
    assert.equal(count(html, "keel-build-info.js"), 1);
  }));

test("legacy inline injection is replaced by the external script", () => {
  const html = `<html><head><script data-keel-build-info>globalThis.__KEEL_VERSION__="1.0.0";</script></head><body></body></html>`;
  const next = injectHtml(html);
  assert.equal(count(next, MARKER), 1);
  assert.ok(!next.includes('globalThis.__KEEL_VERSION__="1.0.0"'));
  assert.match(next, /src="\/keel-build-info\.js"/);
});

test("version drift fails the build before touching the site", () =>
  withFixture({ mainVersion: "9.9.9", manifestVersion: "9.9.10" }, ({ root, outDir, index }) => {
    const before = readFileSync(index, "utf8");
    assert.throws(
      () => injectWebVersion({ root, outDir, nshVersion: "0.8.1" }),
      /version drift: cmd\/keel\/main\.go is 9\.9\.9 but web\/nsh\.json is 9\.9\.10/,
    );
    assert.equal(readFileSync(index, "utf8"), before);
  }));

test("missing index fails with the build-directory name", () =>
  withFixture({}, ({ root, outDir }) => {
    rmSync(path.join(outDir, "Keel"), { recursive: true, force: true });
    assert.throws(() => injectWebVersion({ root, outDir, nshVersion: "0.8.1" }), /no index\.html under/);
  }));

test("empty nsh version is rejected, not written as a fact", () =>
  withFixture({}, ({ root, outDir }) => {
    assert.throws(() => injectWebVersion({ root, outDir, nshVersion: "  " }), /nsh version is empty/);
  }));

let passed = 0;
let failed = 0;
for (const { name, run } of tests) {
  try {
    run();
    console.log(`✓ ${name}`);
    passed += 1;
  } catch (error) {
    failed += 1;
    console.error(`✗ ${name}`);
    console.error(error instanceof Error ? error.stack : String(error));
  }
}
console.log(`inject-web-version: ${passed} passed, ${failed} failed`);
if (failed > 0) process.exit(1);
