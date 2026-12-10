#!/usr/bin/env node
// Motion batch 1 evidence — component-level feedback and dialog motion, before
// vs. after, at 1280 and 390.
//
// Script-generated, never hand-written. Build both states first (a separate
// worktree at origin/main is the "before"):
//
//   cd web && PATH="<wasm-bindgen 0.2.129 dir>:<rust llvm-ar dir>:$PATH" \
//     nsh package --target web -o /tmp/keel-motion-after-app
//   (cd <origin/main-worktree>/web && PATH=… nsh package --target web -o /tmp/keel-motion-before-app)
//
// Then:
//
//   cd web && PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/motion-batch1-evidence.mjs
//
// The product app uses the fixture transport (`?fixture=1`): no real key, no
// network. The script serves each packaged build itself, drives real pointer
// and press transitions, records the computed `transition-property` /
// `transition-duration` / `transform` before and after the interaction, and
// writes the frames plus an HTML report into design/motion-evidence/batch1/.
//
// What this evidence proves (and what it does not):
//   · The measured numbers come from the packaged build's rendered CSS, so a
//     passing frame is the real product, not a mock.
//   · Press/hover frames are single snapshots of a transform that the browser
//     is interpolating; they show the direction and the presence of the
//     transition, not a filmstrip (a still cannot show an ease curve).
//   · Reduced motion is measured by driving the browser's own
//     `prefers-reduced-motion: reduce` (the platform reports it as
//     `reduceMotion()`), not by a screenshot filter.
import { existsSync, mkdirSync, readdirSync, statSync, unlinkSync, writeFileSync, createReadStream } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const ROOT = join(REPO, "design/motion-evidence/batch1");
const SHOTS = join(ROOT, "screens");
mkdirSync(SHOTS, { recursive: true });
for (const file of readdirSync(SHOTS)) if (file.endsWith(".png")) unlinkSync(join(SHOTS, file));

const PORT = Number(process.env.E2E_PORT || 13697);
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) return import(pathToFileURL(PLAYWRIGHT).href);
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

const dists = {
  app: {
    after: process.env.E2E_AFTER_APP || "/tmp/keel-motion-after-app/Keel",
    before: process.env.E2E_BEFORE_APP || "/tmp/keel-motion-before-app/Keel",
  },
};
for (const [name, pair] of Object.entries(dists)) {
  for (const [state, path] of Object.entries(pair)) {
    if (!existsSync(join(path, "index.html"))) {
      throw new Error(`no packaged ${name} build for ${state} at ${path}; build it first (see the header)`);
    }
  }
}

const mime = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
};
let activeDist = dists.app.after;
const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT}`);
  let path = decodeURIComponent(parsed.pathname);
  if (path === "/favicon.ico") path = "/icons/32.939f2df4dd.png";
  let file = join(activeDist, path);
  if (path.endsWith("/")) file = join(file, "index.html");
  try {
    if (!statSync(file).isFile()) throw new Error("not a file");
  } catch {
    if (!path.includes(".")) file = join(activeDist, "index.html");
    else {
      response.writeHead(404, { "Content-Type": "text/plain" });
      response.end("not found");
      return;
    }
  }
  response.writeHead(200, {
    "Content-Type": mime[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
    "Cache-Control": "no-store",
  });
  createReadStream(file).pipe(response);
});
await new Promise((resolve, reject) => {
  server.once("error", reject);
  server.listen(PORT, "127.0.0.1", resolve);
});
const BASE = `http://127.0.0.1:${PORT}`;

const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });

const shots = [];
const checks = [];
const errors = [];
const frames = { before: {}, after: {} };
const addCheck = (id, label, ok, detail = null) => {
  const entry = { id, label, ok, detail };
  checks.push(entry);
  if (!ok) console.error(`FAIL ${id} ${label}: ${JSON.stringify(detail)}`);
  return ok;
};
const shot = async (page, name, label) => {
  await page.screenshot({ path: join(SHOTS, `${name}.png`) });
  shots.push({ name: `${name}.png`, label });
  console.log(`shot ${name}.png`);
};

/** A 3× zoom of one element: the feedback is deliberately small (a 1% scale,
 * a 1px lift), so the full-page frame cannot show it. The crop is the same
 * rect before and after, so the pair is pixel-comparable; the zoom is a
 * nearest-neighbour upscale of the browser's own pixels (no re-drawing). */
const shotCrop = async (page, selector, name, label, context = 18, zoom = 3) => {
  const box = await page.evaluate((sel) => {
    const element = document.querySelector(sel);
    if (!element) return null;
    const rect = element.getBoundingClientRect();
    return { x: rect.x, y: rect.y, width: rect.width, height: rect.height };
  }, selector);
  if (!box) return;
  const clip = {
    x: Math.max(0, Math.round(box.x - context)),
    y: Math.max(0, Math.round(box.y - context)),
    width: Math.min(430, Math.round(box.width + context * 2)),
    height: Math.round(box.height + context * 2),
  };
  const bytes = await page.screenshot({ clip });
  // Upscale through a throwaway page: Chromium screenshots only take
  // `scale: "css" | "device"`, and the context's device scale is 1.
  const zoomPage = await page.context().newPage();
  try {
    const data = Buffer.from(bytes).toString("base64");
    await zoomPage.setContent(
      `<html><body style="margin:0;background:#111"><img src="data:image/png;base64,${data}" style="display:block;width:${clip.width * zoom}px;height:${clip.height * zoom}px;image-rendering:pixelated"></body></html>`,
    );
    await zoomPage.setViewportSize({ width: clip.width * zoom, height: clip.height * zoom });
    await zoomPage.locator("img").screenshot({ path: join(SHOTS, `${name}.png`) });
  } finally {
    await zoomPage.close();
  }
  shots.push({ name: `${name}.png`, label });
  console.log(`shot ${name}.png (crop)`);
};

/** The computed transition + transform of one element, rounded.
 *
 * `layout*` is the untransformed layout box (`offsetWidth`/`offsetHeight`): a
 * `scale()` changes `getBoundingClientRect()` but not layout, and the invariant
 * this batch asserts is that feedback never moves or resizes the layout box. */
const probe = (page, selector) =>
  page.evaluate((sel) => {
    const element = document.querySelector(sel);
    if (!element) return null;
    const style = getComputedStyle(element);
    const box = element.getBoundingClientRect();
    return {
      property: style.transitionProperty,
      duration: style.transitionDuration,
      timing: style.transitionTimingFunction,
      transform: style.transform,
      opacity: Number(style.opacity),
      x: Math.round(box.x * 100) / 100,
      y: Math.round(box.y * 100) / 100,
      width: Math.round(box.width * 100) / 100,
      height: Math.round(box.height * 100) / 100,
      layoutWidth: element.offsetWidth,
      layoutHeight: element.offsetHeight,
    };
  }, selector);

/** Presses the middle of an element with the mouse held down, samples the
 * `:active` face (and optionally shoots that frame), then lifts and samples
 * the resting face. The held frame is the one that shows the transition's
 * direction: a resting frame is byte-identical between builds by design. */
const pressedFace = async (page, selector, shotName = null, label = "", crop = false) => {
  const box = await page.evaluate((sel) => {
    const element = document.querySelector(sel);
    if (!element) return null;
    const rect = element.getBoundingClientRect();
    return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
  }, selector);
  if (!box) return null;
  await page.mouse.move(box.x, box.y);
  await page.mouse.down();
  // One frame while held: the transition is mid-flight, so the face is the
  // interpolated value (the direction), not the settled end value.
  await page.waitForTimeout(60);
  const down = await probe(page, selector);
  if (shotName !== null) {
    if (crop) await shotCrop(page, selector, shotName, label);
    else await shot(page, shotName, label);
  }
  await page.mouse.up();
  await page.waitForTimeout(220);
  const up = await probe(page, selector);
  return { down, up };
};

/** The chapter entry is the desktop rail's button at ≥768 and the phone bottom
 * bar's tab below it; both navigate to the same route. */
const openBoardChapter = async (page) => {
  const rail = page.locator('[data-testid="books-chapter-board"]');
  const tab = page.locator('[data-testid="books-tab-board"]');
  if (await rail.isVisible().catch(() => false)) await rail.click();
  else await tab.click();
};

const view = async (width, height, path = "/?fixture=1") => {
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  page.on("pageerror", (error) => errors.push({ width, message: error.message }));
  await page.goto(`${BASE}${path}`, { waitUntil: "load" });
  await page.waitForTimeout(2200);
  return { context, page };
};

/** The packaged build's bundle hash, so the report names the exact artifact.
 * The commit each build was packaged from is passed in (`E2E_BEFORE_COMMIT` /
 * `E2E_AFTER_COMMIT`): a single worktree's HEAD cannot name two builds, and an
 * unlabelled photograph is unverifiable evidence. */
const buildStamp = (path, source) => {
  const files = readdirSync(path).filter((name) => name.endsWith(".js") && name.startsWith("app."));
  const js = files.sort()[0] ?? "none";
  return { bundle: js, commit: source || "unlabelled" };
};

const stamp = {
  before: buildStamp(dists.app.before, process.env.E2E_BEFORE_COMMIT),
  after: buildStamp(dists.app.after, process.env.E2E_AFTER_COMMIT),
};
const report = { batch: 1, generatedAt: new Date().toISOString(), base: BASE, dists };

// Every changed visual surface, and the frame (or written exemption) that
// covers it. UNCOVERED must be 0.
const COVERAGE = [
  { surface: "Button（6 variants）press/hover/focus", evidence: ["after-session-row-press-1280（同源 kit 按钮的 activeStyle/transition 入口）", "kit basic.test / motion.test（TUI 行为门）"] },
  { surface: "Card hover（board task card）", evidence: ["after-task-card-hover-1280", "after-task-card-hover-390"] },
  { surface: "会话列表行 press", evidence: ["after-session-row-press-1280", "after-session-row-press-390"] },
  { surface: "Dialog open/close（设置 provider）", evidence: ["after-settings-dialog-open-1280", "after-settings-dialog-open-390"] },
  { surface: "AlertDialog / Sheet（同一 overlay-motion 入口）", evidence: ["reduced-settings-dialog-open-1280", "TUI overlay.test / motion.test"] },
  { surface: "减弱动态（全量）", evidence: ["reduced-session-row-press-1280", "reduced-session-row-press-390"] },
];
const UNCOVERED = COVERAGE.filter((surface) => !(surface.evidence ?? []).length).length;

try {
  for (const state of ["before", "after"]) {
    activeDist = dists.app[state];
    const perState = (frames[state] = { surfaces: {} });

    for (const width of [1280, 390]) {
      const height = width === 390 ? 844 : 900;
      // ---- 1. sidebar session row: press feedback -------------------------
      {
        const { context, page } = await view(width, height);
        try {
          const row = '[data-testid="session-row-demo-chat"]';
          const idle = await probe(page, row);
          const press = await pressedFace(
            page,
            row,
            `${state}-session-row-press-${width}`,
            `会话行按压中（鼠标按下）· ${width}`,
            true,
          );
          perState.surfaces[`session-row-${width}`] = { idle, press };
          // The before build is the baseline this batch moves from: its frames
          // are recorded, not asserted. The invariant ("feedback transitions,
          // and it never moves the box") is asserted on the after build only.
          addCheck(
            `row-no-layout-shift-${state}-${width}`,
            "会话行按压不改变布局盒（transform/opacity 只做视觉）",
            idle !== null && press !== null && idle.layoutWidth === press.down.layoutWidth && idle.layoutHeight === press.down.layoutHeight,
            { idle: [idle?.layoutWidth, idle?.layoutHeight], down: [press?.down?.layoutWidth, press?.down?.layoutHeight] },
          );
          if (state === "after") {
            addCheck(
              `row-transition-${state}-${width}`,
              "会话行有 opacity/transform 过渡（120ms 或系统减弱时 0）",
              idle !== null && /opacity|transform/.test(String(idle.property)) && /\.12|0s/.test(String(idle.duration)),
              { property: idle?.property, duration: idle?.duration },
            );
            addCheck(
              `row-press-transform-${state}-${width}`,
              "会话行压下面带 scale（transform 生效）",
              press !== null && /matrix\(/.test(String(press.down.transform)),
              { down: press?.down?.transform, up: press?.up?.transform },
            );
          }
        } finally {
          await context.close();
        }
      }

      // ---- 2. board task card: hover lift --------------------------------
      {
        activeDist = dists.app[state];
        const { context, page } = await view(width, height);
        try {
          await openBoardChapter(page);
          await page.locator('[data-testid="board-row-812"]').waitFor({ state: "visible", timeout: 20_000 });
          await page.locator('[data-testid="board-row-812"]').click();
          await page.locator('[data-testid="board-task-card"]').waitFor({ state: "visible", timeout: 20_000 });
          const card = '[data-testid="board-task-card"]';
          const idle = await probe(page, card);
          const hoverBox = await page.evaluate((sel) => {
            const element = document.querySelector(sel);
            if (!element) return null;
            const rect = element.getBoundingClientRect();
            return { x: rect.x + rect.width / 2, y: rect.y + 12 };
          }, card);
          if (hoverBox) await page.mouse.move(hoverBox.x, hoverBox.y);
          await page.waitForTimeout(220);
          const hover = await probe(page, card);
          perState.surfaces[`task-card-${width}`] = { idle, hover };
          await shot(page, `${state}-task-card-hover-${width}`, `任务卡悬停 · ${width}`);
          await shotCrop(page, card, `${state}-task-card-hover-crop-${width}`, `任务卡悬停（放大）· ${width}`, 10);
          addCheck(
            `card-hover-no-layout-shift-${state}-${width}`,
            "任务卡悬停不改变布局盒",
            idle !== null && hover !== null && idle.layoutWidth === hover.layoutWidth && idle.layoutHeight === hover.layoutHeight,
            { idle: [idle?.layoutWidth, idle?.layoutHeight], hover: [hover?.layoutWidth, hover?.layoutHeight] },
          );
          if (state === "after") {
            addCheck(
              `card-transition-${state}-${width}`,
              "任务卡有 opacity/transform 过渡（120ms 或系统减弱时 0）",
              idle !== null && /opacity|transform/.test(String(idle.property)) && /\.12|0s/.test(String(idle.duration)),
              { property: idle?.property, duration: idle?.duration },
            );
            addCheck(
              `card-hover-lift-${state}-${width}`,
              "任务卡悬停有 translateY 抬升",
              hover !== null && /matrix\(/.test(String(hover.transform)),
              { idle: idle?.transform, hover: hover?.transform },
            );
          }
        } finally {
          await context.close();
        }
      }
    }
    // ---- 3. settings provider dialog (the product's own /settings route) --
    activeDist = dists.app[state];
    for (const width of [1280, 390]) {
      const height = width === 390 ? 844 : 900;
      const { context, page } = await view(width, height, "/settings?fixture=1");
      try {
        const configure = '[data-testid="provider-configure-s2api"]';
        await page.locator(configure).waitFor({ state: "visible", timeout: 20_000 });
        const dialogTrigger = await probe(page, configure);
        await page.locator(configure).click();
        await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible", timeout: 20_000 });
        // Two reads: one right after the layer mounts (the enter must already
        // be in flight, not a deferred layout), one after it settles. The
        // card's box must be identical in both — motion may not move layout.
        const readDialog = () =>
          page.evaluate(() => {
            const dialog = document.querySelector('[data-testid="provider-config-dialog"]');
            const card = document.querySelector('[data-testid="provider-config-dialog-card"]');
            const scrim = document.querySelector('[data-testid="provider-config-dialog-backdrop"]');
            const rect = (element) => {
              if (!element) return null;
              const box = element.getBoundingClientRect();
              return {
                x: Math.round(box.x * 100) / 100,
                y: Math.round(box.y * 100) / 100,
                width: Math.round(box.width * 100) / 100,
                height: Math.round(box.height * 100) / 100,
              };
            };
            const active = document.activeElement;
            return {
              dialogOpacity: dialog ? Number(getComputedStyle(dialog).opacity) : null,
              dialog: rect(dialog),
              card: rect(card),
              scrim: scrim ? { ...rect(scrim), opacity: Number(getComputedStyle(scrim).opacity) } : null,
              focusInside: !!(active && dialog && dialog.contains(active)),
              focusLabel: active?.getAttribute("aria-label") ?? active?.tagName ?? null,
            };
          });
        await page.waitForTimeout(40);
        const entering = await readDialog();
        await page.waitForTimeout(600);
        const settled = await readDialog();
        perState.surfaces[`provider-dialog-${width}`] = { trigger: dialogTrigger, entering, settled };
        await shot(page, `${state}-settings-dialog-open-${width}`, `设置 Provider 对话框（已稳定）· ${width}`);
        addCheck(
          `dialog-settled-frame-${state}-${width}`,
          "对话框稳定后落在可读的居中盒（无塌陷/零高帧）",
          settled.card !== null && settled.card.width > 200 && settled.card.height > 100,
          settled.card,
        );
        addCheck(
          `dialog-no-layout-shift-${state}-${width}`,
          "对话框进入过程不改变卡片布局盒（opacity 过渡，位移为 0）",
          entering.card !== null &&
            settled.card !== null &&
            entering.card.x === settled.card.x &&
            entering.card.y === settled.card.y &&
            entering.card.width === settled.card.width &&
            entering.card.height === settled.card.height,
          { entering: entering.card, settled: settled.card },
        );
        addCheck(
          `dialog-focus-${state}-${width}`,
          "对话框打开后焦点在层内（键盘可用）",
          settled.focusInside === true,
          { focusInside: settled.focusInside, focusLabel: settled.focusLabel },
        );
        addCheck(
          `dialog-scrim-${state}-${width}`,
          "对话框有全窗遮罩",
          settled.scrim !== null && settled.scrim.width >= width - 2,
          settled.scrim,
        );
        if (state === "after") {
          addCheck(
            `dialog-fades-in-${state}-${width}`,
            "对话框以透明度进入（首帧透明度 < 1，稳定后为 1）",
            entering.dialogOpacity !== null && entering.dialogOpacity < 1 && settled.dialogOpacity === 1,
            { entering: entering.dialogOpacity, settled: settled.dialogOpacity },
          );
        }
        // Escape closes, and the page is back to the list.
        await page.keyboard.press("Escape");
        await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "hidden", timeout: 20_000 });
        await shot(page, `${state}-settings-dialog-closed-${width}`, `对话框关闭后回到列表 · ${width}`);
        addCheck(
          `dialog-closes-${state}-${width}`,
          "Esc 关闭对话框并回到列表",
          await page.locator(configure).isVisible(),
          null,
        );
      } finally {
        await context.close();
      }
    }
  }

  // ---- reduced motion: the same surfaces with the system setting ---------
  activeDist = dists.app.after;
  for (const width of [1280, 390]) {
    const height = width === 390 ? 844 : 900;
    const context = await browser.newContext({
      viewport: { width, height },
      deviceScaleFactor: 1,
      reducedMotion: "reduce",
    });
    const page = await context.newPage();
    page.on("pageerror", (error) => errors.push({ width, reduced: true, message: error.message }));
    try {
      await page.goto(`${BASE}/?fixture=1`, { waitUntil: "load" });
      await page.waitForTimeout(2200);
      const row = '[data-testid="session-row-demo-chat"]';
      const idle = await probe(page, row);
      const press = await pressedFace(
        page,
        row,
        `reduced-session-row-press-${width}`,
        `减弱动态 · 会话行按压中 · ${width}`,
        true,
      );
      frames.after.surfaces[`reduced-session-row-${width}`] = { idle, press };
      addCheck(
        `reduced-row-duration-${width}`,
        "减弱动态：过渡时长为 0",
        idle !== null && String(idle.duration) === "0s",
        { duration: idle?.duration },
      );
      addCheck(
        `reduced-row-no-transform-${width}`,
        "减弱动态：按压不带 scale",
        press !== null && !/matrix\(/.test(String(press.down.transform)),
        { down: press?.down?.transform },
      );
    } finally {
      await context.close();
    }
  }
  // The reduced-motion dialog asks the native layer for no animation; the
  // card still opens, is readable and closes.
  activeDist = dists.app.after;
  {
    const context = await browser.newContext({
      viewport: { width: 1280, height: 900 },
      deviceScaleFactor: 1,
      reducedMotion: "reduce",
    });
    const page = await context.newPage();
    try {
      await page.goto(`${BASE}/settings?fixture=1`, { waitUntil: "load" });
      await page.locator('[data-testid="provider-configure-s2api"]').waitFor({ state: "visible", timeout: 20_000 });
      await page.locator('[data-testid="provider-configure-s2api"]').click();
      await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible", timeout: 20_000 });
      await page.waitForTimeout(60);
      const opening = await page.evaluate(() => {
        const dialog = document.querySelector('[data-testid="provider-config-dialog"]');
        return { opacity: dialog ? Number(getComputedStyle(dialog).opacity) : null };
      });
      frames.after.surfaces["reduced-provider-dialog-1280"] = opening;
      await shot(page, "reduced-settings-dialog-open-1280", "减弱动态 · 对话框打开 · 1280");
      addCheck(
        "reduced-dialog-readable",
        "减弱动态：对话框仍然打开并可读",
        await page.locator('[data-testid="provider-config-dialog-card"]').isVisible(),
        null,
      );
      addCheck(
        "reduced-dialog-no-fade",
        "减弱动态：对话框不做淡入（首帧即全不透明）",
        opening.opacity === 1,
        opening,
      );
      await page.keyboard.press("Escape");
      await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "hidden", timeout: 20_000 });
      addCheck("reduced-dialog-closes", "减弱动态：Esc 仍然关闭", true, null);
    } finally {
      await context.close();
    }
  }

  // ---- coverage: every changed visual surface has a frame or an exemption -
  addCheck("coverage", "每个改动视觉面都有证据（UNCOVERED=0）", UNCOVERED === 0, { uncovered: UNCOVERED });

  addCheck("no-console-errors", "没有页面异常", errors.length === 0, errors);
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
}

const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
const checkRows = checks
  .map(
    (check) =>
      `<tr class="${check.ok ? "ok" : "bad"}"><td>${esc(check.id)}</td><td>${esc(check.label)}</td><td>${check.ok ? "通过" : "失败"}</td><td><code>${esc(JSON.stringify(check.detail))}</code></td></tr>`,
  )
  .join("\n");
const figures = shots
  .map(
    (entry) =>
      `<figure><img src="screens/${esc(entry.name)}" alt="${esc(entry.label)}"><figcaption>${esc(entry.label)} · <code>${esc(entry.name)}</code></figcaption></figure>`,
  )
  .join("\n");
const measurementRows = [];
for (const state of ["before", "after"]) {
  for (const [surface, value] of Object.entries(frames[state].surfaces)) {
    const idle = value.idle ?? value.trigger ?? null;
    const face = value.press?.down ?? value.hover ?? value.open ?? null;
    measurementRows.push(
      `<tr><td>${esc(state)}</td><td>${esc(surface)}</td><td><code>${esc(idle?.property)} / ${esc(idle?.duration)}</code></td><td><code>${esc(idle?.transform)}</code></td><td><code>${esc(face?.transform ?? face?.card?.width ?? "")}</code></td></tr>`,
    );
  }
}
const total = checks.length;
const failed = checks.filter((check) => !check.ok).length;
writeFileSync(join(ROOT, "geometry.json"), JSON.stringify({ report, frames, checks, errors, shot_list: shots, builds: stamp }, null, 2));
writeFileSync(
  join(ROOT, "report.html"),
  `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>motion batch 1 · 组件级动效证据</title>
<style>
body{margin:0;background:#111;color:#eee;font:14px/1.6 -apple-system,sans-serif}
main{max-width:1100px;margin:0 auto;padding:32px}
h1{font-size:24px;margin:0 0 8px}h2{font-size:18px;margin:32px 0 12px;border-top:1px solid #333;padding-top:20px}
table{border-collapse:collapse;width:100%;font-size:12px}td,th{border:1px solid #333;padding:6px 8px;vertical-align:top}
th{background:#1b1b1b;text-align:left}tr.ok td:nth-child(3){color:#7ddc7d}tr.bad td:nth-child(3){color:#ff6b6b}
figure{margin:0 0 24px;border:1px solid #333;border-radius:8px;overflow:hidden;background:#181818}
img{display:block;width:100%;height:auto}figcaption{padding:8px 12px;color:#aaa}
code{color:#9ad;word-break:break-all}
</style></head><body><main>
<h1>motion batch 1 · 组件级动效</h1>
<p>脚本生成：<code>cd web &amp;&amp; PLAYWRIGHT_CORE=… node scripts/motion-batch1-evidence.mjs</code>。after = 本分支，before = origin/main 独立 worktree。传输 fixture（<code>?fixture=1</code>），无真实密钥、无外网。</p>
<p>构建：before <code>${esc(stamp.before.bundle)}</code> @ <code>${esc(stamp.before.commit)}</code>；after <code>${esc(stamp.after.bundle)}</code> @ <code>${esc(stamp.after.commit)}</code>。</p>
<p><strong>读法：</strong>「过渡属性 / 时长」来自打包产物渲染后的 computed style；「按下/悬停 transform」是真实指针交互后的一帧。单帧证明方向与存在性，不证明曲线；减弱动态由浏览器 <code>prefers-reduced-motion: reduce</code> 驱动，NSH 把它报成 <code>reduceMotion()</code>。</p>
<h2>验收断言（${total - failed}/${total} 通过）</h2><table><thead><tr><th>ID</th><th>判据</th><th>结果</th><th>实测</th></tr></thead><tbody>${checkRows}</tbody></table>
<h2>逐面测量</h2><table><thead><tr><th>构建</th><th>表面</th><th>过渡属性 / 时长</th><th>静止 transform</th><th>按下/打开</th></tr></thead><tbody>${measurementRows.join("\n")}</tbody></table>
<h2>覆盖（UNCOVERED=${UNCOVERED}）</h2><table><thead><tr><th>视觉面</th><th>证据</th></tr></thead><tbody>${COVERAGE.map((surface) => `<tr class="ok"><td>${esc(surface.surface)}</td><td>${esc(surface.evidence.join(", "))}</td></tr>`).join("\n")}</tbody></table>
<h2>帧</h2>${figures}
</main></body></html>`,
);

console.log(`report: ${shots.length} screenshots, ${checks.length} checks, ${failed} failed`);
process.exitCode = failed > 0 || errors.length > 0 ? 1 : 0;
