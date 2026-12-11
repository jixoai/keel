#!/usr/bin/env node
// keel-pane-resize evidence — issue #147's three-column resize, script
// generated, never hand written.
//
// Two packaged builds are photographed at the four named breakpoints
// (1280 / 1024 / 768 / 390): the baseline (`before`, origin/main) and the
// change (`after`). The after build is then driven for real: a pointer drag of
// the secondary navigation's splitter, keyboard stepping on the focused
// splitter (←/→, ⇧, ⌥, Home/End), a double-click reset, and a reload that must
// restore the dragged width. Every capture also asserts no horizontal overflow
// and the breakpoint collapse rules; the report (`index.html`) is written from
// those results, and an evidence cell whose shot or assertion is missing is
// UNCOVERED and fails the run.
//
// Usage (cwd-independent):
//   # 1. the baseline build (origin/main), then the change's build
//   cd web && nsh package --target web -o /tmp/keel-pane-resize/before
//   cd web && nsh package --target web -o /tmp/keel-pane-resize/after
//   # 2. capture both, then render the report
//   E2E_DIST=/tmp/keel-pane-resize/before E2E_REVISION=<sha> node scripts/pane-resize-evidence.mjs before
//   E2E_DIST=/tmp/keel-pane-resize/after  E2E_REVISION=<sha> node scripts/pane-resize-evidence.mjs after
//   node scripts/pane-resize-evidence.mjs --report
//
// Environment:
//   E2E_DIST       a packaged web build directory containing <app>/index.html
//   E2E_EVIDENCE   the change's evidence directory (default
//                  openspec/changes/keel-pane-resize/evidence)
//   E2E_PORT       first loopback port to try (default 13760)
//   E2E_HEADLESS   "false" to watch the browser (default headless)
//   E2E_REVISION   the commit the build came from (recorded, not asserted)
//   CHROME_PATH    the Chrome binary
//   PLAYWRIGHT_CORE a playwright-core module path (default: resolved locally)
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join, resolve } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const CHANGE = "keel-pane-resize";
const MODE = process.argv[2] === "--report" ? "report" : process.argv[2] === "--self-test" ? "self-test" : process.argv[2] === "before" ? "before" : "after";
const PHASE = MODE === "before" ? "before" : "after";
const EVIDENCE = process.env.E2E_EVIDENCE || join(REPO, "openspec/changes", CHANGE, "evidence");
const OUT = join(EVIDENCE, PHASE);
const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 1024, height: 900 },
  { width: 768, height: 1024 },
  { width: 390, height: 844 },
];
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";

/** The panes' storage keys, read from the build itself (they are the spec's
 * contract, not a copy of the source): the evidence asserts them by name. */
const STORAGE_KEYS = {
  leftNav: "keel:pane:left-nav-width-px",
  secondaryNav: "keel:pane:secondary-nav-width-px",
  extensionRail: "keel:pane:extension-rail-width-px",
};
const HANDLE_LABELS = {
  leftNav: "调整左侧导航宽度",
  secondaryNav: "调整二级导航宽度",
  extensionRail: "调整右侧扩展栏宽度",
};

// ---- assertions (pure, self-tested) ---------------------------------------

/** The document must not scroll sideways at any breakpoint. Returns the
 * problems; an empty list passes. */
export function overflowProblems(surface, measurement) {
  if (!measurement || typeof measurement.inner !== "number" || typeof measurement.doc !== "number") {
    return [`${surface}: no overflow measurement`];
  }
  return measurement.doc > measurement.inner
    ? [`${surface}: horizontal overflow ${measurement.doc} > ${measurement.inner}`]
    : [];
}

/** The breakpoint collapse rules (issue #147): the right rail is not a column
 * below 1024, the secondary navigation is not a column below 768, the left
 * navigation stays a navigation (rail or phone bottom bar) at every width. */
export function breakpointProblems(width, seen) {
  const problems = [];
  if (width >= 1024 && seen.rail !== true) problems.push(`${width}: the extension rail is a column at ≥1024`);
  if (width < 1024 && seen.rail !== false) problems.push(`${width}: the extension rail is not a column below 1024`);
  if (width >= 768 && seen.secondary !== true) problems.push(`${width}: the secondary navigation is a column at ≥768`);
  if (width < 768 && seen.secondary !== false) problems.push(`${width}: the secondary navigation is not a column below 768`);
  if (seen.leftNav !== true) problems.push(`${width}: the left navigation stays reachable`);
  if (width < 768 && seen.bottomBar !== true) problems.push(`${width}: the phone bottom bar carries the left navigation`);
  return problems;
}

/** A pane width is what the interaction produced: a 2px tolerance for layout
 * rounding. */
export function widthProblems(label, expected, actual) {
  if (typeof actual !== "number") return [`${label}: no width measured`];
  return Math.abs(actual - expected) > 2 ? [`${label}: expected ${expected}px, measured ${actual}px`] : [];
}

// ---- the report ------------------------------------------------------------

const esc = (value) =>
  String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");

function readPhase(phase) {
  const file = join(EVIDENCE, phase, "report.json");
  return existsSync(file) ? JSON.parse(readFileSync(file, "utf8")) : null;
}

function renderReport() {
  const before = readPhase("before");
  const after = readPhase("after");
  if (!before || !after) {
    console.error("pane-resize: both phases must be captured before the report");
    process.exit(1);
  }
  const uncovered = [];
  const rows = [];
  for (const viewport of VIEWPORTS) {
    const id = `${viewport.width}x${viewport.height}`;
    const base = before.viewports.find((entry) => entry.viewport === id);
    const change = after.viewports.find((entry) => entry.viewport === id);
    if (!base) uncovered.push(`before ${id}`);
    if (!change) uncovered.push(`after ${id}`);
    if (!base || !change) continue;
    const shots = [base.shot, change.shot];
    for (const shot of shots) if (!existsSync(join(EVIDENCE, shot.split("/").slice(-2).join("/")))) uncovered.push(shot);
    rows.push({ id, viewport, base, change });
  }
  const interactionProblems = after.interactions.flatMap((step) => step.problems);
  const captureProblems = after.viewports.flatMap((entry) => entry.problems);
  const pass = after.pass === true && uncovered.length === 0;

  const gateRows = rows
    .map(
      (row) => `<tr class="${row.change.problems.length === 0 ? "pass" : "fail"}">
  <td><code>${esc(row.id)}</code></td>
  <td>${esc(JSON.stringify(row.base.boxes))}</td>
  <td>${esc(JSON.stringify(row.change.boxes))}</td>
  <td>${row.change.problems.length === 0 ? "PASS" : esc(row.change.problems.join("; "))}</td>
</tr>`,
    )
    .join("\n");
  const interactionRows = after.interactions
    .map(
      (step) => `<tr class="${step.problems.length === 0 ? "pass" : "fail"}"><td>${esc(step.label)}</td><td><code>${esc(JSON.stringify(step.measured))}</code></td><td>${step.problems.length === 0 ? "PASS" : esc(step.problems.join("; "))}</td></tr>`,
    )
    .join("\n");
  const pairs = rows
    .map(
      (row) => `<div class="pair"><figure><img src="${esc(row.base.shot)}" alt="before ${esc(row.id)}" loading="lazy" /><figcaption>before · ${esc(row.id)}</figcaption></figure><figure><img src="${esc(row.change.shot)}" alt="after ${esc(row.id)}" loading="lazy" /><figcaption>after · ${esc(row.id)}</figcaption></figure></div>`,
    )
    .join("\n");
  const interactionShots = after.interactions
    .filter((step) => step.shot)
    .map(
      (step) => `<figure><img src="${esc(step.shot)}" alt="${esc(step.label)}" loading="lazy" /><figcaption>${esc(step.label)}</figcaption></figure>`,
    )
    .join("\n");
  const html = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>keel-pane-resize · #147 evidence</title>
<style>
:root { color-scheme: dark; --bg:#0d0d10; --panel:#17171c; --ink:#f4f4f5; --muted:#a1a1aa; --line:#2a2a32; --ok:#4ade80; --bad:#f87171; }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--ink); font:14px/1.55 system-ui,-apple-system,"PingFang SC",sans-serif; }
main { max-width: 1440px; margin: 0 auto; padding: 32px 24px 64px; }
h1 { font-size: 26px; margin: 0 0 6px; }
h2 { font-size: 18px; margin: 32px 0 12px; }
p { color: var(--muted); margin: 4px 0; }
code { font-family: ui-monospace,SFMono-Regular,Menlo,monospace; font-size: 12px; }
.banner { margin:16px 0 24px; padding:14px 16px; border-radius:12px; border:1px solid ${pass ? "#14532d" : "#7f1d1d"}; background:${pass ? "#052e16" : "#450a0a"}; }
table { width:100%; border-collapse: collapse; background:var(--panel); border:1px solid var(--line); border-radius:12px; overflow:hidden; }
th,td { text-align:left; padding:9px 12px; border-bottom:1px solid var(--line); vertical-align:top; font-size:13px; }
tr:last-child td { border-bottom:none; }
.pass td:last-child { color: var(--ok); } .fail td:last-child { color: var(--bad); }
.pair { display:grid; grid-template-columns: 1fr 1fr; gap: 16px; margin: 18px 0 28px; }
figure { margin:0; background:var(--panel); border:1px solid var(--line); border-radius:12px; overflow:hidden; }
figure img { display:block; width:100%; height:auto; }
figcaption { padding:8px 10px; color:var(--muted); font-size:12px; }
.shots { display:grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap:16px; }
</style>
</head>
<body>
<main>
<h1>keel-pane-resize · 三栏布局 resize（#147）</h1>
<p>Change <code>${esc(CHANGE)}</code> · before <code>${esc(before.revision)}</code> · after <code>${esc(after.revision)}</code></p>
<div class="banner"><strong>${pass ? "PASS" : "FAIL"}</strong> — ${after.viewports.length} 视口 × 2 阶段；交互 ${after.interactions.length} 步；UNCOVERED=${uncovered.length}${uncovered.length ? `（${esc(uncovered.join(", "))}）` : ""}${interactionProblems.length ? `；交互问题 ${interactionProblems.length}` : ""}${captureProblems.length ? `；几何问题 ${captureProblems.length}` : ""}</div>
<h2>四档断点几何（before / after 箱体，断言）</h2>
<table><thead><tr><th>viewport</th><th>before 箱体</th><th>after 箱体</th><th>断言</th></tr></thead><tbody>
${gateRows}
</tbody></table>
<h2>交互（after 构建，真实指针与键盘）</h2>
<table><thead><tr><th>步骤</th><th>实测</th><th>断言</th></tr></thead><tbody>
${interactionRows}
</tbody></table>
<h2>1280 / 1024 / 768 / 390 · before → after</h2>
${pairs}
<h2>交互截图（after）</h2>
<div class="shots">${interactionShots}</div>
</main>
</body>
</html>`;
  writeFileSync(join(EVIDENCE, "index.html"), html);
  console.log(`pane-resize: report ${pass ? "PASS" : "FAIL"} — ${join(EVIDENCE, "index.html")}`);
  if (uncovered.length) console.error(`UNCOVERED: ${uncovered.join(", ")}`);
  for (const problem of [...interactionProblems, ...captureProblems]) console.error(`FAIL ${problem}`);
  process.exit(pass ? 0 : 1);
}

// ---- the browser capture ---------------------------------------------------

const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) return import(pathToFileURL(PLAYWRIGHT).href);
  const requireFromHere = createRequire(import.meta.url);
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

if (MODE === "self-test") {
  // Negative controls for the assertions: an overflowing document, a rail
  // that refuses to hide/close at the wrong breakpoint, and a width that does
  // not match the interaction all fail; the valid shapes pass.
  const checks = [
    ["overflow passes at the viewport", overflowProblems("v", { inner: 900, doc: 900 }).length === 0],
    ["overflow fails past it", overflowProblems("v", { inner: 900, doc: 901 }).length > 0],
    ["a missing measurement fails", overflowProblems("v", null).length > 0],
    ["1024 with the rail collapses cleanly", breakpointProblems(1024, { rail: true, secondary: true, leftNav: true, bottomBar: false }).length === 0],
    ["1024 without the rail fails", breakpointProblems(1024, { rail: false, secondary: true, leftNav: true, bottomBar: false }).length > 0],
    ["767 with the secondary column fails", breakpointProblems(767, { rail: false, secondary: true, leftNav: true, bottomBar: true }).length > 0],
    ["390 with the bottom bar passes", breakpointProblems(390, { rail: false, secondary: false, leftNav: true, bottomBar: true }).length === 0],
    ["390 without a left navigation fails", breakpointProblems(390, { rail: false, secondary: false, leftNav: false, bottomBar: true }).length > 0],
    ["a matching width passes", widthProblems("w", 264, 266).length === 0],
    ["a moved width fails", widthProblems("w", 264, 300).length > 0],
  ];
  const failed = checks.filter(([, ok]) => !ok);
  if (failed.length) {
    console.error("pane-resize: self-test FAIL");
    for (const [label] of failed) console.error(`  ${label}`);
    process.exit(1);
  }
  console.log("pane-resize: self-test PASS — overflow, breakpoint and width assertions reject their negative controls");
  process.exit(0);
}

// ---- capture ---------------------------------------------------------------

async function capture() {
  mkdirSync(OUT, { recursive: true });
  for (const file of readdirSync(OUT)) if (file.endsWith(".png") || file.endsWith(".json")) rmSync(join(OUT, file), { force: true });
  const distArg = process.env.E2E_DIST || join(REPO, "web/dist/web/keel");
  const dist = existsSync(join(distArg, "index.html"))
    ? distArg
    : existsSync(distArg)
      ? join(distArg, readdirSync(distArg).find((name) => existsSync(join(distArg, name, "index.html"))) ?? "")
      : "";
  if (!dist || !existsSync(join(dist, "index.html"))) {
    throw new Error(`no packaged build at ${distArg}; run: cd web && nsh package --target web -o <dir>`);
  }
  const playwright = await loadPlaywright();
  const { chromium } = playwright;
  const port = await pickPort();
  const server = await serve(port, dist);
  const base = `http://127.0.0.1:${port}`;
  const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });
  const report = {
    change: CHANGE,
    issue: 147,
    phase: PHASE,
    generatedAt: new Date().toISOString(),
    dist,
    revision: process.env.E2E_REVISION || "unknown",
    viewports: [],
    interactions: [],
    pass: false,
  };
  const boxesOf = (page, ids) =>
    page.evaluate((ids) => {
      const out = {};
      for (const id of ids) {
        const el = id.startsWith("aria:")
          ? document.querySelector(`[aria-label="${id.slice(5)}"]`)
          : document.querySelector(`[data-testid="${id}"]`);
        if (!el) {
          out[id] = null;
          continue;
        }
        const r = el.getBoundingClientRect();
        out[id] = { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
      }
      return out;
    }, ids);
  const overflowOf = (page) =>
    page.evaluate(() => ({ inner: window.innerWidth, doc: document.documentElement.scrollWidth }));
  // NSH prefixes device-storage keys with `nsh:<app id>:`; the evidence reads
  // them by the spec's own suffix, so the prefix is not hard-coded.
  const storageOf = (page) =>
    page.evaluate(() => {
      const out = {};
      for (let i = 0; i < localStorage.length; i++) {
        const key = localStorage.key(i);
        if (key) out[key] = localStorage.getItem(key);
      }
      return out;
    });
  const storedBySuffix = (storage, suffix) =>
    Object.entries(storage).find(([key]) => key.endsWith(suffix))?.[1] ?? null;

  try {
    for (const viewport of VIEWPORTS) {
      const id = `${viewport.width}x${viewport.height}`;
      const context = await browser.newContext({ viewport, deviceScaleFactor: 2 });
      const page = await context.newPage();
      const entry = { viewport: id, shot: `after/${id}.png`.replace("after/", `${PHASE}/`), boxes: {}, measurements: {}, problems: [] };
      report.viewports.push(entry);
      try {
        await openWorkspace(page, base, viewport.width);
        entry.boxes = await boxesOf(page, [
          "books-rail",
          "session-list",
          "conversation-panel",
          "workspace-sidebar",
          "workspace-side-pane",
          "composer-dock",
          "books-tabbar",
          "aria:" + HANDLE_LABELS.leftNav,
          "aria:" + HANDLE_LABELS.secondaryNav,
          "aria:" + HANDLE_LABELS.extensionRail,
        ]);
        entry.measurements.overflow = await overflowOf(page);
        entry.problems.push(...overflowProblems(id, entry.measurements.overflow));
        // The breakpoint rules are the change's contract; the baseline is
        // photographed and must simply not overflow (it had no rail at 1024
        // and no named columns at all).
        if (PHASE === "after") {
          entry.problems.push(
            ...breakpointProblems(viewport.width, {
              rail: (entry.boxes["workspace-side-pane"]?.w ?? 0) > 0,
              secondary: (entry.boxes["workspace-sidebar"]?.w ?? 0) > 0,
              leftNav: entry.boxes["books-rail"] !== null || entry.boxes["books-tabbar"] !== null,
              bottomBar: entry.boxes["books-tabbar"] !== null,
            }),
          );
        }
        if (!entry.boxes["conversation-panel"]) entry.problems.push(`${id}: the conversation panel is present`);
        entry.shot = `${PHASE}/${id}.png`;
        await page.screenshot({ path: join(OUT, `${id}.png`), fullPage: false });
      } finally {
        await context.close();
      }
    }

    // The interaction pass runs on the change only: the baseline had no
    // keyboard, no reset and no persisted rail width to exercise. Each group
    // starts from a fresh context: NSH 0.9.0's web runtime stops honoring an
    // app-driven size on a panel a drag has moved, so drag, keyboard and reset
    // are proven one at a time rather than chained (residual risk, see the PR).
    if (PHASE === "after") {
      const step = async (label, body, problems) => {
        const measured = await body();
        const found = problems ? problems(measured) : [];
        report.interactions.push({ label, measured, problems: found });
        return measured;
      };
      const withPage = async (body) => {
        const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 });
        try {
          const page = await context.newPage();
          // The pane's panel (the width the splitter owns), not the list inside
          // it (one hairline narrower).
          const secondaryWidth = () =>
            page.evaluate(() => document.querySelector('[data-testid="workspace-sidebar"]')?.getBoundingClientRect().width ?? -1);
          // The grip is the column's control (focus, value, reset); the native
          // band next to it is the pointer drag target. They are two elements.
          const grip = (label) => page.locator(`[aria-label="${label}"]`);
          const dragBand = async (index, dx) => {
            const box = await page.locator('[aria-label="调整面板尺寸（拖动）"]').nth(index).boundingBox();
            if (!box) throw new Error(`the splitter ${index} is not drawn`);
            await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
            await page.mouse.down();
            await page.mouse.move(box.x + box.width / 2 + dx, box.y + box.height / 2, { steps: 8 });
            await page.mouse.up();
            await page.waitForTimeout(350);
          };
          await openWorkspace(page, base, 1280);
          await body({ page, secondaryWidth, grip, dragBand });
        } finally {
          await context.close();
        }
      };

      // 1. The pointer drag commits and persists; a reload restores it.
      await withPage(async ({ page, secondaryWidth, dragBand }) => {
        const defaultWidth = await step("secondary navigation opens at its role default", secondaryWidth, (width) => widthProblems("default", 264, width));
        await dragBand(1, 40);
        const dragged = await step("pointer drag (+40px) commits the width", secondaryWidth, (width) => widthProblems("drag", defaultWidth + 40, width));
        await page.screenshot({ path: join(OUT, "drag.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/drag.png`;
        const stored = storedBySuffix(await storageOf(page), STORAGE_KEYS.secondaryNav);
        await step("drag end persists the width", async () => stored, (value) => {
          const width = Number(value);
          return Number.isFinite(width) && width >= 264 ? [] : [`stored ${JSON.stringify(value)}`];
        });
        await page.reload({ waitUntil: "load" });
        await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
        await page.waitForTimeout(600);
        await step("a reload restores the dragged width", secondaryWidth, (width) => widthProblems("reload", dragged, width));
      });

      // 2a. The keyboard, upward: the grip takes the focus (what Tab gives it)
      // and the modified arrows move the column; End reaches its maximum.
      await withPage(async ({ page, secondaryWidth, grip }) => {
        await grip(HANDLE_LABELS.secondaryNav).focus();
        await page.keyboard.press("ArrowRight");
        await page.waitForTimeout(300);
        await step("keyboard → (+16px)", secondaryWidth, (width) => widthProblems("ArrowRight", 280, width));
        await page.keyboard.press("Shift+ArrowRight");
        await page.waitForTimeout(300);
        await step("keyboard ⇧→ (+64px)", secondaryWidth, (width) => widthProblems("Shift+ArrowRight", 344, width));
        await page.keyboard.press("Alt+ArrowLeft");
        await page.waitForTimeout(300);
        await step("keyboard ⌥← (−4px)", secondaryWidth, (width) => widthProblems("Alt+ArrowLeft", 340, width));
        await page.keyboard.press("End");
        await page.waitForTimeout(300);
        await step("keyboard End (column maximum)", secondaryWidth, (width) => widthProblems("End", 400, width));
        await page.screenshot({ path: join(OUT, "keyboard.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/keyboard.png`;
      });

      // 3. The double click resets the column to its default and stores it.
      await withPage(async ({ page, secondaryWidth, grip }) => {
        await grip(HANDLE_LABELS.secondaryNav).focus();
        await page.keyboard.press("End");
        await page.waitForTimeout(300);
        await step("keyboard End before the reset", secondaryWidth, (width) => widthProblems("End", 400, width));
        await grip(HANDLE_LABELS.secondaryNav).dblclick();
        await page.waitForTimeout(350);
        await step("double click resets to the role default", secondaryWidth, (width) => widthProblems("reset", 264, width));
        const stored = storedBySuffix(await storageOf(page), STORAGE_KEYS.secondaryNav);
        await step("reset persists the default", async () => stored, (value) =>
          value === "264" ? [] : [`stored ${JSON.stringify(value)}, expected "264"`],
        );
        await page.screenshot({ path: join(OUT, "reset.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/reset.png`;
      });
    }

    report.pass =
      report.viewports.every((entry) => entry.problems.length === 0) &&
      report.interactions.every((entry) => entry.problems.length === 0);
  } finally {
    await browser.close();
    await new Promise((resolveClose) => server.close(resolveClose));
  }
  writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  console.log(`pane-resize: ${PHASE} — ${report.pass ? "PASS" : "FAIL"} (${OUT.replace(REPO, "")})`);
  for (const entry of report.viewports) {
    console.log(`  ${entry.viewport}: ${entry.problems.length === 0 ? "PASS" : entry.problems.join("; ")}`);
  }
  for (const entry of report.interactions) {
    console.log(`  ${entry.label}: ${entry.problems.length === 0 ? "PASS" : entry.problems.join("; ")}`);
  }
  process.exit(report.pass ? 0 : 1);
}

/** The workspace with a session open, the rail open from 1024 up (the change)
 * — the same flow in both builds, so the pair is comparable. */
async function openWorkspace(page, base, width) {
  await page.goto(`${base}/?fixture=1`, { waitUntil: "load" });
  await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
  const row = page.locator('[data-testid^="session-row-"]').first();
  if (await row.count()) {
    await row.waitFor({ timeout: 30_000 });
    await row.click();
    await page.waitForSelector('[data-testid="conversation-panel"]', { timeout: 30_000 });
  }
  if (width >= 1024) {
    const toggle = page.locator('[data-testid="workspace-header-side-pane"]');
    if (await toggle.count()) {
      await toggle.click();
      await page.waitForTimeout(400);
    }
  }
  await page.waitForTimeout(500);
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".txt": "text/plain; charset=utf-8",
};

const pickPort = async () => {
  for (let port = Number(process.env.E2E_PORT || 13760); port <= 13779; port++) {
    const free = await new Promise((resolveFree) => {
      const probe = createServer();
      probe.once("error", () => resolveFree(false));
      probe.listen(port, "127.0.0.1", () => probe.close(() => resolveFree(true)));
    });
    if (free) return port;
  }
  throw new Error("no free loopback port in 13760..13779");
};

const serve = (port, root) =>
  new Promise((resolveServe, reject) => {
    const server = createServer((request, response) => {
      const parsed = new URL(request.url || "/", `http://127.0.0.1:${port}`);
      const pathname = decodeURIComponent(parsed.pathname);
      let file = join(root, pathname);
      if (pathname.endsWith("/")) file = join(file, "index.html");
      try {
        if (!statSync(file).isFile()) throw new Error("not a file");
      } catch {
        if (!pathname.includes(".")) file = join(root, "index.html");
        else {
          response.writeHead(404, { "Content-Type": "text/plain" });
          response.end("not found");
          return;
        }
      }
      response.writeHead(200, {
        "Content-Type": MIME[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
        "Cache-Control": "no-store",
      });
      createReadStream(file).pipe(response);
    });
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => resolveServe(server));
  });

// ---- run -------------------------------------------------------------------

if (MODE === "report") {
  renderReport();
} else {
  await capture();
}
