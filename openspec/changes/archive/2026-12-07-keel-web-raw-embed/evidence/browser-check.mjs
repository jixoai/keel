#!/usr/bin/env node
// Browser evidence for keel-web-raw-embed.
//
// Loads the Keel web UI from an already-running server and records:
//   - a full-page screenshot at desktop and phone widths;
//   - whether the app shell mounted and whether any request failed;
//   - content-type / content-encoding / byte length for one hashed JS asset
//     and the hashed NSH wasm entry, fetched from inside the browser.
//
// Required env:
//   E2E_BASE          http://127.0.0.1:<port>
//   E2E_VARIANT       full | raw-only
//   E2E_OUT           directory for JSON + screenshots
//   PLAYWRIGHT_CORE   path to playwright-core/index.mjs
// Optional:
//   E2E_CHROME        Chrome executable (default: Google Chrome on macOS)
//   E2E_JS_ASSET      default /app.1e3b15fd93.js
//   E2E_WASM_ASSET    default /nsh.1d9dbf9c23.wasm
import fs from "node:fs";
import path from "node:path";

const BASE = (process.env.E2E_BASE || "").replace(/\/$/, "");
const VARIANT = process.env.E2E_VARIANT || "raw-only";
const OUT = process.env.E2E_OUT || "";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "";
const CHROME =
  process.env.E2E_CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const JS_ASSET = process.env.E2E_JS_ASSET || "/app.1e3b15fd93.js";
const WASM_ASSET = process.env.E2E_WASM_ASSET || "/nsh.1d9dbf9c23.wasm";
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";

if (!BASE) throw new Error("E2E_BASE is required");
if (!OUT) throw new Error("E2E_OUT is required");
if (!PLAYWRIGHT) throw new Error("PLAYWRIGHT_CORE is required");
fs.mkdirSync(OUT, { recursive: true });

const report = {
  variant: VARIANT,
  base: BASE,
  startedAt: new Date().toISOString(),
  screenshots: [],
  checks: [],
  consoleErrors: [],
  pageErrors: [],
  failedRequests: [],
  assets: {},
  pass: false,
};

const check = (label, ok, detail) => {
  report.checks.push({ label, ok: Boolean(ok), detail: detail ?? null });
  if (!ok) console.error(`FAIL ${label}: ${JSON.stringify(detail)}`);
  return Boolean(ok);
};

const playwright = await import(PLAYWRIGHT);
const browser = await playwright.chromium.launch({ executablePath: CHROME, headless: HEADLESS });

try {
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 390, height: 844 },
  ]) {
    const page = await browser.newPage({ viewport });
    page.on("console", (message) => {
      if (message.type() === "error" && !message.text().includes("favicon")) {
        report.consoleErrors.push(message.text());
      }
    });
    page.on("pageerror", (error) => report.pageErrors.push(String(error)));
    page.on("requestfailed", (request) => {
      if (!request.url().includes("favicon")) {
        report.failedRequests.push({
          url: request.url(),
          failure: request.failure()?.errorText ?? "",
        });
      }
    });

    await page.goto(`${BASE}/`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector('[data-testid="keel-system-bar"]', { timeout: 30_000 });
    await page.waitForTimeout(1_200);

    const shell = await page.evaluate(() => ({
      title: document.title,
      systemBar: Boolean(document.querySelector('[data-testid="keel-system-bar"]')),
      text: document.body ? document.body.innerText.slice(0, 600) : "",
      buttons: document.querySelectorAll('[role="button"], button').length,
    }));
    check(`${VARIANT} ${viewport.width}: app shell mounted`, shell.systemBar, shell);
    check(`${VARIANT} ${viewport.width}: no console errors`, report.consoleErrors.length === 0, report.consoleErrors);
    check(`${VARIANT} ${viewport.width}: no page errors`, report.pageErrors.length === 0, report.pageErrors);
    check(`${VARIANT} ${viewport.width}: no failed requests`, report.failedRequests.length === 0, report.failedRequests);

    if (viewport.width === 1440) {
      report.assets = await page.evaluate(
        async ({ js, wasm }) => {
          const probe = async (url) => {
            const response = await fetch(url, { headers: { "Accept-Encoding": "br, gzip" } });
            const body = await response.arrayBuffer();
            return {
              url,
              status: response.status,
              contentType: response.headers.get("content-type"),
              contentEncoding: response.headers.get("content-encoding"),
              contentLength: body.byteLength,
            };
          };
          return { js: await probe(js), wasm: await probe(wasm) };
        },
        { js: JS_ASSET, wasm: WASM_ASSET },
      );
      for (const [name, asset] of Object.entries(report.assets)) {
        check(`${VARIANT}: ${name} status 200`, asset.status === 200, asset);
        check(`${VARIANT}: ${name} has a real MIME type`, Boolean(asset.contentType) && asset.contentType !== "application/octet-stream", asset);
        if (VARIANT === "raw-only") {
          check(`${VARIANT}: ${name} has no Content-Encoding`, !asset.contentEncoding, asset);
        }
      }
    }

    const file = `${VARIANT}-${viewport.width}.png`;
    await page.screenshot({ path: path.join(OUT, file), fullPage: true });
    report.screenshots.push({ viewport: `${viewport.width}x${viewport.height}`, file });
    await page.close();
  }
  report.pass = report.checks.every((entry) => entry.ok);
} finally {
  await browser.close();
}

fs.writeFileSync(path.join(OUT, `browser-${VARIANT}.json`), JSON.stringify(report, null, 2) + "\n");
console.log(`browser ${VARIANT}: ${report.pass ? "PASS" : "FAIL"} (${OUT})`);
process.exit(report.pass ? 0 : 1);
