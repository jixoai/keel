#!/usr/bin/env node
// Script-generated evidence for slice 1a (Owner 2026-12-26): Work's roster is
// teams → Bots and its first level keeps its order when a Bot is opened.
//
//   cd web && nsh package --target web -o /tmp/keel-roster-after
//   (cd <base worktree>/web && nsh package --target web -o /tmp/keel-roster-before)
//   PLAYWRIGHT_CORE=/path/to/playwright-core node \
//     openspec/changes/keel-work-ia-reduction/evidence/slice-1a/capture.mjs
//
// BEFORE_BASE / AFTER_BASE default to the packaged builds above. The script
// serves both locally, drives the development fixture (`?fixture=1`), and at
// 1280×900 and 390×844:
//   · waits until the auth gate is gone and the roster frame has settled (a
//     login-gate frame is never a valid capture);
//   · asserts every screenshot's declared size equals the measured PNG;
//   · decodes every PNG and records mean luminance + bright-pixel share, and
//     asserts the frame is a real Work frame (not a dark login card);
//   · asserts the DOM content: no login gate, the expected sections/rows;
//   · records the first-level order before/after opening the LAST row and
//     asserts after: unchanged; before: the opened row moves first (defect);
//   · binds the report to baseCommit / mainHead / codeCommit /
//     sourceDirtyAtCapture (dirt outside this change's evidence directory).
// Every check is fail-able; the run exits non-zero if one fails.
import { createHash } from "node:crypto";
import { createReadStream, existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join } from "node:path";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const HERE = fileURLToPath(new URL(".", import.meta.url));
const SHOTS = HERE;
const REPO = fileURLToPath(new URL("../../../../", import.meta.url));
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
const TEAM_CONTENT = "66fcad09-1111-4111-8111-66fcad0966fc"; // 内容运营
const TEAM_SUPPORT = "bfb7f85f-1111-4111-8111-bfb7f85fbfb7"; // 客服一队
// Code-unit order of the fixture's active team names: 内容运营 (U+5185) <
// 客服一队 (U+5BA2) < 财务对账 (U+8D22, no active member → no section).
// Within 客服一队, code-unit order is 售后升级 (售 U+552E) < 客服一号 (客
// U+5BA2) < 订单查询 (订 U+8BA2) < 退款专员 (退 U+9000) — not ICU order.
const AFTER_ORDER = [
  BOT_BUTLER, // 未加入团队: 管家
  "691a7bf8-1111-4111-8111-691a7bf8691a", // 内容运营: 知识库
  "e769e876-1111-4111-8111-e769e876e769", // 客服一队: 售后升级
  BOT_SUPPORT, // 客服一队: 客服一号
  "184367c8-1111-4111-8111-184367c81843", // 客服一队: 订单查询
  "f4920e3e-1111-4111-8111-f4920e3ef492", // 客服一队: 退款专员
];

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

const git = (...args) => {
  try { return execFileSync("git", args, { cwd: REPO }).toString().trim(); } catch { return ""; }
};
const gitRaw = (...args) => {
  try { return execFileSync("git", args, { cwd: REPO }).toString(); } catch { return ""; }
};
const baseCommit = (git("merge-base", "origin/main", "HEAD") || "d26c4eb03fd53765ec181d2b06a19504ce5b04a9").slice(0, 8);
const mainHead = (git("rev-parse", "origin/main") || "").slice(0, 8);
const codeCommit = git("rev-parse", "HEAD").slice(0, 8);
const CHANGE_EVIDENCE = "openspec/changes/keel-work-ia-reduction/evidence/slice-1a/";
// `-z` keeps every path byte-exact and avoids the first-line trim bug a
// `--porcelain` + trim() pair has (it ate the leading space, shifting slice(3)).
const dirtyPaths = gitRaw("status", "--porcelain", "-z")
  .split("\0")
  .filter((line) => line.length > 3)
  .map((line) => line.slice(3))
  .filter((path) => !path.startsWith(CHANGE_EVIDENCE));
const sourceDirtyAtCapture = dirtyPaths.length > 0;

const checks = [];
const addCheck = (id, label, ok, detail = null) => {
  checks.push({ id, label, ok: Boolean(ok), detail });
  if (!ok) console.error(`FAIL ${id} ${label}: ${JSON.stringify(detail)}`);
  return ok;
};

/** A minimal PNG reader (8-bit RGB/RGBA): returns width, height, mean
 * luminance and the bright-pixel share. No external dependency, so the
 * luminance assertion cannot silently disappear when `pngjs` is absent. */
const readPng = (file) => {
  const buffer = readFileSync(file);
  if (buffer.readUInt32BE(0) !== 0x89504e47 || buffer.toString("ascii", 12, 16) !== "IHDR") throw new Error(`${file} is not a PNG`);
  const width = buffer.readUInt32BE(16);
  const height = buffer.readUInt32BE(20);
  const bitDepth = buffer[24];
  const colorType = buffer[25];
  const channels = colorType === 6 ? 4 : colorType === 2 ? 3 : colorType === 0 ? 1 : 0;
  if (bitDepth !== 8 || channels === 0) throw new Error(`unsupported PNG (bitDepth=${bitDepth} colorType=${colorType})`);
  const idats = [];
  for (let offset = 8; offset < buffer.length; ) {
    const length = buffer.readUInt32BE(offset);
    const type = buffer.toString("ascii", offset + 4, offset + 8);
    if (type === "IDAT") idats.push(buffer.subarray(offset + 8, offset + 8 + length));
    offset += 12 + length;
    if (type === "IEND") break;
  }
  const raw = inflateSync(Buffer.concat(idats));
  const stride = width * channels;
  let previous = Buffer.alloc(stride);
  let sum = 0;
  let bright = 0;
  const pixels = width * height;
  for (let y = 0; y < height; y += 1) {
    const start = y * (stride + 1);
    const filter = raw[start];
    const row = Buffer.alloc(stride);
    for (let x = 0; x < stride; x += 1) {
      const source = raw[start + 1 + x];
      const left = x >= channels ? row[x - channels] : 0;
      const up = previous[x];
      const upLeft = x >= channels ? previous[x - channels] : 0;
      let value;
      switch (filter) {
        case 0: value = source; break;
        case 1: value = source + left; break;
        case 2: value = source + up; break;
        case 3: value = source + ((left + up) >> 1); break;
        case 4: {
          const p = left + up - upLeft;
          const pa = Math.abs(p - left);
          const pb = Math.abs(p - up);
          const pc = Math.abs(p - upLeft);
          value = source + (pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft);
          break;
        }
        default: throw new Error(`bad PNG filter ${filter}`);
      }
      row[x] = value & 0xff;
    }
    for (let x = 0; x < width; x += 1) {
      const base = x * channels;
      const lum = channels === 1 ? row[base] : 0.2126 * row[base] + 0.7152 * row[base + 1] + 0.0722 * row[base + 2];
      sum += lum;
      if (lum > 180) bright += 1;
    }
    previous = row;
  }
  return {
    width,
    height,
    bytes: buffer.length,
    sha256: createHash("sha256").update(buffer).digest("hex"),
    meanLuminance: Math.round((sum / pixels) * 100) / 100,
    brightShare: Math.round((bright / pixels) * 10000) / 100,
  };
};

/** A real dark-mode Work frame has a mean luminance well above the login card's
 * ~11 (it carries the list pane and the conversation pane); the login gate is
 * also ruled out by DOM text below. */
const LUMINANCE_FLOOR = 20;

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

/** The rendered section headers, top to bottom. */
const sectionOrder = (page) => page.evaluate(() => [...document.querySelectorAll('[data-testid^="work-team-"], [data-testid="work-roster-unassigned"], [data-testid="work-roster-flat"]')]
  .map((element) => ({
    id: element.getAttribute("data-testid") || "",
    y: Math.round(element.getBoundingClientRect().y * 10) / 10,
  }))
  .sort((a, b) => a.y - b.y));

const shots = [];
const shot = async (page, name, label, expected) => {
  const file = join(SHOTS, name);
  await page.screenshot({ path: file });
  const png = readPng(file);
  shots.push({ name, label, ...png, expected });
  addCheck(`size:${name}`, `${name} is ${expected.width}×${expected.height}`, png.width === expected.width && png.height === expected.height, { width: png.width, height: png.height });
  addCheck(`frame:${name}`, `${name} is a real Work frame (not a dark login card)`, png.meanLuminance >= LUMINANCE_FLOOR, { meanLuminance: png.meanLuminance, brightShare: png.brightShare, floor: LUMINANCE_FLOOR });
  console.log(`shot ${name} ${png.width}×${png.height} lum=${png.meanLuminance}`);
};

/** Wait until the auth gate is gone and the Work roster has settled. A login
 * gate rendered behind the boot probe can briefly coexist with the roster in
 * the DOM; capturing at that moment certifies a false green (P2-2). */
const waitForRosterFrame = async (page, expectedRowCount) => {
  await page.locator('[data-testid="work-mode-bots"]').waitFor({ state: "visible", timeout: 90_000 });
  await page.waitForFunction(
    (rows) => {
      if (document.querySelector('[data-testid="login-gate"], [data-testid="auth-gate-titlebar"]')) return false;
      if (document.body.innerText.includes("登录 Keel") || document.body.innerText.includes("正在连接 Keel 服务")) return false;
      const visibleRows = [...document.querySelectorAll('[data-testid^="work-roster-row-"]')].filter((element) => {
        const box = element.getBoundingClientRect();
        return box.width > 0 && box.height > 0;
      });
      return visibleRows.length >= rows;
    },
    expectedRowCount,
    { timeout: 90_000 },
  );
  // A settled frame: let the fixture's projection finish and the first paint
  // land before measuring and capturing.
  await page.waitForTimeout(800);
  const gatePresent = await page.locator('[data-testid="login-gate"], [data-testid="auth-gate-titlebar"]').count();
  const loginText = await page.evaluate(() => document.body.innerText.includes("登录 Keel"));
  return { gatePresent, loginText };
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
        // The roster is Work's Bots mode; a stored preference must not decide it.
        await page.locator('[data-testid="work-mode-bots"]').click();
        const frame = await waitForRosterFrame(page, 6);
        if (tag === "1280x900") {
          addCheck(`gate-gone:${kind}:${tag}`, `${kind} ${tag} captured with the auth gate gone`, frame.gatePresent === 0 && frame.loginText === false, frame);
        }

        const initial = await rowOrder(page);
        const sections = await sectionOrder(page);
        await shot(page, `${kind}-${tag}.png`, `${kind} ${tag}: Work > Bots, initial order`, view);
        addCheck(`rows:${kind}:${tag}`, `${kind} ${tag} lists every visible employee (6)`, initial.length === 6, initial.map((row) => row.id));

        if (kind === "after") {
          addCheck(`sections:${tag}`, "after: unteamed section first, then teams by code-unit name", sections.map((entry) => entry.id).join(",") === "work-roster-unassigned,work-team-66fcad09-1111-4111-8111-66fcad0966fc,work-team-bfb7f85f-1111-4111-8111-bfb7f85fbfb7", sections);
          addCheck(`order:${tag}`, "after: row order is unteamed → 内容运营(知识库) → 客服一队(售后升级/客服一号/订单查询/退款专员)", initial.map((row) => row.id).join(",") === AFTER_ORDER.join(","), initial.map((row) => row.name));
          addCheck(`unteamed:${tag}`, "after: 管家 is in the unteamed section", await page.locator('[data-testid="work-roster-unassigned"]').locator(`[data-testid="work-roster-row-${BOT_BUTLER}"]`).count() === 1, null);
          addCheck(`team-members:${tag}`, "after: 客服一号 is listed under 客服一队", await page.locator(`[data-testid="work-team-${TEAM_SUPPORT}"]`).locator(`[data-testid="work-roster-row-${BOT_SUPPORT}"]`).count() === 1, null);
          addCheck(`no-team-content-support:${tag}`, "after: 知识库 is under 内容运营 (first team by code-unit order), not duplicated in 客服一队", await page.locator(`[data-testid="work-team-${TEAM_CONTENT}"]`).locator(`[data-testid="work-roster-row-691a7bf8-1111-4111-8111-691a7bf8691a"]`).count() === 1 && await page.locator(`[data-testid="work-team-${TEAM_SUPPORT}"]`).locator(`[data-testid="work-roster-row-691a7bf8-1111-4111-8111-691a7bf8691a"]`).count() === 0, null);
        } else {
          addCheck(`flat:${tag}`, "before: the flat roster has no team section and no unteamed section", sections.length === 0, sections);
        }

        // Open the LAST row: selection used to be an ordering input, so the
        // before build moves it to the top; after must not move anything.
        const target = initial[initial.length - 1];
        await page.locator(`[data-testid="work-roster-row-${target.id}"]`).click();
        await page.waitForTimeout(600);
        const clicked = await rowOrder(page);
        await shot(page, `${kind}-${tag}-clicked.png`, `${kind} ${tag}: after opening ${target.name}`, view);
        addCheck(`no-gate-clicked:${kind}:${tag}`, `${kind} ${tag} clicked frame has no auth gate`, await page.locator('[data-testid="login-gate"], [data-testid="auth-gate-titlebar"]').count() === 0, null);
        addCheck(`stay:${tag}`, `${kind} ${tag} keeps the row count`, clicked.length === initial.length && clicked.length === 6, { initial: initial.length, clicked: clicked.length });
        if (kind === "after") {
          addCheck(`stable:${tag}`, "after: opening a Bot does not reorder the first level", clicked.map((row) => row.id).join(",") === initial.map((row) => row.id).join(","), {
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
        report.viewport[kind][tag] = { initial, sections, clicked, opened: target.id, frame };
        await context.close();
      }
    }
  } finally {
    await browser.close();
    await new Promise((resolve) => beforeServer.close(resolve));
    await new Promise((resolve) => afterServer.close(resolve));
  }

  addCheck("clean-source-at-capture", "the source tree was clean at capture (outside this change's evidence directory)", sourceDirtyAtCapture === false, { dirtyPaths });
  const payload = {
    change: "keel-work-ia-reduction",
    issue: "#371",
    capturedAt: new Date().toISOString(),
    baseCommit,
    mainHead,
    codeCommit,
    sourceDirtyAtCapture,
    dirtyPaths,
    checks,
    shots,
    viewport: report.viewport,
  };
  writeFileSync(join(SHOTS, "report.json"), `${JSON.stringify(payload, null, 2)}\n`);
  writeFileSync(join(SHOTS, "manifest.md"), manifest(payload));
  const failed = checks.filter((check) => !check.ok);
  console.log(`\n${checks.length - failed.length}/${checks.length} checks passed`);
  if (failed.length) process.exit(1);
};

function manifest(payload) {
  const order = Object.entries(payload.viewport)
    .flatMap(([kind, views]) => Object.entries(views)
      .map(([tag, data]) => `- **${kind} ${tag}**: initial ${data.initial.map((row) => row.name).join(" → ")}; after opening ${data.initial[data.initial.length - 1].name}: ${data.clicked.map((row) => row.name).join(" → ")}`));
  return `# slice 1a evidence — Work roster: teams → Bots, stable order

Script: \`capture.mjs\` (drives the packaged \`?fixture=1\` build in headless
Chrome; before = \`/tmp/keel-roster-before\`, after = \`/tmp/keel-roster-after\`).
It waits until the auth gate is gone and the roster has settled, asserts each
PNG's size and mean luminance (a dark login card fails), asserts the DOM
content, and binds the report to the commits and the clean-tree fact.

Commit binding: base \`${payload.baseCommit}\`, main \`${payload.mainHead}\`, code
\`${payload.codeCommit}\`, sourceDirtyAtCapture \`${payload.sourceDirtyAtCapture}\`.

| shot | asserts | size | mean lum |
|---|---|---|---|
${payload.shots.map((item) => `| \`${item.name}\` | ${item.label} | ${item.width}×${item.height} | ${item.meanLuminance} |`).join("\n")}

Measured first-level order:

${order.join("\n")}

Checks: ${payload.checks.filter((check) => check.ok).length}/${payload.checks.length} passed
(fail-able: any failed check exits non-zero; \`report.json\` lists every check).
`;
}

await run();
