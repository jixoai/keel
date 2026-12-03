#!/usr/bin/env node
// Real screenshots of the packaged web build for the Open Intelligent catalog
// (change keel-open-intelligent-plugin, task 5.4).
//
//   cd web && nsh package --target web -o dist/web
//   (cd dist/web/Keel && python3 -m http.server 13691 --bind 127.0.0.1)
//   PLAYWRIGHT_CORE=/path/to/playwright-core/index.mjs node scripts/open-intelligent-evidence.mjs
//
// The fixture transport is the only launch parameter; no credential is read or
// written. Output defaults to the change's evidence directory.
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const BASE = (process.env.E2E_BASE || "http://127.0.0.1:13691").replace(/\/$/, "");
const OUT =
  process.env.E2E_EVIDENCE ||
  fileURLToPath(new URL("../../openspec/changes/keel-open-intelligent-plugin/evidence/screens/", import.meta.url));
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
mkdirSync(OUT, { recursive: true });

const { chromium } = await import(PLAYWRIGHT);
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 }, deviceScaleFactor: 1.5 });
const report = {
  base: BASE,
  screenshots: [],
  consoleErrors: [],
  pageErrors: [],
  failedRequests: [],
  ignoredFailedRequests: [],
  checks: [],
};
page.on("pageerror", (error) => report.pageErrors.push(error.message));
page.on("console", (message) => {
  if (message.type() === "error") report.consoleErrors.push(message.text());
});
page.on("requestfailed", (request) => {
  const error = request.failure()?.errorText ?? "";
  const line = `${request.method()} ${request.url()} ${error}`;
  // A navigation cancels in-flight wasm/js fetches (ERR_ABORTED) and the
  // single-process harness can reset one (ERR_CONNECTION_RESET). Those are
  // recorded separately; only a real 4xx/5xx or a stable resource failure
  // fails the run.
  if (error.includes("ERR_ABORTED") || error.includes("ERR_CONNECTION_RESET")) {
    report.ignoredFailedRequests.push(line);
    return;
  }
  report.failedRequests.push(line);
});

const check = (label, ok, detail = null) => {
  report.checks.push({ label, ok: Boolean(ok), detail });
  if (!ok) console.error(`FAIL ${label}${detail ? `: ${JSON.stringify(detail)}` : ""}`);
};

const shot = async (name, label) => {
  await page.waitForTimeout(300);
  const file = join(OUT, name);
  await page.screenshot({ path: file });
  report.screenshots.push({ file: name, label });
  console.log(`shot ${name}`);
};

const resetScroll = async () => {
  await page.evaluate(() => {
    for (const element of document.querySelectorAll("*")) {
      if (element.scrollHeight > element.clientHeight + 20) element.scrollTop = 0;
    }
  });
  await page.waitForTimeout(250);
};

const section = async (id) => {
  await page.click(`[data-testid="oi-section-${id}"]`);
  await resetScroll();
};

const gotoCatalog = async () => {
  for (let attempt = 0; attempt < 3; attempt += 1) {
    try {
      await page.goto(`${BASE}/?fixture=1`, { waitUntil: "networkidle" });
      await page.waitForSelector('[data-testid="keel-system-bar"]', { timeout: 20_000 });
      break;
    } catch (error) {
      if (attempt === 2) throw error;
      await page.waitForTimeout(900);
    }
  }
  await page.click('[data-testid="books-settings"]');
  await page.waitForSelector('[data-testid="settings-page"]');
  await page.click('[data-testid="settings-section-plugins"]');
  await page.getByRole("button", { name: "打开插件页" }).click();
  await page.waitForSelector('[data-testid="plugins-page"]');
};

// 1. The Plugins page entry: the builtin card is visible without an inventory
//    enable step, next to the server inventory.
await gotoCatalog();
await page.waitForSelector('[data-testid="plugins-open-intelligent"]');
check("builtin card is default visible", true);
await shot("01-plugins-entry.png", "Plugins page with the built-in catalog card");

// 2. The catalog, Foundations.
await page.click('[data-testid="open-intelligent-open"]');
await page.waitForSelector('[data-testid="open-intelligent-catalog"]');
await page.waitForSelector('[data-testid="oi-section-foundations"]');
check("catalog route renders", true);
await shot("02-catalog-foundations.png", "Catalog default: Foundations, Button and status surfaces");

// 3. Forms (Input states).
await section("forms");
await shot("03-catalog-forms.png", "Form controls: Input default/invalid/disabled and fields");

// 4. Overlays, default and Dialog open.
await section("overlays");
await shot("04-catalog-overlays.png", "Overlays: dialog, alert, drawer, popover cards");
await page.getByText("Open dialog", { exact: true }).first().scrollIntoViewIfNeeded();
const trigger = await page.getByRole("button", { name: "Open dialog" }).first().boundingBox();
if (!trigger) throw new Error("no Open dialog trigger");
await page.mouse.click(trigger.x + trigger.width / 2, trigger.y + trigger.height / 2);
await page.waitForSelector("text=Project details");
await shot("05-catalog-dialog-open.png", "Dialog open over the catalog (native modal)");
await page.keyboard.press("Escape");
await page.waitForTimeout(500);

// 5. Tabs.
await section("navigation");
await shot("06-catalog-tabs.png", "Navigation: Tabs (line and pill) and accordion");

// 6. DataTable and data widgets.
await section("data");
await shot("07-catalog-data.png", "Data display: stats and the virtualized DataTable");
await page.getByText("Code block", { exact: true }).scrollIntoViewIfNeeded();
await page.waitForTimeout(400);
await shot("08-catalog-data-lower.png", "Data display lower half: chart, timeline, waterfall and code block");

// 7. The five-state vocabulary, one image per face.
await section("layout");
await page.getByText("权限不足", { exact: true }).first().click();
await shot("09-catalog-state-permission.png", "Five faces: permission denied");
await page.getByText("错", { exact: true }).first().click();
await shot("10-catalog-state-error.png", "Five faces: error with retry");
await page.getByText("空", { exact: true }).first().click();
await shot("11-catalog-state-empty.png", "Five faces: empty");
await page.getByText("加载", { exact: true }).first().click();
await shot("12-catalog-state-loading.png", "Five faces: loading");
await page.getByText("成功", { exact: true }).first().click();
await shot("13-catalog-state-success.png", "Five faces: success");

// 9. Blocked entries.
await section("blocked");
await shot("14-catalog-blocked.png", "Blocked entries with reasons and alternatives");

// 10. Media: MediaImage is a real imported asset, not a placeholder.
await section("media");
await shot("15-catalog-media.png", "Media: carousel, color picker, resizable, scroll area");
await page.getByText("Image", { exact: true }).scrollIntoViewIfNeeded();
await page.waitForTimeout(400);
await shot("15b-catalog-media-image.png", "Media lower: MediaImage with a real imported asset");

// 11. Search with no match: the page's own empty state.
const search = page.locator('[data-testid="oi-search"]');
const searchInput = (await search.evaluate((element) => element.tagName)) === "INPUT"
  ? search
  : page.locator('[data-testid="oi-search"] input');
await searchInput.fill("zzzz-not-a-component");
await page.waitForTimeout(500);
await shot("16-catalog-search-empty.png", "Search with no match (page empty state)");
await searchInput.fill("");

// 12. Narrow (390 px): category select, stacked cards, key forms.
await section("forms");
await page.setViewportSize({ width: 390, height: 844 });
await page.waitForTimeout(600);
await shot("17-catalog-narrow-forms.png", "Narrow 390 px catalog: category select and stacked form cards");
await page.setViewportSize({ width: 1440, height: 1000 });
await page.waitForTimeout(500);

const overflowAt = async (label) => {
  const value = await page.evaluate(() => ({
    inner: window.innerWidth,
    doc: document.documentElement.scrollWidth,
  }));
  check(`${label}: no horizontal overflow`, value.doc <= value.inner, value);
};

// The narrow catalog must not overflow on the media/data/layout sections
// either, not just the Plugins page.
for (const id of ["data", "media", "layout"]) {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await section(id);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForTimeout(500);
  await overflowAt(`catalog ${id} at 390 px`);
}

// 13. Back to the Plugins page at narrow width: the entry card remains usable.
await page.setViewportSize({ width: 1440, height: 1000 });
await page.click('[data-testid="plugins-back"]');
await page.waitForSelector('[data-testid="plugins-open-intelligent"]');
await page.setViewportSize({ width: 390, height: 844 });
await page.waitForTimeout(600);
await shot("18-plugins-entry-narrow.png", "Plugins page at 390 px with the built-in catalog card");
await overflowAt("plugins entry at 390 px");

check("no page errors", report.pageErrors.length === 0, report.pageErrors);
check("no failed requests", report.failedRequests.length === 0, report.failedRequests);

writeFileSync(join(OUT, "report.json"), JSON.stringify(report, null, 2));
await browser.close();
console.log(`done: ${report.screenshots.length} screenshots in ${OUT}`);
if (report.pageErrors.length || report.failedRequests.length) process.exitCode = 1;
