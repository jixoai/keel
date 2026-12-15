#!/usr/bin/env node
// Project × Board embedding evidence — script-generated, never hand-written.
//
// Serves the current web build through `nsh run --target web` from the
// repository's fixture transport (`?fixture=1`), drives Chromium over CDP and
// captures the two new surfaces at 1280×900 and 390×844 in dark and light:
//
//   project  the expanded Project's Board work section (success)
//   board    the Board queue with the Project filter active and the chip/back
//
// Every shot is paired with geometry (viewport, body scrollWidth, element
// rectangles) and the assertions that the surface is the real one: the sample
// Project's task is visible, another actor's task is not, the Project select
// and chip exist, and no surface overflows horizontally. Writes index.html,
// checks.json and command logs under the change's evidence directory.
//
// Usage: node scripts/project-board-evidence.mjs [--keep]
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const keep = process.argv.includes("--keep");
const stamp = new Date().toISOString().replace(/[-:]/g, "").replace(/\.\d+Z$/, "Z");
const out = join(root, "openspec/changes/keel-project-board-embedding/evidence", `ui-${stamp}`);
const shots = join(out, "shots");
const work = join(tmpdir(), `keel-project-board-evidence-${stamp}`);
const port = 13687;
const base = `http://127.0.0.1:${port}`;
const project = "685a2d53-1111-4111-8111-685a2d53685a";
mkdirSync(shots, { recursive: true });
mkdirSync(work, { recursive: true });

const chromePath = process.env.PROJECT_BOARD_CHROME
  ?? join(process.env.HOME ?? "", "Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing");
if (!existsSync(chromePath)) throw new Error(`Chromium not found at ${chromePath}; set PROJECT_BOARD_CHROME`);

const logPath = join(out, "servers.txt");
const log = [];
const record = (line) => {
  log.push(line);
  writeFileSync(logPath, `${log.join("\n")}\n`);
};

const server = spawn("nsh", ["run", "--target", "web", "--port", String(port)], {
  cwd: join(root, "web"),
  env: { ...process.env, NO_COLOR: "1" },
  stdio: ["ignore", "pipe", "pipe"],
});
server.stdout.on("data", (chunk) => record(`[server] ${String(chunk)}`));
server.stderr.on("data", (chunk) => record(`[server] ${String(chunk)}`));

const profile = mkdtempSync(join(tmpdir(), "keel-project-board-cdp-"));
let chrome;
let ws;
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const results = { base, port, project, head: "", branch: "", shots: [], checks: [] };
const fail = (message) => {
  record(`[fail] ${message}`);
  console.error(message);
  process.exitCode = 1;
  throw new Error(message);
};
const check = (name, ok, actual) => {
  results.checks.push({ name, ok: !!ok, actual });
  record(`${ok ? "PASS" : "FAIL"} ${name} ${JSON.stringify(actual)}`);
  if (!ok) fail(`assertion failed: ${name} ${JSON.stringify(actual)}`);
};

async function waitForServer() {
  for (let index = 0; index < 240; index += 1) {
    try {
      const response = await fetch(`${base}/?fixture=1`, { signal: AbortSignal.timeout(2000) });
      if (response.ok) {
        record(`[server] ready after ${index + 1} polls`);
        return;
      }
    } catch {
      // still compiling
    }
    await pause(1000);
  }
  fail("nsh run did not answer within 240s");
}

let connect;
async function startChrome() {
  chrome = spawn(chromePath, [
    "--headless=new",
    "--disable-gpu",
    "--hide-scrollbars",
    "--no-first-run",
    "--no-default-browser-check",
    "--no-sandbox",
    "--remote-debugging-port=9367",
    `--user-data-dir=${profile}`,
    "about:blank",
  ], { stdio: "ignore" });
  let target;
  for (let index = 0; index < 100; index += 1) {
    try {
      target = (await (await fetch("http://127.0.0.1:9367/json/list")).json()).find((entry) => entry.type === "page");
    } catch {
      // not up yet
    }
    if (target) break;
    await pause(100);
  }
  if (!target) fail("Chromium did not start");
  ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.addEventListener("open", resolve, { once: true });
    ws.addEventListener("error", reject, { once: true });
  });
  let id = 0;
  const pending = new Map();
  ws.addEventListener("message", (event) => {
    const message = JSON.parse(event.data);
    const waiter = pending.get(message.id);
    if (!waiter) return;
    pending.delete(message.id);
    clearTimeout(waiter.timer);
    message.error ? waiter.reject(new Error(JSON.stringify(message.error))) : waiter.resolve(message.result);
  });
  connect = (method, params = {}) => new Promise((resolve, reject) => {
    const seq = ++id;
    const timer = setTimeout(() => {
      pending.delete(seq);
      reject(new Error(`CDP timeout: ${method}`));
    }, 20000);
    pending.set(seq, { resolve, reject, timer });
    ws.send(JSON.stringify({ id: seq, method, params }));
  });
}

const selector = (id) => `[data-testid=${JSON.stringify(id)}]`;
const exists = (id) => `!!document.querySelector(${JSON.stringify(selector(id))})`;

async function main() {
  results.head = spawnSyncGit(["rev-parse", "HEAD"]);
  results.branch = spawnSyncGit(["rev-parse", "--abbrev-ref", "HEAD"]);
  writeFileSync(join(out, "head.txt"), `head ${results.head}\nbranch ${results.branch}\nbase ${base}\nproject ${project}\n`);
  await waitForServer();
  await startChrome();
  const send = connect;
  await send("Page.enable");
  await send("Runtime.enable");
  await send("Emulation.setLocaleOverride", { locale: "zh-CN" });
  // The app's own preference is the one `t` follows (NSH Storage under
  // `nsh:<app id>:` on the web; `keel:locale` alone is not its key). Set both
  // spellings before the first document so the capture is the shipped zh-CN
  // copy.
  await send("Page.addScriptToEvaluateOnNewDocument", {
    source: "try { localStorage.setItem('nsh:com.fde2e.keel:keel:locale', 'zh-CN'); localStorage.setItem('keel:locale', 'zh-CN'); } catch (error) {}",
  });

  const evaluate = async (expression) => {
    const value = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (value.exceptionDetails) fail(`evaluate failed: ${JSON.stringify(value.exceptionDetails)}`);
    return value.result.value;
  };
  const wait = async (expression, timeout = 20000) => {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      const value = await evaluate(expression);
      if (value) return value;
      await pause(100);
    }
    fail(`timed out: ${expression}`);
  };
  const click = async (selectorOrCss) => {
    const css = selectorOrCss.startsWith("[") || selectorOrCss.startsWith("#")
      ? selectorOrCss
      : selector(selectorOrCss);
    const point = await evaluate(`(() => { const element = document.querySelector(${JSON.stringify(css)}); if (!element) return null; element.scrollIntoView({block:'center',inline:'nearest'}); const rect = element.getBoundingClientRect(); return {x: rect.x + rect.width / 2, y: rect.y + rect.height / 2}; })()`);
    if (!point) fail(`missing control: ${css}`);
    await send("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  };
  const captureViewport = async (name) => {
    const facts = await evaluate(`(() => ({ width: innerWidth, height: innerHeight, bodyWidth: document.documentElement.scrollWidth, bodyHeight: document.documentElement.scrollHeight, text: document.body.innerText }))()`);
    check(`${name}: no horizontal overflow`, facts.bodyWidth <= facts.width + 1, { width: facts.width, bodyWidth: facts.bodyWidth });
    const { data } = await send("Page.captureScreenshot", { format: "png", fromSurface: true });
    const file = `shots/${name}.png`;
    writeFileSync(join(out, file), Buffer.from(data, "base64"));
    results.shots.push({ file, name, viewport: `${facts.width}x${facts.height}`, bodyWidth: facts.bodyWidth, textLength: facts.text.length });
    return facts;
  };
  const captureElement = async (name, testID) => {
    const box = await evaluate(`(() => { const element = document.querySelector(${JSON.stringify(selector(testID))}); if (!element) return null; element.scrollIntoView({block:'center',inline:'nearest'}); const rect = element.getBoundingClientRect(); return { x: rect.x + scrollX, y: rect.y + scrollY, width: rect.width, height: rect.height, viewport: innerWidth }; })()`);
    if (!box) fail(`missing element for capture: ${testID}`);
    check(`${name}: element inside the viewport width`, box.width <= box.viewport + 1, { elementWidth: box.width, viewport: box.viewport });
    const { data } = await send("Page.captureScreenshot", {
      format: "png",
      fromSurface: true,
      captureBeyondViewport: true,
      clip: { x: box.x, y: box.y, width: box.width, height: box.height, scale: 1 },
    });
    const file = `shots/${name}.png`;
    writeFileSync(join(out, file), Buffer.from(data, "base64"));
    results.shots.push({ file, name, viewport: `${Math.round(box.width)}x${Math.round(box.height)}`, element: testID });
    return box;
  };
  const ready = async (width, height, theme) => {
    await send("Emulation.setDeviceMetricsOverride", {
      width,
      height,
      deviceScaleFactor: 1,
      mobile: width < 768,
      screenWidth: width,
      screenHeight: height,
    });
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
    await send("Page.navigate", { url: `${base}/?fixture=1` });
    await wait("document.readyState === 'complete'");
    await wait(exists("work-mode-tabs"), 30000);
    const next = await evaluate("document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') ?? ''");
    // aria-label names the NEXT action: a label containing 深色 means light.
    const currentLight = next.includes("深色");
    if (currentLight !== (theme === "light")) {
      await click("system-bar-theme");
      await wait(`(document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') ?? '').includes(${JSON.stringify(theme === "light" ? "深色" : "浅色")})`);
    }
    await evaluate("document.fonts.ready.then(() => true)");
  };
  const openProject = async () => {
    await click("work-mode-projects");
    await wait(exists(`work-project-toggle-${project}`), 30000);
    await click(`work-project-toggle-${project}`);
    await wait(exists(`project-board-work-${project}`), 30000);
    await wait(exists(`project-board-task-${project}-824`), 30000);
  };

  const viewports = [[1280, 900], [390, 844]];
  const themes = ["dark", "light"];
  for (const [width, height] of viewports) {
    for (const theme of themes) {
      const prefix = `${width}x${height}-${theme}`;
      await ready(width, height, theme);
      // Cold `/board`: the Project select must be offered without visiting
      // Work first (review P1). On the phone the filter lives in its sheet.
      await click(width <= 767 ? "books-tab-board" : "books-chapter-board");
      await wait(exists("board-page"), 30000);
      if (width < 768) await click("board-filter-open");
      await wait(exists("board-filter-project"), 30000);
      if (width < 768) {
        await evaluate(`document.querySelector(${JSON.stringify(selector("board-filter-project"))})?.scrollIntoView({ block: "center" })`);
        await pause(200);
      }
      const coldFacts = await captureViewport(`${prefix}-board-cold`);
      check(`${prefix}: cold board offers the project select`, await evaluate(exists("board-filter-project")), {});
      check(`${prefix}: cold board names all projects`, coldFacts.text.includes("全部项目"), {});
      await ready(width, height, theme);
      await openProject();
      const projectFacts = await captureViewport(`${prefix}-project-page`);
      await captureElement(`${prefix}-project`, `project-board-work-${project}`);
      check(`${prefix}: project section shows the member Bot's task`, projectFacts.text.includes("#824"), { snippet: projectFacts.text.slice(0, 400) });
      check(`${prefix}: project section does not show another actor's task`, !projectFacts.text.includes("#812"), {});
      check(`${prefix}: project section names the channel`, projectFacts.text.includes("work/production"), {});
      check(`${prefix}: project section states the attribution`, projectFacts.text.includes("项目成员 Bot"), {});

      await click(`project-board-open-${project}`);
      await wait(exists("board-page"), 30000);
      await wait(exists("board-row-824"), 30000);
      if (width >= 768) await wait(exists("board-filter-project"), 30000);
      await wait(exists("board-filter-chip-project"), 30000);
      const boardFacts = await captureViewport(`${prefix}-board`);
      check(`${prefix}: board keeps the project's task`, boardFacts.text.includes("#824"), {});
      check(`${prefix}: board hides the other actor's task`, !boardFacts.text.includes("#812"), {});
      check(`${prefix}: board shows the project chip`, boardFacts.text.includes("项目：发布准备"), {});
      if (width >= 768) {
        check(`${prefix}: board offers the project select`, await evaluate(exists("board-filter-project")), {});
      } else {
        check(`${prefix}: phone keeps the project in the filter sheet entry`, boardFacts.text.includes("1 个筛选"), {});
      }
      check(`${prefix}: back-to-project control exists`, await evaluate(exists("board-project-back")), {});
    }
  }
}

function spawnSyncGit(args) {
  const result = spawnSync("git", args, { cwd: root, encoding: "utf8" });
  return (result.stdout ?? "").trim();
}

const html = () => {
  const rows = results.shots.map((shot) => `
    <figure>
      <img src="${shot.file}" alt="${shot.name}" />
      <figcaption><strong>${shot.name}</strong><br/>${shot.viewport} · ${shot.file}</figcaption>
    </figure>`).join("");
  const checks = results.checks.map((entry) => `
    <tr><td>${entry.ok ? "PASS" : "FAIL"}</td><td><code>${entry.name}</code></td><td><code>${JSON.stringify(entry.actual)}</code></td></tr>`).join("");
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8" />
<title>Project × Board embedding evidence</title>
<style>
body{font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:32px;color:#1b1b1f;background:#f6f6f8}
h1{font-size:22px} .meta,.checks{background:#fff;border:1px solid #ddd;border-radius:10px;padding:16px;margin:16px 0}
figure{display:inline-block;vertical-align:top;width:46%;margin:1%;background:#fff;border:1px solid #ddd;border-radius:10px;padding:10px}
figure img{width:100%;height:auto;border-radius:6px;border:1px solid #eee}
figcaption{font-size:12px;color:#555;margin-top:8px;word-break:break-all}
table{border-collapse:collapse;width:100%} td,th{border-bottom:1px solid #eee;padding:6px;text-align:left;vertical-align:top;font-size:12px}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11px;word-break:break-all}
</style></head><body>
<h1>Project × Board embedding · evidence</h1>
<div class="meta">
  <p><strong>head</strong> <code>${results.head}</code> · <strong>branch</strong> <code>${results.branch}</code></p>
  <p><strong>launch</strong> <code>${results.base}/?fixture=1</code> · <strong>project</strong> <code>${results.project}</code></p>
  <p><strong>captured</strong> ${results.shots.length} shots · <strong>checks</strong> ${results.checks.filter((entry) => entry.ok).length}/${results.checks.length} pass</p>
</div>
${rows}
<h2>Assertions</h2><div class="checks"><table><thead><tr><th>result</th><th>check</th><th>actual</th></tr></thead><tbody>${checks}</tbody></table></div>
<p><a href="servers.txt">server log</a> · <a href="checks.json">checks.json</a></p>
</body></html>`;
};

try {
  await main();
  writeFileSync(join(out, "checks.json"), `${JSON.stringify(results, null, 2)}\n`);
  writeFileSync(join(out, "index.html"), html());
  console.log(`evidence: ${join(out, "index.html")}`);
} catch (error) {
  writeFileSync(join(out, "checks.json"), `${JSON.stringify(results, null, 2)}\n`);
  writeFileSync(join(out, "index.html"), html());
  console.error(error);
  process.exitCode = 1;
} finally {
  try { ws?.close(); } catch { /* already closed */ }
  if (chrome && !chrome.killed) chrome.kill("SIGTERM");
  if (server && !server.killed) server.kill("SIGTERM");
  // The dev server can leave a wasm/node child; the port is the invariant.
  const end = Date.now() + 5000;
  while (Date.now() < end) {
    try {
      await fetch(`http://127.0.0.1:${port}/`, { signal: AbortSignal.timeout(300) });
      await pause(200);
    } catch {
      break;
    }
  }
  record(`[done] head ${results.head} shots ${results.shots.length} checks ${results.checks.length}`);
}
