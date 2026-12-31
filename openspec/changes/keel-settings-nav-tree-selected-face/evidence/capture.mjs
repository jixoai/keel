#!/usr/bin/env node
// Script-generated before/after evidence for keel-settings-nav-tree-selected-face
// (jixoai/keel#748).
//
// Serves two packaged web builds (`nsh package --target web`):
//   --before  baseline origin/main 3987b5fd6 (double selected layer + cursor moved by pointer press)
//   --after   this branch (single sg Tree selected pane + destination cursor + full-height rows)
// Drives the real Settings tree through the real fixture transport in Chromium
// via playwright-core; writes PNG screenshots per viewport/scheme/state, a
// machine-readable report.json and report.html. Every assertion is measured
// from getBoundingClientRect / computed styles — no hand-written numbers.
//
// States:
//   about-expanded   /settings/about, deployment+models+skills expanded (current 关于)
//   models           /settings/models
//   skills           /settings/skills, skills expanded
//   collapsed        about current, press the deployment group row (collapse)
//   re-expanded      press deployment again (the Owner screenshot scenario)
//
// Matrix: 1280x900 and 390x844 × dark / light; at 390 the tree is the left
// drawer opened from settings-nav-button on a section page.
//
// Usage:
//   node openspec/changes/keel-settings-nav-tree-selected-face/evidence/capture.mjs \
//     --before /private/tmp/keel-748-before-build/Keel \
//     --after  /private/tmp/keel-748-after-build/Keel \
//     --run-id 20261231-nav-tree-face
//
// Environment: CHROME_PATH, PLAYWRIGHT_CORE (playwright-core module dir).
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const DIST = {
  before: path.resolve(arg("before", "/private/tmp/keel-748-before-build/Keel")),
  after: path.resolve(arg("after", "/private/tmp/keel-748-after-build/Keel")),
};
const RUN_ID = arg("run-id", "20261231-nav-tree-face");
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "shots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const require = createRequire(path.join(process.env.PLAYWRIGHT_CORE || "/private/tmp/hive-audit-tools/node_modules/", "package.json"));
const { chromium } = require("playwright-core");
const CHROME = process.env.CHROME_PATH || "/Users/admin/Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const MIME = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".json": "application/json", ".png": "image/png", ".svg": "image/svg+xml", ".wasm": "application/wasm", ".woff2": "font/woff2" };
const appearanceKey = "nsh:com.fde2e.keel:keel:appearance";
const localeKey = "nsh:com.fde2e.keel:keel:locale";
const expandedKey = "nsh:com.fde2e.keel:keel:settings:nav-expanded-groups";

const git = (gitArgs) => { try { return execFileSync("git", ["-C", ROOT, ...gitArgs], { encoding: "utf8" }).trim(); } catch { return ""; } };
const provenance = {
  codeCommit: git(["rev-parse", "HEAD"]),
  baseCommit: git(["rev-parse", "origin/main"]),
  branch: git(["rev-parse", "--abbrev-ref", "HEAD"]),
  generatedAt: new Date().toISOString(),
};
const evidenceDir = path.relative(ROOT, OUT) + "/";
const sourceDirty = execFileSync("git", ["-C", ROOT, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" })
  .split("\n").filter(Boolean).map((l) => l.slice(3).trim()).filter((f) => f && !f.startsWith(evidenceDir));

const serverFor = async (root) => {
  const srv = createServer((req, res) => {
    try {
      const u = new URL(req.url, "http://local");
      let name = decodeURIComponent(u.pathname);
      if (name === "/") name = "/index.html";
      let file = path.join(root, name);
      if (!fs.existsSync(file) || fs.statSync(file).isDirectory() || !file.startsWith(root + path.sep)) file = path.join(root, "index.html");
      res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
      res.end(fs.readFileSync(file));
    } catch { res.statusCode = 404; res.end(); }
  });
  await new Promise((ok, bad) => { srv.once("error", bad); srv.listen(0, "127.0.0.1", ok); });
  return { srv, port: srv.address().port };
};
const beforeServer = await serverFor(DIST.before);
const afterServer = await serverFor(DIST.after);
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const captures = [];
const checks = [];
const check = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail });

async function openPage(port, width, height, theme, expanded) {
  const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 });
  const page = await ctx.newPage();
  await page.addInitScript((v) => {
    localStorage.setItem(v.localeKey, "zh-CN");
    localStorage.setItem(v.appearanceKey, v.theme);
    localStorage.setItem(v.expandedKey, JSON.stringify(v.expanded));
  }, { localeKey, appearanceKey, theme, expandedKey, expanded });
  return { ctx, page };
}

/** The visible tree's DOM measurement: rows, selected states, geometry. */
async function measureTree(page) {
  return page.evaluate(() => {
    const R = (el) => { const r = el.getBoundingClientRect(); return { x: +r.x.toFixed(1), y: +r.y.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1), cy: +(r.y + r.height / 2).toFixed(1), cx: +(r.x + r.width / 2).toFixed(1) }; };
    const tree = [...document.querySelectorAll('[data-testid="settings-nav-tree"]')].find((el) => el.getBoundingClientRect().width > 0);
    if (!tree) return { missing: true };
    const rows = [...tree.querySelectorAll('[role="treeitem"]')].map((el) => {
      const inner = el.querySelector('[data-testid^="settings-nav-group-"], [data-testid^="settings-nav-section-"]');
      const cs = getComputedStyle(el);
      const ics = inner ? getComputedStyle(inner) : null;
      const rail = el.querySelector('[data-testid^="settings-nav-current-"]');
      const guide = inner ? [...inner.querySelectorAll("div")].find((d) => { const r = d.getBoundingClientRect(); return r.width === 1 && r.height > 10; }) : null;
      const canvas = inner ? [...inner.querySelectorAll("canvas")] : [];
      return {
        id: inner?.getAttribute("data-testid") ?? el.getAttribute("aria-label"),
        ariaSelected: el.getAttribute("aria-selected"),
        ariaExpanded: el.getAttribute("aria-expanded"),
        rowBg: cs.backgroundColor,
        rowRect: R(el),
        innerBg: ics?.backgroundColor ?? null,
        innerRect: inner ? R(inner) : null,
        railId: rail ? rail.getAttribute("data-testid") : null,
        railRect: rail ? R(rail) : null,
        railBg: rail ? getComputedStyle(rail).backgroundColor : null,
        guideRect: guide ? R(guide) : null,
        iconRects: canvas.map((c) => R(c)),
      };
    });
    const selected = rows.filter((r) => r.ariaSelected === "true").map((r) => r.id);
    const selectedSurfaceRows = rows.filter((r) => r.rowBg !== "rgba(0, 0, 0, 0)").map((r) => r.id);
    return {
      viewport: { w: window.innerWidth, h: window.innerHeight },
      rows,
      selected,
      selectedSurfaceRows,
      selectedSurfaceCount: selectedSurfaceRows.length,
      innerSelfPaintCount: rows.filter((r) => r.innerBg && r.innerBg !== "rgba(0, 0, 0, 0)").length,
      railCount: rows.filter((r) => r.railId).length,
    };
  });
}

async function reachState(page, width, state, theme, phase) {
  // Navigate by URL deep link to the section page, then open the tree drawer
  // at 390 and close/reopen groups as the state asks.
  const section = state === "models" ? "models" : state === "skills" ? "skills" : "about";
  const url = `http://127.0.0.1:${page._port}/settings/${section}?fixture=1`;
  await page.goto(url, { waitUntil: "load", timeout: 30000 });
  await page.waitForSelector('[data-testid="settings-section-body"]', { timeout: 30000 });
  await page.waitForTimeout(500);
  if (width < 1280) {
    await page.locator('[data-testid="settings-nav-button"]').first().click();
    await page.waitForSelector('[data-testid="settings-nav-sheet"]', { timeout: 15000 });
    await page.waitForTimeout(500);
  }
  const groupRow = (id) => page.locator(`[data-testid="settings-nav-group-${id}"]`).last();
  const sectionRow = (id) => page.locator(`[data-testid="settings-nav-section-${id}"]`).last();
  if (state === "skills") {
    if ((await sectionRow("skills").count()) === 0) { await groupRow("skills").click(); await page.waitForTimeout(350); }
    await sectionRow("skills").click();
    await page.waitForSelector('[data-testid="settings-skills"]', { timeout: 20000 }).catch(() => {});
    await page.waitForTimeout(500);
    if (width < 1280) {
      if ((await page.locator('[data-testid="settings-nav-sheet"]').count()) === 0 || (await page.locator('[data-testid="settings-nav-sheet-panel"]').count()) === 0) {
        await page.locator('[data-testid="settings-nav-button"]').first().click().catch(() => {});
        await page.waitForSelector('[data-testid="settings-nav-sheet"]', { timeout: 15000 });
        await page.waitForTimeout(400);
      }
    }
  } else if (state === "collapsed" || state === "re-expanded") {
    if (state === "collapsed") {
      // collapse the owning deployment group while 关于 is current
      await groupRow("deployment").click();
      await page.waitForTimeout(500);
    } else {
      await groupRow("deployment").click();
      await page.waitForTimeout(450);
      await groupRow("deployment").click();
      await page.waitForTimeout(450);
    }
  }
  await page.mouse.move(900, 700);
  await page.waitForTimeout(300);
}

async function capture(phase, serverPort, width, height, theme, state) {
  const expanded = ["models", "skills", "deployment"];
  const { ctx, page } = await openPage(serverPort, width, height, theme, expanded);
  page._port = serverPort;
  await reachState(page, width, state, theme, phase);
  const tree = await measureTree(page);
  const name = `${phase}-${width}-${theme}-${state}`;
  const file = path.join(SHOTS, `${name}.png`);
  await page.screenshot({ path: file, fullPage: false });
  const bytes = fs.readFileSync(file);
  captures.push({ name, phase, viewport: width, theme, state, file: `shots/${name}.png`, sha256: createHash("sha256").update(bytes).digest("hex").slice(0, 16), bytes: bytes.length, tree });
  await ctx.close();
  return tree;
}

try {
  const viewports = [
    { width: 1280, height: 900 },
    { width: 390, height: 844 },
  ];
  const themes = ["dark", "light"];
  const states = ["about-expanded", "models", "skills", "collapsed", "re-expanded"];
  for (const phase of ["before", "after"]) {
    const port = phase === "before" ? beforeServer.port : afterServer.port;
    for (const vp of viewports) {
      for (const theme of themes) {
        for (const state of states) {
          const tree = await capture(phase, port, vp.width, vp.height, theme, state);
          if (phase === "after") {
            const tag = `${vp.width}/${theme}/${state}`;
            const currentId = state === "models" ? "settings-nav-section-models" : state === "skills" ? "settings-nav-section-skills" : "settings-nav-section-about";
            const groupId = state === "collapsed" || state === "re-expanded" ? "settings-nav-group-deployment" : state === "models" ? "settings-nav-group-models" : state === "skills" ? "settings-nav-group-skills" : "settings-nav-group-deployment";
            const rowsById = Object.fromEntries(tree.rows.map((r) => [r.id, r]));
            // 1. single selected face: current section (or, when collapsed, the
            //    group hint only rail — aria-selected stays off the group row).
            if (state === "collapsed") {
              check(`after ${tag}: collapsed group is not the selected row`,
                !tree.selected.includes(groupId) && rowsById[groupId]?.ariaSelected !== "true" && tree.selectedSurfaceCount === 0 && rowsById[groupId]?.railId === "settings-nav-current-group-deployment",
                JSON.stringify({ selected: tree.selected, groupSelected: rowsById[groupId]?.ariaSelected, selectedSurfaceRows: tree.selectedSurfaceRows, rails: tree.railCount }));
            } else {
              check(`after ${tag}: only the current section is the selected face`,
                tree.selected.length === 1 && tree.selected[0] === currentId && rowsById[groupId]?.ariaSelected !== "true" && !(rowsById[groupId]?.rowBg && rowsById[groupId].rowBg !== "rgba(0, 0, 0, 0)"),
                JSON.stringify({ selected: tree.selected, groupSelected: rowsById[groupId]?.ariaSelected, currentId, groupBg: rowsById[groupId]?.rowBg }));
            }
            // 2. no second selected layer: renderItem content never paints bg.
            check(`after ${tag}: renderItem content paints no second selected surface`,
              tree.innerSelfPaintCount === 0,
              JSON.stringify({ innerSelfPaintCount: tree.innerSelfPaintCount }));
            // 3. row content fills the 44px row and shares its vertical centre.
            const row = rowsById[currentId] ?? rowsById[groupId];
            check(`after ${tag}: row content fills the 44px row, centred`,
              row && row.innerRect && Math.abs(row.innerRect.h - 44) <= 0.6 && Math.abs(row.innerRect.cy - row.rowRect.cy) <= 0.6,
              JSON.stringify(row ? { inner: row.innerRect, row: row.rowRect } : null));
            // 4. indent guide spans the row height and aligns under the group chevron.
            //    (When the owning group is collapsed the section row is hidden;
            //    any visible section row's guide is measured instead.)
            const sectionRow = tree.rows.find((r) => r.id === currentId) ?? tree.rows.find((r) => r.id.startsWith("settings-nav-section-") && r.guideRect);
            check(`after ${tag}: section indent guide spans the row height`,
              sectionRow && sectionRow.guideRect && Math.abs(sectionRow.guideRect.h - 44) <= 0.6 && Math.abs(sectionRow.guideRect.cy - sectionRow.rowRect.cy) <= 0.6,
              JSON.stringify(sectionRow ? { id: sectionRow.id, guide: sectionRow.guideRect, row: sectionRow.rowRect } : null));
            // 5. the rail slot is fixed and the icon/label x does not jump when
            //    selected: the selected row's icon x equals a sibling section row's.
            if (state !== "collapsed" && currentId) {
              const sibling = tree.rows.find((r) => r.id.startsWith("settings-nav-section-") && r.id !== currentId && state !== "skills" ? true : r.id === "settings-nav-section-storage");
              const icon = sectionRow?.iconRects[0];
              const sibIcon = sibling?.iconRects[0];
              check(`after ${tag}: rail slot reserves space (icon x matches sibling section)`,
                icon && sibIcon && Math.abs(icon.x - sibIcon.x) <= 0.6,
                JSON.stringify({ icon: icon ?? null, siblingIcon: sibIcon ?? null, sibling: sibling?.id ?? null }));
            }
            // 6. collapsed group has no selected surface (hint is rail only).
            if (state === "collapsed") {
              check(`after ${tag}: group hint rail is a rail only (no selected pane)`,
                rowsById[groupId]?.rowBg === "rgba(0, 0, 0, 0)" || groupId === undefined,
                JSON.stringify({ groupBg: rowsById[groupId]?.rowBg ?? null }));
            }
          } else {
            // BEFORE: document the two defects the Owner screenshot showed.
            if (state === "re-expanded") {
              const tag = `${vp.width}/${theme}`;
              const rowsById = Object.fromEntries(tree.rows.map((r) => [r.id, r]));
              const groupId = "settings-nav-group-deployment";
              check(`before ${tag}: group row steals selection after re-expand (defect)`,
                tree.selected.includes(groupId) && rowsById[groupId]?.ariaSelected === "true",
                JSON.stringify({ selected: tree.selected }));
              check(`before ${tag}: renderItem content paints a second selected surface (defect)`,
                tree.innerSelfPaintCount > 0,
                JSON.stringify({ innerSelfPaintCount: tree.innerSelfPaintCount, selectedSurfaceRows: tree.selectedSurfaceRows }));
            }
          }
        }
      }
    }
  }
} finally {
  await browser.close().catch(() => {});
  await new Promise((r) => beforeServer.srv.close(r));
  await new Promise((r) => afterServer.srv.close(r));
}

const failed = checks.filter((c) => !c.ok);
const report = {
  change: "keel-settings-nav-tree-selected-face",
  issue: "jixoai/keel#748",
  provenance,
  sourceDirty,
  matrix: { viewports: [1280, 390], themes: ["dark", "light"], states: ["about-expanded", "models", "skills", "collapsed", "re-expanded"], locale: "zh-CN" },
  captures: captures.map(({ tree, ...rest }) => rest),
  checks,
  summary: { captures: captures.length, checks: checks.length, failed: failed.length },
};
fs.writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2) + "\n");
const esc = (v) => String(v ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const rows = checks.map((c) => `<tr class="${c.ok ? "pass" : "fail"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${esc(c.name)}</td><td><code>${esc(c.detail).slice(0, 400)}</code></td></tr>`).join("\n");
const shots = captures.map((c) => `<figure><img src="${esc(c.file)}" loading="lazy"><figcaption>${esc(c.name)} · ${esc(c.sha256)}</figcaption></figure>`).join("\n");
const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>Keel #748 settings nav tree selected face — evidence</title>
<style>body{font:14px system-ui;max-width:1400px;margin:24px auto;padding:0 18px;background:#f4f2ed;color:#222}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #bbb;padding:5px;text-align:left;vertical-align:top}code{font-size:11px}tr.fail{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}img{width:100%;border:1px solid #ccc}figure{margin:0}figcaption{font-size:11px;color:#555}.pill{padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.bad{background:#f4cccc}</style></head><body>
<h1>Keel #748 — settings nav tree selected face (before / after)</h1>
<p>code <code>${esc(provenance.codeCommit)}</code> · base <code>${esc(provenance.baseCommit)}</code> · branch <code>${esc(provenance.branch)}</code> · generated ${esc(provenance.generatedAt)} · <span class="pill">captures ${captures.length}</span> <span class="pill ${failed.length ? "bad" : ""}">checks ${checks.length - failed.length}/${checks.length}</span></p>
<p>Script-generated by <code>openspec/changes/keel-settings-nav-tree-selected-face/evidence/capture.mjs</code> from two real <code>nsh package --target web</code> builds driven in Chromium; screenshots and geometry are not hand-written. before = origin/main <code>3987b5fd6</code>; after = this branch.</p>
<h2>Checks</h2><table><thead><tr><th>result</th><th>check</th><th>measured detail</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Before / after screenshots</h2><h3>Before (origin/main 3987b5fd6)</h3>
<div class="gallery">${captures.filter((c) => c.phase === "before").map((c) => `<figure><img src="${esc(c.file)}" loading="lazy"><figcaption>${esc(c.name)} · ${esc(c.sha256)}</figcaption></figure>`).join("")}</div>
<h3>After (this branch)</h3><div class="gallery">${captures.filter((c) => c.phase === "after").map((c) => `<figure><img src="${esc(c.file)}" loading="lazy"><figcaption>${esc(c.name)} · ${esc(c.sha256)}</figcaption></figure>`).join("")}</div>
</body></html>`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(`evidence: captures=${captures.length} checks=${checks.length} failed=${failed.length}`);
if (failed.length) console.error(failed.map((f) => `FAIL ${f.name}: ${f.detail}`).join("\n"));
process.exitCode = failed.length ? 1 : 0;
