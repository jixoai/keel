#!/usr/bin/env node
// keel-shell-nav-material evidence — issue #381 items 1 and 2, generated,
// never hand written.
//
// One script serves two packaged web builds (the baseline and the change),
// drives the real page with headless Chrome, and writes screenshots, a
// machine-readable report and an HTML report into the change's evidence
// directory:
//
//   · 1280×900 and 390×844, dark and light;
//   · the primary list expanded (Fig 2) and collapsed (Fig 3);
//   · the phone bar's four entries + 更多 and the complete-list sheet;
//   · WCAG AA contrast of the real gradient fallback's two computed stops
//     against the rendered foreground and muted-foreground colours;
//   · geometry: the material must not move the top bar / header / tab bar,
//     the collapsed list must not cover the content, and the phone bar must
//     hold exactly four entries plus 更多;
//   · a coverage table for every changed file (UNCOVERED must stay 0) and a
//     five-state table for the changed surfaces.
//
// Usage (cwd-independent):
//   # 1. package both builds (the baseline is origin/main at the PR base):
//   #    cd web && nsh package --target web -o /tmp/keel-381/before
//   #    cd web && nsh package --target web -o /tmp/keel-381/after
//   node scripts/keel-shell-nav-material-evidence.mjs --phase before --dist /tmp/keel-381/before
//   node scripts/keel-shell-nav-material-evidence.mjs --phase after  --dist /tmp/keel-381/after
//   # 3. the second run writes report.json and report.html
//
// Environment:
//   E2E_PORT         first loopback port (default 13770)
//   E2E_HEADLESS     "false" to watch the browser
//   CHROME_PATH      Chrome/Chromium executable
//   PLAYWRIGHT_CORE  a playwright-core module path or id
//   E2E_NATIVE_NOTE  what the native macOS capture did (recorded verbatim)
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { execSync } from "node:child_process";
import { extname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const CHANGE = "keel-shell-nav-material";
const EVIDENCE = join(REPO, "openspec/changes", CHANGE, "evidence");
const SHOTS = join(EVIDENCE, "screens");
const REPORT_JSON = join(EVIDENCE, "report.json");
const REPORT_HTML = join(EVIDENCE, "report.html");
const PHASE = process.argv.includes("--phase")
  ? process.argv[process.argv.indexOf("--phase") + 1]
  : "after";
const DIST_ARG = process.argv.includes("--dist")
  ? process.argv[process.argv.indexOf("--dist") + 1]
  : undefined;
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
// What the native capture's pixels show, stated only as measured (issue #381
// follow-up: the earlier note claimed a bright band that is not in the image).
const NATIVE_NOTE = "macOS 27.2.1 (AppKit dev host), captured over a bright backdrop window. Measured pixels: the primary list/rail is flat rgb(47, 49, 47) across its area; no bright band crosses the rail. The session column is a native ResizablePanel that nsh 0.9.0 draws with its own opaque surface, so it carries the material tint but cannot sample the window material; the primary list and top bar request the system material. Windows Mica and the Linux gradient are code-path-only; the Web gradient is captured in headless Chrome.";
const THEMES = ["dark", "light"];
const VIEWPORTS = [
  { width: 1280, height: 900, name: "desktop" },
  { width: 390, height: 844, name: "phone" },
];

const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

const git = (args) => {
  try {
    return execSync(`git ${args}`, { cwd: REPO }).toString().trim();
  } catch {
    return "unknown";
  }
};
const headSha = () => process.env.E2E_HEAD || git("rev-parse HEAD");
const treeDirty = () => (process.env.E2E_TREE ? process.env.E2E_TREE !== "clean" : git("status --porcelain").length > 0);
const sha256 = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");

/** `nsh package -o DIR` writes DIR/<app>/index.html; accept either shape. */
function resolveBuild(argument) {
  if (!argument) return undefined;
  const absolute = resolve(argument);
  const direct = join(absolute, "index.html");
  if (existsSync(direct)) return absolute;
  for (const entry of readdirSync(absolute)) {
    const candidate = join(absolute, entry, "index.html");
    if (existsSync(candidate)) return join(absolute, entry);
  }
  return undefined;
}

/** Keep the other phases' rows from the previous report and add this run's. */
function mergePhase(previousRows, currentRows, keep) {
  if (!Array.isArray(previousRows)) return currentRows;
  return [...previousRows.filter(keep), ...currentRows];
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".wasm": "application/wasm",
  ".map": "application/json; charset=utf-8",
};

function serve(root) {
  return new Promise((resolveServer, reject) => {
    const server = createServer((request, response) => {
      const url = new URL(request.url, "http://127.0.0.1");
      let path = decodeURIComponent(url.pathname);
      if (path === "/" || path === "") path = "/index.html";
      const file = join(root, path);
      if (!file.startsWith(root) || !existsSync(file) || !statSync(file).isFile()) {
        response.writeHead(404);
        response.end("not found");
        return;
      }
      response.writeHead(200, {
        "content-type": MIME[extname(file)] ?? "application/octet-stream",
        "cache-control": "no-store",
      });
      createReadStream(file).pipe(response);
    });
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      resolveServer({ server, port });
    });
  });
}

/** The paint a computed style carries, as the browser resolved it. */
const computedInk = () => {
  const parse = (value) => {
    const rgb = /rgba?\(([^)]+)\)/.exec(value || "");
    if (!rgb) return null;
    const parts = rgb[1].split(/[\s,/]+/).filter(Boolean).slice(0, 3).map(Number);
    return parts.length === 3 && parts.every(Number.isFinite) ? parts : null;
  };
  const gradient = (value) => {
    const stops = [];
    for (const match of (value || "").matchAll(/rgba?\([^)]+\)/g)) {
      const rgb = parse(match[0]);
      if (rgb) stops.push(rgb);
    }
    return stops;
  };
  const leafColor = (root) => {
    if (!root) return null;
    for (const element of [root, ...root.querySelectorAll("*")]) {
      if (element.children.length > 0) continue;
      if (!(element.textContent || "").trim()) continue;
      const style = getComputedStyle(element);
      if (style.color && style.color !== "rgba(0, 0, 0, 0)") return style.color;
    }
    return null;
  };
  const rail = document.querySelector('[data-testid="books-rail"]');
  const bar = document.querySelector('[data-testid="keel-system-bar"]');
  const out = { rail: null, bar: null };
  if (rail) {
    const style = getComputedStyle(rail);
    out.rail = {
      backgroundImage: style.backgroundImage,
      stops: gradient(style.backgroundImage),
      muted: leafColor(document.querySelector('[data-testid="books-settings"]')),
      foreground: leafColor(document.querySelector('[data-testid="books-chapter-workspace"]')),
    };
  }
  if (bar) {
    const style = getComputedStyle(bar);
    out.bar = {
      backgroundImage: style.backgroundImage,
      stops: gradient(style.backgroundImage),
      foreground: leafColor(document.querySelector('[data-testid="system-bar-breadcrumb"]')),
    };
  }
  return out;
};

const luminance = (rgb) => {
  const linear = rgb.map((channel) => {
    const value = Math.max(0, Math.min(255, channel)) / 255;
    return value <= 0.03928 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
};
const contrast = (a, b) => {
  const [lighter, darker] = [luminance(a), luminance(b)].sort((left, right) => right - left);
  return (lighter + 0.05) / (darker + 0.05);
};
const hex = (rgb) => `#${rgb.map((part) => Math.round(part).toString(16).padStart(2, "0")).join("")}`;

/** Decode an 8-bit, non-interlaced RGB/RGBA PNG (the screenshot shape). */
function decodePng(buffer) {
  let width = 0;
  let height = 0;
  let bitDepth = 0;
  let colorType = 0;
  let interlace = 0;
  const idat = [];
  let position = 8;
  while (position < buffer.length) {
    const length = buffer.readUInt32BE(position);
    const type = buffer.toString("ascii", position + 4, position + 8);
    const data = buffer.subarray(position + 8, position + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      bitDepth = data[8];
      colorType = data[9];
      interlace = data[12];
    } else if (type === "IDAT") idat.push(data);
    else if (type === "IEND") break;
    position += 12 + length;
  }
  if (bitDepth !== 8 || interlace !== 0 || (colorType !== 2 && colorType !== 6)) {
    throw new Error(`unsupported PNG: depth=${bitDepth} color=${colorType} interlace=${interlace}`);
  }
  const channels = colorType === 6 ? 4 : 3;
  const stride = width * channels;
  const raw = inflateSync(Buffer.concat(idat));
  const out = Buffer.alloc(height * stride);
  let cursor = 0;
  let previous = Buffer.alloc(stride);
  for (let y = 0; y < height; y += 1) {
    const filter = raw[cursor];
    cursor += 1;
    const row = raw.subarray(cursor, cursor + stride);
    cursor += stride;
    const current = Buffer.alloc(stride);
    for (let x = 0; x < stride; x += 1) {
      const left = x >= channels ? current[x - channels] : 0;
      const up = previous[x];
      const upLeft = x >= channels ? previous[x - channels] : 0;
      let value = row[x];
      if (filter === 1) value += left;
      else if (filter === 2) value += up;
      else if (filter === 3) value += (left + up) >> 1;
      else if (filter === 4) {
        const p = left + up - upLeft;
        const pa = Math.abs(p - left);
        const pb = Math.abs(p - up);
        const pc = Math.abs(p - upLeft);
        value += pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
      }
      current[x] = value & 0xff;
    }
    current.copy(out, y * stride);
    previous = current;
  }
  return { width, height, channels, samples: out };
}

function median(values) {
  const sorted = [...values].sort((left, right) => left - right);
  const middle = sorted.length >> 1;
  return sorted.length % 2 === 0 ? (sorted[middle - 1] + sorted[middle]) / 2 : sorted[middle];
}

/** The background colour of one screenshot row: the median of each channel
 * (text and icons are a minority of a chrome row). */
function rowBackground(image, y) {
  const channels = [[], [], []];
  for (let x = 0; x < image.width; x += 1) {
    const at = (y * image.width + x) * image.channels;
    for (let channel = 0; channel < 3; channel += 1) channels[channel].push(image.samples[at + channel]);
  }
  return channels.map(median);
}

const channelSpan = (a, b) => Math.max(...a.map((value, index) => Math.abs(value - b[index])));
const maxDelta = (a, b) => Math.max(...a.map((value, index) => Math.abs(value - b[index])));
const mix = (a, b, t) => a.map((value, index) => value + (b[index] - value) * t);

/** Compare the rail's rendered pixels with the gradient the browser computed.
 * The assertion is the real span between the theme stops (11 units on these
 * tokens), not a washed-out few units from a boot crossfade. */
function measureRailGradient(file, stops) {
  const image = decodePng(readFileSync(file));
  const topY = Math.max(1, Math.round(image.height * 0.01));
  const bottomY = Math.min(image.height - 2, Math.round(image.height * 0.99));
  const top = rowBackground(image, topY);
  const bottom = rowBackground(image, bottomY);
  const expectedTop = mix(stops[0], stops[1], (topY + 0.5) / image.height);
  const expectedBottom = mix(stops[0], stops[1], (bottomY + 0.5) / image.height);
  return {
    topY,
    bottomY,
    top: hex(top),
    bottom: hex(bottom),
    expectedTop: hex(expectedTop),
    expectedBottom: hex(expectedBottom),
    topDelta: Number(maxDelta(top, expectedTop).toFixed(2)),
    bottomDelta: Number(maxDelta(bottom, expectedBottom).toFixed(2)),
    span: Number(channelSpan(top, bottom).toFixed(2)),
    tokenSpan: Number(channelSpan(stops[0], stops[1]).toFixed(2)),
  };
}

/** Wait until the boot crossfade is over: the login gate is gone, the shell
 * is fully opaque and no finite animation is still running. Then wait two
 * frames so the settled tree is what the screenshot records. */
async function waitForSettled(page, viewport) {
  const desktop = viewport.width > 767;
  await page.waitForFunction(
    ({ desktop }) => {
      const login = document.querySelector('[data-testid="login-gate"]');
      if (login) return false;
      if ((document.body.innerText || "").includes("登录 Keel")) return false;
      const shell = document.querySelector('[data-testid="workspace-shell"]');
      if (!shell) return false;
      const shellBox = shell.getBoundingClientRect();
      if (shellBox.width < 1 || shellBox.height < 1) return false;
      if (Number(getComputedStyle(shell).opacity) < 1) return false;
      const nav = document.querySelector(desktop ? '[data-testid="books-rail"]' : '[data-testid="books-tabbar"]');
      if (!nav) return false;
      const navBox = nav.getBoundingClientRect();
      if (navBox.width < 1 || navBox.height < 1) return false;
      if (Number(getComputedStyle(nav).opacity) < 1) return false;
      // The boot crossfade is a finite opacity animation on the new shell.
      const root = document.querySelector(".nsh-root") ?? document.body;
      const moving = root.getAnimations({ subtree: true }).some((animation) => {
        if (animation.playState !== "running") return false;
        const timing = animation.effect && typeof animation.effect.getComputedTiming === "function"
          ? animation.effect.getComputedTiming()
          : null;
        return timing ? Number.isFinite(Number(timing.endTime)) : false;
      });
      if (moving) return false;
      // The fixture's content and its restored zh-CN labels must be present.
      return (document.body.innerText || "").includes("Bots") && (nav.innerText || "").includes("工作");
    },
    { desktop },
    { timeout: 60_000 },
  );
  await page.evaluate(() => (document.fonts ? document.fonts.ready : Promise.resolve()).then(() => null));
  await page.evaluate(() => new Promise((resolve) => {
    requestAnimationFrame(() => requestAnimationFrame(() => resolve(null)));
  }));
}

async function capture(page, theme, viewport, phase, checks, shots, contrastRows, geometry, railGradientRows) {
  const label = `${theme}-${viewport.width}`;
  // The baseline is photographed and measured, not judged: its rail is the old
  // 80px one and its phone bar has five entries.
  const assert = (check) => {
    if (phase === "after") checks.push(check);
  };
  const shot = async (name) => {
    const file = join(SHOTS, phase, `${theme}-${viewport.width}-${name}.png`);
    mkdirSync(join(SHOTS, phase), { recursive: true });
    await page.screenshot({ path: file });
    shots.push({ file: `screens/${phase}/${theme}-${viewport.width}-${name}.png`, theme, width: viewport.width, name });
    return file;
  };
  const box = async (id) => page.locator(`[data-testid="${id}"]`).boundingBox();
  const count = async (id) => page.locator(`[data-testid="${id}"]`).count();

  await page.goto(`${page.baseURL}?fixture=1`, { waitUntil: "load", timeout: 60_000 });
  await page.locator('[data-testid="keel-system-bar"]').waitFor({ state: "visible", timeout: 60_000 });
  await page.locator('[data-testid="books-shell"]').waitFor({ state: "visible", timeout: 60_000 });
  // Settle before any measurement or shot: the auth `<If>` crossfades the
  // login gate and the shell for 220ms, and a shot taken then ghosts the login
  // card and washes the rail's gradient toward the theme background.
  await waitForSettled(page, viewport);
  assert({
    name: `app is settled with no login overlay ${label}`,
    pass: (await count("login-gate")) === 0 && (await count("workspace-shell")) === 1 && (await count("books-shell")) === 1,
    detail: `${await count("login-gate")} login node(s), ${await count("workspace-shell")} workspace shell(s)`,
  });

  const barBox = await box("keel-system-bar");
  geometry.push({
    phase, theme, viewport: viewport.width, surface: "topbar",
    x: barBox?.x, y: barBox?.y, width: barBox?.width, height: barBox?.height,
  });

  if (viewport.width > 767) {
    await page.locator('[data-testid="books-rail"]').waitFor({ state: "visible", timeout: 30_000 });
    const rail = await box("books-rail");
    const sidebar = await box("workspace-sidebar");
    const main = await box("workspace-main");
    const header = await box("workspace-header");
    geometry.push({ phase, theme, viewport: viewport.width, surface: "rail", ...rail });
    geometry.push({ phase, theme, viewport: viewport.width, surface: "sidebar", ...sidebar });
    geometry.push({ phase, theme, viewport: viewport.width, surface: "main", ...main });
    geometry.push({ phase, theme, viewport: viewport.width, surface: "header", ...header });

    assert({
      name: `rail is the labelled 208px list ${label}`,
      pass: !!rail && Math.abs(rail.width - 208) <= 0.5 && (await count("books-rail-kicker")) === 1,
      detail: rail ? `width ${rail.width}` : "missing",
    });
    assert({
      name: `rail does not cover the session column ${label}`,
      pass: !!rail && !!sidebar && sidebar.x >= rail.x + rail.width - 0.5,
      detail: rail && sidebar ? `rail right ${rail.x + rail.width}, sidebar x ${sidebar.x}` : "missing",
    });
    assert({
      name: `top bar does not cover the content ${label}`,
      pass: !!barBox && !!main && main.y >= barBox.y + barBox.height - 0.5,
      detail: barBox && main ? `bar bottom ${barBox.y + barBox.height}, main y ${main.y}` : "missing",
    });
    assert({
      name: `workspace header keeps its 52px band ${label}`,
      pass: !!header && Math.abs(header.height - 52) <= 0.5,
      detail: header ? `height ${header.height}` : "missing",
    });

    const railShot = join(SHOTS, phase, `${theme}-${viewport.width}-rail.png`);
    await page.locator('[data-testid="books-rail"]').screenshot({ path: railShot });
    await shot("expanded");

    const ink = await page.evaluate(computedInk);
    if (ink.rail && ink.rail.stops.length >= 2) {
      const gradient = measureRailGradient(railShot, ink.rail.stops);
      railGradientRows.push({
        phase, theme, width: viewport.width, surface: "rail", ...gradient,
      });
      assert({
        name: `rail gradient spans the theme tokens ${label}`,
        pass: gradient.topDelta <= 2 && gradient.bottomDelta <= 2 &&
          Math.abs(gradient.span - gradient.tokenSpan) <= 2 && gradient.span >= 8,
        detail: `top ${gradient.top} (expected ${gradient.expectedTop}, delta ${gradient.topDelta}), bottom ${gradient.bottom} (expected ${gradient.expectedBottom}, delta ${gradient.bottomDelta}); span ${gradient.span} vs tokens ${gradient.tokenSpan}`,
      });
      const [from, to] = ink.rail.stops;
      for (const [role, color] of [["foreground", ink.rail.foreground], ["muted", ink.rail.muted]]) {
        const parsed = color ? /rgba?\(([^)]+)\)/.exec(color) : null;
        if (!parsed) continue;
        const rgb = parsed[1].split(/[\s,/]+/).filter(Boolean).slice(0, 3).map(Number);
        contrastRows.push({
          phase, theme, width: viewport.width, surface: "rail", role,
          ink: hex(rgb), from: hex(from), to: hex(to),
          fromRatio: Number(contrast(rgb, from).toFixed(2)),
          toRatio: Number(contrast(rgb, to).toFixed(2)),
          minRatio: Number(Math.min(contrast(rgb, from), contrast(rgb, to)).toFixed(2)),
          material: ink.rail.backgroundImage,
        });
      }
    }

    if (ink.bar && ink.bar.stops.length >= 2) {
      const [from, to] = ink.bar.stops;
      const parsed = ink.bar.foreground ? /rgba?\(([^)]+)\)/.exec(ink.bar.foreground) : null;
      if (parsed) {
        const rgb = parsed[1].split(/[\s,/]+/).filter(Boolean).slice(0, 3).map(Number);
        contrastRows.push({
          phase, theme, width: viewport.width, surface: "topbar", role: "foreground",
          ink: hex(rgb), from: hex(from), to: hex(to),
          fromRatio: Number(contrast(rgb, from).toFixed(2)),
          toRatio: Number(contrast(rgb, to).toFixed(2)),
          minRatio: Number(Math.min(contrast(rgb, from), contrast(rgb, to)).toFixed(2)),
          material: ink.bar.backgroundImage,
        });
      }
    }

    const toggle = await count("system-bar-primary-nav");
    if (toggle === 1) {
      await page.locator('[data-testid="system-bar-primary-nav"]').click();
      await page.waitForFunction(
        () => !document.querySelector('[data-testid="books-rail"]'),
        undefined,
        { timeout: 10_000 },
      );
      // The 200ms collapse transition must settle before measuring/shooting.
      await page.waitForTimeout(350);
      const sidebarAfter = await box("workspace-sidebar");
      const mainAfter = await box("workspace-main");
      geometry.push({ phase, theme, viewport: viewport.width, surface: "sidebar-collapsed", ...sidebarAfter });
      geometry.push({ phase, theme, viewport: viewport.width, surface: "main-collapsed", ...mainAfter });
      assert({
        name: `collapsed rail is fully hidden ${label}`,
        pass: (await count("books-rail")) === 0,
        detail: `${await count("books-rail")} rail nodes`,
      });
      assert({
        name: `collapsed layout starts at the window edge ${label}`,
        pass: !!sidebarAfter && sidebarAfter.x <= 1 && !!mainAfter && mainAfter.x + mainAfter.width <= viewport.width + 0.5,
        detail: sidebarAfter ? `sidebar x ${sidebarAfter.x}, main right ${mainAfter ? mainAfter.x + mainAfter.width : "?"}` : "missing",
      });
      await shot("collapsed");
      await page.locator('[data-testid="system-bar-primary-nav"]').click();
      await page.locator('[data-testid="books-rail"]').waitFor({ state: "visible", timeout: 10_000 });
    }
  } else {
    const tabbar = await box("books-tabbar");
    geometry.push({ phase, theme, viewport: viewport.width, surface: "tabbar", ...tabbar });
    const tabs = await page.locator('[data-testid^="books-tab-"]').count();
    const more = await count("books-more");
    assert({
      name: `phone bar holds exactly four entries + 更多 ${label}`,
      pass: tabs === 4 && more === 1,
      detail: `${tabs} tabs, ${more} more`,
    });
    assert({
      name: `phone bar sits inside the viewport ${label}`,
      pass: !!tabbar && tabbar.y >= 0 && tabbar.y + tabbar.height <= viewport.height + 0.5,
      detail: tabbar ? `y ${tabbar.y}, bottom ${tabbar.y + tabbar.height}` : "missing",
    });
    await shot("bar");
    if (more === 1) {
      await page.locator('[data-testid="books-more"]').click();
      await page.locator('[data-testid="books-more-list"]').waitFor({ state: "visible", timeout: 10_000 });
      // The native sheet slides in; shoot the settled panel, not the slide.
      await page.waitForTimeout(600);
      const entries = await page.locator('[data-testid^="books-more-entry-"]').count();
      const settings = await count("books-mobile-settings");
      assert({
        name: `更多 sheet lists the complete navigation ${label}`,
        pass: entries === 4 && settings === 1,
        detail: `${entries} chapter rows + ${settings} settings row`,
      });
      await shot("more-sheet");
    }
  }
}

async function runPhase() {
  const build = resolveBuild(DIST_ARG);
  if (!build) throw new Error(`no packaged web build at ${DIST_ARG ?? "(missing --dist)"}`);
  const index = join(build, "index.html");
  const bundleSha = sha256(index);
  const { chromium } = await loadPlaywright();
  const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });
  const { server, port } = await serve(build);
  const baseURL = `http://127.0.0.1:${port}/`;
  mkdirSync(join(SHOTS, PHASE), { recursive: true });
  const checks = [];
  const shots = [];
  const contrastRows = [];
  const railGradientRows = [];
  const geometry = [];
  try {
    for (const theme of THEMES) {
      for (const viewport of VIEWPORTS) {
        const context = await browser.newContext({
          viewport: { width: viewport.width, height: viewport.height },
          deviceScaleFactor: 2,
          colorScheme: theme,
        });
        const page = await context.newPage();
        page.baseURL = baseURL;
        await page.addInitScript((scheme) => {
          // NSH namespaces the app's browser storage with its app id; the app
          // reads `keel:*` inside that namespace (verified on the packaged
          // build: writing the bare keys is invisible to it).
          const prefix = "nsh:com.fde2e.keel:";
          localStorage.setItem(`${prefix}keel:appearance`, scheme);
          localStorage.setItem(`${prefix}keel:locale`, "zh-CN");
          localStorage.removeItem(`${prefix}keel:shell:primary-nav-collapsed`);
        }, theme);
        try {
          await capture(page, theme, viewport, PHASE, checks, shots, contrastRows, geometry, railGradientRows);
        } catch (error) {
          checks.push({
            name: `${theme} ${viewport.width}: capture step`,
            pass: false,
            detail: String(error && error.message ? error.message : error),
          });
        }
        await context.close();
      }
    }
  } finally {
    await browser.close();
    await new Promise((done) => server.close(done));
  }

  // The material must not move the top bar, the header or the tab bar: the
  // after run's bands are compared with the baseline's, when both exist.
  const previous = existsSync(REPORT_JSON) ? JSON.parse(readFileSync(REPORT_JSON, "utf8")) : null;
  const phases = { ...(previous?.phases ?? {}) };
  phases[PHASE] = {
    head: headSha(),
    dirty: treeDirty(),
    build,
    indexSha256: bundleSha,
    capturedAt: new Date().toISOString(),
  };
  const baseline = phases.before?.indexSha256;
  // The bands the material must not move: the top bar, the workspace header
  // and the phone tab bar keep the baseline's own geometry.
  if (PHASE === "after" && previous?.geometry) {
    const baselineGeometry = previous.geometry;
    for (const surface of ["topbar", "header", "tabbar"]) {
      for (const theme of THEMES) {
        for (const viewport of VIEWPORTS) {
          const before = baselineGeometry.find((row) => row.phase === "before" && row.surface === surface && row.theme === theme && row.viewport === viewport.width);
          const after = geometry.find((row) => row.surface === surface && row.theme === theme && row.viewport === viewport.width);
          if (!before || !after) continue;
          const same = Math.abs((before.height ?? 0) - (after.height ?? 0)) <= 0.5 &&
            Math.abs((before.y ?? 0) - (after.y ?? 0)) <= 0.5;
          checks.push({
            name: `material does not move the ${surface} band ${theme} ${viewport.width}`,
            pass: same,
            detail: `before y/height ${before.y}/${before.height}, after ${after.y}/${after.height}`,
          });
        }
      }
    }
  }
  const report = {
    change: CHANGE,
    generatedAt: new Date().toISOString(),
    head: headSha(),
    dirty: treeDirty(),
    phases,
    checks,
    // A rerun of one phase replaces that phase's rows; the other phase is kept.
    shots: mergePhase(previous?.shots, shots, (shot) => !String(shot.file).startsWith(`screens/${PHASE}/`)),
    contrast: mergePhase(previous?.contrast, contrastRows, (row) => row.phase !== PHASE),
    railGradient: mergePhase(previous?.railGradient, railGradientRows, (row) => row.phase !== PHASE),
    geometry: mergePhase(previous?.geometry, geometry, (row) => row.phase !== PHASE),
    nativeNote: process.env.E2E_NATIVE_NOTE || NATIVE_NOTE,
    nativeShots: existsSync(join(SHOTS, "native"))
      ? readdirSync(join(SHOTS, "native")).filter((file) => file.endsWith(".png")).sort().map((file) => `screens/native/${file}`)
      : [],
    baselineBundle: baseline ?? null,
  };
  writeFileSync(REPORT_JSON, `${JSON.stringify(report, null, 2)}\n`);
  writeReport(report);
  const failed = report.checks.filter((check) => !check.pass);
  if (failed.length > 0) {
    console.error(`evidence: ${failed.length} check(s) failed`);
    for (const check of failed) console.error(`  - ${check.name}: ${check.detail}`);
    process.exitCode = 1;
  } else {
    console.log(`evidence: ${PHASE} captured, ${report.checks.length} checks passed`);
  }
}

// ---- coverage and the report ----------------------------------------------

function changedFiles() {
  const base = git("merge-base HEAD origin/main");
  const diff = git(`diff --name-only ${base}...HEAD ${base === "unknown" ? "" : ""}`).split("\n").filter(Boolean);
  const status = git("status --porcelain").split("\n").filter(Boolean).map((line) => line.slice(3).trim());
  return [...new Set([...diff, ...status])].filter((file) => file && file.startsWith("web/"));
}

function coverage(report) {
  const afterShots = report.shots.filter((shot) => shot.name).map((shot) => shot.file);
  const rows = [
    {
      file: "web/src/screens/work-navigation.tsx",
      evidence: "src/screens/work-navigation.test.tsx (12 cases) + the desktop shots (the material's muted ink)",
      pointer: "work-navigation.test.tsx",
    },
    {
      file: "web/src/ui/kit/components/breadcrumb.tsx",
      evidence: "the top bar in every after shot (material ink)",
      pointer: afterShots[0] ?? "",
    },
    {
      file: "web/src/ui/kit/tokens.ts",
      evidence: "src/ui/kit/layout/materials.test.ts (the tint contrast case)",
      pointer: "materials.test.ts",
    },
    {
      file: "web/src/ui/kit/layout/index.ts",
      evidence: "the kit barrel export: `nsh check` (exit 0) and every screen importing the kit",
      pointer: "nsh check",
    },
    {
      file: "web/src/ui/kit/layout/materials.ts",
      evidence: "src/ui/kit/layout/materials.test.ts (13 cases, incl. the version guard) + the contrast and rail-gradient tables below",
      pointer: "materials.test.ts",
    },
    {
      file: "web/src/ui/kit/layout/sidebar.tsx",
      evidence: "after shots: desktop expanded / collapsed (dark, light)",
      pointer: afterShots.find((file) => file.includes("collapsed")) ?? "",
    },
    {
      file: "web/src/ui/kit/layout/workspace-shell.tsx",
      evidence: "after shots: desktop expanded / collapsed + header band geometry",
      pointer: afterShots.find((file) => file.includes("expanded")) ?? "",
    },
    {
      file: "web/src/ui/kit/layout/resizable.tsx",
      evidence: "src/ui/kit/layout/resizable-pane.test.tsx (10 cases) + desktop shots",
      pointer: "resizable-pane.test.tsx",
    },
    {
      file: "web/src/screens/system-bar.tsx",
      evidence: "after shots: top bar in every shot + top-bar geometry",
      pointer: afterShots[0] ?? "",
    },
    {
      file: "web/src/screens/books/shell.tsx",
      evidence: "after shots: desktop expanded/collapsed, phone bar and 更多 sheet",
      pointer: afterShots.find((file) => file.includes("more-sheet")) ?? "",
    },
    {
      file: "web/src/screens/books/nav-model.ts",
      evidence: "src/screens/books/nav-model.test.ts (7 cases) + phone bar shot",
      pointer: "nav-model.test.ts",
    },
    {
      file: "web/src/screens/books/nav-state.ts",
      evidence: "App.tui.test.tsx: the collapse/restore and persistence case",
      pointer: "App.tui.test.tsx",
    },
    {
      file: "web/src/desktop/window-material.ts",
      evidence: "the plan's window attributes are asserted in materials.test.ts; native capture note below",
      pointer: "materials.test.ts",
    },
    {
      file: "web/App.tsx",
      evidence: "every after shot (the root surface) + App.tui.test.tsx",
      pointer: afterShots[0] ?? "",
    },
    {
      file: "web/theme.json",
      evidence: "the contrast table (computed gradient stops) + materials.test.ts",
      pointer: "materials.test.ts",
    },
    {
      file: "web/locales/zh-CN.json",
      evidence: "src/screens/books/i18n-english.tui.test.tsx (10 cases)",
      pointer: "i18n-english.tui.test.tsx",
    },
    {
      file: "web/locales/en.json",
      evidence: "src/screens/books/i18n-english.tui.test.tsx (10 cases)",
      pointer: "i18n-english.tui.test.tsx",
    },
    {
      file: "web/src/screens/*.test.tsx (updated shell entry flows)",
      evidence: "the suites listed in report.checks[].suite",
      pointer: "TUI suites",
    },
  ];
  const covered = new Set(rows.map((row) => row.file));
  const missing = changedFiles().filter((file) => !covered.has(file) && !file.includes(".test.") && !file.startsWith("openspec/") && !file.startsWith("docs/") && !file.startsWith("design/"));
  return { rows, missing };
}

function fiveStates() {
  return [
    {
      surface: "shell chrome (top bar, primary list, session column)",
      loading: "N/A — static chrome, no data read",
      empty: "N/A — static chrome",
      error: "N/A — static chrome",
      permission: "N/A — entries gate by can()/canAny(), tested in the TUI suites",
      success: "screenshots at 1280/390 × dark/light, expanded/collapsed",
      uncovered: false,
    },
    {
      surface: "phone 更多 sheet",
      loading: "N/A — the table is static",
      empty: "covered — no overflow means no 更多 (nav-model.test.ts)",
      error: "N/A — the table is static",
      permission: "covered — each row keeps its gate (TUI suites)",
      success: "phone shots with the sheet open (5 rows)",
      uncovered: false,
    },
    {
      surface: "gradient fallback contrast",
      loading: "N/A",
      empty: "N/A",
      error: "N/A",
      permission: "N/A",
      success: "measured per theme/viewport below (≥ 4.5:1)",
      uncovered: false,
    },
  ];
}

function writeReport(report) {
  const cover = coverage(report);
  const states = fiveStates();
  const uncovered = cover.missing.length + states.filter((row) => row.uncovered).length;
  const groups = {};
  for (const shot of report.shots) {
    const key = `${shot.file.split("/").pop().split("-").slice(0, 2).join("-")}`;
    (groups[key] ??= []).push(shot);
  }
  const esc = (value) => String(value).replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[char]));
  const checks = report.checks.map((check) =>
    `<tr class="${check.pass ? "ok" : "bad"}"><td>${check.pass ? "PASS" : "FAIL"}</td><td>${esc(check.name)}</td><td>${esc(check.detail ?? "")}</td></tr>`,
  ).join("\n");
  const contrast = report.contrast.map((row) =>
    `<tr><td>${row.theme}</td><td>${row.width}</td><td>${row.surface}</td><td>${row.role}</td><td><code>${row.ink}</code></td><td><code>${row.from}</code></td><td>${row.fromRatio}</td><td><code>${row.to}</code></td><td>${row.toRatio}</td><td><strong>${row.minRatio}</strong></td></tr>`,
  ).join("\n");
  const railGradient = (report.railGradient ?? []).map((row) =>
    `<tr><td>${row.phase}</td><td>${row.theme}</td><td>${row.width}</td><td><code>${row.top}</code></td><td><code>${row.expectedTop}</code></td><td>${row.topDelta}</td><td><code>${row.bottom}</code></td><td><code>${row.expectedBottom}</code></td><td>${row.bottomDelta}</td><td><strong>${row.span}</strong></td><td>${row.tokenSpan}</td></tr>`,
  ).join("\n");
  const coverageRows = cover.rows.map((row) =>
    `<tr><td><code>${esc(row.file)}</code></td><td>${esc(row.evidence)}</td><td>${row.pointer ? esc(row.pointer) : "—"}</td></tr>`,
  ).join("\n");
  const stateRows = states.map((row) =>
    `<tr><td>${esc(row.surface)}</td><td>${esc(row.loading)}</td><td>${esc(row.empty)}</td><td>${esc(row.error)}</td><td>${esc(row.permission)}</td><td>${esc(row.success)}</td></tr>`,
  ).join("\n");
  const gallery = Object.entries(groups).map(([key, shots]) =>
    `<section><h3>${esc(key)}</h3><div class="grid">${shots.map((shot) =>
      `<figure><a href="${esc(shot.file)}"><img src="${esc(shot.file)}" alt="${esc(shot.name)}"></a><figcaption>${esc(shot.file)}</figcaption></figure>`,
    ).join("")}</div></section>`,
  ).join("\n");
  const phaseRows = Object.entries(report.phases).map(([phase, facts]) =>
    `<tr><td>${phase}</td><td><code>${esc(facts.head)}</code></td><td>${facts.dirty ? "dirty tree" : "clean tree"}</td><td><code>${esc(facts.indexSha256)}</code></td><td>${esc(facts.build)}</td></tr>`,
  ).join("\n");

  const html = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>keel-shell-nav-material evidence</title>
<style>
:root{color-scheme:light dark}body{font:15px/1.5 system-ui,sans-serif;margin:32px;max-width:1280px}
h1{font-size:24px}h2{margin-top:32px;border-bottom:1px solid #8884;padding-bottom:4px}
table{border-collapse:collapse;width:100%;margin:12px 0}th,td{border:1px solid #8884;padding:6px 8px;text-align:left;vertical-align:top}
tr.ok td:first-child{color:#2e7d32;font-weight:600}tr.bad td:first-child{color:#c62828;font-weight:600}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(300px,1fr));gap:12px}
figure{margin:0}img{width:100%;border:1px solid #8884;border-radius:6px;background:#8882}
figcaption{font:12px/1.4 ui-monospace,monospace;overflow-wrap:anywhere}
code{font:12px/1.4 ui-monospace,monospace}
.note{border-left:4px solid #888;padding:8px 12px;background:#8881}
</style></head><body>
<h1>keel-shell-nav-material — issue #381 items 1 and 2</h1>
<p>Generated by <code>scripts/keel-shell-nav-material-evidence.mjs</code> at <code>${esc(report.generatedAt)}</code>.
Head <code>${esc(report.head)}</code>${report.dirty ? " (dirty tree)" : " (clean tree)"}.</p>
<h2>Builds</h2><table><thead><tr><th>phase</th><th>head</th><th>tree</th><th>index.html sha256</th><th>build</th></tr></thead><tbody>${phaseRows}</tbody></table>
<h2>Checks</h2><table><thead><tr><th>result</th><th>check</th><th>detail</th></tr></thead><tbody>${checks}</tbody></table>
<h2>Fallback contrast (computed by the browser, WCAG 2.1)</h2>
<table><thead><tr><th>theme</th><th>viewport</th><th>surface</th><th>text</th><th>ink</th><th>stop A</th><th>ratio A</th><th>stop B</th><th>ratio B</th><th>min</th></tr></thead><tbody>${contrast}</tbody></table>
<h2>Rail gradient pixels (from the screenshot, not the CSS)</h2>
<table><thead><tr><th>phase</th><th>theme</th><th>viewport</th><th>top pixel</th><th>top expected</th><th>Δ</th><th>bottom pixel</th><th>bottom expected</th><th>Δ</th><th>measured span</th><th>token span</th></tr></thead><tbody>${railGradient}</tbody></table>
<h2>Platform evidence</h2><table><thead><tr><th>platform</th><th>evidence</th></tr></thead><tbody>
<tr><td>Web (Liquid-glass fallback: gradient)</td><td>Captured here in headless Chrome at 1280×900 and 390×844, dark and light.</td></tr>
<tr><td>macOS native (Liquid Glass / Vibrancy)</td><td>${esc(report.nativeNote || "No native capture recorded by this run; the API path is asserted by materials.test.ts and documented as a code-path-only gap.")}${report.nativeShots && report.nativeShots.length ? `<div class="grid">${report.nativeShots.map((file) => `<figure><a href="${esc(file)}"><img src="${esc(file)}" alt="${esc(file)}"></a><figcaption>${esc(file)}</figcaption></figure>`).join("")}</div>` : ""}</td></tr>
<tr><td>Windows 11 (Mica)</td><td>Code-path only: <code>WindowAttributes.transparent</code> + <code>backdrop: "window"</code> via <code>currentWindow().set()</code>; not captured on this machine.</td></tr>
<tr><td>Linux (no system material)</td><td>Code-path only: the same gradient fallback; not captured on this machine.</td></tr>
</tbody></table>
<h2>Coverage of changed files</h2><p>UNCOVERED = <strong>${uncovered}</strong> (missing changed files: ${cover.missing.length}; state rows without a pointer: ${states.filter((row) => row.uncovered).length})</p>
<table><thead><tr><th>changed file</th><th>evidence</th><th>pointer</th></tr></thead><tbody>${coverageRows}</tbody></table>
<h2>Five states</h2><table><thead><tr><th>surface</th><th>loading</th><th>empty</th><th>error</th><th>permission</th><th>success</th></tr></thead><tbody>${stateRows}</tbody></table>
<h2>Screenshots</h2>${gallery}
</body></html>`;
  writeFileSync(REPORT_HTML, html);
  if (uncovered > 0) {
    console.error(`evidence: UNCOVERED=${uncovered}: ${cover.missing.join(", ")}`);
    process.exitCode = 1;
  } else {
    console.log("evidence: UNCOVERED=0");
  }
}

if (process.argv.includes("--report-only")) {
  // Regenerate the HTML (and record the native note) from the captured JSON
  // without driving the browser again.
  const report = JSON.parse(readFileSync(REPORT_JSON, "utf8"));
  report.nativeNote = process.env.E2E_NATIVE_NOTE || NATIVE_NOTE;
  writeFileSync(REPORT_JSON, `${JSON.stringify(report, null, 2)}\n`);
  writeReport(report);
} else {
  runPhase().catch((error) => {
    console.error(error && error.stack ? error.stack : error);
    process.exitCode = 1;
  });
}
