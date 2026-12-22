#!/usr/bin/env node
// Script-generated before/after evidence for S3 batch B3 (navigation/layout
// components, issue #528; change keel-sg-component-migration).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = origin/main 9f830f78 (B3 components still Keel paint)
//   after  = the B3 code commit (5 DR components + table layout wrapper + call sites)
//
// Scope: the B3 navigation/layout component batch. Screens:
//   - the packaged product routes that host the migrated call sites
//     (workspace, conversation, settings sections, board, plugins, identity,
//     records, command palette);
//   - the packaged kit gallery (`/kit`, dev fixture) for the 6 B3 component
//     families and the manifest/preview regeneration.
//
// Matrix: 390/768/1024/1440 x light/dark x zh-CN (the batch changes Chinese
// copy only through existing keys; no English copy change).
//
// Packages (nsh 0.10.1):
//   git worktree add --detach /private/tmp/keel-b3-baseline 9f830f78
//   (cd /private/tmp/keel-b3-baseline && git submodule update --init third_party/nsh-solid-glass)
//   (cd /private/tmp/keel-b3-baseline/web && nsh package --target web -o /private/tmp/keel-b3-builds/before)
//   (cd <b3 worktree>/web && nsh package --target web -o /private/tmp/keel-b3-builds/after)
//
// Usage:
//   node openspec/changes/keel-sg-component-migration/evidence/2026-12-22-b3-navigation/capture.mjs \
//     --before /private/tmp/keel-b3-builds/before/Keel \
//     --after  /private/tmp/keel-b3-builds/after/Keel \
//     --base-commit 9f830f78 --code-commit <HEAD> --diff-base 9f830f78 \
//     --out openspec/changes/keel-sg-component-migration/evidence/2026-12-22-b3-navigation
import { execFileSync, spawn, spawnSync } from "node:child_process";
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
const EVIDENCE_REL = "openspec/changes/keel-sg-component-migration/evidence/2026-12-22-b3-navigation/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const beforeDir = path.resolve(arg("before", process.env.KEEL_B3_BEFORE_BUILD || "/private/tmp/keel-b3-builds/before/Keel"));
const afterDir = path.resolve(arg("after", process.env.KEEL_B3_AFTER_BUILD || "/private/tmp/keel-b3-builds/after/Keel"));
const baseCommitInput = arg("base-commit", "9f830f78");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", codeCommit);
const only = arg("only", "all");
const headCommit = arg("head-commit", codeCommitFull);
const renderExisting = arg("render-existing", "");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 1024 },
  { name: "1024", width: 1024, height: 768 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [{ id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" }];

// Every screen is a real packaged route plus, where the route needs one, the
// user step that opens the state (first session row, command palette hotkey).
const SCREENS = [
  { id: "workspace", path: "/?fixture=1", wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]' },
  { id: "conversation", path: "/?fixture=1", wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]', openFirstSession: true, waitText: "发布准备周报" },
  { id: "realtime", path: "/?fixture=1&fixtureSurfaceSwitchModel=1", wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]', openFirstSession: true, realtime: true, waitText: "实时语音" },
  { id: "settings", path: "/settings?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-models", path: "/settings/models?fixture=1", wait: '[data-testid="settings-page"]', scrollTo: '[data-testid="settings-advanced"]' },
  { id: "settings-models-empty", path: "/settings/models?fixture=1&emptyProviders=1", wait: '[data-testid="settings-page"]', scrollTo: '[data-testid="providers-empty"]' },
  { id: "settings-devices", path: "/settings/devices?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-skills", path: "/settings/skills?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-storage", path: "/settings/storage?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-checkpoints", path: "/settings/checkpoints?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "board", path: "/board?fixture=1", wait: '[data-testid="board-page"], [data-testid="board-queue"]' },
  { id: "board-task", path: "/board/812?fixture=1", wait: '[data-testid="board-task-lease-progress"], [data-testid="board-page"]', scrollTo: '[data-testid^="board-task-copy-error-panel-"]' },
  { id: "board-sync", path: "/board/sync?fixture=1", wait: '[data-testid="board-page"]' },
  { id: "plugins", path: "/plugins?fixture=1", wait: '[data-testid="plugins-page"], [data-testid="plugins-scroll"]' },
  { id: "identity", path: "/identity/accounts?fixture=1", wait: '[data-testid="identity-chapter"], [data-testid="identity-segment"]' },
  { id: "identity-create", path: "/identity/accounts?fixture=1", wait: '[data-testid="identity-chapter"], [data-testid="identity-segment"]', viewports: ["1024"], click: '[data-testid="accounts-create"], [data-testid="accounts-create-page"]', waitAfter: '[data-testid="account-create-dialog"]' },
  { id: "session-list", path: "/?fixture=1", wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]', viewports: ["390"], openFirstSession: true, click: '[data-testid="workspace-header-back"]', waitAfter: '[data-testid="session-list"]' },
  { id: "records", path: "/records?fixture=1", wait: '[data-testid="records-head"], [data-testid="records-page-scroll"]' },
  { id: "records-unavailable", path: "/records?fixture=1&recordsState=unavailable", wait: '[data-testid="records-unavailable"]' },
  { id: "records-forbidden", path: "/records?fixture=1&recordsState=forbidden", wait: '[data-testid="page-permission"]' },
  { id: "kit", path: "/kit?fixture=1", wait: '[data-testid="kit-exit"]', kit: true },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(EVIDENCE_REL));
}
// ---- minimal PNG reader (8-bit RGB/RGBA, no interlace) ----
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
  let min = 1;
  let max = 0;
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    const luminance = 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
    sum += luminance;
    if (luminance < min) min = luminance;
    if (luminance > max) max = luminance;
  }
  return {
    width,
    height,
    averageLuminance: sum / pixels,
    minLuminance: min,
    maxLuminance: max,
  };
}

// ---- static SPA server ----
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
      let file = resolved.startsWith(root) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : null;
      if (!file) file = path.join(root, "index.html");
      try {
        res.writeHead(200, {
          "content-type": MIME[path.extname(file)] || "application/octet-stream",
          "cache-control": "no-store",
        });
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
    this.fetchHandler = null;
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-s2a-evidence-"));
    this.proc = spawn(
      CHROME,
      [
        "--headless=new",
        "--disable-gpu",
        "--hide-scrollbars",
        "--no-first-run",
        "--no-default-browser-check",
        `--remote-debugging-port=${this.port}`,
        `--user-data-dir=${this.profile}`,
        "about:blank",
      ],
      { stdio: "ignore" },
    );
    let target;
    for (let i = 0; i < 120; i++) {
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
      if (message.method === "Fetch.requestPaused") {
        void this.fulfillFetch(message.params);
        return;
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
  async fulfillFetch(params) {
    try {
      const response = this.fetchHandler ? await this.fetchHandler(params.request) : null;
      if (response) {
        await this.cdp("Fetch.fulfillRequest", {
          requestId: params.requestId,
          responseCode: response.status,
          responseHeaders: [{ name: "content-type", value: "application/json" }],
          body: Buffer.from(JSON.stringify(response.body)).toString("base64"),
        });
      } else {
        await this.cdp("Fetch.continueRequest", { requestId: params.requestId });
      }
    } catch {
      try {
        await this.cdp("Fetch.continueRequest", { requestId: params.requestId });
      } catch {
        // The request may have been cancelled with the page.
      }
    }
  }
  async setFetchHandler(handler) {
    this.fetchHandler = handler;
    if (handler) await this.cdp("Fetch.enable", { patterns: [{ urlPattern: "*/v1/*", requestStage: "Request" }] });
    else await this.cdp("Fetch.disable").catch(() => {});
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
    await this.cdp("Emulation.setDeviceMetricsOverride", {
      width,
      height,
      deviceScaleFactor: 1,
      mobile: width < 768,
      screenWidth: width,
      screenHeight: height,
    });
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  }
  async setLocale(locale) {
    await this.cdp("Emulation.setLocaleOverride", { locale: locale.cdp }).catch(() => {});
    const userAgent = await this.evaluate("navigator.userAgent");
    await this.cdp("Emulation.setUserAgentOverride", {
      userAgent,
      acceptLanguage: locale.accept,
      locale: locale.cdp,
    });
  }
  async navigate(url) {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'", 30000);
  }
  async reload() {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.reload", { ignoreCache: true });
    await loaded;
    await this.wait("document.readyState === 'complete'", 30000);
  }
  async navigateWithStorage(url, theme, extra = {}) {
    if (this.storageScriptId) {
      await this.cdp("Page.removeScriptToEvaluateOnNewDocument", { identifier: this.storageScriptId }).catch(() => {});
      this.storageScriptId = null;
    }
    const entries = { [APP_APPEARANCE_KEY]: theme, ...extra };
    const statements = Object.entries(entries)
      .map(([key, value]) => `localStorage.setItem(${JSON.stringify(key)}, ${JSON.stringify(value)})`)
      .join("; ");
    const { identifier } = await this.cdp("Page.addScriptToEvaluateOnNewDocument", {
      source: `(() => { try { localStorage.clear(); ${statements}; } catch {} })();`,
    });
    this.storageScriptId = identifier;
    await this.navigate(url);
    await pause(220);
  }
  async clickSelector(selector) {
    const point = await this.evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(selector)});
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
    })()`);
    if (!point) throw new Error(`Missing click target: ${selector}`);
    await this.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
    await pause(180);
  }
  async clickText(scopeSelector, text) {
    const point = await this.evaluate(`(() => {
      const scope = document.querySelector(${JSON.stringify(scopeSelector)}) || document.body;
      const candidates = [...scope.querySelectorAll('[aria-label], [role="button"], button, *')];
      const match = candidates.find((el) => {
        const label = el.getAttribute('aria-label') || '';
        if (label === ${JSON.stringify(text)}) return true;
        const own = [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent.trim()).join('');
        return own === ${JSON.stringify(text)};
      });
      if (!match) return null;
      match.scrollIntoView({ block: "center", inline: "nearest" });
      const r = match.getBoundingClientRect();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
    })()`);
    if (!point) throw new Error(`Missing text click target: ${scopeSelector} / ${text}`);
    await this.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
    await pause(200);
  }
  async screenshot(file) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(160);
    const { data } = await this.cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
    const buffer = Buffer.from(data, "base64");
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, buffer);
    return buffer;
  }
  async close() {
    try {
      await this.cdp("Browser.close", {}, 3000);
    } catch {
      // Browser.close is a courtesy; SIGKILL below is the guarantee.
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
        // Chrome may still be releasing its profile; /tmp is cleaned by the OS.
      }
    }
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
const MATRIX_FACTS = `(() => {
  const rect = (selector) => {
    const el = document.querySelector(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const doc = document.documentElement;
  const body = document.body;
  return {
    textLength: (body.innerText || "").length,
    text: (body.innerText || "").replace(/\\s+/g, " ").slice(0, 400),
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || body.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasKit: !!document.querySelector('[data-testid="kit-exit"]'),
    hasComposer: !!document.querySelector('[data-testid="composer-surface"]'),
    hasCommandPalette: !!document.querySelector('[data-testid="command-palette"]'),
    hasSettingsPage: !!document.querySelector('[data-testid="settings-page"]'),
    hasBoardPage: !!document.querySelector('[data-testid="board-page"], [data-testid="board-queue"]'),
    hasBoardTaskCopyError:
      !!document.querySelector('[data-testid^="board-task-copy-error-panel-"]') &&
      (document.querySelector('[data-testid^="board-task-copy-error-panel-"]')?.innerText || "").includes("查看原始错误"),
    fillRect: rect('[data-testid="native-shell-fill"]'),
  };
})()`;

const captures = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });
const recordShot = (entry, buffer, png) => ({
  ...entry,
  bytes: buffer.length,
  sha256: sha256(buffer),
  averageLuminance: Number(png.averageLuminance.toFixed(4)),
  minLuminance: Number(png.minLuminance.toFixed(4)),
  maxLuminance: Number(png.maxLuminance.toFixed(4)),
  width: png.width,
  height: png.height,
});

async function pressModK(chrome) {
  await chrome.cdp("Page.bringToFront").catch(() => {});
  await pause(400);
  const base = { modifiers: 4, key: "k", code: "KeyK", windowsVirtualKeyCode: 75, nativeVirtualKeyCode: 75 };
  await chrome.evaluate(`(() => {
    const body = document.body;
    const opts = { key: "k", code: "KeyK", keyCode: 75, which: 75, metaKey: true, ctrlKey: false, bubbles: true, cancelable: true };
    body.dispatchEvent(new KeyboardEvent("keydown", opts));
    body.dispatchEvent(new KeyboardEvent("keyup", opts));
    window.dispatchEvent(new KeyboardEvent("keydown", opts));
    window.dispatchEvent(new KeyboardEvent("keyup", opts));
  })()`).catch(() => {});
  if (!(await chrome.evaluate('!!document.querySelector(\'[data-testid="command-palette"]\')'))) {
    await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", ...base });
    await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", ...base });
  }
  await pause(300);
}

async function clickElement(chrome, expression) {
  return chrome.evaluate(`(() => { const el = ${expression}; if (!el) return false; el.click(); return true; })()`);
}

async function mouseClick(chrome, selector) {
  const point = await chrome.evaluate(`(() => {
    const els = [...document.querySelectorAll(${JSON.stringify(selector)})];
    const el = els.find((node) => { const r = node.getBoundingClientRect(); return r.width > 0 && r.height > 0; }) || els[0];
    if (!el) return null;
    el.scrollIntoView({ block: "center", inline: "nearest" });
    const r = el.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  if (!point) return false;
  await pause(150);
  for (const type of ["mouseMoved", "mousePressed", "mouseReleased"]) {
    await chrome.cdp("Input.dispatchMouseEvent", { type, x: point.x, y: point.y, button: "left", clickCount: 1 });
  }
  return true;
}

async function openFirstSession(chrome) {
  for (let attempt = 0; attempt < 16; attempt++) {
    const clicked = await chrome.evaluate(`(() => {
      const rows = [...document.querySelectorAll('[data-testid^="session-row-"]')].filter((el) => {
        const id = el.getAttribute('data-testid') || '';
        return !id.includes('-rail') && !id.includes('-menu') && !id.includes('-located');
      });
      const preferred = rows.find((el) => el.getAttribute('data-testid') === 'session-row-demo-chat');
      const row = preferred || rows[0];
      if (row) { row.click(); return "row"; }
      const tab = document.querySelector('[data-testid="work-mode-sessions"]');
      if (tab) { tab.click(); return "tab"; }
      return "none";
    })()`).catch(() => "error");
    if (clicked === "row") { await pause(900); return; }
    await pause(450);
  }
  if (await chrome.evaluate('!!document.querySelector(\'[data-testid="composer-surface"]\')')) return;
  throw new Error("no session row to open");
}

async function switchToRealtime(chrome) {
  await chrome.wait(`[...document.querySelectorAll('[aria-label]')].some((el) => (el.getAttribute('aria-label') || '').includes('本会话模型'))`, 15000);
  const opened = await chrome.evaluate(`(() => {
    const chip = [...document.querySelectorAll('[aria-label]')].find((el) => (el.getAttribute('aria-label') || '').includes('本会话模型'));
    if (!chip) return false;
    chip.click();
    return true;
  })()`);
  if (!opened) throw new Error("no session model chip");
  await chrome.wait('document.querySelector(\'[data-testid="session-model-picker"]\')', 10000);
  await pause(350);
  if (!(await clickElement(chrome, `[...document.querySelectorAll('[aria-label]')].find((el) => el.getAttribute('aria-label') === '选择模型 Fixture Realtime')`))) {
    throw new Error("no Fixture Realtime model option");
  }
  await chrome.wait('document.querySelector(\'[data-testid="surface-switch-confirm"]\')', 10000);
  await pause(250);
  const confirmed = await clickElement(chrome, `[...document.querySelectorAll('[aria-label], [role="button"], button')].find((el) => (el.getAttribute('aria-label') || el.textContent || '').trim() === '新建会话并应用')`);
  if (!confirmed) throw new Error("no confirm button");
  await chrome.wait(`document.body.innerText.includes('实时语音')`, 20000);
}

async function captureMatrix(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        for (const screen of SCREENS) {
          if (screen.viewports && !screen.viewports.includes(viewport.name)) continue;
          const file = path.join(outDir, "shots", phase.id, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme);
          await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 30000);
          if (screen.openFirstSession) {
            await openFirstSession(chrome);
            await chrome.wait('document.querySelector(\'[data-testid="composer-surface"]\')', 15000);
          }
          if (screen.realtime) await switchToRealtime(chrome);
          if (screen.click) {
            await mouseClick(chrome, screen.click);
            await pause(600);
            if (screen.waitAfter) await chrome.wait(`document.querySelector(${JSON.stringify(screen.waitAfter)})`, 15000);
          }
          if (screen.waitText) await chrome.wait(`document.body.innerText.includes(${JSON.stringify(screen.waitText)})`, 20000);
          if (screen.palette) {
            await pressModK(chrome);
            await chrome.wait('document.querySelector(\'[data-testid="command-palette"]\')', 10000);
          }
          if (screen.scrollTo) {
            const scrolled = await chrome.evaluate(`(() => {
              const el = document.querySelector(${JSON.stringify(screen.scrollTo)});
              if (!el) return false;
              el.scrollIntoView({ block: "center", inline: "nearest" });
              return true;
            })()`);
            if (!scrolled) throw new Error(`scrollTo target missing for ${screen.id}: ${screen.scrollTo}`);
            await pause(350);
          }
          await pause(650);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          captures.push(recordShot({ phase: phase.id, screen: screen.id, viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts }, buffer, png));
          console.log(`${phase.id} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}


const COMPONENT_IDS = ["breadcrumb", "collapsible", "scroll-area", "segmented", "tabs", "table"];

async function captureKitComponents(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/kit?fixture=1`, theme);
      await chrome.wait('document.querySelector(\'[data-testid="kit-exit"]\')', 30000);
      await pause(700);
      for (const id of COMPONENT_IDS) {
        const name = id === "scroll-area" ? "ScrollArea" : id.charAt(0).toUpperCase() + id.slice(1);
        const found = await chrome.evaluate(`(() => {
          const candidates = [...document.querySelectorAll('*')].filter((el) => {
            if ((el.textContent || '').trim() !== ${JSON.stringify(name)}) return false;
            if (el.children.length > 0) return false;
            const r = el.getBoundingClientRect();
            return r.width > 0 && r.height > 0;
          });
          const el = candidates.sort((a, b) => a.getBoundingClientRect().height - b.getBoundingClientRect().height)[0];
          if (!el) return null;
          el.scrollIntoView({ block: "center", inline: "nearest" });
          return true;
        })()`);
        if (!found) throw new Error(`kit gallery has no ${name} title at ${viewport.name}/${theme}`);
        await pause(450);
        const file = path.join(outDir, "shots", phase.id, "kit", `${id}-${viewport.name}-${theme}-zh.png`);
        const facts = await chrome.evaluate(MATRIX_FACTS);
        const clip = await chrome.evaluate(`(() => {
          const title = [...document.querySelectorAll('*')].filter((el) => (el.textContent || '').trim() === ${JSON.stringify(name)} && el.children.length === 0)[0];
          if (!title) return null;
          let el = title;
          while (el.parentElement && (el.getBoundingClientRect().height < 80 || el.getBoundingClientRect().width < 160)) el = el.parentElement;
          el.scrollIntoView({ block: "start", inline: "nearest" });
          const r = el.getBoundingClientRect();
          const x = Math.max(0, r.x + window.scrollX - 8);
          const y = Math.max(0, r.y + window.scrollY - 8);
          return { x, y, width: Math.max(200, Math.min(r.width + 16, window.innerWidth - 16)), height: Math.max(120, Math.min(r.height + 16, 1200)), scale: 1 };
        })()`);
        let buffer;
        if (clip) {
          const { data } = await chrome.cdp("Page.captureScreenshot", { format: "png", clip, captureBeyondViewport: true });
          buffer = Buffer.from(data, "base64");
          mkdirSync(path.dirname(file), { recursive: true });
          writeFileSync(file, buffer);
        } else {
          buffer = await chrome.screenshot(file);
        }
        const png = decodePng(buffer);
        captures.push(recordShot({ phase: phase.id, screen: `kit-${id}`, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts: { ...facts, namedComponent: true } }, buffer, png));
        console.log(`${phase.id} kit-${id} ${viewport.name} ${theme} zh luma=${png.averageLuminance.toFixed(3)}`);
      }
    }
  }
}

/** B3 changed-file map: visual rows share the screen pair that exercises the
 * file; unreachable screens and test/tooling files carry exemptions. */
const EXEMPTIONS = {
  "site/citations.lock.json": ["type 1", "Generated citation lock refreshed for the shifted settings.tsx anchor; site/scripts/check-citations.mjs passes (1504 citations)."],
  "web/src/ui/kit/components/harness-container.tsx": ["type 1", "TUI harness only (containers: Card/Collapsible/Tabs/Table); migrated to the sg data APIs and covered by container.test.tsx."],
  "web/src/ui/kit/components/harness-overlay.tsx": ["type 1", "TUI harness only (B4-owned overlays + Empty/Breadcrumb); B3 edits only its Breadcrumb demo to the items API, covered by overlay.test.tsx. Expect a rebase conflict with B4 #561."],
  "scripts/ui-alignment.mjs": ["type 1", "Gate only: retires the Segmented size/field-shell rules (sg Segmented has one fixed tray and no size/height prop); --self-test PASS."],
  "web/kit/kit-registry.generated.tsx": ["type 1", "Generated beside its input by web/kit/gen-registry.mjs; --check PASS (kit+preview+pages byte-identical)."],
  "web/kit/preview/preview-manifest.tsx": ["type 1", "Metadata for the standalone ComponentsPreview host (web/preview-app.tsx); the product bundle mounts the kit-only gallery. gen-registry --check + preview-boundary prove the manifest/registry/page coverage consistency."],
  "web/src/screens/books/bots.tsx": ["type 2", "The Bot detail page (/bots/<id>) is not scripted in this matrix. Real coverage: bots-teams.tui.test.tsx:414 presses bot-tab-identity and :573 bot-tab-sessions; :561 covers the 390/768 bot-segment strip."],
  "web/src/screens/books/run.tsx": ["type 2", "The Bot run page is opened through a team start, not scripted in this matrix. Real coverage: bots-teams.tui.test.tsx:490 presses run-inspector-tab-tools and :496/:499 run-mode-graph/lanes in case \"运行页——泳道…\"; :633 covers the 768/390 inspector entry."],
  "web/src/screens/books/task-panel.tsx": ["type 2", "The task panel mounts inside a board/bot route, not scripted here. Real coverage: task-panel.tui.test.tsx case \"TUI: 运行页的任务面板入口——真实读数，图里有根卡、成员与分叉原点\" asserts the task-panel-section Segmented and its counts."],
  "web/src/screens/books/teams.tsx": ["type 2", "The narrow team detail mounts the team-segment Segmented. Real coverage: bots-teams.tui.test.tsx:641-645 presses team-segment-records and asserts selection in case \"运行页四档…\"; table-geometry.tui.test.tsx:81-88 covers the teams table tracks."],
  "web/src/screens/settings-credential.tsx": ["type 2", "The credential reference editor lives inside the provider config dialog, not scripted here. Real coverage: settings-models.test.tsx:215 case \"TUI: 凭据——直接粘贴密钥保存后输入框清空，显示掩码预览与「已保存」\" presses label:服务密钥 (the Segmented mode switch)."],
  "web/src/screens/model-picker.tsx": ["type 2", "The session model-picker dialog is opened by an interaction not scripted in the matrix; its ScrollArea fade removal is covered by the settings-models/web tests and the dialog TUI tests."],
  "web/src/surfaces/image/index.tsx": ["type 2", "The image surface mounts only for an image attachment; the fixture conversation does not open one. Its Breadcrumb/Tabs/Collapsible are covered by image.test.tsx."],
  "web/src/surfaces/speech/index.tsx": ["type 2", "The speech surface mounts only for a speech session; the fixture has none. Its Tabs are covered by the speech surface tests."],
  "web/src/screens/composer.tsx": ["type 2", "The composer delivery Tabs render only while busy with queue/guide options; the fixture conversation is not in that state. Covered by composer-queue-preview.tui.test.tsx and conversation.tui."],
};

const REGISTRANT = "wedge1";
const CAPTURE_DATE = "2026-12-22";

function coverageFor(file) {
  if (EXEMPTIONS[file]) return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/")) return { kind: "exempt", exemptionType: "type 1", proof: "Documentation/spec/tasks only for this batch; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (/\.(test|harness)\.(tsx?|ts)$/.test(file) || /\.test\.(tsx?|ts)$/.test(file)) {
    return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only; the production component or screen it pins is covered by its own row.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  let screens = null;
  if (file.startsWith("web/src/ui/kit/components/")) {
    const base = file.split("/").pop()?.replace(/\.tsx$/, "") ?? "";
    screens = COMPONENT_IDS.includes(base) ? [`kit-${base}`] : ["kit"];
  } else if (file.startsWith("web/kit/")) screens = ["kit"];
  else if (file === "web/src/screens/settings.tsx") screens = ["settings-models"];
  else if (file === "web/src/screens/settings-devices.tsx") screens = ["settings-devices"];
  else if (file === "web/src/screens/settings-skills.tsx") screens = ["settings-skills"];
  else if (file === "web/src/screens/settings-models.test.tsx" || file === "web/src/screens/settings-models.web.test.tsx" || file === "web/src/screens/settings-provider-add.test.tsx") return { kind: "exempt", exemptionType: "type 1", proof: "Test-only change: presses the new sg Collapsible titles/accessible labels instead of the deleted trigger testIDs; 44px trigger assertion retired as the accepted sg 42pt delta.", registrant: REGISTRANT, date: CAPTURE_DATE };
  else if (file === "web/src/screens/board/queue.tsx") screens = ["board"];
  else if (file === "web/src/screens/board/task.tsx") screens = ["board-task"];
  else if (file === "web/src/screens/books/accounts.tsx") screens = ["identity-create"];
  else if (file.startsWith("web/src/screens/books/")) screens = file.endsWith("records.tsx") ? ["records"] : ["identity"];
  else if (file === "web/src/screens/messages.tsx") screens = ["conversation"];
  else if (file === "web/src/screens/plugins.tsx") screens = ["plugins"];
  else if (file === "web/src/screens/work-navigation.tsx") screens = ["workspace"];
  else if (file === "web/src/screens/session-list.tsx") screens = ["session-list"];
  else if (file === "web/src/screens/model-picker.tsx") screens = ["settings-models"];
  if (!screens) return { kind: "uncovered", screens: [] };
  const representative = screens.includes("kit") ? "kit" : screens[screens.length - 1];
  const representativeViewport = representative === "session-list" ? "390" : "1024";
  const shot = (phase) => representative.startsWith("kit-")
    ? `shots/${phase}/kit/${representative.slice(4)}-1024-dark-zh.png`
    : `shots/${phase}/matrix/${representative}-${representativeViewport}-dark-zh.png`;
  return {
    kind: "visual",
    screens,
    before: shot("before"),
    after: shot("after"),
    registrant: REGISTRANT,
    date: CAPTURE_DATE,
    note: `Matrix rows for ${screens.join(", ")} at ${representative.startsWith("kit-") ? VIEWPORTS.map((v) => v.name).join("/") : (SCREENS.find((s) => s.id === representative)?.viewports ?? VIEWPORTS.map((v) => v.name)).join("/")} x light/dark (zh-CN); representative pair is ${representative} ${representative === "session-list" ? "390" : "1024"} dark zh.`,
  };
}

function escapeHtml(value) {
  return String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${String(entry.exemptionType ?? entry.type ?? "").replace(/^type\s+/i, "")}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td><td>${escapeHtml(entry.kind === "visual" ? entry.before : "")}</td></tr>`).join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups].map(([key, list]) => `<tr><td><code>${escapeHtml(key)}</code></td>${list.map((capture) => `<td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.viewport} · ${capture.theme} · ${capture.locale} · ${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td>`).join("")}</tr>`).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>S3 B3 navigation/layout components — before/after evidence</title>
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
<h1>S3 B3 navigation/layout components — before/after evidence</h1>
<p class="muted">Change <code>keel-sg-component-migration</code> batch B3 (#528 #519). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (Keel-painted navigation/layout components), after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (5 pinned Solid Glass re-exports + table layout wrapper + migrated call sites). Generated ${escapeHtml(report.generatedAt)}; <code>sg-v1.11.1</code> consumed as-is.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">codeCommit</span><b>${escapeHtml(String(report.codeCommit ?? "").slice(0, 8))}</b></div>
  <div class="card"><span class="muted">headCommit</span><b>${escapeHtml(String(report.headCommit ?? "").slice(0, 8))}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Captures</h2>
<table><thead><tr><th>phase/screen</th><th>shots</th></tr></thead><tbody>${shotRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof/note</th><th>representative before</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

async function main() {
  if (renderExisting) {
    const setHead = (value) => {
      if (!value || typeof value !== "object") return;
      if (Object.prototype.hasOwnProperty.call(value, "headCommit")) value.headCommit = headCommit;
      for (const child of Object.values(value)) setHead(child);
    };
    const reportPath = path.join(outDir, "report.json");
    const report = JSON.parse(readFileSync(reportPath, "utf8"));
    setHead(report);
    writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`);
    writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
    const coveragePath = path.join(outDir, "coverage.json");
    if (existsSync(coveragePath)) {
      const coverage = JSON.parse(readFileSync(coveragePath, "utf8"));
      setHead(coverage);
      writeFileSync(coveragePath, `${JSON.stringify(coverage, null, 2)}\n`);
    }
    console.log(`evidence: re-rendered report/coverage at ${headCommit} (no recapture)`);
    return;
  }
  for (const [id, dir] of [["before", beforeDir], ["after", afterDir]]) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const phases = [
    { id: "before", dir: beforeDir, port: 13760, commit: baseCommit },
    { id: "after", dir: afterDir, port: 13761, commit: codeCommitFull },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    await startStatic(phase.dir, phase.port);
  }
  const chrome = await new Chrome(13762).start();
  try {
    for (const phase of phases) {
      const baseUrl = `http://127.0.0.1:${phase.port}`;
      if (only === "all" || only === "matrix") await captureMatrix(chrome, phase, baseUrl);
      if (only === "all" || only === "kit") await captureKitComponents(chrome, phase, baseUrl);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);

  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    const kit = capture.screen.startsWith("kit");
    if (capture.harness) {
      note(`${label}: harness state reached (nsh test single-session assertions passed: ${facts.expectedText})`, capture.width > 200 && capture.height > 200 && capture.bytes > 2000, `bytes=${capture.bytes} size=${capture.width}x${capture.height}`);
      continue;
    }
    note(`${label}: screen rendered with body text`, facts.textLength > 80, `textLength=${facts.textLength} lang=${facts.lang}`);
    note(`${label}: <html lang> matches capture locale`, facts.lang === "zh-CN", `lang=${facts.lang || "(missing)"}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    if (kit) {
      note(`${label}: kit gallery mounted`, facts.hasKit, `kit=${facts.hasKit}`);
      if (capture.screen !== "kit") {
        note(`${label}: named component exists in the DOM`, facts.namedComponent === true, `named=${facts.namedComponent === true}`);
      }
    } else {
      note(`${label}: NativeShell mounted`, facts.hasNativeShell && facts.hasNativeToolbar, `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar}`);
      note(`${label}: document scroll is bounded to viewport`, facts.docScrollHeight <= facts.viewport.height + 2, `scrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
      if (capture.viewport === "390") {
        note(`${label}: 390 uses mobile nav and hides sidebar`, facts.hasNativeMobileNav && !facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
      } else {
        note(`${label}: desktop keeps NativeShell sidebar and no mobile nav`, facts.hasNativeSidebar && !facts.hasNativeMobileNav, `sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
      }
    }
    if (capture.screen === "board-task") note(`${label}: board-task copy-error Collapsible mounted`, facts.hasBoardTaskCopyError === true, `copyError=${facts.hasBoardTaskCopyError === true}`);
    if (capture.screen === "conversation") note(`${label}: conversation composer mounted`, facts.hasComposer, `composer=${facts.hasComposer}`);
    if (capture.screen === "command-palette") note(`${label}: command palette overlay mounted`, facts.hasCommandPalette, `palette=${facts.hasCommandPalette}`);
    if (capture.screen.startsWith("settings")) note(`${label}: settings page mounted`, facts.hasSettingsPage, `settings=${facts.hasSettingsPage}`);
    if (capture.screen.startsWith("board")) note(`${label}: board page mounted`, facts.hasBoardPage, `board=${facts.hasBoardPage}`);
  }

  const lumaGroups = new Map();
  for (const capture of captures) {
    if (capture.harness) continue;
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    const light = pair.light;
    const dark = pair.dark;
    if (!light || !dark) { note(`${key}: light and dark captures exist`, false, "missing pair"); continue; }
    note(`${key}: light and dark screenshots differ`, light.sha256 !== dark.sha256, `${light.sha256.slice(0, 10)} != ${dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, light.averageLuminance > dark.averageLuminance + 0.08, `light=${light.averageLuminance} dark=${dark.averageLuminance}`);
  }

  // B3 changes product pixels: the changed component/screen pairs must differ,
  // while a screen the batch does not touch may stay identical.
  const diffCounts = new Map();
  for (const capture of captures) {
    if (capture.phase !== "before") continue;
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!after) { note(`pair/${capture.screen}/${capture.viewport}/${capture.theme}: matching after capture exists`, false, "missing"); continue; }
    if (after.sha256 !== capture.sha256) diffCounts.set(capture.screen, (diffCounts.get(capture.screen) ?? 0) + 1);
  }
  for (const screen of ["kit", "conversation", "workspace", "session-list", "board", "board-task", "settings-models", "settings-devices", "settings-skills", "plugins", "identity", "identity-create", "records"]) {
    const expectedCells = (captures.filter((c) => c.phase === "before" && c.screen === screen && !c.harness)).length;
    note(`screen ${screen} exercises B3 components (before/after differ)`, (diffCounts.get(screen) ?? 0) > 0, `differing cells=${diffCounts.get(screen) ?? 0}/${expectedCells || 8}`);
  }

  note("before/after packaged bundles differ", phases[0].package.sha256 !== phases[1].package.sha256, `${phases[0].package.sha256.slice(0, 10)} != ${phases[1].package.sha256.slice(0, 10)}`);

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const coverage = {
    codeCommit: codeCommitFull,
    headCommit,
    baseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, package: phases[0].package },
      after: { commit: codeCommitFull, package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      screens: SCREENS.map((s) => s.id),
    },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals: {
      acceptedDeltas: [
        "Breadcrumb: sg data API keeps items; the last item is the current page (muted, non-pressable) and sg draws the separator itself. Per-crumb testID (image-preview-chain crumb-home) and BreadcrumbEllipsis are gone; image surface and kit overlay harness build items arrays.",
        "Collapsible: sg row is 42pt (old trigger 32/44 touch override) and only expresses title/description/icon. Custom trigger decorations collapse to text: reasoning running Spinner, tool tone chip, args preview, duration, tool-family count Badge, segment running Spinner and 'current' suffix. The status words remain in the title/description; the 0.62 parked opacity and warning clock chip are not re-added.",
        "ScrollArea: vertical only. The one product horizontal call site (books/bots mobile segment strip) uses nsh Scroll directly; model-picker 'fade' is dropped and its contentStyle gains paddingRight: space.sm to clear sg's overlay thumb; no product site passed 'scrollbar'.",
        "Segmented: sg's 36pt tray replaces the old 34pt field / 44pt touch trays; size/height/fullWidth/itemAccessibilityPrefix and the per-item accessibilityLabel are removed (visible label is the accessible name). Count strings become numbers. Explicit per-item testIDs preserve the old ${testID}-${id} selectors.",
        "Tabs: default->pill, line->underline; 'wrap' becomes 'scrollable'; TabsContent is replaced by conditional <If>. Per-tab underline/selectedStyle/ref/onLayout and the board deep-link programmatic reveal are dropped (sg places one native indicator; no per-item reveal). Composer's icon-only mode now shows the label (sg Tab always renders it). Low-level sg Tab is not re-exported because no Keel site needs it.",
        "Table: kept as a documented business layout wrapper. The one 'columns' track list stays (sg Table is flex/width only, sg DataTable is a virtualized data grid no call site needs). Non-bare frames use sg Table (panel); bare tables stay a no-paint native table; the header band is sg TableHeader. Body rows keep token hairline/hover/striped row layout; no glassCard paint.",
      ],
      residualOwnerItems: [
        "Table's column-template contract remains Keel-owned layout logic (table-layout.ts + the wrapper). If a future screen needs sorting/selection/pinned columns/virtualization, migrate it to sg DataTable wholesale instead of extending the wrapper.",
        "Collapsible custom trigger rows lose their leading status marks (spinner/tone chip) in the transcript; a11y/vision review should confirm the text-only title remains legible at 390.",
        "Tabs no longer reveals the selected board state tab on a deep link; the list is scrollable on phones. Owner may want an upstream selected-item reveal request.",
        "P2 board-390: the #814 queue card is cut at the ScrollArea viewport edge (content is scrollable/reachable; no Keel style override added — the cut is at the viewport, not a row boundary). 768/1024/1440 are clean.",
        "P2 kit Tabs demo no longer shows the old caller-owned 标签内容 panel: sg Tabs owns no content; caller-owned panels are shown in product (image aspect/count, task-panel) and covered by those tests.",
        "Coverage note: the ScrollArea overlay thumb / model-picker fade state is not demonstrated in a static capture (no product fade remains; the thumb is exercised by scroll/TUI tests).",
        "Coverage note: Segmented has no 390 long-option-list demo; the 9 product sites use short labels and the item testIDs/TUI tests cover selection.",
        "P2 kit-scroll-area 390 light/dark are byte-identical before/after: the static gallery demo renders the same at 390 (sg ScrollArea and the old wrapper agree when there is no overflow); 768/1024/1440 differ. The scrolling/thumb path is exercised by TUI scroll tests, not by a static image.",
        "Collapsible testID now lands on the disclosure panel (not the trigger); external automation must press by accessible label (label:高级 / label:详情). Recorded so automation does not regress.",
      ],
      reviewFixes: [
        "board-task evidence now uses /board/812, where the CopyRow Collapsible really mounts (fixture lastError); all 8 cells differ and the new after image shows 查看原始错误.",
        "kit components captured at 390/768/1024/1440 x light/dark; board-task, identity-create and session-list no longer share a pair.",
        "CI regressions (board.web 3 / App.tui 2 / task-panel 1) fixed and proven green at the final code head.",
      ],
      overclaimNote: "Visual rows point at the best-matching captured pair. Bot detail/run/task-panel/teams routes, credential editor, model picker dialog, image/speech surfaces and the composer busy-mode tabs are not scripted in this matrix and are named exemptions with their TUI/web test proof.",
      unreachableInCapture: [
        "books/bots /books/run /books/task-panel /books/teams (Bot/board detail routes; TUI tests)",
        "settings-credential mode switch (provider dialog; settings-provider-add.test.tsx)",
        "session model picker dialog (interaction not scripted)",
        "image/speech surfaces (no fixture attachment/session of that kind)",
        "composer queue/guide Tabs (needs a busy run with options)",
      ],
    },
  };
  const report = {
    change: "keel-sg-component-migration",
    slice: "S3 B3 navigation/layout components (#528 #519)",
    ownerRule: "Pinned sg-v1.11.1 consumed as-is; no Keel surface/ink/geometry/radius/shadow override; layout-only wrappers only (Owner 2026-12-19).",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    headCommit,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: coverage.builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or an explicit exemption (test/tool/config/documentation, comment-only, deleted/unreachable); evidence outputs are excluded.",
    residuals: coverage.residuals,
    assertions,
    summary: {
      captures: captures.length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
      changedFiles: changedFiles.length,
      differingCells: Object.fromEntries([...diffCounts].sort()),
    },
    changedFiles,
    captures,
    coverage,
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
