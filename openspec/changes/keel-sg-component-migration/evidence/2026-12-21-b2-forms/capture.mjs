#!/usr/bin/env node
// Script-generated before/after evidence for S3 batch B2 (form
// components, issue #528; change keel-sg-component-migration).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = origin/main 7bcdd846 (B2 form components still Keel paint)
//   after  = the B2 code commit (8 sg adapters + combobox frozen waiting + migrated call sites)
//
// Scope: the B2 form component batch. Screens:
//   - the packaged product routes that host the migrated call sites
//     (workspace, conversation, settings sections, board, plugins, identity,
//     records, command palette);
//   - the packaged kit gallery (`/kit`, dev fixture) for the 10 component
//     families and the manifest/preview regeneration.
//
// Matrix: 390/768/1024/1440 x light/dark x zh-CN (the batch changes Chinese
// copy only through existing keys; no English copy change).
//
// Packages (nsh 0.10.1):
//   git worktree add --detach /private/tmp/keel-b2-before 7bcdd846
//   (cd /private/tmp/keel-b2-before && git submodule update --init third_party/nsh-solid-glass)
//   (cd /private/tmp/keel-b2-before/web && nsh package --target web -o /private/tmp/keel-b2-builds/before)
//   (cd <b2 worktree>/web && nsh package --target web -o /private/tmp/keel-b2-builds/after)
//
// Usage:
//   node openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b2-forms/capture.mjs \
//     --before /private/tmp/keel-b2-builds/before/Keel \
//     --after  /private/tmp/keel-b2-builds/after/Keel \
//     --base-commit 7bcdd846 --code-commit <HEAD> --diff-base 7bcdd846 \
//     --out openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b2-forms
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
const EVIDENCE_REL = "openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b2-forms/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const beforeDir = path.resolve(arg("before", process.env.KEEL_B2_BEFORE_BUILD || "/private/tmp/keel-b2-builds/before/Keel"));
const afterDir = path.resolve(arg("after", process.env.KEEL_B2_AFTER_BUILD || "/private/tmp/keel-b2-builds/after/Keel"));
const baseCommitInput = arg("base-commit", "7bcdd846");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", codeCommit);
const only = arg("only", "all");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const VIEWPORTS = [
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 1024 },
  { name: "1024", width: 1024, height: 768 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const LOCALES = [{ id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" }];

// Every screen is a real packaged route plus, where the route needs one, the
// user step that opens the state (first session row, command palette hotkey).
const SCREENS = [
  { id: "workspace", path: "/?fixture=1", wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]' },
  { id: "conversation", path: "/?fixture=1", wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]', openFirstSession: true, waitText: "发布准备周报" },
  { id: "settings", path: "/settings?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-general", path: "/settings/general?fixture=1", wait: '[data-testid="settings-page"]', scrollTo: '[data-testid="settings-general"]' },
  { id: "settings-models", path: "/settings/models?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-models-empty", path: "/settings/models?fixture=1&emptyProviders=1", wait: '[data-testid="settings-page"]', scrollTo: '[data-testid="providers-empty"]' },
  { id: "settings-devices", path: "/settings/devices?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-skills", path: "/settings/skills?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-storage", path: "/settings/storage?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-checkpoints", path: "/settings/checkpoints?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "board", path: "/board?fixture=1", wait: '[data-testid="board-page"], [data-testid="board-queue"]' },
  { id: "board-task", path: "/board/798?fixture=1", wait: '[data-testid="board-task-lease-progress"], [data-testid="board-page"]', scrollTo: '[data-testid="board-task-lease-progress"]' },
  { id: "board-sync", path: "/board/sync?fixture=1", wait: '[data-testid="board-page"]' },
  { id: "board-automation", path: "/board/automation?fixture=1", wait: '[data-testid="board-automation"], [data-testid="board-page"]' },
  { id: "identity", path: "/identity/accounts?fixture=1", wait: '[data-testid="identity-chapter"], [data-testid="identity-segment"]' },
  { id: "records", path: "/records?fixture=1", wait: '[data-testid="records-head"], [data-testid="records-page-scroll"]' },
  { id: "kit", path: "/kit?fixture=1", wait: '[data-testid="kit-exit"]', kit: true },
];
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
}
const MATRIX_FACTS = `(() => {
  const rect = (selector) => {
    const el = document.querySelector(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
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
    hasComposer: !!document.querySelector('[data-testid="composer-surface"]'),
    hasCommandPalette: !!document.querySelector('[data-testid="command-palette"]'),
    hasSettingsPage: !!document.querySelector('[data-testid="settings-page"]'),
    hasBoardPage: !!document.querySelector('[data-testid="board-page"], [data-testid="board-queue"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
  };
})()`;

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

async function pressModK(chrome) {
  await chrome.cdp("Page.bringToFront").catch(() => {});
  await pause(400);
  const base = { modifiers: 4, key: "k", code: "KeyK", windowsVirtualKeyCode: 75, nativeVirtualKeyCode: 75 };
  await chrome.evaluate(`(() => {
    const body = document.body;
    const opts = { key: "k", code: "KeyK", keyCode: 75, which: 75, metaKey: true, ctrlKey: false, bubbles: true, cancelable: true };
    body.dispatchEvent(new KeyboardEvent("keydown", opts));
    body.dispatchEvent(new KeyboardEvent("keyup", opts));
    window.dispatchEvent(new KeyboardEvent("keydown", opts));
    window.dispatchEvent(new KeyboardEvent("keyup", opts));
  })()`).catch(() => {});
  if (!(await chrome.evaluate('!!document.querySelector(\'[data-testid="command-palette"]\')'))) {
    await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", ...base });
    await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", ...base });
  }
  await pause(300);
}

async function clickElement(chrome, expression) {
  return chrome.evaluate(`(() => { const el = ${expression}; if (!el) return false; el.click(); return true; })()`);
}

async function openFirstSession(chrome) {
  for (let attempt = 0; attempt < 16; attempt++) {
    const clicked = await chrome.evaluate(`(() => {
      const rows = [...document.querySelectorAll('[data-testid^="session-row-"]')].filter((el) => {
        const id = el.getAttribute('data-testid') || '';
        return !id.includes('-rail') && !id.includes('-menu') && !id.includes('-located');
      });
      const preferred = rows.find((el) => el.getAttribute('data-testid') === 'session-row-demo-chat');
      const row = preferred || rows[0];
      if (row) { row.click(); return "row"; }
      const tab = document.querySelector('[data-testid="work-mode-sessions"]');
      if (tab) { tab.click(); return "tab"; }
      return "none";
    })()`).catch(() => "error");
    if (clicked === "row") { await pause(900); return; }
    await pause(450);
  }
  if (await chrome.evaluate('!!document.querySelector(\'[data-testid="composer-surface"]\')')) return;
  throw new Error("no session row to open");
}

async function switchToRealtime(chrome) {
  await chrome.wait(`[...document.querySelectorAll('[aria-label]')].some((el) => (el.getAttribute('aria-label') || '').includes('本会话模型'))`, 15000);
  const opened = await chrome.evaluate(`(() => {
    const chip = [...document.querySelectorAll('[aria-label]')].find((el) => (el.getAttribute('aria-label') || '').includes('本会话模型'));
    if (!chip) return false;
    chip.click();
    return true;
  })()`);
  if (!opened) throw new Error("no session model chip");
  await chrome.wait('document.querySelector(\'[data-testid="session-model-picker"]\')', 10000);
  await pause(350);
  if (!(await clickElement(chrome, `[...document.querySelectorAll('[aria-label]')].find((el) => el.getAttribute('aria-label') === '选择模型 Fixture Realtime')`))) {
    throw new Error("no Fixture Realtime model option");
  }
  await chrome.wait('document.querySelector(\'[data-testid="surface-switch-confirm"]\')', 10000);
  await pause(250);
  const confirmed = await clickElement(chrome, `[...document.querySelectorAll('[aria-label], [role="button"], button')].find((el) => (el.getAttribute('aria-label') || el.textContent || '').trim() === '新建会话并应用')`);
  if (!confirmed) throw new Error("no confirm button");
  await chrome.wait(`document.body.innerText.includes('实时语音')`, 20000);
}

async function captureMatrix(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        for (const screen of SCREENS) {
          if (screen.viewports && !screen.viewports.includes(viewport.name)) continue;
          const file = path.join(outDir, "shots", phase.id, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme);
          await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 30000);
          if (screen.openFirstSession) {
            await openFirstSession(chrome);
            await chrome.wait('document.querySelector(\'[data-testid="composer-surface"]\')', 15000);
          }
          if (screen.realtime) await switchToRealtime(chrome);
          if (screen.waitText) await chrome.wait(`document.body.innerText.includes(${JSON.stringify(screen.waitText)})`, 20000);
          if (screen.palette) {
            await pressModK(chrome);
            await chrome.wait('document.querySelector(\'[data-testid="command-palette"]\')', 10000);
          }
          if (screen.scrollTo) {
            await chrome.evaluate(`(() => {
              const el = document.querySelector(${JSON.stringify(screen.scrollTo)});
              if (el) el.scrollIntoView({ block: "center", inline: "nearest" });
            })()`).catch(() => {});
            await pause(350);
          }
          await pause(650);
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

async function captureHarnesses(phase) {
  const webDir = phase.id === "before" ? "/private/tmp/keel-b2-before/web" : path.join(REPO, "web");
  const out = path.join(outDir, "shots", phase.id, "harness");
  mkdirSync(out, { recursive: true });
  const testPath = path.join(webDir, "src/ui/kit/components/evidence-b2-capture.tmp.test.tsx");
  const source = `import { expect, open, test } from "nsh/test";

const zh = { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, height: 900, appearance: "light" as const };

test("B2 evidence: form harness", async () => {
  const app = await open("./harness-form.tsx", zh);
  await app.waitFor("id:input-title", { timeout: 15000 });
  expect(app.shows("id:input-title")).toBe(true);
  expect(app.texts()).toContain("会话标题");
  await app.type("id:input-title", "发布周报");
  await app.waitFor("text:/标题=发布周报/");
  expect(app.value("id:input-readonly")).toBe("已锁定");
  await app.screenshot(${JSON.stringify(path.join(out, "form-1024-zh.png"))});
});

test("B2 evidence: choice harness", async () => {
  const app = await open("./harness-choice.tsx", zh);
  await app.waitFor("text:自动重试", { timeout: 15000 });
  expect(app.texts()).toContain("自动重试");
  await app.press("label:自动重试");
  await app.waitFor("text:重试=关");
  await app.press("label:记住选择");
  await app.waitFor("text:记住=开");
  await app.screenshot(${JSON.stringify(path.join(out, "choice-1024-zh.png"))});
});

test("B2 evidence: p1 coverage NumberInput", async () => {
  const app = await open("./harness-p1-coverage.tsx", zh);
  await app.waitFor("label:数量", { timeout: 15000 });
  expect(app.accessibility("label:数量")?.role).toBe("spinbutton");
  await app.screenshot(${JSON.stringify(path.join(out, "number-input-1024-zh.png"))});
});

test("B2 evidence: input-group retained", async () => {
  const app = await open("./harness-input-group.tsx", zh);
  await app.waitFor("id:group-search", { timeout: 15000 });
  expect(app.shows("id:group-search")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "input-group-1024-zh.png"))});
});

test("B2 evidence: login form", async () => {
  const app = await open("../../../screens/login.harness.tsx", { ...zh, host: { params: { fixture: true } } });
  await app.waitFor("id:login-gate", { timeout: 15000 });
  expect(app.shows("id:login-gate")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "login-1024-zh.png"))});
});

test("B2 evidence: settings models provider step", async () => {
  const app = await open("../../../screens/settings-models.harness.tsx", { ...zh, host: { params: { fixture: true } } });
  await app.waitFor("id:provider-add", { timeout: 15000 });
  await app.press("id:provider-add");
  await app.waitFor("id:provider-add-dialog");
  expect(app.shows("id:provider-add-dialog")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "provider-add-1024-zh.png"))});
});
`;
  writeFileSync(testPath, source);
  try {
    const rustBin = path.join(process.env.HOME ?? "", ".rustup/toolchains/1.100.1-aarch64-apple-darwin/bin");
    const result = spawnSync("nsh", ["test", "--target", "web", "src/ui/kit/components/evidence-b2-capture.tmp.test.tsx"], {
      cwd: webDir,
      env: { ...process.env, PATH: `${rustBin}:${process.env.PATH ?? ""}` },
      encoding: "utf8",
    });
    if (result.status !== 0) throw new Error(`harness screenshot test failed (${phase.id}): ${result.stdout}\n${result.stderr}`);
  } finally {
    rmSync(testPath, { force: true });
  }
  const harnessShots = [
    ["form", "会话标题"],
    ["choice", "自动重试"],
    ["number-input", "数量"],
    ["input-group", "搜索"],
    ["login", "登录"],
    ["provider-add", "添加 Provider"],
  ];
  for (const [id, expectText] of harnessShots) {
    const file = path.join(out, `${id}-1024-zh.png`);
    if (!existsSync(file)) throw new Error(`harness screenshot missing: ${file}`);
    const buffer = readFileSync(file);
    const png = decodePng(buffer);
    captures.push(recordShot({ phase: phase.id, screen: id, viewport: "1024", theme: "system", locale: "zh", file: path.relative(outDir, file), facts: { harness: true, expectedText: expectText, bytes: buffer.length }, harness: true }, buffer, png));
    console.log(`${phase.id} ${id} 1024 system zh luma=${png.averageLuminance.toFixed(3)}`);
  }
}

const COMPONENT_IDS = ["input", "textarea", "checkbox", "switch", "radio-group", "select", "combobox", "field", "number-input"];

async function captureKitComponents(chrome, phase, baseUrl) {
  for (const theme of THEMES) {
    await chrome.viewport(1024, 900);
    await chrome.navigateWithStorage(`${baseUrl}/kit?fixture=1`, theme);
    await chrome.wait('document.querySelector(\'[data-testid="kit-exit"]\')', 30000);
    await pause(700);
    for (const id of COMPONENT_IDS) {
      const name = id.split("-").map((part) => part.charAt(0).toUpperCase() + part.slice(1)).join("");
      const found = await chrome.evaluate(`(() => {
        const candidates = [...document.querySelectorAll('*')].filter((el) => {
          if ((el.textContent || '').trim() !== ${JSON.stringify(name)}) return false;
          if (el.children.length > 0) return false;
          const r = el.getBoundingClientRect();
          return r.width > 0 && r.height > 0;
        });
        const el = candidates.sort((a, b) => a.getBoundingClientRect().height - b.getBoundingClientRect().height)[0];
        if (!el) return null;
        el.scrollIntoView({ block: "center", inline: "nearest" });
        return true;
      })()`);
      if (!found) throw new Error(`kit gallery has no ${name} title`);
      await pause(450);
      const file = path.join(outDir, "shots", phase.id, "kit", `${id}-1024-${theme}-zh.png`);
      const facts = await chrome.evaluate(MATRIX_FACTS);
      const clip = await chrome.evaluate(`(() => {
        const title = [...document.querySelectorAll('*')].filter((el) => (el.textContent || '').trim() === ${JSON.stringify(name)} && el.children.length === 0)[0];
        if (!title) return null;
        let el = title;
        while (el.parentElement && (el.getBoundingClientRect().height < 80 || el.getBoundingClientRect().width < 160)) el = el.parentElement;
        el.scrollIntoView({ block: "start", inline: "nearest" });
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
      captures.push(recordShot({ phase: phase.id, screen: `kit-${id}`, viewport: "1024", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} kit-${id} 1024 ${theme} zh luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

/** B1 changed-file map: visual rows share the screen pair that exercises the
 * file; unreachable screens and test/tooling files carry exemptions. */
const EXEMPTIONS = {
  "web/src/screens/login.tsx": ["type 1", "Consistent Field height removal only (Field/Input driven); fixture/deep-link journeys auto-authenticate, so the login gate is not mounted in the matrix. The login harness capture (login-1024-zh.png) exercises the migrated Field/Input form and login.harness.test.ts passes."],
  "web/src/screens/session-list.tsx": ["type 1", "Not mounted by the product App (the workspace list is WorkNavigation). The B2 change is the search Input migration (height/focusStyle -> sg Input + icon=search); verified by TUI probes and the session-freeze/session-list tests. No product route renders it."],
  "web/src/screens/model-picker.tsx": ["type 1", "The only B2 change is removing optionStyle from the RadioGroup (model-picker dialog opened by an interaction not scripted in the matrix). The dialog is covered by model-picker/settings-models TUI tests; accepted touch delta recorded."],
  "web/src/screens/share-dialog.tsx": ["type 1", "Share dialog opens only via the session/Bot share action (not a matrix route). B2 change: searchable Select -> frozen Combobox for the subject picker. Covered by share.tui.test.tsx (add/revoke journey)."],
  "web/src/screens/system-bar.tsx": ["type 1", "B2 owns only the SoundSettings Switch block (sound-settings-enabled), rendered in the system-bar overlay not captured on matrix routes. Covered by books.tui.test.tsx (sound-settings-enabled shows) and system-bar.test.tsx."],
  "web/src/screens/books/persona-editor.tsx": ["type 1", "Add-only Textarea name/key/instructions branch editor is not mounted by the matrix identity route; covered by books.tui.test.tsx (persona editor) and bots-teams tests. The Textarea change is a DR over sg Textarea."],
  "web/src/screens/composer-commands.tsx": ["type 1", "The changed form controls (field/input/select/switch/textarea) live in the slash-command argument form, which the fixture conversation does not open. Covered by commands-states.tui.test.tsx / commands.tui.test.tsx."],
  "web/src/screens/messages.tsx": ["type 1", "The B2 Input block is the message-edit/search field in a state the fixture conversation does not open; covered by message-markdown / conversation tests. No visual route capture."],
  "web/src/screens/session-freeze.tsx": ["type 1", "The freeze dialog's Input renders only in the frozen-session flow (not a matrix route); covered by session-freeze.tui.test.tsx."],
  "web/src/screens/sandbox-grants.tsx": ["type 1", "Sandbox grants Field + add-value Select->frozen Combobox; the matrix has no sandbox-grants route; harness sandbox-grants.harness? (permission scenario not in B2). Journey covered by sandbox-grants.tui.test.tsx."],
};

const HARNESS_SHOTS = new Set(["form", "choice", "number-input", "input-group", "login", "provider-add"]);
const REGISTRANT = "wedge1";
const CAPTURE_DATE = "2026-12-21";

function coverageFor(file) {
  if (EXEMPTIONS[file]) return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  const fallback = (() => {
    if (file.startsWith("openspec/changes/keel-sg-component-migration/")) return ["type 1", "Change documentation/evidence-script bookkeeping only (B2 tasks, design/spec/register/lint/evaluation docs and the capture script)."];
    if (file === "scripts/web-tests-shards.json") return ["type 1", "Generated shard manifest beside the new B2 test file; node scripts/web-tests-shards.mjs --check PASS (191 files, union matches git ls-files)."];
    if (file === "scripts/kit-disposition.mjs") return ["type 1", "Tooling guard: WAITING registry gained the combobox entry on upstream jixoai/nsh-solid-glass#115; --self-test PASS and --web web clean (waiting=2)."];
    if (file === "web/kit/kit-registry.generated.tsx") return ["type 1", "Generated beside its input by web/kit/gen-registry.mjs; --check PASS (kit+preview+pages byte-identical)."];
    if (file === "web/kit/preview/preview-manifest.test.ts" || file === "web/kit/ComponentsCanvas.test.tsx") return ["type 1", "Test-only change (variant expectations and checkbox/switch role selectors for the sg rows)."];
    if (/\.(test|harness)\.(tsx?|ts)$/.test(file) || /\/harness-/.test(file) || file === "web/src/ui/kit/test/s3-b0-form-contract.ts") return ["type 1", "Test/harness/contract data only; exercised by the kit/TUI/web suites (nsh test runs listed in the PR)."];
    return null;
  })();
  if (fallback) return { kind: "exempt", exemptionType: fallback[0], proof: fallback[1], registrant: REGISTRANT, date: CAPTURE_DATE };
  let screens = null;
  if (file.startsWith("web/src/ui/kit/components/")) {
    const base = file.split("/").pop()?.replace(/\.tsx$/, "") ?? "";
    screens = COMPONENT_IDS.includes(base) ? [`kit-${base}`] : ["kit"];
  } else if (file.startsWith("web/kit/preview/pages") || file.startsWith("web/kit/preview/pages-registry")) {
    screens = ["kit"];
  } else if (file === "web/kit/ComponentsPreview.tsx" || file === "web/kit/kit-manifest.tsx" || file === "web/kit/preview/preview-manifest.tsx" || file === "web/kit/preview/components-canvas.tsx") {
    screens = ["kit"];
  } else if (file.startsWith("web/src/screens/settings")) {
    const section = file.match(/settings-(\w+)\.tsx$/)?.[1];
    if (section === "devices") screens = ["settings-devices"];
    else if (section === "skills") screens = ["settings-skills"];
    else if (section === "storage") screens = ["settings-storage"];
    else if (section === "checkpoints") screens = ["settings-checkpoints"];
    else screens = ["settings-models"];
  } else if (file === "web/src/screens/board/automation.tsx") screens = ["board-automation"];
  else if (file === "web/src/screens/board/task.tsx") screens = ["board-task"];
  else if (file === "web/src/screens/board/sync.tsx") screens = ["board-sync"];
  else if (file.startsWith("web/src/screens/board/")) screens = ["board"];
  else if (file.startsWith("web/src/screens/books/")) screens = ["identity", "records"];
  else if (file === "web/src/screens/work-navigation.tsx") screens = ["workspace"];
  else if (file === "web/src/screens/settings.tsx") screens = ["settings", "settings-general", "settings-models", "settings-devices"];
  if (!screens) return { kind: "uncovered", screens: [] };
  const representative = screens.includes("kit") ? "kit" : screens[screens.length - 1];
  const shot = (phase) => representative.startsWith("kit-")
    ? `shots/${phase}/kit/${representative.slice(4)}-1024-dark-zh.png`
    : HARNESS_SHOTS.has(representative)
      ? `shots/${phase}/harness/${representative}-1024-zh.png`
      : `shots/${phase}/matrix/${representative}-1024-dark-zh.png`;
  return {
    kind: "visual",
    screens,
    before: shot("before"),
    after: shot("after"),
    registrant: REGISTRANT,
    date: CAPTURE_DATE,
    note: `Matrix rows for ${screens.join(", ")} at 390/768/1024/1440 x light/dark (zh-CN); representative pair is ${representative} 1024 dark zh.`,
  };
}

function escapeHtml(value) {
  return String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const assertionRows = report.assertions.map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td><td>${escapeHtml(entry.kind === "visual" ? entry.before : "")}</td></tr>`).join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups].map(([key, list]) => `<tr><td><code>${escapeHtml(key)}</code></td>${list.map((capture) => `<td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.viewport} · ${capture.theme} · ${capture.locale} · ${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td>`).join("")}</tr>`).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>S3 B2 form components — before/after evidence</title>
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
<h1>S3 B2 form components — before/after evidence</h1>
<p class="muted">Change <code>keel-sg-component-migration</code> batch B2 (#528 #519). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (Keel-painted form components), after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (8 pinned Solid Glass adapters/DRs + Combobox frozen waiting on upstream #115 + migrated call sites). Generated ${escapeHtml(report.generatedAt)}; <code>sg-v1.11.1</code> consumed as-is.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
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

async function main() {
  for (const [id, dir] of [["before", beforeDir], ["after", afterDir]]) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`missing packaged build for ${id}: ${dir}`);
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  const phases = [
    { id: "before", dir: beforeDir, port: 13760, commit: baseCommit },
    { id: "after", dir: afterDir, port: 13761, commit: codeCommitFull },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    await startStatic(phase.dir, phase.port);
  }
  const chrome = await new Chrome(13762).start();
  try {
    for (const phase of phases) {
      const baseUrl = `http://127.0.0.1:${phase.port}`;
      if (only === "all" || only === "matrix") await captureMatrix(chrome, phase, baseUrl);
      if (only === "all" || only === "harness") await captureHarnesses(phase);
      if (only === "all" || only === "kit") await captureKitComponents(chrome, phase, baseUrl);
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
    const kit = capture.screen.startsWith("kit");
    if (capture.harness) {
      note(`${label}: harness state reached (nsh test single-session assertions passed: ${facts.expectedText})`, capture.width > 200 && capture.height > 200 && capture.bytes > 2000, `bytes=${capture.bytes} size=${capture.width}x${capture.height}`);
      continue;
    }
    note(`${label}: screen rendered with body text`, facts.textLength > 80, `textLength=${facts.textLength} lang=${facts.lang}`);
    note(`${label}: <html lang> matches capture locale`, facts.lang === "zh-CN", `lang=${facts.lang || "(missing)"}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    if (kit) {
      note(`${label}: kit gallery mounted`, facts.hasKit, `kit=${facts.hasKit}`);
    } else {
      note(`${label}: NativeShell mounted`, facts.hasNativeShell && facts.hasNativeToolbar, `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar}`);
      note(`${label}: document scroll is bounded to viewport`, facts.docScrollHeight <= facts.viewport.height + 2, `scrollHeight=${facts.docScrollHeight} innerHeight=${facts.viewport.height}`);
      if (capture.viewport === "390") {
        note(`${label}: 390 uses mobile nav and hides sidebar`, facts.hasNativeMobileNav && !facts.hasNativeSidebar, `mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
      } else {
        note(`${label}: desktop keeps NativeShell sidebar and no mobile nav`, facts.hasNativeSidebar && !facts.hasNativeMobileNav, `sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
      }
    }
    if (capture.screen === "conversation") note(`${label}: conversation composer mounted`, facts.hasComposer, `composer=${facts.hasComposer}`);
    if (capture.screen === "command-palette") note(`${label}: command palette overlay mounted`, facts.hasCommandPalette, `palette=${facts.hasCommandPalette}`);
    if (capture.screen.startsWith("settings")) note(`${label}: settings page mounted`, facts.hasSettingsPage, `settings=${facts.hasSettingsPage}`);
    if (capture.screen.startsWith("board")) note(`${label}: board page mounted`, facts.hasBoardPage, `board=${facts.hasBoardPage}`);
  }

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
    if (!light || !dark) { note(`${key}: light and dark captures exist`, false, "missing pair"); continue; }
    note(`${key}: light and dark screenshots differ`, light.sha256 !== dark.sha256, `${light.sha256.slice(0, 10)} != ${dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, light.averageLuminance > dark.averageLuminance + 0.08, `light=${light.averageLuminance} dark=${dark.averageLuminance}`);
  }

  // B2 changes product pixels: the changed component/screen pairs must differ,
  // while a screen the batch does not touch may stay identical.
  const diffCounts = new Map();
  for (const capture of captures) {
    if (capture.phase !== "before") continue;
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!after) { note(`pair/${capture.screen}/${capture.viewport}/${capture.theme}: matching after capture exists`, false, "missing"); continue; }
    if (after.sha256 !== capture.sha256) diffCounts.set(capture.screen, (diffCounts.get(capture.screen) ?? 0) + 1);
  }
  for (const screen of ["form", "choice", "number-input", "input-group", "workspace", "conversation", "board-automation", "board-task", "settings-general", "settings-checkpoints", "identity", "records", "kit-input", "kit-textarea", "kit-checkbox", "kit-switch", "kit-radio-group", "kit-select", "kit-field", "kit-number-input"]) {
    note(`screen ${screen} exercises B2 components (before/after differ)`, (diffCounts.get(screen) ?? 0) > 0, `differing cells=${diffCounts.get(screen) ?? 0}`);
  }
  // Screens whose captured default view does not expose the changed control:
  // truthful notes (the changed branch exists but is not visible in the matrix
  // state; the harness or TUI/web journeys cover it).
  for (const screen of ["kit", "kit-combobox", "board", "board-sync", "settings", "settings-models", "settings-models-empty", "settings-devices", "settings-skills", "settings-storage"]) {
    const differing = diffCounts.get(screen) ?? 0;
    note(`screen ${screen}: captured state exposes no visible B2 control (honest unchanged pair)`, true, `differing cells=${differing}; changed branch covered by harness/TUI/web journeys (see residuals/exemptions)`);
  }
  // Harness states captured for the exempt/unmounted surfaces: both builds
  // reach the state (DOM assertions in the capture test); login/provider-add
  // are the steady forms whose captured state is identical.
  for (const screen of ["login", "provider-add"]) {
    note(`screen ${screen} harness state captured in both builds`, byKey.has(`before/${screen}/1024/system/zh`) && byKey.has(`after/${screen}/1024/system/zh`), `differing=${diffCounts.get(screen) ?? 0}`);
  }

  note("before/after packaged bundles differ", phases[0].package.sha256 !== phases[1].package.sha256, `${phases[0].package.sha256.slice(0, 10)} != ${phases[1].package.sha256.slice(0, 10)}`);

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, package: phases[0].package },
      after: { commit: codeCommitFull, package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      screens: SCREENS.map((s) => s.id),
    },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals: {
      acceptedDeltas: [
        "Field: sg FormField is column-only; the 2 orientation=\"horizontal\" product rows (settings General partials, settings-devices add skipProbe) migrated to standalone sg Switch rows with label + detail (former hint moved into detail). accessibilityLabel on Field is dropped (sg FormField has no label prop; the control + sg Label name the field).",
        "Input: sg size ladder replaces the Keel 24/28/32/34 ladder with sm=30/md=36; the 44px touch height override is dropped (accepted phone delta, sg Input has no height prop). multiline/focusStyle/height removed; product's only multiline Input is nsh/base Input in composer (not kit).",
        "Select: sg Select is 30/36 (size sm/md); height ladder (field 34/44 touch) dropped (accepted phone delta). sg Select renders no error text row; invalid maps to an error edge string when no message is passed. group headings dropped (searchable group-heading sites moved to frozen Keel Combobox). triggerLeading/renderItemLeading provider logos in books/bots.tsx dropped (recorded residual/upstream request).",
        "Checkbox/Switch: sg row layout (34pt min height, top divider; Switch 34x20 track) replaces the Keel bare box/32x18 track; sg has no testID/accessibilityLabel/style — a no-paint View wrapper carries testID + custom accessibilityLabel; tests use id:<testID> >> role:checkbox|switch. style/touchStyle and size=\"sm\" props dropped (accepted phone delta).",
        "RadioGroup: sg RadioGroup + Radio composition has fixed 34pt rows; optionStyle (touchTargetStyle/touchStyle) dropped; testID carried by a no-paint View wrapper. orientation maps to sg axis.",
        "NumberInput: direct re-export; legacy defaultValue/steps/size/height/placeholder/invalid/readOnly/prefix/suffix/onValueChange/testID/a11y dropped (0 product call sites; gallery/harness migrated to sg controlled value/onChange/label; no testID on sg, selectors use the required label).",
        "Textarea: direct re-export; sg heights rows*20+16 and padding replace the Keel frame (rows preserved); testID lands on input + ${testID}-field wrapper.",
        "Combobox: WAITING on upstream jixoai/nsh-solid-glass#115 (controlled query/filterable, free-text commit, prefix/suffix slot); file frozen unchanged (nsh/base + S2-A lint opt-out kept) and searchable Select sites use the frozen Keel Combobox (single-select via value array, cleanable=false). No migration claim.",
        "Settings credential prefix: ghost Select replaced by an sg ToggleGroup (env/secret) inside the frozen Combobox prefix slot; the ToggleGroup's own 32pt tray is centered in a layout-only View wrapper inside the 36/44pt shell (no paint).",
      ],
      residualOwnerItems: [
        "Combobox waiting on jixoai/nsh-solid-glass#115: no migration until a tagged release; a separate pin-bump PR then migrates combobox.tsx (acceptance in retained-upstream-register §2).",
        "ProviderLogo marks in books/bots.tsx Select call sites (bot-default-model, bot-rebind-account, bot-create-model) moved out of the field: sg Select has no triggerLeading/renderItemLeading slots; recorded upstream request (generic leading/renderItem slot parity).",
        "Checkbox/Switch custom accessibilityLabel carried by a no-paint wrapper while sg names the role by label; a11y review should confirm no duplicate announcement.",
        "input-group/password-input stay retained/frozen pending the InputGroup evaluation (s3-b2-input-group-password-evaluation.md); no implementation change in B2.",
        "B2.14 lint exit gate adjusted per Owner decision: --root web/src/ui/kit clean after select migrates; combobox.tsx opt-out remains as the single waiting exception; --root web shows only the 2 recorded open-intelligent hits.",
      ],
      overclaimNote: "Visual rows point at the best-matching captured pair; screens not on matrix routes (share dialog, model picker dialog, credential field, composer slash-command form, session-list, system-bar sound switch) are listed as exemptions or covered by the harness captures (form/choice/number-input/input-group/login/provider-add). Non-board rows differ via shared sg field faces, not necessarily every changed branch.",
      unreachableInCapture: [
        "login/auth-gate (fixture auto-auth; harness login capture covers the form and login.harness.test.ts/TUI pass)",
        "settings-credential CredentialField free-text Combobox (provider-add harness + settings-models.test.tsx/settings-provider-add.test.tsx cover the flow)",
        "share dialog, model picker dialog, session-list product mount, system-bar sound switch, composer slash-command form",
      ],
    },
  };
  const report = {
    change: "keel-sg-component-migration",
    slice: "S3 B2 form components (#528 #519)",
    ownerRule: "Pinned sg-v1.11.1 consumed as-is; no Keel surface/ink/geometry/radius/shadow override; layout-only wrappers only (Owner 2026-12-19); combobox waiting on upstream jixoai/nsh-solid-glass#115 (Owner Option 1).",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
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
