#!/usr/bin/env node
// Visual evidence for change keel-composer-model-context-access (issue #745).
//
// Serves the REAL packaged Keel web build (`nsh package --target web`, the
// product `App.tsx` entry) with a static server and drives it with Playwright +
// Chromium in `?fixture=1` mode. Every rectangle below is read from the live
// DOM (`getBoundingClientRect`) of the packaged app; a screenshot cannot hide a
// clipped or missing control.
//
// Captures, per scene:
//   · 1280×900 dark/light — a settled session (发布准备周报) with the composer
//     dock carrying the model control, the context capacity readout and the
//     access mode control; the header carries no model chip;
//   · 390×844 dark — the phone composer with the same three controls;
//   · 1280×900 dark — the model picker dialog opened FROM the composer;
//   · 1280×900 dark — the access mode menu open (完全访问 / 自动 / 询问) and
//     after choosing 完全访问 (the readback shows 完全访问);
//   · 768×900 dark busy — the running session (会议纪要整理) with the controls
//     row and the single-row footer intact.
//
// Assertions (each becomes a line in summary.json; any failure exits non-zero):
//   · the header actions render no `session-model-chip`; `composer-model-chip`
//     is visible inside `composer-surface`;
//   · `composer-context`, `composer-model-chip`, `composer-access-mode` all
//     sit inside `composer-surface` and are not clipped;
//   · at 1280/390 the context readout shows the demo run's context.tokens
//     (2,184 -> 2.2k / 128k) with a meter and remaining;
//   · the picker opens from the composer and shows 本会话当前 / 租户默认;
//   · the access menu lists the three Owner options and choosing 完全访问
//     persists to the control (server readback in the fixture), 询问 before;
//   · the console has no errors and the page has no horizontal overflow.
//
// Usage:
//   node openspec/changes/keel-composer-model-context-access/evidence/capture.mjs \
//     --package /tmp/keel-745-build/Keel
//
// Port 13697 (13600~13799); the server is in-process and closed in finally; the
// browser is closed in finally. Writes shots/, summary.json and report.html.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createReadStream, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createServer as createNetServer } from "node:net";
import { dirname, extname, join, normalize, relative, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const PACKAGE = arg("package", "/tmp/keel-745-build/Keel");
const PORT = Number(arg("port", "13697"));
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "/private/tmp/hive-audit-tools/node_modules/playwright-core/index.mjs";
const SHOTS = join(HERE, "shots");

if (!existsSync(join(PACKAGE, "index.html"))) {
  console.error(`no packaged build at ${PACKAGE}`);
  process.exit(2);
}
if (!existsSync(CHROME)) {
  console.error(`no Chrome at ${CHROME}`);
  process.exit(2);
}
rmSync(SHOTS, { recursive: true, force: true });
mkdirSync(SHOTS, { recursive: true });

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
const sha256File = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");
const esc = (value) =>
  String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");

const mime = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
  ".bin": "application/octet-stream",
};
const portIsFree = (port) =>
  new Promise((done) => {
    const probe = createNetServer();
    probe.once("error", () => done(false));
    probe.once("listening", () => probe.close(() => done(true)));
    probe.listen(port, "127.0.0.1");
  });
function startServer(root, port) {
  const state = { pid: process.pid, port, owned: false, stopped: false, portFreeAfter: null, log: [] };
  const server = createServer((request, response) => {
    try {
      const url = new URL(request.url ?? "/", `http://127.0.0.1:${port}`);
      const requested = normalize(decodeURIComponent(url.pathname));
      const relativePath = requested === "/" ? "index.html" : requested.replace(/^\/+/, "");
      const file = join(root, relativePath);
      if (!file.startsWith(root + sep) && file !== root) {
        response.writeHead(403);
        response.end("forbidden");
        return;
      }
      const target = statSync(file, { throwIfNoEntry: false });
      if (!target || !target.isFile()) {
        response.writeHead(404);
        response.end("not found");
        return;
      }
      response.writeHead(200, {
        "content-type": mime[extname(file)] ?? "application/octet-stream",
        "cache-control": "no-store",
      });
      createReadStream(file).pipe(response);
    } catch (error) {
      state.log.push(String(error));
      response.writeHead(500);
      response.end("error");
    }
  });
  return new Promise((done, fail) => {
    server.once("error", fail);
    server.listen(port, "127.0.0.1", () => {
      state.owned = true;
      done({ server, state });
    });
  });
}

// The packaged build must match the commit under test: the summary pins the
// commit hash, its dirty state, and the SHA-256 of every built JS/HTML asset so
// the evidence is bound to real code (not just a build timestamp).
const commitOf = () => {
  try {
    return execFileSync("git", ["-C", join(HERE, "../../../.."), "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
  } catch {
    return null;
  }
};
// Dirty means "the code under test differs from the pinned commit". The
// evidence directory itself is what this script rewrites, so it is excluded.
const dirtyOf = () => {
  try {
    const status = execFileSync(
      "git",
      ["-C", join(HERE, "../../../.."), "status", "--porcelain", "--", ".", ":(exclude)openspec/changes/keel-composer-model-context-access/evidence"],
      { encoding: "utf8" },
    ).trim();
    return status.length > 0;
  } catch {
    return null;
  }
};
const buildFiles = () =>
  readdirSync(PACKAGE)
    .filter((name) => /^(index\.html|app\..+\.js)$/.test(name))
    .sort()
    .map((name) => ({ name, sha256: sha256File(join(PACKAGE, name)) }));

const summary = {
  change: "keel-composer-model-context-access",
  issue: 745,
  code: { commit: commitOf(), dirty: dirtyOf(), capturedAt: new Date().toISOString() },
  package: {
    path: PACKAGE,
    builtAt: new Date().toISOString(),
    indexSha256: sha256File(join(PACKAGE, "index.html")),
    assets: buildFiles(),
  },
  // The fixture transport has no HTTP server: the access-mode control is driven
  // through the fixture's in-memory write/readback and the picker opens from
  // the packaged UI; the server contract itself is covered by Go tests.
  fixtureOnly: true,
  runs: [],
  checks: [],
  failures: [],
  console: [],
  network: [],
};
const failures = [];
const addCheck = (name, ok, detail, run = "") => {
  const check = { name, ok: !!ok, detail, run };
  summary.checks.push(check);
  if (!ok) failures.push(check);
  return check;
};

const boxOf = (page, testid) =>
  page.evaluate((id) => {
    const node = document.querySelector(`[data-testid="${id}"]`);
    if (!node) return null;
    const rect = node.getBoundingClientRect();
    const style = getComputedStyle(node);
    return {
      x: Math.round(rect.x),
      y: Math.round(rect.y),
      width: Math.round(rect.width),
      height: Math.round(rect.height),
      right: Math.round(rect.right),
      bottom: Math.round(rect.bottom),
      hidden: style.visibility === "hidden" || style.display === "none" || rect.width === 0 || rect.height === 0,
      text: node.textContent ?? "",
      label: node.getAttribute("aria-label") ?? "",
    };
  }, testid);
const inside = (box, outer, tolerance = 1) =>
  !!box && !!outer && box.x >= outer.x - tolerance && box.right <= outer.right + tolerance && box.y >= outer.y - tolerance && box.bottom <= outer.bottom + tolerance;

let serverHandle = null;
let browser = null;
try {
  if (!(await portIsFree(PORT))) {
    console.error(`port ${PORT} is already in use`);
    process.exit(2);
  }
  serverHandle = await startServer(PACKAGE, PORT);
  const base = `http://127.0.0.1:${PORT}`;
  const { chromium } = await import(pathToFileURL(PLAYWRIGHT).href);
  browser = await chromium.launch({ executablePath: CHROME, headless: true });

  const newPage = async (width, height, theme, locale = "zh-CN") => {
    const context = await browser.newContext({
      viewport: { width, height },
      deviceScaleFactor: 2,
      colorScheme: theme,
      locale: locale === "zh-CN" ? "zh-CN" : "en-US",
      localeSettings: undefined,
    });
    await context.addInitScript((value) => {
      try {
        localStorage.setItem("keel:appearance", value);
        localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", value);
        localStorage.setItem("keel:locale", "zh-CN");
      } catch {
        /* no storage */
      }
    }, theme);
    const page = await context.newPage();
    page.on("console", (message) => {
      if (message.type() === "error") summary.console.push({ text: message.text(), url: page.url() });
    });
    page.on("pageerror", (error) => summary.console.push({ text: String(error), url: page.url() }));
    page.on("requestfailed", (request) => summary.network.push({ url: request.url(), error: request.failure()?.errorText ?? "" }));
    return { context, page };
  };

  const openSession = async (page, title, settleMs = 600) => {
    // The workspace list groups by Bots first; open the Sessions tab so the
    // session row is on screen (the same list the user searches).
    const sessionsTab = page.getByTestId("work-mode-sessions").first();
    if (await sessionsTab.isVisible().catch(() => false)) {
      await sessionsTab.click();
      await page.waitForTimeout(400);
    }
    const row = page.getByLabel(`打开会话 ${title}`).first();
    await row.waitFor({ state: "visible", timeout: 20_000 });
    await row.click({ position: { x: 20, y: 16 } });
    await page.getByTestId("conversation-viewport").first().waitFor({ state: "visible", timeout: 20_000 });
    await page.waitForTimeout(settleMs);
  };
  const waitForSessionList = async (page) => {
    // `openSession` clicks the Sessions tab, which needs the fixture list in
    // the tree first; wait for the workspace mode tabs before any session row.
    await page.getByTestId("work-mode-sessions").first().waitFor({ state: "visible", timeout: 20_000 });
  };
  const shot = async (page, slug) => {
    const path = join(SHOTS, `${slug}.png`);
    await page.screenshot({ path, fullPage: false });
    return relative(HERE, path);
  };
  const overflow = (page) =>
    page.evaluate(() => ({
      pageWidth: document.documentElement.clientWidth,
      bodyScrollWidth: document.body.scrollWidth,
      toast: document.querySelector('[data-testid="app-toasts"]') !== null,
    }));

  const dockGeometry = async (page, runName) => {
    const composer = await boxOf(page, "composer-surface");
    const model = await boxOf(page, "composer-model-chip");
    const context = await boxOf(page, "composer-context");
    const value = await boxOf(page, "composer-context-value");
    const percent = await boxOf(page, "composer-context-percent");
    const meter = await boxOf(page, "composer-context-meter");
    const remaining = await boxOf(page, "composer-context-remaining");
    const access = await boxOf(page, "composer-access-mode");
    const headerChip = await boxOf(page, "session-model-chip");
    addCheck("composer-surface present", !!composer, composer, runName);
    addCheck("header carries no model chip", headerChip === null, headerChip, runName);
    for (const [name, box] of [
      ["composer-model-chip", model],
      ["composer-context", context],
      ["composer-access-mode", access],
    ]) {
      addCheck(`${name} present and unclipped`, !!box && !box.hidden && box.width > 0 && box.height > 0, box, runName);
      addCheck(`${name} sits inside composer-surface`, inside(box, composer, 1), { box, composer }, runName);
    }
    return { composer, model, context, value, percent, meter, remaining, access };
  };

  // ---- 1280 dark/light + 390 dark: settled session ----
  for (const [name, width, height, theme] of [
    ["1280-dark", 1280, 900, "dark"],
    ["1280-light", 1280, 900, "light"],
    ["390-dark", 390, 844, "dark"],
  ]) {
    const { context, page } = await newPage(width, height, theme);
    const runName = `${name}/settled`;
    const run = { name: runName, viewport: { width, height }, theme, shots: [] };
    try {
      await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
      await waitForSessionList(page);
      await openSession(page, "发布准备周报");
      await page.getByTestId("composer-context-meter").first().waitFor({ state: "visible", timeout: 20_000 });

      const geometry = await dockGeometry(page, runName);
      run.geometry = geometry;
      const valueText = geometry.value?.text ?? "";
      addCheck("context value shows used / window", valueText.includes("2.2k / 128k"), { valueText }, runName);
      addCheck("context percent shown", (geometry.percent?.text ?? "").includes("2%"), geometry.percent, runName);
      addCheck("context meter present", !!geometry.meter && geometry.meter.width > 0, geometry.meter, runName);
      addCheck(
        "context remaining shown",
        (geometry.remaining?.text ?? "").includes("剩余 126k"),
        geometry.remaining,
        runName,
      );
      addCheck(
        "access mode shows 询问",
        (geometry.access?.label ?? "").includes("询问") || (geometry.access?.text ?? "").includes("询问"),
        geometry.access,
        runName,
      );
      const ov = await overflow(page);
      addCheck("no horizontal overflow", ov.bodyScrollWidth <= ov.pageWidth + 1, ov, runName);
      const themeStored = await page.evaluate(() => localStorage.getItem("nsh:com.fde2e.keel:keel:appearance"));
      addCheck(`theme ${theme} stored`, themeStored === theme, { themeStored }, runName);
      run.shots.push(await shot(page, `composer-dock-${name}`));
      // Focused crop of the composer dock for the report.
      if (geometry.composer) {
        await page.screenshot({
          path: join(SHOTS, `composer-dock-${name}-closeup.png`),
          clip: {
            x: Math.max(0, geometry.composer.x - 8),
            y: Math.max(0, geometry.composer.y - 8),
            width: Math.min(width - Math.max(0, geometry.composer.x - 8), geometry.composer.width + 16),
            height: Math.min(height - Math.max(0, geometry.composer.y - 8), geometry.composer.height + 16),
          },
        });
        run.shots.push(relative(HERE, join(SHOTS, `composer-dock-${name}-closeup.png`)));
      }
    } finally {
      summary.runs.push(run);
      await context.close();
    }
  }

  // ---- 1280 dark: model picker opened from the composer ----
  {
    const { context, page } = await newPage(1280, 900, "dark");
    const runName = "1280-dark/picker";
    const run = { name: runName, viewport: { width: 1280, height: 900 }, theme: "dark", shots: [] };
    try {
      await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
      await waitForSessionList(page);
      await openSession(page, "发布准备周报");
      await page.getByTestId("composer-model-chip").first().click();
      await page.getByTestId("session-model-picker").first().waitFor({ state: "visible", timeout: 15_000 });
      await page.waitForTimeout(300);
      const pickerText = (await boxOf(page, "session-model-picker"))?.text ?? "";
      addCheck("picker opened from composer", true, { pickerText: pickerText.slice(0, 160) }, runName);
      addCheck("picker shows session comparison", pickerText.includes("本会话当前") && pickerText.includes("租户默认"), pickerText.slice(0, 200), runName);
      run.shots.push(await shot(page, "composer-model-picker-1280-dark"));
      await page.keyboard.press("Escape");
      await page.getByTestId("session-model-picker").first().waitFor({ state: "hidden", timeout: 10_000 });
      addCheck("picker closes on Escape", (await boxOf(page, "session-model-picker")) === null, null, runName);
    } finally {
      summary.runs.push(run);
      await context.close();
    }
  }

  // ---- 1280 dark: access mode menu + selection readback ----
  {
    const { context, page } = await newPage(1280, 900, "dark");
    const runName = "1280-dark/access-mode";
    const run = { name: runName, viewport: { width: 1280, height: 900 }, theme: "dark", shots: [] };
    try {
      await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
      await waitForSessionList(page);
      await openSession(page, "发布准备周报");
      await page.getByTestId("composer-access-mode").first().click();
      await page.getByTestId("composer-access-mode-full").first().waitFor({ state: "visible", timeout: 10_000 });
      await page.waitForTimeout(250);
      const options = {};
      for (const option of ["full", "auto", "ask"]) {
        const box = await boxOf(page, `composer-access-mode-${option}`);
        options[option] = box;
        addCheck(`access option ${option} visible`, !!box && !box.hidden, box, runName);
      }
      run.options = options;
      run.shots.push(await shot(page, "composer-access-menu-1280-dark"));
      await page.getByTestId("composer-access-mode-full").first().click();
      await page.waitForTimeout(500);
      const after = await boxOf(page, "composer-access-mode");
      addCheck(
        "choosing 完全访问 updates the control",
        (after?.label ?? "").includes("完全访问") || (after?.text ?? "").includes("完全访问"),
        after,
        runName,
      );
      addCheck("no error line after the accepted write", (await boxOf(page, "composer-access-mode-error")) === null, null, runName);
      run.shots.push(await shot(page, "composer-access-full-1280-dark"));
    } finally {
      summary.runs.push(run);
      await context.close();
    }
  }

  // ---- 768 dark busy: running session with controls row + single footer row ----
  {
    const { context, page } = await newPage(768, 900, "dark");
    const runName = "768-dark/busy";
    const run = { name: runName, viewport: { width: 768, height: 900 }, theme: "dark", shots: [] };
    try {
      await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
      await waitForSessionList(page);
      await openSession(page, "会议纪要整理");
      const footer = await boxOf(page, "composer-footer");
      addCheck("busy footer stays one row", !!footer && footer.height <= 40, footer, runName);
      const geometry = await dockGeometry(page, runName);
      run.geometry = geometry;
      run.shots.push(await shot(page, "composer-dock-768-busy-dark"));
    } finally {
      summary.runs.push(run);
      await context.close();
    }
  }

  addCheck("no console errors", summary.console.length === 0, summary.console.slice(0, 5));
  addCheck("no failed requests", summary.network.length === 0, summary.network.slice(0, 5));
} finally {
  if (browser) await browser.close().catch(() => {});
  if (serverHandle) {
    await new Promise((done) => serverHandle.server.close(() => done()));
    serverHandle.state.stopped = true;
    serverHandle.state.portFreeAfter = await portIsFree(PORT);
    summary.server = { pid: serverHandle.state.pid, port: PORT, stopped: serverHandle.state.stopped, portFreeAfter: serverHandle.state.portFreeAfter, log: serverHandle.state.log };
    if (!serverHandle.state.portFreeAfter) {
      addCheck("port free after shutdown", false, PORT);
    }
  }
}

summary.failures = failures;
summary.ok = failures.length === 0;
writeFileSync(join(HERE, "summary.json"), JSON.stringify(summary, null, 2) + "\n");

// Generated HTML report (never hand-written).
const rows = summary.checks
  .map((check) => `<tr class="${check.ok ? "ok" : "bad"}"><td>${check.ok ? "PASS" : "FAIL"}</td><td>${esc(check.name)}</td><td>${esc(check.run ?? "")}</td><td><code>${esc(JSON.stringify(check.detail ?? null).slice(0, 220))}</code></td></tr>`)
  .join("\n");
const shotsHtml = summary.runs
  .flatMap((run) => (run.shots ?? []).map((shotPath) => `<figure><img src="${esc(shotPath)}" alt="${esc(run.name)}" loading="lazy"><figcaption>${esc(run.name)} · ${esc(shotPath)}</figcaption></figure>`))
  .join("\n");
const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>#745 composer dock controls evidence</title>
<style>body{font:14px/1.5 -apple-system,sans-serif;margin:24px;max-width:1200px}h1{font-size:20px}table{border-collapse:collapse;width:100%;margin:16px 0}td,th{border:1px solid #ddd;padding:4px 8px;text-align:left;vertical-align:top}tr.bad{background:#fee}tr.ok td:first-child{color:#087a0b}figure{margin:16px 0}img{max-width:100%;border:1px solid #ccc;border-radius:8px}code{font-size:11px;word-break:break-all}</style></head><body>
<h1>#745 · 对话框控件（模型 / 上下文容量 / 访问模式）证据</h1>
<p>打包产物：<code>${esc(PACKAGE)}</code> · index sha256 <code>${esc(summary.package.indexSha256)}</code> · 代码提交 <code>${esc(summary.code.commit ?? "unknown")}</code>${summary.code.dirty ? "（工作区有未提交改动）" : ""} · 断言 ${summary.checks.length} 条，失败 ${failures.length} 条。</p>
<p>说明：本证据在 fixture 传输下采集（无 HTTP 服务）；访问模式写入经 fixture 的内存回读，服务端契约由 Go 测试覆盖。</p>
<table><thead><tr><th>结果</th><th>断言</th><th>场景</th><th>实测</th></tr></thead><tbody>${rows}</tbody></table>
<h2>截图</h2>${shotsHtml}
</body></html>
`;
writeFileSync(join(HERE, "report.html"), html);

console.log(`checks: ${summary.checks.length}, failures: ${failures.length}`);
if (failures.length) {
  for (const failure of failures) console.log(`FAIL ${failure.run ?? ""} ${failure.name}: ${JSON.stringify(failure.detail)}`);
  process.exit(1);
}
console.log("evidence OK");
