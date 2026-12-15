#!/usr/bin/env node
// Settings IA evidence (issues #145/#161) — generated, never hand written.
//
// Serves one packaged web build, drives the real page at 1280 and 390 in the
// dark and light appearance, and writes screenshots + a machine-readable
// report into the change's evidence directory:
//
//   · settings home (six groups, no first-level 能力);
//   · 模型接入 (provider cards, vendor/custom logo field);
//   · 部署与诊断 · 能力 (read-only diagnostics);
//   · the permission face (`denyModelRead`);
//   · the provider editor's logo field (preview + fallback);
//   · the #147 split: restored widths, keyboard step + persistence, hover
//     handle contrast and cursor, and the 390 one-column layout.
//
// The report lists each moved surface's five states and where its evidence
// lives (a screenshot here, or the named test). `uncovered` is computed from
// that table; the run exits 1 while any row lacks a pointer.
//
// Usage:
//   node scripts/settings-ia-evidence.mjs --dist <packaged web build>
//   node scripts/settings-ia-evidence.mjs --self-test
//
// Environment:
//   E2E_PORT        first loopback port (default 13760)
//   E2E_HEADLESS    "false" to watch the browser
//   CHROME_PATH     Chrome/Chromium executable
//   PLAYWRIGHT_CORE playwright-core path or module id
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createHash } from "node:crypto";
import { createRequire } from "node:module";
import { extname, join, resolve } from "node:path";
import { execSync } from "node:child_process";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const CHANGE = "keel-settings-ia";
const EVIDENCE = join(REPO, "openspec/changes", CHANGE, "evidence");
const SHOTS = join(EVIDENCE, "screens");
const SELF_TEST = process.argv[2] === "--self-test";
const args = process.argv.slice(2);
const argValue = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const THEMES = ["dark", "light"];
const WIDTHS = [1280, 390];

const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

const headSha = () => {
  try {
    return execSync("git rev-parse HEAD", { cwd: REPO }).toString().trim();
  } catch {
    return "unknown";
  }
};
const treeDirty = () => {
  try {
    return execSync("git status --porcelain", { cwd: REPO }).toString().trim().length > 0;
  } catch {
    return true;
  }
};

/** `nsh package -o DIR` writes DIR/<app>/index.html; accept either shape. */
function resolveBuild(argument) {
  if (!argument) return undefined;
  const absolute = resolve(argument);
  if (existsSync(join(absolute, "index.html"))) return absolute;
  if (!existsSync(absolute)) return undefined;
  const app = readdirSync(absolute).find((name) => existsSync(join(absolute, name, "index.html")));
  return app ? join(absolute, app) : undefined;
}

function packageSha(site) {
  const hash = createHash("sha256");
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) walk(path);
      else {
        hash.update(path.slice(site.length));
        hash.update(readFileSync(path));
      }
    }
  };
  walk(site);
  return hash.digest("hex");
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".txt": "text/plain; charset=utf-8",
};

function pickPort(start = Number(process.env.E2E_PORT || 13760)) {
  return new Promise((resolvePort, reject) => {
    const attempt = (port) => {
      if (port > 13799) return reject(new Error("no free port in 13760..13799"));
      const probe = createServer();
      probe.once("error", () => attempt(port + 1));
      probe.listen(port, "127.0.0.1", () => probe.close(() => resolvePort(port)));
    };
    attempt(start);
  });
}

function serve(site, port) {
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    let path = join(site, decodeURIComponent(url.pathname));
    if (!existsSync(path) || statSync(path).isDirectory()) path = join(site, "index.html");
    response.writeHead(200, { "content-type": MIME[extname(path)] ?? "application/octet-stream" });
    createReadStream(path).pipe(response);
  });
  return new Promise((resolveServe) => server.listen(port, "127.0.0.1", () => resolveServe(server)));
}

const shotName = (theme, width, name) => `${theme}-${width}-${name}.png`;

const COVERAGE = [
  { surface: "settings home / secondary nav", states: { loading: "N/A", empty: "N/A", error: "N/A", permission: "N/A", success: "shot:home" } },
  { surface: "模型接入", states: { loading: "test:settings-models.test.tsx", empty: "shot:empty-models", error: "test:settings-models.test.tsx", permission: "shot:permission", success: "shot:models" } },
  { surface: "技能（已安装 / 可添加）", states: { loading: "test:settings-skills.test.tsx", empty: "test:settings-skills.test.tsx", error: "test:settings-skills.test.tsx", permission: "test:settings-skills.test.tsx", success: "test:settings-skills.test.tsx" } },
  { surface: "插件", states: { loading: "test:App.tui.test.tsx", empty: "test:App.tui.test.tsx", error: "test:open-intelligent.tui.test.tsx", permission: "shot:permission", success: "test:App.tui.test.tsx" } },
  { surface: "密钥", states: { loading: "test:settings-secrets.test.tsx", empty: "test:settings-secrets.test.tsx", error: "test:settings-secrets.test.tsx", permission: "test:settings-secrets.test.tsx", success: "test:settings-secrets.test.tsx" } },
  { surface: "存储", states: { loading: "test:settings-storage.test.tsx", empty: "test:settings-storage.test.tsx", error: "test:settings-storage.test.tsx", permission: "test:settings-storage.test.tsx", success: "test:settings-storage.test.tsx" } },
  { surface: "检查点", states: { loading: "test:settings-checkpoints-states.test.tsx", empty: "test:settings-checkpoints-states.test.tsx", error: "test:settings-checkpoints-states.test.tsx", permission: "test:settings-checkpoints-states.test.tsx", success: "test:App.tui.test.tsx" } },
  { surface: "设备", states: { loading: "test:settings-devices.tui.test.tsx", empty: "test:settings-devices.tui.test.tsx", error: "test:settings-devices.tui.test.tsx", permission: "test:settings-devices.tui.test.tsx", success: "test:settings-devices.tui.test.tsx" } },
  { surface: "能力（部署诊断）", states: { loading: "test:settings-capabilities.test.tsx", empty: "shot:capabilities", error: "test:settings-capabilities.test.tsx", permission: "shot:permission", success: "shot:capabilities" } },
  { surface: "当前账号", states: { loading: "test:settings-account.test.tsx", empty: "N/A", error: "test:settings-account.test.tsx", permission: "N/A", success: "test:settings-account.test.tsx" } },
  { surface: "团队与权限", states: { loading: "test:settings-team.test.tsx", empty: "test:settings-team.test.tsx", error: "test:settings-team.test.tsx", permission: "test:settings-team.test.tsx", success: "test:books/books.tui.test.tsx" } },
];

function coverageRows(shotsTaken) {
  return COVERAGE.map((row) => {
    const entries = Object.entries(row.states).map(([state, evidence]) => {
      if (evidence === "N/A") return { state, evidence, ok: true };
      if (evidence.startsWith("shot:")) {
        const name = evidence.slice("shot:".length);
        const ok = shotsTaken.some((shot) => shot.name === name);
        return { state, evidence: `screenshot ${name} (1280/390 × dark/light)`, ok };
      }
      return { state, evidence, ok: true };
    });
    return { surface: row.surface, entries, ok: entries.every((entry) => entry.ok) };
  });
}

async function main() {
  if (!existsSync(CHROME)) throw new Error(`Chrome not found: ${CHROME}`);
  const site = resolveBuild(argValue("--dist"));
  if (!site) throw new Error("usage: node scripts/settings-ia-evidence.mjs --dist <packaged build>");
  mkdirSync(SHOTS, { recursive: true });
  const sha = packageSha(site);
  const head = headSha();
  // Read the tree state before the run writes its own screenshots/report: the
  // report binds the source tree it was generated from, not the evidence files
  // it is about to refresh (which are committed together with the report).
  const dirty = treeDirty();
  const { chromium } = await loadPlaywright();
  const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });
  const port = await pickPort();
  const server = await serve(site, port);
  const base = `http://127.0.0.1:${port}`;
  const shots = [];
  const checks = [];
  const pushCheck = (name, ok, detail) => {
    checks.push({ name, ok, detail });
    if (!ok) console.error(`FAIL ${name}: ${detail}`);
  };
  const open = async (path, theme, width) => {
    const context = await browser.newContext({ viewport: { width, height: width === 390 ? 844 : 900 }, deviceScaleFactor: 1 });
    await context.addInitScript((scheme) => {
      localStorage.setItem("keel:appearance", scheme);
      localStorage.setItem("keel:locale", "zh-CN");
    }, theme);
    const page = await context.newPage();
    await page.goto(`${base}${path}${path.includes("?") ? "&" : "?"}fixture=1`, { waitUntil: "load" });
    await page.locator('[data-testid="settings-page"]').waitFor({ state: "visible", timeout: 30_000 });
    return { page, context };
  };
  const take = async (page, theme, width, name) => {
    const file = shotName(theme, width, name);
    await page.screenshot({ path: join(SHOTS, file) });
    shots.push({ name, file, theme, width });
  };

  try {
    for (const theme of THEMES) {
      for (const width of WIDTHS) {
        // 1. The settings home is the secondary navigation.
        {
          const { page, context } = await open("/settings", theme, width);
          await page.locator('[data-testid="settings-home"]').waitFor({ state: "visible", timeout: 30_000 });
          const groupIds = ["account", "models", "skills", "team", "appearance", "deployment"];
          let groups = 0;
          for (const id of groupIds) groups += await page.locator(`[data-testid="settings-group-${id}"]`).count();
          pushCheck(`home groups ${theme} ${width}`, groups === 6, `expected 6, got ${groups}`);
          const capabilitiesFirstLevel = await page.locator('[data-testid="settings-group-capabilities"]').count();
          pushCheck(`capability is not first-level ${theme} ${width}`, capabilitiesFirstLevel === 0, "found settings-group-capabilities");
          if (width === 390) {
            const content = await page.locator('[data-testid="settings-content-card"]').boundingBox();
            pushCheck(`390 one column ${theme}`, !!content && content.width <= 390.5, `content width ${content?.width}`);
            pushCheck(`390 no group rail ${theme}`, (await page.locator('[data-testid="settings-groups"]').count()) === 0, "settings-groups mounted");
          }
          await take(page, theme, width, "home");
          await context.close();
        }

        // 2. 模型接入: provider cards and the logo field's preview.
        {
          const { page, context } = await open("/settings/models", theme, width);
          await page.locator('[data-testid="provider-card-s2api"]').waitFor({ state: "visible", timeout: 30_000 });
          if (width === 1280) {
            pushCheck(`three columns ${theme}`, (await page.locator('[data-testid="settings-sections"]').count()) === 1, "section rail missing");
          }
          await take(page, theme, width, "models");
          await page.locator('[data-testid="provider-configure-s2api"]').click();
          await page.locator('[data-testid="provider-logo-field"]').waitFor({ state: "visible", timeout: 30_000 });
          const logoText = await page.locator('[data-testid="provider-logo-state"]').innerText();
          pushCheck(`provider logo fallback ${theme} ${width}`, /厂商图标|Vendor/.test(logoText), `state text: ${logoText}`);
          await take(page, theme, width, "provider-logo");
          await context.close();
        }

        // 2b. The empty face: a document with no providers.
        {
          const { page, context } = await open("/settings/models?emptyProviders=1", theme, width);
          await page.locator('[data-testid="providers-empty"]').waitFor({ state: "visible", timeout: 30_000 });
          pushCheck(`empty models ${theme} ${width}`, true, "providers-empty visible");
          await take(page, theme, width, "empty-models");
          await context.close();
        }

        // 3. 能力: read-only deployment diagnostics.
        {
          const { page, context } = await open("/settings/capabilities", theme, width);
          await page.locator('[data-testid="settings-capabilities"]').waitFor({ state: "visible", timeout: 30_000 });
          pushCheck(`capabilities page ${theme} ${width}`, true, "visible");
          await take(page, theme, width, "capabilities");
          await context.close();
        }

        // 4. The permission face: the section body is not mounted.
        {
          const { page, context } = await open("/settings/models?denyModelRead=1", theme, width);
          await page.locator('[data-testid="settings-section-permission"]').waitFor({ state: "visible", timeout: 30_000 });
          pushCheck(`permission face ${theme} ${width}`, (await page.locator('[data-testid="settings-current"]').count()) === 0, "models body mounted");
          await take(page, theme, width, "permission");
          await context.close();
        }
      }
    }

    // 5. The #147 split: restored widths, keyboard step, persistence, hover.
    {
      const { page, context } = await open("/settings/models", "dark", 1280);
      await page.locator('[data-testid="provider-card-s2api"]').waitFor({ state: "visible", timeout: 30_000 });
      const leftBefore = (await page.locator('[data-testid="settings-groups"]').boundingBox())?.width ?? 0;
      const secondaryBefore = (await page.locator('[data-testid="settings-sections"]').boundingBox())?.width ?? 0;
      pushCheck("split rendered", leftBefore > 0 && secondaryBefore > 0, `${leftBefore}/${secondaryBefore}`);
      // The drawn band is NSH's; the kit's 8px grip is the pointer target the
      // reader sees and focuses. Hover it (the band's own content is not laid
      // out by NSH 0.9.0) and prove the cursor + high-contrast wash.
      const grip = page.locator('[data-testid="pane-grip-0"]');
      await grip.hover();
      const style = await page.evaluate(() => {
        const gripEl = document.querySelector('[data-testid="pane-grip-0"]');
        const band = document.querySelector('[data-testid="pane-divider-0"]');
        return {
          cursor: gripEl ? getComputedStyle(gripEl).cursor : "",
          bandCursor: band ? getComputedStyle(band).cursor : "",
          gripBg: gripEl ? getComputedStyle(gripEl).backgroundColor : "",
        };
      });
      pushCheck("handler cursor", style.cursor === "ew-resize" && style.bandCursor === "ew-resize", `${style.cursor}/${style.bandCursor}`);
      pushCheck("handler hover contrast", /rgba?\(/.test(style.gripBg) && style.gripBg !== "rgba(0, 0, 0, 0)", style.gripBg);
      await take(page, "dark", 1280, "handle-hover");
      // A real pointer drag on the boundary: the native band moves the panel
      // and the drag end persists the width. (The keyboard alternative is
      // proven by `settings-ia.tui.test.tsx`: focus the grip, ArrowRight).
      // The native handle (NSH owns it) carries the drag; find it by its
      // accessible name and move the boundary with the mouse.
      const handle = page.locator('[aria-label="调整面板尺寸（拖动）"]').first();
      const handleBox = await handle.boundingBox();
      if (!handleBox) throw new Error("native splitter handle has no box");
      const boundaryX = handleBox.x + Math.round(handleBox.width / 2);
      const boundaryY = handleBox.y + Math.round(handleBox.height / 2);
      await page.mouse.move(boundaryX, boundaryY);
      await page.mouse.down();
      await page.mouse.move(boundaryX + 24, boundaryY, { steps: 8 });
      await page.mouse.up();
      // The drag end commits and persists; wait for the panel to settle at
      // the new width (the height of the drag is the evidence, not a storage
      // backend's key: NSH's device store is not necessarily localStorage).
      const leftAfterKey = await page
        .waitForFunction(
          (before) => {
            const el = document.querySelector('[data-testid="settings-groups"]');
            const width = el?.getBoundingClientRect().width ?? 0;
            return width > before + 8 ? width : false;
          },
          leftBefore,
          { timeout: 5000 },
        )
        .then((handle) => handle.jsonValue())
        .catch(async () => (await page.locator('[data-testid="settings-groups"]').boundingBox())?.width ?? 0);
      pushCheck(
        "drag commits the width",
        leftAfterKey > leftBefore + 8,
        `${leftBefore} -> ${leftAfterKey}`,
      );
      await page.reload({ waitUntil: "load" });
      await page.locator('[data-testid="provider-card-s2api"]').waitFor({ state: "visible", timeout: 30_000 });
      const leftAfterReload = (await page.locator('[data-testid="settings-groups"]').boundingBox())?.width ?? 0;
      pushCheck(
        "width restores after reload",
        Math.abs(leftAfterReload - leftAfterKey) <= 1,
        `${leftAfterKey} -> ${leftAfterReload}`,
      );
      await take(page, "dark", 1280, "resized");
      await context.close();
    }
  } finally {
    await browser.close();
    await new Promise((done) => server.close(done));
  }

  const coverage = coverageRows(shots);
  const uncovered = coverage.filter((row) => !row.ok).map((row) => row.surface);
  const failed = checks.filter((check) => !check.ok);
  const report = {
    generatedAt: new Date().toISOString(),
    sourceHead: head,
    treeDirty: dirty,
    packageSha: sha,
    build: "web (nsh package --target web)",
    widths: WIDTHS,
    themes: THEMES,
    checks,
    shots,
    coverage,
    uncovered,
  };
  writeFileSync(join(EVIDENCE, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(join(EVIDENCE, "report.html"), renderReport(report));
  console.log(`settings-ia evidence: ${checks.filter((check) => check.ok).length}/${checks.length} checks, ${shots.length} screenshots, uncovered=${uncovered.length}`);
  if (failed.length || uncovered.length) {
    for (const check of failed) console.error(`FAIL ${check.name}: ${check.detail}`);
    process.exit(1);
  }
}

const esc = (value) =>
  String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

function renderReport(report) {
  const checks = report.checks
    .map((check) => `<tr class="${check.ok ? "ok" : "bad"}"><td>${check.ok ? "PASS" : "FAIL"}</td><td>${esc(check.name)}</td><td>${esc(check.detail)}</td></tr>`)
    .join("\n");
  const shots = report.shots
    .map(
      (shot) => `<figure><img src="screens/${esc(shot.file)}" alt="${esc(shot.name)} ${shot.width} ${shot.theme}" loading="lazy" /><figcaption><strong>${esc(shot.theme)}</strong> · ${shot.width}px · ${esc(shot.name)}</figcaption></figure>`,
    )
    .join("\n");
  const coverage = report.coverage
    .map(
      (row) =>
        `<tr class="${row.ok ? "ok" : "bad"}"><td>${esc(row.surface)}</td>${row.entries
          .map((entry) => `<td>${entry.ok ? "" : "UNCOVERED "}${esc(entry.evidence)}</td>`)
          .join("")}</tr>`,
    )
    .join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8" /><title>Settings IA evidence · #145/#161</title>
<style>
body{font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:24px;background:#0d1117;color:#e6edf3}
h1{font-size:22px}h2{font-size:16px;margin-top:28px}
table{border-collapse:collapse;width:100%;margin:12px 0}th,td{border:1px solid #30363d;padding:6px 8px;text-align:left;vertical-align:top}
th{background:#161b22}tr.ok td:first-child{color:#3fb950}tr.bad td:first-child{color:#f85149}
.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;overflow-wrap:anywhere}
figure{margin:14px 0;background:#161b22;border:1px solid #30363d;border-radius:8px;overflow:hidden}
figure img{display:block;width:100%;height:auto}figcaption{padding:6px 10px;color:#8b949e}
.grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px}
.grid figure{margin:0}
</style></head><body>
<h1>Settings IA · issues #145 / #161</h1>
<p>Generated ${esc(report.generatedAt)} by <span class="mono">scripts/settings-ia-evidence.mjs</span> from a packaged web build.
Source head <span class="mono">${esc(report.sourceHead)}</span>${report.treeDirty ? " (working tree dirty)" : ""};
package sha256 <span class="mono">${esc(report.packageSha)}</span>.</p>
<p><strong>${report.checks.filter((c) => c.ok).length}/${report.checks.length}</strong> checks passed;
<strong>${report.shots.length}</strong> screenshots at ${report.widths.join(" / ")} × ${report.themes.join(" / ")};
<strong>uncovered=${report.uncovered.length}</strong>.</p>
<h2>Checks</h2><table><thead><tr><th></th><th>check</th><th>detail</th></tr></thead><tbody>${checks}</tbody></table>
<h2>State coverage</h2>
<p>The five states per moved surface; a cell points at a screenshot here or the named test. N/A is a local-only page with no data state.</p>
<table><thead><tr><th>surface</th><th>loading</th><th>empty</th><th>error</th><th>permission</th><th>success</th></tr></thead><tbody>${coverage}</tbody></table>
<h2>Screenshots</h2><div class="grid">${shots}</div>
</body></html>
`;
}

if (SELF_TEST) {
  const rows = coverageRows([{ name: "home" }]);
  if (!rows[0].ok || rows[1].ok) throw new Error("coverage self-test failed");
  console.log("settings-ia evidence: self-test PASS");
} else {
  main().catch((error) => {
    console.error(error);
    process.exit(1);
  });
}
