#!/usr/bin/env node
// Board layout evidence for #296 and the #309 reproducibility/geometry follow-up.
//
// The script is the only producer of the screenshots, geometry.json and the
// HTML report. It reads the committed `manifest.json` beside it, then:
//   1. builds four real `nsh package --target web` sites from the pinned
//      before/after revisions: the product app through the `web/nsh.json`
//      manifest (default `App.tsx`) and the five-state harness through the
//      committed `web/BoardStates.tsx` entry (never an untracked file);
//   2. for the before STATE build only, applies `before-states.patch` in the
//      temporary base worktree: the patch adds the #304 harness transport's
//      `permission` scenario and the product root's appearance/locale restore,
//      so the before UI is base `49632345` while the five states are
//      comparable with the after build;
//   3. serves each package from a loopback static server and drives Chromium
//      with Playwright, freezing Date and pinning zh-CN / Asia/Shanghai so the
//      fixture's times are identical on rerun;
//   4. writes geometry.json and index.html from the measurements. Captures are
//      the same five states on both sides plus sync/automation, queue and task
//      at 1280×900 and 390×844 in dark and light. UNCOVERED=0 means every
//      required cell was actually captured.
//
// Usage (from anywhere; run one capture at a time):
//   node openspec/changes/archive/2026-12-16-keel-board-layout/evidence/capture-static.mjs
//
// The temporary worktrees, packages and browser are cleaned up in `finally`.
// `KEEL_EVIDENCE_WORK` may point at another build directory; PLAYWRIGHT_MODULE
// and PLAYWRIGHT_CHROMIUM override the local Playwright/Chromium paths.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import {
  cpSync,
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { createServer } from "node:http";
import { homedir } from "node:os";
import { dirname, extname, join, normalize, relative, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const evidenceRoot = dirname(fileURLToPath(import.meta.url));
const repoRoot = execFileSync("git", ["-C", evidenceRoot, "rev-parse", "--show-toplevel"], {
  encoding: "utf8",
}).trim();
const manifestPath = join(evidenceRoot, "manifest.json");
if (!existsSync(manifestPath)) throw new Error(`Missing evidence manifest: ${manifestPath}`);
const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
const beforeRev = manifest.beforeRev;
const afterRev = manifest.afterRev;
if (typeof beforeRev !== "string" || typeof afterRev !== "string") {
  throw new Error("manifest.json must pin beforeRev and afterRev");
}
const fixedNow = manifest.fixedNow;
const fixedNowMs = Date.parse(fixedNow);
if (!Number.isFinite(fixedNowMs)) throw new Error(`manifest fixedNow is not an ISO timestamp: ${fixedNow}`);
const viewports = manifest.viewports;
const themes = manifest.themes;
const productScenes = manifest.productScenes;
const stateScenes = manifest.stateScenes;
const stateSelector = manifest.stateSelector;
if (!Array.isArray(viewports) || !Array.isArray(themes) || !Array.isArray(productScenes)) {
  throw new Error("manifest.json needs viewports, themes and productScenes arrays");
}
if (!Array.isArray(stateScenes) || typeof stateSelector !== "object" || stateSelector === null) {
  throw new Error("manifest.json needs stateScenes and stateSelector");
}
const statesEntry = manifest.entries?.states;
if (typeof statesEntry !== "string" || !statesEntry.startsWith("web/") || !existsSync(join(repoRoot, statesEntry))) {
  throw new Error(`manifest entries.states must name a committed entry under web/: ${statesEntry}`);
}
const beforeStatesPatch = manifest.beforeStatesPatch;
if (typeof beforeStatesPatch !== "string" || !existsSync(join(evidenceRoot, beforeStatesPatch))) {
  throw new Error(`manifest beforeStatesPatch must name a committed patch: ${beforeStatesPatch}`);
}
const buildRoot = process.env.KEEL_EVIDENCE_WORK ?? "/tmp/keel-board-layout-evidence";
const playwrightModule =
  process.env.PLAYWRIGHT_MODULE ??
  "/Users/admin/Development/GitHub/gaubee.com/node_modules/.pnpm/playwright@1.61.1/node_modules/playwright/index.mjs";
const chromium =
  process.env.PLAYWRIGHT_CHROMIUM ??
  "/Users/admin/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const appearanceKey = "nsh:com.fde2e.keel:keel:appearance";
const localeKey = "nsh:com.fde2e.keel:keel:locale";
const expectedTheme = {
  dark: { background: "rgb(25, 29, 27)", foreground: "rgb(231, 236, 231)" },
  light: { background: "rgb(247, 248, 245)", foreground: "rgb(36, 43, 39)" },
};
const ports = {
  beforeProduct: 13696,
  afterProduct: 13697,
  beforeStates: 13698,
  afterStates: 13699,
};
const git = (...args) =>
  execFileSync("git", ["-C", repoRoot, ...args], { encoding: "utf8" }).trim();
for (const [name, rev] of [["beforeRev", beforeRev], ["afterRev", afterRev]]) {
  try {
    git("cat-file", "-e", `${rev}^{commit}`);
  } catch {
    throw new Error(`manifest ${name} is not a commit in this checkout: ${rev}`);
  }
}
try {
  git("merge-base", "--is-ancestor", beforeRev, afterRev);
} catch {
  throw new Error(`manifest beforeRev ${beforeRev} is not an ancestor of afterRev ${afterRev}`);
}
try {
  git("merge-base", "--is-ancestor", afterRev, "HEAD");
} catch {
  throw new Error(`manifest afterRev ${afterRev} is not an ancestor of HEAD; commit the app tree first`);
}
if (!existsSync(playwrightModule) || !existsSync(chromium)) {
  throw new Error(`Missing capture dependency: ${playwrightModule} or ${chromium}`);
}
const sourceCommitDate = git("show", "-s", "--format=%cI", afterRev);
const harnessPatchSha = createHash("sha256").update(readFileSync(join(evidenceRoot, beforeStatesPatch))).digest("hex");

// ---- packages -------------------------------------------------------------

const worktrees = [];
function removeWorktree(dir) {
  try {
    execFileSync("git", ["-C", repoRoot, "worktree", "remove", "--force", dir], { stdio: "ignore" });
  } catch {
    // A worktree that was never registered still gets removed below.
  }
  rmSync(dir, { recursive: true, force: true });
}
function prepareWorktree(rev, label) {
  const dir = join(buildRoot, "src", label);
  removeWorktree(dir);
  execFileSync("git", ["-C", repoRoot, "worktree", "add", "--detach", dir, rev], { stdio: "ignore" });
  worktrees.push(dir);
  return dir;
}
function packageSite({ label, rev, entry, patch, copyEntry }) {
  const tree = prepareWorktree(rev, label);
  const web = join(tree, "web");
  if (copyEntry) cpSync(join(repoRoot, statesEntry), join(tree, statesEntry), { force: true });
  if (patch) {
    execFileSync("git", ["-C", tree, "apply", join(evidenceRoot, beforeStatesPatch)], { stdio: "inherit" });
  }
  const out = join(buildRoot, "packages", label);
  rmSync(out, { recursive: true, force: true });
  mkdirSync(out, { recursive: true });
  const args = ["package", "--target", "web"];
  if (entry) args.push(entry);
  args.push("-o", out);
  execFileSync("nsh", args, {
    cwd: web,
    env: { ...process.env, PATH: `${homedir()}/.cargo/bin:${process.env.PATH ?? ""}` },
    stdio: "inherit",
  });
  const root = join(out, "Keel");
  if (!existsSync(join(root, "index.html"))) {
    throw new Error(`${label}: nsh package did not write ${root}/index.html`);
  }
  removeWorktree(tree);
  const at = worktrees.indexOf(tree);
  if (at >= 0) worktrees.splice(at, 1);
  return root;
}

/** A deterministic digest of every file in a packaged site. */
function hashPackage(root) {
  const files = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) walk(path);
      else files.push(path);
    }
  };
  walk(root);
  files.sort();
  const hash = createHash("sha256");
  for (const file of files) {
    hash.update(relative(root, file).split(sep).join("/"));
    hash.update("\0");
    hash.update(readFileSync(file));
    hash.update("\0");
  }
  return { sha256: hash.digest("hex"), files: files.length };
}

rmSync(buildRoot, { recursive: true, force: true });
mkdirSync(buildRoot, { recursive: true });
const roots = {
  beforeProduct: packageSite({ label: "before-product", rev: beforeRev }),
  afterProduct: packageSite({ label: "after-product", rev: afterRev }),
  beforeStates: packageSite({
    label: "before-states",
    rev: beforeRev,
    entry: statesEntry.slice("web/".length),
    copyEntry: true,
    patch: true,
  }),
  afterStates: packageSite({
    label: "after-states",
    rev: afterRev,
    entry: statesEntry.slice("web/".length),
  }),
};
const packages = {
  beforeProduct: { rev: beforeRev, entry: "web/nsh.json default App.tsx", ...hashPackage(roots.beforeProduct) },
  afterProduct: { rev: afterRev, entry: "web/nsh.json default App.tsx", ...hashPackage(roots.afterProduct) },
  beforeStates: {
    rev: beforeRev,
    entry: statesEntry,
    harnessPatch: beforeStatesPatch,
    harnessPatchSha256: harnessPatchSha,
    ...hashPackage(roots.beforeStates),
  },
  afterStates: { rev: afterRev, entry: statesEntry, ...hashPackage(roots.afterStates) },
};

// ---- static servers -------------------------------------------------------

const contentTypes = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".wasm": "application/wasm",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".webmanifest": "application/manifest+json",
};
const servers = [];
function startServer(root, port, options = {}) {
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    const path = normalize(decodeURIComponent(url.pathname));
    if (path.includes("..")) return response.writeHead(403).end();
    let file = join(root, path);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(file, "index.html");
    if (!existsSync(file)) file = join(root, "index.html");
    let body = readFileSync(file);
    if (options.injectStateParams && file.endsWith("index.html")) {
      const scenario = url.searchParams.get("scenario");
      if (scenario) {
        // The packaged runtime reads #nsh-params as host.params, the same
        // launch-parameter channel the TUI tests use.
        const inject = `<script type="application/json" id="nsh-params">${JSON.stringify({ scenario })}</script>`;
        body = Buffer.from(body.toString("utf8").replace("</body>", `${inject}</body>`));
      }
    }
    response.writeHead(200, {
      "content-type": contentTypes[extname(file)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    response.end(body);
  });
  return new Promise((resolveServer, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => {
      servers.push(server);
      resolveServer(server);
    });
  });
}

// ---- capture --------------------------------------------------------------

const { chromium: playwright } = await import(pathToFileURL(playwrightModule));
const browser = await playwright.launch({ executablePath: chromium, headless: true, args: ["--no-sandbox"] });
const results = [];
let failure = null;
let disclosureControls = null;

const backgroundOf = (page) =>
  page.evaluate(() => {
    const shell = document.querySelector('[data-testid="books-shell"]');
    return shell ? getComputedStyle(shell).backgroundColor : "";
  });

const readTokens = (page) =>
  page.evaluate(() => {
    const shell = document.querySelector('[data-testid="books-shell"]');
    const title = document.querySelector('[data-testid="board-header-title"]');
    const root = getComputedStyle(document.documentElement);
    return {
      backgroundToken: root.getPropertyValue("--background").trim(),
      background: shell ? getComputedStyle(shell).backgroundColor : "",
      foreground: title ? getComputedStyle(title).color : "",
    };
  });

const measure = (page) =>
  page.evaluate(() => {
    const box = (id) => {
      const element = document.querySelector(`[data-testid="${id}"]`);
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return {
        x: rect.x,
        y: rect.y,
        width: rect.width,
        height: rect.height,
        bottom: rect.bottom,
        right: rect.right,
        visible: element.getClientRects().length > 0,
      };
    };
    const title = [...document.querySelectorAll('[data-testid="board-header"] span')].find((element) =>
      ["Task queue", "任务队列"].includes((element.innerText ?? "").trim()),
    );
    const titleStyle = title ? getComputedStyle(title) : null;
    return {
      page: box("board-page"),
      header: box("board-header"),
      queue: box("board-queue"),
      task: box("board-task-page"),
      taskCard: box("board-task-card"),
      copyLink: box("board-task-copy-link"),
      composer: box("board-composer"),
      context: box("board-context-content"),
      sync: box("board-sync"),
      automation: box("board-automation"),
      permission: box("board-permission"),
      skeleton: box("board-queue-skeleton"),
      empty: box("board-queue-empty"),
      error: box("board-queue-error"),
      titleFontSize: titleStyle?.fontSize ?? null,
      titleLineHeight: titleStyle?.lineHeight ?? null,
      viewport: { width: innerWidth, height: innerHeight },
      horizontalOverflow: document.documentElement.scrollWidth > innerWidth,
    };
  });

async function newPage(width, height, theme) {
  const page = await browser.newPage({
    viewport: { width, height },
    deviceScaleFactor: 1,
    locale: "zh-CN",
    timezoneId: "Asia/Shanghai",
  });
  await page.addInitScript(
    (values) => {
      localStorage.setItem(values.localeKey, "zh-CN");
      localStorage.setItem(values.appearanceKey, values.theme);
      // Freeze the fixture clock: no wall-clock time enters the evidence. The
      // real DOM timers still run; only Date (the fixture's `iso()` and the
      // board clock) is fixed.
      const RealDate = Date;
      const fixed = values.fixedNowMs;
      class FixedDate extends RealDate {
        constructor(...args) {
          if (args.length === 0) super(fixed);
          else super(...args);
        }
        static now() {
          return fixed;
        }
      }
      globalThis.Date = FixedDate;
    },
    { appearanceKey, localeKey, theme, fixedNowMs },
  );
  return page;
}

async function freezeAnimations(page) {
  // The loading skeletons shimmer forever. A screenshot taken at an arbitrary
  // phase is not a state difference, so pause looping animations at t=0 before
  // measuring and capturing; one-shot transitions keep their finished styles.
  await page.evaluate(() => {
    for (const animation of document.getAnimations()) {
      try {
        const timing = animation.effect?.getTiming?.();
        if (timing?.iterations === Infinity) {
          animation.pause();
          animation.currentTime = 0;
        }
      } catch {
        // A finished/disposed animation is already stable.
      }
    }
  });
}

async function waitForTheme(page, theme) {
  const expected = expectedTheme[theme];
  try {
    await page.waitForFunction(
      (background) => {
        const shell = document.querySelector('[data-testid="books-shell"]');
        return shell && getComputedStyle(shell).backgroundColor === background;
      },
      expected.background,
      { timeout: 12_000 },
    );
  } catch {
    // A build whose boot ignores the stored appearance still gets the same
    // theme through its visible control, so the capture is real either way.
    const button = page.getByTestId("system-bar-theme");
    if (!(await button.count())) throw new Error(`Theme did not reach ${theme}: ${await backgroundOf(page)}`);
    if ((await backgroundOf(page)) !== expected.background) await button.click();
    await page.waitForFunction(
      (background) => {
        const shell = document.querySelector('[data-testid="books-shell"]');
        return shell && getComputedStyle(shell).backgroundColor === background;
      },
      expected.background,
      { timeout: 12_000 },
    );
  }
  const tokens = await readTokens(page);
  if (tokens.background !== expected.background) {
    throw new Error(`Theme palette mismatch: ${JSON.stringify({ theme, tokens, expected })}`);
  }
  if (tokens.foreground && tokens.foreground !== expected.foreground) {
    throw new Error(`Theme foreground mismatch: ${JSON.stringify({ theme, tokens, expected })}`);
  }
  return tokens;
}

async function openProductBoard(page, width) {
  const nav = page.getByTestId(width <= 767 ? "books-tab-board" : "books-chapter-board");
  if (await nav.count()) await nav.click();
  await page.waitForSelector('[data-testid="board-page"]', { timeout: 20_000 });
  await page.waitForTimeout(500);
}

const workOf = (measured) =>
  measured.queue ??
  measured.task ??
  measured.sync ??
  measured.automation ??
  measured.error ??
  measured.empty ??
  measured.skeleton ??
  measured.permission;

function metricOf({ id, variant, scene, width, height, theme, file, measured, tokens }) {
  const page = measured.page;
  const work = workOf(measured);
  const share = page && work ? work.height / page.height : null;
  const copyLinkInsideCard =
    measured.copyLink && measured.taskCard
      ? measured.copyLink.x >= measured.taskCard.x &&
        measured.copyLink.right <= measured.taskCard.right &&
        measured.copyLink.y >= measured.taskCard.y &&
        measured.copyLink.bottom <= measured.taskCard.bottom + 0.5
      : null;
  return {
    id,
    variant,
    scene,
    width,
    height,
    theme,
    file,
    page,
    header: measured.header,
    work,
    queue: measured.queue,
    task: measured.task,
    taskCard: measured.taskCard,
    copyLink: measured.copyLink,
    copyLinkInsideCard,
    composer: measured.composer,
    context: measured.context,
    sync: measured.sync,
    automation: measured.automation,
    permission: measured.permission,
    skeleton: measured.skeleton,
    empty: measured.empty,
    error: measured.error,
    workHeight: work?.height ?? null,
    workShare: share,
    permissionShare: measured.permission ? measured.permission.height / height : null,
    titleFontSize: measured.titleFontSize,
    titleLineHeight: measured.titleLineHeight,
    tokens,
    horizontalOverflow: measured.horizontalOverflow,
    viewport: measured.viewport,
  };
}

function record({ variant, scene, width, height, theme, file, measured, tokens }) {
  const metric = metricOf({
    id: `${variant}-${width}-${theme}-${scene}`,
    variant,
    scene,
    width,
    height,
    theme,
    file: relative(evidenceRoot, file).split(sep).join("/"),
    measured,
    tokens,
  });
  results.push(metric);
  console.log("CAPTURED", metric.id, metric.workShare ?? metric.permissionShare ?? "n/a");
}

async function captureProductScene({ variant, port, scene, width, height, theme }) {
  const page = await newPage(width, height, theme);
  try {
    await page.goto(`http://127.0.0.1:${port}/?fixture=1`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(900);
    await openProductBoard(page, width);
    await page.waitForSelector('[data-testid="board-row-812"]', { timeout: 20_000 });
    if (scene === "task") {
      await page.getByTestId("board-row-812").click();
      await page.waitForSelector('[data-testid="board-task-page"]', { timeout: 20_000 });
      await page.waitForSelector('[data-testid="board-task-copy-link"]', { timeout: 20_000 });
    } else if (scene === "sync") {
      await page.getByTestId("board-view-sync").click();
      await page.waitForSelector('[data-testid="board-sync-entry-slack"]', { timeout: 20_000 });
    } else if (scene === "automation") {
      await page.getByTestId("board-view-automation").click();
      await page.waitForSelector('[data-testid="board-automation"]', { timeout: 20_000 });
      await page.waitForTimeout(700);
    }
    const tokens = await waitForTheme(page, theme);
    await page.waitForTimeout(350);
    await freezeAnimations(page);
    const measured = await measure(page);
    if (measured.horizontalOverflow) throw new Error(`Horizontal overflow at ${variant} ${width} ${theme} ${scene}`);
    if (scene === "task" && (!measured.task || !measured.copyLink || !measured.copyLink.visible)) {
      throw new Error(`Task page/copy link missing at ${variant} ${width} ${theme}`);
    }
    const stateCapture = scene === "sync" || scene === "automation";
    const directory = join(evidenceRoot, variant, stateCapture ? "states" : "shots");
    mkdirSync(directory, { recursive: true });
    const file = join(directory, `${width}-${theme}-${scene}.png`);
    await page.screenshot({ path: file, fullPage: false });
    record({ variant, scene, width, height, theme, file, measured, tokens });
  } finally {
    await page.close();
  }
}

async function captureState({ variant, port, state, width, height, theme }) {
  const page = await newPage(width, height, theme);
  try {
    await page.goto(`http://127.0.0.1:${port}/?scenario=${state}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(900);
    await page.waitForSelector(`[data-testid="${stateSelector[state]}"]`, { timeout: 20_000 });
    const tokens = await waitForTheme(page, theme);
    await page.waitForTimeout(350);
    await freezeAnimations(page);
    const measured = await measure(page);
    if (measured.horizontalOverflow) throw new Error(`Horizontal overflow at state ${state} ${width} ${theme}`);
    const directory = join(evidenceRoot, variant, "states");
    mkdirSync(directory, { recursive: true });
    const file = join(directory, `${width}-${theme}-${state}.png`);
    await page.screenshot({ path: file, fullPage: false });
    record({ variant, scene: state, width, height, theme, file, measured, tokens });
  } finally {
    await page.close();
  }
}

/** The after board's disclosure must expose the real DOM aria-controls
 * relation: none while collapsed, the mounted content element's id while
 * expanded, and none again after collapsing. This is the browser half of the
 * mapping test; AccessibilityNode does not expose the relation. */
async function verifyDisclosureControls() {
  const page = await newPage(1280, 900, "dark");
  try {
    await page.goto(`http://127.0.0.1:${ports.afterProduct}/?fixture=1`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(900);
    await openProductBoard(page, 1280);
    await page.waitForSelector('[data-testid="board-context-disclosure"]', { timeout: 20_000 });
    const read = () =>
      page.evaluate(() => {
        const disclosure = document.querySelector('[data-testid="board-context-disclosure"]');
        const content = document.querySelector('[data-testid="board-context-content"]');
        return {
          ariaControls: disclosure?.getAttribute("aria-controls") ?? null,
          ariaExpanded: disclosure?.getAttribute("aria-expanded") ?? null,
          contentId: content?.getAttribute("id") ?? null,
        };
      });
    const collapsed = await read();
    await page.getByTestId("board-context-toggle").click();
    await page.waitForSelector('[data-testid="board-context-content"]', { timeout: 20_000 });
    const expanded = await read();
    await page.getByTestId("board-context-toggle").click();
    await page.waitForSelector('[data-testid="board-context-content"]', { state: "detached", timeout: 20_000 });
    const collapsedAgain = await read();
    if (collapsed.ariaControls !== null) {
      throw new Error(`collapsed disclosure has aria-controls ${collapsed.ariaControls}`);
    }
    if (expanded.ariaControls === null || expanded.contentId === null || expanded.ariaControls !== expanded.contentId) {
      throw new Error(`expanded disclosure aria-controls ${expanded.ariaControls} != content id ${expanded.contentId}`);
    }
    if (collapsedAgain.ariaControls !== null) {
      throw new Error(`re-collapsed disclosure kept aria-controls ${collapsedAgain.ariaControls}`);
    }
    return { collapsed, expanded, collapsedAgain };
  } finally {
    await page.close();
  }
}

const portsByRoot = {
  beforeProduct: { port: ports.beforeProduct, inject: false },
  afterProduct: { port: ports.afterProduct, inject: false },
  beforeStates: { port: ports.beforeStates, inject: true },
  afterStates: { port: ports.afterStates, inject: true },
};
const receipts = [];
try {
  for (const [name, root] of Object.entries(roots)) {
    const { port, inject } = portsByRoot[name];
    await startServer(root, port, { injectStateParams: inject });
  }
  for (const variant of ["before", "after"]) {
    const port = variant === "before" ? ports.beforeProduct : ports.afterProduct;
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const scene of productScenes) {
          await captureProductScene({ variant, port, scene, width, height, theme });
        }
      }
    }
  }
  for (const variant of ["before", "after"]) {
    const port = variant === "before" ? ports.beforeStates : ports.afterStates;
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const state of stateScenes) {
          await captureState({ variant, port, state, width, height, theme });
        }
      }
    }
  }
  disclosureControls = await verifyDisclosureControls();
} catch (error) {
  failure = error instanceof Error ? error.message : String(error);
  console.error("CAPTURE FAILED", failure);
} finally {
  await browser.close();
  await Promise.all(
    servers.map(
      (server) =>
        new Promise((resolveServer) => {
          server.close(resolveServer);
        }),
    ),
  );
  for (const port of Object.values(ports)) {
    try {
      receipts.push({
        port,
        output: execFileSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" }).trim(),
      });
    } catch {
      receipts.push({ port, output: "no listener" });
    }
  }
  for (const tree of worktrees) removeWorktree(tree);
  if (receipts.some((receipt) => receipt.output !== "no listener") && !failure) {
    failure = `capture server left a listener: ${JSON.stringify(receipts)}`;
  }

  const captured = new Set(results.map((entry) => entry.id));
  const required = [];
  const add = (variant, scene, directory, width, height, theme) =>
    required.push({ id: `${variant}-${width}-${theme}-${scene}`, variant, scene, directory, width, height, theme });
  for (const variant of ["before", "after"]) {
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const scene of ["queue", "task"]) add(variant, scene, "shots", width, height, theme);
        for (const scene of ["sync", "automation"]) add(variant, scene, "states", width, height, theme);
        for (const state of stateScenes) add(variant, state, "states", width, height, theme);
      }
    }
  }
  const coverage = required.map((entry) => {
    const result = results.find((row) => row.id === entry.id) ?? null;
    return { ...entry, file: result?.file ?? null, captured: captured.has(entry.id), workShare: result?.workShare ?? null };
  });
  const uncovered = coverage.filter((entry) => !entry.captured);
  if (uncovered.length > 0 && !failure) {
    failure = `${uncovered.length} required cells were not captured`;
  }

  const metadata = {
    change: "keel-board-layout",
    issue: "#296 / #309",
    sourceCommitDate,
    fixedNow,
    captureScript: relative(repoRoot, join(evidenceRoot, "capture-static.mjs")),
    manifest: relative(repoRoot, manifestPath),
    playwright: { module: playwrightModule, chromium },
    packages,
    ports: receipts,
    disclosureControls,
    requiredCells: required.length,
    capturedCells: coverage.filter((entry) => entry.captured).length,
    uncoveredCells: uncovered.length,
    failure,
  };

  writeFileSync(join(evidenceRoot, "geometry.json"), JSON.stringify({ metadata, coverage, results }, null, 2));

  const esc = (value) =>
    String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;");
  const coverageRows = coverage
    .map(
      (entry) =>
        `<tr class="${entry.captured ? "" : "miss"}"><td>${esc(entry.variant)}</td><td>${entry.width}×${entry.height}</td><td>${esc(entry.theme)}</td><td>${esc(entry.scene)}</td><td>${entry.captured ? esc(entry.file) : "UNCOVERED"}</td><td>${entry.workShare == null ? "—" : entry.workShare.toFixed(3)}</td></tr>`,
    )
    .join("");
  const geometryRows = results
    .map(
      (entry) =>
        `<tr><td>${esc(entry.variant)}</td><td>${entry.viewport.width}×${entry.viewport.height}</td><td>${esc(entry.theme)}</td><td>${esc(entry.scene)}</td><td>${entry.workHeight ?? "—"}</td><td>${entry.workShare == null ? "—" : entry.workShare.toFixed(3)}</td><td>${entry.permissionShare == null ? "—" : entry.permissionShare.toFixed(3)}</td><td>${entry.copyLinkInsideCard == null ? "—" : entry.copyLinkInsideCard}</td><td>${entry.horizontalOverflow}</td><td>${esc(entry.titleFontSize ?? "—")} / ${esc(entry.titleLineHeight ?? "—")}</td><td>${esc(entry.tokens.background)}</td><td>${esc(entry.file)}</td></tr>`,
    )
    .join("");
  const gallery = results
    .map(
      (entry) =>
        `<figure><img src="${esc(entry.file)}" alt="${esc(entry.variant)} ${entry.viewport.width}×${entry.viewport.height} ${esc(entry.theme)} ${esc(entry.scene)}"><figcaption>${esc(entry.variant)} · ${entry.viewport.width}×${entry.viewport.height} · ${esc(entry.theme)} · ${esc(entry.scene)}<br><code>${esc(entry.file)}</code></figcaption></figure>`,
    )
    .join("");
  const packageRows = Object.entries(packages)
    .map(
      ([name, pkg]) =>
        `<tr><td>${esc(name)}</td><td><code>${esc(pkg.rev)}</code></td><td><code>${esc(pkg.entry)}</code></td><td><code>${esc(pkg.sha256)}</code></td><td>${pkg.files}</td></tr>`,
    )
    .join("");
  const html = `<!doctype html><meta charset="utf-8"><title>Keel #296/#309 Board layout evidence</title><style>
body{font:15px system-ui;max-width:1280px;margin:32px auto;padding:0 20px;background:#f4f2ed;color:#222}
table{border-collapse:collapse;width:100%;margin:12px 0}td,th{border-bottom:1px solid #bbb;padding:7px;text-align:left;vertical-align:top}
th{background:#e9e5da}section{margin:36px 0}tr.miss{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}
img{width:100%;border:1px solid #ccc}figure{margin:0}code{background:#eee;padding:1px 4px;overflow-wrap:anywhere}
.badge{display:inline-block;padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.missbadge{background:#f4cccc}
</style><h1>Board layout evidence — #296 / #309</h1>
<p>After revision <code>${esc(afterRev)}</code> (committed <code>${esc(sourceCommitDate)}</code>) · before revision <code>${esc(beforeRev)}</code> · fixture clock frozen at <code>${esc(fixedNow)}</code> · locale <code>zh-CN</code> · viewport timezone <code>Asia/Shanghai</code>. Product packages use the real <code>web/nsh.json</code> manifest entry (<code>App.tsx</code>); state packages use the committed <code>${esc(statesEntry)}</code> entry, which mounts <code>web/src/screens/board/harness.tsx</code>. The before state package applies <code>${esc(beforeStatesPatch)}</code> (sha256 <code>${esc(harnessPatchSha)}</code>) only to add the harness's <code>permission</code> transport scenario and the product root's appearance/locale restore; the board UI itself is base <code>${esc(beforeRev)}</code>.</p>
<p>Coverage: <span class="badge">${metadata.capturedCells}/${metadata.requiredCells} required cells</span> <span class="badge ${uncovered.length ? "missbadge" : ""}">UNCOVERED ${uncovered.length}</span>${failure ? ` <span class="badge missbadge">capture error: ${esc(failure)}</span>` : ""}</p>
<section><h2>Builds</h2><table><thead><tr><th>Build</th><th>Revision</th><th>Entry</th><th>Package sha256</th><th>Files</th></tr></thead><tbody>${packageRows}</tbody></table>
<p>The digest covers every file of the packaged site, sorted by relative path. Both sides capture the same five states (loading/empty/error/permission/success) and sync/automation; queue/task are the product surfaces. The before states run the same harness transport scenarios as after, so a same-state comparison is meaningful.</p></section>
<section><h2>Coverage matrix</h2><p>A row is UNCOVERED only when its screenshot is absent; the script fails the run when UNCOVERED is non-zero.</p><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme</th><th>Scene/state</th><th>File</th><th>Work share</th></tr></thead><tbody>${coverageRows}</tbody></table></section>
<section><h2>Geometry</h2><p>Work share is the work surface's height divided by the page height (permission has no page: its share is the permission face's height over the viewport). <code>overflow</code> is <code>documentElement.scrollWidth &gt; innerWidth</code>; a true row would have failed the capture. <code>copy link in card</code> checks the 390 card action against the card's own bounds (the browser test also asserts <code>clipped === false</code>).</p><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme</th><th>Scene/state</th><th>Work px</th><th>Work share</th><th>Permission share</th><th>Copy link in card</th><th>Overflow</th><th>Title px/line</th><th>Shell background</th><th>File</th></tr></thead><tbody>${geometryRows}</tbody></table></section>
<section><h2>Screenshots</h2><div class="gallery">${gallery}</div></section>
<section><h2>Accessibility</h2><p>The after board's context disclosure was reopened in the browser: collapsed <code>aria-controls</code> = <code>${esc(disclosureControls?.collapsed?.ariaControls ?? "—")}</code>; expanded <code>aria-controls</code> = <code>${esc(disclosureControls?.expanded?.ariaControls ?? "—")}</code>, matching the mounted content id <code>${esc(disclosureControls?.expanded?.contentId ?? "—")}</code>; re-collapsed <code>aria-controls</code> = <code>${esc(disclosureControls?.collapsedAgain?.ariaControls ?? "—")}</code>. The TUI test pins the same mapping through <code>boardContextControls</code>.</p></section>
<section><h2>Process cleanup</h2><p>All capture servers were closed in <code>finally</code>; the listener check for ports ${Object.values(ports).join(", ")} is recorded here and in <code>ports-after.txt</code>.</p><table><thead><tr><th>Port</th><th>After close</th></tr></thead><tbody>${receipts.map((receipt) => `<tr><td>${receipt.port}</td><td><code>${esc(receipt.output)}</code></td></tr>`).join("")}</tbody></table></section>`;
  writeFileSync(join(evidenceRoot, "index.html"), html);
  writeFileSync(join(evidenceRoot, "ports-after.txt"), JSON.stringify(receipts, null, 2));
}
if (failure) process.exitCode = 1;
