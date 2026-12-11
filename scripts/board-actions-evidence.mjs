#!/usr/bin/env node
// Before/after UI evidence for issue #187 (board actions + channels).
//
// The script is the only producer of the screenshots and the HTML report:
//   1. builds the current web bundle (`after`) and the origin/main bundle
//      (`before`) with `nsh package --target web` (nsh 0.9.0's web *test* target
//      is blocked upstream; packaging works and is what releases use);
//   2. builds the current keel binary and serves both bundles through the real
//      `keel serve --project --web-dir` on port 13681 against one isolated
//      SQLite project, so every shot is the product over real HTTP;
//   3. drives Chromium with Playwright, taking the same routes in both builds;
//   4. writes report.html with each pair, the commands and their logs.
//
// Usage: node scripts/board-actions-evidence.mjs [--keep]
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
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

const playwrightModule =
  process.env.PLAYWRIGHT_MODULE ?? "/Users/kzf/.npm/_npx/9833c18b2d85bc59/node_modules/playwright/index.mjs";
const chromiumExecutable =
  process.env.PLAYWRIGHT_CHROMIUM ??
  "/Users/kzf/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";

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

let server = await startServer(join(work, "after/Keel"), "after");
try {
  const channel = await fetch(`${base}/v1/board/channels`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ path: "frontdesk" }),
  });
  if (!channel.ok) throw new Error(`create channel: ${channel.status} ${await channel.text()}`);
  const task = await fetch(`${base}/v1/board/tasks`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ channel: "frontdesk", text: "整理今天的客房清洁清单", labels: {}, for: null }),
  });
  if (!task.ok) throw new Error(`create task: ${task.status} ${await task.text()}`);
  writeFileSync(join(evidence, "seed.json"), JSON.stringify({ channel: "frontdesk", task: await task.json() }, null, 2));
} catch (error) {
  await stopServer(server, "after");
  throw error;
}

// 3. Browser capture.
const playwright = await import(pathToFileURL(playwrightModule).href);
const browser = await playwright.chromium.launch({ executablePath: chromiumExecutable, headless: true });
async function capture(label) {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  const shot = async (name) => {
    // Let the native sheet/dialog slide settle; an early shot caught a sheet
    // half-way in and clipped its right edge.
    await page.waitForTimeout(450);
    await page.screenshot({ path: join(shots, name), fullPage: true });
    console.log(`  shot ${name}`);
  };
  const tid = (id) => `[data-testid="${id}"]`;
  const wait = (id, timeout = 30_000) => page.locator(tid(id)).first().waitFor({ state: "visible", timeout });

  await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await wait("board-row-3");
  if (label === "after") await wait("board-channel-select");
  await shot(`${label}-queue.png`);

  await page.locator(tid("board-new-task")).click();
  await wait("board-new-task-text");
  await shot(`${label}-new-task.png`);

  if (label === "after") {
    await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
    await wait("board-page");
    await page.locator(tid("board-channel-manage")).click();
    await wait("board-channel-manage-row-frontdesk");
    await shot("after-channel-manage.png");

    await page.locator(tid("board-channel-rename-frontdesk")).click();
    await wait("board-channel-rename-input");
    await shot("after-channel-rename.png");

    await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
    await wait("board-page");
    await page.locator(tid("board-channel-manage")).click();
    await wait("board-channel-manage-row-frontdesk");
    await page.locator(tid("board-channel-owners-frontdesk")).click();
    await page
      .locator('[data-testid="board-channel-owner-select"], [data-testid="board-channel-owner-input"]')
      .first()
      .waitFor({ state: "visible", timeout: 30_000 });
    await shot("after-channel-owners.png");
  }

  await page.goto(`${base}/board/automation`, { waitUntil: "domcontentloaded" });
  await wait("board-automation-empty");
  await shot(`${label}-automation-empty.png`);
  if (label === "after") {
    await page.locator(tid("board-schedule-create-open")).click();
    await wait("board-schedule-create-text");
    await shot("after-automation-create.png");
  }

  await page.goto(`${base}/board/sync`, { waitUntil: "domcontentloaded" });
  if (label === "after") {
    await wait("board-sync-disabled");
    await shot("after-sync-disabled.png");
  } else {
    await wait("board-sync-error");
    await shot("before-sync-disabled.png");
  }
  await page.close();
}
try {
  await capture("after");
} finally {
  await stopServer(server, "after");
}
server = await startServer(join(work, "before/Keel"), "before");
try {
  await capture("before");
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
  "after-channel-owners.png", "after-automation-empty.png", "after-automation-create.png", "after-sync-disabled.png",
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
${pair("任务面板头部与新建任务", "before-queue.png", "after-queue.png", "Before: no channel concept, only a filter and a one-time create sheet. After: active-channel switcher + 管理频道 in the header; New Task defaults to the active channel.")}
${pair("新建任务表单", "before-new-task.png", "after-new-task.png", "The form is visually unchanged. The 400 fix is the request body: lease is now sent only with claim; see the HTTP transcript and board HTTP test.")}
${pair("Channel 管理", "before-queue.png", "after-channel-manage.png", "Before: no list/switch/rename/archive/owner surface. After: the board.manage sheet lists every channel with display name, archive mark and owner count.")}
${pair("Channel 改名 / 所有者", "before-queue.png", "after-channel-rename.png", "Rename changes only the display alias (the path is immutable). The owner sheet adds/removes existing board_channel owner relations and refuses the last owner.")}
${pair("自动化空态与创建", "before-automation-empty.png", "after-automation-empty.png", "Before: dead end claiming automation is deployment-only. After: create schedule/watcher entries; the next pair shows the schedule form.")}
${pair("自动化创建表单", "before-automation-empty.png", "after-automation-create.png", "The create sheet writes POST /v1/board/schedules (hourly/daily/weekly) or POST /v1/board/watchers with the bounded post action.")}
${pair("同步未启用", "before-sync-disabled.png", "after-sync-disabled.png", "Before: the real 404 sync_disabled was rendered as 任务不存在 / 任务不存在，或你没有访问这个频道. After: an explicit 同步未启用 face naming board.sync.enabled, with no retry loop.")}
<section><h2>Capture commands</h2><pre>${esc(results.map((row) => `[${row.status === 0 ? "ok" : "FAIL"}] ${row.command}\n  cwd ${row.cwd}\n  ${row.seconds}s`).join("\n\n"))}</pre></section>
<section><h2>Evidence files</h2><p>${esc(files.join(", "))}</p><p>Missing: ${missing.length === 0 ? "none" : esc(missing.join(", "))}</p></section>
</main></body></html>`;
writeFileSync(join(evidence, "index.html"), html);
console.log(`evidence: ${join(evidence, "index.html")}`);
if (status !== "PASS") process.exitCode = 1;
