#!/usr/bin/env node
// Evidence for keel-conversation-top-veil (issue #124).
//
// Builds on the clipping evidence: same two server pattern, same two views,
// but the metric is the one the vision review used — glyph ink in the first
// rows inside the clip, wherever a line straddles the clip top (footer, sender,
// timestamp, message; nothing excluded).
//
//   node scripts/conversation-top-veil-evidence.mjs \
//     --before ../keel-7d1eeb13/web/dist/web/keel/Keel \
//     --after web/dist/web/keel/Keel
//
// Writes evidence/geometry.json, evidence/index.html, evidence/lsof.txt and
// 1x screenshots under evidence/shots/{before,after}. Owns ports 13696/13697,
// closes both servers and the browser in `finally`.

import { createServer } from "node:http";
import { existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { extname, join, normalize, resolve } from "node:path";
import { inflateSync } from "node:zlib";
import { fileURLToPath } from "node:url";
import { execFileSync } from "node:child_process";
import { pathToFileURL } from "node:url";

const repoRoot = resolve(fileURLToPath(new URL("..", import.meta.url)));
const outDir = join(repoRoot, "openspec/changes/keel-conversation-top-veil/evidence");
const shotsDir = join(outDir, "shots");

const args = process.argv.slice(2);
const argOf = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};
const beforeRoot = resolve(repoRoot, argOf("--before") ?? "../keel-7d1eeb13/web/dist/web/keel/Keel");
const afterRoot = resolve(repoRoot, argOf("--after") ?? "web/dist/web/keel/Keel");
// `--after-only`: run just the fixed build (no old-head worktree needed), so the
// pixel oracle is a repeatable gate any checkout can run and that exits
// non-zero when a band row exceeds the residual budget. Without this flag the
// script also renders the old head and reports its reds (the before/after
// evidence), which needs a sibling build.
const afterOnly = args.includes("--after-only");
const playwrightModule =
  process.env.PLAYWRIGHT_MODULE ?? "/Users/kzf/.npm/_npx/9833c18b2d85bc59/node_modules/playwright/index.mjs";
const chromiumExecutable =
  process.env.PLAYWRIGHT_CHROMIUM ??
  "/Users/kzf/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";

for (const [name, path] of [
  ["--after", afterRoot],
  ...(afterOnly ? [] : [["--before", beforeRoot]]),
]) {
  if (!existsSync(join(path, "index.html"))) {
    console.error(`${name} build not found: ${path}`);
    process.exit(2);
  }
}

mkdirSync(join(shotsDir, "before"), { recursive: true });
mkdirSync(join(shotsDir, "after"), { recursive: true });

// The clip top is y=96 at both widths (system bar 48 + header 48).
const CLIP_TOP = 96;
// A glyph row counts as ink when its luma is this far above the background
// (22). 96 is ~4x the background and well above the veil's 0.96 alpha result.
const INK_LUMA = 96;
// The strong section is the veil's near-opaque part: TRANSCRIPT_MAX_LINE_BOX in
// conversation.tsx (34px = 17 x 2px steps at alpha >= 0.958). The residual
// budget MUST cover the whole strong section, not just its first 12 rows: a
// fragment below row 12 but still inside the strong section is equally "cut".
const STRONG_SECTION_ROWS = 34;
const BAND_ROWS = STRONG_SECTION_ROWS;
// The acceptance line for the remnant: a cut glyph must be visually
// indistinguishable from the background, not merely below high contrast. Every
// row of the strong section inside the clip must stay at background + 8 luma or
// less (background 22 → ≤ 30); the veil's ≥ 0.958 strong section composites a
// 212-luma glyph to at most 30. The evidence records the measured peak per row
// and the WCAG contrast of the worst residual against the background.
const BACKGROUND_LUMA = 22;
const RESIDUAL_BUDGET = 8;
const RESIDUAL_ROWS = STRONG_SECTION_ROWS;
// Focus ring baseline: the suspended veil paints the ring's top stroke at full
// contrast. The measured value is 146 luma at both widths; a regression below
// 120 means the suspension stopped working or the ring got dimmed again.
const FOCUS_BASELINE_LUMA = 120;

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
    } else if (type === "IDAT") idat.push(data);
    else if (type === "IEND") break;
    position += 12 + length;
  }
  if (bitDepth !== 8 || interlace !== 0 || (colorType !== 2 && colorType !== 6)) {
    throw new Error(`unsupported PNG: depth=${bitDepth} color=${colorType}`);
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
  return { width, height, channels, data: out };
}

/** Rows (relative to CLIP_TOP) that hold glyph ink, and their peak luma.
 * `x0`/`x1` bound the transcript column: the clip band is measured inside the
 * conversation pane, never across the sidebar or the system bar.
 * `residualRows` reports the measured peak of EVERY row in the acceptance
 * window (not just ink rows) plus the WCAG contrast of the worst residual
 * against the background, so "invisible" is a measured claim. */
function wcagContrast(lumaA, lumaB) {
  const srgb = (channel) => {
    const c = channel / 255;
    return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
  };
  // The band is grayscale in practice; treat the luma as each channel.
  const lA = 0.2126 * srgb(lumaA) + 0.7152 * srgb(lumaA) + 0.0722 * srgb(lumaA);
  const lB = 0.2126 * srgb(lumaB) + 0.7152 * srgb(lumaB) + 0.0722 * srgb(lumaB);
  const [lighter, darker] = lA >= lB ? [lA, lB] : [lB, lA];
  return (lighter + 0.05) / (darker + 0.05);
}

function bandInk(png, x0 = 0, x1 = png.width) {
  const rows = [];
  const residualRows = [];
  let peak = 0;
  let residualPeak = 0;
  for (let dy = 0; dy < BAND_ROWS; dy += 1) {
    const y = CLIP_TOP + dy;
    if (y >= png.height) break;
    let rowPeak = 0;
    for (let x = Math.max(0, x0); x < Math.min(png.width, x1); x += 1) {
      const at = (y * png.width + x) * png.channels;
      const luma = (png.data[at] + png.data[at + 1] + png.data[at + 2]) / 3;
      if (luma > rowPeak) rowPeak = luma;
    }
    const rounded = Math.round(rowPeak);
    if (dy < RESIDUAL_ROWS) {
      residualRows.push({ dy, peak: rounded });
      if (rounded > residualPeak) residualPeak = rounded;
    }
    if (rowPeak >= INK_LUMA) rows.push({ dy, peak: rounded });
    if (rowPeak > peak) peak = rowPeak;
  }
  return {
    inkRows: rows.length,
    rows,
    peak: Math.round(peak),
    residualRows,
    residualPeak,
    residualOverBudget: residualRows.filter((row) => row.peak > BACKGROUND_LUMA + RESIDUAL_BUDGET),
    residualContrast: Number(wcagContrast(residualPeak, BACKGROUND_LUMA).toFixed(2)),
  };
}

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
  };
  const server = createServer(async (request, response) => {
    try {
      const url = new URL(request.url ?? "/", "http://127.0.0.1");
      const path = normalize(decodeURIComponent(url.pathname));
      if (path.includes("..")) return response.writeHead(403).end();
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
      response.writeHead(500).end(String(error));
    }
  });
  return new Promise((res, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => {
      console.log(`serving ${root} on 127.0.0.1:${port}`);
      res(server);
    });
  });
}

async function openSession(page, title) {
  const back = page.locator('[role="button"][aria-label="返回会话列表"]');
  if ((await back.count()) > 0) {
    await back.first().click();
    await page.waitForTimeout(500);
  }
  const row = page.locator(`[role="button"][aria-label="打开会话 ${title}"]`).first();
  await row.waitFor({ state: "visible", timeout: 30_000 });
  await row.click();
  await page.waitForSelector('[data-testid="conversation-list"]', { timeout: 30_000 });
  await page.waitForTimeout(900);
}

async function setScroll(page, target) {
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

/** Scroll so a chosen text leaf's top sits on the clip line: the worst case
 * the review describes (a half line exactly at the edge). */
async function alignLeafToClipTop(page, prefix) {
  const aligned = await page.evaluate(
    ({ prefix, clipTop }) => {
      const list = document.querySelector('[data-testid="conversation-list"]');
      if (!list) return null;
      const leaf = [...document.querySelectorAll("span")].find((span) =>
        (span.textContent ?? "").trim().startsWith(prefix),
      );
      if (!leaf) return null;
      list.scrollTop += leaf.getBoundingClientRect().top - clipTop;
      return (leaf.textContent ?? "").trim().slice(0, 40);
    },
    { prefix, clipTop: CLIP_TOP },
  );
  await page.waitForTimeout(800);
  return aligned;
}

const lsofLines = [];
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

const results = [];
const servers = [];
let browser;
try {
  const { chromium } = await import(pathToFileURL(playwrightModule).href);
  if (!afterOnly) servers.push(await startServer(beforeRoot, 13696));
  servers.push(await startServer(afterRoot, 13697));
  browser = await chromium.launch({ executablePath: chromiumExecutable, headless: true });

  const variants = afterOnly
    ? [{ tag: "after", port: 13697 }]
    : [
        { tag: "before", port: 13696 },
        { tag: "after", port: 13697 },
      ];
  for (const variant of variants) {
    for (const { width, height } of [
      { width: 1280, height: 900 },
      { width: 390, height: 844 },
    ]) {
      const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 });
      const page = await context.newPage();
      const states = [];

      const shot = async (name) => {
        const path = join(shotsDir, variant.tag, `${name}-${width}.png`);
        await page.screenshot({ path });
        return path;
      };
      const scrollState = () =>
        page.evaluate(() => {
          const list = document.querySelector('[data-testid="conversation-list"]');
          return list
            ? { scrollTop: Math.round(list.scrollTop), scrollHeight: list.scrollHeight, clientHeight: list.clientHeight }
            : null;
        });
      const paneOf = () =>
        page.evaluate(() => {
          const viewport = document.querySelector('[data-testid="conversation-viewport"]');
          if (!viewport) return { x0: 0, x1: window.innerWidth };
          const rect = viewport.getBoundingClientRect();
          return { x0: Math.round(rect.left), x1: Math.round(rect.right) };
        });
      // The veil's rendered height (for the P2 line-box bound) and the tallest
      // line box the transcript actually lays out: the maximum computed
      // `line-height` of every visible span inside the list. The veil must be at
      // least that tall, so a line of any supported size is fully covered.
      const veilMetrics = () =>
        page.evaluate(() => {
          const veil = document.querySelector('[data-testid="conversation-top-collar"]');
          const list = document.querySelector('[data-testid="conversation-list"]');
          let maxLineBox = 0;
          if (list) {
            for (const span of list.querySelectorAll("span")) {
              const lh = Number.parseFloat(getComputedStyle(span).lineHeight);
              if (Number.isFinite(lh) && lh > maxLineBox) maxLineBox = lh;
            }
          }
          return {
            veilHeight: veil ? Math.round(veil.getBoundingClientRect().height) : 0,
            maxLineBox: Math.round(maxLineBox * 10) / 10,
          };
        });
      const record = async (name, path, expectMax = false) => {
        const png = decodePng(readFileSync(path));
        const pane = await paneOf();
        const band = bandInk(png, pane.x0, pane.x1);
        const scroll = await scrollState();
        const veil = await veilMetrics();
        // A "max" state that is not at the bottom would silently duplicate the
        // 236 state (the merged evidence did that once); fail instead.
        const atBottom =
          !expectMax ||
          (scroll !== null && scroll.scrollTop >= scroll.scrollHeight - scroll.clientHeight - 1);
        states.push({
          name,
          screenshot: path.slice(outDir.length + 1),
          width,
          pane,
          scroll,
          veil,
          band,
          // Three gates: no high-contrast ink (the old-head separator), no row
          // above the residual budget (the issue #124 acceptance line), and the
          // veil covers at least the tallest rendered line box (the P2 bound).
          pass:
            band.inkRows === 0 &&
            band.residualOverBudget.length === 0 &&
            veil.veilHeight >= veil.maxLineBox &&
            atBottom,
        });
      };

      // 1. The stress session at max and at 236 (the review's two states).
      await page.goto(`http://127.0.0.1:${variant.port}/?fixture=1&stress=1000`, {
        waitUntil: "domcontentloaded",
      });
      await page.waitForFunction(() => document.body.innerText.includes("压测消息 500"), {
        timeout: 40_000,
      }).catch(() => {});
      await page.waitForTimeout(1600);
      await openSession(page, "1000 条消息（压测）");
      await setScroll(page, "max");
      await record("stress-max", await shot("stress-max"), true);
      await setScroll(page, 236);
      await record("stress-scroll236", await shot("stress-scroll236"));

      // 2. A footer line aligned exactly on the clip top (the review's
      //    "half line at the edge" state).
      await setScroll(page, "max");
      const alignedLeaf = await alignLeafToClipTop(page, "完成 · 800ms");
      await record("footer-at-edge", await shot("footer-at-edge"));
      states[states.length - 1].alignedLeaf = alignedLeaf;

      // 3. Focus at the edge: the ring's top stroke with the veil present
      //    (old head, dimmed) vs suspended (new head, full contrast).
      await setScroll(page, "max");
      // At the bottom the list cannot scroll further, so back off first and
      // then align the first action onto the clip line.
      await page.evaluate(() => {
        const list = document.querySelector('[data-testid="conversation-list"]');
        if (list) list.scrollTop = Math.max(0, list.scrollTop - 500);
      });
      await page.waitForTimeout(500);
      await page.mouse.move(width / 2, CLIP_TOP + 120);
      await page.waitForTimeout(400);
      // Put the first visible action exactly on the clip line, one scroll per
      // pass (the list may re-measure), then focus it.
      for (let pass = 0; pass < 4; pass += 1) {
        await page.evaluate(({ clipTop }) => {
          const list = document.querySelector('[data-testid="conversation-list"]');
          if (!list) return;
          const top = [...list.querySelectorAll('[role="button"][aria-label]')]
            .map((candidate) => ({ candidate, rect: candidate.getBoundingClientRect() }))
            .filter(({ rect }) => rect.height > 0 && rect.bottom > clipTop)
            .sort((a, b) => a.rect.top - b.rect.top)[0];
          if (top) list.scrollTop += top.rect.top - clipTop;
        }, { clipTop: CLIP_TOP });
        await page.waitForTimeout(450);
      }
      const focused = await page.evaluate(({ clipTop }) => {
        const list = document.querySelector('[data-testid="conversation-list"]');
        const viewport = document.querySelector('[data-testid="conversation-viewport"]');
        const clip = viewport.getBoundingClientRect();
        const top = [...list.querySelectorAll('[role="button"][aria-label]')]
          .map((candidate) => ({ candidate, rect: candidate.getBoundingClientRect() }))
          .filter(({ rect }) => rect.height > 0 && rect.bottom > clip.top && rect.top < clip.bottom)
          .sort((a, b) => a.rect.top - b.rect.top)[0];
        if (!top) return { error: "no action" };
        top.candidate.focus();
        const rect = top.candidate.getBoundingClientRect();
        return {
          label: top.candidate.getAttribute("aria-label"),
          x: Math.round(rect.x),
          y: Math.round(rect.y),
          width: Math.round(rect.width),
          clipTop: Math.round(clip.top),
          outlineOffset: getComputedStyle(top.candidate).outlineOffset,
          veilPresent: !!document.querySelector('[data-testid="conversation-top-collar"]'),
        };
      }, { clipTop: CLIP_TOP });
      await page.waitForTimeout(400);
      const focusBand = focused.error
        ? { error: focused.error }
        : { path: join(shotsDir, variant.tag, `focus-at-veil-${width}.png`) };
      const focusCrop = focused.error
        ? null
        : {
            x: Math.max(0, focused.x - 10),
            y: CLIP_TOP,
            width: focused.width + 20,
            height: 16,
          };
      if (focusBand.path && focusCrop) {
        await page.screenshot({ path: focusBand.path });
        await page.screenshot({
          path: join(shotsDir, variant.tag, `focus-at-veil-crop-${width}.png`),
          clip: focusCrop,
        });
        const png = decodePng(readFileSync(focusBand.path));
        const center = focused.x + Math.floor(focused.width / 2);
        let stroke = 0;
        for (let dy = 0; dy < 4; dy += 1) {
          for (let dx = -6; dx <= 6; dx += 1) {
            const at = ((CLIP_TOP + dy) * png.width + center + dx) * png.channels;
            const luma = (png.data[at] + png.data[at + 1] + png.data[at + 2]) / 3;
            if (luma > stroke) stroke = luma;
          }
        }
        // P2 from the vision report: the veil dims the ring's top stroke. The
        // fix suspends the veil while the transcript has focus, so the stroke
        // returns to full contrast (>= FOCUS_BASELINE_LUMA against a 22
        // background); the exit gate counts this state too.
        states.push({
          name: "focus-at-veil",
          screenshot: focusBand.path.slice(outDir.length + 1),
          crop: `shots/${variant.tag}/focus-at-veil-crop-${width}.png`,
          width,
          focus: focused,
          ringTopStroke: Math.round(stroke),
          aligned: Math.abs(focused.y - focused.clipTop) <= 2,
          pass: Math.abs(focused.y - focused.clipTop) <= 2 && Math.round(stroke) >= FOCUS_BASELINE_LUMA,
        });
      }

      // 4. The 1x crop the review asked for, around the clip band only.
      const crop = { x: 0, y: CLIP_TOP - 12, width, height: 44 };
      await page.screenshot({
        path: join(shotsDir, variant.tag, `clip-band-${width}.png`),
        clip: crop,
      });

      // 5. The largest supported line box: a Markdown h1 (TextView's 34px line
      //    box) aligned on the clip top. The `headings` fixture is evidence-only
      // 5. The text bound (34px h1 line box) and the documented media
      //    exemption: a tall block image may exceed the line box, but the
      //    viewport clips it at the clip top — it is never painted into the
      //    header, and the veil makes no glyph claim about it. Both run for
      //    `after` alone: the old head has neither the fixture nor a veil bound.
      if (variant.tag === "after") {
        await page.goto(`http://127.0.0.1:${variant.port}/?fixture=1&headings=1`, {
          waitUntil: "domcontentloaded",
        });
        // This state is MANDATORY on the fixed build: a missing fixture is a
        // failure, not a silent skip (the `--after-only` gate must enforce the
        // heading claim it reports).
        const hasHeadingSession = await page
          .waitForFunction(() => document.body.innerText.includes("标题行高度（压测）"), {
            timeout: 40_000,
          })
          .then(() => true)
          .catch(() => false);
        if (!hasHeadingSession) {
          states.push({
            name: "heading-at-edge",
            width,
            screenshot: "",
            pass: false,
            error: "heading fixture session missing",
            band: { inkRows: 0, rows: [], peak: 0, residualRows: [], residualPeak: 0, residualOverBudget: [], residualContrast: 1 },
          });
        } else {
          await page.waitForTimeout(1200);
          await openSession(page, "标题行高度（压测）");
          await setScroll(page, "max");
          const headingLeaf = await alignLeafToClipTop(page, "一级标题");
          const headingPath = await shot("heading-at-edge");
          const headingPng = decodePng(readFileSync(headingPath));
          const headingPane = await paneOf();
          const headingBand = bandInk(headingPng, headingPane.x0, headingPane.x1);
          const headingVeil = await veilMetrics();
          const headingScroll = await scrollState();
          states.push({
            name: "heading-at-edge",
            screenshot: headingPath.slice(outDir.length + 1),
            width,
            pane: headingPane,
            scroll: headingScroll,
            veil: headingVeil,
            band: headingBand,
            alignedLeaf: headingLeaf,
            pass:
              headingLeaf !== null &&
              headingBand.inkRows === 0 &&
              headingBand.residualOverBudget.length === 0 &&
              headingVeil.veilHeight >= headingVeil.maxLineBox &&
              headingVeil.maxLineBox >= 33,
          });

          // 5b. The media exemption: a 120px inline image is pushed to straddle
          //     the clip top. The spec narrows the glyph budget to text line
          //     boxes (≤34px) and states that block media is clipped by the
          //     viewport, never painted into the header. This state proves the
          //     claim: the image is taller than the text bound, really straddles
          //     the edge, the viewport is the clip box, and the point just above
          //     the clip top belongs to the header, not the image.
          const imgInfo = await page.evaluate(({ clipTop }) => {
            const list = document.querySelector('[data-testid="conversation-list"]');
            const viewport = document.querySelector('[data-testid="conversation-viewport"]');
            if (!list || !viewport) return { error: "no list or viewport" };
            const img = list.querySelector("img");
            if (!img) return { error: "no image in transcript" };
            list.scrollTop += img.getBoundingClientRect().top - (clipTop - 30);
            return null;
          }, { clipTop: CLIP_TOP });
          await page.waitForTimeout(600);
          const media = await page.evaluate(({ clipTop }) => {
            const list = document.querySelector('[data-testid="conversation-list"]');
            const viewport = document.querySelector('[data-testid="conversation-viewport"]');
            const img = list ? list.querySelector("img") : null;
            if (!list || !viewport || !img) return { error: "no image" };
            const i = img.getBoundingClientRect();
            const v = viewport.getBoundingClientRect();
            const cx = Math.round(i.left + i.width / 2);
            // The point 2px above the clip top, at the image's center x: it must
            // not be the image (the viewport clips the image to its own box).
            const above = document.elementFromPoint(cx, clipTop - 2);
            const style = getComputedStyle(viewport);
            return {
              imageHeight: Math.round(i.height),
              imageTop: Math.round(i.top),
              imageBottom: Math.round(i.bottom),
              viewportTop: Math.round(v.top),
              overflowY: style.overflowY,
              aboveIsImage: above === img || (!!above && img.contains(above)),
              aboveTag: above ? above.tagName.toLowerCase() : null,
            };
          }, { clipTop: CLIP_TOP });
          const mediaPath = await shot("media-at-edge");
          const mediaPass =
            !media.error &&
            media.imageHeight > 34 &&
            media.imageTop < CLIP_TOP &&
            media.imageBottom > CLIP_TOP &&
            media.viewportTop === CLIP_TOP &&
            // `overflow: hidden` in source; the NSH web renderer projects the
            // computed value as `clip`. Both clip painting at the box edge and
            // create no scroll container, which is the claim being measured.
            (media.overflowY === "hidden" || media.overflowY === "clip") &&
            media.aboveIsImage === false;
          states.push({
            name: "media-at-edge",
            screenshot: mediaPath.slice(outDir.length + 1),
            width,
            media,
            pass: mediaPass,
            band: { inkRows: 0, rows: [], peak: 0, residualRows: [], residualPeak: 0, residualOverBudget: [], residualContrast: 1 },
          });
        }
      }
      results.push({ variant: variant.tag, width, height, states });
      await context.close();
    }
  }
} finally {
  if (browser) await browser.close().catch(() => {});
  await Promise.all(servers.map((server) => new Promise((close) => server.close(close))));
  runLsof();
}

const beforeStates = results.filter((r) => r.variant === "before").flatMap((r) => r.states);
const afterStates = results.filter((r) => r.variant === "after").flatMap((r) => r.states);
// The exit-code gate covers EVERY after state, including the focus ring: a
// regression in the ring stroke (the veil suspension) is a failure, not a
// footnote. The old head has no suspension, so its focus state is red by
// construction and only reported.
const failedAfter = afterStates.filter((s) => !s.pass);
const redBefore = beforeStates.filter((s) => s.name !== "focus-at-veil" && !s.pass);
// Every claim the evidence makes must be measured: the two heading-session
// states exist on the fixed build, and a missing one is a failure.
const requiredAfterStates = ["heading-at-edge", "media-at-edge", "focus-at-veil"];
const missingAfterStates = requiredAfterStates.filter(
  (name) => !afterStates.some((s) => s.name === name),
);

const evidence = {
  change: "keel-conversation-top-veil",
  issue: 124,
  generatedAt: new Date().toISOString(),
  command: afterOnly
    ? "node scripts/conversation-top-veil-evidence.mjs --after-only --after web/dist/web/keel/Keel"
    : "node scripts/conversation-top-veil-evidence.mjs --before ../keel-7d1eeb13/web/dist/web/keel/Keel --after web/dist/web/keel/Keel",
  builds: afterOnly ? { after: afterRoot } : { before: beforeRoot, after: afterRoot },
  assertion: `From the clip top (y=${CLIP_TOP}): (1) the first ${BAND_ROWS} rows (the whole ${STRONG_SECTION_ROWS}px strong section) hold no glyph ink — no pixel with luma >= ${INK_LUMA} (background is ${BACKGROUND_LUMA}); (2) every row of the strong section holds no visible remnant — peak luma <= background + ${RESIDUAL_BUDGET} (= ${BACKGROUND_LUMA + RESIDUAL_BUDGET}), i.e. a cut glyph is indistinguishable from the background. Every text leaf counts, including footer/sender/timestamp. The heading state must exist (h1 = 34px line box); the media state must exist and prove a >34px inline image is clipped by the viewport (not painted into the header); the focus state must keep the ring stroke at >= ${FOCUS_BASELINE_LUMA} luma.`,
  summary: {
    allAfterPass: failedAfter.length === 0 && missingAfterStates.length === 0,
    failedAfter: failedAfter.map((s) => `${s.width} ${s.name}`),
    missingAfterStates,
    redOnBefore: redBefore.map((s) => `${s.width} ${s.name}`),
    residualBudget: `<= ${BACKGROUND_LUMA + RESIDUAL_BUDGET} luma in the whole ${RESIDUAL_ROWS}px strong section`,
    worstAfterResidual: afterStates
      .map((s) => ({ width: s.width, name: s.name, residualPeak: s.band?.residualPeak ?? 0, contrast: s.band?.residualContrast ?? 1 }))
      .reduce((worst, s) => (s.residualPeak > worst.residualPeak ? s : worst), { width: 0, name: "none", residualPeak: 0, contrast: 1 }),
    perRowResiduals: Object.fromEntries(
      afterStates.filter((s) => s.band).map((s) => [`${s.width} ${s.name}`, s.band.residualRows]),
    ),
    focusOnAfter: afterStates
      .filter((s) => s.name === "focus-at-veil")
      .map((s) => ({ width: s.width, ringTopStroke: s.ringTopStroke, veilPresent: s.focus?.veilPresent })),
    focusOnBefore: beforeStates
      .filter((s) => s.name === "focus-at-veil")
      .map((s) => ({ width: s.width, ringTopStroke: s.ringTopStroke, veilPresent: s.focus?.veilPresent })),
    greenOnBefore: beforeStates
      .filter((s) => s.pass)
      .map((s) => `${s.width} ${s.name}`),
  },
  results,
};
writeFileSync(join(outDir, "geometry.json"), JSON.stringify(evidence, null, 2));
writeFileSync(join(outDir, "lsof.txt"), lsofLines.join("\n") + "\n");

const rows = results
  .map(
    (result) => `<h2>${result.variant} · ${result.width}×${result.height}</h2>
${result.states
  .map((state) => {
    if (state.name === "focus-at-veil") {
      return `<figure><img src="${state.crop ?? state.screenshot}" alt="${state.name}" />
<figcaption>${result.variant} ${result.width} · focus at veil · ring top stroke ${state.ringTopStroke} · veil ${state.focus?.veilPresent ? "present" : "suspended"}</figcaption></figure>`;
    }
    if (state.name === "media-at-edge") {
      return `<figure>${state.screenshot ? `<img src="${state.screenshot}" alt="${state.name}" />` : ""}
<figcaption>${result.variant} ${result.width} · ${state.name} · ${state.pass ? "PASS" : "FAIL"} · image height ${state.media?.imageHeight ?? "-"} · straddles ${state.media?.imageTop ?? "-"} < ${CLIP_TOP} < ${state.media?.imageBottom ?? "-"} · viewport overflow ${state.media?.overflowY ?? "-"} · element above clip is image: ${state.media?.aboveIsImage ?? "-"}</figcaption></figure>`;
    }
    if (state.error) {
      return `<figure><figcaption>${result.variant} ${result.width} · ${state.name} · FAIL · ${state.error}</figcaption></figure>`;
    }
    return `<figure><img src="${state.screenshot}" alt="${state.name}" />
<figcaption>${result.variant} ${result.width} · ${state.name} · ${state.pass ? "PASS" : "FAIL"} · ink rows ${state.band.inkRows} · peak ${state.band.peak} · residual peak ${state.band.residualPeak} (contrast ${state.band.residualContrast}:1 vs background)</figcaption></figure>`;
  })
  .join("\n")}<figure><img src="shots/${result.variant}/clip-band-${result.width}.png" alt="1x band" /><figcaption>1x clip band</figcaption></figure>`,
  )
  .join("\n");

writeFileSync(
  join(outDir, "index.html"),
  `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8" />
<title>keel-conversation-top-veil evidence</title>
<style>body{font:14px/1.5 -apple-system,sans-serif;background:#161616;color:#d4d4d4;margin:24px}
figure{margin:20px 0}img{max-width:100%;border:1px solid #333}
figcaption{color:#b5b5b5;font-size:12px;margin-top:4px}</style></head>
<body><h1>issue #124 · conversation top veil</h1>
<p>${evidence.assertion}</p>
<p>after failures: ${failedAfter.length}; before reds: ${redBefore.length} (${redBefore.map((s) => `${s.width}/${s.name}`).join(", ")})</p>
${rows}
<pre>${lsofLines.join("\n")}</pre>
</body></html>`,
);

console.log(`geometry: ${join(outDir, "geometry.json")}`);
console.log(`report:   ${join(outDir, "index.html")}`);
console.log(`afterFailures=${failedAfter.length} missingAfterStates=${missingAfterStates.length} beforeReds=${redBefore.length}`);
process.exit(failedAfter.length === 0 && missingAfterStates.length === 0 ? 0 : 1);
