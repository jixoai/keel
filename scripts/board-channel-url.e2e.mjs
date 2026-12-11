#!/usr/bin/env node
// Real-browser regression for the board channel address (issue #187 review
// P1-B).
//
// The in-memory store test cannot see NSH's history controller: a channel
// switch made from an open Select/sheet used to push a browser entry behind
// NSH's back, and closing the overlay answered with `history.go(-1)`, which
// popped that entry and reverted the URL. This script runs the packaged web
// build on a real `keel serve` and drives Chromium:
//   1. header switcher: switch work -> work/production, record every
//      pushState/replaceState/history.go/popstate, assert the final address
//      after the popup closed, then reload and assert the address and alias;
//   2. management sheet: same switch from an open sheet, same assertions;
//   3. archived channels: absent from every new-choice selector (header, queue
//      filter, new task, automation), still readable when addressed by path.
//
// Builds first by default. Overrides (portable across machines):
//   KEEL_BOARD_URL_WORK      work directory (default /tmp/keel-187-url)
//   KEEL_BOARD_URL_PORT      port (default 13683, inside 13600-13799)
//   PLAYWRIGHT_MODULE        playwright/index.mjs path
//   PLAYWRIGHT_CHROMIUM      Chromium executable path
// Without overrides it imports `playwright` if installed, then scans the
// common npx cache and the Playwright browser cache under the home directory.
//
// Usage: node scripts/board-channel-url.e2e.mjs [--no-build]
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import assert from "node:assert/strict";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const noBuild = process.argv.includes("--no-build");
const work = process.env.KEEL_BOARD_URL_WORK ?? "/tmp/keel-187-url";
const port = Number(process.env.KEEL_BOARD_URL_PORT ?? 13683);
const base = `http://127.0.0.1:${port}`;
const project = join(work, "project");
const bin = join(work, "keel");
const stamp = new Date().toISOString().replace(/[-:]/g, "").replace(/\.\d+Z$/, "Z");
const evidence = join(root, "openspec/changes/keel-board-actions/evidence", `channel-url-${stamp}`);
mkdirSync(evidence, { recursive: true });
mkdirSync(project, { recursive: true });
mkdirSync(join(work, "home"), { recursive: true });
const logs = [];
function run(label, command, args, cwd) {
  const started = Date.now();
  const result = spawnSync(command, args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], maxBuffer: 64 * 1024 * 1024, env });
  const output = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
  const status = typeof result.status === "number" ? result.status : 1;
  writeFileSync(join(evidence, `${label}.log`), output);
  logs.push({ label, command: [command, ...args].join(" "), status, seconds: ((Date.now() - started) / 1000).toFixed(1) });
  if (status !== 0) throw new Error(`${label} failed (${status}); see ${join(evidence, `${label}.log`)}`);
}

// nsh's web runtime compiles wasm; cc-rs looks for `llvm-ar` on PATH.
const tools = join(work, "tools");
mkdirSync(tools, { recursive: true });
const rustAr = execFileSync("bash", ["-lc", "ls ~/.rustup/toolchains/*/lib/rustlib/*/bin/llvm-ar 2>/dev/null | head -1"], { encoding: "utf8" }).trim();
if (rustAr) execFileSync("ln", ["-sf", rustAr, join(tools, "llvm-ar")]);
const env = { ...process.env, PATH: `${tools}:${process.env.PATH ?? ""}` };

if (!noBuild) {
  run("build-keel", "go", ["build", "-o", bin, "./cmd/keel"], root);
  rmSync(join(work, "after"), { recursive: true, force: true });
  run("build-web", "nsh", ["package", "--target", "web", "-o", join(work, "after")], join(root, "web"));
}
if (!existsSync(bin)) throw new Error(`missing ${bin}; run without --no-build`);

async function loadPlaywright() {
  if (process.env.PLAYWRIGHT_MODULE) return import(pathToFileURL(process.env.PLAYWRIGHT_MODULE).href);
  try {
    return await import("playwright");
  } catch {}
  const caches = [join(homedir(), ".npm/_npx")];
  for (const cache of caches) {
    if (!existsSync(cache)) continue;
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
    const builds = readdirSync(cache).filter((name) => name.startsWith("chromium-")).sort().reverse();
    for (const build of builds) {
      for (const pattern of ["chrome-mac-arm64", "chrome-mac-x64", "chrome-linux", "chrome-win"]) {
        const candidate = join(cache, build, pattern, "Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing");
        if (existsSync(candidate)) return candidate;
        const linux = join(cache, build, pattern, "chrome");
        if (existsSync(linux)) return linux;
      }
    }
  }
  throw new Error("Chromium not found; set PLAYWRIGHT_CHROMIUM");
}

writeFileSync(
  join(project, "keel.toml"),
  `version = 1

[project]
name = "board-channel-url-e2e"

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
mkdirSync(join(project, "data"), { recursive: true });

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

const serverLog = join(evidence, "server.log");
const serverOut = await import("node:fs").then((fs) => fs.openSync(serverLog, "w"));
const server = spawn(bin, ["serve", "--project", project, "--web-dir", join(work, "after/Keel")], {
  cwd: work,
  env: { ...env, KEEL_HOME: join(work, "home") },
  stdio: ["ignore", serverOut, serverOut],
});
async function stopServer() {
  if (server.exitCode !== null) return;
  const pid = server.pid;
  server.kill("SIGTERM");
  const deadline = Date.now() + 10_000;
  while (Date.now() < deadline && server.exitCode === null) await new Promise((r) => setTimeout(r, 100));
  if (server.exitCode === null) server.kill("SIGKILL");
  const lsof = spawnSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" });
  writeFileSync(join(evidence, "recycle.txt"), `pid ${pid}\n${lsof.stdout ?? ""}${lsof.stderr ?? ""}`);
}
const deadline = Date.now() + 30_000;
for (;;) {
  try {
    const response = await fetch(`${base}/v1/health`);
    if (response.ok) break;
  } catch {}
  if (server.exitCode !== null) throw new Error(`server exited ${server.exitCode}; see ${serverLog}`);
  if (Date.now() > deadline) throw new Error(`server not ready; see ${serverLog}`);
  await new Promise((r) => setTimeout(r, 150));
}

let browser;
const transcript = { base, generatedAt: new Date().toISOString(), runs: {}, archived: {} };
try {
  for (const path of ["frontdesk", "work", "work/production", "ops"]) {
    await request("POST", "/v1/board/channels", { path });
  }
  await request("POST", "/v1/board/tasks", { channel: "work", text: "工作台待办", labels: {}, for: null });
  await request("POST", "/v1/board/tasks", { channel: "work/production", text: "制作排期：周三拍摄", labels: {}, for: null });
  await request("POST", "/v1/board/tasks", { channel: "ops", text: "运营归档旧单", labels: {}, for: null });
  await request("POST", "/v1/board/channels/manage", { path: "work/production", displayName: "制作部" });
  await request("POST", "/v1/board/channels/manage", { path: "ops", displayName: "运营归档", archived: true });

  const playwright = await loadPlaywright();
  browser = await playwright.chromium.launch({ executablePath: chromiumExecutable(), headless: true });
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  await page.addInitScript(() => {
    const probe = { pushes: [], replaces: [], gos: [], pops: [] };
    window.__historyProbe = probe;
    const push = history.pushState.bind(history);
    const replace = history.replaceState.bind(history);
    const go = history.go.bind(history);
    history.pushState = (state, title, url) => {
      probe.pushes.push(String(url));
      return push(state, title, url);
    };
    history.replaceState = (state, title, url) => {
      probe.replaces.push(String(url));
      return replace(state, title, url);
    };
    history.go = (delta) => {
      probe.gos.push(delta);
      return go(delta);
    };
    addEventListener("popstate", () => probe.pops.push(location.href));
  });
  const tid = (id) => `[data-testid="${id}"]`;
  const wait = (id, timeout = 30_000) => page.locator(tid(id)).first().waitFor({ state: "visible", timeout });
  const visibleText = (text) => page.getByText(text, { exact: true });
  async function clickText(text) {
    const option = visibleText(text).last();
    await option.waitFor({ state: "visible", timeout: 15_000 });
    await option.click();
  }
  async function snapshot() {
    return page.evaluate(() => ({
      href: location.href,
      search: location.search,
      channel: new URL(location.href).searchParams.get("channel"),
      probe: JSON.parse(JSON.stringify(window.__historyProbe ?? {})),
      body: document.body.innerText.slice(0, 4000),
    }));
  }
  async function openBoard(search) {
    await page.goto(`${base}/board${search}`, { waitUntil: "domcontentloaded" });
    await wait("board-page");
    await wait("board-channel-select");
  }
  async function assertChannel(channel, label, note) {
    const state = await snapshot();
    assert.equal(state.channel, channel, `${note}: address channel (${state.href})`);
    assert.ok(state.body.includes(label), `${note}: body shows ${label}`);
    return state;
  }

  // 1. Header switcher (Select popup closes after the choice).
  await openBoard("?channel=work");
  await page.locator(tid("board-channel-select")).click();
  await clickText("制作部");
  await page.waitForTimeout(800);
  const headerNow = await assertChannel("work/production", "制作部", "header after close");
  await page.waitForTimeout(1200);
  const headerSettled = await assertChannel("work/production", "制作部", "header settled");
  assert.deepEqual(headerSettled.probe.pops, [], "header: no popstate may move the address back");
  await page.reload({ waitUntil: "domcontentloaded" });
  await wait("board-page");
  await wait("board-channel-select");
  await page.getByText("制作部", { exact: true }).first().waitFor({ state: "visible", timeout: 30_000 });
  const headerReload = await assertChannel("work/production", "制作部", "header reload");
  await page.getByText("制作排期：周三拍摄", { exact: false }).first().waitFor({ state: "visible", timeout: 30_000 });
  transcript.runs.header = { afterClose: headerNow, settled: headerSettled, reload: headerReload };

  // 2. Management sheet switch (sheet closes after the switch).
  await openBoard("?channel=frontdesk");
  await page.locator(tid("board-channel-manage")).click();
  await wait("board-channel-manage-row-work/production");
  await page.locator(tid("board-channel-switch-work/production")).click();
  const sheetImmediate = await snapshot();
  await page.waitForTimeout(800);
  await page.locator(tid("board-channel-manage-row-work/production")).waitFor({ state: "hidden", timeout: 15_000 });
  const sheetHidden = await snapshot();
  transcript.runs.sheet = { immediate: sheetImmediate, hidden: sheetHidden };
  writeFileSync(join(evidence, "transcript.json"), JSON.stringify(transcript, null, 2));
  await page.screenshot({ path: join(evidence, "sheet-after-switch.png"), fullPage: true });
  const sheetNow = await assertChannel("work/production", "制作部", "sheet after close");
  await page.waitForTimeout(1200);
  const sheetSettled = await assertChannel("work/production", "制作部", "sheet settled");
  // The sheet's own close lands a popstate on the opener (frontdesk) before
  // the queued switch pushes the new address. The regression was that the
  // new address was the entry that popstate removed; the final address and
  // the reload below are the proof that it no longer is.
  assert.ok(sheetSettled.probe.pushes.some((url) => url.includes("channel=work%2Fproduction")), "sheet: final address was pushed");
  await page.reload({ waitUntil: "domcontentloaded" });
  await wait("board-page");
  await wait("board-channel-select");
  const sheetReload = await assertChannel("work/production", "制作部", "sheet reload");
  transcript.runs.sheet = { afterClose: sheetNow, settled: sheetSettled, reload: sheetReload };

  // 3. Archived channels are never a new choice, but stay readable by path.
  const optionTexts = async (testID) => {
    await page.locator(tid(testID)).click();
    await page.waitForTimeout(250);
    const text = await page.evaluate(() => document.body.innerText);
    await page.keyboard.press("Escape");
    await page.waitForTimeout(250);
    return text;
  };
  await openBoard("?channel=work");
  const headerOptions = await optionTexts("board-channel-select");
  assert.ok(!headerOptions.includes("运营归档"), "archived channel in header switcher");
  const filterOptions = await optionTexts("board-filter-channel");
  assert.ok(!filterOptions.includes("运营归档"), "archived channel in queue filter");
  await page.locator(tid("board-new-task")).click();
  await wait("board-new-task-channel");
  const newTaskOptions = await optionTexts("board-new-task-channel");
  assert.ok(!newTaskOptions.includes("运营归档"), "archived channel in new-task select");
  await page.keyboard.press("Escape");
  await page.goto(`${base}/board/automation`, { waitUntil: "domcontentloaded" });
  await wait("board-schedule-create-open");
  await page.locator(tid("board-schedule-create-open")).click();
  await wait("board-schedule-create-channel");
  const scheduleOptions = await optionTexts("board-schedule-create-channel");
  assert.ok(!scheduleOptions.includes("运营归档"), "archived channel in schedule select");
  await page.keyboard.press("Escape");

  await openBoard("?channel=ops");
  const archivedFilter = await optionTexts("board-filter-channel");
  assert.ok(archivedFilter.includes("运营归档"), "active archived channel must stay readable in the filter");
  const archivedState = await snapshot();
  assert.equal(archivedState.channel, "ops", "archived path address");
  assert.ok(archivedState.body.includes("运营归档旧单"), "archived channel content readable by path");
  transcript.archived = {
    headerOffersArchived: headerOptions.includes("运营归档"),
    filterOffersArchived: filterOptions.includes("运营归档"),
    newTaskOffersArchived: newTaskOptions.includes("运营归档"),
    scheduleOffersArchived: scheduleOptions.includes("运营归档"),
    activeArchivedReadable: archivedFilter.includes("运营归档") && archivedState.body.includes("运营归档旧单"),
    activeArchivedHref: archivedState.href,
  };

  // 4. Stale archived channel from the queue empty state (residual P2):
  // active channel ops is archived, the queue has no completed task, and the
  // empty state's 新建任务 used to open the sheet with the stale ops value
  // hidden behind the placeholder. The submit must stay disabled instead of
  // creating a task in the archived channel.
  await page.goto(`${base}/board?channel=ops&state=completed`, { waitUntil: "domcontentloaded" });
  await wait("board-page");
  await page.locator(tid("board-queue-empty-filtered")).waitFor({ state: "visible", timeout: 30_000 });
  await page.locator(tid("board-queue-empty-new-task")).click();
  await wait("board-new-task-text");
  await page.locator(tid("board-new-task-text")).click();
  await page.keyboard.type("不应创建到归档频道");
  const beforeSubmit = await snapshot();
  // NSH renders a disabled Button with aria-disabled; Playwright refuses to
  // click it, which is the gate we want (no submission path at all).
  const submitDisabled = (await page.locator(tid("board-new-task-submit")).getAttribute("aria-disabled")) === "true";
  assert.ok(submitDisabled, "archived stale channel: 创建任务 must be disabled");
  await page.waitForTimeout(300);
  const sheetStillOpen = await page.locator(tid("board-new-task-text")).isVisible();
  const taskPageOpen = await page.locator(tid("board-task-page")).isVisible();
  const rowCountAfter = await page.locator('[data-testid^="board-row-"]').count();
  const afterSubmit = await snapshot();
  assert.ok(sheetStillOpen, "archived stale channel: the sheet must stay open (submit disabled)");
  assert.ok(!taskPageOpen, "archived stale channel: no task page may open");
  assert.equal(rowCountAfter, 0, "archived stale channel: no task row created");
  transcript.residual = {
    emptyState: "board-queue-empty-filtered",
    channelPlaceholderShown: beforeSubmit.body.includes("选择频道"),
    submitDisabled,
    sheetStillOpen,
    taskPageOpen,
    rowCountAfter,
    href: afterSubmit.href,
    draftStillInSheet: afterSubmit.body.includes("不应创建到归档频道"),
  };
  await page.close();

  transcript.ok = true;
  writeFileSync(join(evidence, "transcript.json"), JSON.stringify(transcript, null, 2));
  writeFileSync(
    join(evidence, "report.html"),
    `<!doctype html><meta charset="utf-8"><title>Board channel URL evidence</title>
<style>body{font:14px/1.5 -apple-system,BlinkMacSystemFont,sans-serif;margin:24px;max-width:1100px}pre{background:#f5f5f4;padding:12px;overflow:auto;border-radius:8px}td,th{border:1px solid #ddd;padding:6px 10px;text-align:left}table{border-collapse:collapse}</style>
<h1>Board channel URL — real browser evidence</h1>
<p>Real <code>keel serve</code> + packaged web build + Chromium. <code>pushes</code>/<code>gos</code> are instrumented <code>history</code> calls; <code>pops</code> are popstate landings after the overlay closed.</p>
<table><tr><th>Run</th><th>Final channel</th><th>Href</th><th>pushes</th><th>gos</th><th>pops</th></tr>
${["header", "sheet"]
  .map((name) => {
    const run = transcript.runs[name].settled;
    return `<tr><td>${name}</td><td>${run.channel}</td><td><code>${run.href}</code></td><td><code>${JSON.stringify(run.probe.pushes)}</code></td><td><code>${JSON.stringify(run.probe.gos)}</code></td><td><code>${JSON.stringify(run.probe.pops)}</code></td></tr>`;
  })
  .join("\n")}
</table>
<h2>After reload</h2><pre>${JSON.stringify({ header: transcript.runs.header.reload.href, sheet: transcript.runs.sheet.reload.href }, null, 2)}</pre>
<h2>Archived channels</h2><pre>${JSON.stringify(transcript.archived, null, 2)}</pre>
<h2>Stale archived channel from the empty state</h2><pre>${JSON.stringify(transcript.residual, null, 2)}</pre>
<h2>Full transcript</h2><pre>${JSON.stringify(transcript, null, 2)}</pre>
`,
  );
  console.log(`PASS ${evidence}/report.html`);
  console.log(JSON.stringify({ header: transcript.runs.header.settled.href, sheet: transcript.runs.sheet.settled.href, reload: transcript.runs.header.reload.href, archived: transcript.archived }, null, 2));
} catch (error) {
  transcript.ok = false;
  transcript.error = String(error?.stack ?? error);
  writeFileSync(join(evidence, "transcript.json"), JSON.stringify(transcript, null, 2));
  console.error(error);
  process.exitCode = 1;
} finally {
  await browser?.close();
  await stopServer();
}
