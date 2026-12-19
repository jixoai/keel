#!/usr/bin/env node
// Minimal headless check for issue #506 (P2 a11y): the packaged web app must
// report `<html lang>` as the language it shows.
//
// It drives a real packaged web build through headless Chrome over CDP, once
// with an English system locale and once with Chinese, and records
// `document.documentElement.lang` and the CJK copy of the rendered page. The
// report is generated here; nothing is hand-written.
//
// Usage:
//   cd web && nsh package --target web -o /tmp/keel-506-build
//   node openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-document-lang/check.mjs \
//     --build /tmp/keel-506-build/Keel \
//     --out openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-document-lang \
//     --code-commit <HEAD>
//
// Optionally pass `--control <dir>` (a build from before the fix) to record
// that the same check reproduced the issue there.
import { spawn, execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import {
  existsSync,
  mkdtempSync,
  mkdirSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const buildDir = path.resolve(arg("build", "/tmp/keel-506-build/Keel"));
const controlDir = args.includes("--control") ? path.resolve(arg("control", "")) : null;
const outDir = path.resolve(REPO, arg("out", path.relative(REPO, HERE)));
const codeCommit = arg(
  "code-commit",
  execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim(),
);
const branch = execFileSync("git", ["-C", REPO, "rev-parse", "--abbrev-ref", "HEAD"], { encoding: "utf8" }).trim();
// The capture usually runs before the branch is committed; name the files
// that were still dirty so the recorded commit is never read as the build's
// exact source (the stock-theme report keeps the same fact).
const sourceDirtyAtCapture = execFileSync("git", ["-C", REPO, "status", "--porcelain"], { encoding: "utf8" })
  .split("\n")
  .map((line) => line.trim())
  .filter(Boolean);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const LOCALES = [
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9", expectedLang: "en" },
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9", expectedLang: "zh-CN" },
];

const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");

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
  if (!existsSync(path.join(root, "index.html"))) throw new Error(`no index.html under ${root}`);
  return new Promise((resolve, reject) => {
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-document-lang-"));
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
      message.error
        ? waiter.reject(new Error(`${waiter.method}: ${JSON.stringify(message.error)}`))
        : waiter.resolve(message.result);
    });
    await this.cdp("Page.enable");
    await this.cdp("Runtime.enable");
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
      throw new Error(`evaluate failed: ${JSON.stringify(result.exceptionDetails).slice(0, 500)}`);
    }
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
  async locale(locale) {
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
    await this.wait("document.readyState === 'complete'");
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
        // a temp profile left behind is harmless
      }
    }
  }
}

function buildFacts(root) {
  const index = readFileSync(path.join(root, "index.html"));
  return { root, indexSha256: sha256(index), bytes: index.length };
}

async function capturePhase(chrome, phase, port) {
  await startStatic(phase.root, port);
  const baseUrl = `http://127.0.0.1:${port}`;
  const rows = [];
  for (const locale of LOCALES) {
    await chrome.locale(locale);
    await chrome.navigate(`${baseUrl}/?fixture=1`);
    await chrome.wait("document.querySelector('[data-testid=system-bar-theme]')", 25000);
    await pause(600);
    const facts = await chrome.evaluate(`(() => {
      const text = document.body.innerText || "";
      return {
        lang: document.documentElement.lang || "",
        cjk: (text.match(/[\\u3400-\\u9fff]/g) || []).length,
        textLength: text.length,
        title: (document.title || "").slice(0, 80),
        sample: text.replace(/\\s+/g, " ").trim().slice(0, 80),
      };
    })()`);
    rows.push({ phase: phase.id, locale: locale.id, expectedLang: locale.expectedLang, ...facts });
  }
  return rows;
}

const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

async function main() {
  const fixed = { id: "fixed", ...buildFacts(buildDir) };
  const control = controlDir ? { id: "control", ...buildFacts(controlDir) } : null;
  mkdirSync(outDir, { recursive: true });
  const chrome = new Chrome(13778);
  const rows = [];
  try {
    await chrome.start();
    rows.push(...(await capturePhase(chrome, fixed, 13779)));
    if (control) rows.push(...(await capturePhase(chrome, control, 13780)));
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  for (const row of rows.filter((row) => row.phase === "fixed")) {
    note(
      `fixed/${row.locale}: <html lang> is ${row.expectedLang}`,
      row.lang === row.expectedLang,
      `lang=${row.lang || "(missing)"} expected=${row.expectedLang}`,
    );
    note(
      `fixed/${row.locale}: the page rendered copy`,
      row.textLength > 80,
      `textLength=${row.textLength} cjk=${row.cjk}`,
    );
    if (row.locale === "zh") {
      note(
        "fixed/zh: Chinese copy and Chinese page language together",
        row.cjk > 0 && row.lang === "zh-CN",
        `lang=${row.lang} cjk=${row.cjk} sample=${JSON.stringify(row.sample)}`,
      );
    }
  }
  for (const row of rows.filter((row) => row.phase === "control")) {
    note(
      `control/${row.locale}: control build reproduced #506 (lang stayed en under zh)`,
      row.locale === "zh" ? row.cjk > 0 && row.lang !== "zh-CN" : row.lang === "en",
      `lang=${row.lang || "(missing)"} cjk=${row.cjk}`,
    );
  }

  const report = {
    issue: "jixoai/keel#506",
    generatedAt: new Date().toISOString(),
    codeCommit,
    branch,
    sourceDirtyAtCapture,
    build: fixed,
    control: control ?? null,
    locales: LOCALES.map(({ id, cdp, expectedLang }) => ({ id, cdp, expectedLang })),
    rows,
    assertions,
    allPass: assertions.every((assertion) => assertion.pass),
  };
  const file = path.join(outDir, "report.json");
  writeFileSync(file, `${JSON.stringify(report, null, 2)}\n`);
  for (const assertion of assertions) {
    console.log(`${assertion.pass ? "PASS" : "FAIL"} ${assertion.name}: ${assertion.detail}`);
  }
  console.log(`${rows.length} captures, ${assertions.filter((row) => row.pass).length}/${assertions.length} assertions, report=${path.relative(REPO, file)}`);
  if (!report.allPass) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
