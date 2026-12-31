// Contract tests for scripts/inject-web-version.mjs — Node-only, no NSH
// install. CI runs this so the packaging step is exercised before a release
// tag does it for the first time.
//
//   node scripts/inject-web-version.test.mjs
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import process from "node:process";
import { brotliDecompressSync, brotliCompressSync, gunzipSync, gzipSync } from "node:zlib";
import { fileURLToPath } from "node:url";
import {
  BUILD_INFO_FILE,
  MARKER,
  buildInfoScript,
  checkVersionDrift,
  injectHtml,
  injectWebVersion,
  readNshManifestBuild,
  readProductVersion,
  resolveWebRoot,
} from "./inject-web-version.mjs";

const SCRIPT = fileURLToPath(new URL("./inject-web-version.mjs", import.meta.url));
const HTML = '<!doctype html>\n<html><head><meta charset="utf-8"></head><body><div id="app"></div></body></html>\n';
const OMIT = Symbol("omit");

/** A throwaway repo root plus a packaged site, shaped like the real ones. */
function fixture({
  mainVersion = "9.9.9",
  manifestVersion = mainVersion,
  manifestBuild = 1,
  nested = false,
} = {}) {
  const root = mkdtempSync(path.join(tmpdir(), "keel-inject-"));
  mkdirSync(path.join(root, "cmd/keel"), { recursive: true });
  const goSource =
    mainVersion === OMIT
      ? "package main\n\n// version constant was deleted.\n"
      : `package main\n\n// version is the product version.\nvar version = "${mainVersion}"\n`;
  writeFileSync(path.join(root, "cmd/keel/main.go"), goSource);
  mkdirSync(path.join(root, "web"), { recursive: true });
  const manifest = { name: "Keel", version: manifestVersion };
  if (manifestVersion === OMIT) delete manifest.version;
  if (manifestBuild !== OMIT) manifest.build = manifestBuild;
  writeFileSync(path.join(root, "web/nsh.json"), JSON.stringify(manifest));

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

/** Run the real CLI: the PR gate is a process, so its exit code and message
 * are part of the contract, not just the exported function. spawnSync keeps
 * the expected-failure stderr out of this runner's output. */
function runCli(args, script = SCRIPT) {
  const run = spawnSync(process.execPath, [script, ...args], { encoding: "utf8" });
  if (run.error) throw run.error;
  return { status: run.status, stdout: run.stdout ?? "", stderr: run.stderr ?? "" };
}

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
      /version drift: cmd\/keel\/main\.go=9\.9\.9 web\/nsh\.json=9\.9\.10/,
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

// ---- PR gate (`--check`): the same reads as packaging, no site required ----

test("check: agreeing versions and a positive build pass", () =>
  withFixture({}, ({ root }) => {
    const result = checkVersionDrift({ root });
    assert.deepEqual(result, { productVersion: "9.9.9", manifestVersion: "9.9.9", build: 1 });
    assert.equal(readNshManifestBuild(root), 1);
  }));

test("check: version drift names both files and both values", () =>
  withFixture({ mainVersion: "0.14.0", manifestVersion: "0.13.0" }, ({ root }) => {
    assert.throws(
      () => checkVersionDrift({ root }),
      (error) =>
        error instanceof Error &&
        error.message === "version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0",
    );
  }));

test("check: missing version constant in main.go fails, not silently skipped", () =>
  withFixture({ mainVersion: OMIT }, ({ root }) => {
    assert.throws(() => checkVersionDrift({ root }), /cmd\/keel\/main\.go has no/);
  }));

test("check: missing version in nsh.json fails", () =>
  withFixture({ manifestVersion: OMIT }, ({ root }) => {
    assert.throws(() => checkVersionDrift({ root }), /web\/nsh\.json has no version/);
  }));

test("check: an absent or unparsable manifest fails naming the file, not a bare stack", () => {
  const empty = mkdtempSync(path.join(tmpdir(), "keel-inject-missing-"));
  try {
    mkdirSync(path.join(empty, "cmd/keel"), { recursive: true });
    writeFileSync(path.join(empty, "cmd/keel/main.go"), 'package main\n\nvar version = "9.9.9"\n');
    assert.throws(() => checkVersionDrift({ root: empty }), /web\/nsh\.json cannot be read/);
    mkdirSync(path.join(empty, "web"), { recursive: true });
    writeFileSync(path.join(empty, "web/nsh.json"), "{not json");
    assert.throws(() => checkVersionDrift({ root: empty }), /web\/nsh\.json is not valid JSON/);
  } finally {
    rmSync(empty, { recursive: true, force: true });
  }
});

test("check: build must be a positive integer", () => {
  const cases = [
    [OMIT, /found undefined/],
    [0, /found 0/],
    [-3, /found -3/],
    [1.5, /found 1\.5/],
    ["7", /found "7"/],
  ];
  for (const [build, expected] of cases) {
    withFixture({ manifestBuild: build }, ({ root }) => {
      assert.throws(() => checkVersionDrift({ root }), expected);
    });
  }
});

test("check CLI: the clean tree exits 0 and reports both values", () =>
  withFixture({}, ({ root }) => {
    const run = runCli(["--check", root]);
    assert.equal(run.status, 0);
    assert.match(run.stdout, /versions agree \(cmd\/keel\/main\.go=9\.9\.9 web\/nsh\.json=9\.9\.9 build=1\)/);
    assert.equal(run.stderr, "");
  }));

test("check CLI: a drift exits non-zero with the exact drift line", () =>
  withFixture({ mainVersion: "0.14.0", manifestVersion: "0.13.0" }, ({ root }) => {
    const run = runCli(["--check", root]);
    assert.equal(run.status, 1);
    assert.equal(
      run.stderr.trim(),
      "inject-web-version: version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0",
    );
  }));

test("check CLI: an invalid build exits non-zero naming the file and value", () =>
  withFixture({ manifestBuild: 0 }, ({ root }) => {
    const run = runCli(["--check", root]);
    assert.equal(run.status, 1);
    assert.match(run.stderr, /inject-web-version: web\/nsh\.json build must be a positive integer \(found 0\)/);
  }));

test("check CLI: the repository's own tree is in sync", () => {
  const run = runCli(["--check"]);
  assert.equal(run.status, 0);
  assert.match(run.stdout, /versions agree/);
});

test("verify CLI: a reused payload from another tag is refused", () => {
  // The artifact-reuse path (workflow_dispatch reuse_run_id) publishes a web
  // archive built under some other tag. Without this check the binary would
  // report a version that disagrees with the release name.
  const dir = mkdtempSync(path.join(tmpdir(), "keel-inject-verify-"));
  const info = path.join(dir, "keel-build-info.js");
  // The payload must carry the version this checkout declares; hardcoding it
  // here would fail the moment the product version is bumped for a release.
  const repoVersion = readProductVersion(path.resolve(path.dirname(SCRIPT), ".."));
  writeFileSync(info, 'globalThis.__KEEL_VERSION__="9.9.9";\n');
  const wrong = runCli(["--verify", dir]);
  assert.equal(wrong.status, 1);
  assert.match(wrong.stderr, /refusing to publish a reused artifact from another tag/);

  // Alpha: a payload stamped with alpha.1 is refused when the release being
  // published is alpha.2 (the reusable artifact must carry the full version).
  writeFileSync(info, `globalThis.__KEEL_VERSION__="${repoVersion}-alpha.1";\n`);
  const alphaWrong = runCli(["--verify", dir, "--expected", `${repoVersion}-alpha.2`]);
  assert.equal(alphaWrong.status, 1);
  assert.match(alphaWrong.stderr, /refusing to publish a reused artifact from another tag/);
  const alphaRight = runCli(["--verify", dir, "--expected", `${repoVersion}-alpha.1`]);
  assert.equal(alphaRight.status, 0);
  assert.ok(
    alphaRight.stdout.includes(`payload version ${repoVersion}-alpha.1 matches`),
    `verify stdout should name alpha.1: ${alphaRight.stdout}`,
  );

  writeFileSync(info, `globalThis.__KEEL_VERSION__="${repoVersion}";\n`);
  const right = runCli(["--verify", dir, "--expected", repoVersion]);
  assert.equal(right.status, 0);
  assert.ok(
    right.stdout.includes(`payload version ${repoVersion} matches`),
    `verify stdout should name the payload version ${repoVersion}: ${right.stdout}`,
  );
  rmSync(dir, { recursive: true, force: true });
});

test("check CLI: a symlinked script path still runs the gate", () => {
  // A checkout reached through a symlinked path must not turn the gate into a
  // silent no-op: importing the module by a symlinked name and comparing
  // `import.meta.url` textually would skip the CLI body and exit 0.
  const dir = mkdtempSync(path.join(tmpdir(), "keel-inject-link-"));
  try {
    const link = path.join(dir, "linked-check.mjs");
    symlinkSync(SCRIPT, link);
    withFixture({ mainVersion: "0.14.0", manifestVersion: "0.13.0" }, ({ root }) => {
      const run = runCli(["--check", root], link);
      assert.equal(run.status, 1);
      assert.match(run.stderr, /version drift: cmd\/keel\/main\.go=0\.14\.0 web\/nsh\.json=0\.13\.0/);
    });
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("alpha release stamping: full alpha version goes into the page while the source constant stays the base", () =>
  withFixture({}, ({ root, outDir, webRoot }) => {
    const result = injectWebVersion({ root, outDir, nshVersion: "0.8.1", releaseVersion: "9.9.9-alpha.2" });
    assert.equal(result.productVersion, "9.9.9");
    assert.equal(result.releaseVersion, "9.9.9-alpha.2");
    const facts = readFileSync(path.join(webRoot, BUILD_INFO_FILE), "utf8");
    assert.match(facts, /globalThis\.__KEEL_VERSION__="9\.9\.9-alpha\.2"/);
    // A release version that is not the source version or an alpha of it is refused.
    assert.throws(
      () => injectWebVersion({ root, outDir, nshVersion: "0.8.1", releaseVersion: "9.9.8-alpha.1" }),
      /neither the source version/,
    );
    assert.throws(
      () => injectWebVersion({ root, outDir, nshVersion: "0.8.1", releaseVersion: "9.9.10" }),
      /neither the source version/,
    );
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
