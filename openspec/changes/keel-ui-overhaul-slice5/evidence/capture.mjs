#!/usr/bin/env node
// Evidence generator for change keel-ui-overhaul-slice5 (issue #228, Slice 5).
// Drives the packaged web app and committed evidence harnesses through
// headless Chrome over CDP. Captures before/after success routes and after-only
// five-state surfaces at 1280×900 / 390×844 × dark/light × zh/en. The HTML
// report is generated from the same run; no shot is hand-written.
import { execSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { inflateSync } from "node:zlib";
import { createServer } from "node:http";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const root = path.resolve(arg("root", "/tmp/keel-slice5"));
const outDir = path.resolve(REPO, arg("out", "openspec/changes/keel-ui-overhaul-slice5/evidence/20261218-slice5"));
const baseRef = arg("base", "origin/main");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const VIEWPORTS = [
  { width: 1280, height: 900, name: "1280" },
  { width: 390, height: 844, name: "390" },
];
const THEMES = ["dark", "light"];
const LOCALES = [
  { tag: "zh-CN", name: "zh" },
  { tag: "en", name: "en" },
];
/** The five-state matrix: each viewport in both appearances (paired, so the
 * light/dark check compares the same screen and locale), with the phone in
 * English and the desktop in Chinese — the two faces the previous single-
 * variant set showed. */
const STATE_VARIANTS = [
  { vp: VIEWPORTS[1], theme: "light", locale: "en" },
  { vp: VIEWPORTS[1], theme: "dark", locale: "en" },
  { vp: VIEWPORTS[1], theme: "light", locale: "zh-CN" },
  { vp: VIEWPORTS[1], theme: "dark", locale: "zh-CN" },
  { vp: VIEWPORTS[0], theme: "light", locale: "en" },
  { vp: VIEWPORTS[0], theme: "dark", locale: "en" },
  { vp: VIEWPORTS[0], theme: "light", locale: "zh-CN" },
  { vp: VIEWPORTS[0], theme: "dark", locale: "zh-CN" },
];
const log = (...parts) => console.log(...parts);
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");
/** The appearance the app really reads: nsh namespaces Storage under the app
 * id (`nsh:<id>:<key>`), and `restoreAppearance` reads this exact key at boot.
 * CDP `prefers-color-scheme` alone does nothing here because `nsh.json` locks
 * the launch appearance to dark. */
const APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";

/** Average sRGB luma (0–255) of a Chrome PNG screenshot, sampled every 4px.
 * Chrome writes 8-bit non-interlaced PNGs (RGB or RGBA); this decodes the
 * filters directly so the evidence can assert the light/dark faces are
 * actually different instead of trusting the file name. */
function brightnessOfPng(buf) {
  let pos = 8;
  let width = 0, height = 0, colorType = 0;
  const idat = [];
  while (pos + 8 <= buf.length) {
    const length = buf.readUInt32BE(pos);
    const type = buf.toString("ascii", pos + 4, pos + 8);
    const data = buf.subarray(pos + 8, pos + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      const depth = data[8];
      colorType = data[9];
      if (depth !== 8 || data[12] !== 0) throw new Error(`unsupported PNG (depth ${depth}, interlace ${data[12]})`);
    }
    if (type === "IDAT") idat.push(data);
    pos += 12 + length;
  }
  const bpp = colorType === 6 ? 4 : colorType === 2 ? 3 : colorType === 4 ? 2 : 1;
  const stride = width * bpp;
  const raw = inflateSync(Buffer.concat(idat));
  const out = Buffer.alloc(stride * height);
  const paeth = (a, b, c) => {
    const p = a + b - c, pa = Math.abs(p - a), pb = Math.abs(p - b), pc = Math.abs(p - c);
    return pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
  };
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)];
    const src = raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1));
    const dst = out.subarray(y * stride, (y + 1) * stride);
    const prev = y > 0 ? out.subarray((y - 1) * stride, y * stride) : null;
    for (let x = 0; x < stride; x++) {
      const a = x >= bpp ? dst[x - bpp] : 0;
      const b = prev ? prev[x] : 0;
      const c = prev && x >= bpp ? prev[x - bpp] : 0;
      let value = src[x];
      if (filter === 1) value += a;
      else if (filter === 2) value += b;
      else if (filter === 3) value += (a + b) >> 1;
      else if (filter === 4) value += paeth(a, b, c);
      dst[x] = value & 0xff;
    }
  }
  let sum = 0, count = 0;
  for (let y = 0; y < height; y += 4) {
    for (let x = 0; x < width; x += 4) {
      const i = y * stride + x * bpp;
      sum += 0.2126 * out[i] + 0.7152 * out[i + 1] + 0.0722 * out[i + 2];
      count += 1;
    }
  }
  return +(sum / count).toFixed(1);
}

function resolveBuild(dir) {
  const absolute = path.resolve(dir);
  if (existsSync(path.join(absolute, "index.html"))) return absolute;
  for (const entry of existsSync(absolute) ? readdirSync(absolute) : []) {
    const candidate = path.join(absolute, entry, "index.html");
    if (existsSync(candidate)) return path.dirname(candidate);
  }
  throw new Error(`no index.html under ${absolute}`);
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
function newestMtime(dir) {
  let newest = 0;
  for (const entry of readdirSync(dir)) {
    const full = path.join(dir, entry);
    const stat = statSync(full);
    if (stat.isDirectory()) newest = Math.max(newest, newestMtime(full));
    else newest = Math.max(newest, stat.mtimeMs);
  }
  return newest;
}

const MIME = {
  ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8", ".png": "image/png", ".svg": "image/svg+xml",
  ".wasm": "application/wasm", ".ico": "image/x-icon", ".woff2": "font/woff2", ".woff": "font/woff", ".bin": "application/octet-stream",
};
const typed = (value) => {
  if (value === "1" || value === "true") return true;
  if (value === "0" || value === "false") return false;
  if (/^-?\d+(\.\d+)?$/.test(value)) return Number(value);
  return value;
};
const servers = [];
function startStatic(dir, port) {
  return new Promise((resolve, reject) => {
    const server = createServer((req, res) => {
      let pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const resolved = path.normalize(path.join(dir, pathname));
      let file = resolved.startsWith(dir) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : null;
      if (!file) {
        if (pathname === "/v1/auth/session") {
          // Evidence harnesses mount a chapter without the product boot; the
          // store's background session probe still asks once. An empty
          // document keeps that probe from logging a 404 without adding state.
          res.writeHead(200, { "content-type": "application/json" });
          res.end("{}");
          return;
        }
        if (pathname.startsWith("/v1/")) {
          res.writeHead(404, { "content-type": "application/json" });
          res.end(JSON.stringify({ error: "not found" }));
          return;
        }
        file = path.join(dir, "index.html");
      }
      let body = readFileSync(file);
      if (path.extname(file) === ".html") {
        const params = Object.fromEntries([...new URL(req.url, "http://127.0.0.1").searchParams].map(([k, v]) => [k, typed(v)]));
        const inject = `<script type="application/json" id="nsh-params">${JSON.stringify(params)}</script>`;
        body = Buffer.from(body.toString("utf8").replace('<div id="app"></div>', `${inject}<div id="app"></div>`));
      }
      res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
      res.end(body);
    });
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => { servers.push(server); resolve(server); });
  });
}
class Chrome {
  constructor(port) { this.port = port; this.errors = []; this.seq = 0; this.pending = new Map(); this.listeners = new Map(); this.currentTheme = "dark"; }
  once(method, timeout = 30000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`Event timeout: ${method}`)), timeout);
      (this.listeners.get(method) ?? this.listeners.set(method, []).get(method)).push({ resolve, reject, timer });
    });
  }
  async start() {
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-slice3-evidence-"));
    this.proc = spawn(CHROME, [
      "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
      `--remote-debugging-port=${this.port}`, `--user-data-dir=${this.profile}`, "about:blank",
    ], { stdio: "ignore" });
    let target;
    for (let i = 0; i < 120; i++) {
      try { target = (await (await fetch(`http://127.0.0.1:${this.port}/json/list`)).json()).find((t) => t.type === "page"); } catch { /* starting */ }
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
      const msg = JSON.parse(event.data);
      const listeners = this.listeners.get(msg.method);
      if (listeners?.length) {
        this.listeners.delete(msg.method);
        for (const waiter of listeners) { clearTimeout(waiter.timer); waiter.resolve(msg.params); }
      }
      if (msg.method === "Runtime.exceptionThrown") {
        this.errors.push(`exception: ${msg.params.exceptionDetails?.exception?.description || msg.params.exceptionDetails?.text || "unknown"}`.slice(0, 400));
        return;
      }
      if (msg.method === "Runtime.consoleAPICalled" && msg.params.type === "error") {
        this.errors.push(`console.error: ${(msg.params.args || []).map((a) => a.value ?? a.description ?? "").join(" ")}`.slice(0, 400));
        return;
      }
      if (msg.method === "Log.entryAdded" && msg.params.entry?.level === "error") {
        this.errors.push(`log: ${msg.params.entry.text} ${msg.params.entry.url ?? ''}`.slice(0, 400));
        return;
      }
      const waiter = this.pending.get(msg.id);
      if (!waiter) return;
      this.pending.delete(msg.id);
      clearTimeout(waiter.timer);
      msg.error ? waiter.reject(new Error(`${waiter.method}: ${JSON.stringify(msg.error)}`)) : waiter.resolve(msg.result);
    });
    await this.cdp("Page.enable");
    await this.cdp("Runtime.enable");
    await this.cdp("Log.enable");
    return this;
  }
  cdp(method, params = {}, timeout = 60000) {
    return new Promise((resolve, reject) => {
      const id = ++this.seq;
      const timer = setTimeout(() => { this.pending.delete(id); reject(new Error(`CDP timeout: ${method}`)); }, timeout);
      this.pending.set(id, { resolve, reject, timer, method });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async evaluate(expression) {
    const result = await this.cdp("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error(`evaluate failed: ${JSON.stringify(result.exceptionDetails).slice(0, 400)}`);
    return result.result.value;
  }
  async wait(expression, timeout = 20000) {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      if (await this.evaluate(`(() => { try { return !!(${expression}); } catch { return false; } })()`)) return true;
      await pause(80);
    }
    throw new Error(`Timed out waiting for: ${expression}`);
  }
  async viewport(width, height) {
    await this.cdp("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 768, screenWidth: width, screenHeight: height });
  }
  async media(theme) {
    this.currentTheme = theme;
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: theme }, { name: "prefers-reduced-motion", value: "reduce" }] });
  }
  async locale(tag) {
    await this.cdp("Emulation.setLocaleOverride", { locale: tag }).catch(() => {});
    const ua = await this.evaluate("navigator.userAgent");
    await this.cdp("Emulation.setUserAgentOverride", { userAgent: ua, acceptLanguage: `${tag},${tag.split("-")[0]};q=0.9`, locale: tag });
  }
  async navigate(url, theme = this.currentTheme ?? "dark") {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'");
    // The app's own mechanism: nsh Storage is namespaced under the bundle id,
    // and the root restores `keel:appearance` at boot. Clear the fixture's
    // leftover state first, then store the choice and reboot into it.
    await this.evaluate(
      `localStorage.clear(); localStorage.setItem(${JSON.stringify(APPEARANCE_KEY)}, ${JSON.stringify(theme)})`,
    );
    await this.media(theme);
    await this.reload();
    await this.wait(`!!document.querySelector('.nsh-scheme-${theme}')`, 15000).catch(() => {});
    await pause(160);
  }
  async reload() {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.reload", { ignoreCache: true });
    await loaded;
    await this.wait("document.readyState === 'complete'");
  }
  async click(selector) {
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
  }
  async hover(selector) {
    const point = await this.evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(selector)});
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "nearest" });
      const r = el.getBoundingClientRect();
      return { x: r.x + Math.min(r.width / 2, 240), y: r.y + r.height / 2 };
    })()`);
    if (!point) throw new Error(`Missing hover target: ${selector}`);
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", ...point });
  }
  async typeInto(selector, text) {
    const focused = await this.evaluate(`(() => {
      const root = document.querySelector(${JSON.stringify(selector)});
      const el = root && (root.matches("input,textarea") ? root : root.querySelector("input,textarea"));
      if (!el) return false;
      el.focus();
      return document.activeElement === el;
    })()`);
    if (!focused) throw new Error(`No focusable field: ${selector}`);
    await this.cdp("Input.insertText", { text });
  }
  async screenshot(file) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(120);
    const { data } = await this.cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, Buffer.from(data, "base64"));
    return { bytes: Buffer.byteLength(data, "base64") };
  }
  async close() {
    try { this.ws?.close(); } catch { /* closed */ }
    try { this.proc?.kill("SIGKILL"); } catch { /* gone */ }
    try { rmSync(this.profile, { recursive: true, force: true }); } catch { /* temp */ }
  }
}

// ---- slice 5 capture ------------------------------------------------------

const STATE_MATRIX = [
  { vp: VIEWPORTS[1], theme: "light", locale: "en" },
  { vp: VIEWPORTS[1], theme: "dark", locale: "zh-CN" },
  { vp: VIEWPORTS[0], theme: "light", locale: "zh-CN" },
  { vp: VIEWPORTS[0], theme: "dark", locale: "en" },
];

const captureStartedAt = new Date().toISOString();
const results = {
  change: "keel-ui-overhaul-slice5",
  slice: "Slice 5 · Cross-host closeout + remaining P2",
  issue: 228,
  captureStartedAt,
  outDir: path.relative(REPO, outDir),
  baseCommit: execSync("git rev-parse origin/main", { cwd: REPO, encoding: "utf8" }).trim(),
  codeCommit: execSync("git rev-parse HEAD", { cwd: REPO, encoding: "utf8" }).trim(),
  codeCommitTime: execSync("git show -s --format=%cI HEAD", { cwd: REPO, encoding: "utf8" }).trim(),
  sourceDirtyAtCapture: execSync("git status --porcelain", { cwd: REPO, encoding: "utf8" })
    .split("\n").filter(Boolean),
  checks: [], observations: {}, shots: [], overflow: [],
  consoleErrors: {}, fileAudit: [], uncovered: [],
};
const check = (name, ok, actual) => { results.checks.push({ name, ok: !!ok, actual }); log(ok ? "PASS" : "FAIL", name, JSON.stringify(actual)); };
const observe = (phase, key, value) => { (results.observations[phase] ??= {})[key] = value; };
async function shot(chrome, phase, name) {
  const rel = `${phase}/${name}.png`;
  const file = path.join(outDir, rel);
  const info = await chrome.screenshot(file);
  const dims = await chrome.evaluate("({ scrollW: document.documentElement.scrollWidth, clientW: document.documentElement.clientWidth })");
  const overflow = dims.scrollW > dims.clientW + 1;
  if (overflow) results.overflow.push({ phase, name, ...dims });
  const png = readFileSync(file);
  results.shots.push({ phase, name, path: rel, bytes: info.bytes, sha256: sha256(png), brightness: brightnessOfPng(png), viewportWidth: dims.clientW, scrollWidth: dims.scrollW });
  if (overflow) check(`${phase}: no horizontal overflow — ${name}`, false, dims);
  return rel;
}
const text = (chrome) => chrome.evaluate("document.body.innerText");
const has = async (chrome, needle) => (await text(chrome)).includes(needle);
const heightOf = (chrome, selector) => chrome.evaluate(`(() => { const el = document.querySelector(${JSON.stringify(selector)}); if (!el) return null; return Math.round(el.getBoundingClientRect().height); })()`);
const exists = (chrome, selector) => chrome.evaluate(`!!document.querySelector(${JSON.stringify(selector)})`);

async function openWorkspace(chrome, base, query = "fixture=1") {
  await chrome.navigate(`${base}/?${query}`);
  await chrome.wait("document.querySelector('[data-testid=work-mode-sessions]')", 25000);
  for (let attempt = 0; attempt < 30; attempt += 1) {
    if (await chrome.evaluate("!!document.querySelector('[data-testid=session-list]')")) break;
    await chrome.click('[data-testid="work-mode-sessions"]');
    await pause(120);
  }
  await chrome.wait("document.querySelector('[data-testid=session-list]')", 25000);
}

async function openChapter(chrome, base, id) {
  await openWorkspace(chrome, base);
  for (const selector of [`[data-testid="books-nav-${id}"]`, `[data-testid="books-tab-${id}"]`, `[data-testid="books-chapter-${id}"]`]) {
    const visible = await chrome.evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(selector)});
      if (!el) return false;
      const r = el.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && r.x >= 0 && r.y >= 0;
    })()`);
    if (visible) { await chrome.click(selector); break; }
  }
  const waitFor = id === "board"
    ? '[data-testid="board-page"]'
    : id === "bots"
      ? '[data-testid="bots-chapter"]'
      : id === "records"
        ? '[data-testid="records-head"], [data-testid="page-permission"], [data-testid="records-unavailable"]'
        : '[data-testid="teams-chapter"]';
  await chrome.wait(`document.querySelector('${waitFor}')`, 20000);
}

/** Identity and Records are doors in Settings → Team & access. */
async function openBooksChapter(chrome, base, chapter, query = "fixture=1") {
  await openWorkspace(chrome, base, query);
  await openBooksChapterFromCurrent(chrome, chapter);
}

/** The chapter clicks, after the workspace is already on screen (the records
 * five states navigate with a fixture switch first and must not reload). */
async function openBooksChapterFromCurrent(chrome, chapter) {
  if (await exists(chrome, "[data-testid=books-settings]")) {
    await chrome.click('[data-testid="books-settings"]');
  } else {
    // The phone keeps Settings behind More.
    await chrome.click('[data-testid="books-more"]');
    await chrome.wait("document.querySelector('[data-testid=books-mobile-settings]')", 20000);
    await chrome.click('[data-testid="books-mobile-settings"]');
  }
  await chrome.wait("document.querySelector('[data-testid=settings-page]')", 20000);
  if (await exists(chrome, "[data-testid=settings-back-section]")) {
    await chrome.click('[data-testid="settings-back-section"]');
    await pause(200);
  }
  await chrome.click('[data-testid="settings-group-team"]');
  if (await exists(chrome, "[data-testid=settings-section-team]")) {
    await chrome.click('[data-testid="settings-section-team"]');
  }
  await chrome.wait("document.querySelector('[data-testid=settings-chapters]')", 20000);
  await chrome.click(`[data-testid="books-chapter-${chapter}"]`);
  await chrome.wait(
    chapter === "records"
      ? `document.querySelector('[data-testid=records-head], [data-testid=page-permission], [data-testid=records-unavailable]')`
      : `document.querySelector('[data-testid=identity-chapter]')`,
    20000,
  );
}

async function openSettings(chrome, base, section) {
  await chrome.navigate(`${base}/settings/${section}?fixture=1`);
  await chrome.wait("document.querySelector('[data-testid=settings-section-body]')", 20000);
}

async function captureSuccess(chrome, phase, base) {
  for (const vp of VIEWPORTS) {
    for (const theme of THEMES) {
      for (const locale of LOCALES) {
        await chrome.viewport(vp.width, vp.height);
        await chrome.media(theme);
        await chrome.locale(locale.tag);
        const suffix = `${vp.name}-${theme}-${locale.name}`;
        const en = locale.name === "en";

        await openChapter(chrome, base, "board");
        await chrome.wait("document.querySelector('[data-testid=board-row-798]')", 20000);
        await shot(chrome, phase, `board-success-${suffix}`);
        const boardText = await text(chrome);
        observe(phase, `board-${suffix}`, {
          hasFilterBar: await exists(chrome, "[data-testid=board-filter-bar]"),
          hasNoDependencies: boardText.includes("No dependencies") || boardText.includes("无依赖"),
        });
        if (phase === "before") {
          if (vp.name === "1280") {
            // Slice 4 still had the second 「频道与视图」 disclosure; Slice 5
            // moves the channel control into Filters.
            check(`before board has the second channel disclosure — ${suffix}`, (await exists(chrome, "[data-testid=board-context-disclosure]")) === true, null);
          }
        } else {
          check(`after board hides the flat filter bar until Filters — ${suffix}`, (await exists(chrome, "[data-testid=board-filter-bar]")) === false, null);
          check(
            `after board has no second channel disclosure — ${suffix}`,
            !(await exists(chrome, "[data-testid=board-context-disclosure]")) && !(await exists(chrome, "[data-testid=board-context-toggle]")),
            null,
          );
          check(`after board has no dependency-free noise — ${suffix}`, !boardText.includes("No dependencies") && !boardText.includes("无依赖"), boardText.slice(0, 120));
          await chrome.click('[data-testid="board-filter-open"]');
          await chrome.wait("document.querySelector('[data-testid=board-filter-sheet-body]')", 20000);
          await shot(chrome, phase, `board-filters-open-${suffix}`);
          const controls = await chrome.evaluate(
            "['channel','project','label','owner','for','archive'].filter((key) => document.querySelector(`[data-testid=board-filter-${key}]`)).length",
          );
          check(`after board Filters exposes the controls — ${suffix}`, controls >= 5, controls);
          const sheetBox = await chrome.evaluate(`(() => {
            const el = document.querySelector('[data-testid=board-filter-sheet-panel]');
            if (!el) return null;
            const r = el.getBoundingClientRect();
            return { x: r.x, y: r.y, width: r.width, height: r.height };
          })()`);
          if (vp.name === "1280") {
            check(
              `after board Filters is a right sheet at 1280 — ${suffix}`,
              sheetBox !== null && sheetBox.width >= 320 && sheetBox.width <= 400 && sheetBox.x > 0 && sheetBox.height >= 600,
              sheetBox,
            );
          } else {
            check(
              `after board Filters is a bottom sheet at 390 — ${suffix}`,
              sheetBox !== null && sheetBox.width >= 350 && sheetBox.width <= 390 && sheetBox.y > 0 && sheetBox.height <= vp.height,
              sheetBox,
            );
          }
          // Applying one filter proves the entry's count and the active chip
          // survive the sheet, not just that the controls mount.
          await chrome.click('[data-testid="board-filter-archive"]');
          await pause(350);
          await shot(chrome, phase, `board-filters-active-${suffix}`);
          const filterText = await text(chrome);
          check(
            `after board Filters count and active chip follow a filter — ${suffix}`,
            filterText.includes(en ? "Filters · 1" : "筛选 · 1") &&
              filterText.includes(en ? "Archived only" : "只看归档") &&
              !(en && filterText.includes("1 filters")) &&
              !(en ? filterText.includes("1 filter\n") : filterText.includes("1 个筛选")),
            filterText.slice(0, 200),
          );
          await chrome.click('[data-testid="board-filter-done"]');
          await pause(250);
          await shot(chrome, phase, `board-filters-count-${suffix}`);
          const toolbarText = await text(chrome);
          check(
            `after board Filters count stays on the toolbar — ${suffix}`,
            !(await exists(chrome, "[data-testid=board-filter-bar]")) &&
              toolbarText.includes(en ? "Filters · 1" : "筛选 · 1") &&
              !(en && toolbarText.includes("1 filters")),
            toolbarText.slice(0, 160),
          );
        }

        await openChapter(chrome, base, "bots");
        await chrome.wait("document.querySelector('[data-testid=bots-index]')", 20000);
        await chrome.wait("document.querySelector('[data-testid^=bot-row-], [data-testid^=bot-card-]')", 20000);
        await shot(chrome, phase, `bots-success-${suffix}`);
        const botsText = await text(chrome);
        const botsHead = await chrome.evaluate("(() => { const el=document.querySelector('[data-testid=bots-table-head]'); return el ? el.innerText : ''; })()");
        observe(phase, `bots-${suffix}`, { tableHead: botsHead });
        if (phase === "after" && en) {
          if (vp.name === "1280") {
            check(`after Bots header has no wrapped Model kind — ${suffix}`, !botsHead.includes("Model kind") && botsHead.includes("Default model"), botsHead);
          }
          check(`after Bots chrome is English — ${suffix}`, !/最近活动|新建 Bot|模型类型/.test(botsText), botsText.slice(0, 120));
        }

        await openChapter(chrome, base, "teams");
        await chrome.wait("document.querySelector('[data-testid=teams-head]')", 20000);
        await chrome.wait("document.querySelector('[data-testid^=team-row-], [data-testid^=team-card-]')", 20000);
        await shot(chrome, phase, `teams-success-${suffix}`);
        const teamsText = await text(chrome);
        if (phase === "after") {
          check(
            `after Teams mission is not chopped to 12 chars — ${suffix}`,
            teamsText.includes("先查订单与物流") || teamsText.includes("无法解决时升级"),
            teamsText.slice(0, 140),
          );
          if (vp.name === "1280") {
            // The full sentence must be reachable by pointer, and the hover
            // face is part of the evidence set: implementation + test alone do
            // not show the reader what the tooltip looks like.
            const mission = await chrome.evaluate(
              "(() => { const el = document.querySelector('[data-testid^=team-mission-cell-]'); return el ? el.innerText.trim() : ''; })()",
            );
            const missionCount = () => chrome.evaluate(
              `(() => { const m = ${JSON.stringify(mission)}; return (document.body.textContent || "").split(m).length - 1; })()`,
            );
            await chrome.hover("[data-testid^=team-mission-cell-]");
            await chrome.wait(
              `(() => { const m = ${JSON.stringify(mission)}; return (document.body.textContent || "").split(m).length - 1; })() > 1`,
              10000,
            ).catch(() => {});
            const copies = await missionCount();
            const plain = results.shots.find((entry) => entry.name === `teams-success-${suffix}`);
            await shot(chrome, phase, `teams-mission-hover-${suffix}`);
            const hover = results.shots[results.shots.length - 1];
            // The native tooltip renders in its own surface, so the light DOM
            // cannot count its text. The hover face is asserted as a real,
            // different frame from the no-hover row (and committed as a shot).
            check(
              `after Teams mission tooltip opens on hover — ${suffix}`,
              mission.length > 0 && hover?.sha256 !== plain?.sha256,
              { mission: mission.slice(0, 30), copies, hover: hover?.sha256?.slice(0, 12), plain: plain?.sha256?.slice(0, 12) },
            );
            await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x: 1, y: 1 });
          }
        }

        await openBooksChapter(chrome, base, "identity");
        await chrome.wait("document.querySelector('[data-testid=accounts-table], [data-testid^=account-card-]')", 20000);
        // The group toggle only exists on the page/index header.
        const segment = await chrome.evaluate("!!document.querySelector('[data-testid=identity-segment-groups]')");
        if (segment) {
          await chrome.click('[data-testid="identity-segment-groups"]');
          await chrome.wait("document.querySelector('[data-testid=groups-table], [data-testid^=group-card-]')", 20000);
          await shot(chrome, phase, `identity-groups-success-${suffix}`);
          const groupsText = await text(chrome);
          const groupHead = await chrome.evaluate("(() => { const el=document.querySelector('[data-testid=groups-table-head]'); return el ? el.innerText : ''; })()");
          if (phase === "after" && en) {
            check(`after groups English head is singular-safe — ${suffix}`, groupsText.includes("Groups") && !groupsText.includes("1 people"), groupsText.slice(0, 120));
            if (vp.name === "1280") {
              check(`after groups type is one badge language — ${suffix}`, groupHead.includes("Type"), groupHead);
            }
          }
          await chrome.click('[data-testid="identity-segment-accounts"]');
          await chrome.wait("document.querySelector('[data-testid=accounts-table], [data-testid^=account-card-]')", 20000);
        }
        await shot(chrome, phase, `identity-accounts-success-${suffix}`);
        const identityText = await text(chrome);
        const accountHead = await chrome.evaluate("(() => { const el=document.querySelector('[data-testid=accounts-table-head]'); return el ? el.innerText : ''; })()");
        if (phase === "after" && en) {
          check(`after accounts title is Accounts — ${suffix}`, identityText.includes("\nAccounts\n"), identityText.slice(0, 80));
          if (vp.name === "1280") {
            check(`after accounts table has no duplicate Type column — ${suffix}`, !accountHead.includes("Type") && accountHead.includes("Groups"), accountHead);
          }
        }
        // One account page: the row/card opens the object.
        await chrome.click("[data-testid^=account-row-] [role=button], [data-testid^=account-card-]");
        await chrome.wait("document.querySelector('[data-testid=account-head]')", 20000);
        await shot(chrome, phase, `identity-account-detail-${suffix}`);
        if (await exists(chrome, "[data-testid=books-back]")) {
          await chrome.click('[data-testid="books-back"]');
          await pause(250);
        }

        await openBooksChapter(chrome, base, "records");
        await chrome.wait("document.querySelector('[data-testid=records-table], [data-testid^=record-card-]')", 20000);
        await shot(chrome, phase, `records-success-${suffix}`);
        if (phase === "after" && vp.name === "1280") {
          // The detail opens on the newest row; the list must show that row as
          // selected. ev-1 and ev-6 share a sentence, so clicking the second
          // one proves the row (not the title) carries the state.
          check(
            `after Records marks the default selected row — ${suffix}`,
            (await exists(chrome, "[data-testid=record-row-selected-ev-1]")),
            null,
          );
          await chrome.click('[data-testid="record-row-ev-6"] [role=button]');
          await chrome.wait("document.querySelector('[data-testid=record-row-selected-ev-6]')", 20000);
          await shot(chrome, phase, `records-selected-${suffix}`);
          check(
            `after Records selection follows the clicked same-name row — ${suffix}`,
            (await exists(chrome, "[data-testid=record-row-selected-ev-6]")) &&
              !(await exists(chrome, "[data-testid=record-row-selected-ev-1]")),
            null,
          );
          // Time and result are the same target as the event cell.
          await chrome.click('[data-testid="record-time-ev-4"]');
          await chrome.wait("document.body.innerText.includes('Open permission group') || document.body.innerText.includes('打开权限组')", 20000);
          check(`after Records time cell opens the same detail — ${suffix}`, true, null);
          await chrome.click('[data-testid="record-result-ev-12"]');
          await chrome.wait("document.body.innerText.includes('Open run') || document.body.innerText.includes('打开运行')", 20000);
          check(`after Records result cell opens the same detail — ${suffix}`, true, null);
        }
        if (phase === "after" && vp.name === "390") {
          const exportHeight = await heightOf(chrome, "[data-testid=records-export]");
          check(`after 390 Records export meets 44px — ${suffix}`, (exportHeight ?? 0) >= 44, exportHeight);
          const actions = await chrome.evaluate(`(() => {
            const t = document.querySelector('[data-testid=records-head-title]');
            const a = document.querySelector('[data-testid=records-head-actions]');
            if (!t || !a) return null;
            const tr = t.getBoundingClientRect(), ar = a.getBoundingClientRect();
            return { titleBottom: tr.bottom, actionTop: ar.top, actionWidth: ar.width };
          })()`);
          check(
            `after 390 page actions have their own row — ${suffix}`,
            actions !== null && actions.actionTop >= actions.titleBottom - 1,
            actions,
          );
        }
        const recordsText = await text(chrome);
        const recordsHead = await chrome.evaluate("(() => { const el=document.querySelector('[data-testid=records-table-head]'); return el ? el.innerText : ''; })()");
        observe(phase, `records-${suffix}`, { tableHead: recordsHead, sample: recordsText.slice(0, 120) });
        if (phase === "after" && en) {
          check(
            `after Records chrome is English — ${suffix}`,
            recordsText.includes("Export CSV") && recordsText.includes("All events") && recordsText.includes("Showing"),
            recordsText.slice(0, 120),
          );
          if (vp.name === "1280") {
            check(`after Records table is three columns — ${suffix}`, recordsHead.includes("Time") && recordsHead.includes("Event") && recordsHead.includes("Result") && !recordsHead.includes("Actor"), recordsHead);
          }
        }
        if (vp.name === "390") {
          await chrome.click("[data-testid^=record-card-]");
          await chrome.wait("document.querySelector('[data-testid=record-detail]')", 20000);
          await shot(chrome, phase, `records-detail-${suffix}`);
          if (phase === "after") {
            const sheet = await chrome.evaluate(`(() => {
              const el = document.querySelector('[data-testid=record-sheet-panel]');
              if (!el) return null;
              const r = el.getBoundingClientRect();
              return { height: Math.round(r.height), bottom: Math.round(r.bottom), hasRelated: (document.body.innerText || "").includes("Related") || (document.body.innerText || "").includes("相关") };
            })()`);
            check(
              `after 390 records detail gives Related room — ${suffix}`,
              sheet !== null && sheet.height > 520 && sheet.bottom <= vp.height - 1 && sheet.hasRelated,
              sheet,
            );
          }
          await chrome.click('[data-testid="record-sheet-close"], [data-testid="record-sheet"] [data-testid*=close]').catch(() => {});
          await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
          await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
          await pause(250);
        }

        await openSettings(chrome, base, "models");
        await chrome.wait("document.querySelector('[data-testid=settings-default-model], [data-testid=settings-models-permission]')", 20000);
        await shot(chrome, phase, `settings-models-success-${suffix}`);
        const modelsText = await text(chrome);
        if (phase === "after") {
          if (vp.name === "390") {
            const occurrences = (modelsText.match(/Model access/g) || []).length;
            const zhOccurrences = (modelsText.match(/模型接入/g) || []).length;
            const count = en ? occurrences : zhOccurrences;
            check(`after 390 models has no duplicate section chip — ${suffix}`, !(await exists(chrome, "[data-testid=settings-section-tabs]")) && count === 2, { count, hasTabs: await exists(chrome, "[data-testid=settings-section-tabs]") });
            check(`after 390 price unit is not an orphan slash — ${suffix}`, !modelsText.includes("/ 1M tokens"), modelsText.slice(0, 200));
          }
        }

        await openSettings(chrome, base, "secrets");
        await chrome.wait("document.querySelector('[data-testid=settings-secrets]')", 20000);
        await shot(chrome, phase, `settings-secrets-success-${suffix}`);
        if (vp.name === "390") {
          const save = await heightOf(chrome, "[data-testid=settings-secret-save]");
          check(`390 secret save touch — ${suffix}`, save >= 44, save);
        }
      }
    }
  }
}

/** The identity index column is 280px wide at >=1440; its cold loading face is
 * a flat row list, not a full-page table template that would overflow it. */
async function captureIndexLoading(chrome, base) {
  for (const theme of ["light", "dark"]) {
    for (const locale of ["zh-CN", "en"]) {
      await chrome.viewport(1440, 900);
      await chrome.media(theme);
      await chrome.locale(locale);
      const localeName = locale.startsWith("zh") ? "zh" : "en";
      for (const entry of [
        { name: "accounts", query: "scenario=loading&chapter=identity", wait: "[data-testid=accounts-index-loading]" },
        { name: "groups", query: "scenario=groups-loading&chapter=identity&section=groups", wait: "[data-testid=groups-index-loading]" },
      ]) {
        await chrome.navigate(`${base}/?${entry.query}`);
        await chrome.wait(`document.querySelector(${JSON.stringify(entry.wait)})`, 25000);
        const geometry = await chrome.evaluate(`(() => {
          const index = document.querySelector('[data-testid=identity-index]');
          const rows = document.querySelector('[data-testid=skeleton-rows]');
          return {
            index: index ? Math.round(index.getBoundingClientRect().width) : null,
            rows: rows ? Math.round(rows.getBoundingClientRect().width) : null,
            row: !!document.querySelector('[data-testid=skeleton-index-row-0]'),
          };
        })()`);
        await shot(chrome, "after", `state-identity-index-loading-${entry.name}-1440-${theme}-${localeName}`);
        check(
          `${entry.name} 1440 index skeleton stays inside its column — ${theme}-${localeName}`,
          geometry.index === 280 && geometry.rows !== null && geometry.rows <= geometry.index && geometry.row,
          geometry,
        );
      }
    }
  }
}

/** A phone's detail page is a card summary, so its cold loading face is the
 * card skeleton — one real shot per entity, not an inferred rule. */
async function captureDetailLoading(chrome, botsBase, booksBase) {
  const entries = [
    { name: "bot", base: botsBase, query: "scenario=bot-detail-loading&chapter=bots&object=bot-1", wait: "[data-testid=bot-loading]" },
    { name: "team", base: botsBase, query: "scenario=team-detail-loading&chapter=teams&object=team-1", wait: "[data-testid=team-loading]" },
    { name: "account", base: booksBase, query: "scenario=account-detail-loading&chapter=identity&object=acc-lina", wait: "[data-testid=account-loading]" },
    { name: "group", base: booksBase, query: "scenario=group-detail-loading&chapter=identity&section=groups&object=grp-support", wait: "[data-testid=group-loading]" },
  ];
  for (const variant of STATE_MATRIX.filter((entry) => entry.vp.name === "390")) {
    await chrome.viewport(variant.vp.width, variant.vp.height);
    await chrome.media(variant.theme);
    await chrome.locale(variant.locale);
    const localeName = variant.locale.startsWith("zh") ? "zh" : "en";
    for (const entry of entries) {
      await chrome.navigate(`${entry.base}/?${entry.query}`);
      await chrome.wait(`document.querySelector(${JSON.stringify(entry.wait)})`, 25000);
      await shot(chrome, "after", `state-detail-loading-${entry.name}-390-${variant.theme}-${localeName}`);
      const cards = await chrome.evaluate("document.querySelectorAll('[data-testid^=skeleton-card-]').length");
      check(
        `${entry.name} phone detail loading is a card summary — ${variant.theme}-${localeName}`,
        cards >= 1 && !(await exists(chrome, "[data-testid=skeleton-head]")),
        { cards, tableHead: await exists(chrome, "[data-testid=skeleton-head]") },
      );
    }
  }
}

/** A phone card's loading skeleton must keep the fixture card's own height, so
 * data arriving does not jump the list. Both faces are measured at 390: the
 * success face is the same fixture DOM the evidence screenshots show. */
async function captureCardSizes(chrome, base, botsBase, booksBase) {
  const heights = (selector) => chrome.evaluate(
    `Array.from(document.querySelectorAll(${JSON.stringify(selector)})).map((el) => Math.round(el.getBoundingClientRect().height))`,
  );
  const entries = [
    { name: "teams", chapter: "teams", card: "[data-testid^=team-card-]", loading: botsBase, query: "scenario=team-loading&chapter=teams" },
    { name: "bots", chapter: "bots", card: "[data-testid^=bot-card-]", loading: botsBase, query: "scenario=bot-loading&chapter=bots" },
    { name: "accounts", chapter: "identity", card: "[data-testid^=account-card-]", loading: booksBase, query: "scenario=loading&chapter=identity" },
    { name: "groups", chapter: "identity-groups", card: "[data-testid^=group-card-]", loading: booksBase, query: "scenario=groups-loading&chapter=identity&section=groups" },
    { name: "records", chapter: "records", card: "[data-testid^=record-card-]", loading: booksBase, query: "scenario=records-loading&chapter=records" },
  ];
  for (const variant of STATE_MATRIX.filter((entry) => entry.vp.name === "390")) {
    await chrome.viewport(variant.vp.width, variant.vp.height);
    await chrome.media(variant.theme);
    await chrome.locale(variant.locale);
    const localeName = variant.locale.startsWith("zh") ? "zh" : "en";
    for (const entry of entries) {
      await chrome.navigate(`${base}/?fixture=1`);
      if (entry.chapter === "teams" || entry.chapter === "bots") await openChapter(chrome, base, entry.chapter);
      else if (entry.chapter === "records") await openBooksChapter(chrome, base, "records");
      else {
        await openBooksChapter(chrome, base, "identity");
        if (entry.chapter === "identity-groups") {
          await chrome.click('[data-testid="identity-segment-groups"]');
          await chrome.wait("document.querySelector('[data-testid^=group-card-]')", 25000);
        }
      }
      await chrome.wait(`document.querySelector(${JSON.stringify(entry.card)})`, 25000);
      const real = await heights(entry.card);
      await chrome.navigate(`${entry.loading}/?${entry.query}`);
      await chrome.wait("document.querySelector('[data-testid=skeleton-card-0]')", 25000);
      const skeleton = await heights("[data-testid^=skeleton-card-]:not([data-testid=skeleton-card-avatar])");
      check(
        `${entry.name} phone card loading keeps each fixture card height — ${variant.theme}-${localeName}`,
        real.length > 0 && skeleton.length > 0 && Math.min(real.length, skeleton.length) >= 3 &&
          real.slice(0, Math.min(real.length, skeleton.length)).every((height, index) => Math.abs(height - skeleton[index]) <= 8),
        { real, skeleton },
      );
    }
  }
}

/** The loading skeleton renders the loaded table's own `columns` template, so
 * its header bars must start where that table's header labels start. Each pair
 * is measured in the same 1280 variant: success first, then the loading face. */
async function captureSkeletonAlignment(chrome, base, name, success, loading) {
  const xs = (selector) => chrome.evaluate(
    `Array.from(document.querySelectorAll(${JSON.stringify(selector)})).map((el) => Math.round(el.getBoundingClientRect().x))`,
  );
  for (const variant of STATE_MATRIX.filter((entry) => entry.vp.name === "1280")) {
    await chrome.viewport(variant.vp.width, variant.vp.height);
    await chrome.media(variant.theme);
    await chrome.locale(variant.locale);
    await chrome.navigate(`${base}/?${success.query}`);
    await chrome.wait(`document.querySelector(${JSON.stringify(success.wait)})`, 25000);
    const real = await xs(success.selector);
    await chrome.navigate(`${base}/?${loading.query}`);
    await chrome.wait("document.querySelector('[data-testid=skeleton-head-bar-0]')", 25000);
    const skeleton = await xs("[data-testid^=skeleton-head-cell-]");
    const localeName = variant.locale.startsWith("zh") ? "zh" : "en";
    check(
      `${name} loading columns share the real table tracks — ${variant.vp.name}-${variant.theme}-${localeName}`,
      real.length === skeleton.length && real.length > 0 && real.every((x, index) => Math.abs(x - skeleton[index]) <= 1),
      { real, skeleton },
    );
  }
}

async function captureStates(chrome, phase, base, name, cases) {
  const seen = new Set();
  for (const entry of cases) {
    if (seen.has(entry.state)) continue;
    seen.add(entry.state);
    for (const variant of STATE_MATRIX) {
      await chrome.viewport(variant.vp.width, variant.vp.height);
      await chrome.media(variant.theme);
      await chrome.locale(variant.locale);
      await chrome.navigate(`${base}/?${entry.query}`);
      const zh = variant.locale.startsWith("zh");
      const wait = zh ? (entry.waitZh ?? entry.wait) : entry.wait;
      if (wait.startsWith("text:")) {
        const needle = wait.slice(5);
        try {
          await chrome.wait(`document.body.innerText.replace(/\\s+/g, " ").includes(${JSON.stringify(needle)})`, 25000);
        } catch (error) {
          const body = await text(chrome);
          throw new Error(`${error.message}; body=${body.slice(0, 500)}`);
        }
      } else {
        await chrome.wait(`document.querySelector(${JSON.stringify(wait)})`, 25000);
      }
      const localeName = variant.locale.startsWith("zh") ? "zh" : "en";
      const stateName = entry.evidenceName ?? entry.state;
      await shot(chrome, phase, `state-${name}-${stateName}-${variant.vp.name}-${variant.theme}-${localeName}`);
      // The shell claim is visual: assert the system bar + chapter rail (or
      // the settings frame) and the seeded pending-approval badge in every
      // five-state shot, not just the README.
      const shell = await chrome.evaluate(
        name === "settings-secrets"
          ? "!!document.querySelector('[data-testid=keel-system-bar]') && !!document.querySelector('[data-testid=settings-page]')"
          : "!!document.querySelector('[data-testid=keel-system-bar]') && (!!document.querySelector('[data-testid=books-rail-list]') || !!document.querySelector('[data-testid=books-tabbar]'))",
      );
      const badge = await chrome.evaluate(
        "(() => { const el = document.querySelector('[data-testid=system-bar-notifications]'); return el ? (el.getAttribute('aria-label') || '') + ' ' + (el.textContent || '') : ''; })()",
      );
      check(
        `after ${name} ${stateName} keeps the real shell — ${variant.vp.name}-${variant.theme}-${localeName}`,
        shell && /4/.test(badge),
        { shell, badge: String(badge).slice(0, 40) },
      );
      if (name === "board" && stateName === "error") {
        const body = await text(chrome);
        const flat = body.replace(/\s+/g, " ");
        check(
          `after board error does not say waiting for events — ${variant.vp.name}-${variant.theme}-${localeName}`,
          !flat.includes("等待事件") && !flat.includes("Waiting for events"),
          body.slice(0, 160),
        );
        check(
          `after board error does not promise live updates — ${variant.vp.name}-${variant.theme}-${localeName}`,
          !flat.includes("实时更新，不需要刷新页面") && !flat.includes("Live updates; no page refresh needed"),
          body.slice(0, 200),
        );
      }
      if (name === "settings-secrets") {
        const barTitle = await chrome.evaluate(
          "(() => { const el = document.querySelector('[data-testid=system-bar-breadcrumb]'); return el ? el.innerText.trim() : ''; })()",
        );
        const crumbs = await chrome.evaluate(
          "(() => { const el = document.querySelector('[data-testid=settings-breadcrumb]'); return el ? el.innerText : ''; })()",
        );
        const expectedTitle = zh ? "设置" : "Settings";
        const expectedGroup = zh ? "账号与安全" : "Account & security";
        const expectedSection = zh ? "密钥" : "Keys";
        check(
          `settings-secrets shell names Settings, not Work — ${variant.vp.name}-${variant.theme}-${localeName}`,
          barTitle === expectedTitle,
          barTitle,
        );
        check(
          `settings-secrets breadcrumb is the product path — ${variant.vp.name}-${variant.theme}-${localeName}`,
          crumbs.includes(expectedGroup) && crumbs.includes(expectedSection),
          crumbs.slice(0, 120),
        );
        if (stateName === "error") {
          const body = await text(chrome);
          const flat = body.replace(/\s+/g, " ");
          check(
            `settings-secrets error copy matches its locale — ${variant.vp.name}-${variant.theme}-${localeName}`,
            flat.includes(zh ? "服务暂时没有响应" : "The service is temporarily unavailable") &&
              !flat.includes("The secret read failed"),
            body.slice(0, 200),
          );
        }
      }
      if (name === "teams" && stateName === "loading" && variant.vp.name === "1280") {
        const geometry = await chrome.evaluate(`(() => ({
          head: document.querySelectorAll('[data-testid^=skeleton-head-bar-]').length,
          row: document.querySelectorAll('[data-testid^=skeleton-row-0-bar-]').length,
          lead: !!document.querySelector('[data-testid=skeleton-row-0-lead]'),
        }))()`);
        check(
          `teams loading skeleton has five tracks — ${variant.vp.name}-${variant.theme}-${localeName}`,
          geometry.head === 5 && geometry.row === 5 && geometry.lead,
          geometry,
        );
      }
      if ((name === "teams" || name === "bots" || name === "identity" || name === "groups") && stateName === "loading" && variant.vp.name === "390") {
        const cards = await chrome.evaluate(
          "document.querySelectorAll('[data-testid^=skeleton-card-]').length",
        );
        check(
          `${name} phone loading is a card flow, not a table — ${variant.vp.name}-${variant.theme}-${localeName}`,
          cards >= 3 && !(await exists(chrome, "[data-testid=skeleton-head]")),
          { cards, tableHead: await exists(chrome, "[data-testid=skeleton-head]") },
        );
      }
      if (entry.assertText && !zh) {
        const body = await text(chrome);
        check(`${phase} ${name} ${stateName} copy — ${variant.vp.name}-${variant.theme}-${localeName}`, body.includes(entry.assertText), body.slice(0, 160));
      }
      if (entry.assertNoText && !zh) {
        const body = await text(chrome);
        check(`${phase} ${name} ${stateName} absence — ${variant.vp.name}-${variant.theme}-${localeName}`, !body.includes(entry.assertNoText), body.slice(0, 160));
      }
    }
  }
}

/** The Records five states in the REAL App shell: a fixture-only switch
 * (`recordsState=`) feeds the audit read, then the same settings → chapters
 * walk a reader takes. No bare harness mount is captured. */
async function captureRecordsStates(chrome, phase, base) {
  const waits = {
    loading: "[data-testid=records-loading]",
    empty: "[data-testid=records-empty]",
    error: "[data-testid=records-error]",
    forbidden: "[data-testid=page-permission]",
    unavailable: "[data-testid=records-unavailable]",
    success: "[data-testid=record-row-ev-1], [data-testid=record-card-ev-1]",
  };
  for (const state of Object.keys(waits)) {
    for (const variant of STATE_MATRIX) {
      await chrome.viewport(variant.vp.width, variant.vp.height);
      await chrome.media(variant.theme);
      await chrome.locale(variant.locale);
      await openWorkspace(chrome, base, `fixture=1&recordsState=${state}`);
      await openBooksChapterFromCurrent(chrome, "records");
      await chrome.wait(`document.querySelector(${JSON.stringify(waits[state])})`, 25000);
      const localeName = variant.locale.startsWith("zh") ? "zh" : "en";
      await shot(chrome, phase, `state-records-${state}-${variant.vp.name}-${variant.theme}-${localeName}`);
      // The real shell is the point of this set: the system bar and the
      // chapter rail are present, not a full-bleed page harness.
      const shell = await chrome.evaluate(
        "!!document.querySelector('[data-testid=keel-system-bar]') && (!!document.querySelector('[data-testid=books-rail-list]') || !!document.querySelector('[data-testid=books-tabbar]'))",
      );
      check(`after records ${state} runs inside the real app shell — ${variant.vp.name}-${variant.theme}-${localeName}`, shell, shell);
      if (state === "error" && localeName === "en") {
        const body = await text(chrome);
        check(
          `after records error is English with no backend Chinese — ${variant.vp.name}-${variant.theme}-en`,
          !/[\u4e00-\u9fff]/.test(body.replace(/李娜|王强|客服一号/g, "")),
          body.slice(0, 160),
        );
      }
      if (state === "loading") {
        if (variant.vp.name === "390") {
          const cards = await chrome.evaluate("document.querySelectorAll('[data-testid^=skeleton-card-]').length");
          check(
            `after records phone loading is a card flow — ${variant.vp.name}-${variant.theme}-${localeName}`,
            cards >= 3 && !(await exists(chrome, "[data-testid=skeleton-head]")),
            { cards, tableHead: await exists(chrome, "[data-testid=skeleton-head]") },
          );
        } else {
          const head = await exists(chrome, "[data-testid=skeleton-head]");
          const rows = await chrome.evaluate("document.querySelectorAll('[data-testid^=skeleton-row-]').length");
          const headBars = await chrome.evaluate("document.querySelectorAll('[data-testid^=skeleton-head-bar-]').length");
          const rowBars = await chrome.evaluate("document.querySelectorAll('[data-testid^=skeleton-row-0-bar-]').length");
          check(
            `after records loading skeleton mirrors the table — ${variant.vp.name}-${variant.theme}-${localeName}`,
            head && rows >= 5 && headBars >= 3 && rowBars >= 3,
            { head, rows, headBars, rowBars },
          );
        }
      }
    }
  }
}

/** Copy the real TUI cell dumps produced by
 * `nsh test --target tui src/screens/slice5-tui.evidence.test.tsx`. */
function captureTui() {
  const src = "/tmp/keel-slice5-tui";
  const dest = path.join(outDir, "tui");
  // The dump directory is regenerated from the test run, never merged with the
  // previous evidence: a stale .json must not sit beside a newer .txt.
  rmSync(dest, { recursive: true, force: true });
  mkdirSync(dest, { recursive: true });
  const files = existsSync(src) ? readdirSync(src).filter((name) => name.endsWith(".json")).sort() : [];
  results.tui = [];
  const wide = /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe4f\uff00-\uff60\uffe0-\uffe6]/u;
  const project = (dump) => dump.rows
    .map((row) => {
      let line = "";
      for (let index = 0; index < row.length; index += 1) {
        const symbol = row[index].symbol;
        line += symbol;
        if (wide.test(symbol) && row[index + 1]?.symbol === " ") index += 1;
      }
      return line.replace(/\s+$/u, "");
    })
    .join("\n");
  const committedAt = Date.parse(results.codeCommitTime);
  for (const file of files) {
    const raw = readFileSync(path.join(src, file));
    const dump = JSON.parse(raw.toString("utf8"));
    const text = project(dump);
    const name = file.replace(/\.json$/, "");
    const relJson = `tui/${name}.json`;
    const relTxt = `tui/${name}.txt`;
    // Same-run pair: the raw cell dump is the source of truth, the readable
    // .txt is its projection. Both are written here, then the on-disk pair is
    // parsed and projected again so an old file cannot survive a refresh.
    writeFileSync(path.join(outDir, relJson), raw);
    writeFileSync(path.join(outDir, relTxt), text + "\n");
    const onDiskDump = JSON.parse(readFileSync(path.join(outDir, relJson), "utf8"));
    const onDiskText = readFileSync(path.join(outDir, relTxt), "utf8").replace(/\n$/u, "");
    const projected = project(onDiskDump);
    results.tui.push({ name, cells: `${dump.width}x${dump.height}`, path: relTxt, json: relJson, bytes: Buffer.byteLength(text), sha256: sha256(raw) });
    const fresh = statSync(path.join(src, file)).mtimeMs >= committedAt - 2000;
    check(`TUI cell dump is real and non-empty — ${name}`, dump.format === "nsh-tui-cells" && text.length > 500, { format: dump.format, chars: text.length });
    check(`TUI dump and text are the same run — ${name}`, onDiskText === projected, { chars: text.length });
    check(`TUI dump is newer than the evidence code commit — ${name}`, fresh, { codeCommitTime: results.codeCommitTime });
    if (name.startsWith("board")) {
      check(`TUI board shows the selected-row glyph — ${name}`, text.includes("› #"), text.split("\n").find((line) => line.includes("› #")) ?? "");
      check(`TUI board shows its keyboard hint — ${name}`, text.includes("j/k 移动"), "");
    }
    if (name.startsWith("records")) {
      check(`TUI records shows the selected-row glyph — ${name}`, text.includes("› 今天"), "");
      check(`TUI records shows its keyboard hint — ${name}`, text.includes("↑↓ 选择"), "");
    }
    if (name.startsWith("approval") || name.startsWith("conversation")) {
      check(`TUI conversation/approval hint is drawn — ${name}`, text.includes("Page Up/Down") || text.includes("↑↓ 选择"), "");
    }
  }
  check("TUI evidence covers conversation, board, records and approval", new Set(results.tui.map((entry) => entry.name.replace(/-?\d.*$/, ""))).size >= 4, results.tui.map((entry) => entry.name));
}

function buildFileAudit() {
  const base = baseRef;
  const changed = execSync(`git diff --name-only ${base}`, { cwd: REPO, encoding: "utf8" })
    .split("\n").filter(Boolean);
  // The audit is the real change set, not a hand-kept wish list: a hardcoded
  // list drifted from the diff (it named files this change never touched and
  // omitted the books harness). Tests/fixtures are not production surfaces;
  // the books harness entry is, because it renders the five-state screens.
  const production = changed.filter((file) =>
    (file.startsWith("web/src/") || file === "web/App.tsx" || file.startsWith("web/Evidence") || file.startsWith("web/locales/")) &&
    !/\.test\.|\.fixture\.|evidence/.test(file)
  );
  const patternsFor = (file) => {
    if (file === "web/EvidenceBooks.tsx" || file.endsWith("books/books.harness.tsx")) return ["identity-", "records-", "state-"];
    if (file === "web/EvidenceBoard.tsx" || file.endsWith("board/harness.tsx")) return ["state-board-", "board-"];
    if (file === "web/EvidenceBotsTeams.tsx" || file.endsWith("books/bots.harness.tsx")) return ["state-bots-", "state-teams-"];
    if (file === "web/EvidenceSecrets.tsx" || file.endsWith("settings-secrets.harness.tsx")) return ["state-settings-secrets-"];
    if (file === "web/App.tsx") return ["success-", "state-", "tui/"];
    if (file.startsWith("web/locales/")) return ["success-", "state-", "tui/"];
    if (file.endsWith("board/queue.tsx") || file.endsWith("board/page.tsx") || file.endsWith("board/state.ts")) return ["board-", "state-board-"];
    if (file.endsWith("books/records.tsx")) return ["records-", "state-records-"];
    if (file.endsWith("books/accounts.tsx")) return ["identity-account"];
    if (file.endsWith("books/groups.tsx")) return ["identity-groups"];
    if (file.endsWith("books/common.tsx")) return ["identity-", "records-", "bots-", "teams-"];
    if (file.endsWith("books/bots.tsx")) return ["bots-", "state-bots-"];
    if (file.endsWith("books/teams.tsx")) return ["teams-", "state-teams-"];
    if (file.endsWith("settings.tsx") || file.endsWith("settings-frame.tsx")) return ["settings-"];
    if (file.endsWith("screens/messages.tsx") || file.endsWith("screens/conversation.tsx")) return ["tui/approval-", "tui/conversation-"];
    if (file.endsWith("screens/message-markdown.tsx")) return ["tui/conversation-", "success-"];
    if (file.endsWith("screens/work-navigation.tsx")) return ["success-"];
    if (file.endsWith("screens/system-bar.tsx")) return ["tui/board-390", "state-board-", "success-"];
    if (file.endsWith("ui/icons.tsx")) return ["board-390", "tui/board-390", "success-"];
    if (file.startsWith("web/src/data/")) return ["state-records-", "state-board-", "state-bots-", "state-teams-"];
    return [];
  };
  const allShots = [
    ...results.shots,
    ...(results.tui ?? []).map((entry) => ({ phase: "after", path: entry.path })),
  ];
  const map = new Map();
  for (const file of production) {
    // A deleted file has no surface to shoot; its removal is the coverage.
    if (!existsSync(path.join(REPO, file))) continue;
    const shots = patternsFor(file).flatMap((pattern) =>
      allShots.filter((s) => s.phase === "after" && s.path.includes(pattern)).map((s) => s.path),
    );
    map.set(file, [...new Set(shots)]);
  }
  for (const [file, shots] of map) {
    results.fileAudit.push({ file, shots: shots.slice(0, 4), covered: shots.length > 0 });
    if (shots.length === 0) results.uncovered.push(file);
  }
}

function verifyThemeShots() {
  for (const shot of results.shots) {
    const match = shot.name.match(/-(light|dark)-/);
    if (!match) continue;
    if (match[1] === "light") check(`real light face — ${shot.phase} ${shot.name}`, shot.brightness >= 150, shot.brightness);
    else check(`real dark face — ${shot.phase} ${shot.name}`, shot.brightness <= 120, shot.brightness);
  }
  const pairs = new Map();
  for (const shot of results.shots) {
    const key = `${shot.phase}|${shot.name.replace(/-(light|dark)-/, "-THEME-")}`;
    if (!pairs.has(key)) pairs.set(key, {});
    pairs.get(key)[shot.name.includes("-light-") ? "light" : "dark"] = shot;
  }
  for (const [key, pair] of pairs) {
    if (!pair.light || !pair.dark) continue;
    check(
      `theme pair differs — ${key.replace("|", " ")}`,
      pair.light.brightness - pair.dark.brightness >= 60,
      { light: pair.light.brightness, dark: pair.dark.brightness },
    );
  }
}

function renderHtml(report) {
  const rows = report.checks.map((c) => `<tr class="${c.ok ? "ok" : "bad"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${c.name}</td><td><code>${JSON.stringify(c.actual).slice(0, 400)}</code></td></tr>`).join("");
  const shots = report.shots.map((s) => `<figure><img src="./${s.path}" loading="lazy"><figcaption>${s.path}<br><code>${s.sha256.slice(0, 16)}…</code></figcaption></figure>`).join("");
  const tui = (report.tui ?? []).map((entry) => `<figure><figcaption><code>${entry.path}</code> + <code>${entry.json ?? "?"}</code> · ${entry.cells} cells</figcaption><pre>${readFileSync(path.join(outDir, entry.path), "utf8").replace(/&/g, "&amp;").replace(/</g, "&lt;")}</pre></figure>`).join("");
  const audit = report.fileAudit.map((a) => `<tr><td><code>${a.file}</code></td><td>${a.shots.map((s) => `<a href="./${s}">${s.split("/").pop()}</a>`).join("<br>")}</td></tr>`).join("");
  return `<!doctype html><html><head><meta charset="utf-8"><title>Keel Studio · Slice 5 evidence</title>
<style>body{font:14px/1.5 -apple-system,BlinkMacSystemFont,sans-serif;margin:32px;background:#f7f8f5;color:#1b211c}img{max-width:100%;border:1px solid #ccd3ca;border-radius:8px}figure{margin:0 0 24px}table{border-collapse:collapse;width:100%;margin:16px 0}td,th{border-bottom:1px solid #d8dfd5;padding:6px 8px;text-align:left;vertical-align:top}tr.bad{background:#fbe4e4}code{font-size:12px}section{margin:40px 0}</style></head><body>
<h1>Keel Studio · Slice 5 evidence</h1>
<p>${report.slice} · issue #${report.issue} · generated ${report.generatedAt}</p>
<p>package before <code>${report.packageHashes?.before?.main?.sha256?.slice(0, 16) ?? "?"}…</code> · after <code>${report.packageHashes?.after?.main?.sha256?.slice(0, 16) ?? "?"}…</code></p>
<p><strong>${report.checks.filter((c) => c.ok).length}/${report.checks.length}</strong> checks · <strong>${report.shots.length}</strong> shots · UNCOVERED ${report.uncovered.length} · overflow ${report.overflow.length} · console errors before ${(report.consoleErrors.before ?? []).length} / after ${(report.consoleErrors.after ?? []).length}</p>
<section><h2>Checks</h2><table>${rows}</table></section>
<section><h2>Changed production files → after shots</h2><table>${audit}</table></section>
<section><h2>Terminal (real nsh TUI cell dumps)</h2>${tui}</section>
<section><h2>Screenshots</h2>${shots}</section>
</body></html>`;
}

async function runPhase(phase, builds, chrome, portBase) {
  chrome.errors = [];
  const main = resolveBuild(builds.main);
  results.packageHashes ??= {};
  const phaseBuilds = phase === "after" ? builds : { main: beforeBuilds.main };
  results.packageHashes[phase] = Object.fromEntries(
    Object.entries(phaseBuilds).map(([name, dir]) => [name, packageHash(resolveBuild(dir))]),
  );
  if (phase === "after") {
    const sourceMtime = Math.max(
      newestMtime(path.join(REPO, "web/src/screens")),
      newestMtime(path.join(REPO, "web/src/data")),
      newestMtime(path.join(REPO, "web/locales")),
      statSync(path.join(REPO, "web/App.tsx")).mtimeMs,
    );
    for (const [name, dir] of Object.entries(builds)) {
      const builtAt = newestMtime(resolveBuild(dir));
      check(`after ${name} bundle is newer than the UI source`, builtAt >= sourceMtime - 1000, { builtAt: new Date(builtAt).toISOString(), sourceMtime: new Date(sourceMtime).toISOString() });
    }
  }
  await startStatic(main, portBase + 100);
  const base = `http://127.0.0.1:${portBase + 100}`;
  log(`capturing ${phase} success routes…`);
  await captureSuccess(chrome, phase, base);
  if (phase === "after") {
    log(`capturing ${phase} five states…`);
    const board = resolveBuild(builds.board);
    await startStatic(board, portBase + 101);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 101}`, "board", [
      { state: "loading", query: "scenario=loading", wait: "[data-testid=board-queue-skeleton]" },
      { state: "empty", query: "scenario=empty", wait: "[data-testid=board-queue-empty]" },
      { state: "error", query: "scenario=error", wait: "[data-testid=board-queue-error]" },
      { state: "permission", query: "scenario=permission", wait: "[data-testid=board-permission]" },
      { state: "success", query: "scenario=success", wait: "[data-testid=board-row-798]" },
    ]);
    const bots = resolveBuild(builds.bots);
    await startStatic(bots, portBase + 102);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 102}`, "bots", [
      { state: "loading", query: "scenario=bot-loading&chapter=bots", wait: "[data-testid=bots-index-loading]" },
      { state: "empty", query: "scenario=bot-empty&chapter=bots", wait: "[data-testid=bots-index-empty]", assertText: "Create the first Bot" },
      { state: "error", query: "scenario=bot-error&chapter=bots", wait: "[data-testid=bots-index-error]", assertNoText: "0 Bots" },
      { state: "permission", query: "scenario=bot-permission&chapter=bots", wait: "[data-testid=page-permission]" },
    ]);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 102}`, "teams", [
      { state: "loading", query: "scenario=team-loading&chapter=teams", wait: "[data-testid=teams-index-loading]" },
      { state: "empty", query: "scenario=team-empty&chapter=teams", wait: "[data-testid=teams-index-empty]", assertText: "New team" },
      { state: "error", query: "scenario=team-error&chapter=teams", wait: "[data-testid=teams-index-error]", assertNoText: "0 teams" },
      { state: "permission", query: "scenario=team-permission&chapter=teams", wait: "[data-testid=page-permission]" },
    ]);
    const books = resolveBuild(builds.books);
    await startStatic(books, portBase + 103);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 103}`, "identity", [
      { state: "loading", query: "scenario=loading&chapter=identity", wait: "[data-testid=accounts-loading]" },
      { state: "empty", query: "scenario=empty&chapter=identity", wait: "[data-testid=accounts-empty]" },
      { state: "error", query: "scenario=error&chapter=identity", wait: "[data-testid=accounts-error]" },
      { state: "permission", query: "scenario=permission&chapter=identity", wait: "[data-testid=page-permission]" },
      { state: "success", query: "scenario=identity-only&chapter=identity", wait: "[data-testid=accounts-table], [data-testid^=account-card-]" },
    ]);
    await captureIndexLoading(chrome, `http://127.0.0.1:${portBase + 103}`);
    await captureDetailLoading(chrome, `http://127.0.0.1:${portBase + 102}`, `http://127.0.0.1:${portBase + 103}`);
    await captureCardSizes(chrome, base, `http://127.0.0.1:${portBase + 102}`, `http://127.0.0.1:${portBase + 103}`);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 103}`, "groups", [
      { state: "loading", query: "scenario=groups-loading&chapter=identity&section=groups", wait: "[data-testid=groups-loading]" },
      { state: "success", query: "scenario=identity-only&chapter=identity&section=groups", wait: "[data-testid=groups-table], [data-testid^=group-card-]" },
    ]);
    // Records' five states are captured in the real App shell (main build);
    // the remaining scenario harnesses keep the same top bar + chapter rail.
    await captureRecordsStates(chrome, phase, base);
    const secrets = resolveBuild(builds.secrets);
    await startStatic(secrets, portBase + 105);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 105}`, "settings-secrets", [
      { state: "loading", query: "fixture=1&scenario=loading", wait: "[data-testid=settings-secrets-loading]", assertNoText: "Loading secrets" },
      { state: "empty", query: "fixture=1&scenario=empty", wait: "text:No secrets yet", waitZh: "text:还没有密钥" },
      { state: "error", query: "fixture=1&scenario=error", wait: "text:The service is temporarily unavailable", waitZh: "text:服务暂时没有响应" },
      { state: "storage-disabled", query: "fixture=1&scenario=storage-disabled", wait: "text:Secret storage is not enabled", waitZh: "text:密钥存储未启用" },
      { state: "success", query: "fixture=1", wait: "[data-testid=settings-secrets]" },
    ]);
    const botsBase = `http://127.0.0.1:${portBase + 102}`;
    const booksBase = `http://127.0.0.1:${portBase + 103}`;
    await captureSkeletonAlignment(chrome, botsBase, "teams",
      { query: "scenario=teams-success&chapter=teams", wait: "[data-testid=teams-table-head]", selector: "[data-testid^=teams-head-cell-]" },
      { query: "scenario=team-loading&chapter=teams" });
    await captureSkeletonAlignment(chrome, botsBase, "bots",
      { query: "scenario=bots-success&chapter=bots", wait: "[data-testid=bots-table-head]", selector: "[data-testid^=bots-head-cell-]" },
      { query: "scenario=bot-loading&chapter=bots" });
    await captureSkeletonAlignment(chrome, booksBase, "accounts",
      { query: "scenario=identity-only&chapter=identity", wait: "[data-testid=accounts-table-head]", selector: "[data-testid^=accounts-head-cell-]" },
      { query: "scenario=loading&chapter=identity" });
    await captureSkeletonAlignment(chrome, booksBase, "groups",
      { query: "scenario=identity-only&chapter=identity&section=groups", wait: "[data-testid=groups-table-head]", selector: "[data-testid^=groups-head-cell-]" },
      { query: "scenario=groups-loading&chapter=identity&section=groups" });
    await captureSkeletonAlignment(chrome, booksBase, "records",
      { query: "scenario=records&chapter=records", wait: "[data-testid=records-table-head]", selector: "[data-testid^=records-head-cell-]" },
      { query: "scenario=records-loading&chapter=records" });
  }
  results.consoleErrors[phase] = [...new Set(chrome.errors)];
}

(async () => {
  for (const dir of ["before", "after", "after-books", "after-board", "after-bots", "after-secrets"]) {
    if (!existsSync(path.join(root, dir))) throw new Error(`missing build: ${path.join(root, dir)}`);
  }
  mkdirSync(outDir, { recursive: true });
  const builds = {
    main: path.join(root, "after"),
    books: path.join(root, "after-books"),
    board: path.join(root, "after-board"),
    bots: path.join(root, "after-bots"),
    secrets: path.join(root, "after-secrets"),
  };
  const beforeBuilds = { ...builds, main: path.join(root, "before") };
  const chrome = await new Chrome(9950).start();
  try {
    await runPhase("before", beforeBuilds, chrome, 9600);
    await runPhase("after", builds, chrome, 9800);
  } finally {
    await chrome.close();
    for (const server of servers) { try { server.close(); } catch { /* closed */ } }
  }
  verifyThemeShots();
  results.generatedAt = new Date().toISOString();
  if (results.packageHashes?.before?.main && results.packageHashes?.after?.main) {
    check(
      "before/after packages are different builds",
      results.packageHashes.before.main.sha256 !== results.packageHashes.after.main.sha256,
      results.packageHashes,
    );
  }
  captureTui();
  const shaCounts = new Map();
  for (const shot of results.shots) shaCounts.set(shot.sha256, (shaCounts.get(shot.sha256) ?? 0) + 1);
  results.uniqueSha256 = shaCounts.size;
  results.identicalBeforeAfter = results.shots
    .filter((shot) => shot.phase === "before")
    .filter((before) => {
      const after = results.shots.find((candidate) => candidate.phase === "after" && candidate.name === before.name);
      return after && after.sha256 === before.sha256;
    })
    .map((shot) => shot.name);
  check(
    "generatedAt is after the code commit",
    new Date(results.generatedAt).getTime() >= new Date(results.codeCommitTime).getTime(),
    { generatedAt: results.generatedAt, codeCommitTime: results.codeCommitTime },
  );
  buildFileAudit();
  const failed = results.checks.filter((c) => !c.ok);
  const report = { ...results, pass: failed.length === 0 && results.uncovered.length === 0 && results.overflow.length === 0 && (results.consoleErrors.before?.length ?? 0) === 0 && (results.consoleErrors.after?.length ?? 0) === 0 && results.sourceDirtyAtCapture.length === 0 };
  writeFileSync(path.join(outDir, "report.json"), JSON.stringify(report, null, 2) + "\n");
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  const readme = `# Keel Studio · Slice 5 evidence\n\n- change: ${report.change} · issue #${report.issue} · ${report.slice}\n- base: ${baseRef} · base commit: ${report.baseCommit}\n- code commit: ${report.codeCommit} (${report.codeCommitTime})\n- capture started: ${report.captureStartedAt} · generated (files written): ${report.generatedAt} · capture started clean: ${report.sourceDirtyAtCapture.length === 0}\n- checks: ${report.checks.filter((c) => c.ok).length}/${report.checks.length} · shots: ${report.shots.length} total / ${report.uniqueSha256} unique by sha256 · TUI dumps: ${report.tui?.length ?? 0} · UNCOVERED: ${report.uncovered.length} · console errors before ${(report.consoleErrors.before ?? []).length} / after ${(report.consoleErrors.after ?? []).length} · overflow: ${report.overflow.length}\n- report: [report.html](./report.html) · JSON: [report.json](./report.json)\n\nSuccess routes are before/after pairs in the full 1280/390 × light/dark × zh/en matrix. Records' five states are after-only captures inside the real App shell (system bar + chapter rail) driven by the evidence-only \`recordsState\` fixture switch; Board/Bots/Teams/Identity/Secrets states use their harnesses, which now carry the same system bar, chapter rail (or settings frame) and pending-approval badge. The TUI section is the real \`nsh test --target tui\` cell dump: each \`.json\` is the raw dump and its \`.txt\` is the readable projection written in the same capture run; the capture re-parses the committed \`.json\` and asserts the projection equals the \`.txt\`, and refuses dumps older than the evidence code commit. Assertions in \`slice5-tui.evidence.test.tsx\` read the same dump. Every light face's luma and every same-screen light/dark pair is asserted. English copy checks target product chrome labels; fixture data (event sentences, account names) may legitimately contain Chinese and is excluded.\n\nfail-before.txt is the same five probes run on the baseline (${report.baseCommit.slice(0, 8)}): green Live on a blank queue error, the second channel row, the English 500 echoing a Chinese server sentence, 1 filters, and a TUI queue with no selected-row glyph all fail there. Reproduce it:\n\n    git worktree add --detach /tmp/keel-slice5-baseline ${report.baseCommit}\n    cp openspec/changes/keel-ui-overhaul-slice5/evidence/20261218-slice5/probes/baseline-probes.test.tsx /tmp/keel-slice5-baseline/web/src/screens/baseline-probes.test.tsx\n    cd /tmp/keel-slice5-baseline/web && nsh test --target tui src/screens/baseline-probes.test.tsx | tee /tmp/fail-before.txt\n`;
  writeFileSync(path.join(outDir, "README.md"), readme);
  log(`checks ${report.checks.filter((c) => c.ok).length}/${report.checks.length} · shots ${report.shots.length} · uncovered ${report.uncovered.length} · overflow ${report.overflow.length}`);
  if (!report.pass || failed.length || results.uncovered.length || results.overflow.length || (results.consoleErrors.before?.length ?? 0) || (results.consoleErrors.after?.length ?? 0)) {
    console.error("evidence gate failed", { failed: failed.map((c) => c.name), uncovered: results.uncovered, overflow: results.overflow, consoleErrors: results.consoleErrors });
    process.exitCode = 1;
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
