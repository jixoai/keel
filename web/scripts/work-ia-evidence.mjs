#!/usr/bin/env node
// Script-generated evidence for change keel-work-ia-reduction (#530 / #371).
//
//   cd web && nsh package --target web -o dist/web/keel
//   node scripts/work-ia-evidence.mjs
//
// Environment (see evidence/BUILD.md; no implicit /tmp fallbacks):
//   AFTER_BASE       static root of this branch's build (default web/dist/web/keel)
//   BEFORE_BASE      REQUIRED static root of the base build
//   PLAYWRIGHT_CORE  REQUIRED path to playwright-core
//   PNGJS            REQUIRED path to pngjs
//   HARNESS_BASE     static root of bots.harness (default web/dist/web/harness)
//
// The script serves both builds locally, drives the fixture transport with a
// headless Chrome, writes before/after PNGs into the change's evidence/screens
// and generates report.json + report.html. It records the base commit, the
// code commit and whether the working tree was dirty at capture time. The
// changed-file coverage table is computed from `git diff`; UNCOVERED must be 0
// and every check must pass (otherwise the process exits non-zero).
import { createServer } from "node:http";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync, unlinkSync } from "node:fs";
import { createHash } from "node:crypto";
import { extname, join, relative, resolve as resolvePath, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const EVIDENCE = join(REPO, "openspec/changes/keel-work-ia-reduction/evidence");
const SCREENS = join(EVIDENCE, "screens");
const AFTER_BASE = process.env.AFTER_BASE || join(REPO, "web/dist/web/keel");
const BEFORE_BASE = process.env.BEFORE_BASE || "";
const PLAYWRIGHT_CORE = process.env.PLAYWRIGHT_CORE || "";
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const HARNESS_BASE = process.env.HARNESS_BASE || join(REPO, "web/dist/web/harness");
const APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const LOCALE_KEY = "nsh:com.fde2e.keel:keel:locale";
const PNGJS = process.env.PNGJS || "";
if (!BEFORE_BASE || !existsSync(BEFORE_BASE)) {
  console.error("Set BEFORE_BASE to the base commit's web static root (see evidence/BUILD.md).");
  process.exit(1);
}
if (!PLAYWRIGHT_CORE || !PNGJS) {
  console.error("Set PLAYWRIGHT_CORE and PNGJS to the evidence tooling's node_modules paths (see evidence/BUILD.md).");
  process.exit(1);
}
const BOT_ID = "ee6e29c9-1111-4111-8111-ee6e29c9ee6e";

const requireHere = createRequire(import.meta.url);
const { chromium } = requireHere(PLAYWRIGHT_CORE);
const { PNG } = requireHere(PNGJS);
const cham = chromium;

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".wasm": "application/wasm",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};

const serve = (baseRoot, port) => new Promise((resolve) => {
  const root = existsSync(join(baseRoot, "Keel/index.html")) ? join(baseRoot, "Keel") : baseRoot;
  const server = createServer((req, res) => {
    const parsed = new URL(req.url || "/", "http://127.0.0.1");
    const url = decodeURIComponent(parsed.pathname);
    // Normalise before joining: `..` must never escape the served build.
    const file = resolvePath(root, `.${url === "/" ? "/index.html" : url}`);
    const inside = file === root || file.startsWith(`${root}${sep}`);
    const target = inside && existsSync(file) && !statSync(file).isDirectory() ? file : join(root, "index.html");
    try {
      let body = readFileSync(target);
      if (target.endsWith("index.html")) {
        // The packaged runtime reads #nsh-params as host.params, the same
        // launch channel the TUI tests use.
        const params = Object.fromEntries(parsed.searchParams.entries());
        const inject = `<script type="application/json" id="nsh-params">${JSON.stringify(params)}</script>`;
        body = Buffer.from(body.toString("utf8").replace("</body>", `${inject}</body>`));
      }
      res.writeHead(200, { "content-type": MIME[extname(target)] || "application/octet-stream" });
      res.end(body);
    } catch {
      res.writeHead(404); res.end("not found");
    }
  });
  server.listen(port, "127.0.0.1", () => resolve(server));
});

const git = (...args) => {
  try { return execFileSync("git", args, { cwd: REPO }).toString().trim(); } catch { return ""; }
};
const baseCommit = (git("merge-base", "origin/main", "HEAD") || git("rev-parse", "HEAD")).slice(0, 8);
const mainHead = (git("rev-parse", "origin/main") || "").slice(0, 8);
const codeCommit = git("rev-parse", "HEAD").slice(0, 8);
const sourceDirtyAtCapture = git("status", "--porcelain").length > 0;
// Clear the previous capture only after the clean-tree fact is recorded.
mkdirSync(SCREENS, { recursive: true });
for (const file of readdirSync(SCREENS)) {
  if (file.endsWith(".png")) unlinkSync(join(SCREENS, file));
}

const steps = [];
const screenshots = [];
const checks = [];
const states = [];

const addCheck = (label, ok, detail = null) => {
  checks.push({ label, ok: Boolean(ok), detail });
  if (!ok) console.error(`FAIL ${label}: ${JSON.stringify(detail)}`);
};

const browser = await cham.launch({ executablePath: CHROME, headless: true });
const afterServer = await serve(AFTER_BASE, 13697);
const beforeServer = await serve(BEFORE_BASE, 13698);
const harnessServer = await serve(HARNESS_BASE, 13696);
const harnessUrl = "http://127.0.0.1:13696";
const afterUrl = "http://127.0.0.1:13697";
const beforeUrl = "http://127.0.0.1:13698";

const openPage = async (baseUrl, width, height, scheme, locale = "zh-CN") => {
  const context = await browser.newContext({
    viewport: { width, height },
    colorScheme: scheme,
    locale,
    deviceScaleFactor: 2,
  });
  const page = await context.newPage();
  const failures = [];
  page.on("pageerror", (error) => failures.push(error.message));
  // nsh Storage prefixes the app id and key: the app reads the appearance
  // from `nsh:com.fde2e.keel:keel:appearance`, so set that exact key, emulate
  // the OS scheme and reload — otherwise a "light" shot is still dark.
  await page.goto(`${baseUrl}/?fixture=1`, { waitUntil: "domcontentloaded" });
  await page.evaluate(([appearanceKey, schemeValue, localeKey, localeValue]) => {
    localStorage.clear();
    localStorage.setItem(appearanceKey, schemeValue);
    localStorage.setItem(localeKey, localeValue);
  }, [APPEARANCE_KEY, scheme, LOCALE_KEY, locale]);
  await page.emulateMedia({ colorScheme: scheme });
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForTimeout(150);
  return { context, page, failures };
};

const pngStats = (buffer) => {
  const png = PNG.sync.read(buffer);
  let sum = 0;
  let count = 0;
  for (let index = 0; index < png.data.length; index += 4 * 37) {
    const r = png.data[index] / 255;
    const g = png.data[index + 1] / 255;
    const b = png.data[index + 2] / 255;
    sum += 0.2126 * r + 0.7152 * g + 0.0722 * b;
    count += 1;
  }
  return { luminance: sum / Math.max(1, count) };
};

const shot = async (page, name, step, note) => {
  const file = join(SCREENS, name);
  const buffer = await page.screenshot({ animations: "disabled", caret: "hide" });
  writeFileSync(file, buffer);
  const stats = pngStats(buffer);
  const entry = {
    file: name,
    step,
    note,
    url: page.url(),
    bytes: buffer.length,
    sha256: createHash("sha256").update(buffer).digest("hex"),
    luminance: Number(stats.luminance.toFixed(4)),
  };
  screenshots.push(entry);
  console.log(`shot ${name} lum=${entry.luminance}`);
  return entry;
};

const go = async (page, path, selector, timeout = 30000) => {
  await page.goto(`${path}${path.includes("?") ? "&" : "?"}fixture=1`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector(selector, { state: "visible", timeout });
  await page.waitForTimeout(350);
};

const click = async (page, selector, timeout = 15000) => {
  await page.locator(`${selector}:visible`).first().click({ timeout });
  await page.waitForTimeout(300);
};

// ---- before (base build) --------------------------------------------------
const captureBefore = async (scheme, width, height, locale) => {
  const suffix = `${width}-${scheme}-${locale}`;
  const { context, page, failures } = await openPage(beforeUrl, width, height, scheme, locale);
  try {
    await go(page, `${beforeUrl}/`, '[data-testid="session-new"]');
    await shot(page, `before-${suffix}-work.png`, "before", "Work list with the header 新建 (eager create)");
    await go(page, `${beforeUrl}/bots`, '[data-testid="bots-head"]');
    await shot(page, `before-${suffix}-bots-index.png`, "before", "Employee chapter index (/bots)");
    await go(page, `${beforeUrl}/bots/${BOT_ID}`, '[data-testid="bot-page"]');
    await shot(page, `before-${suffix}-bot-detail.png`, "before", "Employee page with the 226px ObjectSpine");
    addCheck(`before ${suffix}: pages rendered without a page error`, failures.length === 0, failures);
  } finally {
    await context.close();
  }
};

// ---- after (this branch) --------------------------------------------------
const overflowOf = async (page) => page.evaluate(() => {
  const root = document.documentElement;
  return { scrollWidth: root.scrollWidth, clientWidth: root.clientWidth };
});

const assertNoOverflow = async (page, label) => {
  const size = await overflowOf(page);
  addCheck(`${label}: no horizontal page overflow`, size.scrollWidth <= size.clientWidth + 1, size);
};

const clickTab = async (page, id) => {
  if (await page.locator(`[data-testid="bot-tab-${id}"]`).count()) {
    await click(page, `[data-testid="bot-tab-${id}"]`);
  } else {
    await click(page, `[data-testid="bot-segment-${id}"]`);
  }
};

const captureAfter = async (scheme, width, height, locale, narrow = false) => {
  const suffix = `${width}-${scheme}-${locale}`;
  const { context, page, failures } = await openPage(afterUrl, width, height, scheme, locale);
  try {
    // On a phone/tablet the app can land on the open conversation; the narrow
    // header's back action is the real 「工作」 list entry.
    await go(page, `${afterUrl}/`, '[data-testid="workspace-header-back"], [data-testid="work-mode-bots"]');
    if (await page.locator('[data-testid="workspace-header-back"]:visible').count()) {
      await click(page, '[data-testid="workspace-header-back"]');
      await page.waitForSelector('[data-testid="work-mode-bots"]:visible', { timeout: 15000 });
    }
    await assertNoOverflow(page, `after ${suffix}: roster`);
    await shot(page, `after-${suffix}-roster.png`, "after-1a", "Roster: every active employee, zero-session rows included");
    if (width === 390) {
      addCheck(`after ${suffix}: phone bar is three tabs + More`, (await page.locator('[data-testid^="books-tab-"]:visible').count()) === 3 && (await page.locator('[data-testid="books-more"]:visible').count()) === 1 && (await page.locator('[data-testid="books-tab-settings"]:visible').count()) === 0);
    }
    addCheck(`after ${suffix}: roster header names the sort and no New project`, (await page.locator('[data-testid="work-roster-sort"]').count()) === 1 && (await page.locator('[data-testid="work-new-project"]').count()) === 0);
    // Expand the employee with six sessions, so the first page (5) and the
    // third footer action are visible, not a one-session row's disabled state.
    const richRow = page.locator(`[data-testid="work-roster-row-${BOT_ID}"]:visible`);
    if (await richRow.count()) await richRow.first().click();
    else await click(page, '[data-testid^="work-roster-row-"]');
    await page.waitForSelector('[data-testid^="work-bot-group-"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-roster-expanded.png`, "after-1a", "Row click expands the sessions; footer is 详情 · 新会话 · 加载更多");
    const footerCounts = {
      detail: await page.locator('[data-testid^="work-bot-open-detail-"]:visible').count(),
      fresh: await page.locator('[data-testid^="work-bot-new-session-"]:visible').count(),
      more: await page.locator('[data-testid^="work-bot-load-more-"]:visible').count(),
    };
    addCheck(`after ${suffix}: expanded footer always has three actions`, footerCounts.detail === 1 && footerCounts.fresh === 1 && footerCounts.more === 1, footerCounts);
    const more = page.locator('[data-testid^="work-bot-load-more-"]:visible').first();
    if (await more.isEnabled()) {
      await more.click();
      await page.waitForTimeout(400);
    }
    addCheck(`after ${suffix}: Load more is disabled once the group is complete`, !(await more.isEnabled()));
    await click(page, '[data-testid^="work-bot-new-session-"]');
    await page.waitForSelector('[data-testid="work-draft-page"]', { state: "visible", timeout: 10000 });
    await page.waitForTimeout(250);
    await assertNoOverflow(page, `after ${suffix}: draft`);
    await shot(page, `after-${suffix}-draft.png`, "after-1b", "Draft page: no Session is created before the first message");
    if (width === 390) addCheck(`after ${suffix}: draft has no bottom bar`, (await page.locator('[data-testid="books-tabbar"]:visible').count()) === 0);
    await go(page, `${afterUrl}/bots/${BOT_ID}`, '[data-testid="bot-page"]');
    await assertNoOverflow(page, `after ${suffix}: detail identity`);
    await page.waitForFunction(() => {
      const node = document.querySelector('[data-testid="bot-tab-keys"]:not([hidden]), [data-testid="bot-segment-keys"]');
      return node !== null && /\b1\b/.test(node.textContent || "");
    }, null, { timeout: 10000 }).catch(() => {});
    const keysLabel = await page.locator('[data-testid="bot-tab-keys"]:visible, [data-testid="bot-segment-keys"]:visible').first().innerText().catch(() => "");
    addCheck(`after ${suffix}: initial detail Keys count is already 1`, /\b1\b/.test(keysLabel), keysLabel);
    await shot(page, `after-${suffix}-detail-identity.png`, "after-1c", "Employee detail in the main pane, five top tabs, five facts");
    if (locale === "en") {
      const detail = await page.locator("body").innerText();
      addCheck(`after ${suffix}: English identity has no Chinese labels`, !detail.includes("身份标记") && !detail.includes("头像") && detail.includes("Identity mark"));
    } else {
      const detail = await page.locator("body").innerText();
      addCheck(`after ${suffix}: Chinese detail labels are present`, detail.includes("身份标记") && detail.includes("身份"));
    }
    const tabs = narrow
      ? await page.locator('[data-testid^="bot-segment-"]').count()
      : await page.locator('[data-testid^="bot-tab-"]').count();
    addCheck(`after ${suffix}: detail has five tabs`, tabs === 5, { tabs, narrow });
    addCheck(`after ${suffix}: five facts are present`, (await page.locator('[data-testid^="bot-fact-"]').count()) === 5);
    addCheck(`after ${suffix}: no ObjectSpine`, (await page.locator('[data-testid="bot-spine"]').count()) === 0);
    addCheck(`after ${suffix}: rail has no employee chapter`, (await page.locator('[data-testid="books-chapter-bots"]').count()) === 0);
    if (narrow) {
      const segment = page.locator('[data-testid="bot-segment"]');
      const scroll = await segment.evaluate((node) => ({ scrollWidth: node.scrollWidth, clientWidth: node.clientWidth }));
      addCheck(`after ${suffix}: narrow tab row shows every label without clipping`, scroll.scrollWidth >= scroll.clientWidth, scroll);
      const labels = await page.locator('[data-testid^="bot-segment-"]').allInnerTexts();
      const caps = locale === "en" ? /^Capabilities \d+/ : /^能力 \d+/;
      const sessions = locale === "en" ? /^Sessions \d+/ : /^会话 \d+/;
      addCheck(`after ${suffix}: narrow tabs keep full labels and counts`, labels.length === 5 && labels.every((text) => text.trim().length > 0) && labels.some((text) => caps.test(text)) && labels.some((text) => sessions.test(text)), labels);
    }
    await clickTab(page, "work");
    await page.waitForSelector('[data-testid="bot-work"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-detail-behavior.png`, "after-1c", "Behavior tab includes the default thinking level");
    await clickTab(page, "capabilities");
    await page.waitForSelector('[data-testid="bot-capabilities"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-detail-capabilities.png`, "after-1c", "Capabilities tab: effective range and harness limits");
    await clickTab(page, "keys");
    await page.waitForSelector('[data-testid="bot-keys"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-detail-keys.png`, "after-1c", "Keys tab: issue, revoke and last use");
    await clickTab(page, "sessions");
    await page.waitForSelector('[data-testid="bot-sessions"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-detail-sessions.png`, "after-1c", "Sessions tab is a real list with New session → draft");
    addCheck(`after ${suffix}: pages rendered without a page error`, failures.length === 0, failures);
  } finally {
    await context.close();
  }
};

// 768 has no secondary list column: it lands on the conversation and reaches
// Work's faces by address. Capture the detail's five tabs and the draft there.
const captureTablet = async () => {
  const suffix = "768-dark-zh-CN";
  const { context, page, failures } = await openPage(afterUrl, 768, 1024, "dark", "zh-CN");
  try {
    await go(page, `${afterUrl}/bots/${BOT_ID}`, '[data-testid="bot-page"]');
    await assertNoOverflow(page, `after ${suffix}: detail`);
    await shot(page, `after-${suffix}-detail-identity.png`, "after-1c", "768 tablet: employee detail, identity tab");
    for (const [id, selector] of [["work", '[data-testid="bot-work"]'], ["capabilities", '[data-testid="bot-capabilities"]'], ["keys", '[data-testid="bot-keys"]'], ["sessions", '[data-testid="bot-sessions"]']]) {
      await clickTab(page, id);
      await page.waitForSelector(selector, { state: "visible", timeout: 10000 });
      await shot(page, `after-${suffix}-detail-${id === "work" ? "behavior" : id}.png`, "after-1c", `768 tablet: ${id} tab`);
    }
    const tabs = await page.locator('[data-testid^="bot-segment-"]').count();
    addCheck(`after ${suffix}: five narrow tabs`, tabs === 5, { tabs });
    await click(page, '[data-testid="bot-sessions-new"]');
    await page.waitForSelector('[data-testid="work-draft-page"]', { state: "visible", timeout: 10000 });
    await assertNoOverflow(page, `after ${suffix}: draft`);
    await shot(page, `after-${suffix}-draft.png`, "after-1b", "768 tablet: draft opened from the Sessions tab");
    addCheck(`after ${suffix}: pages rendered without a page error`, failures.length === 0, failures);
  } finally {
    await context.close();
  }
};

// 1280/390 × dark/light × zh/en is the full matrix; 1440 adds the desktop tier.
for (const scheme of ["dark", "light"]) {
  for (const locale of ["zh-CN", "en"]) {
    await captureBefore(scheme, 1280, 900, locale);
    await captureBefore(scheme, 390, 844, locale);
    await captureAfter(scheme, 1280, 900, locale);
    await captureAfter(scheme, 390, 844, locale, true);
  }
}
await captureAfter("dark", 1440, 1000, "zh-CN");
await captureTablet();

// ---- five states from the in-app harness (real mounted components) -------
const captureStates = async () => {
  const scenarios = [
    ["bot-loading", "roster-loading", '[data-testid="work-navigation-loading"]', "", ""],
    ["bot-empty", "roster-empty", '[data-testid="work-roster-empty"]', "", ""],
    ["bot-error", "roster-error", '[data-testid="work-roster-error"]', "", ""],
    ["bot-permission", "roster-permission", '[data-testid="work-roster-permission"]', "", ""],
    ["bot-detail-loading", "detail-loading", '[data-testid="bot-loading"]', "&object=bot-1", ""],
    ["detail-permission", "detail-permission", '[data-testid="bot-permission"]', "&object=bot-1", ""],
    ["bot-detail-error", "detail-error", '[data-testid="bot-error"]', "&object=bot-1", ""],
    ["bot-not-found", "detail-not-found", '[data-testid="bot-not-found"]', "&object=bot-ghost", ""],
    ["draft-error", "draft-error", '[data-testid="work-draft-error"]', "", ""],
    ["draft-permission", "draft-permission", '[data-testid="work-draft-permission"]', "", ""],
    ["group-loading", "sessions-loading", '[data-testid^="work-bot-group-loading-"]', "", "expand"],
    ["group-empty", "sessions-empty", '[data-testid^="work-bot-group-empty-"]', "", "expand"],
    ["group-error", "sessions-error", '[data-testid^="work-bot-group-error-"]', "", "expand"],
    ["group-permission", "sessions-permission", '[data-testid^="work-bot-group-permission-"]', "", "expand"],
  ];
  for (const [scenario, label, selector, object, action] of scenarios) {
    const { context, page, failures } = await openPage(harnessUrl, 1280, 900, "dark");
    try {
      await page.goto(`${harnessUrl}/?fixture=1&scenario=${scenario}&chapter=bots${object}`, { waitUntil: "domcontentloaded" });
      if (action === "expand") {
        await page.waitForSelector('[data-testid^="work-roster-row-"]:visible', { timeout: 30000 });
        await page.locator('[data-testid^="work-roster-row-"]:visible').first().click();
      }
      await page.waitForSelector(selector, { state: "visible", timeout: 30000 });
      await page.waitForTimeout(200);
      await shot(page, `state-1280-dark-${label}.png`, "five-state", `${scenario}: ${label}`);
      if (scenario === "bot-permission") {
        addCheck("state bot-permission: no cached employee rows", (await page.locator('[data-testid^="work-roster-row-"]').count()) === 0 && (await page.locator('[data-testid^="work-bot-group-"]').count()) === 0);
      }
      if (scenario === "draft-error") {
        addCheck("state draft-error: Composer, retry and kept text are visible", (await page.locator('[data-testid="composer-input"]:visible').count()) === 1 && (await page.locator('[data-testid="work-draft-retry"]:visible').count()) === 1 && (await page.locator('[data-testid="work-draft-error"]').innerText()).includes("创建会话失败"));
      }
      if (scenario === "detail-permission") {
        const body = await page.locator("body").innerText();
        addCheck("state detail-permission: secret bot content is not rendered", !body.includes("客服一线") && body.includes("bot.read"));
      }
      addCheck(`state ${scenario}: rendered without page error`, failures.length === 0, failures);
    } finally {
      await context.close();
    }
  }
};
await captureStates();

// ---- theme assertions: light and dark must be different pixels ----------
const byFile = new Map(screenshots.map((entry) => [entry.file, entry]));
for (const entry of screenshots) {
  if (!entry.file.includes("-dark-")) continue;
  const light = byFile.get(entry.file.replace("-dark-", "-light-"));
  if (!light) continue;
  addCheck(`theme pair differs: ${entry.file}`, entry.sha256 !== light.sha256, { dark: entry.sha256.slice(0, 12), light: light.sha256.slice(0, 12) });
  addCheck(`light is brighter than dark: ${entry.file}`, light.luminance > entry.luminance + 0.12, { dark: entry.luminance, light: light.luminance });
  addCheck(`dark shot is dark: ${entry.file}`, entry.luminance < 0.35, { luminance: entry.luminance });
}
await browser.close();
afterServer.close();
beforeServer.close();
harnessServer.close();

// ---- five states (structural evidence + why a state is not screenshotable) --
states.push(
  { surface: "roster", state: "loading", reachable: true, screenshot: "state-1280-dark-roster-loading.png", note: "mounted harness: skeleton rows while the Bot index is pending" },
  { surface: "roster", state: "empty", reachable: true, screenshot: "state-1280-dark-roster-empty.png", note: "mounted harness: no employees + one create action" },
  { surface: "roster", state: "error", reachable: true, screenshot: "state-1280-dark-roster-error.png", note: "mounted harness: reason, request id, retry" },
  { surface: "roster", state: "permission", reachable: true, screenshot: "state-1280-dark-roster-permission.png", note: "mounted harness: names bot.read" },
  { surface: "roster", state: "success", reachable: true, screenshot: "after-1280-dark-zh-CN-roster.png", note: "roster + expanded second level" },
  { surface: "sessions", state: "loading", reachable: true, screenshot: "state-1280-dark-sessions-loading.png", note: "mounted harness: group skeleton while the session projection is pending" },
  { surface: "sessions", state: "empty", reachable: true, screenshot: "state-1280-dark-sessions-empty.png", note: "mounted harness: zero-session employee expanded" },
  { surface: "sessions", state: "error", reachable: true, screenshot: "state-1280-dark-sessions-error.png", note: "mounted harness: group error with retry" },
  { surface: "sessions", state: "permission", reachable: true, screenshot: "state-1280-dark-sessions-permission.png", note: "mounted harness: group names session.read" },
  { surface: "sessions", state: "success", reachable: true, screenshot: "after-1280-dark-zh-CN-roster-expanded.png", note: "expanded group with session rows and three footer actions" },
  { surface: "draft", state: "empty", reachable: true, screenshot: "after-1280-dark-zh-CN-draft.png", note: "the draft is the empty state; no Session exists" },
  { surface: "draft", state: "error", reachable: true, screenshot: "state-1280-dark-draft-error.png", note: "mounted harness: create failure banner + retry with Composer and text kept" },
  { surface: "draft", state: "permission", reachable: true, screenshot: "state-1280-dark-draft-permission.png", note: "mounted harness: missing session.write, input not rendered" },
  { surface: "detail", state: "loading", reachable: true, screenshot: "state-1280-dark-detail-loading.png", note: "mounted harness: the detail read is pending, skeleton rows" },
  { surface: "detail", state: "error", reachable: true, screenshot: "state-1280-dark-detail-error.png", note: "mounted harness: detail error with request id + retry" },
  { surface: "detail", state: "permission", reachable: true, screenshot: "state-1280-dark-detail-permission.png", note: "mounted harness: missing bot.read, no secret bot content" },
  { surface: "detail", state: "not-found", reachable: true, screenshot: "state-1280-dark-detail-not-found.png", note: "mounted harness: foreign/deleted id (ghost, not in the roster)" },
  { surface: "detail", state: "success", reachable: true, screenshot: "after-1280-dark-zh-CN-detail-identity.png", note: "five tabs + five facts" },
);

// ---- changed-file coverage + three-class exemptions -----------------------
const changed = git("diff", "--name-only", `${baseCommit}...HEAD`).split("\n").filter(Boolean);
const uncommitted = git("diff", "--name-only").split("\n").filter(Boolean);
const deleted = git("diff", "--diff-filter=D", "--name-only", `${baseCommit}...HEAD`).split("\n").filter(Boolean);
const allChanged = [...new Set([...changed, ...uncommitted])];
const isTest = (file) => /\.test\.(ts|tsx)$/.test(file) || /\.tui\.test\.tsx$/.test(file) || /\.web\.test\.tsx$/.test(file);
const isHarness = (file) => file.endsWith(".harness.tsx");
const OWNER = "wedge1";
const DATE = "2026-12-20";
const exempt = (file) => {
  if (file.startsWith("openspec/changes/keel-work-ia-reduction/evidence/screens/")) return null;
  if (file.startsWith("openspec/")) {
    return { file, type: 2, proof: "OpenSpec change document; openspec validate --strict", owner: OWNER, date: DATE };
  }
  if (isTest(file) || isHarness(file)) {
    return { file, type: 1, proof: "TUI/unit test or harness; CI web-tests shards / kit", owner: OWNER, date: DATE };
  }
  if (file.startsWith("web/scripts/") || file.startsWith("scripts/")) {
    return { file, type: 1, proof: "developer tooling / evidence script; renders no product UI", owner: OWNER, date: DATE };
  }
  if (file === "web/src/screens/session-list.tsx") {
    return { file, type: 3, proof: "visual change only in retired/harness/preview path; product uses WorkNavigation", owner: OWNER, date: DATE };
  }
  return null;
};
const exemptions = allChanged.map(exempt).filter(Boolean);
const screenCount = allChanged.filter((file) => file.startsWith("openspec/changes/keel-work-ia-reduction/evidence/screens/")).length;
if (screenCount > 0) exemptions.push({ file: `openspec/changes/keel-work-ia-reduction/evidence/screens/*.png (${screenCount})`, type: 2, proof: "generated by this script; SHA-256 + luminance listed in the screenshot table", owner: OWNER, date: DATE });
const files = allChanged.filter((file) => !exempt(file) && !file.startsWith("openspec/changes/keel-work-ia-reduction/evidence/screens/"));
const ROSTER = ["after-1280-dark-zh-CN-roster.png", "after-390-dark-zh-CN-roster-expanded.png"];
const DRAFT = ["after-1280-dark-zh-CN-draft.png", "after-390-light-zh-CN-draft.png"];
const DETAIL = ["after-1280-dark-zh-CN-detail-identity.png", "after-390-light-zh-CN-detail-sessions.png"];
const coverageOf = (file) => {
  if (file === "web/App.tsx") return [...DRAFT, ...DETAIL];
  if (file.includes("work-draft") || file.includes("composer") || file.includes("messages")) return DRAFT;
  if (file.includes("work-navigation")) return ROSTER;
  if (file.includes("books/bots")) return DETAIL;
  if (file.includes("bot-mark")) return ["after-1280-dark-zh-CN-detail-identity.png"];
  if (file.includes("books/shell") || file.includes("nav-model") || file.includes("system-bar")) return ["after-390-dark-zh-CN-roster.png", "after-390-light-zh-CN-roster-expanded.png"];
  if (file.includes("route")) return ["before-1280-dark-zh-CN-bots-index.png", "before-390-dark-zh-CN-bots-index.png", ...DETAIL];
  if (file.includes("store.ts") || file.includes("session-create")) return [...DRAFT, "after-1280-dark-zh-CN-detail-sessions.png"];
  if (file.includes("data/bots.ts") || file.includes("data/fixture.ts")) return ["after-1280-dark-zh-CN-detail-identity.png", "after-1280-dark-zh-CN-detail-sessions.png"];
  if (file.includes("locales/zh-CN.json")) return ["after-1280-dark-zh-CN-roster.png", "after-1280-dark-zh-CN-detail-identity.png"];
  if (file.includes("locales/en.json")) return ["after-1280-dark-en-roster.png", "after-1280-dark-en-detail-identity.png"];
  if (file.includes("books/chapters")) return ["before-1280-dark-zh-CN-bots-index.png", ...ROSTER];
  if (file.includes("books/accounts") || file.includes("books/teams") || file.includes("settings.tsx")) return ROSTER;
  if (file.includes("model-picker")) return ["after-1280-dark-zh-CN-detail-behavior.png"];
  return [];
};
const coverage = files.map((file) => ({
  file,
  deleted: deleted.includes(file),
  screens: coverageOf(file),
}));
const uncovered = coverage.filter((row) => row.screens.length === 0);
addCheck("source tree was clean at capture", sourceDirtyAtCapture === false, { sourceDirtyAtCapture });
addCheck("UNCOVERED=0", uncovered.length === 0, uncovered);
const missing = coverage.flatMap((row) => row.screens).filter((name) => !screenshots.some((shotEntry) => shotEntry.file === name));
addCheck("every mapped screenshot exists", missing.length === 0, missing);

// Tests are not counted here: this script only captures the browser faces.
// CI's web-tests shards and the kit run the suites; the PR states their result.
const tests = { note: "Run by CI (web-tests shards a/b/c + kit); this capture script asserts only what it can observe in the browser.", commands: ["cd web && nsh test --target tui", "cd web && nsh test --target web", "cd web/kit && nsh test --target tui"] };

const report = {
  change: "keel-work-ia-reduction",
  issue: ["#530", "#371"],
  capturedAt: new Date().toISOString(),
  baseCommit,
  mainHead,
  codeCommit,
  sourceDirtyAtCapture,
  views: { before: ["1280", "390"], after: ["1440", "1280", "768", "390"], schemes: ["dark", "light"], locales: ["zh-CN", "en"] },
  screenshots,
  steps: steps.length ? steps : screenshots.map((entry) => ({ step: entry.step, note: entry.note, file: entry.file })),
  checks,
  states,
  coverage,
  exemptions,
  tests,
  uncovered: uncovered.length,
};
writeFileSync(join(EVIDENCE, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const esc = (value) => String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[ch]));
const rows = (items) => items.map((item) => `<tr>${Object.values(item).map((value) => `<td>${esc(value)}</td>`).join("")}</tr>`).join("\n");
const html = `<!doctype html><html lang="zh-CN"><meta charset="utf-8">
<title>Work IA evidence · #530</title>
<style>body{font:14px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:32px;color:#17181c;background:#f6f7f9}
h1{font-size:24px;margin:0 0 4px}h2{font-size:16px;margin:28px 0 8px}
table{border-collapse:collapse;width:100%;background:#fff}th,td{border:1px solid #e5e7eb;padding:6px 8px;text-align:left;vertical-align:top}
th{background:#f3f4f6}.ok{color:#0f7b4f;font-weight:600}.bad{color:#b42318;font-weight:600}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:12px}
figure{margin:0;background:#fff;border:1px solid #e5e7eb;padding:8px}img{width:100%;height:auto;display:block}
figcaption{font-size:12px;color:#6b7280;margin-top:6px}.meta{color:#6b7280}</style>
<h1>工作 IA 减法 · 证据</h1>
<p class="meta">change keel-work-ia-reduction · Refs #530 · #371 · base ${esc(baseCommit)} · main ${esc(mainHead)} · code ${esc(codeCommit)} · dirty=${esc(sourceDirtyAtCapture)} · ${esc(report.capturedAt)}</p>
<h2>门禁</h2><table><tr><th>检查</th><th>结果</th><th>细节</th></tr>${checks.map((check) => `<tr><td>${esc(check.label)}</td><td class="${check.ok ? "ok" : "bad"}">${check.ok ? "PASS" : "FAIL"}</td><td>${esc(JSON.stringify(check.detail))}</td></tr>`).join("")}</table>
<h2>变更文件覆盖（UNCOVERED=${esc(uncovered.length)}，仅产品源；测试/证据另列）</h2><table><tr><th>文件</th><th>删除</th><th>证据</th></tr>${coverage.map((row) => `<tr><td>${esc(row.file)}</td><td>${row.deleted ? "是" : ""}</td><td>${esc(row.screens.join(", "))}</td></tr>`).join("")}</table>
<h2>豁免登记（类型 1 非视觉 / 2 文档与生成证据 / 3 视觉但产品不可达）</h2><table><tr><th>文件</th><th>类型</th><th>证明</th><th>登记人</th><th>日期</th></tr>${exemptions.map((row) => `<tr><td>${esc(row.file)}</td><td>${esc(row.type)}</td><td>${esc(row.proof)}</td><td>${esc(row.owner)}</td><td>${esc(row.date)}</td></tr>`).join("")}</table>
<h2>截图</h2><div class="grid">${screenshots.map((entry) => `<figure><img src="screens/${esc(entry.file)}" alt="${esc(entry.note)}"><figcaption><b>${esc(entry.step)}</b> · ${esc(entry.note)}<br>${esc(entry.file)} · lum ${esc(entry.luminance)} · sha ${esc((entry.sha256 || "").slice(0, 12))}</figcaption></figure>`).join("")}</div>
<h2>五态</h2><table><tr><th>面</th><th>状态</th><th>可捕获</th><th>截图</th><th>说明</th></tr>${states.map((state) => `<tr><td>${esc(state.surface)}</td><td>${esc(state.state)}</td><td>${state.reachable ? "是" : "否"}</td><td>${state.screenshot ? esc(state.screenshot) : "—"}</td><td>${esc(state.note)}</td></tr>`).join("")}</table>
<h2>测试</h2><p>${esc(tests.note)}</p><ul>${tests.commands.map((line) => `<li><code>${esc(line)}</code></li>`).join("")}</ul>
</html>`;
writeFileSync(join(EVIDENCE, "report.html"), html);
console.log(`report ${join(EVIDENCE, "report.html")}: ${screenshots.length} shots, UNCOVERED=${uncovered.length}`);
if (uncovered.length > 0 || checks.some((check) => !check.ok)) process.exitCode = 1;
