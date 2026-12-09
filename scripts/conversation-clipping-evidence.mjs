#!/usr/bin/env node
// Batch3 P1-1 · conversation clipping evidence.
//
// Generates, from a real browser and two real builds:
//   openspec/changes/keel-conversation-clipping/evidence/geometry.json
//   openspec/changes/keel-conversation-clipping/evidence/index.html
//   openspec/changes/keel-conversation-clipping/evidence/lsof.txt
//   openspec/changes/keel-conversation-clipping/evidence/shots/{before,after}/*.png
//
// Usage (from the repo root, after both web packages are built):
//   node web/dist/web/keel/Keel  # after: this worktree's build
//   # before: origin/main built in a sibling worktree
//   node scripts/conversation-clipping-evidence.mjs \
//     --before ../keel-p11-before/web/dist/web/keel/Keel \
//     --after web/dist/web/keel/Keel
//
// The script owns its servers (127.0.0.1 only, ports 13696/13697), closes
// them in `finally`, and writes the post-close `lsof` output next to the
// report. It never touches the release worktree or port 13750.
//
// Playwright is not a repo dependency: point PLAYWRIGHT_MODULE at an
// installed `playwright/index.mjs` (the npx cache is used by default) and
// PLAYWRIGHT_CHROMIUM at a Chrome for Testing binary (the ms-playwright cache
// is used by default).

import { execFileSync } from "node:child_process";
import { createServer } from "node:http";
import { inflateSync } from "node:zlib";
import { existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { extname, join, normalize, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { fileURLToPath } from "node:url";

const repoRoot = resolve(fileURLToPath(new URL("..", import.meta.url)));
const outDir = join(repoRoot, "openspec/changes/keel-conversation-clipping/evidence");
const shotsDir = join(outDir, "shots");

const args = process.argv.slice(2);
const argOf = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};

const beforeRoot = resolve(repoRoot, argOf("--before") ?? "../keel-p11-before/web/dist/web/keel/Keel");
const afterRoot = resolve(repoRoot, argOf("--after") ?? "web/dist/web/keel/Keel");
const widths = [
  { width: 1280, height: 900 },
  { width: 390, height: 844 },
];

const playwrightModule =
  process.env.PLAYWRIGHT_MODULE ??
  "/Users/kzf/.npm/_npx/9833c18b2d85bc59/node_modules/playwright/index.mjs";
const chromiumExecutable =
  process.env.PLAYWRIGHT_CHROMIUM ??
  "/Users/kzf/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";

for (const [name, path] of [["--before", beforeRoot], ["--after", afterRoot]]) {
  if (!existsSync(join(path, "index.html"))) {
    console.error(`${name} build not found: ${path} (expected index.html)`);
    process.exit(2);
  }
}
if (!existsSync(playwrightModule)) {
  console.error(`playwright module not found: ${playwrightModule}`);
  process.exit(2);
}
if (!existsSync(chromiumExecutable)) {
  console.error(`chromium not found: ${chromiumExecutable}`);
  process.exit(2);
}

mkdirSync(join(shotsDir, "before"), { recursive: true });
mkdirSync(join(shotsDir, "after"), { recursive: true });

const stamp = new Date().toISOString();
const results = [];
const lsofLines = [];
const servers = [];

/** One loopback static server: SPA fallback, no directory traversal. */
function startServer(root, port) {
  const types = {
    ".html": "text/html; charset=utf-8",
    ".js": "text/javascript; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".json": "application/json",
    ".png": "image/png",
    ".svg": "image/svg+xml",
    ".woff2": "font/woff2",
    ".wasm": "application/wasm",
    ".ico": "image/x-icon",
  };
  const server = createServer(async (request, response) => {
    try {
      const url = new URL(request.url ?? "/", "http://127.0.0.1");
      const path = normalize(decodeURIComponent(url.pathname));
      if (path.includes("..")) {
        response.writeHead(403).end();
        return;
      }
      const statOf = (candidate) => {
        try {
          return statSync(candidate);
        } catch {
          return null;
        }
      };
      let file = join(root, path);
      let info = statOf(file);
      if (!info || info.isDirectory()) {
        const index = join(file, "index.html");
        info = statOf(index);
        if (info) file = index;
      }
      if (!info) {
        file = join(root, "index.html");
        info = statOf(file);
      }
      response.writeHead(200, {
        "content-type": types[extname(file)] ?? "application/octet-stream",
        "cache-control": "no-store",
      });
      response.end(readFileSync(file));
    } catch (error) {
      response.writeHead(500, { "content-type": "text/plain" }).end(String(error));
    }
  });
  return new Promise((resolvePromise, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => {
      console.log(`serving ${root} on 127.0.0.1:${port}`);
      resolvePromise(server);
    });
  });
}

/** The page's geometry: header, clip box, list and every transcript leaf. */
async function measure(page) {
  return page.evaluate(() => {
    const boxOf = (element) => {
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return { x: rect.x, y: rect.y, width: rect.width, height: rect.height, bottom: rect.bottom, right: rect.right };
    };
    const header = document.querySelector('[data-testid="workspace-header"]');
    const viewport = document.querySelector('[data-testid="conversation-viewport"]');
    const list = document.querySelector('[data-testid="conversation-list"]');
    const clip = viewport ?? list;
    if (!header || !list || !clip) return { error: "missing header/list/clip" };
    const headerRect = header.getBoundingClientRect();
    const clipRect = clip.getBoundingClientRect();
    const isHeaderChild = (element) => header.contains(element);
    // The acceptance's "message text" leaves: the stress fixture's user and
    // assistant lines, plus the approval session's attachment row and input.
    // Run summaries, sender labels and timestamps are metadata and may be cut
    // by any scroll position; they are reported by the raw/painted counts.
    const isMessageLeaf = (text) =>
      /^压测消息 \d+：/.test(text) ||
      /^第 \d+ 条回复：/.test(text) ||
      text === "demo-shot.png" ||
      text === "38 KB" ||
      text === "image/png" ||
      text === "下载" ||
      text.startsWith("附件没有 fileId") ||
      text === "把 0.1.0 发布到生产环境，并附上截图。";
    const leaves = [...list.querySelectorAll("span")]
      .filter((span) => (span.textContent ?? "").trim().length > 0 && !isHeaderChild(span))
      .map((span) => {
        const rect = span.getBoundingClientRect();
        const raw = { x: rect.x, y: rect.y, width: rect.width, height: rect.height };
        const painted = {
          x: Math.max(rect.x, clipRect.x),
          y: Math.max(rect.y, clipRect.y),
          right: Math.min(rect.right, clipRect.right),
          bottom: Math.min(rect.bottom, clipRect.bottom),
        };
        painted.width = Math.max(0, painted.right - painted.x);
        painted.height = Math.max(0, painted.bottom - painted.y);
        const rawHeaderArea =
          Math.max(0, Math.min(rect.right, headerRect.right) - Math.max(rect.x, headerRect.x)) *
          Math.max(0, Math.min(rect.bottom, headerRect.bottom) - Math.max(rect.y, headerRect.y));
        const onScreen = rect.bottom > clipRect.top && rect.top < clipRect.bottom;
        return {
          text: (span.textContent ?? "").trim().slice(0, 40),
          raw,
          painted,
          onScreen,
          messageLeaf: isMessageLeaf((span.textContent ?? "").trim()),
          rawHeaderArea,
          onScreenHeaderArea: onScreen ? rawHeaderArea : 0,
          paintedHeaderArea:
            Math.max(0, Math.min(painted.right, headerRect.right) - Math.max(painted.x, headerRect.x)) *
            Math.max(0, Math.min(painted.bottom, headerRect.bottom) - Math.max(painted.y, headerRect.y)),
        };
      });
    const viewportStyle = viewport ? getComputedStyle(viewport) : null;
    const headerStyle = getComputedStyle(header);
    return {
      header: boxOf(header),
      clip: boxOf(clip),
      list: {
        ...boxOf(list),
        scrollTop: list.scrollTop,
        scrollHeight: list.scrollHeight,
        clientHeight: list.clientHeight,
      },
      viewport: viewport ? boxOf(viewport) : null,
      viewportStyle: viewportStyle
        ? { overflowX: viewportStyle.overflowX, overflowY: viewportStyle.overflowY, position: viewportStyle.position }
        : null,
      headerStyle: {
        backgroundColor: headerStyle.backgroundColor,
        backdropFilter: headerStyle.backdropFilter,
        position: headerStyle.position,
      },
      glass: !!document.querySelector('[data-testid="workspace-header-glass"]'),
      collar: !!document.querySelector('[data-testid="conversation-top-collar"]'),
      leaves: leaves.length,
      rawHeaderIntersections: leaves.filter((leaf) => leaf.rawHeaderArea > 0.5).map((leaf) => leaf.text),
      onScreenHeaderIntersections: leaves
        .filter((leaf) => leaf.messageLeaf && leaf.onScreenHeaderArea > 0.5)
        .map((leaf) => leaf.text),
      // Overscan that still paints into the header: exactly the clip failure
      // this change is about. A properly clipped overscan row has a zero-height
      // painted rect, so its paintedHeaderArea is 0.
      overscanWithoutClip: leaves
        .filter((leaf) => !leaf.onScreen && leaf.rawHeaderArea > 0.5 && leaf.paintedHeaderArea > 0.5)
        .map((leaf) => leaf.text),
      paintedHeaderIntersections: leaves.filter((leaf) => leaf.paintedHeaderArea > 0.5).map((leaf) => leaf.text),
    };
  });
}

async function openSession(page, title) {
  const back = page.locator('[role="button"][aria-label="返回会话列表"]');
  if ((await back.count()) > 0) {
    await back.first().click();
    await page.waitForTimeout(500);
  }
  const row = page.locator(`[role="button"][aria-label="打开会话 ${title}"]`).first();
  try {
    await row.waitFor({ state: "visible", timeout: 30_000 });
  } catch (error) {
    const diagnostics = await page.evaluate(() => ({
      url: location.href,
      text: document.body.innerText.slice(0, 400),
      rows: [...document.querySelectorAll('[role="button"]')]
        .map((element) => element.getAttribute("aria-label"))
        .filter(Boolean)
        .slice(0, 30),
    }));
    console.error("openSession diagnostics:", JSON.stringify(diagnostics, null, 1));
    await page.screenshot({ path: join(shotsDir, "open-session-timeout.png") });
    throw error;
  }
  await row.click();
  await page.waitForSelector('[data-testid="conversation-list"]', { timeout: 30_000 });
  await page.waitForTimeout(800);
}

async function setScroll(page, target) {
  // Twice: the first pass can reveal the back-to-bottom affordance, which
  // re-reserves 40px in the dock and moves the list's height; the second pass
  // lands the exact requested offset.
  for (let pass = 0; pass < 2; pass += 1) {
    await page.evaluate(
      ({ target }) => {
        const list = document.querySelector('[data-testid="conversation-list"]');
        if (!list) return;
        list.scrollTop = target === "max" ? list.scrollHeight : Number(target);
      },
      { target },
    );
    await page.waitForTimeout(pass === 0 ? 600 : 700);
  }
}

async function shot(page, variant, width, name) {
  await page.screenshot({ path: join(shotsDir, variant, `${name}-${width}.png`) });
}

async function headerBandShot(page, variant, width) {
  const header = await page.evaluate(() => {
    const element = document.querySelector('[data-testid="workspace-header"]');
    if (!element) return null;
    const rect = element.getBoundingClientRect();
    return { x: rect.x, y: Math.max(0, rect.y - 4), width: rect.width, height: rect.height + 8 };
  });
  if (!header) return;
  await page.screenshot({ path: join(shotsDir, variant, `header-band-${width}.png`), clip: header });
}

/** Put a control the review named (the attachment download button) on the
 * clip box's top edge, focus it by keyboard-visible focus, and measure the
 * ring's top band against the same band after blur. The fix is the explicit
 * `outline-offset: -2px` on transcript controls; the pixels prove the ring is
 * painted inside the clip, not just that the button rect is there. */
async function measureFocusRing(page, variant, width) {
  await page.evaluate(() => {
    const list = document.querySelector('[data-testid="conversation-list"]');
    if (list) list.scrollTop = Math.max(0, list.scrollHeight - list.clientHeight - 300);
  });
  await page.waitForTimeout(600);
  for (let pass = 0; pass < 4; pass += 1) {
    await page.evaluate(() => {
      const list = document.querySelector('[data-testid="conversation-list"]');
      const viewport = document.querySelector('[data-testid="conversation-viewport"]') ?? list;
      if (!list || !viewport) return;
      const clip = viewport.getBoundingClientRect();
      const target =
        [...document.querySelectorAll('[aria-label*="下载附件"]')].find((element) => element.getBoundingClientRect().height > 0) ??
        [...list.querySelectorAll('[role="button"][aria-label]')].find((element) => element.getBoundingClientRect().height > 0);
      if (target) list.scrollTop += target.getBoundingClientRect().top - clip.top;
    });
    await page.waitForTimeout(400);
  }
  const target = await page.evaluate(() => {
    const list = document.querySelector('[data-testid="conversation-list"]');
    const viewport = document.querySelector('[data-testid="conversation-viewport"]') ?? list;
    if (!list || !viewport) return { error: "missing list/viewport" };
    const clip = viewport.getBoundingClientRect();
    const element =
      [...document.querySelectorAll('[aria-label*="下载附件"]')].find((candidate) => candidate.getBoundingClientRect().height > 0) ??
      [...list.querySelectorAll('[role="button"][aria-label]')].find((candidate) => candidate.getBoundingClientRect().height > 0);
    if (!element) return { error: "no action in viewport" };
    const rect = element.getBoundingClientRect();
    return {
      label: element.getAttribute("aria-label"),
      x: rect.x,
      y: rect.y,
      width: rect.width,
      height: rect.height,
      clipTop: clip.top,
    };
  });
  if (target.error) return { target };

  // The attachment action is always visible; no hover is needed.
  const focused = await page.evaluate(
    ({ x, y }) => {
      const list = document.querySelector('[data-testid="conversation-list"]');
      const viewport = document.querySelector('[data-testid="conversation-viewport"]') ?? list;
      const element =
        [...document.querySelectorAll('[aria-label*="下载附件"]')].find((candidate) => Math.abs(candidate.getBoundingClientRect().y - y) < 2) ??
        document.elementFromPoint(x + 10, y + 10)?.closest('[role="button"][aria-label]');
      if (!element) return { error: "no focused element" };
      element.focus();
      const rect = element.getBoundingClientRect();
      const style = getComputedStyle(element);
      return {
        label: element.getAttribute("aria-label"),
        x: rect.x,
        y: rect.y,
        width: rect.width,
        height: rect.height,
        clipTop: viewport.getBoundingClientRect().top,
        outlineOffset: style.outlineOffset,
        outlineWidth: style.outlineWidth,
        focusVisible: element.matches(":focus-visible"),
      };
    },
    { x: target.x, y: target.y },
  );
  if (focused.error) return { target, focused };
  await page.waitForTimeout(250);

  const topClip = {
    x: Math.max(0, Math.round(focused.x) - 6),
    y: Math.max(0, Math.round(focused.clipTop)),
    width: Math.round(focused.width) + 12,
    height: 8,
  };
  const focusedShot = join(shotsDir, variant, `focus-ring-top-${width}.png`);
  await page.screenshot({ path: focusedShot, clip: topClip });
  await page.evaluate(() => document.activeElement?.blur());
  await page.waitForTimeout(250);
  const blurredShot = join(shotsDir, variant, `focus-ring-top-blurred-${width}.png`);
  await page.screenshot({ path: blurredShot, clip: topClip });
  // Restore the focus for the full-viewport evidence shot.
  await page.evaluate(
    ({ y }) => {
      const element = [...document.querySelectorAll('[aria-label*="下载附件"]')].find((candidate) => {
        const rect = candidate.getBoundingClientRect();
        return Math.abs(rect.y - y) < 2;
      });
      element?.focus();
    },
    { y: focused.y },
  );
  await page.waitForTimeout(200);

  const focusedPng = decodePng(readFileSync(focusedShot));
  const blurredPng = decodePng(readFileSync(blurredShot));
  // The top stroke, not the band maximum: sample the button's horizontal
  // midpoint (where an outset ring has no top stroke at all) over the top two
  // rows. Side strokes and the button's own highlight are outside this window.
  const center = Math.floor(focusedPng.width / 2);
  const topStroke = maxLuma(focusedPng, center - 6, 0, center + 6, 2);
  const topStrokeBlurred = maxLuma(blurredPng, center - 6, 0, center + 6, 2);
  return {
    target,
    focused,
    topClip,
    topStroke,
    topStrokeBlurred,
    focusedShot: focusedShot.slice(outDir.length + 1),
    blurredShot: blurredShot.slice(outDir.length + 1),
    pass:
      Number.parseFloat(focused.outlineOffset) <= -2 &&
      topStroke >= 60 &&
      topStroke - topStrokeBlurred >= 20,
  };
}

/** A minimal PNG reader for the screenshots this script takes (8-bit RGB/RGBA,
 * non-interlaced, as Playwright writes them). No image dependency: the focus
 * check needs the pixels, not a rendered comparison. */
function decodePng(buffer) {
  if (buffer.readUInt32BE(0) !== 0x89504e47) throw new Error("not a PNG");
  let position = 8;
  let width = 0;
  let height = 0;
  let colorType = 0;
  let bitDepth = 0;
  let interlace = 0;
  const idat = [];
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
    } else if (type === "IDAT") {
      idat.push(data);
    } else if (type === "IEND") {
      break;
    }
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
      } else if (filter !== 0) {
        throw new Error(`unknown PNG filter ${filter}`);
      }
      current[x] = value & 0xff;
    }
    current.copy(out, y * stride);
    previous = current;
  }
  return { width, height, channels, data: out };
}

/** The brightest luma in a rectangle of a decoded PNG. */
function maxLuma(png, x0, y0, x1, y1) {
  let max = 0;
  for (let y = Math.max(0, y0); y < Math.min(png.height, y1); y += 1) {
    for (let x = Math.max(0, x0); x < Math.min(png.width, x1); x += 1) {
      const at = (y * png.width + x) * png.channels;
      const luma = (png.data[at] + png.data[at + 1] + png.data[at + 2]) / 3;
      if (luma > max) max = luma;
    }
  }
  return Math.round(max);
}

function runLsof() {
  for (const port of [13696, 13697]) {
    try {
      const output = execFileSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], {
        encoding: "utf8",
        stdio: ["ignore", "pipe", "ignore"],
      });
      lsofLines.push(`port ${port}: ${output.trim() || "(no listener)"}`);
    } catch {
      lsofLines.push(`port ${port}: no listener`);
    }
  }
}

let browser;
try {
  const { chromium } = await import(pathToFileURL(playwrightModule).href);
  servers.push(await startServer(beforeRoot, 13696));
  servers.push(await startServer(afterRoot, 13697));

  browser = await chromium.launch({ executablePath: chromiumExecutable, headless: true });

  for (const variant of [
    { tag: "before", port: 13696 },
    { tag: "after", port: 13697 },
  ]) {
    for (const { width, height } of widths) {
      const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 });
      const page = await context.newPage();
      const states = [];
      const consoleErrors = [];
      page.on("pageerror", (error) => consoleErrors.push(String(error)));

      const record = async (state, name) => {
        const geometry = await measure(page);
        const pass =
          !geometry.error &&
          (state.passWithoutViewport
            ? geometry.clip.y >= geometry.header.y + geometry.header.height - 1
            : true) &&
          (geometry.viewport
            ? geometry.viewport.y >= geometry.header.y + geometry.header.height - 1
            : true) &&
          geometry.onScreenHeaderIntersections.length === 0 &&
          geometry.paintedHeaderIntersections.length === 0 &&
          geometry.overscanWithoutClip.length === 0;
        states.push({
          state,
          screenshot: `shots/${variant.tag}/${name}-${width}.png`,
          geometry,
          pass,
        });
      };

      // 1. The approval session is the audit's own short-ish long session:
      //    its content is 927px tall at 1280 and 948px at 390.
      await page.goto(`http://127.0.0.1:${variant.port}/?fixture=1`, { waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.body.innerText.includes("发布审批"), { timeout: 30_000 }).catch(() => {});
      await page.waitForTimeout(1600);
      await openSession(page, "发布审批");

      await setScroll(page, 236);
      await shot(page, variant.tag, width, "approval-scroll236");
      await headerBandShot(page, variant.tag, width);
      await record({ name: "approval-scroll236", passWithoutViewport: true }, "approval-scroll236");

      await setScroll(page, "max");
      await shot(page, variant.tag, width, "approval-scrollmax");
      await record({ name: "approval-scrollmax", passWithoutViewport: true }, "approval-scrollmax");

      // 2. Short session: pinned to the bottom, no recovery affordance.
      await openSession(page, "发布准备周报");
      await shot(page, variant.tag, width, "short-session");
      await headerBandShot(page, variant.tag, width);
      const shortGeometry = await measure(page);
      const backToBottom = await page.evaluate(
        () => !!document.querySelector('[data-testid="composer-back-to-bottom"]'),
      );
      const composer = await page.evaluate(() => {
        const element = document.querySelector('[data-testid="composer-dock"]');
        if (!element) return null;
        const rect = element.getBoundingClientRect();
        return { y: rect.y, bottom: rect.bottom };
      });
      states.push({
        state: { name: "short-session", passWithoutViewport: true },
        screenshot: `shots/${variant.tag}/short-session-${width}.png`,
        geometry: shortGeometry,
        backToBottom,
        composer,
        pass:
          !shortGeometry.error &&
          !backToBottom &&
          shortGeometry.paintedHeaderIntersections.length === 0 &&
          shortGeometry.clip.y >= shortGeometry.header.y + shortGeometry.header.height - 1,
      });

      // 3. The 1000-message stress session at max and at 236.
      await page.goto(`http://127.0.0.1:${variant.port}/?fixture=1&stress=1000`, {
        waitUntil: "domcontentloaded",
      });
      await page.waitForFunction(() => document.body.innerText.includes("压测消息 500"), {
        timeout: 40_000,
      }).catch(() => {});
      await page.waitForTimeout(1600);
      await openSession(page, "1000 条消息（压测）");
      await setScroll(page, "max");
      await shot(page, variant.tag, width, "stress-max");
      await record({ name: "stress-max", passWithoutViewport: true }, "stress-max");
      await setScroll(page, 236);
      await shot(page, variant.tag, width, "stress-scroll236");
      await record({ name: "stress-scroll236", passWithoutViewport: true }, "stress-scroll236");

      // 4. Keyboard focus: the action nearest the viewport's top edge. The
      //    ring must be inset (a 2px outward outline would be clipped).
      await openSession(page, "发布审批");
      const focusRing = await measureFocusRing(page, variant.tag, width);
      await shot(page, variant.tag, width, "focus-ring");
      states.push({
        state: { name: "focus-ring" },
        screenshot: `shots/${variant.tag}/focus-ring-${width}.png`,
        focus: focusRing.focused ?? focusRing.target,
        focusRing,
        pass:
          !!focusRing &&
          !focusRing.error &&
          !focusRing.focused?.error &&
          Number.parseFloat(focusRing.focused?.outlineOffset ?? "0") <= -2 &&
          focusRing.focused.y >= focusRing.focused.clipTop &&
          focusRing.pass === true,
      });

      results.push({ variant: variant.tag, width, height, states, consoleErrors });
      await context.close();
    }
  }
} finally {
  if (browser) await browser.close().catch(() => {});
  await Promise.all(servers.map((server) => new Promise((resolveClose) => server.close(resolveClose))));
  runLsof();
}

const summary = {
  before: results.filter((result) => result.variant === "before"),
  after: results.filter((result) => result.variant === "after"),
};
const allAfterPass = summary.after.every((result) => result.states.every((state) => state.pass));
const failed = [];
for (const result of results) {
  for (const state of result.states) {
    if (!state.pass) failed.push(`${result.variant} ${result.width} ${state.state.name}`);
  }
}

const evidence = {
  change: "keel-conversation-clipping",
  generatedAt: stamp,
  command:
    "node scripts/conversation-clipping-evidence.mjs --before ../keel-p11-before/web/dist/web/keel/Keel --after web/dist/web/keel/Keel",
  builds: { before: beforeRoot, after: afterRoot },
  playwright: playwrightModule,
  chromium: chromiumExecutable,
  assertion:
    "Every on-screen message text leaf (stress user/assistant lines; the approval session's attachment row and input) must have zero rect intersection with workspace-header. Virtualizer overscan above the clip box must be clipped (overscanWithoutClip = 0); raw/painted counts are diagnostics. The clip box's top edge must be at or below the header's bottom edge. A focused action flush with the clip top must paint its top stroke at the button's horizontal midpoint (outline-offset -2px).",
  summary: {
    allAfterPass,
    failed,
    viewports: results.map((result) => ({
      variant: result.variant,
      width: result.width,
      height: result.height,
      headerSolid: (() => {
        const first = result.states[0]?.geometry;
        return first?.headerStyle?.backgroundColor ?? null;
      })(),
      hasViewport: result.states.some((state) => !!state.geometry?.viewport),
      maxOnScreenHeaderIntersections: Math.max(
        ...result.states.map((state) => state.geometry?.onScreenHeaderIntersections?.length ?? 0),
      ),
      maxPaintedHeaderIntersections: Math.max(
        ...result.states.map((state) => state.geometry?.paintedHeaderIntersections?.length ?? 0),
      ),
      maxRawHeaderIntersections: Math.max(
        ...result.states.map((state) => state.geometry?.rawHeaderIntersections?.length ?? 0),
      ),
      focusRing: (() => {
        const state = result.states.find((entry) => entry.focusRing && !entry.focusRing.error);
        return state
          ? {
              topStroke: state.focusRing.topStroke,
              topStrokeBlurred: state.focusRing.topStrokeBlurred,
              outlineOffset: state.focusRing.focused?.outlineOffset ?? null,
              pass: state.focusRing.pass,
            }
          : null;
      })(),
      consoleErrors: result.consoleErrors,
    })),
  },
  results,
};

writeFileSync(join(outDir, "geometry.json"), JSON.stringify(evidence, null, 2));
writeFileSync(join(outDir, "lsof.txt"), lsofLines.join("\n") + "\n");

function escapeHtml(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
}

const rows = [];
for (const result of results) {
  for (const state of result.states) {
    rows.push(`<tr>
      <td>${escapeHtml(result.variant)}</td>
      <td>${result.width}</td>
      <td>${escapeHtml(state.state.name)}</td>
      <td>${state.pass ? "PASS" : "FAIL"}</td>
      <td>${state.geometry?.viewport?.y ?? state.geometry?.clip?.y ?? "-"}</td>
      <td>${state.geometry?.header ? state.geometry.header.y + state.geometry.header.height : "-"}</td>
      <td>${state.geometry?.onScreenHeaderIntersections?.length ?? "-"}</td>
      <td>${state.geometry?.rawHeaderIntersections?.length ?? "-"}</td>
      <td>${state.geometry?.paintedHeaderIntersections?.length ?? "-"}</td>
      <td>${escapeHtml(state.geometry?.headerStyle?.backgroundColor ?? "-")}</td>
      <td>${state.geometry?.viewport ? escapeHtml(state.geometry.viewportStyle?.overflowY) : "n/a"}</td>
    </tr>`);
  }
}
const gallery = results
  .map(
    (result) => `<h2>${escapeHtml(result.variant)} · ${result.width}×${result.height}</h2>
${result.states
  .map(
    (state) => `<figure>
  <img src="${escapeHtml(state.screenshot)}" alt="${escapeHtml(state.state.name)}" />
  <figcaption>${escapeHtml(state.state.name)} · ${state.pass ? "PASS" : "FAIL"} · on-screen→header ${state.geometry?.onScreenHeaderIntersections?.length ?? "-"} · raw→header ${state.geometry?.rawHeaderIntersections?.length ?? "-"}${state.focusRing && !state.focusRing.error ? ` · top stroke ${state.focusRing.topStroke} vs blurred ${state.focusRing.topStrokeBlurred}` : ""}</figcaption>
</figure>`,
  )
  .join("\n")}`,
  )
  .join("\n");

writeFileSync(
  join(outDir, "index.html"),
  `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8" />
<title>keel-conversation-clipping evidence</title>
<style>
body{font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;background:#161616;color:#d4d4d4;margin:24px}
h1,h2{font-weight:600} table{border-collapse:collapse;margin:16px 0;width:100%}
th,td{border:1px solid #333;padding:6px 8px;text-align:left;font-size:12px}
figure{margin:24px 0} img{max-width:100%;border:1px solid #333}
figcaption{color:#b5b5b5;font-size:12px;margin-top:6px}
code{background:#222;padding:2px 4px;border-radius:4px}
</style></head>
<body>
<h1>Batch3 P1-1 · conversation clipping</h1>
<p>Generated by <code>scripts/conversation-clipping-evidence.mjs</code> at ${escapeHtml(stamp)}.</p>
<p>All after states: <strong>${allAfterPass ? "PASS" : "FAIL"}</strong>${failed.length ? ` — failed: ${escapeHtml(failed.join(", "))}` : ""}</p>
<table><thead><tr><th>build</th><th>width</th><th>state</th><th>verdict</th><th>clip.top</th><th>header.bottom</th><th>on-screen ∩ header</th><th>raw ∩ header</th><th>painted ∩ header</th><th>header bg</th><th>clip overflowY</th></tr></thead>
<tbody>${rows.join("\n")}</tbody></table>
<p>Assertion: ${escapeHtml(evidence.assertion)}</p>
<h2>Post-close listeners</h2><pre>${escapeHtml(lsofLines.join("\n"))}</pre>
${gallery}
</body></html>
`,
);

console.log(`geometry: ${join(outDir, "geometry.json")}`);
console.log(`report:   ${join(outDir, "index.html")}`);
console.log(`allAfterPass=${allAfterPass} failed=${failed.length}`);
process.exit(allAfterPass ? 0 : 1);
