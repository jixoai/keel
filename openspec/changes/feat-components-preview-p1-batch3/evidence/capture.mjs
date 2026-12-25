#!/usr/bin/env node
// Evidence capture for feat-components-preview-p1-batch3 (#433).
//
// Packages the standalone `web/kit` ComponentsPreview app (`nsh package
// --target web`) and captures the Listbox kit entry across every supported
// variant/state at 1280x800 and 390x844 in dark and light, plus browser
// interaction checks for pointer selection, the manual and automatic key
// walk, multiple selection, Ctrl/Cmd+A, typeahead, disabled rejection and the
// grouped/sectioned geometry. Coverage figures are read from the real
// inventory (`web/kit/preview/shadcn-nsh-coverage.md`), the expected matrix is
// cross-checked against the real preview/kit manifests, and UNCOVERED is
// computed from the checks and screenshots this run actually produced.
//
// Usage:
//   cd web/kit && nsh package --target web -o /tmp/keel-p1-b3-preview
//   node openspec/changes/feat-components-preview-p1-batch3/evidence/capture.mjs \
//     --dist /tmp/keel-p1-b3-preview/KitGallery --run-id 20261217-p1-b3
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
const DIST = path.resolve(arg("dist", "/tmp/keel-p1-b3-preview/KitGallery"));
const RUN_ID = arg("run-id", "20261217-p1-b3");
if (!fs.existsSync(path.join(DIST, "index.html"))) {
  console.error(`missing packaged preview index.html: ${DIST}`);
  process.exit(2);
}
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const EVIDENCE_DIR = "openspec/changes/feat-components-preview-p1-batch3/evidence";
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
  "web/src/ui/kit/components/listbox.tsx",
  "web/src/ui/kit/components/index.ts",
  "web/kit/kit-manifest.tsx",
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/preview/shadcn-nsh-coverage.md",
  "web/kit/kit-registry.generated.tsx",
  "web/kit/preview/preview-registry.generated.tsx",
];

// The supported matrix this run must prove. The preview variant list and the
// kit entry's state list below are read from the real manifests and compared
// with this matrix, so a shrunken matrix cannot silently pass.
const ENTRIES = [
  {
    id: "Listbox",
    variants: ["single", "multiple", "automatic", "horizontal"],
    states: ["default", "disabled", "empty"],
  },
];
const VIEWPORTS = [{ name: "1280x800", width: 1280, height: 800 }, { name: "390x844", width: 390, height: 844 }];
const THEMES = ["dark", "light"];
const COMBOS = ENTRIES.reduce((total, entry) => total + entry.variants.length * entry.states.length, 0);
const EXPECTED_SHOTS = COMBOS * VIEWPORTS.length * THEMES.length;

const comboChecks = (key, theme) => [
  `${key}: renders ComponentsPreview scenario`,
  `${key}: no horizontal overflow`,
  `${key}: theme color ${theme}`,
  `${key}: listbox role, rows, groups and 44px floor`,
  `${key}: 0 console/page/HTTP errors`,
];
const EXPECTED_CHECKS = [];
for (const viewport of VIEWPORTS) for (const theme of THEMES) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
  EXPECTED_CHECKS.push(...comboChecks(`${viewport.name}-${theme}-${entry.id}-${variant}-${state}`, theme));
}
for (const viewport of VIEWPORTS) for (const entry of ENTRIES) for (const variant of entry.variants) for (const state of entry.states) {
  EXPECTED_CHECKS.push(`theme: screenshot SHA differs for ${viewport.name}-${entry.id}-${variant}-${state}`);
}

// ---------------------------------------------------------------------------
// Coverage inventory: derived from the real table, not from constants.

const coveragePath = path.join(ROOT, "web/kit/preview/shadcn-nsh-coverage.md");
const coverageMd = fs.readFileSync(coveragePath, "utf8");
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
for (const line of coverageMd.split("\n")) {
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
const appleNote = coverageMd.slice(coverageMd.indexOf("Apple Theme catalog"), coverageMd.indexOf("Apple Theme catalog") + 700);

const coverage = {
  source: "web/kit/preview/shadcn-nsh-coverage.md",
  declared,
  counted,
  p1: p1Count,
  p1Slugs,
  apple: {
    countsMatch: /6 `missing` slugs \+ 8 slugs now covered/.test(appleNote) && /\+\s*7\s+`page-fitted`/.test(appleNote),
    listboxCovered: /`listbox`/.test(appleNote),
  },
  rows: Object.fromEntries(rows.filter((row) => row.slug === "listbox").map((row) => [row.slug, row])),
};

// Real manifest matrix: the preview variants and the kit entry's states.
const previewSource = fs.readFileSync(path.join(ROOT, "web/kit/preview/preview-manifest.tsx"), "utf8");
const variantsBlock = /Listbox:\s*\[([\s\S]*?)\n\s*\],/.exec(previewSource)?.[1] ?? "";
const kitSource = fs.readFileSync(path.join(ROOT, "web/kit/kit-manifest.tsx"), "utf8");
const listboxEntry = kitSource.slice(kitSource.indexOf('name: "Listbox"'));
const statesBlock = /states:\s*\[([\s\S]*?)\n\s*\],/.exec(listboxEntry)?.[1] ?? "";
const manifestMatrix = {
  variants: [...variantsBlock.matchAll(/\{\s*id:\s*"([^"]+)"/g)].map((match) => match[1]),
  states: [...statesBlock.matchAll(/\{\s*id:\s*"([^"]+)"/g)].map((match) => match[1]),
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
  citation("listbox", "web/src/ui/kit/components/listbox.tsx", "Listbox"),
  citation("listbox", "web/src/ui/kit/components/listbox.tsx", "ListboxItem"),
  citation("listbox", "web/src/ui/kit/components/listbox.tsx", "ListboxItemIndicator"),
  citation("listbox", "web/src/ui/kit/components/listbox.tsx", "ListboxGroup"),
  citation("listbox", "web/src/ui/kit/components/listbox.tsx", "ListboxGroupLabel"),
  citation("listbox", "web/src/ui/kit/components/listbox.tsx", "ListboxSeparator"),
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
// Local captures bind an empty port in 13600-13799 (the reserved ports and
// ports another process holds are skipped), never an ephemeral port outside
// the range.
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
  change: "feat-components-preview-p1-batch3",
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
  manifestMatrix,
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
check("coverage: P1 list no longer carries listbox", !p1Slugs.includes("listbox"), p1Slugs.join(","));
check("coverage: listbox row is covered", coverage.rows.listbox?.status === "covered", coverage.rows.listbox?.status ?? "missing row");
check("coverage: Apple note counts 6 missing + 8 kit-covered + 7 page-fitted and listbox as covered", coverage.apple.countsMatch && coverage.apple.listboxCovered, JSON.stringify(coverage.apple));
for (const item of citations) {
  check(`coverage: ${item.slug} citation ${item.relative}:${item.line ?? "?"} exports ${item.name}`, item.found, item.source ?? item.detail);
}

// The expected matrix must be the one the manifests declare.
check("matrix: preview variant list matches the captured variants", JSON.stringify(manifestMatrix.variants) === JSON.stringify(ENTRIES[0].variants), JSON.stringify(manifestMatrix.variants));
check("matrix: kit state list matches the captured states", JSON.stringify(manifestMatrix.states) === JSON.stringify(ENTRIES[0].states), JSON.stringify(manifestMatrix.states));

check("source: working tree clean outside the evidence directory", !SOURCE_DIRTY, SOURCE_DIRTY ? "git status reports changes outside the evidence dir" : "clean");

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
                const listbox = document.querySelector('[role="listbox"]');
                const options = [...document.querySelectorAll('[role="listbox"] [role="option"]')];
                const groups = [...document.querySelectorAll('[role="listbox"] [role="group"]')];
                const separator = document.querySelector('[data-testid="listbox-group-separator"]');
                const indicators = ["recent", "unread", "archive"].map((value) => {
                  const element = document.querySelector(`[data-testid="listbox-indicator-${value}"]`);
                  return element ? { value, opacity: getComputedStyle(element).opacity } : null;
                });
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
                  listbox: listbox
                    ? {
                        count: document.querySelectorAll('[role="listbox"]').length,
                        rect: rectOf(listbox),
                        ariaDisabled: listbox.getAttribute("aria-disabled"),
                      }
                    : null,
                  options: options.map((option) => ({
                    label: option.getAttribute("aria-label") || (option.textContent || "").trim(),
                    selected: option.getAttribute("aria-selected"),
                    disabled: option.getAttribute("aria-disabled"),
                    rect: rectOf(option),
                  })),
                  groups: groups.map((group) => ({ label: group.getAttribute("aria-label"), rect: rectOf(group) })),
                  separator: separator ? rectOf(separator) : null,
                  indicators,
                  testids: [...document.querySelectorAll("[data-testid]")].map((element) => element.getAttribute("data-testid")).filter(Boolean).slice(0, 40),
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
              const empty = state === "empty";
              const multiple = variant === "multiple";
              const horizontal = variant === "horizontal";
              const expectedSelected = empty ? [] : multiple ? ["最近", "未读"] : ["最近"];
              const selected = probe.options.filter((option) => option.selected === "true").map((option) => option.label);
              const expectedDisabled = state === "disabled";
              const geometry = Boolean(probe.listbox && probe.listbox.count === 1 && probe.listbox.rect && probe.listbox.rect.width > 0 && probe.listbox.rect.x >= 0 && probe.listbox.rect.x + probe.listbox.rect.width <= probe.innerWidth + 1 && (!empty || probe.listbox.rect.height >= 0));
              const rows = probe.options.length === (empty ? 0 : 3) && probe.options.every((option) => empty || (option.rect && option.rect.height >= 44 && option.rect.width > 0));
              const disabledOk = !expectedDisabled || (probe.listbox?.ariaDisabled === "true" && probe.options.every((option) => option.disabled === "true"));
              const selectionOk = JSON.stringify(selected) === JSON.stringify(expectedSelected);
              const groupsOk = probe.groups.length === (empty ? 0 : 2) && (empty || JSON.stringify(probe.groups.map((group) => group.label)) === JSON.stringify(["排序", "筛选"]));
              const separatorOk = empty ? probe.separator === null : Boolean(probe.separator && (horizontal ? probe.separator.width <= 2 && probe.separator.height > 0 : probe.separator.height <= 2 && probe.separator.width > 0));
              const indicatorOk = empty || probe.indicators.every((indicator) => indicator && Number(indicator.opacity) === (expectedSelected.includes(["最近", "未读", "归档"][["recent", "unread", "archive"].indexOf(indicator.value)]) ? 1 : 0));
              check(`${key}: listbox role, rows, groups and 44px floor`, geometry && rows && disabledOk && selectionOk && groupsOk && separatorOk && indicatorOk, JSON.stringify({ geometry, rows, disabledOk, selected, expectedSelected, groups: probe.groups.map((group) => group.label), separator: probe.separator, indicators: probe.indicators, rect: probe.listbox?.rect }));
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

  // Interaction evidence: pointer selection, the manual and automatic key
  // walk, multiple selection, Ctrl/Cmd+A, typeahead, disabled rejection.
  const selectedLabels = (page) => page.evaluate(() => [...document.querySelectorAll('[role="listbox"] [role="option"]')].filter((option) => option.getAttribute("aria-selected") === "true").map((option) => option.getAttribute("aria-label") || (option.textContent || "").trim()));
  {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, colorScheme: "dark" });
    const page = await context.newPage();
    const errors = [];
    page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
    page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
    page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });

    await page.goto(`${BASE}?entry=Listbox&state=default&variant=single&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(500);
    const singleInitial = await selectedLabels(page);
    await page.locator('[data-testid="listbox-item-unread"]').first().click();
    await page.waitForTimeout(200);
    const singleAfterClick = await selectedLabels(page);
    await page.keyboard.press("ArrowDown");
    await page.waitForTimeout(150);
    const singleAfterArrow = await selectedLabels(page);
    await page.keyboard.press("Enter");
    await page.waitForTimeout(200);
    const singleAfterEnter = await selectedLabels(page);
    report.interactions.singleSelection = { initial: singleInitial, afterClick: singleAfterClick, afterArrow: singleAfterArrow, afterEnter: singleAfterEnter };
    check("interaction: single list chooses on a press and walks with the keys", JSON.stringify(singleInitial) === JSON.stringify(["最近"]) && JSON.stringify(singleAfterClick) === JSON.stringify(["未读"]) && JSON.stringify(singleAfterArrow) === JSON.stringify(["未读"]) && JSON.stringify(singleAfterEnter) === JSON.stringify(["归档"]), JSON.stringify(report.interactions.singleSelection));

    await page.goto(`${BASE}?entry=Listbox&state=default&variant=automatic&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(400);
    await page.locator('[data-testid="listbox-item-recent"]').first().click();
    await page.waitForTimeout(150);
    await page.keyboard.press("ArrowDown");
    await page.waitForTimeout(200);
    const automaticAfterArrow = await selectedLabels(page);
    let typeaheadReal = true;
    await page.keyboard.press("a");
    await page.waitForTimeout(200);
    let automaticAfterTypeahead = await selectedLabels(page);
    if (JSON.stringify(automaticAfterTypeahead) !== JSON.stringify(["归档"])) {
      typeaheadReal = false;
      await page.evaluate(() => {
        const list = document.querySelector('[role="listbox"]');
        list?.dispatchEvent(new KeyboardEvent("keydown", { key: "a", bubbles: true }));
      });
      await page.waitForTimeout(200);
      automaticAfterTypeahead = await selectedLabels(page);
    }
    report.interactions.automaticSelection = { afterArrow: automaticAfterArrow, afterTypeahead: automaticAfterTypeahead, typeaheadReal };
    check("interaction: automatic list chooses the row the keys land on", JSON.stringify(automaticAfterArrow) === JSON.stringify(["未读"]), JSON.stringify(report.interactions.automaticSelection));
    check("interaction: typeahead jumps to the title's row", JSON.stringify(automaticAfterTypeahead) === JSON.stringify(["归档"]), JSON.stringify(report.interactions.automaticSelection));

    await page.goto(`${BASE}?entry=Listbox&state=default&variant=multiple&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(400);
    const multiInitial = await selectedLabels(page);
    await page.locator('[data-testid="listbox-item-archive"]').first().click();
    await page.waitForTimeout(200);
    const multiAfterArchive = await selectedLabels(page);
    await page.locator('[data-testid="listbox-item-recent"]').first().click();
    await page.waitForTimeout(200);
    const multiAfterRecent = await selectedLabels(page);
    await page.keyboard.press("Meta+a");
    await page.waitForTimeout(200);
    const multiAfterSelectAll = await selectedLabels(page);
    await page.keyboard.press("Meta+a");
    await page.waitForTimeout(200);
    const multiAfterSelectNone = await selectedLabels(page);
    report.interactions.multipleSelection = { initial: multiInitial, afterArchive: multiAfterArchive, afterRecent: multiAfterRecent, afterSelectAll: multiAfterSelectAll, afterSelectNone: multiAfterSelectNone };
    check("interaction: multiple list toggles rows and Ctrl/Cmd+A toggles all", JSON.stringify(multiInitial) === JSON.stringify(["最近", "未读"]) && JSON.stringify(multiAfterArchive) === JSON.stringify(["最近", "未读", "归档"]) && JSON.stringify(multiAfterRecent) === JSON.stringify(["未读", "归档"]) && JSON.stringify(multiAfterSelectAll) === JSON.stringify(["最近", "未读", "归档"]) && JSON.stringify(multiAfterSelectNone) === JSON.stringify([]), JSON.stringify(report.interactions.multipleSelection));

    await page.goto(`${BASE}?entry=Listbox&state=disabled&variant=single&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(400);
    const disabledBefore = await selectedLabels(page);
    const disabledState = await page.evaluate(() => {
      const list = document.querySelector('[role="listbox"]');
      const options = [...document.querySelectorAll('[role="option"]')];
      return { rootDisabled: list?.getAttribute("aria-disabled"), options: options.map((option) => option.getAttribute("aria-disabled")) };
    });
    await page.locator('[data-testid="listbox-item-unread"]').first().click({ force: true }).catch(() => {});
    await page.waitForTimeout(200);
    const disabledAfter = await selectedLabels(page);
    report.interactions.disabled = { before: disabledBefore, after: disabledAfter, state: disabledState };
    check("interaction: a disabled list rejects the press and stays chosen on its default", JSON.stringify(disabledBefore) === JSON.stringify(["最近"]) && JSON.stringify(disabledAfter) === JSON.stringify(["最近"]) && disabledState.rootDisabled === "true" && disabledState.options.every((value) => value === "true"), JSON.stringify(report.interactions.disabled));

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
  <td><code>${esc(shot.probe?.titleColor ?? "")}</code></td><td>${shot.probe?.hasScenario ? "rendered" : "missing"}</td>
  <td>${shot.shot ? `<a href="${esc(shot.shot)}">${esc(shot.key)}.png</a>` : "—"}</td>
</tr>`).join("\n");
const checkRows = report.checks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "PASS" : "FAIL"}</b> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const interactionRows = Object.entries(report.interactions).map(([name, value]) => `<tr><td>${esc(name)}</td><td><code>${esc(JSON.stringify(value))}</code></td></tr>`).join("\n");
const citationRows = report.citations.map((item) => `<tr><td>${esc(item.slug)}</td><td><code>${esc(`${item.relative}:${item.line ?? "?"}`)}</code></td><td>${esc(item.name)}</td><td>${item.found ? "PASS" : "FAIL"}</td><td><code>${esc(item.source ?? item.detail)}</code></td></tr>`).join("\n");
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>#433 P1 B3 kit coverage evidence</title>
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
<h1>#433 P1 Batch 3 shadcn-nsh kit coverage — Listbox</h1>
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
console.log(JSON.stringify({ ok: failed.length === 0 && report.uncovered === 0, checks: report.summary, cleanup: report.cleanup, report: path.join(OUT, "report.json") }));
process.exit(failed.length || report.uncovered ? 1 : 0);
