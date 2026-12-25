#!/usr/bin/env node
// Script-generated before/after evidence for keel-embeddable-board-view Slice B4
// (issue #550; change keel-embeddable-board-view, task B4.4).
//
// Two real packaged web builds + the committed harness build are driven through
// headless Chrome over CDP:
//   before = visual baseline origin/main 82616bbc (design §1 baseline: the app
//            before slices B0–B4; no BoardView embed component exists)
//   after  = the implementation commit (product build, `?fixture=1`)
//   harness= the committed `web/board-view-harness.tsx` entry beside web/nsh.json
//            (the B4 board-view.harness.tsx scenarios, static `?scenario=`)
//
// Coverage binds to THIS PR's real diff (`--diff-base` = PR base 1da22c15e
// .. `--code-commit`, the B4 files); the before build is the change's visual
// baseline 82616bbc (`--visual-baseline`, recorded separately as
// visualBaselineCommit). The evidence directory's own outputs are excluded from
// the changed-file range.
//
// Matrix: 390x844, 1280x900, 1440x900 x light/dark, locale zh-CN.
//   app parity (before + after, fixture build): /board queue, /board/812 task,
//     /board/sync, /board/automation
//   embed (after only, harness build): queue, task, task-missing, channel
//     (pinned), readonly, writable, empty, error, board-401,
//     permission-server-403, missing-board-read, whoami-error, no-transport,
//     chat-board (dual column), layout-narrow (600px pane in a 1440 window)
//
// Non-vacuous assertions (DOM/text/geometry/luminance — no image
// interpretation: the vision model in this environment receives only a text
// description of a screenshot, so visual PASS is NOT claimed):
//   - every required matrix cell captured;
//   - app surfaces render the expected board root before and after;
//   - each embed scenario shows its expected face/testID and harness summary
//     facts (phase, calls, writes, query, auth, paths);
//   - read-only scenarios issue zero board writes; no-transport calls=0;
//   - chat-board: both views render, transports are isolated, dual column
//     panes sit side by side;
//   - 600px pane in a 1440 window: pane width <= 600, single-column task page,
//     no inspector pane, no clipping, no horizontal overflow;
//   - light != dark pixels/luminance for every pair; before != after for every
//     app surface at 1280 dark;
//   - changed files covered (UNCOVERED=0, all type-1 exemptions for this
//     test/harness/docs-only batch) and sourceDirtyAtCapture=[];
//   - cleanup verified (Chrome closed, servers closed, ports released).
//
// Usage:
//   node openspec/changes/keel-embeddable-board-view/evidence/2026-12-25-board-view/capture.mjs \
//     --before /private/tmp/keel-550-b4-builds/before/Keel \
//     --after  /private/tmp/keel-550-b4-builds/after/Keel \
//     --harness /private/tmp/keel-550-b4-builds/after-harness/Keel \
//     --diff-base 1da22c15e --visual-baseline 82616bbc --code-commit <HEAD> \
//     --tui-log <log> --web-log <log> \
//     --out openspec/changes/keel-embeddable-board-view/evidence/2026-12-25-board-view
//
// Recompute (trailing docs/evidence commits change the head, no rebuilds):
//   --recompute <report.json> --diff-base 1da22c15e --head <final head> ...
// re-runs coverage and every assertion over the recorded captures and rewrites
// report.json / coverage.json / report.html. Screenshots are not re-captured.
import { execFileSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const EVIDENCE_REL = "openspec/changes/keel-embeddable-board-view/evidence/2026-12-25-board-view/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const resolveCommit = (input, fallback) => {
  try {
    return execFileSync("git", ["-C", REPO, "rev-parse", `${input}^{commit}`], { encoding: "utf8" }).trim();
  } catch {
    return fallback;
  }
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const beforeDir = path.resolve(arg("before", "/private/tmp/keel-550-b4-builds/before/Keel"));
const afterDir = path.resolve(arg("after", "/private/tmp/keel-550-b4-builds/after/Keel"));
const harnessDir = path.resolve(arg("harness", "/private/tmp/keel-550-b4-builds/after-harness/Keel"));
const diffBaseInput = arg("diff-base", "1da22c15e");
const diffBaseCommit = resolveCommit(diffBaseInput, diffBaseInput);
const visualBaselineInput = arg("visual-baseline", "82616bbc");
const visualBaselineCommit = resolveCommit(visualBaselineInput, visualBaselineInput);
const headInput = arg("head", null);
const codeCommitInput = arg("code-commit", headInput ?? execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = resolveCommit(codeCommitInput, codeCommitInput);
const coverageHeadFull = headInput ? resolveCommit(headInput, headInput) : codeCommitFull;
const tuiLogPath = arg("tui-log", null);
const webLogPath = arg("web-log", null);
const recompute = arg("recompute", null);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const REGISTRANT = arg("registrant", "lamp1");
const CAPTURE_DATE = "2026-12-25";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const APP_LOCALE_KEY = "nsh:com.fde2e.keel:keel:locale";

const VIEWPORTS = [
  { name: "1440", width: 1440, height: 900 },
  { name: "1280", width: 1280, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["light", "dark"];

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(EVIDENCE_REL));
}

function decodePng(buffer) {
  if (buffer.length < 8 || buffer.toString("hex", 0, 8) !== "89504e470d0a1a0a") throw new Error("not a PNG");
  let offset = 8;
  let width = 0;
  let height = 0;
  let colorType = 0;
  const idat = [];
  while (offset < buffer.length) {
    const length = buffer.readUInt32BE(offset);
    const type = buffer.toString("ascii", offset + 4, offset + 8);
    const data = buffer.subarray(offset + 8, offset + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      const bitDepth = data[8];
      colorType = data[9];
      if (bitDepth !== 8 || (colorType !== 2 && colorType !== 6)) {
        throw new Error(`unsupported PNG: bitDepth=${bitDepth} colorType=${colorType}`);
      }
      if (data[12] !== 0) throw new Error("interlaced PNG is not supported");
    } else if (type === "IDAT") idat.push(data);
    else if (type === "IEND") break;
    offset += 12 + length;
  }
  const raw = inflateSync(Buffer.concat(idat));
  const bpp = colorType === 6 ? 4 : 3;
  const stride = width * bpp;
  const out = Buffer.alloc(width * height * bpp);
  let previous = Buffer.alloc(stride);
  let position = 0;
  for (let y = 0; y < height; y++) {
    const filter = raw[position++];
    const row = Buffer.from(raw.subarray(position, position + stride));
    position += stride;
    for (let x = 0; x < stride; x++) {
      const left = x >= bpp ? row[x - bpp] : 0;
      const up = previous[x];
      const upLeft = x >= bpp ? previous[x - bpp] : 0;
      let value = row[x];
      if (filter === 1) value += left;
      else if (filter === 2) value += up;
      else if (filter === 3) value += Math.floor((left + up) / 2);
      else if (filter === 4) {
        const p = left + up - upLeft;
        const pa = Math.abs(p - left);
        const pb = Math.abs(p - up);
        const pc = Math.abs(p - upLeft);
        value += pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
      } else if (filter !== 0) throw new Error(`unknown PNG filter ${filter}`);
      row[x] = value & 0xff;
    }
    row.copy(out, y * stride);
    previous = row;
  }
  const linear = (channel) => {
    const value = channel / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  };
  let sum = 0;
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    sum += 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
  }
  return { width, height, averageLuminance: sum / pixels };
}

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
  ".bin": "application/octet-stream",
  ".webmanifest": "application/manifest+json",
};
const servers = [];
function startStatic(root, port, { injectParams = false } = {}) {
  return new Promise((resolve, reject) => {
    if (!existsSync(path.join(root, "index.html"))) reject(new Error(`no index.html under ${root}`));
    const server = createServer((req, res) => {
      const parsed = new URL(req.url ?? "/", "http://127.0.0.1");
      let pathname = decodeURIComponent(parsed.pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const resolved = path.normalize(path.join(root, pathname));
      let file = resolved.startsWith(root) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : null;
      if (!file) file = path.join(root, "index.html");
      try {
        let body = readFileSync(file);
        if (injectParams && file.endsWith("index.html")) {
          // The packaged runtime reads #nsh-params as host.params, the same
          // launch channel the TUI tests use.
          const params = Object.fromEntries(parsed.searchParams.entries());
          body = Buffer.from(body.toString("utf8").replace("</body>", `<script type="application/json" id="nsh-params">${JSON.stringify(params)}</script></body>`));
        }
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
        res.end(body);
      } catch {
        res.writeHead(404);
        res.end("not found");
      }
    });
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => {
      servers.push({ server, port });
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-550-evidence-"));
    this.proc = spawn(
      CHROME,
      ["--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check", `--remote-debugging-port=${this.port}`, `--user-data-dir=${this.profile}`, "about:blank"],
      { stdio: "ignore" },
    );
    let target;
    for (let i = 0; i < 120; i++) {
      try {
        const list = await (await fetch(`http://127.0.0.1:${this.port}/json/list`)).json();
        target = list.find((entry) => entry.type === "page");
      } catch {}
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
    // Freeze wall time so relative timestamps in fixture screens are stable
    // between the before and after builds.
    await this.cdp("Page.addScriptToEvaluateOnNewDocument", {
      source: `(() => {
        const fixed = Date.parse("2026-12-20T12:00:00Z");
        const RealDate = Date;
        class FixedDate extends RealDate {
          constructor(...parts) { super(...(parts.length === 0 ? [fixed] : parts)); }
          static now() { return fixed; }
        }
        window.Date = FixedDate;
      })();`,
    });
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
  async wait(expression, timeout = 25000) {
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
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }, { name: "prefers-color-scheme", value: this.scheme ?? "dark" }] });
  }
  async setLocale() {
    await this.cdp("Emulation.setLocaleOverride", { locale: "zh-CN" }).catch(() => {});
    const userAgent = await this.evaluate("navigator.userAgent");
    await this.cdp("Emulation.setUserAgentOverride", { userAgent, acceptLanguage: "zh-CN,zh;q=0.9", locale: "zh-CN" });
  }
  async navigate(url, { theme, storage = {} } = {}) {
    if (this.scheme !== theme) {
      this.scheme = theme;
      await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }, { name: "prefers-color-scheme", value: theme }] });
    }
    if (this.storageScriptId) {
      await this.cdp("Page.removeScriptToEvaluateOnNewDocument", { identifier: this.storageScriptId }).catch(() => {});
      this.storageScriptId = null;
    }
    const entries = {
      [APP_APPEARANCE_KEY]: theme,
      [APP_LOCALE_KEY]: "zh-CN",
      ...storage,
    };
    const statements = Object.entries(entries).map(([key, value]) => `localStorage.setItem(${JSON.stringify(key)}, ${JSON.stringify(value)})`).join("; ");
    const { identifier } = await this.cdp("Page.addScriptToEvaluateOnNewDocument", {
      source: `(() => { try { localStorage.clear(); ${statements}; } catch {} })();`,
    });
    this.storageScriptId = identifier;
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'", 30000);
    await pause(250);
  }
  async screenshot(file) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(140);
    const { data } = await this.cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
    const buffer = Buffer.from(data, "base64");
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, buffer);
    return buffer;
  }
  async close() {
    let browserClosed = false;
    try {
      await this.cdp("Browser.close", {}, 3000);
      browserClosed = true;
    } catch {}
    try {
      this.ws?.close();
    } catch {}
    if (this.proc && this.proc.exitCode === null) this.proc.kill("SIGKILL");
    await new Promise((resolve) => {
      if (!this.proc || this.proc.exitCode !== null || this.proc.signalCode !== null) return resolve();
      this.proc.once("exit", resolve);
      setTimeout(resolve, 2000);
    });
    if (this.profile) {
      try {
        rmSync(this.profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
      } catch {}
    }
    return { browserClosed, exited: !this.proc || this.proc.exitCode !== null || this.proc.signalCode !== null };
  }
}

function packageHash(dir) {
  const files = [];
  const walk = (current, prefix = "") => {
    for (const entry of readdirSync(current).sort()) {
      const full = path.join(current, entry);
      const rel = prefix ? `${prefix}/${entry}` : entry;
      if (statSync(full).isDirectory()) walk(full, rel);
      else if (!/\.(br|gz)$/.test(entry)) files.push(rel);
    }
  };
  walk(dir);
  const hash = createHash("sha256");
  for (const rel of files) hash.update(rel).update("\0").update(readFileSync(path.join(dir, rel))).update("\0");
  return { sha256: hash.digest("hex"), files: files.length };
}

// Shared DOM facts: testID visibility, app/embed summary lines, key geometry.
const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const visible = (el) => { if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden"; };
  const rect = (id) => {
    const el = q('[data-testid="' + id + '"]');
    if (!el) return null;
    const r = el.getBoundingClientRect();
    // Horizontal clipping: a descendant's box extends past the element's own
    // box (the board surface keeps overflow-y inside a ScrollArea, so only
    // horizontal overflow is a clipping defect here).
    const clipped = [...el.querySelectorAll("*")].some((child) => {
      const cr = child.getBoundingClientRect();
      if (cr.width <= 0 || cr.height <= 0) return false;
      // A scrollbar thumb/rail has no text and no testID (the board's
      // ScrollArea draws its own 10px vertical rail at the page edge).
      const meaningful = child.getAttribute("data-testid") || (child.innerText || "").trim() !== "";
      if (!meaningful) return false;
      return cr.left + 1 < r.left || cr.right - 1 > r.right;
    });
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom), clipped };
  };
  const shown = (id) => { const el = q('[data-testid="' + id + '"]'); return visible(el); };
  const text = (document.body.innerText || "");
  // The harness summary values are read from the summary elements' textContent:
  // innerText inserts rendered line breaks when the row wraps in a narrow pane.
  const callsEl = q('[data-testid="harness-calls"]');
  const chatEl = q('[data-testid="harness-chat-calls"]');
  const summary = (callsEl?.textContent || "").replace(/\\s+/g, " ");
  const chatSummary = (chatEl?.textContent || "").replace(/\\s+/g, " ");
  const flat = summary + " " + chatSummary + " " + text.replace(/\\s+/g, " ");
  const doc = document.documentElement;
  return {
    url: location.pathname + location.search,
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    bodyScrollWidth: document.body.scrollWidth,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    bodyText: text.slice(0, 2200),
    hasBoardPage: !!q('[data-testid="board-page"]'),
    hasBoardQueue: shown("board-queue"),
    hasBoardTaskPage: shown("board-task-page"),
    hasBoardTaskCard: shown("board-task-card"),
    hasBoardTaskCardScroll: shown("board-task-card-scroll"),
    hasBoardSync: shown("board-sync"),
    hasBoardAutomation: shown("board-automation"),
    hasBoardNewTask: shown("board-new-task"),
    hasBoardComposer: shown("board-composer"),
    hasBoardReplyInput: shown("board-reply-input"),
    hasBoardActionClaim: shown("board-action-claim"),
    hasBoardRow809: shown("board-row-809"),
    hasBoardRow812: shown("board-row-812"),
    hasBoardQueueEmpty: shown("board-queue-empty"),
    hasBoardQueueError: shown("board-queue-error"),
    hasBoardQueueRetry: shown("board-queue-retry"),
    hasBoardPermission: shown("board-permission"),
    hasBoardMigrate: shown("board-migrate"),
    hasBoardNotFound: shown("board-not-found"),
    hasBoardViewError: shown("board-view-error"),
    hasBoardViewErrorRetry: shown("board-view-error-retry"),
    hasBoardViewNoTransport: shown("board-view-no-transport"),
    hasBoardViewTaskMissing: shown("board-view-task-missing"),
    hasBoardViewLoading: shown("board-view-loading"),
    hasBoardQueueSkeleton: shown("board-queue-skeleton"),
    hasBoardFilterOpen: shown("board-filter-open"),
    hasBoardStateTablist: shown("board-state-tablist"),
    hasBoardHeader: shown("board-header"),
    hasBoardLastEvent: shown("board-last-event"),
    hasFilterChipChannel: shown("board-filter-chip-channel"),
    hasBoardLive: shown("board-live"),
    hasBoardShortcuts: shown("board-shortcuts"),
    hasBoardChannelSwitcher: shown("board-channel-switcher"),
    hasBoardQueueScroll: shown("board-queue-scroll"),
    hasConversationList: shown("conversation-list"),
    hasKeelBoardView: shown("keel-board-view"),
    hasKeelChatView: shown("keel-chat-view"),
    hasChatBoardSplit: shown("chat-board-split"),
    hasPaneChat: shown("pane-chat"),
    hasPaneBoard: shown("pane-board"),
    paneChat: rect("pane-chat"),
    paneBoard: rect("pane-board"),
    boardPane: rect("board-pane"),
    boardPageRect: rect("board-page"),
    boardTaskPageRect: rect("board-task-page"),
    boardTaskCardRect: rect("board-task-card"),
    boardQueueRect: rect("board-queue"),
    boardRow809Rect: rect("board-row-809"),
    summary,
    chatSummary,
    allText: flat,
    phase: (summary.match(/phase=([^ ]*)/) || [])[1] || (flat.match(/phase=([^ ]*)/) || [])[1] || "",
    calls: Number((summary.match(/calls=(\\d+)/) || [])[1] ?? -1),
    writes: Number((summary.match(/writes=(\\d+)/) || [])[1] ?? -1),
    messages: Number((summary.match(/messages=(\\d+)/) || [])[1] ?? -1),
    auth: (summary.match(/auth=([^ ]*)/) || [])[1] || "",
    query: (summary.match(/query=([^ ]*)/) || [])[1] || "",
    lastTasks: (summary.match(/lastTasks=([^ ]*)/) || [])[1] || "",
    paths: (summary.match(/paths=([^ ]*)/) || [])[1] || "",
    chatLine: chatSummary,
  };
})()`;

const captures = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail: String(detail ?? "") });

function recordShot(meta, buffer, png) {
  return {
    ...meta,
    file: meta.file.split(path.sep).join("/"),
    sha256: sha256(buffer),
    width: png.width,
    height: png.height,
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
  };
}

// ---- matrix definitions ----------------------------------------------------

const APP_SURFACES = [
  { id: "app-queue", path: "/board?fixture=1", wait: `!!document.querySelector('[data-testid="board-row-809"]')` },
  { id: "app-task", path: "/board/812?fixture=1", wait: `!!document.querySelector('[data-testid="board-task-page"]') && !!document.querySelector('[data-testid="board-task-card"]')` },
  { id: "app-sync", path: "/board/sync?fixture=1", wait: `!!document.querySelector('[data-testid="board-sync"]')` },
  { id: "app-automation", path: "/board/automation?fixture=1", wait: `!!document.querySelector('[data-testid="board-automation"]')` },
];

const EMBED_SCENARIOS = [
  { id: "embed-queue", scenario: "queue", wait: `!!document.querySelector('[data-testid="board-row-809"]')`, states: ["queue", "read-only default", "live badge", "tabs", "filters"] },
  { id: "embed-task", scenario: "task", wait: `!!document.querySelector('[data-testid="board-task-card"]')`, states: ["task thread", "root + reply", "read-only"] },
  { id: "embed-task-missing", scenario: "task-missing", wait: `!!document.querySelector('[data-testid="board-view-task-missing"]')`, states: ["task-missing designed face"] },
  { id: "embed-channel", scenario: "channel", wait: `!!document.querySelector('[data-testid="board-row-809"]')`, states: ["pinned channel tasks/777", "switcher hidden", "channel chip"] },
  { id: "embed-readonly", scenario: "readonly", wait: `!!document.querySelector('[data-testid="board-task-card"]')`, states: ["read-only task", "no composer", "no write actions", "zero writes"] },
  { id: "embed-writable", scenario: "writable", wait: `!!document.querySelector('[data-testid="board-composer"]')`, states: ["writable task", "reply composer", "claim action"] },
  { id: "embed-empty", scenario: "empty", wait: `!!document.querySelector('[data-testid="board-queue-empty"]')`, states: ["zero-row empty face"] },
  { id: "embed-error", scenario: "error", wait: `!!document.querySelector('[data-testid="board-queue-error"]')`, states: ["queue 500", "request id", "retry"] },
  { id: "embed-board-401", scenario: "board-401", wait: `!!document.querySelector('[data-testid="board-queue-error"]') && !!document.querySelector('[data-testid="conversation-list"]')`, states: ["board-local 401", "auth unchanged", "sibling chat still renders"] },
  { id: "embed-permission-server-403", scenario: "permission-server-403", wait: `!!document.querySelector('[data-testid="board-permission"]')`, states: ["server 403 after board.read holds", "board.read permission card"] },
  { id: "embed-missing-board-read", scenario: "missing-board-read", wait: `!!document.querySelector('[data-testid="board-migrate"]')`, states: ["missing board.read", "DeniedGate migration page"] },
  { id: "embed-whoami-error", scenario: "whoami-error", wait: `!!document.querySelector('[data-testid="board-view-error"]')`, states: ["whoami 503", "error face + retry", "no board read"] },
  { id: "embed-no-transport", scenario: "no-transport", wait: `!!document.querySelector('[data-testid="board-view-no-transport"]')`, states: ["no transport", "zero requests"] },
  { id: "embed-chat-board", scenario: "chat-board", wait: `!!document.querySelector('[data-testid="conversation-list"]') && !!document.querySelector('[data-testid="board-row-809"]')`, states: ["same-engine chat + board", "dual column", "transport isolation"] },
  { id: "embed-layout-narrow", scenario: "layout-narrow", wait: `!!document.querySelector('[data-testid="board-task-card"]')`, states: ["600px pane in 1440 window", "measured compact single column", "no clipping"], viewports: ["1440"] },
];

// ---- capture ---------------------------------------------------------------

const byKey = new Map();
const keyOf = (phase, id, viewport, theme) => `${phase}/${id}/${viewport}/${theme}`;
function pick(phase, id, viewport = "1280", theme = "dark") {
  return byKey.get(keyOf(phase, id, viewport, theme)) || null;
}

async function captureOne(chrome, { phase, build, baseUrl, item, viewport, theme, pathPrefix = "", urlPath, waitExpr, injectParams = false, metaExtra = {} }) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.setLocale();
  const url = `${baseUrl}${urlPath}${urlPath.includes("?") ? "&" : "?"}appearance=${theme}`;
  await chrome.navigate(url, { theme });
  await chrome.wait(waitExpr, 30000);
  await chrome.wait(`document.querySelector('[data-testid="board-page"], [data-testid="board-view-task-missing"], [data-testid="board-view-no-transport"], [data-testid="board-view-error"], [data-testid="keel-board-view"]')`, 20000);
  await chrome.evaluate("document.fonts.ready.then(() => true)");
  await pause(220);
  const file = path.join(outDir, "shots", phase, "matrix", `${item.id}-${viewport.name}-${theme}.png`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  const facts = await chrome.evaluate(FACTS);
  const meta = {
    phase,
    build,
    screen: item.id,
    viewport: viewport.name,
    theme,
    locale: "zh-CN",
    file: path.relative(outDir, file),
    ...metaExtra,
    facts,
  };
  captures.push(recordShot(meta, buffer, png));
  byKey.set(keyOf(phase, item.id, viewport.name, theme), captures[captures.length - 1]);
  console.log(`${phase} ${item.id} ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)} overflow=${facts.overflowsX}`);
}

async function capturePhase(chrome, phase, baseUrl) {
  if (phase === "before" || phase === "after") {
    for (const item of APP_SURFACES) {
      for (const viewport of VIEWPORTS) {
        for (const theme of THEMES) {
          await captureOne(chrome, { phase, build: `${phase}-product`, baseUrl, item, viewport, theme, urlPath: item.path, waitExpr: item.wait });
        }
      }
    }
  } else if (phase === "harness") {
    for (const item of EMBED_SCENARIOS) {
      for (const viewport of VIEWPORTS) {
        if (item.viewports && !item.viewports.includes(viewport.name)) continue;
        for (const theme of THEMES) {
          await captureOne(chrome, {
            phase,
            build: "after-harness",
            baseUrl,
            item,
            viewport,
            theme,
            urlPath: `/?scenario=${encodeURIComponent(item.scenario)}`,
            waitExpr: item.wait,
            injectParams: true,
            metaExtra: { scenario: item.scenario, states: item.states },
          });
        }
      }
    }
  }
}

// ---- coverage --------------------------------------------------------------

const EXEMPTIONS = {
  "docs/EMBEDDING-BOARD-VIEW.md": ["type 1", "Documentation (host integration guide: import, props, transport/whoami, board-local 401, permission caveat, navigation events, read-only/writes, slices, same-engine Chat+Board, limits); `node site/scripts/check-citations.mjs` 1508 OK; no product UI or runtime surface."],
  "docs/EMBEDDING-CHAT-VIEW.md": ["type 1", "Documentation cross-reference: new 'Same-engine board view' section links EMBEDDING-BOARD-VIEW.md and records the shared-engine permissions caveat; `node site/scripts/check-citations.mjs` 1508 OK; no product UI or runtime surface."],
  "scripts/web-tests-shards.json": ["type 1", "Test shard manifest: `node scripts/web-tests-shards.mjs --generate` auto-assigned src/embed/board-view.tui.test.tsx to shard a (211 files a=70 b=69 c=72); `--check` PASS."],
  "web/src/embed/board-view.harness.tsx": ["type 1", "TUI/web fixture harness (design §11.1 scenario matrix; injected fetch/baseUrl; event log; static `?scenario=`/`?appearance=` mode). Exercised by web/src/embed/board-view.tui.test.tsx (23/23 TUI PASS) and captured across the harness matrix in this bundle's shots/harness/; renders no product surface."],
  "web/src/embed/board-view.tui.test.tsx": ["type 1", "New TUI test matrix: 23 cases over the harness (queue, loading-gate, task, task-missing, channel, initial-query, readonly, writable, empty/slots incl. filtered/archived/no-channel branches, error, board-401, server-403, missing-board-read, whoami-error, no-transport, loading, no-nav incl. no-handler workspace CTA, nav, visibility, theme, density, layout, chat-board); `cd web && nsh test --target tui src/embed/board-view.tui.test.tsx` 23 passed 0 failed."],
  "web/board-view-harness.tsx": ["type 1", "Evidence entry root beside web/nsh.json (imports src/embed/board-view.harness; same pattern as web/BoardStates.tsx) so `nsh package --target web board-view-harness.tsx` reads the real app manifest; renders the harness only for this bundle's shots/harness/; no product surface."],
  "openspec/changes/keel-embeddable-board-view/tasks.md": ["type 1", "OpenSpec task checklist/slice status for Slice B4; `openspec validate keel-embeddable-board-view --strict` PASS; no runtime surface."],
  "openspec/changes/keel-embeddable-board-view/design.md": ["type 1", "Planning design doc §4.1 correction (permissions caveat: ChatView consults the engine's effective permission set at session.freeze, decision skip/batch use the capability gate); `openspec validate keel-embeddable-board-view --strict` PASS; no runtime surface."],
};

function coverageFor(file) {
  if (EXEMPTIONS[file]) {
    return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (file.startsWith("openspec/changes/keel-embeddable-board-view/evidence/")) {
    return { kind: "exempt", exemptionType: "type 2", proof: "Evidence generator/output (this script); not product UI.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (/\.(test|spec)\.tsx?$|\.harness\.tsx?$|harness\.tsx?$/.test(file)) {
    return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only; pinned by the focused TUI/web suites.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (file.startsWith("docs/")) {
    return { kind: "exempt", exemptionType: "type 1", proof: "Documentation only; site citation gate PASS; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (file === "scripts/web-tests-shards.json") {
    return { kind: "exempt", exemptionType: "type 1", proof: "Test shard manifest; web-tests-shards --check PASS.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  return { kind: "uncovered" };
}

// ---- report rendering ------------------------------------------------------

const escapeHtml = (value) => String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);

function renderHtml(report) {
  const failed = report.assertions.filter((a) => !a.pass);
  const assertionRows = report.assertions
    .map((a) => `<tr class="${a.pass ? "pass" : "fail"}"><td>${a.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(a.name)}</td><td>${escapeHtml(a.detail)}</td></tr>`)
    .join("\n");
  const changedRows = report.changedFiles
    .map(
      (entry) =>
        `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : entry.exemptionType)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td></tr>`,
    )
    .join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups]
    .map(
      ([key, list]) =>
        `<tr><td><code>${escapeHtml(key)}</code></td>${list
          .map(
            (c) =>
              `<td><figure><img src="${escapeHtml(c.file)}" loading="lazy"><figcaption>${c.viewport} · ${c.theme} · ${c.locale} · ${c.sha256.slice(0, 10)} · luma ${c.averageLuminance}</figcaption></figure></td>`,
          )
          .join("")}</tr>`,
    )
    .join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-embeddable-board-view B4 — before/after evidence</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; word-break:break-word; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; } img { width:100%; max-width:320px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:10px; margin-top:4px; }
</style></head>
<body>
<h1>keel-embeddable-board-view Slice B4 — before/after evidence</h1>
<p class="muted">Change <code>keel-embeddable-board-view</code> (#550, Slice B4 harness/tests/docs/evidence). PR diff base <code>${escapeHtml(report.baseCommit)}</code>; visual baseline (before build) <code>${escapeHtml(report.visualBaselineCommit)}</code>; after build = code <code>${escapeHtml(report.codeCommit)}</code>; coverage diff audit <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead)}</code>; generated ${escapeHtml(report.generatedAt)}. Vision limitation: the capture environment's vision model receives only a text description of a screenshot, so this report claims DOM/text/geometry/luminance facts, not a visual PASS.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">codeCommit</span><b>${escapeHtml(String(report.codeCommit).slice(0, 8))}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} × ${escapeHtml(report.matrix.themes.join("/"))} × ${escapeHtml(report.matrix.locale)}. Screens: app parity ${escapeHtml(report.matrix.app.join(", "))}; embed ${escapeHtml(report.matrix.embed.join(", "))}. Package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code> / harness <code>${report.builds.harness.package.sha256.slice(0, 16)}</code>. sourceDirtyAtCapture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Captures</h2>
<table><thead><tr><th>phase/screen</th><th>shots</th></tr></thead><tbody>${shotRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof/note</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

// ---- assertions ------------------------------------------------------------

const EMBED_EXPECT = {
  "embed-queue": (f) => f.hasKeelBoardView && f.hasBoardPage && f.hasBoardQueue && f.hasBoardRow809 && f.hasBoardStateTablist && f.hasBoardFilterOpen && f.hasBoardLive && !f.hasBoardNewTask && !f.hasBoardComposer && f.writes === 0 && f.auth === "ok" && f.allText.includes("/v1/auth/whoami") && f.allText.includes("/v1/board/me") && f.allText.includes("/v1/board/channels") && f.allText.includes("/v1/board/actors") && f.allText.includes("/v1/board/tasks") && f.allText.includes("/v1/board/events"),
  "embed-task": (f) => f.hasBoardTaskPage && f.hasBoardTaskCard && !f.hasBoardComposer && !f.hasBoardReplyInput && !f.hasBoardActionClaim && f.writes === 0 && f.messages >= 1,
  "embed-task-missing": (f) => f.hasBoardViewTaskMissing && !f.hasBoardTaskPage && f.messages === 0 && f.writes === 0,
  "embed-channel": (f) => f.hasBoardRow809 && f.allText.includes("query=channel=tasks%2F777") && f.allText.includes("/v1/board/tasks?state=open&channel=tasks%2F777") && f.hasFilterChipChannel && !f.hasBoardChannelSwitcher && f.writes === 0,
  "embed-readonly": (f) => f.hasBoardTaskPage && f.hasBoardTaskCard && !f.hasBoardComposer && !f.hasBoardReplyInput && !f.hasBoardActionClaim && f.writes === 0,
  "embed-writable": (f) => f.hasBoardTaskPage && f.hasBoardComposer && f.hasBoardReplyInput && f.hasBoardActionClaim,
  "embed-empty": (f) => f.hasBoardQueueEmpty && f.hasBoardStateTablist && !f.hasBoardRow809,
  "embed-error": (f) => f.hasBoardQueueError && f.hasBoardQueueRetry && f.bodyText.includes("req-embed-1") && f.hasBoardStateTablist,
  "embed-board-401": (f) => f.hasBoardQueueError && f.hasConversationList && f.auth === "ok" && f.hasBoardQueue && f.writes === 0,
  "embed-permission-server-403": (f) => f.hasBoardPermission && !f.hasBoardQueue && f.bodyText.includes("board.read"),
  "embed-missing-board-read": (f) => f.hasBoardMigrate && !f.hasBoardPermission && !f.hasBoardQueue,
  "embed-whoami-error": (f) => f.hasBoardViewError && f.hasBoardViewErrorRetry && f.phase === "error" && f.calls === 1 && !f.hasBoardQueue,
  "embed-no-transport": (f) => f.hasBoardViewNoTransport && f.calls === 0 && f.phase === "idle" && !f.hasBoardQueue,
  "embed-chat-board": (f) => f.hasKeelChatView && f.hasKeelBoardView && f.hasConversationList && f.hasBoardRow809 && f.hasChatBoardSplit && f.allText.includes("foreignBoard=0") && f.allText.includes("foreignChat=0") && f.allText.includes("chatBoard=0") && f.allText.includes("boardSession=0") && f.allText.includes("boardWhoami=1") && f.allText.includes("chatWhoami=0") && f.paneChat && f.paneBoard && f.paneChat.right <= f.paneBoard.x + 2 && Math.abs(f.paneChat.y - f.paneBoard.y) <= 2,
  "embed-layout-narrow": (f) => f.hasBoardTaskPage && f.hasBoardTaskCard && !f.hasBoardTaskCardScroll && f.boardPane && f.boardPane.width <= 600 && f.boardTaskCardRect && f.boardTaskCardRect.width <= 600,
};

function buildAssertions(phases, { tuiLog, webLog, prior }) {
  // 1. Builds exist. On recompute the build directories may already be cleaned
  // up: the build-present rows recorded at capture are carried over verbatim.
  const priorAssertions = prior?.assertions ?? [];
  for (const phase of phases) {
    if (!existsSync(path.join(phase.dir, "index.html"))) {
      const recorded = priorAssertions.find((a) => a.name === `${phase.id} build present`);
      if (recorded) {
        assertions.push(recorded);
        note(`${phase.id} package hash recorded`, !!phase.package && phase.package.files > 0, phase.package ? `${phase.package.files} files ${phase.package.sha256.slice(0, 12)}` : "missing");
        continue;
      }
    }
    note(`${phase.id} build present`, existsSync(path.join(phase.dir, "index.html")), phase.dir);
    note(`${phase.id} package hash recorded`, !!phase.package && phase.package.files > 0, phase.package ? `${phase.package.files} files ${phase.package.sha256.slice(0, 12)}` : "missing");
  }

  // 2. Matrix completeness.
  const expectedBefore = APP_SURFACES.length * VIEWPORTS.length * THEMES.length;
  const appAfter = APP_SURFACES.length * VIEWPORTS.length * THEMES.length;
  let expectedHarness = 0;
  for (const item of EMBED_SCENARIOS) {
    const vps = item.viewports ?? VIEWPORTS.map((v) => v.name);
    expectedHarness += vps.length * THEMES.length;
  }
  const beforeRows = captures.filter((c) => c.phase === "before");
  const afterRows = captures.filter((c) => c.phase === "after");
  const harnessRows = captures.filter((c) => c.phase === "harness");
  note(`matrix: app parity before ${expectedBefore} cells captured`, beforeRows.length === expectedBefore, `${beforeRows.length}/${expectedBefore}`);
  note(`matrix: app parity after ${appAfter} cells captured`, afterRows.length === appAfter, `${afterRows.length}/${appAfter}`);
  note(`matrix: embed harness ${expectedHarness} cells captured`, harnessRows.length === expectedHarness, `${harnessRows.length}/${expectedHarness}`);

  // 3. App parity: every surface renders before and after (root testIDs).
  const APP_EXPECT = {
    "app-queue": (f) => f.hasBoardPage && f.hasBoardQueue && f.hasBoardRow809 && f.hasBoardStateTablist,
    "app-task": (f) => f.hasBoardPage && f.hasBoardTaskPage && f.hasBoardTaskCard,
    "app-sync": (f) => f.hasBoardPage && f.hasBoardSync,
    "app-automation": (f) => f.hasBoardPage && f.hasBoardAutomation,
  };
  for (const phase of ["before", "after"]) {
    for (const surface of APP_SURFACES) {
      const cap = pick(phase, surface.id, "1280", "dark");
      if (!cap) {
        note(`${phase} ${surface.id}: captured`, false, "missing capture");
        continue;
      }
      note(`${phase} ${surface.id}: expected board root rendered`, APP_EXPECT[surface.id](cap.facts), JSON.stringify({ page: cap.facts.hasBoardPage, queue: cap.facts.hasBoardQueue, task: cap.facts.hasBoardTaskPage, sync: cap.facts.hasBoardSync, automation: cap.facts.hasBoardAutomation }));
    }
  }

  // 4. Embed scenario expectations (every captured cell, not just 1280).
  for (const item of EMBED_SCENARIOS) {
    const vps = item.viewports ?? VIEWPORTS.map((v) => v.name);
    for (const vp of vps) {
      for (const theme of THEMES) {
        const cap = pick("harness", item.id, vp, theme);
        if (!cap) {
          note(`harness ${item.id} ${vp} ${theme}: captured`, false, "missing capture");
          continue;
        }
        const ok = EMBED_EXPECT[item.id](cap.facts);
        note(`harness ${item.id} ${vp} ${theme}: expected face/facts`, ok, JSON.stringify({ phase: cap.facts.phase, calls: cap.facts.calls, writes: cap.facts.writes, messages: cap.facts.messages, query: cap.facts.query, auth: cap.facts.auth, chat: cap.facts.chatLine.slice(0, 120), paths: cap.facts.paths.slice(0, 160), quote: cap.facts.bodyText.slice(0, 160) }));
      }
    }
  }

  // 5. 600px pane geometry (1440 both themes).
  for (const theme of THEMES) {
    const cap = pick("harness", "embed-layout-narrow", "1440", theme);
    if (!cap) continue;
    const f = cap.facts;
    note(`layout-narrow ${theme}: pane <= 600 and single-column compact task page, no clipping`,
      !!f.boardPane && f.boardPane.width <= 600 && !!f.boardTaskPageRect && !f.boardTaskPageRect.clipped && !!f.boardTaskCardRect && !f.boardTaskCardRect.clipped && !f.hasBoardTaskCardScroll && !f.overflowsX,
      JSON.stringify({ pane: f.boardPane, page: f.boardTaskPageRect, cardScroll: f.hasBoardTaskCardScroll, overflow: f.overflowsX }));
  }

  // 6. No horizontal overflow at 390 for every captured row.
  for (const cap of captures.filter((c) => c.viewport === "390")) {
    note(`390 ${cap.phase}/${cap.screen} ${cap.theme}: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport.width}`);
  }

  // 7. Light != dark luminance and pixels for every matrix pair.
  let lightDarkChecks = 0;
  let lightDarkOk = 0;
  const seen = new Set();
  for (const cap of captures) {
    if (cap.theme !== "light") continue;
    const key = `${cap.phase}/${cap.screen}/${cap.viewport}`;
    if (seen.has(key)) continue;
    seen.add(key);
    const dark = captures.find((c) => c.phase === cap.phase && c.screen === cap.screen && c.viewport === cap.viewport && c.theme === "dark");
    if (!dark) continue;
    lightDarkChecks += 1;
    if (cap.averageLuminance > dark.averageLuminance + 0.05 && cap.sha256 !== dark.sha256) lightDarkOk += 1;
  }
  note("matrix: light != dark in luminance and pixels for every screen/viewport", lightDarkChecks > 0 && lightDarkOk === lightDarkChecks, `${lightDarkOk}/${lightDarkChecks} pairs`);

  // 8. Before != after for every app surface at 1280 dark (B1–B4 changed the
  // board surface the app renders; the embed itself is after-only).
  for (const surface of APP_SURFACES) {
    const b = pick("before", surface.id, "1280", "dark");
    const a = pick("after", surface.id, "1280", "dark");
    if (!b || !a) {
      note(`${surface.id}: before/after pair exists`, false, "missing");
      continue;
    }
    note(`${surface.id}: before/after pixel pair differs (1280 dark)`, b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
  }

  // 9. TUI + web log bindings.
  let tui = null;
  if (tuiLog) {
    const raw = readFileSync(path.resolve(tuiLog), "utf8");
    const match = [...raw.matchAll(/(\d+) tests?: (\d+) passed, (\d+) failed.*$/gm)].pop();
    const passed = !!match && Number(match[3]) === 0 && Number(match[2]) > 0;
    note("focused TUI suites: 0 failed", passed, match ? match[0].trim() : "no summary line in log");
    tui = { log: tuiLog, summary: match ? match[0].trim() : "", passed };
  }
  let web = null;
  if (webLog) {
    const raw = readFileSync(path.resolve(webLog), "utf8");
    const matches = [...raw.matchAll(/(\d+) tests?: (\d+) passed, (\d+) failed.*$/gm)];
    const passed = matches.length > 0 && matches.every((m) => Number(m[3]) === 0);
    note("web-target suites: 0 failed", passed, matches.map((m) => m[0].trim()).join(" | ") || "no summary line in log");
    web = { log: webLog, summaries: matches.map((m) => m[0].trim()), passed };
  }
  return { tui, web };
}

function buildCoverage() {
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${coverageHeadFull}`], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files in ${diffBaseCommit.slice(0, 10)}..${coverageHeadFull.slice(0, 10)})`);
  return { changedFiles, uncovered };
}

async function main() {
  let prior = null;
  if (recompute) {
    prior = JSON.parse(readFileSync(path.resolve(recompute), "utf8"));
    for (const capture of prior.captures) {
      captures.push(capture);
      byKey.set(keyOf(capture.phase, capture.screen, capture.viewport, capture.theme), capture);
    }
  }
  const phases = [
    { id: "before", dir: beforeDir, port: 13790, commit: visualBaselineCommit },
    { id: "after", dir: afterDir, port: 13791, commit: codeCommitFull },
    { id: "harness", dir: harnessDir, port: 13792, commit: codeCommitFull },
  ];
  for (const phase of phases) {
    if (!recompute) {
      if (!existsSync(path.join(phase.dir, "index.html"))) throw new Error(`missing packaged build for ${phase.id}: ${phase.dir}`);
    }
    // Recompute reuses the recorded package hashes (the builds may have been
    // cleaned up after capture); a missing hash falls back to the directory.
    phase.package = prior?.builds?.[phase.id]?.package ?? packageHash(phase.dir);
  }
  let cleanup = prior?.cleanup ?? null;
  if (!recompute) {
    for (const phase of phases) await startStatic(phase.dir, phase.port, { injectParams: phase.id === "harness" });
    const chrome = await new Chrome(13793).start();
    try {
      for (const phase of phases) {
        await capturePhase(chrome, phase.id, `http://127.0.0.1:${phase.port}`);
      }
    } finally {
      const chromeClose = await chrome.close();
      for (const entry of servers) {
        await new Promise((resolve) => entry.server.close(resolve));
      }
      // Cleanup verification: every port refuses connections after close.
      const released = [];
      for (const entry of servers) {
        const ok = await new Promise((resolve) => {
          const probe = createServer();
          probe.once("error", () => resolve(false));
          probe.listen(entry.port, "127.0.0.1", () => probe.close(() => resolve(true)));
        });
        released.push({ port: entry.port, released: ok });
      }
      cleanup = {
        browserClosed: chromeClose.browserClosed,
        browserExited: chromeClose.exited,
        serversClosed: released,
        allReleased: chromeClose.browserClosed && chromeClose.exited && released.every((r) => r.released),
        ports: phases.map((p) => p.port),
      };
    }
  }

  const dirtyAtCapture = prior?.sourceDirtyAtCapture ?? gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");
  if (cleanup) {
    note("cleanup: browser closed and every server port released", cleanup.allReleased === true, JSON.stringify(cleanup));
  }

  const { tui, web } = buildAssertions(phases, { tuiLog: tuiLogPath, webLog: webLogPath, prior });
  const { changedFiles, uncovered } = buildCoverage();
  note("sourceDirtyAtCapture is empty", dirtyAtCapture.length === 0, JSON.stringify(dirtyAtCapture));

  const failed = assertions.filter((a) => !a.pass);
  const residuals = {
    visionLimitation: "The capture environment's vision model receives only a text description of a screenshot (no pixels), so no visual PASS is claimed; the bundle's screenshots are available for human/vision review, and every assertion here is DOM/text/geometry/luminance based.",
    beforeBuildHasNoEmbed: "The before build is the change's visual baseline origin/main 82616bbc (before slices B0–B4): it has no KeelHarnessBoardView component, so embed captures are after-harness-only; the before/after app parity pairs /board queue/task/sync/automation exercise the same BoardSurface the embed renders (before != after asserted for every surface at 1280 dark).",
    coverageBinding: `PR diff base ${diffBaseCommit} vs visual baseline ${visualBaselineCommit}: coverage binds to the PR's real diff (${diffBaseCommit.slice(0, 10)}..${coverageHeadFull.slice(0, 10)}); the before build is the change baseline recorded separately as visualBaselineCommit.`,
    nativeHostsNotClaimed: "Native host packaging/window/auth verification is Void's responsibility; Keel proves the TUI fixture harness + packed web builds only. Windows is not verified.",
    notCapturedStates: "TUI-only states (theme prop, density, layout forced compact/wide, initialQuery, visibility header/filters, slots, no-nav/nav handlers, save-in-flight) are covered by web/src/embed/board-view.tui.test.tsx rather than screenshots.",
    harnessLangMetadata: "Harness captures record facts.lang = \"en\": the harness entry does not mount the App root's <Head lang>/syncDocumentLang, so the page's <html lang> stays at the default while the rendered copy is zh-CN (locale emulation + pinned zh-CN translations, asserted via the visible text). Fixture-only metadata, not a product page; the app captures record zh-CN.",
  };
  const matrix = {
    viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
    themes: THEMES,
    locale: "zh-CN",
    app: APP_SURFACES.map((s) => s.id),
    embed: EMBED_SCENARIOS.map((s) => s.id),
  };
  const builds = {
    before: { commit: visualBaselineCommit, package: phases[0].package, nsh: "0.10.1" },
    after: { commit: codeCommitFull, package: phases[1].package, nsh: "0.11.0" },
    harness: { commit: codeCommitFull, package: phases[2].package, entry: "web/board-view-harness.tsx", nsh: "0.11.0" },
  };
  const coverage = {
    codeCommit: codeCommitFull,
    coverageHead: coverageHeadFull,
    baseCommit: diffBaseCommit,
    diffBaseCommit,
    visualBaselineCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix,
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals,
    tui,
    web,
    cleanup,
  };
  const report = {
    change: "keel-embeddable-board-view",
    slice: "B4 harness, TUI matrix, docs and evidence (#550)",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    coverageHead: coverageHeadFull,
    baseCommit: diffBaseCommit,
    diffBaseCommit,
    visualBaselineCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix,
    cleanup,
    tui,
    web,
    residuals,
    assertions,
    summary: {
      captures: captures.length,
      assertions: assertions.length,
      failed: failed.length,
      uncovered,
      changedFiles: changedFiles.length,
      appParityPairs: APP_SURFACES.length * VIEWPORTS.length * THEMES.length,
      embedCells: captures.filter((c) => c.phase === "harness").length,
    },
    changedFiles,
    captures,
    coverage,
  };
  mkdirSync(outDir, { recursive: true });
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, ${failed.length} failed, ${uncovered.length} uncovered, ${changedFiles.length} changed files`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
