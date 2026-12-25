#!/usr/bin/env node
// Programmatic regression for the Keel work IA design board (design/work-ia).
//
// It drives the real board in Chromium and asserts the confirmed #195 model:
// three-mode projection, shared-only-Sessions, explicit members, orthogonal
// Device/Sandbox associations, Pin drag/keyboard/409, composite Logo, CLI text,
// and 1440/768/390 geometry.
//
// Requirements:
//   - Playwright (or playwright-core) resolvable through PLAYWRIGHT_MODULE
//   - ImageMagick (`magick`) only for `--shots`
//
// Run:
//   PLAYWRIGHT_MODULE=/path/to/node_modules/playwright \
//   CHROMIUM_PATH=/path/to/chrome-headless-shell \
//   node design/work-ia/verify.mjs [--shots]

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

async function openMenu(page, menuSelector, action) {
  await page.locator(menuSelector).first().evaluate((el) => el.click());
  await page.locator(`[data-menu-action="${action}"]`).evaluate((el) => el.click());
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

  // --- confirmed: no filters; shared only in Sessions ----------------------
  eq("Bots has no filter row", await page.locator("#app-screen .filter").count(), 0);
  eq("Bots has 4 visible bots", await page.locator('#app-screen [data-kind="bot"]').count(), 4);
  eq("Bots excludes shared s9", await page.locator('#app-screen [data-row][data-id="s9"]').count(), 0);
  includes("Bots sort label", await page.locator("#app-screen .list-head .sort").first().textContent(), "按你最近发言");
  includes("Bots zero-session footer", await page.locator("#app-screen .bot-zero-foot").textContent(), "还有 3 个 Bot 没有会话");
  await page.locator("#app-screen [data-search]").fill("文档校对");
  await sleep(60);
  const zeroBot = await page.evaluate(() => {
    const row = document.querySelector('#app-screen [data-zero-bot="bot-docs"]');
    return { count: document.querySelectorAll('#app-screen [data-zero-bot]').length, text: row?.querySelector(".row-sub")?.textContent.trim(), aria: row?.querySelector(".row-hit")?.getAttribute("aria-label") };
  });
  eq("Bots search finds a zero-session Bot", zeroBot.count, 1);
  includes("zero-session Bot row explains empty", zeroBot.text, "这个 Bot 还没有会话");
  includes("zero-session Bot aria explains empty", zeroBot.aria, "这个 Bot 还没有会话");
  includes("zero-session Bot action line is visible before click", await page.locator('#app-screen [data-zero-bot="bot-docs"] + .session-group').textContent(), "这个 Bot 还没有会话");
  await page.locator("#app-screen [data-search]").fill("");
  await sleep(60);
  eq("clearing search restores 4 bots", await page.locator('#app-screen [data-kind="bot"]').count(), 4);
  await page.locator('[data-mode-tab="sessions"]').click();
  eq("Sessions still has no filter row", await page.locator("#app-screen .filter").count(), 0);
  eq("Sessions includes shared s9", await page.locator('#app-screen [data-row][data-id="s9"]').count(), 1);
  eq("shared row is marked", await page.locator('#app-screen [data-shared="1"]').count(), 1);
  includes("shared row has badge", await page.locator('#app-screen [data-id="s9"] .row-title-line').textContent(), "共享");

  // --- P1 regression: settings target and isolation ------------------------
  await page.locator('[data-mode-tab="projects"]').click();
  const before = await projectRows(page);
  eq("initial project count", before.length, 3);
  eq("Projects renders no count strip", await page.locator("#app-screen .list-head .count").count(), 0);
  await openProjectSettings(page, "prj-release", "project-settings");
  const releaseSheet = await page.evaluate(() => ({
    heading: document.querySelector("#folder-title")?.textContent.trim(),
    tabs: [...document.querySelectorAll("#app-screen .sheet-tab")].map((el) => el.textContent.trim()),
    tab: document.querySelector("#app-screen .sheet-tab.on")?.textContent.trim(),
    name: document.querySelector("[data-project-name]")?.value,
    desc: document.querySelector("[data-project-desc]")?.value,
    status: document.querySelector("#app-screen .readonly-value")?.textContent.trim(),
    openProject: window.keelBoard.state.openProject,
    draftId: window.keelBoard.state.projectDraft?.id,
    logoText: document.querySelector("#app-screen [data-logo-text]")?.value,
    logoPattern: document.querySelector("#app-screen [data-logo-pattern].on")?.textContent.trim(),
  }));
  eq("settings heading targets 发布质检", releaseSheet.heading, "项目设置 · 发布质检");
  eq("project settings tabs", JSON.stringify(releaseSheet.tabs), JSON.stringify(["基本", "成员", "Sandbox", "Board"]));
  eq("project-settings opens 基本 tab", releaseSheet.tab, "基本");
  eq("settings name field matches project", releaseSheet.name, "发布质检");
  eq("settings description field matches project", releaseSheet.desc, "发布前检查与回滚演练");
  eq("settings state stays on prj-release", releaseSheet.openProject, "prj-release");
  eq("settings draft is prj-release", releaseSheet.draftId, "prj-release");
  eq("composite logo text follows project", releaseSheet.logoText, "发布");
  eq("composite logo pattern follows project", releaseSheet.logoPattern, "斜纹");
  includes("settings status uses project counts", releaseSheet.status, "2 Bot · 3 会话 · 1 Sandbox");

  // Rename and composite logo save: only the target project changes.
  await page.locator("#app-screen [data-logo-pattern='dots']").click();
  await page.locator("#app-screen [data-logo-scale='1.2']").click();
  await page.locator("#app-screen [data-logo-text]").fill("发布🚀");
  await page.locator("[data-project-name]").fill("发布质检 · 回归");
  await page.locator('[data-action="save-project"]').click();
  await sleep(100);
  const afterRelease = await projectRows(page);
  eq("overlay closes after save", await page.evaluate(() => window.keelBoard.state.overlay), null);
  eq("发布质检 row is renamed", afterRelease.find((p) => p.id === "prj-release")?.name, "发布质检 · 回归");
  eq("售后支持 row is unchanged", afterRelease.find((p) => p.id === "prj-support")?.name, "售后支持");
  eq("知识库整理 row is unchanged", afterRelease.find((p) => p.id === "prj-kb")?.name, "知识库整理");
  check("no other project changed",
    JSON.stringify(afterRelease.filter((p) => p.id !== "prj-release")) === JSON.stringify(before.filter((p) => p.id !== "prj-release")),
    JSON.stringify({ before, afterRelease }));
  const logoState = await page.evaluate(() => {
    const row = document.querySelector('#app-screen [data-project-row="prj-release"]');
    return { text: row?.querySelector(".logo-text")?.textContent, pattern: row?.querySelector(".logo-pattern")?.className, bg: row?.querySelector(".project-logo")?.getAttribute("style") };
  });
  eq("saved logo text updates row", logoState.text, "发布🚀");
  includes("saved logo pattern updates row", logoState.pattern, "pattern-dots");
  includes("saved logo gradient updates row", logoState.bg, "linear-gradient");
  await page.locator('[data-mode-tab="sessions"]').click();
  const releaseChips = await chips(page, "prj-release");
  check("every 发布质检 chip is renamed", releaseChips.length > 0 && releaseChips.every((name) => name === "发布质检 · 回归"), JSON.stringify(releaseChips));
  const miniLogoStyle = await page.evaluate(() => document.querySelector('#app-screen [data-chip-project="prj-release"] .cl')?.getAttribute("style"));
  check("14px chip logo uses a solid tone, not the 40–64px gradient", !!miniLogoStyle && !miniLogoStyle.includes("gradient"), String(miniLogoStyle));

  // Re-open: no stale draft.
  await page.locator('[data-mode-tab="projects"]').click();
  await openProjectSettings(page, "prj-release", "project-settings");
  eq("re-opened heading follows rename", await page.locator("#folder-title").textContent(), "项目设置 · 发布质检 · 回归");
  eq("re-opened logo follows save", await page.locator("#app-screen [data-logo-text]").inputValue(), "发布🚀");
  await page.evaluate(() => window.keelBoard.closeOverlay());

  // --- Project Sandbox association ----------------------------------------
  await openProjectSettings(page, "prj-release", "folders");
  const sbxTab = await page.evaluate(() => ({
    tab: document.querySelector("#app-screen .sheet-tab.on")?.textContent.trim(),
    rows: [...document.querySelectorAll("#app-screen [data-project-sandbox]")].map((el) => el.dataset.projectSandbox),
    addr: document.querySelector("#app-screen [data-project-sandbox] .assoc-addr")?.textContent.trim(),
  }));
  eq("project menu opens Sandbox tab", sbxTab.tab, "Sandbox");
  eq("project has its Sandbox", JSON.stringify(sbxTab.rows), JSON.stringify(["sbx-local-release"]));
  includes("project Sandbox row shows address", sbxTab.addr, "sandbox://local/release");
  await page.locator('[data-action="add-project-sandbox"]').click();
  await page.waitForSelector("#sandbox-picker-title");
  await page.locator("[data-picker-access]").selectOption("read,write,delete");
  await page.locator('[data-picker-sandbox="sbx-local-kb"] [data-action="toggle-sandbox-pick"]').click();
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await openProjectSettings(page, "prj-release", "folders");
  eq("project association added via picker", await page.locator("#app-screen [data-project-sandbox]").count(), 2);
  eq("project picker access is persisted", await page.locator('#app-screen [data-project-sandbox="sbx-local-kb"] select').inputValue(), "read,write,delete");
  await page.locator('#app-screen [data-action="remove-project-sandbox"][data-sandbox="sbx-local-kb"]').click();
  eq("project association removed", await page.locator("#app-screen [data-project-sandbox]").count(), 1);
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await openProjectSettings(page, "prj-kb", "folders");
  const readOnlyAssociation = await page.evaluate(() => {
    const select = document.querySelector('#app-screen [data-project-sandbox="sbx-local-kb"] select');
    return { value: select?.value, label: select?.selectedOptions?.[0]?.textContent.trim() };
  });
  eq("read-only project association stores read", readOnlyAssociation.value, "read");
  eq("read-only project association renders 只读", readOnlyAssociation.label, "只读");
  await page.locator('#app-screen [data-project-sandbox="sbx-local-kb"] select').selectOption("read,write");
  await sleep(50);
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await openProjectSettings(page, "prj-kb", "folders");
  eq("project Sandbox access edit persists", await page.locator('#app-screen [data-project-sandbox="sbx-local-kb"] select').inputValue(), "read,write");
  await page.locator('#app-screen [data-project-sandbox="sbx-local-kb"] select').selectOption("read");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.evaluate(() => window.keelBoard.setProjectReadonly(true));
  await openProjectSettings(page, "prj-release", "project-settings");
  await page.locator('#app-screen [data-sheet-tab="members"]').click();
  eq("read-only settings hide add-member action", await page.locator('#app-screen [data-action="add-member"]').count(), 0);
  includes("read-only settings explain member actions", await page.locator("#app-screen .sheet-body").textContent(), "只读：需要「管理项目」能力");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.evaluate(() => window.keelBoard.setProjectReadonly(false));

  // --- Zero-session member -------------------------------------------------
  if (!(await page.locator('[data-project-row="prj-kb"]').evaluate((el) => el.classList.contains("open")))) {
    await page.locator('[data-project-row="prj-kb"] .row-hit').click();
    await sleep(80);
  }
  const zeroSession = await page.evaluate(() => {
    const row = document.querySelector('[data-project-bot="prj-kb:bot-docs"]');
    const empty = row?.nextElementSibling;
    return { aria: row?.querySelector(".row-hit")?.getAttribute("aria-label"), emptyClass: empty?.className, emptyText: empty?.textContent.trim(), kbMeta: document.querySelector('[data-project-row="prj-kb"] .row-meta')?.textContent.trim() };
  });
  includes("zero-session member aria", zeroSession.aria, "0 个会话");
  includes("zero-session empty state", zeroSession.emptyClass, "project-empty-row");
  includes("zero-session text", zeroSession.emptyText, "还没有会话");
  includes("kb count includes zero-session member", zeroSession.kbMeta, "3 Bot · 2 会话");

  // --- Device / Sandbox manager -------------------------------------------
  await page.locator('#app-screen [data-overlay-open="devices"]').click();
  await page.waitForSelector("#devices-title");
  eq("device manager opens", await page.locator("#devices-title").textContent(), "设备与 Sandbox");
  eq("device list count", await page.locator("#app-screen [data-device-row]").count(), 3);
  includes("device note names OwnerBot", await page.locator("#app-screen .sheet-body .board-note").first().textContent(), "OwnerBot");
  await page.locator('[data-device-tab="sandboxes"]').click();
  eq("sandbox tree count", await page.locator("#app-screen [data-sandbox-row]").count(), 7);
  eq("sandbox tree shows device roots", await page.locator('#app-screen [data-sandbox-row="sbx-local-root"]').count(), 1);
  await page.locator('[data-overlay-open="sandbox-create"]').click();
  await page.waitForSelector("#sandbox-create-title");
  await page.locator("[data-sandbox-name]").fill("回归校验");
  await page.locator("[data-sandbox-paths]").fill("/srv/keel/check");
  await page.locator("[data-action='add-sandbox']").click();
  await sleep(100);
  eq("Sandbox created", await page.locator("#app-screen [data-sandbox-row]").count(), 8);
  includes("Sandbox create toast", await page.locator(".app-toast").textContent(), "sandbox://local/回归校验");
  await page.locator('[data-overlay-open="sandbox-create"]').click();
  await page.locator("[data-sandbox-name]").fill("回归校验");
  await page.locator("[data-action='add-sandbox']").click();
  await sleep(80);
  includes("duplicate Sandbox name returns sandbox_exists", await page.locator("#app-screen .submit-error").last().textContent(), "sandbox_exists");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.locator('#app-screen [data-overlay-open="devices"]').click();
  await page.locator('[data-device-tab="sandboxes"]').click();
  eq("duplicate Sandbox is not suffix-created", await page.locator("#app-screen [data-sandbox-row]").count(), 8);
  await page.locator('[data-device-tab="devices"]').click();
  await page.locator('[data-overlay-open="device-add"]').click();
  await page.locator("[data-device-name]").fill("回归设备");
  await page.locator("[data-device-address]").fill("http://not-ssh");
  await page.locator("[data-action='probe-device-draft']").click();
  await sleep(80);
  includes("invalid device address returns device_probe_failed", await page.locator("#app-screen .submit-error").textContent(), "device_probe_failed");
  eq("add device stays disabled after failed probe", await page.locator("[data-action='add-device']").isDisabled(), true);
  await page.locator("[data-device-address]").fill("ssh://root@10.0.4.99:22");
  eq("add device disabled before probe", await page.locator("[data-action='add-device']").isDisabled(), true);
  await page.locator("[data-action='probe-device-draft']").click();
  await sleep(550);
  eq("probe reaches ready", await page.evaluate(() => window.keelBoard.state.deviceDraft.probe), "ready");
  await page.locator("[data-action='add-device']").click();
  await sleep(100);
  eq("device added", await page.locator("#app-screen [data-device-row]").count(), 4);
  const addedDevice = await page.evaluate(() => {
    const row = [...document.querySelectorAll("#app-screen [data-device-row]")].find((el) => el.textContent.includes("回归设备"));
    return { id: row?.dataset.deviceRow, addr: row?.querySelector(".addr")?.textContent.trim() };
  });
  includes("added device keeps SSH target", addedDevice.addr, "ssh://root@10.0.4.99:22");
  await page.locator('[data-overlay-open="device-add"]').click();
  await page.locator("[data-device-name]").fill("重复设备");
  await page.locator("[data-device-address]").fill("ssh://root@10.0.4.99:22");
  await page.locator("[data-action='probe-device-draft']").click();
  await sleep(80);
  includes("duplicate device address returns device_exists", await page.locator("#app-screen .submit-error").textContent(), "device_exists");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.locator('#app-screen [data-overlay-open="devices"]').click();
  await page.locator('[data-device-tab="sandboxes"]').click();
  includes("device tab syncs sandboxes URL", decodeURIComponent(await page.evaluate(() => location.search)), "overlay=sandboxes");
  const addedRoot = await page.evaluate((id) => {
    const group = document.querySelector(`#app-screen [data-device-group="${id}"]`);
    return { group: !!group, rootAddr: group?.querySelector(".sandbox-group-head .addr")?.textContent.trim(), rowText: group?.querySelector("[data-sandbox-row] .sbox-addr")?.textContent.trim() };
  }, addedDevice.id);
  check("added device has a Sandbox group", addedRoot.group, JSON.stringify(addedRoot));
  check("added device root is device:// not the SSH target", !!addedRoot.rootAddr && addedRoot.rootAddr.startsWith("device://") && !addedRoot.rootAddr.includes("ssh://"), JSON.stringify(addedRoot));
  includes("added device root Sandbox has empty parent", addedRoot.rowText, "父 —");
  await page.locator('#app-screen [data-sandbox-row="sbx-local-release"] [data-action="sandbox-grant"]').click();
  await page.waitForSelector("#sandbox-grant-title");
  await page.locator("[data-grant-bot]").selectOption("bot-kb");
  await page.locator("[data-grant-access]").selectOption("read,write");
  await page.locator("[data-action='add-sandbox-grant']").click();
  await sleep(80);
  includes("sandbox grant added", await page.locator(".app-toast").textContent(), "已授权 · 知识库小助手");
  includes("grant sheet shows owner source", await page.locator("#sandbox-grant-title").textContent(), "授权 Sandbox");
  includes("grant list includes owner default access", await page.locator("#app-screen .sheet-body").last().textContent(), "所有者");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.locator('#app-screen [data-overlay-open="devices"]').click();
  await page.locator('[data-device-tab="devices"]').click();
  await page.locator(`#app-screen [data-action="remove-device"][data-device="${addedDevice.id}"]`).click();
  await page.waitForSelector('[data-confirm="device-remove"]');
  includes("device removal asks for confirmation", await page.locator("#app-screen .confirm p").textContent(), "无法恢复");
  await page.locator('[data-confirm="device-remove"]').click();
  await sleep(100);
  await page.locator('#app-screen [data-overlay-open="devices"]').click();
  await page.locator('[data-device-tab="devices"]').click();
  eq("device removed after child/session checks", await page.locator("#app-screen [data-device-row]").count(), 3);
  await page.locator('[data-device-tab="sandboxes"]').click();
  eq("removed device root sandbox is cascaded", await page.locator(`#app-screen [data-device-group="${addedDevice.id}"]`).count(), 0);
  eq("sandbox count after device removal", await page.locator("#app-screen [data-sandbox-row]").count(), 8);
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.locator('#app-screen [data-overlay-open="devices"]').click();
  await page.locator('[data-device-tab="sandboxes"]').click();
  await page.locator('[data-overlay-open="sandbox-create"]').click();
  await page.locator("[data-sandbox-name]").fill("owner-check");
  await page.locator("[data-sandbox-owner]").selectOption("bot-release");
  await page.locator("[data-action='add-sandbox']").click();
  await sleep(100);
  await page.evaluate(() => window.keelBoard.closeOverlay());

  // --- Bot extra sandbox ---------------------------------------------------
  await page.locator('[data-mode-tab="bots"]').click();
  await openMenu(page, '#app-screen [data-menu="bot"][data-id="bot-release"]', "bot-sandboxes");
  await page.waitForSelector("#bot-sandboxes-title");
  eq("bot panel title", await page.locator("#bot-sandboxes-title").textContent(), "Sandbox 授权");
  const botRows = await page.evaluate(() => [...document.querySelectorAll("#app-screen [data-bot-sandbox]")].map((el) => el.dataset.botSandbox));
  check("bot panel has project + extra sandbox", botRows.includes("sbx-local-release") && botRows.includes("sbx-prod-deploy"), JSON.stringify(botRows));
  const ownerPanel = await page.evaluate(() => {
    const label = [...document.querySelectorAll("#app-screen .field .fl")].find((el) => el.textContent.includes("有效 Sandbox"))?.textContent || "";
    const rows = [...document.querySelectorAll("#app-screen [data-bot-sandbox]")];
    const owner = rows.find((el) => el.textContent.includes("owner-check"));
    return { expected: Number((label.match(/\d+/) || [0])[0]), rowCount: rows.length, ownerSource: owner?.querySelector(".assoc-src")?.textContent.trim(), ownerPill: owner?.querySelector(".access-pill")?.textContent.trim() };
  });
  eq("Bot owner rows match the effective count", ownerPanel.rowCount, ownerPanel.expected);
  includes("owner-owned Sandbox is listed", ownerPanel.ownerSource, "所有者");
  eq("owner-owned Sandbox renders full access", ownerPanel.ownerPill, "读/写/删");
  await page.locator('[data-action="add-bot-sandbox"]').click();
  await page.waitForSelector("#sandbox-picker-title");
  await page.locator("[data-picker-access]").selectOption("read,write");
  await page.locator('[data-picker-sandbox="sbx-local-kb"] [data-action="toggle-sandbox-pick"]').click();
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await openMenu(page, '#app-screen [data-menu="bot"][data-id="bot-release"]', "bot-sandboxes");
  includes("bot extra grant added", await page.locator("#app-screen [data-bot-sandbox]").allTextContents().then((a) => a.join(" ")), "知识库工作区");
  eq("bot picker access is persisted", await page.locator('#app-screen [data-bot-sandbox="sbx-local-kb"] select').inputValue(), "read,write");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.locator("#app-screen [data-search]").fill("知识库小助手");
  await sleep(60);
  await openMenu(page, '#app-screen [data-menu="bot"][data-id="bot-kb"]', "bot-sandboxes");
  await page.waitForSelector("#bot-sandboxes-title");
  const kbDirectGrant = await page.evaluate(() => {
    const row = document.querySelector('#app-screen [data-bot-sandbox="sbx-local-release"]');
    const select = row?.querySelector("select");
    return { source: row?.querySelector(".assoc-src")?.textContent.trim(), value: select?.value, label: select?.selectedOptions?.[0]?.textContent.trim(), pill: row?.querySelector(".access-pill")?.textContent.trim() };
  });
  includes("direct grant writes Bot extra source", kbDirectGrant.source, "Bot 额外授权");
  eq("direct grant keeps chosen access", kbDirectGrant.value, "read,write");
  eq("direct grant renders the chosen 读写 label", kbDirectGrant.label, "读写");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.locator("#app-screen [data-search]").fill("");
  await sleep(60);

  // --- Session Bash Sandbox ------------------------------------------------
  await page.locator('[data-mode-tab="sessions"]').click();
  await openMenu(page, '#app-screen [data-row][data-kind="session"][data-id="s2"] .kebab', "session-sandboxes");
  await page.waitForSelector("#session-sandboxes-title");
  eq("session panel title", await page.locator("#session-sandboxes-title").textContent(), "Bash Sandbox");
  const sessionRows = await page.evaluate(() => [...document.querySelectorAll("#app-screen [data-session-sandbox]")].map((el) => ({ id: el.dataset.sessionSandbox, on: el.querySelector(".check")?.classList.contains("on"), access: el.querySelector(".access-pill")?.textContent.trim() })));
  check("session shows selected effective sandboxes", sessionRows.some((x) => x.id === "sbx-local-release" && x.on) && sessionRows.some((x) => x.id === "sbx-prod-deploy" && x.on), JSON.stringify(sessionRows));
  eq("session read-only grant renders 读", sessionRows.find((x) => x.id === "sbx-prod-deploy")?.access, "读");
  eq("session write grant renders 读/写", sessionRows.find((x) => x.id === "sbx-local-release")?.access, "读/写");
  const beforeToggle = sessionRows.find((x) => x.id === "sbx-prod-deploy")?.on;
  await page.locator('#app-screen [data-session-sandbox="sbx-prod-deploy"] [data-action="toggle-session-sandbox"]').click();
  const afterToggle = await page.evaluate(() => document.querySelector('#app-screen [data-session-sandbox="sbx-prod-deploy"] .check')?.classList.contains("on"));
  eq("session sandbox toggle changes explicit set", afterToggle, !beforeToggle);
  await page.evaluate(() => window.keelBoard.closeOverlay());

  // --- Pin keyboard / drag / conflict -------------------------------------
  await page.locator('[data-mode-tab="sessions"]').click();
  const pinOrder = () => page.evaluate(() => [...document.querySelectorAll("#app-screen [data-pin-row]")].map((el) => el.dataset.pinRow));
  eq("two pinned sessions", (await pinOrder()).length, 2);
  await page.locator('#app-screen [data-pin-grip="s1"]').focus();
  await page.keyboard.press("Space");
  await sleep(80);
  await page.keyboard.press("ArrowDown");
  await sleep(80);
  eq("keyboard moves pin down", JSON.stringify(await pinOrder()), JSON.stringify(["s2", "s1"]));
  await page.keyboard.press("Enter");
  await page.locator('#app-screen [data-pin-grip="s1"]').dragTo(page.locator('#app-screen [data-pin-row="s2"]'));
  await sleep(120);
  eq("drag moves pin", JSON.stringify(await pinOrder()), JSON.stringify(["s1", "s2"]));
  await page.locator('[data-demo="pin-conflict"]').click();
  await sleep(80);
  includes("pin conflict toast", await page.locator(".app-toast").textContent(), "已刷新为最新顺序");
  eq("pin conflict refreshes order", JSON.stringify(await pinOrder()), JSON.stringify(["s2", "s1"]));
  await page.locator('#app-screen [data-pin-grip="s2"]').focus();
  await page.keyboard.press("Space");
  await sleep(80);
  await page.keyboard.press("ArrowDown");
  await sleep(80);
  eq("pin move changes order before Escape", JSON.stringify(await pinOrder()), JSON.stringify(["s1", "s2"]));
  await page.keyboard.press("Escape");
  await sleep(80);
  eq("pin Escape restores pre-grab order", JSON.stringify(await pinOrder()), JSON.stringify(["s2", "s1"]));
  includes("pin Escape announces restore", await page.locator(".app-toast").textContent(), "顺序已恢复");

  // Shared pins are Sessions-only; Bots/Projects must not leak them.
  await page.locator('#app-screen [data-row][data-id="s9"] .kebab').first().click();
  await page.locator('[data-menu-action="pin"]').click();
  await sleep(300);
  eq("shared s9 pin is visible in Sessions", await page.locator('#app-screen .pin-zone [data-pin-row="s9"]').count(), 1);
  await page.locator('[data-mode-tab="bots"]').click();
  eq("shared pin does not leak into Bots", await page.locator('#app-screen .pin-zone [data-pin-row="s9"]').count(), 0);
  await page.locator('[data-mode-tab="projects"]').click();
  eq("shared pin does not leak into Projects", await page.locator('#app-screen .pin-zone [data-pin-row="s9"]').count(), 0);
  await page.locator('[data-mode-tab="sessions"]').click();
  await page.locator('#app-screen .pin-zone [data-row][data-id="s9"] .kebab').first().click();
  await page.locator('[data-menu-action="pin"]').click();
  await sleep(300);
  eq("shared pin unpinned", await page.locator('#app-screen .pin-zone [data-pin-row="s9"]').count(), 0);

  // Pin expansion is remembered per mode, not globally.
  await page.evaluate(() => window.keelBoard.pinNext());
  await sleep(250);
  await page.evaluate(() => window.keelBoard.pinNext());
  await sleep(250);
  eq("four pins exist for expansion test", await page.evaluate(() => window.keelBoard.state.pinned.size), 4);
  eq("collapsed pin zone shows 3 rows", await page.locator("#app-screen [data-pin-row]").count(), 3);
  includes("Sessions offers expand-all at 4 pins", await page.locator('#app-screen [data-pin-all="1"]').textContent(), "全部 4 条");
  await page.locator('#app-screen [data-pin-all="1"]').click();
  await sleep(60);
  eq("Sessions pin zone expands", await page.locator("#app-screen [data-pin-row]").count(), 4);
  await page.locator('[data-mode-tab="bots"]').click();
  eq("Bots pin zone stays collapsed", await page.locator("#app-screen [data-pin-row]").count(), 3);
  check("Bots expand control is present", (await page.locator('#app-screen [data-pin-all="1"]').textContent()).includes("全部 4 条"));
  await page.locator('[data-mode-tab="sessions"]').click();
  eq("Sessions expansion survives mode switch", await page.locator("#app-screen [data-pin-row]").count(), 4);

  // --- Create retry --------------------------------------------------------
  await page.evaluate(() => window.keelBoard.setCreateVariant("failure"));
  await page.waitForSelector('.sheet-foot [data-action="create-project"]');
  await page.locator("[data-create-sandbox-access]").selectOption("read,write,delete");
  await page.locator('.sheet-foot [data-action="create-project"]').click();
  const retryState = await page.evaluate(() => ({ overlay: window.keelBoard.state.overlay, loading: window.keelBoard.state.createDraft.loading, label: document.querySelector('.sheet-foot [data-action="create-project"]')?.textContent.trim(), disabled: document.querySelector('.sheet-foot [data-action="create-project"]')?.disabled }));
  eq("retry enters create overlay", retryState.overlay, "create");
  eq("retry loading", retryState.loading, true);
  includes("retry label", retryState.label, "创建中");
  eq("retry disabled", retryState.disabled, true);
  await page.waitForFunction(() => window.keelBoard.state.overlay === null, null, { timeout: 3000 });
  includes("retry success toast", await page.locator(".app-toast").textContent(), "项目已创建");
  const createdProject = await page.evaluate(() => {
    const rows = [...document.querySelectorAll("#app-screen [data-project-row]")];
    const row = rows.find((el) => el.dataset.projectRow.startsWith("prj-new-"));
    return { count: rows.length, id: row?.dataset.projectRow, open: row?.classList.contains("open"), name: row?.querySelector(".row-title")?.textContent.trim(), body: !!row?.nextElementSibling?.classList.contains("project-body") };
  });
  eq("created project is inserted into Projects", createdProject.count, 4);
  check("created project is expanded", !!createdProject.id && createdProject.open && createdProject.body, JSON.stringify(createdProject));
  eq("created project keeps typed name", createdProject.name, "售后支持");
  eq("created project is inserted at the top", await page.evaluate(() => document.querySelector("#app-screen [data-project-row]")?.dataset.projectRow), createdProject.id);
  await openProjectSettings(page, createdProject.id, "folders");
  const createdSandboxes = await page.evaluate(() => ({
    ids: [...document.querySelectorAll("#app-screen [data-project-sandbox]")].map((el) => el.dataset.projectSandbox),
    access: document.querySelector("#app-screen [data-project-sandbox] select")?.value,
  }));
  eq("created project persists the selected Sandbox group", JSON.stringify(createdSandboxes.ids), JSON.stringify(["sbx-local-support"]));
  eq("created project persists the selected Sandbox access", createdSandboxes.access, "read,write,delete");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await openProjectSettings(page, createdProject.id, "project-settings");
  await page.locator('#app-screen [data-sheet-tab="board"]').click();
  await page.locator('#app-screen [data-overlay-open="boards"]').click();
  await page.waitForSelector("#board-title");
  const createdBoard = await page.evaluate(() => ({
    text: document.querySelector("#app-screen .sheet-body").textContent,
    undefined: document.querySelector("#app-screen .sheet-body").textContent.includes("undefined"),
  }));
  includes("new project Board shows the empty state", createdBoard.text, "还没有关联 Board");
  check("new project Board does not render undefined paths", !createdBoard.undefined, JSON.stringify(createdBoard));
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await page.evaluate(() => window.keelBoard.closeOverlay());
  await openProjectSettings(page, createdProject.id, "project-settings");
  await page.evaluate(() => window.keelBoard.closeOverlay());
  check("new project reveal does not pin it forever", await page.evaluate((id) => document.querySelector("#app-screen [data-project-row]")?.dataset.projectRow !== id, createdProject.id));

  // Create with zero members from the same sheet.
  await page.locator('#app-screen [data-overlay-open="create"]').click();
  await page.locator('[data-create-member="bot-support"] [data-action="remove-create-member"]').click();
  await page.locator('[data-create-member="bot-orders"] [data-action="remove-create-member"]').click();
  await page.locator("[data-create-name]").fill("零成员项目");
  await page.locator('.sheet-foot [data-action="create-project"]').click();
  await page.waitForFunction(() => window.keelBoard.state.overlay === null, null, { timeout: 3000 });
  const zeroMemberProject = await page.evaluate(() => {
    const row = [...document.querySelectorAll("#app-screen [data-project-row]")].find((el) => el.textContent.includes("零成员项目"));
    return { id: row?.dataset.projectRow, open: row?.classList.contains("open") };
  });
  check("zero-member project is created", !!zeroMemberProject.id && zeroMemberProject.open, JSON.stringify(zeroMemberProject));
  await openProjectSettings(page, zeroMemberProject.id, "project-settings");
  await page.locator('#app-screen [data-sheet-tab="members"]').click();
  includes("zero-member project shows zero members", await page.locator("#app-screen .sheet-body").textContent(), "成员 Bots 0");
  eq("zero-member project has no current member rows", await page.locator('#app-screen [data-kind="project-bot"]').count(), 0);
  await page.locator('#app-screen [data-sheet-tab="sandboxes"]').click();
  eq("zero-member project still keeps its Sandbox group", await page.locator('#app-screen [data-project-sandbox]').count(), 1);
  await page.evaluate(() => window.keelBoard.closeOverlay());

  // Create from a non-member Bot's session: pre-add member, block its removal, then link.
  await page.locator('[data-mode-tab="sessions"]').click();
  await openMenu(page, '#app-screen [data-row][data-kind="session"][data-id="s4"] .kebab', "link-project");
  await page.waitForSelector("#link-project-title");
  await page.locator('[data-action="create-project-for-session"]').click();
  await page.waitForSelector("[data-create-name]");
  eq("create-from-session pre-adds the session Bot", await page.locator('[data-create-member="bot-kb"]').count(), 1);
  await page.locator('[data-create-member="bot-kb"] [data-action="remove-create-member"]').click();
  await sleep(80);
  includes("linked Bot removal is blocked with explanation", await page.locator(".app-toast").textContent(), "先保留 知识库小助手");
  eq("linked Bot stays in create members", await page.locator('[data-create-member="bot-kb"]').count(), 1);
  await page.locator("[data-create-name]").fill("知识库会话项目");
  await page.locator('.sheet-foot [data-action="create-project"]').click();
  await page.waitForFunction(() => window.keelBoard.state.overlay === null, null, { timeout: 3000 });
  const linkedProject = await page.evaluate(() => {
    const row = [...document.querySelectorAll("#app-screen [data-project-row]")].find((el) => el.textContent.includes("知识库会话项目"));
    return { id: row?.dataset.projectRow, open: row?.classList.contains("open") };
  });
  check("create-from-session project is open", !!linkedProject.id && linkedProject.open, JSON.stringify(linkedProject));
  eq("create-from-session keeps the Bot as a current member", await page.locator(`#app-screen [data-kind="project-bot"][data-project-bot="${linkedProject.id}:bot-kb"]`).count(), 1);
  await page.locator('[data-mode-tab="sessions"]').click();
  includes("create-from-session adds the session to the new project", await page.locator('#app-screen [data-row][data-id="s4"] .chips-line').textContent(), "知识库会话项目");

  // Existing project link requires adding the session Bot first, with a confirm.
  await openMenu(page, '#app-screen [data-row][data-kind="session"][data-id="s4"] .kebab', "link-project");
  await page.waitForSelector("#link-project-title");
  includes("non-member target shows membership warning", await page.locator('[data-link-project="prj-support"]').textContent(), "需先加入 知识库小助手");
  await page.locator('[data-link-project="prj-support"] [data-action="link-session-project"]').click();
  await page.waitForSelector("#app-screen .confirm");
  includes("membership confirm explains the join", await page.locator("#app-screen .confirm p").textContent(), "加入成员后");
  await page.locator('[data-confirm="link-member-session"]').click();
  await sleep(120);
  await page.locator('[data-mode-tab="projects"]').click();
  if (!(await page.locator('[data-project-row="prj-support"]').evaluate((el) => el.classList.contains("open")))) {
    await page.locator('[data-project-row="prj-support"] .row-hit').click();
    await sleep(80);
  }
  const linkedMember = await page.evaluate(() => {
    const body = document.querySelector('#app-screen [data-project-row="prj-support"]')?.nextElementSibling;
    return {
      current: document.querySelectorAll('#app-screen [data-kind="project-bot"][data-project-bot="prj-support:bot-kb"]').length,
      history: document.querySelectorAll('#app-screen [data-history-member="prj-support:bot-kb"]').length,
      session: body?.querySelectorAll('[data-row][data-id="s4"]').length,
    };
  });
  eq("link confirm adds the Bot as current member", linkedMember.current, 1);
  eq("linked session is not rendered as history", linkedMember.history, 0);
  eq("linked session appears in the project", linkedMember.session, 1);

  // --- URLs / CLI section --------------------------------------------------
  for (const [hash, overlay, tab] of [["#devices", "devices", "devices"], ["#sandboxes", "devices", "sandboxes"], ["#project-sandboxes", "folders", "sandboxes"], ["#bot-sandboxes", "bot-sandboxes", null], ["#session-sandboxes", "session-sandboxes", null]]) {
    await page.goto(boardURL + hash);
    await page.waitForSelector("#app-screen .work");
    const state = await page.evaluate(() => {
      const st = window.keelBoard.state;
      return { overlay: st.overlay, tab: st.overlay === "devices" ? st.deviceTab : st.overlay === "folders" ? st.projectSheetTab : null };
    });
    eq(`hash ${hash} opens ${overlay}`, state.overlay, overlay);
    if (tab) eq(`hash ${hash} tab`, state.tab, tab);
  }
  includes("CLI section has device list", await page.locator("#device-model .cli-block").textContent(), "keel device list");
  includes("CLI section has sandbox grant", await page.locator("#device-model .cli-block").textContent(), "keel sandbox grant");
  includes("CLI section has project/bot/session", await page.locator("#device-model .cli-block").textContent(), "keel session sandbox set");
  includes("CLI section documents device mismatch", await page.locator("#device-model .cli-block").textContent(), "device mismatch");
  includes("CLI section documents cycle", await page.locator("#device-model .cli-block").textContent(), "cycle");

  // Remove-from-project is immediate with undo.
  await page.goto(boardURL);
  await page.waitForSelector("#app-screen .work");
  await page.locator('[data-mode-tab="projects"]').click();
  if (!(await page.locator('[data-project-row="prj-support"]').evaluate((el) => el.classList.contains("open")))) {
    await page.locator('[data-project-row="prj-support"] .row-hit').click();
    await sleep(80);
  }
  await openMenu(page, '#app-screen [data-menu="projectSession"][data-id="s5"]', "remove-from-project");
  await sleep(100);
  eq("remove-from-project hides the session", await page.locator('#app-screen [data-row][data-id="s5"]').count(), 0);
  includes("remove-from-project offers undo", await page.locator(".app-toast").textContent(), "已从项目移除");
  await page.locator(".app-toast .toast-undo").click();
  await sleep(100);
  eq("remove-from-project undo restores the session", await page.locator('#app-screen [data-row][data-id="s5"]').count(), 1);

  // --- Member removal keeps historical sessions ---------------------------
  await page.goto(boardURL);
  await page.waitForSelector("#app-screen .work");
  await page.locator('[data-mode-tab="projects"]').click();
  await page.evaluate(() => window.keelBoard.state.openProject = "prj-support");
  await openMenu(page, '#app-screen [data-menu="projectBot"][data-id="bot-orders"]', "remove-member");
  await page.locator('[data-confirm="remove-member"]').click();
  await sleep(100);
  const historyMember = await page.evaluate(() => {
    const row = document.querySelector('#app-screen [data-history-member="prj-support:bot-orders"]');
    const section = row?.closest(".history-members");
    return {
      history: !!row,
      label: section?.querySelector(".section-label")?.textContent.trim(),
      badge: row?.querySelector(".badge")?.textContent.trim(),
      currentRows: document.querySelectorAll('#app-screen [data-kind="project-bot"][data-project-bot="prj-support:bot-orders"]').length,
      retained: [...(section?.querySelectorAll('[data-kind="session"]') || [])].map((el) => el.dataset.id),
      badges: [...(section?.querySelectorAll('[data-history-session="1"] .history-badge') || [])].map((el) => el.textContent.trim()),
    };
  });
  check("removed member renders historical section", historyMember.history, JSON.stringify(historyMember));
  includes("historical section label is 历史成员 · 1", historyMember.label, "历史成员 · 1");
  eq("historical member badge says 已移出", historyMember.badge, "已移出");
  eq("removed member is not rendered as a current member", historyMember.currentRows, 0);
  check("retained sessions stay under historical member", historyMember.retained.includes("s3") && historyMember.retained.includes("s8"), JSON.stringify(historyMember));
  check("retained sessions are marked 已移出", historyMember.badges.length === 2 && historyMember.badges.every((x) => x === "已移出"), JSON.stringify(historyMember));
  eq("history session kebab uses the project-session menu", await page.evaluate(() => document.querySelector('#app-screen [data-history-session="1"][data-id="s3"] .kebab')?.dataset.menu), "projectSession");
  await page.locator('#app-screen [data-history-session="1"][data-id="s3"] .kebab').click();
  const historyMenuItems = await page.locator("[data-menu-action]").allTextContents();
  includes("history menu offers locate", historyMenuItems.join(" "), "在 Bots 中定位");
  includes("history menu offers remove", historyMenuItems.join(" "), "从项目移除");
  await page.keyboard.press("Escape");
  const restMenu = async () => page.evaluate(() => {
    const body = document.querySelector('#app-screen [data-project-row="prj-support"]')?.nextElementSibling;
    return [...(body?.querySelectorAll('[data-row][data-kind="session"] .kebab') || [])].find((el) => el.dataset.id === "s1")?.dataset.menu;
  });
  if (!(await restMenu())) {
    await page.locator('#app-screen .more-row[data-toggle-project-bot="bot-support"]').first().click();
    await sleep(80);
  }
  eq("查看其余 session kebab uses the project-session menu", await restMenu(), "projectSession");

  // Delete-session dialog and undo agree.
  await page.locator('[data-mode-tab="sessions"]').click();
  await openMenu(page, '#app-screen [data-row][data-id="s7"] .kebab', "delete-session");
  includes("delete-session dialog mentions the undo window", await page.locator("#app-screen .confirm p").textContent(), "4 秒内");
  await page.locator('[data-confirm="delete-session"]').click();
  await sleep(100);
  eq("deleted session disappears", await page.locator('#app-screen [data-row][data-id="s7"]').count(), 0);
  await page.locator(".app-toast .toast-undo").click();
  await sleep(100);
  eq("delete-session undo restores the session", await page.locator('#app-screen [data-row][data-id="s7"]').count(), 1);

  // --- Sandboxes deep link -------------------------------------------------
  await page.goto(boardURL + "?overlay=sandboxes");
  await page.waitForSelector("#app-screen .work");
  const sbxDeepLink = await page.evaluate(() => ({ overlay: window.keelBoard.state.overlay, tab: window.keelBoard.state.deviceTab }));
  eq("overlay=sandboxes opens device manager", sbxDeepLink.overlay, "devices");
  eq("overlay=sandboxes selects Sandbox tab", sbxDeepLink.tab, "sandboxes");

  // --- Geometry ------------------------------------------------------------
  await page.goto(boardURL);
  await page.waitForSelector("#app-screen .work");
  await sleep(120);
  const geometry = await page.evaluate(() => {
    const size = (el) => el ? { w: el.offsetWidth, h: el.offsetHeight, sw: el.scrollWidth, cw: el.clientWidth } : null;
    const app = document.querySelector("#app-screen");
    const tablet = document.querySelector("#tablet-screen");
    const mobile = document.querySelector("#mobile-row-1 .mobile-cell:nth-child(1) .m-app");
    return {
      app: size(app), rail: size(app?.querySelector(".rail")), work: size(app?.querySelector(".work")), chat: size(app?.querySelector(".chat")),
      tablet: size(tablet), tabletRail: size(tablet?.querySelector(".rail")), tabletWork: size(tablet?.querySelector(".work")), tabletChat: size(tablet?.querySelector(".chat")),
      mobile: size(mobile),
    };
  });
  check("1440 app is 1440×900", geometry.app?.w === 1440 && geometry.app?.h === 900, JSON.stringify(geometry.app));
  eq("1440 rail width", geometry.rail?.w, 208);
  eq("1440 work width", geometry.work?.w, 360);
  eq("1440 chat width", geometry.chat?.w, 872);
  noOverflow("1440 no horizontal overflow", { scrollWidth: geometry.app?.sw, clientWidth: geometry.app?.cw });
  check("768 frame is 768×1024", geometry.tablet?.w === 768 && geometry.tablet?.h === 1024, JSON.stringify(geometry.tablet));
  eq("768 rail width", geometry.tabletRail?.w, 60);
  eq("768 work width", geometry.tabletWork?.w, 300);
  eq("768 chat width", geometry.tabletChat?.w, 408);
  noOverflow("768 no horizontal overflow", { scrollWidth: geometry.tablet?.sw, clientWidth: geometry.tablet?.cw });
  check("390 frame is 390×844", geometry.mobile?.w === 390 && geometry.mobile?.h === 844, JSON.stringify(geometry.mobile));
  noOverflow("390 no horizontal overflow", { scrollWidth: geometry.mobile?.sw, clientWidth: geometry.mobile?.cw });
  const touch = await page.evaluate(() => {
    const apps = [...document.querySelectorAll("#mobile-row-1 .mobile-cell .m-app, #mobile-row-2 .mobile-cell .m-app")];
    return apps.flatMap((app) => [...app.querySelectorAll('button,input,select,[role="button"],[role="radio"],[role="tab"]')]
      .filter((el) => {
        const r = el.getBoundingClientRect();
        const s = getComputedStyle(el);
        return r.width > 0 && r.height > 0 && s.visibility !== "hidden" && s.display !== "none";
      })
      .map((el) => { const r = el.getBoundingClientRect(); return { frame: app.querySelector(".m-head h1")?.textContent || app.querySelector(".m-sheet-head h3")?.textContent || "390", tag: el.tagName, label: (el.textContent || el.getAttribute("aria-label") || "").trim().slice(0, 24), w: Math.round(r.width), h: Math.round(r.height) }; })
      .filter((x) => x.w < 44 || x.h < 44));
  });
  check("all 390 frame touch targets are at least 44×44", touch.length === 0, JSON.stringify(touch));
  const logoFrames = await page.evaluate(() => {
    const apps = [...document.querySelectorAll("#mobile-row-1 .mobile-cell .m-app, #mobile-row-2 .mobile-cell .m-app")];
    const previews = apps.flatMap((app) => [...app.querySelectorAll(".logo-preview")].map((el) => {
      const r = el.getBoundingClientRect();
      const ar = app.getBoundingClientRect();
      const sheet = el.closest(".m-sheet") || app;
      const sr = sheet.getBoundingClientRect();
      return { w: Math.round(r.width), h: Math.round(r.height), clipped: r.left < sr.left - 0.5 || r.right > sr.right + 0.5 || r.left < ar.left - 0.5 || r.right > ar.right + 0.5 };
    }));
    return previews;
  });
  check("390 logo preview is 64×64 and unclipped", logoFrames.length > 0 && logoFrames.every((x) => x.w === 64 && x.h === 64 && !x.clipped), JSON.stringify(logoFrames));
  const mobileSearch = page.locator('#mobile-row-1 [data-m-search][data-m-search-mode="bots"]');
  await mobileSearch.fill("文档校对");
  await sleep(80);
  const mobileZero = await page.evaluate(() => {
    const app = document.querySelector('#mobile-row-1 [data-m-search][data-m-search-mode="bots"]')?.closest(".m-app");
    const row = app?.querySelector('[data-m-zero-bot="bot-docs"]');
    return { row: !!row, text: row?.querySelector(".row-sub")?.textContent.trim(), action: row?.nextElementSibling?.textContent.trim() };
  });
  check("mobile search finds a zero-session Bot", mobileZero.row, JSON.stringify(mobileZero));
  includes("mobile zero-session Bot action is visible", mobileZero.action, "这个 Bot 还没有会话");
  includes("mobile zero-session Bot offers new session", mobileZero.action, "新建会话");
  await mobileSearch.fill("");
  await sleep(80);
  includes("mobile Bots footer counts zero-session Bots", await page.evaluate(() => document.querySelector('#mobile-row-1 [data-m-search][data-m-search-mode="bots"]')?.closest(".m-app")?.querySelector(".m-zero-foot")?.textContent.trim()), "还有 3 个 Bot 没有会话");

  check("no console errors", consoleErrors.length === 0, JSON.stringify(consoleErrors));
  await context.close();
}

// --- screenshot refresh -----------------------------------------------------
async function shot(page, name, selector, setup, expectedCssHeight) {
  await page.goto(boardURL);
  await page.waitForSelector("#app-screen .work");
  await sleep(120);
  if (setup) await setup();
  await sleep(280);
  const tmpDir = mkdtempSync(join(tmpdir(), "keel-work-ia-shot-"));
  const contentPath = join(tmpDir, "content.png");
  const footerPath = join(tmpDir, "footer.png");
  const outputPath = join(shotsDir, `${name}.png`);
  try {
    await page.locator(selector).first().screenshot({ path: contentPath });
    const [outW, outH] = execFileSync("magick", ["identify", "-format", "%w %h", contentPath], { encoding: "utf8" }).trim().split(/\s+/).map(Number);
    const footerSource = outW >= 2800 ? join(shotsDir, "1440-bots.png") : outW >= 1500 ? join(shotsDir, "768-bots.png") : join(shotsDir, "390-bots.png");
    const [srcW, srcH] = execFileSync("magick", ["identify", "-format", "%w %h", footerSource], { encoding: "utf8" }).trim().split(/\s+/).map(Number);
    check(`${name}: width has a footer source`, outW <= srcW, `${outW} > ${srcW}`);
    const contentH = expectedCssHeight ? expectedCssHeight * 2 : outH - (outH % 2) - 2;
    check(`${name}: capture tall enough`, outH >= contentH, `${outH} vs ${contentH}`);
    execFileSync("magick", [contentPath, "-crop", `${outW}x${contentH}+0+0`, "+repage", contentPath]);
    execFileSync("magick", [footerSource, "-crop", `${outW}x66+0+${srcH - 66}`, "+repage", footerPath]);
    execFileSync("magick", [contentPath, footerPath, "-append", outputPath]);
    const [finalW, finalH] = execFileSync("magick", ["identify", "-format", "%w %h", outputPath], { encoding: "utf8" }).trim().split(/\s+/).map(Number);
    eq(`${name}: final width`, finalW, outW);
    eq(`${name}: final height`, finalH, contentH + 66);
    console.log(`wrote ${outputPath} (${finalW}×${finalH})`);
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
}

async function runShots(browser) {
  const context = await browser.newContext({ viewport: { width: 1600, height: 1200 }, deviceScaleFactor: 2 });
  const page = await context.newPage();
  const projects = async () => { await page.locator('[data-mode-tab="projects"]').click(); };
  const sessions = async () => { await page.locator('[data-mode-tab="sessions"]').click(); };
  await shot(page, "1440-bots", "#app-screen", null, 900);
  await shot(page, "1440-projects-tree", "#app-screen", projects, 900);
  await shot(page, "1440-projects-create", "#app-screen", async () => { await projects(); await page.locator('#app-screen .work-head [data-overlay-open="create"]').click(); }, 900);
  await shot(page, "1440-create-empty-name", "#app-screen", async () => { await page.evaluate(() => window.keelBoard.setCreateVariant("empty-name")); }, 900);
  await shot(page, "1440-create-upload-error", "#app-screen", async () => { await page.evaluate(() => window.keelBoard.setCreateVariant("upload-error")); }, 900);
  await shot(page, "1440-create-sandbox-error", "#app-screen", async () => { await page.evaluate(() => window.keelBoard.setCreateVariant("sandbox-error")); }, 900);
  await shot(page, "1440-create-loading", "#app-screen", async () => { await page.evaluate(() => window.keelBoard.setCreateVariant("loading")); }, 900);
  await shot(page, "1440-create-failure", "#app-screen", async () => { await page.evaluate(() => window.keelBoard.setCreateVariant("failure")); }, 900);
  await shot(page, "1440-project-settings", "#app-screen", async () => { await projects(); await openProjectSettings(page, "prj-release", "project-settings"); }, 900);
  await shot(page, "1440-project-settings-readonly", "#app-screen", async () => { await projects(); await page.evaluate(() => window.keelBoard.setProjectReadonly(true)); await openProjectSettings(page, "prj-release", "project-settings"); }, 900);
  await shot(page, "1440-project-sandboxes", "#app-screen", async () => { await projects(); await openProjectSettings(page, "prj-release", "folders"); }, 900);
  await shot(page, "1440-project-boards", "#app-screen", async () => { await projects(); await openProjectSettings(page, "prj-release", "project-settings"); await page.locator('[data-sheet-tab="board"]').click(); await page.locator('#app-screen [data-overlay-open="boards"]').click(); }, 900);
  await shot(page, "1440-sessions-pin", "#app-screen", sessions, 900);
  await shot(page, "1440-project-jump-release", "#app-screen", async () => { await sessions(); await page.locator('#app-screen button[data-chip-project="prj-release"]').first().click(); await sleep(900); }, 900);
  await shot(page, "1440-chip-more", "#app-screen", async () => { await sessions(); await page.locator('#app-screen [data-chip-more]').first().click(); }, 900);
  await shot(page, "1440-live-empty", "#app-screen", async () => { await sessions(); await page.evaluate(() => window.keelBoard.setState("empty")); }, 900);
  await shot(page, "1440-live-loading", "#app-screen", async () => { await sessions(); await page.evaluate(() => window.keelBoard.setState("loading")); }, 900);
  await shot(page, "1440-live-error", "#app-screen", async () => { await sessions(); await page.evaluate(() => window.keelBoard.setState("error")); }, 900);
  await shot(page, "1440-live-permission", "#app-screen", async () => { await sessions(); await page.evaluate(() => window.keelBoard.setState("permission")); }, 900);
  await shot(page, "1440-bot-reply", "#app-screen", async () => { await page.locator('[data-demo="bot-reply"]').click(); }, 900);
  await shot(page, "1440-devices", "#app-screen", async () => { await page.locator('#app-screen [data-overlay-open="devices"]').click(); }, 900);
  await shot(page, "1440-sandboxes", "#app-screen", async () => { await page.locator('#app-screen [data-overlay-open="devices"]').click(); await page.locator('[data-device-tab="sandboxes"]').click(); }, 900);
  await shot(page, "1440-bot-sandboxes", "#app-screen", async () => { await openMenu(page, '#app-screen [data-menu="bot"][data-id="bot-release"]', "bot-sandboxes"); }, 900);
  await shot(page, "1440-session-sandboxes", "#app-screen", async () => { await sessions(); await openMenu(page, '#app-screen [data-row][data-kind="session"][data-id="s2"] .kebab', "session-sandboxes"); }, 900);
  await shot(page, "1440-menus", "#menus", null, null);
  await shot(page, "1440-states", "#states", null, null);
  await shot(page, "1440-decisions", "#variants", null, null);
  await shot(page, "768-bots", "#tablet-screen", null, 1024);
  await shot(page, "390-bots", "#mobile-row-1 .mobile-cell:nth-child(1) .m-app", null, 844);
  await shot(page, "390-projects", "#mobile-row-1 .mobile-cell:nth-child(2) .m-app", null, 844);
  await shot(page, "390-sessions", "#mobile-row-1 .mobile-cell:nth-child(3) .m-app", null, 844);
  await shot(page, "390-project-detail", "#mobile-row-2 .mobile-cell:nth-child(1) .m-app", null, 844);
  await shot(page, "390-project-create", "#mobile-row-2 .mobile-cell:nth-child(2)", null, null);
  await shot(page, "390-session-menu", "#mobile-row-2 .mobile-cell:nth-child(3)", null, null);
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
