#!/usr/bin/env node
// Browser evidence for keel-identity-ux + keel-account-api-keys.
//
// Real screenshots of the packaged web build on the fixture transport:
//
//   cd web && nsh package --target web -o dist/web/keel
//   (cd dist/web/keel/Keel && python3 /tmp/keel-serve.py "$PWD" 13691)
//   PLAYWRIGHT_CORE=/path/to/playwright-core \
//     node scripts/identity-evidence.mjs
//
// The script only reads the fixture (?fixture=1); it never talks to a live
// deployment and never writes product state. Screenshots go to the two
// OpenSpec changes' evidence/screens directories, with one report.json and
// index.html per change.
//
// `--reports-only` rebuilds both index.html files from report.json, optionally
// merging a visual review file (`VISION_REVIEW=/path/to/review.json`).
import { mkdirSync, readFileSync, writeFileSync, existsSync, createReadStream, statSync, readdirSync, unlinkSync } from "node:fs";
import { createServer } from "node:http";
import { join, relative } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { createRequire } from "node:module";
import { inflateSync } from "node:zlib";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
let BASE = (process.env.E2E_BASE || "").replace(/\/$/, "");
const LOCAL_PORT = Number(process.env.E2E_PORT || 13691);
const CHROME =
  process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const VIEWPORT_PHONE = { width: 390, height: 844 };
const VIEWPORT_DESKTOP = { width: 1440, height: 1000 };

const CHANGE_ROOTS = {
  identity: join(REPO, "openspec/changes/archive/2026-12-04-keel-identity-ux/evidence"),
  keys: "/tmp/identity-keys-evidence",
};
for (const root of Object.values(CHANGE_ROOTS)) mkdirSync(join(root, "screens"), { recursive: true });


// A normal run owns these two evidence trees: clear the screens it generated so
// a repeat run cannot leave a stale shot that no report mentions.
const cleanScreens = () => {
  for (const root of Object.values(CHANGE_ROOTS)) {
    for (const file of readdirSync(join(root, "screens"))) {
      if (file.endsWith(".png")) unlinkSync(join(root, "screens", file));
    }
  }
};

const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) {
    return import(pathToFileURL(PLAYWRIGHT).href);
  }
  try {
    const resolved = requireFromHere.resolve("playwright-core");
    return requireFromHere(resolved);
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

const reportsOnly = process.argv.includes("--reports-only");
let chromium = null;
if (!reportsOnly) {
  const playwright = await loadPlaywright();
  chromium = playwright.chromium;
}

const stamp = () => new Date().toISOString();
const nowLabel = () =>
  new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(new Date());

const screenshots = [];
const steps = [];
const checks = [];
const errors = { console: [], page: [], failedRequests: [], httpErrors: [], ignoredFailedRequests: [] };
const findings = [];
const states = [];
let browser = null;
let currentFlow = "";

const addCheck = (label, ok, detail = null) => {
  const entry = { label, ok: Boolean(ok), detail, flow: currentFlow };
  checks.push(entry);
  if (!ok) console.error(`FAIL ${label}${detail ? `: ${JSON.stringify(detail)}` : ""}`);
  return entry;
};

const addFinding = (finding) => {
  findings.push(finding);
  console.error(`FINDING [${finding.severity}] ${finding.title}`);
};

const withFixture = (path) =>
  `${BASE}${path}${path.includes("?") ? "&" : "?"}fixture=1`;

const attach = (page, flow) => {
  page.on("console", (message) => {
    if (message.type() !== "error") return;
    const location = message.location();
    if ((location.url || "").includes("favicon.ico")) return;
    errors.console.push({ flow, text: message.text(), url: location.url || null });
  });
  page.on("pageerror", (error) => {
    errors.page.push({ flow, message: error.message, stack: error.stack || null });
  });
  page.on("requestfailed", (request) => {
    const failure = request.failure()?.errorText || "";
    const line = { flow, method: request.method(), url: request.url(), error: failure };
    if (failure.includes("ERR_ABORTED") || failure.includes("ERR_CONNECTION_RESET")) {
      errors.ignoredFailedRequests.push(line);
      return;
    }
    errors.failedRequests.push(line);
  });
  page.on("response", (response) => {
    if (response.status() < 400) return;
    errors.httpErrors.push({
      flow,
      status: response.status(),
      url: response.url(),
      type: response.request().resourceType(),
    });
  });
};

const newFlow = async (flow, viewport) => {
  currentFlow = flow;
  const context = await browser.newContext({ viewport, deviceScaleFactor: 1 });
  const page = await context.newPage();
  page.setDefaultTimeout(20_000);
  attach(page, flow);
  return { context, page };
};

const settle = async (page, ms = 450) => {
  await page.waitForTimeout(ms);
  await page.evaluate(() => document.fonts?.ready).catch(() => {});
};

const go = async (page, path, readySelector) => {
  await page.goto(withFixture(path), { waitUntil: "load", timeout: 60_000 });
  await page.waitForSelector('[data-testid="keel-system-bar"]', { timeout: 30_000 });
  if (readySelector) await page.waitForSelector(readySelector, { state: "visible", timeout: 30_000 });
  await settle(page);
};

const click = async (page, testID) => {
  await page.locator(`[data-testid="${testID}"]`).first().click();
};

const fill = async (page, testID, value) => {
  const input = page.locator(`[data-testid="${testID}"]`).locator("input, textarea").first();
  await input.fill(value);
};

const fillPersona = async (page, testID, value) => {
  await page.locator(`[data-testid="${testID}"]`).first().click();
  await page.keyboard.insertText(value);
  await page.waitForTimeout(250);
};

const chooseOption = async (page, testID, name) => {
  const pick = async () => {
    await page.locator(`[data-testid="${testID}"]`).first().click();
    await page.waitForTimeout(300);
    const option = page.getByRole("option", { name }).first();
    await option.waitFor({ state: "visible", timeout: 6_000 });
    await option.click();
    await page.waitForTimeout(300);
  };
  try {
    await pick();
  } catch {
    await page.keyboard.press("Escape");
    await page.waitForTimeout(800);
    await pick();
  }
};

const bodyText = async (page) => page.locator("body").innerText();
const cjkCount = (text) => (text.match(/[\u3400-\u9fff]/g) || []).length;
// Interfaces under test must be translated; fixture record values (person and
// group names, audit descriptions) stay Chinese in both locales.
const zhUiTerms = /账号|权限组|成员|搜索|新建|名称|删除|添加|角色|能力|加载|失败|重试|设置/g;
const stripRecordData = (text) =>
  text
    .split("\n")
    .filter((line) => !/^Last activity\b/.test(line.trim()))
    .join("\n");
const zhUiMatches = (text) =>
  [...new Set([...text.matchAll(zhUiTerms)].map((match) => {
    const start = Math.max(0, match.index - 12);
    return text.slice(start, match.index + match[0].length + 12).replace(/\n/g, " ");
  }))];

const overflowAt = async (page) =>
  page.evaluate(() => {
    const viewport = window.innerWidth;
    const doc = document.documentElement;
    const offenders = [];
    for (const element of document.querySelectorAll("body *")) {
      const style = getComputedStyle(element);
      if (style.display === "none" || style.visibility === "hidden" || style.opacity === "0") continue;
      const rect = element.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) continue;
      if (rect.right <= viewport + 2 && rect.left >= -2) continue;
      let clipped = false;
      for (let parent = element.parentElement; parent && parent !== document.body; parent = parent.parentElement) {
        const parentStyle = getComputedStyle(parent);
        if (["auto", "scroll", "hidden", "clip"].includes(parentStyle.overflowX)) {
          clipped = true;
          break;
        }
      }
      if (clipped) continue;
      offenders.push({
        tag: element.tagName,
        testID: element.getAttribute("data-testid"),
        left: Math.round(rect.left),
        right: Math.round(rect.right),
        width: Math.round(rect.width),
        text: (element.textContent || "").trim().slice(0, 60),
      });
    }
    return {
      innerWidth: viewport,
      docScrollWidth: doc.scrollWidth,
      bodyScrollWidth: document.body.scrollWidth,
      offenderCount: offenders.length,
      offenders: offenders.slice(0, 12),
    };
  });

// ---- PNG statistics (no dependencies) -------------------------------------
const pngStats = (buffer) => {
  let pos = 8;
  let width = 0;
  let height = 0;
  let bitDepth = 0;
  let colorType = 0;
  const idat = [];
  while (pos + 12 <= buffer.length) {
    const length = buffer.readUInt32BE(pos);
    const type = buffer.toString("ascii", pos + 4, pos + 8);
    const data = buffer.subarray(pos + 8, pos + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      bitDepth = data[8];
      colorType = data[9];
    } else if (type === "IDAT") {
      idat.push(data);
    } else if (type === "IEND") {
      break;
    }
    pos += 12 + length;
  }
  const base = { width, height, decoded: false };
  if (!width || !height || bitDepth !== 8 || ![2, 6].includes(colorType)) return base;
  try {
    const bpp = colorType === 6 ? 4 : 3;
    const stride = width * bpp;
    const raw = inflateSync(Buffer.concat(idat));
    const out = Buffer.alloc(stride * height);
    let cursor = 0;
    for (let y = 0; y < height; y += 1) {
      const filter = raw[cursor++];
      const row = y * stride;
      const previous = (y - 1) * stride;
      for (let x = 0; x < stride; x += 1) {
        const value = raw[cursor++];
        const left = x >= bpp ? out[row + x - bpp] : 0;
        const up = y > 0 ? out[previous + x] : 0;
        const upperLeft = x >= bpp && y > 0 ? out[previous + x - bpp] : 0;
        let predictor = 0;
        if (filter === 1) predictor = left;
        else if (filter === 2) predictor = up;
        else if (filter === 3) predictor = Math.floor((left + up) / 2);
        else if (filter === 4) {
          const p = left + up - upperLeft;
          const pa = Math.abs(p - left);
          const pb = Math.abs(p - up);
          const pc = Math.abs(p - upperLeft);
          predictor = pa <= pb && pa <= pc ? left : pb <= pc ? up : upperLeft;
        } else if (filter !== 0) {
          throw new Error(`unsupported PNG filter ${filter}`);
        }
        out[row + x] = (value + predictor) & 255;
      }
    }
    const colors = new Set();
    let sum = 0;
    let sumSquares = 0;
    let samples = 0;
    const stepX = Math.max(1, Math.floor(width / 160));
    const stepY = Math.max(1, Math.floor(height / 120));
    for (let y = 0; y < height; y += stepY) {
      for (let x = 0; x < width; x += stepX) {
        const index = y * stride + x * bpp;
        const r = out[index];
        const g = out[index + 1];
        const b = out[index + 2];
        const luma = 0.2126 * r + 0.7152 * g + 0.0722 * b;
        sum += luma;
        sumSquares += luma * luma;
        samples += 1;
        colors.add(((r >> 3) << 10) | ((g >> 3) << 5) | (b >> 3));
      }
    }
    const mean = sum / samples;
    const variance = Math.max(0, sumSquares / samples - mean * mean);
    const stddev = Math.sqrt(variance);
    return {
      ...base,
      decoded: true,
      mean: Number(mean.toFixed(1)),
      stddev: Number(stddev.toFixed(1)),
      uniqueColors: colors.size,
      nonBlank: colors.size > 3 && stddev > 1,
    };
  } catch (error) {
    return { ...base, decodeError: String(error) };
  }
};

const pickRoots = (changes) => {
  if (!changes || changes.includes("both")) return ["identity", "keys"];
  return changes;
};

const shot = async (page, name, label, step, options = {}) => {
  const changes = options.changes || (step ? step.changes : ["identity"]);
  const roots = pickRoots(changes);
  const settleMs = options.settleMs === undefined ? 350 : options.settleMs;
  if (settleMs) await page.waitForTimeout(settleMs);
  const overflow = options.overflow === false ? null : await overflowAt(page);
  const buffer = await page.screenshot({ animations: "disabled", caret: "hide" });
  const writtenTo = [];
  for (const change of roots) {
    const target = join(CHANGE_ROOTS[change], "screens", name);
    writeFileSync(target, buffer);
    writtenTo.push(relative(CHANGE_ROOTS[change], target));
  }
  const stats = pngStats(buffer);
  const entry = {
    file: name,
    label,
    changes,
    width: stats.width,
    height: stats.height,
    bytes: buffer.length,
    decoded: Boolean(stats.decoded),
    mean: stats.mean ?? null,
    stddev: stats.stddev ?? null,
    uniqueColors: stats.uniqueColors ?? null,
    nonBlank: stats.nonBlank ?? false,
    overflow,
    vision: { status: "pending", notes: "" },
    screen: writtenTo[0],
  };
  screenshots.push(entry);
  if (step) step.screens.push({ name, label, changes });
  if (stats.decoded) {
    addCheck(
      `${name} 尺寸与非空`,
      stats.width === (options.width || page.viewportSize().width) &&
        stats.height === (options.height || page.viewportSize().height) &&
        stats.nonBlank,
      {
        width: stats.width,
        height: stats.height,
        bytes: buffer.length,
        mean: stats.mean,
        stddev: stats.stddev,
        uniqueColors: stats.uniqueColors,
      },
    );
  } else {
    addCheck(`${name} 可解码 PNG`, false, stats);
  }
  if (overflow) {
    addCheck(
      `${name} 无横向溢出`,
      overflow.docScrollWidth <= overflow.innerWidth + 1 &&
        overflow.bodyScrollWidth <= overflow.innerWidth + 1 &&
        overflow.offenderCount === 0,
      overflow,
    );
  }
  console.log(`shot ${name}`);
  return entry;
};

const step = (id, title, description, changes = ["identity"]) => {
  const entry = { id, title, description, changes, screens: [], checks: [], notes: [] };
  steps.push(entry);
  return entry;
};

const addStepCheck = (stepEntry, label, ok, detail = null) => {
  const entry = addCheck(label, ok, detail);
  stepEntry.checks.push(entry);
  return entry;
};

const describeBrowser = async () => {
  if (reportsOnly) return null;
  return browser.version();
};

// ---------------------------------------------------------------------------
// Flows

const botName = (suffix) => `验收机器人${suffix}`;
const accountName = (kind, suffix) => `${kind}${suffix}`;

async function flowBotCreate() {
  const { context, page } = await newFlow("bot-create-1440", VIEWPORT_DESKTOP);
  try {
    await go(page, "/bots", '[data-testid="bots-create"]');
    const s1 = step(
      "bot-index",
      "Bot 索引：创建入口",
      "从员工 / Bot 索引进入新建流程；索引显示现有 7 个 Bot（含 1 个已归档）。",
    );
    await shot(page, "id-01-bots-index-1440.png", "Bot 索引（创建前）", s1);

    const suffix = String(Date.now()).slice(-4);
    const name = botName(suffix);
    const username = `e2e-bot-${suffix}`;
    const persona = "你是一名验收助手：先核对事实，再给出结论；无法核实的内容明确标注。";

    const s2 = step(
      "bot-create-form",
      "新建 Bot：人设编辑器",
      "Bot 创建对话框用 Markdown 人设编辑器替代旧的 Profile 选择；填写名称、账号用户名、人设与默认模型。",
    );
    await click(page, "bots-create");
    await page.waitForSelector('[data-testid="bot-create-dialog"]', { state: "visible" });
    await shot(page, "id-02-bot-create-empty-1440.png", "新建 Bot（空表单）", s2);
    await fill(page, "bot-create-name", name);
    await fill(page, "bot-create-username", username);
    await fillPersona(page, "bot-create-persona", persona);
    await chooseOption(page, "bot-create-model", /DeepSeek V4\.1 Flash · s2api/);
    const personaValue = await page
      .locator('[data-testid="bot-create-persona"]')
      .innerText();
    addStepCheck(s2, "人设编辑器已接收 Markdown 文本", personaValue.includes("验收助手"), personaValue.slice(0, 120));
    await shot(page, "id-03-bot-create-filled-1440.png", "新建 Bot（已填写人设与模型）", s2);

    const s3 = step(
      "bot-create-submit",
      "提交创建：自动打开新 Bot",
      "提交后对话框关闭并自动进入新 Bot；“身份”页核对人设已读取。",
    );
    await click(page, "bot-create-confirm");
    await page.waitForSelector('[data-testid="bot-create-dialog"]', { state: "detached", timeout: 20_000 });
    await page.waitForTimeout(1200);
    const afterSubmit = {
      url: page.url(),
      botPage: await page.locator('[data-testid="bot-page"]').count(),
      dialog: await page.locator('[data-testid="bot-create-dialog"]').count(),
    };
    addStepCheck(
      s3,
      "创建后自动打开新 Bot（规格要求）",
      afterSubmit.botPage === 1,
      afterSubmit,
    );
    if (afterSubmit.botPage !== 1) {
      addFinding({
        severity: "P1",
        changes: ["identity"],
        title: "Bot 创建成功后没有自动打开新 Bot：路由被 NSH 历史同步回退",
        detail:
          "创建成功时对话框关闭与 store.openBot(created.botId) 同时发生；NSH Player.syncHistory 在模态深度下降时执行 history.go(-1)，把刚 push 的 /bots/<id> 回退成 /bots。页面停留在索引。桌面与浏览器实测均复现。",
        files: [
          "web/src/screens/books/bots.tsx（创建成功回调调用 store.openBot）",
          "web/src/data/store.ts（go/navigate 写地址栏）",
          "web/host.js（keel.navigate → history.pushState）",
          "浏览器运行时 nsh.js（Player.syncHistory → history.go(-1)）",
        ],
        evidence: ["id-04-bots-index-after-create-1440.png"],
      });
    }
    if (afterSubmit.botPage === 1) {
      await page.waitForSelector('[data-testid="bot-page"]', { state: "visible", timeout: 20_000 });
      await shot(page, "id-04-bot-detail-after-create-1440.png", "创建后：自动打开新 Bot", s3);
    } else {
      const row = page
        .locator('[data-testid^="bot-row-"]')
        .filter({ hasText: name })
        .first();
      await row.waitFor({ state: "visible", timeout: 20_000 });
      await shot(page, "id-04-bots-index-after-create-1440.png", "创建后：新 Bot 出现在索引", s3);
      await row.locator('[role="button"]').first().click();
      await page.waitForSelector('[data-testid="bot-page"]', { state: "visible", timeout: 20_000 });
    }
    await click(page, "bot-section-identity");
    await page.waitForSelector('[data-testid="bot-identity"]', { state: "visible", timeout: 20_000 });
    await page.waitForTimeout(700);
    const identityText = await page.locator('[data-testid="bot-identity"]').innerText();
    const wholeText = await bodyText(page);
    addStepCheck(s2, "Bot 身份页读出人设文本", identityText.includes("验收助手"), identityText.slice(0, 200));
    addStepCheck(s2, "Bot 身份页没有“人设未读取”", !wholeText.includes("人设未读取"), null);
    await shot(page, "id-05-bot-identity-persona-1440.png", "新 Bot 身份：人设已读取", s3);
  } finally {
    await context.close();
  }
}

async function flowAccountDialog() {
  const { context, page } = await newFlow("account-dialog-1440", VIEWPORT_DESKTOP);
  try {
    await go(page, "/identity/accounts", '[data-testid="accounts-create"]');
    const s1 = step(
      "account-tabs",
      "新建账号：用户 / 精灵 / 服务三个 tab",
      "同一个新建账号对话框承载三种类型：用户要密码；精灵要人设与默认模型；服务只要用户名，创建时签发账号级密钥。",
    );
    await click(page, "accounts-create");
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "visible" });
    await shot(page, "id-06-account-create-human-1440.png", "新建账号：用户 tab", s1);
    await click(page, "account-create-kind-bot");
    await page.waitForTimeout(400);
    await page
      .locator('[data-testid="account-create-persona"]')
      .scrollIntoViewIfNeeded()
      .catch(() => {});
    await shot(page, "id-07-account-create-sprite-1440.png", "新建账号：精灵 tab（人设 + 模型）", s1);
    await click(page, "account-create-kind-service");
    await page.waitForTimeout(400);
    const serviceText = await page.locator('[data-testid="account-create-dialog"]').innerText();
    addStepCheck(s1, "服务 tab 不显示密码与人设", !serviceText.includes("临时密码") && !serviceText.includes("人设"), serviceText.slice(0, 200));
    await shot(page, "id-08-account-create-service-1440.png", "新建账号：服务 tab", s1);

    const s2 = step(
      "account-human-success",
      "用户成功面：一次性临时密码",
      "提交用户账号后，成功面只显示一次生成的临时密码，并说明关闭后如何重置。",
    );
    await click(page, "account-create-kind-human");
    const suffix = String(Date.now()).slice(-4);
    const username = `e2e-human-${suffix}`;
    await fill(page, "account-create-username", username);
    await fill(page, "account-create-name", accountName("验收用户", suffix));
    await shot(page, "id-09-account-human-form-1440.png", "用户 tab：用户名与临时密码", s1);
    await click(page, "account-create-submit");
    await page.waitForFunction(
      () => (document.querySelector('[data-testid="account-create-dialog"]')?.innerText || "").includes("临时密码（只显示这一次）"),
      null,
      { timeout: 15_000 },
    );
    const successText = await page.locator('[data-testid="account-create-dialog"]').innerText();
    addStepCheck(s2, "用户成功面显示一次性临时密码", successText.includes("临时密码（只显示这一次）"), successText.slice(0, 260));
    await shot(page, "id-10-account-human-success-1440.png", "用户创建成功：一次性临时密码", s2);
  } finally {
    await context.close();
  }
}

async function flowSpriteCreate() {
  const { context, page } = await newFlow("sprite-create-1440", VIEWPORT_DESKTOP);
  try {
    await go(page, "/bots", '[data-testid="bots-create-sprite"]');
    const s1 = step(
      "sprite-fixed-dialog",
      "Bot 章固定精灵模式：真实 Bot + 一次性 bot key",
      "从 Bot 章打开的账号对话框固定为精灵，类型 tab 隐藏；成功后展示通过 Bot 路由签发的一次性密钥。",
    );
    await click(page, "bots-create-sprite");
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "visible" });
    const fixedText = await page.locator('[data-testid="account-create-dialog"]').innerText();
    addStepCheck(s1, "固定精灵模式隐藏类型 tab", !fixedText.includes("用户\n精灵\n服务"), fixedText.slice(0, 180));
    const suffix = String(Date.now()).slice(-4);
    const name = accountName("验收精灵", suffix);
    const username = `e2e-sprite-${suffix}`;
    await fill(page, "account-create-username", username);
    await fill(page, "account-create-name", name);
    await fillPersona(page, "account-create-persona", "你是验收精灵：回答前先核对证据，再给结论。");
    await chooseOption(page, "account-create-model", /deepseek.*· s2api/i);
    await shot(page, "id-11-account-sprite-fixed-1440.png", "固定精灵模式：用户名、人设与模型", s1);
    await click(page, "account-create-submit");
    await page.waitForSelector('[data-testid="account-create-issued-key-value"]', { state: "visible", timeout: 20_000 });
    const key = await page.locator('[data-testid="account-create-issued-key-value"]').inputValue();
    addStepCheck(s1, "精灵成功面展示一次性 Bot key", key.length > 8, key);
    if (!key.startsWith("keel_bot_")) {
      addFinding({
        severity: "P2",
        changes: ["identity", "keys"],
        title: "fixture 的精灵密钥明文前缀不是产品契约的 keel_bot_",
        detail:
          `成功面实际显示 ${key.slice(0, 12)}…；产品规格与账号密钥改动都写 keel_bot_<…>。fixture 的 issueBotKey 仍返回 kb_new_<uuid>，与真实 Bot 密钥形状不一致；这是证据夹具与产品契约的偏差，不是本次 UI 的失败。`,
        files: ["web/src/data/fixture-identity.ts（issueBotKey 返回 kb_new_…）"],
        evidence: ["id-12-account-sprite-success-1440.png"],
      });
    }
    await shot(page, "id-12-account-sprite-success-1440.png", "精灵成功：一次性 bot key", s1);

    // Close and prove a real Bot exists through the new service account's
    // Bot section. The fixture has no identity stream, so the already-loaded
    // Bot index is stale after this create; the account detail read is the
    // authoritative check that the Bot row exists.
    await page.locator('[data-testid="account-create-dialog-footer"]').getByRole("button", { name: "关闭", exact: true }).click();
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "detached" });
    await click(page, "books-settings");
    await page.waitForSelector('[data-testid="settings-section-general"]', { state: "visible", timeout: 20_000 });
    await click(page, "settings-section-general");
    await page.waitForSelector('[data-testid="books-chapter-identity"]', { state: "visible", timeout: 20_000 });
    await click(page, "books-chapter-identity");
    await page.waitForSelector('[data-testid="accounts-create"]', { state: "visible", timeout: 20_000 });
    const accountRow = page
      .locator('[data-testid^="account-row-"]')
      .filter({ hasText: username })
      .first();
    await accountRow.waitFor({ state: "visible", timeout: 20_000 });
    await accountRow.click();
    await page.waitForSelector('[data-testid="account-page-scroll"]', { state: "visible" });
    await page.waitForTimeout(700);
    await click(page, "account-section-bots");
    await page.waitForSelector('[data-testid="account-bots"]', { state: "visible" });
    await page.waitForTimeout(700);
    const botsText = await page.locator('[data-testid="account-bots"]').innerText();
    addStepCheck(s1, "精灵账号的 Bot 区列出刚创建的真实 Bot", botsText.includes(name), botsText.slice(0, 220));
    await shot(page, "id-13-sprite-account-bots-1440.png", "精灵创建后：账号的 Bot 区证明真实 Bot 存在", s1);
  } finally {
    await context.close();
  }
}

async function flowGroups() {
  const { context, page } = await newFlow("groups-1440", VIEWPORT_DESKTOP);
  try {
    await go(page, "/identity/groups", '[data-testid^="group-row-"]');
    const rows = page.locator('[data-testid^="group-row-"]');
    const superRow = rows.filter({ hasText: "超级管理员" }).first();
    const tenantRow = rows.filter({ hasText: "租户管理员" }).first();

    const s1 = step(
      "group-super-admin",
      "超级管理员：成员入口因 grant 子集不足禁用",
      "内置组的授权只读；当前租户管理员的授予范围覆盖不了“全部”，所以超级管理员组不显示添加成员按钮，并给出原因。",
    );
    await superRow.click();
    await page.waitForSelector('[data-testid="group-page-scroll"]', { state: "visible" });
    await page.waitForSelector('[data-testid="group-preset-description"]', { state: "visible" }).catch(() => {});
    await page.locator('[data-testid="group-members"]').scrollIntoViewIfNeeded();
    await page.waitForTimeout(500);
    const superMembers = await page.locator('[data-testid="group-members"]').innerText();
    const addCount = await page.locator('[data-testid="group-add-member"]').count();
    addStepCheck(s1, "超级管理员组无添加成员入口", addCount === 0, { addCount });
    addStepCheck(s1, "显示了不能添加成员的原因", superMembers.includes("缺少这个组里某些能力的授予范围") && superMembers.includes("不能添加成员"), superMembers.slice(0, 220));
    await shot(page, "id-14-group-super-admin-members-1440.png", "超级管理员：成员区不可添加及原因", s1);

    const s2 = step(
      "group-grants-readonly",
      "内置组授权只读",
      "超级管理员的权限矩阵保留只读：没有可编辑的授权控件，另存为副本仍是定制路径。",
    );
    await page.locator('[data-testid="group-matrix"]').scrollIntoViewIfNeeded();
    await page.waitForTimeout(500);
    const matrixText = await page.locator('[data-testid="group-matrix"]').innerText();
    addStepCheck(s2, "权限矩阵显示只读", matrixText.includes("只读"), matrixText.slice(0, 120));
    await shot(page, "id-15-group-super-admin-grants-1440.png", "超级管理员：授权矩阵只读", s2);

    const s3 = step(
      "group-tenant-members",
      "租户管理员：添加 / 移除成员",
      "内置组的成员仍可调整：添加陈墨后成员数刷新，再通过确认框移除；授权区保持只读。",
    );
    await tenantRow.click();
    await page.waitForSelector('[data-testid="group-add-member"]', { state: "visible" });
    await page.locator('[data-testid="group-members"]').scrollIntoViewIfNeeded();
    await shot(page, "id-16-group-tenant-admin-members-1440.png", "租户管理员：成员可编辑", s3);
    await click(page, "group-add-member");
    await page.waitForSelector('[data-testid="group-add-member-dialog"]', { state: "visible" });
    await shot(page, "id-17-group-add-member-dialog-1440.png", "添加成员：候选账号", s3);
    const candidate = page.locator('[data-testid^="group-add-member-"]').filter({ hasText: "陈墨" }).last();
    await candidate.waitFor({ state: "visible", timeout: 10_000 });
    await candidate.click();
    await page.waitForSelector('[data-testid="group-add-member-dialog"]', { state: "detached", timeout: 15_000 });
    const memberButton = page.getByRole("button", { name: "移除 陈墨", exact: true });
    await memberButton.waitFor({ state: "visible", timeout: 15_000 });
    addStepCheck(s3, "陈墨已加入租户管理员", true, null);
    await shot(page, "id-18-group-tenant-admin-member-added-1440.png", "租户管理员：陈墨已加入", s3);
    await memberButton.click();
    await page.waitForSelector('[data-testid="group-remove-member-dialog"]', { state: "visible" });
    await shot(page, "id-19-group-remove-member-dialog-1440.png", "移除成员：确认框", s3);
    await page
      .locator('[data-testid="group-remove-member-dialog"]')
      .getByRole("button", { name: "移除", exact: true })
      .click();
    await page.waitForTimeout(1000);
    addStepCheck(s3, "陈墨已从租户管理员移除", (await memberButton.count()) === 0, null);
    await shot(page, "id-20-group-tenant-admin-member-removed-1440.png", "租户管理员：陈墨已移除", s3);

    const s4 = step(
      "group-preset-copy",
      "新建权限组：预设显示名称 / 描述 / 授权数并复制授权",
      "预设选择器逐项显示名称、描述与授权数；选择租户管理员后创建副本，新组带 9 项授权、0 位成员。",
    );
    await click(page, "groups-create");
    await page.waitForSelector('[data-testid="group-create-dialog"]', { state: "visible" });
    const presetText = await page.locator('[data-testid="group-create-dialog"]').innerText();
    addStepCheck(s4, "预设显示描述", presetText.includes("本组织的日常管理"), presetText.slice(0, 240));
    addStepCheck(s4, "预设显示授权数", /8 项能力|9 项能力|10 项能力/.test(presetText), presetText.slice(0, 240));
    await shot(page, "id-21-group-create-presets-1440.png", "新建权限组：带描述与授权数的预设", s4);
    const preset = page
      .locator('[data-testid^="group-create-preset-"]')
      .filter({ hasText: "租户管理员" })
      .first();
    await preset.click();
    const groupName = `验收副本${String(Date.now()).slice(-3)}`;
    await fill(page, "group-create-name", groupName);
    await click(page, "group-create-submit");
    await page.waitForSelector('[data-testid="group-create-dialog"]', { state: "detached", timeout: 20_000 });
    await page.waitForTimeout(1200);
    const newRow = page
      .locator('[data-testid^="group-row-"]')
      .filter({ hasText: groupName })
      .first();
    await newRow.waitFor({ state: "visible", timeout: 20_000 });
    await newRow.click();
    await page.waitForSelector('[data-testid="group-head"]', { state: "visible" });
    await page.waitForTimeout(800);
    const headText = await page.locator('[data-testid="group-head"]').innerText();
    addStepCheck(s4, "副本带 0 位成员与 9 项授权", headText.includes("0 位成员") && headText.includes("已授 9 项"), headText.slice(0, 200));
    await shot(page, "id-22-group-copy-created-1440.png", "预设副本：0 位成员、9 项授权", s4);
  } finally {
    await context.close();
  }
}

async function flowLanguage() {
  const { context, page } = await newFlow("language-1440", VIEWPORT_DESKTOP);
  try {
    await go(page, "/settings", '[data-testid="settings-section-appearance"]');
    await click(page, "settings-section-appearance");
    await page.waitForSelector('[data-testid="settings-appearance"]', { state: "visible" });
    const s1 = step(
      "language-switch",
      "设置 → 外观：语言切换",
      "语言偏好支持跟随系统 / 中文 / English，切换立即生效并以 keel:locale 持久化；随后回到身份与权限组页面。",
    );
    await shot(page, "id-23-settings-appearance-zh-1440.png", "设置 → 外观：中文", s1);
    await page.getByRole("radio", { name: "English", exact: true }).click();
    await page.waitForTimeout(700);
    const appearanceText = await page.locator('[data-testid="settings-appearance"]').innerText();
    addStepCheck(s1, "切换到 English 立即生效", appearanceText.includes("Language") && appearanceText.includes("English"), appearanceText.slice(0, 200));
    const stored = await page.evaluate(() => localStorage.getItem("nsh:com.fde2e.keel:keel:locale"));
    addStepCheck(s1, "语言偏好写入 Storage", stored === "en", { stored });
    await shot(page, "id-24-settings-appearance-en-1440.png", "设置 → 外观：English", s1);

    const s2 = step(
      "language-identity",
      "English 下的身份 / 账号 / 权限组页面",
      "切换后重新打开页面，检查身份、账号与权限组页面的实际文案。",
    );
    await go(page, "/identity/accounts", '[data-testid="accounts-create"]');
    const accountsText = await page.locator('[data-testid="identity-chapter"]').innerText();
    await shot(page, "id-25-identity-accounts-en-1440.png", "English：身份 / 账号", s2);
    const accountsCjk = cjkCount(accountsText);
    // Fixture audit descriptions ("Last activity … 保存权限组") and record names
    // are data, not interface copy; only lines rendered by screen chrome count.
    const accountsUiText = stripRecordData(accountsText);
    const accountsUiMatches = zhUiMatches(accountsUiText);
    addStepCheck(s2, "English 账号页 UI 文案无中文", accountsUiMatches.length === 0, {
      cjk: accountsCjk,
      matches: accountsUiMatches.slice(0, 6),
      sample: accountsText.slice(0, 180),
    });
    if (accountsUiMatches.length > 0) {
      addFinding({
        severity: "P2",
        changes: ["identity"],
        title: "English 语言下身份 / 账号页仍有大量中文",
        detail:
          `切到 English 后，身份/账号页面仍有 ${accountsCjk} 个中文字符（账号索引、页头、搜索等），只有对话框与部分标签使用翻译键。与 localization 任务“touched identity surfaces 全部 keyed”的完成口径不一致。`,
        files: [
          "web/src/screens/books/accounts.tsx（索引与页头仍有硬编码中文）",
          "web/src/screens/books/identity.tsx（章节标题与分段控件）",
          "web/locales/en.json",
        ],
        evidence: ["id-25-identity-accounts-en-1440.png"],
      });
    }
    await go(page, "/identity/groups", '[data-testid^="group-row-"]');
    const groupsText = await page.locator('[data-testid="identity-chapter"]').innerText();
    await shot(page, "id-26-identity-groups-en-1440.png", "English：身份 / 权限组", s2);
    const groupsCjk = cjkCount(groupsText);
    const groupsUiMatches = zhUiMatches(stripRecordData(groupsText));
    addStepCheck(s2, "English 权限组页 UI 文案无中文", groupsUiMatches.length === 0, {
      cjk: groupsCjk,
      matches: groupsUiMatches.slice(0, 6),
      sample: groupsText.slice(0, 180),
    });
    if (groupsUiMatches.length > 0) {
      addFinding({
        severity: "P2",
        changes: ["identity"],
        title: "English 语言下权限组页仍中英混排",
        detail:
          `切到 English 后，权限组页仍有 ${groupsCjk} 个中文字符（权限矩阵、页头、范围说明等）；只有 Members/Add member 等少量键被翻译。`,
        files: [
          "web/src/screens/books/groups.tsx（矩阵与页头仍有硬编码中文）",
          "web/locales/en.json",
        ],
        evidence: ["id-26-identity-groups-en-1440.png"],
      });
    }

    const s3 = step("language-restore", "切回中文", "设置 → 外观选择中文，确认界面恢复。", ["identity"]);
    await go(page, "/settings", '[data-testid="settings-section-appearance"]');
    await click(page, "settings-section-appearance");
    await page.getByRole("radio", { name: "中文", exact: true }).click();
    await page.waitForTimeout(700);
    const restored = await page.locator('[data-testid="settings-appearance"]').innerText();
    addStepCheck(s3, "切回中文生效", restored.includes("外观") && restored.includes("语言"), restored.slice(0, 160));
    await shot(page, "id-27-settings-appearance-zh-restored-1440.png", "设置 → 外观：切回中文", s3);
  } finally {
    await context.close();
  }
}

async function flowServiceKeys() {
  const { context, page } = await newFlow("service-keys-1440", VIEWPORT_DESKTOP);
  try {
    await go(page, "/identity/accounts", '[data-testid="accounts-create"]');
    const suffix = String(Date.now()).slice(-4);
    const username = `e2e-service-${suffix}`;
    const displayName = accountName("验收服务", suffix);

    const s1 = step(
      "service-create",
      "服务账号创建：一次性 keel_svc_ 密钥",
      "服务 tab 提交后，账号与第一把账号级密钥在同一事务创建；成功面显示一次 keel_svc_… 明文与保管提示。",
      ["both"],
    );
    await click(page, "accounts-create");
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "visible" });
    await click(page, "account-create-kind-service");
    await fill(page, "account-create-username", username);
    await fill(page, "account-create-name", displayName);
    await shot(page, "shared-service-form-1440.png", "服务账号：用户名", s1, { changes: ["both"] });
    await click(page, "account-create-submit");
    await page.waitForSelector('[data-testid="account-create-issued-key-value"]', { state: "visible", timeout: 20_000 });
    const plaintext = await page.locator('[data-testid="account-create-issued-key-value"]').inputValue();
    addStepCheck(s1, "服务成功面显示 keel_svc_ 明文", plaintext.startsWith("keel_svc_"), plaintext);
    await shot(page, "shared-service-success-1440.png", "服务账号创建成功：一次性 keel_svc_ 密钥", s1, { changes: ["both"] });

    const s2 = step(
      "service-close",
      "关闭后不可回读",
      "关闭成功面后重新打开新建账号对话框：一次性明文不在了；账号页只保留密钥前缀与签发入口。",
      ["keys"],
    );
    await page.locator('[data-testid="account-create-dialog-footer"]').getByRole("button", { name: "关闭", exact: true }).click();
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "detached" });
    await click(page, "accounts-create");
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "visible" });
    const reopened = await page.locator('[data-testid="account-create-dialog"]').innerText();
    addStepCheck(s2, "重新打开对话框没有旧明文", !reopened.includes(plaintext) && !reopened.includes("keel_svc_"), reopened.slice(0, 160));
    await shot(page, "ak-01-service-reopen-blank-1440.png", "重新打开：旧密钥不可回读", s2);
    await page.keyboard.press("Escape");
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "detached" });

    const s3 = step(
      "service-security",
      "账号安全页：服务密钥面板",
      "服务账号的安全区加载密钥元数据（前缀、标签、创建时间、最近使用），并提供签发与吊销；加载/空/错误/权限不足四态受 fixture 限制。",
      ["keys"],
    );
    const accountRow = page
      .locator('[data-testid^="account-row-"]')
      .filter({ hasText: username })
      .first();
    await accountRow.waitFor({ state: "visible", timeout: 20_000 });
    const accountRowId = (await accountRow.getAttribute("data-testid"))?.replace("account-row-", "") || "";
    await accountRow.click();
    await page.waitForSelector('[data-testid="account-page-scroll"]', { state: "visible" });
    await page.waitForTimeout(700);
    const urlBeforeSecurity = page.url();
    await page.locator('[data-testid="account-section-security"]').click();
    // The fixture resolves the key read in one microtask; an immediate query
    // can see the loading signal, but any screenshot is already the loaded
    // panel. Capturing that as "loading" would be false evidence, so the state
    // is documented as not stably capturable instead.
    await page.waitForSelector('[data-testid="account-keys"]', { state: "visible", timeout: 20_000 });
    await page.waitForTimeout(700);
    const panelText = await page.locator('[data-testid="account-keys"]').innerText();
    addStepCheck(s3, "账号页打开的是刚创建的服务账号", Boolean(accountRowId) && urlBeforeSecurity.includes(accountRowId), {
      url: urlBeforeSecurity,
      panel: panelText.slice(0, 160),
    });
    addStepCheck(s3, "密钥列表显示一次性密钥的元数据", panelText.includes("keel_svc_") && panelText.includes("1 把有效"), panelText.slice(0, 220));
    await shot(page, "ak-03-service-keys-panel-1440.png", "服务密钥面板：元数据列表 + 签发入口", s3);
    states.push(
      { state: "加载", reachable: false, screenshot: null, note: "fixture 同步返回，加载态仅一帧；即时查询能看到信号，但截图时已加载，不能作为加载态证据" },
      { state: "空", reachable: false, screenshot: null, note: "服务账号创建总是 issueKey:true，且没有删除密钥路由；空列表在该 fixture 中不可达" },
      { state: "成功", reachable: true, screenshot: "ak-03-service-keys-panel-1440.png", note: "元数据列表与签发入口" },
      { state: "错误", reachable: false, screenshot: null, note: "fixture 没有失败注入；页面错误态代码存在于 accounts.tsx account-keys-error" },
      { state: "权限不足", reachable: false, screenshot: null, note: "fixture 当前账号固定持有 account.manage；无法在不改产品代码的前提下切换到无权限主体" },
    );

    const s4 = step(
      "service-issue",
      "签发第二把密钥",
      "从安全页签发表单填写标签，确认后一次性明文在独立对话框显示；关闭后列表刷新为 2 把有效。",
      ["keys"],
    );
    await click(page, "account-key-issue");
    await page.waitForSelector('[data-testid="account-key-issue-dialog"]', { state: "visible" });
    await fill(page, "account-key-issue-label", "验收密钥");
    await shot(page, "ak-04-service-key-issue-dialog-1440.png", "签发表单：标签", s4);
    await click(page, "account-key-issue-confirm");
    await page.waitForSelector('[data-testid="account-key-issued-dialog"]', { state: "visible", timeout: 15_000 });
    const issued = await page.locator('[data-testid="account-key-issued-plaintext"]').inputValue();
    addStepCheck(s4, "签发结果显示一次性 keel_svc_ 明文", issued.startsWith("keel_svc_"), issued);
    await shot(page, "ak-05-service-key-issued-1440.png", "签发成功：一次性明文", s4);
    await click(page, "account-key-issued-done");
    await page.waitForSelector('[data-testid="account-key-issued-dialog"]', { state: "detached" });
    await page.waitForTimeout(900);
    const panelAfterIssue = await page.locator('[data-testid="account-keys"]').innerText();
    addStepCheck(s4, "签发后列表为 2 把有效", panelAfterIssue.includes("2 把有效"), panelAfterIssue.slice(0, 180));
    await shot(page, "ak-06-service-keys-panel-after-issue-1440.png", "签发后：2 把有效密钥", s4);

    const s5 = step(
      "service-revoke",
      "吊销密钥",
      "吊销带二次确认；确认后行变为已吊销，有效数下降，明文仍不可回读。",
      ["keys"],
    );
    const revoke = page.locator('[data-testid^="account-key-revoke-"]').first();
    await revoke.waitFor({ state: "visible" });
    await revoke.click();
    await page.waitForSelector('[data-testid="account-key-revoke-dialog"]', { state: "visible" });
    await shot(page, "ak-07-service-key-revoke-dialog-1440.png", "吊销确认框", s5);
    await page
      .locator('[data-testid="account-key-revoke-dialog"]')
      .getByRole("button", { name: "吊销", exact: true })
      .click();
    await page.waitForTimeout(1200);
    const panelAfterRevoke = await page.locator('[data-testid="account-keys"]').innerText();
    addStepCheck(s5, "吊销后有效数下降且显示已吊销", panelAfterRevoke.includes("1 把有效") && panelAfterRevoke.includes("已吊销"), panelAfterRevoke.slice(0, 220));
    await shot(page, "ak-08-service-keys-panel-revoked-1440.png", "吊销后：密钥行变为已吊销", s5);
  } finally {
    await context.close();
  }
}

async function flowNarrowAccount() {
  const { context, page } = await newFlow("narrow-account-390", VIEWPORT_PHONE);
  try {
    await go(page, "/identity/accounts", '[data-testid="accounts-create-page"]');
    const s1 = step(
      "narrow-account",
      "390px：账号列表与新建账号 Dialog",
      "窄屏账号列表可读；新建账号对话框三种类型在 390px 下不横向溢出。",
      ["identity", "keys"],
    );
    await shot(page, "id-28-accounts-list-390.png", "390：账号列表", s1, { changes: ["identity"] });
    await click(page, "accounts-create-page");
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "visible" });
    await shot(page, "id-29-account-dialog-390.png", "390：新建账号（用户 tab）", s1, { changes: ["identity"] });
    await click(page, "account-create-kind-service");
    const username = `e2e-narrow-svc-${String(Date.now()).slice(-4)}`;
    await fill(page, "account-create-username", username);
    await shot(page, "shared-service-form-390.png", "390：服务 tab", s1, { changes: ["both"] });
    await click(page, "account-create-submit");
    await page.waitForSelector('[data-testid="account-create-issued-key-value"]', { state: "visible", timeout: 20_000 });
    const key = await page.locator('[data-testid="account-create-issued-key-value"]').inputValue();
    addStepCheck(s1, "390 服务成功面显示 keel_svc_ 明文", key.startsWith("keel_svc_"), key);
    await shot(page, "shared-service-success-390.png", "390：服务创建成功（一次性密钥）", s1, { changes: ["both"] });

    const s2 = step(
      "narrow-service-keys",
      "390px：服务密钥面板",
      "关闭成功面后打开服务账号安全页；密钥列表、签发入口在 390px 下可读且不横向溢出。",
      ["keys"],
    );
    await page.locator('[data-testid="account-create-dialog-footer"]').getByRole("button", { name: "关闭", exact: true }).click();
    await page.waitForSelector('[data-testid="account-create-dialog"]', { state: "detached" });
    const card = page
      .locator('[data-testid^="account-card-"]')
      .filter({ hasText: username })
      .first();
    await card.waitFor({ state: "visible", timeout: 20_000 });
    await card.click();
    await page.waitForSelector('[data-testid="account-page-scroll"]', { state: "visible" });
    await page.waitForTimeout(700);
    await page.locator('[data-testid="account-section-security"]').click();
    await page.waitForSelector('[data-testid="account-keys"]', { state: "visible" });
    await page.waitForTimeout(600);
    await page.locator('[data-testid="account-keys"]').scrollIntoViewIfNeeded();
    await page.waitForTimeout(500);
    await shot(page, "ak-09-service-keys-panel-390.png", "390：服务密钥面板与密钥元数据", s2);
  } finally {
    await context.close();
  }
}

async function flowNarrowBot() {
  const { context, page } = await newFlow("narrow-bot-390", VIEWPORT_PHONE);
  try {
    await go(page, "/bots", '[data-testid="bots-create"]');
    const s1 = step(
      "narrow-bot",
      "390px：Bot 创建与身份页",
      "窄屏 Bot 创建对话框使用同一 Markdown 人设编辑器；创建成功后在列表与身份页可读，不横向溢出。",
    );
    await shot(page, "id-30-bots-list-390.png", "390：Bot 列表", s1);
    await click(page, "bots-create");
    await page.waitForSelector('[data-testid="bot-create-dialog"]', { state: "visible" });
    await shot(page, "id-31-bot-create-dialog-390.png", "390：新建 Bot 对话框", s1);
    const suffix = String(Date.now()).slice(-4);
    const name = botName(suffix);
    const username = `e2e-narrow-bot-${suffix}`;
    await fill(page, "bot-create-name", name);
    await fill(page, "bot-create-username", username);
    await fillPersona(page, "bot-create-persona", "你是窄屏验收助手：先核对事实，再给出结论。");
    await chooseOption(page, "bot-create-model", /DeepSeek V4\.1 Flash · s2api/);
    await shot(page, "id-32-bot-create-filled-390.png", "390：已填写人设与模型", s1);
    await click(page, "bot-create-confirm");
    await page.waitForSelector('[data-testid="bot-create-dialog"]', { state: "detached", timeout: 20_000 });
    await page.waitForTimeout(1200);
    if ((await page.locator('[data-testid="bot-page"]').count()) === 1) {
      await shot(page, "id-33-bot-detail-after-create-390.png", "390：创建后自动打开 Bot", s1);
    } else {
      const card = page.locator('[data-testid^="bot-card-"]').filter({ hasText: name }).first();
      await card.waitFor({ state: "visible", timeout: 20_000 });
      await shot(page, "id-33-bots-list-after-create-390.png", "390：创建后的 Bot 卡片", s1);
      await card.click();
    }
    await page.waitForSelector('[data-testid="bot-page"]', { state: "visible" });
    const identityTab = page.getByRole("button", { name: "身份", exact: true }).first();
    await identityTab.click();
    await page.waitForSelector('[data-testid="bot-identity"]', { state: "visible" });
    await page.waitForTimeout(700);
    const text = await page.locator('[data-testid="bot-identity"]').innerText();
    addStepCheck(s1, "390 Bot 身份页读出人设", text.includes("窄屏验收助手"), text.slice(0, 200));
    await shot(page, "id-34-bot-identity-390.png", "390：Bot 身份页（人设已读取）", s1);
  } finally {
    await context.close();
  }
}

async function flowNarrowGroups() {
  const { context, page } = await newFlow("narrow-groups-390", VIEWPORT_PHONE);
  try {
    await go(page, "/identity/groups", '[data-testid^="group-card-"]');
    const s1 = step(
      "narrow-groups",
      "390px：权限组页与成员原因",
      "窄屏权限组索引与详情不横向溢出；超级管理员组的添加成员原因与只读授权在 390px 下可读。",
    );
    await shot(page, "id-35-groups-list-390.png", "390：权限组列表", s1);
    const card = page
      .locator('[data-testid^="group-card-"]')
      .filter({ hasText: "超级管理员" })
      .first();
    await card.click();
    await page.waitForSelector('[data-testid="group-page-scroll"]', { state: "visible" });
    await page.waitForTimeout(800);
    await page.locator('[data-testid="group-members"]').scrollIntoViewIfNeeded();
    await page.waitForTimeout(500);
    const members = await page.locator('[data-testid="group-members"]').innerText();
    addStepCheck(s1, "390 超级管理员组显示不可添加原因", members.includes("缺少这个组里某些能力的授予范围") && members.includes("不能添加成员"), members.slice(0, 220));
    await shot(page, "id-36-group-super-admin-members-390.png", "390：超级管理员成员区与原因", s1);
    await page.locator('[data-testid="group-matrix"]').scrollIntoViewIfNeeded();
    await page.waitForTimeout(500);
    const matrixText = await page.locator('[data-testid="group-matrix"]').innerText();
    addStepCheck(s1, "390 授权矩阵仍只读", matrixText.includes("只读"), matrixText.slice(0, 120));
    await shot(page, "id-37-group-super-admin-grants-390.png", "390：只读授权矩阵（长文本可读）", s1);
  } finally {
    await context.close();
  }
}

// ---------------------------------------------------------------------------
// Reports

const escapeHtml = (value) =>
  String(value ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");

const chip = (ok, yes = "通过", no = "未通过") =>
  `<span class="chip ${ok ? "ok" : "bad"}">${ok ? yes : no}</span>`;

const reviewFile = process.env.VISION_REVIEW ? JSON.parse(readFileSync(process.env.VISION_REVIEW, "utf8")) : null;

const applyReview = (shots, baseFindings) => {
  if (!reviewFile) return { shots, findings: baseFindings };
  const reviewed = shots.map((entry) => {
    const review = reviewFile.screenshots?.[entry.file] || {};
    const status = review.status || reviewFile.defaultStatus || entry.vision?.status || "pending";
    return { ...entry, vision: { status, notes: review.notes || entry.vision?.notes || "" } };
  });
  const extra = Array.isArray(reviewFile.findings) ? reviewFile.findings : [];
  return { shots: reviewed, findings: [...baseFindings, ...extra] };
};

const renderHtml = (change, report) => {
  const changeLabel = change === "keys" ? "keel-account-api-keys" : "keel-identity-ux";
  const errorCount =
    report.errors.console.length +
    report.errors.page.length +
    report.errors.failedRequests.length +
    report.errors.httpErrors.length;
  const failedChecks = report.checks.filter((entry) => !entry.ok);
  const failedOverflow = report.screenshots.filter((entry) => entry.overflow && !(entry.overflow.docScrollWidth <= entry.overflow.innerWidth + 1 && entry.overflow.bodyScrollWidth <= entry.overflow.innerWidth + 1 && entry.overflow.offenderCount === 0));
  const stepHtml = report.steps
    .map((entry, index) => {
      const screens = entry.screens
        .filter((screen) => screen.changes.includes(change) || screen.changes.includes("both"))
        .map((screen) => {
          const meta = report.screenshots.find((item) => item.file === screen.name);
          if (!meta) return "";
          return `<figure><img src="screens/${escapeHtml(screen.name)}" alt="${escapeHtml(screen.label)}" loading="lazy"><figcaption>${escapeHtml(screen.label)}<span>${meta.width}×${meta.height} · ${(meta.bytes / 1024).toFixed(0)} KB${meta.vision?.status && meta.vision.status !== "pending" ? ` · 视觉${meta.vision.status === "pass" ? "通过" : "待确认"}` : " · 视觉待复检"}</span></figcaption></figure>`;
        })
        .join("");
      const checkRows = entry.checks
        .map(
          (check) =>
            `<li>${chip(check.ok)} <span>${escapeHtml(check.label)}</span>${check.detail && !check.ok ? `<code>${escapeHtml(JSON.stringify(check.detail))}</code>` : ""}</li>`,
        )
        .join("");
      return `<section class="step" id="step-${escapeHtml(entry.id)}">
  <header><span class="num">${String(index + 1).padStart(2, "0")}</span><div><h3>${escapeHtml(entry.title)}</h3><p>${escapeHtml(entry.description)}</p></div></header>
  ${screens ? `<div class="shots">${screens}</div>` : ""}
  ${checkRows ? `<ul class="checks">${checkRows}</ul>` : ""}
</section>`;
    })
    .join("\n");

  const screenshotRows = report.screenshots
    .map(
      (entry) => `<tr>
  <td><a href="screens/${escapeHtml(entry.file)}">${escapeHtml(entry.file)}</a></td>
  <td>${entry.width}×${entry.height}</td>
  <td>${(entry.bytes / 1024).toFixed(0)} KB</td>
  <td>${entry.mean ?? "—"}</td>
  <td>${entry.stddev ?? "—"}</td>
  <td>${entry.uniqueColors ?? "—"}</td>
  <td>${chip(entry.nonBlank, "非空", "疑似空白")}</td>
  <td>${entry.overflow ? chip(entry.overflow.docScrollWidth <= entry.overflow.innerWidth + 1 && entry.overflow.bodyScrollWidth <= entry.overflow.innerWidth + 1 && entry.overflow.offenderCount === 0, "无溢出", "溢出") : "—"}</td>
  <td>${escapeHtml(entry.vision?.status || "pending")}${entry.vision?.notes ? `<small>${escapeHtml(entry.vision.notes)}</small>` : ""}</td>
</tr>`,
    )
    .join("\n");

  const findingRows = report.findings
    .map(
      (finding) => `<article class="finding ${escapeHtml(finding.severity)}">
  <div class="finding-head"><span>${escapeHtml(finding.severity)}</span><h3>${escapeHtml(finding.title)}</h3></div>
  <p>${escapeHtml(finding.detail)}</p>
  <p class="files">${(finding.files || []).map((file) => `<code>${escapeHtml(file)}</code>`).join(" ")}</p>
  ${finding.evidence?.length ? `<p class="evidence">证据：${finding.evidence.map(escapeHtml).join("、")}</p>` : ""}
</article>`,
    )
    .join("");

  const stateRows = (report.states || [])
    .map(
      (state) => `<tr><td>${escapeHtml(state.state)}</td><td>${chip(state.reachable, "可捕获", "不可达")}</td><td>${state.screenshot ? `<a href="screens/${escapeHtml(state.screenshot)}">${escapeHtml(state.screenshot)}</a>` : "—"}</td><td>${escapeHtml(state.note)}</td></tr>`,
    )
    .join("");

  const errorBlocks = [
    ["console error", report.errors.console],
    ["page error", report.errors.page],
    ["failed request", report.errors.failedRequests],
    ["HTTP 4xx/5xx", report.errors.httpErrors],
    ["ignored（导航 abort / connection reset）", report.errors.ignoredFailedRequests],
  ]
    .map(
      ([label, entries]) =>
        `<details ${entries.length ? "open" : ""}><summary>${escapeHtml(label)} · ${entries.length}</summary><pre>${escapeHtml(JSON.stringify(entries, null, 2))}</pre></details>`,
    )
    .join("");

  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${changeLabel} · 浏览器证据</title>
<style>
:root { color-scheme: light; --bg:#f6f7f9; --paper:#fff; --ink:#17181c; --muted:#6b7280; --line:#e5e7eb; --ok:#0f7b4f; --bad:#b42318; --warn:#9a6700; --accent:#1f5eff; }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--ink); font:14px/1.55 -apple-system,BlinkMacSystemFont,"PingFang SC","Segoe UI",sans-serif; }
main { max-width: 1180px; margin: 0 auto; padding: 32px 24px 80px; }
h1 { font-size: 28px; margin: 0 0 4px; letter-spacing: -.02em; }
h2 { font-size: 20px; margin: 40px 0 12px; }
h3 { font-size: 15px; margin: 0; }
p { margin: 0; }
.sub { color: var(--muted); }
.summary { display:grid; grid-template-columns:repeat(auto-fit,minmax(160px,1fr)); gap:10px; margin:18px 0 8px; }
.card { background:var(--paper); border:1px solid var(--line); border-radius:12px; padding:14px 16px; }
.card b { display:block; font-size:22px; font-variant-numeric:tabular-nums; }
.card span { color:var(--muted); font-size:12px; }
.chip { display:inline-flex; align-items:center; border-radius:999px; padding:1px 8px; font-size:11px; font-weight:600; white-space:nowrap; }
.chip.ok { color:var(--ok); background:#e8f5ee; }
.chip.bad { color:var(--bad); background:#feeceb; }
.step { background:var(--paper); border:1px solid var(--line); border-radius:14px; padding:18px; margin:14px 0; }
.step > header { display:flex; gap:12px; align-items:flex-start; }
.step .num { font:600 12px/26px ui-monospace,SFMono-Regular,Menlo,monospace; color:var(--accent); background:#eef2ff; border-radius:8px; width:28px; height:26px; text-align:center; flex:none; }
.step header p { color:var(--muted); margin-top:3px; }
.shots { display:grid; grid-template-columns:repeat(auto-fit,minmax(300px,1fr)); gap:12px; margin-top:14px; }
figure { margin:0; border:1px solid var(--line); border-radius:10px; overflow:hidden; background:#fafafa; }
figure img { display:block; width:100%; height:auto; }
figcaption { display:flex; justify-content:space-between; gap:8px; padding:8px 10px; font-size:12px; }
figcaption span { color:var(--muted); white-space:nowrap; }
.checks { list-style:none; margin:12px 0 0; padding:0; display:flex; flex-direction:column; gap:6px; }
.checks li { display:flex; gap:8px; align-items:baseline; }
.checks code { font-size:11px; color:var(--muted); overflow-wrap:anywhere; }
table { width:100%; border-collapse:collapse; background:var(--paper); border:1px solid var(--line); border-radius:12px; overflow:hidden; font-size:12px; }
th, td { text-align:left; padding:8px 10px; border-bottom:1px solid var(--line); vertical-align:top; }
th { background:#fafafa; color:var(--muted); font-weight:600; }
td small { display:block; color:var(--muted); }
.finding { background:var(--paper); border:1px solid var(--line); border-left:4px solid var(--warn); border-radius:10px; padding:14px 16px; margin:10px 0; }
.finding.P1 { border-left-color:var(--bad); }
.finding.P2 { border-left-color:var(--warn); }
.finding-head { display:flex; gap:10px; align-items:baseline; }
.finding-head span { font:700 11px/18px ui-monospace,monospace; color:var(--bad); background:#feeceb; border-radius:6px; padding:0 6px; }
.finding .files { margin-top:8px; color:var(--muted); }
.finding code { font-size:11px; overflow-wrap:anywhere; }
.finding .evidence { margin-top:6px; font-size:12px; }
details { background:var(--paper); border:1px solid var(--line); border-radius:10px; padding:10px 14px; margin:8px 0; }
summary { cursor:pointer; font-weight:600; }
pre { white-space:pre-wrap; overflow-wrap:anywhere; font-size:11px; color:var(--muted); }
.empty { color:var(--muted); font-style:italic; }
@media (max-width:720px){ main{padding:20px 12px 60px;} .shots{grid-template-columns:1fr;} }
</style>
</head>
<body><main>
<h1>${changeLabel} · 浏览器逐步截图</h1>
<p class="sub">真实 web 打包产物 + 开发 fixture（?fixture=1）；生成于 ${escapeHtml(report.generatedAt)}。截图与检查由 <code>web/scripts/identity-evidence.mjs</code> 生成，未手写图片或报告正文。</p>
<div class="summary">
  <div class="card"><b>${report.screenshots.length}</b><span>截图</span></div>
  <div class="card"><b>${report.steps.length}</b><span>步骤</span></div>
  <div class="card"><b class="${errorCount ? "bad" : "ok"}">${errorCount}</b><span>console/page/failed/HTTP 错误</span></div>
  <div class="card"><b class="${failedChecks.length ? "bad" : "ok"}">${failedChecks.length}</b><span>未通过检查</span></div>
  <div class="card"><b class="${failedOverflow.length ? "bad" : "ok"}">${failedOverflow.length}</b><span>横向溢出截图</span></div>
  <div class="card"><b>${report.ignoredRequests}</b><span>ignored 导航请求</span></div>
</div>
<p class="sub">Base：<code>${escapeHtml(report.base)}</code> · 浏览器：${escapeHtml(report.browser || "—")} · 视口：1440×1000 / 390×844</p>

<h2>发现</h2>
${findingRows || '<p class="empty">没有自动发现的问题。</p>'}

<h2>服务密钥五态</h2>
${stateRows ? `<table><thead><tr><th>状态</th><th>可捕获</th><th>截图</th><th>说明</th></tr></thead><tbody>${stateRows}</tbody></table>` : '<p class="empty">本报告不包含服务密钥面板。</p>'}

<h2>步骤</h2>
${stepHtml || '<p class="empty">没有步骤。</p>'}

<h2>逐张截图检查</h2>
<table><thead><tr><th>文件</th><th>尺寸</th><th>大小</th><th>亮度均值</th><th>标准差</th><th>取样颜色</th><th>非空</th><th>横向溢出</th><th>视觉</th></tr></thead><tbody>${screenshotRows}</tbody></table>

<h2>错误与忽略项</h2>
${errorBlocks}

<footer class="sub" style="margin-top:40px">报告只采集证据，不修改产品代码。视觉列默认待人工复检；像素统计已作为初筛。</footer>
</main></body></html>`;
};

const buildReport = (change) => {
  const shots = screenshots.filter((entry) => entry.changes.includes(change) || entry.changes.includes("both"));
  const changeSteps = steps.filter((entry) => entry.changes.includes(change) || entry.changes.includes("both"));
  const changeChecks = checks.filter((entry) => changeSteps.some((stepEntry) => stepEntry.checks.includes(entry)));
  const reviewed = applyReview(shots, findings);
  return {
    schemaVersion: 1,
    change,
    changeLabel: change === "keys" ? "keel-account-api-keys" : "keel-identity-ux",
    generatedAt: nowLabel(),
    base: BASE,
    browser: browserInfo || null,
    viewports: ["1440×1000", "390×844"],
    steps: changeSteps.map((entry) => ({
      ...entry,
      screens: entry.screens.filter((screen) => screen.changes.includes(change) || screen.changes.includes("both")),
      checks: entry.checks,
    })),
    screenshots: reviewed.shots,
    checks: changeChecks,
    errors: {
      console: errors.console,
      page: errors.page,
      failedRequests: errors.failedRequests,
      httpErrors: errors.httpErrors,
      ignoredFailedRequests: errors.ignoredFailedRequests,
    },
    ignoredRequests: errors.ignoredFailedRequests.length,
    findings: reviewed.findings.filter((finding) => !finding.changes || finding.changes.includes(change)),
    states: change === "keys" ? states : [],
    visionReview: reviewFile ? "merged from VISION_REVIEW" : "pending",
  };
};

const writeReports = () => {
  for (const change of ["identity", "keys"]) {
    const report = buildReport(change);
    const root = CHANGE_ROOTS[change];
    writeFileSync(join(root, "report.json"), JSON.stringify(report, null, 2));
    writeFileSync(join(root, "index.html"), renderHtml(change, report));
    console.log(`report ${join(root, "index.html")}: ${report.screenshots.length} shots, ${report.steps.length} steps`);
  }
};

let browserInfo = null;
if (reportsOnly) {
  for (const change of ["identity", "keys"]) {
    const root = CHANGE_ROOTS[change];
    const report = JSON.parse(readFileSync(join(root, "report.json"), "utf8"));
    const merged = applyReview(report.screenshots, report.findings);
    const findings = merged.findings
      .filter((finding) => !finding.changes || finding.changes.includes(change))
      .filter((finding, index, all) => all.findIndex((item) => item.title === finding.title && item.severity === finding.severity) === index);
    const next = { ...report, screenshots: merged.shots, findings, visionReview: reviewFile ? "merged from VISION_REVIEW" : report.visionReview };
    writeFileSync(join(root, "report.json"), JSON.stringify(next, null, 2));
    writeFileSync(join(root, "index.html"), renderHtml(change, next));
    console.log(`rebuilt ${join(root, "index.html")}`);
  }
  process.exit(0);
}

// A dependency-free static server for the packaged build. Keel is a SPA:
// unknown extension-less paths fall back to index.html, and the browser's
// default /favicon.ico request gets the icon the page already declares.
const startLocalServer = async () => {
  if (BASE) return null;
  const root =
    process.env.E2E_DIST ||
    join(REPO, "web/dist/web/keel/Keel");
  const indexPath = join(root, "index.html");
  if (!existsSync(indexPath)) {
    throw new Error(`no packaged build at ${indexPath}; run: cd web && nsh package --target web -o dist/web/keel`);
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
    try {
      if (process.env.E2E_DEBUG) console.error("E2E GET", request.url);
      const parsed = new URL(request.url || "/", `http://127.0.0.1:${LOCAL_PORT}`);
      let path = decodeURIComponent(parsed.pathname);
      if (path === "/favicon.ico") path = "/icons/32.939f2df4dd.png";
      let file = join(root, path);
      if (path.endsWith("/")) file = join(file, "index.html");
      try {
        if (!statSync(file).isFile()) throw new Error("not a file");
      } catch {
        if (!path.includes(".")) file = indexPath;
        else {
          response.writeHead(404, { "Content-Type": "text/plain" });
          response.end("not found");
          return;
        }
      }
      const extension = file.slice(file.lastIndexOf("."));
      response.writeHead(200, {
        "Content-Type": mime[extension] || "application/octet-stream",
        "Cache-Control": "no-store",
      });
      createReadStream(file).pipe(response);
    } catch (error) {
      response.writeHead(500, { "Content-Type": "text/plain" });
      response.end(String(error));
    }
  });
  let started = false;
  await new Promise((resolve, reject) => {
    server.once("error", (error) => {
      if (error.code === "EADDRINUSE") {
        BASE = `http://127.0.0.1:${LOCAL_PORT}`;
        resolve();
        return;
      }
      reject(error);
    });
    server.listen(LOCAL_PORT, "127.0.0.1", () => {
      started = true;
      resolve();
    });
  });
  if (!BASE) BASE = `http://127.0.0.1:${LOCAL_PORT}`;
  return started ? server : null;
};

cleanScreens();
const localServer = await startLocalServer();
browser = await chromium.launch({ executablePath: CHROME, headless: true });
browserInfo = browser.version();
try {
  await flowBotCreate();
  await flowAccountDialog();
  await flowSpriteCreate();
  await flowGroups();
  await flowLanguage();
  await flowServiceKeys();
  await flowNarrowAccount();
  await flowNarrowBot();
  await flowNarrowGroups();
} finally {
  await browser.close();
  if (localServer) await new Promise((resolve) => localServer.close(resolve));
}

addFinding({
  severity: "P2",
  changes: ["keys"],
  title: "服务密钥面板的加载 / 空 / 错误 / 权限不足四态无法由当前 fixture 注入",
  detail:
    "fixture 是进程内 scripted transport：不读网络、没有失败注入；当前主体固定持有 account.manage；服务账号创建一律 issueKey:true 且没有删除密钥路由，所以空列表不可达。成功态与吊销后状态已截图；其余四态只核对了代码路径并在本报告状态表中标注不可达，没有伪造状态。",
  files: [
    "web/src/data/fixture-identity.ts（FixtureIdentity 无失败注入；createAccount 固定 issueKey）",
    "web/src/screens/books/accounts.tsx（account-keys-loading / account-keys-error / PagePermission 分支）",
  ],
  evidence: ["ak-03-service-keys-panel-1440.png", "ak-08-service-keys-panel-revoked-1440.png"],
});

const gaps = [];
if (screenshots.some((entry) => !entry.nonBlank)) gaps.push("存在像素统计疑似空白的截图");
if (screenshots.some((entry) => entry.overflow && (entry.overflow.docScrollWidth > entry.overflow.innerWidth + 1 || entry.overflow.bodyScrollWidth > entry.overflow.innerWidth + 1 || entry.overflow.offenderCount > 0))) {
  gaps.push("存在横向溢出检查失败的截图");
}
if (errors.console.length || errors.page.length || errors.failedRequests.length || errors.httpErrors.length) {
  gaps.push("存在 console/page/failed/HTTP 错误");
}
writeReports();
console.log(`done: ${screenshots.length} screenshots, ${steps.length} steps, ${checks.filter((entry) => !entry.ok).length} failed checks, ${errors.console.length + errors.page.length + errors.failedRequests.length + errors.httpErrors.length} errors`);
if (gaps.length) console.error(`GAPS: ${gaps.join("；")}`);
if (gaps.length) process.exitCode = 1;
