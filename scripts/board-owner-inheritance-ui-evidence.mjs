#!/usr/bin/env node
// Issue #203 UI evidence: the channel owners sheet at 1440 and 390, showing
// the owner inherited from `work` on `work/production`.
//
// From the repo root:
//   node scripts/board-owner-inheritance-ui-evidence.mjs
//
// It copies the non-discovered template into web/, runs
// `nsh test --target web`, removes the copy, and writes a generated HTML report
// beside the screenshots. It does not touch the API transcript.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const evidence = join(root, "openspec/changes/keel-board-owner-inheritance/evidence/ui");
const shots = join(evidence, "shots");
const web = join(root, "web");
mkdirSync(shots, { recursive: true });
const reportOnly = process.env.REPORT_ONLY === "1";
if (!reportOnly) {
  for (const file of readdirSync(shots)) if (file.endsWith(".png")) rmSync(join(shots, file), { force: true });
}

const template = join(web, "evidence/board-owner-inheritance.template.tsx");
const discovered = join(web, "board-owner-inheritance.test.tsx");
const source = readFileSync(template, "utf8").replaceAll("__REPORT_DIR__", evidence.replaceAll("\\", "/"));

let status = 0;
let output = "";
if (reportOnly) {
  output = "report-only: reused existing screenshots\n";
} else {
  writeFileSync(discovered, source);
  try {
    output = execFileSync("nsh", ["test", "--target", "web", "board-owner-inheritance.test.tsx"], {
      cwd: web,
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
      maxBuffer: 64 * 1024 * 1024,
    });
  } catch (error) {
    status = typeof error.status === "number" ? error.status : 1;
    output = `${error.stdout ?? ""}\n${error.stderr ?? ""}`;
  } finally {
    rmSync(discovered, { force: true });
  }
}
writeFileSync(join(evidence, "nsh-test.log"), output);
if (status !== 0) {
  console.error(output);
  process.exit(status);
}

const pngSize = (path) => {
  const buffer = readFileSync(path);
  if (buffer.length < 24 || buffer.toString("ascii", 1, 4) !== "PNG") return { width: 0, height: 0 };
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20), bytes: statSync(path).size };
};
const images = readdirSync(shots)
  .filter((name) => name.endsWith(".png"))
  .sort()
  .map((name) => ({ name, ...pngSize(join(shots, name)) }));
if (images.length !== 4) {
  console.error(`expected 4 screenshots, found ${images.length}`);
  process.exit(1);
}

const apiTranscriptPath = join(root, "openspec/changes/keel-board-owner-inheritance/evidence/api/transcript.txt");
const apiTranscript = existsSync(apiTranscriptPath) ? readFileSync(apiTranscriptPath, "utf8") : "(API transcript not generated)";
const concurrencyPath = join(root, "openspec/changes/keel-board-owner-inheritance/evidence/concurrency.txt");
const concurrency = existsSync(concurrencyPath) ? readFileSync(concurrencyPath, "utf8") : "(concurrency output not generated)";
const escape = (value) =>
  value.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
const shotRows = images
  .map(
    (image) => `<figure>
  <img src="shots/${escape(image.name)}" alt="${escape(image.name)}">
  <figcaption>${escape(image.name)} · ${image.width}×${image.height} · ${image.bytes} bytes</figcaption>
</figure>`,
  )
  .join("\n");

const html = `<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8">
<title>Keel #203 · 频道所有者继承 · UI evidence</title>
<style>
  body { font: 14px/1.6 -apple-system, system-ui, sans-serif; margin: 32px; color: #16181d; background: #f6f7f9; }
  h1 { font-size: 22px; margin: 0 0 4px; }
  .meta { color: #5b6472; margin-bottom: 24px; }
  figure { margin: 0 0 28px; padding: 12px; background: #fff; border: 1px solid #d9dde4; border-radius: 8px; }
  img { max-width: 100%; display: block; }
  figcaption { color: #5b6472; font-size: 12px; margin-top: 8px; }
  pre { background: #fff; border: 1px solid #d9dde4; border-radius: 8px; padding: 16px; overflow: auto; font-size: 12px; }
</style>
<h1>频道所有者继承与系统授权 — UI evidence</h1>
<div class="meta">Issue #203 · generated ${new Date().toISOString()} · inherited/group sheets use the fixture transport; group backend behavior is covered by the PostgreSQL integration and real superagent ACL tests (the HTTP owner route edits accounts only).</div>
<h2>Owner sheets: work/production inherits work; superagent is group-owned</h2>
${shotRows}
<h2>API transcript</h2>
<pre>${escape(apiTranscript)}</pre>
<h2>Concurrent removal regression (#204)</h2>
<pre>${escape(concurrency)}</pre>
</html>`;
writeFileSync(join(evidence, "index.html"), html);
console.log(`wrote ${join(evidence, "index.html")}`);
