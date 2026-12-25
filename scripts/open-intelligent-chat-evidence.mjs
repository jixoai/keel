#!/usr/bin/env node
// Evidence driver for issue #241 P3: real `keel serve` (SQLite, local-only,
// fake provider) + a real browser reading the real session through HTTP/SSE.
//
// It writes PNGs and a report.json; the HTML report is generated from them
// afterwards. Nothing here is product code.
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
const require_ = createRequire(import.meta.url);
const PLAYWRIGHT_PATH = process.env.PLAYWRIGHT_CORE ||
  "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core";
const { chromium } = require_(PLAYWRIGHT_PATH);

const BASE = process.env.E2E_BASE || "http://127.0.0.1:13692";
const SESSION = process.env.E2E_SESSION || "";
const EVIDENCE = process.env.E2E_EVIDENCE || "/tmp/keel-241-p3/evidence";
const CHROME = process.env.E2E_CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

if (!SESSION) {
  console.error("E2E_SESSION is required");
  process.exit(2);
}
fs.mkdirSync(EVIDENCE, { recursive: true });

const report = {
  issue: "jixoai/keel#241 P3",
  base: BASE,
  session: SESSION,
  startedAt: new Date().toISOString(),
  transport: "real keel serve (SQLite, local-only, agent=fake)",
  steps: [],
  console: [],
  pageErrors: [],
  failedRequests: [],
  checks: [],
  pass: false,
};

const check = (label, ok, detail) => {
  report.checks.push({ label, ok: Boolean(ok), detail: detail ?? null });
  report.steps.push({ label, kind: "assert", ok: Boolean(ok), detail: detail ?? null });
  console.log(`${ok ? "ok  " : "FAIL"} ${label}${detail ? ` — ${JSON.stringify(detail)}` : ""}`);
  return Boolean(ok);
};

const screenshotWith = async (locator, file, label) => {
  await locator.scrollIntoViewIfNeeded();
  await page.screenshot({ path: path.join(EVIDENCE, file), fullPage: false });
  report.steps.push({ label, kind: "screenshot", file });
  console.log(`shot ${file}`);
};

const shot = async (_page, file, label) => {
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(EVIDENCE, file), fullPage: false });
  report.steps.push({ label, kind: "screenshot", file });
  console.log(`shot ${file}`);
};

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, deviceScaleFactor: 2 });
const page = await context.newPage();
page.on("console", (message) => {
  if (message.type() === "error") report.console.push(message.text());
});
page.on("pageerror", (error) => report.pageErrors.push(String(error?.message ?? error)));
page.on("requestfailed", (request) => {
  const url = request.url();
  if (url.startsWith(BASE)) report.failedRequests.push(`${request.method()} ${url} ${request.failure()?.errorText ?? ""}`);
});

try {
  // 1. The real page boots against the real API and lands on the session list.
  await page.goto(`${BASE}/`, { waitUntil: "domcontentloaded" });
  // The list row's accessible name carries the real session title; the visible
  // text may be ellipsised, so the row's aria-label is the honest signal.
  await page.waitForSelector('[aria-label^="打开会话"]', { timeout: 30_000 });
  const rowLabel = await page.locator('[aria-label^="打开会话"]').first().getAttribute("aria-label");
  check("the session list shows the real session title", Boolean(rowLabel && rowLabel.trim() !== ""), rowLabel);
  await shot(page, "01-session-list.png", "session list (real API)");

  // 2. Open the session: the conversation reads its events over HTTP.
  await page.locator('[aria-label^="打开会话"]').first().click();
  await page.waitForSelector('[data-testid="open-intelligent-render-stat"]', { timeout: 30_000 });
  await page.waitForSelector('[data-testid="open-intelligent-render-error"]', { timeout: 30_000 });

  // 3. The bound renderer drew the returned Stat, in a real tool row.
  const stat = page.locator('[data-testid="open-intelligent-render-stat"]').first();
  await stat.scrollIntoViewIfNeeded();
  await page.waitForTimeout(400);
  const statText = (await stat.innerText()).trim();
  check(
    "the bound renderer draws the Stat with the tool's props",
    ["本周部署", "128", "+12%", "对比上周"].every((text) => statText.includes(text)),
    {
      statText,
      statCount: await page.locator('[data-testid="open-intelligent-render-stat"]').count(),
    },
  );
  check(
    "the tool row names the model-facing tool",
    (await page.evaluate(() => document.body.innerText)).includes("open_intelligent_render"),
    "open_intelligent_render",
  );
  await shot(page, "02-stat-rendered.png", "Stat rendered inside the tool row");

  // 4. Negative control: an unknown component is a readable placeholder, not
  // a Stat and not a throw.
  const errors = page.locator('[data-testid="open-intelligent-render-error"]');
  const errorCount = await errors.count();
  const firstError = (await errors.nth(0).innerText()).trim();
  await errors.nth(0).scrollIntoViewIfNeeded();
  await page.waitForTimeout(300);
  check(
    "unknown component shows a readable placeholder naming the component",
    firstError.includes("Open Intelligent · Nope") && firstError.includes("unknown_component") && firstError.includes("Stat"),
    firstError,
  );
  await shot(page, "03-unknown-component.png", "unknown component placeholder");

  // 5. Negative control: invalid props degrade readably too.
  const invalid = (await errors.nth(1).innerText()).trim();
  check(
    "invalid props show a readable placeholder",
    invalid.includes("Open Intelligent · Stat") && invalid.includes("组件参数无效"),
    invalid,
  );
  await screenshotWith(errors.nth(1), "04-invalid-props.png", "invalid props placeholder");

  // 6. The Stat card is the ONLY rendered component: two error faces exist
  // next to exactly one Stat, in three tool rows.
  check(
    "exactly one Stat card rendered for three tool calls",
    (await page.locator('[data-testid="open-intelligent-render-stat"]').count()) === 1,
    await page.locator('[data-testid="open-intelligent-render-stat"]').count(),
  );
  check(
    "two placeholders for the two failing tool results",
    errorCount === 2,
    errorCount,
  );

  // 7. The renderer rows open by default (no second click needed).
  const expanded = await page.evaluate(() => document.body.innerText);
  check(
    "renderer rows open by default (parameters and result visible)",
    expanded.includes("参数") && expanded.includes("结果") && expanded.includes("本周部署"),
    { expanded: true },
  );

  report.pass = report.checks.every((entry) => entry.ok) && report.pageErrors.length === 0;
} catch (error) {
  report.error = String(error?.stack ?? error);
} finally {
  await context.close();
  await browser.close();
  fs.writeFileSync(path.join(EVIDENCE, "report.json"), JSON.stringify(report, null, 2));
  // The HTML report is generated from the same steps and PNGs (the project rule:
  // E2E reports are script-generated, never hand-written).
  const esc = (value) => String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  const checks = report.checks
    .map((entry) => `<li class="${entry.ok ? "ok" : "bad"}"><b>${entry.ok ? "PASS" : "FAIL"}</b> ${esc(entry.label)}${entry.detail === null || entry.detail === undefined ? "" : `<code>${esc(typeof entry.detail === "string" ? entry.detail : JSON.stringify(entry.detail))}</code>`}</li>`)
    .join("\n");
  const shots = report.steps
    .filter((step) => step.kind === "screenshot")
    .map((step) => `<figure><img src="${esc(step.file)}" alt=""><figcaption>${esc(step.label)}</figcaption></figure>`)
    .join("\n");
  const html = `<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><title>keel#241 P3 — Open Intelligent in Chat</title>
<style>
body{margin:0;background:#101210;color:#e6e6e6;font:14px/1.55 -apple-system,"PingFang SC",sans-serif}
main{max-width:1180px;margin:0 auto;padding:32px 24px 64px}
h1{font-size:22px;margin:0 0 6px}p.lead{color:#9aa39a;margin:0 0 20px}
h2{font-size:15px;margin:28px 0 10px;color:#9fe0b2}
ul{list-style:none;padding:0;margin:0;display:grid;gap:8px}
li{background:#182018;border:1px solid #243024;border-radius:10px;padding:10px 12px}
li.ok{border-color:#2b4a34}li.bad{border-color:#5a2a2a;background:#241818}
li code{display:block;color:#9aa39a;font:12px/1.5 ui-monospace,monospace;white-space:pre-wrap;margin-top:4px}
figure{margin:18px 0;background:#161b16;border:1px solid #243024;border-radius:12px;overflow:hidden}
figure img{display:block;width:100%}figcaption{padding:10px 12px;color:#9aa39a;font-size:12px}
</style><main>
<h1>keel#241 P3 — Open Intelligent UI 在 Chat 里真实渲染</h1>
<p class="lead">真实 <code>keel serve</code>（SQLite / local-only / agent=fake）+ 真实浏览器；工具调用经真实 kernel 写入真实会话日志（transport 真实，工具调用为合成，见下）。</p>
<h2>检查项（${report.checks.filter((c) => c.ok).length}/${report.checks.length}）</h2><ul>${checks}</ul>
<h2>证据截图</h2>${shots}
<h2>事实</h2><ul>
<li>transport：${esc(report.transport)}</li>
<li>session：<code>${esc(report.session)}</code></li>
<li>console / page errors / failed requests：<code>${esc(JSON.stringify({ console: report.console, pageErrors: report.pageErrors, failedRequests: report.failedRequests }))}</code></li>
<li>agent=fake 不能调用任意工具；工具调用由测试助手经真实 kernel 提交，HTTP/SSE/渲染器全真实。</li>
</ul></main></html>`;
  fs.writeFileSync(path.join(EVIDENCE, "index.html"), html);
}
console.log(`pass=${report.pass} checks=${report.checks.filter((c) => c.ok).length}/${report.checks.length}`);
process.exit(report.pass ? 0 : 1);
