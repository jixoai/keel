#!/usr/bin/env node
// Real-browser evidence for issue #185 (realtime-only board queue).
//
// The script is the only producer of the screenshots and the HTML report:
//   1. builds the current keel binary, the current web bundle (`after`) and the
//      `origin/main` web bundle (`before`) with `nsh package --target web`;
//   2. serves both bundles through the real `keel serve --project --web-dir`
//      against one isolated SQLite project on 127.0.0.1:13684;
//   3. drives Chromium at 1440×900 and 390×844:
//        before: the queue still renders `board-refresh`;
//        after:  no refresh control, normal live queue;
//        disconnect: kill the server, assert 「实时连接已断开」 + 「重连」;
//        recovery: restart the server, create a task while the stream is down,
//                  reconnect (manual at 1440, transport backoff at 390), assert
//                  the new row appears once and the old queue is preserved.
//
// Overrides (portable across machines):
//   KEEL_BOARD_REALTIME_WORK   work directory (default /tmp/keel-185-evidence)
//   KEEL_BOARD_REALTIME_PORT   port (default 13684, inside 13610-13799)
//   PLAYWRIGHT_MODULE          playwright/index.mjs path
//   PLAYWRIGHT_CHROMIUM        Chromium executable path
//
// Usage: node scripts/board-realtime-evidence.mjs [--no-build]
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync, mkdirSync, openSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import assert from "node:assert/strict";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const noBuild = process.argv.includes("--no-build");
const work = process.env.KEEL_BOARD_REALTIME_WORK ?? "/tmp/keel-185-evidence";
const port = Number(process.env.KEEL_BOARD_REALTIME_PORT ?? 13684);
const base = `http://127.0.0.1:${port}`;
const project = join(work, "project");
const bin = join(work, "keel");
const afterDir = join(work, "after");
const beforeDir = join(work, "before");
const beforeTree = join(work, "before-tree");
const stamp = new Date().toISOString().replace(/[-:]/g, "").replace(/\.\d+Z$/, "Z");
const evidence = join(root, "openspec/changes/keel-board-realtime-reconnect/evidence", `ui-${stamp}`);
const shots = join(evidence, "shots");
mkdirSync(shots, { recursive: true });
mkdirSync(work, { recursive: true });

const headSha = execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
const branch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
const baseSha = execFileSync("git", ["rev-parse", "origin/main"], { cwd: root, encoding: "utf8" }).trim();
writeFileSync(join(evidence, "head.txt"), `head ${headSha}\nbranch ${branch}\norigin/main ${baseSha}\n`);

const logs = [];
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
  logs.push({ label, command: [command, ...args].join(" "), cwd, status, seconds: ((Date.now() - started) / 1000).toFixed(1) });
  if (status !== 0) throw new Error(`${label} failed (${status}); see ${join(evidence, `${label}.log`)}`);
}

// nsh's web runtime compiles wasm; cc-rs looks for `llvm-ar` on PATH.
const tools = join(work, "tools");
mkdirSync(tools, { recursive: true });
const rustAr = execFileSync("bash", ["-lc", "ls ~/.rustup/toolchains/*/lib/rustlib/*/bin/llvm-ar 2>/dev/null | head -1"], {
  encoding: "utf8",
}).trim();
if (rustAr) execFileSync("ln", ["-sf", rustAr, join(tools, "llvm-ar")]);
// A per-run signing key keeps the browser session valid across the deliberate
// server restart; `keel serve` otherwise uses an ephemeral key per process.
// It is generated here and never printed or written.
const sessionKey = randomBytes(32).toString("base64");
const env = { ...process.env, PATH: `${tools}:${process.env.PATH ?? ""}`, KEEL_SECRET_KEY: sessionKey };

async function loadPlaywright() {
  if (process.env.PLAYWRIGHT_MODULE) return import(pathToFileURL(process.env.PLAYWRIGHT_MODULE).href);
  try {
    return await import("playwright");
  } catch {}
  const cache = join(homedir(), ".npm/_npx");
  if (existsSync(cache)) {
    for (const entry of readdirSync(cache)) {
      const candidate = join(cache, entry, "node_modules/playwright/index.mjs");
      if (existsSync(candidate)) return import(pathToFileURL(candidate).href);
    }
  }
  throw new Error("playwright not found; set PLAYWRIGHT_MODULE");
}

function chromiumExecutable() {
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

// 1. Builds.
if (!noBuild) {
  run("build-keel", "go", ["build", "-o", bin, "./cmd/keel"], root);
  rmSync(afterDir, { recursive: true, force: true });
  run("build-after-web", "nsh", ["package", "--target", "web", "-o", afterDir], join(root, "web"));

  rmSync(beforeTree, { recursive: true, force: true });
  mkdirSync(beforeTree, { recursive: true });
  execFileSync("git", ["archive", baseSha, "-o", join(beforeTree, "tree.tar")], { cwd: root });
  run("extract-before", "tar", ["-xf", "tree.tar"], beforeTree);
  rmSync(beforeDir, { recursive: true, force: true });
  run("build-before-web", "nsh", ["package", "--target", "web", "-o", beforeDir], join(beforeTree, "web"));
}
if (!existsSync(bin)) throw new Error(`missing ${bin}; run without --no-build`);
if (!existsSync(join(afterDir, "Keel"))) throw new Error(`missing ${afterDir}/Keel; run without --no-build`);
if (!existsSync(join(beforeDir, "Keel"))) throw new Error(`missing ${beforeDir}/Keel; run without --no-build`);

// 2. One isolated project. Both bundles serve the same seeded tenant.
rmSync(project, { recursive: true, force: true });
rmSync(join(work, "home"), { recursive: true, force: true });
mkdirSync(join(project, "data"), { recursive: true });
mkdirSync(join(work, "home"), { recursive: true });
writeFileSync(
  join(project, "keel.toml"),
  `version = 1

[project]
name = "board-realtime-evidence"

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

async function startServer(webDir, label) {
  const logPath = join(evidence, `${label}-server.log`);
  const out = openSync(logPath, "w");
  const child = spawn(bin, ["serve", "--project", project, "--web-dir", webDir], {
    cwd: work,
    env: { ...env, KEEL_HOME: join(work, "home") },
    stdio: ["ignore", out, out],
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
  // Give the listener a moment to disappear before the next start.
  const freeDeadline = Date.now() + 5_000;
  while (Date.now() < freeDeadline) {
    const lsof = spawnSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" });
    if (!lsof.stdout?.trim()) break;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  const lsof = spawnSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" });
  writeFileSync(join(evidence, `${label}-recycle.txt`), `pid ${pid}\n${lsof.stdout ?? ""}${lsof.stderr ?? ""}`);
}

let server = null;
let browser = null;
const transcript = { base, port, head: headSha, branch, baseSha, generatedAt: new Date().toISOString(), runs: {}, ok: false };
try {
  // Seed the after tenant (same project is reused by the before bundle).
  server = await startServer(join(afterDir, "Keel"), "after-seed");
  for (const path of ["work", "frontdesk"]) await request("POST", "/v1/board/channels", { path });
  const first = await request("POST", "/v1/board/tasks", {
    channel: "work",
    text: "实时队列里的第一单",
    labels: {},
    for: null,
  });
  const second = await request("POST", "/v1/board/tasks", {
    channel: "work",
    text: "实时队列里的第二单",
    labels: {},
    for: null,
  });
  const seededIds = [first.task?.id, second.task?.id].filter(Boolean);
  if (seededIds.length !== 2) throw new Error(`seed task ids = ${JSON.stringify({ first, second })}`);
  writeFileSync(join(evidence, "seed.json"), JSON.stringify({ seededIds, first, second }, null, 2));

  const playwright = await loadPlaywright();
  browser = await playwright.chromium.launch({ executablePath: chromiumExecutable(), headless: true });
  const tid = (id) => `[data-testid="${id}"]`;
  const wait = (page, id, timeout = 30_000) => page.locator(tid(id)).first().waitFor({ state: "visible", timeout });
  const shot = async (page, name) => {
    await page.waitForTimeout(450);
    await page.screenshot({ path: join(shots, name), fullPage: true });
    console.log(`  shot ${name}`);
  };
  const live = (page, timeout = 45_000) =>
    page.locator(tid("board-live")).getByText("实时", { exact: true }).waitFor({ state: "visible", timeout });
  const disconnected = (page) => page.locator(tid("board-connection")).first().waitFor({ state: "visible", timeout: 30_000 });
  const queueReady = async (page) => {
    await wait(page, "board-page");
    await wait(page, `board-row-${seededIds[0]}`);
    await wait(page, "board-channel-select");
  };
  const openBoard = async (page) => {
    await page.goto(`${base}/board?channel=work`, { waitUntil: "domcontentloaded" });
    await queueReady(page);
  };
  const newTask = async (text) => {
    const body = await request("POST", "/v1/board/tasks", { channel: "work", text, labels: {}, for: null });
    const id = body.task?.id ?? body.message?.id;
    if (!id) throw new Error(`new task response has no id: ${JSON.stringify(body)}`);
    return id;
  };
  const countRow = (page, id) => page.locator(tid(`board-row-${id}`)).count();

  // ---- before: the queue still renders the manual refresh button ----
  await stopServer(server, "after-seed");
  server = await startServer(join(beforeDir, "Keel"), "before");
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 900 } });
    await openBoard(page);
    const refresh = await page.locator(tid("board-refresh")).count();
    assert.ok(refresh >= 1, `before ${width}: expected the old refresh control`);
    await shot(page, `before-queue-${width}.png`);
    transcript.runs[`before-${width}`] = { refreshControls: refresh, href: await page.evaluate(() => location.href) };
    await page.close();
  }
  await stopServer(server, "before");

  // ---- after: realtime-only queue, disconnect, reconnect/recovery ----
  server = await startServer(join(afterDir, "Keel"), "after");

  async function captureAfter(width, mode) {
    const page = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 900 } });
    await openBoard(page);
    await live(page);
    assert.equal(await page.locator(tid("board-refresh")).count(), 0, `after ${width}: no refresh control`);
    await shot(page, `after-queue-${width}.png`);
    const hrefBefore = await page.evaluate(() => location.href);
    const rowsBefore = await countRow(page, seededIds[0]);
    assert.equal(rowsBefore, 1, `after ${width}: first seeded row`);

    if (mode === "manual") {
      // Block retries before killing the server so the reconnect entry stays
      // visible until we exercise it; an already-open stream is unaffected.
      await page.route("**/v1/board/events*", (route) => route.abort());
    }
    const killedAt = Date.now();
    await stopServer(server, `after-killed-${width}`);
    await disconnected(page);
    const connectionText = await page.locator(tid("board-connection")).innerText();
    const connectionFlat = connectionText.replace(/\s+/g, "");
    assert.ok(connectionFlat.includes("实时连接已断开"), `after ${width}: disconnect copy = ${connectionText}`);
    assert.ok(connectionFlat.includes("断开前的数据"), `after ${width}: stale rows must be named = ${connectionText}`);
    const badge = await page.locator(tid("board-live")).innerText();
    assert.ok(!badge.includes("实时"), `after ${width}: badge still live = ${badge}`);
    assert.equal(await countRow(page, seededIds[0]), 1, `after ${width}: queue rows stay visible while disconnected`);
    await shot(page, `after-disconnect-${width}.png`);

    server = await startServer(join(afterDir, "Keel"), `after-restart-${width}`);
    const duringText = `断线期间新增的任务 ${width}`;
    const newId = await newTask(duringText);

    if (mode === "manual") {
      await wait(page, "board-reconnect");
      await page.locator(tid("board-reconnect")).click();
      await page.waitForTimeout(350);
      // The blocked attempt must not pretend to be live.
      assert.equal(await page.locator(tid("board-connection")).count(), 1, `after ${width}: blocked retry stays disconnected`);
      await page.unroute("**/v1/board/events*");
      await page.locator(tid("board-reconnect")).click();
    }

    await wait(page, `board-row-${newId}`, 45_000);
    await live(page, 45_000);
    await page.locator(tid("board-connection")).waitFor({ state: "hidden", timeout: 45_000 });
    assert.equal(await countRow(page, newId), 1, `after ${width}: the caught-up task appears exactly once`);
    assert.equal(await countRow(page, seededIds[0]), 1, `after ${width}: old rows are preserved`);
    const hrefAfter = await page.evaluate(() => location.href);
    assert.equal(new URL(hrefAfter).searchParams.get("channel"), "work", `after ${width}: channel filter preserved`);
    await shot(page, `after-recovered-${width}.png`);
    transcript.runs[`after-${width}`] = {
      mode,
      refreshControls: 0,
      hrefBefore,
      hrefAfter,
      disconnectedAfterMs: Date.now() - killedAt,
      connectionText,
      badgeWhileDown: badge,
      newTaskId: newId,
      newRowCount: await countRow(page, newId),
      oldRowCount: await countRow(page, seededIds[0]),
    };
    await page.close();
  }

  await captureAfter(1440, "manual");
  // The 390 run proves the transport's own backoff recovers without a press.
  await captureAfter(390, "auto");
  transcript.ok = true;
} catch (error) {
  transcript.error = String(error?.stack ?? error);
  writeFileSync(join(evidence, "transcript.json"), JSON.stringify(transcript, null, 2));
  throw error;
} finally {
  if (browser) await browser.close();
  if (server) await stopServer(server, "final");
}

writeFileSync(join(evidence, "transcript.json"), JSON.stringify(transcript, null, 2));

// 3. Report. Every planned capture is required; a missing PNG is UNCOVERED.
const required = [
  "before-queue-1440.png",
  "before-queue-390.png",
  "after-queue-1440.png",
  "after-queue-390.png",
  "after-disconnect-1440.png",
  "after-disconnect-390.png",
  "after-recovered-1440.png",
  "after-recovered-390.png",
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
const figure = (name, caption) => {
  const meta = png(name);
  return meta
    ? `<figure><img src="shots/${name}" alt="${esc(caption)}" /><figcaption>${esc(caption)} · ${meta.width}×${meta.height}</figcaption></figure>`
    : `<figure class="bad">missing ${esc(name)}</figure>`;
};
const status = logs.every((row) => row.status === 0) && missing.length === 0 && transcript.ok ? "PASS" : "FAIL";
const rows = Object.entries(transcript.runs)
  .map(([name, run]) => `<tr><td>${esc(name)}</td><td><code>${esc(run.mode ?? "normal")}</code></td><td>${run.refreshControls}</td><td><code>${esc(run.hrefAfter ?? run.href ?? "")}</code></td><td>${run.newRowCount ?? "—"}</td><td>${run.oldRowCount ?? "—"}</td></tr>`)
  .join("\n");
const html = `<!doctype html><html lang="zh"><head><meta charset="utf-8" />
<title>Issue #185 · board realtime-only queue</title>
<style>
body{font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:0;background:#f6f5f2;color:#1d1d1b}
main{max-width:1180px;margin:0 auto;padding:40px 24px 80px}h1{font-size:28px;margin:0 0 6px}
.meta{color:#666;margin:0 0 24px}.pill{display:inline-block;padding:2px 10px;border-radius:999px;background:${status === "PASS" ? "#dff3e4" : "#fbe0de"};color:${status === "PASS" ? "#1f6b34" : "#8a2018"}}
section{background:#fff;border:1px solid #e4e1da;border-radius:12px;padding:18px 20px;margin:18px 0}
h2{font-size:18px;margin:0 0 4px}p{margin:0 0 12px;color:#555}
.pair{display:grid;grid-template-columns:1fr 1fr;gap:14px}figure{margin:0}img{width:100%;border:1px solid #ddd;border-radius:8px;display:block}
figcaption{font-size:12px;color:#777;padding-top:4px}.bad{color:#a11}
code{background:#f0eee9;padding:1px 5px;border-radius:4px}pre{white-space:pre-wrap;background:#1e1e1e;color:#ddd;padding:14px;border-radius:8px;font-size:12px;max-height:420px;overflow:auto}
table{border-collapse:collapse;width:100%}td,th{border:1px solid #ddd;padding:6px 10px;text-align:left;font-size:13px}
</style></head><body><main>
<h1>Issue #185 · 任务队列移除刷新，断线只保留实时状态与重连</h1>
<p class="meta">Head <code>${esc(headSha)}</code> · branch <code>${esc(branch)}</code> · base <code>${esc(baseSha)}</code> · real <code>keel serve</code> on port ${port} · generated ${esc(stamp)} · <span class="pill">${status}</span> · <strong>UNCOVERED=${missing.length}</strong></p>
<section><h2>Before / after · 队列</h2><p>Before (origin/main) still renders the manual 刷新 control. After has no refresh control; the queue is live-only. Both are real packaged bundles over the real server.</p>
<div class="pair">${figure("before-queue-1440.png", "Before · 1440")}${figure("after-queue-1440.png", "After · 1440")}</div>
<div class="pair">${figure("before-queue-390.png", "Before · 390")}${figure("after-queue-390.png", "After · 390")}</div></section>
<section><h2>断线状态</h2><p>The server was killed while the page stayed open. The queue keeps the rows it already had, the badge leaves 实时, and 「实时连接已断开」 + 「重连」 replace the refresh button. The copy names the rows as pre-disconnect data.</p>
<div class="pair">${figure("after-disconnect-1440.png", "Disconnected · 1440")}${figure("after-disconnect-390.png", "Disconnected · 390")}</div></section>
<section><h2>恢复</h2><p>After restarting the same server and creating a task while the stream was down: 1440 presses 「重连」 (after one blocked retry to prove it stays disconnected), 390 lets the transport backoff reconnect. Both catch up from the cursor; the new task appears exactly once and old rows remain.</p>
<div class="pair">${figure("after-recovered-1440.png", "Recovered · 1440")}${figure("after-recovered-390.png", "Recovered · 390")}</div></section>
<section><h2>Assertions</h2><table><tr><th>Run</th><th>mode</th><th>refresh controls</th><th>final URL</th><th>new rows</th><th>old rows</th></tr>${rows}</table>
<pre>${esc(JSON.stringify(transcript.runs, null, 2))}</pre></section>
<section><h2>Coverage</h2><p>Required captures: ${required.length}; present: ${required.length - missing.length}; missing: ${missing.length === 0 ? "none" : esc(missing.join(", "))}. <strong>UNCOVERED=${missing.length}</strong></p>
<table><tr><th>Capture</th><th>Bytes</th></tr>${required.map((name) => `<tr><td>${esc(name)}</td><td>${png(name)?.bytes ?? "missing"}</td></tr>`).join("")}</table></section>
<section><h2>Commands</h2><pre>${esc(logs.map((row) => `[${row.status === 0 ? "ok" : "FAIL"}] ${row.command}\n  cwd ${row.cwd}\n  ${row.seconds}s`).join("\n\n"))}</pre></section>
</main></body></html>`;
writeFileSync(join(evidence, "report.html"), html);
writeFileSync(join(evidence, "index.html"), html);
console.log(`evidence: ${join(evidence, "report.html")}`);
if (status !== "PASS") process.exitCode = 1;
