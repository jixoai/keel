#!/usr/bin/env node
// Evidence capture for feat-components-preview-p0-coverage (#441).
//
// Packages the standalone `web/kit` ComponentsPreview app (`nsh package
// --target web`) and captures the four new P0 kit entries (Toggle, ToggleGroup,
// Link, NavStack) across every supported state at 1280x800 and 390x844 in dark
// and light, plus browser interaction checks for press/back. Writes
// report.json, script-generated report.html and screenshots/ beside this file.
//
// #449 truth fix: coverage is parsed from the real coverage inventory
// (web/kit/preview/shadcn-nsh-coverage.md: summary table, priority list and
// inventory rows are cross-checked); uncovered is computed from the declared
// capture matrix vs the shots/checks/probes that actually exist; cleanup is
// measured by closing the browser/server and re-binding the port. None of
// these fields are constants.
//
// Usage:
//   cd web/kit && nsh package --target web -o /tmp/keel441-preview
//   node openspec/changes/feat-components-preview-p0-coverage/evidence/capture.mjs \
//     --dist /tmp/keel441-preview/KitGallery --run-id 20261217-p0
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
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
const DIST = path.resolve(arg("dist", "/tmp/keel441-preview/KitGallery"));
const RUN_ID = arg("run-id", "20261217-p0");
if (!fs.existsSync(path.join(DIST, "index.html"))) {
  console.error(`missing packaged preview index.html: ${DIST}`);
  process.exit(2);
}
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const SOURCE_DIRTY = execFileSync("git", [
  "-C", ROOT, "status", "--porcelain", "--untracked-files=no", "--",
  ".", ":(exclude)openspec/changes/feat-components-preview-p0-coverage/evidence",
], { encoding: "utf8" }).trim().length > 0;

const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const git = (cmdArgs) => execFileSync("git", ["-C", ROOT, ...cmdArgs], { encoding: "utf8" }).trim();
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
  "web/src/ui/kit/components/toggle.tsx",
  "web/src/ui/kit/components/link.tsx",
  "web/src/ui/kit/components/nav-stack.tsx",
  "web/src/ui/kit/components/index.ts",
  "web/kit/kit-manifest.tsx",
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/ComponentsPreview.tsx",
  "web/kit/preview/shadcn-nsh-coverage.md",
  "web/kit/kit-registry.generated.tsx",
  "web/kit/preview/preview-registry.generated.tsx",
];

const ENTRIES = [
  { id: "Toggle", variant: "default", states: ["default", "press", "disabled", "empty"] },
  { id: "ToggleGroup", variant: "horizontal", states: ["default", "disabled", "empty"] },
  { id: "Link", variant: "default", states: ["default", "disabled", "empty"] },
  { id: "NavStack", variant: "stacked", states: ["default", "empty"] },
];
const VIEWPORTS = [{ name: "1280x800", width: 1280, height: 800 }, { name: "390x844", width: 390, height: 844 }];
const THEMES = ["dark", "light"];

const shotKey = (viewport, theme, entry, state) => `${viewport.name}-${theme}-${entry.id}-${state}`;
const EXPECTED_SHOT_KEYS = [];
const EXPECTED_CHECK_NAMES = [];
for (const viewport of VIEWPORTS) {
  for (const theme of THEMES) {
    for (const entry of ENTRIES) {
      for (const state of entry.states) {
        const key = shotKey(viewport, theme, entry, state);
        EXPECTED_SHOT_KEYS.push(key);
        EXPECTED_CHECK_NAMES.push(
          `${key}: renders ComponentsPreview scenario`,
          `${key}: no horizontal overflow`,
          `${key}: theme color ${theme}`,
          `${key}: 0 console/page/HTTP errors`,
        );
      }
    }
  }
}
const INTERACTION_CHECK_NAMES = [
  "interaction: Toggle press flips aria-pressed",
  "interaction: Link app-open stays in preview",
  "interaction: NavStack back pops to root and hides back button",
  "interaction: 0 console/page errors",
];
EXPECTED_CHECK_NAMES.push(...INTERACTION_CHECK_NAMES);

// Coverage is read from the same inventory the change edited (#433/#441). The
// summary table, the P0/P1/P2 priority list and the 87 inventory rows must all
// agree; otherwise `coverage.consistent` is false and the run fails.
const COVERAGE_FILE = "web/kit/preview/shadcn-nsh-coverage.md";
const CHANGE_COVERAGE_SLUGS = ["toggle", "link", "nav-stack"];
const readCoverage = () => {
  const text = fs.readFileSync(path.join(ROOT, COVERAGE_FILE), "utf8");
  const rows = [];
  const summaryTable = {};
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line.startsWith("|")) continue;
    const cells = line.replace(/^\|/, "").replace(/\|$/, "").split("|").map((cell) => cell.trim());
    const summaryKey = cells[0]?.replace(/\*\*/g, "");
    const summaryValue = cells[1]?.replace(/\*\*/g, "");
    if (cells.length === 3 && ["covered", "page-fitted", "missing", "total"].includes(summaryKey) && /^\d+$/.test(summaryValue)) {
      summaryTable[summaryKey] = Number(summaryValue);
      continue;
    }
    if (cells.length !== 6) continue;
    const [slug, title, status, evidence, priority, apple] = cells;
    if (!/^[a-z0-9][a-z0-9-]*$/.test(slug)) continue;
    if (!["covered", "page-fitted", "missing"].includes(status)) continue;
    rows.push({ slug, title, status, evidence, priority, apple });
  }
  const priorityList = {};
  for (const match of text.matchAll(/^- \*\*P([012]) \((\d+)\)\*\*/gm)) priorityList[`p${match[1]}`] = Number(match[2]);
  const countStatus = (status) => rows.filter((row) => row.status === status).length;
  const countPriority = (priority) => rows.filter((row) => row.status === "missing" && new RegExp(`\\b${priority}\\b`).test(row.priority)).length;
  const computed = {
    p0: countPriority("P0"),
    p1: countPriority("P1"),
    p2: countPriority("P2"),
    covered: countStatus("covered"),
    pageFitted: countStatus("page-fitted"),
    missing: countStatus("missing"),
    total: rows.length,
  };
  const summaryDrift = [
    ["covered", computed.covered],
    ["page-fitted", computed.pageFitted],
    ["missing", computed.missing],
    ["total", computed.total],
  ].filter(([key, value]) => summaryTable[key] !== value).map(([key, value]) => ({ key, declared: summaryTable[key] ?? null, computed: value }));
  const priorityDrift = ["p0", "p1", "p2"].filter((key) => priorityList[key] !== computed[key]).map((key) => ({ key, declared: priorityList[key] ?? null, computed: computed[key] }));
  const cited = new Set();
  for (const row of rows) {
    for (const match of row.evidence.matchAll(/`([^`]+)`/g)) {
      const token = match[1].trim();
      if (!token.startsWith("web/") || token.includes("*") || token.includes("?")) continue;
      cited.add(token.replace(/:\d+(?:-\d+)?$/, ""));
    }
  }
  const missingEvidencePaths = [...cited].filter((relative) => !fs.existsSync(path.join(ROOT, relative)));
  const changeSlugStatus = Object.fromEntries(CHANGE_COVERAGE_SLUGS.map((slug) => [slug, rows.find((row) => row.slug === slug)?.status ?? "absent"]));
  const changeSlugsCovered = CHANGE_COVERAGE_SLUGS.every((slug) => changeSlugStatus[slug] === "covered");
  return {
    source: COVERAGE_FILE,
    ...computed,
    summaryTable,
    priorityList,
    summaryDrift,
    priorityDrift,
    citedEvidencePaths: cited.size,
    missingEvidencePaths,
    changeSlugStatus,
    consistent: summaryDrift.length === 0 && priorityDrift.length === 0 && missingEvidencePaths.length === 0 && changeSlugsCovered,
  };
};
const readCoverageSafe = () => {
  try {
    return readCoverage();
  } catch (error) {
    return {
      source: COVERAGE_FILE,
      error: String(error?.message ?? error),
      p0: null,
      p1: null,
      p2: null,
      covered: null,
      pageFitted: null,
      missing: null,
      total: null,
      consistent: false,
    };
  }
};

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

const MIME = { ".html": "text/html; charset=utf-8", ".js": "application/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2" };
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
await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
const PORT = server.address().port;
const BASE = `http://127.0.0.1:${PORT}/`;
const portReleased = (port) => new Promise((resolve) => {
  const probe = createServer();
  probe.once("error", () => resolve(false));
  probe.listen(port, "127.0.0.1", () => probe.close(() => resolve(true)));
});

const report = {
  schemaVersion: 2,
  issue: "jixoai/keel#441",
  change: "feat-components-preview-p0-coverage",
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
  coverage: readCoverageSafe(),
  checks: [],
  shots: [],
  interactions: {},
  errors: [],
  evidence: {},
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

const captureAll = async (browser) => {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      for (const entry of ENTRIES) {
        for (const state of entry.states) {
          const key = shotKey(viewport, theme, entry, state);
          const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
          try {
            const page = await context.newPage();
            const errors = [];
            page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
            page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
            page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });
            const url = `${BASE}?entry=${encodeURIComponent(entry.id)}&state=${encodeURIComponent(state)}&variant=${encodeURIComponent(entry.variant)}&theme=${theme}`;
            await page.goto(url, { waitUntil: "networkidle", timeout: 30000 });
            await page.waitForTimeout(450);
            const probe = await page.evaluate(({ entryId, variant, state }) => {
              const text = document.body.innerText;
              const compact = text.replace(/\s+/g, "");
              const find = (candidate) => compact.includes(candidate.replace(/\s+/g, ""));
              const titleEl = [...document.querySelectorAll("div,span,p")].find((el) => (el.textContent || "").trim() === "Components Preview");
              return {
                path: location.pathname + location.search,
                textHead: text.slice(0, 700),
                titleColor: titleEl ? getComputedStyle(titleEl).color : "",
                scrollWidth: document.documentElement.scrollWidth,
                innerWidth: window.innerWidth,
                scrollHeight: document.documentElement.scrollHeight,
                innerHeight: window.innerHeight,
                hasTitle: find("Components Preview"),
                hasScenario: find(`scenario=${entryId}:${variant}:${state}:rendered`),
                missing: find("missing:"),
                missingChild: find("missing child:"),
              };
            }, { entryId: entry.id, variant: entry.variant, state });
            const shotRel = `screenshots/${key}.png`;
            await page.screenshot({ path: path.join(OUT, shotRel) });
            report.shots.push({ key, entry: entry.id, variant: entry.variant, state, viewport: viewport.name, theme, url, shot: shotRel, probe });
            const brightness = rgbBrightness(probe.titleColor);
            check(`${key}: renders ComponentsPreview scenario`, probe.hasTitle && probe.hasScenario && !probe.missing && !probe.missingChild, probe.textHead.slice(0, 120));
            check(`${key}: no horizontal overflow`, probe.scrollWidth <= probe.innerWidth + 2, `scrollWidth=${probe.scrollWidth} innerWidth=${probe.innerWidth}`);
            check(`${key}: theme color ${theme}`, brightness !== null && (theme === "dark" ? brightness > 150 : brightness < 120), `titleColor=${probe.titleColor} brightness=${brightness}`);
            check(`${key}: 0 console/page/HTTP errors`, errors.length === 0, errors.join(" | "));
            if (errors.length) report.errors.push({ key, errors });
          } catch (error) {
            report.errors.push({ key, errors: [`capture failed: ${error?.message ?? error}`] });
            check(`${key}: capture completed`, false, String(error?.message ?? error));
          } finally {
            await context.close().catch(() => {});
          }
        }
      }
    }
  }

  // Interaction evidence: Toggle press, ToggleGroup press, Link app-open (no nav), NavStack back pop.
  try {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, colorScheme: "dark" });
    try {
      const page = await context.newPage();
      const errors = [];
      page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
      page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));

      await page.goto(`${BASE}?entry=Toggle&state=default&variant=default&theme=dark`, { waitUntil: "networkidle" });
      await page.waitForTimeout(350);
      const toggleBefore = await page.evaluate(() => {
        const el = [...document.querySelectorAll('[role="button"],button')].find((candidate) => (candidate.textContent || "").includes("加粗"));
        return el ? { text: el.textContent?.trim(), pressed: el.getAttribute("aria-pressed") } : null;
      });
      const toggleTarget = page.locator('[role="button"],button').filter({ hasText: "加粗" }).first();
      await toggleTarget.click();
      await page.waitForTimeout(150);
      const toggleAfter = await page.evaluate(() => {
        const el = [...document.querySelectorAll('[role="button"],button')].find((candidate) => (candidate.textContent || "").includes("加粗"));
        return el ? { text: el.textContent?.trim(), pressed: el.getAttribute("aria-pressed") } : null;
      });
      report.interactions.toggle = { before: toggleBefore, after: toggleAfter };
      check("interaction: Toggle press flips aria-pressed", toggleBefore?.pressed === "false" && toggleAfter?.pressed === "true", JSON.stringify(report.interactions.toggle));

      await page.goto(`${BASE}?entry=Link&state=default&variant=default&theme=dark`, { waitUntil: "networkidle" });
      await page.waitForTimeout(350);
      const urlBeforeLink = page.url();
      const linkTarget = page.locator("a, [role='link']").filter({ hasText: "文档" }).first();
      const linkCount = await linkTarget.count();
      if (linkCount > 0) await linkTarget.click();
      await page.waitForTimeout(150);
      report.interactions.link = { count: linkCount, urlBefore: urlBeforeLink, urlAfter: page.url() };
      check("interaction: Link app-open stays in preview", linkCount > 0 && page.url() === urlBeforeLink, JSON.stringify(report.interactions.link));

      await page.goto(`${BASE}?entry=NavStack&state=default&variant=stacked&theme=dark`, { waitUntil: "networkidle" });
      await page.waitForTimeout(350);
      const navBeforeText = (await page.locator("body").innerText()).slice(0, 1200);
      const back = page.getByRole("button", { name: "返回" }).first();
      const backCount = await back.count();
      if (backCount > 0) await back.click();
      await page.waitForTimeout(700);
      const navAfterText = (await page.locator("body").innerText()).slice(0, 1200);
      report.interactions.nav = {
        backCount,
        beforeDetail: navBeforeText.includes("当前页面：任务详情"),
        afterRoot: navAfterText.includes("选择一项任务查看详情"),
        afterDetailGone: !navAfterText.includes("当前页面：任务详情"),
        afterBackCount: await page.getByRole("button", { name: "返回" }).count(),
      };
      check(
        "interaction: NavStack back pops to root and hides back button",
        backCount > 0 && report.interactions.nav.beforeDetail && report.interactions.nav.afterRoot && report.interactions.nav.afterDetailGone && report.interactions.nav.afterBackCount === 0,
        JSON.stringify(report.interactions.nav),
      );

      check("interaction: 0 console/page errors", errors.length === 0, errors.join(" | "));
    } finally {
      await context.close().catch(() => {});
    }
  } catch (error) {
    report.errors.push({ key: "interactions", errors: [`interaction capture failed: ${error?.message ?? error}`] });
    check("interaction: harness completed", false, String(error?.message ?? error));
  }
};

const cleanup = { port: PORT, browserClosed: false, serverClosed: false, portFreeAfter: false, ok: false };
let browser = null;
try {
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
  await captureAll(browser);
} catch (error) {
  report.errors.push({ key: "capture", errors: [String(error?.stack ?? error)] });
  console.error("CAPTURE ERROR", error?.stack ?? error);
} finally {
  if (browser) {
    try { await browser.close(); } catch (error) { cleanup.browserError = String(error); }
    cleanup.browserClosed = browser.isConnected() === false;
  }
  try {
    await new Promise((resolve) => server.close((error) => { if (error) cleanup.serverError = String(error); resolve(); }));
  } catch (error) {
    cleanup.serverError = String(error);
  }
  cleanup.serverClosed = server.listening === false;
  cleanup.portFreeAfter = cleanup.serverClosed ? await portReleased(PORT) : false;
  cleanup.ok = cleanup.browserClosed && cleanup.serverClosed && cleanup.portFreeAfter;
  report.cleanup = cleanup;
}

const failed = report.checks.filter((item) => !item.pass);
const recordedCheckNames = new Set(report.checks.map((item) => item.name));
const missingChecks = EXPECTED_CHECK_NAMES.filter((name) => !recordedCheckNames.has(name));
const capturedShotKeys = new Set(report.shots.map((shot) => shot.key));
const missingShots = EXPECTED_SHOT_KEYS.filter((key) => !capturedShotKeys.has(key));
const missingShotFiles = report.shots
  .filter((shot) => {
    const file = path.join(OUT, shot.shot);
    return !fs.existsSync(file) || fs.statSync(file).size === 0;
  })
  .map((shot) => shot.key);
const invalidProbes = report.shots
  .filter((shot) => !(shot.probe?.hasTitle && shot.probe?.hasScenario && !shot.probe?.missing && !shot.probe?.missingChild))
  .map((shot) => shot.key);
const uncovered = missingShots.length + missingShotFiles.length + invalidProbes.length + missingChecks.length;
report.uncovered = uncovered;
report.evidence = {
  expectedShots: EXPECTED_SHOT_KEYS.length,
  capturedShots: report.shots.length,
  missingShots,
  missingShotFiles,
  invalidProbes,
  expectedChecks: EXPECTED_CHECK_NAMES.length,
  recordedChecks: report.checks.length,
  missingChecks,
  uncovered,
};
report.summary = { total: report.checks.length, passed: report.checks.length - failed.length, failed: failed.length, shots: report.shots.length, uncovered };
const ok = failed.length === 0 && uncovered === 0 && report.cleanup.ok && report.coverage.consistent && report.errors.length === 0;
fs.writeFileSync(path.join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const rows = report.shots.map((shot) => `<tr>
  <td>${esc(shot.entry)}</td><td>${esc(shot.variant)}</td><td>${esc(shot.state)}</td><td>${esc(shot.viewport)}</td><td>${esc(shot.theme)}</td>
  <td><code>${esc(shot.probe.titleColor)}</code></td><td>${shot.probe.hasScenario ? "rendered" : "missing"}</td>
  <td><a href="${esc(shot.shot)}">${esc(shot.key)}.png</a></td>
</tr>`).join("\n");
const checkRows = report.checks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "PASS" : "FAIL"}</b> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const interactionRows = Object.entries(report.interactions).map(([name, value]) => `<tr><td>${esc(name)}</td><td><code>${esc(JSON.stringify(value))}</code></td></tr>`).join("\n");
const errorSection = report.errors.length
  ? `<h2>Errors</h2><ul>${report.errors.map((error) => `<li><b>${esc(error.key)}</b> <code>${esc(error.errors.join(" | "))}</code></li>`).join("")}</ul>`
  : "";
const uncoveredSection = uncovered
  ? `<h2>Uncovered evidence</h2><ul>
${missingShots.length ? `<li>missing shots (${missingShots.length}): <code>${esc(missingShots.join(", "))}</code></li>` : ""}
${missingShotFiles.length ? `<li>missing shot files (${missingShotFiles.length}): <code>${esc(missingShotFiles.join(", "))}</code></li>` : ""}
${invalidProbes.length ? `<li>invalid probes (${invalidProbes.length}): <code>${esc(invalidProbes.join(", "))}</code></li>` : ""}
${missingChecks.length ? `<li>missing checks (${missingChecks.length}): <code>${esc(missingChecks.join(", "))}</code></li>` : ""}
</ul>`
  : "";
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>#441 P0 kit coverage evidence</title>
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
<h1>#441 P0 shadcn-nsh kit coverage — Toggle / Link / NavStack</h1>
<p class="meta">change <code>feat-components-preview-p0-coverage</code> · head <code>${esc(report.sourceCommit)}</code> · generated ${esc(report.generatedAt)} · run <code>${esc(RUN_ID)}</code></p>
<p class="meta">package <code>${esc(report.package.path)}</code> · index sha256 <code>${esc(report.package.indexSha256)}</code> · package sha256 <code>${esc(report.package.packageSha256)}</code></p>
<p class="meta">coverage: P0=${report.coverage.p0} · P1=${report.coverage.p1} · P2=${report.coverage.p2} · covered=${report.coverage.covered} · page-fitted=${report.coverage.pageFitted} · missing=${report.coverage.missing} · total=${report.coverage.total} · source <code>${esc(report.coverage.source)}</code> · <b class="${report.coverage.consistent ? "ok" : "bad"}">${report.coverage.consistent ? "consistent" : "DRIFT"}</b></p>
<p class="meta">cleanup: browserClosed=${report.cleanup.browserClosed} · serverClosed=${report.cleanup.serverClosed} · portFreeAfter=${report.cleanup.portFreeAfter} · port=${report.cleanup.port}</p>
<p class="${ok ? "ok" : "bad"}">${ok ? "PASS" : "FAIL"} · checks ${report.summary.passed}/${report.summary.total} · shots ${report.summary.shots} · UNCOVERED=${report.summary.uncovered}</p>
${uncoveredSection}
${errorSection}
<h2>Interaction checks</h2>
<table><thead><tr><th>Interaction</th><th>Measured result</th></tr></thead><tbody>${interactionRows}</tbody></table>
<h2>Screenshots</h2>
<div class="grid">
${report.shots.map((shot) => `<figure><a href="${esc(shot.shot)}"><img src="${esc(shot.shot)}" alt="${esc(shot.key)}" loading="lazy"></a><figcaption>${esc(shot.entry)} · ${esc(shot.variant)} · ${esc(shot.state)} · ${esc(shot.viewport)} · ${esc(shot.theme)} · title ${esc(shot.probe.titleColor)}</figcaption></figure>`).join("\n")}
</div>
<h2>All checks</h2>
<ul class="checks">${checkRows}</ul>
<h2>Matrix</h2>
<table><thead><tr><th>entry</th><th>variant</th><th>state</th><th>viewport</th><th>theme</th><th>title color</th><th>scenario</th><th>shot</th></tr></thead><tbody>${rows}</tbody></table>
</body></html>
`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({
  ok,
  checks: report.summary,
  coverage: {
    p0: report.coverage.p0,
    p1: report.coverage.p1,
    p2: report.coverage.p2,
    covered: report.coverage.covered,
    pageFitted: report.coverage.pageFitted,
    missing: report.coverage.missing,
    total: report.coverage.total,
    consistent: report.coverage.consistent,
    summaryDrift: report.coverage.summaryDrift,
    priorityDrift: report.coverage.priorityDrift,
    missingEvidencePaths: report.coverage.missingEvidencePaths,
    changeSlugStatus: report.coverage.changeSlugStatus,
  },
  cleanup: report.cleanup,
  evidence: {
    expectedShots: report.evidence.expectedShots,
    capturedShots: report.evidence.capturedShots,
    missingShots: report.evidence.missingShots.length,
    missingShotFiles: report.evidence.missingShotFiles.length,
    invalidProbes: report.evidence.invalidProbes.length,
    expectedChecks: report.evidence.expectedChecks,
    recordedChecks: report.evidence.recordedChecks,
    missingChecks: report.evidence.missingChecks.length,
    uncovered: report.evidence.uncovered,
  },
  report: path.join(OUT, "report.json"),
}));
process.exit(ok ? 0 : 1);
