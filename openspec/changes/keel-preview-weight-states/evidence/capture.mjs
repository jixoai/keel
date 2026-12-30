#!/usr/bin/env node
// capture.mjs — script-generated evidence for keel-preview-weight-states (#717).
//
// It never invents a result: every gate/test line in report.json is the real
// exit code + output tail of a command run here; coverage comes from
// scripts/pages-coverage.mjs reading the real table/manifest/registry/route
// union; the catalog summary comes from the generated Weight registry and the
// preview manifest. No browser run is attempted in this lane: the browser
// screenshot field is explicitly NOT-RUN, and the TUI/pure tests below are the
// measured evidence.
//
//   node openspec/changes/keel-preview-weight-states/evidence/capture.mjs
//   (env: NODE_PATH may point at a node_modules with typescript for the
//    pages-coverage/gen-registry checks; falls back to the repo's node_modules)
import { execFileSync, spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../../../..");
const WEB = path.join(ROOT, "web");
const RUN = "20261230-weight-states";
const OUT_DIR = path.join(HERE, RUN);
const CHANGE = "keel-preview-weight-states";
const ISSUE = "jixoai/keel#717";

// Resolve a TypeScript parser without hardcoded machine paths: an explicit
// NODE_PATH / KEEL_TS_NODE_PATH, then this repo's node_modules, then the
// workspace's pnpm install if present. Missing parser fails the gate loudly
// (pages-coverage/gen-registry) rather than silently skipping it.
const env = { ...process.env };
const extraDeps = [
  process.env.KEEL_TS_NODE_PATH,
  process.env.NODE_PATH,
  path.join(WEB, "node_modules"),
  path.join(ROOT, "node_modules"),
].filter(Boolean);
env.NODE_PATH = [...new Set(extraDeps.flatMap((entry) => String(entry).split(path.delimiter).filter(Boolean)))].join(path.delimiter);
const findOpenSpec = () => {
  const candidates = [
    process.env.OPENSPEC_BIN,
    path.join(ROOT, "node_modules", ".bin", "openspec"),
    path.join(WEB, "node_modules", ".bin", "openspec"),
  ].filter(Boolean);
  return candidates.find((candidate) => fs.existsSync(candidate)) ?? "openspec";
};

const tail = (text, lines = 14) => {
  const rows = String(text ?? "").trim().split("\n");
  return rows.slice(-lines).join("\n");
};

function sh(command, args, cwd = ROOT) {
  const started = Date.now();
  const result = spawnSync(command, args, { cwd, env, encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`;
  return {
    cmd: [command, ...args].join(" "),
    cwd: path.relative(ROOT, cwd) || ".",
    exitCode: result.status ?? 1,
    durationMs: Date.now() - started,
    passed: (result.status ?? 1) === 0,
    tail: tail(output),
  };
}

const NODE = process.execPath;
const OPENSPEC = findOpenSpec();

const gates = [
  ["web-nsh-check", "nsh", ["check"], WEB],
  ["kit-nsh-check", "nsh", ["check"], path.join(WEB, "kit")],
  ["preview-boundary", NODE, ["scripts/preview-boundary.mjs", "--web", "web"], ROOT],
  ["kit-size-lint", NODE, ["scripts/kit-size-lint.mjs", "--web", "web"], ROOT],
  ["kit-icon-lint", NODE, ["scripts/kit-icon-lint.mjs", "--web", "web"], ROOT],
  ["kit-imports", NODE, ["scripts/kit-imports.mjs", "--web", "web"], ROOT],
  ["ui-composition-lint", NODE, ["scripts/ui-composition-lint.mjs", "--web", "web"], ROOT],
  ["solid-glass-imports", NODE, ["scripts/solid-glass-imports.mjs", "--web", "web"], ROOT],
  ["gen-weight-registry-check", NODE, ["scripts/gen-weight-registry.mjs", "--check"], ROOT],
  ["gen-weight-renderers-check", NODE, ["web/kit/gen-weight-renderers.mjs", "--check"], ROOT],
  ["gen-registry-check", NODE, ["web/kit/gen-registry.mjs", "--check"], ROOT],
  ["pages-coverage-check", NODE, ["scripts/pages-coverage.mjs", "--check"], ROOT],
  ["ui-doctrine-lint", NODE, ["scripts/ui-doctrine-lint.mjs", "--web", "web"], ROOT],
  ["i18n-lint", NODE, ["scripts/i18n-lint.mjs", "--web", "web"], ROOT],
  ["openspec-validate-strict", OPENSPEC, ["validate", CHANGE, "--strict"], ROOT],
  ["git-diff-check", "git", ["diff", "--check"], ROOT],
];

const tests = [
  ["weight-catalog-pure", ["../web/kit/preview/weight-catalog.test.ts"]],
  ["manifest-and-coverage", ["../web/kit/preview/preview-manifest.test.ts", "../web/kit/preview/preview-pages.test.ts"]],
  ["preview-panel-live", ["../web/kit/WeightPreview.test.tsx"]],
  ["preview-shell-live", ["../web/kit/ComponentsPreviewShell.test.tsx"]],
  ["page-wrappers-existing", ["../web/kit/preview/pages-render.test.tsx"]],
  ["page-wrappers-new", ["../web/kit/preview/pages-new-preview.test.tsx"]],
  ["page-wrappers-matrix", ["../web/kit/preview/pages-matrix-preview.test.tsx"]],
  ["preview-canvas-full", ["../web/kit/preview/preview-canvas-full.test.tsx"]],
];

// Snapshot the tracked tree BEFORE running gates/tests: nsh check/test rewrites
// web/nsh.lock and web/kit/nsh.lock during the run, which is tool churn, not
// source edits. The report's sourceDirty/hashes describe what was tested, so
// the generated evidence dir itself and the lockfiles are excluded.
const evPrefix = `openspec/changes/${CHANGE}/evidence/`;
const dirtyLines = execFileSync("git", ["status", "--porcelain", "--untracked-files=no"], { cwd: ROOT, encoding: "utf8" })
  .split("\n")
  .filter((line) => {
    const file = line.slice(3).trim();
    return file.length > 0 && !file.startsWith(evPrefix) && file !== "web/nsh.lock" && file !== "web/kit/nsh.lock";
  });
const trackedDirty = dirtyLines.join("\n");

const gateResults = gates.map(([id, cmd, args, cwd]) => ({ id, ...sh(cmd, args, cwd) }));
const testResults = tests.map(([id, files]) => ({ id, ...sh("nsh", ["test", "--target", "tui", ...files], WEB) }));

// ---- real coverage: the JSON summary computed by pages-coverage.mjs --------
function coverageSummary() {
  const out = execFileSync(NODE, ["scripts/pages-coverage.mjs"], { cwd: ROOT, env, encoding: "utf8", maxBuffer: 16 * 1024 * 1024 });
  const json = out.slice(out.indexOf("{"));
  const summary = JSON.parse(json);
  return {
    total: summary.total,
    preview: summary.preview,
    uncovered: summary.uncovered,
    routes: summary.routes,
    routeRows: summary.routeRows,
    pageEntries: summary.pageEntries,
    coveredEntries: [...new Set(summary.previewEntries)].sort(),
    uncoveredIds: summary.uncoveredIds,
    problems: summary.problems ?? [],
    computedBy: "node scripts/pages-coverage.mjs (parses web/kit/preview/pages-coverage.md, web/src/data/route.ts, preview manifest, preview/pages registries)",
  };
}

// ---- catalog summary from the generated registry + real manifest -----------
function catalogSummary() {
  const registry = fs.readFileSync(path.join(WEB, "src/weights/registry.generated.ts"), "utf8");
  const domains = [...registry.matchAll(/module: "\.\/([^/]+)\/manifest"/g)].map((match) => match[1]);
  const weightIds = [];
  for (const domain of domains) {
    const manifest = fs.readFileSync(path.join(WEB, `src/weights/${domain}/manifest.ts`), "utf8");
    for (const match of manifest.matchAll(/^\s+id:\s*"([^"]+)",$/gm)) weightIds.push(match[1]);
  }
  const manifestSource = fs.readFileSync(path.join(WEB, "kit/preview/preview-manifest.tsx"), "utf8");
  const manifestEntries = [...manifestSource.matchAll(/^\s+name:\s+"([^"]+)",$/gm)].map((match) => match[1]);
  const pagesRegistry = fs.readFileSync(path.join(WEB, "kit/preview/pages-registry.generated.tsx"), "utf8");
  const pageRegistryNames = [...pagesRegistry.matchAll(/^\s+"([^"]+)": pageComponents/gm)].map((match) => match[1]);
  const adaptersSource = fs.readFileSync(path.join(WEB, "kit/preview/weight-renderers.generated.tsx"), "utf8");
  const adapterDomains = JSON.parse(/weightRendererDomains[^=]*=\s*(\[[^\]]*\])/.exec(adaptersSource)?.[1] ?? "[]");
  return {
    weightDomains: domains,
    weightCount: weightIds.length,
    weightIds: [...new Set(weightIds)].sort(),
    previewManifestEntries: manifestEntries.length,
    previewManifestNames: manifestEntries,
    pageRegistryEntries: pageRegistryNames.length,
    pageRegistryNames,
    weightAdapterDomains: adapterDomains,
    catalogSource: "web/kit/preview/weight-catalog.tsx (buildPreviewCatalog reads weightRegistry() + COMPONENTS_MANIFEST at import time)",
    genericFallbackActive: weightIds.some((id) => !adaptersSource.includes(id)),
  };
}

// ---- binding to the branch head --------------------------------------------
const codeCommit = execFileSync("git", ["rev-parse", "HEAD"], { cwd: ROOT, encoding: "utf8" }).trim();
const branch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], { cwd: ROOT, encoding: "utf8" }).trim();
const baseCommit = (() => {
  try {
    return execFileSync("git", ["merge-base", "HEAD", "origin/main"], { cwd: ROOT, encoding: "utf8" }).trim();
  } catch {
    return null;
  }
})();
const hashedFiles = [
  "web/kit/ComponentsPreview.tsx",
  "web/kit/preview/weight-catalog.tsx",
  "web/kit/preview/weight-renderers.generated.tsx",
  "web/kit/gen-weight-renderers.mjs",
  "web/kit/preview/pages/state-ready.tsx",
  "web/src/weights/example/preview.tsx",
  "web/src/weights/example/status-card.tsx",
  "web/kit/preview/preview-manifest.tsx",
  "web/kit/preview/pages-coverage.md",
  "web/kit/preview/pages-coverage.generated.ts",
  "web/kit/preview/preview-registry.generated.tsx",
  "web/kit/preview/preview-pages.test.ts",
  "web/kit/preview/pages-registry.generated.tsx",
  "web/kit/kit-registry.generated.tsx",
  "web/kit/preview/pages/app-fixture.ts",
  "web/kit/preview/pages/settings-preview.tsx",
  "web/kit/preview/pages/app-pages-preview.tsx",
  "web/kit/preview/pages-matrix-preview.test.tsx",
  "web/kit/preview/pages-new-preview.test.tsx",
  "web/kit/preview/weight-catalog.test.ts",
  "web/kit/WeightPreview.test.tsx",
  "web/kit/WeightDeepLinkHarness.tsx",
  "web/kit/weight-deep-link-mode.ts",
  "web/kit/WeightStateSyncHarness.tsx",
  "web/kit/weight-state-sync-mode.ts",
  "web/kit/UnknownEntryHarness.tsx",
  "web/kit/unknown-entry-mode.ts",
  "web/kit/preview/preview-canvas-full.test.tsx",
  "web/preview-canvas.harness.tsx",
  "web/preview-canvas-mode.ts",
  "web/preview-app.tsx",
  "web/kit/preview/components-canvas.tsx",
  "web/src/screens/books/run.tsx",
  "web/src/screens/plugins.tsx",
  "scripts/kit-gate.sh",
  ".github/workflows/ci.yml",
];
const sourceHashes = Object.fromEntries(
  hashedFiles.filter((file) => fs.existsSync(path.join(ROOT, file))).map((file) => [file, crypto.createHash("sha256").update(fs.readFileSync(path.join(ROOT, file))).digest("hex")]),
);

const coverage = coverageSummary();
const catalog = catalogSummary();
const allPassed = [...gateResults, ...testResults].every((row) => row.passed);
const generatedAt = new Date().toISOString();

const report = {
  schemaVersion: 1,
  issue: ISSUE,
  change: CHANGE,
  runId: RUN,
  generatedAt,
  branch,
  codeCommit,
  baseCommit,
  baseRef: "origin/main",
  sourceDirty: trackedDirty.length > 0,
  sourceDirtyDetail: trackedDirty || null,
  sourceHashes,
  coverage,
  catalog,
  evidence: {
    target: "TUI + pure tests (node/nsh terminal target)",
    browserScreenshots: {
      status: "NOT-RUN",
      viewportsRequested: ["1280x800 dark/light", "390x844 dark/light"],
      reason: "This lane ran no browser capture (headless TUI/pure test target only); no screenshot is claimed. Re-run the preview evidence capture lane on a browser host for pixel shots.",
    },
    gates: gateResults,
    tests: testResults,
  },
  summary: {
    passed: allPassed,
    gatesPassed: gateResults.filter((row) => row.passed).length,
    gatesTotal: gateResults.length,
    testsPassed: testResults.filter((row) => row.passed).length,
    testsTotal: testResults.length,
    uncovered: coverage.uncovered,
    preview: coverage.preview,
  },
};

fs.mkdirSync(OUT_DIR, { recursive: true });
fs.writeFileSync(path.join(OUT_DIR, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

const esc = (value) => String(value ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
const ok = (value) => value ? `<span class="ok">PASS</span>` : `<span class="bad">FAIL</span>`;
const table = (rows) => `<table><thead><tr><th>id</th><th>result</th><th>ms</th><th>cmd</th><th>output tail</th></tr></thead><tbody>${rows.map((row) => `<tr><td>${esc(row.id)}</td><td>${ok(row.passed)}</td><td>${row.durationMs}</td><td><code>${esc(row.cmd)}</code></td><td><pre>${esc(row.tail)}</pre></td></tr>`).join("")}</tbody></table>`;
const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>#717 ComponentsPreview Weight state panel evidence</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0 auto; max-width: 1440px; padding: 32px; font: 15px/1.6 ui-sans-serif, system-ui, -apple-system, "PingFang SC", sans-serif; background: #0e1110; color: #e8ece9; }
  h1 { font-size: 28px; margin: 0 0 8px; } h2 { border-top: 1px solid #38413c; padding-top: 24px; margin-top: 40px; }
  code { background: #1d2421; padding: 1px 5px; border-radius: 4px; font-size: 12px; overflow-wrap: anywhere; }
  pre { margin: 0; white-space: pre-wrap; font-size: 11px; color: #c9d3cd; }
  .meta { color: #a7b3ad; } .ok { color: #8ee0b2; font-weight: 700; } .bad { color: #ff9b9b; font-weight: 700; }
  table { width: 100%; border-collapse: collapse; margin: 16px 0 24px; }
  th, td { border: 1px solid #38413c; padding: 8px; text-align: left; vertical-align: top; } th { background: #1d2421; }
  .note { border-left: 4px solid #b58a3c; padding: 8px 12px; background: #1c1913; }
</style></head><body>
<h1>#717 ComponentsPreview — Weight state panel (sg PreviewPanel) + real page/composite coverage</h1>
<p class="meta">change <code>${esc(CHANGE)}</code> · branch <code>${esc(branch)}</code> · base <code>${esc(baseCommit ?? "unknown")}</code> · code head <code>${esc(codeCommit)}</code> · tracked dirty <code>${report.sourceDirty}</code> · generated ${esc(generatedAt)} · run <code>${esc(RUN)}</code></p>
<p class="meta">coverage (computed by pages-coverage.mjs from the real table + manifest + registry + route union): total=${coverage.total} · preview=${coverage.preview} · <strong>UNCOVERED=${coverage.uncovered}</strong> (${coverage.uncoveredIds.map(esc).join(", ")}) · routes=${coverage.routes} · pageEntries=${coverage.pageEntries}</p>
<p class="meta">catalog (from weightRegistry() + manifest): domains=<code>${esc(catalog.weightDomains.join(","))}</code> · weights=${catalog.weightCount} · manifest entries=${catalog.previewManifestEntries} · page registry=${catalog.pageRegistryEntries} · adapters=<code>${esc(catalog.weightAdapterDomains.join(",") || "(none; generic fallback active)")}</code></p>
<p>${allPassed ? `<span class="ok">PASS</span>` : `<span class="bad">FAIL</span>`} · gates ${report.summary.gatesPassed}/${report.summary.gatesTotal} · tests ${report.summary.testsPassed}/${report.summary.testsTotal}</p>
<div class="note"><strong>Evidence target:</strong> ${esc(report.evidence.target)}. Browser screenshots: <code>NOT-RUN</code> — ${esc(report.evidence.browserScreenshots.reason)}</div>
<h2>Gates</h2>
${table(gateResults)}
<h2>Targeted TUI / pure tests</h2>
${table(testResults)}
<h2>Coverage rows</h2>
<p>Preview rows resolve to manifest entries: <code>${esc(coverage.coveredEntries.join(", "))}</code>. Uncovered rows carry owner + reason in <code>web/kit/preview/pages-coverage.md</code>: <code>${esc(coverage.uncoveredIds.join(", "))}</code>.</p>
<h2>Source hashes (sha256)</h2>
<table><thead><tr><th>file</th><th>sha256</th></tr></thead><tbody>${Object.entries(sourceHashes).map(([file, hash]) => `<tr><td><code>${esc(file)}</code></td><td><code>${esc(hash)}</code></td></tr>`).join("")}</tbody></table>
</body></html>
`;
fs.writeFileSync(path.join(OUT_DIR, "report.html"), html);
console.log(`evidence: ${path.relative(ROOT, OUT_DIR)}/report.{json,html} · commit=${codeCommit.slice(0, 12)} · all=${allPassed} · coverage preview=${coverage.preview} uncovered=${coverage.uncovered}`);
if (!allPassed) {
  for (const row of [...gateResults, ...testResults].filter((item) => !item.passed)) console.error(`FAIL ${row.id}: ${row.cmd}\n${row.tail}`);
  process.exit(1);
}
