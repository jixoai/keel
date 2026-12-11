#!/usr/bin/env node
// Programmatic regression for the Keel work IA design board (design/work-ia).
//
// It drives the real board in Chromium and asserts the project-settings scoping
// contract (heading/fields/draft/save target), the zero-session member empty
// state, folder/Board targeting, create retry, and 1440/768/390 geometry.
//
// Requirements:
//   - Playwright (or playwright-core) resolvable through PLAYWRIGHT_MODULE
//   - ImageMagick (`magick`) only for `--shots` (it reuses the existing footer)
//
// Run:
//   PLAYWRIGHT_MODULE=/path/to/node_modules/playwright \
//   CHROMIUM_PATH=/path/to/chrome-headless-shell \
//   node design/work-ia/verify.mjs [--shots]
//
// Exit code 0 = all assertions pass.

import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const require = createRequire(import.meta.url);
const here = dirname(fileURLToPath(import.meta.url));
const boardURL = pathToFileURL(resolve(here, "index.html")).href;
const shotsDir = resolve(here, "shots");

let playwright;
try {
  playwright = require(process.env.PLAYWRIGHT_MODULE || "playwright");
} catch (err) {
  console.error("Playwright is required. Set PLAYWRIGHT_MODULE to a playwright/playwright-core directory.");
  console.error(String(err && err.message ? err.message : err));
  process.exit(2);
}
const { chromium } = playwright;
const executablePath = process.env.CHROMIUM_PATH || undefined;

const checks = [];
function check(name, ok, detail = "") {
  checks.push({ name, ok: !!ok, detail });
  if (!ok) console.error(`FAIL  ${name}${detail ? " — " + detail : ""}`);
}
function eq(name, actual, expected) {
  check(name, Object.is(actual, expected), `expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
}
function includes(name, haystack, needle) {
  check(name, String(haystack || "").includes(needle), `${JSON.stringify(needle)} not in ${JSON.stringify(haystack || "")}`);
}
function noOverflow(name, el) {
  check(name, !!el && el.scrollWidth <= el.clientWidth, el ? `${el.scrollWidth}/${el.clientWidth}` : "element missing");
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function openBoard(context) {
  const page = await context.newPage();
  const consoleErrors = [];
  page.on("pageerror", (err) => consoleErrors.push("pageerror: " + String(err)));
  page.on("console", (msg) => { if (msg.type() === "error") consoleErrors.push("console: " + msg.text()); });
  await page.goto(boardURL);
  await page.waitForSelector("#app-screen .work");
  await sleep(120);
  return { page, consoleErrors };
}

async function openProjectSettings(page, projectId, action = "project-settings") {
  await page.locator(`[data-project-row="${projectId}"] .kebab`).evaluate((el) => el.click());
  await page.locator(`[data-menu-action="${action}"]`).evaluate((el) => el.click());
  await page.waitForSelector("#folder-title");
}

async function projectRows(page) {
  return page.evaluate(() => [...document.querySelectorAll("#app-screen [data-project-row]")].map((row) => ({
    id: row.dataset.projectRow,
    name: row.querySelector(".row-title")?.textContent.trim(),
    desc: row.querySelector(".row-sub")?.textContent.trim(),
  })));
}

async function chips(page, projectId) {
  return page.evaluate((pid) => [...document.querySelectorAll(`#app-screen [data-chip-project="${pid}"] .cn`)].map((el) => el.textContent.trim()), projectId);
}

async function runAudit(browser) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const { page, consoleErrors } = await openBoard(context);

  // Project rows only exist in Projects mode.
  await page.locator('[data-mode-tab="projects"]').click();
  await sleep(80);
  const before = await projectRows(page);
  eq("initial project count", before.length, 3);

  // --- P1: settings opened from 发布质检 is scoped to 发布质检 -------------
  await openProjectSettings(page, "prj-release", "project-settings");
  const releaseSheet = await page.evaluate(() => ({
    heading: document.querySelector("#folder-title")?.textContent.trim(),
    tab: document.querySelector(".sheet-tab.on")?.textContent.trim(),
    name: document.querySelector("[data-project-name]")?.value,
    desc: document.querySelector("[data-project-desc]")?.value,
    status: document.querySelector("#app-screen .readonly-value")?.textContent.trim(),
    openProject: window.keelBoard.state.openProject,
    draftId: window.keelBoard.state.projectDraft?.id,
    logo: window.keelBoard.state.logoDraft,
  }));
  eq("settings heading targets 发布质检", releaseSheet.heading, "项目设置 · 发布质检");
  eq("project-settings opens 基本 tab", releaseSheet.tab, "基本");
  eq("settings name field matches project", releaseSheet.name, "发布质检");
  eq("settings description field matches project", releaseSheet.desc, "发布前检查与回滚演练");
  eq("settings state stays on prj-release", releaseSheet.openProject, "prj-release");
  eq("settings draft is prj-release", releaseSheet.draftId, "prj-release");
  eq("settings logo follows project", JSON.stringify(releaseSheet.logo), JSON.stringify({ initial: "发", tone: "amber", shape: "circle" }));
  includes("settings status uses clicked project counts", releaseSheet.status, "2 Bot · 3 会话");

  // Rename 发布质检 and save: only that project and its chips change.
  await page.locator("[data-project-name]").fill("发布质检 · 回归");
  await page.locator('[data-action="save-project"]').click();
  await sleep(80);
  const afterRelease = await projectRows(page);
  eq("overlay closes after save", await page.evaluate(() => window.keelBoard.state.overlay), null);
  eq("发布质检 row is renamed", afterRelease.find((p) => p.id === "prj-release")?.name, "发布质检 · 回归");
  eq("售后支持 row is unchanged", afterRelease.find((p) => p.id === "prj-support")?.name, "售后支持");
  eq("知识库整理 row is unchanged", afterRelease.find((p) => p.id === "prj-kb")?.name, "知识库整理");
  check("no other project changed",
    JSON.stringify(afterRelease.filter((p) => p.id !== "prj-release")) === JSON.stringify(before.filter((p) => p.id !== "prj-release")),
    JSON.stringify({ before, afterRelease }));

  await page.locator('[data-mode-tab="sessions"]').click();
  const releaseChips = await chips(page, "prj-release");
  check("发布质检 chips exist", releaseChips.length > 0, String(releaseChips.length));
  check("every 发布质检 chip is renamed", releaseChips.every((name) => name === "发布质检 · 回归"), JSON.stringify(releaseChips));
  check("no stale 发布质检 chip remains", !releaseChips.includes("发布质检"), JSON.stringify(releaseChips));

  // Re-open: the sheet must still target the renamed project (no stale draft).
  await page.locator('[data-mode-tab="projects"]').click();
  await openProjectSettings(page, "prj-release", "project-settings");
  eq("re-opened heading follows rename", await page.locator("#folder-title").textContent(), "项目设置 · 发布质检 · 回归");
  eq("re-opened name follows rename", await page.locator("[data-project-name]").inputValue(), "发布质检 · 回归");
  eq("re-opened draft stays prj-release", await page.evaluate(() => window.keelBoard.state.projectDraft?.id), "prj-release");
  await page.evaluate(() => window.keelBoard.closeOverlay());

  // --- P1: same contract for 知识库整理 -----------------------------------
  await openProjectSettings(page, "prj-kb", "project-settings");
  const kbSheet = await page.evaluate(() => ({
    heading: document.querySelector("#folder-title")?.textContent.trim(),
    name: document.querySelector("[data-project-name]")?.value,
    desc: document.querySelector("[data-project-desc]")?.value,
    draftId: window.keelBoard.state.projectDraft?.id,
    status: document.querySelector("#app-screen .readonly-value")?.textContent.trim(),
  }));
  eq("kb settings heading targets 知识库整理", kbSheet.heading, "项目设置 · 知识库整理");
  eq("kb settings name field matches project", kbSheet.name, "知识库整理");
  eq("kb settings description field matches project", kbSheet.desc, "FAQ、目录与文档维护");
  eq("kb settings draft is prj-kb", kbSheet.draftId, "prj-kb");
  includes("kb settings status uses clicked project counts", kbSheet.status, "3 Bot · 2 会话");

  await page.locator("[data-project-name]").fill("知识库整理 · 回归");
  await page.locator('[data-action="save-project"]').click();
  await sleep(80);
  const afterKB = await projectRows(page);
  eq("知识库整理 row is renamed", afterKB.find((p) => p.id === "prj-kb")?.name, "知识库整理 · 回归");
  eq("发布质检 keeps its rename", afterKB.find((p) => p.id === "prj-release")?.name, "发布质检 · 回归");
  eq("售后支持 stays untouched", afterKB.find((p) => p.id === "prj-support")?.name, "售后支持");
  check("no other project changed after kb save",
    JSON.stringify(afterKB.filter((p) => p.id !== "prj-kb")) === JSON.stringify(afterRelease.filter((p) => p.id !== "prj-kb")),
    JSON.stringify({ afterRelease, afterKB }));

  await page.locator('[data-mode-tab="sessions"]').click();
  const kbChips = await chips(page, "prj-kb");
  check("知识库整理 chips exist", kbChips.length > 0, String(kbChips.length));
  check("every 知识库整理 chip is renamed", kbChips.every((name) => name === "知识库整理 · 回归"), JSON.stringify(kbChips));
  check("no stale 知识库整理 chip remains", !kbChips.includes("知识库整理"), JSON.stringify(kbChips));

  // --- P3: zero-session project member ------------------------------------
  await page.locator('[data-mode-tab="projects"]').click();
  if (!(await page.locator('[data-project-row="prj-kb"]').evaluate((el) => el.classList.contains("open")))) {
    await page.locator('[data-project-row="prj-kb"] .row-hit').click();
    await sleep(80);
  }
  const zeroSession = await page.evaluate(() => {
    const row = document.querySelector('[data-project-bot="prj-kb:bot-docs"]');
    const empty = row?.nextElementSibling;
    return {
      aria: row?.querySelector(".row-hit")?.getAttribute("aria-label"),
      emptyClass: empty?.className,
      emptyText: empty?.textContent.trim(),
      kbMeta: document.querySelector('[data-project-row="prj-kb"] .row-meta')?.textContent.trim(),
    };
  });
  check("zero-session member row exists", !!zeroSession.aria, JSON.stringify(zeroSession));
  includes("zero-session member aria says 0 会话", zeroSession.aria, "0 个会话");
  includes("zero-session row renders the empty state", zeroSession.emptyClass, "project-empty-row");
  includes("zero-session row says 还没有会话", zeroSession.emptyText, "还没有会话");
  includes("kb project counts include the zero-session member", zeroSession.kbMeta, "3 Bot · 2 会话");

  // --- P1: folder and Board sheets target the clicked project -------------
  await openProjectSettings(page, "prj-kb", "project-settings");
  await page.locator('[data-sheet-tab="members"]').click();
  const members = await page.evaluate(() => [...document.querySelectorAll("#app-screen [data-member-bot]")].map((el) => ({
    id: el.dataset.memberBot,
    text: el.textContent.trim(),
  })));
  eq("kb member tab lists all 3 members", members.length, 3);
  includes("kb member tab shows zero-session text", members.find((m) => m.id === "bot-docs")?.text, "还没有会话");

  await page.locator('[data-sheet-tab="folders"]').click();
  const folderSheet = await page.evaluate(() => ({
    paths: [...document.querySelectorAll("#app-screen .folder-line .path")].map((el) => el.textContent.trim()),
    input: document.querySelector("[data-folder-path]")?.value,
    note: document.querySelector("#app-screen .sheet-body .board-note")?.textContent.trim(),
  }));
  eq("folder sheet uses kb mount", folderSheet.paths[0], "/srv/keel/workspaces/acme/kb");
  eq("folder sheet second row uses kb mount", folderSheet.paths[1], "/srv/keel/workspaces/acme/kb/exports");
  eq("folder path input defaults to kb archive", folderSheet.input, "/srv/keel/workspaces/acme/kb/archive");
  includes("folder note names the kb mount", folderSheet.note, "/srv/keel/workspaces/acme/kb");

  // A path outside the kb mount is rejected; a path inside it is accepted.
  await page.locator("[data-folder-path]").fill("/srv/keel/workspaces/acme/support/archive");
  await page.locator('[data-action="add-folder"]').click();
  const folderError = await page.evaluate(() => window.keelBoard.state.folderSheetError);
  includes("foreign mount is rejected with the kb root", folderError, "/srv/keel/workspaces/acme/kb");
  await page.locator("[data-folder-path]").fill("/srv/keel/workspaces/acme/kb/archive");
  await page.locator('[data-action="add-folder"]').click();
  eq("kb child path is accepted", await page.evaluate(() => window.keelBoard.state.folderSheetError), "");

  await page.locator('[data-sheet-tab="board"]').click();
  const boardTab = await page.evaluate(() => ({
    channel: document.querySelector("#app-screen .sheet-body .readonly-value")?.textContent.trim(),
    buttonProject: document.querySelector('#app-screen [data-overlay-open="boards"]')?.dataset.overlayProject,
  }));
  eq("board tab channel is kb scoped", boardTab.channel, "#acme-kb");
  eq("board tab passes the project id", boardTab.buttonProject, "prj-kb");
  await page.locator('#app-screen [data-overlay-open="boards"]').click();
  const boardSheet = await page.evaluate(() => ({
    heading: document.querySelector("#board-title")?.textContent.trim(),
    sub: document.querySelector("#app-screen .sheet-head .sub")?.textContent.trim(),
    channel: document.querySelector("#app-screen .sheet-body .inp")?.value,
    items: [...document.querySelectorAll("#app-screen .board-item .path")].map((el) => el.textContent.trim()),
    openProject: window.keelBoard.state.openProject,
  }));
  eq("board sheet heading", boardSheet.heading, "项目 Board");
  includes("board sheet names the project", boardSheet.sub, "知识库整理 · 回归");
  eq("board sheet channel is kb scoped", boardSheet.channel, "#acme-kb");
  check("board sheet items use the kb channel", boardSheet.items.every((item) => item.startsWith("#acme-kb/")), JSON.stringify(boardSheet.items));
  eq("board sheet keeps prj-kb open", boardSheet.openProject, "prj-kb");
  await page.evaluate(() => window.keelBoard.closeOverlay());

  // --- create-failure retry still works -----------------------------------
  await page.evaluate(() => window.keelBoard.setCreateVariant("failure"));
  await page.waitForSelector('.sheet-foot [data-action="create-project"]');
  await page.locator('.sheet-foot [data-action="create-project"]').click();
  const retryState = await page.evaluate(() => ({
    overlay: window.keelBoard.state.overlay,
    loading: window.keelBoard.state.createDraft.loading,
    label: document.querySelector('.sheet-foot [data-action="create-project"]')?.textContent.trim(),
    disabled: document.querySelector('.sheet-foot [data-action="create-project"]')?.disabled,
  }));
  eq("retry enters the create overlay", retryState.overlay, "create");
  eq("retry sets loading", retryState.loading, true);
  includes("retry button says 创建中…", retryState.label, "创建中");
  eq("retry button is disabled while loading", retryState.disabled, true);
  await page.waitForFunction(() => window.keelBoard.state.overlay === null, null, { timeout: 3000 });
  includes("retry succeeds with a toast", await page.locator(".app-toast").textContent(), "项目已创建");

  // --- geometry unchanged at 1440 / 768 / 390 -----------------------------
  await page.reload();
  await page.waitForSelector("#app-screen .work");
  await sleep(120);
  const geometry = await page.evaluate(() => {
    const size = (el) => el ? { w: el.offsetWidth, h: el.offsetHeight, sw: el.scrollWidth, cw: el.clientWidth } : null;
    const app = document.querySelector("#app-screen");
    const tablet = document.querySelector("#tablet-screen");
    const mobile = document.querySelector("#mobile-row-1 .mobile-cell:nth-child(1) .m-app");
    return {
      app: size(app),
      rail: size(app?.querySelector(".rail")),
      work: size(app?.querySelector(".work")),
      chat: size(app?.querySelector(".chat")),
      tablet: size(tablet),
      tabletRail: size(tablet?.querySelector(".rail")),
      tabletWork: size(tablet?.querySelector(".work")),
      tabletChat: size(tablet?.querySelector(".chat")),
      mobile: size(mobile),
    };
  });
  check("1440 app is 1440×900", geometry.app?.w === 1440 && geometry.app?.h === 900, JSON.stringify(geometry.app));
  eq("1440 rail width", geometry.rail?.w, 208);
  eq("1440 work panel width", geometry.work?.w, 360);
  eq("1440 chat width", geometry.chat?.w, 872);
  noOverflow("1440 app has no horizontal overflow", { scrollWidth: geometry.app?.sw, clientWidth: geometry.app?.cw });
  check("768 frame is 768×1024", geometry.tablet?.w === 768 && geometry.tablet?.h === 1024, JSON.stringify(geometry.tablet));
  eq("768 rail width", geometry.tabletRail?.w, 60);
  eq("768 work panel width", geometry.tabletWork?.w, 300);
  eq("768 chat width", geometry.tabletChat?.w, 408);
  noOverflow("768 frame has no horizontal overflow", { scrollWidth: geometry.tablet?.sw, clientWidth: geometry.tablet?.cw });
  check("390 frame is 390×844", geometry.mobile?.w === 390 && geometry.mobile?.h === 844, JSON.stringify(geometry.mobile));
  noOverflow("390 frame has no horizontal overflow", { scrollWidth: geometry.mobile?.sw, clientWidth: geometry.mobile?.cw });

  check("no console errors", consoleErrors.length === 0, JSON.stringify(consoleErrors));
  await context.close();
}

// --- screenshot refresh (affected frames only) -----------------------------
async function shot(page, name, selector, setup) {
  await page.goto(boardURL);
  await page.waitForSelector("#app-screen .work");
  await sleep(120);
  if (setup) await setup();
  await sleep(300);
  const tmpDir = mkdtempSync(join(tmpdir(), "keel-work-ia-shot-"));
  const contentPath = join(tmpDir, "content.png");
  const footerPath = join(tmpDir, "footer.png");
  const outputPath = join(shotsDir, `${name}.png`);
  const footerSource = join(shotsDir, name.startsWith("390-") ? "390-bots.png" : "1440-bots.png");
  try {
    await page.locator(selector).first().screenshot({ path: contentPath });
    const [srcW, srcH] = execFileSync("magick", ["identify", "-format", "%w %h", footerSource], { encoding: "utf8" }).trim().split(/\s+/).map(Number);
    const [outW, outH] = execFileSync("magick", ["identify", "-format", "%w %h", contentPath], { encoding: "utf8" }).trim().split(/\s+/).map(Number);
    check(`${name}: capture width matches footer`, outW === srcW, `${outW} vs ${srcW}`);
    // Element screenshots can round a fractional box up by 1 CSS px; keep the frame exact.
    const contentH = name.startsWith("390-") ? 1688 : 1800;
    check(`${name}: capture is tall enough`, outH >= contentH, `${outH} vs ${contentH}`);
    execFileSync("magick", [contentPath, "-crop", `${srcW}x${contentH}+0+0`, "+repage", contentPath]);
    execFileSync("magick", [footerSource, "-crop", `${srcW}x66+0+${srcH - 66}`, "+repage", footerPath]);
    execFileSync("magick", [contentPath, footerPath, "-append", outputPath]);
    const [finalW, finalH] = execFileSync("magick", ["identify", "-format", "%w %h", outputPath], { encoding: "utf8" }).trim().split(/\s+/).map(Number);
    const expectedH = contentH + 66;
    check(`${name}: final size ${srcW}×${expectedH}`, finalW === srcW && finalH === expectedH, `${finalW}×${finalH}`);
    console.log(`wrote ${outputPath} (${finalW}×${finalH})`);
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
}

async function runShots(browser) {
  const context = await browser.newContext({ viewport: { width: 1600, height: 1200 }, deviceScaleFactor: 2 });
  const page = await context.newPage();
  await shot(page, "1440-projects-tree", "#app-screen", async () => {
    await page.locator('[data-mode-tab="projects"]').click();
  });
  await shot(page, "1440-project-settings", "#app-screen", async () => {
    await page.locator('[data-mode-tab="projects"]').click();
    await openProjectSettings(page, "prj-release", "project-settings");
  });
  await shot(page, "1440-project-folders", "#app-screen", async () => {
    await page.locator('[data-mode-tab="projects"]').click();
    await openProjectSettings(page, "prj-release", "folders");
  });
  await shot(page, "1440-project-boards", "#app-screen", async () => {
    await page.locator('[data-mode-tab="projects"]').click();
    await openProjectSettings(page, "prj-release", "project-settings");
    await page.locator('[data-sheet-tab="board"]').click();
    await page.locator('#app-screen [data-overlay-open="boards"]').click();
  });
  await shot(page, "1440-project-jump-release", "#app-screen", async () => {
    await page.locator('[data-mode-tab="sessions"]').click();
    await page.locator('#app-screen button[data-chip-project="prj-release"]').first().click();
    await sleep(900);
  });
  await shot(page, "390-projects", "#mobile-row-1 .mobile-cell:nth-child(2) .m-app");
  await context.close();
}

const browser = await chromium.launch({ headless: true, executablePath });
try {
  await runAudit(browser);
  if (process.argv.includes("--shots")) await runShots(browser);
} finally {
  await browser.close();
}

const failed = checks.filter((c) => !c.ok);
console.log(`\n${checks.length - failed.length}/${checks.length} checks passed`);
if (failed.length) {
  console.error("Failed checks:");
  for (const f of failed) console.error(`- ${f.name}${f.detail ? " — " + f.detail : ""}`);
  process.exit(1);
}
