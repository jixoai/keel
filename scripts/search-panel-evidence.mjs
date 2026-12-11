#!/usr/bin/env node
// keel-search-panel evidence — issue #186 (feedback #178 item 3), the command
// palette's layout and styling. Script generated, never hand written.
//
// Two packaged builds are photographed at the named widths (1440 / 1024 / 768
// / 390), plus the screenshot's own 587x244 window shape: the baseline
// (`before`, origin/main + the evidence-only long-title fixture) and the change
// (`after`). The after build is driven for real and the report is written from
// the measurements:
//
//   · the card is inside the viewport and the document never scrolls sideways;
//   · the search field is inside the card, holds the focus and clears the touch
//     floor (44px at 390, 32px elsewhere);
//   · every row's box and its one-line text box agree: no wrap, no text above
//     or below its row, no row starting before its predecessor ends (the
//     screenshot's stacked titles);
//   · exactly one highlighted row; ArrowDown/ArrowUp move the wash while the
//     field keeps the focus;
//   · the no-match query shows the kit's empty state; Escape clears the query
//     and the next Escape closes the palette.
//
// Usage (cwd-independent):
//   # 1. baseline: origin/main + the fixture-only patch (the long-title sample)
//   cd web && nsh package --target web -o /tmp/keel-search-panel/before
//   # 2. the change's build
//   cd web && nsh package --target web -o /tmp/keel-search-panel/after
//   # 3. capture both, then render the report
//   E2E_DIST=/tmp/keel-search-panel/before E2E_REVISION=<sha> node scripts/search-panel-evidence.mjs before
//   E2E_DIST=/tmp/keel-search-panel/after  E2E_REVISION=<sha> node scripts/search-panel-evidence.mjs after
//   node scripts/search-panel-evidence.mjs --report
//
// Environment:
//   E2E_DIST       a packaged web build directory containing <app>/index.html
//   E2E_EVIDENCE   the change's evidence directory
//   E2E_PORT       first loopback port to try (default 13772)
//   E2E_HEADLESS   "false" to watch the browser (default headless)
//   E2E_REVISION   the commit the build came from (recorded next to the head)
//   CHROME_PATH    the Chrome binary
//   PLAYWRIGHT_CORE a playwright-core module path (default: resolved locally)
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { execSync } from "node:child_process";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const CHANGE = "keel-search-panel";
const MODE = process.argv[2] === "--report" ? "report" : process.argv[2] === "--self-test" ? "self-test" : process.argv[2] === "before" ? "before" : "after";
const PHASE = MODE === "before" ? "before" : "after";
const EVIDENCE = process.env.E2E_EVIDENCE || join(REPO, "openspec/changes", CHANGE, "evidence");
const OUT = join(EVIDENCE, PHASE);
const VIEWPORTS = [
  { width: 1440, height: 900 },
  { width: 1024, height: 900 },
  { width: 768, height: 1024 },
  { width: 390, height: 844 },
];
/** The #178 screenshot is 880x366 at a 1.5 device pixel ratio: a 587x244 CSS
 * window. The four named widths are the gates; this one is the witness. */
const WITNESS = { width: 587, height: 244 };
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";
const QUERY = "发";
const NO_MATCH = "zzzz";
/** `mod` in the app: Command on Apple platforms, Control elsewhere. */
const MOD_KEY = process.platform === "darwin" ? "Meta" : "Control";
/** The app's phone band: below 768 a row and the search field take 44. */
const COMPACT_MAX_PX = 767;
const SEARCH_PHONE_PX = 44;
const SEARCH_POINTER_PX = 32;
const ROW_PHONE_PX = 44;
const ROW_POINTER_PX = 32;
const MAX_LINE_PX = 22;

const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) return import(pathToFileURL(PLAYWRIGHT).href);
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};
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
  for (let port = Number(process.env.E2E_PORT || 13772); port <= 13789; port++) {
    try {
      const probe = createServer();
      probe.listen(port, "127.0.0.1");
      probe.close();
      return port;
    } catch {
      /* in use; try the next one */
    }
  }
  throw new Error("no free loopback port in 13772..13789");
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
        response.writeHead(404).end("not found");
        return;
      }
      const type = MIME[file.slice(file.lastIndexOf("."))] || "application/octet-stream";
      response.writeHead(200, { "content-type": type });
      createReadStream(file).pipe(response);
    });
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => resolve(server));
  });

// ---- assertions (pure, self-tested) ---------------------------------------

const inside = (label, box, parent, tolerance = 1) => {
  if (!box || !parent) return [`${label}: no box`];
  const problems = [];
  if (box.x < parent.x - tolerance) problems.push(`${label}: left ${box.x} < ${parent.x}`);
  if (box.y < parent.y - tolerance) problems.push(`${label}: top ${box.y} < ${parent.y}`);
  if (box.x + box.w > parent.x + parent.w + tolerance) problems.push(`${label}: right ${box.x + box.w} > ${parent.x + parent.w}`);
  if (box.y + box.h > parent.y + parent.h + tolerance) problems.push(`${label}: bottom ${box.y + box.h} > ${parent.y + parent.h}`);
  return problems;
};

/** The card must be wholly inside the viewport. */
export function panelProblems(card, viewport) {
  if (!card) return ["no palette card"];
  const problems = [];
  if (card.w <= 0 || card.h <= 0) problems.push("the palette card has no area");
  for (const message of inside("palette card", card, { x: 0, y: 0, w: viewport.width, h: viewport.height })) {
    problems.push(message);
  }
  return problems;
}

/** No horizontal overflow of the document. */
export function overflowProblems(measurement) {
  if (!measurement || typeof measurement.inner !== "number" || typeof measurement.doc !== "number") {
    return ["no overflow measurement"];
  }
  return measurement.doc > measurement.inner ? [`document ${measurement.doc} > viewport ${measurement.inner}`] : [];
}

/** The search field clears its width's floor. */
export function searchHeightProblems(width, height) {
  const floor = width <= COMPACT_MAX_PX ? SEARCH_PHONE_PX : SEARCH_POINTER_PX;
  if (typeof height !== "number") return ["no search field height"];
  return height < floor ? [`search field ${height} < ${floor} at ${width}`] : [];
}

/** Every row clears its width's floor. */
export function rowHeightProblems(width, rows) {
  const floor = width <= COMPACT_MAX_PX ? ROW_PHONE_PX : ROW_POINTER_PX;
  const problems = [];
  rows.forEach((row, index) => {
    if (typeof row.h !== "number") problems.push(`row ${index}: no height`);
    else if (row.h < floor) problems.push(`row ${index}: ${row.h} < ${floor} at ${width}`);
  });
  return problems;
}

/** Rows stack: a row never starts before its predecessor ends. */
export function overlapProblems(rows) {
  const problems = [];
  const ordered = [...rows].sort((a, b) => a.y - b.y);
  for (let index = 1; index < ordered.length; index += 1) {
    const previous = ordered[index - 1];
    const current = ordered[index];
    if (current.y < previous.y + previous.h - 1) {
      problems.push(`row ${index} starts at ${current.y} before row ${index - 1} ends at ${previous.y + previous.h}`);
    }
  }
  return problems;
}

/** A row's text is one line inside its own box. */
export function textProblems(rows) {
  const problems = [];
  rows.forEach((row, index) => {
    if (!row.text) {
      problems.push(`row ${index}: no text box`);
      return;
    }
    if (row.text.h > MAX_LINE_PX) problems.push(`row ${index}: text ${row.text.h}px > one line`);
    if (row.text.y < row.y - 1) problems.push(`row ${index}: text above its row`);
    if (row.text.y + row.text.h > row.y + row.h + 1) problems.push(`row ${index}: text below its row`);
  });
  return problems;
}

/** Exactly one row carries the highlight wash. */
export function highlightProblems(rows) {
  const highlighted = rows.filter((row) => row.highlighted === true);
  if (highlighted.length === 0) return ["no highlighted row"];
  if (highlighted.length > 1) return [`${highlighted.length} highlighted rows`];
  return [];
}

/** Every gate a viewport must clear. `before` records the failures; `after`
 * fails on any of them. */
export function viewportProblems(width, seen) {
  return [
    ...panelProblems(seen.card, { width, height: seen.height }),
    ...overflowProblems(seen.overflow),
    ...inside("search field", seen.input, seen.card),
    ...searchHeightProblems(width, seen.input?.h),
    ...rowHeightProblems(width, seen.rows),
    ...overlapProblems(seen.rows),
    ...textProblems(seen.rows),
    ...highlightProblems(seen.rows),
    ...(seen.focused ? [] : ["the search field does not hold the focus"]),
  ];
}

const STATES = ["idle", "typing", "results", "empty", "focus", "arrows", "escape"];

const coverageOf = (viewports) => {
  const cells = [];
  for (const viewport of viewports) {
    for (const state of STATES) {
      const covered = viewport.driven.includes(state);
      cells.push({ width: viewport.width, state, covered });
    }
  }
  const uncovered = cells.filter((cell) => !cell.covered);
  return { cells, uncovered, pass: uncovered.length === 0 };
};

// ---- capture ---------------------------------------------------------------

const dist = () => {
  const argument = process.env.E2E_DIST || join(REPO, "web/dist/web/keel");
  if (existsSync(join(argument, "index.html"))) return argument;
  const app = existsSync(argument)
    ? readdirSync(argument).find((name) => existsSync(join(argument, name, "index.html")))
    : undefined;
  if (!app) throw new Error(`no packaged build at ${argument}; run: cd web && nsh package --target web -o <dir>`);
  return join(argument, app);
};

/** One viewport's measured state: boxes in page coordinates. */
const measure = (page) =>
  page.evaluate(
    ({ compactMax, maxLine }) => {
      const box = (el) => {
        if (!el) return null;
        const r = el.getBoundingClientRect();
        return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
      };
      const card = document.querySelector('[data-testid="command-palette-card"]');
      const input = document.querySelector('[aria-label="搜索命令"]');
      const rows = [...document.querySelectorAll('[role="option"]')].map((option) => {
        const row = option.querySelector('[data-testid^="command-row-"]') || option.firstElementChild || option;
        const text = option.querySelector("span");
        // The wash may sit on the kit's row (after) or on a deeper wrapper
        // (the untouched baseline): either way a non-transparent pane is the
        // highlight.
        const panes = [row, ...option.querySelectorAll("div")];
        const highlight = panes.some((pane) => {
          const style = getComputedStyle(pane);
          return style.backgroundImage !== "none" || style.backgroundColor !== "rgba(0, 0, 0, 0)";
        });
        return {
          box: box(option),
          x: Math.round(option.getBoundingClientRect().x),
          y: Math.round(option.getBoundingClientRect().y),
          w: Math.round(option.getBoundingClientRect().width),
          h: Math.round(option.getBoundingClientRect().height),
          text: box(text),
          highlighted: highlight,
          label: option.getAttribute("aria-label") || "",
        };
      });
      // The empty slot's test id exists after this change; the baseline's same
      // state is found by its text, so both phases are measured, not assumed.
      const empty =
        Boolean(document.querySelector('[data-testid="command-palette-empty"]')) ||
        [...document.querySelectorAll('[data-testid="command-palette"] *')].some(
          (el) => el.children.length === 0 && el.textContent?.trim() === "没有匹配的命令",
        );
      const emptyBox = box(document.querySelector('[data-testid="command-palette-empty"]'));
      return {
        card: box(card),
        input: box(input),
        focused: document.activeElement === input,
        value: input?.value ?? null,
        rows: rows.map(({ box, ...row }) => row),
        empty: Boolean(empty),
        emptyBox,
        overflow: { inner: window.innerWidth, doc: document.documentElement.scrollWidth },
        compact: window.innerWidth <= compactMax,
        maxLine,
      };
    },
    { compactMax: COMPACT_MAX_PX, maxLine: MAX_LINE_PX },
  );

const waitForPalette = async (page) => {
  await page.waitForSelector('[data-testid="command-palette-card"]', { timeout: 15_000 });
  await page.waitForTimeout(500);
};

const waitForSettled = async (page) => {
  // The modal's exit is 350ms; wait past it before asking whether it is gone.
  await page.waitForTimeout(500);
};

const run = async () => {
  const startedDirty = treeDirty();
  const distDir = dist();
  mkdirSync(OUT, { recursive: true });
  for (const file of readdirSync(OUT)) if (file.endsWith(".png") || file.endsWith(".json")) rmSync(join(OUT, file), { force: true });
  const playwright = await loadPlaywright();
  const { chromium } = playwright;
  const port = pickPort();
  const server = await serve(port, distDir);
  const base = `http://127.0.0.1:${port}`;
  const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });
  const report = {
    change: CHANGE,
    issue: 186,
    phase: PHASE,
    generatedAt: new Date().toISOString(),
    dist: distDir,
    revision: process.env.E2E_REVISION || headSha(),
    head: headSha(),
    dirty: startedDirty,
    viewports: [],
    witness: null,
    coverage: null,
    pass: false,
  };
  try {
    const capture = async (viewport, witness = false) => {
      const page = await browser.newPage({ viewport });
      const problems = [];
      const driven = [];
      const shots = {};
      try {
        await page.goto(`${base}/?fixture=1&longTitles=1`, { waitUntil: "load" });
        await page.waitForSelector('[data-testid="workspace-shell"]', { timeout: 20_000 });
        await page.waitForTimeout(3_500);
        await page.keyboard.press(`${MOD_KEY}+k`);
        await waitForPalette(page);
        const idle = await measure(page);
        driven.push("idle", "focus");
        problems.push(...(idle.focused ? [] : [`${viewport.width}: the idle search field does not hold the focus`]));
        if (!witness) {
          shots.idle = `idle-${viewport.width}x${viewport.height}.png`;
          await page.screenshot({ path: join(OUT, shots.idle) });
        }

        await page.keyboard.type(QUERY);
        await page.waitForTimeout(400);
        const results = await measure(page);
        driven.push("typing", "results");
        problems.push(...viewportProblems(viewport.width, { ...results, height: viewport.height }));
        shots.results = `results-${viewport.width}x${viewport.height}.png`;
        await page.screenshot({ path: join(OUT, shots.results) });

        const first = results.rows.findIndex((row) => row.highlighted);
        await page.keyboard.press("ArrowDown");
        await page.waitForTimeout(250);
        const down = await measure(page);
        const downIndex = down.rows.findIndex((row) => row.highlighted);
        if (!(downIndex === first + 1 && down.focused)) {
          problems.push(`${viewport.width}: ArrowDown did not move the highlight (${first} -> ${downIndex}), focused=${down.focused}`);
        }
        await page.keyboard.press("ArrowUp");
        await page.waitForTimeout(250);
        const up = await measure(page);
        const upIndex = up.rows.findIndex((row) => row.highlighted);
        if (upIndex !== first) problems.push(`${viewport.width}: ArrowUp did not return the highlight (${downIndex} -> ${upIndex})`);
        driven.push("arrows");

        // A no-match query: clear the field with the first Escape, then type.
        await page.keyboard.press("Escape");
        await page.waitForTimeout(250);
        await page.keyboard.type(NO_MATCH);
        await page.waitForTimeout(400);
        const empty = await measure(page);
        if (!empty.empty) problems.push(`${viewport.width}: no empty state for a no-match query`);
        if (!empty.focused) problems.push(`${viewport.width}: the empty state lost the search field's focus`);
        if (empty.card) {
          for (const message of panelProblems(empty.card, viewport)) problems.push(`${viewport.width} empty: ${message}`);
        }
        driven.push("empty");
        if (!witness) {
          shots.empty = `empty-${viewport.width}x${viewport.height}.png`;
          await page.screenshot({ path: join(OUT, shots.empty) });
        }

        // Escape: the first press clears the query, the second closes.
        await page.keyboard.press("Escape");
        await page.waitForTimeout(400);
        const cleared = await measure(page);
        if (cleared.value !== "" || cleared.empty || !cleared.focused) {
          problems.push(`${viewport.width}: Escape did not clear the query (value=${JSON.stringify(cleared.value)}, focused=${cleared.focused})`);
        }
        await page.keyboard.press("Escape");
        await waitForSettled(page);
        const closed = await page.evaluate(() => !document.querySelector('[data-testid="command-palette-card"]'));
        if (!closed) problems.push(`${viewport.width}: the second Escape did not close the palette`);
        driven.push("escape");

        const entry = {
          width: viewport.width,
          height: viewport.height,
          problems,
          driven,
          shots,
          idle,
          results,
          down,
          up,
          empty,
          cleared,
          pass: problems.length === 0,
        };
        return entry;
      } finally {
        await page.close();
      }
    };

    for (const viewport of VIEWPORTS) {
      report.viewports.push(await capture(viewport));
    }
    report.witness = await capture(WITNESS, true);
    report.coverage = coverageOf(report.viewports);
    report.pass = report.viewports.every((viewport) => viewport.pass) && report.coverage.pass;
    if (MODE === "after" && !report.pass) {
      console.error(JSON.stringify(report.viewports.map((v) => ({ width: v.width, problems: v.problems })), null, 2));
      console.error(JSON.stringify(report.coverage.uncovered, null, 2));
      throw new Error(`${report.viewports.reduce((sum, v) => sum + v.problems.length, 0)} gate(s) failed; see ${join(OUT, "report.json")}`);
    }
    writeFileSync(join(OUT, "report.json"), JSON.stringify(report, null, 2));
    const summary = report.viewports.map((v) => `${v.width}: ${v.pass ? "pass" : `${v.problems.length} problem(s)`}`).join(" · ");
    console.log(`${PHASE}: ${summary}${report.pass ? " · PASS" : ""} · witness ${report.witness?.pass ? "pass" : `${report.witness?.problems.length} problem(s)`}`);
  } finally {
    await browser.close();
    await new Promise((resolve) => server.close(resolve));
  }
};

// ---- report ----------------------------------------------------------------

const escapeHtml = (value) =>
  String(value).replace(/[&<>"']/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[char]);

const readPhase = (phase) => {
  const file = join(EVIDENCE, phase, "report.json");
  return existsSync(file) ? JSON.parse(readFileSync(file, "utf8")) : null;
};

const renderReport = () => {
  const before = readPhase("before");
  const after = readPhase("after");
  if (!after) throw new Error(`no after report at ${join(EVIDENCE, "after", "report.json")}; capture it first`);
  const viewportTable = (report) => {
    if (!report) return "<p>not captured</p>";
    return `<table><thead><tr><th>viewport</th><th>gates</th><th>problems</th></tr></thead><tbody>${report.viewports
      .map(
        (viewport) =>
          `<tr class="${viewport.pass ? "pass" : "fail"}"><td>${viewport.width}×${viewport.height}</td><td>${viewport.pass ? "PASS" : "FAIL"}</td><td>${viewport.problems.length ? escapeHtml(viewport.problems.join("\n")) : "—"}</td></tr>`,
      )
      .join("")}${report.witness ? `<tr class="${report.witness.pass ? "pass" : "fail"}"><td>${report.witness.width}×${report.witness.height} (witness)</td><td>${report.witness.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(report.witness.problems.join("\n")) || "—"}</td></tr>` : ""}</tbody></table>`;
  };
  const coverageTable = (report) => {
    if (!report?.coverage) return "<p>not captured</p>";
    return `<table><thead><tr><th>state</th>${report.viewports.map((v) => `<th>${v.width}</th>`).join("")}</tr></thead><tbody>${STATES.map((state) => `<tr><td>${state}</td>${report.viewports.map((v) => `<td class="${v.driven.includes(state) ? "pass" : "fail"}">${v.driven.includes(state) ? "covered" : "UNCOVERED"}</td>`).join("")}</tr>`).join("")}</tbody></table>`;
  };
  const shots = (report, phase) => {
    if (!report) return "<p>not captured</p>";
    return report.viewports
      .map((viewport) => {
        const items = ["results", "empty", "idle"]
          .map((kind) => {
            const file = viewport.shots?.[kind];
            return file ? `<figure><img src="${phase}/${escapeHtml(file)}" alt="${phase} ${viewport.width} ${kind}"><figcaption>${phase} · ${viewport.width}×${viewport.height} · ${kind}</figcaption></figure>` : "";
          })
          .join("");
        return `<div class="row"><h3>${viewport.width}×${viewport.height}</h3>${items}</div>`;
      })
      .join("");
  };
  const beforePass = before?.pass === true;
  const afterPass = after.pass === true;
  const html = `<!doctype html>
<html lang="zh">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-search-panel evidence · #186</title>
<style>
  :root { color-scheme: dark; --bg: #111214; --panel: #1b1d21; --line: #30343a; --text: #e8e9ea; --muted: #9aa0a6; --ok: #2e7d32; --bad: #b3261e; }
  body { margin: 0; padding: 32px; background: var(--bg); color: var(--text); font: 14px/1.5 -apple-system, "SF Pro Text", "PingFang SC", sans-serif; }
  h1, h2, h3 { font-weight: 600; } code { background: #262a2f; padding: 1px 5px; border-radius: 4px; }
  section { margin: 0 0 32px; padding: 20px; background: var(--panel); border: 1px solid var(--line); border-radius: 12px; }
  table { border-collapse: collapse; width: 100%; margin: 8px 0 16px; }
  th, td { border: 1px solid var(--line); padding: 6px 8px; text-align: left; vertical-align: top; white-space: pre-wrap; }
  th { color: var(--muted); font-weight: 500; }
  tr.pass td:first-child, td.pass { color: #8dd18f; } tr.fail td:first-child, td.fail { color: #ff8f88; }
  .row { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 12px; align-items: start; }
  figure { margin: 0; } img { width: 100%; border: 1px solid var(--line); border-radius: 8px; display: block; }
  figcaption { color: var(--muted); font-size: 12px; margin-top: 4px; }
  .badge { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 12px; }
  .badge.ok { background: #123d18; color: #8dd18f; } .badge.bad { background: #431713; color: #ff8f88; }
</style>
</head>
<body>
<h1>keel-search-panel · issue #186 (feedback #178 item 3)</h1>
<section>
  <p>Surface: the global command palette (Mod+K). The screenshot's stacked titles are 60-rune session titles wrapping inside fixed 28px rows; this change makes every row one line, gives the search bar one surface, clears the card's top inset, and takes the 44px touch floor at 390.</p>
  <p>Head: <code>${escapeHtml(after.head)}</code> · build revision: <code>${escapeHtml(after.revision)}</code> · captured: ${escapeHtml(after.generatedAt)} · dirty: ${after.dirty} · before: ${before ? `<code>${escapeHtml(before.revision)}</code> ${beforePass ? '<span class="badge ok">PASS</span>' : '<span class="badge bad">expected failures</span>'}` : "not captured"} · after: <span class="badge ${afterPass ? "ok" : "bad"}">${afterPass ? "PASS" : "FAIL"}</span></p>
  <p>UNCOVERED: <strong>${after.coverage?.uncovered?.length ?? "?"}</strong> · gates: panel bounds, document overflow, search field inside the card and 44/32px, row height 32/44px, row overlap, one-line text inside its row, one highlighted row, focus, arrows, empty state, Escape's two stages.</p>
</section>
<section><h2>Gates — before</h2>${viewportTable(before)}</section>
<section><h2>Gates — after</h2>${viewportTable(after)}</section>
<section><h2>Coverage — after</h2>${coverageTable(after)}</section>
<section><h2>State screenshots</h2><h3>before</h3>${shots(before, "before")}<h3>after</h3>${shots(after, "after")}</section>
</body>
</html>`;
  writeFileSync(join(EVIDENCE, "index.html"), html);
  console.log(`report: ${join(EVIDENCE, "index.html")} (after ${afterPass ? "PASS" : "FAIL"}, UNCOVERED ${after.coverage?.uncovered?.length ?? "?"})`);
};

// ---- self-test -------------------------------------------------------------

const selfTest = () => {
  const card = { x: 100, y: 100, w: 560, h: 300 };
  const rows = [
    { x: 101, y: 160, w: 558, h: 32, text: { x: 107, y: 166, w: 500, h: 19 }, highlighted: true },
    { x: 101, y: 192, w: 558, h: 32, text: { x: 107, y: 198, w: 500, h: 19 }, highlighted: false },
  ];
  const seen = { card, input: { x: 110, y: 110, w: 520, h: 32 }, rows, overflow: { inner: 1440, doc: 1440 }, focused: true, height: 900 };
  if (viewportProblems(1440, seen).length !== 0) throw new Error("a clean viewport failed");
  if (panelProblems({ ...card, x: -5 }, { width: 1440, height: 900 }).length === 0) throw new Error("an off-screen card passed");
  if (overflowProblems({ inner: 390, doc: 391 }).length === 0) throw new Error("horizontal overflow passed");
  if (searchHeightProblems(390, 30).length === 0) throw new Error("a 30px phone search field passed");
  if (rowHeightProblems(390, [{ h: 28 }]).length === 0) throw new Error("a 28px phone row passed");
  if (overlapProblems([{ y: 10, h: 28 }, { y: 20, h: 28 }]).length === 0) throw new Error("overlapping rows passed");
  if (textProblems([{ y: 10, h: 28, text: { y: 0, h: 34 } }]).length === 0) throw new Error("text outside its row passed");
  if (highlightProblems([{ highlighted: false }]).length === 0) throw new Error("no highlight passed");
  if (highlightProblems([{ highlighted: true }, { highlighted: true }]).length === 0) throw new Error("two highlights passed");
  const coverage = coverageOf([{ width: 390, driven: STATES.filter((state) => state !== "empty") }]);
  if (coverage.pass) throw new Error("an uncovered state passed");
  console.log("self-test: 10 assertions, all negative controls failed as expected");
};

if (MODE === "report") {
  renderReport();
} else if (MODE === "self-test") {
  selfTest();
} else {
  await run();
}
