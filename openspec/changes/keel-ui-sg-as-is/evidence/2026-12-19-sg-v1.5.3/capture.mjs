#!/usr/bin/env node
// Evidence generator for the sg-v1.5.3 bump (keel-ui-sg-as-is).
//
// Build the two packaged app/kit/icon-matrix pairs (commands in BUILD.md), then:
//   BEFORE_APP=$WORK/before-app/Keel BEFORE_KIT=$WORK/before-kit/KitGallery \
//   BEFORE_ICONS=$WORK/before-icons/IconMatrix AFTER_APP=$WORK/after-app/Keel \
//   AFTER_KIT=$WORK/after-kit/KitGallery AFTER_ICONS=$WORK/after-icons/IconMatrix \
//   OUT=$WORK/evidence node capture.mjs
//
// It writes OUT/{before,after}/*.png and OUT/report.json. This raw output is
// input to normalize.mjs only (absolute paths + capture-row UNCOVERED); the
// checked-in deliverable report is the normalized form.
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";

const CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const STORAGE = "nsh:com.fde2e.keel:keel:appearance";
const requireEnv = (name) => {
  const value = process.env[name];
  if (!value) throw new Error(`capture: ${name} is required (see BUILD.md)`);
  return value;
};
const OUT = requireEnv("OUT");
const APP_BEFORE = requireEnv("BEFORE_APP");
const APP_AFTER = requireEnv("AFTER_APP");
const KIT_BEFORE = requireEnv("BEFORE_KIT");
const KIT_AFTER = requireEnv("AFTER_KIT");
const ICONS_BEFORE = requireEnv("BEFORE_ICONS");
const ICONS_AFTER = requireEnv("AFTER_ICONS");
const KIT_STORAGE = "nsh:com.fde2e.keel.kitgallery:keel:appearance";
const ICON_STORAGE = "nsh:com.fde2e.keel.iconmatrix:keel:appearance";
const SCREENS = [
  { id: "Board", path: "/board", wait: '[data-testid="board-page"]' },
  { id: "Records", path: "/records", wait: '[data-testid="records-head"], [data-testid="page-permission"], [data-testid="records-unavailable"]' },
  { id: "Teams", path: "/teams", wait: '[data-testid="teams-chapter"]' },
  { id: "SettingsModels", path: "/settings/models", wait: '[data-testid="settings-section-body"]' },
];
const VIEWPORTS = [
  { name: "1280", width: 1280, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["light", "dark"];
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
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function startStatic(root) {
  return new Promise((resolve, reject) => {
    if (!existsSync(path.join(root, "index.html"))) reject(new Error(`no index.html under ${root}`));
    const server = createServer((req, res) => {
      let pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const resolved = path.normalize(path.join(root, pathname));
      const file = resolved.startsWith(root) && existsSync(resolved) && statSync(resolved).isFile() ? resolved : path.join(root, "index.html");
      try {
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
        res.end(readFileSync(file));
      } catch {
        res.writeHead(404);
        res.end("not found");
      }
    });
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => resolve(server));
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-sg140-evidence-"));
    this.proc = spawn(CHROME, [
      "--headless=new",
      "--disable-gpu",
      "--hide-scrollbars",
      "--no-first-run",
      "--no-default-browser-check",
      `--remote-debugging-port=${this.port}`,
      `--user-data-dir=${this.profile}`,
      "about:blank",
    ], { stdio: "ignore" });
    let target;
    for (let attempt = 0; attempt < 120; attempt++) {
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
        const fixed = Date.parse("2026-12-19T12:00:00Z");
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
  async wait(expression, timeout = 30000) {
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
  }
  async media(theme) {
    await this.cdp("Emulation.setEmulatedMedia", {
      features: [
        { name: "prefers-color-scheme", value: theme },
        { name: "prefers-reduced-motion", value: "reduce" },
      ],
    });
  }
  async navigate(url) {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'");
  }
  async reload() {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.reload", { ignoreCache: true });
    await loaded;
    await this.wait("document.readyState === 'complete'");
  }
  async navigateWithAppearance(url, theme, storage = STORAGE) {
    await this.navigate(url);
    await this.evaluate(`localStorage.clear(); localStorage.setItem(${JSON.stringify(storage)}, ${JSON.stringify(theme)})`);
    await this.media(theme);
    await this.reload();
    await this.wait(`!!document.querySelector('.nsh-scheme-${theme}')`, 15000).catch(() => {});
    await pause(220);
  }
  async screenshot(file) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(180);
    const { data } = await this.cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
    const buffer = Buffer.from(data, "base64");
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, buffer);
    return buffer;
  }
  async close() {
    try { await this.cdp("Browser.close", {}, 3000); } catch { /* ignore */ }
    try { this.ws?.close(); } catch { /* ignore */ }
    this.proc?.kill("SIGKILL");
    await new Promise((resolve) => {
      if (!this.proc || this.proc.exitCode !== null) return resolve();
      this.proc.once("exit", resolve);
      setTimeout(resolve, 2000);
    });
    if (this.profile) {
      try { rmSync(this.profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 }); } catch { /* ignore */ }
    }
  }
}

async function main() {
  rmSync(OUT, { recursive: true, force: true });
  mkdirSync(OUT, { recursive: true });
  const servers = {
    appBefore: await startStatic(APP_BEFORE),
    appAfter: await startStatic(APP_AFTER),
    kitBefore: await startStatic(KIT_BEFORE),
    kitAfter: await startStatic(KIT_AFTER),
    iconsBefore: await startStatic(ICONS_BEFORE),
    iconsAfter: await startStatic(ICONS_AFTER),
  };
  const url = (server) => `http://127.0.0.1:${server.address().port}`;
  const chrome = await new Chrome(9800 + Math.floor(Math.random() * 150)).start();
  const rows = [];
  const iconRows = [];
  const errors = [];
  const shot = async (side, label, viewport, theme, base, pathname, wait, storage, pauseMs = 1800) => {
    try {
      await chrome.viewport(viewport.width, viewport.height);
      await chrome.navigateWithAppearance(`${url(base)}${pathname}`, theme, storage);
      await chrome.wait(wait, 30000);
      await pause(pauseMs);
      const file = path.join(OUT, side, `${label}-${viewport.name}-${theme}.png`);
      const buffer = await chrome.screenshot(file);
      return { file, sha256: sha256(buffer), bytes: buffer.length };
    } catch (error) {
      errors.push(`${side} ${label} ${viewport.name} ${theme}: ${error.message}`);
      return { error: error.message };
    }
  };
  try {
    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        for (const screen of SCREENS) {
          const result = { kind: "screen", screen: screen.id, viewport: viewport.name, theme };
          result.before = await shot("before", screen.id, viewport, theme, servers.appBefore, `${screen.path}?fixture=1`, `document.querySelector(${JSON.stringify(screen.wait)})`, STORAGE);
          result.after = await shot("after", screen.id, viewport, theme, servers.appAfter, `${screen.path}?fixture=1`, `document.querySelector(${JSON.stringify(screen.wait)})`, STORAGE);
          if (result.before?.sha256 && result.after?.sha256) result.changed = result.before.sha256 !== result.after.sha256;
          rows.push(result);
        }
        {
          const result = { kind: "kit", screen: "KitGallery", viewport: viewport.name, theme };
          result.before = await shot("before", "KitGallery", viewport, theme, servers.kitBefore, "/", "document.body.innerText.length > 300", KIT_STORAGE);
          result.after = await shot("after", "KitGallery", viewport, theme, servers.kitAfter, "/", "document.body.innerText.length > 300", KIT_STORAGE);
          if (result.before?.sha256 && result.after?.sha256) result.changed = result.before.sha256 !== result.after.sha256;
          rows.push(result);
        }
        {
          const result = { kind: "icons", screen: "IconMatrix", viewport: viewport.name, theme };
          const wait = 'document.querySelector(\'[data-testid="icon-matrix"]\')';
          const probe = () => chrome.evaluate(`(() => {
            const count = (prefix) => document.querySelectorAll('[data-testid^="' + prefix + '"]').length;
            const canvases = [...document.querySelectorAll('[data-testid^="icon-button-"], [data-testid^="icon-badge-"], [data-testid^="icon-iconbutton-"]')]
              .map((el) => el.querySelector("canvas")).filter(Boolean)
              .filter((canvas) => { const r = canvas.getBoundingClientRect(); return r.width > 0 && r.height > 0; }).length;
            const text = document.querySelector('[data-testid="icon-count"]')?.textContent ?? "";
            return { text, button: count("icon-button-"), badge: count("icon-badge-"), iconbutton: count("icon-iconbutton-"), canvases };
          })()`);
          const valid = (counts) => counts.text === "icons=56" && counts.button === 56 && counts.badge === 56 && counts.iconbutton === 56 && counts.canvases === 168;
          result.before = await shot("before", "IconMatrix", viewport, theme, servers.iconsBefore, "/", wait, ICON_STORAGE, 800);
          if (result.before?.sha256) {
            try {
              result.beforeCounts = await probe();
              if (!valid(result.beforeCounts)) errors.push(`before icons ${viewport.name} ${theme}: ${JSON.stringify(result.beforeCounts)}`);
            } catch (error) {
              errors.push(`before icons probe ${viewport.name} ${theme}: ${error.message}`);
            }
          }
          result.after = await shot("after", "IconMatrix", viewport, theme, servers.iconsAfter, "/", wait, ICON_STORAGE, 800);
          if (result.after?.sha256) {
            try {
              result.afterCounts = await probe();
              if (!valid(result.afterCounts)) errors.push(`after icons ${viewport.name} ${theme}: ${JSON.stringify(result.afterCounts)}`);
            } catch (error) {
              errors.push(`after icons probe ${viewport.name} ${theme}: ${error.message}`);
            }
          }
          if (result.before?.sha256 && result.after?.sha256) result.changed = result.before.sha256 !== result.after.sha256;
          result.ok = Boolean(result.beforeCounts && result.afterCounts && valid(result.beforeCounts) && valid(result.afterCounts));
          iconRows.push(result);
        }
      }
    }
  } finally {
    await chrome.close();
    for (const server of Object.values(servers)) server.close();
  }
  const changed = rows.filter((row) => row.changed === true).length;
  const identical = rows.filter((row) => row.changed === false).length;
  const uncovered = errors.length + rows.filter((row) => row.changed === undefined).length + iconRows.filter((row) => row.ok !== true).length;
  const report = {
    generatedAt: new Date().toISOString(),
    before: { app: APP_BEFORE, kit: KIT_BEFORE, icons: ICONS_BEFORE },
    after: { app: APP_AFTER, kit: KIT_AFTER, icons: ICONS_AFTER },
    viewports: VIEWPORTS.map((viewport) => viewport.name),
    themes: THEMES,
    screens: SCREENS.map((screen) => screen.id),
    changed,
    identical,
    iconMatrix: iconRows,
    uncovered,
    errors,
    rows,
  };
  writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2));
  const html = `<!doctype html><meta charset="utf-8"><title>sg-v1.5.3 visual evidence</title>
<style>body{font:14px/1.5 system-ui;margin:24px}table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:6px 10px;text-align:left}code{font-size:12px}</style>
<h1>sg-v1.5.3 before/after</h1>
<p>before <code>${APP_BEFORE}</code> / <code>${KIT_BEFORE}</code><br>after <code>${APP_AFTER}</code> / <code>${KIT_AFTER}</code></p>
<p>${rows.length} pairs · ${changed} changed · ${identical} identical · icon matrix ${iconRows.filter((row) => row.ok).length}/${iconRows.length} · UNCOVERED=${uncovered} · ${errors.length} errors</p>
<table><thead><tr><th>kind</th><th>subject</th><th>viewport</th><th>theme</th><th>changed</th><th>before sha</th><th>after sha</th></tr></thead><tbody>
${rows.map((row) => `<tr><td>${row.kind}</td><td>${row.screen}</td><td>${row.viewport}</td><td>${row.theme}</td><td>${row.changed === true ? "yes" : row.changed === false ? "no" : "ERROR"}</td><td><code>${row.before?.sha256 ?? row.before?.error ?? ""}</code></td><td><code>${row.after?.sha256 ?? row.after?.error ?? ""}</code></td></tr>`).join("\n")}
</tbody></table>
<h2>Icon matrix (after)</h2>
<table><thead><tr><th>viewport</th><th>theme</th><th>counts</th><th>ok</th></tr></thead><tbody>
${iconRows.map((row) => `<tr><td>${row.viewport}</td><td>${row.theme}</td><td><code>${JSON.stringify(row.counts ?? null)}</code></td><td>${row.ok ? "yes" : "no"}</td></tr>`).join("\n")}
</tbody></table>
${errors.length ? `<h2>Errors</h2><ul>${errors.map((error) => `<li>${error}</li>`).join("")}</ul>` : ""}`;
  writeFileSync(path.join(OUT, "report.html"), html);
  console.log(`evidence: ${rows.length} pairs, ${changed} changed, ${identical} identical, icons ${iconRows.filter((row) => row.ok).length}/${iconRows.length}, UNCOVERED=${uncovered}, ${errors.length} errors`);
  console.log(`report: ${path.join(OUT, "report.html")}`);
  if (uncovered) process.exitCode = 1;
}

await main();
