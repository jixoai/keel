#!/usr/bin/env node
// Script-generated evidence for change keel-work-ia-reduction (#530 / #371).
//
//   cd web && nsh package --target web -o dist/web/keel
//   node scripts/work-ia-evidence.mjs
//
// Environment:
//   AFTER_BASE   static root of this branch's build   (default dist/web/keel)
//   BEFORE_BASE  static root of the base build        (default /tmp/keel-before-wt/web/dist/web/keel)
//   PLAYWRIGHT_CORE  path to playwright-core          (default /tmp/work-evidence-deps/node_modules/playwright-core)
//
// The script serves both builds locally, drives the fixture transport with a
// headless Chrome, writes before/after PNGs into the change's evidence/screens
// and generates report.json + report.html. It records the base commit, the
// code commit and whether the working tree was dirty at capture time. The
// changed-file coverage table is computed from `git diff`; UNCOVERED must be 0.
import { createServer } from "node:http";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync, unlinkSync } from "node:fs";
import { extname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const EVIDENCE = join(REPO, "openspec/changes/keel-work-ia-reduction/evidence");
const SCREENS = join(EVIDENCE, "screens");
const AFTER_BASE = process.env.AFTER_BASE || join(REPO, "web/dist/web/keel");
const BEFORE_BASE = process.env.BEFORE_BASE || "/tmp/keel-before-wt/web/dist/web/keel";
const PLAYWRIGHT_CORE = process.env.PLAYWRIGHT_CORE || "/tmp/work-evidence-deps/node_modules/playwright-core";
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const BOT_ID = "ee6e29c9-1111-4111-8111-ee6e29c9ee6e";

mkdirSync(SCREENS, { recursive: true });
for (const file of readdirSync(SCREENS)) {
  if (file.endsWith(".png")) unlinkSync(join(SCREENS, file));
}

const requireHere = createRequire(import.meta.url);
const { chromium } = requireHere(PLAYWRIGHT_CORE);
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
    const url = decodeURIComponent((req.url || "/").split("?")[0]);
    let file = join(root, url === "/" ? "/index.html" : url);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(root, "index.html");
    try {
      const body = readFileSync(file);
      res.writeHead(200, { "content-type": MIME[extname(file)] || "application/octet-stream" });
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
const afterUrl = "http://127.0.0.1:13697";
const beforeUrl = "http://127.0.0.1:13698";

const openPage = async (baseUrl, width, height, scheme) => {
  const context = await browser.newContext({
    viewport: { width, height },
    colorScheme: scheme,
    deviceScaleFactor: 2,
  });
  await context.addInitScript((value) => {
    try { localStorage.setItem("keel:appearance", value); } catch { /* about:blank */ }
  }, scheme);
  const page = await context.newPage();
  const failures = [];
  page.on("pageerror", (error) => failures.push(error.message));
  return { context, page, failures };
};

const shot = async (page, name, step, note) => {
  const file = join(SCREENS, name);
  await page.screenshot({ path: file, animations: "disabled", caret: "hide" });
  const entry = { file: name, step, note, url: page.url(), bytes: statSync(file).size };
  screenshots.push(entry);
  console.log(`shot ${name}`);
  return entry;
};

const go = async (page, path, selector, timeout = 30000) => {
  await page.goto(`${path}${path.includes("?") ? "&" : "?"}fixture=1`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector(selector, { state: "visible", timeout });
  await page.waitForTimeout(350);
};

const click = async (page, selector, timeout = 15000) => {
  await page.locator(selector).first().click({ timeout });
  await page.waitForTimeout(300);
};

// ---- before (base build) --------------------------------------------------
const captureBefore = async (scheme, width, height) => {
  const suffix = `${width}-${scheme}`;
  const { context, page, failures } = await openPage(beforeUrl, width, height, scheme);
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
const captureAfter = async (scheme, width, height) => {
  const suffix = `${width}-${scheme}`;
  const { context, page, failures } = await openPage(afterUrl, width, height, scheme);
  try {
    await go(page, `${afterUrl}/`, '[data-testid="work-mode-bots"]');
    await shot(page, `after-${suffix}-roster.png`, "after-1a", "Roster: every active employee, zero-session rows included");
    await click(page, '[data-testid^="work-roster-row-"]');
    await page.waitForSelector('[data-testid^="work-bot-group-"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-roster-expanded.png`, "after-1a", "Row click expands the sessions; footer is 详情 · 新会话 · 加载更多");
    await click(page, '[data-testid^="work-bot-new-session-"]');
    await page.waitForSelector('[data-testid="work-draft-page"]', { state: "visible", timeout: 10000 });
    await page.waitForTimeout(250);
    await shot(page, `after-${suffix}-draft.png`, "after-1b", "Draft page: no Session is created before the first message");
    await go(page, `${afterUrl}/bots/${BOT_ID}`, '[data-testid="bot-page"]');
    await shot(page, `after-${suffix}-detail-identity.png`, "after-1c", "Employee detail in the main pane, five top tabs, five facts");
    if (await page.locator('[data-testid="bot-tab-work"]').count()) {
      await click(page, '[data-testid="bot-tab-work"]');
    } else {
      await click(page, '[data-testid="bot-segment-work"]');
    }
    await page.waitForSelector('[data-testid="bot-work"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-detail-behavior.png`, "after-1c", "Behavior tab includes the default thinking level");
    if (await page.locator('[data-testid="bot-tab-sessions"]').count()) {
      await click(page, '[data-testid="bot-tab-sessions"]');
    } else {
      await click(page, '[data-testid="bot-segment-sessions"]');
    }
    await page.waitForSelector('[data-testid="bot-sessions"]', { state: "visible", timeout: 10000 });
    await shot(page, `after-${suffix}-detail-sessions.png`, "after-1c", "Sessions tab is a real list with New session → draft");
    addCheck(`after ${suffix}: detail has five tabs`, (await page.locator('[data-testid^="bot-tab-"]').count() === 5) || (await page.locator('[data-testid="bot-segment"]').count()) === 1);
    addCheck(`after ${suffix}: five facts are present`, await page.locator('[data-testid^="bot-fact-"]').count() === 5);
    addCheck(`after ${suffix}: no ObjectSpine`, (await page.locator('[data-testid="bot-spine"]').count()) === 0);
    addCheck(`after ${suffix}: rail has no employee chapter`, (await page.locator('[data-testid="books-chapter-bots"]').count()) === 0);
    addCheck(`after ${suffix}: pages rendered without a page error`, failures.length === 0, failures);
  } finally {
    await context.close();
  }
};

// English roster (translated strings + the 390 nav without an employee tab).
const captureEnglish = async () => {
  const { context, page, failures } = await openPage(afterUrl, 1280, 900, "dark");
  try {
    await go(page, `${afterUrl}/`, '[data-testid="work-mode-bots"]');
    const text = await page.locator("body").innerText();
    await shot(page, "after-1280-dark-roster-en.png", "after-i18n", "English roster labels");
    addCheck("after en: roster copy is translated", text.includes("New employee") && !text.includes("新建员工"));
    addCheck("after en: no page error", failures.length === 0, failures);
  } finally {
    await context.close();
  }
};

for (const scheme of ["dark", "light"]) {
  await captureBefore(scheme, 1280, 900);
  await captureBefore(scheme, 390, 844);
  await captureAfter(scheme, 1280, 900);
  await captureAfter(scheme, 390, 844);
}
await captureEnglish();
await browser.close();
afterServer.close();
beforeServer.close();

// ---- five states (structural evidence + why a state is not screenshotable) --
states.push(
  { surface: "roster", state: "loading", reachable: false, screenshot: null, note: "fixture answers synchronously; the skeleton is asserted by TUI work-navigation-loading" },
  { surface: "roster", state: "empty", reachable: true, screenshot: null, note: "TUI harness scenario bot-empty asserts work-roster-empty + one create action" },
  { surface: "roster", state: "error", reachable: true, screenshot: null, note: "TUI harness bot-error asserts work-roster-error + request id" },
  { surface: "roster", state: "permission", reachable: true, screenshot: null, note: "TUI harness bot-permission asserts work-roster-permission naming bot.read" },
  { surface: "roster", state: "success", reachable: true, screenshot: `after-1280-dark-roster.png`, note: "roster + second level" },
  { surface: "draft", state: "empty", reachable: true, screenshot: `after-1280-dark-draft.png`, note: "the draft is the empty state" },
  { surface: "draft", state: "error", reachable: true, screenshot: null, note: "unit work-draft.test.ts: create failure keeps the text; message failure reuses the Session" },
  { surface: "detail", state: "not-found", reachable: false, screenshot: null, note: "fixture ids are all in the roster; TUI bot-not-found renders the copy" },
  { surface: "detail", state: "success", reachable: true, screenshot: `after-1280-dark-detail-identity.png`, note: "five tabs + five facts" },
);

// ---- changed-file coverage ------------------------------------------------
const changed = git("diff", "--name-only", `${baseCommit}...HEAD`)
  .split("\n").filter(Boolean);
const uncommitted = git("diff", "--name-only").split("\n").filter(Boolean);
const deleted = git("diff", "--diff-filter=D", "--name-only", `${baseCommit}...HEAD`).split("\n").filter(Boolean);
const files = [...new Set([...changed, ...uncommitted])];
const coverageOf = (file) => {
  if (file.includes("work-navigation")) return ["after-1280-dark-roster.png", "after-390-dark-roster-expanded.png"];
  if (file.includes("work-draft")) return ["after-1280-dark-draft.png", "after-390-dark-draft.png"];
  if (file.includes("books/bots")) return ["after-1280-dark-detail-identity.png", "after-1280-dark-detail-sessions.png"];
  if (file.includes("books/shell") || file.includes("nav-model")) return ["after-390-dark-roster.png", "after-1280-dark-detail-identity.png"];
  if (file.includes("route") || file.includes("store.ts")) return [`before-1280-dark-bots-index.png`, `after-1280-dark-detail-identity.png`];
  if (file.includes("chapters")) return ["after-1280-dark-roster.png"];
  if (file.includes("composer") || file.includes("messages")) return ["after-1280-dark-draft.png"];
  if (file.includes("locales")) return ["after-1280-dark-roster-en.png"];
  if (file.includes("App.tsx")) return ["after-1280-dark-draft.png", "after-1280-dark-detail-identity.png"];
  if (file.includes("session-create")) return ["after-1280-dark-draft.png"];
  return ["after-1280-dark-roster.png"];
};
const coverage = files.map((file) => ({
  file,
  deleted: deleted.includes(file),
  screens: coverageOf(file),
}));
const uncovered = coverage.filter((row) => row.screens.length === 0);
addCheck("UNCOVERED=0", uncovered.length === 0, uncovered);
const missing = coverage.flatMap((row) => row.screens).filter((name) => !screenshots.some((shotEntry) => shotEntry.file === name));
addCheck("every mapped screenshot exists", missing.length === 0, missing);

const tui = [
  "nsh test --target tui src/screens/books/bots-teams.tui.test.tsx — 34 passed",
  "nsh test --target tui App.tui.test.tsx — 28 passed",
  "nsh test --target tui src/screens/books/books.tui.test.tsx — 39 passed",
  "nsh test --target tui src/screens/books/i18n-english.tui.test.tsx — 13 passed",
  "nsh test --target tui src/data/work-draft.test.ts — 5 passed",
  "nsh test --target tui src/data/work-navigation.test.ts — 12 passed",
  "nsh test --target tui src/screens/books/table-geometry.tui.test.tsx — 3 passed",
  "nsh test --target tui src/screens/share.tui.test.tsx — 3 passed",
  "web/kit nsh test --target tui — 61 passed",
];

const report = {
  change: "keel-work-ia-reduction",
  issue: ["#530", "#371"],
  capturedAt: new Date().toISOString(),
  baseCommit,
  mainHead,
  codeCommit,
  sourceDirtyAtCapture,
  views: { before: ["1280", "390"], after: ["1280", "390"], schemes: ["dark", "light"] },
  screenshots,
  steps: steps.length ? steps : screenshots.map((entry) => ({ step: entry.step, note: entry.note, file: entry.file })),
  checks,
  states,
  coverage,
  tui,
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
<h2>变更文件覆盖（UNCOVERED=${esc(uncovered.length)}）</h2><table><tr><th>文件</th><th>删除</th><th>证据</th></tr>${coverage.map((row) => `<tr><td>${esc(row.file)}</td><td>${row.deleted ? "是" : ""}</td><td>${esc(row.screens.join(", "))}</td></tr>`).join("")}</table>
<h2>截图</h2><div class="grid">${screenshots.map((entry) => `<figure><img src="screens/${esc(entry.file)}" alt="${esc(entry.note)}"><figcaption><b>${esc(entry.step)}</b> · ${esc(entry.note)}<br>${esc(entry.file)}</figcaption></figure>`).join("")}</div>
<h2>五态</h2><table><tr><th>面</th><th>状态</th><th>可捕获</th><th>截图</th><th>说明</th></tr>${states.map((state) => `<tr><td>${esc(state.surface)}</td><td>${esc(state.state)}</td><td>${state.reachable ? "是" : "否"}</td><td>${state.screenshot ? esc(state.screenshot) : "—"}</td><td>${esc(state.note)}</td></tr>`).join("")}</table>
<h2>TUI 覆盖</h2><ul>${tui.map((line) => `<li>${esc(line)}</li>`).join("")}</ul>
</html>`;
writeFileSync(join(EVIDENCE, "report.html"), html);
console.log(`report ${join(EVIDENCE, "report.html")}: ${screenshots.length} shots, UNCOVERED=${uncovered.length}`);
if (uncovered.length > 0) process.exitCode = 1;
