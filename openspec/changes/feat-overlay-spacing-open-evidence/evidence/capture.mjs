#!/usr/bin/env node
// Overlay-spacing open-state evidence for jixoai/keel#446 (Refs #446, Refs #433).
//
// The five overlay components change spacing that only exists while open. This
// script captures the real open state from freshly packaged artifacts:
//
//   baseline: ff101014 (origin/main at rebase)
//   after:    the branch head of task/kit-overlay-spacing-followup
//
// Inputs (build them first):
//   node scripts/preview-canvas-build.mjs /tmp/keel-overlay-before-dist   (in baseline)
//   node scripts/preview-canvas-build.mjs /tmp/keel-overlay-after-dist    (in branch)
//   (cd web && nsh package --target web -o /tmp/keel-overlay-prod-before) (in baseline)
//   (cd web && nsh package --target web -o /tmp/keel-overlay-prod-after)  (in branch)
//
// Run:
//   PLAYWRIGHT_CORE=<path-to-playwright-core> node \
//     openspec/changes/feat-overlay-spacing-open-evidence/evidence/capture.mjs \
//     --before-src /tmp/keel-overlay-before-src \
//     --before-dist /tmp/keel-overlay-before-dist \
//     --after-dist /tmp/keel-overlay-after-dist \
//     --before-prod /tmp/keel-overlay-prod-before/Keel \
//     --after-prod /tmp/keel-overlay-prod-after/Keel
//
// Outputs (script-generated; never hand-written):
//   evidence/<run-id>/report.json
//   evidence/<run-id>/report.html
//   evidence/<run-id>/screenshots/<phase>/<Component>-<viewport>-<theme>.png
//   evidence/<run-id>/production/<phase>/<route>-<viewport>-<theme>.png
//
// Every server listens on an ephemeral loopback port and is closed before the
// script exits; the Popover inner-gap harness is generated inside each source
// worktree, packaged to /tmp, and removed again.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const EVIDENCE_DIR = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(EVIDENCE_DIR, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(name);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const BEFORE_SRC = path.resolve(arg("--before-src", "/tmp/keel-overlay-before-src"));
const AFTER_SRC = path.resolve(arg("--after-src", ROOT));
const BEFORE_DIST = path.resolve(arg("--before-dist", "/tmp/keel-overlay-before-dist"));
const AFTER_DIST = path.resolve(arg("--after-dist", "/tmp/keel-overlay-after-dist"));
const BEFORE_PROD = path.resolve(arg("--before-prod", "/tmp/keel-overlay-prod-before/Keel"));
const AFTER_PROD = path.resolve(arg("--after-prod", "/tmp/keel-overlay-prod-after/Keel"));
const RUN_ID = arg("--run-id", "20261217-overlay-spacing");
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
for (const [label, dir] of [["before src", BEFORE_SRC], ["after src", AFTER_SRC], ["before dist", BEFORE_DIST], ["after dist", AFTER_DIST], ["before prod", BEFORE_PROD], ["after prod", AFTER_PROD]]) {
  if (!fs.existsSync(dir)) throw new Error(`${label} directory missing: ${dir}`);
}
for (const [label, dir] of [["before dist", BEFORE_DIST], ["after dist", AFTER_DIST], ["before prod", BEFORE_PROD], ["after prod", AFTER_PROD]]) {
  if (!fs.existsSync(path.join(dir, "index.html"))) throw new Error(`${label} missing index.html: ${dir}`);
}
const OUT = path.join(EVIDENCE_DIR, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
const PROD_SHOTS = path.join(OUT, "production");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });
fs.mkdirSync(PROD_SHOTS, { recursive: true });

const loadPlaywright = () => {
  const require = createRequire(import.meta.url);
  for (const candidate of [process.env.PLAYWRIGHT_CORE, "playwright-core"].filter(Boolean)) {
    try { return require(candidate); } catch { /* try the next resolver */ }
  }
  throw new Error("playwright-core not found; set PLAYWRIGHT_CORE to a playwright-core module path");
};
const { chromium } = loadPlaywright();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const NSH_BIN = process.env.NSH_BIN || "nsh";

// nsh Storage namespaces app keys. Seeding only `keel:appearance` leaves the
// real preference untouched, so both the plain and namespace keys are written.
const APPEARANCE_STORAGE_KEYS = ["keel:appearance", "nsh:com.fde2e.keel:keel:appearance"];
const seedAppearance = ({ value, keys }) => {
  try {
    for (const key of keys) localStorage.setItem(key, value);
  } catch { /* storage unavailable */ }
};
const serverCloseResults = [];
let serverCount = 0;
let brightnessPage = null;
const THEME_LIGHT_MIN_BRIGHTNESS = 200;
const THEME_DARK_MAX_BRIGHTNESS = 140;
const THEME_MIN_DELTA = 80;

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
const git = (cwd, cmdArgs) => execFileSync("git", ["-C", cwd, ...cmdArgs], { encoding: "utf8" }).trim();
const fileCount = (dir) => fs.readdirSync(dir, { recursive: true, withFileTypes: true }).filter((entry) => entry.isFile()).length;
const closeTo = (value, expected, tolerance = 0.75) => typeof value === "number" && Math.abs(value - expected) <= tolerance;

const report = {
  schemaVersion: 1,
  generatedAt: new Date().toISOString(),
  issue: "jixoai/keel#446 (split from #438; Refs #446, Refs #433)",
  baselineCommit: git(BEFORE_SRC, ["rev-parse", "HEAD"]),
  // Bind the last code commit, not the branch tip: docs/evidence commits are
  // necessarily children and would make the report self-referential.
  evidenceHeadCommit: git(AFTER_SRC, ["log", "-1", "--format=%H", "--", "web/src", "web/kit", "web/theme.json", "web/nsh.json"]),
  // Code cleanliness only: the evidence/docs tree is necessarily modified while
  // the report is being regenerated, so it is recorded separately and does not
  // count as a dirty source tree.
  evidenceHeadDirty: git(AFTER_SRC, ["status", "--porcelain", "--untracked-files=no", "--", "web/src", "web/kit", "web/theme.json", "web/nsh.json", "scripts"]).length > 0,
  changeTreeDirty: git(AFTER_SRC, ["status", "--porcelain", "--untracked-files=no", "--", "openspec/changes/feat-overlay-spacing-open-evidence"]).length > 0,
  note: "The report binds the last code commit (web/src, web/kit, theme); the docs-only evidence commits are its branch children and change no production code.",
  portals: {
    beforeSrc: BEFORE_SRC,
    afterSrc: AFTER_SRC,
    previewDist: { before: BEFORE_DIST, after: AFTER_DIST },
    production: { before: BEFORE_PROD, after: AFTER_PROD },
  },
  viewports: [{ name: "1280", width: 1280, height: 800 }, { name: "390", width: 390, height: 844 }],
  themes: ["dark", "light"],
  components: ["Dialog", "Popover", "ContextMenu", "DropdownMenu", "Tooltip"],
  captureScript: { path: path.relative(ROOT, fileURLToPath(import.meta.url)), sha256: shaFile(fileURLToPath(import.meta.url)) },
  files: [
    "web/src/ui/kit/components/dialog.tsx",
    "web/src/ui/kit/components/popover.tsx",
    "web/src/ui/kit/components/context-menu.tsx",
    "web/src/ui/kit/components/dropdown-menu.tsx",
    "web/src/ui/kit/components/tooltip.tsx",
  ],
  sourceHashes: {},
  packages: {},
  checks: [],
  shots: { before: [], after: [] },
  measurements: { before: {}, after: {} },
  production: { before: {}, after: {} },
  fileAudit: [],
  uncovered: [],
  residuals: [
    "ContextMenu open state is captured from the packaged production workspace (/?fixture=1, real secondary click on a session row) because the standalone preview's ContextMenu trigger is not drawn when a non-null menu is mounted; this is a real open state with real menu rows.",
    "The Popover inner content gap is measured in a generated two-child web harness (the canonical preview Popover scenario has one child); the harness uses the real packaged kit Popover and is removed after capture.",
    "`/kit` without fixture is a production fallback/auth-gate check only (the packaged app resolves away from KitGallery and shows the login gate); it does not verify the kit surface. The kit surface is covered by `/kit?fixture=1`.",
    "ContextMenu and production captures seed both `keel:appearance` and the nsh-namespaced `nsh:com.fde2e.keel:keel:appearance`; the storage-key set is compared before/after and every dark/light pair is brightness-asserted.",
    "The click-to-open performance path (feedback latency) is out of scope; this change only verifies spacing geometry.",
  ],
  productionNote: "`/kit?fixture=1` verifies the KitGallery surface; `/kit` without fixture is only a fallback/login-gate check and is not claimed as kit-surface verification.",
};
for (const file of report.files) {
  for (const [label, src] of [["before", BEFORE_SRC], ["after", AFTER_SRC]]) {
    if (!fs.existsSync(path.join(src, file))) throw new Error(`${label} source missing ${file}`);
  }
}

const check = (name, pass, detail, file) => {
  report.checks.push({ name, pass: Boolean(pass), detail, ...(file ? { file } : {}) });
  if (!pass) console.error("FAIL", name, typeof detail === "string" ? detail : JSON.stringify(detail));
};
const esc = (value) => String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[ch]));

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "application/javascript",
  ".css": "text/css",
  ".wasm": "application/wasm",
  ".json": "application/json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
};
async function serve(root, fallbackHtml = false) {
  serverCount += 1;
  const server = createServer((req, res) => {
    try {
      const pathname = decodeURIComponent(new URL(req.url, "http://local").pathname);
      if (pathname === "/favicon.ico") { res.statusCode = 204; res.end(); return; }
      const rel = pathname.replace(/^\//, "");
      let file = path.join(root, rel || "index.html");
      if (fallbackHtml && (!rel || !fs.existsSync(file) || fs.statSync(file).isDirectory())) file = path.join(root, "index.html");
      if (!file.startsWith(root + path.sep) && file !== path.join(root, "index.html")) throw new Error("path");
      res.setHeader("Content-Type", MIME[path.extname(file)] ?? "application/octet-stream");
      res.end(fs.readFileSync(file));
    } catch {
      res.statusCode = 404;
      res.end("not found");
    }
  });
  await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
  return {
    base: `http://127.0.0.1:${server.address().port}/`,
    close: async () => {
      try {
        await new Promise((resolve, reject) => server.close((error) => (error ? reject(error) : resolve())));
        serverCloseResults.push({ ok: true });
        return true;
      } catch (error) {
        serverCloseResults.push({ ok: false, error: error instanceof Error ? error.message : String(error) });
        return false;
      }
    },
  };
}

/** Average sRGB luminance (0-255) of a PNG screenshot, decoded by the browser. */
async function imageBrightness(browser, buffer) {
  if (!brightnessPage) {
    brightnessPage = await browser.newPage();
    await brightnessPage.goto("about:blank");
  }
  const dataUrl = `data:image/png;base64,${buffer.toString("base64")}`;
  return brightnessPage.evaluate(async (url) => {
    const image = new Image();
    image.src = url;
    await image.decode();
    const canvas = document.createElement("canvas");
    canvas.width = image.naturalWidth;
    canvas.height = image.naturalHeight;
    const context = canvas.getContext("2d");
    context.drawImage(image, 0, 0);
    const { data } = context.getImageData(0, 0, canvas.width, canvas.height);
    let sum = 0;
    let count = 0;
    for (let index = 0; index < data.length; index += 4) {
      sum += 0.2126 * data[index] + 0.7152 * data[index + 1] + 0.0722 * data[index + 2];
      count += 1;
    }
    return count ? sum / count : 0;
  }, dataUrl);
}

async function recordShot(browser, file, buffer, record) {
  const brightness = await imageBrightness(browser, buffer);
  const shot = { ...record, file, sha256: sha256(buffer), brightness: Number(brightness.toFixed(2)) };
  return shot;
}

const harnessSource = `// Evidence-only harness (generated at capture time, removed afterwards):
// a real packaged Popover with two children so the inner content gap is
// observable in the web layout engine.
import { mount, Text, View } from "nsh";
import { Popover } from "../src/ui/kit/components/popover";

function Harness() {
  return <View style={{ padding: 40 }}>
    <Popover trigger={<Text>打开气泡</Text>} open={true} onOpenChange={() => {}} accessibilityLabel="gap-popover">
      <View testID="gap-a" style={{ height: 20, width: 120 }} />
      <View testID="gap-b" style={{ height: 20, width: 120 }} />
    </Popover>
  </View>;
}

mount(Harness);
`;

async function packageGapHarness(src, outDir) {
  const entryName = "zz-overlay-gap-evidence-harness.tsx";
  const entry = path.join(src, "web/kit", entryName);
  fs.writeFileSync(entry, harnessSource);
  try {
    fs.rmSync(outDir, { recursive: true, force: true });
    execFileSync(NSH_BIN, ["package", "--target", "web", entryName, "-o", outDir], { cwd: path.join(src, "web/kit"), stdio: "pipe" });
    const appDir = fs.readdirSync(outDir, { withFileTypes: true })
      .filter((entryDir) => entryDir.isDirectory())
      .map((entryDir) => path.join(outDir, entryDir.name))
      .find((dir) => fs.existsSync(path.join(dir, "index.html")));
    if (!appDir) throw new Error(`no packaged app under ${outDir}`);
    return appDir;
  } finally {
    fs.rmSync(entry, { force: true });
  }
}

async function measureGap(browser, distDir) {
  const served = await serve(distDir);
  try {
    const context = await browser.newContext({ viewport: { width: 640, height: 480 }, deviceScaleFactor: 1, colorScheme: "dark" });
    const page = await context.newPage();
    const errors = [];
    page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
    page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
    page.on("response", (response) => { if (response.status() >= 400 && !response.url().endsWith("/favicon.ico")) errors.push(`http ${response.status()} ${response.url()}`); });
    await page.goto(served.base, { waitUntil: "networkidle", timeout: 30000 });
    await page.waitForSelector('[data-testid="gap-a"]', { state: "visible", timeout: 10000 });
    await page.waitForTimeout(500);
    const info = await page.evaluate(() => {
      const rect = (selector) => {
        const el = document.querySelector(selector);
        if (!el) return null;
        const r = el.getBoundingClientRect();
        return { x: +r.x.toFixed(2), y: +r.y.toFixed(2), w: +r.width.toFixed(2), h: +r.height.toFixed(2), bottom: +r.bottom.toFixed(2) };
      };
      const a = rect('[data-testid="gap-a"]');
      const b = rect('[data-testid="gap-b"]');
      return { a, b, gap: a && b ? +(b.y - (a.y + a.h)).toFixed(2) : null };
    });
    await context.close();
    return { ...info, errors };
  } finally {
    await served.close();
  }
}

// ---------------------------------------------------------------- preview pass

const measureComponent = (name) => {
  const rect = (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: +r.x.toFixed(2), y: +r.y.toFixed(2), w: +r.width.toFixed(2), h: +r.height.toFixed(2), right: +r.right.toFixed(2), bottom: +r.bottom.toFixed(2) }; };
  const span = (needle) => [...document.querySelectorAll("#presentation span")].find((el) => (el.textContent ?? "").trim() === needle) ?? null;
  const opaque = (el) => { let cur = el; while (cur && cur.id !== "presentation") { const s = getComputedStyle(cur); if (s.backgroundColor !== "rgba(0, 0, 0, 0)" && s.backgroundColor !== "transparent") return cur; cur = cur.parentElement; } return null; };
  const hero = document.querySelector('#presentation [data-testid="presentation-hero-stage"]');
  const root = document.querySelector("#presentation > div");
  if (name === "Dialog") {
    const region = document.querySelector('#presentation [role="region"]');
    const title = span("对话框");
    const desc = span("说明文字");
    const body = span("对话框内容");
    const kids = region ? [...region.children].filter((el) => !String(el.className).includes("nsh-border")).map((el) => ({ cls: String(el.className).slice(0, 40), ...rect(el) })) : [];
    const header = kids[0] ?? null;
    const section = kids[1] ?? null;
    const regionRect = rect(region);
    const titleRect = rect(title);
    const descRect = rect(desc);
    return {
      panel: regionRect, title: titleRect, desc: descRect, body: rect(body), kids, root: rect(root),
      derived: {
        sectionGap: header && section ? +(section.y - (header.y + header.h)).toFixed(2) : null,
        paddingLeft: regionRect && titleRect ? +(titleRect.x - regionRect.x).toFixed(2) : null,
        headerGap: titleRect && descRect ? +(descRect.y - (titleRect.y + titleRect.h)).toFixed(2) : null,
      },
    };
  }
  if (name === "Popover") {
    const leaf = span("气泡内容");
    const popup = leaf ? opaque(leaf) : null;
    const trigger = hero ? hero.querySelector('[data-testid="canvas-overlay-trigger-Popover"]') : null;
    const popupRect = rect(popup);
    const leafRect = rect(leaf);
    const triggerRect = rect(trigger);
    return {
      popup: popupRect, leaf: leafRect, trigger: triggerRect, root: rect(root),
      derived: {
        offset: popupRect && triggerRect ? +(popupRect.y - triggerRect.bottom).toFixed(2) : null,
        paddingLeft: popupRect && leafRect ? +(leafRect.x - popupRect.x).toFixed(2) : null,
        paddingTop: popupRect && leafRect ? +(leafRect.y - popupRect.y).toFixed(2) : null,
      },
    };
  }
  if (name === "DropdownMenu") {
    const triggers = hero ? [...hero.querySelectorAll('[data-testid="canvas-overlay-trigger-DropdownMenu"]')] : [];
    const trigger = triggers.find((el) => el.getBoundingClientRect().width > 0) ?? null;
    const menus = [...document.querySelectorAll('#presentation [role="menu"]')].filter((el) => el.getBoundingClientRect().width > 0);
    const menu = menus.at(-1) ?? null;
    const menuRect = rect(menu);
    const triggerRect = rect(trigger);
    return {
      popup: menuRect, trigger: triggerRect, root: rect(root),
      derived: {
        offset: menuRect && triggerRect ? +(menuRect.y - triggerRect.bottom).toFixed(2) : null,
        alignX: menuRect && triggerRect ? +(menuRect.x - triggerRect.x).toFixed(2) : null,
      },
    };
  }
  if (name === "Tooltip") {
    const leaf = span("保存并继续");
    const popup = leaf ? opaque(leaf) : null;
    const trigger = hero ? hero.querySelector('[data-testid="canvas-overlay-trigger-Tooltip"]') : null;
    const popupRect = rect(popup);
    const leafRect = rect(leaf);
    const triggerRect = rect(trigger);
    return {
      popup: popupRect, leaf: leafRect, trigger: triggerRect, root: rect(root),
      derived: {
        offset: popupRect && triggerRect ? +(triggerRect.y - popupRect.bottom).toFixed(2) : null,
        paddingLeft: popupRect && leafRect ? +(leafRect.x - popupRect.x).toFixed(2) : null,
        paddingTop: popupRect && leafRect ? +(leafRect.y - popupRect.y).toFixed(2) : null,
      },
    };
  }
  return {};
};

const measureMargin = (name) => {
  const rect = (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: +r.x.toFixed(2), y: +r.y.toFixed(2), w: +r.width.toFixed(2), h: +r.height.toFixed(2), right: +r.right.toFixed(2), bottom: +r.bottom.toFixed(2) }; };
  const span = (needle) => [...document.querySelectorAll("#presentation span")].find((el) => (el.textContent ?? "").trim() === needle) ?? null;
  const opaque = (el) => { let cur = el; while (cur && cur.id !== "presentation") { const s = getComputedStyle(cur); if (s.backgroundColor !== "rgba(0, 0, 0, 0)" && s.backgroundColor !== "transparent") return cur; cur = cur.parentElement; } return null; };
  const hero = document.querySelector('#presentation [data-testid="presentation-hero-stage"]');
  const root = document.querySelector("#presentation > div");
  const trigger = hero ? hero.querySelector('[data-testid^="canvas-overlay-trigger-"]') : null;
  let popup = null;
  if (name === "Popover") { const leaf = span("气泡内容"); popup = leaf ? opaque(leaf) : null; }
  else {
    const menus = [...document.querySelectorAll('#presentation [role="menu"]')].filter((el) => el.getBoundingClientRect().width > 0);
    popup = menus.at(-1) ?? null;
  }
  const r = rect(root);
  const p = rect(popup);
  const t = rect(trigger);
  return {
    popup: p, trigger: t, root: r,
    derived: {
      marginRight: r && p ? +(r.right - p.right).toFixed(2) : null,
      offsetRight: p && t ? +(p.x - t.right).toFixed(2) : null,
    },
  };
};

async function openPreviewOverlay(page, base, name, theme) {
  await page.goto(`${base}?mode=canvas&theme=${theme}&overlay=${name}:open`, { waitUntil: "networkidle", timeout: 30000 });
  await page.waitForSelector('[data-testid="presentation-content"]', { state: "visible", timeout: 15000 });
  await page.waitForSelector('[data-testid="presentation-title"]', { state: "visible", timeout: 15000 });
  await page.waitForFunction((component) => {
    const root = document.querySelector("#presentation");
    if (!root) return false;
    const title = root.querySelector('[data-testid="presentation-title"]')?.textContent?.trim();
    if (title !== component) return false;
    const spans = [...root.querySelectorAll("span")];
    if (component === "Dialog") return spans.some((el) => (el.textContent ?? "").trim() === "对话框内容");
    if (component === "Popover") return spans.some((el) => (el.textContent ?? "").trim() === "气泡内容");
    if (component === "Tooltip") return spans.some((el) => (el.textContent ?? "").trim() === "保存并继续");
    if (component === "DropdownMenu") return [...root.querySelectorAll('[role="menu"]')].some((el) => el.getBoundingClientRect().width > 0);
    return false;
  }, name, { timeout: 10000 });
  await page.waitForTimeout(900);
}

const requiredDerived = (name, measured) => {
  const derived = measured?.derived ?? {};
  if (name === "Dialog") return [derived.sectionGap, derived.paddingLeft, derived.headerGap];
  if (name === "Popover") return [derived.offset, derived.paddingLeft];
  if (name === "DropdownMenu") return [derived.offset, derived.alignX];
  return [derived.offset, derived.paddingLeft, derived.paddingTop];
};

async function measureWithRetry(page, name, evaluate, attempts = 16) {
  let measured = null;
  for (let attempt = 0; attempt < attempts; attempt++) {
    measured = await page.evaluate(evaluate, name);
    if (requiredDerived(name, measured).every((value) => value !== null)) return measured;
    await page.waitForTimeout(250);
  }
  return measured;
}

async function capturePreviewPhase(browser, phase, distDir) {
  const served = await serve(distDir);
  const phaseReport = { screenshots: [], flows: {}, errors: [] };
  try {
    for (const viewport of report.viewports) {
      for (const theme of report.themes) {
        const key = `${viewport.name}-${theme}`;
        phaseReport.flows[key] = {};
        for (const name of ["Dialog", "Popover", "DropdownMenu", "Tooltip"]) {
          const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
          const page = await context.newPage();
          const errors = [];
          page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
          page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
          page.on("response", (response) => { if (response.status() >= 400 && !response.url().endsWith("/favicon.ico")) errors.push(`http ${response.status()} ${response.url()}`); });
          try {
            await openPreviewOverlay(page, served.base, name, theme);
            const measured = await measureWithRetry(page, name, measureComponent);
            const rel = `${phase}/${name}-${viewport.name}-${theme}.png`;
            const shotBuffer = await page.screenshot({ path: path.join(SHOTS, rel) });
            phaseReport.screenshots.push(await recordShot(browser, `screenshots/${rel}`, shotBuffer, { phase, component: name, viewport: viewport.name, theme, source: "components-preview-canvas" }));

            let margin = null;
            if ((name === "Popover" || name === "DropdownMenu") && viewport.name === "390") {
              const variant = page.locator('[data-testid="presentation-variant-select-right"]');
              await variant.scrollIntoViewIfNeeded();
              await variant.click();
              await page.waitForTimeout(900);
              for (let attempt = 0; attempt < 16; attempt++) {
                margin = await page.evaluate(measureMargin, name);
                if (margin?.derived?.marginRight !== null) break;
                await page.waitForTimeout(250);
              }
              const marginRel = `${phase}/${name}-margin-390-${theme}.png`;
              const marginBuffer = await page.screenshot({ path: path.join(SHOTS, marginRel) });
              phaseReport.screenshots.push(await recordShot(browser, `screenshots/${marginRel}`, marginBuffer, { phase, component: name, viewport: "390", theme, source: "components-preview-canvas-right-placement", supplemental: true }));
            }
            phaseReport.flows[key][name] = { errors: [...errors], ...measured, ...(margin ? { margin } : {}) };
            check(`${phase} ${key} ${name}: open-state flow has 0 console/page/HTTP errors`, errors.length === 0, JSON.stringify(errors));
          } catch (error) {
            phaseReport.errors.push(`${key}/${name}: ${error instanceof Error ? error.message : String(error)}`);
            check(`${phase} ${key} ${name}: open-state capture succeeds`, false, String(error));
          } finally {
            await context.close();
          }
        }
      }
    }
  } finally {
    await served.close();
  }
  return phaseReport;
}

// ------------------------------------------------------------- ContextMenu pass

async function captureContextMenuPhase(browser, phase, prodDir) {
  const served = await serve(prodDir, true);
  const phaseReport = { screenshots: [], flows: {}, errors: [] };
  try {
    for (const viewport of report.viewports) {
      for (const theme of report.themes) {
        const key = `${viewport.name}-${theme}`;
        const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
        await context.addInitScript(seedAppearance, { value: theme, keys: APPEARANCE_STORAGE_KEYS });
        const page = await context.newPage();
        const errors = [];
        page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
        page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
        page.on("response", (response) => { if (response.status() >= 400 && !response.url().endsWith("/favicon.ico")) errors.push(`http ${response.status()} ${response.url()}`); });
        try {
          await page.goto(`${served.base}?fixture=1`, { waitUntil: "networkidle", timeout: 30000 });
          const row = page.locator('[data-testid="session-row-demo-approval"]').first();
          await row.waitFor({ state: "visible", timeout: 15000 });
          await row.scrollIntoViewIfNeeded();
          await page.waitForTimeout(350);
          const box = await row.boundingBox();
          if (!box) throw new Error("session row has no bounding box");
          const pointer = { x: Math.round(box.x + box.width - 20), y: Math.round(box.y + box.height / 2) };
          await page.mouse.click(pointer.x, pointer.y, { button: "right" });
          await page.waitForSelector('[role="menu"]', { state: "visible", timeout: 8000 });
          // Locale-agnostic: the workspace menu may be English or Chinese.
          await page.waitForFunction(() => [...document.querySelectorAll('[role="menu"]')].some((menu) => menu.getBoundingClientRect().width > 0 && menu.querySelectorAll('[role="menuitem"]').length >= 2), null, { timeout: 8000 });
          await page.waitForTimeout(700);
          const measured = await page.evaluate((pointerValue) => {
            const menu = [...document.querySelectorAll('[role="menu"]')].find((el) => el.getBoundingClientRect().width > 0) ?? null;
            const rect = (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: +r.x.toFixed(2), y: +r.y.toFixed(2), w: +r.width.toFixed(2), h: +r.height.toFixed(2), right: +r.right.toFixed(2), bottom: +r.bottom.toFixed(2) }; };
            const m = rect(menu);
            return {
              menu: m,
              pointer: pointerValue,
              window: { width: innerWidth, height: innerHeight },
              items: menu ? menu.querySelectorAll('[role="menuitem"]').length : 0,
              text: (menu?.textContent ?? "").slice(0, 160),
              derived: {
                offsetY: m ? +(m.y - pointerValue.y).toFixed(2) : null,
                marginRight: m ? +(innerWidth - m.right).toFixed(2) : null,
                marginBottom: m ? +(innerHeight - m.bottom).toFixed(2) : null,
              },
            };
          }, pointer);
          const rel = `${phase}/ContextMenu-${viewport.name}-${theme}.png`;
          const shotBuffer = await page.screenshot({ path: path.join(SHOTS, rel) });
          phaseReport.screenshots.push(await recordShot(browser, `screenshots/${rel}`, shotBuffer, { phase, component: "ContextMenu", viewport: viewport.name, theme, source: "production-workspace-contextmenu" }));
          phaseReport.flows[key] = { errors: [...errors], ...measured };
          check(`${phase} ${key} ContextMenu: open-state flow has 0 console/page/HTTP errors`, errors.length === 0, JSON.stringify(errors));
          check(`${phase} ${key} ContextMenu: real session-row menu opens with rows`, measured.items >= 2, JSON.stringify({ items: measured.items, text: measured.text }));
        } catch (error) {
          phaseReport.errors.push(`${key}/ContextMenu: ${error instanceof Error ? error.message : String(error)}`);
          check(`${phase} ${key} ContextMenu: open-state capture succeeds`, false, String(error));
        } finally {
          await context.close();
        }
      }
    }
  } finally {
    await served.close();
  }
  return phaseReport;
}

// --------------------------------------------------------- production regression

const ROUTES = [
  { id: "kit-fixture", url: "kit?fixture=1", marker: "kitFixture" },
  { id: "kit-prod", url: "kit", marker: "kitProdFallback" },
];

async function captureProductionPhase(browser, phase, prodDir) {
  const served = await serve(prodDir, true);
  const phaseReport = { screenshots: [], snapshots: {}, errors: [] };
  try {
    for (const viewport of report.viewports) {
      for (const theme of report.themes) {
        const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
        await context.addInitScript(seedAppearance, { value: theme, keys: APPEARANCE_STORAGE_KEYS });
        const page = await context.newPage();
        const errors = [];
        page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
        page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
        page.on("response", (response) => { if (response.status() >= 400 && !response.url().endsWith("/favicon.ico")) errors.push(`http ${response.status()} ${response.url()}`); });
        try {
          for (const route of ROUTES) {
            const key = `${route.id}-${viewport.name}-${theme}`;
            await page.goto(`${served.base}${route.url}`, { waitUntil: "networkidle", timeout: 30000 });
            await page.waitForTimeout(900);
            const rel = `${phase}/${route.id}-${viewport.name}-${theme}.png`;
            const shotBuffer = await page.screenshot({ path: path.join(PROD_SHOTS, rel) });
            phaseReport.screenshots.push(await recordShot(browser, `production/${rel}`, shotBuffer, { phase, route: route.id, viewport: viewport.name, theme }));
            const snapshot = await page.evaluate(() => {
              const text = document.body.innerText;
              const rect = (selector) => {
                const el = document.querySelector(selector);
                if (!el) return null;
                const r = el.getBoundingClientRect();
                return { x: +r.x.toFixed(2), y: +r.y.toFixed(2), width: +r.width.toFixed(2), height: +r.height.toFixed(2) };
              };
              return {
                url: location.pathname + location.search,
                markers: {
                  kitFixture: text.includes("Keel UI Kit Gallery"),
                  kitProdFallback: !text.includes("Keel UI Kit Gallery"),
                  loginGate: Boolean(document.querySelector('[data-testid="login-gate"]')),
                },
                textHead: text.slice(0, 240),
                overflow: { scrollWidth: document.documentElement.scrollWidth, scrollHeight: document.documentElement.scrollHeight, innerWidth, innerHeight, overflowX: document.documentElement.scrollWidth > innerWidth + 1 },
                storageKeys: Object.keys(localStorage).sort(),
                storage: Object.fromEntries(Object.keys(localStorage).sort().map((storageKey) => [storageKey, localStorage.getItem(storageKey)])),
                geometry: { kitPage: rect('[data-testid="kit-gallery"]'), loginGate: rect('[data-testid="login-gate"]') },
              };
            });
            phaseReport.snapshots[key] = { errors: [...errors], ...snapshot };
            errors.length = 0;
          }
        } catch (error) {
          phaseReport.errors.push(`${viewport.name}-${theme}: ${error instanceof Error ? error.message : String(error)}`);
          check(`${phase} production ${viewport.name}-${theme}: regression capture succeeds`, false, String(error));
        } finally {
          await context.close();
        }
      }
    }
  } finally {
    await served.close();
  }
  return phaseReport;
}

// ------------------------------------------------------------------------ run

const EXPECTED = {
  before: {
    dialogSectionGap: 16, dialogPaddingLeft: 17, dialogHeaderGap: 4,
    popoverOffset: 6, popoverPaddingLeft: 13, popoverMarginRight: 8,
    popoverInnerGap: 8,
    dropdownOffset: 6, dropdownMarginRight: 8,
    contextOffsetY: 6, contextMarginRight: 8,
    tooltipOffset: 6, tooltipPaddingLeft: 9, tooltipPaddingTop: 5,
  },
  after: {
    dialogSectionGap: 12, dialogPaddingLeft: 17, dialogHeaderGap: 4,
    popoverOffset: 4, popoverPaddingLeft: 17, popoverMarginRight: 4,
    popoverInnerGap: 12,
    dropdownOffset: 4, dropdownMarginRight: 4,
    contextOffsetY: 4, contextMarginRight: 4,
    tooltipOffset: 4, tooltipPaddingLeft: 13, tooltipPaddingTop: 5,
  },
};

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
const cleanup = { serversClosed: false, serverCloses: [], tempHarnessRemoved: null, browserClosed: false };
try {
  for (const phase of ["before", "after"]) {
    const src = phase === "before" ? BEFORE_SRC : AFTER_SRC;
    const dist = phase === "before" ? BEFORE_DIST : AFTER_DIST;
    const prod = phase === "before" ? BEFORE_PROD : AFTER_PROD;
    report.sourceHashes[phase] = Object.fromEntries(report.files.map((file) => [file, shaFile(path.join(src, file))]));
    report.packages[phase] = {
      preview: { path: dist, hash: dirHash(dist), fileCount: fileCount(dist), indexSha256: shaFile(path.join(dist, "index.html")) },
      production: { path: prod, hash: dirHash(prod), fileCount: fileCount(prod), indexSha256: shaFile(path.join(prod, "index.html")) },
    };
    const gapOut = `/tmp/keel-overlay-gap-${phase}-${process.pid}`;
    const gapDir = await packageGapHarness(src, gapOut);
    report.packages[phase].popoverGapHarness = { path: gapDir, indexSha256: shaFile(path.join(gapDir, "index.html")) };
    const gap = await measureGap(browser, gapDir);
    report.measurements[phase].popoverInnerGap = gap;
    fs.rmSync(gapOut, { recursive: true, force: true });
    const harnessRemoved = !fs.existsSync(path.join(src, "web/kit/zz-overlay-gap-evidence-harness.tsx"));
    cleanup.tempHarnessRemoved = cleanup.tempHarnessRemoved === null ? harnessRemoved : (cleanup.tempHarnessRemoved && harnessRemoved);
    check(`${phase}: Popover inner gap harness has 0 console/page/HTTP errors`, gap.errors.length === 0, JSON.stringify(gap.errors));
    check(`${phase}: Popover inner gap harness renders two 20px children`, Boolean(gap.a && gap.b && gap.a.h === 20 && gap.b.h === 20), JSON.stringify({ a: gap.a, b: gap.b }));
    check(`${phase}: Popover inner content gap == ${EXPECTED[phase].popoverInnerGap}`, closeTo(gap.gap, EXPECTED[phase].popoverInnerGap, 0.75), JSON.stringify({ gap: gap.gap }));

    const preview = await capturePreviewPhase(browser, phase, dist);
    report.measurements[phase].preview = preview.flows;
    report.shots[phase].push(...preview.screenshots);
    const contextMenu = await captureContextMenuPhase(browser, phase, prod);
    report.measurements[phase].contextMenu = contextMenu.flows;
    report.shots[phase].push(...contextMenu.screenshots);
    const production = await captureProductionPhase(browser, phase, prod);
    report.production[phase] = production;
  }
} finally {
  try {
    await browser.close();
    cleanup.browserClosed = true;
  } catch (error) {
    cleanup.browserClosed = false;
    cleanup.browserCloseError = error instanceof Error ? error.message : String(error);
  }
  cleanup.serversClosed = serverCount > 0 && serverCloseResults.length === serverCount && serverCloseResults.every((entry) => entry.ok);
  cleanup.serverCloses = serverCloseResults;
}

// ------------------------------------------------------------------ assertions

for (const phase of ["before", "after"]) {
  const expected = EXPECTED[phase];
  const preview = report.measurements[phase].preview ?? {};
  const context = report.measurements[phase].contextMenu ?? {};
  for (const viewport of report.viewports) {
    for (const theme of report.themes) {
      const key = `${viewport.name}-${theme}`;
      const flow = preview[key] ?? {};
      const dialog = flow.Dialog?.derived ?? {};
      const popover = flow.Popover?.derived ?? {};
      const popoverMargin = flow.Popover?.margin?.derived ?? {};
      const dropdown = flow.DropdownMenu?.derived ?? {};
      const dropdownMargin = flow.DropdownMenu?.margin?.derived ?? {};
      const tooltip = flow.Tooltip?.derived ?? {};
      check(`${phase} ${key} Dialog: section gap == ${expected.dialogSectionGap}px`, closeTo(dialog.sectionGap, expected.dialogSectionGap), JSON.stringify(dialog), "web/src/ui/kit/components/dialog.tsx");
      check(`${phase} ${key} Dialog: card padding stays 16px + 1px glass border`, closeTo(dialog.paddingLeft, expected.dialogPaddingLeft), JSON.stringify(dialog), "web/src/ui/kit/components/dialog.tsx");
      check(`${phase} ${key} Dialog: header title/description stack stays 4px`, closeTo(dialog.headerGap, expected.dialogHeaderGap), JSON.stringify(dialog), "web/src/ui/kit/components/dialog.tsx");
      check(`${phase} ${key} Popover: anchor offset == ${expected.popoverOffset}px`, closeTo(popover.offset, expected.popoverOffset), JSON.stringify(popover), "web/src/ui/kit/components/popover.tsx");
      check(`${phase} ${key} Popover: outer padding == ${expected.popoverPaddingLeft - 1}px token (+1px border)`, closeTo(popover.paddingLeft, expected.popoverPaddingLeft), JSON.stringify(popover), "web/src/ui/kit/components/popover.tsx");
      if (viewport.name === "390") {
        check(`${phase} ${key} Popover: safe-area margin == ${expected.popoverMarginRight}px`, closeTo(popoverMargin.marginRight, expected.popoverMarginRight), JSON.stringify(popoverMargin), "web/src/ui/kit/components/popover.tsx");
      }
      check(`${phase} ${key} DropdownMenu: anchor offset == ${expected.dropdownOffset}px`, closeTo(dropdown.offset, expected.dropdownOffset), JSON.stringify(dropdown), "web/src/ui/kit/components/dropdown-menu.tsx");
      check(`${phase} ${key} DropdownMenu: start-aligned popup keeps x at the trigger`, closeTo(dropdown.alignX, 0), JSON.stringify(dropdown), "web/src/ui/kit/components/dropdown-menu.tsx");
      if (viewport.name === "390") {
        check(`${phase} ${key} DropdownMenu: safe-area margin == ${expected.dropdownMarginRight}px`, closeTo(dropdownMargin.marginRight, expected.dropdownMarginRight), JSON.stringify(dropdownMargin), "web/src/ui/kit/components/dropdown-menu.tsx");
      }
      check(`${phase} ${key} Tooltip: anchor offset == ${expected.tooltipOffset}px`, closeTo(tooltip.offset, expected.tooltipOffset), JSON.stringify(tooltip), "web/src/ui/kit/components/tooltip.tsx");
      check(`${phase} ${key} Tooltip: inline padding == ${expected.tooltipPaddingLeft - 1}px token (+1px border)`, closeTo(tooltip.paddingLeft, expected.tooltipPaddingLeft), JSON.stringify(tooltip), "web/src/ui/kit/components/tooltip.tsx");
      check(`${phase} ${key} Tooltip: block padding stays 4px token (+1px border)`, closeTo(tooltip.paddingTop, expected.tooltipPaddingTop), JSON.stringify(tooltip), "web/src/ui/kit/components/tooltip.tsx");
      const menu = context[key]?.derived ?? {};
      check(`${phase} ${key} ContextMenu: pointer offset == ${expected.contextOffsetY}px`, closeTo(menu.offsetY, expected.contextOffsetY), JSON.stringify(menu), "web/src/ui/kit/components/context-menu.tsx");
      if (viewport.name === "390") {
        check(`${phase} ${key} ContextMenu: safe-area margin == ${expected.contextMarginRight}px`, closeTo(menu.marginRight, expected.contextMarginRight), JSON.stringify(menu), "web/src/ui/kit/components/context-menu.tsx");
      }
    }
  }
}

// Theme effectiveness: the seeded appearance MUST reach the rendered surface.
// This is the guard that the previous run lacked: a dark/light pair that is
// byte-identical (both dark) now fails instead of passing 198/198.
const themePairs = [];
const pairShot = (phase, selector) => {
  const dark = report.shots[phase].find((shot) => selector(shot) && shot.theme === "dark");
  const light = report.shots[phase].find((shot) => selector(shot) && shot.theme === "light");
  const pass = Boolean(dark && light && dark.sha256 !== light.sha256 && light.brightness >= THEME_LIGHT_MIN_BRIGHTNESS && dark.brightness <= THEME_DARK_MAX_BRIGHTNESS && light.brightness - dark.brightness >= THEME_MIN_DELTA);
  return {
    phase,
    dark: dark ? { file: dark.file, sha256: dark.sha256, brightness: dark.brightness } : null,
    light: light ? { file: light.file, sha256: light.sha256, brightness: light.brightness } : null,
    pass,
    thresholds: { lightMin: THEME_LIGHT_MIN_BRIGHTNESS, darkMax: THEME_DARK_MAX_BRIGHTNESS, minDelta: THEME_MIN_DELTA },
  };
};
for (const phase of ["before", "after"]) {
  for (const component of ["Dialog", "Popover", "ContextMenu", "DropdownMenu", "Tooltip"]) {
    for (const viewport of report.viewports) {
      for (const source of ["components-preview-canvas", "production-workspace-contextmenu", "components-preview-canvas-right-placement"]) {
        if (!report.shots[phase].some((shot) => shot.component === component && shot.viewport === viewport.name && shot.source === source)) continue;
        const pair = pairShot(phase, (shot) => shot.component === component && shot.viewport === viewport.name && shot.source === source);
        const record = { surface: "open-state", component, viewport: viewport.name, source, ...pair };
        themePairs.push(record);
        check(`theme ${phase} ${component}-${viewport.name}${source === "components-preview-canvas-right-placement" ? "-margin" : ""}: dark/light captures render the seeded appearance`, pair.pass, JSON.stringify(pair));
      }
    }
  }
  for (const route of ROUTES) {
    for (const viewport of report.viewports) {
      const dark = report.production[phase].screenshots.find((shot) => shot.route === route.id && shot.viewport === viewport.name && shot.theme === "dark");
      const light = report.production[phase].screenshots.find((shot) => shot.route === route.id && shot.viewport === viewport.name && shot.theme === "light");
      const pass = Boolean(dark && light && dark.sha256 !== light.sha256 && light.brightness >= THEME_LIGHT_MIN_BRIGHTNESS && dark.brightness <= THEME_DARK_MAX_BRIGHTNESS && light.brightness - dark.brightness >= THEME_MIN_DELTA);
      const record = {
        surface: "production",
        route: route.id,
        viewport: viewport.name,
        phase,
        dark: dark ? { file: dark.file, sha256: dark.sha256, brightness: dark.brightness } : null,
        light: light ? { file: light.file, sha256: light.sha256, brightness: light.brightness } : null,
        pass,
        thresholds: { lightMin: THEME_LIGHT_MIN_BRIGHTNESS, darkMax: THEME_DARK_MAX_BRIGHTNESS, minDelta: THEME_MIN_DELTA },
      };
      themePairs.push(record);
      check(`theme ${phase} production ${route.id}-${viewport.name}: dark/light captures render the seeded appearance`, pass, JSON.stringify(record));
    }
  }
}
report.themeEvidence = {
  thresholds: { lightMin: THEME_LIGHT_MIN_BRIGHTNESS, darkMax: THEME_DARK_MAX_BRIGHTNESS, minDelta: THEME_MIN_DELTA },
  pairs: themePairs,
};

// Production regression checks.
for (const viewport of report.viewports) {
  for (const theme of report.themes) {
    for (const route of ROUTES) {
      const key = `${route.id}-${viewport.name}-${theme}`;
      const before = report.production.before.snapshots?.[key];
      const after = report.production.after.snapshots?.[key];
      check(`production ${key}: route marker is true in before and after`, Boolean(before?.markers?.[route.marker]) && Boolean(after?.markers?.[route.marker]), JSON.stringify({ before: before?.markers, after: after?.markers }));
      check(`production ${key}: 0 console/page/HTTP errors after`, (after?.errors ?? []).length === 0, JSON.stringify(after?.errors ?? []));
      check(`production ${key}: no horizontal overflow after`, Boolean(after) && after.overflow.overflowX === false, JSON.stringify(after?.overflow));
      check(`production ${key}: no horizontal-overflow regression`, before?.overflow?.overflowX === after?.overflow?.overflowX, JSON.stringify({ before: before?.overflow, after: after?.overflow }));
      check(`production ${key}: storage key set unchanged before/after`, JSON.stringify(before?.storageKeys ?? []) === JSON.stringify(after?.storageKeys ?? []), JSON.stringify({ before: before?.storageKeys, after: after?.storageKeys }));
      if (route.id === "kit-prod") {
        check(`production ${key}: /kit without fixture still resolves away from KitGallery`, Boolean(before?.markers?.kitProdFallback) && Boolean(after?.markers?.kitProdFallback), JSON.stringify({ before: before?.textHead?.slice(0, 80), after: after?.textHead?.slice(0, 80) }));
      }
    }
  }
}

report.cleanup = cleanup;

// Build the per-file audit from the measured evidence and the recorded shots.
const shotExists = (file) => fs.existsSync(path.join(SHOTS, file));
const shotFilesFor = (phase, component) => {
  const files = [];
  for (const viewport of report.viewports) {
    for (const theme of report.themes) files.push(`${phase}/${component}-${viewport.name}-${theme}.png`);
  }
  if (component === "Popover" || component === "DropdownMenu") {
    for (const theme of report.themes) files.push(`${phase}/${component}-margin-390-${theme}.png`);
  }
  return files;
};
const auditFor = (file, component, properties) => {
  const entry = { file, component, status: "COVERED", screenshots: { before: [], after: [] }, assertions: [], changedProperties: properties };
  for (const phase of ["before", "after"]) {
    for (const shot of shotFilesFor(phase, component)) {
      const exists = shotExists(shot);
      entry.screenshots[phase].push({ file: `screenshots/${shot}`, exists, sha256: exists ? shaFile(path.join(SHOTS, shot)) : null });
    }
    entry.assertions.push(...report.checks.filter((item) => item.file === file && item.name.startsWith(`${phase} `)));
  }
  if (component === "Popover") entry.assertions.push(...report.checks.filter((item) => item.name.includes("Popover inner")));
  entry.allAssertionsPass = entry.assertions.every((item) => item.pass);
  entry.allScreenshotsExist = [...entry.screenshots.before, ...entry.screenshots.after].every((item) => item.exists);
  entry.status = entry.allAssertionsPass && entry.allScreenshotsExist ? "COVERED" : "UNCOVERED";
  return entry;
};
report.fileAudit = [
  auditFor("web/src/ui/kit/components/dialog.tsx", "Dialog", ["card section gap 16→12", "padding 16 (unchanged)", "header stack 4 (unchanged)"]),
  auditFor("web/src/ui/kit/components/popover.tsx", "Popover", ["offset 6→4", "margin 8→4", "outer padding 12→16", "inner gap 8→12"]),
  auditFor("web/src/ui/kit/components/context-menu.tsx", "ContextMenu", ["offset 6→4", "margin 8→4"]),
  auditFor("web/src/ui/kit/components/dropdown-menu.tsx", "DropdownMenu", ["offset 6→4", "margin 8→4"]),
  auditFor("web/src/ui/kit/components/tooltip.tsx", "Tooltip", ["offset 6→4", "inline padding 8→12", "block padding 4 (unchanged)"]),
];

report.summary = {
  totalChecks: report.checks.length,
  passed: report.checks.filter((entry) => entry.pass).length,
  failed: report.checks.filter((entry) => !entry.pass).length,
  uncovered: report.fileAudit.filter((entry) => entry.status !== "COVERED").map((entry) => entry.file),
  openStateScreenshots: report.shots.before.length + report.shots.after.length,
  productionScreenshots: report.production.before.screenshots.length + report.production.after.screenshots.length,
  themePairs: report.themeEvidence.pairs.length,
  themePairsPassed: report.themeEvidence.pairs.filter((entry) => entry.pass).length,
};
report.uncovered = [...report.summary.uncovered];

// --------------------------------------------------------------------- report

fs.writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2));

const shotTable = (entry) => {
  const rows = [];
  for (const theme of report.themes) {
    const img = (shot, label) => shot && shot.exists ? `<figure><img src="${esc(shot.file)}" alt="${esc(label)}"><figcaption>${esc(label)}</figcaption></figure>` : `<span class="missing">missing ${esc(label)}</span>`;
    rows.push(`<tr><td>${esc(theme)}</td><td>${img(entry.screenshots.before.find((shot) => shot.file.includes(`-1280-${theme}.png`)), "before 1280")}${img(entry.screenshots.after.find((shot) => shot.file.includes(`-1280-${theme}.png`)), "after 1280")}</td><td>${img(entry.screenshots.before.find((shot) => shot.file.includes(`-390-${theme}.png`)), "before 390")}${img(entry.screenshots.after.find((shot) => shot.file.includes(`-390-${theme}.png`)), "after 390")}</td></tr>`);
  }
  return `<table class="shots"><thead><tr><th>Theme</th><th>1280×800 before → after</th><th>390×844 before → after</th></tr></thead><tbody>${rows.join("")}</tbody></table>`;
};
const checkRows = report.checks.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${esc(entry.name)}</td><td><code>${esc(esc(typeof entry.detail === "string" ? entry.detail : JSON.stringify(entry.detail)).slice(0, 500))}</code>${entry.file ? `<br><small>${esc(entry.file)}</small>` : ""}</td></tr>`).join("");
const auditCards = report.fileAudit.map((entry) => `<section class="file ${entry.status === "COVERED" ? "covered" : "uncovered"}">
  <h2>${esc(entry.component)} · <code>${esc(entry.file)}</code> · ${esc(entry.status)}</h2>
  <p>Changed: ${entry.changedProperties.map((item) => esc(item)).join(" · ")}</p>
  ${shotTable(entry)}
  <details><summary>Assertions (${entry.assertions.length})</summary><pre>${esc(JSON.stringify(entry.assertions.map((item) => ({ pass: item.pass, name: item.name, detail: item.detail })), null, 2))}</pre></details>
</section>`).join("");
const productionRows = [];
for (const viewport of report.viewports) {
  for (const theme of report.themes) {
    for (const route of ROUTES) {
      const key = `${route.id}-${viewport.name}-${theme}`;
      const before = report.production.before.snapshots?.[key];
      const after = report.production.after.snapshots?.[key];
      productionRows.push(`<tr><td>${esc(key)}</td><td>${esc(JSON.stringify({ markers: before?.markers, overflow: before?.overflow, errors: before?.errors }))}</td><td>${esc(JSON.stringify({ markers: after?.markers, overflow: after?.overflow, errors: after?.errors }))}</td></tr>`);
    }
  }
}
const themeRows = report.themeEvidence.pairs.map((entry) => {
  const surface = entry.surface === "production" ? `production/${entry.route}` : `${entry.component}/${entry.source}`;
  const cell = (shot) => shot ? `${shot.brightness} · ${shot.sha256.slice(0, 12)}` : "missing";
  return `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${esc(entry.phase)} ${esc(surface)} ${esc(entry.viewport ?? "")}</td><td>${esc(cell(entry.dark))}</td><td>${esc(cell(entry.light))}</td></tr>`;
}).join("");
const marginFigures = [...report.shots.before, ...report.shots.after]
  .filter((shot) => shot.supplemental)
  .map((shot) => `<figure><img src="${esc(shot.file)}" alt="${esc(`${shot.phase} ${shot.component} ${shot.theme}`)}"><figcaption>${esc(shot.phase)} · ${esc(shot.component)} · ${esc(shot.theme)} · brightness ${esc(shot.brightness)} · ${esc(shot.sha256.slice(0, 12))}</figcaption></figure>`)
  .join("");
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>Overlay spacing evidence — #446</title>
<style>
  :root { color-scheme: dark; --bg:#161a18; --card:#1e2421; --line:#303a34; --ink:#e7ece7; --muted:#a0ada2; --ok:#79c98c; --bad:#e0716a; }
  body { margin:0; padding:32px; background:var(--bg); color:var(--ink); font:14px/1.55 ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif; }
  h1 { font-size:24px; margin:0 0 6px; } h2 { font-size:17px; margin:0 0 8px; } code { color:#c9d7cb; }
  .meta { color:var(--muted); margin-bottom:20px; }
  .summary { display:flex; gap:12px; flex-wrap:wrap; margin:16px 0 28px; }
  .pill { padding:6px 12px; border:1px solid var(--line); border-radius:999px; background:var(--card); }
  .pill.ok { border-color:#3f6b4a; } .pill.bad { border-color:#7b3a37; }
  section.file { background:var(--card); border:1px solid var(--line); border-radius:14px; padding:18px; margin:0 0 22px; }
  section.file.uncovered { border-color:#7b3a37; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; padding:8px; border-top:1px solid var(--line); }
  table.shots figure { margin:0 0 8px; } table.shots img { width:100%; max-width:520px; display:block; border-radius:8px; border:1px solid var(--line); }
  .margin-grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(240px,1fr)); gap:12px; }
  .margin-grid figure { margin:0; } .margin-grid img { width:100%; display:block; border-radius:8px; border:1px solid var(--line); }
  figcaption { color:var(--muted); font-size:12px; } .missing { color:var(--bad); }
  tr.pass td:first-child { color:var(--ok); } tr.fail td:first-child { color:var(--bad); }
  pre { white-space:pre-wrap; overflow-wrap:anywhere; background:#121614; padding:12px; border-radius:8px; max-height:420px; overflow:auto; }
  details summary { cursor:pointer; color:var(--muted); margin-top:8px; }
</style></head><body>
<h1>Overlay spacing open-state evidence — jixoai/keel#446</h1>
<div class="meta">Baseline <code>${esc(report.baselineCommit)}</code> → evidence head <code>${esc(report.evidenceHeadCommit)}</code> · generated ${esc(report.generatedAt)} · script <code>${esc(report.captureScript.sha256)}</code></div>
<div class="summary">
  <span class="pill ${report.summary.failed === 0 ? "ok" : "bad"}">checks ${report.summary.passed}/${report.summary.totalChecks}</span>
  <span class="pill ${report.summary.uncovered.length === 0 ? "ok" : "bad"}">file audit COVERED ${report.fileAudit.filter((entry) => entry.status === "COVERED").length}/${report.fileAudit.length}</span>
  <span class="pill ${report.summary.themePairsPassed === report.summary.themePairs ? "ok" : "bad"}">theme pairs ${report.summary.themePairsPassed}/${report.summary.themePairs}</span>
  <span class="pill">open-state shots ${report.summary.openStateScreenshots}</span>
  <span class="pill">production shots ${report.summary.productionScreenshots}</span>
  <span class="pill ${report.summary.uncovered.length === 0 ? "ok" : "bad"}">UNCOVERED ${report.summary.uncovered.length}</span>
</div>
${auditCards}
<section class="file"><h2>Additional open-state captures — 390 right-placement margin probes (${[...report.shots.before, ...report.shots.after].filter((shot) => shot.supplemental).length})</h2>
<div class="margin-grid">${marginFigures}</div></section>
<section class="file"><h2>Production regression — /kit?fixture=1 and /kit</h2>
<p>${esc(report.productionNote)}</p>
<table><thead><tr><th>key</th><th>before</th><th>after</th></tr></thead><tbody>${productionRows.join("")}</tbody></table></section>
<section class="file"><h2>Theme effectiveness — dark/light pairs (${report.summary.themePairsPassed}/${report.summary.themePairs})</h2>
<p>Each pair must have different SHA-256 values, light average brightness ≥ ${THEME_LIGHT_MIN_BRIGHTNESS}, dark average brightness ≤ ${THEME_DARK_MAX_BRIGHTNESS}, and a light/dark delta ≥ ${THEME_MIN_DELTA}.</p>
<table><thead><tr><th>status</th><th>surface</th><th>dark (brightness · sha)</th><th>light (brightness · sha)</th></tr></thead><tbody>${themeRows}</tbody></table></section>
<section class="file"><h2>All checks (${report.checks.length})</h2>
<table><thead><tr><th>status</th><th>name</th><th>detail</th></tr></thead><tbody>${checkRows}</tbody></table></section>
<section class="file"><h2>Packages / hashes</h2><pre>${esc(JSON.stringify({ baselineCommit: report.baselineCommit, evidenceHeadCommit: report.evidenceHeadCommit, packages: report.packages, sourceHashes: report.sourceHashes, cleanup: report.cleanup, residuals: report.residuals }, null, 2))}</pre></section>
</body></html>`;
fs.writeFileSync(path.join(OUT, "report.html"), html);

console.log(JSON.stringify({
  out: OUT,
  baselineCommit: report.baselineCommit,
  evidenceHeadCommit: report.evidenceHeadCommit,
  summary: report.summary,
  failed: report.checks.filter((entry) => !entry.pass).map((entry) => entry.name),
  cleanup: report.cleanup,
}, null, 2));
process.exit(report.summary.failed === 0 && report.summary.uncovered.length === 0 ? 0 : 1);
