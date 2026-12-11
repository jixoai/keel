#!/usr/bin/env node
// keel-ui-hygiene evidence — before/after screenshots of the four surfaces the
// sizing/icon change touched (issues #142/#143): 设置, 侧栏 (the workspace's
// session list), 任务看板 and the Provider 列表.
//
// The script serves a packaged build itself (a loopback port from the project's
// 13610–13799 range, chosen free, closed in the finally block — no daemon
// outlives the run), drives it with playwright-core + Chrome, and writes one
// PNG per surface and viewport plus report.json. Every shot is of the real
// fixture transport (`?fixture=1`); no shot is drawn from a mock.
//
// Usage (cwd-independent):
//   # 1. the baseline build (origin/main), then the change's build
//   cd web && nsh package --target web -o /tmp/keel-ui-hygiene/before
//   cd web && nsh package --target web -o /tmp/keel-ui-hygiene/after
//   # 2. capture both, into the change's evidence directory
//   E2E_DIST=/tmp/keel-ui-hygiene/before node scripts/ui-hygiene-evidence.mjs before
//   E2E_DIST=/tmp/keel-ui-hygiene/after  node scripts/ui-hygiene-evidence.mjs after
//
// Environment:
//   E2E_DIST      a packaged web build directory containing <app>/index.html
//                 (default web/dist/web/keel)
//   E2E_EVIDENCE  output directory (default the change's evidence/<phase>)
//   E2E_PORT      first loopback port to try (default 13740)
//   E2E_HEADLESS  "false" to watch the browser (default headless)
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join, resolve } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
/** `--compare` reads two captured phases; it captures nothing, so it must not
 * clean or write a phase's directory. */
const COMPARE = process.argv[2] === "--compare";
const SELF_TEST = process.argv[2] === "--self-test";
const PHASE = process.argv[2] === "before" ? "before" : "after";
const CHANGE = "keel-ui-sizing";
/** The change's evidence directory: the live change while it is open, its
 * archive entry once it is archived. */
const evidenceRoot = () => {
  const live = join(REPO, "openspec/changes", CHANGE);
  if (existsSync(live)) return join(live, "evidence");
  const archive = join(REPO, "openspec/changes/archive");
  const entry = existsSync(archive) ? readdirSync(archive).find((name) => name.endsWith(`-${CHANGE}`)) : undefined;
  return entry ? join(archive, entry, "evidence") : join(REPO, "openspec/changes", CHANGE, "evidence");
};
const OUT = COMPARE || SELF_TEST ? null : process.env.E2E_EVIDENCE || join(evidenceRoot(), PHASE);
if (OUT !== null) {
  mkdirSync(OUT, { recursive: true });
  for (const file of readdirSync(OUT)) if (file.endsWith(".png") || file.endsWith(".json")) rmSync(join(OUT, file), { force: true });
}

const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";
const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) return import(pathToFileURL(PLAYWRIGHT).href);
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

/** The `--compare` mode reads reports only: no build, no browser. */
const mode = COMPARE ? "compare" : SELF_TEST ? "self-test" : "capture";
const dist = () => {
  const argument = process.env.E2E_DIST || join(REPO, "web/dist/web/keel");
  // `nsh package -o DIR` writes DIR/<app>/index.html; a hand-made bundle may be
  // DIR/index.html. Resolve the one that holds an index.
  if (existsSync(join(argument, "index.html"))) return argument;
  const app = existsSync(argument)
    ? readdirSync(argument).find((name) => existsSync(join(argument, name, "index.html")))
    : undefined;
  if (!app) throw new Error(`no packaged build at ${argument}; run: cd web && nsh package --target web -o /tmp/keel-ui-hygiene/${PHASE}`);
  return join(argument, app);
};
const build = mode === "capture" ? dist() : "";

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

const pickPort = () => {
  for (let port = Number(process.env.E2E_PORT || 13740); port <= 13779; port++) {
    try {
      const probe = createServer();
      probe.listen(port, "127.0.0.1");
      probe.close();
      return port;
    } catch {
      /* in use; try the next one */
    }
  }
  throw new Error("no free loopback port in 13740..13779");
};

const serve = (port, root) =>
  new Promise((resolve, reject) => {
    const server = createServer((request, response) => {
      const parsed = new URL(request.url || "/", `http://127.0.0.1:${port}`);
      const path = decodeURIComponent(parsed.pathname);
      let file = join(root, path);
      if (path.endsWith("/")) file = join(file, "index.html");
      try {
        if (!statSync(file).isFile()) throw new Error("not a file");
      } catch {
        if (!path.includes(".")) file = join(root, "index.html");
        else {
          response.writeHead(404, { "Content-Type": "text/plain" });
          response.end("not found");
          return;
        }
      }
      response.writeHead(200, { "Content-Type": MIME[file.slice(file.lastIndexOf("."))] || "application/octet-stream", "Cache-Control": "no-store" });
      createReadStream(file).pipe(response);
    });
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => resolve(server));
  });

const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 390, height: 844 },
];

/** The measurements every surface records: its own root box and the boxes of
 * the controls the issue named (a 44px floor, one field height, the
 * switches/radios of the settings sections). */
const SURFACES = [
  {
    id: "settings",
    label: "设置 · 通用（Switch 行）",
    open: async (page) => {
      await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
      await page.waitForSelector('[data-testid="settings-page"]', { timeout: 30_000 });
      await page.click('[data-testid="settings-section-general"]');
      await page.waitForSelector('[data-testid="settings-general"]', { timeout: 30_000 });
      await page.waitForTimeout(500);
    },
    measure: ["settings-rail", "settings-content-card", "settings-content", "settings-general"],
    roles: "switch",
  },
  {
    id: "settings-appearance",
    label: "设置 · 外观（Radio 行）",
    open: async (page) => {
      await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
      await page.waitForSelector('[data-testid="settings-page"]', { timeout: 30_000 });
      await page.click('[data-testid="settings-section-appearance"]');
      await page.waitForSelector('[data-testid="settings-appearance"]', { timeout: 30_000 });
      await page.waitForTimeout(500);
    },
    measure: ["settings-rail", "settings-content-card", "settings-appearance"],
    roles: "radio",
  },
  {
    id: "providers",
    label: "设置 · 模型（Provider 列表）",
    open: async (page) => {
      await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
      await page.waitForSelector('[data-testid="settings-page"]', { timeout: 30_000 });
      await page.click('[data-testid="settings-section-models"]');
      await page.waitForSelector('[data-testid^="provider-card-"]', { timeout: 30_000 });
      const card = page.locator('[data-testid^="provider-card-"]').first();
      await card.scrollIntoViewIfNeeded();
      await page.waitForTimeout(500);
    },
    measure: ["settings-rail", "settings-content-card", "settings-content"],
  },
  {
    id: "conversation",
    label: "对话",
    open: async (page, width) => {
      await page.goto(`${base}/?fixture=1`, { waitUntil: "load" });
      await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
      const row = page.locator('[data-testid^="session-row-"]').first();
      await row.waitFor({ timeout: 30_000 });
      await row.click();
      await page.waitForSelector('[data-testid="conversation-panel"]', { timeout: 30_000 });
      await page.waitForTimeout(600);
    },
    measure: ["conversation-panel", "conversation-column", "composer-dock"],
    roles: "button",
  },
  {
    id: "sidebar",
    label: "侧栏",
    open: async (page, width) => {
      await page.goto(`${base}/?fixture=1`, { waitUntil: "load" });
      await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 30_000 });
      if (width > 767) await page.waitForSelector('[data-testid="session-list"]', { timeout: 30_000 });
      await page.waitForTimeout(500);
    },
    measure: ["session-list", "session-search", "session-source-filter"],
    roles: "button",
  },
  {
    id: "board",
    label: "任务看板",
    open: async (page) => {
      await page.goto(`${base}/board?fixture=1`, { waitUntil: "load" });
      await page.waitForSelector('[data-testid="board-page"]', { timeout: 30_000 });
      await page.waitForTimeout(600);
    },
    measure: ["board-page", "board-queue"],
    roles: "button",
  },
];

/** The boxes of the ids, as rounded rects (null when absent). */
const boxes = async (page, ids) =>
  page.evaluate((ids) => {
    const out = {};
    for (const id of ids) {
      const el = id ? document.querySelector(`[data-testid="${id}"]`) : null;
      if (!el) {
        out[id] = null;
        continue;
      }
      const r = el.getBoundingClientRect();
      out[id] = { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
    }
    return out;
  }, ids);

/** The boxes of the semantic controls a surface exists to exercise: every
 * `[role=switch]` (a settings toggle) or `[role=radio]` (an appearance choice),
 * with their names, so the evidence names what it measured. */
const roleBoxes = async (page, role) =>
  page.evaluate((role) => {
    const rows = [];
    let index = 0;
    for (const el of document.querySelectorAll(`[role="${role}"]`)) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) continue;
      const name = el.getAttribute("aria-label") || el.textContent?.trim().slice(0, 60) || "";
      rows.push({ index: index++, name, x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) });
    }
    return rows;
  }, role);

/** The press targets on the screen: every [role=button] box, so a phone shot
 * can assert no target fell under 44px. */
const targets = async (page) =>
  page.evaluate(() => {
    const rows = [];
    for (const el of document.querySelectorAll('[role="button"]')) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) continue;
      const label = el.getAttribute("aria-label") || el.textContent?.trim().slice(0, 40) || "";
      rows.push({ label, w: Math.round(r.width), h: Math.round(r.height) });
    }
    return rows;
  });

/** Horizontal overflow of the document. */
const overflow = async (page) =>
  page.evaluate(() => ({ inner: window.innerWidth, doc: document.documentElement.scrollWidth }));

/** `--compare`: read both phases' report.json and assert the change did not
 * regress layout or the touch floor. No browser is launched.
 *
 *   node scripts/ui-hygiene-evidence.mjs --compare --before <dir> --after <dir>
 *
 * Rules: every measured box stays within 2px of the baseline; no press target's
 * width or height shrinks (matched by label); no horizontal overflow grows.
 * Writes compare.json beside the after report. */
/** A report is evidence only if it recorded a passing phase: a JSON with no
 * viewports, or a viewport with no measurements, compares vacuously and must
 * not pass. */
export function validateReport(report, phase) {
  const problems = [];
  if (!report || typeof report !== "object") return [`${phase}: not a report`];
  if (report.pass !== true) problems.push(`${phase}: the phase did not pass (pass=${report.pass})`);
  if (!Array.isArray(report.viewports) || report.viewports.length === 0) {
    problems.push(`${phase}: no viewports captured`);
    return problems;
  }
  for (const entry of report.viewports) {
    if (!entry || typeof entry.viewport !== "string") {
      problems.push(`${phase}: a viewport has no id`);
      continue;
    }
    if (!entry.measurements || typeof entry.measurements !== "object" || Object.keys(entry.measurements).length === 0) {
      problems.push(`${phase} ${entry.viewport}: no measurements`);
    }
  }
  return problems;
}

/** The cross-phase comparison. Returns the problems; an empty list passes. */
function compareReports(before, after) {
  const problems = [];
  // The comparison covers the union: a viewport or a surface that existed in
  // one phase and vanished in the other is a regression, not a skip. Deleting
  // a whole surface or truncating viewports must fail.
  const viewports = [...new Set([...before.viewports.map((entry) => entry.viewport), ...after.viewports.map((entry) => entry.viewport)])];
  for (const viewport of viewports) {
    const base = before.viewports.find((candidate) => candidate.viewport === viewport);
    const entry = after.viewports.find((candidate) => candidate.viewport === viewport);
    if (!base) {
      problems.push(`${viewport}: no baseline capture (the after phase runs a viewport the baseline did not)`);
      continue;
    }
    if (!entry) {
      problems.push(`${viewport}: no after capture (the change dropped a viewport the baseline measured)`);
      continue;
    }
    const keys = [...new Set([...Object.keys(base.measurements), ...Object.keys(entry.measurements)])];
    for (const key of keys) {
      if (!(key in entry.measurements)) {
        problems.push(`${viewport} ${key}: surface missing after the change`);
        continue;
      }
      if (!(key in base.measurements)) {
        problems.push(`${viewport} ${key}: surface new in the after phase (unmeasured in the baseline)`);
        continue;
      }
    }
    for (const [key, boxes] of Object.entries(entry.measurements)) {
      if (key.endsWith("-targets") || key.endsWith("-overflow") || key.endsWith("-switch") || key.endsWith("-radio")) continue;
      const old = base.measurements[key] ?? {};
      // A box the baseline measures and the change no longer renders is a
      // regression, not a skip: the reviewer's point.
      for (const [id, was] of Object.entries(old)) {
        const box = boxes?.[id];
        if (!box) {
          problems.push(`${entry.viewport} ${key}/${id}: missing after the change (was ${was.w}×${was.h} at ${was.x},${was.y})`);
          continue;
        }
        if (Math.abs(box.x - was.x) > 2 || Math.abs(box.y - was.y) > 2) {
          problems.push(`${entry.viewport} ${key}/${id}: moved ${was.x},${was.y} → ${box.x},${box.y}`);
        }
        if (Math.abs(box.w - was.w) > 2 || Math.abs(box.h - was.h) > 2) {
          problems.push(`${entry.viewport} ${key}/${id}: ${was.w}×${was.h} → ${box.w}×${box.h}`);
        }
      }
    }
    // Semantic rows (switch/radio) are matched by name and must not shrink or
    // move; a row that disappears is a regression.
    for (const role of ["switch", "radio"]) {
      const key = keys.find((name) => name.endsWith(`-${role}`));
      if (!key) continue;
      const was = base.measurements[key] ?? [];
      for (const row of entry.measurements[key] ?? []) {
        const old = was.find((candidate) => candidate.index === row.index && candidate.name === row.name);
        if (!old) {
          problems.push(`${entry.viewport} ${key} #${row.index} ${row.name}: new ${role} row (unmeasured in the baseline)`);
          continue;
        }
        if (row.w < old.w - 1 || row.h < old.h - 1) problems.push(`${entry.viewport} ${key} #${row.index} ${row.name}: ${old.w}×${old.h} → ${row.w}×${row.h}`);
        if (Math.abs(row.x - old.x) > 2 || Math.abs(row.y - old.y) > 2) problems.push(`${entry.viewport} ${key} #${row.index} ${row.name}: moved ${old.x},${old.y} → ${row.x},${row.y}`);
      }
      for (const old of was) {
        if (!(entry.measurements[key] ?? []).some((row) => row.index === old.index && row.name === old.name)) {
          problems.push(`${entry.viewport} ${key} #${old.index} ${old.name}: missing after the change`);
        }
      }
    }
    for (const [key, bars] of Object.entries(entry.measurements)) {
      if (!key.endsWith("-targets")) continue;
      const was = base.measurements[key] ?? [];
      for (const bar of bars ?? []) {
        const old = was.find((candidate) => candidate.label === bar.label && candidate.w === bar.w && candidate.h === bar.h)
          ?? was.find((candidate) => candidate.label === bar.label);
        if (!old) continue;
        if (bar.w < old.w - 1 || bar.h < old.h - 1) {
          problems.push(`${entry.viewport} ${key} ${bar.label}: ${old.w}×${old.h} → ${bar.w}×${bar.h}`);
        }
      }
    }
    for (const [key, value] of Object.entries(entry.measurements)) {
      if (!key.endsWith("-overflow")) continue;
      const baseOverflow = base.measurements[key];
      if (baseOverflow && value.doc > baseOverflow.doc) {
        problems.push(`${entry.viewport} ${key}: horizontal overflow grew (${baseOverflow.doc} → ${value.doc})`);
      }
    }
  }
  return problems;
}

/** `--compare`: read both phases' report.json and assert the change did not
 * regress layout or the touch floor. No browser is launched.
 *
 *   node scripts/ui-hygiene-evidence.mjs --compare --before <dir> --after <dir>
 *
 * Rules: both reports are valid and passed; every measured box stays within
 * 2px in x/y/w/h; no press target shrinks; no Switch/Radio row moves, shrinks
 * or disappears; no horizontal overflow grows; a viewport or surface present in
 * one phase and absent in the other fails. Writes compare.json beside the
 * after report. */
if (process.argv[2] === "--compare") {
  const arg = (name, fallback) => {
    const index = process.argv.indexOf(name);
    return index > 0 && process.argv[index + 1] ? resolve(process.argv[index + 1]) : fallback;
  };
  const root = evidenceRoot();
  const BEFORE = arg("--before", join(root, "before"));
  const AFTER = arg("--after", join(root, "after"));
  const read = (dir) => {
    const file = join(dir, "report.json");
    if (!existsSync(file)) throw new Error(`no report.json at ${file}; run the capture first`);
    return JSON.parse(readFileSync(file, "utf8"));
  };
  const before = read(BEFORE);
  const after = read(AFTER);
  const problems = [...validateReport(before, "before"), ...validateReport(after, "after"), ...compareReports(before, after)];
  // Provenance: an artifact ties to the commit it was built from. A build made
  // from a different revision than the other phase is reported (not failed —
  // comparing a branch against main is the normal case), and an unknown
  // revision is recorded so a reviewer can see the tie.
  const provenance = { before: { revision: before.revision ?? "unknown", dist: before.dist }, after: { revision: after.revision ?? "unknown", dist: after.dist } };
  writeFileSync(join(AFTER, "compare.json"), `${JSON.stringify({ before: BEFORE, after: AFTER, provenance, problems, pass: problems.length === 0 }, null, 2)}\n`);
  for (const problem of problems) console.error(`REGRESSION ${problem}`);
  console.log(
    problems.length === 0
      ? "ui-hygiene: compare PASS — no box moved past 2px, no press target shrank, no overflow grew"
      : `ui-hygiene: compare FAIL — ${problems.length} regression(s)`,
  );
  process.exit(problems.length === 0 ? 0 : 1);
}

/** `--self-test`: the negative controls for report validity, without a
 * browser or a build. */
if (process.argv[2] === "--self-test") {
  const valid = {
    pass: true,
    viewports: [{ viewport: "1280x900", measurements: { settings: { "settings-rail": { x: 0, y: 0, w: 10, h: 10 } } } }],
  };
  const checks = [
    ["a valid pair passes", validateReport(valid, "before").length + validateReport(valid, "after").length + compareReports(valid, valid).length === 0],
    ["empty viewports + pass:false fails", validateReport({ pass: false, viewports: [] }, "after").length > 0],
    ["a viewport with empty measurements fails", validateReport({ pass: true, viewports: [{ viewport: "1280x900", measurements: {} }] }, "after").length > 0],
    ["a missing viewport fails", compareReports(valid, { pass: true, viewports: [] }).some((problem) => problem.includes("no after capture")) || validateReport({ pass: true, viewports: [] }, "after").length > 0],
  ];
  const failed = checks.filter(([, ok]) => !ok);
  if (failed.length > 0) {
    console.error("ui-hygiene: self-test FAIL");
    for (const [label] of failed) console.error(`  ${label}`);
    process.exit(1);
  }
  console.log("ui-hygiene: self-test PASS — invalid/empty reports cannot compare; a valid pair passes");
  process.exit(0);
}


const playwright = await loadPlaywright();
const { chromium } = playwright;
const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });

const report = {
  change: CHANGE,
  issue: [142, 143],
  phase: PHASE,
  generatedAt: new Date().toISOString(),
  dist: build,
  /** The commit the packaged build was made from (passed by the caller so an
   * artifact ties to a revision, not just a temp directory). */
  revision: process.env.E2E_REVISION || "unknown",
  viewports: [],
  pass: false,
};

let base = "";
const port = pickPort();
const server = await serve(port, build);
base = `http://127.0.0.1:${port}`;

try {
  for (const viewport of VIEWPORTS) {
    const context = await browser.newContext({ viewport, deviceScaleFactor: 2 });
    const page = await context.newPage();
    const failures = [];
    const entry = { viewport: `${viewport.width}x${viewport.height}`, failures, shots: [], measurements: {} };
    report.viewports.push(entry);
    const fail = (label, detail) => {
      failures.push({ label, detail });
      console.error(`FAIL ${entry.viewport} ${label}${detail ? `: ${JSON.stringify(detail)}` : ""}`);
    };
    page.on("pageerror", (error) => fail("page error", error.message));
    page.on("console", (message) => {
      if (message.type() === "error" && !message.text().includes("favicon")) fail("console error", message.text().slice(0, 200));
    });

    try {
      for (const surface of SURFACES) {
        await surface.open(page, viewport.width);
        const found = await boxes(page, surface.measure);
        entry.measurements[surface.id] = found;
        for (const id of surface.measure) {
          if (!found[id]) fail(`${surface.id}: root ${id} is present`);
        }
        if (surface.roles) {
          const roles = await roleBoxes(page, surface.roles);
          entry.measurements[`${surface.id}-${surface.roles}`] = roles;
        }
        const bars = await targets(page);
        entry.measurements[`${surface.id}-targets`] = bars;
        // The phone's sub-44 targets are recorded here and compared across
        // phases by --compare: a target that shrinks is a regression even when
        // the baseline carried it too (the issue requires 44px preserved, not
        // newly invented).
        const over = await overflow(page);
        entry.measurements[`${surface.id}-overflow`] = over;
        if (over.doc > over.inner) fail(`${surface.id}: no horizontal overflow`, over);
        const file = `${surface.id}-${entry.viewport}.png`;
        await page.screenshot({ path: join(OUT, file), fullPage: false });
        entry.shots.push(file);
        // The full page too, so a review can see what sits below the fold.
        await page.screenshot({ path: join(OUT, `${surface.id}-${entry.viewport}-full.png`), fullPage: true });
        entry.shots.push(`${surface.id}-${entry.viewport}-full.png`);
      }
    } finally {
      await context.close();
    }
  }
  report.pass = report.viewports.every((entry) => entry.failures.length === 0);
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
}

writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
console.log(`ui-hygiene: ${PHASE} — ${report.pass ? "PASS" : "FAIL"} (${OUT.replace(REPO, "")})`);
for (const entry of report.viewports) {
  console.log(`  ${entry.viewport}: ${entry.shots.length} shots`);
  for (const failure of entry.failures) console.log(`    FAIL ${failure.label}${failure.detail ? ` ${JSON.stringify(failure.detail)}` : ""}`);
}
process.exit(report.pass ? 0 : 1);
