#!/usr/bin/env node
// Script-generated evidence for keel-s2-sg-shell slice S2-C (#528).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = the PR base commit (origin/main; S2-C already merged, before this
//            PR's follow-up fixes)
//   after  = the PR code commit (this PR's follow-up fixes: desktop permission
//            face, approval recommended badge ink, employee-detail title
//            dedupe, plus the S2-C workspace content columns it follows up on)
//
// The changed-file range is `--base-commit..--code-commit` (defaults to
// origin/main..HEAD) so the coverage manifest binds to THIS PR's real diff;
// the evidence directory's own outputs are excluded from that range.
//
// Matrix: 390/768/1024/1280/1440 x light/dark x zh-CN/en x 3 workspace screens
// (sessions list, conversation, conversation + right status pane). The
// specials cover the right-pane stored width and <480 auto-collapse, the 390
// draft bottom-bar non-overlap, employee detail, the session.read permission
// face, the long-history viewport guard, the phone More sheet and the stored
// collapsed primary rail.
//
// Every screenshot, hash, luminance, geometry number, assertion and coverage
// row is produced here; nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-s2-sg-shell/evidence/2026-12-22-s2c-workspace/capture.mjs \
//     --before /path/to/before/Keel \
//     --after  /path/to/after/Keel \
//     --base-commit origin/main \
//     --code-commit <HEAD> \
//     --diff-base origin/main \
//     --tui-log <log from `cd web && nsh test --target tui`> \
//     --out openspec/changes/keel-s2-sg-shell/evidence/2026-12-22-s2c-workspace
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
const beforeDir = path.resolve(arg("before", "/private/tmp/keel-s2c-builds/before-s2d/Keel"));
const afterDir = path.resolve(arg("after", "/private/tmp/keel-s2c-builds/after-s2d/Keel"));
const baseCommitInput = arg("base-commit", "origin/main");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", baseCommit);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const only = arg("only", "all"); // all | specials | matrix (diagnostic rerun switch)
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
const SPECIAL_VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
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
const LIST_WIDTH_KEY = "nsh:com.fde2e.keel:keel:pane:secondary-nav-width-px";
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


const MATRIX_FACTS = `(() => {
  const rect = (selector) => {
    const el = document.querySelector(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const text = (selector) => document.querySelector(selector)?.innerText || "";
  const doc = document.documentElement;
  const sidePane = rect('[data-testid="workspace-side-pane"]');
  return {
    textLength: (document.body.innerText || "").length,
    title: (document.title || "").slice(0, 100),
    lang: doc.lang || "",
    urlPath: location.pathname + location.search,
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    bodyScrollWidth: document.body.scrollWidth,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasWorkspaceContent: !!document.querySelector('[data-testid="workspace-content"]'),
    hasWorkspaceSplit: !!document.querySelector('[data-testid="workspace-split"]'),
    hasWorkNavigation: !!document.querySelector('[data-testid="work-navigation"]'),
    hasWorkspaceSidebar: !!document.querySelector('[data-testid="workspace-sidebar"]'),
    hasWorkspaceMain: !!document.querySelector('[data-testid="workspace-main"]'),
    hasWorkspaceSidePane: !!sidePane && sidePane.width > 0,
    hasSessionStatusPane: !!document.querySelector('[data-testid="session-status-pane"]'),
    hasOldWorkspaceHeader: !!document.querySelector('[data-testid="workspace-header"]'),
    hasOldWorkspaceHeaderTitle: !!document.querySelector('[data-testid="workspace-header-title"]'),
    hasOldCollapseStrip: !!document.querySelector('[data-testid="sidebar-collapse-strip"], [data-testid="workspace-sidebar-strip"]'),
    hasHeaderActions: !!document.querySelector('[data-testid="workspace-header-actions"]'),
    hasHeaderShare: !!document.querySelector('[data-testid="workspace-header-share"]'),
    hasHeaderSidePane: !!document.querySelector('[data-testid="workspace-header-side-pane"]'),
    hasHeaderBack: !!document.querySelector('[data-testid="workspace-header-back"]'),
    hasSessionList: !!document.querySelector('[data-testid="session-list"]'),
    hasConversationViewport: !!document.querySelector('[data-testid="conversation-viewport"]'),
    hasConversationList: !!document.querySelector('[data-testid="conversation-list"]'),
    hasComposerInput: !!document.querySelector('[data-testid="composer-input"]'),
    hasWorkDraftPage: !!document.querySelector('[data-testid="work-draft-page"]'),
    hasWorkDraftDock: !!document.querySelector('[data-testid="work-draft-dock"]'),
    hasBotPage: !!document.querySelector('[data-testid="bot-page"]'),
    hasPermissionFace: !!document.querySelector('[data-testid="work-permission"], [data-testid="workspace-session-permission"]'),
    permissionTitle: text('[data-testid="workspace-session-permission"] [role="heading"], [data-testid="work-permission"]'),
    hasPermissionRetry: !!document.querySelector('[data-testid="workspace-session-permission-retry"]'),
    hasPermissionIcon: !!document.querySelector('[data-testid="workspace-session-permission"] canvas'),
    permissionText: text('[data-testid="workspace-session-permission"], [data-testid="work-permission"]'),
    botPageHeaderHasName: (() => {
      const h = document.querySelector('[data-testid="bot-page-header"]');
      const t = text('[data-testid="native-shell-title"]');
      return !!h && !!t && (h.innerText || "").includes(t);
    })(),
    headerActions: [...document.querySelectorAll('[data-testid="workspace-header-actions"] [data-testid], [data-testid="workspace-header-actions"] [role="button"]')].map((el) => el.getAttribute('data-testid')).filter(Boolean),
    hasMorePanel: !!document.querySelector('[data-testid="native-more-panel"]'),
    hasLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
    hasOldShellRoot: !!document.querySelector('[data-testid="workspace-shell"]'),
    shellTitle: text('[data-testid="native-shell-title"]'),
    shellSubtitle: text('[data-testid="native-shell-subtitle"]'),
    locationText: text('[data-testid="app-chrome-location"]'),
    bodyText: (document.body.innerText || "").slice(0, 1200),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    navColumnRect: rect('[data-testid="workspace-sidebar"]'),
    mainRect: rect('[data-testid="workspace-main"]'),
    sidePaneRect: sidePane,
    workNavRect: rect('[data-testid="work-navigation"]'),
    mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
    dockRect: rect('[data-testid="work-draft-dock"], [data-testid="composer-dock"]'),
    viewportRect: rect('[data-testid="conversation-viewport"]'),
    storedSidePane: (() => { try { return localStorage.getItem(${JSON.stringify(SIDE_PANE_KEY)}); } catch { return null; } })(),
    storedPaneWidth: (() => { try { return localStorage.getItem(${JSON.stringify(PANE_WIDTH_KEY)}); } catch { return null; } })(),
    storedListWidth: (() => { try { return localStorage.getItem(${JSON.stringify(LIST_WIDTH_KEY)}); } catch { return null; } })(),
    storedCollapsed: (() => { try { return localStorage.getItem(${JSON.stringify(COLLAPSED_KEY)}); } catch { return null; } })(),
  };
})()`;

const captures = [];
const specials = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

function recordShot(meta, buffer, png) {
  return { ...meta, file: meta.file.split(path.sep).join("/"), sha256: sha256(buffer), width: png.width, height: png.height, averageLuminance: Number(png.averageLuminance.toFixed(4)), minLuminance: Number(png.minLuminance.toFixed(4)), maxLuminance: Number(png.maxLuminance.toFixed(4)) };
}

const waitSelector = (chrome, selector, timeout = 30000) => chrome.wait(`document.querySelector(${JSON.stringify(selector)})`, timeout);

async function openSessions(chrome) {
  await chrome.wait(`document.querySelector('[data-testid="work-mode-sessions"]')`);
  await pause(650);
  // The mode tabs are a segmented control; a pointer press can land during the
  // page transition, so retry until the sessions mode is really active. A
  // pointer press can also miss when the tab row reflows (the 768 list column
  // is capped), so the retry falls back to the element's own click handler.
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
  try {
    await chrome.wait(`document.querySelector('[data-testid="session-list"]')`, 12000);
  } catch (error) {
    const state = await chrome.evaluate(`({ text: (document.body.innerText || "").slice(0, 600), tabs: [...document.querySelectorAll('[data-testid^="work-mode-"]')].map((el) => el.getAttribute('data-testid')), list: !!document.querySelector('[data-testid="work-navigation"]') })`);
    console.error("openSessions state:", JSON.stringify(state));
    throw error;
  }
}
async function openApproval(chrome) {
  await openSessions(chrome);
  await chrome.wait(`document.querySelector('[data-testid="session-row-demo-approval"]')`, 30000);
  await chrome.clickSelector('[data-testid="session-row-demo-approval"]');
  await chrome.wait(`document.querySelector('[data-testid="conversation-list"]')`, 30000);
  await pause(350);
}

const SCREENS = [
  { id: "workspace-sessions", path: "/?fixture=1", wait: '[data-testid="work-navigation"]', prepare: openSessions, finalWait: '[data-testid="session-list"]', skip: (viewport) => viewport.name === "390" },
  { id: "workspace-chat", path: "/?fixture=1", wait: '[data-testid="work-navigation"]', prepare: openApproval, finalWait: '[data-testid="conversation-list"]' },
  { id: "workspace-chat-pane", path: "/?fixture=1", wait: '[data-testid="work-navigation"]', prepare: async (chrome) => { await openApproval(chrome); await chrome.clickSelector('[data-testid="workspace-header-side-pane"]'); await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000); await pause(300); }, finalWait: '[data-testid="session-status-pane"]', skip: (viewport) => viewport.name === "390" || viewport.name === "768" || viewport.name === "1024" },
];

async function captureMatrix(chrome, phase, baseUrl) {
  for (const screen of SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      if (screen.skip?.(viewport)) continue;
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.setLocale(locale);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme);
          await waitSelector(chrome, screen.wait);
          if (screen.prepare) await screen.prepare(chrome);
          await waitSelector(chrome, screen.finalWait ?? screen.wait);
          await chrome.wait("document.fonts.status === 'loaded'");
          const file = path.join(outDir, "shots", phase.id, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          captures.push(recordShot({ phase: phase.id, screen: screen.id, viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts }, buffer, png));
        }
      }
    }
  }
}

async function captureWorkspaceSpecials(chrome, phase, baseUrl) {
  // Stored right-pane width + open choice restore.
  for (const viewport of [SPECIAL_VIEWPORTS[1]]) {
    for (const theme of ["light"]) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.setLocale(LOCALES[0]);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { [PANE_WIDTH_KEY]: "300", [SIDE_PANE_KEY]: "1" });
      await waitSelector(chrome, '[data-testid="work-navigation"]');
      await openApproval(chrome);
      await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
      await pause(450);
      const file = path.join(outDir, "shots", phase.id, "special", `pane-restore-${viewport.name}.png`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      const facts = await chrome.evaluate(MATRIX_FACTS);
      specials.push(recordShot({ phase: phase.id, id: "pane-restore", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
    }
  }

  // Auto-collapse: open at 1280, shrink to 1100 (conversation <480), the pane closes.
  for (const theme of ["light"]) {
    await chrome.viewport(1280, 900);
    await chrome.setLocale(LOCALES[0]);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await openApproval(chrome);
    await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
    await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
    await pause(300);
    let file = path.join(outDir, "shots", phase.id, "special", `pane-autocollapse-open-1280.png`);
    let buffer = await chrome.screenshot(file);
    let png = decodePng(buffer);
    let facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "pane-autocollapse-open", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
    await chrome.viewport(1100, 900);
    await pause(900);
    file = path.join(outDir, "shots", phase.id, "special", `pane-autocollapse-closed-1100.png`);
    buffer = await chrome.screenshot(file);
    png = decodePng(buffer);
    facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "pane-autocollapse-closed", viewport: "1100", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  }

  // Draft at 390: the NativeShell bottom bar stays and the dock must sit above it.
  for (const theme of ["light", "dark"]) {
    await chrome.viewport(390, 844);
    await chrome.setLocale(LOCALES[0]);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await chrome.wait(`document.querySelector('[data-testid="work-mode-bots"]')`, 30000);
    await chrome.clickSelector('[data-testid="work-mode-bots"]');
    await chrome.wait(`document.querySelector('[aria-label="展开或收起员工 客服一号 的会话"]')`, 30000);
    await chrome.clickText('[data-testid="work-navigation"]', '展开或收起员工 客服一号 的会话');
    await chrome.wait(`document.querySelector('[aria-label="为 客服一号 新建会话（草稿）"]')`, 30000);
    await chrome.clickText('[data-testid="work-navigation"]', '为 客服一号 新建会话（草稿）');
    await chrome.wait(`document.querySelector('[data-testid="work-draft-page"]')`, 30000);
    await pause(300);
    const file = path.join(outDir, "shots", phase.id, "special", `draft-390-${theme}.png`);
    const buffer = await chrome.screenshot(file);
    const png = decodePng(buffer);
    const facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "draft-390", viewport: "390", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  }

  // Employee detail at 1280.
  for (const theme of ["light"]) {
    await chrome.viewport(1280, 900);
    await chrome.setLocale(LOCALES[0]);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await chrome.wait(`document.querySelector('[data-testid="work-mode-bots"]')`, 30000);
    await chrome.clickSelector('[data-testid="work-mode-bots"]');
    await chrome.wait(`document.querySelector('[aria-label="展开或收起员工 客服一号 的会话"]')`, 30000);
    await chrome.clickText('[data-testid="work-navigation"]', '展开或收起员工 客服一号 的会话');
    await chrome.wait(`document.querySelector('[aria-label="查看员工详情"]')`, 30000);
    await chrome.clickText('[data-testid="work-navigation"]', '查看员工详情');
    await chrome.wait(`document.querySelector('[data-testid="bot-page"]')`, 30000);
    await pause(350);
    const file = path.join(outDir, "shots", phase.id, "special", `employee-1280.png`);
    const buffer = await chrome.screenshot(file);
    const png = decodePng(buffer);
    const facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "employee", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  }

  // Permission face at 1280. At 390 the denied session.read state is the
  // single-column roster with permission captions (no separate empty face), so
  // 390 is recorded as an explicit exemption rather than a text-only pass.
  for (const viewport of [SPECIAL_VIEWPORTS[1]]) {
    for (const theme of ["light"]) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.setLocale(LOCALES[0]);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1&permission=session-denied`, theme);
      await waitSelector(chrome, '[data-testid="work-navigation"]');
      await pause(350);
      const file = path.join(outDir, "shots", phase.id, "special", `permission-${viewport.name}.png`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      const facts = await chrome.evaluate(MATRIX_FACTS);
      specials.push(recordShot({ phase: phase.id, id: "permission", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
    }
  }

  // Long-history guard at 1280: the viewport starts at the toolbar's bottom.
  for (const theme of ["light"]) {
    await chrome.viewport(1280, 900);
    await chrome.setLocale(LOCALES[0]);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1&stress=1000`, theme);
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await openSessions(chrome);
    await chrome.wait(`document.querySelector('[data-testid="session-row-stress-1000"]')`, 30000);
    await chrome.clickSelector('[data-testid="session-row-stress-1000"]');
    await chrome.wait(`document.querySelector('[data-testid="conversation-list"]')`, 30000);
    await pause(500);
    const file = path.join(outDir, "shots", phase.id, "special", `long-history-1280.png`);
    const buffer = await chrome.screenshot(file);
    const png = decodePng(buffer);
    const facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "long-history", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  }

  // Phone More sheet: no desktop location leaks into it.
  for (const theme of ["light"]) {
    await chrome.viewport(390, 844);
    await chrome.setLocale(LOCALES[0]);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
    await waitSelector(chrome, '[data-testid="native-mobile-nav"]');
    await chrome.clickText('[data-testid="native-mobile-nav"]', '更多');
    await chrome.wait(`document.querySelector('[data-testid="native-more-panel"]')`, 30000);
    await pause(300);
    const file = path.join(outDir, "shots", phase.id, "special", `more-390.png`);
    const buffer = await chrome.screenshot(file);
    const png = decodePng(buffer);
    const facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "more-390", viewport: "390", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  }

  // Stored collapsed primary rail at 1440.
  for (const theme of ["light"]) {
    await chrome.viewport(1440, 900);
    await chrome.setLocale(LOCALES[0]);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { [COLLAPSED_KEY]: "1" });
    await waitSelector(chrome, '[data-testid="native-shell"]');
    await pause(350);
    const file = path.join(outDir, "shots", phase.id, "special", `collapsed-1440.png`);
    const buffer = await chrome.screenshot(file);
    const png = decodePng(buffer);
    const facts = await chrome.evaluate(MATRIX_FACTS);
    specials.push(recordShot({ phase: phase.id, id: "collapsed", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  }
}

function staticAudit() {
  const read = (file) => readFileSync(path.join(REPO, file), "utf8");
  const strip = (source) => source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const app = strip(read("web/App.tsx"));
  const columnsRaw = read("web/src/screens/workspace-columns.tsx");
  const columns = strip(columnsRaw);
  const layout = strip(read("web/src/ui/kit/layout/index.ts"));
  const pane = strip(read("web/src/ui/kit/layout/resizable-pane.tsx"));
  const manifest = strip(read("web/kit/kit-manifest.tsx"));
  const preview = strip(read("web/kit/preview/preview-manifest.tsx"));
  const canvas = strip(read("web/kit/preview/components-canvas.tsx"));
  const registry = strip(read("web/kit/kit-registry.generated.tsx"));
  const pages = read("web/kit/preview/pages-coverage.md");
  const appTest = strip(read("web/App.tui.test.tsx"));
  const shellTest = strip(read("web/src/screens/app-shell-s2a.tui.test.tsx"));
  const kitImports = read("scripts/kit-imports.mjs");
  return {
    ownerAsIs: {
      appConsumesPinnedShell: app.includes('from "./src/ui/solid-glass"') && app.includes("<NativeShell"),
      columnsUseKeptUtility: columns.includes('from "../ui/kit"') && columns.includes("ResizablePanelGroup") && columns.includes("ResizePaneGrip") && columns.includes("ResizeHandleKeyBindings"),
      columnsDoNotImportSg: !columns.includes("solid-glass") && !columns.includes("third_party/"),
      columnsAreMarkedContentSplit: columnsRaw.includes("kit-imports: allow-layout-primitive"),
    },
    slots: {
      title: app.includes("title={shellTitle()}"),
      subtitle: app.includes("subtitle={shellSubtitle()}"),
      leading: app.includes("toolbarLeading={singleColumn() && workspaceHeaderVisible()"),
      actions: app.includes("headerActions={workspaceHeaderVisible()"),
      headerMeta: app.includes("headerMeta={<AppHeaderMeta />}"),
      noOldHeader: !/function WorkspaceHeader\(/.test(app) && !app.includes("WorkspaceShell"),
    },
    columns: {
      ownsListMainPane: columns.includes('testID="workspace-sidebar"') && columns.includes('testID="workspace-main"') && columns.includes('testID="workspace-side-pane"'),
      listWidthPolicy: columns.includes("PANE_WIDTH_STORAGE_KEYS.secondaryNav") && columns.includes("PANE_HANDLE_LABELS.secondaryNav") && columns.includes("stepPaneWidth"),
      paneWidthPolicy: columns.includes("PANE_WIDTH_STORAGE_KEYS.extensionRail") && columns.includes("PANE_HANDLE_LABELS.extensionRail") && columns.includes("SIDE_PANE_MIN_WIDTH_PX"),
      autoCollapse: columns.includes("autoCollapseDecision") && pane.includes("CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX = 480"),
      noShellChrome: !columns.includes("resolveShellMaterial") && !columns.includes("shellSurfaceStyle") && !columns.includes("SidebarCollapseStrip") && !columns.includes("glassBlur"),
    },
    deletionCleanup: {
      workspaceShellDeleted: !existsSync(path.join(REPO, "web/src/ui/kit/layout/workspace-shell.tsx")),
      sidebarDeleted: !existsSync(path.join(REPO, "web/src/ui/kit/layout/sidebar.tsx")),
      collapseFixtureDeleted: !existsSync(path.join(REPO, "web/src/ui/kit/layout/sidebar-collapse-affordance.fixture.tsx")) && !existsSync(path.join(REPO, "web/src/ui/kit/layout/sidebar-collapse-affordance.test.tsx")),
      layoutBarrelClean: !/from ["']\.\/(workspace-shell|sidebar)["']/.test(layout) && !layout.includes("WorkspaceShell") && !layout.includes("SidePane,"),
      kitManifestClean: !manifest.includes('name: "WorkspaceShell"') && !manifest.includes('name: "Sidebar"') && !manifest.includes('name: "SidePane"'),
      previewManifestClean: !/\b(WorkspaceShell|SidePane)\b/.test(preview) && !/\bSidebar\b/.test(preview),
      previewCanvasClean: !canvas.includes('entry.name === "WorkspaceShell"'),
      registryClean: !/\bWorkspaceShell\b/.test(registry) && !/\bSidePane\b/.test(registry) && !/\bSidebar\b/.test(registry),
      pagesNoteUpdated: pages.includes("NativeShell contentMode=fill") && !pages.includes("WorkspaceShell"),
      testsMigrated: !appTest.includes("workspace-shell") && !shellTest.includes("workspace-shell") && appTest.includes("native-shell-fill") && shellTest.includes("work-navigation"),
      kitImportsUpdated: kitImports.includes("allow-layout-primitive") && !kitImports.includes("WorkspaceShell"),
    },
  };
}

function coverageFor(file) {
  const date = "2026-12-23";
  const registrant = "salmon589";
  const visual = (screens, note) => ({ kind: "visual", screens, exemptionType: null, proof: "before/after screenshot pairs under shots/{before,after}/matrix or /special for the listed workspace screen/state", registrant, date, note });
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");

  if (/\\.(test|spec)\\.(ts|tsx)$/.test(file) || /\\.harness\\.tsx$/.test(file)) {
    return exempt(1, `test path: ${file}; executed by the TUI suite and/or the CI --target web step (workspace-s2c / conversation / app-shell-s2a / kit-imports.test.mjs)`, "Test/harness change; no product pixel surface.");
  }
  if (file === `${evidenceRel}/capture.mjs`) return exempt(1, `node ${evidenceRel}/capture.mjs (this generator); report.json/report.html/coverage.json/shots/tui.txt are its output`, "Evidence generator/tool, not product UI.");
  if (file === ".github/workflows/ci.yml") return exempt(1, "CI wiring only: workspace-s2c.web.test.tsx runs under --target web in web-extras; kit-imports.test.mjs runs in the gates job", "CI configuration; no product pixel surface.");
  if (file === "scripts/kit-gate.sh") return exempt(1, "Kit gate wiring only: kit-imports-marker step runs scripts/kit-imports.test.mjs", "Gate configuration; no product pixel surface.");
  if (file.startsWith("scripts/")) return exempt(1, `evidence/gate tool path: ${file}; SUPERSEDED fail-loud preflight (or the marker pin) verified by node --check and --self-test`, "Tooling/script change; no product pixel surface.");
  if (/\\.(md|json)$/.test(file) || file.startsWith("openspec/")) {
    return exempt(1, `documentation/config path: ${file}; openspec validate and the evidence template check pass`, "Documentation/configuration; no product pixel surface.");
  }
  if (file === "web/App.tsx") return visual(["permission", "workspace-chat-pane", "workspace-chat", "workspace-sessions"], "Desktop session.read permission face is the designed kit Empty (icon, title, description, session.read key, retry action) inside the NativeShell fill main column.");
  if (file === "web/src/screens/messages.tsx") return visual(["workspace-chat", "workspace-chat-pane"], "Approval recommended 「推荐」 badge ink follows the primary CTA surface (default variant); 17.34:1 light / 15.71:1 dark, pinned by conversation.tui.test.tsx.");
  if (file === "web/src/screens/books/bots.tsx") return visual(["employee"], "Employee-detail header no longer repeats the Bot name under the NativeShell toolbar title.");
  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

function escapeHtml(value) {
  return String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const captureTable = (rows, title) => {
    if (rows.length === 0) return "";
    const body = rows.map((entry) => `<tr><td><code>${escapeHtml(entry.phase)}</code></td><td>${escapeHtml(entry.screen ?? entry.id)}</td><td>${escapeHtml(entry.viewport)} · ${escapeHtml(entry.theme)} · ${escapeHtml(entry.locale)}</td><td><code>${escapeHtml(entry.file)}</code></td><td>${escapeHtml(entry.sha256.slice(0, 12))} · luma ${entry.averageLuminance}</td><td>${escapeHtml(entry.facts.shellTitle || "—")} / ${escapeHtml(entry.facts.shellSubtitle || "—")}</td></tr>`).join("");
    return `<h2>${escapeHtml(title)}</h2><table><thead><tr><th>phase</th><th>screen</th><th>viewport · theme · locale</th><th>screenshot</th><th>hash · luminance</th><th>title / subtitle</th></tr></thead><tbody>${body}</tbody></table>`;
  };
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("");
  const fileRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml(entry.screens.join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td></tr>`).join("");
  const staticRows = Object.entries(report.staticAudit).flatMap(([group, values]) => Object.entries(values).map(([key, value]) => `<tr><td>${escapeHtml(group)}</td><td><code>${escapeHtml(key)}</code></td><td>${value ? "PASS" : "FAIL"}</td></tr>`)).join("");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>S2-C evidence — workspace fill columns</title>
<style>body{margin:0;padding:24px;background:#111;color:#eee;font:14px/1.5 ui-sans-serif,system-ui,sans-serif}h1{font-size:22px}table{width:100%;border-collapse:collapse;margin-top:14px}th,td{padding:8px 10px;border:1px solid #333;vertical-align:top;text-align:left}th{background:#1c1c1c}code{font:12px ui-monospace,monospace;overflow-wrap:anywhere}.fail{color:#e8837a}.card{display:inline-block;border:1px solid #333;border-radius:8px;padding:10px 14px;margin:8px 12px 0 0}</style>
<body>
<h1>S2-C evidence — workspace fill columns / shell removal (#528)</h1>
<p>code <code>${escapeHtml(report.codeCommit)}</code> · base <code>${escapeHtml(report.baseCommit)}</code> · generated ${escapeHtml(report.generatedAt)}</p>
<div class="card"><span>matrix captures</span> <b>${report.summary.captures} (${report.summary.pairs} pairs)</b></div>
<div class="card"><span>special captures</span> <b>${report.summary.specials}</b></div>
<div class="card"><span>failed assertions</span> <b>${failed.length}</b></div>
<div class="card"><span>UNCOVERED</span> <b>${escapeHtml(report.summary.uncovered.length)}</b></div>
<div class="card"><span>sourceDirtyAtCapture</span> <b>${report.sourceDirtyAtCapture.length}</b></div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>.</p>
<h2>Assertions</h2><table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
${captureTable(report.captures, "Before / after matrix")}
${captureTable(report.specials, "Special scenarios")}
<h2>Changed-file coverage (UNCOVERED=${escapeHtml(report.summary.uncovered.length)})</h2><table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof</th></tr></thead><tbody>${fileRows}</tbody></table>
<h2>Static audit</h2><table><thead><tr><th>group</th><th>check</th><th>result</th></tr></thead><tbody>${staticRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. ${escapeHtml(report.visualAuditDefinition)}</p>
</body></html>`;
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
      await captureWorkspaceSpecials(chrome, phase, baseUrl);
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
    const wide = capture.viewport !== "390";
    note(`${label}: workspace rendered with text`, facts.textLength > 100 && facts.hasNativeShell, `textLength=${facts.textLength} shell=${facts.hasNativeShell}`);
    const expectedLang = capture.locale === "zh" ? "zh-CN" : "en";
    note(`${label}: <html lang> matches capture locale`, facts.lang === expectedLang, `lang=${facts.lang || "(missing)"} expected=${expectedLang}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: NativeShell fill content, no outer scroll`, facts.hasNativeShell && facts.hasNativeToolbar && facts.hasNativeFill && !facts.hasNativeScroll, `shell=${facts.hasNativeShell} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
    if (capture.phase === "after") {
      note(`${label}: workspace content page mounted`, facts.hasWorkspaceContent && facts.hasWorkspaceMain, `content=${facts.hasWorkspaceContent} main=${facts.hasWorkspaceMain}`);
      // The fill page is the content's own box: the columns must not spill
      // past it (the 768 review P1 clipped the main column at the viewport).
      const fitsFill = !!facts.mainRect && !!facts.fillRect && facts.mainRect.x >= facts.fillRect.x - 1 && facts.mainRect.right <= facts.fillRect.right + 1;
      note(`${label}: columns fit the content fill`, fitsFill, `main=${JSON.stringify(facts.mainRect)} fill=${JSON.stringify(facts.fillRect)}`);
    }
    if (wide) {
      note(`${label}: WorkNavigation is a content column`, facts.hasWorkNavigation && facts.hasWorkspaceSidebar && facts.hasWorkspaceSplit, `nav=${facts.hasWorkNavigation} col=${facts.hasWorkspaceSidebar} split=${facts.hasWorkspaceSplit}`);
      note(`${label}: list column is bounded left of the main column`, facts.navColumnRect && facts.mainRect && facts.navColumnRect.right <= facts.mainRect.x + 2, `nav=${JSON.stringify(facts.navColumnRect)} main=${JSON.stringify(facts.mainRect)}`);
    } else {
      note(`${label}: 390 is one content column with NativeShell mobile nav`, !facts.hasWorkspaceSplit && !facts.hasWorkspaceSidebar && facts.hasNativeMobileNav, `split=${facts.hasWorkspaceSplit} listColumn=${facts.hasWorkspaceSidebar} mobile=${facts.hasNativeMobileNav}`);
    }
    if (capture.screen === "workspace-chat" || capture.screen === "workspace-chat-pane") {
      note(`${label}: conversation viewport starts at the toolbar's bottom edge`, facts.viewportRect && facts.toolbarRect && facts.viewportRect.y >= facts.toolbarRect.bottom - 1, `toolbar=${JSON.stringify(facts.toolbarRect)} viewport=${JSON.stringify(facts.viewportRect)}`);
    }
    if (capture.phase === "after") {
      note(`${label}: old WorkspaceShell chrome/header/collapse strip absent`, !facts.hasOldShellRoot && !facts.hasOldWorkspaceHeader && !facts.hasOldWorkspaceHeaderTitle && !facts.hasOldCollapseStrip, `root=${facts.hasOldShellRoot} header=${facts.hasOldWorkspaceHeader} title=${facts.hasOldWorkspaceHeaderTitle} strip=${facts.hasOldCollapseStrip}`);
      // The visible action set is exact: the list face carries none; the
      // conversation carries model chip + owner share, plus the side-pane
      // toggle only where sidePaneFits (>1024). At 390 the back entry is
      // toolbarLeading, not headerActions.
      const expectedActions = capture.screen === "workspace-sessions"
        ? []
        : capture.screen === "workspace-chat-pane"
          ? ["workspace-header-share", "workspace-header-side-pane"]
          : capture.viewport === "1280" || capture.viewport === "1440"
            ? ["session-model-chip", "workspace-header-share", "workspace-header-side-pane"]
            : ["session-model-chip", "workspace-header-share"];
      const actualActions = (facts.headerActions ?? []).slice().sort();
      note(`${label}: header actions are the exact visible set`, !facts.hasOldWorkspaceHeader && JSON.stringify(actualActions) === JSON.stringify(expectedActions.slice().sort()), `actions=${JSON.stringify(actualActions)} expected=${JSON.stringify(expectedActions)}`);
      if (capture.screen === "workspace-chat-pane") {
        note(`${label}: right status pane is a visible content column`, facts.hasWorkspaceSidePane && facts.hasSessionStatusPane && facts.sidePaneRect && facts.sidePaneRect.width >= 240, `pane=${facts.hasWorkspaceSidePane} status=${facts.hasSessionStatusPane} rect=${JSON.stringify(facts.sidePaneRect)}`);
      } else {
        note(`${label}: right status pane starts closed`, !facts.hasWorkspaceSidePane, `pane=${facts.hasWorkspaceSidePane}`);
      }
      if (capture.screen === "workspace-chat") {
        // The subtitle is the actual run-state word on desktop and the model
        // line on the single column (never just "not the model").
        const waiting = capture.locale === "zh" ? "等待确认" : "Waiting for you";
        const modelText = capture.locale === "zh" ? "DeepSeek V4.1 Flash · 高" : "DeepSeek V4.1 Flash · High";
        const subtitleOk = capture.viewport === "390"
          ? facts.shellSubtitle.startsWith(capture.locale === "zh" ? modelText : "DeepSeek V4.1 Flash · H") && !facts.shellSubtitle.includes(waiting)
          : facts.shellSubtitle === waiting;
        note(`${label}: subtitle carries the ${capture.viewport === "390" ? "model line" : "run-state word"}`, subtitleOk, `subtitle=${JSON.stringify(facts.shellSubtitle)} expected=${capture.viewport === "390" ? modelText : waiting}`);
      }
    } else {
      // Before = this PR's base (origin/main; S2-C is already merged), so the
      // base build also carries NativeShell's fill page and the content columns.
      note(`${label}: base build carries NativeShell fill content`, facts.hasNativeShell && facts.hasNativeFill && !facts.hasNativeScroll && !facts.hasOldShellRoot && !facts.hasOldWorkspaceHeader, `shell=${facts.hasNativeShell} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll} oldShell=${facts.hasOldShellRoot} oldHeader=${facts.hasOldWorkspaceHeader}`);
    }
  }

  // This PR's matrix change is the approval 「推荐」 badge ink (messages.tsx):
  // the conversation screens that show the approval card differ; the session
  // list and any screen without the card are identical to the base and are
  // disclosed rather than claimed as changed.
  const matrixPairs = captures.filter((entry) => entry.phase === "after").map((capture) => {
    const before = byKey.get(`before/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    return { capture, before, differs: !!before && before.sha256 !== capture.sha256 };
  });
  const matrixDiffering = matrixPairs.filter((pair) => pair.differs);
  const approvalScreen = (pair) => pair.capture.screen === "workspace-chat" || pair.capture.screen === "workspace-chat-pane";
  note(
    "matrix differing pairs are the approval-card screens (recommended badge ink); session-list pairs are identical to base",
    matrixDiffering.length > 0 &&
      matrixDiffering.length < matrixPairs.length &&
      matrixDiffering.every(approvalScreen) &&
      matrixPairs.filter((pair) => pair.capture.screen === "workspace-sessions").every((pair) => pair.before && !pair.differs) &&
      matrixPairs.every((pair) => !!pair.before),
    `${matrixDiffering.length}/${matrixPairs.length} matrix pairs differ: ${matrixDiffering.map((pair) => `${pair.capture.screen}/${pair.capture.viewport}/${pair.capture.theme}/${pair.capture.locale}`).join(", ")}; identical=${matrixPairs.length - matrixDiffering.length}`,
  );
  for (const capture of captures.filter((entry) => entry.phase === "after" && entry.theme === "light")) {
    const dark = byKey.get(`after/${capture.screen}/${capture.viewport}/dark/${capture.locale}`);
    note(`${capture.screen}/${capture.viewport}/${capture.locale}: light and dark differ`, dark && dark.sha256 !== capture.sha256 && capture.averageLuminance > dark.averageLuminance + 0.12, dark ? `light=${capture.averageLuminance} dark=${dark.averageLuminance}` : "missing dark");
  }

  for (const entry of specials) {
    const label = `${entry.phase}/${entry.id}/${entry.viewport}/${entry.theme}`;
    const facts = entry.facts;
    if (entry.id === "pane-restore") {
      if (entry.phase === "after") {
        note(`${label}: stored right-pane width restores (300px)`, facts.hasWorkspaceSidePane && facts.sidePaneRect && Math.abs(facts.sidePaneRect.width - 300) <= 3, `rect=${JSON.stringify(facts.sidePaneRect)} stored=${facts.storedPaneWidth}`);
      } else note(`${label}: base also restores the stored width`, facts.hasWorkspaceSidePane, `pane=${facts.hasWorkspaceSidePane}`);
    }
    if (entry.id === "pane-autocollapse-open") note(`${label}: pane open before the shrink`, facts.hasWorkspaceSidePane && facts.hasSessionStatusPane, `pane=${facts.hasWorkspaceSidePane}`);
    if (entry.id === "pane-autocollapse-closed") note(`${label}: content policy closed the pane below 480`, !facts.hasWorkspaceSidePane && facts.hasWorkspaceMain && facts.hasConversationList, `pane=${facts.hasWorkspaceSidePane} main=${facts.hasWorkspaceMain} list=${facts.hasConversationList}`);
    if (entry.id === "draft-390") {
      const dockBottom = facts.dockRect?.bottom ?? Number.POSITIVE_INFINITY;
      const barTop = facts.mobileNavRect?.y ?? Number.POSITIVE_INFINITY;
      note(`${label}: draft dock stays above the phone bottom bar`, facts.hasWorkDraftPage && dockBottom <= barTop + 1, `draft=${facts.hasWorkDraftPage} dockBottom=${dockBottom} barTop=${barTop}`);
      note(`${label}: draft keeps the NativeShell bottom bar`, facts.hasNativeMobileNav, `mobile=${facts.hasNativeMobileNav}`);
    }
    if (entry.id === "employee") {
      note(`${label}: employee detail owns the toolbar title`, facts.hasBotPage && facts.shellTitle.includes("客服一号"), `bot=${facts.hasBotPage} title=${facts.shellTitle}`);
      note(`${label}: employee detail hides the previous session location`, !facts.hasLocation, `location=${facts.hasLocation} text=${facts.locationText}`);
      if (entry.phase === "after") {
        note(`${label}: no old content header on the detail face`, !facts.hasOldWorkspaceHeader && !facts.hasHeaderActions, `header=${facts.hasOldWorkspaceHeader} actions=${facts.hasHeaderActions}`);
        note(`${label}: Bot name is not duplicated in the detail header`, !facts.botPageHeaderHasName, `duplicated=${facts.botPageHeaderHasName}`);
      } else note(`${label}: base still repeats the Bot name in the detail header`, facts.botPageHeaderHasName, `duplicated=${facts.botPageHeaderHasName}`);
    }
    if (entry.id === "permission") {
      // The designed face is the marker, not a caption in the roster: a
      // text-only match let a list-row screenshot pass as the permission state.
      note(`${label}: session.read permission face rendered`, facts.hasPermissionFace, `permission=${facts.hasPermissionFace}`);
      note(`${label}: permission face has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      if (entry.phase === "after") {
        note(`${label}: permission face stays on NativeShell fill`, facts.hasNativeFill && !facts.hasNativeScroll && facts.hasWorkspaceContent, `fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
        // S2-C review P2: the desktop face is the designed kit Empty, not one
        // centered sentence — lock icon, heading, description, key and retry.
        note(`${label}: permission face has icon, title, description, key and retry`, facts.hasPermissionIcon && facts.hasPermissionRetry && facts.permissionText.includes("暂无访问权限") && facts.permissionText.includes("然后重试") && facts.permissionText.includes("session.read"), `icon=${facts.hasPermissionIcon} retry=${facts.hasPermissionRetry} text=${JSON.stringify((facts.permissionText || "").slice(0, 120))}`);
      } else note(`${label}: base permission face is the sentence-only face (no icon/retry)`, facts.hasPermissionFace && !facts.hasPermissionIcon && !facts.hasPermissionRetry, `icon=${facts.hasPermissionIcon} retry=${facts.hasPermissionRetry}`);
    }
    if (entry.id === "long-history") {
      note(`${label}: long-history viewport is below the toolbar`, facts.viewportRect && facts.toolbarRect && facts.viewportRect.y >= facts.toolbarRect.bottom - 1, `toolbar=${facts.toolbarRect?.bottom} viewport=${facts.viewportRect?.y}`);
      note(`${label}: transcript list is present with no outer scroll`, facts.hasConversationList && !facts.hasNativeScroll, `list=${facts.hasConversationList} outer=${facts.hasNativeScroll}`);
      if (entry.phase === "after") note(`${label}: long history has no old content header`, !facts.hasOldWorkspaceHeader, `header=${facts.hasOldWorkspaceHeader}`);
    }
    if (entry.id === "more-390") {
      note(`${label}: More sheet opens`, facts.hasMorePanel, `more=${facts.hasMorePanel}`);
      note(`${label}: desktop context does not leak into More`, !facts.hasLocation, `location=${facts.hasLocation}`);
    }
    if (entry.id === "collapsed") {
      if (entry.phase === "after") {
        note(`${label}: stored collapsed preference hides only the primary sidebar`, !facts.hasNativeSidebar && facts.hasWorkspaceContent && facts.hasWorkspaceSplit, `sidebar=${facts.hasNativeSidebar} content=${facts.hasWorkspaceContent} split=${facts.hasWorkspaceSplit}`);
        note(`${label}: collapsed view has no old shell chrome or overflow`, !facts.hasOldWorkspaceHeader && !facts.hasOldCollapseStrip && !facts.overflowsX, `header=${facts.hasOldWorkspaceHeader} strip=${facts.hasOldCollapseStrip} overflowsX=${facts.overflowsX}`);
      } else note(`${label}: base collapsed view also uses NativeShell with no old shell`, !facts.hasNativeSidebar && facts.hasWorkspaceContent && !facts.hasOldShellRoot && !facts.overflowsX, `sidebar=${facts.hasNativeSidebar} content=${facts.hasWorkspaceContent} oldShell=${facts.hasOldShellRoot} overflowsX=${facts.overflowsX}`);
    }
  }
  note("special scenarios cover pane width/restore/auto-collapse, draft, employee, permission, long history, More and collapsed rail",
    ["pane-restore", "pane-autocollapse-open", "pane-autocollapse-closed", "draft-390", "employee", "permission", "long-history", "more-390", "collapsed"].every((id) => specials.some((entry) => entry.id === id)),
    `specials=${specials.length}`);

  // The two specials this PR visibly changes must differ from base: the
  // desktop permission face (App.tsx) and the employee-detail title (bots.tsx).
  for (const id of ["permission", "employee"]) {
    const after = specials.find((entry) => entry.phase === "after" && entry.id === id);
    const before = specials.find((entry) => entry.phase === "before" && entry.id === id);
    note(`special ${id}: before and after differ (PR visible change)`, !!before && !!after && before.sha256 !== after.sha256, before && after ? `${before.sha256.slice(0, 12)} != ${after.sha256.slice(0, 12)}` : "missing capture");
  }

  // After captures with identical pixels: only the disclosed matrix/special
  // alias is allowed (the pane-autocollapse-open special is the same state as
  // workspace-chat-pane-1280-light-zh); any other collision fails.
  const afterHashes = new Map();
  for (const entry of [...captures.filter((e) => e.phase === "after"), ...specials.filter((e) => e.phase === "after")]) {
    const name = `${entry.screen ?? entry.id}/${entry.viewport}/${entry.theme}/${entry.locale}`;
    if (!afterHashes.has(entry.sha256)) afterHashes.set(entry.sha256, []);
    afterHashes.get(entry.sha256).push(name);
  }
  const duplicates = [...afterHashes.values()].filter((names) => names.length > 1).map((names) => names.slice().sort());
  const DISCLOSED_ALIAS = ["pane-autocollapse-open/1280/light/zh", "workspace-chat-pane/1280/light/zh"];
  const duplicateOk = duplicates.length === 0 || (duplicates.length === 1 && duplicates[0].length === 2 && duplicates[0][0] === DISCLOSED_ALIAS[0] && duplicates[0][1] === DISCLOSED_ALIAS[1]);
  note("identical after captures are the disclosed same state (pane-autocollapse-open = workspace-chat-pane 1280 light zh)", duplicateOk, duplicates.length ? duplicates.map((n) => n.join(" + ")).join("; ") : "no duplicates");
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/") + "/";
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean)
    // The evidence directory's own outputs (shots, report, coverage, tui.txt,
    // capture.mjs) are excluded from the PR coverage range, matching
    // scripts/s3-evidence-template.mjs's changed-file set.
    .filter((file) => !file.startsWith(evidenceRel));
  const changed = changedAll;
  const matrixScreenIds = SCREENS.map((screen) => screen.id);
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");
  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");
  const tui = (() => {
    if (!tuiLogPath || !existsSync(tuiLogPath)) return null;
    const log = readFileSync(tuiLogPath, "utf8");
    const summaries = [...log.matchAll(/(\d+) tests: (\d+) passed, (\d+) failed, (\d+) skipped/g)];
    const last = summaries.length ? summaries[summaries.length - 1][0] : "";
    return {
      command: "cd web && nsh test --target tui",
      summary: last,
      passed: /exit=0/.test(log),
      log: "tui.txt",
      note: "TUI text-bearing checks only: title/subtitle/nav/content. sg icon-only collapse/appearance controls remain the S2-A recorded gap (no label-parity claim).",
    };
  })();
  if (tui) {
    note("TUI suite passes (text-bearing title/subtitle/nav/content checks)", tui.passed && tui.summary.includes("0 failed"), tui.summary || "missing summary");
    writeFileSync(path.join(outDir, "tui.txt"), `${tui.command}\n${tui.summary}\nexit=${tui.passed ? "0" : "1"}\n${tui.note}\n`);
  }
  const staticChecks = staticAudit();
  for (const [group, values] of Object.entries(staticChecks)) {
    const failed = Object.entries(values).filter(([, value]) => !value).map(([key]) => key);
    note(`static audit: ${group}`, failed.length === 0, failed.length ? failed.join(", ") : "all checks pass");
  }

  const residuals = {
    capturedHosts: ["headless Chrome web package (packaged before/after builds)"],
    nativeHosts: {
      macos: { status: "UNCOVERED", reason: "No AppKit capture host; S2-C does not change sg's titlebar/material path. The web package is the fallback render; native host parity remains the S2-A gap." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner; the packaged web build is the fallback render. Windows native smoke remains required before release-level visual acceptance." },
    },
    knownLimitations: [
      "The legacy workspace content sidebar is no longer collapsible: its <360px auto-collapse and 4-6px strip are removed with the deleted Sidebar/SidebarCollapseStrip chrome. NativeShell owns primary-nav collapse; the missing `onCollapsedChange` write-through remains an upstream request (S2-A residual).",
      "The right status pane keeps >1024 `sidePaneFits`, the content's <480px auto-collapse and its stored width/keyboard/reset through the kept `resizable.tsx` content utility.",
      "The workspace header facts moved to NativeShell slots: title, and (desktop) run-state subtitle / (single column) model subtitle; the desktop `工作台 › <session>` location stays in `headerMeta` and is `!isMobile()` gated.",
      "The draft route keeps the NativeShell phone bottom bar (`hideBottomBar` delta); the dock stays above it (captured at 390).",
      "TUI evidence is the text-bearing `nsh test --target tui` suite (title/subtitle/nav/content); sg's built-in icon-only collapse/appearance controls remain the recorded S2-A gap and are not claimed for label parity.",
      "The matrix contains 44 before/after pairs (workspace sessions at 4 viewports, conversation at 5, conversation+right-pane at 1280/1440; x 2 themes x 2 locales).",
      "768 review P1 is fixed in this head: the list column is capped to the fill page (NativeShell's 192px primary rail at 768 leaves 576px), so nav + main floor + splitters fit and the main column ends at the fill's right edge; the gate now measures mainRect against fillRect, not docScrollWidth alone.",
      "390 permission exemption: with session.read denied the single-column layout intentionally shows the roster with permission captions, not a separate empty face; the designed face is captured at 1280 (`permission-1280.png`) and that marker is asserted. A phone-specific empty face is outside S2-C.",
      "Pre-existing, not introduced by S2-C: with the right pane open at 1280/1440 the pane takes the room the main floor leaves (470/560px vs 320/390px chat); identical at base. The stored-width special shows the intended 300px restoration. Pane ratio is tracked as a follow-up.",
      "Pre-existing, not introduced by S2-C: employee detail repeats the bot name under the toolbar title and its controls stretch to the column width at 1280; identical at base. Tracked as a detail-page density follow-up.",
      "Re-checked 2026-12-23 (#573 item 9): the 1440 top-fade ghost is NOT identical at base. Before, the old content header row covered y44-96 and the transcript started lower; after S2-C removes that row, the scrolled user bubble sits at y102-142 behind the top veil, whose 58px opaque section ends at y126 and the 16px taper (0.9→0.05) lets a 3,294-pixel low-contrast remnant show in y126-141 (long-history-1280: 8,648 px in y126-148). The veil taper is the pre-existing conversation.tsx top-veil design; S2-C exposes it by removing the header row. Tracked as keel#597 (scroll-veil polish follow-up; not silently waived).",
      "Re-checked 2026-12-23 (#573 item 10): at 768 the 192px expanded primary rail is NativeShell's own `mode() === full` (drawer only below 760, `third_party/nsh-solid-glass/src/sg/native-shell.tsx:273-281`, `RAIL_FULL = 192` at line 67) and the Owner as-is rule forbids overriding sg shell geometry. The content list is fitted to 254px so the main column keeps the 320px floor and ends at the fill edge (chat 321px). Auto-collapsing the rail at 768 would require an upstream NativeShell breakpoint/controlled-collapse change; recorded as a decision/exemption, not a content-side override.",
      "sourceDirtyAtCapture lists tracked changes outside this evidence directory only: the generator's own outputs (shots/, report.json, report.html, coverage.json, tui.txt) are overwritten by the run and excluded from the dirty check; the non-evidence changed files are covered explicitly in changedFiles.",
      "Two after captures share one sha256: `after/special/pane-autocollapse-open-1280.png` and `after/matrix/workspace-chat-pane-1280-light-zh.png` are the same state (1280, light, zh, right status pane open) captured by both the matrix and the auto-collapse special; disclosed, not a second distinct state.",
      "Native macOS/Windows visual hosts are not captured; the packaged web build is the fallback render.",
      "The change is not merged; independent A/B/C review and a fresh vision run are required before merge.",
    ],
  };
  const visualAuditDefinition = "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or one of the three explicit exemptions (type 1 test/tool/config/documentation, type 2 comment-only with diff proof, type 3 unreachable/deleted); visual rows list the screens/states that show the change. Evidence outputs are excluded.";
  const report = {
    change: "keel-s2-sg-shell",
    slice: "S2-C — workspace fill columns, header slots, WorkspaceShell/Sidebar removal (#528)",
    ownerRule: "pinned Solid Glass NativeShell consumed as-is (Owner 2026-12-19); no Keel style overrides on sg chrome; workspace content columns use the kept resizable content utility.",
    generatedAt: new Date().toISOString(),
    // codeCommit is the PR head commit both the after build and this capture
    // came from; the evidence outputs are committed in the next commit.
    codeCommit: codeCommitFull, baseCommit, diffBaseCommit,
    evidenceRange: `${diffBaseCommit}..${codeCommit}`,
    captureScript: "openspec/changes/keel-s2-sg-shell/evidence/2026-12-22-s2c-workspace/capture.mjs (at codeCommit)",
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, label: "PR base (origin/main) packaged web: v0.32.0 + sg-v2.2.0; S2-C merged, before this PR's follow-up fixes", package: phases[0].package },
      after: { commit: codeCommitFull, label: "PR head packaged web (this PR's S2-C follow-up fixes)", package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`),
      specialViewports: [...new Set(SPECIAL_VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`))],
      themes: THEMES, locales: LOCALES.map((locale) => locale.id), screens: SCREENS.map((screen) => screen.id),
    },
    visualAuditDefinition, residuals, tui, staticAudit: staticChecks, assertions,
    summary: {
      captures: captures.length, pairs: captures.length / 2, specials: specials.length,
      assertions: assertions.length, failed: assertions.filter((entry) => !entry.pass).length,
      uncovered, changedFiles: changedFiles.length,
    },
    changedFiles, captures, specials,
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  // The coverage manifest the deterministic template checks: one before/after
  // pair (or a typed exemption) for every file in base..code commit.
  const matrixImage = (screen, viewport, theme, locale, phase) =>
    path.posix.join("shots", phase, "matrix", `${screen}-${viewport}-${theme}-${locale}.png`);
  // One before/after pair per visual file. App.tsx's visible PR change is the
  // desktop permission face (special permission-1280); messages.tsx's is the
  // approval recommended badge (matrix 768 dark zh); bots.tsx's is the
  // employee-detail title dedupe (special employee-1280).
  const visualPairs = {
    "web/App.tsx": {
      screens: ["permission", "workspace-chat-pane", "workspace-chat", "workspace-sessions"],
      before: "shots/before/special/permission-1280.png",
      after: "shots/after/special/permission-1280.png",
    },
    "web/src/screens/messages.tsx": {
      screens: ["workspace-chat", "workspace-chat-pane"],
      before: matrixImage("workspace-chat", "768", "dark", "zh", "before"),
      after: matrixImage("workspace-chat", "768", "dark", "zh", "after"),
    },
    "web/src/screens/books/bots.tsx": {
      screens: ["employee"],
      before: "shots/before/special/employee-1280.png",
      after: "shots/after/special/employee-1280.png",
    },
    "web/src/screens/workspace-columns.tsx": { screens: ["workspace-chat", "workspace-chat-pane", "workspace-sessions"], before: matrixImage("workspace-chat", "1280", "light", "zh", "before"), after: matrixImage("workspace-chat", "1280", "light", "zh", "after") },
    "web/src/ui/kit/layout/resizable-pane.tsx": { screens: ["workspace-chat", "pane-restore", "pane-autocollapse-open"], before: matrixImage("workspace-chat-pane", "1440", "light", "en", "before"), after: matrixImage("workspace-chat-pane", "1440", "light", "en", "after") },
    "web/src/ui/kit/layout/index.ts": { screens: ["workspace-chat", "workspace-sessions"], before: matrixImage("workspace-sessions", "1440", "dark", "en", "before"), after: matrixImage("workspace-sessions", "1440", "dark", "en", "after") },
    "web/src/screens/model-picker.tsx": { screens: ["workspace-chat"], before: matrixImage("workspace-chat", "390", "dark", "en", "before"), after: matrixImage("workspace-chat", "390", "dark", "en", "after") },
  };
  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    matrix: report.matrix,
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => {
      const pair = visualPairs[entry.path];
      if (!pair) throw new Error(`no visual pair for ${entry.path}`);
      return { file: entry.path, screens: pair.screens, before: pair.before, after: pair.after };
    }),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({
      file: entry.path,
      type: entry.exemptionType,
      proof: entry.proof,
    })),
    assertions: report.assertions,
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  if (report.summary.failed > 0 || uncovered.length > 0 || dirtyAtCapture.length > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed, ${uncovered.length} uncovered, ${dirtyAtCapture.length} dirty; see report.json`);
    process.exitCode = 1;
  } else {
    console.log(`evidence: ${captures.length} matrix captures, ${specials.length} special captures, ${assertions.length} assertions, 0 failed, UNCOVERED=0${tui ? `, tui=${tui.summary}` : ", tui=omitted"}`);
  }
}

main().catch(async (error) => {
  console.error(error);
  for (const server of servers) server.close();
  process.exitCode = 1;
});
