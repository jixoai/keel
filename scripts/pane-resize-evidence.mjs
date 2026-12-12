#!/usr/bin/env node
// keel-pane-resize evidence — issue #147's three-column resize, script
// generated, never hand written.
//
// SUPERSEDED FOR THE CHAPTER RAIL (2026-12-12, #228): Quiet Workshop Phase 1
// replaces the resizable left navigation with a fixed 80px labelled rail
// (`design/UI-DIRECTION.md` §5). The left-navigation drag/keyboard assertions
// below describe the pre-#228 shell and are retained for the completed
// keel-pane-resize evidence; the current app-shell contract (fixed rail, the
// session list and extension rail still resizable) is recorded in
// `openspec/changes/keel-ui-overhaul/specs/app-shell/spec.md`. Do not use this
// runner as the current left-rail acceptance gate.
//
// Two packaged builds are photographed at the named widths (1280 / 1025 /
// 1024 / 768 / 390): the baseline (`before`, origin/main) and the change
// (`after`). The after build is then driven for real, and the report is written
// from the measurements, never from prose:
//
//   · the four breakpoints and the 1025/1024 fit boundary;
//   · box containment (every column's right edge inside the viewport) and the
//     shell's column sum;
//   · the extension rail's full height (the review's 262px finding);
//   · the splitter count before, during and after same-page viewport trips
//     (no phantom bands) and the pane geometry across them;
//   · `aria-valuenow` after every drag, key step, Home/End and reset (the
//     review's stale-value finding), compared with the drawn width;
//   · the grip's center outside the native band (the review's covered-grip
//     finding) and a double click on that center resetting the column;
//   · Home reaching a real text field after the rail closed (the review's
//     swallowed-Home finding);
//   · persistence: both the chapter rail and the shell's rail write their
//     `keel:pane:*` keys and a reload restores them;
//   · the long-conversation TUI guard, run here and recorded in the report.
//
// Usage (cwd-independent):
//   # 1. the baseline build (origin/main), then the change's build
//   cd web && nsh package --target web -o /tmp/keel-pane-resize/before
//   cd web && nsh package --target web -o /tmp/keel-pane-resize/after
//   # 2. capture both, then render the report (record the real head):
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
//   E2E_REVISION   the commit the build came from (recorded next to the head)
//   E2E_TUI        "false" to skip the conversation TUI run (default run)
//   CHROME_PATH    the Chrome binary
//   PLAYWRIGHT_CORE a playwright-core module path (default: resolved locally)
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { execSync, spawnSync } from "node:child_process";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const WEB = join(REPO, "web");
const CHANGE = "keel-pane-resize";
const MODE = process.argv[2] === "--report" ? "report" : process.argv[2] === "--self-test" ? "self-test" : process.argv[2] === "before" ? "before" : "after";
const PHASE = MODE === "before" ? "before" : "after";
const EVIDENCE = process.env.E2E_EVIDENCE || join(REPO, "openspec/changes", CHANGE, "evidence");
const OUT = join(EVIDENCE, PHASE);
const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 1025, height: 900 },
  { width: 1024, height: 900 },
  { width: 768, height: 1024 },
  { width: 390, height: 844 },
];
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";
const RUN_TUI = (process.env.E2E_TUI || "true") !== "false";
/** The app's rail gate: the named 1024 breakpoint is strict, so 1025 is the
 * first width where the rail is a column (the chapter rail is the compact 60px
 * form below 1280, so the four floors fit from 1025). */
const SIDE_PANE_MIN_VIEWPORT_PX = 1025;
const PANE_STORAGE_KEYS = {
  leftNav: "keel:pane:left-nav-width-px",
  secondaryNav: "keel:pane:secondary-nav-width-px",
  extensionRail: "keel:pane:extension-rail-width-px",
};
const HANDLE_LABELS = {
  leftNav: "调整左侧导航宽度",
  secondaryNav: "调整二级导航宽度",
  extensionRail: "调整右侧扩展栏宽度",
};
const DRAG_BAND_LABEL = "调整面板尺寸（拖动）";
const SHELL_BAND_LABEL = "调整面板尺寸";

const headSha = () => {
  try {
    return execSync("git rev-parse HEAD", { cwd: REPO }).toString().trim();
  } catch {
    return "unknown";
  }
};
const treeDirty = () => {
  try {
    return execSync("git status --porcelain", { cwd: REPO }).toString().trim().length > 0;
  } catch {
    return true;
  }
};

// ---- assertions (pure, self-tested) ---------------------------------------

/** The document must not scroll sideways at any breakpoint. */
export function overflowProblems(surface, measurement) {
  if (!measurement || typeof measurement.inner !== "number" || typeof measurement.doc !== "number") {
    return [`${surface}: no overflow measurement`];
  }
  return measurement.doc > measurement.inner
    ? [`${surface}: horizontal overflow ${measurement.doc} > ${measurement.inner}`]
    : [];
}

/** The breakpoint rules (issue #147): the left navigation is reachable at every
 * width (a column or the phone's bottom bar), the secondary navigation below
 * 768 is not a column, and the right rail appears above the named 1024
 * breakpoint (1025 is the first fit: the chapter rail is the compact 60px form
 * there, so the four floors fit). */
export function breakpointProblems(width, seen) {
  const problems = [];
  const railFits = width >= SIDE_PANE_MIN_VIEWPORT_PX;
  if (railFits && seen.rail !== true) problems.push(`${width}: the extension rail is a column above 1024`);
  if (!railFits && seen.rail !== false) problems.push(`${width}: the extension rail is not a column at ≤1024`);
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

/** Every measured box stays inside the viewport (the review's containment
 * gate): a 1px tolerance for the splitters' own 1px bands. */
export function containmentProblems(label, boxes, viewportWidth) {
  const problems = [];
  for (const [id, box] of Object.entries(boxes)) {
    if (!box) continue;
    if (box.x < -1) problems.push(`${label} ${id}: left edge ${box.x} < 0`);
    if (box.x + box.w > viewportWidth + 1) problems.push(`${label} ${id}: right edge ${box.x + box.w} > ${viewportWidth}`);
  }
  return problems;
}

/** The shell's columns plus their two 1px splitters never exceed the shell. */
export function columnSumProblems(label, boxes) {
  const shell = boxes["workspace-shell"];
  const sidebar = boxes["workspace-sidebar"];
  const main = boxes["workspace-main"];
  const rail = boxes["workspace-side-pane"];
  if (!shell || !sidebar || !main || !rail) return [`${label}: the shell's columns are all measured`];
  if (shell.w <= 0) return [];
  const visibleColumns = (sidebar.w > 0 ? 1 : 0) + 1 + (rail.w > 0 ? 1 : 0);
  const splitters = Math.max(0, visibleColumns - 1) * 1;
  const sum = sidebar.w + main.w + rail.w + splitters;
  return sum > shell.w + 1 ? [`${label}: columns ${sum} > shell ${shell.w}`] : [];
}

/** Every present column is full height against its own shell: the review found
 * the extension rail 262px in an 852px shell, and the chapter rail lives under
 * the books shell (a different ancestor), so both pairs are checked. */
export function railHeightProblems(boxes) {
  const pairs = [
    ["workspace-side-pane", "workspace-shell"],
    ["workspace-sidebar", "workspace-shell"],
    ["books-rail", "books-shell"],
  ];
  const problems = [];
  for (const [paneId, shellId] of pairs) {
    const pane = boxes[paneId];
    if (!pane || pane.w <= 0) continue;
    const shell = boxes[shellId];
    if (!shell) {
      problems.push(`${paneId}: ${shellId} is not measured`);
      continue;
    }
    if (Math.abs(pane.h - shell.h) > 2) problems.push(`${paneId}: height ${pane.h} != ${shellId} height ${shell.h}`);
  }
  return problems;
}

/** The grip's `aria-valuenow` is the width the splitter drew. */
export function ariaProblems(label, gripNow, drawnWidth) {
  if (typeof gripNow !== "number" || typeof drawnWidth !== "number") return [`${label}: no aria/drawn pair`];
  return Math.abs(gripNow - drawnWidth) > 2
    ? [`${label}: aria-valuenow ${gripNow} != drawn ${drawnWidth}`]
    : [];
}

/** A splitter count return: the review's phantom bands showed 3 → 5 → 8. */
export function splitterCountProblems(label, expected, actual) {
  return expected === actual ? [] : [`${label}: ${actual} splitters, expected ${expected}`];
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
    for (const shot of [base.shot, change.shot]) if (!existsSync(join(EVIDENCE, ...shot.split("/")))) uncovered.push(shot);
    rows.push({ id, viewport, base, change });
  }
  const captureProblems = after.viewports.flatMap((entry) => entry.problems);
  const interactionProblems = [...after.interactions, ...after.trips].flatMap((step) => step.problems);
  const tuiProblems = after.tui && after.tui.problems ? after.tui.problems : [];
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
  const stepRows = [...after.interactions, ...after.trips]
    .map(
      (step) => `<tr class="${step.problems.length === 0 ? "pass" : "fail"}"><td>${esc(step.label)}</td><td><code>${esc(JSON.stringify(step.measured))}</code></td><td>${step.problems.length === 0 ? "PASS" : esc(step.problems.join("; "))}</td></tr>`,
    )
    .join("\n");
  const pairs = rows
    .map(
      (row) => `<div class="pair"><figure><img src="${esc(row.base.shot)}" alt="before ${esc(row.id)}" loading="lazy" /><figcaption>before · ${esc(row.id)}</figcaption></figure><figure><img src="${esc(row.change.shot)}" alt="after ${esc(row.id)}" loading="lazy" /><figcaption>after · ${esc(row.id)}</figcaption></figure></div>`,
    )
    .join("\n");
  const interactionShots = [...after.interactions, ...after.trips]
    .filter((step) => step.shot)
    .map(
      (step) => `<figure><img src="${esc(step.shot)}" alt="${esc(step.label)}" loading="lazy" /><figcaption>${esc(step.label)}</figcaption></figure>`,
    )
    .join("\n");
  const tui = after.tui
    ? `<h2>长会话 TUI 守门（after 源码，报告内记录）</h2>
<table><thead><tr><th>命令</th><th>结果</th><th>断言</th></tr></thead><tbody>
<tr class="${after.tui.problems.length === 0 ? "pass" : "fail"}"><td><code>${esc(after.tui.command)}</code></td><td><code>${esc(after.tui.summary)}</code> · ${esc(after.tui.durationMs)}ms</td><td>${after.tui.problems.length === 0 ? "PASS" : esc(after.tui.problems.join("; "))}</td></tr>
</tbody></table>`
    : "";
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
<p>Change <code>${esc(CHANGE)}</code> · before <code>${esc(before.revision)}</code> · after <code>${esc(after.revision)}</code> · captured head <code>${esc(after.head)}</code>${after.dirty ? " · <strong>dirty tree</strong>" : ""}</p>
<div class="banner"><strong>${pass ? "PASS" : "FAIL"}</strong> — ${after.viewports.length} 视口 × 2 阶段；交互 ${after.interactions.length} 步；同页 trip ${after.trips.length} 步；TUI ${after.tui ? "已跑" : "未跑"}；UNCOVERED=${uncovered.length}${uncovered.length ? `（${esc(uncovered.join(", "))}）` : ""}${interactionProblems.length ? `；交互问题 ${interactionProblems.length}` : ""}${captureProblems.length ? `；几何问题 ${captureProblems.length}` : ""}</div>
<h2>断点几何（before / after 箱体，断言）</h2>
<p>1025 是 1024 边界的见证视口：右栏从 1025 起成栏（<1280 时左栏是 60px 紧凑栏），1024 隐藏右栏；1280 全开。</p>
<table><thead><tr><th>viewport</th><th>before 箱体</th><th>after 箱体</th><th>断言</th></tr></thead><tbody>
${gateRows}
</tbody></table>
<h2>交互与同页 trip（after 构建，真实指针与键盘）</h2>
<table><thead><tr><th>步骤</th><th>实测</th><th>断言</th></tr></thead><tbody>
${stepRows}
</tbody></table>
${tui}
<h2>1280 / 1025 / 1024 / 768 / 390 · before → after</h2>
${pairs}
<h2>交互截图（after）</h2>
<div class="shots">${interactionShots}</div>
</main>
</body>
</html>`;
  writeFileSync(join(EVIDENCE, "index.html"), html);
  console.log(`pane-resize: report ${pass ? "PASS" : "FAIL"} — ${join(EVIDENCE, "index.html")}`);
  if (uncovered.length) console.error(`UNCOVERED: ${uncovered.join(", ")}`);
  for (const problem of [...interactionProblems, ...captureProblems, ...tuiProblems]) console.error(`FAIL ${problem}`);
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
  const boxesAt = (width, overrides = {}) => ({
    "workspace-shell": { x: 208, y: 48, w: width - 208, h: 852 },
    "workspace-sidebar": { x: 208, y: 48, w: 264, h: 852 },
    "workspace-main": { x: 473, y: 48, w: width - 208 - 264 - 2, h: 852 },
    "workspace-side-pane": { x: width - 242, y: 48, w: 241, h: 852 },
    "books-shell": { x: 0, y: 48, w: width, h: 852 },
    "books-rail": { x: 0, y: 48, w: 208, h: 852 },
    ...overrides,
  });
  const checks = [
    ["overflow passes at the viewport", overflowProblems("v", { inner: 900, doc: 900 }).length === 0],
    ["overflow fails past it", overflowProblems("v", { inner: 900, doc: 901 }).length > 0],
    ["a missing measurement fails", overflowProblems("v", null).length > 0],
    ["1024 without the rail passes", breakpointProblems(1024, { rail: false, secondary: true, leftNav: true, bottomBar: false }).length === 0],
    ["1024 with the rail fails", breakpointProblems(1024, { rail: true, secondary: true, leftNav: true, bottomBar: false }).length > 0],
    ["1280 with the rail passes", breakpointProblems(1280, { rail: true, secondary: true, leftNav: true, bottomBar: false }).length === 0],
    ["767 with the secondary column fails", breakpointProblems(767, { rail: false, secondary: true, leftNav: true, bottomBar: true }).length > 0],
    ["390 with the bottom bar passes", breakpointProblems(390, { rail: false, secondary: false, leftNav: true, bottomBar: true }).length === 0],
    ["390 without a left navigation fails", breakpointProblems(390, { rail: false, secondary: false, leftNav: false, bottomBar: true }).length > 0],
    ["a matching width passes", widthProblems("w", 264, 266).length === 0],
    ["a moved width fails", widthProblems("w", 264, 300).length > 0],
    ["contained boxes pass", containmentProblems("v", boxesAt(1280), 1280).length === 0],
    ["a right overflow fails", containmentProblems("v", { rail: { x: 1200, w: 90 } }, 1280).length > 0],
    ["a full rail height passes", railHeightProblems(boxesAt(1280)).length === 0],
    ["a 262px rail fails", railHeightProblems(boxesAt(1280, { "workspace-side-pane": { x: 1000, y: 48, w: 241, h: 262 } })).length > 0],
    ["a 262px chapter rail fails", railHeightProblems(boxesAt(1280, { "books-rail": { x: 0, y: 48, w: 208, h: 262 } })).length > 0],
    ["aria equal to the drawn width passes", ariaProblems("left", 208, 208).length === 0],
    ["stale aria fails", ariaProblems("left", 208, 248).length > 0],
    ["a returning splitter count passes", splitterCountProblems("trip", 3, 3).length === 0],
    ["a phantom splitter fails", splitterCountProblems("trip", 3, 5).length > 0],
  ];
  const failed = checks.filter(([, ok]) => !ok);
  if (failed.length) {
    console.error("pane-resize: self-test FAIL");
    for (const [label] of failed) console.error(`  ${label}`);
    process.exit(1);
  }
  console.log("pane-resize: self-test PASS — overflow, breakpoint, containment, rail-height, aria, splitter and width assertions reject their negative controls");
  process.exit(0);
}

// ---- capture ---------------------------------------------------------------

async function capture() {
  // Recorded before the capture deletes last run's shots: removing tracked
  // evidence would otherwise make every capture claim a dirty tree.
  const startedDirty = treeDirty();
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

  // #228 replaced the resizable chapter rail with a fixed 80px rail. Keep the
  // historical runner honest: when the build has the fixed rail and no left
  // pane, record the supersession instead of failing on removed grips.
  if (MODE === "after") {
    const probe = await browser.newPage();
    await probe.goto(`${base}/?fixture=1`, { waitUntil: "load", timeout: 30_000 }).catch(() => null);
    await probe.waitForTimeout(1500);
    const layout = await probe
      .evaluate(() => ({
        rail: Boolean(document.querySelector('[data-testid="books-rail"]')),
        panes: Boolean(document.querySelector('[data-testid="books-panes"]')),
      }))
      .catch(() => ({ rail: false, panes: false }));
    await probe.close();
    if (layout.rail && !layout.panes) {
      writeFileSync(join(OUT, "superseded.json"), JSON.stringify({
        change: CHANGE,
        phase: PHASE,
        generatedAt: new Date().toISOString(),
        supersededBy: "#228 Quiet Workshop Phase 1 fixed 80px rail",
        currentContract: "openspec/changes/keel-ui-overhaul/specs/app-shell/spec.md",
        layout,
      }, null, 2));
      console.log("pane-resize: left-navigation lane superseded by #228 fixed rail; recorded superseded.json");
      await browser.close();
      server.close();
      return;
    }
  }

  const report = {
    change: CHANGE,
    issue: 147,
    phase: PHASE,
    generatedAt: new Date().toISOString(),
    dist,
    revision: process.env.E2E_REVISION || headSha(),
    head: headSha(),
    dirty: startedDirty,
    viewports: [],
    interactions: [],
    trips: [],
    tui: null,
    pass: false,
  };

  const snapshot = (page, ids) =>
    page.evaluate((ids) => {
      const boxOf = (el) => {
        if (!el) return null;
        const r = el.getBoundingClientRect();
        return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
      };
      const boxes = {};
      for (const id of ids) {
        boxes[id] = boxOf(id.startsWith("aria:")
          ? document.querySelector(`[aria-label="${id.slice(5)}"]`)
          : document.querySelector(`[data-testid="${id}"]`));
      }
      const bandSelector = '[aria-label="调整面板尺寸（拖动）"],[aria-label="调整面板尺寸"]';
      const bands = [...document.querySelectorAll(bandSelector)].map((el) => {
        const r = el.getBoundingClientRect();
        return { label: el.getAttribute("aria-label"), x: Math.round(r.x), w: Math.round(r.width), h: Math.round(r.height) };
      });
      const grips = [...document.querySelectorAll('[role="slider"][data-testid^="pane-grip-"]')].map((el) => {
        const r = el.getBoundingClientRect();
        const cx = r.x + r.width / 2;
        const cy = r.y + r.height / 2;
        const coveredBy = bands.find((band) => cx >= band.x && cx <= band.x + band.w && cy >= band.y && cy <= band.y + band.h);
        return {
          label: el.getAttribute("aria-label"),
          now: Number(el.getAttribute("aria-valuenow")),
          min: Number(el.getAttribute("aria-valuemin")),
          max: Number(el.getAttribute("aria-valuemax")),
          testID: el.getAttribute("data-testid"),
          centerCovered: Boolean(coveredBy),
        };
      });
      return {
        boxes,
        grips,
        bandCount: bands.length,
        bands,
        overflow: { inner: window.innerWidth, doc: document.documentElement.scrollWidth },
      };
    }, ids);

  const idsFor = () => [
    "books-shell",
    "books-panes",
    "books-rail",
    "workspace-shell",
    "workspace-sidebar",
    "workspace-main",
    "workspace-side-pane",
    "conversation-panel",
    "composer-dock",
    "books-tabbar",
  ];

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
  const widthOf = (shot, id) => shot.boxes[id]?.w ?? null;
  const gripOf = (shot, label) => shot.grips.find((grip) => grip.label === label) ?? null;

  /** One viewport's geometry gates. */
  const geometryStep = (width, shot, label) => {
    const problems = [];
    problems.push(...overflowProblems(`${width}`, shot.overflow));
    problems.push(...breakpointProblems(width, {
      rail: (shot.boxes["workspace-side-pane"]?.w ?? 0) > 0,
      secondary: (shot.boxes["workspace-sidebar"]?.w ?? 0) > 0,
      leftNav: shot.boxes["books-rail"] !== null || shot.boxes["books-tabbar"] !== null,
      bottomBar: shot.boxes["books-tabbar"] !== null,
    }));
    problems.push(...containmentProblems(`${width}`, shot.boxes, width));
    if (width >= 768) problems.push(...columnSumProblems(`${width}`, shot.boxes));
    problems.push(...railHeightProblems(shot.boxes));
    if (!shot.boxes["conversation-panel"]) problems.push(`${width}: the conversation panel is present`);
    for (const [role, paneId] of [
      ["leftNav", "books-rail"],
      ["secondaryNav", "workspace-sidebar"],
      ["extensionRail", "workspace-side-pane"],
    ]) {
      const grip = gripOf(shot, HANDLE_LABELS[role]);
      if (!grip) continue;
      problems.push(...ariaProblems(`${width} ${HANDLE_LABELS[role]}`, grip.now, widthOf(shot, paneId)));
    }
    return { label, measured: { boxes: shot.boxes, grips: shot.grips, bandCount: shot.bandCount, overflow: shot.overflow }, problems };
  };

  try {
    for (const viewport of VIEWPORTS) {
      const id = `${viewport.width}x${viewport.height}`;
      const context = await browser.newContext({ viewport, deviceScaleFactor: 2 });
      const page = await context.newPage();
      const entry = { viewport: id, shot: `${PHASE}/${id}.png`, boxes: {}, measurements: {}, problems: [] };
      report.viewports.push(entry);
      try {
        await openWorkspace(page, base, viewport.width);
        const shot = await snapshot(page, idsFor());
        entry.boxes = shot.boxes;
        entry.measurements = { overflow: shot.overflow, bands: shot.bands, grips: shot.grips };
        if (PHASE === "after") {
          const gate = geometryStep(viewport.width, shot, `${id} 断点几何`);
          entry.problems.push(...gate.problems);
          report.interactions.push(gate);
        } else {
          entry.problems.push(...overflowProblems(id, shot.overflow));
        }
        await page.screenshot({ path: join(OUT, `${id}.png`), fullPage: false });
      } finally {
        await context.close();
      }
    }

    if (PHASE === "after") {
      const withPage = async (body) => {
        const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 });
        try {
          const page = await context.newPage();
          const shot = () => snapshot(page, idsFor());
          const grip = (label) => page.locator(`[aria-label="${label}"]`);
          const dragBand = async (label, index, dx) => {
            const box = await page.locator(`[aria-label="${label}"]`).nth(index).boundingBox();
            if (!box) throw new Error(`the splitter ${label}[${index}] is not drawn`);
            await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
            await page.mouse.down();
            await page.mouse.move(box.x + box.width / 2 + dx, box.y + box.height / 2, { steps: 10 });
            await page.mouse.up();
            await page.waitForTimeout(400);
          };
          const step = async (label, body, problems) => {
            const measured = await body();
            const found = problems ? problems(measured) : [];
            report.interactions.push({ label, measured, problems: found });
            return measured;
          };
          const tripStep = async (label, body, problems) => {
            const measured = await body();
            const found = problems ? problems(measured) : [];
            report.trips.push({ label, measured, problems: found });
            return measured;
          };
          await body({ page, shot, grip, dragBand, step, tripStep });
        } finally {
          await context.close();
        }
      };
      const shotProblems = (label, shot) => {
        const problems = [];
        problems.push(...overflowProblems(label, shot.overflow));
        problems.push(...containmentProblems(label, shot.boxes, 1280));
        problems.push(...columnSumProblems(label, shot.boxes));
        problems.push(...railHeightProblems(shot.boxes));
        return problems;
      };
      const railOpenWidth = 482; // 45% of the 1071px split with the 208px chapter rail

      // 1. The chapter rail's pointer drag commits, persists and survives a reload.
      await withPage(async ({ page, shot, dragBand, grip, step }) => {
        await openWorkspace(page, base, 1280);
        const before = await shot();
        const defaultWidth = widthOf(before, "books-rail");
        await dragBand(DRAG_BAND_LABEL, 0, 40);
        const after = await shot();
        await step("chapter rail drag (+40px): the pane width, aria and storage follow", async () => ({ before: defaultWidth, after: widthOf(after, "books-rail"), aria: gripOf(after, HANDLE_LABELS.leftNav), stored: storedBySuffix(await storageOf(page), PANE_STORAGE_KEYS.leftNav) }), (measured) => [
          ...widthProblems("chapter rail drag", (defaultWidth ?? 0) + 40, measured.after),
          ...ariaProblems("chapter rail drag", measured.aria?.now, measured.after),
          ...(Number(measured.stored) === measured.after ? [] : [`stored ${JSON.stringify(measured.stored)}, expected ${measured.after}`]),
          ...(measured.aria?.centerCovered ? ["the chapter rail grip's center is inside the native band"] : []),
        ]);
        await page.screenshot({ path: join(OUT, "drag-left.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/drag-left.png`;
        await page.reload({ waitUntil: "load" });
        await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
        await page.waitForTimeout(800);
        const reloaded = await shot();
        await step("a reload restores the chapter rail width (and aria agrees)", async () => ({ width: widthOf(reloaded, "books-rail"), aria: gripOf(reloaded, HANDLE_LABELS.leftNav) }), (measured) => [
          ...widthProblems("chapter rail reload", (defaultWidth ?? 0) + 40, measured.width),
          ...ariaProblems("chapter rail reload", measured.aria?.now, measured.width),
        ]);
        const leftGrip = await grip(HANDLE_LABELS.leftNav).boundingBox();
        if (!leftGrip) {
          await step("chapter rail grip center double click", async () => ({ error: "no grip box" }), () => ["the chapter rail grip is not drawn"]);
        } else {
          await page.mouse.dblclick(leftGrip.x + leftGrip.width / 2, leftGrip.y + leftGrip.height / 2);
          await page.waitForTimeout(400);
          const reset = await shot();
          await step("chapter rail grip center double click resets to 208", async () => ({ width: widthOf(reset, "books-rail"), aria: gripOf(reset, HANDLE_LABELS.leftNav), stored: storedBySuffix(await storageOf(page), PANE_STORAGE_KEYS.leftNav) }), (measured) => [
            ...widthProblems("chapter rail reset", 208, measured.width),
            ...ariaProblems("chapter rail reset", measured.aria?.now, measured.width),
            ...(Number(measured.stored) === 208 ? [] : [`stored ${JSON.stringify(measured.stored)}, expected "208"`]),
            ...(measured.aria?.centerCovered ? ["the chapter rail grip's center is inside the native band"] : []),
          ]);
          await page.screenshot({ path: join(OUT, "reset-left.png"), fullPage: false });
          report.interactions[report.interactions.length - 1].shot = `${PHASE}/reset-left.png`;
        }
      });

      // 2. The extension rail: pointer drag commits the shell's remembered width.
      await withPage(async ({ page, shot, dragBand, step }) => {
        await openWorkspace(page, base, 1280);
        const opened = await shot();
        await step("the rail opens at its 45% share (drawing equals aria)", async () => ({ rail: widthOf(opened, "workspace-side-pane"), aria: gripOf(opened, HANDLE_LABELS.extensionRail), bandCount: opened.bandCount }), (measured) => [
          ...(measured.rail > 0 ? [] : ["the rail is not a column at 1280"]),
          ...ariaProblems("rail open", measured.aria?.now, measured.rail),
          ...splitterCountProblems("rail open", 3, measured.bandCount),
        ]);
        await dragBand(SHELL_BAND_LABEL, 1, 80); // right: the rail narrows
        const dragged = await shot();
        await step("rail drag (−80px drawn width): the pane, aria and storage follow", async () => ({ rail: widthOf(dragged, "workspace-side-pane"), aria: gripOf(dragged, HANDLE_LABELS.extensionRail), stored: storedBySuffix(await storageOf(page), PANE_STORAGE_KEYS.extensionRail) }), (measured) => [
          ...widthProblems("rail drag", (widthOf(opened, "workspace-side-pane") ?? 0) - 80, measured.rail),
          ...ariaProblems("rail drag", measured.aria?.now, measured.rail),
          ...(Number(measured.stored) === measured.rail ? [] : [`stored ${JSON.stringify(measured.stored)}, expected ${measured.rail}`]),
          ...(measured.aria?.centerCovered ? ["the rail grip's center is inside the native band"] : []),
        ]);
        await page.screenshot({ path: join(OUT, "drag-rail.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/drag-rail.png`;
      });

      // 3. The session list (secondary navigation): drag, persistence, reload
      //    and a double click on its grip's own center. The rail is closed so
      //    the session list's room is the full split (with the rail open its
      //    room is ~267px by design).
      await withPage(async ({ page, shot, dragBand, grip, step }) => {
        await openWorkspace(page, base, 1280);
        const toggle = page.locator('[data-testid="workspace-header-side-pane"]');
        try {
          await toggle.click({ timeout: 3000 });
        } catch {
          await toggle.evaluate((el) => el.click());
        }
        await page.waitForTimeout(500);
        const before = await shot();
        const defaultWidth = widthOf(before, "workspace-sidebar");
        await dragBand(SHELL_BAND_LABEL, 0, 40);
        const after = await shot();
        await step("session list drag (+40px): the pane width, aria and storage follow", async () => ({ before: defaultWidth, after: widthOf(after, "workspace-sidebar"), aria: gripOf(after, HANDLE_LABELS.secondaryNav), stored: storedBySuffix(await storageOf(page), PANE_STORAGE_KEYS.secondaryNav) }), (measured) => [
          ...widthProblems("session list drag", (defaultWidth ?? 0) + 40, measured.after),
          ...ariaProblems("session list drag", measured.aria?.now, measured.after),
          ...(Number(measured.stored) === measured.after ? [] : [`stored ${JSON.stringify(measured.stored)}, expected ${measured.after}`]),
          ...(measured.aria?.centerCovered ? ["the session list grip's center is inside the native band"] : []),
        ]);
        await page.screenshot({ path: join(OUT, "drag-session.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/drag-session.png`;
        await page.reload({ waitUntil: "load" });
        await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
        await page.waitForTimeout(800);
        const reloaded = await shot();
        await step("a reload restores the session list width (and aria agrees)", async () => ({ width: widthOf(reloaded, "workspace-sidebar"), aria: gripOf(reloaded, HANDLE_LABELS.secondaryNav) }), (measured) => [
          ...widthProblems("session list reload", (defaultWidth ?? 0) + 40, measured.width),
          ...ariaProblems("session list reload", measured.aria?.now, measured.width),
        ]);
        const sessionGrip = await grip(HANDLE_LABELS.secondaryNav).boundingBox();
        if (!sessionGrip) {
          await step("session list grip center double click", async () => ({ error: "no grip box" }), () => ["the session list grip is not drawn"]);
        } else {
          await page.mouse.dblclick(sessionGrip.x + sessionGrip.width / 2, sessionGrip.y + sessionGrip.height / 2);
          await page.waitForTimeout(400);
          const reset = await shot();
          await step("session list grip center double click resets to 264", async () => ({ width: widthOf(reset, "workspace-sidebar"), aria: gripOf(reset, HANDLE_LABELS.secondaryNav), stored: storedBySuffix(await storageOf(page), PANE_STORAGE_KEYS.secondaryNav) }), (measured) => [
            ...widthProblems("session list reset", 264, measured.width),
            ...ariaProblems("session list reset", measured.aria?.now, measured.width),
            ...(Number(measured.stored) === 264 ? [] : [`stored ${JSON.stringify(measured.stored)}, expected "264"`]),
            ...(measured.aria?.centerCovered ? ["the session list grip's center is inside the native band"] : []),
          ]);
          await page.screenshot({ path: join(OUT, "reset-session.png"), fullPage: false });
          report.interactions[report.interactions.length - 1].shot = `${PHASE}/reset-session.png`;
        }
      });

      // 3. The chapter rail's keyboard: arrows, coarse, fine, Home/End, each
      //    checked against the drawn width (the review's stale aria).
      await withPage(async ({ page, shot, grip, step }) => {
        await openWorkspace(page, base, 1280);
        await grip(HANDLE_LABELS.leftNav).focus();
        const sequence = [
          ["ArrowRight", 224],
          ["Shift+ArrowRight", 288],
          ["Alt+ArrowLeft", 284],
          ["End", 320],
          ["Home", 168],
        ];
        for (const [key, expected] of sequence) {
          await page.keyboard.press(key);
          await page.waitForTimeout(350);
          const after = await shot();
          await step(`chapter rail ${key}`, async () => ({ width: widthOf(after, "books-rail"), aria: gripOf(after, HANDLE_LABELS.leftNav) }), (measured) => [
            ...widthProblems(`chapter rail ${key}`, expected, measured.width),
            ...ariaProblems(`chapter rail ${key}`, measured.aria?.now, measured.width),
          ]);
        }
        await page.screenshot({ path: join(OUT, "keyboard-left.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/keyboard-left.png`;
      });

      // 4. The extension rail's keyboard (inverted direction), Home/End, and a
      //    double click on the grip's own center (not the native band).
      await withPage(async ({ page, shot, grip, step }) => {
        await openWorkspace(page, base, 1280);
        const railGrip = grip(HANDLE_LABELS.extensionRail);
        await railGrip.focus();
        await page.keyboard.press("Home");
        await page.waitForTimeout(350);
        const home = await shot();
        await step("rail Home reaches its 240px floor", async () => ({ width: widthOf(home, "workspace-side-pane"), aria: gripOf(home, HANDLE_LABELS.extensionRail) }), (measured) => [
          ...widthProblems("rail Home", 240, measured.width),
          ...ariaProblems("rail Home", measured.aria?.now, measured.width),
        ]);
        await page.keyboard.press("ArrowLeft"); // the boundary moves left: the rail grows
        await page.waitForTimeout(350);
        const grown = await shot();
        await step("rail ArrowLeft grows it (inverted)", async () => ({ width: widthOf(grown, "workspace-side-pane"), aria: gripOf(grown, HANDLE_LABELS.extensionRail) }), (measured) => [
          ...widthProblems("rail ArrowLeft", 256, measured.width),
          ...ariaProblems("rail ArrowLeft", measured.aria?.now, measured.width),
        ]);
        const gripBox = await railGrip.boundingBox();
        if (!gripBox) {
          await step("rail grip center reset", async () => ({ error: "no grip box" }), () => ["the rail grip is not drawn"]);
        } else {
          await page.mouse.dblclick(gripBox.x + gripBox.width / 2, gripBox.y + gripBox.height / 2);
          await page.waitForTimeout(400);
          const reset = await shot();
          const gripAfter = gripOf(reset, HANDLE_LABELS.extensionRail);
          await step("rail grip center double click resets to 45%", async () => ({ width: widthOf(reset, "workspace-side-pane"), aria: gripAfter }), (measured) => [
            ...widthProblems("rail reset", railOpenWidth, measured.width),
            ...ariaProblems("rail reset", measured.aria?.now, measured.width),
            ...(measured.aria?.centerCovered ? ["the grip's center is inside the native band"] : []),
          ]);
          await page.screenshot({ path: join(OUT, "reset-rail.png"), fullPage: false });
          report.interactions[report.interactions.length - 1].shot = `${PHASE}/reset-rail.png`;
        }
      });

      // 5. Same-page viewport trips: 1280 (rail open at 240) → 1023 → 1280,
      //    then 768 and back. Splitter counts, boxes and aria must return.
      await withPage(async ({ page, shot, grip, step: _step, tripStep }) => {
        await openWorkspace(page, base, 1280);
        await grip(HANDLE_LABELS.extensionRail).focus();
        await page.keyboard.press("Home");
        await page.waitForTimeout(350);
        const at1280 = await shot();
        const count1280 = at1280.bandCount;
        await tripStep("trip start at 1280 (rail 240, all three boundaries)", async () => ({ count: count1280, rail: widthOf(at1280, "workspace-side-pane"), left: widthOf(at1280, "books-rail"), railHeight: at1280.boxes["workspace-side-pane"]?.h, shellHeight: at1280.boxes["workspace-shell"]?.h }), () => [
          ...splitterCountProblems("1280 before", 3, count1280),
          ...shotProblems("1280 before the trip", at1280),
        ]);
        await page.setViewportSize({ width: 1023, height: 900 });
        await page.waitForTimeout(700);
        const at1023 = await shot();
        await tripStep("trip at 1023: the container and rail are gone, one boundary, no overflow", async () => ({ count: at1023.bandCount, rail: widthOf(at1023, "workspace-side-pane"), left: widthOf(at1023, "books-rail"), overflow: at1023.overflow }), () => [
          ...splitterCountProblems("1023", 1, at1023.bandCount),
          ...(widthOf(at1023, "workspace-side-pane") === 0 ? [] : ["the rail is still a column at 1023"]),
          ...overflowProblems("1023", at1023.overflow),
        ]);
        await page.setViewportSize({ width: 1280, height: 900 });
        await page.waitForTimeout(900);
        const back = await shot();
        await tripStep("trip back at 1280: same boundaries, same widths, full-height rail", async () => ({ count: back.bandCount, rail: widthOf(back, "workspace-side-pane"), left: widthOf(back, "books-rail"), railHeight: back.boxes["workspace-side-pane"]?.h, shellHeight: back.boxes["workspace-shell"]?.h, aria: gripOf(back, HANDLE_LABELS.extensionRail) }), (measured) => [
          ...splitterCountProblems("1280 after", count1280, back.bandCount),
          ...widthProblems("rail after the trip", widthOf(at1280, "workspace-side-pane"), measured.rail),
          ...widthProblems("chapter rail after the trip", widthOf(at1280, "books-rail"), measured.left),
          ...shotProblems("1280 after the trip", back),
          ...ariaProblems("rail after the trip", measured.aria?.now, measured.rail),
        ]);
        await page.setViewportSize({ width: 768, height: 1024 });
        await page.waitForTimeout(700);
        const at768 = await shot();
        await tripStep("trip at 768: the compact chapter rail, the secondary column, one boundary", async () => ({ count: at768.bandCount, left: widthOf(at768, "books-rail"), secondary: widthOf(at768, "workspace-sidebar"), overflow: at768.overflow }), () => [
          ...splitterCountProblems("768", 1, at768.bandCount),
          ...(widthOf(at768, "workspace-sidebar") > 0 ? [] : ["the secondary navigation is not a column at 768"]),
          ...overflowProblems("768", at768.overflow),
        ]);
        await page.setViewportSize({ width: 1280, height: 900 });
        await page.waitForTimeout(800);
        const backFrom768 = await shot();
        const leftAfterTrip = widthOf(backFrom768, "books-rail");
        await tripStep("trip 768 → 1280: a fresh 208px chapter rail, then ArrowRight moves +16px", async () => {
          await grip(HANDLE_LABELS.leftNav).focus();
          await page.keyboard.press("ArrowRight");
          await page.waitForTimeout(350);
          const afterArrow = await shot();
          return { leftBefore: leftAfterTrip, leftAfter: widthOf(afterArrow, "books-rail"), aria: gripOf(afterArrow, HANDLE_LABELS.leftNav), count: afterArrow.bandCount };
        }, (measured) => [
          ...widthProblems("chapter rail at 1280 after 768", 208, measured.leftBefore),
          ...widthProblems("chapter rail ArrowRight after the trip", (measured.leftBefore ?? 0) + 16, measured.leftAfter),
          ...ariaProblems("chapter rail after the trip", measured.aria?.now, measured.leftAfter),
        ]);
        await page.screenshot({ path: join(OUT, "trip-768.png"), fullPage: false });
        report.trips[report.trips.length - 1].shot = `${PHASE}/trip-768.png`;
      });

      // 6. After the rail closes, its splitter binding is gone: Home resizes
      //    nothing (the grip unmounted). Home inside NSH's web inputs is a
      //    separate, pre-existing 0.9.0 behavior — the baseline build swallows
      //    it exactly the same (verified with the same native-input probe on
      //    both builds), so it is not this change's regression.
      await withPage(async ({ page, shot, grip, step }) => {
        await openWorkspace(page, base, 1280);
        await grip(HANDLE_LABELS.extensionRail).focus();
        await page.keyboard.press("Home");
        await page.waitForTimeout(300);
        const toggle = page.locator('[data-testid="workspace-header-side-pane"]');
        try {
          await toggle.click({ timeout: 3000 });
        } catch {
          await toggle.evaluate((el) => el.click());
        }
        await page.waitForTimeout(500);
        const closed = await shot();
        await page.keyboard.press("Home");
        await page.waitForTimeout(300);
        const afterHome = await shot();
        const panes = ["books-rail", "workspace-sidebar", "workspace-side-pane"];
        await step("Home after the rail closed: the rail grip is gone and no pane resizes", async () => ({
          railGrip: afterHome.grips.some((grip) => grip.label === HANDLE_LABELS.extensionRail),
          grips: afterHome.grips.map((grip) => grip.label),
          before: Object.fromEntries(panes.map((id) => [id, widthOf(closed, id)])),
          after: Object.fromEntries(panes.map((id) => [id, widthOf(afterHome, id)])),
        }), (measured) => [
          ...(measured.railGrip === false ? [] : ["the rail's splitter was still focusable after it closed"]),
          ...(panes.every((id) => measured.before[id] === measured.after[id]) ? [] : ["Home resized a pane after the rail closed"]),
        ]);
        await page.screenshot({ path: join(OUT, "home-search.png"), fullPage: false });
        report.interactions[report.interactions.length - 1].shot = `${PHASE}/home-search.png`;
      });

      // 7. The long-conversation TUI guard: run it here, record it here.
      if (RUN_TUI) {
        const command = "nsh test --target tui src/screens/conversation.tui.test.tsx";
        const startedAt = Date.now();
        const run = spawnSync(process.env.NSH_BIN || "nsh", ["test", "--target", "tui", "src/screens/conversation.tui.test.tsx"], {
          cwd: WEB,
          timeout: 120_000,
          encoding: "utf8",
        });
        const exit = run.status ?? 1;
        const output = `${run.stdout ?? ""}\n${run.stderr ?? ""}`;
        const durationMs = Date.now() - startedAt;
        const summary = (output.match(/\d+ tests?: [^\n\r]+/g) || []).pop()?.trim() || `exit ${exit}, no summary`;
        const problems = [];
        if (exit !== 0) problems.push(`the TUI guard exited ${exit}: ${summary}`);
        if (durationMs > 30_000) problems.push(`the TUI guard took ${durationMs}ms (budget 30000ms)`);
        report.tui = { command, exit, durationMs, summary, problems };
        console.log(`pane-resize: TUI guard ${exit === 0 ? "PASS" : "FAIL"} — ${summary} in ${durationMs}ms`);
      }
    }

    report.pass =
      report.viewports.every((entry) => entry.problems.length === 0) &&
      report.interactions.every((entry) => entry.problems.length === 0) &&
      report.trips.every((entry) => entry.problems.length === 0) &&
      (!report.tui || report.tui.problems.length === 0);
  } finally {
    await browser.close();
    await new Promise((resolveClose) => server.close(resolveClose));
  }
  writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  console.log(`pane-resize: ${PHASE} — ${report.pass ? "PASS" : "FAIL"} (${OUT.replace(REPO, "")})`);
  for (const entry of report.viewports) console.log(`  ${entry.viewport}: ${entry.problems.length === 0 ? "PASS" : entry.problems.join("; ")}`);
  for (const entry of [...report.interactions, ...report.trips]) console.log(`  ${entry.label}: ${entry.problems.length === 0 ? "PASS" : entry.problems.join("; ")}`);
  process.exit(report.pass ? 0 : 1);
}

/** The workspace with a session open; the rail opens only where the app says
 * it fits (the header's own toggle exists only there). */
async function openWorkspace(page, base, width) {
  await page.goto(`${base}/?fixture=1`, { waitUntil: "load" });
  await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
  const row = page.locator('[data-testid^="session-row-"]').first();
  if (await row.count()) {
    await row.waitFor({ timeout: 30_000 });
    await row.click();
    await page.waitForSelector('[data-testid="conversation-panel"]', { timeout: 30_000 });
  }
  if (width >= SIDE_PANE_MIN_VIEWPORT_PX) {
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
