#!/usr/bin/env node
// Evidence capture for keel-sg-v2.12.0-bump / jixoai/keel#737.
//
// Proves, on the packaged web build of `web/preview-app.tsx` (nsh package
// --target web), with Playwright DOM measurements and screenshots:
//   A. Default PreviewPanel review: for ?entry=BoardPage / SettingsScreen /
//      Conversation at 1280x800 and 390x844, dark and light — the sg-v2.12.0
//      bounded bay (preview-panel-bay/bay-scroll) is inside the panel, caps at
//      420 pt (floors at 170 pt), scrolls when its content overflows, and the
//      host's outer preview-panel-scroll still scrolls the panel + metadata.
//   B. Canvas modal containment: for ?mode=canvas&overlay=Dialog|AlertDialog|Sheet:open
//      at 1280x800 and 390x844, dark and light — every [role=dialog]/[role=alertdialog]
//      is a descendant of its canvas card's stage (inCard=true), NOT inside
//      `.nsh-modal` (insideModal=false), and inViewport=true; no `.nsh-modal`
//      hosts a dialog.
//   C. Canvas card body scroll: for ?mode=canvas&entry=BoardPage|Conversation|SettingsScreen,
//      the card wrapper `canvas-card-body-*` is a bounded overflow-auto scroll
//      and tall page content is scrollable inside it.
//   D. Canonical World player layer specimens (--world-dist): the real contained
//      Dialog / AlertDialog / Sheet cards in the 220 pt `layer-specimen-*-stage`
//      are not clipped (role and panel bottoms stay inside the stage), and no
//      `.nsh-modal` mounts.
//   E. Canonical Presentation World (--canonical-dist): `?mode=canvas&overlay=Dialog|AlertDialog|Sheet:open`
//      opens the real modal on the native window layer (`.nsh-modal` holds the
//      role dialog/alertdialog, no `canvas-overlay-stage-*` in the DOM).
//
// Usage:
//   cd web && PATH="$HOME/.cargo/bin:$!" nsh package --target web preview-app.tsx -o /tmp/keel-preview-v212
//   CHROME_PATH=... PLAYWRIGHT_CORE=/path/to/playwright-core node \
//     openspec/changes/keel-sg-v2.12.0-bump/evidence/capture.mjs \
//     --dist /tmp/keel-preview-v212/Keel --run-id 20261230-sg-v2.12.0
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
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const DIST = path.resolve(arg("dist", "/tmp/keel-preview-v212/Keel"));
const WORLD_DIST = arg("world-dist", "");
const CANONICAL_DIST = arg("canonical-dist", "");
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
const git = (cmdArgs) => execFileSync("git", ["-C", ROOT, ...cmdArgs], { encoding: "utf8" }).trim();
const gitHead = git(["rev-parse", "HEAD"]);
// The evidence output dir is tracked from the previous run (capture rewrites
// it); exclude that one directory so a clean capture records no dirty tracked
// source. Every other tracked modification stays in the report.
const gitStatus = git(["status", "--porcelain"]).split("\n").filter(Boolean).filter((line) => !line.includes("openspec/changes/keel-sg-v2.12.0-bump/evidence/"));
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
/** Serve another packaged app root (world player / canonical five-player page)
 * on its own ephemeral loopback port; closed before the report is written. */
const serveRoot = (root) => new Promise((resolve, reject) => {
  const srv = createServer((req, res) => {
    try {
      const u = new URL(req.url, "http://local");
      let name = decodeURIComponent(u.pathname);
      if (name === "/") name = "/index.html";
      let file = path.join(root, name);
      if (!fs.existsSync(file) || !file.startsWith(root + path.sep)) file = path.join(root, "index.html");
      res.setHeader("Content-Type", MIME[path.extname(file)] ?? "application/octet-stream");
      res.end(fs.readFileSync(file));
    } catch {
      res.statusCode = 404;
      res.end();
    }
  });
  srv.once("error", reject);
  srv.listen(0, "127.0.0.1", () => resolve({ server: srv, port: srv.address().port }));
});
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const checks = [];
const check = (name, ok, detail) => { checks.push({ name, ok: Boolean(ok), detail }); };
const errors = [];

/** The full canvas world in the packaged preview host hits nsh's reactive-update
 * limit only when ALL eight groups mount together (a pre-existing base behavior:
 * the base package errors the same way). The canvas modal contract is a
 * component-section contract, so B/E scope the canvas to `section=components`
 * (the Dialog/AlertDialog/Sheet cards live there) — no page error, same card. */
async function openPage(url, width, height) {
  const page = await browser.newPage({ viewport: { width, height } });
  page.on("pageerror", (e) => errors.push(`pageerror ${url}: ${e.message}`));
  page.on("console", (m) => { if (m.type() === "error") errors.push(`console ${url}: ${m.text()}`); });
  await page.goto(`http://127.0.0.1:${port}${url}`, { waitUntil: "load" });
  await page.waitForTimeout(1800);
  return page;
}

const VIEWPORTS = [[1280, 800], [390, 844]];
const THEMES = ["dark", "light"];
const ENTRIES = ["BoardPage", "SettingsScreen", "Conversation"];

// ---- A. default PreviewPanel bay + outer scroll -------------------------
const panelResults = [];
for (const entry of ENTRIES) {
  for (const [w, h] of VIEWPORTS) {
    for (const theme of THEMES) {
      const page = await openPage(`/?entry=${entry}&theme=${theme}`, w, h);
      const key = `${entry}/${w}/${theme}`;
      const m = await page.evaluate(() => {
        const q = (s) => document.querySelector(s);
        const r = (el) => el ? el.getBoundingClientRect().toJSON() : null;
        const bay = q('[data-testid="preview-panel-bay"]');
        const bayS = q('[data-testid="preview-panel-bay-scroll"]');
        const panel = q('[data-testid="preview-panel"]');
        const ps = q('[data-testid="preview-panel-scroll"]');
        return {
          bayRect: r(bay), bayScrollRect: r(bayS), panelRect: r(panel), psRect: r(ps),
          bayScrollHeight: bayS?.scrollHeight ?? 0, bayClientHeight: bayS?.clientHeight ?? 0,
          psScrollHeight: ps?.scrollHeight ?? 0, psClientHeight: ps?.clientHeight ?? 0,
          bayOverflow: bayS ? getComputedStyle(bayS).overflowY : null,
          hasBayScroll: !!bayS,
        };
      });
      const bay = m.bayRect;
      check(`${key}: bay bounded 170..420`, bay && bay.height >= 170 && bay.height <= 420, { height: bay?.height });
      check(`${key}: bay inside panel`, bay && m.panelRect && bay.top >= m.panelRect.top - 1 && bay.bottom <= m.panelRect.bottom + 1, { bay, panel: m.panelRect });
      // Tall hosts must actually overflow the bay viewport; SettingsScreen is the
      // natural-height control (170..420, no inner overflow expected). Never a
      // `scrollHeight >= clientHeight` tautology.
      if (entry === "SettingsScreen") {
        check(`${key}: natural bay does not overflow`, m.bayScrollHeight === m.bayClientHeight && bay && bay.height >= 170 && bay.height <= 420, { bayScrollHeight: m.bayScrollHeight, bayClientHeight: m.bayClientHeight, height: bay?.height });
      } else {
        check(`${key}: tall bay overflows its scroll viewport`, m.bayScrollHeight > m.bayClientHeight + 1, { bayScrollHeight: m.bayScrollHeight, bayClientHeight: m.bayClientHeight });
      }
      // Tall entries: bay content overflows its viewport; wheel scroll moves scrollTop.
      const bayBox = await page.evaluate(() => { const el = document.querySelector('[data-testid="preview-panel-bay-scroll"]'); if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + Math.min(40, r.height / 2), scrollH: el.scrollHeight, clientH: el.clientHeight }; });
      let bayScrolled = null;
      if (bayBox && bayBox.scrollH > bayBox.clientH + 1) {
        const before = await page.evaluate(() => document.querySelector('[data-testid="preview-panel-bay-scroll"]').scrollTop);
        await page.mouse.move(bayBox.x, bayBox.y);
        await page.mouse.wheel(0, 300);
        await page.waitForTimeout(350);
        const after = await page.evaluate(() => document.querySelector('[data-testid="preview-panel-bay-scroll"]').scrollTop);
        bayScrolled = after > before;
        check(`${key}: bay wheel scroll moves tall content`, bayScrolled, { before, after });
      }
      check(`${key}: outer preview-panel-scroll overflows`, m.psScrollHeight > m.psClientHeight + 1, { psScrollHeight: m.psScrollHeight, psClientHeight: m.psClientHeight });
      // Outer wheel: over the metadata below the bay (scroll outer). At 390, if the
      // panel header is reachable, scroll there; use the panel's own centre when possible.
      const psBefore = await page.evaluate(() => document.querySelector('[data-testid="preview-panel-scroll"]').scrollTop);
      await page.evaluate(() => document.querySelector('[data-testid="preview-panel-scroll"]').scrollBy({ top: 240 }));
      await page.waitForTimeout(250);
      const psAfter = await page.evaluate(() => document.querySelector('[data-testid="preview-panel-scroll"]').scrollTop);
      check(`${key}: outer scroll moves panel (programmatic scrollBy)`, psAfter > psBefore, { psBefore, psAfter });
      await page.screenshot({ path: path.join(SHOTS, `panel-${entry}-${w}-${theme}.png`) });
      panelResults.push({ entry, width: w, height: h, theme, bayHeight: bay?.height, bayScrollHeight: m.bayScrollHeight, bayClientHeight: m.bayClientHeight, bayScrolled, psScrollHeight: m.psScrollHeight, psClientHeight: m.psClientHeight, psAfter });
      await page.close();
    }
  }
}

// ---- B. canvas modal containment ----------------------------------------
const canvasOverlayResults = [];
for (const overlay of ["Dialog", "AlertDialog", "Sheet"]) {
  for (const [w, h] of VIEWPORTS) {
    for (const theme of THEMES) {
      const page = await openPage(`/?mode=canvas&section=components&overlay=${overlay}:open&theme=${theme}`, w, h);
      const key = `${overlay}/${w}/${theme}`;
      await page.waitForTimeout(800);
      const d = await page.evaluate((overlay) => {
        const stage = document.querySelector(`[data-testid="canvas-overlay-stage-${overlay}"]`);
        const sr = stage?.getBoundingClientRect().toJSON();
        const modal = document.querySelector(".nsh-modal");
        const list = [...document.querySelectorAll('[role="dialog"],[role="alertdialog"]')].map((el) => {
          const r = el.getBoundingClientRect();
          const chain = [];
          let p = el;
          while (p && chain.length < 10) { chain.push(p.getAttribute("data-testid") || p.className || p.tagName); p = p.parentElement; }
          return { role: el.getAttribute("role"), name: el.getAttribute("aria-label"), rect: { x: r.x, y: r.y, width: r.width, height: r.height }, chain, inStage: !!sr && r.left >= sr.left - 1 && r.right <= sr.right + 1 && r.top >= sr.top - 1 && r.bottom <= sr.bottom + 1, insideModal: !!modal && modal.contains(el) };
        });
        return { stage: sr, list };
      }, overlay);
      check(`${key}: exactly one contained dialog role`, d.list.length === 1, { count: d.list.length, roles: d.list.map((x) => x.role) });
      for (const item of d.list) {
        check(`${key}: dialog inside canvas stage (inCard/inStage)`, item.inStage, { rect: item.rect, inStage: item.inStage, chain: item.chain.slice(0, 4) });
        check(`${key}: dialog not in window .nsh-modal layer`, item.insideModal === false, { insideModal: item.insideModal });
        check(`${key}: dialog role matches overlay`, item.role === (overlay === "AlertDialog" ? "alertdialog" : "dialog"), { role: item.role });
        const view = await page.evaluate(() => document.querySelector('[data-testid="canvas-viewport"]')?.getBoundingClientRect().toJSON());
        const inViewport = view && item.rect.x >= view.left - 1 && item.rect.x + item.rect.width <= view.right + 1 && item.rect.y >= view.top - 1 && item.rect.y + item.rect.height <= view.bottom + 1;
        check(`${key}: dialog inside canvas viewport`, inViewport, { rect: item.rect, view });
      }
      await page.screenshot({ path: path.join(SHOTS, `canvas-${overlay}-${w}-${theme}.png`) });
      canvasOverlayResults.push({ overlay, width: w, height: h, theme, dialogs: d.list.map((x) => ({ role: x.role, inStage: x.inStage, insideModal: x.insideModal, rect: x.rect })) });
      await page.close();
    }
  }
}

// ---- C. canvas card body scroll -----------------------------------------
const canvasCardResults = [];
for (const entry of ENTRIES) {
  for (const [w, h] of VIEWPORTS) {
    const page = await openPage(`/?mode=canvas&entry=${entry}&theme=dark`, w, h);
    await page.waitForTimeout(1200);
    const d = await page.evaluate((entry) => {
      const body = document.querySelector(`[data-testid="canvas-card-body-${entry}"]`);
      if (!body) return null;
      const before = body.scrollTop;
      body.scrollBy({ top: 300 });
      return { scrollHeight: body.scrollHeight, clientHeight: body.clientHeight, overflow: getComputedStyle(body).overflowY, before, after: body.scrollTop };
    }, entry);
    check(`card/${entry}/${w}: card body is a bounded scroll`,!!d && d.overflow === "auto", d);
    if (d && d.scrollHeight > d.clientHeight + 1) {
      check(`card/${entry}/${w}: tall card body scrolls`, d.after > d.before, d);
      await page.screenshot({ path: path.join(SHOTS, `card-${entry}-${w}.png`) });
    }
    canvasCardResults.push({ entry, width: w, ...d });
    await page.close();
  }
}

// ---- D. canonical World player layer specimen containment ---------------
const worldLayerResults = [];
let worldServer = null;
if (WORLD_DIST && fs.existsSync(path.join(WORLD_DIST, "index.html"))) {
  const served = await serveRoot(WORLD_DIST);
  worldServer = served.server;
  for (const [w, h] of [[1280, 800], [390, 844]]) {
    const page = await browser.newPage({ viewport: { width: w, height: h } });
    page.on("pageerror", (e) => errors.push(`pageerror world/${w}: ${e.message}`));
    page.on("console", (m) => { if (m.type() === "error") errors.push(`console world/${w}: ${m.text()}`); });
    await page.goto(`http://127.0.0.1:${served.port}/`, { waitUntil: "load" });
    await page.waitForTimeout(2500);
    const d = await page.evaluate(() => {
      const r = (el) => el ? el.getBoundingClientRect().toJSON() : null;
      const read = (name) => {
        const stage = document.querySelector(`[data-testid="layer-specimen-${name}-stage"]`);
        const role = document.querySelector(`[data-testid="layer-specimen-${name}"]`);
        const panel = document.querySelector(`[data-testid="layer-specimen-${name}-panel"]`);
        const sr = r(stage), rr = r(role), pr = r(panel);
        return {
          stage: sr, role: rr, panel: pr,
          stageHeight: stage ? getComputedStyle(stage).height : null,
          roleInside: !!(sr && rr && rr.top >= sr.top - 1 && rr.bottom <= sr.bottom + 1 && rr.left >= sr.left - 1 && rr.right <= sr.right + 1),
          panelInside: !!(sr && pr && pr.top >= sr.top - 1 && pr.bottom <= sr.bottom + 1 && pr.left >= sr.left - 1 && pr.right <= sr.right + 1),
        };
      };
      return {
        dialog: read("dialog"),
        alert: read("alert"),
        sheet: read("sheet"),
        modalCount: document.querySelectorAll(".nsh-modal").length,
      };
    });
    for (const [name, title] of [["dialog", "对话框"], ["alert", "删除这个会话？"], ["sheet", "筛选"]]) {
      const m = d[name];
      check(`world/${name}/${w}: layer stage 220 pt`, m.stage && m.stageHeight === "220px" && Math.round(m.stage.height) === 220, { stage: m.stage, stageHeight: m.stageHeight });
      check(`world/${name}/${w}: role node inside stage (not clipped)`, m.roleInside, { role: m.role, stage: m.stage });
      check(`world/${name}/${w}: real panel inside stage (footer not clipped)`, m.panelInside, { panel: m.panel, stage: m.stage });
      const a11yName = await page.evaluate((name) => document.querySelector(`[data-testid="layer-specimen-${name}"]`)?.getAttribute("aria-label") ?? null, name);
      check(`world/${name}/${w}: role accessible name`, a11yName === title, { a11yName, title });
    }
    check(`world/${w}: no .nsh-modal window layer mounts`, d.modalCount === 0, { modalCount: d.modalCount });
    await page.screenshot({ path: path.join(SHOTS, `world-layer-${w}.png`) });
    worldLayerResults.push({ width: w, ...d });
    await page.close();
  }
  await new Promise((resolve) => worldServer.close(resolve));
  worldServer = null;
}

// ---- E. canonical Presentation World keeps the native window layer ------
const presentationWindowResults = [];
let canonicalServer = null;
if (CANONICAL_DIST && fs.existsSync(path.join(CANONICAL_DIST, "index.html"))) {
  const served = await serveRoot(CANONICAL_DIST);
  canonicalServer = served.server;
  for (const overlay of ["Dialog", "AlertDialog", "Sheet"]) {
    for (const [w, h] of [[1280, 800], [390, 844]]) {
      const key = `${overlay}/${w}`;
      const page = await browser.newPage({ viewport: { width: w, height: h } });
      page.on("pageerror", (e) => errors.push(`pageerror presentation/${key}: ${e.message}`));
      page.on("console", (m) => { if (m.type() === "error") errors.push(`console presentation/${key}: ${m.text()}`); });
      await page.goto(`http://127.0.0.1:${served.port}/?mode=canvas&section=components&theme=dark&overlay=${overlay}:open`, { waitUntil: "load" });
      await page.waitForTimeout(2600);
      const d = await page.evaluate((overlay) => {
        const modal = document.querySelector(".nsh-modal");
        // The native nsh window layer puts role=dialog/alertdialog ON the
        // `.nsh-modal` element itself (not a descendant), so include it.
        const modalNodes = [
          ...(modal && modal.matches('[role="dialog"],[role="alertdialog"]') ? [modal] : []),
          ...(modal?.querySelectorAll('[role="dialog"],[role="alertdialog"]') ?? []),
        ];
        const roles = modalNodes.map((el) => ({ role: el.getAttribute("role"), name: el.getAttribute("aria-label") }));
        return {
          presLayerOpen: Boolean(document.querySelector("#presentation-layer")?.open),
          presTitle: document.querySelector('[data-testid="presentation-title"]')?.textContent?.trim() ?? null,
          modal: Boolean(modal),
          modalRoles: roles,
          overlayStages: document.querySelectorAll('[data-testid^="canvas-overlay-stage-"]').length,
          expectedRole: overlay === "AlertDialog" ? "alertdialog" : "dialog",
        };
      }, overlay);
      check(`${key}: Presentation World layer open`, d.presLayerOpen && d.presTitle === overlay, { presLayerOpen: d.presLayerOpen, presTitle: d.presTitle });
      check(`${key}: real window-layer .nsh-modal hosts the dialog role`, d.modal && d.modalRoles.length === 1, { modal: d.modal, modalRoles: d.modalRoles });
      check(`${key}: Presentation World modal role matches overlay`, d.modalRoles[0]?.role === d.expectedRole, { modalRoles: d.modalRoles, expectedRole: d.expectedRole });
      check(`${key}: no canvas container stage in Presentation World`, d.overlayStages === 0, { overlayStages: d.overlayStages });
      await page.screenshot({ path: path.join(SHOTS, `presentation-${overlay}-${w}.png`) });
      presentationWindowResults.push({ overlay, width: w, height: h, ...d });
      await page.close();
    }
  }
  await new Promise((resolve) => canonicalServer.close(resolve));
  canonicalServer = null;
}

await browser.close();
await new Promise((resolve) => server.close(resolve));

const failed = checks.filter((c) => !c.ok);
const report = {
  change: "keel-sg-v2.12.0-bump",
  issue: "jixoai/keel#737",
  runId: RUN_ID,
  generatedAt: new Date().toISOString(),
  sourceCommit: gitHead,
  sourceDirty: gitStatus,
  dist: { path: DIST, indexSha256: shaFile(path.join(DIST, "index.html")) },
  sgPin: (() => { try { return execFileSync("git", ["-C", path.join(ROOT, "third_party/nsh-solid-glass"), "rev-parse", "HEAD"], { encoding: "utf8" }).trim(); } catch { return null; } })(),
  checks,
  summary: { total: checks.length, passed: checks.length - failed.length, failed: failed.length, errors },
  panelResults,
  canvasOverlayResults,
  canvasCardResults,
  worldLayerResults,
  presentationWindowResults,
  cleanup: { serverClosed: true, browserClosed: true, extraServersClosed: worldServer === null && canonicalServer === null },
};
fs.writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2));
const rows = checks.map((c) => `<tr class="${c.ok ? "pass" : "fail"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${c.name}</td><td><code>${escapeHtml(JSON.stringify(c.detail))}</code></td></tr>`).join("\n");
const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>sg-v2.12.0 bump — #737 evidence</title>
<style>body{font:14px/1.5 system-ui;margin:24px;max-width:1280px}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ccc;padding:4px 8px;text-align:left;vertical-align:top}tr.pass td:first-child{color:#0a7;font-weight:700}tr.fail td:first-child{color:#c33;font-weight:700}code{font:12px ui-monospace;word-break:break-word}.shots{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:12px}.shots figure{margin:0}.shots img{width:100%;border:1px solid #ccc}</style></head><body>
<header><h1>sg-v2.12.0 bump — PreviewPanel bay scroll + container-layer modals (#737)</h1>
<p>commit <code>${escapeHtml(gitHead)}</code> · dirty <code>${escapeHtml(JSON.stringify(gitStatus))}</code> · dist index sha256 <code>${report.dist.indexSha256.slice(0, 16)}…</code> · sg pin <code>${escapeHtml(report.sgPin ?? "")}</code>${WORLD_DIST ? ` · world dist <code>${escapeHtml(WORLD_DIST)}</code>` : ""}${CANONICAL_DIST ? ` · canonical dist <code>${escapeHtml(CANONICAL_DIST)}</code>` : ""}</p>
<p><b>${report.summary.passed}/${report.summary.total} checks passed, ${report.summary.failed} failed, ${errors.length} page errors.</b></p></header>
<table><thead><tr><th>Result</th><th>Check</th><th>Detail</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Screenshots</h2><div class="shots">${fs.readdirSync(SHOTS).sort().map((f) => `<figure><img src="screenshots/${encodeURIComponent(f)}" alt="${escapeHtml(f)}"><figcaption>${escapeHtml(f)}</figcaption></figure>`).join("")}</div>
</body></html>`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({ runId: RUN_ID, out: path.relative(ROOT, OUT), summary: report.summary, failed: failed.map((c) => c.name) }, null, 2));
process.exitCode = failed.length ? 1 : 0;

function escapeHtml(value) { return String(value).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", "\"": "&quot;" }[ch])); }
