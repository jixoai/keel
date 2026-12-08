#!/usr/bin/env node
// Inject the build's product and NSH versions into the packaged web page.
//
// `nsh package --target web` emits a static site whose page host (`host.js`)
// reads `globalThis.__KEEL_VERSION__` / `globalThis.__KEEL_NSH_VERSION__` for
// `keel.info`. The bundle's own `nsh.json` version is readable at runtime, but
// it is not tied to the binary and it carries no toolchain fact; the packaging
// step writes both facts into the site here, after packaging.
//
// Sources (one truth each):
//   · product version — `cmd/keel/main.go`'s `version` constant, i.e. the
//     version `keel version` reports and release artifact names carry. The
//     build fails when `web/nsh.json` disagrees, so the app bundle cannot ship
//     with a different version than the binary.
//   · NSH version — the actual toolchain that produced the bundle
//     (`nsh --version`), not a hand-written "nightly" label.
//
// The facts are an external classic script (`/keel-build-info.js`) referenced
// from `<head>`, so it runs before the NSH module loader and needs no
// `'unsafe-inline'` in a deployment's CSP (`script-src 'self'` is enough).
// `index.html`'s `.gz`/`.br` sidecars are rewritten from the injected bytes:
// the standalone zip keeps all three encodings (the embedded payload is
// raw-only), and a CDN must not answer with a precompressed page that lacks the
// facts.
//
// Usage: scripts/inject-web-version.mjs <packaged-web-root>
// Tests: node scripts/inject-web-version.test.mjs (no NSH install needed).
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath, pathToFileURL } from "node:url";
import { brotliCompressSync, constants as zlibConstants, gzipSync } from "node:zlib";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "..");
const MAX_DEPTH = 4;

export const MARKER = "data-keel-build-info";
export const BUILD_INFO_FILE = "keel-build-info.js";

const asError = (error) => (error instanceof Error ? error.message : String(error));

/** The packaged site's serving root: `<out>/index.html`, or the shallowest
 * `index.html` below it (NSH writes `<out>/web/<app>/<App>/index.html`). */
export function resolveWebRoot(dir) {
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
}

export function readProductVersion(root) {
  const source = readFileSync(path.join(root, "cmd/keel/main.go"), "utf8");
  const match = source.match(/^var version = "([^"]+)"$/m);
  if (!match) throw new Error('cmd/keel/main.go has no `var version = "…"` constant');
  return match[1];
}

export function readNshManifestVersion(root) {
  const manifest = JSON.parse(readFileSync(path.join(root, "web/nsh.json"), "utf8"));
  if (typeof manifest.version !== "string" || manifest.version.length === 0) {
    throw new Error("web/nsh.json has no version");
  }
  return manifest.version;
}

export function readNshToolVersion() {
  let raw;
  try {
    raw = execFileSync("nsh", ["--version"], { encoding: "utf8" });
  } catch (error) {
    throw new Error(`cannot run nsh --version (${asError(error)})`);
  }
  // "nsh 0.8.1 (98b97b1)" → "0.8.1"
  const version = raw.trim().split(/\s+/)[1] ?? "";
  if (!/^v?\d+\.\d+\.\d+/.test(version)) {
    throw new Error(`unexpected nsh --version output: ${JSON.stringify(raw.trim())}`);
  }
  return version.replace(/^v/, "");
}

/** The external fact file's body. A plain assignment, not a module: the script
 * tag is classic so it executes before the app's module loader. */
export function buildInfoScript({ version, nshVersion }) {
  return (
    `globalThis.__KEEL_VERSION__=${JSON.stringify(version)};\n` +
    `globalThis.__KEEL_NSH_VERSION__=${JSON.stringify(nshVersion)};\n`
  );
}

/** Insert (or replace) the one build-info script tag before `</head>`. */
export function injectHtml(html, src = `/${BUILD_INFO_FILE}`) {
  if (!html.includes("</head>")) throw new Error("index.html has no </head> to inject before");
  // Idempotent: a second run replaces its own tag instead of stacking one.
  const cleaned = html.replace(
    new RegExp(`\\s*<script\\s+${MARKER}\\b[^>]*>[\\s\\S]*?</script>`, "g"),
    "",
  );
  const tag = `<script ${MARKER} src="${src}"></script>`;
  return cleaned.replace("</head>", `  ${tag}\n</head>`);
}

/** Inject the facts into a packaged site and rewrite its index sidecars.
 * Returns the facts it wrote. Throws on any contract violation (version drift,
 * missing index), so the packaging step fails instead of shipping a guess. */
export function injectWebVersion({ root, outDir, nshVersion }) {
  const productVersion = readProductVersion(root);
  const manifestVersion = readNshManifestVersion(root);
  if (productVersion !== manifestVersion) {
    throw new Error(
      `version drift: cmd/keel/main.go is ${productVersion} but web/nsh.json is ${manifestVersion}; ` +
        "bump both before packaging the web client",
    );
  }
  const resolvedNsh = nshVersion ?? readNshToolVersion();
  if (typeof resolvedNsh !== "string" || resolvedNsh.trim() === "") {
    throw new Error("nsh version is empty");
  }

  if (!existsSync(outDir) || !statSync(outDir).isDirectory()) {
    throw new Error(`packaged web root not found: ${outDir}`);
  }
  const webRoot = resolveWebRoot(outDir);
  if (!webRoot) throw new Error(`no index.html under ${outDir} (looked ${MAX_DEPTH} levels deep)`);

  const index = path.join(webRoot, "index.html");
  const html = injectHtml(readFileSync(index, "utf8"));
  const bytes = Buffer.from(html, "utf8");
  const factFile = Buffer.from(buildInfoScript({ version: productVersion, nshVersion: resolvedNsh }), "utf8");

  writeFileSync(path.join(webRoot, BUILD_INFO_FILE), factFile);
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

  return { webRoot, index, productVersion, nshVersion: resolvedNsh };
}

const isMain =
  process.argv[1] !== undefined &&
  pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url;

if (isMain) {
  const out = process.argv[2];
  if (!out) {
    console.error("inject-web-version: usage: scripts/inject-web-version.mjs <packaged-web-root>");
    process.exit(2);
  }
  try {
    const result = injectWebVersion({ root: ROOT, outDir: path.resolve(out) });
    console.log(
      `inject-web-version: ${path.relative(result.webRoot, result.index)} ← keel ${result.productVersion}, nsh ${result.nshVersion}`,
    );
  } catch (error) {
    console.error(`inject-web-version: ${asError(error)}`);
    process.exit(1);
  }
}
