#!/usr/bin/env node
// Evidence capture for keel-sg-v2.13.0-bump / jixoai/keel#746.
//
// Lightweight pin/contract evidence (the sg-v2.13.0 delta is a header-level
// navigation change on Windows and a NavPage back contract; no product screen
// layout/density changed, so the full 188-check PreviewPanel/canvas matrix of
// the sg-v2.12.0 bump is not recaptured):
//   A. Pin facts: submodule HEAD = 379cf1c6… (sg-v2.13.0), annotated tag
//      6562936b…, SG_VERSION 2.13.0, nsh.json 2.13.0, delta 6 commits / 38
//      files +1179/−302 vs sg-v2.12.0, theme/ and lint script diffs empty,
//      src/sg/index.ts diff empty (no new export).
//   B. Keel source audit: no Keel code consumes the narrowed
//      `nativeToolbarBrandShown`/`toolbarControlInset`/`ShellMode` union,
//      renders `native-nav-strip`, passes a shell `onBack`, or renders a
//      product `NavPage`.
//   C. Packaged ComponentsPreview (`web/preview-app.tsx`, nsh package --target
//      web): `?entry=NavStack` and `?entry=NavPage` at 1280×800 and 390×844
//      dark/light load the pinned sg surface with no page error and no
//      missing renderer; the PreviewPanel bay stays bounded. Screenshots
//      recorded.
//
// Usage:
//   cd web && PATH="$HOME/.cargo/bin:$PATH" nsh package --target web preview-app.tsx -o /tmp/keel-preview-v213
//   PLAYWRIGHT_CORE=... CHROME_PATH=... node \
//     openspec/changes/keel-sg-v2.13.0-bump/evidence/capture.mjs \
//     --dist /tmp/keel-preview-v213/Keel --run-id 20261231-sg-v2.13.0
//
// Outputs under evidence/<run-id>/: report.json, report.html, screenshots/.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../../../..");
const SG = path.join(ROOT, "third_party/nsh-solid-glass");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const DIST = path.resolve(arg("dist", "/tmp/keel-preview-v213/Keel"));
const RUN_ID = arg("run-id", `run-${new Date().toISOString().replace(/[-:.TZ]/g, "").slice(0, 14)}`);
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
if (!fs.existsSync(path.join(DIST, "index.html"))) throw new Error(`missing packaged index.html: ${DIST}`);
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const loadPlaywright = () => {
  const require = createRequire(import.meta.url);
  for (const candidate of [process.env.PLAYWRIGHT_CORE, "playwright-core"].filter(Boolean)) {
    try { return require(candidate); } catch { /* next resolver */ }
  }
  throw new Error("playwright-core not found; set PLAYWRIGHT_CORE to a playwright-core module path");
};
const { chromium } = loadPlaywright();
const CHROME = process.env.CHROME_PATH || "chromium";

const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const git = (cwd, cmdArgs) => execFileSync("git", ["-C", cwd, ...cmdArgs], { encoding: "utf8" }).trim();
const gitHead = git(ROOT, ["rev-parse", "HEAD"]);
const gitStatus = git(ROOT, ["status", "--porcelain"]).split("\n").filter(Boolean).filter((line) => !line.includes("openspec/changes/keel-sg-v2.13.0-bump/evidence/"));
const checks = [];
const check = (name, ok, detail) => { checks.push({ name, ok: Boolean(ok), detail }); };
const errors = [];

// ---- A. pin facts -------------------------------------------------------
const sgHead = git(SG, ["rev-parse", "HEAD"]);
const sgTagObject = (() => { try { return git(SG, ["rev-parse", "sg-v2.13.0"]); } catch { return null; } })();
const sgTagType = (() => { try { return git(SG, ["cat-file", "-t", sgTagObject]); } catch { return null; } })();
const sgVersionSource = fs.readFileSync(path.join(SG, "src/sg/version.ts"), "utf8");
const sgVersion = /SG_VERSION = "([^"]+)"/.exec(sgVersionSource)?.[1] ?? null;
const sgNshVersion = JSON.parse(fs.readFileSync(path.join(SG, "nsh.json"), "utf8")).version ?? null;
const deltaRange = "sg-v2.12.0..sg-v2.13.0";
const deltaFiles = (() => {
  try { return git(SG, ["diff", "--name-only", deltaRange]).split("\n").filter(Boolean).length; } catch { return null; }
})();
const deltaShort = (() => {
  try { return git(SG, ["diff", "--shortstat", deltaRange]); } catch { return null; }
})();
const deltaCommits = (() => {
  try { return Number(git(SG, ["rev-list", "--count", deltaRange])); } catch { return null; }
})();
const diffEmpty = (paths) => {
  try { return git(SG, ["diff", "--name-only", deltaRange, "--", ...paths]).trim() === ""; } catch { return null; }
};
check("pin: submodule HEAD is 379cf1c6b3700feaf0e67f97bdcc862da8176c7c", sgHead === "379cf1c6b3700feaf0e67f97bdcc862da8176c7c", { sgHead });
check("pin: annotated tag object 6562936b...", sgTagObject === "6562936b78a30e7f54a09f206c00d97670addba9" && sgTagType === "tag", { sgTagObject, sgTagType });
check("pin: SG_VERSION 2.13.0", sgVersion === "2.13.0", { sgVersion });
check("pin: nsh.json version 2.13.0", sgNshVersion === "2.13.0", { sgNshVersion });
check("pin: delta 6 commits / 38 files +1179/−302", deltaCommits === 6 && deltaFiles === 38 && /38 files changed, 1179 insertions\(\+\), 302 deletions\(-\)/.test(deltaShort ?? ""), { deltaCommits, deltaFiles, deltaShort });
check("pin: theme/ diff empty", diffEmpty(["theme"]) === true, { empty: diffEmpty(["theme"]) });
check("pin: scripts/lint-solid-glass.mjs diff empty", diffEmpty(["scripts/lint-solid-glass.mjs"]) === true, { empty: diffEmpty(["scripts/lint-solid-glass.mjs"]) });
check("pin: src/sg/index.ts diff empty (no new export)", diffEmpty(["src/sg/index.ts"]) === true, { empty: diffEmpty(["src/sg/index.ts"]) });

// ---- B. Keel source audit ----------------------------------------------
const productFiles = [];
const walk = (dir) => {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === "node_modules" || entry.name === ".nsh") continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(full);
    else if (/\.(ts|tsx|mjs)$/.test(entry.name)) productFiles.push(full);
  }
};
walk(path.join(ROOT, "web/src"));
walk(path.join(ROOT, "web/kit"));
const grepHits = (pattern, exclude = () => false) =>
  productFiles.filter((file) => !exclude(file)).flatMap((file) => {
    const lines = fs.readFileSync(file, "utf8").split("\n");
    return lines.map((line, i) => ({ file: path.relative(ROOT, file), line: i + 1, text: line.trim() })).filter((row) => pattern.test(row.text));
  });
const codeOnly = (file) => file.endsWith(".test.tsx") || file.endsWith(".test.ts") || file.endsWith(".harness.tsx");
check("keel: no product code calls nativeToolbarBrandShown / toolbarControlInset / ShellMode",
  grepHits(/\b(nativeToolbarBrandShown|toolbarControlInset|ShellMode)\b/, codeOnly).length === 0,
  { hits: grepHits(/\b(nativeToolbarBrandShown|toolbarControlInset|ShellMode)\b/, codeOnly) });
check("keel: no product code renders native-nav-strip", grepHits(/native-nav-strip/, codeOnly).length === 0, { hits: grepHits(/native-nav-strip/, codeOnly) });
const appSource = fs.readFileSync(path.join(ROOT, "web/App.tsx"), "utf8");
check("keel: NativeShell passes no onBack", !/<NativeShell[\s\S]*?<\/NativeShell>/.test(appSource) || !/\bonBack=/.test(/<NativeShell[\s\S]*?<\/NativeShell>/.exec(appSource)?.[0] ?? ""), {});
const productNavPage = grepHits(/<NavPage\b/, (file) => codeOnly(file) || file.endsWith("kit-manifest.tsx") || file.endsWith("harness-p0.tsx"));
check("keel: no product NavPage call site", productNavPage.length === 0, { hits: productNavPage });

// ---- C. packaged ComponentsPreview smoke ---------------------------------
const MIME = { ".html": "text/html; charset=utf-8", ".js": "application/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".png": "image/png", ".svg": "image/svg+xml" };
const server = createServer((req, res) => {
  try {
    const u = new URL(req.url, "http://local");
    let name = decodeURIComponent(u.pathname);
    if (name === "/") name = "/index.html";
    let file = path.join(DIST, name);
    if (!fs.existsSync(file) || !file.startsWith(DIST + path.sep)) file = path.join(DIST, "index.html");
    res.setHeader("Content-Type", MIME[path.extname(file)] ?? "application/octet-stream");
    res.end(fs.readFileSync(file));
  } catch {
    res.statusCode = 404;
    res.end();
  }
});
await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
const port = server.address().port;
const browser = await chromium.launch({ executablePath: CHROME, headless: true });

const previewResults = [];
for (const entry of ["NavStack", "NavPage"]) {
  for (const [w, h] of [[1280, 800], [390, 844]]) {
    for (const theme of ["dark", "light"]) {
      const key = `${entry}/${w}/${theme}`;
      const page = await browser.newPage({ viewport: { width: w, height: h } });
      page.on("pageerror", (e) => errors.push(`pageerror ${key}: ${e.message}`));
      page.on("console", (m) => { if (m.type() === "error") errors.push(`console ${key}: ${m.text()}`); });
      await page.goto(`http://127.0.0.1:${port}/?entry=${entry}&theme=${theme}`, { waitUntil: "load" });
      await page.waitForTimeout(1800);
      const d = await page.evaluate(() => {
        const q = (s) => document.querySelector(s);
        const bay = q('[data-testid="preview-panel-bay"]');
        const r = bay?.getBoundingClientRect();
        return {
          panel: !!q('[data-testid="preview-panel"]'),
          bay: !!bay,
          bayHeight: r ? Math.round(r.height) : null,
          missing: !!q('[data-testid="preview-page-missing"]'),
          text: document.body.innerText.slice(0, 200),
        };
      });
      check(`${key}: PreviewPanel renders the pinned specimen`, d.panel && d.bay && !d.missing && (d.bayHeight ?? 0) >= 170 && (d.bayHeight ?? 0) <= 420, d);
      await page.screenshot({ path: path.join(SHOTS, `${entry}-${w}-${theme}.png`) });
      previewResults.push({ entry, width: w, height: h, theme, ...d });
      await page.close();
    }
  }
}

await browser.close();
await new Promise((resolve) => server.close(resolve));

const failed = checks.filter((c) => !c.ok);
const report = {
  change: "keel-sg-v2.13.0-bump",
  issue: "jixoai/keel#746",
  runId: RUN_ID,
  generatedAt: new Date().toISOString(),
  sourceCommit: gitHead,
  sourceDirty: gitStatus,
  dist: { path: DIST, indexSha256: shaFile(path.join(DIST, "index.html")) },
  sgPin: sgHead,
  checks,
  summary: { total: checks.length, passed: checks.length - failed.length, failed: failed.length, errors },
  previewResults,
  cleanup: { serverClosed: true, browserClosed: true },
};
fs.writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2));
const escapeHtml = (value) => String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", "\"": "&quot;" }[ch]));
const rows = checks.map((c) => `<tr class="${c.ok ? "pass" : "fail"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${escapeHtml(c.name)}</td><td><code>${escapeHtml(JSON.stringify(c.detail))}</code></td></tr>`).join("\n");
const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>sg-v2.13.0 bump — #746 evidence</title>
<style>body{font:14px/1.5 system-ui;margin:24px;max-width:1280px}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ccc;padding:4px 8px;text-align:left;vertical-align:top}tr.pass td:first-child{color:#0a7;font-weight:700}tr.fail td:first-child{color:#c33;font-weight:700}code{font:12px ui-monospace;word-break:break-word}.shots{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:12px}.shots figure{margin:0}.shots img{width:100%;border:1px solid #ccc}</style></head><body>
<header><h1>sg-v2.13.0 bump — NativeShell Windows left sidebar + NavPage back contract (#746)</h1>
<p>commit <code>${escapeHtml(gitHead)}</code> · dirty <code>${escapeHtml(JSON.stringify(gitStatus))}</code> · dist index sha256 <code>${report.dist.indexSha256.slice(0, 16)}…</code> · sg pin <code>${escapeHtml(report.sgPin ?? "")}</code></p>
<p><b>${report.summary.passed}/${report.summary.total} checks passed, ${report.summary.failed} failed, ${errors.length} page errors.</b></p></header>
<table><thead><tr><th>Result</th><th>Check</th><th>Detail</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Screenshots</h2><div class="shots">${fs.readdirSync(SHOTS).sort().map((f) => `<figure><img src="screenshots/${encodeURIComponent(f)}" alt="${escapeHtml(f)}"><figcaption>${escapeHtml(f)}</figcaption></figure>`).join("")}</div>
</body></html>`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({ runId: RUN_ID, out: path.relative(ROOT, OUT), summary: report.summary, failed: failed.map((c) => c.name) }, null, 2));
process.exitCode = failed.length ? 1 : 0;
