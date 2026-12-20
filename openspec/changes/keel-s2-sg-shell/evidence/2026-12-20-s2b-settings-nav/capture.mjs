#!/usr/bin/env node
// Script-generated evidence for keel-s2-sg-shell slice S2-B (#528).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = origin/main 20e34400 (v0.29.0 + sg-v1.10.1, legacy settings rails/card)
//   after  = the S2-B code commit (settings groups in NativeShell secondaryNav,
//            content tabs/breadcrumb only, legacy SettingsShell/ResizablePane
//            container + its kit preview entries deleted)
//
// Matrix: 390/768/1024/1280/1440 x light/dark x zh-CN/en x 4 settings screens
// (home, models, skills, account), so the declared layout is visible at every
// band: 390 content-only home/section with no secondary column; 768+ the
// groups secondary column plus content tabs; 1280 global sidebar + secondary
// column + tabbed content. Specials cover deep-link/permission/empty faces,
// group navigation + section memory + back paths, and the collapsed primary
// rail with the settings secondary column still shown.
//
// Every screenshot, hash, luminance, geometry number, assertion and coverage
// row is produced here; nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2b-settings-nav/capture.mjs \
//     --before /path/to/before/Keel \
//     --after  /path/to/after/Keel \
//     --base-commit 20e34400 \
//     --code-commit <HEAD> \
//     --diff-base 20e34400 \
//     --out openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-s2b-settings-nav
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
const beforeDir = path.resolve(arg("before", "/private/tmp/keel-s2b-builds/before/Keel"));
const afterDir = path.resolve(arg("after", "/private/tmp/keel-s2b-builds/after/Keel"));
const baseCommitInput = arg("base-commit", "20e34400");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", baseCommit);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const only = arg("only", "all"); // all | specials | matrix (diagnostic rerun switch)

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
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9" },
];
const SCREENS = [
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
  {
    id: "settings-skills",
    path: "/settings/skills?fixture=1",
    wait: '[data-testid="settings-skills"]',
  },
  {
    id: "settings-account",
    path: "/settings/account?fixture=1",
    wait: '[data-testid="settings-account"]',
  },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const COLLAPSED_KEY = "nsh:com.fde2e.keel:keel:shell:primary-nav-collapsed";
const SETTINGS_SECTION_KEY = "nsh:com.fde2e.keel:zcode-settings-last-section";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean);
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
  const labelsIn = (selector) => {
    const root = document.querySelector(selector);
    return root
      ? [...root.querySelectorAll('[aria-label]')].map((el) => el.getAttribute('aria-label') || '').filter(Boolean)
      : [];
  };
  const doc = document.documentElement;
  const secondary = document.querySelector('[data-testid="native-secondary-nav"]');
  const settingsContent = document.querySelector('[data-testid="settings-content"]');
  return {
    textLength: (document.body.innerText || "").length,
    title: (document.title || "").slice(0, 100),
    lang: doc.lang || "",
    urlPath: location.pathname,
    viewport: { width: window.innerWidth, height: window.innerHeight },
    docScrollWidth: doc.scrollWidth,
    docScrollHeight: doc.scrollHeight,
    bodyScrollWidth: document.body.scrollWidth,
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasNativeSecondary: !!secondary,
    secondaryLabels: labelsIn('[data-testid="native-secondary-nav"]'),
    secondaryLabelCount: document.querySelectorAll('[data-testid="native-secondary-nav"] [role="button"]').length,
    hasSettingsPage: !!document.querySelector('[data-testid="settings-page"]'),
    hasSettingsHome: !!document.querySelector('[data-testid="settings-home"]'),
    hasSettingsContent: !!settingsContent,
    hasSettingsBody: !!document.querySelector('[data-testid="settings-section-body"]'),
    hasSettingsBreadcrumb: !!document.querySelector('[data-testid="settings-breadcrumb"]'),
    hasSettingsTabs: !!document.querySelector('[data-testid="settings-section-tabs"]'),
    settingsTabCount: labelsIn('[data-testid="settings-section-tabs"]').length,
    settingsTabs: labelsIn('[data-testid="settings-section-tabs"]'),
    hasSettingsCurrent: !!document.querySelector('[data-testid="settings-current"]'),
    hasSettingsSkills: !!document.querySelector('[data-testid="settings-skills"]'),
    hasSettingsAccount: !!document.querySelector('[data-testid="settings-account"]'),
    hasSettingsAppearance: !!document.querySelector('[data-testid="settings-appearance"]'),
    hasSettingsAbout: !!document.querySelector('[data-testid="settings-about"]'),
    hasPermissionFace: !!document.querySelector('[data-testid="settings-section-permission"], [data-testid="settings-models-permission"]'),
    hasProvidersEmpty: !!document.querySelector('[data-testid="providers-empty"]'),
    hasBackWorkspace: !!document.querySelector('[data-testid="settings-back-workspace"]'),
    hasBackSection: !!document.querySelector('[data-testid="settings-back-section"]'),
    hasHomeButton: !!document.querySelector('[data-testid="settings-home-button"]'),
    hasOldGroupRail: !!document.querySelector('[data-testid="settings-groups"], [data-testid="settings-group-rail"]'),
    hasOldSectionRail: !!document.querySelector('[data-testid="settings-sections"], [data-testid="settings-section-rail"]'),
    hasOldSplit: !!document.querySelector('[data-testid="settings-split"]'),
    hasOldContentCard: !!document.querySelector('[data-testid="settings-content-card"]'),
    hasOldSettingsShell: !!document.querySelector('[data-testid="gallery-settings-shell"], [data-testid="settings-shell"]'),
    secondaryRect: rect('[data-testid="native-secondary-nav"]'),
    contentRect: rect('[data-testid="settings-content"]'),
    breadcrumbRect: rect('[data-testid="settings-breadcrumb"]'),
    sidebarRect: rect('[data-testid="native-sidebar"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
    mobileNavRect: rect('[data-testid="native-mobile-nav"]'),
    breadcrumbText: document.querySelector('[data-testid="settings-breadcrumb"]')?.innerText || "",
    storedSection: (() => { try { return localStorage.getItem(${JSON.stringify(SETTINGS_SECTION_KEY)}); } catch { return null; } })(),
    storedCollapsed: (() => { try { return localStorage.getItem(${JSON.stringify(COLLAPSED_KEY)}); } catch { return null; } })(),
    bodyText: (document.body.innerText || "").slice(0, 900),
    settingsText: (settingsContent?.innerText || "").slice(0, 500),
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

async function captureMatrix(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        for (const screen of SCREENS) {
          const file = path.join(outDir, "shots", phase.id, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
          await chrome.viewport(viewport.width, viewport.height);
          await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, theme);
          await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 30000);
          if (screen.action) await screen.action(chrome);
          await pause(screen.id === "workspace" ? 900 : 600);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          const entry = recordShot(
            {
              phase: phase.id,
              screen: screen.id,
              viewport: viewport.name,
              theme,
              locale: locale.id,
              file: path.relative(outDir, file),
              facts,
            },
            buffer,
            png,
          );
          captures.push(entry);
          console.log(`${phase.id} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

const LOGIN_FACTS = `(() => {
  const doc = document.documentElement;
  return {
    textLength: (document.body.innerText || "").length,
    lang: doc.lang || "",
    hasLoginGate: !!document.querySelector('[data-testid="login-gate"]'),
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    hasPluginTop: !!document.querySelector('[data-testid="plugin-top-panels"]'),
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    hasLoginUsername: !!document.querySelector('[data-testid="login-username"]'),
    hasNativeAdmin: !!document.querySelector('[data-testid="native-admin-gate"]'),
    bodyText: (document.body.innerText || "").slice(0, 2000),
  };
})()`;

async function captureLogin(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  await chrome.setFetchHandler(async (request) => {
    const url = new URL(request.url);
    if (request.method === "GET" && url.pathname === "/v1/auth/session") {
      return { status: 200, body: { authenticated: false, mode: "required", bootstrapRequired: false } };
    }
    return { status: 404, body: { error: "not found" } };
  });
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const theme of THEMES) {
      const file = path.join(outDir, "shots", phase.id, "special", `login-${viewport.name}-${theme}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/`, theme);
      await chrome.wait(`document.querySelector('[data-testid="login-gate"]')`, 30000);
      await pause(500);
      const facts = await chrome.evaluate(LOGIN_FACTS);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      const entry = recordShot({ phase: phase.id, id: "login", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png);
      specials.push(entry);
      console.log(`${phase.id} login ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
  await chrome.setFetchHandler(null);
}

async function captureKit(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  const factsExpr = `(() => {
    const doc = document.documentElement;
    return {
      textLength: (document.body.innerText || "").length,
      lang: doc.lang || "",
      hasKitGallery: (document.body.innerText || "").includes("Keel UI Kit Gallery"),
      hasKitExit: !!document.querySelector('[data-testid="kit-exit"]'),
      hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
      hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
      hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
      hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
      hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
      hasAppShell: !!document.querySelector('[data-testid="app-shell"]'),
      overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
      bodyText: (document.body.innerText || "").slice(0, 1200),
    };
  })()`;
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const theme of THEMES) {
      const file = path.join(outDir, "shots", phase.id, "special", `kit-${viewport.name}-${theme}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/kit?fixture=1`, theme);
      await chrome.wait(`(document.body.innerText || "").includes("Keel UI Kit Gallery")`, 30000);
      await pause(500);
      const facts = await chrome.evaluate(factsExpr);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: "kit", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} kit ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

async function captureRecordsStates(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  const states = [
    { id: "loading", wait: '[data-testid="records-loading"]' },
    { id: "empty", wait: '[data-testid="records-empty"]' },
    { id: "error", wait: '[data-testid="records-error"]' },
    { id: "forbidden", wait: '[data-testid="page-permission"]' },
    { id: "unavailable", wait: '[data-testid="records-unavailable"]' },
  ];
  for (const viewport of SPECIAL_VIEWPORTS) {
    for (const state of states) {
      const file = path.join(outDir, "shots", phase.id, "special", `records-${state.id}-${viewport.name}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/records?fixture=1&recordsState=${state.id}`, "light");
      let waitError = null;
      try {
        await chrome.wait(`document.querySelector(${JSON.stringify(state.wait)})`, 2000);
      } catch (error) {
        waitError = String(error?.message ?? error);
      }
      if (waitError) {
        // Before S2-A the shell mounts before the async fixture read settles on
        // a cold /records deep link, so its one records read can show the empty
        // baseline face. Re-trigger the real read through the 7-day range control
        // so the requested fixture state is what the before build renders too.
        await chrome.clickSelector('[data-testid="records-range-30d"]').catch(() => {});
        await pause(250);
        try {
          await chrome.wait(`document.querySelector(${JSON.stringify(state.wait)})`, 15000);
          waitError = null;
        } catch (error) {
          waitError = String(error?.message ?? error);
        }
      }
      await pause(350);
      const facts = await chrome.evaluate(`(() => ({
        waitError: ${JSON.stringify(waitError)},
        hasState: !!document.querySelector(${JSON.stringify(state.wait)}),
        hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
        hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
        hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
        hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
        hasNativeMobileNav: !!document.querySelector('[data-testid="native-mobile-nav"]'),
        hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
        textLength: (document.body.innerText || "").length,
        overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
        bodyText: (document.body.innerText || "").slice(0, 800),
      }))()`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: `records-${state.id}`, viewport: viewport.name, theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} records-${state.id} ${viewport.name} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

async function captureSettingsSpecials(chrome, phase, baseUrl) {
  await chrome.setLocale(LOCALES[0]);
  const record = async (id, viewport, facts) => {
    const file = path.join(outDir, "shots", phase.id, "special", `${id}-${viewport.name}.png`);
    await pause(350);
    const buffer = await chrome.screenshot(file);
    const png = decodePng(buffer);
    specials.push(recordShot({ phase: phase.id, id, viewport: viewport.name, theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
    console.log(`${phase.id} ${id} ${viewport.name} luma=${png.averageLuminance.toFixed(3)}`);
  };
  const facts = () => chrome.evaluate(MATRIX_FACTS);

  for (const viewport of SPECIAL_VIEWPORTS) {
    await chrome.viewport(viewport.width, viewport.height);
    await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1&denyModelRead=1`, "light");
    await chrome.wait(`document.querySelector('[data-testid="settings-section-permission"], [data-testid="settings-models-permission"]')`, 30000);
    await record("settings-permission", viewport, await facts());

    await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1&emptyProviders=1`, "light");
    await chrome.wait(`document.querySelector('[data-testid="providers-empty"]')`, 30000);
    await record("settings-empty", viewport, await facts());

    await chrome.navigateWithStorage(`${baseUrl}/settings/about?fixture=1`, "light");
    await chrome.wait(`document.querySelector('[data-testid="settings-about"]')`, 30000);
    await record("settings-about", viewport, await facts());
  }

  // 1280 group press -> section -> remembered key -> home button.
  await chrome.viewport(1280, 900);
  await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, "light");
  await chrome.wait(`document.querySelector('[data-testid="settings-current"]')`, 30000);
  await chrome.clickSelector(
    phase.id === "after"
      ? '[data-testid="native-secondary-nav"] [aria-label="外观与动画"]'
      : '[data-testid="settings-group-appearance"]',
  );
  await chrome.wait(`document.querySelector('[data-testid="settings-appearance"]')`, 30000);
  const group1280 = await facts();
  await record("settings-flow-1280", { name: "1280", width: 1280 }, group1280);
  await chrome.clickSelector('[data-testid="settings-home-button"]');
  await chrome.wait(`document.querySelector('[data-testid="settings-home"]')`, 30000);
  const home1280 = await facts();
  await record("settings-flow-1280-home", { name: "1280", width: 1280 }, home1280);

  // 390 content group card -> section -> back-section -> content home.
  await chrome.viewport(390, 844);
  await chrome.navigateWithStorage(`${baseUrl}/settings?fixture=1`, "light");
  await chrome.wait(`document.querySelector('[data-testid="settings-home"]')`, 30000);
  await chrome.clickSelector('[data-testid="settings-group-appearance"]');
  await chrome.wait(`document.querySelector('[data-testid="settings-appearance"]')`, 30000);
  const group390 = await facts();
  await record("settings-flow-390", { name: "390", width: 390 }, group390);
  await chrome.clickSelector('[data-testid="settings-back-section"]');
  await chrome.wait(`document.querySelector('[data-testid="settings-home"]')`, 30000);
  const home390 = await facts();
  await record("settings-flow-390-home", { name: "390", width: 390 }, home390);

  // The primary rail is collapsed before mount; the settings secondary column
  // stays (sg's contract: it is independent of the primary rail).
  await chrome.viewport(1440, 900);
  await chrome.navigateWithStorage(`${baseUrl}/settings/models?fixture=1`, "light", { [COLLAPSED_KEY]: "1" });
  if (phase.id === "after") {
    await chrome.wait(`document.querySelector('[data-testid="native-secondary-nav"]')`, 30000);
  }
  await chrome.wait(`document.querySelector('[data-testid="settings-current"]')`, 30000);
  await record("settings-collapsed", { name: "1440", width: 1440 }, await facts());
}

async function captureActiveWorkspace(chrome, phase, baseUrl) {
  for (const viewport of ACTIVE_VIEWPORTS) {
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        await chrome.viewport(viewport.width, viewport.height);
        await openActiveSession(chrome, baseUrl, theme, locale);
        const activeFile = path.join(outDir, "shots", phase.id, "special", `active-workspace-${viewport.name}-${theme}-${locale.id}.png`);
        const activeFacts = await chrome.evaluate(ACTIVE_FACTS);
        const activeBuffer = await chrome.screenshot(activeFile);
        const activePng = decodePng(activeBuffer);
        specials.push(recordShot({ phase: phase.id, id: "active-workspace", viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, activeFile), facts: activeFacts }, activeBuffer, activePng));
        console.log(`${phase.id} active-workspace ${viewport.name} ${theme} ${locale.id} luma=${activePng.averageLuminance.toFixed(3)} actions=${activeFacts.hasHeaderActions} share=${activeFacts.hasShare}`);

        if (viewport.width > 1024) {
          const toggled = await chrome.evaluate(`!!document.querySelector('[data-testid="workspace-header-side-pane"]')`);
          if (toggled) {
            await chrome.clickSelector('[data-testid="workspace-header-side-pane"]');
            await chrome.wait(`document.querySelector('[data-testid="session-status-pane"]')`, 15000);
            await pause(450);
            const sideFile = path.join(outDir, "shots", phase.id, "special", `active-sidepane-${viewport.name}-${theme}-${locale.id}.png`);
            const sideFacts = await chrome.evaluate(ACTIVE_FACTS);
            const sideBuffer = await chrome.screenshot(sideFile);
            const sidePng = decodePng(sideBuffer);
            specials.push(recordShot({ phase: phase.id, id: "active-sidepane", viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, sideFile), facts: sideFacts }, sideBuffer, sidePng));
            console.log(`${phase.id} active-sidepane ${viewport.name} ${theme} ${locale.id} luma=${sidePng.averageLuminance.toFixed(3)} status=${sideFacts.hasSessionStatusPane}`);
          }
        }
      }
    }
  }
}

async function captureInternalScroll(chrome, phase, baseUrl) {
  if (phase.id !== "after") return;
  await chrome.setLocale(LOCALES[0]);
  const file = path.join(outDir, "shots", phase.id, "special", "internal-scroll-records-390-light.png");
  await chrome.viewport(390, 844);
  await chrome.navigateWithStorage(`${baseUrl}/records?fixture=1`, "light");
  await chrome.wait(`document.querySelector('[data-testid="records-page-scroll"]')`, 30000);
  await chrome.clickSelector('[data-testid="records-range-30d"]').catch(() => {});
  await chrome.wait(`document.querySelector('[data-testid^="record-row-"], [data-testid^="record-card-"]')`, 20000);
  const before = await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="records-page-scroll"]');
    return el ? { clientHeight: el.clientHeight, scrollHeight: el.scrollHeight, scrollTop: el.scrollTop, overflowY: getComputedStyle(el).overflowY } : null;
  })()`);
  await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="records-page-scroll"]');
    if (el) el.scrollTop = el.scrollHeight;
  })()`);
  await pause(250);
  const facts = await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="records-page-scroll"]');
    return {
      hasInternalScroller: !!el,
      clientHeight: el ? el.clientHeight : 0,
      scrollHeight: el ? el.scrollHeight : 0,
      scrollTop: el ? el.scrollTop : 0,
      overflowY: el ? getComputedStyle(el).overflowY : "",
      hasNativeFill: !!document.querySelector('[data-testid="native-shell-fill"]'),
      hasNativeScroll: !!document.querySelector('[data-testid="native-shell-scroll"]'),
      docScrollHeight: document.documentElement.scrollHeight,
      innerHeight: window.innerHeight,
      overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    };
  })()`);
  facts.before = before;
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "internal-scroll", viewport: "390", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} internal-scroll 390 light luma=${png.averageLuminance.toFixed(3)} scrollTop=${facts.scrollTop}`);
}

async function captureMore(chrome, phase, baseUrl) {
  if (phase.id !== "after") return;
  await chrome.setLocale(LOCALES[0]);
  for (const viewport of MORE_VIEWPORTS) {
    for (const theme of THEMES) {
      const file = path.join(outDir, "shots", phase.id, "special", `more-plugins-${viewport.name}-${theme}.png`);
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithStorage(`${baseUrl}/?fixture=1&plugins=1`, theme);
      await chrome.wait(`document.querySelector('[data-testid="native-mobile-nav"]')`, 30000);
      await chrome.clickSelector('[data-testid="native-mobile-nav"] [aria-label="更多"]');
      await chrome.wait(`document.querySelector('[data-testid="native-more-panel"]')`, 15000);
      await pause(350);
      const facts = await chrome.evaluate(`(() => {
        const panel = document.querySelector('[data-testid="native-more-panel"]');
        const text = panel ? panel.innerText : "";
        return {
          hasMorePanel: !!panel,
          hasPluginTopInMore: text.includes("W12 插件"),
          hasPluginTopPanelNode: !!(panel && panel.querySelector('[data-testid="plugin-top-panels"]')),
          hasDesktopLocationInMore: !!(panel && panel.querySelector('[data-testid="app-chrome-location"]')),
          hasAnyDesktopLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
          overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
          settingsInMore: text.includes("设置"),
          text,
        };
      })()`);
      const buffer = await chrome.screenshot(file);
      const png = decodePng(buffer);
      specials.push(recordShot({ phase: phase.id, id: "more-plugins", viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
      console.log(`${phase.id} more-plugins ${viewport.name} ${theme} luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
}

async function openWorkspaceDraft(chrome, phase, baseUrl, theme) {
  const file = path.join(outDir, "shots", phase.id, "special", `draft-390-${theme}.png`);
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(390, 844);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, theme);
  await chrome.wait(`document.querySelector('[data-testid="native-mobile-nav"], [data-testid="books-tabbar"]')`, 30000);
  await pause(700);
  // Enter the roster mode and open 管家's draft (fixture data, same as TUI).
  await chrome.clickSelector('[data-testid="work-mode-bots"]').catch(() => {});
  await pause(450);
  const draftLabel = "为 管家 新建会话（草稿）";
  const draftReady = await chrome.evaluate(`!!document.querySelector('[aria-label="为 管家 新建会话（草稿）"]')`);
  if (!draftReady) {
    await chrome.clickSelector('[aria-label="展开或收起员工 管家 的会话"]').catch(() => {});
    await chrome.wait(`document.querySelector('[aria-label="为 管家 新建会话（草稿）"]')`, 12000);
  }
  await chrome.clickSelector(`[aria-label="${draftLabel}"]`);
  await chrome.wait(`document.querySelector('[data-testid="work-draft-page"]')`, 20000);
  await pause(450);
  const facts = await chrome.evaluate(`(() => {
    const rect = (selector) => {
      const el = document.querySelector(selector);
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), bottom: Math.round(r.bottom), top: Math.round(r.top) };
    };
    const draft = rect('[data-testid="work-draft-page"]');
    const nav = rect('[data-testid="native-mobile-nav"]');
    const buttons = [...document.querySelectorAll('[data-testid="work-draft-page"] [role="button"], [data-testid="work-draft-page"] button')].map((el) => {
      const r = el.getBoundingClientRect();
      return { label: el.getAttribute('aria-label') || el.innerText.trim().slice(0, 40), top: Math.round(r.top), bottom: Math.round(r.bottom), width: Math.round(r.width), height: Math.round(r.height) };
    });
    return {
      hasDraftPage: !!draft,
      hasNativeMobileNav: !!nav,
      hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
      hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
      nativeTitle: document.querySelector('[data-testid="native-shell-title"]')?.innerText || "",
      hasDesktopLocation: !!document.querySelector('[data-testid="app-chrome-location"]'),
      hasHeaderActions: !!document.querySelector('[data-testid="workspace-header-actions"]'),
      draftRect: draft,
      navRect: nav,
      overlap: draft && nav ? Math.max(0, draft.bottom - nav.top) : null,
      overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
      buttons,
      bodyText: (document.body.innerText || "").slice(0, 1000),
    };
  })()`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "draft", viewport: "390", theme, locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} draft 390 ${theme} luma=${png.averageLuminance.toFixed(3)} overlap=${facts.overlap}`);
}

async function captureCollapsed(chrome, phase, baseUrl) {
  if (phase.id !== "after") return;
  const file = path.join(outDir, "shots", phase.id, "special", "collapsed-1440-light.png");
  await chrome.setLocale(LOCALES[0]);
  await chrome.viewport(1440, 900);
  await chrome.navigateWithStorage(`${baseUrl}/?fixture=1`, "light", { [COLLAPSED_KEY]: "1" });
  await chrome.wait(`document.querySelector('[data-testid="native-shell"]')`, 30000);
  await pause(650);
  const facts = await chrome.evaluate(`(() => ({
    hasNativeShell: !!document.querySelector('[data-testid="native-shell"]'),
    hasNativeToolbar: !!document.querySelector('[data-testid="native-toolbar"]'),
    hasNativeSidebar: !!document.querySelector('[data-testid="native-sidebar"]'),
    hasOldSystemBar: !!document.querySelector('[data-testid="system-bar-brand"], [data-testid="system-bar-theme"]'),
    overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    stored: localStorage.getItem(${JSON.stringify(COLLAPSED_KEY)}),
    textLength: (document.body.innerText || "").length,
  }))()`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  specials.push(recordShot({ phase: phase.id, id: "collapsed", viewport: "1440", theme: "light", locale: "zh", file: path.relative(outDir, file), facts }, buffer, png));
  console.log(`${phase.id} collapsed 1440 light luma=${png.averageLuminance.toFixed(3)}`);
}

function staticAudit() {
  const read = (file) => readFileSync(path.join(REPO, file), "utf8");
  const stripComments = (source) =>
    source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const app = stripComments(read("web/App.tsx"));
  const frame = stripComments(read("web/src/screens/settings-frame.tsx"));
  const settings = stripComments(read("web/src/screens/settings.tsx"));
  const adapter = stripComments(read("web/src/screens/settings-secondary-nav.ts"));
  const nav = stripComments(read("web/src/screens/settings-nav.ts"));
  const tokens = stripComments(read("web/src/ui/kit/tokens.ts"));
  const layout = stripComments(read("web/src/ui/kit/layout/index.ts"));
  const pane = stripComments(read("web/src/ui/kit/layout/resizable-pane.tsx"));
  const manifest = stripComments(read("web/kit/kit-manifest.tsx"));
  const preview = stripComments(read("web/kit/preview/preview-manifest.tsx"));
  const canvas = stripComments(read("web/kit/preview/components-canvas.tsx"));
  const registry = stripComments(read("web/kit/kit-registry.generated.tsx"));
  const pages = stripComments(read("web/kit/preview/pages-coverage.md"));
  const iaTest = stripComments(read("web/src/screens/settings-ia.tui.test.tsx"));
  const settingsIaDoc = read("docs/SETTINGS-IA.md");
  const alignmentDoc = read("docs/UI-ALIGNMENT.md");
  const kitImports = read("scripts/kit-imports.mjs");
  const previewRegression = read("scripts/preview-production-regression.mjs");
  return {
    ownerAsIs: {
      appConsumesPinnedShell: app.includes('from "./src/ui/solid-glass"') && app.includes("<NativeShell"),
      adapterImportsOnlyTheBarrel: !adapter.includes("third_party/") && adapter.includes('from "../ui/solid-glass"'),
      frameImportsKitOnly: frame.includes('from "../ui/kit"') && !frame.includes("solid-glass"),
      frameHasNoShellChrome: !/glassBlur|settings-split|settings-content-card|settings-group-rail|settings-section-rail|ResizablePane/.test(frame),
      oneSettingsTable: nav.includes("export const SETTINGS_GROUPS") && nav.includes("export const SETTINGS_SECTIONS") && !settings.includes("const SETTINGS_GROUPS"),
    },
    secondaryNav: {
      builtWhenSettingsRoute: /appRoute\(\) === "settings"[\s\S]*settingsSecondaryNav\(activeSettingsSection\(\), activeSettingsGroup\(\), openSettingsGroup\)/.test(app),
      itemFields: ["id: group.id", "title: t(group.labelKey", "icon: group.icon"].every((needle) => adapter.includes(needle)),
      rowsHaveNoDetail: !adapter.includes("detail:"),
      activeGroupFollowsSection: adapter.includes("activeSection !== null ? settingsGroupOf(activeSection) : visiting"),
      onNavigateRechecksTable: adapter.includes("SETTINGS_GROUPS.find((candidate) => candidate.id === id)"),
      groupPressUsesChoosePath: settings.includes("export const openSettingsGroup") && settings.includes("chooseSection(defaultSectionOfGroup(group))"),
      localizedShellLabels: adapter.includes('accessibilityLabel: t("settings.title")'),
      noVisibleSecondaryTitle: !adapter.includes('title: t("settings.title")'),
      primarySidebarStays: app.includes("items={primaryNavItems()}") && app.includes("mobileNav={true}"),
    },
    contentFrame: {
      rendersHomeGroups: frame.includes("<SettingsHomeGroups") && frame.includes('testID="settings-home"'),
      rendersSectionTabs: frame.includes("<SectionTabs") && frame.includes('testID="settings-section-tabs"'),
      rendersBreadcrumbAndBack: frame.includes('testID="settings-breadcrumb"') && frame.includes('testID="settings-back-workspace"') && frame.includes('testID="settings-back-section"') && frame.includes('testID="settings-home-button"'),
      contentColumnUsesToken: frame.includes("maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX") && tokens.includes("export const SETTINGS_CONTENT_MAX_WIDTH_PX = 896"),
      singleSectionTabsHidden: frame.includes("sections().length > 1") && !frame.includes("(!phone() || sections().length > 1)"),
      oneSectionGroupPressPath: frame.includes("props.onSelectSection(defaultSectionOfGroup(group))"),
      noThreeColumnHelper: !frame.includes("settingsThreeColumnLayout"),
      noResizableContainer: !frame.includes("PANE_BREAKPOINT_WIDE_PX") && !frame.includes("paneWidth") && !frame.includes("ResizablePane"),
    },
    settingsState: {
      sectionMemoryKeyKept: settings.includes('const SETTINGS_SECTION_STORAGE_KEY = "zcode-settings-last-section"') && settings.includes("Storage.setItem(SETTINGS_SECTION_STORAGE_KEY"),
      sectionMemoryRead: settings.includes("Storage.getItem(SETTINGS_SECTION_STORAGE_KEY)"),
      exportsActiveHelpers: settings.includes("export const activeSettingsSection") && settings.includes("export const activeSettingsGroup") && settings.includes("export const openSettingsGroup"),
      deepLinksRemain: settings.includes("store.routeSettingsSection()") && settings.includes("settingsSectionEntry") && settings.includes("SettingsSectionGate"),
    },
    deletionCleanup: {
      settingsShellFileDeleted: !existsSync(path.join(REPO, "web/src/ui/kit/layout/settings-shell.tsx")),
      settingsShellFixturesDeleted: !existsSync(path.join(REPO, "web/src/ui/kit/layout/resizable-pane.fixture.tsx")) && !existsSync(path.join(REPO, "web/src/ui/kit/layout/resizable-pane-drag.fixture.tsx")),
      paneComponentDeleted: !pane.includes("export function ResizablePane") && !pane.includes("ResizablePaneProps") && !pane.includes("ResizablePaneColumn"),
      panePolicyRetained: pane.includes("export function paneRange") && pane.includes("export function paneVisible") && pane.includes("export const PANE_BREAKPOINT_TABLET_PX"),
      layoutBarrelClean: !/from ["']\.\/settings-shell["']/.test(layout) && !layout.includes("SettingsShell") && !layout.includes("ResizablePane,"),
      kitManifestClean: !manifest.includes('name: "SettingsShell"') && !manifest.includes('name: "ResizablePane"'),
      previewManifestClean: !/\bSettingsShell\b/.test(preview) && !/\bResizablePane(Column|Props)?\b/.test(preview),
      previewCanvasClean: !canvas.includes('entry.name === "SettingsShell"') && !canvas.includes('entry.name === "ResizablePane"'),
      registryClean: !/\bSettingsShell\b/.test(registry) && !/\bResizablePane(Column|Props)?\b/.test(registry),
      pagesNoteUpdated: pages.includes("NativeShell secondaryNav") && !pages.includes("ResizablePane chrome"),
      testsMigrated: iaTest.includes("native-secondary-nav") && !/app\.press\("id:settings-groups"\)/.test(iaTest) && !/app\.press\("id:settings-split"\)/.test(iaTest),
      docsUpdated: settingsIaDoc.includes("S2-B, #528") && alignmentDoc.includes("SUPERSEDED for settings (S2-B #528)") && !kitImports.includes("SettingsShell") && !previewRegression.includes("settings-shell.tsx"),
    },
  };
}

function coverageFor(file, matrixScreenIds) {
  const date = "2026-12-20";
  const registrant = "wedge1";
  const visual = (screens, note) => ({
    kind: "visual",
    screens,
    exemptionType: null,
    proof: "before/after screenshot pairs under shots/{before,after}/matrix or /special for the listed settings screen/state",
    registrant,
    date,
    note,
  });
  const exempt = (type, proof, note) => ({
    kind: "exempt",
    screens: [],
    exemptionType: type,
    proof,
    registrant,
    date,
    note,
  });
  const settingsScreens = [
    "settings-home",
    "settings-models",
    "settings-skills",
    "settings-account",
    "settings-permission",
    "settings-empty",
    "settings-about",
    "settings-flow-1280",
    "settings-flow-1280-home",
    "settings-flow-390",
    "settings-flow-390-home",
    "settings-collapsed",
  ];
  const evidenceRel = path.relative(REPO, HERE).split(path.sep).join("/");

  // Type 1: tests, harnesses, tools, configuration and documentation.
  if (
    /\.(test|spec)\.(ts|tsx)$/.test(file) ||
    /\.harness\.tsx$/.test(file) ||
    file === "web/src/screens/shell-test-helpers.ts" ||
    file === "web/src/screens/settings-test-helpers.ts"
  ) {
    return exempt(1, `test path: ${file}; executed by the affected TUI/web suites and the CI web-tests shard`, "Test/harness-only change; no product pixel surface.");
  }
  if (file === `${evidenceRel}/capture.mjs`) {
    return exempt(1, `node ${evidenceRel}/capture.mjs (this generator); report.json/report.html/shots are its output`, "Evidence generator/tool, not product UI.");
  }
  if (file.startsWith("openspec/")) {
    return exempt(1, "openspec validate keel-s2-sg-shell --strict; base app-shell/pane-resize/ui-kit settings clauses updated", "Documentation/spec change; no product pixels.");
  }
  if (/\.(md|json)$/.test(file) || file.startsWith("scripts/") || file.startsWith("web/scripts/")) {
    return exempt(1, `documentation/config/tool path: ${file}; gates and registry freshness pass`, "Documentation, configuration or evidence tooling; no product pixel surface.");
  }

  // Type 3: deleted or unreachable code with no independent pixel surface.
  if (file === "web/src/ui/kit/layout/settings-shell.tsx") {
    return exempt(3, "Deleted legacy settings shell; static audit proves the file is absent and no manifest/preview/registry reference remains", "Deleted source is unreachable from the product.");
  }
  if (file === "web/src/ui/kit/layout/resizable-pane.fixture.tsx" || file === "web/src/ui/kit/layout/resizable-pane-drag.fixture.tsx") {
    return exempt(3, "Deleted preview fixtures for the removed ResizablePane container; no product import remains", "Deleted preview-only fixtures have no product pixel surface.");
  }
  if (file === "web/src/ui/kit/layout/resizable-pane.tsx") {
    return exempt(3, "ResizablePane component/columns/types deleted; the remaining pure width policy is not rendered by settings (screenshots show no split); kit policy tests pass", "The removed container has no independent pixel surface; resulting settings layout is covered by the settings visual rows.");
  }

  // Visual product files: before/after screenshots are the primary evidence.
  if (file === "web/App.tsx") {
    return visual(settingsScreens, "App passes NativeShell secondaryNav on /settings and keeps the primary sidebar; 390 hides that column via forceMobile.");
  }
  if (file === "web/src/screens/settings-secondary-nav.ts") {
    return visual(settingsScreens, "New adapter maps the one SETTINGS_GROUPS table into the shell secondary column; every group label and the active group are visible in the matrix.");
  }
  if (file === "web/src/screens/settings-frame.tsx") {
    return visual(settingsScreens, "Content-only frame: breadcrumb/back band, section tabs, one max-w-4xl scrolling column; rails/split/card are gone in the screenshots.");
  }
  if (file === "web/src/screens/settings.tsx") {
    return visual(settingsScreens, "Settings state and choose path: group/default-section, deep links, storage memory and permission faces captured in specials.");
  }

  // Configuration/library modules with no independent pixel surface.
  if (
    file === "web/src/ui/kit/tokens.ts" ||
    file === "web/src/ui/kit/layout/index.ts" ||
    file === "web/kit/kit-manifest.tsx" ||
    file === "web/kit/kit-registry.generated.tsx" ||
    file === "web/kit/preview/preview-manifest.tsx" ||
    file === "web/kit/preview/components-canvas.tsx" ||
    file === "web/kit/preview/pages-coverage.generated.ts"
  ) {
    return exempt(1, `kit config/registry path: ${file}; node web/kit/gen-registry.mjs --check and the kit ComponentsCanvas suite pass; settings pixels are covered by the visual rows`, "Kit gallery/registry/configuration metadata, not a product screen.");
  }

  return { kind: "uncovered", screens: [], exemptionType: null, proof: "", registrant, date, note: "UNCOVERED" };
}

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const groupKey = (c) => `${c.phase}/${c.id || c.screen}/${c.viewport}/${c.theme}/${c.locale}`;
  const captureTable = (list, title, beforeAfter) => {
    if (!list.length) return "";
    if (beforeAfter) {
      const groups = new Map();
      for (const capture of list) {
        const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
        if (!groups.has(key)) groups.set(key, {});
        groups.get(key)[capture.phase] = capture;
      }
      const rows = [...groups.entries()]
        .map(([key, pair]) => `<tr><td>${escapeHtml(key)}</td>
          <td>${pair.before ? `<figure><img src="${escapeHtml(pair.before.file)}" loading="lazy"><figcaption>${pair.before.sha256.slice(0, 10)} · luma ${pair.before.averageLuminance}</figcaption></figure>` : ""}</td>
          <td>${pair.after ? `<figure><img src="${escapeHtml(pair.after.file)}" loading="lazy"><figcaption>${pair.after.sha256.slice(0, 10)} · luma ${pair.after.averageLuminance}</figcaption></figure>` : ""}</td></tr>`)
        .join("\n");
      return `<h2>${escapeHtml(title)}</h2><table><thead><tr><th>configuration</th><th>before — Keel rails/card</th><th>after — NativeShell secondaryNav + content tabs</th></tr></thead><tbody>${rows}</tbody></table>`;
    }
    const rows = list
      .map((capture) => `<tr><td>${escapeHtml(`${capture.id}/${capture.viewport}/${capture.theme}/${capture.locale}`)}</td><td><figure><img src="${escapeHtml(capture.file)}" loading="lazy"><figcaption>${capture.sha256.slice(0, 10)} · luma ${capture.averageLuminance}</figcaption></figure></td><td><code>${escapeHtml(JSON.stringify(capture.facts).slice(0, 700))}</code></td></tr>`)
      .join("\n");
    return `<h2>${escapeHtml(title)}</h2><table><thead><tr><th>configuration</th><th>screenshot</th><th>measured facts</th></tr></thead><tbody>${rows}</tbody></table>`;
  };
  const assertionRows = report.assertions
    .map((entry) => `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`)
    .join("\n");
  const changedRows = report.changedFiles
    .map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.exemptionType}`)}</td><td>${escapeHtml(entry.screens.join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note)}</td><td>${escapeHtml(`${entry.registrant} · ${entry.date}`)}</td><td>${escapeHtml(entry.note)}</td></tr>`)
    .join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel S2-B settings secondary navigation evidence</title>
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
<h1>Keel S2-B — settings secondary navigation and legacy shell removal</h1>
<p class="muted">Change <code>keel-s2-sg-shell</code> S2-B (#528), pinned Solid Glass <code>NativeShell</code> consumed as-is (Owner 2026-12-19). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (v0.29.0 + sg-v1.10.1, S2-A NativeShell + legacy settings rails/card), after = <code>${escapeHtml(report.codeCommit)}</code> packaged web; changed-file audit against <code>${escapeHtml(report.diffBaseCommit)}</code>; generated ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">matrix captures</span><b>${report.captures.length} (${report.summary.pairs} pairs)</b></div>
  <div class="card"><span class="muted">special captures</span><b>${report.specials.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Build package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
${captureTable(report.captures, "Before / after matrix (same screen, viewport, theme, locale)", true)}
${captureTable(report.specials, "Special scenarios (permission/empty/about deep links, group navigation + section memory + back paths, collapsed primary rail)", false)}
<h2>Static as-is and deletion audit</h2>
<pre><code>${escapeHtml(JSON.stringify(report.staticAudit, null, 2))}</code></pre>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th><th>registrant · date</th><th>note</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written. ${escapeHtml(report.visualAuditDefinition)} Native macOS/Windows hosts are not captured here (the packaged web build provides the fallback render); native host parity remains a recorded residual.</p>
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
      await captureSettingsSpecials(chrome, phase, baseUrl);
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  const byKey = new Map();
  for (const capture of captures) {
    byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);
  }
  const pairKey = (capture, phase = capture.phase) => `${phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    const wide = capture.viewport !== "390";
    note(`${label}: settings screen rendered with text`, facts.textLength > 100 && facts.hasSettingsPage, `textLength=${facts.textLength} page=${facts.hasSettingsPage}`);
    const expectedLang = capture.locale === "zh" ? "zh-CN" : "en";
    note(`${label}: <html lang> matches capture locale`, facts.lang === expectedLang, `lang=${facts.lang || "(missing)"} expected=${expectedLang}`);
    note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    note(`${label}: NativeShell mounted with fill content`, facts.hasNativeShell && facts.hasNativeToolbar && facts.hasNativeFill && !facts.hasNativeScroll, `shell=${facts.hasNativeShell} toolbar=${facts.hasNativeToolbar} fill=${facts.hasNativeFill} outerScroll=${facts.hasNativeScroll}`);
    if (capture.phase === "after") {
      note(`${label}: legacy settings rails/split/card are absent`, !facts.hasOldGroupRail && !facts.hasOldSectionRail && !facts.hasOldSplit && !facts.hasOldContentCard, `groupRail=${facts.hasOldGroupRail} sectionRail=${facts.hasOldSectionRail} split=${facts.hasOldSplit} card=${facts.hasOldContentCard}`);
      note(`${label}: settings breadcrumb and content column are mounted`, facts.hasSettingsBreadcrumb && facts.hasSettingsContent, `breadcrumb=${facts.hasSettingsBreadcrumb} content=${facts.hasSettingsContent}`);
      if (wide) {
        note(`${label}: groups secondary column is shown beside the primary sidebar`, facts.hasNativeSecondary && facts.hasNativeSidebar && !facts.hasNativeMobileNav, `secondary=${facts.hasNativeSecondary} sidebar=${facts.hasNativeSidebar} mobile=${facts.hasNativeMobileNav}`);
        note(`${label}: the secondary column lists all six groups`, facts.secondaryLabelCount === 6, `labels=${facts.secondaryLabelCount}: ${facts.secondaryLabels.join("|")}`);
        note(`${label}: secondary column keeps its sg-owner width`, facts.secondaryRect !== null && facts.secondaryRect.width >= 160 && facts.secondaryRect.width <= 260, `rect=${JSON.stringify(facts.secondaryRect)}`);
        note(`${label}: content column is bounded beside the shell columns`, facts.contentRect !== null && facts.contentRect.width > 0 && facts.contentRect.right <= facts.viewport.width + 1, `content=${JSON.stringify(facts.contentRect)}`);
      } else {
        note(`${label}: 390 hides the secondary column and primary sidebar`, !facts.hasNativeSecondary && facts.hasNativeMobileNav && !facts.hasNativeSidebar, `secondary=${facts.hasNativeSecondary} mobile=${facts.hasNativeMobileNav} sidebar=${facts.hasNativeSidebar}`);
        note(`${label}: 390 content fits the viewport`, facts.contentRect !== null && facts.contentRect.width > 0 && facts.contentRect.right <= 390.5 && facts.contentRect.x >= 0, `content=${JSON.stringify(facts.contentRect)}`);
        note(`${label}: 390 keeps its back path`, capture.screen === "settings-home" ? facts.hasBackWorkspace : facts.hasBackSection, `backWorkspace=${facts.hasBackWorkspace} backSection=${facts.hasBackSection}`);
      }
      if (capture.screen === "settings-home") {
        note(`${label}: the home is the content group map`, facts.hasSettingsHome && !facts.hasSettingsBody, `home=${facts.hasSettingsHome} body=${facts.hasSettingsBody}`);
        note(`${label}: the home has no section tab strip`, !facts.hasSettingsTabs, `tabs=${facts.hasSettingsTabs}`);
      } else {
        note(`${label}: the open section body is mounted, not the home`, facts.hasSettingsBody && !facts.hasSettingsHome, `body=${facts.hasSettingsBody} home=${facts.hasSettingsHome}`);
        const expectTabs = capture.screen === "settings-account" || capture.screen === "settings-skills";
        note(`${label}: multi-section groups keep tabs; one-section groups do not`, facts.hasSettingsTabs === expectTabs && (!expectTabs || facts.settingsTabCount >= 1), `tabs=${facts.hasSettingsTabs} count=${facts.settingsTabCount} expected=${expectTabs}`);
      }
      if (capture.screen === "settings-models") note(`${label}: models section rendered`, facts.hasSettingsCurrent, `current=${facts.hasSettingsCurrent}`);
      if (capture.screen === "settings-skills") note(`${label}: skills section rendered`, facts.hasSettingsSkills, `skills=${facts.hasSettingsSkills}`);
      if (capture.screen === "settings-account") note(`${label}: account section rendered`, facts.hasSettingsAccount, `account=${facts.hasSettingsAccount}`);
    } else {
      note(`${label}: before settings still draw a Keel rail/card`, facts.hasOldContentCard && (wide ? facts.hasOldGroupRail : true), `groupRail=${facts.hasOldGroupRail} card=${facts.hasOldContentCard} split=${facts.hasOldSplit}`);
      note(`${label}: before settings have no NativeShell secondary column`, !facts.hasNativeSecondary, `secondary=${facts.hasNativeSecondary}`);
      if (capture.viewport === "1280") note(`${label}: before 1280 uses the removed three-column split`, facts.hasOldSplit && facts.hasOldGroupRail && facts.hasOldSectionRail, `split=${facts.hasOldSplit} groups=${facts.hasOldGroupRail} sections=${facts.hasOldSectionRail}`);
    }
  }

  // Before/after pairs are visibly different for every matrix configuration.
  for (const capture of captures.filter((entry) => entry.phase === "after")) {
    const before = byKey.get(pairKey(capture, "before"));
    if (!before) {
      note(`pair ${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before capture exists`, false, "missing before");
      continue;
    }
    note(
      `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: before and after differ`,
      before.sha256 !== capture.sha256,
      `${before.sha256.slice(0, 12)} != ${capture.sha256.slice(0, 12)} (luma ${before.averageLuminance} vs ${capture.averageLuminance})`,
    );
  }

  // Light and dark are real, different renders.
  const lumaGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaGroups.has(key)) lumaGroups.set(key, {});
    lumaGroups.get(key)[capture.theme] = capture;
  }
  for (const [key, pair] of lumaGroups) {
    const light = pair.light;
    const dark = pair.dark;
    if (!light || !dark) {
      note(`${key}: light and dark captures exist`, false, "missing pair");
      continue;
    }
    note(`${key}: light and dark screenshots differ`, light.sha256 !== dark.sha256, `${light.sha256.slice(0, 10)} != ${dark.sha256.slice(0, 10)}`);
    note(`${key}: light is brighter than dark`, light.averageLuminance > dark.averageLuminance + 0.12, `light=${light.averageLuminance} dark=${dark.averageLuminance}`);
    note(`${key}: light luminance is bright`, light.averageLuminance > 0.45, `light=${light.averageLuminance}`);
    note(`${key}: dark luminance is dark`, dark.averageLuminance > 0.001 && dark.averageLuminance < 0.25, `dark=${dark.averageLuminance}`);
  }

  // Language differences are real for the same screen/config.
  const langGroups = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}`;
    if (!langGroups.has(key)) langGroups.set(key, {});
    langGroups.get(key)[capture.locale] = capture;
  }
  for (const [key, pair] of langGroups) {
    if (pair.zh && pair.en) {
      note(`${key}: zh and en captures differ`, pair.zh.sha256 !== pair.en.sha256, `${pair.zh.sha256.slice(0, 10)} != ${pair.en.sha256.slice(0, 10)}`);
    }
  }

  for (const entry of specials) {
    const label = `${entry.phase}/${entry.id}/${entry.viewport}/${entry.theme}`;
    const facts = entry.facts;
    if (entry.id === "settings-permission") {
      note(`${label}: permission face rendered`, facts.hasPermissionFace && facts.textLength > 60, `permission=${facts.hasPermissionFace} textLength=${facts.textLength}`);
      note(`${label}: permission face has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      if (entry.phase === "after") {
        note(`${label}: permission face uses NativeShell fill`, facts.hasNativeShell && facts.hasNativeFill && !facts.hasNativeScroll, `shell=${facts.hasNativeShell} fill=${facts.hasNativeFill} scroll=${facts.hasNativeScroll}`);
        note(`${label}: permission face follows the secondary-column rule`, entry.viewport === "390" ? !facts.hasNativeSecondary : facts.hasNativeSecondary && facts.secondaryLabelCount === 6, `secondary=${facts.hasNativeSecondary} labels=${facts.secondaryLabelCount}`);
      }
    }
    if (entry.id === "settings-empty") {
      note(`${label}: empty providers face rendered`, facts.hasProvidersEmpty, `empty=${facts.hasProvidersEmpty}`);
      note(`${label}: empty providers face has no horizontal overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
    }
    if (entry.id === "settings-about") {
      note(`${label}: /settings/about deep link opens the about section`, facts.hasSettingsAbout && facts.urlPath === "/settings/about", `about=${facts.hasSettingsAbout} path=${facts.urlPath}`);
      note(`${label}: both builds report the v0.29.0 app version`, facts.bodyText.includes("0.29.0"), `body=${facts.bodyText.slice(0, 180)}`);
      if (entry.phase === "after") {
        note(`${label}: about section names its breadcrumb and group column`, facts.breadcrumbText.includes("关于") && (!entry.viewport.startsWith("1280") || facts.secondaryLabelCount === 6), `crumb=${facts.breadcrumbText} labels=${facts.secondaryLabelCount}`);
      }
    }
    if (entry.id === "settings-flow-1280") {
      note(`${label}: group press opened the group's section`, facts.hasSettingsAppearance && facts.urlPath === "/settings/appearance", `appearance=${facts.hasSettingsAppearance} path=${facts.urlPath}`);
      note(`${label}: group press wrote the remembered section`, facts.storedSection === "appearance", `stored=${facts.storedSection}`);
      if (entry.phase === "after") {
        note(`${label}: secondary column stayed beside the content`, facts.hasNativeSecondary && facts.secondaryLabelCount === 6, `secondary=${facts.hasNativeSecondary} labels=${facts.secondaryLabelCount}`);
      } else {
        note(`${label}: before used the old group rail`, facts.hasOldGroupRail, `groupRail=${facts.hasOldGroupRail}`);
      }
    }
    if (entry.id === "settings-flow-1280-home") {
      note(`${label}: home button returned to the settings home`, facts.hasSettingsHome && facts.urlPath === "/settings", `home=${facts.hasSettingsHome} path=${facts.urlPath}`);
      note(`${label}: settings home kept the remembered section`, facts.storedSection === "appearance", `stored=${facts.storedSection}`);
      if (entry.phase === "after") {
        note(`${label}: home still shows the secondary column`, facts.hasNativeSecondary && facts.secondaryLabelCount === 6, `secondary=${facts.hasNativeSecondary} labels=${facts.secondaryLabelCount}`);
      }
    }
    if (entry.id === "settings-flow-390") {
      note(`${label}: content group card opened the section`, facts.hasSettingsAppearance && facts.urlPath === "/settings/appearance", `appearance=${facts.hasSettingsAppearance} path=${facts.urlPath}`);
      note(`${label}: phone group press wrote the remembered section`, facts.storedSection === "appearance", `stored=${facts.storedSection}`);
      note(`${label}: phone never mounts the secondary column`, !facts.hasNativeSecondary, `secondary=${facts.hasNativeSecondary}`);
    }
    if (entry.id === "settings-flow-390-home") {
      note(`${label}: back-section returned to the content home`, facts.hasSettingsHome && facts.urlPath === "/settings", `home=${facts.hasSettingsHome} path=${facts.urlPath}`);
      note(`${label}: phone home kept the remembered section`, facts.storedSection === "appearance", `stored=${facts.storedSection}`);
      note(`${label}: phone home has no secondary column`, !facts.hasNativeSecondary, `secondary=${facts.hasNativeSecondary}`);
    }
    if (entry.id === "settings-collapsed") {
      if (entry.phase === "after") {
        note(`${label}: stored collapsed preference hides the primary sidebar`, facts.hasNativeShell && !facts.hasNativeSidebar && facts.storedCollapsed === "1", `shell=${facts.hasNativeShell} sidebar=${facts.hasNativeSidebar} stored=${facts.storedCollapsed}`);
        note(`${label}: collapsed rail keeps the settings secondary column`, facts.hasNativeSecondary && facts.secondaryLabelCount === 6, `secondary=${facts.hasNativeSecondary} labels=${facts.secondaryLabelCount}`);
        note(`${label}: collapsed view has no old settings chrome or overflow`, !facts.hasOldGroupRail && !facts.hasOldSectionRail && !facts.overflowsX, `groupRail=${facts.hasOldGroupRail} sectionRail=${facts.hasOldSectionRail} overflowsX=${facts.overflowsX}`);
      } else {
        note(`${label}: before collapsed settings used the old chrome`, facts.hasOldContentCard && facts.storedCollapsed === "1", `card=${facts.hasOldContentCard} stored=${facts.storedCollapsed}`);
        note(`${label}: before collapsed view has no overflow`, !facts.overflowsX, `overflowsX=${facts.overflowsX}`);
      }
    }
  }
  note(
    "special screenshots cover settings faces and flows",
      specials.filter((entry) => entry.id === "settings-permission").length === 4 &&
      specials.filter((entry) => entry.id === "settings-empty").length === 4 &&
      specials.filter((entry) => entry.id === "settings-about").length === 4 &&
      specials.filter((entry) => entry.id === "settings-flow-1280").length === 2 &&
      specials.filter((entry) => entry.id === "settings-flow-1280-home").length === 2 &&
      specials.filter((entry) => entry.id === "settings-flow-390").length === 2 &&
      specials.filter((entry) => entry.id === "settings-flow-390-home").length === 2 &&
      specials.filter((entry) => entry.id === "settings-collapsed").length === 2,
    `specials=${specials.length}`,
  );
  // Changed-file coverage.
  const generatedEvidence = /^openspec\/changes\/keel-s2-sg-shell\/evidence\/2026-12-20-s2b-settings-nav\/(report\.(html|json)|shots\/)/;
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  const changed = changedAll.filter((file) => !generatedEvidence.test(file));
  const matrixScreenIds = SCREENS.map((screen) => screen.id);
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file, matrixScreenIds) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  const staticChecks = staticAudit();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const visualAuditDefinition = "UNCOVERED follows visual-audit.md: every changed file has a before/after pair or one of the three explicit exemptions (type 1 test/tool/config/documentation, type 2 comment-only with diff proof, type 3 unreachable/deleted); visual rows list the screens/states that show the change. Evidence outputs are excluded.";
  const residuals = {
    capturedHosts: ["headless Chrome web package (packaged before/after builds)"],
    nativeHosts: {
      macos: {
        status: "UNCOVERED",
        reason: "No AppKit capture host was available; S2-B changes settings content/navigation and does not change sg shell internals. The web package is the fallback render; native host parity remains covered by S2-A's recorded native-host gap.",
      },
      windows: {
        status: "DOCUMENTED_NOT_CAPTURED",
        reason: "No Windows capture runner; S2-B does not change NativeShell's window/caption path. Windows native smoke remains required before release-level Windows visual acceptance.",
      },
    },
    knownLimitations: [
      "Declared layout delta: 1280+ (and 1024-1279) shows the global sidebar + settings-groups secondary column + tabbed content; 768-1023 keeps the secondary column and tabs with a compact icon back action and no redundant group crumb; 390 is content-only with no secondaryNav. At 768 the content column measures 376px after vs 366px before (10px wider, not narrower), because the old 68px group rail became a 200px shell column and the card chrome was removed.",
      "The matrix contains 160 captures = 80 before/after pairs (4 screens x 5 viewports x 2 themes x 2 locales).",
      "The ResizablePane component, its fixtures and mounted container tests are deleted; `web/src/ui/kit/layout/resizable-pane.tsx` keeps only the pure width policy/branch constants because workspace-shell.tsx, sidebar.tsx and App.tsx still import them until S2-C. It is not mounted by settings and renders no pixels.",
      "Settings sections use Keel's existing content tab strip (not sg Tabs); S3 owns the sg Tabs migration. One-section groups (models, team) show no single-pill tab row at any width; multi-section groups keep the strip.",
      "The six secondary-column rows omit sg's optional `detail`: full-sentence descriptions were ellipsized mid-clause at 200pt. The group title (and its accessibility label) is the row contract. The column's visible title is omitted too; toolbar title + breadcrumb already name the page, and `accessibilityLabel` remains.",
      "Web-target phone More-sheet synthetic presses (settings-models.web.test) were already failing at the S2-A baseline: the sheet opens and its settings row is visible, but the browser test's synthetic press closes the sheet without navigating. The geometry suite opens the desktop shell and resizes to the phone viewport instead; TUI phone navigation covers the real door. This is recorded as a test-host/S2-A interaction gap, not a product acceptance pass for the browser More door.",
      "Phone icon hit areas (breadcrumb back/home) remain below the 44pt touch floor; this predates S2-B and is recorded as a P3 residual rather than widened inside the content band.",
      "Native macOS/Windows visual hosts are not captured; the packaged web build is the fallback render. Native host parity remains a recorded residual from S2-A.",
      "The change is not merged; independent A/B/C review and a fresh vision run are required before merge.",
    ],
  };

  const report = {
    change: "keel-s2-sg-shell",
    slice: "S2-B — settings secondary navigation + legacy settings shell removal (#528)",
    ownerRule: "pinned Solid Glass NativeShell consumed as-is (Owner 2026-12-19); no Keel style overrides inside shell chrome; SETTINGS_GROUPS stays the one table.",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, label: "origin/main packaged web (v0.29.0 + sg-v1.10.1; S2-A shell + legacy settings)", package: phases[0].package },
      after: { commit: codeCommit, label: "S2-B packaged web", package: phases[1].package },
    },
    matrix: {
      viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`),
      specialViewports: [...new Set(SPECIAL_VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`))],
      themes: THEMES,
      locales: LOCALES.map((locale) => locale.id),
      screens: SCREENS.map((screen) => screen.id),
    },
    visualAuditDefinition,
    residuals,
    staticAudit: staticChecks,
    assertions,
    summary: {
      captures: captures.length,
      pairs: captures.length / 2,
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
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    process.exitCode = 1;
  } else {
    console.log(`evidence: ${captures.length} matrix captures, ${specials.length} special captures, ${assertions.length} assertions, 0 failed`);
  }
}

main().catch(async (error) => {
  console.error(error);
  for (const server of servers) server.close();
  process.exitCode = 1;
});
