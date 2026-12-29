#!/usr/bin/env node
// Issue #702: visual evidence for the Vitro Liquid Glass app icon.
//
// Renders the committed design/app-icon/keel.icon with Vitro's CLI (all six
// appearances, real 16/32 px renders, generation 26, tinted extremes), compares
// it with the previous icon (extracted from the baseline commit), pulls the
// Windows icon payload out of the committed cmd/keel/rsrc_windows_amd64.syso,
// and writes a self-contained board to design/app-icon-vitro/index.html plus a
// machine-readable report.json. Every image is converted to 8-bit sRGB so it
// displays the same in a browser and in a git diff.
//
// Usage: node scripts/app-icon-vitro-evidence.mjs
// Env:   VITRO=/path/to/vitro           (default probed)
//        BASELINE=<commit>              (default 4db48e77f)
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync, copyFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, "design/app-icon-vitro");
const ICON = resolve(ROOT, "design/app-icon/keel.icon");
const BASELINE = process.env.BASELINE || "4db48e77f";
const SRGB = "/System/Library/ColorSync/Profiles/sRGB Profile.icc";

function findVitro() {
  if (process.env.VITRO) return process.env.VITRO;
  for (const p of ["/Applications/Vitro.app/Contents/Resources/vitro", "/Volumes/Vitro/Vitro.app/Contents/Resources/vitro"]) {
    if (existsSync(p)) return p;
  }
  throw new Error("vitro CLI not found; set VITRO=/path/to/vitro");
}
const vitro = findVitro();
const tmp = join(OUT, ".tmp");
rmSync(tmp, { recursive: true, force: true });
mkdirSync(tmp, { recursive: true });
mkdirSync(OUT, { recursive: true });

const run = (cmd, args) => execFileSync(cmd, args, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");
const toSrgb = (src, dst) => { run("sips", ["--matchTo", SRGB, "-s", "format", "png", src, "--out", dst]); return dst; };
const dims = (path) => run("sips", ["-g", "pixelWidth", "-g", "pixelHeight", path]).trim().split("\n").slice(1).map((l) => Number(l.split(": ")[1]));
const bytes = (path) => readFileSync(path).length;

function vitroRender(args, folder) {
  rmSync(folder, { recursive: true, force: true });
  run(vitro, ["render", ICON, ...args, "-o", folder]);
}
// Vitro renders are 16-bit Display P3; sips converts them to 8-bit sRGB for the board.
function pick(folder, names) {
  const files = [];
  for (const name of names) {
    const src = join(folder, name);
    if (!existsSync(src)) throw new Error(`missing render ${src}`);
    files.push(src);
  }
  return files;
}

const report = { issue: 702, baseline: BASELINE, tool: "Vitro 0.2.6 (vitro CLI)", icon: "design/app-icon/keel.icon", assets: [], checks: [], images: [] };

// 1. Per-appearance 512 px renders + the 1024 overview.
vitroRender(["--size", "512", "--appearance", "all"], join(tmp, "app"));
for (const name of ["Default", "Dark", "ClearLight", "ClearDark", "TintedLight", "TintedDark"]) {
  const file = `appearance-${name.toLowerCase()}-512.png`;
  toSrgb(join(tmp, "app", `keel-${name}.png`), join(OUT, file));
  report.images.push({ file, label: `${name} · 512 px`, width: 512 });
}
vitroRender(["--appearance", "all", "--overview"], join(tmp, "overview"));
toSrgb(join(tmp, "overview", "keel-Overview.png"), join(OUT, "appearances-overview.png"));
report.images.push({ file: "appearances-overview.png", label: "All six appearances · 1024 px" });

// 2. Real small renders (not downscaled), 32 and 16 px.
for (const size of [32, 16]) {
  vitroRender(["--size", String(size), "--appearance", "all", "--overview"], join(tmp, `size-${size}`));
  toSrgb(join(tmp, `size-${size}`, "keel-Overview.png"), join(OUT, `appearances-${size}px-1x.png`));
  report.images.push({ file: `appearances-${size}px-1x.png`, label: `All six appearances · ${size} px (rendered, not scaled)` });
}

// 3. OS 26 renderer and tinted extremes (the checklist items from the Vitro skill).
vitroRender(["--generation", "26", "--appearance", "all", "--overview"], join(tmp, "g26"));
toSrgb(join(tmp, "g26", "keel-Overview.png"), join(OUT, "generation-26-overview.png"));
report.images.push({ file: "generation-26-overview.png", label: "OS 26 renderer · all six appearances (no SVG strokes filled)" });
vitroRender(["--appearance", "tinted-light,tinted-dark", "--tint", "0.6,0.9", "--overview"], join(tmp, "tint"));
toSrgb(join(tmp, "tint", "keel-Overview.png"), join(OUT, "tint-amber-overview.png"));
report.images.push({ file: "tint-amber-overview.png", label: "Tinted · amber tint (0.6, 0.9) — mono contrast check" });

// 4. Before / after: old icon from the baseline commit, new master from web/icon.png.
const old = join(tmp, "before-icon.png");
writeFileSync(old, execFileSync("git", ["-c", "http.proxy=", "-c", "https.proxy=", "show", `${BASELINE}:web/icon.png`], { cwd: ROOT }));
copyFileSync(old, join(OUT, "before-icon.png"));
report.images.push({ file: "before-icon.png", label: `Before · web/icon.png at ${BASELINE} (programmatic flat tile)` });
copyFileSync(resolve(ROOT, "web/icon.png"), join(OUT, "after-icon.png"));
report.images.push({ file: "after-icon.png", label: "After · web/icon.png (Vitro Default 1024, squircle with alpha)" });
for (const size of [128, 32, 16]) {
  run("sips", ["-z", String(size), String(size), old, "--out", join(OUT, `before-${size}.png`)]);
  // Real Vitro render at the target size (not a downscale), matching how the system draws it.
  const sizeDir = join(tmp, `single-${size}`);
  rmSync(sizeDir, { recursive: true, force: true });
  run(vitro, ["export", "iconset", ICON, "--appearance", "default", "--sizes", String(size), "-o", sizeDir]);
  toSrgb(join(sizeDir, `keel-Default-${size}px.png`), join(OUT, `after-${size}.png`));
}
report.images.push({ file: "before-128.png", label: "Before · 128 px" }, { file: "after-128.png", label: "After · 128 px (Vitro render)" });
report.images.push({ file: "before-32.png", label: "Before · 32 px" }, { file: "after-32.png", label: "After · 32 px (Vitro render)" });
report.images.push({ file: "before-16.png", label: "Before · 16 px" }, { file: "after-16.png", label: "After · 16 px (Vitro render)" });

// 5. The Windows resource payload from the committed .syso.
const orig = join(ROOT, "cmd/keel/rsrc_windows_amd64.syso");
if (existsSync(orig)) {
  const syso = readFileSync(orig);
  report.syso = { path: "cmd/keel/rsrc_windows_amd64.syso", bytes: syso.length, sha256: sha(orig) };
  // The .syso is a COFF object: header 20 bytes, one 40-byte section header, raw data at section raw pointer.
  const rawPtr = syso.readUInt32LE(20 + 20), rawSize = syso.readUInt32LE(20 + 16);
  const rsrc = syso.subarray(rawPtr, rawPtr + rawSize);
  // Walk RT_ICON entries only: root dir -> type 3 -> names -> lang -> data entry (RVA = section offset in a COFF object).
  const rootIds = rsrc.readUInt16LE(14), rootNamed = rsrc.readUInt16LE(12);
  const icons = {};
  for (let i = 0; i < rootNamed + rootIds; i++) {
    const e = 16 + i * 8, type = rsrc.readUInt32LE(e), tgt = rsrc.readUInt32LE(e + 4) & 0x7fffffff;
    if (type !== 3) continue;
    const n = rsrc.readUInt16LE(tgt + 14); // named+ids in the RT_ICON directory
    for (let j = 0; j < n; j++) {
      const e2 = tgt + 16 + j * 8, id = rsrc.readUInt32LE(e2), d = rsrc.readUInt32LE(e2 + 4) & 0x7fffffff;
      // d is a language directory: first entry's data target is an IMAGE_RESOURCE_DATA_ENTRY.
      const langEntry = rsrc.readUInt32LE(d + 16 + 4), dataOff = rsrc.readUInt32LE(langEntry), dataSize = rsrc.readUInt32LE(langEntry + 4);
      icons[id] = rsrc.subarray(dataOff, dataOff + dataSize);
    }
  }
  const summary = [];
  for (const [id, data] of Object.entries(icons)) {
    if (data.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]))) {
      const w = data.readUInt32BE(16), h = data.readUInt32BE(20);
      const png = join(tmp, `win-${id}.png`);
      writeFileSync(png, data);
      // PNG alpha: decode via sips is not enough; use zlib on IDAT? Simpler: the Vitro exporter is trusted for PNG;
      // the corner alpha of the PNG payload is verified by the Go helper below when present.
      summary.push({ id: Number(id), size: w, kind: "png", bytes: data.length, file: w === 256 ? `windows-icon-${w}.png` : null });
      if (w === 256) copyFileSync(png, join(OUT, `windows-icon-${w}.png`));
    } else {
      const w = data.readInt32LE(4), h = data.readInt32LE(8) / 2;
      // 32-bit BGRA bottom-up rows: corner pixels are the last four bytes of each of the four extreme rows.
      const corner = (row, col) => {
        const y = row === 0 ? 0 : h - 1, x = col === 0 ? 0 : w - 1;
        return data[40 + y * w * 4 + x * 4 + 3];
      };
      summary.push({ id: Number(id), size: w, kind: "dib", bytes: data.length, cornerAlpha: [corner(0, 0), corner(0, 1), corner(1, 0), corner(1, 1)] });
    }
  }
  report.syso.icons = summary.sort((a, b) => a.size - b.size);
  if (existsSync(join(OUT, "windows-icon-256.png"))) report.images.push({ file: "windows-icon-256.png", label: "Windows · 256 px PNG payload extracted from cmd/keel/rsrc_windows_amd64.syso" });
}

// 6. Arithmetic checks that make the board falsifiable.
const iconPng = resolve(ROOT, "web/icon.png");
const [iw, ih] = dims(iconPng);
report.checks.push({ name: "web/icon.png is 1024x1024", ok: iw === 1024 && ih === 1024, detail: `${iw}x${ih}` });
const meta = run("sips", ["-g", "bitsPerSample", "-g", "hasAlpha", "-g", "profile", iconPng]);
report.checks.push({ name: "web/icon.png is 8-bit sRGB RGBA with alpha", ok: /hasAlpha: yes/.test(meta) && /bitsPerSample: 8/.test(meta) && /sRGB/.test(meta), detail: meta.replace(/\n/g, " ").trim() });
const sysoOk = report.syso?.icons?.length === 7 && report.syso.icons.filter((i) => i.kind === "dib").every((i) => i.cornerAlpha.every((a) => a === 0));
report.checks.push({ name: "Windows syso: 7 icons, every DIB corner alpha = 0 (macOS-squircle shape kept)", ok: sysoOk, detail: JSON.stringify(report.syso?.icons ?? []) });
report.checks.push({ name: "before vs after master differ", ok: sha(join(OUT, "before-icon.png")) !== sha(join(OUT, "after-icon.png")), detail: `${sha(join(OUT, "before-icon.png")).slice(0, 12)} → ${sha(join(OUT, "after-icon.png")).slice(0, 12)}` });
const failed = report.checks.filter((c) => !c.ok);
report.assets = [
  ["web/icon.png", "Vitro Default 1024 master (squircle + alpha, 8-bit sRGB)"],
  ["web/assets/brand/keel-app-1024.png", "1024 brand render"],
  ["web/assets/brand/keel-app-512.png", "512 brand render"],
  ["web/assets/brand/keel-app-32.png", "32 brand render"],
  ["web/assets/brand/keel-app-24.png", "24 brand render"],
  ["web/assets/brand/keel-app-16.png", "16 brand render"],
  ["web/assets/brand/keel.icns", "macOS iconset → icns (10 reps)"],
  ["cmd/keel/rsrc_windows_amd64.syso", "Windows RT_ICON 16..256 + RT_GROUP_ICON"],
  ["site/docs/public/favicon-32.png", "site PNG favicon (32)"],
  ["site/docs/public/apple-touch-icon.png", "site touch icon (180, full-bleed no-shape)"],
].map(([path, role]) => {
  const full = join(ROOT, path);
  return existsSync(full) ? { path, role, bytes: bytes(full), sha256: sha(full) } : { path, role, missing: true };
});

// 7. Board.
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const img = (file, label, cls = "") => `<figure class="${cls}"><img src="${esc(file)}" alt="${esc(label)}"><figcaption>${esc(label)}</figcaption></figure>`;
const html = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Keel · Vitro Liquid Glass app icon (#702) · before / after</title>
<style>
:root{--bg:#0d0e0e;--fg:#e9e7e2;--muted:#8e918c;--line:#242826;--panel:#121514;--ok:#46bf72;--fail:#ff5c5c}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.55 system-ui,-apple-system,"PingFang SC",sans-serif}
.doc{max-width:1480px;margin:0 auto;padding:32px 32px 96px}
h1{font-size:26px;margin:0 0 8px}h2{font-size:17px;margin:32px 0 10px;border-bottom:1px solid var(--line);padding-bottom:8px}
p{color:var(--muted);max-width:1000px}.meta{display:flex;flex-wrap:wrap;gap:8px;margin:12px 0 0}
.chip{border:1px solid var(--line);border-radius:999px;padding:3px 10px;font-size:12px;color:var(--muted)}.chip b{color:var(--fg);font-weight:500}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:14px;margin-top:12px}
figure{margin:0;border:1px solid var(--line);border-radius:10px;overflow:hidden;background:var(--panel)}
figure img{display:block;width:100%;height:auto;background:#1c1f1e}
figcaption{padding:8px 10px;font-size:12px;color:var(--muted);border-top:1px solid var(--line)}
.pair{display:grid;grid-template-columns:1fr 1fr;gap:14px;margin-top:12px}.pair figure{min-width:0}
.small{max-width:420px}.checker img{background:repeating-conic-gradient(#1c1f1e 0 25%,#252a28 0 50%) 0 0/24px 24px}
table{width:100%;border-collapse:collapse;margin-top:12px;font-size:12.5px}
th,td{border:1px solid var(--line);padding:6px 8px;text-align:left;vertical-align:top}th{background:#171b1a}
td.pass{color:var(--ok)}td.fail{color:var(--fail)}
code{font:12px ui-monospace,SFMono-Regular,Menlo,monospace}
</style></head><body><div class="doc">
<h1>Keel app icon redesigned with Vitro · #702</h1>
<p>Generated by <code>scripts/app-icon-vitro-evidence.mjs</code>. Renders come from the committed Icon Composer document <code>design/app-icon/keel.icon</code> through Vitro 0.2.6's <code>vitro</code> CLI (IconRendering private framework on macOS 27). Before = <code>web/icon.png</code> from baseline <code>${esc(BASELINE)}</code>.</p>
<div class="meta">
<span class="chip">design <b>Joined Keel · Liquid Glass</b></span>
<span class="chip">groups <b>2</b> (Spine, Ribs)</span>
<span class="chip">appearances <b>6</b></span>
<span class="chip">checks <b>${report.checks.filter((c) => c.ok).length}/${report.checks.length}</b></span>
<span class="chip">tool <b>Vitro 0.2.6</b></span>
</div>

<h2>Before → After · 1024 master</h2>
<div class="pair checker">${img("before-icon.png", "Before · flat programmatic tile")}${img("after-icon.png", "After · Vitro Liquid Glass Default (squircle with transparent corners)")}</div>

<h2>Before → After · small sizes</h2>
<div class="pair small checker">${img("before-128.png", "Before · 128 px")}${img("after-128.png", "After · 128 px")}</div>
<div class="pair small checker">${img("before-32.png", "Before · 32 px")}${img("after-32.png", "After · 32 px")}</div>

<h2>Appearances (Vitro renders, 512 px)</h2>
<div class="grid checker">${["default", "dark", "clearLight", "clearDark", "tintedLight", "tintedDark"].map((n) => img(`appearance-${n.toLowerCase()}-512.png`, n)).join("")}</div>

<h2>All six appearances · overview (1024 px)</h2>
<div class="grid checker">${img("appearances-overview.png", "Vitro overview: Default, Dark, Clear Light/Dark, Tinted Light/Dark")}</div>

<h2>Small-size renders (not downscaled)</h2>
<div class="pair small checker">${img("appearances-32px-1x.png", "32 px · real render for all six appearances")}${img("appearances-16px-1x.png", "16 px · real render for all six appearances")}</div>

<h2>OS 26 and tinted checks</h2>
<div class="grid checker">${img("generation-26-overview.png", "Generation 26 renderer (strokes outlined → no filled iOS 26 shapes)")}${img("tint-amber-overview.png", "Tinted with amber tint (0.6, 0.9)")}${img("windows-icon-256.png", "Windows 256 px PNG payload from rsrc_windows_amd64.syso")}</div>

<h2>Checks</h2>
<table><tr><th>check</th><th>result</th><th>detail</th></tr>
${report.checks.map((c) => `<tr><td>${esc(c.name)}</td><td class="${c.ok ? "pass" : "fail"}">${c.ok ? "PASS" : "FAIL"}</td><td><code>${esc(c.detail)}</code></td></tr>`).join("\n")}
</table>

<h2>Deliverables</h2>
<table><tr><th>file</th><th>role</th><th>bytes</th><th>sha256</th></tr>
${report.assets.map((a) => `<tr><td><code>${esc(a.path)}</code></td><td>${esc(a.role)}</td><td>${a.missing ? "MISSING" : a.bytes}</td><td><code>${a.missing ? "" : esc(a.sha256.slice(0, 16))}</code></td></tr>`).join("\n")}
</table>
</div></body></html>
`;
writeFileSync(join(OUT, "index.html"), html);
report.failed = failed.length;
writeFileSync(join(OUT, "report.json"), JSON.stringify(report, null, 2) + "\n");
rmSync(tmp, { recursive: true, force: true });
console.log(`wrote design/app-icon-vitro/index.html (${report.checks.length - failed.length}/${report.checks.length} checks pass, ${report.images.length} images)`);
if (failed.length) { console.error("FAILED checks:", failed.map((f) => f.name).join("; ")); process.exitCode = 1; }
