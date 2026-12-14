// Visual evidence for keel-refresh-surfaces (#299 / #302).
//
// Every scene is captured on a packaged web build from the real base/head
// commits:
//   before: base 49632345, /tmp/keel-296-before/Keel/Keel
//   after:  head d864de48, /tmp/keel-299-refresh/Keel
//
// Three transport situations are used, each recorded per capture:
//   · static `?fixture=1` (Settings › Storage badge; plugin inventory and its
//     fixture failure flags 403/503);
//   · a real `keel start` local product with a real SQLite storage mount
//     (Settings › Storage, board states);
//   · a route-intercepted HTTP failure on that live product (empty plugin
//     inventory, queue read failure, queue stale read).
//
// No capture writes product copy into the DOM. The old
// `data-testid="queue-read-error-evidence"` injection is explicitly asserted
// absent. The script starts its own static servers, closes Chromium and those
// servers in finally, and writes capture-results.json + report.html from the
// receipts it actually produced (an image is only referenced after it exists).
import { createServer } from "node:http";
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { dirname, extname, join, normalize, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const evidenceRoot = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(evidenceRoot, "../../../..");
const playwrightModule =
  "/Users/admin/Development/GitHub/gaubee.com/node_modules/.pnpm/playwright@1.61.1/node_modules/playwright/index.mjs";
const chromiumPath =
  "/Users/admin/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";

const PACKAGES = {
  before: {
    root: "/tmp/keel-296-before/Keel/Keel",
    rebuiltRoot: "/tmp/keel-299-before-rebuild/Keel",
    port: 13696,
  },
  after: {
    root: "/tmp/keel-299-after-stack/Keel",
    rebuiltRoot: "/tmp/keel-299-after-stack-rebuild/Keel",
    port: 13697,
  },
};
const LIVE = {
  before: {
    base: "http://127.0.0.1:13695",
    home: "/tmp/keel-299-live-before-stack/home",
    web: "/tmp/keel-296-before/Keel/Keel",
  },
  after: {
    base: "http://127.0.0.1:13694",
    home: "/tmp/keel-299-live-stack/home",
    web: "/tmp/keel-299-after-stack/Keel",
  },
};
const VIEWPORTS = [
  [1280, 900],
  [390, 844],
];
const THEMES = ["dark", "light"];
const THEME_BACKGROUND = {
  dark: "rgb(25, 29, 27)",
  light: "rgb(247, 248, 245)",
};
// Targeted recapture: `--only=storage,storage-live --merge` re-captures those
// scenes at the new head and keeps every other receipt/image from the previous
// evidence commit. A full run omits both flags and captures all scenes.
const cliArgs = process.argv.slice(2);
const onlyArg = cliArgs.find((arg) => arg.startsWith("--only="));
const requestedNames = onlyArg
  ? onlyArg.slice("--only=".length).split(",").filter(Boolean)
  : [];
const merge = cliArgs.includes("--merge");

const has = (file) => existsSync(file);
for (const path of [
  join(PACKAGES.before.root, "index.html"),
  join(PACKAGES.after.root, "index.html"),
  playwrightModule,
  chromiumPath,
]) {
  if (!has(path)) throw new Error(`missing capture dependency: ${path}`);
}

const sha256 = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");
const appBundle = (root) => {
  const name = readdirSync(root).find((entry) => /^app\..+\.js$/.test(entry));
  if (!name) throw new Error(`no app bundle in ${root}`);
  return { name, sha256: sha256(join(root, name)) };
};
const packageMeta = (variant) => {
  const pkg = PACKAGES[variant];
  const app = appBundle(pkg.root);
  const rebuilt = has(pkg.rebuiltRoot) ? appBundle(pkg.rebuiltRoot) : null;
  return {
    variant,
    root: pkg.root,
    app: app.name,
    appSha256: app.sha256,
    rebuiltRoot: pkg.rebuiltRoot,
    rebuiltApp: rebuilt?.name ?? null,
    rebuiltAppSha256: rebuilt?.sha256 ?? null,
    rebuiltMatches: !!rebuilt && rebuilt.sha256 === app.sha256,
    staticPort: pkg.port,
  };
};

const metadata = {
  change: "keel-refresh-surfaces",
  issue: "#299 / #302",
  gitHead: execFileSync("git", ["rev-parse", "HEAD"], { cwd: repoRoot, encoding: "utf8" }).trim(),
  baseCommit: "49632345",
  capturedAt: new Date().toISOString(),
  packages: [packageMeta("before"), packageMeta("after")],
  live: {},
  viewports: VIEWPORTS,
  themes: THEMES,
  locale: "zh-CN",
  playwrightModule,
  chromiumPath,
};
for (const pkg of metadata.packages) {
  if (!pkg.rebuiltMatches) {
    throw new Error(
      `${pkg.variant} package provenance mismatch: ${pkg.appSha256} != ${pkg.rebuiltAppSha256}`,
    );
  }
}
for (const [variant, live] of Object.entries(LIVE)) {
  try {
    const response = await fetch(`${live.base}/v1/health`);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const health = await response.json();
    metadata.live[variant] = { ...live, pid: health.pid, version: health.version, ok: health.ok };
  } catch (error) {
    throw new Error(`live ${variant} server ${live.base} is not healthy: ${error.message}`);
  }
}

const { chromium } = await import(pathToFileURL(playwrightModule));
const servers = [];
function startStaticServer(root, port) {
  const types = {
    ".html": "text/html; charset=utf-8",
    ".js": "text/javascript",
    ".css": "text/css",
    ".json": "application/json",
    ".wasm": "application/wasm",
    ".png": "image/png",
    ".svg": "image/svg+xml",
    ".woff2": "font/woff2",
    ".webmanifest": "application/manifest+json",
    ".bin": "application/octet-stream",
  };
  const server = createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://127.0.0.1");
    const path = normalize(decodeURIComponent(url.pathname));
    if (path.includes("..")) return res.writeHead(403).end();
    let file = join(root, path);
    if (!has(file) || statSync(file).isDirectory()) file = join(root, "index.html");
    if (!has(file)) return res.writeHead(404).end();
    res.writeHead(200, {
      "content-type": types[extname(file)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    res.end(readFileSync(file));
  });
  return new Promise((resolveServer, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => {
      servers.push(server);
      resolveServer(server);
    });
  });
}

const results = [];
const diffReceipts = [];
const failures = [];
const jsonBody = (status, body, extraHeaders = {}) => ({
  status,
  contentType: "application/json; charset=utf-8",
  headers: { "cache-control": "no-store", ...extraHeaders },
  body: JSON.stringify(body),
});
const check = (name, ok, expected, actual) => ({ name, ok, expected, actual });
const assertChecks = (checks, context) => {
  const failed = checks.filter((row) => !row.ok);
  if (failed.length) {
    throw new Error(
      `${context}: ${failed.map((row) => `${row.name} (expected ${row.expected}, got ${row.actual})`).join("; ")}`,
    );
  }
};
const normalizeText = (value) => String(value ?? "").replace(/\s+/g, "");

async function seedBoard(base) {
  const post = async (path, body) => {
    const response = await fetch(`${base}${path}`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body),
    });
    if (!response.ok && response.status !== 409) {
      throw new Error(`seed ${path} answered ${response.status}`);
    }
  };
  await post("/v1/board/channels", { path: "evidence" });
  const page = await (await fetch(`${base}/v1/board/tasks?limit=200`)).json();
  let count = page.tasks?.length ?? 0;
  for (let index = count; index < 55; index += 1) {
    await post("/v1/board/tasks", {
      channel: "evidence",
      text: `证据队列任务 ${index + 1}`,
    });
  }
  const after = await (await fetch(`${base}/v1/board/tasks?limit=200`)).json();
  return { before: count, after: after.tasks?.length ?? 0 };
}

async function themeBackground(page) {
  return page.evaluate(() => {
    // Settings and the plugin page draw their own page root; the workspace and
    // live board use books-shell. Read the first real (non-transparent,
    // non-black) themed root so the assertion tracks the product surface, not
    // the host body behind it.
    const candidates = [
      '[data-testid="books-shell"]',
      '[data-testid="settings-page"]',
      '[data-testid="plugins-page"]',
      '[data-testid="board-page"]',
      "main",
    ];
    for (const selector of candidates) {
      const element = document.querySelector(selector);
      if (!element) continue;
      const background = getComputedStyle(element).backgroundColor;
      if (background && background !== "rgba(0, 0, 0, 0)" && background !== "transparent" && background !== "rgb(0, 0, 0)") {
        return background;
      }
    }
    return getComputedStyle(document.body).backgroundColor;
  });
}

/** The 390 wrap fix's real geometry: card height, heading column width, first
 * description line width and horizontal overflow. The description is a Text
 * component whose first line span carries "引擎 →"; measuring that span is the
 * browser equivalent of the TUI test's heading width assertion. */
async function storageLayout(page) {
  return page.evaluate(() => {
    const rect = (element) => {
      if (!element) return null;
      const box = element.getBoundingClientRect();
      return {
        x: Math.round(box.x * 10) / 10,
        y: Math.round(box.y * 10) / 10,
        width: Math.round(box.width * 10) / 10,
        height: Math.round(box.height * 10) / 10,
      };
    };
    const section = document.querySelector('[data-testid="settings-storage"]');
    const intro = document.querySelector('[data-testid="settings-storage-intro"]');
    const heading = document.querySelector('[data-testid="settings-storage-intro-heading"]');
    const descriptionLine = [...(heading?.querySelectorAll("span") ?? [])].find((element) =>
      (element.textContent ?? "").includes("引擎 →"),
    );
    return {
      section: rect(section),
      intro: rect(intro),
      heading: rect(heading),
      descriptionLine: rect(descriptionLine),
      viewport: { width: window.innerWidth, height: window.innerHeight },
      documentScrollWidth: document.documentElement.scrollWidth,
      bodyScrollWidth: document.body.scrollWidth,
      horizontalOverflow: document.documentElement.scrollWidth > window.innerWidth,
      badge: (document.querySelector('[data-testid="settings-storage-stream"]')?.innerText ?? "").trim(),
    };
  });
}

async function setTheme(page, theme) {
  const wanted = THEME_BACKGROUND[theme];
  const read = () => themeBackground(page);
  let current = await read();
  for (let attempt = 0; attempt < 5 && current !== wanted; attempt += 1) {
    const control = page.getByTestId("system-bar-theme");
    if (!(await control.count())) throw new Error("system-bar theme control unavailable");
    await control.click();
    await page.waitForTimeout(450);
    current = await read();
  }
  if (current !== wanted) {
    throw new Error(`theme ${theme}: expected ${wanted}, got ${current}`);
  }
  return current;
}

async function scrollTo(page, selector) {
  const target = page.locator(selector).first();
  await target.waitFor({ state: "visible", timeout: 20_000 });
  await target.evaluate((element) => element.scrollIntoView({ block: "start", inline: "nearest" }));
  await page.waitForTimeout(350);
}

async function openStaticSettings(page, port) {
  await page.goto(`http://127.0.0.1:${port}/settings?fixture=1`, {
    waitUntil: "domcontentloaded",
  });
  await page.waitForSelector('[data-testid="settings-rail"]', { timeout: 20_000 });
  await page.getByTestId("settings-section-storage").click({ force: true });
  await page.waitForSelector('[data-testid="settings-storage"]', { timeout: 20_000 });
  await page.waitForSelector('[data-testid="settings-storage-error"]', { timeout: 20_000 });
  await page.waitForFunction(
    () => {
      const section = document.querySelector('[data-testid="settings-storage"]');
      return (
        !!section &&
        section.innerText.replace(/\s+/g, "").includes("这个部署没有接入存储管理接口。")
      );
    },
    undefined,
    { timeout: 20_000 },
  );
  await page.waitForFunction(
    () => (document.querySelector('[data-testid="settings-storage-stream"]')?.textContent ?? "").trim() !== "",
    undefined,
    { timeout: 20_000 },
  );
}

async function openLiveSettings(page, base) {
  await page.goto(`${base}/settings`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector('[data-testid="settings-rail"]', { timeout: 25_000 });
  await page.getByTestId("settings-section-storage").click({ force: true });
  await page.waitForSelector('[data-testid="settings-storage-mounts"]', { timeout: 25_000 });
  await page.waitForFunction(
    () => {
      const text = document.querySelector('[data-testid="settings-storage-stream"]')?.textContent ?? "";
      return ["实时", "重连中", "兜底读取", "不支持实时 · 兜底读取"].includes(text.trim());
    },
    undefined,
    { timeout: 20_000 },
  );
}

async function openFixturePlugins(page, port, extra = "") {
  await page.goto(`http://127.0.0.1:${port}/plugins?fixture=1${extra}`, {
    waitUntil: "domcontentloaded",
  });
  await page.waitForSelector('[data-testid="plugins-inventory"]', { timeout: 20_000 });
}

async function openLivePluginEmpty(page, base) {
  await page.route("**/v1/plugins*", (route) =>
    route.fulfill(
      jsonBody(200, {
        generation: 1,
        plugins: [],
        tools: [],
        hooks: {},
      }),
    ),
  );
  await page.goto(`${base}/plugins`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector('[data-testid="plugins-inventory"]', { timeout: 25_000 });
  await page.waitForSelector('[data-testid="plugins-empty"]', { timeout: 20_000 });
}

async function openQueueError(page, base) {
  await page.route("**/v1/board/tasks*", (route) =>
    route.fulfill(jsonBody(500, { error: "任务队列暂时不可用（上游 502）" })),
  );
  await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector('[data-testid="board-queue-error"]', { timeout: 25_000 });
}

async function openQueueStale(page, base) {
  let failArmed = false;
  await page.route("**/v1/board/tasks*", (route) => {
    if (failArmed) {
      return route.fulfill(jsonBody(500, { error: "上游读取失败" }));
    }
    return route.continue();
  });
  await page.goto(`${base}/board`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector('[data-testid="board-queue"]', { timeout: 25_000 });
  await page.waitForSelector('[data-testid="board-load-more"]', { timeout: 25_000 });
  failArmed = true;
  await page.getByTestId("board-load-more").click();
  await page.waitForSelector('[data-testid="board-queue-stale"]', { timeout: 20_000 });
  await page.waitForTimeout(500);
}

async function openBoardSync(page, base) {
  await page.goto(`${base}/board/sync`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector('[data-testid="board-header"]', { timeout: 25_000 });
  await page.waitForSelector('[data-testid="board-refresh"]', { timeout: 20_000 });
}

const SCENES = [
  {
    name: "storage",
    label: "Storage · fixture build (badge / designed not-wired face)",
    description:
      "Packaged ?fixture=1 build → Settings → Storage. The fixture has no storage API, so the designed not-wired face renders and the stream badge carries the new fallback wording (base: 轮询; head: 不支持实时 · 兜底读取). At 390 the head stacks the long badge row below the heading: intro <300px, heading/description column >=120px, no horizontal overflow.",
    target: '[data-testid="settings-storage"]',
    trigger: "static ?fixture=1 → Settings → Storage; fixture transport exposes no StorageApi",
    expectDifferent: true,
    prepare: (page, variant) => openStaticSettings(page, PACKAGES[variant].port),
    assert: async (page, variant, width) => {
      const badge = (await page.getByTestId("settings-storage-stream").innerText()).trim();
      const text = normalizeText(await page.getByTestId("settings-storage").innerText());
      const layout = await storageLayout(page);
      const expectedBadge = variant === "before" ? "轮询" : "不支持实时 · 兜底读取";
      const checks = [
        check("badge is the base/head wording", badge === expectedBadge, expectedBadge, badge),
        check(
          "designed not-wired storage face is visible",
          text.includes("这个部署没有接入存储管理接口。"),
          true,
          text.includes("这个部署没有接入存储管理接口。"),
        ),
      ];
      if (variant === "after") {
        checks.push(
          check("intro card height < 300", layout.intro.height < 300, "<300", layout.intro.height),
          check("heading column width >= 120", layout.heading.width >= 120, ">=120", layout.heading.width),
          check(
            "description line width >= 120",
            layout.descriptionLine.width >= 120,
            ">=120",
            layout.descriptionLine.width,
          ),
          check(`section width <= viewport ${width}`, layout.section.width <= width + 0.5, `<=${width}`, layout.section.width),
          check("no horizontal overflow", layout.horizontalOverflow === false, false, layout.horizontalOverflow),
        );
      }
      assertChecks(checks, `${variant}/${"storage"}`);
      return {
        checks,
        facts: {
          badge,
          introHeight: layout.intro?.height ?? null,
          headingWidth: layout.heading?.width ?? null,
          descriptionWidth: layout.descriptionLine?.width ?? null,
          sectionWidth: layout.section?.width ?? null,
          documentScrollWidth: layout.documentScrollWidth,
          horizontalOverflow: layout.horizontalOverflow,
        },
        layout,
      };
    },
  },
  {
    name: "storage-live",
    label: "Storage · real local mount (live product)",
    description:
      "Real `keel start` local product with a real SQLite core mount → Settings → Storage. The base build shows its page-level 刷新 control; the head build has no header refresh and renders the same live mount from the deployment API. At 390 the short badge row also stacks below the heading (intro <300px, heading/description column >=120px, no horizontal overflow).",
    target: '[data-testid="settings-storage-mounts"]',
    trigger: "live keel 0.19.0, local-only auth, temporary KEEL_HOME; GET /v1/storage/{engines,mounts,bindings} + SSE",
    expectDifferent: true,
    prepare: (page, variant) => openLiveSettings(page, LIVE[variant].base),
    assert: async (page, variant, width) => {
      const text = await page.getByTestId("settings-storage-mounts").innerText();
      const refreshCount = await page.getByTestId("settings-storage-refresh").count();
      const badge = (await page.getByTestId("settings-storage-stream").innerText()).trim();
      const layout = await storageLayout(page);
      const checks = [
        check("real local mount is rendered", text.includes("local") && text.includes("sqlite"), true, text.includes("local") && text.includes("sqlite")),
        check("core mount row is marked core", text.includes("core"), true, text.includes("core")),
        check(
          `page-level refresh ${variant === "before" ? "present" : "absent"}`,
          variant === "before" ? refreshCount === 1 : refreshCount === 0,
          variant === "before" ? 1 : 0,
          refreshCount,
        ),
        check("stream badge is a real state, not 连接中", ["实时", "重连中", "兜底读取", "不支持实时 · 兜底读取"].includes(badge), true, badge),
      ];
      if (variant === "after") {
        checks.push(
          check("intro card height < 300", layout.intro.height < 300, "<300", layout.intro.height),
          check("heading column width >= 120", layout.heading.width >= 120, ">=120", layout.heading.width),
          check(
            "description line width >= 120",
            layout.descriptionLine.width >= 120,
            ">=120",
            layout.descriptionLine.width,
          ),
          check(`section width <= viewport ${width}`, layout.section.width <= width + 0.5, `<=${width}`, layout.section.width),
          check("no horizontal overflow", layout.horizontalOverflow === false, false, layout.horizontalOverflow),
        );
      }
      assertChecks(checks, `${variant}/storage-live`);
      return {
        checks,
        facts: {
          badge,
          refreshCount,
          introHeight: layout.intro?.height ?? null,
          headingWidth: layout.heading?.width ?? null,
          descriptionWidth: layout.descriptionLine?.width ?? null,
          sectionWidth: layout.section?.width ?? null,
          documentScrollWidth: layout.documentScrollWidth,
          horizontalOverflow: layout.horizontalOverflow,
        },
        layout,
      };
    },
  },
  {
    name: "plugins",
    label: "Plugins · fixture inventory (header refresh removed)",
    description:
      "Packaged ?fixture=1 build → /plugins. The fixture inventory is the product-shaped sample; the base build has the obsolete header 刷新 control, the head build omits it.",
    target: '[data-testid="plugins-inventory"]',
    trigger: "static ?fixture=1 → /plugins",
    expectDifferent: true,
    prepare: (page, variant) => openFixturePlugins(page, PACKAGES[variant].port),
    assert: async (page, variant) => {
      const text = await page.getByTestId("plugins-inventory").innerText();
      const hasRefresh = normalizeText(text).includes("刷新");
      const checks = [
        check(
          `header refresh ${variant === "before" ? "present" : "absent"}`,
          variant === "before" ? hasRefresh : !hasRefresh,
          variant === "before",
          hasRefresh,
        ),
        check("fixture inventory rows render", text.includes("3 个插件"), true, text.includes("3 个插件")),
      ];
      assertChecks(checks, `${variant}/plugins`);
      return { checks, facts: { headerRefresh: hasRefresh } };
    },
  },
  {
    name: "plugins-permission",
    label: "Plugins · permission face + recovery",
    description:
      "Packaged ?fixture=1 build with the fixture's real failure parameter `fixturePluginsFailStatus=403`. The base build keeps only the permission card; the head build adds the explicit 重新读取 recovery action.",
    target: '[data-testid="plugins-inventory"]',
    trigger: "static ?fixture=1&fixturePluginsFailStatus=403 → /plugins",
    expectDifferent: true,
    prepare: (page, variant) => openFixturePlugins(page, PACKAGES[variant].port, "&fixturePluginsFailStatus=403"),
    assert: async (page, variant) => {
      await page.waitForSelector('[data-testid="plugins-no-permission"]', { timeout: 20_000 });
      const text = await page.getByTestId("plugins-inventory").innerText();
      const hasRefresh = normalizeText(text).includes("刷新");
      const recovery = await page
        .getByTestId("plugins-inventory")
        .getByText("重新读取", { exact: true })
        .count();
      const checks = [
        check("permission face is visible", text.includes("没有权限读取插件"), true, text.includes("没有权限读取插件")),
        check(
          `header refresh ${variant === "before" ? "present" : "absent"}`,
          variant === "before" ? hasRefresh : !hasRefresh,
          variant === "before",
          hasRefresh,
        ),
        check(
          `explicit recovery ${variant === "after" ? "present" : "absent"}`,
          variant === "after" ? recovery > 0 : recovery === 0,
          variant === "after",
          recovery,
        ),
      ];
      assertChecks(checks, `${variant}/plugins-permission`);
      return { checks, facts: { headerRefresh: hasRefresh, recovery } };
    },
  },
  {
    name: "plugins-empty",
    label: "Plugins · empty inventory (live, intercepted empty answer)",
    description:
      "Real live product with GET /v1/plugins answered as an empty inventory. The base build tells the reader to 刷新本页 and keeps the header 刷新; the head build uses the new sentence and has no header refresh and no fake rows.",
    target: '[data-testid="plugins-inventory"]',
    trigger: "live product, route-intercept GET /v1/plugins → 200 {plugins:[],tools:[]}",
    expectDifferent: true,
    prepare: (page, variant) => openLivePluginEmpty(page, LIVE[variant].base),
    assert: async (page, variant) => {
      const text = await page.getByTestId("plugins-inventory").innerText();
      const hasRefresh = normalizeText(text).includes("刷新");
      const checks = [
        check("empty face is visible", text.includes("没有已装配的插件"), true, text.includes("没有已装配的插件")),
        check("empty count is 0", text.includes("0 个插件"), true, text.includes("0 个插件")),
        check(
          `header refresh ${variant === "before" ? "present" : "absent"}`,
          variant === "before" ? hasRefresh : !hasRefresh,
          variant === "before",
          hasRefresh,
        ),
        check(
          "empty description is the base/head sentence",
          variant === "before"
            ? text.includes("装配完成后刷新本页")
            : text.includes("插件装配后会出现在这里。"),
          true,
          variant === "before" ? text.includes("装配完成后刷新本页") : text.includes("插件装配后会出现在这里。"),
        ),
      ];
      assertChecks(checks, `${variant}/plugins-empty`);
      return { checks, facts: { headerRefresh: hasRefresh } };
    },
  },
  {
    name: "plugins-error",
    label: "Plugins · error face + retry",
    description:
      "Packaged ?fixture=1 build with `fixturePluginsFailStatus=503`. The real LoadFailure card carries the retry in both builds; the base build also keeps the obsolete header 刷新, which the head build removes.",
    target: '[data-testid="plugins-inventory"]',
    trigger: "static ?fixture=1&fixturePluginsFailStatus=503 → /plugins",
    expectDifferent: true,
    prepare: (page, variant) => openFixturePlugins(page, PACKAGES[variant].port, "&fixturePluginsFailStatus=503"),
    assert: async (page, variant) => {
      await page.waitForSelector('[data-testid="plugins-error"]', { timeout: 20_000 });
      const text = await page.getByTestId("plugins-inventory").innerText();
      const errorFace = (await page.getByTestId("plugins-error").innerText()).trim();
      const hasRefresh = normalizeText(text).includes("刷新");
      const retry = await page.getByTestId("plugins-error").getByText("重试", { exact: true }).count();
      const failureSentence =
        errorFace.includes("插件清单暂时不可用") || /plugin inventory is unavailable/i.test(errorFace);
      const checks = [
        check("error face is visible", errorFace.length > 0, true, errorFace.length > 0),
        check("error face carries the read failure", failureSentence, true, failureSentence),
        check("error retry is available", retry > 0, true, retry),
        check(
          `header refresh ${variant === "before" ? "present" : "absent"}`,
          variant === "before" ? hasRefresh : !hasRefresh,
          variant === "before",
          hasRefresh,
        ),
      ];
      assertChecks(checks, `${variant}/plugins-error`);
      return { checks, facts: { headerRefresh: hasRefresh, retry, errorFace: errorFace.slice(0, 120) } };
    },
  },
  {
    name: "queue-read-error",
    label: "Board queue · real first-read failure",
    description:
      "Real live board with GET /v1/board/tasks answered 500. The product's own QueueError face renders (title, failure text, retry). No DOM text is written; the old injection test id is asserted absent.",
    target: '[data-testid="board-queue"]',
    trigger: "live product, route-intercept GET /v1/board/tasks* → 500 {error:任务队列暂时不可用（上游 502）}",
    expectDifferent: false,
    note:
      "The QueueError component is unchanged between base and head, so these two captures are expected to be visually identical. The board-surface wording change is captured in board-sync-reread.",
    prepare: (page, variant) => openQueueError(page, LIVE[variant].base),
    assert: async (page, variant) => {
      const text = await page.getByTestId("board-queue-error").innerText();
      const injected = await page.locator('[data-testid="queue-read-error-evidence"]').count();
      const checks = [
        check("product QueueError title is visible", text.includes("没能读到任务队列"), true, text.includes("没能读到任务队列")),
        check(
          "real failure text is visible",
          text.includes("任务队列暂时不可用（上游 502）"),
          true,
          text.includes("任务队列暂时不可用（上游 502）"),
        ),
        check("retry action is visible", text.includes("重试"), true, text.includes("重试")),
        check("no injected evidence node", injected === 0, 0, injected),
      ];
      assertChecks(checks, `${variant}/queue-read-error`);
      return { checks, facts: { injected } };
    },
  },
  {
    name: "queue-stale",
    label: "Board queue · real stale read after load-more failure",
    description:
      "Real live board with 55 seeded tasks: the first page loads, then GET /v1/board/tasks (load more) fails. The product keeps the loaded rows and renders the real 显示的是上次读取的内容 stale note with the server's failure text.",
    target: '[data-testid="board-queue"]',
    trigger: "live product, 55 seeded tasks, route-intercept the second GET /v1/board/tasks* → 500 {error:上游读取失败}",
    expectDifferent: false,
    note:
      "The stale note is identical base/head because the locale fallback (board.queue.refreshFailed) only runs when a failure carries no message; every reachable transport failure carries one. The real server message is shown instead.",
    prepare: (page, variant) => openQueueStale(page, LIVE[variant].base),
    assert: async (page, variant) => {
      const text = await page.getByTestId("board-queue-stale").innerText();
      const injected = await page.locator('[data-testid="queue-read-error-evidence"]').count();
      const checks = [
        check("stale note is visible", text.includes("显示的是上次读取的内容"), true, text.includes("显示的是上次读取的内容")),
        check("server failure text is visible", text.includes("上游读取失败"), true, text.includes("上游读取失败")),
        check("queue rows stayed on screen", (await page.getByTestId("board-queue-scroll").count()) === 1, 1, await page.getByTestId("board-queue-scroll").count()),
        check("no injected evidence node", injected === 0, 0, injected),
      ];
      assertChecks(checks, `${variant}/queue-stale`);
      return { checks, facts: { injected } };
    },
  },
  {
    name: "board-sync-reread",
    label: "Board · manual snapshot action wording (real diff)",
    description:
      "Real live board → Sync. This is the board surface where the obsolete page-level affordance was renamed: base 刷新 / 刷新任务面, head 重新读取 / 重新读取任务面. The label is visible at both widths.",
    target: '[data-testid="board-header"]',
    trigger: "live product → /board/sync (sync is disabled by the deployment, which is the page's real state)",
    expectDifferent: true,
    prepare: (page, variant) => openBoardSync(page, LIVE[variant].base),
    assert: async (page, variant) => {
      const button = page.getByTestId("board-refresh");
      const label = (await button.innerText()).trim();
      const aria = (await button.getAttribute("aria-label")) ?? "";
      const expectedLabel = variant === "before" ? "刷新" : "重新读取";
      const expectedAria = variant === "before" ? "刷新任务面" : "重新读取任务面";
      const checks = [
        check("manual snapshot action is visible", label === expectedLabel, expectedLabel, label),
        check("accessibility label follows the visible label", aria === expectedAria, expectedAria, aria),
        check("real sync-disabled state is visible", (await page.locator("body").innerText()).includes("同步未启用"), true, (await page.locator("body").innerText()).includes("同步未启用")),
      ];
      assertChecks(checks, `${variant}/board-sync-reread`);
      return { checks, facts: { label, aria } };
    },
  },
];

const EXPECTED_SCENE_NAMES = SCENES.map((scene) => scene.name);
for (const scene of SCENES) {
  for (const [width, height] of VIEWPORTS) {
    for (const theme of THEMES) {
      // Fail before the browser starts if a filename would be ambiguous.
      if (!scene.name || /[^a-z0-9-]/.test(scene.name)) throw new Error(`bad scene name: ${scene.name}`);
      if (!width || !height || !theme) throw new Error("bad viewport/theme");
    }
  }
}

if (merge && requestedNames.length === 0) {
  throw new Error("--merge needs --only=<scene,...>; a full run does not merge");
}
const scenesToCapture = requestedNames.length
  ? SCENES.filter((scene) => requestedNames.includes(scene.name))
  : SCENES;
if (requestedNames.length && scenesToCapture.length !== requestedNames.length) {
  const missing = requestedNames.filter((name) => !SCENES.some((scene) => scene.name === name));
  throw new Error(`unknown --only scene(s): ${missing.join(", ")}`);
}
const previousCapture = merge
  ? JSON.parse(readFileSync(join(evidenceRoot, "capture-results.json"), "utf8"))
  : null;
if (previousCapture) {
  const targeted = new Set(scenesToCapture.map((scene) => scene.name));
  results.push(...previousCapture.results.filter((row) => !targeted.has(row.scene)));
  diffReceipts.push(...(previousCapture.metadata?.diffs ?? []).filter((row) => !targeted.has(row.scene)));
}
const expectedSceneCount = merge ? SCENES.length : scenesToCapture.length;

await startStaticServer(PACKAGES.before.root, PACKAGES.before.port);
await startStaticServer(PACKAGES.after.root, PACKAGES.after.port);
const seeded = {};
if (scenesToCapture.some((scene) => scene.name === "queue-stale")) {
  for (const variant of ["before", "after"]) {
    seeded[variant] = await seedBoard(LIVE[variant].base);
  }
}
metadata.seededTasks = Object.keys(seeded).length ? seeded : {};

const browser = await chromium.launch({
  executablePath: chromiumPath,
  headless: true,
  args: ["--no-sandbox"],
});

const requestedTheme = (theme) => theme;

try {
  for (const variant of ["before", "after"]) {
    for (const scene of scenesToCapture) {
      for (const [width, height] of VIEWPORTS) {
        const context = await browser.newContext({
          viewport: { width, height },
          deviceScaleFactor: 1,
          locale: "zh-CN",
        });
        const page = await context.newPage();
        const consoleErrors = [];
        const pageErrors = [];
        const requestFailures = [];
        page.on("console", (message) => {
          if (message.type() === "error") consoleErrors.push(message.text());
        });
        page.on("pageerror", (error) => pageErrors.push(error.message));
        page.on("requestfailed", (request) => {
          requestFailures.push({
            url: request.url(),
            error: request.failure()?.errorText ?? "",
          });
        });
        await page.addInitScript(() => {
          try {
            localStorage.setItem("keel:locale", "zh-CN");
          } catch {
            /* a host without storage keeps the launch locale */
          }
        });

        await scene.prepare(page, variant);
        const assertion = await scene.assert(page, variant, width);
        const targetText = (await page.locator(scene.target).first().innerText()).slice(0, 5000);
        const bodyText = (await page.locator("body").innerText()).slice(-3000);
        for (const theme of THEMES) {
          await setTheme(page, theme);
          // Scroll after the theme pass too: switching the scheme can re-layout
          // the card and move the target.
          await scrollTo(page, scene.target);
          await page.waitForTimeout(250);
          const directory = join(evidenceRoot, variant, "shots");
          mkdirSync(directory, { recursive: true });
          const filename = `${width}-${theme}-${scene.name}.png`;
          const screenshot = join(directory, filename);
          await page.screenshot({ path: screenshot, fullPage: false });
          const relative = `${variant}/shots/${filename}`;
          results.push({
            variant,
            width,
            height,
            theme,
            scene: scene.name,
            route: page.url(),
            trigger: scene.trigger,
            selector: scene.target,
            targetText,
            bodyText,
            checks: assertion.checks,
            facts: assertion.facts,
            screenshot: relative,
            screenshotSha256: sha256(screenshot),
            pageErrors,
            consoleErrors,
            requestFailures,
          });
        }
        await context.close();
      }
    }
  }

  // Every required image must exist; the report references only real files.
  const expectedScenes = merge ? SCENES : scenesToCapture;
  const expectedShots = [];
  for (const variant of ["before", "after"]) {
    for (const scene of expectedScenes) {
      for (const [width] of VIEWPORTS) {
        for (const theme of THEMES) {
          expectedShots.push(`${variant}/shots/${width}-${theme}-${scene.name}.png`);
        }
      }
    }
  }
  const missing = expectedShots.filter((relative) => !has(join(evidenceRoot, relative)));
  if (missing.length) throw new Error(`missing screenshots: ${missing.join(", ")}`);

  // Record visual deltas; assert the scenes that carry a product change are
  // actually different, while keeping the unchanged queue error honest.
  for (const scene of merge ? scenesToCapture : SCENES) {
    for (const [width] of VIEWPORTS) {
      for (const theme of THEMES) {
        const before = results.find(
          (row) => row.variant === "before" && row.scene === scene.name && row.width === width && row.theme === theme,
        );
        const after = results.find(
          (row) => row.variant === "after" && row.scene === scene.name && row.width === width && row.theme === theme,
        );
        if (!before || !after) throw new Error(`missing pair ${scene.name}/${width}/${theme}`);
        diffReceipts.push({
          scene: scene.name,
          width,
          theme,
          identical: before.screenshotSha256 === after.screenshotSha256,
          beforeSha256: before.screenshotSha256,
          afterSha256: after.screenshotSha256,
        });
      }
    }
    if (scene.expectDifferent) {
      const pairs = diffReceipts.filter((row) => row.scene === scene.name);
      if (pairs.every((row) => row.identical)) {
        throw new Error(`scene ${scene.name}: expected a visible base/head difference, all pairs are identical`);
      }
    }
  }
} catch (error) {
  failures.push(String(error?.stack ?? error));
  console.error("capture failed:", error);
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
}

metadata.capturedAt = new Date().toISOString();
const previousSceneMeta = previousCapture?.metadata?.scenes ?? [];
const currentSceneMeta = scenesToCapture.map((scene) => ({
  name: scene.name,
  label: scene.label,
  description: scene.description,
  trigger: scene.trigger,
  selector: scene.target,
  expectDifferent: scene.expectDifferent,
  note: scene.note ?? "",
}));
metadata.scenes = [...previousSceneMeta.filter((scene) => !scenesToCapture.some((next) => next.name === scene.name)), ...currentSceneMeta].sort(
  (left, right) => EXPECTED_SCENE_NAMES.indexOf(left.name) - EXPECTED_SCENE_NAMES.indexOf(right.name),
);
metadata.diffs = diffReceipts;
metadata.failures = failures;
metadata.uncovered = failures.length ? null : 0;
metadata.counts = {
  screenshots: results.length,
  expectedScreenshots: expectedSceneCount * VIEWPORTS.length * THEMES.length * 2,
};
writeFileSync(join(evidenceRoot, "capture-results.json"), JSON.stringify({ metadata, results }, null, 2));

// ---- report ---------------------------------------------------------------
const escape = (value) =>
  String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
const sceneByName = new Map(SCENES.map((scene) => [scene.name, scene]));
const resultsByScene = (scene) => results.filter((row) => row.scene === scene.name);
const sortedResults = (scene) =>
  resultsByScene(scene).sort(
    (left, right) =>
      ["before", "after"].indexOf(left.variant) - ["before", "after"].indexOf(right.variant) ||
      left.width - right.width ||
      THEMES.indexOf(left.theme) - THEMES.indexOf(right.theme),
  );
const factsOf = (scene) => {
  const rows = sortedResults(scene);
  return rows.length ? rows[0].facts ?? {} : {};
};
const packageRows = metadata.packages
  .map(
    (pkg) =>
      `<tr><td>${escape(pkg.variant)}</td><td><code>${escape(pkg.root)}</code></td><td><code>${escape(pkg.app)}</code></td><td><code>${escape(pkg.appSha256)}</code></td><td><code>${escape(pkg.rebuiltRoot)}</code></td><td><code>${escape(pkg.rebuiltAppSha256)}</code></td><td>${pkg.rebuiltMatches ? "identical app bundle" : "MISMATCH"}</td></tr>`,
  )
  .join("");
const liveRows = Object.entries(metadata.live)
  .map(
    ([variant, live]) =>
      `<tr><td>${escape(variant)}</td><td><code>${escape(live.base)}</code></td><td>${escape(live.pid)}</td><td>${escape(live.version)}</td><td><code>${escape(live.home)}</code></td><td><code>${escape(live.web)}</code></td></tr>`,
  )
  .join("");
const sceneSections = SCENES.map((scene) => {
  const rows = sortedResults(scene);
  const figures = rows
    .map(
      (row) => `<figure><img src="${escape(row.screenshot)}" alt="${escape(
        `${row.variant} ${row.width}x${row.height} ${row.theme} ${scene.name}`,
      )}"><figcaption>${escape(row.variant)} · ${row.width}×${row.height} · ${escape(row.theme)}</figcaption></figure>`,
    )
    .join("");
  const factRows = ["before", "after"]
    .map((variant) => {
      const row = rows.find((entry) => entry.variant === variant && entry.width === 1280 && entry.theme === "dark") ?? rows.find((entry) => entry.variant === variant);
      if (!row) return "";
      const facts = Object.entries(row.facts ?? {})
        .map(([key, value]) => `${escape(key)}=${escape(value)}`)
        .join(", ");
      return `<tr><td>${escape(variant)}</td><td><code>${escape(row.route)}</code></td><td><code>${escape(row.trigger)}</code></td><td><code>${escape(row.selector)}</code></td><td>${facts}</td><td>${escape(row.targetText.replace(/\s+/g, " ").slice(0, 320))}</td></tr>`;
    })
    .join("");
  const sceneDiffs = diffReceipts.filter((row) => row.scene === scene.name);
  const diffSummary = sceneDiffs.length
    ? `${sceneDiffs.filter((row) => row.identical).length}/${sceneDiffs.length} pairs identical`
    : "not computed";
  return `<section class="scene"><h2>${escape(scene.label)}</h2><p>${escape(scene.description)}</p><p class="meta"><strong>Trigger:</strong> <code>${escape(scene.trigger)}</code> · <strong>Selector:</strong> <code>${escape(scene.target)}</code> · <strong>Base/head:</strong> ${escape(diffSummary)}</p>${scene.note ? `<p class="note">${escape(scene.note)}</p>` : ""}<div class="grid">${figures}</div><details><summary>Per-capture facts (route, trigger, selector, actual text)</summary><table><tr><th>Variant</th><th>Route</th><th>Trigger</th><th>Selector</th><th>Facts</th><th>Actual text</th></tr>${factRows}</table></details></section>`;
}).join("");
const failureBlock = failures.length
  ? `<div class="failure"><h2>Capture failed</h2><pre>${escape(failures.join("\n\n"))}</pre></div>`
  : "";
const report = `<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><title>#299 / #302 refresh surfaces — visual evidence</title>
<style>
  body{font:15px/1.55 system-ui,-apple-system,"Segoe UI",sans-serif;max-width:1560px;margin:32px auto;padding:0 22px;background:#f4f2ed;color:#1f2421}
  h1{margin:0 0 6px;font-size:28px}h2{margin:0 0 8px;font-size:20px}p{margin:8px 0}
  code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;word-break:break-all}
  .scene{margin:42px 0;padding-top:20px;border-top:1px solid #c9c5ba}
  .grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;margin:16px 0}
  figure{margin:0;background:#fff;padding:6px;border:1px solid #bdb8ac;border-radius:6px}
  img{display:block;width:100%;height:auto;border:1px solid #ddd}
  figcaption{font-size:12px;color:#4d534e;margin-top:5px}
  table{border-collapse:collapse;width:100%;background:#fff;margin:12px 0}
  td,th{border-bottom:1px solid #c9c5ba;padding:7px 8px;text-align:left;vertical-align:top;font-size:13px}
  th{background:#e9e5db}
  .meta,.note{color:#3f4641}
  .note{border-left:3px solid #b0872f;padding-left:10px}
  .failure{background:#fee;border:1px solid #c33;padding:12px;margin:20px 0}
  details{margin-top:10px}
  summary{cursor:pointer;font-weight:600}
  @media (max-width:900px){.grid{grid-template-columns:repeat(2,minmax(0,1fr))}}
</style>
<h1>Keel #299 / #302 — refresh surfaces, recaptured on real product states</h1>
<p><strong>Code head:</strong> <code>${escape(metadata.gitHead)}</code>. Before: base <code>49632345</code> package <code>${escape(PACKAGES.before.root)}</code>. After: head <code>${escape(metadata.gitHead.slice(0, 8))}</code> package <code>${escape(PACKAGES.after.root)}</code>. Both package app bundles were compared with a fresh rebuild from the same commit (identical sha256 below).</p>
${merge ? `<p class="note">Targeted recapture: <code>storage</code> and <code>storage-live</code> were re-captured at <code>${escape(metadata.gitHead)}</code>; every other scene keeps the receipt and image from the previous evidence capture.</p>` : ""}
<p>Every scene is captured at 1280×900 and 390×844 in dark and light. Locale is zh-CN. Static scenes use the packaged <code>?fixture=1</code> route; live scenes use a real <code>keel start</code> local product with a real SQLite mount, and trigger failures by answering the real HTTP endpoint (route interception), never by writing text into the DOM. The old <code>queue-read-error-evidence</code> injection node is asserted absent.</p>
<p><strong>Coverage:</strong> ${results.length} captured images, UNCOVERED = ${metadata.uncovered === null ? "capture failed" : metadata.uncovered}. Raw receipts: <a href="capture-results.json">capture-results.json</a>.</p>
<h2>Build provenance</h2>
<table><tr><th>Variant</th><th>Captured package</th><th>App bundle</th><th>App sha256</th><th>Rebuilt from commit</th><th>Rebuilt sha256</th><th>Proof</th></tr>${packageRows}</table>
<h2>Live product instances</h2>
<table><tr><th>Variant</th><th>Base URL</th><th>PID</th><th>Version</th><th>KEEL_HOME</th><th>Web dir</th></tr>${liveRows}</table>
${metadata.seededTasks && Object.keys(metadata.seededTasks).length ? `<p>Live board seeding: <code>${escape(JSON.stringify(metadata.seededTasks))}</code> (the queue-stale scene needs more than one page).</p>` : ""}
${failureBlock}
${sceneSections}
<h2>Notes</h2>
<p>The queue read-error face is the product's own component and is unchanged between base and head, so its paired screenshots are visually identical by design. The string that changed in this panel is the stale-note fallback (<code>board.queue.refreshFailed</code>, 刷新失败 → 读取失败), which is only used when a failure carries no message; every reachable transport failure carries one (an HTTP error body or <code>Failed to fetch</code>). The real stale scene above therefore shows the server's message. The visible board-surface change (manual snapshot action 刷新 → 重新读取) is captured in <code>board-sync-reread</code>.</p>
<p>The static servers were started by this script on ports ${PACKAGES.before.port}/${PACKAGES.after.port} and closed in <code>finally</code>. The live servers were started outside the script and are recorded with their PIDs above; the capture run does not leave Chromium or a static server behind.</p>
`;
writeFileSync(join(evidenceRoot, "report.html"), report);

console.log(
  JSON.stringify(
    {
      ok: failures.length === 0,
      screenshots: results.length,
      expected: metadata.counts.expectedScreenshots,
      uncovered: metadata.uncovered,
      failures,
      packages: metadata.packages.map((pkg) => ({
        variant: pkg.variant,
        appSha256: pkg.appSha256,
        rebuiltMatches: pkg.rebuiltMatches,
      })),
      live: Object.fromEntries(Object.entries(metadata.live).map(([key, value]) => [key, value.pid])),
    },
    null,
    2,
  ),
);
if (failures.length) process.exitCode = 1;
