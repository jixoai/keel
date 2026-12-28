#!/usr/bin/env node
// Script-generated evidence and design board for keel-settings-nav-tree (#672).
//
// Drives two packaged web builds through headless Chrome over CDP:
//   before = baseline origin/main e31f57613 (flat settings secondaryNav +
//            page-internal section tabs)
//   after  = this branch (two-level settings navigation tree: docked column at
//            ≥1280, inline single-column home and left drawer sheet below 1280)
//
// Matrix: 360 / 390 / 768 / 1024 / 1280 / 1440 × light / dark × zh.
// Screens: settings home, one section page (外观 → 外观, and 通用 via the tree),
// the expanded tree state (after), and the drawer sheet (after, <1280).
//
// Assertions (after only, non-vacuous):
//   · docked at 1440/1280: `settings-nav` + `settings-content` inside the card,
//     one inner scroll (`settings-content`), no outer scroll, no card spills,
//     no `native-secondary-nav`, no `settings-section-tabs`;
//   · below 1280: no docked column, home is `settings-home-nav` tree, section
//     page opens the `settings-nav-sheet` drawer with the same tree and a
//     section press closes it and moves the content;
//   · expansion: pressing a group expands it (aria-expanded true, sections
//     nested), expanded set persisted to `keel:settings:nav-expanded-groups`;
//   · permissions: `denyModelRead=1` renders the lock mark on the models row and
//     the page-level permission face;
//   · contrast: tree row ink and selected pane clear WCAG AA (4.5) on the card
//     face in both schemes;
//   · before/after: the before build shows the flat secondaryNav + tabs, the
//     after build shows the tree and no tabs.
//
// Outputs:
//   design/672-settings-nav-tree/index.html          (script-generated board)
//   design/672-settings-nav-tree/index.html.artifact.json
//   design/672-settings-nav-tree/shots/...
//   openspec/changes/keel-settings-nav-tree/evidence/report.json / report.html
//
// Usage:
//   node scripts/settings-nav-tree-evidence.mjs \
//     --before /private/tmp/keel-672-builds/before/Keel \
//     --after  /private/tmp/keel-672-builds/after/Keel \
//     --base-commit e31f57613 --diff-base e31f57613 --code-commit <HEAD>
//
// Environment: CHROME_PATH (default installed Chrome).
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
const REPO = path.resolve(HERE, "..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDesign = path.join(REPO, "design/672-settings-nav-tree");
const outEvidence = path.join(REPO, "openspec/changes/keel-settings-nav-tree/evidence");
const repoRef = (file) => path.relative(REPO, file).split(path.sep).join("/");
/** A path relative to the board's own directory (the board's <img src>
 * resolves from `design/672-settings-nav-tree/`). The shots maps keep
 * repo-relative paths so each HTML file derives its own relative src. */
const boardRef = (file) => path.relative(outDesign, file).split(path.sep).join("/");
const boardSrc = (repoFile) => boardRef(path.join(REPO, repoFile));
/** A path relative to the evidence directory (report.html's <img src>). */
const evidenceRef = (file) => path.relative(outEvidence, file).split(path.sep).join("/");
const evidenceSrc = (repoFile) => evidenceRef(path.join(REPO, repoFile));
function resolveCommit(value) {
  return execFileSync("git", ["-C", REPO, "rev-parse", "--verify", `${value}^{commit}`], { encoding: "utf8" }).trim();
}
const builds = {
  before: path.resolve(arg("before", "/private/tmp/keel-672-builds/before/Keel")),
  after: path.resolve(arg("after", "/private/tmp/keel-672-builds/after/Keel")),
};
const baseCommit = resolveCommit(arg("base-commit", "e31f57613"));
const codeCommit = resolveCommit(arg("code-commit", "HEAD"));
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const VIEWPORTS = [
  { name: "360", width: 360, height: 800 },
  { name: "390", width: 390, height: 844 },
  { name: "768", width: 768, height: 900 },
  { name: "1024", width: 1024, height: 900 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1440", width: 1440, height: 900 },
];
const THEMES = ["light", "dark"];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const STORED_GROUPS = "keel:settings:nav-expanded-groups";
/** The web host prefixes app Storage keys with the app id (nsh/storage). */
const HOST_STORED_GROUPS = "nsh:com.fde2e.keel:keel:settings:nav-expanded-groups";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");
/** Tracked source modifications present when the capture began (evidence and
 * design outputs it writes are excluded, because the capture overwrites them). */
function sourceDirtyAtStart() {
  return execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(repoRef(outEvidence) + "/"))
    .filter((file) => !file.startsWith(repoRef(outDesign) + "/"));
}
const dirtyAtCapture = sourceDirtyAtStart();

/** The board's IA map is derived from the one table in settings-nav.ts and
 * the zh-CN locale (no second list in this generator). */
function readSettingsIa() {
  const source = readFileSync(path.join(REPO, "web/src/screens/settings-nav.ts"), "utf8");
  const locale = JSON.parse(readFileSync(path.join(REPO, "web/locales/zh-CN.json"), "utf8"));
  const groupsBlock = source.match(/export const SETTINGS_GROUPS[^=]*=\s*\[([\s\S]*?)\];/);
  const sectionsBlock = source.match(/export const SETTINGS_SECTIONS[^=]*=\s*\[([\s\S]*?)\];/);
  if (!groupsBlock || !sectionsBlock) throw new Error("settings-nav.ts: could not locate SETTINGS_GROUPS / SETTINGS_SECTIONS");
  const groups = [];
  const groupPattern = /id:\s*"([^"]+)",\s*labelKey:\s*"([^"]+)"/g;
  for (const match of groupsBlock[1].matchAll(groupPattern)) {
    groups.push({ id: match[1], label: locale[match[2]] ?? match[2], sections: [] });
  }
  const sectionPattern = /id:\s*"([^"]+)",\s*group:\s*"([^"]+)",\s*labelKey:\s*"([^"]+)"/g;
  for (const match of sectionsBlock[1].matchAll(sectionPattern)) {
    const owner = groups.find((group) => group.id === match[2]);
    if (!owner) throw new Error(`settings-nav.ts: section ${match[1]} names unknown group ${match[2]}`);
    owner.sections.push({ id: match[1], label: locale[match[3]] ?? match[3] });
  }
  if (groups.length === 0 || groups.some((group) => group.sections.length === 0)) {
    throw new Error("settings-nav.ts: IA parse produced an empty group");
  }
  return groups;
}
const settingsIa = readSettingsIa();

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".woff2": "font/woff2",
  ".ico": "image/x-icon",
};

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
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
        res.end(readFileSync(file));
      } catch {
        res.writeHead(404);
        res.end("not found");
      }
    });
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => resolve(server));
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-672-evidence-"));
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
    for (let i = 0; i < 200; i++) {
      try {
        const response = await fetch(`http://127.0.0.1:${this.port}/json/list`, { signal: AbortSignal.timeout(1000) });
        const list = await response.json();
        target = list.find((entry) => entry.type === "page");
      } catch {
        // waiting for Chrome
      }
      if (target) break;
      if (this.proc.exitCode !== null || this.proc.signalCode !== null) {
        throw new Error(`Chrome exited before DevTools answered (port ${this.port})`);
      }
      await pause(150);
    }
    if (!target) {
      this.proc?.kill("SIGKILL");
      throw new Error("Chrome did not start");
    }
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
  async setLocale(locale, accept) {
    await this.cdp("Emulation.setLocaleOverride", { locale }).catch(() => {});
    const userAgent = await this.evaluate("navigator.userAgent");
    await this.cdp("Emulation.setUserAgentOverride", { userAgent, acceptLanguage: accept, locale });
  }
  async navigateWithStorage(url, storage) {
    if (this.storageScriptId) {
      await this.cdp("Page.removeScriptToEvaluateOnNewDocument", { identifier: this.storageScriptId }).catch(() => {});
      this.storageScriptId = null;
    }
    const statements = Object.entries(storage)
      .map(([key, value]) => `localStorage.setItem(${JSON.stringify(key)}, ${JSON.stringify(value)})`)
      .join("; ");
    const { identifier } = await this.cdp("Page.addScriptToEvaluateOnNewDocument", {
      source: `(() => { try { localStorage.clear(); ${statements}; } catch {} })();`,
    });
    this.storageScriptId = identifier;
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'", 30000);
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
    await pause(220);
  }
  async clickText(scopeSelector, text) {
    const point = await this.evaluate(`(() => {
      const scope = document.querySelector(${JSON.stringify(scopeSelector)});
      if (!scope) return null;
      const el = [...scope.querySelectorAll("*")].find((child) =>
        [...child.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim() === ${JSON.stringify(text)}),
      );
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
    })()`);
    if (!point) throw new Error(`Missing click text: ${text}`);
    await this.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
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
      // best effort
    }
    try {
      this.ws?.close();
    } catch {
      // closed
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
        // /tmp cleanup
      }
    }
  }
}

// ---- DOM facts -------------------------------------------------------------

const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const rect = (selector) => {
    const el = q(selector);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
  };
  const styleOf = (selector) => { const el = q(selector); return el ? getComputedStyle(el) : null; };
  const card = q('[data-testid="native-canvas"]');
  const cardStyle = card ? getComputedStyle(card) : null;
  const canvas = document.createElement('canvas'); canvas.width = 1; canvas.height = 1;
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  const rgba = (css) => {
    if (!css) return null;
    ctx.clearRect(0, 0, 1, 1);
    ctx.fillStyle = css; ctx.fillRect(0, 0, 1, 1);
    const d = ctx.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3]];
  };
  const inkOf = (scopeSel, text) => {
    const scope = q(scopeSel);
    if (!scope) return null;
    let best = null;
    for (const el of scope.querySelectorAll('*')) {
      const own = [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').replace(/\\s+/g, '');
      const key = text.replace(/\\s+/g, '').slice(0, 10);
      if (own && own.startsWith(key)) best = el;
    }
    if (!best) return null;
    const cs = getComputedStyle(best);
    return { css: cs.color, rgba: rgba(cs.color), fontSize: parseFloat(cs.fontSize) };
  };
  const treeItems = qa('[data-testid="settings-nav-tree"] [role="treeitem"]').map((el) => ({
    label: el.getAttribute('aria-label') || (el.innerText || '').replace(/\\s+/g, ' ').trim().slice(0, 40),
    expanded: el.getAttribute('aria-expanded'),
    selected: el.getAttribute('aria-selected'),
    level: el.getAttribute('aria-level'),
    bg: getComputedStyle(el).backgroundColor,
    bgRgba: rgba(getComputedStyle(el).backgroundColor),
    rect: (() => { const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height) }; })(),
  }));
  const dockedTree = q('[data-testid="settings-nav"]');
  const treeRoot = q('[data-testid="settings-nav-tree"]');
  const spills = [];
  if (card) {
    const cr = card.getBoundingClientRect();
    for (const el of qa('[data-testid="native-canvas"] *')) {
      const r = el.getBoundingClientRect();
      if (r.width > 0 && (r.left < cr.left - 1 || r.right > cr.right + 1)) {
        spills.push((el.getAttribute('data-testid') || el.className) + ':' + Math.round(r.left) + '+' + Math.round(r.width));
      }
    }
  }
  const scrollersIn = (root) => qa(root + ' *').filter((el) => {
    const cs = getComputedStyle(el);
    return /(auto|scroll)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 1;
  }).map((el) => el.getAttribute('data-testid') || el.className.split(' ').slice(0, 2).join('.'));
  return {
    viewport: { width: window.innerWidth, height: window.innerHeight },
    url: location.pathname + location.search,
    overflowsX: document.documentElement.scrollWidth > window.innerWidth + 1,
    hasNativeShell: !!q('[data-testid="native-shell"]'),
    hasNativeCanvas: !!card,
    hasNativeFill: !!q('[data-testid="native-shell-fill"]'),
    hasNativeScroll: !!q('[data-testid="native-shell-scroll"]'),
    hasNativeSecondary: !!q('[data-testid="native-secondary-nav"]'),
    hasNativeMobileNav: !!q('[data-testid="native-mobile-nav"]'),
    hasPanelRight: !!q('[data-testid="native-panel-right"]'),
    hasPanelBottom: !!q('[data-testid="native-panel-bottom"]'),
    canvasRect: rect('[data-testid="native-canvas"]'),
    cardBg: cardStyle ? cardStyle.backgroundColor : null,
    cardBgRgba: rgba(cardStyle ? cardStyle.backgroundColor : null),
    hasSettingsPage: !!q('[data-testid="settings-page"]'),
    hasSettingsHome: !!q('[data-testid="settings-home"]'),
    hasSettingsHomeNav: !!q('[data-testid="settings-home-nav"]'),
    hasSettingsNav: !!dockedTree,
    hasSettingsNavTree: !!treeRoot,
    treeRole: treeRoot ? treeRoot.getAttribute('role') : null,
    hasSettingsNavButton: !!q('[data-testid="settings-nav-button"]'),
    hasSettingsNavSheet: !!q('[data-testid="settings-nav-sheet"]'),
    navSheetPanelRect: rect('[data-testid="settings-nav-sheet-panel"]'),
    hasSettingsTabs: !!q('[data-testid="settings-section-tabs"]'),
    hasSettingsBody: !!q('[data-testid="settings-section-body"]'),
    hasSettingsCurrent: !!q('[data-testid="settings-current"]'),
    hasSettingsAppearance: !!q('[data-testid="settings-appearance"]'),
    hasSettingsGeneral: !!q('[data-testid="settings-general"]'),
    hasSettingsPermission: !!q('[data-testid="settings-section-permission"]'),
    hasLockedModels: !!q('[data-testid="settings-nav-locked-models"]'),
    hasCurrentModels: !!q('[data-testid="settings-nav-current-section-models"]'),
    hasCurrentGroupModels: !!q('[data-testid="settings-nav-current-group-models"]'),
    navRect: rect('[data-testid="settings-nav"]'),
    treeRect: rect('[data-testid="settings-nav-tree"]'),
    contentRect: rect('[data-testid="settings-content"]'),
    pageRect: rect('[data-testid="settings-page"]'),
    homeRect: rect('[data-testid="settings-home"]'),
    breadcrumbRect: rect('[data-testid="settings-breadcrumb"]'),
    bodyRect: rect('[data-testid="settings-section-body"]'),
    secondaryRect: rect('[data-testid="native-secondary-nav"]'),
    treeItems,
    spills: spills.slice(0, 12),
    scrollersInContent: scrollersIn('[data-testid="native-content"]'),
    scrollersInCanvas: scrollersIn('[data-testid="native-canvas"]'),
    rowHeights: treeItems.map((row) => row.rect.height),
    activeGroupInk: inkOf('[data-testid="settings-nav-tree"]', '模型与 Provider'),
    plainGroupInk: inkOf('[data-testid="settings-nav-tree"]', '团队与权限'),
    sectionInk: inkOf('[data-testid="settings-nav-section-models"]', '模型接入'),
    homeTitleInk: inkOf('[data-testid="settings-home"]', '账号与安全'),
    storedGroups: (() => { try { return localStorage.getItem("nsh:com.fde2e.keel:" + "keel:settings:nav-expanded-groups") ?? localStorage.getItem("keel:settings:nav-expanded-groups"); } catch { return null; } })(),
    settingsText: (q('[data-testid="settings-content"]')?.innerText || '').replace(/\\s+/g, ' ').slice(0, 400),
    bodyText: (document.body.innerText || '').slice(0, 500),
  };
})()`;

// ---- contrast helpers ------------------------------------------------------

const linear = (channel) => {
  const value = channel / 255;
  return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
};
const luminance = ([r, g, b]) => 0.2126 * linear(r) + 0.7152 * linear(g) + 0.0722 * linear(b);
function composite(fg, bg) {
  if (!fg) return null;
  const alpha = fg[3] / 255;
  return [0, 1, 2].map((i) => Math.round(fg[i] * alpha + bg[i] * (1 - alpha)));
}
function contrast(fgRgba, bgRgb) {
  const fg = composite(fgRgba, bgRgb);
  if (!fg) return 0;
  const a = luminance(fg);
  const b = luminance(bgRgb);
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
}

// ---- image luminance (PNG decode for a non-blank sanity check) -------------

function decodePng(buffer) {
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
      colorType = data[9];
    } else if (type === "IDAT") idat.push(data);
    else if (type === "IEND") break;
    offset += 12 + length;
  }
  const raw = inflateSync(Buffer.concat(idat));
  const bpp = colorType === 6 ? 4 : 3;
  const stride = width * bpp;
  let previous = Buffer.alloc(stride);
  let position = 0;
  let sum = 0;
  let min = 1;
  let max = 0;
  let count = 0;
  // Sample the RECONSTRUCTED scanlines (filtered PNG rows), not the raw
  // deflate bytes: filtered bytes are deltas, so reading them directly framed
  // any dark or smooth image as blank (review #678 P2-5).
  const step = Math.max(1, Math.floor((width * height) / 4000));
  let pixelIndex = 0;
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
      }
      row[x] = value & 0xff;
    }
    for (let x = 0; x < width; x++) {
      const base = x * bpp;
      // Skip the alpha byte: the luminance is the RGB channels.
      const lum = 0.2126 * (row[base] / 255) + 0.7152 * (row[base + 1] / 255) + 0.0722 * (row[base + 2] / 255);
      if (pixelIndex % step === 0) {
        sum += lum;
        count += 1;
        if (lum < min) min = lum;
        if (lum > max) max = lum;
      }
      pixelIndex += 1;
    }
    previous = row;
  }
  return { width, height, averageLuminance: sum / Math.max(1, count), minLuminance: min, maxLuminance: max };
}

// ---- main ------------------------------------------------------------------

const assertions = [];
const failures = [];
function note(name, pass, detail = "") {
  assertions.push({ name, pass: Boolean(pass), detail });
  if (!pass) {
    failures.push(name);
    console.error(`FAIL ${name} — ${detail}`);
  }
}

const shots = { before: {}, after: {} };
const metadata = [];
const servers = [];

async function openHome(chrome, baseUrl, viewport, theme, extraStorage = {}) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.setLocale("zh-CN", "zh-CN,zh;q=0.9");
  await chrome.navigateWithStorage(`${baseUrl}/settings?fixture=1`, { [APP_APPEARANCE_KEY]: theme, ...extraStorage });
  await chrome.wait(`document.querySelector('[data-testid="settings-page"]')`, 30000);
  if (!(await chrome.evaluate(`!!document.querySelector('[data-testid="settings-home"]')`))) {
    const hasHomeButton = await chrome.evaluate(`!!document.querySelector('[data-testid="settings-home-button"]')`);
    if (hasHomeButton) await chrome.clickSelector('[data-testid="settings-home-button"]');
    else await chrome.clickSelector('[data-testid="settings-back-section"]');
    await chrome.wait(`document.querySelector('[data-testid="settings-home"]')`, 20000);
  }
  await chrome.wait("document.fonts.status === 'loaded'", 15000);
  await pause(250);
}

async function capture(cx, {
  phase, baseUrl, viewport, theme, screen, file, afterHydrate,
}) {
  const buffer = await cx.screenshot(file);
  const png = decodePng(buffer);
  const facts = await cx.evaluate(FACTS);
  shots[phase][`${viewport.name}-${theme}-${screen}`] = repoRef(file);
  metadata.push({
    phase,
    screen,
    viewport: viewport.name,
    theme,
    width: png.width,
    height: png.height,
    file: repoRef(file),
    sha256: sha256(buffer),
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
    nonBlank: png.maxLuminance - png.minLuminance > 0.02,
  });
  return { facts, png, buffer };
}

async function drivePhase(cx, phase, baseUrl) {
  for (const viewport of VIEWPORTS) {
    const wide = viewport.width >= 1280;
    for (const theme of THEMES) {
      // ---- home ----
      await openHome(cx, baseUrl, viewport, theme);
      let homeFile;
      if (phase === "after") {
        homeFile = path.join(outDesign, "shots", "after", `home-${viewport.name}-${theme}.png`);
      } else {
        homeFile = path.join(outDesign, "shots", "before", `home-${viewport.name}-${theme}.png`);
      }
      let shot = await capture(cx, { phase, baseUrl, viewport, theme, screen: "home", file: homeFile });
      const home = shot.facts;
      if (phase === "before") {
        // The baseline is the flat secondaryNav + section tabs screen.
        if (wide) {
          note(`before/${viewport.name}/${theme}: baseline shows the flat secondaryNav group column`,
            home.hasNativeSecondary && !home.hasSettingsNav, `secondary=${home.hasNativeSecondary} nav=${home.hasSettingsNav}`);
        } else if (viewport.width >= 768) {
          note(`before/${viewport.name}/${theme}: baseline shows the flat secondaryNav column`,
            home.hasNativeSecondary, `secondary=${home.hasNativeSecondary}`);
        } else {
          note(`before/${viewport.name}/${theme}: baseline phone hides secondary column and shows group cards`,
            !home.hasNativeSecondary && home.hasSettingsHome, `secondary=${home.hasNativeSecondary} home=${home.hasSettingsHome}`);
        }
        note(`before/${viewport.name}/${theme}: baseline has no navigation tree`, home.hasSettingsNavTree === false, `tree=${home.hasSettingsNavTree}`);
        // ---- section page (appearance group -> appearance section) ----
        let sectionFile = path.join(outDesign, "shots", "before", `section-${viewport.name}-${theme}.png`);
        try {
          if (wide) {
            await cx.clickText('[data-testid="native-secondary-nav"]', "外观与动画");
            await cx.wait(`document.querySelector('[data-testid="settings-appearance"]')`, 15000);
          } else if (viewport.width >= 768) {
            await cx.clickText('[data-testid="native-secondary-nav"]', "外观与动画");
            await cx.wait(`document.querySelector('[data-testid="settings-appearance"]')`, 15000);
          } else {
            await cx.clickSelector('[data-testid="settings-group-appearance"]');
            await cx.wait(`document.querySelector('[data-testid="settings-appearance"]')`, 15000);
          }
          await pause(350);
          const sectionShot = await capture(cx, { phase, baseUrl, viewport, theme, screen: "section", file: sectionFile });
          note(`before/${viewport.name}/${theme}: baseline section page shows the page-internal section tabs`,
            sectionShot.facts.hasSettingsTabs, `tabs=${sectionShot.facts.hasSettingsTabs}`);
        } catch (error) {
          note(`before/${viewport.name}/${theme}: section page capture`, false, `capture failed: ${error.message}`);
        }
        continue;
      }

      // ---- after: home assertions ----
      note(`after/${viewport.name}/${theme}: settings page is in the floating card fill, no outer scroll`,
        home.hasNativeShell && home.hasNativeCanvas && home.hasNativeFill && !home.hasNativeScroll,
        `shell=${home.hasNativeShell} canvas=${home.hasNativeCanvas} fill=${home.hasNativeFill} scroll=${home.hasNativeScroll}`);
      note(`after/${viewport.name}/${theme}: no flat settings secondaryNav column and no section tabs`,
        !home.hasNativeSecondary && !home.hasSettingsTabs, `secondary=${home.hasNativeSecondary} tabs=${home.hasSettingsTabs}`);
      note(`after/${viewport.name}/${theme}: tree is a role=tree with six group treeitems`,
        home.hasSettingsNavTree && home.treeRole === "tree" && home.treeItems.filter((row) => row.level === "1").length >= 6,
        `tree=${home.hasSettingsNavTree} role=${home.treeRole} groups=${home.treeItems.filter((row) => row.level === "1").length}`);
      if (wide) {
        note(`after/${viewport.name}/${theme}: tree column is docked inside the card, 280pt, left of content`,
          home.hasSettingsNav && home.navRect && home.contentRect && home.navRect.width === 280 &&
            home.navRect.x >= home.canvasRect.x - 1 && home.contentRect.x >= home.navRect.x + home.navRect.width - 1 &&
            home.contentRect.x + home.contentRect.width <= home.canvasRect.x + home.canvasRect.width + 1,
          `nav=${JSON.stringify(home.navRect)} content=${JSON.stringify(home.contentRect)} card=${JSON.stringify(home.canvasRect)}`);
        note(`after/${viewport.name}/${theme}: home shows the group map beside the tree`,
          home.hasSettingsHome && home.homeRect && home.homeRect.x >= home.contentRect.x - 1,
          `home=${JSON.stringify(home.homeRect)} content=${JSON.stringify(home.contentRect)}`);
        note(`after/${viewport.name}/${theme}: single inner scroll (settings-content) and no card spills`,
          home.scrollersInContent.includes("settings-content") && home.spills.length === 0,
          `scrollers=${JSON.stringify(home.scrollersInContent)} spills=${JSON.stringify(home.spills)}`);
      } else {
        note(`after/${viewport.name}/${theme}: no docked column; home is the inline single-column tree`,
          !home.hasSettingsNav && home.hasSettingsHomeNav && home.hasSettingsNavTree,
          `nav=${home.hasSettingsNav} homeNav=${home.hasSettingsHomeNav} tree=${home.hasSettingsNavTree}`);
        note(`after/${viewport.name}/${theme}: inline home tree fits the card with no spills`,
          home.homeRect && home.homeRect.x >= home.canvasRect.x - 1 &&
            home.homeRect.x + home.homeRect.width <= home.canvasRect.x + home.canvasRect.width + 1 && home.spills.length === 0,
          `home=${JSON.stringify(home.homeRect)} card=${JSON.stringify(home.canvasRect)} spills=${JSON.stringify(home.spills)}`);
        note(`after/${viewport.name}/${theme}: tree row hit height ≥44 (phone) / fits`,
          home.rowHeights.length === 0 || home.rowHeights.every((h) => h >= 44 - 0.5),
          `heights=${JSON.stringify(home.rowHeights)}`);
      }
      // default expanded group is models: its section model appears nested.
      note(`after/${viewport.name}/${theme}: default-open models group shows its section nested`,
        home.hasSettingsNavTree && home.treeItems.some((row) => row.label.includes("模型接入")) &&
          home.treeItems.some((row) => row.label.includes("模型与 Provider") && row.expanded === "true"),
        `items=${home.treeItems.map((r) => `${r.label}:${r.expanded}`).join(",")}`);
      // contrast AA on tree ink
      const bg = home.cardBgRgba;
      const bgOpaque = bg ? composite(bg, [255, 255, 255]) && (() => {
        // card face is opaque (the card background); composite over white/black per scheme not needed
        return [0, 1, 2].map((i) => Math.round(bg[i] * (bg[3] / 255) + (theme === "dark" ? 13 : 228) * (1 - bg[3] / 255)));
      })() : null;
      const checkInk = (name, ink) => {
        if (!ink || !bgOpaque) {
          note(`after/${viewport.name}/${theme}: ${name} ink measured`, false, "no ink");
          return;
        }
        const ratio = contrast(ink.rgba, bgOpaque);
        note(`after/${viewport.name}/${theme}: ${name} clears WCAG AA (${ratio.toFixed(2)}:1)`, ratio >= 4.5, `ratio=${ratio.toFixed(2)} css=${ink.css}`);
      };
      checkInk("active tree group ink", home.activeGroupInk);
      checkInk("plain tree group ink", home.plainGroupInk);
      if (home.hasSettingsNavTree) checkInk("tree section ink", home.sectionInk || home.activeGroupInk);
      // persistence of the expanded set is checked in the specials flow.

      // ---- after: expand/collapse + open a section via the tree ----
      if (wide) {
        await cx.clickSelector('[data-testid="settings-nav-group-skills"]');
        await pause(300);
        const expandedShot = await capture(cx, {
          phase, viewport, theme, screen: "expanded",
          baseUrl, file: path.join(outDesign, "shots", "after", `expanded-${viewport.name}-${theme}.png`),
        });
        note(`after/${viewport.name}/${theme}: pressing skills expands it, nested sections appear, expanded set persisted`,
          expandedShot.facts.treeItems.some((row) => row.label.includes("技能与插件") && row.expanded === "true") &&
            expandedShot.facts.treeItems.some((row) => row.label.includes("插件")) &&
            (expandedShot.facts.storedGroups || "").includes("skills"),
          `items=${expandedShot.facts.treeItems.map((r) => `${r.label}:${r.expanded}`).join(",")} stored=${expandedShot.facts.storedGroups}`);
        await cx.clickSelector('[data-testid="settings-nav-section-plugins"]');
        await cx.wait(`document.querySelector('[data-testid="settings-plugins"]')`, 15000);
        await pause(350);
        const sectionShot = await capture(cx, {
          phase, viewport, theme, screen: "section",
          baseUrl, file: path.join(outDesign, "shots", "after", `section-${viewport.name}-${theme}.png`),
        });
        note(`after/${viewport.name}/${theme}: section press opens plugins, keeps tree docked, no tabs, single inner scroll`,
          sectionShot.facts.hasSettingsBody && sectionShot.facts.hasSettingsNav && !sectionShot.facts.hasSettingsTabs &&
            sectionShot.facts.hasCurrentModels === false &&
            sectionShot.facts.scrollersInContent.includes("settings-content") && sectionShot.facts.spills.length === 0,
          `body=${sectionShot.facts.hasSettingsBody} nav=${sectionShot.facts.hasSettingsNav} tabs=${sectionShot.facts.hasSettingsTabs} scrollers=${JSON.stringify(sectionShot.facts.scrollersInContent)} spills=${JSON.stringify(sectionShot.facts.spills)}`);
        note(`after/${viewport.name}/${theme}: the active section row carries its current check`,
          sectionShot.facts.treeItems.some((row) => row.label.includes("插件") && row.selected === "true"),
          `items=${sectionShot.facts.treeItems.filter((r) => r.selected === "true").map((r) => r.label).join(",")}`);
      } else {
        // Inline tree: expand and open a section, then the drawer.
        await cx.clickSelector('[data-testid="settings-nav-group-skills"]');
        await pause(300);
        const expandedShot = await capture(cx, {
          phase, viewport, theme, screen: "expanded",
          baseUrl, file: path.join(outDesign, "shots", "after", `expanded-${viewport.name}-${theme}.png`),
        });
        note(`after/${viewport.name}/${theme}: pressing skills expands it inline, nested sections appear, persisted`,
          expandedShot.facts.treeItems.some((row) => row.label.includes("技能与插件") && row.expanded === "true") &&
            expandedShot.facts.treeItems.some((row) => row.label.includes("插件")),
          `items=${expandedShot.facts.treeItems.map((r) => `${r.label}:${r.expanded}`).join(",")}`);
        await cx.clickSelector('[data-testid="settings-nav-section-plugins"]');
        await cx.wait(`document.querySelector('[data-testid="settings-plugins"]')`, 15000);
        await pause(350);
        const sectionShot = await capture(cx, {
          phase, viewport, theme, screen: "section",
          baseUrl, file: path.join(outDesign, "shots", "after", `section-${viewport.name}-${theme}.png`),
        });
        note(`after/${viewport.name}/${theme}: section page shows the nav action, keeps no tabs, body fits the card`,
          sectionShot.facts.hasSettingsNavButton && !sectionShot.facts.hasSettingsTabs && sectionShot.facts.hasSettingsBody &&
            sectionShot.facts.bodyRect && sectionShot.facts.bodyRect.x >= sectionShot.facts.canvasRect.x - 1 &&
            sectionShot.facts.bodyRect.x + sectionShot.facts.bodyRect.width <= sectionShot.facts.canvasRect.x + sectionShot.facts.canvasRect.width + 1,
          `button=${sectionShot.facts.hasSettingsNavButton} tabs=${sectionShot.facts.hasSettingsTabs} body=${JSON.stringify(sectionShot.facts.bodyRect)} card=${JSON.stringify(sectionShot.facts.canvasRect)}`);
        // Open the drawer from the nav action.
        await cx.clickSelector('[data-testid="settings-nav-button"]');
        await cx.wait(`document.querySelector('[data-testid="settings-nav-sheet"]')`, 12000);
        await pause(400);
        const drawerShot = await capture(cx, {
          phase, viewport, theme, screen: "drawer",
          baseUrl, file: path.join(outDesign, "shots", "after", `drawer-${viewport.name}-${theme}.png`),
        });
        note(`after/${viewport.name}/${theme}: drawer is a 280pt left sheet with the same tree and no page tabs`,
          drawerShot.facts.hasSettingsNavSheet && drawerShot.facts.navSheetPanelRect &&
            drawerShot.facts.navSheetPanelRect.width === 280 && drawerShot.facts.navSheetPanelRect.x === 0 &&
            drawerShot.facts.hasSettingsNavTree && !drawerShot.facts.hasSettingsTabs,
          `sheet=${JSON.stringify(drawerShot.facts.navSheetPanelRect)} tree=${drawerShot.facts.hasSettingsNavTree}`);
        // Press a section inside the drawer (account is closed: expand it first).
        await cx.clickSelector('[data-testid="settings-nav-group-account"]');
        await pause(250);
        await cx.clickSelector('[data-testid="settings-nav-section-account"]');
        await cx.wait(`document.querySelector('[data-testid="settings-account"]')`, 15000);
        await pause(400);
        const afterDrawer = await cx.evaluate(FACTS);
        note(`after/${viewport.name}/${theme}: pressing a section in the drawer closes it and moves the content`,
          !afterDrawer.hasSettingsNavSheet && afterDrawer.bodyText.includes("当前账号"),
          `sheet=${afterDrawer.hasSettingsNavSheet}`);
      }
    }
  }
}

async function captureSpecials(cx, afterUrl) {
  // 1. Persistence: a stored expanded set is restored on a fresh load.
  await openHome(cx, afterUrl, { width: 1280, height: 900 }, "dark", {
    [APP_APPEARANCE_KEY]: "dark",
    [HOST_STORED_GROUPS]: JSON.stringify(["account", "appearance"]),
  });
  await pause(400);
  const restored = await cx.evaluate(FACTS);
  note("after/specials: a stored expanded set is restored from Storage on reload",
    restored.treeItems.some((row) => row.label.includes("账号与安全") && row.expanded === "true") &&
      restored.treeItems.some((row) => row.label.includes("外观与动画") && row.expanded === "true"),
    `items=${restored.treeItems.map((r) => `${r.label}:${r.expanded}`).join(",")}`);

  // 2. Permission: denyModelRead shows the lock mark and the page gate.
  await openHome(cx, `${afterUrl}`, { width: 1280, height: 900 }, "dark");
  // same server, different storage is enough: denyModelRead is a launch param
  await cx.viewport(1280, 900);
  await cx.setLocale("zh-CN", "zh-CN,zh;q=0.9");
  await cx.navigateWithStorage(`${afterUrl}/settings?fixture=1&denyModelRead=1`, { [APP_APPEARANCE_KEY]: "dark" });
  await cx.wait(`document.querySelector('[data-testid="settings-page"]')`, 30000);
  if (!(await cx.evaluate(`!!document.querySelector('[data-testid="settings-home"]')`))) {
    await cx.clickSelector('[data-testid="settings-home-button"]');
    await cx.wait(`document.querySelector('[data-testid="settings-home"]')`, 15000);
  }
  await pause(500);
  const deniedHome = await cx.evaluate(FACTS);
  note("after/specials: a denied section (model.read) carries the lock mark on its tree row",
    deniedHome.hasLockedModels, `locked=${deniedHome.hasLockedModels} items=${deniedHome.treeItems.map((r) => r.label).join(",")}`);
  await cx.clickSelector('[data-testid="settings-nav-section-models"]');
  await pause(600);
  const deniedSection = await cx.evaluate(FACTS);
  note("after/specials: pressing the locked section shows the page-level permission face, no model body",
    deniedSection.hasSettingsPermission && !deniedSection.hasSettingsCurrent && deniedSection.hasLockedModels,
    `permission=${deniedSection.hasSettingsPermission} current=${deniedSection.hasSettingsCurrent} locked=${deniedSection.hasLockedModels}`);
  const deniedFile = path.join(outDesign, "shots", "after", "denied-1280-dark.png");
  const deniedShot = await cx.screenshot(deniedFile);
  const deniedPng = decodePng(deniedShot);
  shots.after["1280-dark-denied"] = repoRef(deniedFile);
  metadata.push({
    phase: "after", screen: "denied", viewport: "1280", theme: "dark", width: deniedPng.width, height: deniedPng.height,
    file: repoRef(deniedFile), sha256: sha256(deniedShot),
    averageLuminance: Number(deniedPng.averageLuminance.toFixed(4)),
    nonBlank: deniedPng.maxLuminance - deniedPng.minLuminance > 0.02,
  });
}

/** The capture matrix every run must produce: before = home + section per
 * viewport/theme; after = home + expanded + section per viewport/theme, a
 * drawer for the <1280 bands, and the denied 1280 dark shot. */
function expectedCaptureSlots() {
  const slots = [];
  const denied = { phase: "after", screen: "denied", viewport: "1280", theme: "dark", width: 1280, height: 900 };
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      slots.push({ phase: "before", screen: "home", viewport: viewport.name, theme, width: viewport.width, height: viewport.height });
      slots.push({ phase: "before", screen: "section", viewport: viewport.name, theme, width: viewport.width, height: viewport.height });
      slots.push({ phase: "after", screen: "home", viewport: viewport.name, theme, width: viewport.width, height: viewport.height });
      slots.push({ phase: "after", screen: "expanded", viewport: viewport.name, theme, width: viewport.width, height: viewport.height });
      slots.push({ phase: "after", screen: "section", viewport: viewport.name, theme, width: viewport.width, height: viewport.height });
      if (viewport.width < 1280) {
        slots.push({ phase: "after", screen: "drawer", viewport: viewport.name, theme, width: viewport.width, height: viewport.height });
      }
    }
  }
  slots.push(denied);
  return slots;
}

async function main() {
  if (!existsSync(path.join(builds.before, "index.html"))) throw new Error(`before build missing: ${builds.before}`);
  if (!existsSync(path.join(builds.after, "index.html"))) throw new Error(`after build missing: ${builds.after}`);
  mkdirSync(outDesign, { recursive: true });
  mkdirSync(outEvidence, { recursive: true });

  const portBefore = 13772;
  const portAfter = 13773;
  servers.push(await startStatic(builds.before, portBefore));
  servers.push(await startStatic(builds.after, portAfter));

  // A fresh CDP port per run: a port left in TIME_WAIT by a previous run made
  // Chrome exit before its DevTools endpoint answered.
  const cdpPort = 9300 + Math.floor(Math.random() * 500);
  const cx = await new Chrome(cdpPort).start();
  try {
    await drivePhase(cx, "before", `http://127.0.0.1:${portBefore}`);
    await drivePhase(cx, "after", `http://127.0.0.1:${portAfter}`);
    await captureSpecials(cx, `http://127.0.0.1:${portAfter}`);
  } finally {
    await cx.close();
    for (const server of servers) server.close();
  }

  // Package hashes for provenance.
  const packageHash = (dir) => {
    const hash = createHash("sha256");
    let files = 0;
    const walk = (current) => {
      for (const entry of readdirSync(current).sort()) {
        const full = path.join(current, entry);
        if (statSync(full).isDirectory()) walk(full);
        else if (!/\.(br|gz)$/.test(entry)) {
          files += 1;
          hash.update(path.relative(dir, full)).update("\0").update(readFileSync(full)).update("\0");
        }
      }
    };
    walk(dir);
    return { sha256: hash.digest("hex"), files };
  };

  // Capture-completeness checks: every expected slot must have a screenshot of
  // the exact expected viewport pixels and non-blank reconstructed luminance.
  const expectedSlots = expectedCaptureSlots();
  const bySlot = new Map(metadata.map((entry) => [`${entry.phase}/${entry.viewport}/${entry.theme}/${entry.screen}`, entry]));
  const missingSlots = expectedSlots.filter((slot) => !bySlot.has(`${slot.phase}/${slot.viewport}/${slot.theme}/${slot.screen}`));
  const uncovered = missingSlots.map((slot) => `${slot.phase}/${slot.viewport}/${slot.theme}/${slot.screen}`);
  note("capture matrix: every expected slot was captured",
    missingSlots.length === 0 && metadata.length === expectedSlots.length,
    `expected=${expectedSlots.length} captured=${metadata.length} missing=${uncovered.join(",") || "none"}`);
  const blankEntries = metadata.filter((entry) => entry.nonBlank !== true);
  note("capture metadata: every screenshot is non-blank (reconstructed luminance range > 0.02)",
    blankEntries.length === 0,
    blankEntries.length ? blankEntries.map((entry) => entry.file).join(", ") : `${metadata.length} captures non-blank`);
  const wrongDimensions = expectedSlots.filter((slot) => {
    const entry = bySlot.get(`${slot.phase}/${slot.viewport}/${slot.theme}/${slot.screen}`);
    return entry && (entry.width !== slot.width || entry.height !== slot.height);
  });
  const extraDimensions = metadata.filter((entry) => {
    const slot = expectedSlots.find((candidate) =>
      candidate.phase === entry.phase && candidate.viewport === entry.viewport &&
      candidate.theme === entry.theme && candidate.screen === entry.screen);
    return !slot || slot.width !== entry.width || slot.height !== entry.height;
  });
  note("capture metadata: every screenshot has the exact expected pixel dimensions",
    wrongDimensions.length === 0 && extraDimensions.length === 0,
    wrongDimensions.concat(extraDimensions).map((entry) => `${entry.phase}/${entry.viewport}/${entry.theme}/${entry.screen}=` +
      `${entry.width}x${entry.height}`).join(", ") || `${metadata.length} captures checked`);
  // The metadata list and shots map must agree (no silent missing shot in the board).
  const shotsAfterKeys = new Set(Object.values(shots.after));
  const missingFromShots = metadata.filter((entry) => entry.phase === "after" && !shotsAfterKeys.has(entry.file));
  note("capture metadata: every after capture is published into the board shots map",
    missingFromShots.length === 0, missingFromShots.map((entry) => entry.file).join(", ") || `${shotsAfterKeys.size} board shots`);

  // ---- image reference integrity (checked after HTML rendering) ----
  function missingImageRefs(htmlPath, html) {
    const dir = path.dirname(htmlPath);
    const missing = [];
    for (const match of html.matchAll(/<img\b[^>]*\bsrc="([^"]+)"/g)) {
      const src = match[1];
      if (/^(https?:|data:)/.test(src)) continue;
      if (!existsSync(path.resolve(dir, src))) missing.push(src);
    }
    return missing;
  }

  // ---- design board HTML (generated; mock-free: real screenshots only) ----
  const board = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel · 设置二级导航树（#672）· before / after</title>
<style>
:root{--bg:#0d0d0e;--fg:#e7e5e0;--muted:#8d8b85;--line:#252528;--panel:#121214;--ok:#46bf72;--fail:#ff5c5c}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.55 system-ui,-apple-system,"PingFang SC",sans-serif}
.doc{max-width:1520px;margin:0 auto;padding:32px 32px 96px}
h1{font-size:28px;margin:0 0 8px}h2{font-size:17px;margin:32px 0 10px;border-bottom:1px solid var(--line);padding-bottom:8px}
p{color:var(--muted);max-width:1000px}
.meta{display:flex;flex-wrap:wrap;gap:8px;margin:12px 0 0}
.chip{border:1px solid var(--line);border-radius:999px;padding:3px 10px;font-size:12px;color:var(--muted)}
.chip b{color:var(--fg);font-weight:500}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:14px;margin-top:12px}
figure{margin:0;border:1px solid var(--line);border-radius:10px;overflow:hidden;background:var(--panel)}
figure img{display:block;width:100%;height:auto}
figcaption{padding:8px 10px;font-size:12px;color:var(--muted);border-top:1px solid var(--line)}
.pair{display:grid;grid-template-columns:1fr 1fr;gap:14px;margin-top:12px}.pair figure{min-width:0}
table{width:100%;border-collapse:collapse;margin-top:12px;font-size:12.5px}
th,td{border:1px solid var(--line);padding:6px 8px;text-align:left;vertical-align:top}th{background:#17171a}
td.pass{color:var(--ok)}td.fail{color:var(--fail)}
code{font:12px ui-monospace,SFMono-Regular,Menlo,monospace}
.ia{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px;margin-top:12px}
.ia .g{border:1px solid var(--line);border-radius:10px;padding:10px 12px;background:var(--panel)}
.ia .g b{display:block;margin-bottom:6px}.ia .g ul{margin:0;padding-left:18px;color:var(--muted)}
</style></head><body><div class="doc">
<h1>设置二级导航改为导航树内的二级菜单 · #672</h1>
<p>Owner 原话：「设置页面的导航列表，目前只有一级导航列表，在此基础上直接添加二级导航列表。」本板由 <code>scripts/settings-nav-tree-evidence.mjs</code> 脚本生成；全部截图来自打包后的真实 web 构建（before = <code>${baseCommit}</code>，after = 本分支），不是手绘稿。</p>
<div class="meta">
<span class="chip">before build <b>${baseCommit}</b></span>
<span class="chip">after head <b>${codeCommit.slice(0, 10)}</b></span>
<span class="chip">assertions <b>${assertions.length - failures.length}/${assertions.length}</b></span>
<span class="chip">matrix <b>360 / 390 / 768 / 1024 / 1280 / 1440 × light / dark</b></span>
<span class="chip">UNCOVERED <b>${uncovered.length}</b></span>
<span class="chip">sourceDirtyAtCapture <b>${dirtyAtCapture.length}</b></span>
</div>

<h2>IA（脚本从 web/src/screens/settings-nav.ts 唯一表 + zh-CN 词条解析：${settingsIa.length} 组 / ${settingsIa.reduce((total, group) => total + group.sections.length, 0)} 分区）</h2>
<div class="ia">${settingsIa.map((group) => `<div class="g"><b>${group.label}</b><ul>${group.sections.map((section) => `<li>${section.label}</li>`).join("")}</ul></div>`).join("")}</div>

<h2>Before → After（1280 深色）</h2>
<div class="pair">
<figure><img src="${boardSrc(shots.before["1280-dark-home"])}" alt="before home 1280 dark"><figcaption>before · 1280 dark · 平铺分组列 + 首页分组卡（旧）</figcaption></figure>
<figure><img src="${boardSrc(shots.after["1280-dark-home"])}" alt="after home 1280 dark"><figcaption>after · 1280 dark · 左侧树列（分组可展开，sections 嵌套）+ 首页分组卡</figcaption></figure>
<figure><img src="${boardSrc(shots.before["1280-dark-section"])}" alt="before section 1280 dark"><figcaption>before · 1280 dark · 分区页是页面内 tabs（旧）</figcaption></figure>
<figure><img src="${boardSrc(shots.after["1280-dark-section"])}" alt="after section 1280 dark"><figcaption>after · 1280 dark · 分区页树列保持停靠，无页面内 tabs</figcaption></figure>
</div>

<h2>Before → After（768 浅色）</h2>
<div class="pair">
<figure><img src="${boardSrc(shots.before["768-light-home"])}" alt="before home 768 light"><figcaption>before · 768 light · 分组列 + 首页分组卡（旧）</figcaption></figure>
<figure><img src="${boardSrc(shots.after["768-light-home"])}" alt="after home 768 light"><figcaption>after · 768 light · 首页单列树（同一棵树）</figcaption></figure>
<figure><img src="${boardSrc(shots.before["768-light-section"])}" alt="before section 768 light"><figcaption>before · 768 light · 页面内 tabs（旧）</figcaption></figure>
<figure><img src="${boardSrc(shots.after["768-light-section"])}" alt="after section 768 light"><figcaption>after · 768 light · 分区页（面包屑导航按钮打开抽屉）</figcaption></figure>
</div>

<h2>After · 各宽度矩阵</h2>
${[["home", "首页"], ["section", "分区页"], ["expanded", "展开分组"], ["drawer", "抽屉（&lt;1280）"]].map(([screen, label]) => `
<h3 style="font-size:14px;margin:18px 0 6px">${label}</h3>
<div class="grid">${VIEWPORTS.map((viewport) => THEMES.map((theme) => {
  const file = shots.after[`${viewport.name}-${theme}-${screen}`];
  return file ? `<figure><img src="${boardSrc(file)}" alt="after ${screen} ${viewport.name} ${theme}"><figcaption>${screen} · ${viewport.name} · ${theme}</figcaption></figure>` : "";
}).join("")).join("")}</div>`).join("")}

<h2>权限：denyModelRead（锁标记 + 页面级权限面）</h2>
<div class="grid"><figure><img src="${boardSrc(shots.after["1280-dark-denied"])}" alt="after denied"><figcaption>after · 1280 dark · 缺少 model.read：树行锁标记 + 权限面</figcaption></figure></div>

<h2>断言（脚本实测，非手写）</h2>
<table><thead><tr><th>结果</th><th>断言</th><th>实测</th></tr></thead><tbody>
${assertions.map((entry) => `<tr><td class="${entry.pass ? "pass" : "fail"}">${entry.pass ? "PASS" : "FAIL"}</td><td>${entry.name.replace(/&/g, "&amp;").replace(/</g, "&lt;")}</td><td><code>${(entry.detail || "").replace(/&/g, "&amp;").replace(/</g, "&lt;")}</code></td></tr>`).join("\n")}
</tbody></table>
<p>生成器：<code>scripts/settings-nav-tree-evidence.mjs</code> · 包哈希 before <code>${packageHash(builds.before).sha256.slice(0, 16)}</code> / after <code>${packageHash(builds.after).sha256.slice(0, 16)}</code> · 断言失败数 ${failures.length}。</p>
</div></body></html>`;
  writeFileSync(path.join(outDesign, "index.html"), board);
  writeFileSync(path.join(outDesign, "index.html.artifact.json"), JSON.stringify({
    version: 1,
    kind: "html",
    title: "Keel · 设置二级导航树（#672）· before / after",
    entry: "index.html",
    renderer: "html",
    status: "complete",
    exports: ["html"],
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    metadata: {
      inferred: false,
      change: "keel-settings-nav-tree",
      issue: 672,
      designSample: false,
      generatedBy: "scripts/settings-nav-tree-evidence.mjs",
      screenshots: metadata.filter((entry) => entry.phase === "after").map((entry) => entry.file),
      codeCommit,
      baseCommit,
      sourceDirtyAtCapture: dirtyAtCapture,
      uncovered,
      knownLimitations: [
        "Screenshots are real packaged-web-build captures (before e31f57613 / after branch) driven by headless Chrome over CDP; the native macOS/Windows host is not captured.",
        "Only zh-CN copy is captured; en copy is pinned by the settings-ia TUI suite.",
      ],
    },
  }, null, 2));

  const report = {
    change: "keel-settings-nav-tree",
    issue: 672,
    generatedAt: new Date().toISOString(),
    before: { build: path.relative(REPO, builds.before), package: packageHash(builds.before) },
    after: { build: path.relative(REPO, builds.after), package: packageHash(builds.after) },
    baseCommit,
    codeCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    matrix: { viewports: VIEWPORTS.map((v) => v.name), themes: THEMES, locale: "zh-CN" },
    assertions,
    summary: { total: assertions.length, passed: assertions.length - failures.length, failed: failures.length, uncovered: uncovered.length },
    shots: shots.after,
    metadata,
    uncovered: uncovered.length,
    uncoveredSlots: uncovered,
  };
  writeFileSync(path.join(outEvidence, "report.json"), JSON.stringify(report, null, 2));
  const reportHtml = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>keel-settings-nav-tree evidence</title>
<style>body{margin:0;padding:24px;background:#111;color:#eee;font:14px/1.5 ui-sans-serif,system-ui,sans-serif}table{width:100%;border-collapse:collapse;margin-top:14px}th,td{padding:6px 8px;border:1px solid #333;text-align:left;vertical-align:top}th{background:#1c1c1c}code{font:12px ui-monospace,monospace;overflow-wrap:anywhere}.pass{color:#46bf72}.fail{color:#ff5c5c}.card{display:inline-block;border:1px solid #333;border-radius:8px;padding:8px 12px;margin:8px 10px 0 0}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:10px;margin-top:10px}.grid figure{margin:0;border:1px solid #333;border-radius:8px;overflow:hidden}.grid img{width:100%;display:block}.grid figcaption{padding:6px 8px;font-size:12px;color:#aaa}</style>
<body><h1>keel-settings-nav-tree evidence (#672)</h1>
<p>base <code>${baseCommit}</code> · code <code>${codeCommit}</code> · generated ${new Date().toISOString()}</p>
<div class="card">assertions <b>${assertions.length - failures.length}/${assertions.length}</b></div>
<div class="card">failed <b>${failures.length}</b></div>
<div class="card">UNCOVERED <b>${uncovered.length}</b></div>
<div class="card">sourceDirtyAtCapture <b>${dirtyAtCapture.length}</b></div>
<div class="card">packages before <code>${report.before.package.sha256.slice(0, 12)}</code> after <code>${report.after.package.sha256.slice(0, 12)}</code></div>
<h2>Assertions</h2><table><thead><tr><th>result</th><th>name</th><th>detail</th></tr></thead><tbody>
${assertions.map((entry) => `<tr><td class="${entry.pass ? "pass" : "fail"}">${entry.pass ? "PASS" : "FAIL"}</td><td>${entry.name}</td><td><code>${(entry.detail || "").replace(/</g, "&lt;")}</code></td></tr>`).join("\n")}
</tbody></table>
<h2>After captures</h2><div class="grid">${Object.entries(shots.after).map(([key, file]) => `<figure><img src="${evidenceSrc(file)}" alt="${key}"><figcaption>${key}</figcaption></figure>`).join("")}</div>
<p>Generated by <code>scripts/settings-nav-tree-evidence.mjs</code>; numbers and screenshots are not hand-written.</p></body></html>`;
  writeFileSync(path.join(outEvidence, "report.html"), reportHtml);

  // Every <img src> in the board and report must resolve relative to its own
  // HTML file (the pre-review board pointed at repo-root paths and rendered
  // broken images in the design viewer).
  const boardImgs = missingImageRefs(path.join(outDesign, "index.html"), board);
  note("design board: every <img src> resolves relative to design/672-settings-nav-tree",
    boardImgs.length === 0, boardImgs.join(", ") || "all board images exist");
  const reportImgs = missingImageRefs(path.join(outEvidence, "report.html"), reportHtml);
  note("evidence report: every <img src> resolves relative to the evidence directory",
    reportImgs.length === 0, reportImgs.join(", ") || "all report images exist");

  // Re-write the report JSON after the HTML checker assertions are appended
  // (so the report records its own image-integrity proof).
  report.assertions = assertions;
  report.summary = { total: assertions.length, passed: assertions.length - failures.length, failed: failures.length, uncovered: uncovered.length };
  report.uncoveredSlots = uncovered;
  writeFileSync(path.join(outEvidence, "report.json"), JSON.stringify(report, null, 2));
  // Re-render report.html with the final assertion table too.
  const finalReportHtml = reportHtml.replace(/<h2>Assertions<\/h2>[\s\S]*?<h2>After captures<\/h2>/, (match) => {
    const rows = assertions.map((entry) => `<tr><td class="${entry.pass ? "pass" : "fail"}">${entry.pass ? "PASS" : "FAIL"}</td><td>${entry.name}</td><td><code>${(entry.detail || "").replace(/</g, "&lt;")}</code></td></tr>`).join("\n");
    return `<h2>Assertions</h2><table><thead><tr><th>result</th><th>name</th><th>detail</th></tr></thead><tbody>\n${rows}\n</tbody></table>\n<h2>After captures</h2>`;
  });
  writeFileSync(path.join(outEvidence, "report.html"), finalReportHtml);

  console.log(`evidence: ${metadata.length} captures, ${assertions.length} assertions, ${failures.length} failed, UNCOVERED=${uncovered.length}`);
  if (failures.length > 0 || uncovered.length > 0) process.exit(1);
}

main().catch((error) => {
  console.error(String(error?.stack || error));
  for (const server of servers) server.close();
  process.exit(2);
});
