#!/usr/bin/env node
// Evidence for issue #197 (board design-conformance P1) — script-generated,
// never hand-written.
//
// Before mode (run on the base commit, before the implementation):
//   node scripts/board-conformance-evidence.mjs --before
//   → evidence/before/shots (the old 9-tab IA, old 403 header, 346px sheet,
//     old status colours, no sync switch, write-uncertainty read copy).
//
// After mode (run on the finished head):
//   node scripts/board-conformance-evidence.mjs --after
//   → gates + board suites + capture into evidence/after/shots, then
//     evidence/index.html with before/after pairs, geometry, file coverage and
//     UNCOVERED=0. `--full-tui` also runs the full TUI suite and records totals.
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const mode = process.argv.includes("--before") ? "before" : "after";
const runFullTui = process.argv.includes("--full-tui");
const evidence = join(root, "openspec/changes/keel-board-conformance/evidence");
const phaseDir = join(evidence, mode);
const shots = join(phaseDir, "shots");
const web = join(root, "web");
mkdirSync(shots, { recursive: true });

const headSha = execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
const branch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
const originMain = execFileSync("git", ["rev-parse", "origin/main"], { cwd: root, encoding: "utf8" }).trim();
writeFileSync(join(phaseDir, "head.txt"), `phase ${mode}\nhead ${headSha}\nbranch ${branch}\norigin/main ${originMain}\n`);

const results = [];
function run(name, command, args, cwd, options = {}) {
  const started = Date.now();
  const result = spawnSync(command, args, {
    cwd,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    maxBuffer: 128 * 1024 * 1024,
    env: { ...process.env, ...(options.env ?? {}) },
  });
  const output = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
  const status = typeof result.status === "number" ? result.status : 1;
  writeFileSync(join(phaseDir, `${name}.log`), output);
  results.push({ name, command: [command, ...args].join(" "), status, seconds: ((Date.now() - started) / 1000).toFixed(1), output });
  console.log(`[${status === 0 ? "ok" : "FAIL"}] ${name} (${results.at(-1).seconds}s)`);
  return { status, output };
}

if (mode === "after") {
  run("nsh-check", "nsh", ["check"], web);
  run("board-data-tests", "nsh", ["test", "src/data/board.test.ts"], web);
  run("board-tui-tests", "nsh", ["test", "--target", "tui", "src/screens/board/board.tui.test.tsx"], web);
  run("board-i18n-tests", "nsh", ["test", "--target", "tui", "src/screens/board/board.i18n.test.tsx"], web);
  run("board-web-tests", "nsh", ["test", "--target", "web", "src/screens/board/board.web.test.tsx"], web);
  run("kit-size-lint", "node", ["scripts/kit-size-lint.mjs", "--self-test"], root);
  run("kit-size-web", "node", ["scripts/kit-size-lint.mjs", "--web", "web"], root);
  run("kit-icon-lint", "node", ["scripts/kit-icon-lint.mjs"], root);
  run("kit-imports", "node", ["scripts/kit-imports.mjs"], root);
  run("ui-alignment", "node", ["scripts/ui-alignment.mjs", "--web", "web"], root);
  run("openspec-validate", "openspec", ["validate", "keel-board-conformance", "--strict"], root);
  run("citations", "node", ["site/scripts/check-citations.mjs"], root);
  if (runFullTui) run("full-tui", "nsh", ["test", "--target", "tui"], web);
}

const template = join(web, "evidence/board-conformance-capture.template.tsx");
const discovered = join(web, "board-conformance-capture.test.tsx");
const source = readFileSync(template, "utf8").replaceAll("__SHOT_DIR__", shots.replaceAll("\\", "/"));
writeFileSync(discovered, source);
let capture;
try {
  capture = run("capture", "nsh", ["test", "--target", "web", "board-conformance-capture.test.tsx"], web);
} finally {
  rmSync(discovered, { force: true });
}

const geometry = [];
for (const line of capture.output.split("\n")) {
  if (!line.startsWith("GEOMETRY ")) continue;
  try {
    geometry.push(JSON.parse(line.slice("GEOMETRY ".length)));
  } catch {
    // A non-JSON line is not geometry; the report still fails on the shot count.
  }
}
writeFileSync(join(phaseDir, "geometry.json"), `${JSON.stringify(geometry, null, 2)}\n`);

function pngSize(path) {
  const buffer = readFileSync(path);
  if (buffer.length < 24 || buffer.toString("ascii", 1, 4) !== "PNG") return { width: 0, height: 0, bytes: statSync(path).size };
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20), bytes: statSync(path).size };
}

const zhScreens = [
  "queue-success",
  "queue-all",
  "queue-ready",
  "queue-loading",
  "queue-empty",
  "queue-error",
  "queue-denied",
  "queue-legacy",
  "task",
  "new-task",
  "sync-success",
  "sync-toggle-confirm",
  "sync-loading",
  "sync-empty",
  "sync-error",
  "sync-permission",
  "sync-disabled",
  "sync-toggle-error",
  "automation-success",
  "automation-loading",
  "automation-empty",
  "automation-error",
  "automation-permission",
];
const enScreens = ["queue-success", "new-task", "sync-error", "automation-error"];
const expected = [];
for (const width of [1280, 390]) {
  for (const screen of zhScreens) expected.push({ locale: "zh-CN", width, screen, file: `zh-CN-${width}-${screen}.png` });
  for (const screen of enScreens) expected.push({ locale: "en", width, screen, file: `en-${width}-${screen}.png` });
}

const readShot = (dir, item) => {
  const path = join(dir, "shots", item.file);
  if (!existsSync(path)) return { ...item, path, exists: false };
  return { ...item, path, exists: true, ...pngSize(path) };
};
const after = expected.map((item) => readShot(evidence, item));
const before = expected.map((item) => readShot(join(evidence, "before"), item));
const uncovered = after.filter((item) => !item.exists).length;
writeFileSync(join(phaseDir, "coverage.json"), `${JSON.stringify({ mode, expected: expected.length, missing: after.filter((item) => !item.exists).map((item) => item.file), uncovered }, null, 2)}\n`);

if (mode === "before") {
  console.log(`before evidence ${phaseDir}`);
  console.log(`captured ${after.filter((item) => item.exists).length}/${expected.length}; the missing ones are the switch/confirm states that do not exist on the base.`);
  if (capture.status !== 0) process.exitCode = 1;
  process.exit();
}

const esc = (value) =>
  String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
const pairCard = (item, beforeItem) => `
  <figure class="pair">
    <div class="duo">
      ${beforeItem.exists ? `<img src="before/shots/${esc(item.file)}" alt="before ${esc(item.file)}" />` : `<div class="missing">before: state absent<br/>(the gap)</div>`}
      <img src="after/shots/${esc(item.file)}" alt="after ${esc(item.file)}" />
    </div>
    <figcaption><strong>${esc(item.locale)}</strong> · ${item.width}px · ${esc(item.screen)}
      <span>${beforeItem.exists ? `${beforeItem.width}×${beforeItem.height}` : "absent"} → ${item.exists ? `${item.width}×${item.height}` : "MISSING"} · ${Math.round((item.bytes ?? 0) / 1024)} KiB</span></figcaption>
  </figure>`;
const geometryRows = geometry
  .flatMap((entry) =>
    Object.entries(entry.boxes).map(
      ([id, box]) =>
        `<tr><td>${esc(entry.locale)}</td><td>${entry.width}</td><td>${esc(entry.screen)}</td><td class="mono">${esc(id)}</td><td>${box.width}</td><td>${box.height}</td></tr>`,
    ),
  )
  .join("\n");
const gateRows = results
  .map(
    (result) =>
      `<tr class="${result.status === 0 ? "ok" : "fail"}"><td>${esc(result.name)}</td><td class="mono">${esc(result.command)}</td><td>${result.status === 0 ? "PASS" : "FAIL"}</td><td>${result.seconds}s</td></tr>`,
  )
  .join("\n");
const reports = results
  .filter((result) => result.status !== 0)
  .map((result) => `<details open><summary>${esc(result.name)} (FAIL)</summary><pre>${esc(result.output.slice(-16000))}</pre></details>`)
  .join("\n");

const fileCoverage = [
  ["web/src/screens/board/page.tsx", "quiet 403 header, new-task sheet, task page", "queue-denied, queue-legacy, new-task, task, sync-permission, automation-permission"],
  ["web/src/screens/board/queue.tsx", "five primary tabs + five open chips, status badges", "queue-success, queue-all, queue-ready, queue-loading, queue-empty, queue-error"],
  ["web/src/screens/board/sync.tsx", "entry switch + confirm, inline rollback, read-error copy", "sync-success, sync-toggle-confirm, sync-toggle-error, sync-error, sync-loading, sync-empty, sync-permission, sync-disabled"],
  ["web/src/screens/board/automation.tsx", "read-error copy", "automation-error, automation-success, automation-loading, automation-empty, automation-permission"],
  ["web/src/data/board.ts", "state tone/icon, read-failure copy, optimistic sync toggle", "queue-all, queue-error, sync-error, sync-toggle-error, automation-error"],
  ["web/src/data/board-wire.ts / http.ts / fixture-board.ts", "PATCH sync entry + fixture", "sync-success, sync-toggle-confirm, sync-toggle-error"],
  ["web/src/screens/board/state.ts / harness.tsx / permission.tsx", "confirm state, failing/read-only scenarios, return-to-queue", "sync-toggle-confirm, sync-toggle-error, sync-permission, automation-permission"],
  ["web/locales/{en,zh-CN}.json", "new copy + parity", "en queue/new-task/sync-error/automation-error; all zh states"],
  ["web/src/screens/board/board.{tui,i18n,web}.test.tsx", "behaviour + geometry + copy gates", "gate logs below"],
].map(([file, change, covered]) => `<tr><td class="mono">${esc(file)}</td><td>${esc(change)}</td><td>${esc(covered)}</td></tr>`).join("\n");

const html = `<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8" />
<title>keel-board-conformance · issue #197 evidence</title>
<style>
  :root { color-scheme: light dark; font: 14px/1.55 ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; }
  body { max-width: 1500px; margin: 0 auto; padding: 32px; }
  h1 { font-size: 26px; margin: 0 0 4px; } h2 { margin-top: 36px; }
  .meta { color: #666; } .mono, code, pre { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
  .grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px; }
  .pair { margin: 0; border: 1px solid #ddd; border-radius: 10px; overflow: hidden; background: #fff; }
  .duo { display: grid; grid-template-columns: 1fr 1fr; gap: 1px; background: #eee; }
  .duo img { width: 100%; display: block; background: #fff; }
  .missing { display: flex; align-items: center; justify-content: center; min-height: 180px; padding: 12px; background: #fafafa; color: #888; font-size: 12px; text-align: center; }
  figcaption { padding: 8px 12px; font-size: 13px; }
  figcaption span { float: right; color: #777; }
  table { border-collapse: collapse; width: 100%; font-size: 13px; }
  th, td { border-bottom: 1px solid #ddd; padding: 6px 8px; text-align: left; vertical-align: top; }
  tr.ok td:nth-child(3) { color: #0a7a33; font-weight: 600; } tr.fail td:nth-child(3) { color: #b42318; font-weight: 600; }
  pre { overflow: auto; background: #f6f6f6; padding: 12px; border-radius: 8px; font-size: 12px; }
  .verdict { padding: 12px 16px; border-radius: 10px; background: ${uncovered === 0 ? "#e9f7ee" : "#fdecea"}; }
</style>
<h1>keel-board-conformance · issue #197</h1>
<p class="meta">head <code>${esc(headSha)}</code> · branch <code>${esc(branch)}</code> · origin/main <code>${esc(originMain)}</code> · captured ${esc(new Date().toISOString())}</p>
<p class="verdict"><strong>UNCOVERED=${uncovered}</strong> — ${after.length - uncovered}/${after.length} after shots on disk.
Each pair is the same state on the base commit (left) and this head (right): before is the #188 gap, after is the fix. Geometry is the live <code>getBoundingClientRect</code> of the sampled controls.</p>

<h2>P1 gap map (DESIGN.md)</h2>
<table><thead><tr><th>#197 P1</th><th>DESIGN.md</th><th>After evidence</th></tr></thead><tbody>
<tr><td>1 state tabs</td><td>§4.1.3 / §6 / §10.1</td><td>queue-success, queue-ready, queue-all</td></tr>
<tr><td>2 quiet 403 header</td><td>§8.1 / REVIEW</td><td>sync-permission, automation-permission</td></tr>
<tr><td>3 new-task sheet</td><td>§4.1.8</td><td>new-task (480px at 1280, full-screen at 390)</td></tr>
<tr><td>4 status colours/icons</td><td>§3.3</td><td>queue-all, task</td></tr>
<tr><td>5 sync enable switch</td><td>§4.4.2 / §9.4</td><td>sync-success, sync-toggle-confirm, sync-toggle-error</td></tr>
<tr><td>6 read-error copy</td><td>§8.4 / §9.3</td><td>sync-error, automation-error</td></tr>
<tr><td>refresh boundary</td><td>§4.1.1 vs §4.4.1/§4.5.1</td><td>queue-success (none), sync-success / automation-success (explicit refresh)</td></tr>
</tbody></table>

<h2>Before → after (1280 + 390)</h2>
<div class="grid">${after.map((item, index) => pairCard(item, before[index])).join("\n")}</div>

<h2>Changed file → state coverage</h2>
<table><thead><tr><th>file</th><th>change</th><th>covered by</th></tr></thead><tbody>${fileCoverage}</tbody></table>

<h2>Geometry (getBoundingClientRect, px)</h2>
<table><thead><tr><th>locale</th><th>width</th><th>screen</th><th>testID</th><th>width</th><th>height</th></tr></thead><tbody>
${geometryRows || '<tr><td colspan="6">no geometry captured</td></tr>'}
</tbody></table>

<h2>Gates</h2>
<table><thead><tr><th>gate</th><th>command</th><th>result</th><th>time</th></tr></thead><tbody>${gateRows}</tbody></table>
${reports ? `<h2>Failures</h2>${reports}` : ""}
</html>
`;
writeFileSync(join(evidence, "index.html"), html);

console.log(`evidence ${join(evidence, "index.html")}`);
console.log(`UNCOVERED=${uncovered} (${after.length - uncovered}/${after.length})`);
if (uncovered !== 0 || results.some((result) => result.status !== 0)) process.exitCode = 1;
