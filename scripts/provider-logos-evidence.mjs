#!/usr/bin/env node
// Provider-logo evidence (issue #144, change keel-provider-logos).
//
// Serves two packaged web builds (the baseline and this change), drives the
// three surfaces the issue names — the provider list, the model cards and the
// bot model picker — at 1280 and 390, in dark and light appearance, and writes
// before/after pairs plus a machine-readable report into the change's
// evidence directory.
//
// It also proves the two states a screenshot alone cannot: a broken asset
// request falls back to the neutral placeholder, and a delayed load does not
// move the logo box (the no-layout-shift contract). Asset provenance is
// summarised in the report; the full table lives in docs/PROVIDER-LOGOS.md.
//
// Usage:
//   node scripts/provider-logos-evidence.mjs --before <packaged build> --after <packaged build>
//     [--base-commit <sha>] [--base-label <tag>] [--code-commit <sha>]
//     [--rebased-onto <sha>] [--previous-evidence-commit <sha>]
//     [--previous-evidence-note <text>] [--baseline-note <text>]
//   node scripts/provider-logos-evidence.mjs --self-test
//   node scripts/provider-logos-evidence.mjs --render-only   (re-render index.html from report.json)
//
// The report names phases relatively (`before · base <sha>`) and records the
// SHAs under `provenance`: no machine-local build path is written, so the
// checked-in report stays readable anywhere.
//
// Environment:
//   E2E_PORT         first loopback port to try (default 13750)
//   E2E_HEADLESS     "false" to watch the browser (default headless)
//   E2E_EVIDENCE     output directory (default the live change's evidence/)
//   PLAYWRIGHT_CORE  playwright-core path or module id
//   CHROME_PATH      Chrome/Chromium executable
//
// Exit codes: 0 all checks pass, 1 a check fails, 2 usage/setup error.

import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const CHANGE = "keel-provider-logos";
const SELF_TEST = process.argv[2] === "--self-test";
const args = process.argv.slice(2);
const argValue = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};
/** Provenance flags: machine-readable SHAs for the report. The build paths
 * themselves are not written into the report, so it stays portable. */
const PROVENANCE = {
  baseCommit: argValue("--base-commit"),
  baseLabel: argValue("--base-label"),
  codeCommit: argValue("--code-commit"),
  rebasedOnto: argValue("--rebased-onto"),
  previousEvidenceCommit: argValue("--previous-evidence-commit"),
  previousEvidenceNote: argValue("--previous-evidence-note"),
  baselineNote: argValue("--baseline-note"),
};
const shortSha = (sha) => (typeof sha === "string" && sha.length > 8 ? sha.slice(0, 8) : sha);
/** The phase labels a report carries: relative names plus the SHA they were
 * built at, never a machine-local path. */
const phaseLabel = (phase) => {
  const sha = phase === "before" ? PROVENANCE.baseCommit : PROVENANCE.codeCommit;
  return sha ? `${phase} · ${phase === "before" ? "base" : "code"} ${shortSha(sha)}` : phase;
};
/** The change's evidence directory: the live change while it is open, its
 * archive entry once it is archived. */
const evidenceRoot = () => {
  const live = join(REPO, "openspec/changes", CHANGE);
  if (existsSync(live)) return join(live, "evidence");
  const archive = join(REPO, "openspec/changes/archive");
  const entry = existsSync(archive) ? readdirSync(archive).find((name) => name.endsWith(`-${CHANGE}`)) : undefined;
  return entry ? join(archive, entry, "evidence") : join(REPO, "openspec/changes", CHANGE, "evidence");
};
const OUT = process.env.E2E_EVIDENCE || evidenceRoot();
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const VIEWPORTS = [
  { id: "1280", width: 1280, height: 900 },
  { id: "390", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];
const SURFACES = ["providers", "presets", "model-cards", "bot-picker"];
const BOXES = new Set([16, 20, 26]);

const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) return import(pathToFileURL(PLAYWRIGHT).href);
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".txt": "text/plain; charset=utf-8",
};

/** `nsh package -o DIR` writes DIR/<app>/index.html; accept either shape. */
function resolveBuild(argument) {
  if (!argument) return undefined;
  const absolute = resolve(argument);
  if (existsSync(join(absolute, "index.html"))) return absolute;
  if (!existsSync(absolute)) return undefined;
  const app = readdirSync(absolute).find((name) => existsSync(join(absolute, name, "index.html")));
  return app ? join(absolute, app) : undefined;
}

async function pickPort(start = Number(process.env.E2E_PORT || 13750)) {
  for (let port = start; port <= 13799; port += 1) {
    const free = await new Promise((resolveFree) => {
      const probe = createServer();
      probe.once("error", () => resolveFree(false));
      probe.listen(port, "127.0.0.1", () => probe.close(() => resolveFree(true)));
    });
    if (free) return port;
  }
  throw new Error("no free loopback port in 13750..13799");
}

function serve(port, root) {
  return new Promise((resolveServer, reject) => {
    const server = createServer((request, response) => {
      const parsed = new URL(request.url || "/", `http://127.0.0.1:${port}`);
      const path = decodeURIComponent(parsed.pathname);
      let file = join(root, path);
      if (path.endsWith("/")) file = join(file, "index.html");
      try {
        if (!statSync(file).isFile()) throw new Error("not a file");
      } catch {
        if (!path.includes(".")) file = join(root, "index.html");
        else {
          response.writeHead(404, { "Content-Type": "text/plain" });
          response.end("not found");
          return;
        }
      }
      response.writeHead(200, {
        "Content-Type": MIME[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
        "Cache-Control": "no-store",
      });
      createReadStream(file).pipe(response);
    });
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => resolveServer(server));
  });
}

/** Every node a selector names, its rounded box, and the images it contains. */
const logoMetrics = async (page, selector) =>
  page.evaluate((selector) => {
    const nodes = [...document.querySelectorAll(selector)];
    const boxes = new Map();
    let images = 0;
    let broken = 0;
    for (const node of nodes) {
      const rect = node.getBoundingClientRect();
      const key = `${Math.round(rect.width)}x${Math.round(rect.height)}`;
      boxes.set(key, (boxes.get(key) ?? 0) + 1);
      for (const image of node.querySelectorAll("img")) {
        images += 1;
        if (!image.complete || image.naturalWidth === 0) broken += 1;
      }
    }
    return {
      count: nodes.length,
      images,
      brokenImages: broken,
      boxes: Object.fromEntries([...boxes.entries()].sort()),
    };
  }, selector);

const overflow = (page) =>
  page.evaluate(() => ({
    inner: window.innerWidth,
    doc: document.documentElement.scrollWidth,
  }));

const waitForApp = async (page, selector, timeout = 30000) => {
  await page.waitForSelector(selector, { timeout });
  await page.waitForTimeout(450);
};

async function setAppearance(page, base, theme) {
  await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
  await waitForApp(page, '[data-testid="settings-page"]');
  await page.click('[data-testid="settings-section-appearance"]');
  await waitForApp(page, '[data-testid="settings-appearance"]');
  const radio = page.locator('[data-testid="settings-appearance-preference"] [role="radio"]').filter({
    hasText: theme === "dark" ? "深色" : "浅色",
  });
  await radio.first().click();
  await page.waitForTimeout(450);
}

/** Open one surface and leave it in the state the screenshot shows. */
const OPENERS = {
  providers: async (page, base) => {
    await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
    await waitForApp(page, '[data-testid="settings-page"]');
    await page.click('[data-testid="settings-section-models"]');
    await waitForApp(page, '[data-testid^="provider-card-"]');
    await page.locator('[data-testid^="provider-card-"]').first().scrollIntoViewIfNeeded();
    await page.waitForTimeout(500);
    return '[data-testid^="provider-logo-"]';
  },
  presets: async (page, base) => {
    await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
    await waitForApp(page, '[data-testid="settings-page"]');
    await page.click('[data-testid="settings-section-models"]');
    await waitForApp(page, '[data-testid^="provider-card-"]');
    await page.click('[data-testid="provider-add"]');
    await waitForApp(page, '[data-testid="provider-add-preset-openai"]');
    await page.waitForTimeout(500);
    return '[data-testid^="provider-add-preset-logo-"]';
  },
  "model-cards": async (page, base) => {
    await page.goto(`${base}/?fixture=1`, { waitUntil: "load" });
    await waitForApp(page, '[data-testid="workspace-shell"]');
    await page.locator('[data-testid^="session-row-"]').first().click();
    await waitForApp(page, '[data-testid="session-model-chip"]');
    await page.click('[data-testid="session-model-chip"]');
    await waitForApp(page, '[data-testid="session-model-picker"]');
    await page.waitForTimeout(400);
    return '[data-testid^="picker-provider-logo-"]';
  },
  "bot-picker": async (page, base) => {
    await page.goto(`${base}/bots?fixture=1`, { waitUntil: "load" });
    await waitForApp(page, '[data-testid="bots-head"]');
    await page.locator('[aria-label^="打开 Bot"]').first().click();
    await waitForApp(page, '[data-testid="bot-page"]');
    // Wide screens use the spine (bot-section-*), the phone a segmented
    // control (bot-segment-*); both name the same section.
    await page.locator('[data-testid="bot-section-work"], [data-testid="bot-segment-work"]').first().click();
    await waitForApp(page, '[data-testid="bot-work"]');
    await page.click('[data-testid="bot-default-model"]');
    await page.waitForTimeout(600);
    return '[data-testid="bot-default-model-logo"]';
  },
};

/** Capture one surface. The model-cards measurement is the union of the group
 * headers and the cards (two prefixes), so it is assembled here. */
async function capture(page, base, phase, theme, viewport, surface) {
  await page.setViewportSize({ width: viewport.width, height: viewport.height });
  const selector = await OPENERS[surface](page, base);
  const metrics = await logoMetrics(page, selector);
  if (surface === "model-cards") {
    const cards = await logoMetrics(page, '[data-testid^="picker-model-logo-"]');
    metrics.count += cards.count;
    metrics.images += cards.images;
    metrics.brokenImages += cards.brokenImages;
    for (const [key, count] of Object.entries(cards.boxes)) metrics.boxes[key] = (metrics.boxes[key] ?? 0) + count;
  }
  if (surface === "bot-picker") {
    const options = await logoMetrics(page, '[data-testid^="bot-default-model-option-logo-"]');
    metrics.count += options.count;
    metrics.images += options.images;
    metrics.brokenImages += options.brokenImages;
    for (const [key, count] of Object.entries(options.boxes)) metrics.boxes[key] = (metrics.boxes[key] ?? 0) + count;
  }
  const shot = join(OUT, "screens", phase, `${theme}-${viewport.id}-${surface}.png`);
  await page.screenshot({ path: shot });
  const overflowState = await overflow(page);
  return {
    phase,
    theme,
    viewport: viewport.id,
    surface,
    shot: `screens/${phase}/${theme}-${viewport.id}-${surface}.png`,
    ...metrics,
    overflow: overflowState,
  };
}

/** The fallback proof: abort every logo request, open the preset grid, and
 * check the boxes still exist at the same sizes with no broken images. */
async function captureBrokenAssets(page, base, phase, normalBoxes) {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.route("**/provider-logos/*", (route) => route.abort());
  await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
  await waitForApp(page, '[data-testid="settings-page"]');
  await page.click('[data-testid="settings-section-models"]');
  await waitForApp(page, '[data-testid^="provider-card-"]');
  await page.click('[data-testid="provider-add"]');
  await waitForApp(page, '[data-testid="provider-add-preset-openai"]');
  await page.waitForTimeout(800);
  const metrics = await logoMetrics(page, '[data-testid^="provider-add-preset-logo-"]');
  await page.screenshot({ path: join(OUT, "screens", phase, "broken-1280-presets.png") });
  await page.unroute("**/provider-logos/*");
  const sameBoxes = JSON.stringify(metrics.boxes) === JSON.stringify(normalBoxes);
  return {
    phase,
    kind: "broken-asset",
    shot: `screens/${phase}/broken-1280-presets.png`,
    ...metrics,
    sameBoxes,
  };
}

/** The no-layout-shift proof: delay every logo response, measure the boxes
 * before the image arrives, then after it has loaded. */
async function captureDelayedLoad(browser, base, phase, viewport) {
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 });
  await page.route("**/provider-logos/*", async (route) => {
    await new Promise((resolveDelay) => setTimeout(resolveDelay, 1800));
    await route.continue();
  });
  await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
  await waitForApp(page, '[data-testid="settings-page"]');
  await page.click('[data-testid="settings-section-models"]');
  await waitForApp(page, '[data-testid^="provider-card-"]');
  await page.click('[data-testid="provider-add"]');
  await waitForApp(page, '[data-testid="provider-add-preset-openai"]');
  const before = await logoMetrics(page, '[data-testid^="provider-add-preset-logo-"]');
  await page.waitForTimeout(2600);
  const after = await logoMetrics(page, '[data-testid^="provider-add-preset-logo-"]');
  await page.screenshot({ path: join(OUT, "screens", phase, "loaded-1280-presets.png") });
  await page.close();
  return {
    phase,
    kind: "delayed-load",
    viewport: viewport.id,
    shot: `screens/${phase}/loaded-1280-presets.png`,
    count: after.count,
    images: after.images,
    beforeBoxes: before.boxes,
    afterBoxes: after.boxes,
    sameBoxes: JSON.stringify(before.boxes) === JSON.stringify(after.boxes),
    loadedImages: after.images,
  };
}

/** A report is evidence only if both phases captured every surface. */
export function validateReport(report) {
  const problems = [];
  if (!report || typeof report !== "object") return ["not a report"];
  if (!Array.isArray(report.captures) || report.captures.length === 0) return ["no captures"];
  if (!report.phases || !report.phases.before || !report.phases.after) problems.push("both phases must be named");
  for (const theme of THEMES) {
    for (const viewport of VIEWPORTS) {
      for (const surface of SURFACES) {
        for (const phase of ["before", "after"]) {
          const found = report.captures.find(
            (capture) =>
              capture.phase === phase &&
              capture.theme === theme &&
              capture.viewport === viewport.id &&
              capture.surface === surface,
          );
          if (!found) problems.push(`${phase} ${theme} ${viewport.id} ${surface}: missing capture`);
          else if (!found.boxes || typeof found.boxes !== "object") problems.push(`${phase} ${theme} ${viewport.id} ${surface}: no boxes`);
        }
      }
    }
  }
  if (report.pass !== true) problems.push(`report did not pass (pass=${report.pass})`);
  return problems;
}

function selfTest() {
  const base = {
    phases: { before: "/a", after: "/b" },
    captures: [],
    pass: true,
  };
  const problemsEmpty = validateReport({ ...base });
  const problemsNoPass = validateReport({ ...base, pass: false });
  const valid = {
    ...base,
    captures: THEMES.flatMap((theme) =>
      VIEWPORTS.flatMap((viewport) =>
        SURFACES.flatMap((surface) => ["before", "after"].map((phase) => ({ phase, theme, viewport: viewport.id, surface, boxes: { "26x26": 1 } }))),
      ),
    ),
  };
  const problemsValid = validateReport(valid);
  if (problemsEmpty.length === 0) throw new Error("self-test: an empty report passed");
  if (problemsNoPass.length === 0) throw new Error("self-test: a failing report passed");
  if (problemsValid.length !== 0) throw new Error(`self-test: a complete report failed: ${problemsValid.join("; ")}`);
  console.log("provider-logos-evidence self-test: ok");
}

const htmlEscape = (text) =>
  String(text).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

function renderReport(report) {
  const captures = report.captures;
  const provenance = report.provenance && typeof report.provenance === "object" ? report.provenance : {};
  const baseSha = shortSha(provenance.baseCommit);
  const codeSha = shortSha(provenance.codeCommit);
  const rebaseSha = shortSha(provenance.rebasedOnto);
  const commitLine =
    baseSha && codeSha
      ? `Baseline <code>${htmlEscape(baseSha)}</code>${
          provenance.baseLabel ? ` (${htmlEscape(provenance.baseLabel)})` : ""
        } → after <code>${htmlEscape(codeSha)}</code>${
          rebaseSha ? `, rebased onto <code>${htmlEscape(rebaseSha)}</code>` : ""
        }.`
      : `Baseline <code>${htmlEscape(report.phases.before)}</code>,
  change <code>${htmlEscape(report.phases.after)}</code>.`;
  const previousEvidence = provenance.previousEvidenceCommit
    ? `<p class="summary">Previous evidence commit <code>${htmlEscape(shortSha(provenance.previousEvidenceCommit))}</code>${
        provenance.previousEvidenceNote ? `: ${htmlEscape(provenance.previousEvidenceNote)}` : "."
      }</p>`
    : "";
  const baselineNote = provenance.baselineNote
    ? `<p class="summary">Baseline note: ${htmlEscape(provenance.baselineNote)}</p>`
    : "";
  const rows = [];
  for (const theme of THEMES) {
    for (const viewport of VIEWPORTS) {
      for (const surface of SURFACES) {
        const before = captures.find((entry) => entry.phase === "before" && entry.theme === theme && entry.viewport === viewport.id && entry.surface === surface);
        const after = captures.find((entry) => entry.phase === "after" && entry.theme === theme && entry.viewport === viewport.id && entry.surface === surface);
        rows.push(`
        <section class="pair">
          <h3>${htmlEscape(surface)} · ${theme} · ${viewport.id}px</h3>
          <div class="shots">
            <figure><figcaption>${htmlEscape(report.phases.before)}</figcaption><img src="${htmlEscape(before?.shot ?? "")}" alt="before ${htmlEscape(surface)} ${theme} ${viewport.id}"></figure>
            <figure><figcaption>${htmlEscape(report.phases.after)}</figcaption><img src="${htmlEscape(after?.shot ?? "")}" alt="after ${htmlEscape(surface)} ${theme} ${viewport.id}"></figure>
          </div>
          <table class="metrics">
            <tr><th>phase</th><th>logos</th><th>images</th><th>broken</th><th>boxes</th><th>overflow</th></tr>
            ${[before, after].filter(Boolean).map((entry) => `<tr><td>${entry.phase}</td><td>${entry.count}</td><td>${entry.images}</td><td>${entry.brokenImages}</td><td>${htmlEscape(Object.keys(entry.boxes).join(", "))}</td><td>${entry.overflow.doc - entry.overflow.inner}px</td></tr>`).join("")}
          </table>
        </section>`);
      }
    }
  }
  const checkRows = report.checks
    .map((check) => `<tr class="${check.pass ? "pass" : "fail"}"><td>${check.pass ? "PASS" : "FAIL"}</td><td>${htmlEscape(check.id)}</td><td>${htmlEscape(check.detail)}</td></tr>`)
    .join("");
  const extras = report.extras
    .map(
      (extra) => `
      <section class="pair">
        <h3>${htmlEscape(extra.kind)} · ${htmlEscape(extra.phase)}</h3>
        <figure><img src="${htmlEscape(extra.shot)}" alt="${htmlEscape(extra.kind)}"><figcaption>logos ${extra.count ?? "-"} · images ${extra.images ?? "-"} · boxes ${htmlEscape(Object.keys(extra.boxes ?? extra.afterBoxes ?? {}).join(", "))}${extra.sameBoxes === undefined ? "" : extra.sameBoxes ? " · same boxes" : " · BOXES MOVED"}</figcaption></figure>
      </section>`,
    )
    .join("");
  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Provider logos evidence · ${htmlEscape(CHANGE)}</title>
<style>
  body { margin: 0; padding: 24px; background: #111; color: #ddd; font: 14px/1.5 ui-sans-serif, system-ui, -apple-system, "PingFang SC", sans-serif; }
  h1 { font-size: 22px; margin: 0 0 4px; }
  h2 { font-size: 17px; margin: 28px 0 8px; border-bottom: 1px solid #333; padding-bottom: 4px; }
  h3 { font-size: 14px; margin: 14px 0 8px; color: #bbb; }
  .summary { color: #aaa; max-width: 960px; }
  .shots { display: flex; gap: 12px; flex-wrap: wrap; }
  figure { margin: 0; flex: 1 1 420px; min-width: 280px; }
  figure img { width: 100%; height: auto; border: 1px solid #333; border-radius: 8px; background: #000; display: block; }
  figcaption { color: #999; font-size: 12px; margin: 4px 0; }
  table { border-collapse: collapse; margin: 8px 0 18px; font-size: 12px; }
  th, td { border: 1px solid #333; padding: 4px 8px; text-align: left; }
  th { color: #aaa; font-weight: 500; }
  tr.pass td:first-child { color: #4ade80; }
  tr.fail td:first-child { color: #f87171; }
  code { color: #fbbf24; }
</style>
</head>
<body>
<h1>Provider logos · before/after evidence</h1>
<p class="summary">
  Issue #144 (UI track #161), change <code>${htmlEscape(CHANGE)}</code>.
  ${commitLine}
  Captured ${htmlEscape(report.generatedAt)} with playwright-core + Chrome at
  deviceScaleFactor 2. Phase labels are relative (no machine-local build
  paths); the full SHAs stay in <code>report.json</code>'s provenance block.
  Assets: 12 vendors from
  <code>@lobehub/icons-static-svg@1.107.0</code> (MIT, Copyright © LobeHub);
  <code>apikeyfan</code>/<code>wandapi</code> keep the neutral placeholder.
  zcode's <code>app.asar</code> assets were not copied (no recorded
  redistribution grant). Full table: <code>docs/PROVIDER-LOGOS.md</code>.
</p>
${previousEvidence}
${baselineNote}

<h2>Checks</h2>
<table><tr><th>result</th><th>check</th><th>detail</th></tr>${checkRows}</table>
<p class="summary">Overall: <strong>${report.pass ? "PASS" : "FAIL"}</strong></p>

<h2>Before / after</h2>
${rows.join("")}

<h2>Fallback and load states</h2>
${extras}
</body>
</html>
`;
}

async function run() {
  if (SELF_TEST) {
    selfTest();
    return 0;
  }
  if (process.argv[2] === "--render-only") {
    const report = JSON.parse(readFileSync(join(OUT, "report.json"), "utf8"));
    writeFileSync(join(OUT, "index.html"), renderReport(report));
    console.log(`provider-logos evidence: re-rendered ${join(OUT, "index.html")}`);
    return 0;
  }
  const beforeDir = resolveBuild(argValue("--before"));
  const afterDir = resolveBuild(argValue("--after"));
  if (!beforeDir || !afterDir) {
    console.error("usage: node scripts/provider-logos-evidence.mjs --before <build> --after <build>");
    console.error("       (each build directory must contain <app>/index.html or index.html)");
    return 2;
  }
  const { chromium } = await loadPlaywright();
  mkdirSync(join(OUT, "screens"), { recursive: true });
  for (const phase of ["before", "after"]) {
    const dir = join(OUT, "screens", phase);
    if (existsSync(dir)) for (const file of readdirSync(dir)) if (file.endsWith(".png")) rmSync(join(dir, file));
  }

  const captures = [];
  const extras = [];
  const checks = [];
  const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });
  const startPort = Number(process.env.E2E_PORT || 13750);
  let port = startPort;
  try {
    for (const [phase, dist] of [
      ["before", beforeDir],
      ["after", afterDir],
    ]) {
      port = await pickPort(port);
      const server = await serve(port, dist);
      const base = `http://127.0.0.1:${port}`;
      const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 });
      const errors = [];
      page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
      try {
        for (const theme of THEMES) {
          await setAppearance(page, base, theme);
          for (const viewport of VIEWPORTS) {
            for (const surface of SURFACES) {
              const entry = await capture(page, base, phase, theme, viewport, surface);
              captures.push(entry);
              checks.push({
                id: `${phase} ${theme} ${viewport.id} ${surface} overflow`,
                pass: entry.overflow.doc - entry.overflow.inner <= 1,
                detail: `document ${entry.overflow.doc}px vs window ${entry.overflow.inner}px`,
              });
              if (phase === "after") {
                checks.push({
                  id: `${phase} ${theme} ${viewport.id} ${surface} logos`,
                  pass: entry.count > 0,
                  detail: `${entry.count} ProviderLogo boxes`,
                });
                checks.push({
                  id: `${phase} ${theme} ${viewport.id} ${surface} images`,
                  pass: entry.brokenImages === 0,
                  detail: `${entry.images} loaded image(s), ${entry.brokenImages} broken`,
                });
                checks.push({
                  id: `${phase} ${theme} ${viewport.id} ${surface} token boxes`,
                  pass: Object.keys(entry.boxes).every((key) => {
                    const [width, height] = key.split("x").map(Number);
                    return width === height && BOXES.has(width);
                  }),
                  detail: `boxes ${Object.keys(entry.boxes).join(", ") || "none"}`,
                });
              }
            }
          }
        }
        // Fallback: abort every logo request and confirm the tiles still exist.
        const normal = captures.find(
          (entry) => entry.phase === phase && entry.theme === "light" && entry.viewport === "1280" && entry.surface === "presets",
        );
        const broken = await captureBrokenAssets(page, base, phase, normal?.boxes ?? {});
        extras.push(broken);
        if (phase === "after") {
          checks.push({ id: "after broken asset keeps boxes", pass: broken.sameBoxes, detail: `normal ${JSON.stringify(normal?.boxes)} vs broken ${JSON.stringify(broken.boxes)}` });
          checks.push({ id: "after broken asset has no broken image", pass: broken.brokenImages === 0, detail: `${broken.images} image(s), ${broken.brokenImages} broken` });
        }
        // A fresh page so the delayed requests are not already in the cache.
        const delayed = await captureDelayedLoad(browser, base, phase, VIEWPORTS[0]);
        extras.push(delayed);
        if (phase === "after") {
          checks.push({ id: "after delayed load keeps boxes", pass: delayed.sameBoxes, detail: `before ${JSON.stringify(delayed.beforeBoxes)} vs after ${JSON.stringify(delayed.afterBoxes)}` });
          checks.push({ id: "after delayed load loads images", pass: delayed.loadedImages > 0, detail: `${delayed.loadedImages} image(s)` });
        }
      } finally {
        await page.close();
        server.close();
      }
      checks.push({ id: `${phase} no page errors`, pass: errors.length === 0, detail: errors.join("; ") || "none" });
      port += 1;
    }
  } finally {
    await browser.close();
  }

  const provenance = {};
  for (const [key, value] of Object.entries(PROVENANCE)) {
    if (value !== undefined) provenance[key] = value;
  }
  if (Object.keys(provenance).length > 0) {
    provenance.captures = captures.length;
    provenance.checks = checks.length;
    provenance.reproduce =
      "node scripts/provider-logos-evidence.mjs --before <build at baseCommit> --after <build at codeCommit>";
    provenance.selfTest = "node scripts/provider-logos-evidence.mjs --self-test";
  }
  const report = {
    change: CHANGE,
    issue: 144,
    generatedAt: new Date().toISOString(),
    phases: { before: phaseLabel("before"), after: phaseLabel("after") },
    captures,
    extras,
    checks,
    pass: checks.every((check) => check.pass),
    ...(Object.keys(provenance).length > 0 ? { provenance } : {}),
  };
  const problems = validateReport(report);
  if (problems.length) report.pass = false;
  writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(join(OUT, "index.html"), renderReport(report));
  console.log(`provider-logos evidence: ${report.pass ? "PASS" : "FAIL"} (${captures.length} captures, ${checks.length} checks)`);
  if (problems.length) console.error(problems.join("\n"));
  for (const check of checks.filter((entry) => !entry.pass)) console.error(`FAIL ${check.id}: ${check.detail}`);
  return report.pass ? 0 : 1;
}

try {
  process.exitCode = await run();
} catch (error) {
  console.error(error instanceof Error ? error.stack : String(error));
  process.exitCode = 1;
}
