#!/usr/bin/env node
// Packaged-web geometry for the table column template (issue #94 P0-1/P0-2).
//
// WHY THIS SCRIPT: the TUI engine lays every flex cell out at an equal track
// width, and the `nsh test --target web` engine did not reproduce the `Th`
// width failure either. Only the packaged bundle shows NSH's real absolute
// boxes: the old flex build puts 所属账号 at x=413 under a header at x=634
// (221px). This script serves one packaged build, drives the fixture
// transport, and measures the boxes the browser draws.
//
//   cd web && nsh package --target web -o dist/web/keel
//   PLAYWRIGHT_CORE=/path/to/playwright/index.mjs \
//     node scripts/table-column-geometry.mjs --root dist/web/keel/Keel \
//     --label after --report ../openspec/changes/keel-table-column-template/evidence/geometry-after.json \
//     --shots ../openspec/changes/keel-table-column-template/evidence/screens
//
// The same command against the pre-fix build (`--label before --expect-fail`)
// must exit 0 because it finds the known 221px drift and the 24px badge
// overflow; against this branch it must exit 0 with every check green.
//
// Checks:
//   - header cell and first data cell share x and width (≤1px) for
//     员工/团队/账号/权限组/记录 at 1024/1280/1440 (accounts/groups <1440);
//   - every 员工 row's 「状态」 track is ≥126px and its badges stay inside the
//     cell, clear of 最近活动, at 1024/1280/1440;
//   - 390 uses the existing cards and has no horizontal overflow.
import { createReadStream, existsSync, mkdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const WEB = resolve(HERE, "..");
const REPO = resolve(WEB, "..");

const args = { root: join(WEB, "dist/web/keel/Keel"), rootLabel: null, label: "after", report: null, shots: null, expectFail: false, port: 0 };
for (let index = 2; index < process.argv.length; index += 1) {
  const arg = process.argv[index];
  if (arg === "--root") args.root = resolve(process.argv[++index]);
  else if (arg === "--root-label") args.rootLabel = process.argv[++index];
  else if (arg === "--label") args.label = process.argv[++index];
  else if (arg === "--report") args.report = resolve(process.argv[++index]);
  else if (arg === "--shots") args.shots = resolve(process.argv[++index]);
  else if (arg === "--expect-fail") args.expectFail = true;
  else if (arg === "--port") args.port = Number(process.argv[++index]);
  else if (arg === "--help" || arg === "-h") args.help = true;
  else throw new Error(`unknown argument: ${arg}`);
}
if (args.help) {
  console.log("usage: node scripts/table-column-geometry.mjs [--root <packaged-site>] [--root-label <label>] [--label before|after] [--report <json>] [--shots <dir>] [--expect-fail]");
  process.exit(0);
}
if (!existsSync(join(args.root, "index.html"))) {
  throw new Error(`no packaged build at ${args.root}; run: scripts/package-web.sh`);
}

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

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};
const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", "http://127.0.0.1");
  let pathname = decodeURIComponent(parsed.pathname);
  let file = join(args.root, pathname);
  if (pathname.endsWith("/")) file = join(file, "index.html");
  try {
    if (!statSync(file).isFile()) throw new Error("not a file");
  } catch {
    if (!pathname.includes(".")) file = join(args.root, "index.html");
    else {
      response.writeHead(404, { "content-type": "text/plain" });
      response.end("not found");
      return;
    }
  }
  response.writeHead(200, {
    "content-type": MIME[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
    "cache-control": "no-store",
  });
  createReadStream(file).pipe(response);
});
await new Promise((resolveListen, reject) => {
  server.once("error", reject);
  server.listen(args.port, "127.0.0.1", resolveListen);
});
const BASE = `http://127.0.0.1:${server.address().port}`;

const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const screenshots = [];
const checks = [];
const scenarios = [];

const check = (id, ok, detail) => {
  checks.push({ id, ok, detail });
  if (!ok) console.error(`FAIL ${id}: ${JSON.stringify(detail)}`);
};
const shot = async (page, name) => {
  if (!args.shots) return;
  mkdirSync(args.shots, { recursive: true });
  const file = join(args.shots, name);
  await page.screenshot({ path: file });
  screenshots.push(relative(REPO, file));
};

const TABLES = [
  { name: "bots", route: "/bots?fixture=1", table: "bots-table", widths: [1024, 1280, 1440] },
  { name: "teams", route: "/teams?fixture=1", table: "teams-table", widths: [1024, 1280, 1440] },
  { name: "accounts", route: "/identity/accounts?fixture=1", table: "accounts-table", widths: [1024, 1280] },
  { name: "groups", route: "/identity/groups?fixture=1", table: "groups-table", widths: [1024, 1280] },
  { name: "records", route: "/records?fixture=1", table: "records-table", widths: [1024, 1280, 1440] },
];

const open = async (page, route) => {
  // A direct /records deep link lands before the fixture's identity indexes
  // load; the product's way in is Settings › 记录 (the same path the TUI test
  // takes), so the populated ledger is what gets measured.
  if (route.startsWith("/records")) {
    await page.goto(`${BASE}/settings?fixture=1`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(1800);
    await page.locator('[data-testid="settings-section-general"]').click({ timeout: 10_000 });
    await page.waitForTimeout(500);
    await page.locator('[data-testid="books-chapter-records"]').click({ timeout: 10_000 });
    return;
  }
  await page.goto(`${BASE}${route}`, { waitUntil: "domcontentloaded" });
};

const measureTable = (page, tableTestId) =>
  page.evaluate((testId) => {
    const table = document.querySelector(`[data-testid="${testId}"]`);
    if (!table) return { missing: true };
    const rows = [...table.querySelectorAll('[role="row"]')];
    const header = rows.find((row) => row.querySelector('[role="columnheader"]'));
    const body = rows.find((row) => row !== header && row.querySelector('[role="cell"]'));
    if (!header || !body) return { missing: "header/body" };
    const cells = (row, role) => [...row.children].filter((element) => element.getAttribute("role") === role);
    const box = (element) => {
      const rect = element.getBoundingClientRect();
      return { x: Math.round(rect.x), width: Math.round(rect.width), right: Math.round(rect.right) };
    };
    const heads = cells(header, "columnheader");
    const data = cells(body, "cell");
    const columns = heads.map((head, index) => {
      const cell = data[index];
      if (!cell) return { index, head: (head.textContent || "").trim().slice(0, 20), missingCell: true };
      const h = box(head);
      const c = box(cell);
      return {
        index,
        head: (head.textContent || "").trim().slice(0, 20),
        cell: (cell.textContent || "").trim().slice(0, 20),
        headX: h.x,
        headW: h.width,
        cellX: c.x,
        cellW: c.width,
        dx: Math.abs(h.x - c.x),
        dw: Math.abs(h.width - c.width),
      };
    });
    return {
      tableWidth: Math.round(table.getBoundingClientRect().width),
      headerCount: heads.length,
      bodyCount: data.length,
      maxDx: Math.max(...columns.map((column) => column.dx ?? 0)),
      maxDw: Math.max(...columns.map((column) => column.dw ?? 0)),
      columns,
    };
  }, tableTestId);

const measureBotStatus = (page) =>
  page.evaluate(() => {
    const table = document.querySelector('[data-testid="bots-table"]');
    if (!table) return [];
    const rows = [...table.querySelectorAll('[role="row"]')].filter((row) => row.querySelector('[role="cell"]'));
    return rows.map((row) => {
      const cells = [...row.children].filter((element) => element.getAttribute("role") === "cell");
      const status = cells[4];
      const next = cells[5];
      if (!status) return { row: row.getAttribute("data-testid"), missingStatus: true };
      const rect = status.getBoundingClientRect();
      const nextRect = next?.getBoundingClientRect() ?? null;
      const labels = [...status.querySelectorAll("[aria-label]")].filter((element) =>
        /^(可用|已归档|已共享|待启动)/.test(element.getAttribute("aria-label") || ""),
      );
      const rights = labels.map((element) => Math.round(element.getBoundingClientRect().right));
      return {
        row: row.getAttribute("data-testid"),
        width: Math.round(rect.width),
        right: Math.round(rect.right),
        nextX: nextRect ? Math.round(nextRect.x) : null,
        badgeRight: rights.length > 0 ? Math.max(...rights) : Math.round(rect.right),
        badges: labels.map((element) => element.getAttribute("aria-label")),
      };
    });
  });

try {
  for (const table of TABLES) {
    for (const width of table.widths) {
      const context = await browser.newContext({ viewport: { width, height: 900 }, deviceScaleFactor: 1 });
      const page = await context.newPage();
      try {
        await open(page, table.route);
        await page.waitForFunction(
          (testId) => {
            const element = document.querySelector(`[data-testid="${testId}"]`);
            return !!element && element.innerText.trim().length > 20;
          },
          table.table,
          { timeout: 30_000 },
        );
        await page.waitForTimeout(1800);
        const geometry = await measureTable(page, table.table);
        scenarios.push({ table: table.name, width, geometry });
        check(
          `${table.name}@${width}: header/body share x and width`,
          !geometry.missing && geometry.maxDx <= 1 && geometry.maxDw <= 1 && geometry.headerCount === geometry.bodyCount,
          geometry,
        );
        if (table.name === "bots") {
          const statuses = await measureBotStatus(page);
          for (const status of statuses) {
            check(
              `bots@${width}: ${status.row} status track and badges`,
              !status.missingStatus &&
                status.width >= 126 &&
                status.badgeRight <= status.right + 1 &&
                (status.nextX === null || status.right <= status.nextX + 1),
              status,
            );
          }
          scenarios.push({ table: "bots-status", width, statuses });
        }
        await shot(page, `${args.label}-${table.name}-${width}.png`);
      } finally {
        await context.close();
      }
    }
  }

  // 390: the table becomes cards; assert the card face and no horizontal scroll.
  {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
    const page = await context.newPage();
    try {
      await open(page, "/bots?fixture=1");
      await page.locator('[data-testid^="bot-card-"]').first().waitFor({ state: "visible", timeout: 30_000 });
      const cardFace = await page.evaluate((testId) => {
        const table = document.querySelector(`[data-testid="${testId}"]`);
        return {
          tablePresent: !!table,
          cards: document.querySelectorAll('[data-testid^="bot-card-"]').length,
          scrollWidth: document.documentElement.scrollWidth,
          innerWidth: window.innerWidth,
        };
      }, "bots-table");
      scenarios.push({ table: "bots", width: 390, cardFace });
      check(
        "bots@390: cards, no table, no horizontal overflow",
        !cardFace.tablePresent && cardFace.cards > 0 && cardFace.scrollWidth <= cardFace.innerWidth + 1,
        cardFace,
      );
      await shot(page, `${args.label}-bots-390.png`);
    } finally {
      await context.close();
    }
  }
} finally {
  await browser.close();
  await new Promise((resolveClose) => server.close(resolveClose));
}

const failed = checks.filter((entry) => !entry.ok);
const report = {
  label: args.label,
  root: args.rootLabel ?? relative(REPO, args.root),
  chrome: process.env.CHROME_PATH ? "CHROME_PATH" : "system default",
  generatedAt: new Date().toISOString(),
  ok: failed.length === 0,
  summary: { checks: checks.length, failed: failed.length },
  checks,
  scenarios,
  screenshots,
};
if (args.report) {
  mkdirSync(dirname(args.report), { recursive: true });
  writeFileSync(args.report, `${JSON.stringify(report, null, 2)}\n`);
  console.log(`wrote ${args.report}`);
}
console.log(`${args.label}: ${report.summary.checks} checks, ${report.summary.failed} failed (${args.root})`);

if (args.expectFail) {
  // A page-load failure also produces failed checks; require the pre-fix
  // signature this evidence is about, not merely "something failed".
  const at = (table, width) => scenarios.find((entry) => entry.table === table && entry.width === width)?.geometry;
  const bot1280 = at("bots", 1280);
  const bot1024 = at("bots", 1024);
  const signatures = [
    ["bots@1280 maxDx >= 200", Number.isFinite(bot1280?.maxDx) && bot1280.maxDx >= 200],
    ["bots@1024 maxDx >= 100", Number.isFinite(bot1024?.maxDx) && bot1024.maxDx >= 100],
  ];
  const missing = signatures.filter(([, ok]) => !ok).map(([name]) => name);
  if (failed.length === 0 || missing.length > 0) {
    console.error(`${args.label}: expected the pre-fix signature, but ${failed.length === 0 ? "every check passed" : `missing: ${missing.join(", ")}`}`);
    process.exit(1);
  }
  console.log(`${args.label}: expected failures found (${failed.length}; ${signatures.map(([name]) => name).join(", ")}) — old build is distinguishable`);
  process.exit(0);
}
process.exit(failed.length === 0 ? 0 : 1);
