#!/usr/bin/env node
// Before/after UI evidence for issue #187 (board actions + channels).
//
// The script is the only producer of the screenshots and the HTML report:
//   1. builds the current web bundle (`after`) and the origin/main bundle
//      (`before`) with `nsh package --target web` (the release artifact path;
//      nsh 0.10.0 fixed the 0.9.0 web *test* target, but this script still
//      exercises what releases ship);
//   2. builds the current keel binary and serves both bundles through the real
//      `keel serve --project --web-dir` on port 13681 against one isolated
//      SQLite project, so every shot is the product over real HTTP;
//   3. drives Chromium with Playwright, taking the same routes in both builds;
//   4. writes report.html with each pair, the commands and their logs.
//
// Browser paths are discovered from the home directory (npx cache and the
// Playwright browser cache); override with PLAYWRIGHT_MODULE and
// PLAYWRIGHT_CHROMIUM on another machine.
//
// Usage: node scripts/board-actions-evidence.mjs [--keep]
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const keep = process.argv.includes("--keep");
const stamp = new Date().toISOString().replace(/[-:]/g, "").replace(/\.\d+Z$/, "Z");
const evidence = join(root, "openspec/changes/keel-board-actions/evidence", `ui-${stamp}`);
const shots = join(evidence, "shots");
const work = "/tmp/keel-187-evidence";
const beforeTree = "/tmp/keel-187-before-ui";
const project = join(work, "project");
const port = 13681;
const base = `http://127.0.0.1:${port}`;
const bin = join(work, "keel");
mkdirSync(shots, { recursive: true });
mkdirSync(work, { recursive: true });

// The nsh web runtime compiles wasm; cc-rs looks for `llvm-ar` on PATH.
const tools = join(work, "tools");
mkdirSync(tools, { recursive: true });
const rustAr = execFileSync("bash", ["-lc", "ls ~/.rustup/toolchains/*/lib/rustlib/*/bin/llvm-ar 2>/dev/null | head -1"], { encoding: "utf8" }).trim();
if (rustAr) execFileSync("ln", ["-sf", rustAr, join(tools, "llvm-ar")]);
const env = { ...process.env, PATH: `${tools}:${process.env.PATH ?? ""}` };

function findPlaywrightModule() {
  if (process.env.PLAYWRIGHT_MODULE) return process.env.PLAYWRIGHT_MODULE;
  const cache = join(homedir(), ".npm/_npx");
  if (existsSync(cache)) {
    for (const entry of readdirSync(cache)) {
      const candidate = join(cache, entry, "node_modules/playwright/index.mjs");
      if (existsSync(candidate)) return candidate;
    }
  }
  throw new Error("playwright not found; set PLAYWRIGHT_MODULE");
}
function findChromium() {
  if (process.env.PLAYWRIGHT_CHROMIUM) return process.env.PLAYWRIGHT_CHROMIUM;
  const cache = join(homedir(), "Library/Caches/ms-playwright");
  if (existsSync(cache)) {
    for (const build of readdirSync(cache).filter((name) => name.startsWith("chromium-")).sort().reverse()) {
      for (const pattern of ["chrome-mac-arm64", "chrome-mac-x64", "chrome-linux", "chrome-win"]) {
        const mac = join(cache, build, pattern, "Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing");
        if (existsSync(mac)) return mac;
        const linux = join(cache, build, pattern, "chrome");
        if (existsSync(linux)) return linux;
      }
    }
  }
  throw new Error("Chromium not found; set PLAYWRIGHT_CHROMIUM");
}
const playwrightModule = findPlaywrightModule();
const chromiumExecutable = findChromium();

const results = [];
function run(label, command, args, cwd) {
  const started = Date.now();
  const result = spawnSync(command, args, {
    cwd,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    maxBuffer: 64 * 1024 * 1024,
    env,
  });
  const output = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
  const status = typeof result.status === "number" ? result.status : 1;
  writeFileSync(join(evidence, `${label}.log`), output);
  results.push({ label, command: [command, ...args].join(" "), cwd, status, seconds: ((Date.now() - started) / 1000).toFixed(1), output });
  console.log(`[${status === 0 ? "ok" : "FAIL"}] ${label} (${results.at(-1).seconds}s)`);
  return status;
}

async function startServer(webDir, label) {
  const logPath = join(evidence, `${label}-server.log`);
  const out = await import("node:fs").then((fs) => fs.openSync(logPath, "w"));
  const child = spawn(bin, ["serve", "--project", project, "--web-dir", webDir], {
    cwd: work,
    env: { ...env, KEEL_HOME: join(work, "home") },
    stdio: ["ignore", out, out],
    detached: false,
  });
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    try {
      const response = await fetch(`${base}/v1/health`);
      if (response.ok) return child;
    } catch {}
    if (child.exitCode !== null) throw new Error(`server exited ${child.exitCode}; see ${logPath}`);
    await new Promise((resolve) => setTimeout(resolve, 150));
  }
  child.kill("SIGTERM");
  throw new Error(`server did not become ready; see ${logPath}`);
}

async function stopServer(child, label) {
  if (!child || child.exitCode !== null) return;
  const pid = child.pid;
  child.kill("SIGTERM");
  const deadline = Date.now() + 10_000;
  while (Date.now() < deadline && child.exitCode === null) await new Promise((resolve) => setTimeout(resolve, 100));
  if (child.exitCode === null) child.kill("SIGKILL");
  const lsof = spawnSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" });
  writeFileSync(join(evidence, `${label}-recycle.txt`), `pid ${pid}\n${lsof.stdout ?? ""}${lsof.stderr ?? ""}`);
}

// 1. Builds.
run("build-keel", "go", ["build", "-o", bin, "./cmd/keel"], root);
rmSync(join(work, "after"), { recursive: true, force: true });
run("build-after-web", "nsh", ["package", "--target", "web", "-o", join(work, "after")], join(root, "web"));

rmSync(beforeTree, { recursive: true, force: true });
mkdirSync(beforeTree, { recursive: true });
const baseSha = execFileSync("git", ["rev-parse", "origin/main"], { cwd: root, encoding: "utf8" }).trim();
execFileSync("git", ["archive", baseSha, "-o", join(beforeTree, "tree.tar")], { cwd: root });
run("extract-before", "tar", ["-xf", "tree.tar"], beforeTree);
rmSync(join(work, "before"), { recursive: true, force: true });
run("build-before-web", "nsh", ["package", "--target", "web", "-o", join(work, "before")], join(beforeTree, "web"));

// 2. One isolated project; the after server creates the sample channel/task.
rmSync(project, { recursive: true, force: true });
rmSync(join(work, "home"), { recursive: true, force: true });
mkdirSync(join(project, "data"), { recursive: true });
mkdirSync(join(work, "home"), { recursive: true });
writeFileSync(
  join(project, "keel.toml"),
  `version = 1

[project]
name = "board-actions-evidence"

[server]
addr = "127.0.0.1:${port}"
auth = "off"
insecure = true

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"
`,
);

const request = async (method, path, body) => {
  const response = await fetch(`${base}${path}`, {
    method,
    headers: body ? { "content-type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await response.text();
  if (!response.ok) throw new Error(`${method} ${path} = ${response.status}: ${text}`);
  return text ? JSON.parse(text) : {};
};

let server = await startServer(join(work, "after/Keel"), "after");
let secondOwner;
try {
  for (const path of ["frontdesk", "lobby", "ops"]) {
    await request("POST", "/v1/board/channels", { path });
  }
  await request("POST", "/v1/board/tasks", {
    channel: "lobby", text: "整理今天的客房清洁清单", labels: {}, for: null,
  });
  await request("POST", "/v1/board/tasks", {
    channel: "frontdesk", text: "准备明天的交接班", labels: {}, for: null,
  });
  // Seed the metadata a fresh load must honor without opening 管理频道: an
  // alias on the active channel and an archived channel that must not appear.
  await request("POST", "/v1/board/channels/manage", { path: "lobby", displayName: "大堂" });
  await request("POST", "/v1/board/channels/manage", { path: "ops", displayName: "运营归档", archived: true });
  const account = await request("POST", "/v1/accounts", {
    username: "frontdesk-owner", displayName: "前台主管", kind: "service",
  });
  secondOwner = account.account?.accountId;
  if (!secondOwner) throw new Error(`second account has no accountId: ${JSON.stringify(account)}`);
  writeFileSync(join(evidence, "seed.json"), JSON.stringify({
    channels: ["frontdesk", "lobby", "ops"], aliases: { lobby: "大堂", ops: "运营归档" }, secondOwner,
  }, null, 2));
} catch (error) {
  await stopServer(server, "after");
  throw error;
}

// 3. Browser capture. The after run performs real mutations; the before run
// uses the same seeded data but the old UI cannot manage channels.
const playwright = await import(pathToFileURL(playwrightModule).href);
const browser = await playwright.chromium.launch({ executablePath: chromiumExecutable, headless: true });
const tid = (id) => `[data-testid="${id}"]`;
async function shot(page, name) {
  // Let the native sheet/dialog slide settle; an early shot caught a sheet
  // half-way in and clipped its right edge.
  await page.waitForTimeout(450);
  await page.screenshot({ path: join(shots, name), fullPage: true });
  console.log(`  shot ${name}`);
}
async function captureAfter() {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  const wait = (id, timeout = 30_000) => page.locator(tid(id)).first().waitFor({ state: "visible", timeout });

  await page.goto(`${base}/board?channel=lobby`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await wait("board-channel-select");
  // P1-A: the alias arrives from the route-effect preload, not the sheet.
  await page.locator("text=大堂").first().waitFor({ state: "visible", timeout: 30_000 });
  await page.locator('[data-testid^="board-row-"]').first().waitFor({ state: "visible", timeout: 30_000 });
  await shot(page, "after-queue.png");

  await page.locator(tid("board-new-task")).click();
  await wait("board-new-task-text");
  await shot(page, "after-new-task.png");

  await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await page.locator(tid("board-channel-manage")).click();
  await wait("board-channel-manage-row-frontdesk");
  await shot(page, "after-channel-manage.png");

  // Real rename: type and save, then wait for the row to show the alias.
  await page.locator(tid("board-channel-rename-frontdesk")).click();
  await wait("board-channel-rename-input");
  await shot(page, "after-channel-rename.png");
  // NSH's Input is a custom element: focus it and type, Playwright's fill does
  // not apply to the wrapper div.
  await page.locator(tid("board-channel-rename-input")).click();
  await page.keyboard.type("前台运营");
  await page.locator(tid("board-channel-rename-submit")).click();
  await page.locator("text=显示名：前台运营").first().waitFor({ state: "visible", timeout: 30_000 });
  await shot(page, "after-channel-rename-applied.png");

  // Real archive: the row keeps the channel and gains the archived mark.
  await page.locator(tid("board-channel-archive-frontdesk")).click();
  await page.locator(tid("board-channel-manage-row-frontdesk")).locator("text=已归档").waitFor({ state: "visible", timeout: 30_000 });
  await shot(page, "after-channel-archive.png");

  // Real owner mutation: add a non-owner account, then remove it.
  await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await page.locator(tid("board-channel-manage")).click();
  await wait("board-channel-manage-row-frontdesk");
  await page.locator(tid("board-channel-owners-frontdesk")).click();
  await wait("board-channel-owner-input");
  await shot(page, "after-channel-owners.png");
  await page.locator(tid("board-channel-owner-input")).click();
  await page.keyboard.type(secondOwner);
  await page.locator(tid("board-channel-owner-add")).click();
  await page.locator("text=前台主管").first().waitFor({ state: "visible", timeout: 30_000 });
  await shot(page, "after-channel-owner-added.png");
  await page.locator(tid(`board-channel-owner-remove-${secondOwner}`)).click();
  await page.locator(tid(`board-channel-owner-remove-${secondOwner}`)).waitFor({ state: "hidden", timeout: 30_000 });
  await shot(page, "after-channel-owner-removed.png");

  // 390-wide management sheets (the project's mobile gate width).
  const mobile = await browser.newPage({ viewport: { width: 390, height: 844 } });
  const mwait = (id, timeout = 30_000) => mobile.locator(tid(id)).first().waitFor({ state: "visible", timeout });
  await mobile.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await mwait("board-page");
  await mobile.locator(tid("board-channel-manage")).click();
  await mwait("board-channel-manage-row-frontdesk");
  await shot(mobile, "after-channel-manage-390.png");
  await mobile.locator(tid("board-channel-rename-frontdesk")).click();
  await mwait("board-channel-rename-input");
  await shot(mobile, "after-channel-rename-390.png");
  await mobile.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await mwait("board-page");
  await mobile.locator(tid("board-channel-manage")).click();
  await mwait("board-channel-manage-row-frontdesk");
  await mobile.locator(tid("board-channel-owners-frontdesk")).click();
  await mwait("board-channel-owner-input");
  await shot(mobile, "after-channel-owner-390.png");
  await mobile.close();

  await page.goto(`${base}/board/automation`, { waitUntil: "domcontentloaded" });
  await wait("board-automation-empty");
  await shot(page, "after-automation-empty.png");
  await page.locator(tid("board-schedule-create-open")).click();
  await wait("board-schedule-create-text");
  await shot(page, "after-automation-create.png");

  await page.goto(`${base}/board/sync`, { waitUntil: "domcontentloaded" });
  await wait("board-sync-disabled");
  await shot(page, "after-sync-disabled.png");
  await page.close();
}
async function captureBefore() {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  const wait = (id, timeout = 30_000) => page.locator(tid(id)).first().waitFor({ state: "visible", timeout });
  await page.goto(`${base}/board?channel=lobby`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await page.locator('[data-testid^="board-row-"]').first().waitFor({ state: "visible", timeout: 30_000 });
  await shot(page, "before-queue.png");
  await page.locator(tid("board-new-task")).click();
  await wait("board-new-task-text");
  await shot(page, "before-new-task.png");
  await page.goto(`${base}/board/automation`, { waitUntil: "domcontentloaded" });
  await wait("board-automation-empty");
  await shot(page, "before-automation-empty.png");
  await page.goto(`${base}/board/sync`, { waitUntil: "domcontentloaded" });
  await wait("board-sync-error");
  await shot(page, "before-sync-disabled.png");
  await page.close();
}
try {
  await captureAfter();
} finally {
  await stopServer(server, "after");
}

// 3b. Restart the same binary/project and prove the mutations are durable.
server = await startServer(join(work, "after/Keel"), "after-restart");
try {
  const manage = await request("GET", "/v1/board/channels/manage");
  const frontdesk = manage.channels.find((channel) => channel.path === "frontdesk");
  if (!frontdesk || frontdesk.displayName !== "前台运营" || frontdesk.archived !== true || frontdesk.owners.length !== 1) {
    throw new Error(`post-restart manage state = ${JSON.stringify(frontdesk)}`);
  }
  const recycle = readFileSync(join(evidence, "after-recycle.txt"), "utf8");
  writeFileSync(join(evidence, "after-recycle.txt"),
    `${recycle}\npost-restart GET /v1/board/channels/manage\n${JSON.stringify(manage, null, 2)}\n`);
  // First load after restart: alias visible, archived channels absent from the
  // switcher without opening the management sheet (review P1-A).
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  const wait = (id, timeout = 30_000) => page.locator(tid(id)).first().waitFor({ state: "visible", timeout });
  await page.goto(`${base}/board?channel=lobby`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await wait("board-channel-select");
  await page.locator("text=大堂").first().waitFor({ state: "visible", timeout: 30_000 });
  await shot(page, "after-queue-first-load.png");
  await page.locator(tid("board-channel-select")).click();
  await page.waitForTimeout(300);
  const menu = await page.locator("body").innerText();
  if (!menu.includes("大堂") || menu.includes("前台运营") || menu.includes("运营归档")) {
    throw new Error("the switcher menu did not honor aliases/archives on first load");
  }
  await shot(page, "after-channel-options.png");
  await page.close();
} finally {
  await stopServer(server, "after-restarted");
}

server = await startServer(join(work, "before/Keel"), "before");
try {
  await captureBefore();
} finally {
  await stopServer(server, "before");
  await browser.close();
}
if (!keep) rmSync(beforeTree, { recursive: true, force: true });

// 4. Report.
const files = readdirSync(shots).filter((name) => name.endsWith(".png")).sort();
const required = [
  "before-queue.png", "before-new-task.png", "before-automation-empty.png", "before-sync-disabled.png",
  "after-queue.png", "after-new-task.png", "after-channel-manage.png", "after-channel-rename.png",
  "after-channel-rename-applied.png", "after-channel-archive.png", "after-channel-owners.png",
  "after-channel-owner-added.png", "after-channel-owner-removed.png",
  "after-channel-manage-390.png", "after-channel-rename-390.png", "after-channel-owner-390.png",
  "after-queue-first-load.png", "after-channel-options.png",
  "after-automation-empty.png", "after-automation-create.png", "after-sync-disabled.png",
];
const missing = required.filter((name) => !existsSync(join(shots, name)));
const png = (name) => {
  const path = join(shots, name);
  if (!existsSync(path)) return null;
  const bytes = readFileSync(path);
  if (bytes.length < 24 || bytes.toString("ascii", 1, 4) !== "PNG") return null;
  return { width: bytes.readUInt32BE(16), height: bytes.readUInt32BE(20), bytes: statSync(path).size };
};
const esc = (value) => String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[ch]);
const pair = (title, before, after, note) => {
  const b = png(before);
  const a = png(after);
  return `<section><h2>${esc(title)}</h2><p>${esc(note)}</p><div class="pair">
    <figure>${b ? `<img src="shots/${before}" alt="${esc(title)} before" />` : `<p class="bad">missing ${before}</p>`}<figcaption>Before · ${b ? `${b.width}×${b.height}` : "missing"}</figcaption></figure>
    <figure>${a ? `<img src="shots/${after}" alt="${esc(title)} after" />` : `<p class="bad">missing ${after}</p>`}<figcaption>After · ${a ? `${a.width}×${a.height}` : "missing"}</figcaption></figure>
  </div></section>`;
};
const status = results.every((row) => row.status === 0) && missing.length === 0 ? "PASS" : "FAIL";
const html = `<!doctype html><html lang="zh"><head><meta charset="utf-8" />
<title>Issue #187 · board actions before/after</title>
<style>
body{font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:0;background:#f6f5f2;color:#1d1d1b}
main{max-width:1180px;margin:0 auto;padding:40px 24px 80px}h1{font-size:28px;margin:0 0 6px}
.meta{color:#666;margin:0 0 24px}.pill{display:inline-block;padding:2px 10px;border-radius:999px;background:${status === "PASS" ? "#dff3e4" : "#fbe0de"};color:${status === "PASS" ? "#1f6b34" : "#8a2018"}}
section{background:#fff;border:1px solid #e4e1da;border-radius:12px;padding:18px 20px;margin:18px 0}
h2{font-size:18px;margin:0 0 4px}p{margin:0 0 12px;color:#555}
.pair{display:grid;grid-template-columns:1fr 1fr;gap:14px}figure{margin:0}img{width:100%;border:1px solid #ddd;border-radius:8px;display:block}
figcaption{font-size:12px;color:#777;padding-top:4px}.bad{color:#a11}
code{background:#f0eee9;padding:1px 5px;border-radius:4px}pre{white-space:pre-wrap;background:#1e1e1e;color:#ddd;padding:14px;border-radius:8px;font-size:12px;max-height:360px;overflow:auto}
</style></head><body><main>
<h1>Issue #187 · 任务面板动作与 Channel 管理 · before/after</h1>
<p class="meta">Base <code>${esc(baseSha)}</code> · real <code>keel serve</code> on port ${port} · generated ${esc(stamp)} · <span class="pill">${status}</span></p>
${pair("任务面板头部与新建任务", "before-queue.png", "after-queue.png", "Before: no channel concept; the filter shows the raw path `lobby`. After: the header switcher shows the alias 大堂 from the route-effect preload (opening 管理频道 is not required), and New Task defaults to the active channel.")}
${pair("新建任务表单", "before-new-task.png", "after-new-task.png", "The form is visually unchanged. The 400 fix is the request body: lease is now sent only with claim; see the HTTP transcript and board HTTP test.")}
${pair("Channel 改名：真实提交", "after-channel-manage.png", "after-channel-rename-applied.png", "The after run types 前台运营 and presses 保存; the row refreshes with 显示名：前台运营. The path stays frontdesk (rename is a display alias).")}
${pair("Channel 归档：真实提交", "after-channel-rename-applied.png", "after-channel-archive.png", "The after run presses 归档; the row gains 已归档 and the active queue filter is cleared so the header stops offering it.")}
${pair("Channel 所有者：真实增删", "after-channel-owners.png", "after-channel-owner-added.png", "A second service account (前台主管) is added through the owner sheet; the owner count rises from 1 to 2. The next pair removes it and returns to 1.")}
${pair("Channel 所有者：移除", "after-channel-owner-added.png", "after-channel-owner-removed.png", "Removing the second owner is a real relation delete; the last-owner guard remains server-enforced.")}
${pair("首屏元数据（重启后）", "after-channel-manage.png", "after-queue-first-load.png", "After a real process restart, a fresh /board?channel=lobby load shows the 大堂 alias from channelAdmin preload. The switcher's option menu is asserted to contain 大堂 and exclude archived 前台运营/运营归档 (see after-channel-options.png).")}
${pair("自动化空态与创建", "before-automation-empty.png", "after-automation-empty.png", "Before: dead end claiming automation is deployment-only. After: create schedule/watcher entries; the next pair shows the schedule form.")}
${pair("自动化创建表单", "before-automation-empty.png", "after-automation-create.png", "The create sheet writes POST /v1/board/schedules (hourly/daily/weekly) or POST /v1/board/watchers with the bounded post action.")}
${pair("同步未启用", "before-sync-disabled.png", "after-sync-disabled.png", "Before: the real 404 sync_disabled was rendered as 任务不存在 / 任务不存在，或你没有访问这个频道. After: an explicit 同步未启用 face naming board.sync.enabled, with no retry loop.")}
<section><h2>390-wide 管理面板</h2><p>Real web viewport 390×844 (the project's mobile gate width).</p><div class="pair">
<figure><img src="shots/after-channel-manage-390.png" alt="390 channel manage" /><figcaption>管理 · 390</figcaption></figure>
<figure><img src="shots/after-channel-rename-390.png" alt="390 channel rename" /><figcaption>改名 · 390</figcaption></figure>
<figure><img src="shots/after-channel-owner-390.png" alt="390 channel owners" /><figcaption>所有者 · 390</figcaption></figure>
</div></section>
<section><h2>首屏切换器选项</h2><p>Post-restart fresh load; the menu contains 大堂 and omits the archived 前台运营/运营归档. Committed recycle evidence: <code>after-recycle.txt</code>.</p><figure><img src="shots/after-channel-options.png" alt="channel switcher options" /><figcaption>Switcher options · first load</figcaption></figure></section>
<section><h2>Capture commands</h2><pre>${esc(results.map((row) => `[${row.status === 0 ? "ok" : "FAIL"}] ${row.command}\n  cwd ${row.cwd}\n  ${row.seconds}s`).join("\n\n"))}</pre></section>
<section><h2>Evidence files</h2><p>${esc(files.join(", "))}</p><p>Missing: ${missing.length === 0 ? "none" : esc(missing.join(", "))}</p></section>
</main></body></html>`;
writeFileSync(join(evidence, "index.html"), html);
console.log(`evidence: ${join(evidence, "index.html")}`);
if (status !== "PASS") process.exitCode = 1;
