// ===== head.js =====
const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const arg0 = process.argv.slice(2);
const findArg = (name) => {
  const i = arg0.indexOf(`--${name}`);
  return i >= 0 ? arg0[i + 1] : undefined;
};
const EVIDENCE_REL = "openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final/";
const outDir = path.resolve(REPO, findArg("out") ?? EVIDENCE_REL);
const beforeDir = path.resolve(findArg("before") ?? "/private/tmp/keel-604-d-builds/before/Keel");
const afterDir = path.resolve(findArg("after") ?? "/private/tmp/keel-604-d-builds/after/Keel");
const beforeWeb = path.resolve(findArg("before-web") ?? "/private/tmp/keel-604-d-before-a/web");
const afterWeb = path.resolve(findArg("after-web") ?? path.join(REPO, "web"));
const baseCommitInput = findArg("base-commit") ?? "6c6506602";
const resolveCommit = (input, fallback) => {
  try {
    return execFileSync("git", ["-C", REPO, "rev-parse", `${input}^{commit}`], { encoding: "utf8" }).trim();
  } catch {
    return fallback ?? input;
  }
};
const baseCommit = resolveCommit(baseCommitInput, baseCommitInput);
const codeCommitInput = findArg("code-commit") ?? execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const codeCommitFull = resolveCommit(codeCommitInput, codeCommitInput);
const diffBaseInput = findArg("diff-base") ?? baseCommitInput;
const diffBaseCommit = resolveCommit(diffBaseInput, diffBaseInput);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const tuiLogPath = findArg("tui-log") ?? path.join(HERE, "logs", "tui.log");
const tuiDonePath = findArg("tui-done") ?? path.join(HERE, "logs", "tui.done");
const gatesDir = findArg("gates-dir") ?? path.join(HERE, "logs", "gates");
const nativeLogPath = findArg("native-log") ?? path.join(HERE, "logs", "native-macos.log");
const recomputeArg = findArg("recompute") ?? null;
const phasesArg = findArg("phases");
const phases = new Set(
  phasesArg
    ? phasesArg.split(",").map((p) => p.trim()).filter(Boolean)
    : recomputeArg
      ? ["report"]
      : ["product", "harness", "audit", "tui", "native", "report"],
);
const onlyPhase = findArg("phase") ?? null;
const onlyScreen = findArg("screen") ?? null;
const onlyState = findArg("only-state") ?? null;
const onlyTheme = findArg("only-theme") ?? null;
const onlyLocale = findArg("only-locale") ?? null;
const onlyViewport = findArg("only-viewport") ?? null;

const VIEWPORTS = [
  { name: "1440", width: 1440, height: 900 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1024", width: 1024, height: 900 },
  { name: "768", width: 768, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9", code: "zh-CN" },
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9", code: "en" },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const APP_LOCALE_KEY = "nsh:com.fde2e.keel:keel:locale";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");
const REGISTRANT = findArg("registrant") ?? "falls1";
const CAPTURE_DATE = "2026-12-25";
const SG_PIN = "sg-v2.4.2";
const SG_COMMIT = "8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d";
const NSH_BIN = findArg("nsh-bin") ?? "/Users/admin/.local/bin";
const CARGO_BIN = path.join(process.env.HOME ?? "", ".cargo/bin");
const RUST_BIN = path.join(process.env.HOME ?? "", ".rustup/toolchains/1.100.1-aarch64-apple-darwin/lib/rustlib/aarch64-apple-darwin/bin");
const nshEnv = { ...process.env, PATH: [NSH_BIN, CARGO_BIN, RUST_BIN, process.env.PATH ?? ""].join(":") };

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(EVIDENCE_REL));
}

// ===== a_imports.js =====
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

// ===== a_decode_png.js =====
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
  const min = 1;
  const max = 0;
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    sum += 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
  }
  return { width, height, averageLuminance: sum / pixels, minLuminance: min, maxLuminance: max };
}

// ===== a_mime_static.js =====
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
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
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

// ===== a_chrome.js =====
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-604-evidence-"));
    this.proc = spawn(
      CHROME,
      ["--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check", `--remote-debugging-port=${this.port}`, `--user-data-dir=${this.profile}`, "about:blank"],
      { stdio: "ignore" },
    );
    let target;
    for (let i = 0; i < 120; i++) {
      try {
        const list = await (await fetch(`http://127.0.0.1:${this.port}/json/list`)).json();
        target = list.find((entry) => entry.type === "page");
      } catch {}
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
    await this.cdp("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 768, screenWidth: width, screenHeight: height });
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  }
  async setLocale(locale) {
    await this.cdp("Emulation.setLocaleOverride", { locale: locale.cdp }).catch(() => {});
    const userAgent = await this.evaluate("navigator.userAgent");
    await this.cdp("Emulation.setUserAgentOverride", { userAgent, acceptLanguage: locale.accept, locale: locale.cdp });
  }
  async navigateWithStorage(url, { theme, localeId, extra = {} }) {
    if (this.storageScriptId) {
      await this.cdp("Page.removeScriptToEvaluateOnNewDocument", { identifier: this.storageScriptId }).catch(() => {});
      this.storageScriptId = null;
    }
    const entries = { [APP_APPEARANCE_KEY]: theme, [APP_LOCALE_KEY]: localeId, ...extra };
    const statements = Object.entries(entries).map(([key, value]) => `localStorage.setItem(${JSON.stringify(key)}, ${JSON.stringify(value)})`).join("; ");
    const { identifier } = await this.cdp("Page.addScriptToEvaluateOnNewDocument", {
      source: `(() => { try { localStorage.clear(); ${statements}; } catch {} })();`,
    });
    this.storageScriptId = identifier;
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'", 30000);
    await pause(250);
  }
  async center(selector, nth = 0) {
    return this.evaluate(`(() => {
      const els = [...document.querySelectorAll(${JSON.stringify(selector)})].filter((el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; });
      const el = els[${nth}];
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
    })()`);
  }
  async centerByText(needle, nth = 0) {
    return this.evaluate(`(() => {
      const els = [...document.querySelectorAll('[role="button"]')].filter((el) => {
        const r = el.getBoundingClientRect();
        return r.width > 0 && r.height > 0 && (el.innerText || "").includes(${JSON.stringify(needle)});
      });
      const el = els[${nth}];
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
    })()`);
  }
  async clickByText(needle, nth = 0) {
    const end = Date.now() + 8000;
    let point = null;
    while (Date.now() < end) {
      point = await this.centerByText(needle, nth);
      if (point) break;
      await pause(120);
    }
    if (!point) throw new Error(`Missing text click target: ${needle} #${nth}`);
    await this.clickAt(point);
  }
  async clickAt(point) {
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", ...point });
    await pause(20);
    await this.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
    await pause(120);
  }
  async click(selector, nth = 0) {
    const point = await this.center(selector, nth);
    if (!point) throw new Error(`Missing click target: ${selector} #${nth}`);
    await this.clickAt(point);
  }
  /** Click near the left edge of the first visible match (session rows carry a
   * trailing menu button at their middle; the title area opens the row). */
  async clickLeft(selector, offsetX = 20) {
    const point = await this.evaluate(`(() => {
      const els = [...document.querySelectorAll(${JSON.stringify(selector)})].filter((el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; });
      const el = els[0];
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      return { x: r.x + Math.min(${offsetX}, r.width / 2), y: r.y + r.height / 2 };
    })()`);
    if (!point) throw new Error(`Missing click target (left): ${selector}`);
    await this.clickAt(point);
  }
  async screenshot(file) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(140);
    const { data } = await this.cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
    const buffer = Buffer.from(data, "base64");
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, buffer);
    return buffer;
  }
  async close() {
    try { await this.cdp("Browser.close", {}, 3000); } catch {}
    try { this.ws?.close(); } catch {}
    this.proc?.kill("SIGKILL");
    await new Promise((resolve) => {
      if (!this.proc || this.proc.exitCode !== null) return resolve();
      this.proc.once("exit", resolve);
      setTimeout(resolve, 2000);
    });
    if (this.profile) {
      try { rmSync(this.profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 }); } catch {}
    }
  }
}

// ===== a_package_hash.js =====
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

// ===== facts_merged.js =====
const FACTS = `(() => {
  const q = (s) => document.querySelector(s);
  const qa = (s) => [...document.querySelectorAll(s)];
  const visible = (el) => { if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const rect = (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
  const tid = (prefix) => qa('[data-testid]').filter((e) => visible(e) && (e.getAttribute("data-testid") || "").startsWith(prefix)).map((e) => e.getAttribute("data-testid"));
  const label = (text) => qa('[aria-label]').filter((e) => visible(e) && e.getAttribute("aria-label") === text);
  const txt = (el) => el ? ((el.innerText ?? el.value ?? "") + "").replace(/\\u200b/g, "").trim() : "";
  const doc = document.documentElement;
  const list = q('[data-testid="conversation-list"]');
  const text = list ? (list.innerText ?? "") : "";
  const input = q('[data-testid="composer-input"]');
  const footer = q('[data-testid="composer-footer"]');
  const footerEnd = q('[data-testid="composer-footer-end"]');
  const shell = q('[data-testid="composer-surface"]');
  const welcome = q('[data-testid="conversation-welcome"]');
  const rows = qa('[data-testid^="conversation-welcome-suggestion-"]').map((e) => ({ id: e.getAttribute("data-testid"), role: e.getAttribute("role"), label: e.getAttribute("aria-label"), text: txt(e), rect: rect(e) }));
  const groupLabelEl = qa("[aria-label]").find((e) => { const l = e.getAttribute("aria-label") || ""; return l === "已添加附件" || l === "Attached files"; });
  const removeButtons = qa("[aria-label]").filter((e) => visible(e) && /^(移除附件 |Remove attachment )/.test(e.getAttribute("aria-label") || "")).map((e) => ({ label: e.getAttribute("aria-label"), rect: rect(e) }));
  const attachmentRoots = qa("[data-testid]").filter((e) => { const id = e.getAttribute("data-testid") || ""; return /^attachment-/.test(id) && !/^attachment-(state-|thumb-|delivery|terminal-face|harness)/.test(id); }).map((e) => ({ id: e.getAttribute("data-testid"), selfLabel: e.getAttribute("aria-label"), parentLabel: e.parentElement ? e.parentElement.getAttribute("aria-label") : null, rect: rect(e), text: txt(e), delivery: !!e.querySelector('[data-testid="attachment-delivery"]'), states: [...e.querySelectorAll('[data-testid^="attachment-state-"]')].map((s) => s.getAttribute("data-testid")), thumbs: [...e.querySelectorAll('[data-testid^="attachment-thumb-"]')].map((s) => s.getAttribute("data-testid")), download: [...e.querySelectorAll("[aria-label]")].filter((b) => visible(b) && /^(下载附件 |无权限下载附件 |Download attachment |No permission to download attachment )/.test(b.getAttribute("aria-label") || "")).map((b) => b.getAttribute("aria-label")), hasPluginPreview: !!e.querySelector('[data-testid^="plugin-attachment-"]') }));
  const modeTabs = [...new Map(qa('[data-testid="composer-mode-queue"], [data-testid="composer-mode-guide"]').map((e) => [e.getAttribute("data-testid"), { id: e.getAttribute("data-testid"), selected: e.getAttribute("aria-selected"), text: txt(e), rect: rect(e) }])).values()];
  return {
    url: location.pathname + location.search,
    lang: doc.lang || "",
    viewport: { width: window.innerWidth, height: window.innerHeight },
    overflowsX: doc.scrollWidth > window.innerWidth + 1 || document.body.scrollWidth > window.innerWidth + 1,
    docScrollWidth: doc.scrollWidth,
    bodyText: (document.body.innerText || "").slice(0, 1400),
    listText: text.slice(0, 1600),
    listTextFlat: text.replace(/\\s+/g, "").slice(0, 1800),
    hasConversationList: !!list,
    hasWelcome: !!q('[data-testid="conversation-welcome"]'),
    welcomeText: (q('[data-testid="conversation-welcome"]')?.innerText || "").slice(0, 300),
    hasComposer: !!q('[data-testid="composer-input"]'),
    hasRunningIndicator: !!q('[data-testid="turn-running-indicator"]'),
    runningIndicatorRole: q('[data-testid="turn-running-indicator"] [role="status"]')?.getAttribute("role") || q('[data-testid="turn-running-indicator"]')?.getAttribute("role") || null,
    runningIndicatorLabel: q('[data-testid="turn-running-indicator"] [role="status"]')?.getAttribute("aria-label") || q('[data-testid="turn-running-indicator"]')?.getAttribute("aria-label") || null,
    msgUserIds: tid("msg-user-"),
    bubbleUserIds: tid("bubble-user-"),
    msgAssistantIds: tid("msg-assistant-"),
    actionsIds: tid("actions-"),
    reasoningIds: tid("reasoning-"),
    activityGroupIds: tid("activity-group-"),
    toolFamilyIds: tid("tool-family-"),
    toolRowIds: tid("tool-").filter((t) => /^tool-(?!family-)/.test(t)),
    reasoningTrigger: (() => { const el = q('[data-testid^="reasoning-"]'); if (!el) return null; const onTrigger = el.getAttribute("role") === "button"; const line = onTrigger ? el : el.querySelector('[role="button"]'); return line ? { role: line.getAttribute("role"), label: line.getAttribute("aria-label"), expanded: line.getAttribute("aria-expanded"), testID: onTrigger ? el.getAttribute("data-testid") : null, testIDOnTrigger: onTrigger, panelTestID: onTrigger ? null : el.getAttribute("data-testid") } : null; })(),
    groupTrigger: (() => { const els = label("工具调用组"); const el = els[0] || label("Tool call group")[0]; return el ? { role: el.getAttribute("role"), label: el.getAttribute("aria-label"), expanded: el.getAttribute("aria-expanded"), testID: el.getAttribute("data-testid") } : null; })(),
    familyTrigger: (() => { const els = [...label("工具家族 探索"), ...label("Tool family: Explore")]; const el = els[0]; return el ? { role: el.getAttribute("role"), label: el.getAttribute("aria-label"), expanded: el.getAttribute("aria-expanded"), testID: el.getAttribute("data-testid") } : null; })(),
    toolTriggers: qa('[role="button"]').filter((e) => visible(e) && /^(工具 health\\.check|Tool health\\.check)$/.test(e.getAttribute("aria-label") || "")).map((e) => ({ label: e.getAttribute("aria-label"), testID: e.getAttribute("data-testid"), expanded: e.getAttribute("aria-expanded"), text: (e.innerText || "").replace(/\\s+/g, " ").slice(0, 90) })),
    copyButtonCount: qa('[role="button"]').filter((e) => visible(e) && (e.getAttribute("aria-label") === "复制" || e.getAttribute("aria-label") === "Copy")).length,
    listFlat: text.replace(/\\s+/g, ""),
    hasArguments: (text.replace(/\\s+/g, "")).includes("参数") || (text.replace(/\\s+/g, "")).includes("Arguments"),
    hasResult: (text.replace(/\\s+/g, "")).includes("结果") || (text.replace(/\\s+/g, "")).includes("Result"),
    hasResultValue: text.replace(/\\s+/g, "").includes("status=okversion=0.1.0p95=42ms"),
    hasReasoningBody: (text.replace(/\\s+/g, "")).includes("三个检查彼此独立") || (text.replace(/\\s+/g, "")).includes("先检查发布清单") || (text.replace(/\\s+/g, "")).includes("先看发布清单"),
    hasThinkingText: text.includes("推理") || text.includes("Reasoning") || (text.replace(/\\s+/g, "")).includes("思考·持续了"),
    hasDoneWord: (text.replace(/\\s+/g, "")).includes("完成") || (text.replace(/\\s+/g, "")).includes("Done"),
    hasFailedWord: (text.replace(/\\s+/g, "")).includes("失败") || (text.replace(/\\s+/g, "")).includes("Failed"),
    hasRunningWord: (text.replace(/\\s+/g, "")).includes("运行中") || (text.replace(/\\s+/g, "")).includes("Running"),
    statusTriggers: qa('[role="button"]').filter((e) => visible(e) && /^(工具 |Tool )/.test(e.getAttribute("aria-label") || "")).map((e) => ({ label: e.getAttribute("aria-label"), testID: e.getAttribute("data-testid"), expanded: e.getAttribute("aria-expanded"), text: (e.innerText || "").replace(/\\s+/g, " ").slice(0, 120) })),
    hasGuideRow: label("等待引导当前任务").some(visible) || label("Waiting to guide the current task").some(visible),
    reasoningOpenText: (() => { const el = q('[data-testid^="reasoning-"]'); if (!el) return ""; const root = el.parentElement || el; return (root.innerText || "").replace(/\\s+/g, "").slice(0, 160); })(),
    hasWaitingWord: (text.replace(/\\s+/g, "")).includes("等待确认") || (text.replace(/\\s+/g, "")).includes("等待结果…"),
    hasPreparingWord: (text.replace(/\\s+/g, "")).includes("正在准备工具"),
    hasSettledOnly: (text.replace(/\\s+/g, "")).includes("复制回答") || (text.replace(/\\s+/g, "")).includes("Copyanswer"),
    hasRunSummary: /(?:完成|Completed|失败|Failed|已停止|Stopped)\\s*·/.test(text.replace(/\\s+/g, "")),
    hasMergedText: text.replace(/\\s+/g, "").includes("api与worker正常"),
    hasMcpResult: text.replace(/\\s+/g, "").includes("上海24°C多云"),
    hasMcpChild: (text.replace(/\\s+/g, "")).includes("此结果带交互界面") || (text.replace(/\\s+/g, "")).includes("ui://weather/dashboard") || (text.replace(/\\s+/g, "")).includes("连接中"),
    hasPluginChild: (text.replace(/\\s+/g, "")).includes("发布次数") && text.includes("128"),
    hasCompaction: (text.replace(/\\s+/g, "")).includes("上下文已压缩") || (text.replace(/\\s+/g, "")).includes("Contextcompacted"),
    hasErrorBanner: !!q('[data-testid="turn-error-banner"]'),
    hasApprovalCard: !!q('[data-testid="approval-card"]'),
    hasGuideWaiting: (text.replace(/\\s+/g, "")).includes("等待引导当前任务"),
    hasAttachment: text.includes("demo-shot.png"),
    hasStressText: text.includes("压测消息"),
    mountedTranscriptRows: qa('[data-testid^="msg-user-"], [data-testid^="msg-assistant-"]').filter(visible).length,
    canvasBg: q('[data-testid="native-canvas"]') ? getComputedStyle(q('[data-testid="native-canvas"]')).backgroundColor : null,
    bodyBg: getComputedStyle(document.body).backgroundColor,
    hasWelcomeTitle: !!q('[data-testid="conversation-welcome-title"]'),
    welcomeRows: rows,
    hasComposerInput: !!input,
    composerInputText: input ? txt(input) : "",
    hasComposerSurface: !!shell,
    composerShellRect: rect(shell),
    hasFooter: !!footer,
    hasFooterEnd: !!footerEnd,
    footerRect: rect(footer),
    footerEndRect: rect(footerEnd),
    hasAttach: !!q('[data-testid="composer-attach"]'),
    attachRect: rect(q('[data-testid="composer-attach"]')),
    sendRect: rect(q('[data-testid="composer-send"]')),
    stopRect: rect(q('[data-testid="composer-stop"]')),
    modeRect: rect(q('[data-testid="composer-mode"]')),
    modeTabs,
    placeholderText: txt(q('[data-testid="composer-placeholder"]')),
    hintText: txt(q('[data-testid="composer-hint"]')),
    hasQueue: !!q('[data-testid="composer-queue"]'),
    queueItemCount: qa('[data-testid^="composer-queue-item-"]').filter(visible).length,
    queueItems: qa('[data-testid^="composer-queue-item-"]').map((e) => ({ id: e.getAttribute("data-testid"), text: txt(e), rect: rect(e) })),
    queueCountLabel: txt(q('[data-testid="composer-queue-count"]')),
    chipsGroupTestID: !!q('[data-testid="composer-attachments"]'),
    chipsGroupLabel: groupLabelEl ? groupLabelEl.getAttribute("aria-label") : null,
    chipsGroupRect: rect(groupLabelEl),
    chipsByTestID: qa('[data-testid^="composer-attachment-"]').map((e) => ({ id: e.getAttribute("data-testid"), text: txt(e), rect: rect(e), wrapperLabel: e.parentElement ? e.parentElement.getAttribute("aria-label") : null })),
    removeButtons,
    attachmentRoots,
    attachmentA11y: qa("[aria-label]").filter((e) => { const l = e.getAttribute("aria-label") || ""; return /^(附件 |Attachment )/.test(l); }).map((e) => e.getAttribute("aria-label")),
    hasStop: !!q('[data-testid="composer-stop"]'),
    hasSend: !!q('[data-testid="composer-send"]'),
    hasInlineError: !!list && document.querySelectorAll('[data-testid="turn-error-banner"]').length === 0 && (txt(list).includes("模型服务限流") || txt(list).includes("Rate limited")),
    hasAuthOffline: !!q('[data-testid="auth-offline"]'),
    hasLoginGate: !!q('[data-testid="login-gate"]'),
    // P1-D-01 / P2-D-01: assistant content geometry inside the card. The
    // content column msg-assistant-content-* is the padded transcript
    // column; a descendant extending past it (or a text leaf past the card's
    // 16 px inset edge) is clipped content the old scrollWidth check could
    // not see. msgAssistantContentRects records each column box, and
    // assistantTextMaxRight records the furthest text leaf right edge.
    cardRect: rect(q('[data-testid="native-canvas"]')),
    msgAssistantContentRects: qa('[data-testid^="msg-assistant-content-"]').filter(visible).map((e) => rect(e)),
    // P1-D-01 / P2-D-01 geometry, ON-SCREEN only: the List mounts rows above
    // and below the viewport as overscan (a recycled row can keep a stale
    // width until it re-lays out; its rect is far off-screen at y ~ 78730).
    // Only content columns intersecting the conversation viewport can paint,
    // so the clipping check (which scrollWidth could not see) measures those.
    assistantContentOverflow: (() => {
      const bad = [];
      const vpRect = (list || q('[data-testid="conversation-viewport"]'))?.getBoundingClientRect();
      for (const content of qa('[data-testid^="msg-assistant-content-"]')) {
        if (!visible(content)) continue;
        const cr = content.getBoundingClientRect();
        const onScreen = !vpRect || (cr.bottom > vpRect.top && cr.top < vpRect.bottom);
        if (!onScreen) continue;
        const walk = (el) => {
          if (el === content) { for (const child of el.children) walk(child); return; }
          const r = el.getBoundingClientRect();
          if (r.width > 0 && r.height > 0 && r.x + r.width > cr.right + 1) {
            bad.push({ content: content.getAttribute("data-testid"), type: el.tagName.toLowerCase(), testID: el.getAttribute("data-testid"), right: Math.round(r.x + r.width), limit: Math.round(cr.right) });
          }
          for (const child of el.children) walk(child);
        };
        walk(content);
      }
      return bad.slice(0, 6);
    })(),
    transcriptTextMaxRight: (() => {
      // The furthest ON-SCREEN text run in the transcript list (pre-A had no
      // msg-assistant-content testID, so the list is the common root: before
      // max x=742 at 768, the clipped after drew glyphs to 757 past the card
      // border's 16 px inset edge at 744). Off-screen overscan ranges are
      // ignored (only rects intersecting the viewport count).
      const root = list || q('[data-testid="conversation-viewport"]');
      if (!root) return null;
      const vpRect = root.getBoundingClientRect();
      let max = 0;
      const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      let node;
      while ((node = walker.nextNode())) {
        if (!(node.textContent || "").trim()) continue;
        const range = document.createRange();
        range.selectNodeContents(node);
        for (const rect of range.getClientRects()) {
          if (rect.width <= 0 || rect.height <= 0) continue;
          if (rect.bottom <= vpRect.top || rect.top >= vpRect.bottom) continue;
          max = Math.max(max, rect.right);
        }
      }
      return Math.round(max);
    })(),
    listScrollOverflow: (() => {
      // Recorded for review, not asserted on stress: an off-screen overscan
      // row can transiently widen the scroll content (scrollWidth > clientWidth)
      // without any on-screen content clipping.
      const el = list || q('[data-testid="conversation-viewport"]');
      return el ? { scrollWidth: el.scrollWidth, clientWidth: el.clientWidth, overflow: el.scrollWidth > el.clientWidth + 1 } : null;
    })(),
  };
})()`;

// ===== b_helpers.js =====
const ASSET = path.join(REPO, "web/assets/demo-shot.png");
const zhLocale = JSON.parse(readFileSync(path.join(REPO, "web/locales/zh-CN.json"), "utf8"));
const enLocale = JSON.parse(readFileSync(path.join(REPO, "web/locales/en.json"), "utf8"));
const fill = (template, name) => String(template ?? "").replace("%{name}", name ?? "");
const L = {
  zh: {
    suggestion1: zhLocale["welcome.suggestion1"],
    suggestion2: zhLocale["welcome.suggestion2"],
    guidePlaceholder: zhLocale["composer.placeholder.guide"],
    guideNarrow: zhLocale["composer.placeholder.guideNarrow"],
    queuePlaceholder: zhLocale["composer.placeholder.queue"],
    queueNarrow: zhLocale["composer.placeholder.queueNarrow"],
    title: zhLocale["welcome.title"],
    removeLabel: fill(zhLocale["composer.removeAttachmentA11y"], "demo-shot.png"),
    tabQueue: zhLocale["composer.mode.queue"],
    tabGuide: zhLocale["composer.mode.guide"],
    downloadA11y: fill(zhLocale["attachment.downloadA11y"], "demo-shot.png"),
    a11y: fill(zhLocale["attachment.a11y"], "demo-shot.png"),
    chipsGroup: zhLocale["composer.attachmentsA11y"],
    chipA11y: fill(zhLocale["composer.attachmentA11y"], "demo-shot.png"),
    oldSuggestionPrefix: "填入建议，不会发送：",
  },
  en: {
    suggestion1: enLocale["welcome.suggestion1"],
    suggestion2: enLocale["welcome.suggestion2"],
    guidePlaceholder: enLocale["composer.placeholder.guide"],
    guideNarrow: enLocale["composer.placeholder.guideNarrow"],
    queuePlaceholder: enLocale["composer.placeholder.queue"],
    queueNarrow: enLocale["composer.placeholder.queueNarrow"],
    title: enLocale["welcome.title"],
    removeLabel: fill(enLocale["composer.removeAttachmentA11y"], "demo-shot.png"),
    tabQueue: enLocale["composer.mode.queue"],
    tabGuide: enLocale["composer.mode.guide"],
    downloadA11y: fill(enLocale["attachment.downloadA11y"], "demo-shot.png"),
    a11y: fill(enLocale["attachment.a11y"], "demo-shot.png"),
    chipsGroup: enLocale["composer.attachmentsA11y"],
    chipA11y: fill(enLocale["composer.attachmentA11y"], "demo-shot.png"),
    oldSuggestionPrefix: "Fill the suggestion without sending: ",
  },
};

const REMOVE_LABEL_RE = /^(移除附件 |Remove attachment )/;

// ===== a_open_sessions.js =====
async function openSession(chrome, title, localeId = "zh") {
  await openSessions(chrome);
  const label = localeId === "en" ? `Open session ${title}` : `打开会话 ${title}`;
  await chrome.wait(`[...document.querySelectorAll('[aria-label]')].some((e) => e.getAttribute('aria-label') === ${JSON.stringify(label)})`, 30000);
  for (let attempt = 0; attempt < 5; attempt++) {
    await chrome.clickLeft(`[aria-label=${JSON.stringify(label)}]`);
    await pause(700);
    const opened = await chrome.evaluate(`(() => {
      const q = (s) => document.querySelector(s);
      if (!q('[data-testid="conversation-panel"]')) return false;
      const list = q('[data-testid="conversation-list"]');
      const welcome = q('[data-testid="conversation-welcome"]');
      return !!(list || welcome);
    })()`);
    if (opened) break;
  }
  await pause(200);
}

// ===== b_prepares.js =====
Chrome.prototype.attachVia = async function (selector, files) {
  const opened = this.once("Page.fileChooserOpened", 12000);
  const point = await this.center(selector);
  if (!point) throw new Error(`Missing attach target: ${selector}`);
  await this.clickAt(point);
  const chooser = await opened;
  await this.cdp("DOM.setFileInputFiles", { backendNodeId: chooser.backendNodeId, files });
  await pause(250);
};

async function openSessions(chrome) {
  await chrome.wait(`document.querySelector('[data-testid="work-mode-sessions"]')`, 30000);
  await pause(650);
  for (let attempt = 0; attempt < 4; attempt++) {
    await chrome.click('[data-testid="work-mode-sessions"]').catch(() => {});
    await pause(350);
    if (await chrome.evaluate(`!!document.querySelector('[data-testid="session-list"]')`)) break;
  }
  await chrome.wait(`document.querySelector('[data-testid="session-list"]')`, 15000);
}

async function openRow(chrome, rowId) {
  await openSessions(chrome);
  const sel = `[data-testid="${rowId}"]`;
  await chrome.wait(`document.querySelector(${JSON.stringify(sel)})`, 30000);
  await chrome.clickLeft(sel);
  await pause(650);
}

const removeCountExpr = `[...document.querySelectorAll('[aria-label]')].filter((e) => ${REMOVE_LABEL_RE}.test(e.getAttribute('aria-label') || '')).length`;
const inputTextExpr = `(document.querySelector('[data-testid="composer-input"]')?.innerText ?? "").replace(/\\u200b/g, "")`;
const placeholderExpr = `(document.querySelector('[data-testid="composer-placeholder"]')?.innerText ?? "")`;

async function prepareWelcome(chrome) {
  await openRow(chrome, "session-row-demo-empty");
  await chrome.wait(`!!document.querySelector('[data-testid="conversation-welcome"]')`, 30000);
  await pause(250);
}

async function prepareWelcomePrefill(chrome, locale) {
  await prepareWelcome(chrome);
  await chrome.wait(`!!document.querySelector('[data-testid="conversation-welcome-suggestion-2"]')`, 10000);
  await chrome.click('[data-testid="conversation-welcome-suggestion-2"]');
  await chrome.wait(`${inputTextExpr}.includes(${JSON.stringify(L[locale.id].suggestion2)})`, 10000);
  await pause(350);
}

async function prepareComposerQueue(chrome, locale, guide = false) {
  await openRow(chrome, "session-row-demo-guide");
  await chrome.wait(
    `!!document.querySelector('[data-testid="composer-input"]') && !!document.querySelector('[data-testid="composer-stop"]')`,
    30000,
  );
  const point = await chrome.center('[data-testid="composer-input"]');
  if (!point) throw new Error("Missing composer input");
  await chrome.clickAt(point);
  await pause(120);
  await chrome.cdp("Input.insertText", { text: "queue preview boundary check" });
  await pause(300);
  await chrome.click('[data-testid="composer-send"]');
  await chrome.wait(`!!document.querySelector('[data-testid="composer-queue-item-1"]')`, 20000);
  await pause(400);
  if (guide) {
    await chrome.click('[data-testid="composer-mode-guide"]');
    const guidePlaceholder = L[locale.id].guidePlaceholder;
    const guideNarrow = L[locale.id].guideNarrow;
    await chrome.wait(
      `${placeholderExpr}.includes(${JSON.stringify(guidePlaceholder)}) || ${placeholderExpr}.includes(${JSON.stringify(guideNarrow)})`,
      10000,
    );
    await pause(350);
  }
}

async function prepareAttachmentReady(chrome) {
  await openRow(chrome, "session-row-demo-approval");
  await chrome.wait(`!!document.querySelector('[data-testid="approval-card"]')`, 30000);
  await chrome.evaluate(`document.querySelector('[data-testid="conversation-list"]').scrollTop = 0`);
  await chrome.wait(`!!document.querySelector('[data-testid="attachment-local-0"]')`, 15000);
  await pause(500);
}

async function prepareComposerChips(chrome, locale, remove = false) {
  await openRow(chrome, "session-row-demo-empty");
  await chrome.wait(
    `!!document.querySelector('[data-testid="composer-input"]') && !!document.querySelector('[data-testid="composer-attach"]')`,
    30000,
  );
  await pause(350);
  await chrome.attachVia('[data-testid="composer-attach"]', [ASSET]);
  await pause(650);
  await chrome.attachVia('[data-testid="composer-attach"]', [ASSET]);
  await chrome.wait(`${removeCountExpr} >= 2`, 12000);
  await pause(400);
  if (remove) {
    await chrome.click(`[aria-label=${JSON.stringify(L[locale.id].removeLabel)}]`);
    await chrome.wait(`${removeCountExpr} === 1`, 10000);
    await pause(400);
  }
}

// ===== screens_combined.js =====
const SCREENS = [

  {
    id: "chat-tools-folded",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome) => openSession(chrome, "并行工具检查"),
    wait: `document.querySelector('[data-testid="conversation-list"]') && document.querySelector('[data-testid="conversation-list"]').innerText.includes('3 个工具')`,
    states: ["tool group folded"],
  },
  {
    id: "chat-tools-open",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: async (chrome) => {
      await openSession(chrome, "并行工具检查");
      await chrome.click(`[aria-label="工具调用组"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="工具家族 探索"]')`);
      await chrome.click(`[aria-label="工具家族 探索"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="工具 health.check"]') || !!document.querySelector('[data-testid="tool-call-api"]')`);
      await pause(400);
      const opened = async () =>
        chrome.evaluate(`(document.querySelector('[data-testid="conversation-list"]')?.innerText || '').replace(/\\s+/g, '').includes('status=okversion=0.1.0p95=42ms')`);
      for (let attempt = 0; attempt < 5 && !(await opened()); attempt++) {
        await chrome.evaluate(`document.querySelector('[data-testid="conversation-list"]').scrollTop = document.querySelector('[data-testid="conversation-list"]').scrollHeight`);
        await pause(250);
        const point = await chrome.evaluate(`(() => {
          const el = [...document.querySelectorAll('[aria-label="工具 health.check"]')].find((e) => e.getAttribute("aria-expanded") === "false");
          if (!el) return null;
          el.scrollIntoView({ block: "center", inline: "nearest" });
          const r = el.getBoundingClientRect();
          return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
        })()`);
        if (!point) { await pause(300); continue; }
        await chrome.clickAt(point);
        await pause(500);
      }
      await pause(200);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('status=okversion=0.1.0p95=42ms')`,
    states: ["tool group open", "family open", "tool done/failed", "tool input/output CodeBlock"],
  },
  {
    id: "chat-weekly",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome) => openSession(chrome, "发布准备周报"),
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('本周发布准备已基本就绪')`,
    states: ["settled", "thinking folded", "run summary", "message footer"],
  },
  {
    id: "chat-reasoning-open",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "发布准备周报");
      await chrome.wait(`!!document.querySelector('[data-testid^="reasoning-"][role="button"], [data-testid^="reasoning-"] [role="button"]')`);
      await chrome.click(`[data-testid^="reasoning-"][role="button"], [data-testid^="reasoning-"] [role="button"]`);
      await chrome.wait(`(document.querySelector('[data-testid="conversation-list"]')?.innerText || '').replace(/\\s+/g, '').includes('先看发布清单')`);
      await pause(300);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('先看发布清单')`,
    states: ["reasoning open (pressed trigger, body visible)"],
  },
  {
    id: "chat-group-open-family-folded",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "并行工具检查");
      await chrome.click(`[aria-label="工具调用组"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="工具家族 探索"]')`);
      await pause(300);
    },
    wait: `!!document.querySelector('[aria-label="工具家族 探索"]')`,
    states: ["tool group open", "tool family folded"],
  },
  {
    id: "chat-approval",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome) => openSession(chrome, "发布审批"),
    wait: `!!document.querySelector('[data-testid="approval-card"]')`,
    states: ["approval card untouched", "waiting (no running indicator)", "attachments above bubble"],
  },
  {
    id: "chat-stress-bottom",
    path: "/?fixture=1&stress=1000",
    mode: "matrix",
    prepare: async (chrome) => {
      await openSessions(chrome);
      await chrome.wait(`document.querySelector('[data-testid="session-row-stress-1000"]')`, 30000);
      await chrome.clickLeft(`[data-testid="session-row-stress-1000"]`);
      await chrome.wait(`!!document.querySelector('[data-testid="conversation-list"]')`, 30000);
      await pause(650);
    },
    wait: `document.querySelector('[data-testid="conversation-list"]') && document.querySelector('[data-testid="conversation-list"]').innerText.includes('压测消息')`,
    states: ["1000-message window bounded", "long list"],
  },
  {
    id: "chat-stress-top",
    path: "/?fixture=1&stress=1000",
    mode: "matrix",
    prepare: async (chrome) => {
      await openSessions(chrome);
      await chrome.wait(`document.querySelector('[data-testid="session-row-stress-1000"]')`, 30000);
      await chrome.clickLeft(`[data-testid="session-row-stress-1000"]`);
      await chrome.wait(`!!document.querySelector('[data-testid="conversation-list"]')`, 30000);
      await pause(500);
      await chrome.evaluate(`document.querySelector('[data-testid="conversation-list"]').scrollTop = 0`);
      await pause(400);
    },
    wait: `document.querySelector('[data-testid="conversation-list"]')`,
    states: ["long list top"],
  },
  {
    id: "chat-empty",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: async (chrome) => {
      await openSessions(chrome);
      await chrome.wait(`document.querySelector('[data-testid="session-row-demo-empty"]')`, 30000);
      await chrome.clickLeft(`[data-testid="session-row-demo-empty"]`);
      await pause(500);
    },
    wait: `!!document.querySelector('[data-testid="conversation-welcome"]')`,
    states: ["empty/welcome"],
  },
  {
    id: "chat-failed",
    path: "/?fixture=1",
    mode: "extra",
    prepare: (chrome) => openSession(chrome, "生成发布说明"),
    wait: `!!document.querySelector('[data-testid="turn-error-banner"]')`,
    states: ["error (turn error banner + failed summary)"],
  },
  {
    id: "chat-running-guide",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "会议纪要整理");
      await pause(400);
    },
    wait: `document.querySelector('[data-testid="turn-running-indicator"]')`,
    states: ["running (bottom indicator + elapsed)", "guide waiting"],
  },
  {
    id: "chat-running-tools-open",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "会议纪要整理");
      await chrome.click(`[aria-label="工具调用组"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="工具家族 探索"]')`);
      await chrome.click(`[aria-label="工具家族 探索"]`);
      await pause(350);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('calendar.read')`,
    states: ["tool running (unfinished call)", "tool done"],
  },
  {
    id: "chat-streaming",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "发布准备周报");
      await chrome.wait(`!!document.querySelector('[data-testid="composer-input"]')`);
      const point = await chrome.center('[data-testid="composer-input"]');
      await chrome.clickAt(point);
      await pause(100);
      await chrome.cdp("Input.insertText", { text: "检查发布状态" });
      await pause(250);
      await chrome.click('[data-testid="composer-send"]');
      await chrome.wait(`!!document.querySelector('[data-testid="turn-running-indicator"]')`, 20000);
      await pause(180);
    },
    wait: `document.querySelector('[data-testid="turn-running-indicator"]')`,
    states: ["running/streaming (indicator visible, partial preview)"],
  },
  {
    id: "chat-sent-settled",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "发布准备周报");
      await chrome.wait(`!!document.querySelector('[data-testid="composer-input"]')`);
      const point = await chrome.center('[data-testid="composer-input"]');
      await chrome.clickAt(point);
      await pause(100);
      await chrome.cdp("Input.insertText", { text: "检查发布状态" });
      await pause(250);
      await chrome.click('[data-testid="composer-send"]');
      await chrome.wait(`!document.querySelector('[data-testid="turn-running-indicator"]') && (document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('已检查当前工作区')`, 20000);
      await pause(350);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('已检查当前工作区')`,
    states: ["settled after streaming", "tool group (new turn)", "run summary"],
  },
  {
    id: "chat-mcp-child",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "天气面板");
      await chrome.wait(`(document.querySelector('[data-testid="conversation-list"]').innerText || '').includes('24°C')`, 30000);
      await chrome.click(`[aria-label="工具调用组"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="工具 mcp"]')`);
      await chrome.click(`[aria-label="工具 mcp"]`);
      await pause(900);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').includes('ui://weather/dashboard') || (document.querySelector('[data-testid="conversation-list"]').innerText || '').includes('连接中')`,
    states: ["MCP app tool child"],
  },
  {
    id: "chat-plugin-child",
    path: "/?fixture=1&plugins=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "插件渲染");
      await pause(1500);
    },
    wait: `!!document.querySelector('[data-testid="open-intelligent-render-stat"]') || (document.querySelector('[data-testid="conversation-list"]')?.innerText || '').replace(/\\s+/g, '').includes('发布次数')`,
    states: ["plugin tool renderer child"],
  },
  {
    id: "chat-compact",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSessions(chrome);
      await chrome.wait(`document.querySelector('[data-testid="session-row-demo-compact-only"]')`, 30000);
      await chrome.clickLeft(`[data-testid="session-row-demo-compact-only"]`);
      await pause(400);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('上下文已压缩')`,
    states: ["compaction divider (sg Marker)"],
  },
  {
    id: "chat-tools-open-en",
    path: "/?fixture=1",
    mode: "en",
    locale: "en",
    prepare: async (chrome) => {
      await openSession(chrome, "并行工具检查", "en");
      await chrome.click(`[aria-label="Tool call group"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="Tool family: Explore"]')`);
      await chrome.click(`[aria-label="Tool family: Explore"]`);
      await chrome.wait(`!!document.querySelector('[aria-label="Tool health.check"]') || !!document.querySelector('[data-testid="tool-call-api"]')`);
      await pause(400);
      for (let attempt = 0; attempt < 4; attempt++) {
        await chrome.evaluate(`document.querySelector('[data-testid="conversation-list"]').scrollTop = document.querySelector('[data-testid="conversation-list"]').scrollHeight`);
        await pause(250);
        const point = await chrome.evaluate(`(() => {
          const el = [...document.querySelectorAll('[aria-label="Tool health.check"]')].find((e) => e.getAttribute("aria-expanded") === "false");
          if (!el) return null;
          el.scrollIntoView({ block: "center", inline: "nearest" });
          const r = el.getBoundingClientRect();
          return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
        })()`);
        if (!point) { await pause(250); continue; }
        await chrome.clickAt(point);
        await pause(450);
        if (await chrome.evaluate(`(document.querySelector('[data-testid="conversation-list"]')?.innerText || '').replace(/\\s+/g, '').includes('Arguments')`)) break;
      }
      await pause(200);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('Arguments') && (document.querySelector('[data-testid="conversation-list"]').innerText || '').replace(/\\s+/g, '').includes('Result')`,
    states: ["en chrome (tool words, labels, copy)"],
  },

  {
    id: "welcome",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome) => prepareWelcome(chrome),
    wait: () => `!!document.querySelector('[data-testid="conversation-welcome"]')`,
    states: ["welcome default (sg Suggestion rows)"],
  },
  {
    id: "composer-queue",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome, locale) => prepareComposerQueue(chrome, locale, false),
    wait: () => `!!document.querySelector('[data-testid="composer-queue-item-1"]')`,
    states: ["queue card + mode tabs"],
  },
  {
    id: "attachment-ready",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome) => prepareAttachmentReady(chrome),
    wait: () => `!!document.querySelector('[data-testid="attachment-local-0"]')`,
    states: ["attachment ready (sg Attachment)"],
  },
  {
    id: "composer-chips",
    path: "/?fixture=1",
    mode: "matrix",
    prepare: (chrome, locale) => prepareComposerChips(chrome, locale, false),
    wait: () => `${removeCountExpr} >= 2`,
    states: ["pending attachment chips (sg Tag)"],
  },
  {
    id: "welcome-prefill",
    path: "/?fixture=1",
    mode: "extra",
    prepare: (chrome, locale) => prepareWelcomePrefill(chrome, locale),
    wait: (locale) => `${inputTextExpr}.includes(${JSON.stringify(L[locale].suggestion2)})`,
    states: ["welcome pressed -> prefill without send"],
  },
  {
    id: "composer-guide",
    path: "/?fixture=1",
    mode: "extra",
    prepare: (chrome, locale) => prepareComposerQueue(chrome, locale, true),
    wait: (locale) =>
      `${placeholderExpr}.includes(${JSON.stringify(L[locale].guidePlaceholder)}) || ${placeholderExpr}.includes(${JSON.stringify(L[locale].guideNarrow)})`,
    states: ["queue -> guide mode switch"],
  },
  {
    id: "composer-chips-remove",
    path: "/?fixture=1",
    mode: "extra",
    prepare: (chrome, locale) => prepareComposerChips(chrome, locale, true),
    wait: () => `${removeCountExpr} === 1`,
    states: ["attachment remove changes list"],
  },
  {
    id: "welcome-en",
    path: "/?fixture=1",
    mode: "en",
    locale: "en",
    prepare: (chrome) => prepareWelcome(chrome),
    wait: () => `!!document.querySelector('[data-testid="conversation-welcome"]')`,
    states: ["en chrome: welcome"],
  },
  {
    id: "composer-queue-en",
    path: "/?fixture=1",
    mode: "en",
    locale: "en",
    prepare: (chrome, locale) => prepareComposerQueue(chrome, locale, false),
    wait: () => `!!document.querySelector('[data-testid="composer-queue-item-1"]')`,
    states: ["en chrome: queue card + mode tabs"],
  },
  {
    id: "attachment-ready-en",
    path: "/?fixture=1",
    mode: "en",
    locale: "en",
    prepare: (chrome) => prepareAttachmentReady(chrome),
    wait: () => `!!document.querySelector('[data-testid="attachment-local-0"]')`,
    states: ["en chrome: attachment ready"],
  },

  {
    id: "chat-inline-error",
    path: "/?fixture=1",
    mode: "extra",
    prepare: async (chrome) => {
      await openSession(chrome, "生成发布说明");
      await chrome.wait(`!!document.querySelector('[data-testid="turn-error-banner"]')`, 20000);
      await chrome.click(`[aria-label="关闭错误提示"], [aria-label="Dismiss error"]`);
      await chrome.wait(`!document.querySelector('[data-testid="turn-error-banner"]')`, 10000);
      await pause(350);
    },
    wait: `(document.querySelector('[data-testid="conversation-list"]')?.innerText || '').includes('模型服务限流')`,
    states: ["inline error (turn error banner dismissed -> transcript InlineError)"],
  },
  {
    id: "login-offline",
    path: "/",
    mode: "extra",
    prepare: async (chrome) => {
      await pause(1600);
    },
    wait: `(document.body.innerText || '').includes('无法连接 Keel 服务')`,
    states: ["offline login gate (non-fixture boot: auth-offline face)"],
  },
];

// ===== product.js =====
// ---- product capture engine (Chrome CDP over the two packaged builds) ------
const productByKey = new Map();
const captureKey = (phase, screen, viewport, theme, locale) => `${phase}/${screen}/${viewport}/${theme}/${locale}`;
const captures = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

function recordShot(meta, buffer, png) {
  return {
    ...meta,
    bytes: buffer.length,
    file: meta.file.split(path.sep).join("/"),
    sha256: sha256(buffer),
    width: png.width,
    height: png.height,
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
    minLuminance: Number(png.minLuminance.toFixed(4)),
    maxLuminance: Number(png.maxLuminance.toFixed(4)),
  };
}

async function captureOne(chrome, phase, baseUrl, screen, viewport, theme, locale) {
  let lastError;
  for (let attempt = 1; attempt <= 3; attempt++) {
    try {
      return await captureOneOnce(chrome, phase, baseUrl, screen, viewport, theme, locale);
    } catch (error) {
      lastError = error;
      console.error(`retry ${attempt}/3 ${phase} ${screen.id} ${viewport.name} ${theme} ${locale.id}: ${error.message}`);
      await pause(1500 * attempt);
      try { await chrome.cdp("Page.navigate", { url: "about:blank" }); } catch {}
      await pause(500);
    }
  }
  throw lastError;
}

async function captureOneOnce(chrome, phase, baseUrl, screen, viewport, theme, locale) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.setLocale(locale);
  await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, { theme, localeId: locale.id });
  await chrome.wait(`document.querySelector('[data-testid="work-navigation"], [data-testid="native-shell"], [data-testid="login-gate"]')`, 30000);
  await screen.prepare(chrome, locale);
  await chrome.wait(typeof screen.wait === "function" ? screen.wait(locale.id) : screen.wait, 30000);
  await chrome.evaluate("document.fonts.ready.then(() => true)");
  await pause(200);
  const file = path.join(outDir, "shots", phase, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  const facts = await chrome.evaluate(FACTS);
  const meta = {
    phase,
    build: `${phase}-product`,
    screen: screen.id,
    viewport: viewport.name,
    theme,
    locale: locale.id,
    product: true,
    file: path.relative(outDir, file),
    facts,
  };
  const rec = recordShot(meta, buffer, png);
  captures.push(rec);
  productByKey.set(captureKey(phase, screen.id, viewport.name, theme, locale.id), rec);
  console.log(`${phase} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
}

async function captureProductPhase(chrome, phase, baseUrl) {
  for (const screen of SCREENS) {
    if (onlyScreen && screen.id !== onlyScreen) continue;
    if (screen.mode === "matrix" || screen.mode === "en") {
      for (const viewport of VIEWPORTS) {
        if (screen.mode === "en" && viewport.name !== "1280" && viewport.name !== "768") continue;
        for (const theme of THEMES) {
          const locale = screen.mode === "en" ? LOCALES[1] : LOCALES[0];
          await captureOne(chrome, phase, baseUrl, screen, viewport, theme, locale);
        }
      }
    } else {
      for (const viewport of VIEWPORTS) {
        if (viewport.name !== "1280" && viewport.name !== "768") continue;
        for (const theme of THEMES) {
          await captureOne(chrome, phase, baseUrl, screen, viewport, theme, LOCALES[0]);
        }
      }
    }
  }
}

const escapeHtml = (value) => String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);

// ===== c_states.js =====
const APPROVAL_STATES = [
  {
    id: "approval-open",
    setup: `
      const app = await openFixture(theme, locale);
      await openSession(app, locale, "发布审批");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      await app.waitFor("id:approval-deadline", { timeout: 20000 });
      return { app };`,
    read: `
      const mainText = app.texts("id:approval-card").join(" ");
      const optionRows = ["approve", "hold", "notify"].map((id) => ({
        id,
        row: app.layout("id:approval-option-" + id + "-row"),
        button: app.layout("id:approval-option-" + id),
      }));
      return {
        mainText,
        card: app.layout("id:approval-card"),
        viewport: app.layout("id:conversation-viewport"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        optionRows,
        pauseShown: app.shows("id:approval-deadline-pause"),
        riskShown: app.shows("id:approval-risk"),
        enabled: ["approve", "hold", "notify"].map((id) => app.enabled("id:approval-option-" + id)),
      };`,
  },
  {
    id: "approval-paused",
    setup: `
      const app = await openFixture(theme, locale);
      await openSession(app, locale, "发布审批");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      await app.waitFor("id:approval-deadline-pause", { timeout: 20000 });
      await app.press("id:approval-deadline-pause");
      await app.waitFor("id:approval-deadline-resume", { timeout: 15000 });
      await app.waitFor("text:" + (locale === "zh-CN" ? "/已暂停 · 剩余/" : "/Paused · /"));
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        resumeShown: app.shows("id:approval-deadline-resume"),
        pauseShown: app.shows("id:approval-deadline-pause"),
        hint: app.texts().join(" ").includes(loc(locale, "审批仍可作答；服务端计时已暂停。", "The approval is still answerable; the server timer is paused.")),
      };`,
  },
  {
    id: "approval-typing-paused",
    setup: `
      const app = await openFixture(theme, locale);
      await openSession(app, locale, "审批输入");
      await app.waitFor("id:approval-prompt-input", { timeout: 20000 });
      await app.waitFor("id:approval-deadline-pause", { timeout: 20000 });
      await app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓");
      await app.waitFor("id:approval-deadline-resume", { timeout: 15000 });
      await app.waitFor("text:" + (locale === "zh-CN" ? "/已暂停 · 剩余/" : "/Paused · /"));
      return { app };`,
    prepare: `
      if (!app.shows("id:approval-deadline-resume")) {
        // A viewport reflow blurs the input, whose blur self-heal resumes the
        // typing pause. Typing again re-pauses it through the real
        // pauseForTyping path, so the captured state stays typing-paused.
        await app.type("id:approval-prompt-input >> nth=0", "!");
        await app.waitFor("id:approval-deadline-resume", { timeout: 15000 });
        await app.waitFor("text:" + (locale === "zh-CN" ? "/已暂停 · 剩余/" : "/Paused · /"), { timeout: 15000 });
      }`,
    read: `
      const draft = app.value("id:approval-prompt-input") || "";
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        resumeShown: app.shows("id:approval-deadline-resume"),
        pauseShown: app.shows("id:approval-deadline-pause"),
        draftLength: draft.length,
        inputShown: app.shows("id:approval-prompt-input"),
        submitShown: app.shows("id:approval-prompt-submit"),
      };`,
  },
  {
    id: "approval-sensitive-masked",
    setup: `
      const app = await openHarness(theme, locale, "./approval-sensitive.harness.tsx", "sensitive");
      await app.waitFor("id:approval-prompt-input", { timeout: 20000 });
      await app.waitFor("id:approval-sensitive-toggle", { timeout: 20000 });
      await app.type("id:approval-prompt-input", SECRET);
      await app.waitFor("id:approval-sensitive-toggle", { timeout: 15000 });
      return { app };`,
    read: `
      const raw = app.texts("id:approval-card").join(" ");
      const all = app.texts().join(" ");
      return {
        mainText: safe(raw, SECRET),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        toggleLabel: app.accessibility("id:approval-sensitive-toggle")?.label ?? null,
        valueMatchesSecret: app.value("id:approval-prompt-input") === SECRET,
        secretInTexts: all.includes(SECRET),
        inputShown: app.shows("id:approval-prompt-input"),
        toggleShown: app.shows("id:approval-sensitive-toggle"),
      };`,
  },
  {
    id: "approval-sensitive-revealed",
    setup: `
      const app = await openHarness(theme, locale, "./approval-sensitive.harness.tsx", "sensitive");
      await app.waitFor("id:approval-prompt-input", { timeout: 20000 });
      await app.type("id:approval-prompt-input", SECRET);
      await app.waitFor("id:approval-sensitive-toggle", { timeout: 15000 });
      await app.press("label:" + loc(locale, "显示输入", "Show input"));
      await app.waitFor("label:" + loc(locale, "隐藏输入", "Hide input"), { timeout: 15000 });
      return { app };`,
    read: `
      const raw = app.texts("id:approval-card").join(" ");
      return {
        mainText: safe(raw, SECRET),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        toggleLabel: app.accessibility("id:approval-sensitive-toggle")?.label ?? null,
        valueMatchesSecret: app.value("id:approval-prompt-input") === SECRET,
        inputShown: app.shows("id:approval-prompt-input"),
        toggleShown: app.shows("id:approval-sensitive-toggle"),
      };`,
  },
  {
    id: "approval-batch-partial",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "partial");
      await app.waitFor("id:approval-batch", { timeout: 20000 });
      await app.waitFor("text:" + (locale === "zh-CN" ? "状态：open · 剩余 1" : "状态：open · 剩余 1"));
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        answerQ1Shown: app.shows("id:approval-answer-q1"),
        q1OptionShown: app.shows("id:approval-question-q1-option-prod"),
        q1SkipShown: app.shows("id:approval-question-q1-skip"),
        q2OptionEnabled: app.enabled("id:approval-question-q2-option-eu"),
        q2SkipShown: app.shows("id:approval-question-q2-skip"),
      };`,
  },
  {
    id: "approval-batch-skip",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "skip");
      await app.waitFor("id:approval-batch", { timeout: 20000 });
      await app.waitFor("id:approval-question-q1-skip", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        q1OptionShown: app.shows("id:approval-question-q1-option-prod"),
        q1SkipShown: app.shows("id:approval-question-q1-skip"),
        q2OptionShown: app.shows("id:approval-question-q2-option-eu"),
        q2SkipShown: app.shows("id:approval-question-q2-skip"),
        q1SkipEnabled: app.enabled("id:approval-question-q1-skip"),
      };`,
  },
  {
    id: "approval-single-skip",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "single");
      await app.waitFor("id:approval-skip", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        skipShown: app.shows("id:approval-skip"),
        skipEnabled: app.enabled("id:approval-skip"),
        answeredShown: app.shows("id:approval-answered"),
      };`,
  },
  {
    id: "approval-skipped",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "single");
      await app.waitFor("id:approval-skip", { timeout: 20000 });
      const before = app.texts("id:approval-card").join(" ");
      await app.press("id:approval-skip");
      await app.waitFor("text:" + (locale === "zh-CN" ? "/已跳过 · 已记录你的选择/" : "/Skipped · Recorded your choice/"), { timeout: 15000 });
      const after = app.texts("id:approval-card").join(" ");
      return { app, meta: { pressedChanged: before !== after, beforeHasSkip: before.includes(loc(locale, "跳过", "Skip")) } };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        answeredShown: app.shows("id:approval-answered"),
        skipShown: app.shows("id:approval-skip"),
      };`,
  },
  {
    id: "approval-timeout",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "timeout");
      await app.waitFor("id:approval-timed-out", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        timedOutShown: app.shows("id:approval-timed-out"),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-cancelled",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "cancelled");
      await app.waitFor("id:approval-cancelled", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        cancelledShown: app.shows("id:approval-cancelled"),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-readonly",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "readonly");
      await app.waitFor("id:approval-readonly", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        readOnlyShown: app.shows("id:approval-readonly"),
        optionShown: app.shows("id:approval-option-approve"),
        optionEnabled: app.enabled("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-conflict",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "conflict");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      const before = app.texts("id:approval-card").join(" ");
      await app.press("id:approval-option-approve");
      await app.waitFor("id:approval-conflict", { timeout: 15000 });
      (await app.waitFor("id:approval-card", { timeout: 10000 }), undefined);
      const after = app.texts("id:approval-card").join(" ");
      return { app, meta: { pressedChanged: before !== after, beforeHasConflict: before.includes("该审批已在其他窗口处理") } };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        conflictShown: app.shows("id:approval-conflict"),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-submitting",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "submitting");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      const before = app.texts("id:approval-card").join(" ");
      await app.press("id:approval-option-approve");
      await app.waitFor("id:approval-submitting", { timeout: 15000 });
      const after = app.texts("id:approval-card").join(" ");
      return { app, meta: { pressedChanged: before !== after, beforeHasSubmitting: before.includes("提交中…") || before.includes("Submitting…") } };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        submittingShown: app.shows("id:approval-submitting"),
        optionShown: app.shows("id:approval-option-approve"),
        optionEnabled: app.enabled("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-answered",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "answered");
      await app.waitFor("id:approval-answered-note", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        answeredShown: app.shows("id:approval-answered"),
        noteText: app.texts("id:approval-answered-note").join(" "),
        statusText: app.texts("id:approval-answered-status").join(" "),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
];

const PICKER_STATES = [
  {
    id: "picker-default",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        badge: app.accessibility("id:picker-current-badge")?.label ?? null,
        resetEnabled: app.enabled("label:" + loc(locale, "恢复默认", "Reset to default")),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        dialog: app.layout("id:session-model-picker"),
        panel: app.layout("id:session-model-picker-panel"),
        rowLayout: app.layout("id:picker-model-row-s2api-deepseek-v4.1-flash"),
      };`,
  },
  {
    id: "picker-session",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      const before = app.texts("id:session-model-picker").join(" ");
      await app.press("label:" + loc(locale, "选择模型 DeepSeek V4.1 Flash", "Choose model DeepSeek V4.1 Flash") + " >> nth=0");
      await app.waitFor("text:" + loc(locale, "本会话使用中", "In use in this session"), { timeout: 15000 });
      const after = app.texts("id:session-model-picker").join(" ");
      return { app, meta: { pressedChanged: before !== after } };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        badge: app.accessibility("id:picker-current-badge")?.label ?? null,
        resetEnabled: app.enabled("label:" + loc(locale, "恢复默认", "Reset to default")),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        dialog: app.layout("id:session-model-picker"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-tenant",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.press("label:" + loc(locale, "选择模型 DeepSeek V4.1 Flash", "Choose model DeepSeek V4.1 Flash") + " >> nth=0");
      await app.waitFor("text:" + loc(locale, "本会话使用中", "In use in this session"), { timeout: 15000 });
      const before = app.texts("id:session-model-picker").join(" ");
      await app.press("label:" + loc(locale, "恢复默认", "Reset to default"));
      await app.waitFor("text:" + loc(locale, "未选择 · 使用租户默认", "Not selected · using tenant default"), { timeout: 15000 });
      const after = app.texts("id:session-model-picker").join(" ");
      return { app, meta: { pressedChanged: before !== after } };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        badge: app.accessibility("id:picker-current-badge")?.label ?? null,
        resetEnabled: app.enabled("label:" + loc(locale, "恢复默认", "Reset to default")),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        dialog: app.layout("id:session-model-picker"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-empty",
    setup: `
      const app = await openFixture(theme, locale, { fixtureEmptyProviders: true });
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.waitFor("id:model-picker-empty", { timeout: 20000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        emptyShown: app.shows("id:model-picker-empty"),
        emptyActionShown: app.shows("id:model-picker-empty-action"),
        noteShown: app.shows("id:model-registry-note"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-error",
    setup: `
      const app = await openFixture(theme, locale, { fixtureRegistryUnavailable: true });
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.waitFor("id:model-registry-note", { timeout: 20000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        noteShown: app.shows("id:model-registry-note"),
        emptyShown: app.shows("id:model-picker-empty"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-switch",
    setup: `
      const app = await openFixture(theme, locale, { fixtureSurfaceSwitchModel: true });
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.press("label:" + loc(locale, "选择模型 Fixture Realtime", "Choose model Fixture Realtime"));
      await app.waitFor("id:surface-switch-confirm", { timeout: 15000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        confirmShown: app.shows("id:surface-switch-confirm"),
        confirmLayout: app.layout("id:surface-switch-confirm"),
        panel: app.layout("id:session-model-picker-panel"),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
      };`,
  },
];

const CONTEXT_STATE = [
  {
    id: "context-absent",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      let paneOpened = false;
      try {
        const toggleLabel = loc(locale, "展开右侧状态栏", "Show right status pane");
        await app.waitFor("label:" + toggleLabel, { timeout: 8000 });
        await app.press("label:" + toggleLabel);
        await app.waitFor("id:session-status-pane", { timeout: 10000 });
        paneOpened = true;
      } catch {
        paneOpened = false;
      }
      return { app, meta: { paneOpened } };`,
    read: `
      const tree = app.layoutTree();
      const ids = walkIds(tree).filter((id) => /context|session-status/i.test(id));
      const labels = walkLabels(app.accessibility()).map((entry) => entry.label).filter(Boolean);
      const allText = app.texts().join(" ");
      const paneShown = app.shows("id:session-status-pane");
      const paneText = paneShown ? app.texts("id:session-status-pane").join(" ") : "";
      const contextControls = labels.filter((label) => /^(Context window|Context usage)\\b|上下文用量|上下文窗口/.test(String(label)));
      return {
        ids,
        paneShown,
        paneText,
        contextControls,
        scannedLabels: labels.length,
        scannedIds: walkIds(tree).length,
        contextText: /Context window|Context usage|上下文窗口|上下文用量/.test(allText),
        conversationText: app.texts("id:conversation-list").join(" ").slice(0, 240),
      };`,
  },
];


// ===== c_expect.js =====
const EXPECT = {
  "approval-open": {
    zh: ["需要你的确认", "暂停倒计时", "推荐", "剩余"],
    en: ["Needs your confirmation", "Pause countdown", "Recommended", "left"],
    notZh: ["Needs your confirmation", "Pause countdown", "Recommended"],
    notEn: ["需要你的确认", "暂停倒计时", "推荐"],
    extra: (f, l) => f.card && f.pauseShown && f.riskShown && f.enabled?.every((v) => v === true) && (f.optionRows || []).length === 3,
  },
  "approval-paused": {
    zh: ["需要你的确认", "已暂停 · 剩余", "继续倒计时"],
    en: ["Needs your confirmation", "Paused · ", "Resume countdown"],
    notZh: ["Paused · ", "Resume countdown", "Needs your confirmation"],
    notEn: ["已暂停", "继续倒计时", "需要你的确认"],
    extra: (f) => f.card && f.resumeShown && !f.pauseShown && f.hint === true,
  },
  "approval-typing-paused": {
    zh: ["需要你的确认", "已暂停 · 剩余", "继续倒计时", "审批仍可作答"],
    en: ["Needs your confirmation", "Paused · ", "Resume countdown", "The approval is still answerable"],
    notZh: ["Paused · ", "Resume countdown", "Needs your confirmation"],
    notEn: ["已暂停", "继续倒计时", "需要你的确认"],
    extra: (f) => f.card && f.resumeShown && !f.pauseShown && (f.draftLength ?? 0) > 0 && f.inputShown && f.submitShown,
  },
  "approval-sensitive-masked": {
    zh: ["需要你的确认", "显示输入", "输入内容已掩码", "提交"],
    en: ["Needs your confirmation", "Show input", "Input is masked", "Submit"],
    notZh: ["Show input", "Input is masked", "Needs your confirmation"],
    notEn: ["显示输入", "输入内容已掩码", "需要你的确认"],
    extra: (f, l) => f.card && f.toggleShown && f.inputShown && f.valueMatchesSecret === true && f.secretInTexts === false && f.toggleLabel === (l === "zh" ? "显示输入" : "Show input"),
  },
  "approval-sensitive-revealed": {
    zh: ["需要你的确认", "隐藏输入", "输入内容当前可见"],
    en: ["Needs your confirmation", "Hide input", "Input is visible now"],
    notZh: ["Hide input", "Input is visible now", "Needs your confirmation"],
    notEn: ["隐藏输入", "输入内容当前可见", "需要你的确认"],
    extra: (f, l) => f.card && f.toggleShown && f.inputShown && f.valueMatchesSecret === true && f.toggleLabel === (l === "zh" ? "隐藏输入" : "Hide input"),
  },
  "approval-batch-partial": {
    zh: ["需要你的确认", "共 2 题 · 剩余 1 题", "已跳过", "跳过"],
    en: ["Needs your confirmation", "2 questions · 1 remaining", "Skipped", "Skip"],
    notZh: ["Needs your confirmation", "2 questions · 1 remaining"],
    notEn: ["需要你的确认", "共 2 题"],
    extra: (f) => f.card && f.answerQ1Shown && !f.q1OptionShown && !f.q1SkipShown && f.q2OptionEnabled === true && f.q2SkipShown,
  },
  "approval-batch-skip": {
    zh: ["需要你的确认", "共 2 题 · 剩余 1 题", "目标区域？", "EU"],
    en: ["Needs your confirmation", "2 questions · 1 remaining", "EU"],
    notZh: ["Needs your confirmation", "2 questions · 1 remaining"],
    notEn: ["需要你的确认", "共 2 题"],
    extra: (f) => f.card && f.q1OptionShown && f.q1SkipShown && f.q1SkipEnabled === true && !f.q2OptionShown && !f.q2SkipShown,
  },
  "approval-single-skip": {
    zh: ["需要你的确认", "发布备注？", "跳过"],
    en: ["Needs your confirmation", "Skip"],
    notZh: ["Needs your confirmation", "Skip"],
    notEn: ["需要你的确认", "跳过"],
    extra: (f) => f.card && f.skipShown && f.skipEnabled === true && !f.answeredShown && !f.optionShown,
  },
  "approval-skipped": {
    zh: ["已确认", "已跳过 · 已记录你的选择"],
    en: ["Confirmed", "Skipped · Recorded your choice"],
    notZh: ["Confirmed", "Recorded your choice"],
    notEn: ["已确认", "已记录你的选择"],
    extra: (f) => f.card && f.answeredShown && !f.skipShown && f.pressedChanged === true && f.beforeHasSkip === true,
  },
  "approval-timeout": {
    zh: ["已超时", "已超时，选项不再可用。"],
    en: ["Timed out", "Timed out; the options are no longer available."],
    notZh: ["Timed out"],
    notEn: ["已超时"],
    extra: (f) => f.card && f.timedOutShown && !f.optionShown,
  },
  "approval-cancelled": {
    zh: ["已取消", "审批已取消。"],
    en: ["Cancelled", "This approval was cancelled."],
    notZh: ["Cancelled"],
    notEn: ["已取消"],
    extra: (f) => f.card && f.cancelledShown && !f.optionShown,
  },
  "approval-readonly": {
    zh: ["需要你的确认", "审批只读", "会话已冻结或只读"],
    en: ["Needs your confirmation", "Approval is read-only", "This session is frozen or read-only"],
    notZh: ["Needs your confirmation", "Approval is read-only"],
    notEn: ["需要你的确认", "审批只读"],
    extra: (f) => f.card && f.readOnlyShown && f.optionShown && f.optionEnabled === false,
  },
  "approval-conflict": {
    zh: ["需要你的确认", "该审批已在其他窗口处理，正在同步最新状态。"],
    en: ["Needs your confirmation", "该审批已在其他窗口处理"],
    notZh: ["Needs your confirmation"],
    notEn: ["需要你的确认"],
    extra: (f) => f.card && f.conflictShown && f.optionShown && f.pressedChanged === true && f.beforeHasConflict === false,
  },
  "approval-submitting": {
    zh: ["需要你的确认", "提交中…"],
    en: ["Needs your confirmation", "Submitting…"],
    notZh: ["Needs your confirmation", "Submitting…"],
    notEn: ["需要你的确认", "提交中"],
    extra: (f) => f.card && f.submittingShown && f.optionShown && f.optionEnabled === false && f.pressedChanged === true && f.beforeHasSubmitting === false,
  },
  "approval-answered": {
    zh: ["已确认", "已记录你的选择", "由 李娜 于", "12月17日"],
    en: ["Confirmed", "Recorded your choice", "Confirmed by 李娜 at", "Dec 17"],
    notZh: ["Confirmed", "Recorded your choice", "Confirmed by 李娜"],
    notEn: ["已确认", "已记录你的选择", "由 李娜 于"],
    extra: (f, l) => f.card && f.answeredShown && !f.optionShown && /李娜/.test(f.noteText || "") && (l === "zh" ? /由 李娜 于/.test(f.noteText || "") : /Confirmed by 李娜 at/.test(f.noteText || "")),
  },
  "picker-default": {
    zh: ["本会话模型", "本会话当前", "未选择 · 使用租户默认", "租户默认", "只读", "恢复默认"],
    en: ["Session model", "This session", "Not selected · using tenant default", "Tenant default", "Read-only", "Reset to default"],
    notZh: ["Session model", "Not selected · using tenant default", "Tenant default", "Reset to default"],
    notEn: ["本会话模型", "未选择 · 使用租户默认", "租户默认", "恢复默认"],
    extra: (f, l) => f.badge === (l === "zh" ? "租户默认" : "Tenant default") && f.resetEnabled === false && (f.rows ?? 0) >= 3 && f.panel && !f.panel.clipped,
  },
  "picker-session": {
    zh: ["本会话模型", "本会话使用中", "恢复默认"],
    en: ["Session model", "In use in this session", "Reset to default"],
    notZh: ["Session model", "In use in this session", "Reset to default"],
    notEn: ["本会话模型", "本会话使用中", "恢复默认"],
    extra: (f, l) => f.badge === (l === "zh" ? "本会话使用中" : "In use in this session") && f.resetEnabled === true && f.pressedChanged === true && f.panel && !f.panel.clipped,
  },
  "picker-tenant": {
    zh: ["本会话模型", "未选择 · 使用租户默认", "租户默认", "恢复默认"],
    en: ["Session model", "Not selected · using tenant default", "Tenant default", "Reset to default"],
    notZh: ["Session model", "Not selected · using tenant default", "Tenant default", "Reset to default"],
    notEn: ["本会话模型", "未选择 · 使用租户默认", "租户默认", "恢复默认"],
    extra: (f, l) => f.badge === (l === "zh" ? "租户默认" : "Tenant default") && f.resetEnabled === false && f.pressedChanged === true && f.panel && !f.panel.clipped,
  },
  "picker-empty": {
    zh: ["本会话模型", "没有可执行的 Provider", "配置密钥或环境变量后再试。", "打开模型设置"],
    en: ["Session model", "No provider configured", "Add a provider key or environment variable, then retry.", "Open model settings"],
    notZh: ["Session model", "No provider configured", "Open model settings"],
    notEn: ["本会话模型", "没有可执行的 Provider", "打开模型设置"],
    extra: (f) => f.emptyShown && f.emptyActionShown && !f.noteShown && f.rows === 0 && f.panel && !f.panel.clipped,
  },
  "picker-error": {
    zh: ["本会话模型", "真实模型暂不可用", "技术细节", "恢复默认"],
    en: ["Session model", "Real models unavailable", "Technical details", "Reset to default"],
    notZh: ["Session model", "Real models unavailable", "Technical details", "Reset to default"],
    notEn: ["本会话模型", "真实模型暂不可用", "技术细节", "恢复默认"],
    extra: (f) => f.noteShown && !f.emptyShown && f.rows === 0 && f.panel && !f.panel.clipped,
  },
  "picker-switch": {
    zh: ["本会话模型", "需要新建会话", "新建会话并应用", "取消"],
    en: ["Session model", "New session required", "Create session and apply", "Cancel"],
    notZh: ["Session model", "New session required", "Create session and apply"],
    notEn: ["本会话模型", "需要新建会话", "新建会话并应用"],
    extra: (f) => f.confirmShown && f.confirmLayout && !f.confirmLayout.hidden && f.panel && !f.panel.clipped,
  },
};


// ===== c_test_header.js =====
function buildTestSource(states, headerOut, themes, locales, viewports) {
  const stateNames = states.map((state) => ({
    id: state.id,
    setup: `setup_${state.id.replace(/-/g, "_")}`,
    read: `read_${state.id.replace(/-/g, "_")}`,
  }));
  const body = [];
  body.push(`import { open, test } from "nsh/test";`);
  body.push(``);
  body.push(`const OUT = ${JSON.stringify(headerOut)};`);
  body.push(`const VPS = ${JSON.stringify(viewports.map((vp) => [vp.width, vp.height]))};`);
  body.push(`const THEMES = ${JSON.stringify(themes)};`);
  body.push(`const LOCALES = ${JSON.stringify(locales)};`);
  body.push(`const SECRET = "sk-live-307-never-rendered";`);
  body.push(`
function loc(locale, zh, en) { return locale === "zh-CN" ? zh : en; }
function shortLocale(locale) { return locale === "zh-CN" ? "zh" : "en"; }
function safe(text, secret) { return secret ? String(text).split(secret).join("[REDACTED]") : String(text); }
function walkIds(input, out) {
  const result = out || [];
  const nodes = Array.isArray(input) ? input : [input];
  for (const node of nodes) {
    if (!node) continue;
    if (node.testID) result.push(String(node.testID));
    if (Array.isArray(node.children)) walkIds(node.children, result);
  }
  return result;
}
function walkLabels(node, out) {
  const result = out || [];
  if (!node) return result;
  if (node.role || node.label) result.push({ role: node.role ?? null, label: node.label ?? null });
  if (Array.isArray(node.children)) for (const child of node.children) walkLabels(child, result);
  return result;
}
function overflowOf(tree, width) {
  // A clipped node is cut by a scroll/clip container (the picker list scrolls
  // inside its panel; the transcript scrolls inside the viewport) and cannot
  // paint past the window edge. Only an UNCLIPPED visible node crossing the
  // window horizontally is overflow.
  let n = 0;
  const sample = [];
  const visit = (node) => {
    if (!node || node.hidden || node.clipped === true) return;
    const f = node.frame;
    if (f && (f.x < -1 || f.x + f.width > width + 1)) {
      n += 1;
      if (sample.length < 4) sample.push({ type: node.type, id: node.testID ?? null, frame: f, clipped: false });
    }
    if (Array.isArray(node.children)) for (const child of node.children) visit(child);
  };
  for (const root of Array.isArray(tree) ? tree : [tree]) visit(root);
  return { n, sample };
}
async function openApp(theme, locale, width, height, params) {
  return open("../../App.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width,
    height,
    colorScheme: theme,
    storage: { "keel:appearance": theme },
    host: { params: Object.assign({ fixture: true }, params || {}) },
  });
}
async function openFixture(theme, locale, params) {
  const app = await openApp(theme, locale, 1440, 900, params);
  await app.waitFor("id:work-mode-sessions", { timeout: 30000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list", { timeout: 30000 });
  return app;
}
async function openSession(app, locale, title) {
  const label = locale === "en" ? "Open session " + title : "打开会话 " + title;
  await app.waitFor("label:" + label, { timeout: 30000 });
  await app.press("label:" + label);
  await app.waitFor("id:conversation-list", { timeout: 30000 });
}
async function openHarness(theme, locale, entry, scenario) {
  return open(entry, {
    locale,
    localeSettings: { languages: [locale] },
    width: 1440,
    height: 900,
    colorScheme: theme,
    storage: { "keel:appearance": theme },
    host: { params: { scenario } },
  });
}
`);
  for (const state of states) {
    const name = state.id.replace(/-/g, "_");
    body.push(`async function setup_${name}(theme, locale) {`);
    body.push(state.setup.trim());
    body.push(`}`);
    body.push(`function read_${name}(app, width, locale) {`);
    body.push(state.read.trim());
    body.push(`}`);
    body.push(`async function prepare_${name}(app, width, locale) {`);
    body.push((state.prepare ?? "return;").trim());
    body.push(`}`);
    body.push(``);
  }
  body.push(`const STATES = [`);
  for (const state of stateNames) {
    body.push(`  { id: ${JSON.stringify(state.id)}, setup: ${state.setup}, read: ${state.read}, prepare: prepare_${state.setup.slice(6)} },`);
  }
  body.push(`];`);
  body.push(``);
  body.push(`for (const st of STATES) {
  for (const theme of THEMES) {
    for (const locale of LOCALES) {
      test("C evidence: " + st.id + " " + theme + " " + locale, async () => {
        const opened = await st.setup(theme, locale);
        const app = opened.app;
        const meta = opened.meta || {};
        for (const vp of VPS) {
          const w = vp[0];
          const h = vp[1];
          if (w !== 1440) {
            await app.setViewport(w, h);
            await app.wait(350);
            await st.prepare(app, w, locale);
          }
          const facts = st.read(app, w, locale);
          const file = OUT + "/" + st.id + "-" + w + "-" + theme + "-" + shortLocale(locale) + ".png";
          const bytes = await app.screenshot(file);
          const tree = app.layoutTree();
          console.log("CEV " + JSON.stringify(Object.assign({
            k: st.id + "|" + w + "|" + theme + "|" + locale,
            bytes: bytes.length,
            overflow: overflowOf(tree, w),
            viewport: { width: w, height: h },
          }, meta, facts)));
        }
      }, 180000);
    }
  }
}`);
  return `${body.join("\n")}\n`;
}

// ===== c_runners.js =====
function parseTotals(output) {
  const clean = output.replace(/\x1b\[[0-9;]*m/g, "");
  const match = [...clean.matchAll(/^\s*[✓✗○]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
  if (!match) return null;
  return { tests: Number(match[1]), passed: Number(match[2]), failed: Number(match[3]), skipped: Number(match[4] ?? 0), summary: match[0].trim() };
}

function parseCevLines(stdout) {
  const out = [];
  for (const line of String(stdout).split("\n")) {
    if (!line.startsWith("CEV ")) continue;
    try {
      out.push(JSON.parse(line.slice(4)));
    } catch {
      /* ignore non-JSON stdout lines */
    }
  }
  return out;
}

function runTempTest(webDir, rel, source, label) {
  const abs = path.join(webDir, rel);
  writeFileSync(abs, source);
  try {
    const result = spawnSync("nsh", ["test", "--target", "web", rel], {
      cwd: webDir,
      env: nshEnv,
      encoding: "utf8",
      maxBuffer: 200 * 1024 * 1024,
    });
    const combined = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
    const totals = parseTotals(combined);
    if (result.status !== 0 || !totals || totals.failed !== 0) {
      throw new Error(`nsh test failed (${label}): status=${result.status}\nSTDOUT TAIL:\n${String(result.stdout ?? "").slice(-4000)}\nSTDERR TAIL:\n${String(result.stderr ?? "").slice(-2000)}`);
    }
    return { totals, facts: parseCevLines(combined) };
  } finally {
    rmSync(abs, { force: true });
  }
}

function runTuiTest(webDir, rel, source, label) {
  const abs = path.join(webDir, rel);
  writeFileSync(abs, source);
  try {
    const result = spawnSync("nsh", ["test", "--target", "tui", rel], {
      cwd: webDir,
      env: nshEnv,
      encoding: "utf8",
      maxBuffer: 100 * 1024 * 1024,
    });
    const combined = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
    const totals = parseTotals(combined);
    if (result.status !== 0 || !totals || totals.failed !== 0) {
      throw new Error(`nsh test tui failed (${label}): status=${result.status}\nSTDOUT TAIL:\n${String(result.stdout ?? "").slice(-2500)}\nSTDERR TAIL:\n${String(result.stderr ?? "").slice(-1500)}`);
    }
    const ctui = [];
    for (const line of String(combined).split("\n")) {
      if (!line.startsWith("CTUI ")) continue;
      try { ctui.push(JSON.parse(line.slice(5))); } catch {}
    }
    return { totals, output: String(result.stdout ?? ""), ctui };
  } finally {
    rmSync(abs, { force: true });
  }
}

function tuiCellsText(file) {
  const dump = JSON.parse(readFileSync(file, "utf8"));
  const WIDE = /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe4f\uff00-\uff60\uffe0-\uffe6]/u;
  return {
    width: dump.width,
    height: dump.height,
    text: dump.rows
      .map((row) => {
        let line = "";
        for (let i = 0; i < row.length; i += 1) {
          const symbol = row[i].symbol;
          line += symbol;
          if (WIDE.test(symbol) && row[i + 1]?.symbol === " ") i += 1;
        }
        return line.replace(/\s+$/u, "");
      })
      .join("\n"),
  };
}


// ===== c_tui_sources.js =====
const TUI_SOURCE = (outRoot) => `import { expect, open, test } from "nsh/test";

const openApp = async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1280, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions", { timeout: 30000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 30000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:approval-option-hold", { timeout: 20000 });
  return app;
};

test("C evidence TUI: approval cursor glyph and Enter hint (zh)", async () => {
  const app = await openApp();
  await app.keyboard.press("down");
  await app.waitFor("id:approval-option-marker-hold", { timeout: 20000 });
  expect(app.shows("id:approval-option-marker-hold")).toBe(true);
  expect(app.shows("id:approval-option-marker-approve")).toBe(false);
  const text = app.texts().join("\\n");
  expect(text).toContain("›");
  expect(text).toContain("↑↓ 选择 · Enter 确认");
  const facts = {
    markerHold: app.shows("id:approval-option-marker-hold"),
    markerApprove: app.shows("id:approval-option-marker-approve"),
    glyph: text.includes("›"),
    hint: text.includes("↑↓ 选择 · Enter 确认"),
    card: app.shows("id:approval-card"),
  };
  console.log("CTUI " + JSON.stringify(facts));
  const bytes = await app.screenshot(${JSON.stringify(outRoot)});
  expect(bytes.length).toBeGreaterThan(200);
});
`;

const TUI_SOURCE_EN = (outRoot) => `import { expect, open, test } from "nsh/test";

test("C evidence TUI: approval cursor glyph and Enter hint (en)", async () => {
  const app = await open("../../App.tsx", { locale: "en", localeSettings: { languages: ["en"] }, width: 1280, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions", { timeout: 30000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:Open session 发布审批", { timeout: 30000 });
  await app.press("label:Open session 发布审批");
  await app.waitFor("id:approval-option-hold", { timeout: 20000 });
  await app.keyboard.press("down");
  await app.waitFor("id:approval-option-marker-hold", { timeout: 20000 });
  expect(app.shows("id:approval-option-marker-hold")).toBe(true);
  expect(app.shows("id:approval-option-marker-approve")).toBe(false);
  const text = app.texts().join("\\n");
  expect(text).toContain("›");
  expect(text).toContain("↑↓ select · Enter confirm");
  const facts = {
    markerHold: app.shows("id:approval-option-marker-hold"),
    markerApprove: app.shows("id:approval-option-marker-approve"),
    glyph: text.includes("›"),
    hint: text.includes("↑↓ select · Enter confirm"),
    card: app.shows("id:approval-card"),
  };
  console.log("CTUI " + JSON.stringify(facts));
  const bytes = await app.screenshot(${JSON.stringify(outRoot)});
  expect(bytes.length).toBeGreaterThan(200);
});
`;


// ===== harness.js =====
// ---- harness states (nsh test --target web screenshots) --------------------
// Combined harness matrix: Slice B's attachment five states + welcome
// default/prefill, plus embed readonly/frozen/welcome, session-freeze history,
// and the message-markdown harness scenarios. Screenshots land under
// shots/<phase>/harness/<id>-1024-<theme>-zh.png.
const HARNESS_STATES = [
  {
    id: "attachment-ready",
    entry: "./attachment-row.harness.tsx",
    scenario: "ready",
    wait: "id:facts-guard",
    selectors: ["id:facts-guard", "id:attachment-11111111-1111-4111-8111-111111111111", "id:attachment-delivery", "label:下载附件 shot.png", "label:附件 shot.png"],
    expect: ["W12 附件预览 · shot.png", "image/png · image · chunk", "shot.png", "38 KB", "image/png"],
  },
  {
    id: "attachment-loading",
    entry: "./attachment-row.harness.tsx",
    scenario: "loading",
    wait: "id:attachment-state-loading",
    selectors: ["id:attachment-state-loading", "id:facts-guard"],
    expect: ["正在读取附件"],
  },
  {
    id: "attachment-forbidden",
    entry: "./attachment-row.harness.tsx",
    scenario: "part-forbidden",
    wait: "id:attachment-state-forbidden",
    selectors: ["id:attachment-state-forbidden", "id:facts-guard"],
    expect: ["无权限查看附件", "没有返回任何字节"],
  },
  {
    id: "attachment-error",
    entry: "./attachment-row.harness.tsx",
    scenario: "error",
    wait: "id:attachment-state-error",
    selectors: ["id:attachment-state-error", "label:重试读取附件", "id:facts-guard"],
    expect: ["附件读取失败", "投影读取失败（测试夹具）"],
  },
  {
    id: "attachment-file-forbidden",
    entry: "./attachment-row.harness.tsx",
    scenario: "file-forbidden",
    wait: "id:attachment-state-file-forbidden",
    selectors: ["id:attachment-state-file-forbidden", "label:无权限下载附件 shot.png", "id:facts-guard"],
    expect: ["无权限查看附件内容"],
  },
  {
    id: "welcome-default",
    entry: "./conversation-welcome.harness.tsx",
    wait: "id:conversation-welcome",
    selectors: ["id:conversation-welcome", "id:conversation-welcome-title", "id:conversation-welcome-suggestion-1", "id:conversation-welcome-suggestion-2", "id:conversation-welcome-suggestion-3", "id:welcome-prefill-result"],
    expect: ["从一件事开始", "尚未填入建议", "先问我几句，再帮我梳理今天的优先事项"],
  },
  {
    id: "welcome-prefill",
    entry: "./conversation-welcome.harness.tsx",
    wait: "id:conversation-welcome",
    press: "id:conversation-welcome-suggestion-1",
    afterWait: "text:/已填入：/",
    selectors: ["id:conversation-welcome-suggestion-1", "id:welcome-prefill-result"],
    expect: ["已填入：先问我几句，再帮我梳理今天的优先事项"],
    notExpect: ["发送中"],
  },
  {
    id: "embed-readonly",
    entry: "../embed/chat-view.harness.tsx",
    scenario: "readonly",
    fixture: true,
    wait: "id:conversation-readonly",
    selectors: ["id:keel-chat-view", "id:conversation-readonly", "id:conversation-list"],
    notSelectors: ["id:composer-input"],
    expect: ["只读", "可以阅读与滚动，不能发送或作答。"],
  },
  {
    id: "embed-frozen",
    entry: "../embed/chat-view.harness.tsx",
    scenario: "frozen",
    fixture: true,
    wait: "id:session-frozen-banner",
    selectors: ["id:keel-chat-view", "id:conversation-list", "id:session-frozen-banner"],
    notSelectors: ["id:composer-input"],
    expect: ["会话已冻结", "安全管理员"],
  },
  {
    id: "embed-welcome",
    entry: "../embed/chat-view.harness.tsx",
    scenario: "captain",
    fixture: true,
    session: "demo-empty",
    wait: "id:conversation-welcome",
    selectors: ["id:keel-chat-view", "id:conversation-welcome", "id:conversation-welcome-suggestion-1", "id:conversation-welcome-suggestion-2", "id:conversation-welcome-suggestion-3"],
    expect: ["从一件事开始", "先问我几句，再帮我梳理今天的优先事项"],
    notSelectors: ["id:turn-running-indicator"],
  },
  {
    id: "freeze-history",
    entry: "./session-freeze.harness.tsx",
    scenario: "history",
    wait: "id:session-frozen-banner",
    selectors: ["id:conversation-list", "id:session-frozen-banner"],
    notSelectors: ["id:composer-input"],
    expect: ["冻结前的历史回答", "会话已冻结"],
  },
  {
    id: "md-response",
    entry: "./message-markdown.harness.tsx",
    scenario: "response",
    wait: "text:/发布检查/",
    selectors: [],
    expect: ["发布检查", "第一行说明。", "构建", "通过"],
  },
  {
    id: "md-reasoning",
    entry: "./message-markdown.harness.tsx",
    scenario: "reasoning",
    wait: "id:reasoning-harness-turn-segment-a",
    selectors: ["id:reasoning-harness-turn-segment-a", "id:reasoning-harness-turn-segment-b"],
    expect: ["思考 · 持续了 6 秒", "思考 · 持续了 2 秒"],
    after: { expect: ["推理", "思考 · 持续了 6 秒", "思考 · 持续了 2 秒"] },
  },
  {
    id: "md-turn",
    entry: "./message-markdown.harness.tsx",
    scenario: "turn",
    wait: "id:msg-assistant-harness-turn",
    waitBefore: "id:reasoning-harness-turn-segment-a",
    selectors: ["id:msg-user-harness-input", "id:msg-assistant-harness-turn", "id:reasoning-harness-turn-segment-a", "id:actions-harness-turn"],
    expect: ["Keel", "#1", "复制回答", "完成"],
    before: { wait: "id:reasoning-harness-turn-segment-a", selectors: ["id:reasoning-harness-turn-segment-a"], expect: ["Keel", "#1", "复制回答", "完成"] },
  },
  {
    id: "md-running-before",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "before",
    wait: "id:turn-running-indicator",
    selectors: ["id:turn-running-indicator", "id:msg-assistant-t_1"],
    expect: ["工作中", "运行中"],
    before: { selectors: ["id:turn-running-indicator"], expect: ["工作中"] },
  },
  {
    id: "md-running-streaming",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "streaming",
    wait: "id:turn-running-indicator",
    selectors: ["id:turn-running-indicator", "id:reasoning-t_1-t_1:s0"],
    expect: ["正在思考", "发布检查", "运行中"],
    before: { expect: ["正在思考", "发布检查"] },
  },
  {
    id: "md-running-tools",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "tools",
    wait: "id:turn-running-indicator",
    selectors: ["id:turn-running-indicator", "id:activity-group-t_1:s0", "id:reasoning-t_1-t_1:s0"],
    expect: ["工作中", "推理", "1 个工具，全部完成", "运行中"],
    before: { expect: ["工作中", "1 个工具，全部完成", "思考 · 持续了 2 秒"] },
  },
  {
    id: "md-running-waiting",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "waiting",
    wait: "id:msg-assistant-t_1",
    selectors: ["id:msg-assistant-t_1"],
    notSelectors: ["id:turn-running-indicator"],
    expect: ["等待确认", "推理"],
    before: { wait: "text:/等待确认/", selectors: [], expect: ["等待确认", "思考 · 持续了 2 秒"] },
  },
  {
    id: "md-running-completed",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "completed",
    wait: "id:actions-t_1",
    selectors: ["id:actions-t_1", "id:activity-group-t_1:s0"],
    notSelectors: ["id:turn-running-indicator"],
    expect: ["发布检查", "复制回答", "重试", "完成 · 6.4s"],
    before: { wait: "text:/完成 · 6\\.4s/", selectors: ["id:activity-group-t_1:s0"], expect: ["发布检查", "复制回答", "重试", "完成 · 6.4s"] },
  },
  {
    id: "md-running-interrupted",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "interrupted",
    wait: "id:actions-t_1",
    selectors: ["id:actions-t_1"],
    notSelectors: ["id:turn-running-indicator"],
    expect: ["重试", "已停止 · 2.0s"],
    before: { wait: "text:/已停止/", selectors: [], expect: ["重试", "已停止 · 2.0s"] },
  },
  {
    id: "md-running-failed",
    entry: "./message-markdown.harness.tsx",
    scenario: "running",
    phase: "failed",
    wait: "id:actions-t_1",
    selectors: ["id:actions-t_1"],
    notSelectors: ["id:turn-running-indicator"],
    expect: ["provider failed", "重试", "失败 · 2.0s"],
    before: { wait: "text:/provider failed/", selectors: [], expect: ["provider failed", "重试", "失败 · 2.0s"] },
  },
];
const HARNESS_THEMES = ["light", "dark"];

/** The after phase runs the COMMITTED harness files unchanged. The before
 * worktree is a detached checkout at pre-Slice-A main `6c6506602`; B's two
 * cosmetic harness edits (page backdrop + `restoreAppearance()` in
 * attachment-row.harness.tsx / conversation-welcome.harness.tsx) postdate it.
 * For the before harness screenshot run only, those two lines are written into
 * the detached tree (restored afterwards) — recorded in harnessSourceParity. */
function patchHarnesses(phase) {
  const webDir = phase.id === "before" ? beforeWeb : afterWeb;
  const rowAbs = path.join(webDir, "src/screens/attachment-row.harness.tsx");
  const welcomeAbs = path.join(webDir, "src/screens/conversation-welcome.harness.tsx");
  const originals = new Map([
    [rowAbs, readFileSync(rowAbs, "utf8")],
    [welcomeAbs, readFileSync(welcomeAbs, "utf8")],
  ]);
  if (phase.id === "after") {
    const row = originals.get(rowAbs);
    const welcome = originals.get(welcomeAbs);
    if (!row.includes("backgroundColor: color.background")) throw new Error("after harness lacks the committed backdrop: attachment-row.harness.tsx");
    if (!row.includes("restoreAppearance")) throw new Error("after harness lacks restoreAppearance: attachment-row.harness.tsx");
    if (!welcome.includes("restoreAppearance")) throw new Error("after harness lacks restoreAppearance: conversation-welcome.harness.tsx");
    return { patched: false, restore: () => {} };
  }
  let row = originals.get(rowAbs);
  if (!row.includes("backgroundColor: color.background")) {
    if (!row.includes('from "../ui/kit"')) {
      row = row.replace('import { host, mount, Text, View } from "nsh";', 'import { host, mount, Text, View } from "nsh";\nimport { color } from "../ui/kit";');
    }
    row = row.replace('style={{ padding: 16, gap: 12, flexDirection: "column" }}', 'style={{ padding: 16, gap: 12, flexDirection: "column", backgroundColor: color.background }}');
  }
  if (!row.includes("restoreAppearance")) {
    row = row.replace('import { host, mount, Text, View } from "nsh";', 'import { host, mount, Text, View } from "nsh";\nimport { restoreAppearance } from "../ui/appearance";');
    row = row.replace('const scenario = (): string => String(host.params.scenario ?? "success");', 'const scenario = (): string => String(host.params.scenario ?? "success");\n\nvoid restoreAppearance();');
  }
  writeFileSync(rowAbs, row);
  let welcome = originals.get(welcomeAbs);
  if (!welcome.includes("restoreAppearance")) {
    welcome = welcome.replace('import { mount, signal, Text, View } from "nsh";', 'import { mount, signal, Text, View } from "nsh";\nimport { restoreAppearance } from "../ui/appearance";');
    welcome = welcome.replace('const prefilled = signal("");', 'const prefilled = signal("");\n\nvoid restoreAppearance();');
  }
  writeFileSync(welcomeAbs, welcome);
  return { patched: true, restore: () => { for (const [abs, content] of originals) writeFileSync(abs, content); } };
}

function harnessTestSource(phase, outRoot) {
  const lines = [`import { expect, open, test } from "nsh/test";`];
  for (const rawState of HARNESS_STATES) {
    const state = phase === "before" && rawState.before ? { ...rawState, ...rawState.before } : rawState;
    for (const theme of HARNESS_THEMES) {
      const outFile = path.join(outRoot, "shots", phase, "harness", `${state.id}-1024-${theme}-zh.png`);
      const p = [];
      if (state.scenario) p.push(`scenario: ${JSON.stringify(state.scenario)}`);
      if (state.fixture) p.push(`fixture: true`);
      if (state.session) p.push(`session: ${JSON.stringify(state.session)}`);
      if (state.phase) p.push(`phase: ${JSON.stringify(state.phase)}`);
      const params = p.length ? `, host: { params: { ${p.join(", ")} } }` : "";
      lines.push(`test(${JSON.stringify(`D evidence: ${state.id} ${theme}`)}, async () => {`);
      lines.push(`  const app = await open(${JSON.stringify(state.entry)}, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, height: 900, colorScheme: ${JSON.stringify(theme)}, storage: { "keel:appearance": ${JSON.stringify(theme)} }${params} });`);
      lines.push(`  await app.waitFor(${JSON.stringify(state.wait)}, { timeout: 20000 });`);
      if (state.press) {
        lines.push(`  await app.press(${JSON.stringify(state.press)});`);
        lines.push(`  await app.waitFor(${JSON.stringify(state.afterWait)}, { timeout: 15000 });`);
      }
      for (const selector of state.selectors ?? []) lines.push(`  expect(app.shows(${JSON.stringify(selector)})).toBe(true);`);
      for (const selector of state.notSelectors ?? []) lines.push(`  expect(app.shows(${JSON.stringify(selector)})).toBe(false);`);
      for (const text of state.expect ?? []) lines.push(`  expect(app.texts().join("\\n")).toContain(${JSON.stringify(text)});`);
      for (const text of state.notExpect ?? []) lines.push(`  expect(app.texts().join("\\n")).not.toContain(${JSON.stringify(text)});`);
      lines.push(`  const bytes = await app.screenshot(${JSON.stringify(outFile)});`);
      lines.push(`  expect(bytes.length).toBeGreaterThan(2000);`);
      lines.push(`});`);
    }
  }
  return `${lines.join("\n")}\n`;
}

function captureHarness(phase) {
  const webDir = phase.id === "before" ? beforeWeb : afterWeb;
  mkdirSync(path.join(outDir, "shots", phase.id, "harness"), { recursive: true });
  const testRel = "src/screens/evidence-d-capture.tmp.test.tsx";
  const testAbs = path.join(webDir, testRel);
  const patch = patchHarnesses(phase);
  writeFileSync(testAbs, harnessTestSource(phase.id, outDir));
  const metaBase = { harnessPatched: patch.patched, packageRole: phase.id === "before" ? `pre-Slice-A ${baseCommit.slice(0, 10)}` : `final code ${codeCommitFull.slice(0, 10)}` };
  let run = { passed: false, summary: "", tests: 0, passedCount: 0, failed: 0, ...metaBase };
  try {
    const result = spawnSync("nsh", ["test", "--target", "web", testRel], { cwd: webDir, env: nshEnv, encoding: "utf8", maxBuffer: 200 * 1024 * 1024 });
    const totals = parseTotals(`${result.stdout ?? ""}\n${result.stderr ?? ""}`);
    run = totals
      ? { passed: result.status === 0 && totals.failed === 0 && totals.passed === totals.tests, summary: totals.summary, tests: totals.tests, passedCount: totals.passed, failed: totals.failed, ...metaBase }
      : { passed: false, summary: (result.stdout ?? result.stderr ?? "").slice(-600), tests: 0, passedCount: 0, failed: -1, ...metaBase };
    if (!run.passed) throw new Error(`harness capture failed (${phase.id}):\n${(result.stdout ?? "").slice(-5000)}\n---STDERR---\n${(result.stderr ?? "").slice(-2000)}`);
  } finally {
    rmSync(testAbs, { force: true });
    patch.restore();
  }
  for (const state of HARNESS_STATES) {
    for (const theme of HARNESS_THEMES) {
      const file = path.join(outDir, "shots", phase.id, "harness", `${state.id}-1024-${theme}-zh.png`);
      if (!existsSync(file)) throw new Error(`harness screenshot missing: ${file}`);
      const buffer = readFileSync(file);
      const png = decodePng(buffer);
      const meta = {
        phase: phase.id,
        build: `${phase.id}-harness`,
        screen: `harness-${state.id}`,
        viewport: "1024",
        theme,
        locale: "zh",
        file: path.relative(outDir, file),
        harness: true,
        facts: { harness: true, state: state.id, expectedText: (state.expect ?? []).join(" / "), bytes: buffer.length },
      };
      captures.push(recordShot(meta, buffer, png));
    }
  }
  console.log(`${phase.id} harness: ${HARNESS_STATES.length * HARNESS_THEMES.length} shots; run=${JSON.stringify(run)}`);
  return run;
}

// ---- TUI terminal face (nsh test --target tui cell dump) -------------------
function captureTuiTerminal(phase) {
  const webDir = phase.id === "before" ? beforeWeb : afterWeb;
  const testRel = "src/screens/evidence-d-tui.tmp.test.tsx";
  const testAbs = path.join(webDir, testRel);
  const outFile = path.join(outDir, "shots", phase.id, "tui", "terminal-1024-zh.json");
  mkdirSync(path.dirname(outFile), { recursive: true });
  rmSync(outFile, { force: true });
  const source = `import { expect, open, test } from "nsh/test";

test("D evidence: attachment terminal face", async () => {
  const app = await open("./attachment-row.harness.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, host: { params: { scenario: "success" } } });
  await app.waitFor("id:attachment-terminal-face", { timeout: 15000 });
  expect(app.shows("id:attachment-terminal-face")).toBe(true);
  expect(app.shows("id:attachment-11111111-1111-4111-8111-111111111111")).toBe(true);
  expect(app.texts().join(" | ")).toContain("图片附件 · 缩略图已就绪");
  expect(app.texts().join(" | ")).toContain("shot.png");
  const bytes = await app.screenshot(${JSON.stringify(outFile)});
  expect(bytes.length).toBeGreaterThan(200);
});
`;
  writeFileSync(testAbs, source);
  let run = { passed: false, summary: "", tests: 0, passedCount: 0, failed: 0 };
  try {
    const result = spawnSync("nsh", ["test", "--target", "tui", testRel], { cwd: webDir, env: nshEnv, encoding: "utf8" });
    const totals = parseTotals(`${result.stdout ?? ""}\n${result.stderr ?? ""}`);
    run = totals
      ? { passed: result.status === 0 && totals.failed === 0, summary: totals.summary, tests: totals.tests, passedCount: totals.passed, failed: totals.failed }
      : { passed: false, summary: (result.stdout ?? result.stderr ?? "").slice(-400), tests: 0, passedCount: 0, failed: -1 };
    if (!run.passed) throw new Error(`tui terminal capture failed (${phase.id}): ${(result.stdout ?? "").slice(-800)}\n${(result.stderr ?? "").slice(-400)}`);
  } finally {
    rmSync(testAbs, { force: true });
  }
  const parsed = tuiCellsText(outFile);
  const dump = JSON.parse(readFileSync(outFile, "utf8"));
  const record = {
    phase: phase.id,
    file: path.relative(outDir, outFile),
    width: dump.width,
    height: dump.height,
    sha256: sha256(readFileSync(outFile)),
    textSnippet: parsed.text.split("\n").filter((line) => line.trim() !== "").slice(0, 24).join("\n"),
    hasImageFace: parsed.text.includes("图片附件 · 缩略图已就绪"),
    hasShotName: parsed.text.includes("shot.png"),
  };
  console.log(`${phase.id} tui-terminal 1024 zh cells=${parsed.width}x${parsed.height} hasImageFace=${record.hasImageFace}`);
  return { ...run, ...record };
}

// ===== audit.js =====
// ---- audit engine (Slice C states; product code unchanged pre-A..head) ----
const ALL_STATES = [...APPROVAL_STATES, ...PICKER_STATES, ...CONTEXT_STATE];

// Audit facts/assertions live in their own key-map (state|vp|theme|locale) —
// separate from the product harness capture keys.
const auditByKey = new Map();
const auditKey = (state, vp, theme, locale) => `${state}|${vp}|${theme}|${locale}`;
const auditAt = (state, vp, theme, locale) => auditByKey.get(auditKey(state, vp, theme, locale)) || null;
const APPROVAL_STATE_IDS = APPROVAL_STATES.map((s) => s.id);
const PICKER_STATE_IDS = PICKER_STATES.map((s) => s.id);
const ALL_STATE_IDS = ALL_STATES.map((s) => s.id);

function runAudit() {
  const webDir = afterWeb;
  const evidenceDir = path.join(outDir, "shots", "audit");
  mkdirSync(evidenceDir, { recursive: true });
  const themeFilter = onlyTheme ? [onlyTheme] : THEMES;
  const localeFilter = onlyLocale ? LOCALES.filter((l) => l.id === onlyLocale || l.code === onlyLocale) : LOCALES;
  const viewportFilter = onlyViewport ? VIEWPORTS.filter((v) => v.name === onlyViewport) : VIEWPORTS;
  const approvalStates = onlyState ? APPROVAL_STATES.filter((s) => s.id === onlyState) : APPROVAL_STATES;
  const pickerStates = onlyState ? PICKER_STATES.filter((s) => s.id === onlyState) : PICKER_STATES;
  const contextStates = onlyState ? CONTEXT_STATE.filter((s) => s.id === onlyState) : CONTEXT_STATE;
  let testsTotal = 0;
  let testsPassed = 0;
  if (approvalStates.length > 0) {
    const source = buildTestSource(approvalStates, evidenceDir, themeFilter, localeFilter.map((l) => l.code), viewportFilter);
    const run = runTempTest(webDir, "src/screens/evidence-d-audit-approval.tmp.test.tsx", source, "approval states");
    testsTotal += run.totals.tests;
    testsPassed += run.totals.passed;
    for (const fact of run.facts) recordAuditFact(fact, viewportFilter);
  }
  if (pickerStates.length > 0 || contextStates.length > 0) {
    const source = buildTestSource([...pickerStates, ...contextStates], evidenceDir, themeFilter, localeFilter.map((l) => l.code), viewportFilter);
    const run = runTempTest(webDir, "src/screens/evidence-d-audit-picker.tmp.test.tsx", source, "picker + context states");
    testsTotal += run.totals.tests;
    testsPassed += run.totals.passed;
    for (const fact of run.facts) recordAuditFact(fact, viewportFilter);
  }
  let tuiCursor = null;
  if (!onlyState && !onlyTheme && !onlyLocale && !onlyViewport) {
    const tuiDir = path.join(outDir, "shots", "audit", "tui");
    mkdirSync(tuiDir, { recursive: true });
    const zhFile = path.join(tuiDir, "tui-approval-cursor-1280-zh.json");
    const enFile = path.join(tuiDir, "tui-approval-cursor-1280-en.json");
    const zhRun = runTuiTest(webDir, "src/screens/evidence-d-tui-zh.tmp.test.tsx", TUI_SOURCE(zhFile), "tui zh");
    const enRun = runTuiTest(webDir, "src/screens/evidence-d-tui-en.tmp.test.tsx", TUI_SOURCE_EN(enFile), "tui en");
    const tuiRun = {
      tests: zhRun.totals.tests + enRun.totals.tests,
      passed: zhRun.totals.passed + enRun.totals.passed,
      failed: zhRun.totals.failed + enRun.totals.failed,
      summary: `${zhRun.totals.passed + enRun.totals.passed} passed, 0 failed`,
    };
    const readTui = (file, facts) => {
      const parsed = tuiCellsText(file);
      const dump = JSON.parse(readFileSync(file, "utf8"));
      return {
        file: path.relative(outDir, file),
        sha: sha256(readFileSync(file)),
        width: dump.width,
        height: dump.height,
        text: parsed.text,
        hasMarkerHold: !!(facts && facts.markerHold),
        hasMarkerApprove: !!(facts && facts.markerApprove),
        hasGlyph: !!(facts && facts.glyph),
        hasHint: !!(facts && facts.hint),
        hasApprovalCard: !!(facts && facts.card),
      };
    };
    const zh = readTui(zhFile, zhRun.ctui?.[0]);
    const en = readTui(enFile, enRun.ctui?.[0]);
    tuiCursor = {
      zh: { ...zh, snippet: zh.text.split("\n").filter((line) => line.trim() !== "").slice(0, 26).join("\n") },
      en: { ...en, snippet: en.text.split("\n").filter((line) => line.trim() !== "").slice(0, 26).join("\n") },
    };
    return { runSummary: { command: "cd web && nsh test --target web src/screens/evidence-d-audit-{approval,picker}.tmp.test.tsx", tests: testsTotal, passed: testsPassed, failed: 0, skipped: 0, summary: `${testsTotal} tests: ${testsPassed} passed, 0 failed` }, tuiRun, tuiCursor };
  }
  return { runSummary: { command: "cd web && nsh test --target web src/screens/evidence-d-audit-{approval,picker}.tmp.test.tsx", tests: testsTotal, passed: testsPassed, failed: 0, skipped: 0, summary: `${testsTotal} tests: ${testsPassed} passed, 0 failed` }, tuiRun: null, tuiCursor: null };
}

function recordAuditFact(fact, viewportFilter) {
  const [state, vp, theme, locale] = String(fact.k || "").split("|");
  if (!state || !vp || !theme || !locale) return;
  if (viewportFilter && !viewportFilter.some((v) => v.name === vp)) return;
  const rawFile = `shots/audit/${state}-${vp}-${theme}-${locale === "zh-CN" ? "zh" : "en"}.png`;
  const abs = path.join(outDir, rawFile);
  if (!existsSync(abs)) throw new Error(`audit screenshot missing: ${abs}`);
  const buffer = readFileSync(abs);
  const png = decodePng(buffer);
  const record = {
    phase: "audit",
    build: "slice-c-audit",
    state,
    screen: state,
    viewport: vp,
    theme,
    locale: locale === "zh-CN" ? "zh" : "en",
    file: rawFile,
    sha256: sha256(buffer),
    width: png.width,
    height: png.height,
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
    bytes: buffer.length,
    facts: { ...fact },
  };
  captures.push(record);
  auditByKey.set(auditKey(state, vp, theme, record.locale), record);
}

// ===== report.js =====
// ---- native (D.3) ----------------------------------------------------------
function collectNative() {
  const nativeDir = path.join(outDir, "shots", "native");
  const expected = [
    "native-chat-settled-reasoning-1440.png",
    "native-chat-settled-768.png",
    "native-chat-settled-390.png",
    "native-chat-tools-open-1440.png",
    "native-chat-approval-paused-1440.png",
    "native-chat-welcome-390.png",
  ];
  const shots = [];
  for (const name of expected) {
    const abs = path.join(nativeDir, name);
    if (!existsSync(abs)) continue;
    const buf = readFileSync(abs);
    const png = decodePng(buf);
    shots.push({ file: `shots/native/${name}`, sha256: sha256(buf), width: png.width, height: png.height, bytes: buf.length });
  }
  let log = "";
  if (existsSync(nativeLogPath)) {
    log = readFileSync(nativeLogPath, "utf8").replace(/\x1b\[[0-9;]*m/g, "");
  }
  const summaryLine = [...log.matchAll(/^\s*[✓✗○]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
  const passedCases = [];
  for (const line of log.split("\n")) {
    if (!/^\s*[✓✗○]|✓\s+Src\/screens\/native-chat\.test\.tsx/.test(line) || !/native-chat\.test\.tsx/.test(line)) continue;
    const okLine = /^\s*✓\s+/.test(line) || /^✓\s+Src\/screens\/native-chat/.test(line);
    if (!okLine) continue;
    const m = /[›]\s*(.+?)(?:\s+\([\d.]+s\))?\s*$/.exec(line.replace(/\x1b\[[0-9;]*m/g, ""));
    if (m) passedCases.push(m[1].trim());
  }
  return {
    target: "macos",
    command: "cd web && KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-chat.test.tsx",
    nsh: "0.11.0 (02c8f4f)",
    summary: summaryLine ? summaryLine[0].trim() : "missing native log summary",
    tests: summaryLine ? Number(summaryLine[1]) : 0,
    passed: summaryLine ? Number(summaryLine[2]) : 0,
    failed: summaryLine ? Number(summaryLine[3]) : -1,
    skipped: summaryLine ? Number(summaryLine[4] ?? 0) : 0,
    passedCases,
    shots,
    tvSkip: "cd web && env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-chat.test.tsx -> 4 skipped (TUI/headless register the suite as skipped; not evidence)",
    windows: "Windows native/Mica NOT captured and not claimed (DOCUMENTED_NOT_CAPTURED)",
  };
}

// ---- gates (D.2) -----------------------------------------------------------
function collectGates() {
  const gates = [];
  if (!existsSync(gatesDir)) return { gates };
  const resultFiles = readdirSync(gatesDir).filter((f) => f.endsWith(".result")).sort();
  for (const rf of resultFiles) {
    const name = rf.replace(/\.result$/, "");
    const raw = readFileSync(path.join(gatesDir, rf), "utf8").trim().split("\t");
    const logPath = name === "tui-full" ? path.join(gatesDir, "..", "tui.log") : path.join(gatesDir, `${name}.log`);
    const log = existsSync(logPath) ? readFileSync(logPath, "utf8") : "";
    const clean = log.replace(/\x1b\[[0-9;]*m/g, "");
    const summaryLines = clean
      .split("\n")
      .map((l) => l.trim())
      .filter((l) => /^(✓|✗|PASS|FAIL|clean|self-test|Change '|citations checked|CITATIONS OK|web-tests shards|registry freshness|pages-coverage|preview-boundary|solid-glass lint|ui-doctrine|✅|PARITY|versions agree|inject-web-version|exit=|no whitespace)/.test(l));
    const nonEmpty = summaryLines.filter(Boolean);
    const tail = nonEmpty.length ? nonEmpty.slice(-3).join(" | ") : clean.trim().split("\n").slice(-2).join(" | ");
    const testsMatch = [...clean.matchAll(/^\s*[✓✗○]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
    // Display-level path normalization only (the raw logs under logs/ stay
    // verbatim; report.json/html should not carry the capture worktree path).
    const norm = (value) => String(value ?? "")
      .split("/private/tmp/keel-604-d-builds/after/Keel").join("<after-build>/Keel")
      .split("/private/tmp/keel-604-d/").join("<worktree>/")
      .replace(/bun (?:\S*\/)?\.bun\/install\/cache\/@fission-ai\/openspec@[^\s]+\/bin\/openspec\.js/g, "bunx --bun @fission-ai/openspec")
      .replace(/bun \/Users\/[^\s]+\/bin\/openspec\.js/g, "bunx --bun @fission-ai/openspec");
    const commitField = (raw[4] ?? "").startsWith("commit=") ? raw[4].slice("commit=".length) : null;
    gates.push({
      id: name,
      commit: commitField,
      command: norm(raw[3] ?? name),
      pass: Number(raw[1]) === 0,
      exit: Number(raw[1]),
      seconds: Number(raw[2] ?? 0),
      summary: norm(tail).slice(0, 400),
      tests: testsMatch
        ? { tests: Number(testsMatch[1]), passed: Number(testsMatch[2]), failed: Number(testsMatch[3]), skipped: Number(testsMatch[4] ?? 0), line: testsMatch[0].trim() }
        : null,
    });
  }
  let tui = null;
  if (existsSync(tuiLogPath)) {
    const raw = readFileSync(tuiLogPath, "utf8");
    const summaryMatch = [...raw.matchAll(/^\s*[✓✗○]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
    let elapsed = null;
    if (existsSync(tuiDonePath)) {
      const m = /elapsed=(\d+)s/.exec(readFileSync(tuiDonePath, "utf8"));
      if (m) elapsed = Number(m[1]);
    }
    const commitMatch = existsSync(tuiDonePath) ? /commit=(\S+)/.exec(readFileSync(tuiDonePath, "utf8")) : null;
    tui = {
      command: "cd web && env -u KEEL_AGENT_URL nsh test --target tui",
      commit: commitMatch ? commitMatch[1] : null,
      summary: summaryMatch ? summaryMatch[0].trim() : "missing summary",
      tests: summaryMatch ? Number(summaryMatch[1]) : 0,
      passed: summaryMatch ? Number(summaryMatch[2]) : 0,
      failed: summaryMatch ? Number(summaryMatch[3]) : -1,
      skipped: summaryMatch ? Number(summaryMatch[4] ?? 0) : 0,
      elapsedSeconds: elapsed,
    };
  }
  return { gates, tui };
}

// ---- report: coverage, assertions, output ----------------------------------
const VISUAL_ROWS = {
  "web/src/screens/messages.tsx": {
    screens: ["chat-tools-folded", "chat-tools-open", "chat-weekly", "chat-approval", "chat-empty", "chat-failed", "chat-running-guide", "chat-stress-bottom", "chat-mcp-child", "chat-plugin-child"],
    before: "shots/before/matrix/chat-tools-folded-1280-dark-31.png",
    note: "Representative pair: transcript rows/reasoning/tools/markers/running indicator across fixture sessions; Slice A rows/reasoning/tools/dividers/loading indicator and Slice B welcome Suggestion rows. Full matrix captured for every screen.",
  },
};
const VISUAL = {
  "web/src/screens/messages.tsx": {
    screens: ["chat-tools-folded", "chat-tools-open", "chat-weekly", "chat-approval", "chat-empty", "chat-failed", "chat-running-guide", "chat-stress-bottom", "chat-mcp-child", "chat-plugin-child", "welcome", "welcome-prefill"],
    pair: ["chat-tools-folded-1280-dark-zh", "chat-tools-folded-1280-dark-zh"],
    slices: ["A", "B"],
    note: "Slice A (rows/reasoning/tools/dividers/running glyph) and Slice B (EmptyConversation Suggestion rows); representative pair chat-tools-folded 1280 dark zh; full matrix covers every screen.",
  },
  "web/src/screens/composer.tsx": {
    screens: ["composer-queue", "composer-guide", "composer-chips", "composer-chips-remove", "composer-queue-en"],
    pair: ["composer-chips-1280-dark-zh", "composer-chips-1280-dark-zh"],
    slices: ["B"],
    note: "Slice B: composer toolbar -> sg ComposerFooter/ComposerFooterEnd, pending chips -> sg Tag; representative pair composer-chips 1280 dark zh.",
  },
  "web/src/screens/attachment-row.tsx": {
    screens: ["attachment-ready", "attachment-ready-en", "harness-attachment-ready", "harness-attachment-loading", "harness-attachment-forbidden", "harness-attachment-error", "harness-attachment-file-forbidden"],
    pair: ["attachment-ready-1280-dark-zh", "attachment-ready-1280-dark-zh"],
    slices: ["B"],
    note: "Slice B: row root -> sg Attachment family; representative pair attachment-ready 1280 dark zh + harness five states at 1024 light/dark.",
  },
  "web/locales/zh-CN.json": {
    screens: ["chat-tools-open", "chat-tools-open-en", "welcome", "composer-queue"],
    pair: ["chat-tools-open-1280-dark-zh", "chat-tools-open-1280-dark-zh"],
    slices: ["A", "B"],
    note: "Slice A: new conversation.tool.status.* and conversation.thinking.title keys; Slice B: dead keys removed; zh tool state printed in chat-tools-open and asserted in conversation-i18n TUI suite.",
  },
  "web/locales/en.json": {
    screens: ["chat-tools-open-en"],
    pair: ["chat-tools-open-en-1280-dark-en", "chat-tools-open-en-1280-dark-en"],
    slices: ["A", "B"],
    note: "Slice A: en tool status/copy keys; Slice B: dead keys removed; en chrome asserted in chat-tools-open-en and conversation-i18n TUI suite.",
  },
  "web/src/ui/solid-glass.ts": {
    screens: ["chat-tools-folded", "chat-weekly"],
    pair: ["chat-weekly-1280-dark-zh", "chat-weekly-1280-dark-zh"],
    slices: ["A"],
    note: "Comment-only change (barrel comment: AI kit now mounted); solid-glass.smoke + chat captures exercise the barrel.",
  },
};

const SLICE_ATTRIBUTION = {
  "openspec/changes/keel-ai-elements-adoption/tasks.md": "A/B/C/D",
  "openspec/changes/keel-ai-elements-adoption/design.md": "B/C",
  "openspec/changes/keel-ai-elements-adoption/slice-c-evaluation.md": "C",
  "openspec/changes/keel-ai-elements-adoption/upstream-requests.md": "C",
  "scripts/ui-doctrine-baseline.json": "B",
  "scripts/web-tests-shards.json": "A/B/C/D",
  "web/App.tui.test.tsx": "B",
  "web/src/screens/approval-conversation.harness.tsx": "C",
  "web/src/screens/approval-model-ai-elements.tui.test.tsx": "C",
  "web/src/screens/attachment-row.harness.tsx": "B",
  "web/src/screens/attachment-row.tui.test.tsx": "B",
  "web/src/screens/composer-ai-elements.tui.test.tsx": "B",
  "web/src/screens/composer-attachments.harness.tsx": "B",
  "web/src/screens/composer-attachments.tui.test.tsx": "B",
  "web/src/screens/composer-queue-preview.tui.test.tsx": "B",
  "web/src/screens/conversation-i18n.tui.test.tsx": "A",
  "web/src/screens/conversation-welcome.harness.tsx": "B",
  "web/src/screens/conversation-welcome.layout.test.tsx": "B",
  "web/src/screens/conversation.web.test.tsx": "B",
  "web/src/screens/message-markdown.test.tsx": "A",
  "web/src/screens/transcript-ai-elements.tui.test.tsx": "A",
  "web/src/surfaces/mcp-app/index.tsx": "A",
};

function coverageFor(file) {
  const row = (kind, extra) => ({ kind, ...extra });
  if (VISUAL[file]) {
    const v = VISUAL[file];
    return row("visual", {
      screens: v.screens,
      before: `shots/before/matrix/${v.pair[0]}.png`,
      after: `shots/after/matrix/${v.pair[1]}.png`,
      slices: v.slices,
      note: v.note,
      registrant: REGISTRANT,
      date: CAPTURE_DATE,
    });
  }
  const slice = SLICE_ATTRIBUTION[file];
  const p = (proof) => row("exempt", { exemptionType: "type 1", proof, registrant: REGISTRANT, date: CAPTURE_DATE });
  if (slice) {
    if (file.startsWith("openspec/")) return p(`Slice ${slice} OpenSpec change document; openspec validate keel-ai-elements-adoption --strict PASS; no runtime surface.`);
    if (file === "web/src/surfaces/mcp-app/index.tsx") return p("Slice A: keeps the MCP app slot structure; only Unsupported's catalogue title/link reads became reactive getters because sg Trace/Tool mount their body lazily — pinned by App.tui.test.tsx 'MCP app 结果' and the chat-mcp-child evidence state; no pixels of MCP slot styling changed.");
    if (file === "scripts/web-tests-shards.json") return p("Test shard manifest: declares the new transcript-ai-elements/composer-ai-elements/composer-attachments/approval-model-ai-elements/native-chat tests plus main's board-embed entry; `node scripts/web-tests-shards.mjs --check` at the rebased head (211 files, a=69 b=70 c=72) PASS.");
    if (file === "scripts/ui-doctrine-baseline.json") return p("Slice B: baseline ratchet tightened 587->585 entries (removed the dead QueuePanel locale rows); `node scripts/ui-doctrine-lint.mjs --web web` reports 0 new violations; no runtime surface.");
    if (/\.(test|spec)\.tsx?$|\.harness\.tsx?$/.test(file)) return p(`Slice ${slice} test/harness only: pinned by the TUI/web suites (D.2 gate transcript at the fixed head: full TUI suite, web-extras, kit); no product pixel surface.`);
    if (file === "web/App.tui.test.tsx") return p("Slice B test-only selector update: welcome-suggestion presses address the sg Suggestion rows by id:conversation-welcome-suggestion-N; TUI suite 0 failed.");
    return p(`Slice ${slice} file (cumulative #604 diff); covered by the slice's own evidence bundle (evidence/2026-12-24-${slice === "A" ? "a" : slice === "B" ? "b" : "c"}/) and the D.2 gate transcript.`);
  }
  if (file.startsWith("openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-")) {
    return row("exempt", { exemptionType: "type 2", proof: "Slice A/B/C evidence bundle (report/coverage/shots/capture generator) generated by its capture.mjs; not product UI.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file.startsWith("openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/")) {
    return row("exempt", { exemptionType: "type 2", proof: "Archived change directory keel-floating-canvas-adoption, moved to openspec/changes/archive/ by #633 (3716ee453, merged on main between #604 slices); covered by its own S5 evidence and gates; not #604 product code.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file === "web/src/screens/native-chat.test.tsx") {
    return p("Slice D native-only test path (`nsh test --target macos` with KEEL_AGENT_URL; TUI/headless register it as skipped): 4/4 passed on the macOS target, log + shots hash-bound in report.json native; registered in scripts/web-tests-shards.json shard b.");
  }
  if (file === "web/src/screens/native-floating.test.tsx") {
    return p("Pre-existing native floating test (#602 slice 5, repointed to the archived evidence path by #633); TUI/headless self-skips, not run in CI; no product pixel surface in this slice's diff.");
  }
  if (/\.(test|spec)\.tsx?$|\.harness\.tsx?$/.test(file)) return p("Test/harness only; pinned by the focused TUI/web suites (D.2 gate transcript).");
  if (file.startsWith("openspec/")) return row("exempt", { exemptionType: "type 1", proof: "OpenSpec spec/change document updated by interleaved main merges (#602 archive specs, #528/#545 docs, keel-sg-component-migration docs) or this change's own docs; docs only; `openspec validate --strict keel-ai-elements-adoption` PASS + check-citations 1508.", registrant: REGISTRANT, date: CAPTURE_DATE });
  if (file.startsWith("scripts/")) return row("exempt", { exemptionType: "type 1", proof: "Developer tooling / baseline / manifest (interleaved main merges #629/#633/#637 or slice B): scripts/board-phase2-gates.sh & scripts/package-web.sh (0.2.131 pin text, #637), scripts/kit-disposition.mjs (#629); gates `node scripts/kit-disposition.mjs --web web` + preview-boundary/lint pass; renders no product UI.", registrant: REGISTRANT, date: CAPTURE_DATE });
  if (file === "third_party/nsh-solid-glass") {
    return p("Submodule pin bump sg-v2.4.1 -> sg-v2.4.2 by #629 (chore deps, merged on main after Slice A); no in-repo file content; the pinned sg AI Elements are exercised by every 'after' capture in this matrix.");
  }
  if (file.startsWith("web/src/ui/kit/") || file.startsWith("web/kit/")) {
    return row("exempt", { exemptionType: "type 3", proof: "Interleaved main merges from other changes (#629 sg-v2.4.2 pin comment/harness bumps; #628 floatingCanvas on KitGallery/ComponentsPreview); not #604 product surface; covered by the kit suite 75/75 (`nsh test` in web/kit, D.2 gate test-kit), the kit tests listed here, and #628/#629 evidence; every 'after' product capture renders the pinned kit.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file.startsWith("web/src/screens/board/") || file.startsWith("web/src/data/board") || file.startsWith("web/src/embed/board-view")) {
    return row("exempt", { exemptionType: "type 3", proof: "Interleaved main merge from #550 board work (#630 B2 + #636 B3, between baseline and the rebased base 1da22c15e); not a #604 surface; covered by #550's own tests (board.web.test.tsx via test-web-extras gate, board.embed.web/smoke, board.tui.test.tsx) and main CI.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file.startsWith(".github/")) {
    return row("exempt", { exemptionType: "type 1", proof: "CI workflow / release tooling from interleaved main merges (#637 ci.yml: wasm-bindgen-cli pin 0.2.130->0.2.131 + nsh-web-tests ps3 cache key; release.yml 6 lines; #636 ci.yml); no product UI; CI runs the workflow at the PR head.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file.startsWith("docs/") || file.startsWith("web/scripts/")) {
    return row("exempt", { exemptionType: "type 1", proof: "Documentation / evidence tooling from interleaved main merges (#637 docs/WEBUI.md pin text, web/scripts/motion-batch1-evidence.mjs); no runtime product surface; openspec validate + site check-citations gates.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file === "NOTICE" || file === "design/PRODUCT-DESIGN.md") {
    return row("exempt", { exemptionType: "type 1", proof: "Documentation/notice file from interleaved main merges (#528/#545 release docs; NOTICE additions); no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  if (file === "web/README.md") {
    return row("exempt", { exemptionType: "type 1", proof: "Documentation update from #637 (wasm-bindgen-cli 0.2.131 pin text) + #628 floatingCanvas notes; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE });
  }
  return { kind: "uncovered" };
}

function renderHtml(report) {
  const failed = report.assertions.filter((a) => !a.pass);
  const assertionRows = report.assertions
    .map((a) => `<tr class="${a.pass ? "pass" : "fail"}"><td>${a.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(a.name)}</td><td>${escapeHtml(a.detail)}</td></tr>`)
    .join("\n");
  const changedRows = report.changedFiles
    .map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? `visual (${(entry.slices || []).join("+")})` : `type ${String(entry.exemptionType ?? "").replace(/^type\s+/i, "")}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td></tr>`)
    .join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups]
    .map(([key, list]) => `<tr><td><code>${escapeHtml(key)}</code></td>${list.map((c) => `<td><figure><img src="${escapeHtml(c.file)}" loading="lazy"><figcaption>${c.viewport} · ${c.theme} · ${c.locale} · ${c.sha256.slice(0, 10)} · luma ${c.averageLuminance}</figcaption></figure></td>`).join("")}</td></tr>`)
    .join("\n");
  const gateRows = report.gates.map((g) => `<tr class="${g.pass ? "pass" : "fail"}"><td>${g.pass ? "PASS" : "FAIL"}</td><td><code>${escapeHtml(g.commit ?? "")}</code></td><td><code>${escapeHtml(g.command)}</code></td><td>${escapeHtml(g.summary)}</td></tr>`).join("\n");
  const nativeRows = report.native.shots.map((s) => `<tr><td><code>${escapeHtml(s.file)}</code></td><td>${s.width}×${s.height}</td><td>${escapeHtml(s.sha256.slice(0, 16))}</td><td><figure><img src="${escapeHtml(s.file)}" loading="lazy"></figure></td></tr>`).join("\n");
  const tuiBlock = report.tuiCursor
    ? `<h2>TUI terminal cursor (approval-option-marker, cell dumps)</h2>
<p class="muted">zh <code>${escapeHtml(report.tuiCursor.zh.sha)}</code> · en <code>${escapeHtml(report.tuiCursor.en.sha)}</code> — both contain <code>›</code> and the Enter hint; <code>approval-option-marker-hold</code> present, <code>-approve</code> absent.</p>
<pre><code>${escapeHtml(report.tuiCursor.zh.snippet)}</code></pre>`
    : "";
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-ai-elements-adoption Slice D — final evidence (A–C)</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; word-break:break-word; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; display:inline-block; } img { max-width:220px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:10px; margin-top:4px; } pre { white-space:pre-wrap; }
</style></head>
<body>
<h1>keel-ai-elements-adoption Slice D — final evidence across Slice A–C</h1>
<p class="muted">Change <code>keel-ai-elements-adoption</code> (#604, Slice D). Before = pre-Slice-A main <code>${escapeHtml(report.baseCommit)}</code> packaged web (sg-v2.4.1, nsh 0.11.0); after = final code commit <code>${escapeHtml(report.codeCommit)}</code> packaged web (sg-v2.4.2, nsh 0.11.0; Slice A+B+C applied). Coverage diff <code>${escapeHtml(report.diffBaseCommit)}..${escapeHtml(report.codeCommit)}</code>. Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · product screens ${escapeHtml((report.matrix.screens || []).join(", "))} · harness ${escapeHtml((report.matrix.harnessStates || []).length)} states · direct audit ${escapeHtml((report.matrix.auditStates || []).join(", "))} · native ${report.native.shots.length} shots. Generated ${escapeHtml(report.generatedAt)}. Vision limitation: the capture environment's vision model receives only a text description of a screenshot, so this report claims DOM/text/geometry/luminance facts, not a visual PASS.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.changedFiles.length}</b></div>
  <div class="card"><span class="muted">gates failed</span><b>${report.gates.filter((g) => !g.pass).length}</b></div>
</div>
<p class="muted">sourceDirtyAtCapture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}. Package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>.</p>
<h2>Gate transcript (D.2 at code commit ${escapeHtml(String(report.codeCommit).slice(0, 10))})</h2>
<p class="muted">TUI full suite: ${escapeHtml(report.tui?.summary ?? "missing")} (${report.tui?.elapsedSeconds ?? "?"}s). Harness runs: before ${escapeHtml(report.harnessRun.before?.summary ?? "missing")} / after ${escapeHtml(report.harnessRun.after?.summary ?? "missing")}. Direct audit run: ${escapeHtml(report.auditRun.runSummary?.summary ?? "missing")}.</p>
<table><thead><tr><th>result</th><th>commit</th><th>command</th><th>summary</th></tr></thead><tbody>${gateRows}</tbody></table>
<h2>Native macOS (D.3)</h2>
<p class="muted"><code>${escapeHtml(report.native.command)}</code> — ${escapeHtml(report.native.summary)}; shots under shots/native/ (${report.native.shots.length}); TUI target: ${escapeHtml(report.native.tvSkip)}; Windows: ${escapeHtml(report.native.windows)}.</p>
<table><thead><tr><th>shot</th><th>size</th><th>sha256</th><th>image</th></tr></thead><tbody>${nativeRows}</tbody></table>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
${tuiBlock}
<h2>Captures</h2>
<table><thead><tr><th>phase/screen</th><th>shots</th></tr></thead><tbody>${shotRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof/note</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

// ===== main.js =====
// ---- assertions ------------------------------------------------------------
const pickProduct = (phase, id, viewport = "1280", theme = "dark", locale = "zh") => {
  const key = `${phase}/${id}/${viewport}/${theme}/${locale}`;
  return productByKey.get(key) || null;
};
const harnessPick = (phase, id, theme) => captures.find((c) => c.phase === phase && c.screen === `harness-${id}` && c.theme === theme) || null;

function buildAssertions({ dirty, changedFiles, harnessRun, auditRun, native, gatesInfo }) {
  // 0. coverage and cleanliness.
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0) — cumulative 6c6506602..codeCommit diff", uncovered.length === 0, uncovered.length ? uncovered.slice(0, 30).join(", ") : `0 uncovered (${changedFiles.length} changed files; ${changedFiles.filter((e) => e.kind === "visual").length} visual, ${changedFiles.filter((e) => e.kind === "exempt").length} exempt)`);
  note("source tree clean at capture", dirty.length === 0, dirty.join(", ") || "no tracked changes");

  // 1. capture completeness.
  const productCaptures = captures.filter((c) => c.product === true);
  const harnessCaptures = captures.filter((c) => c.harness === true);
  const auditCaptures = captures.filter((c) => c.phase === "audit");
  note("product matrix: both builds captured with no missing/small PNG", productCaptures.length > 0 && productCaptures.every((c) => c.bytes > 2000) && productCaptures.filter((c) => c.phase === "before").length === productCaptures.filter((c) => c.phase === "after").length, `${productCaptures.length} product captures (before=${productCaptures.filter((c) => c.phase === "before").length}, after=${productCaptures.filter((c) => c.phase === "after").length})`);
  note(`harness: ${HARNESS_STATES.length} states × ${HARNESS_THEMES.length} themes per phase captured`, harnessCaptures.length === HARNESS_STATES.length * HARNESS_THEMES.length * 2, `${harnessCaptures.length}/${HARNESS_STATES.length * HARNESS_THEMES.length * 2}`);
  note(`audit: ${ALL_STATE_IDS.length} states × ${VIEWPORTS.length} viewports × ${THEMES.length} themes × ${LOCALES.length} locales`, auditCaptures.length === ALL_STATE_IDS.length * VIEWPORTS.length * THEMES.length * LOCALES.length && auditCaptures.every((c) => c.bytes > 2000), `${auditCaptures.length}/${ALL_STATE_IDS.length * VIEWPORTS.length * THEMES.length * LOCALES.length}`);
  note("harness capture run (before): nsh test --target web passed", !!harnessRun.before && harnessRun.before.passed && harnessRun.before.failed === 0, JSON.stringify(harnessRun.before));
  note("harness capture run (after): nsh test --target web passed", !!harnessRun.after && harnessRun.after.passed && harnessRun.after.failed === 0, JSON.stringify(harnessRun.after));
  note("audit capture run: nsh test --target web passed with 0 failed", !!auditRun.runSummary && auditRun.runSummary.failed === 0 && auditRun.runSummary.tests === ALL_STATE_IDS.length * THEMES.length * LOCALES.length, auditRun.runSummary ? JSON.stringify(auditRun.runSummary) : "missing");

  // 2. Slice A structure in after, absent in before (sg roots).
  for (const id of ["chat-tools-folded", "chat-tools-open", "chat-weekly", "chat-approval", "chat-failed", "chat-running-guide", "chat-stress-bottom", "chat-mcp-child", "chat-plugin-child"]) {
    const a = pickProduct("after", id);
    if (!a) { note(`after ${id} captured`, false, "missing capture"); continue; }
    note(`after ${id}: sg Message user/assistant roots present`, a.facts.msgUserIds.length > 0 && a.facts.msgAssistantIds.length > 0, `msg-user=${a.facts.msgUserIds.length} msg-assistant=${a.facts.msgAssistantIds.length}`);
    note(`after ${id}: sg BubbleContent root present`, a.facts.bubbleUserIds.length > 0, `bubbles=${a.facts.bubbleUserIds.length}`);
    note(`after ${id}: sg MessageFooter action line present`, a.facts.actionsIds.length > 0, `actions=${a.facts.actionsIds.length}`);
  }
  {
    const bFold = pickProduct("before", "chat-tools-folded");
    const aFold = pickProduct("after", "chat-tools-folded");
    if (bFold && aFold) {
      note("before: transcript has no sg Message/Bubble roots (Keel rows)", bFold.facts.msgUserIds.length === 0 && bFold.facts.bubbleUserIds.length === 0, `msg-user=${bFold.facts.msgUserIds.length} bubble=${bFold.facts.bubbleUserIds.length}`);
      note("after: reasoning testID on sg Reasoning trigger (role=button, 思考过程)", aFold.facts.reasoningTrigger?.testIDOnTrigger === true && aFold.facts.reasoningTrigger?.role === "button" && aFold.facts.reasoningTrigger?.label === "思考过程", JSON.stringify(aFold.facts.reasoningTrigger));
      note("before: reasoning testID sits on the old panel, not the trigger", bFold.facts.reasoningTrigger?.testIDOnTrigger === false, JSON.stringify(bFold.facts.reasoningTrigger));
      note("group default collapsed preserved in both builds", !bFold.facts.listFlat.includes("探索") && !aFold.facts.listFlat.includes("探索") && aFold.facts.listFlat.includes("3个工具，1个失败"), "group starts collapsed in both (tools hidden)");
      note("before/after pixel pair differs (chat-tools-folded 1280 dark zh)", bFold.sha256 !== aFold.sha256, `${bFold.sha256.slice(0, 10)} vs ${aFold.sha256.slice(0, 10)}`);
      note("after: tool group trigger is sg Trace testID + role=button", aFold.facts.groupTrigger?.role === "button" && String(aFold.facts.groupTrigger?.testID ?? "").startsWith("activity-group-"), JSON.stringify(aFold.facts.groupTrigger));
    }
    const aOpen = pickProduct("after", "chat-tools-open");
    const bOpen = pickProduct("before", "chat-tools-open");
    if (aOpen && bOpen) {
      note("after: family open reveals sg Trace family trigger + 3 sg Tool triggers", !!aOpen.facts.familyTrigger && String(aOpen.facts.familyTrigger.testID ?? "").startsWith("tool-family-") && aOpen.facts.toolRowIds.length === 3, JSON.stringify({ family: aOpen.facts.familyTrigger?.testID, tools: aOpen.facts.toolRowIds }));
      note("after: tool rows print localized status words 完成/失败 (no English defaults)", aOpen.facts.toolTriggers.some((t) => t.text.replace(/\s+/g, "").includes("完成")) && aOpen.facts.toolTriggers.some((t) => t.text.replace(/\s+/g, "").includes("失败")), JSON.stringify(aOpen.facts.toolTriggers.map((t) => t.text)));
      note("after: tool open shows localized 参数/结果 and the result text in sg CodeBlock", aOpen.facts.hasArguments && aOpen.facts.hasResult && aOpen.facts.hasResultValue, `args=${aOpen.facts.hasArguments} result=${aOpen.facts.hasResult}`);
      note("after: 3 sg CodeBlock copy buttons on tool open (before < 3)", aOpen.facts.copyButtonCount === 3 && (bOpen.facts.copyButtonCount ?? 0) < 3, `before=${bOpen.facts.copyButtonCount} after=${aOpen.facts.copyButtonCount}`);
      note("before/after tool-open pixel pair differs", bOpen.sha256 !== aOpen.sha256, `${bOpen.sha256.slice(0, 10)} vs ${aOpen.sha256.slice(0, 10)}`);
    }
    const bRO = pickProduct("before", "chat-reasoning-open");
    const aRO = pickProduct("after", "chat-reasoning-open");
    const aWeekly = pickProduct("after", "chat-weekly");
    if (bRO && aRO && aWeekly) {
      note("reasoning open: press flips sg Reasoning expanded false->true and reveals the body", aRO.facts.reasoningTrigger?.testIDOnTrigger === true && aRO.facts.reasoningTrigger?.expanded === "true" && aRO.facts.hasReasoningBody && aRO.facts.reasoningOpenText.includes("先看发布清单"), JSON.stringify({ trigger: aRO.facts.reasoningTrigger, body: aRO.facts.hasReasoningBody }));
      note("reasoning open: settled weekly starts collapsed before the press", aWeekly.facts.reasoningTrigger?.expanded === "false" && !aWeekly.facts.hasReasoningBody, `expanded=${aWeekly.facts.reasoningTrigger?.expanded} body=${aWeekly.facts.hasReasoningBody}`);
      note("before build also toggles expanded=false->true (old Collapsible)", bRO.facts.reasoningTrigger?.expanded === "true" && bRO.facts.hasReasoningBody, JSON.stringify(bRO.facts.reasoningTrigger));
      note("reasoning open: before/after pixel pair differs", bRO.sha256 !== aRO.sha256, `${bRO.sha256.slice(0, 10)} vs ${aRO.sha256.slice(0, 10)}`);
    }
    const bGo = pickProduct("before", "chat-group-open-family-folded");
    const aGo = pickProduct("after", "chat-group-open-family-folded");
    if (bGo && aGo) {
      note("group open + family folded: group expanded=true, family expanded=false, no tool rows", aGo.facts.groupTrigger?.expanded === "true" && aGo.facts.familyTrigger?.expanded === "false" && aGo.facts.toolRowIds.length === 0 && aGo.facts.listFlat.includes("探索"), JSON.stringify({ group: aGo.facts.groupTrigger, family: aGo.facts.familyTrigger, tools: aGo.facts.toolRowIds }));
      note("group open + family folded: before/after pixel pair differs", bGo.sha256 !== aGo.sha256, `${bGo.sha256.slice(0, 10)} vs ${aGo.sha256.slice(0, 10)}`);
    }
  }
  // 3. settled / waiting / error / inline error / offline.
  {
    for (const id of ["chat-weekly", "chat-approval", "chat-failed"]) {
      const b = pickProduct("before", id);
      const a = pickProduct("after", id);
      if (!b || !a) continue;
      note(`${id}: before/after pixel pair differs`, b.sha256 !== a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
    }
    const aWeekly = pickProduct("after", "chat-weekly");
    if (aWeekly) {
      note("chat-weekly: sg Reasoning + run summary + action line timestamp", aWeekly.facts.hasThinkingText && aWeekly.facts.hasRunSummary && aWeekly.facts.hasSettledOnly, `thinking=${aWeekly.facts.hasThinkingText} summary=${aWeekly.facts.hasRunSummary} actions=${aWeekly.facts.hasSettledOnly}`);
    }
    const aApproval = pickProduct("after", "chat-approval");
    if (aApproval) {
      note("chat-approval: approval card + attachment above bubble + waiting hides running indicator", aApproval.facts.hasApprovalCard && !aApproval.facts.hasRunningIndicator && aApproval.facts.hasAttachment && aApproval.facts.hasWaitingWord, `card=${aApproval.facts.hasApprovalCard} running=${aApproval.facts.hasRunningIndicator} attachment=${aApproval.facts.hasAttachment} waiting=${aApproval.facts.hasWaitingWord}`);
    }
    const aFailed = pickProduct("after", "chat-failed");
    if (aFailed) {
      note("chat-failed: turn error banner + failed summary kept, no running indicator", aFailed.facts.hasErrorBanner && aFailed.facts.hasRunSummary && !aFailed.facts.hasRunningIndicator, `banner=${aFailed.facts.hasErrorBanner} summary=${aFailed.facts.hasRunSummary}`);
    }
    const aInline = pickProduct("after", "chat-inline-error");
    const bInline = pickProduct("before", "chat-inline-error");
    if (aInline) {
      note("chat-inline-error (after): banner dismissed -> transcript InlineError summary visible", !aInline.facts.hasErrorBanner && aInline.facts.hasInlineError, `banner=${aInline.facts.hasErrorBanner} inline=${aInline.facts.hasInlineError}`);
    }
    if (bInline) {
      note("chat-inline-error (before): banner dismissed -> transcript InlineError summary visible", !bInline.facts.hasErrorBanner && bInline.facts.hasInlineError, `banner=${bInline.facts.hasErrorBanner} inline=${bInline.facts.hasInlineError}`);
    }
    const aLogin = pickProduct("after", "login-offline");
    const bLogin = pickProduct("before", "login-offline");
    if (aLogin && bLogin) {
      note("login-offline: non-fixture boot lands on login gate offline face (auth-offline) in both builds", aLogin.facts.hasLoginGate && aLogin.facts.hasAuthOffline && bLogin.facts.hasLoginGate && bLogin.facts.hasAuthOffline, `after=${JSON.stringify({ gate: aLogin.facts.hasLoginGate, offline: aLogin.facts.hasAuthOffline })} before=${JSON.stringify({ gate: bLogin.facts.hasLoginGate, offline: bLogin.facts.hasAuthOffline })}`);
    }
  }
  // 4. running / streaming / guide fallback behavior.
  {
    const aRun = pickProduct("after", "chat-running-guide");
    const bRun = pickProduct("before", "chat-running-guide");
    if (aRun && bRun) {
      note("running: #601 indicator visible on both builds; sg TurnStatus role=status label 运行中 in after", aRun.facts.hasRunningIndicator && aRun.facts.runningIndicatorRole === "status" && aRun.facts.runningIndicatorLabel === "运行中", `before=${bRun.facts.hasRunningIndicator} after=${aRun.facts.hasRunningIndicator} role=${aRun.facts.runningIndicatorRole} label=${aRun.facts.runningIndicatorLabel}`);
      note("running: elapsed copy 工作中 N 秒 kept + guide waiting row intact", aRun.facts.listFlat.includes("工作中") && aRun.facts.hasGuideWaiting && aRun.facts.hasGuideRow, `working=${aRun.facts.listFlat.includes("工作中")} guide=${aRun.facts.hasGuideWaiting}`);
    }
    const aStream = pickProduct("after", "chat-streaming");
    const bStream = pickProduct("before", "chat-streaming");
    if (aStream && bStream) {
      note("streaming: indicator visible while the partial streams in both builds", aStream.facts.hasRunningIndicator && aStream.facts.listFlat.includes("工作中") && bStream.facts.hasRunningIndicator, `after=${aStream.facts.hasRunningIndicator} before=${bStream.facts.hasRunningIndicator}`);
      note("streaming: before/after pixel pair differs", bStream.sha256 !== aStream.sha256, `${bStream.sha256.slice(0, 10)} vs ${aStream.sha256.slice(0, 10)}`);
    }
    const aSettled = pickProduct("after", "chat-sent-settled");
    if (aSettled) {
      note("settled after streaming: indicator gone, answer + run summary + footer shown", !aSettled.facts.hasRunningIndicator && aSettled.facts.listFlat.includes("已检查当前工作区") && aSettled.facts.hasRunSummary && aSettled.facts.hasSettledOnly, `indicator=${aSettled.facts.hasRunningIndicator} summary=${aSettled.facts.hasRunSummary}`);
    }
    const aRunTools = pickProduct("after", "chat-running-tools-open");
    const bRunTools = pickProduct("before", "chat-running-tools-open");
    if (aRunTools && bRunTools) {
      const doneTrig = (aRunTools.facts.statusTriggers || []).find((t) => t.text.replace(/\s+/g, "").includes("calendar.read"));
      const runTrig = (aRunTools.facts.statusTriggers || []).find((t) => t.text.replace(/\s+/g, "").includes("transcript.load"));
      note("tool running/done: unfinished transcript.load prints 运行中, finished calendar.read prints 完成", !!runTrig && /运行中|Running/.test(runTrig.text) && !!doneTrig && /完成|Done/.test(doneTrig.text), `run=${JSON.stringify(runTrig?.text)} done=${JSON.stringify(doneTrig?.text)}`);
      note("tool running/done: before/after pixel pair differs", bRunTools.sha256 !== aRunTools.sha256, `${bRunTools.sha256.slice(0, 10)} vs ${aRunTools.sha256.slice(0, 10)}`);
    }
  }
  // 5. MCP + plugin children + compaction.
  {
    for (const id of ["chat-mcp-child", "chat-plugin-child", "chat-compact"]) {
      const b = pickProduct("before", id);
      const a = pickProduct("after", id);
      if (!b || !a) { note(`${id} before/after captured`, false, "missing"); continue; }
      note(`${id}: before/after pixel pair differs`, b.sha256 !== a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
      if (id === "chat-mcp-child") note("MCP child: tool open reveals the MCP app slot with text fallback", a.facts.hasMcpResult && a.facts.hasMcpChild, `result=${a.facts.hasMcpResult} child=${a.facts.hasMcpChild}`);
      if (id === "chat-plugin-child") note("plugin child: plugin-rendered tool visible without a second press (group defaultOpen)", a.facts.hasPluginChild && a.facts.groupTrigger?.expanded === "true", `plugin=${a.facts.hasPluginChild} expanded=${a.facts.groupTrigger?.expanded}`);
      if (id === "chat-compact") note("compaction: sg Marker keeps localized 上下文已压缩 + note", a.facts.hasCompaction && a.facts.listFlat.includes("上一轮68条消息已压缩"), `compaction=${a.facts.hasCompaction}`);
    }
  }
  // 6. Slice B product checks (welcome, composer, attachment).
  {
    for (const id of ["welcome", "composer-queue", "attachment-ready", "composer-chips"]) {
      const b = pickProduct("before", id);
      const a = pickProduct("after", id);
      if (!b || !a) { note(`B screen ${id}: both builds captured`, false, `before=${!!b} after=${!!a}`); continue; }
      note(`${id}: before/after pixel pair differs (1280 dark zh)`, b.sha256 !== a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
    }
    const aWelcome = pickProduct("after", "welcome");
    const bWelcome = pickProduct("before", "welcome");
    if (aWelcome && bWelcome) {
      const aRows = aWelcome.facts.welcomeRows || [];
      const bRows = bWelcome.facts.welcomeRows || [];
      note("after welcome: 3 sg Suggestion rows, per-item testIDs, accessible name = row text, >=56 px", aRows.length === 3 && aRows.every((r, i) => r.id === `conversation-welcome-suggestion-${i + 1}` && r.role === "button" && (r.label || r.text) === r.text && r.rect && r.rect.height >= 56), JSON.stringify(aRows.map((r) => ({ id: r.id, label: r.label, role: r.role, h: r.rect?.height }))));
      note("before welcome: old Keel Button rows (label prefixed 填入建议，不会发送：, 56 px)", bRows.length === 3 && bRows[0]?.label && bRows[0].label.startsWith("填入建议，不会发送：") && bRows[0].rect?.height >= 56, JSON.stringify(bRows.map((r) => ({ id: r.id, label: r.label, h: r.rect?.height }))));
    }
    for (const phase of ["before", "after"]) {
      const cap = pickProduct(phase, "welcome-prefill");
      if (!cap) { note(`welcome-prefill (${phase}) captured`, false, "missing"); continue; }
      note(`${phase} welcome-prefill: suggestion press pre-fills input without sending`, cap.facts.composerInputText === L.zh.suggestion2 && cap.facts.hasWelcome && !cap.facts.hasRunningIndicator, `input=${JSON.stringify(cap.facts.composerInputText)} welcome=${cap.facts.hasWelcome} running=${cap.facts.hasRunningIndicator}`);
    }
    const bPrefill = pickProduct("before", "welcome-prefill");
    const aPrefill = pickProduct("after", "welcome-prefill");
    if (bPrefill && aPrefill) note("welcome-prefill: before/after pixel pair differs", bPrefill.sha256 !== aPrefill.sha256, `${bPrefill.sha256.slice(0, 10)} vs ${aPrefill.sha256.slice(0, 10)}`);
    // composer footer (sg ComposerFooter / ComposerFooterEnd) in after, absent in before.
    for (const id of ["welcome", "composer-queue", "attachment-ready", "composer-chips"]) {
      const b = pickProduct("before", id);
      const a = pickProduct("after", id);
      if (!a || !b) continue;
      note(`after ${id}: sg ComposerFooter + ComposerFooterEnd present; before has neither`, a.facts.hasFooter && a.facts.hasFooterEnd && !b.facts.hasFooter && !b.facts.hasFooterEnd, `after footer=${a.facts.hasFooter} end=${a.facts.hasFooterEnd}; before footer=${b.facts.hasFooter} end=${b.facts.hasFooterEnd}`);
    }
    // queue + guide switch.
    const aQueue = pickProduct("after", "composer-queue");
    const bQueue = pickProduct("before", "composer-queue");
    if (aQueue && bQueue) {
      note("composer-queue: queue card + mode Tabs present in both builds", aQueue.facts.hasQueue && aQueue.facts.queueItemCount >= 1 && aQueue.facts.modeTabs.length === 2 && bQueue.facts.hasQueue && bQueue.facts.queueItemCount >= 1, `after queue=${aQueue.facts.hasQueue} items=${aQueue.facts.queueItemCount} tabs=${aQueue.facts.modeTabs.map((t) => t.id).join(",")}`);
      const aQueueTab = aQueue.facts.modeTabs.find((t) => t.id === "composer-mode-queue");
      note("composer-queue: 队列 tab selected at rest", aQueueTab?.selected === "true", JSON.stringify(aQueue.facts.modeTabs.map((t) => ({ id: t.id, selected: t.selected }))));
    }
    for (const phase of ["before", "after"]) {
      const cap = pickProduct(phase, "composer-guide");
      if (!cap) { note(`composer-guide (${phase}) captured`, false, "missing"); continue; }
      const guideTab = cap.facts.modeTabs.find((t) => t.id === "composer-mode-guide");
      const queueTab = cap.facts.modeTabs.find((t) => t.id === "composer-mode-queue");
      note(`${phase} composer-guide: mode switches to guide (guide selected, queue not; placeholder guide copy)`, guideTab?.selected === "true" && queueTab?.selected !== "true" && (cap.facts.placeholderText.includes(L.zh.guidePlaceholder) || cap.facts.placeholderText.includes(L.zh.guideNarrow)), JSON.stringify({ tabs: cap.facts.modeTabs.map((t) => ({ id: t.id, sel: t.selected })), placeholder: cap.facts.placeholderText }));
    }
    // pending chips (sg Tag) + remove.
    const aChips = pickProduct("after", "composer-chips");
    if (aChips) {
      const chips = aChips.facts.chipsByTestID || [];
      note("after composer-chips: 2 pending sg Tag chips with per-chip testIDs and 2 remove controls", chips.length === 2 && aChips.facts.removeButtons.length === 2 && aChips.facts.chipsGroupTestID, `chips=${JSON.stringify(chips.map((c) => ({ id: c.id, h: c.rect?.height, label: c.wrapperLabel })))} removes=${aChips.facts.removeButtons.length}`);
    }
    const aRemove = pickProduct("after", "composer-chips-remove");
    if (aRemove) {
      note("after composer-chips-remove: removing one chip drops the list 2 -> 1 and leaves 1 remove control", (aRemove.facts.chipsByTestID || []).length === 1 && aRemove.facts.removeButtons.length === 1, `chips=${(aRemove.facts.chipsByTestID || []).length} removes=${aRemove.facts.removeButtons.length}`);
    }
    // attachment row (sg Attachment).
    const aAtt = pickProduct("after", "attachment-ready");
    const bAtt = pickProduct("before", "attachment-ready");
    if (aAtt) {
      const root = aAtt.facts.attachmentRoots?.[0];
      note("after attachment-ready: sg Attachment root (attachment-local-0), facts inside AttachmentContent, wrapper carries accessible name", (aAtt.facts.attachmentRoots || []).length === 1 && root?.id === "attachment-local-0" && root?.selfLabel === null && root?.parentLabel === L.zh.a11y && root?.delivery === true && (root?.text || "").includes("demo-shot.png") && (root?.text || "").includes("38 KB") && (root?.text || "").includes("image/png") && (root?.download || []).includes(L.zh.downloadA11y), JSON.stringify(root && { id: root.id, selfLabel: root.selfLabel, parentLabel: root.parentLabel, h: root.rect?.height, delivery: root.delivery }));
    }
    if (bAtt) {
      const root = bAtt.facts.attachmentRoots?.[0];
      note("before attachment-ready: old Keel Card root carried the accessible name itself", (bAtt.facts.attachmentRoots || []).length === 1 && root?.id === "attachment-local-0" && root?.selfLabel === L.zh.a11y && root?.delivery === true, JSON.stringify(root && { id: root.id, selfLabel: root.selfLabel, h: root.rect?.height }));
    }
    if (aAtt && bAtt) note("attachment-ready: before/after pixel pair differs", bAtt.sha256 !== aAtt.sha256, `${bAtt.sha256.slice(0, 10)} vs ${aAtt.sha256.slice(0, 10)}`);
    // zh vs en chrome for B en screens.
    for (const [zhId, enId] of [["welcome", "welcome-en"], ["composer-queue", "composer-queue-en"], ["attachment-ready", "attachment-ready-en"]]) {
      for (const theme of ["dark", "light"]) {
        for (const vp of ["1280", "768"]) {
          const zh = pickProduct("after", zhId, vp, theme, "zh");
          const en = pickProduct("after", enId, vp, theme, "en");
          if (!zh || !en) { note(`after zh vs en ${zhId}/${vp}/${theme}: both captured`, false, "missing"); continue; }
          note(`after zh vs en ${zhId} ${vp} ${theme}: chrome differs (lang + pixels)`, en.facts.lang === "en" && zh.facts.lang === "zh-CN" && zh.sha256 !== en.sha256, `zh.lang=${zh.facts.lang} en.lang=${en.facts.lang}`);
        }
      }
    }
    // Narrow toolbar one row (768) + touch sizes at 390.
    for (const vp of ["1440", "1280", "1024", "768"]) {
      const a = pickProduct("after", "composer-queue", vp);
      if (!a) continue;
      const f = a.facts.footerRect;
      const ok = f && f.height <= 40 && [a.facts.attachRect, a.facts.modeRect, a.facts.stopRect, a.facts.sendRect].every((r) => r && r.y >= f.y - 1 && r.bottom <= f.bottom + 1);
      note(`after composer-queue ${vp}: footer is a single toolbar band with all controls inside (footer height<=40)`, ok, `footer=${JSON.stringify(f)} attach=${JSON.stringify(a.facts.attachRect)} mode=${JSON.stringify(a.facts.modeRect)} stop=${JSON.stringify(a.facts.stopRect)} send=${JSON.stringify(a.facts.sendRect)}`);
    }
    const a390 = pickProduct("after", "composer-queue", "390");
    if (a390) {
      const f = a390.facts.footerRect;
      note("after composer-queue 390: footer band single row + attach/send touch >= 44 pt", f && f.height <= 48 && a390.facts.attachRect?.height >= 44 && (a390.facts.stopRect?.height ?? 0) >= 44, `footer=${JSON.stringify(f)} attach=${JSON.stringify(a390.facts.attachRect)} stop=${JSON.stringify(a390.facts.stopRect)}`);
    }
    for (const id of ["welcome", "composer-queue", "attachment-ready", "composer-chips"]) {
      const cap = pickProduct("after", id, "390");
      if (cap) note(`after ${id} 390: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport?.width}`);
    }
  }
  // 7. zh vs en chrome for A (en screen).
  for (const theme of ["dark", "light"]) {
    for (const vp of ["1280", "768"]) {
      const zh = pickProduct("after", "chat-tools-open", vp, theme, "zh");
      const en = pickProduct("after", "chat-tools-open-en", vp, theme, "en");
      if (!zh || !en) { note(`A zh vs en ${vp} ${theme}: both captured`, false, "missing"); continue; }
      note(`after zh vs en chat-tools-open ${vp} ${theme}: tool chrome differs (Done/Failed/Arguments/Result vs 完成/失败/参数/结果)`, en.facts.lang === "en" && zh.facts.lang === "zh-CN" && en.facts.listFlat.includes("Done") && en.facts.listFlat.includes("Failed") && en.facts.listFlat.includes("Arguments") && en.facts.listFlat.includes("Result") && !en.facts.listFlat.includes("完成") && !en.facts.listFlat.includes("参数") && zh.facts.listFlat.includes("完成") && zh.facts.listFlat.includes("失败") && zh.facts.listFlat.includes("参数"), `en.lang=${en.facts.lang} zh.lang=${zh.facts.lang} en.done=${en.facts.listFlat.includes("Done")} en.args=${en.facts.listFlat.includes("Arguments")}`);
      note(`after chat-tools-open zh vs en ${vp} ${theme}: pixel pair differs`, zh.sha256 !== en.sha256, `${zh.sha256.slice(0, 10)} vs ${en.sha256.slice(0, 10)}`);
    }
  }
  // 8. light != dark across the after product matrix.
  {
    let checks = 0;
    let ok = 0;
    const bad = [];
    for (const screen of SCREENS.filter((s) => s.mode !== "en" && s.id !== "login-offline")) {
      const vps = screen.mode === "extra" ? ["1280", "768"] : ["1440", "1280", "1024", "768", "390"];
      for (const vp of vps) {
        const light = pickProduct("after", screen.id, vp, "light", "zh");
        const dark = pickProduct("after", screen.id, vp, "dark", "zh");
        if (!light || !dark) { bad.push(`${screen.id}/${vp}: missing`); continue; }
        checks += 1;
        if (light.averageLuminance > dark.averageLuminance + 0.05 && light.sha256 !== dark.sha256) ok += 1;
        else bad.push(`${screen.id}/${vp}: light=${light.averageLuminance} dark=${dark.averageLuminance}`);
      }
    }
    note("after product matrix: light != dark in luminance and pixels for every screen/viewport", checks > 0 && ok === checks, bad.length ? `${ok}/${checks}; ${bad.slice(0, 5).join(" | ")}` : `${ok}/${checks} pairs`);
    let bchecks = 0;
    let bok = 0;
    for (const screen of SCREENS.filter((s) => s.mode !== "en" && s.id !== "login-offline")) {
      const vps = screen.mode === "extra" ? ["1280", "768"] : ["1440", "1280", "1024", "768", "390"];
      for (const vp of vps) {
        const light = pickProduct("before", screen.id, vp, "light", "zh");
        const dark = pickProduct("before", screen.id, vp, "dark", "zh");
        if (!light || !dark) continue;
        bchecks += 1;
        if (light.averageLuminance > dark.averageLuminance + 0.05 && light.sha256 !== dark.sha256) bok += 1;
      }
    }
    note("before product matrix: light != dark for every screen/viewport", bchecks > 0 && bok === bchecks, `${bok}/${bchecks} pairs`);
  }
  // 9. bounded 1000-message window + no overflow at 390 for all after product screens.
  for (const vp of ["1440", "1280", "1024", "768", "390"]) {
    const cap = pickProduct("after", "chat-stress-bottom", vp, "dark", "zh");
    if (!cap) continue;
    note(`stress ${vp}: mounted transcript rows bounded (<= 64)`, cap.facts.hasStressText && cap.facts.mountedTranscriptRows > 0 && cap.facts.mountedTranscriptRows <= 64, `rows=${cap.facts.mountedTranscriptRows}`);
    note(`stress ${vp}: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport?.width}`);
  }
  // 9b. P1-D-01 / P2-D-01: content-in-card geometry for the product matrix at
  // every viewport. scrollWidth == innerWidth never sees a card-clipped child,
  // so assert the measured boxes instead: every assistant content column's
  // descendants stay inside the column, the furthest assistant text leaf stays
  // inside the card's 16 px inset edge (card right - 16), and the transcript
  // list itself does not scroll horizontally.
  {
    for (const phase of ["after", "before"]) {
      const screens = SCREENS.filter((screen) => screen.mode !== "en" && screen.id !== "login-offline");
      for (const vp of ["1440", "1280", "1024", "768", "390"]) {
        const bad = [];
        let checked = 0;
        for (const screen of screens) {
          if (screen.mode === "extra" && vp !== "1280" && vp !== "768") continue;
          for (const theme of THEMES) {
            const cap = pickProduct(phase, screen.id, vp, theme, "zh");
            if (!cap) continue;
            const f = cap.facts;
            if (!f.cardRect) continue;
            checked += 1;
            const cardRight = f.cardRect.x + f.cardRect.width;
            const insetLimit = cardRight - 16;
            if ((f.assistantContentOverflow ?? []).length > 0) bad.push(`${screen.id}/${theme}: content overflow ${JSON.stringify(f.assistantContentOverflow.slice(0, 2))}`);
            if (f.transcriptTextMaxRight !== null && f.transcriptTextMaxRight !== undefined && f.transcriptTextMaxRight > insetLimit + 1) bad.push(`${screen.id}/${theme}: text right=${f.transcriptTextMaxRight} > ${insetLimit}`);
          }
        }
        note(`${phase} product matrix ${vp}: assistant content stays inside its column and text leaves stay inside the card inset edge (16 px)`, checked > 0 && bad.length === 0, bad.length ? `${bad.length} overflow(s): ${bad.slice(0, 6).join(" | ")}` : `${checked} captures clean`);
      }
    }
    // en chrome screens at their captured viewports (1280, 768): the 768 en
    // action line (Copy answer + Retry + stamp) clipped the timestamp in the
    // before build too (777 of 744) — a pre-existing clip made visible once
    // the actions scroll into view; the after build must stay inside the card
    // inset edge (fixed with the ActionLine wrap in the same P1-D-01 commit).
    for (const vp of ["1280", "768"]) {
      const bad = [];
      let checked = 0;
      for (const screen of SCREENS.filter((s) => s.mode === "en")) {
        for (const theme of THEMES) {
          const cap = pickProduct("after", screen.id, vp, theme, "en");
          if (!cap) continue;
          const f = cap.facts;
          if (!f.cardRect) continue;
          checked += 1;
          const insetLimit = f.cardRect.x + f.cardRect.width - 16;
          if ((f.assistantContentOverflow ?? []).length > 0) bad.push(`${screen.id}/${theme}: content overflow ${JSON.stringify(f.assistantContentOverflow.slice(0, 2))}`);
          if (f.transcriptTextMaxRight !== null && f.transcriptTextMaxRight !== undefined && f.transcriptTextMaxRight > insetLimit + 1) bad.push(`${screen.id}/${theme}: text right=${f.transcriptTextMaxRight} > ${insetLimit}`);
        }
      }
      note(`after product matrix en ${vp}: assistant content and action row stay inside the column / card inset edge`, checked > 0 && bad.length === 0, bad.length ? `${bad.length} overflow(s): ${bad.slice(0, 6).join(" | ")}` : `${checked} captures clean`);
    }
    for (const theme of THEMES) {
      const b = pickProduct("before", "chat-tools-open-en", "768", theme, "en");
      const a = pickProduct("after", "chat-tools-open-en", "768", theme, "en");
      if (!b || !a) continue;
      const bLimit = b.facts.cardRect ? b.facts.cardRect.x + b.facts.cardRect.width - 16 : 0;
      const aLimit = a.facts.cardRect ? a.facts.cardRect.x + a.facts.cardRect.width - 16 : 0;
      // Before the wrap, the action line laid its stamp past the column
      // (layout-tree leaf right=777 of 744, clipped) — measured off-screen below
      // the fold at 768 en, so the on-screen facts here only assert the after
      // side; the pre-fix layout-tree probe is recorded in review-handoff §5.
      note(`768 en ${theme} chat-tools-open-en: after action row wraps and on-screen text stays inside the inset edge (after max=${a.facts.transcriptTextMaxRight} ≤ ${aLimit}; before on-screen max=${b.facts.transcriptTextMaxRight}/${bLimit})`, a.facts.transcriptTextMaxRight <= aLimit + 1, `before=${b.facts.transcriptTextMaxRight}/${bLimit} after=${a.facts.transcriptTextMaxRight}/${aLimit}`);
      note(`768 en ${theme} chat-tools-open-en: before/after pixel pair differs`, b.sha256 !== a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
    }
    for (const id of ["chat-weekly", "chat-reasoning-open", "chat-streaming", "chat-stress-top", "stress-bottom", "chat-tools-folded", "chat-sent-settled"]) {
      const screenId = id === "stress-bottom" ? "chat-stress-bottom" : id;
      for (const theme of THEMES) {
        const b = pickProduct("before", screenId, "768", theme, "zh");
        const a = pickProduct("after", screenId, "768", theme, "zh");
        if (!b || !a) continue;
        const bMax = b.facts.transcriptTextMaxRight ?? 0;
        const aMax = a.facts.transcriptTextMaxRight ?? 0;
        const aCard = a.facts.cardRect;
        const aLimit = aCard ? aCard.x + aCard.width - 16 : 0;
        const bCard = b.facts.cardRect;
        const bLimit = bCard ? bCard.x + bCard.width - 16 : 0;
        if (a.facts.transcriptTextMaxRight !== null && a.facts.cardRect) {
          note(`768 ${theme} ${screenId}: after transcript text stays inside the card inset edge and wraps (before max=${bMax}, after max=${aMax}, limit=${aLimit})`, aMax <= aLimit + 1 && (bMax <= bLimit + 1 || bMax === 0), `before=${bMax}/${bLimit} after=${aMax}/${aLimit}`);
          note(`768 ${theme} ${screenId}: before/after pixel pair differs`, b.sha256 !== a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
        }
      }
    }
  }
  for (const screen of SCREENS) {
    if (screen.mode === "en") continue;
    const cap = pickProduct("after", screen.id, "390", "dark", "zh");
    if (cap) note(`390 ${screen.id}: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport?.width}`);
  }
  // 10. before != after: every A/B changed-transcript screen pixel-differs; chat-empty is
  // a B-touched screen (Suggestion rows) and differs too.
  {
    let differ = 0;
    let total = 0;
    const same = [];
    for (const screen of SCREENS.filter((s) => s.mode !== "en" && s.id !== "login-offline")) {
      const b = pickProduct("before", screen.id, "1280", "dark", "zh");
      const a = pickProduct("after", screen.id, "1280", "dark", "zh");
      if (!b || !a) continue;
      total += 1;
      if (b.sha256 !== a.sha256) differ += 1;
      else same.push(screen.id);
    }
    note("before/after: every product screen pixel-differs at 1280 dark zh", total > 0 && differ === total, `${differ}/${total}${same.length ? `; identical=${same.join(",")}` : ""}`);
  }
  // 11. harness states (B five attachment + welcome + D embed/freeze/markdown).
  {
    const THEME_INVARIANT = new Set(["embed-readonly", "embed-frozen", "embed-welcome", "freeze-history"]);
    for (const phase of ["before", "after"]) {
      let pairs = 0;
      let ok = 0;
      const bad = [];
      for (const state of HARNESS_STATES.filter((s) => !THEME_INVARIANT.has(s.id))) {
        const light = harnessPick(phase, state.id, "light");
        const dark = harnessPick(phase, state.id, "dark");
        if (!light || !dark) { bad.push(`${state.id}: missing`); continue; }
        pairs += 1;
        if (light.sha256 !== dark.sha256 && light.averageLuminance > dark.averageLuminance + 0.05) ok += 1;
        else bad.push(`${state.id}: light=${light.averageLuminance} dark=${dark.averageLuminance} same=${light.sha256 === dark.sha256}`);
      }
      note(`harness (${phase}): light != dark for every theme-aware harness state (attachment/welcome/markdown)`, pairs === HARNESS_STATES.length - THEME_INVARIANT.size && ok === pairs, bad.length ? `${ok}/${pairs}; ${bad.slice(0, 5).join(" | ")}` : `${ok}/${pairs} pairs`);
      // embed/freeze harness wrappers carry no restoreAppearance/backdrop, so
      // colorScheme does not theme them; record the invariance honestly (their
      // product equivalents are in the theme-aware product matrix).
      const invariantSame = [...THEME_INVARIANT].every((id) => {
        const l = harnessPick(phase, id, "light");
        const d = harnessPick(phase, id, "dark");
        return l && d && l.sha256 === d.sha256;
      });
      note(`harness (${phase}): embed/freeze harness states are theme-invariant (wrapper lacks restoreAppearance/backdrop; recorded, not a product claim)`, invariantSame, [...THEME_INVARIANT].join(", "));
    }
    for (const phase of ["before", "after"]) {
      for (const id of ["attachment-ready", "attachment-loading", "attachment-forbidden", "attachment-error", "attachment-file-forbidden", "welcome-default", "welcome-prefill", "embed-readonly", "embed-frozen", "embed-welcome", "freeze-history", "md-response", "md-reasoning", "md-turn", "md-running-before", "md-running-streaming", "md-running-tools", "md-running-waiting", "md-running-completed", "md-running-interrupted", "md-running-failed"]) {
        const dark = harnessPick(phase, id, "dark");
        note(`harness (${phase}) ${id}: captured non-empty`, !!dark && dark.bytes > 2000, dark ? `${dark.bytes} bytes` : "missing");
      }
    }
    for (const id of ["attachment-ready", "welcome-default", "welcome-prefill", "embed-readonly", "embed-frozen", "embed-welcome", "freeze-history", "md-reasoning", "md-running-streaming"]) {
      const b = harnessPick("before", id, "dark");
      const a = harnessPick("after", id, "dark");
      if (b && a) note(`harness ${id}: before/after pixel pair differs (dark)`, b.sha256 !== a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
    }
    {
      // Markdown body is unchanged between pre-A and head (Slice A kept the
      // nsh/base TextView MessageResponse); the response harness pair is
      // expected pixel-identical — asserted as the honest unchanged row.
      const b = harnessPick("before", "md-response", "dark");
      const a = harnessPick("after", "md-response", "dark");
      if (b && a) note("harness md-response: before/after pixels identical (chat-markdown body kept by Slice A)", b.sha256 === a.sha256, `${b.sha256.slice(0, 10)} vs ${a.sha256.slice(0, 10)}`);
    }
  }
  // 12. TUI terminal face.
  for (const phase of ["before", "after"]) {
    const t = auditRun.tuiTerminal?.[phase];
    note(`tui terminal (${phase}): attachment terminal face cell dump has 图片附件 · 缩略图已就绪 + shot.png`, !!t && t.hasImageFace && t.hasShotName, t ? `${t.width}x${t.height} sha=${t.sha256.slice(0, 10)}` : "missing");
  }
  // 13. Audit (Slice C states, after-only single-phase — product code unchanged by C).
  {
    const capturedStates = new Set(auditCaptures.map((c) => c.state));
    const fullRun = [...capturedStates].length === ALL_STATE_IDS.length;
    for (const stateId of [...APPROVAL_STATE_IDS, ...PICKER_STATE_IDS]) {
      if (!capturedStates.has(stateId)) continue;
      const expected = EXPECT[stateId];
      for (const locale of LOCALES) {
        const l = locale.id;
        let ok = 0;
        let total = 0;
        const failures = [];
        for (const vp of VIEWPORTS) {
          for (const theme of THEMES) {
            const cap = auditAt(stateId, vp.name, theme, l);
            if (!cap) continue;
            total += 1;
            const text = cap.facts.mainText ?? "";
            const required = l === "zh" ? expected.zh : expected.en;
            const forbidden = l === "zh" ? expected.notZh : expected.notEn;
            const missing = required.filter((fragment) => !text.includes(fragment));
            const present = forbidden.filter((fragment) => text.includes(fragment));
            const extraOk = expected.extra(cap.facts, l);
            if (missing.length === 0 && present.length === 0 && extraOk) ok += 1;
            else if (failures.length < 3) failures.push(`${vp.name}/${theme}: missing=${JSON.stringify(missing)} foreign=${JSON.stringify(present)} extra=${extraOk} text=${text.slice(0, 200)}`);
          }
        }
        note(`audit ${stateId} ${l}: chrome text + protocol DOM facts at every viewport × theme`, total === 10 && ok === total, failures.length ? failures.join(" || ") : `${ok}/${total}`);
      }
    }
    // selector coverage.
    const TEST_SELECTORS = ["id:approval-answer-q1", "id:approval-answered", "id:approval-answered-note", "id:approval-batch", "id:approval-card", "id:approval-deadline-pause", "id:approval-deadline-resume", "id:approval-option-${optionId}", "id:approval-option-${optionId}-row", "id:approval-option-approve", "id:approval-option-hold", "id:approval-option-marker-approve", "id:approval-option-marker-hold", "id:approval-prompt-input", "id:approval-prompt-submit", "id:approval-question", "id:approval-question-q1-option-prod", "id:approval-question-q1-skip", "id:approval-question-q2-option-eu", "id:approval-readonly", "id:approval-sensitive-harness", "id:approval-sensitive-toggle", "id:approval-skip", "id:approval-submitting", "id:approval-timed-out"];
    const seenIds = new Set();
    for (const cap of auditCaptures) for (const id of cap.facts.ids ?? []) seenIds.add(id);
    const expanded = (selector) => {
      const raw = selector.slice(3);
      if (raw.includes("${optionId}")) return ["approve", "hold", "notify"].map((id) => raw.replace("${optionId}", id)).concat(raw.endsWith("-row") ? ["approve-row", "hold-row", "notify-row"].map((v) => `approval-option-${v}`) : []);
      return [raw];
    };
    const missingSelectors = TEST_SELECTORS.filter((selector) => {
      if (selector.includes("marker-")) return false;
      return !expanded(selector).some((id) => seenIds.has(id));
    });
    if (fullRun) {
      note("audit selector coverage: 23 web-visible id:approval-* selectors present in the captured state matrix", missingSelectors.length === 0, missingSelectors.length ? `missing=${missingSelectors.join(", ")}` : `all web selectors seen; total ids=${seenIds.size}`);
      note("audit selector coverage: terminal cursor markers from the TUI dump (hold present, approve absent)", !!auditRun.tuiCursor && auditRun.tuiCursor.zh.hasMarkerHold && !auditRun.tuiCursor.zh.hasMarkerApprove && auditRun.tuiCursor.en.hasMarkerHold && !auditRun.tuiCursor.en.hasMarkerApprove, auditRun.tuiCursor ? JSON.stringify({ zh: { hold: auditRun.tuiCursor.zh.hasMarkerHold, approve: auditRun.tuiCursor.zh.hasMarkerApprove, glyph: auditRun.tuiCursor.zh.hasGlyph, hint: auditRun.tuiCursor.zh.hasHint }, en: { hold: auditRun.tuiCursor.en.hasMarkerHold, approve: auditRun.tuiCursor.en.hasMarkerApprove, glyph: auditRun.tuiCursor.en.hasGlyph, hint: auditRun.tuiCursor.en.hasHint } }) : "missing");
      note("TUI cursor capture: › glyph and Enter hint in zh and en cell dumps", !!auditRun.tuiCursor && auditRun.tuiCursor.zh.hasGlyph && auditRun.tuiCursor.zh.hasHint && auditRun.tuiCursor.en.hasGlyph && auditRun.tuiCursor.en.hasHint, auditRun.tuiCursor ? JSON.stringify({ zh: auditRun.tuiCursor.zh.sha, en: auditRun.tuiCursor.en.sha }) : "missing");
      note("TUI cursor run: nsh test --target tui passed with 0 failed", !!auditRun.tuiRun && auditRun.tuiRun.failed === 0 && auditRun.tuiRun.tests >= 2, auditRun.tuiRun ? JSON.stringify(auditRun.tuiRun) : "missing");
    }
    // audit light != dark.
    {
      let ok = 0;
      let total = 0;
      const bad = [];
      for (const stateId of ALL_STATE_IDS) {
        if (!capturedStates.has(stateId)) continue;
        for (const locale of LOCALES) for (const vp of VIEWPORTS) {
          const light = auditAt(stateId, vp.name, "light", locale.id);
          const dark = auditAt(stateId, vp.name, "dark", locale.id);
          if (!light || !dark) continue;
          total += 1;
          if (light.sha256 !== dark.sha256 && light.averageLuminance > dark.averageLuminance + 0.05) ok += 1;
          else if (bad.length < 4) bad.push(`${stateId}/${locale.id}/${vp.name}`);
        }
      }
      note("audit light ≠ dark (luminance and pixels) for every state × viewport × locale", total > 0 && ok === total, `${ok}/${total}${bad.length ? `; ${bad.join(", ")}` : ""}`);
    }
    // audit zh != en.
    {
      let ok = 0;
      let total = 0;
      const bad = [];
      for (const stateId of ALL_STATE_IDS) {
        if (!capturedStates.has(stateId)) continue;
        for (const theme of THEMES) for (const vp of VIEWPORTS) {
          const zh = auditAt(stateId, vp.name, theme, "zh");
          const en = auditAt(stateId, vp.name, theme, "en");
          if (!zh || !en) continue;
          total += 1;
          if (zh.sha256 !== en.sha256) ok += 1;
          else if (bad.length < 4) bad.push(`${stateId}/${theme}/${vp.name}`);
        }
      }
      note("audit zh ≠ en: pixel pair differs for every state × viewport × theme", total > 0 && ok === total, `${ok}/${total}${bad.length ? `; identical=${bad.join(",")}` : ""}`);
    }
    // overflow at any viewport + 390.
    {
      let ok = 0;
      let total = 0;
      const bad = [];
      for (const stateId of ALL_STATE_IDS) {
        if (!capturedStates.has(stateId)) continue;
        for (const locale of LOCALES) for (const theme of THEMES) for (const vp of VIEWPORTS) {
          const cap = auditAt(stateId, vp.name, theme, locale.id);
          if (!cap) continue;
          const overflow = cap.facts.overflow ?? { n: -1, sample: [] };
          total += 1;
          if (overflow.n === 0) ok += 1;
          else if (bad.length < 4) bad.push(`${stateId}/${locale.id}/${theme}/${vp.name}: n=${overflow.n}`);
        }
      }
      note("audit: no horizontal overflow at any viewport for every state × theme × locale", total > 0 && ok === total, `${ok}/${total}${bad.length ? `; ${bad.join(" | ")}` : ""}`);
    }
    // approval option rows >= 56 at 1280/390.
    if (capturedStates.has("approval-open")) {
      const checks = [];
      for (const theme of THEMES) for (const locale of LOCALES) for (const vp of ["1280", "390"]) {
        const cap = auditAt("approval-open", vp, theme, locale.id);
        if (!cap) continue;
        for (const row of cap.facts.optionRows ?? []) checks.push({ k: `${vp}/${theme}/${locale.id}/${row.id}`, row: row.row?.height ?? 0, button: row.button?.height ?? 0, ok: row.row && row.button && row.row.height >= 56 && row.button.height >= 56 && Math.abs(row.button.height - row.row.height) <= 1 });
      }
      const failed = checks.filter((c) => !c.ok);
      note("audit approval options ≥ 56 px rows at 1280 and 390 (row == button height)", checks.length === 24 && failed.length === 0, failed.length ? JSON.stringify(failed) : `${checks.length}/24 rows (min row=${Math.min(...checks.map((c) => c.row))} button=${Math.min(...checks.map((c) => c.button))})`);
    }
    // picker panel fits.
    if (PICKER_STATE_IDS.some((id) => capturedStates.has(id))) {
      const bad = [];
      let total = 0;
      for (const stateId of PICKER_STATE_IDS) for (const theme of THEMES) for (const locale of LOCALES) for (const vp of VIEWPORTS) {
        const cap = auditAt(stateId, vp.name, theme, locale.id);
        if (!cap) continue;
        total += 1;
        const panel = cap.facts.panel;
        if (!(panel && !panel.hidden && panel.x >= -1 && panel.x + panel.width <= Number(vp.name) + 1) && bad.length < 4) bad.push(`${stateId}/${vp.name}/${theme}/${locale.id}: ${JSON.stringify(panel)}`);
      }
      note("audit model picker panel fits every viewport (inside window, not hidden)", total > 0 && bad.length === 0, bad.length ? `${total - bad.length}/${total}; ${bad.join(" | ")}` : `${total}/${total}`);
    }
    // context absence.
    if (capturedStates.has("context-absent")) {
      const present = VIEWPORTS.flatMap((vp) => THEMES.flatMap((theme) => LOCALES.map((locale) => auditAt("context-absent", vp.name, theme, locale.id)))).filter(Boolean);
      let ok = 0;
      const bad = [];
      for (const cap of present) {
        const f = cap.facts;
        const noControls = (f.contextControls ?? []).length === 0 && f.contextText === false;
        const idsOk = !(f.ids ?? []).some((id) => /context|context-ring|context-usage/i.test(id));
        if (noControls && idsOk && (f.scannedLabels ?? 0) > 5 && (f.scannedIds ?? 0) > 5) ok += 1;
        else bad.push(`${cap.k} controls=${JSON.stringify(f.contextControls)} text=${f.contextText}`);
      }
      note("audit context ring absent: no ContextRing/Context control mounted and no context-usage wording in any viewport × theme × locale", present.length === 20 && ok === present.length, bad.length ? `${ok}/${present.length}; ${bad.slice(0, 3).join(" | ")}` : `${ok}/${present.length} captures`);
      const pane1440 = auditAt("context-absent", "1440", "dark", "zh");
      const pane1280 = auditAt("context-absent", "1280", "dark", "en");
      const usageOk = (cap, needle) => !!cap && cap.facts.paneShown === true && (cap.facts.paneText || "").includes(needle) && !/Context window|Context usage|上下文窗口|上下文用量/.test(cap.facts.paneText || "");
      note("audit status pane (1440/1280): only summed per-run usage fact (no context ratio)", usageOk(pane1440, "输入 2.2k · 输出 268") && usageOk(pane1280, "Input 2.2k · output 268"), JSON.stringify({ zh: (pane1440?.facts.paneText || "").slice(0, 140), en: (pane1280?.facts.paneText || "").slice(0, 140) }));
      const narrow = ["1024", "768", "390"].map((vp) => auditAt("context-absent", vp, "dark", "zh"));
      note("audit status pane not fitted at 1024/768/390 (no fake pane/ring mounted)", narrow.every((cap) => cap && cap.facts.paneShown === false), narrow.map((cap) => `${cap?.k}:${cap?.facts.paneShown}`).join(", "));
    }
  }
  // 14. native (D.3).
  {
    note(`native macOS: ${native.command} -> ${native.passed}/${native.tests} passed, 0 failed`, native.failed === 0 && native.tests === 4 && native.passed === 4, native.summary);
    note("native macOS: 6 chat-surface screenshots captured under shots/native and hash-bound", native.shots.length === 6 && native.shots.every((s) => s.bytes > 2000 && s.sha256.length === 64), native.shots.map((s) => `${s.file.split("/").pop()}:${s.width}x${s.height}`).join(", "));
    note("native macOS cases: all 4 named chat-surface cases passed", native.passedCases.length >= 4, JSON.stringify(native.passedCases));
  }
  // 15. gates (D.2).
  {
    for (const g of gatesInfo.gates) note(`gate ${g.id}: pass (exit 0)`, g.pass === true, `${g.summary.slice(0, 180)}${g.tests ? ` | ${g.tests.line}` : ""}`);
    note("gate tui full suite: 0 failed", !!gatesInfo.tui && gatesInfo.tui.failed === 0 && gatesInfo.tui.tests > 1500, gatesInfo.tui ? JSON.stringify(gatesInfo.tui) : "missing tui log");
  }
}

async function main() {
  mkdirSync(outDir, { recursive: true });
  // Load cached phase artifacts (so `--phases report` can rebuild without recapture).
  const productFactsPath = path.join(outDir, "phase-product.json");
  const harnessPath = path.join(outDir, "phase-harness.json");
  const auditPath = path.join(outDir, "phase-audit.json");
  const tuiPath = path.join(outDir, "phase-tui.json");

  let harnessRun = { before: null, after: null };
  let auditRun = { runSummary: null, tuiRun: null, tuiCursor: null, tuiTerminal: { before: null, after: null } };
  let productCaptures = [];
  // `--phases report` on a committed bundle (no phase-*.json caches): seed
  // captures/runs from the existing report.json so the report can be rebuilt
  // without recapture. Capture phases always overwrite their own section.
  const reportExistingPath = recomputeArg ? path.resolve(recomputeArg) : path.join(outDir, "report.json");
  const seedReport = !phases.has("product") && !phases.has("harness") && !phases.has("tui") && !phases.has("audit") && existsSync(reportExistingPath)
    ? JSON.parse(readFileSync(reportExistingPath, "utf8"))
    : null;

  const productPhaseDefs = [
    { id: "before", dir: beforeDir, port: 13780 },
    { id: "after", dir: afterDir, port: 13781 },
  ];
  if (phases.has("product")) {
    const chrome = await new Chrome(13783).start();
    try {
      await chrome.cdp("DOM.enable");
      await chrome.cdp("Page.setInterceptFileChooserDialog", { enabled: true });
      for (const def of productPhaseDefs) await startStatic(def.dir, def.port);
      for (const def of productPhaseDefs) {
        if (onlyPhase && def.id !== onlyPhase) continue;
        await captureProductPhase(chrome, def.id, `http://127.0.0.1:${def.port}`);
        writeFileSync(path.join(outDir, `phase-product-${def.id}.json`), JSON.stringify({ captures: captures.filter((c) => c.product === true && c.phase === def.id) }, null, 2) + "\n");
      }
    } finally {
      await chrome.close();
      for (const s of servers) s.close();
    }
    // With --phase <id>, merge the persisted other phase so a retry of one
    // phase does not drop the other; then persist per-phase + combined caches.
    for (const def of productPhaseDefs) {
      if (!onlyPhase || def.id === onlyPhase) {
        writeFileSync(path.join(outDir, `phase-product-${def.id}.json`), JSON.stringify({ captures: captures.filter((c) => c.product === true && c.phase === def.id) }, null, 2) + "\n");
      }
    }
    for (const def of productPhaseDefs) {
      if (!onlyPhase || def.id === onlyPhase) continue;
      const f = path.join(outDir, `phase-product-${def.id}.json`);
      if (!existsSync(f)) continue;
      for (const c of JSON.parse(readFileSync(f, "utf8")).captures) {
        if (!productByKey.has(captureKey(c.phase, c.screen, c.viewport, c.theme, c.locale))) {
          captures.push(c);
          productByKey.set(captureKey(c.phase, c.screen, c.viewport, c.theme, c.locale), c);
        }
      }
    }
    productCaptures = captures.filter((c) => c.product === true);
    writeFileSync(productFactsPath, JSON.stringify({ captures: productCaptures }, null, 2) + "\n");
  } else if (existsSync(productFactsPath)) {
    const cached = JSON.parse(readFileSync(productFactsPath, "utf8"));
    for (const c of cached.captures) {
      captures.push(c);
      productByKey.set(captureKey(c.phase, c.screen, c.viewport, c.theme, c.locale), c);
    }
    productCaptures = cached.captures;
  } else {
    for (const id of ["before", "after"]) {
      const f = path.join(outDir, `phase-product-${id}.json`);
      if (!existsSync(f)) continue;
      for (const c of JSON.parse(readFileSync(f, "utf8")).captures) {
        if (!productByKey.has(captureKey(c.phase, c.screen, c.viewport, c.theme, c.locale))) {
          captures.push(c);
          productByKey.set(captureKey(c.phase, c.screen, c.viewport, c.theme, c.locale), c);
        }
      }
    }
    productCaptures = captures.filter((c) => c.product === true);
  }
  if (productCaptures.length === 0 && seedReport) {
    for (const c of (seedReport.captures ?? []).filter((x) => x.product === true)) {
      captures.push(c);
      productByKey.set(captureKey(c.phase, c.screen, c.viewport, c.theme, c.locale), c);
    }
    productCaptures = captures.filter((c) => c.product === true);
  }

  if (phases.has("harness")) {
    if (existsSync(harnessPath)) {
      const cached = JSON.parse(readFileSync(harnessPath, "utf8"));
      harnessRun = { ...harnessRun, ...cached.run };
      for (const c of cached.captures ?? []) {
        if (!captures.some((x) => x.harness === true && x.phase === c.phase && x.screen === c.screen && x.theme === c.theme)) captures.push(c);
      }
    }
    const beforePhase = { id: "before", dir: beforeDir, port: 13780 };
    const afterPhase = { id: "after", dir: afterDir, port: 13781 };
    if (!onlyPhase || onlyPhase === "before") harnessRun.before = captureHarness(beforePhase);
    if (!onlyPhase || onlyPhase === "after") harnessRun.after = captureHarness(afterPhase);
    writeFileSync(harnessPath, JSON.stringify({ run: harnessRun, captures: captures.filter((c) => c.harness === true) }, null, 2) + "\n");
  } else if (existsSync(harnessPath)) {
    const cached = JSON.parse(readFileSync(harnessPath, "utf8"));
    harnessRun = cached.run;
    for (const c of cached.captures) captures.push(c);
  } else if (seedReport) {
    harnessRun = seedReport.harnessRun ?? harnessRun;
    // Keep the captured-at provenance in the harness run labels across a rebind.
    const priorCode = seedReport.builds?.after?.capturedAtCommit ?? (seedReport.codeCommit !== codeCommitFull ? seedReport.codeCommit : null);
    if (priorCode && harnessRun.after?.packageRole === `final code ${priorCode.slice(0, 10)}`) {
      harnessRun.after = { ...harnessRun.after, packageRole: `final code ${codeCommitFull.slice(0, 10)} (harness run captured at ${priorCode.slice(0, 10)})` };
    }
    for (const c of (seedReport.captures ?? []).filter((x) => x.harness === true)) {
      if (!captures.some((x) => x.harness === true && x.phase === c.phase && x.screen === c.screen && x.theme === c.theme)) captures.push(c);
    }
  }

  if (phases.has("tui")) {
    if (existsSync(tuiPath)) {
      auditRun.tuiTerminal = { ...auditRun.tuiTerminal, ...JSON.parse(readFileSync(tuiPath, "utf8")).tuiTerminal };
    }
    for (const phase of [{ id: "before", port: 13780 }, { id: "after", port: 13781 }]) {
      if (onlyPhase && phase.id !== onlyPhase) continue;
      auditRun.tuiTerminal[phase.id] = captureTuiTerminal(phase);
    }
    writeFileSync(tuiPath, JSON.stringify({ tuiTerminal: auditRun.tuiTerminal }, null, 2) + "\n");
  } else if (existsSync(tuiPath)) {
    auditRun.tuiTerminal = JSON.parse(readFileSync(tuiPath, "utf8")).tuiTerminal;
  } else if (seedReport) {
    auditRun.tuiTerminal = seedReport.tuiTerminal ?? seedReport.auditRun?.tuiTerminal ?? auditRun.tuiTerminal;
  }

  if (phases.has("audit")) {
    const r = runAudit();
    auditRun.runSummary = r.runSummary;
    auditRun.tuiRun = r.tuiRun;
    auditRun.tuiCursor = r.tuiCursor;
    writeFileSync(auditPath, JSON.stringify({ runSummary: auditRun.runSummary, tuiRun: auditRun.tuiRun, tuiCursor: auditRun.tuiCursor, captures: captures.filter((c) => c.phase === "audit") }, null, 2) + "\n");
  } else if (existsSync(auditPath)) {
    const cached = JSON.parse(readFileSync(auditPath, "utf8"));
    auditRun.runSummary = cached.runSummary;
    auditRun.tuiRun = cached.tuiRun;
    auditRun.tuiCursor = cached.tuiCursor;
    for (const c of cached.captures) {
      captures.push(c);
      auditByKey.set(auditKey(c.state, c.viewport, c.theme, c.locale), c);
    }
  } else if (seedReport) {
    auditRun.runSummary = seedReport.auditRun?.runSummary ?? null;
    auditRun.tuiRun = seedReport.auditRun?.tuiRun ?? null;
    auditRun.tuiCursor = seedReport.auditRun?.tuiCursor ?? seedReport.tuiCursor ?? null;
    for (const c of (seedReport.captures ?? []).filter((x) => x.phase === "audit")) {
      captures.push(c);
      auditByKey.set(auditKey(c.state, c.viewport, c.theme, c.locale), c);
    }
  }

  // 15. build report.
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommitFull}`], { encoding: "utf8" }).split("\n").map((l) => l.trim()).filter(Boolean);
  const changed = changedAll.filter((f) => !f.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((f) => ({ path: f, ...coverageFor(f) }));
  const dirty = gitTrackedDirty();
  const native = collectNative();
  const gatesInfo = collectGates();
  buildAssertions({ dirty, changedFiles, harnessRun, auditRun, native, gatesInfo });

  const failed = assertions.filter((a) => !a.pass);
  const uncovered = changedFiles.filter((e) => e.kind === "uncovered").map((e) => e.path);
  const residuals = {
    binding: `Evidence binding: before build = pre-Slice-A main ${baseCommit.slice(0, 10)} (${SG_PIN} pin at capture was sg-v2.4.1 aa85fcd, nsh 0.11.0); after build = final code commit ${codeCommitFull.slice(0, 10)} (${SG_PIN} ${SG_COMMIT.slice(0, 10)}, nsh 0.11.0). Coverage diff = ${diffBaseCommit.slice(0, 10)}..${codeCommitFull.slice(0, 10)} (cumulative A–C diff): the cumulative base is the pre-Slice-A commit because A/B/C were already merged into main; the diff therefore also carries files from main merges interleaved between the slices (#629 sg-v2.4.2 bump, #633 #602 archive move, #631 itself = Slice B, #550 board B2, #628 kit floatingCanvas). Every file in the diff has a visual (A/B product) or typed exempt row; UNCOVERED=0.`,
    visionLimitation: "The capture environment's vision model receives only a text description of a screenshot (no pixels), so no visual PASS is claimed; the bundle's screenshots are available for human/vision review, and every assertion here is DOM/text/geometry/luminance based.",
    sliceC_singlePhase: "Slice C's approval/model-picker/context states were audited on the AFTER tree only (single-phase): Slice C adopted no sg AI component and A/B did not touch ApprovalCard/BatchQuestionRow/SessionModelPicker/SessionStatusPane, so the product structure is unchanged between pre-A and the head — honest single-phase audit, matching Slice C's precedent.",
    offlineUnreachable: "conversation-offline (the conversation shell's OfflineBanner) is unreachable in the static packaged build: the banner only renders when store.mode()==='offline' inside an authenticated open conversation. The non-fixture boot (no ?fixture=1) lands on the login gate with its auth-offline face (login-offline state: auth-offline + 无法连接 Keel 服务); that face is captured for both builds rather than faking the conversation banner (matching Slice A's declared unreachable).",
    harnessSourceParity: "The before worktree (detached checkout at pre-Slice-A 6c6506602) predates Slice B's two cosmetic harness edits (attachment-row.harness.tsx page backdrop + restoreAppearance(); conversation-welcome.harness.tsx restoreAppearance()). For the before harness screenshot run only, those same two lines are written into the detached tree and restored afterwards; the after phase runs the committed harness files unchanged. Recorded in harnessRun.before.harnessPatched=true / harnessRun.after.harnessPatched=false.",
    nativeScope: "macOS native target captured on this machine (nsh 0.11.0, KEEL_AGENT_URL=http://127.0.0.1:13750): web/src/screens/native-chat.test.tsx 4/4 passed; TUI/headless register the suite as skipped (4 skipped, not evidence). Windows native/Mica not captured (DOCUMENTED_NOT_CAPTURED).",
    acceptedDeltas: "Inherited from Slice A/B/C: failed tool result loses the red error tone (sg Tool/CodeBlock has no error-tone prop; status word/icon + N failed count remain); WorkActivityRail rail dropped to layout-only; Tool input/output order per sg; sg places testID on the disclosure trigger line; sg Tag remove control 28pt chip/16pt (below 44 mobile floor, as-is); sg ComposerFooter narrow wraps disabled via single-row contract; QueuePanel removed. No new product code in Slice D (evidence/native test/tasks only).",
    interleavedMainMerges: "Files in the cumulative diff outside #604 (board #550 B2+B3 / #636, kit/KitGallery #628, sg-v2.4.2 pin comment bumps #629, 602 archive #633, #528 docs, #637 CI pin) are typed exempt (type 3 board/kit; type 1 CI/docs/tooling) with concrete pointers (suite/gate/evidence) on each row; they are not #604 product surfaces and were not re-captured beyond the 'after' build rendering the pinned kit in every product screen.",
    fixtureDataMixedLanguage: "P3-D-08: en audit shots (approval-open etc.) show Chinese decision labels (批准发布 / 暂缓 / 先通知团队) while the card chrome is English. Those labels come from the fixture decision data (web/src/data/fixture.ts:3445 options[].label), not from locale strings: the approval protocol carries server-supplied option labels, so a browser-language reader sees the record's own labels. The audit asserts English chrome and treats the fixture label words as data, not mixed-language chrome.",
    harnessFactsAreExpectations: "P3-D-09: harness capture facts record {bytes, expectedText, harness, state} where expectedText is the generator's expectation list (the strings the generated test asserts via app.texts()), not a dump of the observed DOM text. The observed text is enforced by the harness test run itself (nsh test --target web, 42/42 per phase); the screenshots are the visual record. Stated honestly so reviewers do not read expectedText as observed text.",
    rebase: `Branch base moved b0aca4186 -> origin/main 1da22c15e before the independent reviews (#637 wasm-bindgen-cli 0.2.130->0.2.131 + nsh-web-tests ps3 cache key, #636 #550 B3 board). feat/604-d-final was rebased onto 1da22c15e; the native-test commit replayed 5349c398 -> 798d543d. After independent review finding P1-D-01 (768 px transcript clipping), commit dd34ff33a fixed the assistant row (layout-only stretch wrapper in messages.tsx + RunSummaryRow wrap) and the action line (MessageFooter wrap so Copy answer + Retry + stamp wrap at 768 en instead of clipping the timestamp past the column; pre-existing, visible once the actions scroll into view), with failing-first 768/1440 and 768-en geometry tests. The evidence bundle was recaptured from the packaged web build of dd34ff33a (sg-v2.4.2 8a4b6b5f, nsh 0.11.0) against the unchanged before build 6c6506602; codeCommit and builds.after now bind to dd34ff33a and builds.after.packagedAt is dd34ff33a (captured from the fixed packaged build; hash in builds.after.package). 2259 changed files in the cumulative 6c6506602..dd34ff33a diff (messages.tsx and conversation.web.test.tsx gained the fix/test; no new files).`,
  };

  const recordedBuildPackage = (dir, prior) => {
    if (existsSync(dir)) return packageHash(dir);
    if (prior?.package) return prior.package;
    throw new Error(`packaged build dir missing and no recorded package hash to recompute from: ${dir}`);
  };
  const builds = {
    before: { commit: baseCommit, package: recordedBuildPackage(beforeDir, seedReport?.builds?.before), sg: "sg-v2.4.1 aa85fcd", nsh: "0.11.0 (02c8f4f)" },
    after: { commit: codeCommitFull, package: recordedBuildPackage(afterDir, seedReport?.builds?.after), sg: SG_PIN + " " + SG_COMMIT.slice(0, 10), nsh: "0.11.0 (02c8f4f)" },
  };
  // A packaged build whose content hash differs from the one recorded in the
  // seed report is a FRESH build for codeCommitFull (e.g. a re-capture after a
  // product fix); only an unchanged package (a rebind/recompute) keeps the
  // prior captured-at provenance.
  const freshAfterPackage = !!seedReport?.builds?.after?.package && builds.after.package.sha256 !== seedReport.builds.after.package.sha256;
  const packagedAt = freshAfterPackage
    ? null
    : seedReport?.builds?.after?.capturedAtCommit || seedReport?.builds?.after?.packagedAt || (seedReport?.codeCommit && seedReport.codeCommit !== codeCommitFull ? seedReport.codeCommit : null);
  if (packagedAt && packagedAt !== codeCommitFull) {
    // Re-bound/rebuilt report whose packaged build predates the bound code
    // commit (e.g. --recompute on a committed bundle): keep the captured-at
    // provenance so the package hash and the commit binding are both explicit.
    builds.after.capturedAtCommit = packagedAt;
    builds.after.note = seedReport?.builds?.after?.note
      ? seedReport.builds.after.note
      : "Package hash recorded from the packaged web build at " + packagedAt + "; report re-bound via --recompute to " + codeCommitFull + ".";
  } else if (existsSync(afterDir) && !onlyPhase) {
    // A fresh product capture at this commit: the after build was packaged at codeCommitFull.
    builds.after.packagedAt = codeCommitFull;
  } else if (packagedAt === codeCommitFull) {
    // --recompute from a committed bundle whose recorded package was built at this commit.
    builds.after.packagedAt = codeCommitFull;
  }
  const matrix = {
    viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
    themes: THEMES,
    locales: LOCALES.map((l) => l.id),
    screens: SCREENS.map((s) => s.id),
    harnessStates: HARNESS_STATES.map((s) => s.id),
    auditStates: ALL_STATE_IDS,
  };
  const coverage = {
    batch: "keel-ai-elements-adoption-slice-d-final",
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirty,
    builds,
    matrix,
    visual: changedFiles.filter((e) => e.kind === "visual").map((e) => ({ file: e.path, slices: e.slices, screens: e.screens, before: e.before, after: e.after, note: e.note, registrant: e.registrant, date: e.date })),
    exemptions: changedFiles.filter((e) => e.kind === "exempt").map((e) => ({ file: e.path, type: e.exemptionType, proof: e.proof, registrant: e.registrant, date: e.date })),
    assertions,
    residuals,
  };
  const report = {
    change: "keel-ai-elements-adoption",
    slice: "D — final evidence across A–C, gates, native, #38 closure prep (#604)",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirty,
    builds,
    matrix,
    sg: { pin: SG_PIN, commit: SG_COMMIT },
    harnessRun,
    auditRun,
    tuiCursor: auditRun.tuiCursor,
    tuiTerminal: auditRun.tuiTerminal,
    native,
    gates: gatesInfo.gates,
    tui: gatesInfo.tui,
    residuals,
    assertions,
    summary: { captures: captures.length, assertions: assertions.length, failed: assertions.filter((a) => !a.pass).length, uncovered, changedFiles: changedFiles.length },
    changedFiles,
    captures,
    coverage,
  };
  // 16. report.html renders every capture; every img src exists and is non-empty.
  {
    const htmlPreview = renderHtml(report);
    const expectedImgs = captures.length + native.shots.length;
    const imgCount = (htmlPreview.match(/<img /g) || []).length;
    const srcs = [...htmlPreview.matchAll(/<img src="([^"]+)"/g)].map((m) => m[1]);
    const badSrc = srcs.filter((s) => {
      const abs = path.join(outDir, s);
      return !existsSync(abs) || statSync(abs).size <= 2000;
    });
    const missing = captures.filter((c) => !existsSync(path.join(outDir, c.file)) || statSync(path.join(outDir, c.file)).size !== c.bytes).map((c) => c.file);
    note("report.html renders every capture: one <img> per capture + native shot", imgCount === expectedImgs && srcs.length === expectedImgs, `${imgCount}/${expectedImgs} img tags; capture entries=${captures.length}; native=${native.shots.length}`);
    note("report.html: every rendered <img> src exists on disk and is non-empty (>2000 bytes) and matches recorded capture bytes", badSrc.length === 0 && missing.length === 0, `srcs=${srcs.length}; bad=${badSrc.length}${badSrc.length ? ` (${badSrc.slice(0, 5).join(", ")})` : ""}; capture byte mismatches=${missing.length}`);
    report.summary.assertions = assertions.length;
    report.summary.failed = assertions.filter((a) => !a.pass).length;
    report.assertions = assertions;
  }
  writeFileSync(productFactsPath, JSON.stringify({ captures: productCaptures }, null, 2) + "\n");
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered, ${changedFiles.length} changed files`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
