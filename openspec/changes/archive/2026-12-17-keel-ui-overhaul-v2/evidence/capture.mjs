#!/usr/bin/env node
// Evidence generator for change keel-ui-overhaul-v2 (issue #228, Slice 1).
// Drives real packaged web builds (before = origin/main baseline, after = this
// change) through headless Chrome over CDP, captures 1280×900 / 390×844 across
// dark/light, the five workspace states, and the zh-CN interface, then writes
// a script-generated report (report.json / report.html) with a per-file audit.
//
// Usage:
//   node openspec/changes/keel-ui-overhaul-v2/evidence/capture.mjs \
//     --before /tmp/keel-v2/before --after /tmp/keel-v2/after \
//     [--out openspec/changes/keel-ui-overhaul-v2/evidence/20261217-studio-shell] \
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
const outDir = path.resolve(REPO, arg("out", "openspec/changes/keel-ui-overhaul-v2/evidence/20261217-studio-shell"));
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

const results = {
  change: "keel-ui-overhaul-v2",
  slice: "Slice 1 · Studio shell & workspace",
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
                hasWelcome: text.includes("Start with one thing"),
                hasZhNewProject: text.includes("新建项目"),
                hasZhSearch: text.includes("搜索工作"),
                hasZhWaiting: text.includes("等待确认"),
                hasZhRunning: text.includes("运行中"),
                hasNoMessages: text.includes("No messages yet"),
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
          };
        })()`);
        await shot(chrome, phase, `workspace-list-390-${theme}`);
        observe(phase, `workspace390list-${theme}`, facts);
        await chrome.click('[data-testid="session-row-demo-empty"]');
        await chrome.wait("document.querySelector('[data-testid=conversation-welcome]')");
        const welcome390 = await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
          return { composer: rect('[data-testid="composer-surface"]'), suggestion: rect('[data-testid="conversation-welcome-suggestion-1"]') };
        })()`);
        observe(phase, `workspace390welcome-${theme}`, welcome390);
        await shot(chrome, phase, `workspace-welcome-390-${theme}`);
      }
      // ── Conversation + status pane ───────────────────────────────────────
      await openWorkspace(chrome, baseUrl);
      await ensureTheme(chrome, theme);
      await chrome.click('[data-testid="session-row-demo-approval"]');
      await chrome.wait("document.querySelector('[data-testid=conversation-panel]')");
      await chrome.wait("document.querySelector('[data-testid=workspace-header]')");
      await pause(250);
      await shot(chrome, phase, `conversation-${vp.name}-${theme}`);
      const convo = await chrome.evaluate(`(() => {
        const q = (s) => document.querySelector(s);
        const crumb = q('[data-testid="system-bar-breadcrumb"]')?.innerText.trim() || "";
        const composer = document.querySelector('[data-testid="composer-surface"]');
        const r = composer?.getBoundingClientRect();
        return {
          breadcrumb: crumb,
          composerBg: composer ? getComputedStyle(composer).backgroundColor : null,
          composerBorder: (() => { const b = composer?.querySelector(":scope > .nsh-border"); return b ? getComputedStyle(b).borderTopWidth : null; })(),
          composerShadow: composer ? getComputedStyle(composer).boxShadow : null,
          composerRect: r ? { x: r.x, y: r.y, w: r.width, h: r.height } : null,
          modelChipText: q('[data-testid="session-model-chip"]')?.innerText.trim() || "",
          headerStateText: q('[data-testid="workspace-header-state"]')?.innerText.trim() || "",
        };
      })()`);
      if (vp.name === "1280") {
        // Hover the composer: the writing surface must keep its own card face.
        if (convo.composerRect) {
          const { x, y, w, h } = convo.composerRect;
          await chrome.moveMouse(x + w - 50, y + h / 2);
          await pause(250);
          convo.composerBgAfterHover = await chrome.evaluate(`(() => { const c = document.querySelector('[data-testid="composer-surface"]'); return c ? getComputedStyle(c).backgroundColor : null; })()`);
        }
        observe(phase, `conversation1280-${theme}`, convo);
        await chrome.click('[data-testid="workspace-header-side-pane"]');
        await chrome.wait("document.querySelector('[data-testid=session-status-pane]')");
        const statusBusy = await chrome.evaluate(`(() => {
          const q = (s) => document.querySelector(s);
          const rect = (s) => { const el = q(s); if (!el) return null; const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
          return {
            paneToggle: rect('[data-testid="workspace-header-side-pane"]'),
            composer: rect('[data-testid="composer-surface"]'),
            send: rect('[data-testid="composer-send"]'),
            stop: rect('[data-testid="composer-stop"]'),
            mode: rect('[data-testid="composer-mode"]'),
            statusText: q('[data-testid="session-status-pane"]')?.innerText.trim() || "",
          };
        })()`);
        observe(phase, `statusBusy1280-${theme}`, statusBusy);
        await shot(chrome, phase, `conversation-status-1280-${theme}`);
        // After this change the pane toggle stays reachable while the pane is
        // open (state/model step aside). Baseline leaves it under the pane, so
        // only the after run closes it again.
        if (phase === "after") {
          await chrome.click('[data-testid="workspace-header-side-pane"]');
          await chrome.wait("!document.querySelector('[data-testid=session-status-pane]')");
        }
      } else {
        observe(phase, `conversation390-${theme}`, convo);
      }
      // ── Settings home ────────────────────────────────────────────────────
      await chrome.navigate(`${baseUrl}/settings?fixture=1`);
      await chrome.wait("document.querySelector('[data-testid=settings-page]')");
      await chrome.wait("document.querySelector('[data-testid=settings-home]')");
      await ensureTheme(chrome, theme);
      await shot(chrome, phase, `settings-${vp.name}-${theme}`);
      const settings = await chrome.evaluate(`(() => {
        const home = document.querySelector('[data-testid="settings-home"]');
        const rectOf = (el) => { const r = el.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) }; };
        const groups = [...document.querySelectorAll('[data-testid^="settings-home-group-"]')];
        return {
          sectionsRail: !!document.querySelector('[data-testid="settings-sections"]'),
          groupsRail: !!document.querySelector('[data-testid="settings-groups"]'),
          homeSectionEntries: home ? home.querySelectorAll('[data-testid^="settings-section-"]').length : 0,
          hasModelsEntry: !!document.querySelector('[data-testid="settings-home"] [data-testid="settings-section-models"]'),
          homeRect: home ? rectOf(home) : null,
          groupRects: groups.map((el) => ({ id: el.getAttribute("data-testid"), ...rectOf(el) })),
          groupColumns: new Set(groups.map((el) => Math.round(el.getBoundingClientRect().x))).size,
          maxGroupBottom: groups.length ? Math.max(...groups.map((el) => Math.round(el.getBoundingClientRect().bottom))) : 0,
          viewportHeight: window.innerHeight,
        };
      })()`);
      observe(phase, `settings${vp.name}-${theme}`, settings);
      // ── Board (unchanged route regression: global chrome only) ───────────
      await chrome.navigate(`${baseUrl}/board?fixture=1`);
      await chrome.wait("document.querySelector('[data-testid=board-page]')");
      await ensureTheme(chrome, theme);
      await shot(chrome, phase, `board-${vp.name}-${theme}`);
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
      observe(phase, `stateLoading-${vp.name}-${theme}`, await chrome.evaluate("({ skeleton: !!document.querySelector('[data-testid=work-navigation-loading]'), text: document.body.innerText.slice(0, 240) })"));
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
      // permission — existing fixture session.read denial
      await chrome.navigate(`${baseUrl}/?fixture=1&permission=session-denied`);
      await chrome.wait("document.querySelector('[data-testid=work-permission]')");
      await ensureTheme(chrome, theme);
      await shot(chrome, phase, `state-permission-${vp.name}-${theme}`);
      observe(phase, `statePermission-${vp.name}-${theme}`, await chrome.evaluate(`(() => ({
        workNavCount: document.querySelectorAll('[data-testid="work-navigation"]').length,
        newButtons: document.querySelectorAll('[data-testid="session-new"]').length,
        searchFields: document.querySelectorAll('[data-testid="session-search"]').length,
        modeTabs: document.querySelectorAll('[data-testid="work-mode-tabs"]').length,
        text: document.body.innerText.slice(0, 400),
      }))()`));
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
}

function runGit(command) {
  try { return execSync(`git ${command}`, { cwd: REPO, encoding: "utf8" }).trim(); } catch { return ""; }
}

function buildFileAudit(shotIndex) {
  const changed = runGit(`diff --name-only ${baseRef} -- web`).split("\n").filter(Boolean);
  const mapping = {
    "web/App.tsx": { before: ["workspace-welcome-1280-dark", "workspace-welcome-1280-light", "workspace-welcome-390-dark"], after: ["workspace-welcome-1280-dark", "workspace-welcome-1280-light", "workspace-welcome-390-dark"], note: "No open session: welcome owns the column (redundant Keel header + empty-pane toggle removed); header labels/state follow locale." },
    "web/locales/en.json": { before: ["workspace-welcome-1280-dark"], after: ["workspace-welcome-1280-dark", "zh-workspace-welcome-1280-dark"], note: "New English keys for shell/work/welcome/composer/run-state; after English and zh captures verify both." },
    "web/locales/zh-CN.json": { before: ["workspace-welcome-1280-dark"], after: ["zh-workspace-welcome-1280-dark", "zh-workspace-list-390-dark"], note: "Chinese copy preserved; zh launch screenshots." },
    "web/src/screens/books/shell.tsx": { before: ["workspace-welcome-1280-dark", "workspace-list-390-dark"], after: ["workspace-welcome-1280-dark", "workspace-list-390-dark", "zh-workspace-list-390-dark"], note: "Primary nav + phone tab bar selected state: 3px jade rail, accent fill, semibold ink." },
    "web/src/screens/composer.tsx": { before: ["conversation-1280-dark", "workspace-welcome-1280-dark"], after: ["conversation-1280-dark", "workspace-welcome-1280-dark"], note: "Composer copy keyed and localized; placeholder/hints/stop/send labels." },
    "web/src/screens/messages.tsx": { before: ["workspace-welcome-1280-dark", "workspace-welcome-390-dark"], after: ["workspace-welcome-1280-dark", "workspace-welcome-390-dark", "zh-workspace-welcome-1280-dark"], note: "Welcome composition: kicker + display headline + bordered suggestion group with 56px rows; localized." },
    "web/src/screens/session-status-pane.tsx": { before: ["conversation-status-1280-dark"], after: ["conversation-status-1280-dark"], note: "All fact labels, connection/plugin/deliverable copy keyed and localized; English launch has no Chinese status-pane text." },
    "web/src/screens/system-bar.tsx": { before: ["conversation-390-dark", "conversation-390-light"], after: ["conversation-390-dark", "conversation-390-light"], note: "390 conversation: system-bar breadcrumb keeps the chapter only (fixes 'Work > 发')." },
    "web/src/screens/work-navigation.tsx": { before: ["workspace-welcome-1280-dark", "workspace-list-390-dark", "workspace-list-390-light"], after: ["workspace-welcome-1280-dark", "workspace-list-390-dark", "workspace-list-390-light", "conversation-1280-dark"], note: "Work index: single filled New, ghost New project, icon search field, two-line rows + conditional third line, hover/focus row menu, localized copy/state/relative time." },
    "web/src/ui/kit/layout/composer-dock.tsx": { before: ["conversation-1280-dark", "conversation-1280-light"], after: ["conversation-1280-dark", "conversation-1280-light"], note: "ComposerSurface: 1px border, soft shadow, no hover repaint, focus ring kept." },
    "web/src/ui/run-state.ts": { before: ["workspace-welcome-1280-dark", "conversation-390-dark"], after: ["workspace-welcome-1280-dark", "conversation-390-dark"], note: "Locale-backed run-state/queue text for rows and header (legacy literal table retained for existing tests)." },
    "web/src/data/wire.ts": { before: ["conversation-1280-dark", "conversation-status-1280-dark"], after: ["conversation-1280-dark", "conversation-status-1280-dark"], note: "reasoningLabel() now reads locale keys (关/极简/低/中/高/极高/最大 ↔ Off/Minimal/Low/Medium/High/Extra high/Max); header chip and status pane follow the interface language." },
    "web/src/data/fixture-identity.ts": { before: ["state-error-1280-dark"], after: ["state-error-1280-dark", "state-error-390-light"], note: "Fixture navigation failure reason is localized via t() and contains no internal 'fixture' wording; mapped to the real error state." },
    "web/src/data/http.ts": { before: ["state-error-1280-dark"], after: ["state-error-1280-dark", "state-error-390-light"], note: "503 user-facing prefix follows the interface language; zh copy preserved; mapped to the error face." },
    "web/src/ui/kit/tokens.ts": { before: ["workspace-welcome-1280-dark", "workspace-list-390-dark"], after: ["workspace-welcome-1280-dark", "workspace-list-390-dark", "workspace-welcome-390-dark"], note: "Adds workshop.mobileGutter=20 / mobileMaxWidth=767 and unifies welcomeMeasure/suggestionWidth=600 with UI-V3." },
  };
  const audit = [];
  for (const file of changed) {
    const kind = /\.test\./.test(file) ? "test" : "visual";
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
  // Owner ruling 2026-12-17: 1280 permission duplicate is a known baseline issue
  // confirmed by ABC as out of scope for Slice 1; it is recorded, not claimed fixed.
  // Every shot was checked for overflow when taken; add the aggregate gate here.
  check("after: zero console/page errors", (results.consoleErrors.after ?? []).length === 0, (results.consoleErrors.after ?? []).length);
  check("before: zero console/page errors", (results.consoleErrors.before ?? []).length === 0, (results.consoleErrors.before ?? []).length);
  check("after: zero horizontal overflow across all shots", results.overflow.filter((o) => o.phase === "after").length === 0, results.overflow.filter((o) => o.phase === "after").length);
  // Workspace welcome/header
  const w = a.workspace1280 ?? {};
  check("after: redundant workspace header hidden when no session is open", w.headerPresent === false, { before: b.workspace1280?.headerPresent, after: w.headerPresent });
  check("after: work index has one filled primary action (New) and a quiet New project", !!w.sessionNewBg && w.sessionNewBg !== "rgba(0, 0, 0, 0)" && w.newProjectBg !== w.sessionNewBg, { sessionNewBg: w.sessionNewBg, newProjectBg: w.newProjectBg });
  check("after: desktop row action is hidden until hover/focus/active", w.rowMenuOpacity === "0", { before: b.workspace1280?.rowMenuOpacity, after: w.rowMenuOpacity });
  check("after: touch row keeps its action visible (390)", a["workspace390list-dark"]?.rowMenuOpacity === "1" && a["workspace390list-light"]?.rowMenuOpacity === "1", { before: b["workspace390list-dark"]?.rowMenuOpacity, after: a["workspace390list-dark"]?.rowMenuOpacity });
  check("after: welcome suggestions are 56px rows inside a bordered group", w.welcomeRows?.length === 3 && w.welcomeRows.every((r) => r.height >= 56) && w.welcomePanelBorder === "1px", { rows: w.welcomeRows, panelBorder: w.welcomePanelBorder, beforeRows: b.workspace1280?.welcomeRows });
  check("after: primary nav selected state has accent fill + semibold text", !!w.navSelected?.bg && w.navSelected.bg !== "rgba(0, 0, 0, 0)" && w.navSelected.bg !== w.navUnselected?.bg && Number(w.navSelectedText?.fontWeight) >= 600 && Number(w.navUnselectedText?.fontWeight) < 600, { selected: w.navSelected, selectedText: w.navSelectedText, unselected: w.navUnselected, unselectedText: w.navUnselectedText, before: b.workspace1280?.navSelected });
  // Composer surface
  const c = a["conversation1280-dark"] ?? {};
  check("after: composer surface has a 1px border and soft shadow", c.composerBorder === "1px" && !!c.composerShadow && c.composerShadow !== "none", { border: c.composerBorder, shadow: c.composerShadow, beforeBorder: b["conversation1280-dark"]?.composerBorder });
  check("after: composer keeps its face on hover (no hover repaint)", !!c.composerBg && c.composerBg === c.composerBgAfterHover, { before: c.composerBg, afterHover: c.composerBgAfterHover, beforePhaseHover: b["conversation1280-dark"]?.composerBgAfterHover });
  // 390 system bar breadcrumb
  for (const theme of THEMES) {
    const c390 = a[`conversation390-${theme}`] ?? {};
    check(`after: 390 conversation breadcrumb is the chapter only (${theme})`, (c390.breadcrumb === "Work" || c390.breadcrumb === "工作") && !c390.breadcrumb.includes("发布审批"), { before: b[`conversation390-${theme}`]?.breadcrumb, after: c390.breadcrumb });
  }
  check("after: zh 390 breadcrumb is the chapter only", ["工作台", "工作"].includes(a.zhBreadcrumb390) && !String(a.zhBreadcrumb390).includes("发布审批"), a.zhBreadcrumb390);
  for (const vpName of ["1280", "390"]) {
    for (const theme of THEMES) {
      const ee = a[`stateEmptyText-${vpName}-${theme}`] ?? "";
      const er = a[`stateErrorText-${vpName}-${theme}`] ?? "";
      if (vpName === "1280" && theme === "dark") {
        check("after: empty work state keeps English copy", ee.includes("No matching sessions") && !ee.includes("消息结果"), { emptyHasChinese: ee.includes("消息结果") });
      }
    }
  }
  // 390 unified gutter + chip floor (P1 vision).
  for (const [vpName, theme] of [["390", "dark"], ["390", "light"]]) {
    const l = a[`workspace390list-${theme}`] ?? {};
    const wl = a[`workspace390welcome-${theme}`] ?? {};
    const conv = a[`conversation390-${theme}`] ?? {};
    const rowX = l.row?.x ?? -1;
    const tabsX = l.tabs?.x ?? -1;
    const chipH = l.chip?.h ?? 0;
    const composerX = wl.composer?.x ?? -1;
    const composerRight = wl.composer?.right ?? 9999;
    const suggX = wl.suggestion?.x ?? -1;
    const suggRight = wl.suggestion?.right ?? 9999;
    check(`after: 390 work list tabs/rows share the 20px gutter (${theme})`, Math.abs(rowX - 20) <= 1 && Math.abs(tabsX - 20) <= 1 && (l.row?.right ?? 0) <= 371 && (l.tabs?.right ?? 0) <= 371, { row: l.row, tabs: l.tabs });
    check(`after: 390 project chip meets the 44px touch floor (${theme})`, chipH >= 44, { chip: l.chip });
    check(`after: 390 welcome suggestions use the same 20px gutter (${theme})`, suggX >= 20 && suggX <= 22 && suggRight <= 371, { suggestion: wl.suggestion });
    check(`after: 390 welcome and conversation composer share the 20px gutter (${theme})`, Math.abs(composerX - 20) <= 1 && composerRight <= 371 && Math.abs((conv.composerRect?.x ?? -1) - 20) <= 1 && (conv.composerRect?.x ?? 0) + (conv.composerRect?.w ?? 9999) <= 371, { welcomeComposer: wl.composer, conversationComposer: conv.composerRect });
  }
  // English status pane + reasoning label (ABC P1): no CJK in the status pane,
  // model chip reads "High" not "高".
  for (const theme of THEMES) {
    const sb = a[`statusBusy1280-${theme}`] ?? {};
    const statusText = (sb.statusText ?? "").replace(/\s+/g, " ");
    check(`after: English status pane facts are localized (${theme})`, statusText.length > 0 && !/[\u4e00-\u9fff]/.test(statusText) && statusText.includes("Session status") && statusText.includes("Reasoning") && statusText.includes("High"), { before: (b[`statusBusy1280-${theme}`]?.statusText ?? "").replace(/\s+/g, " ").slice(0, 160), after: statusText.slice(0, 220) });
    const c1280 = a[`conversation1280-${theme}`] ?? {};
    check(`after: English header model chip shows localized reasoning label (${theme})`, c1280.modelChipText === "DeepSeek V4.1 Flash · High" , { before: b[`conversation1280-${theme}`]?.modelChipText, after: c1280.modelChipText });
  }
  // 1280 right status pane + busy composer: Send must stay inside the surface (P1 vision).
  for (const theme of THEMES) {
    const sb = a[`statusBusy1280-${theme}`] ?? {};
    const sendOk = !!sb.send && sb.send.w > 0 && sb.send.h > 0 && !!sb.composer && sb.send.x >= sb.composer.x - 1 && sb.send.right <= sb.composer.right + 1 && sb.send.bottom <= sb.composer.bottom + 1;
    check(`after: status-pane open + busy keeps Send visible inside the composer (${theme})`, sendOk, { before: b[`statusBusy1280-${theme}`], after: sb });
    const tog = sb.paneToggle;
    check(`after: status-pane toggle stays reachable while the pane is open (${theme})`, !!tog && tog.w > 0 && tog.h > 0 && tog.right <= 1280 && tog.bottom <= 900, { before: b[`statusBusy1280-${theme}`]?.paneToggle, after: tog });
  }
  // Error face copy: English launch must not show Chinese or "fixture".
  for (const [vpName, theme] of [["1280", "dark"], ["1280", "light"], ["390", "dark"], ["390", "light"]]) {
    const et = (a[`stateErrorText-${vpName}-${theme}`] ?? "").replace(/\s+/g, " ");
    check(`after: error face copy is localized with no fixture wording (${vpName}/${theme})`, !/[\u4e00-\u9fff]/.test(et) && !/fixture/i.test(et) && et.includes("temporarily unavailable"), { before: (b[`stateErrorText-${vpName}-${theme}`] ?? "").replace(/\s+/g, " ").slice(0, 120), after: et.slice(0, 180) });
  }
  // Settings home changes were removed per Owner ruling 2026-12-17 (#381):
  // the settings page keeps its existing layout; its before/after shots are
  // unchanged regression context only and are not claimed as a redesign.
  const ec = w.englishCopy ?? {};
  check("after: English shell + welcome/work-list copy is coherent", ec.hasNewProject === true && ec.hasSearch === true && ec.hasWelcome === true && ec.hasZhNewProject === false && ec.hasZhSearch === false && ec.hasZhWaiting === false && ec.hasZhRunning === false, { before: b.workspace1280?.englishCopy, after: ec });
  // Locale observations
  check("after: zh workspace keeps Chinese copy", a.zhWelcome?.hasTitle === true && a.zhWelcome?.hasNewProject === true && a.zhWelcome?.hasSearch === true && a.zhWelcome?.hasEnglishTitle === false, a.zhWelcome);
  // State presence observations
  for (const vp of VIEWPORTS) {
    for (const theme of THEMES) {
      check(`after: loading state rendered (${vp.name}/${theme})`, a[`stateLoading-${vp.name}-${theme}`]?.skeleton === true, a[`stateLoading-${vp.name}-${theme}`]?.skeleton);
    }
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
    ["Workspace welcome (390 empty session)", "workspace-welcome-390"],
    ["Conversation (1280)", "conversation-1280"],
    ["Conversation + status pane (1280)", "conversation-status-1280"],
    ["Conversation (390)", "conversation-390"],
    ["Settings home (1280) — unchanged (Owner #381 ruling)", "settings-1280"],
    ["Settings home (390) — unchanged (Owner #381 ruling)", "settings-390"],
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
<title>Keel UI overhaul v2 · Slice 1 evidence</title>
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
<h1>Keel Studio · Slice 1 evidence</h1>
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
  <li>English coherence verified in this slice: shell, welcome/work-list (Sessions/Bots/Projects top level), right status-pane facts, header model chip reasoning label (<code>reasoningLabel</code>), and error faces. Fixture user content stays verbatim.</li>
  <li>Deferred to Slice 2/4 (recorded in tasks.md): model-picker dialog copy (<code>model-picker.tsx</code>), conversation transcript/approval card copy, Projects deep list/Project form, Board/Bots/Teams/Settings content redesigning.</li>
  <li><strong>Owner ruling 2026-12-17 (#381): settings home is unchanged in Slice 1</strong> — our earlier settings-home de-dupe/reflow was reverted; settings before/after shots are identical regression context only.</li>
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
  results.codeCommit = runGit("rev-parse HEAD");
  results.sourceDirtyAtCapture = runGit("status --porcelain -- web design openspec/changes/keel-ui-overhaul-v2/specs openspec/changes/keel-ui-overhaul-v2/proposal.md openspec/changes/keel-ui-overhaul-v2/tasks.md").length > 0;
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
  const readme = `# Keel Studio · Slice 1 evidence (${report.generatedAt.slice(0, 10)})

- change: \`${report.change}\` · issue #${report.issue} · ${report.slice}
- base: \`${report.baseRef}\` @ \`${report.baseCommit}\` · code: \`${report.codeCommit}\` · sourceDirtyAtCapture: \`${report.sourceDirtyAtCapture}\`
- before package: \`${report.packages.before.sha256}\` (${report.packages.before.files} files)
- after package: \`${report.packages.after.sha256}\` (${report.packages.after.files} files)
- checks: **${report.checks.filter((c) => c.ok).length}/${report.checks.length}** · shots: **${report.shots.length}** · UNCOVERED: **${report.uncovered.length}** · console errors: before ${(report.consoleErrors.before ?? []).length} / after ${(report.consoleErrors.after ?? []).length} · overflow: ${report.overflow.length}
- report: [report.html](./report.html) · machine JSON: [report.json](./report.json)

## Regenerate

\`\`\`bash
# before = package from origin/main baseline; after = package from this branch
node openspec/changes/keel-ui-overhaul-v2/evidence/capture.mjs \
  --before /tmp/keel-v2/before --after /tmp/keel-v2/after \
  --out openspec/changes/keel-ui-overhaul-v2/evidence/${path.basename(outDir)}
\`\`\`

The script starts its own loopback static servers, drives headless Chrome over CDP for
1280×900 / 390×844 × dark/light, the five workspace states, and the zh-CN launch, and fails
when any check fails, any console/page error or horizontal overflow is seen, or a changed
production file is unmapped (UNCOVERED ≠ 0). Fixture user content stays verbatim; no live
backend, native window or device is claimed.

English coherence verified in this slice covers shell, welcome/work-list routes, right
status-pane facts, header reasoning label and error faces. Deferred Slice 2/4 copy and
layouts (model picker dialog, conversation body, Projects deep list/Project form,
Board/Bots/Teams/Settings content) are listed in \`tasks.md\`. Owner ruling 2026-12-17:
settings home is unchanged in Slice 1. Known baseline issue out of scope: 1280 permission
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
