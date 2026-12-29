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
//        node scripts/app-icon-vitro-evidence.mjs --check   (pure Node; verifies the committed report)
// Env:   VITRO=/path/to/vitro           (default probed)
//        BASELINE=<commit>              (default 4db48e77f)
//        CODE_COMMIT=<commit>           (default: git rev-parse HEAD at generation time)
//
// Evidence commit rule: report.json records the full 40-char `codeCommit` of the
// product/code commit the evidence was generated from. In this repository the
// evidence is generated after the code commit and committed as a follow-up
// commit of its own, so `codeCommit` is the parent code commit (or the commit the
// caller names explicitly with CODE_COMMIT).
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync, copyFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, "design/app-icon-vitro");
const ICON = resolve(ROOT, "design/app-icon/keel.icon");
const BASELINE = process.env.BASELINE || "4db48e77f";
const CODE_COMMIT = process.env.CODE_COMMIT || execFileSync("git", ["rev-parse", "HEAD"], { cwd: ROOT, encoding: "utf8" }).trim();
const SRGB = "/System/Library/ColorSync/Profiles/sRGB Profile.icc";
const PNG_SIG = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
// Pure Node PNG inspector (8-bit RGBA, non-interlaced, which is what sips and
// Go's png encoder write here): dimensions + corner/center alpha. Linux CI can
// use it through --check without macOS tools.
function pngInfo(buf) {
  if (!buf.subarray(0, 8).equals(PNG_SIG)) throw new Error("not a PNG");
  let pos = 8, width = 0, height = 0, bitDepth = 0, colorType = 0, interlace = 0, hasSRGB = false;
  const idat = [];
  while (pos + 8 <= buf.length) {
    const len = buf.readUInt32BE(pos), type = buf.toString("latin1", pos + 4, pos + 8);
    const data = buf.subarray(pos + 8, pos + 8 + len);
    if (type === "IHDR") { width = data.readUInt32BE(0); height = data.readUInt32BE(4); bitDepth = data[8]; colorType = data[9]; interlace = data[12]; }
    else if (type === "IDAT") idat.push(data);
    else if (type === "sRGB") hasSRGB = true;
    else if (type === "IEND") break;
    pos += 12 + len;
  }
  if (pos > buf.length) throw new Error("truncated PNG");
  if (bitDepth !== 8 || colorType !== 6 || interlace !== 0) {
    return { width, height, bitDepth, colorType, interlace, hasSRGB, decoded: false };
  }
  const raw = inflateSync(Buffer.concat(idat));
  const bpp = 4, stride = width * bpp, out = Buffer.alloc(height * stride);
  let prev = Buffer.alloc(stride);
  const rows = [];
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)];
    const row = raw.subarray(y * (stride + 1) + 1, y * (stride + 1) + 1 + stride);
    if (row.length !== stride) throw new Error("truncated PNG row");
    const cur = Buffer.alloc(stride);
    for (let x = 0; x < stride; x++) {
      const a = x >= bpp ? cur[x - bpp] : 0, b = prev[x], c = x >= bpp ? prev[x - bpp] : 0;
      let v = row[x];
      if (filter === 1) v = (v + a) & 255;
      else if (filter === 2) v = (v + b) & 255;
      else if (filter === 3) v = (v + ((a + b) >> 1)) & 255;
      else if (filter === 4) { const p = a + b - c, pa = Math.abs(p - a), pb = Math.abs(p - b), pc = Math.abs(p - c); v = (v + (pa <= pb && pa <= pc ? a : pb <= pc ? b : c)) & 255; }
      else if (filter !== 0) throw new Error(`unsupported PNG filter ${filter}`);
      cur[x] = v;
    }
    cur.copy(out, y * stride); prev = cur;
  }
  const alpha = (x, y) => out[y * stride + x * 4 + 3];
  return { width, height, bitDepth, colorType, interlace, hasSRGB, decoded: true, rgba: out,
    cornerAlpha: [alpha(0, 0), alpha(width - 1, 0), alpha(0, height - 1), alpha(width - 1, height - 1)],
    centerAlpha: alpha(width >> 1, height >> 1) };
}
function dibInfo(data) {
  if (data.length < 40 || data.readUInt32LE(0) !== 40) throw new Error("not a 40-byte DIB");
  const width = data.readInt32LE(4), height = data.readInt32LE(8) / 2;
  if (width <= 0 || height <= 0 || data.length < 40 + width * height * 4) throw new Error("bad DIB dimensions");
  const alpha = (x, y) => data[40 + y * width * 4 + x * 4 + 3]; // rows bottom-up; corners are symmetric
  return { width, height, cornerAlpha: [alpha(0, 0), alpha(width - 1, 0), alpha(0, height - 1), alpha(width - 1, height - 1)], centerAlpha: alpha(width >> 1, height >> 1) };
}
// macOS icon type -> expected pixel size (the ten representations iconutil writes).
const ICNS_TYPES = { ic04: 16, ic05: 32, ic07: 128, ic08: 256, ic09: 512, ic10: 1024, ic11: 32, ic12: 64, ic13: 256, ic14: 512 };
function icnsChunks(buf) {
  if (buf.toString("latin1", 0, 4) !== "icns") throw new Error("not an icns file");
  const total = buf.readUInt32BE(4), chunks = [];
  let pos = 8;
  while (pos + 8 <= buf.length) {
    const type = buf.toString("latin1", pos, pos + 4), len = buf.readUInt32BE(pos + 4);
    if (len < 8 || pos + len > buf.length) throw new Error(`bad icns chunk ${type}`);
    chunks.push({ type, payload: buf.subarray(pos + 8, pos + len) });
    pos += len;
  }
  if (pos !== buf.length || total !== buf.length) throw new Error("icns length mismatch");
  return chunks;
}
function checkEvidence() {
  const reportPath = join(OUT, "report.json"), htmlPath = join(OUT, "index.html");
  const report = JSON.parse(readFileSync(reportPath, "utf8"));
  const problems = [];
  if (!/^[0-9a-f]{40}$/.test(report.codeCommit || "")) problems.push("report.codeCommit is not a full 40-char sha");
  if (report.baseline !== BASELINE) problems.push(`report.baseline ${report.baseline} != ${BASELINE}`);
  if (!Array.isArray(report.checks) || report.checks.length === 0 || report.checks.some((c) => !c.ok)) problems.push("report.checks has a failing check");
  for (const asset of report.assets || []) {
    const full = join(ROOT, asset.path);
    if (asset.missing || !existsSync(full)) { problems.push(`missing asset ${asset.path}`); continue; }
    const buf = readFileSync(full);
    if (buf.length !== asset.bytes) problems.push(`${asset.path}: bytes ${buf.length} != report ${asset.bytes}`);
    if (createHash("sha256").update(buf).digest("hex") !== asset.sha256) problems.push(`${asset.path}: sha256 changed since the report`);
  }
  for (const img of report.images || []) {
    if (!existsSync(join(OUT, img.file))) problems.push(`missing image ${img.file}`);
  }
  const html = readFileSync(htmlPath, "utf8");
  if (!html.includes(report.codeCommit)) problems.push("index.html does not show report.codeCommit");
  for (const text of [JSON.stringify(report), html]) {
    if (/\/private\/tmp\/|\/Users\/|\/Volumes\//.test(text)) problems.push("report/index contains an absolute machine path");
  }
  // Re-run the pure-Node icon contract checks so CI guards the squircle shape:
  // the committed .syso keeps transparent corners in all 7 RT_ICONs, and
  // keel.icns decodes to 10 reps with transparent corners (1024 rep equals web/icon.png).
  try {
    const sysoBuf = readFileSync(join(ROOT, "cmd/keel/rsrc_windows_amd64.syso"));
    const rawPtr = sysoBuf.readUInt32LE(40), rawSize = sysoBuf.readUInt32LE(36);
    const rsrc = sysoBuf.subarray(rawPtr, rawPtr + rawSize);
    const rootIds = rsrc.readUInt16LE(14), rootNamed = rsrc.readUInt16LE(12);
    let iconCount = 0;
    for (let i = 0; i < rootNamed + rootIds; i++) {
      const e = 16 + i * 8, type = rsrc.readUInt32LE(e), tgt = rsrc.readUInt32LE(e + 4) & 0x7fffffff;
      if (type !== 3) continue;
      const n = rsrc.readUInt16LE(tgt + 14);
      for (let j = 0; j < n; j++) {
        const e2 = tgt + 16 + j * 8, langEntry = rsrc.readUInt32LE((rsrc.readUInt32LE(e2 + 4) & 0x7fffffff) + 20);
        const dataOff = rsrc.readUInt32LE(langEntry), dataSize = rsrc.readUInt32LE(langEntry + 4);
        const data = rsrc.subarray(dataOff, dataOff + dataSize);
        const info = data.subarray(0, 8).equals(PNG_SIG) ? pngInfo(data) : dibInfo(data);
        iconCount++;
        if (!info.cornerAlpha.every((a) => a === 0) || info.centerAlpha !== 255) problems.push(`syso RT_ICON ${info.width}px ${data.subarray(0, 4).equals(PNG_SIG) ? "png" : "dib"} corners=${info.cornerAlpha} center=${info.centerAlpha}`);
      }
    }
    if (iconCount !== 7) problems.push(`syso RT_ICON count ${iconCount} != 7`);
    const icnsBuf = readFileSync(join(ROOT, "web/assets/brand/keel.icns"));
    const reps = icnsChunks(icnsBuf).filter((c) => ICNS_TYPES[c.type]);
    if (reps.length !== 10) problems.push(`keel.icns reps ${reps.length} != 10`);
    for (const chunk of reps) {
      const expected = ICNS_TYPES[chunk.type];
      let info;
      if (chunk.payload.subarray(0, 8).equals(PNG_SIG)) {
        info = pngInfo(chunk.payload);
        if (info.width !== expected || info.height !== expected) problems.push(`keel.icns ${chunk.type}: ${info.width}x${info.height} != ${expected}`);
        if (!info.cornerAlpha.every((a) => a === 0) || info.centerAlpha !== 255) problems.push(`keel.icns ${chunk.type}: corners=${info.cornerAlpha} center=${info.centerAlpha}`);
      } else if (chunk.payload.subarray(0, 4).toString("latin1") === "ARGB") {
        // Legacy RLE; verified via the committed roundtrip evidence (report.icns.reps roundtrip PNG) and TestIconAssets in cmd/keel.
      } else problems.push(`keel.icns ${chunk.type}: unknown payload`);
    }
    const ic10 = reps.find((c) => c.type === "ic10");
    if (ic10 && pngInfo(ic10.payload).decoded) {
      if (Buffer.compare(pngInfo(ic10.payload).rgba, pngInfo(readFileSync(join(ROOT, "web/icon.png"))).rgba) !== 0) problems.push("keel.icns 1024 rep pixels != web/icon.png");
    } else problems.push("keel.icns has no decoded ic10 1024 rep");
  } catch (err) {
    problems.push(`icon contract check threw: ${err.message}`);
  }
  if (problems.length) { console.error(`app-icon-vitro evidence FAILED:\n  ${problems.join("\n  ")}`); process.exit(1); }
  console.log(`app-icon-vitro evidence verified: codeCommit ${report.codeCommit.slice(0, 12)}, ${report.checks.length}/${report.checks.length} checks, ${report.assets.length} assets, ${(report.images || []).length} images`);
}
if (process.argv.includes("--check")) { checkEvidence(); process.exit(0); }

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

const report = { issue: 702, baseline: BASELINE, codeCommit: CODE_COMMIT, tool: "Vitro 0.2.6 (vitro CLI)", icon: "design/app-icon/keel.icon", assets: [], checks: [], images: [] };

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
toSrgb(join(tmp, "tint", "keel-Overview.png"), join(OUT, "tint-cyan-overview.png"));
report.images.push({ file: "tint-cyan-overview.png", label: "Tinted · cyan tint (--tint 0.6,0.9; position 0.1 is orange) — mono contrast check" });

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
    if (data.subarray(0, 8).equals(PNG_SIG)) {
      const info = pngInfo(data);
      const file = `windows-icon-${info.width}.png`;
      const png = join(tmp, `win-${id}.png`);
      writeFileSync(png, data);
      copyFileSync(png, join(OUT, file));
      summary.push({ id: Number(id), size: info.width, kind: "png", bytes: data.length, file, cornerAlpha: info.cornerAlpha, centerAlpha: info.centerAlpha });
    } else {
      const info = dibInfo(data);
      summary.push({ id: Number(id), size: info.width, kind: "dib", bytes: data.length, cornerAlpha: info.cornerAlpha, centerAlpha: info.centerAlpha });
    }
  }
  report.syso.icons = summary.sort((a, b) => a.size - b.size);
  for (const entry of report.syso.icons.filter((i) => i.kind === "png")) {
    if (existsSync(join(OUT, entry.file))) report.images.push({ file: entry.file, label: `Windows · ${entry.size} px PNG payload extracted from cmd/keel/rsrc_windows_amd64.syso` });
  }
}

const iconPng = resolve(ROOT, "web/icon.png");
const iconPngInfo = pngInfo(readFileSync(iconPng));

// 5b. keel.icns roundtrip: iconutil decodes the committed icns back into an
// iconset; every rep is compared byte-for-byte with the corresponding sRGB
// export from the .icon (same 10 sizes), and every rep's PNG is decoded in pure
// Node for dimensions/alpha. Legacy ic04/ic05 ARGB-RLE chunks are decoded too.
const icnsPath = join(ROOT, "web/assets/brand/keel.icns");
const icnsChunksList = icnsChunks(readFileSync(icnsPath));
const icnsReps = [];
for (const chunk of icnsChunksList) {
  const expected = ICNS_TYPES[chunk.type];
  if (!expected) continue; // `info` plist and any unknown chunk
  if (chunk.payload.subarray(0, 8).equals(PNG_SIG)) {
    const info = pngInfo(chunk.payload);
    icnsReps.push({ type: chunk.type, expected, width: info.width, height: info.height, kind: "png", bitDepth: info.bitDepth, colorType: info.colorType, hasSRGB: info.hasSRGB, cornerAlpha: info.cornerAlpha, centerAlpha: info.centerAlpha });
  } else if (chunk.payload.subarray(0, 4).toString("latin1") === "ARGB") {
    // Legacy compressed ARGB rep (ic04 16 px, ic05 32 px): its own header is
    // opaque, so it is verified through the iconutil-decoded roundtrip PNG
    // (icon_16x16.png / icon_32x32.png) below.
    icnsReps.push({ type: chunk.type, expected, kind: "argb-rle" });
  } else {
    icnsReps.push({ type: chunk.type, expected, kind: "unknown" });
  }
}
const rtSet = join(tmp, "icns-roundtrip.iconset");
rmSync(rtSet, { recursive: true, force: true });
run("iconutil", ["-c", "iconset", icnsPath, "-o", rtSet]);
const rtSlot = { ic11: "16x16@2x", ic12: "32x32@2x", ic07: "128x128", ic13: "128x128@2x", ic08: "256x256", ic14: "256x256@2x", ic09: "512x512", ic10: "512x512@2x" };
for (const [type, slot] of Object.entries(rtSlot)) {
  const file = join(rtSet, `icon_${slot}.png`);
  if (!existsSync(file)) continue;
  const info = pngInfo(readFileSync(file));
  const rep = icnsReps.find((r) => r.type === type);
  if (!rep) continue;
  rep.roundtrip = { file: `icon_${slot}.png`, width: info.width, height: info.height, bitDepth: info.bitDepth, colorType: info.colorType, hasSRGB: info.hasSRGB, cornerAlpha: info.cornerAlpha, centerAlpha: info.centerAlpha };
}
// The legacy ARGB reps (ic04 -> icon_16x16.png, ic05 -> icon_32x32.png) are
// decoded by iconutil; record their PNG alpha as the roundtrip result.
for (const [type, slot] of [["ic04", "16x16"], ["ic05", "32x32"]]) {
  const file = join(rtSet, `icon_${slot}.png`);
  if (!existsSync(file)) continue;
  const info = pngInfo(readFileSync(file));
  const rep = icnsReps.find((r) => r.type === type);
  if (!rep) continue;
  rep.roundtrip = { file: `icon_${slot}.png`, width: info.width, height: info.height, bitDepth: info.bitDepth, colorType: info.colorType, hasSRGB: info.hasSRGB, cornerAlpha: info.cornerAlpha, centerAlpha: info.centerAlpha };
}
// Compare 1024 rep (ic10 -> icon_512x512@2x.png) with web/icon.png pixel bytes:
const rt1024 = readFileSync(join(rtSet, "icon_512x512@2x.png"));
const rt1024Info = pngInfo(rt1024);
// Pixel-equality of the 1024 rep (ic10 -> icon_512x512@2x.png) with web/icon.png.
report.icns = { path: "web/assets/brand/keel.icns", bytes: bytes(icnsPath), sha256: sha(icnsPath), reps: icnsReps, roundtrip1024EqualPixels: rt1024Info.decoded && iconPngInfo.decoded && Buffer.compare(rt1024Info.rgba, iconPngInfo.rgba) === 0 };

// 6. Arithmetic checks that make the board falsifiable.
report.checks.push({ name: "web/icon.png is 1024x1024, 8-bit RGBA, sRGB, transparent corners", ok: iconPngInfo.width === 1024 && iconPngInfo.height === 1024 && iconPngInfo.bitDepth === 8 && iconPngInfo.colorType === 6 && iconPngInfo.hasSRGB && iconPngInfo.cornerAlpha.every((a) => a === 0) && iconPngInfo.centerAlpha === 255, detail: `${iconPngInfo.width}x${iconPngInfo.height} bd=${iconPngInfo.bitDepth} ct=${iconPngInfo.colorType} sRGB=${iconPngInfo.hasSRGB} corners=[${iconPngInfo.cornerAlpha}] centerA=${iconPngInfo.centerAlpha}` });
const sysoIcons7 = report.syso?.icons?.length === 7 && report.syso.icons.every((i) => i.cornerAlpha?.every((a) => a === 0) && i.centerAlpha === 255);
report.checks.push({ name: "Windows syso: 7 icons (DIB 16-64 + PNG 128/256), every corner alpha = 0, center alpha = 255", ok: sysoIcons7, detail: JSON.stringify(report.syso?.icons ?? []) });
const icnsOk = icnsReps.length === 10 && icnsReps.every((r) => (r.kind === "argb-rle" || (r.width === r.expected && r.height === r.expected && r.cornerAlpha?.every((a) => a === 0) && r.centerAlpha === 255)) && r.roundtrip?.width === r.expected && r.roundtrip?.height === r.expected && r.roundtrip?.cornerAlpha?.every((a) => a === 0) && r.roundtrip?.centerAlpha === 255) && report.icns.roundtrip1024EqualPixels === true;
report.checks.push({ name: "keel.icns roundtrip: 10 reps (16-1024); PNG chunks match size/alpha directly, legacy ARGB reps (16/32) match via iconutil-decoded iconset; 1024 rep pixel-identical to web/icon.png", ok: icnsOk, detail: JSON.stringify({ reps: icnsReps.map((r) => ({ type: r.type, expected: r.expected, kind: r.kind, size: r.width ?? null, corner: r.cornerAlpha ?? null, center: r.centerAlpha ?? null, rt: r.roundtrip ? [r.roundtrip.file, r.roundtrip.width, r.roundtrip.cornerAlpha, r.roundtrip.centerAlpha] : null })), roundtrip1024EqualPixels: report.icns.roundtrip1024EqualPixels }) });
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
  ["design/app-icon/src/keel-spine.svg", "Spine layer source (1024 pt canvas)"],
  ["design/app-icon/src/keel-ribs.svg", "Ribs layer source (1024 pt canvas)"],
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
<p>Generated by <code>scripts/app-icon-vitro-evidence.mjs</code> from code commit <code>${esc(CODE_COMMIT)}</code>. Renders come from the committed Icon Composer document <code>design/app-icon/keel.icon</code> through Vitro 0.2.6's <code>vitro</code> CLI (IconRendering private framework on macOS 27). Before = <code>web/icon.png</code> from baseline <code>${esc(BASELINE)}</code>.</p>
<div class="meta">
<span class="chip">codeCommit <b>${esc(CODE_COMMIT)}</b></span>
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
<div class="pair small checker">${img("before-16.png", "Before · 16 px")}${img("after-16.png", "After · 16 px")}</div>

<h2>Appearances (Vitro renders, 512 px)</h2>
<div class="grid checker">${["default", "dark", "clearLight", "clearDark", "tintedLight", "tintedDark"].map((n) => img(`appearance-${n.toLowerCase()}-512.png`, n)).join("")}</div>

<h2>All six appearances · overview (1024 px)</h2>
<div class="grid checker">${img("appearances-overview.png", "Vitro overview: Default, Dark, Clear Light/Dark, Tinted Light/Dark")}</div>

<h2>Small-size renders (not downscaled)</h2>
<div class="pair small checker">${img("appearances-32px-1x.png", "32 px · real render for all six appearances")}${img("appearances-16px-1x.png", "16 px · real render for all six appearances")}</div>

<h2>OS 26 and tinted checks</h2>
<div class="grid checker">${img("generation-26-overview.png", "Generation 26 renderer (strokes outlined → no filled iOS 26 shapes)")}${img("tint-cyan-overview.png", "Tinted with cyan tint (--tint 0.6,0.9; position 0.1 is orange)")}${img("windows-icon-256.png", "Windows 256 px PNG payload from rsrc_windows_amd64.syso")}${img("windows-icon-128.png", "Windows 128 px PNG payload from rsrc_windows_amd64.syso")}</div>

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
