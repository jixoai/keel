#!/usr/bin/env node
// Evidence capture for issue #327 (theme-neutral identity icon palettes).
//
// It drives a packaged web build in fixture mode (?fixture=1) at 1280 and 390 in
// dark and light: open Projects, snapshot the list, create a project with
// text + dots + a gradient, snapshot the editor preview, submit, then snapshot
// the saved project logo. The preview and the stored blob are hashed from their
// image bytes; equality proves preview and save share one palette, and equal
// hashes across dark/light prove the palette is theme-neutral.
//
// Requirements: Chrome + playwright-core (PLAYWRIGHT_CORE or --playwright),
// and a packaged build (nsh package --target web). The static server is local
// to this script and is closed with the browser.
import http from "node:http";
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { createRequire } from "node:module";

const args = process.argv.slice(2);
const argOf = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};
const WEB_DIR = argOf("--web-dir") || process.env.E2E_WEB_DIR;
const OUT_DIR = argOf("--out-dir");
const LABEL = argOf("--label") ?? "capture";
const CODE_HEAD = argOf("--code-head") || process.env.E2E_CODE_HEAD || "";
const PACKAGE_COMMAND = argOf("--package-command") || process.env.E2E_PACKAGE_COMMAND || "";
const PLAYWRIGHT = argOf("--playwright") || process.env.PLAYWRIGHT_CORE || "playwright-core";
const CHROME = argOf("--chrome") || process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
if (!WEB_DIR || !OUT_DIR) throw new Error("usage: node capture.mjs --web-dir <dir> --out-dir <dir> [--label <name>] [--code-head <sha>]");
const ROOT = path.resolve(WEB_DIR);
if (!fs.existsSync(path.join(ROOT, "index.html"))) throw new Error(`not a packaged web build: ${ROOT}`);
const PORT = Number(process.env.E2E_PORT || 13680);
const SCREENS = path.join(OUT_DIR, "screens");
const ICONS = path.join(OUT_DIR, "icons");
fs.mkdirSync(SCREENS, { recursive: true });
fs.mkdirSync(ICONS, { recursive: true });

const requireFromHere = createRequire(import.meta.url);
let chromium;
try {
  ({ chromium } = requireFromHere(requireFromHere.resolve(PLAYWRIGHT)));
} catch (error) {
  throw new Error(`playwright-core is not resolvable; set PLAYWRIGHT_CORE or --playwright (${error.message})`);
}

const TYPES = { ".html": "text/html", ".js": "text/javascript", ".mjs": "text/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".webmanifest": "application/manifest+json", ".png": "image/png", ".svg": "image/svg+xml", ".woff2": "font/woff2", ".bin": "application/octet-stream" };
const server = http.createServer((req, res) => {
  const url = new URL(req.url, "http://127.0.0.1");
  let pathname = decodeURIComponent(url.pathname);
  if (pathname === "/") pathname = "/index.html";
  const file = path.join(ROOT, pathname);
  if (!file.startsWith(ROOT)) { res.writeHead(403); res.end(); return; }
  fs.readFile(file, (error, data) => {
    if (error) { res.writeHead(404); res.end("not found"); return; }
    res.writeHead(200, { "content-type": TYPES[path.extname(file)] ?? "application/octet-stream", "cache-control": "no-store" });
    res.end(data);
  });
});
await new Promise((resolve) => server.listen(PORT, "127.0.0.1", resolve));

const sha = (buffer) => crypto.createHash("sha256").update(buffer).digest("hex");
const bytesOfImage = async (page, src) => Buffer.from(await page.evaluate(async (source) => {
  const response = await fetch(source);
  const buffer = await response.arrayBuffer();
  let binary = "";
  for (const byte of new Uint8Array(buffer)) binary += String.fromCharCode(byte);
  return btoa(binary);
}, src), "base64");

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const results = [];
try {
  for (const scheme of ["dark", "light"]) {
    for (const width of [1280, 390]) {
      const height = width === 1280 ? 900 : 844;
      const context = await browser.newContext({ viewport: { width, height }, colorScheme: scheme, deviceScaleFactor: 1 });
      await context.addInitScript(({ scheme: next }) => {
        localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", next);
      }, { scheme });
      const page = await context.newPage();
      const errors = [];
      page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
      page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
      const name = "主题中性验证";
      const base = `${LABEL}-${scheme}-${width}`;
      await page.goto(`http://127.0.0.1:${PORT}/?fixture=1`, { waitUntil: "load" });
      await page.locator('[data-testid="work-mode-projects"]').waitFor({ timeout: 30000 });
      await page.locator('[data-testid="work-mode-projects"]').click();
      await page.waitForTimeout(700);
      await page.screenshot({ path: path.join(SCREENS, `${base}-projects-before.png`) });

      await page.locator('[data-testid="work-new-project"]').click({ force: true });
      await page.waitForTimeout(700);
      await page.locator('[data-testid="project-name"] input').fill(name);
      await page.locator('[data-testid="project-logo-text"] input').fill("🚀发");
      await page.getByText("点阵", { exact: true }).click();
      await page.locator('[data-testid="project-logo-gradient-start"] input').fill("#2563eb");
      await page.locator('[data-testid="project-logo-gradient-end"] input').fill("#14b8a6");
      await page.waitForTimeout(1500);
      const previewSrc = await page.locator('[data-testid="project-logo-preview-image"] img').getAttribute("src");
      if (!previewSrc) throw new Error(`${base}: preview image source missing`);
      const previewBytes = await bytesOfImage(page, previewSrc);
      fs.writeFileSync(path.join(ICONS, `${base}-preview.png`), previewBytes);
      await page.screenshot({ path: path.join(SCREENS, `${base}-project-create.png`) });

      await page.locator('[data-testid="project-create-submit"]').click({ force: true });
      await page.waitForTimeout(3500);
      const row = page.locator('[data-testid="work-projects-list"] [data-testid^="work-project-"]').filter({ hasText: name }).first();
      await row.waitFor({ timeout: 15000 });
      const storedSrc = await row.locator('[data-testid="project-stored-logo"] img').first().getAttribute("src");
      if (!storedSrc) throw new Error(`${base}: stored project image source missing`);
      const storedBytes = await bytesOfImage(page, storedSrc);
      fs.writeFileSync(path.join(ICONS, `${base}-stored.png`), storedBytes);
      await page.screenshot({ path: path.join(SCREENS, `${base}-projects-after.png`) });

      results.push({
        scheme,
        width,
        name,
        preview: { bytes: previewBytes.length, sha256: sha(previewBytes), srcKind: previewSrc.split(":")[0] },
        stored: { bytes: storedBytes.length, sha256: sha(storedBytes), srcKind: storedSrc.split(":")[0] },
        sameBytes: previewBytes.equals(storedBytes),
        errors,
      });
      console.log(`${base}: preview ${sha(previewBytes).slice(0, 16)} stored ${sha(storedBytes).slice(0, 16)} equal=${previewBytes.equals(storedBytes)} errors=${errors.length}`);
      await context.close();
    }
  }
} finally {
  await browser.close();
  server.close();
}

const previewHashes = new Set(results.map((entry) => entry.preview.sha256));
const summary = {
  label: LABEL,
  codeHead: CODE_HEAD,
  packageCommand: PACKAGE_COMMAND,
  webDir: ROOT,
  generatedAt: new Date().toISOString(),
  fixtureUrl: `http://127.0.0.1:${PORT}/?fixture=1`,
  recipe: { text: "🚀发", pattern: "dots", gradientStart: "#2563eb", gradientEnd: "#14b8a6", angle: 135, shape: "rounded" },
  results,
  allPreviewStoredEqual: results.length === 4 && results.every((entry) => entry.sameBytes),
  distinctPreviewHashes: [...previewHashes],
  themeIndependent: results.length === 4 && previewHashes.size === 1,
  pageErrors: results.flatMap((entry) => entry.errors),
  uncovered: results.some((entry) => entry.errors.length > 0) ? results.flatMap((entry) => entry.errors) : [],
};
fs.writeFileSync(path.join(OUT_DIR, "summary.json"), `${JSON.stringify(summary, null, 2)}\n`);
console.log(JSON.stringify({
  allPreviewStoredEqual: summary.allPreviewStoredEqual,
  themeIndependent: summary.themeIndependent,
  previewHashes: summary.distinctPreviewHashes,
  pageErrors: summary.pageErrors,
}, null, 2));
