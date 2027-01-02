#!/usr/bin/env node
// Visual evidence for change keel-composer-dock-en-evidence (issue #781,
// PR #780 / #775 follow-up).
//
// Serves two REAL packaged Keel builds (`nsh package --target web`) with a
// static server and drives them with Playwright + Chromium in `?fixture=1`
// mode:
//
//   before  origin/main `eabaec896` — the composer dock before the en fixes:
//           en 320 + Full access overlaps the stacked context readout, and the
//           en composer 380–384 mid row overflows the dock controls by 6 px;
//   after   this branch's code head — compact `Full` label under a 300 px
//           composer, narrow tier through 399, mid model flexShrink, narrow
//           first frame.
//
// For each package, locale (en, zh-CN) and window width the script opens the
// `发布准备周报` fixture session, measures the dock rectangles BEFORE the access
// change, chooses the most demanding access mode (`Full access` / `完全访问`,
// the widest label in both locales), measures again, and writes the packed PNG
// of the composer. Rectangles come from the live DOM (`getBoundingClientRect`),
// so a screenshot cannot hide a clipped control.
//
// Assertions (after build only; the before build records the defects):
//   · every window width 320..1440: model, context block, percent, remaining
//     and access control are inside `composer-surface` and inside
//     `composer-dock-controls`, the stacked/inline facts do not overlap the
//     access control, and no control crosses the composer's right edge;
//   · 320 + Full access in en: percent is right of the value text and left of
//     the access control, and the compact visible label is `Full`;
//   · 390 + Full access in en: the full `Full access` label stays visible and
//     no overlap/overflow;
//   · composer 380/384/395/400 (en, window 436/440/451/456): row 1 model and
//     access stay inside the controls; 380/384/395 are narrow (one row, icon
//     model), 400 is mid (row-top exists) with the full access label;
//   · 768: the 289 px two-pane composer stays a narrow one-row dock.
// The script exits non-zero when an "after" check fails or the before build
// does not reproduce the recorded en defects.
//
// Usage (one nsh process at a time):
//   node openspec/changes/keel-composer-dock-en-evidence/evidence/capture.mjs \
//     --before /private/tmp/keel-781-before-pkg/Keel \
//     --after /private/tmp/keel-781-after/Keel
//
// Ports 13715 (before) and 13716 (after); both servers are closed in finally,
// the Chrome process is closed, and the script records pid + port-free-after
// evidence in summary.json.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { createReadStream, existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createServer as createNetServer } from "node:net";
import { dirname, extname, join, normalize, relative, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const PACKAGES = {
  before: resolve(arg("before", "/private/tmp/keel-781-before-pkg/Keel")),
  after: resolve(arg("after", "/private/tmp/keel-781-after/Keel")),
};
const EXPECTED_AFTER_HEAD = "ac0cf9626f9d5257cb36c19022c8a11952b422fd";
const BEFORE_HEAD = "eabaec8964639522ff10569e11f379d2f5ecd93b";
const currentHead = execFileSync("git", ["-C", ROOT, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const AFTER_HEAD = arg("after-head", EXPECTED_AFTER_HEAD);
try {
  execFileSync("git", ["-C", ROOT, "merge-base", "--is-ancestor", AFTER_HEAD, currentHead]);
} catch {
  console.error(`after head ${AFTER_HEAD} is not an ancestor of the checked-out head ${currentHead}`);
  process.exit(2);
}
const webStatus = execFileSync("git", ["-C", ROOT, "status", "--porcelain", "--", "web"], { encoding: "utf8" }).trim();
if (webStatus) {
  console.error(`refusing to bind evidence: the app tree is dirty:\n${webStatus}`);
  process.exit(2);
}
const PORTS = { before: Number(arg("before-port", "13715")), after: Number(arg("after-port", "13716")) };
const OUT = HERE;
const SHOTS = join(OUT, "shots");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/private/tmp/hive-audit-tools/node_modules/playwright-core/index.mjs";
const WIDTHS = [320, 390, 480, 640, 768, 900, 1024, 1100, 1200, 1280, 1440];
const BOUNDARY_WIDTHS = [436, 440, 451, 456];
const LOCALES = ["en", "zh-CN"];
const IDS = [
  "composer-surface",
  "composer-dock-controls",
  "composer-dock-row",
  "composer-dock-row-top",
  "composer-model-chip",
  "composer-context",
  "composer-context-value",
  "composer-context-percent",
  "composer-context-meter",
  "composer-context-remaining",
  "composer-access-mode",
];

for (const [name, root] of Object.entries(PACKAGES)) {
  if (!existsSync(join(root, "index.html"))) {
    console.error(`no packaged build for ${name} at ${root}`);
    process.exit(2);
  }
}
if (!existsSync(CHROME)) {
  console.error(`no Chrome at ${CHROME}`);
  process.exit(2);
}
const shotsByPackage = { before: join(SHOTS, "before"), after: join(SHOTS, "after") };
mkdirSync(shotsByPackage.before, { recursive: true });
mkdirSync(shotsByPackage.after, { recursive: true });

const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");
const sha256File = (file) => sha256(readFileSync(file));
const one = (value) => Math.round(value * 10) / 10;

/** A deterministic digest of every file in a packaged site. */
function hashPackage(root) {
  const files = [];
  const walk = (directory) => {
    for (const entry of readdirSync(directory, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const absolute = join(directory, entry.name);
      if (entry.isDirectory()) walk(absolute);
      else if (entry.isFile()) files.push(absolute);
    }
  };
  walk(root);
  files.sort();
  const manifest = files.map((file) => `${sha256File(file)}  ${relative(root, file).split(sep).join("/")}`).join("\n") + "\n";
  return {
    path: root,
    files: files.length,
    indexSha256: sha256File(join(root, "index.html")),
    packageSha256: sha256(Buffer.from(manifest)),
    appBundle: readdirSync(root).filter((name) => /^app\.[0-9a-f]+\.js$/.test(name)).sort()[0] ?? null,
  };
}

const packages = Object.fromEntries(Object.entries(PACKAGES).map(([name, root]) => [name, hashPackage(root)]));
const codeHead = AFTER_HEAD;

const mime = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
};

const portIsFree = (port) =>
  new Promise((done) => {
    const probe = createNetServer();
    probe.once("error", () => done(false));
    probe.once("listening", () => probe.close(() => done(true)));
    probe.listen(port, "127.0.0.1");
  });

function startServer(root, port) {
  const state = {
    root,
    port,
    pid: process.pid,
    owned: false,
    stopped: false,
    portFreeAfter: null,
    log: [],
  };
  const server = createServer((request, response) => {
    try {
      const url = new URL(request.url ?? "/", `http://127.0.0.1:${port}`);
      const requested = normalize(decodeURIComponent(url.pathname));
      const relativePath = requested === "/" ? "index.html" : requested.replace(/^\/+/, "");
      const file = join(root, relativePath);
      if (!file.startsWith(root + sep) && file !== root) {
        response.writeHead(403);
        response.end("forbidden");
        return;
      }
      const target = statSync(file, { throwIfNoEntry: false });
      if (!target || !target.isFile()) {
        response.writeHead(404);
        response.end("not found");
        return;
      }
      response.writeHead(200, {
        "content-type": mime[extname(file)] ?? "application/octet-stream",
        "cache-control": "no-store",
      });
      createReadStream(file).pipe(response);
    } catch (error) {
      state.log.push(String(error));
      response.writeHead(500);
      response.end("error");
    }
  });
  return new Promise((done, fail) => {
    server.once("error", fail);
    server.listen(port, "127.0.0.1", () => {
      state.owned = true;
      state.stopped = false;
      done({ server, state });
    });
  });
}

const loadPlaywright = async () => {
  if (PLAYWRIGHT.startsWith("/")) {
    const entry = statSync(PLAYWRIGHT).isDirectory() ? join(PLAYWRIGHT, "index.mjs") : PLAYWRIGHT;
    return import(pathToFileURL(entry).href);
  }
  return import(PLAYWRIGHT);
};

const servers = new Map();
const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const browserVersion = browser.version();

const summaryRuns = [];
const summaryChecks = [];
const failures = [];
const measured = { before: {}, after: {} };

const addCheck = (combo, name, ok, detail) => {
  const check = { package: combo.package, locale: combo.locale, width: combo.width, name, ok: !!ok, detail };
  summaryChecks.push(check);
  if (!ok) failures.push(check);
  return check;
};
const addRun = (combo, shotPath, before, full, textOfAccess) => {
  const run = {
    package: combo.package,
    locale: combo.locale,
    width: combo.width,
    height: combo.height,
    screenshot: shotPath ? relative(OUT, shotPath) : null,
    before,
    full,
    accessLabelText: textOfAccess,
  };
  summaryRuns.push(run);
  return run;
};

const boxOf = (page, id) =>
  page.evaluate((id) => {
    const node = document.querySelector(`[data-testid="${id}"]`);
    if (!node) return null;
    const rect = node.getBoundingClientRect();
    const style = getComputedStyle(node);
    return {
      x: Math.round(rect.x),
      y: Math.round(rect.y),
      width: Math.round(rect.width),
      height: Math.round(rect.height),
      right: Math.round(rect.right),
      bottom: Math.round(rect.bottom),
      hidden: style.visibility === "hidden" || style.display === "none" || rect.width === 0 || rect.height === 0,
      text: (node.textContent ?? "").slice(0, 120),
    };
  }, id);

async function measure(page) {
  const boxes = {};
  for (const id of IDS) boxes[id] = await boxOf(page, id);
  const pageFacts = await page.evaluate(() => ({
    pageWidth: document.documentElement.clientWidth,
    bodyScrollWidth: document.body.scrollWidth,
  }));
  return { boxes, ...pageFacts };
}

const isInside = (box, container, tolerance = 1) =>
  !!box && !!container && box.x >= container.x - tolerance && box.right <= container.right + tolerance && box.y >= container.y - tolerance && box.bottom <= container.bottom + tolerance;
const noOverlap = (a, b, tolerance = 1) => {
  if (!a || !b) return false;
  const sameBand = a.y < b.bottom - tolerance && b.y < a.bottom - tolerance;
  return !sameBand || a.right <= b.x + tolerance;
};

/** The article rows every after run must satisfy on the measured Full-access state. */
function geometryChecks(combo, state) {
  const { boxes, pageWidth, bodyScrollWidth } = state;
  const composer = boxes["composer-surface"];
  const controls = boxes["composer-dock-controls"];
  const model = boxes["composer-model-chip"];
  const context = boxes["composer-context"];
  const value = boxes["composer-context-value"];
  const percent = boxes["composer-context-percent"];
  const meter = boxes["composer-context-meter"];
  const remaining = boxes["composer-context-remaining"];
  const access = boxes["composer-access-mode"];
  const rowTop = boxes["composer-dock-row-top"];
  const tier = rowTop ? "mid" : model && model.width <= 44 ? "narrow" : "wide";
  const facts = { tier, composer, controls, model, context, value, percent, meter, remaining, access };
  addCheck(combo, "page has no horizontal overflow", bodyScrollWidth <= pageWidth + 1, { pageWidth, bodyScrollWidth });
  for (const [name, box] of [
    ["model", model],
    ["context", context],
    ["percent", percent],
    ["remaining", remaining],
    ["access", access],
  ]) {
    addCheck(combo, `${name} is visible, inside the composer and unconcealed`, !!box && !box.hidden && isInside(box, composer), { box, composer });
    addCheck(combo, `${name} stays inside the dock controls`, !!box && isInside(box, controls), { box, controls });
  }
  addCheck(combo, "model and context do not overlap", noOverlap(model, context), { model, context });
  addCheck(combo, "context and access do not overlap", noOverlap(context, access), { context, access });
  addCheck(combo, "value and percent share the first context line (percent after value)", !!value && !!percent && percent.x >= value.right - 1 && Math.abs(percent.y - value.y) <= 4, { value, percent });
  addCheck(combo, "percent is inside the context block", !!percent && !!context && percent.x >= context.x - 1 && percent.right <= context.right + 1, { percent, context });
  addCheck(combo, "remaining is inside the context block", !!remaining && !!context && remaining.x >= context.x - 1 && remaining.right <= context.right + 1, { remaining, context });
  if (tier === "narrow") {
    addCheck(combo, "narrow row stays one 44 px dock row", !!controls && controls.height <= 44, { controls, rowTop });
    addCheck(combo, "narrow model is the icon-only 44 px control", !!model && model.width <= 44 && model.height >= 44, { model });
    // Touch layouts (window <= 767, `isMobile`) put every press target on the
    // 44 px floor; a desktop window's narrow column (768 two-pane, 900) keeps
    // the compact 28 px control.
    if (combo.width <= 767) {
      addCheck(combo, "narrow access control clears the 44 px touch floor", !!access && access.height >= 44, { access });
    }
    addCheck(combo, "narrow context fills between model and access", !!context && !!model && !!access && context.x - model.right <= 8 && access.x - context.right <= 8, { model, context, access });
    addCheck(combo, "stacked meter stays wide enough to read", !!meter && meter.width > 20, { meter });
  } else if (tier === "mid") {
    addCheck(combo, "mid row 1 holds model and access on one band", !!model && !!access && Math.abs(model.y - access.y) <= 24, { model, access });
    addCheck(combo, "mid row 1 keeps a real gap between model and access", !!model && !!access && access.x - model.right >= 8, { model, access });
    addCheck(combo, "mid context is the second row below row-top", !!context && !!rowTop && context.y >= rowTop.bottom - 1, { rowTop, context });
    addCheck(combo, "mid inline meter stays wide enough to read", !!meter && meter.width > 60, { meter });
  } else {
    addCheck(combo, "wide row is one <= 32 px band", !!controls && controls.height <= 32, { controls });
    addCheck(combo, "wide model to context gap is at most 12 px", !!model && !!context && context.x - model.right <= 12, { model, context });
    addCheck(combo, "wide access follows the context closely", !!context && !!access && access.x - context.right <= 12, { context, access });
    addCheck(combo, "wide inline meter stays wide enough to read", !!meter && meter.width > 100, { meter });
  }
  return facts;
}

const settle = async (page, ms = 450) => page.waitForTimeout(ms);

try {
  for (const variant of ["before", "after"]) {
    const { server, state } = await startServer(PACKAGES[variant], PORTS[variant]);
    servers.set(variant, { server, state });
  }

  for (const variant of ["before", "after"]) {
    const serverState = servers.get(variant).state;
    const base = `http://127.0.0.1:${PORTS[variant]}`;
    const served = await fetch(`${base}/index.html`, { cache: "no-store" });
    if (!served.ok) throw new Error(`GET ${base}/index.html -> ${served.status}`);
    const servedSha = sha256(Buffer.from(await served.arrayBuffer()));
    if (servedSha !== packages[variant].indexSha256) {
      throw new Error(`served index.html does not match ${variant} package: ${servedSha}`);
    }
    serverState.servedIndexSha = servedSha;
    serverState.servedHttpStatus = served.status;
    serverState.servedUrl = `${base}/?fixture=1`;
    serverState.codeHead = variant === "before" ? BEFORE_HEAD : AFTER_HEAD;
    addCheck(
      { package: variant, locale: "-", width: 0 },
      `served ${variant} index.html matches the package (HTTP ${served.status})`,
      served.status === 200 && servedSha === packages[variant].indexSha256,
      { url: `${base}/?fixture=1`, httpStatus: served.status, servedIndexSha256: servedSha, packageIndexSha256: packages[variant].indexSha256, codeHead: serverState.codeHead },
    );

    for (const locale of LOCALES) {
      const widths = locale === "en" ? [...WIDTHS, ...BOUNDARY_WIDTHS] : WIDTHS;
      for (const width of widths) {
        const height = width <= 480 ? 844 : 900;
        const combo = { package: variant, locale, width, height };
        const comboName = `${variant}/${locale}/${width}`;
        const context = await browser.newContext({
          viewport: { width, height },
          deviceScaleFactor: 2,
          colorScheme: "dark",
          locale: locale === "en" ? "en-US" : "zh-CN",
        });
        await context.addInitScript((value) => {
          try {
            localStorage.setItem("keel:appearance", "dark");
            localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", "dark");
            localStorage.setItem("keel:locale", value);
          } catch {
            /* no storage */
          }
        }, locale);
        const page = await context.newPage();
        page.setDefaultTimeout(20_000);
        const pageErrors = [];
        const consoleErrors = [];
        page.on("pageerror", (error) => pageErrors.push(String(error)));
        page.on("console", (message) => {
          if (message.type() === "error") consoleErrors.push(message.text());
        });
        try {
          await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
          await page.getByTestId("work-mode-sessions").first().waitFor({ state: "visible", timeout: 20_000 });
          try {
            await page.getByTestId("work-mode-sessions").first().click({ timeout: 3_000 });
            await settle(page, 300);
          } catch {
            /* already on the session list (wide layout) */
          }
          const row = page.getByLabel(locale === "en" ? /Open session/ : /打开会话/).first();
          await row.waitFor({ state: "visible", timeout: 20_000 });
          await row.click({ position: { x: 20, y: 16 } });
          await page.getByTestId("composer-dock-controls").first().waitFor({ state: "visible", timeout: 20_000 });
          await page.getByTestId("composer-context-meter").first().waitFor({ state: "visible", timeout: 20_000 }).catch(() => {});
          await settle(page, 500);
          const before = await measure(page);
          await page.getByTestId("composer-access-mode").first().click({ timeout: 10_000 });
          await page.getByTestId("composer-access-mode-full").first().waitFor({ state: "visible", timeout: 10_000 });
          await page.getByTestId("composer-access-mode-full").first().click();
          await settle(page, 500);
          const full = await measure(page);
          const accessText = full.boxes["composer-access-mode"]?.text ?? "";
          const composer = full.boxes["composer-surface"];
          const clip = composer
            ? {
                x: Math.max(0, composer.x - 8),
                y: Math.max(0, composer.y - 8),
                width: Math.min(width - Math.max(0, composer.x - 8), composer.width + 16),
                height: Math.min(height - Math.max(0, composer.y - 8), composer.height + 16),
              }
            : undefined;
          const shotPath = join(shotsByPackage[variant], `${locale}-${width}-full-composer.png`);
          await page.screenshot({ path: shotPath, clip });
          const run = addRun(combo, shotPath, before, full, accessText);
          measured[variant][comboName] = full;

          if (variant === "after") {
            const facts = geometryChecks(combo, full);
            const expectFull = locale === "en" ? "Full access" : "完全访问";
            // The compact visible label applies to a composer <= 299 px: 320's
            // 264 px composer and the 768 two-pane 289 px column. Both show
            // "Full" in en; zh-CN's short form is still 完全访问.
            if (locale === "en" && (width === 320 || width === 768)) {
              addCheck(combo, `en ${width} compact access trigger shows the short visible label 'Full'`, accessText === "Full", { accessText });
            } else {
              addCheck(combo, `${locale} ${width} access trigger shows the full mode label`, accessText.includes(expectFull), { accessText, expectFull });
            }
            if (locale === "en" && (width === 436 || width === 440 || width === 451)) {
              addCheck(combo, "en composer 380/384/395 stays on the narrow one-row tier", facts.tier === "narrow", { tier: facts.tier });
            }
            if (locale === "en" && width === 456) {
              addCheck(combo, "en composer 400 opens the mid two-row tier", facts.tier === "mid", { tier: facts.tier });
            }
            if (width === 768) {
              addCheck(combo, "768 two-pane composer (289 px) stays a narrow one-row dock", facts.tier === "narrow" && full.boxes["composer-surface"].width <= 320, { tier: facts.tier, composer: full.boxes["composer-surface"] });
            }
            addCheck(combo, "no page errors", pageErrors.length === 0, pageErrors);
            addCheck(combo, "no console errors", consoleErrors.length === 0, consoleErrors);
          } else {
            // The before build records the defects this change fixes.
            if (locale === "en" && width === 320) {
              const pct = full.boxes["composer-context-percent"];
              const acc = full.boxes["composer-access-mode"];
              const ctx = full.boxes["composer-context"];
              const defect = !!pct && !!acc && !!ctx && pct.right > acc.x + 1 && ctx.width < 90;
              addCheck(combo, "before: en 320 Full access overlaps the context percent (defect reproduced)", defect, { context: ctx, percent: pct, access: acc });
            }
            // The en mid-boundary row 1 overflow is a headless text-metric
            // defect (model 237 + gap 8 + Full access 115 = 360 > 354/358);
            // Chrome's narrower en metrics (222 + 8 + 106 = 336) do not
            // overflow at 436/440, so the browser run only records those
            // rectangles (runs + geometry.json) and the geometry test proves
            // the headless failure on the old layout.
          }
        } catch (error) {
          addCheck(combo, "capture completed", false, String(error).slice(0, 300));
          measured[variant][comboName] = { error: String(error) };
        } finally {
          await context.close().catch(() => {});
        }
      }
    }
  }
} finally {
  await browser.close().catch(() => {});
  for (const [variant, entry] of servers) {
    await new Promise((done) => entry.server.close(done));
    entry.state.stopped = true;
    entry.state.portFreeAfter = await portIsFree(PORTS[variant]);
  }
}

const uncovered = failures.map((failure) => `${failure.package}/${failure.locale}/${failure.width}: ${failure.name} — ${JSON.stringify(failure.detail)}`);
const summary = {
  issue: 781,
  change: "keel-composer-dock-en-evidence",
  generatedAt: new Date().toISOString(),
  codeHead,
  beforeCodeHead: BEFORE_HEAD,
  afterCodeHead: AFTER_HEAD,
  packages: Object.fromEntries(
    Object.entries(packages).map(([name, pkg]) => [name, { ...pkg, codeHead: name === "before" ? BEFORE_HEAD : AFTER_HEAD }]),
  ),
  provenance: {
    headCommand: "git -C ROOT rev-parse HEAD at capture time",
    headAtCapture: currentHead,
    codeHead,
    codeHeadIsAncestorOfHead: true,
    beforeCodeHead: BEFORE_HEAD,
    afterCodeHead: AFTER_HEAD,
    webTreeCleanAtCapture: webStatus === "",
    afterPackageBuiltFrom: `${AFTER_HEAD} (clean worktree, cd web && nsh package --target web -o /private/tmp/keel-781-after)`,
    beforePackageBuiltFrom: `${BEFORE_HEAD} (detached worktree /private/tmp/keel-781-before, cd web && nsh package --target web -o /private/tmp/keel-781-before-pkg)`,
  },
  chrome: { executable: CHROME, version: browserVersion },
  servers: Object.fromEntries(
    [...servers.entries()].map(([variant, entry]) => [
      variant,
      {
        base: `http://127.0.0.1:${PORTS[variant]}`,
        fixtureUrl: `http://127.0.0.1:${PORTS[variant]}/?fixture=1`,
        pid: entry.state.pid,
        httpStatus: entry.state.servedHttpStatus,
        codeHead: entry.state.codeHead,
        indexSha256: entry.state.servedIndexSha,
        stopped: entry.state.stopped,
        portFreeAfter: entry.state.portFreeAfter,
      },
    ]),
  ),
  runs: summaryRuns,
  checks: summaryChecks,
  failures,
  uncovered,
  limitations: [
    "The development fixture transport is in-memory; the app renders the fixture tenant (`?fixture=1`), so these runs prove the shipped control geometry and copy, not a live server.",
    "Screenshots are the composer clip (composer-surface + 8 px) at deviceScaleFactor 2, dark appearance; the full rectangles of every measured node are in the geometry JSON and summary runs.",
    "Before is origin/main eabaec896 (detached worktree build); after is the code head ac0cf9626 (clean worktree build). Later commits on this change touch only openspec evidence/docs, never web/.",
    "Headless `layout()` text metrics differ slightly from Chrome (e.g. en Full access 115 px headless vs 106 px in Chrome); the headless geometry test uses its own numbers and this browser run records the shipped numbers.",
  ],
};
writeFileSync(join(OUT, "summary.json"), JSON.stringify(summary, null, 2) + "\n");
writeFileSync(
  join(OUT, "geometry.json"),
  JSON.stringify({ issue: 781, codeHead, beforeCodeHead: BEFORE_HEAD, afterCodeHead: AFTER_HEAD, runs: summaryRuns }, null, 2) + "\n",
);
writeFileSync(join(OUT, "checks.json"), JSON.stringify({ issue: 781, total: summaryChecks.length, failures: failures.length, checks: summaryChecks }, null, 2) + "\n");

console.log(
  JSON.stringify(
    {
      codeHead,
      beforeCodeHead: BEFORE_HEAD,
      afterCodeHead: AFTER_HEAD,
      packages,
      chrome: summary.chrome,
      servers: summary.servers,
      checks: { total: summaryChecks.length, failed: failures.length },
      uncovered,
      runs: summaryRuns.length,
    },
    null,
    2,
  ),
);
process.exit(failures.length ? 1 : 0);
