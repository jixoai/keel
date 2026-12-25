#!/usr/bin/env node
// Evidence generator for change keel-ui-overhaul-slice3 (issue #228, Slice 3).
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
const root = path.resolve(arg("root", "/tmp/keel-slice3"));
const outDir = path.resolve(REPO, arg("out", "openspec/changes/keel-ui-overhaul-slice3/evidence/20261218-slice3"));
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
  cdp(method, params = {}, timeout = 20000) {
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

const captureStartedAt = new Date().toISOString();
const results = {
  change: "keel-ui-overhaul-slice3",
  slice: "Slice 3 · Board / Bots / Teams / settings content / plugins / login",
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

async function openWorkspace(chrome, base) {
  await chrome.navigate(`${base}/?fixture=1`);
  await chrome.wait("document.querySelector('[data-testid=work-mode-sessions]')", 25000);
  // The work projection restores a device mode after boot; pin Sessions so
  // the session rows exist even when the profile remembered Bots.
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
  const waitFor = id === "board" ? "board-page" : id === "bots" ? "bots-chapter" : "teams-chapter";
  await chrome.wait(`document.querySelector('[data-testid="${waitFor}"]')`, 20000);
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

        await openChapter(chrome, base, "board");
        await chrome.wait("document.querySelector('[data-testid=board-row-798]')", 20000);
        await shot(chrome, phase, `board-success-${suffix}`);
        const boardText = await text(chrome);
        observe(phase, `board-${suffix}`, { hasQueue: boardText.includes("任务队列") || boardText.includes("Task queue"), hasChinese: /[\u4e00-\u9fff]/.test(boardText) });
        if (phase === "after" && locale.name === "en") check(`en board chrome — ${suffix}`, !/任务队列|频道与视图|新建任务|全部频道|等待依赖|全部打开/.test(boardText), boardText.slice(0, 160));
        if (vp.name === "390") {
          const rowHeight = await heightOf(chrome, "[data-testid=board-row-798]");
          const filterHeight = await heightOf(chrome, "[data-testid=board-filter-open]");
          check(`390 board touch — ${suffix}`, rowHeight >= 44 && filterHeight >= 44, { rowHeight, filterHeight });
        }

        await openChapter(chrome, base, "bots");
        await chrome.wait("document.querySelector('[data-testid=bots-index]')", 20000);
        await chrome.wait("document.querySelector('[data-testid^=bot-row-], [data-testid^=bot-card-]')", 20000);
        await shot(chrome, phase, `bots-success-${suffix}`);
        const botsText = await text(chrome);
        if (phase === "after" && locale.name === "en") check(`en bots chrome — ${suffix}`, !/最近活动|新建 Bot|全部模型类型|全部状态|模型类型/.test(botsText), botsText.slice(0, 160));
        if (phase === "after") check(`bots no empty activity explanation — ${suffix}`, !botsText.includes("最近活动还没有从服务端返回") && !botsText.includes("Last activity has not arrived"), botsText.slice(0, 120));

        await openChapter(chrome, base, "teams");
        await chrome.wait("document.querySelector('[data-testid=teams-head]')", 20000);
        await chrome.wait("document.querySelector('[data-testid^=team-row-], [data-testid^=team-card-]')", 20000);
        await shot(chrome, phase, `teams-success-${suffix}`);
        const teamsText = await text(chrome);
        if (phase === "after" && locale.name === "en") check(`en teams chrome — ${suffix}`, !/新建团队|全部状态|队长|使命/.test(teamsText), teamsText.slice(0, 160));
        if (vp.name === "390") {
          const card = await chrome.evaluate("(() => { const el = document.querySelector('[data-testid^=team-card-]'); return el ? Math.round(el.getBoundingClientRect().height) : null; })()");
          check(`390 team card touch — ${suffix}`, card >= 44, card);
        }

        await openSettings(chrome, base, "models");
        await chrome.wait("document.querySelector('[data-testid=settings-default-model], [data-testid=settings-models-permission]')", 20000);
        await shot(chrome, phase, `settings-models-success-${suffix}`);
        const modelsText = await text(chrome);
        if (phase === "after" && locale.name === "en") check(`en models chrome — ${suffix}`, modelsText.includes("Model access") && !/当前默认模型|添加 Provider|一个服务商|部署默认|上下文|输出上限|输入价|输出价/.test(modelsText), modelsText.slice(0, 160));

        await openSettings(chrome, base, "secrets");
        await chrome.wait("document.querySelector('[data-testid=settings-secrets]')", 20000);
        await shot(chrome, phase, `settings-secrets-success-${suffix}`);
        if (vp.name === "390") {
          const save = await heightOf(chrome, "[data-testid=settings-secret-save]");
          check(`390 secret save touch — ${suffix}`, save >= 44, save);
        }

        await chrome.navigate(`${base}/plugins?fixture=1&plugins=1`);
        await chrome.wait("document.querySelector('[data-testid=plugins-page]')", 20000);
        await chrome.wait("document.querySelector('[data-testid=plugins-inventory]')", 20000);
        await shot(chrome, phase, `plugins-success-${suffix}`);
        const pluginsText = await text(chrome);
        if (phase === "after" && locale.name === "en") check(`en plugins chrome — ${suffix}`, pluginsText.includes("Plugins") && !/已装插件|插件清单|触发器|安装与更新/.test(pluginsText), pluginsText.slice(0, 160));

        await chrome.navigate(`${base}/?fixture=1`);
        await chrome.wait("document.querySelector('[data-testid=session-row-demo-approval]')", 20000);
        await chrome.click('[data-testid="session-row-demo-approval"]');
        await chrome.wait("document.querySelector('[data-testid=approval-card]')", 20000);
        await pause(250);
        await shot(chrome, phase, `approval-open-${suffix}`);
        if (phase === "after" && vp.name === "390") {
          const pauseHeight = await heightOf(chrome, "[data-testid=approval-deadline-pause]");
          check(`390 approval pause touch — ${suffix}`, pauseHeight >= 44, pauseHeight);
        }
        await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
        await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
        await pause(150);

        if (vp.name === "390") {
          await chrome.click('[data-testid="system-bar-command"]');
          await chrome.wait("document.querySelector('[data-testid=command-palette]')", 20000);
          await shot(chrome, phase, `palette-390-${theme}-${locale.name}`);
          const placeholder = await chrome.evaluate("(() => { const el = document.querySelector('[data-testid=command-palette] input, [data-testid=command-palette] textarea'); return el ? el.placeholder : ''; })()");
          if (phase === "after") check(`390 palette placeholder fits — ${theme}-${locale.name}`, placeholder.length > 0 && placeholder.length <= 12, placeholder);
          await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
          await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
          await pause(150);
        }
      }
    }
  }
}

async function captureStates(chrome, phase, base, name, cases) {
  const seen = new Set();
  for (const entry of cases) {
    if (seen.has(entry.state)) continue;
    seen.add(entry.state);
    for (const variant of STATE_VARIANTS) {
      await chrome.viewport(variant.vp.width, variant.vp.height);
      await chrome.media(variant.theme);
      await chrome.locale(variant.locale);
      await chrome.navigate(`${base}/?${entry.query}`);
      const zh = variant.locale.startsWith("zh");
      const wait = phase === "before"
        ? (entry.waitBefore ?? entry.wait)
        : (zh ? (entry.waitZh ?? entry.wait) : entry.wait);
      if (wait.startsWith("text:")) {
        const needle = wait.slice(5);
        await chrome.wait(`document.body.innerText.includes(${JSON.stringify(needle)})`, 25000);
      } else {
        await chrome.wait(`document.querySelector(${JSON.stringify(wait)})`, 25000);
      }
      const localeName = variant.locale.startsWith("zh") ? "zh" : "en";
      await shot(chrome, phase, `state-${name}-${entry.state}-${variant.vp.name}-${variant.theme}-${localeName}`);
      if (phase === "after" && entry.state === "permission" && (name === "bots" || name === "teams")) {
        const body = await text(chrome);
        const flat = body.replace(/\s+/g, " ");
        if (variant.locale.startsWith("en")) {
          check(
            `en permission chrome — ${phase} ${name} ${variant.vp.name}-${variant.theme}`,
            flat.includes("You do not have permission to view this page") && flat.includes("Copy request") && !body.includes("你没有"),
            flat.slice(0, 160),
          );
        }
        const geometry = await chrome.evaluate(`(() => {
          const vw = document.documentElement.clientWidth;
          const els = ["page-permission", "page-permission-back", "page-permission-copy"].map((id) => {
            const el = document.querySelector('[data-testid=' + id + ']');
            if (!el) return { id, missing: true };
            const r = el.getBoundingClientRect();
            return { id, x: Math.round(r.x), right: Math.round(r.right), width: Math.round(r.width) };
          });
          return { vw, els };
        })()`);
        check(
          `permission stays inside the viewport — ${phase} ${name} ${variant.vp.name}-${variant.theme}-${localeName}`,
          geometry.els.every((el) => !el.missing && el.x >= 0 && el.right <= geometry.vw + 4 && el.width <= geometry.vw + 4),
          geometry,
        );
      }
      if (entry.assertText) {
        const body = await text(chrome);
        check(`${phase} ${name} ${entry.state} copy — ${variant.vp.name}-${variant.theme}-${localeName}`, body.includes(entry.assertText), body.slice(0, 160));
      }
    }
  }
}

function buildFileAudit(shotIndex) {
  const tracked = execSync("git rev-parse HEAD", { cwd: REPO, encoding: "utf8" }).trim();
  const base = baseRef;
  const changed = execSync(`git diff --name-only ${base}`, { cwd: REPO, encoding: "utf8" })
    .split("\n").filter(Boolean);
  const production = changed.filter((file) =>
    (file.startsWith("web/src/") || file === "web/App.tsx" || file.startsWith("packages/chat-surface/src/")) &&
    !/\.test\.|\.harness\.|\.fixture\.|evidence/.test(file)
  );
  const map = new Map();
  const add = (file, pattern) => { if (!map.has(file)) map.set(file, []); map.get(file).push(...results.shots.filter((s) => s.phase === "after" && s.path.includes(pattern)).map((s) => s.path)); };
  add("web/src/screens/board/page.tsx", "board-");
  add("web/src/screens/board/queue.tsx", "board-");
  add("web/src/screens/board/task.tsx", "board-");
  add("web/src/screens/board/harness.tsx", "state-board-");
  add("web/src/screens/books/chapters.tsx", "state-bots-");
  add("web/src/plugins/fixtures/hello-chunk.tsx", "plugins-");
  add("web/src/screens/books/bots.tsx", "bots-");
  add("web/src/screens/books/teams.tsx", "teams-");
  add("web/src/screens/plugins.tsx", "plugins-");
  add("web/src/screens/login.tsx", "login-");
  add("web/src/screens/settings.tsx", "settings-");
  add("web/src/screens/settings-credential.tsx", "settings-models-");
  add("web/src/screens/messages.tsx", "approval-");
  add("web/src/screens/command-palette.tsx", "palette-");
  add("web/src/screens/conversation.tsx", "approval-");
  add("web/src/screens/system-bar.tsx", "plugins-");
  add("web/src/screens/books/common.tsx", "success-");
  add("web/src/screens/books/plugin-top-panels.tsx", "plugins-");
  add("web/src/ui/kit/components/field.tsx", "login-");
  add("web/src/data/permissions.ts", "plugins-");
  add("web/src/data/store.ts", "login-");
  add("web/src/data/fixture.ts", "approval-");
  add("web/src/data/http.ts", "approval-");
  add("web/src/data/wire.ts", "plugins-");
  add("web/src/data/model-catalog.ts", "settings-");
  add("web/locales/en.json", "success-");
  add("web/locales/zh-CN.json", "success-");
  add("packages/chat-surface/src/types.ts", "approval-");
  for (const file of production) {
    if (map.has(file)) map.set(file, [...new Set(map.get(file))]);
  }
  for (const [file, shots] of map) {
    results.fileAudit.push({ file, shots: [...new Set(shots)].slice(0, 4), covered: shots.length > 0 });
    if (production.includes(file) && shots.length === 0) results.uncovered.push(file);
  }
  for (const file of production) {
    if (!map.has(file)) results.uncovered.push(file);
  }
}

function verifyThemeShots() {
  // A name is not evidence: every `light` shot must actually be light and
  // every `dark` shot dark. Then each theme pair (same screen, viewport and
  // locale) must differ by a wide margin, so a duplicated dark file can never
  // pass again.
  for (const shot of results.shots) {
    const match = shot.name.match(/-(light|dark)-/);
    if (!match) continue;
    if (match[1] === "light") {
      check(`real light face — ${shot.phase} ${shot.name}`, shot.brightness >= 150, shot.brightness);
    } else {
      check(`real dark face — ${shot.phase} ${shot.name}`, shot.brightness <= 120, shot.brightness);
    }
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
  const audit = report.fileAudit.map((a) => `<tr><td><code>${a.file}</code></td><td>${a.shots.map((s) => `<a href="./${s}">${s.split("/").pop()}</a>`).join("<br>")}</td></tr>`).join("");
  return `<!doctype html><html><head><meta charset="utf-8"><title>Keel Slice 3 evidence</title>
<style>body{font:14px/1.5 -apple-system,BlinkMacSystemFont,sans-serif;margin:32px;background:#f7f8f5;color:#1b211c}img{max-width:100%;border:1px solid #ccd3ca;border-radius:8px}figure{margin:0 0 24px}table{border-collapse:collapse;width:100%;margin:16px 0}td,th{border-bottom:1px solid #d8dfd5;padding:6px 8px;text-align:left;vertical-align:top}tr.bad{background:#fbe4e4}code{font-size:12px}section{margin:40px 0}</style></head><body>
<h1>Keel Studio · Slice 3 evidence</h1>
<p>${report.slice} · issue #${report.issue} · generated ${report.generatedAt}</p>
<p><strong>${report.checks.filter((c) => c.ok).length}/${report.checks.length}</strong> checks · <strong>${report.shots.length}</strong> shots · UNCOVERED ${report.uncovered.length} · overflow ${report.overflow.length} · console errors before ${(report.consoleErrors.before ?? []).length} / after ${(report.consoleErrors.after ?? []).length}</p>
<section><h2>Checks</h2><table>${rows}</table></section>
<section><h2>Changed production files → after shots</h2><table>${audit}</table></section>
<section><h2>Screenshots</h2>${shots}</section>
</body></html>`;
}

async function runPhase(phase, builds, chrome, portBase) {
  chrome.errors = [];
  {
    const main = resolveBuild(builds.main);
    await startStatic(main, portBase + 100);
    const base = `http://127.0.0.1:${portBase + 100}`;
    log(`capturing ${phase} success routes…`);
    await captureSuccess(chrome, phase, base);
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
      { state: "empty", query: "scenario=bot-empty&chapter=bots", wait: "[data-testid=bots-index-empty]" },
      { state: "error", query: "scenario=bot-error&chapter=bots", wait: "[data-testid=bots-index-error]" },
      { state: "permission", query: "scenario=bot-permission&chapter=bots", wait: "[data-testid=page-permission]" },
    ]);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 102}`, "teams", [
      { state: "loading", query: "scenario=team-loading&chapter=teams", wait: "[data-testid=teams-index-loading]" },
      { state: "empty", query: "scenario=team-empty&chapter=teams", wait: "[data-testid=teams-index-empty]" },
      { state: "error", query: "scenario=team-error&chapter=teams", wait: "[data-testid=teams-index-error]" },
      { state: "permission", query: "scenario=team-permission&chapter=teams", wait: "[data-testid=page-permission]" },
    ]);
    const models = resolveBuild(builds.models);
    await startStatic(models, portBase + 103);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 103}`, "settings-models", [
      { state: "loading", query: "fixture=1&loading=1", wait: "[data-testid=settings-models-loading]" },
      { state: "empty", query: "fixture=1&fixtureEmptyProviders=1", wait: "[data-testid=providers-empty]" },
      { state: "error", query: "fixture=1&settingsError=evidence%20read%20failure", wait: "text:evidence read failure" },
      { state: "permission", query: "fixture=1&denyModelRead=1", wait: "[data-testid=settings-models-permission]" },
      { state: "success", query: "fixture=1", wait: "[data-testid=settings-default-model]" },
    ]);
    const secrets = resolveBuild(builds.secrets);
    await startStatic(secrets, portBase + 104);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 104}`, "settings-secrets", [
      { state: "loading", query: "fixture=1&scenario=loading", wait: "text:Loading secrets", waitZh: "text:正在读取密钥", waitBefore: "text:正在读取密钥" },
      { state: "empty", query: "fixture=1&scenario=empty", wait: "text:No secrets yet", waitZh: "text:还没有密钥", waitBefore: "text:还没有密钥" },
      { state: "error", query: "fixture=1&scenario=error", wait: "text:The secret read failed" },
      { state: "permission", query: "fixture=1&scenario=permission", wait: "text:Secret storage is not enabled", waitZh: "text:密钥存储未启用", waitBefore: "text:密钥存储未启用" },
      { state: "success", query: "fixture=1", wait: "[data-testid=settings-secrets]" },
    ]);
    const login = resolveBuild(builds.login);
    await startStatic(login, portBase + 105);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 105}`, "login", [
      { state: "loading", query: "scenario=pending", wait: "[data-testid=auth-loading]" },
      { state: "empty", query: "scenario=bootstrap", wait: "[data-testid=bootstrap-submit]" },
    ]);
    // The refused-credential, signed-out and denied faces: 390 English in
    // both appearances so the error copy and the touch targets are checked on
    // the real light palette too.
    for (const theme of THEMES) {
      await chrome.viewport(390, 844);
      await chrome.media(theme);
      await chrome.locale("en");
      await chrome.navigate(`http://127.0.0.1:${portBase + 105}/?scenario=login`, theme);
      await chrome.wait("document.querySelector('[data-testid=login-username]')");
      await chrome.typeInto('[data-testid="login-username"]', "admin");
      await chrome.typeInto('[data-testid="login-password"]', "wrong-password");
      await chrome.click('[data-testid="login-submit"]');
      const wrongNeedle = phase === "before" ? "用户名或密码不正确" : "Incorrect username or password";
      await chrome.wait(`document.body.innerText.includes(${JSON.stringify(wrongNeedle)})`, 15000);
      await shot(chrome, phase, `login-error-390-${theme}-en`);
      await chrome.navigate(`http://127.0.0.1:${portBase + 105}/?scenario=login`, theme);
      await chrome.wait("document.querySelector('[data-testid=login-username]')");
      await chrome.typeInto('[data-testid="login-username"]', "admin");
      await chrome.typeInto('[data-testid="login-password"]', "correct-password-123");
      await chrome.click('[data-testid="login-submit"]');
      await chrome.wait("document.querySelector('[data-testid=harness-logout]')", 15000);
      await chrome.click('[data-testid="harness-logout"]');
      await chrome.wait("document.querySelector('[data-testid=auth-notice]')", 15000);
      await shot(chrome, phase, `login-success-390-${theme}-en`);
      await chrome.navigate(`http://127.0.0.1:${portBase + 105}/?scenario=denied`, theme);
      await chrome.wait("document.querySelector('[data-testid=login-username]')");
      await chrome.typeInto('[data-testid="login-username"]', "admin");
      await chrome.typeInto('[data-testid="login-password"]', "correct-password-123");
      await chrome.click('[data-testid="login-submit"]');
      await chrome.wait("document.querySelector('[data-testid=auth-denied]')", 15000);
      await shot(chrome, phase, `login-permission-390-${theme}-en`);
    }
    const plugins = resolveBuild(builds.plugins);
    await startStatic(plugins, portBase + 106);
    await captureStates(chrome, phase, `http://127.0.0.1:${portBase + 106}`, "plugins", [
      { state: "permission", query: "fixture=1", wait: "[data-testid=plugins-no-permission]" },
    ]);
    // The answered receipt is after-only (the wire's actor/time did not exist
    // in the before build): real card, both viewports and appearances.
    if (phase === "after") {
      const answered = resolveBuild(builds.answered);
      await startStatic(answered, portBase + 107);
      for (const variant of [
        { vp: VIEWPORTS[1], theme: "light", locale: "en", name: "390-light-en" },
        { vp: VIEWPORTS[1], theme: "dark", locale: "zh-CN", name: "390-dark-zh" },
        { vp: VIEWPORTS[0], theme: "light", locale: "zh-CN", name: "1280-light-zh" },
        { vp: VIEWPORTS[0], theme: "dark", locale: "en", name: "1280-dark-en" },
      ]) {
        await chrome.viewport(variant.vp.width, variant.vp.height);
        await chrome.media(variant.theme);
        await chrome.locale(variant.locale);
        await chrome.navigate(`http://127.0.0.1:${portBase + 107}/?scenario=answered`, variant.theme);
        await chrome.wait("document.querySelector('[data-testid=approval-answered-note]')", 20000);
        await shot(chrome, phase, `approval-answered-${variant.name}`);
      }
      for (const variant of [
        { vp: VIEWPORTS[1], theme: "light", locale: "en", name: "390-light-en" },
        { vp: VIEWPORTS[0], theme: "dark", locale: "zh-CN", name: "1280-dark-zh" },
      ]) {
        await chrome.viewport(variant.vp.width, variant.vp.height);
        await chrome.media(variant.theme);
        await chrome.locale(variant.locale);
        await chrome.navigate(`http://127.0.0.1:${portBase + 107}/?scenario=answered-no-facts`, variant.theme);
        await chrome.wait("document.querySelector('[data-testid=approval-answered-note]')", 20000);
        await shot(chrome, phase, `approval-answered-no-facts-${variant.name}`);
      }
    }
  }
  results.consoleErrors[phase] = [...new Set(chrome.errors)];
}

(async () => {
  for (const dir of [
    "before", "after",
    "before-board", "before-bots", "before-models", "before-secrets", "before-login", "before-plugins",
    "after-board", "after-bots", "after-models", "after-secrets", "after-login", "after-plugins", "after-answered",
  ]) {
    if (!existsSync(path.join(root, dir))) throw new Error(`missing build: ${path.join(root, dir)}`);
  }
  mkdirSync(outDir, { recursive: true });
  const builds = {
    main: path.join(root, "after"),
    board: path.join(root, "after-board"),
    bots: path.join(root, "after-bots"),
    models: path.join(root, "after-models"),
    secrets: path.join(root, "after-secrets"),
    login: path.join(root, "after-login"),
    plugins: path.join(root, "after-plugins"),
    answered: path.join(root, "after-answered"),
  };
  const beforeBuilds = {
    main: path.join(root, "before"),
    board: path.join(root, "before-board"),
    bots: path.join(root, "before-bots"),
    models: path.join(root, "before-models"),
    secrets: path.join(root, "before-secrets"),
    login: path.join(root, "before-login"),
    plugins: path.join(root, "before-plugins"),
    answered: path.join(root, "after-answered"),
  };
  const chrome = await new Chrome(9950).start();
  try {
    if (arg("skip-before", "") !== "1") await runPhase("before", beforeBuilds, chrome, 9600);
    await runPhase("after", builds, chrome, 9800);
  } finally {
    await chrome.close();
    for (const server of servers) { try { server.close(); } catch { /* closed */ } }
  }
  verifyThemeShots();
  results.generatedAt = new Date().toISOString();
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
  buildFileAudit(new Set(results.shots.map((s) => s.path)));
  const failed = results.checks.filter((c) => !c.ok);
  const report = { ...results, pass: failed.length === 0 && results.uncovered.length === 0 && results.overflow.length === 0 && (results.consoleErrors.before?.length ?? 0) === 0 && (results.consoleErrors.after?.length ?? 0) === 0 && results.sourceDirtyAtCapture.length === 0 };
  writeFileSync(path.join(outDir, "report.json"), JSON.stringify(report, null, 2) + "\n");
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  const readme = `# Keel Studio · Slice 3 evidence\n\n- change: ${report.change} · issue #${report.issue} · ${report.slice}\n- base: ${baseRef} · base commit: ${report.baseCommit}\n- code commit: ${report.codeCommit} (${report.codeCommitTime})\n- capture started: ${report.captureStartedAt} · generated (files written): ${report.generatedAt} · capture started clean: ${report.sourceDirtyAtCapture.length === 0}\n- checks: ${report.checks.filter((c) => c.ok).length}/${report.checks.length} · shots: ${report.shots.length} total / ${report.uniqueSha256} unique by sha256 · UNCOVERED: ${report.uncovered.length} · console errors before ${(report.consoleErrors.before ?? []).length} / after ${(report.consoleErrors.after ?? []).length} · overflow: ${report.overflow.length}\n- report: [report.html](./report.html) · JSON: [report.json](./report.json)\n\nSuccess routes are before/after pairs while the five states are harness captures for **both phases** (the before harnesses are the same committed fixtures built against the before product) at 390/1280 × light/dark × en/zh. **${report.identicalBeforeAfter.length} before/after pairs are byte-identical by design**: unchanged success routes (for example a zh/theme whose product face did not change) and the loading/empty/permission/storage-disabled state faces were intentionally preserved; those files prove state preservation, not a visual delta. The report lists every name in \`identicalBeforeAfter\`. The light captures boot the real appearance (\`nsh:com.fde2e.keel:keel:appearance\`); every light face's luma and every same-screen light/dark pair is asserted. The static server injects \`#nsh-params\` from the page query for harness scenarios; the product app still reads \`?fixture=1\` from \`location.search\`. English copy checks target product chrome labels; fixture data (plugin titles/descriptions, demo account names) may legitimately contain Chinese and is excluded.\n`;
  writeFileSync(path.join(outDir, "README.md"), readme);
  log(`checks ${report.checks.filter((c) => c.ok).length}/${report.checks.length} · shots ${report.shots.length} · uncovered ${report.uncovered.length} · overflow ${report.overflow.length}`);
  if (!report.pass || failed.length || results.uncovered.length || results.overflow.length || (results.consoleErrors.before?.length ?? 0) || (results.consoleErrors.after?.length ?? 0)) {
    console.error("evidence gate failed", { failed: failed.map((c) => c.name), uncovered: results.uncovered, overflow: results.overflow, consoleErrors: results.consoleErrors });
    process.exitCode = 1;
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
