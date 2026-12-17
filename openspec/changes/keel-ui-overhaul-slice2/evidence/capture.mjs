#!/usr/bin/env node
// Evidence generator for change keel-ui-overhaul-slice2 (issue #228, Slice 2).
// Drives real packaged web builds (before = origin/main baseline, after = this
// change) through headless Chrome over CDP, captures 1280×900 / 390×844 across
// dark/light, the five workspace states, and the zh-CN interface, then writes
// a script-generated report (report.json / report.html) with a per-file audit.
//
// Usage:
//   node openspec/changes/keel-ui-overhaul-slice2/evidence/capture.mjs \
//     --before /tmp/keel-v2/before --after /tmp/keel-v2/after \
//     [--out openspec/changes/keel-ui-overhaul-slice2/evidence/20261217-conversation-approval] \
//     [--base origin/main]
//
// No shot is hand-written and no client state is faked: loading uses the
// fixture's existing `?delay`, errors use `?fail=navigation`, permission uses
// `?permission=session-denied`, empty uses a real search query.
import { spawn, execSync } from "node:child_process";
import { createHash } from "node:crypto";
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
const outDir = path.resolve(REPO, arg("out", "openspec/changes/keel-ui-overhaul-slice2/evidence/20261217-conversation-approval"));
const beforeArg = arg("before", "");
const afterArg = arg("after", "");
const baseRef = arg("base", "origin/main");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const VIEWPORTS = [
  { width: 1280, height: 900, name: "1280" },
  { width: 390, height: 844, name: "390" },
];
const THEMES = ["dark", "light"];

const log = (...parts) => console.log(...parts);
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function resolveBuild(root) {
  if (!root) throw new Error("missing --before/--after dist directory");
  const absolute = path.resolve(root);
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
  ".wasm": "application/wasm", ".ico": "image/x-icon", ".woff2": "font/woff2", ".woff": "font/woff",
};
const servers = [];
function startStatic(root, port) {
  return new Promise((resolve, reject) => {
    const server = createServer((req, res) => {
      let pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const resolved = path.normalize(path.join(root, pathname));
      let file = resolved.startsWith(root) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : null;
      if (!file) {
        if (pathname.startsWith("/v1/")) {
          res.writeHead(404, { "content-type": "application/json" });
          res.end(JSON.stringify({ error: "not found" }));
          return;
        }
        file = path.join(root, "index.html");
      }
      try {
        const body = readFileSync(file);
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
        res.end(body);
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
    this.errors = [];
    this.seq = 0;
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-v2-evidence-"));
    this.proc = spawn(CHROME, [
      "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
      `--remote-debugging-port=${this.port}`, `--user-data-dir=${this.profile}`, "about:blank",
    ], { stdio: "ignore" });
    let target;
    for (let i = 0; i < 120; i++) {
      try {
        const list = await (await fetch(`http://127.0.0.1:${this.port}/json/list`)).json();
        target = list.find((t) => t.type === "page");
      } catch { /* Chrome is starting */ }
      if (target) break;
      await pause(100);
    }
    if (!target) throw new Error("Chrome did not start");
    this.ws = new WebSocket(target.webSocketDebuggerUrl);
    await new Promise((resolve, reject) => {
      this.ws.addEventListener("open", resolve, { once: true });
      this.ws.addEventListener("error", reject, { once: true });
    });
    let seq = 0;
    this.pending = new Map();
    this.ws.addEventListener("message", (event) => {
      const msg = JSON.parse(event.data);
      const listeners = this.listeners?.get(msg.method);
      if (listeners?.length) {
        this.listeners.delete(msg.method);
        for (const waiter of listeners) {
          clearTimeout(waiter.timer);
          waiter.resolve(msg.params);
        }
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
        this.errors.push(`log: ${msg.params.entry.text}`.slice(0, 400));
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
    if (result.exceptionDetails) {
      throw new Error(`evaluate failed: ${JSON.stringify(result.exceptionDetails).slice(0, 400)}`);
    }
    return result.result.value;
  }
  async wait(expression, timeout = 20000) {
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
      width, height, deviceScaleFactor: 1, mobile: width < 768, screenWidth: width, screenHeight: height,
    });
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  }
  async navigate(url) {
    // Wait for the NEW document's load event: `readyState === complete` on the
    // previous document answers immediately and races the commit.
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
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
  async moveMouse(x, y) {
    await this.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x, y, button: "none" });
  }
  async typeInto(selector, text) {
    let focused = false;
    for (let attempt = 0; attempt < 60 && !focused; attempt++) {
      focused = await this.evaluate(`(() => {
        const root = document.querySelector(${JSON.stringify(selector)});
        const el = root && (root.matches("input,textarea") ? root : root.querySelector("input,textarea"));
        if (!el) return false;
        const r = el.getBoundingClientRect();
        if (r.width <= 0 || r.height <= 0) return false;
        el.focus();
        return document.activeElement === el;
      })()`);
      if (!focused) await pause(100);
    }
    if (!focused) {
      const info = await this.evaluate(`(() => {
        const root = document.querySelector(${JSON.stringify(selector)});
        const el = root && (root.matches("input,textarea") ? root : root.querySelector("input,textarea"));
        return {
          root: root ? root.tagName : null,
          field: el ? el.tagName : null,
          active: document.activeElement ? document.activeElement.tagName : null,
          href: location.href,
          width: innerWidth,
          height: innerHeight,
          ready: document.readyState,
          body: document.body.innerText.slice(0, 220),
        };
      })()`);
      throw new Error(`No focusable field: ${selector} ${JSON.stringify(info)}`);
    }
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
    try { this.ws?.close(); } catch { /* already closed */ }
    try { this.proc?.kill("SIGKILL"); } catch { /* already gone */ }
    try { rmSync(this.profile, { recursive: true, force: true }); } catch { /* temp dir */ }
  }
}

/** Click the first leaf whose exact text matches: NSH press targets listen on
 * pointer events, so dispatch a real mouse press/release at its center. */
async function clickText(chrome, text) {
  const point = await chrome.evaluate(`(() => {
    const el = [...document.querySelectorAll('*')].find((node) => node.children.length === 0 && node.textContent.trim() === ${JSON.stringify(text)});
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  if (!point) return false;
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  return true;
}

const results = {
  change: "keel-ui-overhaul-slice2",
  slice: "Slice 2 · Conversation, approval board and busy composer",
  issue: 228,
  generatedAt: new Date().toISOString(),
  outDir: path.relative(REPO, outDir),
  checks: [],
  observations: {},
  shots: [],
  overflow: [],
  consoleErrors: {},
  fileAudit: [],
  changedTestFiles: [],
  testScope: "changedTestFiles lists only test files changed by this PR (locale pins + new regression assertions); full TUI shard files and CI run results are recorded in the PR body and tasks.md.",
  uncovered: [],
};

function check(name, ok, actual) {
  results.checks.push({ name, ok: !!ok, actual });
  log(ok ? "PASS" : "FAIL", name, JSON.stringify(actual));
}
function observe(phase, key, value) {
  (results.observations[phase] ??= {})[key] = value;
}

const shotDirs = {};
async function shot(chrome, phase, name) {
  const rel = `${phase}/${name}.png`;
  const file = path.join(outDir, rel);
  const info = await chrome.screenshot(file);
  const dims = await chrome.evaluate("({ scrollW: document.documentElement.scrollWidth, clientW: document.documentElement.clientWidth, scrollH: document.documentElement.scrollHeight })");
  const overflow = dims.scrollW > dims.clientW + 1;
  if (overflow) results.overflow.push({ phase, name, ...dims });
  results.shots.push({ phase, name, path: rel, bytes: info.bytes, sha256: sha256(readFileSync(file)), viewportWidth: dims.clientW, scrollWidth: dims.scrollW });
  if (overflow) check(`${phase}: no horizontal overflow — ${name}`, false, dims);
  return rel;
}

async function ensureTheme(chrome, theme) {
  const label = await chrome.evaluate("document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') || ''");
  const currentlyLight = label.includes("深色") || /dark/i.test(label);
  if (currentlyLight !== (theme === "light")) {
    await chrome.click('[data-testid="system-bar-theme"]');
    await chrome.wait(`(() => { const l = document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') || ''; return l.includes(${JSON.stringify(theme === "light" ? "深色" : "浅色")}); })()`);
  }
  await pause(150);
}

async function ensureSidebarExpanded(chrome) {
  // A stored right-pane width / narrow resize can auto-collapse the work
  // column; expand it through the shell's own strip so the list is visible.
  for (let attempt = 0; attempt < 25; attempt++) {
    const width = await chrome.evaluate(`(() => {
      const root = document.querySelector('[data-testid="session-search"]');
      const el = root && (root.matches("input,textarea") ? root : root.querySelector("input,textarea"));
      if (!el) return 0;
      const r = el.getBoundingClientRect();
      return r.width;
    })()`);
    if (width > 40) break;
    const hasStrip = await chrome.evaluate("!!document.querySelector('[data-testid=sidebar-collapse-strip]')");
    if (hasStrip) await chrome.click('[data-testid="sidebar-collapse-strip"]');
    await pause(200);
  }
}

async function openWorkspace(chrome, baseUrl) {
  await chrome.navigate(`${baseUrl}/?fixture=1`);
  await chrome.wait("document.querySelector('[data-testid=system-bar-theme]')");
  await chrome.wait("document.querySelector('[data-testid=work-mode-sessions]')");
  // The work projection's last mode is a device preference restored
  // asynchronously after boot; pin Sessions by pressing it until the restore
  // has settled on the same value (a restore landing after one press would
  // otherwise flip the page back to the previous mode).
  for (let attempt = 0; attempt < 30; attempt++) {
    if (await chrome.evaluate("!!document.querySelector('[data-testid=session-list]')")) break;
    await chrome.click('[data-testid="work-mode-sessions"]');
    await pause(150);
  }
  await chrome.wait("document.querySelector('[data-testid=session-list]')");
  try {
    await chrome.wait("document.querySelector('[data-testid=session-row-demo-approval]')");
  } catch (error) {
    const info = await chrome.evaluate("({ href: location.href, width: innerWidth, text: document.body.innerText.slice(0, 500) })");
    log("openWorkspace failed:", JSON.stringify(info));
    throw error;
  }
  await ensureSidebarExpanded(chrome);
}

async function captureRoutes(chrome, phase, baseUrl) {
  for (const vp of VIEWPORTS) {
    for (const theme of THEMES) {
      await chrome.viewport(vp.width, vp.height);
      // ── Workspace list + welcome ──────────────────────────────────────────
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      if (vp.name === "1280") {
        await chrome.wait("document.querySelector('[data-testid=conversation-welcome]')");
        await shot(chrome, phase, `workspace-welcome-1280-${theme}`);
        const facts = await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const menu = q('[data-testid="session-row-menu-demo-approval"]');
          let menuOpacity = null;
          for (let el = menu; el && el !== document.body; el = el.parentElement) {
            const o = getComputedStyle(el).opacity;
            if (o !== "1") { menuOpacity = o; break; }
          }
          const bg = (s) => { const e = q(s); return e ? getComputedStyle(e).backgroundColor : null; };
          const welcomeRows = [...document.querySelectorAll('[data-testid^="conversation-welcome-suggestion-"]')].map((el) => {
            const r = el.getBoundingClientRect();
            return { id: el.getAttribute("data-testid"), height: Math.round(r.height) };
          });
          const panel = q('[data-testid="conversation-welcome-suggestion-1"]')?.parentElement;
          const composer = q('[data-testid="composer-surface"]');
          const sel = q('[data-testid="books-chapter-workspace"]');
          const unsel = q('[data-testid="books-chapter-board"]');
          const styleAside = (el) => el ? { bg: getComputedStyle(el).backgroundColor, fontWeight: getComputedStyle(el).fontWeight } : null;
          const textStyle = (el) => {
            if (!el) return null;
            const nodes = [...el.querySelectorAll("*")].filter((n) => n.children.length === 0 && (n.textContent || "").trim());
            const t = nodes.find((n) => ["Work", "工作", "Board", "任务"].includes((n.textContent || "").trim()));
            return t ? { text: t.textContent.trim(), fontWeight: getComputedStyle(t).fontWeight, color: getComputedStyle(t).color } : null;
          };
          const borderOf = (el) => {
            if (!el) return null;
            const child = el.querySelector(":scope > .nsh-border");
            return child ? getComputedStyle(child).borderTopWidth : null;
          };
          const input = q('[data-testid="session-search"] input') || (q('[data-testid="session-search"]')?.matches("input") ? q('[data-testid="session-search"]') : null);
          return {
            headerPresent: !!q('[data-testid="workspace-header"]'),
            rowMenuOpacity: menuOpacity ?? "1",
            sessionNewBg: bg('[data-testid="session-new"]'),
            newProjectBg: bg('[data-testid="work-new-project"]'),
            welcomeRows,
            welcomePanelBorder: borderOf(panel),
            composerBorder: borderOf(composer),
            searchPlaceholder: input ? input.placeholder : null,
            composerShadow: composer ? getComputedStyle(composer).boxShadow : null,
            navSelected: styleAside(sel),
            navUnselected: styleAside(unsel),
            navSelectedText: textStyle(sel),
            navUnselectedText: textStyle(unsel),
            englishCopy: (() => {
              const text = document.body.innerText;
              return {
                hasNewProject: text.includes("New project"),
                hasSearch: input ? input.placeholder === "Search work" : false,
                hasWelcome: text.replace(/\u00a0/g, " ").includes("Start with one thing"),
                hasZhNewProject: text.includes("新建项目"),
                hasZhSearch: text.includes("搜索工作"),
                hasZhWaiting: text.includes("等待确认"),
                hasZhRunning: text.includes("运行中"),
                hasNoMessages: text.includes("No messages yet"),
                titleLines: (() => {
                  const el = q('[data-testid="conversation-welcome-title"]');
                  if (!el) return null;
                  const h = el.getBoundingClientRect().height;
                  const range = document.createRange();
                  range.selectNodeContents(el);
                  const rects = [...range.getClientRects()].filter((r) => r.width > 0);
                  const tops = rects.map((r) => Math.round(r.top));
                  const lines = new Set(tops).size || 1;
                  const lastTop = tops.length ? Math.max(...tops) : 0;
                  const last = rects.filter((r) => Math.round(r.top) === lastTop);
                  const lastWidth = last.length ? Math.round(Math.max(...last.map((r) => r.right)) - Math.min(...last.map((r) => r.left))) : 0;
                  return { lines, lastWidth, width: Math.round(el.getBoundingClientRect().width), height: Math.round(h), text: el.innerText.trim() };
                })(),
              };
            })(),
          };
        })()`);
        observe(phase, "workspace1280", facts);
      } else {
        const facts = await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
          const menu = q('[data-testid="session-row-menu-demo-approval"]');
          let menuOpacity = null;
          for (let el = menu; el && el !== document.body; el = el.parentElement) {
            const o = getComputedStyle(el).opacity;
            if (o !== "1") { menuOpacity = o; break; }
          }
          return {
            headerPresent: !!q('[data-testid="workspace-header"]'),
            rowMenuOpacity: menuOpacity ?? "1",
            tabs: rect('[data-testid="work-mode-tabs"]'),
            row: rect('[data-testid="session-row-demo-approval"]'),
            chip: rect('[data-testid^="project-chip-"]'),
            text: document.body.innerText,
            botCounts: [...document.body.innerText.matchAll(/\b\d+ items?\b/g)].map((m) => m[0]),
          };
        })()`);
        await shot(chrome, phase, `workspace-list-390-${theme}`);
        observe(phase, `workspace390list-${theme}`, facts);
        await chrome.click('[data-testid="work-mode-bots"]');
        await chrome.wait("document.querySelector('[data-testid=work-bots-list]')");
        await pause(200);
        await shot(chrome, phase, `workspace-bots-390-${theme}`);
        observe(phase, `workspace390bots-${theme}`, await chrome.evaluate("({ botCounts: [...document.body.innerText.matchAll(/\\b\\d+ items?\\b/g)].map((m) => m[0]) })"));
        await chrome.click('[data-testid="session-row-demo-empty"]');
        await chrome.wait("document.querySelector('[data-testid=conversation-welcome]')");
        const welcome390 = await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
          return { composer: rect('[data-testid="composer-surface"]'), suggestion: rect('[data-testid="conversation-welcome-suggestion-1"]'), panel: rect('[data-testid="conversation-panel"]'), title: (() => {
            const el = q('[data-testid="conversation-welcome-title"]');
            if (!el) return null;
            const h = el.getBoundingClientRect().height;
            const range = document.createRange();
            range.selectNodeContents(el);
            const rects = [...range.getClientRects()].filter((r) => r.width > 0);
            const tops = rects.map((r) => Math.round(r.top));
            const lines = new Set(tops).size || 1;
            const lastTop = tops.length ? Math.max(...tops) : 0;
            const last = rects.filter((r) => Math.round(r.top) === lastTop);
            const lastWidth = last.length ? Math.round(Math.max(...last.map((r) => r.right)) - Math.min(...last.map((r) => r.left))) : 0;
            return { lines, lastWidth, width: Math.round(el.getBoundingClientRect().width), height: Math.round(h), text: el.innerText.trim() };
          })() };
        })()`);
        observe(phase, `workspace390welcome-${theme}`, welcome390);
        await shot(chrome, phase, `workspace-welcome-390-${theme}`);
      }
      // Command palette: rows, placeholder and empty search follow locale.
      await chrome.click('[data-testid="system-bar-command"]');
      await chrome.wait("document.querySelector('[data-testid=command-palette]')");
      await pause(200);
      await shot(chrome, phase, `command-palette-${vp.name}-${theme}`);
      observe(phase, `palette${vp.name}-${theme}`, await chrome.evaluate(`(() => {
        const text = document.body.innerText;
        return {
          hasOpenSettings: text.includes("Open settings"),
          hasZhOpenSettings: text.includes("打开设置"),
          hasEmptyHint: text.includes("No matching command") || text.includes("没有匹配的命令"),
        };
      })()`));
      await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
      await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
      await pause(250);
      // ── Conversation, approval board, model picker ───────────────────────
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      await chrome.click('[data-testid="session-row-demo-approval"]');
      await chrome.wait("document.querySelector('[data-testid=conversation-panel]')");
      await chrome.wait("document.querySelector('[data-testid=approval-question]')");
      await pause(250);
      await shot(chrome, phase, `conversation-approval-${vp.name}-${theme}`);
      const approval = await chrome.evaluate(`(() => {
        const q = (s) => document.querySelector(s);
        const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
        const card = q('[data-testid="approval-card"]');
        const style = card ? getComputedStyle(card) : null;
        const edge = card ? card.querySelector(".nsh-border") : null;
        return {
          card: rect('[data-testid="approval-card"]'),
          borderWidth: edge ? getComputedStyle(edge).borderTopWidth : style ? style.borderTopWidth : null,
          borderRadius: style ? style.borderTopLeftRadius : null,
          title: q('[data-testid="approval-state-title"]')?.innerText.trim() || "",
          risk: q('[data-testid="approval-risk"]')?.innerText.trim() || "",
          question: q('[data-testid="approval-question"]')?.innerText.trim() || "",
          deadline: q('[data-testid="approval-deadline"]')?.innerText.trim() || "",
          options: [...document.querySelectorAll('[data-testid^="approval-option-"][data-testid$="-row"]')].map((el) => {
            const r = el.getBoundingClientRect();
            return { id: el.getAttribute("data-testid"), height: Math.round(r.height) };
          }),
          toolSummary: [...document.querySelectorAll('[aria-label="Tool call group"]')].map((el) => el.innerText.trim()),
          runSummary: document.body.innerText.includes("Completed ·"),
          englishChrome: (() => {
            const text = document.body.innerText;
            return {
              pendingTitle: text.includes("Needs your confirmation"),
              newChinese: text.includes("需要你的确认"),
              working: text.includes("Working"),
              completed: text.includes("Completed"),
              copyAnswer: text.includes("Copy answer"),
              zhCopyAnswer: text.includes("复制回答"),
            };
          })(),
        };
      })()`);
      observe(phase, `approval${vp.name}-${theme}`, approval);
      // Model picker dialog: chip a11y + empty/tenant facts.
      await chrome.click('[data-testid="session-model-chip"]');
      await chrome.wait("document.querySelector('[data-testid=session-model-picker]')");
      await pause(200);
      await shot(chrome, phase, `model-picker-${vp.name}-${theme}`);
      const picker = await chrome.evaluate(`(() => {
        const text = document.body.innerText;
        return {
          hasThisSession: text.includes("This session"),
          hasTenant: text.includes("Tenant default"),
          hasReset: text.includes("Reset to default"),
          hasReasoning: text.includes("Reasoning"),
          hasZhCurrent: text.includes("本会话当前"),
          emptyAction: !!document.querySelector('[data-testid="model-picker-empty-action"]'),
          currentBadge: document.querySelector('[data-testid="picker-current-badge"]')?.innerText.trim() || "",
          currentRows: document.querySelectorAll('[data-testid="picker-current-badge"]').length,
          entryIsButton: (() => {
            const el = document.querySelector('[data-testid="workspace-header-model-facts"]');
            return !!el && (el.tagName === "BUTTON" || el.getAttribute("role") === "button");
          })(),
          factsInside: (() => {
            const card = document.querySelector('[data-testid="session-model-picker"]');
            if (!card) return false;
            const right = card.getBoundingClientRect().right;
            return [...document.querySelectorAll('[data-testid^="picker-model-facts-"]')].every((el) => el.getBoundingClientRect().right <= right + 1);
          })(),
        };
      })()`);
      observe(phase, `modelPicker${vp.name}-${theme}`, picker);
      await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
      await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
      await pause(250);
      // Answer the approval: the success state is the answered chip.
      await chrome.click('[data-testid="approval-option-approve"]');
      await chrome.wait("document.querySelector('[data-testid=approval-answered]')");
      await pause(200);
      await shot(chrome, phase, `approval-answered-${vp.name}-${theme}`);
      observe(phase, `answered${vp.name}-${theme}`, await chrome.evaluate(`(() => {
        const note = document.querySelector('[data-testid="approval-answered-note"]');
        return { answered: !!document.querySelector('[data-testid=approval-answered]'), note: note ? note.innerText.trim() : "", noteVisible: !!note };
      })()`));
      // Tools: expand the activity group, the family and one call row.
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      await chrome.click('[data-testid="session-row-demo-tools"]');
      await chrome.wait("document.querySelector('[data-testid^=activity-group-]')");
      await pause(250);
      await clickText(chrome, "3 tools, 1 failed");
      await pause(300);
      await clickText(chrome, "Explore");
      await pause(300);
      await clickText(chrome, "health.check");
      await pause(400);
      await shot(chrome, phase, `conversation-tools-${vp.name}-${theme}`);
      const tools = await chrome.evaluate(`(() => {
        const text = document.body.innerText;
        return {
          summary: text.includes("3 tools, 1 failed"),
          zhSummary: text.includes("个工具"),
          result: text.includes("Result"),
          args: text.includes("Arguments"),
          thinking: text.includes("Thought ·"),
          zhThinking: text.includes("思考 ·"),
          runSummary: text.includes("Completed ·"),
        };
      })()`);
      observe(phase, `tools${vp.name}-${theme}`, tools);
      // Failed turn: localized summary + detail fold.
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      await chrome.click('[data-testid="session-row-demo-failed"]');
      await chrome.wait("document.body.innerText.includes('This run failed') || document.body.innerText.includes('这次运行失败了')");
      await pause(200);
      await shot(chrome, phase, `conversation-failed-${vp.name}-${theme}`);
      observe(phase, `failed${vp.name}-${theme}`, await chrome.evaluate(`(() => {
        const text = document.body.innerText;
        return {
          banner: !!document.querySelector('[data-testid=turn-error-banner]'),
          title: text.includes("This run failed"),
          rateLimited: text.includes("rate-") && text.includes("limited"),
          zhTitle: text.includes("这次运行失败了"),
          detail: text.includes("Details"),
          inlineSelfReference: text.includes("This run did not finish"),
          failedRow: text.includes("Failed ·"),
          reasonCount: (text.match(/rate-/g) || []).length,
        };
      })()`));
      // 1280: status pane (one tool call -> "1 call") and busy composer.
      if (vp.name === "1280") {
        await openWorkspace(chrome, baseUrl);
        await ensureTheme(chrome, theme);
        await chrome.click('[data-testid="session-row-demo-approval"]');
        await chrome.wait("document.querySelector('[data-testid=approval-question]')");
        await chrome.click('[data-testid="workspace-header-side-pane"]');
        await chrome.wait("document.querySelector('[data-testid=session-status-pane]')");
        await pause(300);
        const statusBusy = await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
          return {
            paneToggle: rect('[data-testid="workspace-header-side-pane"]'),
            composer: rect('[data-testid="composer-surface"]'),
            send: rect('[data-testid="composer-send"]'),
            stop: rect('[data-testid="composer-stop"]'),
            mode: rect('[data-testid="composer-mode"]'),
            placeholder: rect('[data-testid="composer-placeholder"]'),
            placeholderText: q('[data-testid="composer-placeholder"]')?.innerText.trim() || "",
            stopVariantClass: q('[data-testid="composer-stop"]')?.className || "",
            statusText: q('[data-testid="session-status-pane"]')?.innerText.trim() || "",
            oneCall: (q('[data-testid="session-status-pane"]')?.innerText || '').includes('1 call'),
            oneCalls: (q('[data-testid="session-status-pane"]')?.innerText || '').includes('1 calls'),
            board: rect('[data-testid="approval-card"]'),
            risk: q('[data-testid="approval-risk"]')?.innerText.trim() || "",
            pauseButton: rect('[data-testid="approval-deadline-pause"]'),
            pauseHint: (() => { const el = q('[data-testid="approval-deadline-pause"]')?.parentElement; if (!el) return null; const kids = [...el.children]; if (kids.length < 2) return null; const r = kids[kids.length - 1].getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), bottom: Math.round(r.bottom) }; })(),
          };
        })()`);
        observe(phase, `statusBusy1280-${theme}`, statusBusy);
        await shot(chrome, phase, `approval-narrow-1280-${theme}`);
        await shot(chrome, phase, `conversation-status-1280-${theme}`);
        await chrome.click('[data-testid="workspace-header-side-pane"]');
        await chrome.wait("!document.querySelector('[data-testid=session-status-pane]')");
      } else {
        observe(phase, `conversation390-${theme}`, approval);
        // Re-open the approval session: its busy composer is the state under
        // test, not the failed session's idle composer.
        await openWorkspace(chrome, baseUrl);
        await ensureTheme(chrome, theme);
        await chrome.click('[data-testid="session-row-demo-approval"]');
        await chrome.wait("document.querySelector('[data-testid=composer-stop]')");
        await pause(200);
        observe(phase, `composer390-${theme}`, await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), bottom: Math.round(r.bottom) }; };
          const mode = q('[data-testid="composer-mode"]');
          return {
            composer: rect('[data-testid="composer-surface"]'),
            placeholder: rect('[data-testid="composer-placeholder"]'),
            mode: rect('[data-testid="composer-mode"]'),
            stop: rect('[data-testid="composer-stop"]'),
            send: rect('[data-testid="composer-send"]'),
            modeText: mode ? mode.innerText.trim() : "",
            oneRow: !!mode && !!q('[data-testid="composer-stop"]') && !!q('[data-testid="composer-send"]') &&
              Math.abs(mode.getBoundingClientRect().y - q('[data-testid="composer-stop"]').getBoundingClientRect().y) < 8,
            viewportShare: (() => { const c = q('[data-testid="composer-surface"]'); return c ? Math.round((c.getBoundingClientRect().height / 844) * 100) / 100 : null; })(),
          };
        })()`));
      }
    }
  }
}

async function captureStates(chrome, phase, baseUrl) {
  for (const vp of VIEWPORTS) {
    for (const theme of THEMES) {
      log("states", phase, vp.name, theme);
      await chrome.viewport(vp.width, vp.height);
      // success
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      await shot(chrome, phase, `state-success-${vp.name}-${theme}`);
      // loading — existing fixture navigation delay keeps workNavigation.loading true
      await chrome.navigate(`${baseUrl}/?fixture=1&delay=4500`);
      await chrome.wait("document.querySelector('[data-testid=work-navigation-loading]')");
      await ensureTheme(chrome, theme);
      await ensureSidebarExpanded(chrome);
      await shot(chrome, phase, `state-loading-${vp.name}-${theme}`);
      observe(phase, `stateLoading-${vp.name}-${theme}`, await chrome.evaluate("({ skeleton: !!document.querySelector('[data-testid=work-navigation-loading]'), loadingChildren: document.querySelector('[data-testid=work-navigation-loading]')?.querySelectorAll('*').length ?? 0, text: document.body.innerText.slice(0, 240) })"));
      // empty — real search over the fixture
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      await pause(350);
      await chrome.typeInto('[data-testid="session-search"]', "zzzz-no-such-session");
      await chrome.wait("document.querySelector('[data-testid=work-sessions-empty], [data-testid=work-bots-empty]')");
      await shot(chrome, phase, `state-empty-${vp.name}-${theme}`);
      observe(phase, `stateEmptyText-${vp.name}-${theme}`, await chrome.evaluate("document.body.innerText.slice(0, 600)"));
      // error — existing fixture navigation failure on the Projects projection:
      // select Projects first (the mode is a device preference), then reload
      // with `fail=navigation` so the initial project read is the one that fails.
      await openWorkspace(chrome, baseUrl);
      await chrome.click('[data-testid="work-mode-projects"]');
      await chrome.wait("document.querySelector('[data-testid=work-projects-list]')");
      await chrome.navigate(`${baseUrl}/?fixture=1&fail=navigation`);
      await chrome.wait("document.querySelector('[data-testid=projects-error]')");
      await ensureTheme(chrome, theme);
      await ensureSidebarExpanded(chrome);
      await shot(chrome, phase, `state-error-${vp.name}-${theme}`);
      observe(phase, `stateErrorText-${vp.name}-${theme}`, await chrome.evaluate("(() => { const el = document.querySelector('[data-testid=projects-error]'); return (el ? el.innerText : document.body.innerText).slice(0, 600); })()"));
      // permission — existing fixture session.read denial. At 1280 the baseline
      // renders WorkNavigation twice (issue #458, out of scope); that frame is
      // diagnostic only. The 390 face is the accepted permission evidence:
      // one navigation, the reason and the admin next step.
      await chrome.navigate(`${baseUrl}/?fixture=1&permission=session-denied`);
      await chrome.wait("document.querySelector('[data-testid=work-permission]')");
      await ensureTheme(chrome, theme);
      await ensureSidebarExpanded(chrome);
      const permission = await chrome.evaluate(`(() => {
        const text = document.body.innerText;
        return {
          workNavCount: document.querySelectorAll('[data-testid="work-navigation"]').length,
          sidebarExpanded: (() => { const el = document.querySelector('[data-testid="session-search"]'); if (!el) return false; const r = el.getBoundingClientRect(); return r.width > 40; })(),
          newButtons: document.querySelectorAll('[data-testid="session-new"]').length,
          searchFields: document.querySelectorAll('[data-testid="session-search"]').length,
          modeTabs: document.querySelectorAll('[data-testid="work-mode-tabs"]').length,
          excerpt: text.slice(0, 400),
          namesNextStep: text.includes("团队权限") || text.includes("Ask an admin"),
          leaksRawKey: text.includes("session.read"),
        };
      })()`);
      if (vp.name === "390") {
        await shot(chrome, phase, `state-permission-${vp.name}-${theme}`);
        observe(phase, `statePermission-${vp.name}-${theme}`, permission);
        // Conversation-area empty face (the permission face above is its
        // permission state; conversation-failed is the error state).
        await openWorkspace(chrome, baseUrl);
        await ensureTheme(chrome, theme);
        await chrome.click('[data-testid="session-row-demo-empty"]');
        await chrome.wait("document.querySelector('[data-testid=conversation-welcome]')");
        await shot(chrome, phase, `conversation-state-empty-${vp.name}-${theme}`);
        observe(phase, `conversationStateEmpty-${vp.name}-${theme}`, await chrome.evaluate("document.body.innerText.slice(0, 400)"));
      } else {
        await shot(chrome, phase, `state-permission-baseline-${vp.name}-${theme}`);
        observe(phase, `statePermissionBaseline-${vp.name}-${theme}`, permission);
      }
    }
  }
}

async function captureZh(chrome, baseUrl) {
  const ua = await chrome.evaluate("navigator.userAgent");
  await chrome.cdp("Emulation.setLocaleOverride", { locale: "zh-CN" }).catch(() => {});
  await chrome.cdp("Emulation.setUserAgentOverride", { userAgent: ua, acceptLanguage: "zh-CN,zh;q=0.9", locale: "zh-CN" });
  // 1280 workspace welcome
  await chrome.viewport(1280, 900);
  await openWorkspace(chrome, baseUrl);
  await chrome.wait("document.querySelector('[data-testid=conversation-welcome]')");
  await ensureTheme(chrome, "dark");
  await shot(chrome, "after", "zh-workspace-welcome-1280-dark");
  const zhWelcome = await chrome.evaluate("document.body.innerText");
  const zhWelcomePlaceholder = await chrome.evaluate("(() => { const r = document.querySelector('[data-testid=\"session-search\"]'); const el = r && (r.matches('input') ? r : r.querySelector('input')); return el ? el.placeholder : ''; })()");
  observe("after", "zhWelcome", { hasTitle: zhWelcome.includes("从一件事开始"), hasNewProject: zhWelcome.includes("新建项目"), hasSearch: zhWelcomePlaceholder === "搜索工作", placeholder: zhWelcomePlaceholder, hasEnglishTitle: zhWelcome.includes("Start with one thing") });
  await ensureTheme(chrome, "light");
  await shot(chrome, "after", "zh-workspace-welcome-1280-light");
  // 390 list -> welcome
  await chrome.viewport(390, 844);
  await openWorkspace(chrome, baseUrl);
  await ensureTheme(chrome, "dark");
  await shot(chrome, "after", "zh-workspace-list-390-dark");
  const zhList = await chrome.evaluate("document.body.innerText");
  const zhListPlaceholder = await chrome.evaluate("(() => { const r = document.querySelector('[data-testid=\"session-search\"]'); const el = r && (r.matches('input') ? r : r.querySelector('input')); return el ? el.placeholder : ''; })()");
  observe("after", "zhList", { hasTitle: zhList.includes("工作"), hasNew: zhList.includes("新建"), hasSearch: zhListPlaceholder === "搜索工作", placeholder: zhListPlaceholder, hasEnglishTitle: zhList.includes("Start with one thing") });
  await chrome.click('[data-testid="session-row-demo-empty"]');
  await chrome.wait("document.querySelector('[data-testid=conversation-welcome]')");
  await shot(chrome, "after", "zh-workspace-welcome-390-dark");
  // 390 conversation
  await openWorkspace(chrome, baseUrl);
  await chrome.click('[data-testid="session-row-demo-approval"]');
  await chrome.wait("document.querySelector('[data-testid=conversation-panel]')");
  await shot(chrome, "after", "zh-conversation-390-dark");
  observe("after", "zhBreadcrumb390", await chrome.evaluate("document.querySelector('[data-testid=system-bar-breadcrumb]')?.innerText.trim() || ''"));
  await chrome.click('[data-testid="session-model-chip"]');
  await chrome.wait("document.querySelector('[data-testid=session-model-picker]')");
  await shot(chrome, "after", "zh-model-picker-390-dark");
  observe("after", "zhModelPicker390", await chrome.evaluate(`(() => { const text = document.body.innerText; return { thisSession: text.includes("本会话当前"), tenant: text.includes("租户默认"), reset: text.includes("恢复默认"), reasoning: text.includes("思考档"), english: text.includes("This session") }; })()`));
  await chrome.cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
  await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
  await pause(250);
  // 1280 settings home
  await chrome.viewport(1280, 900);
  await chrome.navigate(`${baseUrl}/settings?fixture=1`);
  await chrome.wait("document.querySelector('[data-testid=settings-home]')");
  await ensureTheme(chrome, "dark");
  await shot(chrome, "after", "zh-settings-1280-dark");
  // 1280 conversation for zh copy coherence
  await openWorkspace(chrome, baseUrl);
  await ensureTheme(chrome, "dark");
  await chrome.click('[data-testid="session-row-demo-approval"]');
  await chrome.wait("document.querySelector('[data-testid=conversation-panel]')");
  await shot(chrome, "after", "zh-conversation-1280-dark");
  observe("after", "zhConversation", await chrome.evaluate(`(() => { const text = document.body.innerText; return { hasApprovalTitle: text.includes("需要你的确认"), hasEnglishTitle: text.includes("Needs your confirmation"), hasCopy: text.includes("复制回答"), hasThinking: text.includes("思考") }; })()`));
  // The tool activity spine in Chinese: expand the group, family and first call.
  await openWorkspace(chrome, baseUrl);
  await chrome.click('[data-testid="session-row-demo-tools"]');
  await chrome.wait("document.querySelector('[data-testid^=activity-group-]')");
  await pause(200);
  await clickText(chrome, "3 个工具，1 个失败");
  await pause(300);
  await clickText(chrome, "探索");
  await pause(300);
  await clickText(chrome, "health.check");
  await pause(400);
  await shot(chrome, "after", "zh-conversation-tools-1280-dark");
}

function runGit(command) {
  try { return execSync(`git ${command}`, { cwd: REPO, encoding: "utf8" }).trim(); } catch { return ""; }
}

function buildFileAudit(shotIndex) {
  const changed = runGit(`diff --name-only ${baseRef} -- web`).split("\n").filter(Boolean);
  const mapping = {
    "web/App.tsx": { before: ["workspace-welcome-1280-dark", "conversation-approval-1280-dark"], after: ["workspace-welcome-1280-dark", "conversation-approval-1280-dark", "zh-conversation-1280-dark"], note: "Header back/share/right-pane labels and link/delete copy follow the interface language; the welcome column keeps its single identity." },
    "web/locales/en.json": { before: ["conversation-approval-1280-dark", "model-picker-1280-dark"], after: ["conversation-approval-1280-dark", "model-picker-1280-dark", "zh-model-picker-390-dark"], note: "New English keys for the conversation, approvals, model picker, command surface and count plurals; the after captures prove the English launch and the zh launch prove parity." },
    "web/locales/zh-CN.json": { before: ["conversation-approval-1280-dark"], after: ["zh-conversation-1280-dark", "zh-model-picker-390-dark", "zh-conversation-tools-1280-dark"], note: "Chinese copy preserved (existing TUI assertions unchanged); zh screenshots cover the transcript, tools and picker." },
    "web/src/data/attachments.ts": { before: ["conversation-approval-1280-dark"], after: ["conversation-approval-1280-dark", "zh-conversation-1280-dark"], note: "Local-degradation and refusal reasons follow the interface language; the attachment line and its delivery note are visible on the approval session." },
    "web/src/data/attachment-link.ts": { before: ["conversation-approval-1280-dark"], after: ["conversation-approval-1280-dark"], note: "Same-origin/refusal sentences follow the interface language; the attachment row's download path is covered by the attachment TUI suite." },
    "web/src/screens/attachment-row.tsx": { before: ["conversation-approval-1280-dark"], after: ["conversation-approval-1280-dark", "zh-conversation-1280-dark"], note: "Attachment states, thumbnail labels, download and a11y copy are localized; the approval session's demo-shot.png line shows the English and Chinese faces." },
    "web/src/data/commands.ts": { before: ["conversation-approval-1280-dark"], after: ["conversation-approval-1280-dark"], note: "Command source/status/availability/error words and the destructive approval question are localized; fixture has no command invocation row, so the pure tests and command TUI suite cover the row itself." },
    "web/src/data/http.ts": { before: ["state-error-1280-dark"], after: ["state-error-1280-dark", "conversation-failed-1280-dark"], note: "Refusal sentences follow locale; a 503 detail that already names service unavailability is not prefixed twice." },
    "web/src/data/model-catalog.ts": { before: ["model-picker-1280-dark", "conversation-status-1280-dark"], after: ["model-picker-1280-dark", "conversation-status-1280-dark"], note: "Price/window facts read through t(): free/undeclared and price labels follow the interface language; the picker and status pane show the result." },
    "web/src/data/wire.ts": { before: ["conversation-tools-1280-dark", "conversation-status-1280-dark"], after: ["conversation-tools-1280-dark", "conversation-status-1280-dark"], note: "formatTime follows the interface language (Just now / N min ago / month-day) and model facts/reasoning are localized." },
    "web/src/screens/command-invocation.tsx": { before: ["conversation-approval-1280-dark"], after: ["conversation-approval-1280-dark"], note: "The command row's labels, status/source a11y, result/error copy and copy actions are localized; the fixture has no command row, covered by command TUI tests." },
    "web/src/screens/books/shell.tsx": { before: ["workspace-list-390-dark", "workspace-welcome-390-dark"], after: ["workspace-list-390-dark", "workspace-welcome-390-dark"], note: "The phone tab bar's More trigger rests on muted ink like every unselected chapter while its sheet is closed (#458); selected chapters keep the brand ink." },
    "web/src/screens/command-palette.tsx": { before: ["command-palette-1280-dark", "command-palette-390-light"], after: ["command-palette-1280-dark", "command-palette-390-light"], note: "Palette groups, rows, search placeholder, loading and empty copy follow the interface language; the English capture has no hard-coded Chinese row labels." },
    "web/src/screens/composer.tsx": { before: ["conversation-approval-1280-dark", "workspace-welcome-390-dark"], after: ["conversation-approval-1280-dark", "workspace-welcome-390-dark", "conversation-status-1280-dark"], note: "Queue count uses English singular at one; command-path flashes are localized; the narrow busy toolbar is one row with icon-only Stop, and Stop stays secondary while Send is the only filled primary." },
    "web/src/screens/conversation.tsx": { before: ["conversation-approval-1280-dark", "conversation-status-1280-dark"], after: ["conversation-approval-1280-dark", "conversation-status-1280-dark", "conversation-failed-1280-dark"], note: "Reconnect/read-only/keyboard copy is localized, the loading face is row-shaped, and the panel keeps its clip box and dock geometry." },
    "web/src/screens/messages.tsx": { before: ["conversation-approval-1280-dark", "conversation-tools-1280-dark"], after: ["conversation-approval-1280-dark", "conversation-tools-1280-dark", "approval-answered-1280-dark", "approval-narrow-1280-dark", "conversation-failed-1280-dark"], note: "One bounded decision board with five states; the pause hint stacks under its button when the status pane narrows the board; the failed turn keeps its reason only in the failure card; transcript hierarchy and the evidence-only activity spine; all visible copy keyed." },
    "web/src/screens/model-picker.tsx": { before: ["model-picker-1280-dark", "model-picker-390-dark"], after: ["model-picker-1280-dark", "model-picker-390-dark", "zh-model-picker-390-dark"], note: "Chip a11y/empty state, dialog facts and reset are localized; the effective model (session choice or tenant default) is highlighted with its badge; the 390 facts line is a labelled button with a chevron." },
    "web/src/screens/session-status-pane.tsx": { before: ["conversation-status-1280-dark"], after: ["conversation-status-1280-dark"], note: "Tool/deliverable/plugin counts use English singular at one; the pane reports 1 call for the approval session." },
    "web/src/screens/tool-families.ts": { before: ["conversation-tools-1280-dark"], after: ["conversation-tools-1280-dark", "zh-conversation-tools-1280-dark"], note: "Tool family names, summaries and details follow the interface language; the expanded tools capture shows the family/count rows." },
    "web/src/screens/work-navigation.tsx": { before: ["workspace-list-390-dark", "state-loading-1280-dark"], after: ["workspace-list-390-dark", "state-loading-1280-dark", "state-permission-390-dark"], note: "Bot group counts use English singular at one; the loading face is row-shaped; Chinese tabs read 智能体/项目/会话; the permission face names the admin next step and no raw permission key." },
    "web/src/surfaces/registry.ts": { before: ["model-picker-1280-dark"], after: ["model-picker-1280-dark", "model-picker-390-dark"], note: "Surface labels/facts and cross-surface switch reasons follow the interface language while the stable Chinese descriptor table stays for existing tests." },
    "web/src/ui/kit/layout/composer-dock.tsx": { before: ["workspace-welcome-1280-dark", "workspace-welcome-390-dark"], after: ["workspace-welcome-1280-dark", "workspace-welcome-390-dark"], note: "The welcome/draft dock keeps the same 16px bottom inset as the conversation dock; the 390 welcome shot proves it no longer sits flush on the bottom bar." },
    "web/src/ui/locale.ts": { before: ["conversation-status-1280-dark", "workspace-list-390-dark"], after: ["conversation-status-1280-dark", "workspace-list-390-dark"], note: "tCount() selects the English singular key at exactly one; the status pane and Bot group counts show it." },
    "web/src/ui/turn-error.ts": { before: ["conversation-failed-1280-dark"], after: ["conversation-failed-1280-dark"], note: "Failed-turn summaries are localized while the provider text stays in the detail fold; rate-limit wording is tested in both languages." },
  };
  const audit = [];
  for (const file of changed) {
    const kind = /\.test\.|\.harness\./.test(file) ? "test" : "visual";
    if (kind === "test") {
      results.changedTestFiles.push(file);
      continue;
    }
    const entry = mapping[file];
    if (!entry) {
      results.uncovered.push(file);
      audit.push({ file, kind: "uncovered", before: [], after: [], note: "No audit mapping" });
      continue;
    }
    const beforeShots = entry.before.filter((name) => shotIndex.has(`before/${name}.png`));
    const afterShots = entry.after.filter((name) => shotIndex.has(`after/${name}.png`));
    const ok = beforeShots.length === entry.before.length && afterShots.length === entry.after.length && beforeShots.length > 0 && afterShots.length > 0;
    if (!ok) {
      results.uncovered.push(file);
      audit.push({ file, kind: "uncovered", before: beforeShots, after: afterShots, note: "Mapped screenshot missing" });
      continue;
    }
    audit.push({
      file, kind: "visual",
      before: beforeShots.map((n) => `before/${n}.png`),
      after: afterShots.map((n) => `after/${n}.png`),
      note: entry.note,
    });
  }
  results.fileAudit = audit;
}

function buildChecks() {
  const b = results.observations.before ?? {};
  const a = results.observations.after ?? {};
  const themes = ["dark", "light"];
  check("after: zero console/page errors", (results.consoleErrors.after ?? []).length === 0, (results.consoleErrors.after ?? []).length);
  check("before: zero console/page errors", (results.consoleErrors.before ?? []).length === 0, (results.consoleErrors.before ?? []).length);
  check("after: zero horizontal overflow across all shots", results.overflow.filter((o) => o.phase === "after").length === 0, results.overflow.filter((o) => o.phase === "after").length);
  // Approval board: one bounded panel, English state title, 56px option rows.
  for (const vp of ["1280", "390"]) {
    for (const theme of themes) {
      const x = a[`approval${vp}-${theme}`] ?? {};
      check(`after: approval board is a bounded panel (${vp}/${theme})`, x.borderWidth === "1px" && parseFloat(x.borderRadius) >= 16, { border: x.borderWidth, radius: x.borderRadius, card: x.card });
      check(`after: approval state title is English (${vp}/${theme})`, x.title === "Needs your confirmation" && x.englishChrome?.newChinese === false, { title: x.title, before: b[`approval${vp}-${theme}`]?.title });
      check(`after: approval options keep the 56px floor (${vp}/${theme})`, (x.options ?? []).length === 3 && x.options.every((row) => row.height >= 56), x.options);
      check(`after: approval card stays inside the viewport (${vp}/${theme})`, !!x.card && x.card.x >= 0 && x.card.right <= (vp === "390" ? 390 : 1280), x.card);
      check(`after: open approval states the decision consequence (${vp}/${theme})`, (x.risk ?? "").length > 0, x.risk);
      const ans = a[`answered${vp}-${theme}`] ?? {};
      check(`after: answered approval states the recorded consequence (${vp}/${theme})`, ans.answered === true && ans.noteVisible === true, ans);
    }
  }
  // Conversation chrome and tool evidence.
  for (const vp of ["1280", "390"]) {
    for (const theme of themes) {
      const t = a[`tools${vp}-${theme}`] ?? {};
      check(`after: tool work is summarized in English (${vp}/${theme})`, t.summary === true && t.zhSummary === false, { before: b[`tools${vp}-${theme}`], after: t });
      check(`after: tool result/args headings are localized (${vp}/${theme})`, t.result === true && t.args === true, { result: t.result, args: t.args });
      const x = a[`approval${vp}-${theme}`] ?? {};
      check(`after: transcript run summary/dock copy is English (${vp}/${theme})`, t.runSummary === true && x.englishChrome?.copyAnswer === true && x.englishChrome?.zhCopyAnswer === false, { tools: t, chrome: x.englishChrome });
      const f = a[`failed${vp}-${theme}`] ?? {};
      check(`after: failed-turn banner is localized (${vp}/${theme})`, f.banner === true && f.title === true && f.rateLimited === true && f.zhTitle === false, { before: b[`failed${vp}-${theme}`], after: f });
      check(`after: failed turn keeps one reason place (${vp}/${theme})`, f.inlineSelfReference === false && f.failedRow === true && f.reasonCount === 1, f);
    }
  }
  // Model picker English facts and reset flow.
  for (const vp of ["1280", "390"]) {
    for (const theme of themes) {
      const p = a[`modelPicker${vp}-${theme}`] ?? {};
      check(`after: model picker facts are English (${vp}/${theme})`, p.hasThisSession === true && p.hasTenant === true && p.hasReset === true && p.hasReasoning === true && p.hasZhCurrent === false, { before: b[`modelPicker${vp}-${theme}`], after: p });
      check(`after: model picker highlights the effective model (${vp}/${theme})`, p.currentRows === 1 && (p.currentBadge === "Tenant default" || p.currentBadge === "Current"), { badge: p.currentBadge, rows: p.currentRows });
      if (vp === "390") {
        check(`after: 390 model facts line is a labelled entry (${theme})`, p.entryIsButton === true, p.entryIsButton);
      }
      check(`after: model picker facts stay inside the dialog (${vp}/${theme})`, p.factsInside === true, p);
    }
  }
  // 1280 status pane: one tool call is "1 call" (not "1 calls").
  for (const theme of themes) {
    const sb = a[`statusBusy1280-${theme}`] ?? {};
    check(`after: status pane says "1 call" at one tool call (${theme})`, sb.oneCall === true && sb.oneCalls === false, { before: b[`statusBusy1280-${theme}`]?.statusText, after: sb.statusText });
    check(`after: status-pane open + busy keeps Send inside the composer (${theme})`, !!sb.send && !!sb.composer && sb.send.x >= sb.composer.x - 1 && sb.send.right <= sb.composer.right + 1 && sb.send.bottom <= sb.composer.bottom + 1, { before: b[`statusBusy1280-${theme}`], after: sb });
    check(`after: status-pane toggle stays reachable while the pane is open (${theme})`, !!sb.paneToggle && sb.paneToggle.w > 0 && sb.paneToggle.right <= 1280 && sb.paneToggle.bottom <= 900, { after: sb.paneToggle });
    check(`after: narrow busy placeholder ends above Queue/Guide (#457) (${theme})`, !!sb.placeholder && !!sb.mode && sb.placeholder.bottom <= sb.mode.y + 1, { placeholder: sb.placeholder, mode: sb.mode, text: sb.placeholderText });
    check(`after: narrow approval board states risk and stacks the pause hint (${theme})`, (sb.risk ?? "").length > 0 && !!sb.pauseButton && !!sb.pauseHint && sb.pauseHint.y >= sb.pauseButton.y + sb.pauseButton.h - 2, { risk: sb.risk, button: sb.pauseButton, hint: sb.pauseHint, board: sb.board });
    const c390 = a[`composer390-${theme}`] ?? {};
    check(`after: 390 busy composer keeps one action row and stays under 20% height (${theme})`, c390.oneRow === true && (c390.viewportShare ?? 1) <= 0.2 && (c390.modeText ?? "").length > 0, c390);
    const perm = a[`statePermission-390-${theme}`] ?? {};
    check(`after: 390 permission face is one navigation, names the next step, hides the raw key (${theme})`, perm.workNavCount === 1 && perm.namesNextStep === true && perm.leaksRawKey === false, perm);
    const empty390 = String(a[`conversationStateEmpty-390-${theme}`] ?? "").replace(/\u00a0/g, " ");
    check(`after: 390 conversation empty face is the welcome (${theme})`, empty390.includes("Start with one thing"), empty390.slice(0, 120));
  }
  check("after: Bot group counts use English singular at one", (a["workspace390bots-dark"]?.botCounts ?? []).includes("1 item") && !(a["workspace390bots-dark"]?.botCounts ?? []).includes("1 items"), { before: b["workspace390bots-dark"]?.botCounts, after: a["workspace390bots-dark"]?.botCounts });
  // Welcome: English title does not orphan a word; composer bottom inset.
  for (const theme of themes) {
    const w = a[`workspace390welcome-${theme}`] ?? {};
    check(`after: 390 welcome composer keeps its bottom inset (${theme})`, !!w.composer && !!w.panel && w.panel.bottom - w.composer.bottom >= 12, { before: b[`workspace390welcome-${theme}`], after: w });
    check(`after: 390 welcome suggestions stay inside the gutter (${theme})`, !!w.suggestion && w.suggestion.x >= 20 && w.suggestion.right <= 371, w.suggestion);
  }
  for (const vp of ["1280", "390"]) {
    for (const theme of themes) {
      const p = a[`palette${vp}-${theme}`] ?? {};
      check(`after: command palette rows are English (${vp}/${theme})`, p.hasOpenSettings === true && p.hasZhOpenSettings === false, { before: b[`palette${vp}-${theme}`], after: p });
    }
  }
  const welcomeTitle1280 = a.workspace1280?.englishCopy?.titleLines;
  check("after: English welcome title is one line at 1280 (real geometry)", welcomeTitle1280?.lines === 1 && welcomeTitle1280?.lastWidth > 0 && String(welcomeTitle1280?.text ?? "").replace(/\u00a0/g, " ").includes("Start with one thing"), welcomeTitle1280);
  for (const theme of themes) {
    const title390 = a[`workspace390welcome-${theme}`]?.title;
    check(`after: English welcome title has no orphan line at 390 (${theme})`, title390?.lines === 1 && title390?.lastWidth > 0 && String(title390?.text ?? "").replace(/\u00a0/g, " ").includes("Start with one thing"), title390);
  }
  // zh parity.
  check("after: zh conversation chrome stays Chinese", a.zhConversation?.hasApprovalTitle === true && a.zhConversation?.hasEnglishTitle === false, a.zhConversation);
  check("after: zh model picker stays Chinese", a.zhModelPicker390?.thisSession === true && a.zhModelPicker390?.english === false, a.zhModelPicker390);
  // Loading skeleton is row-shaped: several cells per placeholder row.
  for (const vp of ["1280", "390"]) {
    const l = a[`stateLoading-${vp}-dark`] ?? {};
    check(`after: work loading skeleton is row-shaped (${vp})`, l.skeleton === true && (l.loadingChildren ?? 0) >= 9, l);
  }
  const failed = results.checks.filter((c) => !c.ok);
  check("after: all checks passed", failed.length === 0, failed.map((c) => c.name));
}

function renderHtml(report) {
  const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
  const img = (rel, alt) => `<figure><a href="./${esc(rel)}"><img loading="lazy" src="./${esc(rel)}" alt="${esc(alt)}"></a><figcaption>${esc(rel)}</figcaption></figure>`;
  const shotsBy = (phase, prefix) => report.shots.filter((s) => s.phase === phase && s.name.startsWith(prefix));
  const stateNames = ["state-loading", "state-empty", "state-error", "state-permission", "state-success"];
  const routePairs = [
    ["Workspace welcome (1280)", "workspace-welcome-1280"],
    ["Workspace list (390)", "workspace-list-390"],
    ["Conversation · approval board (1280)", "conversation-approval-1280"],
    ["Conversation · tools expanded (1280)", "conversation-tools-1280"],
    ["Conversation · failed turn (1280)", "conversation-failed-1280"],
    ["Approval · answered (1280)", "approval-answered-1280"],
        ["Command palette (1280)", "command-palette-1280"],
    ["Model picker (1280)", "model-picker-1280"],
    ["Conversation + status pane (1280)", "conversation-status-1280"],
    ["Conversation · approval board (390)", "conversation-approval-390"],
    ["Model picker (390)", "model-picker-390"],
    ["Settings regression (1280)", "settings-1280"],
    ["Board regression (1280)", "board-1280"],
  ];
  const pairRow = ([label, prefix]) => {
    const before = shotsBy("before", prefix).map((s) => s.path);
    const after = shotsBy("after", prefix).map((s) => s.path);
    return `<section class="pair"><h3>${esc(label)}</h3><div class="grid2">
      <div><h4>before</h4><div class="thumbs">${before.map((p) => img(p, `before ${label}`)).join("") || "<p>—</p>"}</div></div>
      <div><h4>after</h4><div class="thumbs">${after.map((p) => img(p, `after ${label}`)).join("") || "<p>—</p>"}</div></div>
    </div></section>`;
  };
  const stateGrid = stateNames.map((state) => {
    const after = report.shots.filter((s) => s.phase === "after" && s.name.startsWith(state)).map((s) => s.path);
    const before = report.shots.filter((s) => s.phase === "before" && s.name.startsWith(state)).map((s) => s.path);
    return `<section class="pair"><h3>${esc(state)}</h3><div class="grid2">
      <div><h4>before</h4><div class="thumbs">${before.map((p) => img(p, `${state} before`)).join("") || "<p>—</p>"}</div></div>
      <div><h4>after</h4><div class="thumbs">${after.map((p) => img(p, `${state} after`)).join("")}</div></div>
    </div></section>`;
  }).join("");
  const zhShots = report.shots.filter((s) => s.phase === "after" && s.name.startsWith("zh-")).map((s) => img(s.path, s.name)).join("");
  const obsKeys = new Set([...Object.keys(report.observations.before ?? {}), ...Object.keys(report.observations.after ?? {})]);
  const obsRows = [...obsKeys].map((k) => `<tr><td><code>${esc(k)}</code></td><td><code>${esc(JSON.stringify(report.observations.before?.[k]))}</code></td><td><code>${esc(JSON.stringify(report.observations.after?.[k]))}</code></td></tr>`).join("");
  const checkRows = report.checks.map((c) => `<tr class="${c.ok ? "ok" : "fail"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${esc(c.name)}</td><td><code>${esc(JSON.stringify(c.actual))}</code></td></tr>`).join("");
  const auditRows = report.fileAudit.map((f) => `<tr class="${f.kind === "uncovered" ? "fail" : ""}">
    <td><code>${esc(f.file)}</code></td><td>${esc(f.kind)}</td>
    <td>${f.before.map((p) => `<a href="./${esc(p)}">${esc(p.split("/").pop())}</a>`).join("<br>") || "—"}</td>
    <td>${f.after.map((p) => `<a href="./${esc(p)}">${esc(p.split("/").pop())}</a>`).join("<br>") || "—"}</td>
    <td>${esc(f.note)}</td></tr>`).join("");
  const passCount = report.checks.filter((c) => c.ok).length;
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel UI overhaul · Slice 2 evidence</title>
<style>
  :root{--bg:#141816;--panel:#1c221e;--ink:#e7ece7;--muted:#9eaea1;--line:#344038;--ok:#9ccfa9;--bad:#ec928b;--brand:#b5d8bf}
  *{box-sizing:border-box} body{margin:0;background:var(--bg);color:var(--ink);font:14px/1.6 system-ui,-apple-system,"PingFang SC",sans-serif}
  main{max-width:1280px;margin:0 auto;padding:32px 24px 80px} h1{font-size:28px;margin:0 0 8px} h2{font-size:20px;margin:40px 0 12px;border-bottom:1px solid var(--line);padding-bottom:8px} h3{font-size:15px;margin:20px 0 8px} h4{font-size:12px;color:var(--muted);margin:0 0 6px;text-transform:uppercase;letter-spacing:.4px}
  code{font:12px ui-monospace,Menlo,monospace;color:#cfe3d4;word-break:break-word} .muted{color:var(--muted)} .ok{color:var(--ok)} .fail{color:var(--bad)}
  .cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px;margin:16px 0}.card{background:var(--panel);border:1px solid var(--line);border-radius:10px;padding:12px}.card b{display:block;font-size:22px}
  table{width:100%;border-collapse:collapse;margin:8px 0 16px;font-size:12px} th,td{border-bottom:1px solid var(--line);padding:8px 6px;text-align:left;vertical-align:top} th{color:var(--muted);font-weight:500}
  .thumbs{display:flex;flex-wrap:wrap;gap:10px} figure{margin:0;width:calc(50% - 5px);min-width:180px} figure img{width:100%;border:1px solid var(--line);border-radius:8px;background:#000;display:block} figcaption{font:11px ui-monospace,monospace;color:var(--muted);margin-top:4px}
  .pair{background:var(--panel);border:1px solid var(--line);border-radius:10px;padding:14px;margin:12px 0}.grid2{display:grid;grid-template-columns:1fr 1fr;gap:16px}
  @media (max-width:820px){.grid2{grid-template-columns:1fr} figure{width:100%}}
</style></head><body><main>
<h1>Keel Studio · Slice 2 evidence</h1>
<p class="muted">change <code>${esc(report.change)}</code> · issue #${esc(report.issue)} · ${esc(report.generatedAt)} · base <code>${esc(report.baseCommit)}</code> · code <code>${esc(report.codeCommit)}</code></p>
<div class="cards">
  <div class="card"><span class="muted">checks</span><b class="${passCount === report.checks.length ? "ok" : "fail"}">${passCount}/${report.checks.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b class="${report.uncovered.length ? "fail" : "ok"}">${report.uncovered.length}</b></div>
  <div class="card"><span class="muted">console errors</span><b class="${(report.consoleErrors.before ?? []).length + (report.consoleErrors.after ?? []).length ? "fail" : "ok"}">${(report.consoleErrors.before ?? []).length + (report.consoleErrors.after ?? []).length}</b></div>
  <div class="card"><span class="muted">overflow</span><b class="${report.overflow.length ? "fail" : "ok"}">${report.overflow.length}</b></div>
  <div class="card"><span class="muted">shots</span><b>${report.shots.length}</b></div>
</div>
<p class="muted">before build <code>${esc(report.packages.before.sha256.slice(0, 16))}…</code> (${report.packages.before.files} files) · after build <code>${esc(report.packages.after.sha256.slice(0, 16))}…</code> (${report.packages.after.files} files). Packaged web builds driven by headless Chrome over CDP; fixture transport (<code>?fixture=1</code>), no live service, no native device.</p>

<h2>1. Checks</h2>
<table><thead><tr><th>result</th><th>check</th><th>actual</th></tr></thead><tbody>${checkRows}</tbody></table>

<h2>2. Before / after — 1280×900 &amp; 390×844, dark/light</h2>
${routePairs.map(pairRow).join("")}

<h2>3. Five states (after, with before for comparison)</h2>
${stateGrid}

<h2>4. Chinese interface (after)</h2>
<div class="thumbs">${zhShots}</div>

<h2>5. Observations</h2>
<table><thead><tr><th>key</th><th>before</th><th>after</th></tr></thead><tbody>${obsRows}</tbody></table>

<h2>6. Per-file audit (changed production files)</h2>
<table><thead><tr><th>file</th><th>kind</th><th>before</th><th>after</th><th>note</th></tr></thead><tbody>${auditRows}</tbody></table>
<p class="ok">UNCOVERED = ${report.uncovered.length}${report.uncovered.length ? " · " + esc(report.uncovered.join(", ")) : ""}</p>
<p class="muted">Changed test files (locale pins + regression assertions; this list is not the full test run — full TUI shard files and CI run results are in the PR body and tasks.md): ${esc((report.changedTestFiles || []).join(", "))}</p>

<h2>7. Scope and honest boundaries</h2>
<ul class="muted">
  <li>Before/after are real packaged web builds: before = <code>${esc(report.baseRef)}</code> baseline, after = this change's worktree build.</li>
  <li>States use existing fixture knobs only: <code>?delay</code> (loading), real search query (empty), <code>?fail=navigation</code> (error), <code>?permission=session-denied</code> (permission), default fixture (success).</li>
  <li>Not claimed: live server reachability, native window material/menus/tray, real device/touch hardware; fixture user content (titles, bot names) stays verbatim in both languages; fixture error reason is localized and contains no "fixture" wording.</li>
  <li>English coherence verified in this slice: conversation transcript (status, time, thinking, tool families/counts, result/args), approval board (title, countdown, options, submit/skip, answered), failure banner, model picker (chip, current/tenant, reset, reasoning, error/empty), status-pane counts and composer chrome. Fixture user content stays verbatim.</li>
  <li>Approval five states: open (default), submitting (delayed fixture write), success (answered), plus read-only/timeout from the TUI/visibility suites and the decision state machine. Empty is the batch-question fallback; permission is the read-only note when the session is frozen or the embed is read-only.</li>
  <li>Deferred to later slices (recorded in tasks.md): Projects deep list/Project form, Board/Bots/Teams/Settings content redesigning. Settings/Board shots are unchanged regression context only.</li>
  <li><strong>Known baseline issue out of scope</strong>: at 1280 without <code>session.read</code> the baseline renders WorkNavigation in both sidebar and main (duplicate permission face). Slice 1 evidence recorded it; this slice does not fix it and does not claim permission-state pass evidence.</li>
  <li><strong>Known baseline issue out of scope</strong>: at 1280 without <code>session.read</code> the baseline renders WorkNavigation in both sidebar and main (duplicate permission face). ABC confirmed it pre-exists on <code>f72f4caa</code>; this slice does not fix it and does not claim permission-state pass evidence.</li>
  <li>Alpha hosting note: static alpha hosting has no SPA fallback for direct deep links like <code>/settings</code> or <code>/board</code>; start from the root and navigate (source behavior is not affected).</li>
</ul>
</main></body></html>`;
}

async function runPhase(phase, distDir, baseUrl, cdpPort, doZh) {
  const chrome = await new Chrome(cdpPort).start();
  try {
    if (phase === "before" || phase === "after") {
      if (!args.includes("--skip-routes")) await captureRoutes(chrome, phase, baseUrl);
      await captureStates(chrome, phase, baseUrl);
    }
    if (doZh) await captureZh(chrome, baseUrl);
  } finally {
    results.consoleErrors[phase] = [...chrome.errors];
    await chrome.close();
  }
}

(async () => {
  if (!beforeArg || !afterArg) throw new Error("usage: capture.mjs --before <dist> --after <dist> [--out dir] [--base ref]");
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });
  const beforeDist = resolveBuild(beforeArg);
  const afterDist = resolveBuild(afterArg);
  const beforePort = 13724;
  const afterPort = 13725;
  await startStatic(beforeDist, beforePort);
  await startStatic(afterDist, afterPort);
  results.packages = {
    before: { path: beforeDist, ...packageHash(beforeDist) },
    after: { path: afterDist, ...packageHash(afterDist) },
  };
  results.baseRef = baseRef;
  results.baseCommit = runGit(`rev-parse ${baseRef}`);
  results.beforeBuildCommit = arg("before-commit", results.baseCommit);
  results.codeCommit = runGit("rev-parse HEAD");
  results.sourceDirtyAtCapture = runGit("status --porcelain -- web design openspec/changes/keel-ui-overhaul-slice2/specs openspec/changes/keel-ui-overhaul-slice2/proposal.md openspec/changes/keel-ui-overhaul-slice2/tasks.md").length > 0;
  results.before = { dist: beforeDist, sha256: results.packages.before.sha256 };
  results.after = { dist: afterDist, sha256: results.packages.after.sha256 };
  try {
    log("capturing before…");
    await runPhase("before", beforeDist, `http://127.0.0.1:${beforePort}`, 9374, false);
    log("capturing after…");
    await runPhase("after", afterDist, `http://127.0.0.1:${afterPort}`, 9375, true);
  } finally {
    for (const server of servers) { try { server.close(); } catch { /* closed */ } }
  }
  // File audit & checks are computed after all shots exist.
  const shotIndex = new Set(results.shots.map((s) => s.path));
  buildFileAudit(shotIndex);
  buildChecks();
  const failed = results.checks.filter((c) => !c.ok);
  const report = { ...results, pass: failed.length === 0 && results.uncovered.length === 0 && results.overflow.length === 0 && (results.consoleErrors.before?.length ?? 0) === 0 && (results.consoleErrors.after?.length ?? 0) === 0 };
  writeFileSync(path.join(outDir, "report.json"), JSON.stringify(report, null, 2) + "\n");
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  const readme = `# Keel Studio · Slice 2 evidence (${report.generatedAt.slice(0, 10)})

- change: \`${report.change}\` · issue #${report.issue} · ${report.slice}
- base: \`${report.baseRef}\` @ \`${report.baseCommit}\` · before build: \`${report.beforeBuildCommit}\` · code: \`${report.codeCommit}\` · sourceDirtyAtCapture: \`${report.sourceDirtyAtCapture}\`
- before package: \`${report.packages.before.sha256}\` (${report.packages.before.files} files)
- after package: \`${report.packages.after.sha256}\` (${report.packages.after.files} files)
- checks: **${report.checks.filter((c) => c.ok).length}/${report.checks.length}** · shots: **${report.shots.length}** · UNCOVERED: **${report.uncovered.length}** · console errors: before ${(report.consoleErrors.before ?? []).length} / after ${(report.consoleErrors.after ?? []).length} · overflow: ${report.overflow.length}
- report: [report.html](./report.html) · machine JSON: [report.json](./report.json)

## Regenerate

\`\`\`bash
# before = package from origin/main baseline; after = package from this branch
node openspec/changes/keel-ui-overhaul-slice2/evidence/capture.mjs \
  --before /tmp/keel-slice2/before --after /tmp/keel-slice2/after \
  --out openspec/changes/keel-ui-overhaul-slice2/evidence/${path.basename(outDir)}
\`\`\`

The script starts its own loopback static servers, drives headless Chrome over CDP for
1280×900 / 390×844 × dark/light, the five workspace states, and the zh-CN launch, and fails
when any check fails, any console/page error or horizontal overflow is seen, or a changed
production file is unmapped (UNCOVERED ≠ 0). Fixture user content stays verbatim; no live
backend, native window or device is claimed.

English coherence verified in this slice covers the conversation transcript, approval
board, failure banner, model picker and count plurals. The approval five states are open,
submitting, success, plus read-only/timeout covered by the TUI/visibility suites. Deferred
later-slice copy and layouts (Projects deep list/Project form, Board/Bots/Teams/Settings
content) are listed in \`tasks.md\`. Known baseline issue out of scope: 1280 permission
state renders the work navigation twice without session.read (pre-exists baseline; not
claimed fixed). The changed-test-file list above is only this PR's touched tests; full test
and CI-run results live in the PR body / tasks.md. Static alpha hosting has no SPA deep-link
fallback: start from the root and navigate.
`;
  writeFileSync(path.join(outDir, "README.md"), readme);
  log(`report: ${path.join(outDir, "report.html")}`);
  log(`checks ${report.checks.filter((c) => c.ok).length}/${report.checks.length} · UNCOVERED=${results.uncovered.length} · shots ${report.shots.length} · consoleErrors before=${(report.consoleErrors.before ?? []).length} after=${(report.consoleErrors.after ?? []).length} · overflow=${report.overflow.length}`);
  if (!report.pass) {
    console.error("evidence gate failed", { failed: failed.map((c) => c.name), uncovered: results.uncovered, overflow: results.overflow, consoleErrors: results.consoleErrors });
    process.exitCode = 1;
  }
})().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
