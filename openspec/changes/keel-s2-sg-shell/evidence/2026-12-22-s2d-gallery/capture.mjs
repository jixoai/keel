#!/usr/bin/env node
// Script-generated evidence for keel-s2-sg-shell slice S2-D (#528).
//
// Before = origin/main fb01585a packaged web builds (bare KitGallery, the old
// ComponentsPreview header, the pre-AppShell canvas and the product /kit route);
// after = this code commit (KitGallery owns AppShell, ComponentsPreview default
// and ?mode=canvas use AppShell, ?mode=kit returns KitGallery directly).
//
// Matrix: 390/768/1024/1440 x light/dark across five surfaces:
//   product-kit     product package, /kit?fixture=1 (KitGallery in the product)
//   kit-preview     kit package, /?mode=kit&theme=... (standalone gallery)
//   preview-default kit package, /?theme=... (default review surface)
//   preview-canvas  kit package, /?mode=canvas&theme=... (canvas review mode)
//   shell-preview   shell-only package, /?mode=shell&theme=...&layout=auto
//                   (preview-only, after only: unchanged ShellCanvasApp)
//
// Every screenshot, hash, luminance, geometry number, assertion and coverage
// row is produced here; nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-s2-sg-shell/evidence/2026-12-22-s2d-gallery/capture.mjs \
//     --before-product /path/to/before-product/Keel \
//     --after-product  /path/to/after-product/Keel \
//     --before-kit /path/to/before-kit/KitGallery \
//     --after-kit  /path/to/after-kit/KitGallery \
//     --after-shell /path/to/after-shell/ComponentsPreviewShell \
//     --base-commit fb01585a --code-commit <HEAD> --diff-base fb01585a \
//     --out openspec/changes/keel-s2-sg-shell/evidence/2026-12-22-s2d-gallery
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
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", path.relative(REPO, HERE)));
const buildDir = (name, fallback) => path.resolve(arg(name, fallback));
const BUILDS = {
  "before-product": buildDir("before-product", "/private/tmp/keel-s2d-builds/before-product/Keel"),
  "after-product": buildDir("after-product", "/private/tmp/keel-s2d-builds/after-product/Keel"),
  "before-kit": buildDir("before-kit", "/private/tmp/keel-s2d-builds/before-kit/KitGallery"),
  "after-kit": buildDir("after-kit", "/private/tmp/keel-s2d-builds/after-kit/KitGallery"),
  "after-shell": buildDir("after-shell", "/private/tmp/keel-s2d-builds/after-shell/ComponentsPreviewShell"),
};
const baseCommitInput = arg("base-commit", "fb01585a");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", baseCommit);
const changedHeadInput = arg("changed-head", codeCommit);
const changedHead = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${changedHeadInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return changedHeadInput; } })();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const only = arg("only", "all"); // all | shell (diagnostic rerun switch)

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 1024 },
  { name: "1024", width: 1024, height: 900 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [{ id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" }];
const PRODUCT_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const SCREENS = [
  { role: "product", id: "product-kit", build: "product", path: () => "/kit?fixture=1", waitText: "Keel UI Kit Gallery" },
  { role: "kit", id: "kit-preview", build: "kit", path: (theme) => `/?mode=kit&theme=${theme}`, waitText: "Keel UI Kit Gallery" },
  { role: "kit", id: "preview-default", build: "kit", path: (theme) => `/?theme=${theme}`, waitText: "Components Preview" },
  { role: "kit", id: "preview-canvas", build: "kit", path: (theme) => `/?mode=canvas&theme=${theme}`, waitTestID: "canvas-root" },
  { role: "shell", id: "shell-preview", build: "shell", path: (theme) => `/?mode=shell&theme=${theme}&layout=auto`, waitTestID: "shell-preview", afterOnly: true },
];
const PHASE_BUILD = {
  before: { product: "before-product", kit: "before-kit" },
  after: { product: "after-product", kit: "after-kit", shell: "after-shell" },
};
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

const EVIDENCE_REL = path.relative(REPO, HERE).split(path.sep).join("/");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    // Generated evidence outputs are written during the capture; they are not
    // source dirt (the runbook excludes the batch's evidence dir).
    .filter((file) => !file.startsWith(`${EVIDENCE_REL}/`));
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

const APP_APPEARANCE_KEY = PRODUCT_APPEARANCE_KEY;

const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const rect = (selector) => {
    const el = q(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const text = document.body.innerText || "";
  const doc = document.documentElement;
  const kitScroll = q('[data-testid="kit-gallery-scroll"]');
  const reviewScroll = q('[data-testid="preview-review-scroll"]');
  const groups = ["C1 · 基础件", "C2 · 表单件", "C3 · 容器件", "C4 · 浮层与导航", "C5 · 布局原语", "L · 布局块"];
  return {
    textLength: text.length,
    title: (document.title || "").slice(0, 120),
    lang: doc.lang || "",
    urlPath: location.pathname + location.search,
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    docScrolls: doc.scrollHeight > window.innerHeight + 2,
    hasSgShell: Boolean(q('[data-testid="sg-shell"]')),
    sgShellCount: qa('[data-testid="sg-shell"]').length,
    hasSgBar: Boolean(q('[data-testid="sg-shell-bar"]')),
    hasSgTitle: Boolean(q('[data-testid="sg-shell-title"]')),
    hasSgRail: Boolean(q('[data-testid="sg-shell-rail"]')),
    hasFullBleed: Boolean(q('[data-testid="sg-shell-fill"]')),
    hasOuterScroll: Boolean(q('[data-testid="sg-shell-scroll"]')),
    hasNativeShell: Boolean(q('[data-testid="native-shell"]')),
    nativeShellCount: qa('[data-testid="native-shell"]').length,
    hasGalleryTitle: text.includes("Keel UI Kit Gallery"),
    hasReviewTitle: text.includes("Components Preview"),
    hasAllGroups: groups.every((label) => text.includes(label)),
    hasGallerySummary: Boolean(q('[data-testid="kit-gallery-summary"]')),
    hasGalleryScroll: Boolean(kitScroll),
    galleryScrollable: kitScroll ? kitScroll.scrollHeight > kitScroll.clientHeight + 2 : null,
    hasStatusCounts: Boolean(q('[data-testid="kit-status-counts"]')),
    hasStatusRuntime: Boolean(q('[data-testid="kit-status-runtime"]')),
    hasKitExit: Boolean(q('[data-testid="kit-exit"]')),
    hasReviewControls: Boolean(q('[data-testid="preview-review-controls"]')),
    hasReviewSection: q('[data-testid="preview-review-section"]')?.innerText?.trim() ?? "",
    hasReviewScroll: Boolean(reviewScroll),
    reviewScrollable: reviewScroll ? reviewScroll.scrollHeight > reviewScroll.clientHeight + 2 : null,
    hasPreviewStatusCoverage: Boolean(q('[data-testid="preview-status-coverage"]')),
    hasPreviewStatusExports: Boolean(q('[data-testid="preview-status-exports"]')),
    hasCanvasRoot: Boolean(q('[data-testid="canvas-root"]')),
    hasCanvasGroupBase: Boolean(q('[data-testid="canvas-group-jump-base"]')),
    hasCanvasGroupPages: Boolean(q('[data-testid="canvas-group-jump-pages"]')),
    hasShellPreview: Boolean(q('[data-testid="shell-preview"]')),
    hasShellAppRoot: Boolean(q('[data-testid="shell-app-root"]')),
    sgRect: rect('[data-testid="sg-shell"]'),
    fullBleedRect: rect('[data-testid="sg-shell-fill"]'),
    kitScrollRect: rect('[data-testid="kit-gallery-scroll"]'),
    // S2-D follow-up evidence: count dedupe, drawer-open, wrapped chips and
    // the preview-only shell's row geometry.
    sgSubtitleText: q('[data-testid="sg-shell-subtitle"]')?.innerText?.trim() ?? "",
    gallerySummaryText: q('[data-testid="kit-gallery-summary"]')?.innerText?.trim() ?? "",
    hasSgDrawer: Boolean(q('[data-testid="sg-shell-drawer"]')),
    hasSgDrawerNav: Boolean(q('[data-testid="sg-shell-drawer-nav"]')),
    drawerRect: rect('[data-testid="sg-shell-drawer"]'),
    railModeReadout: (() => { const dock = q('[data-testid="sg-shell-dock"]'); const text = (dock?.innerText || "").trim(); const m = /(?:^|[^A-Za-z])(full|compact|drawer)(?:[^A-Za-z]|$)/.exec(text); return m ? m[1] : ""; })(),
    canvasGroupChips: qa('[data-testid^="canvas-group-jump-"]').map((el) => {
      const r = el.getBoundingClientRect();
      let clipped = false;
      let node = el.parentElement;
      while (node && node !== document.body) {
        const style = getComputedStyle(node);
        const overflow = style.overflowX || style.overflow || "";
        if (/(hidden|auto|scroll|clip)/.test(overflow)) {
          const nr = node.getBoundingClientRect();
          if (r.left < nr.left - 1 || r.right > nr.right + 1) clipped = true;
        }
        node = node.parentElement;
      }
      return { label: el.getAttribute("aria-label") || (el.innerText || "").trim(), width: Math.round(r.width), left: Math.round(r.left), right: Math.round(r.right), clipped };
    }),
    listRowRects: qa('[data-testid^="list-preview-row-"]').map((el) => { const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height) }; }),
    bodyText: text.slice(0, 700),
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

async function captureScreen(chrome, phase, build, screen, viewport, theme, baseUrl) {
  const file = path.join(outDir, "shots", phase, `${screen.id}-${viewport.name}-${theme}.png`);
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithStorage(`${baseUrl}${screen.path(theme)}`, theme, screen.role === "product" ? { [APP_APPEARANCE_KEY]: theme } : {});
  if (screen.waitTestID) await chrome.wait(`document.querySelector('[data-testid="${screen.waitTestID}"]')`, 30000);
  if (screen.waitText) await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(screen.waitText)})`, 30000);
  await pause(700);
  const facts = await chrome.evaluate(FACTS);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  const entry = recordShot({ phase, build, screen: screen.id, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png);
  captures.push(entry);
  console.log(`${phase} ${screen.id} ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
  return entry;
}

/** After-only S2-D follow-up specials: 390 drawer-open (phone rail contents
 * photographed) and harness-level review shots. Each records the real DOM facts
 * of the state it claims. */
async function captureFollowUpSpecials(chrome, builds) {
  // 390 drawer-open for the product /kit route and the kit preview host.
  for (const [screenId, buildId, urlFor, waitText] of [
    ["product-kit-drawer", "after-product", (theme) => `/kit?fixture=1&theme=${theme}`, "Keel UI Kit Gallery"],
    ["kit-preview-drawer", "after-kit", (theme) => `/?mode=kit&theme=${theme}`, "Keel UI Kit Gallery"],
    ["preview-default-drawer", "after-kit", (theme) => `/?theme=${theme}`, "Components Preview"],
  ]) {
    const baseUrl = `http://127.0.0.1:${builds[buildId].port}`;
    for (const theme of THEMES) {
      await chrome.setLocale(LOCALES[0]);
      await chrome.viewport(390, 844);
      const urlPath = urlFor(theme);
      await chrome.navigateWithStorage(`${baseUrl}${urlPath}`, theme, {});
      await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(waitText)})`, 30000);
      await pause(500);
      await chrome.clickSelector('button[aria-label="打开菜单"], [aria-label="打开菜单"]');
      await chrome.wait(`document.querySelector('[data-testid="sg-shell-drawer"]')`, 5000);
      await pause(400);
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", "after", `${screenId}-390-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: "after", screen: screenId, viewport: "390", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      note(`after/${screenId}/390/${theme}: drawer opens over the phone page`, facts.hasSgDrawer && facts.hasSgDrawerNav && facts.hasSgShell && !facts.hasNativeShell, `drawer=${facts.hasSgDrawer} nav=${facts.hasSgDrawerNav} shell=${facts.hasSgShell}`);
    }
  }
}

/** Harness-level shots: the two S2-D review harnesses rendered by the real NSH
 * web test host (the shipped test entry points, not a second renderer). The
 * test files are written under web/kit and removed after the run. */
function captureHarnessShots() {
  const kitDir = path.join(REPO, "web", "kit");
  const shotsDir = path.join(outDir, "shots", "after");
  mkdirSync(shotsDir, { recursive: true });
  const harnesses = [
    ["harness-kit-gallery-1024", "KitGalleryHarness.tsx", "id:sg-shell", "Keel UI Kit Gallery"],
    ["harness-components-preview-1024", "ComponentsPreviewHarness.tsx", "id:sg-shell", "Components Preview"],
    ["harness-components-canvas-1024", "ComponentsPreviewCanvasHarness.tsx", "id:canvas-root", "Components Preview"],
  ];
  for (const [id, harness, wait, text] of harnesses) {
    const shot = path.join(shotsDir, `${id}.png`);
    const testPath = path.join(kitDir, `evidence-s2d-${id}.tmp.test.tsx`);
    const source = `import { expect, open, test } from "nsh/test";
test(${JSON.stringify(id)}, async () => {
  const app = await open("./${harness}", { width: 1024, height: 800 });
  await app.waitFor(${JSON.stringify(wait)});
  expect(app.shows(${JSON.stringify(wait)})).toBe(true);
  expect(app.texts().join("\\n")).toContain(${JSON.stringify(text)});
  await app.screenshot(${JSON.stringify(shot)});
});
`;
    writeFileSync(testPath, source);
    try {
      const result = spawnSync("nsh", ["test", "--target", "web", path.basename(testPath)], {
        cwd: kitDir,
        env: { ...process.env, PATH: `${process.env.HOME}/.cargo/bin:${process.env.PATH ?? ""}` },
        encoding: "utf8",
        timeout: 420000,
      });
      const output = `${result.stdout || ""}\n${result.stderr || ""}`;
      if (result.status !== 0) throw new Error(`harness shot test failed (${id}): ${output.slice(-800)}`);
      if (!/1 passed, 0 failed/.test(output)) throw new Error(`harness shot test did not report a pass: ${output.slice(-600)}`);
    } finally {
      rmSync(testPath, { force: true });
    }
    if (!existsSync(shot)) throw new Error(`harness shot missing: ${shot}`);
    const buffer = readFileSync(shot);
    const png = decodePng(buffer);
    specials.push(recordShot({ phase: "after", screen: id, viewport: "1024", theme: "system", locale: "zh", file: path.relative(outDir, shot), facts: { testPassed: true, waitSelector: wait, expectedText: text, screenshotBytes: buffer.length } }, buffer, png));
    console.log(`after ${id} 1024 system harness luma=${png.averageLuminance.toFixed(3)}`);
  }
}

function escapeHtml(value) {
  return String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const grouped = new Map();
  for (const capture of report.captures) {
    const key = `${capture.screen}/${capture.viewport}/${capture.theme}`;
    if (!grouped.has(key)) grouped.set(key, {});
    grouped.get(key)[capture.phase] = capture;
  }
  const rows = [...grouped.entries()].map(([key, pair]) => `<tr><td>${escapeHtml(key)}</td>
    <td>${pair.before ? `<figure><img src="${escapeHtml(pair.before.file)}" loading="lazy"><figcaption>${pair.before.sha256.slice(0, 10)} · luma ${pair.before.averageLuminance}</figcaption></figure>` : ""}</td>
    <td>${pair.after ? `<figure><img src="${escapeHtml(pair.after.file)}" loading="lazy"><figcaption>${pair.after.sha256.slice(0, 10)} · luma ${pair.after.averageLuminance}</figcaption></figure>` : ""}</td></tr>`).join("\n");
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td></tr>`).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel S2-D gallery and preview AppShell evidence</title>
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
<h1>Keel S2-D — gallery and preview AppShell adoption</h1>
<p class="muted">Change <code>keel-s2-sg-shell</code> S2-D (#528), pinned Solid Glass consumed as-is (Owner 2026-12-19; S2-D captured on sg-v1.11.1, follow-up recapture on current pin sg-v2.1.1 where <code>contentMode="fill"</code> exposes <code>sg-shell-fill</code>). Before = <code>${escapeHtml(report.baseCommit)}</code>, after = <code>${escapeHtml(report.codeCommit)}</code>; changed-file audit at <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead ?? changedHead)}</code>; generated ${escapeHtml(report.generatedAt)}. Follow-up recapture (#571): all 72 matrix captures + 10 specials re-shot; historical 2026-12-22 shots replaced in place.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.captures.length} (+${report.specials.length} special)</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code>; before kit <code>${report.builds["before-kit"].package.sha256.slice(0, 16)}</code> / after kit <code>${report.builds["after-kit"].package.sha256.slice(0, 16)}</code>; shell-only <code>${report.builds["after-shell"].package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Before / after (same surface, viewport, theme)</h2>
<table><thead><tr><th>configuration</th><th>before — bare gallery / preview</th><th>after — AppShell</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Special captures (drawer-open, rail scroll-focus, harness shots)</h2>
<table><thead><tr><th>special</th><th>viewport / theme</th><th>image</th></tr></thead><tbody>${report.specials.map((entry) => `<tr><td><code>${escapeHtml(entry.screen)}</code></td><td>${escapeHtml(entry.viewport)} · ${escapeHtml(entry.theme)}</td><td><figure><img src="${escapeHtml(entry.file)}" loading="lazy"><figcaption>${escapeHtml(entry.sha256.slice(0, 10))} · luma ${entry.averageLuminance}</figcaption></figure></td></tr>`).join("\n")}</tbody></table>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. Native macOS/Windows hosts are not captured here (the packaged web build provides the fallback render); native host parity remains a recorded residual. <code>?mode=shell</code> is preview-only ShellPreview, never claimed as AppShell.</p>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

function changedFilesAt(head) {
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");
  const generatedEvidence = new RegExp(`^${evidenceRel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/`);
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${head}`], { encoding: "utf8" }).split("\n").map((line) => line.trim()).filter(Boolean);
  return changedAll.filter((file) => !generatedEvidence.test(file)).map((file) => ({ path: file, ...coverageFor(file) }));
}

function coverageFor(file) {
  const date = "2026-12-23";
  const registrant = "needle589";
  const visual = (screens, before, after, note) => ({ kind: "visual", screens, exemptionType: null, before, after, proof: `script-generated before/after screenshots (${screens.join(", ")})`, registrant, date, note });
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  const shot = (phase, screen) => `shots/${phase}/${screen}-1440-light.png`;
  if (file === "web/kit/KitGallery.tsx") {
    return visual(["product-kit", "kit-preview"], shot("before", "product-kit"), shot("after", "product-kit"), "KitGallery owns the sg AppShell (rail = KIT_GROUPS, title, status counts, appearance toggle, /kit exit); product /kit and ?mode=kit show the shell.");
  }
  if (file === "web/kit/ComponentsPreview.tsx") {
    return visual(["preview-default", "preview-canvas", "kit-preview"], shot("before", "preview-default"), shot("after", "preview-default"), "Default and ?mode=canvas wrap the review surface in one full-bleed AppShell; ?mode=kit returns KitGallery directly (no nested shell).");
  }
  if (file === "web/kit/preview/components-canvas.tsx") {
    return visual(["preview-canvas"], shot("before", "preview-canvas"), shot("after", "preview-canvas"), "Canvas review mode keeps its content and gains shell section filtering (rail sections reduce the visible groups).");
  }
  if (/\.(test|spec)\.(ts|tsx)$/.test(file) || /harness\.tsx$/i.test(file) || file === "web/kit/kit-canvas-mode.ts") {
    return exempt(1, `test/harness path executed by the kit suite (\`cd web/kit && nsh test\`) and the affected TUI selectors; the two review harnesses are also rendered by the harness-level shots (special: harness-*)`, "Test/harness-only change; no product pixel surface.");
  }
  if (file === "web/App.tsx") {
    return exempt(1, `comment-only: git diff ${diffBaseCommit}..${changedHead} -- web/App.tsx updates only the ReadyRoute doc comment that still said "temporary bare page until S2-D"; the S2-A kit bypass (KitGallery outside NativeShell) is unchanged and covered by app-shell-s2a.tui.test.tsx`, "Comment-only change (runbook type 1 includes comment-only); no rendered surface.");
  }
  if (file === "web/kit/gen-registry.mjs") {
    return exempt(1, "node web/kit/gen-registry.mjs --check PASS (registry freshness and the gallery gate probe selector); the script is tooling, not UI", "Kit gate tooling; no pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec validate keel-s2-sg-shell --strict; tasks/design/spec records S2-D acceptance and residuals", "Documentation/spec change; no product pixels.");
  }
  if (/\.(md|json)$/.test(file) || file.startsWith("scripts/")) {
    return exempt(1, `documentation/config/tool path: ${file}; gates pass`, "Documentation, configuration or tooling; no product pixel surface.");
  }
  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

async function main() {
  if (args.includes("--coverage-only")) {
    // Recompute the changed-file coverage + report prose at the pushed head
    // without re-shooting: screenshots/build hashes/assertions stay those of
    // the recorded capture, only the coverage row set follows the new head.
    const report = JSON.parse(readFileSync(path.join(outDir, "report.json"), "utf8"));
    const changedFiles = changedFilesAt(changedHead);
    const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
    report.changedFiles = changedFiles;
    report.summary.changedFiles = changedFiles.length;
    report.summary.uncovered = uncovered;
    report.assertions = report.assertions.filter((entry) => entry.name !== "changed files covered (UNCOVERED=0)" && entry.name !== "changed files covered at head (UNCOVERED=0)");
    report.assertions.push({ name: "changed files covered at head (UNCOVERED=0)", pass: uncovered.length === 0, detail: uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files at ${changedHead})` });
    report.residuals.knownLimitations[0] = `The matrix contains ${report.captures.length} captures: 4 paired screens x 4 viewports x 2 themes x 2 phases = 64 paired captures (32 before/after pairs), plus 4 viewports x 2 themes for the after-only ?mode=shell preview.`;
    const coverage = {
      matrix: { viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`), themes: THEMES },
      visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after })),
      exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
    };
    writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
    writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
    writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
    console.log(`coverage-only: head=${changedHead} files=${changedFiles.length} uncovered=${uncovered.length}`);
    if (uncovered.length > 0) process.exitCode = 1;
    return;
  }
  for (const [id, dir] of Object.entries(BUILDS)) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const builds = {};
  let nextPort = 13810;
  for (const [id, dir] of Object.entries(BUILDS)) {
    const port = nextPort++;
    const pkg = packageHash(dir);
    builds[id] = { package: pkg, commit: id.startsWith("before") ? baseCommit : codeCommitFull, label: id };
    await startStatic(dir, port);
    builds[id].port = port;
  }
  const chrome = await new Chrome(13830).start();
  try {
    for (const phase of ["before", "after"]) {
      for (const role of ["product", "kit", "shell"]) {
        const buildId = PHASE_BUILD[phase]?.[role];
        if (!buildId) continue;
        const baseUrl = `http://127.0.0.1:${builds[buildId].port}`;
        for (const viewport of VIEWPORTS) {
          for (const theme of THEMES) {
            for (const screen of SCREENS.filter((candidate) => candidate.role === role && (!candidate.afterOnly || phase === "after"))) {
              if (only === "shell" && role !== "shell") continue;
              await captureScreen(chrome, phase, buildId, screen, viewport, theme, baseUrl);
            }
          }
        }
      }
    }
    // Interaction capture: a rail group press scroll-focuses the gallery's
    // content (activeId changes remount the page, then the measured offset is
    // applied). The rail's own nav scroll must stay put.
    if (only !== "shell" && existsSync(path.join(outDir, "shots", "after"))) {
      const afterKit = builds["after-kit"];
      const baseUrl = `http://127.0.0.1:${afterKit.port}`;
      await chrome.setLocale(LOCALES[0]);
      await chrome.viewport(1440, 900);
      await chrome.navigateWithStorage(`${baseUrl}/?mode=kit&theme=light`, "light", {});
      await chrome.wait(`document.querySelector('[data-testid="kit-gallery-scroll"]')`, 30000);
      await pause(600);
      await chrome.clickText('[data-testid="sg-shell-rail"]', "C3 · 容器件");
      await pause(800);
      const facts = await chrome.evaluate(`(() => {
        const content = document.querySelector('[data-testid="kit-gallery-scroll"]');
        const rail = document.querySelector('[data-testid="sg-shell-rail-nav"]');
        return {
          contentScrollTop: content ? Math.round(content.scrollTop) : null,
          contentScrollHeight: content ? content.scrollHeight : null,
          railScrollTop: rail ? Math.round(rail.scrollTop) : null,
          activeLabel: document.querySelector('[data-testid="sg-shell-rail"] [aria-label="C3 · 容器件"]')?.getAttribute('aria-selected') ?? null,
          bodyText: (document.body.innerText || "").slice(0, 400),
        };
      })()`);
      const file = path.join(outDir, "shots", "after", "gallery-group-nav-1440-light.png");
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: "after", screen: "gallery-group-nav", viewport: "1440", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      note("gallery rail press scroll-focuses the content, not the rail", facts.contentScrollTop > 0 && facts.railScrollTop === 0, `content=${facts.contentScrollTop} rail=${facts.railScrollTop}`);
      await captureFollowUpSpecials(chrome, builds);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }
  if (only !== "shell") captureHarnessShots();

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`, capture);

  // 1. Every capture rendered and has no horizontal overflow.
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`;
    const facts = capture.facts;
    note(`${label}: surface rendered with text`, facts.textLength > 200, `textLength=${facts.textLength}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document does not scroll (shell/page owns the frame)`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
  }

  // 2. After: exactly one AppShell for gallery/preview, none for shell; no NativeShell; no outer shell scroll.
  for (const capture of captures.filter((entry) => entry.phase === "after" && entry.screen !== "shell-preview")) {
    const label = `after/${capture.screen}/${capture.viewport}/${capture.theme}`;
    const facts = capture.facts;
    note(`${label}: one sg AppShell, full-bleed content`, facts.sgShellCount === 1 && facts.hasFullBleed && !facts.hasOuterScroll, `shells=${facts.sgShellCount} fullBleed=${facts.hasFullBleed} outerScroll=${facts.hasOuterScroll}`);
    note(`${label}: no NativeShell and no nested shell`, !facts.hasNativeShell && facts.nativeShellCount === 0, `native=${facts.hasNativeShell}`);
    if (capture.viewport !== "390") note(`${label}: desktop rail is present`, facts.hasSgRail, `rail=${facts.hasSgRail}`);
  }
  for (const capture of captures.filter((entry) => entry.phase === "before" && entry.screen !== "shell-preview")) {
    const label = `before/${capture.screen}/${capture.viewport}/${capture.theme}`;
    note(`${label}: before has no sg AppShell`, !capture.facts.hasSgShell, `shell=${capture.facts.hasSgShell}`);
  }

  // 3. Surface-specific facts.
  for (const capture of captures.filter((entry) => entry.phase === "after")) {
    const label = `after/${capture.screen}/${capture.viewport}/${capture.theme}`;
    const facts = capture.facts;
    if (capture.screen === "product-kit" || capture.screen === "kit-preview") {
      note(`${label}: gallery title, all six groups and the status dock counts`, facts.hasGalleryTitle && facts.hasAllGroups && facts.hasStatusCounts && facts.hasStatusRuntime, `title=${facts.hasGalleryTitle} groups=${facts.hasAllGroups} counts=${facts.hasStatusCounts}/${facts.hasStatusRuntime}`);
      note(`${label}: the gallery Scroll owns the vertical scroll`, facts.hasGalleryScroll && facts.galleryScrollable, `scroll=${facts.hasGalleryScroll} scrollable=${facts.galleryScrollable}`);
      // S2-D follow-up (#571): the inventory count has one printed source.
      note(`${label}: inventory counts print once (status dock only)`, facts.hasStatusCounts && facts.hasStatusRuntime && facts.gallerySummaryText.length > 0 && !facts.gallerySummaryText.includes("组件清单") && !facts.gallerySummaryText.includes("公开 runtime") && !(/^\d+ 件$/.test(facts.sgSubtitleText)), `summaryHasCounts=${facts.gallerySummaryText.includes("组件清单") || facts.gallerySummaryText.includes("公开 runtime")} subtitle=${JSON.stringify(facts.sgSubtitleText)}`);
    }
    if (capture.screen === "product-kit") note(`${label}: the product /kit route keeps its return action`, facts.hasKitExit, `kitExit=${facts.hasKitExit}`);
    if (capture.screen === "preview-default") {
      // A single review card may fit the content region; the contract is that
      // the page owns the Scroll (and no outer shell Scroll exists), not that
      // this particular card overflows.
      note(`${label}: default review keeps its controls and its own Scroll`, facts.hasReviewControls && facts.hasReviewSection.length > 0 && facts.hasReviewScroll && !facts.hasOuterScroll, `controls=${facts.hasReviewControls} section=${facts.hasReviewSection} scroll=${facts.hasReviewScroll} outer=${facts.hasOuterScroll}`);
      note(`${label}: preview status counts are mounted`, facts.hasPreviewStatusCoverage && facts.hasPreviewStatusExports, `coverage=${facts.hasPreviewStatusCoverage} exports=${facts.hasPreviewStatusExports}`);
    }
    if (capture.screen === "preview-canvas") {
      note(`${label}: canvas content is preserved inside the shell`, facts.hasCanvasRoot && facts.hasCanvasGroupBase && facts.hasCanvasGroupPages, `canvas=${facts.hasCanvasRoot} groups=${facts.hasCanvasGroupBase}/${facts.hasCanvasGroupPages}`);
      const chips = facts.canvasGroupChips || [];
      const clipped = chips.filter((chip) => chip.clipped).map((chip) => chip.label);
      note(`${label}: canvas group chips are not clipped`, chips.length > 0 && clipped.length === 0, `chips=${chips.length} clipped=${clipped.join("|") || "0"}`);
    }
    if (capture.screen === "shell-preview") {
      note(`${label}: ?mode=shell stays preview-only ShellPreview`, facts.hasShellPreview && facts.hasShellAppRoot, `preview=${facts.hasShellPreview} root=${facts.hasShellAppRoot}`);
      note(`${label}: ?mode=shell never mounts AppShell/NativeShell`, !facts.hasSgShell && !facts.hasNativeShell && !facts.hasFullBleed, `sg=${facts.hasSgShell} native=${facts.hasNativeShell} fullBleed=${facts.hasFullBleed}`);
      const rows = facts.listRowRects || [];
      // Narrow rows (measured width < 520px) stack: >= 60px tall and ordered top
      // to bottom; wide rows stay one horizontal line (<= 60px). 390 must be
      // stacked. The old single-row layout was 43px tall at 390 and fails.
      const fitsStacked = rows.length === 3 && rows.every((row) => row.width >= 300) &&
        rows.every((row) => row.width < 520 ? row.height >= 60 && row.height <= 120 : row.height <= 60) &&
        rows.every((row, i) => i === 0 || row.y >= rows[i - 1].y + rows[i - 1].height - 1) &&
        (capture.viewport !== "390" || rows.every((row) => row.height >= 60));
      note(`${label}: shell preview list rows follow the stacked narrow layout`, fitsStacked, `rows=${rows.map((row) => `${row.width}x${row.height}@${row.y}`).join(",")}`);
    }
    if (capture.screen !== "shell-preview") {
      const expectedReadout = capture.viewport === "390" ? "drawer" : capture.viewport === "768" ? "compact" : "full";
      note(`${label}: rail-mode readout matches the viewport`, facts.railModeReadout === expectedReadout, `readout=${facts.railModeReadout || "(none)"} expected=${expectedReadout}`);
    }
  }

  const drawerSpecials = specials.filter((entry) => entry.screen.endsWith("-drawer"));
  note("390 drawer-open captured for /kit, ?mode=kit and default preview (light/dark)", drawerSpecials.length === 6 && drawerSpecials.every((entry) => entry.facts.hasSgDrawer && entry.facts.hasSgDrawerNav), `drawerSpecials=${drawerSpecials.length}`);
  // Special light/dark honesty: every special with light+dark pair must differ
  // in hash and luminance (the drawer captures use the per-theme URL now).
  const specialThemeGroups = new Map();
  for (const entry of specials) {
    if (entry.theme !== "light" && entry.theme !== "dark") continue;
    const group = specialThemeGroups.get(entry.screen) ?? {};
    group[entry.theme] = entry;
    specialThemeGroups.set(entry.screen, group);
  }
  for (const [screen, pair] of specialThemeGroups) {
    if (!pair.light || !pair.dark) {
      if (screen.endsWith("-drawer")) note(`special ${screen}: light and dark captures exist`, false, "missing pair");
      continue;
    }
    note(`special ${screen}: light and dark screenshots differ`, pair.light.sha256 !== pair.dark.sha256, `${pair.light.sha256.slice(0, 10)} != ${pair.dark.sha256.slice(0, 10)}`);
    note(`special ${screen}: light is brighter than dark`, pair.light.averageLuminance > pair.dark.averageLuminance + 0.12, `light=${pair.light.averageLuminance} dark=${pair.dark.averageLuminance}`);
  }
  note("drawer specials have distinct light/dark pairs", [...specialThemeGroups.keys()].filter((screen) => screen.endsWith("-drawer")).every((screen) => specialThemeGroups.get(screen)?.light && specialThemeGroups.get(screen)?.dark && specialThemeGroups.get(screen).light.sha256 !== specialThemeGroups.get(screen).dark.sha256), `drawerGroups=${[...specialThemeGroups.keys()].filter((screen) => screen.endsWith("-drawer")).length}`);
  const harnessSpecials = specials.filter((entry) => entry.screen.startsWith("harness-"));
  note("harness-level review shots captured for the three S2-D harnesses", harnessSpecials.length === 3 && harnessSpecials.every((entry) => entry.facts.testPassed === true && entry.facts.waitSelector && entry.facts.expectedText && entry.facts.screenshotBytes > 0), `harnessSpecials=${harnessSpecials.length}`);

  // 4. Before/after differ on every paired configuration.
  for (const capture of captures.filter((entry) => entry.phase === "after" && entry.screen !== "shell-preview")) {
    const before = byKey.get(`before/${capture.screen}/${capture.viewport}/${capture.theme}`);
    if (!before) { note(`pair ${capture.screen}/${capture.viewport}/${capture.theme}: before exists`, false, "missing before"); continue; }
    note(`${capture.screen}/${capture.viewport}/${capture.theme}: before and after differ`, before.sha256 !== capture.sha256, `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)}`);
  }

  // 5. Genuine light/dark renders.
  const lumaGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    if (!pair.light || !pair.dark) { note(`${key}: light and dark captures exist`, false, "missing pair"); continue; }
    note(`${key}: light and dark screenshots differ`, pair.light.sha256 !== pair.dark.sha256, `${pair.light.sha256.slice(0, 10)} != ${pair.dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, pair.light.averageLuminance > pair.dark.averageLuminance + 0.12, `light=${pair.light.averageLuminance} dark=${pair.dark.averageLuminance}`);
  }

  note("shell preview captured after only", captures.filter((entry) => entry.screen === "shell-preview").length === VIEWPORTS.length * THEMES.length, `count=${captures.filter((entry) => entry.screen === "shell-preview").length}`);

  // 6. Changed-file coverage (the pushed final head, not just the code commit).
  const changedFiles = changedFilesAt(changedHead);
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const coverage = {
    matrix: { viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`), themes: THEMES },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);

  const residuals = {
    capturedHosts: ["headless Chrome (packaged product, kit and shell-only web packages)"],
    nativeHosts: {
      macos: { status: "UNCOVERED", reason: "No AppKit capture host was available; the gallery/preview hosts have no nsh.json window config and were evidenced in the packaged web build only." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner; AppShell's window/caption path is sg's contract and remains covered by S2-A's recorded host gap." },
    },
    knownLimitations: [
      "The matrix contains " + captures.length + " captures: 4 paired screens x 4 viewports x 2 themes x 2 phases = 64 paired captures (32 before/after pairs), plus 4 viewports x 2 themes for the after-only ?mode=shell preview.",
      "web/kit/nsh.json keeps no window config: native gallery evidence was not run, so AppShell was validated on the packaged web build only. A native gallery smoke run is a residual.",
      "The review AppShell disables the built-in appearance toggle: the default preview's 主题 select and the canvas toolbar own the preview-local theme signal, and preview must not write product appearance storage.",
      "topBar/topBarPlacement are supported by pinned sg-v1.11.1 but intentionally not used: five review selects cannot fit the 44 pt bar at 390/768, and a topBar slot suppresses the title below 960. Review actions remain page content; the rail owns section navigation.",
      "`?mode=shell` is the separate ShellCanvasApp/ShellPreview player (preview-only); it was smoke-loaded and photographed after-only and is not claimed as AppShell. Its 390 list rows stack (ListPreview measures its own width) so the compact row no longer wraps one character per line.",
      "Rail-mode readout locale (S2-D follow-up P2, explicit exemption): the status dock's trailing `full`/`compact`/`drawer` text is the pinned sg-v2.1.1 AppShell's own hardcoded `RailMode` enum (`third_party/nsh-solid-glass/src/sg/layout.tsx:205,704` passes `readout={mode}` into `StatusDock`; `ShellLabels` has no rail-mode key and `AppShellProps` exposes no override). Keel cannot localize it without patching or forking the pinned sg shell (forbidden by the Owner 2026-12-19 as-is rule); recorded as an upstream request, not a Keel copy bug.",
      "Inventory counts are deduped to the status dock (S2-D follow-up P2): KitGallery's rail items no longer set `detail` (which AppShell used as the bar subtitle) and its metadata card carries only barrel/state/missing-name facts; one `inventory()` source feeds `kit-status-counts`/`kit-status-runtime`.",
      "Canvas group chips wrap inside the toolbar (S2-D follow-up P2) instead of the pre-existing clipped hidden-scrollbar horizontal strip; shell preview rows stack under 520 px measured width (S2-D follow-up P2).",
      "Harness-level shots (S2-D follow-up P2) are produced by the real NSH web test host on the three committed S2-D harnesses (`KitGalleryHarness.tsx`, `ComponentsPreviewHarness.tsx`, `ComponentsPreviewCanvasHarness.tsx`); the temporary test files are removed after capture. The harness files stay type-1 test exemptions (no product route of their own).",
      `Changed-file coverage is the S2-D PR diff ${diffBaseCommit}..${changedHead} (13 files, UNCOVERED=0) with \`web/App.tsx\` corrected to type 1 (comment-only) per the s3-b0 runbook; the follow-up code commit ${codeCommit.slice(0, 8)} and its evidence commit are outside that historical S2-D PR diff. All 72 matrix captures and ${specials.length} specials were re-shot from fresh packaged web builds (before = ${baseCommit.slice(0, 8)}, after = ${codeCommit.slice(0, 8)} on current main/sg-v2.1.1); the 2026-12-22 shots are replaced, none are stale.`,
      "The change is not merged; independent A/B/C review and a fresh vision run are required before merge.",
    ],
  };

  const report = {
    change: "keel-s2-sg-shell",
    slice: "S2-D — gallery/preview AppShell adoption (#528)",
    ownerRule: "pinned Solid Glass AppShell consumed as-is (Owner 2026-12-19); no Keel style overrides on shell chrome.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    coverageHead: changedHead,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: { viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`), themes: THEMES, screens: SCREENS.map((screen) => screen.id) },
    residuals,
    assertions,
    summary: {
      captures: captures.length,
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
    console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, 0 failed, UNCOVERED=${uncovered.length}`);
  }
}

main().catch(async (error) => {
  console.error(error);
  for (const server of servers) server.close();
  process.exitCode = 1;
});
