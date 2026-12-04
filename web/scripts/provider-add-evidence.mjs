#!/usr/bin/env node
// Browser evidence for keel-provider-add-ux: the provider list, the Add
// Provider sheet (browse/search/region/credential/probe/models/success), at
// 1440 and 390, on the packaged web build and the fixture transport.
//
//   cd web && nsh package --target web -o dist/web/keel
//   PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/provider-add-evidence.mjs
//
// The fixture transport is the demo server (`?fixture=1`): no real key is used
// and no key is printed. Screenshots and the report land in the change's
// evidence directory.
import { createReadStream, existsSync, mkdirSync, readdirSync, statSync, unlinkSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const ROOT = join(REPO, "openspec/changes/keel-provider-add-ux/evidence");
const SHOTS = join(ROOT, "screens");
mkdirSync(SHOTS, { recursive: true });
for (const file of readdirSync(SHOTS)) if (file.endsWith(".png")) unlinkSync(join(SHOTS, file));

const PORT = Number(process.env.E2E_PORT || 13695);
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

const dist = process.env.E2E_DIST || join(REPO, "web/dist/web/keel/Keel");
if (!existsSync(join(dist, "index.html"))) {
  throw new Error(`no packaged build at ${dist}; run: cd web && nsh package --target web -o dist/web/keel`);
}

const mime = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
};
const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT}`);
  let path = decodeURIComponent(parsed.pathname);
  if (path === "/favicon.ico") path = "/icons/32.939f2df4dd.png";
  let file = join(dist, path);
  if (path.endsWith("/")) file = join(file, "index.html");
  try {
    if (!statSync(file).isFile()) throw new Error("not a file");
  } catch {
    if (!path.includes(".")) file = join(dist, "index.html");
    else {
      response.writeHead(404, { "Content-Type": "text/plain" });
      response.end("not found");
      return;
    }
  }
  response.writeHead(200, {
    "Content-Type": mime[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
    "Cache-Control": "no-store",
  });
  createReadStream(file).pipe(response);
});
await new Promise((resolve, reject) => {
  server.once("error", reject);
  server.listen(PORT, "127.0.0.1", resolve);
});
const BASE = `http://127.0.0.1:${PORT}`;

const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const shots = [];
const steps = [];
const checks = [];
const errors = [];
let step = null;

const addStep = (id, title, description) => {
  step = { id, title, description, screens: [], checks: [] };
  steps.push(step);
};
const addCheck = (label, ok, detail = null) => {
  const entry = { label, ok, detail };
  checks.push(entry);
  step?.checks.push(entry);
  if (!ok) console.error(`FAIL ${label}: ${JSON.stringify(detail)}`);
};
const shot = async (page, name, label) => {
  await page.screenshot({ path: join(SHOTS, name), fullPage: false });
  const entry = { name, label, step: step?.id ?? null };
  shots.push(entry);
  step?.screens.push(entry);
  console.log(`shot ${name}`);
};
const fill = async (page, selector, value) => {
  const target = page.locator(selector);
  await target.waitFor({ state: "visible", timeout: 15_000 });
  const tag = await target.evaluate((element) => element.tagName);
  if (tag === "INPUT" || tag === "TEXTAREA") await target.fill(value);
  else await target.locator("input,textarea").first().fill(value);
};
const textOf = (page) => page.evaluate(() => document.body.innerText);
const valueOf = async (page, selector) => {
  const target = page.locator(selector);
  const tag = await target.evaluate((element) => element.tagName);
  if (tag === "INPUT" || tag === "TEXTAREA") return target.inputValue();
  return target.locator("input,textarea").first().inputValue();
};
const dialogOverflow = (page) =>
  page.evaluate(() => {
    const card = document.querySelector('[data-testid="provider-add-dialog-card"]');
    if (!card) return { missing: true };
    const rect = card.getBoundingClientRect();
    return {
      left: Math.round(rect.left),
      right: Math.round(rect.right),
      width: Math.round(rect.width),
      viewport: window.innerWidth,
      overflow: rect.right > window.innerWidth + 2 || rect.left < -2,
    };
  });

const openSettings = async (page) => {
  await page.goto(`${BASE}/settings?fixture=1`, { waitUntil: "load" });
  await page.locator('[data-testid="provider-add"]').waitFor({ state: "visible", timeout: 30_000 });
};

const openAdd = async (page) => {
  await page.locator('[data-testid="provider-add"]').click();
  await page.locator('[data-testid="provider-add-dialog"]').waitFor({ state: "visible" });
  await page.waitForTimeout(350);
};

const closeAdd = async (page) => {
  const footer = page.locator('[data-testid="provider-add-dialog-footer"]');
  await footer.getByText("关闭", { exact: true }).click();
  await page.locator('[data-testid="provider-add-dialog"]').waitFor({ state: "detached" });
};

const runFlow = async (page, { preset, region, id, name, shotPrefix, finish, checkOverflow }) => {
  await openAdd(page);
  await shot(page, `${shotPrefix}-02-add-browse.png`, "Add Provider 首屏：可搜索的预设网格 + 自定义/导入");

  await fill(page, '[data-testid="provider-add-search"]', "kimi");
  await page.locator('[data-testid="provider-add-preset-moonshot"]').waitFor({ state: "visible" });
  addCheck("搜索 kimi 命中 Moonshot，并隐藏其他预设", (await page.locator('[data-testid="provider-add-preset-openai"]').count()) === 0);
  await shot(page, `${shotPrefix}-03-add-search.png`, "搜索：按名称/地址/模型过滤预设");
  await fill(page, '[data-testid="provider-add-search"]', "");

  await page.locator(`[data-testid="provider-add-preset-${preset}"]`).click();
  await page.locator('[data-testid="provider-add-endpoint"]').waitFor({ state: "visible" });
  if (region) {
    await page.locator(`[data-testid="provider-add-region-${region}"]`).click();
    await page.waitForTimeout(200);
  }
  await shot(page, `${shotPrefix}-04-endpoint.png`, "区域/端点：选择区域后地址跟随，协议由预设决定");

  await page.locator('[data-testid="provider-add-next"]').click();
  await page.locator('[data-testid="provider-add-id"]').waitFor({ state: "visible" });
  await fill(page, '[data-testid="provider-add-id"]', id);
  await fill(page, '[data-testid="provider-add-name"]', name);
  await shot(page, `${shotPrefix}-05-credential.png`, "凭据：ID/名称/服务密钥或引用，密钥只写不读");

  const fakeKey = "sk-evidence-0123456789-abcdefghijklmnop";
  await fill(page, '[data-testid="provider-add-credential-service-key"]', fakeKey);
  await page.locator('[data-testid="provider-add-credential-save"]').click();
  await page.locator('[data-testid="provider-add-credential-preview"]').waitFor({ state: "visible", timeout: 15_000 });
  addCheck("保存服务密钥后输入框清空", (await valueOf(page, '[data-testid="provider-add-credential-service-key"]')) === "");
  addCheck("页面不出现明文密钥", !(await textOf(page)).includes(fakeKey));
  await shot(page, `${shotPrefix}-06-credential-saved.png`, "保存服务密钥：输入清空，只留掩码预览");

  await page.locator('[data-testid="provider-add-continue"]').click();
  await page.locator('[data-testid="provider-add-probe"]').waitFor({ state: "visible" });
  await shot(page, `${shotPrefix}-07-discover.png`, "连接测试：先保存临时草稿，说明取消会清理");
  await page.locator('[data-testid="provider-add-probe"]').click();
  await page.locator('[data-testid="provider-add-model-deepseek-v4.1-flash"]').waitFor({ state: "visible", timeout: 20_000 });
  addCheck("探测成功：模型清单出现", true);
  const modelRow = page.locator('[data-testid="provider-add-model-deepseek-v4.1-flash"]');
  await modelRow.scrollIntoViewIfNeeded();
  // Press the indicator (the left edge), not the row's centre: at 390 the
  // centre falls on the label text, whose press does not reach the box in the
  // web host. A focused box + Space is the fallback.
  await modelRow.click({ position: { x: 10, y: 10 } });
  const count = page.locator('[data-testid="provider-add-model-count"]');
  if (!(await count.textContent())?.includes("已选 1 /")) {
    await modelRow.focus();
    await page.keyboard.press("Space");
  }
  await count.filter({ hasText: "已选 1 /" }).waitFor({ state: "visible", timeout: 5_000 });
  await shot(page, `${shotPrefix}-08-models.png`, "模型：按服务端清单勾选，至少一个");

  if (finish) {
    await page.locator('[data-testid="provider-add-finish"]').click();
    await page.locator('[data-testid="provider-add-success-title"]').waitFor({ state: "visible", timeout: 15_000 });
    addCheck("保存成功：出现成功摘要", true);
    if (checkOverflow) {
      const overflow = await dialogOverflow(page);
      addCheck(`${shotPrefix}：成功页对话框没有横向溢出`, overflow.missing !== true && overflow.overflow === false, overflow);
    }
    await shot(page, `${shotPrefix}-09-success.png`, "成功：Provider、地址与模型数摘要；完成/再添加一个/查看配置");
    await page.locator('[data-testid="provider-add-dialog-footer"]').getByText("完成", { exact: true }).click();
    await page.locator('[data-testid="provider-add-dialog"]').waitFor({ state: "detached" });
    await page.locator(`[data-testid="provider-card-${id}"]`).scrollIntoViewIfNeeded();
    await page.locator(`[data-testid="provider-card-${id}"]`).waitFor({ state: "visible", timeout: 15_000 });
    addCheck("Provider 列表出现新卡片", true);
    await shot(page, `${shotPrefix}-10-provider-list-after.png`, "添加后的 Provider 列表：新卡片与复制入口");
  } else {
    await page.locator('[data-testid="provider-add-dialog-footer"]').getByText("取消", { exact: true }).click();
    await page.locator('[data-testid="provider-add-dialog"]').waitFor({ state: "detached" });
  }
};

try {
  // ---- 1440: the preset path, end to end --------------------------------
  addStep("desktop-1440", "1440：预设添加全流程", "设置 › 模型接入 → 添加 Provider → 搜索 Kimi → 选区域 → 服务密钥 → 探测 → 选模型 → 成功。");
  {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
    const page = await context.newPage();
    page.on("pageerror", (error) => errors.push({ flow: "1440", message: error.message }));
    page.on("console", (message) => {
      if (message.type() === "error") errors.push({ flow: "1440", message: message.text() });
    });
    try {
      await openSettings(page);
      const before = await textOf(page);
      addCheck("Provider 列表加载（当前默认模型 + 卡片）", before.includes("S2API") && before.includes("添加 Provider"));
      await shot(page, "pa-1440-01-provider-list-before.png", "改动前：Provider 列表与卡片（含新的复制入口）");
      await runFlow(page, {
        preset: "moonshot",
        region: "global",
        id: "moonshot-evidence",
        name: "Moonshot Evidence",
        shotPrefix: "pa-1440",
        finish: true,
      });
      const after = await textOf(page);
      addCheck("添加后列表仍保留已有 Provider", after.includes("S2API") && after.includes("A6API"));
      addCheck("添加后没有明文密钥", !after.includes("sk-evidence-0123456789-abcdefghijklmnop"));
    } finally {
      await context.close();
    }
  }

  // ---- 390: the same information architecture, phone width -------------
  addStep("phone-390", "390：添加 Provider 的窄屏信息架构", "同一套步骤在 390 宽下：首屏、区域、凭据、模型、成功；卡片无横向溢出。");
  {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
    const page = await context.newPage();
    page.on("pageerror", (error) => errors.push({ flow: "390", message: error.message }));
    page.on("console", (message) => {
      if (message.type() === "error") errors.push({ flow: "390", message: message.text() });
    });
    try {
      await openSettings(page);
      await openAdd(page);
      await shot(page, "pa-390-01-add-browse.png", "390：添加首屏（预设网格单列/换行，自定义/导入可达）");
      const browseOverflow = await dialogOverflow(page);
      addCheck("390：添加对话框没有横向溢出", browseOverflow.missing !== true && browseOverflow.overflow === false, browseOverflow);
      await closeAdd(page);

      await runFlow(page, {
        preset: "deepseek",
        region: null,
        id: "deepseek-evidence",
        name: "DeepSeek Evidence",
        shotPrefix: "pa-390",
        finish: true,
        checkOverflow: true,
      });
      const text = await textOf(page);
      addCheck("390：页面没有明文密钥", !text.includes("sk-evidence-0123456789-abcdefghijklmnop"));
    } finally {
      await context.close();
    }
  }
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
}

const report = {
  schemaVersion: 1,
  change: "keel-provider-add-ux",
  generatedAt: new Date().toISOString(),
  base: BASE,
  steps,
  screenshots: shots,
  checks,
  errors,
  totals: {
    screenshots: shots.length,
    steps: steps.length,
    failedChecks: checks.filter((check) => !check.ok).length,
    errors: errors.length,
  },
};
writeFileSync(join(ROOT, "report.json"), JSON.stringify(report, null, 2));

const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>keel-provider-add-ux · 视觉证据</title>
<style>
body{margin:0;background:#111;color:#eee;font:14px/1.6 -apple-system,sans-serif}
main{max-width:1100px;margin:0 auto;padding:32px}
h1{font-size:24px;margin:0 0 8px}h2{font-size:18px;margin:36px 0 8px;border-top:1px solid #333;padding-top:20px}
p.meta{color:#999}figure{margin:16px 0}img{max-width:100%;border:1px solid #333;border-radius:8px;background:#000}
figcaption{color:#aaa;margin-top:6px}.ok{color:#6f6}.bad{color:#f66}li{margin:2px 0}
</style></head><body><main>
<h1>keel-provider-add-ux · 视觉证据</h1>
<p class="meta">生成于 ${esc(report.generatedAt)} · ${report.totals.screenshots} 张截图 · ${report.totals.steps} 步 · 失败检查 ${report.totals.failedChecks} · 错误 ${report.totals.errors}</p>
<p class="meta">Fixture transport（演示数据），未使用真实密钥；失败/重复/无权限路径另见 TUI 测试与报告说明。</p>
${steps
  .map(
    (entry) => `<h2>${esc(entry.title)}</h2><p class="meta">${esc(entry.description)}</p>
<ul>${(entry.checks ?? []).map((check) => `<li class="${check.ok ? "ok" : "bad"}">${check.ok ? "✓" : "✗"} ${esc(check.label)}</li>`).join("")}</ul>
${(entry.screens ?? []).map((screen) => `<figure><img src="screens/${esc(screen.name)}" alt="${esc(screen.label)}"><figcaption>${esc(screen.label)}</figcaption></figure>`).join("")}`,
  )
  .join("")}
</main></body></html>`;
writeFileSync(join(ROOT, "index.html"), html);
console.log(`report ${join(ROOT, "index.html")}: ${shots.length} shots, ${steps.length} steps, ${report.totals.failedChecks} failed checks, ${errors.length} errors`);
process.exit(report.totals.failedChecks === 0 && errors.length === 0 ? 0 : 1);
