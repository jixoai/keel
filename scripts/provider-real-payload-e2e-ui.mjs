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
// node_modules. `CHROME_PATH` is optional: when set it must name an existing
// executable; when absent Playwright's own Chromium is launched. There is no
// machine-specific browser path in this script.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";

const ROOT = process.env.KEEL_UI_EVIDENCE_DIR || "/tmp/keel-issue82-ui";
const SHOTS = join(ROOT, "screens");
mkdirSync(SHOTS, { recursive: true });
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

const BASE = process.env.KEEL_UI_SERVER || "http://127.0.0.1:13647";
const BASE_URL = process.env.KEEL_UI_BASE_URL || "http://127.0.0.1:13660/v1";
const MODEL_REF = (process.env.KEEL_AITEST_MODEL ?? "").trim(); // the seed the operator types
// The main flow proves the account's label (`free`) resolves to the anchor
// wire id (`group/free`). The label is a substring of the id, so the SEARCH
// check uses a different live row whose label is not in its id: searching
// `latest` must find `comcode/deepseek/deepseek-v4.1-flash` and hide group/free.
const MODEL_ID = (process.env.KEEL_UI_MODEL_ID ?? "group/free").trim();
const MODEL_LABEL = (process.env.KEEL_UI_MODEL_LABEL ?? "free").trim();
const CONTEXT_INPUT = (process.env.KEEL_UI_CONTEXT ?? "983040").trim();
const OUTPUT_INPUT = (process.env.KEEL_UI_MAX_OUTPUT ?? "65536").trim();
const CONTEXT_TEXT = (process.env.KEEL_UI_CONTEXT_TEXT ?? "983,040").trim();
const OUTPUT_TEXT = (process.env.KEEL_UI_OUTPUT_TEXT ?? "65,536").trim();
const SEARCH_MODEL_ID = (process.env.KEEL_UI_SEARCH_MODEL_ID ?? "comcode/deepseek/deepseek-v4.1-flash").trim();
const SEARCH_MODEL_LABEL = (process.env.KEEL_UI_SEARCH_MODEL_LABEL ?? "DeepSeek V4.1 Flash (latest)").trim();
const SEARCH_QUERY = (process.env.KEEL_UI_SEARCH_QUERY ?? "latest").trim();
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

const headSha = (() => {
  try {
    return execFileSync("git", ["rev-parse", "HEAD"], { encoding: "utf8" }).trim();
  } catch {
    return "";
  }
})();

const writeReport = (extra = {}) => {
  const report = {
    schemaVersion: 1,
    issue: 82,
    generatedAt: new Date().toISOString(),
    headSha,
    base: BASE,
    providerId: PROVIDER_ID,
    modelReference: MODEL_REF,
    modelId: MODEL_ID,
    modelLabel: MODEL_LABEL,
    shots,
    checks,
    observations,
    errors,
    totals: { shots: shots.length, failedChecks: checks.filter((c) => !c.ok).length, errors: errors.length },
    ...extra,
  };
  writeFileSync(join(ROOT, "report.json"), JSON.stringify(report, null, 2));
  return report;
};

const blocked = (message) => {
  errors.push(message);
  writeReport({ blocked: true });
  console.error(`BLOCKED: ${message}`);
  process.exit(2);
};

if (!MODEL_REF) {
  blocked("KEEL_AITEST_MODEL is not set; source the test account's env file (the value is never printed)");
}

let chromium;
try {
  ({ chromium } = await loadPlaywright());
} catch (error) {
  blocked(`Playwright is not available (${error?.message ?? error}); set PLAYWRIGHT_CORE or install playwright-core`);
}

const CHROME = (process.env.CHROME_PATH ?? "").trim();
if (CHROME && !existsSync(CHROME)) {
  blocked(`CHROME_PATH=${CHROME} does not exist; point it at a Chromium executable or unset it to use Playwright's browser`);
}

let browser;
try {
  browser = await chromium.launch({
    headless: true,
    ...(CHROME ? { executablePath: CHROME } : {}),
  });
} catch (error) {
  blocked(`could not launch a browser (${error?.message ?? error}); set CHROME_PATH or install Playwright's Chromium`);
}
const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
const page = await context.newPage();
page.on("pageerror", (error) => errors.push(error.message));
page.on("response", (response) => {
  try {
    const path = new URL(response.url()).pathname;
    if (response.status() === 501 && (path.endsWith("/v1/models") || path.endsWith("/v1/providers"))) {
      observations.push(`${response.status()} ${path}`);
    }
  } catch {
    // A non-URL response is not a catalog answer; ignore its shape.
  }
});
page.on("console", (message) => {
  if (message.type() !== "error") return;
  const text = message.text();
  // Only a 501 on /v1/models or /v1/providers is the documented pre-existing
  // empty-deployment answer. Any other 501 is an error of this run.
  if (text.includes("status of 501")) {
    const url = message.location()?.url ?? "";
    if (/\/v1\/(models|providers)(?:[?#]|$)/.test(url)) {
      observations.push(text);
      return;
    }
  }
  errors.push(text);
});

const shot = async (name, label) => {
  await page.screenshot({ path: join(SHOTS, name), fullPage: false });
  shots.push({ name: `screens/${name}`, label });
  console.log(`shot screens/${name}`);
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
const modelRow = (id) => page.locator(`[data-testid="provider-add-model-${id}"]`);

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
  await shot("issue82-02-endpoint.png", "服务地址：本地录制代理（上游凭据不进入浏览器）");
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
  // The operator types the published label, not the wire id. The flow must
  // resolve it to the id against the answered lineup.
  await fill('[data-testid="provider-add-seed-model"]', MODEL_REF);
  await shot("issue82-04-discover.png", `连接测试：探测用模型填上游显示名（${MODEL_REF}）`);
  await page.locator('[data-testid="provider-add-probe"]').click();
  await modelRow(MODEL_ID).waitFor({ state: "visible", timeout: 90_000 });
  const countText = (await page.locator('[data-testid="provider-add-model-count"]').textContent()) ?? "";
  addCheck("探测真实上游：模型清单计数为 365", /\/ 365$/.test(countText.trim()), countText);
  const summary = page.locator(`[data-testid="provider-add-model-summary-${MODEL_ID}"]`);
  await summary.scrollIntoViewIfNeeded();
  const summaryText = (await summary.textContent()) || "";
  addCheck(`第 4 步显示 ${MODEL_ID} 的参数`, summaryText.includes(CONTEXT_TEXT) && summaryText.includes(OUTPUT_TEXT), summaryText);
  addCheck("第 4 步显示图片能力", summaryText.includes("图片"), summaryText);
  addCheck("第 4 步显示工具能力", summaryText.includes("工具"), summaryText);
  addCheck("第 4 步显示思考档 high", summaryText.includes("high"), summaryText);
  const source = page.locator(`[data-testid="provider-add-model-source-${MODEL_ID}"]`);
  addCheck("来源是上游探测", (await source.textContent()).includes("上游探测"));
  // The label the upstream published is the visible name; the wire id is a mono
  // detail line beside it. Comparing the whole label (not a substring) is
  // discriminating: the id does not contain the label.
  const rowLabel = ((await modelRow(MODEL_ID).textContent()) ?? "").trim();
  addCheck("模型库显示上游显示名", rowLabel === MODEL_LABEL, { got: rowLabel, want: MODEL_LABEL });
  addCheck("模型库保留 wire id", (await page.locator(`[data-testid="provider-add-model-id-${MODEL_ID}"]`).count()) > 0);
  await shot("issue82-05-step4-models.png", `第 4 步 · 模型：${MODEL_ID}（显示名 ${MODEL_LABEL}）· ${CONTEXT_TEXT} 上下文 · ${OUTPUT_TEXT} 输出 · 工具 · 图片 · 思考 high · 上游探测`);

  // The search matches a published label that is NOT a substring of the id:
  // querying `latest` finds the DeepSeek row and hides group/free. Searching
  // `free` would pass on the id alone, so this is the discriminating check.
  await fill('[data-testid="provider-add-model-search"]', SEARCH_QUERY);
  await page.waitForTimeout(400);
  await modelRow(SEARCH_MODEL_ID).waitFor({ state: "visible" });
  const searchLabel = ((await modelRow(SEARCH_MODEL_ID).textContent()) ?? "").trim();
  const hidden = await modelRow(MODEL_ID).count();
  addCheck(
    `搜索显示名 ${SEARCH_QUERY} 命中 ${SEARCH_MODEL_ID} 且排除 ${MODEL_ID}`,
    hidden === 0 && searchLabel === SEARCH_MODEL_LABEL,
    { hidden, got: searchLabel, want: SEARCH_MODEL_LABEL },
  );
  await shot("issue82-06-step4-search-by-label.png", `第 4 步 · 按上游显示名搜索：${SEARCH_QUERY} → ${SEARCH_MODEL_ID}`);
  await fill('[data-testid="provider-add-model-search"]', "");
  await page.waitForTimeout(200);

  // The capability panel carries the same facts, editable, sourced upstream.
  await page.locator(`[data-testid="provider-add-model-capability-${MODEL_ID}"]`).click();
  await page.locator('[data-testid="provider-add-capability-panel"]').waitFor({ state: "visible" });
  await page.locator('[data-testid="provider-add-capability-panel"]').scrollIntoViewIfNeeded();
  await page.waitForTimeout(300);
  // The testID sits on the field wrapper; read the inner input the way the
  // provider-add evidence script does.
  addCheck("参数面板回填真实上游值", (await valueOf('[data-testid="provider-add-capability-context"]')) === CONTEXT_INPUT);
  addCheck("参数面板回填真实输出上限", (await valueOf('[data-testid="provider-add-capability-max-output"]')) === OUTPUT_INPUT);
  addCheck("参数面板来源是上游探测", (await page.locator('[data-testid="provider-add-capability-source"]').textContent()).includes("上游探测"));
  await shot("issue82-07-step4-capability-panel.png", `第 4 步 · 参数面板：上下文 ${CONTEXT_INPUT} / 输出 ${OUTPUT_INPUT} / 工具 / 图片 / 思考 high`);

  // Select the model and finish: the saved document must carry the wire id.
  const row = modelRow(MODEL_ID);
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

  // The saved document (advanced) names the wire id, not the label.
  await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  const advanced = page.locator('[data-testid="settings-advanced"]');
  await advanced.scrollIntoViewIfNeeded();
  await advanced.click();
  const raw = await valueOf('[data-testid="settings-raw-document"]');
  const document = JSON.parse(raw);
  const provider = (document.providers || []).find((p) => p.id === PROVIDER_ID);
  addCheck(`保存的文档用 wire id ${MODEL_ID}`, JSON.stringify(provider?.modelIds ?? []) === JSON.stringify([MODEL_ID]), provider?.modelIds);
  addCheck("保存的文档引用 secret，不含密钥值", String(provider?.access?.ref ?? "").startsWith("secret:"));
  addCheck("页面不出现明文密钥", !(await textOf()).includes(KEY));
  await shot("issue82-09-saved-document.png", `保存后的文档：modelIds 是 ${MODEL_ID}，access.ref 指向租户密钥`);
} catch (error) {
  errors.push(error?.message ?? String(error));
  await shot("issue82-error.png", "失败现场").catch(() => {});
} finally {
  await browser.close();
}

const report = writeReport();
console.log(JSON.stringify(report.totals));
process.exit(report.totals.failedChecks === 0 && errors.length === 0 ? 0 : 1);
