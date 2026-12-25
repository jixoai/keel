#!/usr/bin/env node
// Evidence for keel-models-390 (issue #103 batch 3, P0-2) and its follow-up
// keel-model-availability (issue #126): Settings › 模型接入 at 390 and 1280 —
// before/after screenshots, the permission face, and the geometry JSON the
// acceptance reads.
//
// Build both states first (a separate worktree at origin/main is the "before";
// for #126 the before build also carries this change's server-shaped fixture,
// because the old fixture's `executable:false` + "credential" wording hid both
// defects):
//
//   cd web && nsh package --target web -o /tmp/keel-models-after
//   (cd <origin/main-worktree>/web && nsh package --target web -o /tmp/keel-models-before)
//
// Then:
//
//   cd web && PLAYWRIGHT_CORE=/path/to/playwright-core EVIDENCE_CHANGE=keel-model-availability node scripts/models-390-evidence.mjs
//
// The fixture transport (`?fixture=1`) is used: no real key, no network. The
// script serves each packaged build itself on a loopback port, closes the
// server and the browser when done, and leaves the report + geometry in the
// change's evidence directory.
import { createReadStream, existsSync, mkdirSync, readdirSync, statSync, unlinkSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { execSync } from "node:child_process";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../../", import.meta.url));
const CHANGE = process.env.EVIDENCE_CHANGE || "keel-models-390";
const ROOT = join(REPO, "openspec/changes", CHANGE, "evidence");
const SHOTS = join(ROOT, "screens");
mkdirSync(SHOTS, { recursive: true });
for (const file of readdirSync(SHOTS)) if (file.endsWith(".png")) unlinkSync(join(SHOTS, file));

const PORT = Number(process.env.E2E_PORT || 13696);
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

const dists = {
  after: process.env.E2E_AFTER_DIST || "/tmp/keel-models-after/Keel",
  before: process.env.E2E_BEFORE_DIST || "/tmp/keel-models-before/Keel",
};
for (const [name, path] of Object.entries(dists)) {
  if (!existsSync(join(path, "index.html"))) {
    throw new Error(`no packaged build for ${name} at ${path}; build it first (see the header)`);
  }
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
let activeDist = dists.after;
const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT}`);
  let path = decodeURIComponent(parsed.pathname);
  if (path === "/favicon.ico") path = "/icons/32.939f2df4dd.png";
  let file = join(activeDist, path);
  if (path.endsWith("/")) file = join(file, "index.html");
  try {
    if (!statSync(file).isFile()) throw new Error("not a file");
  } catch {
    if (!path.includes(".")) file = join(activeDist, "index.html");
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
const checks = [];
const errors = [];
const addCheck = (id, label, ok, detail = null) => {
  const entry = { id, label, ok, detail };
  checks.push(entry);
  if (!ok) console.error(`FAIL ${id} ${label}: ${JSON.stringify(detail)}`);
  return ok;
};
const shot = async (page, name, label, locator = null) => {
  if (locator) await locator.screenshot({ path: join(SHOTS, name) });
  else await page.screenshot({ path: join(SHOTS, name) });
  shots.push({ name, label });
  console.log(`shot ${name}`);
};

const textOf = (page) => page.evaluate(() => document.body.innerText);

/** The in-page geometry probe: every number the acceptance names, measured on
 * the rendered DOM (not inferred from the source). */
const measure = (page, labels) =>
  page.evaluate((factTexts) => {
    const rect = (element) => {
      const box = element.getBoundingClientRect();
      return {
        x: Math.round(box.x * 10) / 10,
        y: Math.round(box.y * 10) / 10,
        width: Math.round(box.width * 10) / 10,
        height: Math.round(box.height * 10) / 10,
        right: Math.round(box.right * 10) / 10,
      };
    };
    const byTestId = (id) => document.querySelector(`[data-testid="${id}"]`);
    const leavesOf = (container, text) => {
      if (!container) return [];
      return [...container.querySelectorAll("*")].filter(
        (element) => element.children.length === 0 && (element.textContent ?? "").trim() === text,
      );
    };
    const leafInfo = (container, text) =>
      leavesOf(container, text).map((element) => {
        const style = getComputedStyle(element);
        return { text, ...rect(element), fontSize: parseFloat(style.fontSize), color: style.color };
      });
    const allLeaves = (container) =>
      container
        ? [...container.querySelectorAll("*")]
            .filter((element) => element.children.length === 0 && (element.textContent ?? "").trim() !== "")
            .map((element) => {
              const style = getComputedStyle(element);
              return {
                text: (element.textContent ?? "").trim(),
                ...rect(element),
                fontSize: parseFloat(style.fontSize),
                color: style.color,
              };
            })
        : [];
    const content = byTestId("settings-content");
    const card = byTestId("settings-current");
    const defaultFacts = byTestId("settings-default-facts");
    const providerFacts = byTestId("provider-model-facts-s2api-deepseek-v4.1-flash");
    const params = byTestId("provider-model-edit-s2api-deepseek-v4.1-flash");
    const configure = byTestId("provider-configure-s2api");
    const providerName = byTestId("provider-model-s2api-deepseek-v4.1-flash");
    const cardStyle = card ? getComputedStyle(card) : null;
    const paddingRight = cardStyle ? parseFloat(cardStyle.paddingRight) || parseFloat(cardStyle.paddingLeft) || 0 : 0;
    // The facts container spans the card's content box, so its left inset is
    // the padding + border the right edge mirrors (the web build's computed
    // padding is not reliable here).
    const contentInset = card && defaultFacts ? Math.max(0, defaultFacts.getBoundingClientRect().x - card.getBoundingClientRect().x) : paddingRight;
    return {
      content: content
        ? {
            ...rect(content),
            clientWidth: content.clientWidth,
            scrollWidth: content.scrollWidth,
            overflowX: getComputedStyle(content).overflowX,
          }
        : null,
      card: card ? { ...rect(card), paddingRight: contentInset } : null,
      cardContentRight: card ? Math.round((card.getBoundingClientRect().right - contentInset) * 10) / 10 : null,
      defaultFacts: defaultFacts ? rect(defaultFacts) : null,
      providerFacts: providerFacts ? rect(providerFacts) : null,
      defaultLeaves: factTexts.flatMap((text) => leafInfo(defaultFacts, text)),
      providerLeaves: factTexts.flatMap((text) => leafInfo(providerFacts, text)),
      defaultLeavesAll: allLeaves(defaultFacts),
      providerLeavesAll: allLeaves(providerFacts),
      params: params ? rect(params) : null,
      configure: configure ? rect(configure) : null,
      providerName: providerName ? rect(providerName) : null,
      texts: { oldOutput: document.body.innerText.includes("8,192 输出"), oldInput: document.body.innerText.includes("输入 USD 0.27") },
    };
  }, labels);

/** #126 probes: the credential-less model row, its IssueLine copy, and the
 * provider badge. `before` (old rules + server-shaped fixture) shows 可执行 and
 * the raw English primary line; `after` shows 不可执行 and the Chinese line
 * with the server sentence kept below. */
const measureAvailability = (page) =>
  page.evaluate(() => {
    const rect = (element) => {
      const box = element.getBoundingClientRect();
      return {
        x: Math.round(box.x * 10) / 10,
        y: Math.round(box.y * 10) / 10,
        width: Math.round(box.width * 10) / 10,
        height: Math.round(box.height * 10) / 10,
        right: Math.round(box.right * 10) / 10,
      };
    };
    const byTestId = (id) => document.querySelector(`[data-testid="${id}"]`);
    const leavesOf = (container) =>
      container
        ? [...container.querySelectorAll("*")].filter(
            (element) => element.children.length === 0 && (element.textContent ?? "").trim() !== "",
          )
        : [];
    const card = byTestId("provider-card-anthropic");
    const row = byTestId("provider-model-row-anthropic-claude-sonnet-5");
    const state = byTestId("provider-model-state-anthropic-claude-sonnet-5");
    const providerBadge = byTestId("provider-status-anthropic");
    const leaves = leavesOf(card);
    const primary = leaves.find((element) => (element.textContent ?? "").trim().startsWith("不可用："));
    const raw = leaves.find((element) => /access\.env \(ANTHROPIC_API_KEY\)/.test(element.textContent ?? ""));
    return {
      state: state ? { text: (state.textContent ?? "").trim(), ...rect(state) } : null,
      providerBadge: providerBadge ? { text: (providerBadge.textContent ?? "").trim(), ...rect(providerBadge) } : null,
      row: row ? rect(row) : null,
      cardText: card ? card.innerText.replace(/\s+/g, " ").trim() : "",
      primary: primary ? { text: (primary.textContent ?? "").trim(), ...rect(primary) } : null,
      raw: raw ? { text: (raw.textContent ?? "").trim(), ...rect(raw) } : null,
    };
  });

/** The model dialog's 高级 trigger: the kit button's own box, not the wrapper. */
const measureAdvanced = (page) =>
  page.evaluate(() => {
    const element = document.querySelector('[data-testid="model-advanced"]');
    if (!element) return null;
    const box = element.getBoundingClientRect();
    return {
      text: (element.textContent ?? "").trim(),
      x: Math.round(box.x * 10) / 10,
      y: Math.round(box.y * 10) / 10,
      width: Math.round(box.width * 10) / 10,
      height: Math.round(box.height * 10) / 10,
    };
  });

/** The page's 诊断 trigger, measured the same way (button box, not wrapper). */
const measureDiagnosticsTrigger = (page) =>
  page.evaluate(() => {
    const element = document.querySelector('[data-testid="settings-models-diagnostics"]');
    if (!element) return null;
    const box = element.getBoundingClientRect();
    return {
      text: (element.textContent ?? "").trim(),
      x: Math.round(box.x * 10) / 10,
      y: Math.round(box.y * 10) / 10,
      width: Math.round(box.width * 10) / 10,
      height: Math.round(box.height * 10) / 10,
    };
  });

const PHONE_FACTS = [
  "上下文 128K · 输出上限 8,192",
  "输入价 USD 0.27 · 输出价 USD 1.10",
  "每 1M tokens",
];
const DESKTOP_FACTS = [
  "上下文 128K · 输出上限 8,192 ·",
  "输入价 USD 0.27 · 输出价 USD 1.10 ·",
  "（每 1M tokens）",
];

/** The build these shots came from: a commit a reviewer can check out. The
 * evidence directory is untracked while the run happens, so it is excluded
 * from the dirty list. */
const BUILD = (() => {
  try {
    const commit = execSync("git rev-parse HEAD", { cwd: REPO, encoding: "utf8" }).trim();
    const branch = execSync("git rev-parse --abbrev-ref HEAD", { cwd: REPO, encoding: "utf8" }).trim();
    const dirtyFiles = execSync("git status --porcelain", { cwd: REPO, encoding: "utf8" })
      .split("\n")
      .filter((line) => line.trim() !== "")
      .map((line) => line.slice(3))
      .filter((file) => !file.startsWith(`openspec/changes/${CHANGE}/evidence/`));
    return { commit, branch, dirtyFiles };
  } catch {
    return { commit: "", branch: "", dirtyFiles: [] };
  }
})();

/** Every visual surface this change touched, with its evidence or a written
 * exemption. `uncovered` must be 0; a surface with neither is a gate failure. */
const COVERAGE = [
  {
    surface: "模型接入页首：标题 + 目的句",
    files: ["web/src/screens/settings.tsx"],
    evidence: ["*-00-page-top.png"],
  },
  {
    surface: "当前默认模型卡：四段事实、主操作",
    files: ["web/src/screens/settings.tsx", "web/src/data/model-catalog.ts"],
    evidence: ["*-01-default-card.png"],
  },
  {
    surface: "Provider 卡与模型行：事实/可用性徽标/参数/配置/凭据 chip",
    files: ["web/src/screens/settings.tsx", "web/src/data/model-catalog.ts"],
    evidence: ["*-02-provider-first-model.png"],
  },
  {
    surface: "IssueLine：不可用原因的人话包装与原始信息",
    files: ["web/src/screens/settings.tsx"],
    evidence: ["*-04-provider-issue.png"],
  },
  {
    surface: "#126 凭据不可解析的模型行：服务端形状（executable:true + access.env issue）下不显示 可执行",
    files: ["web/src/data/model-availability.ts", "web/src/screens/settings.tsx", "web/src/data/fixture.ts"],
    evidence: ["*-08-credential-model-row.png"],
  },
  {
    surface: "#126 IssueLine 中文主行：真实 access.env 消息（不含 credential 单词）配原始 mono 行",
    files: ["web/src/data/model-availability.ts", "web/src/screens/settings.tsx"],
    evidence: ["*-04-provider-issue.png", "*-08-credential-model-row.png"],
  },
  {
    surface: "#126 高级折叠触发器：触摸宿主上按钮本体 44px",
    files: ["web/src/ui/kit/components/collapsible.tsx", "web/src/screens/settings.tsx"],
    evidence: ["*-09-advanced-trigger.png"],
  },
  {
    surface: "#126 注册表失败时的 Provider 徽标：无解析行时 不可用（after-only；before 构建没有该开关）",
    files: ["web/src/data/model-availability.ts", "web/src/data/fixture.ts", "web/src/data/store.ts"],
    evidence: ["after-*-10-registry-missing.png"],
  },
  {
    surface: "#126 Provider 不完整时的徽标与模型行：Provider 不可用，完整模型也不可执行（after-only）",
    files: ["web/src/data/model-availability.ts", "web/src/data/fixture.ts", "web/src/data/store.ts"],
    evidence: ["after-*-11-incomplete-provider.png"],
  },
  {
    surface: "#126 api-key 缺凭据来源：服务器 issue、卡片徽标与探测 invalid_config（after-only）",
    files: ["web/src/data/fixture.ts", "web/src/screens/settings.tsx"],
    evidence: ["after-*-12-missing-credential-source.png", "after-*-13-incomplete-probe.png"],
  },
  {
    surface: "ModelMetadataDialog：摘要标签、首屏价格与高级折叠",
    files: ["web/src/screens/settings.tsx", "web/src/data/model-catalog.ts"],
    evidence: ["*-05-model-metadata-dialog.png"],
  },
  {
    surface: "AdvancedCard：原始文档编辑与解析错误样式",
    files: ["web/src/screens/settings.tsx"],
    evidence: ["*-06-advanced-card.png"],
  },
  {
    surface: "ModelsDiagnostics：能力执行门表头",
    files: ["web/src/screens/settings.tsx"],
    evidence: ["*-07-models-diagnostics.png"],
  },
  {
    surface: "权限面：model.read 空态（真实 App shell）",
    files: ["web/src/screens/settings.tsx", "web/src/data/permissions.ts"],
    evidence: ["*-03-permission.png"],
  },
  {
    surface: "ProbeStatusLine：探测延迟/错误文字",
    files: ["web/src/screens/settings.tsx"],
    exemption:
      "只在一次 provider 探测请求后出现；结构与交互未改，仅字号 10→12 与 danger→foreground。截图需在夹具里伪造探测时序，收益低于成本；行为由 settings-provider-add 34 条用例覆盖。",
  },
  {
    surface: "ProviderAddDiscoverStep：添加流程的模型步骤",
    files: ["web/src/screens/settings.tsx"],
    exemption:
      "本 change 未改该步骤布局；它共享的 ProbeStatusLine 见上一条。添加流程由 settings-provider-add 34 条用例与 keel-provider-add-ux 的既有证据覆盖。",
  },
  {
    surface: "provider-add-cleanup-notice：草稿清理未完成的提示",
    files: ["web/src/screens/settings.tsx"],
    exemption:
      "只在一次失败的 Provider 草稿清理后出现（需要故意制造残留草稿）；本 change 只把明细行 10→12px，主提示与动作未改。由 settings-provider-add 的清理用例覆盖。",
  },
];
const UNCOVERED = COVERAGE.filter((surface) => !(surface.evidence ?? []).length && !surface.exemption).length;

async function openSettings(page, width, height) {
  await page.setViewportSize({ width, height });
  await page.goto(`${BASE}/settings?fixture=1`, { waitUntil: "load" });
  await page.locator('[data-testid="settings-current"]').waitFor({ state: "visible", timeout: 30_000 });
  await page.locator('[data-testid="settings-content"]').evaluate((element) => {
    element.scrollTop = 0;
  });
  await page.waitForTimeout(250);
}

const geometry = { before: {}, after: {} };
const report = { change: CHANGE, generatedAt: new Date().toISOString(), base: BASE, builds: dists };

try {
  for (const state of ["before", "after"]) {
    activeDist = dists[state];
    const widths = state === "after" ? [390, 1024, 1280, 1440] : [390, 1280];
    for (const width of widths) {
      const height = width === 390 ? 844 : 900;
      const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 });
      const page = await context.newPage();
      page.on("pageerror", (error) => errors.push({ state, width, message: error.message }));
      try {
        await openSettings(page, width, height);
        const labels = width === 390 ? PHONE_FACTS : DESKTOP_FACTS;
        geometry[state][width] = await measure(page, labels);
        if (width === 390 || width === 1280) {
          const prefix = `${state}-${width}`;
          await shot(
            page,
            `${prefix}-00-page-top.png`,
            `${state} ${width}: 模型接入页首（标题 + 目的句）`,
          );
          await shot(page, `${prefix}-01-default-card.png`, `${state} ${width}: 当前默认模型卡`, page.locator('[data-testid="settings-current"]'));
          await page.locator('[data-testid="provider-card-s2api"]').scrollIntoViewIfNeeded();
          await page.waitForTimeout(150);
          await shot(
            page,
            `${prefix}-02-provider-first-model.png`,
            `${state} ${width}: S2API 首个模型行与四段事实`,
            page.locator('[data-testid="provider-card-s2api"]'),
          );

          // The remaining changed surfaces: the unresolved credential's
          // IssueLine, the model dialog's fact summary, the advanced raw
          // document card and the diagnostics table.
          await page.locator('[data-testid="provider-card-anthropic"]').scrollIntoViewIfNeeded();
          await shot(
            page,
            `${prefix}-04-provider-issue.png`,
            `${state} ${width}: Provider 不可用原因（IssueLine 字段与正文）`,
            page.locator('[data-testid="provider-card-anthropic"]'),
          );

          // #126: the same card under the server-shaped fixture. Before (old
          // rules) reads 可执行 and puts the raw English sentence on the
          // primary line; after reads 不可执行 and the Chinese sentence, with
          // the server text kept below in mono.
          const availability = await measureAvailability(page);
          geometry[state][width].availability = availability;
          const credentialRow = page.locator('[data-testid="provider-model-row-anthropic-claude-sonnet-5"]');
          await credentialRow.scrollIntoViewIfNeeded();
          await page.waitForTimeout(150);
          await shot(
            page,
            `${prefix}-08-credential-model-row.png`,
            `${state} ${width}: 凭据不可解析的模型行（执行徽标 + Provider 原因）`,
            credentialRow,
          );

          // #126: the 高级 trigger must be a real 44px button on touch hosts.
          // The old kit pinned the button itself to 32px, so an outer style
          // could not enlarge the hit area.
          await page.locator('[data-testid="provider-model-edit-anthropic-claude-sonnet-5"]').click();
          await page.locator('[data-testid="model-metadata-dialog"]').waitFor({ state: "visible", timeout: 15_000 });
          await page.locator('[data-testid="model-advanced"]').scrollIntoViewIfNeeded();
          await page.waitForTimeout(200);
          geometry[state][width].advanced = await measureAdvanced(page);
          await shot(
            page,
            `${prefix}-09-advanced-trigger.png`,
            `${state} ${width}: 模型参数对话框的高级触发器（按钮本体命中区）`,
          );
          await page.locator('[data-testid="model-metadata-cancel"]').click();
          await page.locator('[data-testid="model-metadata-dialog"]').waitFor({ state: "detached", timeout: 15_000 });

          await page.locator('[data-testid="provider-model-edit-s2api-deepseek-v4.1-flash"]').click();
          await page.locator('[data-testid="model-metadata-dialog"]').waitFor({ state: "visible", timeout: 15_000 });
          await page.waitForTimeout(200);
          await shot(
            page,
            `${prefix}-05-model-metadata-dialog.png`,
            `${state} ${width}: 模型参数对话框（草稿事实摘要）`,
            page.locator('[data-testid="model-metadata-dialog"]'),
          );
          await page.locator('[data-testid="model-metadata-cancel"]').click();
          await page.locator('[data-testid="model-metadata-dialog"]').waitFor({ state: "detached", timeout: 15_000 });

          await page.locator('[data-testid="settings-advanced"]').click();
          await page.locator('[data-testid="settings-raw-document"]').waitFor({ state: "visible", timeout: 15_000 });
          // Make the changed state visible: the parse-error sentence (10px
          // danger before, 12px foreground after). The valid-document face is
          // pixel-identical by design. The testID sits on the kit's wrapper;
          // the real textarea is inside it.
          await page
            .locator('[data-testid="settings-raw-document"]')
            .locator("textarea,input")
            .first()
            .fill("{");
          await page.waitForTimeout(200);
          await page
            .getByText("原始文档不是合法 JSON", { exact: false })
            .first()
            .scrollIntoViewIfNeeded();
          await page.waitForTimeout(150);
          await shot(
            page,
            `${prefix}-06-advanced-card.png`,
            `${state} ${width}: 高级卡片（原始文档解析错误样式）`,
          );
          // #126 P2: the 诊断 trigger is the same kit button; measure its own
          // box (not the wrapper) before expanding.
          await page.locator('[data-testid="settings-models-diagnostics"]').scrollIntoViewIfNeeded();
          await page.waitForTimeout(150);
          geometry[state][width].diagnosticsTrigger = await measureDiagnosticsTrigger(page);
          await page.locator('[data-testid="settings-models-diagnostics"]').click();
          await page.waitForTimeout(250);
          await page.locator('[data-testid="settings-models-diagnostics"]').scrollIntoViewIfNeeded();
          await page.waitForTimeout(150);
          await shot(
            page,
            `${prefix}-07-models-diagnostics.png`,
            `${state} ${width}: 诊断（能力执行门表）`,
          );

          // The permission surface inside the real app shell (rail, breadcrumb
          // and card). `?denyModelRead=1` is a fixture-only launch switch that
          // strips the key from whoami. Which half shows a face depends on the
          // change: keel-model-availability's before build is post-#114 and
          // has it too, so detect the face instead of assuming by state.
          const permissionPage = await context.newPage();
          permissionPage.on("pageerror", (error) => errors.push({ state, width, message: error.message }));
          await permissionPage.goto(`${BASE}/settings?fixture=1&denyModelRead=1`, { waitUntil: "load" });
          const hasPermissionFace = await permissionPage
            .locator('[data-testid="settings-models-permission"]')
            .waitFor({ state: "visible", timeout: 10_000 })
            .then(() => true)
            .catch(() => false);
          if (!hasPermissionFace) {
            // Pre-#114 builds render their normal cards instead.
            await permissionPage.locator('[data-testid="settings-current"]').waitFor({ state: "visible", timeout: 30_000 });
          }
          await shot(
            permissionPage,
            `${prefix}-03-permission.png`,
            hasPermissionFace
              ? `${state} ${width}: 没有 model.read 的权限面（真实 App shell）`
              : `${state} ${width}: 无 model.read 权限面（正常卡片照常显示）`,
          );
          const permissionText = await textOf(permissionPage);
          // The Empty copy wraps at 390 (e.g. 租户/管理员 across a line);
          // compare with whitespace removed.
          const permissionFlat = permissionText.replace(/\s+/g, "");
          if (hasPermissionFace) {
            addCheck(
              `permission-${state}-${width}`,
              `${width} 权限面点名 model.read 与租户管理员`,
              permissionFlat.includes("没有查看模型配置的权限") &&
                permissionFlat.includes("model.read") &&
                permissionFlat.includes("租户管理员"),
              permissionText.slice(0, 240),
            );
            addCheck(
              `permission-${state}-${width}-no-cards`,
              `${width} 权限面不渲染模型卡`,
              (await permissionPage.locator('[data-testid="settings-current"]').count()) === 0,
            );
          } else {
            addCheck(
              `permission-${state}-${width}-absent`,
              `${width} 改动前没有权限面`,
              (await permissionPage.locator('[data-testid="settings-models-permission"]').count()) === 0,
            );
          }
          await permissionPage.close();

          // #126 review: provider completeness propagation. The fixture launch
          // adds a provider with no base URL (`fixtureIncompleteProvider=1`):
          // complete model, incomplete provider. The badge must read 不可用 and
          // the model row 不可执行 — the after build carries the rule, the
          // before build has no such switch, so this surface is after-only.
          if (state === "after") {
            const incompletePage = await context.newPage();
            incompletePage.on("pageerror", (error) => errors.push({ state, width, message: error.message }));
            await incompletePage.goto(`${BASE}/settings?fixture=1&fixtureIncompleteProvider=1`, { waitUntil: "load" });
            await incompletePage.locator('[data-testid="provider-card-solo"]').waitFor({ state: "visible", timeout: 30_000 });
            await incompletePage.locator('[data-testid="provider-card-solo"]').scrollIntoViewIfNeeded();
            await incompletePage.waitForTimeout(200);
            const incomplete = await incompletePage.evaluate(() => {
              const text = (id) => {
                const element = document.querySelector(`[data-testid="${id}"]`);
                return element ? (element.textContent ?? "").trim() : null;
              };
              const card = document.querySelector('[data-testid="provider-card-solo"]');
              return {
                providerBadge: text("provider-status-solo"),
                modelState: text("provider-model-state-solo-deepseek-v4.1-flash"),
                cardText: card ? card.innerText.replace(/\s+/g, " ").trim() : "",
              };
            });
            geometry[state][width].incompleteProvider = incomplete;
            await shot(
              incompletePage,
              `${prefix}-11-incomplete-provider.png`,
              `${state} ${width}: 配置不完整的 Provider（徽标 不可用，模型行 不可执行）`,
              incompletePage.locator('[data-testid="provider-card-solo"]'),
            );
            addCheck(
              `incomplete-provider-${width}`,
              `${width} Provider 不完整时其完整模型行不是 可执行`,
              incomplete.providerBadge === "不可用" &&
                incomplete.modelState === "不可执行" &&
                /接口地址没有通过校验/.test((incomplete.cardText ?? "").replace(/\s+/g, "")),
              incomplete,
            );
            await incompletePage.close();
          }

          // #126 P2 (review follow-up): an api-key provider that declares no
          // credential source. The server marks it incomplete with
          // `access environment variable name or secret reference is required`;
          // the card carries that issue and its probe answers invalid_config
          // with the configuration issues (not needs_auth). After-only: the
          // before build's store ignores the switch.
          if (state === "after") {
            const missingSourcePage = await context.newPage();
            missingSourcePage.on("pageerror", (error) => errors.push({ state, width, message: error.message }));
            await missingSourcePage.goto(`${BASE}/settings?fixture=1&fixtureMissingCredentialSource=1`, { waitUntil: "load" });
            await missingSourcePage.locator('[data-testid="provider-card-nosource"]').waitFor({ state: "visible", timeout: 30_000 });
            await missingSourcePage.locator('[data-testid="provider-card-nosource"]').scrollIntoViewIfNeeded();
            await missingSourcePage.waitForTimeout(200);
            const missingSource = await missingSourcePage.evaluate(() => {
              const card = document.querySelector('[data-testid="provider-card-nosource"]');
              const badge = document.querySelector('[data-testid="provider-status-nosource"]');
              return {
                providerBadge: badge ? (badge.textContent ?? "").trim() : null,
                cardText: card ? card.innerText.replace(/\s+/g, " ").trim() : "",
              };
            });
            geometry[state][width].missingCredentialSource = missingSource;
            await shot(
              missingSourcePage,
              `${prefix}-12-missing-credential-source.png`,
              `${state} ${width}: api-key Provider 缺凭据来源（服务器 issue + 未配置徽标）`,
              missingSourcePage.locator('[data-testid="provider-card-nosource"]'),
            );
            // The probe's category for this provider: invalid_config with the
            // configuration issue, not needs_auth.
            await missingSourcePage.locator('[data-testid="provider-configure-nosource"]').scrollIntoViewIfNeeded();
            await missingSourcePage.locator('[data-testid="provider-configure-nosource"]').click();
            await missingSourcePage.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible", timeout: 15_000 });
            await missingSourcePage.locator('[data-testid="provider-config-discover"]').click();
            await missingSourcePage.locator('[data-testid="provider-probe-status"]').waitFor({ state: "visible", timeout: 30_000 });
            await missingSourcePage.waitForTimeout(200);
            const probeState = await missingSourcePage.evaluate(() => {              const status = document.querySelector('[data-testid="provider-probe-status"]');
              return status ? status.innerText.replace(/\s+/g, " ").trim() : null;
            });
            geometry[state][width].missingSourceProbe = probeState;
            await shot(
              missingSourcePage,
              `${prefix}-13-incomplete-probe.png`,
              `${state} ${width}: 配置不完整 Provider 的探测结果（配置不完整 + 原始原因）`,
            );
            addCheck(
              `missing-credential-source-${width}`,
              `${width} api-key 缺凭据来源：卡片 issue 与探测 invalid_config`,
              (missingSource.cardText ?? "").includes("access environment variable name or secret reference is required") &&
                (missingSource.cardText ?? "").includes("Provider 没有写凭据") &&
                (probeState ?? "").includes("配置不完整") &&
                (probeState ?? "").includes("the provider configuration is incomplete; no request was sent") &&
                !(probeState ?? "").includes("no credential could be resolved"),
              { missingSource, probeState },
            );
            await missingSourcePage.close();
          }

          // The registry-missing state. `fixtureRegistryUnavailable=1` fails
          // /v1/providers + /v1/models while the settings document answers:
          // cards render with no resolved row, and the badge must read 不可用.
          // Only the after build carries the switch (the before build's store
          // ignores the flag and would not be the same state), so this surface
          // is after-only.
          if (state === "after") {
            const registryPage = await context.newPage();
            registryPage.on("pageerror", (error) => errors.push({ state, width, message: error.message }));
            await registryPage.goto(`${BASE}/settings?fixture=1&fixtureRegistryUnavailable=1`, { waitUntil: "load" });
            await registryPage.locator('[data-testid="provider-card-s2api"]').waitFor({ state: "visible", timeout: 30_000 });
            await registryPage.waitForTimeout(200);
            const registryBadges = await registryPage.evaluate(() => {
              const labels = [...document.querySelectorAll('[data-testid^="provider-status-"]')].map((element) =>
                (element.textContent ?? "").trim(),
              );
              return {
                labels,
                configured: labels.filter((label) => label === "已配置").length,
                unavailable: labels.filter((label) => label === "不可用").length,
              };
            });
            geometry[state][width].registryMissing = registryBadges;
            await shot(
              registryPage,
              `${prefix}-10-registry-missing.png`,
              `${state} ${width}: 注册表读取失败时的 Provider 徽标（无解析行）`,
            );
            addCheck(
              `registry-missing-${width}`,
              `${width} 注册表失败时所有 Provider 徽标是 不可用`,
              registryBadges.unavailable === 4 && registryBadges.configured === 0,
              registryBadges,
            );
            await registryPage.close();
          }
        }
      } finally {
        await context.close();
      }
    }
  }


  // ---- the acceptance checks, on the after build -------------------------
  const after390 = geometry.after[390];
  addCheck(
    "P02-02",
    "390 settings-content 无横向滚动",
    after390.content !== null && after390.content.scrollWidth <= after390.content.clientWidth + 1,
    after390.content,
  );
  addCheck(
    "P02-01-default",
    "390 默认卡事实容器右缘 ≤ 356",
    after390.defaultFacts !== null && after390.defaultFacts.right <= 356.5,
    after390.defaultFacts,
  );
  addCheck(
    "P02-01-provider",
    "390 Provider 首模型事实容器右缘 ≤ 356",
    after390.providerFacts !== null && after390.providerFacts.right <= 356.5,
    after390.providerFacts,
  );
  for (const [scope, leaves] of [
    ["default", after390.defaultLeaves],
    ["provider", after390.providerLeaves],
  ]) {
    addCheck(`P02-03-${scope}-count`, `390 ${scope} 四段事实齐全（含单位）`, leaves.length === 3, leaves.map((leaf) => leaf.text));
    addCheck(
      `P02-03-${scope}-right`,
      `390 ${scope} 每条事实右缘 ≤ 356`,
      leaves.length === 3 && leaves.every((leaf) => leaf.right <= 356.5),
      leaves,
    );
    addCheck(
      `P02-05-${scope}-size`,
      `390 ${scope} 事实字号 ≥ 12px`,
      leaves.length === 3 && leaves.every((leaf) => leaf.fontSize >= 12),
      leaves.map((leaf) => leaf.fontSize),
    );
  }
  addCheck("P02-04-params", "390 参数命中区 ≥ 44×44", after390.params !== null && after390.params.width >= 44 && after390.params.height >= 44, after390.params);
  addCheck("P02-04-configure", "390 配置高度 ≥ 44", after390.configure !== null && after390.configure.height >= 44, after390.configure);
  addCheck("P02-10-copy", "390 没有旧歧义句", !after390.texts.oldOutput && !after390.texts.oldInput, after390.texts);

  for (const width of [1024, 1280, 1440]) {
    const after = geometry.after[width];
    addCheck(
      `P02-11-desktop-${width}`,
      `${width} 内容无横向滚动`,
      after.content !== null && after.content.scrollWidth <= after.content.clientWidth + 1,
      after.content,
    );
    const leaves = after.defaultLeaves;
    addCheck(
      `P02-07-${width}`,
      `${width} 三段事实完整可见`,
      leaves.length === 3 &&
        leaves.every((leaf) => leaf.right <= after.cardContentRight + 0.5 && leaf.fontSize >= 12),
      { leaves, cardContentRight: after.cardContentRight },
    );
    addCheck(
      `P02-07-provider-${width}`,
      `${width} Provider 首模型三段事实完整可见`,
      after.providerLeaves.length === 3 &&
        after.providerLeaves.every((leaf) => leaf.right <= after.cardContentRight + 0.5),
      after.providerLeaves,
    );
    // The unit stays one line; §2.4's density keeps name + facts + 参数 in one
    // row at desktop widths.
    const unitLeaf = leaves.find((leaf) => leaf.text === "（每 1M tokens）");
    addCheck(
      `P02-07-unit-${width}`,
      `${width} 每 1M tokens 不折行`,
      unitLeaf !== undefined && unitLeaf.height <= 20,
      unitLeaf,
    );
    const center = (box) => box.y + box.height / 2;
    addCheck(
      `P02-07-row-${width}`,
      `${width} 名称 + 事实 + 参数同一行`,
      after.providerName !== null &&
        after.params !== null &&
        after.providerFacts !== null &&
        Math.abs(center(after.providerName) - center(after.params)) <= 12 &&
        Math.abs(center(after.providerFacts) - center(after.params)) <= 12,
      { name: after.providerName, facts: after.providerFacts, params: after.params },
    );
  }

  const before390 = geometry.before[390];
  // The pre-#114 layout clipping belongs to keel-models-390; this change's
  // before build is post-#114, so the fact layout is already the fixed one.
  if (CHANGE === "keel-models-390") {
    addCheck(
      "before-defect",
      "改动前 390 事实确实超出卡片内容（证明前后对照有效）",
      before390 !== null &&
        (before390.content.scrollWidth > before390.content.clientWidth + 1 ||
          before390.defaultLeavesAll.some((leaf) => leaf.right > before390.cardContentRight + 0.5)),
      {
        content: before390.content,
        cardContentRight: before390.cardContentRight,
        leaves: before390.defaultLeavesAll,
      },
    );
  }

  // ---- #126: credential-aware availability, issue copy, 高级 target -------
  for (const width of [390, 1280]) {
    const after = geometry.after[width];
    addCheck(
      `P126-state-${width}`,
      `${width} 凭据不可解析的模型行不显示 可执行`,
      after.availability?.state?.text === "不可执行" &&
        after.availability?.providerBadge?.text === "不可用",
      after.availability,
    );
    // The browser splits wrapped Chinese into line-level spans, so the copy
    // checks read the card's flattened innerText, not a single leaf.
    const cardText = after.availability?.cardText ?? "";
    addCheck(
      `P126-issue-${width}`,
      `${width} IssueLine 主行是中文，原始 access.env 消息留在次级行`,
      cardText.includes("不可用：没有找到环境变量 ANTHROPIC_API_KEY") &&
        !cardText.includes("不可用：access.env (ANTHROPIC_API_KEY) is not set") &&
        cardText.includes("access.env (ANTHROPIC_API_KEY) is not set in this process"),
      { cardText },
    );
    const before = geometry.before[width];
    const beforeText = before.availability?.cardText ?? "";
    addCheck(
      `P126-before-${width}`,
      `${width} 改动前同形数据确实显示 可执行 + 英文主行（前后对照有效）`,
      before.availability?.state?.text === "可执行" &&
        before.availability?.providerBadge?.text === "已配置" &&
        beforeText.includes("不可用：access.env (ANTHROPIC_API_KEY) is not set"),
      { state: before.availability?.state, providerBadge: before.availability?.providerBadge, cardText: beforeText },
    );
  }
  addCheck(
    "P126-advanced-390",
    "390 高级触发器按钮本体 ≥44px",
    (geometry.after[390].advanced?.height ?? 0) >= 44,
    geometry.after[390].advanced,
  );
  addCheck(
    "P126-advanced-before-390",
    "390 改动前高级触发器确实只有 32px（前后对照有效）",
    (geometry.before[390].advanced?.height ?? 999) < 44,
    geometry.before[390].advanced,
  );
  addCheck(
    "P126-diagnostics-390",
    "390 诊断触发器按钮本体 ≥44px",
    (geometry.after[390].diagnosticsTrigger?.height ?? 0) >= 44,
    geometry.after[390].diagnosticsTrigger,
  );

  addCheck(
    "coverage",
    "每个改动视觉面都有证据或书面豁免（UNCOVERED=0）",
    UNCOVERED === 0,
    { uncovered: UNCOVERED, surfaces: COVERAGE.length },
  );
  addCheck("no-console-errors", "没有页面异常", errors.length === 0, errors);
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
}

report.screenshots = shots;
report.geometry = geometry;
report.checks = checks;
report.errors = errors;
report.build = BUILD;
report.coverage = { surfaces: COVERAGE, uncovered: UNCOVERED };
report.totals = {
  screenshots: shots.length,
  checks: checks.length,
  failedChecks: checks.filter((check) => !check.ok).length,
  errors: errors.length,
};
writeFileSync(join(ROOT, "geometry.json"), JSON.stringify(report, null, 2));

const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);
const rows = checks
  .map(
    (check) =>
      `<tr class="${check.ok ? "ok" : "bad"}"><td>${esc(check.id)}</td><td>${esc(check.label)}</td><td>${check.ok ? "通过" : "失败"}</td><td><code>${esc(JSON.stringify(check.detail))}</code></td></tr>`,
  )
  .join("\n");
const figures = shots
  .map(
    (entry) => `<figure><img src="screens/${esc(entry.name)}" alt="${esc(entry.label)}"><figcaption>${esc(entry.label)} · <code>${esc(entry.name)}</code></figcaption></figure>`,
  )
  .join("\n");
const coverageRows = COVERAGE.map((surface) => {
  const hasEvidence = (surface.evidence ?? []).length > 0;
  const status = hasEvidence ? esc(surface.evidence.join(", ")) : `豁免：${esc(surface.exemption)}`;
  return `<tr class="${hasEvidence || surface.exemption ? "ok" : "bad"}"><td>${esc(surface.surface)}</td><td>${esc((surface.files ?? []).join(", "))}</td><td>${status}</td></tr>`;
}).join("\n");
writeFileSync(
  join(ROOT, "report.html"),
  `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>${esc(CHANGE)} · 模型接入 390/1280 证据</title>
<style>
body{margin:0;background:#111;color:#eee;font:14px/1.6 -apple-system,sans-serif}
main{max-width:1100px;margin:0 auto;padding:32px}
h1{font-size:24px;margin:0 0 8px}h2{font-size:18px;margin:32px 0 12px;border-top:1px solid #333;padding-top:20px}
table{border-collapse:collapse;width:100%;font-size:12px}td,th{border:1px solid #333;padding:6px 8px;vertical-align:top}
th{background:#1b1b1b;text-align:left}tr.ok td:nth-child(3){color:#7ddc7d}tr.bad td:nth-child(3){color:#ff6b6b}
figure{margin:0 0 24px;border:1px solid #333;border-radius:8px;overflow:hidden;background:#181818}
img{display:block;width:100%;height:auto}figcaption{padding:8px 12px;color:#aaa}
code{color:#9ad;word-break:break-all}
</style></head><body><main>
<h1>${esc(CHANGE)} · Settings › 模型接入</h1>
<p>脚本生成：<code>cd web &amp;&amp; PLAYWRIGHT_CORE=… EVIDENCE_CHANGE=${esc(CHANGE)} node scripts/models-390-evidence.mjs</code>。构建：after = 本分支；before = origin/main 独立 worktree（#126 的 before 另带本 change 的服务器同形夹具，否则旧夹具会继续掩盖缺陷）。传输：fixture（<code>?fixture=1</code>），无真实密钥、无外网。</p>
<p>构建提交：<code>${esc(BUILD.commit)}</code>（${esc(BUILD.branch)}）${BUILD.dirtyFiles.length ? ` · 未提交：${esc(BUILD.dirtyFiles.join(", "))}` : " · 工作区干净（生成证据时的源码与提交一致）"}。</p>
<p>触控命中区：44px 判据来自渲染后按钮本体的 <code>getBoundingClientRect()</code>（几何证据），不是悬停状态截图——本脚本不驱动指针，因此没有 hover 对照图；<code>P02-04</code>/<code>P126-advanced</code>/<code>P126-diagnostics</code> 断言的就是按钮自身盒子的高度。</p>
<h2>验收断言</h2><table><thead><tr><th>ID</th><th>判据</th><th>结果</th><th>实测</th></tr></thead><tbody>${rows}</tbody></table>
<h2>表面覆盖（UNCOVERED=${UNCOVERED}）</h2><table><thead><tr><th>视觉面</th><th>源文件</th><th>证据 / 豁免</th></tr></thead><tbody>${coverageRows}</tbody></table>
<h2>截图</h2>${figures}
</main></body></html>`,
);

console.log(
  `report: ${shots.length} screenshots, ${checks.length} checks, ${checks.filter((check) => !check.ok).length} failed`,
);
process.exitCode = checks.some((check) => !check.ok) || errors.length > 0 ? 1 : 0;
