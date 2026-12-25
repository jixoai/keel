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
const originMainAtCapture = execFileSync("git", ["rev-parse", "origin/main"], { cwd: root, encoding: "utf8" }).trim();
const branchBase = execFileSync("git", ["merge-base", "HEAD", originMainAtCapture], { cwd: root, encoding: "utf8" }).trim();
writeFileSync(
  join(evidence, "head.txt"),
  `head ${headSha}\nbranch ${branch}\nbranch base ${branchBase}\norigin/main at capture ${originMainAtCapture}\n`,
);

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
  execFileSync("git", ["archive", originMainAtCapture, "-o", join(beforeTree, "tree.tar")], { cwd: root });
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
const transcript = {
  base,
  port,
  head: headSha,
  branch,
  branchBase,
  originMainAtCapture,
  generatedAt: new Date().toISOString(),
  runs: {},
  ok: false,
};
try {
  // Seed the after tenant (same project is reused by the before bundle).
  server = await startServer(join(afterDir, "Keel"), "after-seed");
  for (const path of ["work", "frontdesk"]) await request("POST", "/v1/board/channels", { path });
  const frontdeskIds = [];
  for (let index = 0; index < 2; index += 1) {
    const body = await request("POST", "/v1/board/tasks", {
      channel: "frontdesk",
      text: `前台队列任务 ${index + 1}`,
      labels: {},
      for: null,
    });
    const id = body.task?.id ?? body.message?.id;
    if (id) frontdeskIds.push(id);
  }
  // > PAGE_LIMIT (50) open tasks: the newest root is deliberately outside page
  // 1 so a catch-up page reset would hide a task created while disconnected.
  const workIds = [];
  for (let index = 0; index < 55; index += 1) {
    const body = await request("POST", "/v1/board/tasks", {
      channel: "work",
      text: `溢出队列任务 ${String(index + 1).padStart(2, "0")}`,
      labels: {},
      for: null,
    });
    const id = body.task?.id ?? body.message?.id;
    if (id) workIds.push(id);
  }
  if (frontdeskIds.length !== 2 || workIds.length !== 55) {
    throw new Error(`seed task ids = ${JSON.stringify({ frontdeskIds, workIds })}`);
  }
  writeFileSync(join(evidence, "seed.json"), JSON.stringify({ frontdeskIds, workIds, workSeeded: workIds.length }, null, 2));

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
  const queueReady = async (page, anchorId) => {
    await wait(page, "board-page");
    await wait(page, `board-row-${anchorId}`);
    await wait(page, "board-channel-select");
  };
  const openBoard = async (page, channel, anchorId) => {
    await page.goto(`${base}/board?channel=${encodeURIComponent(channel)}`, { waitUntil: "domcontentloaded" });
    await queueReady(page, anchorId);
  };
  const newTask = async (channel, text) => {
    const body = await request("POST", "/v1/board/tasks", { channel, text, labels: {}, for: null });
    const id = body.task?.id ?? body.message?.id;
    if (!id) throw new Error(`new task response has no id: ${JSON.stringify(body)}`);
    return id;
  };
  const countRow = (page, id) => page.locator(tid(`board-row-${id}`)).count();
  const rowCount = (page) =>
    page.evaluate(
      () =>
        [...document.querySelectorAll('[data-testid^="board-row-"]')].filter((el) =>
          /^board-row-\d+$/.test(el.getAttribute("data-testid") ?? ""),
        ).length,
    );
  const waitRowCount = (page, expected, timeout = 20_000) =>
    page.waitForFunction(
      (count) =>
        [...document.querySelectorAll('[data-testid^="board-row-"]')].filter((el) =>
          /^board-row-\d+$/.test(el.getAttribute("data-testid") ?? ""),
        ).length === count,
      expected,
      { timeout },
    );

  // ---- before: the queue still renders the manual refresh button ----
  await stopServer(server, "after-seed");
  server = await startServer(join(beforeDir, "Keel"), "before");
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 900 } });
    await openBoard(page, "frontdesk", frontdeskIds[0]);
    const refresh = await page.locator(tid("board-refresh")).count();
    assert.ok(refresh >= 1, `before ${width}: expected the old refresh control`);
    await shot(page, `before-queue-${width}.png`);
    transcript.runs[`before-${width}`] = { refreshControls: refresh, href: await page.evaluate(() => location.href) };
    await page.close();
  }
  await stopServer(server, "before");

  // ---- after: realtime-only queue, disconnect, reconnect/recovery ----
  server = await startServer(join(afterDir, "Keel"), "after");

  async function captureNormal(width, expectedRows) {
    const page = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 900 } });
    await openBoard(page, "frontdesk", frontdeskIds[0]);
    await live(page);
    await waitRowCount(page, expectedRows);
    assert.equal(await page.locator(tid("board-refresh")).count(), 0, `after ${width}: no refresh control`);
    await shot(page, `after-queue-${width}.png`);
    transcript.runs[`after-${width}`] = {
      kind: "normal",
      refreshControls: 0,
      href: await page.evaluate(() => location.href),
      rows: await rowCount(page),
    };
    await page.close();
  }

  async function captureDisconnect(width, mode, channel, anchorId, expectedRowsBefore) {
    const page = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 900 } });
    await openBoard(page, channel, anchorId);
    await live(page);
    await waitRowCount(page, expectedRowsBefore);
    assert.equal(await page.locator(tid("board-refresh")).count(), 0, `after ${width}: no refresh control`);
    const rowsBefore = await rowCount(page);
    assert.equal(rowsBefore, expectedRowsBefore, `after ${width}: loaded rows before disconnect`);
    const loadMoreBefore = await page.locator(tid("board-load-more")).count();
    const hrefBefore = await page.evaluate(() => location.href);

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
    assert.equal(await rowCount(page), rowsBefore, `after ${width}: queue rows stay visible while disconnected`);
    await shot(page, `after-disconnect-${width}.png`);

    server = await startServer(join(afterDir, "Keel"), `after-restart-${width}`);
    const duringText = `断线期间新增的任务 ${width}`;
    const newId = await newTask(channel, duringText);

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
    await waitRowCount(page, expectedRowsBefore + 1, 45_000);
    assert.equal(await countRow(page, newId), 1, `after ${width}: the caught-up task appears exactly once`);
    assert.equal(await countRow(page, anchorId), 1, `after ${width}: old rows are preserved`);
    const rowsAfter = await rowCount(page);
    // The page reset must not erase the replay-inserted newest row; only the
    // already-loaded first page plus that row should be present.
    assert.equal(rowsAfter, expectedRowsBefore + 1, `after ${width}: page rows after reconciliation`);
    const queueText = await page.locator(tid("board-queue")).innerText();
    assert.ok(queueText.includes(`本页 ${expectedRowsBefore + 1} 条`), `after ${width}: footer count = ${queueText}`);
    if (loadMoreBefore) assert.equal(await page.locator(tid("board-load-more")).count(), 1, `after ${width}: pagination stays available`);
    const hrefAfter = await page.evaluate(() => location.href);
    assert.equal(new URL(hrefAfter).searchParams.get("channel"), channel, `after ${width}: channel filter preserved`);
    // The overflow run's newest row is at the bottom of the scroll area; put
    // it in the captured frame so the screenshot shows the caught-up task.
    await page.locator(tid(`board-row-${newId}`)).scrollIntoViewIfNeeded();
    await page.waitForTimeout(250);
    await shot(page, `after-recovered-${width}.png`);
    const newRowCount = await countRow(page, newId);
    const oldRowCount = await countRow(page, anchorId);
    await page.close();
    return {
      mode,
      channel,
      refreshControls: 0,
      hrefBefore,
      hrefAfter,
      disconnectedAfterMs: Date.now() - killedAt,
      connectionText,
      badgeWhileDown: badge,
      rowsBefore,
      rowsAfter,
      loadMoreBefore,
      newTaskId: newId,
      newRowCount,
      oldRowCount,
    };
  }

  await captureNormal(1440, frontdeskIds.length);
  await captureNormal(390, frontdeskIds.length);
  transcript.runs["after-1440-overflow"] = await captureDisconnect(1440, "manual", "work", workIds[0], workIds.length);
  transcript.runs["after-390-recovery"] = await captureDisconnect(390, "auto", "frontdesk", frontdeskIds[0], frontdeskIds.length);
  transcript.overflow = {
    seededWorkTasks: workIds.length,
    pageLimit: 50,
    newestTaskDuringDisconnect: transcript.runs["after-1440-overflow"].newTaskId,
    rowsBefore: transcript.runs["after-1440-overflow"].rowsBefore,
    rowsAfter: transcript.runs["after-1440-overflow"].rowsAfter,
    visibleNewRowCount: transcript.runs["after-1440-overflow"].newRowCount,
  };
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
  .map(([name, run]) => {
    const mode = run.mode ?? run.kind ?? "normal";
    const rowSpan = run.rowsBefore === undefined ? `${run.rows ?? "—"}` : `${run.rowsBefore} → ${run.rowsAfter}`;
    return `<tr><td>${esc(name)}</td><td><code>${esc(mode)}</code></td><td>${run.refreshControls}</td><td>${rowSpan}</td><td><code>${esc(run.hrefAfter ?? run.href ?? "")}</code></td><td>${run.newRowCount ?? "—"}</td><td>${run.oldRowCount ?? "—"}</td></tr>`;
  })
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
<p class="meta">Head <code>${esc(headSha)}</code> · branch <code>${esc(branch)}</code> · branch base <code>${esc(branchBase)}</code> · origin/main at capture <code>${esc(originMainAtCapture)}</code> · real <code>keel serve</code> on port ${port} · generated ${esc(stamp)} · <span class="pill">${status}</span> · <strong>UNCOVERED=${missing.length}</strong></p>
<section><h2>Before / after · 队列</h2><p>Before (origin/main at capture) still renders the manual 刷新 control. After has no refresh control; the queue is live-only. Both are real packaged bundles over the real server. The normal screenshots use the two-task frontdesk channel; the overflow probe uses the 55-task work channel.</p>
<div class="pair">${figure("before-queue-1440.png", "Before · 1440")}${figure("after-queue-1440.png", "After · 1440")}</div>
<div class="pair">${figure("before-queue-390.png", "Before · 390")}${figure("after-queue-390.png", "After · 390")}</div></section>
<section><h2>断线状态</h2><p>The server was killed while the page stayed open. The queue keeps the rows it already had, the badge leaves 实时, and 「实时连接已断开」 + 「重连」 replace the refresh button. The copy names the rows as pre-disconnect data.</p>
<div class="pair">${figure("after-disconnect-1440.png", "Disconnected · 1440 (55-task work)")}${figure("after-disconnect-390.png", "Disconnected · 390 (frontdesk)")}</div></section>
<section><h2>恢复与 >50 行回放</h2><p>After restarting the same server and creating a task while the stream was down: 1440 (55-task work channel; page 1 is 50 and the other 5 arrive live) presses 「重连」 after one blocked retry; 390 lets the transport backoff reconnect. Both catch up from the cursor. The 1440 newest task is outside page 1, so this directly covers the P1 race: loaded rows before ${transcript.overflow?.rowsBefore ?? "?"}, after ${transcript.overflow?.rowsAfter ?? "?"} (page 1 + already-loaded rows + the replay-inserted newest row), new row count ${transcript.overflow?.visibleNewRowCount ?? "?"}. Old rows remain.</p>
<div class="pair">${figure("after-recovered-1440.png", "Recovered · 1440 (overflow probe)")}${figure("after-recovered-390.png", "Recovered · 390")}</div></section>
<section><h2>Assertions</h2><table><tr><th>Run</th><th>mode/kind</th><th>refresh controls</th><th>rows before → after</th><th>final URL</th><th>new rows</th><th>old rows</th></tr>${rows}</table>
<pre>${esc(JSON.stringify({ overflow: transcript.overflow, runs: transcript.runs }, null, 2))}</pre></section>
<section><h2>Coverage</h2><p>Required captures: ${required.length}; present: ${required.length - missing.length}; missing: ${missing.length === 0 ? "none" : esc(missing.join(", "))}. <strong>UNCOVERED=${missing.length}</strong></p>
<table><tr><th>Capture</th><th>Bytes</th></tr>${required.map((name) => `<tr><td>${esc(name)}</td><td>${png(name)?.bytes ?? "missing"}</td></tr>`).join("")}</table></section>
<section><h2>Commands</h2><pre>${esc(logs.map((row) => `[${row.status === 0 ? "ok" : "FAIL"}] ${row.command}\n  cwd ${row.cwd}\n  ${row.seconds}s`).join("\n\n"))}</pre></section>
</main></body></html>`;
writeFileSync(join(evidence, "report.html"), html);
writeFileSync(join(evidence, "index.html"), html);
console.log(`evidence: ${join(evidence, "report.html")}`);
if (status !== "PASS") process.exitCode = 1;
