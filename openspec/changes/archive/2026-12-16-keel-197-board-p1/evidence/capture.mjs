#!/usr/bin/env node
// Visual evidence for issue #197 / change keel-197-board-p1.
//
// Serves one REAL packaged build of the board harness with a static server and
// drives it with Playwright + Chromium. Every screenshot is a real render of
// the packaged app at the stated viewport and theme; every claim below is
// measured from the live DOM, never declared.
//
// Build the package first (one nsh process at a time):
//   cd web && nsh package --target web src/screens/board/harness.tsx -o /tmp/keel-197-harness
//
// Then from the repository root:
//   node openspec/changes/keel-197-board-p1/evidence/capture.mjs \
//     --package /tmp/keel-197-harness/Keel --port 13721
//
// The script writes shots/, summary.json and report.html under this directory,
// exits non-zero when an assertion fails, and always closes its server,
// browser and port. The report's UNCOVERED count is derived from the six
// items × two viewports × two themes matrix, so a missing shot is visible.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { dirname, extname, join, normalize, relative, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const PACKAGE = resolve(arg("package", "/tmp/keel-197-harness/Keel"));
const PORT = Number(arg("port", "13721"));
const OUT = HERE;
const SHOTS = join(OUT, "shots");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core/index.mjs";
const APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const LOCALE_KEY = "nsh:com.fde2e.keel:keel:locale";
const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 390, height: 844 },
];
const THEMES = ["dark", "light"];
const EXPECTED_THEME = {
  dark: { background: "rgb(25, 29, 27)" },
  light: { background: "rgb(247, 248, 245)" },
};
const PRIMARY_STATES = ["open", "completed", "failed", "canceled", "all"];
const SUB_STATES = ["open", "waiting", "ready", "claimed", "blocked"];

const sourceHead = execFileSync("git", ["-C", ROOT, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const branch = execFileSync("git", ["-C", ROOT, "rev-parse", "--abbrev-ref", "HEAD"], { encoding: "utf8" }).trim();
const dirtyWeb = execFileSync("git", ["-C", ROOT, "status", "--porcelain", "--", "web"], { encoding: "utf8" }).trim();
if (dirtyWeb) {
  console.error(`refusing to bind evidence: the app tree is dirty:\n${dirtyWeb}`);
  process.exit(2);
}
if (!existsSync(join(PACKAGE, "index.html"))) {
  console.error(`no packaged harness build at ${PACKAGE}`);
  process.exit(2);
}
if (!existsSync(CHROME)) {
  console.error(`no Chrome at ${CHROME}`);
  process.exit(2);
}
if (!existsSync(PLAYWRIGHT)) {
  console.error(`no playwright-core at ${PLAYWRIGHT}`);
  process.exit(2);
}

const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");
const sha256File = (file) => sha256(readFileSync(file));
function hashPackage(root) {
  const files = [];
  const walk = (directory) => {
    for (const entry of readdirSync(directory, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const absolute = join(directory, entry.name);
      if (entry.isDirectory()) walk(absolute);
      else if (entry.isFile()) files.push(absolute);
    }
  };
  walk(root);
  files.sort();
  const manifest = files.map((file) => `${sha256File(file)}  ${relative(root, file).split(sep).join("/")}`).join("\n") + "\n";
  return {
    path: root,
    files: files.length,
    indexSha256: sha256File(join(root, "index.html")),
    sha256: sha256(Buffer.from(manifest)),
    manifestLine: `${sha256(Buffer.from(manifest))}  ${root}`,
  };
}
const packageInfo = hashPackage(PACKAGE);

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
  ".webmanifest": "application/manifest+json",
};

const serverState = { pid: process.pid, port: PORT, stopped: false };
const server = createServer((request, response) => {
  try {
    const url = new URL(request.url ?? "/", `http://127.0.0.1:${PORT}`);
    const requested = normalize(decodeURIComponent(url.pathname));
    const relativePath = requested === "/" ? "index.html" : requested.replace(/^\/+/, "");
    let file = join(PACKAGE, relativePath);
    if (!file.startsWith(PACKAGE + sep) && file !== PACKAGE) {
      response.writeHead(403);
      response.end("forbidden");
      return;
    }
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(PACKAGE, "index.html");
    let body = readFileSync(file);
    if (file.endsWith("index.html")) {
      // The packaged runtime reads #nsh-params as host.params, the same launch
      // channel the TUI tests use. It carries the scenario and the queue
      // search (for deep links); the page query stays as a human-readable
      // fallback for builds whose runtime prefers it.
      const scenario = url.searchParams.get("scenario") ?? "success";
      const search = url.searchParams.get("search") ?? "";
      const params = { scenario, ...(search ? { search } : {}) };
      const inject = `<script type="application/json" id="nsh-params">${JSON.stringify(params)}</script>`;
      body = Buffer.from(body.toString("utf8").replace("</body>", `${inject}</body>`));
    }
    response.writeHead(200, {
      "content-type": MIME[extname(file)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    response.end(body);
  } catch (error) {
    response.writeHead(500);
    response.end(String(error));
  }
});

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
const esc = (value) =>
  String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
const assert = (condition, message) => {
  if (!condition) throw new Error(message);
};

rmSync(SHOTS, { recursive: true, force: true });
mkdirSync(SHOTS, { recursive: true });

const { chromium } = await import(pathToFileURL(PLAYWRIGHT));
const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
const captures = [];
const assertions = [];
let failure = null;

async function waitForTheme(page, theme) {
  const expected = EXPECTED_THEME[theme].background;
  await page.waitForFunction(
    (background) => {
      const shell = document.querySelector('[data-testid="books-shell"]');
      return shell && getComputedStyle(shell).backgroundColor === background;
    },
    expected,
    { timeout: 15_000 },
  );
}

async function openScene({ scenario, width, height, theme, search = "" }) {
  const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
  await page.addInitScript(
    (values) => {
      localStorage.setItem(values.appearanceKey, values.theme);
      localStorage.setItem(values.localeKey, "zh-CN");
    },
    { appearanceKey: APPEARANCE_KEY, localeKey: LOCALE_KEY, theme },
  );
  const query = new URLSearchParams({ scenario });
  if (search) query.set("search", search);
  await page.goto(`http://127.0.0.1:${PORT}/?${query.toString()}`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector('[data-testid="board-page"]', { timeout: 20_000 });
  await waitForTheme(page, theme);
  await sleep(300);
  return page;
}

async function box(page, testID) {
  const element = page.getByTestId(testID);
  const count = await element.count();
  if (!count) return null;
  const rect = await element.first().boundingBox();
  return rect;
}

async function screenshot(page, name, item, width, theme) {
  const file = join(SHOTS, `${name}.png`);
  await page.screenshot({ path: file, fullPage: false });
  captures.push({ item, name, width, theme, file: relative(OUT, file).split(sep).join("/") });
  console.log(`CAPTURED ${name}`);
}

function pass(item, statement) {
  assertions.push({ item, statement, ok: true });
}

function check(item, condition, statement) {
  assert(condition, statement);
  pass(item, statement);
}

try {
  await new Promise((resolveServer, reject) => {
    server.once("error", reject);
    server.listen(PORT, "127.0.0.1", resolveServer);
  });

  for (const { width, height } of VIEWPORTS) {
    for (const theme of THEMES) {
      // ---- 1. Five primary tabs + five sub-chips -------------------------
      {
        const item = 1;
        const page = await openScene({ scenario: "success", width, height, theme });
        try {
          await page.waitForSelector('[data-testid="board-state-chips"]', { timeout: 20_000 });
          const measured = await page.evaluate(
            ({ primary, subs }) => {
              const read = (id) => {
                const element = document.querySelector(`[data-testid="${id}"]`);
                if (!element) return null;
                const rect = element.getBoundingClientRect();
                return { text: (element.textContent ?? "").trim(), x: rect.x, width: rect.width, height: rect.height };
              };
              return {
                primary: primary.map((state) => ({ state, ...read(`board-state-tab-${state}`) })),
                subs: subs.map((state) => ({ state, ...read(`board-state-chip-${state}`) })),
                viewport: { width: innerWidth, height: innerHeight },
              };
            },
            { primary: PRIMARY_STATES, subs: SUB_STATES },
          );
          check(item, measured.primary.every((tab) => tab && tab.text), `${width}/${theme}: all five primary tabs render`);
          check(item, measured.subs.every((chip) => chip && chip.text), `${width}/${theme}: all five sub-chips render`);
          check(
            item,
            measured.primary.every((tab) => tab.x >= 0 && tab.x + tab.width <= measured.viewport.width + 1),
            `${width}/${theme}: primary tabs stay inside the viewport`,
          );
          check(
            item,
            measured.subs.every((chip) => chip.x >= 0 && chip.x + chip.width <= measured.viewport.width + 1),
            `${width}/${theme}: sub-chips stay inside the viewport`,
          );
          check(item, measured.subs[0].text.includes("全部打开"), `${width}/${theme}: the all-open chip is labelled 全部打开`);
          await screenshot(page, `01-tabs-${width}-${theme}`, item, width, theme);
        } finally {
          await page.close();
        }
      }

      // ---- 2. Quiet 403 for sync and automation --------------------------
      {
        const item = 2;
        for (const [scenario, permissionID, shot] of [
          ["sync-reader", "board-sync-permission", `02a-quiet-sync-${width}-${theme}`],
          ["automation-reader", "board-automation-permission", `02b-quiet-automation-${width}-${theme}`],
        ]) {
          const page = await openScene({ scenario, width, height, theme });
          try {
            await page.waitForSelector(`[data-testid="${permissionID}"]`, { timeout: 20_000 });
            const state = await page.evaluate(() => ({
              header: !!document.querySelector('[data-testid="board-header"]'),
              live: !!document.querySelector('[data-testid="board-live"]'),
              refresh: !!document.querySelector('[data-testid="board-refresh"]'),
              viewTabs: !!document.querySelector('[data-testid="board-view-tabs"]'),
              body: document.body.innerText,
            }));
            check(item, !state.header, `${width}/${theme} ${scenario}: no page header above the 403 card`);
            check(item, !state.live, `${width}/${theme} ${scenario}: no live badge above the 403 card`);
            check(item, !state.refresh, `${width}/${theme} ${scenario}: no refresh action above the 403 card`);
            check(item, !state.viewTabs, `${width}/${theme} ${scenario}: no view tabs above the 403 card`);
            check(item, state.body.includes("board.manage"), `${width}/${theme} ${scenario}: the card names board.manage`);
            await screenshot(page, shot, item, width, theme);
          } finally {
            await page.close();
          }
        }
      }

      // ---- 3. New-task sheet: 480 desktop / full-screen 390 --------------
      {
        const item = 3;
        const page = await openScene({ scenario: "success", width, height, theme });
        try {
          await page.getByTestId("board-new-task").click();
          await page.waitForSelector('[data-testid="board-new-task-text"]', { timeout: 20_000 });
          await sleep(350);
          const panel = await page.evaluate(() => {
            const panel = document.querySelector('[data-testid="board-new-task-sheet-panel"]');
            // The kit's testid names the inset body; the popup around it is
            // the 480px / full-screen face the spec measures.
            const element = panel?.parentElement;
            if (!element) return null;
            const rect = element.getBoundingClientRect();
            return {
              x: rect.x,
              y: rect.y,
              width: rect.width,
              height: rect.height,
              right: rect.right,
              radius: getComputedStyle(element).borderRadius,
              viewport: { width: innerWidth, height: innerHeight },
            };
          });
          check(item, panel !== null, `${width}/${theme}: the sheet panel is mounted`);
          if (width === 1280) {
            check(item, Math.round(panel.width) === 480, `${width}/${theme}: desktop panel is 480px wide (got ${panel.width})`);
            check(item, Math.round(panel.right) === 1280, `${width}/${theme}: desktop panel is flush right`);
            check(item, Math.round(panel.height) === panel.viewport.height, `${width}/${theme}: desktop panel is full-height`);
          } else {
            check(item, Math.round(panel.width) === 390, `${width}/${theme}: phone panel is 390px wide (got ${panel.width})`);
            check(item, Math.round(panel.height) === 844, `${width}/${theme}: phone panel is 100vh (got ${panel.height})`);
            check(item, Math.round(panel.x) === 0 && Math.round(panel.y) === 0, `${width}/${theme}: phone panel starts at 0,0`);
            check(item, panel.radius === "0px", `${width}/${theme}: phone panel radius is 0 (got ${panel.radius})`);
          }
          const submit = await box(page, "board-new-task-submit");
          check(item, submit !== null && Math.round(submit.y + submit.height) <= height, `${width}/${theme}: the submit footer is visible`);
          await screenshot(page, `03-new-task-sheet-${width}-${theme}`, item, width, theme);
        } finally {
          await page.close();
        }
      }

      // ---- 4. State tone/icon pairs (labels + measured tints) -----------
      {
        const item = 4;
        const page = await openScene({ scenario: "success", width, height, theme });
        try {
          await page.getByTestId("board-state-tab-all").click();
          await page.waitForSelector('[data-testid="board-row-818"]', { timeout: 20_000 });
          const states = await page.evaluate(() => {
            const read = (id) => {
              const element = document.querySelector(`[data-testid="${id}"]`);
              if (!element) return null;
              return { label: (element.textContent ?? "").trim(), background: getComputedStyle(element).backgroundColor };
            };
            return {
              claimed: read("board-row-state-812"),
              blocked: read("board-row-state-814"),
              completed: read("board-row-state-818"),
            };
          });
          check(item, states.claimed?.label === "已认领", `${width}/${theme}: claimed badge reads 已认领`);
          check(item, states.blocked?.label === "待回复", `${width}/${theme}: blocked badge reads 待回复`);
          check(item, states.completed?.label === "已完成", `${width}/${theme}: completed badge reads 已完成`);
          check(
            item,
            states.claimed.background !== states.completed.background,
            `${width}/${theme}: claimed (info) does not reuse completed's success tint`,
          );
          check(
            item,
            states.blocked.background !== states.claimed.background,
            `${width}/${theme}: blocked (warning) does not reuse claimed's info tint`,
          );
          await screenshot(page, `04-state-tokens-${width}-${theme}`, item, width, theme);
        } finally {
          await page.close();
        }
      }

      // ---- 5. Sync switch: on, confirm, rollback, disabled --------------
      {
        const item = 5;
        const checked = async (page) => {
          const value = await page.getByTestId("board-sync-enabled-switch").first().getAttribute("aria-checked");
          return value;
        };
        const page = await openScene({ scenario: "success", width, height, theme });
        try {
          await page.getByTestId("board-view-sync").click();
          await page.waitForSelector('[data-testid="board-sync-enabled-switch"]', { timeout: 20_000 });
          check(item, (await checked(page)) === "true", `${width}/${theme}: sync switch starts on`);
          await screenshot(page, `05a-switch-on-${width}-${theme}`, item, width, theme);
          await page.getByTestId("board-sync-enabled-switch").click();
          await page.waitForSelector('[data-testid="board-sync-disable-dialog"]', { state: "visible", timeout: 20_000 });
          await sleep(400);
          await screenshot(page, `05b-switch-confirm-${width}-${theme}`, item, width, theme);
          await page.getByRole("button", { name: "保持启用", exact: true }).click();
          await page.waitForSelector('[data-testid="board-sync-disable-dialog"]', { state: "detached", timeout: 20_000 });
          check(item, (await checked(page)) === "true", `${width}/${theme}: cancelling keeps the switch on`);
        } finally {
          await page.close();
        }

        const refused = await openScene({ scenario: "sync-switch-error", width, height, theme });
        try {
          await refused.getByTestId("board-view-sync").click();
          await refused.waitForSelector('[data-testid="board-sync-enabled-switch"]', { timeout: 20_000 });
          await refused.getByTestId("board-sync-enabled-switch").click();
          await refused.waitForSelector('[data-testid="board-sync-disable-dialog"]', { state: "visible", timeout: 20_000 });
          await refused.getByRole("button", { name: "停用同步", exact: true }).click();
          await refused.waitForSelector('[data-testid="board-sync-switch-error"]', { timeout: 20_000 });
          const text = await refused.evaluate(() => document.body.innerText);
          check(item, text.includes("已恢复原状态"), `${width}/${theme}: a refused write explains the rollback`);
          check(item, (await checked(refused)) === "true", `${width}/${theme}: a refused write restores the checked state`);
          await screenshot(refused, `05c-switch-rollback-${width}-${theme}`, item, width, theme);
        } finally {
          await refused.close();
        }

        const off = await openScene({ scenario: "sync-disabled", width, height, theme });
        try {
          await off.waitForSelector('[data-testid="board-sync-enabled-switch"]', { timeout: 20_000 });
          check(item, (await checked(off)) === "false", `${width}/${theme}: the sync_disabled face shows the switch off`);
          await screenshot(off, `05d-switch-disabled-${width}-${theme}`, item, width, theme);
          await off.getByTestId("board-sync-enabled-switch").click();
          await off.waitForSelector('[data-testid="board-sync-entry-slack"]', { timeout: 20_000 });
          check(item, (await checked(off)) === "true", `${width}/${theme}: enabling from the disabled face turns sync on`);
          await screenshot(off, `05e-switch-enabled-${width}-${theme}`, item, width, theme);
        } finally {
          await off.close();
        }
      }

      // ---- 6. Read failures never claim a write may have landed ---------
      {
        const item = 6;
        for (const [scenario, errorID, shot] of [
          ["sync-error", "board-sync-error", `06a-sync-read-error-${width}-${theme}`],
          ["automation-error", "board-automation-error", `06b-automation-read-error-${width}-${theme}`],
        ]) {
          const page = await openScene({ scenario, width, height, theme });
          try {
            await page.waitForSelector(`[data-testid="${errorID}"]`, { timeout: 20_000 });
            const text = await page.evaluate(() => document.body.innerText);
            check(item, text.includes("没能读到这一页"), `${width}/${theme} ${scenario}: the read-failure title is used`);
            check(item, text.includes("没有写入任何内容"), `${width}/${theme} ${scenario}: the copy says nothing was written`);
            check(item, !text.includes("可能已经写入"), `${width}/${theme} ${scenario}: write-uncertainty copy is absent`);
            await screenshot(page, shot, item, width, theme);
          } finally {
            await page.close();
          }
        }
      }
    }
  }
} catch (error) {
  failure = error instanceof Error ? error.message : String(error);
  console.error(`FAIL ${failure}`);
} finally {
  await browser.close();
  await new Promise((resolveServer) => server.close(resolveServer));
  serverState.stopped = true;
  let portOutput = "no listener";
  try {
    portOutput = execFileSync("lsof", ["-nP", `-iTCP:${PORT}`, "-sTCP:LISTEN"], { encoding: "utf8" }).trim() || "no listener";
  } catch {
    portOutput = "no listener";
  }
  writeFileSync(join(OUT, "port-after.txt"), JSON.stringify({ ...serverState, output: portOutput }, null, 2));

  // Coverage is derived: six items × two viewports × two themes. A cell is
  // covered when at least one screenshot was recorded for it.
  const ITEMS = [
    { id: 1, title: "State tabs: 5 primary + 5 sub-chips", requirement: "DESIGN §4.1.3: five primary tabs; five sub-chips while 打开 is selected; deep links keep the concrete state." },
    { id: 2, title: "Quiet 403 header", requirement: "DESIGN §8.1: a sync/automation board.manage denial shows only the permission card — no header, live badge, refresh or view tabs." },
    { id: 3, title: "New-task Sheet size", requirement: "DESIGN §4.1.8: 480px right panel on desktop; 390 full-screen (100vh, radius 0) with a fixed footer." },
    { id: 4, title: "State tone/icon tokens", requirement: "DESIGN §3.3: claimed = info + play, blocked = warning + message, ready = default + inbox; colour is never the only channel." },
    { id: 5, title: "Sync enable/disable switch", requirement: "DESIGN §4.4.2: a real board.sync.enabled switch; disabling confirms; a refused write rolls back and keeps the old state; the disabled face can re-enable." },
    { id: 6, title: "Read-error copy", requirement: "DESIGN §4.4.4/§8.2: read failures say the read failed and nothing was written; the write-uncertainty copy never appears." },
  ];
  const cells = [];
  for (const item of ITEMS) {
    for (const { width } of VIEWPORTS) {
      for (const theme of THEMES) {
        const files = captures.filter((entry) => entry.item === item.id && entry.width === width && entry.theme === theme);
        cells.push({ item: item.id, width, theme, files: files.map((entry) => entry.name), covered: files.length > 0 });
      }
    }
  }
  const uncovered = cells.filter((cell) => !cell.covered);
  const duration = new Date().toISOString();
  const summary = {
    issue: 197,
    change: "keel-197-board-p1",
    sourceHead,
    branch,
    capturedAt: duration,
    package: packageInfo,
    assertions,
    captures,
    cells,
    uncovered: uncovered.length,
    failure,
  };
  writeFileSync(join(OUT, "summary.json"), JSON.stringify(summary, null, 2));

  const statusBadge = failure ? `<span class="badge fail">FAILED</span>` : `<span class="badge pass">PASS</span>`;
  const coverageBadge =
    uncovered.length === 0
      ? `<span class="badge pass">${cells.length}/${cells.length} cells</span> <span class="badge pass">UNCOVERED 0</span>`
      : `<span class="badge fail">${cells.length - uncovered.length}/${cells.length} cells</span> <span class="badge fail">UNCOVERED ${uncovered.length}</span>`;
  const itemSections = ITEMS.map((item) => {
    const itemCells = cells.filter((cell) => cell.item === item.id);
    const rows = itemCells
      .map((cell) => {
        const files = cell.files.length ? cell.files.map((name) => `<a href="shots/${esc(name)}.png"><code>${esc(name)}</code></a>`).join("<br>") : `<span class="miss">missing</span>`;
        return `<tr class="${cell.covered ? "pass" : "fail"}"><td>${cell.width}×${cell.width === 1280 ? 900 : 844}</td><td>${cell.theme}</td><td>${cell.covered ? "PASS" : "UNCOVERED"}</td><td>${files}</td></tr>`;
      })
      .join("\n");
    const itemAssertions = assertions.filter((entry) => entry.item === item.id);
    const gallery = itemCells
      .flatMap((cell) => cell.files)
      .map(
        (name) => `<figure><a href="shots/${esc(name)}.png"><img src="shots/${esc(name)}.png" alt="${esc(name)}" loading="lazy"></a><figcaption><code>${esc(name)}</code></figcaption></figure>`,
      )
      .join("\n");
    return `<section id="item-${item.id}">
  <h2>${item.id}. ${esc(item.title)} ${itemCells.every((cell) => cell.covered) ? `<span class="badge pass">COVERED</span>` : `<span class="badge fail">UNCOVERED</span>`}</h2>
  <p class="req">${esc(item.requirement)}</p>
  <table><thead><tr><th>Viewport</th><th>Theme</th><th>Status</th><th>Evidence</th></tr></thead><tbody>${rows}</tbody></table>
  <p class="muted">${itemAssertions.length} measured assertions: ${esc(itemAssertions.map((entry) => entry.statement).join(" · "))}</p>
  <div class="gallery">${gallery}</div>
</section>`;
  }).join("\n");

  const html = `<!doctype html><meta charset="utf-8"><title>Keel #197 Board P1 conformance evidence</title><style>
body{font:15px system-ui;max-width:1280px;margin:32px auto;padding:0 20px;background:#f4f2ed;color:#222}
h1{margin-bottom:4px}h2{margin-top:0}code{background:#eee;padding:1px 4px;overflow-wrap:anywhere}
table{border-collapse:collapse;width:100%;margin:12px 0}td,th{border-bottom:1px solid #bbb;padding:7px;text-align:left;vertical-align:top}
th{background:#e9e5da}.badge{display:inline-block;padding:2px 9px;border-radius:999px;font-weight:700;font-size:13px}
.pass{background:#d9ead3}.fail{background:#f4cccc}.miss{color:#a00;font-weight:700}
section{margin:40px 0;border-top:1px solid #ccc;padding-top:20px}.req{font-weight:600}.muted{color:#555;font-size:13px}
.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}figure{margin:0}img{width:100%;border:1px solid #ccc}
tr.fail td{background:#fdd}tr.pass td{background:#f7fff2}a{color:#1a5fb4}
</style>
<h1>Keel #197 — Board P1 conformance evidence</h1>
<p>${statusBadge} ${coverageBadge}</p>
<p>Source head <code>${esc(sourceHead)}</code> · branch <code>${esc(branch)}</code> · captured <code>${esc(duration)}</code>. Every screenshot is a real render of the packaged board harness at the stated viewport, theme and scenario; theme and locale were restored through the app's own device-store keys.</p>
<p>Package <code>${esc(packageInfo.path)}</code> · ${packageInfo.files} files · SHA-256 <code>${esc(packageInfo.sha256)}</code> · index <code>${esc(packageInfo.indexSha256)}</code></p>
${failure ? `<p class="fail"><strong>Run failure:</strong> ${esc(failure)}</p>` : ""}
${itemSections}
<p class="muted">Port ${PORT} closed after capture; see <code>port-after.txt</code>. Generated by <code>evidence/capture.mjs</code>; nothing in this report is hand-written.</p>`;
  writeFileSync(join(OUT, "report.html"), html);
  console.log(`report: ${join(OUT, "report.html")} · UNCOVERED ${uncovered.length}${failure ? " · FAILED" : ""}`);
  if (failure || uncovered.length > 0) process.exitCode = 1;
}
