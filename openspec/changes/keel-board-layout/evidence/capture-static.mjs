// Capture the board's before/after geometry, its five states, and the two
// management tabs from real packaged builds. The report and index.html are
// generated from the measurements below; nothing is hand-written.
//
// Build the packages first:
//   cd web && nsh package --target web -o /tmp/keel-296-after
//   cd web && nsh package --target web zz-state-entry.tsx -o /tmp/keel-296-states
//
// Then run from the repository root:
//   node openspec/changes/keel-board-layout/evidence/capture-static.mjs
//
// The before package is the base build kept at /tmp/keel-296-before.
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { extname, join, normalize, relative, resolve, sep } from "node:path";
import { pathToFileURL } from "node:url";

const evidenceRoot = resolve("openspec/changes/keel-board-layout/evidence");
const repoRoot = resolve(evidenceRoot, "../../../..");
const roots = {
  before: process.env.KEEL_EVIDENCE_BEFORE ?? "/tmp/keel-296-before/Keel/Keel",
  after: process.env.KEEL_EVIDENCE_AFTER ?? "/tmp/keel-296-after/Keel",
  states: process.env.KEEL_EVIDENCE_STATES ?? "/tmp/keel-296-states/Keel",
};
const ports = { before: 13696, after: 13699, states: 13700 };
const sourceHead =
  process.env.KEEL_EVIDENCE_HEAD ??
  execFileSync("git", ["-C", repoRoot, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const playwrightModule =
  "/Users/admin/Development/GitHub/gaubee.com/node_modules/.pnpm/playwright@1.61.1/node_modules/playwright/index.mjs";
const chromium =
  "/Users/admin/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const appearanceKey = "nsh:com.fde2e.keel:keel:appearance";
const localeKey = "nsh:com.fde2e.keel:keel:locale";
const viewports = [
  [1280, 900],
  [390, 844],
];
const themes = ["dark", "light"];
const stateScenes = ["loading", "empty", "error", "permission", "success"];
const tabScenes = ["sync", "automation"];
const expectedTheme = {
  dark: { background: "rgb(25, 29, 27)", foreground: "rgb(231, 236, 231)" },
  light: { background: "rgb(247, 248, 245)", foreground: "rgb(36, 43, 39)" },
};
const stateSelector = {
  loading: "board-queue-skeleton",
  empty: "board-queue-empty",
  error: "board-queue-error",
  permission: "board-permission",
  success: "board-row-812",
};

for (const [name, root] of Object.entries(roots)) {
  if (!existsSync(join(root, "index.html"))) throw new Error(`Missing ${name} package: ${root}`);
}
if (!existsSync(playwrightModule) || !existsSync(chromium)) {
  throw new Error(`Missing capture dependency: ${playwrightModule} or ${chromium}`);
}

/** A deterministic digest of every file in a packaged site. */
function hashPackage(root) {
  const files = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) walk(path);
      else files.push(path);
    }
  };
  walk(root);
  files.sort();
  const hash = createHash("sha256");
  for (const file of files) {
    hash.update(relative(root, file).split(sep).join("/"));
    hash.update("\0");
    hash.update(readFileSync(file));
    hash.update("\0");
  }
  return { sha256: hash.digest("hex"), files: files.length };
}

const packages = Object.fromEntries(
  Object.entries(roots).map(([name, root]) => [name, { root, ...hashPackage(root) }]),
);

const contentTypes = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".wasm": "application/wasm",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".webmanifest": "application/manifest+json",
};

const servers = [];
function startServer(root, port, options = {}) {
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    const path = normalize(decodeURIComponent(url.pathname));
    if (path.includes("..")) return response.writeHead(403).end();
    let file = join(root, path);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(file, "index.html");
    if (!existsSync(file)) file = join(root, "index.html");
    let body = readFileSync(file);
    if (options.injectStateParams && file.endsWith("index.html")) {
      const scenario = url.searchParams.get("scenario");
      if (scenario) {
        // The packaged runtime reads #nsh-params as host.params, the same
        // launch-parameter channel the TUI tests use.
        const inject = `<script type="application/json" id="nsh-params">${JSON.stringify({ scenario })}</script>`;
        body = Buffer.from(body.toString("utf8").replace("</body>", `${inject}</body>`));
      }
    }
    response.writeHead(200, {
      "content-type": contentTypes[extname(file)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    response.end(body);
  });
  return new Promise((resolveServer, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => {
      servers.push(server);
      resolveServer(server);
    });
  });
}

const { chromium: playwright } = await import(pathToFileURL(playwrightModule));
const browser = await playwright.launch({ executablePath: chromium, headless: true, args: ["--no-sandbox"] });
const results = [];
let failure = null;

const backgroundOf = (page) =>
  page.evaluate(() => {
    const shell = document.querySelector('[data-testid="books-shell"]');
    return shell ? getComputedStyle(shell).backgroundColor : "";
  });

const readTokens = (page) =>
  page.evaluate(() => {
    const shell = document.querySelector('[data-testid="books-shell"]');
    const title = document.querySelector('[data-testid="board-header-title"]');
    const root = getComputedStyle(document.documentElement);
    return {
      backgroundToken: root.getPropertyValue("--background").trim(),
      background: shell ? getComputedStyle(shell).backgroundColor : "",
      foreground: title ? getComputedStyle(title).color : "",
    };
  });

const measure = (page) =>
  page.evaluate(() => {
    const box = (id) => {
      const element = document.querySelector(`[data-testid="${id}"]`);
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return {
        x: rect.x,
        y: rect.y,
        width: rect.width,
        height: rect.height,
        bottom: rect.bottom,
        right: rect.right,
        visible: element.getClientRects().length > 0,
      };
    };
    const title = [...document.querySelectorAll('[data-testid="board-header"] span')].find((element) =>
      ["Task queue", "任务队列"].includes((element.innerText ?? "").trim()),
    );
    const titleStyle = title ? getComputedStyle(title) : null;
    return {
      page: box("board-page"),
      header: box("board-header"),
      queue: box("board-queue"),
      task: box("board-task-page"),
      context: box("board-context-content"),
      sync: box("board-sync"),
      automation: box("board-automation"),
      permission: box("board-permission"),
      skeleton: box("board-queue-skeleton"),
      empty: box("board-queue-empty"),
      error: box("board-queue-error"),
      titleFontSize: titleStyle?.fontSize ?? null,
      titleLineHeight: titleStyle?.lineHeight ?? null,
      viewport: { width: innerWidth, height: innerHeight },
      horizontalOverflow: document.documentElement.scrollWidth > innerWidth,
    };
  });

async function newPage(width, height, theme) {
  const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
  await page.addInitScript(
    (values) => {
      localStorage.setItem(values.localeKey, "zh-CN");
      localStorage.setItem(values.appearanceKey, values.theme);
    },
    { appearanceKey, localeKey, theme },
  );
  return page;
}

async function waitForTheme(page, theme) {
  const expected = expectedTheme[theme];
  try {
    await page.waitForFunction(
      (background) => {
        const shell = document.querySelector('[data-testid="books-shell"]');
        return shell && getComputedStyle(shell).backgroundColor === background;
      },
      expected.background,
      { timeout: 12_000 },
    );
  } catch {
    // A build whose boot ignores the stored appearance still gets the same
    // theme through its visible control, so the capture is real either way.
    const button = page.getByTestId("system-bar-theme");
    if (!(await button.count())) throw new Error(`Theme did not reach ${theme}: ${await backgroundOf(page)}`);
    if ((await backgroundOf(page)) !== expected.background) await button.click();
    await page.waitForFunction(
      (background) => {
        const shell = document.querySelector('[data-testid="books-shell"]');
        return shell && getComputedStyle(shell).backgroundColor === background;
      },
      expected.background,
      { timeout: 12_000 },
    );
  }
  const tokens = await readTokens(page);
  if (tokens.background !== expected.background) {
    throw new Error(`Theme palette mismatch: ${JSON.stringify({ theme, tokens, expected })}`);
  }
  if (tokens.foreground && tokens.foreground !== expected.foreground) {
    throw new Error(`Theme foreground mismatch: ${JSON.stringify({ theme, tokens, expected })}`);
  }
  return tokens;
}

async function openProductBoard(page, width) {
  const nav = page.getByTestId(width <= 767 ? "books-tab-board" : "books-chapter-board");
  if (await nav.count()) await nav.click();
  await page.waitForSelector('[data-testid="board-page"]', { timeout: 20_000 });
  await page.waitForTimeout(500);
}

const workOf = (measured) =>
  measured.queue ??
  measured.task ??
  measured.sync ??
  measured.automation ??
  measured.error ??
  measured.empty ??
  measured.skeleton ??
  measured.permission;

function metricOf({ id, variant, scene, width, height, theme, file, measured, tokens }) {
  const page = measured.page;
  const work = workOf(measured);
  const share = page && work ? work.height / page.height : null;
  return {
    id,
    variant,
    scene,
    width,
    height,
    theme,
    file,
    page,
    header: measured.header,
    work,
    queue: measured.queue,
    task: measured.task,
    context: measured.context,
    sync: measured.sync,
    automation: measured.automation,
    permission: measured.permission,
    skeleton: measured.skeleton,
    empty: measured.empty,
    error: measured.error,
    workHeight: work?.height ?? null,
    workShare: share,
    permissionShare: measured.permission ? measured.permission.height / height : null,
    titleFontSize: measured.titleFontSize,
    titleLineHeight: measured.titleLineHeight,
    tokens,
    horizontalOverflow: measured.horizontalOverflow,
    viewport: measured.viewport,
  };
}

function record({ variant, scene, width, height, theme, file, measured, tokens }) {
  const metric = metricOf({
    id: `${variant}-${width}-${theme}-${scene}`,
    variant,
    scene,
    width,
    height,
    theme,
    file: relative(evidenceRoot, file).split(sep).join("/"),
    measured,
    tokens,
  });
  results.push(metric);
  console.log("CAPTURED", metric.id, metric.workShare ?? metric.permissionShare ?? "n/a");
}

async function captureProductScene({ variant, port, scene, width, height, theme }) {
  const page = await newPage(width, height, theme);
  try {
    await page.goto(`http://127.0.0.1:${port}/?fixture=1`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(900);
    await openProductBoard(page, width);
    await page.waitForSelector('[data-testid="board-row-812"]', { timeout: 20_000 });
    if (scene === "task") {
      await page.getByTestId("board-row-812").click();
      await page.waitForSelector('[data-testid="board-task-page"]', { timeout: 20_000 });
    } else if (scene === "sync") {
      await page.getByTestId("board-view-sync").click();
      await page.waitForSelector('[data-testid="board-sync-entry-slack"]', { timeout: 20_000 });
    } else if (scene === "automation") {
      await page.getByTestId("board-view-automation").click();
      await page.waitForSelector('[data-testid="board-automation"]', { timeout: 20_000 });
      await page.waitForTimeout(700);
    }
    const tokens = await waitForTheme(page, theme);
    await page.waitForTimeout(350);
    const measured = await measure(page);
    if (measured.horizontalOverflow) throw new Error(`Horizontal overflow at ${variant} ${width} ${theme} ${scene}`);
    const stateCapture = scene === "sync" || scene === "automation";
    const directory = join(evidenceRoot, variant, stateCapture ? "states" : "shots");
    mkdirSync(directory, { recursive: true });
    const file = join(directory, `${width}-${theme}-${scene}.png`);
    await page.screenshot({ path: file, fullPage: false });
    record({ variant, scene, width, height, theme, file, measured, tokens });
  } finally {
    await page.close();
  }
}

async function captureState({ state, width, height, theme }) {
  const page = await newPage(width, height, theme);
  try {
    await page.goto(`http://127.0.0.1:${ports.states}/?scenario=${state}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(900);
    await page.waitForSelector(`[data-testid="${stateSelector[state]}"]`, { timeout: 20_000 });
    const tokens = await waitForTheme(page, theme);
    await page.waitForTimeout(350);
    const measured = await measure(page);
    if (measured.horizontalOverflow) throw new Error(`Horizontal overflow at state ${state} ${width} ${theme}`);
    const directory = join(evidenceRoot, "after", "states");
    mkdirSync(directory, { recursive: true });
    const file = join(directory, `${width}-${theme}-${state}.png`);
    await page.screenshot({ path: file, fullPage: false });
    record({ variant: "after", scene: state, width, height, theme, file, measured, tokens });
  } finally {
    await page.close();
  }
}

try {
  await startServer(roots.before, ports.before);
  await startServer(roots.after, ports.after);
  await startServer(roots.states, ports.states, { injectStateParams: true });

  for (const variant of ["before", "after"]) {
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const scene of ["queue", "task", "sync", "automation"]) {
          await captureProductScene({ variant, port: ports[variant], scene, width, height, theme });
        }
      }
    }
  }

  for (const [width, height] of viewports) {
    for (const theme of themes) {
      for (const state of stateScenes) {
        await captureState({ state, width, height, theme });
      }
    }
  }
} catch (error) {
  failure = error instanceof Error ? error.message : String(error);
  throw error;
} finally {
  await browser.close();
  await Promise.all(
    servers.map(
      (server) =>
        new Promise((resolveServer) => {
          server.close(resolveServer);
        }),
    ),
  );
  const receipts = [];
  for (const port of Object.values(ports)) {
    try {
      receipts.push({
        capturePid: process.pid,
        port,
        output: execFileSync("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN"], { encoding: "utf8" }).trim(),
      });
    } catch {
      receipts.push({ capturePid: process.pid, port, output: "no listener" });
    }
  }
  writeFileSync(join(evidenceRoot, "ports-after.txt"), JSON.stringify(receipts, null, 2));

  const captured = new Set(results.map((entry) => entry.id));
  const required = [];
  const add = (variant, scene, width, height, theme) =>
    required.push({
      id: `${variant}-${width}-${theme}-${scene}`,
      variant,
      scene,
      width,
      height,
      theme,
    });
  for (const variant of ["before", "after"]) {
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const scene of ["queue", "task"]) add(variant, scene, width, height, theme);
      }
    }
  }
  for (const [width, height] of viewports) {
    for (const theme of themes) {
      for (const state of stateScenes) add("after", state, width, height, theme);
    }
  }
  for (const variant of ["before", "after"]) {
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const scene of tabScenes) add(variant, scene, width, height, theme);
      }
    }
  }
  const coverage = required.map((entry) => {
    const result = results.find((row) => row.id === entry.id) ?? null;
    return { ...entry, file: result?.file ?? null, captured: captured.has(entry.id), workShare: result?.workShare ?? null };
  });
  const uncovered = coverage.filter((entry) => !entry.captured);

  const metadata = {
    change: "keel-board-layout",
    issue: "#296",
    sourceHead,
    branch: execFileSync("git", ["-C", repoRoot, "rev-parse", "--abbrev-ref", "HEAD"], {
      encoding: "utf8",
    }).trim(),
    capturedAt: new Date().toISOString(),
    captureScript: "openspec/changes/keel-board-layout/evidence/capture-static.mjs",
    playwright: { module: playwrightModule, chromium },
    packages,
    ports: receipts,
    requiredCells: required.length,
    capturedCells: coverage.filter((entry) => entry.captured).length,
    uncoveredCells: uncovered.length,
    failure,
  };

  writeFileSync(join(evidenceRoot, "geometry.json"), JSON.stringify({ metadata, coverage, results }, null, 2));

  const esc = (value) =>
    String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;");
  const coverageRows = coverage
    .map(
      (entry) =>
        `<tr class="${entry.captured ? "" : "miss"}"><td>${esc(entry.variant)}</td><td>${entry.width}×${entry.height}</td><td>${esc(entry.theme)}</td><td>${esc(entry.scene)}</td><td>${entry.captured ? esc(entry.file) : "UNCOVERED"}</td><td>${entry.workShare == null ? "—" : entry.workShare.toFixed(3)}</td></tr>`,
    )
    .join("");
  const geometryRows = results
    .map(
      (entry) =>
        `<tr><td>${esc(entry.variant)}</td><td>${entry.viewport.width}×${entry.viewport.height}</td><td>${esc(entry.theme)}</td><td>${esc(entry.scene)}</td><td>${entry.workHeight ?? "—"}</td><td>${entry.workShare == null ? "—" : entry.workShare.toFixed(3)}</td><td>${entry.permissionShare == null ? "—" : entry.permissionShare.toFixed(3)}</td><td>${entry.horizontalOverflow}</td><td>${esc(entry.titleFontSize ?? "—")} / ${esc(entry.titleLineHeight ?? "—")}</td><td>${esc(entry.tokens.background)}</td><td>${esc(entry.file)}</td></tr>`,
    )
    .join("");
  const gallery = results
    .map(
      (entry) =>
        `<figure><img src="${esc(entry.file)}" alt="${esc(entry.variant)} ${entry.viewport.width}×${entry.viewport.height} ${esc(entry.theme)} ${esc(entry.scene)}"><figcaption>${esc(entry.variant)} · ${entry.viewport.width}×${entry.viewport.height} · ${esc(entry.theme)} · ${esc(entry.scene)}<br><code>${esc(entry.file)}</code></figcaption></figure>`,
    )
    .join("");
  const packageRows = Object.entries(packages)
    .map(
      ([name, pkg]) =>
        `<tr><td>${esc(name)}</td><td><code>${esc(pkg.root)}</code></td><td><code>${esc(pkg.sha256)}</code></td><td>${pkg.files}</td></tr>`,
    )
    .join("");
  const html = `<!doctype html><meta charset="utf-8"><title>Keel #296 Board layout evidence</title><style>
body{font:15px system-ui;max-width:1280px;margin:32px auto;padding:0 20px;background:#f4f2ed;color:#222}
table{border-collapse:collapse;width:100%;margin:12px 0}td,th{border-bottom:1px solid #bbb;padding:7px;text-align:left;vertical-align:top}
th{background:#e9e5da}section{margin:36px 0}tr.miss{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}
img{width:100%;border:1px solid #ccc}figure{margin:0}code{background:#eee;padding:1px 4px;overflow-wrap:anywhere}
.badge{display:inline-block;padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.missbadge{background:#f4cccc}
</style><h1>Board layout evidence — #296</h1>
<p>Source head <code>${esc(sourceHead)}</code> · branch <code>${esc(metadata.branch)}</code> · captured <code>${esc(metadata.capturedAt)}</code>. Static packages were launched with <code>?fixture=1</code> (product) or <code>?scenario=&lt;state&gt;</code> through the runtime's <code>#nsh-params</code> launch parameters (harness). Theme and locale were restored through the app's own device-store keys; every screenshot is a real render at the stated viewport, theme and state.</p>
<p>Coverage: <span class="badge">${metadata.capturedCells}/${metadata.requiredCells} required cells</span> <span class="badge ${uncovered.length ? "missbadge" : ""}">UNCOVERED ${uncovered.length}</span>${failure ? ` <span class="badge missbadge">capture error: ${esc(failure)}</span>` : ""}</p>
<section><h2>Builds</h2><table><thead><tr><th>Build</th><th>Path</th><th>Package sha256</th><th>Files</th></tr></thead><tbody>${packageRows}</tbody></table>
<p><code>before</code> is the base build at <code>origin/main 49632345</code>; <code>after</code> and <code>states</code> were built from <code>${esc(sourceHead)}</code>. The digest covers every file of the packaged site, sorted by relative path.</p></section>
<section><h2>Coverage matrix</h2><p>Queue/task rows cover before and after; loading/empty/error/permission/success and the sync/automation tabs are after captures (the before tabs are kept as a regression reference). A row is UNCOVERED only when its screenshot is absent.</p><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme</th><th>Scene/state</th><th>File</th><th>Work share</th></tr></thead><tbody>${coverageRows}</tbody></table></section>
<section><h2>Geometry</h2><p>Work share is the work surface's height divided by the page height (permission has no page: its share is the permission face's height over the viewport). <code>overflow</code> is <code>documentElement.scrollWidth &gt; innerWidth</code>; a true row would have failed the capture.</p><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme</th><th>Scene/state</th><th>Work px</th><th>Work share</th><th>Permission share</th><th>Overflow</th><th>Title px/line</th><th>Shell background</th><th>File</th></tr></thead><tbody>${geometryRows}</tbody></table></section>
<section><h2>Screenshots</h2><div class="gallery">${gallery}</div></section>
<section><h2>Whole-app visual walkthrough</h2><ul><li><code>/board</code> — queue, task, sync and automation captured after at 1280×900 and 390×844 in light and dark; queue/task also before.</li><li><code>/settings</code>, <code>/plugins</code>, device management — not part of this layout fix's evidence matrix and not claimed by this report.</li></ul></section>
<section><h2>Process cleanup</h2><p>All capture servers were closed in <code>finally</code>; <code>ports-after.txt</code> records the listener check for ports ${Object.values(ports).join(", ")}.</p><table><thead><tr><th>Port</th><th>After close</th></tr></thead><tbody>${receipts.map((receipt) => `<tr><td>${receipt.port}</td><td><code>${esc(receipt.output)}</code></td></tr>`).join("")}</tbody></table></section>`;
  writeFileSync(join(evidenceRoot, "index.html"), html);
}
