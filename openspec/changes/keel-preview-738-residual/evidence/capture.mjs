// #738 residual evidence: before = packaged `web/preview-app.tsx` from clean
// origin/main (`0707e65c7`, the rebased branch base, sg-v2.14.0 pin);
// after = packaged from PR #776 code head (`92abd792c`), the commit recorded
// as `codeCommit` in report.json. Later commits on the same PR touch only
// evidence/OpenSpec docs, never `web/`.
// The served `app.<hash>.js` bundle names are recorded so the report is bound
// to the exact built artifact checked at capture time.
// Real Chromium (chromium-1259) over loopback HTTP; each check is an explicit
// before/after assertion so a regression on either side fails the run.
//
// Usage: node capture.mjs <beforeBase> <afterBase> <outDir>
import { createRequire } from "node:module";
import fs from "node:fs";
import path from "node:path";

const require = createRequire("/private/tmp/hive-audit-tools/node_modules/package.json");
const { chromium } = require("playwright-core");
const CHROME = "/Users/admin/Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const BEFORE = process.argv[2] || "http://127.0.0.1:13791/";
const AFTER = process.argv[3] || "http://127.0.0.1:13792/";
const OUT = process.argv[4] || "/private/tmp/keel-738-residual-evidence";

const CODE_COMMIT = "92abd792c7a6103c935452ac42201df28673cd72";
const BEFORE_COMMIT = "0707e65c79135a1ce42399d3f56efd92e0700f7b";
const bundleOf = async (base) => {
  try {
    const html = await (await fetch(base)).text();
    return html.match(/app\.[a-z0-9]+\.js/)?.[0] ?? null;
  } catch {
    return null;
  }
};
const beforeBundle = await bundleOf(BEFORE);
const afterBundle = await bundleOf(AFTER);

const init = () => {
  localStorage.setItem("nsh:com.fde2e.keel:keel:locale", "zh-CN");
  localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", "dark");
};

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
const checks = [];
const record = (id, expected, before, after) => {
  const ok = before === expected.before && after === expected.after;
  checks.push({ id, expected, before, after, ok });
  return ok;
};

const snapWeight = (page) => page.evaluate(() => {
  const q = (tid) => document.querySelector(`[data-testid="${tid}"]`);
  const t = (tid) => q(tid)?.innerText?.trim() ?? null;
  const bay = q("preview-panel-bay");
  const generic = document.querySelector('[data-testid^="weight-generic-"]');
  return {
    variantPicker: t("preview-panel-variant-picker-select"),
    statePicker: t("preview-panel-state-picker-select"),
    bayText: (bay?.innerText || "").replace(/\n/g, " / "),
    genericText: generic ? (generic.innerText || "").replace(/\n/g, " / ") : null,
  };
});
const pickOption = async (page, pickerTid, want) => {
  await page.locator(`[data-testid="${pickerTid}"]`).click();
  await page.waitForTimeout(350);
  const labels = await page.evaluate(() => [...document.querySelectorAll('[role="option"]')].map((e) => (e.innerText || "").trim()));
  const hit = labels.find((label) => label.includes(want));
  let clicked = null;
  if (hit) {
    await page.evaluate((txt) => {
      const el = [...document.querySelectorAll('[role="option"]')].find((x) => (x.innerText || "").trim() === txt);
      el?.click();
    }, hit);
    clicked = hit;
  }
  await page.waitForTimeout(800);
  return clicked;
};

const weightCase = async (base, prefix, entry, step, screenshot) => {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "dark", locale: "zh-CN" });
  const page = await ctx.newPage();
  const errs = [];
  page.on("pageerror", (e) => errs.push(String(e).slice(0, 200)));
  await page.addInitScript(init);
  await page.goto(`${base}?entry=${encodeURIComponent(entry)}`, { waitUntil: "load", timeout: 60000 });
  await page.waitForTimeout(1800);
  const initial = await snapWeight(page);
  const clicked = step.kind === "variant"
    ? await pickOption(page, "preview-panel-variant-picker-select", step.want)
    : await pickOption(page, "preview-panel-state-picker-select", step.want);
  await page.waitForTimeout(900);
  const after = await snapWeight(page);
  if (screenshot) await page.screenshot({ path: path.join(OUT, `${prefix}-${screenshot}`) });
  await ctx.close();
  return { prefix, errs, clicked, initial, after };
};

// ---- P1-5 §1: settings.about variant loading → loading (generic face) ----
const about = {};
about.before = await weightCase(BEFORE, "before", "settings.about", { kind: "variant", want: "loading → loading" }, "p1-5-settings.about-variant-loading.png");
about.after = await weightCase(AFTER, "after", "settings.about", { kind: "variant", want: "loading → loading" }, "p1-5-settings.about-variant-loading.png");
record(
  "P1-5-settings.about-variant-loading",
  { before: "online (stale)", after: "loading" },
  about.before.after.bayText.includes("状态机状态 online") && about.before.after.variantPicker === "loading → loading" ? "online (stale)" : about.before.after.bayText.slice(0, 60),
  about.after.after.bayText.includes("状态机状态 loading · PreviewPanel 态 loading · 映射 loading") ? "loading" : about.after.after.bayText.slice(0, 60),
);

// ---- P1-5 §2: example.status-card variant submitting → loading (real adapter) ----
const submit = {};
submit.before = await weightCase(BEFORE, "before", "example.status-card", { kind: "variant", want: "submitting → loading" }, "p1-5-example-variant-submitting.png");
submit.after = await weightCase(AFTER, "after", "example.status-card", { kind: "variant", want: "submitting → loading" }, "p1-5-example-variant-submitting.png");
record(
  "P1-5-example-variant-submitting",
  { before: "ready (stale)", after: "submitting" },
  submit.before.after.bayText.includes("example.status-card: ready") && submit.before.after.variantPicker === "submitting → loading" ? "ready (stale)" : submit.before.after.bayText.slice(0, 60),
  submit.after.after.bayText.includes("example.status-card: submitting") ? "submitting" : submit.after.after.bayText.slice(0, 60),
);

// ---- P1-5 §3: variant failed → error renders failed; then State pick loading → tab wins ----
const failed = {};
failed.before = await weightCase(BEFORE, "before", "example.status-card", { kind: "variant", want: "failed → error" }, "p1-5-example-variant-failed.png");
failed.after = await weightCase(AFTER, "after", "example.status-card", { kind: "variant", want: "failed → error" }, "p1-5-example-variant-failed.png");
record(
  "P1-5-example-variant-failed",
  { before: "ready (stale)", after: "failed" },
  failed.before.after.bayText.includes("example.status-card: ready") ? "ready (stale)" : failed.before.after.bayText.slice(0, 60),
  failed.after.after.bayText.includes("example.status-card: failed") ? "failed" : failed.after.after.bayText.slice(0, 60),
);

// state pick afterwards keeps tab priority (both builds pass: regression guard)
const stateWin = {};
for (const [label, base] of [["before", BEFORE], ["after", AFTER]]) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "dark", locale: "zh-CN" });
  const page = await ctx.newPage();
  await page.addInitScript(init);
  await page.goto(`${base}?entry=example.status-card`, { waitUntil: "load", timeout: 60000 });
  await page.waitForTimeout(1500);
  await pickOption(page, "preview-panel-variant-picker-select", "failed → error");
  await pickOption(page, "preview-panel-state-picker-select", "loading");
  await page.waitForTimeout(700);
  stateWin[label] = await snapWeight(page);
  await page.screenshot({ path: path.join(OUT, `${label}-p1-5-example-state-loading-tab-wins.png`) });
  await ctx.close();
}
record(
  "P1-5-example-state-tab-wins",
  { before: "submitting", after: "submitting" },
  stateWin.before.bayText.includes("example.status-card: submitting") ? "submitting" : stateWin.before.bayText.slice(0, 80),
  stateWin.after.bayText.includes("example.status-card: submitting") ? "submitting" : stateWin.after.bayText.slice(0, 80),
);

// ---- P1-5 §4: URL deep link ?variant=submitting&state=loading ----
const deep = {};
for (const [label, base] of [["before", BEFORE], ["after", AFTER]]) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "dark", locale: "zh-CN" });
  const page = await ctx.newPage();
  await page.addInitScript(init);
  await page.goto(`${base}?entry=example.status-card&variant=submitting&state=loading`, { waitUntil: "load", timeout: 60000 });
  await page.waitForTimeout(1600);
  deep[label] = await snapWeight(page);
  await page.screenshot({ path: path.join(OUT, `${label}-p1-5-url-deeplink.png`) });
  await ctx.close();
}
record(
  "P1-5-url-deeplink",
  { before: "submitting", after: "submitting" },
  deep.before.bayText.includes("example.status-card: submitting") ? "submitting" : deep.before.bayText.slice(0, 80),
  deep.after.bayText.includes("example.status-card: submitting") ? "submitting" : deep.after.bayText.slice(0, 80),
);

// ---- P1-6: canvas initial keyboard focus + camera keys + click survival ----
const canvasRead = (page) => page.evaluate(() => {
  const w = document.querySelector('[data-testid="canvas-world"]')?.parentElement;
  const cs = w ? getComputedStyle(w) : null;
  let transform = null;
  if (cs && cs.transform && cs.transform.startsWith("matrix(")) {
    const p = cs.transform.slice(7, -1).split(",").map(Number);
    transform = { tx: Math.round(p[4]), ty: Math.round(p[5]), scale: Math.round(p[0] * 1000) / 1000 };
  }
  const active = document.activeElement;
  return {
    transform,
    active: active ? { tid: active.getAttribute("data-testid") || null, tag: active.tagName } : null,
    status: document.querySelector('[data-testid="canvas-focus-status"]')?.innerText || "",
    pct: [...document.querySelectorAll('[data-testid="canvas-toolbar"] *')].map((e) => (e.innerText || "").trim()).filter((t) => /^[0-9]+%$/.test(t)),
  };
});
const canvasCase = async (base, prefix, out, screenshot) => {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "dark", locale: "zh-CN" });
  const page = await ctx.newPage();
  const errs = [];
  page.on("pageerror", (e) => errs.push(String(e).slice(0, 200)));
  await page.addInitScript(init);
  await page.goto(`${base}?mode=canvas`, { waitUntil: "load", timeout: 60000 });
  await page.waitForTimeout(3000);
  const initial = await canvasRead(page);
  await page.screenshot({ path: path.join(out, `${prefix}-${screenshot}`) });
  // press `+` without any click
  await page.keyboard.press("Equal");
  await page.waitForTimeout(400);
  const afterPlus = await canvasRead(page);
  await page.keyboard.press("ArrowRight");
  await page.waitForTimeout(400);
  const afterRight = await canvasRead(page);
  await page.keyboard.press("ArrowDown");
  await page.waitForTimeout(400);
  const afterDown = await canvasRead(page);
  await page.keyboard.press("0");
  await page.waitForTimeout(400);
  // click the centre of the visible Conversation card (non-focusable content)
  await page.mouse.click(500, 450);
  await page.waitForTimeout(300);
  const afterClick = await canvasRead(page);
  await page.keyboard.press("Equal");
  await page.waitForTimeout(400);
  const afterClickPlus = await canvasRead(page);
  // focused text input keeps its keys: type "=" into the search box
  const searchSel = '[data-testid="canvas-focus-search"] input';
  await page.locator(searchSel).click();
  await page.keyboard.type("=");
  await page.waitForTimeout(300);
  const afterType = await canvasRead(page);
  const searchValue = await page.locator(searchSel).inputValue().catch(() => null);
  await page.screenshot({ path: path.join(out, `${prefix}-p1-6-canvas-after-keys.png`) });
  await ctx.close();
  return { prefix, errs, initial, afterPlus, afterRight, afterDown, afterClick, afterClickPlus, afterType, searchValue };
};
const cv = {};
cv.before = await canvasCase(BEFORE, "before", OUT, "p1-6-canvas-initial.png");
cv.after = await canvasCase(AFTER, "after", OUT, "p1-6-canvas-initial.png");
record(
  "P1-6-initial-activeElement",
  { before: "board-page", after: "canvas-camera-surface" },
  cv.before.initial.active?.tid ?? cv.before.initial.active?.tag,
  cv.after.initial.active?.tid ?? cv.after.initial.active?.tag,
);
record(
  "P1-6-initial-plus-zoom",
  { before: "75%", after: "75%→90%" },
  cv.before.afterPlus.pct[0] ?? "none",
  `${cv.after.initial.pct[0]}→${cv.after.afterPlus.pct[0]}`,
);
record(
  "P1-6-initial-ArrowRight-pan",
  { before: "no move", after: "moved" },
  cv.before.initial.transform?.tx === cv.before.afterRight.transform?.tx ? "no move" : "moved",
  cv.after.afterRight.transform?.tx !== cv.after.afterPlus.transform?.tx ? "moved" : "no move",
);
record(
  "P1-6-initial-ArrowDown-pan",
  { before: "no move", after: "moved" },
  cv.before.initial.transform?.ty === cv.before.afterDown.transform?.ty ? "no move" : "moved",
  cv.after.afterDown.transform?.ty !== cv.after.afterRight.transform?.ty ? "moved" : "no move",
);
record(
  "P1-6-card-click-keeps-camera",
  { before: "board-page", after: "canvas-camera-surface" },
  cv.before.afterClick.active?.tid ?? cv.before.afterClick.active?.tag,
  cv.after.afterClick.active?.tid ?? cv.after.afterClick.active?.tag,
);
record(
  "P1-6-click-then-plus-zooms",
  { before: "75%", after: "75%→90%" },
  cv.before.afterClickPlus.pct[0] ?? "none",
  `${cv.after.afterClick.pct[0]}→${cv.after.afterClickPlus.pct[0]}`,
);
record(
  "P1-6-focused-input-keeps-its-keys",
  { before: "no zoom", after: "no zoom" },
  cv.before.afterType.pct[0] === cv.before.afterClickPlus.pct[0] ? "no zoom" : "zoomed",
  cv.after.afterType.pct[0] === cv.after.afterClickPlus.pct[0] ? "no zoom" : "zoomed",
);

// ---- P2-10: 390×844 first-screen anchor overlap ----
const mobileCase = async (base, prefix, out, screenshot) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, colorScheme: "dark", locale: "zh-CN" });
  const page = await ctx.newPage();
  const errs = [];
  page.on("pageerror", (e) => errs.push(String(e).slice(0, 200)));
  await page.addInitScript(init);
  await page.goto(`${base}?entry=BoardPage`, { waitUntil: "load", timeout: 60000 });
  await page.waitForTimeout(2000);
  const rects = await page.evaluate(() => {
    const r = (sel) => {
      const e = document.querySelector(sel);
      if (!e) return null;
      const b = e.getBoundingClientRect();
      return { top: Math.round(b.top), bottom: Math.round(b.bottom), h: Math.round(b.height), left: Math.round(b.left), right: Math.round(b.right), w: Math.round(b.width) };
    };
    return {
      host: r('[data-testid="preview-panel-scroll"]'),
      bay: r('[data-testid="preview-panel-bay"]'),
      anchor: r('[data-testid="preview-review-anchor"]') ?? r('[data-testid="preview-review-scroll"]'),
      card: r('[data-testid^="preview-entry-card-"]'),
      docW: document.documentElement.scrollWidth,
      winW: window.innerWidth,
    };
  });
  await page.screenshot({ path: path.join(out, `${prefix}-${screenshot}`) });
  // scroll the panel host to its end and shoot the reachable anchor
  await page.evaluate(() => {
    const host = document.querySelector('[data-testid="preview-panel-scroll"]');
    if (host) host.scrollTop = host.scrollHeight;
  });
  await page.waitForTimeout(500);
  const anchorTopAfterScroll = await page.evaluate(() => {
    const e = document.querySelector('[data-testid="preview-review-anchor"]') ?? document.querySelector('[data-testid="preview-review-scroll"]');
    const r = e?.getBoundingClientRect();
    return r ? { top: Math.round(r.top), bottom: Math.round(r.bottom) } : null;
  });
  await page.screenshot({ path: path.join(out, `${prefix}-p2-10-mobile390-scrolled.png`) });
  await ctx.close();
  return { prefix, errs, rects, anchorTopAfterScroll };
};
const mob = {};
mob.before = await mobileCase(BEFORE, "before", OUT, "p2-10-mobile390.png");
mob.after = await mobileCase(AFTER, "after", OUT, "p2-10-mobile390.png");
const overlap = (m) => {
  if (!m.rects.anchor || !m.rects.bay) return null;
  const top = Math.max(m.rects.bay.top, m.rects.anchor.top);
  const bottom = Math.min(m.rects.bay.bottom, m.rects.anchor.bottom);
  return Math.max(0, bottom - top);
};
const inViewport = (m) => {
  if (!m.rects.anchor) return null;
  const top = Math.max(0, m.rects.anchor.top);
  const bottom = Math.min(844, m.rects.anchor.bottom);
  return Math.max(0, bottom - top);
};
record(
  "P2-10-anchor-bay-overlap-px",
  { before: "168", after: "0" },
  String(overlap(mob.before)),
  String(overlap(mob.after)),
);
record(
  "P2-10-anchor-first-screen-height-px",
  { before: "168", after: "0" },
  String(inViewport(mob.before)),
  String(inViewport(mob.after)),
);
record(
  "P2-10-host-first-screen-height-px",
  { before: "527", after: "695" },
  String(mob.before.rects.host?.h ?? "none"),
  String(mob.after.rects.host?.h ?? "none"),
);
record(
  "P2-10-no-horizontal-overflow",
  { before: "390=390", after: "390=390" },
  `${mob.before.rects.docW}=${mob.before.rects.winW}`,
  `${mob.after.rects.docW}=${mob.after.rects.winW}`,
);

// ---- P2-1: forced Dialog overlay holds the camera keys; close re-arms them ----
const modalCase = async (base, prefix, out) => {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "dark", locale: "zh-CN" });
  const page = await ctx.newPage();
  const errs = [];
  page.on("pageerror", (e) => errs.push(String(e).slice(0, 200)));
  await page.addInitScript(init);
  await page.goto(`${base}?mode=canvas&overlay=Dialog:open`, { waitUntil: "load", timeout: 60000 });
  await page.waitForTimeout(3000);
  const read = () => page.evaluate(() => {
    const w = document.querySelector('[data-testid="canvas-world"]')?.parentElement;
    let transform = null;
    if (w) {
      const p = getComputedStyle(w).transform;
      if (p.startsWith("matrix(")) {
        const m = p.slice(7, -1).split(",").map(Number);
        transform = { tx: Math.round(m[4]), ty: Math.round(m[5]), scale: Math.round(m[0] * 1000) / 1000 };
      }
    }
    return {
      transform,
      pct: [...document.querySelectorAll('[data-testid="canvas-toolbar"] *')].map((e) => (e.innerText || "").trim()).filter((x) => /^[0-9]+%$/.test(x))[0] ?? null,
      dialogs: [...document.querySelectorAll('[role="dialog"],[role="alertdialog"],.nsh-modal')].length,
    };
  });
  const initial = await read();
  await page.screenshot({ path: path.join(out, `${prefix}-p2-1-modal-open.png`) });
  await page.keyboard.press("Equal");
  await page.waitForTimeout(400);
  const afterPlus = await read();
  // Escape while the forced Dialog is open must not fit the camera (#746 review).
  await page.keyboard.press("Escape");
  await page.waitForTimeout(500);
  const afterEscapeOpen = await read();
  await page.keyboard.press("ArrowDown");
  await page.waitForTimeout(400);
  const afterDown = await read();
  // Close the forced overlay through the toolbar state control.
  await page.locator('[data-testid="canvas-overlay-state-closed"]').click();
  await page.waitForTimeout(800);
  const afterClose = await read();
  await page.keyboard.press("Equal");
  await page.waitForTimeout(500);
  const rearmedPlus = await read();
  await page.keyboard.press("0");
  await page.waitForTimeout(500);
  const rearmedZero = await read();
  // Escape after close fits the camera (the world overview).
  await page.keyboard.press("Escape");
  await page.waitForTimeout(600);
  const rearmedEscape = await read();
  await page.screenshot({ path: path.join(out, `${prefix}-p2-1-modal-closed.png`) });
  await ctx.close();
  return { prefix, errs, initial, afterPlus, afterEscapeOpen, afterDown, afterClose, rearmedPlus, rearmedZero, rearmedEscape };
};
const modal = {};
modal.before = await modalCase(BEFORE, "before", OUT);
modal.after = await modalCase(AFTER, "after", OUT);
record(
  "P2-1-modal-dialog-present-then-gone",
  { before: "1→0", after: "1→0" },
  `${modal.before.initial.dialogs}→${modal.before.afterClose.dialogs}`,
  `${modal.after.initial.dialogs}→${modal.after.afterClose.dialogs}`,
);
record(
  "P2-1-modal-open-plus-stays-100",
  { before: "100%", after: "100%" },
  modal.before.afterPlus.pct ?? "none",
  modal.after.afterPlus.pct ?? "none",
);
record(
  "P2-1-modal-open-escape-stays-100",
  { before: "100%", after: "100%" },
  modal.before.afterEscapeOpen.pct ?? "none",
  modal.after.afterEscapeOpen.pct ?? "none",
);
record(
  "P2-1-modal-open-ArrowDown-no-pan",
  { before: "no move", after: "no move" },
  modal.before.afterEscapeOpen.transform?.ty === modal.before.afterDown.transform?.ty ? "no move" : "moved",
  modal.after.afterEscapeOpen.transform?.ty === modal.after.afterDown.transform?.ty ? "no move" : "moved",
);
record(
  "P2-1-modal-close-rearms-plus",
  { before: "100%", after: "120%" },
  modal.before.rearmedPlus.pct ?? "none",
  modal.after.rearmedPlus.pct ?? "none",
);
record(
  "P2-1-modal-close-rearms-zero",
  { before: "100%", after: "75%" },
  modal.before.rearmedZero.pct ?? "none",
  modal.after.rearmedZero.pct ?? "none",
);
record(
  "P2-1-modal-close-rearms-escape-fit",
  { before: "no fit (dead keys)", after: "fit overview (<100%)" },
  modal.before.rearmedEscape.pct === modal.before.rearmedZero.pct ? "no fit (dead keys)" : `fit ${modal.before.rearmedEscape.pct}`,
  modal.after.rearmedEscape.pct !== modal.after.rearmedZero.pct && modal.after.rearmedEscape.pct !== "100%" ? "fit overview (<100%)" : `still ${modal.after.rearmedEscape.pct}`,
);

const report = {
  issue: "jixoai/keel#738 residual (P1-5, P1-6 keyboard, P2-10, P2-1 modal key isolation)",
  codeCommit: CODE_COMMIT,
  beforeCommit: BEFORE_COMMIT,
  builtFrom: {
    before: `clean origin/main ${BEFORE_COMMIT.slice(0, 9)} packaged web/preview-app.tsx (bundle ${beforeBundle ?? "unknown"})`,
    after: `PR #776 code commit ${CODE_COMMIT.slice(0, 9)} packaged web/preview-app.tsx (bundle ${afterBundle ?? "unknown"})`,
  },
  chromium: "chromium-1259 (Playwright chromium headless)",
  checks,
  passed: checks.filter((c) => c.ok).length,
  total: checks.length,
  raw: { about, submit, failed, stateWin, deep, canvas: cv, mobile: mob, modal },
  screenshots: fs.readdirSync(OUT).filter((name) => name.endsWith(".png")).sort(),
};
fs.writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2));
for (const c of checks) console.log(`${c.ok ? "PASS" : "FAIL"} ${c.id} | before=${c.before} | after=${c.after}`);
console.log(`checks ${report.passed}/${report.total}`);
await browser.close();
