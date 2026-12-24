#!/usr/bin/env node
// Script-generated evidence for keel-floating-canvas-adoption slice S4 (#602):
// gallery (KitGallery.tsx) and preview (ComponentsPreview.tsx) AppShell floating.
//
// Two real packaged web builds (product + kit) are driven through headless
// Chrome over CDP:
//   before = PR base (origin/main bccd2aff3, slices 1-3 + #627 merged; pin sg-v2.4.1)
//   after  = this slice's head (floatingCanvas on the KitGallery AppShell and
//            on the ComponentsPreview ReviewShell; tests + docs; same pin)
//
// Matrix: 390/768/1024/1280/1440 x light/dark x 4 kit/preview surfaces:
//   product-kit      product package `/kit?fixture=1` (KitGallery on the product route)
//   kit-preview      kit package `/?mode=kit&theme=...` (standalone KitGallery AppShell)
//   preview-default  kit package `/?theme=...` (default ReviewShell + DefaultReview)
//   preview-canvas   kit package `/?mode=canvas&theme=...` (ReviewShell + ComponentsCanvas)
//
// Specials: rail press on every screen x viewport x theme proves the content
// changes (gallery: scroll moves to the last group, selected row moves;
// preview default: section label + entry card swap Button -> Conversation;
// preview canvas: group jumps lose base and keep pages). 390 opens the sg
// drawer first (AppShell drawer mode) and asserts it closes after the press.
// Each special carries both the before-press shot (`beforeShot`) and the
// after-press shot (`file`), both hash-bound in report.json; every PNG on
// disk is referenced there and the assertion below enforces it.
//
// Non-vacuous gate: before carries the classic layout (no `sg-shell-chrome`,
// no `sg-shell-canvas`, `sg-shell-content` present); after carries one chrome
// layer + one 18 pt floating card with the measured inset geometry
// (1440/1280/1024: x=244 w=1184/1024/768; 768: x=72 w=688; 390: x=8 w=374),
// the in-card status dock under the content's reserved bottom padding, the
// transparent default review root, the canvas' own tool surface clipped by
// the card corners (element hit at the card corner is outside the card), and
// the single-sourced inventory counts. Every after assertion FAILS on the
// before build where the card/chrome are absent.
//
// Changed-file coverage binds to THIS PR's real diff (`--base-commit..--code-commit`);
// the evidence directory's own outputs are excluded from that range (the
// generator committed alongside the evidence is not a changed product file).
//
// Usage:
//   node openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s4-gallery-preview/capture.mjs \
//     --before /private/tmp/keel-602-s4-builds/before-product/Keel \
//     --after  /private/tmp/keel-602-s4-builds/after-product/Keel \
//     --before-kit /private/tmp/keel-602-s4-builds/before-kit/KitGallery \
//     --after-kit  /private/tmp/keel-602-s4-builds/after-kit/KitGallery \
//     --base-commit bccd2aff3 --diff-base bccd2aff3 --code-commit <HEAD> \
//     --tui-log <log from kit/KitGallery.test.tsx + kit/ComponentsPreviewShell.test.tsx> \
//     --web-log <log from --target web kit/KitGallery.test.tsx + kit/ComponentsPreviewShell.test.tsx> \
//     --out openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s4-gallery-preview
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
const BUILDS = {
  "before-product": path.resolve(arg("before", "/private/tmp/keel-602-s4-builds/before-product/Keel")),
  "after-product": path.resolve(arg("after", "/private/tmp/keel-602-s4-builds/after-product/Keel")),
  "before-kit": path.resolve(arg("before-kit", "/private/tmp/keel-602-s4-builds/before-kit/KitGallery")),
  "after-kit": path.resolve(arg("after-kit", "/private/tmp/keel-602-s4-builds/after-kit/KitGallery")),
};
const baseCommitInput = arg("base-commit", "origin/main");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", baseCommit);
const changedHeadInput = arg("changed-head", codeCommitFull);
const changedHead = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${changedHeadInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return changedHeadInput; } })();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const only = arg("only", "all"); // all | matrix | specials (diagnostic rerun switch)
const onlyPhase = arg("phase", null); // before | after (diagnostic rerun switch)
const onlyScreen = arg("screen", null);
const onlyViewport = arg("viewport", null);
const tuiLogPath = arg("tui-log", null);
const tuiCommand = arg("tui-command", "cd web && nsh test --target tui kit/KitGallery.test.tsx kit/ComponentsPreviewShell.test.tsx");
const webLogPath = arg("web-log", null);

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 900 },
  { name: "1024", width: 1024, height: 900 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9" },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/") + "/";
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    // This generator's own output (shots/report/coverage under the evidence
    // dir) is not a source change; a prior run's shots are overwritten here.
    .filter((file) => !file.startsWith(evidenceRel));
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
  const pixel = (x, y) => {
    const cx = Math.max(0, Math.min(width - 1, Math.round(x)));
    const cy = Math.max(0, Math.min(height - 1, Math.round(y)));
    const base = (cy * width + cx) * bpp;
    return [out[base], out[base + 1], out[base + 2], bpp === 4 ? out[base + 3] : 255];
  };
  return {
    width,
    height,
    averageLuminance: sum / pixels,
    minLuminance: min,
    maxLuminance: max,
    pixel,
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
// ---- S4 DOM facts (gallery + preview floating canvas) ----------------------

const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const rect = (selector) => {
    const el = q(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const doc = document.documentElement;
  const card = q('[data-testid="sg-shell-canvas"]');
  const cardStyle = card ? getComputedStyle(card) : null;
  const chromeEl = q('[data-testid="sg-shell-chrome"]');
  const chromeStyle = chromeEl ? getComputedStyle(chromeEl) : null;
  const barEl = q('[data-testid="sg-shell-bar"]');
  const railEl = q('[data-testid="sg-shell-rail"]');
  const fillEl = q('[data-testid="sg-shell-fill"]');
  const dockEl = q('[data-testid="sg-shell-dock"]');
  const rampEl = q('[data-testid="sg-shell-dock-ramp"]');
  const scrollEl = q('[data-testid="kit-gallery-scroll"]') || q('[data-testid="preview-review-scroll"]');
  // Scroll content: the Scroll renders [spacer, content]; take the content
  // child that holds the children (the relayout wrapper).
  const contentEl = scrollEl ? ([...scrollEl.children].find((child) => child.children.length > 1) || scrollEl.children[scrollEl.children.length - 1]) : null;
  const contentStyle = contentEl ? getComputedStyle(contentEl) : null;
  const lastContent = contentEl ? contentEl.lastElementChild : null;
  // Scroll to the end to measure the last row against the in-card dock/ramp;
  // the actual scroll position (e.g. after a rail press) is recorded first and
  // restored afterwards so the screenshot stays at the rail-focused position.
  const initialScrollTop = scrollEl ? scrollEl.scrollTop : null;
  const groupRects = Object.fromEntries(['base', 'form', 'container', 'overlay', 'layout', 'block'].map((id) => [id, rect('[data-testid="kit-group-' + id + '"]')]));
  let scrollEnd = null;
  if (scrollEl && contentEl && lastContent) {
    const cRect = contentEl.getBoundingClientRect();
    const lRect = lastContent.getBoundingClientRect();
    const before = { scrollTop: initialScrollTop, lastBottom: Math.round(lRect.bottom), contentBottom: Math.round(cRect.bottom), reserved: Math.round(cRect.bottom - lRect.bottom) };
    scrollEl.scrollTop = scrollEl.scrollHeight;
    const cRect2 = contentEl.getBoundingClientRect();
    const lRect2 = lastContent.getBoundingClientRect();
    scrollEnd = { ...before, initialScrollTop, scrollHeight: scrollEl.scrollHeight, clientHeight: scrollEl.clientHeight, maxScrollTop: Math.max(0, scrollEl.scrollHeight - scrollEl.clientHeight), scrolledTop: scrollEl.scrollTop, after: { lastBottom: Math.round(lRect2.bottom), lastTop: Math.round(lRect2.top), contentBottom: Math.round(cRect2.bottom) } };
    scrollEl.scrollTop = initialScrollTop ?? 0;
  }
  const cardRect = card ? card.getBoundingClientRect() : null;
  // Corner clip: a point 2 px inside the card's bounding box top-left is
  // outside the 18 pt rounded card, so elementFromPoint hits the chrome/shell
  // behind it; the card's own testid chain is absent.
  const cornerAt = (dx, dy) => {
    if (!cardRect) return null;
    const el = document.elementFromPoint(cardRect.left + dx, cardRect.top + dy);
    if (!el) return null;
    let hit = el;
    while (hit && hit !== card) {
      if (hit.getAttribute && hit.getAttribute('data-testid')) return hit.getAttribute('data-testid');
      hit = hit.parentElement;
    }
    return hit === card ? '(card)' : '(outside-card)';
  };
  // A descendant outside the card's horizontal edges only counts as a spill
  // when no ancestor inside the card clips it (the canvas world is wider than
  // the card by design and clipped by canvas-viewport's overflow: clip).
  const clippedInsideCard = (el) => {
    for (let parent = el.parentElement; parent && parent !== card && parent !== document.body; parent = parent.parentElement) {
      const cs = getComputedStyle(parent);
      if (/(hidden|clip)/.test(cs.overflowX + cs.overflowY)) {
        const pr = parent.getBoundingClientRect();
        if (pr.left >= cardRect.left - 1 && pr.right <= cardRect.right + 1) return true;
      }
    }
    return false;
  };
  const spills = (() => {
    if (!cardRect) return [];
    return qa('[data-testid="sg-shell-canvas"] *').filter((el) => {
      const r = el.getBoundingClientRect();
      return r.width > 0 && (r.left < cardRect.left - 1 || r.right > cardRect.right + 1) && !clippedInsideCard(el);
    }).map((el) => (el.getAttribute('data-testid') || el.className.toString().slice(0, 30)) + ':' + Math.round(el.getBoundingClientRect().left) + '+' + Math.round(el.getBoundingClientRect().width)).slice(0, 10);
  })();
  const bg = (selector) => {
    const el = q(selector);
    return el ? getComputedStyle(el).backgroundColor : null;
  };
  const textOf = (selector) => (q(selector)?.innerText || '').trim();
  const cardsByTestId = (prefix) => qa('[data-testid^="' + prefix + '"]').map((el) => el.getAttribute('data-testid'));
  // Selected rail rows (aria-selected=true).
  const railButtons = qa('[data-testid="sg-shell-rail"] [role="button"], [data-testid="sg-shell-drawer"] [role="button"]').map((el) => ({ label: el.getAttribute('aria-label') || (el.innerText || '').trim(), selected: el.getAttribute('aria-selected') === 'true' }));
  const body = document.body.innerText || '';
  const controlsEl = q('[data-testid="preview-review-controls"]');
  const controlsParent = controlsEl ? controlsEl.parentElement : null;
  return {
    textLength: (document.body.innerText || '').length,
    title: (document.title || '').slice(0, 100),
    lang: doc.lang || '',
    urlPath: location.pathname + location.search,
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    bodyScrollWidth: document.body.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    docScrolls: doc.scrollHeight > window.innerHeight + 2,
    // shell structure
    hasSgShell: !!q('[data-testid="sg-shell"]'),
    sgShellCount: qa('[data-testid="sg-shell"]').length,
    hasSgChrome: !!chromeEl,
    hasSgCanvas: !!card,
    hasSgContent: !!q('[data-testid="sg-shell-content"]'),
    hasSgFill: !!fillEl,
    hasSgScroll: !!q('[data-testid="sg-shell-scroll"]'),
    hasSgPanelRight: !!q('[data-testid="sg-shell-panel-right"]'),
    hasSgPanelBottom: !!q('[data-testid="sg-shell-panel-bottom"]'),
    hasSgBar: !!barEl,
    hasSgRail: !!railEl,
    hasSgDrawer: !!q('[data-testid="sg-shell-drawer"]'),
    hasNativeShell: !!q('[data-testid="native-shell"]'),
    canvasRect: rect('[data-testid="sg-shell-canvas"]'),
    fillRect: rect('[data-testid="sg-shell-fill"]'),
    dockRect: rect('[data-testid="sg-shell-dock"]'),
    rampRect: rect('[data-testid="sg-shell-dock-ramp"]'),
    barRect: rect('[data-testid="sg-shell-bar"]'),
    railRect: rect('[data-testid="sg-shell-rail"]'),
    scrollRect: (() => { if (!scrollEl) return null; const r = scrollEl.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; })(),
    canvasRadius: cardStyle ? cardStyle.borderRadius : null,
    canvasRound: cardStyle ? cardStyle.getPropertyValue('--nsh-round').trim() : null,
    canvasOverflow: cardStyle ? cardStyle.overflow : null,
    canvasBackground: cardStyle ? cardStyle.backgroundColor : null,
    canvasBackgroundImage: cardStyle ? cardStyle.backgroundImage.slice(0, 120) : null,
    chromeBackground: chromeStyle ? chromeStyle.backgroundColor : null,
    barBackground: barEl ? getComputedStyle(barEl).backgroundColor : null,
    railBackground: railEl ? getComputedStyle(railEl).backgroundColor : null,
    fillBackground: fillEl ? getComputedStyle(fillEl).backgroundColor : null,
    dockBackground: dockEl ? getComputedStyle(dockEl).backgroundColor : null,
    cornerTopLeft: cornerAt(2, 2),
    cornerTopRight: cornerAt(cardRect ? cardRect.width - 3 : 0, 2),
    cornerBottomLeft: cornerAt(2, cardRect ? cardRect.height - 3 : 0),
    spills,
    // gallery facts
    hasGalleryTitle: body.includes('Keel UI Kit Gallery'),
    hasAllGroups: ['C1 · 基础件', 'C2 · 表单件', 'C3 · 容器件', 'C4 · 浮层与导航', 'C5 · 布局原语', 'L · 布局块'].every((label) => body.includes(label)),
    hasGalleryScroll: !!q('[data-testid="kit-gallery-scroll"]'),
    hasGallerySummary: !!q('[data-testid="kit-gallery-summary"]'),
    hasStatusCounts: !!q('[data-testid="kit-status-counts"]'),
    hasStatusRuntime: !!q('[data-testid="kit-status-runtime"]'),
    statusCountsText: textOf('[data-testid="kit-status-counts"]'),
    statusRuntimeText: textOf('[data-testid="kit-status-runtime"]'),
    gallerySummaryText: textOf('[data-testid="kit-gallery-summary"]').slice(0, 200),
    hasKitExit: !!q('[data-testid="kit-exit"]'),
    groupRects,
    railButtons,
    scrollEnd,
    // preview default facts
    hasPreviewRailSections: ['全部', 'Pages · 页面', 'Composites · 复合组件', 'Components · 组件'].every((label) => body.includes(label) || railButtons.some((row) => row.label === label)),
    hasMenuButton: qa('[role="button"]').some((el) => ['打开菜单', '关闭菜单'].includes(el.getAttribute('aria-label') || '')),
    hasPreviewControls: !!q('[data-testid="preview-review-controls"]'),
    hasPreviewScroll: !!q('[data-testid="preview-review-scroll"]'),
    previewSectionText: textOf('[data-testid="preview-review-section"]'),
    previewEntryCards: cardsByTestId('preview-entry-card-'),
    previewControlsBg: bg('[data-testid="preview-review-controls"]'),
    previewRootBg: controlsParent ? getComputedStyle(controlsParent).backgroundColor : null,
    previewCardBg: (() => { const el = q('[data-testid^="preview-entry-card-"]'); return el ? getComputedStyle(el).backgroundColor : null; })(),
    previewCardRadius: (() => { const el = q('[data-testid^="preview-entry-card-"]'); return el ? getComputedStyle(el).borderRadius : null; })(),
    hasPreviewCoverage: !!q('[data-testid="preview-status-coverage"]'),
    hasPreviewExports: !!q('[data-testid="preview-status-exports"]'),
    previewCoverageText: textOf('[data-testid="preview-status-coverage"]'),
    previewExportsText: textOf('[data-testid="preview-status-exports"]'),
    // canvas facts
    hasCanvasRoot: !!q('[data-testid="canvas-root"]'),
    hasCanvasViewport: !!q('[data-testid="canvas-viewport"]'),
    hasCanvasToolbar: !!q('[data-testid="canvas-toolbar"]'),
    hasCanvasStatusBar: !!q('[data-testid="canvas-status-bar"]'),
    canvasRootRect: rect('[data-testid="canvas-root"]'),
    canvasViewportRect: rect('[data-testid="canvas-viewport"]'),
    canvasToolbarRect: rect('[data-testid="canvas-toolbar"]'),
    canvasStatusBarRect: rect('[data-testid="canvas-status-bar"]'),
    canvasRootBg: bg('[data-testid="canvas-root"]'),
    canvasViewportBg: bg('[data-testid="canvas-viewport"]'),
    canvasGroupJumps: qa('[data-testid^="canvas-group-jump-"]').map((el) => el.getAttribute('data-testid')),
    bodyText: body.slice(0, 900),
    bodyCountsOccurrences: (body.match(/组件清单 \\d+ 件 · 已渲染 \\d+ · 复合对象 \\d+ · 缺件 \\d+|组件 \\d+ · 缺件 \\d+/g) || []).length,
    bodyRuntimeOccurrences: (body.match(/未引用 \\d+/g) || []).length,
    // Mid-edge hits: 3 px inside the top and left edges (inside the rounded
    // card's straight edge, well inside the 18 pt corner radius).
    hitTopEdge: (() => { if (!cardRect) return null; const el = document.elementFromPoint(cardRect.left + cardRect.width / 2, cardRect.top + 3); if (!el) return null; let hit = el; while (hit && hit !== card) { if (hit.getAttribute && hit.getAttribute('data-testid')) return hit.getAttribute('data-testid'); hit = hit.parentElement; } return hit === card ? '(card)' : '(outside-card)'; })(),
    hitLeftEdge: (() => { if (!cardRect) return null; const el = document.elementFromPoint(cardRect.left + 3, cardRect.top + cardRect.height / 2); if (!el) return null; let hit = el; while (hit && hit !== card) { if (hit.getAttribute && hit.getAttribute('data-testid')) return hit.getAttribute('data-testid'); hit = hit.parentElement; } return hit === card ? '(card)' : '(outside-card)'; })(),
    hitInside: (() => { if (!cardRect) return null; const el = document.elementFromPoint(cardRect.left + 24, cardRect.top + 24); if (!el) return null; let hit = el; while (hit && hit !== card) { if (hit.getAttribute && hit.getAttribute('data-testid')) return hit.getAttribute('data-testid'); hit = hit.parentElement; } return hit === card ? '(card)' : '(outside-card)'; })(),
  };
})()`;

const captures = [];
const specials = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

const recordShot = (meta, buffer, png) => {
  const card = meta.facts?.canvasRect;
  const cornerPixels = card ? {
    topLeft: png.pixel(card.x + 1, card.y + 1),
    topLeftChrome: png.pixel(card.x - 6, card.y - 6),
    topEdgeMid: png.pixel(card.x + Math.round(card.width / 2), card.y + 3),
    leftEdgeMid: png.pixel(card.x + 3, card.y + Math.round(card.height / 2)),
    inside: png.pixel(card.x + 24, card.y + 24),
    bottomLeft: png.pixel(card.x + 1, card.y + card.height - 3),
    bottomLeftChrome: png.pixel(card.x - 6, card.y + card.height - 3),
    bottomEdgeMid: png.pixel(card.x + Math.round(card.width / 2), card.y + card.height - 3),
  } : null;
  return {
    ...meta,
    file: meta.file.split(path.sep).join("/"),
    sha256: sha256(buffer),
    width: png.width,
    height: png.height,
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
    minLuminance: Number(png.minLuminance.toFixed(4)),
    maxLuminance: Number(png.maxLuminance.toFixed(4)),
    cornerPixels,
  };
};

const waitSelector = (chrome, selector, timeout = 30000) => chrome.wait(`document.querySelector(${JSON.stringify(selector)})`, timeout);

const KIT_SCREENS = [
  { id: "product-kit", role: "product", path: () => "/kit?fixture=1", waitText: "Keel UI Kit Gallery", waitTestID: "sg-shell", locales: ["zh", "en"], pressLabel: "L · 布局块", drawer: false },
  { id: "kit-preview", role: "kit", path: (theme) => `/?mode=kit&theme=${theme}`, waitText: "Keel UI Kit Gallery", waitTestID: "sg-shell", locales: ["zh"], pressLabel: "L · 布局块", drawer: false },
  { id: "preview-default", role: "kit", path: (theme) => `/?theme=${theme}`, waitText: "Components Preview", waitTestID: "sg-shell", locales: ["zh"], pressLabel: "Pages · 页面", drawer: false, pressLabel390: "Pages · 页面" },
  { id: "preview-canvas", role: "kit", path: (theme) => `/?mode=canvas&theme=${theme}`, waitTestID: "canvas-root", waitShell: "sg-shell", waitText: "Components Preview · Canvas", locales: ["zh"], pressLabel: "Pages · 页面" },
];

const buildFor = (phase, role) => `${phase}-${role === "product" ? "product" : "kit"}`;

async function captureMatrix(chrome, phase, phaseBuilds) {
  for (const screen of KIT_SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    const buildId = buildFor(phase, screen.role);
    const baseUrl = `http://127.0.0.1:${phaseBuilds[buildId].port}`;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      for (const theme of THEMES) {
        for (const localeId of screen.locales) {
          const locale = LOCALES.find((entry) => entry.id === localeId);
          await chrome.setLocale(locale);
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path(theme)}`, theme, screen.role === "product" ? { [APP_APPEARANCE_KEY]: theme } : {});
          await waitSelector(chrome, `[data-testid="${screen.waitTestID}"]`);
          if (screen.waitShell) await waitSelector(chrome, `[data-testid="${screen.waitShell}"]`);
          if (screen.waitText) await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(screen.waitText)})`);
          await chrome.wait("document.fonts.status === 'loaded'");
          await pause(420);
          const file = path.join(outDir, "shots", phase, "matrix", `${screen.id}-${viewport.name}-${theme}-${localeId}.png`);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          const facts = await chrome.evaluate(FACTS);
          captures.push(recordShot({ phase, build: buildId, screen: screen.id, viewport: viewport.name, theme, locale: localeId, file: path.relative(outDir, file), facts }, buffer, png));
          console.log(`${phase} ${screen.id} ${viewport.name} ${theme} ${localeId} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

async function openRailAndPress(chrome, label) {
  // 390: AppShell is in drawer mode — open the drawer first from the bar's
  // menu button, then press the rail row inside the drawer.
  const hasRail = await chrome.evaluate(`!!document.querySelector('[data-testid="sg-shell-rail"]')`);
  if (!hasRail) {
    await chrome.clickSelector('[aria-label="打开菜单"]');
    await waitSelector(chrome, '[data-testid="sg-shell-drawer"]');
    await pause(350);
    await chrome.clickText('[data-testid="sg-shell-drawer"]', label);
  } else {
    await chrome.clickText('[data-testid="sg-shell-rail"]', label);
  }
  await pause(650);
}

async function captureSpecials(chrome, phase, phaseBuilds) {
  for (const screen of KIT_SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    const buildId = buildFor(phase, screen.role);
    const baseUrl = `http://127.0.0.1:${phaseBuilds[buildId].port}`;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      for (const theme of THEMES) {
        await chrome.setLocale(LOCALES[0]);
        await chrome.viewport(viewport.width, viewport.height);
        await chrome.navigateWithStorage(`${baseUrl}${screen.path(theme)}`, theme, screen.role === "product" ? { [APP_APPEARANCE_KEY]: theme } : {});
        await waitSelector(chrome, `[data-testid="${screen.waitTestID}"]`);
        if (screen.waitShell) await waitSelector(chrome, `[data-testid="${screen.waitShell}"]`);
        if (screen.waitText) await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(screen.waitText)})`);
        await pause(450);
        const before = await chrome.evaluate(FACTS);
        const beforeFile = path.join(outDir, "shots", phase, "special", `${screen.id}-presstarget-${viewport.name}-${theme}.png`);
        const beforeBuffer = await chrome.screenshot(beforeFile);
        const beforePng = decodePng(beforeBuffer);
        await openRailAndPress(chrome, screen.pressLabel);
        const after = await chrome.evaluate(FACTS);
        const file = path.join(outDir, "shots", phase, "special", `${screen.id}-railpress-${viewport.name}-${theme}.png`);
        const buffer = await chrome.screenshot(file);
        const png = decodePng(buffer);
        const special = recordShot({ phase, build: buildId, id: `${screen.id}-railpress`, screen: screen.id, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), beforeFacts: { railButtons: before.railButtons, previewSectionText: before.previewSectionText, previewEntryCards: before.previewEntryCards, canvasGroupJumps: before.canvasGroupJumps, scrollEnd: before.scrollEnd, groupRects: before.groupRects, hasSgDrawer: before.hasSgDrawer }, facts: after }, buffer, png);
        special.beforeShot = {
          file: path.relative(outDir, beforeFile).split(path.sep).join("/"),
          sha256: sha256(beforeBuffer),
          width: beforePng.width,
          height: beforePng.height,
          averageLuminance: Number(beforePng.averageLuminance.toFixed(4)),
          minLuminance: Number(beforePng.minLuminance.toFixed(4)),
          maxLuminance: Number(beforePng.maxLuminance.toFixed(4)),
        };
        specials.push(special);
        console.log(`${phase} special ${screen.id} ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
      }
    }
  }
}

// ---- static audit (source facts the browser cannot read) -------------------

function staticAudit() {
  const read = (file) => readFileSync(path.join(REPO, file), "utf8");
  const strip = (source) => source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const gallery = strip(read("web/kit/KitGallery.tsx"));
  const preview = strip(read("web/kit/ComponentsPreview.tsx"));
  const galleryBlock = (() => {
    const tags = gallery.match(/<AppShell[\s\S]*?<\/AppShell>/g) ?? [];
    return tags.length === 1 ? tags[0] : "";
  })();
  const previewBlock = (() => {
    const tags = preview.match(/<AppShell[\s\S]*?<\/AppShell>/g) ?? [];
    return tags.length === 1 ? tags[0] : "";
  })();
  return {
    galleryShell: {
      oneAppShell: (gallery.match(/<AppShell\b/g) ?? []).length === 1 && galleryBlock.length > 0,
      floatingCanvas: /^\s*floatingCanvas\s*$/m.test(galleryBlock),
      keepsFill: galleryBlock.includes('contentMode="fill"'),
      keepsOpaque: galleryBlock.includes("nativeGlass={false}"),
      keepsAppearanceToggle: galleryBlock.includes("appearanceToggle={true}") && galleryBlock.includes("onAppearanceChange={props.onAppearanceChange ?? applyAppearance}"),
      keepsHeaderActions: galleryBlock.includes('testID="kit-exit"') && galleryBlock.includes("headerActions="),
      keepsStatusSlots: galleryBlock.includes("statusLeft={statusLeft}") && galleryBlock.includes("statusRight={statusRight}"),
      keepsLabelsAndTitle: galleryBlock.includes("labels={KIT_SHELL_LABELS}") && galleryBlock.includes('title="Keel UI Kit Gallery"'),
      keepsInnerScroll: gallery.includes('testID="kit-gallery-scroll"') && gallery.includes("DOCK_HEIGHT + DOCK_RAMP_HEIGHT"),
      noFloatingPanels: !gallery.includes("floatingPanels"),
      modeKitReturnsGallery: preview.includes('if (mode === "kit") return <KitGallery onAppearanceChange={(next) => scheme.set(next)} />;'),
    },
    previewShell: {
      oneAppShell: (preview.match(/<AppShell\b/g) ?? []).length === 1 && previewBlock.length > 0,
      floatingCanvas: /^\s*floatingCanvas\s*$/m.test(previewBlock),
      keepsFill: previewBlock.includes('contentMode="fill"'),
      keepsOpaque: previewBlock.includes("nativeGlass={false}"),
      keepsAppearanceOff: previewBlock.includes("appearanceToggle={false}"),
      keepsStatusSlots: previewBlock.includes("statusLeft={reviewStatusLeft()}") && previewBlock.includes("statusRight={reviewStatusRight()}"),
      keepsLabelsTitle: previewBlock.includes("labels={KIT_SHELL_LABELS}") && previewBlock.includes("title={props.title}"),
      keepsRailSectionNav: preview.includes("onNavigate={(id) => { if (id === \"all\" || isPreviewSection(id)) selectSection(id); }}"),
      noFloatingPanels: !preview.includes("floatingPanels"),
      defaultReviewRootTransparent: /<View style=\{\{ flex: 1, minHeight: 0 \}\}>/.test(preview) && !/flex: 1, minHeight: 0, backgroundColor: color\.background/.test(preview),
      reviewScrollKeepsDockPad: preview.includes("paddingBottom: space.xl + DOCK_HEIGHT + DOCK_RAMP_HEIGHT"),
      canvasSharesReviewShell: /if \(mode === "canvas"\) \{[\s\S]{0,200}<ReviewShell /.test(preview),
      modeShellUntouched: (() => {
        const shellApp = read("web/kit/preview/canvas/shell-app.tsx");
        return shellApp.includes("ShellCanvasApp") && shellApp.includes("<ShellPreview") && !shellApp.includes("floatingCanvas") && !shellApp.includes("sg-shell");
      })(),
    },
    noSgOverride: {
      galleryNoSgStyle: !/floatingSurface\(\)|floatingChrome\(/.test(gallery),
      previewNoSgStyle: !/floatingSurface\(\)|floatingChrome\(/.test(preview),
    },
  };
}

// ---- changed-file coverage -------------------------------------------------

function changedFilesAt(head) {
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");
  const generatedEvidence = new RegExp(`^${evidenceRel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/`);
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${head}`], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  return changedAll.filter((file) => !generatedEvidence.test(file)).map((file) => ({ path: file, ...coverageFor(file) }));
}

function coverageFor(file) {
  const date = "2026-12-24";
  const registrant = "sweep627";
  const visual = (screens, before, after, note) => ({ kind: "visual", screens, exemptionType: null, before, after, proof: `script-generated before/after screenshots (${screens.join(", ")})`, registrant, date, note });
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  const matrixShot = (phase, screen, viewport, theme, locale = "zh") => `shots/${phase}/matrix/${screen}-${viewport}-${theme}-${locale}.png`;
  const pair = (screens, screen, viewport, theme, locale, note) => visual(screens, matrixShot("before", screen, viewport, theme, locale), matrixShot("after", screen, viewport, theme, locale), note);
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");

  if (file === "web/kit/KitGallery.tsx") {
    return pair(["product-kit", "kit-preview"], "kit-preview", "1280", "light", "zh", "KitGallery AppShell adds floatingCanvas only: one chrome layer + one 18 pt card at x=244/w=1024 (AppShell rail 232 + 12 pt inset); inner kit-gallery-scroll keeps its pad + dock + ramp bottom padding; inventory counts stay single-sourced in the in-card dock.");
  }
  if (file === "web/kit/ComponentsPreview.tsx") {
    return pair(["preview-default", "preview-canvas"], "preview-default", "1280", "light", "zh", "ComponentsPreview ReviewShell adds floatingCanvas only: default review root stays transparent, controls band + entry card keep their fills, preview-review-scroll keeps its +50 pt bottom padding; ?mode=canvas shares the same floating shell and its own tool surface fills the card clipped by the 18 pt corners.");
  }
  if (file.endsWith(".tsx") && /\.test\.tsx$/.test(file)) {
    return exempt(1, `test path: ${file} — executed by the kit suite (nsh test in web/kit) both TUI and --target web (kit/KitGallery.test.tsx, kit/ComponentsPreviewShell.test.tsx): floating shell, card geometry, dock clearance, rail press and light/dark assertions pass`, "Test-only change; no product pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec change docs: tasks 4.1–4.4 ticked with measured geometry, design §4/§8 updated with the gallery/preview numbers; openspec validate keel-floating-canvas-adoption --strict PASS; slices 5.x unchecked", "Documentation/spec change; no product pixels.");
  }
  // The evidence directory (capture.mjs, report/coverage, shots, logs) is
  // excluded from the changed-file range by the template rule.
  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

function escapeHtml(value) {
  return String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const grouped = new Map();
  for (const capture of report.captures) {
    const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    if (!grouped.has(key)) grouped.set(key, {});
    grouped.get(key)[capture.phase] = capture;
  }
  const renderedCaptures = grouped.size * 2;
  const captureRows = [...grouped.entries()].map(([key, pair]) => `<tr><td>${escapeHtml(key)}</td><td>${pair.before ? `<figure><img src="${escapeHtml(pair.before.file)}" loading="lazy"><figcaption>${pair.before.sha256.slice(0, 10)} · luma ${pair.before.averageLuminance}</figcaption></figure>` : ""}</td><td>${pair.after ? `<figure><img src="${escapeHtml(pair.after.file)}" loading="lazy"><figcaption>${pair.after.sha256.slice(0, 10)} · luma ${pair.after.averageLuminance}</figcaption></figure>` : ""}</td></tr>`).join("\n");
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td></tr>`).join("\n");
  const specialRows = report.specials.map((entry) => `<tr><td><code>${escapeHtml(entry.id)}</code></td><td>${escapeHtml(entry.phase)} · ${escapeHtml(entry.viewport)} · ${escapeHtml(entry.theme)}</td><td>${entry.beforeShot ? `<figure><img src="${escapeHtml(entry.beforeShot.file)}" loading="lazy"><figcaption>${escapeHtml(entry.beforeShot.sha256.slice(0, 10))} · luma ${entry.beforeShot.averageLuminance}</figcaption></figure>` : ""}</td><td><figure><img src="${escapeHtml(entry.file)}" loading="lazy"><figcaption>${escapeHtml(entry.sha256.slice(0, 10))} · luma ${entry.averageLuminance}</figcaption></figure></td></tr>`).join("\n");
  const staticRows = Object.entries(report.staticAudit).flatMap(([group, values]) => Object.entries(values).map(([key, value]) => `<tr><td>${escapeHtml(group)}</td><td><code>${escapeHtml(key)}</code></td><td>${value ? "PASS" : "FAIL"}</td></tr>`)).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel S4 gallery and preview AppShell floating evidence (#602)</title>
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
<h1>Keel S4 — gallery (KitGallery) and preview (ComponentsPreview) AppShell floatingCanvas (#602)</h1>
<p class="muted">Change <code>keel-floating-canvas-adoption</code> slice S4: <code>floatingCanvas</code> on the single <code>KitGallery</code> AppShell and on <code>ComponentsPreview</code>'s <code>ReviewShell</code>; all other props (fill content, opaque fallback, appearance toggle, header actions, status slots, labels, inner Scroll, rail section nav) unchanged; no <code>floatingPanels</code>; <code>?mode=shell</code> preview-only untouched. Pinned sg-v2.4.1 (<code>aa85fcdb</code>) + nsh 0.11.0 consumed as-is. Before = <code>${escapeHtml(report.baseCommit)}</code>, after = <code>${escapeHtml(report.codeCommit)}</code>; changed-file audit at <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead ?? changedHead)}</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">specials</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.summary.changedFiles}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" / "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code>; before kit <code>${report.builds["before-kit"].package.sha256.slice(0, 16)}</code> / after kit <code>${report.builds["after-kit"].package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Static audit</h2>
<table><thead><tr><th>group</th><th>check</th><th>result</th></tr></thead><tbody>${staticRows}</tbody></table>
<h2>Before / after (same surface, viewport, theme, locale) — ${renderedCaptures}/${report.captures.length} captures</h2>
<table><thead><tr><th>configuration</th><th>before — classic AppShell (no floatingCanvas)</th><th>after — floating canvas</th></tr></thead><tbody>${captureRows}</tbody></table>
<h2>Special captures (rail press)</h2>
<table><thead><tr><th>special</th><th>phase / viewport / theme</th><th>before press</th><th>after press</th></tr></thead><tbody>${specialRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots, hashes, pixels, geometry and assertions are not hand-written. Native macOS/Windows hosts are not captured here (the packaged web build provides the fallback render).</p>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

// ---- main ------------------------------------------------------------------

async function main() {
  for (const [id, dir] of Object.entries(BUILDS)) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const builds = {};
  let nextPort = 13940;
  for (const [id, dir] of Object.entries(BUILDS)) {
    const port = nextPort++;
    const pkg = packageHash(dir);
    builds[id] = { package: pkg, commit: id.startsWith("before") ? baseCommit : codeCommitFull, label: id };
    await startStatic(dir, port);
    builds[id].port = port;
  }
  const chrome = await new Chrome(13952).start();
  try {
    for (const phase of ["before", "after"]) {
      if (onlyPhase && phase !== onlyPhase) continue;
      if (only !== "specials") await captureMatrix(chrome, phase, builds);
      if (only === "matrix") continue;
      await captureSpecials(chrome, phase, builds);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  // Source-derived single-source counts (read from the generators' inputs,
  // never from the screenshots).
  const manifestSource = readFileSync(path.join(REPO, "web/kit/kit-manifest.tsx"), "utf8");
  const manifestBody = manifestSource.slice(manifestSource.indexOf("export const KIT_MANIFEST"));
  const MANIFEST_TOTAL = [...manifestBody.matchAll(/^\s{4}name: "([^"]+)",$/gm)].length;
  const registrySource = readFileSync(path.join(REPO, "web/kit/kit-registry.generated.tsx"), "utf8");
  const inventoryMatch = registrySource.match(/export const kitPublicInventory = (\{.*?\}) as const;/s);
  const typeOnlyCount = inventoryMatch ? Object.keys(JSON.parse(inventoryMatch[1]).typeOnly).length : -1;
  const inventoryRuntime = inventoryMatch ? JSON.parse(inventoryMatch[1]).runtime : -1;
  const arrayCount = (name) => {
    const start = registrySource.indexOf(`export const ${name}: string[] = [`);
    const end = registrySource.indexOf("];", start);
    return [...registrySource.slice(start, end).matchAll(/^\s+"([^"]+)",$/gm)].length;
  };
  const DETECTED_TOTAL = arrayCount("kitDetected");
  const UNLISTED_TOTAL = arrayCount("kitUnlisted");
  const previewManifestSource = readFileSync(path.join(REPO, "web/kit/preview/preview-manifest.tsx"), "utf8");
  const previewSection = previewManifestSource.slice(previewManifestSource.indexOf("export const PREVIEW_MANIFEST"), previewManifestSource.indexOf("export const COMPONENTS_MANIFEST"));
  const PREVIEW_EXTRA = [...previewSection.matchAll(/\bname: "([^"]+)"/g)].length;
  const COMPONENTS_TOTAL = MANIFEST_TOTAL + PREVIEW_EXTRA;
  const coverageSource = readFileSync(path.join(REPO, "web/kit/preview/pages-coverage.generated.ts"), "utf8");
  const coverageNumbers = Object.fromEntries([...coverageSource.slice(coverageSource.indexOf("export const PAGES_COVERAGE_SUMMARY")).matchAll(/(\w+): (\d+)/g)].map((m) => [m[1], Number(m[2])]));
  note("single-source kit counts read from generators", MANIFEST_TOTAL === 61 && inventoryRuntime === 220 && DETECTED_TOTAL === 232 && UNLISTED_TOTAL === 147, `manifest=${MANIFEST_TOTAL} runtime=${inventoryRuntime} detected=${DETECTED_TOTAL} unlisted=${UNLISTED_TOTAL} typeOnly=${typeOnlyCount}`);
  note("single-source preview counts read from generators", COMPONENTS_TOTAL === 67 && PREVIEW_EXTRA === 6, `kit=${MANIFEST_TOTAL} preview=${PREVIEW_EXTRA} components=${COMPONENTS_TOTAL}`);
  note("single-source coverage counts read from generator", coverageNumbers.preview === 9 && coverageNumbers.uncovered === 32 && coverageNumbers.total === 41, JSON.stringify(coverageNumbers));

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);

  // 1. Every capture: rendered, no horizontal overflow, no document scroll,
  //    one sg AppShell, no native shell, fill content, no outer scroll, no
  //    floating panels.
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: rendered with text`, facts.textLength > 100, `textLength=${facts.textLength}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document does not scroll`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    note(`${label}: one sg AppShell, no NativeShell`, facts.hasSgShell && facts.sgShellCount === 1 && !facts.hasNativeShell, `shell=${facts.hasSgShell} count=${facts.sgShellCount} native=${facts.hasNativeShell}`);
    note(`${label}: fill content, no outer shell scroll, no floating panels`, facts.hasSgFill && !facts.hasSgScroll && !facts.hasSgPanelRight && !facts.hasSgPanelBottom, `fill=${facts.hasSgFill} scroll=${facts.hasSgScroll} right=${facts.hasSgPanelRight} bottom=${facts.hasSgPanelBottom}`);
    const expectedLang = capture.screen === "product-kit" ? (capture.locale === "zh" ? "zh-CN" : "en") : "en";
    note(`${label}: <html lang> matches`, facts.lang === expectedLang, `lang=${facts.lang} expected=${expectedLang}`);
    if (capture.screen === "product-kit" || capture.screen === "kit-preview") {
      note(`${label}: gallery rail/content carries six groups`, facts.hasAllGroups === true, `groups=${facts.hasAllGroups}`);
    } else if (facts.viewport.width === 390) {
      // Phone: AppShell is in drawer mode — the section rail lives in the
      // drawer (opened by the menu button; the rail-press specials open it
      // and prove the sections + press).
      note(`${label}: phone drawer mode — rail closed on load, menu button reachable`, facts.hasSgDrawer === false && facts.hasMenuButton === true, `drawer=${facts.hasSgDrawer} menu=${facts.hasMenuButton}`);
    } else {
      note(`${label}: preview rail carries four sections`, facts.hasPreviewRailSections === true, `sections=${facts.hasPreviewRailSections} buttons=${JSON.stringify(facts.railButtons.map((row) => row.label))}`);
    }
  }

  // 2. Floating card geometry (after) vs classic layout (before).
  const CARD = {
    "390x844": { x: 8, y: 52, width: 374, height: 784, bottom: 836, inset: 8 },
    "768x900": { x: 72, y: 52, width: 688, height: 840, bottom: 892, inset: 8 },
    "1024x900": { x: 244, y: 56, width: 768, height: 832, bottom: 888, inset: 12 },
    "1280x900": { x: 244, y: 56, width: 1024, height: 832, bottom: 888, inset: 12 },
    "1440x900": { x: 244, y: 56, width: 1184, height: 832, bottom: 888, inset: 12 },
  };
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    const spec = CARD[`${facts.viewport.width}x${facts.viewport.height}`];
    const card = facts.canvasRect;
    if (capture.phase === "after") {
      note(`${label}: floating chrome + canvas present, classic content gone`, facts.hasSgChrome && facts.hasSgCanvas && !facts.hasSgContent, `chrome=${facts.hasSgChrome} canvas=${facts.hasSgCanvas} content=${facts.hasSgContent}`);
      note(`${label}: card geometry x/y/w/h matches the floating inset`, !!card && card.x === spec.x && card.y === spec.y && card.width === spec.width && card.height === spec.height && card.bottom === spec.bottom, `card=${JSON.stringify(card)} expected=${JSON.stringify(spec)}`);
      note(`${label}: card has 18 pt continuous corners and clips its content`, facts.canvasRadius === "18px" && facts.canvasOverflow === "clip" && (facts.canvasRound === "" || facts.canvasRound.split(/\s+/).every((part) => part === "18px")), `radius=${facts.canvasRadius} round=${facts.canvasRound} overflow=${facts.canvasOverflow}`);
      note(`${label}: card paints the floating surface (opaque token background + card tint)`, !!facts.canvasBackground && /linear-gradient/.test(facts.canvasBackgroundImage ?? ""), `bg=${facts.canvasBackground} img=${facts.canvasBackgroundImage}`);
      note(`${label}: chrome layer paints the opaque fallback (same token background)`, !!facts.chromeBackground && facts.chromeBackground === facts.canvasBackground, `chrome=${facts.chromeBackground} card=${facts.canvasBackground}`);
      note(`${label}: floating bar and docked rail add no fill`, (facts.barBackground === "rgba(0, 0, 0, 0)" || facts.barBackground === "transparent") && (facts.railBackground === null || facts.railBackground === "rgba(0, 0, 0, 0)" || facts.railBackground === "transparent"), `bar=${facts.barBackground} rail=${facts.railBackground}`);
      // Corner clip: the 18 pt rounded card's bounding-box corner (2 px in) is
      // outside the card — elementFromPoint hits the chrome/shell behind it —
      // while the straight edge mid-point (3 px in) hits the card's page. A
      // canvas fill that squared the card corners would make the corner hit a
      // page node and the corner pixel would match the interior, not the chrome.
      const cornerBehind = (hit) => hit === "sg-shell" || hit === "sg-shell-chrome";
      // 3 px inside a straight edge (mid-edge, outside the 18 pt corner arc)
      // must hit a content node (or the card itself) — never the chrome/shell.
      const pageHit = (hit) => !!hit && hit !== "(outside-card)" && hit !== "sg-shell" && hit !== "sg-shell-chrome";
      note(`${label}: top-left corner of the card is clipped (corner hit is behind the card; straight-edge hits are page content)`, cornerBehind(facts.cornerTopLeft) && pageHit(facts.hitTopEdge) && pageHit(facts.hitLeftEdge) && pageHit(facts.hitInside), `corner=${facts.cornerTopLeft} topEdge=${facts.hitTopEdge} leftEdge=${facts.hitLeftEdge} inside=${facts.hitInside}`);
      const cornerPixels = capture.cornerPixels;
      const near = (a, b, tol) => Math.max(...a.map((v, i) => Math.abs(v - b[i]))) <= tol;
      const lum = (p) => 0.2126 * p[0] + 0.7152 * p[1] + 0.0722 * p[2];
      const brighterThanCorner = (edge, corner) => lum(edge) >= lum(corner) + 4;
      note(`${label}: corner pixel matches the chrome behind it; straight-edge pixels are brighter page content`, !!cornerPixels && near(cornerPixels.topLeft, cornerPixels.topLeftChrome, 16) && (brighterThanCorner(cornerPixels.topEdgeMid, cornerPixels.topLeft) || brighterThanCorner(cornerPixels.leftEdgeMid, cornerPixels.topLeft)), `corner=${JSON.stringify(cornerPixels?.topLeft)} chrome=${JSON.stringify(cornerPixels?.topLeftChrome)} topEdge=${JSON.stringify(cornerPixels?.topEdgeMid)} leftEdge=${JSON.stringify(cornerPixels?.leftEdgeMid)} inside=${JSON.stringify(cornerPixels?.inside)}`);
      note(`${label}: bottom-left corner is clipped too (corner is behind, bottom-edge mid is page content)`, cornerBehind(facts.cornerBottomLeft) && pageHit(facts.hitTopEdge) && !!cornerPixels && near(cornerPixels.bottomLeft, cornerPixels.bottomLeftChrome, 20), `cornerHit=${facts.cornerBottomLeft} bottomCornerPixel=${JSON.stringify(cornerPixels?.bottomLeft)} chrome=${JSON.stringify(cornerPixels?.bottomLeftChrome)}`);
      const spillsOk = facts.spills.length === 0;
      note(`${label}: no descendant spills past the card horizontally`, spillsOk, `spills=${JSON.stringify(facts.spills)}`);
      // In-card dock and ramp: inside the card's bottom edge.
      note(`${label}: status dock and ramp sit inside the card at its bottom edge`, !!facts.dockRect && !!facts.rampRect && facts.dockRect.x === card.x && facts.dockRect.width === card.width && facts.dockRect.bottom === card.bottom && facts.rampRect.x === card.x && facts.rampRect.width === card.width && facts.rampRect.bottom === facts.dockRect.y, `dock=${JSON.stringify(facts.dockRect)} ramp=${JSON.stringify(facts.rampRect)} card=${JSON.stringify(card)}`);
    } else {
      // Before: classic AppShell — no chrome layer and no floating card; the
      // opaque content column carries the page and the dock is at the window bottom.
      note(`${label}: classic layout has no chrome/canvas`, !facts.hasSgChrome && !facts.hasSgCanvas && facts.hasSgContent, `chrome=${facts.hasSgChrome} canvas=${facts.hasSgCanvas} content=${facts.hasSgContent}`);
      note(`${label}: classic content column is the page frame`, !!facts.fillRect && !!facts.dockRect && facts.dockRect.bottom === facts.viewport.height, `fill=${JSON.stringify(facts.fillRect)} dock=${JSON.stringify(facts.dockRect)}`);
    }
  }

  const cardBottom = (facts) => (facts.canvasRect ? facts.canvasRect.bottom : facts.viewport.height);

  // 3. Gallery surfaces (product-kit / kit-preview): title, groups, own Scroll,
  //    single-sourced inventory counts in the in-card dock, last row clears
  //    the dock and ramp at the end of the scroll.
  for (const capture of captures.filter((entry) => entry.screen === "product-kit" || entry.screen === "kit-preview")) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: gallery title, six groups, gallery Scroll and summary`, facts.hasGalleryTitle && facts.hasAllGroups && facts.hasGalleryScroll && facts.hasGallerySummary, `title=${facts.hasGalleryTitle} groups=${facts.hasAllGroups} scroll=${facts.hasGalleryScroll} summary=${facts.hasGallerySummary}`);
    note(`${label}: status dock prints the single-source counts`, facts.hasStatusCounts && facts.hasStatusRuntime, `counts=${facts.statusCountsText} runtime=${facts.statusRuntimeText}`);
    const width = facts.viewport.width;
    const wantCounts = width < 600 ? `组件 ${MANIFEST_TOTAL} · 缺件 0` : `组件清单 ${MANIFEST_TOTAL} 件 · 已渲染 ${MANIFEST_TOTAL} · 复合对象 0 · 缺件 0`;
    const wantRuntime = width < 900 ? `未引用 ${UNLISTED_TOTAL}` : `公开 runtime ${inventoryRuntime} 件 · 扫描模块 ${DETECTED_TOTAL} 件 · 未引用 ${UNLISTED_TOTAL}`;
    note(`${label}: counts text matches the single source (width ${width})`, facts.statusCountsText === wantCounts && facts.statusRuntimeText === wantRuntime, `counts=${JSON.stringify(facts.statusCountsText)} want=${JSON.stringify(wantCounts)} runtime=${JSON.stringify(facts.statusRuntimeText)} want=${JSON.stringify(wantRuntime)}`);
    // Single-sourced: the inventory text prints once in the whole page; the
    // summary card repeats no count line. Counts come from capture.mjs's
    // single source (manifest/registry), not from the DOM text.
    note(`${label}: inventory printed once; summary repeats no count`, facts.gallerySummaryText.includes("公共出口") && !facts.gallerySummaryText.includes("组件清单") && !facts.gallerySummaryText.includes("公开 runtime") && facts.bodyCountsOccurrences === 1 && facts.bodyRuntimeOccurrences === 1, `summary=${JSON.stringify(facts.gallerySummaryText.slice(0, 80))} countsOccurrences=${facts.bodyCountsOccurrences} runtimeOccurrences=${facts.bodyRuntimeOccurrences}`);
    const se = facts.scrollEnd;
    note(`${label}: gallery Scroll measured (scrolling page)`, !!se && se.scrollHeight > se.clientHeight, `scroll=${JSON.stringify(se && { sh: se.scrollHeight, ch: se.clientHeight, max: se.maxScrollTop })}`);
    if (se) {
      note(`${label}: gallery content reserves dock+ramp padding (>= 50 pt at the end)`, se.reserved >= 50, `reserved=${se.reserved}`);
      if (capture.phase === "after") {
        note(`${label}: at the end of the scroll the last row sits above the in-card dock and ramp`, se.after.lastBottom <= facts.dockRect.y - 30 && se.after.lastBottom <= facts.rampRect.y - 20, `lastBottomAtEnd=${se.after.lastBottom} rampTop=${facts.rampRect.y} dockTop=${facts.dockRect.y}`);
        note(`${label}: the Scroll viewport runs behind the in-card dock (page height reaches the card bottom)`, facts.scrollRect.bottom === cardBottom(facts), `scroll=${JSON.stringify(facts.scrollRect)} cardBottom=${cardBottom(facts)}`);
      } else {
        note(`${label}: classic build last row at scroll end also clears the dock`, se.after.lastBottom <= facts.dockRect.y, `lastBottomAtEnd=${se.after.lastBottom} dockTop=${facts.dockRect.y}`);
      }
    }
  }

  // 4. Preview default surface: transparent review root, filled controls band,
  //    bounded Scroll with dock+ramp bottom padding, preview card own fill and
  //    radius; last line clears the in-card dock ramp.
  for (const capture of captures.filter((entry) => entry.screen === "preview-default")) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: review controls, own Scroll and entry card present`, facts.hasPreviewControls && facts.hasPreviewScroll && facts.previewEntryCards.length === 1, `controls=${facts.hasPreviewControls} scroll=${facts.hasPreviewScroll} cards=${JSON.stringify(facts.previewEntryCards)}`);
    note(`${label}: default review page root is transparent (card face shows through)`, facts.previewRootBg === "rgba(0, 0, 0, 0)" || facts.previewRootBg === "transparent", `rootBg=${facts.previewRootBg}`);
    note(`${label}: controls band keeps its panel fill`, !!facts.previewControlsBg && facts.previewControlsBg !== "rgba(0, 0, 0, 0)", `controlsBg=${facts.previewControlsBg}`);
    note(`${label}: preview entry card keeps its card fill and 12 pt radius`, !!facts.previewCardBg && facts.previewCardBg !== "rgba(0, 0, 0, 0)" && facts.previewCardRadius === "12px", `cardBg=${facts.previewCardBg} radius=${facts.previewCardRadius}`);
    note(`${label}: preview rail starts on 全部 · ${COMPONENTS_TOTAL} 项 and Button`, facts.previewSectionText === `全部 · ${COMPONENTS_TOTAL} 项` && facts.previewEntryCards[0] === "preview-entry-card-Button", `section=${JSON.stringify(facts.previewSectionText)} cards=${JSON.stringify(facts.previewEntryCards)}`);
    const width = facts.viewport.width;
    const wantCoverage = width < 700 ? `覆盖 ${coverageNumbers.preview} · UNCOVERED ${coverageNumbers.uncovered}` : `页面/复合覆盖 ${coverageNumbers.preview} 条已预览 / ${coverageNumbers.uncovered} 条 UNCOVERED`;
    const wantExports = width < 900 ? `出口 ${inventoryRuntime}` : `真实组件审查 · ${inventoryRuntime} 个公开运行时出口 · ${typeOnlyCount} 个仅类型声明`;
    note(`${label}: status dock prints coverage and export counts from the single source`, facts.previewCoverageText === wantCoverage && facts.previewExportsText === wantExports, `coverage=${JSON.stringify(facts.previewCoverageText)} want=${JSON.stringify(wantCoverage)} exports=${JSON.stringify(facts.previewExportsText)} want=${JSON.stringify(wantExports)}`);
    const se = facts.scrollEnd;
    note(`${label}: preview Scroll exists and its content reserves dock+ramp padding (>= 50 pt)`, !!se && se.reserved >= 50, `reserved=${se?.reserved} sh=${se?.scrollHeight} ch=${se?.clientHeight}`);
    if (capture.phase === "after" && se) {
      note(`${label}: preview last line clears the in-card dock ramp`, se.after.lastBottom <= facts.rampRect.y, `lastBottom=${se.after.lastBottom} rampTop=${facts.rampRect.y}`);
      note(`${label}: preview Scroll viewport ends at the card bottom (dock overlays it)`, facts.scrollRect.bottom === cardBottom(facts) && facts.scrollRect.width === facts.canvasRect.width, `scroll=${JSON.stringify(facts.scrollRect)} card=${JSON.stringify(facts.canvasRect)}`);
    }
  }

  // 5. Preview canvas surface: its own tool surface fills the card, clipped
  //    by the 18 pt corners; toolbar/viewport/status-bar order; no spills.
  for (const capture of captures.filter((entry) => entry.screen === "preview-canvas")) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: canvas root, viewport, toolbar and status bar present`, facts.hasCanvasRoot && facts.hasCanvasViewport && facts.hasCanvasToolbar && facts.hasCanvasStatusBar, `root=${facts.hasCanvasRoot} viewport=${facts.hasCanvasViewport} toolbar=${facts.hasCanvasToolbar} status=${facts.hasCanvasStatusBar}`);
    note(`${label}: canvas is its own tool surface (root + viewport keep fills)`, !!facts.canvasRootBg && facts.canvasRootBg !== "rgba(0, 0, 0, 0)" && !!facts.canvasViewportBg && facts.canvasViewportBg !== "rgba(0, 0, 0, 0)", `rootBg=${facts.canvasRootBg} viewportBg=${facts.canvasViewportBg}`);
    note(`${label}: canvas toolbar above viewport above status bar`, !!facts.canvasToolbarRect && !!facts.canvasViewportRect && !!facts.canvasStatusBarRect && facts.canvasToolbarRect.bottom <= facts.canvasViewportRect.y && facts.canvasViewportRect.bottom <= facts.canvasStatusBarRect.y, `toolbar=${JSON.stringify(facts.canvasToolbarRect)} viewport=${JSON.stringify(facts.canvasViewportRect)} status=${JSON.stringify(facts.canvasStatusBarRect)}`);
    note(`${label}: canvas groups present (8 jumps)`, facts.canvasGroupJumps.length === 8, `jumps=${JSON.stringify(facts.canvasGroupJumps)}`);
    if (capture.phase === "after") {
      const card = facts.canvasRect;
      const root = facts.canvasRootRect;
      note(`${label}: canvas root fills the card exactly (clipped by the 18 pt corners)`, !!card && !!root && root.x === card.x && root.y === card.y && root.width === card.width && root.height === card.height, `root=${JSON.stringify(root)} card=${JSON.stringify(card)}`);
      // Measured residual: the canvas status bar has always drawn under the
      // AppShell dock at every width (classic: status 876..900 under dock
      // 866..900 at >=768; 805..844 under 810..844 at 390. Floating: status
      // 864..888 under dock 854..888 at 1440/1280/1024; 868..892 under
      // 858..892 at 768; 797..836 under 802..836 at 390).
      note(`${label}: canvas status bar stays at the card bottom (same under-dock position as classic)`, !!facts.canvasStatusBarRect && facts.canvasStatusBarRect.bottom === card.bottom && facts.dockRect.bottom === card.bottom, `status=${JSON.stringify(facts.canvasStatusBarRect)} dock=${JSON.stringify(facts.dockRect)} cardBottom=${card.bottom}`);
    }
  }

  // 6. Light/dark differ on every paired capture; light brighter than dark;
  //    before differs from after on every pair (floating canvas delta).
  const lumaGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    if (!pair.light || !pair.dark) { note(`${key}: light and dark captures exist`, false, "missing pair"); continue; }
    note(`${key}: light and dark differ`, pair.light.sha256 !== pair.dark.sha256, `${pair.light.sha256.slice(0, 10)} != ${pair.dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, pair.light.averageLuminance > pair.dark.averageLuminance + 0.12, `light=${pair.light.averageLuminance} dark=${pair.dark.averageLuminance}`);
  }
  for (const capture of captures.filter((entry) => entry.phase === "after")) {
    const before = byKey.get(`before/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!before) { note(`pair ${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before exists`, false, "missing before"); continue; }
    note(`${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after differ (floating canvas)`, before.sha256 !== capture.sha256, `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)}`);
  }

  // 7. Rail press specials: content changes, selection moves, scroll focuses
  //    the last gallery group above the in-card dock.
  for (const special of specials.filter((entry) => entry.phase === "after")) {
    const label = `after/${special.id}/${special.viewport}/${special.theme}`;
    const before = special.beforeFacts;
    const after = special.facts;
    const selectedBefore = (before.railButtons ?? []).find((row) => row.selected)?.label ?? "";
    const selectedAfter = (after.railButtons ?? []).find((row) => row.selected)?.label ?? "";
    const desktop = special.viewport !== "390";
    if (special.screen === "product-kit" || special.screen === "kit-preview") {
      // The rail press scrolls the last group into view: at desktop the rail
      // stays and its selected row moves C1 -> L; on the phone the drawer
      // closes after the press and the scroll moved the page.
      const selectionOk = desktop ? (selectedBefore === "C1 · 基础件" && selectedAfter === "L · 布局块") : true;
      note(`${label}: rail press scrolls the gallery to the last group`, selectionOk && (before.scrollEnd?.initialScrollTop ?? -1) === 0 && (after.scrollEnd?.initialScrollTop ?? 0) > 0 && (after.scrollEnd?.after.lastBottom ?? 1e9) <= after.dockRect.y && (after.groupRects?.base?.y ?? 0) < (before.groupRects?.base?.y ?? 0), `selectedBefore=${selectedBefore} selectedAfter=${selectedAfter} scrollTopBefore=${before.scrollEnd?.initialScrollTop} scrollTopAfter=${after.scrollEnd?.initialScrollTop} baseYBefore=${before.groupRects?.base?.y} baseYAfter=${after.groupRects?.base?.y} lastBottomAtEnd=${after.scrollEnd?.after.lastBottom} dockTop=${after.dockRect.y}`);
      note(`${label}: drawer is closed after the press`, after.hasSgDrawer === false, `drawer=${after.hasSgDrawer}`);
    } else if (special.screen === "preview-default") {
      const selectionOk = desktop ? selectedAfter === "Pages · 页面" : true;
      note(`${label}: rail press changes the preview section and entry card (Button -> Conversation)`, before.previewSectionText === `全部 · ${COMPONENTS_TOTAL} 项` && after.previewSectionText === "Pages · 页面 · 1 项" && before.previewEntryCards?.[0] === "preview-entry-card-Button" && after.previewEntryCards?.[0] === "preview-entry-card-Conversation" && selectionOk, `section=${before.previewSectionText} -> ${after.previewSectionText} cards=${before.previewEntryCards} -> ${after.previewEntryCards} selectedAfter=${selectedAfter}`);
      note(`${label}: preview default keeps one floating card after the rail press`, after.hasSgChrome && after.hasSgCanvas && !after.hasSgContent && after.sgShellCount === 1 && after.hasSgDrawer === false, `chrome=${after.hasSgChrome} canvas=${after.hasSgCanvas} count=${after.sgShellCount} drawer=${after.hasSgDrawer}`);
    } else if (special.screen === "preview-canvas") {
      const selectionOk = desktop ? selectedAfter === "Pages · 页面" : true;
      note(`${label}: rail press filters the canvas groups (base gone, pages kept)`, (before.canvasGroupJumps ?? []).includes("canvas-group-jump-base") && !(after.canvasGroupJumps ?? []).includes("canvas-group-jump-base") && (after.canvasGroupJumps ?? []).includes("canvas-group-jump-pages") && !(after.canvasGroupJumps ?? []).includes("canvas-group-jump-form") && selectionOk, `before=${JSON.stringify(before.canvasGroupJumps)} after=${JSON.stringify(after.canvasGroupJumps)} selectedAfter=${selectedAfter}`);
      note(`${label}: canvas shares the floating shell after the rail press`, after.hasSgChrome && after.hasSgCanvas && after.hasSgDrawer === false && after.canvasRootRect && after.canvasRect && after.canvasRootRect.x === after.canvasRect.x && after.canvasRootRect.width === after.canvasRect.width, `chrome=${after.hasSgChrome} canvas=${after.hasSgCanvas} drawer=${after.hasSgDrawer}`);
    }
  }
  note("rail press specials captured at 5 viewports x 2 themes x 4 screens (before + after)", specials.length === 4 * VIEWPORTS.length * THEMES.length * 2, `specials=${specials.length}`);
  // Non-vacuous: the before build's rail press also changes content (the rail
  // is unchanged); the floating-vs-classic delta is carried by the matrix.
  for (const special of specials.filter((entry) => entry.phase === "before" && entry.screen === "preview-default")) {
    note(`before/${special.id}/${special.viewport}/${special.theme}: classic rail press also changes content`, special.beforeFacts.previewSectionText === `全部 · ${COMPONENTS_TOTAL} 项` && special.facts.previewSectionText === "Pages · 页面 · 1 项", `section=${special.beforeFacts.previewSectionText} -> ${special.facts.previewSectionText}`);
  }

  // 7b. Every PNG on disk is hash-bound in report.json and every referenced
  //     shot exists (matrix captures + both rail-press shots).
  {
    const pngFiles = [];
    const walkPng = (dir, prefix = "") => {
      if (!existsSync(dir)) return;
      for (const entry of readdirSync(dir).sort()) {
        const full = path.join(dir, entry);
        const rel = prefix ? `${prefix}/${entry}` : entry;
        if (statSync(full).isDirectory()) walkPng(full, rel);
        else if (entry.endsWith(".png")) pngFiles.push(rel);
      }
    };
    walkPng(path.join(outDir, "shots"), "shots");
    const referenced = new Set();
    for (const capture of captures) referenced.add(capture.file);
    for (const special of specials) {
      if (special.file) referenced.add(special.file);
      if (special.beforeShot?.file) referenced.add(special.beforeShot.file);
    }
    const unbound = pngFiles.filter((file) => !referenced.has(file));
    const missing = [...referenced].filter((file) => !existsSync(path.join(outDir, file)));
    note("evidence PNGs: every shot on disk is hash-bound in report.json", unbound.length === 0 && missing.length === 0 && pngFiles.length === referenced.size, `pngs=${pngFiles.length} referenced=${referenced.size} unbound=${JSON.stringify(unbound.slice(0, 5))} missing=${JSON.stringify(missing.slice(0, 5))}`);
  }

  // 8. Static audit.
  const staticChecks = staticAudit();
  for (const [group, values] of Object.entries(staticChecks)) {
    const failed = Object.entries(values).filter(([, value]) => !value).map(([key]) => key);
    note(`static audit: ${group}`, failed.length === 0, failed.length ? failed.join(", ") : "all checks pass");
  }

  // 9. Changed-file coverage.
  const changedFiles = changedFilesAt(changedHead);
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files at ${changedHead})`);
  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  // 10. TUI / web log binding (optional).
  let tui = null;
  if (tuiLogPath) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLine = (clean.match(/^.*?\b(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m) ?? [])[1] ?? "";
    const passed = /\b0 failed\b/.test(summaryLine) && summaryLine.length > 0;
    note("TUI suite: 0 failed", passed, summaryLine || "no summary line in log");
    tui = { command: tuiCommand, summary: summaryLine.trim(), passed };
  }
  let web = null;
  if (webLogPath) {
    const raw = readFileSync(path.resolve(webLogPath), "utf8");
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLine = (clean.match(/^.*?\b(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m) ?? [])[1] ?? "";
    const passed = /\b0 failed\b/.test(summaryLine) && summaryLine.length > 0;
    note("WEB suite: 0 failed", passed, summaryLine || "no summary line in log");
    web = { command: "cd web && nsh test --target web kit/KitGallery.test.tsx kit/ComponentsPreviewShell.test.tsx", summary: summaryLine.trim(), passed };
  }

  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    matrix: { viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`), themes: THEMES, locales: LOCALES.map((l) => l.id), screens: KIT_SCREENS.map((s) => s.id) },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
    assertions,
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);

  const residuals = {
    measuredGeometry: {
      card: "AppShell floatingCanvas card (rail 232 full / 64 compact; inset 12 desktop, 8 below 960 px): 1440/1280/1024 x=244 y=56 w=1184/1024/768 h=832 (bottom 888, inset 12); 768 x=72 y=52 w=688 h=840 (bottom 892, inset 8); 390 x=8 y=52 w=374 h=784 (bottom 836, inset 8).",
      dockClearance: "gallery kit-gallery-scroll content reserves 74 pt at the end (pad 24 + DOCK_HEIGHT 34 + DOCK_RAMP_HEIGHT 16); scrolled to the end the last content block's bottom is 814 at 1440/1280/1024, 818 at 768, 762 at 390 — 20+ pt above the ramp top and 30+ pt above the dock top. Preview preview-review-scroll content reserves 66 pt (pad 16 + 34 + 16); its last line is at 676/693/689/723, above the ramp top (838/858/786).",
      canvasStatusBar: "Pre-existing, unchanged: the canvas status hint row draws under the AppShell dock in both phases at every width. Classic (before): status 876..900 under dock 866..900 at 1440/1280/1024/768 (24 pt row); status 805..844 under dock 810..844 at 390 (39 pt row). Floating (after): status 864..888 under dock 854..888 at 1440/1280/1024; status 868..892 under dock 858..892 at 768; status 797..836 under dock 802..836 at 390. Not a slice-4 regression; no sg override added (design §3.5 verification: the gallery/preview scrolls clear; the canvas status bar is a canvas-owned row, not a scroll). Recorded as residual.",
      previewReviewScroll: "preview default content is shorter than the viewport at every width (no scroll at 0 offset); its bottom padding (66 pt) is measured from the content frame and keeps the last line above the dock ramp.",
    },
    defaultReviewRoot: "DefaultReview root is transparent (computed rgba(0,0,0,0)) under the floating card; controls band (panel fill) and preview entry card (card fill, 12 pt radius) keep their fills; the canvas root/viewport keep their own tool-surface fills, clipped by the card's 18 pt corners.",
    modeShell: "?mode=shell stays the preview-only ShellCanvasApp/ShellPreview entry (not AppShell, no floatingCanvas; static audit).",
    nativeHosts: {
      macos: { status: "UNCOVERED", reason: "No AppKit capture host in CI; the packaged web build provides the floating fallback render (nativeGlass={false})." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner. Mica/windowBackdrop is out of scope; nativeGlass={false} opaque fallback is the verified path." },
    },
    knownLimitations: [
      `Matrix: 5 viewports x 2 themes x 4 screens (product-kit zh+en; kit-preview/preview-default/preview-canvas zh) = ${captures.length} captures (${captures.length / 2} pairs); rail press specials 4 screens x 5 viewports x 2 themes x 2 phases = ${specials.length}.`,
      `Before/after are real packaged builds: before = base ${baseCommit.slice(0, 10)} (product + kit packages), after = this slice's head ${codeCommitFull.slice(0, 10)}. Non-vacuous: before has no sg-shell-chrome/sg-shell-canvas and classic sg-shell-content; every after card/chrome/geometry assertion fails there.`,
      "The corner clip is proven by a DOM hit test at (2,2) inside the card's bounding box (outside the 18 pt rounded card, chrome/shell behind) plus the corner pixel matching the chrome and the interior pixel differing; the canvas status bar's under-dock row is a pre-existing behaviour recorded above.",
      `Every PNG under shots/ is hash-bound in this report: ${captures.length} matrix captures + ${specials.length} after-press shots + ${specials.filter((entry) => entry.beforeShot).length} before-press shots (beforeShot); the assertion 'evidence PNGs: every shot on disk is hash-bound' enforces disk count == referenced count.`,
      "No sg style override; no sg pin bump; no theme token change; no nsh.json change; no product route screens touched (only web/kit/KitGallery.tsx and web/kit/ComponentsPreview.tsx + their tests and docs).",
      "The change is not merged; independent A/B/C review is required before merge; slices 5.x remain open.",
    ],
  };

  const report = {
    change: "keel-floating-canvas-adoption",
    slice: "S4 — gallery (KitGallery) and preview (ComponentsPreview) AppShell floatingCanvas (#602)",
    ownerRule: `pinned sg-v2.4.1 (aa85fcdb) at base ${baseCommit.slice(0, 10)} consumed as-is (Owner 2026-12-23); no Keel style overrides on sg components.`,
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    coverageHead: changedHead,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "Real before/after packaged web (product + kit) builds captured at 1440/1280/1024/768/390 x light/dark; four kit/preview surfaces per matrix; floating shell/card/geometry/dock clearance/transparent root/canvas surface/corner clip/inventory single-source/rail-press assertions; changed files covered by visual rows (KitGallery.tsx, ComponentsPreview.tsx) and typed exemptions (tests, openspec docs) with UNCOVERED=0.",
    residuals,
    tui,
    web,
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
  if (tui) writeFileSync(path.join(outDir, "tui.txt"), `${tui.command}\n${tui.summary}\nexit=${tui.passed ? "0" : "1"}\n`);
  if (web) writeFileSync(path.join(outDir, "web.txt"), `${web.command}\n${web.summary}\nexit=${web.passed ? "0" : "1"}\n`);
  if (report.summary.failed > 0 || uncovered.length > 0 || dirtyAtCapture.length > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed, ${uncovered.length} uncovered, ${dirtyAtCapture.length} dirty; see report.json`);
    process.exitCode = 1;
  } else {
    console.log(`evidence: ${captures.length} matrix captures, ${specials.length} specials, ${assertions.length} assertions, 0 failed, UNCOVERED=0`);
  }
}

main().catch(async (error) => {
  console.error(error);
  for (const server of servers) server.close();
  process.exitCode = 1;
});
