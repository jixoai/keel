#!/usr/bin/env node
// Builds the generated HTML report for the #327 evidence from the two capture
// summaries (before and after). Every number and image below is read from the
// capture output; nothing is hand-entered.
import fs from "node:fs";
import path from "node:path";

const args = process.argv.slice(2);
const argOf = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};
const ROOT = path.resolve(argOf("--root") || ".");
const read = (name) => JSON.parse(fs.readFileSync(path.join(ROOT, name, "summary.json"), "utf8"));
const before = read("before");
const after = read("after");

const esc = (value) => String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
const short = (hash) => esc(hash.slice(0, 16));
const figure = (src, caption, width = "") =>
  `<figure${width ? ` style="max-width:${width}px"` : ""}><a href="${esc(src)}"><img src="${esc(src)}" loading="lazy" alt="${esc(caption)}"></a><figcaption>${esc(caption)}</figcaption></figure>`;

const rowsFor = (summary) => summary.results.map((entry) => `
  <tr>
    <td>${esc(entry.scheme)}</td>
    <td>${entry.width}</td>
    <td><code>${short(entry.preview.sha256)}</code></td>
    <td><code>${short(entry.stored.sha256)}</code></td>
    <td class="${entry.sameBytes ? "pass" : "fail"}">${entry.sameBytes ? "byte-identical" : "MISMATCH"}</td>
    <td class="${entry.errors.length === 0 ? "pass" : "fail"}">${entry.errors.length === 0 ? "0" : esc(entry.errors.join("; "))}</td>
  </tr>`).join("");

const cardsFor = (summary) => summary.results.map((entry) => {
  const base = `${summary.label}-${entry.scheme}-${entry.width}`;
  return `
  <section class="card">
    <h3>${esc(entry.scheme)} · ${entry.width}px</h3>
    <div class="row">
      ${figure(`screens/${base}-projects-before.png`, "Projects list (before create)")}
      ${figure(`screens/${base}-project-create.png`, "New Project preview (before save)")}
      ${figure(`screens/${base}-projects-after.png`, "Projects list (saved logo)")}
      ${figure(`icons/${base}-preview.png`, "Rendered preview bytes (128×128)")}
      ${figure(`icons/${base}-stored.png`, "Stored blob bytes (128×128)")}
    </div>
    <p class="hash">preview <code>${esc(entry.preview.sha256)}</code><br>stored <code>${esc(entry.stored.sha256)}</code> · ${entry.preview.bytes} bytes</p>
  </section>`;
}).join("");

const verdict = (summary) => summary.themeIndependent && summary.allPreviewStoredEqual && summary.pageErrors.length === 0;
const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>#327 identity icon palettes — before/after evidence</title>
<style>
  :root { color-scheme: light dark; }
  body { font: 15px/1.55 system-ui, -apple-system, "Segoe UI", "PingFang SC", sans-serif; margin: 0 auto; max-width: 1500px; padding: 28px; background: Canvas; color: CanvasText; }
  h1 { font-size: 26px; margin: 0 0 6px; }
  h2 { margin-top: 38px; border-bottom: 1px solid color-mix(in srgb, CanvasText 18%, transparent); padding-bottom: 6px; }
  h3 { margin: 0 0 10px; font-size: 16px; }
  p.meta, p.note { color: color-mix(in srgb, CanvasText 65%, transparent); }
  code { font: 12px/1.4 ui-monospace, SFMono-Regular, Menlo, monospace; overflow-wrap: anywhere; }
  table { border-collapse: collapse; width: 100%; margin: 12px 0 24px; }
  th, td { border: 1px solid color-mix(in srgb, CanvasText 20%, transparent); padding: 7px 9px; text-align: left; vertical-align: top; }
  th { background: color-mix(in srgb, CanvasText 7%, transparent); }
  .pass { color: #15803d; font-weight: 600; }
  .fail { color: #b91c1c; font-weight: 700; }
  .verdict { display: inline-block; padding: 4px 10px; border-radius: 999px; font-weight: 700; margin-right: 8px; }
  .verdict.pass { background: #dcfce7; color: #14532d; }
  .verdict.fail { background: #fee2e2; color: #7f1d1d; }
  .row { display: flex; flex-wrap: wrap; gap: 14px; align-items: flex-start; }
  figure { margin: 0; }
  figure img { display: block; max-width: 100%; border: 1px solid color-mix(in srgb, CanvasText 18%, transparent); border-radius: 8px; background: #fff; }
  figcaption { font-size: 12px; color: color-mix(in srgb, CanvasText 65%, transparent); margin-top: 4px; max-width: 280px; }
  .card { border: 1px solid color-mix(in srgb, CanvasText 16%, transparent); border-radius: 12px; padding: 16px; margin: 18px 0; }
  .hash { font-size: 12px; margin: 10px 0 0; }
  .icon img { image-rendering: auto; }
</style>
</head>
<body>
<h1>#327 · Identity icon images bake the save-time theme palette</h1>
<p class="meta">Decision: option 1 — a theme-neutral, contrast-aware palette shared by preview and save. Recipe: <code>${esc(JSON.stringify(after.recipe))}</code>.</p>
<p>
  <span class="verdict ${verdict(after) ? "pass" : "fail"}">after ${verdict(after) ? "PASS" : "FAIL"}</span>
  <span class="verdict ${verdict(before) ? "pass" : "fail"}">before ${verdict(before) ? "PASS" : "FAIL"}</span>
  <span class="verdict ${after.uncovered.length === 0 ? "pass" : "fail"}">UNCOVERED=${after.uncovered.length}</span>
</p>
<p class="note">
  The capture drives a packaged web build in fixture mode (<code>?fixture=1</code>) with Playwright over the system Chrome,
  at 1280 and 390 in dark and light. Each run creates one project with text <code>🚀发</code>, dots and the
  <code>#2563eb → #14b8a6</code> gradient, hashes the editor preview bytes and the stored project-logo blob bytes, and
  compares them. Browser evidence is real; the web <em>test</em> target remains blocked by the documented nsh 0.9.0
  defect (<code>nsh-testing</code> wasm build), so the automated unit assertions run on the TUI target.
</p>

<h2>Provenance</h2>
<table>
  <tr><th>side</th><th>code head</th><th>build</th></tr>
  <tr><td>before</td><td><code>${esc(before.codeHead || "unknown")}</code></td><td><code>${esc(before.packageCommand)}</code></td></tr>
  <tr><td>after</td><td><code>${esc(after.codeHead || "unknown")}</code></td><td><code>${esc(after.packageCommand)}</code></td></tr>
</table>

<h2>Verdict</h2>
<table>
  <tr><th>side</th><th>theme-independent</th><th>distinct preview hashes (dark/light)</th><th>preview == stored</th><th>page errors</th></tr>
  <tr><td>before</td><td class="${before.themeIndependent ? "pass" : "fail"}">${before.themeIndependent}</td><td>${before.distinctPreviewHashes.map(short).join(" · ")}</td><td class="${before.allPreviewStoredEqual ? "pass" : "fail"}">${before.allPreviewStoredEqual}</td><td class="${before.pageErrors.length === 0 ? "pass" : "fail"}">${before.pageErrors.length}</td></tr>
  <tr><td>after</td><td class="${after.themeIndependent ? "pass" : "fail"}">${after.themeIndependent}</td><td>${after.distinctPreviewHashes.map(short).join(" · ")}</td><td class="${after.allPreviewStoredEqual ? "pass" : "fail"}">${after.allPreviewStoredEqual}</td><td class="${after.pageErrors.length === 0 ? "pass" : "fail"}">${after.pageErrors.length}</td></tr>
</table>
<p class="note">Before: dark and light each match their own save (the palette is read from the live theme), but the two themes produce different bytes. After: all four runs produce one identical palette, and each preview matches the stored blob byte-for-byte.</p>

<h2>After (theme-neutral)</h2>
${cardsFor(after)}
<table><tr><th>theme</th><th>width</th><th>preview sha256 (16)</th><th>stored sha256 (16)</th><th>preview/save</th><th>page errors</th></tr>${rowsFor(after)}</table>

<h2>Before (origin/main)</h2>
${cardsFor(before)}
<table><tr><th>theme</th><th>width</th><th>preview sha256 (16)</th><th>stored sha256 (16)</th><th>preview/save</th><th>page errors</th></tr>${rowsFor(before)}</table>
</body>
</html>
`;
fs.writeFileSync(path.join(ROOT, "report.html"), html);
fs.writeFileSync(path.join(ROOT, "report.json"), `${JSON.stringify({ before, after }, null, 2)}\n`);
console.log(`wrote ${path.join(ROOT, "report.html")} and report.json`);
