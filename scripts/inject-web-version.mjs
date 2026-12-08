#!/usr/bin/env node
// Inject the build's product and NSH versions into the packaged web page.
//
// `nsh package --target web` emits a static site whose page host (`host.js`)
// reads `globalThis.__KEEL_VERSION__` / `globalThis.__KEEL_NSH_VERSION__` for
// `keel.info`. The bundle's own `nsh.json` version is readable at runtime, but
// it is not tied to the binary and it carries no toolchain fact; the packaging
// step writes both facts into `index.html` here, after packaging.
//
// Sources (one truth each):
//   · product version — `cmd/keel/main.go`'s `version` constant, i.e. the
//     version `keel version` reports and release artifact names carry. The
//     build fails when `web/nsh.json` disagrees, so the app bundle cannot ship
//     with a different version than the binary.
//   · NSH version — the actual toolchain that produced the bundle
//     (`nsh --version`), not a hand-written "nightly" label.
//
// The injected script is a classic inline script before `</head>`, so it runs
// before the NSH module loader. `index.html`'s `.gz`/`.br` sidecars are
// rewritten from the injected bytes: the standalone zip keeps all three
// encodings (the embedded payload is raw-only), and a CDN must not answer with
// a precompressed page that lacks the facts.
//
// Usage: scripts/inject-web-version.mjs <packaged-web-root>
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { brotliCompressSync, constants as zlibConstants, gzipSync } from "node:zlib";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "..");
const MAX_DEPTH = 4;
const MARKER = "data-keel-build-info";

const fail = (message) => {
  console.error(`inject-web-version: ${message}`);
  process.exit(1);
};

const out = process.argv[2];
if (!out) fail("usage: scripts/inject-web-version.mjs <packaged-web-root>");
const outDir = path.resolve(out);
if (!existsSync(outDir) || !statSync(outDir).isDirectory()) {
  fail(`packaged web root not found: ${outDir}`);
}

/** The packaged site's serving root: `<out>/index.html`, or the shallowest
 * `index.html` below it (NSH writes `<out>/web/<app>/<App>/index.html`). */
const resolveWebRoot = (dir) => {
  if (existsSync(path.join(dir, "index.html"))) return dir;
  const queue = [{ path: dir, depth: 0 }];
  while (queue.length > 0) {
    const current = queue.shift();
    if (current.depth >= MAX_DEPTH) continue;
    let entries;
    try {
      entries = readdirSync(current.path, { withFileTypes: true });
    } catch {
      continue;
    }
    for (const entry of entries) {
      if (!entry.isDirectory() || entry.name.startsWith(".") || entry.name === "node_modules") continue;
      const child = path.join(current.path, entry.name);
      if (existsSync(path.join(child, "index.html"))) return child;
      queue.push({ path: child, depth: current.depth + 1 });
    }
  }
  return null;
};

const readProductVersion = () => {
  const source = readFileSync(path.join(ROOT, "cmd/keel/main.go"), "utf8");
  const match = source.match(/^var version = "([^"]+)"$/m);
  if (!match) fail("cmd/keel/main.go has no `var version = \"…\"` constant");
  return match[1];
};

const readNshManifestVersion = () => {
  const manifest = JSON.parse(readFileSync(path.join(ROOT, "web/nsh.json"), "utf8"));
  if (typeof manifest.version !== "string" || manifest.version.length === 0) {
    fail("web/nsh.json has no version");
  }
  return manifest.version;
};

const readNshToolVersion = () => {
  let raw;
  try {
    raw = execFileSync("nsh", ["--version"], { encoding: "utf8" });
  } catch (error) {
    fail(`cannot run nsh --version (${error instanceof Error ? error.message : String(error)})`);
  }
  // "nsh 0.8.1 (98b97b1)" → "0.8.1"
  const version = raw.trim().split(/\s+/)[1] ?? "";
  if (!/^v?\d+\.\d+\.\d+/.test(version)) fail(`unexpected nsh --version output: ${JSON.stringify(raw.trim())}`);
  return version.replace(/^v/, "");
};

const productVersion = readProductVersion();
const manifestVersion = readNshManifestVersion();
if (productVersion !== manifestVersion) {
  fail(
    `version drift: cmd/keel/main.go is ${productVersion} but web/nsh.json is ${manifestVersion}; ` +
      "bump both before packaging the web client",
  );
}
const nshVersion = readNshToolVersion();

const webRoot = resolveWebRoot(outDir);
if (!webRoot) fail(`no index.html under ${outDir} (looked ${MAX_DEPTH} levels deep)`);
const index = path.join(webRoot, "index.html");
let html = readFileSync(index, "utf8");
if (!html.includes("</head>")) fail(`${index} has no </head> to inject before`);

const payload =
  `<script ${MARKER}>` +
  `globalThis.__KEEL_VERSION__=${JSON.stringify(productVersion)};` +
  `globalThis.__KEEL_NSH_VERSION__=${JSON.stringify(nshVersion)};` +
  `</script>`;
// Idempotent: a second run replaces its own script instead of stacking one.
html = html.replace(new RegExp(`\\s*<script ${MARKER}>[\\s\\S]*?</script>`), "");
html = html.replace("</head>", `  ${payload}\n</head>`);
const bytes = Buffer.from(html, "utf8");
writeFileSync(index, bytes);

// Keep the standalone zip's three encodings, with the injected page in each.
// The embedded payload filters sidecars out, so this is for CDN/static hosting.
writeFileSync(`${index}.gz`, gzipSync(bytes, { level: 9 }));
writeFileSync(
  `${index}.br`,
  brotliCompressSync(bytes, {
    params: { [zlibConstants.BROTLI_PARAM_QUALITY]: zlibConstants.BROTLI_MAX_QUALITY },
  }),
);

console.log(
  `inject-web-version: ${path.relative(outDir, index)} ← keel ${productVersion}, nsh ${nshVersion}`,
);
