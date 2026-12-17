#!/usr/bin/env node
// Evidence capture for feat-components-preview-p1-coverage (#433).
//
// Packages the standalone `web/kit` ComponentsPreview app (`nsh package
// --target web`) and captures the three new P1 kit entries (NumberInput,
// PasswordInput, Status) across every supported variant/state at 1280x800 and
// 390x844 in dark and light, plus browser interaction checks for stepping and
// the password eye. The coverage figures are read from the real inventory
// (`web/kit/preview/shadcn-nsh-coverage.md`) and cross-checked against every
// row in its table; nothing is copied from a previous run.
//
// Usage:
//   cd web/kit && nsh package --target web -o /tmp/keel433-p1-preview
//   node openspec/changes/feat-components-preview-p1-coverage/evidence/capture.mjs \
//     --dist /tmp/keel433-p1-preview/KitGallery --run-id <run-id>
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createServer } from "node:http";
import net from "node:net";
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
const DIST = path.resolve(arg("dist", "/tmp/keel433-p1-preview/KitGallery"));
const RUN_ID = arg("run-id", "20261217-p1-coverage");
if (!fs.existsSync(path.join(DIST, "index.html"))) {
  console.error(`missing packaged preview index.html: ${DIST}`);
  process.exit(2);
}
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "screenshots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const EVIDENCE_DIR = "openspec/changes/feat-components-preview-p1-coverage/evidence";
const SOURCE_DIRTY = execFileSync("git", [
  "-C", ROOT, "status", "--porcelain", "--untracked-files=all", "--",
  ".", `:(exclude)${EVIDENCE_DIR}`,
], { encoding: "utf8" }).trim().length > 0;

const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const shaFile = (file) => sha256(fs.readFileSync(file));
const git = (cmdArgs) => execFileSync("git", ["-C", ROOT, ...cmdArgs], { encoding: "utf8" }).trim();
const dirHash = (dir) => {
  const hash = createHash("sha256");
  const walk = (current) => {
    for (const entry of fs.readdirSync(current, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const full = path.join(current, entry.name);
      if (entry.isDirectory()) walk(full);
      else {
        hash.update(path.relative(dir, full));
        hash.update("\0");
        hash.update(fs.readFileSync(full));
        hash.update("\0");
      }
    }
  };
  walk(dir);
  return hash.digest("hex");
};

const SOURCE_FILES = [
  "web/src/ui/kit/components/number-input.tsx",
  "web/src/ui/kit/components/password-input.tsx",
  "web/src/ui/kit/components/status.tsx",
  "web/src/ui/kit/components/index.ts",
  "web/src/ui/kit/components/input-group.tsx",
  "web/src/ui/icons.tsx",
  "web/kit/kit-manifest.tsx",
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/preview/shadcn-nsh-coverage.md",
  "web/kit/kit-registry.generated.tsx",
  "web/kit/preview/preview-registry.generated.tsx",
];

// The supported matrix this run must prove. A combination the manifest stops
// rendering (or a state it stops supporting) fails its check and is counted in
// `uncovered`, so a shrunken matrix cannot silently pass.
const ENTRIES = [
  { id: "NumberInput", variants: ["pair", "split"], states: ["default", "disabled", "error", "empty"] },
  { id: "PasswordInput", variants: ["masked", "visible"], states: ["default", "disabled", "error", "empty"] },
  { id: "Status", variants: ["neutral", "primary", "success", "warning", "destructive", "info"], states: ["default", "empty"] },
];
const VIEWPORTS = [{ name: "1280x800", width: 1280, height: 800 }, { name: "390x844", width: 390, height: 844 }];
const THEMES = ["dark", "light"];
const STATUS_LABELS = { neutral: "空闲", primary: "同步中", success: "运行中", warning: "降级", destructive: "失败", info: "说明" };
const COMBOS = ENTRIES.reduce((total, entry) => total + entry.variants.length * entry.states.length, 0);
const EXPECTED_SHOTS = COMBOS * VIEWPORTS.length * THEMES.length;

// ---------------------------------------------------------------------------
// Coverage inventory: derived from the real table, not from constants.

const coveragePath = path.join(ROOT, "web/kit/preview/shadcn-nsh-coverage.md");
const coverageMd = fs.readFileSync(coveragePath, "utf8");
const coverageLines = coverageMd.split("\n");
const coveredRow = (label) => {
  const match = new RegExp(`^\\|\\s*${label}\\s*\\|\\s*(\\d+)\\s*\\|`, "m").exec(coverageMd);
  return match ? Number(match[1]) : null;
};
const declared = {
  covered: coveredRow("covered"),
  pageFitted: coveredRow("page-fitted"),
  missing: coveredRow("missing"),
  total: (() => {
    const match = /^\|\s*\*\*total\*\*\s*\|\s*\*\*(\d+)\*\*\s*\|/m.exec(coverageMd);
    return match ? Number(match[1]) : null;
  })(),
};
const rows = [];
for (const line of coverageLines) {
  if (!line.startsWith("| ") || line.startsWith("| slug ") || line.startsWith("|---")) continue;
  const cells = line.split("|").map((cell) => cell.trim());
  if (cells.length < 8) continue;
  const [slug, title, status, evidence, priority] = cells.slice(1);
  if (!/^(covered|page-fitted|missing)$/.test(status)) continue;
  rows.push({ slug, title, status, evidence, priority });
}
const counted = {
  covered: rows.filter((row) => row.status === "covered").length,
  pageFitted: rows.filter((row) => row.status === "page-fitted").length,
  missing: rows.filter((row) => row.status === "missing").length,
  total: rows.length,
};
const p1Match = /^- \*\*P1 \((\d+)\)\*\*:([\s\S]*?)(?=^- \*\*P2 )/m.exec(coverageMd);
const p1Count = p1Match ? Number(p1Match[1]) : null;
const p1Slugs = p1Match ? [...p1Match[2].matchAll(/`([a-z0-9-]+)`/g)].map((match) => match[1]) : [];

const coverage = {
  source: "web/kit/preview/shadcn-nsh-coverage.md",
  declared,
  counted,
  p1: p1Count,
  p1Slugs,
  rows: Object.fromEntries(rows.filter((row) => ["number-input", "password-input", "status"].includes(row.slug)).map((row) => [row.slug, row])),
};

// A file:line citation is evidence only when the cited line carries the
// export. Read the file and check, instead of trusting the table's prose.
const lineAt = (relative, line) => {
  const file = path.join(ROOT, relative);
  if (!fs.existsSync(file)) return null;
  const lines = fs.readFileSync(file, "utf8").split("\n");
  return lines[line - 1] ?? null;
};
const citation = (slug, relative, name) => {
  const row = coverage.rows[slug];
  const full = row ? new RegExp(`${relative.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}:(\\d+)`).exec(row.evidence) : null;
  if (!full) return { slug, relative, name, found: false, detail: "no file:line in evidence" };
  const lines = [Number(full[1])];
  // The row may name a second export on the same file with a `:line` shorthand.
  const tail = row.evidence.slice(full.index + full[0].length);
  for (const match of tail.matchAll(/:(\d+)/g)) lines.push(Number(match[1]));
  const cited = lines.map((line) => ({ line, source: lineAt(relative, line) }));
  const hit = cited.find(({ source }) => source && source.includes(`export function ${name}`));
  return { slug, relative, name, found: Boolean(hit), line: (hit ?? cited[0]).line, source: hit ? hit.source.trim() : cited[0].source ? cited[0].source.trim() : null, detail: hit ? undefined : "cited lines do not export this name" };
};
const citations = [
  citation("number-input", "web/src/ui/kit/components/number-input.tsx", "NumberInput"),
  citation("password-input", "web/src/ui/kit/components/password-input.tsx", "PasswordInput"),
  citation("password-input", "web/src/ui/kit/components/password-input.tsx", "PasswordInputToggle"),
  citation("status", "web/src/ui/kit/components/status.tsx", "Status"),
];

const loadPlaywright = () => {
  const require = createRequire(import.meta.url);
  const candidates = [
    process.env.PLAYWRIGHT_CORE,
    "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core/index.mjs",
    "playwright-core",
  ].filter(Boolean);
  for (const candidate of candidates) {
    try { return require(candidate); } catch { /* next */ }
  }
  throw new Error("playwright-core not found; set PLAYWRIGHT_CORE");
};
const { chromium } = loadPlaywright();
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const MIME = { ".html": "text/html; charset=utf-8", ".js": "application/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2" };
const server = createServer((req, res) => {
  try {
    const pathname = decodeURIComponent(new URL(req.url, "http://local").pathname);
    const rel = pathname === "/" ? "index.html" : pathname.replace(/^\//, "");
    const file = path.join(DIST, rel);
    if (!file.startsWith(DIST + path.sep) && file !== path.join(DIST, "index.html")) throw new Error("path");
    const target = fs.existsSync(file) && fs.statSync(file).isFile() ? file : path.join(DIST, "index.html");
    res.setHeader("Content-Type", MIME[path.extname(target)] ?? "application/octet-stream");
    res.end(fs.readFileSync(target));
  } catch {
    res.statusCode = 404;
    res.end("not found");
  }
});
// The task's port policy: local captures bind an empty port from 13600-13799
// (the worktrees' 13691/13724/13725 are other agents' and are skipped by the
// bind probe), never an ephemeral port outside the reserved range.
const PORT_RANGE_START = 13600;
const PORT_RANGE_END = 13799;
const listenOnFreePort = async (app) => {
  for (let port = PORT_RANGE_START; port <= PORT_RANGE_END; port++) {
    const free = await new Promise((resolve) => {
      const probe = net.createServer();
      probe.once("error", () => resolve(false));
      probe.listen(port, "127.0.0.1", () => probe.close(() => resolve(true)));
    });
    if (!free) continue;
    try {
      await new Promise((resolve, reject) => {
        app.once("error", reject);
        app.listen(port, "127.0.0.1", resolve);
      });
      return port;
    } catch {
      // Another process took it between the probe and the bind: next port.
    }
  }
  throw new Error(`no free port in ${PORT_RANGE_START}-${PORT_RANGE_END}`);
};
const PORT = await listenOnFreePort(server);
const BASE = `http://127.0.0.1:${PORT}/`;
const report = {
  schemaVersion: 1,
  issue: "jixoai/keel#433",
  change: "feat-components-preview-p1-coverage",
  runId: RUN_ID,
  generatedAt: new Date().toISOString(),
  sourceCommit: git(["rev-parse", "HEAD"]),
  sourceDirty: SOURCE_DIRTY,
  sourceHashes: Object.fromEntries(SOURCE_FILES.map((file) => [file, shaFile(path.join(ROOT, file))])),
  package: {
    path: DIST,
    indexSha256: shaFile(path.join(DIST, "index.html")),
    packageSha256: dirHash(DIST),
  },
  viewports: VIEWPORTS,
  themes: THEMES,
  entries: ENTRIES,
  coverage,
  citations,
  checks: [],
  shots: [],
  interactions: {},
  errors: [],
  uncovered: 0,
  cleanup: {},
};
const check = (name, pass, detail) => {
  report.checks.push({ name, pass: Boolean(pass), detail });
  if (!pass) console.error("FAIL", name, detail);
};
const esc = (value) => String(value).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
const rgbBrightness = (color) => {
  const match = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color || "");
  if (!match) return null;
  return Math.round((Number(match[1]) + Number(match[2]) + Number(match[3])) / 3);
};

// Coverage assertions over the real inventory.
check(`coverage: rows sum to total (${counted.covered}+${counted.pageFitted}+${counted.missing}=${counted.total})`, counted.covered + counted.pageFitted + counted.missing === counted.total, JSON.stringify(counted));
for (const key of ["covered", "pageFitted", "missing", "total"]) {
  check(`coverage: declared ${key}=${declared[key]} matches rows ${counted[key]}`, declared[key] === counted[key], `declared=${declared[key]} rows=${counted[key]}`);
}
check(`coverage: P1 count ${p1Count} matches its ${p1Slugs.length} listed slugs`, p1Count === p1Slugs.length, p1Slugs.join(","));
for (const slug of ["number-input", "password-input", "status"]) {
  const row = coverage.rows[slug];
  check(`coverage: ${slug} row is covered`, row?.status === "covered", row ? row.status : "missing row");
}
for (const item of citations) {
  check(`coverage: ${item.slug} citation ${item.relative}:${item.line ?? "?"} exports ${item.name}`, item.found, item.source ?? item.detail);
}

const browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
try {
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      for (const entry of ENTRIES) {
        for (const variant of entry.variants) {
          for (const state of entry.states) {
            const key = `${viewport.name}-${theme}-${entry.id}-${variant}-${state}`;
            const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: 1, colorScheme: theme });
            const page = await context.newPage();
            const errors = [];
            page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
            page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
            page.on("response", (response) => { if (response.status() >= 400) errors.push(`http ${response.status()} ${response.url()}`); });
            const url = `${BASE}?entry=${encodeURIComponent(entry.id)}&state=${encodeURIComponent(state)}&variant=${encodeURIComponent(variant)}&theme=${theme}`;
            let probe = null;
            try {
              await page.goto(url, { waitUntil: "networkidle", timeout: 30000 });
              await page.waitForTimeout(450);
              probe = await page.evaluate(({ entryId, variant, state }) => {
                const text = document.body.innerText;
                const compact = text.replace(/\s+/g, "");
                const find = (candidate) => compact.includes(candidate.replace(/\s+/g, ""));
                const titleEl = [...document.querySelectorAll("div,span,p")].find((el) => (el.textContent || "").trim() === "Components Preview");
                const inputs = [...document.querySelectorAll("input")].map((input) => ({ value: input.value, type: input.type, placeholder: input.placeholder }));
                const statuses = [...document.querySelectorAll('[role="status"]:not([hidden]):not(#status)')].map((node) => ({
                  label: node.getAttribute("aria-label"),
                  text: (node.textContent || "").trim(),
                }));
                return {
                  path: location.pathname + location.search,
                  textHead: text.slice(0, 700),
                  titleColor: titleEl ? getComputedStyle(titleEl).color : "",
                  scrollWidth: document.documentElement.scrollWidth,
                  innerWidth: window.innerWidth,
                  scrollHeight: document.documentElement.scrollHeight,
                  innerHeight: window.innerHeight,
                  hasTitle: find("Components Preview"),
                  hasScenario: find(`scenario=${entryId}:${variant}:${state}:rendered`),
                  missing: find("missing:"),
                  missingChild: find("missing child:"),
                  inputs,
                  statuses,
                };
              }, { entryId: entry.id, variant, state });
            } catch (error) {
              probe = { error: String(error) };
            }
            const shotRel = `screenshots/${key}.png`;
            if (probe && !probe.error) await page.screenshot({ path: path.join(OUT, shotRel) });
            report.shots.push({ key, entry: entry.id, variant, state, viewport: viewport.name, theme, url, shot: probe && !probe.error ? shotRel : null, probe });
            const brightness = probe ? rgbBrightness(probe.titleColor) : null;
            check(`${key}: renders ComponentsPreview scenario`, Boolean(probe && probe.hasTitle && probe.hasScenario && !probe.missing && !probe.missingChild), probe?.error ?? probe?.textHead?.slice(0, 120) ?? "no probe");
            if (probe && !probe.error) {
              check(`${key}: no horizontal overflow`, probe.scrollWidth <= probe.innerWidth + 2, `scrollWidth=${probe.scrollWidth} innerWidth=${probe.innerWidth}`);
              check(`${key}: theme color ${theme}`, brightness !== null && (theme === "dark" ? brightness > 150 : brightness < 120), `titleColor=${probe.titleColor} brightness=${brightness}`);
              if (entry.id === "NumberInput") {
                const expected = state === "empty" ? "" : "3";
                check(`${key}: number field reads ${expected === "" ? "empty" : expected}`, probe.inputs.length === 1 && probe.inputs[0].value === expected, JSON.stringify(probe.inputs));
                if (state === "empty") check(`${key}: empty placeholder shows`, probe.inputs.length === 1 && probe.inputs[0].placeholder === "输入数量", JSON.stringify(probe.inputs));
              }
              if (entry.id === "PasswordInput") {
                const expectedType = variant === "visible" ? "text" : "password";
                const expectedValue = state === "empty" ? "" : "keel-2026";
                check(`${key}: password value ${expectedValue || "empty"} is ${expectedType}`, probe.inputs.length === 1 && probe.inputs[0].type === expectedType && probe.inputs[0].value === expectedValue, JSON.stringify(probe.inputs));
              }
              if (entry.id === "Status") {
                const expectedLabel = state === "empty" ? "状态" : STATUS_LABELS[variant];
                check(`${key}: status role carries "${expectedLabel}"`, probe.statuses.length === 1 && (probe.statuses[0].label ?? "") === expectedLabel, JSON.stringify(probe.statuses));
              }
            }
            check(`${key}: 0 console/page/HTTP errors`, errors.length === 0, errors.join(" | "));
            if (errors.length) report.errors.push({ key, errors });
            await context.close();
          }
        }
      }
    }
  }

  // Interaction evidence: the native number steppers and the password eye.
  {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, colorScheme: "dark" });
    const page = await context.newPage();
    const errors = [];
    page.on("console", (message) => { if (message.type() === "error") errors.push(`console: ${message.text()}`); });
    page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
    const inputValue = () => page.locator("input").first().inputValue();

    await page.goto(`${BASE}?entry=NumberInput&state=default&variant=pair&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(350);
    const before = await inputValue();
    const stepButtons = page.locator("button, [role='button']");
    const stepCount = await stepButtons.count();
    if (stepCount > 0) await stepButtons.first().click();
    await page.waitForTimeout(150);
    const afterUp = await inputValue();
    if (stepCount > 1) await stepButtons.nth(1).click();
    await page.waitForTimeout(150);
    const afterDown = await inputValue();
    report.interactions.numberPair = { before, afterUp, afterDown, buttons: stepCount };
    check("interaction: NumberInput pair stepper increments and decrements", stepCount >= 2 && before === "3" && afterUp === "4" && afterDown === "3", JSON.stringify(report.interactions.numberPair));

    await page.goto(`${BASE}?entry=NumberInput&state=default&variant=split&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(350);
    const splitBefore = await inputValue();
    const splitButtons = page.locator("button, [role='button']");
    const splitCount = await splitButtons.count();
    if (splitCount > 1) await splitButtons.nth(1).click();
    await page.waitForTimeout(150);
    const splitAfter = await inputValue();
    report.interactions.numberSplit = { before: splitBefore, after: splitAfter, buttons: splitCount };
    check("interaction: NumberInput split plus increments", splitCount >= 2 && splitBefore === "3" && splitAfter === "4", JSON.stringify(report.interactions.numberSplit));

    await page.goto(`${BASE}?entry=PasswordInput&state=default&variant=masked&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(350);
    const passwordBefore = await page.evaluate(() => {
      const input = document.querySelector("input");
      return input ? { value: input.value, type: input.type } : null;
    });
    const eye = page.locator('[aria-label="显示密码"]');
    const eyeCount = await eye.count();
    if (eyeCount > 0) await eye.first().click();
    await page.waitForTimeout(150);
    const passwordAfter = await page.evaluate(() => {
      const input = document.querySelector("input");
      const toggle = document.querySelector('[aria-label="隐藏密码"]');
      return { value: input?.value, type: input?.type, hiddenLabel: Boolean(toggle) };
    });
    report.interactions.password = { before: passwordBefore, after: passwordAfter, eyeCount };
    check("interaction: PasswordInput eye reveals the masked value", eyeCount > 0 && passwordBefore?.type === "password" && passwordAfter?.type === "text" && passwordAfter?.hiddenLabel === true, JSON.stringify(report.interactions.password));

    await page.goto(`${BASE}?entry=Status&state=default&variant=success&theme=dark`, { waitUntil: "networkidle" });
    await page.waitForTimeout(300);
    const statusCount = await page.locator('[role="status"]:not([hidden]):not(#status)').count();
    const statusText = await page.locator('[role="status"]:not([hidden]):not(#status)').first().innerText().catch(() => "");
    report.interactions.status = { count: statusCount, text: statusText };
    check("interaction: Status renders one status role with its word", statusCount === 1 && statusText.includes("运行中"), JSON.stringify(report.interactions.status));

    check("interaction: 0 console/page errors", errors.length === 0, errors.join(" | "));
    if (errors.length) report.errors.push({ key: "interactions", errors });
    await context.close();
  }
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
  const free = await new Promise((resolve) => {
    const probe = net.createServer();
    probe.once("error", () => resolve(false));
    probe.listen(PORT, "127.0.0.1", () => probe.close(() => resolve(true)));
  });
  report.cleanup = { serverClosed: true, port: PORT, portFreeAfter: free };
}

report.uncovered = Math.max(0, EXPECTED_SHOTS - report.shots.filter((shot) => shot.shot).length);
const failed = report.checks.filter((item) => !item.pass);
report.summary = {
  total: report.checks.length,
  passed: report.checks.length - failed.length,
  failed: failed.length,
  combos: COMBOS,
  expectedShots: EXPECTED_SHOTS,
  shots: report.shots.length,
  uncovered: report.uncovered,
};
fs.writeFileSync(path.join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const rowsHtml = report.shots.map((shot) => `<tr>
  <td>${esc(shot.entry)}</td><td>${esc(shot.variant)}</td><td>${esc(shot.state)}</td><td>${esc(shot.viewport)}</td><td>${esc(shot.theme)}</td>
  <td><code>${esc(shot.probe?.titleColor ?? "")}</code></td><td>${shot.probe?.hasScenario ? "rendered" : "missing"}</td>
  <td>${shot.shot ? `<a href="${esc(shot.shot)}">${esc(shot.key)}.png</a>` : "—"}</td>
</tr>`).join("\n");
const checkRows = report.checks.map((item) => `<li class="${item.pass ? "pass" : "fail"}"><b>${item.pass ? "PASS" : "FAIL"}</b> ${esc(item.name)} <code>${esc(item.detail)}</code></li>`).join("\n");
const interactionRows = Object.entries(report.interactions).map(([name, value]) => `<tr><td>${esc(name)}</td><td><code>${esc(JSON.stringify(value))}</code></td></tr>`).join("\n");
const citationRows = report.citations.map((item) => `<tr><td>${esc(item.slug)}</td><td><code>${esc(`${item.relative}:${item.line ?? "?"}`)}</code></td><td>${esc(item.name)}</td><td>${item.found ? "PASS" : "FAIL"}</td><td><code>${esc(item.source ?? item.detail)}</code></td></tr>`).join("\n");
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>#433 P1 kit coverage evidence</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0 auto; max-width: 1440px; padding: 32px; font: 15px/1.6 ui-sans-serif, system-ui, -apple-system, "PingFang SC", sans-serif; background: #0e1110; color: #e8ece9; }
  h1 { font-size: 28px; margin: 0 0 8px; } h2 { border-top: 1px solid #38413c; padding-top: 24px; margin-top: 40px; }
  code { background: #1d2421; padding: 1px 5px; border-radius: 4px; font-size: 12px; overflow-wrap: anywhere; }
  .meta { color: #a7b3ad; } .ok { color: #8ee0b2; font-weight: 700; } .bad { color: #ff9b9b; font-weight: 700; }
  table { width: 100%; border-collapse: collapse; margin: 16px 0 24px; }
  th, td { border: 1px solid #38413c; padding: 8px; text-align: left; vertical-align: top; } th { background: #1d2421; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px; }
  figure { margin: 0; background: #161c19; border: 1px solid #38413c; border-radius: 10px; padding: 10px; }
  figure img { width: 100%; height: auto; border-radius: 6px; border: 1px solid #38413c; background: #000; }
  figcaption { margin-top: 8px; color: #c9d3cd; font-size: 13px; }
  ul.checks { list-style: none; padding: 0; } ul.checks li { border-left: 4px solid #38413c; padding: 6px 10px; margin: 6px 0; background: #161c19; }
  ul.checks li.pass { border-color: #2f9e6b; } ul.checks li.fail { border-color: #e05656; }
</style></head><body>
<h1>#433 P1 shadcn-nsh kit coverage — NumberInput / PasswordInput / Status</h1>
<p class="meta">change <code>${esc(report.change)}</code> · source head <code>${esc(report.sourceCommit)}</code> · dirty <code>${report.sourceDirty}</code> · generated ${esc(report.generatedAt)} · run <code>${esc(RUN_ID)}</code></p>
<p class="meta">package <code>${esc(report.package.path)}</code> · index sha256 <code>${esc(report.package.indexSha256)}</code> · package sha256 <code>${esc(report.package.packageSha256)}</code></p>
<p class="meta">coverage (read from <code>${esc(coverage.source)}</code>): covered=${coverage.counted.covered} · page-fitted=${coverage.counted.pageFitted} · missing=${coverage.counted.missing} · total=${coverage.counted.total} · P1=${coverage.p1}</p>
<p class="${failed.length || report.uncovered ? "bad" : "ok"}">${failed.length || report.uncovered ? `FAIL · ${failed.length} failed · UNCOVERED=${report.uncovered}` : "PASS"} · checks ${report.summary.passed}/${report.summary.total} · shots ${report.summary.shots}/${EXPECTED_SHOTS} · UNCOVERED=${report.uncovered}</p>
<h2>Coverage citations</h2>
<table><thead><tr><th>slug</th><th>citation</th><th>export</th><th>result</th><th>line</th></tr></thead><tbody>${citationRows}</tbody></table>
<h2>Interaction checks</h2>
<table><thead><tr><th>Interaction</th><th>Measured result</th></tr></thead><tbody>${interactionRows}</tbody></table>
<h2>Screenshots</h2>
<div class="grid">
${report.shots.map((shot) => shot.shot ? `<figure><a href="${esc(shot.shot)}"><img src="${esc(shot.shot)}" alt="${esc(shot.key)}" loading="lazy"></a><figcaption>${esc(shot.entry)} · ${esc(shot.variant)} · ${esc(shot.state)} · ${esc(shot.viewport)} · ${esc(shot.theme)} · title ${esc(shot.probe?.titleColor ?? "")}</figcaption></figure>` : `<figure><figcaption>${esc(shot.key)} — no screenshot</figcaption></figure>`).join("\n")}
</div>
<h2>All checks</h2>
<ul class="checks">${checkRows}</ul>
<h2>Matrix</h2>
<table><thead><tr><th>entry</th><th>variant</th><th>state</th><th>viewport</th><th>theme</th><th>title color</th><th>scenario</th><th>shot</th></tr></thead><tbody>${rowsHtml}</tbody></table>
</body></html>
`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
console.log(JSON.stringify({ ok: failed.length === 0 && report.uncovered === 0, checks: report.summary, report: path.join(OUT, "report.json") }));
process.exit(failed.length || report.uncovered ? 1 : 0);
