#!/usr/bin/env node
// Evidence capture for feat-components-preview-pages-p1 (#478 / #464).
//
// Packages the full standalone ComponentsPreview host (`web/preview-app.tsx`,
// app directory `web/` so the real production screens' assets are inside it)
// and captures every page/page-level composite entry declared by the real
// preview manifest across every supported state/variant at 1280x800 and
// 390x844 in dark and light. It also drives real interactions (conversation
// tool fold, WorkNavigation mode switch, SessionList source filter).
//
// Usage:
//   cd web && PATH=<rust-toolchain>:<wasm-bindgen>:$PATH \
//     nsh package --target web preview-app.tsx -o /tmp/keel-pages-p1-preview
//   node openspec/changes/feat-components-preview-pages-p1/evidence/capture.mjs \
//     --dist /tmp/keel-pages-p1-preview/Keel --run-id 20261218-pages-p1
//
// The expected matrix is read from the real manifest; UNCOVERED is computed
// from the checks and screenshots this run actually produced. Any failed
// check, missing shot or source dirt outside the evidence directory exits 1.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import net from "node:net";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const DIST = path.resolve(arg("dist", "/tmp/keel-pages-p1-preview/Keel"));
const RUN_ID = arg("run-id", "20261218-pages-p1");
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
if (!fs.existsSync(path.join(DIST, "index.html"))) {
  console.error(`missing packaged preview index.html: ${DIST}`);
  process.exit(2);
}
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const EVIDENCE_DIR = "openspec/changes/feat-components-preview-pages-p1/evidence";
const SOURCE_DIRTY = execFileSync("git", [
  "-C", ROOT, "status", "--porcelain", "--untracked-files=all", "--",
  ".", `:(exclude)${EVIDENCE_DIR}`,
], { encoding: "utf8" }).trim().length > 0;
const git = (cmdArgs) => execFileSync("git", ["-C", ROOT, ...cmdArgs], { encoding: "utf8" }).trim();
const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const dirHash = (dir) => {
  const hash = createHash("sha256");
  const walk = (current) => {
    for (const entry of fs.readdirSync(current, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const full = path.join(current, entry.name);
      if (entry.isDirectory()) walk(full);
      else {
        hash.update(path.relative(dir, full));
        hash.update("\0");
        hash.update(fs.readFileSync(full));
        hash.update("\0");
      }
    }
  };
  walk(dir);
  return hash.digest("hex");
};

const SOURCE_FILES = [
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/preview/pages-coverage.md",
  "web/kit/preview/pages-coverage.generated.ts",
  "web/kit/preview/preview-registry.generated.tsx",
  "web/kit/preview/pages-registry.generated.tsx",
  "web/kit/preview/components-canvas.tsx",
  "web/kit/ComponentsPreview.tsx",
  "web/kit/preview/pages/fixture.ts",
  "web/kit/preview/pages/conversation-preview.tsx",
  "web/kit/preview/pages/work-navigation-preview.tsx",
  "web/kit/preview/pages/session-list-preview.tsx",
  "web/preview-app.tsx",
  "web/kit/gen-registry.mjs",
  "scripts/pages-coverage.mjs",
];

// ---------------------------------------------------------------------------
// The matrix comes from the real preview manifest (TypeScript parser, the same
// fallback gen-registry uses).

const ts = (() => {
  const require = createRequire(import.meta.url);
  try { return require("typescript"); } catch {
    try { return createRequire(require.resolve("@fission-ai/openspec"))("typescript"); }
    catch { throw new Error("capture requires the workspace TypeScript parser"); }
  }
})();

const manifestPath = path.join(ROOT, "web/kit/preview/preview-manifest.tsx");
const manifestSource = fs.readFileSync(manifestPath, "utf8");
const manifestFile = ts.createSourceFile(manifestPath, manifestSource, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
let manifestRoot = null;
const findDeclaration = (node) => {
  if (manifestRoot) return;
  if (ts.isVariableDeclaration(node) && node.name.getText(manifestFile) === "PREVIEW_MANIFEST") manifestRoot = node.initializer;
  ts.forEachChild(node, findDeclaration);
};
findDeclaration(manifestFile);
if (!manifestRoot) throw new Error("preview manifest: missing PREVIEW_MANIFEST");
const prop = (node, name) => node.properties?.find((item) => ts.isPropertyAssignment(item) && item.name.getText(manifestFile).replace(/^["']|["']$/g, "") === name);
const stringProp = (node, name) => {
  const value = prop(node, name)?.initializer;
  return value && ts.isStringLiteralLike(value) ? value.text : null;
};
const arrayIds = (node, name) => {
  const array = prop(node, name)?.initializer;
  if (!array || !ts.isArrayLiteralExpression(array)) return [];
  return array.elements.filter(ts.isObjectLiteralExpression).map((item) => stringProp(item, "id")).filter(Boolean);
};
const ENTRIES = [];
const visitManifest = (node) => {
  if (ts.isObjectLiteralExpression(node)) {
    const name = stringProp(node, "name");
    const source = stringProp(node, "source");
    if (name && (source === "page" || source === "composite")) {
      ENTRIES.push({ id: name, source, variants: arrayIds(node, "variants"), states: arrayIds(node, "states") });
    }
  }
  ts.forEachChild(node, visitManifest);
};
visitManifest(manifestRoot);
if (ENTRIES.length === 0) throw new Error("preview manifest: no page/composite entries");
for (const entry of ENTRIES) {
  if (!entry.variants.length || !entry.states.length) throw new Error(`${entry.id}: missing variants or states in the manifest`);
}

// The coverage inventory is computed by its own gate, never copied.
const coverageOutput = execFileSync(process.execPath, [path.join(ROOT, "scripts/pages-coverage.mjs")], { cwd: ROOT, encoding: "utf8" });
const coverage = JSON.parse(coverageOutput.slice(coverageOutput.indexOf("{")));
const uncoveredIds = coverage.uncoveredIds ?? [];
const coverageChecks = [
  { name: `coverage: every captured entry has a preview row`, pass: ENTRIES.every((entry) => coverage.previewEntries.includes(entry.id)), detail: JSON.stringify(coverage.previewEntries) },
  { name: `coverage: UNCOVERED list is computed (${uncoveredIds.length})`, pass: Array.isArray(coverage.uncoveredIds), detail: uncoveredIds.join(",") },
  { name: `coverage: page/composite manifest entries match the coverage rows`, pass: coverage.pageEntries === ENTRIES.length, detail: `manifest=${ENTRIES.length} coverage=${coverage.pageEntries}` },
];

const VIEWPORTS = [{ name: "1280x800", width: 1280, height: 800 }, { name: "390x844", width: 390, height: 844 }];
const THEMES = ["dark", "light"];
const COMBOS = ENTRIES.reduce((total, entry) => total + entry.variants.length * entry.states.length, 0);
const EXPECTED_SHOTS = COMBOS * VIEWPORTS.length * THEMES.length;

const comboChecks = (key, theme) => [
  `${key}: renders ComponentsPreview scenario`,
  `${key}: no horizontal overflow`,
  `${key}: theme color ${theme}`,
  `${key}: real page marker for its state`,
  `${key}: 0 console/page/HTTP errors`,
];
const EXPECTED_CHECKS = [];
for (const viewport of VIEWPORTS) for (const theme of THEMES) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
  EXPECTED_CHECKS.push(...comboChecks(`${viewport.name}-${theme}-${entry.id}-${variant}-${state}`, theme));
}
for (const viewport of VIEWPORTS) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
  EXPECTED_CHECKS.push(`theme: screenshot SHA differs for ${viewport.name}-${entry.id}-${variant}-${state}`);
}

const loadPlaywright = () => {
  const require = createRequire(import.meta.url);
  const candidates = [
    process.env.PLAYWRIGHT_CORE,
    "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core/index.mjs",
    "playwright-core",
  ].filter(Boolean);
  for (const candidate of candidates) {
    try { return require(candidate); } catch { /* next */ }
  }
  throw new Error("playwright-core not found; set PLAYWRIGHT_CORE");
};
const { chromium } = loadPlaywright();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const MIME = { ".html": "text/html; charset=utf-8", ".js": "application/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2", ".bin": "application/octet-stream" };
const server = createServer((req, res) => {
  try {
    const pathname = decodeURIComponent(new URL(req.url, "http://local").pathname);
    const rel = pathname === "/" ? "index.html" : pathname.replace(/^\//, "");
    const file = path.join(DIST, rel);
    if (!file.startsWith(DIST + path.sep) && file !== path.join(DIST, "index.html")) throw new Error("path");
    const target = fs.existsSync(file) && fs.statSync(file).isFile() ? file : path.join(DIST, "index.html");
    res.setHeader("Content-Type", MIME[path.extname(target)] ?? "application/octet-stream");
    res.end(fs.readFileSync(target));
  } catch {
    res.statusCode = 404;
    res.end("not found");
  }
});
const PORT_RANGE_START = 13600;
const PORT_RANGE_END = 13799;
const RESERVED_PORTS = new Set([13660, 13691, 13724, 13725, 55124]);
const listenOnFreePort = async (app) => {
  for (let port = PORT_RANGE_START; port <= PORT_RANGE_END; port++) {
    if (RESERVED_PORTS.has(port)) continue;
    const free = await new Promise((resolve) => {
      const probe = net.createServer();
      probe.once("error", () => resolve(false));
      probe.listen(port, "127.0.0.1", () => probe.close(() => resolve(true)));
    });
    if (!free) continue;
    try {
      await new Promise((resolve, reject) => {
        app.once("error", reject);
        app.listen(port, "127.0.0.1", resolve);
      });
      return port;
    } catch {
      // Another process took it between the probe and the bind: next port.
    }
  }
  throw new Error(`no free port in ${PORT_RANGE_START}-${PORT_RANGE_END}`);
};
const PORT = await listenOnFreePort(server);
const BASE = `http://127.0.0.1:${PORT}/`;
const report = {
  schemaVersion: 1,
  issue: "jixoai/keel#478",
  change: "feat-components-preview-pages-p1",
  runId: RUN_ID,
  generatedAt: new Date().toISOString(),
  sourceCommit: git(["rev-parse", "HEAD"]),
  sourceDirty: SOURCE_DIRTY,
  sourceHashes: Object.fromEntries(SOURCE_FILES.map((file) => [file, shaFile(path.join(ROOT, file))])),
  package: {
    path: DIST,
    indexSha256: shaFile(path.join(DIST, "index.html")),
    packageSha256: dirHash(DIST),
  },
  viewports: VIEWPORTS,
  themes: THEMES,
  entries: ENTRIES,
  coverage,
  checks: [],
  shots: [],
  interactions: {},
  errors: [],
  uncovered: 0,
  cleanup: {},
};
const check = (name, pass, detail) => {
  report.checks.push({ name, pass: Boolean(pass), detail });
  if (!pass) console.error("FAIL", name, detail);
};
const esc = (value) => String(value).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
const rgbBrightness = (color) => {
  const match = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color || "");
  if (!match) return null;
  return Math.round((Number(match[1]) + Number(match[2]) + Number(match[3])) / 3);
};

for (const item of coverageChecks) check(item.name, item.pass, item.detail);
check("source: working tree clean outside the evidence directory", !SOURCE_DIRTY, SOURCE_DIRTY ? "git status reports changes outside the evidence dir" : "clean");

// State-specific real markers: a run that silently renders `default` for
// loading/error/empty must fail.
const markerFor = async (page, entryId, state) => page.evaluate(({ entryId, state }) => {
  const has = (id) => Boolean(document.querySelector(`[data-testid="${id}"]`));
  const text = document.body.innerText;
  const normalized = text.replace(/\s+/g, "");
  const contains = (value) => normalized.includes(value.replace(/\s+/g, ""));
  if (entryId === "Conversation") {
    if (state === "loading") return { ok: has("conversation-loading") && !has("conversation-list"), marker: "conversation-loading" };
    if (state === "empty") return { ok: has("conversation-panel") && !has("conversation-list") && contains("从一件事开始"), marker: "empty" };
    if (state === "error") return { ok: has("turn-error-banner") && contains("模型连接超时"), marker: "turn-error-banner" };
    if (state === "disabled") return { ok: has("frozen-composer-dock") && !has("composer-dock"), marker: "frozen-composer-dock" };
    return { ok: has("conversation-list") && has("composer-dock") && has("conversation-panel"), marker: "conversation-list" };
  }
  if (entryId === "WorkNavigation") {
    if (state === "loading") return { ok: has("work-navigation-loading"), marker: "work-navigation-loading" };
    if (state === "empty") return { ok: has("work-sessions-empty") || has("work-bots-empty") || has("projects-empty") || has("projects-unavailable"), marker: "empty-face" };
    if (state === "error") return { ok: has("work-load-error"), marker: "work-load-error" };
    if (state === "permission-denied") return { ok: has("work-permission") && contains("暂无访问权限"), marker: "work-permission" };
    return { ok: has("work-navigation-scroll") && document.querySelectorAll('[data-testid^="session-row-"]').length > 0, marker: "work-navigation-scroll" };
  }
  if (entryId === "SessionList") {
    if (state === "loading") return { ok: has("session-list") && !document.querySelector('[data-testid^="session-row-"]') && !has("session-list-empty") && !has("session-list-error"), marker: "session-list-loading" };
    if (state === "empty") return { ok: has("session-list-empty"), marker: "session-list-empty" };
    if (state === "error" || state === "permission-denied") return { ok: has("session-list-error"), marker: "session-list-error" };
    return { ok: has("session-list") && document.querySelectorAll('[data-testid^="session-row-"]').length > 0, marker: "session-list" };
  }
  return { ok: false, marker: "unknown-entry" };
}, { entryId, state });

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
try {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      for (const entry of ENTRIES) {
        for (const variant of entry.variants) {
          for (const state of entry.states) {
            const key = `${viewport.name}-${theme}-${entry.id}-${variant}-${state}`;
            const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme, locale: "zh-CN" });
            const page = await context.newPage();
            const errors = [];
            page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
            page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
            page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });
            const url = `${BASE}?entry=${encodeURIComponent(entry.id)}&state=${encodeURIComponent(state)}&variant=${encodeURIComponent(variant)}&theme=${theme}`;
            let probe = null;
            let marker = null;
            try {
              await page.goto(url, { waitUntil: "networkidle", timeout: 30000 });
              await page.waitForTimeout(350);
              probe = await page.evaluate(({ entryId, variant: variantId, state: stateId }) => {
                const text = document.body.innerText;
                const compact = text.replace(/\s+/g, "");
                const find = (candidate) => compact.includes(candidate.replace(/\s+/g, ""));
                const titleEl = [...document.querySelectorAll("div,span,p")].find((el) => (el.textContent || "").trim() === "Components Preview");
                const rectOf = (element) => {
                  if (!element) return null;
                  const rect = element.getBoundingClientRect();
                  return { x: Math.round(rect.x), y: Math.round(rect.y), width: Math.round(rect.width), height: Math.round(rect.height) };
                };
                return {
                  path: location.pathname + location.search,
                  textHead: text.slice(0, 700),
                  titleColor: titleEl ? getComputedStyle(titleEl).color : "",
                  scrollWidth: document.documentElement.scrollWidth,
                  innerWidth: window.innerWidth,
                  scrollHeight: document.documentElement.scrollHeight,
                  innerHeight: window.innerHeight,
                  hasTitle: find("Components Preview"),
                  hasScenario: find(`scenario=${entryId}:${variantId}:${stateId}:rendered`),
                  unsupported: find("unsupported-not-rendered"),
                  missing: find("missing:"),
                  root: rectOf(document.querySelector('[data-testid="preview-page-host"]')),
                  markers: {
                    conversationPanel: Boolean(document.querySelector('[data-testid="conversation-panel"]')),
                    conversationList: Boolean(document.querySelector('[data-testid="conversation-list"]')),
                    workScroll: Boolean(document.querySelector('[data-testid="work-navigation-scroll"]')),
                    sessionList: Boolean(document.querySelector('[data-testid="session-list"]')),
                    rows: document.querySelectorAll('[data-testid^="session-row-"]').length,
                  },
                };
              }, { entryId: entry.id, variant, state });
              marker = await markerFor(page, entry.id, state);
            } catch (error) {
              probe = { error: String(error) };
            }
            const shotRel = `screenshots/${key}.png`;
            if (probe && !probe.error) await page.screenshot({ path: path.join(OUT, shotRel) });
            report.shots.push({ key, entry: entry.id, variant, state, viewport: viewport.name, theme, url, shot: probe && !probe.error ? shotRel : null, probe, marker });
            const brightness = probe ? rgbBrightness(probe.titleColor) : null;
            check(`${key}: renders ComponentsPreview scenario`, Boolean(probe && probe.hasTitle && probe.hasScenario && !probe.unsupported && !probe.missing), probe?.error ?? probe?.textHead?.slice(0, 160) ?? "no probe");
            if (probe && !probe.error) {
              check(`${key}: no horizontal overflow`, probe.scrollWidth <= probe.innerWidth + 2, `scrollWidth=${probe.scrollWidth} innerWidth=${probe.innerWidth}`);
              check(`${key}: theme color ${theme}`, brightness !== null && (theme === "dark" ? brightness > 150 : brightness < 120), `titleColor=${probe.titleColor} brightness=${brightness}`);
              check(`${key}: real page marker for its state`, Boolean(marker?.ok), JSON.stringify({ marker, probe: probe.markers }));
            }
            check(`${key}: 0 console/page/HTTP errors`, errors.length === 0, errors.join(" | "));
            if (errors.length) report.errors.push({ key, errors });
            await context.close();
          }
        }
      }
    }
  }

  // Theme proof: dark and light captures of one scenario must not be the same
  // bytes.
  for (const viewport of VIEWPORTS) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
    const base = `${viewport.name}-${entry.id}-${variant}-${state}`;
    const dark = report.shots.find((shot) => shot.key === `${viewport.name}-dark-${entry.id}-${variant}-${state}`);
    const light = report.shots.find((shot) => shot.key === `${viewport.name}-light-${entry.id}-${variant}-${state}`);
    const name = `theme: screenshot SHA differs for ${base}`;
    if (!dark?.shot || !light?.shot) {
      check(name, false, "one theme's screenshot is missing");
    } else {
      const darkSha = shaFile(path.join(OUT, dark.shot));
      const lightSha = shaFile(path.join(OUT, light.shot));
      check(name, darkSha !== lightSha, `dark=${darkSha.slice(0, 12)} light=${lightSha.slice(0, 12)}`);
    }
  }

  // Real interactions: the conversation tool fold, WorkNavigation's mode
  // switch and SessionList's source filter.
  {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, colorScheme: "dark", locale: "zh-CN" });
    const page = await context.newPage();
    const errors = [];
    page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
    page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
    page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });

    await page.goto(`${BASE}?entry=Conversation&state=default&variant=wide&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(350);
    const beforeFold = await page.evaluate(() => document.body.innerText.includes("git status"));
    const toolSummary = page.getByText("2 个工具，全部完成", { exact: true });
    await toolSummary.click({ timeout: 5000 }).catch(() => {});
    await page.waitForTimeout(300);
    const afterFold = await page.evaluate(() => document.body.innerText.includes("git status"));
    report.interactions.conversationToolFold = { before: beforeFold, after: afterFold };
    check("interaction: pressing the tool summary reveals the real tool args", beforeFold === false && afterFold === true, JSON.stringify(report.interactions.conversationToolFold));

    await page.goto(`${BASE}?entry=WorkNavigation&state=default&variant=sessions&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(350);
    await page.locator('[data-testid="work-mode-projects"]').click({ timeout: 5000 }).catch(() => {});
    await page.waitForTimeout(400);
    const projectsText = await page.evaluate(() => document.body.innerText);
    report.interactions.workModeSwitch = { hasProject: projectsText.includes("发布准备"), hasProjectFact: projectsText.includes("1 Bot") };
    check("interaction: WorkNavigation switches to the real Projects mode", report.interactions.workModeSwitch.hasProject && report.interactions.workModeSwitch.hasProjectFact, JSON.stringify(report.interactions.workModeSwitch));

    await page.goto(`${BASE}?entry=SessionList&state=default&variant=wide&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(350);
    await page.locator('[data-testid="session-filter-shared"]').click({ timeout: 5000 }).catch(() => {});
    await page.waitForTimeout(400);
    const filterText = await page.evaluate(() => document.body.innerText);
    report.interactions.sessionFilter = { hasShared: filterText.includes("同事的验收记录"), hasOwned: filterText.includes("发布准备 · v0.26") };
    check("interaction: SessionList filters to the shared source", report.interactions.sessionFilter.hasShared && !report.interactions.sessionFilter.hasOwned, JSON.stringify(report.interactions.sessionFilter));

    check("interaction: 0 console/page/HTTP errors", errors.length === 0, errors.join(" | "));
    if (errors.length) report.errors.push({ key: "interactions", errors });
    await context.close();
  }
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
  const free = await new Promise((resolve) => {
    const probe = net.createServer();
    probe.once("error", () => resolve(false));
    probe.listen(PORT, "127.0.0.1", () => probe.close(() => resolve(true)));
  });
  report.cleanup = { serverClosed: true, port: PORT, portFreeAfter: free, browserClosed: true };
}

const missingShots = report.shots.filter((shot) => !shot.shot).length;
const checkNames = new Set(report.checks.map((item) => item.name));
const missingChecks = EXPECTED_CHECKS.filter((name) => !checkNames.has(name));
report.uncovered = missingShots + missingChecks.length;
const failed = report.checks.filter((item) => !item.pass);
report.summary = {
  total: report.checks.length,
  passed: report.checks.length - failed.length,
  failed: failed.length,
  combos: COMBOS,
  expectedShots: EXPECTED_SHOTS,
  shots: report.shots.filter((shot) => shot.shot).length,
  expectedChecks: EXPECTED_CHECKS.length,
  missingChecks,
  uncovered: report.uncovered,
};
fs.writeFileSync(path.join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const rowsHtml = report.shots.map((shot) => `<tr>
  <td>${esc(shot.entry)}</td><td>${esc(shot.variant)}</td><td>${esc(shot.state)}</td><td>${esc(shot.viewport)}</td><td>${esc(shot.theme)}</td>
  <td><code>${esc(shot.probe?.titleColor ?? "")}</code></td><td>${shot.probe?.hasScenario ? "rendered" : "missing"}</td><td>${esc(shot.marker?.marker ?? "")}</td>
  <td>${shot.shot ? `<a href="${esc(shot.shot)}">${esc(shot.key)}.png</a>` : "—"}</td>
</tr>`).join("\n");
const checkRows = report.checks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "PASS" : "FAIL"}</b> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const interactionRows = Object.entries(report.interactions).map(([name, value]) => `<tr><td>${esc(name)}</td><td><code>${esc(JSON.stringify(value))}</code></td></tr>`).join("\n");
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>#478 page/composite preview evidence</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0 auto; max-width: 1440px; padding: 32px; font: 15px/1.6 ui-sans-serif, system-ui, -apple-system, "PingFang SC", sans-serif; background: #0e1110; color: #e8ece9; }
  h1 { font-size: 28px; margin: 0 0 8px; } h2 { border-top: 1px solid #38413c; padding-top: 24px; margin-top: 40px; }
  code { background: #1d2421; padding: 1px 5px; border-radius: 4px; font-size: 12px; overflow-wrap: anywhere; }
  .meta { color: #a7b3ad; } .ok { color: #8ee0b2; font-weight: 700; } .bad { color: #ff9b9b; font-weight: 700; }
  table { width: 100%; border-collapse: collapse; margin: 16px 0 24px; }
  th, td { border: 1px solid #38413c; padding: 8px; text-align: left; vertical-align: top; } th { background: #1d2421; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px; }
  figure { margin: 0; background: #161c19; border: 1px solid #38413c; border-radius: 10px; padding: 10px; }
  figure img { width: 100%; height: auto; border-radius: 6px; border: 1px solid #38413c; background: #000; }
  figcaption { margin-top: 8px; color: #c9d3cd; font-size: 13px; }
  ul.checks { list-style: none; padding: 0; } ul.checks li { border-left: 4px solid #38413c; padding: 6px 10px; margin: 6px 0; background: #161c19; }
  ul.checks li.pass { border-color: #2f9e6b; } ul.checks li.fail { border-color: #e05656; }
</style></head><body>
<h1>#478 page &amp; composite preview — Pages / Composites / Components</h1>
<p class="meta">change <code>${esc(report.change)}</code> · source head <code>${esc(report.sourceCommit)}</code> · dirty <code>${report.sourceDirty}</code> · generated ${esc(report.generatedAt)} · run <code>${esc(RUN_ID)}</code></p>
<p class="meta">package <code>${esc(report.package.path)}</code> · index sha256 <code>${esc(report.package.indexSha256)}</code> · package sha256 <code>${esc(report.package.packageSha256)}</code></p>
<p class="meta">coverage: total=${coverage.total} preview=${coverage.preview} UNCOVERED=${coverage.uncovered} · routes=${coverage.routes} · pageEntries=${coverage.pageEntries} · uncovered ids: <code>${esc(uncoveredIds.join(", "))}</code></p>
<p class="${failed.length || report.uncovered ? "bad" : "ok"}">${failed.length || report.uncovered ? `FAIL · ${failed.length} failed · UNCOVERED=${report.uncovered}` : "PASS"} · checks ${report.summary.passed}/${report.summary.total} (expected ${report.summary.expectedChecks}) · shots ${report.summary.shots}/${EXPECTED_SHOTS} · UNCOVERED=${report.uncovered}</p>
<h2>Interaction checks</h2>
<table><thead><tr><th>Interaction</th><th>Measured result</th></tr></thead><tbody>${interactionRows}</tbody></table>
<h2>Screenshots</h2>
<div class="grid">
${report.shots.map((shot) => shot.shot ? `<figure><a href="${esc(shot.shot)}"><img src="${esc(shot.shot)}" alt="${esc(shot.key)}" loading="lazy"></a><figcaption>${esc(shot.entry)} · ${esc(shot.variant)} · ${esc(shot.state)} · ${esc(shot.viewport)} · ${esc(shot.theme)} · ${esc(shot.marker?.marker ?? "")}</figcaption></figure>` : `<figure><figcaption>${esc(shot.key)} — no screenshot</figcaption></figure>`).join("\n")}
</div>
<h2>All checks</h2>
<ul class="checks">${checkRows}</ul>
<h2>Matrix</h2>
<table><thead><tr><th>entry</th><th>variant</th><th>state</th><th>viewport</th><th>theme</th><th>title color</th><th>scenario</th><th>marker</th><th>shot</th></tr></thead><tbody>${rowsHtml}</tbody></table>
</body></html>
`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({ ok: failed.length === 0 && report.uncovered === 0, checks: report.summary, cleanup: report.cleanup, report: path.join(OUT, "report.json") }));
process.exit(failed.length || report.uncovered ? 1 : 0);
