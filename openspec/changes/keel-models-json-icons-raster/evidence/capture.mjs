#!/usr/bin/env node
// Evidence generator for keel-models-json-icons-raster (issue #710).
//
// Runs the real gates, captures their real observed output, and writes
// `evidence/report.json` + `evidence/report.html` beside this script. Nothing
// here is hand-written: every check line in the report is the observed
// stdout/stderr/exit code of a command run by this script, bound to the
// current git head (or `dirty` when the working tree has uncommitted edits).
//
// Usage:
//   node openspec/changes/keel-models-json-icons-raster/evidence/capture.mjs
//   node openspec/changes/keel-models-json-icons-raster/evidence/capture.mjs --render-only
//
// No browser package is built here (web package build takes 10+ min on this
// machine and is not attempted); the report says so instead of claiming
// browser pixels.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO = resolve(HERE, "../../../..");
const REPORT_JSON = join(HERE, "report.json");
const REPORT_HTML = join(HERE, "report.html");
const RENDER_ONLY = process.argv.includes("--render-only");
// Files the local nsh toolchain rewrites (never part of the change). They are
// restored before the dirty-state measurement and excluded from dirtyPaths.
const TRANSIENT_PATHS = ["web/nsh.lock", "web/nsh.json"];

const run = (command, args, cwd = REPO) => {
  const started = Date.now();
  const result = spawnSync(command, args, { cwd, encoding: "utf8", timeout: 600000 });
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim();
  return {
    command: [command, ...args].join(" "),
    cwd: cwd === REPO ? "." : cwd.slice(REPO.length + 1),
    exitCode: result.status,
    ms: Date.now() - started,
    output: output.split("\n").slice(-40).join("\n"),
  };
};

const git = (args) => {
  const result = spawnSync("git", args, { cwd: REPO, encoding: "utf8" });
  return result.status === 0 ? result.stdout.trim() : "";
};

const check = (label, result, extra = {}) => ({
  label,
  ok: result.exitCode === 0,
  exitCode: result.exitCode,
  ms: result.ms,
  command: result.command,
  output: result.output,
  ...extra,
});

// The engine prints one line per case (`✓ path › name (ms)`) and one summary
// line (`N tests: P passed, F failed`). The summary is the authoritative count
// (a skipped/native case or a multi-line title must not make the count drift);
// the per-case lines are kept verbatim, not re-counted.
const parseTuiTests = (output) => {
  const summary = /(\d+) tests?: (\d+) passed, (\d+) failed/.exec(output);
  return {
    observedPassed: summary ? Number(summary[2]) : null,
    observedFailed: summary ? Number(summary[3]) : null,
    total: summary ? Number(summary[1]) : null,
    summary: summary ? summary[0] : "",
    cases: output
      .split("\n")
      .filter((line) => line.includes("› "))
      .map((line) => line.replace(/^[✓✗○×]\s+/, "").trim()),
  };
};

const checks = [];
const ui = [];

if (!RENDER_ONLY) {
  for (const transient of TRANSIENT_PATHS) {
    if (git(["status", "--porcelain", "--", transient]) !== "") {
      // The local nsh build rewrites its lock to the installed 0.11.1; it is
      // not part of this change (the gate diff must not carry it).
      spawnSync("git", ["checkout", "--", transient], { cwd: REPO, encoding: "utf8" });
    }
  }
  const syncCheck = run(process.execPath, ["scripts/sync-model-catalog.mjs", "--check"]);
  checks.push(check("sync-model-catalog --check (offline)", syncCheck, {
    selector: "sync-model-catalog: current",
    observed: syncCheck.output.split("\n")[0],
  }));

  const syncTest = run(process.execPath, ["scripts/sync-model-catalog.test.mjs"]);
  checks.push(check("sync-model-catalog.test.mjs", syncTest, {
    selector: "sync-model-catalog test: ok",
    observed: syncTest.output.split("\n").pop(),
  }));

  // `gofmt -l` exits 0 even when it lists files: the verdict is "stdout is
  // empty", not the exit code (issue #710 review P3). A listed file fails.
  const gofmt = run("gofmt", ["-l", "internal/modelcfg"]);
  const gofmtOk = gofmt.exitCode === 0 && gofmt.output === "";
  checks.push({
    label: "gofmt -l internal/modelcfg",
    ok: gofmtOk,
    exitCode: gofmt.exitCode,
    ms: gofmt.ms,
    command: gofmt.command,
    output: gofmt.output,
    selector: "gofmt -l stdout must be empty",
    observed: gofmt.output === "" ? "(empty)" : gofmt.output,
  });

  const goTest = run("go", ["test", "./internal/modelcfg", "-run", "CSV|Icon|Catalog", "-count=1"]);
  checks.push(check("go test ./internal/modelcfg -run 'CSV|Icon|Catalog'", goTest, {
    selector: "ok github.com/jixoai/keel/internal/modelcfg",
    observed: goTest.output.split("\n").pop(),
  }));

  const typecheck = run("nsh", ["check"], join(REPO, "web"));
  checks.push(check("cd web && nsh check", typecheck, {
    selector: "No type errors",
    observed: typecheck.output.split("\n").filter((line) => line.includes("No type errors")).join(" "),
  }));

  const tui = run("nsh", [
    "test", "--target", "tui",
    "src/data/provider-logos.test.ts",
    "src/data/models-json-icons.test.ts",
    "src/data/icon-image.test.ts",
    "src/data/model-catalog-lookup.test.ts",
    "src/data/provider-logo-match.test.ts",
    "src/data/provider-logo-raster.test.ts",
    "src/screens/settings-provider-logo.test.ts",
    "src/screens/settings-provider-logo.tui.test.tsx",
    "src/screens/settings-models.test.tsx",
  ], join(REPO, "web"));
  checks.push(check("nsh test --target tui (logo/catalog pure + provider editor)", tui, {
    selector: "tests: passed, 0 failed",
    observed: parseTuiTests(tui.output),
  }));

  const sizeLint = run(process.execPath, ["scripts/kit-size-lint.mjs", "--web", "web"]);
  checks.push(check("kit-size-lint", sizeLint, {
    selector: "kit-size-lint: clean",
    observed: sizeLint.output.split("\n")[0],
  }));
  const iconLint = run(process.execPath, ["scripts/kit-icon-lint.mjs", "--web", "web"]);
  checks.push(check("kit-icon-lint", iconLint, {
    selector: "kit-icon-lint: clean",
    observed: iconLint.output.split("\n")[0],
  }));
  const importsLint = run(process.execPath, ["scripts/kit-imports.mjs", "--web", "web"]);
  checks.push(check("kit-imports", importsLint, {
    selector: "kit-imports: clean",
    observed: importsLint.output.split("\n")[0],
  }));
  const diffCheck = run("git", ["diff", "--check"]);
  checks.push(check("git diff --check", diffCheck, {
    selector: "no whitespace errors",
    observed: diffCheck.output === "" ? "(empty)" : diffCheck.output,
  }));
  const citations = run(process.execPath, ["site/scripts/check-citations.mjs"]);
  checks.push(check("site check-citations", citations, {
    selector: "CITATIONS OK",
    observed: citations.output.split("\n").pop(),
  }));
  // The #717 composition lint (landed on main after this lane started): the
  // provider-logo field's screen-level draft signals carry reasoned inline
  // exemptions; a new bare-signal must stay at 0.
  const registryCheck = run(process.execPath, ["scripts/gen-weight-registry.mjs", "--check"]);
  checks.push(check("gen-weight-registry --check", registryCheck, {
    selector: "up to date",
    observed: registryCheck.output.split("\n").pop(),
  }));
  const compositionSelf = run(process.execPath, ["scripts/ui-composition-lint.mjs", "--self-test"]);
  checks.push(check("ui-composition-lint --self-test", compositionSelf, {
    selector: "self-test PASS",
    observed: compositionSelf.output.split("\n").pop(),
  }));
  const composition = run(process.execPath, ["scripts/ui-composition-lint.mjs", "--web", "web"]);
  checks.push(check("ui-composition-lint --web web", composition, {
    selector: "0 新增违例",
    observed: composition.output.split("\n").pop(),
  }));

  // The TUI run's log names each test case; store them so the HTML shows the
  // selector/state assertions that actually executed.
  ui.push({
    label: "provider editor logo: builtin picker (47 marks), rasterize 128×128, upload, auto-match",
    file: "web/src/screens/settings-provider-logo.tui.test.tsx",
    cases: tui.output.split("\n").filter((line) => line.includes("settings-provider-logo.tui.test.tsx ›")).map((line) => line.replace(/^.*› /, "").trim()),
    observed: parseTuiTests(tui.output),
  });

  // Cover the generated manifest's real values so the report binds the pack.
  const manifest = JSON.parse(readFileSync(join(REPO, "internal/modelcfg/catalog/models.csv.manifest.json"), "utf8"));
  const pack = {
    release: manifest.icons.pack.release,
    zipSha256: manifest.icons.pack.sha256,
    zipBytes: manifest.icons.pack.bytes,
    manifestSha256: manifest.icons.pack.manifestSha256,
    brands: manifest.icons.brandIcons,
    agents: manifest.icons.agentIcons,
    bundledAssets: manifest.icons.bundledAssets.length,
    bundledNames: manifest.icons.bundledAssets.map((asset) => asset.iconName),
    legacyAssets: (manifest.icons.legacyAssets ?? []).length,
    legacyNames: (manifest.icons.legacyAssets ?? []).map((asset) => asset.iconName),
  };
  const allAssets = [...manifest.icons.bundledAssets, ...(manifest.icons.legacyAssets ?? [])];
  const lossless = (() => {
    // Re-read every bundled file (all 41 manifest entries: 35 bundledAssets +
    // 6 legacyAssets) and assert its hash/bytes directly (the same rule
    // --check enforces).
    const { createHash: hash } = { createHash };
    const mismatches = [];
    for (const asset of allAssets) {
      for (const file of asset.files) {
        const bytes = readFileSync(join(REPO, "web/assets/provider-logos", file.file));
        if (bytes.length !== file.bytes || hash("sha256").update(bytes).digest("hex") !== file.sha256) {
          mismatches.push(file.file);
        }
      }
    }
    return { assets: allAssets.length, files: allAssets.reduce((sum, asset) => sum + asset.files.length, 0), mismatches };
  })();

  // The gate commands themselves may rewrite the query/session files or the
  // nsh lock (transient tooling output, never part of this change). Restore
  // those before measuring, so "clean at capture" describes the real product
  // tree the gates ran against.
  for (const transient of TRANSIENT_PATHS) {
    if (git(["status", "--porcelain", "--", transient]) !== "") {
      spawnSync("git", ["checkout", "--", transient], { cwd: REPO, encoding: "utf8" });
    }
  }
  const statusBefore = git(["status", "--porcelain"]).split("\n").filter((line) => line.trim() !== "");
  const dirtyPaths = statusBefore.filter((line) => {
    const path = line.slice(3).trim();
    return path !== "openspec/changes/keel-models-json-icons-raster/evidence/report.json" &&
      path !== "openspec/changes/keel-models-json-icons-raster/evidence/report.html" &&
      !TRANSIENT_PATHS.includes(path);
  });
  const uncovered = [
    ...checks.filter((row) => !row.ok).map((row) => row.label),
  ];
  uncovered.push(
    "Browser pixels: no browser package was built for this capture (web package build takes 10+ min on this machine and was not attempted). UI evidence is the real `nsh test --target tui` harness output above; no browser pixels are claimed.",
  );
  const report = {
    change: "keel-models-json-icons-raster",
    issue: "jixoai/keel#710",
    branch: git(["rev-parse", "--abbrev-ref", "HEAD"]),
    // The commit the gate commands ran against (git HEAD at capture, clean
    // tree). The report pair itself is committed in its child commit; the
    // workingTreeNote says so, so the binding is reproducible without a
    // circular self-referential hash.
    productCommit: git(["rev-parse", "HEAD"]),
    codeCommit: git(["rev-parse", "HEAD"]),
    workingTreeDirty: dirtyPaths.length > 0,
    dirtyPaths,
    workingTreeNote: dirtyPaths.length === 0
      ? "The tree was clean when the gates ran (productCommit); the only paths written afterwards are this report pair, committed in the child commit of productCommit."
      : `The tree had these uncommitted paths when the gates ran: ${dirtyPaths.join(", ")}`,
    // The main commit this branch was rebased onto (merge-base with
    // origin/main when that ref is fetched, else the pinned base).
    baseCommit: git(["merge-base", "HEAD", "origin/main"]) || "121365683",
    generatedAt: new Date().toISOString(),
    pack,
    bundledFiles: lossless,
    checks,
    ui,
    screenshots: [],
    screenshotsNote: "No browser package was built for this change capture (web package build takes 10+ min on this machine and was not attempted). All UI evidence is the real `nsh test --target tui` harness run above; no browser pixels are claimed.",
    uncovered,
    pass: checks.every((row) => row.ok),
    failures: checks.filter((row) => !row.ok).map((row) => row.label),
  };
  writeFileSync(REPORT_JSON, `${JSON.stringify(report, null, 2)}\n`);
  console.log(`evidence: report.json written (${checks.length} checks, pass=${report.pass})`);
} else if (!existsSync(REPORT_JSON)) {
  console.error("report.json is missing; run without --render-only first");
  process.exit(1);
}

const report = JSON.parse(readFileSync(REPORT_JSON, "utf8"));
const escape = (value) => String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const rows = report.checks.map((row) => `
  <tr class="${row.ok ? "ok" : "fail"}">
    <td>${escape(row.label)}</td>
    <td>${row.ok ? "PASS" : "FAIL"}</td>
    <td>${row.exitCode}</td>
    <td>${row.ms} ms</td>
    <td><code>${escape(row.command)}</code></td>
  </tr>
  <tr><td colspan="5"><pre>${escape(row.output)}</pre></td></tr>`).join("");
const html = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<title>Evidence · keel-models-json-icons-raster (#710)</title>
<style>
body{font:14px/1.5 system-ui,sans-serif;margin:24px;max-width:1200px;color:#111;background:#fff}
h1{font-size:20px}h2{font-size:16px;margin-top:28px}
table{border-collapse:collapse;width:100%}td,th{border:1px solid #ddd;padding:6px 8px;vertical-align:top;text-align:left}
tr.ok td:nth-child(2){color:#0a7d2e;font-weight:600}tr.fail td:nth-child(2){color:#b42318;font-weight:600}
pre{white-space:pre-wrap;word-break:break-word;margin:0;font:12px/1.45 ui-monospace,monospace;background:#f6f6f6;padding:8px}
code{font:12px ui-monospace,monospace;background:#f0f0f0;padding:1px 4px}
.kv{display:grid;grid-template-columns:180px 1fr;gap:4px 12px}
</style></head><body>
<h1>Evidence · keel-models-json-icons-raster (jixoai/keel#710)</h1>
<div class="kv">
  <div>branch</div><div><code>${escape(report.branch)}</code></div>
  <div>productCommit</div><div><code>${escape(report.productCommit ?? report.codeCommit)}</code>${report.workingTreeDirty ? " (working tree had uncommitted paths during capture; see workingTreeNote)" : " (clean tree at capture)"}</div>
  <div>baseCommit</div><div><code>${escape(report.baseCommit)}</code></div>
  <div>generatedAt</div><div>${escape(report.generatedAt)}</div>
  <div>pack</div><div>release <code>${escape(report.pack.release)}</code> · zip sha256 <code>${escape(report.pack.zipSha256)}</code> (${report.pack.zipBytes} B) · manifest sha256 <code>${escape(report.pack.manifestSha256)}</code></div>
  <div>bundled</div><div>${report.pack.brands} brand + ${report.pack.agents} agent = 41 manifest entries → ${report.pack.bundledAssets} bundledAssets + ${report.pack.legacyAssets ?? 0} legacyAssets · ${report.bundledFiles.files} files verified · mismatches ${report.bundledFiles.mismatches.length}</div>
  <div>pass</div><div><strong>${report.pass ? "PASS" : "FAIL"}</strong>${report.failures.length ? ` (${escape(report.failures.join(", "))})` : ""}</div>
  <div>screenshots</div><div>${escape(report.screenshotsNote ?? "")}</div>
  <div>workingTreeNote</div><div>${escape(report.workingTreeNote ?? "")}</div>
</div>
<h2>Gate runs (real observed output)</h2>
<table><thead><tr><th>check</th><th>result</th><th>exit</th><th>time</th><th>command</th></tr></thead><tbody>${rows}</tbody></table>
<h2>TUI harness cases</h2>
${report.ui.map((row) => `<h3>${escape(row.label)}</h3><div><code>${escape(row.file)}</code></div><ul>${row.cases.map((item) => `<li>${escape(item)}</li>`).join("")}</ul><pre>${escape(JSON.stringify(row.observed, null, 2))}</pre>`).join("")}
<h2>UNCOVERED</h2>
<ul>${(report.uncovered ?? report.failures).map((item) => `<li>${escape(item)}</li>`).join("") || "<li>(none recorded)</li>"}</ul>
<p><small>Generated by <code>openspec/changes/keel-models-json-icons-raster/evidence/capture.mjs</code> — every output is the observed command result, not prose.</small></p>
</body></html>
`;
writeFileSync(REPORT_HTML, html);
console.log(`evidence: report.html written (${REPORT_HTML})`);
