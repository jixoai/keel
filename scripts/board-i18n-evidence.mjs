#!/usr/bin/env node
// Evidence for issue #191 (board i18n + control sizing) — script-generated,
// never hand-written.
//
// Runs, from the repo root:
//   1. nsh check;
//   2. the board data suite, the board TUI suite, the board i18n suite and the
//      board browser suite (the geometry assertions live here);
//   3. the kit gates (size, icons, imports, ui-alignment) and
//      `openspec validate keel-board-i18n --strict`;
//   4. `nsh test --target web board-i18n-capture.test.tsx`, which screenshots
//      queue / new task / sync / automation at 1440 and 390 in en and zh-CN
//      and prints getBoundingClientRect geometry;
//   5. writes <evidence>/index.html with every screenshot, the geometry table
//      and every command's output. UNCOVERED=0 means 16/16 shots are on disk,
//      in both locales at both widths.
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const stamp = new Date().toISOString().replace(/[-:]/g, "").replace(/\.\d+Z$/, "Z");
const evidence = join(root, "openspec/changes/keel-board-i18n/evidence", `ui-${stamp}`);
const shots = join(evidence, "shots");
const web = join(root, "web");
mkdirSync(shots, { recursive: true });

const headSha = execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
const branch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
const originMain = execFileSync("git", ["rev-parse", "origin/main"], { cwd: root, encoding: "utf8" }).trim();
writeFileSync(join(evidence, "head.txt"), `head ${headSha}\nbranch ${branch}\norigin/main ${originMain}\n`);

const results = [];
function run(name, command, args, cwd) {
  const started = Date.now();
  const result = spawnSync(command, args, {
    cwd,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    maxBuffer: 64 * 1024 * 1024,
  });
  const output = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
  const status = typeof result.status === "number" ? result.status : 1;
  writeFileSync(join(evidence, `${name}.log`), output);
  results.push({ name, command: [command, ...args].join(" "), status, seconds: ((Date.now() - started) / 1000).toFixed(1), output });
  console.log(`[${status === 0 ? "ok" : "FAIL"}] ${name} (${results.at(-1).seconds}s)`);
  return { status, output };
}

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
run("openspec-validate", "openspec", ["validate", "keel-board-i18n", "--strict"], root);
run("citations", "node", ["site/scripts/check-citations.mjs"], root);

const template = join(web, "evidence/board-i18n-capture.template.tsx");
const discovered = join(web, "board-i18n-capture.test.tsx");
const source = readFileSync(template, "utf8").replaceAll("__REPORT_DIR__", evidence.replaceAll("\\", "/"));
writeFileSync(discovered, source);
let capture;
try {
  capture = run("i18n-capture", "nsh", ["test", "--target", "web", "board-i18n-capture.test.tsx"], web);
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
writeFileSync(join(evidence, "geometry.json"), `${JSON.stringify(geometry, null, 2)}\n`);

function pngSize(path) {
  const buffer = readFileSync(path);
  if (buffer.length < 24 || buffer.toString("ascii", 1, 4) !== "PNG") return { width: 0, height: 0, bytes: statSync(path).size };
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20), bytes: statSync(path).size };
}

const expected = [];
for (const locale of ["en", "zh-CN"]) {
  for (const width of [1440, 390]) {
    for (const screen of ["queue", "new-task", "sync", "automation"]) {
      expected.push({ locale, width, screen, file: `${locale}-${width}-${screen}.png` });
    }
  }
}
const captured = expected.map((item) => {
  const path = join(shots, item.file);
  return { ...item, path, exists: existsSync(path), ...(existsSync(path) ? pngSize(path) : {}) };
});
const uncovered = captured.filter((item) => !item.exists).length;

const esc = (value) =>
  String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
const shotCard = (item) => `
  <figure class="shot">
    <img src="shots/${esc(item.file)}" alt="${esc(`${item.locale} ${item.width} ${item.screen}`)}" />
    <figcaption><strong>${esc(item.locale)}</strong> · ${item.width}px · ${esc(item.screen)}
      <span>${item.width}×${item.height} · ${Math.round((item.bytes ?? 0) / 1024)} KiB</span></figcaption>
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
  .map((result) => `<details open><summary>${esc(result.name)} (FAIL)</summary><pre>${esc(result.output.slice(-12000))}</pre></details>`)
  .join("\n");

const html = `<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8" />
<title>keel-board-i18n · issue #191 evidence</title>
<style>
  :root { color-scheme: light dark; font: 14px/1.55 ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; }
  body { max-width: 1400px; margin: 0 auto; padding: 32px; }
  h1 { font-size: 26px; margin: 0 0 4px; } h2 { margin-top: 36px; }
  .meta { color: #666; } .mono, code, pre { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
  .grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px; }
  .shot { margin: 0; border: 1px solid #ddd; border-radius: 10px; overflow: hidden; background: #fff; }
  .shot img { width: 100%; display: block; } figcaption { padding: 8px 12px; font-size: 13px; }
  figcaption span { float: right; color: #777; }
  table { border-collapse: collapse; width: 100%; font-size: 13px; }
  th, td { border-bottom: 1px solid #ddd; padding: 6px 8px; text-align: left; vertical-align: top; }
  tr.ok td:nth-child(3) { color: #0a7a33; font-weight: 600; } tr.fail td:nth-child(3) { color: #b42318; font-weight: 600; }
  pre { overflow: auto; background: #f6f6f6; padding: 12px; border-radius: 8px; font-size: 12px; }
  .verdict { padding: 12px 16px; border-radius: 10px; background: ${uncovered === 0 ? "#e9f7ee" : "#fdecea"}; }
</style>
<h1>keel-board-i18n · issue #191</h1>
<p class="meta">head <code>${esc(headSha)}</code> · branch <code>${esc(branch)}</code> · origin/main <code>${esc(originMain)}</code> · captured ${esc(stamp)}</p>
<p class="verdict"><strong>UNCOVERED=${uncovered}</strong> — ${captured.length - uncovered}/${expected.length} screenshots on disk
(4 surfaces × 2 widths × 2 locales). Geometry is the live <code>getBoundingClientRect</code> of the sampled controls.</p>

<h2>Screenshots</h2>
<div class="grid">${captured.map(shotCard).join("\n")}</div>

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

console.log(`evidence ${evidence}`);
console.log(`UNCOVERED=${uncovered} (${captured.length - uncovered}/${expected.length})`);
if (uncovered !== 0 || results.some((result) => result.status !== 0)) process.exitCode = 1;
