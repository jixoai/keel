#!/usr/bin/env node
// Visual evidence for issue #325 (change keel-icon-image-storage).
//
// Serves one REAL packaged web build with a loopback static server and drives
// it with Playwright + Chromium in `?fixture=1`. The task thread's Bot actor
// mark must draw the stored image (fixture bytes for the actor's
// `/v1/files/<id>` reference) while the human root mark keeps the letter
// fallback; every claim is measured from the live DOM, never declared.
//
// Build the package first (one nsh process at a time):
//   cd web && nsh package --target web -o /tmp/keel-325-app
//
// Then from the repository root:
//   node openspec/changes/keel-icon-image-storage/evidence/board-actors/capture.mjs \
//     --package /tmp/keel-325-app/Keel
//
// The script writes shots/, summary.json and index.html under this directory,
// exits non-zero when an assertion fails, and always closes its server and
// browser. It binds an ephemeral loopback port (no registered port is held).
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
const PACKAGE = resolve(arg("package", "/tmp/keel-325-app/Keel"));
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
const SHOT_KINDS = ["task", "reply"];
const TASK = "812";
const BOT_REPLY = "8122";

const sourceHead = execFileSync("git", ["-C", ROOT, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const branch = execFileSync("git", ["-C", ROOT, "rev-parse", "--abbrev-ref", "HEAD"], { encoding: "utf8" }).trim();
const dirtyApp = execFileSync("git", ["-C", ROOT, "status", "--porcelain", "--", "web", "internal"], { encoding: "utf8" }).trim();
if (dirtyApp) {
  console.error(`refusing to bind evidence: the app tree is dirty:\n${dirtyApp}`);
  process.exit(2);
}
if (!existsSync(join(PACKAGE, "index.html"))) {
  console.error(`no packaged build at ${PACKAGE}; run: cd web && nsh package --target web -o /tmp/keel-325-app`);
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
  const entries = files.map((file) => ({
    path: relative(root, file).split(sep).join("/"),
    size: statSync(file).size,
    sha256: sha256File(file),
  }));
  const manifest = entries.map((entry) => `${entry.sha256}  ${entry.path}`).join("\n") + "\n";
  return {
    path: root,
    files: entries.length,
    indexSha256: sha256File(join(root, "index.html")),
    sha256: sha256(Buffer.from(manifest)),
    entries,
  };
}
const packageInfo = hashPackage(PACKAGE);
writeFileSync(join(OUT, "package-manifest.json"), JSON.stringify(packageInfo, null, 2) + "\n");
const packageSummary = {
  path: packageInfo.path,
  files: packageInfo.files,
  indexSha256: packageInfo.indexSha256,
  sha256: packageInfo.sha256,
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
  ".webmanifest": "application/manifest+json",
};

const server = createServer((request, response) => {
  try {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    const requested = normalize(decodeURIComponent(url.pathname));
    const relativePath = requested === "/" ? "index.html" : requested.replace(/^\/+/, "");
    let file = join(PACKAGE, relativePath);
    if (!file.startsWith(PACKAGE + sep) && file !== PACKAGE) {
      response.writeHead(403);
      response.end("forbidden");
      return;
    }
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(PACKAGE, "index.html");
    response.writeHead(200, {
      "content-type": MIME[extname(file)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    response.end(readFileSync(file));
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

let browser = null;
let listening = false;
const captures = [];
const assertions = [];
let failure = null;
try {
  await new Promise((done, fail) => {
    server.once("error", fail);
    server.listen(0, "127.0.0.1", () => {
      listening = true;
      done();
    });
  });
  const PORT = server.address().port;
  const base = `http://127.0.0.1:${PORT}`;

  const { chromium } = await import(pathToFileURL(PLAYWRIGHT));
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });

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

  async function openScene({ width, height, theme }) {
    const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
    await page.addInitScript(
      (values) => {
        localStorage.setItem(values.appearanceKey, values.theme);
        localStorage.setItem(values.localeKey, "zh-CN");
      },
      { appearanceKey: APPEARANCE_KEY, localeKey: LOCALE_KEY, theme },
    );
    await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded" });
    const chapter = width <= 767 ? "books-tab-board" : "books-chapter-board";
    await page.getByTestId(chapter).click({ timeout: 20_000 });
    await page.waitForSelector('[data-testid="board-page"]', { timeout: 20_000 });
    await waitForTheme(page, theme);
    await page.getByTestId(`board-row-${TASK}`).click({ timeout: 20_000 });
    await page.waitForSelector('[data-testid="board-task-page"]', { timeout: 20_000 });
    await page.waitForSelector(`[data-testid="board-reply-${BOT_REPLY}"]`, { timeout: 20_000 });
    await sleep(300);
    return page;
  }

  async function screenshot(page, name, item, width, theme) {
    const file = join(SHOTS, `${name}.png`);
    await page.screenshot({ path: file, fullPage: false });
    captures.push({ item, name, width, theme, file: relative(OUT, file).split(sep).join("/") });
    console.log(`CAPTURED ${name}`);
  }

  function check(item, condition, statement) {
    assert(condition, statement);
    assertions.push({ item, statement, ok: true });
  }

  const failures = [];
  for (const theme of THEMES) {
    for (const viewport of VIEWPORTS) {
      const page = await openScene({ ...viewport, theme });
      try {
        const image = page.locator(`[data-testid="board-reply-${BOT_REPLY}"] [data-testid="board-actor-avatar"]`);
        const initialsInReply = page.locator(
          `[data-testid="board-reply-${BOT_REPLY}"] [data-testid="board-actor-avatar-initials"]`,
        );
        const initialsInRoot = page.locator('[data-testid="board-thread-root"] [data-testid="board-actor-avatar-initials"]');
        const imageInRoot = page.locator('[data-testid="board-thread-root"] [data-testid="board-actor-avatar"]');
        check("bot actor image", (await image.count()) === 1, `${theme}/${viewport.width}: the Bot reply mark is the stored image`);
        check("bot actor image visible", await image.first().isVisible(), `${theme}/${viewport.width}: the image is visible`);
        check("bot actor no initials", (await initialsInReply.count()) === 0, `${theme}/${viewport.width}: the Bot reply has no letter fallback`);
        check("root initials", (await initialsInRoot.count()) === 1, `${theme}/${viewport.width}: the human root keeps the letter fallback`);
        check("root no image", (await imageInRoot.count()) === 0, `${theme}/${viewport.width}: the human root has no image`);

        const mark = await page
          .locator(`[data-testid="board-reply-${BOT_REPLY}"] [data-testid="board-actor-mark"]`)
          .boundingBox();
        check("mark footprint", !!mark && Math.round(mark.width) === 24 && Math.round(mark.height) === 24, `${theme}/${viewport.width}: the image mark is 24x24`);
        const initialsMark = await page
          .locator('[data-testid="board-thread-root"] [data-testid="board-actor-mark"]')
          .boundingBox();
        check(
          "equal footprint",
          !!mark && !!initialsMark && Math.round(mark.width) === Math.round(initialsMark.width),
          `${theme}/${viewport.width}: image and letter marks share the sm footprint`,
        );

        const paint = await image.first().evaluate((node) => {
          const img = node.tagName === "IMG" ? node : node.querySelector("img");
          return img ? { complete: img.complete, naturalWidth: img.naturalWidth, src: img.src } : null;
        });
        check("image bytes paint", !!paint && paint.complete && paint.naturalWidth > 0, `${theme}/${viewport.width}: the stored image bytes load`);
        check(
          "image src",
          !!paint && /^data:image\/svg\+xml/.test(paint.src),
          `${theme}/${viewport.width}: the fixture stored image resolves to its bytes`,
        );

        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        check("no horizontal overflow", overflow <= 1, `${theme}/${viewport.width}: no horizontal overflow (${overflow}px)`);
        check(
          "reply text",
          await page.locator(`[data-testid="board-reply-${BOT_REPLY}"]`).innerText().then((text) => text.includes("已加防抖和幂等键，正在压测。")),
          `${theme}/${viewport.width}: the Bot reply text is readable`,
        );

        await screenshot(page, `task-812-${theme}-${viewport.width}`, "task actor marks", viewport.width, theme);
        await page.locator(`[data-testid="board-reply-${BOT_REPLY}"]`).scrollIntoViewIfNeeded();
        await sleep(150);
        await screenshot(page, `reply-8122-${theme}-${viewport.width}`, "thread bot reply mark", viewport.width, theme);
      } catch (error) {
        failures.push(`${theme}/${viewport.width}: ${error.message}`);
      } finally {
        await page.close();
      }
    }
  }
  if (failures.length) throw new Error(failures.join("\n"));
} catch (error) {
  failure = error;
} finally {
  if (browser) await browser.close().catch(() => {});
  if (listening) await new Promise((done) => server.close(done));
}

const expectedShots = THEMES.length * VIEWPORTS.length * SHOT_KINDS.length;
const uncovered = expectedShots - captures.length;
const summary = {
  issue: 325,
  change: "keel-icon-image-storage",
  sourceHead,
  branch,
  package: packageSummary,
  packageCommand: "cd web && nsh package --target web -o /tmp/keel-325-app",
  fixtureUrl: "http://127.0.0.1:<ephemeral>/?fixture=1",
  scenes: THEMES.flatMap((theme) =>
    VIEWPORTS.map((viewport) => ({
      theme,
      width: viewport.width,
      height: viewport.height,
      task: TASK,
      botReply: BOT_REPLY,
      shots: SHOT_KINDS,
    })),
  ),
  captures,
  assertions,
  failures: failure ? [failure.message] : [],
  expectedShots,
  uncovered,
  passed: !failure && uncovered === 0,
  generatedAt: new Date().toISOString(),
};
writeFileSync(join(OUT, "summary.json"), JSON.stringify(summary, null, 2) + "\n");

const rows = captures
  .map(
    (capture) => `<figure>
  <a href="${esc(capture.file)}"><img src="${esc(capture.file)}" alt="${esc(capture.name)}"></a>
  <figcaption><code>${esc(capture.name)}</code> · ${capture.width}px · ${esc(capture.theme)}</figcaption>
</figure>`,
  )
  .join("\n");
const checks = assertions
  .map((assertion) => `<li><strong>${esc(assertion.item)}</strong>: ${esc(assertion.statement)}</li>`)
  .join("\n");
writeFileSync(
  join(OUT, "index.html"),
  `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<title>#325 board actor avatars · evidence</title>
<style>
body{font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:32px;max-width:1180px;color:#111}
h1{font-size:22px;margin:0 0 8px} h2{font-size:17px;margin:28px 0 10px}
code{background:#f2f3f5;padding:1px 4px;border-radius:4px}
.meta,.checks{background:#f7f8f9;border:1px solid #e5e7eb;border-radius:10px;padding:14px 18px}
.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:18px}
figure{margin:0;border:1px solid #e5e7eb;border-radius:10px;overflow:hidden;background:#fff}
figure img{display:block;width:100%;height:auto}
figcaption{padding:8px 10px;color:#555;font-size:12px}
.status{padding:8px 12px;border-radius:8px;display:inline-block;font-weight:600}
.pass{background:#e7f6ec;color:#116329}.fail{background:#fdecec;color:#8a1f1f}
ul{padding-left:20px;margin:8px 0}
</style></head><body>
<h1>#325 · Board actor avatars draw the stored image</h1>
<p class="status ${summary.passed ? "pass" : "fail"}">${summary.passed ? "PASS" : "FAIL"} · UNCOVERED=${uncovered} · ${captures.length}/${expectedShots} screenshots</p>
<div class="meta">
<p>Code head <code>${esc(sourceHead)}</code> · branch <code>${esc(branch)}</code> · generated <code>${esc(summary.generatedAt)}</code></p>
<p>Package <code>${esc(packageInfo.path)}</code> · ${packageInfo.files} files · index sha256 <code>${esc(packageInfo.indexSha256)}</code> · build <code>${esc(summary.packageCommand)}</code></p>
<p>Every shot is a live DOM render of the packaged <code>?fixture=1</code> app at the stated viewport and appearance. The fixture Bot actor carries a real stored image; the human root keeps the letter fallback. Measured, not declared: image node present/visible, no letter fallback on the Bot reply, 24×24 mark, image bytes loaded, no horizontal overflow.</p>
<p>Task <code>#${TASK}</code> → Bot reply <code>#${BOT_REPLY}</code>. 1280×900 and 390×844 × dark/light; UNCOVERED is the four-scene × two-shot matrix minus the files actually captured.</p>
</div>
<h2>Screenshots</h2>
<div class="gallery">
${rows}
</div>
<h2>Assertions</h2>
<div class="checks"><ul>
${checks}
</ul></div>
${failure ? `<h2>Failure</h2><pre>${esc(failure.stack || failure.message)}</pre>` : ""}
</body></html>
`,
);
console.log(`${summary.passed ? "PASS" : "FAIL"} · UNCOVERED=${uncovered} · ${captures.length}/${expectedShots} shots · head ${sourceHead}`);
if (!summary.passed) process.exitCode = 1;
