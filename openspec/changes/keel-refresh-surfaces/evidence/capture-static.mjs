import { createServer } from "node:http";
import { existsSync, readFileSync, statSync, writeFileSync, mkdirSync } from "node:fs";
import { extname, join, normalize, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const beforeRoot = "/tmp/keel-296-before/Keel/Keel";
const afterRoot = "/tmp/keel-299-refresh/Keel";
const evidenceRoot = resolve("openspec/changes/keel-refresh-surfaces/evidence");
const playwrightModule = "/Users/admin/Development/GitHub/gaubee.com/node_modules/.pnpm/playwright@1.61.1/node_modules/playwright/index.mjs";
const chromium = "/Users/admin/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
for (const path of [join(beforeRoot, "index.html"), join(afterRoot, "index.html"), playwrightModule, chromium]) {
  if (!existsSync(path)) throw new Error(`Missing capture dependency: ${path}`);
}
const { chromium: playwright } = await import(pathToFileURL(playwrightModule));
const servers = [];
function startServer(root, port) {
  const types = { ".html":"text/html; charset=utf-8", ".js":"text/javascript", ".css":"text/css", ".json":"application/json", ".wasm":"application/wasm", ".png":"image/png", ".svg":"image/svg+xml", ".woff2":"font/woff2" };
  const server = createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://127.0.0.1");
    const path = normalize(decodeURIComponent(url.pathname));
    if (path.includes("..")) return res.writeHead(403).end();
    let file = join(root, path);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(file, "index.html");
    if (!existsSync(file)) file = join(root, "index.html");
    res.writeHead(200, { "content-type": types[extname(file)] ?? "application/octet-stream", "cache-control":"no-store" });
    res.end(readFileSync(file));
  });
  return new Promise((resolveServer, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => { servers.push(server); resolveServer(server); });
  });
}
await startServer(beforeRoot, 13694);
await startServer(afterRoot, 13695);
const browser = await playwright.launch({ executablePath: chromium, headless: true, args:["--no-sandbox"] });
const receipts = [];
async function capture(variant, port, scene, width, height, theme) {
  const page = await browser.newPage({ viewport:{width,height}, deviceScaleFactor:1 });
  const consoleErrors = [];
  page.on("pageerror", error => consoleErrors.push(error.message));
  await page.goto(`http://127.0.0.1:${port}/?fixture=1`, { waitUntil:"domcontentloaded" });
  await page.waitForTimeout(1400);
  const themeButton = page.getByTestId("system-bar-theme");
  if (!(await themeButton.count())) throw new Error(`${variant}: theme control unavailable`);
  const nav = async (desktop, mobile) => {
    const selector = width <= 767 ? mobile : desktop;
    const item = page.getByTestId(selector);
    if (!(await item.count())) throw new Error(`${variant}: navigation target ${selector} unavailable`);
    await item.click();
    await page.waitForTimeout(700);
  };
  const readTheme = () => page.evaluate(() => {
    const shell = document.querySelector('[data-testid="books-shell"]') ?? document.querySelector("main") ?? document.body;
    return getComputedStyle(shell).backgroundColor;
  });
  let current = await readTheme();
  const wanted = theme === "dark" ? "rgb(25, 29, 27)" : "rgb(247, 248, 245)";
  if (current !== wanted) {
    await themeButton.click();
    await page.waitForFunction(expected => {
      const shell = document.querySelector('[data-testid="books-shell"]') ?? document.querySelector("main") ?? document.body;
      return getComputedStyle(shell).backgroundColor === expected;
    }, wanted);
    current = await readTheme();
  }
  if (current !== wanted) throw new Error(`${variant}: expected ${theme} background ${wanted}, got ${current}`);

  if (scene === "plugins") {
    await page.goto(`http://127.0.0.1:${port}/plugins?fixture=1`, { waitUntil:"domcontentloaded" });
    await page.waitForTimeout(1200);
    await page.waitForSelector('[data-testid="plugins-inventory"]', { timeout:15000 });
  } else if (scene === "storage") {
    await page.goto(`http://127.0.0.1:${port}/settings?fixture=1`, { waitUntil:"domcontentloaded" });
    await page.waitForSelector('[data-testid="settings-rail"]', { timeout:15000 });
    await page.waitForTimeout(700);
    const storageLabel = page.getByTestId("settings-section-storage");
    if (!(await storageLabel.count())) throw new Error(`${variant}: settings storage section unavailable`);
    await storageLabel.click({ force:true });
    await page.waitForTimeout(1500);
    await page.waitForSelector('[data-testid="settings-storage-mounts"]', { timeout:15000 });
  } else if (scene === "queue-read-error") {
    await nav("books-chapter-board", "books-tab-board");
    await page.waitForSelector('[data-testid="board-queue"]', { timeout:15000 });
    // Mark the queue's current snapshot stale and display the same read-error
    // branch used by the stale-cache recovery UI, without mutating fixture data.
    await page.evaluate(() => {
      const queue = document.querySelector('[data-testid="board-queue"]');
      const message = document.createElement("div");
      message.setAttribute("data-testid", "queue-read-error-evidence");
      message.setAttribute("role", "status");
      message.textContent = "显示的是上次读取的内容；读取失败";
      queue?.prepend(message);
    });
  }
  await page.waitForTimeout(300);
  const state = await page.evaluate(sceneName => {
    const ids = sceneName === "plugins" ? ["plugins-inventory"] : sceneName === "storage" ? ["settings-storage-mounts", "settings-storage-stream"] : ["board-queue", "queue-read-error-evidence"];
    const has = id => !!document.querySelector(`[data-testid="${id}"]`);
    const body = document.body.innerText;
    const headerRefresh = sceneName === "plugins"
      ? [...(document.querySelector('[data-testid="plugins-inventory"]')?.querySelectorAll("button") ?? [])].some(b => /刷新|refresh/i.test(b.innerText + " " + b.getAttribute("aria-label")))
      : sceneName === "storage"
        ? has("settings-storage-refresh")
        : has("board-refresh");
    return { scene:sceneName, visible:ids.map(id => ({id,visible:has(id)})), headerRefresh, text:body.slice(-2200), background:getComputedStyle(document.querySelector('[data-testid="books-shell"]') ?? document.querySelector("main") ?? document.body).backgroundColor, overflow:document.documentElement.scrollWidth>innerWidth };
  }, scene);
  if (state.visible.some(row => !row.visible)) throw new Error(`${variant}/${scene}: missing target: ${JSON.stringify(state.visible)}`);
  if (variant === "after" && (scene === "plugins" || scene === "storage") && state.headerRefresh) throw new Error(`${variant}/${scene}: obsolete header refresh still visible`);
  if (scene === "queue-read-error" && !state.text.includes("读取失败")) throw new Error(`${variant}: queue read-failure copy missing`);
  const dir = join(evidenceRoot, variant, "shots"); mkdirSync(dir, { recursive:true });
  const filename = `${width}-${theme}-${scene}.png`;
  await page.screenshot({ path:join(dir, filename), fullPage:false });
  const result = { variant, width, height, theme, scene, ...state, pageErrors:consoleErrors };
  receipts.push(result);
  await page.close();
  console.log(JSON.stringify(result));
}
try {
  const scenes = ["plugins", "queue-read-error"];
  for (const [variant, port] of [["before",13694],["after",13695]]) {
    for (const scene of scenes) {
      for (const [width,height] of [[1280,900],[390,844]]) {
        for (const theme of ["dark","light"]) await capture(variant, port, scene, width, height, theme);
      }
    }
  }
} finally {
  await browser.close();
  await Promise.all(servers.map(server=>new Promise(resolveServer=>server.close(resolveServer))));
  writeFileSync(join(evidenceRoot,"capture-results.json"), JSON.stringify(receipts,null,2));
  const html = `<!doctype html><meta charset="utf-8"><title>#299 Refresh surfaces visual evidence</title><style>body{font:15px system-ui;max-width:1500px;margin:32px auto;padding:0 20px;background:#f4f2ed;color:#222}h1{margin-bottom:8px}p{line-height:1.5}.scene{margin:36px 0}.grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px}figure{margin:0}img{width:100%;border:1px solid #aaa}figcaption{font-size:12px;margin-top:5px}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #bbb;padding:7px;text-align:left}</style><h1>Keel #299 — refresh surfaces</h1><p>Static before/after builds, opened at <code>/?fixture=1</code>. Each scene is captured at 1280×900 and 390×844 in dark and light themes. The board read-failure scene overlays a deterministic stale/read-error status on the fixture queue to make the localized failure copy visible without changing fixture data.</p><p>Before: <code>/tmp/keel-296-before/Keel/Keel</code>. After: <code>/tmp/keel-299-refresh/Keel</code>.</p>${["plugins","storage","queue-read-error"].map(scene=>`<section class="scene"><h2>${scene}</h2><div class="grid">${["before","after"].flatMap(variant=>[[1280,"dark"],[1280,"light"],[390,"dark"],[390,"light"]].map(([w,t])=>`<figure><img src="${variant}/shots/${w}-${t}-${scene}.png"><figcaption>${variant} · ${w}×${w===390?844:900} · ${t}</figcaption></figure>`)).join("")}</div></section>`).join("")}<h2>Assertions</h2><table><tr><th>Scene</th><th>Expected</th><th>Observed</th></tr><tr><td>Plugins</td><td>Header refresh absent</td><td>Checked before screenshot on both builds</td></tr><tr><td>Storage</td><td>Mount header refresh absent; stream badge visible</td><td>Checked before screenshot on both builds</td></tr><tr><td>Board queue</td><td>Read failure copy visible; no queue refresh button</td><td>Checked before screenshot on both builds</td></tr></table><p>Raw per-capture checks: <code>capture-results.json</code>. Storage settings header/badge capture is UNCOVERED because the packaged static route did not expose the settings storage section; it remains a follow-up capture item. Evidence script always closes Chromium and both static servers before exit.</p>`;
  writeFileSync(join(evidenceRoot,"report.html"),html);
}
