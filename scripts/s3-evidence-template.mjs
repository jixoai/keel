#!/usr/bin/env node
// s3-evidence-template.mjs — the S3 evidence coverage/report template (B0.6).
//
// Every B1–B4 batch reuses this shape (from a copied `capture.mjs` that drives
// real packaged builds through a browser/TUI and produces screenshots):
//
//   changed files (git diff base..head, evidence outputs excluded)
//     -> every file must have either a before/after visual pair or an explicit
//        exemption (type 1 test/tool/config/docs/comment-only; type 2
//        deleted/unreachable; submodule pin; generated beside its input).
//     -> any file without a row is UNCOVERED; UNCOVERED=0 is asserted here.
//
// This script is the deterministic half: it takes the coverage manifest the
// batch's capture produced (JSON: { visual: [{file, screens, before, after}],
// exemptions: [{file, type, proof}], builds: {...}, matrix: {...},
// codeCommit, baseCommit, sourceDirtyAtCapture, assertions: [...] }) plus the
// real changed-file list and renders report.json + report.html. It never
// invents a screenshot: a `visual` row's images must exist on disk.
//
// Usage:
//   node scripts/s3-evidence-template.mjs --self-test
//   node scripts/s3-evidence-template.mjs --base <sha> --head <sha> \
//     --coverage <coverage.json> --dir <evidence-dir> [--code-commit <sha>] \
//     [--report <file>] [--check]
//
// --check validates coverage and the dirty capture without writing anything;
// it wins over --report (no report.json or report.html is created/overwritten
// even when --report is passed).
//
// Exit codes: 0 covered (UNCOVERED=0), 1 uncovered / missing image / bad input, 2 usage.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { execFileSync, spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(HERE, "..");

const escapeHtml = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);

/** Changed files for a batch diff, excluding the batch's own evidence outputs. */
export function changedFilesOf(repo, base, head, evidenceDir) {
  const out = execFileSync("git", ["-C", repo, "diff", "--name-only", `${base}..${head}`], { encoding: "utf8" });
  return out
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
    .filter((file) => !evidenceDir || !path.resolve(repo, file).startsWith(path.resolve(repo, evidenceDir) + path.sep))
    .sort();
}

/** Exit verdict: coverage problems and a dirty capture both fail. Pure. */
export function captureVerdict(problems, dirty) {
  return problems.length === 0 && dirty.length === 0 ? 0 : 1;
}

/** Validate coverage rows against the real changed-file set. Pure. */
export function checkCoverage(changed, coverage, repo, evidenceDir) {
  const problems = [];
  const visual = coverage.visual ?? [];
  const exemptions = coverage.exemptions ?? [];
  const rows = new Map();
  for (const row of visual) {
    if (rows.has(row.file)) problems.push(`${row.file}: listed twice`);
    rows.set(row.file, { presence: 1, kind: "visual", row });
  }
  for (const row of exemptions) {
    if (rows.has(row.file)) problems.push(`${row.file}: listed twice`);
    if (!row.proof || !String(row.proof).trim()) problems.push(`${row.file}: exemption needs a proof`);
    rows.set(row.file, { presence: 2, kind: "exempt", row });
  }
  const missing = changed.filter((file) => !rows.has(file));
  const stale = [...rows.keys()].filter((file) => !changed.includes(file));
  for (const file of missing) problems.push(`${file}: UNCOVERED (no visual pair or exemption)`);
  for (const file of stale) problems.push(`${file}: coverage row names a file not in the diff`);
  for (const row of visual) {
    if (!row.before || !row.after) problems.push(`${row.file}: visual row needs before and after images`);
    for (const image of [row.before, ...(Array.isArray(row.after) ? row.after : [row.after])].filter(Boolean)) {
      const absolute = path.resolve(evidenceDir ?? repo, image);
      if (!fs.existsSync(absolute)) problems.push(`${row.file}: image missing on disk: ${image}`);
    }
  }
  return { problems, rows: [...rows.values()] };
}

function renderHtml(report) {
  const rows = report.changedFiles
    .map(
      (entry) =>
        `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.file)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${entry.type}`)}</td><td>${escapeHtml(entry.screens?.join(", ") || "—")}</td><td>${escapeHtml(entry.proof ?? "")}</td></tr>`,
    )
    .join("\n");
  const assertions = report.assertions
    .map((entry) => `<tr><td>${entry.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(entry.name)}</td><td>${escapeHtml(entry.detail)}</td></tr>`)
    .join("\n");
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>S3 batch evidence — ${escapeHtml(report.batch)}</title>
<style>body{margin:0;padding:24px;background:#111;color:#eee;font:14px/1.5 ui-sans-serif,system-ui,sans-serif}h1{font-size:22px}table{width:100%;border-collapse:collapse;margin-top:14px}th,td{padding:8px 10px;border:1px solid #333;vertical-align:top;text-align:left}th{background:#1c1c1c}code{font:12px ui-monospace,monospace;overflow-wrap:anywhere}.fail{color:#e8837a}.card{display:inline-block;border:1px solid #333;border-radius:8px;padding:10px 14px;margin:8px 12px 0 0}</style>
<body>
<h1>S3 batch evidence — ${escapeHtml(report.batch)}</h1>
<p>code <code>${escapeHtml(report.codeCommit)}</code> · base <code>${escapeHtml(report.baseCommit)}</code> · generated ${escapeHtml(report.generatedAt)}</p>
<div class="card"><span>UNCOVERED</span> <b>${report.summary.uncovered}</b></div>
<div class="card"><span>sourceDirtyAtCapture</span> <b>${report.sourceDirtyAtCapture.length}</b></div>
<div class="card"><span>matrix</span> <b>${escapeHtml(report.matrix.viewports?.join(" / "))} × ${escapeHtml(report.matrix.themes?.join("/"))}</b></div>
<h2>Changed files (UNCOVERED=0)</h2>
<table><thead><tr><th>file</th><th>kind</th><th>screens/states</th><th>proof</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Assertions</h2>
<table><thead><tr><th>result</th><th>name</th><th>detail</th></tr></thead><tbody>${assertions}</tbody></table>
<p>Generated by <code>scripts/s3-evidence-template.mjs</code>; screenshots and numbers are not hand-written. The batch's capture.mjs supplies images and assertions; this template enforces the changed-file coverage definition.</p>
</body></html>`;
}

function runSelfTest() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "s3-evidence-"));
  const evidence = path.join(dir, "evidence");
  fs.mkdirSync(evidence, { recursive: true });
  const before = path.join(evidence, "before-x.tsx.png");
  const after = path.join(evidence, "after-x.tsx.png");
  fs.writeFileSync(before, "x");
  fs.writeFileSync(after, "x");
  const changed = ["web/src/ui/kit/components/card.tsx", "web/src/ui/kit/components/card.test.tsx"];
  const problems = [];

  const incomplete = checkCoverage(
    changed,
    { visual: [{ file: "web/src/ui/kit/components/card.tsx", screens: ["settings"], before: "before-x.tsx.png", after: "after-x.tsx.png" }], exemptions: [] },
    dir,
    evidence,
  );
  if (incomplete.problems.length !== 1 || !incomplete.problems[0].includes("UNCOVERED")) {
    problems.push(`an incomplete coverage should report exactly one UNCOVERED row, got ${JSON.stringify(incomplete.problems)}`);
  }
  const complete = checkCoverage(
    changed,
    {
      visual: [{ file: "web/src/ui/kit/components/card.tsx", screens: ["settings"], before: "before-x.tsx.png", after: "after-x.tsx.png" }],
      exemptions: [{ file: "web/src/ui/kit/components/card.test.tsx", type: 1, proof: "test file; executed by kit suite" }],
    },
    dir,
    evidence,
  );
  if (complete.problems.length !== 0) problems.push(`complete coverage reported ${JSON.stringify(complete.problems)}`);
  const missingImage = checkCoverage(
    changed,
    {
      visual: [{ file: "web/src/ui/kit/components/card.tsx", screens: ["settings"], before: "missing.png", after: "after-x.tsx.png" }],
      exemptions: [{ file: "web/src/ui/kit/components/card.test.tsx", type: 1, proof: "test file" }],
    },
    dir,
    evidence,
  );
  if (!missingImage.problems.some((problem) => problem.includes("image missing on disk"))) {
    problems.push(`a missing image did not fail: ${JSON.stringify(missingImage.problems)}`);
  }
  const report = {
    batch: "self-test",
    codeCommit: "after",
    baseCommit: "before",
    generatedAt: "self-test",
    matrix: { viewports: ["390x844"], themes: ["light", "dark"] },
    sourceDirtyAtCapture: [],
    summary: { uncovered: complete.problems.length },
    changedFiles: complete.rows.map(({ kind, row }) => ({ file: row.file, kind, type: row.type, screens: row.screens, proof: row.proof ?? row.after })),
    assertions: [{ pass: true, name: "changed files covered (UNCOVERED=0)", detail: "0 uncovered" }],
  };
  const html = renderHtml(report);
  if (!html.includes("UNCOVERED=0") || html.includes("uncovered\">")) problems.push("report HTML does not state UNCOVERED=0 cleanly");
  if (captureVerdict([], []) !== 0) problems.push("a clean capture should exit 0");
  if (captureVerdict([], ["web/src/ui/kit/components/card.tsx"]) !== 1) problems.push("a dirty capture should exit 1");
  // `--check` is non-destructive even when `--report <file>` is passed: run the
  // real CLI against a sentinel report and its sibling report.html and prove
  // neither byte changes (and no reduced report is written into the evidence
  // dir). The child's exit code is not asserted here (the repo may be dirty);
  // this case proves only that the write path stays untouched.
  {
    const coveragePath = path.join(dir, "coverage.json");
    fs.writeFileSync(coveragePath, JSON.stringify({ visual: [], exemptions: [] }));
    const checkDir = path.join(dir, "check-evidence");
    fs.mkdirSync(checkDir, { recursive: true });
    const sentinelReport = path.join(dir, "sentinel-report.json");
    const sentinelHtml = path.join(dir, "report.html");
    const sentinelText = "SENTINEL: --check must not overwrite this report\n";
    const sentinelHtmlText = "<!-- SENTINEL: --check must not overwrite report.html -->\n";
    fs.writeFileSync(sentinelReport, sentinelText);
    fs.writeFileSync(sentinelHtml, sentinelHtmlText);
    const result = spawnSync(
      process.execPath,
      [
        fileURLToPath(import.meta.url),
        "--base",
        "HEAD",
        "--head",
        "HEAD",
        "--coverage",
        coveragePath,
        "--dir",
        checkDir,
        "--check",
        "--report",
        sentinelReport,
      ],
      { encoding: "utf8" },
    );
    if (result.status !== 0 && result.status !== 1) problems.push(`--check CLI exited unexpectedly (${result.status}): ${result.stderr}`);
    if (fs.readFileSync(sentinelReport, "utf8") !== sentinelText) problems.push("--check --report overwrote the --report file");
    if (fs.readFileSync(sentinelHtml, "utf8") !== sentinelHtmlText) problems.push("--check --report overwrote report.html beside --report");
    if (fs.existsSync(path.join(checkDir, "report.json")) || fs.existsSync(path.join(checkDir, "report.html"))) {
      problems.push("--check wrote a reduced report into the evidence dir");
    }
  }
  fs.rmSync(dir, { recursive: true, force: true });
  if (problems.length > 0) {
    console.error("s3-evidence-template: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  console.log("s3-evidence-template: self-test PASS — changed-file coverage requires a visual pair or exemption; missing coverage and missing images fail; report HTML renders UNCOVERED=0 and sourceDirtyAtCapture; --check never writes even with --report");
  return 0;
}

function parseArgs(argv) {
  const args = { selfTest: false, base: null, head: null, coverage: null, dir: null, batch: null, codeCommit: null, check: false, report: null };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--self-test") args.selfTest = true;
    else if (arg === "--base") args.base = argv[++i];
    else if (arg === "--head") args.head = argv[++i];
    else if (arg === "--coverage") args.coverage = argv[++i];
    else if (arg === "--dir") args.dir = argv[++i];
    else if (arg === "--batch") args.batch = argv[++i];
    else if (arg === "--code-commit") args.codeCommit = argv[++i];
    else if (arg === "--check") args.check = true;
    else if (arg === "--report") args.report = argv[++i];
    else if (arg === "--help" || arg === "-h") args.help = true;
    else throw new Error(`unknown argument: ${arg}`);
  }
  return args;
}

function main() {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`s3-evidence-template: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/s3-evidence-template.mjs --self-test | --base <sha> --head <sha> --coverage <json> --dir <evidence-dir> [--batch <name>] [--code-commit <sha>] [--report <file>] [--check]");
    return 0;
  }
  if (args.selfTest) return runSelfTest();
  if (!args.base || !args.head || !args.coverage || !args.dir) {
    console.error("s3-evidence-template: --base, --head, --coverage and --dir are required (or use --self-test)");
    return 2;
  }
  const evidenceDir = path.resolve(args.dir);
  const coverage = JSON.parse(fs.readFileSync(path.resolve(args.coverage), "utf8"));
  const changed = changedFilesOf(REPO, args.base, args.head, evidenceDir);
  const { problems, rows } = checkCoverage(changed, coverage, REPO, evidenceDir);
  const evidenceRel = path.relative(REPO, evidenceDir).split(path.sep).join("/");
  const dirty = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter(Boolean)
    .filter((file) => !file.startsWith(`${evidenceRel}/`));
  const report = {
    batch: args.batch ?? path.basename(evidenceDir),
    codeCommit: args.codeCommit ?? args.head,
    baseCommit: args.base,
    generatedAt: new Date().toISOString(),
    matrix: coverage.matrix ?? { viewports: ["390x844", "768x1024", "1024x768", "1440x900"], themes: ["light", "dark"] },
    sourceDirtyAtCapture: dirty,
    summary: { uncovered: problems.filter((problem) => problem.includes("UNCOVERED")).length, problems: problems.length },
    changedFiles: rows.map(({ kind, row }) => ({
      file: row.file,
      kind,
      type: row.type,
      screens: row.screens,
      proof: row.proof ?? `before: ${row.before}; after: ${Array.isArray(row.after) ? row.after.join(", ") : row.after}`,
    })),
    assertions: [
      { pass: problems.length === 0, name: "changed files covered (UNCOVERED=0)", detail: problems.length ? problems.join("; ") : "0 uncovered" },
      { pass: dirty.length === 0, name: "source tree clean at capture", detail: dirty.join(", ") || "no tracked changes" },
    ],
  };
  fs.mkdirSync(evidenceDir, { recursive: true });
  // --check is a non-destructive validation: it never writes or overwrites
  // the batch's richer capture report, and it wins over --report (a reduced
  // template report is only written on the default path or to an explicit
  // --report file when --check is absent).
  const reportPath = args.check ? null : args.report ? path.resolve(args.report) : path.join(evidenceDir, "report.json");
  if (reportPath) {
    fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`);
    const htmlPath = args.report ? path.join(path.dirname(path.resolve(args.report)), "report.html") : path.join(evidenceDir, "report.html");
    fs.writeFileSync(htmlPath, renderHtml(report));
  }
  for (const problem of problems) console.error(`s3-evidence-template: ${problem}`);
  if (dirty.length > 0) console.error(`s3-evidence-template: FAIL — source tree dirty at capture: ${dirty.join(", ")}`);
  const verdict = captureVerdict(problems, dirty);
  if (verdict !== 0) return verdict;
  console.log(`s3-evidence-template: PASS — ${changed.length} changed file(s), UNCOVERED=0, clean capture${reportPath ? `; report written under ${path.relative(REPO, evidenceDir)}` : " (--check: report not overwritten)"}`);
  return 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) process.exit(main());
