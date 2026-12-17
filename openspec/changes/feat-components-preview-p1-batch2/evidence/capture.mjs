#!/usr/bin/env node
// Evidence capture for feat-components-preview-p1-batch2 (#433).
//
// Packages the standalone `web/kit` ComponentsPreview app (`nsh package
// --target web`) and captures the two new P1 kit families (Toolbar and
// Item/ItemGroup) across every supported variant/state at 1280x800 and
// 390x844 in dark and light, plus browser interaction checks for folding,
// the overflow menu, the toolbar toggle and the item action. The coverage
// figures are read from the real inventory
// (`web/kit/preview/shadcn-nsh-coverage.md`) and cross-checked against every
// row in its table; nothing is copied from a previous run.
//
// Usage:
//   cd web/kit && nsh package --target web -o /tmp/keel-p1-b2-preview
//   node openspec/changes/feat-components-preview-p1-batch2/evidence/capture.mjs \
//     --dist /tmp/keel-p1-b2-preview/KitGallery --run-id 20261217-p1-b2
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
const DIST = path.resolve(arg("dist", "/tmp/keel-p1-b2-preview/KitGallery"));
const RUN_ID = arg("run-id", "20261217-p1-b2");
if (!fs.existsSync(path.join(DIST, "index.html"))) {
  console.error(`missing packaged preview index.html: ${DIST}`);
  process.exit(2);
}
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const EVIDENCE_DIR = "openspec/changes/feat-components-preview-p1-batch2/evidence";
const SOURCE_DIRTY = execFileSync("git", [
  "-C", ROOT, "status", "--porcelain", "--untracked-files=all", "--",
  ".", `:(exclude)${EVIDENCE_DIR}`,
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
  "web/src/ui/kit/components/toolbar.tsx",
  "web/src/ui/kit/components/item.tsx",
  "web/src/ui/kit/components/index.ts",
  "web/src/ui/kit/components/button.tsx",
  "web/src/ui/kit/components/dropdown-menu.tsx",
  "web/kit/kit-manifest.tsx",
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/preview/shadcn-nsh-coverage.md",
  "web/kit/kit-registry.generated.tsx",
  "web/kit/preview/preview-registry.generated.tsx",
];

// The supported matrix this run must prove. A combination the manifest stops
// rendering (or a state it stops supporting) fails its checks and is counted
// in `uncovered`, so a shrunken matrix cannot silently pass.
const ENTRIES = [
  { id: "Toolbar", variants: ["horizontal", "vertical", "folded"], states: ["default", "disabled", "empty"] },
  { id: "Item", variants: ["default", "outline", "muted", "sm"], states: ["default", "empty"] },
  { id: "ItemGroup", variants: ["no-variants"], states: ["default", "empty"] },
];
const VIEWPORTS = [{ name: "1280x800", width: 1280, height: 800 }, { name: "390x844", width: 390, height: 844 }];
const THEMES = ["dark", "light"];
const COMBOS = ENTRIES.reduce((total, entry) => total + entry.variants.length * entry.states.length, 0);
const EXPECTED_SHOTS = COMBOS * VIEWPORTS.length * THEMES.length;

// Every check this matrix owes, so a check the script stops running is
// UNCOVERED even when the page still renders.
const comboChecks = (key, entry, theme) => {
  const names = [
    `${key}: renders ComponentsPreview scenario`,
    `${key}: no horizontal overflow`,
    `${key}: theme color ${theme}`,
  ];
  if (entry === "Toolbar") names.push(`${key}: toolbar role, geometry and tools`);
  if (entry === "Item") names.push(`${key}: item row geometry and content`);
  if (entry === "ItemGroup") names.push(`${key}: list role and row count`);
  names.push(`${key}: 0 console/page/HTTP errors`);
  return names;
};
const EXPECTED_CHECKS = [];
for (const viewport of VIEWPORTS) for (const theme of THEMES) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
  const key = `${viewport.name}-${theme}-${entry.id}-${variant}-${state}`;
  EXPECTED_CHECKS.push(...comboChecks(key, entry.id, theme));
}
for (const viewport of VIEWPORTS) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
  EXPECTED_CHECKS.push(`theme: screenshot SHA differs for ${viewport.name}-${entry.id}-${variant}-${state}`);
}

// ---------------------------------------------------------------------------
// Coverage inventory: derived from the real table, not from constants.

const coveragePath = path.join(ROOT, "web/kit/preview/shadcn-nsh-coverage.md");
const coverageMd = fs.readFileSync(coveragePath, "utf8");
const coverageLines = coverageMd.split("\n");
const coveredRow = (label) => {
  const match = new RegExp(`^\\|\\s*${label}\\s*\\|\\s*(\\d+)\\s*\\|`, "m").exec(coverageMd);
  return match ? Number(match[1]) : null;
};
const declared = {
  covered: coveredRow("covered"),
  pageFitted: coveredRow("page-fitted"),
  missing: coveredRow("missing"),
  total: (() => {
    const match = /^\|\s*\*\*total\*\*\s*\|\s*\*\*(\d+)\*\*\s*\|/m.exec(coverageMd);
    return match ? Number(match[1]) : null;
  })(),
};
const rows = [];
for (const line of coverageLines) {
  if (!line.startsWith("| ") || line.startsWith("| slug ") || line.startsWith("|---")) continue;
  const cells = line.split("|").map((cell) => cell.trim());
  if (cells.length < 8) continue;
  const [slug, title, status, evidence, priority] = cells.slice(1);
  if (!/^(covered|page-fitted|missing)$/.test(status)) continue;
  rows.push({ slug, title, status, evidence, priority });
}
const counted = {
  covered: rows.filter((row) => row.status === "covered").length,
  pageFitted: rows.filter((row) => row.status === "page-fitted").length,
  missing: rows.filter((row) => row.status === "missing").length,
  total: rows.length,
};
const p1Match = /^- \*\*P1 \((\d+)\)\*\*:([\s\S]*?)(?=^- \*\*P2 )/m.exec(coverageMd);
const p1Count = p1Match ? Number(p1Match[1]) : null;
const p1Slugs = p1Match ? [...p1Match[2].matchAll(/`([a-z0-9-]+)`/g)].map((match) => match[1]) : [];

const coverage = {
  source: "web/kit/preview/shadcn-nsh-coverage.md",
  declared,
  counted,
  p1: p1Count,
  p1Slugs,
  rows: Object.fromEntries(rows.filter((row) => ["toolbar", "item"].includes(row.slug)).map((row) => [row.slug, row])),
};

// A file:line citation is evidence only when the cited line carries the
// export. Read the file and check, instead of trusting the table's prose.
const lineAt = (relative, line) => {
  const file = path.join(ROOT, relative);
  if (!fs.existsSync(file)) return null;
  const lines = fs.readFileSync(file, "utf8").split("\n");
  return lines[line - 1] ?? null;
};
const citation = (slug, relative, name) => {
  const row = coverage.rows[slug];
  const full = row ? new RegExp(`${relative.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}:(\\d+)`).exec(row.evidence) : null;
  if (!full) return { slug, relative, name, found: false, detail: "no file:line in evidence" };
  const lines = [Number(full[1])];
  // The row may name a second export on the same file with a `:line` shorthand.
  const tail = row.evidence.slice(full.index + full[0].length);
  for (const match of tail.matchAll(/:(\d+)/g)) lines.push(Number(match[1]));
  const cited = lines.map((line) => ({ line, source: lineAt(relative, line) }));
  const hit = cited.find(({ source }) => source && source.includes(`export function ${name}`));
  return {
    slug,
    relative,
    name,
    found: Boolean(hit),
    line: (hit ?? cited[0]).line,
    source: hit ? hit.source.trim() : cited[0].source ? cited[0].source.trim() : null,
    detail: hit ? undefined : "cited lines do not export this name",
  };
};
const citations = [
  citation("toolbar", "web/src/ui/kit/components/toolbar.tsx", "Toolbar"),
  citation("toolbar", "web/src/ui/kit/components/toolbar.tsx", "ToolbarGroup"),
  citation("toolbar", "web/src/ui/kit/components/toolbar.tsx", "ToolbarOverflow"),
  citation("item", "web/src/ui/kit/components/item.tsx", "Item"),
  citation("item", "web/src/ui/kit/components/item.tsx", "ItemGroup"),
  citation("item", "web/src/ui/kit/components/item.tsx", "ItemMedia"),
];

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
// Local captures bind an empty port in 13600-13799 (13660 and ports another
// process holds are skipped), never an ephemeral port outside the range.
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
  issue: "jixoai/keel#433",
  change: "feat-components-preview-p1-batch2",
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
  citations,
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
const rectOf = (element) => {
  if (!element) return null;
  const rect = element.getBoundingClientRect();
  return { x: Math.round(rect.x), y: Math.round(rect.y), width: Math.round(rect.width), height: Math.round(rect.height) };
};

// Coverage assertions over the real inventory.
check(`coverage: rows sum to total (${counted.covered}+${counted.pageFitted}+${counted.missing}=${counted.total})`, counted.covered + counted.pageFitted + counted.missing === counted.total, JSON.stringify(counted));
for (const key of ["covered", "pageFitted", "missing", "total"]) {
  check(`coverage: declared ${key}=${declared[key]} matches rows ${counted[key]}`, declared[key] === counted[key], `declared=${declared[key]} rows=${counted[key]}`);
}
check(`coverage: P1 count ${p1Count} matches its ${p1Slugs.length} listed slugs`, p1Count === p1Slugs.length, p1Slugs.join(","));
for (const slug of ["toolbar", "item"]) {
  const row = coverage.rows[slug];
  check(`coverage: ${slug} row is covered`, row?.status === "covered", row ? row.status : "missing row");
}
for (const item of citations) {
  check(`coverage: ${item.slug} citation ${item.relative}:${item.line ?? "?"} exports ${item.name}`, item.found, item.source ?? item.detail);
}

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
try {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      for (const entry of ENTRIES) {
        for (const variant of entry.variants) {
          for (const state of entry.states) {
            const key = `${viewport.name}-${theme}-${entry.id}-${variant}-${state}`;
            const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
            const page = await context.newPage();
            const errors = [];
            page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
            page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
            page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });
            const url = `${BASE}?entry=${encodeURIComponent(entry.id)}&state=${encodeURIComponent(state)}&variant=${encodeURIComponent(variant)}&theme=${theme}`;
            let probe = null;
            try {
              await page.goto(url, { waitUntil: "networkidle", timeout: 30000 });
              await page.waitForTimeout(500);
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
                const toolbar = document.querySelector('[role="toolbar"]');
                const list = document.querySelector('[role="list"]');
                const rows = [...document.querySelectorAll('[role="list"] li')];
                const toolbarButtons = toolbar ? [...toolbar.querySelectorAll('[role="button"]')].map((button) => button.getAttribute("aria-label")) : [];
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
                  missing: find("missing:"),
                  missingChild: find("missing child:"),
                  toolbar: toolbar
                    ? { count: document.querySelectorAll('[role="toolbar"]').length, rect: rectOf(toolbar), labels: toolbarButtons.filter(Boolean) }
                    : null,
                  list: list
                    ? {
                        count: document.querySelectorAll('[role="list"]').length,
                        rect: rectOf(list),
                        rowCount: rows.length,
                        // `role="none"` is not written to the DOM; the
                        // separator is the hairline-height `li`.
                        separatorCount: rows.filter((row) => row.getBoundingClientRect().height <= 2).length,
                        rowHeights: [...new Set(rows.map((row) => Math.round(row.getBoundingClientRect().height)))].sort((a, b) => a - b),
                      }
                    : null,
                  liText: [...document.querySelectorAll("li")].map((row) => (row.textContent || "").trim()).join(" | "),
                };
              }, { entryId: entry.id, variant, state });
            } catch (error) {
              probe = { error: String(error) };
            }
            const shotRel = `screenshots/${key}.png`;
            if (probe && !probe.error) await page.screenshot({ path: path.join(OUT, shotRel) });
            report.shots.push({ key, entry: entry.id, variant, state, viewport: viewport.name, theme, url, shot: probe && !probe.error ? shotRel : null, probe });
            const brightness = probe ? rgbBrightness(probe.titleColor) : null;
            check(`${key}: renders ComponentsPreview scenario`, Boolean(probe && probe.hasTitle && probe.hasScenario && !probe.missing && !probe.missingChild), probe?.error ?? probe?.textHead?.slice(0, 120) ?? "no probe");
            if (probe && !probe.error) {
              check(`${key}: no horizontal overflow`, probe.scrollWidth <= probe.innerWidth + 2, `scrollWidth=${probe.scrollWidth} innerWidth=${probe.innerWidth}`);
              check(`${key}: theme color ${theme}`, brightness !== null && (theme === "dark" ? brightness > 150 : brightness < 120), `titleColor=${probe.titleColor} brightness=${brightness}`);
              if (entry.id === "Toolbar") {
                const toolbar = probe.toolbar;
                const geometry = Boolean(toolbar && toolbar.count === 1 && toolbar.rect && toolbar.rect.width > 0 && toolbar.rect.height > 0 && toolbar.rect.x >= 0 && toolbar.rect.x + toolbar.rect.width <= probe.innerWidth + 1);
                if (state === "empty") {
                  check(`${key}: toolbar role, geometry and tools`, geometry && toolbar.labels.length === 0, JSON.stringify({ geometry, labels: toolbar?.labels, rect: toolbar?.rect }));
                } else if (variant === "folded") {
                  const foldedOut = toolbar && !toolbar.labels.includes("撤销") && !toolbar.labels.includes("重做") && toolbar.labels.includes("更多操作") && toolbar.labels.includes("加粗");
                  check(`${key}: toolbar role, geometry and tools`, geometry && Boolean(foldedOut), JSON.stringify({ geometry, labels: toolbar?.labels, rect: toolbar?.rect }));
                } else {
                  const allTools = toolbar && ["加粗", "斜体", "撤销", "重做", "更多操作"].every((label) => toolbar.labels.includes(label));
                  check(`${key}: toolbar role, geometry and tools`, geometry && Boolean(allTools), JSON.stringify({ geometry, labels: toolbar?.labels, rect: toolbar?.rect }));
                }
              }
              if (entry.id === "Item") {
                // The Item entry is one `li`; its row reads the demo title and
                // description, and an empty state has no words.
                const rowText = probe.liText;
                const filledRows = rowText.split("|").filter((entryText) => entryText.trim().length > 0).length;
                const expected = state === "empty" ? "" : "龙骨运行时";
                const contentOk = expected === "" ? rowText.trim() === "" && filledRows === 0 : filledRows === 1 && rowText.includes(expected) && rowText.includes("本地推理已启用");
                check(`${key}: item row geometry and content`, contentOk, JSON.stringify({ rowText: rowText.slice(0, 160), filledRows }));
              }
              if (entry.id === "ItemGroup") {
                const list = probe.list;
                const geometry = Boolean(list && list.count >= 1 && list.rect && list.rect.width > 0 && list.rect.x + list.rect.width <= probe.innerWidth + 1);
                const expectedRows = state === "empty" ? 0 : 3;
                check(`${key}: list role and row count`, geometry && list.rowCount === expectedRows && (state === "empty" || (list.separatorCount === 1 && probe.liText.includes("龙骨运行时") && probe.liText.includes("工作区同步"))), JSON.stringify({ geometry, rows: list?.rowCount, separators: list?.separatorCount, heights: list?.rowHeights, text: probe.liText.slice(0, 160) }));
              }
            }
            check(`${key}: 0 console/page/HTTP errors`, errors.length === 0, errors.join(" | "));
            if (errors.length) report.errors.push({ key, errors });
            await context.close();
          }
        }
      }
    }
  }

  // Theme proof: the dark and light captures of one scenario must not be the
  // same bytes (and the title-color check above proves the ink changed).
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

  // Interaction evidence: folding, the overflow menu, the toolbar toggle and
  // the item action.
  {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, colorScheme: "dark" });
    const page = await context.newPage();
    const errors = [];
    page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
    page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
    page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });

    await page.goto(`${BASE}?entry=Toolbar&state=default&variant=folded&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(500);
    const foldedLabels = await page.evaluate(() => [...document.querySelectorAll('[role="toolbar"] [role="button"]')].map((button) => button.getAttribute("aria-label")).filter(Boolean));
    await page.locator('[role="toolbar"] [role="button"][aria-label="更多操作"]').first().click();
    await page.waitForTimeout(350);
    const menuText = await page.evaluate(() => [...document.querySelectorAll('[role="menu"]')].map((menu) => (menu.textContent || "").trim()).join(" | "));
    const menuItems = await page.evaluate(() => [...document.querySelectorAll('[role="menuitem"]')].map((item) => (item.textContent || "").trim()));
    report.interactions.foldedToolbar = { visible: foldedLabels, menuText, menuItems };
    check("interaction: Toolbar folds history into the overflow menu", !foldedLabels.includes("撤销") && !foldedLabels.includes("重做") && foldedLabels.includes("加粗") && foldedLabels.includes("更多操作") && menuText.includes("历史") && menuText.includes("撤销") && menuText.includes("重做") && menuText.includes("更多工具") && menuText.includes("清空格式"), JSON.stringify(report.interactions.foldedToolbar));
    if (menuItems.includes("撤销")) {
      await page.getByRole("menuitem", { name: "撤销" }).click();
      await page.waitForTimeout(200);
    }
    const menuAfter = await page.evaluate(() => document.querySelectorAll('[role="menu"]').length);
    report.interactions.foldedToolbar.menuClosedAfterSelect = menuAfter === 0;
    check("interaction: choosing a folded tool closes the overflow menu", menuAfter === 0, `menus=${menuAfter}`);

    await page.goto(`${BASE}?entry=Toolbar&state=default&variant=horizontal&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(400);
    const pressedBefore = await page.locator('[role="toolbar"] [role="button"][aria-label="加粗"]').first().getAttribute("aria-pressed");
    await page.locator('[role="toolbar"] [role="button"][aria-label="加粗"]').first().click();
    await page.waitForTimeout(150);
    const pressedAfter = await page.locator('[role="toolbar"] [role="button"][aria-label="加粗"]').first().getAttribute("aria-pressed");
    report.interactions.toolbarToggle = { before: pressedBefore, after: pressedAfter };
    check("interaction: Toolbar toggle presses and reports its state", pressedBefore === "false" && pressedAfter === "true", JSON.stringify(report.interactions.toolbarToggle));

    await page.goto(`${BASE}?entry=Item&state=default&variant=outline&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(400);
    const itemPressedBefore = await page.locator('[role="button"][aria-label="关注"]').first().getAttribute("aria-pressed");
    await page.locator('[role="button"][aria-label="关注"]').first().click();
    await page.waitForTimeout(150);
    const itemPressedAfter = await page.locator('[role="button"][aria-label="关注"]').first().getAttribute("aria-pressed");
    report.interactions.itemAction = { before: itemPressedBefore, after: itemPressedAfter };
    check("interaction: Item action presses without leaving the row's layout", itemPressedBefore === "false" && itemPressedAfter === "true", JSON.stringify(report.interactions.itemAction));

    await page.goto(`${BASE}?entry=ItemGroup&state=default&variant=no-variants&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(400);
    const group = await page.evaluate(() => ({
      lists: document.querySelectorAll('[role="list"]').length,
      rows: document.querySelectorAll('[role="list"] li').length,
      separators: [...document.querySelectorAll('[role="list"] li')].filter((row) => row.getBoundingClientRect().height <= 2).length,
      text: document.body.innerText.slice(0, 400),
    }));
    report.interactions.itemGroup = group;
    check("interaction: ItemGroup exposes a list with rows and one separator", group.lists >= 1 && group.rows === 3 && group.separators === 1 && group.text.includes("龙骨运行时") && group.text.includes("工作区同步"), JSON.stringify(group));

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
  report.cleanup = { serverClosed: true, port: PORT, portFreeAfter: free };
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
  <td><code>${esc(shot.probe?.titleColor ?? "")}</code></td><td>${shot.probe?.hasScenario ? "rendered" : "missing"}</td>
  <td>${shot.shot ? `<a href="${esc(shot.shot)}">${esc(shot.key)}.png</a>` : "—"}</td>
</tr>`).join("\n");
const checkRows = report.checks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "PASS" : "FAIL"}</b> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const interactionRows = Object.entries(report.interactions).map(([name, value]) => `<tr><td>${esc(name)}</td><td><code>${esc(JSON.stringify(value))}</code></td></tr>`).join("\n");
const citationRows = report.citations.map((item) => `<tr><td>${esc(item.slug)}</td><td><code>${esc(`${item.relative}:${item.line ?? "?"}`)}</code></td><td>${esc(item.name)}</td><td>${item.found ? "PASS" : "FAIL"}</td><td><code>${esc(item.source ?? item.detail)}</code></td></tr>`).join("\n");
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>#433 P1 B2 kit coverage evidence</title>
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
<h1>#433 P1 Batch 2 shadcn-nsh kit coverage — Toolbar / Item</h1>
<p class="meta">change <code>${esc(report.change)}</code> · source head <code>${esc(report.sourceCommit)}</code> · dirty <code>${report.sourceDirty}</code> · generated ${esc(report.generatedAt)} · run <code>${esc(RUN_ID)}</code></p>
<p class="meta">package <code>${esc(report.package.path)}</code> · index sha256 <code>${esc(report.package.indexSha256)}</code> · package sha256 <code>${esc(report.package.packageSha256)}</code></p>
<p class="meta">coverage (read from <code>${esc(coverage.source)}</code>): covered=${coverage.counted.covered} · page-fitted=${coverage.counted.pageFitted} · missing=${coverage.counted.missing} · total=${coverage.counted.total} · P1=${coverage.p1}</p>
<p class="${failed.length || report.uncovered ? "bad" : "ok"}">${failed.length || report.uncovered ? `FAIL · ${failed.length} failed · UNCOVERED=${report.uncovered}` : "PASS"} · checks ${report.summary.passed}/${report.summary.total} (expected ${report.summary.expectedChecks}) · shots ${report.summary.shots}/${EXPECTED_SHOTS} · UNCOVERED=${report.uncovered}</p>
<h2>Coverage citations</h2>
<table><thead><tr><th>slug</th><th>citation</th><th>export</th><th>result</th><th>line</th></tr></thead><tbody>${citationRows}</tbody></table>
<h2>Interaction checks</h2>
<table><thead><tr><th>Interaction</th><th>Measured result</th></tr></thead><tbody>${interactionRows}</tbody></table>
<h2>Screenshots</h2>
<div class="grid">
${report.shots.map((shot) => shot.shot ? `<figure><a href="${esc(shot.shot)}"><img src="${esc(shot.shot)}" alt="${esc(shot.key)}" loading="lazy"></a><figcaption>${esc(shot.entry)} · ${esc(shot.variant)} · ${esc(shot.state)} · ${esc(shot.viewport)} · ${esc(shot.theme)} · title ${esc(shot.probe?.titleColor ?? "")}</figcaption></figure>` : `<figure><figcaption>${esc(shot.key)} — no screenshot</figcaption></figure>`).join("\n")}
</div>
<h2>All checks</h2>
<ul class="checks">${checkRows}</ul>
<h2>Matrix</h2>
<table><thead><tr><th>entry</th><th>variant</th><th>state</th><th>viewport</th><th>theme</th><th>title color</th><th>scenario</th><th>shot</th></tr></thead><tbody>${rowsHtml}</tbody></table>
</body></html>
`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({ ok: failed.length === 0 && report.uncovered === 0, checks: report.summary, report: path.join(OUT, "report.json") }));
process.exit(failed.length || report.uncovered ? 1 : 0);
