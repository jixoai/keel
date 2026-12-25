#!/usr/bin/env node
// Script-generated before/after evidence for S3 batch B4 (overlay components,
// issue #528; change keel-sg-component-migration).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = origin/main 11877e72 (B4 components still Keel paint; includes S2-B)
//   after  = the B4 code commit (7 sg adapters + toolbar overflow + call sites)
//
// Scope: the B4 overlay batch. Screens:
//   - the packaged product routes that host the migrated call sites
//     (workspace, conversation, settings sections, board, identity, records,
//     plugins);
//   - the B4 OPEN states (dialog / sheet / dropdown menu / command palette)
//     driven by the same user steps a reader uses, so a before/after pair is
//     never a closed-overlay no-op;
//   - the packaged kit gallery (`/kit`, dev fixture) for the 7 component
//     families and the manifest/preview regeneration.
//
// Matrix: 390/768/1024/1440 x light/dark x zh-CN (the batch changes no English
// copy keys; the English palette rows are pinned by the TUI suite).
//
// Packages (nsh 0.10.1):
//   git worktree add --detach /private/tmp/keel-b4-before 11877e72
//   (cd /private/tmp/keel-b4-before && git submodule update --init third_party/nsh-solid-glass)
//   (cd /private/tmp/keel-b4-before/web && nsh package --target web -o /private/tmp/keel-b4-builds/before)
//   (cd <b4 worktree>/web && nsh package --target web -o /private/tmp/keel-b4-builds/after)
//
// Usage:
//   node openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b4-overlays/capture.mjs \
//     --before /private/tmp/keel-b4-builds2/before/Keel \
//     --after  /private/tmp/keel-b4-builds2/after/Keel \
//     --base-commit 11877e72 --code-commit <HEAD> --diff-base 11877e72 \
//     --out openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b4-overlays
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
const EVIDENCE_REL = "openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b4-overlays/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const reuse = args.includes("--reuse");
const only = arg("only", null);
const viewportFilter = arg("viewports", null);
const themeFilter = arg("themes", null);
const beforeDir = path.resolve(arg("before", process.env.KEEL_B4_BEFORE_BUILD || "/private/tmp/keel-b4-builds2/before/Keel"));
const afterDir = path.resolve(arg("after", process.env.KEEL_B4_AFTER_BUILD || "/private/tmp/keel-b4-builds3/after/Keel"));
// The standalone preview package (web/kit/nsh.json): its `?mode=canvas` host is
// the only place a real component's forced-open state can be captured. The
// product `/kit` route mounts the gallery only.
const beforePreviewDir = path.resolve(arg("before-preview", "/private/tmp/keel-b4-builds2/before-kit/KitGallery"));
const afterPreviewDir = path.resolve(arg("after-preview", "/private/tmp/keel-b4-builds3/after-kit/KitGallery"));
const baseCommitInput = arg("base-commit", "6544183a");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", codeCommit);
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
  { id: "settings-models", path: "/settings/models?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-devices", path: "/settings/devices?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-skills", path: "/settings/skills?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "settings-storage", path: "/settings/storage?fixture=1", wait: '[data-testid="settings-page"]' },
  { id: "board", path: "/board?fixture=1", wait: '[data-testid="board-page"], [data-testid="board-queue"]' },
  { id: "board-task", path: "/board/798?fixture=1", wait: '[data-testid="board-task-lease-progress"], [data-testid="board-page"]', scrollTo: '[data-testid="board-task-lease-progress"]' },
  { id: "board-sync", path: "/board/sync?fixture=1", wait: '[data-testid="board-page"]' },
  { id: "plugins", path: "/plugins?fixture=1", wait: '[data-testid="plugins-page"], [data-testid="plugins-scroll"]' },
  { id: "identity", path: "/identity/accounts?fixture=1", wait: '[data-testid="identity-chapter"], [data-testid="identity-segment"]' },
  { id: "records", path: "/records?fixture=1", wait: '[data-testid="records-head"], [data-testid="records-page-scroll"]' },
  { id: "kit", path: "/kit?fixture=1", wait: '[data-testid="kit-exit"]', kit: true },
];
/** B4 open states: the same steps a reader takes to open each overlay. A
 * before/after pair of an open overlay is the only non-vacuous evidence for the
 * dialog/sheet/menu/palette files. Each step is a JS expression evaluated in the
 * page after the route settled. */
const SPECIALS = [
  {
    id: "palette",
    viewports: ["390", "768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    steps: [
      `document.querySelector('[data-testid="app-chrome-command"]')?.click()`,
      // At 390 the action lives in the shell's "more" panel.
      `(() => { if (document.querySelector('[data-testid="command-palette"]')) return true; const more = [...document.querySelectorAll('[aria-label]')].find((el) => (el.getAttribute('aria-label') || '') === '更多'); if (more) { more.click(); return false; } return false; })()`,
      `document.querySelector('[data-testid="app-chrome-command"]')?.click()`,
    ],
    hotkey: true,
    after: '[data-testid="command-palette"]',
  },
  {
    id: "palette-typing",
    viewports: ["390", "768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    steps: [
      `document.querySelector('[data-testid="app-chrome-command"]')?.click()`,
      `(() => { if (document.querySelector('[data-testid="command-palette"]')) return true; const more = [...document.querySelectorAll('[aria-label]')].find((el) => (el.getAttribute('aria-label') || '') === '更多'); if (more) { more.click(); return false; } return false; })()`,
      `document.querySelector('[data-testid="app-chrome-command"]')?.click()`,
      `document.querySelector('[data-testid="command-palette"] input')?.focus()`,
    ],
    hotkey: true,
    // A real query that matches several rows: the filtered list, not the empty state.
    type: { selector: '[data-testid="command-palette"] input', text: "设置" },
    after: '[data-testid="command-palette"]',
    afterText: "打开设置",
  },
  {
    id: "palette-empty",
    viewports: ["390", "768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    steps: [
      `document.querySelector('[data-testid="app-chrome-command"]')?.click()`,
      `(() => { if (document.querySelector('[data-testid="command-palette"]')) return true; const more = [...document.querySelectorAll('[aria-label]')].find((el) => (el.getAttribute('aria-label') || '') === '更多'); if (more) { more.click(); return false; } return false; })()`,
      `document.querySelector('[data-testid="app-chrome-command"]')?.click()`,
      `document.querySelector('[data-testid="command-palette"] input')?.focus()`,
    ],
    hotkey: true,
    // No row matches: sg's localized `emptyText` state.
    type: { selector: '[data-testid="command-palette"] input', text: "zzzzzz" },
    after: '[data-testid="command-palette"]',
    afterText: "没有匹配",
  },
  {
    id: "alert-dialog-confirm",
    viewports: ["390", "768", "1024", "1440"],
    // The preview canvas forces the real AlertDialog open through its
    // controlled prop: the destructive confirm is a distinct sg ConfirmDialog
    // state, not the plain Dialog the product specials capture.
    path: "/?mode=canvas&theme={theme}&overlay=AlertDialog:open",
    preview: true,
    wait: '[data-testid="canvas-status-bar"]',
    afterText: "删除这个会话",
  },
  {
    id: "notifications-dialog",
    viewports: ["768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    steps: [`document.querySelector('[data-testid="app-chrome-notifications"]')?.click()`],
    after: '[data-testid="notifications-panel"]',
  },
  {
    id: "sound-menu",
    viewports: ["768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    mouse: [{ click: `document.querySelector('[data-testid="app-chrome-sound"]')` }],
    afterText: "声音设置",
  },
  {
    id: "sound-settings-dialog",
    viewports: ["768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    steps: [
      `document.querySelector('[data-testid="app-chrome-sound"]')?.click()`,
      `([...document.querySelectorAll('*')].find((el) => el.children.length === 0 && (el.textContent||'').trim() === '声音设置'))?.click()`,
    ],
    after: '[data-testid="sound-settings"]',
  },




  {
    id: "board-new-task-sheet",
    viewports: ["390", "768", "1024", "1440"],
    path: "/board?fixture=1",
    wait: '[data-testid="board-page"], [data-testid="board-queue"]',
    steps: [
      `([...document.querySelectorAll('*')].find((el) => el.children.length === 0 && (el.textContent||'').trim() === '新建任务'))?.click()`,
    ],
    after: '[data-testid="board-new-task-sheet"]',
  },
  {
    id: "board-filters-sheet",
    viewports: ["390", "768", "1024", "1440"],
    path: "/board?fixture=1",
    wait: '[data-testid="board-page"], [data-testid="board-queue"]',
    steps: [`document.querySelector('[data-testid="board-filter-open"]')?.click()`],
    after: '[data-testid="board-filter-sheet-body"]',
  },
  {
    id: "provider-add-dialog",
    viewports: ["390", "768", "1024", "1440"],
    path: "/settings/models?fixture=1",
    wait: '[data-testid="settings-page"]',
    steps: [
      `([...document.querySelectorAll('*')].find((el) => el.children.length === 0 && (el.textContent||'').trim() === '添加 Provider'))?.click()`,
    ],
    after: '[data-testid="provider-add-dialog"]',
  },
  {
    id: "model-picker",
    viewports: ["390", "768", "1024", "1440"],
    path: "/?fixture=1",
    wait: '[data-testid="work-mode-tabs"], [data-testid="work-navigation"]',
    openFirstSession: true,
    mouse: [
      { click: `([...document.querySelectorAll('[aria-label]')].find((el) => (el.getAttribute('aria-label')||'').includes('本会话模型')))` },
    ],
    after: '[data-testid="session-model-picker"]',
  },
];

const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
/** The standalone preview package's own appearance key (web/kit/nsh.json). */
const KIT_APPEARANCE_KEY = "nsh:com.fde2e.keel.kitgallery:keel:appearance";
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
    hasGalleryTitle: (body.innerText || "").includes("Keel UI Kit Gallery"),
    hasCanvas: !!document.querySelector('[data-testid="canvas-status-bar"]'),
    hasComposer: !!document.querySelector('[data-testid="composer-surface"]'),
    hasCommandPalette: !!document.querySelector('[data-testid="command-palette"]'),
    hasSettingsPage: !!document.querySelector('[data-testid="settings-page"]'),
    hasBoardPage: !!document.querySelector('[data-testid="board-page"], [data-testid="board-queue"]'),
    fillRect: rect('[data-testid="native-shell-fill"]'),
  };
})()`;

const captures = [];
/** Open states a host surface made unreachable (recorded, never counted as a shot). */
const unreachableSpecials = [];
/** Matrix screens whose closed before/after pair is byte-identical (their changed overlay block only paints when open); filled in main after capture. */
const identicalShotFiles = new Set();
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

/** A real CDP pointer click at an element's centre: hover state (the row
 * menu trigger is opacity 0 until its row is hovered) and press handlers see
 * native pointer events, which a DOM `.click()` does not deliver on every host. */
async function elementCenter(chrome, expression) {
  return chrome.evaluate(`(() => { const el = ${expression}; if (!el) return null; const r = el.getBoundingClientRect(); if (r.width === 0 || r.height === 0) return null; return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
}
async function mouseMoveTo(chrome, expression) {
  const point = await elementCenter(chrome, expression);
  if (!point) return false;
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x: point.x, y: point.y });
  await pause(400);
  return true;
}
async function mouseClickAt(chrome, expression, button = "left") {
  const point = await elementCenter(chrome, expression);
  if (!point) return false;
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x: point.x, y: point.y });
  await pause(200);
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", x: point.x, y: point.y, button, clickCount: 1 });
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", x: point.x, y: point.y, button, clickCount: 1 });
  await pause(500);
  return true;
}

/** A JS expression for the first node whose trimmed text is exactly `text`. */
const textNode = (text) => `([...document.querySelectorAll('*')].find((el) => el.children.length === 0 && (el.textContent || '').trim() === ${JSON.stringify(text)}))`;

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

async function captureSpecials(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    if (viewportFilter && !viewportFilter.split(",").includes(viewport.name)) continue;
    for (const locale of LOCALES) {
      await chrome.setLocale(locale);
      for (const theme of THEMES) {
        if (themeFilter && !themeFilter.split(",").includes(theme)) continue;
        for (const special of SPECIALS) {
          if (only && !only.split(",").includes(special.id)) continue;
          if (special.viewports && !special.viewports.includes(viewport.name)) continue;
          const file = path.join(outDir, "shots", phase.id, "specials", `${special.id}-${viewport.name}-${theme}-${locale.id}.png`);
          await chrome.viewport(viewport.width, viewport.height);
          const specialRoot = special.preview && phase.previewUrl ? phase.previewUrl : baseUrl;
          await chrome.navigateWithStorage(`${specialRoot}${special.path.replace("{theme}", theme)}`, theme);
          await chrome.wait(`document.querySelector(${JSON.stringify(special.wait)})`, 30000);
          let opened = false;
          if (special.openFirstSession) {
            await openFirstSession(chrome).catch(() => {});
            await chrome.wait('document.querySelector(\'[data-testid="composer-surface"]\')', 15000).catch(() => {});
            await pause(400);
          }
          for (const action of special.mouse ?? []) {
            if (action.move) await mouseMoveTo(chrome, action.move);
            if (action.waitFor) await chrome.wait(`document.querySelector(${JSON.stringify(action.waitFor)})`, 12000).catch(() => {});
            if (action.click) {
              const clicked = await mouseClickAt(chrome, action.click);
              if (clicked) opened = true;
            }
            if (action.rightClick) {
              const clicked = await mouseClickAt(chrome, action.rightClick, "right");
              if (clicked) opened = true;
            }
            await pause(450);
          }
          for (const step of special.steps ?? []) {
            const result = await chrome.evaluate(step).catch(() => false);
            if (result === true) opened = true;
            await pause(500);
          }
          if (!opened && special.hotkey) await pressModK(chrome);
          if (special.type) {
            const focused = await chrome.evaluate(`(() => { const el = document.querySelector(${JSON.stringify(special.type.selector)}); if (!el) return false; el.focus(); return true; })()`).catch(() => false);
            if (focused) {
              await chrome.cdp("Input.insertText", { text: special.type.text });
              await pause(500);
            }
          }
          let visible = false;
          try {
            if (special.after) {
              await chrome.wait(`document.querySelector(${JSON.stringify(special.after)})`, 12000);
              visible = true;
            }
            if (special.afterText) {
              await chrome.wait(`document.body.innerText.includes(${JSON.stringify(special.afterText)})`, 12000);
              visible = true;
            }
          } catch {
            visible = false;
          }
          if (!visible) {
            const failFile = path.join(outDir, "shots", phase.id, "specials", `${special.id}-${viewport.name}-${theme}-${locale.id}-failed.png`);
            await chrome.screenshot(failFile).catch(() => {});
            const body = await chrome.evaluate("document.body.innerText.slice(0, 600)").catch(() => "");
            console.log(`${phase.id} ${special.id} ${viewport.name} ${theme} ${locale.id} SKIPPED (overlay did not open) body=${JSON.stringify(body)}`);
            if ((special.optionalViewports ?? []).includes(viewport.name)) {
              // The trigger lives in a phone "more" surface the headless driver
              // cannot reach; recorded as a gap in residuals.unreachableInCapture,
              // NOT counted as a passing assertion (no shot exists).
              unreachableSpecials.push(`${special.id} @ ${viewport.name} (${theme})`);
              continue;
            }
            note(`special ${phase.id}/${special.id} ${viewport.name} ${theme}: open state rendered`, false, "overlay did not open in this phase/viewport");
            continue;
          }
          await pause(500);
          const facts = await chrome.evaluate(MATRIX_FACTS);
          const buffer = await chrome.screenshot(file);
          const png = decodePng(buffer);
          captures.push(recordShot({ phase: phase.id, screen: `special-${special.id}`, viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts, special: special.id, preview: special.preview === true }, buffer, png));
          console.log(`${phase.id} ${special.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
        }
      }
    }
  }
}

/** Closed route each product special is opened over (for its open-state probe). */
const SPECIAL_BASE = {
  palette: "workspace",
  "palette-typing": "workspace",
  "palette-empty": "workspace",
  "notifications-dialog": "workspace",
  "sound-menu": "workspace",
  "sound-settings-dialog": "workspace",
  "board-new-task-sheet": "board",
  "board-filters-sheet": "board",
  "provider-add-dialog": "settings-models",
  "model-picker": "conversation",
};

const COMPONENT_IDS = [
  { id: "dialog", name: "Dialog", overlay: true, afterText: "对话框内容" },
  { id: "alert-dialog", name: "AlertDialog", overlay: true, afterText: "删除这个会话" },
  { id: "sheet", name: "Sheet", overlay: true, afterText: "抽屉内容" },
  { id: "tooltip", name: "Tooltip", overlay: true, afterText: "保存并继续" },
  { id: "dropdown-menu", name: "DropdownMenu", overlay: true, afterText: "重命名" },
  { id: "context-menu", name: "ContextMenu", overlay: true, afterText: "复制路径" },
  { id: "command", name: "Command", overlay: true, afterText: "无变换弹层预览 · Command" },
  { id: "toolbar", name: "Toolbar", overflow: true },
];

/** Per-component real open states, not four identical closed cards: the
 * preview canvas forces each component's controlled `open` through
 * `?overlay=<Name>:open` (anchored popups in its untransformed bay), and the
 * Toolbar's own overflow trigger is pressed in the gallery. */
async function captureKitComponents(chrome, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.viewport(viewport.width, viewport.height);
      for (const entry of COMPONENT_IDS) {
        const { id, name } = entry;
        const file = path.join(outDir, "shots", phase.id, "kit", `${id}-${viewport.name}-${theme}-zh.png`);
        if (entry.overlay) {
          await chrome.navigateWithStorage(`${baseUrl}/?mode=canvas&theme=${theme}&overlay=${name}:open`, theme);
          await chrome.wait('document.querySelector(\'[data-testid="canvas-status-bar"]\')', 30000);
          await chrome.wait(`document.body.innerText.includes(${JSON.stringify(entry.afterText)})`, 15000);
          await pause(700);
        } else {
          await chrome.navigateWithStorage(`${baseUrl}/?mode=kit&theme=${theme}`, theme, { [KIT_APPEARANCE_KEY]: theme });
          await chrome.wait(`document.body.innerText.includes("Keel UI Kit Gallery")`, 30000);
          await pause(700);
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
          if (!found) throw new Error(`kit gallery has no ${name} title at ${viewport.name}`);
          await pause(450);
          const clicked = await mouseClickAt(chrome, `document.querySelector('[data-testid="toolbar-overflow"]')`);
          if (!clicked) throw new Error(`kit gallery Toolbar has no overflow trigger at ${viewport.name}`);
          await chrome.wait(`document.body.innerText.includes(${JSON.stringify("清空格式")})`, 12000);
          await pause(500);
        }
        const facts = await chrome.evaluate(MATRIX_FACTS);
        const buffer = await chrome.screenshot(file);
        const png = decodePng(buffer);
        captures.push(recordShot({ phase: phase.id, screen: `kit-${id}`, viewport: viewport.name, theme, locale: "zh", file: path.relative(outDir, file), facts, preview: true }, buffer, png));
        console.log(`${phase.id} kit-${id} ${viewport.name} ${theme} zh luma=${png.averageLuminance.toFixed(3)}`);
      }
    }
  }
}

/** B4 changed-file map. Every changed file gets either a before/after pair
 * (its own screen matrix, its own open state, or the shared sg component's
 * representative open state with the file's own state pinned by the TUI suite)
 * or an explicit exemption. */
const EXEMPTIONS = {
  // Unreachable in the packaged fixture/driver.
  "web/App.tsx": ["type 2", "App.tsx mounts the root delete AlertDialog, which opens from a session row menu. Headless CDP does not deliver the secondary click / hover-only menu trigger, so the alert is not captured; books.tui.test.tsx and the delete-session journey cover it."],
  "web/src/screens/delete-dialog.tsx": ["type 2", "The root delete AlertDialog opens from a session row menu; headless CDP does not deliver the menu trigger, so the alert is not captured. Its AlertDialog block shares the sg ConfirmDialog captured by special notifications/provider-add; the delete journey is covered by books.tui.test.tsx."],
  "web/src/screens/session-freeze.tsx": ["type 2", "The freeze dialog opens from a session row menu; headless CDP does not deliver the menu trigger. It shares the sg Dialog surface captured by the notifications dialog; the freeze journey is covered by the session-freeze TUI assertions."],
  "web/src/ui/kit/components/context-menu.tsx": ["type 2", "The context menu opens on the secondary button / context-menu key, which the headless CDP driver does not deliver. work-navigation.test.tsx covers its six product call sites (open, disabled items, dismissal) after the menu -> items migration."],
  "web/src/screens/share-dialog.tsx": ["type 2", "The share dialog opens from a resource share action on the account/bot/team pages; the fixture journey does not reach one. Its B4 change is the Dialog/AlertDialog adapter blocks, covered by share-dialog TUI assertions in books.tui.test.tsx."],
  "web/src/screens/work-draft-panel.tsx": ["type 2", "The draft-abandon alert mounts only inside an in-progress work draft; the fixture does not start one. The work-draft unit tests cover the abandon flow and the alert shares the sg ConfirmDialog captured by kit-alert-dialog/overlay.test.tsx."],
  "web/src/surfaces/image/index.tsx": ["type 2", "The image surface (preview/config Dialogs + Tooltip anchor) mounts only for an image attachment; the fixture conversation does not open one. image.test.tsx drives the surface's real generate/edit/retry/cancel flows; the preview/config dialogs share the sg Dialog/AlertDialog captured by kit-dialog/kit-alert-dialog, and the Tooltip anchor is pinned by kit-tooltip/overlay.test.tsx."],
  "web/src/surfaces/mcp-app/view.tsx": ["type 2", "The MCP app fullscreen Dialog mounts only for a live MCP app call; the fixture does not provide one. bridge.test.ts pins the displayMode transition, layout.test.ts the frame geometry; the Dialog width/maxWidth/maxHeight mapping is recorded in design §3.2 and uses the sg Dialog adapter captured by kit-dialog."],
  "web/src/ui/kit/components/tooltip.tsx": ["type 2", "sg Tooltip is hover/focus driven and the headless CDP driver does not rest a pointer; the preview canvas forces the real sg Tooltip open in kit-tooltip, and overlay.test.tsx/teams.web.test pin the anchor form and hint content."],
  // Tooling / generated / documentation.
  "web/src/screens/command-palette-states.harness.tsx": ["type 1", "Test harness only (injects a command transport for the palette loading/ready TUI gate); no product pixels."],
  "scripts/preview-canvas-evidence.mjs": ["type 1", "Evidence driver only: the deleted TooltipText scenario now runs on Separator (single-variant case); no product pixels."],
  "site/citations.lock.json": ["type 1", "Citation lock only: settings-plugins repointed to settings.tsx:6672; check-citations passes (1506 citations)."],
  "site/docs/harness/plugins/index.md": ["type 1", "Documentation only: the settings-plugins citation moves to settings.tsx:6672."],
  "site/docs/zh/harness/plugins/index.md": ["type 1", "Documentation only: the settings-plugins citation moves to settings.tsx:6672."],
  "web/src/surfaces/mcp-app/layout.ts": ["type 1", "Layout helper only: the dead fullscreenDialogStyle (sg width/maxWidth/maxHeight replaced it) is removed; frame geometry is pinned by layout.test.ts."],
  "scripts/kit-disposition.mjs": ["type 1", "Guard script only: the toolbar waiting entry moved to consumed and the overflow dependency is recorded; no product pixels."],
  "scripts/sg-no-style-override.mjs": ["type 1", "Guard script only: toolbar's pre-existing glassTabsTray is recorded as its one allowed helper for the bounded overflow consume."],
  "web/kit/kit-registry.generated.tsx": ["generated beside its input", "Regenerated by `node web/kit/gen-registry.mjs` beside kit-manifest/preview-manifest; `gen-registry.mjs --check` reports registry-freshness PASS (byte-identical)."],
  "openspec/changes/keel-sg-component-migration/design.md": ["type 1", "Change documentation only (B4 dispositions recorded in §3.2; §9.9 single-construction note)."],
  "openspec/changes/keel-sg-component-migration/tasks.md": ["type 1", "Change bookkeeping only (B4 checkboxes ticked truthfully; B4.10c closed on the sg-v2.1.0 pin)."],
  "openspec/changes/keel-sg-component-migration/proposal.md": ["type 1", "Change status text only (B4 PR rebased onto sg-v2.1.0 / main 6544183a)."],
  "openspec/changes/keel-sg-component-migration/s3-b0-evidence-runbook.md": ["type 1", "Change documentation only (B4 PR captured on sg-v2.1.0 / main 6544183a)."],
  "openspec/changes/keel-sg-component-migration/s3-b0-retained-upstream-register.md": ["type 1", "Register text only (toolbar's overflow dependency consumed; #111 single-construction resolved on the sg-v2.1.0 pin)."],
  "openspec/changes/keel-sg-component-migration/specs/solid-glass-component-migration/spec.md": ["type 1", "Spec delta only: B4 delivered on the pinned sg-v2.1.0 (overlay API unchanged, #111 consumed, harness Breadcrumb items API, Command props forwarded)."]
};

const REGISTRANT = "wedge1";
const CAPTURE_DATE = "2026-12-21";

const shotMatrix = (phase, screen, viewport = "1024", theme = "dark") => `shots/${phase}/matrix/${screen}-${viewport}-${theme}-zh.png`;
const shotSpecial = (phase, id, viewport = "1024", theme = "light") => `shots/${phase}/specials/${id}-${viewport}-${theme}-zh.png`;
const shotKit = (phase, id, theme = "light") => `shots/${phase}/kit/${id}-1024-${theme}-zh.png`;

/** Files whose own open state was captured; the value is the special id. */
const OPEN_STATE = {
  "web/src/screens/app-chrome.tsx": "sound-settings-dialog",
  "web/src/screens/board/page.tsx": "board-new-task-sheet",
  "web/src/screens/board/queue.tsx": "board-filters-sheet",
  "web/src/screens/board/state.ts": { id: "board-filters-sheet", viewport: "390" },
  "web/src/screens/command-palette.tsx": "palette",
  "web/src/screens/model-picker.tsx": "model-picker",
  "web/src/screens/settings.tsx": "provider-add-dialog",
  "web/src/screens/system-bar.tsx": "notifications-dialog",
  "web/src/ui/kit/components/command.tsx": { id: "palette-typing", viewport: "1024" },
  "web/src/ui/kit/components/dialog.tsx": { id: "notifications-dialog", viewport: "768" },
  "web/src/ui/kit/components/dropdown-menu.tsx": "sound-menu",
};

/** The representative closed-screen matrix for a changed call-site file. */
const SCREEN_OF = {
  "web/src/screens/board/automation.tsx": "board",
  "web/src/screens/session-list.tsx": "workspace",
  "web/src/screens/work-navigation.tsx": "workspace",
  "web/src/screens/board/sync.tsx": "board-sync",
  "web/src/screens/board/task.tsx": "board-task",
  "web/src/screens/books/accounts.tsx": "identity",
  "web/src/screens/books/bots.tsx": "identity",
  "web/src/screens/books/groups.tsx": "identity",
  "web/src/screens/books/records.tsx": "records",
  "web/src/screens/books/run.tsx": "identity",
  "web/src/screens/books/task-panel.tsx": "conversation",
  "web/src/screens/books/teams.tsx": "identity",
  "web/src/screens/composer.tsx": "conversation",
  "web/src/screens/sandbox-grants.tsx": "settings-devices",
  "web/src/screens/sandbox-tree.tsx": "settings-devices",
  "web/src/screens/settings-devices.tsx": "settings-devices",
  "web/src/screens/settings-skills.tsx": "settings-skills",
};

/** All captures for a matrix screen across viewports/themes/locales. */
function snapshotsByScreen(screen, phase) {
  return captures.filter((c) => c.phase === phase && c.screen === screen);
}

function coverageFor(file) {
  if (EXEMPTIONS[file]) return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/")) {
    return { kind: "exempt", exemptionType: "type 1", proof: "Change documentation/spec/bookkeeping only for this batch; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (/\.(test|harness)\.(tsx?|ts)$/.test(file) || /\/harness-[^/]+\.tsx$/.test(file)) {
    return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only (B4 TUI/selector migration or the sg-v2.1.0 single-construction probe); no product pixels.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (file === "web/kit/kit-manifest.tsx") {
    return visual(["kit"], shotMatrix("before", "kit"), shotMatrix("after", "kit"), "Kit gallery matrix at 1024 dark zh (B4 entries Dialog/AlertDialog/Sheet/Tooltip/DropdownMenu/ContextMenu/MenuSeparator/Command); before/after differ only in the gallery header status/dock counts (246→242 and 100→96), not in all 8 component cards — the per-component open states are the kit-<id> shots.");
  }
  if (file === "web/kit/preview/components-canvas.tsx") {
    return visual(["kit-tooltip"], shotKit("before", "tooltip", "dark"), shotKit("after", "tooltip", "dark"), "Preview canvas Tooltip open state (anchor form) at 1024 dark zh; components-canvas renders the Tooltip anchor the manifest now declares.");
  }
  if (file === "web/kit/preview/preview-manifest.tsx" || file.startsWith("web/kit/preview/")) {
    return visual(["kit-command"], shotKit("before", "command", "dark"), shotKit("after", "command", "dark"), "Preview canvas Command open state at 1024 dark zh; preview-manifest maps the CommandAction/MenuAction type aliases it excludes.");
  }
  if (file === "web/src/ui/kit/components/tooltip.tsx") {
    return visual(["kit-tooltip"], shotKit("before", "tooltip"), shotKit("after", "tooltip"), "Preview canvas Tooltip open state (anchor form, sg bubble) at 1024 light zh; hover-only product tooltips are pinned by overlay.test.tsx and teams.web.test.");
  }
  if (file === "web/src/ui/kit/components/alert-dialog.tsx") {
    return visual(["kit-alert-dialog"], shotKit("before", "alert-dialog"), shotKit("after", "alert-dialog"), "sg ConfirmDialog with its destructive confirm open on the preview canvas; confirm/cancel/dismiss is pinned by overlay.test.tsx.");
  }
  if (file === "web/src/ui/kit/components/toolbar.tsx") {
    return visual(["kit-toolbar"], shotKit("before", "toolbar"), shotKit("after", "toolbar"), "Toolbar card with its sg overflow menu open (heading in the muted text role at 11/600); the bounded block is exercised by toolbar-followup TUI.");
  }
  if (file === "web/src/ui/kit/components/sheet.tsx") {
    return visual(["kit-sheet"], shotKit("before", "sheet"), shotKit("after", "sheet"), "Preview canvas Sheet open state (right side, sg panel) at 1024 light zh; the product Sheets share this adapter and are pinned by board/books/groups TUI.");
  }
  if (OPEN_STATE[file]) {
    const spec = OPEN_STATE[file];
    const id = typeof spec === "string" ? spec : spec.id;
    const viewport = typeof spec === "string" ? "1024" : spec.viewport;
    return visual([`special-${id}`, "matrix"], shotSpecial("before", id, viewport), shotSpecial("after", id, viewport), `Open state: special ${id} at ${viewport} light zh (the same user steps in both builds).`);
  }
  if (file === "web/src/screens/settings-storage.tsx") {
    return visual(["settings-storage"], shotMatrix("before", "settings-storage"), shotMatrix("after", "settings-storage"), "Settings storage screen (AlertDialog closed state); its dialog block shares the sg ConfirmDialog whose destructive open state is captured in kit-alert-dialog and pinned by overlay.test.tsx.");
  }
  const screen = SCREEN_OF[file];
  if (screen) {
    const before = shotMatrix("before", screen);
    const after = shotMatrix("after", screen);
    if (identicalShotFiles.has(screen)) {
      // The closed matrix snapshot is byte-identical before/after: the file's
      // changed block is an overlay that only paints when open, so a "visual"
      // row pointing at an identical pair would overstate the evidence. Its
      // open surface is the component's B4 special/kit capture and the TUI
      // suite; this row is exempt (the closed pair is still on disk).
      return {
        kind: "exempt",
        exemptionType: "type 2",
        screens: [screen],
        proof: `Closed-state matrix ${screen} pair is byte-identical (${before} == ${after}): the changed block is an overlay that only renders when open. Its open surface is captured by the B4 specials/kit cards (the component's open state) and pinned by the B4 TUI suite.`,
        registrant: REGISTRANT,
        date: CAPTURE_DATE,
      };
    }
    return visual([screen], before, after, `Screen matrix ${screen} at 1024 dark zh; the file's overlay block shares the sg component surface captured by the OPEN_STATE specials.`);
  }
  return { kind: "uncovered", screens: [] };
}

function visual(screens, before, after, note) {
  // A referenced shot that is not on disk is not evidence: never report a
  // missing pair as covered (the template checker repeats this independently).
  const missing = [before, after].filter((file) => !existsSync(path.join(outDir, file)));
  if (missing.length > 0) {
    return { kind: "uncovered", screens, missing, note: `missing shot(s): ${missing.join(", ")}` };
  }
  return { kind: "visual", screens, before, after, registrant: REGISTRANT, date: CAPTURE_DATE, note };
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
<title>S3 B4 overlay components — before/after evidence</title>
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
<h1>S3 B4 overlay components — before/after evidence</h1>
<p class="muted">Change <code>keel-sg-component-migration</code> batch B4 (#528 #519). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (main 6544183a, sg-v2.1.0 pin, Keel-painted overlays), after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (7 pinned Solid Glass overlay adapters + migrated call sites + Breadcrumb items API). Generated ${escapeHtml(report.generatedAt)}; <code>sg-v2.1.0</code> consumed as-is (no Keel override).</p>
<div class="cards">
  <div class="card"><span class="muted">total captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">matrix captures</span><b>${report.matrixScreens ? report.matrixScreens : "—"}</b></div>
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
  let prior = null;
  const phases = [
    { id: "before", dir: beforeDir, port: 13790, commit: baseCommit, previewDir: beforePreviewDir, previewPort: 13793 },
    { id: "after", dir: afterDir, port: 13791, commit: codeCommitFull, previewDir: afterPreviewDir, previewPort: 13794 },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    await startStatic(phase.dir, phase.port);
    if (existsSync(path.join(phase.previewDir, "index.html"))) {
      await startStatic(phase.previewDir, phase.previewPort);
      phase.previewUrl = `http://127.0.0.1:${phase.previewPort}`;
    }
  }
  if (reuse && existsSync(path.join(outDir, "report.json"))) {
    // Re-render coverage/report from the shots already on disk (mapping-only
    // fixes after a full capture; the browser is not started again).
    prior = JSON.parse(readFileSync(path.join(outDir, "report.json"), "utf8"));
    captures.push(...prior.captures);
    // Optional-viewport gaps are not captures; carry them across a re-render.
    for (const entry of prior.residuals?.unreachableInCapture ?? []) {
      if (entry.startsWith("open state not reachable in the headless driver: ")) unreachableSpecials.push(entry.slice("open state not reachable in the headless driver: ".length));
    }
    console.log(`evidence: reuse ${captures.length} captures from the prior report`);
  } else {
    const chrome = await new Chrome(13792).start();
    try {
      for (const phase of phases) {
        const baseUrl = `http://127.0.0.1:${phase.port}`;
        if (!only) await captureMatrix(chrome, phase, baseUrl);
        await captureSpecials(chrome, phase, baseUrl);
        if (!only) await captureKitComponents(chrome, phase, phase.previewUrl ?? baseUrl);
      }
    } finally {
      await chrome.close();
      for (const server of servers) server.close();
    }
  }

  const byKey = new Map();
  for (const capture of captures) byKey.set(`${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`, capture);

  for (const capture of captures) {
    const label = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    const facts = capture.facts;
    const kit = capture.screen.startsWith("kit");
    const preview = capture.preview === true || kit;
    if (capture.special) {
      const specialDef = SPECIALS.find((entry) => entry.id === capture.special);
      // The overlay's own open state is probed from the captured facts: a
      // preview special must show the canvas and its marker, and a product
      // special must add its overlay text over the closed route (and, for the
      // palette, still mount the palette). Name is phase-qualified: before
      // and after are different captures, not duplicate assertions.
      let open = false;
      let probe = "unknown special";
      if (specialDef?.preview) {
        const marker = specialDef.afterText ? capture.facts.text.includes(specialDef.afterText) : true;
        open = capture.facts.hasCanvas && marker;
        probe = `canvas=${capture.facts.hasCanvas} marker=${marker}${specialDef.afterText ? ` text=${JSON.stringify(specialDef.afterText)}` : ""}`;
      } else if (specialDef) {
        const baseScreen = SPECIAL_BASE[specialDef.id];
        const base = baseScreen && byKey.get(`${capture.phase}/${baseScreen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
        const grew = Boolean(base) && capture.facts.textLength > base.facts.textLength;
        const palette = !specialDef.id.startsWith("palette") || capture.facts.hasCommandPalette;
        open = grew && palette;
        probe = `textLength=${capture.facts.textLength} base=${base ? base.facts.textLength : "missing"}${specialDef.id.startsWith("palette") ? ` palette=${capture.facts.hasCommandPalette}` : ""}`;
      }
      note(`special ${capture.phase}/${capture.special} ${capture.viewport} ${capture.theme}: open state rendered`, open, probe);
    }
    note(`${label}: screen rendered with body text`, facts.textLength > 80, `textLength=${facts.textLength} lang=${facts.lang}`);
    if (!preview) {
      note(`${label}: <html lang> matches capture locale`, facts.lang === "zh-CN", `lang=${facts.lang || "(missing)"}`);
      note(`${label}: no horizontal overflow`, facts.overflowsX === false, `docScrollWidth=${facts.docScrollWidth} innerWidth=${facts.viewport.width}`);
    }
    const kitComponent = capture.screen.startsWith("kit-");
    if (kit && (!kitComponent || capture.screen === "kit-toolbar")) {
      note(`${label}: kit gallery mounted`, facts.hasKit || facts.hasGalleryTitle, `kit=${facts.hasKit} galleryTitle=${facts.hasGalleryTitle}`);
    } else if (kitComponent || capture.preview === true) {
      note(`${label}: preview canvas mounted`, facts.hasCanvas, `canvas=${facts.hasCanvas}`);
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
    if (capture.special === "palette") note(`${label}: command palette overlay mounted`, facts.hasCommandPalette, `palette=${facts.hasCommandPalette}`);
    if (capture.screen.startsWith("settings")) note(`${label}: settings page mounted`, facts.hasSettingsPage, `settings=${facts.hasSettingsPage}`);
    if (capture.screen.startsWith("board")) note(`${label}: board page mounted`, facts.hasBoardPage, `board=${facts.hasBoardPage}`);
  }

  const lumaGroups = new Map();
  for (const capture of captures) {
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

  // B4 changes product pixels only where an overlay is open (or a kit card
  // renders one); a closed screen that merely hosts an overlay may stay
  // identical — its open-state special is the non-vacuous pair.
  const diffCounts = new Map();
  for (const capture of captures) {
    if (capture.phase !== "before") continue;
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!after) { note(`pair/${capture.screen}/${capture.viewport}/${capture.theme}: matching after capture exists`, false, "missing"); continue; }
    if (after.sha256 !== capture.sha256) diffCounts.set(capture.screen, (diffCounts.get(capture.screen) ?? 0) + 1);
  }
  for (const screen of ["kit", "special-palette", "special-palette-typing", "special-palette-empty", "special-alert-dialog-confirm", "special-notifications-dialog", "special-sound-settings-dialog", "special-sound-menu", "special-board-new-task-sheet", "special-board-filters-sheet", "special-provider-add-dialog", "special-model-picker"]) {
    note(`screen ${screen} renders a B4 overlay (before/after differ)`, (diffCounts.get(screen) ?? 0) > 0, `differing cells=${diffCounts.get(screen) ?? 0}/8`);
  }
  // Closed matrix screens: every one must be either byte-identical before/after
  // (overlay-only change) or differ in a recorded number of cells; all 13 are
  // expected identical in this batch. Assert the recorded classification is
  // all-identical (not a tautology: a screen whose closed state changed in some
  // cell would fail this check until it is moved into the differing set).
  const closedScreens = ["workspace", "conversation", "settings", "settings-models", "settings-devices", "settings-skills", "settings-storage", "board", "board-task", "board-sync", "identity", "records", "plugins"];
  const closedStates = closedScreens.map((screen) => ({ screen, differing: diffCounts.get(screen) ?? 0 }));
  note(
    "closed matrix screens: all 13 are byte-identical before/after (overlay-only changes)",
    closedStates.every((entry) => entry.differing === 0),
    closedStates.map((entry) => `${entry.screen}=${entry.differing}/8`).join(" "),
  );
  note("before/after packaged bundles differ", phases[0].package.sha256 !== phases[1].package.sha256, `${phases[0].package.sha256.slice(0, 10)} != ${phases[1].package.sha256.slice(0, 10)}`);

  // Screens whose closed matrix pair is byte-identical before/after: those
  // files' changed overlay blocks only paint when open (open states are the
  // specials/kit captures). Used by coverageFor to report them as exempt
  // rather than as visual rows over identical pairs.
  identicalShotFiles.clear();
  for (const screen of new Set(Object.values(SCREEN_OF))) {
    const shotBefore = snapshotsByScreen(screen, "before");
    const shotAfter = snapshotsByScreen(screen, "after");
    if (shotBefore.length > 0 && shotAfter.length === shotBefore.length) {
      const beforeSig = shotBefore.map((c) => c.sha256).sort().join(",");
      const afterSig = shotAfter.map((c) => c.sha256).sort().join(",");
      if (beforeSig === afterSig) identicalShotFiles.add(screen);
    }
  }
  const identicalPairCount = (() => {
    let same = 0, total = 0;
    for (const capture of captures) {
      if (capture.phase !== "before" || capture.special || capture.screen.startsWith("kit-")) continue;
      const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
      if (!after) continue;
      total += 1;
      if (after.sha256 === capture.sha256) same += 1;
    }
    return { same, total };
  })();
  // Two capture paths land on the same sg AlertDialog open state (the product
  // AlertDialog:open preview path and the kit gallery alert-dialog card). They
  // are the same component in the same state: byte-equal across all 8 cells is
  // expected and disclosed, not a visual-row double count.
  const alertSpecialKit = (() => {
    let same = 0, total = 0;
    for (const capture of captures) {
      if (capture.phase !== "before" || capture.screen !== "special-alert-dialog-confirm") continue;
      const kit = byKey.get(`before/kit-alert-dialog/${capture.viewport}/${capture.theme}/${capture.locale}`);
      const afterSpecial = byKey.get(`after/special-alert-dialog-confirm/${capture.viewport}/${capture.theme}/${capture.locale}`);
      const afterKit = byKey.get(`after/kit-alert-dialog/${capture.viewport}/${capture.theme}/${capture.locale}`);
      total += 1;
      if (kit && afterSpecial && afterKit && kit.sha256 === capture.sha256 && afterKit.sha256 === afterSpecial.sha256) same += 1;
    }
    return { same, total };
  })();
  note(
    "alert-dialog-confirm special and kit-alert-dialog render the same sg state (byte-equal disclosed)",
    alertSpecialKit.total > 0 && alertSpecialKit.same === alertSpecialKit.total,
    `${alertSpecialKit.same}/${alertSpecialKit.total} cells byte-equal before/after between the two capture paths (same sg ConfirmDialog, same open state; each is one unit-dimension row, not a visual-row double count).`,
  );

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");
  // Closed-pair disclosure: every closed matrix cell is identical except the
  // kit gallery cell(s) whose own matrix pair differs; and every closed-state
  // file is exempted instead of claiming a visual row over an identical pair.
  // (The count is tied to the kit's differing cells, not a tautological <=.)
  const closedExempted = changedFiles
    .filter((entry) => entry.kind === "exempt" && entry.exemptionType === "type 2" && entry.screens?.some((screen) => identicalShotFiles.has(screen)))
    .map((entry) => entry.path);
  const kitDiffering = diffCounts.get("kit") ?? 0;
  note(
    "closed matrix pairs are disclosed and exempted (no visual row over an identical pair)",
    identicalPairCount.total > 0 && identicalPairCount.same > 0 && identicalPairCount.same === identicalPairCount.total - kitDiffering && kitDiffering > 0 && closedExempted.length > 0 && changedFiles.filter((entry) => entry.kind === "visual" && entry.screens?.some((s) => identicalShotFiles.has(s))).length === 0,
    `${identicalPairCount.same}/${identicalPairCount.total} matrix before/after pairs byte-identical (${kitDiffering} differing kit cell(s)); ${closedExempted.length} closed-state file(s) reported type 2 exemption.`,
  );


  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  // sg-v2.1.0 #111/#114 single construction: a browser cannot read nsh mount
  // effects, so the two TUI probes that count them are executed here and their
  // real output is recorded as evidence assertions at this code commit.
  // Runs under --reuse too: reuse only skips the browser capture, and the
  // test evidence at the code commit must be re-executed (groups-ledger web fix
  // included).
  {
    const probeEnv = {
      ...process.env,
      PATH: `${process.env.HOME}/.cargo/bin:/opt/homebrew/opt/llvm/bin:${process.env.PATH ?? ""}`,
      RUSTUP_TOOLCHAIN: "stable",
    };
    for (const [label, file, args] of [
      ["sg-v2.1.0 Dialog/Sheet single construction (overlay.test.tsx mount counters 1/2, never 4)", "src/ui/kit/components/overlay.test.tsx", ["--target", "tui", "src/ui/kit/components/overlay.test.tsx"]],
      ["sg-v2.1.0 single construction on the real Bot grant Sheet (sandbox-grants.tui.test.tsx bot-sheet reads 1/1 then 2/2)", "src/screens/sandbox-grants.tui.test.tsx", ["--target", "tui", "src/screens/sandbox-grants.tui.test.tsx"]],
      ["web-extras regression: groups-ledger.web.test.tsx (LedgerSheet diff geometry inside sg Sheet group-ledger-sheet-body)", "src/screens/books/groups-ledger.web.test.tsx", ["src/screens/books/groups-ledger.web.test.tsx"]],
      ["review round 2 A-axis P1: settings-provider-add.test.tsx busy close guard keeps dialog / free close dismisses", "src/screens/settings-provider-add.test.tsx", ["--target", "tui", "src/screens/settings-provider-add.test.tsx"]],
    ]) {
      const run = spawnSync("nsh", ["test", ...args], { cwd: path.join(REPO, "web"), env: probeEnv, encoding: "utf8", timeout: 420000 });
      const tail = (run.stdout ?? "").split("\n").filter((line) => /tests: .*passed|single|单次构造|construct once|bot=|mounts:|HEADLESS:/.test(line)).slice(-4).join(" | ");
      note(label, run.status === 0, `exit=${run.status}; ${tail || (run.stderr ?? "").slice(0, 200)}`);
    }
  }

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
        "Dialog: size default -> md; nav/navWidth (no product use), fill (MCP fullscreen uses width/maxWidth/maxHeight), showClose (sg always renders its own control), explicit close flags and style are dropped; sg's panel is centred and 420/360/640 wide.",
        "Dialog: sg names a dialog from its title and has no accessibilityLabel; the three custom-label sites (command-palette, model-picker, MCP app view) keep their visible title as the name (accepted Owner residual).",
        "Dialog (command palette spike): the titleless zero-padding card becomes sg's native titled header + close control and the sg Command's own glass pane; no Keel modal paint (accepted sg-native look).",
        "Dialog close guard (review round 2 A-axis P1): base closeOnEscape/closeOnBackdropPress flags have no sg prop. ProviderAddDialog passes the adapter's optional closeGuard={providerAddFlowBusy}: a refused user close pulses the adapter's controlled open false->true so the same sg Dialog re-opens while the busy flow refuses closeProviderAdd (no sg fork, no paint; pinned by settings-provider-add.test.tsx busy close/native Escape and free close cases; native Escape added in #584, run inside this capture). Accepted delta: the false->true pulse remounts the sg Dialog on each refused close (entry fade and local child state such as the credential field query reset), accepted to avoid an sg fork or painted surface.",
        "AlertDialog: destructive -> tone=destructive; size maps ButtonSize (sm/lg pass, default/field -> md); close flags are sg defaults; a confirm also passes through the dialog close notification, so onCancel handlers stay idempotent.",
        "Sheet: showClose/onClose/close flags/style are dropped; the product's sheet height/maxHeight styles are gone (sg's own panel sizing). An inner flex Scroll cannot resolve against sg's body on the TUI; sheet bodies bound it with a window-based maxHeight on the Keel ScrollArea (layout only).",
        "Sheet: the released Drawer was evaluated and not used (every Keel sheet names its side; no use case is replaced, no duplicate).",
        "DropdownMenu/ContextMenu: menu-level accessibilityLabel stays on a no-paint wrapper (sg has no such prop); onOpenChange.reason is not recoverable from sg's boolean (toolbar maps close->cancel, open->triggerPress); margin is removed.",
        "DropdownMenu/ContextMenu: item testIDs that the product asserted (app-chrome 2, account 1, session freeze rows) move to role:menuitem[<label>] selectors because sg data rows carry no per-item id; custom sg MenuItem children still support testID/accessibilityLabel.",
        "Command: pinned sg-v2.1.0 (unchanged from sg-v1.11.1) provides onCancel/autoFocus/loading/searchSuffix and B4 forwards all four (Escape with an empty query closes the palette, the field takes keys on open, the catalog shows the busy list and spinner); the JSX empty slot remains sg's localized emptyText, header/searchable/filterable/onHighlightChange stay sg-side, and the list is sg's fixed 320pt viewport instead of the window-sized cap (rows past the fold are reached by query). Palette rows without their own icon take their section's icon, so sg's circle-check fallback never reads as a selection.",
        "Tooltip: the anchor form replaces the tooltip={<Tooltip/>} slot; defaultOpen/style are dropped; TooltipText is deleted (no product caller); teams' 330px maxWidth hint uses sg's 280 cap.",
        "Toolbar overflow: margin removed (offset stays 6); headings are non-interactive Text in sg's muted role with literal 11/600 (design §3.1) and are never MenuItems; the module disposition is consumed with the family's pre-existing glassTabsTray as its one allowed helper.",
        "Overlay surfaces: sg's backdrop is its own tint (the old Keel backdrop's blur(4px) shade is gone); a checked menu row shows sg's check glyph instead of the muted row icon/tint; popups anchor to the trigger edge, so app-chrome's sound menu passes align=end to keep its popup inside the viewport after margin was removed.",
        "Evidence shape: closed-state matrix screens whose overlay block only paints when open have byte-identical before/after pairs (disclosed in assertions); those files are reported as type 2 exemptions referencing the open-state special/kit capture and the TUI suite, so no visual row claims an identical pair as a visual change.",
        "Command loading/searchSuffix: the packaged fixture answers the command catalog synchronously in-process, so no web special shows the palette's in-flight state; the TUI gates pin it (kit form.test tests the adapter's loading + suffix; command-palette-states.test/harness injects a pending transport and asserts the palette passes loading and shows the spinner, hiding the empty row).",
        "Breadcrumb (B3 API on the B4 harness): harness-overlay.tsx builds items [{label:首页,onPress},{label:设置}] after B3 deleted the compound parts; overlay.test.tsx presses label:首页 and waits for 已选 首页. The harness is a TUI-only file, so no web special captures it.",
        "sg-v2.1.0 single construction (#111/#114): pinned sg Dialog/Sheet memoize DialogBody/DialogFooter/SheetBody/SheetFooter with computed(), so each open constructs lazy children once (mount effect 1, reopen 2, never 4). DOM/browser capture cannot count nsh mount effects, so this is pinned by the TUI probes run in this capture: kit harness Dialog/Sheet mount counters (overlay.test.tsx) and the real Bot grant Sheet read counters (sandbox-grants.tui.test.tsx bot-sheet: bot=1 device=1 on first open, bot=2 device=2 on reopen).",
      ],
      residualOwnerItems: [
        "Upstream #111 (Dialog/Sheet children constructed twice) is RESOLVED on the pinned sg-v2.1.0 (a5e55c8d; upstream #114 computed() memos in src/sg/kit/overlays.tsx DialogBody/DialogFooter/SheetBody/SheetFooter). Verified on this code commit by the TUI probes run inside this capture: overlay.test.tsx mount counters (1 / 2, never 4) and sandbox-grants.tui.test.tsx bot-sheet read counters (bot=1 device=1, bot=2 device=2 on reopen). No fork/vendor and no Keel workaround: the earlier call sites (sandbox-grants, work-navigation logo tickets, persona rich.on) are single-constructed now; A2's Filters Escape binding still lives outside the Sheet children.",
        "Dialog custom a11y labels (command-palette/model-picker/MCP app) are replaced by the visible title name; a11y review must confirm no lost context.",
        "DropdownMenu/ContextMenu menu-level labels live on a layout wrapper; a11y review must confirm the wrapper name is announced once.",
        "Sheet inner Scrolls are bounded with windowSize().height - 200; the fullscreen sheets keep their content scrollable but not edge-to-edge.",
      ],
      unreachableInCapture: [
        "context menus (secondary button/context-menu key not delivered by headless CDP; kit-context-menu captures the real sg ContextMenu open on the preview canvas; work-navigation.test.tsx covers the product row ContextMenu)",
        "hover-only tooltips (kit-tooltip forces the real sg Tooltip open on the preview canvas; overlay.test.tsx/teams.web.test pin anchor + hint content)",
        "delete dialog, session-freeze dialog, share dialog, work-draft abandon, image surface and MCP app fullscreen (their triggers are row menus, share actions or non-fixture surfaces; each is a named type 2 exemption with its real test proof)",
        "notifications dialog, sound menu and sound settings at 390: their triggers live in the phone more panel, which the headless driver does not open; captured at 768/1024/1440 (palette, model picker, provider-add, board sheets and the destructive AlertDialog do include 390).",
        "matrix closed screens host overlays that only paint when open: before/after pairs are byte-identical and the files are type 2 exemptions quoting their open-state special/kit capture",
        ...unreachableSpecials.map((entry) => `open state not reachable in the headless driver: ${entry}`),
      ],
    },
  };
  const report = {
    change: "keel-sg-component-migration",
    slice: "S3 B4 overlay components (#528 #519)",
    ownerRule: "Pinned sg-v2.1.0 (a5e55c8de29d9b78e6f7f03eb5c353fa698156ce) consumed as-is; no Keel surface/ink/geometry/radius/shadow override; layout-only wrappers only (Owner 2026-12-19).",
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
      matrixCaptures: captures.filter((capture) => SCREENS.some((screen) => screen.id === capture.screen)).length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
      changedFiles: changedFiles.length,
      differingCells: Object.fromEntries([...diffCounts].sort()),
    },
    matrixScreens: captures.filter((capture) => SCREENS.some((screen) => screen.id === capture.screen)).length,
    changedFiles,
    captures,
    coverage,
  };
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  // `--reuse` skips the browser branch and therefore its `finally`; close the
  // static servers here so the process exits after re-rendering the report.
  for (const server of servers) if (server.listening) server.close();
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
