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
//
// Follow-up regeneration (#569, 2026-12-23): `--reuse` re-renders
// report/coverage/html from the prior report's on-disk historical captures
// (browser not started; shots left historical), matching the B4 follow-up
// pattern. Pass `--before /private/tmp/keel-b2-builds/before/Keel --after
// /private/tmp/keel-b2-builds/after-new/Keel --base-commit 7bcdd846
// --code-commit 700a0881 --diff-base 7bcdd846 --reuse`.
//
// #593 review P1 light harness re-capture: `--light-harness` (with `--reuse`)
// runs the 7 restoreAppearance harness states in LIGHT on the historical B2
// worktrees (before 7bcdd846, after /private/tmp/keel-s3-b2 0776cde5 whose
// web/src equals code commit 700a0881; pin sg-v1.11.1 fa024ff6) with
// colorScheme:"light" + storage {keel:appearance:"light"}, plus a login dark
// control; pixel luma assertions prove light > dark. The 8 harnesses without
// restoreAppearance stay dark-only (recorded in residuals).
// Full command:
//   node openspec/changes/keel-sg-component-migration/evidence/2026-12-21-b2-forms/capture.mjs \
//     --before /private/tmp/keel-b2-builds/before/Keel --after /private/tmp/keel-b2-builds/after-new/Keel \
//     --base-commit 7bcdd846 --code-commit 700a0881 --diff-base 7bcdd846 --reuse --light-harness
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
const reuse = args.includes("--reuse");
const lightHarness = args.includes("--light-harness");
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const lightBeforeWeb = path.resolve(arg("light-before-web", process.env.KEEL_B2_LIGHT_BEFORE_WEB || "/private/tmp/keel-b2-before/web"));
const lightAfterWeb = path.resolve(arg("light-after-web", process.env.KEEL_B2_LIGHT_AFTER_WEB || "/private/tmp/keel-s3-b2/web"));
const beforeDir = path.resolve(arg("before", process.env.KEEL_B2_BEFORE_BUILD || "/private/tmp/keel-b2-builds/before/Keel"));
const afterDir = path.resolve(arg("after", process.env.KEEL_B2_AFTER_BUILD || "/private/tmp/keel-b2-builds/after/Keel"));
const baseCommitInput = arg("base-commit", "7bcdd846");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = arg("diff-base", codeCommit);
const only = arg("only", "all");
const onlyScreens = arg("screens", "").split(",").map((item) => item.trim()).filter(Boolean);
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
  { id: "identity-groups", path: "/identity/groups?fixture=1", wait: '[data-testid="groups-head"], [data-testid="identity-chapter"]' },
  { id: "account-create-bot", path: "/identity/accounts?fixture=1", wait: '[data-testid="identity-chapter"], [data-testid="identity-segment"]', clicks: ['[data-testid="accounts-create"], [data-testid="accounts-create-page"]', '[data-testid="account-create-kind-bot"]'], waitAfter: '[data-testid="account-create-model"]' },
  { id: "groups-create", path: "/identity/groups?fixture=1", wait: '[data-testid="groups-head"], [data-testid="identity-chapter"]', clicks: ['[data-testid="groups-create"], [data-testid="groups-create-page"]'], waitAfter: '[data-testid="group-create-dialog"]' },
  { id: "team-create", path: "/teams?fixture=1", wait: '[data-testid="teams-index"], [data-testid="teams-chapter"]', clicks: ['[data-testid="teams-create"]'], waitAfter: '[data-testid="team-create-dialog"]' },
  { id: "bot-work", path: "/bots/ee6e29c9-1111-4111-8111-ee6e29c9ee6e?fixture=1", wait: '[data-testid="bot-page"], [data-testid="workspace-shell"]', clicks: ['[data-testid="bot-tab-work"], [data-testid="bot-segment-work"]'], waitAfter: '[data-testid="bot-work"]' },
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
  let lightPixels = 0;
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    const luminance = 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
    sum += luminance;
    if (luminance < min) min = luminance;
    if (luminance > max) max = luminance;
    if (luminance > 0.5) lightPixels++;
  }
  return {
    width,
    height,
    averageLuminance: sum / pixels,
    minLuminance: min,
    maxLuminance: max,
    lightPixelFraction: lightPixels / pixels,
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
  lightPixelFraction: Number(png.lightPixelFraction.toFixed(4)),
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
          if (onlyScreens.length && !onlyScreens.includes(screen.id)) continue;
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
          if (screen.clicks) {
            for (const selector of screen.clicks) {
              await chrome.wait(`document.querySelector(${JSON.stringify(selector)})`, 30000);
              await chrome.clickSelector(selector);
              await pause(350);
            }
          }
          if (screen.waitAfter) await chrome.wait(`document.querySelector(${JSON.stringify(screen.waitAfter)})`, 20000);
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
  const invalidHarnessPath = path.join(webDir, "src/ui/kit/components/evidence-b2-select-invalid.tmp.harness.tsx");
  const afterOnly = phase.id === "after";
  const after = (line) => (afterOnly ? `${line}\n` : "");
  const source = `import { expect, open, test } from "nsh/test";

const zh = { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, height: 900, appearance: "light" as const };
const afterOnly = ${afterOnly ? "true" : "false"};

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

test("B2 evidence: login required-stage form", async () => {
  const app = await open("../../../screens/login.harness.tsx", { ...zh, host: { params: { scenario: "login" } } });
  await app.waitFor("id:login-username", { timeout: 15000 });
  await app.waitFor("id:login-password", { timeout: 15000 });
  expect(app.shows("id:login-username")).toBe(true);
  expect(app.shows("id:login-password")).toBe(true);
  expect(app.shows("id:login-submit")).toBe(true);
  expect(app.texts().join("\\n")).toContain("用户名");
  expect(app.texts().join("\\n")).toContain("密码");
  expect(app.shows("id:login-gate")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "login-1024-zh.png"))});
});

test("B2 evidence: provider-add credential reference (env + typed + secret suggestions)", async () => {
  const app = await open("../../../screens/settings-models.harness.tsx", { ...zh, host: { params: { fixture: true } } });
  await app.waitFor("id:provider-add", { timeout: 15000 });
  await app.press("id:provider-add");
  await app.waitFor("id:provider-add-dialog");
  await app.press("id:provider-add-custom");
  await app.waitFor("id:provider-add-endpoint");
  await app.type("id:provider-add-endpoint", "https://cred.example.com/v1");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.type("id:provider-add-id", "cred-demo");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  expect(app.shows("id:provider-add-credential-kind")).toBe(true);
  await app.type("id:provider-add-credential-reference", "provider");
  await app.waitFor("text:/使用环境变量/");
  expect(app.texts().join("\\n")).toContain("使用环境变量");
  expect(app.texts().join("\\n")).toContain("provider_cred_demo");
  expect(app.texts().join("\\n")).toContain("密钥");
  expect(app.shows("id:provider-add-credential-service-key")).toBe(false);
  await app.screenshot(${JSON.stringify(path.join(out, "provider-add-1024-zh.png"))});
});

test("B2 evidence: settings devices add dialog (standalone Switch row)", async () => {
  const app = await open("../../../screens/settings-devices.harness.tsx", { ...zh, host: { params: { scenario: "add" } } });
  await app.waitFor("id:settings-devices-list", { timeout: 15000 });
  await app.press("id:settings-devices-add-open");
  await app.waitFor("id:settings-devices-add", { timeout: 15000 });
  expect(app.shows("id:settings-devices-add-name")).toBe(true);
  expect(app.shows("id:settings-devices-add-skip")).toBe(true);
${afterOnly ? `  expect(app.texts().join("\\n")).toContain("跳过探测");` : `  expect(app.texts().join("\\n")).toContain("Skip the probe");`}
  await app.screenshot(${JSON.stringify(path.join(out, "devices-add-1024-zh.png"))});
});

test("B2 evidence: settings skills addable pane", async () => {
  const app = await open("../../../screens/settings-skills.harness.tsx", { ...zh, host: { params: { scenario: "list" } } });
  await app.waitFor("id:settings-skills", { timeout: 15000 });
  await app.press("label:可添加");
  await app.waitFor("id:settings-skills-addable", { timeout: 15000 });
  expect(app.shows("id:skills-install-source")).toBe(true);
  expect(app.shows("id:skills-install-name")).toBe(true);
  expect(app.shows("id:skills-install-untrusted")).toBe(true);
  expect(app.texts().join("\\n")).toContain("允许未信任源");
${after('  expect(app.accessibility("role:switch[允许未信任源 否]")?.checked).toBe("false");')}  await app.scroll("id:skills-scroll", 420);
  await app.screenshot(${JSON.stringify(path.join(out, "skills-addable-1024-zh.png"))});
});

test("B2 evidence: settings storage add-mount card", async () => {
  const app = await open("../../../screens/settings-storage.harness.tsx", { ...zh, host: { params: { scenario: "list" } } });
  await app.waitFor("id:settings-storage", { timeout: 15000 });
  await app.scroll("id:storage-scroll", 2200);
  await app.waitFor("id:settings-storage-add-mount", { timeout: 15000 });
  expect(app.shows("id:settings-storage-new-name")).toBe(true);
  expect(app.shows("id:settings-storage-new-engine")).toBe(true);
  expect(app.texts().join("\\n")).toContain("新增 mount");
  await app.screenshot(${JSON.stringify(path.join(out, "storage-add-1024-zh.png"))});
});

test("B2 evidence: board sync labeled Switch row", async () => {
  const app = await open("../../../screens/board/harness.tsx", { ...zh, host: { params: { scenario: "success" } } });
  await app.waitFor("id:board-view-sync", { timeout: 15000 });
  await app.press("id:board-view-sync");
  await app.waitFor("id:board-sync", { timeout: 15000 });
  await app.waitFor("id:board-sync-enabled-switch", { timeout: 15000 });
  expect(app.shows("id:board-sync-switch-row")).toBe(true);
${after('  expect(app.accessibility("role:switch[同步 · 启用]")?.checked).toBe("true");\n  expect(app.texts().join("\\n")).toContain("同步 · 启用");\n')}  await app.screenshot(${JSON.stringify(path.join(out, "board-sync-switch-1024-zh.png"))});
});

test("B2 evidence: board automation Switch rows (visible label + first)", async () => {
  const app = await open("../../../screens/board/harness.tsx", { ...zh, host: { params: { scenario: "success" } } });
  await app.waitFor("id:board-view-automation", { timeout: 15000 });
  await app.press("id:board-view-automation");
  await app.waitFor("id:board-automation", { timeout: 15000 });
  await app.waitFor("id:board-watcher-switch-triage-inbox", { timeout: 15000 });
  await app.waitFor("id:board-schedule-switch-morning-queue", { timeout: 15000 });
  expect(app.accessibility("role:switch[停用 triage-inbox]")?.checked).toBe("true");
  expect(app.accessibility("role:switch[暂停 morning-queue]")?.checked).toBe("true");
${after('  expect(app.texts().join("\\n")).toContain("停用 triage-inbox");\n  expect(app.texts().join("\\n")).toContain("暂停 morning-queue");')}  await app.screenshot(${JSON.stringify(path.join(out, "board-automation-switch-1024-zh.png"))});
});

test("B2 evidence: board new-task sheet", async () => {
  const app = await open("../../../screens/board/harness.tsx", { ...zh, host: { params: { scenario: "success" } } });
  await app.waitFor("id:board-new-task", { timeout: 15000 });
  await app.press("id:board-new-task");
  await app.waitFor("id:board-new-task-text", { timeout: 15000 });
  expect(app.shows("id:board-new-task-channel")).toBe(true);
  expect(app.shows("id:board-new-task-claim")).toBe(true);
  await app.press("label:创建后立即认领");
  await app.waitFor("id:board-new-task-lease", { timeout: 15000 });
  expect(app.shows("id:board-new-task-lease")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "board-new-task-1024-zh.png"))});
});

test("B2 evidence: board filter sheet", async () => {
  const app = await open("../../../screens/board/harness.tsx", { ...zh, host: { params: { scenario: "success" } } });
  await app.waitFor("id:board-filter-open", { timeout: 15000 });
  await app.press("id:board-filter-open");
  await app.waitFor("id:board-filter-sheet-body", { timeout: 15000 });
  await app.waitFor("id:board-filter-channel", { timeout: 15000 });
  expect(app.shows("id:board-filter-sheet-body")).toBe(true);
  expect(app.shows("id:board-filter-channel")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "board-filter-1024-zh.png"))});
});

test("B2 evidence: board task needs dialog", async () => {
  const app = await open("../../../screens/board/harness.tsx", { ...zh, host: { params: { scenario: "success", task: "798" } } });
  await app.waitFor("id:board-task-actions", { timeout: 15000 });
  await app.waitFor("id:board-action-needs", { timeout: 15000 });
  await app.press("id:board-action-needs");
  await app.waitFor("id:board-dialog-needs", { timeout: 15000 });
  expect(app.shows("id:board-dialog-needs-search")).toBe(true);
  expect(app.shows("id:board-dialog-needs-submit")).toBe(true);
  await app.screenshot(${JSON.stringify(path.join(out, "board-needs-1024-zh.png"))});
});

test("B2 evidence: Select invalid edge without English fallback", async () => {
  const app = await open("./evidence-b2-select-invalid.tmp.harness.tsx", zh);
  await app.waitFor("id:evidence-select-invalid", { timeout: 15000 });
  expect(app.shows("id:evidence-select-invalid")).toBe(true);
  expect(app.texts().join("\\n")).toContain("请选择协议");
${after('  expect(app.texts().join("\\n")).not.toContain("Invalid");')}  await app.screenshot(${JSON.stringify(path.join(out, "select-invalid-1024-zh.png"))});
});
`;
  const invalidHarness = `import { mount, signal, View } from "nsh";
import { Field, Select } from "../index";

const value = signal<string | null>(null);

mount(() => (
  <View style={{ flex: 1, minHeight: 0, flexDirection: "column", padding: 24, gap: 16 }}>
    <View style={{ width: "100%", maxWidth: 480, flexDirection: "column", gap: 16 }}>
    <Field label="协议" required error="请选择协议">
      <Select
        testID="evidence-select-invalid"
        accessibilityLabel="协议"
        items={[
          { value: "openai", title: "OpenAI 兼容" },
          { value: "anthropic", title: "Anthropic 兼容" },
        ]}
        value={value()}
        onChange={(next) => value.set(next)}
        placeholder="请选择"
        invalid
      />
    </Field>
    </View>
  </View>
));
`;
  writeFileSync(testPath, source);
  writeFileSync(invalidHarnessPath, invalidHarness);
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
    rmSync(invalidHarnessPath, { force: true });
  }
  const harnessShots = [
    ["form", "会话标题"],
    ["choice", "自动重试"],
    ["number-input", "数量"],
    ["input-group", "搜索"],
    ["login", "登录表单（用户名/密码）"],
    ["provider-add", "凭据引用：环境变量 + 输入 + 密钥候选"],
    ["devices-add", "添加设备对话框（跳过探测 Switch 行）"],
    ["skills-addable", "技能可添加面板（控件 + 未信任源 Switch）"],
    ["storage-add", "存储新增 mount 卡片（Input/Select）"],
    ["board-sync-switch", "同步 Switch 行（同步 · 启用）"],
    ["board-automation-switch", "自动化 Switch 行（可见标签 + 无分隔线）"],
    ["board-new-task", "新建任务表单"],
    ["board-filter", "筛选面板"],
    ["board-needs", "任务前置选择对话框"],
    ["select-invalid", "Select 无效边（无英文 Invalid 文案）"],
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

// ---- #593 P1 light harness re-capture --------------------------------------
// Only the harnesses whose root calls restoreAppearance() follow a stored
// appearance (web/src/ui/appearance.ts reads keel:appearance); the 8 kit/
// settings harnesses that mount without that call stay on the dark tokens.
// These 7 states are re-captured in LIGHT from the historical B2 worktrees
// (before 7bcdd846, after /private/tmp/keel-s3-b2 0776cde5 whose web/src equals
// code commit 700a0881; both pin sg-v1.11.1 fa024ff6) with colorScheme:light
// and storage {keel:appearance:"light"}. A login dark control passes the old
// `appearance:"light"` option only (ignored by nsh-testing -> restoreAppearance
// falls back to LAUNCH_APPEARANCE dark), proving the luma assertion fails on
// the old code path.
const LIGHT_HARNESS_STATES = [
  { id: "login", entry: "../../../screens/login.harness.tsx", extra: ', host: { params: { scenario: "login" } }', wait: "id:login-username", lines: [] },
  { id: "provider-add", entry: "../../../screens/settings-models.harness.tsx", extra: ', host: { params: { fixture: true } }', wait: "id:provider-add", lines: ['await app.press("id:provider-add");', 'await app.waitFor("id:provider-add-dialog");', 'await app.press("id:provider-add-custom");', 'await app.waitFor("id:provider-add-endpoint");', 'await app.type("id:provider-add-endpoint", "https://cred.example.com/v1");', 'await app.press("id:provider-add-next");', 'await app.waitFor("id:provider-add-id");', 'await app.type("id:provider-add-id", "cred-demo");', 'await app.press("label:凭据引用");', 'await app.waitFor("id:provider-add-credential-reference");', 'await app.type("id:provider-add-credential-reference", "provider");', 'await app.waitFor("text:/使用环境变量/");'] },
  { id: "board-sync-switch", entry: "../../../screens/board/harness.tsx", extra: ', host: { params: { scenario: "success" } }', wait: "id:board-view-sync", lines: ['await app.press("id:board-view-sync");', 'await app.waitFor("id:board-sync-enabled-switch", { timeout: 15000 });'] },
  { id: "board-automation-switch", entry: "../../../screens/board/harness.tsx", extra: ', host: { params: { scenario: "success" } }', wait: "id:board-view-automation", lines: ['await app.press("id:board-view-automation");', 'await app.waitFor("id:board-automation", { timeout: 15000 });', 'await app.waitFor("id:board-watcher-switch-triage-inbox", { timeout: 15000 });'] },
  { id: "board-new-task", entry: "../../../screens/board/harness.tsx", extra: ', host: { params: { scenario: "success" } }', wait: "id:board-new-task", lines: ['await app.press("id:board-new-task");', 'await app.waitFor("id:board-new-task-text", { timeout: 15000 });'] },
  { id: "board-filter", entry: "../../../screens/board/harness.tsx", extra: ', host: { params: { scenario: "success" } }', wait: "id:board-filter-open", lines: ['await app.press("id:board-filter-open");', 'await app.waitFor("id:board-filter-sheet-body", { timeout: 15000 });'] },
  { id: "board-needs", entry: "../../../screens/board/harness.tsx", extra: ', host: { params: { scenario: "success", task: "798" } }', wait: "id:board-action-needs", lines: ['await app.press("id:board-action-needs");', 'await app.waitFor("id:board-dialog-needs", { timeout: 15000 });'] },
];
const DARK_ONLY_HARNESS_STATES = ["form", "choice", "number-input", "input-group", "devices-add", "skills-addable", "storage-add", "select-invalid"];
const LIGHT_HARNESS_PROVENANCE = {
  before: { worktree: "/private/tmp/keel-b2-before", commit: "7bcdd84634e53144384ee632c629195e868a2cbf", sgPin: "fa024ff69518d48e874895f877ec5c42d827245e (sg-v1.11.1)" },
  after: { worktree: "/private/tmp/keel-s3-b2", commit: "0776cde55d97d2cbe3bca24938d16e7e07844678", webSrcEquals: "700a0881f9fa63af9df4978e4869bfbd52e891c5", sgPin: "fa024ff69518d48e874895f877ec5c42d827245e (sg-v1.11.1)" },
};

function nshTestEnv() {
  const home = process.env.HOME ?? "";
  const stable = path.join(home, ".rustup/toolchains/stable-aarch64-apple-darwin/bin");
  const legacy = path.join(home, ".rustup/toolchains/1.100.1-aarch64-apple-darwin/bin");
  const rustBin = existsSync(stable) ? stable : legacy;
  return { ...process.env, PATH: `${path.join(home, ".cargo/bin")}:${rustBin}:${process.env.PATH ?? ""}`, RUSTUP_TOOLCHAIN: existsSync(stable) ? "stable" : process.env.RUSTUP_TOOLCHAIN };
}

async function captureLightHarnesses() {
  for (const phase of ["before", "after"]) {
    const webDir = phase === "before" ? lightBeforeWeb : lightAfterWeb;
    const expected = LIGHT_HARNESS_PROVENANCE[phase];
    const actual = execFileSync("git", ["-C", webDir, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
    if (actual !== expected.commit) throw new Error(`light harness ${phase} worktree commit ${actual} != expected ${expected.commit}`);
    const sgLine = execFileSync("git", ["-C", path.dirname(webDir), "submodule", "status"], { encoding: "utf8" }).split("\n").find((line) => line.includes("third_party/nsh-solid-glass")) ?? "";
    if (!sgLine.trim().startsWith(expected.sgPin.slice(0, 8)) && !sgLine.includes(expected.sgPin.split(" ")[0])) throw new Error(`light harness ${phase} sg pin mismatch: ${sgLine}`);
    const out = path.join(outDir, "shots", phase, "light");
    mkdirSync(out, { recursive: true });
    const testPath = path.join(webDir, "src/ui/kit/components/evidence-b2-light.tmp.test.tsx");
    const tests = LIGHT_HARNESS_STATES.map((state) => `test("B2 light evidence: ${state.id}", async () => {
  const app = await open(${JSON.stringify(state.entry)}, { ...light${state.extra} });
  await app.waitFor(${JSON.stringify(state.wait)}, { timeout: 15000 });
${state.lines.map((line) => `  ${line}`).join("\n")}
  await app.screenshot(${JSON.stringify(path.join(out, `${state.id}-1024-light-zh.png`))});
});`).join("\n\n");
    const control = `test("B2 light evidence: control old appearance option (login, must stay dark)", async () => {
  const app = await open("../../../screens/login.harness.tsx", { ...zh, appearance: "light", host: { params: { scenario: "login" } } });
  await app.waitFor("id:login-username", { timeout: 15000 });
  await app.screenshot(${JSON.stringify(path.join(out, "control-old-appearance-login-1024-dark-zh.png"))});
});`;
    const source = `import { expect, open, test } from "nsh/test";

const zh = { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1024, height: 900 };
const light = { ...zh, colorScheme: "light" as const, storage: { "keel:appearance": "light" } };

${tests}

${control}
`;
    writeFileSync(testPath, source);
    try {
      const result = spawnSync("nsh", ["test", "--target", "web", "src/ui/kit/components/evidence-b2-light.tmp.test.tsx"], { cwd: webDir, env: nshTestEnv(), encoding: "utf8" });
      if (result.status !== 0) throw new Error(`light harness screenshot test failed (${phase}): ${result.stdout}\n${result.stderr}`);
    } finally {
      rmSync(testPath, { force: true });
    }
    const provenance = LIGHT_HARNESS_PROVENANCE[phase];
    for (const state of LIGHT_HARNESS_STATES) {
      const file = path.join(out, `${state.id}-1024-light-zh.png`);
      if (!existsSync(file)) throw new Error(`light harness screenshot missing: ${file}`);
      const buffer = readFileSync(file);
      const png = decodePng(buffer);
      captures.push(recordShot({ phase, screen: state.id, viewport: "1024", theme: "light", locale: "zh", file: path.relative(outDir, file), facts: { harness: true, lightHarness: true, expectedText: state.id, provenance }, harness: true, lightHarness: true }, buffer, png));
      console.log(`${phase} ${state.id} 1024 light zh luma=${png.averageLuminance.toFixed(3)} lightPx=${png.lightPixelFraction.toFixed(3)}`);
    }
    const controlFile = path.join(out, "control-old-appearance-login-1024-dark-zh.png");
    if (!existsSync(controlFile)) throw new Error(`light control screenshot missing: ${controlFile}`);
    const controlBuffer = readFileSync(controlFile);
    const controlPng = decodePng(controlBuffer);
    captures.push(recordShot({ phase, screen: "control-old-appearance-login", viewport: "1024", theme: "dark", locale: "zh", file: path.relative(outDir, controlFile), facts: { harness: true, lightHarness: true, darkControl: true, oldAppearanceOption: "light", provenance }, harness: true, lightHarness: true, darkControl: true }, controlBuffer, controlPng));
    console.log(`${phase} control-old-appearance-login 1024 dark zh luma=${controlPng.averageLuminance.toFixed(3)}`);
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

/** Changed-file map: every visual row names its own captured pair(s); files
 * whose pixels are not reachable in the packaged product are explicit
 * exemptions with proof. No blanket "unchanged pair is fine" pass: the script
 * asserts each visual row's representative before/after bytes differ. */
const EXEMPTIONS = {
  "web/src/screens/session-list.tsx": ["type 1", "Not mounted by the product App (the workspace list is WorkNavigation). The B2 change is the search Input migration (height/focusStyle -> sg Input + icon=search); verified by TUI probes and the session-freeze/session-list tests. No product route renders it."],
  "web/src/screens/model-picker.tsx": ["type 1", "The only B2 change is removing optionStyle from the RadioGroup (model-picker dialog opened by an interaction not scripted in the matrix). The dialog is covered by model-picker/settings-models TUI tests; accepted touch delta recorded."],
  "web/src/screens/share-dialog.tsx": ["type 1", "Share dialog opens only via the session/Bot share action (not a matrix route). B2 change: searchable Select -> frozen Combobox for the subject picker. Covered by share.tui.test.tsx (add/revoke journey)."],
  "web/src/screens/system-bar.tsx": ["type 1", "B2 owns only the SoundSettings Switch block (sound-settings-enabled), rendered in the system-bar overlay not captured on matrix routes. Covered by books.tui.test.tsx (sound-settings-enabled shows) and system-bar.test.tsx."],
  "web/src/screens/composer-commands.tsx": ["type 1", "The changed form controls (field/input/select/switch/textarea) live in the slash-command argument form, which the fixture conversation does not open. Covered by commands-states.tui.test.tsx / commands.tui.test.tsx; the boolean Switch row is named 启用 <field> (pinned by commands-states.test.tsx role:switch[启用 dryRun], #569); the Select invalid edge (the only invalid-only product site) is captured in the select-invalid harness shot and assert no English 'Invalid'."],
  "web/src/screens/sandbox-grants.tsx": ["type 1", "Sandbox grants Field + add-value Select->frozen Combobox; the matrix has no sandbox-grants route; the grants journey is covered by sandbox-grants.tui.test.tsx."],
  "web/kit/ComponentsPreview.tsx": ["type 1", "Standalone ComponentsPreview host (web/kit/App.tsx, not in the packaged product bundle); its searchable Select -> frozen Combobox change is covered by preview-manifest/ComponentsCanvas tests and the kit gallery; no product pixels."],
  "web/kit/preview/preview-manifest.tsx": ["type 1", "Standalone preview manifest metadata (not in the product bundle); preview-manifest.test.ts and gen-registry --check cover the manifest/exclusion changes; form component contracts are exercised by the kit per-component shots."],
  "web/kit/preview/components-canvas.tsx": ["type 1", "Standalone preview renderer (not in the product bundle); preview-manifest/ComponentsCanvas tests cover the Select defaultValue removal and preview variants; no product pixels."],
  "web/kit/preview/list-preview.tsx": ["type 1", "Standalone preview-only composite ListPreview (not in the product bundle); its Checkbox now passes the visible label (`选择 <title>`) instead of a wrapper a11y name, covered by ComponentsCanvas tests; no product pixels."],
};

const HARNESS_SHOTS = new Set([
  "form", "choice", "number-input", "input-group", "login", "provider-add",
  "devices-add", "skills-addable", "storage-add", "board-sync-switch",
  "board-automation-switch", "board-new-task", "board-filter", "board-needs",
  "select-invalid",
]);
const REGISTRANT = "wedge1";
const CAPTURE_DATE = "2026-12-22";

function visualFor(file) {
  if (file.startsWith("web/src/ui/kit/components/")) {
    const base = file.split("/").pop()?.replace(/\.tsx$/, "") ?? "";
    if (!COMPONENT_IDS.includes(base)) return null;
    return { screens: [`kit-${base}`], representative: `kit-${base}` };
  }
  if (file === "web/kit/kit-manifest.tsx") return { screens: ["kit-select"], representative: "kit-select" };
  if (file === "web/src/screens/login.tsx") return { screens: ["login"], representative: "login" };
  if (file === "web/src/screens/settings.tsx") return { screens: ["settings-general", "provider-add"], representative: "settings-general" };
  if (file === "web/src/screens/settings-credential.tsx") return { screens: ["provider-add"], representative: "provider-add" };
  if (file === "web/src/screens/settings-devices.tsx") return { screens: ["devices-add"], representative: "devices-add" };
  if (file === "web/src/screens/settings-skills.tsx") return { screens: ["skills-addable"], representative: "skills-addable" };
  if (file === "web/src/screens/settings-storage.tsx") return { screens: ["storage-add"], representative: "storage-add" };
  if (file === "web/src/screens/settings-checkpoints.tsx") return { screens: ["settings-checkpoints"], representative: "settings-checkpoints" };
  if (file === "web/src/screens/board/automation.tsx") return { screens: ["board-automation-switch", "board-automation"], representative: "board-automation-switch" };
  if (file === "web/src/screens/board/sync.tsx") return { screens: ["board-sync-switch"], representative: "board-sync-switch" };
  if (file === "web/src/screens/board/task.tsx") return { screens: ["board-needs", "board-task"], representative: "board-needs" };
  if (file === "web/src/screens/board/page.tsx") return { screens: ["board-new-task"], representative: "board-new-task" };
  if (file === "web/src/screens/board/queue.tsx") return { screens: ["board-filter"], representative: "board-filter" };
  if (file === "web/src/screens/books/accounts.tsx") return { screens: ["account-create-bot", "identity"], representative: "account-create-bot" };
  if (file === "web/src/screens/books/bots.tsx") return { screens: ["bot-work"], representative: "bot-work" };
  if (file === "web/src/screens/books/groups.tsx") return { screens: ["identity-groups", "groups-create"], representative: "groups-create" };
  if (file === "web/src/screens/books/teams.tsx") return { screens: ["team-create"], representative: "team-create" };
  if (file === "web/src/screens/books/records.tsx") return { screens: ["records"], representative: "records" };
  if (file === "web/src/screens/work-navigation.tsx") return { screens: ["workspace"], representative: "workspace" };
  return null;
}

function coverageFor(file) {
  if (EXEMPTIONS[file]) return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  const fallback = (() => {
    if (file.startsWith("openspec/changes/keel-sg-component-migration/")) return ["type 1", "Change documentation/evidence-script bookkeeping only (B2 tasks, design/spec/register/lint/evaluation/runbook docs and the capture script)."];
    if (file.startsWith("site/")) return ["type 1", "Site documentation citation anchor refresh (settings.tsx:6643 `settings-plugins` card) and citations.lock.json refresh; node site/scripts/check-citations.mjs PASS (1504 citations); documentation only, no product pixels."];
    if (file === "scripts/web-tests-shards.json") return ["type 1", "Generated shard manifest beside the new B2 test file; node scripts/web-tests-shards.mjs --check PASS (191 files, union matches git ls-files)."];
    if (file === "scripts/kit-disposition.mjs") return ["type 1", "Tooling guard: WAITING registry carries the combobox entry on upstream jixoai/nsh-solid-glass#115 (accepted upstream, pending sg-v2.1.0 tag); --self-test PASS and --web web clean (waiting=2)."];
    if (file === "web/kit/kit-registry.generated.tsx") return ["type 1", "Generated beside its input by web/kit/gen-registry.mjs; --check PASS (kit+preview+pages byte-identical after the dead SwitchSize type-only export removal)."];
    if (file === "web/kit/preview/preview-manifest.test.ts" || file === "web/kit/ComponentsCanvas.test.tsx") return ["type 1", "Test-only change (variant expectations and checkbox/switch role selectors for the sg rows)."];
    if (/\.(test|harness)\.(tsx?|ts)$/.test(file) || /\/harness-/.test(file) || file === "web/src/ui/kit/test/s3-b0-form-contract.ts") return ["type 1", "Test/harness/contract data only; exercised by the kit/TUI/web suites (nsh test runs listed in the PR)."];
    return null;
  })();
  if (fallback) return { kind: "exempt", exemptionType: fallback[0], proof: fallback[1], registrant: REGISTRANT, date: CAPTURE_DATE };
  const mapping = visualFor(file);
  if (!mapping) return { kind: "uncovered", screens: [] };
  const { screens, representative } = mapping;
  const shot = (phase) => representative.startsWith("kit-")
    ? `shots/${phase}/kit/${representative.slice(4)}-1024-dark-zh.png`
    : HARNESS_SHOTS.has(representative)
      ? `shots/${phase}/harness/${representative}-1024-zh.png`
      : `shots/${phase}/matrix/${representative}-1024-dark-zh.png`;
  return {
    kind: "visual",
    screens,
    representative,
    before: shot("before"),
    after: shot("after"),
    registrant: REGISTRANT,
    date: CAPTURE_DATE,
    note: `Captured pair for ${representative} (${screens.join(", ")}); representative ${HARNESS_SHOTS.has(representative) ? "harness state" : representative.startsWith("kit-") ? "kit component card" : "matrix route"} at 1024 zh/dark.`,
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
<p class="muted">Change <code>keel-sg-component-migration</code> batch B2 (#528 #519). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (Keel-painted form components), after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (8 pinned Solid Glass adapters/DRs + Combobox frozen waiting on upstream #115 at B2; upstream #118 enabled-residual at B2, fixed on pinned sg-v2.1.0/sg-v2.1.1). Generated ${escapeHtml(report.generatedAt)}; <code>sg-v1.11.1</code> consumed as-is. Follow-up #569: report/coverage/html regenerated with --reuse from on-disk historical captures (shots unchanged); see residuals.followUp569. #593: 7 harness states re-captured in light from the historical B2 worktrees (before 7bcdd846 / after 0776cde5, sg-v1.11.1) under shots/&lt;phase&gt;/light/; 8 states remain dark-only (see residuals).</p>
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
    { id: "before", dir: beforeDir, port: 13770, commit: baseCommit },
    { id: "after", dir: afterDir, port: 13771, commit: codeCommitFull },
  ];
  for (const phase of phases) {
    phase.package = packageHash(phase.dir);
    if (!reuse) await startStatic(phase.dir, phase.port);
  }
  let prior = null;
  if (reuse && existsSync(path.join(outDir, "report.json"))) {
    // Follow-up: re-render coverage/report from the shots already on disk
    // (mapping/residual-only fixes after the historical capture; browser not
    // started again, shots stay historical).
    prior = JSON.parse(readFileSync(path.join(outDir, "report.json"), "utf8"));
    captures.push(...prior.captures.filter((capture) => !capture.lightHarness && !capture.facts?.lightHarness));
    console.log(`evidence: reuse ${captures.length} captures from the prior report`);
    if (lightHarness) await captureLightHarnesses();
  } else {
    const chrome = await new Chrome(13772).start();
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

  // B2 changes product pixels: every visual changed-file row must show its
  // own before/after pair with differing bytes (no hardcoded pass).
  const diffCounts = new Map();
  for (const capture of captures) {
    if (capture.phase !== "before") continue;
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (!after) { note(`pair/${capture.screen}/${capture.viewport}/${capture.theme}: matching after capture exists`, false, "missing"); continue; }
    if (after.sha256 !== capture.sha256) diffCounts.set(capture.screen, (diffCounts.get(capture.screen) ?? 0) + 1);
  }

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const changedFiles = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const uncovered = changedFiles.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  for (const entry of changedFiles.filter((entry) => entry.kind === "visual")) {
    const beforeFile = path.join(outDir, entry.before);
    const afterFile = path.join(outDir, entry.after);
    const beforeHash = existsSync(beforeFile) ? sha256(readFileSync(beforeFile)) : "missing";
    const afterHash = existsSync(afterFile) ? sha256(readFileSync(afterFile)) : "missing";
    note(`visual ${entry.path}: before/after pair differs (${entry.screens.join(", ")})`, beforeHash !== "missing" && afterHash !== "missing" && beforeHash !== afterHash, `before=${beforeHash.slice(0, 10)} after=${afterHash.slice(0, 10)} representative=${entry.representative} matrixDiffCells=${diffCounts.get(entry.representative) ?? 0}`);
  }

  // #569: disclose matrix identical cells and the dark-only harness capture
  // explicitly (no visual row claims an identical pair as a change).
  const matrixIds = new Set(SCREENS.map((screen) => screen.id));
  const identicalByScreen = new Map();
  for (const capture of captures) {
    if (capture.phase !== "before" || capture.harness || !matrixIds.has(capture.screen)) continue;
    const after = byKey.get(`after/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`);
    if (after && after.sha256 === capture.sha256) {
      identicalByScreen.set(capture.screen, (identicalByScreen.get(capture.screen) ?? 0) + 1);
    }
  }
  note(
    "matrix byte-identical cells are disclosed and exempted (no fake diffs) (#569)",
    (identicalByScreen.get("board-sync") ?? 0) === 8 &&
      (identicalByScreen.get("workspace") ?? 0) === 2 &&
      changedFiles.filter((entry) => entry.kind === "visual" && entry.screens?.some((screen) => screen === "board-sync")).length === 0,
    `identical cells: board-sync=${identicalByScreen.get("board-sync") ?? 0}/8 (fixture lacks boardSyncSetEnabled so SyncEnabledSwitch is hidden; harness board-sync-switch pair is the representative), workspace=${identicalByScreen.get("workspace") ?? 0}/8 (768 welcome-only has no roster search; 1024-dark workspace is the work-navigation representative), total identical matrix cells=${[...identicalByScreen.values()].reduce((sum, n) => sum + n, 0)}`,
  );
  const harnessCaptures = captures.filter((capture) => capture.harness && !capture.lightHarness);
  const lightHarnessCaptures = captures.filter((capture) => capture.harness && capture.lightHarness && capture.theme === "light");
  const darkControlCaptures = captures.filter((capture) => capture.harness && capture.lightHarness && capture.theme === "dark");
  note(
    "harness captures are dark-only (system) for 8 states — explicit exemption (#569)",
    harnessCaptures.length > 0 &&
      harnessCaptures.every((capture) => capture.theme === "system") &&
      DARK_ONLY_HARNESS_STATES.every((id) => harnessCaptures.some((capture) => capture.screen === id)),
    `${harnessCaptures.length} harness captures at theme=system cover ${DARK_ONLY_HARNESS_STATES.length} states (${DARK_ONLY_HARNESS_STATES.join(", ")}); these harnesses do not call restoreAppearance(), so sg tokens render dark even with colorScheme light`,
  );
  const lightByScreen = new Map();
  for (const capture of lightHarnessCaptures) {
    if (capture.phase !== "before") continue;
    const after = lightHarnessCaptures.find((other) => other.phase === "after" && other.screen === capture.screen);
    if (after) lightByScreen.set(capture.screen, { before: capture, after });
  }
  note(
    "light harness re-captures are genuinely light (luma > 0.5; light pixels > 5%) (#593)",
    lightByScreen.size === LIGHT_HARNESS_STATES.length &&
      [...lightByScreen.values()].every(({ before, after }) => before.averageLuminance > 0.5 && after.averageLuminance > 0.5 && (before.lightPixelFraction ?? 0) > 0.05 && (after.lightPixelFraction ?? 0) > 0.05),
    [...lightByScreen.entries()].map(([screen, { before, after }]) => `${screen}: before=${before.averageLuminance} after=${after.averageLuminance}`).join("; "),
  );
  note(
    "light harness before/after pairs differ (real light state on both historical builds) (#593)",
    lightByScreen.size === LIGHT_HARNESS_STATES.length && [...lightByScreen.values()].every(({ before, after }) => before.sha256 !== after.sha256),
    [...lightByScreen.entries()].map(([screen, { before, after }]) => `${screen}: ${before.sha256.slice(0, 10)} != ${after.sha256.slice(0, 10)}`).join("; "),
  );
  note(
    "light harness is not a dark re-capture (old ignored appearance option stays dark) (#593)",
    darkControlCaptures.length > 0 && darkControlCaptures.every((capture) => capture.averageLuminance < 0.1) && lightHarnessCaptures.length > 0 && lightHarnessCaptures.every((capture) => capture.averageLuminance > 0.5 && capture.sha256 !== darkControlCaptures.find((c) => c.phase === capture.phase).sha256),
    darkControlCaptures.map((capture) => `${capture.phase} control dark luma=${capture.averageLuminance}`).join("; "),
  );

  note("before/after packaged bundles differ", phases[0].package.sha256 !== phases[1].package.sha256, `${phases[0].package.sha256.slice(0, 10)} != ${phases[1].package.sha256.slice(0, 10)}`);

  // `--reuse` re-renders the report from the historical capture: the capture
  // happened on a clean tree (prior report's sourceDirtyAtCapture=[]), so carry
  // that historical fact instead of this follow-up's own working-tree edits.
  const dirtyAtCapture = reuse && prior ? prior.sourceDirtyAtCapture ?? [] : gitTrackedDirty();
  note(
    "source tree clean at capture",
    dirtyAtCapture.length === 0,
    reuse && prior ? `reuse: historical capture sourceDirtyAtCapture=${JSON.stringify(dirtyAtCapture)}` : dirtyAtCapture.join(", ") || "no tracked changes",
  );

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
        "Select: sg Select is 30/36 (size sm/md); height ladder (field 34/44 touch) dropped (accepted phone delta). sg Select renders no error text row; invalid-only maps to an edge-only space sentinel (error=\" \") so the sg error edge paints with no hardcoded English text. group headings dropped (searchable group-heading sites moved to frozen Keel Combobox). triggerLeading/renderItemLeading provider logos in books/bots.tsx dropped (recorded residual/upstream request).",
        "Checkbox/Switch: sg row layout (34pt min height; Switch 34x20 track) replaces the Keel bare box/32x18 track; sg has no testID/accessibilityLabel/style. A testID-only no-paint View wrapper carries testID + caller layout style; it carries NO accessibility label, so the native checkbox/switch role has exactly one accessible node and its name is the visible label (no duplicate announcement). Custom accessibilityLabel names that differed are dropped to the visible label; at B2 the pin had no accessibilityLabel prop (upstream parity request noted; pinned sg-v2.1.1 GlassSwitch now has optional accessibilityLabel but the Keel Switch does not pass one yet — follow-up candidate). Label-less Switch product sites (board automation watcher/schedule, board sync) gained visible labels from existing i18n and pass `first` (no 46px divider stub; sync is one labeled row). Switch track hit target is the 34x20 track only (label no longer toggles; before the label was inside the native Switch) — accepted sg row behavior, phone target note: track 34x20 vs 44 floor, row itself ≥46pt; record phone verification. style/touchStyle and size=\"sm\" props dropped.",
        "RadioGroup: sg RadioGroup + Radio composition has fixed 34pt rows; optionStyle (touchTargetStyle/touchStyle) dropped; testID carried by a no-paint View wrapper. orientation maps to sg axis.",
        "NumberInput: direct re-export; legacy defaultValue/steps/size/height/placeholder/invalid/readOnly/prefix/suffix/onValueChange/testID/a11y dropped (0 product call sites; gallery/harness migrated to sg controlled value/onChange/label; no testID on sg, selectors use the required label). Disabled visual state is identical to default (upstream #118).",
        "Textarea: direct re-export; sg heights rows*20+16 and padding replace the Keel frame; testID lands on input + ${testID}-field wrapper. work-navigation.tsx project description omitted rows and now passes rows={3} explicitly (legacy 3-row height preserved); surfaces/speech/index.tsx TTS text still omits rows — Keel default was 3 rows vs sg default 4, an accepted 3→4 height delta at that site (recorded here; no local override prop).",
        "Combobox: WAITING on upstream jixoai/nsh-solid-glass#115; accepted upstream 2026-12-21 (additive pass-throughs on the sg-v2.0.0 worktree, targeted tag sg-v2.1.0 not released yet). File frozen unchanged (nsh/base + S2-A lint opt-out kept) and searchable Select sites use the frozen Keel Combobox (single-select via value array, cleanable=false). No migration claim; pin stays sg-v1.11.1 in B2.",
        "Settings credential prefix: ghost Select replaced by an sg ToggleGroup (env/secret) inside the frozen Combobox prefix slot; the ToggleGroup's own 32pt tray is centered in a layout-only View wrapper inside the 36/44pt shell (no paint). Captured in the provider-add credential reference harness shot with env/secret/typed items.",
        "Alignment test: the old ghost-Select kindRow same-band helper and kind backgroundColor null assertion no longer apply because the sg ToggleGroup prefix is a 32pt tray with its own sg surface inside the one 34pt Combobox shell; alignment.test.tsx now pins TUI center equality and graphical 32/32 height + center 0 explicitly (same-band height coverage kept on the graphical target), and the Combobox shell fill assertion remains; recorded here and in the PR.",
      ],
      residualOwnerItems: [
        "UPSTREAM BLOCKING RESIDUAL AT B2 DELIVERY — jixoai/nsh-solid-glass#118 (then OPEN, P1, filed by Owner 2026-12-21; CLOSED/fixed on pinned sg-v2.1.0/sg-v2.1.1 by upstream #120/#124): disabled visual states are invisible on GlassCheckbox/GlassRadio/RadioGroup/GlassNumberInput (disabled identical to default), GlassSwitch disabled keeps label/detail at full brightness, and a label-less GlassSwitch paints a stray 46px top divider. Keel-side label-less Switch sites are fixed (visible label + first; sync/automation captures show no divider stub) and wrappers carry no a11y label; B2 makes NO Keel paint override/fork and does NOT claim disabled visuals as changed. Disabled cells in kit-checkbox/kit-radio-group/kit-number-input/kit-switch are identical to default and are kept as documentation of #118. Resolution: upstream release then separate pin bump/adapter follow-up. Recorded in evidence residuals here, retained-upstream-register §2/§4, design §4/§5, tasks B2.4/B2.5/B2.14, spec, and PR body.",
        "Combobox waiting at B2 on jixoai/nsh-solid-glass#115: accepted upstream 2026-12-21; #115 shipped in pinned sg-v2.1.0/sg-v2.1.1 (#119). combobox is now a registry migrating candidate (waiting=0) but NOT migrated: combobox.tsx stays frozen unchanged with its S2-A lint opt-out as the one unmigrated-candidate exception; a separate B2 follow-up PR migrates it.",
        "ProviderLogo marks in books/bots.tsx Select call sites (bot-default-model, bot-rebind-account, bot-create-model) moved out of the field: sg Select has no triggerLeading/renderItemLeading slots; recorded upstream request (generic leading/renderItem slot parity).",
        "Checkbox/Switch visible-label a11y: custom accessibilityLabel names on 9 Checkbox sites and 9 Switch sites (8 custom each; B0-re-audited; #569 corrected the B2 text that said 10 Switch sites) were dropped to the visible label because sg GlassCheckbox/GlassSwitch at the B2 pin had no accessibilityLabel prop; wrapper a11y is removed (testID-only wrapper; no duplicate announcement). Recorded upstream parity request for accessibilityLabel; selectors/tests use role:checkbox|switch[visible label] or id:<testID> >> role. Pinned sg-v2.1.1 GlassSwitch has an optional accessibilityLabel that wins over label; Keel Switch does not pass one yet (follow-up candidate).",
        "Switch track hit target 34x20 only (label no longer toggles); phone 390 verification required for the track row (row ≥46pt, track 34x20 vs 44 floor); accepted sg row behavior, no touch override.",
        "UPSTREAM VISUAL RESIDUAL — dark on-Switch thumb contrast (#569 item 7): sg GlassSwitch on-state track is token primary (dark oklch(0.94 0 0), ~rgb 235) and the thumb is token knob (dark oklch(0.97 0 0), ~rgb 245) — WCAG 2.x contrast approx 1.09:1 in dark (relative luminance L(245)=0.913 vs L(235)=0.831 -> (0.913+0.05)/(0.831+0.05)=1.09) (settings-general-1440-dark-zh, board-automation-1024-dark-zh). This is upstream sg Switch rendering; jixoai/nsh-solid-glass had no open issue for it (open issue list checked 2026-12-23) and no duplicate issue was opened; Keel and the sg submodule were NOT modified; recorded as upstream visual residual for pin-bump follow-up.",
        "UPSTREAM VISUAL RESIDUAL — unselected Radio affordance (#569 item 11): sg GlassRadio unselected draws field() without the 42% foreground boundary edge GlassCheckbox uses, so the unselected ring is faint against the dark card (kit-radio-group dark cells). Upstream sg rendering; not restyled in Keel (no local paint, no submodule change); no open upstream issue covers it (open list checked 2026-12-23); recorded as upstream visual residual.",
        "UPSTREAM VISUAL RESIDUAL — label-less Separator center seam (#569 item 10): sg Separator(horizontal) always lays out two flex:1 1px rules with gap 10 and renders the optional label between them, so a label-less Separator paints two segments with a 10px gap at the center. Visible above the 订阅源 card in skills-addable (segments x 24..506 and 517..999 with a 10px gap; same in before and after). Upstream sg Separator rendering (keel separator.tsx is a DR); no Keel restyle and no submodule change; recorded as upstream visual residual.",
        "MATRIX IDENTICAL-CELL EXEMPTION (#569 item 8): board-sync matrix route before/after pairs are byte-identical at 390/768/1024/1440 x light/dark (8 cells) because the fixture board transport exposes boardSyncStatus but not boardSyncSetEnabled, so canSwitchSync() is false and SyncEnabledSwitch does not render on /board/sync?fixture=1; the migrated sync row is evidenced by the board-sync-switch harness pair. workspace 768 light/dark before/after pairs are byte-identical (2 cells) because the migrated work-navigation search Input lives in the roster column, which only the 768 workspace does not render (the 768 capture is welcome-only, 137 chars; the 390 capture does render the roster, 153 chars, and differs in 6/8 cells; roster at 1024/1440, and the 1024-dark workspace pair is the work-navigation representative). No visual row claims any identical matrix pair.",
        "HARNESS LIGHT COVERAGE / DARK-ONLY EXEMPTION (#569 item 9; corrected by #593): the B2 harness capture passed `appearance:'light'` to nsh-testing `open()`, which ignores that option (OpenOptions exposes `colorScheme`, not `appearance`), so the historical B2 harness shots are dark (average luminance 0.0006..0.029). A harness follows a stored appearance only if its root calls restoreAppearance() (web/src/ui/appearance.ts reads keel:appearance; web/nsh.json appearance=dark is the launch default). LIGHT-COVERED (7 states, re-captured in this follow-up with colorScheme:'light' + storage {keel:appearance:'light'} from the historical B2 worktrees before 7bcdd846 / after 0776cde5 whose web/src equals code commit 700a0881, both pin sg-v1.11.1 fa024ff6; shots under shots/<phase>/light/; measured pixel luma 0.510..0.798 with 18.2..98.2% light pixels (luminance > 0.5), vs 0.0006..0.029 dark): login, provider-add, board-sync-switch, board-automation-switch, board-new-task, board-filter, board-needs. A login dark control (old `appearance:'light'` option only -> ignored, restoreAppearance falls back to LAUNCH_APPEARANCE dark, measured luma 0.042, 3.7% bright pixels at RGB>128 / 0.7% at luminance>0.5) proves the light luma assertion fails on the old code path. DARK-ONLY EXEMPTION (8 states; group/matrix/kit shots remain representative): form, choice, number-input, input-group, devices-add, skills-addable, storage-add, select-invalid — their harnesses mount without restoreAppearance() so sg tokens render dark even with colorScheme light; light theme for the form/control components is covered by the matrix route light/dark pairs and the kit per-component light/dark cards. These 7 light harness shots are historical re-captures from the historical B2 worktrees, not current-main/current-head captures.",
        "DEVICES-ADD ZH ENGLISH COPY (#569 item 12): root cause was settings-devices.harness.tsx calling setLocale(en) at module scope, which overrode the packaged capture's zh-CN launch locale (the product screen uses settings.devices.add.skipProbe = 跳过探测). Fixed in this follow-up: the harness follows the launch locale and the TUI test pins en itself (setLocale en + open locale/localeSettings en). The historical devices-add-1024-zh shot (and the historical capture assertion) stays English because shots are historical (not re-captured); the capture script now expects 跳过探测 for after.",
        "input-group/password-input stay retained/frozen pending the InputGroup evaluation (s3-b2-input-group-password-evaluation.md); no implementation change in B2.",
        "B2.14 lint exit gate adjusted per Owner decision: --root web/src/ui/kit clean 83 consumer files after select migrates; combobox.tsx opt-out remains as the single waiting exception; --root web clean 431 consumer files / only the 2 recorded open-intelligent hits.",
      ],
      overclaimNote: "Every visual changed-file row has its own captured before/after pair with differing bytes (asserted in this script): kit per-component cards for component modules, kit-select for kit-manifest, settings-general+provider-add for settings.tsx, provider-add for settings-credential, devices-add/skills-addable/storage-add harness states for those setting screens, board-sync-switch/board-automation-switch harness rows, board-new-task/board-filter/board-needs for board page/queue/task, account-create-bot/groups-create/team-create/bot-work for books files, workspace/records matrix routes, and site/preview docs/tests/tooling as explicit type-1 exemptions. Standalone preview host files are not in the packaged product bundle (exempt with proof). Unchanged matrix screens (kit, kit-combobox, board, board-sync product route, settings, settings-models, settings-models-empty, settings-devices, settings-skills, settings-storage) are not used as representative evidence; their changed branches are covered by the harness pairs above.",
      unreachableInCapture: [
        "share dialog, model picker dialog, session-list product mount, system-bar sound switch, composer slash-command form (type 1 exemptions with TUI/web test proofs)",
        "standalone ComponentsPreview host (web/kit/App.tsx) and preview-specific files (not in product package; type 1 exemptions with preview tests + gen-registry proof)",
        "Disabled visual states on Checkbox/Radio/RadioGroup/NumberInput/Switch were upstream #118 at B2: unchanged from default in both builds; not claimed as changed; fixed on pinned sg-v2.1.0/sg-v2.1.1.",
      ],
      followUp569: {
        issue: "#569 (S3 B2 follow-up P2s) + #575 B4.10b leftover, 2026-12-23",
        historicalVsRegenerated:
          "matrix/kit/harness captures and their shots/ are HISTORICAL from the B2 capture at code commit 700a0881 (after build sha256 818a407c..., package files 83); report.json, coverage.json and report.html were REGENERATED with --reuse from those on-disk historical captures (no browser run; shots byte-identical). #593 adds 14 HISTORICAL LIGHT RE-CAPTURE shots under shots/<phase>/light/ (7 states x before/after + 2 login dark controls) from the historical B2 worktrees (before 7bcdd846, after 0776cde5 with web/src equal to 700a0881; both pin sg-v1.11.1 fa024ff6) — not current-main/current-head captures. The report's codeCommit/baseCommit/diffBaseCommit remain the B2 capture commits; the follow-up code changes are outside the historical diff and listed here.",
        codeChanges: [
          "web/src/screens/composer-commands.tsx: boolean command Switch visible name 开/关 -> 启用 <field label> (behavior unchanged; pinned by commands-states.test.tsx role:switch[启用 dryRun]).",
          "web/src/screens/settings-devices.harness.tsx: removed module-scope setLocale(en); harness now follows launch locale (zh evidence capture renders 跳过探测; TUI tests pin en via openDevices). settings-devices.tui.test.tsx gained the zh-harness case; historical devices-add-1024-zh shot stays English (not re-captured).",
          "web/locales/zh-CN.json + en.json: removed 4 dead keys (board.newTask.needA11y, board.task.dialog.needA11y, board.sync.switch.onA11y, board.sync.switch.offA11y).",
          "Removed 7 unused height-helper imports (5 fieldHeightProp + 2 fieldHeight): settings-credential.tsx (fieldHeight), books/bots.tsx (fieldHeight, fieldHeightProp), books/accounts.tsx (fieldHeightProp), books/groups.tsx (fieldHeightProp), board/page.tsx (fieldHeightProp), board/task.tsx (fieldHeightProp).",
          "web/src/ui/kit/components/b2-forms.test.tsx + harness-b2-forms.tsx: committed tests pin Switch first divider (40 vs 41), Textarea rows height (rows*20+16; omitted = 4-row default 96), and Select invalid-only edge sentinel (destructive edge, no English Invalid); headless geometry case also run by CI web-extras.",
          "docs: design.md §3/§4/§5 and s3-b0-selector-a11y-touch.md/tasks.md B2.5 unified Switch a11y count to 9 sites / 8 custom (B0 table 10 tags / 7 files); design §3/§4/§5 synced to post-wrapper-removal a11y and #115/#118 current state; tasks.md B4.10b annotated non-vision fallback (fde2e #130).",
          ".github/workflows/ci.yml: web-extras runs b2-forms.test.tsx headless so the pixel geometry case is CI-enforced.",
          "Evidence review #593: capture.mjs --light-harness re-captures 7 restoreAppearance harness states in light from the historical B2 worktrees (before 7bcdd846 / after 0776cde5 whose web/src equals 700a0881; sg-v1.11.1) with colorScheme:light + storage {keel:appearance:light}, plus a login dark control from the old ignored appearance option; pixel luma/light-pixel assertions prove light vs dark. 8 states stay dark-only with the honest reason. Residuals corrected: on-Switch contrast 1.09:1, workspace 390 has roster (only 768 welcome-only), item-5 split 5 fieldHeightProp + 2 fieldHeight.",
        ],
        evidenceContract:
          "report.json/coverage.json/report.html rendered by capture.mjs --reuse (+ --light-harness for the 7 light harness states, #593); s3-evidence-template --check --base 7bcdd846 --head 700a0881 --coverage ... --dir ... validates the historical 71 changed files (UNCOVERED=0); run on the committed clean head it PASSes (reviewer verified PASS, 71 files, UNCOVERED=0; the only failing condition on a dirty worktree was the template's pre-commit dirty-tree refusal, same as B4 follow-up #584).",
      },
    },
  };
  const report = {
    change: "keel-sg-component-migration",
    slice: "S3 B2 form components (#528 #519)",
    ownerRule: "Pinned sg-v1.11.1 consumed as-is; no Keel surface/ink/geometry/radius/shadow override; layout-only/testID-only wrappers only (Owner 2026-12-19); combobox waiting on upstream jixoai/nsh-solid-glass#115 (Owner Option 1; accepted upstream pending sg-v2.1.0 tag); upstream #118 disabled-state gaps recorded as blocking residual.",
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
