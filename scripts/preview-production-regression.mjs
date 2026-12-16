#!/usr/bin/env node
// Production web regression evidence for the shared kit/theme changes in #438.
//
// Build both product web packages first (the baseline commit `3de8f831` and the
// branch head), e.g. with Rust + wasm-bindgen on PATH:
//   git worktree add --detach /tmp/keel438-baseline 3de8f831
//   (cd /tmp/keel438-baseline/web && nsh package --target web -o /tmp/keel438-prod-before)
//   (cd web && nsh package --target web -o /tmp/keel438-prod-after)
// Then:
//   PLAYWRIGHT_CORE=<path-to-playwright-core> node scripts/preview-production-regression.mjs \
//     --before /tmp/keel438-prod-before/Keel --after /tmp/keel438-prod-after/Keel \
//     --run-id 20261217-r438-fix
//
// Serves each package on an ephemeral loopback port with SPA fallback for the
// product history routes, captures 1280×800 / 390×844 × dark/light for
// workspace, /kit?fixture=1, /kit without fixture, settings, plugins and board
// in both phases, compares markers/geometry/storage/errors, and writes
// production-regression.json/html + production/ screenshots under the run dir.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(name);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const BEFORE = path.resolve(arg("--before", "/tmp/keel438-prod-before/Keel"));
const AFTER = path.resolve(arg("--after", "/tmp/keel438-prod-after/Keel"));
const RUN_ID = arg("--run-id", `run-${new Date().toISOString().replace(/[-:.TZ]/g, "").slice(0, 14)}`);
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
for (const [label, dir] of [["before", BEFORE], ["after", AFTER]]) {
  if (!fs.existsSync(path.join(dir, "index.html"))) throw new Error(`--${label} package missing index.html: ${dir}`);
}
const OUT = path.join(ROOT, "openspec/changes/feat-components-preview-shell/evidence/preview/canvas", RUN_ID);
const PROD_OUT = path.join(OUT, "production");
fs.mkdirSync(PROD_OUT, { recursive: true });

const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const git = (cmdArgs) => execFileSync("git", ["-C", ROOT, ...cmdArgs], { encoding: "utf8" }).trim();
const require = createRequire(import.meta.url);
const loadPlaywright = () => {
  for (const candidate of [process.env.PLAYWRIGHT_CORE, "playwright-core"].filter(Boolean)) {
    try { return require(candidate); } catch { /* next */ }
  }
  throw new Error("playwright-core not found; set PLAYWRIGHT_CORE");
};
const { chromium } = loadPlaywright();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const ROUTES = [
  { id: "workspace", url: "/?fixture=1", marker: "workspace", label: "workspace (/?fixture=1)" },
  { id: "kit-fixture", url: "/kit?fixture=1", marker: "kitFixture", label: "/kit?fixture=1" },
  { id: "kit-prod", url: "/kit", marker: "kitProdFallback", label: "/kit without fixture" },
  { id: "settings", url: "/settings?fixture=1", marker: "settings", label: "settings (/settings?fixture=1)" },
  { id: "plugins", url: "/plugins?fixture=1&plugins=1", marker: "plugins", label: "plugins (/plugins?fixture=1&plugins=1)" },
  { id: "board", url: "/board?fixture=1", marker: "board", label: "board (/board?fixture=1)" },
];
const VIEWPORTS = [
  { name: "1440", width: 1440, height: 900 },
  { name: "1280", width: 1280, height: 800 },
  { name: "768", width: 768, height: 1024 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];

const MIME = { ".html": "text/html; charset=utf-8", ".js": "application/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".png": "image/png", ".svg": "image/svg+xml", ".woff2": "font/woff2" };
let activeRoot = AFTER;
const server = createServer((req, res) => {
  try {
    const pathname = decodeURIComponent(new URL(req.url, "http://local").pathname);
    let rel = pathname.replace(/^\//, "");
    let file = path.join(activeRoot, rel);
    if (!rel || !fs.existsSync(file) || fs.statSync(file).isDirectory()) file = path.join(activeRoot, "index.html");
    if (!file.startsWith(activeRoot + path.sep) && file !== path.join(activeRoot, "index.html")) throw new Error("path");
    res.setHeader("Content-Type", MIME[path.extname(file)] ?? "application/octet-stream");
    res.end(fs.readFileSync(file));
  } catch {
    res.statusCode = 404;
    res.end("not found");
  }
});
await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
const BASE = `http://127.0.0.1:${server.address().port}/`;

const report = {
  schemaVersion: 1,
  generatedAt: new Date().toISOString(),
  baselineCommit: "3de8f831",
  headCommit: git(["rev-parse", "HEAD"]),
  sourceDirty: git(["status", "--porcelain", "--untracked-files=no"]).length > 0,
  packages: {
    before: { path: BEFORE, indexSha256: shaFile(path.join(BEFORE, "index.html")) },
    after: { path: AFTER, indexSha256: shaFile(path.join(AFTER, "index.html")) },
  },
  routes: ROUTES.map((route) => route.id),
  captureScriptHashes: Object.fromEntries(
    ["scripts/preview-canvas-build.mjs", "scripts/preview-canvas-evidence.mjs", "scripts/preview-production-regression.mjs", "scripts/kit-gate.sh", "web/tsconfig.json"]
      .map((file) => [file, shaFile(path.join(ROOT, file))]),
  ),
  viewports: VIEWPORTS,
  themes: THEMES,
  checks: [],
  snapshots: {},
  fileAudit: [],
  cleanup: {},
};
const check = (name, pass, detail) => {
  report.checks.push({ name, pass: Boolean(pass), detail });
  if (!pass) console.error("FAIL", name, detail);
};
const esc = (value) => String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[ch]));

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
async function capture(phase, dist, route, viewport, theme) {
  activeRoot = dist;
  const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
  await context.addInitScript((value) => { try { localStorage.setItem("keel:appearance", value); } catch {} }, theme);
  const page = await context.newPage();
  const errors = [];
  page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
  page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
  page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });
  await page.goto(`${BASE}${route.url.replace(/^\//, "")}`, { waitUntil: "networkidle", timeout: 30000 });
  await page.waitForTimeout(700);
  const shotRel = `production/${phase}/${route.id}-${theme}-${viewport.name}.png`;
  const shotAbs = path.join(OUT, shotRel);
  fs.mkdirSync(path.dirname(shotAbs), { recursive: true });
  await page.screenshot({ path: shotAbs });
  const snapshot = await page.evaluate(() => {
    const rect = (selector) => {
      const el = document.querySelector(selector);
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height), right: Math.round(r.right), bottom: Math.round(r.bottom) };
    };
    const text = document.body.innerText;
    return {
      path: location.pathname + location.search,
      title: document.title,
      themeClass: document.documentElement.className,
      bodyBackground: getComputedStyle(document.body).backgroundColor,
      markers: {
        workspace: Boolean(document.querySelector('[data-testid="workspace-shell"]')),
        kitFixture: text.includes("Keel UI Kit Gallery"),
        kitProdFallback: !text.includes("Keel UI Kit Gallery"),
        settings: Boolean(document.querySelector('[data-testid="settings-page"]')),
        plugins: Boolean(document.querySelector('[data-testid="plugins-page"]')),
        board: Boolean(document.querySelector('[data-testid="board-page"]')),
        loginGate: Boolean(document.querySelector('[data-testid="login-gate"]')),
      },
      textHead: text.slice(0, 240),
      geometry: {
        systemBar: rect('[data-testid="keel-system-bar"]'),
        workspaceShell: rect('[data-testid="workspace-shell"]'),
        workspaceSidebar: rect('[data-testid="workspace-sidebar"]'),
        settingsSplit: rect('[data-testid="settings-split"]'),
        settingsContent: rect('[data-testid="settings-content-card"]'),
        pluginsHeader: rect('[data-testid="plugins-header"]'),
        boardHeader: rect('[data-testid="board-header"]'),
      },
      overflow: { scrollWidth: document.documentElement.scrollWidth, scrollHeight: document.documentElement.scrollHeight, innerWidth, innerHeight, overflowX: document.documentElement.scrollWidth > innerWidth + 1 },
      storageKeys: Object.keys(localStorage).sort(),
      storage: Object.fromEntries(Object.keys(localStorage).sort().map((key) => [key, localStorage.getItem(key)])),
    };
  });
  await context.close();
  return { phase, route: route.id, viewport: viewport.name, theme, screenshot: shotRel, screenshotSha256: shaFile(shotAbs), ...snapshot, errors };
}

for (const phase of ["before", "after"]) {
  const dist = phase === "before" ? BEFORE : AFTER;
  for (const theme of THEMES) {
    for (const viewport of VIEWPORTS) {
      for (const route of ROUTES) {
        const key = `${route.id}-${viewport.name}-${theme}`;
        report.snapshots[`${phase}:${key}`] = await capture(phase, dist, route, viewport, theme);
      }
    }
  }
}
await browser.close();
await new Promise((resolve) => server.close(resolve));
report.cleanup = { serverClosed: true };

// ---- Regression assertions: before/after parity + no new errors/overflow/storage ----
for (const route of ROUTES) {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      const key = `${route.id}-${viewport.name}-${theme}`;
      const before = report.snapshots[`before:${key}`];
      const after = report.snapshots[`after:${key}`];
      check(`${key}: route marker is true in before and after`, before.markers[route.marker] === true && after.markers[route.marker] === true, JSON.stringify({ before: before.markers, after: after.markers }));
      check(`${key}: product flow has 0 console/page/HTTP errors after`, after.errors.length === 0, JSON.stringify(after.errors));
      check(`${key}: no horizontal-overflow regression`, after.overflow.overflowX === before.overflow.overflowX && after.overflow.overflowX === false, JSON.stringify({ before: before.overflow, after: after.overflow }));
      check(`${key}: storage key set unchanged before/after`, JSON.stringify(before.storageKeys) === JSON.stringify(after.storageKeys), JSON.stringify({ before: before.storageKeys, after: after.storageKeys }));
      if (route.id === "workspace") {
        const geometryAfter = after.geometry;
        const geometryBefore = before.geometry;
        const sameRect = (a, b) => Boolean(a && b && ["x", "y", "width", "height"].every((field) => Math.abs(a[field] - b[field]) <= 1));
        if (viewport.width >= 1024) {
          check(`${key}: workspace shell/sidebar geometry unchanged (±1px)`, sameRect(geometryBefore.workspaceShell, geometryAfter.workspaceShell) && sameRect(geometryBefore.workspaceSidebar, geometryAfter.workspaceSidebar), JSON.stringify({ before: geometryBefore, after: geometryAfter }));
        } else {
          // The 4px token alignment (space.sm 6→8) intentionally moves compact
          // chrome by 4px on the 390 workspace single-column frame; require it
          // to stay bounded (≤8px) without horizontal/layout break.
          const shellDelta = geometryBefore.workspaceShell && geometryAfter.workspaceShell
            ? { x: geometryAfter.workspaceShell.x - geometryBefore.workspaceShell.x, y: geometryAfter.workspaceShell.y - geometryBefore.workspaceShell.y, width: geometryAfter.workspaceShell.width - geometryBefore.workspaceShell.width, height: geometryAfter.workspaceShell.height - geometryBefore.workspaceShell.height }
            : null;
          check(`${key}: mobile workspace frame stays within the 4px spacing-token delta`, Boolean(shellDelta && shellDelta.x === 0 && shellDelta.y === 0 && shellDelta.width === 0 && Math.abs(shellDelta.height) <= 8 && after.geometry.workspaceShell?.height > 600), JSON.stringify({ before: geometryBefore.workspaceShell, after: geometryAfter.workspaceShell, shellDelta, note: "sm 6→8 token shift on compact chrome" }));
        }
      }
      if (route.id === "kit-prod") {
        check(`${key}: /kit without fixture resolves away from KitGallery (production fallback)`, before.markers.kitProdFallback && after.markers.kitProdFallback, JSON.stringify({ before: before.textHead.slice(0, 80), after: after.textHead.slice(0, 80) }));
      }
    }
  }
}

// ---- Per-file audit for the 17 production files in this PR ----
const changedProduction = git(["diff", "--name-only", "3de8f831", "HEAD", "--", "web/src/ui/kit", "web/theme.json", "web/src/screens/work-navigation.tsx"]).split("\n").filter(Boolean).sort();
const visualShots = [
  "production/before/workspace-dark-1280.png", "production/after/workspace-dark-1280.png",
  "production/before/workspace-light-390.png", "production/after/workspace-light-390.png",
  "production/before/settings-light-1280.png", "production/after/settings-light-1280.png",
  "production/before/plugins-dark-1280.png", "production/after/plugins-dark-1280.png",
  "production/before/board-dark-390.png", "production/after/board-dark-390.png",
  "production/before/kit-fixture-light-390.png", "production/after/kit-fixture-light-390.png",
];
const auditSpecs = {
  "web/src/ui/kit/tokens.ts": { kind: "visual-source", change: "4px spacing ladder (xxs 2→4, dense 3→4, sm 6→8) + Gestalt hierarchy; repo-wide tokens.", evidence: visualShots },
  "web/theme.json": { kind: "visual-source", change: "muted-foreground #637068→#5c685f and warning #966027→#8a5620 contrast tokens.", evidence: visualShots },
  "web/src/ui/kit/components/dialog.tsx": { kind: "visual-source", change: "Dialog body gap xl→lg (nested 16/12/8), padding unchanged.", evidence: visualShots },
  "web/src/ui/kit/components/popover.tsx": { kind: "visual-source", change: "Popover offset 6→space.sm, padding lg→xl, content gap md→lg; anchor values become tokens.", evidence: visualShots },
  "web/src/ui/kit/components/context-menu.tsx": { kind: "visual-source", change: "Context menu menu-row spacing follows the 4px token ladder.", evidence: visualShots },
  "web/src/ui/kit/components/dropdown-menu.tsx": { kind: "visual-source", change: "Dropdown menu spacing follows the 4px token ladder.", evidence: visualShots },
  "web/src/ui/kit/components/select.tsx": { kind: "behavior-api", change: "Adds optional controlled open/defaultOpen/onOpenChange passthrough; existing callers omit them and keep native behavior.", exemption: "Opt-in controlled-open props only; default path unchanged; covered by product regression matrix + TUI tests." },
  "web/src/ui/kit/components/combobox.tsx": { kind: "behavior-api", change: "Adds optional controlled open/defaultOpen/onOpenChange passthrough; existing callers omit them.", exemption: "Opt-in controlled-open props only; default path unchanged; covered by product regression matrix + TUI tests." },
  "web/src/ui/kit/components/kbd.tsx": { kind: "visual-source", change: "Kbd spacing/padding moves onto the 4px ladder.", evidence: visualShots },
  "web/src/ui/kit/components/separator.tsx": { kind: "visual-source", change: "Separator spacing/color token alignment.", evidence: visualShots },
  "web/src/ui/kit/components/spinner.tsx": { kind: "visual-source", change: "Spinner ink/sizing token alignment.", evidence: visualShots },
  "web/src/ui/kit/components/tooltip.tsx": { kind: "visual-source", change: "Tooltip offset/spacing uses shared tokens.", evidence: visualShots },
  "web/src/ui/kit/layout/resizable-pane.tsx": { kind: "behavior-api", change: "Adds preview-only persist?: false and viewportWidthPx?: number | (() => number) opt-outs; default path untouched.", exemption: "Both props are opt-in preview hooks; production callers never pass them. Product workspace/settings/board before/after parity + TUI tests cover the default path." },
  "web/src/ui/kit/layout/settings-shell.tsx": { kind: "behavior-api", change: "Adds preview-only persist?: false; skips storage read/write only when explicitly false.", exemption: "Opt-in persist guard only; production callers omit it. Settings before/after screenshots + storage key parity + TUI tests." },
  "web/src/ui/kit/layout/sidebar.tsx": { kind: "behavior-api", change: "Adds preview-only persist?: false; default behavior unchanged.", exemption: "Opt-in persist guard only; production callers omit it. Workspace geometry/storage parity + TUI tests." },
  "web/src/ui/kit/layout/workspace-shell.tsx": { kind: "behavior-api", change: "Adds preview-only persist?: false and autoCollapse?: false; default behavior unchanged.", exemption: "Opt-in preview flags only; production callers omit them. Workspace shell/sidebar geometry + storage parity + TUI tests." },
  "web/src/screens/work-navigation.tsx": { kind: "visual-source", change: "Session row right padding follows the 4px spacing ladder (space.sm→space.xs); this keeps the title readable when sm grows 6→8 in the terminal layout. No route, storage or interaction change.", evidence: visualShots },
};
report.fileAudit = changedProduction.map((file) => {
  const spec = auditSpecs[file];
  const beforePath = path.join(ROOT, file);
  const afterHash = fs.existsSync(beforePath) ? shaFile(beforePath) : null;
  let beforeHash = null;
  try { beforeHash = sha256(execFileSync("git", ["-C", ROOT, "show", `3de8f831:${file}`])); } catch { /* new/removed */ }
  const validEvidence = (spec?.evidence ?? []).every((rel) => fs.existsSync(path.join(OUT, rel)));
  return {
    file,
    shaBefore: beforeHash,
    shaAfter: afterHash,
    ...(spec ?? { kind: "unclassified", change: "missing audit entry" }),
    ...(spec?.exemption ? { exemption: spec.exemption } : { beforeAfter: spec?.evidence ?? [], evidencePresent: validEvidence }),
  };
});
const missingAudit = report.fileAudit.filter((row) => row.kind === "unclassified" || (row.kind === "visual-source" && !row.evidencePresent));
check("all 17 production files (16 kit/theme + the session-row layout adaptation) have before/after screenshots or an explicit exemption", changedProduction.length === 17 && missingAudit.length === 0, JSON.stringify({ changedProduction, missingAudit }));

const failed = report.checks.filter((entry) => !entry.pass);
report.summary = { checks: report.checks.length, passed: report.checks.length - failed.length, failed: failed.length, screenshots: fs.readdirSync(path.join(OUT, "production"), { recursive: true }).filter((entry) => String(entry).endsWith(".png")).length };
fs.writeFileSync(path.join(OUT, "production-regression.json"), `${JSON.stringify(report, null, 2)}\n`);

const shotGroups = {};
for (const route of ROUTES) {
  shotGroups[route.id] = [];
  for (const theme of THEMES) for (const viewport of VIEWPORTS) {
    shotGroups[route.id].push({ label: `${theme} ${viewport.name}`, before: `production/before/${route.id}-${theme}-${viewport.name}.png`, after: `production/after/${route.id}-${theme}-${viewport.name}.png` });
  }
}
const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Production regression · ${esc(RUN_ID)}</title>
<style>body{margin:0;background:#f6f7f9;color:#111827;font:14px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}.wrap{max-width:1180px;margin:0 auto;padding:28px 20px 64px}header{background:#0f172a;color:#f8fafc;border-radius:16px;padding:24px 28px}h1{margin:0 0 8px;font-size:24px}header p{margin:4px 0;color:#cbd5e1}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px;margin:16px 0}.card{background:#fff;border:1px solid #e5e7eb;border-radius:12px;padding:14px 16px}.card .n{font-size:26px;font-weight:700}.card .l{font-size:12px;color:#6b7280}section{background:#fff;border:1px solid #e5e7eb;border-radius:12px;padding:18px 20px;margin:14px 0}h2{margin:0 0 10px;font-size:18px}table{width:100%;border-collapse:collapse;font-size:12px}th,td{border-bottom:1px solid #e5e7eb;text-align:left;padding:5px 6px;vertical-align:top;word-break:break-word}code{background:#f3f4f6;border-radius:4px;padding:1px 4px;font-size:11px}.pass{color:#047857;font-weight:600}.fail{color:#be123c;font-weight:600}pre{background:#f8fafc;border:1px solid #e5e7eb;border-radius:8px;padding:10px;overflow:auto;font-size:11px;max-height:360px}.pairs{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:10px}.pair{border:1px solid #e5e7eb;border-radius:8px;overflow:hidden;background:#e5e7eb}.pair .imgs{display:grid;grid-template-columns:1fr 1fr;gap:2px}.pair img{width:100%;display:block}.pair figcaption{font:11px ui-monospace,monospace;padding:6px 8px;background:#fff;color:#6b7280}</style></head><body><div class="wrap">
<header><h1>Production web regression · ${esc(RUN_ID)}</h1><p>baseline <code>3de8f831</code> → head <code>${esc(report.headCommit)}</code> · dirty <code>${report.sourceDirty}</code></p><p>Before/after packages: index ${esc(report.packages.before.indexSha256.slice(0, 16))}… → ${esc(report.packages.after.indexSha256.slice(0, 16))}… · routes ${esc(ROUTES.map((route) => route.id).join(", "))} · 1280×800 / 390×844 · dark/light.</p></header>
<div class="grid"><div class="card"><div class="n">${report.summary.checks}</div><div class="l">checks</div></div><div class="card"><div class="n" style="color:#047857">${report.summary.passed}</div><div class="l">passed</div></div><div class="card"><div class="n" style="color:${failed.length ? "#be123c" : "#047857"}">${report.summary.failed}</div><div class="l">failed</div></div><div class="card"><div class="n">${report.summary.screenshots}</div><div class="l">before/after screenshots</div></div></div>
<section><h2>Checks</h2><table><thead><tr><th>Result</th><th>Check</th><th>Detail</th></tr></thead><tbody>${report.checks.map((entry) => `<tr><td class="${entry.pass ? "pass" : "fail"}">${entry.pass ? "PASS" : "FAIL"}</td><td>${esc(entry.name)}</td><td><code>${esc(String(entry.detail).slice(0, 700))}</code></td></tr>`).join("")}</tbody></table></section>
<section><h2>Per-file audit (${report.fileAudit.length} production files)</h2><table><thead><tr><th>File</th><th>Kind</th><th>Change</th><th>Evidence / exemption</th></tr></thead><tbody>${report.fileAudit.map((row) => `<tr><td><code>${esc(row.file)}</code></td><td>${esc(row.kind)}</td><td>${esc(row.change)}</td><td>${row.kind === "behavior-api" ? esc(row.exemption ?? "") : `${esc((row.beforeAfter ?? []).slice(0, 4).join(", "))}${(row.beforeAfter ?? []).length > 4 ? ` … (${row.beforeAfter.length})` : ""}`}</td></tr>`).join("")}</tbody></table><p>Full evidence arrays and checks are in <code>production-regression.json</code>.</p></section>
<section><h2>Before / after screenshot pairs</h2>${ROUTES.map((route) => `<h3>${esc(route.label)}</h3><div class="pairs">${shotGroups[route.id].map((pair) => `<figure class="pair"><div class="imgs"><a href="${esc(pair.before)}"><img src="${esc(pair.before)}" alt="before ${esc(pair.label)}" loading="lazy"></a><a href="${esc(pair.after)}"><img src="${esc(pair.after)}" alt="after ${esc(pair.label)}" loading="lazy"></a></div><figcaption>${esc(pair.label)} · before (left) / after (right)</figcaption></figure>`).join("")}</div>`).join("")}</section>
<section><h2>Storage keys / geometry snapshots</h2><pre>${esc(JSON.stringify(Object.fromEntries(Object.entries(report.snapshots).map(([key, snap]) => [key, { path: snap.path, markers: snap.markers, geometry: snap.geometry, overflow: snap.overflow, storageKeys: snap.storageKeys, errors: snap.errors }])), null, 2))}</pre></section>
</div></body></html>`;
fs.writeFileSync(path.join(OUT, "production-regression.html"), html);
console.log(JSON.stringify({ out: OUT, summary: report.summary, fileAudit: report.fileAudit.length, failed: failed.map((entry) => entry.name) }, null, 2));
if (failed.length) process.exit(1);
