#!/usr/bin/env node
// Script-generated before/after evidence for the S3 retained-5 migration
// (issue #528; change keel-sg-retained-migration).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = PR base (origin/main 8dc2df917; Keel-owned status/password-input/
//            listbox/item/input-group/nav-stack PageHeader + hand-rolled
//            toolbar overflow heading)
//   after  = the migration code commit (direct sg-v2.2.0 re-exports + migrated
//            product call sites + sg MenuSectionHeading in toolbar)
//
// Scope:
//   - the affected product states hosting the migrated InputGroup call sites
//     (settings model dialogs, provider-add steps, account create / issued key
//     / reset password, bot issued key);
//   - the packaged kit gallery (`/kit`, dev fixture): full page, the migrated
//     component cards (Status, PasswordInput, Listbox, Item, ItemGroup,
//     InputGroup, NavStack, NavPage, PageHeader, Toolbar) and the Toolbar
//     overflow popup (MenuSectionHeading);
//   - the kit TUI harnesses (p1-coverage, p1-batch2, p1-batch3, input-group,
//     p0, toolbar-followup) captured through `nsh test --target web` screenshots.
//
// Matrix: 390/768/1024/1440 x light/dark x zh-CN (no product copy change).
//
// Packages (nsh 0.10.1):
//   git worktree add --detach /private/tmp/keel-retained-before origin/main
//   (cd /private/tmp/keel-retained-before && git submodule update --init third_party/nsh-solid-glass)
//   (cd /private/tmp/keel-retained-before/web && nsh package --target web -o /private/tmp/keel-retained-builds/before)
//   (cd <worktree>/web && nsh package --target web -o /private/tmp/keel-retained-builds/after)
//
// Usage:
//   node openspec/changes/keel-sg-retained-migration/evidence/2026-12-23-retained-migration/capture.mjs \
//     --before /private/tmp/keel-retained-builds/before/Keel \
//     --after  /private/tmp/keel-retained-builds/after/Keel \
//     --base-commit 8dc2df917 --code-commit <HEAD> --diff-base 8dc2df917 \
//     --out openspec/changes/keel-sg-retained-migration/evidence/2026-12-23-retained-migration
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
const EVIDENCE_REL = "openspec/changes/keel-sg-retained-migration/evidence/2026-12-23-retained-migration/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const beforeDir = path.resolve(arg("before", "/private/tmp/keel-retained-builds/before/Keel"));
const afterDir = path.resolve(arg("after", "/private/tmp/keel-retained-builds/after/Keel"));
const beforeWorktree = path.resolve(arg("before-worktree", "/private/tmp/keel-retained-before/web"));
const baseCommitInput = arg("base-commit", "8dc2df917");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", baseCommit);
const only = arg("only", "all"); // all | kit | products | harness
const headCommit = arg("head-commit", codeCommitFull);
const renderExisting = arg("render-existing", "");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 1024 },
  { name: "1024", width: 1024, height: 768 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [{ id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" }];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(EVIDENCE_REL));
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
}// ---- capture bookkeeping ---------------------------------------------------
const captures = [];
const assertions = [];
const missingCards = { before: [], after: [] };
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

const MATRIX_FACTS = `(() => {
  const doc = document.documentElement;
  const body = document.body;
  return {
    textLength: (body.innerText || "").length,
    text: (body.innerText || "").replace(/\\s+/g, " ").slice(0, 400),
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || body.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasKit: !!document.querySelector('[data-testid="kit-exit"]'),
    hasSettingsPage: !!document.querySelector('[data-testid="settings-page"]'),
  };
})()`;

// ---- interaction helpers (CDP) --------------------------------------------
async function clickVisible(chrome, selector) {
  const point = await chrome.evaluate(`(() => {
    const els = [...document.querySelectorAll(${JSON.stringify(selector)})];
    const el = els.find((node) => { const r = node.getBoundingClientRect(); return r.width > 0 && r.height > 0; }) || els[0];
    if (!el) return null;
    el.scrollIntoView({ block: "center", inline: "nearest" });
    const r = el.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  if (!point) throw new Error(`Missing click target: ${selector}`);
  for (const type of ["mouseMoved", "mousePressed", "mouseReleased"]) {
    await chrome.cdp("Input.dispatchMouseEvent", { type, x: point.x, y: point.y, button: "left", clickCount: 1 });
  }
  await pause(320);
}

async function clickTextIn(chrome, scopeSelector, text) {
  const point = await chrome.evaluate(`(() => {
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
  for (const type of ["mouseMoved", "mousePressed", "mouseReleased"]) {
    await chrome.cdp("Input.dispatchMouseEvent", { type, x: point.x, y: point.y, button: "left", clickCount: 1 });
  }
  await pause(320);
}

async function typeField(chrome, selector, text) {
  const info = await chrome.evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return null;
    const input = el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' ? el : el.querySelector('input, textarea');
    if (!input) return null;
    input.scrollIntoView({ block: "center" });
    const r = input.getBoundingClientRect();
    input.focus();
    if (input.select) input.select();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  if (!info) throw new Error(`Missing type target: ${selector}`);
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", x: info.x, y: info.y, button: "left", clickCount: 1 });
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", x: info.x, y: info.y, button: "left", clickCount: 1 });
  await chrome.cdp("Input.insertText", { text });
  await pause(350);
}

async function waitForSel(chrome, selector, timeout = 10000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    if (await chrome.evaluate(`!!document.querySelector(${JSON.stringify(selector)})`)) return true;
    await pause(100);
  }
  throw new Error(`Timed out waiting for ${selector}`);
}

async function fieldFacts(chrome, selector) {
  return chrome.evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return null;
    const input = el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' ? el : (el.querySelector('input, textarea') || el);
    const p = el.parentElement;
    const pr = p ? p.getBoundingClientRect() : null;
    const rr = p && p.parentElement ? p.parentElement.getBoundingClientRect() : null;
    return {
      tag: el.tagName,
      inputTag: input.tagName,
      inputType: input.type || null,
      readOnly: input.readOnly === true,
      value: String(input.value || "").slice(0, 24),
      valueLen: String(input.value || "").length,
      inputH: Math.round(input.getBoundingClientRect().height),
      inputW: Math.round(input.getBoundingClientRect().width),
      parentH: pr ? Math.round(pr.height) : null,
      parentRole: p ? (p.getAttribute('role') || null) : null,
      parentTestId: p ? (p.getAttribute('data-testid') || null) : null,
      grandH: rr ? Math.round(rr.height) : null,
      parentRadius: p ? getComputedStyle(p).borderRadius : null,
    };
  })()`);
}

async function visibleTextOf(chrome, selector) {
  return chrome.evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    return el ? (el.innerText || "").replace(/\\s+/g, " ").slice(0, 400) : null;
  })()`);
}

const CARD_NAMES = {
  status: "Status",
  "password-input": "PasswordInput",
  listbox: "Listbox",
  item: "Item",
  "item-group": "ItemGroup",
  "input-group": "InputGroup",
  "nav-stack": "NavStack",
  "nav-page": "NavPage",
  "page-header": "PageHeader",
  toolbar: "Toolbar",
};
const KIT_CARD_IDS = ["status", "password-input", "listbox", "item", "item-group", "input-group", "nav-stack", "toolbar"];
const KIT_EXTRA_CARD_IDS = ["nav-page", "page-header"];

function cardFactsExpr(name) {
  return `(() => {
    const NAME = ${JSON.stringify(name)};
    const leaves = [...document.querySelectorAll('*')].filter((el) => el.children.length === 0 && (el.textContent || '').trim() === NAME && el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().height > 0);
    const title = leaves.sort((a, b) => a.getBoundingClientRect().height - b.getBoundingClientRect().height)[0];
    if (!title) return { found: false };
    let card = title;
    for (let i = 0; i < 8 && card.parentElement; i++) {
      card = card.parentElement;
      if ((card.textContent || '').includes('来源')) break;
    }
    const roles = {};
    for (const el of card.querySelectorAll('[role]')) {
      const r = el.getAttribute('role');
      roles[r] = (roles[r] || 0) + 1;
    }
    const labels = [...card.querySelectorAll('[aria-label]')].map((e) => e.getAttribute('aria-label'));
    const inputs = [...card.querySelectorAll('input, textarea')].map((e) => {
      const r = e.getBoundingClientRect();
      return { tag: e.tagName, type: e.type, value: (e.value || '').slice(0, 16), h: Math.round(r.height * 10) / 10 };
    });
    const headings = [...card.querySelectorAll('h1,h2,h3,h4,h5,h6,[role="heading"],[role="header"]')].map((e) => ({
      tag: e.tagName,
      role: e.getAttribute('role'),
      level: e.getAttribute('aria-level'),
      text: (e.textContent || '').trim().slice(0, 24),
    }));
    return {
      found: true,
      roles,
      labels: labels.slice(0, 40),
      inputs,
      selected: card.querySelectorAll('[aria-selected="true"]').length,
      disabled: card.querySelectorAll('[aria-disabled="true"]').length,
      pressed: card.querySelectorAll('[aria-pressed="true"]').length,
      headings,
      text: (card.innerText || '').replace(/\\s+/g, ' ').slice(0, 400),
      w: Math.round(card.getBoundingClientRect().width),
      h: Math.round(card.getBoundingClientRect().height),
    };
  })()`;
}

async function captureKit(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        await chrome.viewport(viewport.width, viewport.height);
        await chrome.navigateWithStorage(`${baseUrl}/kit?fixture=1`, theme);
        await chrome.wait('document.querySelector(\'[data-testid="kit-exit"]\')', 30000);
        await pause(700);
        // Full kit page.
        {
          const file = path.join(outDir, "shots", phase.id, "matrix", `kit-${viewport.name}-${theme}-${locale.id}.png`);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          captures.push(recordShot({ phase: phase.id, screen: "kit", viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts }, buffer, png));
          console.log(`${phase.id} kit ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
        // Named component cards (clipped to the card).
        for (const id of [...KIT_CARD_IDS, ...KIT_EXTRA_CARD_IDS]) {
          const name = CARD_NAMES[id];
          const found = await chrome.evaluate(`(() => {
            const leaves = [...document.querySelectorAll('*')].filter((el) => el.children.length === 0 && (el.textContent || '').trim() === ${JSON.stringify(name)} && el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().height > 0);
            const el = leaves.sort((a, b) => a.getBoundingClientRect().height - b.getBoundingClientRect().height)[0];
            if (!el) return false;
            el.scrollIntoView({ block: 'center', inline: 'nearest' });
            return true;
          })()`);
          if (!found) {
            missingCards[phase.id].push(id);
            console.log(`${phase.id} kit-${id} ${viewport.name} ${theme} ${locale.id} MISSING (not in this build's manifest)`);
            continue;
          }
          await pause(450);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const cardFacts = await chrome.evaluate(cardFactsExpr(name));
          const file = path.join(outDir, "shots", phase.id, "kit", `${id}-${viewport.name}-${theme}-${locale.id}.png`);
          const clip = await chrome.evaluate(`(() => {
            const name = ${JSON.stringify(name)};
            const title = [...document.querySelectorAll('*')].filter((el) => (el.textContent || '').trim() === name && el.children.length === 0)[0];
            if (!title) return null;
            let el = title;
            while (el.parentElement && (el.getBoundingClientRect().height < 80 || el.getBoundingClientRect().width < 160)) el = el.parentElement;
            el.scrollIntoView({ block: 'start', inline: 'nearest' });
            const r = el.getBoundingClientRect();
            const x = Math.max(0, r.x + window.scrollX - 8);
            const y = Math.max(0, r.y + window.scrollY - 8);
            return { x, y, width: Math.max(200, Math.min(r.width + 16, window.innerWidth - 16)), height: Math.max(120, Math.min(r.height + 16, 1200)), scale: 1 };
          })()`);
          let buffer;
          if (clip) {
            const { data } = await chrome.cdp("Page.captureScreenshot", { format: "png", clip, captureBeyondViewport: true });
            buffer = Buffer.from(data, "base64");
            mkdirSync(path.dirname(file), { recursive: true });
            writeFileSync(file, buffer);
          } else {
            buffer = await chrome.screenshot(file);
          }
          const png = decodePng(buffer);
          captures.push(recordShot({ phase: phase.id, screen: `kit-${id}`, viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts: { ...facts, card: cardFacts, namedComponent: cardFacts.found === true } }, buffer, png));
          console.log(`${phase.id} kit-${id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
        // Toolbar overflow popup: the sg MenuSectionHeading sits inside it.
        {
          const scrolled = await chrome.evaluate(`(() => {
            const leaves = [...document.querySelectorAll('*')].filter((el) => el.children.length === 0 && (el.textContent || '').trim() === 'Toolbar' && el.getBoundingClientRect().width > 0);
            const el = leaves.sort((a, b) => a.getBoundingClientRect().height - b.getBoundingClientRect().height)[0];
            if (!el) return false;
            el.scrollIntoView({ block: 'center', inline: 'nearest' });
            return true;
          })()`);
          if (!scrolled) throw new Error(`kit Toolbar card missing at ${viewport.name}/${theme}`);
          await pause(350);
          await clickVisible(chrome, '[data-testid="toolbar-overflow"]');
          await pause(500);
          const overflowFacts = await chrome.evaluate(`(() => {
            const matches = [...document.querySelectorAll('*')].filter((el) => el.children.length === 0 && (el.textContent || '').trim() === '更多工具');
            const menu = document.querySelector('[role="menu"]');
            const menuRows = menu ? [...menu.querySelectorAll('[role="menuitem"]')].map((e) => (e.getAttribute('aria-label') || e.textContent || '').trim()) : [];
            if (!matches.length) return { found: false, menuRoles: menuRows.length, menuRows };
            const el = matches[0];
            let a = el;
            const chain = [];
            let heading = null;
            for (let i = 0; i < 5 && a; i++) {
              chain.push(a.tagName + ':' + (a.getAttribute('role') || '') + ':' + (a.getAttribute('aria-level') || ''));
              if (!heading && (a.getAttribute('role') === 'heading' || a.getAttribute('role') === 'header' || /^H[1-6]$/.test(a.tagName))) {
                heading = { tag: a.tagName, role: a.getAttribute('role'), level: a.getAttribute('aria-level'), text: (a.textContent || '').trim().slice(0, 24) };
              }
              a = a.parentElement;
            }
            return { found: true, chain, heading, menuRoles: menuRows.length, menuRows };
          })()`);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const file = path.join(outDir, "shots", phase.id, "kit", `toolbar-overflow-${viewport.name}-${theme}-${locale.id}.png`);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          captures.push(recordShot({ phase: phase.id, screen: "kit-toolbar-overflow", viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts: { ...facts, overflow: overflowFacts } }, buffer, png));
          console.log(`${phase.id} kit-toolbar-overflow ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

// ---- product states (the migrated InputGroup call sites) -------------------
const PRODUCT_STATES = [
  {
    id: "settings-models",
    marker: "模型接入",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, theme);
      await chrome.wait('document.querySelector(\'[data-testid="settings-page"]\')', 30000);
      await pause(400);
      return { fields: {} };
    },
  },
  {
    id: "provider-config-dialog",
    marker: "添加模型",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, theme);
      await chrome.wait('document.querySelector(\'[data-testid="settings-page"]\')', 30000);
      await clickVisible(chrome, '[data-testid="provider-configure-s2api"]');
      await waitForSel(chrome, '[data-testid="provider-config-dialog"]');
      await clickVisible(chrome, '[data-testid="provider-config-credential-mode-service-key"]');
      await waitForSel(chrome, '[data-testid="provider-config-credential-service-key"]');
      await pause(400);
      const fields = {
        configModel: await fieldFacts(chrome, '[data-testid="provider-config-model-input"]'),
        configKey: await fieldFacts(chrome, '[data-testid="provider-config-credential-service-key"]'),
        configSaveAria: await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="provider-config-credential-save"]'); return el ? el.getAttribute('aria-label') : null; })()`),
      };
      return { dialog: '[data-testid="provider-config-dialog"]', fields };
    },
  },
  {
    id: "provider-add-browse",
    marker: "添加 Provider",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, theme);
      await chrome.wait('document.querySelector(\'[data-testid="settings-page"]\')', 30000);
      await clickVisible(chrome, '[data-testid="provider-add"]');
      await waitForSel(chrome, '[data-testid="provider-add-dialog"]');
      await waitForSel(chrome, '[data-testid="provider-add-search"]');
      await pause(400);
      const fields = { search: await fieldFacts(chrome, '[data-testid="provider-add-search"]') };
      const autofocus = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="provider-add-search"]'); const input = el ? (el.tagName === 'INPUT' ? el : el.querySelector('input')) : null; return !!input && document.activeElement === input; })()`);
      return { dialog: '[data-testid="provider-add-dialog"]', fields, autofocus };
    },
  },
  {
    id: "provider-add-credential",
    marker: "Provider",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, theme);
      await chrome.wait('document.querySelector(\'[data-testid="settings-page"]\')', 30000);
      await clickVisible(chrome, '[data-testid="provider-add"]');
      await waitForSel(chrome, '[data-testid="provider-add-dialog"]');
      await clickVisible(chrome, '[data-testid="provider-add-custom"]');
      await waitForSel(chrome, '[data-testid="provider-add-endpoint"]');
      await typeField(chrome, '[data-testid="provider-add-endpoint"]', "https://cred.example.com/v1");
      await clickVisible(chrome, '[data-testid="provider-add-next"]');
      await waitForSel(chrome, '[data-testid="provider-add-id"]');
      await typeField(chrome, '[data-testid="provider-add-id"]', "cred-demo");
      await waitForSel(chrome, '[data-testid="provider-add-credential-service-key"]', 8000);
      await pause(400);
      const fields = {
        cred: await fieldFacts(chrome, '[data-testid="provider-add-credential-service-key"]'),
        saveAria: await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="provider-add-credential-save"]'); return el ? el.getAttribute('aria-label') : null; })()`),
      };
      return { dialog: '[data-testid="provider-add-dialog"]', fields };
    },
  },
  {
    id: "provider-add-models",
    marker: "选择模型",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, theme);
      await chrome.wait('document.querySelector(\'[data-testid="settings-page"]\')', 30000);
      await clickVisible(chrome, '[data-testid="provider-add"]');
      await waitForSel(chrome, '[data-testid="provider-add-dialog"]');
      await clickVisible(chrome, '[data-testid="provider-add-custom"]');
      await waitForSel(chrome, '[data-testid="provider-add-endpoint"]');
      await typeField(chrome, '[data-testid="provider-add-endpoint"]', "http://localhost:9999/v1");
      await clickVisible(chrome, '[data-testid="provider-add-next"]');
      await waitForSel(chrome, '[data-testid="provider-add-id"]');
      await typeField(chrome, '[data-testid="provider-add-id"]', "local-probe");
      await typeField(chrome, '[data-testid="provider-add-name"]', "Local Probe");
      await clickVisible(chrome, '[data-testid="provider-add-no-key"] [role="checkbox"]');
      await clickVisible(chrome, '[data-testid="provider-add-continue"]');
      await waitForSel(chrome, '[data-testid="provider-add-seed-model"]', 8000);
      await typeField(chrome, '[data-testid="provider-add-seed-model"]', "local-model");
      await clickVisible(chrome, '[data-testid="provider-add-probe"]');
      await waitForSel(chrome, '[data-testid="provider-add-model-input"]', 12000);
      await waitForSel(chrome, '[data-testid="provider-add-model-deepseek-v4.1-pro"]', 8000);
      await pause(500);
      const fields = { model: await fieldFacts(chrome, '[data-testid="provider-add-model-input"]') };
      const modelList = await chrome.evaluate(`!!document.querySelector('[data-testid="provider-add-model-list"]')`);
      return { dialog: '[data-testid="provider-add-dialog"]', fields, modelList };
    },
  },
  {
    id: "account-create-human",
    marker: "创建账号",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/identity/accounts?fixture=1`, theme);
      await waitForSel(chrome, '[data-testid="identity-chapter"]', 12000);
      await clickVisible(chrome, '[data-testid="accounts-create"], [data-testid="accounts-create-page"]');
      await waitForSel(chrome, '[data-testid="account-create-dialog"]');
      await waitForSel(chrome, '[data-testid="account-create-password"]');
      await pause(400);
      const fields = { pw: await fieldFacts(chrome, '[data-testid="account-create-password"]') };
      return { dialog: '[data-testid="account-create-dialog"]', fields };
    },
  },
  {
    id: "account-create-service-issued",
    marker: "账号已创建",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/identity/accounts?fixture=1`, theme);
      await waitForSel(chrome, '[data-testid="identity-chapter"]', 12000);
      await clickVisible(chrome, '[data-testid="accounts-create"], [data-testid="accounts-create-page"]');
      await waitForSel(chrome, '[data-testid="account-create-dialog"]');
      await clickVisible(chrome, '[data-testid="account-create-kind-service"]');
      await pause(300);
      await typeField(chrome, '[data-testid="account-create-username"]', "svc-demo");
      await clickVisible(chrome, '[data-testid="account-create-submit"]');
      await waitForSel(chrome, '[data-testid="account-create-issued-key-value"]', 10000);
      await pause(400);
      const fields = { issued: await fieldFacts(chrome, '[data-testid="account-create-issued-key-value"]') };
      const wrapper = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="account-create-issued-key"]'); return el ? Math.round(el.getBoundingClientRect().height) : null; })()`);
      return { dialog: '[data-testid="account-create-dialog"]', fields, wrapperH: wrapper };
    },
  },
  {
    id: "account-key-issued",
    marker: "密钥已签发",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/identity/accounts?fixture=1`, theme);
      await waitForSel(chrome, '[data-testid="identity-chapter"]', 12000);
      await clickVisible(chrome, '[data-testid="accounts-create"], [data-testid="accounts-create-page"]');
      await waitForSel(chrome, '[data-testid="account-create-dialog"]');
      await clickVisible(chrome, '[data-testid="account-create-kind-service"]');
      await pause(300);
      await typeField(chrome, '[data-testid="account-create-username"]', "svc-key");
      await clickVisible(chrome, '[data-testid="account-create-submit"]');
      await waitForSel(chrome, '[data-testid="account-create-issued-key-value"]', 10000);
      await clickTextIn(chrome, '[data-testid="account-create-dialog"]', "查看账号");
      await waitForSel(chrome, '[data-testid="account-head"]', 8000);
      await clickVisible(chrome, '[data-testid="account-section-security"]');
      await waitForSel(chrome, '[data-testid="account-key-issue"]', 8000);
      await clickVisible(chrome, '[data-testid="account-key-issue"]');
      await waitForSel(chrome, '[data-testid="account-key-issue-dialog"]');
      await typeField(chrome, '[data-testid="account-key-issue-label"]', "验收密钥");
      await clickVisible(chrome, '[data-testid="account-key-issue-confirm"]');
      await waitForSel(chrome, '[data-testid="account-key-issued-dialog"]', 8000);
      await waitForSel(chrome, '[data-testid="account-key-issued-plaintext"]', 4000);
      await pause(400);
      const fields = { issued: await fieldFacts(chrome, '[data-testid="account-key-issued-plaintext"]') };
      return { dialog: '[data-testid="account-key-issued-dialog"]', fields };
    },
  },
  {
    id: "account-reset-password",
    marker: "临时密码",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/identity/accounts/0032aff0-1111-4111-8111-0032aff00032?fixture=1`, theme);
      await waitForSel(chrome, '[data-testid="account-head"]', 12000);
      await clickVisible(chrome, '[data-testid="account-section-security"]');
      await waitForSel(chrome, '[data-testid="account-reset"]', 8000);
      await clickVisible(chrome, '[data-testid="account-reset"]');
      await waitForSel(chrome, '[data-testid="account-reset-dialog"]');
      await waitForSel(chrome, '[data-testid="account-reset-password"]', 5000);
      await pause(400);
      const fields = { resetPassword: await fieldFacts(chrome, '[data-testid="account-reset-password"]') };
      return { dialog: '[data-testid="account-reset-dialog"]', fields };
    },
  },
  {
    id: "bot-issued-key",
    marker: "密钥已签发",
    run: async (chrome, baseUrl, theme) => {
      await chrome.navigateWithStorage(`${baseUrl}/bots/ee6e29c9-1111-4111-8111-ee6e29c9ee6e?fixture=1`, theme);
      await waitForSel(chrome, '[data-testid="bot-page"]', 12000);
      await clickVisible(chrome, '[data-testid="bot-tab-keys"], [data-testid="bot-segment-keys"]');
      await waitForSel(chrome, '[data-testid="bot-keys"]', 8000);
      await clickVisible(chrome, '[data-testid="bot-key-issue"]');
      await waitForSel(chrome, '[data-testid="bot-issue-dialog"]');
      await typeField(chrome, '[data-testid="bot-issue-label"]', "验收密钥");
      await clickVisible(chrome, '[data-testid="bot-issue-confirm"]');
      await waitForSel(chrome, '[data-testid="bot-issued-dialog"]', 8000);
      await waitForSel(chrome, '[data-testid="bot-issued-plaintext"]', 4000);
      await pause(400);
      const fields = { issued: await fieldFacts(chrome, '[data-testid="bot-issued-plaintext"]') };
      return { dialog: '[data-testid="bot-issued-dialog"]', fields };
    },
  },
];

async function captureProducts(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        for (const state of PRODUCT_STATES) {
          await chrome.viewport(viewport.width, viewport.height);
          const result = await state.run(chrome, baseUrl, theme);
          await pause(300);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const dialogOpen = result.dialog
            ? await chrome.evaluate(`!!document.querySelector(${JSON.stringify(result.dialog)})`)
            : null;
          const dialogText = result.dialog
            ? await chrome.evaluate(`(() => { const el = document.querySelector(${JSON.stringify(result.dialog)}); return el ? (el.innerText || "").replace(/\\s+/g, " ").slice(0, 600) : ""; })()`)
            : null;
          const file = path.join(outDir, "shots", phase.id, "product", `${state.id}-${viewport.name}-${theme}-${locale.id}.png`);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          captures.push(recordShot({
            phase: phase.id,
            screen: state.id,
            viewport: viewport.name,
            theme,
            locale: locale.id,
            file: path.relative(outDir, file),
            facts: {
              ...facts,
              dialogOpen,
              dialogText,
              autofocus: result.autofocus ?? null,
              modelList: result.modelList ?? null,
              wrapperH: result.wrapperH ?? null,
              fields: result.fields,
            },
          }, buffer, png));
          console.log(`${phase.id} ${state.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

// ---- kit TUI harnesses (nsh test --target web screenshots) -----------------
function nshTestEnv() {
  const home = process.env.HOME ?? "";
  const stable = path.join(home, ".rustup/toolchains/stable-aarch64-apple-darwin/bin");
  const legacy = path.join(home, ".rustup/toolchains/1.100.1-aarch64-apple-darwin/bin");
  const rustBin = existsSync(stable) ? stable : legacy;
  return {
    ...process.env,
    PATH: `${path.join(home, ".cargo/bin")}:${path.join(home, ".local/bin")}:/opt/homebrew/opt/llvm/bin:${rustBin}:${process.env.PATH ?? ""}`,
    RUSTUP_TOOLCHAIN: existsSync(stable) ? "stable" : process.env.RUSTUP_TOOLCHAIN,
  };
}

const HARNESS_SHOTS = [
  ["p1-coverage", "Status tones/detail + PasswordInput reveal labels/error"],
  ["p1-batch2", "Item row/ItemGroup heading/ItemSeparator"],
  ["p1-batch3", "sg Listbox data items"],
  ["input-group", "sg InputGroup inline 36pt frame + addons"],
  ["p0", "sg NavStack state + explicit PageHeader"],
  ["toolbar-followup", "Toolbar overflow closed"],
  ["toolbar-overflow", "Toolbar overflow open (sg MenuSectionHeading)"],
];

async function captureHarnesses(phase) {
  const webDir = phase.id === "before" ? beforeWorktree : path.join(REPO, "web");
  const expected = phase.id === "before" ? baseCommit : codeCommitFull;
  const actual = execFileSync("git", ["-C", webDir, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
  if (actual !== expected) throw new Error(`harness worktree ${phase.id} HEAD ${actual} != expected ${expected}`);
  const out = path.join(outDir, "shots", phase.id, "harness");
  mkdirSync(out, { recursive: true });
  const testPath = path.join(webDir, "src/ui/kit/components/evidence-retained.tmp.test.tsx");
  const afterOnly = phase.id === "after";
  const shot = (id) => path.join(out, `${id}-1024-dark-zh.png`);
  const source = `import { expect, open, test } from "nsh/test";

const zh = { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, height: 900, colorScheme: "dark" as const };
const afterOnly = ${afterOnly ? "true" : "false"};

test("retained evidence: p1-coverage", async () => {
  const app = await open("./harness-p1-coverage.tsx", zh);
  await app.waitFor("id:password", { timeout: 15000 });
  if (afterOnly) {
    expect(app.accessibility("id:password-reveal")?.label).toBe("显示密码");
    expect(app.accessibility("id:status-ok")?.role).toBe("status");
    expect(app.accessibility("id:status-ok")?.label).toBe("在线");
    expect(app.accessibility("id:status-busy")?.busy).toBe(true);
    expect(app.texts()).toContain("刚刚检查");
    expect(app.accessibility("id:status-ok-dot")).toBeNull();
    expect(app.shows("id:status-ok-dot")).toBe(true);
    expect(app.accessibility("id:status-empty")?.label ?? "").toBe("");
  } else {
    expect(app.accessibility("id:password-toggle")?.label).toBe("显示密码");
    expect(app.accessibility("id:status-success")?.role).toBe("status");
    expect(app.texts()).not.toContain("刚刚检查");
    expect(app.accessibility("id:status-empty")?.label).toBe("状态");
  }
  await app.screenshot(${JSON.stringify(shot("p1-coverage"))});
});

test("retained evidence: p1-batch2", async () => {
  const app = await open("./harness-p1-batch2.tsx", zh);
  await app.waitFor("id:item-readout", { timeout: 15000 });
  if (afterOnly) {
    expect(app.accessibility("id:item-group")?.role).toBe("group");
    expect(app.accessibility("id:item-row")?.role).toBe("button");
    expect(app.accessibility("id:item-row")?.selected).toBe(true);
    expect(app.texts()).toContain("今日");
  } else {
    expect(app.accessibility("id:item-group")?.role).toBe("list");
    expect(app.shows("id:item-open")).toBe(true);
    expect(app.texts()).not.toContain("今日");
  }
  await app.screenshot(${JSON.stringify(shot("p1-batch2"))});
});

test("retained evidence: p1-batch3", async () => {
  const app = await open("./harness-p1-batch3.tsx", zh);
  await app.waitFor("id:listbox-single", { timeout: 15000 });
  expect(app.accessibility("id:listbox-single")?.role).toBe("listbox");
  if (afterOnly) {
    expect(app.shows("id:listbox-uncontrolled")).toBe(false);
    expect(app.texts()).toContain("未读");
    expect(app.texts()).toContain("受限");
    expect(app.accessibility("id:listbox-single >> role:option[受限]")?.disabled).toBe(true);
  } else {
    expect(app.shows("id:listbox-uncontrolled")).toBe(true);
    expect(app.texts()).not.toContain("受限");
  }
  await app.screenshot(${JSON.stringify(shot("p1-batch3"))});
});

test("retained evidence: input-group", async () => {
  const app = await open("./harness-input-group.tsx", zh);
  await app.waitFor("id:group-search", { timeout: 15000 });
  const group = app.layout("id:group-search");
  if (afterOnly) {
    expect(group.height).toBe(36);
    expect(app.viewStyle("id:group-search")?.cornerRadii).toEqual([11, 11, 11, 11]);
    expect(app.shows("id:group-invalid")).toBe(false);
    expect(app.accessibility("id:group-action-button")?.label).toBe("检查");
    await app.type("id:group-search-input", "abc");
    await app.waitFor("text:/查询=abc/");
  } else {
    expect(group.height).toBe(34);
    expect(app.shows("id:group-invalid")).toBe(true);
    expect(app.accessibility("id:group-action-button")?.label).toBe("清除");
  }
  await app.screenshot(${JSON.stringify(shot("input-group"))});
});

test("retained evidence: p0", async () => {
  const app = await open("./harness-p0.tsx", zh);
  await app.waitFor("id:toggle-readout", { timeout: 15000 });
  await app.press("id:nav-external-push-detail");
  await app.waitFor("text:routes=首页,详情");
  if (afterOnly) {
    expect(app.shows("id:standalone-header-title")).toBe(true);
    expect(app.accessibility("id:standalone-header-title")?.role).toBe("header");
    expect(app.accessibility("id:standalone-header-title")?.level).toBe(1);
    expect(app.shows("id:nav-page-detail-back")).toBe(true);
    expect(app.accessibility("id:nav-page-detail-back")?.label).toBe("返回");
  } else {
    expect(app.shows("id:standalone-header-title")).toBe(false);
    expect(app.shows("id:standalone-header")).toBe(true);
  }
  await app.screenshot(${JSON.stringify(shot("p0"))});
});

test("retained evidence: toolbar overflow", async () => {
  const app = await open("./harness-toolbar-followup.tsx", zh);
  await app.waitFor("id:followup-readout", { timeout: 15000 });
  await app.waitUntil(() => app.shows("id:followup-overflow"), { timeout: 5000 });
  await app.screenshot(${JSON.stringify(shot("toolbar-followup"))});
  await app.press("id:followup-overflow");
  await app.waitFor("label:加粗菜单", { timeout: 5000 });
  if (afterOnly) {
    expect(app.texts()).toContain("更多工具");
    expect(app.accessibility("role:header[更多工具]")?.role).toBe("header");
    expect(app.accessibility("role:header[更多工具]")?.level).toBe(3);
    expect(app.accessibility("role:menuitem[更多工具]")).toBeNull();
  } else {
    expect(app.texts()).not.toContain("更多工具");
    expect(app.accessibility("role:header[更多工具]")).toBeNull();
  }
  expect(app.texts()).toContain("清空格式");
  await app.screenshot(${JSON.stringify(shot("toolbar-overflow"))});
});
`;
  writeFileSync(testPath, source);
  try {
    const result = spawnSync("nsh", ["test", "--target", "web", "src/ui/kit/components/evidence-retained.tmp.test.tsx"], {
      cwd: webDir,
      env: nshTestEnv(),
      encoding: "utf8",
    });
    if (result.status !== 0) throw new Error(`harness screenshot test failed (${phase.id}): ${result.stdout}\n${result.stderr}`);
  } finally {
    rmSync(testPath, { force: true });
  }
  for (const [id, expectedText] of HARNESS_SHOTS) {
    const file = shot(id);
    if (!existsSync(file)) throw new Error(`harness screenshot missing: ${file}`);
    const buffer = readFileSync(file);
    const png = decodePng(buffer);
    captures.push(recordShot({ phase: phase.id, screen: `harness-${id}`, viewport: "1024", theme: "dark", locale: "zh", file: path.relative(outDir, file), facts: { harness: true, expectedText, bytes: buffer.length }, harness: true }, buffer, png));
    console.log(`${phase.id} harness-${id} 1024 dark zh luma=${png.averageLuminance.toFixed(3)}`);
  }
}

// ---- changed-file coverage -------------------------------------------------
const REGISTRANT = "walnut604";
const CAPTURE_DATE = "2026-12-23";

const EXEMPTIONS = {
  "openspec/changes/keel-sg-component-migration/s3-b0-retained-upstream-register.md": ["type 1", "Register §2.1 disposition update and counts (consumed=46/migrating=1/retained=0/waiting=0); documentation only, no runtime surface."],
  "openspec/changes/keel-sg-retained-migration/design.md": ["type 1", "OpenSpec change design for this migration PR; documentation only, no runtime surface."],
  "openspec/changes/keel-sg-retained-migration/proposal.md": ["type 1", "OpenSpec change proposal for this migration PR; documentation only, no runtime surface."],
  "openspec/changes/keel-sg-retained-migration/tasks.md": ["type 1", "OpenSpec change tasks for this migration PR; documentation only, no runtime surface."],
  "openspec/changes/keel-sg-retained-migration/specs/solid-glass-retained-migration/spec.md": ["type 1", "OpenSpec change spec delta for this migration PR; documentation only, no runtime surface."],
  "scripts/kit-disposition.mjs": ["type 1", "Tooling guard: RETAINED emptied (five entries removed), LEGACY_COMPOUND_EXPORTS extended for input-group/item/listbox; kit-disposition --self-test PASS and --web web reports clean (consumed=46/migrating=1/retained=0/waiting=0)."],
  "site/citations.lock.json": ["type 1", "Generated citation lock refreshed for the shifted settings.tsx anchor (6672 -> 6666, blank line after the InputGroup removal); node site/scripts/check-citations.mjs PASS (1506 citations)."],
  "site/docs/harness/plugins/index.md": ["type 1", "Site documentation citation anchor refresh (settings.tsx:6672 -> :6666); node site/scripts/check-citations.mjs PASS; documentation only, no product pixels."],
  "site/docs/zh/harness/plugins/index.md": ["type 1", "Site documentation citation anchor refresh (settings.tsx:6672 -> :6666); node site/scripts/check-citations.mjs PASS; documentation only, no product pixels."],
  "web/kit/ComponentsCanvas.test.tsx": ["type 1", "Test-only change: InputGroup canvas assertions follow the sg icon-only group button (accessible label 检查, 34pt input inside the 36pt inline frame)."],
  "web/kit/InputGroupPreview.test.tsx": ["type 1", "Test-only change: InputGroup standalone preview assertions for the sg inline form (labels api.example.test / 检查, 34pt input)."],
  "web/kit/ComponentsPreview.tsx": ["type 1", "Standalone ComponentsPreview host (web/kit/App.tsx, not in the packaged product bundle); InputGroupPreview renders the sg inline form; ComponentsCanvas.test.tsx covers it."],
  "web/kit/kit-registry.generated.tsx": ["type 1", "Generated beside its input by web/kit/gen-registry.mjs; --check PASS (kit+preview+pages byte-identical after the new PageHeader entry and removed legacy exports)."],
  "web/kit/preview/components-canvas.tsx": ["type 1", "Standalone preview renderer (not in the product bundle); preview-manifest/ComponentsCanvas tests cover the sg InputGroup orientations."],
  "web/kit/preview/preview-manifest.tsx": ["type 1", "Metadata for the standalone ComponentsPreview host (web/preview-app.tsx); the product bundle mounts the kit-only gallery. gen-registry --check + preview-boundary prove manifest/registry/page coverage consistency."],
  "web/kit/preview/preview-manifest.test.ts": ["type 1", "Test-only change: InputGroup variants inline/stacked replace the old sm/default/lg/field size ladder."],
  "web/kit/preview/shadcn-nsh-coverage.md": ["type 1", "Documentation only: coverage inventory rows updated for the sg-v2.2.0 re-exports (item/listbox/password-input/input-group/nav-stack/status/toolbar) and deleted compound names; no runtime surface."],
  "web/src/ui/kit/components/harness-p1-batch3-boundary.tsx": ["type 2", "Deleted harness: the old Listbox split harnesses (boundary/nav/dynamic) were consolidated into harness-p1-batch3.tsx on the sg data-items contract; the consolidated harness screenshots cover it."],
  "web/src/ui/kit/components/harness-p1-batch3-dynamic.tsx": ["type 2", "Deleted harness: the old Listbox split harnesses (boundary/nav/dynamic) were consolidated into harness-p1-batch3.tsx on the sg data-items contract; the consolidated harness screenshots cover it."],
  "web/src/ui/kit/components/harness-p1-batch3-nav.tsx": ["type 2", "Deleted harness: the old Listbox split harnesses (boundary/nav/dynamic) were consolidated into harness-p1-batch3.tsx on the sg data-items contract; the consolidated harness screenshots cover it."],
  "web/src/ui/kit/components/input-group.test.tsx": ["type 1", "Test-only change: rewritten for the sg InputGroup inline/stacked contract (36pt frame, addon suffix, icon button label, disabled gap, Combobox slots); nsh test input-group.test.tsx 5/5 PASS."],
  "web/src/ui/kit/components/p0.test.tsx": ["type 1", "Test-only change: rewritten for sg NavStack state/onChange(event.routes) and explicit PageHeader headers; nsh test p0.test.tsx 3/3 PASS."],
  "web/src/ui/kit/components/p1-batch2.test.tsx": ["type 1", "Test-only change: Item assertions rewritten to the sg row/ItemGroup/ItemSeparator contract; nsh test p1-batch2.test.tsx 3/3 PASS."],
  "web/src/ui/kit/components/p1-batch3.test.tsx": ["type 1", "Test-only change: Listbox assertions rewritten to the sg data-items keyboard/selection contract; nsh test p1-batch3.test.tsx 5/5 PASS."],
  "web/src/ui/kit/components/p1-coverage.test.tsx": ["type 1", "Test-only change: PasswordInput/Status assertions rewritten to sg controlled/reveal labels and sg tones; nsh test p1-coverage.test.tsx 3/3 PASS."],
  "web/src/ui/kit/components/toolbar-followup.test.tsx": ["type 1", "Test-only change: adds the sg MenuSectionHeading role=header (never menuitem) assertion; nsh test toolbar-followup.test.tsx 3/3 PASS."],
};

function shotPath(phase, kind, name, viewport = "1024", theme = "dark", locale = "zh") {
  if (kind === "kit") return `shots/${phase}/kit/${name}-${viewport}-${theme}-${locale}.png`;
  if (kind === "matrix") return `shots/${phase}/matrix/${name}-${viewport}-${theme}-${locale}.png`;
  if (kind === "harness") return `shots/${phase}/harness/${name}-1024-dark-zh.png`;
  return `shots/${phase}/product/${name}-${viewport}-${theme}-${locale}.png`;
}

const VISUAL_MAP = {
  "web/src/ui/kit/components/status.tsx": { screens: ["kit-status"], kind: "kit", name: "status" },
  "web/src/ui/kit/components/password-input.tsx": { screens: ["kit-password-input"], kind: "kit", name: "password-input" },
  "web/src/ui/kit/components/listbox.tsx": { screens: ["kit-listbox"], kind: "kit", name: "listbox" },
  "web/src/ui/kit/components/item.tsx": { screens: ["kit-item"], kind: "kit", name: "item" },
  "web/src/ui/kit/components/input-group.tsx": { screens: ["kit-input-group"], kind: "kit", name: "input-group" },
  "web/src/ui/kit/components/nav-stack.tsx": { screens: ["kit-nav-stack", "kit-nav-page", "kit-page-header"], kind: "kit", name: "nav-stack" },
  "web/src/ui/kit/components/toolbar.tsx": { screens: ["kit-toolbar-overflow", "kit-toolbar"], kind: "kit", name: "toolbar-overflow" },
  "web/src/ui/kit/components/harness-p1-coverage.tsx": { screens: ["harness-p1-coverage"], kind: "harness", name: "p1-coverage" },
  "web/src/ui/kit/components/harness-p1-batch2.tsx": { screens: ["harness-p1-batch2"], kind: "harness", name: "p1-batch2" },
  "web/src/ui/kit/components/harness-p1-batch3.tsx": { screens: ["harness-p1-batch3"], kind: "harness", name: "p1-batch3" },
  "web/src/ui/kit/components/harness-input-group.tsx": { screens: ["harness-input-group"], kind: "harness", name: "input-group" },
  "web/src/ui/kit/components/harness-p0.tsx": { screens: ["harness-p0"], kind: "harness", name: "p0" },
  "web/src/ui/kit/components/harness-toolbar-followup.tsx": { screens: ["harness-toolbar-followup", "harness-toolbar-overflow"], kind: "harness", name: "toolbar-overflow" },
  "web/kit/KitGallery.tsx": { screens: ["kit"], kind: "matrix", name: "kit" },
  "web/kit/kit-manifest.tsx": { screens: ["kit", "kit-page-header", "kit-nav-page"], kind: "matrix", name: "kit" },
  "web/src/screens/settings.tsx": { screens: ["settings-models", "provider-config-dialog", "provider-add-browse", "provider-add-credential", "provider-add-models"], kind: "product", name: "provider-add-models" },
  "web/src/screens/settings-credential.tsx": { screens: ["provider-config-dialog"], kind: "product", name: "provider-config-dialog" },
  "web/src/screens/books/accounts.tsx": { screens: ["account-create-human", "account-create-service-issued", "account-key-issued", "account-reset-password"], kind: "product", name: "account-key-issued" },
  "web/src/screens/books/bots.tsx": { screens: ["bot-issued-key"], kind: "product", name: "bot-issued-key" },
};

function coverageFor(file) {
  if (EXEMPTIONS[file]) return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/")) return { kind: "exempt", exemptionType: "type 1", proof: "Documentation/spec/tasks only for this migration PR; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (/\.(test|harness)\.(tsx?|ts)$/.test(file) || /\.test\.(tsx?|ts)$/.test(file)) {
    return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only; the production component or screen it pins is covered by its own row.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  const mapping = VISUAL_MAP[file];
  if (!mapping) return { kind: "uncovered", screens: [] };
  const shot = (phase) => (mapping.kind === "harness"
    ? shotPath(phase, "harness", mapping.name)
    : shotPath(phase, mapping.kind === "matrix" ? "matrix" : mapping.kind, mapping.name, "1024", "dark", "zh"));
  return {
    kind: "visual",
    screens: mapping.screens,
    before: shot("before"),
    after: shot("after"),
    representative: mapping.kind === "harness" ? `harness-${mapping.name}` : mapping.kind === "matrix" ? mapping.name : mapping.kind === "kit" ? `kit-${mapping.name}` : mapping.name,
    registrant: REGISTRANT,
    date: CAPTURE_DATE,
    note: `Captured pair for ${mapping.screens.join(", ")}; representative ${mapping.kind === "harness" ? "kit harness state (1024 dark zh)" : mapping.kind === "matrix" ? "kit matrix page (1024 dark zh)" : mapping.kind === "kit" ? "kit component card (1024 dark zh)" : "product dialog state (1024 dark zh)"}.`,
  };
}

function escapeHtml(value) {
  return String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${String(entry.exemptionType ?? entry.type ?? "").replace(/^type\s+/i, "")}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td><td>${escapeHtml(entry.kind === "visual" ? entry.before : "")}</td></tr>`).join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups].map(([key, list]) => `<tr><td><code>${escapeHtml(key)}</code></td>${list.map((capture) => `<td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.viewport} · ${capture.theme} · ${capture.locale} · ${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td>`).join("")}</tr>`).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>S3 retained-5 migration — before/after evidence</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; word-break:break-word; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; } img { width:100%; max-width:320px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:10px; margin-top:4px; }
</style></head>
<body>
<h1>S3 retained-5 migration — before/after evidence</h1>
<p class="muted">Change <code>keel-sg-retained-migration</code> (#528). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (Keel-owned retained components), after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (sg-v2.2.0 direct re-exports + migrated product call sites + sg MenuSectionHeading). Generated ${escapeHtml(report.generatedAt)}; <code>sg-v2.2.0</code> consumed as-is.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">codeCommit</span><b>${escapeHtml(String(report.codeCommit ?? "").slice(0, 8))}</b></div>
  <div class="card"><span class="muted">headCommit</span><b>${escapeHtml(String(report.headCommit ?? "").slice(0, 8))}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Captures</h2>
<table><thead><tr><th>phase/screen</th><th>shots</th></tr></thead><tbody>${shotRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof/note</th><th>representative before</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

// ---- assertions over the captured facts ------------------------------------
function byKeyMap() {
  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);
  return byKey;
}

function cardAt(byKey, phase, id, viewport = "1024", theme = "dark") {
  const capture = byKey.get(`${phase}/kit-${id}/${viewport}/${theme}/zh`);
  return capture ? capture.facts.card : null;
}

function productAt(byKey, phase, id, viewport = "1024", theme = "dark", locale = "zh") {
  return byKey.get(`${phase}/${id}/${viewport}/${theme}/${locale}`) || null;
}

function captureVerdict(phases) {
  const byKey = byKeyMap();
  const failed = [];
  const check = (name, pass, detail) => { note(name, pass, detail); if (!pass) failed.push(name); };

  // 1. per-capture structural assertions
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    if (capture.harness) {
      check(`${label}: harness state reached (assertions inside the nsh web test passed)`, capture.width > 200 && capture.height > 200 && capture.bytes > 2000, `bytes=${capture.bytes} size=${capture.width}x${capture.height} ${facts.expectedText}`);
      check(`${label}: harness captured in dark (colorScheme dark, luma < 0.2)`, capture.averageLuminance < 0.2, `luma=${capture.averageLuminance}`);
      continue;
    }
    check(`${label}: screen rendered with body text`, facts.textLength > 80, `textLength=${facts.textLength} lang=${facts.lang}`);
    check(`${label}: <html lang> matches capture locale`, facts.lang === "zh-CN", `lang=${facts.lang || "(missing)"}`);
    check(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    if (capture.screen.startsWith("kit")) {
      check(`${label}: kit gallery mounted`, facts.hasKit, `kit=${facts.hasKit}`);
      if (capture.screen.startsWith("kit-") && capture.screen !== "kit-toolbar-overflow") {
        check(`${label}: named component card exists in the DOM`, facts.namedComponent === true, `named=${facts.namedComponent === true}`);
      }
    }
    if (capture.screen === "settings-models" || capture.screen.startsWith("provider-")) {
      check(`${label}: settings page mounted`, facts.hasSettingsPage === true, `settings=${facts.hasSettingsPage}`);
    }
    if (capture.screen !== "settings-models" && !capture.screen.startsWith("kit") && !capture.harness) {
      check(`${label}: dialog open at capture`, facts.dialogOpen === true, `dialogOpen=${facts.dialogOpen}`);
    }
  }

  // 2. theme pairs (non-harness): differ and light brighter than dark
  const lumaGroups = new Map();
  for (const capture of captures) {
    if (capture.harness) continue;
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    const light = pair.light;
    const dark = pair.dark;
    if (!light || !dark) { check(`${key}: light and dark captures exist`, false, "missing pair"); continue; }
    check(`${key}: light and dark screenshots differ`, light.sha256 !== dark.sha256, `${light.sha256.slice(0, 10)} != ${dark.sha256.slice(0, 10)}`);
    check(`${key}: light is brighter than dark`, light.averageLuminance > dark.averageLuminance + 0.08, `light=${light.averageLuminance} dark=${dark.averageLuminance}`);
  }

  // 3. before/after pair diff counts
  const diffCounts = new Map();
  const identicalCells = new Map();
  for (const capture of captures) {
    if (capture.phase !== "before") continue;
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!after) { check(`pair/${capture.screen}/${capture.viewport}/${capture.theme}: matching after capture exists`, false, "missing"); continue; }
    if (after.sha256 !== capture.sha256) diffCounts.set(capture.screen, (diffCounts.get(capture.screen) ?? 0) + 1);
    else identicalCells.set(capture.screen, (identicalCells.get(capture.screen) ?? 0) + 1);
  }
  // settings-models is the unchanged route context (its changed dialogs are
  // the provider-* states); harness-toolbar-followup (closed overflow) is the
  // same bar in both builds — the open popup harness-toolbar-overflow differs.
  const expectedDiffScreens = [
    ...KIT_CARD_IDS.filter((id) => id !== "toolbar").map((id) => `kit-${id}`),
    "kit", "kit-toolbar-overflow",
    ...PRODUCT_STATES.map((state) => state.id).filter((id) => id !== "settings-models"),
    ...HARNESS_SHOTS.map(([id]) => `harness-${id}`).filter((id) => id !== "harness-toolbar-followup"),
  ];
  for (const screen of expectedDiffScreens) {
    const total = captures.filter((c) => c.phase === "before" && c.screen === screen).length;
    check(`screen ${screen} exercises migrated pixels (before/after differ)`, (diffCounts.get(screen) ?? 0) > 0, `differing cells=${diffCounts.get(screen) ?? 0}/${total}`);
  }

  // 4. kit card DOM assertions (after = sg contract; before = old Keat contract; non-vacuous)
  const statusAfter = cardAt(byKey, "after", "status");
  const statusBefore = cardAt(byKey, "before", "status");
  check("after kit-status: sg Status renders role=status rows with detail and no 状态 fallback for the empty label",
    !!statusAfter && (statusAfter.roles.status ?? 0) >= 3 && statusAfter.text.includes("刚刚检查") && !statusAfter.labels.includes("状态"),
    `roles=${JSON.stringify(statusAfter?.roles)} detail=${statusAfter?.text.includes("刚刚检查")} text=${statusAfter?.text?.slice(0, 80)}`);
  check("before kit-status: Keel Status has no detail and falls back to 状态 for the empty label",
    !!statusBefore && (statusBefore.roles.status ?? 0) === 2 && !statusBefore.text.includes("刚刚检查") && statusBefore.labels.includes("状态"),
    `roles=${JSON.stringify(statusBefore?.roles)} labels=${JSON.stringify(statusBefore?.labels?.slice(-3))}`);

  const pwAfter = cardAt(byKey, "after", "password-input");
  const pwBefore = cardAt(byKey, "before", "password-input");
  check("after kit-password-input: sg PasswordInput keeps masked inputs at 34pt with the reveal IconButton and error line",
    !!pwAfter && pwAfter.inputs.length === 4 && pwAfter.inputs.every((i) => i.type === "password" && i.h === 34) && (pwAfter.roles.button ?? 0) >= 4 && pwAfter.labels.includes("显示密码") && pwAfter.text.includes("密码太短"),
    `inputs=${JSON.stringify(pwAfter?.inputs)} roles=${JSON.stringify(pwAfter?.roles)}`);
  check("before kit-password-input: Keel PasswordInput was an InputGroup group at 26pt with 8 buttons and no visible error line",
    !!pwBefore && pwBefore.inputs.every((i) => i.h <= 26) && (pwBefore.roles.group ?? 0) >= 4 && (pwBefore.roles.button ?? 0) >= 8 && !pwBefore.text.includes("密码太短"),
    `inputs=${JSON.stringify(pwBefore?.inputs)} roles=${JSON.stringify(pwBefore?.roles)}`);

  const lbAfter = cardAt(byKey, "after", "listbox");
  const lbBefore = cardAt(byKey, "before", "listbox");
  check("after kit-listbox: sg Listbox data items draw group headings, the selected pane and the empty line",
    !!lbAfter && (lbAfter.roles.heading ?? 0) >= 4 && lbAfter.selected >= 2 && (lbAfter.roles.option ?? 0) >= 6 && lbAfter.headings.some((h) => h.text === "排序") && lbAfter.labels.includes("No options"),
    `roles=${JSON.stringify(lbAfter?.roles)} selected=${lbAfter?.selected} headings=${JSON.stringify(lbAfter?.headings)}`);
  check("before kit-listbox: Keel Listbox drew role=list groups with no heading elements and no selected pane",
    !!lbBefore && (lbBefore.roles.heading ?? 0) === 0 && (lbBefore.roles.group ?? 0) >= 4 && lbBefore.selected === 0 && !lbBefore.labels.includes("No options"),
    `roles=${JSON.stringify(lbBefore?.roles)} selected=${lbBefore?.selected}`);

  const itemAfter = cardAt(byKey, "after", "item");
  const itemBefore = cardAt(byKey, "before", "item");
  check("after kit-item: sg Item renders every row as a pressable role=button with selected/disabled state",
    !!itemAfter && (itemAfter.roles.button ?? 0) >= 3 && itemAfter.selected >= 1 && itemAfter.disabled >= 1 && itemAfter.text.includes("龙骨运行时"),
    `roles=${JSON.stringify(itemAfter?.roles)} selected=${itemAfter?.selected} disabled=${itemAfter?.disabled}`);
  check("before kit-item: Keel Item was a static compound list (one nested button, no row buttons)",
    !!itemBefore && (itemBefore.roles.button ?? 0) === 1 && itemBefore.selected === 0,
    `roles=${JSON.stringify(itemBefore?.roles)}`);

  const igAfter = cardAt(byKey, "after", "item-group");
  const igBefore = cardAt(byKey, "before", "item-group");
  check("after kit-item-group: sg ItemGroup is role=group with the 今日 heading and Item rows",
    !!igAfter && (igAfter.roles.group ?? 0) >= 3 && igAfter.headings.some((h) => h.text === "今日") && (igAfter.roles.button ?? 0) >= 3 && igAfter.text.includes("今日"),
    `roles=${JSON.stringify(igAfter?.roles)} headings=${JSON.stringify(igAfter?.headings)}`);
  check("before kit-item-group: Keel ItemGroup was role=list with no heading element and a nested 关注 button only",
    !!igBefore && (igBefore.roles.list ?? 0) >= 3 && (igBefore.roles.heading ?? 0) === 0 && igBefore.text.includes("空闲"),
    `roles=${JSON.stringify(igBefore?.roles)}`);

  const inputAfter = cardAt(byKey, "after", "input-group");
  const inputBefore = cardAt(byKey, "before", "input-group");
  check("after kit-input-group: sg InputGroup renders real inline input + stacked textarea controls and icon button",
    !!inputAfter && inputAfter.inputs.length >= 4 && inputAfter.inputs.some((i) => i.tag === "INPUT" && i.h === 30) && inputAfter.labels.includes("检查") && inputAfter.labels.includes("最多 200 字") && (inputAfter.roles.button ?? 0) >= 2,
    `inputs=${JSON.stringify(inputAfter?.inputs)} roles=${JSON.stringify(inputAfter?.roles)}`);
  check("before kit-input-group: the legacy gallery rendered an inventory-only placeholder with no inputs",
    !!inputBefore && inputBefore.inputs.length === 0 && inputBefore.text.includes("inventory-only"),
    `inputs=${JSON.stringify(inputBefore?.inputs)} text=${inputBefore?.text?.slice(0, 80)}`);

  const navAfter = cardAt(byKey, "after", "nav-stack");
  const navBefore = cardAt(byKey, "before", "nav-stack");
  check("after kit-nav-stack: sg NavStack pages use explicit sg PageHeader headers (role=heading level 1) and no painted back button",
    !!navAfter && navAfter.headings.some((h) => h.text === "工作区" && h.level === "1") && !navAfter.labels.includes("返回") && (navAfter.roles.heading ?? 0) >= 3,
    `headings=${JSON.stringify(navAfter?.headings)} labels=${JSON.stringify(navAfter?.labels?.slice(0, 12))}`);
  check("before kit-nav-stack: Keel NavStack drew its own 返回 header buttons and no heading elements",
    !!navBefore && navBefore.headings.length === 0 && navBefore.labels.includes("返回") && (navBefore.roles.button ?? 0) >= 2,
    `headings=${JSON.stringify(navBefore?.headings)} roles=${JSON.stringify(navBefore?.roles)}`);

  const pageHeaderAfter = cardAt(byKey, "after", "page-header");
  const navPageAfter = cardAt(byKey, "after", "nav-page");
  check("after kit-page-header: sg PageHeader card exists with its role=heading level 1 title and eyebrow",
    !!pageHeaderAfter && pageHeaderAfter.headings.some((h) => h.text === "发布流水线" && h.level === "1") && pageHeaderAfter.text.includes("概览"),
    `headings=${JSON.stringify(pageHeaderAfter?.headings)} text=${pageHeaderAfter?.text?.slice(0, 80)}`);
  check("after kit-nav-page: sg NavPage card exists with the caller-supplied PageHeader heading",
    !!navPageAfter && (navPageAfter.headings ?? []).length >= 1 && navPageAfter.labels.includes("页面标题"),
    `headings=${JSON.stringify(navPageAfter?.headings)} labels=${JSON.stringify(navPageAfter?.labels?.slice(0, 10))}`);
  check("before kit: no PageHeader/NavPage manifest entries existed in the legacy gallery",
    missingCards.before.includes("page-header") && missingCards.before.includes("nav-page"),
    `missing before=${JSON.stringify(missingCards.before)}`);

  // 5. MenuSectionHeading in the toolbar overflow popup (all 8 kit cells)
  let overflowAfterOk = true;
  let overflowBeforeOk = true;
  for (const viewport of VIEWPORTS) for (const theme of THEMES) {
    const after = byKey.get(`after/kit-toolbar-overflow/${viewport.name}/${theme}/zh`);
    const before = byKey.get(`before/kit-toolbar-overflow/${viewport.name}/${theme}/zh`);
    const af = after?.facts?.overflow;
    const bf = before?.facts?.overflow;
    if (!af || af.found !== true || af.heading?.role !== "heading" || af.heading?.level !== "3" || af.heading?.text !== "更多工具" || (af.menuRoles ?? 0) < 1) overflowAfterOk = false;
    if (!bf || bf.heading !== null || (bf.menuRoles ?? 0) < 1) overflowBeforeOk = false;
  }
  check("after kit-toolbar-overflow: sg MenuSectionHeading is the heading row (role=heading level 3, 更多工具) inside the menu", overflowAfterOk, `cells=${VIEWPORTS.length * THEMES.length} checked; sample=${JSON.stringify(byKey.get("after/kit-toolbar-overflow/1024/dark/zh")?.facts?.overflow)}`);
  check("before kit-toolbar-overflow: the hand-rolled Keel Text heading had no heading role or level", overflowBeforeOk, `cells=${VIEWPORTS.length * THEMES.length} checked; sample=${JSON.stringify(byKey.get("before/kit-toolbar-overflow/1024/dark/zh")?.facts?.overflow)}`);

  // 6. product state facts (after = sg contract; before = old Keel contract)
  const productFieldCheck = (stateId, predicate) => {
    for (const viewport of VIEWPORTS) for (const theme of THEMES) for (const locale of LOCALES) {
      const before = productAt(byKey, "before", stateId, viewport.name, theme, locale.id);
      const after = productAt(byKey, "after", stateId, viewport.name, theme, locale.id);
      if (!before || !after) return { ok: false, detail: `missing capture ${stateId} ${viewport.name}/${theme}/${locale.id}` };
      const verdict = predicate({ before: before.facts, after: after.facts, viewport: viewport.name, theme });
      if (!verdict.ok) return { ok: false, detail: `${stateId} ${viewport.name}/${theme}: ${verdict.detail}` };
    }
    return { ok: true, detail: `${VIEWPORTS.length * THEMES.length * LOCALES.length} cells checked` };
  };

  const checkProduct = (stateId, predicate) => {
    const result = productFieldCheck(stateId, predicate);
    check(`product ${stateId}: migrated InputGroup/Input facts hold before vs after`, result.ok, result.detail);
  };

  checkProduct("settings-models", ({ after }) => ({ ok: after.text.includes("模型接入"), detail: `text=${after.text?.slice(0, 60)}` }));
  checkProduct("provider-config-dialog", ({ before, after }) => {
    const a = after.fields?.configModel;
    const b = before.fields?.configModel;
    const ak = after.fields?.configKey;
    const bk = before.fields?.configKey;
    const ok = a && b && ak && bk
      && a.inputH === 34 && a.parentH === 36 && a.parentRole === null
      && b.inputH === 32 && b.parentRole === "group"
      && ak.inputH === 34 && ak.parentH === 36 && ak.parentRole === null && String(ak.parentTestId || "").endsWith("-field")
      && bk.inputH !== 34 && bk.parentRole === "group"
      && after.fields.configSaveAria === "保存服务密钥" && String(after.dialogText || "").includes("添加模型")
      && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `afterModel=${JSON.stringify(a)} beforeModel=${JSON.stringify(b)} afterKey=${JSON.stringify(ak)} beforeKey=${JSON.stringify(bk)}` };
  });
  checkProduct("provider-add-browse", ({ before, after }) => {
    const a = after.fields?.search;
    const b = before.fields?.search;
    const ok = a && b && a.inputH === 34 && a.parentH === 36 && a.parentTestId === "provider-add-search-field"
      && b.inputH === 32 && b.parentH === 34 && b.parentTestId === null
      && after.autofocus === true && before.autofocus === true
      && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)} autofocus=${before.autofocus}/${after.autofocus}` };
  });
  checkProduct("provider-add-credential", ({ before, after }) => {
    const a = after.fields?.cred;
    const b = before.fields?.cred;
    const ok = a && b && a.inputH === 34 && a.parentH === 36 && a.inputType === "password"
      && b.inputH !== 34 && b.parentRole === "group"
      && after.fields.saveAria === "保存服务密钥" && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)}` };
  });
  checkProduct("provider-add-models", ({ before, after }) => {
    const a = after.fields?.model;
    const b = before.fields?.model;
    const ok = a && b && a.inputH === 34 && a.parentH === 36 && a.parentRole === null
      && b.inputH === 32 && b.parentRole === "group"
      && after.modelList === true && before.modelList === true
      && String(after.dialogText || "").includes("选择模型") && String(after.dialogText || "").includes("添加模型")
      && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)} modelList=${before.modelList}/${after.modelList}` };
  });
  checkProduct("account-create-human", ({ before, after }) => {
    const a = after.fields?.pw;
    const b = before.fields?.pw;
    const ok = a && b && a.inputH === 34 && a.parentH === 36 && a.parentRole === null
      && b.inputH === 32 && b.parentH === 34 && b.parentRole === "group"
      && String(after.dialogText || "").includes("创建账号") && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)}` };
  });
  checkProduct("account-create-service-issued", ({ before, after }) => {
    const a = after.fields?.issued;
    const b = before.fields?.issued;
    const ok = a && b && a.readOnly === true && b.readOnly === true
      && a.value.startsWith("keel_svc_") && b.value.startsWith("keel_svc_")
      && a.inputH === 34 && a.parentH === 36 && a.parentRole === null && String(a.parentTestId || "").endsWith("-field")
      && b.inputH !== 34 && b.parentRole === "group" && b.parentTestId === "account-create-issued-key"
      && after.wrapperH === 36 && before.wrapperH !== 36 && before.wrapperH !== null
      && String(after.dialogText || "").includes("账号已创建") && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} wrapper=${after.wrapperH} before=${JSON.stringify(b)} wrapper=${before.wrapperH}` };
  });
  checkProduct("account-key-issued", ({ before, after }) => {
    const a = after.fields?.issued;
    const b = before.fields?.issued;
    const ok = a && b && a.readOnly === true && b.readOnly === true
      && a.value.startsWith("keel_svc_") && a.inputH === 34 && a.parentH === 36 && a.parentRole === null && String(a.parentTestId || "").endsWith("-field")
      && b.inputH === 32 && b.parentH === 34 && b.parentRole === "group"
      && String(after.dialogText || "").includes("密钥已签发") && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)}` };
  });
  checkProduct("account-reset-password", ({ before, after }) => {
    const a = after.fields?.resetPassword;
    const b = before.fields?.resetPassword;
    const ok = a && b && a.inputH === 34 && a.parentH === 36 && a.parentRole === null && a.valueLen > 0
      && b.inputH === 32 && b.parentH === 34 && b.parentRole === "group"
      && String(after.dialogText || "").includes("临时密码") && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)}` };
  });
  checkProduct("bot-issued-key", ({ before, after }) => {
    const a = after.fields?.issued;
    const b = before.fields?.issued;
    const ok = a && b && a.readOnly === true && b.readOnly === true
      && a.value.startsWith("keel_bot_") && a.inputH === 34 && a.parentH === 36 && a.parentRole === null && String(a.parentTestId || "").endsWith("-field")
      && b.inputH === 32 && b.parentH === 34 && b.parentRole === "group"
      && String(after.dialogText || "").includes("密钥已签发") && after.dialogOpen === true;
    return { ok: Boolean(ok), detail: `after=${JSON.stringify(a)} before=${JSON.stringify(b)}` };
  });

  // Identical cells are only the disclosed unchanged-context cells: the
  // settings-models route (its changed dialogs are provider-*), the closed
  // toolbar-followup harness (the popup harness differs), and the known 390
  // cells of provider-add-models / kit-toolbar (verified below against the
  // captured run). Any other cell identical before/after fails.
  const allowedIdentical = (screen, count) => {
    if (screen === "settings-models") return count === 8;
    if (screen === "harness-toolbar-followup") return count === 1;
    if (screen === "provider-add-models") return count <= 2;
    if (screen === "kit-toolbar") return count <= 2;
    return false;
  };
  const unexplained = [...identicalCells.entries()].filter(([screen, count]) => !allowedIdentical(screen, count));
  check("identical before/after cells are only the disclosed unchanged-context cells", unexplained.length === 0, unexplained.length ? unexplained.map(([s, c]) => `${s}=${c}`).join(", ") : `identical=${JSON.stringify([...identicalCells].sort())}`);

  check("before/after packaged bundles differ", phases[0].package.sha256 !== phases[1].package.sha256, `${phases[0].package.sha256.slice(0, 10)} != ${phases[1].package.sha256.slice(0, 10)}`);
  return { failed, diffCounts, identicalCells };
}

// ---- main ------------------------------------------------------------------
async function main() {
  if (renderExisting) {
    const setHead = (value) => {
      if (!value || typeof value !== "object") return;
      if (Object.prototype.hasOwnProperty.call(value, "headCommit")) value.headCommit = headCommit;
      for (const child of Object.values(value)) setHead(child);
    };
    const reportPath = path.join(outDir, "report.json");
    const report = JSON.parse(readFileSync(reportPath, "utf8"));
    setHead(report);
    const recomputeBase = arg("recompute-base", null);
    const recomputeCode = arg("recompute-code", null);
    if (recomputeBase && recomputeCode) {
      // Recompute the changed-file coverage map and the capture-derived
      // assertions from the captures already on disk (no recapture): used when
      // the PR base moves on main without product-UI changes.
      const recomputeBaseFull = execFileSync("git", ["-C", REPO, "rev-parse", `${recomputeBase}^{commit}`], { encoding: "utf8" }).trim();
      const recomputeCodeFull = execFileSync("git", ["-C", REPO, "rev-parse", `${recomputeCode}^{commit}`], { encoding: "utf8" }).trim();
      captures.length = 0;
      for (const capture of report.captures) captures.push(capture);
      assertions.length = 0;
      missingCards.before = captures.some((c) => c.phase === "before" && c.screen === "kit-page-header") ? [] : ["page-header", "nav-page"];
      missingCards.after = [];
      const phases = [
        { id: "before", commit: report.builds.before.commit, package: report.builds.before.package },
        { id: "after", commit: report.builds.after.commit, package: report.builds.after.package },
      ];
      const { failed, diffCounts, identicalCells } = captureVerdict(phases);
      const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${recomputeBaseFull}..${recomputeCodeFull}`], { encoding: "utf8" })
        .split("\n").map((line) => line.trim()).filter(Boolean);
      const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
      const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
      const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
      note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");
      for (const entry of changedFiles.filter((item) => item.kind === "visual")) {
        const beforeFile = path.join(outDir, entry.before);
        const afterFile = path.join(outDir, entry.after);
        const beforeHash = existsSync(beforeFile) ? sha256(readFileSync(beforeFile)) : "missing";
        const afterHash = existsSync(afterFile) ? sha256(readFileSync(afterFile)) : "missing";
        note(`visual ${entry.path}: before/after pair differs (${entry.screens.join(", ")})`, beforeHash !== "missing" && afterHash !== "missing" && beforeHash !== afterHash, `before=${beforeHash.slice(0, 10)} after=${afterHash.slice(0, 10)} representative=${entry.representative} differingCells=${diffCounts.get(entry.representative) ?? 0}`);
      }
      note("source tree clean at capture", (report.sourceDirtyAtCapture ?? []).length === 0, (report.sourceDirtyAtCapture ?? []).join(", ") || "no tracked changes");
      report.diffBaseCommit = recomputeBaseFull;
      report.recompute = {
        note: "Coverage map and capture-derived assertions recomputed from the captures on disk (no recapture) after the PR base moved to main without product-UI changes; shots are the original capture at codeCommit/baseCommit.",
        recomputeBase: recomputeBaseFull,
        recomputeCode: recomputeCodeFull,
        originalBase: report.baseCommit,
        originalCode: report.codeCommit,
      };
      report.changedFiles = changedFiles;
      report.summary = { ...report.summary, failed: assertions.filter((a) => !a.pass).length, uncovered, changedFiles: changedFiles.length, differingCells: Object.fromEntries([...diffCounts].sort()) };
      report.assertions = assertions;
      report.coverage = {
        ...report.coverage,
        codeCommit: report.coverage.codeCommit,
        headCommit,
        baseCommit: report.coverage.baseCommit,
        diffBaseCommit: recomputeBaseFull,
        visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
        exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
        assertions,
        residuals: { ...report.coverage.residuals, identicalCells: [...identicalCells.entries()].sort().map(([screen, cells]) => ({ screen, cells })) },
      };
      report.residuals = report.coverage.residuals;
      writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
      writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
      writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(report.coverage, null, 2)}\n`);
      console.log(`evidence: recomputed coverage/assertions for ${recomputeBaseFull.slice(0, 8)}..${recomputeCodeFull.slice(0, 8)} at head ${headCommit} (no recapture); ${captures.length} captures, ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered, ${changedFiles.length} changed files`);
      return;
    }
    writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`);
    writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
    const coveragePath = path.join(outDir, "coverage.json");
    if (existsSync(coveragePath)) {
      const coverage = JSON.parse(readFileSync(coveragePath, "utf8"));
      setHead(coverage);
      writeFileSync(coveragePath, `${JSON.stringify(coverage, null, 2)}\n`);
    }
    console.log(`evidence: re-rendered report/coverage at ${headCommit} (no recapture)`);
    return;
  }
  for (const [id, dir] of [["before", beforeDir], ["after", afterDir]]) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const phases = [
    { id: "before", dir: beforeDir, port: 13765, commit: baseCommit },
    { id: "after", dir: afterDir, port: 13766, commit: codeCommitFull },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    await startStatic(phase.dir, phase.port);
  }
  const chrome = await new Chrome(13767).start();
  try {
    for (const phase of phases) {
      const baseUrl = `http://127.0.0.1:${phase.port}`;
      if (only === "all" || only === "kit") await captureKit(chrome, phase, baseUrl);
      if (only === "all" || only === "products") await captureProducts(chrome, phase, baseUrl);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }
  if (only === "all" || only === "harness" || only === "products" || only === "kit") {
    // Harness screenshots need the whole set; capture for both phases when running all or harness.
    if (only === "all" || only === "harness") {
      for (const phase of phases) await captureHarnesses(phase);
    }
  }

  const { failed, diffCounts, identicalCells } = captureVerdict(phases);

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  for (const entry of changedFiles.filter((item) => item.kind === "visual")) {
    const beforeFile = path.join(outDir, entry.before);
    const afterFile = path.join(outDir, entry.after);
    const beforeHash = existsSync(beforeFile) ? sha256(readFileSync(beforeFile)) : "missing";
    const afterHash = existsSync(afterFile) ? sha256(readFileSync(afterFile)) : "missing";
    note(`visual ${entry.path}: before/after pair differs (${entry.screens.join(", ")})`, beforeHash !== "missing" && afterHash !== "missing" && beforeHash !== afterHash, `before=${beforeHash.slice(0, 10)} after=${afterHash.slice(0, 10)} representative=${entry.representative} differingCells=${diffCounts.get(entry.representative) ?? 0}`);
  }

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const identicalList = [...identicalCells.entries()].sort().map(([screen, count]) => ({ screen, cells: count }));
  const coverage = {
    codeCommit: codeCommitFull,
    headCommit,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, package: phases[0].package },
      after: { commit: codeCommitFull, package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      screens: [
        "kit",
        ...KIT_CARD_IDS.map((id) => `kit-${id}`),
        ...KIT_EXTRA_CARD_IDS.map((id) => `kit-${id}`),
        "kit-toolbar-overflow",
        ...PRODUCT_STATES.map((state) => state.id),
        ...HARNESS_SHOTS.map(([id]) => `harness-${id}`),
      ],
    },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals: {
      acceptedDeltas: [
        "status: sg Status replaces the Keel tone aliases (neutral/primary/success/warning/destructive/info -> muted/ok/ok/warn/bad/muted/busy) and adds detail/size; dotStyle/labelStyle paint overrides dropped (alpha zero-compat). 0 product call sites.",
        "password-input: sg PasswordInput is controlled value/onChange with an internal uncontrolled reveal state and testID + '-reveal'; Keel PasswordInputToggle and the uncontrolled/visible/large props (defaultValue, visible/defaultVisible/onVisibleChange, onValueChange, onSubmit, autoComplete, maxLength, readonly, autoFocus, children, inputTestID/toggleTestID, height) are deleted. 0 product call sites.",
        "listbox: sg Listbox takes a data items array (id/label/description?/icon?/disabled?/group?) and owns its keyboard (clamped arrows, Home/End, Enter/Space) and groups; Keel compounds ListboxItem/Group/GroupLabel/ItemIndicator/Separator and gaps (loop/wrap, readOnly, deselectable, horizontal, automatic activation, typeahead, Shift range, Cmd/Ctrl+A, per-part testIDs) are deleted (recorded gaps, not re-added). 0 product call sites.",
        "item: sg Item/ItemGroup/ItemSeparator use data props (title/description/leading/trailing/icon/selected/disabled/onPress, ItemGroup.title); Keel ItemMedia/Content/Title/Description/Actions/Header/Footer, variant/size/selectable and role=list/li semantics are deleted; sg row is a 44pt pressable role=button. 0 product call sites.",
        "input-group: sg InputGroup orientation inline is one 36pt row frame (paddingHorizontal 11, gap 8, borderless 34pt input) and stacked is the composer frame; group.disabled dims the frame only and does not propagate to parts (call sites pass disabled explicitly). Deleted: size/height/invalid frame, group accessibilityLabel, InputGroupButtonSize and the visible-label group button; InputGroupInput strict controlled, no defaultValue/masked/maxLength/readonly/autoFocus/submitBehavior/autoComplete; InputGroupTextarea controlled maxHeight; InputGroupAddon has no testID/a11y; InputGroupButton is icon-only.",
        "input-group product call sites (4 files / 9 sites): settings-credential service-key -> sg-backed kit Input (masked/maxLength/invalid) + trailing Button; settings.tsx provider/model inputs -> sg InputGroup orientation=inline + InputGroupInput + Button; provider-add search -> sg InputGroup inline (form gap: sg InputGroupInput has no autoFocus, so the search uses sg-backed kit Input with icon=search + autoFocus, size 36 vs old 34); accounts/bots one-time plaintext keys -> sg-backed kit Input readonly + trailing copy Button (mono font delta accepted); account-create/reset password -> sg InputGroup inline + Button regenerate.",
        "nav-stack/PageHeader: sg NavStack takes state (createNavStack) and onChange(event.routes); NavPage takes an explicit header element (the harness builds it with sg PageHeader + leading back IconButton); the Keel 48px painted PageHeader bar, NavPageSlot/NavPageHeader adapter and initialRoutes convenience are deleted; PageHeader becomes its own kit manifest/preview entry. 0 product call sites.",
        "toolbar: the B4 hand-rolled OverflowHeading Text is replaced by the shipped sg MenuSectionHeading (role=heading level 3, muted small-caps); the in-menu 更多工具 heading is now role=heading, not a menuitem.",
      ],
      residualOwnerItems: [
        "Upstream parity gaps recorded (no local fork/paint): sg Status tone set has no 'info'/'destructive' aliases; sg PasswordInput reveal is internal only; sg Listbox has no loop/readOnly/deselectable/horizontal/automatic activation/typeahead/Shift+Cmd; sg Item has no compound media/content slots; sg InputGroup has no invalid/size/height/autoFocus/readonly/masked/maxLength/press-to-focus addon/disabled propagation/visible-label button; sg NavStack has no initialRoutes and NavPage no auto title/back.",
        "Phone sizing delta: sg Input/InputGroup inline controls are 36pt frames (34pt inputs) where Keel fields were 34/44 touch; accepted sg geometry (no Keel override). Before checks in this report: at 390 the old InputGroup rendered 42pt inputs for the service-key field, and 32pt inputs at 768/1024/1440.",
        "kit-toolbar card pair: the Toolbar manifest and closed bar render identically at 390 (2 identical cells); 768/1024/1440 differ through the card height/row changes; the MenuSectionHeading change is evidenced by the kit-toolbar-overflow popup pair (asserted at all 8 cells) and the toolbar-overflow harness pair.",
        "kit-page-header and kit-nav-page cards exist only in the after gallery (before manifest has no PageHeader/NavPage entries; captured as missing before, after cards captured and asserted).",
        "Kit harness screenshots are captured at 1024x900 with colorScheme dark (luma < 0.2 asserted per capture; the harness roots do not call restoreAppearance, so a stored appearance is not read); kit cards and product states cover 390/768/1024/1440 x light/dark.",
        "Identical before/after cells are only unchanged context: settings-models route 8/8 (its changed dialogs are the provider-* rows), harness-toolbar-followup closed 1/1 (the open popup harness-toolbar-overflow differs), provider-add-models 390 2/8 and kit-toolbar 390 2/8; the assertion allows only those cells.",
        "Residual: settings-credential service-key input now uses sg Input masked with a trailing sg Button inside the field slot; the credential field wrapper testID changes from none to `${testID}-service-key-field` (sg Input wrapper), matching the B2 Input adapter contract.",
      ],
      overclaimNote: "Visual rows point at the captured pair that exercises the file's changed pixels; kit harness rows use the nsh web-target screenshots and product rows use the dialog state pair at 1024 dark zh (all 8 cells asserted).",
      unreachableInCapture: [
        "PageHeader/NavPage legacy kit cards (absent before; after captured)",
        "Toolbar card pixel identity (change is the overflow popup; popup pair is the evidence)",
      ],
      identicalCells: identicalList,
      reviewFixes: [],
    },
  };
  const report = {
    change: "keel-sg-retained-migration",
    slice: "S3 retained-5 + nav-stack PageHeader + MenuSectionHeading (#528)",
    ownerRule: "Pinned sg-v2.2.0 consumed as-is; no Keel surface/ink/geometry/radius/shadow override; no facade where a direct sg export exists (Owner 2026-12-19).",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    headCommit,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: coverage.builds,
    matrix: coverage.matrix,
    visualAuditDefinition: "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or an explicit exemption (test/tool/config/documentation, comment-only, deleted/unreachable); evidence outputs are excluded.",
    residuals: coverage.residuals,
    assertions,
    summary: {
      captures: captures.length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
      changedFiles: changedFiles.length,
      differingCells: Object.fromEntries([...diffCounts].sort()),
    },
    changedFiles,
    captures,
    coverage,
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
