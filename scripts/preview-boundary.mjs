#!/usr/bin/env node
// preview-boundary.mjs — the preview-only import/bundle boundary gate.
//
// `web/kit/preview/**` is the standalone ComponentsPreview's own source. It is
// reachable ONLY from the standalone host (`web/kit/App.tsx` →
// `ComponentsPreview.tsx` → preview modules). Three rules follow, and they fail
// in different ways, so each is reported separately:
//
//   graph     — the product graph (`web/src/**`, `web/App.tsx`,
//               `web/kit/KitGallery.tsx`, `web/kit/kit-manifest.tsx`) imports
//               no module under `web/kit/preview/`. A transitive closure over
//               real import/export/require/dynamic-import specifiers, so a
//               re-export in the middle cannot hide the origin; every edge into
//               the subtree is reported with the importing file and line.
//
//   manifest  — the preview manifest composes entries as metadata only: it
//               MUST NOT import a renderer. The renderer is resolved by the
//               *generated* `preview-registry.generated.tsx`; keeping
//               `preview-manifest.tsx` import-free is what stops
//               `KIT_MANIFEST` (a product input, via `kit/KitGallery.tsx`)
//               from dragging preview renderers into the product bundle.
//
//   package   — a product package directory must contain no preview renderer
//               module path or preview-only identifier. Run against a freshly
//               built product bundle this proves the artifact, not just the
//               source. An absent/unreadable package is UNCOVERED, never PASS.
//
// Usage (cwd-independent; the gates call this shape):
//   node scripts/preview-boundary.mjs --web web --kit web/kit
//   node scripts/preview-boundary.mjs --web web --kit web/kit --package <product dist dir>
//   node scripts/preview-boundary.mjs --self-test
//
// Verdicts and exit codes — a missing or unread product package is never a
// clean exit, and the summary line always names the package row it did not
// measure:
//
//   preview-boundary: PASS        all three rules measured and clean        -> 0
//   preview-boundary: SOURCE-PASS graph+manifest clean, no --package asked  -> 0
//                                 (package=NOT-REQUESTED, never a proof of
//                                  the product artifact)
//   preview-boundary: FAIL        at least one violation, or a broken
//                                 --self-test control                       -> 1
//   preview-boundary: UNCOVERED   --package given but the directory is
//                                 absent/partial/no-app-bundle, so the
//                                 bundle boundary was not read               -> 3
//   usage/setup error                                                       -> 2
//
// Exit 3 is deliberately not 0 and not 1: it means "the source graph and the
// manifest are clean but the artifact proof is missing", which a gate must
// surface as incomplete instead of silently green.
//
// `--self-test` is a real negative control: it builds fixture trees in temp
// dirs that MUST trip each rule and clean twins that MUST NOT, then reports.
// A control that stops rejecting is a gate failure, not a warning.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(HERE, "..");

const SKIP_DIRS = new Set(["node_modules", ".git"]);
/** Build output (dist, dist-<run>) is never source. */
const isBuildDir = (name) => name === "dist" || name.startsWith("dist-");
const SOURCE_FILE = /\.(tsx?|jsx?|mjs|cjs)$/;
const BUNDLE_FILE = /\.(js|mjs|html|json|css)$/;

/** The production surfaces that must never reach preview source. */
const PRODUCT_GRAPH_ROOTS = [
  { path: "web/src", kind: "directory" },
  { path: "web/App.tsx", kind: "file" },
  { path: "web/kit/KitGallery.tsx", kind: "file" },
  { path: "web/kit/kit-manifest.tsx", kind: "file" },
];

/** Preview module paths a product bundle must not reference. */
const PREVIEW_MODULE_MARKERS = [
  "preview/container-proof",
  "preview/components-canvas",
  "preview-registry.generated",
  "preview-manifest",
];

/** Preview-only identifiers a product bundle must not carry. */
const PREVIEW_BUNDLE_MARKERS = [
  { token: "ContainerProof", why: "preview-only renderer id" },
  { token: "ui-preview-container-child", why: "preview container-proof child class" },
  { token: "ui-preview-support-unsupported", why: "preview unsupported-state class" },
  { token: "previewComponentSources", why: "generated preview registry metadata" },
  { token: "PREVIEW_MANIFEST", why: "preview inventory" },
];

// ---------------------------------------------------------------------------
// Source reading

function listSources(root, files = []) {
  let entries;
  try {
    entries = fs.readdirSync(root, { withFileTypes: true });
  } catch {
    return files;
  }
  for (const entry of entries) {
    const full = path.join(root, entry.name);
    if (entry.isDirectory()) {
      if (SKIP_DIRS.has(entry.name) || entry.name.startsWith(".") || isBuildDir(entry.name)) continue;
      listSources(full, files);
    } else if (SOURCE_FILE.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/**
 * Specifiers of one file: static `from "x"`, bare `import "x"`, `import("x")`
 * and `require("x")`. Block comments are blanked with their newlines kept, so a
 * prose sentence about preview imports is never a violation; line numbers still
 * match the source.
 */
function specifiersOf(file) {
  const source = fs.readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, (comment) =>
    comment.replace(/[^\n]/g, " "),
  );
  const specifiers = [];
  const patterns = [
    /\bfrom\s*["']([^"']+)["']/g,
    /\bimport\s*["']([^"']+)["']/g,
    /\bimport\s*\(\s*["']([^"']+)["']\s*\)/g,
    /\brequire\s*\(\s*["']([^"']+)["']\s*\)/g,
  ];
  for (const pattern of patterns) {
    for (const match of source.matchAll(pattern)) specifiers.push({ specifier: match[1], index: match.index });
  }
  return { specifiers, source };
}

/** 1-based line of an index in `source`. */
function lineAt(source, index) {
  let line = 1;
  for (let i = 0; i < index && i < source.length; i++) if (source[i] === "\n") line++;
  return line;
}

/** A relative/absolute specifier resolved to a real source file, or null. */
function resolveSpecifier(repoRoot, fromFile, specifier) {
  if (!specifier.startsWith(".") && !specifier.startsWith("/")) return null;
  const base = specifier.startsWith("/") ? path.join(repoRoot, specifier) : path.resolve(path.dirname(fromFile), specifier);
  const candidates = [
    base,
    `${base}.ts`,
    `${base}.tsx`,
    `${base}.js`,
    `${base}.jsx`,
    `${base}.mjs`,
    `${base}.cjs`,
    path.join(base, "index.ts"),
    path.join(base, "index.tsx"),
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
  }
  return null;
}

function isUnderPreview(file, previewRoot) {
  return file === previewRoot || file.startsWith(`${previewRoot}${path.sep}`);
}

// ---------------------------------------------------------------------------
// Graph rule

/**
 * Transitive closure of the product graph. Every edge resolving into the
 * preview subtree is a violation attributed to its importer, and the closure
 * does not continue through it (the module is already the finding).
 */
function scanGraph(repoRoot) {
  const previewRoot = path.join(repoRoot, "web", "kit", "preview");
  const roots = [];
  for (const entry of PRODUCT_GRAPH_ROOTS) {
    const full = path.join(repoRoot, entry.path);
    if (!fs.existsSync(full)) continue;
    if (entry.kind === "directory") roots.push(...listSources(full));
    else if (SOURCE_FILE.test(full)) roots.push(full);
  }
  const violations = [];
  const seen = new Set();
  const queue = roots.map((file) => ({ file, from: null }));
  while (queue.length) {
    const { file, from } = queue.shift();
    if (seen.has(file)) continue;
    seen.add(file);
    if (isUnderPreview(file, previewRoot)) {
      violations.push({
        rule: "graph",
        file: path.relative(repoRoot, file),
        importing: from?.file ? path.relative(repoRoot, from.file) : path.relative(repoRoot, file),
        line: from?.line ?? 1,
        reason: "the product graph reaches web/kit/preview/**",
      });
      continue;
    }
    const { specifiers, source } = specifiersOf(file);
    for (const { specifier, index } of specifiers) {
      const target = resolveSpecifier(repoRoot, file, specifier);
      if (!target) continue;
      if (isUnderPreview(target, previewRoot)) {
        violations.push({
          rule: "graph",
          file: path.relative(repoRoot, target),
          importing: path.relative(repoRoot, file),
          line: lineAt(source, index),
          reason: `the product graph imports preview source through "${specifier}"`,
        });
        continue;
      }
      queue.push({ file: target, from: { file, line: lineAt(source, index) } });
    }
  }
  return { violations, roots: roots.map((file) => path.relative(repoRoot, file)), files: [...seen].map((file) => path.relative(repoRoot, file)) };
}

// ---------------------------------------------------------------------------
// Manifest rule

/**
 * The manifest must be metadata only. Repository-internal import targets are
 * renderers unless they are on this short allowlist of inventory/token modules
 * — the manifest derives ids and states from the shared kit inventory and reads
 * tokens, and both are metadata. Everything else (a kit component, a preview
 * renderer, the generated registry) is a renderer, which only the generated
 * registry may import.
 */
const MANIFEST_METADATA_MODULES = [
  "web/kit/kit-manifest.tsx",
  "web/src/ui/kit/tokens.ts",
];

function isManifestMetadataTarget(repoRoot, target, manifestFile) {
  const relative = path.relative(repoRoot, target).split(path.sep).join("/");
  if (relative === path.relative(repoRoot, manifestFile).split(path.sep).join("/")) return true;
  return MANIFEST_METADATA_MODULES.includes(relative);
}

/**
 * The preview manifest must be metadata only. Repository-internal import targets
 * outside the metadata allowlist are renderer modules. External specifiers
 * (`nsh`) are not renderers.
 */
function scanManifest(repoRoot, manifestFile) {
  if (!fs.existsSync(manifestFile)) {
    return { violations: [{ rule: "manifest", file: path.relative(repoRoot, manifestFile), reason: "preview manifest is missing; the inventory has no single source" }], imports: [] };
  }
  const { specifiers, source } = specifiersOf(manifestFile);
  const violations = [];
  const imports = [];
  for (const { specifier, index } of specifiers) {
    const line = lineAt(source, index);
    const target = resolveSpecifier(repoRoot, manifestFile, specifier);
    const renderer = Boolean(target) && !isManifestMetadataTarget(repoRoot, target, manifestFile);
    imports.push({ specifier, line, target: target ? path.relative(repoRoot, target) : "(external)", renderer });
    if (renderer) {
      violations.push({
        rule: "manifest",
        file: path.relative(repoRoot, manifestFile),
        line,
        reason: `the preview manifest imports a renderer module "${specifier}"; renderers are resolved by the generated registry only`,
      });
    }
  }
  return { violations, imports };
}

// ---------------------------------------------------------------------------
// Package rule

/**
 * Bundle files of a package dir. `.br`/`.gz` twins are skipped: same bytes compressed.
 * Returns null when the directory has no readable bundle at all.
 */
function listBundleFiles(dir, files = []) {
  let entries;
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    return files;
  }
  for (const entry of entries) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!entry.name.startsWith(".")) listBundleFiles(full, files);
    } else if (BUNDLE_FILE.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/**
 * The app bundle an NSH web package writes (`app.<hash>.js` at the package
 * root). Without it the directory is a partial build — a failed package leaves
 * exactly this shape — and scanning it would "pass" a boundary it never read.
 * That is the difference between a measured PASS and a silent false green.
 */
function hasAppBundle(packageDir, files) {
  return files.some((file) => /^app[.\-][0-9a-z]+\.js$/.test(path.basename(file)) && path.dirname(file) === packageDir);
}

function scanPackage(packageDir, repoRoot = REPO) {
  if (!fs.existsSync(packageDir)) {
    return { status: "UNCOVERED", reason: `product package directory is absent: ${packageDir}`, violations: [], scannedFiles: [] };
  }
  const files = listBundleFiles(packageDir);
  if (!files.length) {
    return { status: "UNCOVERED", reason: `product package directory has no readable bundle file: ${packageDir}`, violations: [], scannedFiles: [] };
  }
  if (!hasAppBundle(packageDir, files)) {
    return {
      status: "UNCOVERED",
      reason: `product package has no app bundle at its root (${packageDir}): a failed or partial package, so the product bundle boundary was not read`,
      violations: [],
      scannedFiles: files.map((file) => path.relative(repoRoot, file)),
    };
  }
  const violations = [];
  for (const file of files) {
    const text = fs.readFileSync(file, "utf8");
    const relative = path.relative(repoRoot, file);
    const display = relative.startsWith("..") ? path.basename(file) : relative;
    for (const marker of PREVIEW_BUNDLE_MARKERS) {
      const count = text.split(marker.token).length - 1;
      if (count > 0) violations.push({ rule: "package", file: display, token: marker.token, count, reason: `the product bundle carries ${marker.token} (${marker.why})` });
    }
    for (const marker of PREVIEW_MODULE_MARKERS) {
      if (text.includes(marker)) violations.push({ rule: "package", file: display, token: marker, count: text.split(marker).length - 1, reason: `the product bundle references the preview module path "${marker}"` });
    }
  }
  return { status: violations.length ? "FAIL" : "PASS", violations, scannedFiles: files.map((file) => path.relative(repoRoot, file)) };
}

// ---------------------------------------------------------------------------
// --self-test: negative controls over temp fixtures.

function fixtureRepo(files) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "preview-boundary-"));
  for (const [relative, contents] of Object.entries(files)) {
    const full = path.join(dir, relative);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, `${contents}\n`);
  }
  return dir;
}

/** One test case: build the fixture, run, assert, clean up. */
function caseStudy(problems, label, files, assertion) {
  const dir = fixtureRepo(files);
  try {
    assertion(dir);
  } catch (error) {
    problems.push(`${label}: threw ${error.message}`);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

function runSelfTest() {
  const problems = [];
  const detail = [];
  // Counted, not written down: the summary line is derived from the controls
  // that actually ran, so a prose/README count cannot drift from the code.
  const controls = { accept: 0, reject: 0 };
  const expectReject = (label, condition, message) => {
    controls.reject++;
    if (!condition) problems.push(message ?? `${label}: the reject control did not reject`);
  };
  const expectAccept = (label, condition, message) => {
    controls.accept++;
    if (!condition) problems.push(message ?? `${label}: the accept control did not accept`);
  };

  // 1. Dirty graph: KitGallery imports a preview renderer directly, and web/src
  //    reaches it through a one-hop re-export. Both edges must be reported, and
  //    each finding must carry the importing file:line.
  caseStudy(problems, "dirty graph", {
    "web/src/screens/re-export.ts": 'export {\n  ContainerProof\n} from "../../kit/preview/container-proof";',
    "web/src/screens/product.tsx": 'import { ContainerProof } from "./re-export";\nexport const Screen = () => <ContainerProof width={320} />;',
    "web/App.tsx": 'import { Screen } from "./src/screens/product";\nexport const App = () => <Screen />;',
    "web/kit/KitGallery.tsx": 'import { ComponentsCanvas } from "./preview/components-canvas";\nexport const Gallery = () => <ComponentsCanvas />;',
    "web/kit/kit-manifest.tsx": "export const KIT_MANIFEST = [];",
    "web/kit/preview/container-proof.tsx": "export function ContainerProof() { return null; }",
    "web/kit/preview/components-canvas.tsx": 'import { ContainerProof } from "./container-proof";\nexport const ComponentsCanvas = () => null;',
    "web/kit/preview/preview-manifest.tsx": 'export const PREVIEW_MANIFEST = [{ name: "ContainerProof" }];',
  }, (dir) => {
    const result = scanGraph(dir);
    const graph = result.violations.filter((violation) => violation.rule === "graph");
    expectReject("dirty graph", graph.length > 0, "dirty graph: produced no graph violation (the control is broken)");
    expectReject(
      "dirty graph: direct KitGallery edge",
      graph.some((violation) => violation.importing === "web/kit/KitGallery.tsx"),
      "dirty graph: missed the direct KitGallery.tsx -> preview import",
    );
    expectReject(
      "dirty graph: re-exported web/src edge",
      graph.some((violation) => violation.importing === "web/src/screens/re-export.ts"),
      "dirty graph: missed the re-exported preview import from web/src",
    );
    expectReject("dirty graph: line numbers", graph.every((violation) => violation.line > 0), "dirty graph: a violation lacks a line number");
    // The printed finding must carry the importer AND the target: the old
    // output named only the target and read as if the preview module were at
    // fault. This asserts the exact rendered line shape.
    const rendered = formatViolation(graph.find((violation) => violation.importing === "web/kit/KitGallery.tsx"));
    expectReject(
      "dirty graph: printed importer+target",
      rendered.startsWith("  web/kit/KitGallery.tsx:") && rendered.includes("imports web/kit/preview/components-canvas.tsx"),
      `dirty graph: the printed finding does not name importer:line then the target: ${rendered}`,
    );
    detail.push(`dirty graph: ${graph.length} violation(s), both edges reported with importer:line + target`);
  });

  // 2. Clean twin of the same shape: must scan clean.
  caseStudy(problems, "clean graph", {
    "web/src/screens/product.tsx": 'import { Button } from "../ui/kit";\nexport const Screen = () => null;',
    "web/App.tsx": 'import { Screen } from "./src/screens/product";\nexport const App = () => <Screen />;',
    "web/kit/KitGallery.tsx": 'import { KIT_MANIFEST } from "./kit-manifest";\nexport const Gallery = () => null;',
    "web/kit/kit-manifest.tsx": "export const KIT_MANIFEST = [];",
    "web/kit/preview/container-proof.tsx": "export function ContainerProof() { return null; }",
    "web/kit/preview/preview-manifest.tsx": 'export const PREVIEW_MANIFEST = [{ name: "ContainerProof" }];',
  }, (dir) => {
    const result = scanGraph(dir);
    expectAccept(
      "clean graph",
      result.violations.length === 0,
      `clean graph: still reports ${result.violations.length} violation(s): ${result.violations.map((violation) => `${violation.rule} ${violation.importing ?? violation.file}`).join("; ")}`,
    );
    detail.push("clean graph: 0 violations");
  });

  // 3. Manifest importing its renderer must be rejected.
  caseStudy(problems, "manifest imports renderer", {
    "web/kit/preview/container-proof.tsx": "export function ContainerProof() { return null; }",
    "web/kit/preview/preview-manifest.tsx": 'import { ContainerProof } from "./container-proof";\nexport const PREVIEW_MANIFEST = [{ name: "ContainerProof" }];',
    "web/kit/kit-manifest.tsx": "export const KIT_MANIFEST = [];",
  }, (dir) => {
    const result = scanManifest(dir, path.join(dir, "web", "kit", "preview", "preview-manifest.tsx"));
    expectReject("manifest imports renderer", result.violations.length > 0, "manifest imports renderer: produced no manifest violation");
    expectReject(
      "manifest imports renderer: line numbers",
      result.violations.every((violation) => violation.line > 0),
      "manifest imports renderer: violation lacks a line number",
    );
    detail.push("manifest imports renderer: rejected");
  });

  // 4. Metadata-only manifest must be accepted (a manifest legitimately imports
  //    the kit inventory it derives its entries from).
  caseStudy(problems, "manifest metadata only", {
    "web/kit/preview/container-proof.tsx": "export function ContainerProof() { return null; }",
    "web/kit/preview/preview-manifest.tsx": 'import { KIT_MANIFEST } from "../kit-manifest";\nexport const COMPONENTS_MANIFEST = [...KIT_MANIFEST];',
    "web/kit/kit-manifest.tsx": "export const KIT_MANIFEST = [];",
  }, (dir) => {
    const result = scanManifest(dir, path.join(dir, "web", "kit", "preview", "preview-manifest.tsx"));
    expectAccept(
      "manifest metadata only",
      result.violations.length === 0,
      `manifest metadata only: reported ${result.violations.length} violation(s), want 0`,
    );
    detail.push("manifest metadata only: accepted");
  });

  // 5. A product bundle carrying preview identifiers must fail, and a clean
  //    bundle must pass.
  caseStudy(problems, "dirty package", { "dist/app.abc12345.js": "var x={id:`ContainerProof`};var y=`ui-preview-container-child`;" }, (dir) => {
    const result = scanPackage(path.join(dir, "dist"));
    expectReject("dirty package", result.status === "FAIL", `dirty package: reported ${result.status}, want FAIL`);
    const tokens = result.violations.map((violation) => violation.token);
    expectReject(
      "dirty package: both markers",
      tokens.includes("ContainerProof") && tokens.includes("ui-preview-container-child"),
      `dirty package: reported ${JSON.stringify(tokens)}, want both markers`,
    );
    detail.push(`dirty package: ${result.violations.length} violation(s)`);
  });
  caseStudy(problems, "clean package", { "dist/app.abc12345.js": "var x={id:`Button`};var y=`Keel UI Kit Gallery`;" }, (dir) => {
    const result = scanPackage(path.join(dir, "dist"));
    expectAccept("clean package", result.status === "PASS", `clean package: reported ${result.status}, want PASS`);
    detail.push("clean package: PASS");
  });

  // 5b. A partial package (files but no app bundle — what a failed package
  //     leaves) is UNCOVERED, never PASS: scanning a bundle-less directory would
  //     report a boundary it never read.
  caseStudy(problems, "partial package", { "dist/nsh.ed4d4f2426.js": "var runtime=1;", "dist/browser.51da39d2f0/index.html": "<html></html>" }, (dir) => {
    const result = scanPackage(path.join(dir, "dist"));
    expectReject("partial package", result.status === "UNCOVERED", `partial package: reported ${result.status}, want UNCOVERED`);
    detail.push("partial package: UNCOVERED");
  });

  // 5c. The verdict gate itself: source-clean with a package that was never
  //     measured must NOT end in an overall PASS. This is the P1 the earlier
  //     bundle shipped — a text scan over a directory with no app bundle, or a
  //     run with no --package at all, printed the same "PASS" as a measured one.
  //     Asserted on the verdict function, not on prose.
  expectReject(
    "verdict: no --package is SOURCE-PASS, never PASS",
    verdictFor({ graph: 0, manifest: 0, packageStatus: "NOT-REQUESTED" }) === "SOURCE-PASS",
    `verdict: a run without --package returned ${verdictFor({ graph: 0, manifest: 0, packageStatus: "NOT-REQUESTED" })}`,
  );
  expectReject(
    "verdict: unread package is UNCOVERED, never PASS",
    verdictFor({ graph: 0, manifest: 0, packageStatus: "UNCOVERED" }) === "UNCOVERED",
    `verdict: an unread package returned ${verdictFor({ graph: 0, manifest: 0, packageStatus: "UNCOVERED" })}`,
  );
  expectAccept(
    "verdict: measured clean package is PASS",
    verdictFor({ graph: 0, manifest: 0, packageStatus: "PASS" }) === "PASS",
    `verdict: a measured clean package returned ${verdictFor({ graph: 0, manifest: 0, packageStatus: "PASS" })}`,
  );
  expectReject(
    "verdict: graph failures are FAIL",
    verdictFor({ graph: 1, manifest: 0, packageStatus: "PASS" }) === "FAIL",
    `verdict: a graph failure with a clean package returned ${verdictFor({ graph: 1, manifest: 0, packageStatus: "PASS" })}`,
  );
  expectReject(
    "verdict: a dirty package is FAIL (never SOURCE-PASS)",
    verdictFor({ graph: 0, manifest: 0, packageStatus: "FAIL" }) === "FAIL",
    `verdict: a dirty package returned ${verdictFor({ graph: 0, manifest: 0, packageStatus: "FAIL" })} — a package violation was falling through to SOURCE-PASS`,
  );
  detail.push(
    `verdict table: NOT-REQUESTED→${verdictFor({ graph: 0, manifest: 0, packageStatus: "NOT-REQUESTED" })} ` +
      `UNCOVERED→${verdictFor({ graph: 0, manifest: 0, packageStatus: "UNCOVERED" })} ` +
      `PASS→${verdictFor({ graph: 0, manifest: 0, packageStatus: "PASS" })} ` +
      `package-fail→${verdictFor({ graph: 0, manifest: 0, packageStatus: "FAIL" })} ` +
      `graph-fail→${verdictFor({ graph: 1, manifest: 0, packageStatus: "PASS" })}`,
  );

  // 6. An absent package is UNCOVERED, never PASS: the gate must not claim a
  //    bundle boundary it never read.
  const absent = scanPackage(path.join(os.tmpdir(), "preview-boundary-absent-probe"));
  expectReject("absent package", absent.status === "UNCOVERED", `absent package: reported ${absent.status}, want UNCOVERED`);
  detail.push("absent package: UNCOVERED");

  if (problems.length) {
    console.error("preview-boundary: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  for (const line of detail) console.log(`  ${line}`);
  console.log(
    `preview-boundary: self-test PASS (${controls.accept} accept + ${controls.reject} reject controls; dirty graph/manifest/package fixtures rejected, clean twins accepted, absent/partial package UNCOVERED, verdict table enforced)`,
  );
  return 0;
}

// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const args = { web: "web", kit: "web/kit", package: null, selfTest: false };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--web") args.web = argv[++i];
    else if (arg === "--kit") args.kit = argv[++i];
    else if (arg === "--package") args.package = argv[++i];
    else if (arg === "--self-test") args.selfTest = true;
    else if (arg === "--help" || arg === "-h") args.help = true;
    else throw new Error(`unknown argument: ${arg}`);
  }
  if (args.web === undefined || args.kit === undefined) throw new Error("--web/--kit need a directory");
  if (argv.includes("--package") && !args.package) throw new Error("--package needs a directory");
  return args;
}

/** Report one rule bucket; return its violation count. */
function formatViolation(violation) {
  // A graph violation names BOTH ends: the importing file (where the edge is)
  // and the preview target it reaches. Printing only the target made a finding
  // read as if the preview module were the offender.
  if (violation.rule === "graph") {
    return `  ${violation.importing}:${violation.line} imports ${violation.file} — ${violation.reason}`;
  }
  const where = violation.line ? `${violation.file}:${violation.line}` : violation.file;
  return `  ${where} ${violation.reason}`;
}

function report(label, violations) {
  if (!violations.length) {
    console.log(`${label}: PASS`);
    return 0;
  }
  console.log(`${label}: FAIL (${violations.length})`);
  for (const violation of violations) console.log(formatViolation(violation));
  return violations.length;
}

/**
 * The overall verdict of one run, from the three rule buckets. One function,
 * used by main() and asserted by --self-test, so the verdict table cannot drift
 * from the code that prints it.
 *
 *   graph/manifest violations      -> FAIL      (exit 1)
 *   clean source, package unread   -> UNCOVERED (exit 3)
 *   clean source, no --package     -> SOURCE-PASS (exit 0, artifact NOT measured)
 *   clean source, measured package -> PASS      (exit 0)
 */
function verdictFor({ graph, manifest, packageStatus }) {
  if (graph || manifest) return "FAIL";
  if (packageStatus === "FAIL") return "FAIL";
  if (packageStatus === "UNCOVERED") return "UNCOVERED";
  if (packageStatus === "PASS") return "PASS";
  return "SOURCE-PASS";
}

const EXIT_FOR_VERDICT = { PASS: 0, "SOURCE-PASS": 0, FAIL: 1, UNCOVERED: 3 };

function main() {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`preview-boundary: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/preview-boundary.mjs [--web <dir>] [--kit <dir>] [--package <dir>] [--self-test]");
    return 0;
  }
  if (args.selfTest) return runSelfTest();

  const web = path.resolve(REPO, args.web);
  if (!fs.existsSync(web)) {
    console.error(`preview-boundary: no web directory at ${web}`);
    return 2;
  }
  const manifestFile = path.join(path.resolve(REPO, args.kit), "preview", "preview-manifest.tsx");

  const graph = scanGraph(REPO);
  const manifest = scanManifest(REPO, manifestFile);
  console.log(`preview-boundary: product graph roots=${graph.roots.length} modules=${graph.files.length}`);
  const graphFailures = report("preview-boundary graph (product -> preview)", graph.violations);
  const manifestFailures = report("preview-boundary manifest (metadata only)", manifest.violations);

  // The package row is its own verdict, never folded into the source verdict.
  // No --package: NOT-REQUESTED (honest about what was not measured). With
  // --package but absent/partial: UNCOVERED (a non-zero, non-FAIL verdict).
  let packageResult = {
    status: "NOT-REQUESTED",
    reason: "no --package directory was given: the product bundle boundary was not read in this run",
    violations: [],
    scannedFiles: [],
  };
  if (args.package) packageResult = scanPackage(path.resolve(REPO, args.package));
  if (packageResult.status === "FAIL") {
    report(`preview-boundary package (${packageResult.scannedFiles.length} files)`, packageResult.violations);
  } else if (packageResult.status === "PASS") {
    report(`preview-boundary package (${packageResult.scannedFiles.length} files)`, packageResult.violations);
  } else {
    console.log(`preview-boundary package: ${packageResult.status} — ${packageResult.reason}`);
  }

  const verdict = verdictFor({ graph: graphFailures, manifest: manifestFailures, packageStatus: packageResult.status });
  console.log(
    `preview-boundary: ${verdict} (graph=${graphFailures ? `FAIL(${graphFailures})` : "PASS"} manifest=${manifestFailures ? `FAIL(${manifestFailures})` : "PASS"} package=${packageResult.status})`,
  );
  return EXIT_FOR_VERDICT[verdict];
}

process.exit(main());
