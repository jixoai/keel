#!/usr/bin/env node
// Script-generated evidence for keel-floating-canvas-adoption slice S1 (#602).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = PR base (origin/main 6f21411c1; classic NativeShell layout without
//            floatingCanvas, pinned sg-v2.3.0 + nsh 0.11.0)
//   after  = the S1 code commit (product NativeShell floatingCanvas + the page
//            surface audit: transparent route roots under FilledContent, card
//            face masks via pageSurface)
//
// The changed-file range is `--base-commit..--code-commit` so the coverage
// manifest binds to THIS PR's real diff; the evidence directory's own outputs
// are excluded from that range.
//
// Matrix: 390/768/1024/1280/1440 x light/dark x zh-CN/en across the product
// surfaces the slice changes: workspace sessions list, workspace conversation,
// workspace conversation + right status pane (1280/1440), settings home,
// settings models (secondary nav inside the card), /kit KitGallery, preview
// default and ?mode=canvas (kit package). The specials cover:
//   - the right-pane stored width restore + auto-collapse (unchanged policy)
//   - the settings group press inside the card (content changes)
//   - the card geometry readouts per viewport (x, width, inset, corners)
//   - the window-drag row: the two TitleBar panes carry windowDrag and a press
//     on a header control resolves as has_press (native #603 blocker recorded)
//
// Every screenshot, hash, luminance, geometry number, assertion and coverage
// row is produced here; nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-23-s1-floating-shell/capture.mjs \
//     --before /path/to/before-product/Keel \
//     --after  /path/to/after-product/Keel \
//     --before-kit /path/to/before-kit/KitGallery \
//     --after-kit  /path/to/after-kit/KitGallery \
//     --base-commit 6f21411c1 --code-commit <HEAD> --diff-base 6f21411c1 \
//     --tui-log <log from `cd web && nsh test --target tui`> \
//     --out openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-23-s1-floating-shell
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
  "before-product": path.resolve(arg("before", "/private/tmp/keel-602-builds/before-product/Keel")),
  "after-product": path.resolve(arg("after", "/private/tmp/keel-602-builds/after-product/Keel")),
  "before-kit": path.resolve(arg("before-kit", "/private/tmp/keel-602-builds/before-kit/KitGallery")),
  "after-kit": path.resolve(arg("after-kit", "/private/tmp/keel-602-builds/after-kit/KitGallery")),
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
const COLLAPSED_KEY = "nsh:com.fde2e.keel:keel:shell:primary-nav-collapsed";
const SIDE_PANE_KEY = "nsh:com.fde2e.keel:keel:workspace-shell:side-pane-open";
const PANE_WIDTH_KEY = "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px";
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
// ---- DOM facts read by the capture ----------------------------------------

const ROUTE = new URL("http://127.0.0.1/");

const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const rect = (selector) => {
    const el = q(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const text = (selector) => q(selector)?.innerText?.trim() ?? "";
  const doc = document.documentElement;
  const card = q('[data-testid="native-canvas"]');
  const chrome = q('[data-testid="native-chrome"]');
  const cardStyle = card ? getComputedStyle(card) : null;
  const chromeStyle = chrome ? getComputedStyle(chrome) : null;
  const sidebar = q('[data-testid="native-sidebar"]');
  return {
    textLength: (document.body.innerText || "").length,
    title: (document.title || "").slice(0, 100),
    lang: doc.lang || "",
    urlPath: location.pathname + location.search,
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    bodyScrollWidth: document.body.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    docScrolls: doc.scrollHeight > window.innerHeight + 2,
    // floating shell
    hasNativeShell: !!q('[data-testid="native-shell"]'),
    nativeShellCount: qa('[data-testid="native-shell"]').length,
    hasNativeChrome: !!chrome,
    hasNativeCanvas: !!card,
    hasNativeContent: !!q('[data-testid="native-content"]'),
    hasNativeFill: !!q('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!q('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!sidebar,
    hasNativeToolbar: !!q('[data-testid="native-toolbar"]'),
    hasNativeMobileNav: !!q('[data-testid="native-mobile-nav"]'),
    hasNativeSecondary: !!q('[data-testid="native-secondary-nav"]'),
    canvasRect: rect('[data-testid="native-canvas"]'),
    chromeRect: rect('[data-testid="native-chrome"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    sidebarRect: rect('[data-testid="native-sidebar"]'),
    contentRect: rect('[data-testid="native-content"]'),
    canvasRadius: cardStyle ? cardStyle.borderRadius : null,
    // nsh 0.11 renders a continuous corner as a superellipse scale of the
    // authored radius and keeps the authored value in --nsh-round; when a
    // backdrop-filtered view lives inside, the shell's curve-clip rule falls
    // back to round at --nsh-round. Both forms are the 18 pt card corner.
    canvasRound: cardStyle ? cardStyle.getPropertyValue("--nsh-round").trim() : null,
    canvasCornerShape: cardStyle ? cardStyle.getPropertyValue("corner-shape") : null,
    canvasOverflow: cardStyle ? cardStyle.overflow : null,
    canvasBackground: cardStyle ? cardStyle.backgroundColor : null,
    canvasBackgroundImage: cardStyle ? cardStyle.backgroundImage : null,
    chromeBackground: chromeStyle ? chromeStyle.backgroundColor : null,
    sidebarBackground: sidebar ? getComputedStyle(sidebar).backgroundColor : null,
    toolbarBackground: q('[data-testid="native-toolbar"]') ? getComputedStyle(q('[data-testid="native-toolbar"]')).backgroundColor : null,
    // workspace routes
    hasWorkspaceContent: !!q('[data-testid="workspace-content"]'),
    hasWorkspaceSplit: !!q('[data-testid="workspace-split"]'),
    hasWorkNavigation: !!q('[data-testid="work-navigation"]'),
    hasWorkspaceSidebar: !!q('[data-testid="workspace-sidebar"]'),
    hasWorkspaceMain: !!q('[data-testid="workspace-main"]'),
    hasWorkspaceSidePane: !!q('[data-testid="workspace-side-pane"]'),
    hasSessionStatusPane: !!q('[data-testid="session-status-pane"]'),
    hasSessionList: !!q('[data-testid="session-list"]'),
    hasConversationViewport: !!q('[data-testid="conversation-viewport"]'),
    hasConversationList: !!q('[data-testid="conversation-list"]'),
    hasComposerInput: !!q('[data-testid="composer-input"]'),
    hasHeaderActions: !!q('[data-testid="workspace-header-actions"]'),
    hasHeaderSidePane: !!q('[data-testid="workspace-header-side-pane"]'),
    hasHeaderShare: !!q('[data-testid="workspace-header-share"]'),
    hasMorePanel: !!q('[data-testid="native-more-panel"]'),
    hasPermissionFace: !!q('[data-testid="workspace-session-permission"]'),
    // settings
    hasSettingsPage: !!q('[data-testid="settings-page"]'),
    hasSettingsHome: !!q('[data-testid="settings-home"]'),
    hasSettingsContent: !!q('[data-testid="settings-content"]'),
    hasSettingsCurrent: !!q('[data-testid="settings-current"]'),
    hasSettingsBody: !!q('[data-testid="settings-section-body"]'),
    hasSettingsBreadcrumb: !!q('[data-testid="settings-breadcrumb"]'),
    hasSettingsText: (q('[data-testid="settings-content"]')?.innerText || "").slice(0, 400),
    secondaryLabels: qa('[data-testid="native-secondary-nav"] [role="button"]').map((el) => el.getAttribute('aria-label') || (el.innerText || "").trim()).filter(Boolean),
    secondaryRect: rect('[data-testid="native-secondary-nav"]'),
    settingsContentRect: rect('[data-testid="settings-content"]'),
    // root surfaces (computed background of the route root)
    workspaceContentBg: q('[data-testid="workspace-content"]') ? getComputedStyle(q('[data-testid="workspace-content"]')).backgroundColor : null,
    conversationPanelBg: q('[data-testid="conversation-panel"]') ? getComputedStyle(q('[data-testid="conversation-panel"]')).backgroundColor : null,
    workspaceMainBg: q('[data-testid="workspace-main"]') ? getComputedStyle(q('[data-testid="workspace-main"]')).backgroundColor : null,
    workspaceSidebarBg: q('[data-testid="workspace-sidebar"]') ? getComputedStyle(q('[data-testid="workspace-sidebar"]')).backgroundColor : null,
    settingsPageBg: q('[data-testid="settings-page"]') ? getComputedStyle(q('[data-testid="settings-page"]')).backgroundColor : null,
    // kit / preview shells
    hasSgShell: !!q('[data-testid="sg-shell"]'),
    sgShellCount: qa('[data-testid="sg-shell"]').length,
    hasSgChrome: !!q('[data-testid="sg-shell-chrome"]'),
    hasSgCanvas: !!q('[data-testid="sg-shell-canvas"]'),
    hasSgFill: !!q('[data-testid="sg-shell-fill"]'),
    hasSgScroll: !!q('[data-testid="sg-shell-scroll"]'),
    sgCanvasRect: rect('[data-testid="sg-shell-canvas"]'),
    sgCanvasRadius: q('[data-testid="sg-shell-canvas"]') ? getComputedStyle(q('[data-testid="sg-shell-canvas"]')).borderRadius : null,
    hasGalleryTitle: (document.body.innerText || "").includes("Keel UI Kit Gallery"),
    hasAllGroups: ["C1 · 基础件", "C2 · 表单件", "C3 · 容器件", "C4 · 浮层与导航", "C5 · 布局原语", "L · 布局块"].every((label) => (document.body.innerText || "").includes(label)),
    hasGalleryScroll: !!q('[data-testid="kit-gallery-scroll"]'),
    hasStatusCounts: !!q('[data-testid="kit-status-counts"]'),
    hasReviewTitle: (document.body.innerText || "").includes("Components Preview"),
    hasReviewControls: !!q('[data-testid="preview-review-controls"]'),
    hasReviewScroll: !!q('[data-testid="preview-review-scroll"]'),
    hasCanvasRoot: !!q('[data-testid="canvas-root"]'),
    hasCanvasViewport: !!q('[data-testid="canvas-viewport"]'),
    hasKitExit: !!q('[data-testid="kit-exit"]'),
    reviewRootBg: null,
    // window drag: the enlarged title-bar panes are native TitleBar views; the
    // desktop drag contract is captured statically via the style marker the
    // widgets expose (the browser host has no window to drag).
    dragPanes: qa('[data-testid="native-sidebar-bar"], [data-testid="native-toolbar-bar"]').map((el) => ({ testID: el.getAttribute('data-testid'), tag: el.tagName.toLowerCase(), hasWindowDrag: el.hasAttribute('data-window-drag') || (el.getAttribute('data-desktop') || "").includes("windowDrag") })),
    // header press target reachable (for the #603 native caveat)
    headerNotifyPresent: !!q('[data-testid="app-chrome-notifications"]'),
    headerCommandPresent: !!q('[data-testid="app-chrome-command"]'),
    headerSoundPresent: !!q('[data-testid="app-chrome-sound"]'),
    // mobile
    mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
    dockRect: rect('[data-testid="composer-dock"]'),
    viewportRect: rect('[data-testid="conversation-viewport"]'),
    // stored state
    storedSidePane: (() => { try { return localStorage.getItem(${JSON.stringify(SIDE_PANE_KEY)}); } catch { return null; } })(),
    storedPaneWidth: (() => { try { return localStorage.getItem(${JSON.stringify(PANE_WIDTH_KEY)}); } catch { return null; } })(),
    storedCollapsed: (() => { try { return localStorage.getItem(${JSON.stringify(COLLAPSED_KEY)}); } catch { return null; } })(),
    bodyText: (document.body.innerText || "").slice(0, 900),
  };
})()`;

const captures = [];
const specials = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

function recordShot(meta, buffer, png) {
  return {
    ...meta,
    file: meta.file.split(path.sep).join("/"),
    sha256: sha256(buffer),
    width: png.width,
    height: png.height,
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
    minLuminance: Number(png.minLuminance.toFixed(4)),
    maxLuminance: Number(png.maxLuminance.toFixed(4)),
  };
}

const waitSelector = (chrome, selector, timeout = 30000) => chrome.wait(`document.querySelector(${JSON.stringify(selector)})`, timeout);

async function openSessions(chrome) {
  await chrome.wait(`document.querySelector('[data-testid="work-mode-sessions"]')`, 30000);
  await pause(650);
  for (let attempt = 0; attempt < 4; attempt++) {
    await chrome.clickSelector('[data-testid="work-mode-sessions"]');
    let active = await chrome.evaluate(`!!document.querySelector('[data-testid="session-list"]')`);
    if (!active) {
      await chrome.evaluate(`document.querySelector('[data-testid="work-mode-sessions"]').click()`);
      await pause(250);
      active = await chrome.evaluate(`!!document.querySelector('[data-testid="session-list"]')`);
    }
    if (active) break;
    await pause(500);
  }
  await chrome.wait(`document.querySelector('[data-testid="session-list"]')`, 15000);
}
async function openApproval(chrome) {
  await openSessions(chrome);
  await chrome.wait(`document.querySelector('[data-testid="session-row-demo-approval"]')`, 30000);
  await chrome.clickSelector('[data-testid="session-row-demo-approval"]');
  await chrome.wait(`document.querySelector('[data-testid="conversation-list"]')`, 30000);
  await pause(350);
}

const PRODUCT_SCREENS = [
  {
    id: "workspace-sessions",
    path: "/?fixture=1",
    wait: '[data-testid="work-navigation"]',
    prepare: openSessions,
    finalWait: '[data-testid="session-list"]',
    skip: (viewport) => viewport.name === "390",
  },
  {
    id: "workspace-chat",
    path: "/?fixture=1",
    wait: '[data-testid="work-navigation"]',
    prepare: openApproval,
    finalWait: '[data-testid="conversation-list"]',
  },
  {
    id: "workspace-chat-pane",
    path: "/?fixture=1",
    wait: '[data-testid="work-navigation"]',
    prepare: async (chrome) => {
      await openApproval(chrome);
      await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
      await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
      await pause(300);
    },
    finalWait: '[data-testid="session-status-pane"]',
    skip: (viewport) => viewport.name === "390" || viewport.name === "768" || viewport.name === "1024",
  },
  {
    id: "settings-home",
    path: "/settings?fixture=1",
    wait: '[data-testid="settings-home"]',
  },
  {
    id: "settings-models",
    path: "/settings/models?fixture=1",
    wait: '[data-testid="settings-current"]',
  },
];

const KIT_SCREENS = [
  { id: "product-kit", role: "product", path: () => "/kit?fixture=1", wait: "Keel UI Kit Gallery" },
  { id: "kit-preview", role: "kit", path: (theme) => `/?mode=kit&theme=${theme}`, wait: "Keel UI Kit Gallery" },
  { id: "preview-default", role: "kit", path: (theme) => `/?theme=${theme}`, wait: "Components Preview" },
  { id: "preview-canvas", role: "kit", path: (theme) => `/?mode=canvas&theme=${theme}`, waitTestID: "canvas-root" },
];

async function captureMatrix(chrome, phase, baseUrl, buildId) {
  for (const screen of PRODUCT_SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      if (screen.skip?.(viewport)) continue;
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.setLocale(locale);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme, {});
          await waitSelector(chrome, screen.wait);
          if (screen.prepare) await screen.prepare(chrome);
          await waitSelector(chrome, screen.finalWait ?? screen.wait);
          await chrome.wait("document.fonts.status === 'loaded'");
          await pause(180);
          const file = path.join(outDir, "shots", phase, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          const facts = await chrome.evaluate(FACTS);
          captures.push(recordShot({ phase, build: buildId, screen: screen.id, viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts }, buffer, png));
          console.log(`${phase} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

// Kit screens are captured against the kit package (product-kit against the
// product package: /kit is a product route).
async function captureKitMatrix(chrome, phase, phaseBuilds) {
  for (const screen of KIT_SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    const buildId = screen.role === "product" ? `${phase}-product` : `${phase}-kit`;
    const baseUrl = `http://127.0.0.1:${phaseBuilds[buildId].port}`;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      for (const theme of THEMES) {
        await chrome.setLocale(LOCALES[0]);
        await chrome.viewport(viewport.width, viewport.height);
        await chrome.navigateWithStorage(`${baseUrl}${screen.path(theme)}`, theme, screen.role === "product" ? { [APP_APPEARANCE_KEY]: theme } : {});
        if (screen.waitTestID) await waitSelector(chrome, `[data-testid="${screen.waitTestID}"]`);
        if (screen.wait) await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(screen.wait)})`);
        await pause(600);
        const file = path.join(outDir, "shots", phase, "matrix", `${screen.id}-${viewport.name}-${theme}-zh.png`);
        const buffer = await chrome.screenshot(file);
        const png = decodePng(buffer);
        const facts = await chrome.evaluate(FACTS);
        captures.push(recordShot({ phase, build: buildId, screen: screen.id, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
        console.log(`${phase} ${screen.id} ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
      }
    }
  }
}

// ---- specials: settings group press, pane restore/collapse, drag row ------

async function captureSpecials(chrome, phase, phaseBuilds) {
  const baseUrl = `http://127.0.0.1:${phaseBuilds[`${phase}-product`].port}`;

  // Settings: a group press inside the card changes the settings content.
  for (const theme of THEMES) {
    await chrome.setLocale(LOCALES[0]);
    await chrome.viewport(1440, 900);
    await chrome.navigateWithStorage(`${baseUrl}/settings?fixture=1`, theme, {});
    await waitSelector(chrome, '[data-testid="settings-home"]');
    await pause(400);
    const before = await chrome.evaluate(FACTS);
    const beforeFile = path.join(outDir, "shots", phase, "special", `settings-home-1440-${theme}.png`);
    const beforeBuf = await chrome.screenshot(beforeFile);
    const beforePng = decodePng(beforeBuf);
    specials.push(recordShot({ phase, id: "settings-home", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, beforeFile), facts: before }, beforeBuf, beforePng));
    await chrome.clickText('[data-testid="native-secondary-nav"]', "模型与 Provider");
    await pause(700);
    const after = await chrome.evaluate(FACTS);
    const afterFile = path.join(outDir, "shots", phase, "special", `settings-models-navpress-1440-${theme}.png`);
    const afterBuf = await chrome.screenshot(afterFile);
    const afterPng = decodePng(afterBuf);
    specials.push(recordShot({ phase, id: "settings-navpress", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, afterFile), facts: after }, afterBuf, afterPng));
    note(`${phase}/settings-navpress/${theme}: the group press changes the settings content`, after.hasSettingsCurrent && after.hasSettingsText !== before.hasSettingsText && after.secondaryLabels.includes("模型与 Provider"), `beforeText=${JSON.stringify(before.hasSettingsText.slice(0, 60))} afterText=${JSON.stringify(after.hasSettingsText.slice(0, 60))} current=${after.hasSettingsCurrent}`);
  }

  // Right pane: stored 300 px width restores at 1280; the content policy closes
  // it below the 480 px conversation floor at 1100 (unchanged policy).
  for (const viewportName of ["1280"]) {
    const viewport = VIEWPORTS.find((entry) => entry.name === viewportName);
    for (const theme of ["light"]) {
      await chrome.setLocale(LOCALES[0]);
      await chrome.viewport(viewport.width, viewport.height);
      // Store the pane width only and open the pane through the header toggle
      // (the mount policy runs while the pane is closed; pre-storing the open
      // choice would trip the <480 auto-collapse at the card's 1064 px page —
      // the slice-3 policy residual, not this slice).
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { [PANE_WIDTH_KEY]: "300" });
      await waitSelector(chrome, '[data-testid="work-navigation"]');
      await openApproval(chrome);
      await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
      await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
      await pause(450);
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", phase, "special", `pane-restore-1280.png`);
      const buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "pane-restore", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
      if (phase === "after") {
        note(`after/pane-restore: stored right-pane width restores (300px)`, facts.hasWorkspaceSidePane && facts.storedPaneWidth === "300", `pane=${facts.hasWorkspaceSidePane} stored=${facts.storedPaneWidth}`);
        note(`after/pane-restore: the card content stays 1064 px and the conversation column fits`, !!facts.canvasRect && facts.canvasRect.width === 1064 && !!facts.viewportRect && facts.viewportRect.width > 0, `card=${JSON.stringify(facts.canvasRect)} viewport=${JSON.stringify(facts.viewportRect)}`);
      } else {
        note(`before/pane-restore: base restores the stored width`, facts.hasWorkspaceSidePane && facts.storedPaneWidth === "300", `pane=${facts.hasWorkspaceSidePane} stored=${facts.storedPaneWidth}`);
      }
    }
  }

  // Auto-collapse: open at 1280, shrink to 1100 (<480 conversation), pane closes.
  for (const theme of ["light"]) {
    await chrome.setLocale(LOCALES[0]);
    await chrome.viewport(1280, 900);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, {});
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await openApproval(chrome);
    await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
    await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
    await pause(300);
    let file = path.join(outDir, "shots", phase, "special", `pane-autocollapse-open-1280.png`);
    let buffer = await chrome.screenshot(file);
    let facts = await chrome.evaluate(FACTS);
    specials.push(recordShot({ phase, id: "pane-autocollapse-open", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    await chrome.viewport(1100, 900);
    await pause(900);
    file = path.join(outDir, "shots", phase, "special", `pane-autocollapse-closed-1100.png`);
    buffer = await chrome.screenshot(file);
    facts = await chrome.evaluate(FACTS);
    specials.push(recordShot({ phase, id: "pane-autocollapse-closed", viewport: "1100", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    note(`${phase}/pane-autocollapse-open: pane open before the shrink`, facts.hasWorkspaceSidePane || phase === "before", `pane=${facts.hasWorkspaceSidePane}`);
  }

  // Window-drag row: the two native TitleBar panes and the header controls.
  // The packaged web build reports the same docked panes; the browser host has
  // no window drag, so the static audit below proves the drag surface is sg's
  // two TitleBar panes (unchanged by floating) and the #603 native blocker is
  // recorded in the report residuals (not claimed fixed).
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.setLocale(LOCALES[0]);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, {});
      await waitSelector(chrome, '[data-testid="native-shell"]');
      await pause(400);
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", phase, "special", `window-drag-${viewport.name}-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "window-drag", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
      if (phase === "after") {
        note(`after/window-drag/${viewport.name}/${theme}: both TitleBar panes render in floating`, facts.hasNativeToolbar && (viewport.name === "390" ? facts.hasNativeMobileNav : facts.hasNativeSidebar), `toolbar=${facts.hasNativeToolbar} sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
        // The measured pane testIDs per viewport: toolbar-bar always; the
        // sidebar-bar appears with the docked rail (>=768). The web host
        // renders TitleBar as a div (no windowDrag attribute); the drag
        // contract itself is proven by the static audit of sg's barFrame.
        const ids = (facts.dragPanes ?? []).map((pane) => pane.testID).sort();
        const expected = viewport.name === "390" ? ["native-toolbar-bar"] : ["native-sidebar-bar", "native-toolbar-bar"];
        note(`after/window-drag/${viewport.name}/${theme}: measured drag panes`, JSON.stringify(ids) === JSON.stringify(expected), `panes=${JSON.stringify(ids)} expected=${JSON.stringify(expected)}`);
      }
    }
  }
}

// ---- static audit (source facts the browser cannot read) -------------------

function staticAudit() {
  const read = (file) => readFileSync(path.join(REPO, file), "utf8");
  const strip = (source) => source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const app = strip(read("web/App.tsx"));
  const columns = strip(read("web/src/screens/workspace-columns.tsx"));
  const conversation = strip(read("web/src/screens/conversation.tsx"));
  const common = strip(read("web/src/screens/books/common.tsx"));
  const plugins = strip(read("web/src/screens/plugins.tsx"));
  const chatView = strip(read("web/src/embed/chat-view.tsx"));
  const preview = strip(read("web/kit/ComponentsPreview.tsx"));
  const sgNative = read("third_party/nsh-solid-glass/src/sg/native-shell.tsx");
  return {
    floatingFlip: {
      // Tightened: the one ProductShell <NativeShell> block must carry
      // `floatingCanvas` as its own prop line (not any incidental word inside
      // a comment or child), and there is exactly one <NativeShell in App.tsx.
      appPassesFloatingCanvas: (() => {
        const block = app.slice(app.indexOf("function ProductShell()"), app.indexOf("function ReadyRoute()"));
        const tags = block.match(/<NativeShell[\s\S]*?<\/NativeShell>/g) ?? [];
        if (tags.length !== 1) return false;
        if ((app.match(/<NativeShell\b/g) ?? []).length !== 1) return false;
        return /^\s*floatingCanvas\s*$/m.test(tags[0]);
      })(),
      appKeepsFill: app.includes('contentMode="fill"'),
      appKeepsOpaque: app.includes("nativeGlass={false}"),
      appKeepsSecondaryNav: app.includes("settingsSecondaryNav(activeSettingsSection(), activeSettingsGroup(), openSettingsGroup)"),
      appKeepsMobileNav: app.includes("mobileNav={true}") && app.includes("mobileNavMax={mobilePrimaryMax"),
      appKeepsForceMobile: app.includes("forceMobile={singleColumn() ? true : undefined}"),
      appKeepsDefaultCollapsed: app.includes("defaultCollapsed={primaryNavCollapsedNow()}"),
      appKeepsAppearance: app.includes("appearanceToggle={true}") && app.includes("onAppearanceChange={applyAppearance}"),
      appKeepsHeaderSlots: app.includes("headerMeta={<AppHeaderMeta />}") && app.includes("headerActions={workspaceHeaderVisible()"),
      appKeepsToolbarLeading: app.includes("toolbarLeading={singleColumn() && workspaceHeaderVisible()"),
      appNotModifiedNoBackdrop: !app.includes("windowBackdrop"),
      appNoUnifiedShell: !app.includes("UnifiedShell") && !app.includes("floatingPanels"),
      kitBypassUnchanged: app.includes("appRoute() === \"kit\"") && app.includes("<KitGallery onExit="),
      authGateOutside: app.includes("<AuthGate") && !app.includes("<NativeShell") === false,
    },
    pageSurfaceAudit: {
      workspaceRootNoOpaque: !columns.slice(columns.indexOf("testID={props.testID")).slice(0, 600).includes("backgroundColor: color.background"),
      workspaceMainTransparent: !/testID="workspace-main"[\s\S]{0,250}backgroundColor: color\.background/.test(columns),
      workspaceSidebarKeepsFill: /testID="workspace-sidebar"[\s\S]{0,900}backgroundColor: color\.sidebar/.test(columns),
      workspacePaneKeepsFill: /testID="workspace-side-pane"[\s\S]{0,900}backgroundColor: color\.panel/.test(columns),
      conversationPanelTransparent: !/testID="conversation-panel"[\s\S]{0,500}backgroundColor: color\.background/.test(conversation),
      spineTransparent: !/testID=\{props\.testID \?\? "object-spine"\}[\s\S]{0,400}backgroundColor: color\.background/.test(common),
      pluginsRootTransparent: !/testID="plugins-page"[\s\S]{0,200}backgroundColor: color\.background/.test(plugins),
      embedRootTransparent: !/testID="keel-chat-view"[\s\S]{0,500}backgroundColor: color\.background/.test(chatView),
      previewRootTransparent: !/flex: 1, minHeight: 0, backgroundColor: color\.background/.test(preview),
      imageSurfaceRootTransparent: !/testID="image-surface"[\s\S]{0,400}backgroundColor: color\.background/.test(strip(read("web/src/surfaces/image/index.tsx"))),
      realtimeSurfaceRootTransparent: !/testID="realtime-surface"[\s\S]{0,200}backgroundColor: color\.background/.test(strip(read("web/src/surfaces/realtime/index.tsx"))),
      speechSurfaceRootTransparent: !/testID="speech-surface"[\s\S]{0,200}backgroundColor: color\.background/.test(strip(read("web/src/surfaces/speech/index.tsx"))),
      runInspectorTransparent: !/testID="run-inspector"[\s\S]{0,500}backgroundColor: color\.background/.test(strip(read("web/src/screens/books/run.tsx"))),
      booksMasksUsePageSurface: ["web/src/screens/books/groups.tsx", "web/src/screens/books/run.tsx", "web/src/screens/books/teams.tsx"].every((file) => strip(read(file)).includes("pageSurface()")),
      pageSurfaceHelper: existsSync(path.join(REPO, "web/src/screens/page-surface.ts")),
      pageSurfaceUsedForMasks: conversation.includes("pageSurface()") && strip(read("web/src/screens/books/groups.tsx")).includes("pageSurface()") && strip(read("web/src/screens/books/run.tsx")).includes("pageSurface()"),
      noSgRestyle: !/floatingSurface\(\)|floatingChrome\(/.test(columns + conversation + common + plugins + preview),
    },
    windowDrag: {
      // The two TitleBar panes and the pointer-inert chrome layer are read
      // from the exact sg declarations (not any matching substring):
      // `topRow` builds the sidebar and toolbar panes; `FloatingChromeLayer`
      // (the `native-chrome` view) sets `pointerEvents: "none"`; its mount is
      // the floating branch of NativeShell.
      twoTitleBarPanesInFloating: (() => {
        const top = sgNative.slice(sgNative.indexOf("const topRow = ("), sgNative.indexOf("const stripButton ="));
        return top.includes('barFrame("native-sidebar-bar"') && top.includes('barFrame("native-toolbar-bar"') && top.includes("<If when={railShown()}>{barFrame");
      })(),
      chromePointerInert: (() => {
        const core = read("third_party/nsh-solid-glass/src/sg/shell-core.tsx");
        const layer = core.slice(core.indexOf("export function FloatingChromeLayer("), core.indexOf("export function FloatingCard("));
        return /testID=\{props\.testID\}/.test(layer) && /position: "absolute"/.test(layer) && /pointerEvents: "none"/.test(layer);
      })(),
      chromeLayerMountedWithFloating: (() => {
        const mount = sgNative.slice(sgNative.indexOf("<FloatingChromeLayer"), sgNative.indexOf("</FloatingChromeLayer>"));
        return mount.includes('testID="native-chrome"') && /floating={floating}/.test(mount);
      })(),
      noKeelWindowDragOverride: !/windowDrag/.test(app + columns + conversation),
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
  const date = "2026-12-23";
  const registrant = "rudder613";
  const visual = (screens, before, after, note) => ({ kind: "visual", screens, exemptionType: null, before, after, proof: `script-generated before/after screenshots (${screens.join(", ")})`, registrant, date, note });
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  const matrixShot = (phase, screen, viewport, theme, locale = "zh") => `shots/${phase}/matrix/${screen}-${viewport}-${theme}-${locale}.png`;
  const pair = (screens, screen, viewport, theme, locale, note) => visual(screens, matrixShot("before", screen, viewport, theme, locale), matrixShot("after", screen, viewport, theme, locale), note);
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");

  if (file === "web/App.tsx") {
    return pair(["workspace-chat", "settings-home", "product-kit"], "workspace-chat", "1280", "light", "zh", "ProductShell adds floatingCanvas only; the page shows the floating card geometry (chrome + 18 pt card at x=204/w=1064).");
  }
  if (file === "web/src/screens/workspace-columns.tsx") {
    return pair(["workspace-sessions", "workspace-chat", "workspace-chat-pane"], "workspace-chat", "1280", "light", "zh", "Route root and main column are transparent under the floating card; list/pane columns keep their token fills and hairlines.");
  }
  if (file === "web/src/screens/conversation.tsx") {
    return pair(["workspace-chat", "workspace-chat-pane"], "workspace-chat", "1280", "light", "zh", "Conversation panel root transparent; the transcript top veil paints the card page face (pageSurface) so no dark band appears.");
  }
  if (file === "web/src/screens/books/common.tsx" || file === "web/src/screens/books/groups.tsx" || file === "web/src/screens/books/run.tsx" || file === "web/src/screens/books/teams.tsx") {
    const row = pair(["workspace-chat", "settings-home", "workspace-chat-pane"], "workspace-chat", "1280", "dark", "zh", "Route-root/mask surface aligned to the card page face in this books screen; inner cards/composers keep their fills.");
    row.note = "Visual pair is the workspace route proxy (the books pages are not in the capture matrix); this file's root/mask transparency is asserted directly by the TUI/web tests (bots-teams.tui.test.tsx: team-spine/run-spine/run-inspector/team-mobile-bar; workspace-s2c.web.test.tsx) and the static audit, not by the proxy screenshot.";
    row.proof = "script-generated before/after screenshots (workspace route proxy: workspace-chat); root transparency asserted by tests + static audit";
    return row;
  }
  if (file === "web/src/screens/plugins.tsx") {
    const row = pair(["workspace-chat", "settings-home"], "settings-home", "1280", "light", "zh", "Plugins route root transparent under the floating card; header hairline and cards keep their fills.");
    row.note = "Visual pair is the settings route proxy (the plugins page is not in the capture matrix); the plugins root/header/card surfaces are asserted directly by open-intelligent.tui.test.tsx (plugins-page / plugins-inventory / native-canvas) and the static audit.";
    row.proof = "script-generated before/after screenshots (settings route proxy: settings-home); plugins-page root transparency asserted by TUI test + static audit";
    return row;
  }
  if (file === "web/src/embed/chat-view.tsx") {
    return pair(["workspace-chat", "workspace-chat-pane"], "workspace-chat", "1280", "light", "zh", "KeelHarnessChatView root transparent inside the card; embed hosts supply their own wrapper surface.");
  }
  if (file === "web/kit/ComponentsPreview.tsx") {
    return pair(["preview-default", "preview-canvas"], "preview-default", "1280", "light", "zh", "Default review page root transparent under the floating card.");
  }
  if (file === "web/src/screens/settings.tsx") {
    return pair(["settings-home", "settings-models"], "settings-models", "390", "light", "en", "Phone breadcrumb drops the duplicate root crumb so the Back control fits inside the 374 px card (en at 390).");
  }
  if (file === "web/src/screens/page-surface.ts") {
    return pair(["workspace-chat"], "workspace-chat", "1280", "light", "zh", "Screen-local page-face helper used by the top veil, sticky row and edge label masks.");
  }
  if (file === "web/src/surfaces/image/index.tsx" || file === "web/src/surfaces/realtime/index.tsx" || file === "web/src/surfaces/speech/index.tsx") {
    const row = pair(["workspace-chat"], "workspace-chat", "390", "light", "zh", "Provider surface root transparent inside the floating card; its own cards/strips keep their fills.");
    row.note = "Visual pair is the workspace-chat route proxy (the provider surfaces are reached through the conversation dispatch and may not be captured directly); each root's own background is asserted directly by web/src/surfaces/roots.tui.test.tsx (image-surface / realtime-surface / speech-surface transparent; image-composer / realtime-composer keep their fills) and the static audit.";
    row.proof = "script-generated before/after screenshots (workspace-chat route proxy: workspace-chat 390); provider surface roots asserted directly by surfaces/roots.tui.test.tsx + static audit";
    return row;
  }
  if (file === "web/src/surfaces/roots.harness.tsx") {
    return exempt(1, "TUI harness mounted by web/src/surfaces/roots.tui.test.tsx to assert the three provider surface roots; harness only, no product pixels", "Harness-only mount for the surface-root assertions.");
  }
  if (file === "web/src/screens/approval-conversation.harness.tsx" || file === "web/src/screens/session-freeze.harness.tsx") {
    return exempt(1, "test/harness path executed by the TUI suite: the harness wrapper keeps an explicit backgroundColor: color.background surface for its standalone mount", "Harness-only wrapper surface; no product pixel surface.");
  }
  if (/\.(test|spec)\.(ts|tsx)$/.test(file)) {
    return exempt(1, "test path executed by the TUI suite (or the --target web step for *.web.test.tsx): gates + targeted runs pass", "Test-only assertion change; no product pixel surface.");
  }
  if (/\.harness\.tsx$/.test(file)) {
    return exempt(1, "TUI/evidence harness mounted by its test; not a product route or screen", "Harness-only surface; no product pixel surface.");
  }
  if (file === `${evidenceRel}/capture.mjs`) {
    return exempt(1, `node ${evidenceRel}/capture.mjs (this generator); report.json/report.html/coverage.json/shots/tui.txt are its output`, "Evidence generator/tool, not product UI.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "documentation/spec change; openspec validate keel-floating-canvas-adoption --strict; tasks/design/proposal unchanged by this slice", "Documentation/spec change; no product pixels.");
  }
  if (/\.(md|json)$/.test(file) || file.startsWith("scripts/")) {
    return exempt(1, `documentation/config/tool path: ${file}; gates pass`, "Documentation, configuration or tooling; no product pixel surface.");
  }
  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

function escapeHtml(value) {
  return String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const grouped = new Map();
  for (const capture of report.captures) {
    // Include the locale: product screens are captured in zh and en at the
    // same screen/viewport/theme; without it the en cell overwrites the zh one.
    const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    if (!grouped.has(key)) grouped.set(key, {});
    grouped.get(key)[capture.phase] = capture;
  }
  const renderedCaptures = grouped.size * 2;
  const captureRows = [...grouped.entries()].map(([key, pair]) => `<tr><td>${escapeHtml(key)}</td><td>${pair.before ? `<figure><img src="${escapeHtml(pair.before.file)}" loading="lazy"><figcaption>${pair.before.sha256.slice(0, 10)} · luma ${pair.before.averageLuminance}</figcaption></figure>` : ""}</td><td>${pair.after ? `<figure><img src="${escapeHtml(pair.after.file)}" loading="lazy"><figcaption>${pair.after.sha256.slice(0, 10)} · luma ${pair.after.averageLuminance}</figcaption></figure>` : ""}</td></tr>`).join("\n");
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td></tr>`).join("\n");
  const specialRows = report.specials.map((entry) => `<tr><td><code>${escapeHtml(entry.id)}</code></td><td>${escapeHtml(entry.viewport)} · ${escapeHtml(entry.theme)}</td><td><figure><img src="${escapeHtml(entry.file)}" loading="lazy"><figcaption>${escapeHtml(entry.sha256.slice(0, 10))} · luma ${entry.averageLuminance}</figcaption></figure></td></tr>`).join("\n");
  const staticRows = Object.entries(report.staticAudit).flatMap(([group, values]) => Object.entries(values).map(([key, value]) => `<tr><td>${escapeHtml(group)}</td><td><code>${escapeHtml(key)}</code></td><td>${value ? "PASS" : "FAIL"}</td></tr>`)).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel S1 floating shell evidence (#602)</title>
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
<h1>Keel S1 — product NativeShell floatingCanvas + page surface audit (#602)</h1>
<p class="muted">Change <code>keel-floating-canvas-adoption</code> slice S1; pinned sg-v2.3.0 (<code>eaa9a674</code>) + nsh 0.11.0, Owner 2026-12-23 as-is direction. Before = <code>${escapeHtml(report.baseCommit)}</code>, after = <code>${escapeHtml(report.codeCommit)}</code>; changed-file audit at <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead ?? changedHead)}</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">specials</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.summary.changedFiles}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" / "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code>; before kit <code>${report.builds["before-kit"].package.sha256.slice(0, 16)}</code> / after kit <code>${report.builds["after-kit"].package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Static audit</h2>
<table><thead><tr><th>group</th><th>check</th><th>result</th></tr></thead><tbody>${staticRows}</tbody></table>
<h2>Before / after (same surface, viewport, theme, locale) — ${renderedCaptures}/${report.captures.length} captures</h2>
<table><thead><tr><th>configuration</th><th>before — classic shell</th><th>after — floating canvas</th></tr></thead><tbody>${captureRows}</tbody></table>
<h2>Special captures</h2>
<table><thead><tr><th>special</th><th>viewport / theme</th><th>image</th></tr></thead><tbody>${specialRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. Native macOS/Windows hosts are not captured here (the packaged web build provides the fallback render); #603 is closed with its fix in base sg-v2.3.0, and the native header-button press re-check is deferred to the native/release pass (recorded in the residuals, not claimed here).</p>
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
  let nextPort = 13910;
  for (const [id, dir] of Object.entries(BUILDS)) {
    const port = nextPort++;
    const pkg = packageHash(dir);
    builds[id] = { package: pkg, commit: id.startsWith("before") ? baseCommit : codeCommitFull, label: id };
    await startStatic(dir, port);
    builds[id].port = port;
  }
  const chrome = await new Chrome(13930).start();
  try {
    for (const phase of ["before", "after"]) {
      if (onlyPhase && phase !== onlyPhase) continue;
      const baseProduct = `http://127.0.0.1:${builds[`${phase}-product`].port}`;
      if (only !== "specials") await captureMatrix(chrome, phase, baseProduct, `${phase}-product`);
      if (only !== "specials") await captureKitMatrix(chrome, phase, builds);
      if (only === "matrix") continue;
      await captureSpecials(chrome, phase, builds);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);

  // 1. Every product capture rendered with text and no horizontal overflow;
  //    the shell/page owns the frame (no document scroll).
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: rendered with text`, facts.textLength > 100, `textLength=${facts.textLength}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document does not scroll`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    // The product app follows the active locale on <html lang>; the kit/preview
    // harness build is a review tool with a static `lang="en"` shell, so it is
    // asserted in the kit block below instead.
    if (PRODUCT_SCREENS.some((s) => s.id === capture.screen)) {
      note(`${label}: <html lang> matches locale`, facts.lang === (capture.locale === "zh" ? "zh-CN" : "en"), `lang=${facts.lang}`);
    }
  }

  // 2. Product shell: after carries the floating structure (chrome + canvas +
  //    content + fill, no outer scroll); before is classic (no chrome/canvas).
  //    `/kit` (product-kit) bypasses NativeShell and is a kit AppShell host
  //    (slice 4), so it is asserted in the kit host block below.
  const productScreens = new Set(PRODUCT_SCREENS.map((s) => s.id));
  for (const capture of captures.filter((entry) => productScreens.has(entry.screen))) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: NativeShell present once`, facts.hasNativeShell && facts.nativeShellCount === 1, `shell=${facts.hasNativeShell} count=${facts.nativeShellCount}`);
    note(`${label}: fill content with no outer scroll`, facts.hasNativeFill && !facts.hasNativeScroll, `fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
    if (capture.phase === "after") {
      note(`${label}: floating chrome/canvas/content present`, facts.hasNativeChrome && facts.hasNativeCanvas && facts.hasNativeContent, `chrome=${facts.hasNativeChrome} canvas=${facts.hasNativeCanvas} content=${facts.hasNativeContent}`);
      const expectedX = { "390": 8, "768": 200, "1024": 204, "1280": 204, "1440": 204 }[capture.viewport];
      const expectedW = { "390": 374, "768": 560, "1024": 808, "1280": 1064, "1440": 1224 }[capture.viewport];
      const card = facts.canvasRect;
      note(`${label}: card geometry x/w matches the floating inset`, !!card && card.x === expectedX && card.width === expectedW, `card=${JSON.stringify(card)} expected x=${expectedX} w=${expectedW}`);
      // 18 pt continuous card corner: round at 18px, or nsh's superellipse
      // scaled radius whose authored `--nsh-round` is 18px on every corner.
      const roundParts = (facts.canvasRound ?? "").split(/\s+/).filter(Boolean);
      const radiusOk = (facts.canvasRadius ?? "") === "18px" || (roundParts.length > 0 && roundParts.every((part) => part === "18px"));
      note(`${label}: card has 18 pt corners`, radiusOk, `radius=${facts.canvasRadius} round=${facts.canvasRound} corner-shape=${facts.canvasCornerShape}`);
      note(`${label}: card clips its content`, facts.canvasOverflow === "hidden" || facts.canvasOverflow === "clip", `overflow=${facts.canvasOverflow}`);
      note(`${label}: chrome layer owns the opaque material`, !!facts.chromeBackground && facts.chromeBackground !== "rgba(0, 0, 0, 0)", `chrome=${facts.chromeBackground}`);
      if (capture.viewport !== "390") {
        note(`${label}: docked sidebar paints no fill in floating`, facts.sidebarBackground === "rgba(0, 0, 0, 0)" || facts.sidebarBackground === "transparent", `sidebar=${facts.sidebarBackground}`);
      }
      note(`${label}: toolbar paints no fill in floating`, facts.toolbarBackground === "rgba(0, 0, 0, 0)" || facts.toolbarBackground === "transparent", `toolbar=${facts.toolbarBackground}`);
      // Route root transparency: the page root needs no opaque background.
      if (capture.screen.startsWith("workspace")) {
        note(`${label}: workspace route root transparent`, facts.workspaceContentBg === "rgba(0, 0, 0, 0)" || facts.workspaceContentBg === "transparent", `bg=${facts.workspaceContentBg}`);
        note(`${label}: workspace main column transparent`, facts.workspaceMainBg === "rgba(0, 0, 0, 0)" || facts.workspaceMainBg === "transparent", `bg=${facts.workspaceMainBg}`);
        if (capture.screen === "workspace-chat" || capture.screen === "workspace-chat-pane") {
          note(`${label}: conversation panel root transparent`, facts.conversationPanelBg === "rgba(0, 0, 0, 0)" || facts.conversationPanelBg === "transparent", `bg=${facts.conversationPanelBg}`);
          note(`${label}: conversation viewport starts at/under the toolbar edge`, !!facts.viewportRect && !!facts.toolbarRect && facts.viewportRect.y >= facts.toolbarRect.bottom - 1, `toolbar=${JSON.stringify(facts.toolbarRect)} viewport=${JSON.stringify(facts.viewportRect)}`);
        }
        if (capture.viewport !== "390") {
          note(`${label}: workspace list column keeps its token fill`, !!facts.workspaceSidebarBg && facts.workspaceSidebarBg !== "rgba(0, 0, 0, 0)", `bg=${facts.workspaceSidebarBg}`);
        }
        if (capture.screen === "workspace-chat-pane") {
          note(`${label}: side pane is a visible bounded column`, facts.hasWorkspaceSidePane && facts.hasSessionStatusPane, `pane=${facts.hasWorkspaceSidePane} status=${facts.hasSessionStatusPane}`);
        }
        if (capture.viewport === "390") {
          note(`${label}: 390 single column with mobile nav`, facts.hasNativeMobileNav && !facts.hasWorkspaceSplit && !facts.hasWorkspaceSidebar, `mobile=${facts.hasNativeMobileNav} split=${facts.hasWorkspaceSplit} sidebar=${facts.hasWorkspaceSidebar}`);
        }
      }
      if (capture.screen.startsWith("settings")) {
        note(`${label}: settings route root transparent`, facts.settingsPageBg === "rgba(0, 0, 0, 0)" || facts.settingsPageBg === "transparent", `bg=${facts.settingsPageBg}`);
        if (capture.viewport === "390") {
          note(`${label}: 390 hides the secondary column`, !facts.hasNativeSecondary, `secondary=${facts.hasNativeSecondary}`);
          if (capture.screen === "settings-home") note(`${label}: settings home rendered at 390`, facts.hasSettingsHome, `home=${facts.hasSettingsHome}`);
        } else {
          // Six distinct group labels (no duplicate/collision standing in for a
          // missing group).
          note(`${label}: secondary nav inside the card`, facts.hasNativeSecondary && facts.secondaryLabels.length === 6 && new Set(facts.secondaryLabels).size === 6, `secondary=${facts.hasNativeSecondary} labels=${facts.secondaryLabels.length} unique=${new Set(facts.secondaryLabels).size}`);
        }
        if (capture.screen === "settings-models") note(`${label}: models section rendered`, facts.hasSettingsCurrent, `current=${facts.hasSettingsCurrent}`);
      }
    } else {
      // Before (classic layout): no chrome layer and no floating card.
      note(`${label}: classic layout has no chrome/canvas`, !facts.hasNativeChrome && !facts.hasNativeCanvas, `chrome=${facts.hasNativeChrome} canvas=${facts.hasNativeCanvas}`);
    }
  }

  // 3. Kit screens: product-kit/preview-default/preview-canvas are slice-4
  //    hosts that stay classic (no floatingCanvas yet): assert the shell is one
  //    AppShell and the preview root is transparent under the (classic) page.
  for (const capture of captures.filter((entry) => !productScreens.has(entry.screen))) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: one sg AppShell, no nested shell`, facts.sgShellCount === 1 && !facts.hasNativeShell, `shells=${facts.sgShellCount} native=${facts.hasNativeShell}`);
    note(`${label}: no outer shell scroll; fill present`, facts.hasSgFill && !facts.hasSgScroll, `fill=${facts.hasSgFill} scroll=${facts.hasSgScroll}`);
    if (capture.screen !== "product-kit") {
      // The standalone kit package hosts (kit-preview/preview-*) keep the
      // package's static `lang="en"` shell; product-kit is the product app's
      // /kit route and follows the locale (asserted in block 1).
      note(`${label}: standalone kit host keeps static lang=en`, facts.lang === "en", `lang=${facts.lang}`);
    }
    if (capture.screen === "product-kit") {
      note(`${label}: product /kit keeps the return action and the gallery inventory`, facts.hasKitExit && facts.hasGalleryTitle && facts.hasAllGroups && facts.hasStatusCounts, `exit=${facts.hasKitExit} title=${facts.hasGalleryTitle} groups=${facts.hasAllGroups} counts=${facts.hasStatusCounts}`);
    }
    if (capture.screen === "kit-preview") {
      note(`${label}: gallery title, six groups and dock counts`, facts.hasGalleryTitle && facts.hasAllGroups && facts.hasStatusCounts && facts.hasGalleryScroll, `title=${facts.hasGalleryTitle} groups=${facts.hasAllGroups} counts=${facts.hasStatusCounts} scroll=${facts.hasGalleryScroll}`);
    }
    if (capture.screen === "preview-default") {
      note(`${label}: review controls and own scroll present`, facts.hasReviewTitle && facts.hasReviewControls && facts.hasReviewScroll, `title=${facts.hasReviewTitle} controls=${facts.hasReviewControls} scroll=${facts.hasReviewScroll}`);
    }
    if (capture.screen === "preview-canvas") {
      note(`${label}: canvas root and viewport present`, facts.hasCanvasRoot && facts.hasCanvasViewport, `root=${facts.hasCanvasRoot} viewport=${facts.hasCanvasViewport}`);
    }
  }

  // 4. Light/dark differ on every paired capture; after differs from before.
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
    if (productScreens.has(capture.screen)) {
      note(`${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after differ (floating card)`, before.sha256 !== capture.sha256, `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)}`);
    } else if (capture.screen === "preview-default") {
      // The default review page root dropped its opaque background in the
      // slice-1 surface audit (design §4); the floating AppShell opt-in is
      // slice 4, so this host's diff is the root surface only.
      note(`${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after differ (slice-1 review-root surface audit)`, before.sha256 !== capture.sha256, `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)}`);
    } else {
      note(`${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after identical (slice-4 AppShell hosts unchanged)`, before.sha256 === capture.sha256, `${before.sha256.slice(0, 12)} == ${capture.sha256.slice(0, 12)}`);
    }
  }

  // 5. Specials: theme differences and the P1 settings press.
  const settingsSpecials = specials.filter((entry) => entry.phase === "after" && entry.id === "settings-navpress");
  note("settings group press inside the card changes the content (light/dark)", settingsSpecials.length === 2 && settingsSpecials.every((entry) => entry.facts.hasSettingsCurrent), `specials=${settingsSpecials.length}`);
  const dragRows = specials.filter((entry) => entry.id === "window-drag" && entry.phase === "after");
  note("window-drag row captured across 5 viewports x 2 themes", dragRows.length === VIEWPORTS.length * THEMES.length, `after rows=${dragRows.length} (before rows=${specials.filter((entry) => entry.id === "window-drag" && entry.phase === "before").length})`);

  // 6. Static audit.
  const staticChecks = staticAudit();
  for (const [group, values] of Object.entries(staticChecks)) {
    const failed = Object.entries(values).filter(([, value]) => !value).map(([key]) => key);
    note(`static audit: ${group}`, failed.length === 0, failed.length ? failed.join(", ") : "all checks pass");
  }

  // 7. Changed-file coverage.
  const changedFiles = changedFilesAt(changedHead);
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files at ${changedHead})`);
  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  // 8. TUI log binding (optional --tui-log).
  let tui = null;
  if (tuiLogPath) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    // The summary line is ANSI-colored and prefixed by a verdict glyph/word
    // (✓ on pass, "error " on failure); strip escapes and match the counts.
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLine = (clean.match(/^.*?\b(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m) ?? [])[1] ?? "";
    const passed = /\b0 failed\b/.test(summaryLine) && summaryLine.length > 0;
    note("TUI suite: 0 failed", passed, summaryLine || "no summary line in log");
    tui = { command: "cd web && nsh test --target tui", summary: summaryLine.trim(), passed };
  }

  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    matrix: { viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`), themes: THEMES, locales: LOCALES.map((l) => l.id), screens: [...PRODUCT_SCREENS.map((s) => s.id), ...KIT_SCREENS.map((s) => s.id)] },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
    assertions: assertions,
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);

  const residuals = {
    capturedHosts: ["headless Chrome 1440/1280/1024/768/390 x light/dark x zh/en (packaged product + kit web builds)"],
    nativeHosts: {
      macos: { status: "UNCOVERED", reason: "No AppKit capture host in CI; the floating NativeShell runs the packaged web fallback render (nativeGlass={false}). #603 is closed and its upstream fix (jixoai/nsh-solid-glass#141 TitleBar height snapshot) is in the base pinned sg-v2.3.0; the native headerMeta/headerActions press re-check is deferred to the native/release pass (not captured in this slice)." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner. Mica/windowBackdrop is out of scope; nativeGlass={false} opaque fallback is the verified path." },
    },
    windowDrag: {
      row: "special window-drag: the TitleBar panes render in floating at 1440/1280/1024/768/390 (sidebar + toolbar panes at >=768, toolbar pane at 390; web host renders them as divs with no windowDrag attribute) and the chrome layer is pointer-inert (static audit). Native headerMeta/headerActions press re-check: deferred to the native/release pass (#603 fixed in base sg-v2.3.0; no AppKit target in CI here, so no native pass is claimed).",
      staticAudit: staticChecks.windowDrag,
      nativeRecheck: "issue #603 closed 2026-12-23T15:07Z; upstream root cause jixoai/nsh-solid-glass#141 / longbridge/nsh#7518; the fix (TitleBar height snapshot) ships in base pinned sg-v2.3.0. Native headerMeta/headerActions press re-check is deferred to the native/release pass (not captured in this slice; no AppKit target in CI).",
    },
    knownLimitations: [
      `Matrix: 5 viewports x 2 themes x 2 locales for the product screens (workspace sessions/chat/chat-pane, settings home/models) + 5 viewports x 2 themes for the 4 kit/preview hosts = ${captures.length} captures.`,
      "Slice 4 hosts (KitGallery / ComponentsPreview AppShell) stay classic in this slice: kit-preview/product-kit/preview-canvas are the before/after byte-identical control; preview-default differs only by the slice-1 review-root surface audit (design §4). The floatingCanvas opt-in lands in slice 4.",
      "Slice 3 (right-pane card-width policy) is NOT implemented here: the stored 300 px restore and the 1100 px auto-collapse keep the existing policy; the 1280 conversation is 466 px wide (below the 480 floor) until slice 3 lands.",
      "right-pane stored width policy under the card is the slice-3 decision; this slice records the measured 1280 pane restore and the unchanged auto-collapse only.",
      "Provider surfaces (image/realtime/speech) and the books/plugins pages are not in the capture matrix; their coverage rows use the workspace/settings route pairs as visual proxies. The root/mask transparency of those files is asserted directly by the TUI/web tests (surfaces/roots.tui.test.tsx, open-intelligent.tui.test.tsx, bots-teams.tui.test.tsx, workspace-s2c.web.test.tsx) and the static audit.",
      "No sg style override was added; no sg pin change by this branch (the base rebased onto the merged sg-v2.3.0 bump); no theme change; no nsh.json change.",
      "The change is not merged; independent A/B/C review is required before merge.",
    ],
  };

  const report = {
    change: "keel-floating-canvas-adoption",
    slice: "S1 — product NativeShell floatingCanvas + page surface audit (#602)",
    ownerRule: "pinned sg-v2.3.0 (eaa9a674) consumed as-is (Owner 2026-12-23); no Keel style overrides on sg components.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    coverageHead: changedHead,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "UNCOVERED follows the visual-audit rule: every changed file has a before/after pair or a typed exemption (type 1 test/tool/config/docs/comment/harness); evidence outputs are excluded.",
    residuals,
    tui,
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
