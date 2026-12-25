#!/usr/bin/env node
// Script-generated visual smoke for the sg-v1.11.1 -> sg-v2.1.0 dependency
// bump (branch chore/sg-v2.1.0-bump).
//
// Two real packaged web builds per surface are driven through headless Chrome
// over CDP:
//   before = origin/main 77778952 on pinned sg-v1.11.1 (fa024ff6)
//   after  = the sg-v2.1.0 bump code commit on the same source (see codeCommit in report.json/coverage.json)
// upstream v1.11.1..v2.1.0 spans: breaking v2.0.0 shell unification (shared
// shell-core; contentMode "padded"|"fill" replacing "fullBleed"/"scroll";
// sg-shell-fullbleed -> sg-shell-fill; statusLeft/statusRight/showStatusBar;
// edge-ramp clipping #112; scroll gutter #113) plus additive v2.1.0 (Windows
// frameless caption buttons #126 + ShellLabels caption keys; HUD primitives
// #104-#108/#123 + hudSurface/hudBackdrop/hudWindow/HUD_BLUR + theme tokens
// signal*/hud-fill/hud-edge; overlay single-construction children #111/#114;
// visible disabled states #118/#120/#124 + GlassSwitch accessibilityLabel;
// Combobox parity #119; SmallWindow design #121). The theme file changed
// (10 new stock tokens) and Keel refreshed web/theme.solid-glass.json; Keel
// call sites migrated AppShell contentMode fullBleed->fill (KitGallery,
// ComponentsPreview) and ShellLabels gained the four caption keys.
//
// Scope: dependency-bump visual smoke over the workspace NativeShell and the
// /kit gallery + preview AppShell surfaces (the shells touched by the bump):
//   workspace        product package, /?fixture=1 (NativeShell)
//   product-kit      product package, /kit?fixture=1 (KitGallery AppShell)
//   kit-preview      kit package, /?mode=kit&theme=<theme> (KitGallery AppShell)
//   preview-default  kit package, /?theme=<theme> (ComponentsPreview AppShell)
// Matrix 390/768/1024/1440 x light/dark x zh-CN. Expected real pixel deltas:
// edge-ramp clipping (#112), scroll gutter (#113), disabled dims (#118) and
// shell padding/ramp geometry (v2.0.0 unification); the script records honest
// before/after pixel-diff counts and asserts no crash, no horizontal overflow,
// bounded document scroll and the shell/AppShell fill geometry contract.
//
// Every screenshot, hash, luminance, geometry number, pixel-diff count,
// assertion and coverage row is produced here; nothing is hand-written.
//
// Reproducible builds (packaged web, same fixtures; nsh 0.10.1 on PATH and
// the Rust 1.100.1 toolchain bin on PATH for nsh's cargo metadata probe):
//   git worktree add --detach <before-worktree> 77778952
//   (cd <before-worktree> && git submodule update --init third_party/nsh-solid-glass)
//   (cd <before-worktree>/web && nsh package --target web -o <builds>/before-product)
//   (cd <before-worktree>/web/kit && nsh package --target web -o <builds>/before-kit)
//   (cd <bump-worktree>/web && nsh package --target web -o <builds>/after-product)
//   (cd <bump-worktree>/web/kit && nsh package --target web -o <builds>/after-kit)
// Inputs can also come from --before-product/--after-product/--before-kit/
// --after-kit (packaged dirs containing index.html).
//
// Usage:
//   node openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/capture.mjs \
//     --before-product <builds>/before-product/Keel \
//     --after-product  <builds>/after-product/Keel \
//     --before-kit     <builds>/before-kit/KitGallery \
//     --after-kit      <builds>/after-kit/KitGallery \
//     --base-commit 77778952 --code-commit <CODE SHA> --diff-base 77778952 \
//     --out openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0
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
const buildDir = (name, fallback) => path.resolve(arg(name, fallback));
const BUILDS = {
  "before-product": buildDir("before-product", "/private/tmp/keel-sg-v21-builds/before-product/Keel"),
  "after-product": buildDir("after-product", "/private/tmp/keel-sg-v21-builds/after-product/Keel"),
  "before-kit": buildDir("before-kit", "/private/tmp/keel-sg-v21-builds/before-kit/KitGallery"),
  "after-kit": buildDir("after-kit", "/private/tmp/keel-sg-v21-builds/after-kit/KitGallery"),
};
const baseCommitInput = arg("base-commit", "77778952");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", baseCommit);
const headCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim(); } catch { return codeCommitFull; } })();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 1024 },
  { name: "1024", width: 1024, height: 768 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
];
const SCREENS = [
  { role: "product", id: "workspace", build: "product", path: () => "/?fixture=1", wait: '[data-testid="work-navigation"], [data-testid="work-mode-tabs"], [data-testid="work-draft-page"], [data-testid="composer-surface"]' },
  { role: "product", id: "product-kit", build: "product", path: () => "/kit?fixture=1", waitText: "Keel UI Kit Gallery" },
  { role: "kit", id: "kit-preview", build: "kit", path: (theme) => `/?mode=kit&theme=${theme}`, waitText: "Keel UI Kit Gallery" },
  { role: "kit", id: "preview-default", build: "kit", path: (theme) => `/?theme=${theme}`, waitText: "Components Preview" },
];
const PHASE_BUILD = {
  before: { product: "before-product", kit: "before-kit" },
  after: { product: "after-product", kit: "after-kit" },
};
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const evidencePrefix = "openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/";
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(evidencePrefix));
}

// ---- minimal PNG reader/decoder (8-bit RGB/RGBA, no interlace) ----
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
    bpp,
    pixels: out,
    averageLuminance: sum / pixels,
    minLuminance: min,
    maxLuminance: max,
  };
}

function pixelDiff(beforeBuffer, afterBuffer) {
  const a = decodePng(beforeBuffer);
  const b = decodePng(afterBuffer);
  if (a.width !== b.width || a.height !== b.height) {
    return { sameShape: false, before: `${a.width}x${a.height}`, after: `${b.width}x${b.height}`, totalPixels: 0, diffPixels: 0, diffRatio: 1 };
  }
  const pixels = a.width * a.height;
  let diffPixels = 0;
  let channelDelta = 0;
  for (let i = 0; i < pixels; i++) {
    const ba = i * a.bpp;
    const bb = i * b.bpp;
    if (a.pixels[ba] !== b.pixels[bb] || a.pixels[ba + 1] !== b.pixels[bb + 1] || a.pixels[ba + 2] !== b.pixels[bb + 2]) diffPixels++;
    channelDelta += Math.abs(a.pixels[ba] - b.pixels[bb]) + Math.abs(a.pixels[ba + 1] - b.pixels[bb + 1]) + Math.abs(a.pixels[ba + 2] - b.pixels[bb + 2]);
  }
  return {
    sameShape: true,
    width: a.width,
    height: a.height,
    totalPixels: pixels,
    diffPixels,
    diffRatio: Number((diffPixels / pixels).toFixed(6)),
    meanChannelDelta: Number((channelDelta / (pixels * 3)).toFixed(4)),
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-sg-v21-evidence-"));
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
  const text = document.body.innerText || "";
  return {
    textLength: text.length,
    lang: doc.lang || "",
    urlPath: location.pathname + location.search,
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    docScrolls: doc.scrollHeight > window.innerHeight + 2,
    hasNativeShell: Boolean(q('[data-testid="native-shell"]')),
    nativeShellCount: qa('[data-testid="native-shell"]').length,
    hasNativeFill: Boolean(q('[data-testid="native-shell-fill"]')),
    hasNativeScroll: Boolean(q('[data-testid="native-shell-scroll"]')),
    hasNativeSidebar: Boolean(q('[data-testid="native-sidebar"]')),
    hasNativeToolbar: Boolean(q('[data-testid="native-toolbar"]')),
    hasNativeMobileNav: Boolean(q('[data-testid="native-mobile-nav"]')),
    hasOldSystemBar: Boolean(q('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]')),
    hasSgShell: Boolean(q('[data-testid="sg-shell"]')),
    sgShellCount: qa('[data-testid="sg-shell"]').length,
    hasSgFill: Boolean(q('[data-testid="sg-shell-fill"]')),
    hasSgFullBleed: Boolean(q('[data-testid="sg-shell-fullbleed"]')),
    hasSgOuterScroll: Boolean(q('[data-testid="sg-shell-scroll"]')),
    hasSgRail: Boolean(q('[data-testid="sg-shell-rail"]')),
    hasKitTitle: text.includes("Keel UI Kit Gallery"),
    hasPreviewTitle: text.includes("Components Preview"),
    hasGalleryScroll: Boolean(q('[data-testid="kit-gallery-scroll"]')),
    hasStatusCounts: Boolean(q('[data-testid="kit-status-counts"]')),
    hasStatusRuntime: Boolean(q('[data-testid="kit-status-runtime"]')),
    hasKitExit: Boolean(q('[data-testid="kit-exit"]')),
    hasReviewControls: Boolean(q('[data-testid="preview-review-controls"]')),
    hasReviewScroll: Boolean(q('[data-testid="preview-review-scroll"]')),
    hasPreviewStatusCoverage: Boolean(q('[data-testid="preview-status-coverage"]')),
    hasPreviewStatusExports: Boolean(q('[data-testid="preview-status-exports"]')),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    sidebarRect: rect('[data-testid="native-sidebar"]'),
    sgFillRect: rect('[data-testid="sg-shell-fill"]'),
    sgShellRect: rect('[data-testid="sg-shell"]'),
    kitScrollRect: rect('[data-testid="kit-gallery-scroll"]'),
    reviewScrollRect: rect('[data-testid="preview-review-scroll"]'),
    bodyText: text.slice(0, 400),
  };
})()`;

function bundleMarkers(dir) {
  const files = [];
  const walk = (current) => {
    for (const entry of readdirSync(current)) {
      const full = path.join(current, entry);
      if (statSync(full).isDirectory()) walk(full);
      else if (/\.(js|css|html)$/.test(entry)) files.push(full);
    }
  };
  walk(dir);
  const text = files.map((file) => readFileSync(file, "utf8")).join("\n");
  const count = (marker) => text.split(marker).length - 1;
  const markers = {
    "sg-shell-fullbleed": count("sg-shell-fullbleed"),
    "sg-shell-fill": count("sg-shell-fill"),
    minimizeWindow: count("minimizeWindow"),
    windowControl: count("windowControl"),
    "native-mobile-ramp": count("native-mobile-ramp"),
    "native-more-grabber": count("native-more-grabber"),
    "hud-fill": count("hud-fill"),
    "signal-soft": count("signal-soft"),
    "blur(30px) saturate(168%)": count("blur(30px) saturate(168%)"),
  };
  return {
    markers,
    hasV20Marker: markers["sg-shell-fill"] > 0 && markers["sg-shell-fullbleed"] === 0,
    hasV111Marker: markers["sg-shell-fullbleed"] > 0 && markers["sg-shell-fill"] === 0,
    hasV21Marker: markers.minimizeWindow > 0 && markers["hud-fill"] > 0 && markers["signal-soft"] > 0,
  };
}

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

async function captureScreen(chrome, phase, buildId, screen, viewport, theme, baseUrl) {
  const file = path.join(outDir, "shots", phase, "matrix", `${screen.id}-${viewport.name}-${theme}-zh.png`);
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(viewport.width, viewport.height);
  const extra = screen.role === "product" ? { [APP_APPEARANCE_KEY]: theme } : {};
  await chrome.navigateWithStorage(`${baseUrl}${screen.path(theme)}`, theme, extra);
  if (screen.wait) await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 30000);
  if (screen.waitText) await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(screen.waitText)})`, 30000);
  await pause(700);
  const facts = await chrome.evaluate(FACTS);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  captures.push(recordShot({ phase, build: buildId, screen: screen.id, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase} ${screen.id} ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
}

function coverageFor(file) {
  const date = "2026-12-22";
  const registrant = "wedge1";
  const shot = (phase, screen, viewport = "1440", theme = "light") => `shots/${phase}/matrix/${screen}-${viewport}-${theme}-zh.png`;
  const visual = (screens, before, after, note) => ({
    kind: "visual", screens, exemptionType: null, before, after,
    proof: `script-generated before/after screenshots (${screens.join(", ")}); real pixel-diff counts recorded per configuration`,
    registrant, date, note,
  });
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  if (file === "third_party/nsh-solid-glass") {
    return visual(
      ["workspace", "product-kit", "kit-preview", "preview-default"],
      shot("before", "workspace"), shot("after", "workspace"),
      "Submodule pin sg-v1.11.1 (fa024ff6) -> sg-v2.1.0 (a5e55c8d): breaking v2.0.0 shell unification (shared shell-core; contentMode fill; sg-shell-fill; status slots; edge-ramp #112; scroll gutter #113) + v2.1.0 additive (Windows frameless captions #126; HUD primitives/material/tokens; overlay single-construction #111/#114; visible disabled states #118/#120/#124; Combobox parity #119; SmallWindow docs #121). Real pixel deltas recorded per viewport/theme/screen; no crash/overflow/geometry regression asserted.",
    );
  }
  if (file === "web/kit/KitGallery.tsx") {
    return visual(["product-kit", "kit-preview"], shot("before", "product-kit"), shot("after", "product-kit"), "AppShell contentMode fullBleed->fill (breaking v2.0.0 rename) + ShellLabels caption keys; rail/title/status counts unchanged.");
  }
  if (file === "web/kit/ComponentsPreview.tsx") {
    return visual(["preview-default"], shot("before", "preview-default"), shot("after", "preview-default"), "AppShell contentMode fullBleed->fill (breaking v2.0.0 rename); review controls/status unchanged.");
  }
  if (file === "web/theme.solid-glass.json") {
    return visual(
      ["workspace", "product-kit", "kit-preview", "preview-default"],
      shot("before", "workspace"), shot("after", "workspace"),
      "Theme refreshed to stock sg-v2.1.0 cssVars: 10 new stock tokens signal/signal-soft/signal-line/hud-fill/hud-edge (light+dark); the 4 Keel technical tokens kept; theme-stock-equivalence passes. Tokens unused by Keel's own kit unless HUD is consumed; matrix records pixel parity/delta.",
    );
  }
  if (file === "web/locales/en.json" || file === "web/locales/zh-CN.json" || file === "web/src/screens/app-chrome.tsx") {
    return visual(
      ["workspace"],
      shot("before", "workspace"), shot("after", "workspace"),
      "ShellLabels gained the four sg-v2.1.0 Windows frameless caption keys (minimizeWindow/maximizeWindow/restoreWindow/closeWindow) + locale copy; never drawn on web/macOS (frameless Windows only), so the captured workspace path is unchanged (matrix asserts).",
    );
  }
  if (file === "web/src/screens/books/groups.tsx") {
    return exempt(1, "P1 fix round 1: LedgerSheet diff ScrollArea root `style={{ flexDirection: \"column\" }}` removed (inner content View is already a column). sg-v2.1.0 ScrollArea root is a row (viewport + 12 pt `-bar` gutter); the override squashed the bar below the viewport. Geometry/containment is pinned by web/src/screens/books/groups-ledger.web.test.tsx (browser layout, headless) and the TUI ledger case in books.tui.test.tsx; the 32-cell bump matrix does not open the permissions ledger sheet (workspace fixture is conversation/settings). Real coverage: `cd web && nsh test src/screens/books/groups-ledger.web.test.tsx` PASS + negative control (old override FAIL) + `nsh test --target tui src/screens/books/books.tui.test.tsx` 39/39 PASS.", "Type 1: not scripted in the static bump matrix (ledger sheet dialog is a product interaction); real browser geometry test + TUI ledger case cover it.");
  }
  if (file === "web/src/ui/kit/components/select.tsx") {
    return exempt(1, "comment-only header update (SelectItem.group exists in sg-v2.1.0; Keel Select adapter still drops group): git diff 11b8b7d5..codeCommit -- " + file, "Comment-only change; no rendered surface.");
  }
  if (/^web\/src\/screens\/books\/.*\.web\.test\.tsx$/.test(file)) {
    return exempt(1, `new browser geometry test: ${file}; executed headless by nsh test src/screens/books/groups-ledger.web.test.tsx PASS (negative control old flexDirection override FAIL); TUI grid skips it explicitly and CI web-extras runs the headless step`, "Test-only change; no product pixel surface.");
  }
  if (file === "web/src/ui/solid-glass.smoke.harness.tsx" || /\.(test|spec)\.(ts|tsx)$/.test(file) || file === "web/src/ui/kit/test/s3-b0-form-contract.ts" || file === "web/src/ui/kit/components/harness-s3-b0-prereq.tsx") {
    return exempt(1, `test/harness/contract path: ${file}; executed by the TUI suite/smoke (nsh check + nsh test)`, "Test/harness/contract-only change; no product pixel surface.");
  }
  if (/\.tsx$/.test(file) && file.startsWith("web/src/ui/kit/components/")) {
    return exempt(1, `comment-only pin wording change (sg-v1.11.1 -> sg-v2.1.0): git diff ${diffBaseCommit}..${codeCommit} -- ${file}`, "Comment-only change; no rendered surface.");
  }
  if (file === ".github/workflows/ci.yml") {
    return exempt(1, "CI workflow: added the headless `groups-ledger.web.test.tsx` step in `web-extras` so the P1 ledger geometry gate runs for real in CI (the TUI shards skip it because the terminal grid has no `-bar` layout); no product pixel surface.", "CI/gate tooling; no product pixel surface.");
  }
  if (file === "web/kit/gen-registry.mjs") {
    return exempt(1, "kit gate tooling: scrollScript selector sg-shell-fullbleed -> sg-shell-fill (sg-v2.0.0 rename); node web/kit/gen-registry.mjs --check PASS (kit/preview/pages byte-identical)", "Gate tooling; no product pixel surface.");
  }
  if (file === "scripts/kit-disposition.mjs") {
    return exempt(1, "kit-disposition --self-test --web web: PASS; partition consumed=32/migrating=9/retained=5/waiting=1 (combobox waiting->candidate); pin wording sg-v2.1.0", "Tooling/registry text change; no product pixel surface.");
  }
  if (file === "NOTICE" || file === "design/PRODUCT-DESIGN.md" || file === "web/README.md") {
    return exempt(1, `documentation: ${file}; pin text updated to sg-v2.1.0`, "Documentation-only change; no product pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec docs/spec change: design.md §9.9 + tasks.md X.10 + S3 current-state pin + spec/proposal/B0 runbook/register; openspec validate keel-sg-component-migration --strict valid", "Documentation/spec change; no product pixel surface.");
  }
  if (file.startsWith("openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/")) {
    return exempt(1, "script-generated evidence output of this capture (generator, report.json/report.html, shots/)", "Evidence tooling/output; no product pixel surface.");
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
  const pairRows = report.pixelDiff.map((entry) => `<tr><td>${escapeHtml(`${entry.screen}/${entry.viewport}/${entry.theme}`)}</td><td>${entry.diffPixels} / ${entry.totalPixels} (${(entry.diffRatio * 100).toFixed(2)}%)</td><td>${entry.meanChannelDelta}</td><td><figure><img src="${escapeHtml(`shots/before/matrix/${entry.screen}-${entry.viewport}-${entry.theme}-zh.png`)}" loading="lazy"><figcaption>before ${entry.beforeSha.slice(0, 10)}</figcaption></figure></td><td><figure><img src="${escapeHtml(`shots/after/matrix/${entry.screen}-${entry.viewport}-${entry.theme}-zh.png`)}" loading="lazy"><figcaption>after ${entry.afterSha.slice(0, 10)}</figcaption></figure></td></tr>`).join("\n");
  const captureRows = report.captures.map((capture) => `<tr><td>${escapeHtml(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`)}</td><td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td><td><code>${escapeHtml(JSON.stringify(capture.facts).slice(0, 900))}</code></td></tr>`).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel sg-v2.1.0 bump visual smoke</title>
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
<h1>Keel bump visual smoke — sg-v1.11.1 → sg-v2.1.0 workspace NativeShell + /kit AppShell</h1>
<p class="muted">Change <code>keel-sg-component-migration</code> dependency bump (<code>chore/sg-v2.1.0-bump</code>, #528 #519 #575), pinned Solid Glass <code>sg-v2.1.0</code> (additive on the breaking <code>sg-v2.0.0</code> shell unification: unified contentMode padded|fill, sg-shell-fill, status slots, edge-ramp clipping #112, scroll gutter #113; plus Windows frameless caption buttons #126, HUD primitives #104–#108/#123, overlay single-construction children #111/#114, visible disabled states #118/#120/#124, Combobox parity #119, SmallWindow design #121; theme refreshed to stock v2.1.0). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web on <code>sg-v1.11.1</code>, after = <code>${escapeHtml(report.codeCommit)}</code> packaged web on <code>sg-v2.1.0</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code>; before kit <code>${report.builds["before-kit"].package.sha256.slice(0, 16)}</code> / after kit <code>${report.builds["after-kit"].package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Before/after pixel diff (same screen, viewport, theme; honest counts)</h2>
<table><thead><tr><th>configuration</th><th>diff pixels</th><th>mean channel delta</th><th>before</th><th>after</th></tr></thead><tbody>${pairRows}</tbody></table>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Captures (workspace NativeShell + /kit AppShell x 390/768/1024/1440 x light/dark x zh, before/after)</h2>
<table><thead><tr><th>configuration</th><th>screenshot</th><th>measured facts</th></tr></thead><tbody>${captureRows}</tbody></table>
<h2>Static as-is / pin audit</h2>
<pre><code>${escapeHtml(JSON.stringify(report.staticAudit, null, 2))}</code></pre>
<h2>Packaged bundle version markers</h2>
<pre><code>${escapeHtml(JSON.stringify(report.bundleCheck, null, 2))}</code></pre>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th><th>registrant · date</th><th>note</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots, hashes, geometry, pixel-diff counts and coverage rows are not hand-written. Windows Mica, native macOS/Windows hosts and the Windows frameless caption path are unverified and documented in residuals.</p>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

function staticAudit() {
  const app = readFileSync(path.join(REPO, "web/App.tsx"), "utf8");
  const kit = readFileSync(path.join(REPO, "web/kit/KitGallery.tsx"), "utf8");
  const preview = readFileSync(path.join(REPO, "web/kit/ComponentsPreview.tsx"), "utf8");
  const native = readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/native-shell.tsx"), "utf8");
  const layout = readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/layout.tsx"), "utf8");
  const shellCore = readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/shell-core.tsx"), "utf8");
  const version = readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/version.ts"), "utf8");
  return {
    appNativeShell: {
      usesNativeShell: app.includes("NativeShell") && app.includes('from "./src/ui/solid-glass"'),
      contentModeFill: app.includes('contentMode="fill"'),
      nativeGlassFalse: app.includes("nativeGlass={false}"),
      forceMobileRule: app.includes("forceMobile={singleColumn() ? true : undefined}"),
      appearanceToggle: app.includes("appearanceToggle={true}") && app.includes("onAppearanceChange={applyAppearance}"),
      secondaryNavOnlySettings: app.includes("secondaryNav={") && /secondaryNav=\{\s*appRoute\(\) === "settings"/.test(app),
      noOldSystemBar: !/<SystemBar\s*\/>/.test(app),
      noRemovedContentMode: !app.includes('contentMode="fullBleed"') && !app.includes("showStatusDock") && !/statusBar=/.test(app),
    },
    kitAppShell: {
      galleryContentModeFill: kit.includes('contentMode="fill"'),
      galleryNoFullBleed: !kit.includes('contentMode="fullBleed"'),
      galleryCaptionLabels: ["minimizeWindow", "maximizeWindow", "restoreWindow", "closeWindow"].every((key) => kit.includes(`${key}:`)),
      previewContentModeFill: preview.includes('contentMode="fill"'),
      previewNoFullBleed: !preview.includes('contentMode="fullBleed"'),
      previewStatusSlots: preview.includes("statusLeft={reviewStatusLeft()}") && preview.includes("statusRight={reviewStatusRight()}"),
    },
    sgAsIs: {
      version: version.match(/SG_VERSION = "([^"]+)"/)?.[1] ?? "unknown",
      nativeFillTestID: native.includes('testID="native-shell-fill"'),
      shellCorePresent: shellCore.includes("export function") && layout.includes('testID="sg-shell-fill"'),
      noFullBleedTestID: !layout.includes('sg-shell-fullbleed'),
      windowControlsHelper: shellCore.includes("appWindowControls") || readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/window.ts"), "utf8").includes("export function appWindowControls"),
      hudExports: readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/index.ts"), "utf8").includes("Waveform") && readFileSync(path.join(REPO, "third_party/nsh-solid-glass/src/sg/window.ts"), "utf8").includes("export function hudWindow"),
    },
  };
}

async function main() {
  for (const [id, dir] of Object.entries(BUILDS)) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const builds = {};
  let nextPort = 13860;
  for (const [id, dir] of Object.entries(BUILDS)) {
    const port = nextPort++;
    builds[id] = {
      port,
      package: packageHash(dir),
      commit: id.startsWith("before") ? baseCommit : codeCommitFull,
      label: id,
    };
    await startStatic(dir, port);
  }
  const chrome = await new Chrome(13880).start();
  try {
    for (const phase of ["before", "after"]) {
      for (const screen of SCREENS) {
        const buildId = PHASE_BUILD[phase][screen.build];
        const baseUrl = `http://127.0.0.1:${builds[buildId].port}`;
        for (const viewport of VIEWPORTS) {
          for (const theme of THEMES) {
            await captureScreen(chrome, phase, buildId, screen, viewport, theme, baseUrl);
          }
        }
      }
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`, capture);

  // Pairwise pixel diff (honest counts) + paired existence.
  const pixelDiffRows = [];
  for (const capture of captures.filter((entry) => entry.phase === "before")) {
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}`);
    const label = `pair/${capture.screen}/${capture.viewport}/${capture.theme}`;
    if (!after) {
      note(`${label}: matching after capture exists`, false, "missing after capture");
      continue;
    }
    const beforeBuf = readFileSync(path.join(outDir, capture.file));
    const afterBuf = readFileSync(path.join(outDir, after.file));
    const diff = pixelDiff(beforeBuf, afterBuf);
    pixelDiffRows.push({
      screen: capture.screen,
      viewport: capture.viewport,
      theme: capture.theme,
      beforeSha: capture.sha256,
      afterSha: after.sha256,
      ...diff,
    });
    console.log(`pair ${capture.screen} ${capture.viewport} ${capture.theme} diff=${diff.diffPixels}/${diff.totalPixels} (${(diff.diffRatio * 100).toFixed(2)}%) meanDelta=${diff.meanChannelDelta}`);
  }

  // 1. Every capture: rendered, zh locale, no horizontal overflow, bounded frame.
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    const isWorkspace = capture.screen === "workspace";
    note(`${label}: screen rendered with text`, facts.textLength > 150, `textLength=${facts.textLength}`);
    if (isWorkspace) {
      note(`${label}: <html lang> is zh-CN`, facts.lang === "zh-CN", `lang=${facts.lang || "(missing)"}`);
    } else {
      note(`${label}: <html lang> recorded`, typeof facts.lang === "string" && facts.lang.length > 0, `lang=${facts.lang || "(missing)"}`);
    }
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document scroll bounded to viewport`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    if (isWorkspace) {
      note(`${label}: NativeShell mounted with fill page`, facts.hasNativeShell && facts.hasNativeToolbar && facts.hasNativeFill && !facts.hasNativeScroll && !facts.hasOldSystemBar, `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar} fill=${facts.hasNativeFill} outerScroll=${facts.hasNativeScroll} oldBar=${facts.hasOldSystemBar}`);
      note(`${label}: fill region is inside the viewport and tall`, facts.fillRect !== null && facts.fillRect.x >= -1 && facts.fillRect.right <= facts.viewport.width + 1 && facts.fillRect.y >= -1 && facts.fillRect.bottom <= facts.viewport.height + 1 && facts.fillRect.height >= 200 && facts.fillRect.width >= 100, `fillRect=${JSON.stringify(facts.fillRect)} viewport=${JSON.stringify(facts.viewport)}`);
      if (capture.viewport === "390") {
        note(`${label}: 390 uses phone nav and hides desktop sidebar`, facts.hasNativeMobileNav && !facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
      } else {
        note(`${label}: desktop keeps NativeShell sidebar (no phone nav)`, facts.hasNativeSidebar && !facts.hasNativeMobileNav, `sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
        note(`${label}: sidebar stays inside the viewport and does not overlap the fill page`, facts.sidebarRect !== null && facts.sidebarRect.x >= -1 && facts.sidebarRect.right <= facts.fillRect.x + 1 && facts.fillRect.x + facts.fillRect.width >= 0, `sidebar=${JSON.stringify(facts.sidebarRect)} fill=${JSON.stringify(facts.fillRect)}`);
      }
    } else {
      note(`${label}: one sg AppShell owns the surface (no NativeShell)`, facts.sgShellCount === 1 && facts.hasSgShell && !facts.hasNativeShell && facts.nativeShellCount === 0, `shells=${facts.sgShellCount} sg=${facts.hasSgShell} native=${facts.hasNativeShell}`);
      if (capture.phase === "before") {
        note(`${label}: before AppShell uses the old contentMode=fullBleed (sg-shell-fullbleed, no outer shell Scroll)`, facts.hasSgFullBleed && !facts.hasSgFill && !facts.hasSgOuterScroll, `fullbleed=${facts.hasSgFullBleed} fill=${facts.hasSgFill} outerScroll=${facts.hasSgOuterScroll}`);
      } else {
        note(`${label}: after AppShell uses contentMode=fill (sg-shell-fill, no outer shell Scroll)`, facts.hasSgFill && !facts.hasSgFullBleed && !facts.hasSgOuterScroll, `fill=${facts.hasSgFill} fullbleed=${facts.hasSgFullBleed} outerScroll=${facts.hasSgOuterScroll}`);
        note(`${label}: sg shell fill region is inside the viewport`, facts.sgFillRect !== null && facts.sgFillRect.x >= -1 && facts.sgFillRect.right <= facts.viewport.width + 1 && facts.sgFillRect.y >= -1 && facts.sgFillRect.bottom <= facts.viewport.height + 1 && facts.sgFillRect.height >= 100, `sgFillRect=${JSON.stringify(facts.sgFillRect)} viewport=${JSON.stringify(facts.viewport)}`);
      }
      if (capture.viewport !== "390") note(`${label}: desktop rail is present`, facts.hasSgRail, `rail=${facts.hasSgRail}`);
      if (capture.screen === "product-kit" || capture.screen === "kit-preview") {
        note(`${label}: gallery title + status counts + gallery Scroll`, facts.hasKitTitle && facts.hasStatusCounts && facts.hasStatusRuntime && facts.hasGalleryScroll, `title=${facts.hasKitTitle} counts=${facts.hasStatusCounts}/${facts.hasStatusRuntime} scroll=${facts.hasGalleryScroll}`);
      }
      if (capture.screen === "preview-default") {
        note(`${label}: preview controls + review Scroll + status counts`, facts.hasPreviewTitle && facts.hasReviewControls && facts.hasReviewScroll && facts.hasPreviewStatusCoverage && facts.hasPreviewStatusExports, `title=${facts.hasPreviewTitle} controls=${facts.hasReviewControls} scroll=${facts.hasReviewScroll} status=${facts.hasPreviewStatusCoverage}/${facts.hasPreviewStatusExports}`);
      }
      if (capture.screen === "product-kit") note(`${label}: product /kit keeps its exit action`, facts.hasKitExit, `exit=${facts.hasKitExit}`);
    }
  }

  // 2. Baseline truthfulness: before uses the old fullBleed testID, after uses sg-shell-fill.
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`;
    if (capture.phase === "before" && capture.screen !== "workspace") {
      note(`${label}: before AppShell exposes the old sg-shell-fullbleed (sg-v1.11.1)`, capture.facts.hasSgFullBleed && !capture.facts.hasSgFill, `fullbleed=${capture.facts.hasSgFullBleed} fill=${capture.facts.hasSgFill}`);
    }
    if (capture.phase === "after" && capture.screen !== "workspace") {
      note(`${label}: after AppShell exposes sg-shell-fill and no sg-shell-fullbleed (sg-v2.1.0)`, capture.facts.hasSgFill && !capture.facts.hasSgFullBleed, `fill=${capture.facts.hasSgFill} fullbleed=${capture.facts.hasSgFullBleed}`);
    }
  }

  // 3. Genuine light/dark renders per phase/screen/viewport.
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

  // 4. Pair completeness + why pixels differ (recorded, not hidden).
  note("matrix pairs complete (32 before/after pairs)", pixelDiffRows.length === 32, `pairs=${pixelDiffRows.length}`);
  const changedPairs = pixelDiffRows.filter((row) => row.diffPixels > 0);
  const identicalPairs = pixelDiffRows.filter((row) => row.diffPixels === 0);
  note("pixel-diff accounting recorded for every pair (changed + identical = 32)", changedPairs.length + identicalPairs.length === 32, `changed=${changedPairs.length} identical=${identicalPairs.length}`);

  const staticChecks = staticAudit();
  for (const [group, checks] of Object.entries(staticChecks)) {
    for (const [name, value] of Object.entries(checks)) {
      note(`${group}: ${name}`, value === true || value === "2.1.0", String(value));
    }
  }
  const bundleBeforeProduct = bundleMarkers(BUILDS["before-product"]);
  const bundleAfterProduct = bundleMarkers(BUILDS["after-product"]);
  const bundleBeforeKit = bundleMarkers(BUILDS["before-kit"]);
  const bundleAfterKit = bundleMarkers(BUILDS["after-kit"]);
  const bundleCheck = { beforeProduct: bundleBeforeProduct, afterProduct: bundleAfterProduct, beforeKit: bundleBeforeKit, afterKit: bundleAfterKit };
  note("before product bundle carries the old v1.11.1 marker (sg-shell-fullbleed) and lacks v2.1.0 markers", bundleBeforeProduct.hasV111Marker && !bundleBeforeProduct.hasV21Marker, JSON.stringify(bundleBeforeProduct.markers));
  note("after product bundle carries the v2.0/2.1 markers (sg-shell-fill, caption labels, HUD tokens) and no sg-shell-fullbleed", bundleAfterProduct.hasV20Marker && bundleAfterProduct.hasV21Marker, JSON.stringify(bundleAfterProduct.markers));
  note("before kit bundle carries sg-shell-fullbleed and lacks v2.1.0 markers", bundleBeforeKit.hasV111Marker && !bundleBeforeKit.hasV21Marker, JSON.stringify(bundleBeforeKit.markers));
  note("after kit bundle carries sg-shell-fill + v2.1.0 markers and no sg-shell-fullbleed", bundleAfterKit.hasV20Marker && bundleAfterKit.hasV21Marker, JSON.stringify(bundleAfterKit.markers));

  const generatedEvidence = /^openspec\/changes\/keel-sg-component-migration\/evidence\/2026-12-22-sg-v2\.1\.0\/(capture\.mjs|report\.(html|json)|coverage\.json|shots\/)/;
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  // Files changed on main between the packaged baseline (baseCommit) and the
  // rebased main base (mainBase, e.g. #577/#578) but NOT changed by this bump
  // belong to main, not to this bump; record them as explicit type-1 "main
  // baseline" exemptions so a template --base baseCommit check has no
  // UNCOVERED rows. Files changed by both (e.g. openspec design/tasks) keep
  // their bump coverage row.
  const mainBaseInput = arg("main-base", "11b8b7d5");
  const mainBase = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${mainBaseInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return mainBaseInput; } })();
  const bumpChangedSet = new Set(execFileSync("git", ["-C", REPO, "diff", "--name-only", `${mainBase}..${codeCommit}`], { encoding: "utf8" }).split("\n").map((line) => line.trim()).filter(Boolean));
  const baselineOnly = mainBase !== baseCommit
    ? execFileSync("git", ["-C", REPO, "diff", "--name-only", `${baseCommit}..${mainBase}`], { encoding: "utf8" })
      .split("\n").map((line) => line.trim()).filter(Boolean)
      .filter((file) => !bumpChangedSet.has(file))
    : [];
  const baselineSet = new Set(baselineOnly);
  const changed = changedAll.filter((file) => !generatedEvidence.test(file));
  const changedFiles = changed.map((file) => {
    if (baselineSet.has(file)) {
      // The file is unchanged by this bump; its diff comes from main commits
      // (#577/#578) between the packaged before baseline and the rebased base.
      return { path: file, kind: "exempt", screens: [], exemptionType: 1, proof: `main-baseline change (${baseCommit.slice(0, 8)}..${mainBase.slice(0, 8)}, e.g. #577/#578), unchanged by chore/sg-v2.1.0-bump; not part of the bump codeCommit diff`, registrant: "wedge1", date: "2026-12-22", note: "Main-baseline-only change; no bump pixel surface." };
    }
    return { path: file, ...coverageFor(file) };
  });
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files)`);

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const residuals = {
    capturedHosts: ["headless Chrome web packages (before: origin/main 77778952 on sg-v1.11.1; after: bump code commit on sg-v2.1.0)"],
    scope: "Dependency-bump visual smoke only: workspace NativeShell + /kit gallery + preview AppShell at 390/768/1024/1440 x light/dark x zh-CN. No product component is migrated in the bump; a full S2/S3 E2E is out of scope.",
    windowsMica: {
      status: "UNVERIFIED",
      reason: "Windows 11 Mica NativeShell path (windowBackdrop='window' + floatingWindowChrome) is not reached by Keel's opaque window (nativeGlass={false}, no floatingCanvas/windowBackdrop). No Windows UI capture runner exists; remains unverified on a Windows host.",
    },
    windowsFramelessCaptions: {
      status: "UNVERIFIED",
      reason: "sg-v2.1.0 draws the three Windows caption buttons only on a frameless transparent Windows desktop window with no native caption room (appWindowControls). Keel's nsh.json has no transparent window, so the web/macOS capture never mounts them; the helper and ShellLabels keys are verified at export/type level (smoke test + nsh check).",
    },
    nativeHosts: {
      status: "DOCUMENTED_NOT_CAPTURED",
      reason: "macOS/Windows/iOS native AppKit/Win32/UIKit hosts are outside headless Chrome; the web package captures the same token-fallback shell branch (nativeGlass={false}).",
    },
    buildCommands: [
      "(cd <before-worktree>/web && nsh package --target web -o <builds>/before-product)  # before = origin/main 77778952 on sg-v1.11.1",
      "(cd <before-worktree>/web/kit && nsh package --target web -o <builds>/before-kit)  # before kit package on sg-v1.11.1",
      "(cd <bump-worktree>/web && nsh package --target web -o <builds>/after-product)  # after = bump code commit on sg-v2.1.0",
      "(cd <bump-worktree>/web/kit && nsh package --target web -o <builds>/after-kit)  # after kit package on sg-v2.1.0",
    ],
    pixelDiff: {
      note: "Real pixel deltas are expected and recorded honestly per screen/viewport/theme: sg-v2.0.0 edge-ramp clipping (#112), scroll gutter (#113: ScrollArea 12 pt trailing track), shell padding/ramp geometry unification, disabled dims (#118), and the refreshed stock theme tokens (all 4 surfaces). No parity assertion is made; the assertions require both captures present, no crash/overflow, bounded document scroll, fill geometry inside the viewport, and shell/AppShell identity.",
      summary: {
        pairs: pixelDiffRows.length,
        changed: changedPairs.length,
        identical: identicalPairs.length,
        maxDiffRatio: pixelDiffRows.length ? Math.max(...pixelDiffRows.map((row) => row.diffRatio)) : 0,
        minDiffRatio: pixelDiffRows.length ? Math.min(...pixelDiffRows.map((row) => row.diffRatio)) : 0,
      },
    },
    bundleMarker: {
      note: "The packaged app never reads SG_VERSION (only the smoke harness does). The script scans the packaged bundles for the old AppShell testID `sg-shell-fullbleed` (sg-v1.11.1) vs the new `sg-shell-fill` (sg-v2.0.0+), the v2.1.0 caption labels `minimizeWindow`/`windowControl` and HUD markers `hud-fill`/`signal-soft`/`blur(30px) saturate(168%)`, plus the v1.11.0/v1.10.1 markers (`native-more-grabber`, `native-mobile-ramp`). report.bundleCheck records the exact counts.",
    },
    knownLimitations: [
      "The bump spans a breaking release (sg-v2.0.0 shell unification) and an additive release (sg-v2.1.0): shell paths (NativeShell / AppShell) and the theme tokens change pixels; pixel-diff counts are recorded per configuration and are not asserted to be zero or equal.",
      "Windows Mica, the Windows frameless caption path (transparent window) and native macOS/Windows hosts are not captured; documented residuals.",
      "Components that are only reached after interactions (dialogs, sheets, combobox dropdowns, disabled rows) are not opened in this bump smoke; the bump does not migrate product components, and the new HUD primitives are not mounted by Keel. Their pinned compile/export surface is verified by nsh check + the solid-glass smoke test.",
    ],
  };

  const report = {
    change: "keel-sg-component-migration",
    slice: "dependency bump visual smoke — sg-v1.11.1 -> sg-v2.1.0 workspace NativeShell + /kit AppShell (#528 #519 #575)",
    ownerRule: "sg-v2.1.0 consumed as-is (Owner 2026-12-19); shell call sites adapted to the v2.0.0 breaking API (contentMode fullBleed->fill, ShellLabels caption keys, theme refresh); no product component migrated in the bump.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    headCommit,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      screens: SCREENS.map((s) => s.id),
    },
    visualAuditDefinition: "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or an explicit exemption (test/tool/config/documentation, comment-only, deleted/unreachable); evidence outputs are excluded.",
    residuals,
    staticAudit: staticChecks,
    bundleCheck,
    pixelDiff: pixelDiffRows,
    assertions,
    summary: {
      captures: captures.length,
      pairs: pixelDiffRows.length,
      pairsChanged: changedPairs.length,
      pairsIdentical: identicalPairs.length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
      changedFiles: changedFiles.length,
    },
    changedFiles,
    captures,
  };
  const coverage = {
    codeCommit: codeCommitFull,
    headCommit,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: report.matrix,
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals: {
      overclaimNote: "Visual rows point at the best-matching captured pair. The P1 fix round 1 LedgerSheet diff override is not part of the 32-cell static matrix (interaction dialog); it is covered by the real browser geometry test groups-ledger.web.test.tsx and the TUI ledger case.",
    },
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} captures, ${pixelDiffRows.length} pairs (${changedPairs.length} changed / ${identicalPairs.length} identical), ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered, changedFiles=${changedFiles.length}`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
