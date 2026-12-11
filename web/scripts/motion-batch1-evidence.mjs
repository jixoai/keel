#!/usr/bin/env node
// Motion batch 1 evidence — component-level feedback, the dialog entry, the
// sheet's native entry and reduced-motion parity, before vs. after, at 1280
// and 390.
//
// Script-generated, never hand-written. Build both states first (a separate
// worktree at the pre-batch `cd26376d` is the "before"):
//
//   cd web && PATH="<wasm-bindgen 0.2.129 dir>:<rust llvm-ar dir>:$PATH" \
//     nsh package --target web -o /tmp/keel-motion-after-app
//   (cd <worktree-at-cd26376d>/web && PATH=… nsh package --target web \
//     -o /tmp/keel-motion-before-app)
//
// Then (both commits are required and checked reachable; the "after" is the
// source commit the bundle was built from):
//
//   cd web && E2E_BEFORE_COMMIT=cd26376d E2E_AFTER_COMMIT=<source-commit> \
//     PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/motion-batch1-evidence.mjs
//
// The product app uses the fixture transport (`?fixture=1`): no real key, no
// network. The script serves each packaged build itself, drives real pointer
// and press transitions, records the computed `transition-property` /
// `transition-duration` / `transform` before and after the interaction, and
// writes the frames plus an HTML report into design/motion-evidence/batch1/.
//
// Port 13693: loopback only, released when the script exits. The sibling
// evidence scripts own 13691 (identity/open-intelligent), 13692 (ui-form),
// 13695 (provider-add) and 13696/13697 (models-390, approval-visible,
// conversation-clipping/top-veil); 13698/13699 are scripts/keel-storage-e2e.
// A grep of web/scripts/*.mjs and scripts/*.mjs shows 13693 unused.
//
// What this evidence proves (and what it does not):
//   · The measured numbers come from the packaged build's rendered CSS, so a
//     passing frame is the real product, not a mock.
//   · Press/hover frames are single snapshots of a transform that the browser
//     is interpolating; they show the direction and the presence of the
//     transition, not a filmstrip (a still cannot show an ease curve).
//   · The dialog already faded BEFORE this batch (`animation="fade"` was
//     hard-coded): the normal-motion frames of the two builds are byte-for-
//     byte identical, and this script asserts that instead of calling the pair
//     a visible before/after. The real dialog delta is the native animation
//     value under reduced motion (`fade` → `none`).
//   · Sheet's entry is the native `SheetMotion` (slide + backdrop fade) and
//     `nsh/base` 0.9 gives it no `animation` prop; its reduced-motion parity
//     is measured from the panel's first frame, not from a kit value.
//   · Reduced motion is driven by the browser's own
//     `prefers-reduced-motion: reduce` (the platform reports it as
//     `reduceMotion()`), not by a screenshot filter. The runtime's global
//     `.nsh-reduce { transition: none !important }` makes computed durations
//     useless as a gate, so the script asserts state instead: no transform on
//     press, the native animation value, and the sheet's first-frame geometry.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, unlinkSync, writeFileSync, createReadStream } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const ROOT = join(REPO, "design/motion-evidence/batch1");
const SHOTS = join(ROOT, "screens");
mkdirSync(SHOTS, { recursive: true });
for (const file of readdirSync(SHOTS)) if (file.endsWith(".png")) unlinkSync(join(SHOTS, file));

// 13693 is not used by any sibling evidence script (see the header).
const PORT = Number(process.env.E2E_PORT || 13693);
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

// Provenance is mandatory: a build whose source commit is unknown is not
// evidence. Both SHAs must resolve in this repository and be ancestors of
// HEAD, so a force-push cannot leave the report naming an unreachable commit.
const BEFORE_COMMIT = process.env.E2E_BEFORE_COMMIT;
const AFTER_COMMIT = process.env.E2E_AFTER_COMMIT;
const MERGE_COMMIT = "3a474af5"; // PR #154's merge commit (batch 1 baseline)
if (!BEFORE_COMMIT || !AFTER_COMMIT) {
  throw new Error("E2E_BEFORE_COMMIT and E2E_AFTER_COMMIT are required (the commits the two bundles were built from)");
}
const isSha = (value) => /^[0-9a-f]{7,40}$/.test(String(value ?? ""));
const git = (...args) => execFileSync("git", ["-C", REPO, ...args], { stdio: "ignore" });
const reachable = (sha) => {
  if (!isSha(sha)) return false;
  try {
    git("cat-file", "-e", `${sha}^{commit}`);
    return true;
  } catch {
    return false;
  }
};
const ancestorOfHead = (sha) => {
  if (!reachable(sha)) return false;
  try {
    git("merge-base", "--is-ancestor", sha, "HEAD");
    return true;
  } catch {
    return false;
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
const clips = {};
const hashes = {};
const dialogTruth = { before: {}, after: {} };
const sheetTruth = { before: {}, after: {} };
const addCheck = (id, label, ok, detail = null) => {
  const entry = { id, label, ok, detail };
  checks.push(entry);
  if (!ok) console.error(`FAIL ${id} ${label}: ${JSON.stringify(detail)}`);
  return ok;
};
const sha256 = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");
const shot = async (page, name, label) => {
  await page.screenshot({ path: join(SHOTS, `${name}.png`) });
  const hash = sha256(join(SHOTS, `${name}.png`));
  hashes[`${name}.png`] = hash;
  shots.push({ name: `${name}.png`, label, sha256: hash });
  console.log(`shot ${name}.png`);
};

/** The crop rect of one element at rest: the layout box (`offsetWidth` /
 * `offsetHeight`, which no transform changes) and the viewport origin of the
 * untransformed rect. The caller measures it before the interaction and hands
 * the same rect to `shotCrop`, so before/after (and idle/pressed) crops share
 * one viewport rectangle and are pixel-comparable. */
const layoutClip = async (page, selector, context = 18) => {
  const box = await page.evaluate((sel) => {
    const element = document.querySelector(sel);
    if (!element) return null;
    const rect = element.getBoundingClientRect();
    const style = getComputedStyle(element);
    return {
      x: rect.x,
      y: rect.y,
      width: element.offsetWidth,
      height: element.offsetHeight,
      rectWidth: rect.width,
      rectHeight: rect.height,
      transform: style.transform,
    };
  }, selector);
  if (!box) return null;
  if (box.transform !== "none") throw new Error(`${selector} is transformed while its crop is measured: ${box.transform}`);
  const viewport = page.viewportSize();
  const x = Math.max(0, Math.round(box.x - context));
  const y = Math.max(0, Math.round(box.y - context));
  const width = Math.min(430, Math.round(box.width + context * 2), viewport.width - x);
  const height = Math.min(Math.round(box.height + context * 2), viewport.height - y);
  if (width <= 0 || height <= 0) {
    throw new Error(`${selector} is outside the viewport (${JSON.stringify(box)}); scroll it into view before measuring`);
  }
  return {
    clip: { x, y, width, height },
    layout: { x: box.x, y: box.y, width: box.width, height: box.height, rectWidth: box.rectWidth, rectHeight: box.rectHeight },
  };
};

/** Scrolls an element to the middle before its crop is measured, so a phone's
 * below-the-fold control still gets a fixed, in-viewport clip. */
const scrollIntoView = async (page, selector) => {
  await page.locator(selector).scrollIntoViewIfNeeded();
  await page.waitForTimeout(120);
};

/** A 3× zoom of the fixed clip: the feedback is deliberately small (a 1% scale,
 * a 1px lift), so a full-page frame cannot show it. The zoom is a
 * nearest-neighbour upscale of the browser's own pixels (no re-drawing). */
const shotCrop = async (page, clip, name, label, zoom = 3) => {
  const bytes = await page.screenshot({ clip });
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
  const hash = sha256(join(SHOTS, `${name}.png`));
  hashes[`${name}.png`] = hash;
  shots.push({ name: `${name}.png`, label, sha256: hash, clip });
  console.log(`shot ${name}.png (crop)`);
};

/** The computed transition, transform, opacity, focus ring and the native
 * modal animation value of one element.
 *
 * `layout*` is the untransformed layout box (`offsetWidth`/`offsetHeight`): a
 * `scale()` changes `getBoundingClientRect()` but not layout, and the invariant
 * this batch asserts is that feedback never moves or resizes the layout box.
 * `nativeAnimation` is the value the app handed the native modal layer
 * (`el._modal.animation` on the web runtime) — a state assertion that the
 * runtime's global `.nsh-reduce` rule cannot mask, unlike a computed duration. */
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
      outlineStyle: style.outlineStyle,
      outlineWidth: style.outlineWidth,
      outlineColor: style.outlineColor,
      nativeAnimation: element._modal?.animation ?? null,
      reduced: document.querySelector(".nsh-root")?.classList.contains("nsh-reduce") ?? null,
      x: Math.round(box.x * 100) / 100,
      y: Math.round(box.y * 100) / 100,
      width: Math.round(box.width * 100) / 100,
      height: Math.round(box.height * 100) / 100,
      layoutWidth: element.offsetWidth,
      layoutHeight: element.offsetHeight,
    };
  }, selector);

const ringPresent = (face) => face !== null && face.outlineStyle === "solid" && face.outlineWidth === "2px";

/** Focuses the element (keyboard focus via the browser's own `focus`, which the
 * runtime reports as focusStyle), samples it, then presses with the mouse held
 * down and samples the `:active` face. The focus ring is a separate property
 * from the active face (checked → hover → focus → active; active only overrides
 * the properties it declares), so a press must not drop it. */
const focusedPress = async (page, selector, clip, shotName = null, label = "") => {
  const focused = await page.evaluate((sel) => {
    const element = document.querySelector(sel);
    if (!element) return null;
    element.focus();
    return true;
  }, selector);
  await page.waitForTimeout(60);
  const beforePress = await probe(page, selector);
  const center = await page.evaluate((sel) => {
    const element = document.querySelector(sel);
    if (!element) return null;
    const rect = element.getBoundingClientRect();
    return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
  }, selector);
  if (!center) return null;
  await page.mouse.move(center.x, center.y);
  await page.mouse.down();
  // One frame while held: the transition is mid-flight, so the face is the
  // interpolated value (the direction), not the settled end value.
  await page.waitForTimeout(60);
  const down = await probe(page, selector);
  if (shotName !== null && clip !== null) await shotCrop(page, clip, shotName, label);
  await page.mouse.up();
  await page.waitForTimeout(220);
  const up = await probe(page, selector);
  return { focused, beforePress, down, up };
};

/** The chapter entry is the desktop rail's button at ≥768 and the phone bottom
 * bar's tab below it; both navigate to the same route. */
const openBoardChapter = async (page) => {
  const rail = page.locator('[data-testid="books-chapter-board"]');
  const tab = page.locator('[data-testid="books-tab-board"]');
  if (await rail.isVisible().catch(() => false)) await rail.click();
  else await tab.click();
};

const view = async (width, height, path = "/?fixture=1", options = {}) => {
  const context = await browser.newContext({
    viewport: { width, height },
    deviceScaleFactor: 1,
    reducedMotion: options.reduced ? "reduce" : "no-preference",
  });
  const page = await context.newPage();
  page.on("pageerror", (error) => errors.push({ width, reduced: options.reduced === true, message: error.message }));
  await page.goto(`${BASE}${path}`, { waitUntil: "load" });
  await page.waitForTimeout(2200);
  return { context, page };
};

/** The packaged build's bundle hash, so the report names the exact artifact.
 * The commit each build was packaged from is passed in (`E2E_BEFORE_COMMIT` /
 * `E2E_AFTER_COMMIT`): a single worktree's HEAD cannot name two builds, and an
 * unlabelled photograph is unverifiable evidence. Exactly one `app.*` bundle
 * must exist: several would make the alphabetical first a guess. */
const buildStamp = (path, source) => {
  const files = readdirSync(path).filter((name) => name.endsWith(".js") && name.startsWith("app."));
  if (files.length !== 1) {
    throw new Error(`${path} holds ${files.length} app.* bundles (${files.join(", ")}); the stamp needs exactly one`);
  }
  return { bundle: files[0], commit: source };
};

const stamp = {
  before: buildStamp(dists.app.before, BEFORE_COMMIT),
  after: buildStamp(dists.app.after, AFTER_COMMIT),
};
const report = { batch: 1, generatedAt: new Date().toISOString(), base: BASE, dists };

// ---- per-frame samplers ---------------------------------------------------
// A modal's first frames are display-frame driven; fixed timeouts race the
// browser's paint. These samplers record every frame from before the press,
// so the dialog's minimum entering opacity and the sheet panel's start/end
// geometry are deterministic.

const startDialogSampler = (page) =>
  page.evaluate(() => {
    window.__dialogSamples = [];
    const start = performance.now();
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
    const tick = () => {
      const dialog = document.querySelector('[data-testid="provider-config-dialog"]');
      if (dialog) {
        const card = document.querySelector('[data-testid="provider-config-dialog-card"]');
        window.__dialogSamples.push({
          t: Math.round(performance.now() - start),
          opacity: Number(getComputedStyle(dialog).opacity),
          animation: dialog._modal?.animation ?? null,
          card: rect(card),
        });
      }
      if (performance.now() - start < 900) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
const readDialogSamples = (page) => page.evaluate(() => window.__dialogSamples ?? []);

const startSheetSampler = (page) =>
  page.evaluate(() => {
    window.__sheetSamples = [];
    const start = performance.now();
    const tick = () => {
      const panel = document.querySelector('[data-testid="board-filter-sheet-body"]');
      if (panel) {
        const rect = panel.getBoundingClientRect();
        window.__sheetSamples.push({
          t: Math.round(performance.now() - start),
          y: Math.round(rect.y * 100) / 100,
          height: Math.round(rect.height * 100) / 100,
          transform: getComputedStyle(panel).transform,
        });
      }
      if (performance.now() - start < 900) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
const readSheetSamples = (page) => page.evaluate(() => window.__sheetSamples ?? []);

const readDialogState = (page) =>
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
      nativeAnimation: dialog?._modal?.animation ?? null,
      dialog: rect(dialog),
      card: rect(card),
      scrim: scrim ? { ...rect(scrim), opacity: Number(getComputedStyle(scrim).opacity) } : null,
      focusInside: !!(active && dialog && dialog.contains(active)),
      focusLabel: active?.getAttribute("aria-label") ?? active?.tagName ?? null,
    };
  });

// Every changed visual surface, and the frames plus check-id prefixes that
// cover it. UNCOVERED is computed from files on disk and check results — never
// from the length of a hand-written list.
const framesFor = (stem, widths = [1280, 390], states = ["before", "after"]) =>
  states.flatMap((state) => widths.map((width) => `${state}-${stem}-${width}.png`));
const COVERAGE = [
  {
    surface: "Button press（设置页 provider 配置按钮；6 variants 同一 activeStyle/transition 入口）",
    frames: framesFor("button-press"),
    checkPrefixes: ["button-"],
  },
  {
    // The interactive Card's frames only exist in the after build (the
    // gallery cell is added by this batch), so the coverage pair is the
    // task-card crop plus the after-only `-kit-` frames.
    surface: "Card：玻璃卡只过渡 opacity（after 的 gallery 交互卡实测）；任务卡是纯容器（无 hover 抬升）",
    frames: framesFor("task-card-hover")
      .concat(framesFor("task-card-hover-crop"))
      .concat([1280, 390].map((width) => `gallery-card-press-${width}.png`)),
    checkPrefixes: ["card-", "interactive-card-"],
  },
  {
    surface: "会话列表行 press + 键盘焦点环按压存活",
    frames: framesFor("session-row-press"),
    checkPrefixes: ["row-"],
  },
  {
    surface: "Dialog open/close（设置 provider；before 已 fade，正常态稳定帧相同）",
    frames: framesFor("settings-dialog-open").concat(framesFor("settings-dialog-closed")),
    checkPrefixes: ["dialog-"],
  },
  {
    surface: "减弱动态：会话行（无 transform，opacity-only 按压）",
    frames: framesFor("reduced-session-row-press"),
    checkPrefixes: ["reduced-row-"],
  },
  {
    surface: "减弱动态：Dialog/AlertDialog 入口（native animation fade → none）",
    frames: framesFor("reduced-settings-dialog-open"),
    checkPrefixes: ["reduced-dialog-"],
  },
  {
    // The Sheet is rendered unconditionally (board/queue.tsx:631) at every
    // width: at ≥768 its trigger is the queue's `/` keymap (the 筛选 button is
    // the phone-only entry), so both widths are measured.
    surface: "Sheet（board queue 筛选）：原生滑入；减弱动态首帧即稳定（1280 经 `/` 键，390 经筛选按钮）",
    frames: framesFor("sheet-open").concat(framesFor("sheet-reduced-open")),
    checkPrefixes: ["sheet-"],
  },
  {
    // The overlay-entry contract, stated verbatim as specs/ui-kit/spec.md
    // requires. Dialog owns the unified `overlayAnimation()` entry; the Sheet
    // keeps the native `SheetMotion` and has no `animation` prop to forward.
    surface: "Dialog/AlertDialog 统一入口；Sheet 原生 motion",
    frames: framesFor("settings-dialog-open")
      .concat(framesFor("reduced-settings-dialog-open"))
      .concat(framesFor("sheet-open"))
      .concat(framesFor("sheet-reduced-open")),
    checkPrefixes: ["dialog-", "reduced-dialog-", "sheet-"],
  },
];

try {
  for (const state of ["before", "after"]) {
    activeDist = dists.app[state];
    const perState = (frames[state] = { surfaces: {} });

    for (const width of [1280, 390]) {
      const height = width === 390 ? 844 : 900;

      // ---- 1. sidebar session row: press feedback + focus ring ------------
      {
        const { context, page } = await view(width, height);
        try {
          const row = '[data-testid="session-row-demo-chat"]';
          await scrollIntoView(page, row);
          const idle = await probe(page, row);
          const measured = await layoutClip(page, row);
          const clip = measured?.clip ?? null;
          const press = await focusedPress(page, row, clip, `${state}-session-row-press-${width}`, `会话行按压中（焦点+鼠标按下）· ${width}`);
          if (clip !== null) clips[`${state}:session-row-press:${width}`] = clip;
          perState.surfaces[`session-row-${width}`] = { idle, press, clip };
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
              "会话行有 opacity/transform 过渡（120ms）",
              idle !== null && /opacity|transform/.test(String(idle.property)) && /0\.12s|120ms/.test(String(idle.duration)),
              { property: idle?.property, duration: idle?.duration },
            );
            addCheck(
              `row-press-transform-${state}-${width}`,
              "会话行压下面带 scale（transform 生效）",
              press !== null && /matrix\(/.test(String(press.down.transform)),
              { down: press?.down?.transform, up: press?.up?.transform },
            );
            addCheck(
              `row-focus-ring-survives-press-${state}-${width}`,
              "按压不丢键盘焦点环（focusStyle 的 outline 仍在）",
              press !== null && ringPresent(press.beforePress) && ringPresent(press.down) && /matrix\(/.test(String(press.down.transform)),
              {
                focused: press?.beforePress?.outlineWidth,
                pressed: press?.down?.outlineWidth,
                outlineStyle: press?.down?.outlineStyle,
                outlineColor: press?.down?.outlineColor,
              },
            );
          }
        } finally {
          await context.close();
        }
      }

      // ---- 2. board task card: a container, not a hover affordance --------
      {
        activeDist = dists.app[state];
        const { context, page } = await view(width, height);
        try {
          await openBoardChapter(page);
          await page.locator('[data-testid="board-row-812"]').waitFor({ state: "visible", timeout: 20_000 });
          await page.locator('[data-testid="board-row-812"]').click();
          await page.locator('[data-testid="board-task-card"]').waitFor({ state: "visible", timeout: 20_000 });
          const card = '[data-testid="board-task-card"]';
          await scrollIntoView(page, card);
          const idle = await probe(page, card);
          const measured = await layoutClip(page, card, 10);
          const clip = measured?.clip ?? null;
          const hoverBox = await page.evaluate((sel) => {
            const element = document.querySelector(sel);
            if (!element) return null;
            const rect = element.getBoundingClientRect();
            return { x: rect.x + rect.width / 2, y: rect.y + 12 };
          }, card);
          if (hoverBox) await page.mouse.move(hoverBox.x, hoverBox.y);
          await page.waitForTimeout(220);
          const hover = await probe(page, card);
          perState.surfaces[`task-card-${width}`] = { idle, hover, clip };
          await shot(page, `${state}-task-card-hover-${width}`, `任务卡悬停（纯容器，无反馈）· ${width}`);
          if (clip !== null) {
            await shotCrop(page, clip, `${state}-task-card-hover-crop-${width}`, `任务卡悬停（固定裁剪放大）· ${width}`, 3);
            clips[`${state}:task-card-hover:${width}`] = clip;
          }
          addCheck(
            `card-hover-no-layout-shift-${state}-${width}`,
            "任务卡悬停不改变布局盒",
            idle !== null && hover !== null && idle.layoutWidth === hover.layoutWidth && idle.layoutHeight === hover.layoutHeight,
            { idle: [idle?.layoutWidth, idle?.layoutHeight], hover: [hover?.layoutWidth, hover?.layoutHeight] },
          );
        addCheck(
          `card-no-hover-feedback-${state}-${width}`,
          "任务卡没有 hover 抬升/过渡（卡片无 onPress；before 基线也没有，#154 的假提示已撤回）",
          idle !== null && hover !== null && idle.transform === "none" && hover.transform === "none" && !/transform/.test(String(idle.property)),
          { idle: idle?.transform, hover: hover?.transform, property: idle?.property, duration: idle?.duration },
        );

        // ---- 2b. an interactive Card (the kit's own gallery) --------------
        // Card's hover/active/onPress API had no live call site, so the glass
        // rule ("opacity only, never transform") would otherwise be a claim
        // about dead code. The gallery's `press` cell renders a real
        // interactive Card (testID gallery-card-press); measure it here.
        // The cell itself is added by this batch, so the before build has no
        // such surface: its absence is recorded, not fabricated.
        if (state === "after") {
          const galleryCard = '[data-testid="gallery-card-press"]';
          await page.goto(`${BASE}/kit?fixture=1`, { waitUntil: "load" });
          await page.waitForTimeout(1200);
          await page.locator(galleryCard).waitFor({ state: "visible", timeout: 20_000 });
          await scrollIntoView(page, galleryCard);
          const cardIdle = await probe(page, galleryCard);
          // The card's own padding, not its centre: the centre lands on the
          // demo's nested Button, whose press would be measured instead.
          const cardPoint = await page.evaluate((sel) => {
            const element = document.querySelector(sel);
            if (!element) return null;
            const rect = element.getBoundingClientRect();
            return { x: rect.x + 14, y: rect.y + 14 };
          }, galleryCard);
          if (cardPoint) await page.mouse.move(cardPoint.x, cardPoint.y);
          await page.waitForTimeout(220);
          const cardHover = await probe(page, galleryCard);
          if (cardPoint) {
            await page.mouse.down();
            await page.waitForTimeout(80);
          }
          const cardActive = await probe(page, galleryCard);
          // One frame of the pressed interactive card (the gallery cell is
          // after-only, so this is not a before/after pair).
          await shot(page, `gallery-card-press-${width}`, `gallery 交互 Card 按压中（opacity 面）· ${width}`);
          await page.mouse.up();
          perState.surfaces[`interactive-card-${width}`] = { idle: cardIdle, hover: cardHover, active: cardActive };
          addCheck(
            `interactive-card-opacity-only-${state}-${width}`,
            "交互 Card（gallery press 状态）：过渡只含 opacity，不含 transform（玻璃面不逐帧重栅格化）",
            cardIdle !== null && /opacity/.test(String(cardIdle.property)) && !/transform/.test(String(cardIdle.property)),
            { property: cardIdle?.property, duration: cardIdle?.duration },
          );
          addCheck(
            `interactive-card-active-opacity-${state}-${width}`,
            "交互 Card 按压面生效为 opacity（transform 不参与）",
            cardIdle !== null && cardActive !== null && cardActive.opacity < cardIdle.opacity && cardActive.transform === "none",
            { idle: cardIdle?.opacity, active: cardActive?.opacity, transform: cardActive?.transform },
          );
        } else {
          // The before build's gallery exists (it predates the batch) but has
          // no interactive Card cell: visit it and record the absence rather
          // than assuming it from the task-card page.
          await page.goto(`${BASE}/kit?fixture=1`, { waitUntil: "load" });
          await page.waitForTimeout(1200);
          const cardPresent = await page.locator('[data-testid="gallery-card-press"]').count();
          addCheck(
            `interactive-card-absent-${state}-${width}`,
            "before 构建的 gallery 没有交互 Card 单元（该 API 由本批引入，交互证据只覆盖 after）",
            cardPresent === 0,
            { galleryCardPress: cardPresent },
          );
        }
        } finally {
          await context.close();
        }
      }
    }

    // ---- 3. settings provider dialog (the product's own /settings route) --
    // The dialog's before/after claim is asserted in both builds: the before
    // build already entered with a fade. Its normal-motion settled frames are
    // byte-identical to the after build's, so the pair is labelled unchanged.
    activeDist = dists.app[state];
    for (const width of [1280, 390]) {
      const height = width === 390 ? 844 : 900;
      const { context, page } = await view(width, height, "/settings?fixture=1");
      try {
        const configure = '[data-testid="provider-configure-s2api"]';
        await page.locator(configure).waitFor({ state: "visible", timeout: 20_000 });
        await scrollIntoView(page, configure);
        const buttonIdle = await probe(page, configure);
        const measured = await layoutClip(page, configure);
        const clip = measured?.clip ?? null;
        await startDialogSampler(page);
        const buttonPress = await focusedPress(
          page,
          configure,
          clip,
          `${state}-button-press-${width}`,
          `Provider 配置按钮按压中（焦点+鼠标按下）· ${width}`,
        );
        if (clip !== null) clips[`${state}:button-press:${width}`] = clip;
        perState.surfaces[`provider-button-${width}`] = { idle: buttonIdle, press: buttonPress, clip };
        addCheck(
          `button-no-layout-shift-${state}-${width}`,
          "按钮按压不改变布局盒",
          buttonIdle !== null && buttonPress !== null && buttonIdle.layoutWidth === buttonPress.down.layoutWidth && buttonIdle.layoutHeight === buttonPress.down.layoutHeight,
          { idle: [buttonIdle?.layoutWidth, buttonIdle?.layoutHeight], down: [buttonPress?.down?.layoutWidth, buttonPress?.down?.layoutHeight] },
        );
        if (state === "after") {
          addCheck(
            `button-transition-${state}-${width}`,
            "按钮有 opacity/transform 过渡（120ms）",
            buttonIdle !== null && /opacity|transform/.test(String(buttonIdle.property)) && /0\.12s|120ms/.test(String(buttonIdle.duration)),
            { property: buttonIdle?.property, duration: buttonIdle?.duration },
          );
          addCheck(
            `button-press-transform-${state}-${width}`,
            "按钮压下面带 scale",
            buttonPress !== null && /matrix\(/.test(String(buttonPress.down.transform)),
            { down: buttonPress?.down?.transform },
          );
          addCheck(
            `button-focus-ring-survives-press-${state}-${width}`,
            "按钮按压不丢键盘焦点环",
            buttonPress !== null && ringPresent(buttonPress.beforePress) && ringPresent(buttonPress.down) && /matrix\(/.test(String(buttonPress.down.transform)),
            { focused: buttonPress?.beforePress?.outlineWidth, pressed: buttonPress?.down?.outlineWidth, outlineColor: buttonPress?.down?.outlineColor },
          );
        }

        await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible", timeout: 20_000 });
        const samples = await readDialogSamples(page);
        await page.waitForTimeout(600);
        const settled = await readDialogState(page);
        // The first sampled frame that already has a laid-out card is the
        // entering face (the fade does not move the card, so its rect must
        // equal the settled one).
        const firstCard = samples.find((sample) => sample.card !== null && sample.card.width > 0)?.card ?? null;
        const enteringOpacity = samples.length
          ? Math.min(...samples.map((sample) => sample.opacity))
          : null;
        // The first frame that has painted anything: the value the old 40 ms
        // single-frame probe recorded (0.152574), now measured per frame.
        const firstPainted = samples.find((sample) => sample.opacity > 0)?.opacity ?? null;
        const nativeAnimation = samples.length ? samples[samples.length - 1].animation : null;
        perState.surfaces[`provider-dialog-${width}`] = { button: buttonIdle, samples, settled, enteringCard: firstCard };
        dialogTruth[state][width] = { enteringOpacity, firstPainted, nativeAnimation, settledOpacity: settled.dialogOpacity };
        await shot(page, `${state}-settings-dialog-open-${width}`, `设置 Provider 对话框（已稳定；正常动态下两构建相同）· ${width}`);
        addCheck(
          `dialog-settled-frame-${state}-${width}`,
          "对话框稳定后落在可读的居中盒（无塌陷/零高帧）",
          settled.card !== null && settled.card.width > 200 && settled.card.height > 100,
          settled.card,
        );
        addCheck(
          `dialog-no-layout-shift-${state}-${width}`,
          "对话框进入过程不改变卡片布局盒（opacity 过渡，位移为 0）",
          settled.card !== null && firstCard !== null &&
            firstCard.x === settled.card.x && firstCard.y === settled.card.y &&
            firstCard.width === settled.card.width && firstCard.height === settled.card.height,
          { entering: firstCard, settled: settled.card },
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
        // The before build already faded: this is a baseline fact, not a
        // delta introduced by the batch (the old report claimed otherwise).
        addCheck(
          `dialog-fade-preexisting-${state}-${width}`,
          "正常动态下对话框以淡入进入（before 构建已如此，不是本批新增）",
          enteringOpacity !== null && enteringOpacity < 1 && settled.dialogOpacity === 1,
          { entering: enteringOpacity, settled: settled.dialogOpacity },
        );
        addCheck(
          `dialog-animation-normal-${state}-${width}`,
          "正常动态下原生层收到的 animation 是 fade（两构建一致）",
          nativeAnimation === "fade",
          { nativeAnimation },
        );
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

    // ---- 4. reduced motion: the same surfaces with the system setting -----
    activeDist = dists.app[state];
    for (const width of [1280, 390]) {
      const height = width === 390 ? 844 : 900;
      const { context, page } = await view(width, height, "/?fixture=1", { reduced: true });
      try {
        const row = '[data-testid="session-row-demo-chat"]';
        await scrollIntoView(page, row);
        const idle = await probe(page, row);
        const measured = await layoutClip(page, row);
        const clip = measured?.clip ?? null;
        const press = await focusedPress(
          page,
          row,
          clip,
          `${state}-reduced-session-row-press-${width}`,
          `减弱动态 · 会话行按压中 · ${width}`,
        );
        if (clip !== null) clips[`${state}:reduced-session-row-press:${width}`] = clip;
        frames[state].surfaces[`reduced-session-row-${width}`] = { idle, press, clip };
        // The runtime's global `.nsh-reduce` forces transition: none, so a
        // computed-duration assertion would pass even if the fragment did not
        // collapse. Assert state instead: the platform gate is on, the press
        // has no transform, and (after) the press is opacity-only feedback.
        addCheck(
          `reduced-row-platform-${state}-${width}`,
          "减弱动态：平台设置到达应用（nsh-reduce）",
          press !== null && press.down.reduced === true,
          { reduced: press?.down?.reduced },
        );
        addCheck(
          `reduced-row-no-transform-${state}-${width}`,
          "减弱动态：按压不带 scale（transform 片段被去掉）",
          press !== null && press.down.transform === "none",
          { down: press?.down?.transform },
        );
        if (state === "after") {
          addCheck(
            `reduced-row-opacity-feedback-${state}-${width}`,
            "减弱动态：按压仍有 opacity 反馈（active() 只留 opacity）",
            press !== null && press.down.opacity < press.beforePress.opacity && press.down.transform === "none",
            { idle: press?.beforePress?.opacity, down: press?.down?.opacity },
          );
        }
      } finally {
        await context.close();
      }

      // The reduced-motion dialog: before asks the native layer for a fade
      // (but the web runtime's .nsh-reduce rule masks its visuals), after asks
      // for none. The native animation value is the true delta; first-frame
      // opacity is the state the user sees.
      const dialogRun = await view(width, height, "/settings?fixture=1", { reduced: true });
      try {
        const { page } = dialogRun;
        const configure = '[data-testid="provider-configure-s2api"]';
        await page.locator(configure).waitFor({ state: "visible", timeout: 20_000 });
        await scrollIntoView(page, configure);
        await startDialogSampler(page);
        await page.locator(configure).click();
        await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible", timeout: 20_000 });
        const samples = await readDialogSamples(page);
        await page.waitForTimeout(300);
        const settled = await readDialogState(page);
        const firstOpacity = samples.length ? samples[0].opacity : null;
        const nativeAnimation = samples.length ? samples[0].animation : null;
        frames[state].surfaces[`reduced-provider-dialog-${width}`] = { samples, settled };
        await shot(page, `${state}-reduced-settings-dialog-open-${width}`, `减弱动态 · 对话框打开 · ${width}`);
        addCheck(
          `reduced-dialog-animation-${state}-${width}`,
          "减弱动态：原生层收到的 animation 是 none（before 构建仍是 fade）",
          nativeAnimation === (state === "before" ? "fade" : "none"),
          { nativeAnimation, expected: state === "before" ? "fade" : "none" },
        );
        addCheck(
          `reduced-dialog-readable-${state}-${width}`,
          "减弱动态：对话框仍然打开并可读",
          await page.locator('[data-testid="provider-config-dialog-card"]').isVisible(),
          null,
        );
        if (state === "after") {
          addCheck(
            `reduced-dialog-no-fade-${state}-${width}`,
            "减弱动态：对话框首帧即全不透明（不再淡入）",
            firstOpacity === 1,
            { firstOpacity, nativeAnimation },
          );
        }
        await page.keyboard.press("Escape");
        await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "hidden", timeout: 20_000 });
        addCheck(
          `reduced-dialog-closes-${state}-${width}`,
          "减弱动态：Esc 仍然关闭并回到列表",
          (await page.locator('[data-testid="provider-config-dialog"]').count()) === 0 && (await page.locator(configure).isVisible()),
          null,
        );
      } finally {
        await dialogRun.context.close();
      }
    }

    // ---- 5. Sheet: native slide, and its reduced-motion parity -----------
    // The queue renders its Sheet unconditionally (board/queue.tsx:631). Its
    // trigger differs by width: the phone gets the 筛选 button, the desktops
    // open it with the queue's `/` keymap (`keymap.bind("/", …)`), so both
    // widths are measured. At 1280 the inline FilterBar sits behind the sheet —
    // the sheet itself is the same component at either width. Its entry is
    // nsh-base `SheetMotion` (slide + backdrop fade); the kit has no
    // `animation` prop to forward.
    for (const width of [1280, 390]) {
      const height = width === 390 ? 844 : 900;
      for (const [label, reduced] of [["normal", false], ["reduced", true]]) {
        const { context, page } = await view(width, height, "/?fixture=1", { reduced });
        try {
          await openBoardChapter(page);
          await page.locator('[data-testid="board-row-812"]').waitFor({ state: "visible", timeout: 20_000 });
          await startSheetSampler(page);
          if (width === 390) {
            await page.locator('[data-testid="board-filter-open"]').click();
          } else {
            // `/` opens the sheet only when the queue's guard passes (no
            // dialog, no new-task form) and the keyboard is not in an editor.
            await page.locator('[data-testid="board-queue"]').click({ position: { x: 4, y: 4 } });
            await page.keyboard.press("/");
          }
          await page.locator('[data-testid="board-filter-sheet-body"]').waitFor({ state: "visible", timeout: 20_000 });
          await page.waitForTimeout(600);
          const samples = await readSheetSamples(page);
          const startY = samples.length ? Math.max(...samples.map((sample) => sample.y)) : null;
          const endY = samples.length ? samples[samples.length - 1].y : null;
          const travel = startY !== null && endY !== null ? Math.round((startY - endY) * 100) / 100 : null;
          const name = reduced ? "sheet-reduced-open" : "sheet-open";
          sheetTruth[state][`${width}-${label}`] = { samples, startY, endY, travel };
          await shot(page, `${state}-${name}-${width}`, reduced ? `减弱动态 · 任务筛选抽屉打开 · ${width}` : `任务筛选抽屉打开 · ${width}`);
          addCheck(
            `sheet-open-${state}-${width}${reduced ? "-reduced" : ""}`,
            `Sheet 打开并落在可读面板（${width}${reduced ? " · 减弱动态" : ""}）`,
            samples.length > 0 && endY !== null && (await page.locator('[data-testid="board-filter-sheet-body"]').isVisible()),
            { startY, endY, samples: samples.length },
          );
          if (!reduced) {
            addCheck(
              `sheet-slides-in-${state}-${width}`,
              "Sheet 正常动态：面板从边缘滑入（首段 y 低于稳定位）",
              travel !== null && travel > 30,
              { startY, endY, travel },
            );
          } else {
            addCheck(
              `sheet-reduced-parity-${state}-${width}`,
              "Sheet 减弱动态：面板首帧即稳定位（无滑入）",
              travel !== null && Math.abs(travel) <= 1,
              { startY, endY, travel },
            );
          }
          // The footer's 完成 closes through the app-owned signal — a
          // deterministic user path (Escape depends on where the native sheet
          // put the keyboard focus).
          await page.locator('[aria-label="关闭筛选"]').click();
          await page.locator('[data-testid="board-filter-sheet-body"]').waitFor({ state: "hidden", timeout: 20_000 });
          addCheck(
            `sheet-closes-${state}-${width}${reduced ? "-reduced" : ""}`,
            "Sheet 通过「完成」关闭并卸载面板",
            (await page.locator('[data-testid="board-filter-sheet-body"]').count()) === 0,
            null,
          );
        } finally {
          await context.close();
        }
      }
    }
  }

  // ---- 6. cross-build honesty checks ------------------------------------
  // Normal-motion dialog frames are identical because the pre-change build
  // already faded; the pair is evidence of "unchanged", not of a new fade.
  for (const width of [1280, 390]) {
    const before = hashes[`before-settings-dialog-open-${width}.png`];
    const after = hashes[`after-settings-dialog-open-${width}.png`];
    addCheck(
      `dialog-frames-identical-${width}`,
      "正常动态：对话框稳定帧 before/after 逐字节相同（before 已淡入，不是新增淡入）",
      before !== undefined && before === after,
      { before, after },
    );
  }
  // The task-card crop is the same viewport rect in both builds; the card has
  // no feedback in either (the false affordance from #154 is gone), so the
  // numeric transform/transition checks — not byte equality — carry the claim.
  for (const width of [1280, 390]) {
    const beforeClip = clips[`before:task-card-hover:${width}`];
    const afterClip = clips[`after:task-card-hover:${width}`];
    addCheck(
      `crop-clip-identical-task-card-${width}`,
      "任务卡 crop：before/after 使用同一 viewport 矩形（像素可比）",
      beforeClip !== undefined && JSON.stringify(beforeClip) === JSON.stringify(afterClip),
      { before: beforeClip, after: afterClip },
    );

  }
  for (const width of [1280, 390]) {
    const beforeClip = clips[`before:session-row-press:${width}`];
    const afterClip = clips[`after:session-row-press:${width}`];
    addCheck(
      `crop-clip-identical-session-row-${width}`,
      "会话行 crop：before/after 使用同一 viewport 矩形（像素可比）",
      beforeClip !== undefined && JSON.stringify(beforeClip) === JSON.stringify(afterClip),
      { before: beforeClip, after: afterClip },
    );
  }

  // ---- 7. provenance and coverage --------------------------------------
  addCheck("provenance-labelled", "两个构建都标注了源码提交", isSha(BEFORE_COMMIT) && isSha(AFTER_COMMIT), {
    before: BEFORE_COMMIT,
    after: AFTER_COMMIT,
  });
  addCheck("provenance-before-reachable", "before 提交在本仓库可达", reachable(BEFORE_COMMIT), { before: BEFORE_COMMIT });
  addCheck("provenance-after-reachable", "after 提交在本仓库可达", reachable(AFTER_COMMIT), { after: AFTER_COMMIT });
  addCheck("provenance-before-ancestor", "before 提交是 HEAD 的祖先", ancestorOfHead(BEFORE_COMMIT), { before: BEFORE_COMMIT });
  addCheck("provenance-after-ancestor", "after 提交是 HEAD 的祖先", ancestorOfHead(AFTER_COMMIT), { after: AFTER_COMMIT });
  const mergeOk = reachable(MERGE_COMMIT) && ancestorOfHead(MERGE_COMMIT);
  addCheck("provenance-merge-baseline", "批次 1 的合并提交 3a474af5 在本仓库可达且是 HEAD 的祖先", mergeOk, {
    merge: MERGE_COMMIT,
    reachable: reachable(MERGE_COMMIT),
    ancestor: ancestorOfHead(MERGE_COMMIT),
  });

  const missingFrames = [];
  let uncovered = 0;
  COVERAGE.forEach((surface, index) => {
    const missing = surface.frames.filter((frame) => !existsSync(join(SHOTS, frame)) || statSync(join(SHOTS, frame)).size === 0);
    const matching = checks.filter((check) => surface.checkPrefixes.some((prefix) => check.id.startsWith(prefix)));
    const absent = surface.checkPrefixes.filter((prefix) => !matching.some((check) => check.id.startsWith(prefix)));
    const failed = matching.filter((check) => !check.ok);
    const ok = missing.length === 0 && absent.length === 0 && failed.length === 0 && matching.length > 0;
    if (!ok) uncovered += 1;
    missingFrames.push(...missing);
    addCheck(`coverage-${index}`, `覆盖：${surface.surface}`, ok, {
      missing,
      absentPrefixes: absent,
      failed: failed.map((check) => check.id),
    });
  });
  addCheck("coverage", "每个声明面都有磁盘上的 before/after 帧且其断言全过（UNCOVERED=0）", uncovered === 0, {
    uncovered,
    missingFrames,
  });

  addCheck("no-console-errors", "所有页面（含减弱动态）无 pageerror", errors.length === 0, errors);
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
      `<figure><img src="screens/${esc(entry.name)}" alt="${esc(entry.label)}"><figcaption>${esc(entry.label)} · <code>${esc(entry.name)}</code> · sha256 <code>${esc(entry.sha256.slice(0, 16))}…</code></figcaption></figure>`,
  )
  .join("\n");
const measurementRows = [];
for (const state of ["before", "after"]) {
  for (const [surface, value] of Object.entries(frames[state].surfaces)) {
    const idle = value.idle ?? value.button ?? null;
    const face = value.press?.down ?? value.hover ?? null;
    const extra =
      value.samples && value.samples.length
        ? ` enter ${Math.min(...value.samples.map((sample) => sample.opacity)).toFixed(3)} → settled ${value.settled?.dialogOpacity ?? ""} / native ${value.samples[value.samples.length - 1].animation}`
        : "";
    measurementRows.push(
      `<tr><td>${esc(state)}</td><td>${esc(surface)}</td><td><code>${esc(idle?.property)} / ${esc(idle?.duration)}</code></td><td><code>${esc(idle?.transform)}</code></td><td><code>${esc(face?.transform ?? "")}${esc(extra)}</code></td></tr>`,
    );
  }
}
const total = checks.length;
const failed = checks.filter((check) => !check.ok).length;
const uniqueShots = new Set(shots.map((entry) => entry.sha256)).size;
const uncoveredEntry = checks.find((check) => check.id === "coverage");
const uncoveredCount = uncoveredEntry?.detail?.uncovered ?? 0;
const coverageRows = COVERAGE.map((surface) => {
  const missing = surface.frames.filter((frame) => !existsSync(join(SHOTS, frame)));
  const matching = checks.filter((check) => surface.checkPrefixes.some((prefix) => check.id.startsWith(prefix)));
  const ok = missing.length === 0 && matching.length > 0 && matching.every((check) => check.ok);
  return `<tr class="${ok ? "ok" : "bad"}"><td>${esc(surface.surface)}</td><td>${esc(surface.frames.join(", "))}</td><td>${ok ? "已覆盖" : "缺失/失败"}</td></tr>`;
}).join("\n");
const dialogParagraph = [1280, 390].map((width) => {
  const b = dialogTruth.before[width] ?? {};
  const a = dialogTruth.after[width] ?? {};
  return `${width}: before 进入首个已绘制帧 ${b.firstPainted?.toFixed(3) ?? "—"}（最小 ${b.enteringOpacity?.toFixed(3) ?? "—"}）、原生 animation ${b.nativeAnimation ?? "—"}；after 首个已绘制帧 ${a.firstPainted?.toFixed(3) ?? "—"}（最小 ${a.enteringOpacity?.toFixed(3) ?? "—"}）、原生 animation ${a.nativeAnimation ?? "—"}。正常动态稳定帧 before/after ${hashes[`before-settings-dialog-open-${width}.png`] === hashes[`after-settings-dialog-open-${width}.png`] ? "sha256 相同" : "不同"}。`;
}).join(" ");
const sheetParagraph = [[1280, "normal"], [1280, "reduced"], [390, "normal"], [390, "reduced"]].map(([width, label]) => {
  const key = `${width}-${label}`;
  const b = sheetTruth.before[key] ?? {};
  const a = sheetTruth.after[key] ?? {};
  const mode = label === "normal" ? "正常动态" : "减弱动态";
  return `${width} ${mode}: before 位移 ${b.travel ?? "—"}pt，after 位移 ${a.travel ?? "—"}pt。`;
}).join(" ");

writeFileSync(
  join(ROOT, "geometry.json"),
  JSON.stringify(
    {
      report,
      builds: stamp,
      provenance: { before: BEFORE_COMMIT, after: AFTER_COMMIT, merge: MERGE_COMMIT },
      dialog_truth: dialogTruth,
      sheet_motion: sheetTruth,
      frames,
      clips,
      checks,
      errors,
      shot_list: shots,
      shot_hashes: { total: shots.length, unique: uniqueShots },
      coverage: COVERAGE.map((surface) => ({ surface: surface.surface, frames: surface.frames, checkPrefixes: surface.checkPrefixes })),
    },
    null,
    2,
  ),
);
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
<p>脚本生成：<code>cd web &amp;&amp; E2E_BEFORE_COMMIT=… E2E_AFTER_COMMIT=… PLAYWRIGHT_CORE=… node scripts/motion-batch1-evidence.mjs</code>。before = 批次前 <code>cd26376d</code>，after = 本修复分支实际打包的源码提交。传输 fixture（<code>?fixture=1</code>），无真实密钥、无外网。端口 <code>13693</code>（127.0.0.1，脚本退出即释放；13691/13692/13695/13696/13697 已被兄弟证据脚本占用）。</p>
<p>构建：before <code>${esc(stamp.before.bundle)}</code> @ <code>${esc(stamp.before.commit)}</code>；after <code>${esc(stamp.after.bundle)}</code> @ <code>${esc(stamp.after.commit)}</code>。批次 1 的合并提交是 <code>${esc(MERGE_COMMIT)}</code>。证据提交只改证据脚本、<code>design/</code> 产物与 OpenSpec 说明，不进入应用 bundle；两个构建提交都经 <code>git cat-file</code>/祖先检查可达。</p>
<p><strong>对话框的真实差异：</strong>${esc(dialogParagraph)} 改造前 <code>dialog.tsx</code> 已写死 <code>animation="fade"</code>；正常动态下 before/after 的稳定帧逐字节相同（上表 <code>dialog-frames-identical</code>），所以这两张图是「未变」对照，不是「无淡入 → 淡入」。本批对 Dialog 的增量是 reduced-motion 下原生 <code>animation</code> 由 <code>fade</code> 变为 <code>none</code>，以及 Dialog/AlertDialog 统一走 <code>useMotion().overlayAnimation()</code>。</p>
<p><strong>Sheet：</strong>开合是原生 <code>SheetMotion</code>（滑入 + 遮罩淡入）；<code>nsh/base</code> 0.9 的 <code>SheetProps</code> 没有 <code>animation</code> 字段，不能转发 <code>overlayAnimation()</code>。减弱动态由原生 <code>reduceMotion()</code> 直接收敛：下面 <code>sheet-reduced-parity</code> 断言首帧即稳定位。覆盖率表按此如实写成「Dialog/AlertDialog 统一入口；Sheet 原生 motion」，不再声称同一入口。Sheet 在 1280 也存在：<code>board/queue.tsx</code> 的 <code>&lt;Sheet&gt;</code> 无条件渲染，桌面由队列的 <code>/</code> keymap 打开（390 的「筛选」按钮是手机入口），两个宽度都测。${esc(sheetParagraph)}</p>
<p><strong>交互 Card：</strong>Card 的 hover/active/onPress API 在批次 1 没有产品调用点，活体证据是 gallery 的 <code>Card · press</code> 单元（testID <code>gallery-card-press</code>，本次新增；before 构建没有它，记为 absent）。after 构建实测 <code>transition-property: opacity</code>（不含 transform），按压面只改 opacity。帧 <code>gallery-card-press-{1280,390}.png</code> 只有按压态，不构成 before/after 对照。</p>
<p><strong>读法：</strong>「过渡属性 / 时长」来自打包产物渲染后的 computed style；「按下/悬停 transform」是真实指针交互后的一帧。单帧证明方向与存在性，不证明曲线。crop 的 clip 由静止态 <code>offsetWidth/offsetHeight</code> 与同一 viewport 矩形推导，before/after 逐一比对相同；<code>UNCOVERED</code> 由磁盘上的帧与断言结果计算。共 ${shots.length} 帧、${uniqueShots} 个不同 sha256：终态与跨模式帧会重复，唯一哈希数少于帧数；减弱动态的结论来自逐帧轨迹采样（首帧透明度、原生 <code>animation</code>、面板 y 起点），不依赖「存在一张不同的稳定图」。减弱动态由浏览器 <code>prefers-reduced-motion: reduce</code> 驱动；运行时全局 <code>.nsh-reduce</code> 会把 computed duration 归零，所以这里不用时长作判据，改断言状态：无 transform、opacity-only 按压、原生 <code>animation</code> 值、Sheet 首帧几何。任务卡没有 <code>onPress</code>，#154 的 1px hover 抬升已撤回；两构建的悬停帧与 crop 使用同一 viewport 矩形，布局与 transform 都不变（文本亚像素渲染可能有 ≤7/255 的差异，肉眼不可辨）。</p>
<h2>验收断言（${total - failed}/${total} 通过）</h2><table><thead><tr><th>ID</th><th>判据</th><th>结果</th><th>实测</th></tr></thead><tbody>${checkRows}</tbody></table>
<h2>逐面测量</h2><table><thead><tr><th>构建</th><th>表面</th><th>过渡属性 / 时长</th><th>静止 transform</th><th>按下/打开</th></tr></thead><tbody>${measurementRows.join("\n")}</tbody></table>
<h2>覆盖（UNCOVERED=${uncoveredCount}）</h2><table><thead><tr><th>视觉面</th><th>帧（磁盘校验）</th><th>状态</th></tr></thead><tbody>${coverageRows}</tbody></table>
<h2>帧</h2>${figures}
</main></body></html>`,
);

console.log(`report: ${shots.length} screenshots, ${checks.length} checks, ${failed} failed`);
process.exitCode = failed > 0 || errors.length > 0 ? 1 : 0;
