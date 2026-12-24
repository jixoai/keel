#!/usr/bin/env node
// Script-generated evidence for keel-floating-canvas-adoption slice S5 (#602):
// the final-state matrix on main + the 5.2 gate transcript + the native check.
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = the change's visual baseline (origin/main 4b2d5efc, pre-slice-1
//            classic layout, pinned sg-v2.2.0 + nsh 0.10.1)
//   after  = the final slice head (slices 1-4 merged on main plus this slice's
//            test-only fix + native test; pinned sg-v2.4.2 + nsh 0.11.0)
//
// Coverage binds to THIS PR's real diff (`--diff-base` = PR base 75ffd9a49
// .. `--code-commit`); the before build is the visual baseline 4b2d5efc
// (`--visual-baseline`, recorded separately as `visualBaselineCommit`). The
// evidence directory's own outputs are excluded from the changed-file range.
//
// Matrix: 390/768/1024/1280/1440 x light/dark across the end-to-end surfaces
//   product (product package): workspace-sessions (list), workspace-chat
//     (conversation), workspace-chat-pane (right pane open where the policy
//     allows: 1440/1280), workspace-chat-request (stored open intent at every
//     viewport), settings-home, settings-models; zh+en.
//   kit: product-kit (/kit?fixture=1), kit-preview (?mode=kit), preview-default
//     and preview-canvas (?mode=canvas); zh (+en for product-kit).
// Specials: settings group press, pane gate 1440/1280/1100/1025/1024, pane
// restore 1440/1280, pane auto-collapse 1280->1100, window-drag row at every
// viewport/theme (both TitleBar panes), header control press (notifications
// panel opens, card rect unchanged), appearance toggle, kit rail press at
// 1440/390.
//
// Native (5.3): `web/src/screens/native-floating.test.tsx` ran on the real
// macOS target (nsh 0.11.0, KEEL_AGENT_URL contract); its log is passed via
// --native-log and the screenshots under shots/native are hash-bound here.
//
// Usage:
//   node openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s5-final/capture.mjs \
//     --before /private/tmp/keel-602-s5-builds/before-product/Keel \
//     --after  /private/tmp/keel-602-s5-builds/after-product/Keel \
//     --before-kit /private/tmp/keel-602-s5-builds/before-kit/KitGallery \
//     --after-kit  /private/tmp/keel-602-s5-builds/after-kit/KitGallery \
//     --visual-baseline 4b2d5efc --base-commit 75ffd9a49 --diff-base 75ffd9a49 \
//     --code-commit <HEAD> --gates <gates.json> --tui-log <log> --web-log <log> \
//     --native-log <native-floating macos log> \
//     --out openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s5-final
//
// Recompute (docs-only review follow-up, no rebuilds): pass `--recompute` with
// the committed report.json (captures/specials/builds/tui/web/native/gates) and
// the same --gates/--tui-log/--web-log/--native-log logs; it re-runs the static
// audit, the changed-file coverage and every assertion over the recorded facts
// and rewrites report.json / report.html / coverage.json. Screenshots are not
// re-captured. `--recompute <report.json>` defaults to the report.json in --out.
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
  "before-product": path.resolve(arg("before", "/private/tmp/keel-602-s5-builds/before-product/Keel")),
  "after-product": path.resolve(arg("after", "/private/tmp/keel-602-s5-builds/after-product/Keel")),
  "before-kit": path.resolve(arg("before-kit", "/private/tmp/keel-602-s5-builds/before-kit/KitGallery")),
  "after-kit": path.resolve(arg("after-kit", "/private/tmp/keel-602-s5-builds/after-kit/KitGallery")),
};
const resolveCommit = (input, fallback) => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${input}^{commit}`], { encoding: "utf8" }).trim(); } catch { return fallback ?? input; } };
const visualBaselineInput = arg("visual-baseline", "4b2d5efc");
const visualBaselineCommit = resolveCommit(visualBaselineInput, visualBaselineInput);
const baseCommitInput = arg("base-commit", "origin/main");
const baseCommit = resolveCommit(baseCommitInput, baseCommitInput);
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = resolveCommit(codeCommit, codeCommit);
const diffBaseCommit = resolveCommit(arg("diff-base", baseCommit), baseCommit);
const changedHeadInput = arg("changed-head", codeCommitFull);
const changedHead = resolveCommit(changedHeadInput, changedHeadInput);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const chromePort = Number(arg("chrome-port", "13980"));
const portFirst = Number(arg("port-first", "13960"));
const only = arg("only", "all"); // all | matrix | specials (diagnostic rerun switch)
const onlyPhase = arg("phase", null); // before | after (diagnostic rerun switch)
const onlyScreen = arg("screen", null);
const onlyViewport = arg("viewport", null);
const gatesPath = arg("gates", null);
const nativeLogPath = arg("native-log", null);
const tuiLogPath = arg("tui-log", null);
const webLogPath = arg("web-log", null);
const recomputeArg = args.includes("--recompute")
  ? (args[args.indexOf("--recompute") + 1] && !args[args.indexOf("--recompute") + 1].startsWith("--") ? args[args.indexOf("--recompute") + 1] : path.join(outDir, "report.json"))
  : null;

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

// ==== SHARED HARNESS (decodePng + static server + Chrome) ==================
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


// ---- S5 DOM facts: product (floating/classic) + pane + kit/preview ---------

const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const rectOf = (el) => {
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const rect = (selector) => rectOf(q(selector));
  const textOf = (selector) => (q(selector)?.innerText || '').trim();
  const bg = (selector) => { const el = q(selector); return el ? getComputedStyle(el).backgroundColor : null; };
  const doc = document.documentElement;
  const card = q('[data-testid="native-canvas"]');
  const cardStyle = card ? getComputedStyle(card) : null;
  const chrome = q('[data-testid="native-chrome"]');
  const chromeStyle = chrome ? getComputedStyle(chrome) : null;
  const sidebar = q('[data-testid="native-sidebar"]');
  const toolbar = q('[data-testid="native-toolbar"]');
  const paneNode = q('[data-testid="workspace-side-pane"]');
  const pane = paneNode && paneNode.getBoundingClientRect().width > 0 ? paneNode : null;
  const statusPane = q('[data-testid="session-status-pane"]');
  const sgCard = q('[data-testid="sg-shell-canvas"]');
  const sgCardStyle = sgCard ? getComputedStyle(sgCard) : null;
  const sgChrome = q('[data-testid="sg-shell-chrome"]');
  const sgChromeStyle = sgChrome ? getComputedStyle(sgChrome) : null;
  const fillEl = q('[data-testid="sg-shell-fill"]');
  const dockEl = q('[data-testid="sg-shell-dock"]');
  const rampEl = q('[data-testid="sg-shell-dock-ramp"]');
  const scrollEl = q('[data-testid="kit-gallery-scroll"]') || q('[data-testid="preview-review-scroll"]');
  const contentEl = scrollEl ? ([...scrollEl.children].find((child) => child.children.length > 1) || scrollEl.children[scrollEl.children.length - 1]) : null;
  const lastContent = contentEl ? contentEl.lastElementChild : null;
  const initialScrollTop = scrollEl ? scrollEl.scrollTop : null;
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
  // Corner clip: a point 2 px inside the card's bounding box top-left is
  // outside the 18 pt rounded card, so elementFromPoint hits the chrome/shell
  // behind it.
  const cornerAt = (b, dx, dy) => {
    if (!b) return null;
    const el = document.elementFromPoint(b.left + dx, b.top + dy);
    if (!el) return null;
    let hit = el;
    while (hit) {
      if (hit.getAttribute && hit.getAttribute('data-testid')) return hit.getAttribute('data-testid');
      if (hit === card || hit === sgCard) return '(card)';
      hit = hit.parentElement;
    }
    return '(outside-card)';
  };
  const nativeRect = card ? card.getBoundingClientRect() : null;
  const sgRect = sgCard ? sgCard.getBoundingClientRect() : null;
  const clippedInside = (rootCard, cardRect, el) => {
    if (!cardRect) return false;
    for (let parent = el.parentElement; parent && parent !== rootCard && parent !== document.body; parent = parent.parentElement) {
      const cs = getComputedStyle(parent);
      if (/(hidden|clip)/.test(cs.overflowX + cs.overflowY)) {
        const pr = parent.getBoundingClientRect();
        if (pr.left >= cardRect.left - 1 && pr.right <= cardRect.right + 1) return true;
      }
    }
    return false;
  };
  const spillsIn = (rootCard, cardRect) => {
    if (!rootCard || !cardRect) return [];
    return [...rootCard.querySelectorAll('*')].filter((el) => {
      const r = el.getBoundingClientRect();
      return r.width > 0 && (r.left < cardRect.left - 1 || r.right > cardRect.right + 1) && !clippedInside(rootCard, cardRect, el);
    }).map((el) => (el.getAttribute('data-testid') || el.className.toString().slice(0, 30)) + ':' + Math.round(el.getBoundingClientRect().left) + '+' + Math.round(el.getBoundingClientRect().width)).slice(0, 10);
  };
  const scrollersInCanvas = qa('[data-testid="native-canvas"] *').filter((el) => {
    const cs = getComputedStyle(el);
    return /(auto|scroll)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 1;
  }).map((el) => el.getAttribute('data-testid') || el.className.split(' ').slice(0, 2).join('.'));
  const railButtons = qa('[data-testid="sg-shell-rail"] [role="button"], [data-testid="sg-shell-drawer"] [role="button"]').map((el) => ({ label: el.getAttribute('aria-label') || (el.innerText || '').trim(), selected: el.getAttribute('aria-selected') === 'true' }));
  const body = document.body.innerText || '';
  const controlsEl = q('[data-testid="preview-review-controls"]');
  const controlsParent = controlsEl ? controlsEl.parentElement : null;
  const detail = q('[data-testid^="preview-entry-card-"]');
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
    // product shell (NativeShell)
    hasNativeShell: !!q('[data-testid="native-shell"]'),
    nativeShellCount: qa('[data-testid="native-shell"]').length,
    hasNativeChrome: !!chrome,
    hasNativeCanvas: !!card,
    hasNativeContent: !!q('[data-testid="native-content"]'),
    hasNativeFill: !!q('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!q('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!sidebar,
    hasNativeToolbar: !!toolbar,
    hasNativeMobileNav: !!q('[data-testid="native-mobile-nav"]'),
    hasNativeSecondary: !!q('[data-testid="native-secondary-nav"]'),
    hasPanelRight: !!q('[data-testid="native-panel-right"]'),
    hasPanelBottom: !!q('[data-testid="native-panel-bottom"]'),
    canvasRect: rect('[data-testid="native-canvas"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    chromeRect: rect('[data-testid="native-chrome"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    sidebarRect: rect('[data-testid="native-sidebar"]'),
    contentRect: rect('[data-testid="native-content"]'),
    secondaryRect: rect('[data-testid="native-secondary-nav"]'),
    canvasRadius: cardStyle ? cardStyle.borderRadius : null,
    canvasRound: cardStyle ? cardStyle.getPropertyValue('--nsh-round').trim() : null,
    canvasCornerShape: cardStyle ? cardStyle.getPropertyValue('corner-shape') : null,
    canvasOverflow: cardStyle ? cardStyle.overflow : null,
    canvasBackground: cardStyle ? cardStyle.backgroundColor : null,
    chromeBackground: chromeStyle ? chromeStyle.backgroundColor : null,
    sidebarBackground: sidebar ? getComputedStyle(sidebar).backgroundColor : null,
    toolbarBackground: toolbar ? getComputedStyle(toolbar).backgroundColor : null,
    // workspace + right pane
    hasWorkspaceContent: !!q('[data-testid="workspace-content"]'),
    hasWorkspaceSplit: !!q('[data-testid="workspace-split"]'),
    hasWorkNavigation: !!q('[data-testid="work-navigation"]'),
    hasWorkspaceSidebar: !!q('[data-testid="workspace-sidebar"]'),
    hasWorkspaceMain: !!q('[data-testid="workspace-main"]'),
    hasWorkspaceSidePane: !!pane,
    hasZeroWidthPaneNode: !!paneNode && !pane,
    hasSessionStatusPane: !!statusPane,
    hasSessionList: !!q('[data-testid="session-list"]'),
    hasConversationViewport: !!q('[data-testid="conversation-viewport"]'),
    hasConversationList: !!q('[data-testid="conversation-list"]'),
    hasConversationPanel: !!q('[data-testid="conversation-panel"]'),
    hasComposerInput: !!q('[data-testid="composer-input"]'),
    hasHeaderActions: !!q('[data-testid="workspace-header-actions"]'),
    hasHeaderSidePane: !!q('[data-testid="workspace-header-side-pane"]'),
    hasHeaderShare: !!q('[data-testid="workspace-header-share"]'),
    hasPermissionFace: !!q('[data-testid="workspace-session-permission"]'),
    workspaceContentRect: rect('[data-testid="workspace-content"]'),
    workspaceSidebarRect: rect('[data-testid="workspace-sidebar"]'),
    workspaceMainRect: rect('[data-testid="workspace-main"]'),
    workspaceSidePaneRect: rect('[data-testid="workspace-side-pane"]'),
    sessionStatusPaneRect: rect('[data-testid="session-status-pane"]'),
    conversationViewportRect: rect('[data-testid="conversation-viewport"]'),
    conversationPanelRect: rect('[data-testid="conversation-panel"]'),
    composerSurfaceRect: rect('[data-testid="composer-surface"]'),
    headerSidePaneRect: rect('[data-testid="workspace-header-side-pane"]'),
    workspaceContentBg: bg('[data-testid="workspace-content"]'),
    workspaceMainBg: bg('[data-testid="workspace-main"]'),
    workspaceSidebarBg: bg('[data-testid="workspace-sidebar"]'),
    workspaceSidePaneBg: bg('[data-testid="workspace-side-pane"]'),
    conversationPanelBg: bg('[data-testid="conversation-panel"]'),
    scrollersInCanvas,
    nativeSpills: spillsIn(card, nativeRect),
    // settings
    hasSettingsPage: !!q('[data-testid="settings-page"]'),
    hasSettingsHome: !!q('[data-testid="settings-home"]'),
    hasSettingsContent: !!q('[data-testid="settings-content"]'),
    hasSettingsCurrent: !!q('[data-testid="settings-current"]'),
    hasSettingsBody: !!q('[data-testid="settings-section-body"]'),
    hasSettingsBreadcrumb: !!q('[data-testid="settings-breadcrumb"]'),
    settingsText: (q('[data-testid="settings-content"]')?.innerText || '').slice(0, 400),
    settingsPageBg: bg('[data-testid="settings-page"]'),
    settingsContentRect: rect('[data-testid="settings-content"]'),
    secondaryLabels: qa('[data-testid="native-secondary-nav"] [role="button"]').map((el) => el.getAttribute('aria-label') || (el.innerText || '').trim()).filter(Boolean),
    // header controls + drag panes
    headerNotifyPresent: !!q('[data-testid="app-chrome-notifications"]'),
    headerCommandPresent: !!q('[data-testid="app-chrome-command"]'),
    headerSoundPresent: !!q('[data-testid="app-chrome-sound"]'),
    hasNotificationsPanel: !!q('[data-testid="notifications-panel"]'),
    hasCommandPalette: !!q('[data-testid="command-palette"]'),
    hasSoundMenu: !!q('[data-testid="app-chrome-sound-menu"]'),
    dragPanes: qa('[data-testid="native-sidebar-bar"], [data-testid="native-toolbar-bar"]').map((el) => ({ testID: el.getAttribute('data-testid'), tag: el.tagName.toLowerCase(), hasWindowDrag: el.hasAttribute('data-window-drag') || (el.getAttribute('data-desktop') || '').includes('windowDrag') })),
    // kit / preview (AppShell)
    hasSgShell: !!q('[data-testid="sg-shell"]'),
    sgShellCount: qa('[data-testid="sg-shell"]').length,
    hasSgChrome: !!sgChrome,
    hasSgCanvas: !!sgCard,
    hasSgContent: !!q('[data-testid="sg-shell-content"]'),
    hasSgFill: !!fillEl,
    hasSgScroll: !!q('[data-testid="sg-shell-scroll"]'),
    hasSgPanelRight: !!q('[data-testid="sg-shell-panel-right"]'),
    hasSgPanelBottom: !!q('[data-testid="sg-shell-panel-bottom"]'),
    hasSgDrawer: !!q('[data-testid="sg-shell-drawer"]'),
    sgCanvasRect: rect('[data-testid="sg-shell-canvas"]'),
    sgCanvasRadius: sgCardStyle ? sgCardStyle.borderRadius : null,
    sgCanvasRound: sgCardStyle ? sgCardStyle.getPropertyValue('--nsh-round').trim() : null,
    sgCanvasOverflow: sgCardStyle ? sgCardStyle.overflow : null,
    sgChromeBackground: sgChromeStyle ? sgChromeStyle.backgroundColor : null,
    sgFillRect: rect('[data-testid="sg-shell-fill"]'),
    dockRect: rect('[data-testid="sg-shell-dock"]'),
    rampRect: rect('[data-testid="sg-shell-dock-ramp"]'),
    scrollRect: rectOf(scrollEl),
    sgCornerTopLeft: cornerAt(sgRect, 2, 2),
    sgCornerTopRight: cornerAt(sgRect, (sgRect ? sgRect.width : 0) - 3, 2),
    sgSpills: spillsIn(sgCard, sgRect),
    hasGalleryTitle: body.includes('Keel UI Kit Gallery'),
    hasAllGroups: ['C1 · 基础件', 'C2 · 表单件', 'C3 · 容器件', 'C4 · 浮层与导航', 'C5 · 布局原语', 'L · 布局块'].every((label) => body.includes(label)),
    hasGalleryScroll: !!q('[data-testid="kit-gallery-scroll"]'),
    hasStatusCounts: !!q('[data-testid="kit-status-counts"]'),
    hasStatusRuntime: !!q('[data-testid="kit-status-runtime"]'),
    statusCountsText: textOf('[data-testid="kit-status-counts"]'),
    statusRuntimeText: textOf('[data-testid="kit-status-runtime"]'),
    hasKitExit: !!q('[data-testid="kit-exit"]'),
    railButtons,
    hasPreviewControls: !!q('[data-testid="preview-review-controls"]'),
    hasPreviewScroll: !!q('[data-testid="preview-review-scroll"]'),
    previewSectionText: textOf('[data-testid="preview-review-section"]'),
    previewEntryCards: qa('[data-testid^="preview-entry-card-"]').map((el) => el.getAttribute('data-testid')),
    previewControlsBg: bg('[data-testid="preview-review-controls"]'),
    previewRootBg: controlsParent ? getComputedStyle(controlsParent).backgroundColor : null,
    previewCardBg: detail ? getComputedStyle(detail).backgroundColor : null,
    previewCardRadius: detail ? getComputedStyle(detail).borderRadius : null,
    hasPreviewCoverage: !!q('[data-testid="preview-status-coverage"]'),
    hasPreviewExports: !!q('[data-testid="preview-status-exports"]'),
    hasCanvasRoot: !!q('[data-testid="canvas-root"]'),
    hasCanvasViewport: !!q('[data-testid="canvas-viewport"]'),
    hasCanvasToolbar: !!q('[data-testid="canvas-toolbar"]'),
    hasCanvasStatusBar: !!q('[data-testid="canvas-status-bar"]'),
    canvasRootRect: rect('[data-testid="canvas-root"]'),
    canvasViewportRect: rect('[data-testid="canvas-viewport"]'),
    canvasRootBg: bg('[data-testid="canvas-root"]'),
    canvasViewportBg: bg('[data-testid="canvas-viewport"]'),
    canvasGroupJumps: qa('[data-testid^="canvas-group-jump-"]').map((el) => el.getAttribute('data-testid')),
    scrollEnd,
    // stored state
    storedSidePane: (() => { try { return localStorage.getItem(${JSON.stringify(SIDE_PANE_KEY)}); } catch { return null; } })(),
    storedPaneWidth: (() => { try { return localStorage.getItem(${JSON.stringify(PANE_WIDTH_KEY)}); } catch { return null; } })(),
    bodyText: body.slice(0, 900),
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

// ---- product screen flows --------------------------------------------------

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

const PRODUCT_SCREENS = [
  { id: "workspace-sessions", path: "/?fixture=1", prepare: openSessions, finalWait: '[data-testid="session-list"]', skip: (v) => v.name === "390" },
  { id: "workspace-chat", path: "/?fixture=1", prepare: openApproval, finalWait: '[data-testid="conversation-list"]' },
  { id: "workspace-chat-pane", path: "/?fixture=1", prepare: async (chrome) => { await openApproval(chrome); await clickHeaderToggle(chrome); }, finalWait: '[data-testid="session-status-pane"]', storage: { [PANE_WIDTH_KEY]: "300" }, skip: (v) => v.name !== "1440" && v.name !== "1280" },
  { id: "workspace-chat-request", path: "/?fixture=1", prepare: openApproval, finalWait: '[data-testid="conversation-list"]', storage: { [SIDE_PANE_KEY]: "1", [PANE_WIDTH_KEY]: "300" } },
  { id: "settings-home", path: "/settings?fixture=1", wait: '[data-testid="settings-home"]' },
  { id: "settings-models", path: "/settings/models?fixture=1", wait: '[data-testid="settings-current"]' },
];

const KIT_SCREENS = [
  { id: "product-kit", role: "product", path: () => "/kit?fixture=1", waitText: "Keel UI Kit Gallery", waitTestID: "sg-shell", locales: ["zh", "en"], pressLabel: "L · 布局块" },
  { id: "kit-preview", role: "kit", path: (theme) => `/?mode=kit&theme=${theme}`, waitText: "Keel UI Kit Gallery", waitTestID: "sg-shell", locales: ["zh"], pressLabel: "L · 布局块" },
  { id: "preview-default", role: "kit", path: (theme) => `/?theme=${theme}`, waitText: "Components Preview", waitTestID: "sg-shell", locales: ["zh"], pressLabel: "Pages · 页面" },
  { id: "preview-canvas", role: "kit", path: (theme) => `/?mode=canvas&theme=${theme}`, waitTestID: "canvas-root", waitShell: "sg-shell", waitText: "Components Preview · Canvas", locales: ["zh"], pressLabel: "Pages · 页面" },
];
const buildFor = (phase, role) => `${phase}-${role === "product" ? "product" : "kit"}`;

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
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme, screen.storage ?? {});
          await waitSelector(chrome, '[data-testid="native-shell"]');
          if (screen.wait) await waitSelector(chrome, screen.wait);
          if (screen.prepare) await screen.prepare(chrome);
          await waitSelector(chrome, screen.finalWait ?? screen.wait);
          await chrome.wait("document.fonts.status === 'loaded'");
          await pause(240);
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

async function captureKitMatrix(chrome, phase, phaseBuilds) {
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
  const baseUrl = `http://127.0.0.1:${phaseBuilds[`${phase}-product`].port}`;
  const locale = LOCALES[0];

  // A. Settings group press at 1440: the group row inside the card changes the
  //    settings content and the selected state.
  for (const theme of THEMES) {
    await chrome.setLocale(locale);
    await chrome.viewport(1440, 900);
    await chrome.navigateWithStorage(`${baseUrl}/settings?fixture=1`, theme, {});
    await waitSelector(chrome, '[data-testid="settings-home"]');
    await pause(400);
    const before = await chrome.evaluate(FACTS);
    const beforeFile = path.join(outDir, "shots", phase, "special", `settings-home-1440-${theme}.png`);
    const beforeBuf = await chrome.screenshot(beforeFile);
    specials.push(recordShot({ phase, id: "settings-home", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, beforeFile), facts: before }, beforeBuf, decodePng(beforeBuf)));
    await chrome.clickText('[data-testid="native-secondary-nav"]', "模型与 Provider");
    await pause(700);
    const after = await chrome.evaluate(FACTS);
    const afterFile = path.join(outDir, "shots", phase, "special", `settings-navpress-1440-${theme}.png`);
    const afterBuf = await chrome.screenshot(afterFile);
    specials.push(recordShot({ phase, id: "settings-navpress", viewport: "1440", theme, locale: "zh", file: path.relative(outDir, afterFile), facts: after, beforeFacts: { settingsText: before.settingsText, secondaryLabels: before.secondaryLabels } }, afterBuf, decodePng(afterBuf)));
  }

  // B. Card-content pane gate: stored 300 px, header toggle pressed where it
  //    exists. Before (window gate >1024) the toggle exists at 1440/1280/1100/
  //    1025; after (card gate >=1018) only at 1440/1280 and hidden at
  //    1100/1025/1024.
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
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { [PANE_WIDTH_KEY]: "300" });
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

  // C. Restore/clamp at 1440 and 1280 (stored 300 px, opened via the toggle).
  for (const viewport of VIEWPORTS) {
    if (viewport.name !== "1440" && viewport.name !== "1280") continue;
    for (const theme of THEMES) {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.setLocale(locale);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { [PANE_WIDTH_KEY]: "300" });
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

  // D. Auto-collapse on resize 1280 -> 1100 (pane open before, closed after).
  for (const theme of THEMES) {
    await chrome.viewport(1280, 900);
    await chrome.setLocale(locale);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, { [PANE_WIDTH_KEY]: "300" });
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

  // E. Window-drag row (#602): the two TitleBar panes render at every viewport
  //    (sidebar + toolbar at >=768, toolbar at 390) and the header controls are
  //    reachable press targets (not swallowed as window drag).
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.setLocale(locale);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, {});
      await waitSelector(chrome, '[data-testid="native-shell"]');
      await pause(400);
      const facts = await chrome.evaluate(FACTS);
      const file = path.join(outDir, "shots", phase, "special", `window-drag-${viewport.name}-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      specials.push(recordShot({ phase, id: "window-drag", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, decodePng(buffer)));
      if (phase === "after" && viewport.name !== "390") {
        // Header control press: the notifications control resolves as a press
        // (panel opens), the window is not dragged and the card stays put.
        const before = await chrome.evaluate(FACTS);
        await chrome.clickSelector('[data-testid="app-chrome-notifications"]');
        await waitSelector(chrome, '[data-testid="notifications-panel"]');
        await pause(300);
        const after = await chrome.evaluate(FACTS);
        const pressFile = path.join(outDir, "shots", phase, "special", `header-press-notifications-${viewport.name}-${theme}.png`);
        const pressBuf = await chrome.screenshot(pressFile);
        specials.push(recordShot({ phase, id: "header-press-notifications", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, pressFile), facts: after, beforeFacts: { hasNotificationsPanel: before.hasNotificationsPanel, canvasRect: before.canvasRect } }, pressBuf, decodePng(pressBuf)));
        await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 53 });
        await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 53 });
        await pause(400);
      }
    }
  }

  // F. Appearance toggle: the chrome and card switch and the 18 pt corners
  //    stay; header presses still work after the switch.
  for (const theme of ["dark", "light"]) {
    await chrome.setLocale(locale);
    await chrome.viewport(1440, 900);
    await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme, {});
    await waitSelector(chrome, '[data-testid="native-shell"]');
    await pause(400);
    const before = await chrome.evaluate(FACTS);
    const targetLabel = theme === "dark" ? "切换到浅色主题" : "切换到深色主题";
    const toggled = await chrome.evaluate(`(() => { const el = [...document.querySelectorAll('[aria-label]')].find((e) => e.getAttribute('aria-label') === ${JSON.stringify(targetLabel)}); if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    if (toggled) {
      await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...toggled, button: "left", clickCount: 1 });
      await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...toggled, button: "left", clickCount: 1 });
      await pause(500);
    }
    const after = await chrome.evaluate(FACTS);
    const file = path.join(outDir, "shots", phase, "special", `appearance-toggle-1440-${theme}.png`);
    const buffer = await chrome.screenshot(file);
    specials.push(recordShot({ phase, id: "appearance-toggle", viewport: "1440", theme: theme === "dark" ? "light" : "dark", locale: "zh", file: path.relative(outDir, file), facts: after, beforeFacts: { chromeBackground: before.chromeBackground, canvasBackground: before.canvasBackground, canvasRadius: before.canvasRadius, canvasRound: before.canvasRound } }, buffer, decodePng(buffer)));
  }

  // G. Rail press on the kit hosts at 1440 and 390 (both themes): the rail
  //    row press changes content and selection.
  for (const screen of KIT_SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    const buildId = buildFor(phase, screen.role);
    const kitUrl = `http://127.0.0.1:${phaseBuilds[buildId].port}`;
    for (const viewport of VIEWPORTS) {
      if (viewport.name !== "1440" && viewport.name !== "390") continue;
      for (const theme of THEMES) {
        await chrome.setLocale(locale);
        await chrome.viewport(viewport.width, viewport.height);
        await chrome.navigateWithStorage(`${kitUrl}${screen.path(theme)}`, theme, screen.role === "product" ? { [APP_APPEARANCE_KEY]: theme } : {});
        await waitSelector(chrome, `[data-testid="${screen.waitTestID}"]`);
        if (screen.waitShell) await waitSelector(chrome, `[data-testid="${screen.waitShell}"]`);
        if (screen.waitText) await chrome.wait(`(document.body.innerText || "").includes(${JSON.stringify(screen.waitText)})`);
        await pause(450);
        const before = await chrome.evaluate(FACTS);
        const beforeFile = path.join(outDir, "shots", phase, "special", `${screen.id}-presstarget-${viewport.name}-${theme}.png`);
        const beforeBuf = await chrome.screenshot(beforeFile);
        await openRailAndPress(chrome, screen.pressLabel);
        const after = await chrome.evaluate(FACTS);
        const file = path.join(outDir, "shots", phase, "special", `${screen.id}-railpress-${viewport.name}-${theme}.png`);
        const buffer = await chrome.screenshot(file);
        const png = decodePng(buffer);
        const special = recordShot({ phase, build: buildId, id: `${screen.id}-railpress`, screen: screen.id, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts: after, beforeFacts: { railButtons: before.railButtons, previewSectionText: before.previewSectionText, previewEntryCards: before.previewEntryCards, canvasGroupJumps: before.canvasGroupJumps, hasSgDrawer: before.hasSgDrawer } }, buffer, png);
        const beforePng = decodePng(beforeBuf);
        special.beforeShot = { file: path.relative(outDir, beforeFile).split(path.sep).join("/"), sha256: sha256(beforeBuf), width: beforePng.width, height: beforePng.height, averageLuminance: Number(beforePng.averageLuminance.toFixed(4)) };
        specials.push(special);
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
  const preview = strip(read("web/kit/ComponentsPreview.tsx"));
  const gallery = strip(read("web/kit/KitGallery.tsx"));
  const appChrome = strip(read("web/src/screens/app-chrome.tsx"));
  const pane = strip(read("web/src/ui/kit/layout/resizable-pane.tsx"));
  const sgNative = read("third_party/nsh-solid-glass/src/sg/native-shell.tsx");
  const sgCore = read("third_party/nsh-solid-glass/src/sg/shell-core.tsx");
  const diffFiles = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${changedHead}`], { encoding: "utf8" }).split("\n").filter(Boolean);
  const appBlock = app.slice(app.indexOf("function ProductShell()"), app.indexOf("function ReadyRoute()"));
  const galleryBlock = (() => { const tags = gallery.match(/<AppShell[\s\S]*?<\/AppShell>/g) ?? []; return tags.length === 1 ? tags[0] : ""; })();
  const previewBlock = (() => { const tags = preview.match(/<AppShell[\s\S]*?<\/AppShell>/g) ?? []; return tags.length === 1 ? tags[0] : ""; })();
  return {
    floatingFlip: {
      appPassesFloatingCanvas: (() => {
        const tags = appBlock.match(/<NativeShell[\s\S]*?<\/NativeShell>/g) ?? [];
        if (tags.length !== 1) return false;
        if ((app.match(/<NativeShell\b/g) ?? []).length !== 1) return false;
        return /^\s*floatingCanvas\s*$/m.test(tags[0]);
      })(),
      appKeepsFill: appBlock.includes('contentMode="fill"'),
      appKeepsOpaque: appBlock.includes("nativeGlass={false}"),
      appKeepsSecondaryNav: appBlock.includes("settingsSecondaryNav(activeSettingsSection(), activeSettingsGroup(), openSettingsGroup)"),
      appKeepsMobileNav: appBlock.includes("mobileNav={true}") && appBlock.includes("mobileNavMax={mobilePrimaryMax"),
      appKeepsForceMobile: appBlock.includes("forceMobile={singleColumn() ? true : undefined}"),
      appKeepsDefaultCollapsed: appBlock.includes("defaultCollapsed={primaryNavCollapsedNow()}"),
      appKeepsAppearance: appBlock.includes("appearanceToggle={true}") && appBlock.includes("onAppearanceChange={applyAppearance}"),
      appKeepsHeaderSlots: appBlock.includes("headerMeta={<AppHeaderMeta />}") && appBlock.includes("headerActions={workspaceHeaderVisible()"),
      appKeepsToolbarLeading: appBlock.includes("toolbarLeading={singleColumn() && workspaceHeaderVisible()"),
      appNotModifiedNoBackdrop: !app.includes("windowBackdrop"),
      appNoUnifiedShell: !app.includes("UnifiedShell") && !app.includes("floatingPanels"),
      kitBypassUnchanged: app.includes("appRoute() === \"kit\"") && app.includes("<KitGallery onExit="),
    },
    pageSurfaceAudit: {
      workspaceRootNoOpaque: !columns.slice(columns.indexOf("testID={props.testID")).slice(0, 600).includes("backgroundColor: color.background"),
      workspaceMainTransparent: !/testID="workspace-main"[\s\S]{0,250}backgroundColor: color\.background/.test(columns),
      workspaceSidebarKeepsFill: /testID="workspace-sidebar"[\s\S]{0,900}backgroundColor: color\.sidebar/.test(columns),
      workspacePaneKeepsFill: /testID="workspace-side-pane"[\s\S]{0,900}backgroundColor: color\.panel/.test(columns),
      conversationPanelTransparent: !/testID="conversation-panel"[\s\S]{0,500}backgroundColor: color\.background/.test(conversation),
      spineTransparent: !/testID=\{props\.testID \?\? "object-spine"\}[\s\S]{0,400}backgroundColor: color\.background/.test(common),
      pluginsRootTransparent: !/testID="plugins-page"[\s\S]{0,200}backgroundColor: color\.background/.test(plugins),
      previewRootTransparent: !/flex: 1, minHeight: 0, backgroundColor: color\.background/.test(preview),
      noSgRestyle: !/floatingSurface\(\)|floatingChrome\(/.test(columns + conversation + common + plugins + preview + gallery),
    },
    windowDrag: {
      twoTitleBarPanesInFloating: (() => {
        const top = sgNative.slice(sgNative.indexOf("const topRow = ("), sgNative.indexOf("const stripButton ="));
        return top.includes('barFrame("native-sidebar-bar"') && top.includes('barFrame("native-toolbar-bar"') && top.includes("<If when={railShown()}>{barFrame");
      })(),
      barFrameBuildsTitleBar: (() => {
        const frame = sgNative.slice(sgNative.indexOf("const barFrame = ("), sgNative.indexOf("const sidebarBarStyle = () =>"));
        return /<TitleBar\s+testID=\{testID\}/.test(frame) && !/windowDrag/.test(frame);
      })(),
      chromePointerInert: (() => {
        const layer = sgCore.slice(sgCore.indexOf("export function FloatingChromeLayer("), sgCore.indexOf("export function FloatingCard("));
        return /testID=\{props\.testID\}/.test(layer) && /position: "absolute"/.test(layer) && /pointerEvents: "none"/.test(layer);
      })(),
      chromeLayerMountedWithFloating: (() => {
        const mount = sgNative.slice(sgNative.indexOf("<FloatingChromeLayer"), sgNative.indexOf("</FloatingChromeLayer>"));
        return mount.includes('testID="native-chrome"') && /floating={floating}/.test(mount);
      })(),
      noKeelWindowDragOverride: !/windowDrag/.test(app + columns + conversation + appChrome),
      headerControlsArePressable: (() => {
        // The notifications and command controls are BarAction buttons with an
        // onPress; the sound control is a DropdownMenu trigger (a pressable
        // IconButton/Button) whose menu opens. All three are header controls
        // the browser/native press checks exercise (never window drag: the bar
        // is a TitleBar with its own window_drag, the controls are nearer).
        const actions = appChrome.replace(/\n/g, " ");
        const notify = /testID="app-chrome-notifications"[\s\S]{0,400}onPress=/.test(actions);
        const command = /testID="app-chrome-command"[\s\S]{0,400}onPress=/.test(actions);
        const sound = /testID="app-chrome-sound-menu"[\s\S]{0,600}trigger=/.test(actions) && /testID="app-chrome-sound"[\s\S]{0,300}(IconButton|Button)/.test(actions);
        return notify && command && sound;
      })(),
    },
    policy: {
      appGateUsesCardSignal: app.includes("workspaceSidePaneFits") && /const sidePaneFits = \(\) => !singleColumn\(\) && workspaceSidePaneFits\(\);/.test(app) && !app.includes("windowSize().width > PANE_BREAKPOINT_DESKTOP_PX"),
      appNoWindowWidthGate: !/sidePaneFits\s*=\s*\(\)\s*=>\s*!singleColumn\(\)\s*&&\s*windowSize\(\)\.width\s*>/.test(app),
      appReportsFitFromColumns: app.includes("onSidePaneFitsChange={(fits) => workspaceSidePaneFits.set(fits)}"),
      columnsMeasuresPage: columns.includes("onLayout={(event) => shellWidthPx.set(event.bounds.size.width)}") && columns.includes("sidePaneFitsWidth(shellWidthPx(), resolvedSidebarWidthPx())"),
      columnsClampKeepsFloor: columns.includes("sidePaneRangeWithinConversationFloor("),
      columnsFitCloseThroughPolicy: /if \(!fits && shellWidthPx\(\) > 0 && props\.sidePaneOpen\) props\.onSidePaneOpenChange\(false\)/.test(columns),
      columnsShownRequiresIntentAndFit: columns.includes("const sidePaneShown = () => props.sidePaneOpen && cardFitsPx();"),
      policyGateFormula: pane.includes("CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX +") && pane.includes("paneWidth.extensionRail.min +") && pane.includes("2 * PANE_SEPARATOR_LAYOUT_PX"),
      policyRangeKeepsFloor: /export function sidePaneRangeWithinConversationFloor[\s\S]{0,500}CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX/.test(pane),
      collapseFloorUnchanged: pane.includes("export const CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX = 480;"),
    },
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
      modeShellUntouched: (() => { const shellApp = read("web/kit/preview/canvas/shell-app.tsx"); return shellApp.includes("ShellCanvasApp") && shellApp.includes("<ShellPreview") && !shellApp.includes("floatingCanvas") && !shellApp.includes("sg-shell"); })(),
    },
    boundary: {
      noSgPinChange: !diffFiles.some((file) => file === "third_party/nsh-solid-glass"),
      noThemeChange: !diffFiles.includes("web/theme.solid-glass.json"),
      noNshConfigChange: !diffFiles.includes("web/nsh.json") && !diffFiles.includes("web/nsh.lock"),
      noProductRouteChange: !diffFiles.some((file) => !/\.(test|spec)\.(ts|tsx)$/.test(file) && /^web\/src\/(screens\/(workspace-columns|conversation|settings|books\/|plugins|board\/|app-chrome)|ui\/kit\/layout|surfaces\/)/.test(file)),
      onlyTestDocsShardFiles: diffFiles.filter((file) => !file.startsWith("openspec/")).every((file) => file === "web/src/screens/board/board.web.test.tsx" || file === "web/src/screens/native-floating.test.tsx" || file === "scripts/web-tests-shards.json"),
      noSgOverride: !/floatingSurface\(\)|floatingChrome\(/.test(columns + conversation + common + plugins + preview + gallery),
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
  const registrant = "front631";
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  if (file === "web/src/screens/native-floating.test.tsx") {
    return exempt(1, "native-only test path (`nsh test --target macos` with KEEL_AGENT_URL; TUI/headless skip): 3/3 passed on the macOS target, log in report.json native; registered in scripts/web-tests-shards.json shard b", "Android/iOS/Windows/Web test path; no product pixel surface (its native screenshots are under shots/native and hash-bound in report.json).");
  }
  if (file === "web/src/screens/board/board.web.test.tsx") {
    return exempt(1, "test-only fix (#602 slice 5): the 390 claimed copy-link case scrolls in bounded steps until the row reports unclipped instead of one fixed 40 pt step, then keeps every geometry and accessibility assertion; `cd web && nsh test --target web src/screens/board/board.web.test.tsx` 15/15 on macOS; base/slice-1 verification recorded in report.json defects", "Test-literal correction only; no product pixel surface.");
  }
  if (file === "scripts/web-tests-shards.json") {
    return exempt(1, "test-shard manifest: `node scripts/web-tests-shards.mjs --check` (206 files, a=68/b=68/c=70) + `node scripts/web-tests-shards.test.mjs` PASS", "Test-shard manifest only.");
  }
  if (file === "openspec/changes/keel-floating-canvas-adoption/tasks.md" || file === "openspec/changes/keel-floating-canvas-adoption/design.md") {
    return exempt(1, "documentation/task status: `bunx --bun @fission-ai/openspec@2.4.1 validate --strict keel-floating-canvas-adoption` PASS; tasks/design carry slice-5 status and measured numbers", "Documentation/spec change; no product pixels.");
  }
  if (/\.(test|spec)\.(ts|tsx)$/.test(file)) {
    return exempt(1, "test path executed by the TUI suite (or the --target web step for *.web.test.tsx): gates + targeted runs pass", "Test-only change; no product pixel surface.");
  }
  if (/\.(md|json)$/.test(file) || file.startsWith("scripts/") || file.startsWith("openspec/")) {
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
    const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    if (!grouped.has(key)) grouped.set(key, {});
    grouped.get(key)[capture.phase] = capture;
  }
  const captureRows = [...grouped.entries()].map(([key, pair]) => `<tr><td>${escapeHtml(key)}</td><td>${pair.before ? `<figure><img src="${escapeHtml(pair.before.file)}" loading="lazy"><figcaption>${pair.before.sha256.slice(0, 10)} · luma ${pair.before.averageLuminance}</figcaption></figure>` : ""}</td><td>${pair.after ? `<figure><img src="${escapeHtml(pair.after.file)}" loading="lazy"><figcaption>${pair.after.sha256.slice(0, 10)} · luma ${pair.after.averageLuminance}</figcaption></figure>` : ""}</td></tr>`).join("\n");
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td></tr>`).join("\n");
  const specialRows = report.specials.map((entry) => `<tr><td><code>${escapeHtml(entry.id)}</code>${entry.screen ? ` <span class="muted">${escapeHtml(entry.screen)}</span>` : ""}</td><td>${escapeHtml(entry.viewport)} · ${escapeHtml(entry.theme)}</td><td><figure><img src="${escapeHtml(entry.file)}" loading="lazy"><figcaption>${escapeHtml(entry.sha256.slice(0, 10))} · luma ${entry.averageLuminance}</figcaption></figure></td></tr>`).join("\n");
  const staticRows = Object.entries(report.staticAudit).flatMap(([group, values]) => Object.entries(values).map(([key, value]) => `<tr><td>${escapeHtml(group)}</td><td><code>${escapeHtml(key)}</code></td><td>${value ? "PASS" : "FAIL"}</td></tr>`)).join("\n");
  const gateRows = (report.gates ?? []).map((gate) => `<tr class="${gate.pass ? "pass" : "fail"}"><td>${gate.pass ? "PASS" : "FAIL"}</td><td><code>${escapeHtml(gate.command)}</code></td><td>${escapeHtml(gate.summary)}</td></tr>`).join("\n");
  const native = report.native ?? null;
  const nativeRows = native ? [
    `<tr><td>macOS native target (nsh 0.11.0, KEEL_AGENT_URL)</td><td>${escapeHtml(native.summary)}</td><td>${native.passed ? "PASS" : "FAIL"}</td></tr>`,
    ...native.shots.map((shot) => `<tr><td><code>${escapeHtml(shot.file)}</code></td><td>${escapeHtml(shot.caption)}</td><td><figure><img src="${escapeHtml(shot.file)}" loading="lazy"><figcaption>${escapeHtml(shot.sha256.slice(0, 10))}</figcaption></figure></td></tr>`),
  ].join("\n") : `<tr class="fail"><td>native</td><td>not captured</td><td>UNCOVERED</td></tr>`;
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel S5 final floating canvas evidence (#602)</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; word-break:break-word; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; } img { width:100%; max-width:960px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:11px; margin-top:4px; }
  td:first-child { width:22%; } td:nth-child(2), td:nth-child(3) { width:39%; }
</style></head>
<body>
<h1>Keel S5 — final floating canvas evidence (#602)</h1>
<p class="muted">Change <code>keel-floating-canvas-adoption</code> slice S5 (final state on main). Owner 2026-12-23 as-is direction; pinned sg <code>sg-v2.4.2</code> (<code>8a4b6b5f</code>). PR base = <code>${escapeHtml(report.baseCommit)}</code> (diff audit <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead ?? changedHead)}</code>); visual baseline (before build) = <code>${escapeHtml(report.visualBaselineCommit)}</code> (classic layout, sg-v2.2.0 + nsh 0.10.1); after = code <code>${escapeHtml(report.codeCommit)}</code> (floating, sg-v2.4.2 + nsh 0.11.0); generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">specials</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.summary.changedFiles}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">gates failed</span><b>${(report.gates ?? []).filter((gate) => !gate.pass).length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" / "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code>; before kit <code>${report.builds["before-kit"].package.sha256.slice(0, 16)}</code> / after kit <code>${report.builds["after-kit"].package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Gates (5.2)</h2>
<table><thead><tr><th>result</th><th>command</th><th>summary</th></tr></thead><tbody>${gateRows}</tbody></table>
<h2>Native check (5.3, macOS target)</h2>
<table><thead><tr><th>target / shot</th><th>result</th><th>image</th></tr></thead><tbody>${nativeRows}</tbody></table>
<h2>Static audit</h2>
<table><thead><tr><th>group</th><th>check</th><th>result</th></tr></thead><tbody>${staticRows}</tbody></table>
<h2>Before / after (same surface, viewport, theme, locale)</h2>
<table><thead><tr><th>configuration</th><th>before — classic (4b2d5efc)</th><th>after — floating final head</th></tr></thead><tbody>${captureRows}</tbody></table>
<h2>Special captures</h2>
<table><thead><tr><th>special</th><th>viewport / theme</th><th>image</th></tr></thead><tbody>${specialRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Defects, residuals and review package</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
<pre><code>${escapeHtml(JSON.stringify(report.review, null, 2))}</code></pre>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. Windows native is not captured and no Mica claim is made.</p>
</body></html>`;
}

// ---- main ------------------------------------------------------------------

async function main() {
  let builds = {};
  if (recomputeArg) {
    // Docs-only recompute: reuse the committed captures/specials/builds sha
    // bindings; no packaged build and no browser is started.
    const prior = JSON.parse(readFileSync(path.resolve(recomputeArg), "utf8"));
    for (const capture of prior.captures ?? []) captures.push(capture);
    for (const special of prior.specials ?? []) specials.push(special);
    builds = prior.builds ?? {};
    if (captures.length === 0 || specials.length === 0) throw new Error(`recompute: no captures/specials in ${recomputeArg}`);
  } else {
    for (const [id, dir] of Object.entries(BUILDS)) {
      if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
    }
    mkdirSync(path.join(outDir, "shots"), { recursive: true });
    let nextPort = portFirst;
    for (const [id, dir] of Object.entries(BUILDS)) {
      const port = nextPort++;
      builds[id] = { package: packageHash(dir), commit: id.startsWith("before") ? visualBaselineCommit : codeCommitFull, label: id };
      await startStatic(dir, port);
      builds[id].port = port;
    }
    const chrome = await new Chrome(chromePort).start();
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
  }

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);

  // 1. Every capture: rendered, no horizontal overflow, no document scroll.
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: rendered with text`, facts.textLength > 100, `textLength=${facts.textLength}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document does not scroll`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    if (PRODUCT_SCREENS.some((s) => s.id === capture.screen)) {
      note(`${label}: <html lang> matches locale`, facts.lang === (capture.locale === "zh" ? "zh-CN" : "en"), `lang=${facts.lang}`);
    }
  }

  // 2. Product shell: after floating geometry at every viewport/theme/locale;
  //    before classic (no chrome/canvas).
  const productScreens = new Set(PRODUCT_SCREENS.map((s) => s.id));
  const EXPECT = {
    "390": { x: 8, y: 52, w: 374, h: 784 },
    "768": { x: 200, y: 52, w: 560, h: 840 },
    "1024": { x: 204, y: 56, w: 808, h: 832 },
    "1280": { x: 204, y: 56, w: 1064, h: 832 },
    "1440": { x: 204, y: 56, w: 1224, h: 832 },
  };
  for (const capture of captures.filter((entry) => productScreens.has(entry.screen))) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: NativeShell present once`, facts.hasNativeShell && facts.nativeShellCount === 1, `shell=${facts.hasNativeShell} count=${facts.nativeShellCount}`);
    note(`${label}: fill content with no outer scroll`, facts.hasNativeFill && !facts.hasNativeScroll, `fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
    if (capture.phase === "after") {
      note(`${label}: floating chrome/canvas/content present`, facts.hasNativeChrome && facts.hasNativeCanvas && facts.hasNativeContent, `chrome=${facts.hasNativeChrome} canvas=${facts.hasNativeCanvas} content=${facts.hasNativeContent}`);
      const e = EXPECT[capture.viewport];
      const card = facts.canvasRect;
      note(`${label}: card geometry x/w matches the floating inset`, !!card && card.x === e.x && card.width === e.w && card.y === e.y && card.height === e.h, `card=${JSON.stringify(card)} expected x=${e.x} y=${e.y} w=${e.w} h=${e.h}`);
      const roundParts = (facts.canvasRound ?? "").split(/\s+/).filter(Boolean);
      const radiusOk = (facts.canvasRadius ?? "") === "18px" || (roundParts.length > 0 && roundParts.every((part) => part === "18px"));
      note(`${label}: card has 18 pt corners`, radiusOk, `radius=${facts.canvasRadius} round=${facts.canvasRound} corner-shape=${facts.canvasCornerShape}`);
      note(`${label}: card clips its content`, facts.canvasOverflow === "hidden" || facts.canvasOverflow === "clip", `overflow=${facts.canvasOverflow}`);
      note(`${label}: chrome layer owns the opaque material`, /^rgb\(|^#/.test(facts.chromeBackground ?? "") && !/rgba\([^)]*0\)$/.test(facts.chromeBackground ?? ""), `chrome=${facts.chromeBackground}`);
      note(`${label}: no native-card spills`, (facts.nativeSpills ?? []).length === 0, `spills=${JSON.stringify((facts.nativeSpills ?? []).slice(0, 4))}`);
      note(`${label}: no native right/bottom panels`, !facts.hasPanelRight && !facts.hasPanelBottom, `right=${facts.hasPanelRight} bottom=${facts.hasPanelBottom}`);
      if (capture.viewport !== "390") {
        note(`${label}: docked sidebar paints no fill in floating`, facts.sidebarBackground === "rgba(0, 0, 0, 0)" || facts.sidebarBackground === "transparent", `sidebar=${facts.sidebarBackground}`);
      }
      note(`${label}: toolbar paints no fill in floating`, facts.toolbarBackground === "rgba(0, 0, 0, 0)" || facts.toolbarBackground === "transparent", `toolbar=${facts.toolbarBackground}`);
      if (capture.screen.startsWith("workspace")) {
        note(`${label}: workspace route root transparent`, facts.workspaceContentBg === "rgba(0, 0, 0, 0)" || facts.workspaceContentBg === "transparent", `bg=${facts.workspaceContentBg}`);
        note(`${label}: workspace main column transparent`, facts.workspaceMainBg === "rgba(0, 0, 0, 0)" || facts.workspaceMainBg === "transparent", `bg=${facts.workspaceMainBg}`);
        if (capture.screen === "workspace-chat" || capture.screen === "workspace-chat-pane") {
          note(`${label}: conversation panel root transparent`, facts.conversationPanelBg === "rgba(0, 0, 0, 0)" || facts.conversationPanelBg === "transparent", `bg=${facts.conversationPanelBg}`);
          note(`${label}: conversation viewport starts at/under the toolbar edge`, !!facts.conversationViewportRect && !!facts.toolbarRect && facts.conversationViewportRect.y >= facts.toolbarRect.bottom - 1, `toolbar=${JSON.stringify(facts.toolbarRect)} viewport=${JSON.stringify(facts.conversationViewportRect)}`);
          note(`${label}: conversation viewport stays inside the card`, !!facts.conversationViewportRect && !!facts.canvasRect && facts.conversationViewportRect.x >= facts.canvasRect.x - 1 && facts.conversationViewportRect.right <= facts.canvasRect.right + 1, `card=${JSON.stringify(facts.canvasRect)} viewport=${JSON.stringify(facts.conversationViewportRect)}`);
        }
        if (capture.viewport !== "390") {
          note(`${label}: workspace list column keeps its token fill`, !!facts.workspaceSidebarBg && facts.workspaceSidebarBg !== "rgba(0, 0, 0, 0)", `bg=${facts.workspaceSidebarBg}`);
        }
        if (capture.screen === "workspace-chat-pane") {
          note(`${label}: side pane is a visible bounded column inside the card`, facts.hasWorkspaceSidePane && facts.hasSessionStatusPane && !!facts.workspaceSidePaneRect && !!facts.canvasRect && facts.workspaceSidePaneRect.x >= facts.canvasRect.x && facts.workspaceSidePaneRect.right <= facts.canvasRect.right + 1 && facts.workspaceSidePaneRect.y === facts.canvasRect.y && facts.workspaceSidePaneRect.height === facts.canvasRect.height, `pane=${JSON.stringify(facts.workspaceSidePaneRect)} card=${JSON.stringify(facts.canvasRect)}`);
        } else if (capture.screen === "workspace-chat-request" && capture.viewport !== "390") {
          // Stored open intent: at 1440/1280 the pane opens and clamps; at
          // 1100/1024/768 the card gate hides it (card width < 1018).
          const shouldOpen = capture.viewport === "1440" || capture.viewport === "1280";
          note(`${label}: stored open intent follows the card gate`, facts.hasWorkspaceSidePane === shouldOpen, `pane=${facts.hasWorkspaceSidePane} expected=${shouldOpen}`);
          if (shouldOpen) {
            note(`${label}: pane width clamped to the conversation floor`, !!facts.workspaceSidePaneRect && (capture.viewport === "1440" ? facts.workspaceSidePaneRect.width === 300 : facts.workspaceSidePaneRect.width === 286) && facts.storedPaneWidth === "300", `paneWidth=${facts.workspaceSidePaneRect?.width} stored=${facts.storedPaneWidth}`);
            note(`${label}: conversation column holds the 480 px reading floor`, !!facts.conversationViewportRect && facts.conversationViewportRect.width >= 480, `conversation=${facts.conversationViewportRect?.width}`);
          }
        } else if (capture.screen === "workspace-chat-request" && capture.viewport === "390") {
          note(`${label}: 390 has no side pane and no split`, !facts.hasWorkspaceSidePane && !facts.hasWorkspaceSplit && facts.hasNativeMobileNav, `pane=${facts.hasWorkspaceSidePane} split=${facts.hasWorkspaceSplit} mobile=${facts.hasNativeMobileNav}`);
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
          note(`${label}: secondary nav inside the card`, facts.hasNativeSecondary && facts.secondaryLabels.length === 6 && new Set(facts.secondaryLabels).size === 6 && !!facts.secondaryRect && !!facts.canvasRect && facts.secondaryRect.x >= facts.canvasRect.x && facts.secondaryRect.x + facts.secondaryRect.width <= facts.canvasRect.x + facts.canvasRect.width && facts.secondaryRect.width === 200, `secondary=${facts.hasNativeSecondary} labels=${facts.secondaryLabels.length} rect=${JSON.stringify(facts.secondaryRect)}`);
        }
        if (capture.screen === "settings-models") note(`${label}: models section rendered`, facts.hasSettingsCurrent, `current=${facts.hasSettingsCurrent}`);
      }
    } else {
      note(`${label}: classic layout has no chrome/canvas`, !facts.hasNativeChrome && !facts.hasNativeCanvas, `chrome=${facts.hasNativeChrome} canvas=${facts.hasNativeCanvas}`);
      note(`${label}: classic layout keeps the native content fill`, facts.hasNativeContent && facts.hasNativeFill && !facts.hasNativeScroll, `content=${facts.hasNativeContent} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
      if (capture.screen === "workspace-chat-request" && capture.viewport === "390") {
        note(`${label}: classic 390 single column`, !facts.hasWorkspaceSplit && facts.hasNativeMobileNav, `split=${facts.hasWorkspaceSplit} mobile=${facts.hasNativeMobileNav}`);
      }
      if (capture.screen === "workspace-chat-request" && capture.viewport === "1280") {
        // Classic window-width gate (>1024): a stored open intent opens the pane at 1280.
        note(`${label}: classic 1280 opens the stored pane`, facts.hasWorkspaceSidePane, `pane=${facts.hasWorkspaceSidePane}`);
      }
    }
  }

  // 3. Kit screens: after floating AppShell (one chrome + one 18 pt card, no
  //    outer scroll, no panels); before classic (no chrome/canvas, content).
  for (const capture of captures.filter((entry) => !productScreens.has(entry.screen))) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: one sg AppShell, no nested shell`, facts.sgShellCount === 1 && !facts.hasNativeShell, `shells=${facts.sgShellCount} native=${facts.hasNativeShell}`);
    note(`${label}: no outer shell scroll; fill present`, facts.hasSgFill && !facts.hasSgScroll, `fill=${facts.hasSgFill} scroll=${facts.hasSgScroll}`);
    if (capture.phase === "after") {
      note(`${label}: floating chrome/canvas present`, facts.hasSgChrome && facts.hasSgCanvas, `chrome=${facts.hasSgChrome} canvas=${facts.hasSgCanvas}`);
      const expectedKit = {
        "390": { x: 8, y: 52, w: 374, h: 784 },
        "768": { x: 72, y: 52, w: 688, h: 840 },
        "1024": { x: 244, y: 56, w: 768, h: 832 },
        "1280": { x: 244, y: 56, w: 1024, h: 832 },
        "1440": { x: 244, y: 56, w: 1184, h: 832 },
      }[capture.viewport];
      const card = facts.sgCanvasRect;
      note(`${label}: kit card geometry matches the floating inset`, !!card && card.x === expectedKit.x && card.y === expectedKit.y && card.width === expectedKit.w && card.height === expectedKit.h, `card=${JSON.stringify(card)} expected=${JSON.stringify(expectedKit)}`);
      const roundParts = (facts.sgCanvasRound ?? "").split(/\s+/).filter(Boolean);
      const radiusOk = (facts.sgCanvasRadius ?? "") === "18px" || (roundParts.length > 0 && roundParts.every((part) => part === "18px"));
      note(`${label}: kit card has 18 pt corners`, radiusOk, `radius=${facts.sgCanvasRadius} round=${facts.sgCanvasRound}`);
      note(`${label}: kit card clips its content`, facts.sgCanvasOverflow === "hidden" || facts.sgCanvasOverflow === "clip", `overflow=${facts.sgCanvasOverflow}`);
      note(`${label}: chrome layer owns the opaque material`, /^rgb\(|^#/.test(facts.sgChromeBackground ?? "") && !/rgba\([^)]*0\)$/.test(facts.sgChromeBackground ?? ""), `chrome=${facts.sgChromeBackground}`);
      note(`${label}: no kit-card spills`, (facts.sgSpills ?? []).length === 0, `spills=${JSON.stringify((facts.sgSpills ?? []).slice(0, 4))}`);
      note(`${label}: no kit right/bottom panels`, !facts.hasSgPanelRight && !facts.hasSgPanelBottom, `right=${facts.hasSgPanelRight} bottom=${facts.hasSgPanelBottom}`);
      note(`${label}: corner hit outside the card`, facts.sgCornerTopLeft !== "(card)" && facts.sgCornerTopLeft !== "sg-shell-canvas", `corner=${facts.sgCornerTopLeft}`);
      if (capture.screen === "product-kit") {
        note(`${label}: product /kit keeps the return action and the gallery inventory`, facts.hasKitExit && facts.hasGalleryTitle && facts.hasAllGroups && facts.hasStatusCounts, `exit=${facts.hasKitExit} title=${facts.hasGalleryTitle} groups=${facts.hasAllGroups} counts=${facts.hasStatusCounts}`);
      }
      if (capture.screen === "kit-preview") {
        note(`${label}: gallery title, six groups and dock counts`, facts.hasGalleryTitle && facts.hasAllGroups && facts.hasStatusCounts && facts.hasGalleryScroll, `title=${facts.hasGalleryTitle} groups=${facts.hasAllGroups} counts=${facts.hasStatusCounts} scroll=${facts.hasGalleryScroll}`);
      }
      if (capture.screen === "preview-default") {
        note(`${label}: review controls, own scroll and transparent review root`, facts.hasPreviewControls && facts.hasPreviewScroll && facts.previewRootBg === "rgba(0, 0, 0, 0)" && facts.previewControlsBg !== null && facts.previewControlsBg !== "rgba(0, 0, 0, 0)" && facts.previewCardBg !== null && facts.previewCardBg !== "rgba(0, 0, 0, 0)", `controls=${facts.hasPreviewControls} scroll=${facts.hasPreviewScroll} root=${facts.previewRootBg} controlsBg=${facts.previewControlsBg} cardBg=${facts.previewCardBg}`);
      }
      if (capture.screen === "preview-canvas") {
        note(`${label}: canvas root and viewport present inside the card`, facts.hasCanvasRoot && facts.hasCanvasViewport && !!facts.canvasRootRect && !!facts.sgCanvasRect && facts.canvasRootRect.x === facts.sgCanvasRect.x && facts.canvasRootRect.width === facts.sgCanvasRect.width, `root=${JSON.stringify(facts.canvasRootRect)} card=${JSON.stringify(facts.sgCanvasRect)}`);
      }
    } else {
      note(`${label}: classic AppShell has no chrome/canvas`, !facts.hasSgChrome && !facts.hasSgCanvas && facts.hasSgContent, `chrome=${facts.hasSgChrome} canvas=${facts.hasSgCanvas} content=${facts.hasSgContent}`);
    }
  }

  // 4. Light/dark differ on every paired capture; light brighter than dark.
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
  // Before (classic) differs from after (floating) on every paired capture.
  for (const capture of captures.filter((entry) => entry.phase === "after")) {
    const before = byKey.get(`before/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!before) { note(`pair ${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before exists`, false, "missing before"); continue; }
    note(`${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after differ`, before.sha256 !== capture.sha256, `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)}`);
  }

  // 5. Specials.
  {
    const afterSpecial = (id, viewport, theme, screen) => specials.find((entry) => entry.phase === "after" && entry.id === id && entry.viewport === viewport && entry.theme === theme && (screen === undefined || entry.screen === screen)) ?? null;
    const beforeSpecial = (id, viewport, theme) => specials.find((entry) => entry.phase === "before" && entry.id === id && entry.viewport === viewport && entry.theme === theme) ?? null;

    // Settings group press: the content area changes to the pressed group. The
    // capture presses the already-selected group ("模型与 Provider"); selected
    // state movement is verified in slice 2 web evidence
    // (evidence/2026-12-24-s2-settings-nav/report.json: ["模型与 Provider"] ->
    // ["外观与动画"]) and in the native test (selected:技能与插件, line 285).
    for (const theme of THEMES) {
      const home = afterSpecial("settings-home", "1440", theme);
      const press = afterSpecial("settings-navpress", "1440", theme);
      note(`after/settings-navpress/${theme}: the group press changes the settings content (selected-state movement verified in slice 2 web evidence + native settings test)`, !!home && !!press && home.facts.settingsText !== press.facts.settingsText && press.facts.hasSettingsCurrent && press.facts.secondaryLabels.includes("模型与 Provider"), `beforeText=${JSON.stringify(home?.facts.settingsText?.slice(0, 50))} afterText=${JSON.stringify(press?.facts.settingsText?.slice(0, 50))}`);
      const beforePress = beforeSpecial("settings-navpress", "1440", theme);
      const beforeHome = beforeSpecial("settings-home", "1440", theme);
      note(`before/settings-navpress/${theme}: classic layout also changes content`, !!beforePress && !!beforeHome && beforePress.facts.settingsText !== beforeHome.facts.settingsText, `changed=${!!beforePress && !!beforeHome && beforePress.facts.settingsText !== beforeHome.facts.settingsText}`);
      note(`after/settings-navpress/${theme}: press keeps the floating card`, !!press && press.facts.hasNativeCanvas && !!press.facts.canvasRect && press.facts.canvasRect.width === 1224, `card=${JSON.stringify(press?.facts.canvasRect)}`);
    }

    // Pane gate: after the toggle exists only at 1440/1280 (card gate 1018),
    // before it exists at 1440/1280/1100/1025 (window gate >1024).
    for (const viewport of ["1440", "1280", "1100", "1025", "1024"]) {
      for (const theme of THEMES) {
        const before = beforeSpecial("pane-gate", viewport, theme);
        const after = afterSpecial("pane-gate", viewport, theme);
        if (!before || !after) { note(`pane-gate/${viewport}/${theme}: captured`, false, "missing"); continue; }
        const afterShouldOpen = viewport === "1440" || viewport === "1280";
        const beforeShouldOpen = viewport !== "1024";
        note(`after/pane-gate/${viewport}/${theme}: card-content gate decides the pane`, after.facts.hasWorkspaceSidePane === afterShouldOpen && after.facts.hasHeaderSidePane === afterShouldOpen, `toggle=${after.facts.hasHeaderSidePane} pane=${after.facts.hasWorkspaceSidePane} card=${JSON.stringify(after.facts.canvasRect)}`);
        note(`before/pane-gate/${viewport}/${theme}: classic window gate (>1024) opens the pane`, before.facts.hasWorkspaceSidePane === beforeShouldOpen, `pane=${before.facts.hasWorkspaceSidePane} expected=${beforeShouldOpen}`);
      }
    }
    // Non-vacuous: the 1100/1025 rows differ between before and after.
    for (const viewport of ["1100", "1025"]) {
      const before = beforeSpecial("pane-gate", viewport, "light");
      const after = afterSpecial("pane-gate", viewport, "light");
      note(`pane-gate/${viewport}/light: before opens a pane the after card cannot hold`, !!before && !!after && before.facts.hasWorkspaceSidePane === true && after.facts.hasWorkspaceSidePane === false, `before=${before?.facts.hasWorkspaceSidePane} after=${after?.facts.hasWorkspaceSidePane}`);
    }
    // Restore/clamp: 1440 exact 300, 1280 clamped 286, stored 300 preserved.
    for (const theme of THEMES) {
      const at1440 = afterSpecial("pane-restore", "1440", theme);
      const at1280 = afterSpecial("pane-restore", "1280", theme);
      note(`after/pane-restore/1440/${theme}: stored 300 px restores exactly inside the 1224 card`, !!at1440 && at1440.facts.hasWorkspaceSidePane && at1440.facts.workspaceSidePaneRect?.width === 300 && at1440.facts.storedPaneWidth === "300" && at1440.facts.conversationViewportRect?.width === 626, `paneWidth=${at1440?.facts.workspaceSidePaneRect?.width} stored=${at1440?.facts.storedPaneWidth} conversation=${at1440?.facts.conversationViewportRect?.width}`);
      note(`after/pane-restore/1280/${theme}: stored 300 px clamps to 286 (480 px conversation floor) and storage keeps 300`, !!at1280 && at1280.facts.hasWorkspaceSidePane && at1280.facts.workspaceSidePaneRect?.width === 286 && at1280.facts.storedPaneWidth === "300" && at1280.facts.conversationViewportRect?.width === 480, `paneWidth=${at1280?.facts.workspaceSidePaneRect?.width} stored=${at1280?.facts.storedPaneWidth} conversation=${at1280?.facts.conversationViewportRect?.width}`);
      const open = afterSpecial("pane-autocollapse-open", "1280", theme);
      const closed = afterSpecial("pane-autocollapse-closed", "1100", theme);
      note(`after/pane-autocollapse/${theme}: pane open at 1280 closes at 1100 (<480 floor)`, !!open && !!closed && open.facts.hasWorkspaceSidePane && !closed.facts.hasWorkspaceSidePane, `open=${open?.facts.hasWorkspaceSidePane} closed=${closed?.facts.hasWorkspaceSidePane}`);
    }

    // Window-drag row: 5 viewports x 2 themes captured; both TitleBar panes at
    // >=768, the toolbar pane alone at 390; header controls reachable.
    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        const row = afterSpecial("window-drag", viewport.name, theme);
        if (!row) { note(`after/window-drag/${viewport.name}/${theme}: captured`, false, "missing"); continue; }
        const expected = viewport.name === "390" ? ["native-toolbar-bar"] : ["native-sidebar-bar", "native-toolbar-bar"];
        const ids = (row.facts.dragPanes ?? []).map((pane) => pane.testID).sort();
        note(`after/window-drag/${viewport.name}/${theme}: measured drag panes`, JSON.stringify(ids) === JSON.stringify(expected), `panes=${JSON.stringify(ids)} expected=${JSON.stringify(expected)}`);
        note(`after/window-drag/${viewport.name}/${theme}: TitleBar panes render in floating`, row.facts.hasNativeToolbar && (viewport.name === "390" ? row.facts.hasNativeMobileNav : row.facts.hasNativeSidebar) && row.facts.hasNativeCanvas, `toolbar=${row.facts.hasNativeToolbar} sidebar=${row.facts.hasNativeSidebar} mobile=${row.facts.hasNativeMobileNav} canvas=${row.facts.hasNativeCanvas}`);
        if (viewport.name !== "390") {
          note(`after/window-drag/${viewport.name}/${theme}: header controls rendered in the toolbar`, row.facts.headerNotifyPresent && row.facts.headerCommandPresent && row.facts.headerSoundPresent, `notify=${row.facts.headerNotifyPresent} command=${row.facts.headerCommandPresent} sound=${row.facts.headerSoundPresent}`);
        }
      }
    }
    // Header control press: the notifications panel opens and the card does not move.
    for (const viewport of ["768", "1024", "1280", "1440"]) {
      for (const theme of THEMES) {
        const press = afterSpecial("header-press-notifications", viewport, theme);
        if (!press) { note(`after/header-press/${viewport}/${theme}: captured`, false, "missing"); continue; }
        note(`after/header-press/${viewport}/${theme}: the notifications control resolves as a press (panel opens, no window drag)`, press.facts.hasNotificationsPanel === true && JSON.stringify(press.beforeFacts.canvasRect) === JSON.stringify(press.facts.canvasRect) && press.facts.hasNativeCanvas, `panel=${press.facts.hasNotificationsPanel} cardBefore=${JSON.stringify(press.beforeFacts.canvasRect)} cardAfter=${JSON.stringify(press.facts.canvasRect)}`);
      }
    }

    // Appearance toggle: chrome/card backgrounds switch and the 18 pt corners stay.
    for (const theme of ["dark", "light"]) {
      const toggle = afterSpecial("appearance-toggle", "1440", theme);
      if (!toggle) { note(`after/appearance-toggle/${theme}: captured`, false, "missing"); continue; }
      const from = toggle.beforeFacts;
      const to = toggle.facts;
      note(`after/appearance-toggle/${theme}: chrome and card switch with the toggle`, from.chromeBackground !== to.chromeBackground && from.canvasBackground !== to.canvasBackground && to.chromeBackground === to.canvasBackground, `chrome ${from.chromeBackground} -> ${to.chromeBackground}; card ${from.canvasBackground} -> ${to.canvasBackground}`);
      note(`after/appearance-toggle/${theme}: card keeps 18 pt corners after the switch`, (to.canvasRadius === "18px" || (to.canvasRound ?? "").includes("18px")), `radius=${to.canvasRadius} round=${to.canvasRound}`);
    }

    // Rail press on each kit host at 1440 and 390.
    for (const screen of KIT_SCREENS) {
      for (const viewport of ["1440", "390"]) {
        for (const theme of THEMES) {
          const press = afterSpecial(`${screen.id}-railpress`, viewport, theme, screen.id);
          if (!press) { note(`after/${screen.id}-railpress/${viewport}/${theme}: captured`, false, "missing"); continue; }
          const railMoved = JSON.stringify(press.beforeFacts.railButtons) !== JSON.stringify(press.facts.railButtons);
          const sectionMoved = press.beforeFacts.previewSectionText !== press.facts.previewSectionText || JSON.stringify(press.beforeFacts.previewEntryCards) !== JSON.stringify(press.facts.previewEntryCards);
          const groupsMoved = JSON.stringify(press.beforeFacts.canvasGroupJumps) !== JSON.stringify(press.facts.canvasGroupJumps);
          // On the phone (390) the AppShell is in drawer mode: the rail lives in
          // the drawer and closes after the press. The gallery hosts then scroll
          // the pressed group into view (initialScrollTop > 0 on a fresh page);
          // the preview hosts change their section/entry card or filter the
          // canvas groups. On desktop the rail row itself moves selection.
          const phoneScroll = press.facts.scrollEnd != null && (press.facts.scrollEnd.initialScrollTop ?? 0) > 0;
          const changed = viewport === "390"
            ? (screen.id === "product-kit" || screen.id === "kit-preview" ? phoneScroll : sectionMoved || groupsMoved) && press.facts.hasSgDrawer === false
            : railMoved || sectionMoved || groupsMoved;
          note(`after/${screen.id}-railpress/${viewport}/${theme}: rail press changes selection/content`, changed, `railMoved=${railMoved} sectionMoved=${sectionMoved} groupsMoved=${groupsMoved} phoneScroll=${phoneScroll} rail=${JSON.stringify(press.beforeFacts.railButtons)} -> ${JSON.stringify(press.facts.railButtons)} section=${press.beforeFacts.previewSectionText} -> ${press.facts.previewSectionText} groups=${JSON.stringify(press.beforeFacts.canvasGroupJumps)} -> ${JSON.stringify(press.facts.canvasGroupJumps)}`);
          note(`after/${screen.id}-railpress/${viewport}/${theme}: the AppShell keeps one floating card`, press.facts.hasSgChrome && press.facts.hasSgCanvas && press.facts.sgShellCount === 1, `chrome=${press.facts.hasSgChrome} canvas=${press.facts.hasSgCanvas}`);
        }
      }
    }
  }

  // 6. Every PNG on disk is hash-bound in report.json (matrix + specials +
  //    beforeShot + native shots).
  const nativeLog = nativeLogPath ? readFileSync(path.resolve(nativeLogPath), "utf8") : "";
  const nativeDir = path.join(outDir, "shots", "native");
  const nativeShots = existsSync(nativeDir)
    ? readdirSync(nativeDir).filter((entry) => entry.endsWith(".png")).sort().map((entry) => {
      const rel = `shots/native/${entry}`;
      const buf = readFileSync(path.join(nativeDir, entry));
      const png = decodePng(buf);
      return { file: rel, caption: entry.replace(/^native-floating-/, "").replace(/\.png$/, ""), sha256: sha256(buf), width: png.width, height: png.height, averageLuminance: Number(png.averageLuminance.toFixed(4)) };
    })
    : [];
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
    for (const shot of nativeShots) referenced.add(shot.file);
    const unbound = pngFiles.filter((file) => !referenced.has(file));
    const missing = [...referenced].filter((file) => !existsSync(path.join(outDir, file)));
    note("evidence PNGs: every shot on disk is hash-bound in report.json", unbound.length === 0 && missing.length === 0 && pngFiles.length === referenced.size, `pngs=${pngFiles.length} referenced=${referenced.size} unbound=${JSON.stringify(unbound.slice(0, 5))} missing=${JSON.stringify(missing.slice(0, 5))}`);
  }

  // 7. Static audit.
  const staticChecks = staticAudit();
  for (const [group, values] of Object.entries(staticChecks)) {
    const failed = Object.entries(values).filter(([, value]) => !value).map(([key]) => key);
    note(`static audit: ${group}`, failed.length === 0, failed.length ? failed.join(", ") : "all checks pass");
  }

  // 8. Changed-file coverage.
  const changedFiles = changedFilesAt(changedHead);
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : `0 uncovered (${changedFiles.length} changed files in ${diffBaseCommit.slice(0, 10)}..${changedHead.slice(0, 10)})`);
  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  // 9. Gate transcript (5.2) and logs binding.
  let gates = null;
  if (gatesPath) {
    const raw = JSON.parse(readFileSync(path.resolve(gatesPath), "utf8"));
    gates = raw.gates ?? raw;
    for (const gate of gates) note(`gate: ${gate.command}`, gate.pass === true, gate.summary);
  }
  let tui = null;
  if (tuiLogPath) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLine = (clean.match(/^.*?\b(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m) ?? [])[1] ?? "";
    const passed = /\b0 failed\b/.test(summaryLine) && summaryLine.length > 0;
    note("TUI suite: 0 failed", passed, summaryLine || "no summary line in log");
    tui = { command: "cd web && env -u KEEL_AGENT_URL nsh test --target tui", summary: summaryLine.trim(), passed };
  }
  let web = null;
  if (webLogPath) {
    const raw = readFileSync(path.resolve(webLogPath), "utf8");
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLines = [...clean.matchAll(/^\s*(✓|✗)\s+(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/gm)].map((match) => `${match[1]} ${match[2]}`);
    const passed = summaryLines.length > 0 && summaryLines.every((line) => line.startsWith("✓")) && summaryLines.every((line) => /\b0 failed\b/.test(line));
    note("WEB suites: 0 failed", passed, summaryLines.join(" | ") || "no summary line in log");
    web = { command: "cd web && env -u KEEL_AGENT_URL nsh test --target web src/screens/conversation.web.test.tsx src/screens/workspace-s2c.web.test.tsx src/screens/settings-nav-floating.web.test.tsx src/screens/board/board.web.test.tsx src/screens/settings-models.web.test.tsx", summary: summaryLines.join(" | "), passed };
  }

  // 10. Native section (5.3): parse the macOS run log and bind the shots.
  let native = null;
  if (nativeLogPath) {
    const clean = nativeLog.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryMatch = clean.match(/^\s*(✓|✗)\s+(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m);
    const summary = summaryMatch ? summaryMatch[2].trim() : "no summary line";
    const passed = !!summaryMatch && summaryMatch[1] === "✓" && /\b0 failed\b/.test(summary) && /native-floating\.test\.tsx/.test(clean);
    const geometryLine = (clean.match(/^native floating card geometry: (.+)$/m) ?? [])[1] ?? "";
    const dragLine = (clean.match(/^native window-drag rows: (.+)$/m) ?? [])[1] ?? "";
    const passedCases = [...clean.matchAll(/^✓ Src\/screens\/native-floating\.test\.tsx › (.+?) \(([\d.]+(?:m[\d.]+)?s)\)$/gm)].map((m) => ({ name: m[1], time: m[2] }));
    native = {
      target: "macos",
      command: "cd web && KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-floating.test.tsx",
      nsh: "0.11.0 (02c8f4f)",
      summary,
      passed,
      passedCases,
      cardGeometry: geometryLine,
      windowDragRows: dragLine,
      shots: nativeShots,
    };
    note("native macOS floating check: 3/3 passed", passed && passedCases.length === 3, `${summary}${geometryLine ? `; card ${geometryLine}` : ""}`);
    note("native macOS window-drag row captured at 5 viewports", (dragLine.split(" | ").filter(Boolean).length === 9), dragLine || "missing");
  }

  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    visualBaselineCommit,
    matrix: { viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`), themes: THEMES, locales: LOCALES.map((l) => l.id), screens: [...PRODUCT_SCREENS.map((s) => s.id), ...KIT_SCREENS.map((s) => s.id)] },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
    assertions,
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);

  const residuals = {
    baseBinding: `Evidence binding: PR base ref 75ffd9a49 (origin/main at the time this branch was rebased)..code ${codeCommitFull.slice(0, 10)} (coverage diff ${diffBaseCommit.slice(0, 10)}..${changedHead.slice(0, 10)}) — this accurately reflects the branch's 5-file diff. The PR's current base ref is 4291294cb (main advanced by #631, composer AI Elements slice B, after the branch commits); the after build predates #631's product changes, and the PR's merged tree (75ffd9a49 + #631 + this branch) is green on CI. Visual baseline (before build) = ${visualBaselineCommit.slice(0, 10)} (the change's recorded baseline, classic layout, sg-v2.2.0 + nsh 0.10.1); after build = ${codeCommitFull.slice(0, 10)} (floating, sg-v2.4.2 + nsh 0.11.0).`,
    measuredGeometry: {
      product: "NativeShell floatingCanvas card (chrome owns material; card inset 12 desktop, 8 compact <960 px): 1440 x=204 y=56 w=1224 h=832; 1280 x=204 y=56 w=1064 h=832; 1024 x=204 y=56 w=808 h=832; 768 x=200 y=52 w=560 h=840; 390 x=8 y=52 w=374 h=784; 18 pt corners, overflow clip, no outer shell scroll, no spills, no panels.",
      kit: "AppShell floatingCanvas card: 1440/1280/1024 x=244 y=56 w=1184/1024/768 h=832; 768 x=72 y=52 w=688 h=840; 390 x=8 y=52 w=374 h=784; 18 pt corners, corner hit outside the card, no spills, no panels.",
      panePolicy: "Card-content gate (>= resolved list + 480 reading floor + 240 pane floor + 2 separators = 1018 px at the 296 list): toggle/pane at 1440/1280, hidden at 1100/1025/1024/768/390; 1440 restore 300 px exact (conversation 626), 1280 clamp 286 (conversation 480, stored 300 kept); auto-collapse 1280 -> 1100.",
    },
    windowDrag: {
      row: "special window-drag across 1440/1280/1024/768/390 x light/dark: the TitleBar panes render in floating (sidebar+toolbar at >=768, toolbar at 390), the chrome layer is pointer-inert, and the header controls render in the toolbar at >=768 and resolve as presses (notifications panel opens, card rect unchanged).",
      staticAudit: staticChecks.windowDrag,
      native: "#603 closed (fixed upstream sg-v2.3.0, base now sg-v2.4.2): the native macOS run re-checks it live — native-floating.test.tsx passes on the macOS target; both TitleBar panes zoom/restore the window on double-press at all 5 viewports, non-drag content does not zoom, and headerMeta/headerActions controls resolve as presses: notifications and command are pressed twice each (4 panel opens, `panels.length === 4`), sound is pressed once (menu opens), model picker, share and side pane are pressed once each; header controls keep the window at `mode:normal` after their presses (asserted in the window-drag test for notifications/command/sound; headerActions presses are not followed by a zoom assertion). At 390 only notifications-hidden (`headerActions:false`) is asserted.",
    },
    nativeHosts: {
      macos: { status: "CAPTURED", reason: "web/src/screens/native-floating.test.tsx on `nsh test --target macos` (KEEL_AGENT_URL contract) + packaged Keel.app (arm64, adhoc) built and launched/terminated cleanly; log and shots in report.json native + shots/native.", note: "The dev host draws the app in process (window server picture blank, nsh warning); geometry/style facts are read from the live AppKit layout/style APIs." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner. Mica/windowBackdrop is out of scope; nativeGlass={false} opaque fallback is the verified path. No Mica claim." },
    },
    defects: [
      {
        id: "P2-s5-01",
        severity: "P2",
        kind: "test-literal (not a product defect)",
        file: "web/src/screens/board/board.web.test.tsx:205 (390 claimed copy-link case)",
        finding: "Slice 1's floating card at 390 narrows page content from 366 to 350 px (card 374 - inset 8x2); the task card wraps taller (376 vs 361 px) and the fixed single `scroll(\"id:board-task-scroll\", 40)` leaves copy-link at y=556..600 against a scroll viewport bottom at 593 (clipped by 7 px). Traced to slice 1 (5a7cf9c15) and head (41e55b8ae); base 4b2d5efc passes with both nsh 0.10.1 and 0.11.0. CI Linux passed because font metrics differ. The row is reachable: scroll(80) makes clipped=false.",
        correction: "Earlier wording called this a pre-existing 390 bleed relative to 8d1056988, which already contained slice 1; the true pre-slice baseline 4b2d5efc passes. Recorded as a slice-1 390 literal gap, not pre-existing.",
        fix: "Test-only: bounded scroll-until-visible loop (max 6 steps of 40 pt) until the row is unclipped and inside the scroll viewport; all geometry and accessibility assertions kept and still able to fail. No product code change.",
        verification: "cd web && env -u KEEL_AGENT_URL nsh test --target web src/screens/board/board.web.test.tsx -> 15/15 passed on macOS head.",
      },
    ],
    knownLimitations: [
      `Matrix: 5 viewports x 2 themes x product screens (workspace-sessions, workspace-chat, workspace-chat-pane, workspace-chat-request, settings-home, settings-models; zh+en) + kit hosts (product-kit zh+en; kit-preview, preview-default, preview-canvas zh) = ${captures.length} captures (${captures.length / 2} before/after pairs). Specials: settings press, pane gate/restore/autocollapse, window-drag, header press, appearance toggle, kit rail press = ${specials.length}.`,
      `Before/after are real packaged builds: before = visual baseline ${visualBaselineCommit.slice(0, 10)} (product + kit packages, sg-v2.2.0, nsh 0.10.1), after = final slice head ${codeCommitFull.slice(0, 10)} (product + kit packages, sg-v2.4.2, nsh 0.11.0). Non-vacuous: before carries the classic layout (no chrome/canvas), so the after-specific floating predicates (chrome/canvas/content presence, card geometry, 18 pt corner radius, clip, no spills, no panels) fail on the before facts; the pane-gate row differs at 1100/1025 (classic window gate opens a pane the card hides).`,
      "Every PNG under shots/ (matrix + specials + beforeShot + shots/native) is hash-bound in report.json; the assertion 'evidence PNGs: every shot on disk is hash-bound' enforces disk count == referenced count.",
      "Build directories were not retained after capture: the package hashes recorded under builds (before product 0e0ff699…, after product 5f818099…, before kit 6df78a5e…, after kit 76ca579c…) cannot be independently re-hashed from this repo now — recorded verification limit for reviewers.",
      "S5 matrix scope: the final-state matrix re-captures workspace (list/conversation/pane/stored request), settings home/models, /kit and preview default/canvas; plugins, board, teams, records and identity are not re-captured in S5 (they are covered by slices 1–2 and the TUI/web suites).",
      "Inherited residuals (from earlier slices, unchanged by S5): slice-1 provider surfaces (image/realtime/speech) and books/plugins pages are not in the slice-1 capture matrix — covered by surfaces/roots tests (surfaces/roots.tui.test.tsx, open-intelligent.tui.test.tsx, bots-teams.tui.test.tsx, workspace-s2c.web.test.tsx) and static audit (see evidence/2026-12-23-s1-floating-shell/report.json); slice-3 terminal-grid separator deviation (PANE_SEPARATOR_LAYOUT_PX = 1 web vs 8 px native splitter, design.md §8.1); slice-4 canvas status hint row draws under the AppShell dock in both phases (pre-existing, design.md §8.8); TUI full-suite provenance below.",
      "TUI provenance: the full TUI run (1579 tests: 1564 passed, 0 failed, 15 skipped) ran at pre-rebase head 651ea1cdc; the rebased targeted rerun of board.web + native-floating (15 passed, 0 failed, 3 skipped) is recorded here as text only — no separate log file. The changed test files' tree blobs are identical at 651ea1cdc and cd348553b (native-floating a43b5ecbc505, board.web 13f3318c590), and #630-only main CI run 51581203126 is green, so the full-suite provenance covers the rebased diff; the absent targeted log is a recorded verification limit.",
      "No sg style override; no sg pin bump; no theme token change; no nsh.json/nsh.lock change; no product route screen change (only a test-only fix in board.web.test.tsx + the new native test + docs + evidence).",
      "The change is not merged; independent A/B/C review returned MERGE (P0/P1 = 0) with P2/P3 accuracy/hygiene findings fixed in the docs/evidence follow-up commit; 5.4 + 审查门禁 remain unchecked for the parent to tick after delta confirmation.",
      "Windows native/Mica not captured (DOCUMENTED_NOT_CAPTURED); macOS native captured; iOS/Android not applicable to the product shell's desktop floating checks.",
    ],
  };

  const review = {
    status: "INDEPENDENT A/B/C REVIEW RETURNED MERGE (P0/P1 = 0) with P2-s5-02/03/04 + 8 P3 accuracy/hygiene findings, all fixed in the follow-up docs/evidence commit; 5.4 + 审查门禁 remain UNCHECKED for the parent to tick after delta confirmation",
    sections: {
      A: { name: "security / red-team", scope: ["no sg style override", "no extra import door", "no permission/route regression", "no secret/leak in config", "solid-glass-imports + sg-no-style-override"], evidence: ["report.json staticAudit.boundary", "report.json staticAudit.pageSurfaceAudit.noSgRestyle", "report.json gates (solid-glass-imports, sg-no-style-override, kit-disposition, preview-boundary, check-citations)", "coverage.json exemptions (no product route/config file changed)"], verdict: null },
      B: { name: "functional / linkage", scope: ["workspace/settings/plugins/board/teams/records/identity + /kit + preview press -> state change -> UI reflects", "settings secondary nav press", "right pane toggle/drag/restore/policy", "five states", "no horizontal overflow", "theme toggle", "header control presses"], evidence: ["report.json assertions *settings-navpress*, *pane-gate*, *pane-restore*, *pane-autocollapse*, *header-press-notifications*, *appearance-toggle*, *railpress*", "report.json native", "web/tui gate transcript", "report.html"], verdict: null },
      C: { name: "visual / device", scope: ["390/768/1024/1280/1440 light/dark before/after", "contrast AA — pointer: slice 2 web evidence (evidence/2026-12-24-s2-settings-nav/report.json: 36 `clears AA` assertions, ratios 5.44–18.62, light title 15.56 / desc 5.44, dark 18.62 / 7.80); S5 asserts not contrast AA itself", "card corners/inset", "no overflow", "dock clearance — pointer: slice 4 evidence (evidence/2026-12-24-s4-gallery-preview/report.json.dockClearance: kit-gallery-scroll reserves 74 pt and preview-review-scroll 66 pt, last block 20+ pt above ramp top, 30+ pt above dock top at every width); S5 asserts not dock clearance itself", "workspace surface colors before/after (facts: sidebar fill rgba(245, 247, 250, 0.44) identical; main transparent; content/conversation panel rgb(228, 230, 235) before -> transparent after)", "UNCOVERED=0"], evidence: ["report.html before/after matrix + shots/", "report.json captures/specials facts", "coverage.json + s3-evidence-template --check PASS", "shot hashes and PNG bounds in report.json"], verdict: null },
    },
    defectTable: {
      P0: { count: 0, commits: [], exemption: "" },
      P1: { count: 0, commits: [], exemption: "" },
      P2: { count: 1, items: [{ id: "P2-s5-01", file: "web/src/screens/board/board.web.test.tsx:205", description: "slice-1 390 card narrowing left a fixed 40 pt scroll short by 7 px; test-only bounded scroll fix", commit: "26858eaef (test-only commit in this PR)", destination: "closed in this PR (5.2 green on macOS) — not a product defect" }], exemption: "" },
    },
    reviewDelta: [
      { id: "P2-s5-02", severity: "P2", kind: "PR body accuracy/hygiene", finding: "PR body `Refs #602 (no \"Closes\"; ... closes #602 ...)` contained the substring `closes #602`, so GitHub registered a closing reference to #602.", status: "fixed in this follow-up docs/evidence commit: PR body reworded to avoid any close/fix/resolve + #602 substring; verified closingIssuesReferences empty" },
      { id: "P2-s5-03", severity: "P2", kind: "evidence overclaim", finding: "Native press claims said notifications/command/sound were pressed twice each and all six controls opened panels twice without zooming; the test presses notifications + command twice each (panels.length === 4), sound once, model picker/share/side pane once each, and asserts mode:normal only for the header controls in the window-drag test.", status: "fixed in this follow-up docs/evidence commit: PR body, tasks.md, design.md, report.json residuals.windowDrag.native and the native test comments now match the test exactly" },
      { id: "P2-s5-04", severity: "P2", kind: "assertion-name overclaim", finding: "`after/settings-navpress/*` was named 'changes the settings content and selected state' but the predicate only checks the content text + hasSettingsCurrent + all six labels; the capture presses the already-selected group.", status: "fixed in this follow-up docs/evidence commit: assertion renamed to content change with pointers to slice-2 web evidence (selected [\"模型与 Provider\"] -> [\"外观与动画\"]) and native test (selected:技能与插件); noted in design.md §8.10" },
      { id: "P3-s5-01..08", severity: "P3", kind: "stale numbers/citations/residuals/verification limits", finding: "shards proof 205 (a=67) -> 206 (a=68); fix commit 041e437fc -> 26858eaef; PR diff +427/-5 -> +428/-5; capture usage header base 41e55b8ae -> 75ffd9a49; tasks.md README citation; base ref 4291294cb (#631); inherited residuals; TUI provenance; non-vacuity wording; C-scope pointers; non-retained build hashes note; native/settings comment accuracy.", status: "fixed in this follow-up docs/evidence commit; report.json/html/coverage.json regenerated via recompute (no rebuilds)" },
    ],
    notes: "Verdicts stay null and 5.4 + 审查门禁 stay unchecked until the parent ticks them after confirming the delta; P0/P1 zero is the independent review's claim, recorded here from the review result (MERGE), not self-asserted. defectTable counts the code/test defect P2-s5-01; the review-delta accuracy/hygiene findings are listed under reviewDelta and fixed in the follow-up commit.",
  };

  const report = {
    change: "keel-floating-canvas-adoption",
    slice: "S5 — final state evidence, gates, native check, review package (#602)",
    ownerRule: `Owner 2026-12-23 as-is direction; pinned sg-v2.4.2 (8a4b6b5f, nsh 0.11.0) at head; visual baseline 4b2d5efc was pinned sg-v2.2.0 (731782b0, nsh 0.10.1). No Keel style overrides on sg components.`,
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    visualBaselineCommit,
    diffBaseCommit,
    coverageHead: changedHead,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "UNCOVERED follows the visual-audit rule: every changed file has a before/after pair or a typed exemption (type 1 test/tool/config/docs); evidence outputs are excluded. S5 is evidence + tests + docs only, so all changed files are typed exemptions and the matrix itself is the end-to-end visual audit of the final state.",
    residuals,
    review,
    gates,
    tui,
    web,
    native,
    staticAudit: staticChecks,
    assertions,
    summary: {
      captures: captures.length,
      specials: specials.length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
      changedFiles: changedFiles.length,
      gatesFailed: (gates ?? []).filter((gate) => !gate.pass).length,
    },
    changedFiles,
    captures,
    specials,
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  if (tui) writeFileSync(path.join(outDir, "tui.txt"), `${tui.command}\n${tui.summary}\nexit=${tui.passed ? "0" : "1"}\n`);
  if (web) writeFileSync(path.join(outDir, "web.txt"), `${web.command}\n${web.summary}\nexit=${web.passed ? "0" : "1"}\n`);
  if (native) writeFileSync(path.join(outDir, "native.txt"), `${native.command}\n${native.summary}\ncard geometry: ${native.cardGeometry}\nwindow-drag rows: ${native.windowDragRows}\nexit=${native.passed ? "0" : "1"}\n`);
  if (report.summary.failed > 0 || uncovered.length > 0 || dirtyAtCapture.length > 0 || report.summary.gatesFailed > 0) {
    const failedNames = assertions.filter((entry) => !entry.pass).map((entry) => entry.name).slice(0, 12);
    console.error(`evidence: ${report.summary.failed} assertion(s) failed, ${uncovered.length} uncovered, ${dirtyAtCapture.length} dirty, ${report.summary.gatesFailed} gates failed; first=${JSON.stringify(failedNames)}; see report.json`);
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
