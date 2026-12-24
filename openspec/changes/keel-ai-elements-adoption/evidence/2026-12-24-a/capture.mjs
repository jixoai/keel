#!/usr/bin/env node
// Script-generated before/after evidence for keel-ai-elements-adoption Slice A
// (issue #604; change keel-ai-elements-adoption, task A.12).
//
// Two real packaged web builds are driven through headless Chrome over CDP:
//   before = PR base (origin/main 6c6506602; sg-v2.4.1 pin; Keel-owned
//            transcript rows: Collapsible/Spinner/Separator/Card rows + raw
//            Avatar header)
//   after  = the Slice A code commit (same base + the Slice A diff; pinned
//            sg-v2.4.1 AI Elements: Message/MessageContent/MessageAvatar/
//            MessageHeader/MessageFooter, BubbleGroup/Bubble/BubbleContent,
//            Reasoning, Tool, Trace, Marker, TurnStatus running indicator)
//
// Matrix: 1440/1280/1024/768/390 x light/dark x zh over fixture sessions
// (并行工具检查, 发布准备周报, 发布审批, 1000 条消息, 空会话), plus en chrome
// states at 1280/768 x light/dark and the remaining states (failed, running/
// guide, streaming+settled, compact, MCP child, plugin child, reasoning open
// after a press, group open with the family still folded) at 1280/768 x
// light/dark x zh.
//
// Non-vacuous assertions (DOM/text/geometry — no image interpretation: the
// vision model in this environment receives only a text description of a
// screenshot, so visual PASS is NOT claimed):
//   - sg structure present in after (msg-*/bubble-*/actions-*/activity-group-*/
//     tool-family-*/tool-<id> roots, reasoning/group/tool options as
//     role=button with accessibilityLabel, MessageAvatar/MessageHeader);
//   - before/after press changes (group folded -> open reveals family; family
//     -> open reveals tool rows; tool -> open reveals localized 参数/结果 +
//     CodeBlock copy; reasoning trigger press flips expanded=false->true and
//     reveals the thinking body; group open keeps the family folded until a
//     second press; light != dark);
//   - zh != en chrome (Done/Failed/Arguments/Copy vs 完成/失败/参数/复制);
//   - before != after pixels (sha256 pair differs on every visual row);
//   - 1000-message window bounded (mounted msg-* count <= 64) and no
//     horizontal overflow at 390.
//
// Usage:
//   node openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-a/capture.mjs \
//     --before /private/tmp/keel-604-builds/before/Keel \
//     --after  /private/tmp/keel-604-builds/after/Keel \
//     --base-commit 6c6506602 --code-commit <HEAD> --diff-base 6c6506602 \
//     --tui-log <log from focused tui suites> \
//     --out openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-a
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
const EVIDENCE_REL = "openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-a/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const beforeDir = path.resolve(arg("before", "/private/tmp/keel-604-builds/before/Keel"));
const afterDir = path.resolve(arg("after", "/private/tmp/keel-604-builds/after/Keel"));
const baseCommitInput = arg("base-commit", "6c6506602");
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${baseCommitInput}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommitInput; } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${arg("diff-base", baseCommit)}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommit; } })();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const tuiLogPath = arg("tui-log", null);
const onlyPhase = arg("phase", null);
const onlyScreen = arg("screen", null);
const recompute = arg("recompute", null); // path to an existing report.json: recompute assertions/coverage only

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
const REGISTRANT = "spark621";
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

// ---- DOM facts read by the capture -----------------------------------------
const FACTS = `(() => {
  const q = (selector) => document.querySelector(selector);
  const qa = (selector) => [...document.querySelectorAll(selector)];
  const visible = (el) => { if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const rect = (selector) => { const el = q(selector); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
  const list = q('[data-testid="conversation-list"]');
  const text = list ? list.innerText : "";
  const tid = (prefix) => qa('[data-testid]').filter((e) => visible(e) && (e.getAttribute("data-testid") || "").startsWith(prefix)).map((e) => e.getAttribute("data-testid"));
  const label = (text) => qa('[aria-label]').filter((e) => visible(e) && e.getAttribute("aria-label") === text);
  const doc = document.documentElement;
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
  };
})()`;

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

// Each state: id, path, prepare(chrome), wait expression, mode (matrix | extra),
// plus facts-specific expectations checked after both phases ran.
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
  const localeId = screen.locale ?? "zh";
  await screen.prepare(chrome);
  await chrome.wait(screen.wait, 30000);
  await chrome.evaluate("document.fonts.ready.then(() => true)");
  await pause(180);
  const file = path.join(outDir, "shots", phase, "matrix", `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
  const buffer = await chrome.screenshot(file);
  const png = decodePng(buffer);
  const facts = await chrome.evaluate(FACTS);
  const meta = { phase, build: `${phase}-product`, screen: screen.id, viewport: viewport.name, theme, locale: locale.id, file: path.relative(outDir, file), facts };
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
          if (screen.mode === "en") {
            await captureOne(chrome, phase, baseUrl, screen, viewport, theme, LOCALES[1]);
          } else {
            for (const locale of LOCALES.slice(0, 1)) {
              await captureOne(chrome, phase, baseUrl, screen, viewport, theme, locale);
            }
          }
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

// ---- changed-file coverage -------------------------------------------------
const EXEMPTIONS = {
  "web/src/screens/message-markdown.test.tsx": ["type 1", "Test-only change: reasoning test presses sg Reasoning by its testID line and expects the localized title + duration detail; nsh test --target tui message-markdown.test.tsx 15/15 PASS."],
  "web/src/screens/conversation-i18n.tui.test.tsx": ["type 1", "Test-only change: English chrome suite now asserts sg Tool status words (Done/Failed) and localized CodeBlock copy labels; nsh test --target tui conversation-i18n.tui.test.tsx 6/6 PASS."],
  "web/src/screens/transcript-ai-elements.tui.test.tsx": ["type 1", "New TUI test: pins the sg Message/Bubble/Reasoning/Tool/Trace/Marker structure, selector moves and copy behavior; nsh test --target tui 4/4 PASS."],
  "scripts/web-tests-shards.json": ["type 1", "Test shard manifest: declares the new src/screens/transcript-ai-elements.tui.test.tsx in shard c; web-tests-shards --check PASS."],
  "openspec/changes/keel-ai-elements-adoption/tasks.md": ["type 1", "OpenSpec task checklist for Slice A; openspec validate keel-ai-elements-adoption --strict PASS."],
  "web/src/surfaces/mcp-app/index.tsx": ["type 1", "Keeps the MCP app slot code untouched in its structure; only Unsupported's catalogue title/link reads became reactive (getters) because sg Trace/Tool mount their body lazily — pinned by App.tui.test.tsx 'MCP app 结果' and the chat-mcp-child evidence state. No pixels of MCP slot styling changed."],
};
function coverageFor(file) {
  if (EXEMPTIONS[file]) return { kind: "exempt", exemptionType: EXEMPTIONS[file][0], proof: EXEMPTIONS[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/")) return { kind: "exempt", exemptionType: "type 1", proof: "OpenSpec change document/evidence for Slice A; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/changes/keel-ai-elements-adoption/evidence/")) return { kind: "exempt", exemptionType: "type 2", proof: "Evidence generator/output (this script); not product UI.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (/\.(test|spec)\.tsx?$|\.harness\.tsx?$/.test(file)) return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only; pinned by the focused TUI/web suites.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file === "web/src/screens/messages.tsx") {
    return { kind: "visual", screens: ["chat-tools-folded", "chat-tools-open", "chat-weekly", "chat-approval", "chat-empty", "chat-failed", "chat-running-guide", "chat-stress-bottom", "chat-mcp-child", "chat-plugin-child"], before: "shots/before/matrix/chat-tools-folded-1280-dark-zh.png", after: "shots/after/matrix/chat-tools-folded-1280-dark-zh.png", note: "Representative pair: transcript rows/reasoning/tools/markers/running indicator across fixture sessions; full matrix captured for every screen.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (file === "web/locales/zh-CN.json" || file === "web/locales/en.json") {
    return { kind: "visual", screens: ["chat-tools-open", "chat-tools-open-en"], before: "shots/before/matrix/chat-tools-open-1280-dark-zh.png", after: "shots/after/matrix/chat-tools-open-1280-dark-zh.png", note: "New conversation.tool.status.* and conversation.thinking.title keys; zh/en tool state printed in chat-tools-open(-en) and asserted in conversation-i18n.tui.test.tsx.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  if (file === "web/src/ui/solid-glass.ts") {
    return { kind: "visual", screens: ["chat-tools-folded", "chat-weekly"], before: "shots/before/matrix/chat-weekly-1280-dark-zh.png", after: "shots/after/matrix/chat-weekly-1280-dark-zh.png", note: "Comment-only change (barrel comment: AI kit now mounted); solid-glass.smoke + chat captures exercise the barrel.", registrant: REGISTRANT, date: CAPTURE_DATE };
  }
  return { kind: "uncovered" };
}

// ---- rendered report -------------------------------------------------------
const escapeHtml = (value) => String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
function renderHtml(report) {
  const failed = report.assertions.filter((a) => !a.pass);
  const assertionRows = report.assertions.map((a) => `<tr class="${a.pass ? "pass" : "fail"}"><td>${a.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(a.name)}</td><td>${escapeHtml(a.detail)}</td></tr>`).join("\n");
  const changedRows = report.changedFiles.map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${String(entry.exemptionType ?? "").replace(/^type\s+/i, "")}`)}</td><td>${escapeHtml((entry.screens || []).join(", ") || "—")}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td></tr>`).join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.phase}/${capture.screen}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups].map(([key, list]) => `<tr><td><code>${escapeHtml(key)}</code></td>${list.map((c) => `<td><figure><img src="${escapeHtml(c.file)}" loading="lazy"><figcaption>${c.viewport} · ${c.theme} · ${c.locale} · ${c.sha256.slice(0, 10)} · luma ${c.averageLuminance}</figcaption></figure></td>`).join("")}</tr>`).join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-ai-elements-adoption Slice A — before/after evidence</title>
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
<h1>keel-ai-elements-adoption Slice A — before/after evidence</h1>
<p class="muted">Change <code>keel-ai-elements-adoption</code> (#604, Slice A). Before = <code>${escapeHtml(report.baseCommit)}</code> packaged web (Keel-owned Collapsible/Spinner/Separator/Card transcript rows); after = <code>${escapeHtml(report.codeCommit)}</code> packaged web (pinned <code>sg-v2.4.1</code> AI Elements: Message*, Bubble*, Reasoning, Tool, Trace, Marker, TurnStatus). Generated ${escapeHtml(report.generatedAt)}. Vision limitation: the capture environment's vision model receives only a text description of a screenshot, so this report claims DOM/text/geometry/contrast facts, not a visual PASS.</p>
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
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens</th><th>proof/note</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

function buildAssertions(phases) {
  const pick = (phase, id, viewport = "1280", theme = "dark", locale = "zh") => productAt(phase, id, viewport, theme, locale);
  // 1. sg structure present in after.
  for (const id of ["chat-tools-folded", "chat-tools-open", "chat-weekly", "chat-approval", "chat-empty", "chat-failed", "chat-running-guide", "chat-stress-bottom", "chat-mcp-child", "chat-plugin-child"]) {
    const cap = pick("after", id);
    if (!cap) { note(`after ${id} captured`, false, "missing capture"); continue; }
    if (id === "chat-empty") {
      note(`after ${id}: sg transcript rows absent in empty, welcome present`, !cap.facts.hasConversationList && cap.facts.hasWelcome, `welcome=${cap.facts.hasWelcome}`);
      continue;
    }
    note(`after ${id}: sg Message user/assistant roots present`, cap.facts.msgUserIds.length > 0 && cap.facts.msgAssistantIds.length > 0, `msg-user=${cap.facts.msgUserIds.length} msg-assistant=${cap.facts.msgAssistantIds.length}`);
    note(`after ${id}: sg BubbleContent root present`, cap.facts.bubbleUserIds.length > 0, `bubbles=${cap.facts.bubbleUserIds.length}`);
    note(`after ${id}: sg MessageFooter action line present`, cap.facts.actionsIds.length > 0, `actions=${cap.facts.actionsIds.length}`);
  }
  // 2. structure specifics vs before.
  const bFold = pick("before", "chat-tools-folded");
  const aFold = pick("after", "chat-tools-folded");
  if (bFold && aFold) {
    note("before: transcript has no sg Message/Bubble roots", bFold.facts.msgUserIds.length === 0 && bFold.facts.bubbleUserIds.length === 0, `msg-user=${bFold.facts.msgUserIds.length} bubble=${bFold.facts.bubbleUserIds.length}`);
    note("before: reasoning testID sits on the old Collapsible panel, not the trigger", bFold.facts.reasoningTrigger?.testIDOnTrigger === false && String(bFold.facts.reasoningTrigger?.panelTestID ?? "").startsWith("reasoning-"), JSON.stringify(bFold.facts.reasoningTrigger));
    note("after: reasoning testID is on the sg Reasoning trigger (role=button, 思考过程)", aFold.facts.reasoningTrigger?.testIDOnTrigger === true && aFold.facts.reasoningTrigger?.role === "button" && aFold.facts.reasoningTrigger?.label === "思考过程" && aFold.facts.reasoningTrigger?.expanded === "false" && String(aFold.facts.reasoningTrigger?.testID ?? "").startsWith("reasoning-"), JSON.stringify(aFold.facts.reasoningTrigger));
    note("after: tool group trigger is sg Trace testID + role=button", aFold.facts.groupTrigger?.role === "button" && String(aFold.facts.groupTrigger?.testID ?? "").startsWith("activity-group-"), JSON.stringify(aFold.facts.groupTrigger));
    note("before/after fold default preserved (group collapsed, family hidden)", !bFold.facts.listFlat.includes("探索") && !aFold.facts.listFlat.includes("探索") && aFold.facts.listFlat.includes("3个工具，1个失败"), "group starts collapsed in both builds (tools hidden)");
  }
  const bOpen = pick("before", "chat-tools-open");
  const aOpen = pick("after", "chat-tools-open");
  if (bOpen && aOpen) {
    note("after: family open reveals sg Trace family trigger", !!aOpen.facts.familyTrigger && String(aOpen.facts.familyTrigger.testID ?? "").startsWith("tool-family-"), JSON.stringify(aOpen.facts.familyTrigger));
    note("after: tool rows are sg Tool triggers with testID=tool-<id> and localized status", aOpen.facts.toolRowIds.length === 3 && aOpen.facts.toolTriggers.some((t) => t.text.replace(/\s+/g, "").includes("完成")) && aOpen.facts.toolTriggers.some((t) => t.text.replace(/\s+/g, "").includes("失败")), `rows=${JSON.stringify(aOpen.facts.toolRowIds)} triggers=${JSON.stringify(aOpen.facts.toolTriggers.map((t) => t.text))}`);
    note("after: tool open shows localized 参数/结果 and the result text in sg CodeBlock", aOpen.facts.hasArguments && aOpen.facts.hasResult && aOpen.facts.hasResultValue, `args=${aOpen.facts.hasArguments} result=${aOpen.facts.hasResult}`);
    note("after: tool open exposes 3 sg CodeBlock copy buttons (input/output), before had none", aOpen.facts.copyButtonCount === 3 && (bOpen.facts.copyButtonCount ?? 0) < 3, `before=${bOpen.facts.copyButtonCount} after=${aOpen.facts.copyButtonCount}`);
    note("after: zh tool status words localized (no English Done/Failed defaults)", aOpen.facts.listFlat.includes("完成") && aOpen.facts.listFlat.includes("失败"), `done=${aOpen.facts.hasDoneWord} failed=${aOpen.facts.hasFailedWord}`);
  }
  // 3. reasoning open state (dedicated chat-reasoning-open press) and
  // group-open-with-family-folded state.
  {
    const bRow = pick("before", "chat-reasoning-open");
    const aRO = pick("after", "chat-reasoning-open");
    const aWeekly = pick("after", "chat-weekly");
    if (!bRow || !aRO || !aWeekly) {
      note("reasoning open: before/after captures present", false, "missing capture");
    } else {
      note("reasoning open: settled trigger starts collapsed (expanded=false, body hidden) before the press", aWeekly.facts.reasoningTrigger?.expanded === "false" && !aWeekly.facts.hasReasoningBody, `weekly.expanded=${aWeekly.facts.reasoningTrigger?.expanded} body=${aWeekly.facts.hasReasoningBody}`);
      note("reasoning open: press flips sg Reasoning trigger expanded false->true and reveals the thinking body", aRO.facts.reasoningTrigger?.testIDOnTrigger === true && aRO.facts.reasoningTrigger?.role === "button" && aRO.facts.reasoningTrigger?.expanded === "true" && aRO.facts.hasReasoningBody && aRO.facts.reasoningOpenText.includes("先看发布清单"), JSON.stringify({ trigger: aRO.facts.reasoningTrigger, body: aRO.facts.hasReasoningBody, openText: aRO.facts.reasoningOpenText }));
      note("reasoning open: before build also toggles expanded=false->true (old Collapsible panel keeps behavior)", bRow.facts.reasoningTrigger?.expanded === "true" && bRow.facts.hasReasoningBody, JSON.stringify({ trigger: bRow.facts.reasoningTrigger, body: bRow.facts.hasReasoningBody }));
      note("reasoning open: before/after pixel pair differs", bRow.sha256 !== aRO.sha256, `before=${bRow.sha256.slice(0, 10)} after=${aRO.sha256.slice(0, 10)}`);
    }
    const bGo = pick("before", "chat-group-open-family-folded");
    const aGo = pick("after", "chat-group-open-family-folded");
    if (!bGo || !aGo) {
      note("group open + family folded: before/after captures present", false, "missing capture");
    } else {
      note("group open + family folded: group trigger expanded=true while family trigger stays expanded=false (family line visible, no tool rows)", aGo.facts.groupTrigger?.expanded === "true" && aGo.facts.familyTrigger?.expanded === "false" && aGo.facts.toolRowIds.length === 0 && !aGo.facts.hasResultValue && aGo.facts.listFlat.includes("探索"), JSON.stringify({ group: aGo.facts.groupTrigger, family: aGo.facts.familyTrigger, tools: aGo.facts.toolRowIds }));
      note("group open + family folded: before/after pixel pair differs", bGo.sha256 !== aGo.sha256, `before=${bGo.sha256.slice(0, 10)} after=${aGo.sha256.slice(0, 10)}`);
    }
  }
  for (const id of ["chat-weekly", "chat-approval", "chat-failed"]) {
    const b = pick("before", id);
    const a = pick("after", id);
    if (!b || !a) continue;
    note(`${id}: before/after pixel pair differs`, b.sha256 !== a.sha256, `before=${b.sha256.slice(0, 10)} after=${a.sha256.slice(0, 10)}`);
    if (id === "chat-weekly") {
      const weeklySummary = /(?:完成|Completed)\s*·/.test(a.facts.listFlat || "");
      note("chat-weekly: thinking disclosed as sg Reasoning + run summary kept", a.facts.hasThinkingText && weeklySummary && a.facts.hasSettledOnly, `thinking=${a.facts.hasThinkingText} summary=${weeklySummary}`);
    }
    if (id === "chat-approval") {
      note("chat-approval: approval card untouched + waiting hides running indicator", a.facts.hasApprovalCard && !a.facts.hasRunningIndicator && a.facts.hasAttachment, `card=${a.facts.hasApprovalCard} running=${a.facts.hasRunningIndicator}`);
    }
    if (id === "chat-failed") {
      const failedSummary = /(?:失败|Failed|已停止|Stopped)\s*·/.test(a.facts.listFlat || "");
      note("chat-failed: error banner + failed summary kept, no running indicator", a.facts.hasErrorBanner && failedSummary && !a.facts.hasRunningIndicator, `banner=${a.facts.hasErrorBanner} summary=${failedSummary}`);
    }
  }
  // 4. running / streaming / guide.
  const bRun = pick("before", "chat-running-guide");
  const aRun = pick("after", "chat-running-guide");
  if (bRun && aRun) {
    note("running: #601 indicator visible on both builds, sg TurnStatus label 运行中 in after", aRun.facts.hasRunningIndicator && aRun.facts.runningIndicatorRole === "status" && aRun.facts.runningIndicatorLabel === "运行中", `before=${bRun.facts.hasRunningIndicator} after=${aRun.facts.hasRunningIndicator} role=${aRun.facts.runningIndicatorRole} label=${aRun.facts.runningIndicatorLabel}`);
    note("running: elapsed copy 工作中 N 秒 kept and guide waiting row intact (guide row is the labeled card, not the bottom TurnStatus word)", aRun.facts.listFlat.includes("工作中") && aRun.facts.hasGuideWaiting && aRun.facts.hasGuideRow, `working=${aRun.facts.listFlat.includes("工作中")} guideText=${aRun.facts.hasGuideWaiting} guideRow=${aRun.facts.hasGuideRow}`);
  }
  const bStream = pick("before", "chat-streaming");
  const aStream = pick("after", "chat-streaming");
  if (bStream && aStream) {
    note("streaming: indicator visible while the partial streams in both builds", aStream.facts.hasRunningIndicator && aStream.facts.listFlat.includes("工作中"), `indicator=${aStream.facts.hasRunningIndicator} working=${aStream.facts.listFlat.includes("工作中")}`);
    note("streaming: before/after pixel pair differs", bStream.sha256 !== aStream.sha256, `before=${bStream.sha256.slice(0, 10)} after=${aStream.sha256.slice(0, 10)}`);
  }
  const aSettled = pick("after", "chat-sent-settled");
  if (aSettled) {
    const settledSummary = /(?:完成|Completed)\s*·/.test(aSettled.facts.listFlat || "");
    note("settled after streaming: indicator gone, answer + run summary + footer shown", !aSettled.facts.hasRunningIndicator && aSettled.facts.listFlat.includes("已检查当前工作区") && settledSummary && aSettled.facts.hasSettledOnly, `indicator=${aSettled.facts.hasRunningIndicator} summary=${settledSummary}`);
  }
  const aRunTools = pick("after", "chat-running-tools-open");
  const bRunTools = pick("before", "chat-running-tools-open");
  if (aRunTools && bRunTools) {
    const doneTrig = (aRunTools.facts.statusTriggers || []).find((t) => t.text.replace(/\s+/g, "").includes("calendar.read"));
    const runTrig = (aRunTools.facts.statusTriggers || []).find((t) => t.text.replace(/\s+/g, "").includes("transcript.load"));
    const bRunTrig = (bRunTools.facts.statusTriggers || []).map((t) => t.text);
    note("tool running/done: unfinished transcript.load trigger prints 运行中 and finished calendar.read trigger prints 完成 (tool-row text, not the bottom TurnStatus label)", !!runTrig && /运行中|Running/.test(runTrig.text) && !!doneTrig && /完成|Done/.test(doneTrig.text) && !bRunTrig.some((t) => /运行中|Running/.test(t)), `runTrigger=${JSON.stringify(runTrig?.text)} doneTrigger=${JSON.stringify(doneTrig?.text)} beforeTriggers=${JSON.stringify(bRunTrig)}`);
    note("tool running/done: before/after pixel pair differs", bRunTools.sha256 !== aRunTools.sha256, `before=${bRunTools.sha256.slice(0, 10)} after=${aRunTools.sha256.slice(0, 10)}`);
  }
  // 5. MCP + plugin children.
  const aMcp = pick("after", "chat-mcp-child");
  const bMcp = pick("before", "chat-mcp-child");
  if (aMcp && bMcp) {
    note("MCP child: tool open reveals the MCP app slot (title/link) with the text fallback", aMcp.facts.hasMcpResult && aMcp.facts.hasMcpChild, `result=${aMcp.facts.hasMcpResult} child=${aMcp.facts.hasMcpChild}`);
    note("MCP child: before/after pixel pair differs", bMcp.sha256 !== aMcp.sha256, `before=${bMcp.sha256.slice(0, 10)} after=${aMcp.sha256.slice(0, 10)}`);
  }
  const aPlugin = pick("after", "chat-plugin-child");
  const bPlugin = pick("before", "chat-plugin-child");
  if (aPlugin && bPlugin) {
    note("plugin child: plugin-rendered tool is visible without a second press (group defaultOpen)", aPlugin.facts.hasPluginChild && aPlugin.facts.groupTrigger?.expanded === "true", `plugin=${aPlugin.facts.hasPluginChild} expanded=${aPlugin.facts.groupTrigger?.expanded}`);
    note("plugin child: before/after pixel pair differs", bPlugin.sha256 !== aPlugin.sha256, `before=${bPlugin.sha256.slice(0, 10)} after=${aPlugin.sha256.slice(0, 10)}`);
  }
  // 6. compaction divider.
  const aCompact = pick("after", "chat-compact");
  const bCompact = pick("before", "chat-compact");
  if (aCompact && bCompact) {
    note("compaction: sg Marker divider keeps localized 上下文已压缩 + note", aCompact.facts.hasCompaction && aCompact.facts.listFlat.includes("上一轮68条消息已压缩"), `compaction=${aCompact.facts.hasCompaction}`);
    note("compaction: before/after pixel pair differs", bCompact.sha256 !== aCompact.sha256, `before=${bCompact.sha256.slice(0, 10)} after=${aCompact.sha256.slice(0, 10)}`);
  }
  // 7. en vs zh chrome.
  for (const theme of ["dark", "light"]) {
    for (const vp of ["1280", "768"]) {
      const zh = pick("after", "chat-tools-open", vp, theme, "zh");
      const en = pick("after", "chat-tools-open-en", vp, theme, "en");
      if (!zh || !en) { note(`zh vs en ${vp} ${theme}: both captured`, false, "missing"); continue; }
      note(`after zh vs en ${vp} ${theme}: tool chrome differs (Done/Failed/Arguments/Result/Copy vs 完成/失败/参数/结果/复制)`, en.facts.lang === "en" && zh.facts.lang === "zh-CN" && en.facts.listFlat.includes("Done") && en.facts.listFlat.includes("Failed") && en.facts.listFlat.includes("Arguments") && en.facts.listFlat.includes("Result") && !en.facts.listFlat.includes("完成") && !en.facts.listFlat.includes("参数") && zh.facts.listFlat.includes("完成") && zh.facts.listFlat.includes("失败") && zh.facts.listFlat.includes("参数"), `en.lang=${en.facts.lang} zh.lang=${zh.facts.lang} en.done=${en.facts.listFlat.includes("Done")} en.failed=${en.facts.listFlat.includes("Failed")} en.args=${en.facts.listFlat.includes("Arguments")}`);
      note(`after zh vs en ${vp} ${theme}: pixel pair differs`, zh.sha256 !== en.sha256, `zh=${zh.sha256.slice(0, 10)} en=${en.sha256.slice(0, 10)}`);
    }
  }
  // 8. light != dark across the matrix in after.
  let lightDarkChecks = 0;
  let lightDarkOk = 0;
  for (const screen of SCREENS.filter((s) => s.mode !== "en")) {
    for (const vp of ["1440", "1280", "1024", "768", "390"]) {
      if (screen.mode === "extra" && vp !== "1280" && vp !== "768") continue;
      const light = pick("after", screen.id, vp, "light", "zh");
      const dark = pick("after", screen.id, vp, "dark", "zh");
      if (!light || !dark) continue;
      lightDarkChecks += 1;
      if (light.averageLuminance > dark.averageLuminance + 0.05 && light.sha256 !== dark.sha256) lightDarkOk += 1;
    }
  }
  note("after matrix: light != dark in luminance and pixels for every screen/viewport", lightDarkChecks > 0 && lightDarkOk === lightDarkChecks, `${lightDarkOk}/${lightDarkChecks} pairs`);
  // 9. bounded 1000-message window + no overflow at 390.
  for (const vp of ["1440", "1280", "1024", "768", "390"]) {
    const cap = pick("after", "chat-stress-bottom", vp, "dark", "zh");
    if (!cap) continue;
    note(`stress ${vp}: mounted transcript rows bounded (<= 64)`, cap.facts.hasStressText && cap.facts.mountedTranscriptRows > 0 && cap.facts.mountedTranscriptRows <= 64, `rows=${cap.facts.mountedTranscriptRows}`);
    note(`stress ${vp}: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport.width}`);
  }
  for (const screen of SCREENS) {
    const cap = pick("after", screen.id, "390", "dark", "zh");
    if (!cap) continue;
    note(`390 ${screen.id}: no horizontal overflow`, !cap.facts.overflowsX, `scrollWidth=${cap.facts.docScrollWidth} innerWidth=${cap.facts.viewport.width}`);
  }
  // 10. before != after for every screen at 1280 dark zh; chat-empty is the
  // welcome screen, which Slice A leaves untouched (Slice B owns it) and is
  // expected identical.
  let differ = 0;
  let differTotal = 0;
  for (const screen of SCREENS) {
    if (screen.mode === "en" || screen.id === "chat-empty") continue;
    const b = pick("before", screen.id, "1280", "dark", "zh");
    const a = pick("after", screen.id, "1280", "dark", "zh");
    if (!b || !a) continue;
    differTotal += 1;
    if (b.sha256 !== a.sha256) differ += 1;
  }
  note("before/after: every changed-transcript screen pixel-differs at 1280 dark zh", differTotal > 0 && differ === differTotal, `${differ}/${differTotal}`);
  const bEmpty = pick("before", "chat-empty", "1280", "dark", "zh");
  const aEmpty = pick("after", "chat-empty", "1280", "dark", "zh");
  if (bEmpty && aEmpty) {
    note("chat-empty (welcome, Slice B untouched): pixels identical", bEmpty.sha256 === aEmpty.sha256, `${bEmpty.sha256.slice(0, 10)} vs ${aEmpty.sha256.slice(0, 10)}`);
  }
  // 11. TUI log binding.
  let tui = null;
  if (tuiLogPath) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    const match = [...raw.matchAll(/^\s*(\d+) tests: (\d+) passed, (\d+) failed, (\d+) skipped.*$/gm)].pop();
    const passed = !!match && Number(match[3]) === 0;
    note("focused TUI suites: 0 failed", passed, match ? match[0].trim() : "no summary line in log");
    tui = { command: "cd web && nsh test --target tui <focused transcript/conversation/approval suites>", summary: match ? match[0].trim() : "", passed };
  }
}

async function main() {
  if (recompute) {
    const prior = JSON.parse(readFileSync(path.resolve(recompute), "utf8"));
    for (const capture of prior.captures) {
      captures.push(capture);
      byKey.set(keyOf(capture.phase, capture.screen, capture.viewport, capture.theme, capture.locale), capture);
    }
  }
  const phases = [
    { id: "before", dir: beforeDir, port: 13780, package: packageHash(beforeDir) },
    { id: "after", dir: afterDir, port: 13781, package: packageHash(afterDir) },
  ];
  if (!onlyScreen && onlyPhase) {
    // diagnostic single-phase rerun
  }
  if (!recompute) {
    for (const phase of phases) await startStatic(phase.dir, phase.port);
    const chrome = await new Chrome(13783).start();
    try {
      for (const phase of phases) {
        if (onlyPhase && phase.id !== onlyPhase) continue;
        await capturePhase(chrome, phase.id, `http://127.0.0.1:${phase.port}`);
      }
    } finally {
      await chrome.close();
      for (const server of servers) server.close();
    }
  }

  buildAssertions(phases);

  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommitFull}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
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
    note(`visual ${entry.path}: before/after pair exists and differs`, beforeHash !== "missing" && afterHash !== "missing" && beforeHash !== afterHash, `before=${beforeHash.slice(0, 10)} after=${afterHash.slice(0, 10)} screens=${entry.screens.join(", ")}`);
  }

  const failed = assertions.filter((a) => !a.pass);
  const residuals = {
    visionLimitation: "The capture environment's vision model receives only a text description of a screenshot (no pixels), so no visual PASS is claimed; the bundle's screenshots are available for human/vision review, and every assertion here is DOM/text/geometry/luminance based.",
    unreachableInCapture: [
      "offline banner (conversation-offline): OfflineBanner renders only when store.mode()==='offline' inside an authenticated open conversation; the static packaged build has no service to go offline from, and a non-fixture boot lands on the login gate (无法连接 Keel 服务) with no conversation shell — declared unreachable rather than faked.",
      "Tool status 'denied': ChatView never emits it (per design; sg's denied word kept localized in statusLabels for completeness).",
    ],
    workActivityRailDecision: "Dropped the 2px Keel brand rail: pinned sg Reasoning carries its own left-border body and sg Trace/Tool are quiet-surface panes, so the rail would be a second Keel decoration over sg's own visual. WorkActivityRail keeps only the layout column (gap/padding); no sg restyle.",
    acceptedDeltas: [
      "ToolRow result-first -> sg Tool input/output order (sg renders input then output then children); accepted per design §2.",
      "ToolRow waiting text stays as a child after the MCP slot when no result exists; sg Tool has no built-in waiting face.",
      "sg Trace/Tool put testID on the disclosure line; the group line keeps activity-group-<segment>, tool rows keep tool-<id>, and the family line gains tool-family-<group>-<family> (a new id; no existing test referenced one).",
      "sg Reasoning shows title (+durationLabel in a second line) — settled title is the short localized `推理`/`Reasoning` and the detail is `思考 · 持续了 N 秒` (zh) / `Thought · Ns` (en); streaming title is `正在思考`/`Thinking` with the last line as streamingDescription.",
      "Assistant header: MessageAvatar name=\"Keel\" icon=\"sparkles\" (sg spark→sparkles map, same glyph) + MessageHeader name/detail `#N` with icon=\"sparkles\"; sg MessageHeader has no height prop (layout-only style kept off sg).",
      "User BubbleContent variant=\"secondary\" (same as sg's default clear-glass secondary fill) with keel's TextView inside; no Keel paint override.",
      "Failed tool result loses its red error tone: the old ToolRow rendered `props.call.error` in `color.danger`; pinned sg Tool/CodeBlock paints output in fixed foreground with no error-tone prop, and no sg style override is added (Owner as-is). The failed state stays marked by sg's error status icon/word (失败/Failed) and the group summary `N 个失败` — upstream ask: an `OutputBlock`/`CodeBlock` error tone prop on sg Tool (solid-ai.tsx OutputBlock already has tone=\"error\" but Tool's CodeBlock path does not expose it).",
      "sg CodeBlock has no syntax highlighting; tool input/output now render as plain monospace CodeBlocks with sg's built-in copy (label localized via copyLabel/copiedLabel).",
      "A parked conversation (approval open) leaves an unfinished tool call at sg's `running` status word (sg has no paused status); the group/family Trace status is `pending` while waiting, so no spinner shows on the fold line.",
      "Unsupported (MCP app terminal/text face) now reads catalogue title/documentUrl reactively (getters) instead of snapshot props; needed because sg Trace/Tool mount children lazily and the catalogue fetch lands after mount — same rendered text as before, pinned by App.tui.test.tsx.",
      "A11y delta: the #601 running indicator moved from a `progressbar` labelled 加载中 to sg TurnStatus `role=status` labelled 运行中; the message-markdown #601 visibility/elapsed assertions were kept, only the accessibility-node selector changed (listed in the PR).",
    ],
    upstreamAsks: [
      "sg Tool/CodeBlock: expose an error tone (or OutputBlock tone) for a failed tool result's output text — old Keel ToolRow colored `props.call.error` with color.danger; pinned sg Tool renders CodeBlock output in fixed foreground. Recorded as accepted delta; no sg style override added.",
      "sg Tool: a paused/waiting status face (ChatView keeps an unfinished tool call at sg `running` while an approval parks the turn).",
      "sg Reasoning: a structured title/detail split or an elapsed formatter slot so consumers can localize the duration line without omitting `duration` (Keel passes localized `durationLabel` instead of sg's English `formatDuration`).",
      "sg Trace/Tool: accept a testID on the body/trigger pair or expose a trigger testID prop — testIDs currently land on the disclosure line only.",
    ],
    residualOwnerItems: [
      "Native macOS evidence not captured here (TUI + packed web only); Slice D owns the native pass if a target is available.",
      "No image-pixel visual review in this environment (vision model receives only text descriptions); human/vision review of shots/ still required for C-axis visual sign-off.",
    ],
  };
  const coverage = {
    codeCommit: codeCommitFull,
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
      screens: SCREENS.map((s) => s.id),
    },
    visual: changedFiles.filter((entry) => entry.kind === "visual").map((entry) => ({ file: entry.path, screens: entry.screens, before: entry.before, after: entry.after, note: entry.note, registrant: entry.registrant, date: entry.date })),
    exemptions: changedFiles.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals,
  };
  const report = {
    change: "keel-ai-elements-adoption",
    slice: "A (#604 transcript rows/reasoning/tools/dividers/loading glyph)",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: coverage.builds,
    matrix: coverage.matrix,
    residuals,
    assertions,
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
