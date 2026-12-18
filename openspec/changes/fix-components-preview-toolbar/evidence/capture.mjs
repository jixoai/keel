#!/usr/bin/env node
// Evidence capture for fix-components-preview-toolbar (issue #466, follow-up
// of #461/#463/#433).
//
// Packages the standalone `web/kit` ComponentsPreview app twice — before
// (`fbb9dc1a` plus a demo-only commit that adds the same `标尺` tool to the
// Toolbar compose) and after (this branch's code head) — and captures the
// Toolbar entry at 1280x800 and 390x844 in dark and light. The after build
// must prove both P1 fixes; the before build must actually fail the two
// regression checks (red path), so a green report cannot come from a no-op.
//
// Usage:
//   cd web/kit && nsh package --target web -o /tmp/keel-466-before
//   cd web/kit && nsh package --target web -o /tmp/keel-466-after
//   node openspec/changes/fix-components-preview-toolbar/evidence/capture.mjs \
//     --before /tmp/keel-466-before/KitGallery \
//     --after /tmp/keel-466-after/KitGallery \
//     --before-worktree /tmp/keel-466-before-src \
//     --run-id 20261217-fix-466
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
const CHANGE = "openspec/changes/fix-components-preview-toolbar";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const BEFORE_DIST = path.resolve(arg("before", "/tmp/keel-466-before/KitGallery"));
const AFTER_DIST = path.resolve(arg("after", "/tmp/keel-466-after/KitGallery"));
const BEFORE_WORKTREE = path.resolve(arg("before-worktree", "/tmp/keel-466-before-src"));
const RUN_ID = arg("run-id", "20261217-fix-466");
for (const dir of [BEFORE_DIST, AFTER_DIST]) {
  if (!fs.existsSync(path.join(dir, "index.html"))) {
    console.error(`missing packaged preview index.html: ${dir}`);
    process.exit(2);
  }
}
const OUT = path.join(HERE, RUN_ID);
fs.rmSync(OUT, { recursive: true, force: true });
for (const pkg of ["before", "after"]) fs.mkdirSync(path.join(OUT, pkg, "screenshots"), { recursive: true });

const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const git = (cwd, cmdArgs) => execFileSync("git", ["-C", cwd, ...cmdArgs], { encoding: "utf8" }).trim();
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
  "web/src/ui/kit/components/styles.tsx",
  "web/src/ui/kit/components/touch-target.ts",
  "web/src/ui/kit/components/button.tsx",
  "web/src/ui/kit/components/toggle.tsx",
  "web/kit/kit-manifest.tsx",
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/kit-registry.generated.tsx",
  "web/src/ui/kit/components/harness-toolbar-followup.tsx",
  "web/src/ui/kit/components/toolbar-followup.test.tsx",
  "openspec/changes/fix-components-preview-toolbar/proposal.md",
  "openspec/changes/fix-components-preview-toolbar/design.md",
  "openspec/changes/fix-components-preview-toolbar/specs/ui-kit/spec.md",
];

const SOURCE_DIRTY = execFileSync("git", [
  "-C", ROOT, "status", "--porcelain", "--untracked-files=all", "--",
  ".", `:(exclude)${CHANGE}/evidence`,
], { encoding: "utf8" }).trim().length > 0;

// The before side is the baseline plus one demo-only commit. Verify that
// commit really only touched the Toolbar demo, and record its patch hash.
const beforeCommit = git(BEFORE_WORKTREE, ["rev-parse", "HEAD"]);
const beforeBase = git(BEFORE_WORKTREE, ["rev-parse", "HEAD^"]);
const beforeCommitFiles = git(BEFORE_WORKTREE, ["diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"]).split("\n").filter(Boolean);
if (beforeCommitFiles.length !== 1 || beforeCommitFiles[0] !== "web/kit/kit-manifest.tsx") {
  console.error(`before worktree HEAD must change only web/kit/kit-manifest.tsx, got: ${beforeCommitFiles.join(", ")}`);
  process.exit(2);
}
const beforePatch = execFileSync("git", ["-C", BEFORE_WORKTREE, "diff", "HEAD^", "HEAD", "--", "web/kit/kit-manifest.tsx"], { encoding: "utf8" });
const beforeSourceHashes = Object.fromEntries(
  ["web/src/ui/kit/components/toolbar.tsx", "web/src/ui/kit/components/styles.tsx", "web/src/ui/kit/components/button.tsx", "web/src/ui/kit/components/toggle.tsx", "web/kit/kit-manifest.tsx"]
    .map((file) => [file, shaFile(path.join(BEFORE_WORKTREE, file))]),
);

// The supported matrix this run must prove. A combination the manifest stops
// rendering (or a state it stops supporting) fails its checks and is counted
// in `uncovered`, so a shrunken matrix cannot silently pass.
const VARIANTS = ["horizontal", "vertical", "folded"];
const STATES = ["default", "disabled", "empty"];
const VIEWPORTS = [{ name: "1280x800", width: 1280, height: 800 }, { name: "390x844", width: 390, height: 844 }];
const THEMES = ["dark", "light"];
const COMBOS = VARIANTS.length * STATES.length;
const EXPECTED_SHOTS = COMBOS * VIEWPORTS.length * THEMES.length;
const PACKAGES = ["before", "after"];
const FOLDED_TOOLS = ["加粗", "斜体", "撤销", "重做"];
const comboKey = (viewport, theme, variant, state) => `${viewport.name}-${theme}-${variant}-${state}`;

const EXPECTED_CHECKS = [];
for (const pkg of PACKAGES) {
  for (const viewport of VIEWPORTS) for (const theme of THEMES) for (const variant of VARIANTS) for (const state of STATES) {
    const key = comboKey(viewport, theme, variant, state);
    EXPECTED_CHECKS.push(
      `${pkg} ${key}: renders ComponentsPreview scenario`,
      `${pkg} ${key}: no horizontal overflow`,
      `${pkg} ${key}: theme ink ${theme}`,
      `${pkg} ${key}: 0 console/page/HTTP errors`,
      `${pkg} ${key}: toolbar role and geometry`,
    );
  }
  for (const viewport of VIEWPORTS) for (const variant of VARIANTS) for (const state of STATES) {
    EXPECTED_CHECKS.push(`theme: ${pkg} screenshot SHA differs for ${viewport.name}-${variant}-${state}`);
  }
}
for (const viewport of VIEWPORTS) for (const theme of THEMES) {
  const key = comboKey(viewport, theme, "folded", "default");
  EXPECTED_CHECKS.push(`after ${key}: no-menu tool stays on the folded bar`, `after ${key}: overflow menu keeps every folded tool`);
}
for (const pkg of PACKAGES) for (const viewport of VIEWPORTS) for (const theme of THEMES) {
  const key = comboKey(viewport, theme, "folded", "default");
  EXPECTED_CHECKS.push(`${pkg} ${key}: every folded tool keeps a menu row`, `${pkg} ${key}: folded-menu probe has 0 errors`);
}
for (const theme of THEMES) {
  for (const variant of ["horizontal", "vertical", "folded"]) {
    const key = comboKey(VIEWPORTS[1], theme, variant, "default");
    EXPECTED_CHECKS.push(`after ${key}: trigger >= 44x44`, `after ${key}: tool box >= 44x44`, `after ${key}: tool control >= 44x44`);
  }
  for (const variant of ["horizontal", "vertical"]) {
    EXPECTED_CHECKS.push(`after 1280x800-${theme}-${variant}-default: pointer trigger stays 28`);
  }
}
// Red path: the two defects must be observable on the before build.
for (const viewport of VIEWPORTS) for (const theme of THEMES) {
  const key = comboKey(viewport, theme, "folded", "default");
  EXPECTED_CHECKS.push(`red ${key}: before swallows the no-menu tool`);
}
for (const theme of THEMES) {
  for (const variant of ["horizontal", "vertical", "folded"]) {
    const key = comboKey(VIEWPORTS[1], theme, variant, "default");
    EXPECTED_CHECKS.push(`red ${key}: before trigger is below 44x44`, `red ${key}: before tool box is below 44x44`);
  }
}
EXPECTED_CHECKS.push(
  "interaction after: folded menu is complete and a row selects",
  "interaction after: 390 no-menu tool presses",
  "red interaction: before folded bar has no no-menu tool",
);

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
const makeServer = (dist) => createServer((req, res) => {
  try {
    const pathname = decodeURIComponent(new URL(req.url, "http://local").pathname);
    const rel = pathname === "/" ? "index.html" : pathname.replace(/^\//, "");
    const file = path.join(dist, rel);
    if (!file.startsWith(dist + path.sep) && file !== path.join(dist, "index.html")) throw new Error("path");
    const target = fs.existsSync(file) && fs.statSync(file).isFile() ? file : path.join(dist, "index.html");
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

const report = {
  schemaVersion: 1,
  issue: "jixoai/keel#466",
  refs: ["jixoai/keel#461", "jixoai/keel#463", "jixoai/keel#433"],
  change: "fix-components-preview-toolbar",
  runId: RUN_ID,
  generatedAt: new Date().toISOString(),
  sourceCommit: git(ROOT, ["rev-parse", "HEAD"]),
  sourceDirty: SOURCE_DIRTY,
  sourceHashes: Object.fromEntries(SOURCE_FILES.map((file) => [file, shaFile(path.join(ROOT, file))])),
  before: {
    sourceCommit: beforeCommit,
    sourceBase: beforeBase,
    demoPatchSha256: sha256(beforePatch),
    demoPatchFile: "web/kit/kit-manifest.tsx",
    sourceHashes: beforeSourceHashes,
    package: { path: BEFORE_DIST, indexSha256: shaFile(path.join(BEFORE_DIST, "index.html")), packageSha256: dirHash(BEFORE_DIST) },
  },
  after: {
    package: { path: AFTER_DIST, indexSha256: shaFile(path.join(AFTER_DIST, "index.html")), packageSha256: dirHash(AFTER_DIST) },
  },
  viewports: VIEWPORTS,
  themes: THEMES,
  variants: VARIANTS,
  states: STATES,
  checks: [],
  redChecks: [],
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
/** A red check records how the before build failed: `size` means a box was
 * measured (the asserted width/height), `absence` means the element or label
 * was missing, so no size could be read. Keeping the two apart stops a
 * swallowed element from counting as a measured defect. */
const redCheck = (name, pass, detail, basis = "size") => {
  report.redChecks.push({ name, pass: Boolean(pass), detail, basis, measured: basis === "size" });
  if (!pass) console.error("FAIL (red path)", name, detail);
};
const esc = (value) => String(value).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
const rgbBrightness = (color) => {
  const match = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color || "");
  if (!match) return null;
  return Math.round((Number(match[1]) + Number(match[2]) + Number(match[3])) / 3);
};

const collect = (page) => ({
  errors: [],
  attach() {
    page.on("console", (message) => { if (message.type() === "error") this.errors.push(`console: ${message.text()}`); });
    page.on("pageerror", (error) => this.errors.push(`pageerror: ${error.message}`));
    page.on("response", (response) => { if (response.status() >= 400) this.errors.push(`http ${response.status()} ${response.url()}`); });
  },
});

const probe = async (page, { entry, variant, state }) => page.evaluate(({ entryId, variantId, stateId }) => {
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
  const buttons = toolbar ? [...toolbar.querySelectorAll('[role="button"]')] : [];
  const button = (label) => buttons.find((node) => node.getAttribute("aria-label") === label) ?? null;
  const box = (selector) => rectOf(document.querySelector(selector));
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
      ? {
          count: document.querySelectorAll('[role="toolbar"]').length,
          rect: rectOf(toolbar),
          labels: buttons.map((node) => node.getAttribute("aria-label")).filter(Boolean),
          disabled: buttons.map((node) => node.getAttribute("aria-disabled") === "true" || node.hasAttribute("disabled")),
        }
      : null,
    toolBox: box('[data-testid="toolbar-ruler-item"]'),
    toolControl: box('[data-testid="toolbar-ruler"]'),
    trigger: box('[data-testid="toolbar-overflow"]'),
    boldBox: box('[data-testid="toolbar-bold-item"]'),
    boldControl: box('[data-testid="toolbar-bold"]'),
  };
}, { entryId: entry, variantId: variant, stateId: state });

const menuRows = async (page) => page.evaluate(() => ({
  rows: [...document.querySelectorAll('[role="menuitem"]')].map((node) => (node.textContent || "").trim()),
  labels: [...document.querySelectorAll('[role="menuitem"]')].map((node) => node.getAttribute("aria-label") ?? (node.textContent || "").trim()),
  menus: document.querySelectorAll('[role="menu"]').length,
}));

const openOverflow = async (page) => {
  const trigger = page.locator('[role="toolbar"] [role="button"][aria-label="更多操作"]').first();
  await trigger.click();
  await page.waitForTimeout(300);
};

const capturePackage = async (browser, pkg, dist) => {
  const server = makeServer(dist);
  const port = await listenOnFreePort(server);
  const base = `http://127.0.0.1:${port}/`;
  const pkgOut = path.join(OUT, pkg);
  const results = { shots: [], interactions: {}, cleanup: {} };
  try {
    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        for (const variant of VARIANTS) {
          for (const state of STATES) {
            const key = comboKey(viewport, theme, variant, state);
            const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
            const page = await context.newPage();
            const errors = collect(page);
            errors.attach();
            const url = `${base}?entry=Toolbar&state=${encodeURIComponent(state)}&variant=${encodeURIComponent(variant)}&theme=${theme}`;
            let data = null;
            try {
              await page.goto(url, { waitUntil: "networkidle", timeout: 30000 });
              await page.waitForTimeout(500);
              data = await probe(page, { entry: "Toolbar", variant, state });
            } catch (error) {
              data = { error: String(error) };
            }
            const shotRel = `${pkg}/screenshots/${key}.png`;
            if (data && !data.error) await page.screenshot({ path: path.join(OUT, shotRel) });
            results.shots.push({ key, package: pkg, variant, state, viewport: viewport.name, theme, url, shot: data && !data.error ? shotRel : null, probe: data });
            const prefix = `${pkg} ${key}`;
            const debug = data?.error ?? data?.textHead?.slice(0, 120) ?? "no probe";
            check(`${prefix}: renders ComponentsPreview scenario`, Boolean(data && data.hasTitle && data.hasScenario && !data.missing && !data.missingChild), debug);
            if (data && !data.error) {
              check(`${prefix}: no horizontal overflow`, data.scrollWidth <= data.innerWidth + 2, `scrollWidth=${data.scrollWidth} innerWidth=${data.innerWidth}`);
              const brightness = rgbBrightness(data.titleColor);
              check(`${prefix}: theme ink ${theme}`, brightness !== null && (theme === "dark" ? brightness > 150 : brightness < 120), `titleColor=${data.titleColor} brightness=${brightness}`);
              const toolbar = data.toolbar;
              const geometry = Boolean(toolbar && toolbar.count === 1 && toolbar.rect && toolbar.rect.width > 0 && toolbar.rect.height > 0 && toolbar.rect.x >= 0 && toolbar.rect.x + toolbar.rect.width <= data.innerWidth + 1);
              if (state === "empty") {
                check(`${prefix}: toolbar role and geometry`, geometry && toolbar.labels.length === 0, JSON.stringify({ geometry, labels: toolbar?.labels }));
              } else {
                check(`${prefix}: toolbar role and geometry`, geometry && toolbar.labels.length > 0, JSON.stringify({ geometry, labels: toolbar?.labels }));
              }
            }
            check(`${prefix}: 0 console/page/HTTP errors`, errors.errors.length === 0, errors.errors.join(" | "));
            if (errors.errors.length) report.errors.push({ key: `${pkg} ${key}`, errors: errors.errors });
            await context.close();
          }
        }
      }
    }

    // Per-scenario menu completeness: any folded tool that carries a menu row
    // must be reachable in the overflow, for every variant/viewport/theme/
    // state that lost labels. The no-menu demo tool is intentionally absent
    // from the menu; the red checks record whether the before build also lost
    // it from the bar.
    for (const shot of results.shots) {
      // A disabled bar rejects the trigger press, so its overflow cannot be
      // opened to inspect the rows; the disabled contract is covered by the
      // TUI test instead.
      if (!shot.probe || shot.probe.error || shot.state !== "default") continue;
      const missing = FOLDED_TOOLS.filter((label) => !shot.probe.toolbar?.labels.includes(label));
      if (missing.length === 0) continue;
      const context = await browser.newContext({ viewport: { width: VIEWPORTS.find((item) => item.name === shot.viewport).width, height: VIEWPORTS.find((item) => item.name === shot.viewport).height }, deviceScaleFactor: 1, colorScheme: shot.theme });
      const page = await context.newPage();
      const errors = collect(page);
      errors.attach();
      try {
        await page.goto(shot.url, { waitUntil: "networkidle", timeout: 30000 });
        await page.waitForTimeout(400);
        await openOverflow(page);
        const menu = await menuRows(page);
        shot.menu = menu;
        const complete = missing.every((label) => menu.labels.includes(label));
        check(`${shot.package} ${shot.key}: every folded tool keeps a menu row`, complete, JSON.stringify({ missing, rows: menu.labels }));
      } catch (error) {
        check(`${shot.package} ${shot.key}: every folded tool keeps a menu row`, false, String(error));
      } finally {
        check(`${shot.package} ${shot.key}: folded-menu probe has 0 errors`, errors.errors.length === 0, errors.errors.join(" | "));
        await context.close();
      }
    }

    // After-side contract at the folded default scenario.
    if (pkg === "after") {
      for (const viewport of VIEWPORTS) for (const theme of THEMES) {
        const key = comboKey(viewport, theme, "folded", "default");
        const shot = results.shots.find((item) => item.key === key);
        const labels = shot?.probe?.toolbar?.labels ?? [];
        const wanted = ["标尺", "更多操作"];
        const foldedAway = FOLDED_TOOLS.every((label) => !labels.includes(label));
        check(`after ${key}: no-menu tool stays on the folded bar`, wanted.every((label) => labels.includes(label)) && foldedAway, JSON.stringify({ labels }));
        check(`after ${key}: overflow menu keeps every folded tool`, FOLDED_TOOLS.every((label) => shot?.menu?.labels.includes(label)) && shot?.menu?.labels.includes("清空格式"), JSON.stringify(shot?.menu));
      }

      // 390 touch geometry and pointer geometry, per variant/theme.
      for (const theme of THEMES) {
        for (const variant of ["horizontal", "vertical", "folded"]) {
          const key = comboKey(VIEWPORTS[1], theme, variant, "default");
          const shot = results.shots.find((item) => item.key === key);
          const p = shot?.probe ?? {};
          const trigger = p.trigger;
          const toolBox = p.toolBox;
          const toolControl = p.toolControl;
          check(`after ${key}: trigger >= 44x44`, trigger && trigger.width >= 44 && trigger.height >= 44, JSON.stringify(trigger));
          check(`after ${key}: tool box >= 44x44`, toolBox && toolBox.width >= 44 && toolBox.height >= 44, JSON.stringify(toolBox));
          check(`after ${key}: tool control >= 44x44`, toolControl && toolControl.width >= 44 && toolControl.height >= 44, JSON.stringify(toolControl));
        }
        for (const variant of ["horizontal", "vertical"]) {
          const key = `1280x800-${theme}-${variant}-default`;
          const shot = results.shots.find((item) => item.key === key);
          const trigger = shot?.probe?.trigger;
          check(`after ${key}: pointer trigger stays 28`, trigger && trigger.width === 28 && trigger.height === 28, JSON.stringify(trigger));
        }
      }
    }

    // Interaction evidence: folded menu completeness and selection, and the
    // 390 no-menu tool actually presses.
    {
      const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, colorScheme: "dark" });
      const page = await context.newPage();
      const errors = collect(page);
      errors.attach();
      await page.goto(`${base}?entry=Toolbar&state=default&variant=folded&theme=dark`, { waitUntil: "networkidle" });
      await page.waitForTimeout(500);
      const labels = await page.evaluate(() => [...document.querySelectorAll('[role="toolbar"] [role="button"]')].map((node) => node.getAttribute("aria-label")).filter(Boolean));
      let rows = null;
      if (labels.includes("更多操作")) {
        await openOverflow(page);
        rows = await menuRows(page);
        if (rows.labels.includes("撤销")) {
          await page.getByRole("menuitem", { name: "撤销" }).click();
          await page.waitForTimeout(200);
        }
      }
      const menusAfter = await page.evaluate(() => document.querySelectorAll('[role="menu"]').length);
      results.interactions.folded = { labels, rows, menuClosedAfterSelect: menusAfter === 0, errors: errors.errors };
      if (pkg === "after") {
        check("interaction after: folded menu is complete and a row selects", labels.includes("标尺") && FOLDED_TOOLS.every((label) => rows?.labels.includes(label)) && rows?.labels.includes("清空格式") && menusAfter === 0, JSON.stringify(results.interactions.folded));
      }
      if (pkg === "before") {
        redCheck("red interaction: before folded bar has no no-menu tool", !labels.includes("标尺") && !rows?.labels.includes("标尺"), JSON.stringify({ labels, rows: rows?.labels }), "absence");
      }
      check(`${pkg} interaction: folded interaction has 0 errors`, errors.errors.length === 0, errors.errors.join(" | "));
      await context.close();
    }
    {
      const context = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1, colorScheme: "dark" });
      const page = await context.newPage();
      const errors = collect(page);
      errors.attach();
      await page.goto(`${base}?entry=Toolbar&state=default&variant=horizontal&theme=dark`, { waitUntil: "networkidle" });
      await page.waitForTimeout(400);
      const before = await page.evaluate(() => {
        const button = document.querySelector('[role="toolbar"] [role="button"][aria-label="标尺"]');
        const rect = button ? button.getBoundingClientRect() : null;
        return { present: Boolean(button), pressed: button?.getAttribute("aria-pressed") ?? null, rect: rect ? { width: Math.round(rect.width), height: Math.round(rect.height) } : null };
      });
      if (before.present) {
        await page.locator('[role="toolbar"] [role="button"][aria-label="标尺"]').first().click();
        await page.waitForTimeout(150);
      }
      const after = await page.evaluate(() => {
        const button = document.querySelector('[role="toolbar"] [role="button"][aria-label="标尺"]');
        return { present: Boolean(button), pressed: button?.getAttribute("aria-pressed") ?? null };
      });
      results.interactions.phone = { before, after, errors: errors.errors };
      if (pkg === "after") {
        check("interaction after: 390 no-menu tool presses", before.present && before.pressed === "false" && after.pressed === "true", JSON.stringify(results.interactions.phone));
      }
      check(`${pkg} interaction: 390 interaction has 0 errors`, errors.errors.length === 0, errors.errors.join(" | "));
      await context.close();
    }

    for (const viewport of VIEWPORTS) for (const variant of VARIANTS) for (const state of STATES) {
      const baseKey = `${viewport.name}-${variant}-${state}`;
      const darkShot = results.shots.find((shot) => shot.theme === "dark" && shot.viewport === viewport.name && shot.variant === variant && shot.state === state);
      const lightShot = results.shots.find((shot) => shot.theme === "light" && shot.viewport === viewport.name && shot.variant === variant && shot.state === state);
      const name = `theme: ${pkg} screenshot SHA differs for ${baseKey}`;
      if (!darkShot?.shot || !lightShot?.shot) check(name, false, "one theme's screenshot is missing");
      else {
        const darkSha = shaFile(path.join(OUT, darkShot.shot));
        const lightSha = shaFile(path.join(OUT, lightShot.shot));
        check(name, darkSha !== lightSha, `dark=${darkSha.slice(0, 12)} light=${lightSha.slice(0, 12)}`);
      }
    }
  } finally {
    await new Promise((resolve) => server.close(resolve));
    const free = await new Promise((resolve) => {
      const probeServer = net.createServer();
      probeServer.once("error", () => resolve(false));
      probeServer.listen(port, "127.0.0.1", () => probeServer.close(() => resolve(true)));
    });
    results.cleanup = { serverClosed: true, port, portFreeAfter: free };
    report.cleanup[pkg] = results.cleanup;
  }
  return results;
};

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
try {
  const before = await capturePackage(browser, "before", BEFORE_DIST);
  const after = await capturePackage(browser, "after", AFTER_DIST);
  report.shots = [...before.shots, ...after.shots];
  report.interactions = { before: before.interactions, after: after.interactions };

  // Red path: the before build must show the two defects at the same
  // scenarios the after build fixes.
  for (const viewport of VIEWPORTS) for (const theme of THEMES) {
    const key = comboKey(viewport, theme, "folded", "default");
    const shot = before.shots.find((item) => item.key === key);
    const labels = shot?.probe?.toolbar?.labels ?? [];
    redCheck(`red ${key}: before swallows the no-menu tool`, Boolean(shot?.probe) && !labels.includes("标尺"), JSON.stringify({ labels }), "absence");
  }
  for (const theme of THEMES) {
    for (const variant of ["horizontal", "vertical", "folded"]) {
      const key = comboKey(VIEWPORTS[1], theme, variant, "default");
      const shot = before.shots.find((item) => item.key === key);
      const trigger = shot?.probe?.trigger;
      const toolBox = shot?.probe?.toolBox;
      redCheck(`red ${key}: before trigger is below 44x44`, trigger && trigger.width < 44 && trigger.height < 44, JSON.stringify(trigger), "size");
      // The no-menu tool may already be swallowed at 390 on the before build;
      // that is the other defect. Record it as an absence observation, not as
      // a measured box: a swallowed element has no size to compare with 44.
      const swallowed = !toolBox;
      redCheck(`red ${key}: before tool box is below 44x44`, swallowed || (toolBox.width < 44 && toolBox.height < 44), JSON.stringify({ toolBox, swallowed }), swallowed ? "absence" : "size");
    }
  }
} finally {
  await browser.close();
}

const missingShots = report.shots.filter((shot) => !shot.shot).length;
const checkNames = new Set(report.checks.map((item) => item.name));
const redNames = new Set(report.redChecks.map((item) => item.name));
const expectedRed = EXPECTED_CHECKS.filter((name) => name.startsWith("red "));
const expectedPass = EXPECTED_CHECKS.filter((name) => !name.startsWith("red "));
const missingChecks = expectedPass.filter((name) => !checkNames.has(name));
const missingRed = expectedRed.filter((name) => !redNames.has(name));
report.uncovered = missingShots + missingChecks.length + missingRed.length;
const failed = report.checks.filter((item) => !item.pass);
const failedRed = report.redChecks.filter((item) => !item.pass);
const redMeasured = report.redChecks.filter((item) => item.measured);
const redUnmeasured = report.redChecks.filter((item) => !item.measured);
report.summary = {
  total: report.checks.length,
  passed: report.checks.length - failed.length,
  failed: failed.length,
  redTotal: report.redChecks.length,
  redPassed: report.redChecks.length - failedRed.length,
  redFailed: failedRed.length,
  redMeasured: redMeasured.length,
  redUnmeasured: redUnmeasured.length,
  redMeasuredByAbsence: redUnmeasured.map((item) => item.name),
  combos: COMBOS,
  expectedShotsPerPackage: EXPECTED_SHOTS,
  shots: report.shots.filter((shot) => shot.shot).length,
  expectedChecks: EXPECTED_CHECKS.length,
  missingChecks,
  missingRed,
  uncovered: report.uncovered,
};
fs.writeFileSync(path.join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const shotRows = [];
for (const viewport of VIEWPORTS) for (const variant of VARIANTS) for (const state of STATES) {
  const darkAfter = report.shots.find((shot) => shot.package === "after" && shot.viewport === viewport.name && shot.theme === "dark" && shot.variant === variant && shot.state === state);
  const lightAfter = report.shots.find((shot) => shot.package === "after" && shot.viewport === viewport.name && shot.theme === "light" && shot.variant === variant && shot.state === state);
  const darkBefore = report.shots.find((shot) => shot.package === "before" && shot.viewport === viewport.name && shot.theme === "dark" && shot.variant === variant && shot.state === state);
  const lightBefore = report.shots.find((shot) => shot.package === "before" && shot.viewport === viewport.name && shot.theme === "light" && shot.variant === variant && shot.state === state);
  const cell = (shot) => shot?.shot ? `<a href="${esc(shot.shot)}"><img src="${esc(shot.shot)}" alt="${esc(shot.key)}"></a>` : "—";
  shotRows.push(`<tr><td>${esc(viewport.name)}</td><td>${esc(variant)}</td><td>${esc(state)}</td><td>${cell(darkBefore)}</td><td>${cell(darkAfter)}</td><td>${cell(lightBefore)}</td><td>${cell(lightAfter)}</td></tr>`);
}
const checkRows = report.checks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "PASS" : "FAIL"}</b> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const redRows = report.redChecks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "FAILED AS EXPECTED" : "UNEXPECTED"}</b> <span class="basis">[${item.measured ? "measured size" : "observed absence, no size to measure"}]</span> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const html = `<!doctype html>
<meta charset="utf-8">
<title>fix-components-preview-toolbar evidence ${esc(RUN_ID)}</title>
<style>
  body { font: 13px/1.5 -apple-system, BlinkMacSystemFont, sans-serif; margin: 24px; color: #111; background: #fff; }
  h1 { font-size: 20px; } h2 { font-size: 16px; margin-top: 28px; }
  table { border-collapse: collapse; width: 100%; margin-top: 12px; }
  th, td { border: 1px solid #ddd; padding: 6px; vertical-align: top; text-align: left; }
  td img { width: 100%; max-width: 360px; display: block; }
  li { margin: 2px 0; } .pass b { color: #0a7d32; } .fail b { color: #b00020; }
  .basis { color: #666; font-size: 11px; }
  code { color: #555; font-size: 11px; word-break: break-all; }
  .meta { background: #f6f6f6; padding: 12px; border-radius: 8px; }
</style>
<h1>fix-components-preview-toolbar — evidence ${esc(RUN_ID)}</h1>
<div class="meta">
  <div>Issue: <code>jixoai/keel#466</code> · Refs #461 #463 #433</div>
  <div>After source: <code>${esc(report.sourceCommit)}</code> · sourceDirty <b>${report.sourceDirty}</b></div>
  <div>Before source: <code>${esc(report.before.sourceCommit)}</code> (base <code>${esc(report.before.sourceBase)}</code>) · demo-only patch sha256 <code>${esc(report.before.demoPatchSha256)}</code></div>
  <div>Checks: ${report.summary.passed}/${report.summary.total} passed, ${report.summary.failed} failed · Red path: ${report.summary.redPassed}/${report.summary.redTotal} observed, ${report.summary.redFailed} unexpected · measured sizes ${report.summary.redMeasured}, observed by absence ${report.summary.redUnmeasured} (${report.summary.redMeasuredByAbsence.map(esc).join("；") || "none"})</div>
  <div>Shots: ${report.summary.shots} · UNCOVERED: <b>${report.uncovered}</b> (missing shots ${missingShots}, missing checks ${missingChecks.length}, missing red checks ${missingRed.length})</div>
  <div>Ports: before ${esc(report.cleanup?.before?.port)} / after ${esc(report.cleanup?.after?.port)}; free after: ${report.cleanup?.before?.portFreeAfter} / ${report.cleanup?.after?.portFreeAfter}</div>
</div>
<h2>Screenshots (before · after)</h2>
<table><thead><tr><th>Viewport</th><th>Variant</th><th>State</th><th>Before dark</th><th>After dark</th><th>Before light</th><th>After light</th></tr></thead><tbody>${shotRows.join("\n")}</tbody></table>
<h2>Red path (before build must fail these)</h2><ul>${redRows}</ul>
<h2>Checks</h2><ul>${checkRows}</ul>
`;
fs.writeFileSync(path.join(OUT, "report.html"), html);

console.log(JSON.stringify({
  report: path.relative(ROOT, path.join(OUT, "report.json")),
  html: path.relative(ROOT, path.join(OUT, "report.html")),
  summary: report.summary,
  cleanup: report.cleanup,
}, null, 2));
if (report.summary.failed > 0 || report.summary.redFailed > 0 || report.uncovered > 0 || report.sourceDirty) process.exit(1);
