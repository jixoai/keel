#!/usr/bin/env node
// ComponentsPreview canonical packaged evidence (#430/#431/#432/#433 + review P2s).
//
// NOTE (S2-A #528, 2026-12-20): this generator covers the preview-only
// ComponentsPreview/ShellPreview package. `scripts/preview-production-regression.mjs`
// (the old product-chrome regression lane) is DEPRECATED after NativeShell and
// is no longer hashed here; the product shell evidence now lives in
// openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2a-native-shell/ and
// .../2026-12-20-sg-v1.8.1/. The `?mode=shell` ShellPreview remains preview-only
// (S2-D accepts it as-is), so its 208px/280px geometry assertions are unchanged.
//
// Rebuild the canonical five-player package first:
//   HTTPS_PROXY=... HTTP_PROXY=... ALL_PROXY=... node scripts/preview-canvas-build.mjs /tmp/keel-preview-dual
// Then run this script (it serves --dist on an ephemeral loopback port and removes no files outside its run dir):
//   PLAYWRIGHT_CORE=<path-to-playwright-core> node scripts/preview-canvas-evidence.mjs \
//     --dist /tmp/keel-preview-dual --run-id 20261217-r438-fix
//
// Outputs under openspec/changes/feat-components-preview-shell/evidence/preview/canvas/<run-id>/:
//   report.json  — checks, measurements, source/package hashes, errors matrix
//   report.html  — script-generated HTML report with screenshots
//   screenshots/ — 1280×800 / 390×844 × dark/light for canvas, Modal, clamp extremes,
//                  InputGroup, ContainerProof (card + Modal), Apple Theme player and Shell.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(name);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const DIST = path.resolve(arg("--dist", "/tmp/keel-preview-dual"));
const RUN_ID = arg("--run-id", `run-${new Date().toISOString().replace(/[-:.TZ]/g, "").slice(0, 14)}`);
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
if (!fs.existsSync(path.join(DIST, "index.html"))) throw new Error(`canonical dist missing index.html: ${DIST}`);
const OUT = path.join(ROOT, "openspec/changes/feat-components-preview-shell/evidence/preview/canvas", RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const loadPlaywright = () => {
  const require = createRequire(import.meta.url);
  const candidates = [process.env.PLAYWRIGHT_CORE, "playwright-core"].filter(Boolean);
  for (const candidate of candidates) {
    try { return require(candidate); } catch { /* try the next resolver */ }
  }
  throw new Error("playwright-core not found; set PLAYWRIGHT_CORE to a playwright-core module path");
};
const { chromium } = loadPlaywright();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const dirHash = (dir) => {
  const h = createHash("sha256");
  const walk = (current) => {
    for (const entry of fs.readdirSync(current, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const full = path.join(current, entry.name);
      if (entry.isDirectory()) walk(full);
      else {
        h.update(path.relative(dir, full));
        h.update("\0");
        h.update(fs.readFileSync(full));
        h.update("\0");
      }
    }
  };
  walk(dir);
  return h.digest("hex");
};
const git = (cmdArgs) => execFileSync("git", ["-C", ROOT, ...cmdArgs], { encoding: "utf8" }).trim();
const sourceFiles = [
  ...git(["diff", "--name-only", "origin/main"])
    .split("\n")
    .filter((file) => file && (
      file.startsWith("web/kit/") ||
      file.startsWith("web/src/ui/kit/") ||
      file === "web/theme.json" ||
      file === "web/tsconfig.json" ||
      file === "web/src/screens/board/queue.tsx" ||
      file === "scripts/preview-canvas-build.mjs" ||
      file === "scripts/preview-canvas-evidence.mjs" ||
      file === "scripts/kit-gate.sh"
    )),
];
for (const file of ["scripts/preview-canvas-build.mjs", "scripts/preview-canvas-evidence.mjs", "web/tsconfig.json", "web/theme.json"]) {
  if (!sourceFiles.includes(file)) sourceFiles.push(file);
}
sourceFiles.sort();
let nshVersion = "unknown";
try { nshVersion = execFileSync("nsh", ["--version"], { encoding: "utf8" }).trim(); } catch { /* recorded as unknown */ }

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "application/javascript",
  ".css": "text/css",
  ".wasm": "application/wasm",
  ".json": "application/json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};
const server = createServer((req, res) => {
  try {
    const pathname = decodeURIComponent(new URL(req.url, "http://local").pathname);
    const rel = pathname === "/" ? "index.html" : pathname.replace(/^\//, "");
    const file = path.join(DIST, rel);
    if (!file.startsWith(DIST + path.sep)) throw new Error("path");
    res.setHeader("Content-Type", MIME[path.extname(file)] ?? "application/octet-stream");
    res.end(fs.readFileSync(file));
  } catch {
    res.statusCode = 404;
    res.end("not found");
  }
});
await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
const BASE = `http://127.0.0.1:${server.address().port}/`;

const report = {
  schemaVersion: 2,
  generatedAt: new Date().toISOString(),
  issue: "jixoai/keel#438 (#430/#431/#432/#433, Refs #433)",
  sourceCommit: git(["rev-parse", "HEAD"]),
  sourceDirty: git(["status", "--porcelain", "--untracked-files=no"]).length > 0,
  nshVersion,
  dist: DIST,
  runId: RUN_ID,
  sourceHashes: Object.fromEntries(sourceFiles.map((file) => [file, shaFile(path.join(ROOT, file))])),
  package: {
    hash: dirHash(DIST),
    fileCount: fs.readdirSync(DIST, { recursive: true, withFileTypes: true }).filter((entry) => entry.isFile()).length,
    indexSha256: shaFile(path.join(DIST, "index.html")),
    bootSha256: shaFile(path.join(DIST, "boot.js")),
  },
  viewports: [{ name: "1280", width: 1280, height: 800 }, { name: "390", width: 390, height: 844 }],
  themes: ["dark", "light"],
  checks: [],
  results: {},
  toolbarEntry: {},
  residual: [
    "NSH packaged semantic-class transport remains BLOCKED/UNCOVERED; testID is used for behavior/geometry probes only.",
    "Slider (shadcn-nsh v0.20.0 packages/ui/slider.tsx:152 TS2740 under nsh 0.10) remains UNCOVERED and is not hand-imitated.",
    "Legacy ComponentsCanvas (non-canonical historical harness) still has no `展示` entry and an unspecified 390 Modal presentation; optional P2, not claimed here.",
  ],
};
const check = (name, pass, detail) => {
  report.checks.push({ name, pass: Boolean(pass), detail });
  if (!pass) console.error("FAIL", name, detail);
};
const esc = (value) => String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[ch]));

const browser = await chromium.launch({
  executablePath: CHROME,
  headless: true,
  args: ["--no-sandbox", "--disable-dev-shm-usage"],
});

async function newPage(width, height) {
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1, colorScheme: "dark" });
  const page = await context.newPage();
  const errors = [];
  page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
  page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
  page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()}: ${response.url()}`); });
  return { context, page, errors };
}
const waitReady = async (page, selector = '[data-testid="canvas-chrome-root"]') => {
  await page.waitForSelector(selector, { state: "visible", timeout: 15000 });
  await page.waitForTimeout(700);
};
const clickPresent = async (page, entryId = "Button") => {
  const cardTrigger = page.locator(`[data-testid="canvas-card-present-${entryId}"]`);
  if (await cardTrigger.count() && await cardTrigger.isVisible()) await cardTrigger.click();
  else await page.locator('[data-testid="canvas-present"]').click();
};

const readCamera = (page) => page.evaluate(() => {
  const world = document.querySelector("#world");
  const viewport = document.querySelector("#viewport");
  const matrix = new DOMMatrix(getComputedStyle(world).transform);
  const wr = world.getBoundingClientRect();
  const vr = viewport.getBoundingClientRect();
  const worldWidth = world.offsetWidth;
  const worldHeight = world.offsetHeight;
  const scale = matrix.a;
  return {
    scale,
    panX: matrix.e,
    panY: matrix.f,
    transform: world.style.transform,
    worldWidth,
    worldHeight,
    viewport: { x: Math.round(vr.x), y: Math.round(vr.y), width: Math.round(vr.width), height: Math.round(vr.height), right: Math.round(vr.right), bottom: Math.round(vr.bottom) },
    worldRect: { left: wr.left, top: wr.top, right: wr.right, bottom: wr.bottom, width: wr.width, height: wr.height },
    overlapX: Math.max(0, Math.min(wr.right, vr.right) - Math.max(wr.left, vr.left)),
    overlapY: Math.max(0, Math.min(wr.bottom, vr.bottom) - Math.max(wr.top, vr.top)),
    expectedOverlapX: Math.min(worldWidth * scale * 0.25, vr.width * 0.5),
    expectedOverlapY: Math.min(worldHeight * scale * 0.25, vr.height * 0.5),
  };
});

const findDragPoint = (page, dx, dy, mode) => page.evaluate(({ dx, dy, mode }) => {
  const interactive = "input, textarea, select, [contenteditable=true], [role=button], [role=combobox], [role=option], [role=menuitem], [role=tab], [role=slider], .nsh-scroll, a, label";
  const vp = document.querySelector("#viewport").getBoundingClientRect();
  const x0 = dx >= 0 ? vp.left + 8 : vp.left + 8 - dx;
  const x1 = dx >= 0 ? vp.right - 8 - dx : vp.right - 8;
  const y0 = dy >= 0 ? vp.top + 8 : vp.top + 8 - dy;
  const y1 = dy >= 0 ? vp.bottom - 8 - dy : vp.bottom - 8;
  for (let y = Math.ceil(y0 / 16) * 16; y <= y1; y += 16) {
    for (let x = Math.ceil(x0 / 16) * 16; x <= x1; x += 16) {
      const el = document.elementFromPoint(x, y);
      if (!el) continue;
      if (el.closest("#chrome, #presentation-layer, #shell-root, #apple-root")) continue;
      const surfaceHit = el.getAttribute("data-testid") === "canvas-world-surface" || Boolean(el.closest('[data-testid="canvas-world-surface"]'));
      const card = el.closest('[data-testid^="canvas-card-"]');
      if (mode === "card" && !card) continue;
      if (mode === "background" && !surfaceHit) continue;
      // The world surface is focusable/pressable (role=button in NSH), but the
      // boot page explicitly lets a pointerdown on it pan the canvas.
      if (!surfaceHit && el.closest(interactive)) continue;
      return { x, y, hit: el.getAttribute("data-testid") ?? el.tagName };
    }
  }
  return null;
}, { dx, dy, mode });

async function drag(page, point, dx, dy) {
  await page.mouse.move(point.x, point.y);
  await page.mouse.down();
  await page.mouse.move(point.x + dx, point.y + dy, { steps: 6 });
  await page.mouse.up();
  await page.waitForTimeout(90);
}

for (const viewport of report.viewports) {
  for (const theme of report.themes) {
    const key = `${viewport.name}-${theme}`;
    const result = {
      viewport: { name: viewport.name, width: viewport.width, height: viewport.height },
      theme,
      screenshots: [],
      flows: {},
      errors: [],
    };
    const recordErrors = (flow, errors) => {
      result.errors.push(...errors.map((error) => `${flow}: ${error}`));
    };

    // ---- A. Canvas overview, drag ownership, clamp on all four edges ----
    {
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      await page.goto(`${BASE}?mode=canvas&theme=${theme}`, { waitUntil: "networkidle" });
      await waitReady(page);
      await page.screenshot({ path: path.join(SHOTS, `a-canvas-${key}.png`) });
      result.screenshots.push(`a-canvas-${key}.png`);
      const initial = await page.evaluate(() => ({
        cardPresents: document.querySelectorAll('[data-testid^="canvas-card-present-"]').length,
        layerPresents: document.querySelectorAll('[data-testid^="canvas-present-"]').length,
        status: document.querySelector('[data-testid="canvas-focus-status"]')?.textContent?.trim() ?? "",
        overflow: { scrollWidth: document.documentElement.scrollWidth, scrollHeight: document.documentElement.scrollHeight, innerWidth, innerHeight },
      }));
      check(`${key}: all 56 entries have a 展示 control in the canonical canvas`, initial.cardPresents === 47 && initial.layerPresents === 9, JSON.stringify(initial));
      check(`${key}: canvas document does not scroll/overflow`, initial.overflow.scrollWidth === viewport.width && initial.overflow.scrollHeight === viewport.height, JSON.stringify(initial.overflow));

      const dragProof = {};
      const beforeCard = await readCamera(page);
      const cardPoint = await findDragPoint(page, 48, 0, "card");
      if (cardPoint) {
        await drag(page, cardPoint, 48, 0);
        const after = await readCamera(page);
        dragProof.card = { point: cardPoint, before: { panX: beforeCard.panX, panY: beforeCard.panY }, after: { panX: after.panX, panY: after.panY }, moved: Math.abs(after.panX - beforeCard.panX) > 0.5 };
      } else dragProof.card = { found: false, moved: false };
      const beforeBg = await readCamera(page);
      const bgPoint = await findDragPoint(page, 32, 32, "background");
      if (bgPoint) {
        await drag(page, bgPoint, 32, 32);
        const after = await readCamera(page);
        dragProof.background = { point: bgPoint, before: { panX: beforeBg.panX, panY: beforeBg.panY }, after: { panX: after.panX, panY: after.panY }, moved: Math.abs(after.panX - beforeBg.panX) > 0.5 && Math.abs(after.panY - beforeBg.panY) > 0.5 };
      } else dragProof.background = { found: false, moved: false };
      const controlPoint = await page.evaluate(() => {
        const el = document.querySelector('[data-testid="canvas-card-present-Button"]');
        if (!el) return null;
        const r = el.getBoundingClientRect();
        if (r.width < 4 || r.height < 4 || r.left < 0 || r.top < 0 || r.right > innerWidth || r.bottom > innerHeight) return null;
        return { x: Math.round(r.x + r.width / 2), y: Math.round(r.y + r.height / 2), testID: el.getAttribute("data-testid") };
      });
      const beforeControl = await readCamera(page);
      if (controlPoint) {
        await drag(page, controlPoint, 28, 0);
        const after = await readCamera(page);
        dragProof.control = { point: controlPoint, before: { panX: beforeControl.panX, panY: beforeControl.panY }, after: { panX: after.panX, panY: after.panY }, moved: Math.abs(after.panX - beforeControl.panX) > 0.5 };
      } else dragProof.control = { found: false, moved: false };
      check(`${key}: drag from card content pans the camera`, dragProof.card?.moved === true, JSON.stringify(dragProof.card));
      check(`${key}: drag from background surface pans the camera`, dragProof.background?.moved === true, JSON.stringify(dragProof.background));
      check(`${key}: drag on an interactive control does not pan`, controlPoint !== null && dragProof.control?.moved === false, JSON.stringify(dragProof.control));
      result.flows.canvas = { initial, drag: dragProof };

      const dragUntil = async (axis, sign) => {
        let still = 0;
        for (let iteration = 0; iteration < 24; iteration++) {
          const view = await readCamera(page);
          const dx = axis === "x" ? sign * Math.min(320, Math.floor(view.viewport.width * 0.32)) : 0;
          const dy = axis === "y" ? sign * Math.min(480, Math.floor(view.viewport.height * 0.58)) : 0;
          const point = await findDragPoint(page, dx, dy, "any");
          if (!point) break;
          const before = await readCamera(page);
          await drag(page, point, dx, dy);
          const after = await readCamera(page);
          if (Math.abs((axis === "x" ? after.panX - before.panX : after.panY - before.panY)) < 0.5) {
            still += 1;
            if (still >= 2) break;
          } else still = 0;
        }
      };
      const edges = [];
      for (const [axis, sign, name] of [["x", 1, "panX-max"], ["x", -1, "panX-min"], ["y", 1, "panY-max"], ["y", -1, "panY-min"]]) {
        await dragUntil(axis, sign);
        const cam = await readCamera(page);
        const overlap = axis === "x" ? cam.overlapX : cam.overlapY;
        const expected = axis === "x" ? cam.expectedOverlapX : cam.expectedOverlapY;
        const delta = Math.abs(overlap - expected);
        const passed = delta <= 1.5 && overlap > 0;
        edges.push({ name, scale: cam.scale, overlap: Number(overlap.toFixed(2)), expected: Number(expected.toFixed(2)), delta: Number(delta.toFixed(2)), panX: Number(cam.panX.toFixed(2)), panY: Number(cam.panY.toFixed(2)), passed });
        check(`${key}: clamp ${name} keeps min(25% scaled, 50% viewport) visible`, passed, JSON.stringify(edges.at(-1)));
      }
      await page.waitForTimeout(150);
      await page.screenshot({ path: path.join(SHOTS, `c-clamp-${key}.png`) });
      result.screenshots.push(`c-clamp-${key}.png`);
      result.flows.clamp = { edges, formula: "min(scaledWorld * 0.25, viewport * 0.5)" };
      recordErrors("canvas/clamp", errors);
      check(`${key}: canvas/drag/clamp flow has 0 console/page/HTTP errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }

    // ---- B. Playground Modal: geometry, theme sync, close paths, focus restore ----
    {
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      await page.goto(`${BASE}?mode=canvas&theme=${theme}&entry=Button`, { waitUntil: "networkidle" });
      await waitReady(page);
      await page.waitForSelector('[data-testid="canvas-card-present-Button"]', { state: "visible", timeout: 5000 }).catch(() => {});
      const urlBefore = page.url();
      await clickPresent(page, "Button");
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "visible", timeout: 8000 });
      await page.waitForTimeout(300);
      await page.screenshot({ path: path.join(SHOTS, `b-modal-${key}.png`) });
      result.screenshots.push(`b-modal-${key}.png`);
      const modal = await page.evaluate(() => {
        const rect = (selector) => {
          const el = document.querySelector(selector);
          if (!el) return null;
          const r = el.getBoundingClientRect();
          return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height) };
        };
        const layer = document.querySelector("#presentation-layer");
        const panel = document.querySelector("#presentation");
        return {
          open: Boolean(layer?.open),
          url: location.pathname + location.search,
          panel: rect("#presentation"),
          layer: layer ? { width: Math.round(layer.getBoundingClientRect().width), height: Math.round(layer.getBoundingClientRect().height) } : null,
          title: document.querySelector('[data-testid="presentation-title"]')?.textContent?.trim() ?? "",
          closeText: document.querySelector('[data-testid="presentation-close"]')?.textContent?.trim() ?? "",
          closeLabel: document.querySelector('[data-testid="presentation-close"]')?.getAttribute("aria-label") ?? "",
          hasThemeToggle: Boolean(document.querySelector('[data-testid="presentation-theme-toggle"]')),
          themeLabel: document.querySelector('[data-testid="presentation-theme-toggle"]')?.textContent?.trim() ?? "",
          variantSelectors: document.querySelectorAll('[data-testid^="presentation-variant-select-"]').length,
          stateSelectors: document.querySelectorAll('[data-testid^="presentation-state-select-"]').length,
          hasOldCopy: /隔离展示|返回画布/.test(document.body.innerText),
          panelStyle: panel ? { background: getComputedStyle(panel).backgroundColor, borderColor: getComputedStyle(panel).borderColor } : null,
        };
      });
      const expectedW = Math.min(1200, viewport.width - (viewport.width <= 640 ? 16 : 48));
      const expectedH = Math.min(860, viewport.height - (viewport.width <= 640 ? 16 : 48));
      check(`${key}: Button 展示 opens the centered Modal layer`, modal.open && modal.title === "Button", JSON.stringify(modal));
      check(`${key}: Modal panel fits viewport with expected inset`, Boolean(modal.panel) && Math.abs(modal.panel.width - expectedW) <= 4 && Math.abs(modal.panel.height - expectedH) <= 4, JSON.stringify({ panel: modal.panel, expectedW, expectedH }));
      check(`${key}: Modal uses unified close + ThemeToggle, no old copy`, modal.closeText === "关闭" && modal.hasThemeToggle && !modal.hasOldCopy, JSON.stringify({ closeText: modal.closeText, closeLabel: modal.closeLabel, hasThemeToggle: modal.hasThemeToggle, hasOldCopy: modal.hasOldCopy }));
      check(`${key}: Modal shows variant/state controls (Button has both)`, modal.variantSelectors > 1 && modal.stateSelectors > 1, JSON.stringify({ variantSelectors: modal.variantSelectors, stateSelectors: modal.stateSelectors }));
      check(`${key}: Modal open does not change URL`, modal.url === urlBefore.replace(BASE, "/") || modal.url === `/?mode=canvas&theme=${theme}&entry=Button`, modal.url);

      const startLabel = modal.themeLabel;
      const startTheme = await page.evaluate(() => document.documentElement.dataset.theme);
      await page.locator('[data-testid="presentation-theme-toggle"]').click();
      await page.waitForFunction((prev) => document.querySelector('[data-testid="presentation-theme-toggle"]')?.textContent?.trim() !== prev, startLabel, { timeout: 5000 });
      await page.waitForTimeout(200);
      const toggled = await page.evaluate(() => ({
        documentTheme: document.documentElement.dataset.theme,
        modalLabel: document.querySelector('[data-testid="presentation-theme-toggle"]')?.textContent?.trim() ?? "",
        chromeLabel: document.querySelector('[data-testid="canvas-theme-toggle"]')?.textContent?.trim() ?? "",
      }));
      check(`${key}: Modal ThemeToggle broadcasts to document and Chrome`, toggled.documentTheme !== startTheme && toggled.modalLabel !== startLabel && toggled.chromeLabel === toggled.modalLabel, JSON.stringify({ startTheme, startLabel, toggled }));
      await page.locator('[data-testid="presentation-theme-toggle"]').click();
      await page.waitForFunction((prev) => document.querySelector('[data-testid="presentation-theme-toggle"]')?.textContent?.trim() === prev, startLabel, { timeout: 5000 });
      await page.waitForTimeout(150);

      const focusAfterClose = async () => page.evaluate(() => document.activeElement?.getAttribute("data-testid") ?? document.activeElement?.tagName ?? "");
      const isPresentTrigger = (id) => id === "canvas-card-present-Button" || id === "canvas-present";
      await page.locator('[data-testid="presentation-close"]').click();
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "hidden", timeout: 5000 });
      await page.waitForTimeout(180);
      const closedByButton = await page.evaluate(() => Boolean(document.querySelector("#presentation-layer")?.open));
      const focusButton = await focusAfterClose();
      check(`${key}: 关闭 closes Modal and restores focus to a present trigger`, !closedByButton && isPresentTrigger(focusButton), JSON.stringify({ open: closedByButton, active: focusButton }));

      await clickPresent(page, "Button");
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "visible", timeout: 5000 });
      await page.waitForTimeout(200);
      await page.keyboard.press("Escape");
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "hidden", timeout: 5000 });
      await page.waitForTimeout(180);
      const closedByEscape = await page.evaluate(() => Boolean(document.querySelector("#presentation-layer")?.open));
      const focusEscape = await focusAfterClose();
      check(`${key}: Esc closes Modal and restores focus`, !closedByEscape && isPresentTrigger(focusEscape), JSON.stringify({ open: closedByEscape, active: focusEscape }));

      await clickPresent(page, "Button");
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "visible", timeout: 5000 });
      await page.waitForTimeout(200);
      await page.mouse.click(4, 4);
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "hidden", timeout: 5000 });
      await page.waitForTimeout(180);
      const closedByBackdrop = await page.evaluate(() => Boolean(document.querySelector("#presentation-layer")?.open));
      const focusBackdrop = await focusAfterClose();
      check(`${key}: backdrop click closes Modal and restores focus`, !closedByBackdrop && isPresentTrigger(focusBackdrop), JSON.stringify({ open: closedByBackdrop, active: focusBackdrop }));
      result.flows.modal = { modal, themeBroadcast: { startTheme, startLabel, toggled }, closes: { button: { open: closedByButton, focus: focusButton }, escape: { open: closedByEscape, focus: focusEscape }, backdrop: { open: closedByBackdrop, focus: focusBackdrop } } };
      recordErrors("modal/button", errors);
      check(`${key}: Button Modal flow has 0 console/page/HTTP errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }

    // ---- B2. Single-variant entry hides variant controls; single-state hides state controls ----
    {
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      await page.goto(`${BASE}?mode=canvas&theme=${theme}&entry=TooltipText`, { waitUntil: "networkidle" });
      await waitReady(page);
      await clickPresent(page, "TooltipText");
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "visible", timeout: 8000 });
      await page.waitForTimeout(250);
      const controls = await page.evaluate(() => ({
        title: document.querySelector('[data-testid="presentation-title"]')?.textContent?.trim() ?? "",
        variantSelectors: document.querySelectorAll('[data-testid^="presentation-variant-select-"]').length,
        variantCards: document.querySelectorAll('[data-testid^="presentation-variant-card-"]').length,
        stateSelectors: document.querySelectorAll('[data-testid^="presentation-state-select-"]').length,
      }));
      check(`${key}: single-variant TooltipText hides variant selectors/cards`, controls.title === "TooltipText" && controls.variantSelectors === 0 && controls.variantCards === 0, JSON.stringify(controls));
      result.flows.singleVariant = controls;
      await page.locator('[data-testid="presentation-close"]').click();
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "hidden", timeout: 5000 });
      recordErrors("modal/single-variant", errors);
      check(`${key}: single-variant Modal flow has 0 errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }

    // ---- C. ContainerProof: 720 -> 320 live, card + Modal child rects ----
    {
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      const measureContainer = async (rootSelector, expectedContainer, expectedChild) => page.evaluate(({ rootSelector, expectedContainer, expectedChild }) => {
        const root = document.querySelector(rootSelector);
        if (!root) return null;
        const leaf = (text) => [...root.querySelectorAll("*")].find((el) => el.children.length === 0 && el.textContent?.trim() === text);
        const ancestorBox = (el, expectedWidth, strategy) => {
          const boxes = [];
          for (let node = el, i = 0; node && i < 10; node = node.parentElement, i++) {
            const r = node.getBoundingClientRect();
            if (Math.abs(r.width - expectedWidth) <= 1.5 && r.height >= 40) boxes.push({ x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height) });
          }
          if (!boxes.length) return null;
          return strategy === "nearest" ? boxes[0] : boxes.sort((a, b) => b.width * b.height - a.width * a.height)[0];
        };
        const primaryLeaf = leaf("Primary");
        const contextLeaf = leaf("Context");
        const primary = primaryLeaf ? ancestorBox(primaryLeaf, expectedChild, "nearest") : null;
        const context = contextLeaf ? ancestorBox(contextLeaf, expectedChild, "nearest") : null;
        const container = primaryLeaf ? ancestorBox(primaryLeaf, expectedContainer, "largest") : null;
        const texts = [...root.querySelectorAll("*")].filter((el) => el.children.length === 0).map((el) => el.textContent?.trim()).filter(Boolean);
        return {
          container: container ? { width: container.width, height: container.height } : null,
          primary,
          context,
          sameRow: Boolean(primary && context && Math.abs(primary.y - context.y) <= 2),
          label: texts.find((text) => /^\d+px 容器 · \d 列$/.test(text)) ?? null,
        };
      }, { rootSelector, expectedContainer, expectedChild });

      await page.goto(`${BASE}?mode=canvas&theme=${theme}&entry=ContainerProof`, { waitUntil: "networkidle" });
      await waitReady(page);
      const card720 = await measureContainer('[data-testid="canvas-card-ContainerProof"]', 720, 356);
      await page.screenshot({ path: path.join(SHOTS, `e-containerproof-720-${key}.png`) });
      result.screenshots.push(`e-containerproof-720-${key}.png`);
      check(`${key}: ContainerProof card 720 renders 2 columns (356px children, same row)`, card720?.label === "720px 容器 · 2 列" && card720?.container?.width === 720 && card720?.primary?.width === 356 && card720?.context?.width === 356 && card720?.sameRow === true, JSON.stringify(card720));
      await page.locator('[data-testid="canvas-variant-320"]').click();
      await page.waitForTimeout(250);
      const card320 = await measureContainer('[data-testid="canvas-card-ContainerProof"]', 320, 320);
      await page.screenshot({ path: path.join(SHOTS, `f-containerproof-320-${key}.png`) });
      result.screenshots.push(`f-containerproof-320-${key}.png`);
      check(`${key}: ContainerProof card 320 renders 1 column (320px children, stacked)`, card320?.label === "320px 容器 · 1 列" && card320?.container?.width === 320 && card320?.primary?.width === 320 && card320?.context?.width === 320 && card320?.sameRow === false, JSON.stringify(card320));
      // Live variant update back to 720 and then open Modal (Modal opens at variant 720 default).
      await page.locator('[data-testid="canvas-variant-720"]').click();
      await page.waitForTimeout(200);
      await clickPresent(page, "ContainerProof");
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "visible", timeout: 8000 });
      await page.waitForTimeout(300);
      await page.screenshot({ path: path.join(SHOTS, `g-containerproof-modal-720-${key}.png`) });
      result.screenshots.push(`g-containerproof-modal-720-${key}.png`);
      const modal720 = await measureContainer('[data-testid="presentation-hero-stage"]', 720, 356);
      const modalStateSelectors = await page.locator('[data-testid^="presentation-state-select-"]').count();
      const modalVariantSelectors = await page.locator('[data-testid^="presentation-variant-select-"]').count();
      check(`${key}: ContainerProof Modal 720 child rects 356px same row; single state hides state selectors`, modal720?.container?.width === 720 && modal720?.primary?.width === 356 && modal720?.context?.width === 356 && modal720?.sameRow === true && modalStateSelectors === 0 && modalVariantSelectors > 1, JSON.stringify({ modal720, modalStateSelectors, modalVariantSelectors }));
      await page.locator('[data-testid="presentation-variant-select-320"]').click();
      await page.waitForTimeout(250);
      const modal320 = await measureContainer('[data-testid="presentation-hero-stage"]', 320, 320);
      check(`${key}: ContainerProof Modal 320 child rects 320px stacked`, modal320?.container?.width === 320 && modal320?.primary?.width === 320 && modal320?.context?.width === 320 && modal320?.sameRow === false, JSON.stringify(modal320));
      result.flows.containerProof = { card: { 720: card720, 320: card320 }, modal: { 720: modal720, 320: modal320, stateSelectors: modalStateSelectors, variantSelectors: modalVariantSelectors } };
      await page.locator('[data-testid="presentation-close"]').click();
      await page.waitForSelector('[data-testid="presentation-content"]', { state: "hidden", timeout: 5000 });
      recordErrors("containerproof", errors);
      check(`${key}: ContainerProof card/Modal flow has 0 errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }

    // ---- D. InputGroup: two provider-owned compositions, live outcomes, empty state ----
    {
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      await page.goto(`${BASE}?mode=canvas&theme=${theme}&entry=InputGroup`, { waitUntil: "networkidle" });
      await waitReady(page);
      const card = page.locator('[data-testid="canvas-card-InputGroup"]');
      const initial = await card.evaluate((root) => {
        const box = (selector) => { const el = root.querySelector(selector); if (!el) return null; const r = el.getBoundingClientRect(); return { width: Math.round(r.width), height: Math.round(r.height) }; };
        return {
          groups: root.querySelectorAll('[role="group"]').length,
          inputs: root.querySelectorAll("input").length,
          textareas: root.querySelectorAll("textarea").length,
          buttons: root.querySelectorAll("button, [role=button]").length,
          input: box('[data-testid="canvas-inputgroup-input"]'),
          textarea: box('[data-testid="canvas-inputgroup-textarea"]'),
          text: root.innerText,
        };
      });
      check(`${key}: InputGroup card has two provider-owned role=group compositions`, initial.groups === 2 && initial.inputs >= 1 && initial.textareas === 1 && initial.buttons >= 1, JSON.stringify(initial));
      const beforeVariant = initial.input?.height ?? 0;
      await page.locator('[data-testid="canvas-variant-field"]').click();
      await page.waitForTimeout(200);
      const fieldBox = await card.locator('[data-testid="canvas-inputgroup-input"]').boundingBox();
      const fieldHeight = fieldBox ? Math.round(fieldBox.height) : 0;
      check(`${key}: InputGroup variant changes live (field input height differs)`, fieldHeight > 0 && fieldHeight !== beforeVariant, JSON.stringify({ beforeVariant, fieldHeight }));
      await card.locator('[data-testid="canvas-inputgroup-button"]').click();
      await page.waitForTimeout(200);
      const afterCheck = await card.innerText();
      check(`${key}: InputGroup 检查 button has a real outcome`, afterCheck.includes("已检查"), JSON.stringify(afterCheck.slice(0, 160)));
      await card.locator("textarea").fill("abc");
      await page.waitForTimeout(200);
      const afterType = await card.innerText();
      check(`${key}: InputGroup textarea typing updates the live counter`, afterType.includes("3 / 200"), JSON.stringify(afterType.slice(0, 220)));
      await card.locator("input").first().fill("api.example.test");
      await page.waitForTimeout(120);
      await page.screenshot({ path: path.join(SHOTS, `d-inputgroup-${key}.png`) });
      result.screenshots.push(`d-inputgroup-${key}.png`);
      await page.locator('[data-testid="canvas-state-empty"]').click();
      await page.waitForTimeout(250);
      const empty = await card.evaluate((root) => {
        const label = [...root.querySelectorAll("*")].find((el) => el.children.length === 0 && el.textContent?.trim() === "未配置接口地址");
        let scope = label;
        while (scope && scope.parentElement && scope.parentElement !== root) scope = scope.parentElement;
        const rendered = scope && scope.parentElement === root ? scope : root;
        return {
          inputs: rendered.querySelectorAll("input").length,
          textareas: rendered.querySelectorAll("textarea").length,
          // NSH gives the inert InputGroupAddon pane a generic role=button with
          // no testID; count only real buttons/controls (native button or a
          // testID'd NSH Button).
          buttons: rendered.querySelectorAll("button, [role=button][data-testid]").length,
          text: rendered.innerText,
        };
      });
      check(`${key}: InputGroup empty state has 0 inputs/textareas/buttons`, empty.inputs === 0 && empty.textareas === 0 && empty.buttons === 0 && empty.text.includes("未配置接口地址"), JSON.stringify(empty));
      await page.locator('[data-testid="canvas-state-default"]').click();
      await page.waitForTimeout(200);
      const restored = await card.locator("input").count();
      check(`${key}: InputGroup default state restores live controls`, restored >= 1, JSON.stringify({ inputCount: restored }));
      result.flows.inputGroup = { initial, fieldHeight, afterCheck: afterCheck.slice(0, 200), afterType: afterType.slice(0, 200), empty };
      recordErrors("inputgroup", errors);
      check(`${key}: InputGroup flow has 0 errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }

    // ---- E. Apple Theme fifth player ----
    {
      const cardIds = [
        "apple-card-toggle", "apple-card-number-input", "apple-card-toolbar", "apple-card-hover-card",
        "apple-card-carousel", "apple-card-calendar", "apple-card-otp-password", "apple-card-rating",
        "apple-card-tree", "apple-card-file-input", "apple-card-code-block", "apple-card-stat-status",
        "apple-card-link-item", "apple-card-listbox", "apple-card-message-bubble", "apple-card-attachment",
      ];
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      await page.goto(`${BASE}?mode=apple&theme=${theme}`, { waitUntil: "networkidle" });
      await page.waitForSelector('[data-testid="apple-catalog-root"]', { state: "visible", timeout: 15000 });
      await page.waitForTimeout(600);
      await page.screenshot({ path: path.join(SHOTS, `apple-${key}-top.png`) });
      result.screenshots.push(`apple-${key}-top.png`);
      const metrics = await page.evaluate((expected) => {
        const rect = (el) => {
          if (!el) return null;
          const r = el.getBoundingClientRect();
          return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
        };
        return {
          url: pageUrl(), theme: document.documentElement.dataset.theme, view: document.documentElement.dataset.view,
          errorText: document.querySelector("#error")?.textContent ?? "",
          root: rect(document.querySelector('[data-testid="apple-catalog-root"]')),
          cardIds: [...document.querySelectorAll('[data-testid^="apple-card-"]')].map((el) => el.getAttribute("data-testid")).sort(),
          cardRects: [...document.querySelectorAll('[data-testid^="apple-card-"]')].map((el) => {
            const r = el.getBoundingClientRect();
            return { id: el.getAttribute("data-testid"), width: Math.round(r.width), height: Math.round(r.height) };
          }),
          intro: document.querySelector('[data-testid="apple-intro"]')?.textContent?.trim() ?? "",
          sliderNote: document.querySelector('[data-testid="apple-slider-uncovered"]')?.textContent?.trim() ?? "",
          themeLabel: document.querySelector('[data-testid="apple-theme-toggle"]')?.textContent?.trim() ?? "",
          rootBackground: getComputedStyle(document.querySelector('[data-testid="apple-catalog-root"]')).backgroundColor,
          overflow: { scrollWidth: document.documentElement.scrollWidth, scrollHeight: document.documentElement.scrollHeight, innerWidth, innerHeight },
        };
        function pageUrl() { return location.href; }
      }, cardIds);
      check(`${key}: Apple player renders exactly 16 real shadcn-nsh cards`, JSON.stringify(metrics.cardIds) === JSON.stringify([...cardIds].sort()), metrics.cardIds.join(","));
      check(`${key}: Apple player has no error and all cards have geometry`, metrics.errorText === "" && metrics.cardRects.every((card) => card.width > 0 && card.height > 0), JSON.stringify(metrics.cardRects));
      check(`${key}: Apple player fits viewport without document overflow`, metrics.overflow.scrollWidth === viewport.width && metrics.overflow.scrollHeight === viewport.height, JSON.stringify(metrics.overflow));
      check(`${key}: Apple player displays the Slider UNCOVERED note`, metrics.sliderNote.includes("Slider") && metrics.sliderNote.includes("TS2740"), metrics.sliderNote);
      const reachable = {};
      for (const id of cardIds) {
        const loc = page.locator(`[data-testid="${id}"]`);
        await loc.scrollIntoViewIfNeeded();
        await page.waitForTimeout(35);
        reachable[id] = await loc.evaluate((el) => {
          const r = el.getBoundingClientRect();
          return r.width > 0 && r.height > 0 && r.right > 0 && r.left < innerWidth && r.bottom > 0 && r.top < innerHeight;
        });
        if (id === "apple-card-code-block") { await page.waitForTimeout(100); await page.screenshot({ path: path.join(SHOTS, `apple-${key}-mid.png`) }); result.screenshots.push(`apple-${key}-mid.png`); }
        if (id === "apple-card-attachment") { await page.waitForTimeout(100); await page.screenshot({ path: path.join(SHOTS, `apple-${key}-bottom.png`) }); result.screenshots.push(`apple-${key}-bottom.png`); }
      }
      check(`${key}: every Apple card is reachable through the internal scroll`, Object.values(reachable).every(Boolean), JSON.stringify(reachable));
      const startLabel = await page.locator('[data-testid="apple-theme-toggle"]').innerText();
      const startTheme = await page.evaluate(() => document.documentElement.dataset.theme);
      await page.locator('[data-testid="apple-theme-toggle"]').click();
      await page.waitForFunction((prev) => document.querySelector('[data-testid="apple-theme-toggle"]')?.textContent?.trim() !== prev, startLabel.trim(), { timeout: 5000 });
      await page.waitForTimeout(180);
      const toggled = await page.evaluate(() => ({
        label: document.querySelector('[data-testid="apple-theme-toggle"]')?.textContent?.trim() ?? "",
        theme: document.documentElement.dataset.theme,
        backgroundColor: getComputedStyle(document.querySelector('[data-testid="apple-catalog-root"]')).backgroundColor,
      }));
      check(`${key}: Apple Theme toggle switches scheme`, toggled.theme !== startTheme && toggled.label !== startLabel.trim(), JSON.stringify({ startTheme, startLabel: startLabel.trim(), toggled }));
      await page.locator('[data-testid="apple-theme-toggle"]').click();
      await page.waitForFunction((prev) => document.querySelector('[data-testid="apple-theme-toggle"]')?.textContent?.trim() === prev, startLabel.trim(), { timeout: 5000 });
      await page.waitForTimeout(120);
      await page.locator('[data-testid="apple-return"]').click();
      await page.waitForURL(/mode=canvas/, { timeout: 10000 });
      await waitReady(page);
      const returned = await page.evaluate(() => ({ url: location.href, view: document.documentElement.dataset.view, theme: document.documentElement.dataset.theme }));
      check(`${key}: Apple 返回画布 lands on canvas preserving theme`, returned.view === "canvas" && returned.theme === startTheme, JSON.stringify(returned));
      result.flows.apple = { metrics, reachable, themeToggle: { startTheme, startLabel: startLabel.trim(), toggled }, returned };
      recordErrors("apple", errors);
      check(`${key}: Apple player has 0 console/page/HTTP errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }

    // ---- F. Shell baseline alignment ----
    {
      const { context, page, errors } = await newPage(viewport.width, viewport.height);
      await page.goto(`${BASE}?mode=shell&theme=${theme}&layout=auto`, { waitUntil: "networkidle" });
      await page.waitForSelector('[data-testid="shell-preview"]', { state: "visible", timeout: 15000 });
      await page.waitForTimeout(700);
      await page.screenshot({ path: path.join(SHOTS, `shell-${key}.png`) });
      result.screenshots.push(`shell-${key}.png`);
      const metrics = await page.evaluate(() => {
        const rect = (selector) => {
          const el = document.querySelector(selector);
          if (!el) return null;
          const r = el.getBoundingClientRect();
          return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
        };
        const style = (selector) => {
          const el = document.querySelector(selector);
          if (!el) return null;
          const s = getComputedStyle(el);
          return { backgroundColor: s.backgroundColor, backgroundImage: s.backgroundImage, color: s.color, fontSize: s.fontSize, height: s.height, width: s.width };
        };
        return {
          url: location.href,
          theme: document.documentElement.dataset.theme,
          view: document.documentElement.dataset.view,
          errorText: document.querySelector("#error")?.textContent ?? "",
          system: rect('[data-testid="shell-system-layer"]'),
          sidebar: rect('[data-testid="shell-sidebar-layer"]'),
          context: rect('[data-testid="shell-context-layer"]'),
          mobileNav: rect('[data-testid="shell-mobile-nav"]'),
          action: rect('[data-testid="shell-action-layer"]'),
          primaryTitle: document.querySelector('[data-testid="shell-primary-title"]')?.textContent?.trim() ?? "",
          breadcrumb: document.querySelector('[data-testid="shell-breadcrumb"]')?.textContent?.trim() ?? "",
          topbarStyle: style('[data-testid="shell-system-layer"]'),
          sidebarStyle: style('[data-testid="shell-sidebar-layer"]'),
          mobileNavStyle: style('[data-testid="shell-mobile-nav"]'),
          navKicker: document.querySelector('[data-testid="shell-nav-kicker"]')?.textContent?.trim() ?? "",
          tabs: [...document.querySelectorAll('[data-testid^="shell-mobile-tab-"]')].map((el) => el.textContent?.trim() ?? ""),
          overflow: { scrollWidth: document.documentElement.scrollWidth, scrollHeight: document.documentElement.scrollHeight, innerWidth, innerHeight, scrollX: window.scrollX, scrollY: window.scrollY },
        };
      });
      check(`${key}: Shell system bar is 52px at top`, metrics.system?.height === 52 && metrics.system?.y === 0, JSON.stringify(metrics.system));
      check(`${key}: Shell has no document overflow/scroll`, metrics.overflow.scrollWidth === viewport.width && metrics.overflow.scrollHeight === viewport.height && metrics.overflow.scrollX === 0 && metrics.overflow.scrollY === 0, JSON.stringify(metrics.overflow));
      const gradientExpected = theme === "dark" ? ["rgb(32, 38, 31)", "rgb(22, 27, 23)"] : ["rgb(245, 249, 242)", "rgb(234, 242, 231)"];
      const gradientOk = (surface) => Boolean(surface && gradientExpected.every((color) => surface.backgroundImage.includes(color)));
      if (viewport.width === 1280) {
        check(`${key}: desktop Shell has 208px sidebar, 280px parallel context, no mobile nav`, metrics.sidebar?.width === 208 && metrics.context?.width === 280 && metrics.mobileNav === null, JSON.stringify({ sidebar: metrics.sidebar, context: metrics.context, mobileNav: metrics.mobileNav }));
        check(`${key}: desktop Shell surfaces use web gradient material`, gradientOk(metrics.topbarStyle) && gradientOk(metrics.sidebarStyle), JSON.stringify({ topbar: metrics.topbarStyle?.backgroundImage, sidebar: metrics.sidebarStyle?.backgroundImage }));
      } else {
        check(`${key}: mobile Shell has 4-tab 65px bottom nav and hides sidebar/context initially`, metrics.mobileNav?.height === 65 && metrics.mobileNav?.bottom === 844 && metrics.tabs.length === 4 && metrics.sidebar === null && metrics.context === null, JSON.stringify({ mobileNav: metrics.mobileNav, tabs: metrics.tabs, sidebar: metrics.sidebar, context: metrics.context }));
        check(`${key}: mobile Shell surfaces use web gradient material`, gradientOk(metrics.topbarStyle) && gradientOk(metrics.mobileNavStyle), JSON.stringify({ topbar: metrics.topbarStyle?.backgroundImage, nav: metrics.mobileNavStyle?.backgroundImage }));
      }
      const interactions = {};
      const sessionsId = viewport.width === 1280 ? "shell-nav-sessions" : "shell-mobile-tab-sessions";
      const workbenchId = viewport.width === 1280 ? "shell-nav-workbench" : "shell-mobile-tab-workbench";
      await page.locator(`[data-testid="${sessionsId}"]`).click();
      await page.waitForFunction(() => document.querySelector('[data-testid="shell-primary-title"]')?.textContent?.trim() === "会话", { timeout: 5000 });
      await page.waitForTimeout(100);
      interactions.navSwitch = await page.evaluate(() => ({ title: document.querySelector('[data-testid="shell-primary-title"]')?.textContent?.trim() ?? "", breadcrumb: document.querySelector('[data-testid="shell-breadcrumb"]')?.textContent?.trim() ?? "" }));
      check(`${key}: Shell primary nav switches title/breadcrumb`, interactions.navSwitch.title === "会话" && interactions.navSwitch.breadcrumb === "会话", JSON.stringify(interactions.navSwitch));
      await page.locator(`[data-testid="${workbenchId}"]`).click();
      await page.waitForFunction(() => document.querySelector('[data-testid="shell-primary-title"]')?.textContent?.trim() === "工作台", { timeout: 5000 });
      await page.locator('[data-testid="shell-open-context"]').click();
      await page.waitForSelector('[data-testid="shell-context-layer"]', { state: "visible", timeout: 5000 });
      await page.waitForTimeout(150);
      if (viewport.width === 390) {
        interactions.mobileContext = await page.evaluate(() => { const r = document.querySelector('[data-testid="shell-context-layer"]')?.getBoundingClientRect(); return r ? { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), bottom: Math.round(r.bottom) } : null; });
        check(`${key}: mobile focused context overlays below 52px system bar`, interactions.mobileContext?.y === 52 && interactions.mobileContext?.width === 390 && interactions.mobileContext?.bottom === 844, JSON.stringify(interactions.mobileContext));
        await page.locator('[data-testid="shell-context-close"]').click();
        await page.waitForSelector('[data-testid="shell-context-layer"]', { state: "hidden", timeout: 5000 });
        await page.waitForTimeout(150);
        interactions.contextFocusReturn = await page.evaluate(() => document.activeElement?.getAttribute("data-testid") ?? "");
        check(`${key}: closing mobile context restores invoking focus`, interactions.contextFocusReturn === "shell-open-context", interactions.contextFocusReturn);
      } else {
        interactions.desktopContextFocus = await page.evaluate(() => document.activeElement?.getAttribute("data-testid") ?? "");
        check(`${key}: desktop context focus targets context layer`, interactions.desktopContextFocus === "shell-context-layer", interactions.desktopContextFocus);
      }
      await page.locator('[data-testid="shell-layers-toggle"]').click();
      await page.waitForSelector('[data-testid="shell-layer-model"]', { state: "visible", timeout: 5000 });
      await page.waitForTimeout(100);
      interactions.layers = await page.evaluate(() => [...document.querySelectorAll('[data-testid="shell-layer-model"] [data-testid^="shell-layer-"]')].map((el) => el.getAttribute("data-testid")));
      check(`${key}: Shell layer model lists all five layers`, ["shell-layer-system", "shell-layer-primary", "shell-layer-context", "shell-layer-action", "shell-layer-overlay"].every((id) => interactions.layers.includes(id)), JSON.stringify(interactions.layers));
      await page.locator('[data-testid="shell-layer-model-close"]').click();
      result.flows.shell = { metrics, interactions };
      recordErrors("shell", errors);
      check(`${key}: Shell flow has 0 console/page/HTTP errors`, errors.length === 0, JSON.stringify(errors));
      await context.close();
    }
    report.results[key] = result;
  }
}

// ---- Toolbar Apple entry (dark, both viewports) ----
for (const viewport of report.viewports) {
  const { context, page, errors } = await newPage(viewport.width, viewport.height);
  await page.goto(`${BASE}?mode=canvas&theme=dark`, { waitUntil: "networkidle" });
  await waitReady(page);
  const entry = await page.evaluate(() => {
    const button = document.querySelector('[data-testid="canvas-open-apple"]');
    const rect = button?.getBoundingClientRect();
    return {
      url: location.href,
      presentCount: document.querySelectorAll('[data-testid^="canvas-card-present-"]').length + document.querySelectorAll('[data-testid^="canvas-present-"]').length,
      button: rect ? { x: Math.round(rect.x), y: Math.round(rect.y), width: Math.round(rect.width), height: Math.round(rect.height), right: Math.round(rect.right), bottom: Math.round(rect.bottom) } : null,
      buttonText: button?.textContent?.trim() ?? "",
      withinViewport: Boolean(rect && rect.left >= 0 && rect.top >= 0 && rect.right <= innerWidth && rect.bottom <= innerHeight),
    };
  });
  check(`${viewport.name}: Chrome Apple button is visible and all 56 entries are present`, entry.withinViewport && entry.buttonText === "Apple" && entry.presentCount === 56, JSON.stringify(entry));
  await page.locator('[data-testid="canvas-open-apple"]').click();
  await page.waitForURL(/mode=apple/, { timeout: 10000 });
  await page.waitForSelector('[data-testid="apple-catalog-root"]', { state: "visible", timeout: 15000 });
  await page.waitForTimeout(250);
  const after = await page.evaluate(() => ({ url: location.href, view: document.documentElement.dataset.view, theme: document.documentElement.dataset.theme }));
  check(`${viewport.name}: Apple toolbar entry opens the Apple Theme player`, after.view === "apple" && after.url.includes("mode=apple") && after.url.includes("theme=dark"), JSON.stringify(after));
  report.toolbarEntry[viewport.name] = { before: entry, after, errors };
  check(`${viewport.name}: toolbar entry flow has 0 errors`, errors.length === 0, JSON.stringify(errors));
  await context.close();
}

await browser.close();
await new Promise((resolve) => server.close(resolve));
report.cleanup = { serverClosed: true };

const failed = report.checks.filter((entry) => !entry.pass);
const screenshotFiles = fs.readdirSync(SHOTS).sort();
report.summary = { checks: report.checks.length, passed: report.checks.length - failed.length, failed: failed.length, screenshots: screenshotFiles.length };
fs.writeFileSync(path.join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const html = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>ComponentsPreview evidence · ${esc(RUN_ID)}</title>
<style>
body{margin:0;background:#f6f7f9;color:#111827;font:14px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}.wrap{max-width:1180px;margin:0 auto;padding:28px 20px 64px}
header{background:#0f172a;color:#f8fafc;border-radius:16px;padding:24px 28px}h1{margin:0 0 8px;font-size:24px}header p{margin:4px 0;color:#cbd5e1}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px;margin:16px 0}.card{background:#fff;border:1px solid #e5e7eb;border-radius:12px;padding:14px 16px}
.card .n{font-size:26px;font-weight:700}.card .l{font-size:12px;color:#6b7280}
section{background:#fff;border:1px solid #e5e7eb;border-radius:12px;padding:18px 20px;margin:14px 0}h2{margin:0 0 10px;font-size:18px}
table{width:100%;border-collapse:collapse;font-size:12px}th,td{border-bottom:1px solid #e5e7eb;text-align:left;padding:5px 6px;vertical-align:top;word-break:break-word}
.pass{color:#047857;font-weight:600}.fail{color:#be123c;font-weight:600}code{background:#f3f4f6;border-radius:4px;padding:1px 4px;font-size:11px}
pre{background:#f8fafc;border:1px solid #e5e7eb;border-radius:8px;padding:10px;overflow:auto;font-size:11px;max-height:360px}
.shots{display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:10px}.shot{border:1px solid #e5e7eb;border-radius:8px;overflow:hidden;background:#e5e7eb}.shot img{width:100%;display:block}.shot figcaption{font:11px ui-monospace,monospace;padding:6px 8px;background:#fff;color:#6b7280}
</style></head><body><div class="wrap">
<header><h1>ComponentsPreview canonical evidence · ${esc(RUN_ID)}</h1>
<p>sourceCommit <code>${esc(report.sourceCommit)}</code> · dirty <code>${report.sourceDirty}</code> · nsh ${esc(report.nshVersion)} · package <code>${esc(report.package.hash)}</code></p>
<p>Generated by <code>scripts/preview-canvas-evidence.mjs</code> from packaged <code>${esc(report.dist)}</code> (index ${esc(report.package.indexSha256.slice(0, 16))}…, boot ${esc(report.package.bootSha256.slice(0, 16))}…) on an ephemeral loopback server; server closed after capture.</p></header>
<div class="grid"><div class="card"><div class="n">${report.summary.checks}</div><div class="l">checks</div></div><div class="card"><div class="n" style="color:#047857">${report.summary.passed}</div><div class="l">passed</div></div><div class="card"><div class="n" style="color:${failed.length ? "#be123c" : "#047857"}">${report.summary.failed}</div><div class="l">failed</div></div><div class="card"><div class="n">${report.summary.screenshots}</div><div class="l">screenshots</div></div></div>
<section><h2>Checks</h2><table><thead><tr><th>Result</th><th>Check</th><th>Detail</th></tr></thead><tbody>${report.checks.map((entry) => `<tr><td class="${entry.pass ? "pass" : "fail"}">${entry.pass ? "PASS" : "FAIL"}</td><td>${esc(entry.name)}</td><td><code>${esc(String(entry.detail).slice(0, 700))}</code></td></tr>`).join("")}</tbody></table></section>
<section><h2>Scenario measurements</h2><pre>${esc(JSON.stringify(report.results, null, 2))}</pre></section>
<section><h2>Toolbar entry</h2><pre>${esc(JSON.stringify(report.toolbarEntry, null, 2))}</pre></section>
<section><h2>Residual BLOCKED / UNCOVERED</h2><ul>${report.residual.map((entry) => `<li>${esc(entry)}</li>`).join("")}</ul></section>
<section><h2>Screenshots (${screenshotFiles.length})</h2><div class="shots">${screenshotFiles.map((file) => `<figure class="shot"><a href="screenshots/${esc(file)}"><img src="screenshots/${esc(file)}" alt="${esc(file)}" loading="lazy"></a><figcaption>${esc(file)}</figcaption></figure>`).join("")}</div></section>
</div></body></html>`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({ out: OUT, summary: report.summary, failed: failed.map((entry) => entry.name), screenshotFiles }, null, 2));
if (failed.length) process.exit(1);
