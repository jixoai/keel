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
//        scripts/inject-web-version.mjs --check [repo-root]
// Tests: node scripts/inject-web-version.test.mjs (no NSH install needed).
//
// `--check` is the PR gate (`.github/workflows/ci.yml`): it runs the same
// read/compare functions as packaging but touches no site, so a version drift
// fails at review time instead of at tag time, after the tag is already
// pushed. It also requires `web/nsh.json`'s `build` to be a positive integer:
// the app package build number is otherwise unchecked until a release.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, realpathSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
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

function readNshManifest(root) {
  const file = path.join(root, "web/nsh.json");
  let source;
  try {
    source = readFileSync(file, "utf8");
  } catch (error) {
    throw new Error(`web/nsh.json cannot be read (${asError(error)})`);
  }
  try {
    return JSON.parse(source);
  } catch (error) {
    throw new Error(`web/nsh.json is not valid JSON (${asError(error)})`);
  }
}

export function readNshManifestVersion(root) {
  const manifest = readNshManifest(root);
  if (typeof manifest.version !== "string" || manifest.version.length === 0) {
    throw new Error("web/nsh.json has no version");
  }
  return manifest.version;
}

/** The app package build number. NSH uses it to order app updates, so it must
 * be a positive integer: a string, zero, a fraction or a negative number is a
 * manifest bug, not a version the bundler can honour. */
export function readNshManifestBuild(root) {
  const manifest = readNshManifest(root);
  if (!Number.isInteger(manifest.build) || manifest.build <= 0) {
    throw new Error(
      `web/nsh.json build must be a positive integer (found ${JSON.stringify(manifest.build)})`,
    );
  }
  return manifest.build;
}

/** The one product-version contract: `cmd/keel/main.go`'s `var version` and
 * `web/nsh.json`'s `version` are the same release number, and the manifest's
 * `build` is a positive integer. Packaging and the PR gate both call this, so
 * review-time and tag-time cannot disagree about what a drift is. */
export function checkVersionDrift({ root = ROOT } = {}) {
  const productVersion = readProductVersion(root);
  const manifestVersion = readNshManifestVersion(root);
  if (productVersion !== manifestVersion) {
    throw new Error(`version drift: cmd/keel/main.go=${productVersion} web/nsh.json=${manifestVersion}`);
  }
  const build = readNshManifestBuild(root);
  return { productVersion, manifestVersion, build };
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

/** The release version stamped into the page: the full `vX.Y.Z` or
 * `vX.Y.Z-alpha.N` the workflow publishes. The source constant and nsh.json
 * stay the base `X.Y.Z` (alpha never bumps it); the injected fact and the
 * updater's identity are the full release version. With no override this is
 * the source constant (stable). */
export function resolveReleaseVersion(productVersion, releaseVersion) {
  const raw = (releaseVersion ?? process.env.KEEL_WEB_RELEASE_VERSION ?? "").trim();
  if (!raw) return productVersion;
  if (raw === productVersion) return raw;
  const alpha = raw.match(/^([0-9]+\.[0-9]+\.[0-9]+)-alpha\.([1-9][0-9]*)$/);
  if (!alpha || alpha[1] !== productVersion) {
    throw new Error(
      `release version ${raw} is neither the source version ${productVersion} nor alpha of it`,
    );
  }
  return raw;
}

/** Inject the facts into a packaged site and rewrite its index sidecars.
 * Returns the facts it wrote. Throws on any contract violation (version drift,
 * missing index), so the packaging step fails instead of shipping a guess. */
export function injectWebVersion({ root, outDir, nshVersion, releaseVersion }) {
  // Same read/compare as `--check`: the PR gate and packaging cannot disagree
  // about what a drift is.
  const { productVersion } = checkVersionDrift({ root });
  const stampedVersion = resolveReleaseVersion(productVersion, releaseVersion);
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
  const factFile = Buffer.from(buildInfoScript({ version: stampedVersion, nshVersion: resolvedNsh }), "utf8");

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

  return { webRoot, index, productVersion, releaseVersion: stampedVersion, nshVersion: resolvedNsh };
}

// A checkout can be reached through a symlinked path (`/Users/…/Development`
// → `/Users/…/Dev`), and `import.meta.url` is the real path. Comparing only
// the textual URL would make this CLI a no-op in that case — a gate that
// silently passes. Compare realpaths so the two sides always agree.
function isMainModule() {
  if (process.argv[1] === undefined) return false;
  const self = fileURLToPath(import.meta.url);
  const fromArgv = path.resolve(process.argv[1]);
  if (fromArgv === self) return true;
  try {
    return realpathSync(fromArgv) === realpathSync(self);
  } catch {
    return false;
  }
}

/** The product version a packaged web tree carries, read back from the
 *  build-info file the packaging step writes. */
export function readPackagedVersion(webRoot) {
  const file = path.join(webRoot, BUILD_INFO_FILE);
  const text = readFileSync(file, "utf8");
  const match = text.match(/__KEEL_VERSION__\s*=\s*("([^"]*)"|\d+)/);
  if (!match) {
    throw new Error(`${BUILD_INFO_FILE} carries no __KEEL_VERSION__; the payload was not stamped`);
  }
  return match[1].replace(/"/g, "");
}

const isMain = isMainModule();

if (isMain) {
  // `--check [repo-root]` is the PR gate: read and compare only, no site.
  if (process.argv[2] === "--check") {
    const root = process.argv[3] ? path.resolve(process.argv[3]) : ROOT;
    try {
      const { productVersion, manifestVersion, build } = checkVersionDrift({ root });
      console.log(
        `inject-web-version: versions agree (cmd/keel/main.go=${productVersion} web/nsh.json=${manifestVersion} build=${build})`,
      );
    } catch (error) {
      console.error(`inject-web-version: ${asError(error)}`);
      process.exit(1);
    }
    process.exit(0);
  }
  // `--verify <packaged-web-root>` answers "was this payload stamped with the
  // version we are about to publish?" It exists for the artifact-reuse path:
  // a reused run's web archive was built under some other tag, and publishing
  // it under this tag without checking would ship a binary whose reported
  // version disagrees with the release name.
  if (process.argv[2] === "--verify") {
    const webRoot = process.argv[3];
    if (!webRoot) {
      console.error("inject-web-version: --verify needs a packaged web root (and optional --expected <version>)");
      process.exit(2);
    }
    try {
      // A reused payload must carry the exact release version being published
      // (full vX.Y.Z-alpha.N for alpha, vX.Y.Z for stable). Without --expected
      // the source constant is the reference.
      let expected = readProductVersion(ROOT);
      if (process.argv[4] === "--expected") {
        if (!process.argv[5]) {
          console.error("inject-web-version: --expected needs a version");
          process.exit(2);
        }
        expected = process.argv[5];
      }
      const actual = readPackagedVersion(path.resolve(webRoot));
      if (actual !== expected) {
        throw new Error(
          `the payload says ${actual} but this tree is ${expected}; refusing to publish a reused artifact from another tag`,
        );
      }
      console.log(`inject-web-version: payload version ${actual} matches`);
    } catch (error) {
      console.error(`inject-web-version: ${asError(error)}`);
      process.exit(1);
    }
    process.exit(0);
  }
  const out = process.argv[2];
  if (!out) {
    console.error(
      "inject-web-version: usage: scripts/inject-web-version.mjs <packaged-web-root>\n" +
        "                    or: scripts/inject-web-version.mjs --check [repo-root]\n" +
        "                    or: scripts/inject-web-version.mjs --verify <root> [--expected <version>]",
    );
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
