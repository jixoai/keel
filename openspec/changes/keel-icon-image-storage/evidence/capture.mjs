#!/usr/bin/env node
// Evidence capture for keel-icon-image-storage (issue #320).
//
// Requirements:
//   · a packaged web build served by a live `keel serve` (SQLite project)
//   · env: E2E_BASE, E2E_TOKEN, E2E_TENANT, E2E_DB, E2E_BOT_ID, E2E_SESSION_ID,
//          E2E_PASSWORD, E2E_WEB_DIR, E2E_PACKAGE_COMMAND
//   · Chrome + playwright-core (PLAYWRIGHT_CORE or a resolvable module)
//
// It drives the real product UI at 1280 and 390 in dark and light, saves a
// project logo from text/emoji, saves a Bot text avatar, captures the API JSON
// and the SQLite rows, and exercises the refusal cases (recipe, unknown,
// non-image, incomplete, foreign). It writes screenshots + report.json +
// index.html under this change's evidence directory. UNCOVERED must be 0.
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, basename } from "node:path";
import { fileURLToPath } from "node:url";
import crypto from "node:crypto";

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO = join(HERE, "../../../..");
console.log(`evidence repo root: ${REPO}`);
if (!existsSync(join(REPO, "go.mod")) || !existsSync(join(REPO, "web"))) {
  throw new Error(`evidence repo root is not the Keel checkout: ${REPO}`);
}
const OUT = HERE;
const SCREENS = join(OUT, "screens");
mkdirSync(SCREENS, { recursive: true });

const BASE = process.env.E2E_BASE || "http://127.0.0.1:13757";
const TOKEN = process.env.E2E_TOKEN || "";
const TENANT = process.env.E2E_TENANT || "";
const DB = process.env.E2E_DB || "";
const BOT_ID = process.env.E2E_BOT_ID || "";
const SESSION_ID = process.env.E2E_SESSION_ID || "";
const PROJECT_NAME = process.env.E2E_PROJECT_NAME || "发版验收";
const USERNAME = process.env.E2E_USERNAME || "root";
const PASSWORD = process.env.E2E_PASSWORD || "";
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const CODE_HEAD = process.env.E2E_CODE_HEAD || "";
const WEB_DIR = process.env.E2E_WEB_DIR || "";
const PACKAGE_COMMAND = process.env.E2E_PACKAGE_COMMAND || "";

if (!TOKEN || !TENANT || !DB || !BOT_ID || !SESSION_ID || !PASSWORD) {
  throw new Error("E2E_TOKEN / E2E_TENANT / E2E_DB / E2E_BOT_ID / E2E_SESSION_ID / E2E_PASSWORD are required");
}
if (!WEB_DIR || !existsSync(join(WEB_DIR, "index.html"))) {
  throw new Error("E2E_WEB_DIR is required: the packaged web build served by the evidence process");
}
if (!PACKAGE_COMMAND) {
  throw new Error("E2E_PACKAGE_COMMAND is required: the command that produced E2E_WEB_DIR");
}
if (!/^[0-9a-f]{40}$/.test(CODE_HEAD)) {
  throw new Error("E2E_CODE_HEAD is required: the commit under test, written into report.json");
}
const WORKTREE_HEAD = execFileSync("git", ["rev-parse", "HEAD"], { cwd: REPO, encoding: "utf8" }).trim();
if (WORKTREE_HEAD !== CODE_HEAD) {
  throw new Error(`evidence must run at the code head: E2E_CODE_HEAD=${CODE_HEAD}, worktree HEAD=${WORKTREE_HEAD}`);
}

const sha256 = (value) => crypto.createHash("sha256").update(value).digest("hex");

/** The committed source tree, independent of checkout timestamps. Hash the
 * exact `git ls-tree -r <codeHead>` output from the corrected repo root so an
 * external `git ls-tree -r <codeHead> | shasum -a 256` reproduces it. */
const SOURCE_HASH_COMMAND = `git ls-tree -r <codeHead> | shasum -a 256`;
const SOURCE_HASH = sha256(execFileSync("git", ["ls-tree", "-r", CODE_HEAD], { cwd: REPO, encoding: "utf8" }));
const SOURCE_TREE = execFileSync("git", ["rev-parse", `${CODE_HEAD}^{tree}`], { cwd: REPO, encoding: "utf8" }).trim();

/** The package is a temporary build (it may be removed after the run). Commit
 * a manifest of every relative path, size and sha256 plus the index.html hash
 * and the build command, so a reviewer can recompute each file without the
 * temporary directory. */
const packageManifestOf = (root) => {
  const files = [];
  const walk = (dir, prefix) => {
    for (const entry of readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const relative = prefix ? `${prefix}/${entry.name}` : entry.name;
      const absolute = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(absolute, relative);
      } else {
        const bytes = readFileSync(absolute);
        files.push({ path: relative, size: bytes.length, sha256: sha256(bytes) });
      }
    }
  };
  walk(root, "");
  files.sort((a, b) => a.path.localeCompare(b.path));
  return {
    root: basename(root),
    fileCount: files.length,
    indexSha256: sha256(readFileSync(join(root, "index.html"))),
    files,
  };
};

const PACKAGE_MANIFEST = {
  codeHead: CODE_HEAD,
  generatedAt: new Date().toISOString(),
  buildCommand: PACKAGE_COMMAND,
  ...packageManifestOf(WEB_DIR),
};
const PACKAGE_MANIFEST_TEXT = `${JSON.stringify(PACKAGE_MANIFEST, null, 2)}\n`;
writeFileSync(join(OUT, "package-manifest.json"), PACKAGE_MANIFEST_TEXT);
const PACKAGE_MANIFEST_HASH = sha256(PACKAGE_MANIFEST_TEXT);

const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  try {
    return requireFromHere(requireFromHere.resolve(PLAYWRIGHT));
  } catch (error) {
    throw new Error(`playwright-core is not resolvable; set PLAYWRIGHT_CORE to its module path (${error.message})`);
  }
};

const api = async (path, init = {}) => {
  const response = await fetch(`${BASE}${path}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${TOKEN}`,
      ...(init.body && !init.headers?.["Content-Type"] ? { "Content-Type": "application/json" } : {}),
      ...(init.headers ?? {}),
    },
  });
  const text = await response.text();
  let body;
  try {
    body = JSON.parse(text);
  } catch {
    body = text;
  }
  return { status: response.status, body };
};

const sql = (db, statement) => execFileSync("sqlite3", [db, statement], { encoding: "utf8" }).trim();
const jsonSql = (db, statement) => {
  const raw = sql(db, statement);
  return raw ? JSON.parse(raw) : null;
};

/** Evidence is committed: a live `file:` web ticket in a URL is a credential.
 * Replace every ticket query value (and any bare ticket token) before anything
 * is written to disk. */
const redactTicketParams = (value) => {
  const redact = (text) => text
    .replace(/([?&]ticket=)[^&\s"'<>]*/gi, "$1<redacted>")
    .replace(/keel_wvt_v1\.[A-Za-z0-9._-]+/g, "<redacted>");
  if (typeof value === "string") return redact(value);
  if (Array.isArray(value)) return value.map(redactTicketParams);
  if (value && typeof value === "object") {
    return Object.fromEntries(Object.entries(value).map(([key, child]) => [key, redactTicketParams(child)]));
  }
  return value;
};

const retiredKeys = ["text", "fontSize", "pattern", "gradientStart", "gradientEnd", "gradientAngle", "shape", "preset"];
const retiredIn = (value) => {
  const found = new Set();
  const walk = (node) => {
    if (Array.isArray(node)) {
      node.forEach(walk);
      return;
    }
    if (node && typeof node === "object") {
      for (const [key, child] of Object.entries(node)) {
        if (retiredKeys.includes(key)) found.add(key);
        walk(child);
      }
    }
  };
  walk(value);
  return [...found].sort();
};

// --- refusal fixtures: a metadata-only upload and another tenant's row ------
const dbTenantRows = sql(DB, "PRAGMA table_info(blobs);");
if (!dbTenantRows.includes("tenant_id")) throw new Error(`not a tenant DB: ${DB}`);
const incompleteID = crypto.randomUUID();
const insertBlob = (tenantRow, blobID, complete) => {
  const sha = crypto.randomBytes(32).toString("hex");
  sql(
    DB,
    `INSERT INTO blobs (tenant_id, blob_id, sha256, size, mime, storage_kind, lane_class, complete) ` +
      `VALUES ('${tenantRow}', '${blobID}', X'${sha}', 8, 'image/png', 1, 1, ${complete});`,
  );
};
insertBlob(TENANT, incompleteID, 0);

/** Create a genuine other-tenant complete image blob through the store, then
 * remove the throw-away program. The fixture DB's tenant guard refuses a
 * foreign tenant_id inside this tenant's file, which is exactly why the API
 * cannot see a foreign blob: it only ever reads this tenant's rows. */
const foreignBlob = () => {
  const dir = join(REPO, ".tmp-keel-320-foreign-blob");
  const control = process.env.E2E_CONTROL_DB || join(dirname(DB), "..", "control.db");
  const tenantDir = dirname(DB);
  mkdirSync(dir, { recursive: true });
  writeFileSync(
    join(dir, "main.go"),
    `package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

func main() {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite, DSN: "sqlite:" + os.Args[1], SQLiteTenantDir: os.Args[2],
	})
	if err != nil { panic(err) }
	defer st.Close()
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "foreign-"+tenant.String()[:8]); err != nil { panic(err) }
	raw := []byte("foreign-tenant-image")
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(ctx, tenant, uuid.New(), sum[:], int64(len(raw)), "image/png", store.StoragePGChunked)
	if err != nil { panic(err) }
	if err := st.AppendChunk(ctx, tenant, id, 0, raw); err != nil { panic(err) }
	if err := st.CompleteBlob(ctx, tenant, id, 1); err != nil { panic(err) }
	fmt.Printf("%s %s\\n", tenant.String(), id.String())
}
`,
  );
  try {
    const output = execFileSync("go", ["run", "./.tmp-keel-320-foreign-blob", control, tenantDir], {
      cwd: REPO,
      encoding: "utf8",
    }).trim();
    const [foreignTenant, fileId] = output.split(/\s+/);
    if (!foreignTenant || !fileId) throw new Error(`bad foreign blob output: ${output}`);
    return { tenant: foreignTenant, fileId };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
};
const foreign = foreignBlob();
const foreignID = foreign.fileId;

const upload = async (path, mime, bytes) => {
  const response = await fetch(`${BASE}${path}`, {
    method: "POST",
    headers: { Authorization: `Bearer ${TOKEN}`, "Content-Type": mime },
    body: bytes,
  });
  return { status: response.status, body: await response.json() };
};

const nonImage = await upload("/v1/files", "text/plain", new TextEncoder().encode("not an image"));
if (nonImage.status !== 201) throw new Error(`non-image upload = ${nonImage.status}`);
const svgUpload = await upload(
  "/v1/files",
  "image/svg+xml",
  new TextEncoder().encode('<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>'),
);
if (svgUpload.status !== 201) throw new Error(`svg upload = ${svgUpload.status}`);

const createProject = (name, logo) =>
  api("/v1/projects", { method: "POST", body: JSON.stringify({ name, description: "拒绝路径", logo }) });

const negatives = [];
const negativeCase = async (name, logo, why) => {
  const result = await createProject(`拒绝-${name}`, logo);
  negatives.push({ case: name, why, status: result.status, body: result.body });
  if (result.status !== 400) throw new Error(`${name}: status ${result.status}, want 400`);
};
await negativeCase("recipe", { text: "售", pattern: "dots", gradientStart: "#111111", shape: "circle" }, "the retired composition recipe");
await negativeCase("unknown", { fileId: crypto.randomUUID() }, "a fileId with no upload row");
await negativeCase("incomplete", { fileId: incompleteID }, "a metadata-only (incomplete) upload");
await negativeCase("foreign", { fileId: foreignID }, "a complete image row owned by another tenant_id");
await negativeCase("non-image", { fileId: nonImage.body.fileId }, "a completed text/plain upload");
await negativeCase("svg", { fileId: svgUpload.body.fileId }, "an SVG upload; identity marks accept raster MIME only");

const projectsAfterNegatives = await api("/v1/projects");
if ((projectsAfterNegatives.body.projects ?? []).some((project) => project.name.startsWith("拒绝-"))) {
  throw new Error("a refused project create left a row behind");
}

// --- browser -----------------------------------------------------------------
const { chromium } = await loadPlaywright();
const VIEWPORTS = [
  { id: "1280", width: 1280, height: 900 },
  { id: "390", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];
const SURFACES = ["project-create", "projects-list", "sessions-chip", "bot-avatar-input", "bot-avatar-saved", "bot-list"];
const TOTAL_SHOTS = SURFACES.length * VIEWPORTS.length * THEMES.length;
const shotName = (theme, width, surface) => `${theme}-${width}-${surface}.png`;
const screenshots = [];
const failures = [];
const checks = {};
const previewSeen = { project: 0, bot: 0 };
let projectImageSrc = "";

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const context = await browser.newContext({
  viewport: { width: 1280, height: 900 },
  deviceScaleFactor: 2,
  locale: "zh-CN",
});
const page = await context.newPage();
page.on("pageerror", (error) => failures.push(`pageerror: ${error.message}`));
page.on("console", (message) => {
  if (message.type() === "error") failures.push(`console: ${message.text().slice(0, 240)}`);
});

const loginIfNeeded = async () => {
  await page.goto(`${BASE}/`, { waitUntil: "load" });
  await page.waitForSelector('[data-testid="login-username"], [data-testid="work-mode-projects"]', { timeout: 30_000 });
  if (await page.locator('[data-testid="login-username"]').count()) {
    await page.locator('[data-testid="login-username"] input').fill(USERNAME);
    await page.locator('[data-testid="login-password"] input').fill(PASSWORD);
    await page.locator('[data-testid="login-submit"]').click();
  }
  await page.waitForSelector('[data-testid="work-mode-projects"]', { timeout: 30_000 });
};

const setTheme = async (theme) => {
  const button = page.locator('[data-testid="system-bar-theme"]');
  const label = (await button.getAttribute("aria-label")) ?? "";
  const currentLight = label.includes("深色");
  if (currentLight !== (theme === "light")) {
    await button.click();
    await page.waitForTimeout(500);
  }
};

const openCreateSheet = async () => {
  await page.locator('[data-testid="work-mode-projects"]').click();
  await page.locator('[data-testid="work-new-project"]').click();
  await page.locator('[data-testid="project-name"] input').fill(PROJECT_NAME);
  await page.locator('[data-testid="project-description"] textarea').fill("图标渲染成图片存储的验收项目。");
  await page.locator('[data-testid="project-logo-text"] input').fill("🚀发");
  await page.locator('[data-testid="project-logo-font-size"] input').fill("20");
  await page.getByText("点阵", { exact: true }).click();
  await page.locator('[data-testid="project-logo-gradient-start"] input').fill("#2563eb");
  await page.locator('[data-testid="project-logo-gradient-end"] input').fill("#14b8a6");
  await page.getByText("圆形", { exact: true }).click();
  await page.waitForSelector('[data-testid="project-logo-preview"]', { timeout: 10_000 });
  // The preview is rendered through the same path as the saved image; wait for
  // its bytes before the screenshot so it cannot show the fallback.
  await waitForStoredImage('[data-testid="project-logo-preview"]');
  await page.waitForTimeout(300);
};

const cancelCreateSheet = async () => {
  await page.getByRole("button", { name: "取消" }).last().click();
  await page.waitForTimeout(500);
};

const waitForStoredImage = async (selector, { all = false, timeout = 20_000 } = {}) => {
  await page.waitForFunction(({ selector, all }) => {
    const nodes = Array.from(document.querySelectorAll(selector));
    if (!nodes.length) return false;
    const loaded = nodes.map((node) => {
      const image = node.tagName === "IMG" ? node : node.querySelector("img");
      return !!image && image.complete && image.naturalWidth > 0;
    });
    return all ? loaded.every(Boolean) : loaded.some(Boolean);
  }, { selector, all }, { timeout });
};

const screenshot = async (theme, width, surface) => {
  const name = shotName(theme, width, surface);
  await page.screenshot({ path: join(SCREENS, name) });
  screenshots.push({ theme, width, surface, file: `screens/${name}` });
};

const ensureProject = async () => {
  const current = await api("/v1/projects");
  let project = (current.body.projects ?? []).find((row) => row.name === PROJECT_NAME);
  if (!project) {
    await setTheme("dark");
    await page.setViewportSize({ width: 1280, height: 900 });
    await openCreateSheet();
    await page.locator('[data-testid="project-create-submit"]').click();
    await page.waitForFunction(
      (name) => document.body.innerText.includes(`已创建项目「${name}」`),
      PROJECT_NAME,
      { timeout: 30_000 },
    );
    const after = await api("/v1/projects");
    project = (after.body.projects ?? []).find((row) => row.name === PROJECT_NAME);
  }
  if (!project) throw new Error("project was not created");
  if (!project.logo?.fileId) throw new Error(`project logo is not an image reference: ${JSON.stringify(project.logo)}`);
  const linked = await api(`/v1/projects/${project.projectId}/sessions`, {
    method: "POST",
    body: JSON.stringify({ sessionId: SESSION_ID }),
  });
  if (linked.status !== 201 && linked.status !== 200 && linked.status !== 409) {
    throw new Error(`link session = ${linked.status} ${JSON.stringify(linked.body)}`);
  }
  return project;
};

await loginIfNeeded();
const project = await ensureProject();
await page.reload({ waitUntil: "load" });
await page.waitForSelector('[data-testid="work-mode-projects"]', { timeout: 30_000 });

for (const theme of THEMES) {
  for (const viewport of VIEWPORTS) {
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await page.waitForTimeout(400);
    await setTheme(theme);

    // Project create sheet with the text/emoji input and style controls.
    await openCreateSheet();
    previewSeen.project += 1;
    await screenshot(theme, viewport.id, "project-create");
    await cancelCreateSheet();

    // Projects list: the stored image is the mark.
    await page.locator('[data-testid="work-mode-projects"]').click();
    await page.waitForTimeout(600);
    await page.waitForSelector('[data-testid="project-stored-logo"]', { timeout: 20_000 });
    await waitForStoredImage('[data-testid="project-stored-logo"]');
    projectImageSrc = await page.evaluate(() => {
      const node = document.querySelector('[data-testid="project-stored-logo"]');
      const image = node && (node.tagName === "IMG" ? node : node.querySelector("img"));
      return image?.src ?? "";
    });
    if (!/^https?:\/\//.test(projectImageSrc)) {
      failures.push(`project stored image src is not absolute: ${projectImageSrc}`);
    }
    await screenshot(theme, viewport.id, "projects-list");

    // Sessions: the project chip carries the same stored image.
    await page.locator('[data-testid="work-mode-sessions"]').click();
    await page.waitForTimeout(700);
    await page.waitForSelector('[data-testid="project-chip-' + project.projectId + '"]', { timeout: 20_000 });
    await waitForStoredImage('[data-testid="project-stored-logo"]', { all: true });
    await screenshot(theme, viewport.id, "sessions-chip");

    // Bot avatar: the input stays text/emoji; saving stores an image.
    if (viewport.width < 600) {
      await page.locator('[data-testid="books-tab-bots"]').click();
    } else {
      await page.locator('[data-testid="books-chapter-bots"]').click();
    }
    await page.waitForSelector('[data-testid="bots-head"]', { timeout: 20_000 });
    const row = page.locator(`[data-testid="bot-row-${BOT_ID}"], [data-testid="bot-card-${BOT_ID}"]`).first();
    const rowButton = row.locator('[role="button"]');
    if (await rowButton.count()) await rowButton.first().click();
    else await row.click();
    await page.waitForSelector('[data-testid="bot-page"]', { timeout: 20_000 });
    if (viewport.width < 600) {
      await page.locator('[data-testid="bot-segment-identity"]').click();
    } else {
      await page.locator('[data-testid="bot-section-identity"]').click();
    }
    await page.waitForSelector('[data-testid="bot-avatar-editor"]', { timeout: 20_000 });
    const avatarInput = page.locator('[data-testid="bot-avatar-text"] input');
    await avatarInput.fill("售");
    // The live draft preview uses the same renderer/palette as the save; wait
    // for its bytes so the input shot is not the fallback.
    await waitForStoredImage('[data-testid="bot-avatar-draft-preview"]', { timeout: 20_000 });
    previewSeen.bot += 1;
    await page.waitForTimeout(300);
    await screenshot(theme, viewport.id, "bot-avatar-input");
    await page.locator('[data-testid="bot-avatar-save"]').click();
    await page.waitForFunction(
      () => document.body.innerText.includes("头像已保存为图片"),
      null,
      { timeout: 20_000 },
    );
    try {
      await waitForStoredImage('[data-testid="bot-stored-avatar"]', { timeout: 30_000 });
    } catch (error) {
      const debug = await page.evaluate(() => {
        const nodes = Array.from(document.querySelectorAll('[data-testid="bot-stored-avatar"]'));
        return nodes.map((node) => {
          const image = node.tagName === "IMG" ? node : node.querySelector("img");
          return { tag: node.tagName, img: image ? { src: image.src.slice(0, 160), complete: image.complete, width: image.naturalWidth } : null };
        });
      });
      throw new Error(`bot stored avatar did not load: ${JSON.stringify(debug)} (${error.message})`);
    }
    await page.waitForTimeout(300);
    await screenshot(theme, viewport.id, "bot-avatar-saved");

    // The Bots index renders the stored image in its table (1280) / cards
    // (390); that consumer face gets its own shot.
    if (viewport.width < 600) {
      await page.locator('[data-testid="books-tab-bots"]').click();
    } else {
      await page.locator('[data-testid="books-chapter-bots"]').click();
    }
    await page.waitForSelector('[data-testid="bots-head"]', { timeout: 20_000 });
    await page.waitForSelector('[data-testid="bot-stored-avatar"]', { timeout: 20_000 });
    await waitForStoredImage('[data-testid="bot-stored-avatar"]');
    await page.waitForTimeout(300);
    await screenshot(theme, viewport.id, "bot-list");

    if (viewport.width < 600) {
      await page.locator('[data-testid="books-tab-workspace"]').click();
    } else {
      await page.locator('[data-testid="books-chapter-workspace"]').click();
    }
    await page.waitForTimeout(400);
  }
}

await browser.close();

// --- final reads -------------------------------------------------------------
const projectsRead = await api("/v1/projects");
const projectRead = (projectsRead.body.projects ?? []).find((row) => row.projectId === project.projectId);
const botRead = await api(`/v1/bots/${BOT_ID}`);
const logoMeta = await api(`/v1/files/${projectRead.logo.fileId}/meta`);
const botAvatar = botRead.body.bot?.avatar;

const dbProject = jsonSql(
  DB,
  `SELECT json_object('projectId', project_id, 'name', name, 'logo', json(logo)) FROM projects ` +
    `WHERE tenant_id = '${TENANT}' AND project_id = '${project.projectId}';`,
);
const dbBot = jsonSql(
  DB,
  `SELECT json_object('botId', bot_id, 'name', name, 'avatar', json(avatar)) FROM bots ` +
    `WHERE tenant_id = '${TENANT}' AND bot_id = '${BOT_ID}';`,
);

checks.projectLogoIsImageRef = !!projectRead?.logo?.fileId && Object.keys(projectRead.logo).length === 1;
checks.projectLogoMimePng = logoMeta.body.mime === "image/png";
checks.projectReadNoRecipe = retiredIn(projectRead).length === 0;
checks.dbProjectNoRecipe = retiredIn(dbProject).length === 0;
checks.dbProjectOnlyFileId = JSON.stringify(dbProject?.logo) === JSON.stringify({ fileId: projectRead.logo.fileId });
checks.botAvatarIsImage = botAvatar?.kind === "image" && typeof botAvatar.fileId === "string";
checks.dbBotNoText = retiredIn(dbBot).length === 0;
checks.dbBotImage = dbBot?.avatar?.kind === "image" && dbBot.avatar.fileId === botAvatar?.fileId;
checks.negativesAll400 = negatives.every((entry) => entry.status === 400);
checks.noPageFailures = failures.length === 0;
checks.projectPreviewRendered = previewSeen.project === THEMES.length * VIEWPORTS.length;
checks.botDraftPreviewRendered = previewSeen.bot === THEMES.length * VIEWPORTS.length;
checks.projectImageSrcAbsolute = /^https?:\/\//.test(projectImageSrc);
const covered = new Set(screenshots.map((entry) => `${entry.theme}-${entry.width}-${entry.surface}`));
const uncovered = [];
for (const theme of THEMES) {
  for (const viewport of VIEWPORTS) {
    for (const surface of SURFACES) {
      if (!covered.has(`${theme}-${viewport.id}-${surface}`)) uncovered.push(`${theme}-${viewport.id}-${surface}`);
    }
  }
}
checks.uncovered = uncovered.length;
checks.uncoveredIds = uncovered;
const pass = Object.entries(checks).every(([key, value]) => key === "uncoveredIds" || value === true || (key === "uncovered" && value === 0));

const report = redactTicketParams({
  change: "keel-icon-image-storage",
  issue: 320,
  head: CODE_HEAD,
  worktreeHead: WORKTREE_HEAD,
  sourceHash: SOURCE_HASH,
  sourceHashCommand: SOURCE_HASH_COMMAND,
  sourceTree: SOURCE_TREE,
  packageManifest: "package-manifest.json",
  packageManifestSha256: PACKAGE_MANIFEST_HASH,
  packageIndexSha256: PACKAGE_MANIFEST.indexSha256,
  packageFileCount: PACKAGE_MANIFEST.fileCount,
  packageBuildCommand: PACKAGE_COMMAND,
  packageRetention: "temporary build; the committed package-manifest.json lists every file path+sha256",
  generatedAt: new Date().toISOString(),
  base: BASE,
  tenant: TENANT,
  projectId: project.projectId,
  botId: BOT_ID,
  sessionId: SESSION_ID,
  projectImageSrc,
  checks,
  pass,
  failures,
  api: {
    projects: projectsRead.body,
    project: projectRead,
    projectLogoMeta: logoMeta.body,
    bot: botRead.body.bot,
  },
  negatives,
  db: { project: dbProject, bot: dbBot },
  screenshots,
});
writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const esc = (value) => String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
const checkRows = Object.entries(checks)
  .filter(([key]) => key !== "uncoveredIds")
  .map(([key, value]) => `<tr><td><code>${esc(key)}</code></td><td class="${value === true || (key === "uncovered" && value === 0) ? "ok" : "bad"}">${esc(JSON.stringify(value))}</td></tr>`)
  .join("\n");
const negativeRows = negatives
  .map((entry) => `<tr><td>${esc(entry.case)}</td><td>${esc(entry.why)}</td><td class="${entry.status === 400 ? "ok" : "bad"}">${entry.status}</td><td><pre>${esc(JSON.stringify(entry.body, null, 2))}</pre></td></tr>`)
  .join("\n");
const shotCards = THEMES.flatMap((theme) =>
  VIEWPORTS.flatMap((viewport) =>
    SURFACES.map((surface) => {
      const shot = screenshots.find((entry) => entry.theme === theme && entry.width === viewport.id && entry.surface === surface);
      return `<figure><figcaption>${esc(theme)} · ${esc(viewport.id)} · ${esc(surface)}</figcaption>${shot ? `<img src="${esc(shot.file)}" alt="${esc(`${theme} ${viewport.id} ${surface}`)}">` : `<p class="bad">MISSING</p>`}</figure>`;
    }),
  ),
).join("\n");

const html = redactTicketParams(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-icon-image-storage · issue #320 evidence</title>
<style>
:root { color-scheme: light dark; --bg:#f6f7f9; --card:#fff; --ink:#14171c; --muted:#5b6472; --line:#dfe3e9; --ok:#0a7a3d; --bad:#b42318; }
@media (prefers-color-scheme: dark) { :root { --bg:#101317; --card:#171b21; --ink:#e8ecf2; --muted:#98a2b3; --line:#2a3038; --ok:#4ade80; --bad:#f87171; } }
body { margin:0; padding:32px; background:var(--bg); color:var(--ink); font:14px/1.6 ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; }
h1,h2 { line-height:1.25; } h1 { margin:0 0 4px; font-size:26px; } h2 { margin:32px 0 12px; font-size:18px; }
.meta { color:var(--muted); font-family:ui-monospace, SFMono-Regular, monospace; font-size:12px; }
.card { background:var(--card); border:1px solid var(--line); border-radius:10px; padding:16px; margin:12px 0; overflow:auto; }
table { border-collapse:collapse; width:100%; font-size:13px; } th,td { border-bottom:1px solid var(--line); padding:6px 8px; text-align:left; vertical-align:top; } th { color:var(--muted); font-weight:600; }
pre { margin:4px 0; white-space:pre-wrap; word-break:break-word; max-height:180px; overflow:auto; font-size:12px; }
.ok { color:var(--ok); font-weight:600; } .bad { color:var(--bad); font-weight:600; }
.grid { display:grid; grid-template-columns:repeat(auto-fill,minmax(320px,1fr)); gap:16px; }
figure { margin:0; background:var(--card); border:1px solid var(--line); border-radius:10px; padding:10px; }
figure img { width:100%; height:auto; border-radius:6px; border:1px solid var(--line); }
figcaption { color:var(--muted); font-size:12px; margin-bottom:8px; }
.verdict { font-size:15px; font-weight:700; } .verdict.pass { color:var(--ok); } .verdict.fail { color:var(--bad); }
code { font-family:ui-monospace, SFMono-Regular, monospace; }
</style>
</head>
<body>
<h1>keel-icon-image-storage · 图标渲染成图片存储</h1>
<div class="meta">issue #320 · code head ${esc(CODE_HEAD)} · source ${esc(SOURCE_HASH.slice(0, 16))} · manifest ${esc(PACKAGE_MANIFEST_HASH.slice(0, 16))} · index ${esc(PACKAGE_MANIFEST.indexSha256.slice(0, 16))} · ${esc(report.generatedAt)} · ${esc(BASE)}</div>
<p class="verdict ${pass ? "pass" : "fail"}">${pass ? "PASS" : "FAIL"} · UNCOVERED=${uncovered.length}</p>

<h2>Checks</h2>
<div class="card"><table><thead><tr><th>check</th><th>value</th></tr></thead><tbody>${checkRows}</tbody></table></div>

<h2>API</h2>
<div class="card"><h3>GET /v1/projects (project row)</h3><pre>${esc(JSON.stringify(projectRead, null, 2))}</pre>
<h3>GET /v1/files/{fileId}/meta (the stored logo)</h3><pre>${esc(JSON.stringify(logoMeta.body, null, 2))}</pre>
<h3>GET /v1/bots/{id} (avatar)</h3><pre>${esc(JSON.stringify(botRead.body.bot, null, 2))}</pre></div>

<h2>SQLite rows (no recipe fields)</h2>
<div class="card"><h3>projects</h3><pre>${esc(JSON.stringify(dbProject, null, 2))}</pre><h3>bots</h3><pre>${esc(JSON.stringify(dbBot, null, 2))}</pre></div>

<h2>Refusal cases</h2>
<div class="card"><table><thead><tr><th>case</th><th>why</th><th>status</th><th>body</th></tr></thead><tbody>${negativeRows}</tbody></table></div>

<h2>Screenshots (${screenshots.length}/${TOTAL_SHOTS})</h2>
<div class="grid">${shotCards}</div>

<h2>Failures</h2>
<div class="card"><pre>${esc(failures.length ? failures.join("\n") : "(none)")}</pre></div>
</body>
</html>
`);
writeFileSync(join(OUT, "index.html"), html);
if (!pass) {
  console.error(`evidence FAIL: ${JSON.stringify(checks, null, 2)}`);
  process.exit(1);
}
console.log(`evidence PASS: ${screenshots.length} screenshots, code head ${CODE_HEAD}`);
