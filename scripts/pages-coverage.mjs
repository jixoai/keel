#!/usr/bin/env node
// pages-coverage.mjs — the page/composite coverage inventory gate (#478/#464).
//
// One single source: web/kit/preview/pages-coverage.md. This script reads that
// table, the real `Route` union (web/src/data/route.ts), the real preview
// manifest (web/kit/preview/preview-manifest.tsx) and the generated preview
// registry (web/kit/preview/preview-registry.generated.tsx), then computes the
// preview/UNCOVERED counts and the UNCOVERED list from that data. It writes
// web/kit/preview/pages-coverage.generated.ts so the preview UI and the kit
// tests consume the same computed numbers instead of a second inventory.
//
// Usage (cwd-independent):
//   node scripts/pages-coverage.mjs            # print the computed summary
//   node scripts/pages-coverage.mjs --write    # regenerate the generated TS
//   node scripts/pages-coverage.mjs --check    # fail on stale data / broken rows
//
// Exit codes: 0 = every measured rule passed, 1 = a rule failed, 2 = setup
// error (missing input or parser).
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
// The workspace's OpenSpec toolchain ships the compiler API; a local
// node_modules/typescript wins when the repo is installed normally.
const ts = (() => {
  try { return require("typescript"); } catch {
    try { return createRequire(require.resolve("@fission-ai/openspec"))("typescript"); }
    catch { throw new Error("pages-coverage requires the workspace TypeScript parser (typescript or the installed OpenSpec toolchain)"); }
  }
})();

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "..");
const args = new Set(process.argv.slice(2));
const WRITE = args.has("--write");
const CHECK = args.has("--check");

const PATHS = {
  coverage: path.join(ROOT, "web/kit/preview/pages-coverage.md"),
  route: path.join(ROOT, "web/src/data/route.ts"),
  manifest: path.join(ROOT, "web/kit/preview/preview-manifest.tsx"),
  registry: path.join(ROOT, "web/kit/preview/preview-registry.generated.tsx"),
  pagesRegistry: path.join(ROOT, "web/kit/preview/pages-registry.generated.tsx"),
  kitManifest: path.join(ROOT, "web/kit/kit-manifest.tsx"),
  kitRegistry: path.join(ROOT, "web/kit/kit-registry.generated.tsx"),
  generated: path.join(ROOT, "web/kit/preview/pages-coverage.generated.ts"),
};

const fail = (message) => { throw new Error(message); };
const read = (file) => {
  if (!fs.existsSync(file)) fail(`missing input: ${path.relative(ROOT, file)}`);
  return fs.readFileSync(file, "utf8");
};

// ---------------------------------------------------------------------------
// The markdown table.

const KINDS = new Set(["route", "gate", "composite"]);
const STATUSES = new Set(["preview", "uncovered"]);

function parseCoverage(markdown) {
  const rows = [];
  const problems = [];
  for (const line of markdown.split("\n")) {
    if (!line.startsWith("| ") || line.startsWith("|---") || line.startsWith("| id ")) continue;
    const cells = line.slice(1, line.endsWith("|") ? -1 : undefined).split("|").map((cell) => cell.trim());
    if (cells.length !== 6) { problems.push(`row has ${cells.length} columns, expected 6: ${line.slice(0, 80)}`); continue; }
    const [id, kind, status, entry, owner, note] = cells;
    if (!id) { problems.push(`row without id: ${line.slice(0, 80)}`); continue; }
    if (!KINDS.has(kind)) { problems.push(`${id}: unknown kind ${JSON.stringify(kind)}`); continue; }
    if (!STATUSES.has(status)) { problems.push(`${id}: unknown status ${JSON.stringify(status)}`); continue; }
    if (!owner) problems.push(`${id}: empty owner`);
    if (!note) problems.push(`${id}: empty note/reason`);
    if (status === "preview" && !entry) problems.push(`${id}: preview row has no entry`);
    if (status === "uncovered" && entry) problems.push(`${id}: uncovered row must not name an entry`);
    rows.push({ id, kind, status, entry, owner, note });
  }
  const duplicates = rows.map((row) => row.id).filter((id, index, all) => all.indexOf(id) !== index);
  for (const id of new Set(duplicates)) problems.push(`${id}: duplicate row`);
  return { rows, problems };
}

// ---------------------------------------------------------------------------
// The real Route union.

function parseRoutes(source) {
  const match = /export type Route\s*=([\s\S]*?);/.exec(source);
  if (!match) fail("route.ts: missing `export type Route = ...`");
  return [...match[1].matchAll(/"([^"]+)"/g)].map((item) => item[1]);
}

// ---------------------------------------------------------------------------
// The real manifests: every entry literal declares a static `name`. The
// registry generator reads the same literals, so an entry cannot exist only in
// this script.

function manifestEntries(source, file, variableName) {
  const parsed = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  if (parsed.parseDiagnostics.length) fail(`${path.relative(ROOT, file)} has parse diagnostics: ${ts.flattenDiagnosticMessageText(parsed.parseDiagnostics[0].messageText, " ")}`);
  let root = null;
  const findVariable = (node) => {
    if (root) return;
    if (ts.isVariableDeclaration(node) && node.name.getText(parsed) === variableName) {
      let value = node.initializer;
      while (value && (ts.isAsExpression(value) || ts.isSatisfiesExpression(value) || ts.isParenthesizedExpression(value))) value = value.expression;
      root = value;
    }
    ts.forEachChild(node, findVariable);
  };
  findVariable(parsed);
  if (!root) fail(`${path.relative(ROOT, file)}: missing static ${variableName}`);
  const entries = new Map();
  const propertyOf = (node, name) => node.properties.find((item) => ts.isPropertyAssignment(item) && item.name.getText(parsed).replace(/^["']|["']$/g, "") === name);
  const stringProperty = (node, name) => {
    const property = propertyOf(node, name);
    return property && ts.isStringLiteralLike(property.initializer) ? property.initializer.text : null;
  };
  const visit = (node) => {
    if (ts.isObjectLiteralExpression(node) && propertyOf(node, "name")) {
      const name = stringProperty(node, "name");
      if (name) {
        const sourceKind = stringProperty(node, "source") ?? (variableName === "PREVIEW_MANIFEST" ? "preview" : "kit");
        entries.set(name, { name, source: sourceKind, category: sourceKind === "page" ? "page" : "composite" });
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(root);
  return entries;
}

function parseRegistry(source, variableName) {
  const block = new RegExp(`export const ${variableName}[\\s\\S]*?=\\s*\\{([\\s\\S]*?)\\};`).exec(source);
  if (!block) fail(`${variableName}: missing registry block`);
  return new Set([...block[1].matchAll(/"([^"]+)"\s*:/g)].map((item) => item[1]));
}

// ---------------------------------------------------------------------------
// Compute.

const { rows, problems } = parseCoverage(read(PATHS.coverage));
const routes = parseRoutes(read(PATHS.route));
const previewManifest = manifestEntries(read(PATHS.manifest), PATHS.manifest, "PREVIEW_MANIFEST");
const kitManifest = manifestEntries(read(PATHS.kitManifest), PATHS.kitManifest, "KIT_MANIFEST");
const previewRegistry = parseRegistry(read(PATHS.registry), "previewComponents");
const pageRegistry = parseRegistry(read(PATHS.pagesRegistry), "pageComponents");
const kitRegistry = parseRegistry(read(PATHS.kitRegistry), "kitComponents");

const rowIds = new Set(rows.map((row) => row.id));
const routeRows = rows.filter((row) => row.kind === "route");
const missingRoutes = routes.filter((route) => !routeRows.some((row) => row.id === route));
for (const route of missingRoutes) problems.push(`missing route row: ${route}`);
const extraRoutes = routeRows.filter((row) => !routes.includes(row.id)).map((row) => row.id);

const resolved = rows.filter((row) => row.status === "preview").map((row) => {
  const previewEntry = previewManifest.get(row.entry);
  const kitEntry = kitManifest.get(row.entry);
  const entry = previewEntry ?? kitEntry;
  const inRegistry = previewEntry
    ? (previewEntry.source === "page" || previewEntry.source === "composite" ? pageRegistry : previewRegistry).has(row.entry)
    : kitRegistry.has(row.entry);
  if (!entry) problems.push(`${row.id}: preview entry ${row.entry} is missing from both manifests`);
  if (!inRegistry) problems.push(`${row.id}: preview entry ${row.entry} has no generated renderer`);
  return { ...row, manifestSource: entry?.source ?? null, registryRenderer: inRegistry };
});

const pageEntries = [...previewManifest.values()].filter((entry) => entry.source === "page" || entry.source === "composite");
const uncoveredPageEntries = pageEntries.filter((entry) => !rows.some((row) => row.status === "preview" && row.entry === entry.name));
for (const entry of uncoveredPageEntries) problems.push(`page/composite manifest entry has no coverage row: ${entry.name}`);

const previewRows = resolved.filter((row) => row.manifestSource && row.registryRenderer);
const uncoveredRows = rows.filter((row) => row.status === "uncovered");
const summary = {
  source: "web/kit/preview/pages-coverage.md",
  total: rows.length,
  preview: previewRows.length,
  uncovered: uncoveredRows.length + resolved.filter((row) => !row.manifestSource || !row.registryRenderer).length,
  routes: routes.length,
  routeRows: routeRows.length,
  pageEntries: pageEntries.length,
  previewEntries: previewRows.map((row) => row.entry),
  uncoveredIds: uncoveredRows.map((row) => row.id),
  extraRoutes,
  problems,
};

const generated = `// GENERATED by scripts/pages-coverage.mjs — do not edit by hand.
// Source: ${summary.source}
export type PagesCoverageStatus = "preview" | "uncovered";
export type PagesCoverageKind = "route" | "gate" | "composite";
export type PagesCoverageRow = {
  id: string;
  kind: PagesCoverageKind;
  status: PagesCoverageStatus;
  entry: string;
  owner: string;
  note: string;
};
export const PAGES_COVERAGE_ROWS: readonly PagesCoverageRow[] = [
${rows.map((row) => `  { id: ${JSON.stringify(row.id)}, kind: ${JSON.stringify(row.kind)}, status: ${JSON.stringify(row.status)}, entry: ${JSON.stringify(row.entry)}, owner: ${JSON.stringify(row.owner)}, note: ${JSON.stringify(row.note)} },`).join("\n")}
];
export const PAGES_COVERAGE_SUMMARY = {
  source: ${JSON.stringify(summary.source)},
  total: ${summary.total},
  preview: ${summary.preview},
  uncovered: ${summary.uncovered},
  routes: ${summary.routes},
  routeRows: ${summary.routeRows},
  pageEntries: ${summary.pageEntries},
  previewEntries: ${JSON.stringify(summary.previewEntries)},
  uncoveredIds: ${JSON.stringify(summary.uncoveredIds)},
} as const;
`;

const problemsText = summary.problems.length ? `\nproblems:\n  - ${summary.problems.join("\n  - ")}` : "";
const printSummary = () => {
  console.log(`pages-coverage: total=${summary.total} preview=${summary.preview} uncovered=${summary.uncovered} routes=${summary.routes} routeRows=${summary.routeRows} pageEntries=${summary.pageEntries}`);
  console.log(JSON.stringify(summary, null, 2));
};

if (WRITE) {
  fs.writeFileSync(PATHS.generated, generated);
  console.log(`pages-coverage: wrote ${path.relative(ROOT, PATHS.generated)}`);
  printSummary();
  if (summary.problems.length) { console.error(problemsText); process.exit(1); }
  process.exit(0);
}

if (CHECK) {
  const actual = fs.existsSync(PATHS.generated) ? fs.readFileSync(PATHS.generated, "utf8") : null;
  if (actual !== generated) {
    summary.problems.push("pages-coverage.generated.ts is stale; run `node scripts/pages-coverage.mjs --write`");
  }
  printSummary();
  if (summary.problems.length) {
    console.error(problemsText);
    console.error("pages-coverage: FAIL");
    process.exit(1);
  }
  console.log("pages-coverage: PASS");
  process.exit(0);
}

printSummary();
if (summary.problems.length) { console.error(problemsText); process.exit(1); }
