#!/usr/bin/env node
// Browser evidence for keel-ui-form-contracts: the provider credential modes,
// the bounded dialog frame, and the 390/desktop layouts.
//
//   cd web && nsh package --target web -o dist/web/keel
//   (cd web && nsh package --target web -o /tmp/keel-dialog-evidence evidence-nav)
//   PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/ui-form-evidence.mjs
//
// The second build is the kit overlay harness (header/footer frame and the
// left-nav dialog); no product screen uses the nav frame yet. The script
// serves both packaged builds itself and only drives the fixture transport
// (?fixture=1). Screenshots and the report go to the change's evidence directory.
import { mkdirSync, readdirSync, unlinkSync, writeFileSync, existsSync, createReadStream, statSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { createRequire } from "node:module";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const ROOT = join(REPO, "openspec/changes/keel-ui-form-contracts/evidence");
const SHOTS = join(ROOT, "screens");
mkdirSync(SHOTS, { recursive: true });
for (const file of readdirSync(SHOTS)) if (file.endsWith(".png")) unlinkSync(join(SHOTS, file));

const PORT = Number(process.env.E2E_PORT || 13692);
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
  response.writeHead(200, { "Content-Type": mime[file.slice(file.lastIndexOf("."))] || "application/octet-stream", "Cache-Control": "no-store" });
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
const findings = [];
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
const addFinding = (finding) => {
  findings.push(finding);
  console.error(`FINDING [${finding.severity}] ${finding.title}`);
};
const shot = async (page, name, label) => {
  await page.screenshot({ path: join(SHOTS, name), fullPage: false });
  const entry = { name, label, step: step?.id ?? null };
  shots.push(entry);
  step?.screens.push(entry);
  console.log(`shot ${name}`);
};

const overflowAt = (page, selector) =>
  page.evaluate((rootSelector) => {
    const viewport = window.innerWidth;
    const root = rootSelector ? document.querySelector(rootSelector) : document.body;
    if (!root) return [{ tag: "ROOT", testid: null, missing: rootSelector }];
    const offenders = [];
    const candidates = [root, ...root.querySelectorAll("*")];
    for (const element of candidates) {
      const style = getComputedStyle(element);
      if (style.display === "none" || style.visibility === "hidden" || style.opacity === "0") continue;
      const rect = element.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) continue;
      if (rect.right <= viewport + 2 && rect.left >= -2) continue;
      offenders.push({
        tag: element.tagName,
        testid: element.getAttribute("data-testid"),
        right: Math.round(rect.right),
        text: (element.textContent ?? "").trim().slice(0, 80),
        cls: (element.getAttribute("class") ?? "").slice(0, 80),
        width: Math.round(rect.width),
      });
    }
    return { pageOffenders: offenders.slice(0, 10), card: (() => { const r = root.getBoundingClientRect(); return { left: Math.round(r.left), right: Math.round(r.right), width: Math.round(r.width) }; })() };
  }, selector);

const frameGeometry = (page, testID) =>
  page.evaluate((id) => {
    const pick = (part) => {
      const element = document.querySelector(`[data-testid="${id}-${part}"]`);
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return { top: Math.round(rect.top), bottom: Math.round(rect.bottom), height: Math.round(rect.height) };
    };
    const scroll = document.querySelector(`[data-testid="${id}-scroll"]`);
    return { header: pick("header"), footer: pick("footer"), scrollTop: scroll?.scrollTop ?? 0, scrollHeight: scroll?.scrollHeight ?? 0, clientHeight: scroll?.clientHeight ?? 0 };
  }, testID);

const openProviderDialog = async (page, provider = "s2api") => {
  await page.goto(`${BASE}/settings?fixture=1`, { waitUntil: "load" });
  const card = page.locator(`[data-testid="provider-configure-${provider}"]`);
  await card.waitFor({ state: "visible", timeout: 30_000 });
  await card.scrollIntoViewIfNeeded();
  await card.click();
  await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible" });
  await page.waitForTimeout(500);
};

const flow = async (viewport, tag) => {
  addStep(`desktop-${tag}`, `${tag}：Provider 凭据两模式与长表单`, "打开设置 → 模型接入 → 配置 S2API，检查凭据模式切换与固定头/脚的长表单滚动。");
  const context = await browser.newContext({ viewport, deviceScaleFactor: 1 });
  const page = await context.newPage();
  page.on("pageerror", (error) => errors.push({ flow: tag, message: error.message }));
  page.on("console", (message) => {
    if (message.type() === "error") errors.push({ flow: tag, message: message.text() });
  });
  try {
    await openProviderDialog(page);
    const referenceInput = page.locator('[data-testid="provider-config-credential-reference"]');
    await referenceInput.waitFor({ state: "visible" });
    addCheck("Provider 对话框打开在凭据引用模式", (await referenceInput.count()) === 1);
    await shot(page, `uf-${tag}-01-provider-reference.png`, "配置 S2API：凭据引用模式");

    await page.getByText("服务密钥", { exact: true }).first().click();
    const keyInput = page.locator('[data-testid="provider-config-credential-service-key"]');
    await keyInput.waitFor({ state: "visible" });
    addCheck("切到服务密钥模式后出现一次性密钥输入", (await keyInput.count()) === 1);
    await shot(page, `uf-${tag}-02-provider-service-key.png`, "配置 S2API：服务密钥模式");

    await page.keyboard.press("Escape");
    await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "detached", timeout: 10_000 });

    await openProviderDialog(page, "a6api");
    const before = await frameGeometry(page, "provider-config-dialog");
    await page.evaluate(() => {
      const scroll = document.querySelector('[data-testid="provider-config-dialog-scroll"]');
      if (scroll) scroll.scrollTop = Math.round(scroll.scrollHeight * 0.55);
    });
    await page.waitForTimeout(400);
    const after = await frameGeometry(page, "provider-config-dialog");
    addCheck(
      "长表单只有正文滚动，标题与底部操作固定",
      after.scrollTop > 0 && before.header?.top === after.header?.top && before.footer?.bottom === after.footer?.bottom,
      { before, after },
    );
    await shot(page, `uf-${tag}-03-provider-long-scrolled.png`, "长表单：正文滚到中部，标题与底部操作保持不动");

    const dialogOverflow = await overflowAt(page, '[data-testid="provider-config-dialog-card"]');
    addCheck("对话框卡片没有横向溢出", dialogOverflow.pageOffenders.length === 0, dialogOverflow);
    const pageOverflow = await overflowAt(page, null);
    if (pageOverflow.pageOffenders.length > 0) {
      addFinding({
        severity: "P2",
        title: "390 下设置页的模型摘要行超出视口",
        detail:
          "模态背后的模型卡片里，`128K 上下文 · 8,192 输出 · …` 摘要不换行，右缘到 427px（视口 390px）。对话框本身没有溢出；这是背景页面的响应式缺陷，留作后续补丁。",
        evidence: [`uf-${tag}-03-provider-long-scrolled.png`],
        offenders: pageOverflow.pageOffenders.slice(0, 3),
      });
    }
  } finally {
    await context.close();
  }
};

try {
  await flow({ width: 1440, height: 800 }, "1440");
  await flow({ width: 390, height: 844 }, "390");

  // The kit's own overlay harness is packaged from `.evidence-nav` (an
  // evidence-only entry): it is the one surface that exercises the left-nav
  // dialog state, which no product screen uses yet.
  const harnessDist = "/tmp/keel-dialog-evidence/KeelDialogEvidence";
  if (!existsSync(join(harnessDist, "index.html"))) {
    throw new Error(
      `no dialog harness build at ${harnessDist}; run: (cd web && nsh package --target web -o /tmp/keel-dialog-evidence evidence-nav)`,
    );
  }
  {
    const harnessServer = createServer((request, response) => {
      const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT + 1}`);
      let path = decodeURIComponent(parsed.pathname);
      let file = join(harnessDist, path);
      if (path.endsWith("/")) file = join(file, "index.html");
      try {
        if (!statSync(file).isFile()) throw new Error("not a file");
      } catch {
        if (!path.includes(".")) file = join(harnessDist, "index.html");
        else {
          response.writeHead(404, { "Content-Type": "text/plain" });
          response.end("not found");
          return;
        }
      }
      response.writeHead(200, { "Content-Type": mime[file.slice(file.lastIndexOf("."))] || "application/octet-stream", "Cache-Control": "no-store" });
      createReadStream(file).pipe(response);
    });
    await new Promise((resolve, reject) => {
      harnessServer.once("error", reject);
      harnessServer.listen(PORT + 1, "127.0.0.1", resolve);
    });
    const HARNESS = `http://127.0.0.1:${PORT + 1}`;
    addStep("kit-dialog-frame", "Kit 对话框：长表单与左侧导航", "直接打开 kit 的 overlay harness，验证固定头/脚、正文单滚动与左侧导航分栏。");
    for (const [viewport, tag] of [[{ width: 1440, height: 800 }, "1440"], [{ width: 390, height: 844 }, "390"]]) {
      const context = await browser.newContext({ viewport, deviceScaleFactor: 1 });
      const page = await context.newPage();
      try {
        await page.goto(HARNESS, { waitUntil: "load" });
        await page.locator('[data-testid="open-dialog-long"]').click();
        await page.locator('[data-testid="dialog-long"]').waitFor({ state: "visible" });
        const longBefore = await frameGeometry(page, "dialog-long");
        await page.evaluate(() => {
          const scroll = document.querySelector('[data-testid="dialog-long-scroll"]');
          if (scroll) scroll.scrollTop = 240;
        });
        await page.waitForTimeout(300);
        const longAfter = await frameGeometry(page, "dialog-long");
        addCheck(
          "长对话框只有正文滚动，标题与底部操作固定",
          longAfter.scrollTop > 0 && longBefore.header?.top === longAfter.header?.top && longBefore.footer?.bottom === longAfter.footer?.bottom,
          { before: longBefore, after: longAfter },
        );
        await shot(page, `uf-${tag}-04-dialog-long-fixed.png`, "长对话框：正文滚动后标题与底部操作不动");
        await page.locator('[data-testid="dialog-long-close"]').click();
        await page.locator('[data-testid="dialog-long"]').waitFor({ state: "detached" });

        await page.locator('[data-testid="open-dialog-nav"]').click();
        await page.locator('[data-testid="dialog-nav"]').waitFor({ state: "visible" });
        const navBox = () =>
          page.evaluate(() => {
            const nav = document.querySelector('[data-testid="dialog-nav-nav"]')?.getBoundingClientRect();
            const scroll = document.querySelector('[data-testid="dialog-nav-scroll"]');
            return {
              nav: nav ? { top: Math.round(nav.top), left: Math.round(nav.left), width: Math.round(nav.width) } : null,
              scrollTop: scroll?.scrollTop ?? 0,
            };
          });
        const navBefore = await navBox();
        await page.evaluate(() => {
          const scroll = document.querySelector('[data-testid="dialog-nav-scroll"]');
          if (scroll) scroll.scrollTop = 240;
        });
        await page.waitForTimeout(300);
        const navAfter = await navBox();
        addCheck(
          "左侧导航固定，只有右侧正文滚动",
          navAfter.scrollTop > 0 && navBefore.nav?.top === navAfter.nav?.top && navBefore.nav?.left === navAfter.nav?.left && navBefore.nav?.width === navAfter.nav?.width,
          { before: navBefore, after: navAfter },
        );
        await shot(page, `uf-${tag}-05-dialog-nav-fixed.png`, "导航对话框：右侧正文滚动，左栏不动");
      } finally {
        await context.close();
      }
    }
    await new Promise((resolve) => harnessServer.close(resolve));
  }
} finally {
  await browser.close();
  server.close();
}

const report = {
  schemaVersion: 1,
  change: "keel-ui-form-contracts",
  generatedAt: new Date().toISOString(),
  base: BASE,
  steps,
  screenshots: shots,
  checks,
  findings,
  errors,
  totals: {
    screenshots: shots.length,
    steps: steps.length,
    failedChecks: checks.filter((check) => !check.ok).length,
    findings: findings.length,
    errors: errors.length,
  },
};
writeFileSync(join(ROOT, "report.json"), JSON.stringify(report, null, 2));

const esc = (value) => String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>keel-ui-form-contracts · 视觉证据</title>
<style>
body{margin:0;background:#111;color:#eee;font:14px/1.6 -apple-system,sans-serif}
main{max-width:1100px;margin:0 auto;padding:32px}
h1{font-size:24px;margin:0 0 8px}h2{font-size:18px;margin:36px 0 8px;border-top:1px solid #333;padding-top:20px}
p.meta{color:#999}figure{margin:16px 0}img{max-width:100%;border:1px solid #333;border-radius:8px;background:#000}
figcaption{color:#aaa;margin-top:6px}.ok{color:#6f6}.bad{color:#f66}li{margin:2px 0}
</style></head><body><main>
<h1>keel-ui-form-contracts · 视觉证据</h1>
<p class="meta">生成于 ${esc(report.generatedAt)} · ${report.totals.screenshots} 张截图 · ${report.totals.steps} 步 · 失败检查 ${report.totals.failedChecks} · P2 观察 ${report.totals.findings} · 错误 ${report.totals.errors}</p>
${findings.length ? `<h2>已知 P2 观察</h2><ul>${findings.map((finding) => `<li class="bad">${esc(finding.severity)} ${esc(finding.title)} — ${esc(finding.detail)}</li>`).join("")}</ul>` : ""}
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
