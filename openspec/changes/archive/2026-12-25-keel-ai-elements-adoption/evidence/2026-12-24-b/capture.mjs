#!/usr/bin/env node
// Script-generated before/after evidence for keel-ai-elements-adoption Slice B
// (issue #604; change keel-ai-elements-adoption, task B.6).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = PR base (origin/main 41e55b8ae; sg-v2.4.2 pin; Keel Card/Badge/
//            Button/Tabs composer + welcome + attachment row)
//   after  = the Slice B code commit (same base + the Slice B diff; pinned
//            sg-v2.4.2 AI Elements: ComposerFooter/ComposerFooterEnd, Tag,
//            Attachment family, Suggestion rows)
//
// Matrix: 1440/1280/1024/768/390 x light/dark x zh over fixture sessions
// (新会话/空会话 welcome, 会议纪要整理 queue+mode tabs, 发布审批 attachment row);
// states composer-queue / composer-guide / composer-chips / composer-chips-remove /
// welcome-prefill at 1280/768 x light/dark; en chrome states at 1280/768 x light/dark.
// Harness states (attachment ready/loading/forbidden/error/file-forbidden,
// welcome default/prefill) run through `nsh test --target web` screenshots at
// 1024 x light/dark; the terminal attachment face is captured through
// `nsh test --target tui` cell dump.
//
// Non-vacuous assertions (DOM/text/geometry — no image interpretation: the
// vision model in this environment receives only a text description of a
// screenshot, so visual PASS is NOT claimed):
//   - sg structure present in after (composer-footer/composer-footer-end,
//     composer-attachment-N 28 px Tag chips with localized removeLabel,
//     Attachment root + state mapping + facts in AttachmentContent,
//     Suggestion rows with accessible name = suggestion text);
//   - presses change state: suggestion prefills input without sending; queue
//     <-> guide tab switch flips selected + placeholder; attachment remove
//     drops a chip from the list; attachment five-state harness selects;
//   - zh != en chrome (Queue/Guide, Attached files, Download attachment vs
//     队列/引导, 已添加附件, 下载附件); light != dark; before != after pixels;
//   - 390 touch sizes >= 44 px for welcome rows + primary composer controls,
//     no horizontal overflow; Owner as-is static audit (no sg paint override /
//     one door) and dead code/locale removal;
//   - 768 busy composer stays ONE toolbar row (footer height <= 40, shell
//     height <= 112; before 104 / a wrapped footer would be 144).
//
// Harness source parity: the after build's harnesses are the COMMITTED files
// (no runtime patch); the before worktree (detached at 41e55b8ae) gets only
// the same background + restoreAppearance shim written into that detached tree
// for the screenshot run (its files are not part of the PR diff).
//
// Usage:
//   node openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-b/capture.mjs \
//     --before /private/tmp/keel-604-b-builds2/before/Keel \
//     --after  /private/tmp/keel-604-b-builds2/after/Keel \
//     --base-commit 41e55b8ae --code-commit <HEAD> --diff-base 41e55b8ae \
//     --tui-log <log from focused tui suites> \
//     --out openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-b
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
const EVIDENCE_REL = "openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-b/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const beforeDir = path.resolve(arg("before", "/private/tmp/keel-604-b-builds2/before/Keel"));
const afterDir = path.resolve(arg("after", "/private/tmp/keel-604-b-builds2/after/Keel"));
const baseCommitInput = arg("base-commit", "41e55b8ae");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${arg("diff-base", baseCommit)}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommit; } })();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const tuiLogPath = arg("tui-log", null);
const onlyPhase = arg("phase", null);
const onlyScreen = arg("screen", null);
const recompute = arg("recompute", null); // path to an existing report.json: recompute assertions/coverage only
const skipExtra = args.includes("--skip-extra");
const beforeWeb = path.resolve(arg("before-web", "/private/tmp/keel-604-b-before2/web"));
const afterWeb = path.resolve(arg("after-web", path.join(REPO, "web")));

const VIEWPORTS = [
  { name: "1440", width: 1440, height: 900 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1024", width: 1024, height: 900 },
  { name: "768", width: 768, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9" },
];
const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const APP_LOCALE_KEY = "nsh:com.fde2e.keel:keel:locale";
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");
const REGISTRANT = "pinch629";
const CAPTURE_DATE = "2026-12-24";

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(EVIDENCE_REL));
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
  const min = 1;
  const max = 0;
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    sum += 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
  }
  return { width, height, averageLuminance: sum / pixels, minLuminance: min, maxLuminance: max };
}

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


// ---- shared helpers --------------------------------------------------------
const ASSET = path.join(REPO, "web/assets/demo-shot.png");
const NSH_BIN = arg("nsh-bin", "/private/tmp/nsh011-test");
const CARGO_BIN = path.join(process.env.HOME ?? "", ".cargo/bin");
const RUST_BIN = path.join(
  process.env.HOME ?? "",
  ".rustup/toolchains/1.100.1-aarch64-apple-darwin/lib/rustlib/aarch64-apple-darwin/bin",
);
const nshEnv = { ...process.env, PATH: [NSH_BIN, CARGO_BIN, RUST_BIN, process.env.PATH ?? ""].join(":") };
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

/** The file chooser is intercepted and answered with the fixture image, so the
 * composer's real picker path (nsH web runtime `pickImages`) runs in Chrome. */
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

// ---- DOM facts read by the capture -----------------------------------------
const FACTS = `(() => {
  const q = (s) => document.querySelector(s);
  const qa = (s) => [...document.querySelectorAll(s)];
  const visible = (el) => { if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const rect = (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
  const txt = (el) => el ? ((el.innerText ?? el.value ?? "") + "").replace(/\\u200b/g, "").trim() : "";
  const doc = document.documentElement;
  const list = q('[data-testid="conversation-list"]');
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
    bodyText: (document.body.innerText || "").slice(0, 1800),
    listText: list ? txt(list).slice(0, 1600) : "",
    hasConversationList: !!list,
    hasWelcome: !!welcome,
    welcomeText: txt(welcome).slice(0, 400),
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
    hasRunningIndicator: !!q('[data-testid="turn-running-indicator"]'),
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
    hasApprovalCard: !!q('[data-testid="approval-card"]'),
    hasStop: !!q('[data-testid="composer-stop"]'),
    hasSend: !!q('[data-testid="composer-send"]'),
  };
})()`;

// ---- captures / assertions -------------------------------------------------
const captures = [];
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

// ---- screens ---------------------------------------------------------------
const SCREENS = [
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
];

const byKey = new Map();
const keyOf = (phase, screen, viewport, theme, locale) => `${phase}/${screen}/${viewport}/${theme}/${locale}`;
function productAt(phase, id, viewport = "1280", theme = "dark", locale = "zh") {
  return byKey.get(keyOf(phase, id, viewport, theme, locale)) || null;
}

async function captureOne(chrome, phase, baseUrl, screen, viewport, theme, locale) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.setLocale(locale);
  await chrome.navigateWithStorage(`${baseUrl}${screen.path}`, { theme, localeId: locale.id });
  await chrome.wait(`document.querySelector('[data-testid="work-navigation"], [data-testid="native-shell"]')`, 30000);
  await screen.prepare(chrome, locale);
  await chrome.wait(screen.wait(locale.id), 30000);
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
    file: path.relative(outDir, file),
    facts,
  };
  captures.push(recordShot(meta, buffer, png));
  byKey.set(keyOf(phase, screen.id, viewport.name, theme, locale.id), captures[captures.length - 1]);
  console.log(`${phase} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)}`);
}

async function capturePhase(chrome, phase, baseUrl) {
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

// ---- harness states (nsh test --target web screenshots) --------------------
const HARNESS_STATES = [
  {
    id: "attachment-ready",
    entry: "./attachment-row.harness.tsx",
    scenario: "ready",
    wait: "id:facts-guard",
    selectors: [
      "id:facts-guard",
      "id:attachment-11111111-1111-4111-8111-111111111111",
      "id:attachment-delivery",
      "label:下载附件 shot.png",
      "label:附件 shot.png",
    ],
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
    selectors: [
      "id:conversation-welcome",
      "id:conversation-welcome-title",
      "id:conversation-welcome-suggestion-1",
      "id:conversation-welcome-suggestion-2",
      "id:conversation-welcome-suggestion-3",
      "id:welcome-prefill-result",
    ],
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
];
const HARNESS_THEMES = ["light", "dark"];

/** The after phase runs the COMMITTED harness files unchanged: both the
 * backdrop and `restoreAppearance()` are part of the PR tree. The before
 * phase (a detached worktree at the PR base) has the older harness, which
 * predates `restoreAppearance()` and lacks the page backdrop; those two lines
 * are written into the detached tree for the screenshot run only (the worktree
 * is not part of the PR diff, and the shim is the same call the committed
 * after harness makes). Nothing is patched when the file already has it. */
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
      row = row.replace(
        'import { host, mount, Text, View } from "nsh";',
        'import { host, mount, Text, View } from "nsh";\nimport { color } from "../ui/kit";',
      );
    }
    row = row.replace(
      'style={{ padding: 16, gap: 12, flexDirection: "column" }}',
      'style={{ padding: 16, gap: 12, flexDirection: "column", backgroundColor: color.background }}',
    );
  }
  if (!row.includes("restoreAppearance")) {
    row = row.replace(
      'import { host, mount, Text, View } from "nsh";',
      'import { host, mount, Text, View } from "nsh";\nimport { restoreAppearance } from "../ui/appearance";',
    );
    row = row.replace(
      'const scenario = (): string => String(host.params.scenario ?? "success");',
      'const scenario = (): string => String(host.params.scenario ?? "success");\n\nvoid restoreAppearance();',
    );
  }
  writeFileSync(rowAbs, row);
  let welcome = originals.get(welcomeAbs);
  if (!welcome.includes("restoreAppearance")) {
    welcome = welcome.replace(
      'import { mount, signal, Text, View } from "nsh";',
      'import { mount, signal, Text, View } from "nsh";\nimport { restoreAppearance } from "../ui/appearance";',
    );
    welcome = welcome.replace('const prefilled = signal("");', 'const prefilled = signal("");\n\nvoid restoreAppearance();');
  }
  writeFileSync(welcomeAbs, welcome);
  return {
    patched: true,
    restore: () => {
      for (const [abs, content] of originals) writeFileSync(abs, content);
    },
  };
}

function harnessTestSource(phase, outRoot) {
  const lines = [`import { expect, open, test } from "nsh/test";`];
  for (const state of HARNESS_STATES) {
    for (const theme of HARNESS_THEMES) {
      const outFile = path.join(outRoot, "shots", phase, "harness", `${state.id}-1024-${theme}-zh.png`);
      const params = state.scenario ? `, host: { params: { scenario: ${JSON.stringify(state.scenario)} } }` : "";
      lines.push(`test(${JSON.stringify(`B evidence: ${state.id} ${theme}`)}, async () => {`);
      lines.push(
        `  const app = await open(${JSON.stringify(state.entry)}, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, height: 900, colorScheme: ${JSON.stringify(theme)}, storage: { "keel:appearance": ${JSON.stringify(theme)} }${params} });`,
      );
      lines.push(`  await app.waitFor(${JSON.stringify(state.wait)}, { timeout: 15000 });`);
      if (state.press) {
        lines.push(`  await app.press(${JSON.stringify(state.press)});`);
        lines.push(`  await app.waitFor(${JSON.stringify(state.afterWait)}, { timeout: 15000 });`);
      }
      for (const selector of state.selectors ?? []) {
        lines.push(`  expect(app.shows(${JSON.stringify(selector)})).toBe(true);`);
      }
      for (const text of state.expect ?? []) {
        lines.push(`  expect(app.texts().join("\\n")).toContain(${JSON.stringify(text)});`);
      }
      for (const text of state.notExpect ?? []) {
        lines.push(`  expect(app.texts().join("\\n")).not.toContain(${JSON.stringify(text)});`);
      }
      lines.push(`  const bytes = await app.screenshot(${JSON.stringify(outFile)});`);
      lines.push(`  expect(bytes.length).toBeGreaterThan(2000);`);
      lines.push(`});`);
    }
  }
  return `${lines.join("\n")}\n`;
}

function parseTotals(output) {
  const clean = output.replace(/\x1b\[[0-9;]*m/g, "");
  const match = [...clean.matchAll(/^\s*[✓✗]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
  if (!match) return null;
  return { tests: Number(match[1]), passed: Number(match[2]), failed: Number(match[3]), skipped: Number(match[4] ?? 0), summary: match[0].trim() };
}

function captureHarness(phase) {
  const webDir = phase.id === "before" ? beforeWeb : afterWeb;
  mkdirSync(path.join(outDir, "shots", phase.id, "harness"), { recursive: true });
  const testRel = "src/screens/evidence-b-capture.tmp.test.tsx";
  const testAbs = path.join(webDir, testRel);
  const patch = patchHarnesses(phase);
  writeFileSync(testAbs, harnessTestSource(phase.id, outDir));
  const metaBase = { harnessPatched: patch.patched, packageRole: phase.id === "before" ? "base 41e55b8ae" : "after code commit" };
  let run = { passed: false, summary: "", tests: 0, passedCount: 0, failed: 0, ...metaBase };
  try {
    const result = spawnSync("nsh", ["test", "--target", "web", testRel], { cwd: webDir, env: nshEnv, encoding: "utf8" });
    const totals = parseTotals(`${result.stdout ?? ""}\n${result.stderr ?? ""}`);
    run = totals
      ? { passed: result.status === 0 && totals.failed === 0, summary: totals.summary, tests: totals.tests, passedCount: totals.passed, failed: totals.failed, ...metaBase }
      : { passed: false, summary: (result.stdout ?? "").slice(-400), tests: 0, passedCount: 0, failed: -1, ...metaBase };
    if (!run.passed) throw new Error(`harness capture failed (${phase.id}): FULL\n${(result.stdout ?? "")}\n---STDERR---\n${(result.stderr ?? "")}`);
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
      console.log(`${phase.id} harness-${state.id} 1024 ${theme} zh luma=${png.averageLuminance.toFixed(3)}`);
    }
  }
  return run;
}

// ---- TUI terminal face (nsh test --target tui cell dump) -------------------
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

function captureTuiTerminal(phase) {
  const webDir = phase.id === "before" ? beforeWeb : afterWeb;
  const testRel = "src/screens/evidence-b-tui.tmp.test.tsx";
  const testAbs = path.join(webDir, testRel);
  const outFile = path.join(outDir, "shots", phase.id, "tui", "terminal-1024-zh.json");
  mkdirSync(path.dirname(outFile), { recursive: true });
  rmSync(outFile, { force: true });
  const source = `import { expect, open, test } from "nsh/test";

test("B evidence: attachment terminal face", async () => {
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
      : { passed: false, summary: (result.stdout ?? "").slice(-400), tests: 0, passedCount: 0, failed: -1 };
    if (!run.passed) throw new Error(`tui terminal capture failed (${phase.id}): ${(result.stdout ?? "").slice(-800)}\n${(result.stderr ?? "").slice(-400)}`);
  } finally {
    rmSync(testAbs, { force: true });
  }
  const parsed = tuiCellsText(outFile);
  const dump = JSON.parse(readFileSync(outFile, "utf8"));
  console.log(`${phase.id} tui-terminal 1024 zh cells=${parsed.width}x${parsed.height} hasImageFace=${parsed.text.includes("图片附件 · 缩略图已就绪")}`);
  return {
    ...run,
    file: path.relative(outDir, outFile),
    width: dump.width,
    height: dump.height,
    sha256: sha256(readFileSync(outFile)),
    textSnippet: parsed.text.split("\n").filter((line) => line.trim() !== "").slice(0, 24).join("\n"),
    hasImageFace: parsed.text.includes("图片附件 · 缩略图已就绪"),
    hasShotName: parsed.text.includes("shot.png"),
    fullText: parsed.text,
  };
}

// ---- static audit (Owner as-is: no sg paint overrides / second door) ------
const SG_TAGS = [
  "ComposerFooter",
  "ComposerFooterEnd",
  "Tag",
  "Attachment",
  "AttachmentContent",
  "AttachmentTitle",
  "AttachmentDescription",
  "AttachmentActions",
  "Suggestion",
];
const PAINT_KEY_RE =
  /\b(?:backgroundColor|backgroundImage|borderColor|borderTopColor|borderRightColor|borderBottomColor|borderLeftColor|borderWidth|borderRadius|boxShadow|color|fontSize|fontWeight|fontFamily|lineHeight|opacity|outlineColor|outlineWidth|boxShadow)\b/;

function scanSgPaint(rel) {
  const source = readFileSync(path.join(REPO, rel), "utf8");
  const hits = [];
  for (const name of SG_TAGS) {
    const re = new RegExp(`<${name}(?=[\\s>/])`, "g");
    let match;
    while ((match = re.exec(source))) {
      let i = match.index + 1;
      let depth = 0;
      let quote = null;
      for (; i < source.length; i += 1) {
        const ch = source[i];
        if (quote) {
          if (ch === "\\") { i += 1; continue; }
          if (ch === quote) quote = null;
          continue;
        }
        if (ch === '"' || ch === "'" || ch === "`") { quote = ch; continue; }
        if (ch === "{") depth += 1;
        else if (ch === "}") depth -= 1;
        else if (ch === ">" && depth === 0) break;
      }
      const tag = source.slice(match.index, i + 1);
      if (/\bclass(?:Name|List)?=/.test(tag)) hits.push(`${name}: class prop`);
      const styleProp = /\bstyle=\{\{([\s\S]*?)\}\}/.exec(tag);
      if (styleProp && PAINT_KEY_RE.test(styleProp[1])) hits.push(`${name}: style paint key`);
    }
  }
  return { rel, hits, directImport: /third_party\/nsh-solid-glass/.test(source) };
}

function staticAudit() {
  const files = ["web/src/screens/composer.tsx", "web/src/screens/attachment-row.tsx", "web/src/screens/messages.tsx"];
  const rows = files.map(scanSgPaint);
  const sources = files.map((rel) => readFileSync(path.join(REPO, rel), "utf8"));
  const messagesSrc = readFileSync(path.join(REPO, "web/src/screens/messages.tsx"), "utf8");
  return {
    paintViolations: rows.flatMap((row) => row.hits.map((hit) => `${row.rel} ${hit}`)),
    directImports: rows.filter((row) => row.directImport).map((row) => row.rel),
    hasQueuePanel: /export function QueuePanel/.test(messagesSrc),
    deadLocaleKeys: {
      zh: ["welcome.suggestionA11y", "conversation.queue.title", "conversation.queue.description", "conversation.queue.remove", "conversation.queue.a11y"].filter((key) => Object.prototype.hasOwnProperty.call(zhLocale, key)),
      en: ["welcome.suggestionA11y", "conversation.queue.title", "conversation.queue.description", "conversation.queue.remove", "conversation.queue.a11y"].filter((key) => Object.prototype.hasOwnProperty.call(enLocale, key)),
    },
    sourceSuggestionA11yRefs: sources.filter((src) => src.includes("welcome.suggestionA11y")).length,
  };
}

// ---- changed-file coverage -------------------------------------------------
const EXEMPT = {
  "scripts/ui-doctrine-baseline.json": [
    "type 1",
    "Baseline ratchet tightened: 587→585 entries (removed the two `conversation.queue.title` no-middot-separator rows of the deleted QueuePanel keys). `node scripts/ui-doctrine-lint.mjs --self-test` PASS + `--web web` 0 new violations.",
  ],
  "scripts/web-tests-shards.json": [
    "type 1",
    "Test shard manifest: adds src/screens/composer-ai-elements.tui.test.tsx (c) and src/screens/composer-attachments.tui.test.tsx (b). `node scripts/web-tests-shards.mjs --check` PASS (206 files).",
  ],
  "web/App.tui.test.tsx": [
    "type 1",
    "Test-only selector update: the two welcome-suggestion presses address the sg Suggestion rows by `id:conversation-welcome-suggestion-N` (the old `label:填入建议，不会发送：…` chrome is gone); prefill-never-send assertions kept. Focused TUI run PASS.",
  ],
  "openspec/changes/keel-ai-elements-adoption/design.md": [
    "type 1",
    "OpenSpec design doc: aligns the documented matrix with the captured viewports (Slice B follows Slice A's 768×900 precedent for the same desktop height). No runtime surface; `openspec validate keel-ai-elements-adoption --strict` PASS.",
  ],
  "web/src/screens/conversation.web.test.tsx": [
    "type 1",
    "Test-only: adds the 768 busy-composer single-row assertion (composer-footer height <= 40, attach/mode/stop/send on the same row, composer-surface height <= 112, send not clipped) and keeps the existing web cases; nsh test --target web PASS 12/12.",
  ],
  "web/src/screens/attachment-row.harness.tsx": [
    "type 1",
    "Harness-only: the committed edit adds the page backdrop (`backgroundColor: color.background`, copied from the production page shell) and calls restoreAppearance() so the before/after harness screenshots follow the stored light/dark appearance; the after capture runs this committed file unchanged (no runtime patch). Product row unchanged by this edit.",
  ],
  "web/src/screens/attachment-row.tui.test.tsx": [
    "type 1",
    "Test-only: pins the sg Attachment root (`attachment-<fileId>`, wrapper accessible name) and the existing five state testIDs; nsh test --target tui PASS 15/15.",
  ],
  "web/src/screens/composer-ai-elements.tui.test.tsx": [
    "type 1",
    "New TUI test: pins sg ComposerFooter/ComposerFooterEnd with composer-* testIDs, the sg Attachment row root + terminal face on the fixture attachment (the five projection states are pinned by attachment-row.tui.test.tsx + the web harness), sg Suggestion rows prefill-only, and the queue↔guide mode switch both directions; nsh test --target tui PASS 3/3.",
  ],
  "web/src/screens/composer-attachments.harness.tsx": [
    "type 1",
    "New TUI/web harness: seeds the real composer pending list through prefillComposer and mounts the production Composer; test-only.",
  ],
  "web/src/screens/composer-attachments.tui.test.tsx": [
    "type 1",
    "New TUI test: sg Tag pending chips (icon/name/removeLabel), removal changes the list, zh/en labels; nsh test --target tui PASS 2/2.",
  ],
  "web/src/screens/composer-queue-preview.tui.test.tsx": [
    "type 1",
    "Test-only: extends the queue preview case with sg footer testIDs and the queue↔guide tab switch; nsh test --target tui PASS 1/1.",
  ],
  "web/src/screens/conversation-welcome.harness.tsx": [
    "type 1",
    "Harness-only: calls restoreAppearance() so the welcome harness screenshots follow the stored light/dark appearance; the after capture runs this committed file unchanged (no runtime patch).",
  ],
  "web/src/screens/conversation-welcome.layout.test.tsx": [
    "type 1",
    "Test-only: pins the sg Suggestion rows (accessible name = suggestion text, per-item testIDs) alongside the 56 px row geometry and prefill-only behaviour; nsh test --target web PASS 1/1.",
  ],
};
function coverageFor(file) {
  if (EXEMPT[file]) return { kind: "exempt", exemptionType: EXEMPT[file][0], proof: EXEMPT[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/")) return { kind: "exempt", exemptionType: "type 1", proof: "OpenSpec change tasks checklist for Slice B (B.1–B.6 + A.13); no runtime surface; `openspec validate keel-ai-elements-adoption --strict` PASS.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/changes/keel-ai-elements-adoption/evidence/")) return { kind: "exempt", exemptionType: "type 2", proof: "Evidence generator/output (this script); not product UI.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (/\.(test|spec)\.tsx?$|\.harness\.tsx?$/.test(file)) return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only; pinned by the focused TUI/web suites.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file === "web/src/screens/messages.tsx") {
    return {
      kind: "visual",
      screens: ["welcome", "welcome-prefill", "welcome-en"],
      before: "shots/before/matrix/welcome-1280-dark-zh.png",
      after: "shots/after/matrix/welcome-1280-dark-zh.png",
      note: "EmptyConversation suggestions → sg Suggestion rows (accessible name = row text, 56 pt rowMinHeight) and dead QueuePanel removed. Representative pair: welcome 1280 dark zh; full matrix at 5 viewports × light/dark, extra welcome-prefill, and en chrome.",
      registrant: REGISTRANT,
      date: CAPTURE_DATE,
    };
  }
  if (file === "web/src/screens/composer.tsx") {
    return {
      kind: "visual",
      screens: ["composer-queue", "composer-guide", "composer-chips", "composer-chips-remove", "composer-queue-en"],
      before: "shots/before/matrix/composer-chips-1280-dark-zh.png",
      after: "shots/after/matrix/composer-chips-1280-dark-zh.png",
      note: "Toolbar row → sg ComposerFooter/ComposerFooterEnd with kept composer-* controls; pending chips → sg Tag (removeLabel). Representative pair: composer-chips 1280 dark zh; queue/guide/mode-tabs and remove states also captured across the matrix.",
      registrant: REGISTRANT,
      date: CAPTURE_DATE,
    };
  }
  if (file === "web/src/screens/attachment-row.tsx") {
    return {
      kind: "visual",
      screens: ["attachment-ready", "attachment-ready-en", "harness-attachment-ready", "harness-attachment-loading", "harness-attachment-forbidden", "harness-attachment-error", "harness-attachment-file-forbidden"],
      before: "shots/before/matrix/attachment-ready-1280-dark-zh.png",
      after: "shots/after/matrix/attachment-ready-1280-dark-zh.png",
      note: "Row root → sg Attachment family (state mapping; AttachmentContent/Title/Description/Actions; Keel thumbnail block kept outside AttachmentMedia). Representative pair: attachment-ready 1280 dark zh; harness five-state pairs at 1024 light/dark in shots/<phase>/harness/.",
      registrant: REGISTRANT,
      date: CAPTURE_DATE,
    };
  }
  if (file === "web/locales/en.json" || file === "web/locales/zh-CN.json") {
    return {
      kind: "exempt",
      exemptionType: "type 1",
      proof: "Removed only dead locale keys: `welcome.suggestionA11y` (the old per-row label) and the four `conversation.queue.*` keys (QueuePanel removed). After the change no source references them (static audit) and the rendered copy is otherwise identical; the welcome/composer/attachment captures prove the live chrome.",
      registrant: REGISTRANT,
      date: CAPTURE_DATE,
    };
  }
  return { kind: "uncovered" };
}

// ---- rendered report -------------------------------------------------------
const escapeHtml = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);

function renderHtml(report) {
  const failed = report.assertions.filter((a) => !a.pass);
  const assertionRows = report.assertions
    .map((a) => `<tr class="${a.pass ? "pass" : "fail"}"><td>${a.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(a.name)}</td><td>${escapeHtml(a.detail)}</td></tr>`)
    .join("\n");
  const changedRows = report.changedFiles
    .map((entry) =>
      `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${String(entry.exemptionType ?? "").replace(/^type\s+/i, "")}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td></tr>`,
    )
    .join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups]
    .map(
      ([key, list]) =>
        `<tr><td><code>${escapeHtml(key)}</code></td>${list
          .map(
            (c) =>
              `<td><figure><img src="${escapeHtml(c.file)}" loading="lazy"><figcaption>${c.viewport} · ${c.theme} · ${c.locale} · ${c.sha256.slice(0, 10)} · luma ${c.averageLuminance}</figcaption></figure></td>`,
          )
          .join("")}</tr>`,
    )
    .join("\n");
  const tui = report.tuiTerminal;
  const tuiBlock = tui
    ? `<h2>TUI terminal face (attachment-row harness, 1024 cells)</h2>
<p class="muted">before <code>${escapeHtml(tui.before.sha256.slice(0, 10))}</code> · after <code>${escapeHtml(tui.after.sha256.slice(0, 10))}</code> — both contain <code>图片附件 · 缩略图已就绪</code> and <code>shot.png</code>.</p>
<pre><code>${escapeHtml(tui.after.textSnippet)}</code></pre>`
    : "";
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-ai-elements-adoption Slice B — before/after evidence</title>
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
  figcaption { color:var(--muted); font-size:10px; margin-top:4px; } pre { white-space:pre-wrap; }
</style></head>
<body>
<h1>keel-ai-elements-adoption Slice B — before/after evidence</h1>
<p class="muted">Change <code>keel-ai-elements-adoption</code> (#604, Slice B: composer footer + pending attachment chips + Attachment row + welcome suggestions). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (Keel Card/Badge/Tabs/Button surfaces); after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (pinned <code>sg-v2.4.2</code> AI Elements: ComposerFooter/ComposerFooterEnd, Tag, Attachment family, Suggestion rows). Generated ${escapeHtml(report.generatedAt)}. Vision limitation: the capture environment's vision model receives only a text description of a screenshot, so this report claims DOM/text/geometry/contrast facts, not a visual PASS.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">codeCommit</span><b>${escapeHtml(String(report.codeCommit).slice(0, 8))}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · screens ${escapeHtml(report.matrix.screens.join(", "))}. Package hashes: before <code>${report.builds.before.package.sha256.slice(0, 16)}</code> / after <code>${report.builds.after.package.sha256.slice(0, 16)}</code>. sourceDirtyAtCapture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Captures</h2>
<table><thead><tr><th>phase/screen</th><th>shots</th></tr></thead><tbody>${shotRows}</tbody></table>
${tuiBlock}
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof/note</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

// ---- assertions ------------------------------------------------------------
let harnessRun = null;
let tuiTerminal = null;
let audit = null;

function harnessAt(phase, state, theme) {
  return captures.find((c) => c.phase === phase && c.screen === `harness-${state}` && c.theme === theme && c.viewport === "1024") || null;
}

function buildAssertions() {
  const pick = (phase, id, viewport = "1280", theme = "dark", locale = "zh") => productAt(phase, id, viewport, theme, locale);
  const viewportPick = (phase, id, viewport) => captures.find((c) => c.kind === "product" && c.phase === phase && c.screen === id && c.viewport === viewport && c.theme === "dark" && c.locale === "zh") ?? productAt(phase, id, viewport, "dark", "zh");
  const missing = (phase, id, vp, theme, loc) => `missing capture ${phase}/${id}/${vp}/${theme}/${loc}`;

  // 1. Welcome: sg Suggestion rows (after) vs old Button/card rows (before).
  {
    const b = pick("before", "welcome");
    const a = pick("after", "welcome");
    if (!a || !b) note("welcome: before/after captured", false, "missing capture");
    else {
      const aRows = a.facts.welcomeRows;
      const bRows = b.facts.welcomeRows;
      note(
        "after welcome: 3 sg Suggestion rows, per-item testIDs, role=button, accessible name = row text, >=56 px",
        aRows.length === 3 &&
          aRows.every((row, i) => row.id === `conversation-welcome-suggestion-${i + 1}` && row.role === "button" && row.label === row.text && row.rect.height >= 56) &&
          aRows[0].text === L.zh.suggestion1 &&
          aRows[1].text === L.zh.suggestion2,
        JSON.stringify(aRows.map((r) => ({ id: r.id, role: r.role, label: r.label, h: r.rect?.height }))),
      );
      note(
        "after welcome: old Keel suggestion label ('填入建议，不会发送：') is gone",
        !a.facts.bodyText.includes(L.zh.oldSuggestionPrefix) && !aRows.some((row) => (row.label || "").startsWith(L.zh.oldSuggestionPrefix)),
        `rows=${JSON.stringify(aRows.map((r) => r.label))}`,
      );
      note(
        "before welcome: old Keel Button rows (label prefixed '填入建议，不会发送：', 56 px)",
        bRows.length === 3 &&
          bRows.every((row, i) => row.id === `conversation-welcome-suggestion-${i + 1}` && (row.label || "").startsWith(L.zh.oldSuggestionPrefix) && row.rect.height >= 56) &&
          bRows[0].text === L.zh.suggestion1,
        JSON.stringify(bRows.map((r) => ({ id: r.id, label: r.label, h: r.rect?.height }))),
      );
      note("welcome: before/after pixel pair differs", b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
    }
  }
  // 2. Welcome prefill only.
  {
    for (const phase of ["before", "after"]) {
      const cap = pick(phase, "welcome-prefill");
      if (!cap) { note(`welcome-prefill (${phase}): captured`, false, "missing capture"); continue; }
      const want = L.zh.suggestion2;
      note(
        `${phase} welcome-prefill: suggestion press pre-fills the input without sending`,
        cap.facts.composerInputText === want && cap.facts.hasWelcome && !cap.facts.hasRunningIndicator,
        `input=${JSON.stringify(cap.facts.composerInputText)} welcome=${cap.facts.hasWelcome} running=${cap.facts.hasRunningIndicator}`,
      );
    }
    const b = pick("before", "welcome-prefill");
    const a = pick("after", "welcome-prefill");
    if (b && a) note("welcome-prefill: before/after pixel pair differs", b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
  }
  // 3. Composer footer (sg ComposerFooter / ComposerFooterEnd).
  {
    for (const id of ["welcome", "composer-queue", "attachment-ready"]) {
      const b = pick("before", id);
      const a = pick("after", id);
      if (!b || !a) { note(`composer footer (${id}): captured`, false, "missing capture"); continue; }
      const inside = a.facts.footerRect && a.facts.composerShellRect && a.facts.footerRect.y >= a.facts.composerShellRect.y && a.facts.footerRect.bottom <= a.facts.composerShellRect.bottom + 1;
      note(
        `after ${id}: sg ComposerFooter + ComposerFooterEnd present inside composer-surface`,
        a.facts.hasFooter && a.facts.hasFooterEnd && inside,
        `footer=${a.facts.hasFooter} end=${a.facts.hasFooterEnd} footerRect=${JSON.stringify(a.facts.footerRect)} shell=${JSON.stringify(a.facts.composerShellRect)}`,
      );
      note(
        `before ${id}: no composer-footer / composer-footer-end testIDs (Keel plain toolbar row)`,
        !b.facts.hasFooter && !b.facts.hasFooterEnd,
        `footer=${b.facts.hasFooter} end=${b.facts.hasFooterEnd}`,
      );
      note(`composer footer rows ${id}: before/after pixel pair differs`, b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
    }
  }
  // 4. Queue card + mode tabs + guide switch.
  {
    for (const phase of ["before", "after"]) {
      const q = pick(phase, "composer-queue");
      if (!q) { note(`${phase} composer-queue captured`, false, "missing capture"); continue; }
      const tabs = q.facts.modeTabs;
      const queueTab = tabs.find((t) => t.id === "composer-mode-queue");
      const guideTab = tabs.find((t) => t.id === "composer-mode-guide");
      note(
        `${phase} composer-queue: queue card with 1 item + mode tabs (Queue selected, Guide not) + stop/send`,
        q.facts.hasQueue &&
          q.facts.queueItemCount === 1 &&
          (q.facts.queueItems[0]?.text || "").includes("queue preview boundary check") &&
          tabs.length === 2 &&
          queueTab?.text === L.zh.tabQueue &&
          guideTab?.text === L.zh.tabGuide &&
          queueTab?.selected === "true" &&
          guideTab?.selected !== "true" &&
          q.facts.hasStop &&
          q.facts.hasSend,
        `queue=${q.facts.hasQueue} items=${q.facts.queueItemCount} tabs=${JSON.stringify(tabs.map((t) => ({ id: t.id, text: t.text, sel: t.selected })))}`,
      );
      const g = pick(phase, "composer-guide");
      if (!g) { note(`${phase} composer-guide captured`, false, "missing capture"); continue; }
      const gTabs = g.facts.modeTabs;
      const gQueue = gTabs.find((t) => t.id === "composer-mode-queue");
      const gGuide = gTabs.find((t) => t.id === "composer-mode-guide");
      note(
        `${phase} composer-guide: pressing Guide flips the selected tab and the placeholder`,
        gGuide?.selected === "true" &&
          gQueue?.selected !== "true" &&
          (g.facts.placeholderText.includes(L.zh.guidePlaceholder) || g.facts.placeholderText.includes(L.zh.guideNarrow)) &&
          g.facts.hasQueue,
        `placeholder=${JSON.stringify(g.facts.placeholderText)} tabs=${JSON.stringify(gTabs.map((t) => ({ id: t.id, sel: t.selected })))}`,
      );
    }
    const bq = pick("before", "composer-queue");
    const aq = pick("after", "composer-queue");
    if (bq && aq) note("composer-queue: before/after pixel pair differs", bq.sha256 !== aq.sha256, `before=${bq.sha256.slice(0, 10)} after=${aq.sha256.slice(0, 10)}`);
    const bg = pick("before", "composer-guide");
    const ag = pick("after", "composer-guide");
    if (bg && ag) note("composer-guide: before/after pixel pair differs", bg.sha256 !== ag.sha256, `before=${bg.sha256.slice(0, 10)} after=${ag.sha256.slice(0, 10)}`);
  }
  // 5. Pending attachment chips: sg Tag and removal.
  {
    const b = pick("before", "composer-chips");
    const a = pick("after", "composer-chips");
    if (!a || !b) note("composer-chips: before/after captured", false, "missing capture");
    else {
      const chips = a.facts.chipsByTestID;
      note(
        "after composer-chips: 2 sg Tag chips (composer-attachment-N, 28 px, wrapper accessible label, localized removeLabel)",
        a.facts.chipsGroupTestID &&
          a.facts.chipsGroupLabel === L.zh.chipsGroup &&
          chips.length === 2 &&
          chips.every((c, i) => c.id === `composer-attachment-${i + 1}` && c.text === "demo-shot.png" && c.rect.height === 28 && c.wrapperLabel === L.zh.chipA11y) &&
          a.facts.removeButtons.length === 2 &&
          a.facts.removeButtons.every((btn) => btn.label === L.zh.removeLabel && btn.rect.height === 16),
        `group=${a.facts.chipsGroupTestID}/${a.facts.chipsGroupLabel} chips=${JSON.stringify(chips.map((c) => ({ id: c.id, text: c.text, h: c.rect?.height, wrap: c.wrapperLabel })))} removes=${JSON.stringify(a.facts.removeButtons.map((r) => ({ label: r.label, h: r.rect?.height })))}`,
      );
      note(
        "before composer-chips: Keel Badge + 32 px IconButton chips (no composer-attachment-N testID, no composer-attachments testID)",
        !b.facts.chipsGroupTestID &&
          b.facts.chipsGroupLabel === L.zh.chipsGroup &&
          b.facts.chipsByTestID.length === 0 &&
          b.facts.removeButtons.length === 2 &&
          b.facts.removeButtons.every((btn) => btn.label === L.zh.removeLabel && btn.rect.height === 32),
        `groupTestID=${b.facts.chipsGroupTestID} chips=${b.facts.chipsByTestID.length} removes=${JSON.stringify(b.facts.removeButtons.map((r) => ({ label: r.label, h: r.rect?.height })))}`,
      );
      note("composer-chips: before/after pixel pair differs", b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
    }
    for (const phase of ["before", "after"]) {
      const cap = pick(phase, "composer-chips-remove");
      if (!cap) { note(`${phase} composer-chips-remove captured`, false, "missing capture"); continue; }
      const ok = phase === "after" ? cap.facts.chipsByTestID.length === 1 && cap.facts.removeButtons.length === 1 : cap.facts.removeButtons.length === 1;
      note(`${phase} composer-chips-remove: removing one chip leaves one chip/remove control (list changed)`, ok, `chips=${cap.facts.chipsByTestID.length} removes=${cap.facts.removeButtons.length}`);
    }
    const br = pick("before", "composer-chips-remove");
    const ar = pick("after", "composer-chips-remove");
    if (br && ar) note("composer-chips-remove: before/after pixel pair differs", br.sha256 !== ar.sha256, `before=${br.sha256.slice(0, 10)} after=${ar.sha256.slice(0, 10)}`);
  }
  // 6. Attachment row: sg Attachment family (after) vs Keel Card (before).
  {
    const b = pick("before", "attachment-ready");
    const a = pick("after", "attachment-ready");
    if (!a || !b) note("attachment-ready: before/after captured", false, "missing capture");
    else {
      const aRoot = a.facts.attachmentRoots[0];
      const bRoot = b.facts.attachmentRoots[0];
      note(
        "after attachment-ready: sg Attachment root (attachment-local-0) with wrapper accessible name; facts inside AttachmentContent",
        a.facts.attachmentRoots.length === 1 &&
          aRoot?.id === "attachment-local-0" &&
          aRoot?.selfLabel === null &&
          aRoot?.parentLabel === L.zh.a11y &&
          aRoot?.rect.width === 320 &&
          aRoot?.rect.height === 227 &&
          aRoot?.delivery === true &&
          (aRoot?.text || "").includes("demo-shot.png") &&
          (aRoot?.text || "").includes("38 KB") &&
          (aRoot?.text || "").includes("image/png") &&
          (aRoot?.download || []).includes(L.zh.downloadA11y),
        JSON.stringify(aRoot && { id: aRoot.id, selfLabel: aRoot.selfLabel, parentLabel: aRoot.parentLabel, rect: aRoot.rect, delivery: aRoot.delivery, download: aRoot.download }),
      );
      note(
        "before attachment-ready: Keel Card root carried the accessible name itself (243 px tall)",
        b.facts.attachmentRoots.length === 1 &&
          bRoot?.id === "attachment-local-0" &&
          bRoot?.selfLabel === L.zh.a11y &&
          bRoot?.delivery === true &&
          bRoot?.rect.height !== aRoot?.rect.height,
        JSON.stringify(bRoot && { id: bRoot.id, selfLabel: bRoot.selfLabel, parentLabel: bRoot.parentLabel, rect: bRoot.rect, delivery: bRoot.delivery }),
      );
      note("attachment-ready: before/after pixel pair differs", b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
    }
  }
  // 7. Harness states (five attachment states + welcome default/prefill), light/dark.
  {
    for (const phase of ["before", "after"]) {
      const run = harnessRun?.[phase];
      note(
        `harness (${phase}): nsh test --target web assertions passed (${HARNESS_STATES.length} states × light/dark)`,
        !!run && run.passed && run.tests === HARNESS_STATES.length * HARNESS_THEMES.length && run.failed === 0 && run.passedCount === run.tests,
        run ? JSON.stringify(run) : "missing harness run",
      );
      let pairs = 0;
      let ok = 0;
      for (const state of HARNESS_STATES) {
        const light = harnessAt(phase, state.id, "light");
        const dark = harnessAt(phase, state.id, "dark");
        if (!light || !dark) continue;
        pairs += 1;
        if (light.sha256 !== dark.sha256 && light.averageLuminance > dark.averageLuminance + 0.05) ok += 1;
      }
      note(`harness (${phase}): light != dark for every state`, pairs === HARNESS_STATES.length && ok === pairs, `${ok}/${pairs} pairs`);
    }
    for (const id of ["attachment-ready", "welcome-default", "welcome-prefill"]) {
      const b = harnessAt("before", id, "dark");
      const a = harnessAt("after", id, "dark");
      if (!b || !a) { note(`harness ${id}: before/after captured`, false, "missing capture"); continue; }
      note(`harness ${id}: before/after pixel pair differs`, b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
    }
  }
  // 8. TUI terminal attachment face.
  {
    const t = tuiTerminal;
    for (const phase of ["before", "after"]) {
      const run = t?.[phase];
      note(
        `tui terminal face (${phase}): attachment-terminal-face shown, image status + name in cells`,
        !!run && run.passed && run.hasImageFace && run.hasShotName,
        run ? JSON.stringify({ passed: run.passed, summary: run.summary, hasImageFace: run.hasImageFace, hasShotName: run.hasShotName }) : "missing tui capture",
      );
    }
  }
  // 9. zh vs en chrome, both phases.
  {
    const screens = [
      ["welcome", "welcome-en", (zh, en) => zh.facts.welcomeRows[0]?.label?.includes(L.zh.suggestion1) && en.facts.welcomeRows[0]?.label?.includes(L.en.suggestion1) && en.facts.welcomeRows[0]?.text?.includes("Ask me a few questions") && en.facts.lang === "en" && zh.facts.lang === "zh-CN" && !en.facts.bodyText.includes("先问我几句") && !zh.facts.bodyText.includes("Start with one")],
      ["composer-queue", "composer-queue-en", (zh, en) => zh.facts.modeTabs.find((t) => t.id === "composer-mode-queue")?.text === L.zh.tabQueue && en.facts.modeTabs.find((t) => t.id === "composer-mode-queue")?.text === L.en.tabQueue && en.facts.modeTabs.find((t) => t.id === "composer-mode-guide")?.text === L.en.tabGuide && (en.facts.placeholderText.includes(L.en.queuePlaceholder) || en.facts.placeholderText.includes(L.en.queueNarrow)) && (zh.facts.placeholderText.includes(L.zh.queuePlaceholder) || zh.facts.placeholderText.includes(L.zh.queueNarrow)) && en.facts.lang === "en" && zh.facts.lang === "zh-CN"],
      ["attachment-ready", "attachment-ready-en", (zh, en) => { const rowLabel = (r) => r?.parentLabel ?? r?.selfLabel; return zh.facts.attachmentRoots[0]?.download?.includes(L.zh.downloadA11y) && en.facts.attachmentRoots[0]?.download?.includes(L.en.downloadA11y) && rowLabel(zh.facts.attachmentRoots[0]) === L.zh.a11y && rowLabel(en.facts.attachmentRoots[0]) === L.en.a11y && en.facts.lang === "en" && zh.facts.lang === "zh-CN"; }],
    ];
    for (const phase of ["before", "after"]) {
      for (const theme of ["dark", "light"]) {
        for (const vp of ["1280", "768"]) {
          for (const [zhId, enId, check] of screens) {
            const zh = pick(phase, zhId, vp, theme, "zh");
            const en = pick(phase, enId, vp, theme, "en");
            if (!zh || !en) { note(`${phase} ${zhId} zh vs en ${vp} ${theme}: captured`, false, "missing"); continue; }
            note(
              `${phase} ${zhId} zh vs en ${vp} ${theme}: localized chrome differs, no mixed language`,
              check(zh, en),
              `zh.lang=${zh.facts.lang} en.lang=${en.facts.lang} zh.download=${JSON.stringify(zh.facts.attachmentRoots[0]?.download)} en.download=${JSON.stringify(en.facts.attachmentRoots[0]?.download)} en.tab=${JSON.stringify(en.facts.modeTabs.map((t) => t.text))}`,
            );
            note(`${phase} ${zhId} zh vs en ${vp} ${theme}: pixel pair differs`, zh.sha256 !== en.sha256, `zh=${zh.sha256.slice(0, 10)} en=${en.sha256.slice(0, 10)}`);
          }
        }
      }
    }
  }
  // 10. light != dark across the after matrix.
  {
    let checks = 0;
    let ok = 0;
    for (const screen of SCREENS.filter((s) => s.mode === "matrix")) {
      for (const vp of ["1440", "1280", "1024", "768", "390"]) {
        const light = pick("after", screen.id, vp, "light", "zh");
        const dark = pick("after", screen.id, vp, "dark", "zh");
        if (!light || !dark) continue;
        checks += 1;
        if (light.averageLuminance > dark.averageLuminance + 0.05 && light.sha256 !== dark.sha256) ok += 1;
      }
    }
    note("after matrix: light != dark in luminance and pixels for every matrix screen/viewport", checks === 4 * 5 && ok === checks, `${ok}/${checks} pairs`);
  }
  // 11. before != after on changed surfaces.
  {
    let differ = 0;
    let total = 0;
    for (const screen of SCREENS) {
      const b = pick("before", screen.id, "1280", "dark", "zh");
      const a = pick("after", screen.id, "1280", "dark", "zh");
      if (!b || !a) continue;
      total += 1;
      if (b.sha256 !== a.sha256) differ += 1;
    }
    const zhScreens = SCREENS.filter((s) => s.mode !== "en");
    note("before/after: every changed zh screen pixel-differs at 1280 dark zh", total === zhScreens.length && differ === total, `${differ}/${total}`);
    let cells = 0;
    let changed = 0;
    for (const screen of SCREENS.filter((s) => s.mode === "matrix")) {
      for (const vp of ["1440", "1280", "1024", "768", "390"]) {
        for (const theme of ["light", "dark"]) {
          const b = pick("before", screen.id, vp, theme, "zh");
          const a = pick("after", screen.id, vp, theme, "zh");
          if (!b || !a) continue;
          cells += 1;
          if (b.sha256 !== a.sha256) changed += 1;
        }
      }
    }
    note("before/after: every matrix cell pixel-differs (4 screens × 5 viewports × light/dark)", cells === 40 && changed === cells, `${changed}/${cells}`);
  }
  // 12. Touch size >= 44 at 390 and no horizontal overflow.
  {
    for (const phase of ["before", "after"]) {
      const w = pick(phase, "welcome", "390", "dark", "zh");
      const q = pick(phase, "composer-queue", "390", "dark", "zh");
      if (w) {
        note(
          `${phase} 390: welcome rows >= 44 px and composer attach/send >= 44 px`,
          w.facts.welcomeRows.length === 3 &&
            w.facts.welcomeRows.every((row) => row.rect.height >= 44) &&
            w.facts.attachRect.height >= 44 &&
            w.facts.sendRect.height >= 44,
          `rows=${JSON.stringify(w.facts.welcomeRows.map((r) => r.rect?.height))} attach=${w.facts.attachRect?.height} send=${w.facts.sendRect?.height}`,
        );
      }
      if (q) {
        note(
          `${phase} 390: busy composer attach/send/stop >= 44 px`,
          q.facts.attachRect.height >= 44 && q.facts.sendRect.height >= 44 && q.facts.stopRect.height >= 44,
          `attach=${q.facts.attachRect?.height} send=${q.facts.sendRect?.height} stop=${q.facts.stopRect?.height}`,
        );
      }
    }
    for (const phase of ["after"]) {
      for (const screen of SCREENS) {
        const cap = pick(phase, screen.id, "390", "dark", "zh");
        if (!cap) continue;
        note(`${phase} 390 ${screen.id}: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport.width}`);
      }
    }
  }
  // 13. Owner as-is static audit + dead code/locales removed.
  {
    const auditData = audit ?? staticAudit();
    note("Owner as-is: no sg paint props/classes on ComposerFooter/Tag/Attachment*/Suggestion in changed screens", auditData.paintViolations.length === 0, auditData.paintViolations.join("; ") || "0 paint overrides (layout-only width on sg Attachment allowed)");
    note("Owner as-is: changed screens import sg only through ../ui/solid-glass (no direct third_party path)", auditData.directImports.length === 0, auditData.directImports.join("; ") || "one door only");
    note("dead QueuePanel removed from messages.tsx", !auditData.hasQueuePanel, "export function QueuePanel absent");
    note(
      "dead locale keys removed from both locales (welcome.suggestionA11y, conversation.queue.*) and unreferenced in sources",
      auditData.deadLocaleKeys.zh.length === 0 && auditData.deadLocaleKeys.en.length === 0 && auditData.sourceSuggestionA11yRefs === 0,
      `zh=${JSON.stringify(auditData.deadLocaleKeys.zh)} en=${JSON.stringify(auditData.deadLocaleKeys.en)} refs=${auditData.sourceSuggestionA11yRefs}`,
    );
  }
  // 14. Narrow busy composer keeps ONE toolbar row (768 and 390).
  {
    const rowOk = (cap, maxFooter = 40) => {
      const f = cap.facts.footerRect;
      if (!f || !cap.facts.footerEndRect) return false;
      const band = (r) => r && r.y >= f.y - 1 && r.bottom <= f.bottom + 1;
      return f.height <= maxFooter && band(cap.facts.attachRect) && band(cap.facts.modeRect) && band(cap.facts.stopRect) && band(cap.facts.sendRect) && band(cap.facts.footerEndRect);
    };
    const rowOkWithHeight = (cap, maxFooter) => rowOk(cap, maxFooter);
    const detail = (cap) => `shell=${JSON.stringify(cap.facts.composerShellRect)} footer=${JSON.stringify(cap.facts.footerRect)} attach=${JSON.stringify(cap.facts.attachRect)} mode=${JSON.stringify(cap.facts.modeRect)} stop=${JSON.stringify(cap.facts.stopRect)} send=${JSON.stringify(cap.facts.sendRect)} end=${JSON.stringify(cap.facts.footerEndRect)} tabs=${JSON.stringify(cap.facts.modeTabs.map((t) => ({ id: t.id, text: t.text, w: t.rect?.width })))}`;
    for (const vp of ["1440", "1280", "1024", "768"]) {
      const a = viewportPick("after", "composer-queue", vp);
      if (!a) { note(`after ${vp} composer-queue: single toolbar row captured`, false, "missing capture"); continue; }
      note(
        `after ${vp} composer-queue: busy composer toolbar stays one row (footer <= 40, attach/mode/stop/send in it, shell <= 112)`,
        rowOk(a) && a.facts.composerShellRect && a.facts.composerShellRect.height <= 112,
        detail(a),
      );
    }
    // 768 before/after shell height comparison (before is the plain single-row toolbar).
    const b768 = viewportPick("before", "composer-queue", "768");
    const a768 = viewportPick("after", "composer-queue", "768");
    if (b768 && a768) {
      note(
        "768 composer-queue: shell height delta <= 4 px (before plain row vs after sg ComposerFooter single row; wrapped would be +40)",
        a768.facts.composerShellRect.height <= b768.facts.composerShellRect.height + 4 && a768.facts.footerRect.height <= 40,
        `before shell=${JSON.stringify(b768.facts.composerShellRect)} footer=${JSON.stringify(b768.facts.footerRect)}; after shell=${JSON.stringify(a768.facts.composerShellRect)} footer=${JSON.stringify(a768.facts.footerRect)}`,
      );
      note("768 composer-queue: before/after pixel pair differs", b768.sha256 !== a768.sha256, `before=${b768.sha256.slice(0, 10)} after=${a768.sha256.slice(0, 10)}`);
    }
    const a390 = viewportPick("after", "composer-queue", "390");
    if (a390) {
      note(
        "after 390 composer-queue: busy composer toolbar stays one row at 390 (footer <= 48, all controls inside, shell <= 124)",
        rowOkWithHeight(a390, 48) && a390.facts.composerShellRect && a390.facts.composerShellRect.height <= 124,
        detail(a390),
      );
    }
  }
  // 15. Focused TUI log binding (optional).
  if (tuiLogPath) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    const totals = parseTotals(raw);
    note("focused TUI suites: 0 failed", !!totals && totals.failed === 0, totals ? totals.summary : "no summary line in log");
  }
}

// ---- main ------------------------------------------------------------------
async function main() {
  const recompute = arg("recompute", null);
  let prior = null;
  if (recompute) {
    prior = JSON.parse(readFileSync(path.resolve(recompute), "utf8"));
    for (const capture of prior.captures) {
      captures.push(capture);
      byKey.set(keyOf(capture.phase, capture.screen, capture.viewport, capture.theme, capture.locale), capture);
    }
    harnessRun = prior.harnessRun;
    tuiTerminal = prior.tuiTerminal;
    audit = prior.staticAudit;
  }
  const phases = [
    { id: "before", dir: beforeDir, port: 13980, package: packageHash(beforeDir) },
    { id: "after", dir: afterDir, port: 13981, package: packageHash(afterDir) },
  ];
  if (!recompute) {
    for (const phase of phases) await startStatic(phase.dir, phase.port);
    const chrome = await new Chrome(13983).start();
    await chrome.cdp("DOM.enable");
    await chrome.cdp("Page.setInterceptFileChooserDialog", { enabled: true });
    try {
      for (const phase of phases) {
        if (onlyPhase && phase.id !== onlyPhase) continue;
        if (!onlyScreen && !skipExtra) {
          harnessRun = harnessRun ?? {};
          harnessRun[phase.id] = captureHarness(phase);
          tuiTerminal = tuiTerminal ?? {};
          tuiTerminal[phase.id] = captureTuiTerminal(phase);
        }
        await capturePhase(chrome, phase.id, `http://127.0.0.1:${phase.port}`);
      }
    } finally {
      await chrome.close();
      for (const server of servers) server.close();
    }
    if (!onlyScreen) audit = staticAudit();
  }

  buildAssertions();

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommitFull}`], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  for (const entry of changedFiles.filter((item) => item.kind === "visual")) {
    const beforeFile = path.join(outDir, entry.before);
    const afterFile = path.join(outDir, entry.after);
    const beforeHash = existsSync(beforeFile) ? sha256(readFileSync(beforeFile)) : "missing";
    const afterHash = existsSync(afterFile) ? sha256(readFileSync(afterFile)) : "missing";
    note(
      `visual ${entry.path}: before/after pair exists and differs`,
      beforeHash !== "missing" && afterHash !== "missing" && beforeHash !== afterHash,
      `before=${beforeHash.slice(0, 10)} after=${afterHash.slice(0, 10)} screens=${entry.screens.join(", ")}`,
    );
  }

  const failed = assertions.filter((a) => !a.pass);
  const residuals = {
    visionLimitation:
      "The capture environment's vision model receives only a text description of a screenshot (no pixels), so no visual PASS is claimed; the bundle's screenshots are available for human/vision review, and every assertion here is DOM/text/geometry/luminance based.",
    unreachableInCapture: [
      "The attachment-row harness 'ready' scenario's fixture thumbnail URL (/v1/files/…/thumbnail) is not served by the static build, so the thumbnail block shows the failure placeholder in the harness screenshots; the product demo-approval capture uses the bundled demo-shot asset and shows the ready thumbnail. The five projection states (loading/ready/forbidden/error/file-forbidden) and the terminal face are all captured.",
      "A real file-picker dialog cannot be shown headless; Chrome's file-chooser interception answers Picker.pickImages with web/assets/demo-shot.png, running the real picker path.",
    ],
    decisions: [
      "ComposerPick evaluated for the queue/guide mode control and NOT mounted: the mode control is the kit/sg `Tabs` (two-way selected state + item testIDs `composer-mode-queue`/`composer-mode-guide`, pinned by existing tests and the tests here) and its contract stays; `ComposerPick` is a single-value popover trigger with no tab semantics. The toolbar row uses sg `ComposerFooter`/`ComposerFooterEnd` as-is with the kit Buttons/Tabs inside; the mode Tabs keep their labels only (no icon) so the 768 busy row stays one line within sg ComposerFooter 10/9 pt padding + 4 pt gap (footer 36 px, shell 108 px vs 104 px before; wrapped would be 144 px).",
      "QueuePanel (messages.tsx, previously exported with no product caller or test) removed as dead code together with its four `conversation.queue.*` locale keys; ui-doctrine baseline ratcheted 587→585.",
      "Welcome suggestions use sg `Suggestion` in its `rows` layout with `rowMinHeight={rowHeight.band}` (56) — upstream sg-v2.4.2 already ships `layout=\"rows\"`, `rowMinHeight` and per-option `testID`, so no call-site wrapper is needed for touch size or per-row testIDs. The reading-measure wrapper is layout-only.",
      "The attachment row root is sg `Attachment` with `state` mapped ready→done, loading→processing, forbidden/error/access-denied→error. The per-state faces (loading spinner row, forbidden/error Alerts, file-forbidden Alert), plugin preview, thumbnail block, delivery fact and download action stay children inside `AttachmentContent`/`AttachmentActions`; `attachment-*` testIDs are unchanged.",
      "`Attachment` sg root gets one layout-only `style={{ width: \"100%\" }}` so the card fills the 320 px attachment column (sg's own `fit-content` root collapses to its 160 px minWidth; sg's specimen passes a width the same way). No paint/radius/type/colour prop is passed.",
      "No `AttachmentTrigger` is mounted: there is no whole-card open press (download is the one action); the row's accessible name stays on the layout wrapper (`attachment.a11y`), since sg `Attachment` has no label prop.",
      "No `AttachmentMedia` is mounted: the 280×158 thumbnail block stays a Keel Image/Skeleton block outside sg's 40 pt media square (sg-v2.4.2 `AttachmentMedia` image children now render, but at 40 pt for the chat chip size only; the row's full preview block is a different shape).",
      "Pending chips: `Tag` is sg's 28 pt chip with its built-in remove control; Keel's chip name cap is tightened 28→16 characters so a long name never pushes the 16 pt remove control out of Tag's fixed 176 pt max width. Removal still changes the pending list and keeps `composer.attachmentsA11y` / `composer.attachmentA11y` / `removeAttachmentA11y` (the per-chip accessible label is on the layout wrapper because `Tag` has no label prop; `removeLabel` carries the localized remove sentence).",
    ],
    acceptedDeltas: [
      "Welcome suggestion rows: the old Keel card group (single bordered card with hairline dividers + brand icon tile + chevron) becomes three sg `Suggestion` rows (glass-control each, message glyph, no chevron); row height stays 56 px (`rowMinHeight`), touch floor ≥44 at 390. The accessible name of each row is now the suggestion text itself (old: '填入建议，不会发送：<text>'), so the two App.tui presses moved from `label:` to `id:conversation-welcome-suggestion-N`.",
      "Pending chips: old Keel Badge + trailing x IconButton (two controls) becomes one sg `Tag` (icon + label + inline remove); chip height 28 px, remove control 16 pt (see residual/upstream ask).",
      "Attachment row: Keel Card (pane, 243 px tall at 1280) becomes sg `Attachment` pane (320 px wide, 227 px tall with Keel thumbnail block); the row's accessible name moves from the root to a layout-only wrapper; facts keep name/size/mime/download/delivery; error/forbidden faces remain kit sg-backed Alerts.",
      "Toolbar row: sg `ComposerFooter` gives the row its own padding (4 top, 10 left, 9 right) and 4 pt gaps, so a closed composer shell is 108 px tall at 1440/1280/1024/768 vs 104 px before (+4 px, single row); at 390 the shell is 116 px vs 112 px (+4 px) with attach/send/stop still 44 px. The narrow mode tabs no longer add a 14 pt icon (sg `Tabs` always renders its label, so the old icon-only branch only widened the row and wrapped it to 144 px); the row is one line at 768 and 390 (asserted here and in conversation.web.test.tsx). The hint stays hidden on narrow columns as before; all composer-* controls and testIDs unchanged.",
      "sg `Tabs` mode control remains 30 px at 390 (sg's accepted B3 tab height; unchanged by this slice).",
      "sg `Tag` and `Attachment` have no accessible-label prop: per-chip/per-row labels sit on layout-only wrapper Views (documented above).",
    ],
    upstreamAsks: [
      "sg `Tag`: accept `hitSlop` or a touch-size option for the remove action — pinned Tag's remove control is 16 pt inside the 28 pt chip (below the 44 pt mobile touch floor); Keel does not override sg's face, so the hit target stays as shipped on this slice.",
      "sg `Tag`: a label/accessibilityLabel prop (today the only accessible name of the tag root is `error` or the inner text; Keel puts the richer `附件 <name>` sentence on a wrapper View) and a max-width/label cap prop if longer file names are wanted upstream.",
      "sg `Attachment`: a label/accessibilityLabel prop and a `width: \"full\"` size/boolean so the card can fill a fixed column without the caller passing a layout style width; and an `error`/`forbidden` message slot distinct from `state` so the row's error face does not have to embed an Alert in children.",
      "sg `AttachmentAction`/`AttachmentActions`: a labeled action variant (text + icon) for the download action; today the kit Button is used for the localized '下载/Download' text action.",
      "sg `ComposerFooter`: no prop for label-less/icon-only `Tabs` or for suppressing the footer wrap on narrow columns; the row stays one line at 768/390 because the mode `Tabs` carry their labels only (no added icon), and a future upstream `compact`/`nowrap` prop would let callers drop the layout-only wrapper Views.",
    ],
    residualOwnerItems: [
      "Native macOS evidence not captured here (TUI + packed web only); Slice D owns the native pass if a target is available.",
      "No image-pixel visual review in this environment (vision model receives only text descriptions); human/vision review of shots/ still required for C-axis visual sign-off.",
      "The sg Tag chip's 16 pt remove control and 28 pt chip height at 390 are the pinned upstream behaviour (as-is rule); a touch-size upstream ask is recorded above. Welcome rows and primary composer controls meet the 44 pt floor.",
    ],
  };
  const coverage = {
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: { before: { commit: baseCommit, package: phases[0].package }, after: { commit: codeCommitFull, package: phases[1].package } },
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      screens: SCREENS.map((s) => s.id),
      harnessStates: HARNESS_STATES.map((s) => s.id),
    },
    visual: changedFiles
      .filter((entry) => entry.kind === "visual")
      .map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles
      .filter((entry) => entry.kind === "exempt")
      .map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals,
  };
  const report = {
    change: "keel-ai-elements-adoption",
    slice: "B (#604 composer footer/pending chips, Attachment row, welcome suggestions)",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: coverage.builds,
    matrix: coverage.matrix,
    residuals,
    sg: { pinned: "sg-v2.4.2", beforeSubmodule: execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommit}:third_party/nsh-solid-glass`], { encoding: "utf8" }).trim(), afterSubmodule: execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommitFull}:third_party/nsh-solid-glass`], { encoding: "utf8" }).trim() },
    harnessSourceParity: { after: "committed harness files unchanged (no runtime patch)", before: harnessRun?.before?.harnessPatched ? "detached worktree at base 41e55b8ae: backdrop+restoreAppearance shim written into the detached tree for the screenshot run only (not part of PR diff)" : "unchanged", beforePatched: harnessRun?.before?.harnessPatched ?? null, afterPatched: harnessRun?.after?.harnessPatched ?? null },
    assertions,
    harnessRun,
    tuiTerminal: tuiTerminal
      ? Object.fromEntries(Object.entries(tuiTerminal).map(([phase, value]) => [phase, { ...value, fullText: undefined }]))
      : null,
    staticAudit: audit,
    summary: { captures: captures.length, assertions: assertions.length, failed: assertions.filter((a) => !a.pass).length, uncovered, changedFiles: changedFiles.length },
    changedFiles,
    captures,
    coverage,
  };
  mkdirSync(outDir, { recursive: true });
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
