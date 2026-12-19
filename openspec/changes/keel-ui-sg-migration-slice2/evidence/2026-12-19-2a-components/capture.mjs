#!/usr/bin/env node
// Evidence generator for change keel-ui-sg-migration-slice2 (2A pilot).
//
// It drives two real packaged ComponentsPreview builds through headless Chrome
// over CDP:
//   before = origin/main b348fbd0 (Keel kit implementations)
//   after  = this branch (sg re-exports / thin adapters)
//
// Matrix: 1280x900 and 390x844, light/dark, for every affected entry plus the
// retained NumberInput control. Every screenshot is captured by the browser;
// every count, hash and coverage row in the report is computed here. Nothing is
// hand-written.
//
// Build the two gallery packages first:
//   (cd web/kit && nsh package --target web -o /tmp/keel-slice2a-after-dist)
//   (cd /tmp/keel-slice2a-before/web/kit && nsh package --target web -o /tmp/keel-slice2a-before-dist)
//
// Usage:
//   node openspec/changes/keel-ui-sg-migration-slice2/evidence/2026-12-19-2a-components/capture.mjs \
//     --before /tmp/keel-slice2a-before-dist/KitGallery \
//     --after  /tmp/keel-slice2a-after-dist/KitGallery \
//     --base-commit b348fbd0 \
//     --out openspec/changes/keel-ui-sg-migration-slice2/evidence/2026-12-19-2a-components
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

// `nsh test` may rebuild the nsh-extra Rust crate. This machine's rustup
// `rustc` symlink points at a rustup binary that is not on PATH by default, so
// put the concrete toolchain bin first; otherwise the evidence run records a
// false TUI failure while the same command works from an interactive shell.
const RUST_BIN = path.join(homedir(), ".rustup/toolchains/stable-aarch64-apple-darwin/bin");
if (existsSync(RUST_BIN)) process.env.PATH = `${RUST_BIN}:${process.env.PATH}`;

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", path.relative(REPO, HERE)));
const beforeDir = path.resolve(arg("before", "/tmp/keel-slice2a-before-dist/KitGallery"));
const afterDir = path.resolve(arg("after", "/tmp/keel-slice2a-after-dist/KitGallery"));
const baseCommit = arg("base-commit", "b348fbd0");
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const diffBase = arg("diff-base", execFileSync("git", ["-C", REPO, "merge-base", codeCommit, baseCommit], { encoding: "utf8" }).trim());
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const REPO_ROOT = path.resolve(REPO);

const VIEWPORTS = [
  { name: "1280", width: 1280, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["light", "dark"];
const ENTRIES = [
  { id: "Link", state: "default", variant: "default" },
  { id: "Toggle", state: "default", variant: "default" },
  { id: "ToggleGroup", state: "default", variant: "horizontal" },
  { id: "Accordion", state: "default", variant: "no-variants" },
  { id: "Pagination", state: "default", variant: "no-variants" },
  // The overlay entries are captured with the real overlay forced open, so the
  // screenshots show the popup/card itself, not only its trigger.
  { id: "Popover", state: "default", variant: "bottom", overlay: "Popover", expectText: ["气泡内容"], requireComponentDiff: true },
  { id: "Toast", state: "default", variant: "success", overlay: "Toast", expectText: ["已保存", "模型配置"], requireComponentDiff: true },
  { id: "ToastViewport", state: "default", variant: "no-variants", expectText: ["已保存"] },
  { id: "NumberInput", state: "default", variant: "pair", control: true, expectComponentIdentical: true },
];

const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");
const rel = (file) => path.relative(REPO_ROOT, file).split(path.sep).join("/");
const run = (command, commandArgs, cwd = REPO_ROOT) => {
  const result = spawnSync(command, commandArgs, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim();
  return {
    command: [command, ...commandArgs].join(" "),
    cwd: rel(cwd),
    status: typeof result.status === "number" ? result.status : 1,
    output: output.split("\n").slice(-12).join("\n"),
  };
};
const git = (gitArgs, cwd = REPO_ROOT) => execFileSync("git", ["-C", cwd, ...gitArgs], { encoding: "utf8" }).trim();

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".wasm": "application/wasm",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
  ".woff": "font/woff",
};

const servers = [];
function startStatic(root, port) {
  return new Promise((resolve, reject) => {
    if (!existsSync(path.join(root, "index.html"))) reject(new Error(`no index.html under ${root}`));
    const server = createServer((req, res) => {
      let pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const resolved = path.normalize(path.join(root, pathname));
      const file = resolved.startsWith(root) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : path.join(root, "index.html");
      try {
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
        res.end(readFileSync(file));
      } catch {
        res.writeHead(404);
        res.end("not found");
      }
    });
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => {
      servers.push(server);
      resolve(server);
    });
  });
}

class Chrome {
  constructor(port) {
    this.port = port;
    this.seq = 0;
    this.pending = new Map();
    this.listeners = new Map();
    this.errors = [];
  }
  once(method, timeout = 30000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`Event timeout: ${method}`)), timeout);
      const list = this.listeners.get(method) ?? [];
      list.push({ resolve, reject, timer });
      this.listeners.set(method, list);
    });
  }
  async start() {
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-slice2a-evidence-"));
    this.proc = spawn(CHROME, [
      "--headless=new",
      "--disable-gpu",
      "--hide-scrollbars",
      "--no-first-run",
      "--no-default-browser-check",
      `--remote-debugging-port=${this.port}`,
      `--user-data-dir=${this.profile}`,
      "about:blank",
    ], { stdio: "ignore" });
    let target;
    for (let attempt = 0; attempt < 120; attempt++) {
      try {
        const list = await (await fetch(`http://127.0.0.1:${this.port}/json/list`)).json();
        target = list.find((entry) => entry.type === "page");
      } catch {
        // Chrome is starting.
      }
      if (target) break;
      await pause(100);
    }
    if (!target) throw new Error("Chrome did not start");
    this.ws = new WebSocket(target.webSocketDebuggerUrl);
    await new Promise((resolve, reject) => {
      this.ws.addEventListener("open", resolve, { once: true });
      this.ws.addEventListener("error", reject, { once: true });
    });
    this.ws.addEventListener("message", (event) => {
      const message = JSON.parse(event.data);
      if (message.method === "Runtime.exceptionThrown") this.errors.push(message.params.exceptionDetails?.text ?? "exception");
      if (message.method === "Runtime.consoleAPICalled" && message.params.type === "error") {
        this.errors.push(message.params.args.map((entry) => entry.value ?? entry.description ?? "").join(" "));
      }
      const listeners = this.listeners.get(message.method);
      if (listeners?.length) {
        this.listeners.delete(message.method);
        for (const waiter of listeners) {
          clearTimeout(waiter.timer);
          waiter.resolve(message.params);
        }
      }
      const waiter = this.pending.get(message.id);
      if (!waiter) return;
      this.pending.delete(message.id);
      clearTimeout(waiter.timer);
      message.error ? waiter.reject(new Error(`${waiter.method}: ${JSON.stringify(message.error)}`)) : waiter.resolve(message.result);
    });
    await this.cdp("Page.enable");
    await this.cdp("Runtime.enable");
    return this;
  }
  cdp(method, params = {}, timeout = 20000) {
    return new Promise((resolve, reject) => {
      const id = ++this.seq;
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error(`CDP timeout: ${method}`));
      }, timeout);
      this.pending.set(id, { resolve, reject, timer, method });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async evaluate(expression) {
    const result = await this.cdp("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error(`evaluate failed: ${JSON.stringify(result.exceptionDetails).slice(0, 400)}`);
    return result.result.value;
  }
  async wait(expression, timeout = 20000) {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      const ok = await this.evaluate(`(() => { try { return !!(${expression}); } catch { return false; } })()`);
      if (ok) return true;
      await pause(80);
    }
    throw new Error(`Timed out waiting for: ${expression}`);
  }
  async viewport(width, height) {
    await this.cdp("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 768, screenWidth: width, screenHeight: height });
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  }
  async navigate(url) {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'");
  }
  async screenshot(file, clip) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(180);
    const { data } = await this.cdp("Page.captureScreenshot", {
      format: "png",
      captureBeyondViewport: false,
      ...(clip ? { clip: { ...clip, scale: 1 } } : {}),
    });
    const buffer = Buffer.from(data, "base64");
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, buffer);
    return buffer;
  }
  async close() {
    try {
      await this.cdp("Browser.close", {}, 3000);
    } catch {
      // SIGKILL below is the guarantee.
    }
    try {
      this.ws?.close();
    } catch {
      // already closed
    }
    this.proc?.kill("SIGKILL");
    await new Promise((resolve) => {
      if (!this.proc || this.proc.exitCode !== null) return resolve();
      this.proc.once("exit", resolve);
      setTimeout(resolve, 2000);
    });
    if (this.profile) {
      try {
        rmSync(this.profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
      } catch {
        // Chrome may still be releasing its profile.
      }
    }
  }
}

const ENTRY_NAMES = ENTRIES.map((entry) => entry.id);
const PLAYER_TEXT = "Components Preview";

async function captureEntry(chrome, baseUrl, entry, viewport, theme) {
  const overlay = entry.overlay ? `&overlay=${encodeURIComponent(`${entry.overlay}:open`)}` : "";
  const url = `${baseUrl}?entry=${encodeURIComponent(entry.id)}&state=${entry.state}&variant=${encodeURIComponent(entry.variant)}&theme=${theme}${overlay}`;
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigate(url);
  await chrome.wait(`document.body && document.body.innerText.includes(${JSON.stringify(PLAYER_TEXT)})`);
  await chrome.wait(`document.body.innerText.includes(${JSON.stringify(entry.id)})`);
  await chrome.evaluate(`(() => { const scroller = document.querySelector('.nsh-scroll'); if (scroller) scroller.scrollTop = 0; return true; })()`);
  await pause(220);
  const expected = entry.expectText ?? [];
  for (const value of expected) {
    await chrome.wait(`document.body.innerText.includes(${JSON.stringify(value)})`, 8000).catch(() => false);
  }
  const state = await chrome.evaluate(`(() => {
    const text = document.body.innerText;
    const scenario = (text.split("\\n").find((line) => line.startsWith("scenario=")) ?? "").trim();
    const title = [...document.querySelectorAll("div,span,p")].find((node) => (node.textContent || "").trim() === ${JSON.stringify(entry.id)}) ?? null;
    const rect = title ? title.getBoundingClientRect() : null;
    const card = document.querySelector('[data-testid="preview-entry-card-' + ${JSON.stringify(entry.id)} + '"]');
    let left = card ? card.getBoundingClientRect().left : 0;
    let top = card ? card.getBoundingClientRect().top : 0;
    let right = card ? card.getBoundingClientRect().right : window.innerWidth;
    let bottom = card ? card.getBoundingClientRect().bottom : window.innerHeight;
    const expected = ${JSON.stringify(expected)};
    const visible = expected.every((value) => text.includes(value));
    for (const value of expected) {
      const target = [...document.querySelectorAll("div,span,p")].find((node) => (node.textContent || "").trim() === value);
      if (!target) continue;
      const r = target.getBoundingClientRect();
      left = Math.min(left, r.left);
      top = Math.min(top, r.top);
      right = Math.max(right, r.right);
      bottom = Math.max(bottom, r.bottom);
    }
    const pad = 16;
    const clipLeft = Math.max(0, Math.floor(left - pad));
    const clipTop = Math.max(0, Math.floor(top - pad));
    const clipRight = Math.min(window.innerWidth, Math.ceil(right + pad));
    const clipBottom = Math.min(window.innerHeight, Math.ceil(bottom + pad));
    return {
      innerWidth: window.innerWidth,
      innerHeight: window.innerHeight,
      scrollWidth: Math.max(document.documentElement.scrollWidth, document.body.scrollWidth),
      missing: text.includes("missing: " + ${JSON.stringify(entry.id)}) || text.includes("missing child:"),
      scenario,
      titleBox: rect ? { x: Math.round(rect.x), y: Math.round(rect.y), width: Math.round(rect.width), height: Math.round(rect.height) } : null,
      cardBox: card ? { x: Math.round(card.getBoundingClientRect().x), y: Math.round(card.getBoundingClientRect().y), width: Math.round(card.getBoundingClientRect().width), height: Math.round(card.getBoundingClientRect().height) } : null,
      clip: clipRight - clipLeft > 1 && clipBottom - clipTop > 1 ? { x: clipLeft, y: clipTop, width: clipRight - clipLeft, height: clipBottom - clipTop } : null,
      openVisible: expected.length === 0 ? null : visible,
      bodyLength: text.length,
    };
  })()`);
  return { url, ...state };
}

function changedFiles() {
  const tracked = git(["diff", "--name-only", diffBase]).split("\n").filter(Boolean);
  const untracked = git(["ls-files", "--others", "--exclude-standard"]).split("\n").filter(Boolean);
  // The report and its own screenshots are the evidence, not code under test:
  // counting them as changed files would make the coverage table self-referential.
  return [...new Set([...tracked, ...untracked])]
    .filter((file) => !file.startsWith("openspec/changes/keel-ui-sg-migration-slice2/evidence/"))
    .sort();
}

const ALL_ENTRIES = ENTRY_NAMES;
const COVERAGE = [
  { pattern: /^web\/src\/ui\/kit\/components\/link\.tsx$/, entries: ["Link"], note: "direct sg re-export" },
  { pattern: /^web\/src\/ui\/kit\/components\/toggle\.tsx$/, entries: ["Toggle", "ToggleGroup"], note: "Toggle adapter + sg ToggleGroup" },
  { pattern: /^web\/src\/ui\/kit\/components\/accordion\.tsx$/, entries: ["Accordion"], note: "direct sg re-export" },
  { pattern: /^web\/src\/ui\/kit\/components\/pagination\.tsx$/, entries: ["Pagination"], note: "direct sg re-export" },
  { pattern: /^web\/src\/ui\/kit\/components\/popover\.tsx$/, entries: ["Popover"], note: "direct sg re-export" },
  { pattern: /^web\/src\/ui\/kit\/components\/toast\.tsx$/, entries: ["Toast", "ToastViewport"], note: "sg Toast + viewport adapter" },
  { pattern: /^web\/src\/ui\/kit\/components\/number-input\.tsx$/, entries: ["NumberInput"], note: "retained control (not migrated)" },
  { pattern: /^web\/src\/ui\/kit\/components\/harness-p0\.tsx$/, entries: ["Toggle", "ToggleGroup", "Link"], note: "TUI harness" },
  { pattern: /^web\/src\/ui\/kit\/components\/harness-container\.tsx$/, entries: ["Accordion"], note: "TUI harness" },
  { pattern: /^web\/src\/ui\/kit\/components\/harness-overlay\.tsx$/, entries: ["Popover", "Toast", "ToastViewport"], note: "TUI harness" },
  { pattern: /^web\/src\/ui\/kit\/components\/p0\.test\.tsx$/, entries: ["Toggle", "ToggleGroup", "Link"], note: "TUI assertion" },
  { pattern: /^web\/src\/ui\/kit\/components\/container\.test\.tsx$/, entries: ["Accordion"], note: "TUI assertion" },
  { pattern: /^web\/src\/ui\/kit\/components\/overlay\.test\.tsx$/, entries: ["Popover", "Toast", "ToastViewport"], note: "TUI assertion" },
  { pattern: /^web\/src\/ui\/kit\/components\/(p1-coverage|p1-batch2|toolbar-followup)\.test\.tsx$/, entries: ["Toggle", "NumberInput"], note: "retained-adapter / control TUI assertion" },
  { pattern: /^web\/kit\/kit-manifest\.tsx$/, entries: ALL_ENTRIES, note: "gallery manifest" },
  { pattern: /^web\/kit\/preview\/preview-manifest\.tsx$/, entries: ALL_ENTRIES, note: "preview manifest" },
  { pattern: /^web\/kit\/ComponentsPreview\.tsx$/, entries: ALL_ENTRIES, note: "preview card testID for evidence" },
  { pattern: /^web\/kit\/preview\/components-canvas\.tsx$/, entries: ["Popover", "Toast"], note: "sg open/callback adaptation" },
  { pattern: /^web\/kit\/kit-registry\.generated\.tsx$/, entries: ALL_ENTRIES, note: "generated registry" },
  { pattern: /^web\/kit\/preview\/pages-coverage\.md$/, entries: [], note: "page coverage table (unchanged)" },
  { pattern: /^openspec\/changes\/keel-ui-sg-migration-slice2\/(proposal|tasks)\.md$/, entries: [], note: "change documentation" },
  { pattern: /^openspec\/changes\/keel-ui-sg-migration-slice2\/specs\//, entries: [], note: "spec delta" },
  { pattern: /^openspec\/changes\/keel-ui-sg-migration-slice2\/evidence\//, entries: [], note: "evidence" },
];

function coverageRows(files, shots) {
  return files.map((file) => {
    const match = COVERAGE.find((rule) => rule.pattern.test(file));
    if (!match) return { file, entries: [], note: "", covered: false, screenshots: 0, openVisible: null, status: "UNCOVERED" };
    const screenshots = match.entries.reduce((total, entry) => total + (shots.filter((shot) => shot.entry === entry).length), 0);
    // An entry with expected overlay/entity text is covered only if every
    // capture actually showed it: the old run could mark a closed popover
    // "covered" from its trigger alone.
    const visibilityEntries = match.entries.filter((id) => (ENTRIES.find((entry) => entry.id === id)?.expectText ?? []).length > 0);
    const openVisible = visibilityEntries.length === 0 ? null : visibilityEntries.every((id) =>
      shots.filter((shot) => shot.entry === id).every((shot) => shot.before.openVisible === true && shot.after.openVisible === true));
    const covered = match.entries.length === 0 ? true : screenshots > 0 && openVisible !== false;
    return {
      file,
      entries: match.entries,
      note: match.note,
      covered,
      screenshots,
      openVisible,
      status: match.entries.length === 0 ? "covered (non-visual)" : covered ? "covered" : "UNCOVERED",
    };
  });
}

function htmlReport(report) {
  const esc = (value) => String(value ?? "").replace(/[&<>"']/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[char]);
  const shotRows = report.screenshots.map((shot) => `
    <tr>
      <td>${esc(shot.entry)}</td>
      <td>${esc(shot.viewport)}x${esc(shot.height)}</td>
      <td>${esc(shot.theme)}</td>
      <td>${shot.after?.openVisible === null ? "—" : shot.after?.openVisible ? "open" : "CLOSED"}</td>
      <td>${shot.before ? `<a href="${esc(shot.before.file)}"><img src="${esc(shot.before.file)}" alt="before"></a><div class="hash">${esc(shot.before.sha256.slice(0, 12))}</div>` : "—"}</td>
      <td>${shot.after ? `<a href="${esc(shot.after.file)}"><img src="${esc(shot.after.file)}" alt="after"></a><div class="hash">${esc(shot.after.sha256.slice(0, 12))}</div>` : "—"}</td>
      <td>${shot.before?.componentFile ? `<a href="${esc(shot.before.componentFile)}"><img src="${esc(shot.before.componentFile)}" alt="before component"></a><div class="hash">${esc((shot.before.componentSha256 ?? "").slice(0, 12))}</div>` : "—"}</td>
      <td>${shot.after?.componentFile ? `<a href="${esc(shot.after.componentFile)}"><img src="${esc(shot.after.componentFile)}" alt="after component"></a><div class="hash">${esc((shot.after.componentSha256 ?? "").slice(0, 12))}</div>` : "—"}</td>
      <td>${shot.identical ? "identical" : "changed"}</td>
      <td>${shot.componentIdentical === null ? "—" : shot.componentIdentical ? "identical" : "changed"}${shot.control ? " · control" : ""}</td>
    </tr>`).join("");
  const coverageRowsHtml = report.coverage.map((row) => `
    <tr class="${row.status === "UNCOVERED" ? "bad" : ""}">
      <td><code>${esc(row.file)}</code></td>
      <td>${esc(row.status)}</td>
      <td>${esc(row.entries.join(", ") || "—")}</td>
      <td>${row.screenshots}</td>
      <td>${esc(row.note)}</td>
    </tr>`).join("");
  const checkRows = report.checks.map((check) => `
    <tr class="${check.status === 0 ? "good" : "bad"}">
      <td><code>${esc(check.command)}</code></td>
      <td>${check.status === 0 ? "PASS" : `FAIL (${check.status})`}</td>
      <td><pre>${esc(check.output)}</pre></td>
    </tr>`).join("");
  const tuiRows = report.tui.map((check) => `
    <tr class="${check.status === 0 ? "good" : "bad"}">
      <td><code>${esc(check.command)}</code></td>
      <td>${check.status === 0 ? "PASS" : `FAIL (${check.status})`}</td>
      <td>${esc(check.summary)}</td>
    </tr>`).join("");
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<title>Slice 2A · ComponentsPreview evidence</title>
<style>
  body { font: 14px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; margin: 24px; color: #1b1b1b; background: #fafafa; }
  h1 { font-size: 22px; } h2 { margin-top: 32px; font-size: 17px; }
  table { border-collapse: collapse; width: 100%; background: #fff; }
  th, td { border: 1px solid #ddd; padding: 8px; vertical-align: top; text-align: left; }
  th { background: #f2f2f2; position: sticky; top: 0; }
  img { max-width: 420px; max-height: 280px; display: block; border: 1px solid #ccc; }
  .hash { font: 11px/1.4 ui-monospace, monospace; color: #666; margin-top: 4px; }
  pre { margin: 0; white-space: pre-wrap; font: 11px/1.4 ui-monospace, monospace; color: #333; }
  .bad { background: #fff1f0; } .good { background: #f6ffed; }
  .meta { display: grid; grid-template-columns: 220px 1fr; gap: 4px 12px; background: #fff; border: 1px solid #ddd; padding: 12px; }
  .meta dt { color: #555; } .meta dd { margin: 0; font-family: ui-monospace, monospace; }
</style></head><body>
<h1>Keel UI on nsh-solid-glass · Slice 2A evidence</h1>
<p>Affected <code>ComponentsPreview</code> entries, before (<code>origin/main</code>) vs after (this branch), captured by headless Chrome over CDP. Every image is a real packaged gallery screenshot; counts and hashes are computed by the capture script.</p>
<h2>Run metadata</h2>
<dl class="meta">
  <dt>base commit</dt><dd>${esc(report.baseCommit)}</dd>
  <dt>code commit</dt><dd>${esc(report.codeCommit)}</dd>
  <dt>diff base</dt><dd>${esc(report.diffBase)}</dd>
  <dt>sourceDirtyAtCapture</dt><dd>${report.sourceDirtyAtCapture.length === 0 ? "[]" : esc(report.sourceDirtyAtCapture.join("\n"))}</dd>
  <dt>generated at</dt><dd>${esc(report.generatedAt)}</dd>
  <dt>before / after</dt><dd>${esc(report.beforeDir)} / ${esc(report.afterDir)}</dd>
  <dt>before note</dt><dd>${esc(report.beforeNote)}</dd>
  <dt>matrix</dt><dd>${esc(report.screenshots.length)} full before/after pairs + ${esc(report.screenshots.length)} component-region pairs (${esc(report.screenshots.length * 4)} PNGs) · ${report.viewports.map((viewport) => `${viewport.width}x${viewport.height}`).join(" / ")} · light/dark</dd>
  <dt>UNCOVERED</dt><dd>${report.uncoveredCount}</dd>
</dl>
<h2>Before / after</h2>
<table><thead><tr><th>Entry</th><th>Viewport</th><th>Theme</th><th>Open</th><th>Full before</th><th>Full after</th><th>Component before</th><th>Component after</th><th>Full pixels</th><th>Component pixels</th></tr></thead><tbody>${shotRows}</tbody></table>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>File</th><th>Status</th><th>Entries</th><th>Screenshots</th><th>Note</th></tr></thead><tbody>${coverageRowsHtml}</tbody></table>
<h2>Static gates</h2>
<table><thead><tr><th>Command</th><th>Status</th><th>Tail</th></tr></thead><tbody>${checkRows}</tbody></table>
<h2>TUI assertions</h2>
<table><thead><tr><th>Command</th><th>Status</th><th>Tail</th></tr></thead><tbody>${tuiRows}</tbody></table>
<h2>Notes / residual</h2>
<ul>
  <li><strong>NumberInput</strong> is the retained control: it is code-identical (it does not appear in the changed-file table) and its component-region pair must be pixel-identical; the full-page pair may still differ in the gallery header because the header reports the kit's export counts (the old compound pager/accordion exports are gone).</li>
  <li><strong>Popover</strong> and <strong>Toast</strong> are captured with the overlay forced open from the URL, and the report records whether the opened entity's text was visible in both phases. Their component-region pairs must differ; a closed trigger-only capture fails the run.</li>
  <li>The directly re-exported components change to Solid Glass's API; visual diffs are expected and are the point of the pilot.</li>
  <li>No product screen is part of this matrix: the ticket's 2A scope has zero product call sites; <code>web/App.tsx</code>'s notice path keeps the adapter's <code>ToastViewport</code> contract.</li>
</ul>
</body></html>`;
}

async function main() {
  if (!existsSync(path.join(beforeDir, "index.html"))) throw new Error(`before build missing: ${beforeDir}`);
  if (!existsSync(path.join(afterDir, "index.html"))) throw new Error(`after build missing: ${afterDir}`);
  const sourceDirtyAtCapture = changedFiles();
  const beforePort = 0;
  const afterPort = 0;
  const beforeServer = await startStatic(beforeDir, beforePort);
  const afterServer = await startStatic(afterDir, afterPort);
  const beforeBase = `http://127.0.0.1:${beforeServer.address().port}/`;
  const afterBase = `http://127.0.0.1:${afterServer.address().port}/`;
  const chrome = await new Chrome(9400 + Math.floor(Math.random() * 400)).start();
  const screenshots = [];
  const errors = [];
  try {
    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        for (const entry of ENTRIES) {
          const before = await captureEntry(chrome, beforeBase, entry, viewport, theme);
          const beforeFile = path.join(outDir, "shots", "before", `${entry.id}-${viewport.name}-${theme}.png`);
          const beforeBuffer = await chrome.screenshot(beforeFile);
          const beforeComponentFile = path.join(outDir, "shots", "before", `${entry.id}-${viewport.name}-${theme}-component.png`);
          const beforeComponent = before.clip ? await chrome.screenshot(beforeComponentFile, before.clip) : null;
          const after = await captureEntry(chrome, afterBase, entry, viewport, theme);
          const afterFile = path.join(outDir, "shots", "after", `${entry.id}-${viewport.name}-${theme}.png`);
          const afterBuffer = await chrome.screenshot(afterFile);
          const afterComponentFile = path.join(outDir, "shots", "after", `${entry.id}-${viewport.name}-${theme}-component.png`);
          const afterComponent = after.clip ? await chrome.screenshot(afterComponentFile, after.clip) : null;
          if (before.missing || after.missing) errors.push(`${entry.id} ${viewport.name} ${theme}: missing marker`);
          if (entry.overlay && (!before.openVisible || !after.openVisible)) {
            errors.push(`${entry.id} ${viewport.name} ${theme}: overlay did not open (before=${before.openVisible}, after=${after.openVisible})`);
          }
          if (!before.clip || !after.clip || !beforeComponent || !afterComponent) {
            errors.push(`${entry.id} ${viewport.name} ${theme}: no component-region clip`);
          }
          const componentIdentical = beforeComponent && afterComponent ? sha256(beforeComponent) === sha256(afterComponent) : null;
          if (entry.requireComponentDiff && componentIdentical === true) {
            errors.push(`${entry.id} ${viewport.name} ${theme}: before/after component region is pixel-identical`);
          }
          if (entry.expectComponentIdentical && componentIdentical === false) {
            errors.push(`${entry.id} ${viewport.name} ${theme}: retained control's component region changed`);
          }
          screenshots.push({
            entry: entry.id,
            control: Boolean(entry.control),
            viewport: viewport.name,
            height: viewport.height,
            theme,
            before: {
              file: rel(beforeFile),
              componentFile: beforeComponent ? rel(beforeComponentFile) : null,
              sha256: sha256(beforeBuffer),
              componentSha256: beforeComponent ? sha256(beforeComponent) : null,
              ...before,
            },
            after: {
              file: rel(afterFile),
              componentFile: afterComponent ? rel(afterComponentFile) : null,
              sha256: sha256(afterBuffer),
              componentSha256: afterComponent ? sha256(afterComponent) : null,
              ...after,
            },
            identical: sha256(beforeBuffer) === sha256(afterBuffer),
            componentIdentical,
          });
        }
      }
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const coverage = coverageRows(sourceDirtyAtCapture, screenshots);
  const uncoveredCount = coverage.filter((row) => !row.covered).length;

  const tuiCommands = [
    "src/ui/kit/components/p0.test.tsx",
    "src/ui/kit/components/container.test.tsx",
    "src/ui/kit/components/overlay.test.tsx",
    "src/ui/kit/components/p1-coverage.test.tsx",
    "src/ui/kit/components/p1-batch2.test.tsx",
    "src/ui/kit/components/toolbar-followup.test.tsx",
  ].map((file) => {
    const result = run("nsh", ["test", file], path.join(REPO_ROOT, "web"));
    const summary = (result.output.match(/\d+ tests?: \d+ passed, \d+ failed[^\n]*/) ?? [result.output.split("\n").slice(-1)[0] ?? ""])[0].trim();
    return { command: result.command, status: result.status, summary, output: result.output };
  });

  const checks = [
    run("node", ["web/kit/gen-registry.mjs", "--check"]),
    run("node", ["scripts/pages-coverage.mjs", "--check"]),
    run("node", ["scripts/kit-imports.mjs", "--web", "web"]),
    run("node", ["scripts/solid-glass-imports.mjs", "--self-test"]),
    run("node", ["scripts/solid-glass-imports.mjs", "--web", "web"]),
    run("node", ["scripts/table-columns.mjs", "--web", "web"]),
    run("node", ["scripts/ui-alignment.mjs", "--web", "web"]),
    run("node", ["scripts/kit-icon-lint.mjs", "--web", "web"]),
    run("git", ["diff", "--check"]),
  ];

  const report = {
    schemaVersion: 1,
    change: "keel-ui-sg-migration-slice2",
    issue: "jixoai/keel#519 (Refs #485)",
    generatedAt: new Date().toISOString(),
    baseCommit,
    codeCommit,
    diffBase,
    sourceDirtyAtCapture,
    beforeDir: rel(beforeDir),
    afterDir: rel(afterDir),
    beforeNote: "origin/main b348fbd0 plus the evidence-only preview-entry-card testID attribute (no visual change); else the old Keel implementations.",
    viewports: VIEWPORTS,
    themes: THEMES,
    entries: ENTRIES,
    screenshots,
    coverage,
    uncoveredCount,
    checks,
    tui: tuiCommands,
    errors,
  };
  mkdirSync(outDir, { recursive: true });
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), htmlReport(report));
  console.log(`evidence: ${screenshots.length} full pairs + ${screenshots.length} component-region pairs, ${coverage.length} changed files, UNCOVERED=${uncoveredCount}, errors=${errors.length}`);
  console.log(`report: ${rel(path.join(outDir, "report.html"))}`);
  if (uncoveredCount > 0 || errors.length > 0) process.exitCode = 1;
}

// After the code commit exists, stamp its hash into the already-captured report
// without re-running Chrome (the screenshots were taken from the same tree):
//   node capture.mjs --report-only --code-commit <hash>
if (args.includes("--report-only")) {
  const reportFile = path.join(outDir, "report.json");
  const report = JSON.parse(readFileSync(reportFile, "utf8"));
  report.codeCommit = codeCommit;
  report.stampedAt = new Date().toISOString();
  writeFileSync(reportFile, `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), htmlReport(report));
  console.log(`stamped report: codeCommit=${codeCommit}`);
} else {
  await main();
}
