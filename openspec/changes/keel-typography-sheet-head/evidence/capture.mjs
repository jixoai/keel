// Capture real before/after renders of every SheetHead route at 1280×900 and
// 390×844 in dark and light. The report and measurements are generated from
// this run only; no image is copied from another change.
//
// Build the packages first (one nsh build at a time):
//   cd web && nsh package --target web -o /tmp/keel-typography-before   # origin/main
//   cd web && nsh package --target web -o /tmp/keel-typography-after    # this branch
//
// Then, from the repository root:
//   node openspec/changes/keel-typography-sheet-head/evidence/capture.mjs
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { extname, join, normalize, relative, resolve, sep } from "node:path";
import { pathToFileURL } from "node:url";

const evidenceRoot = resolve("openspec/changes/keel-typography-sheet-head/evidence");
const repoRoot = resolve(evidenceRoot, "../../../..");
const roots = {
  before: process.env.KEEL_TYPOGRAPHY_BEFORE ?? "/tmp/keel-typography-before/Keel",
  after: process.env.KEEL_TYPOGRAPHY_AFTER ?? "/tmp/keel-typography-after/Keel",
};
const ports = { before: 13701, after: 13702 };
const sourceHead =
  process.env.KEEL_EVIDENCE_HEAD ??
  execFileSync("git", ["-C", repoRoot, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const branch = execFileSync("git", ["-C", repoRoot, "rev-parse", "--abbrev-ref", "HEAD"], {
  encoding: "utf8",
}).trim();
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
const expectedTheme = {
  dark: { background: "rgb(25, 29, 27)", foreground: "rgb(231, 236, 231)" },
  light: { background: "rgb(247, 248, 245)", foreground: "rgb(36, 43, 39)" },
};
const routes = ["bots", "accounts", "teams", "groups", "records", "board"];
const routeMeta = {
  bots: { titleId: "bots-head-title", text: "员工" },
  accounts: { titleId: "accounts-head-title", text: "账号" },
  teams: { titleId: "teams-head-title", text: "团队" },
  groups: { titleId: "groups-head-title", text: "权限组" },
  records: { titleId: "records-head-title", text: "记录" },
  board: { titleId: "board-header-title", text: "任务队列" },
};

/** The title size each build must show; a mismatch fails the capture. */
const expectedTitle = (variant, width, route) => {
  if (route === "board") return { fontSize: 28, lineHeight: 34 };
  if (width <= 767) return { fontSize: 20, lineHeight: 24 };
  return variant === "before" ? { fontSize: 40, lineHeight: 48 } : { fontSize: 28, lineHeight: 34 };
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
function startServer(root, port) {
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    const path = normalize(decodeURIComponent(url.pathname));
    if (path.includes("..")) return response.writeHead(403).end();
    let file = join(root, path);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(file, "index.html");
    if (!existsSync(file)) file = join(root, "index.html");
    response.writeHead(200, {
      "content-type": contentTypes[extname(file)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    response.end(readFileSync(file));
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

const click = async (page, testID) => {
  const target = page.getByTestId(testID);
  await target.waitFor({ state: "visible", timeout: 20_000 });
  await target.click();
};

async function openManagement(page, mobile, chapter) {
  await click(page, mobile ? "books-mobile-settings" : "books-settings");
  await page.waitForSelector('[data-testid="settings-page"]', { timeout: 20_000 });
  await click(page, "settings-section-general");
  await page.waitForSelector('[data-testid="settings-chapters"]', { timeout: 20_000 });
  await click(page, `books-chapter-${chapter}`);
}

async function openRoute(page, route, mobile) {
  if (route === "bots" || route === "teams" || route === "board") {
    await click(page, `books-${mobile ? "tab" : "chapter"}-${route}`);
    await page.waitForSelector(`[data-testid="${route === "board" ? "board-page" : `${route}-head`}"]`, {
      timeout: 20_000,
    });
    if (route === "board") {
      await page.waitForSelector('[data-testid="board-row-812"]', { timeout: 20_000 });
    }
    await page.waitForSelector(`[data-testid="${routeMeta[route].titleId}"]`, { timeout: 20_000 });
    return;
  }
  await openManagement(page, mobile, route === "records" ? "records" : "identity");
  if (route === "accounts") {
    await page.waitForSelector('[data-testid="accounts-head"]', { timeout: 20_000 });
  } else if (route === "groups") {
    await page.waitForSelector('[data-testid="identity-segment"]', { timeout: 20_000 });
    await click(page, "identity-segment-groups");
    await page.waitForSelector('[data-testid="groups-head"]', { timeout: 20_000 });
  } else {
    await page.waitForSelector('[data-testid="records-head"]', { timeout: 20_000 });
  }
  await page.waitForSelector(`[data-testid="${routeMeta[route].titleId}"]`, { timeout: 20_000 });
}

async function waitForTheme(page, theme) {
  const expected = expectedTheme[theme];
  await page.waitForFunction(
    (background) => {
      const shell = document.querySelector('[data-testid="books-shell"]');
      return Boolean(shell) && getComputedStyle(shell).backgroundColor === background;
    },
    expected.background,
    { timeout: 12_000 },
  );
}

/** Measure the visible title leaf: the inner span, not its wrapper. */
const measure = (page, titleId) =>
  page.evaluate((id) => {
    const root = document.querySelector(`[data-testid="${id}"]`);
    if (!root) return null;
    const compact = (value) => (value ?? "").replace(/\s+/g, " ").trim();
    const text = compact(root.textContent);
    const elements = [root, ...root.querySelectorAll("span")];
    const leaves = elements.filter((element) => compact(element.textContent) === text);
    const read = (element) => {
      const style = getComputedStyle(element);
      const rect = element.getBoundingClientRect();
      return {
        tag: element.tagName,
        text: compact(element.textContent),
        fontSize: style.fontSize,
        lineHeight: style.lineHeight,
        fontWeight: style.fontWeight,
        color: style.color,
        rect: {
          x: rect.x,
          y: rect.y,
          width: rect.width,
          height: rect.height,
          right: rect.right,
          bottom: rect.bottom,
        },
      };
    };
    const candidates = leaves.map(read);
    // The visible leaf is the one that actually paints the type: the largest
    // computed font in the title subtree. The wrapper's 16px default is never it.
    const leaf = [...candidates].sort((a, b) => parseFloat(b.fontSize) - parseFloat(a.fontSize))[0] ?? read(root);
    const shell = document.querySelector('[data-testid="books-shell"]');
    return {
      titleId: id,
      text,
      leaf,
      candidates,
      viewport: { width: innerWidth, height: innerHeight },
      scrollWidth: document.documentElement.scrollWidth,
      horizontalOverflow: document.documentElement.scrollWidth > innerWidth,
      shellBackground: shell ? getComputedStyle(shell).backgroundColor : "",
    };
  }, titleId);

try {
  await startServer(roots.before, ports.before);
  await startServer(roots.after, ports.after);

  for (const variant of ["before", "after"]) {
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const route of routes) {
          const page = await newPage(width, height, theme);
          try {
            await page.goto(`http://127.0.0.1:${ports[variant]}/?fixture=1`, { waitUntil: "domcontentloaded" });
            await page.waitForTimeout(900);
            await openRoute(page, route, width <= 767);
            await waitForTheme(page, theme);
            await page.waitForTimeout(350);
            const measured = await measure(page, routeMeta[route].titleId);
            if (!measured) throw new Error(`Title ${routeMeta[route].titleId} missing`);
            if (measured.text !== routeMeta[route].text) {
              throw new Error(`Title text mismatch: ${measured.text} !== ${routeMeta[route].text}`);
            }
            const fontSize = parseFloat(measured.leaf.fontSize);
            const lineHeight = parseFloat(measured.leaf.lineHeight);
            const expected = expectedTitle(variant, width, route);
            if (fontSize !== expected.fontSize || lineHeight !== expected.lineHeight) {
              throw new Error(
                `${variant} ${width} ${theme} ${route}: title ${fontSize}/${lineHeight}, expected ${expected.fontSize}/${expected.lineHeight}`,
              );
            }
            if (measured.horizontalOverflow) {
              throw new Error(`Horizontal overflow: ${variant} ${width} ${theme} ${route}`);
            }
            if (
              measured.leaf.rect.width <= 0 ||
              measured.leaf.rect.height <= 0 ||
              measured.leaf.rect.right > width + 1 ||
              measured.leaf.rect.left < -1 ||
              measured.leaf.rect.bottom > height + 1
            ) {
              throw new Error(`Title clipped: ${variant} ${width} ${theme} ${route} ${JSON.stringify(measured.leaf.rect)}`);
            }
            const foreground = getComputedStyleColor(expectedTheme[theme].foreground);
            if (measured.leaf.color !== foreground) {
              throw new Error(`Title color mismatch: ${measured.leaf.color} !== ${foreground}`);
            }
            const directory = join(evidenceRoot, variant, "shots");
            mkdirSync(directory, { recursive: true });
            const file = join(directory, `${width}-${theme}-${route}.png`);
            await page.screenshot({ path: file, fullPage: false });
            results.push({
              id: `${variant}-${width}-${theme}-${route}`,
              variant,
              route,
              width,
              height,
              theme,
              file: relative(evidenceRoot, file).split(sep).join("/"),
              title: measured,
              expected,
            });
            console.log("CAPTURED", `${variant}-${width}-${theme}-${route}`, `${fontSize}/${lineHeight}`);
          } finally {
            await page.close();
          }
        }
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

  const coverage = [];
  for (const variant of ["before", "after"]) {
    for (const [width, height] of viewports) {
      for (const theme of themes) {
        for (const route of routes) {
          const id = `${variant}-${width}-${theme}-${route}`;
          const result = results.find((row) => row.id === id) ?? null;
          const expected = expectedTitle(variant, width, route);
          coverage.push({
            id,
            variant,
            route,
            width,
            height,
            theme,
            expected,
            captured: Boolean(result),
            actual: result
              ? { fontSize: parseFloat(result.title.leaf.fontSize), lineHeight: parseFloat(result.title.leaf.lineHeight) }
              : null,
            file: result?.file ?? null,
          });
        }
      }
    }
  }
  const uncovered = coverage.filter((entry) => !entry.captured);
  const metadata = {
    change: "keel-typography-sheet-head",
    issue: "#299",
    sourceHead,
    branch,
    capturedAt: new Date().toISOString(),
    captureScript: "openspec/changes/keel-typography-sheet-head/evidence/capture.mjs",
    playwright: { module: playwrightModule, chromium },
    packages,
    ports: receipts,
    requiredCells: coverage.length,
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
        `<tr class="${entry.captured ? "pass" : "miss"}"><td>${esc(entry.variant)}</td><td>${entry.width}×${entry.height}</td><td>${esc(entry.theme)}</td><td>${esc(entry.route)}</td><td>${entry.expected.fontSize}/${entry.expected.lineHeight}</td><td>${entry.actual ? `${entry.actual.fontSize}/${entry.actual.lineHeight}` : "—"}</td><td>${entry.captured ? esc(entry.file) : "UNCOVERED"}</td></tr>`,
    )
    .join("");
  const geometryRows = results
    .map(
      (entry) =>
        `<tr><td>${esc(entry.variant)}</td><td>${entry.width}×${entry.height}</td><td>${esc(entry.theme)}</td><td>${esc(entry.route)}</td><td><code>${esc(entry.title.text)}</code></td><td>${esc(entry.title.leaf.fontSize)} / ${esc(entry.title.leaf.lineHeight)}</td><td>${esc(entry.title.leaf.fontWeight)}</td><td>${esc(entry.title.leaf.color)}</td><td>${esc(entry.title.shellBackground)}</td><td>${entry.title.horizontalOverflow}</td><td>${entry.title.scrollWidth}px</td><td>${esc(entry.file)}</td></tr>`,
    )
    .join("");
  const gallery = results
    .map(
      (entry) =>
        `<figure><img src="${esc(entry.file)}" alt="${esc(entry.variant)} ${entry.width}×${entry.height} ${esc(entry.theme)} ${esc(entry.route)}"><figcaption>${esc(entry.variant)} · ${entry.width}×${entry.height} · ${esc(entry.theme)} · ${esc(entry.route)} · H1 ${esc(entry.title.leaf.fontSize)}/${esc(entry.title.leaf.lineHeight)}<br><code>${esc(entry.file)}</code></figcaption></figure>`,
    )
    .join("");
  const packageRows = Object.entries(packages)
    .map(
      ([name, pkg]) =>
        `<tr><td>${esc(name)}</td><td><code>${esc(pkg.root)}</code></td><td><code>${esc(pkg.sha256)}</code></td><td>${pkg.files}</td></tr>`,
    )
    .join("");
  const html = `<!doctype html><meta charset="utf-8"><title>Keel #299 SheetHead typography evidence</title><style>
body{font:15px system-ui;max-width:1360px;margin:32px auto;padding:0 20px;background:#f4f2ed;color:#222}
table{border-collapse:collapse;width:100%;margin:12px 0}td,th{border-bottom:1px solid #bbb;padding:7px;text-align:left;vertical-align:top}
th{background:#e9e5da}section{margin:36px 0}tr.miss{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px}
img{width:100%;border:1px solid #ccc}figure{margin:0}code{background:#eee;padding:1px 4px;overflow-wrap:anywhere}
.badge{display:inline-block;padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.missbadge{background:#f4cccc}
</style><h1>SheetHead typography evidence — #299</h1>
<p>Source head <code>${esc(sourceHead)}</code> · branch <code>${esc(branch)}</code> · captured <code>${esc(metadata.capturedAt)}</code>. Both packages are real <code>nsh package --target web</code> builds launched with <code>?fixture=1</code>; theme and locale come from the app's own device-store keys. The <code>before</code> package is <code>origin/main cfc52577</code>; the <code>after</code> package is this branch. Every screenshot is a fresh render at the stated viewport and theme.</p>
<p>Coverage: <span class="badge">${metadata.capturedCells}/${metadata.requiredCells} required cells</span> <span class="badge ${uncovered.length ? "missbadge" : ""}">UNCOVERED ${uncovered.length}</span>${failure ? ` <span class="badge missbadge">capture error: ${esc(failure)}</span>` : ""}</p>
<p><strong>Review status:</strong> implementation evidence only. Independent A/B/C review is required and is not claimed by this report.</p>
<section><h2>Builds</h2><table><thead><tr><th>Build</th><th>Path</th><th>Package sha256</th><th>Files</th></tr></thead><tbody>${packageRows}</tbody></table></section>
<section><h2>Coverage matrix</h2><p>A row is UNCOVERED only when its screenshot or measurement is absent. Expected values encode the intended patch: before books desktop 40/48, after books desktop 28/34, phones 20/24, board 28/34 on both widths.</p><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme</th><th>Route</th><th>Expected px/line</th><th>Measured px/line</th><th>File</th></tr></thead><tbody>${coverageRows}</tbody></table></section>
<section><h2>Measured title geometry</h2><p>The measured leaf is the visible title span (the largest computed font in the title subtree), never its 16px wrapper. <code>overflow</code> is <code>documentElement.scrollWidth &gt; innerWidth</code>; a true row failed the capture. Title color and shell background prove both themes rendered.</p><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme</th><th>Route</th><th>H1 text</th><th>Font px / line px</th><th>Weight</th><th>Title color</th><th>Shell background</th><th>Overflow</th><th>Scroll width</th><th>File</th></tr></thead><tbody>${geometryRows}</tbody></table></section>
<section><h2>Screenshots</h2><div class="gallery">${gallery}</div></section>
<section><h2>Process cleanup</h2><p>All capture servers were closed in <code>finally</code>; <code>ports-after.txt</code> records the listener check for ports ${Object.values(ports).join(", ")}.</p><table><thead><tr><th>Port</th><th>After close</th></tr></thead><tbody>${receipts.map((receipt) => `<tr><td>${receipt.port}</td><td><code>${esc(receipt.output)}</code></td></tr>`).join("")}</tbody></table></section>`;
  writeFileSync(join(evidenceRoot, "index.html"), html);
  if (uncovered.length) {
    throw new Error(`UNCOVERED=${uncovered.length}: ${uncovered.map((entry) => entry.id).join(", ")}`);
  }
}

function getComputedStyleColor(rgb) {
  return rgb;
}
