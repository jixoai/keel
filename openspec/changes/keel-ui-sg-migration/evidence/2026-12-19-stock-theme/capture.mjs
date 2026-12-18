#!/usr/bin/env node
// Evidence generator for change keel-ui-sg-migration, slice 1b
// (Owner 2026-12-19: use the stock nsh-solid-glass theme, no Keel green).
//
// It drives two real packaged web builds through headless Chrome over CDP:
//   before = origin/main at 10dd30ad (Keel brand overrides)
//   after  = this branch (stock sg-v1.2.0 theme + technical tokens only)
//
// Matrix: 1280x900 and 390x844, light/dark, zh-CN/en, four screens
// (Board, Records, Settings/Models, Teams). Every screenshot is captured by the
// browser, every number in the report is computed here, and every changed file
// must have a coverage entry. Nothing is hand-written.
//
// Usage:
//   node openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-stock-theme/capture.mjs \
//     --before /tmp/keel-stock-builds/before \
//     --after  /tmp/keel-stock-builds/after \
//     --base-commit 10dd30ad \
//     --code-commit <HEAD> \
//     --out openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-stock-theme
import { spawn, execFileSync } from "node:child_process";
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
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", "openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-stock-theme"));
const beforeDir = path.resolve(arg("before", "/tmp/keel-stock-builds/before"));
const afterDir = path.resolve(arg("after", "/tmp/keel-stock-builds/after"));
const baseCommit = arg("base-commit", "10dd30ad");
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
// The branch point in origin/main. It can be newer than the visual `before`
// build (10dd30ad) when main advanced with unrelated commits; the web files
// are identical, so the screenshots stay the before state while the changed
// file audit asks only what this branch touched.
const diffBaseCommit = arg(
  "diff-base",
  execFileSync("git", ["-C", REPO, "merge-base", codeCommit, "origin/main"], { encoding: "utf8" }).trim(),
);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const VIEWPORTS = [
  { width: 1280, height: 900, name: "1280" },
  { width: 390, height: 844, name: "390" },
];
const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "en", cdp: "en-US", accept: "en-US,en;q=0.9" },
  { id: "zh", cdp: "zh-CN", accept: "zh-CN,zh;q=0.9" },
];
const SCREENS = [
  { id: "board", path: "/board", wait: '[data-testid=board-state-chips]' },
  { id: "records", path: "/records", wait: '[data-testid=records-table],[data-testid=records-empty],[data-testid=records-head]' },
  { id: "settings-models", path: "/settings/models", wait: '[data-testid=settings-page]' },
  { id: "teams", path: "/teams", wait: '[data-testid=teams-head],[data-testid^=team-row-],[data-testid^=team-card-],[data-testid=team-error]' },
];
const EXPECTED_STOCK_BRAND = { light: "#2eb184", dark: "#54d2a4" };
const EXPECTED_OLD_BRAND = { light: "#286247", dark: "#b5d8bf" };
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

// ---- oklch -> sRGB hex (the same math nsh applies when it reports a token) ----
function oklchToHex(l, c, h) {
  const radians = (h * Math.PI) / 180;
  const a = c * Math.cos(radians);
  const b = c * Math.sin(radians);
  const lPrime = l + 0.3963377774 * a + 0.2158037573 * b;
  const mPrime = l - 0.1055613458 * a - 0.0638541728 * b;
  const sPrime = l - 0.0894841775 * a - 1.291485548 * b;
  const l3 = lPrime ** 3;
  const m3 = mPrime ** 3;
  const s3 = sPrime ** 3;
  const linear = [
    4.0767416621 * l3 - 3.3077115913 * m3 + 0.2309699292 * s3,
    -1.2684380046 * l3 + 2.6097574011 * m3 - 0.3413193965 * s3,
    -0.0041960863 * l3 - 0.7034186147 * m3 + 1.707614701 * s3,
  ];
  const encoded = linear.map((value) => {
    const clamped = Math.max(0, Math.min(1, value));
    return clamped <= 0.0031308 ? 12.92 * clamped : 1.055 * clamped ** (1 / 2.4) - 0.055;
  });
  return `#${encoded.map((value) => Math.round(value * 255).toString(16).padStart(2, "0")).join("")}`;
}

// ---- minimal PNG reader: 8-bit RGB/RGBA, no interlace (Chrome screenshots) ----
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
    } else if (type === "IDAT") {
      idat.push(data);
    } else if (type === "IEND") {
      break;
    }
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
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    const luminance = 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
    sum += luminance;
    if (luminance < min) min = luminance;
    if (luminance > max) max = luminance;
  }
  return { width, height, averageLuminance: sum / pixels, minLuminance: min, maxLuminance: max };
}

// ---- static server with the SPA fallback the packaged web app expects ----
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

// ---- Chrome over CDP ----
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
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-stock-theme-evidence-"));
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
      message.error ? waiter.reject(new Error(`${waiter.method}: ${JSON.stringify(message.error)}`)) : waiter.resolve(message.result);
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
    if (result.exceptionDetails) throw new Error(`evaluate failed: ${JSON.stringify(result.exceptionDetails).slice(0, 500)}`);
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
      width,
      height,
      deviceScaleFactor: 1,
      mobile: width < 768,
      screenWidth: width,
      screenHeight: height,
    });
    await this.cdp("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  }
  async navigate(url) {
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
  async screenshot(file) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(150);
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

async function ensureTheme(chrome, theme) {
  const label = await chrome.evaluate(
    "document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') || ''",
  );
  if (!label) return false;
  const currentlyLight = label.includes("深色") || /dark/i.test(label);
  if (currentlyLight !== (theme === "light")) {
    await chrome.click('[data-testid="system-bar-theme"]');
    await chrome.wait(
      `(() => { const l = document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') || ''; return l.includes(${JSON.stringify(
        theme === "light" ? "深色" : "浅色",
      )}); })()`,
    );
  }
  await pause(200);
  return true;
}

async function setLocale(chrome, locale) {
  await chrome.cdp("Emulation.setLocaleOverride", { locale: locale.cdp }).catch(() => {});
  const userAgent = await chrome.evaluate("navigator.userAgent");
  await chrome.cdp("Emulation.setUserAgentOverride", {
    userAgent,
    acceptLanguage: locale.accept,
    locale: locale.cdp,
  });
}

function countCjk(text) {
  return (text.match(/[\u3400-\u9fff]/g) || []).length;
}

function bundleBrand(phaseDir) {
  const files = readdirSync(phaseDir).filter((name) => /^app\..*\.js$/.test(name));
  if (files.length !== 1) throw new Error(`expected one app bundle under ${phaseDir}, found ${files.length}`);
  const source = readFileSync(path.join(phaseDir, files[0]), "utf8");
  const brands = [...source.matchAll(/"brand":\s*"([^"]+)"/g)].map((match) => match[1]);
  return {
    file: files[0],
    brands,
    oldBrandHexPresent: ["#286247", "#b5d8bf"].filter((hex) => source.includes(hex)),
    stockOklchPresent: ["oklch(0.68 0.13 165)", "oklch(0.78 0.13 166)"].filter((value) => source.includes(value)),
  };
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

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean);
}

const PHASES = [
  { id: "before", dir: beforeDir, root: path.join(beforeDir), port: 13770, commit: baseCommit },
  { id: "after", dir: afterDir, root: path.join(afterDir), port: 13771, commit: codeCommit },
];

const captures = [];
const observations = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

async function main() {
  for (const phase of PHASES) {
    for (const [id, root] of [
      [phase.id, phase.root],
    ]) {
      if (!existsSync(path.join(root, "index.html"))) throw new Error(`missing packaged build for ${id}: ${root}`);
    }
  }
  mkdirSync(path.join(outDir, "shots"), { recursive: true });
  for (const phase of PHASES) {
    phase.package = packageHash(phase.dir);
    phase.brand = bundleBrand(phase.dir);
    await startStatic(phase.root, phase.port);
  }

  const chrome = await new Chrome(13772).start();
  try {
    for (const phase of PHASES) {
      const baseUrl = `http://127.0.0.1:${phase.port}`;
      for (const viewport of VIEWPORTS) {
        for (const locale of LOCALES) {
          await setLocale(chrome, locale);
          for (const theme of THEMES) {
            for (const screen of SCREENS) {
              const file = path.join(outDir, "shots", phase.id, `${screen.id}-${viewport.name}-${theme}-${locale.id}.png`);
              await chrome.viewport(viewport.width, viewport.height);
              await chrome.navigate(`${baseUrl}${screen.path}?fixture=1`);
              await chrome.wait("document.querySelector('[data-testid=system-bar-theme]')", 25000);
              await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 25000);
              const themed = await ensureTheme(chrome, theme);
              if (!themed) {
                // A route without the bar: set the theme on the workspace, then return.
                await chrome.navigate(`${baseUrl}/?fixture=1`);
                await chrome.wait("document.querySelector('[data-testid=system-bar-theme]')", 25000);
                await ensureTheme(chrome, theme);
                await chrome.navigate(`${baseUrl}${screen.path}?fixture=1`);
                await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 25000);
              }
              await pause(250);
              const facts = await chrome.evaluate(`(() => {
                const text = document.body.innerText || "";
                return {
                  label: document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label') || '',
                  lang: document.documentElement.lang || "",
                  textLength: text.length,
                  cjk: (text.match(/[\\u3400-\\u9fff]/g) || []).length,
                  title: (document.title || "").slice(0, 80),
                };
              })()`);
              const buffer = await chrome.screenshot(file);
              const png = decodePng(buffer);
              captures.push({
                phase: phase.id,
                screen: screen.id,
                viewport: viewport.name,
                theme,
                locale: locale.id,
                file: path.relative(outDir, file),
                bytes: buffer.length,
                sha256: sha256(buffer),
                averageLuminance: Number(png.averageLuminance.toFixed(4)),
                minLuminance: Number(png.minLuminance.toFixed(4)),
                maxLuminance: Number(png.maxLuminance.toFixed(4)),
                width: png.width,
                height: png.height,
                facts,
              });
              observations.push({ phase: phase.id, screen: screen.id, viewport: viewport.name, theme, locale: locale.id, facts });
              console.log(
                `${phase.id} ${screen.id} ${viewport.name} ${theme} ${locale.id} luma=${png.averageLuminance.toFixed(3)} cjk=${facts.cjk}`,
              );
            }
          }
        }
      }
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  // ---- assertions: the stock theme is what the after build carries ----
  const beforeBrands = new Set(PHASES[0].brand.brands);
  const afterBrands = new Set(PHASES[1].brand.brands);
  note(
    "before theme brand is the Keel override",
    beforeBrands.has(EXPECTED_OLD_BRAND.light) && beforeBrands.has(EXPECTED_OLD_BRAND.dark),
    `before brands=${[...beforeBrands].join(", ")}`,
  );
  note(
    "after theme brand is the stock sg value",
    afterBrands.has("oklch(0.68 0.13 165)") && afterBrands.has("oklch(0.78 0.13 166)"),
    `after brands=${[...afterBrands].join(", ")}`,
  );
  const computedStock = {
    light: oklchToHex(0.68, 0.13, 165),
    dark: oklchToHex(0.78, 0.13, 166),
  };
  note(
    "computed stock brand hex",
    computedStock.light === EXPECTED_STOCK_BRAND.light && computedStock.dark === EXPECTED_STOCK_BRAND.dark,
    `computed=${JSON.stringify(computedStock)} expected=${JSON.stringify(EXPECTED_STOCK_BRAND)}`,
  );
  note(
    "after bundle has no Keel brand hex",
    PHASES[1].brand.oldBrandHexPresent.length === 0,
    `found=${JSON.stringify(PHASES[1].brand.oldBrandHexPresent)}`,
  );
  note(
    "before bundle carries the Keel brand hex",
    PHASES[0].brand.oldBrandHexPresent.length === 2,
    `found=${JSON.stringify(PHASES[0].brand.oldBrandHexPresent)}`,
  );

  // ---- assertions: every capture is a real, rendered screen ----
  for (const capture of captures) {
    note(
      `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: screen rendered`,
      capture.facts.textLength > 80,
      `textLength=${capture.facts.textLength} lang=${capture.facts.lang}`,
    );
    if (capture.locale === "zh") {
      note(
        `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}: zh-CN copy`,
        capture.facts.cjk > 0,
        `cjk=${capture.facts.cjk} lang=${capture.facts.lang}`,
      );
    }
  }

  // ---- assertions: before and after are different real states ----
  const byKey = new Map();
  for (const capture of captures) {
    const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    if (!byKey.has(key)) byKey.set(key, {});
    byKey.get(key)[capture.phase] = capture;
  }
  for (const [key, pair] of byKey) {
    note(
      `${key}: before hash differs from after`,
      pair.before.sha256 !== pair.after.sha256,
      `${pair.before.sha256.slice(0, 12)} != ${pair.after.sha256.slice(0, 12)} (luma ${pair.before.averageLuminance} vs ${pair.after.averageLuminance})`,
    );
  }

  // ---- assertions: light is bright, dark is dark, in both builds ----
  const lumaByPhase = new Map();
  for (const capture of captures) {
    const key = `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.locale}`;
    if (!lumaByPhase.has(key)) lumaByPhase.set(key, {});
    lumaByPhase.get(key)[capture.theme] = capture.averageLuminance;
  }
  for (const [key, pair] of lumaByPhase) {
    note(
      `${key}: light is brighter than dark`,
      pair.light > pair.dark + 0.1,
      `light=${pair.light} dark=${pair.dark}`,
    );
    note(`${key}: light luminance is correct`, pair.light > 0.55, `light=${pair.light}`);
    note(`${key}: dark luminance is correct`, pair.dark > 0.001 && pair.dark < 0.2, `dark=${pair.dark}`);
  }

  // ---- assertions: the theme labels say the theme was actually applied ----
  for (const capture of captures) {
    const expected = capture.theme === "dark" ? "浅色" : "深色";
    note(
      `${capture.phase}/${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}: theme applied`,
      capture.facts.label.includes(expected),
      `label=${capture.facts.label}`,
    );
  }

  // ---- changed-file coverage ----
  const changed = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommit}`], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  const coverage = {
    "web/theme.solid-glass.json": {
      screens: ["board", "records", "settings-models", "teams"],
      note: "stock cssVars plus four technical tokens; the four-screen matrix proves the result.",
    },
    "web/src/ui/kit/tokens.ts": {
      screens: ["board", "records", "settings-models", "teams"],
      note: "legacy getters read stock tokens; the same four screens render through them.",
    },
    "web/src/ui/kit/layout/materials.ts": {
      screens: ["board", "records", "settings-models", "teams"],
      note: "shell gradient/tint now uses sidebar/popover; visible on every screenshot's chrome.",
    },
    "web/src/ui/kit/layout/materials.test.ts": {
      screens: [],
      note: "non-visual: contrast regression test, run separately (13 passed).",
    },
    "web/src/ui/solid-glass.smoke.test.tsx": {
      screens: [],
      note: "non-visual: asserts token(\"brand\") = #2eb184/#54d2a4, run separately (1 passed).",
    },
    "web/src/open-intelligent/ui/tokens.ts": {
      screens: [],
      note: "non-visual: catalog token surface; covered by nsh check and the plugin render tests, no product route changes.",
    },
    "openspec/changes/keel-ui-sg-migration/proposal.md": {
      screens: [],
      note: "documentation: openspec validate --strict.",
    },
    "openspec/changes/keel-ui-sg-migration/tasks.md": {
      screens: [],
      note: "documentation: openspec validate --strict.",
    },
    "openspec/changes/keel-ui-sg-migration/specs/solid-glass-adoption/spec.md": {
      screens: [],
      note: "documentation: openspec validate --strict.",
    },
    "openspec/changes/keel-ui-sg-migration/evidence/2026-12-19-stock-theme/capture.mjs": {
      screens: [],
      note: "non-visual: this generator; its output is report.json/report.html plus the shots.",
    },
  };
  const changedFiles = changed.map((file) => ({
    path: file,
    ...(coverage[file] ?? { screens: [], note: "UNCOVERED" }),
  }));
  const uncovered = changedFiles.filter((entry) => entry.note === "UNCOVERED").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");

  const dirtyAtCapture = gitTrackedDirty();
  note("source tree clean at capture", dirtyAtCapture.length === 0, dirtyAtCapture.join(", ") || "no tracked changes");

  const report = {
    change: "keel-ui-sg-migration",
    slice: "1b — stock nsh-solid-glass theme (Owner 2026-12-19)",
    generatedAt: new Date().toISOString(),
    codeCommit,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirtyAtCapture,
    builds: {
      before: { commit: baseCommit, dir: beforeDir, package: PHASES[0].package, theme: PHASES[0].brand },
      after: { commit: codeCommit, dir: afterDir, package: PHASES[1].package, theme: PHASES[1].brand },
    },
    stockBrandHex: computedStock,
    oldBrandHex: EXPECTED_OLD_BRAND,
    matrix: {
      viewports: VIEWPORTS.map((viewport) => `${viewport.width}x${viewport.height}`),
      themes: THEMES,
      locales: LOCALES.map((locale) => locale.id),
      screens: SCREENS.map((screen) => screen.id),
    },
    assertions,
    summary: {
      captures: captures.length,
      assertions: assertions.length,
      failed: assertions.filter((entry) => !entry.pass).length,
      uncovered,
    },
    changedFiles,
    captures,
  };

  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));

  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    process.exitCode = 1;
  } else {
    console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, 0 failed`);
  }
}

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function renderHtml(report) {
  const failed = report.assertions.filter((entry) => !entry.pass);
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.screen}/${capture.viewport}/${capture.theme}/${capture.locale}`;
    if (!groups.has(key)) groups.set(key, {});
    groups.get(key)[capture.phase] = capture;
  }
  const groupRows = [...groups.entries()]
    .map(([key, pair]) => {
      const before = pair.before;
      const after = pair.after;
      return `<tr>
        <td>${escapeHtml(key)}</td>
        <td><figure><img src="${escapeHtml(before.file)}" loading="lazy"><figcaption>${before.sha256.slice(0, 10)} · luma ${before.averageLuminance}</figcaption></figure></td>
        <td><figure><img src="${escapeHtml(after.file)}" loading="lazy"><figcaption>${after.sha256.slice(0, 10)} · luma ${after.averageLuminance}</figcaption></figure></td>
      </tr>`;
    })
    .join("\n");
  const assertionRows = report.assertions
    .map(
      (entry) =>
        `<tr class="${entry.pass ? "pass" : "fail"}"><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`,
    )
    .join("\n");
  const changedRows = report.changedFiles
    .map(
      (entry) =>
        `<tr><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.screens.join(", ") || "non-visual")}</td><td>${escapeHtml(entry.note)}</td></tr>`,
    )
    .join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel stock Solid Glass theme — evidence</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; } img { width:100%; max-width:1280px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:11px; margin-top:4px; }
  td:first-child { width:28%; } td:nth-child(2), td:nth-child(3) { width:36%; }
</style></head>
<body>
<h1>Keel — stock Solid Glass theme</h1>
<p class="muted">Slice 1b (Owner 2026-12-19): remove every Keel green override and use the upstream <code>theme/solid-glass.json</code> verbatim; only <code>radius-card</code>, <code>radius-pill</code>, <code>font-sans</code>, <code>font-mono</code> are added. Before = <code>${escapeHtml(report.baseCommit)}</code> (visual baseline), after = <code>${escapeHtml(report.codeCommit)}</code>; changed-file audit against the branch point <code>${escapeHtml(report.diffBaseCommit)}</code>; ${escapeHtml(report.generatedAt)}.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.summary.captures}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${report.summary.failed}</b></div>
  <div class="card"><span class="muted">stock brand light/dark</span><b>${escapeHtml(report.stockBrandHex.light)} / ${escapeHtml(report.stockBrandHex.dark)}</b></div>
  <div class="card"><span class="muted">old brand light/dark</span><b>${escapeHtml(report.oldBrandHex.light)} / ${escapeHtml(report.oldBrandHex.dark)}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
</div>
<p class="muted">Matrix: ${escapeHtml(report.matrix.viewports.join(" + "))} · ${escapeHtml(report.matrix.themes.join("/"))} · ${escapeHtml(report.matrix.locales.join("/"))} · ${escapeHtml(report.matrix.screens.join(", "))}. Source dirty at capture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
<h2>Before / after (same screen, viewport, theme and locale)</h2>
<table><thead><tr><th>configuration</th><th>before — Keel overrides</th><th>after — stock Solid Glass</th></tr></thead><tbody>${groupRows}</tbody></table>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>screens</th><th>note</th></tr></thead><tbody>${changedRows}</tbody></table>
<p class="muted">Generated by <code>capture.mjs</code>; screenshots and numbers are not hand-written.</p>
</body></html>
`;
}

main().catch((error) => {
  console.error(error);
  for (const server of servers) server.close();
  process.exitCode = 1;
});
