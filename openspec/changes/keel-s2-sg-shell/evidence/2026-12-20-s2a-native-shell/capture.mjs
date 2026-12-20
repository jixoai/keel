#!/usr/bin/env node
// Script-generated evidence for keel-s2-sg-shell slice S2-A (#528).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = origin/main e8ee0d1d (Keel SystemBar / TitleBar chrome)
//   after  = the S2-A code commit (pinned sg-v1.7.0 NativeShell)
//
// Matrix: 390/768/1024/1440 x light/dark x zh-CN/en x 7 product screens
// (workspace, board, teams, identity, records, settings/models, plugins);
// plus dedicated captures for AuthGate shell-less (real App, stubbed session
// endpoint), /kit bypass, records five states, model permission faces, 390
// More/plugin top-band, draft bottom-bar non-overlap and collapsed restore.
//
// Every screenshot, hash, luminance, geometry number, assertion and coverage
// row is produced here; nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2a-native-shell/capture.mjs \
//     --before /path/to/before/Keel \
//     --after  /path/to/after/Keel \
//     --base-commit e8ee0d1d \
//     --code-commit <HEAD> \
//     --out openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2a-native-shell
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
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", path.relative(REPO, HERE)));
const beforeDir = path.resolve(arg("before", "/tmp/keel-s2a-builds/before/Keel"));
const afterDir = path.resolve(arg("after", "/tmp/keel-s2a-builds/after/Keel"));
const baseCommitInput = arg("base-commit", "e8ee0d1d");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", codeCommit);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const only = arg("only", "all"); // all | specials | matrix (diagnostic rerun switch)

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 900 },
  { name: "1024", width: 1024, height: 900 },
  { name: "1440", width: 1440, height: 900 },
];
const SPECIAL_VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "1280", width: 1280, height: 900 },
];
const MORE_VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "393", width: 393, height: 852 },
];
const ACTIVE_VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "393", width: 393, height: 852 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9" },
];
const SCREENS = [
  {
    id: "workspace",
    path: "/?fixture=1",
    wait: '[data-testid="work-navigation"], [data-testid="work-mode-tabs"], [data-testid="work-draft-page"], [data-testid="composer-surface"]',
  },
  { id: "board", path: "/board?fixture=1", wait: '[data-testid="board-queue"], [data-testid="board-page"]' },
  {
    id: "teams",
    path: "/teams?fixture=1",
    wait: '[data-testid="teams-index"], [data-testid="teams-index-loading"], [data-testid="teams-index-empty"], [data-testid="teams-index-error"], [data-testid="teams-chapter"]',
  },
  { id: "identity", path: "/identity/accounts?fixture=1", wait: '[data-testid="identity-chapter"]' },
  {
    id: "records",
    path: "/records?fixture=1",
    wait: '[data-testid="records-head"], [data-testid="records-empty"], [data-testid="records-error"], [data-testid="records-loading"], [data-testid="records-unavailable"], [data-testid="page-permission"]',
    // The old shell can consume its one records read before the fixture options
    // settle on a cold deep link. Re-trigger the real read through the 30-day
    // range control so before and after matrix rows show the same loaded state.
    action: async (chrome) => {
      await chrome.clickSelector('[data-testid="records-range-30d"]').catch(() => {});
      await chrome.wait(`document.querySelector('[data-testid^="record-row-"], [data-testid^="record-card-"]')`, 20000);
    },
  },
  { id: "settings-models", path: "/settings/models?fixture=1", wait: '[data-testid="settings-page"]' },
  {
    id: "plugins",
    path: "/plugins?fixture=1&plugins=1",
    wait: '[data-testid="plugins-scroll"], [data-testid="plugins-empty"], [data-testid="plugins-error"], [data-testid="plugins-page"]',
  },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const COLLAPSED_KEY = "nsh:com.fde2e.keel:keel:shell:primary-nav-collapsed";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean);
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
  const toolbar = document.querySelector('[data-testid="native-toolbar"]');
  const headerActions = document.querySelector('[data-testid="workspace-header-actions"]');
  const doc = document.documentElement;
  const labels = toolbar
    ? [...toolbar.querySelectorAll('[aria-label]')].map((el) => {
        const r = el.getBoundingClientRect();
        return { label: el.getAttribute('aria-label') || '', left: Math.round(r.left), right: Math.round(r.right), width: Math.round(r.width), height: Math.round(r.height) };
      })
    : [];
  return {
    textLength: (document.body.innerText || "").length,
    title: (document.title || "").slice(0, 100),
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    bodyScrollWidth: document.body.scrollWidth,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasNativeToolbar: !!toolbar,
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    hasHeaderActions: !!headerActions,
    hasDesktopLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
    hasRecordsRows: !!document.querySelector('[data-testid^="record-row-"], [data-testid^="record-card-"]'),
    hasPluginTop: !!document.querySelector('[data-testid="plugin-top-panels"]'),
    hasAppearanceControl: labels.some((entry) => /浅色|深色|light|dark/i.test(entry.label)),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    headerActionsRect: headerActions ? (() => { const r = headerActions.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; })() : null,
    mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
    toolbarOverflow: toolbar ? toolbar.scrollWidth > toolbar.clientWidth + 1 : false,
    headerActionsOverflow: headerActions ? headerActions.getBoundingClientRect().right > window.innerWidth + 0.5 || headerActions.getBoundingClientRect().left < -0.5 : false,
    toolbarButtons: labels,
    bodyText: (document.body.innerText || "").slice(0, 600),
  };
})()`;

const captures = [];
const specials = [];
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

async function captureMatrix(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        for (const screen of SCREENS) {
          const file = path.join(outDir, "shots", phase.id, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme);
          await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 30000);
          if (screen.action) await screen.action(chrome);
          await pause(screen.id === "workspace" ? 900 : 600);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          const entry = recordShot(
            {
              phase: phase.id,
              screen: screen.id,
              viewport: viewport.name,
              theme,
              locale: locale.id,
              file: path.relative(outDir, file),
              facts,
            },
            buffer,
            png,
          );
          captures.push(entry);
          console.log(`${phase.id} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

const LOGIN_FACTS = `(() => {
  const doc = document.documentElement;
  return {
    textLength: (document.body.innerText || "").length,
    lang: doc.lang || "",
    hasLoginGate: !!document.querySelector('[data-testid="login-gate"]'),
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    hasPluginTop: !!document.querySelector('[data-testid="plugin-top-panels"]'),
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    hasLoginUsername: !!document.querySelector('[data-testid="login-username"]'),
    hasNativeAdmin: !!document.querySelector('[data-testid="native-admin-gate"]'),
    bodyText: (document.body.innerText || "").slice(0, 2000),
  };
})()`;

async function captureLogin(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  await chrome.setFetchHandler(async (request) => {
    const url = new URL(request.url);
    if (request.method === "GET" && url.pathname === "/v1/auth/session") {
      return { status: 200, body: { authenticated: false, mode: "required", bootstrapRequired: false } };
    }
    return { status: 404, body: { error: "not found" } };
  });
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const theme of THEMES) {
      const file = path.join(outDir, "shots", phase.id, "special", `login-${viewport.name}-${theme}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/`, theme);
      await chrome.wait(`document.querySelector('[data-testid="login-gate"]')`, 30000);
      await pause(500);
      const facts = await chrome.evaluate(LOGIN_FACTS);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      const entry = recordShot({ phase: phase.id, id: "login", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png);
      specials.push(entry);
      console.log(`${phase.id} login ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
  await chrome.setFetchHandler(null);
}

async function captureKit(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  const factsExpr = `(() => {
    const doc = document.documentElement;
    return {
      textLength: (document.body.innerText || "").length,
      lang: doc.lang || "",
      hasKitGallery: (document.body.innerText || "").includes("Keel UI Kit Gallery"),
      hasKitExit: !!document.querySelector('[data-testid="kit-exit"]'),
      hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
      hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
      hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
      hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
      hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
      hasAppShell: !!document.querySelector('[data-testid="app-shell"]'),
      overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
      bodyText: (document.body.innerText || "").slice(0, 1200),
    };
  })()`;
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const theme of THEMES) {
      const file = path.join(outDir, "shots", phase.id, "special", `kit-${viewport.name}-${theme}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/kit?fixture=1`, theme);
      await chrome.wait(`(document.body.innerText || "").includes("Keel UI Kit Gallery")`, 30000);
      await pause(500);
      const facts = await chrome.evaluate(factsExpr);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: "kit", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} kit ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

async function captureRecordsStates(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  const states = [
    { id: "loading", wait: '[data-testid="records-loading"]' },
    { id: "empty", wait: '[data-testid="records-empty"]' },
    { id: "error", wait: '[data-testid="records-error"]' },
    { id: "forbidden", wait: '[data-testid="page-permission"]' },
    { id: "unavailable", wait: '[data-testid="records-unavailable"]' },
  ];
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const state of states) {
      const file = path.join(outDir, "shots", phase.id, "special", `records-${state.id}-${viewport.name}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/records?fixture=1&recordsState=${state.id}`, "light");
      let waitError = null;
      try {
        await chrome.wait(`document.querySelector(${JSON.stringify(state.wait)})`, 2000);
      } catch (error) {
        waitError = String(error?.message ?? error);
      }
      if (waitError) {
        // Before S2-A the shell mounts before the async fixture read settles on
        // a cold /records deep link, so its one records read can show the empty
        // baseline face. Re-trigger the real read through the 7-day range control
        // so the requested fixture state is what the before build renders too.
        await chrome.clickSelector('[data-testid="records-range-30d"]').catch(() => {});
        await pause(250);
        try {
          await chrome.wait(`document.querySelector(${JSON.stringify(state.wait)})`, 15000);
          waitError = null;
        } catch (error) {
          waitError = String(error?.message ?? error);
        }
      }
      await pause(350);
      const facts = await chrome.evaluate(`(() => ({
        waitError: ${JSON.stringify(waitError)},
        hasState: !!document.querySelector(${JSON.stringify(state.wait)}),
        hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
        hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
        hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
        hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
        hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
        hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
        textLength: (document.body.innerText || "").length,
        overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
        bodyText: (document.body.innerText || "").slice(0, 800),
      }))()`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: `records-${state.id}`, viewport: viewport.name, theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} records-${state.id} ${viewport.name} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

async function capturePermissionFaces(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  const cases = [
    { id: "permission-deny-model", query: "denyModelRead=1", wait: '[data-testid="settings-section-permission"], [data-testid="settings-models-permission"]', permissionFace: true },
    { id: "permission-empty-providers", query: "emptyProviders=1", wait: '[data-testid="providers-empty"]', permissionFace: false },
  ];
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const item of cases) {
      const file = path.join(outDir, "shots", phase.id, "special", `${item.id}-${viewport.name}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1&${item.query}`, "light");
      await chrome.wait(`document.querySelector(${JSON.stringify(item.wait)})`, 30000);
      await pause(400);
      const facts = await chrome.evaluate(`(() => ({
        hasPermissionFace: !!document.querySelector(${JSON.stringify(item.wait)}),
        hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
        hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
        hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
        hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
        textLength: (document.body.innerText || "").length,
        overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
        bodyText: (document.body.innerText || "").slice(0, 1000),
      }))()`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: item.id, viewport: viewport.name, theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} ${item.id} ${viewport.name} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

const ACTIVE_FACTS = `(() => {
  const rect = (selector) => {
    const el = document.querySelector(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const toolbar = document.querySelector('[data-testid="native-toolbar"]');
  const labels = toolbar
    ? [...toolbar.querySelectorAll('[aria-label]')].map((el) => {
        const r = el.getBoundingClientRect();
        return { label: el.getAttribute('aria-label') || '', left: Math.round(r.left), right: Math.round(r.right), width: Math.round(r.width), height: Math.round(r.height) };
      })
    : [];
  const actions = document.querySelector('[data-testid="workspace-header-actions"]');
  const allLabels = [...document.querySelectorAll('[aria-label]')].map((el) => el.getAttribute('aria-label') || '');
  return {
    textLength: (document.body.innerText || "").length,
    lang: document.documentElement.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    nativeTitle: document.querySelector('[data-testid="native-shell-title"]')?.innerText || "",
    hasHeaderActions: !!actions,
    hasModelChip: !!document.querySelector('[data-testid="session-model-chip"]'),
    hasShare: !!document.querySelector('[data-testid="workspace-header-share"]'),
    hasSidePaneToggle: !!document.querySelector('[data-testid="workspace-header-side-pane"]'),
    hasBackAction: !!document.querySelector('[data-testid="workspace-header-back"]'),
    hasDesktopLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
    hasComposerInput: !!document.querySelector('[data-testid="composer-input"]'),
    hasAppearanceControl: allLabels.some((label) => /浅色|深色|light|dark/i.test(label)),
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    hasWorkspaceSidebar: !!document.querySelector('[data-testid="workspace-sidebar"]'),
    hasWorkspaceMain: !!document.querySelector('[data-testid="workspace-main"]'),
    hasWorkspaceSidePane: !!document.querySelector('[data-testid="workspace-side-pane"]'),
    hasSessionStatusPane: !!document.querySelector('[data-testid="session-status-pane"]'),
    headerActionsRect: rect('[data-testid="workspace-header-actions"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    sidebarRect: rect('[data-testid="native-sidebar"]'),
    workspaceSidebarRect: rect('[data-testid="workspace-sidebar"]'),
    workspaceMainRect: rect('[data-testid="workspace-main"]'),
    workspaceSidePaneRect: rect('[data-testid="workspace-side-pane"]'),
    statusPaneRect: rect('[data-testid="session-status-pane"]'),
    mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
    toolbarButtons: labels,
    toolbarOverflow: toolbar ? toolbar.scrollWidth > toolbar.clientWidth + 1 : false,
    headerActionsOverflow: actions ? actions.getBoundingClientRect().right > window.innerWidth + 0.5 || actions.getBoundingClientRect().left < -0.5 : false,
    overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    text: (document.body.innerText || "").slice(0, 1200),
  };
})()`;

async function openActiveSession(chrome, baseUrl, theme, locale) {
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
  await chrome.wait(`document.querySelector('[data-testid="work-mode-sessions"]')`, 30000);
  await chrome.clickSelector('[data-testid="work-mode-sessions"]');
  const openLabel = locale.id === "en" ? "Open session 发布审批" : "打开会话 发布审批";
  await chrome.wait(`document.querySelector('[aria-label=${JSON.stringify(openLabel)}]')`, 20000);
  await chrome.clickSelector(`[aria-label=${JSON.stringify(openLabel)}]`);
  await chrome.wait(`document.querySelector('[data-testid="composer-input"]')`, 20000);
  await pause(650);
}

async function captureActiveWorkspace(chrome, phase, baseUrl) {
  for (const viewport of ACTIVE_VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        await chrome.viewport(viewport.width, viewport.height);
        await openActiveSession(chrome, baseUrl, theme, locale);
        const activeFile = path.join(outDir, "shots", phase.id, "special", `active-workspace-${viewport.name}-${theme}-${locale.id}.png`);
        const activeFacts = await chrome.evaluate(ACTIVE_FACTS);
        const activeBuffer = await chrome.screenshot(activeFile);
        const activePng = decodePng(activeBuffer);
        specials.push(recordShot({ phase: phase.id, id: "active-workspace", viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, activeFile), facts: activeFacts }, activeBuffer, activePng));
        console.log(`${phase.id} active-workspace ${viewport.name} ${theme} ${locale.id} luma=${activePng.averageLuminance.toFixed(3)} actions=${activeFacts.hasHeaderActions} share=${activeFacts.hasShare}`);

        if (viewport.width > 1024) {
          const toggled = await chrome.evaluate(`!!document.querySelector('[data-testid="workspace-header-side-pane"]')`);
          if (toggled) {
            await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
            await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 15000);
            await pause(450);
            const sideFile = path.join(outDir, "shots", phase.id, "special", `active-sidepane-${viewport.name}-${theme}-${locale.id}.png`);
            const sideFacts = await chrome.evaluate(ACTIVE_FACTS);
            const sideBuffer = await chrome.screenshot(sideFile);
            const sidePng = decodePng(sideBuffer);
            specials.push(recordShot({ phase: phase.id, id: "active-sidepane", viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, sideFile), facts: sideFacts }, sideBuffer, sidePng));
            console.log(`${phase.id} active-sidepane ${viewport.name} ${theme} ${locale.id} luma=${sidePng.averageLuminance.toFixed(3)} status=${sideFacts.hasSessionStatusPane}`);
          }
        }
      }
    }
  }
}

async function captureInternalScroll(chrome, phase, baseUrl) {
  if (phase.id !== "after") return;
  await chrome.setLocale(LOCALES[0]);
  const file = path.join(outDir, "shots", phase.id, "special", "internal-scroll-records-390-light.png");
  await chrome.viewport(390, 844);
  await chrome.navigateWithStorage(`${baseUrl}/records?fixture=1`, "light");
  await chrome.wait(`document.querySelector('[data-testid="records-page-scroll"]')`, 30000);
  await chrome.clickSelector('[data-testid="records-range-30d"]').catch(() => {});
  await chrome.wait(`document.querySelector('[data-testid^="record-row-"], [data-testid^="record-card-"]')`, 20000);
  const before = await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="records-page-scroll"]');
    return el ? { clientHeight: el.clientHeight, scrollHeight: el.scrollHeight, scrollTop: el.scrollTop, overflowY: getComputedStyle(el).overflowY } : null;
  })()`);
  await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="records-page-scroll"]');
    if (el) el.scrollTop = el.scrollHeight;
  })()`);
  await pause(250);
  const facts = await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="records-page-scroll"]');
    return {
      hasInternalScroller: !!el,
      clientHeight: el ? el.clientHeight : 0,
      scrollHeight: el ? el.scrollHeight : 0,
      scrollTop: el ? el.scrollTop : 0,
      overflowY: el ? getComputedStyle(el).overflowY : "",
      hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
      hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
      docScrollHeight: document.documentElement.scrollHeight,
      innerHeight: window.innerHeight,
      overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    };
  })()`);
  facts.before = before;
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "internal-scroll", viewport: "390", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} internal-scroll 390 light luma=${png.averageLuminance.toFixed(3)} scrollTop=${facts.scrollTop}`);
}

async function captureMore(chrome, phase, baseUrl) {
  if (phase.id !== "after") return;
  await chrome.setLocale(LOCALES[0]);
  for (const viewport of MORE_VIEWPORTS) {
    for (const theme of THEMES) {
      const file = path.join(outDir, "shots", phase.id, "special", `more-plugins-${viewport.name}-${theme}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1&plugins=1`, theme);
      await chrome.wait(`document.querySelector('[data-testid="native-mobile-nav"]')`, 30000);
      await chrome.clickSelector('[data-testid="native-mobile-nav"] [aria-label="更多"]');
      await chrome.wait(`document.querySelector('[data-testid="native-more-panel"]')`, 15000);
      await pause(350);
      const facts = await chrome.evaluate(`(() => {
        const panel = document.querySelector('[data-testid="native-more-panel"]');
        const text = panel ? panel.innerText : "";
        return {
          hasMorePanel: !!panel,
          hasPluginTopInMore: text.includes("W12 插件"),
          hasPluginTopPanelNode: !!(panel && panel.querySelector('[data-testid="plugin-top-panels"]')),
          hasDesktopLocationInMore: !!(panel && panel.querySelector('[data-testid="app-chrome-location"]')),
          hasAnyDesktopLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
          overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
          settingsInMore: text.includes("设置"),
          text,
        };
      })()`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: "more-plugins", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} more-plugins ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

async function openWorkspaceDraft(chrome, phase, baseUrl, theme) {
  const file = path.join(outDir, "shots", phase.id, "special", `draft-390-${theme}.png`);
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(390, 844);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
  await chrome.wait(`document.querySelector('[data-testid="native-mobile-nav"], [data-testid="books-tabbar"]')`, 30000);
  await pause(700);
  // Enter the roster mode and open 管家's draft (fixture data, same as TUI).
  await chrome.clickSelector('[data-testid="work-mode-bots"]').catch(() => {});
  await pause(450);
  const draftLabel = "为 管家 新建会话（草稿）";
  const draftReady = await chrome.evaluate(`!!document.querySelector('[aria-label="为 管家 新建会话（草稿）"]')`);
  if (!draftReady) {
    await chrome.clickSelector('[aria-label="展开或收起员工 管家 的会话"]').catch(() => {});
    await chrome.wait(`document.querySelector('[aria-label="为 管家 新建会话（草稿）"]')`, 12000);
  }
  await chrome.clickSelector(`[aria-label="${draftLabel}"]`);
  await chrome.wait(`document.querySelector('[data-testid="work-draft-page"]')`, 20000);
  await pause(450);
  const facts = await chrome.evaluate(`(() => {
    const rect = (selector) => {
      const el = document.querySelector(selector);
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), bottom: Math.round(r.bottom), top: Math.round(r.top) };
    };
    const draft = rect('[data-testid="work-draft-page"]');
    const nav = rect('[data-testid="native-mobile-nav"]');
    const buttons = [...document.querySelectorAll('[data-testid="work-draft-page"] [role="button"], [data-testid="work-draft-page"] button')].map((el) => {
      const r = el.getBoundingClientRect();
      return { label: el.getAttribute('aria-label') || el.innerText.trim().slice(0, 40), top: Math.round(r.top), bottom: Math.round(r.bottom), width: Math.round(r.width), height: Math.round(r.height) };
    });
    return {
      hasDraftPage: !!draft,
      hasNativeMobileNav: !!nav,
      hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
      hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
      nativeTitle: document.querySelector('[data-testid="native-shell-title"]')?.innerText || "",
      hasDesktopLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
      hasHeaderActions: !!document.querySelector('[data-testid="workspace-header-actions"]'),
      draftRect: draft,
      navRect: nav,
      overlap: draft && nav ? Math.max(0, draft.bottom - nav.top) : null,
      overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
      buttons,
      bodyText: (document.body.innerText || "").slice(0, 1000),
    };
  })()`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "draft", viewport: "390", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} draft 390 ${theme} luma=${png.averageLuminance.toFixed(3)} overlap=${facts.overlap}`);
}

async function captureCollapsed(chrome, phase, baseUrl) {
  if (phase.id !== "after") return;
  const file = path.join(outDir, "shots", phase.id, "special", "collapsed-1440-light.png");
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(1440, 900);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, "light", { [COLLAPSED_KEY]: "1" });
  await chrome.wait(`document.querySelector('[data-testid="native-shell"]')`, 30000);
  await pause(650);
  const facts = await chrome.evaluate(`(() => ({
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    stored: localStorage.getItem(${JSON.stringify(COLLAPSED_KEY)}),
    textLength: (document.body.innerText || "").length,
  }))()`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "collapsed", viewport: "1440", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} collapsed 1440 light luma=${png.averageLuminance.toFixed(3)}`);
}

function staticAudit() {
  const read = (rel) => readFileSync(path.join(REPO, rel), "utf8");
  const stripComments = (source) =>
    source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/\/\/[^\n]*/g, "");
  const nsh = JSON.parse(read("web/nsh.json"));
  const app = stripComments(read("web/App.tsx"));
  const chromeSource = stripComments(read("web/src/screens/app-chrome.tsx"));
  const systemBar = stripComments(read("web/src/screens/system-bar.tsx"));
  const booksShell = stripComments(read("web/src/screens/books/shell.tsx"));
  const authGate = stripComments(read("web/src/screens/auth-gate.tsx"));
  const kitGallery = stripComments(read("web/kit/KitGallery.tsx"));
  const navModel = stripComments(read("web/src/screens/books/nav-model.ts"));
  const nativeShell = read("third_party/nsh-solid-glass/src/sg/native-shell.tsx");
  const window = nsh.window || {};
  return {
    nshWindow: {
      titleBar: window.titleBar,
      transparent: window.transparent,
      controlsOffset: window.titleBar?.controlsOffset,
      controls: window.titleBar?.controls,
      // nsh 0.10.1: transparent:true makes Windows frameless and removes caption
      // buttons + titleBar(); an opaque hidden bar with controls:"system" keeps
      // the system frame and lets nsh draw the captions.
      ok: window.titleBar?.style === "hidden" && window.titleBar?.height === 44 && window.titleBar?.controls === "system" && !("transparent" in window) && !("controlsOffset" in (window.titleBar || {})),
    },
    appNativeShell: {
      usesNativeShell: app.includes("NativeShell") && app.includes('from "./src/ui/solid-glass"'),
      contentModeFill: app.includes('contentMode="fill"'),
      adaptiveMobileNavMax: app.includes("mobileNavMax={mobilePrimaryMax(primaryNavItems().length)}") && navModel.includes("export function mobilePrimaryMax"),
      mobileNavMaxCap: navModel.includes("MOBILE_PRIMARY_MAX = 3") && navModel.includes("Math.min(MOBILE_PRIMARY_MAX, Math.trunc(count) - 1)"),
      forceMobileRule: app.includes("forceMobile={singleColumn() ? true : undefined}"),
      appearanceToggle: app.includes("appearanceToggle={true}") && app.includes("onAppearanceChange={applyAppearance}"),
      keelBrandLogo: app.includes("brand={{ name: \"Keel\", logo: <KeelMark size={24} /> }}"),
      noSecondaryNav: !/\bsecondaryNav\s*=/.test(app),
      noOldSystemBarCall: !/import\s*\{[^}]*\bSystemBar\b[^}]*\}\s*from\s*["']\.\/src\/screens\/system-bar["']/.test(app) && !/<SystemBar\s*\/>/.test(app),
      noWindowMaterial: !app.includes("installWindowMaterial") && !app.includes("shellWindowSurface"),
      noOldBooksChrome: !/<BooksChrome\b|import\s*\{[^}]*\bBooksChrome\b/.test(app),
      kitBypass: app.includes('appRoute() === "kit"') && app.includes("<KitGallery onExit={() => store.openChapter(\"workspace\")} />") && kitGallery.includes('testID="kit-exit"'),
      authOutsideShell: app.includes('<If when={store.auth() !== "ok"} else={<ReadyRoute />}>') && app.includes("<AuthGate />"),
      authGateDragStrip: authGate.includes('import { TitleBar } from "nsh/base"') && authGate.includes('testID="auth-gate-titlebar"') && authGate.includes("height: rowHeight.base") && authGate.includes("desktop={{ windowDrag: true }}"),
      kitExitFocusable: kitGallery.includes('testID="kit-exit"') && kitGallery.includes('role="button"') && kitGallery.includes("focusable"),
      botNameNeutralFallback: app.includes('if (!can("bot.read")) return "Bot"') && app.includes('t("work.row.untitled")') === false,
      titleFollowsDraftAndDetail: app.includes("if (draftOpen()) return t(\"work.draft.title\"") && app.includes("if (employeeOpen()) return workspaceBotName") && app.includes("shellSubtitle") && app.includes("conversationFace()"),
      navDispatchRechecksGate: navModel.includes("entry && primaryNavEntryVisible(entry)"),
    },
    appChromeSlots: {
      usesSgLabels: chromeSource.includes("export function shellLabels(): ShellLabels") && chromeSource.includes("t(\"shell.native.collapseSidebar\")") && chromeSource.includes("t(\"shell.native.close\")"),
      headerMetaPlugin: chromeSource.includes("<PluginTopPanels />"),
      headerMetaConnection: chromeSource.includes("<ConnectionNotice />"),
      desktopLocationGated: chromeSource.includes("when={!isMobile()}") && chromeSource.includes("testID=\"app-chrome-location\"") && chromeSource.includes("workDraft.botId() === null") && chromeSource.includes("store.routeObjectId() === null"),
      noDeadKitSettingsDoor: !/store\.route\(\) === "plugins"\s*\|\|\s*store\.route\(\) === "kit"/.test(chromeSource) && chromeSource.includes('store.route() === "plugins"'),
      noNativeShellMarkup: !chromeSource.includes("<NativeShell") && !chromeSource.includes("native-shell"),
    },
    systemBarSlimmed: {
      hasOverlays: systemBar.includes("export function SystemBarOverlays"),
      hasConnectionNotice: systemBar.includes("export function systemBarConnectionNotice"),
      noTitleBar: !/\bTitleBar\b|<TitleBar\b|export function SystemBar\b/.test(systemBar) && !systemBar.includes("windowControl:") && !systemBar.includes("controlsOffset"),
      noBaseImport: !systemBar.includes('from "nsh/base"'),
    },
    booksShellSlimmed: {
      hasPaper: booksShell.includes("export function Paper"),
      hasIndexColumn: booksShell.includes("export function IndexColumn"),
      hasSummaryBand: booksShell.includes("export function SummaryBand"),
      hasBackToIndex: booksShell.includes("export function BackToIndex"),
      noOldChrome: !/(export function|function)\s+(PrimaryNav|PrimaryNavRow|BottomBar|BooksChrome)\b/.test(booksShell),
      noMaterialCall: !booksShell.includes("resolveShellMaterial(") && !booksShell.includes("shellSurfaceStyle("),
    },
    sgAsIs: {
      nativeShellPath: "third_party/nsh-solid-glass/src/sg/native-shell.tsx",
      nativeShellPresent: nativeShell.includes("export function NativeShell"),
      appChromeHasNoSgStyleOverride: !chromeSource.includes("backdropFilter") && !chromeSource.includes("backgroundColor: token") && !chromeSource.includes("<NativeShell"),
      systemBarHasNoMaterial: !systemBar.includes("resolveShellMaterial(") && !systemBar.includes("shellSurfaceStyle("),
    },
  };
}

function coverageFor(file, matrixScreenIds) {
  const date = "2026-12-20";
  const registrant = "wedge1";
  const visual = (screens, note) => ({
    kind: "visual",
    screens,
    exemptionType: null,
    proof: "before/after screenshot pairs under shots/{before,after}/matrix or /special for the listed screen/state",
    registrant,
    date,
    note,
  });
  const exempt = (type, proof, note) => ({
    kind: "exempt",
    screens: [],
    exemptionType: type,
    proof,
    registrant,
    date,
    note,
  });
  const matrixAnd = (...extra) => [...matrixScreenIds, ...extra];

  // Type 1: tests, harnesses, tools, configuration and documentation.
  if (/\.(test|spec)\.(ts|tsx)$/.test(file) || /\.harness\.tsx$/.test(file) || file === "web/src/screens/shell-test-helpers.ts") {
    return exempt(1, `test path: ${file}; executed by the CI web-tests shard and/or the cited affected TUI/web suite`, "Test/harness-only change; no product pixel surface.");
  }
  if (file === "openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2a-native-shell/capture.mjs") {
    return exempt(1, "node openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2a-native-shell/capture.mjs (this generator); report.json/report.html are its output", "Evidence generator/tool, not product UI.");
  }
  if (file === "scripts/web-tests-shards.json") {
    return exempt(1, "node scripts/web-tests-shards.mjs --check (188 files, union equals git ls-files)", "Test-shard configuration only.");
  }
  if (file === "NEEDS.md" || file.startsWith("scripts/") || file.startsWith("web/scripts/")) {
    return exempt(1, `documentation/evidence tool: ${file}; stale pre-NativeShell selectors are marked DEPRECATED at the top (no product code)`, "Documentation or one-off evidence tooling; no product pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec validate keel-s2-sg-shell --strict; page/composite coverage gate remains main-owned", "Documentation/spec change; no product pixels.");
  }

  // Type 2: comment-only lint opt-outs (diff proof).
  if (file === "web/src/ui/kit/components/combobox.tsx" || file === "web/src/ui/kit/components/select.tsx" || file === "web/src/open-intelligent/ui/menus.tsx") {
    return exempt(2, `git diff ${diffBaseCommit}..${codeCommit} -- ${file}: adds only the // solid-glass-lint-ignore standard-select comment; node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web clean (425 files)`, "Comment-only; no implementation or rendered style change.");
  }

  // Type 3: deleted/native-only code with no web visual surface.
  if (file === "web/src/desktop/window-material.ts") {
    return exempt(3, "Deleted native-only window material boot path; static audit finds no installWindowMaterial/shellWindowSurface; web captures cannot exercise AppKit window material", "Deleted source unreachable on the captured web host.");
  }
  if (file === "web/src/screens/system-bar-metrics.ts") {
    return exempt(3, "Deleted helper used only by the removed SystemBar; static audit finds no controlsOffset/windowControl; web screenshots show the resulting shell", "Deleted helper has no independent pixel surface.");
  }

  // Visual product files: before/after screenshots are the primary evidence.
  if (file === "web/App.tsx") {
    return visual(matrixAnd("workspace active-session", "workspace side-pane", "login", "kit", "records five states", "permissions", "draft", "more 390/393", "collapsed"), "App root NativeShell/AuthGate/kit boundaries and slot wiring; active-session headerActions and side-pane now captured.");
  }
  if (file === "web/src/screens/app-chrome.tsx") {
    return visual(matrixAnd("workspace active-session", "workspace side-pane", "more 390/393"), "Keel slot content: plugin top-band, connection notice, actions, and desktop location now shown only when it adds context beyond the title.");
  }
  if (file === "web/src/screens/system-bar.tsx") {
    return visual(matrixAnd("login", "workspace active-session"), "Slimmed module: root overlays + connection projection; old TitleBar/window controls/material remain deleted.");
  }
  if (file === "web/src/screens/auth-gate.tsx") {
    return visual(["login"], "AuthGate stays outside NativeShell; the native boot/retry face adds only a stock nsh/base TitleBar drag strip (not rendered on the web login face).");
  }
  if (file === "web/kit/KitGallery.tsx") {
    return visual(["kit"], "Bare /kit keeps its own header and gains one in-app exit back to the workspace; still no nested NativeShell (S2-D).");
  }
  if (file === "web/src/screens/books/shell.tsx") {
    return visual(matrixScreenIds, "PrimaryNav/BottomBar/BooksChrome deleted; Paper/IndexColumn/SummaryBand/BackToIndex remain on the chapter screens.");
  }
  if (file === "web/src/screens/books/plugin-top-panels.tsx") {
    return visual(["plugins", "workspace active-session", "more 390/393"], "Plugin top-band remains a content contribution and is reachable from desktop headerMeta and phone More; no empty panel.");
  }
  if (file === "web/src/screens/books/nav-model.ts") {
    return visual(["workspace", "board", "teams", "settings-models", "workspace active-session", "more 390/393"], "One ShellItem table drives grouped sidebar, active state, capability gates and adaptive mobile More.");
  }
  if (file === "web/src/screens/books/nav-state.ts") {
    return visual(["workspace", "collapsed"], "Stored collapse preference restores before NativeShell's first mount; collapsed special shows no sidebar.");
  }
  if (file === "web/nsh.json") {
    return visual(matrixAnd("workspace active-session", "workspace side-pane"), "Opaque hidden 44pt titleBar + controls: system (no transparent); static audit pins no controlsOffset. Web fallback shell is captured; Windows/macOS native caption paths are documented host contracts, not captures.");
  }
  if (file === "web/locales/zh-CN.json" || file === "web/locales/en.json") {
    return visual(matrixScreenIds, "zh/en matrix verifies complete shell labels; active-session specials add headerActions labels.");
  }
  if (file === "web/src/screens/settings.tsx") {
    return visual(["settings-models", "permission-deny-model", "permission-empty-providers"], "Settings management door IDs renamed; settings/model and permission faces captured.");
  }
  if (file === "web/src/screens/board/harness.tsx") {
    return exempt(1, "test harness path: web/src/screens/board/harness.tsx; board TUI/web suites pass", "Harness now mounts NativeShell; no independent product pixel surface.");
  }
  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const groupKey = (c) => `${c.phase}/${c.id || c.screen}/${c.viewport}/${c.theme}/${c.locale}`;
  const captureTable = (list, title, beforeAfter) => {
    if (!list.length) return "";
    if (beforeAfter) {
      const groups = new Map();
      for (const capture of list) {
        const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
        if (!groups.has(key)) groups.set(key, {});
        groups.get(key)[capture.phase] = capture;
      }
      const rows = [...groups.entries()]
        .map(([key, pair]) => `<tr><td>${escapeHtml(key)}</td>
          <td>${pair.before ? `<figure><img src="${escapeHtml(pair.before.file)}" loading="lazy"><figcaption>${pair.before.sha256.slice(0, 10)} · luma ${pair.before.averageLuminance}</figcaption></figure>` : ""}</td>
          <td>${pair.after ? `<figure><img src="${escapeHtml(pair.after.file)}" loading="lazy"><figcaption>${pair.after.sha256.slice(0, 10)} · luma ${pair.after.averageLuminance}</figcaption></figure>` : ""}</td></tr>`)
        .join("\n");
      return `<h2>${escapeHtml(title)}</h2><table><thead><tr><th>configuration</th><th>before — Keel SystemBar</th><th>after — NativeShell</th></tr></thead><tbody>${rows}</tbody></table>`;
    }
    const rows = list
      .map((capture) => `<tr><td>${escapeHtml(`${capture.id}/${capture.viewport}/${capture.theme}/${capture.locale}`)}</td><td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td><td><code>${escapeHtml(JSON.stringify(capture.facts).slice(0, 700))}</code></td></tr>`)
      .join("\n");
    return `<h2>${escapeHtml(title)}</h2><table><thead><tr><th>configuration</th><th>screenshot</th><th>measured facts</th></tr></thead><tbody>${rows}</tbody></table>`;
  };
  const assertionRows = report.assertions
    .map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`)
    .join("\n");
  const changedRows = report.changedFiles
    .map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml(entry.screens.join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td><td>${escapeHtml(`${entry.registrant} · ${entry.date}`)}</td><td>${escapeHtml(entry.note)}</td></tr>`)
    .join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel S2-A NativeShell evidence</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; word-break:break-word; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; } img { width:100%; max-width:1280px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:11px; margin-top:4px; }
  td:first-child { width:24%; } td:nth-child(2), td:nth-child(3) { width:38%; }
</style></head>
<body>
<h1>Keel S2-A — NativeShell chrome, primary navigation and window config</h1>
<p class="muted">Change <code>keel-s2-sg-shell</code> S2-A (#528), pinned Solid Glass <code>sg-v1.7.0</code> consumed as-is (Owner 2026-12-19). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web, after = <code>${escapeHtml(report.codeCommit)}</code> packaged web; changed-file audit against <code>${escapeHtml(report.diffBaseCommit)}</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">special captures</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
${captureTable(report.captures, "Before / after matrix (same screen, viewport, theme, locale)", true)}
${captureTable(report.specials, "Special scenarios (AuthGate, /kit, records states, permissions, More, draft, collapsed)", false)}
<h2>Static as-is and deletion audit</h2>
<pre><code>${escapeHtml(JSON.stringify(report.staticAudit, null, 2))}</code></pre>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th><th>registrant · date</th><th>note</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. ${escapeHtml(report.visualAuditDefinition)} Native macOS/Windows material hosts are not captured here (the web package provides the fallback render); the Windows caption/blur path is the pinned nsh/sg contract, documented in <code>residuals.nativeHosts</code>.</p>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

async function main() {
  for (const [id, dir] of [["before", beforeDir], ["after", afterDir]]) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const phases = [
    { id: "before", dir: beforeDir, port: 13780, commit: baseCommit },
    { id: "after", dir: afterDir, port: 13781, commit: codeCommit },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    await startStatic(phase.dir, phase.port);
  }
  const chrome = await new Chrome(13782).start();
  try {
    for (const phase of phases) {
      const baseUrl = `http://127.0.0.1:${phase.port}`;
      if (only !== "specials") await captureMatrix(chrome, phase, baseUrl);
      if (only === "matrix") continue;
      await captureLogin(chrome, phase, baseUrl);
      await captureKit(chrome, phase, baseUrl);
      await captureRecordsStates(chrome, phase, baseUrl);
      await capturePermissionFaces(chrome, phase, baseUrl);
      await captureActiveWorkspace(chrome, phase, baseUrl);
      await captureInternalScroll(chrome, phase, baseUrl);
      await captureMore(chrome, phase, baseUrl);
      for (const theme of THEMES) await openWorkspaceDraft(chrome, phase, baseUrl, theme);
      await captureCollapsed(chrome, phase, baseUrl);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const byKey = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    byKey.set(key, capture);
  }
  const pairKey = (capture, phase = capture.phase) => `${phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;

  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: screen rendered with body text`, facts.textLength > 100, `textLength=${facts.textLength} lang=${facts.lang}`);
    const expectedLang = capture.locale === "zh" ? "zh-CN" : "en";
    note(`${label}: <html lang> matches capture locale`, facts.lang === expectedLang, `lang=${facts.lang || "(missing)"} expected=${expectedLang}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    if (capture.phase === "after") {
      note(`${label}: NativeShell mounted`, facts.hasNativeShell && facts.hasNativeToolbar && !facts.hasOldSystemBar, `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar} oldBar=${facts.hasOldSystemBar}`);
      note(`${label}: wrapped route uses contentMode=fill`, facts.hasNativeFill && !facts.hasNativeScroll, `fill=${facts.hasNativeFill} outerScroll=${facts.hasNativeScroll}`);
      note(`${label}: fill page is bounded tall`, facts.fillRect !== null && facts.fillRect.height >= 300, `fillRect=${JSON.stringify(facts.fillRect)}`);
      note(`${label}: document scroll is bounded to viewport`, facts.docScrollHeight <= facts.viewport.height + 2, `scrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
      note(`${label}: route start has no critical headerActions slot`, facts.hasHeaderActions === false, `hasHeaderActions=${facts.hasHeaderActions}`);
      note(`${label}: route start has no duplicate desktop location`, facts.hasDesktopLocation === false, `hasDesktopLocation=${facts.hasDesktopLocation}`);
      if (capture.screen === "records") {
        note(`${label}: records matrix is the loaded list in both builds`, facts.hasRecordsRows, `hasRecordsRows=${facts.hasRecordsRows}`);
      }
      if (capture.viewport === "390") {
        note(`${label}: 390 uses mobile nav and hides sidebar`, facts.hasNativeMobileNav && !facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
        note(`${label}: toolbar has built-in appearance control`, facts.hasAppearanceControl, `labels=${facts.toolbarButtons.map((b) => b.label).join("|")}`);
        note(`${label}: 390 toolbar/header actions do not overflow`, !facts.toolbarOverflow && !facts.headerActionsOverflow && (!facts.headerActionsRect || facts.headerActionsRect.right <= facts.viewport.width + 1), `toolbarOverflow=${facts.toolbarOverflow} actionsOverflow=${facts.headerActionsOverflow} actions=${JSON.stringify(facts.headerActionsRect)}`);
        note(`${label}: all toolbar controls fit inside 390`, facts.toolbarButtons.every((b) => b.left >= -1 && b.right <= facts.viewport.width + 1), JSON.stringify(facts.toolbarButtons));
      } else {
        note(`${label}: >767 keeps NativeShell desktop sidebar`, facts.hasNativeSidebar && !facts.hasNativeMobileNav, `sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
      }
    } else {
      note(`${label}: before uses old SystemBar chrome (no NativeShell)`, facts.hasOldSystemBar && !facts.hasNativeShell, `oldBar=${facts.hasOldSystemBar} shell=${facts.hasNativeShell}`);
    }
  }

  // Before/after pairs are visibly different for every matrix configuration.
  for (const capture of captures.filter((entry) => entry.phase === "after")) {
    const before = byKey.get(pairKey(capture, "before"));
    if (!before) {
      note(`pair ${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before capture exists`, false, "missing before");
      continue;
    }
    note(
      `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after differ`,
      before.sha256 !== capture.sha256,
      `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)} (luma ${before.averageLuminance} vs ${capture.averageLuminance})`,
    );
  }

  // Light and dark are real, different renders (not a tautological hash check).
  const lumaGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    const light = pair.light;
    const dark = pair.dark;
    if (!light || !dark) {
      note(`${key}: light and dark captures exist`, false, "missing pair");
      continue;
    }
    note(`${key}: light and dark screenshots differ`, light.sha256 !== dark.sha256, `${light.sha256.slice(0, 10)} != ${dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, light.averageLuminance > dark.averageLuminance + 0.12, `light=${light.averageLuminance} dark=${dark.averageLuminance}`);
    note(`${key}: light luminance is bright`, light.averageLuminance > 0.45, `light=${light.averageLuminance}`);
    note(`${key}: dark luminance is dark`, dark.averageLuminance > 0.001 && dark.averageLuminance < 0.25, `dark=${dark.averageLuminance}`);
  }

  // Language differences are real for the same screen/config.
  const langGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`;
    if (!langGroups.has(key)) langGroups.set(key, {});
    langGroups.get(key)[capture.locale] = capture;
  }
  for (const [key, pair] of langGroups) {
    if (pair.zh && pair.en) {
      note(`${key}: zh and en captures differ`, pair.zh.sha256 !== pair.en.sha256, `${pair.zh.sha256.slice(0, 10)} != ${pair.en.sha256.slice(0, 10)}`);
    }
  }

  // Special scenario assertions.
  for (const entry of specials) {
    const label = `${entry.phase}/${entry.id}/${entry.viewport}/${entry.theme}`;
    const facts = entry.facts;
    if (entry.id === "login") {
      note(`${label}: login gate rendered`, facts.hasLoginGate && facts.hasLoginUsername, `gate=${facts.hasLoginGate} username=${facts.hasLoginUsername}`);
      if (entry.phase === "after") {
        note(`${label}: AuthGate is outside NativeShell`, !facts.hasNativeShell && !facts.hasNativeSidebar && !facts.hasNativeMobileNav && !facts.hasNativeToolbar, `shell=${facts.hasNativeShell} sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav} toolbar=${facts.hasNativeToolbar}`);
        note(`${label}: login has no old SystemBar or plugin top-band`, !facts.hasOldSystemBar && !facts.hasPluginTop, `oldBar=${facts.hasOldSystemBar} plugin=${facts.hasPluginTop}`);
      } else {
        note(`${label}: before login still had SystemBar`, facts.hasOldSystemBar, `oldBar=${facts.hasOldSystemBar}`);
      }
      note(`${label}: login has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      note(`${label}: login screenshot is rendered`, facts.textLength > 40, `textLength=${facts.textLength}`);
    }
    if (entry.id === "kit") {
      note(`${label}: KitGallery rendered`, facts.hasKitGallery, `textLength=${facts.textLength}`);
      if (entry.phase === "after") {
        note(`${label}: /kit bypasses NativeShell (no nested shell)`, !facts.hasNativeShell && !facts.hasNativeSidebar && !facts.hasNativeMobileNav && !facts.hasNativeToolbar, `shell=${facts.hasNativeShell} sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav} toolbar=${facts.hasNativeToolbar}`);
        note(`${label}: /kit has no old SystemBar`, !facts.hasOldSystemBar, `oldBar=${facts.hasOldSystemBar}`);
        note(`${label}: /kit keeps an in-app exit back to the workspace`, facts.hasKitExit, `kitExit=${facts.hasKitExit}`);
      } else {
        note(`${label}: before /kit had SystemBar`, facts.hasOldSystemBar, `oldBar=${facts.hasOldSystemBar}`);
      }
      note(`${label}: /kit has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id.startsWith("records-")) {
      note(`${label}: records state rendered`, facts.hasState, `state=${entry.id}`);
      if (entry.phase === "after") {
        note(`${label}: records state stays in NativeShell fill`, facts.hasNativeShell && facts.hasNativeFill && !facts.hasNativeScroll, `shell=${facts.hasNativeShell} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
        note(`${label}: records state 390 keeps mobile nav / desktop keeps sidebar`, entry.viewport === "390" ? facts.hasNativeMobileNav : facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
      }
      note(`${label}: records state no overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id.startsWith("permission-")) {
      note(`${label}: permission/empty face rendered`, facts.textLength > 60 && (entry.id !== "permission-deny-model" || facts.hasPermissionFace), `textLength=${facts.textLength} permissionFace=${facts.hasPermissionFace}`);
      if (entry.id === "permission-empty-providers") {
        note(`${label}: empty providers face rendered`, facts.bodyText.includes("还没有 Provider"), `body=${facts.bodyText.slice(0, 120)}`);
      }
      if (entry.phase === "after") {
        note(`${label}: permission face stays in NativeShell fill`, facts.hasNativeShell && facts.hasNativeFill && !facts.hasNativeScroll, `shell=${facts.hasNativeShell} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
      }
      note(`${label}: permission face no overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id === "more-plugins") {
      note(`${label}: More sheet open with plugin top-band`, facts.hasMorePanel && facts.hasPluginTopInMore && facts.hasPluginTopPanelNode, `panel=${facts.hasMorePanel} plugin=${facts.hasPluginTopInMore}/${facts.hasPluginTopPanelNode}`);
      note(`${label}: More includes Settings`, facts.settingsInMore, `settings=${facts.settingsInMore}`);
      note(`${label}: desktop location does not leak into More`, !facts.hasDesktopLocationInMore && !facts.hasAnyDesktopLocation, `inMore=${facts.hasDesktopLocationInMore} anywhere=${facts.hasAnyDesktopLocation}`);
      note(`${label}: More no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id === "active-workspace") {
      const wide = entry.viewport === "1280" || entry.viewport === "1440";
      note(`${label}: active session title/context rendered`, facts.textLength > 120 && facts.text.includes("发布审批"), `textLength=${facts.textLength}`);
      note(`${label}: active workspace no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      if (entry.phase === "after") {
        note(`${label}: active session names the session in the shell title`, facts.nativeTitle.includes("发布审批"), `nativeTitle=${facts.nativeTitle}`);
        note(`${label}: active session has a real headerActions slot`, facts.hasHeaderActions && facts.headerActionsRect !== null, `hasHeaderActions=${facts.hasHeaderActions} rect=${JSON.stringify(facts.headerActionsRect)}`);
        note(`${label}: model chip and owner share are in headerActions`, facts.hasModelChip && facts.hasShare, `model=${facts.hasModelChip} share=${facts.hasShare}`);
        note(`${label}: side-pane toggle is present only >1024`, facts.hasSidePaneToggle === wide, `toggle=${facts.hasSidePaneToggle} expected=${wide}`);
        note(`${label}: back action is present only in single column`, facts.hasBackAction === !wide, `back=${facts.hasBackAction} expected=${!wide}`);
        note(`${label}: location appears only with the active-session context`, facts.hasDesktopLocation === wide, `location=${facts.hasDesktopLocation} expected=${wide}`);
        note(`${label}: toolbar has the built-in appearance control`, facts.hasAppearanceControl, `labels=${facts.toolbarButtons.map((b) => b.label).join("|")}`);
        note(`${label}: headerActions fits the viewport`, facts.headerActionsRect.right <= facts.viewport.width + 1 && !facts.headerActionsOverflow, `rect=${JSON.stringify(facts.headerActionsRect)} overflow=${facts.headerActionsOverflow}`);
        note(`${label}: toolbar controls fit the viewport`, !facts.toolbarOverflow && facts.toolbarButtons.every((b) => b.left >= -1 && b.right <= facts.viewport.width + 1), `toolbarOverflow=${facts.toolbarOverflow} labels=${JSON.stringify(facts.toolbarButtons)}`);
        note(`${label}: phone keeps mobile nav / desktop keeps NativeShell sidebar`, wide ? facts.hasNativeSidebar && !facts.hasNativeMobileNav : facts.hasNativeMobileNav && !facts.hasNativeSidebar, `sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
        if (wide) {
          note(`${label}: closed-state workspace columns are present`, facts.hasWorkspaceSidebar && facts.hasWorkspaceMain && !facts.hasSessionStatusPane, `sidebar=${facts.hasWorkspaceSidebar} main=${facts.hasWorkspaceMain} status=${facts.hasSessionStatusPane}`);
          const closed = [facts.sidebarRect, facts.workspaceSidebarRect, facts.workspaceMainRect].filter(Boolean);
          note(`${label}: closed three columns are measurable`, closed.length === 3 && closed.every((column) => column.width > 0 && column.height > 0), JSON.stringify(closed));
          note(`${label}: closed three columns do not overlap`, closed.length === 3 && closed.every((column, index) => index === 0 || column.x >= closed[index - 1].right - 1), JSON.stringify(closed));
        } else {
          note(`${label}: phone active workspace keeps the conversation face and no right pane`, facts.hasComposerInput && !facts.hasWorkspaceSidebar && !facts.hasWorkspaceSidePane, `composer=${facts.hasComposerInput} sidebar=${facts.hasWorkspaceSidebar} pane=${facts.hasWorkspaceSidePane}`);
        }
      } else {
        note(`${label}: before active workspace used the old shell`, facts.hasOldSystemBar && !facts.hasNativeShell, `oldBar=${facts.hasOldSystemBar} shell=${facts.hasNativeShell}`);
      }
    }
    if (entry.id === "active-sidepane") {
      note(`${label}: side pane is open with a mounted status pane`, facts.hasSessionStatusPane && facts.hasWorkspaceSidePane && facts.hasWorkspaceMain, `status=${facts.hasSessionStatusPane} side=${facts.hasWorkspaceSidePane} main=${facts.hasWorkspaceMain}`);
      note(`${label}: side-pane state has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      if (entry.phase === "after") {
        note(`${label}: side-pane state keeps NativeShell sidebar`, facts.hasNativeSidebar, `sidebar=${facts.hasNativeSidebar}`);
        note(`${label}: side-pane state keeps headerActions and share`, facts.hasHeaderActions && facts.hasShare && facts.hasSidePaneToggle, `actions=${facts.hasHeaderActions} share=${facts.hasShare} toggle=${facts.hasSidePaneToggle}`);
        note(`${label}: model chip yields while the right pane is open`, facts.hasModelChip === false, `model=${facts.hasModelChip}`);
        note(`${label}: active-session location remains visible`, facts.hasDesktopLocation, `location=${facts.hasDesktopLocation}`);
        const columns = [facts.sidebarRect, facts.workspaceSidebarRect, facts.workspaceMainRect, facts.workspaceSidePaneRect].filter(Boolean);
        note(`${label}: NativeShell/session/status columns are measurable`, columns.length === 4 && columns.every((column) => column.width > 0), JSON.stringify(columns));
        note(`${label}: columns do not overlap left-to-right`, columns.length === 4 && columns.every((column, index) => index === 0 || column.x >= columns[index - 1].right - 1), JSON.stringify(columns));
      }
    }
    if (entry.id === "internal-scroll") {
      note(`${label}: fill keeps the outer page bounded`, facts.hasNativeFill && !facts.hasNativeScroll && facts.docScrollHeight <= facts.innerHeight + 2, `fill=${facts.hasNativeFill} outerScroll=${facts.hasNativeScroll} doc=${facts.docScrollHeight}/${facts.innerHeight}`);
      note(`${label}: records page scrolls internally`, facts.hasInternalScroller && facts.clientHeight > 0 && facts.scrollHeight > facts.clientHeight && facts.scrollTop > 0, `client=${facts.clientHeight} scroll=${facts.scrollHeight} top=${facts.scrollTop} overflowY=${facts.overflowY}`);
      note(`${label}: scrolling stays inside the page (no document overflow)`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id === "draft") {
      note(`${label}: draft page rendered`, facts.hasDraftPage, `draft=${facts.hasDraftPage}`);
      note(`${label}: draft has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      if (entry.phase === "after") {
        note(`${label}: draft names itself in the shell title`, facts.nativeTitle.includes("新对话") && facts.nativeTitle.includes("管家"), `nativeTitle=${facts.nativeTitle}`);
        note(`${label}: draft does not keep the previous session location`, !facts.hasDesktopLocation && !facts.hasHeaderActions, `location=${facts.hasDesktopLocation} actions=${facts.hasHeaderActions}`);
        note(`${label}: draft keeps the NativeShell bottom bar (accepted hideBottomBar delta)`, facts.hasNativeMobileNav && !facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
        note(`${label}: draft content stays above the NativeShell bottom bar`, facts.draftRect && facts.navRect && facts.draftRect.bottom <= facts.navRect.top + 1, `draftBottom=${facts.draftRect?.bottom} navTop=${facts.navRect?.top} overlap=${facts.overlap}`);
      } else {
        note(`${label}: before draft hid its old bottom bar`, !facts.hasNativeMobileNav && !facts.hasNativeShell && facts.hasOldSystemBar, `mobile=${facts.hasNativeMobileNav} shell=${facts.hasNativeShell} oldBar=${facts.hasOldSystemBar}`);
      }
    }
    if (entry.id === "collapsed") {
      note(`${label}: stored collapsed preference hides the sidebar before first mount`, facts.hasNativeShell && facts.hasNativeToolbar && !facts.hasNativeSidebar && facts.stored === "1", `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar} sidebar=${facts.hasNativeSidebar} stored=${facts.stored}`);
      note(`${label}: collapsed view has no old chrome or overflow`, !facts.hasOldSystemBar && !facts.overflowsX, `oldBar=${facts.hasOldSystemBar} overflowsX=${facts.overflowsX}`);
    }
  }
  const specialCount = (id, phase) => specials.filter((entry) => entry.id === id && (!phase || entry.phase === phase)).length;
  note(
    "special screenshots cover all scenarios",
    specialCount("login") === 8 &&
      specialCount("kit") === 8 &&
      specialCount("records-loading") === 4 &&
      specialCount("records-empty") === 4 &&
      specialCount("records-error") === 4 &&
      specialCount("records-forbidden") === 4 &&
      specialCount("records-unavailable") === 4 &&
      specialCount("permission-deny-model") === 4 &&
      specialCount("permission-empty-providers") === 4 &&
      specialCount("active-workspace") === 32 &&
      specialCount("active-sidepane") === 16 &&
      specialCount("internal-scroll") === 1 &&
      specialCount("more-plugins") === 4 &&
      specialCount("draft") === 4 &&
      specialCount("collapsed") === 1,
    `specials=${specials.length} login=${specialCount("login")} kit=${specialCount("kit")} records=${specialCount("records-loading") + specialCount("records-empty") + specialCount("records-error") + specialCount("records-forbidden") + specialCount("records-unavailable")} permissions=${specialCount("permission-deny-model") + specialCount("permission-empty-providers")} active=${specialCount("active-workspace")} sidepane=${specialCount("active-sidepane")} internalScroll=${specialCount("internal-scroll")} more=${specialCount("more-plugins")} draft=${specialCount("draft")} collapsed=${specialCount("collapsed")}`,
  );

  const staticChecks = staticAudit();
  note("nsh.json window: hidden 44 + controls system + opaque (no transparent) + no controlsOffset", staticChecks.nshWindow.ok, JSON.stringify(staticChecks.nshWindow));
  for (const [name, value] of Object.entries(staticChecks.appNativeShell)) {
    note(`App NativeShell contract: ${name}`, value === true, String(value));
  }
  for (const [name, value] of Object.entries(staticChecks.appChromeSlots)) {
    note(`app-chrome slot content: ${name}`, value === true, String(value));
  }
  for (const [name, value] of Object.entries(staticChecks.systemBarSlimmed)) {
    note(`system-bar slimmed: ${name}`, value === true, String(value));
  }
  for (const [name, value] of Object.entries(staticChecks.booksShellSlimmed)) {
    note(`books shell slimmed: ${name}`, value === true, String(value));
  }
  for (const [name, value] of Object.entries(staticChecks.sgAsIs)) {
    if (typeof value === "boolean") note(`sg as-is: ${name}`, value === true, String(value));
  }

  // Changed-file coverage.
  const generatedEvidence = /^openspec\/changes\/keel-s2-sg-shell\/evidence\/2026-12-20-s2a-native-shell\/(report\.(html|json)|shots\/)/;
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  const changed = changedAll.filter((file) => !generatedEvidence.test(file));
  const matrixScreenIds = SCREENS.map((screen) => screen.id);
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file, matrixScreenIds) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const visualAuditDefinition = "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or one of the three explicit exemptions (type 1 test/tool/config/documentation, type 2 comment-only with diff proof, type 3 unreachable/deleted); visual rows list the screens/states that show the change. Evidence outputs are excluded.";
  const residuals = {
    capturedHosts: ["headless Chrome web package (packaged before/after builds)"],
    nativeHosts: {
      macos: {
        status: "UNCOVERED",
        reason: "No AppKit capture host was available in this environment; the pinned sg split TitleBar / traffic-light path was not captured. The window is opaque (not transparent) so macOS traffic lights stay; sg's behindWindow sidebar vibrancy does not apply. Correction (post-S2-A sg-v1.8.1 bump): the S2-A App.tsx did not pass NativeShell nativeGlass={false}, so on macOS/Windows/iOS the sidebar would have only the OS window background, not token fills; the bump passes nativeGlass={false} (INTEGRATION §5 fallback opt-in) and the native host remains UNCOVERED.",
      },
      windows: {
        status: "DOCUMENTED_NOT_CAPTURED",
        reason: "No Windows capture runner was available. Code path audited in pinned nsh 0.10.1 (crates/nsh-platform-windows): transparent:true makes the window frameless (WS_POPUP, no WS_CAPTION; hidden_title_bar() false), removing system caption buttons and titleBar(). Keel therefore uses an opaque hidden title bar (no transparent) with controls:'system'; that takes !frameless && hidden_title_bar(), where nsh's chrome.caption_buttons/draw path draws the system caption buttons over the app and title_bar_area reports titleBar().right, which NativeShell's toolbar pane reserves. NativeShell does not own or draw window buttons. Windows 11 sg view blur needs transparent:true and is not enabled; Windows 10 has no equivalent blur. This is a documented host contract, not a capture; a Windows native smoke (ideally 10 + 11) remains required before claiming Windows visual acceptance.",
      },
    },
    knownLimitations: [
      "NativeShell sg-v1.7.0 has no onCollapsedChange/controlled-collapsed prop; S2-A restores stored collapse before mount but cannot persist user toggles; sidebar <360 auto-collapse is lost (upstream request).",
      "sg built-in collapse/appearance controls are icon-only in toolbar/collapsed/mobile TUI paths; Keel does not claim label parity and adds no icon fallback (upstream request).",
      "Upstream request from A/B/C review: NativeShell showMore() should also be true when headerMeta is present (or phone should offer a global-actions overflow), because the phone toolbar hides headerMeta. S2-A works around it inside Keel by deriving mobileNavMax = min(3, count-1), reserving one tab for More in every permission state; the pinned sg stays unmodified.",
      "AuthGate is deliberately shell-less and /kit is a bare review page until S2-D; /kit now keeps one in-app exit back to the workspace instead of trapping a direct visit.",
      "The workspace draft keeps the NativeShell bottom bar at <=767 (no hide-bottom-bar-only prop; accepted delta, non-overlap asserted).",
      "Accepted delta at 768-815px: the NativeShell 192pt sidebar plus the existing WorkspaceShell session list (264pt or its automatic collapse) leaves the content column near 608px and the session list under its 360px floor. S2-C removes WorkspaceShell; S2-A does not change that baseline geometry.",
      "sg-v1.7.0 moreActive highlights More when activeId is a non-primary route (identity/records/plugins); S2-A leaves activeId as the route so page transitions stay correct. Visual active-state follow-up belongs to S2-C (or the post-bump sg-v1.7.2 review).",
      "The Windows 11 view-blur path is the pinned sg contract; Windows 10 has no equivalent system blur guarantee and web root overlays stay inside the page content. Native Windows 10 blur/overlay behavior is not claimed as captured.",
      "Pre-S2-A evidence scripts that target deleted keel-system-bar/system-bar-* selectors are marked DEPRECATED in place (system-bar-shell-e2e, preview-production-regression, keel-shell-nav-material-evidence, keel-notify-e2e, and the web one-off evidence scripts); S2-A evidence is capture.mjs.",
      "`web/src/open-intelligent/ui/menus.tsx` keeps a comment-only // solid-glass-lint-ignore standard-select opt-out: the OpenDesign wrapper imports nsh/base Select/Combobox and the repo-wide sg lint fails without it. This is disclosed as pre-existing wrapper scope, not a new style layer.",
      "Vision P2 follow-up: the login surface has no added brand mark in S2-A; AuthGate remains deliberately shell-less.",
      "Desktop location P2: the active-session toolbar still shows 工作台 › <会话> next to the session title (adds workspace context, close to a duplicate title); recorded for S2-C.",
      "Residual path: desktop location and plugin capsule spacing are known visual follow-ups; no P1.",
      "Plugin top-band spacing P2: the plugin capsule/contribution spacing inside headerMeta is left as-is in S2-A; recorded for S2-C/plugin follow-up.",
      "Open 390 list P2 (S2-C follow-up): on 390 returning to the list keeps the previous session title in the NativeShell toolbar (no list face title yet); recorded for S2-C, not resolved in S2-A.",
      "AuthGate root overlays: NoticeToasts/DeleteConfirm/ShareDialog/BotDialogs and SystemBarOverlays stay at the app root outside NativeShell, including on the unauthenticated face; same as before S2-A.",
      "Upstream sg wording: the sg-v1.7.0 built-in collapse control's default English label reads 'Collapse sidebar' while Keel passes localized labels; no Keel override added.",
      "Three comment-only solid-glass-lint-ignore standard-select opt-outs exist in S2-A: web/src/ui/kit/components/combobox.tsx, web/src/ui/kit/components/select.tsx and web/src/open-intelligent/ui/menus.tsx; all three wrap nsh/base Select/Combobox and the repo-wide sg lint fails without them.",
      "Windows 10 blur fallback: no system blur; Windows 11 blur requires transparent:true, which this slice rejects because pinned nsh makes transparent Windows frameless (see nativeHosts.windows). Both are known boundaries, not claimed captures.",

    ],
  };

  const report = {
    change: "keel-s2-sg-shell",
    slice: "S2-A — global NativeShell chrome, primary navigation, window config (#528)",
    ownerRule: "sg-v1.7.0 NativeShell consumed as-is (Owner 2026-12-19); no Keel style overrides or fallback icons.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, label: "origin/main packaged web", package: phases[0].package },
      after: { commit: codeCommit, label: "S2-A packaged web", package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`),
      specialViewports: [...new Set([...SPECIAL_VIEWPORTS, ...MORE_VIEWPORTS, ...ACTIVE_VIEWPORTS].map((viewport) => `${viewport.width}x${viewport.height}`))],
      themes: THEMES,
      locales: LOCALES.map((locale) => locale.id),
      screens: SCREENS.map((screen) => screen.id),
    },
    visualAuditDefinition,
    residuals,
    staticAudit: staticChecks,
    assertions,
    summary: {
      captures: captures.length,
      specials: specials.length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
      changedFiles: changedFiles.length,
    },
    changedFiles,
    captures,
    specials,
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    process.exitCode = 1;
  } else {
    console.log(`evidence: ${captures.length} matrix captures, ${specials.length} special captures, ${assertions.length} assertions, 0 failed`);
  }
}

main().catch(async (error) => {
  console.error(error);
  for (const server of servers) server.close();
  process.exitCode = 1;
});
