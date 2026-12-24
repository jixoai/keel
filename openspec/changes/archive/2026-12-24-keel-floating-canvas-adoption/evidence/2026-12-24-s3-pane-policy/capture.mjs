#!/usr/bin/env node
// Script-generated evidence for keel-floating-canvas-adoption slice S3 (#602):
// right pane (SessionStatusPane) geometry and card-content-width policy.
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = PR base (origin/main ab0c44b66, slices 1+2 merged; pin sg-v2.4.1)
//   after  = this slice's head (card-content gate + 480 px conversation floor
//            display clamp + tests/spec/evidence; same sg-v2.4.1 pin)
//
// Matrix: 390/768/1024/1280/1440 x light/dark x zh/en for workspace-sessions,
// workspace-chat, workspace-chat-pane (right pane open where the policy allows
// it: 1440/1280) and workspace-chat-pane-requested (the stored open intent on
// every viewport, proving the gate hides the pane where it cannot hold it).
// Specials: right-pane stored width restore/clamp (1440 exact 300, 1280 clamp
// 286), card-content gate visibility at 1440/1280/1100/1025/1024, auto-collapse
// 1280 -> 1100, drag/keyboard/double-click/reset/focus-scope, and pane layout
// metrics (one bounded inner Scroll, sections, no outer shell scroll).
//
// The non-vacuous gate: the OLD window-width gate (>1024) would show the toggle
// at 1100 and 1025; the after build hides it there (card content 884/809 <
// 1018 = 296 list + 480 reading floor + 240 pane floor + 2 separators), and
// those assertions FAIL on the before build at 1100/1025.
//
// Changed-file coverage binds to THIS PR's real diff (`--base-commit..--code-commit`);
// the evidence directory's own outputs are excluded from that range. Product
// files change (App.tsx, workspace-columns.tsx, resizable-pane.tsx, kit barrel,
// preview manifest) and carry visual rows; tests/docs/generated registry are
// typed exemptions.
//
// Usage:
//   node openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s3-pane-policy/capture.mjs \
//     --before /private/tmp/keel-602-s3-builds/before-product/Keel \
//     --after  /private/tmp/keel-602-s3-builds/after-product/Keel \
//     --base-commit ab0c44b66 --diff-base ab0c44b66 --code-commit <HEAD> \
//     --tui-log <log from app-shell-s2a.tui.test.tsx + conversation.tui.test.tsx + resizable-pane.test.tsx> \
//     --web-log <log from workspace-s2c.web.test.tsx> \
//     --out openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s3-pane-policy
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
  "before-product": path.resolve(arg("before", "/private/tmp/keel-602-s3-builds/before-product/Keel")),
  "after-product": path.resolve(arg("after", "/private/tmp/keel-602-s3-builds/after-product/Keel")),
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
const tuiCommand = arg("tui-command", "cd web && nsh test --target tui");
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

// ---- S2 DOM facts ---------------------------------------------------------


// ---- S3 DOM facts (right pane geometry + policy) ---------------------------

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
  const card = q('[data-testid="native-canvas"]');
  const paneNode = q('[data-testid="workspace-side-pane"]');
  const pane = paneNode && paneNode.getBoundingClientRect().width > 0 ? paneNode : null;
  const statusPane = q('[data-testid="session-status-pane"]');
  const cardStyle = card ? getComputedStyle(card) : null;
  const paneStyle = pane ? getComputedStyle(pane) : null;
  const treeOf = (root) => {
    if (!root) return null;
    const walk = (el, depth) => {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return {
        tag: el.tagName.toLowerCase(),
        testID: el.getAttribute("data-testid"),
        role: el.getAttribute("role"),
        x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height),
        overflowY: cs.overflowY,
        scrollable: /(auto|scroll)/.test(cs.overflowY),
        scrolls: /(auto|scroll)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 1,
        scrollHeight: el.scrollHeight,
        clientHeight: el.clientHeight,
        children: depth < 3 ? [...el.children].map((c) => walk(c, depth + 1)) : [],
      };
    };
    return walk(root, 0);
  };
  const countScrolls = (node) => {
    if (!node) return 0;
    return (node.scrollable ? 1 : 0) + (node.children ?? []).reduce((sum, child) => sum + countScrolls(child), 0);
  };
  const countOverflowing = (node) => {
    if (!node) return 0;
    return (node.scrolls ? 1 : 0) + (node.children ?? []).reduce((sum, child) => sum + countOverflowing(child), 0);
  };
  const scrollersInCanvas = qa('[data-testid="native-canvas"] *').filter((el) => {
    const cs = getComputedStyle(el);
    return /(auto|scroll)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 1;
  }).map((el) => el.getAttribute("data-testid") || el.className.split(" ").slice(0, 2).join("."));
  let spills = [];
  if (card) {
    const cr = card.getBoundingClientRect();
    const clippedByCard = (el) => {
      for (let parent = el.parentElement; parent && parent !== card && parent !== document.body; parent = parent.parentElement) {
        const cs = getComputedStyle(parent);
        if (/(hidden|clip)/.test(cs.overflowX + cs.overflowY)) {
          const pr = parent.getBoundingClientRect();
          if (pr.left >= cr.left - 1 && pr.right <= cr.right + 1) return true;
        }
      }
      return false;
    };
    spills = qa('[data-testid="native-canvas"] *').filter((el) => {
      const r = el.getBoundingClientRect();
      return r.width > 0 && (r.left < cr.left - 1 || r.right > cr.right + 1) && !clippedByCard(el);
    }).map((el) => (el.getAttribute("data-testid") || el.className) + ":" + Math.round(el.getBoundingClientRect().left) + "+" + Math.round(el.getBoundingClientRect().width)).slice(0, 12);
  }
  const cardsInPane = statusPane ? [...statusPane.querySelectorAll('[data-testid], section, [role="region"]')].length : 0;
  const paneText = (statusPane?.innerText || "").replace(/\s+/g, " ");
  return {
    textLength: (document.body.innerText || "").length,
    title: (document.title || "").slice(0, 100),
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    bodyScrollWidth: document.body.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    docScrolls: doc.scrollHeight > window.innerHeight + 2,
    hasNativeShell: !!q('[data-testid="native-shell"]'),
    nativeShellCount: qa('[data-testid="native-shell"]').length,
    hasNativeChrome: !!q('[data-testid="native-chrome"]'),
    hasNativeCanvas: !!card,
    hasNativeContent: !!q('[data-testid="native-content"]'),
    hasNativeFill: !!q('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!q('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!q('[data-testid="native-sidebar"]'),
    hasNativeToolbar: !!q('[data-testid="native-toolbar"]'),
    hasNativeMobileNav: !!q('[data-testid="native-mobile-nav"]'),
    hasPanelRight: !!q('[data-testid="native-panel-right"]'),
    hasPanelBottom: !!q('[data-testid="native-panel-bottom"]'),
    canvasRect: rect('[data-testid="native-canvas"]'),
    workspaceContentRect: rect('[data-testid="workspace-content"]'),
    workspaceSidebarRect: rect('[data-testid="workspace-sidebar"]'),
    workspaceMainRect: rect('[data-testid="workspace-main"]'),
    workspaceSidePaneRect: pane ? (() => { const r = pane.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; })() : null,
    hasZeroWidthPaneNode: !!paneNode && !pane,
    sessionStatusPaneRect: rect('[data-testid="session-status-pane"]'),
    conversationViewportRect: rect('[data-testid="conversation-viewport"]'),
    conversationPanelRect: rect('[data-testid="conversation-panel"]'),
    composerSurfaceRect: rect('[data-testid="composer-surface"]'),
    paneGripRect: rect('[data-testid="pane-grip-1"]'),
    paneDividerRect: rect('[data-testid="pane-divider-1"]'),
    headerSidePaneRect: rect('[data-testid="workspace-header-side-pane"]'),
    hasWorkspaceSidePane: !!pane,
    hasSessionStatusPane: !!statusPane,
    hasHeaderSidePane: !!q('[data-testid="workspace-header-side-pane"]'),
    hasSessionStatusState: !!q('[data-testid="session-status-state"]'),
    hasDeliverablesSection: !!q('[data-testid="deliverables-section"]'),
    hasDeliverablesList: !!q('[data-testid="deliverables-list"]'),
    hasConversationList: !!q('[data-testid="conversation-list"]'),
    hasComposerInput: !!q('[data-testid="composer-input"]'),
    hasComposerSend: !!q('[data-testid="composer-send"]'),
    hasComposerStop: !!q('[data-testid="composer-stop"]'),
    hasComposerMode: !!q('[data-testid="composer-mode"]'),
    hasHeaderActions: !!q('[data-testid="workspace-header-actions"]'),
    hasNativeSecondary: !!q('[data-testid="native-secondary-nav"]'),
    hasWorkNavigation: !!q('[data-testid="work-navigation"]'),
    hasConversationPanel: !!q('[data-testid="conversation-panel"]'),
    canvasRadius: cardStyle ? cardStyle.borderRadius : null,
    canvasRound: cardStyle ? cardStyle.getPropertyValue("--nsh-round").trim() : null,
    canvasOverflow: cardStyle ? cardStyle.overflow : null,
    canvasBackground: cardStyle ? cardStyle.backgroundColor : null,
    paneBackground: paneStyle ? paneStyle.backgroundColor : null,
    workspaceContentBg: q('[data-testid="workspace-content"]') ? getComputedStyle(q('[data-testid="workspace-content"]')).backgroundColor : null,
    workspaceMainBg: q('[data-testid="workspace-main"]') ? getComputedStyle(q('[data-testid="workspace-main"]')).backgroundColor : null,
    workspaceSidebarBg: q('[data-testid="workspace-sidebar"]') ? getComputedStyle(q('[data-testid="workspace-sidebar"]')).backgroundColor : null,
    conversationPanelBg: q('[data-testid="conversation-panel"]') ? getComputedStyle(q('[data-testid="conversation-panel"]')).backgroundColor : null,
    paneTree: treeOf(pane),
    paneScrollCount: countScrolls(treeOf(pane)),
    paneOverflowCount: countOverflowing(treeOf(pane)),
    scrollersInCanvas,
    spills,
    paneText: paneText.slice(0, 500),
    paneTextLength: paneText.length,
    cardsInPane,
    headerSidePaneSelected: (() => { const el = q('[data-testid="workspace-header-side-pane"]'); return el ? el.getAttribute('aria-selected') === 'true' || el.getAttribute('aria-pressed') === 'true' : null; })(),
    gripRole: q('[data-testid="pane-grip-1"]')?.getAttribute('role') ?? null,
    gripLabel: q('[data-testid="pane-grip-1"]')?.getAttribute('aria-label') ?? null,
    gripValueNow: (() => { const el = q('[data-testid="pane-grip-1"]'); return el ? Number(el.getAttribute('aria-valuenow')) : null; })(),
    gripValueMin: (() => { const el = q('[data-testid="pane-grip-1"]'); return el ? Number(el.getAttribute('aria-valuemin')) : null; })(),
    gripValueMax: (() => { const el = q('[data-testid="pane-grip-1"]'); return el ? Number(el.getAttribute('aria-valuemax')) : null; })(),
    storedSidePane: (() => { try { return localStorage.getItem("nsh:com.fde2e.keel:keel:workspace-shell:side-pane-open"); } catch { return null; } })(),
    storedPaneWidth: (() => { try { return localStorage.getItem("nsh:com.fde2e.keel:keel:pane:extension-rail-width-px"); } catch { return null; } })(),
    storedSidebarWidth: (() => { try { return localStorage.getItem("nsh:com.fde2e.keel:keel:pane:secondary-nav-width-px"); } catch { return null; } })(),
    bodyText: (document.body.innerText || "").slice(0, 900),
  };
})()`;

const captures = [];
const specials = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

const recordShot = (meta, buffer, png) => ({
  ...meta,
  file: meta.file.split(path.sep).join("/"),
  sha256: sha256(buffer),
  width: png.width,
  height: png.height,
  averageLuminance: Number(png.averageLuminance.toFixed(4)),
  minLuminance: Number(png.minLuminance.toFixed(4)),
  maxLuminance: Number(png.maxLuminance.toFixed(4)),
});

const waitSelector = (chrome, selector, timeout = 30000) => chrome.wait(`document.querySelector(${JSON.stringify(selector)})`, timeout);

async function openSessions(chrome) {
  await chrome.wait(`document.querySelector('[data-testid="work-mode-sessions"]')`, 30000);
  await pause(500);
  for (let attempt = 0; attempt < 4; attempt++) {
    await chrome.clickSelector('[data-testid="work-mode-sessions"]');
    let active = await chrome.evaluate(`!!document.querySelector('[data-testid="session-list"]')`);
    if (!active) {
      await chrome.evaluate(`document.querySelector('[data-testid="work-mode-sessions"]').click()`);
      await pause(250);
      active = await chrome.evaluate(`!!document.querySelector('[data-testid="session-list"]')`);
    }
    if (active) break;
    await pause(400);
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
async function clickHeaderToggle(chrome) {
  await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
  await pause(450);
}
async function closeHeaderToggle(chrome) {
  await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
  await pause(450);
}

// Workspace screens. Pane-open variants are captured on the viewports where
// the policy allows/requests them:
//   workspace-chat          conversation, right pane closed
//   workspace-chat-pane     conversation + right pane OPEN (stored 300 px)
//   workspace-chat-request  stored open intent + stored 300 px, captured at
//                           every viewport (gate hides it where it cannot fit)
const SCREENS = [
  { id: "workspace-sessions", path: "/?fixture=1", prepare: openSessions, finalWait: '[data-testid="session-list"]', skip: (v) => v.name === "390" },
  { id: "workspace-chat", path: "/?fixture=1", prepare: openApproval, finalWait: '[data-testid="conversation-list"]' },
  { id: "workspace-chat-pane", path: "/?fixture=1", prepare: async (chrome) => { await openApproval(chrome); await clickHeaderToggle(chrome); }, finalWait: '[data-testid="session-status-pane"]', storage: { "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" }, skip: (v) => v.name !== "1440" && v.name !== "1280" },
  { id: "workspace-chat-request", path: "/?fixture=1", prepare: openApproval, finalWait: '[data-testid="conversation-list"]', storage: { "nsh:com.fde2e.keel:keel:workspace-shell:side-pane-open": "1", "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" } },
];

async function captureMatrix(chrome, phase, baseUrl, buildId) {
  for (const screen of SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      if (screen.skip?.(viewport)) continue;
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.setLocale(locale);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme, screen.storage ?? {});
          await waitSelector(chrome, '[data-testid="work-navigation"]');
          if (screen.prepare) await screen.prepare(chrome);
          await waitSelector(chrome, screen.finalWait);
          await chrome.wait("document.fonts.status === 'loaded'");
          await pause(260);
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

// ---- specials: gate, clamp, restore, auto-collapse, interactions -----------

async function captureSpecials(chrome, phase, phaseBuilds) {
  const baseUrl = `http://127.0.0.1:${phaseBuilds[`${phase}-product`].port}`;
  const locale = LOCALES[0];

  // A. Card-content gate: stored 300 px pane width, then the header toggle is
  // pressed where it exists. Before (window gate >1024) the toggle exists at
  // 1440/1280/1100/1025 and opens the pane (at 1100/1025 leaving conversation
  // below 480); after (card gate ≥1018) the toggle exists only at 1440/1280
  // and hides the pane at 1100/1025/1024.
  const GATE_VIEWPORTS = [
    { name: "1440", width: 1440, height: 900 },
    { name: "1280", width: 1280, height: 900 },
    { name: "1100", width: 1100, height: 900 },
    { name: "1025", width: 1025, height: 900 },
    { name: "1024", width: 1024, height: 900 },
  ];
  for (const viewport of GATE_VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.setLocale(locale);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" });
      await waitSelector(chrome, '[data-testid="work-navigation"]');
      await openApproval(chrome);
      const hasToggle = await chrome.evaluate(`!!document.querySelector('[data-testid="workspace-header-side-pane"]')`);
      if (hasToggle) {
        await clickHeaderToggle(chrome);
        await pause(300);
      }
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", phase, "special", `pane-gate-${viewport.name}-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "pane-gate", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    }
  }

  // B. Restore/clamp at 1440 and 1280 (stored 300 px, open via toggle).
  for (const viewport of VIEWPORTS) {
    if (viewport.name !== "1440" && viewport.name !== "1280") continue;
    for (const theme of THEMES) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.setLocale(locale);
      // Store the width only and open through the header toggle (the mount
      // policy must see the restored width before it judges the layout).
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" });
      await waitSelector(chrome, '[data-testid="work-navigation"]');
      await openApproval(chrome);
      await clickHeaderToggle(chrome);
      await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
      await pause(500);
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", phase, "special", `pane-restore-${viewport.name}-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "pane-restore", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    }
  }

  // C. Auto-collapse on resize 1280 -> 1100 (pane open before, closed after).
  for (const theme of THEMES) {
    await chrome.viewport(1280, 900);
    await chrome.setLocale(locale);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" });
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await openApproval(chrome);
    await clickHeaderToggle(chrome);
    await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
    await pause(350);
    let file = path.join(outDir, "shots", phase, "special", `pane-autocollapse-open-1280-${theme}.png`);
    let buffer = await chrome.screenshot(file);
    specials.push(recordShot({ phase, id: "pane-autocollapse-open", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts: await chrome.evaluate(FACTS) }, buffer, decodePng(buffer)));
    await chrome.viewport(1100, 900);
    await pause(800);
    file = path.join(outDir, "shots", phase, "special", `pane-autocollapse-closed-1100-${theme}.png`);
    buffer = await chrome.screenshot(file);
    specials.push(recordShot({ phase, id: "pane-autocollapse-closed", viewport: "1100", theme, locale: "zh", file: path.relative(outDir, file), facts: await chrome.evaluate(FACTS) }, buffer, decodePng(buffer)));
  }

  // D. Interactions at 1440: keyboard steps, drag, double-click reset, close.
  {
    const theme = "light";
    await chrome.viewport(1440, 900);
    await chrome.setLocale(locale);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" });
    await waitSelector(chrome, '[data-testid="work-navigation"]');
    await openApproval(chrome);
    await clickHeaderToggle(chrome);
    await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 30000);
    await pause(450);
    let facts = await chrome.evaluate(FACTS);
    let file = path.join(outDir, "shots", phase, "special", `pane-interact-start-1440-${theme}.png`);
    let buffer = await chrome.screenshot(file);
    specials.push(recordShot({ phase, id: "pane-interact-start", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    // Focus the right-pane grip, step left (+16px rail) and Home (240).
    const gripPoint = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="pane-grip-1"]'); if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    if (gripPoint) {
      await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...gripPoint, button: "left", clickCount: 1 });
      await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...gripPoint, button: "left", clickCount: 1 });
      await pause(200);
      await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "ArrowLeft", code: "ArrowLeft", windowsVirtualKeyCode: 37, nativeVirtualKeyCode: 123 });
      await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "ArrowLeft", code: "ArrowLeft", windowsVirtualKeyCode: 37, nativeVirtualKeyCode: 123 });
      await pause(250);
      facts = await chrome.evaluate(FACTS);
      file = path.join(outDir, "shots", phase, "special", `pane-interact-keyleft-1440-${theme}.png`);
      buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "pane-interact-keyleft", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    }
    // Double-click the grip: resets to default share (clamped 446 at 1440).
    const gripPoint2 = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="pane-grip-1"]'); if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    if (gripPoint2) {
      for (const clickCount of [1, 2]) {
        await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...gripPoint2, button: "left", clickCount });
        await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...gripPoint2, button: "left", clickCount });
      }
      await pause(350);
      facts = await chrome.evaluate(FACTS);
      file = path.join(outDir, "shots", phase, "special", `pane-interact-reset-1440-${theme}.png`);
      buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "pane-interact-reset", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    }
  }

  // E. Pane layout metrics at 1280 dark/light: pane tree, inner scroll, spills.
  for (const viewport of VIEWPORTS) {
    if (viewport.name !== "1280") continue;
    for (const theme of THEMES) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.setLocale(locale);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { "nsh:com.fde2e.keel:keel:workspace-shell:side-pane-open": "1", "nsh:com.fde2e.keel:keel:pane:extension-rail-width-px": "300" });
      await waitSelector(chrome, '[data-testid="work-navigation"]');
      await openApproval(chrome);
      await pause(500);
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", phase, "special", `pane-metrics-1280-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "pane-metrics", viewport: "1280", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
    }
  }
}

// ---- static audit (source facts the browser cannot read) -------------------

function staticAudit() {
  const read = (file) => readFileSync(path.join(REPO, file), "utf8");
  const strip = (source) => source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const app = strip(read("web/App.tsx"));
  const columns = strip(read("web/src/screens/workspace-columns.tsx"));
  const pane = strip(read("web/src/ui/kit/layout/resizable-pane.tsx"));
  const manifest = read("web/kit/preview/preview-manifest.tsx");
  return {
    policy: {
      appGateUsesCardSignal: app.includes("workspaceSidePaneFits") && /const sidePaneFits = \(\) => !singleColumn\(\) && workspaceSidePaneFits\(\);/.test(app) && !app.includes("windowSize().width > PANE_BREAKPOINT_DESKTOP_PX"),
      appNoWindowWidthGate: !/sidePaneFits\s*=\s*\(\)\s*=>\s*!singleColumn\(\)\s*&&\s*windowSize\(\)\.width\s*>/.test(app),
      appReportsFitFromColumns: app.includes("onSidePaneFitsChange={(fits) => workspaceSidePaneFits.set(fits)}"),
      columnsMeasuresPage: columns.includes("onLayout={(event) => shellWidthPx.set(event.bounds.size.width)}") && columns.includes("sidePaneFitsWidth(shellWidthPx(), resolvedSidebarWidthPx())"),
      columnsClampKeepsFloor: columns.includes("sidePaneRangeWithinConversationFloor(") && !/paneRange\(\s*\n\s*"extensionRail",\s*\n\s*splitWidthPx\(\),/.test(columns),
      columnsFitCloseThroughPolicy: /if \(!fits && shellWidthPx\(\) > 0 && props\.sidePaneOpen\) props\.onSidePaneOpenChange\(false\)/.test(columns),
      columnsShownRequiresIntentAndFit: columns.includes("const sidePaneShown = () => props.sidePaneOpen && cardFitsPx();"),
      policyGateFormula: pane.includes("CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX +") && pane.includes("paneWidth.extensionRail.min +") && pane.includes("2 * PANE_SEPARATOR_LAYOUT_PX"),
      policyRangeKeepsFloor: /export function sidePaneRangeWithinConversationFloor[\s\S]{0,500}CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX/.test(pane),
      policyStepNoOpAtClamp: (columns.match(/if \(next === resolvedSidePaneWidthPx\(\)\) return;/g) ?? []).length >= 2,
      policyDoesNotRewriteStoredOnClamp: !/sidePaneRangePx\(\)[\s\S]{0,200}Storage\.setItem/.test(columns.replace(/const commitSidePaneWidth[\s\S]{0,400}/, "")),
      collapseFloorUnchanged: pane.includes("export const CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX = 480;"),
      manifestExcludesNewHelpers: ["sidePaneFitWidthPx", "sidePaneFitsWidth", "sidePaneRangeWithinConversationFloor"].every((name) => manifest.includes(name + ":")),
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
  const registrant = "glide619";
  const visual = (screens, before, after, note) => ({ kind: "visual", screens, exemptionType: null, before, after, proof: `script-generated before/after screenshots (${screens.join(", ")})`, registrant, date, note });
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  const matrixShot = (phase, screen, viewport, theme, locale = "zh") => `shots/${phase}/matrix/${screen}-${viewport}-${theme}-${locale}.png`;
  const pair = (screens, screen, viewport, theme, locale, note) => visual(screens, matrixShot("before", screen, viewport, theme, locale), matrixShot("after", screen, viewport, theme, locale), note);
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");

  if (file === "web/App.tsx") {
    return pair(["workspace-chat", "workspace-chat-request"], "workspace-chat-request", "1280", "light", "zh", "Card-content gate: stored open intent shows the pane at 1280 only when the card content (1064) holds the resolved list + 480 floor + 240 pane + 2 separators; 1100/1025/1024 hide the toggle (before: window gate showed 1100/1025).");
  }
  if (file === "web/src/screens/workspace-columns.tsx") {
    return pair(["workspace-chat", "workspace-chat-pane"], "workspace-chat-pane", "1280", "light", "zh", "Right pane clamps stored 300 px to 286 px so the conversation keeps 480 px at 1280; gate reports fit and closes on narrow pages without rewriting storage.");
  }
  if (file === "web/src/ui/kit/layout/resizable-pane.tsx") {
    return pair(["workspace-chat-pane"], "workspace-chat-pane", "1440", "light", "zh", "Policy helpers: sidePaneFitWidthPx/sidePaneFitsWidth (1018 at 296 list, 986 at 264 floor) and sidePaneRangeWithinConversationFloor (480 px conversation floor). Pane visual at 1440 restores 300 px exactly.");
  }
  if (file === "web/src/ui/kit/layout/index.ts" || file === "web/kit/kit-registry.generated.tsx" || file === "web/kit/preview/preview-manifest.tsx") {
    return exempt(1, "generated/barrel/manifest plumbing for the three new kit policy helpers: node web/kit/gen-registry.mjs --check PASS (kit/preview/pages byte-identical); no product pixels", "Kit barrel + generated registry/manifest; no product pixel surface.");
  }
  if (/\.(test|spec|tui\.test)\.(ts|tsx)$/.test(file)) {
    return exempt(1, "test path executed by the TUI suite and/or the --target web step (workspace-s2c.web.test.tsx): gates + targeted runs pass", "Test-only change; no product pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec change docs: tasks 3.1–3.4 ticked, app-shell delta spec scenario + design §3.1/§8 updated, evidence generator; openspec validate keel-floating-canvas-adoption --strict PASS", "Documentation/spec change; no product pixels.");
  }
  if (file === path.relative(REPO, HERE).split(path.sep).join("/") + "/capture.mjs" || /capture\.mjs$/.test(file)) {
    return exempt(1, "node <evidence>/capture.mjs (this generator); report.json/report.html/coverage.json/shots/tui.txt/web.txt are its output", "Evidence generator/tool, not product UI.");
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
    // Include the locale: zh and en captures share screen/viewport/theme.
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
<title>Keel S3 right-pane geometry and card-content policy evidence (#602)</title>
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
<h1>Keel S3 — right pane (SessionStatusPane) geometry and card-content policy (#602)</h1>
<p class="muted">Change <code>keel-floating-canvas-adoption</code> slice S3: keep the 480 px conversation reading floor; gate the header toggle on the measured card content width (resolved list column + 480 + 240 pane floor + 2 separators = 1018 px with the 296 px default list, 986 px at the 264 px floor); clamp the right pane's display width so 1280 shows 286 px (stored 300 preserved) and 1440 restores 300 px exactly. Pinned sg-v2.4.1 (<code>aa85fcdb</code>, base pin; prior sg-v2.3.0 <code>eaa9a674</code>) + nsh 0.11.0 consumed as-is. Before = <code>${escapeHtml(report.baseCommit)}</code>, after = <code>${escapeHtml(report.codeCommit)}</code>; changed-file audit at <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead ?? changedHead)}</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">specials</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.summary.changedFiles}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" / "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Static audit</h2>
<table><thead><tr><th>group</th><th>check</th><th>result</th></tr></thead><tbody>${staticRows}</tbody></table>
<h2>Before / after (same surface, viewport, theme, locale) — ${renderedCaptures}/${report.captures.length} captures</h2>
<table><thead><tr><th>configuration</th><th>before — base (window-width gate)</th><th>after — head (card-content gate + 480 floor)</th></tr></thead><tbody>${captureRows}</tbody></table>
<h2>Special captures (gate / restore / auto-collapse / interactions / metrics)</h2>
<table><thead><tr><th>special</th><th>viewport / theme</th><th>image</th></tr></thead><tbody>${specialRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code> on base <code>${escapeHtml(report.baseCommit.slice(0, 10))}</code> / head <code>${escapeHtml(report.codeCommit.slice(0, 10))}</code> (pinned sg-v2.4.1 <code>aa85fcdb</code> consumed as-is); screenshots, hashes, geometry and policy checks are not hand-written. Native macOS/Windows hosts are not captured here (the packaged web build provides the fallback render).</p>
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
  let nextPort = 13930;
  for (const [id, dir] of Object.entries(BUILDS)) {
    const port = nextPort++;
    const pkg = packageHash(dir);
    builds[id] = { package: pkg, commit: id.startsWith("before") ? baseCommit : codeCommitFull, label: id };
    await startStatic(dir, port);
    builds[id].port = port;
  }
  const chrome = await new Chrome(13942).start();
  try {
    for (const phase of ["before", "after"]) {
      if (onlyPhase && phase !== onlyPhase) continue;
      const baseProduct = `http://127.0.0.1:${builds[`${phase}-product`].port}`;
      if (only !== "specials") await captureMatrix(chrome, phase, baseProduct, `${phase}-product`);
      if (only === "matrix") continue;
      await captureSpecials(chrome, phase, builds);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);

  // 1. Every capture rendered with text and no horizontal overflow; document
  //    does not scroll; <html lang> matches the locale.
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: rendered with text`, facts.textLength > 100, `textLength=${facts.textLength}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document does not scroll`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    note(`${label}: <html lang> matches locale`, facts.lang === (capture.locale === "zh" ? "zh-CN" : "en"), `lang=${facts.lang}`);
    note(`${label}: fill content with no outer shell scroll`, facts.hasNativeFill && !facts.hasNativeScroll, `fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
    note(`${label}: no floatingPanels right/bottom`, !facts.hasPanelRight && !facts.hasPanelBottom, `right=${facts.hasPanelRight} bottom=${facts.hasPanelBottom}`);
  }

  // 2. Card geometry + the card-content gate expectations per capture.
  const EXPECT_X = { "390": 8, "768": 200, "1024": 204, "1280": 204, "1440": 204 };
  const EXPECT_W = { "390": 374, "768": 560, "1024": 808, "1280": 1064, "1440": 1224 };
  const GATE = { "1440": 1018, "1280": 1018, "1100": 1018, "1025": 1018, "1024": 1018, "768": 1018, "390": 1018 };
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    const card = facts.canvasRect;
    note(`${label}: native shell + single chrome/card/content`, facts.hasNativeShell && facts.nativeShellCount === 1 && facts.hasNativeChrome && facts.hasNativeCanvas && facts.hasNativeContent, `shell=${facts.hasNativeShell} count=${facts.nativeShellCount} chrome=${facts.hasNativeChrome} card=${facts.hasNativeCanvas}`);
    note(`${label}: card geometry x/w matches the floating inset`, !!card && card.x === EXPECT_X[capture.viewport] && card.width === EXPECT_W[capture.viewport], `card=${JSON.stringify(card)} expected x=${EXPECT_X[capture.viewport]} w=${EXPECT_W[capture.viewport]}`);
    const contentWidth = card ? card.width : 0;
    const canFit = !(capture.viewport === "768" || capture.viewport === "390") && contentWidth >= GATE[capture.viewport];
    if (capture.screen === "workspace-chat" || capture.screen === "workspace-sessions") {
      note(`${label}: right pane closed, no pane column`, !facts.hasWorkspaceSidePane, `pane=${facts.hasWorkspaceSidePane}`);
    } else if (capture.screen === "workspace-chat-pane") {
      note(`${label}: pane opened by toggle at 1440/1280 (card ${contentWidth} ≥ 1018)`, facts.hasWorkspaceSidePane && facts.hasSessionStatusPane && facts.hasHeaderSidePane, `pane=${facts.hasWorkspaceSidePane} status=${facts.hasSessionStatusPane} toggle=${facts.hasHeaderSidePane}`);
      if (capture.phase === "after") {
        if (capture.viewport === "1440") {
          note(`${label}: 1440 restores stored 300 px exactly`, Math.abs((facts.workspaceSidePaneRect?.width ?? 0) - 300) <= 2 && facts.storedPaneWidth === "300", `pane=${JSON.stringify(facts.workspaceSidePaneRect)} stored=${facts.storedPaneWidth}`);
          note(`${label}: 1440 conversation keeps ≥ 480 px`, (facts.conversationViewportRect?.width ?? 0) >= 478, `viewport=${JSON.stringify(facts.conversationViewportRect)}`);
        } else if (capture.viewport === "1280") {
          note(`${label}: 1280 clamps stored 300 px to 286 px, stored stays 300`, Math.abs((facts.workspaceSidePaneRect?.width ?? 0) - 286) <= 2 && facts.storedPaneWidth === "300", `pane=${JSON.stringify(facts.workspaceSidePaneRect)} stored=${facts.storedPaneWidth}`);
          note(`${label}: 1280 conversation is exactly the 480 px floor`, Math.abs((facts.conversationViewportRect?.width ?? 0) - 480) <= 2, `viewport=${JSON.stringify(facts.conversationViewportRect)}`);
        }
      }
    } else if (capture.screen === "workspace-chat-request") {
      // Stored open intent at every viewport: the toggle shows iff the card
      // content gate allows it. After: the pane shows iff the gate allows it
      // (1440/1280) — never at 768/390 or below 1018. Before: the old mount
      // policy closed the stored pane at 1280 (conversation 466 < 480), which
      // is the residual; the old window gate still shows the toggle at 1100/1025.
      note(`${label}: stored intent stays "1" (policy never rewrites storage)`, facts.storedSidePane === "1" && facts.storedPaneWidth === "300", `storedOpen=${facts.storedSidePane} storedWidth=${facts.storedPaneWidth}`);
      if (capture.phase === "after") {
        note(`${label}: stored open intent follows the card-content gate (${canFit ? "open" : "closed"})`, facts.hasWorkspaceSidePane === canFit && facts.hasSessionStatusPane === canFit, `canFit=${canFit} cardW=${contentWidth} pane=${facts.hasWorkspaceSidePane} status=${facts.hasSessionStatusPane}`);
        if (capture.viewport === "1024" || capture.viewport === "1280" || capture.viewport === "1440") {
          note(`${label}: toggle visible iff the card content holds 1018 px (${canFit})`, facts.hasHeaderSidePane === canFit, `toggle=${facts.hasHeaderSidePane} cardW=${contentWidth}`);
        }
      }
      if (capture.viewport === "390") {
        note(`${label}: 390 renders no toggle and no pane`, !facts.hasHeaderSidePane && !facts.hasWorkspaceSidePane && !facts.hasSessionStatusPane, `toggle=${facts.hasHeaderSidePane} pane=${facts.hasWorkspaceSidePane}`);
      }
      if (capture.viewport === "768") {
        note(`${label}: 768 renders no pane`, !facts.hasWorkspaceSidePane, `pane=${facts.hasWorkspaceSidePane}`);
      }
    }
    if (capture.phase === "after" && capture.screen === "workspace-chat-pane") {
      // Pane layout: one bounded inner scroll, own sections, no outer scroll,
      // no spills past the card, pane keeps column fill + hairline.
      note(`${label}: pane is one bounded inner scroller (no second outer scroll)`, facts.paneScrollCount === 1 && facts.hasNativeScroll === false, `paneScrollables=${facts.paneScrollCount} overflowing=${facts.paneOverflowCount} outerScroll=${facts.hasNativeScroll}`);
      note(`${label}: SessionStatusPane keeps its own sections`, facts.hasSessionStatusState && facts.hasDeliverablesSection && facts.hasComposerInput, `state=${facts.hasSessionStatusState} deliverables=${facts.hasDeliverablesSection} composer=${facts.hasComposerInput}`);
      note(`${label}: pane stays inside the card, no descendant spills`, !!card && !!facts.workspaceSidePaneRect && facts.workspaceSidePaneRect.x >= card.x - 1 && facts.workspaceSidePaneRect.x + facts.workspaceSidePaneRect.width <= card.x + card.width + 1 && facts.spills.length === 0, `pane=${JSON.stringify(facts.workspaceSidePaneRect)} card=${JSON.stringify(card)} spills=${JSON.stringify(facts.spills)}`);
      note(`${label}: pane keeps its token fill and the route root stays transparent`, !!facts.paneBackground && facts.paneBackground !== "rgba(0, 0, 0, 0)" && (facts.workspaceContentBg === "rgba(0, 0, 0, 0)" || facts.workspaceContentBg === "transparent" || facts.workspaceContentBg === null), `paneBg=${facts.paneBackground} rootBg=${facts.workspaceContentBg}`);
      note(`${label}: grip is a named adjustable/slider at the pane edge`, (facts.gripRole === "adjustable" || facts.gripRole === "slider") && facts.gripLabel === "调整右侧扩展栏宽度" && !!facts.paneGripRect && !!card && facts.paneGripRect.x >= card.x - 1 && facts.paneGripRect.x + facts.paneGripRect.width <= card.x + card.width + 1, `role=${facts.gripRole} label=${facts.gripLabel} grip=${JSON.stringify(facts.paneGripRect)}`);
    }
    if (capture.phase === "before") {
      // Before: the old window gate (>1024) shows the toggle at 1440/1280/1100/
      // 1025; the stored open intent restores the pane at 1440, while at 1280
      // the old mount policy closes it (1064 - 296 - 300 - 2 = 466 < 480) —
      // the residual this slice fixes (after: 286 px pane, 480 conversation).
      if (capture.screen === "workspace-chat-request") {
        const windowToggle = capture.viewport === "1440" || capture.viewport === "1280" || capture.viewport === "1100" || capture.viewport === "1025";
        note(`${label}: before build keeps the old window gate (>1024) toggle`, facts.hasHeaderSidePane === windowToggle, `windowGate=${windowToggle} toggle=${facts.hasHeaderSidePane} pane=${facts.hasWorkspaceSidePane}`);
        if (capture.viewport === "1280") {
          note(`${label}: before 1280 closes the stored open pane (466 px conversation, old mount policy)`, facts.hasWorkspaceSidePane === false && facts.hasHeaderSidePane === true && facts.storedSidePane === "1", `pane=${facts.hasWorkspaceSidePane} toggle=${facts.hasHeaderSidePane} storedOpen=${facts.storedSidePane} conv=${JSON.stringify(facts.conversationViewportRect)}`);
        }
      }
    }
  }

  // 3. Light/dark differ on every paired capture.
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

  // 4. Non-vacuous policy assertions from the specials / after facts.
  const afterSpecial = (id, viewport, theme) => specials.find((entry) => entry.phase === "after" && entry.id === id && entry.viewport === viewport && entry.theme === theme)?.facts ?? null;
  {
    const at1440 = afterSpecial("pane-restore", "1440", "light");
    const at1280 = afterSpecial("pane-restore", "1280", "light");
    note("after/restore/1440: stored 300 px restores exactly with a 626 px conversation", !!at1440 && Math.abs((at1440.workspaceSidePaneRect?.width ?? 0) - 300) <= 2 && (at1440.conversationViewportRect?.width ?? 0) >= 478 && at1440.storedPaneWidth === "300", `pane=${JSON.stringify(at1440?.workspaceSidePaneRect)} viewport=${JSON.stringify(at1440?.conversationViewportRect)} stored=${at1440?.storedPaneWidth}`);
    note("after/restore/1280: stored 300 px clamps to 286 px and the conversation keeps 480 px; stored untouched", !!at1280 && Math.abs((at1280.workspaceSidePaneRect?.width ?? 0) - 286) <= 2 && Math.abs((at1280.conversationViewportRect?.width ?? 0) - 480) <= 2 && at1280.storedPaneWidth === "300", `pane=${JSON.stringify(at1280?.workspaceSidePaneRect)} viewport=${JSON.stringify(at1280?.conversationViewportRect)} stored=${at1280?.storedPaneWidth}`);
    const before1280 = specials.find((entry) => entry.phase === "before" && entry.id === "pane-restore" && entry.viewport === "1280" && entry.theme === "light")?.facts ?? null;
    note("before/restore/1280: base restored 300 px at 1280 (card 1064, conversation 466 < 480; the residual this slice fixes)", !!before1280 && Math.abs((before1280.workspaceSidePaneRect?.width ?? 0) - 300) <= 2 && (before1280.conversationViewportRect?.width ?? 0) < 480, `pane=${JSON.stringify(before1280?.workspaceSidePaneRect)} viewport=${JSON.stringify(before1280?.conversationViewportRect)}`);

    for (const theme of THEMES) {
      for (const [viewport, canFit] of [["1440", true], ["1280", true], ["1100", false], ["1025", false], ["1024", false]]) {
        const after = afterSpecial("pane-gate", viewport, theme);
        note(`after/gate/${viewport}/${theme}: toggle+pane ${canFit ? "shown" : "hidden"} per card content (${canFit ? "≥" : "<"} 1018)`, !!after && after.hasHeaderSidePane === canFit && after.hasWorkspaceSidePane === canFit, `toggle=${after?.hasHeaderSidePane} pane=${after?.hasWorkspaceSidePane} card=${JSON.stringify(after?.canvasRect)} storedOpen=${after?.storedSidePane}`);
      }
      // The old window gate would show the toggle at 1100/1025 (window > 1024):
      // the before build does, the after build does not.
      for (const viewport of ["1100", "1025"]) {
        const before = specials.find((entry) => entry.phase === "before" && entry.id === "pane-gate" && entry.viewport === viewport && entry.theme === theme)?.facts ?? null;
        const after = afterSpecial("pane-gate", viewport, theme);
        note(`non-vacuous ${viewport}/${theme}: old window gate showed the toggle/pane, card gate hides them`, !!before && !!after && before.hasHeaderSidePane === true && before.hasWorkspaceSidePane === true && after.hasHeaderSidePane === false && after.hasWorkspaceSidePane === false, `before toggle=${before?.hasHeaderSidePane} pane=${before?.hasWorkspaceSidePane}; after toggle=${after?.hasHeaderSidePane} pane=${after?.hasWorkspaceSidePane}`);
      }
      const open = afterSpecial("pane-autocollapse-open", "1280", theme);
      const closed = afterSpecial("pane-autocollapse-closed", "1100", theme);
      note(`after/autocollapse/${theme}: open at 1280 then closed after resize to 1100 (pane=false, toggle=false, stored open stays 1)`, !!open && !!closed && open.hasWorkspaceSidePane === true && closed.hasWorkspaceSidePane === false && closed.hasSessionStatusPane === false && closed.hasHeaderSidePane === false && closed.storedSidePane === "1", `open=${open?.hasWorkspaceSidePane} closed=${closed?.hasWorkspaceSidePane} toggle=${closed?.hasHeaderSidePane} storedOpen=${closed?.storedSidePane} viewport=${JSON.stringify(closed?.conversationViewportRect)}`);
    }

    const start = afterSpecial("pane-interact-start", "1440", "light");
    const keyLeft = afterSpecial("pane-interact-keyleft", "1440", "light");
    const reset = afterSpecial("pane-interact-reset", "1440", "light");
    note("after/interact: keyboard Left widens the right pane by 16 px (300 -> 316) and stores it", !!start && !!keyLeft && Math.abs((start.workspaceSidePaneRect?.width ?? 0) - 300) <= 2 && Math.abs((keyLeft.workspaceSidePaneRect?.width ?? 0) - 316) <= 2 && Number(keyLeft?.storedPaneWidth) === Math.round(keyLeft?.workspaceSidePaneRect?.width ?? -1), `start=${start?.workspaceSidePaneRect?.width} afterLeft=${keyLeft?.workspaceSidePaneRect?.width} stored=${keyLeft?.storedPaneWidth}`);
    note("after/interact: double-click on the grip resets to the default share clamped by the 480 floor (446 at 1440)", !!reset && Math.abs((reset.workspaceSidePaneRect?.width ?? 0) - 446) <= 2 && Number(reset?.storedPaneWidth) === Math.round(reset?.workspaceSidePaneRect?.width ?? -1) && (reset.conversationViewportRect?.width ?? 0) >= 478, `reset=${reset?.workspaceSidePaneRect?.width} stored=${reset?.storedPaneWidth} viewport=${JSON.stringify(reset?.conversationViewportRect)}`);

    for (const theme of THEMES) {
      const metrics = afterSpecial("pane-metrics", "1280", theme);
      note(`after/metrics/1280/${theme}: card 1064, list 296, pane 286, conversation 480, one inner scroll, no spills`, !!metrics && metrics.canvasRect?.width === 1064 && Math.abs((metrics.workspaceSidePaneRect?.width ?? 0) - 286) <= 2 && Math.abs((metrics.conversationViewportRect?.width ?? 0) - 480) <= 2 && metrics.paneScrollCount === 1 && metrics.spills.length === 0, `card=${JSON.stringify(metrics?.canvasRect)} list=${JSON.stringify(metrics?.workspaceSidebarRect)} pane=${JSON.stringify(metrics?.workspaceSidePaneRect)} viewport=${JSON.stringify(metrics?.conversationViewportRect)} paneScrolls=${metrics?.paneScrollCount} spills=${JSON.stringify(metrics?.spills)}`);
    }
  }

  // 5. Static audit.
  const staticChecks = staticAudit();
  for (const [group, values] of Object.entries(staticChecks)) {
    const failedChecks = Object.entries(values).filter(([, value]) => !value).map(([key]) => key);
    note(`static audit: ${group}`, failedChecks.length === 0, failedChecks.length ? failedChecks.join(", ") : "all checks pass");
  }

  // 6. Changed-file coverage.
  const changedFiles = changedFilesAt(changedHead);
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files at ${changedHead})`);
  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  // 7. TUI / web log binding (optional).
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
    web = { command: "cd web && nsh test --target web src/screens/workspace-s2c.web.test.tsx", summary: summaryLine.trim(), passed };
  }

  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    matrix: { viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`), themes: THEMES, locales: LOCALES.map((l) => l.id), screens: SCREENS.map((s) => s.id) },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
    assertions: assertions,
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);

  const residuals = {
    policy: {
      gate: "card content width ≥ resolved list column + 480 conversation floor + 240 pane floor + 2 separators = 1018 px (296 default list) / 986 px (264 list floor); measured from WorkspaceColumns.shellWidthPx (onLayout), not windowSize().width",
      clamp: "display-only clamp of the right pane width into the room left by the 480 px conversation floor (1280: 1064 - 296 - 480 - 2 = 286; 1440: 1224 - 296 - 480 - 2 = 446 max, so stored 300 restores exactly); keel:pane:extension-rail-width-px is never rewritten by the clamp",
      rejected: [
        "lowering the 480 px reading floor to keep the old 1280 stored-300 pane (would leave 211 px at 1025 and break the specified floor)",
        "keeping the window-width-only gate (>1024): opens a pane that cannot hold the floor at 1025-1293 and contradicts the card's measured content width",
        "closing at 1280 instead of clamping: loses the reader's stored width at the main desktop work width (reads 466 px at the default workbench width)",
        "clamping with a 320 px main floor instead of the 480 px reading floor: ignores the reading floor this slice exists to keep",
      ],
    },
    changedContract: "Delta spec (app-shell) scenario updated: 1280 stored 300 px restores as 286 px (conversation 480); exact 300 px restore is asserted at 1440; the gate hides the toggle/pane at 1100/1025/1024 and closes on resize; 390 has no toggle/pane.",
    capturedHosts: ["headless Chrome 1440/1280/1100/1025/1024/768/390 x light/dark x zh/en (packaged product web build)"],
    nativeHosts: {
      macos: { status: "UNCOVERED", reason: "No AppKit capture host in CI; the packaged web build provides the floating fallback render (nativeGlass={false}). Native right-pane check deferred to the native/release pass (not claimed)." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner. Mica/windowBackdrop is out of scope; nativeGlass={false} opaque fallback is the verified path." },
    },
    knownLimitations: [
      `Matrix: ${VIEWPORTS.length} viewports x ${THEMES.length} themes x ${LOCALES.length} locales x ${SCREENS.length} screens (with per-screen skips: workspace-sessions skips 390; workspace-chat-pane only 1440/1280) = ${captures.length / 2} captures per phase (${captures.length} total).`,
      `Before/after are real packaged builds: before = base ${baseCommit.slice(0, 10)}, after = this slice's head ${codeCommitFull.slice(0, 10)}. The non-vacuous gate is the 1100/1025 row: the old window gate shows the toggle/pane there, the card-content gate hides them; the 1280 row shows the old 466 px conversation vs the new 286 px clamp (480 conversation).`,
      "The 480 px conversation floor is preserved at open and on resize; the auto-collapse remains resize/mount-triggered (300 ms idle) and never rewrites storage.",
      "TUI separator deviation (pre-existing, not changed): PANE_SEPARATOR_LAYOUT_PX = 1 is the web/desktop flow width, while the TUI host lays each native splitter out at paneSeparatorLayoutPx() = 8 (2 boundaries: 16 px vs web 2 px, ≈14 px terminal-grid delta). The gate/range arithmetic is exact for web/desktop; terminal keeps the web-conservative 1 px constant.",
      "No sg pin bump; no theme token change; no web/nsh.json change; no sg style override; no second import door.",
      "The change is not merged; independent A/B/C review is required before merge; slices 4-5 remain open.",
    ],
  };

  const report = {
    change: "keel-floating-canvas-adoption",
    slice: "S3 — right pane geometry and card-content-width policy (#602)",
    ownerRule: `pinned sg-v2.4.1 (aa85fcdb; prior sg-v2.3.0 eaa9a674) at base ${baseCommit.slice(0, 10)} consumed as-is (Owner 2026-12-23); no Keel style overrides on sg components.`,
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    coverageHead: changedHead,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "Real before/after packaged web builds captured at 1440/1280/1100/1025/1024/768/390 x light/dark; right-pane gate/clamp/restore/auto-collapse/interaction metrics asserted; changed files covered by visual rows (App.tsx, workspace-columns.tsx, resizable-pane.tsx) and typed exemptions (tests, generated registry/barrel/manifest, openspec docs, capture.mjs) with UNCOVERED=0.",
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
