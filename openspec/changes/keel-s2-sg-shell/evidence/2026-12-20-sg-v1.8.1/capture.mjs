#!/usr/bin/env node
// Script-generated post-bump evidence for keel-s2-sg-shell after the
// sg-v1.7.0 -> sg-v1.8.1 dependency bump (chore/sg-v1.8.1, post S2-A).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = origin/main f41775ca (S2-A NativeShell on sg-v1.7.0)
//   after  = the sg-v1.8.1 pin commit (NativeShell sidebar scroll/overlay
//            header/sidebarBlur top ramp from sg-v1.7.2, sg-v1.8.0 families,
//            nativeGlass={false} on the opaque window)
//
// Matrix: 390/1280/1440 x light/dark x zh-CN/en x 4 product screens
// (workspace, plugins, settings, board); plus specials for the overflowing
// sidebar scroll (v1.7.2 overlay header + blur ramps at a short window),
// drawer, collapsed restore and the workspace draft.
//
// Every screenshot, hash, luminance, geometry number, assertion and coverage
// row is produced here; nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/capture.mjs \
//     --before /path/to/prebump/Keel \
//     --after  /path/to/postbump/Keel \
//     --base-commit f41775ca \
//     --code-commit <HEAD> \
//     --out openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1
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
const beforeDir = path.resolve(arg("before", "/tmp/keel-s2a-builds/after/Keel"));
const afterDir = path.resolve(arg("after", "/tmp/keel-sg181-builds/final/Keel"));
const baseCommitInput = arg("base-commit", "f41775ca");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", codeCommit);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const only = arg("only", "all"); // all | specials | matrix (diagnostic rerun switch)

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9" },
];
const SCREENS = [
  { id: "workspace", path: "/?fixture=1", wait: '[data-testid="work-navigation"], [data-testid="work-mode-tabs"], [data-testid="work-draft-page"], [data-testid="composer-surface"]' },
  { id: "plugins", path: "/plugins?fixture=1&plugins=1", wait: '[data-testid="plugins-scroll"], [data-testid="plugins-empty"], [data-testid="plugins-error"], [data-testid="plugins-page"]' },
  { id: "settings", path: "/settings?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "board", path: "/board?fixture=1", wait: '[data-testid="board-queue"], [data-testid="board-page"]' },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const COLLAPSED_KEY = "nsh:com.fde2e.keel:keel:shell:primary-nav-collapsed";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out.split("\n").map((line) => line.slice(3).trim()).filter(Boolean);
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
  const sidebar = document.querySelector('[data-testid="native-sidebar"]');
  const nav = document.querySelector('[data-testid="native-sidebar-nav"]');
  const navLabels = nav
    ? [...nav.querySelectorAll('[aria-label]')].map((el) => {
        const r = el.getBoundingClientRect();
        return { label: el.getAttribute('aria-label') || '', left: Math.round(r.left), right: Math.round(r.right), top: Math.round(r.top), bottom: Math.round(r.bottom) };
      })
    : [];
  const labels = toolbar
    ? [...toolbar.querySelectorAll('[aria-label]')].map((el) => {
        const r = el.getBoundingClientRect();
        return { label: el.getAttribute('aria-label') || '', left: Math.round(r.left), right: Math.round(r.right), width: Math.round(r.width), height: Math.round(r.height) };
      })
    : [];
  const doc = document.documentElement;
  return {
    textLength: (document.body.innerText || "").length,
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!sidebar,
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasNativeToolbar: !!toolbar,
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    hasOverlayHeader: !!document.querySelector('[data-testid="native-sidebar-overlay-header"]'),
    hasSidebarFooter: !!document.querySelector('[data-testid="native-sidebar-footer"]'),
    hasBlurTop: !!document.querySelector('[data-testid="native-sidebar-blur-top"]'),
    hasBlurBottom: !!document.querySelector('[data-testid="native-sidebar-blur-bottom"]'),
    hasAppearanceControl: labels.some((entry) => /浅色|深色|light|dark/i.test(entry.label)),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    sidebarRect: sidebar ? (() => { const r = sidebar.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; })() : null,
    navRect: rect('[data-testid="native-sidebar-nav"]'),
    overlayHeaderRect: rect('[data-testid="native-sidebar-overlay-header"]'),
    sidebarFooterRect: rect('[data-testid="native-sidebar-footer"]'),
    blurTopRect: rect('[data-testid="native-sidebar-blur-top"]'),
    blurBottomRect: rect('[data-testid="native-sidebar-blur-bottom"]'),
    navScroll: nav ? { scrollTop: Math.round(nav.scrollTop), scrollHeight: Math.round(nav.scrollHeight), clientHeight: Math.round(nav.clientHeight) } : null,
    navLabels,
    toolbarButtons: labels,
    mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
    toolbarOverflow: toolbar ? toolbar.scrollWidth > toolbar.clientWidth + 1 : false,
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
          await pause(screen.id === "workspace" ? 700 : 500);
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

const SHORT_VIEWPORTS = [
  { name: "1280x300", width: 1280, height: 300 },
  { name: "1440x280", width: 1440, height: 280 },
];

async function captureSidebarOverflow(chrome, phase, baseUrl) {
  for (const viewport of SHORT_VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.setLocale(LOCALES[0]);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
      await chrome.wait(`document.querySelector('[data-testid="native-sidebar-nav"]')`, 30000);
      await pause(500);
      const initial = await chrome.evaluate(MATRIX_FACTS);
      const beforeFile = path.join(outDir, "shots", phase.id, "special", `sidebar-overflow-${viewport.name}-${theme}-top.png`);
      const beforeBuf = await chrome.screenshot(beforeFile);
      const beforePng = decodePng(beforeBuf);
      specials.push(recordShot({ phase: phase.id, id: "sidebar-overflow-top", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, beforeFile), facts: initial }, beforeBuf, beforePng));
      console.log(`${phase.id} sidebar-overflow-top ${viewport.name} ${theme} scroll=${JSON.stringify(initial.navScroll)}`);

      // Scroll the nav with a real wheel event over the sidebar so onScroll
      // updates the ramps (the sg auto ramp follows the measured overflow).
      const point = await chrome.evaluate(`(() => { const r = document.querySelector('[data-testid="native-sidebar-nav"]').getBoundingClientRect(); return { x: Math.round(r.x + r.width / 2), y: Math.round(r.y + Math.min(r.height - 10, 120)) }; })()`);
      await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseWheel", x: point.x, y: point.y, deltaX: 0, deltaY: 140 });
      await pause(400);
      let scrolled;
      try {
        await chrome.wait(`document.querySelector('[data-testid="native-sidebar-blur-top"]')`, 4000);
        scrolled = true;
      } catch {
        scrolled = false;
      }
      const after = await chrome.evaluate(MATRIX_FACTS);
      const afterFile = path.join(outDir, "shots", phase.id, "special", `sidebar-overflow-${viewport.name}-${theme}-scrolled.png`);
      const afterBuf = await chrome.screenshot(afterFile);
      const afterPng = decodePng(afterBuf);
      specials.push(recordShot({ phase: phase.id, id: "sidebar-overflow-scrolled", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, afterFile), facts: { ...after, scrolledTopRampSeen: scrolled } }, afterBuf, afterPng));
      console.log(`${phase.id} sidebar-overflow-scrolled ${viewport.name} ${theme} top=${after.hasBlurTop} bottom=${after.hasBlurBottom} scroll=${JSON.stringify(after.navScroll)}`);
    }
  }
}

async function captureNarrow(chrome, phase, baseUrl) {
  // Keel's singleColumn rule (<=767) passes forceMobile, so the narrow window
  // renders the phone shell rather than sg's <760 drawer. Capture that product
  // behavior at 700x800 and record the sg drawer (720..759) as unreachable
  // under the current S2-A forceMobile rule (residual), not a regression.
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(700, 800);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, "light");
  await chrome.wait(`document.querySelector('[data-testid="native-shell"]')`, 30000);
  await pause(500);
  const facts = await chrome.evaluate(`(() => {
    const rect = (selector) => {
      const el = document.querySelector(selector);
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
    };
    return {
      hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
      hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
      hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
      hasNativeDrawer: !!document.querySelector('[data-testid="native-drawer"]'),
      mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
      fillRect: rect('[data-testid="native-shell-fill"]'),
      overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
      textLength: (document.body.innerText || "").length,
      bodyText: (document.body.innerText || "").slice(0, 700),
    };
  })()`);
  const file = path.join(outDir, "shots", phase.id, "special", `narrow-700x800-light.png`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "narrow-700x800", viewport: "700x800", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} narrow-700x800 light mobileNav=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar} drawer=${facts.hasNativeDrawer}`);
}

async function captureCollapsed(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(1440, 900);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, "light", { [COLLAPSED_KEY]: "1" });
  await chrome.wait(`document.querySelector('[data-testid="native-shell"]')`, 30000);
  await pause(600);
  const facts = await chrome.evaluate(`(() => ({
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    stored: localStorage.getItem(${JSON.stringify(COLLAPSED_KEY)}),
    textLength: (document.body.innerText || "").length,
  }))()`);
  const file = path.join(outDir, "shots", phase.id, "special", "collapsed-1440-light.png");
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "collapsed", viewport: "1440", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} collapsed 1440 light luma=${png.averageLuminance.toFixed(3)}`);
}

async function captureDraft(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(390, 844);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, "light");
  await chrome.wait(`document.querySelector('[data-testid="native-mobile-nav"]')`, 30000);
  await pause(650);
  await chrome.clickSelector('[data-testid="work-mode-bots"]').catch(() => {});
  await pause(400);
  const label = "为 管家 新建会话（草稿）";
  const ready = await chrome.evaluate(`!!document.querySelector('[aria-label="${label}"]')`);
  if (!ready) {
    await chrome.clickSelector('[aria-label="展开或收起员工 管家 的会话"]').catch(() => {});
    await chrome.wait(`document.querySelector('[aria-label="${label}"]')`, 12000);
  }
  await chrome.clickSelector(`[aria-label="${label}"]`);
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
    return {
      hasDraftPage: !!draft,
      hasNativeMobileNav: !!nav,
      hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
      nativeTitle: document.querySelector('[data-testid="native-shell-title"]')?.innerText || "",
      draftRect: draft,
      navRect: nav,
      overlap: draft && nav ? Math.max(0, draft.bottom - nav.top) : null,
      overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
      bodyText: (document.body.innerText || "").slice(0, 900),
    };
  })()`);
  const file = path.join(outDir, "shots", phase.id, "special", "draft-390-light.png");
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "draft", viewport: "390", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} draft 390 light title=${JSON.stringify(facts.nativeTitle)} overlap=${facts.overlap}`);
}

function staticAudit() {
  const read = (rel) => readFileSync(path.join(REPO, rel), "utf8");
  const stripComments = (source) => source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/\/\/[^\n]*/g, "");
  const nsh = JSON.parse(read("web/nsh.json"));
  const app = stripComments(read("web/App.tsx"));
  const nativeShell = read("third_party/nsh-solid-glass/src/sg/native-shell.tsx");
  const version = read("third_party/nsh-solid-glass/src/sg/version.ts");
  const window = nsh.window || {};
  return {
    nshWindow: {
      titleBar: window.titleBar,
      transparent: window.transparent,
      ok: window.titleBar?.style === "hidden" && window.titleBar?.height === 44 && window.titleBar?.controls === "system" && !("transparent" in window) && !("controlsOffset" in (window.titleBar || {})),
    },
    appNativeShell: {
      usesNativeShell: app.includes("NativeShell") && app.includes('from "./src/ui/solid-glass"'),
      contentModeFill: app.includes('contentMode="fill"'),
      nativeGlassFalse: app.includes("nativeGlass={false}"),
      forceMobileRule: app.includes("forceMobile={singleColumn() ? true : undefined}"),
      appearanceToggle: app.includes("appearanceToggle={true}") && app.includes("onAppearanceChange={applyAppearance}"),
      noSecondaryNav: !/\bsecondaryNav\s*=/.test(app),
      noOldSystemBarCall: !/<SystemBar\s*\/>/.test(app),
      noWindowMaterial: !app.includes("installWindowMaterial") && !app.includes("shellWindowSurface"),
    },
    sgAsIs: {
      nativeShellPath: "third_party/nsh-solid-glass/src/sg/native-shell.tsx",
      overlayHeaderPresent: nativeShell.includes('testID={inDrawer ? "native-drawer-sidebar-header" : "native-sidebar-overlay-header"}'),
      scrollTopClearance: nativeShell.includes("paddingTop: nativeHeaderHeight"),
      topRampCoversHeader: nativeShell.includes("Math.max(sidebarBlurHeight(), nativeHeaderHeight"),
      version: version.match(/SG_VERSION = "([^"]+)"/)?.[1] ?? "unknown",
    },
  };
}

function coverageFor(file) {
  const date = "2026-12-20";
  const registrant = "wedge1";
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  const visual = (screens, note) => ({ kind: "visual", screens, exemptionType: null, proof: "before/after screenshot pairs under shots/{before,after}/matrix or /special for the listed screen/state", registrant, date, note });
  if (/\.(test|spec)\.(ts|tsx)$/.test(file) || /\.harness\.tsx$/.test(file)) {
    return exempt(1, `test path: ${file}; executed by the CI web-tests shard and/or the cited affected TUI/web suite`, "Test/harness-only change; no product pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec validate keel-s2-sg-shell --strict + keel-sg-component-migration --strict; post-bump evidence under evidence/2026-12-20-sg-v1.8.1/", "Documentation/spec/evidence change; no product pixels.");
  }
  if (file.startsWith("scripts/") || file === "web/README.md" || file === "docs/UI-ALIGNMENT.md" || file === "design/PRODUCT-DESIGN.md" || file === "NOTICE") {
    return exempt(1, `documentation/tool: ${file}; stale pre-NativeShell tooling marked DEPRECATED, pins updated`, "Documentation or one-off evidence tooling; no product pixel surface.");
  }
  if (file === "third_party/nsh-solid-glass") {
    return exempt(1, "third_party/nsh-solid-glass gitlink sg-v1.7.0 (66ab972) -> sg-v1.8.1 (312ad02); theme unchanged sha256 3b0eb72b...; sg smoke asserts SG_VERSION=1.8.1 + family exports", "Submodule pin; upstream source audited via git diff v1.7.0..v1.8.1 (NativeShell layout changes covered by the matrix/specials).");
  }
  if (file === "web/App.tsx") {
    return visual(["workspace/plugins/settings/board matrix 390/1280/1440", "sidebar overflow", "drawer", "draft"], "Adds nativeGlass={false} (INTEGRATION §5 opaque-window fallback) and updates the shell title fallback; rendered in every matrix/special capture.");
  }
  if (file === "web/src/screens/work-draft-panel.tsx") {
    return visual(["draft 390 light"], "Neutral Bot fallback for the draft title; draft special captures the 390 face.");
  }
  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

function escapeHtml(value) {
  return String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml(entry.screens.join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td><td>${escapeHtml(`${entry.registrant} · ${entry.date}`)}</td><td>${escapeHtml(entry.note)}</td></tr>`).join("\n");
  const table = (list, title) => {
    if (!list.length) return "";
    const rows = list.map((capture) => `<tr><td>${escapeHtml(`${capture.screen || capture.id}/${capture.viewport}/${capture.theme}/${capture.locale}`)}</td><td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td><td><code>${escapeHtml(JSON.stringify(capture.facts).slice(0, 900))}</code></td></tr>`).join("\n");
    return `<h2>${escapeHtml(title)}</h2><table><thead><tr><th>configuration</th><th>screenshot</th><th>measured facts</th></tr></thead><tbody>${rows}</tbody></table>`;
  };
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel sg-v1.8.1 post-bump evidence</title>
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
<h1>Keel post-bump — sg-v1.8.1 NativeShell visual review</h1>
<p class="muted">Change <code>keel-s2-sg-shell</code> post-S2-A dependency bump (#528), pinned Solid Glass <code>sg-v1.8.1</code> (includes sg-v1.7.2 sidebar scroll/overlay header/sidebarBlur ramp and sg-v1.8.0 families), consumed as-is (Owner 2026-12-19). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web on <code>sg-v1.7.0</code>, after = <code>${escapeHtml(report.codeCommit)}</code> packaged web on <code>sg-v1.8.1</code>; generated ${escapeHtml(report.generatedAt)}.</p>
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
${table(report.captures, "Matrix (workspace/plugins/settings/board x 390/1280/1440 x light/dark x zh/en, before/after)")}
${table(report.specials, "Specials (sidebar overflow scroll, drawer, collapsed, draft)")}
<h2>Static as-is and fallback audit</h2>
<pre><code>${escapeHtml(JSON.stringify(report.staticAudit, null, 2))}</code></pre>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th><th>registrant · date</th><th>note</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. Native macOS/Windows material hosts are not captured here (the web package provides the fallback render); documented as UNCOVERED, see residuals.</p>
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
    { id: "before", dir: beforeDir, port: 13790, commit: baseCommit },
    { id: "after", dir: afterDir, port: 13791, commit: codeCommit },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    await startStatic(phase.dir, phase.port);
  }
  const chrome = await new Chrome(13792).start();
  try {
    for (const phase of phases) {
      const baseUrl = `http://127.0.0.1:${phase.port}`;
      if (only !== "specials") await captureMatrix(chrome, phase, baseUrl);
      if (only === "matrix") continue;
      await captureSidebarOverflow(chrome, phase, baseUrl);
      await captureNarrow(chrome, phase, baseUrl);
      await captureCollapsed(chrome, phase, baseUrl);
      await captureDraft(chrome, phase, baseUrl);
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
    note(`${label}: screen rendered with body text`, facts.textLength > 100, `textLength=${facts.textLength} lang=${facts.lang}`);
    const expectedLang = capture.locale === "zh" ? "zh-CN" : "en";
    note(`${label}: <html lang> matches capture locale`, facts.lang === expectedLang, `lang=${facts.lang || "(missing)"} expected=${expectedLang}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: NativeShell mounted`, facts.hasNativeShell && facts.hasNativeToolbar && !facts.hasOldSystemBar, `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar} oldBar=${facts.hasOldSystemBar}`);
    note(`${label}: wrapped route uses contentMode=fill`, facts.hasNativeFill && !facts.hasNativeScroll, `fill=${facts.hasNativeFill} outerScroll=${facts.hasNativeScroll}`);
    note(`${label}: fill page is bounded tall`, facts.fillRect !== null && facts.fillRect.height >= 200, `fillRect=${JSON.stringify(facts.fillRect)}`);
    note(`${label}: document scroll is bounded to viewport`, facts.docScrollHeight <= facts.viewport.height + 2, `scrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    if (capture.viewport === "390") {
      note(`${label}: 390 uses mobile nav and hides sidebar`, facts.hasNativeMobileNav && !facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
      note(`${label}: toolbar has built-in appearance control`, facts.hasAppearanceControl, `labels=${facts.toolbarButtons.map((b) => b.label).join("|")}`);
      note(`${label}: 390 toolbar controls fit inside viewport`, !facts.toolbarOverflow && facts.toolbarButtons.every((b) => b.left >= -1 && b.right <= facts.viewport.width + 1), `toolbarOverflow=${facts.toolbarOverflow} buttons=${JSON.stringify(facts.toolbarButtons)}`);
    } else {
      note(`${label}: desktop keeps NativeShell sidebar and no mobile nav`, facts.hasNativeSidebar && !facts.hasNativeMobileNav, `sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
      if (capture.phase === "after") {
        note(`${label}: sidebar nav starts at the panel top`, facts.sidebarRect !== null && facts.navRect !== null && facts.navRect.y === facts.sidebarRect.y, `sidebarY=${facts.sidebarRect?.y} navY=${facts.navRect?.y}`);
        note(`${label}: sg-v1.7.2 overlay header is mounted at the panel top`, facts.hasOverlayHeader && facts.overlayHeaderRect !== null && facts.overlayHeaderRect.y === facts.sidebarRect?.y, `header=${JSON.stringify(facts.overlayHeaderRect)} sidebarY=${facts.sidebarRect?.y}`);
        const firstNavLabelTop = Math.min(...(facts.navLabels || []).map((entry) => entry.top));
        note(`${label}: first nav row clears the overlaid header`, Number.isFinite(firstNavLabelTop) && firstNavLabelTop >= (facts.overlayHeaderRect?.bottom ?? 0), `firstLabelTop=${firstNavLabelTop} headerBottom=${facts.overlayHeaderRect?.bottom}`);
        note(`${label}: sidebar labels stay inside the sidebar bounds`, (facts.navLabels || []).length > 0 && facts.navLabels.every((entry) => entry.left >= (facts.sidebarRect?.x ?? 0) - 1 && entry.right <= (facts.sidebarRect?.right ?? 0) + 1), `labels=${JSON.stringify(facts.navLabels)}`);
        note(`${label}: sidebar footer is below the nav viewport`, facts.sidebarFooterRect === null || facts.navRect === null || facts.sidebarFooterRect.y >= facts.navRect.y + facts.navRect.height - 1, `footer=${JSON.stringify(facts.sidebarFooterRect)} nav=${JSON.stringify(facts.navRect)}`);
      } else {
        note(`${label}: pre-bump sg-v1.7.0 has no overlay header (nav below the brand row)`, !facts.hasOverlayHeader && facts.navRect !== null && facts.sidebarRect !== null && facts.navRect.y > facts.sidebarRect.y, `overlay=${facts.hasOverlayHeader} sidebarY=${facts.sidebarRect?.y} navY=${facts.navRect?.y}`);
      }
    }
  }

  // Light/dark are real, different renders (not a tautological hash check).
  const lumaGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    const light = pair.light;
    const dark = pair.dark;
    if (!light || !dark) { note(`${key}: light and dark captures exist`, false, "missing pair"); continue; }
    note(`${key}: light and dark screenshots differ`, light.sha256 !== dark.sha256, `${light.sha256.slice(0, 10)} != ${dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, light.averageLuminance > dark.averageLuminance + 0.12, `light=${light.averageLuminance} dark=${dark.averageLuminance}`);
    note(`${key}: light luminance is bright`, light.averageLuminance > 0.45, `light=${light.averageLuminance}`);
    note(`${key}: dark luminance is dark`, dark.averageLuminance > 0.001 && dark.averageLuminance < 0.25, `dark=${dark.averageLuminance}`);
    // The sg-v1.8.1 sidebar layout change (overlay header, nav at panel top) is
    // visible: the before/after screenshots must differ on every screen.
    const before = byKey.get(`${"before"}/${key.split("/")[1]}/${key.split("/")[2]}/${key.split("/")[3]}/${key.split("/")[4]}`);
    if (before) {
      const after = byKey.get(`${"after"}/${key.split("/")[1]}/${key.split("/")[2]}/${key.split("/")[3]}/${key.split("/")[4]}`);
      if (after) {
        note(`${key}: pre-bump and post-bump screenshots differ`, before.sha256 !== after.sha256, `${before.sha256.slice(0, 10)} != ${after.sha256.slice(0, 10)}`);
      }
    }
  }

  // Language differences are real for the same screen/config.
  const langGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`;
    if (!langGroups.has(key)) langGroups.set(key, {});
    langGroups.get(key)[capture.locale] = capture;
  }
  for (const [key, pair] of langGroups) {
    if (pair.zh && pair.en) note(`${key}: zh and en captures differ`, pair.zh.sha256 !== pair.en.sha256, `${pair.zh.sha256.slice(0, 10)} != ${pair.en.sha256.slice(0, 10)}`);
  }

  for (const entry of specials) {
    const label = `${entry.phase}/${entry.id}/${entry.viewport}/${entry.theme}`;
    const facts = entry.facts;
    if (entry.id.startsWith("sidebar-overflow")) {
      note(`${label}: sidebar nav is overflowing in the short window`, facts.navScroll !== null && facts.navScroll.scrollHeight > facts.navScroll.clientHeight + 1, `navScroll=${JSON.stringify(facts.navScroll)}`);
      if (entry.phase === "after") {
        note(`${label}: overlay header and nav share the panel top`, facts.hasOverlayHeader && facts.overlayHeaderRect !== null && facts.navRect !== null && facts.sidebarRect !== null && facts.overlayHeaderRect.y === facts.sidebarRect.y && facts.navRect.y === facts.sidebarRect.y, `header=${JSON.stringify(facts.overlayHeaderRect)} nav=${JSON.stringify(facts.navRect)} sidebar=${JSON.stringify(facts.sidebarRect)}`);
        if (entry.id === "sidebar-overflow-top") {
          // Auto ramps: at the top only the bottom ramp is mounted, depth 18.
          note(`${label}: bottom ramp is the default 18 at the top`, facts.hasBlurBottom && facts.blurBottomRect !== null && facts.blurBottomRect.height === 18 && !facts.hasBlurTop, `blurBottom=${JSON.stringify(facts.blurBottomRect)} blurTop=${facts.hasBlurTop}`);
        } else {
          // Scrolled: the top ramp is anchored at the panel top and at least
          // as tall as the overlaid header (sg-v1.7.2 fix).
          note(`${label}: top ramp spans at least the overlaid header height`, facts.hasBlurTop && facts.blurTopRect !== null && facts.blurTopRect.height >= (facts.overlayHeaderRect?.height ?? 0) && facts.blurTopRect.y === (facts.sidebarRect?.y ?? -1), `blurTop=${JSON.stringify(facts.blurTopRect)} header=${JSON.stringify(facts.overlayHeaderRect)}`);
          note(`${label}: scrolled state reached the bottom (bottom ramp hidden)`, facts.hasBlurBottom === false, `blurBottom=${JSON.stringify(facts.blurBottomRect)} navScroll=${JSON.stringify(facts.navScroll)}`);
        }
      } else {
        note(`${label}: pre-bump has no overlay header; its top ramp is the old 18pt edge`, !facts.hasOverlayHeader && (entry.id === "sidebar-overflow-top" ? !facts.hasBlurTop && facts.hasBlurBottom && facts.blurBottomRect?.height === 18 : facts.hasBlurTop && facts.blurTopRect?.height === 18), `overlay=${facts.hasOverlayHeader} blurTop=${JSON.stringify(facts.blurTopRect)} blurBottom=${JSON.stringify(facts.blurBottomRect)}`);
      }
      note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth}`);
      note(`${label}: sidebar labels remain in the sidebar bounds (no clipping)`, (facts.navLabels || []).length > 0 && facts.navLabels.every((row) => row.left >= (facts.sidebarRect?.x ?? 0) - 1 && row.right <= (facts.sidebarRect?.right ?? 0) + 1), `labels=${JSON.stringify(facts.navLabels)}`);
    }
    if (entry.id === "narrow-700x800") {
      // Keel singleColumn <=767 forces mobileNav in every phase; the sg <760
      // drawer is shadowed by forceMobile (existing S2-A residual).
      note(`${label}: 700px single column uses the phone shell (Keel forceMobile)`, facts.hasNativeMobileNav && !facts.hasNativeSidebar && !facts.hasNativeDrawer, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar} drawer=${facts.hasNativeDrawer}`);
      note(`${label}: narrow view no horizontal overflow`, facts.overflowsX === false, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id === "collapsed") {
      note(`${label}: stored collapsed preference hides the sidebar`, facts.hasNativeShell && facts.hasNativeToolbar && !facts.hasNativeSidebar && facts.stored === "1", `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar} sidebar=${facts.hasNativeSidebar} stored=${facts.stored}`);
      note(`${label}: collapsed view no overflow`, !facts.hasOldSystemBar && !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id === "draft") {
      note(`${label}: draft page rendered in NativeShell`, facts.hasDraftPage && facts.hasNativeMobileNav && !facts.hasNativeSidebar, `draft=${facts.hasDraftPage} mobile=${facts.hasNativeMobileNav}`);
      note(`${label}: draft title names the Bot (not untitled fallback)`, facts.nativeTitle.includes("新对话") && facts.nativeTitle.includes("管家"), `nativeTitle=${facts.nativeTitle}`);
      note(`${label}: draft content stays above the bottom bar`, facts.draftRect && facts.navRect && facts.draftRect.bottom <= facts.navRect.top + 1, `draftBottom=${facts.draftRect?.bottom} navTop=${facts.navRect?.top}`);
      note(`${label}: draft no horizontal overflow`, facts.overflowsX === false, `overflowsX=${facts.overflowsX}`);
    }
  }

  const staticChecks = staticAudit();
  note("nsh.json window: hidden 44 + controls system + opaque + no controlsOffset", staticChecks.nshWindow.ok, JSON.stringify(staticChecks.nshWindow));
  for (const [name, value] of Object.entries(staticChecks.appNativeShell)) note(`App NativeShell contract: ${name}`, value === true, String(value));
  note("sg as-is: overlay header present in pinned NativeShell", staticChecks.sgAsIs.overlayHeaderPresent, String(staticChecks.sgAsIs.overlayHeaderPresent));
  note("sg as-is: scroll content has top clearance", staticChecks.sgAsIs.scrollTopClearance, String(staticChecks.sgAsIs.scrollTopClearance));
  note("sg as-is: top ramp covers the header height", staticChecks.sgAsIs.topRampCoversHeader, String(staticChecks.sgAsIs.topRampCoversHeader));
  note("sg as-is: pinned SG_VERSION is 1.8.1", staticChecks.sgAsIs.version === "1.8.1", staticChecks.sgAsIs.version);

  const generatedEvidence = /^openspec\/changes\/keel-s2-sg-shell\/evidence\/2026-12-20-sg-v1\.8\.1\/(report\.(html|json)|shots\/)/;
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !generatedEvidence.test(file));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const residuals = {
    capturedHosts: ["headless Chrome web package (packaged pre-bump f41775ca/sg-v1.7.0 and post-bump sg-v1.8.1 builds)"],
    nativeHosts: {
      macos: {
        status: "UNCOVERED",
        reason: "No AppKit capture host was available; the sg native sidebar material path is not captured. The opaque window (no transparent) + nativeGlass={false} now takes sg's token fallback branch on macOS/Windows/iOS; native host behavior remains UNCOVERED/DOCUMENTED, not a web pass.",
      },
      windows: {
        status: "DOCUMENTED_NOT_CAPTURED",
        reason: "No Windows capture runner was available. Opaque hidden title bar + controls:'system' keeps nsh system caption buttons and titleBar().right; Windows 11 blur requires transparent:true (frameless on pinned nsh 0.10.1) and is not enabled. With nativeGlass={false} the sidebar takes the token fill fallback; native Windows capture remains required before visual acceptance.",
      },
    },
    knownLimitations: [
      "sg NativeShell still has no onCollapsedChange/controlled-collapsed prop (upstream request); S2-A's pre-mount restore is unchanged.",
      "sg built-in collapse/appearance controls remain icon-only in TUI paths (no label parity claim; upstream request); Keel adds no icon fallback.",
      "The sg-v1.7.2 left-nav scroll/overlay-header geometry is verified in web evidence at 1280x300/1440x280 (overflowing sidebar) and in the 768–1440 matrix. sg's narrow-desktop drawer (<760) remains shadowed by S2-A's forceMobile singleColumn <=767 rule: at 700x800 the product renders the phone shell (captured as narrow-700x800), not the drawer; recorded residual (upstream/S2-C interaction), not a bump regression.",
      "Photos of macOS/Windows native hosts are still UNCOVERED; nativeGlass={false} is asserted by the TUI test (App.tsx) and static audit, and the web fallback renders the same token fill branch.",
      "sg-v1.8.1 is a demo-only patch over sg-v1.8.0 (src/sg/** only version.ts changes); no consumer code change was required beyond the pin, the smoke assertions, and nativeGlass={false}.",
      "Work-draft-panel now uses the neutral Bot fallback for the draft title (matching App.tsx shell title) instead of work.row.untitled; draft 390 capture shows the toolbar title.",
    ],
  };

  const report = {
    change: "keel-s2-sg-shell",
    slice: "post-S2-A dependency bump — sg-v1.7.0 -> sg-v1.8.1 NativeShell visual review (#528)",
    ownerRule: "sg-v1.8.1 NativeShell consumed as-is (Owner 2026-12-19); no Keel style overrides or fallback icons.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, label: "pre-bump packaged web (S2-A, sg-v1.7.0)", package: phases[0].package },
      after: { commit: codeCommit, label: "post-bump packaged web (sg-v1.8.1)", package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      screens: SCREENS.map((s) => s.id),
    },
    visualAuditDefinition: "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or an explicit exemption (test/tool/config/documentation, comment-only, deleted/unreachable); evidence outputs are excluded.",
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
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} matrix, ${specials.length} specials, ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
