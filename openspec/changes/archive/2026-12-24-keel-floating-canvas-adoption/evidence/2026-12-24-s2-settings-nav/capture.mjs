#!/usr/bin/env node
// Script-generated evidence for keel-floating-canvas-adoption slice S2 (#602):
// settings secondary nav inside the floating card (verification-only slice).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = PR base (origin/main 5a7cf9c15, slice 1 merged)
//   after  = this slice's head (tests + CI harness + shard declaration + tasks;
//            product source is identical, so both packages are byte-identical —
//            recorded and asserted below)
//
// Matrix: 390/768/1024/1280/1440 x light/dark x zh/en for settings-home and
// settings-models (one section). Specials: for each viewport x theme, the
// settings home is captured before and after a press on the appearance group
// (secondary-nav row on 768+, in-content group card on 390/768 phone band):
// the content text must differ, the selected row must move (models ->
// appearance), and the selected row must carry the glass-state fill while
// plain rows carry none. Contrast is computed from measured computed colours
// (WCAG AA 4.5 on the card face).
//
// Changed-file coverage binds to THIS PR's real diff (`--base-commit..--code-commit`);
// the evidence directory's own outputs are excluded from that range. Because
// this slice changes no product pixels, every changed file is a typed
// exemption (test/CI/manifest/tasks/evidence generator) and UNCOVERED=0.
//
// Usage:
//   node openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s2-settings-nav/capture.mjs \
//     --before /private/tmp/keel-602-s2-builds/before-product/Keel \
//     --after  /private/tmp/keel-602-s2-builds/after-product/Keel \
//     --base-commit 5a7cf9c15 --diff-base 5a7cf9c15 --code-commit <HEAD> \
//     --tui-log <log from settings-ia.tui.test.tsx> \
//     --web-log <log from settings-nav-floating.web.test.tsx> \
//     --out openspec/changes/keel-floating-canvas-adoption/evidence/2026-12-24-s2-settings-nav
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
  "before-product": path.resolve(arg("before", "/private/tmp/keel-602-s2-builds/before-product/Keel")),
  "after-product": path.resolve(arg("after", "/private/tmp/keel-602-s2-builds/after-product/Keel")),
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
  const chrome = q('[data-testid="native-chrome"]');
  const cardStyle = card ? getComputedStyle(card) : null;
  const chromeStyle = chrome ? getComputedStyle(chrome) : null;
  const styleOf = (selector) => { const el = q(selector); return el ? getComputedStyle(el) : null; };
  // Resolve any CSS colour (rgb/oklch/hex) to an [r,g,b,a] tuple through a
  // 1x1 canvas so the harness can compute WCAG contrast on measured values.
  const canvas = document.createElement('canvas'); canvas.width = 1; canvas.height = 1;
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  const rgba = (css) => {
    if (!css) return null;
    ctx.clearRect(0, 0, 1, 1);
    ctx.fillStyle = css; ctx.fillRect(0, 0, 1, 1);
    const d = ctx.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3]];
  };
  // A text node's resolved colour, addressed by its own text inside a scope.
  const inkOf = (scopeSel, text) => {
    const scope = q(scopeSel);
    if (!scope) return null;
    // Wrapping can split a sentence across lines; match on the element's own
    // text prefix and take the deepest match.
    let best = null;
    for (const el of scope.querySelectorAll('*')) {
      const own = [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').replace(/\s+/g, '');
      const key = text.replace(/\s+/g, '').slice(0, 10);
      if (own && own.startsWith(key)) best = el;
    }
    if (!best) return null;
    const cs = getComputedStyle(best);
    return { css: cs.color, rgba: rgba(cs.color), fontSize: parseFloat(cs.fontSize), text: best.textContent.slice(0, 40) };
  };
  const rowOf = (label) => qa('[data-testid="native-secondary-nav"] [role="button"]').find((el) => el.getAttribute('aria-label') === label) || null;
  const navRows = qa('[data-testid="native-secondary-nav"] [role="button"]').map((el) => {
    const cs = getComputedStyle(el);
    // The row's title ink: the first span-like text inside the row.
    const textEl = [...el.querySelectorAll('*')].find((child) => [...child.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim().length > 0)) || null;
    return {
      label: el.getAttribute('aria-label'),
      selected: el.getAttribute('aria-selected') === 'true',
      bg: cs.backgroundColor,
      bgRgba: rgba(cs.backgroundColor),
      ink: textEl ? getComputedStyle(textEl).color : null,
      inkRgba: textEl ? rgba(getComputedStyle(textEl).color) : null,
    };
  });
  // Which descendants scroll inside the card (the single-inner-scroll proof).
  const scrollersIn = (root) => qa(root + ' *').filter((el) => {
    const cs = getComputedStyle(el);
    return /(auto|scroll)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 1;
  }).map((el) => el.getAttribute('data-testid') || el.className.split(' ').slice(0, 2).join('.'));
  // Any descendant of the canvas that exceeds the card's horizontal edges.
  let spills = [];
  if (card) {
    const cr = card.getBoundingClientRect();
    spills = qa('[data-testid="native-canvas"] *').filter((el) => {
      const r = el.getBoundingClientRect();
      return r.width > 0 && (r.left < cr.left - 1 || r.right > cr.right + 1);
    }).map((el) => (el.getAttribute('data-testid') || el.className) + ':' + Math.round(el.getBoundingClientRect().left) + '+' + Math.round(el.getBoundingClientRect().width)).slice(0, 12);
  }
  const content = q('[data-testid="settings-content"]');
  const contentStyle = content ? getComputedStyle(content) : null;
  const selRow = navRows.find((row) => row.selected) || null;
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
    hasNativeSidebar: !!q('[data-testid="native-sidebar"]'),
    hasNativeToolbar: !!q('[data-testid="native-toolbar"]'),
    hasNativeMobileNav: !!q('[data-testid="native-mobile-nav"]'),
    hasNativeSecondary: !!q('[data-testid="native-secondary-nav"]'),
    hasPanelRight: !!q('[data-testid="native-panel-right"]'),
    hasPanelBottom: !!q('[data-testid="native-panel-bottom"]'),
    canvasRect: rect('[data-testid="native-canvas"]'),
    chromeRect: rect('[data-testid="native-chrome"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    toolbarRect: rect('[data-testid="native-toolbar"]'),
    sidebarRect: rect('[data-testid="native-sidebar"]'),
    contentRect: rect('[data-testid="native-content"]'),
    canvasRadius: cardStyle ? cardStyle.borderRadius : null,
    canvasRound: cardStyle ? cardStyle.getPropertyValue("--nsh-round").trim() : null,
    canvasCornerShape: cardStyle ? cardStyle.getPropertyValue("corner-shape") : null,
    canvasOverflow: cardStyle ? cardStyle.overflow : null,
    canvasBackground: cardStyle ? cardStyle.backgroundColor : null,
    canvasBackgroundImage: cardStyle ? cardStyle.backgroundImage : null,
    cardBgRgba: rgba(cardStyle ? cardStyle.backgroundColor : null),
    chromeBackground: chromeStyle ? chromeStyle.backgroundColor : null,
    toolbarBackground: q('[data-testid="native-toolbar"]') ? getComputedStyle(q('[data-testid="native-toolbar"]')).backgroundColor : null,
    // settings
    hasSettingsPage: !!q('[data-testid="settings-page"]'),
    hasSettingsHome: !!q('[data-testid="settings-home"]'),
    hasSettingsContent: !!content,
    hasSettingsCurrent: !!q('[data-testid="settings-current"]'),
    hasSettingsBody: !!q('[data-testid="settings-section-body"]'),
    hasSettingsBreadcrumb: !!q('[data-testid="settings-breadcrumb"]'),
    hasSettingsTabs: !!q('[data-testid="settings-section-tabs"]'),
    hasSettingsAppearance: !!q('[data-testid="settings-appearance"]'),
    hasSettingsGeneral: !!q('[data-testid="settings-general"]'),
    hasSettingsBackSection: !!q('[data-testid="settings-back-section"]'),
    hasSettingsBackWorkspace: !!q('[data-testid="settings-back-workspace"]'),
    settingsText: (q('[data-testid="settings-content"]')?.innerText || "").replace(/\s+/g, " ").slice(0, 600),
    settingsFullTextLength: (q('[data-testid="settings-content"]')?.innerText || "").length,
    secondaryLabels: qa('[data-testid="native-secondary-nav"] [role="button"]').map((el) => el.getAttribute('aria-label')).filter(Boolean),
    secondaryState: qa('[data-testid="native-secondary-nav"] [role="button"]').map((el) => ({ label: el.getAttribute("aria-label"), selected: el.getAttribute("aria-selected") === "true" })),
    selectedLabels: navRows.filter((row) => row.selected).map((row) => row.label),
    navRows,
    navRole: q('[data-testid="native-secondary-nav"]')?.getAttribute('role') ?? null,
    secondaryRect: rect('[data-testid="native-secondary-nav"]'),
    secondaryScrollRect: rect('[data-testid="native-secondary-nav-scroll"]'),
    settingsContentRect: rect('[data-testid="settings-content"]'),
    settingsPageRect: rect('[data-testid="settings-page"]'),
    settingsHomeRect: rect('[data-testid="settings-home"]'),
    settingsBreadcrumbRect: rect('[data-testid="settings-breadcrumb"]'),
    settingsTabsRect: rect('[data-testid="settings-section-tabs"]'),
    settingsBodyRect: rect('[data-testid="settings-section-body"]'),
    settingsAppearanceRect: rect('[data-testid="settings-appearance"]'),
    settingsGeneralRect: rect('[data-testid="settings-general"]'),
    settingsBackSectionRect: rect('[data-testid="settings-back-section"]'),
    homeGroupRects: Object.fromEntries(["account","models","skills","team","appearance","deployment"].map((g) => [g, rect('[data-testid="settings-group-' + g + '"]')])),
    // surfaces
    settingsPageBg: styleOf('[data-testid="settings-page"]')?.backgroundColor ?? null,
    settingsPageBgRgba: rgba(styleOf('[data-testid="settings-page"]')?.backgroundColor ?? null),
    settingsContentBg: contentStyle?.backgroundColor ?? null,
    settingsContentBgRgba: rgba(contentStyle?.backgroundColor ?? null),
    secondaryBg: styleOf('[data-testid="native-secondary-nav"]')?.backgroundColor ?? null,
    secondaryBgRgba: rgba(styleOf('[data-testid="native-secondary-nav"]')?.backgroundColor ?? null),
    contentOverflowY: contentStyle?.overflowY ?? null,
    contentScrollHeight: content ? content.scrollHeight : null,
    contentClientHeight: content ? content.clientHeight : null,
    contentScrollWidth: content ? content.scrollWidth : null,
    contentClientWidth: content ? content.clientWidth : null,
    contentScrolls: content ? content.scrollHeight > content.clientHeight + 1 : false,
    scrollersInContent: scrollersIn('[data-testid="native-content"]'),
    scrollersInCanvas: scrollersIn('[data-testid="native-canvas"]'),
    spills,
    // inks measured on the settings page for WCAG AA
    homeTitleInk: inkOf('[data-testid="settings-home"]', "账号与安全"),
    homeDescInk: inkOf('[data-testid="settings-home"]', "当前登录的账号，以及这台部署持有的密钥。"),
    bodyTitleInk: inkOf('[data-testid="settings-content"]', "外观"),
    crumbs: (q('[data-testid="settings-breadcrumb"]')?.innerText || "").replace(/\s+/g, " ").trim(),
    // stored state
    storedSection: (() => { try { return localStorage.getItem("zcode-settings-last-section"); } catch { return null; } })(),
    storedAppearance: (() => { try { return localStorage.getItem("keel:appearance"); } catch { return null; } })(),
    bodyText: (document.body.innerText || "").slice(0, 600),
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

// Settings screens: home and one section (models = 模型接入). The section is
// opened through the shell's own settings door, then the secondary row (or the
// content group card on the phone) opens its default section.
const SCREENS = [
  { id: "settings-home", path: "/settings?fixture=1", wait: '[data-testid="settings-home"]' },
  { id: "settings-models", path: "/settings?fixture=1", wait: '[data-testid="settings-current"]', prepare: "open-models" },
];

async function openSettingsHome(chrome, baseUrl, viewport, theme, locale) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.setLocale(locale);
  await chrome.navigateWithStorage(`${baseUrl}${"/settings?fixture=1"}`, theme, {});
  await waitSelector(chrome, '[data-testid="settings-page"]');
  if (!(await chrome.evaluate(`!!document.querySelector('[data-testid="settings-home"]')`))) {
    const back = await chrome.evaluate(`!!document.querySelector('[data-testid="settings-home-button"]')`);
    if (back) await chrome.clickSelector('[data-testid="settings-home-button"]');
    else await chrome.clickSelector('[data-testid="settings-back-section"]');
    await waitSelector(chrome, '[data-testid="settings-home"]');
  }
  await chrome.wait("document.fonts.status === 'loaded'");
  await pause(250);
}

const ROW_LABELS = {
  zh: { account: "账号与安全", models: "模型与 Provider", skills: "技能与插件", team: "团队与权限", appearance: "外观与动画", deployment: "部署与诊断" },
  en: { account: "Account & security", models: "Models & providers", skills: "Skills & plugins", team: "Team & access", appearance: "Appearance & motion", deployment: "Deployment & diagnostics" },
};

async function captureMatrix(chrome, phase, baseUrl, buildId) {
  for (const screen of SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    for (const viewport of VIEWPORTS) {
      if (onlyViewport && viewport.name !== onlyViewport) continue;
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          await openSettingsHome(chrome, baseUrl, viewport, theme, locale);
          if (screen.prepare === "open-models") {
            if (viewport.width <= 767) {
              await chrome.clickSelector('[data-testid="settings-group-models"]');
              await waitSelector(chrome, '[data-testid="settings-current"]');
            } else {
              await chrome.clickText('[data-testid="native-secondary-nav"]', ROW_LABELS[locale.id].models);
              await waitSelector(chrome, '[data-testid="settings-current"]');
            }
            await pause(450);
          }
          await waitSelector(chrome, screen.wait);
          await chrome.wait("document.fonts.status === 'loaded'");
          await pause(200);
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

// ---- specials: secondary-nav press interaction at every viewport --------

async function captureSpecials(chrome, phase, phaseBuilds) {
  const baseUrl = `http://127.0.0.1:${phaseBuilds[`${phase}-product`].port}`;

  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      const locale = LOCALES[0];
      await openSettingsHome(chrome, baseUrl, viewport, theme, locale);
      const before = await chrome.evaluate(FACTS);
      const beforeFile = path.join(outDir, "shots", phase, "special", `settings-press-before-${viewport.name}-${theme}.png`);
      const beforeBuf = await chrome.screenshot(beforeFile);
      specials.push(recordShot({ phase, id: "settings-press-before", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, beforeFile), facts: before }, beforeBuf, decodePng(beforeBuf)));

      if (viewport.width <= 767) {
        // Phone band: the secondary column is hidden; the in-content group
        // card is the group navigation and pressing it opens the group's
        // first section.
        await chrome.clickSelector('[data-testid="settings-group-appearance"]');
        await waitSelector(chrome, '[data-testid="settings-appearance"]');
      } else {
        // Desktop/tablet: press the secondary-nav group row inside the card.
        await chrome.clickText('[data-testid="native-secondary-nav"]', ROW_LABELS.zh.appearance);
        await waitSelector(chrome, '[data-testid="settings-appearance"]');
      }
      await pause(650);
      const after = await chrome.evaluate(FACTS);
      const afterFile = path.join(outDir, "shots", phase, "special", `settings-press-after-${viewport.name}-${theme}.png`);
      const afterBuf = await chrome.screenshot(afterFile);
      specials.push(recordShot({ phase, id: "settings-press-after", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, afterFile), facts: after }, afterBuf, decodePng(afterBuf)));

      if (phase === "after") {
        const label = `after/press/${viewport.name}/${theme}`;
        // The press changes the settings content (non-vacuous text diff).
        note(`${label}: pressing the appearance group changes the settings content`, before.settingsText !== after.settingsText && after.hasSettingsAppearance && !after.hasSettingsHome && !after.settingsText.includes("当前登录的账号，以及这台部署持有的密钥。"), `beforeLen=${before.settingsText.length} afterLen=${after.settingsText.length} appearance=${after.hasSettingsAppearance}`);
        if (viewport.width <= 767) {
          note(`${label}: phone press uses the in-content group card, column stays hidden`, before.hasNativeSecondary === false && after.hasNativeSecondary === false && before.hasNativeMobileNav && after.hasNativeMobileNav, `beforeSecondary=${before.hasNativeSecondary} afterSecondary=${after.hasNativeSecondary}`);
          note(`${label}: phone group press moves to the section with tabs and back inside the card`, after.hasSettingsTabs && after.hasSettingsBackSection && after.canvasRect && after.settingsBodyRect && after.settingsBodyRect.x >= after.canvasRect.x && after.settingsBodyRect.x + after.settingsBodyRect.width <= after.canvasRect.x + after.canvasRect.width + 1, `tabs=${after.hasSettingsTabs} back=${after.hasSettingsBackSection} body=${JSON.stringify(after.settingsBodyRect)} card=${JSON.stringify(after.canvasRect)}`);
        } else {
          // The selected row state moves from models (home default) to appearance.
          note(`${label}: secondary press moves the selected row to appearance`, before.selectedLabels.length === 1 && before.selectedLabels[0] === ROW_LABELS.zh.models && after.selectedLabels.length === 1 && after.selectedLabels[0] === ROW_LABELS.zh.appearance, `before=${JSON.stringify(before.selectedLabels)} after=${JSON.stringify(after.selectedLabels)}`);
          const selectedRow = after.navRows.find((row) => row.selected);
          const plainRow = after.navRows.find((row) => !row.selected);
          note(`${label}: the selected row paints the glass-state fill while plain rows paint none`, !!selectedRow && selectedRow.bgRgba[3] > 0 && !!plainRow && plainRow.bgRgba[3] === 0, `selected=${selectedRow?.bg} plain=${plainRow?.bg}`);
          note(`${label}: the pressed row keeps its six-row nav inside the card`, after.hasNativeSecondary && after.secondaryLabels.length === 6 && after.secondaryRect.x >= after.canvasRect.x && after.secondaryRect.x + after.secondaryRect.width <= after.canvasRect.x + after.canvasRect.width + 1, `secondary=${JSON.stringify(after.secondaryRect)} card=${JSON.stringify(after.canvasRect)}`);
        }
      }
    }
  }
}

// ---- static audit (source facts the browser cannot read) -------------------

function staticAudit() {
  const read = (file) => readFileSync(path.join(REPO, file), "utf8");
  const strip = (source) => source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const app = strip(read("web/App.tsx"));
  const secondary = strip(read("web/src/screens/settings-secondary-nav.ts"));
  const frame = strip(read("web/src/screens/settings-frame.tsx"));
  const settings = strip(read("web/src/screens/settings.tsx"));
  const nav = strip(read("web/src/screens/settings-nav.ts"));
  const sgNative = read("third_party/nsh-solid-glass/src/sg/native-shell.tsx");
  const sgCore = read("third_party/nsh-solid-glass/src/sg/shell-core.tsx");
  return {
    settingsNavSlot: {
      appPassesFloatingCanvas: app.includes("floatingCanvas"),
      appSecondaryNavOnSettings: /secondaryNav=\{\s*appRoute\(\) === "settings"[\s\S]{0,200}settingsSecondaryNav\(activeSettingsSection\(\), activeSettingsGroup\(\), openSettingsGroup\)/.test(app),
      appNoFloatingPanels: !app.includes("floatingPanels"),
      appNoUnifiedShell: !app.includes("UnifiedShell"),
      appKeepsFill: app.includes('contentMode="fill"'),
      appKeepsOpaque: app.includes("nativeGlass={false}"),
      appNoWindowBackdrop: !app.includes("windowBackdrop"),
      secondaryMapsOneTable: secondary.includes("SETTINGS_GROUPS.map") && secondary.includes("activeId") && secondary.includes("onNavigate") && secondary.includes("accessibilityLabel") && secondary.includes("settingsGroupOf(activeSection)"),
      secondaryNoDetail: !secondary.includes("detail:"),
      navSixGroups: (() => { const groups = nav.slice(nav.indexOf("SETTINGS_GROUPS"), nav.indexOf("SETTINGS_SECTIONS")); return (groups.match(/id: "/g) ?? []).length === 6; })(),
      sgSecondaryInFloatingCardLeading: sgNative.includes("leading={() => (secondaryShown() ? secondaryPanel() : undefined)}") && sgCore.includes("floatingSurface()") && sgCore.includes("props.leading?.()"),
      sgSecondaryDropsFillInFloating: sgNative.includes('...(floating() ? {} : contentSurface())') && sgNative.includes("floating() || !railShown()"),
      sgNoPhoneSecondary: sgNative.includes('const secondaryShown = () => mode() !== "mobile" && secondary() !== undefined;'),
    },
    settingsFrameFit: {
      frameOneScroll: (frame.match(/<Scroll\b/g) ?? []).length === 1 && frame.includes('testID="settings-content"'),
      frameMaxWidth: frame.includes("SETTINGS_CONTENT_MAX_WIDTH_PX") && (frame.match(/SETTINGS_CONTENT_MAX_WIDTH_PX/g) ?? []).length >= 3,
      frameBreadcrumb: frame.includes('testID="settings-breadcrumb"') && frame.includes("SETTINGS_BREADCRUMB_HEIGHT_PX"),
      frameTabs: frame.includes('testID="settings-section-tabs"'),
      framePhoneBand: frame.includes("settingsPhoneLayout(windowSize().width)"),
      phoneBreadcrumbDropsRoot: settings.includes("if (settingsPhoneLayout(windowSize().width)) return [group, label];"),
      settingsPageRootTransparent: !/testID=\{props\.testID \?\? "settings-page"\}[\s\S]{0,200}backgroundColor: color\.background/.test(frame),
    },
    noSgRestyle: {
      noSgPaintOverride: !/floatingSurface\(\)|floatingChrome\(/u.test(app + secondary + frame + settings),
      noWindowDragOverride: !/windowDrag/.test(app + secondary + frame + settings),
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
  const registrant = "bough618";
  const exempt = (type, proof, note) => ({ kind: "exempt", screens: [], exemptionType: type, proof, registrant, date, note });
  if (/\.(test|spec)\.(ts|tsx)$/.test(file)) {
    return exempt(1, "test path executed by the TUI suite and/or the --target web step: gates + targeted runs pass", "Test-only verification change; no product pixel surface.");
  }
  if (file === ".github/workflows/ci.yml") {
    return exempt(1, "CI harness: web-extras adds the settings secondary nav browser gate (nsh test --target web src/screens/settings-nav-floating.web.test.tsx); workflow syntax is exercised by CI on this PR", "CI configuration; no product pixel surface.");
  }
  if (file === "scripts/web-tests-shards.json") {
    return exempt(1, "test-shard manifest: node scripts/web-tests-shards.mjs --check (new settings-nav-floating.web.test.tsx declared in shard c)", "Test tooling manifest; no product pixel surface.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "documentation/task status: openspec validate keel-floating-canvas-adoption --strict; tasks.md ticks slice 2 with evidence refs", "Documentation/spec change; no product pixels.");
  }
  if (file === path.relative(REPO, HERE).split(path.sep).join("/") + "/capture.mjs" || /capture\.mjs$/.test(file)) {
    return exempt(1, "node <evidence>/capture.mjs (this generator); report.json/report.html/coverage.json/shots are its output", "Evidence generator/tool, not product UI.");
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
<title>Keel S2 settings secondary nav evidence (#602)</title>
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
<h1>Keel S2 — settings secondary nav inside the floating card (#602)</h1>
<p class="muted">Change <code>keel-floating-canvas-adoption</code> slice S2, verification-only: product source at base and head is identical (before/after packages byte-identical, below); the slice adds tests, CI harness, shard declaration, task status and this evidence. Pinned sg-v2.3.0 (<code>eaa9a674</code>) + nsh 0.11.0 consumed as-is. Before = <code>${escapeHtml(report.baseCommit)}</code>, after = <code>${escapeHtml(report.codeCommit)}</code>; changed-file audit at <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.coverageHead ?? changedHead)}</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">specials</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.summary.changedFiles}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" / "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before product <code>${report.builds["before-product"].package.sha256.slice(0, 16)}</code> / after product <code>${report.builds["after-product"].package.sha256.slice(0, 16)}</code> (byte-identical: verification-only slice). Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Static audit</h2>
<table><thead><tr><th>group</th><th>check</th><th>result</th></tr></thead><tbody>${staticRows}</tbody></table>
<h2>Before / after (same surface, viewport, theme, locale) — ${renderedCaptures}/${report.captures.length} captures</h2>
<table><thead><tr><th>configuration</th><th>before — base</th><th>after — head</th></tr></thead><tbody>${captureRows}</tbody></table>
<h2>Special captures (press interaction)</h2>
<table><thead><tr><th>special</th><th>viewport / theme</th><th>image</th></tr></thead><tbody>${specialRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots, hashes, geometry, colours and contrast numbers are not hand-written. Native macOS/Windows hosts are not captured here (the packaged web build provides the fallback render).</p>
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
  let nextPort = 13920;
  for (const [id, dir] of Object.entries(BUILDS)) {
    const port = nextPort++;
    const pkg = packageHash(dir);
    builds[id] = { package: pkg, commit: id.startsWith("before") ? baseCommit : codeCommitFull, label: id };
    await startStatic(dir, port);
    builds[id].port = port;
  }
  const chrome = await new Chrome(13934).start();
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

  const sameBuild = builds["before-product"].package.sha256 === builds["after-product"].package.sha256 && builds["before-product"].package.files === builds["after-product"].package.files;
  note("verification-only slice: before and after product packages are byte-identical", sameBuild, `before=${builds["before-product"].package.sha256.slice(0, 16)} (${builds["before-product"].package.files} files) after=${builds["after-product"].package.sha256.slice(0, 16)} (${builds["after-product"].package.files} files)`);

  // 1. Every capture rendered with text and no horizontal overflow; the
  //    shell/page owns the frame (no document scroll).
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: rendered with text`, facts.textLength > 100, `textLength=${facts.textLength}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: document does not scroll`, facts.docScrolls === false, `docScrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
    note(`${label}: <html lang> matches locale`, facts.lang === (capture.locale === "zh" ? "zh-CN" : "en"), `lang=${facts.lang}`);
  }

  // 2. Floating shell + settings geometry at every capture.
  const EXPECT_X = { "390": 8, "768": 200, "1024": 204, "1280": 204, "1440": 204 };
  const EXPECT_W = { "390": 374, "768": 560, "1024": 808, "1280": 1064, "1440": 1224 };
  const EXPECT_SEC_W = { "768": 200, "1024": 200, "1280": 200, "1440": 200 };
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    note(`${label}: NativeShell present once`, facts.hasNativeShell && facts.nativeShellCount === 1, `shell=${facts.hasNativeShell} count=${facts.nativeShellCount}`);
    note(`${label}: fill content with no outer scroll`, facts.hasNativeFill && !facts.hasNativeScroll, `fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
    note(`${label}: no floatingPanels right/bottom`, !facts.hasPanelRight && !facts.hasPanelBottom, `right=${facts.hasPanelRight} bottom=${facts.hasPanelBottom}`);
    if (capture.phase === "after") {
      note(`${label}: floating chrome/canvas/content present`, facts.hasNativeChrome && facts.hasNativeCanvas && facts.hasNativeContent, `chrome=${facts.hasNativeChrome} canvas=${facts.hasNativeCanvas} content=${facts.hasNativeContent}`);
      const card = facts.canvasRect;
      note(`${label}: card geometry x/w matches the floating inset`, !!card && card.x === EXPECT_X[capture.viewport] && card.width === EXPECT_W[capture.viewport], `card=${JSON.stringify(card)} expected x=${EXPECT_X[capture.viewport]} w=${EXPECT_W[capture.viewport]}`);
      const roundParts = (facts.canvasRound ?? "").split(/\s+/).filter(Boolean);
      const radiusOk = (facts.canvasRadius ?? "") === "18px" || (roundParts.length > 0 && roundParts.every((part) => part === "18px"));
      note(`${label}: card has 18 pt corners`, radiusOk, `radius=${facts.canvasRadius} round=${facts.canvasRound} corner-shape=${facts.canvasCornerShape}`);
      note(`${label}: card clips its content`, facts.canvasOverflow === "hidden" || facts.canvasOverflow === "clip", `overflow=${facts.canvasOverflow}`);
      note(`${label}: chrome layer owns the opaque material`, !!facts.chromeBackground && facts.chromeBackground !== "rgba(0, 0, 0, 0)", `chrome=${facts.chromeBackground}`);
      note(`${label}: toolbar paints no fill in floating`, facts.toolbarBackground === "rgba(0, 0, 0, 0)" || facts.toolbarBackground === "transparent", `toolbar=${facts.toolbarBackground}`);
      // Settings route root and content column must not cover the card face.
      note(`${label}: settings route root transparent`, facts.settingsPageBg === "rgba(0, 0, 0, 0)" || facts.settingsPageBg === "transparent" || facts.settingsPageBg === null, `bg=${facts.settingsPageBg}`);
      note(`${label}: settings content column transparent`, facts.settingsContentBg === "rgba(0, 0, 0, 0)" || facts.settingsContentBg === "transparent" || facts.settingsContentBg === null, `bg=${facts.settingsContentBg}`);
      // One inner scroll: settings-content is the single scroller inside the
      // card; the page/breadcrumb/tabs never scroll the shell.
      note(`${label}: settings-content is the single inner scroller`, facts.contentOverflowY === "auto" && facts.contentScrolls && facts.scrollersInCanvas.length === 1 && facts.scrollersInCanvas[0] === "settings-content", `overflowY=${facts.contentOverflowY} scroll=${facts.contentScrollHeight}/${facts.contentClientHeight} scrollers=${JSON.stringify(facts.scrollersInCanvas)}`);
      // Card fit: breadcrumb/tabs/body/home/page frames inside the card and
      // no descendant spills past the card's horizontal edges.
      const inside = (box) => !!box && !!card && box.x >= card.x - 1 && box.x + box.width <= card.x + card.width + 1;
      note(`${label}: settings page frame inside the card`, inside(facts.settingsPageRect), `page=${JSON.stringify(facts.settingsPageRect)} card=${JSON.stringify(card)}`);
      note(`${label}: breadcrumb inside the card`, inside(facts.settingsBreadcrumbRect), `crumb=${JSON.stringify(facts.settingsBreadcrumbRect)}`);
      note(`${label}: no descendant spills past the card`, facts.spills.length === 0, `spills=${JSON.stringify(facts.spills)}`);
      if (capture.screen === "settings-models") {
        note(`${label}: section body inside the card`, inside(facts.settingsBodyRect), `body=${JSON.stringify(facts.settingsBodyRect)}`);
        if (facts.hasSettingsTabs) note(`${label}: section tabs inside the card`, inside(facts.settingsTabsRect), `tabs=${JSON.stringify(facts.settingsTabsRect)}`);
        note(`${label}: models section rendered`, facts.hasSettingsCurrent, `current=${facts.hasSettingsCurrent}`);
      } else {
        note(`${label}: settings home inside the card`, inside(facts.settingsHomeRect), `home=${JSON.stringify(facts.settingsHomeRect)}`);
        note(`${label}: settings home rendered`, facts.hasSettingsHome, `home=${facts.hasSettingsHome}`);
      }
      if (capture.viewport === "390") {
        note(`${label}: 390 hides the secondary column`, !facts.hasNativeSecondary, `secondary=${facts.hasNativeSecondary}`);
        if (capture.screen === "settings-home") note(`${label}: 390 keeps the in-content group home (six group cards)`, ["account","models","skills","team","appearance","deployment"].every((group) => !!facts.homeGroupRects[group]), `groups=${Object.values(facts.homeGroupRects).filter(Boolean).length}`);
        note(`${label}: 390 mobile nav present and content equals the card width`, facts.hasNativeMobileNav && facts.settingsContentRect.width === card.width && facts.settingsContentRect.x === card.x, `mobile=${facts.hasNativeMobileNav} content=${JSON.stringify(facts.settingsContentRect)} card=${JSON.stringify(card)}`);
      } else {
        // Secondary nav inside the card: 200 px wide, six localized groups,
        // one selected (models) on the home; role navigation.
        const sec = facts.secondaryRect;
        note(`${label}: secondary nav inside the card`, facts.hasNativeSecondary && !!sec && sec.x >= card.x - 1 && sec.x + sec.width <= card.x + card.width + 1, `secondary=${JSON.stringify(sec)} card=${JSON.stringify(card)}`);
        note(`${label}: secondary nav is 200 px inside the card`, !!sec && sec.width === EXPECT_SEC_W[capture.viewport], `width=${sec?.width}`);
        note(`${label}: secondary nav role and six unique localized group labels`, facts.navRole === "navigation" && facts.secondaryLabels.length === 6 && new Set(facts.secondaryLabels).size === 6, `role=${facts.navRole} labels=${JSON.stringify(facts.secondaryLabels)}`);
        const expectedSelected = [ROW_LABELS[capture.locale].models];
        note(`${label}: one selected group row (models) on the home/section`, JSON.stringify(facts.selectedLabels) === JSON.stringify(expectedSelected), `selected=${JSON.stringify(facts.selectedLabels)} expected=${JSON.stringify(expectedSelected)}`);
        note(`${label}: settings content starts beside the secondary column inside the card`, facts.settingsContentRect.x === sec.x + sec.width && facts.settingsContentRect.x + facts.settingsContentRect.width <= card.x + card.width + 1, `content=${JSON.stringify(facts.settingsContentRect)} secondary=${JSON.stringify(sec)}`);
        const sel = facts.navRows.find((row) => row.selected);
        const plain = facts.navRows.find((row) => !row.selected);
        note(`${label}: selected row has a glass-state fill and plain rows do not`, !!sel && sel.bgRgba[3] > 0 && !!plain && plain.bgRgba[3] === 0, `selectedBg=${sel?.bg} plainBg=${plain?.bg}`);
      }
    } else {
      // Before (same product code as after for this verification-only slice):
      // the classic shell would lack chrome/canvas; but because the builds are
      // identical to after, before carries the same floating structure.
      note(`${label}: before package matches the after structure (byte-identical builds)`, facts.hasNativeShell && facts.hasNativeFill && !facts.hasNativeScroll, `shell=${facts.hasNativeShell} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
    }
  }

  // 3. Light/dark differ on every paired capture; before == after (same build).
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
    note(`${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after identical (verification-only slice, same product source)`, before.sha256 === capture.sha256, `${before.sha256.slice(0, 12)} == ${capture.sha256.slice(0, 12)}`);
  }

  // 4. Contrast: WCAG AA on the measured card face at 1280 light/dark
  //    (card bg, card face; home title/description ink; selected row ink over
  //    its composited row surface on the card face).
  const lin = (channel) => { const v = channel / 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
  const lum = (rgba) => 0.2126 * lin(rgba[0]) + 0.7152 * lin(rgba[1]) + 0.0722 * lin(rgba[2]);
  const ratio = (a, b) => { const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x); return (hi + 0.05) / (lo + 0.05); };
  const composite = (fg, bg) => { const alpha = fg[3] / 255; return [0, 1, 2].map((i) => Math.round(fg[i] * alpha + bg[i] * (1 - alpha))); };
  for (const theme of THEMES) {
    for (const viewportName of ["1440", "1280", "1024", "768", "390"]) {
      const capture = captures.find((entry) => entry.phase === "after" && entry.screen === "settings-home" && entry.viewport === viewportName && entry.theme === theme && entry.locale === "zh");
      if (!capture) { note(`after/contrast/${viewportName}/${theme}: capture exists`, false, "missing"); continue; }
      const facts = capture.facts;
      const cardBg = facts.cardBgRgba;
      const label = `after/contrast/${viewportName}/${theme}`;
      note(`${label}: card background measured`, !!cardBg && cardBg[3] === 255, `cardBg=${facts.canvasBackground}`);
      const title = facts.homeTitleInk;
      const desc = facts.homeDescInk;
      note(`${label}: home title ink clears AA (4.5)`, !!title && ratio(title.rgba.slice(0, 3), cardBg.slice(0, 3)) >= 4.5, `ratio=${title ? ratio(title.rgba.slice(0, 3), cardBg.slice(0, 3)).toFixed(2) : "n/a"} ink=${title?.css}`);
      note(`${label}: home description ink clears AA (4.5)`, !!desc && ratio(desc.rgba.slice(0, 3), cardBg.slice(0, 3)) >= 4.5, `ratio=${desc ? ratio(desc.rgba.slice(0, 3), cardBg.slice(0, 3)).toFixed(2) : "n/a"} ink=${desc?.css}`);
      if (viewportName !== "390") {
        const sel = facts.navRows.find((row) => row.selected);
        const plain = facts.navRows.find((row) => !row.selected);
        note(`${label}: selected row ink clears AA over the card`, !!sel && !!sel.inkRgba && ratio(sel.inkRgba.slice(0, 3), cardBg.slice(0, 3)) >= 4.5, `ratio=${sel && sel.inkRgba ? ratio(sel.inkRgba.slice(0, 3), cardBg.slice(0, 3)).toFixed(2) : "n/a"} ink=${sel?.ink} bg=${sel?.bg}`);
        note(`${label}: plain row ink clears AA over the card`, !!plain && !!plain.inkRgba && ratio(plain.inkRgba.slice(0, 3), cardBg.slice(0, 3)) >= 4.5, `ratio=${plain && plain.inkRgba ? ratio(plain.inkRgba.slice(0, 3), cardBg.slice(0, 3)).toFixed(2) : "n/a"} ink=${plain?.ink}`);
        note(`${label}: selected row surface is distinct from the card`, !!sel && sel.bgRgba[3] > 0, `bg=${sel?.bg}`);
      }
    }
  }

  // 5. Specials: press interaction at every viewport × theme.
  const pressAfter = specials.filter((entry) => entry.phase === "after" && entry.id === "settings-press-after");
  note("settings press interaction captured across 5 viewports x 2 themes", pressAfter.length === VIEWPORTS.length * THEMES.length, `after rows=${pressAfter.length} (before rows=${specials.filter((entry) => entry.id === "settings-press-after" && entry.phase === "before").length})`);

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

  // 8. TUI log binding (optional --tui-log) and web log binding (optional --web-log).
  let tui = null;
  if (tuiLogPath) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLine = (clean.match(/^.*?\b(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m) ?? [])[1] ?? "";
    const passed = /\b0 failed\b/.test(summaryLine) && summaryLine.length > 0;
    note("TUI suite: 0 failed", passed, summaryLine || "no summary line in log");
    tui = { command: "cd web && nsh test --target tui src/screens/settings-ia.tui.test.tsx", summary: summaryLine.trim(), passed };
  }
  let web = null;
  if (webLogPath) {
    const raw = readFileSync(path.resolve(webLogPath), "utf8");
    const clean = raw.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLine = (clean.match(/^.*?\b(\d+ tests?: \d+ passed, \d+ failed[^\n]*)$/m) ?? [])[1] ?? "";
    const passed = /\b0 failed\b/.test(summaryLine) && summaryLine.length > 0;
    note("WEB suite: 0 failed", passed, summaryLine || "no summary line in log");
    web = { command: "cd web && nsh test --target web src/screens/settings-nav-floating.web.test.tsx", summary: summaryLine.trim(), passed };
  }

  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    matrix: { viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`), themes: THEMES, locales: LOCALES.map((l) => l.id), screens: SCREENS.map((s) => s.id) },
    visual: [],
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof })),
    assertions: assertions,
  };
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);

  const residuals = {
    verificationOnly: {
      productSourceUnchanged: sameBuild,
      statement: "No product code change was needed: the settings secondary nav already mounts inside the floating card (sg FloatingCard.leading) at 1440/1280/1024/768, the phone band ≤767 hides it while keeping the in-content group home, the settings route stays contentMode=fill with one inner scroll, SettingsFrame fits the card at every width, and light/dark ink clears WCAG AA. This slice adds verification tests (settings-ia.tui.test.tsx cases, settings-nav-floating.web.test.tsx), a CI web-extras browser gate, the shard declaration, tasks status and this evidence bundle.",
      beforeAfter: `before (base ${baseCommit.slice(0, 10)}) and after (head ${codeCommitFull.slice(0, 10)}) packages are byte-identical (${builds["before-product"].package.sha256.slice(0, 16)}, ${builds["before-product"].package.files} files); every matrix pair asserts before == after and the press specials assert content changes + selected row state.`,
    },
    capturedHosts: ["headless Chrome 1440/1280/1024/768/390 x light/dark x zh/en (packaged product web build)"],
    measuredGeometry: {
      note: "Card x/width, secondary nav width and content x/width measured on the packaged build at 1440/1280/1024/768/390 (table in report assertions).",
    },
    nativeHosts: {
      macos: { status: "UNCOVERED", reason: "No AppKit capture host in CI; the floating NativeShell runs the packaged web fallback render (nativeGlass={false}). Native settings secondary-nav press and light/dark check are deferred to the native/release pass (not claimed here)." },
      windows: { status: "DOCUMENTED_NOT_CAPTURED", reason: "No Windows capture runner. Mica/windowBackdrop is out of scope; nativeGlass={false} opaque fallback is the verified path." },
    },
    knownLimitations: [
      `Matrix: ${VIEWPORTS.length} viewports x ${THEMES.length} themes x ${LOCALES.length} locales x ${SCREENS.length} screens = ${VIEWPORTS.length * THEMES.length * LOCALES.length * SCREENS.length} captures per phase; specials: ${VIEWPORTS.length} viewports x ${THEMES.length} themes x before/after press = ${VIEWPORTS.length * THEMES.length * 2} captures per phase.`,
      "Verification-only slice: no visual/product change; the before/after pair is the same product build and asserts identical screenshots and identical package hashes. The non-vacuous assertions are the press interaction (home text -> appearance content text differs, selected row moves models -> appearance, selected row glass-state fill vs plain rows transparent).",
      "Phone band: at 767/390 the TUI host rounds 767 to 768 on its 8px cell grid; the 767 boundary itself is pinned by the browser suite (settings-nav-floating.web.test.tsx).",
      "No product code, sg pin, theme token or nsh.json change; no sg style override; no second import door.",
      "The change is not merged; independent A/B/C review is required before merge; slices 3-5 remain open.",
    ],
  };

  const report = {
    change: "keel-floating-canvas-adoption",
    slice: "S2 — settings secondary nav inside the floating card (#602), verification-only",
    ownerRule: "pinned sg-v2.3.0 (eaa9a674) consumed as-is (Owner 2026-12-23); no Keel style overrides on sg components.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    coverageHead: changedHead,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "Verification-only slice: the real diff contains tests, CI config, the test-shard manifest, task status and the evidence generator; each is a type-1 exemption with proof and UNCOVERED=0. Real before/after web builds were captured; their byte-identical package hashes and identical screenshots are recorded explicitly.",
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

