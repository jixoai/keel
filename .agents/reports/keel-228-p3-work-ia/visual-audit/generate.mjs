#!/usr/bin/env node
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const worktree = resolve(process.argv[2] ?? "");
if (!process.argv[2]) throw new Error("Usage: node generate.mjs <absolute-worktree-path>");
const reportDir = dirname(fileURLToPath(import.meta.url));
const coverage = JSON.parse(readFileSync(join(reportDir, "coverage.json"), "utf8"));
const visualBase = process.env.VISUAL_BASE ?? "origin/main";
// Three-dot: the PR's own files. The branch may sit behind an advanced
// origin/main (here #295), and a two-dot diff would then list that base's
// unrelated deletions as changes to cover.
const changed = new Set(execFileSync("git", ["-C", worktree, "diff", `${visualBase}...HEAD`, "--name-only"], { encoding: "utf8" }).trim().split("\n").filter((file) => file && !file.startsWith(".agents/reports/")));
for (const file of execFileSync("git", ["-C", worktree, "ls-files", "--others", "--exclude-standard"], { encoding: "utf8" }).trim().split("\n").filter(Boolean)) {
  if (!file.startsWith(".artifacts/") && !file.startsWith(".agents/reports/")) changed.add(file);
}
const listed = new Set([
  ...coverage.visualPairs.map(({ file }) => file),
  ...coverage.exemptions.map(({ file }) => file),
]);
const missing = [...changed].filter((file) => !listed.has(file));
const stale = [...listed].filter((file) => !changed.has(file));
if (missing.length || stale.length) throw new Error(`Coverage mismatch. Missing: ${missing.join(", ") || "none"}; stale: ${stale.join(", ") || "none"}`);

// 在解压后的像素上验图，不能把压缩流字节非零当作画面非空。
function pixelFacts(bytes, image) {
  const width = bytes.readUInt32BE(16);
  const height = bytes.readUInt32BE(20);
  const channels = bytes[25] === 2 ? 3 : bytes[25] === 6 ? 4 : 0;
  if (bytes[24] !== 8 || !channels || bytes[26] !== 0 || bytes[27] !== 0 || bytes[28] !== 0) {
    throw new Error(`Pixel validation requires non-interlaced 8-bit RGB/RGBA PNG: ${image}`);
  }
  const chunks = [];
  let ended = false;
  for (let offset = 8; offset + 12 <= bytes.length;) {
    const length = bytes.readUInt32BE(offset);
    const end = offset + 12 + length;
    if (end > bytes.length) throw new Error(`Truncated PNG chunk: ${image}`);
    const type = bytes.toString("ascii", offset + 4, offset + 8);
    if (type === "IDAT") chunks.push(bytes.subarray(offset + 8, offset + 8 + length));
    if (type === "IEND") { ended = true; break; }
    offset = end;
  }
  if (!ended || !chunks.length) throw new Error(`Incomplete PNG: ${image}`);
  const stride = width * channels;
  const expected = height * (stride + 1);
  const raw = inflateSync(Buffer.concat(chunks), { maxOutputLength: expected });
  if (raw.length !== expected) throw new Error(`Unexpected decoded PNG length: ${image}`);
  const paeth = (a, b, c) => {
    const p = a + b - c;
    const da = Math.abs(p - a), db = Math.abs(p - b), dc = Math.abs(p - c);
    return da <= db && da <= dc ? a : db <= dc ? b : c;
  };
  let previous = new Uint8Array(stride);
  const histogram = new Uint32Array(4096);
  let sum = 0, squareSum = 0, nonblack = 0, nonwhite = 0;
  for (let y = 0; y < height; y++) {
    const start = y * (stride + 1);
    const filter = raw[start];
    if (filter > 4) throw new Error(`Unsupported PNG filter ${filter}: ${image}`);
    const row = new Uint8Array(stride);
    for (let x = 0; x < stride; x++) {
      const left = x >= channels ? row[x - channels] : 0;
      const up = previous[x];
      const upperLeft = x >= channels ? previous[x - channels] : 0;
      const prediction = filter === 0 ? 0 : filter === 1 ? left : filter === 2 ? up : filter === 3 ? Math.floor((left + up) / 2) : paeth(left, up, upperLeft);
      row[x] = (raw[start + 1 + x] + prediction) & 255;
    }
    for (let x = 0; x < stride; x += channels) {
      const alpha = channels === 4 ? row[x + 3] / 255 : 1;
      const r = Math.round(row[x] * alpha + 255 * (1 - alpha));
      const g = Math.round(row[x + 1] * alpha + 255 * (1 - alpha));
      const b = Math.round(row[x + 2] * alpha + 255 * (1 - alpha));
      const luminance = (r + g + b) / 3;
      sum += luminance;
      squareSum += luminance * luminance;
      if (Math.max(r, g, b) > 8) nonblack++;
      if (Math.min(r, g, b) < 247) nonwhite++;
      histogram[((r >> 4) << 8) | ((g >> 4) << 4) | (b >> 4)]++;
    }
    previous = row;
  }
  const pixels = width * height;
  const contrast = Math.sqrt(Math.max(0, squareSum / pixels - (sum / pixels) ** 2));
  const colors = histogram.filter((count) => count > 0).length;
  const dominant = Math.max(...histogram) / pixels;
  const facts = { contrast, colors, dominant, nonblack: nonblack / pixels, nonwhite: nonwhite / pixels };
  if (facts.nonblack < 0.01 || facts.nonwhite < 0.01 || dominant > 0.995 || contrast < 2 || colors < 8) {
    throw new Error(`Blank/black/uniform screenshot rejected: ${image} ${JSON.stringify(facts)}`);
  }
  return facts;
}

const imageFacts = new Map();
for (const pair of coverage.visualPairs) {
  const paths = [pair.before, ...pair.after];
  const hashes = new Set();
  for (const image of paths) {
    const absolute = join(reportDir, image);
    const bytes = readFileSync(absolute);
    const stat = statSync(absolute);
    if (bytes[0] !== 0x89 || bytes.toString("ascii", 1, 4) !== "PNG" || bytes[4] !== 0x0d || bytes[5] !== 0x0a || bytes[6] !== 0x1a || bytes[7] !== 0x0a) throw new Error(`Not a PNG: ${image}`);
    const width = bytes.readUInt32BE(16);
    const height = bytes.readUInt32BE(20);
    if (width !== 1280 || height !== 900 || stat.size < 10_000) throw new Error(`Unexpected screenshot dimensions/size: ${image} ${width}x${height}, ${stat.size} bytes`);
    const hash = createHash("sha256").update(bytes).digest("hex");
    hashes.add(hash);
    if (!imageFacts.has(image)) imageFacts.set(image, { width, height, size: stat.size, hash, ...pixelFacts(bytes, image) });
  }
  if (hashes.size !== paths.length) throw new Error(`Duplicate screenshots in visual pair: ${pair.file}`);
}
// Axis-C evidence covers the four required viewport widths (plus the earlier
// 1280 desktop captures): 375/390/768/1280/1440 at their captured heights.
const AXIS_C_SIZES = new Set(["375x812", "390x844", "768x1024", "1280x900", "1440x900"]);
for (const { image } of coverage.axisCCaptures ?? []) {
  const absolute = join(reportDir, image);
  const bytes = readFileSync(absolute);
  const stat = statSync(absolute);
  if (bytes[0] !== 0x89 || bytes.toString("ascii", 1, 4) !== "PNG" || bytes[4] !== 0x0d || bytes[5] !== 0x0a || bytes[6] !== 0x1a || bytes[7] !== 0x0a) throw new Error(`Not a PNG: ${image}`);
  const width = bytes.readUInt32BE(16);
  const height = bytes.readUInt32BE(20);
  if (!AXIS_C_SIZES.has(`${width}x${height}`) || stat.size < 10_000) throw new Error(`Unexpected Axis-C screenshot dimensions/size: ${image} ${width}x${height}, ${stat.size} bytes`);
  const hash = createHash("sha256").update(bytes).digest("hex");
  imageFacts.set(image, { width, height, size: stat.size, hash, ...pixelFacts(bytes, image) });
}

const escape = (value) => String(value ?? "").replace(/[&<>\"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", "\"": "&quot;" })[char]);
const visualRows = coverage.visualPairs.map((pair) => `<tr><td><code>${escape(pair.file)}</code></td><td>${escape(pair.reason)}</td><td>before + ${pair.after.map(escape).join(", ")}</td></tr>`).join("\n");
const exemptionRows = coverage.exemptions.map((item) => `<tr><td><code>${escape(item.file)}</code></td><td>${item.type}</td><td>${escape(item.proof)}</td><td>实现方 ${escape(coverage.date)}</td></tr>`).join("\n");
const imageCards = coverage.visualPairs.map((pair) => `<article><h3>${escape(pair.file)}</h3><p>${escape(pair.reason)}</p><div class="pair"><figure><img src="${escape(pair.before)}" alt="before ${escape(pair.file)}"><figcaption>Before · ${escape(pair.before)}</figcaption></figure>${pair.after.map((image) => `<figure><img src="${escape(image)}" alt="after ${escape(pair.file)}"><figcaption>After · ${escape(image)}</figcaption></figure>`).join("")}</div></article>`).join("\n");
const evidenceRows = [...imageFacts.entries()].map(([path, facts]) => `<tr><td><code>${escape(path)}</code></td><td>${facts.width}×${facts.height}</td><td>${facts.size.toLocaleString("en-US")} bytes</td><td>${facts.colors} 色桶 · σ ${facts.contrast.toFixed(2)} · 主色 ${(facts.dominant * 100).toFixed(2)}%</td><td><code>${facts.hash.slice(0, 16)}…</code></td></tr>`).join("\n");
const axisCCards = (coverage.axisCCaptures ?? []).map(({ image, label }) => `<figure><img src="${escape(image)}" alt="${escape(label)}"><figcaption>${escape(label)} · ${escape(image)}</figcaption></figure>`).join("\n");
const frozenSha = execFileSync("git", ["-C", worktree, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const baseSha = execFileSync("git", ["-C", worktree, "rev-parse", process.env.VISUAL_BASE ?? "origin/main"], { encoding: "utf8" }).trim();
const html = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${escape(coverage.title)}</title><style>
:root{font:15px/1.6 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;color:#172033;background:#f5f7fa}*{box-sizing:border-box}body{margin:0;padding:36px max(20px,calc((100vw - 1180px)/2)) 64px}h1{font-size:27px;margin:0 0 8px}h2{font-size:20px;margin:36px 0 12px}h3{font-size:17px;margin:0}.meta,.sub{color:#586579;font-size:13px}.status{display:inline-block;padding:4px 10px;background:#d1fae5;color:#065f46;border-radius:999px;font:700 12px ui-monospace,monospace}.card,article{background:#fff;border:1px solid #dce3ed;border-radius:14px;padding:18px;margin-top:16px}.pair{display:grid;grid-template-columns:repeat(auto-fit,minmax(300px,1fr));gap:14px;margin-top:16px}figure{margin:0;border:1px solid #dce3ed;border-radius:10px;padding:8px;background:#fafbfd}img{display:block;width:100%;height:auto;border-radius:6px}figcaption{font-size:12px;color:#586579;margin:7px 2px 1px}table{width:100%;border-collapse:collapse;background:white;font-size:13px}th,td{padding:9px 10px;border:1px solid #dce3ed;vertical-align:top;text-align:left}th{background:#eef2f7}code{font:12px ui-monospace,monospace;overflow-wrap:anywhere}.exempt{margin-top:20px}.ok{font-weight:700;color:#047857}@media(max-width:650px){body{padding:22px 12px 40px}.pair{grid-template-columns:1fr}h1{font-size:22px}}
</style><body><h1>${escape(coverage.title)}</h1><p class="meta">冻结代码 SHA：${escape(frozenSha)} · 比较基线：${escape(baseSha)} · ${escape(coverage.date)} · 截图 375×812 / 390×844 / 768×1024 / 1280×900 / 1440×900 RGB/DPR 1</p><p><span class="status">UNCOVERED=0</span> · ${listed.size} 个改动文件：${coverage.visualPairs.length} 个视觉文件配对，${coverage.exemptions.length} 个显式豁免。${coverage.scrollAssertionsSummary ? ` · 滚动断言 <span class="ok">${coverage.scrollAssertionsSummary.passed}/${coverage.scrollAssertionsSummary.total} PASS</span>（scroll-assertions.json）` : ""}</p>
<h2>Before / After 视觉对照</h2>${imageCards}<section class="card"><h2>Axis-C 复核截图（${(coverage.axisCCaptures ?? []).length}）</h2><div class="pair">${axisCCards}</div></section><section class="card"><h2>文件 → 页面 / 状态覆盖表</h2><table><thead><tr><th>改动文件</th><th>覆盖点</th><th>图像证据</th></tr></thead><tbody>${visualRows}</tbody></table><div class="exempt"><h3>无视觉面豁免登记（类型 1：测试 / 工具 / 配置 / 数据契约）</h3><table><thead><tr><th>改动文件</th><th>类型</th><th>证明</th><th>登记人 + 日期</th></tr></thead><tbody>${exemptionRows}</tbody></table></div></section>
<section class="card"><h2>图像完整性摘要</h2><p class="sub">脚本检查：PNG 签名、完整 IDAT 解压与行滤波还原、viewport 尺寸、每组 SHA-256 唯一，以及实际像素的非黑/非白比例、主色占比、色桶数量和亮度标准差；拒收黑图、空白图与近似纯色帧。实际浏览器状态判读仍需独立视觉复核。</p><table><thead><tr><th>图像</th><th>尺寸</th><th>字节</th><th>解码像素健全性</th><th>SHA-256 前缀</th></tr></thead><tbody>${evidenceRows}</tbody></table></section><p class="sub">本报告由 visual-audit/generate.mjs 根据 coverage.json 与当前 git 工作树改动自动生成；报告与截图位于忽略目录，不进入代码提交。</p></body></html>`;
const out = join(reportDir, "report.html");
writeFileSync(out, html);
console.log(`visual audit: ${listed.size} changed files; ${coverage.visualPairs.length} paired visual files; ${coverage.exemptions.length} type-1 exemptions; UNCOVERED=0; ${imageFacts.size} images validated; ${out}`);
