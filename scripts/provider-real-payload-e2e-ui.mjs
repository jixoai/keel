// Issue #82 UI evidence: the Add Provider sheet's fourth step against the REAL
// Magpie upstream, through a local recording proxy.
//
// The packaged web build is served by a local `keel serve`; this script opens
// /settings, adds a provider whose endpoint is the LOCAL proxy, and probes it.
// The proxy attaches the account's credential upstream, so the browser only
// ever holds a dummy value: neither the screenshots nor report.json can carry
// the real key, a prefix of it, or the upstream host.
//
//   # a local keel serve on :13647 (fresh DB/home) + a local proxy on :13660
//   PROXY_PORT=13660 PROXY_LOG=/tmp/issue82-wire.log AUTH_INJECT_ENV=KEEL_AITEST_API_KEY \
//     KEEL_AITEST_BASE_URL="$KEEL_AITEST_BASE_URL" python3 scripts/lib/issue82-recording-proxy.py &
//   set -a; source <the account env file>; set +a
//   KEEL_UI_BASE_URL=http://127.0.0.1:13660/v1 \
//   KEEL_UI_EVIDENCE_DIR=openspec/changes/keel-provider-real-payload/evidence \
//     node scripts/provider-real-payload-e2e-ui.mjs
//
// The report's `observations` record the 501 `/v1/models` and `/v1/providers`
// answers the page reads before this flow saves its first provider (the
// documented empty-deployment state), so they are not counted as failures.
//
// Tooling is resolved portably: `PLAYWRIGHT_CORE` may name a module directory
// or an .mjs entry; otherwise `playwright-core` is resolved from the local
// node_modules. `CHROME_PATH` overrides the browser; the macOS default is only
// a convenience, and a missing executable is an explicit error.
import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";

const ROOT = process.env.KEEL_UI_EVIDENCE_DIR || "/tmp/keel-issue82-ui";
mkdirSync(ROOT, { recursive: true });
const requireFromHere = createRequire(import.meta.url);
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE ?? "";
const loadPlaywright = async () => {
  if (PLAYWRIGHT) {
    if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) {
      return import(pathToFileURL(PLAYWRIGHT).href);
    }
    return requireFromHere(PLAYWRIGHT);
  }
  try {
    return requireFromHere("playwright-core");
  } catch {
    // ESM-only installs answer the dynamic import, not require.
    return import("playwright-core");
  }
};
const { chromium } = await loadPlaywright();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
if (!existsSync(CHROME)) {
  throw new Error(`no Chrome/Chromium at ${CHROME}; set CHROME_PATH to the executable`);
}

const BASE = process.env.KEEL_UI_SERVER || "http://127.0.0.1:13647";
const BASE_URL = process.env.KEEL_UI_BASE_URL || "http://127.0.0.1:13660/v1";
const MODEL_REF = process.env.KEEL_AITEST_MODEL.trim(); // the account's label, "free"
// The UI types a dummy value: the local recording proxy injects the real
// credential upstream, so a screenshot can never show any prefix of it.
const KEY = "sk-issue82-e2e-dummy-not-a-credential";
const PROVIDER_ID = `magpie-ui-${Date.now().toString(36)}`;

const shots = [];
const checks = [];
const errors = [];
const observations = [];
const addCheck = (label, ok, detail = null) => {
  checks.push({ label, ok, detail });
  if (!ok) console.error(`FAIL ${label}: ${JSON.stringify(detail)}`);
};

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
const page = await context.newPage();
page.on("pageerror", (error) => errors.push(error.message));
page.on("console", (message) => {
  if (message.type() !== "error") return;
  const text = message.text();
  // A 501 on /v1/models or /v1/providers is the documented pre-existing
  // empty-deployment answer (the page loads before this flow adds a provider);
  // it is an observation, not a failure of this evidence run.
  if (text.includes("status of 501")) {
    observations.push(text);
    return;
  }
  errors.push(text);
});

const shot = async (name, label) => {
  await page.screenshot({ path: join(ROOT, name), fullPage: false });
  shots.push({ name, label });
  console.log(`shot ${name}`);
};
const fill = async (selector, value) => {
  const target = page.locator(selector);
  await target.waitFor({ state: "visible", timeout: 20_000 });
  const tag = await target.evaluate((el) => el.tagName);
  if (tag === "INPUT" || tag === "TEXTAREA") await target.fill(value);
  else await target.locator("input,textarea").first().fill(value);
};
const textOf = () => page.evaluate(() => document.body.innerText);
const valueOf = async (selector) => {
  const target = page.locator(selector);
  const tag = await target.evaluate((el) => el.tagName);
  if (tag === "INPUT" || tag === "TEXTAREA") return target.inputValue();
  return target.locator("input,textarea").first().inputValue();
};

try {
  await page.goto(`${BASE}/settings`, { waitUntil: "load" });
  await page.locator('[data-testid="provider-add"]').waitFor({ state: "visible", timeout: 30_000 });
  await page.locator('[data-testid="provider-add"]').click();
  await page.locator('[data-testid="provider-add-dialog"]').waitFor({ state: "visible" });
  await page.waitForTimeout(300);
  await shot("issue82-01-add-browse.png", "添加 Provider：入口");

  await page.locator('[data-testid="provider-add-custom"]').click();
  await page.locator('[data-testid="provider-add-endpoint"]').waitFor({ state: "visible" });
  await fill('[data-testid="provider-add-endpoint"]', BASE_URL);
  await page.locator('[data-testid="provider-add-endpoint-conflict"]').waitFor({ state: "visible", timeout: 5_000 }).catch(() => {});
  const conflict = page.locator('[data-testid="provider-add-endpoint-conflict"]');
  if (await conflict.count()) {
    const ack = page.locator('[data-testid="provider-add-endpoint-ack"]');
    await ack.click({ position: { x: 10, y: 10 } });
    await page.waitForTimeout(200);
  }
  await shot("issue82-02-endpoint.png", "服务地址：真实上游 base URL");
  await page.locator('[data-testid="provider-add-next"]').click();

  await page.locator('[data-testid="provider-add-id"]').waitFor({ state: "visible" });
  await fill('[data-testid="provider-add-id"]', PROVIDER_ID);
  await fill('[data-testid="provider-add-name"]', "Magpie (issue #82)");
  await page.locator('[data-testid="provider-add-credential-service-key"]').waitFor({ state: "visible", timeout: 10_000 });
  await fill('[data-testid="provider-add-credential-service-key"]', KEY);
  await page.locator('[data-testid="provider-add-credential-save"]').click();
  await page.locator('[data-testid="provider-add-credential-preview"]').waitFor({ state: "visible", timeout: 20_000 });
  addCheck("服务密钥写入后只留掩码预览", !(await page.textContent('[data-testid="provider-add-credential-preview"]')).includes(KEY));
  await shot("issue82-03-credential.png", "凭据：服务密钥只写不读，保存后只留掩码");

  await page.locator('[data-testid="provider-add-continue"]').click();
  await page.locator('[data-testid="provider-add-seed-model"]').waitFor({ state: "visible" });
  // The account's documented reference is the display name `free`; the flow must
  // resolve it to the wire id `group/free` against the answered lineup.
  await fill('[data-testid="provider-add-seed-model"]', MODEL_REF);
  await shot("issue82-04-discover.png", "连接测试：探测用模型填上游显示名（free）");
  await page.locator('[data-testid="provider-add-probe"]').click();
  await page.locator('[data-testid="provider-add-model-group/free"]').waitFor({ state: "visible", timeout: 90_000 });
  addCheck("探测真实上游：模型清单出现 group/free", true);
  const summary = page.locator('[data-testid="provider-add-model-summary-group/free"]');
  await summary.scrollIntoViewIfNeeded();
  const summaryText = (await summary.textContent()) || "";
  addCheck("第 4 步显示 group/free 的参数", summaryText.includes("959") || summaryText.includes("983,040") || summaryText.includes("983K"), summaryText);
  addCheck("第 4 步显示图片能力", summaryText.includes("图片"), summaryText);
  addCheck("第 4 步显示工具能力", summaryText.includes("工具"), summaryText);
  addCheck("第 4 步显示思考档 high", summaryText.includes("high"), summaryText);
  const source = page.locator('[data-testid="provider-add-model-source-group/free"]');
  addCheck("来源是上游探测", (await source.textContent()).includes("上游探测"));
  // The label the upstream published is the visible name; the wire id is a mono
  // detail line beside it.
  addCheck("模型库显示上游显示名", (await page.locator('[data-testid="provider-add-model-group/free"]').textContent()).includes("free"));
  addCheck("模型库保留 wire id", (await page.locator('[data-testid="provider-add-model-id-group/free"]').count()) > 0);
  await shot("issue82-05-step4-models.png", "第 4 步 · 模型：group/free（显示名 free）· 959K 上下文 · 64K 输出 · 工具 · 图片 · 思考 high · 上游探测");

  // The search matches the published label too.
  await fill('[data-testid="provider-add-model-search"]', MODEL_REF);
  await page.waitForTimeout(400);
  await page.locator('[data-testid="provider-add-model-group/free"]').waitFor({ state: "visible" });
  addCheck("搜索显示名 free 命中 group/free", true);
  await shot("issue82-06-step4-search-by-label.png", "第 4 步 · 按上游显示名搜索：free → group/free");
  await fill('[data-testid="provider-add-model-search"]', "");
  await page.waitForTimeout(200);

  // The capability panel carries the same facts, editable, sourced upstream.
  await page.locator('[data-testid="provider-add-model-capability-group/free"]').click();
  await page.locator('[data-testid="provider-add-capability-panel"]').waitFor({ state: "visible" });
  await page.locator('[data-testid="provider-add-capability-panel"]').scrollIntoViewIfNeeded();
  await page.waitForTimeout(300);
  // The testID sits on the field wrapper; read the inner input the way the
  // provider-add evidence script does.
  addCheck("参数面板回填真实上游值", (await valueOf('[data-testid="provider-add-capability-context"]')) === "983040");
  addCheck("参数面板回填真实输出上限", (await valueOf('[data-testid="provider-add-capability-max-output"]')) === "65536");
  addCheck("参数面板来源是上游探测", (await page.locator('[data-testid="provider-add-capability-source"]').textContent()).includes("上游探测"));
  await shot("issue82-07-step4-capability-panel.png", "第 4 步 · 参数面板：上下文 983040 / 输出 65536 / 工具 / 图片 / 思考 high");

  // Select the model and finish: the saved document must carry the wire id.
  const row = page.locator('[data-testid="provider-add-model-group/free"]');
  await row.click({ position: { x: 10, y: 10 } });
  const count = page.locator('[data-testid="provider-add-model-count"]');
  if (!(await count.textContent()).includes("已选 1 /")) {
    await row.focus();
    await page.keyboard.press("Space");
  }
  await count.filter({ hasText: "已选 1 /" }).waitFor({ state: "visible", timeout: 5_000 });
  await page.locator('[data-testid="provider-add-finish"]').click();
  await page.locator('[data-testid="provider-add-success-title"]').waitFor({ state: "visible", timeout: 20_000 });
  await shot("issue82-08-success.png", "保存成功：Provider 与模型摘要");
  await page.locator('[data-testid="provider-add-dialog-footer"]').getByText("完成", { exact: true }).click();
  await page.locator('[data-testid="provider-add-dialog"]').waitFor({ state: "detached" });

  // The saved document (advanced) names group/free, not the label free.
  await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  const advanced = page.locator('[data-testid="settings-advanced"]');
  await advanced.scrollIntoViewIfNeeded();
  await advanced.click();
  const raw = await valueOf('[data-testid="settings-raw-document"]');
  const document = JSON.parse(raw);
  const provider = (document.providers || []).find((p) => p.id === PROVIDER_ID);
  addCheck("保存的文档用 wire id group/free", JSON.stringify(provider?.modelIds ?? []) === JSON.stringify(["group/free"]), provider?.modelIds);
  addCheck("保存的文档引用 secret，不含密钥值", String(provider?.access?.ref ?? "").startsWith("secret:"));
  addCheck("页面不出现明文密钥", !(await textOf()).includes(KEY));
  await shot("issue82-09-saved-document.png", "保存后的文档：modelIds 是 group/free，access.ref 指向租户密钥");
} catch (error) {
  errors.push(error?.message ?? String(error));
  await shot("issue82-error.png", "失败现场").catch(() => {});
} finally {
  await browser.close();
}

const report = {
  schemaVersion: 1,
  issue: 82,
  generatedAt: new Date().toISOString(),
  base: BASE,
  providerId: PROVIDER_ID,
  modelReference: MODEL_REF,
  shots,
  checks,
  observations,
  errors,
  totals: { shots: shots.length, failedChecks: checks.filter((c) => !c.ok).length, errors: errors.length },
};
writeFileSync(join(ROOT, "report.json"), JSON.stringify(report, null, 2));
console.log(JSON.stringify(report.totals));
process.exit(report.totals.failedChecks === 0 && errors.length === 0 ? 0 : 1);
