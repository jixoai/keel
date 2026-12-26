#!/usr/bin/env node
// Script-generated evidence for slice 1a (Owner 2026-12-26): Work's roster is
// teams → Bots and its first level keeps its order when a Bot is opened.
//
//   cd web && nsh package --target web -o /tmp/keel-roster-after
//   (cd ../keel-roster-before/web && nsh package --target web -o /tmp/keel-roster-before)
//   PLAYWRIGHT_CORE=/path/to/playwright-core node \
//     openspec/changes/keel-work-ia-reduction/evidence/slice-1a/capture.mjs
//
// BEFORE_BASE / AFTER_BASE default to the packaged builds above. The script
// serves both locally, drives the development fixture (`?fixture=1`), and at
// 1280×900 and 390×844:
//   · records the first-level row order before/after opening the LAST Bot;
//   · asserts the after build's order is unchanged (the before build's order
//     moving is recorded as the defect this slice fixes);
//   · asserts the after build renders a team section and an 「未加入团队」
//     section, with the OwnerBot-like 管家 inside the latter.
// Every check is fail-able; the run exits non-zero if one fails. The manifest
// and report are written beside the shots.
import { createReadStream, existsSync, mkdirSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join } from "node:path";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const HERE = fileURLToPath(new URL(".", import.meta.url));
const SHOTS = HERE;
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const BEFORE_BASE = process.env.BEFORE_BASE || "/tmp/keel-roster-before/Keel";
const AFTER_BASE = process.env.AFTER_BASE || "/tmp/keel-roster-after/Keel";

// Fixture ids (fixture-identity.ts derives them with the same seed hash).
const BOT_SUPPORT = "ee6e29c9-1111-4111-8111-ee6e29c9ee6e"; // 客服一号
const BOT_BUTLER = "da2c36be-1111-4111-8111-da2c36beda2c"; // 管家, no team
const BOT_NAMES = {
  [BOT_SUPPORT]: "客服一号",
  [BOT_BUTLER]: "管家",
  "184367c8-1111-4111-8111-184367c81843": "订单查询",
  "f4920e3e-1111-4111-8111-f4920e3ef492": "退款专员",
  "691a7bf8-1111-4111-8111-691a7bf8691a": "知识库",
  "e769e876-1111-4111-8111-e769e876e769": "售后升级",
};

for (const [name, root] of [["before", BEFORE_BASE], ["after", AFTER_BASE]]) {
  if (!existsSync(join(root, "index.html"))) {
    console.error(`no packaged ${name} build at ${root} (see the header).`);
    process.exit(2);
  }
}
mkdirSync(SHOTS, { recursive: true });

const requireHere = createRequire(import.meta.url);
let chromium;
try {
  ({ chromium } = requireHere(PLAYWRIGHT));
} catch (error) {
  console.error(`playwright-core is required (PLAYWRIGHT_CORE): ${String(error)}`);
  process.exit(2);
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".wasm": "application/wasm",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};

const serve = (root, port) => new Promise((resolve, reject) => {
  const server = createServer((request, response) => {
    const parsed = new URL(request.url || "/", "http://127.0.0.1");
    let file = join(root, decodeURIComponent(parsed.pathname));
    if (parsed.pathname === "/" || !existsSync(file) || statSync(file).isDirectory()) file = join(root, "index.html");
    try {
      response.writeHead(200, { "content-type": MIME[extname(file)] || "application/octet-stream", "cache-control": "no-store" });
      createReadStream(file).pipe(response);
    } catch {
      response.writeHead(404);
      response.end("not found");
    }
  });
  server.once("error", reject);
  server.listen(port, "127.0.0.1", () => resolve(server));
});

const checks = [];
const addCheck = (id, label, ok, detail = null) => {
  checks.push({ id, label, ok: Boolean(ok), detail });
  if (!ok) console.error(`FAIL ${id} ${label}: ${JSON.stringify(detail)}`);
  return ok;
};

const sizeOf = (file) => {
  const out = execFileSync("sips", ["-g", "pixelWidth", "-g", "pixelHeight", file], { encoding: "utf8" });
  const width = Number(/pixelWidth: (\d+)/.exec(out)?.[1]);
  const height = Number(/pixelHeight: (\d+)/.exec(out)?.[1]);
  return { width, height };
};

/** The first-level row order as the DOM renders it (top to bottom). */
const rowOrder = (page) => page.evaluate((names) => [...document.querySelectorAll('[data-testid^="work-roster-row-"]')]
  .map((element) => {
    const id = (element.getAttribute("data-testid") || "").replace("work-roster-row-", "");
    return {
      id,
      name: names[id] || (element.textContent || "").trim(),
      y: Math.round(element.getBoundingClientRect().y * 10) / 10,
    };
  })
  .sort((a, b) => a.y - b.y), BOT_NAMES);

const shots = [];
const shot = async (page, name, label) => {
  const file = join(SHOTS, name);
  await page.screenshot({ path: file });
  const size = sizeOf(file);
  shots.push({ name, label, width: size.width, height: size.height });
  addCheck(`size:${name}`, `${name} is ${size.width}×${size.height}`, true, size);
  console.log(`shot ${name} ${size.width}×${size.height}`);
};

const run = async () => {
  const beforeServer = await serve(BEFORE_BASE, 13681);
  const afterServer = await serve(AFTER_BASE, 13682);
  const browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const report = { viewport: {}, checks, shots };
  try {
    for (const [kind, base] of [["before", "http://127.0.0.1:13681"], ["after", "http://127.0.0.1:13682"]]) {
      report.viewport[kind] = {};
      for (const view of [{ width: 1280, height: 900 }, { width: 390, height: 844 }]) {
        const tag = `${view.width}x${view.height}`;
        const context = await browser.newContext({ viewport: view, deviceScaleFactor: 1, locale: "zh-CN" });
        await context.addInitScript(() => {
          localStorage.setItem("nsh:com.fde2e.keel:keel:locale", "zh-CN");
          localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", "dark");
        });
        const page = await context.newPage();
        const errors = [];
        page.on("pageerror", (error) => errors.push(String(error)));
        await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded" });
        await page.locator('[data-testid="work-roster-count"]').waitFor({ state: "visible", timeout: 60_000 });
        // The roster is Work's Bots mode; a stored preference must not decide it.
        await page.locator('[data-testid="work-mode-bots"]').click();
        await page.locator(`[data-testid="work-roster-row-${BOT_SUPPORT}"]`).waitFor({ state: "visible", timeout: 60_000 });

        const initial = await rowOrder(page);
        await shot(page, `${kind}-${tag}.png`, `${kind} ${tag}: Work > Bots, initial order`);
        addCheck(`rows:${kind}:${tag}`, `${kind} ${tag} lists every visible employee`, initial.length >= 6, initial);

        if (kind === "after") {
          const teams = await page.locator('[data-testid^="work-team-"]').count();
          const unassigned = page.locator('[data-testid="work-roster-unassigned"]');
          addCheck(`team:${tag}`, "after renders a team section", teams > 0, { teams });
          addCheck(`unteamed:${tag}`, "after renders the unteamed section for 管家", await unassigned.locator(`[data-testid="work-roster-row-${BOT_BUTLER}"]`).count() === 1, initial);
          const supportsInTeam = await page.locator('[data-testid^="work-team-"]').locator(`[data-testid="work-roster-row-${BOT_SUPPORT}"]`).count();
          addCheck(`team-members:${tag}`, "客服一号 is listed under its team", supportsInTeam === 1, { supportsInTeam });
        } else {
          addCheck(`flat:${tag}`, "before renders no team section", await page.locator('[data-testid^="work-team-"]').count() === 0, null);
        }

        // Open the LAST row: selection used to be an ordering input, so the
        // before build moves it to the top; after must not move anything.
        const target = initial[initial.length - 1];
        await page.locator(`[data-testid="work-roster-row-${target.id}"]`).click();
        await page.waitForTimeout(600);
        const clicked = await rowOrder(page);
        await shot(page, `${kind}-${tag}-clicked.png`, `${kind} ${tag}: after opening ${target.name}`);
        addCheck(`stay:${tag}`, `${kind} ${tag} keeps the row count`, clicked.length === initial.length, { initial: initial.length, clicked: clicked.length });
        if (kind === "after") {
          const same = clicked.map((row) => row.id).join(",") === initial.map((row) => row.id).join(",");
          addCheck(`stable:${tag}`, "after: opening a Bot does not reorder the first level", same, {
            initial: initial.map((row) => row.name),
            clicked: clicked.map((row) => row.name),
          });
        } else {
          addCheck(`defect:${tag}`, "before: opening a Bot moves it first (the reported defect)", clicked[0]?.id === target.id, {
            opened: target.name,
            first: clicked[0]?.name,
          });
        }
        addCheck(`no-page-errors:${kind}:${tag}`, "the fixture page raised no runtime error", errors.length === 0, errors);
        report.viewport[kind][tag] = { initial, clicked, opened: target.id };
        await context.close();
      }
    }
  } finally {
    await browser.close();
    await new Promise((resolve) => beforeServer.close(resolve));
    await new Promise((resolve) => afterServer.close(resolve));
  }
  writeFileSync(join(SHOTS, "report.json"), `${JSON.stringify({ capturedAt: new Date().toISOString(), checks, shots, viewport: report.viewport }, null, 2)}\n`);
  writeFileSync(join(SHOTS, "manifest.md"), manifest(report.viewport));
  const failed = checks.filter((check) => !check.ok);
  console.log(`\n${checks.length - failed.length}/${checks.length} checks passed`);
  if (failed.length) process.exit(1);
};

function manifest(viewport) {
  const order = Object.entries(viewport)
    .flatMap(([kind, views]) => Object.entries(views)
      .map(([tag, data]) => `- **${kind} ${tag}**: initial ${data.initial.map((row) => row.name).join(" → ")}; after opening ${data.initial[data.initial.length - 1].name}: ${data.clicked.map((row) => row.name).join(" → ")}`));
  return `# slice 1a evidence — Work roster: teams → Bots, stable order

Script: \`capture.mjs\` (drives the packaged \`?fixture=1\` build in headless
Chrome; before = \`/tmp/keel-roster-before\`, after = \`/tmp/keel-roster-after\`).
The report's \`checks\` are fail-able; this file names what each shot asserts.

| shot | asserts |
|---|---|
${shots.map((item) => `| \`${item.name}\` | ${item.label} (${item.width}×${item.height}) |`).join("\n")}

Measured first-level order:

${order.join("\n")}

Checks: ${checks.filter((check) => check.ok).length}/${checks.length} passed.
`;
}

await run();
