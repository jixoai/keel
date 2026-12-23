#!/usr/bin/env node
// kit-disposition.mjs — the S3 kit inventory/disposition guard (B0.2).
//
// The S3 change (openspec/changes/keel-sg-component-migration) migrates the
// 47 kit component modules off their second visual implementation in batches.
// This guard keeps the *invariants* true across batches without freezing the
// planning snapshot's 8/32/6+1 partition as a CI constant:
//
//   1. exactly 47 component modules exist in web/src/ui/kit/components/**
//      (`styles.tsx` and test/harness helpers are not component modules);
//   2. every module has exactly one disposition, derived from source where it
//      can be (`consumed` = the module imports the Solid Glass barrel) and from
//      the retained/waiting registry below only while an item truly has no sg
//      counterpart on the pinned surface; everything else is `migrating`.
//      There is NO assertion on the size of any disposition group — after a
//      batch lands, modules simply move from `migrating` to `consumed`;
//   3. no dual export: no value symbol is exported by two component modules,
//      and the kit barrel lists every module exactly once (and nothing else);
//   4. no silent `export *` / private-path re-export: migrated modules list
//      their sg exports explicitly (direct `third_party` imports are already
//      the single-door gate's job, scripts/solid-glass-imports.mjs);
//   5. no stale compound export: once a module is `consumed`, the legacy
//      compound/part exports its migration deletes (LEGACY_COMPOUND_EXPORTS)
//      must be gone; a `migrating` module may still carry them.
//
// The retained/waiting registry is deliberately small and honest about the
// pinned sg surface. On pinned sg-v2.2.0 the 5 retained modules now HAVE an
// upstream counterpart (issue #135, `src/sg/kit/consumer.tsx`: Item/ItemGroup/
// ItemSeparator, Listbox, Status, PasswordInput, PageHeader; InputGroup gains
// `orientation: "inline"` form mode in kit/ai.tsx) — they stay registered here
// because Keel still consumes its local implementations until the separate
// migration PR (no component migrated in this bump). sg-v1.10.0+ exports
// NavStack/NavPage/createNavStack (not PageHeader), so `nav-stack` left this
// registry with the sg-v1.10.1 pin bump (it is an ordinary module now: a
// migration candidate, still not migrated).
//
// Limits (static lexical scan, no TS parser): a multi-declarator `export const
// A = 1, B = 2;` contributes only its first name to the dual-export check, and
// comments/strings are blanked heuristically. The invariants above are still
// enforced for the explicit export forms the kit uses; reviewers must catch a
// deliberately obfuscated export.
//
// Usage (cwd-independent):
//   node scripts/kit-disposition.mjs --web <repo>/web
//   node scripts/kit-disposition.mjs --self-test [--web <repo>/web]
//   node scripts/kit-disposition.mjs --print [--web <repo>/web]   # per-module rows
//
// Exit codes: 0 clean (or self-test pass), 1 violations, 2 usage/setup.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const EXPECTED_MODULES = 47;
const SOLID_GLASS_SPECIFIER = "../../solid-glass";

/** Modules that keep their current implementation because they were frozen
 * while the pinned sg surface had no direct counterpart. Keyed by module
 * slug. This is a registry, not a count: as upstream ships an export and the
 * pin bumps, the entry's rationale updates to "available upstream, still
 * retained until the migration PR"; the migration PR that switches the module
 * to the sg implementation removes the entry and the module becomes ordinary
 * (component -> consumed / migrating). `nav-stack` is the recorded example:
 * sg-v1.10.0+ exports NavStack/NavPage/createNavStack (no PageHeader), so the
 * sg-v1.10.1 pin bump removed it from this registry; it is now `migrating` (a
 * migration candidate, still not migrated by B1–B4). sg-v2.1.0/sg-v2.1.1 add
 * no export for any of the 5 retained modules; **sg-v2.2.0 (issue #135) ships
 * all 5 counterparts in `kit/consumer.tsx` + InputGroup inline orientation —
 * they are AVAILABLE upstream now, but Keel still consumes its local
 * implementations (retained=frozen) until the separate migration PR.** */
export const RETAINED = new Map([
  ["input-group", "sg-v2.2.0 ships a form InputGroup (`orientation: \"inline\"`, kit/ai.tsx); Keel still consumes its local input-group until the migration PR"],
  ["item", "sg-v2.2.0 ships Item/ItemGroup/ItemSeparator (kit/consumer.tsx, issue #135); Keel still consumes its local item until the migration PR"],
  ["listbox", "sg-v2.2.0 ships Listbox (kit/consumer.tsx, issue #135); Keel still consumes its local listbox until the migration PR"],
  ["password-input", "sg-v2.2.0 ships PasswordInput (kit/consumer.tsx, issue #135); Keel still consumes its local password-input until the migration PR"],
  ["status", "sg-v2.2.0 ships Status (kit/consumer.tsx, issue #135); Keel still consumes its local status until the migration PR"],
]);

/** Modules whose consume is scheduled later rather than in B1–B4's component
 * migrations. `toolbar` is no longer listed: B4 consumed its bounded
 * overflow-menu dependency (the module imports the Solid Glass barrel for the
 * overflow menu and the section headings), so its disposition is `consumed`;
 * the published Toolbar family (Toolbar/ToolbarGroup/ToolbarSeparator +
 * MenuBar/MenuButton/Submenu, pinned sg-v2.1.0+) still follows the pin as a
 * separate migration and Keel drafts no duplicate.
 *
 * `combobox` waited here through B2 on upstream jixoai/nsh-solid-glass#115
 * (controlled query/filterable, free-text commit, prefix/suffix slots). That
 * additive parity shipped in pinned `sg-v2.1.0` (carried in sg-v2.1.1/sg-v2.2.0), so `combobox` left this
 * registry like `nav-stack` left RETAINED on its bump: it is now `migrating`
 * (a migration candidate) but NOT migrated here — `combobox.tsx` stays frozen
 * unchanged with its S2-A lint opt-out until a separate follow-up PR migrates
 * it. Kept as an evolvable registry so a future waiting item only needs an
 * entry. */
export const WAITING = new Map();

/** Legacy compound/part exports the migration deletes in the same PR; once a
 * module is `consumed` they must not be exported by it. Only names whose
 * removal the change's mapping table states without ambiguity are listed
 * (checked at migrated time, not against `migrating` modules). */
export const LEGACY_COMPOUND_EXPORTS = {
  accordion: ["AccordionItem", "AccordionTrigger", "AccordionHeader", "AccordionPanel"],
  alert: ["AlertTitle", "AlertDescription"],
  breadcrumb: ["BreadcrumbList", "BreadcrumbItem", "BreadcrumbLink", "BreadcrumbPage", "BreadcrumbSeparator", "BreadcrumbEllipsis"],
  collapsible: ["CollapsibleTrigger"],
  "dropdown-menu": ["DropdownMenuItem", "DropdownMenuLabel", "DropdownMenuSeparator"],
  empty: ["EmptyMedia", "EmptyTitle", "EmptyDescription", "EmptyContent"],
  pagination: ["PaginationContent", "PaginationItem", "PaginationLink", "PaginationPrevious", "PaginationNext", "PaginationEllipsis"],
  tabs: ["TabsContent"],
};

const DISPOSITIONS = new Set(["consumed", "migrating", "retained", "waiting"]);

function walkComponentFiles(dir) {
  const files = [];
  let entries;
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    throw new Error(`missing kit components directory: ${dir}`);
  }
  for (const entry of entries) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      // Components live flat today; a nested component still counts so a new
      // subdirectory cannot hide from the inventory guard.
      files.push(...walkComponentFiles(full));
    } else if (entry.name.endsWith(".tsx") && isComponentModule(entry.name)) {
      files.push(full);
    }
  }
  return files.sort();
}

/** A component module is a `.tsx` file that is not a test, harness, fixture
 * or the shared `styles.tsx` helper table. */
export function isComponentModule(name) {
  if (!name.endsWith(".tsx")) return false;
  if (name === "styles.tsx") return false;
  if (/\.(test|spec|harness|fixture)\.tsx$/.test(name)) return false;
  if (name.startsWith("harness-")) return false;
  if (name === "index.tsx") return false;
  return true;
}

/** Blank comments while preserving line numbers and string literals. */
function stripComments(source) {
  let out = "";
  let quote = null;
  let i = 0;
  while (i < source.length) {
    const ch = source[i];
    if (quote) {
      out += ch;
      if (ch === "\\") {
        out += source[i + 1] ?? "";
        i += 2;
        continue;
      }
      if (ch === quote) quote = null;
      i++;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      out += ch;
      i++;
      continue;
    }
    if (ch === "/" && source[i + 1] === "*") {
      i += 2;
      while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
        out += source[i] === "\n" ? "\n" : " ";
        i++;
      }
      if (i < source.length) i += 2;
      continue;
    }
    if (ch === "/" && source[i + 1] === "/") {
      while (i < source.length && source[i] !== "\n") i++;
      continue;
    }
    out += ch;
    i++;
  }
  return out;
}

/** All module specifiers a file imports/exports from. */
function specifiersOf(code) {
  const specs = [];
  const re = /\b(?:from|import)\s*["']([^"']+)["']/g;
  let match;
  while ((match = re.exec(code))) specs.push(match[1]);
  return specs;
}

/** Value exports declared or re-exported by a component module. `export type`
 * and type-only specifiers are skipped: they are not runtime symbols. */
export function valueExportsOf(source) {
  const code = stripComments(source);
  const names = new Set();
  const declarations = /\bexport\s+(?:async\s+)?(?:function|const|let|var|class)\s+([A-Za-z_$][\w$]*)/g;
  let match;
  while ((match = declarations.exec(code))) names.add(match[1]);
  const lists = /\bexport\s*\{([^}]*)\}/g;
  while ((match = lists.exec(code))) {
    for (const raw of match[1].split(",")) {
      const part = raw.trim();
      if (!part || part.startsWith("type ")) continue;
      const asMatch = /^([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)$/.exec(part);
      names.add(asMatch ? asMatch[2] : part);
    }
  }
  return names;
}

export function hasExportStar(source) {
  return /\bexport\s*\*/.test(stripComments(source));
}

function parseBarrel(source) {
  const code = stripComments(source);
  const names = [];
  const re = /\bexport\s*\*\s*from\s*["']\.\/([^"']+)["']/g;
  let match;
  while ((match = re.exec(code))) names.push(match[1].replace(/\.tsx?$/, ""));
  return names;
}

/** Analyze one web root. Pure; used by the CLI and --self-test. */
export function analyze(webDir, registry = { retained: RETAINED, waiting: WAITING, legacy: LEGACY_COMPOUND_EXPORTS }) {
  const componentsDir = path.join(webDir, "src", "ui", "kit", "components");
  const violations = [];
  const files = walkComponentFiles(componentsDir);
  const slugs = files.map((file) => path.basename(file).replace(/\.tsx$/, ""));

  if (files.length !== EXPECTED_MODULES) {
    violations.push({ file: "web/src/ui/kit/components", line: 1, rule: "module-count", reason: `${files.length} component module(s), expected exactly ${EXPECTED_MODULES} (styles.tsx and test/harness files are not component modules)` });
  }

  const modules = new Map();
  const exportOwners = new Map();
  for (const file of files) {
    const slug = path.basename(file).replace(/\.tsx$/, "");
    const source = fs.readFileSync(file, "utf8");
    const display = path.relative(webDir, file).split(path.sep).join("/");
    const specs = specifiersOf(stripComments(source));
    const consumesSg = specs.includes(SOLID_GLASS_SPECIFIER);
    const exports = valueExportsOf(source);
    if (hasExportStar(source)) {
      violations.push({ file: `web/${display}`, line: 1, rule: "export-star", reason: "component modules use explicit named exports, never `export *`" });
    }
    for (const spec of specs) {
      if (spec.startsWith(".") && spec.replaceAll("\\", "/").includes(SOLID_GLASS_SPECIFIER) && spec !== SOLID_GLASS_SPECIFIER) {
        violations.push({ file: `web/${display}`, line: 1, rule: "barrel-specifier", reason: `imports/export "${spec}"; the Solid Glass barrel is exactly "${SOLID_GLASS_SPECIFIER}"` });
      }
      if (spec.includes("third_party/nsh-solid-glass")) {
        violations.push({ file: `web/${display}`, line: 1, rule: "direct-vendor", reason: `imports "${spec}" directly; only web/src/ui/solid-glass.ts opens the vendor layer` });
      }
    }
    if (registry.retained.has(slug) && consumesSg) {
      violations.push({ file: `web/${display}`, line: 1, rule: "retained-conflict", reason: `${slug} is registered retained/waiting but imports the Solid Glass barrel` });
    }
    let disposition = "migrating";
    if (registry.retained.has(slug)) disposition = "retained";
    else if (registry.waiting.has(slug)) disposition = "waiting";
    else if (consumesSg) disposition = "consumed";
    if (!DISPOSITIONS.has(disposition)) {
      violations.push({ file: `web/${display}`, line: 1, rule: "disposition", reason: `unknown disposition ${disposition}` });
    }
    if (disposition === "consumed") {
      for (const legacy of registry.legacy[slug] ?? []) {
        if (exports.has(legacy)) {
          violations.push({ file: `web/${display}`, line: 1, rule: "stale-compound-export", reason: `migrated module still exports legacy compound "${legacy}"` });
        }
      }
    }
    for (const name of exports) {
      const owner = exportOwners.get(name);
      if (owner) {
        violations.push({ file: `web/${display}`, line: 1, rule: "dual-export", reason: `exports "${name}" which ${owner} also exports; a migrated symbol has one export path` });
      } else {
        exportOwners.set(name, display);
      }
    }
    modules.set(slug, { slug, display: `web/${display}`, disposition, exports: [...exports].sort() });
  }

  // Registry entries that no longer name a module are stale: the retained /
  // waiting register must stay truthful as files are added/removed.
  for (const [name, kind] of [
    ...registry.retained.keys().map((key) => [key, "retained"]),
    ...registry.waiting.keys().map((key) => [key, "waiting"]),
  ]) {
    if (!modules.has(name)) {
      violations.push({ file: "scripts/kit-disposition.mjs", line: 1, rule: "stale-registry", reason: `${kind} registry names "${name}" which is not a component module` });
    }
  }
  for (const slug of Object.keys(registry.legacy)) {
    if (!modules.has(slug)) {
      violations.push({ file: "scripts/kit-disposition.mjs", line: 1, rule: "stale-registry", reason: `legacy-compound table names "${slug}" which is not a component module` });
    }
  }

  // The kit barrel lists every component module exactly once (plus styles).
  const barrelFile = path.join(componentsDir, "index.ts");
  const barrelDisplay = "web/src/ui/kit/components/index.ts";
  if (!fs.existsSync(barrelFile)) {
    violations.push({ file: barrelDisplay, line: 1, rule: "barrel-missing", reason: "the kit component barrel is missing" });
  } else {
    const listed = parseBarrel(fs.readFileSync(barrelFile, "utf8"));
    const seen = new Map();
    for (const name of listed) {
      if (seen.has(name)) violations.push({ file: barrelDisplay, line: 1, rule: "barrel-duplicate", reason: `lists "./${name}" more than once` });
      seen.set(name, true);
      if (name !== "styles" && !modules.has(name)) {
        violations.push({ file: barrelDisplay, line: 1, rule: "barrel-stale", reason: `lists "./${name}" which is not a component module` });
      }
    }
    for (const slug of modules.keys()) {
      if (!seen.has(slug)) violations.push({ file: barrelDisplay, line: 1, rule: "barrel-missing-module", reason: `does not list component module "./${slug}"` });
    }
    if (!seen.has("styles")) violations.push({ file: barrelDisplay, line: 1, rule: "barrel-missing-styles", reason: 'does not list the shared "./styles" helper table' });
  }

  const dispositions = { consumed: 0, migrating: 0, retained: 0, waiting: 0 };
  for (const entry of modules.values()) dispositions[entry.disposition]++;
  return { total: files.length, dispositions, modules: [...modules.values()], violations };
}

// ---------------------------------------------------------------------------
// --self-test: 47-module fixture and its negative controls.

export function runSelfTest() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "kit-disposition-"));
  const components = path.join(dir, "src", "ui", "kit", "components");
  fs.mkdirSync(components, { recursive: true });
  const write = (name, text) => fs.writeFileSync(path.join(components, name), `${text}\n`);
  const barrel = (names) => {
    write("index.ts", names.map((name) => `export * from "./${name}";`).join("\n"));
  };
  const retainedNames = [...RETAINED.keys()];
  const waitingNames = [...WAITING.keys()];
  const legacyNames = Object.keys(LEGACY_COMPOUND_EXPORTS);
  const fixedNames = [...new Set([...retainedNames, ...waitingNames, ...legacyNames])];
  const generatedCount = EXPECTED_MODULES - fixedNames.length;
  const moduleNames = [
    ...fixedNames,
    ...Array.from({ length: generatedCount }, (_, index) => `module-${String(index + 1).padStart(2, "0")}`),
  ];
  if (moduleNames.length !== EXPECTED_MODULES) throw new Error(`fixture must hold ${EXPECTED_MODULES} modules, got ${moduleNames.length}`);
  const symbolOf = (name) => name.replace(/-/g, "_").replace(/^(.)/, (letter) => letter.toUpperCase());
  for (const name of moduleNames) {
    write(`${name}.tsx`, `export function ${symbolOf(name)}() { return null; }`);
  }
  write("styles.tsx", "export const style = 1;");
  barrel([...moduleNames, "styles"]);

  const problems = [];
  const clean = analyze(dir);
  if (clean.violations.length > 0) problems.push(`the clean 47-module fixture reports ${JSON.stringify(clean.violations)}`);
  if (clean.total !== EXPECTED_MODULES) problems.push(`the clean fixture totals ${clean.total} modules, expected ${EXPECTED_MODULES}`);
  if (clean.dispositions.retained !== RETAINED.size) problems.push(`the clean fixture retained count is ${clean.dispositions.retained}, expected the registry size ${RETAINED.size}`);
  if (clean.modules.some((module) => !DISPOSITIONS.has(module.disposition))) problems.push("a clean fixture module has no disposition");

  const expectViolation = (label, rule, mutate, restore) => {
    mutate();
    const result = analyze(dir);
    const hit = result.violations.some((violation) => violation.rule === rule);
    restore();
    if (!hit) problems.push(`${label}: expected a ${rule} violation, got ${JSON.stringify(result.violations)}`);
  };

  // 1. module count: one fewer module.
  const dropped = `${moduleNames[moduleNames.length - 1]}.tsx`;
  const droppedSource = fs.readFileSync(path.join(components, dropped), "utf8");
  expectViolation(
    "46 modules",
    "module-count",
    () => fs.rmSync(path.join(components, dropped)),
    () => fs.writeFileSync(path.join(components, dropped), droppedSource),
  );

  // 2. dual export: two modules export the same value name.
  const second = `${moduleNames[moduleNames.length - 2]}.tsx`;
  const secondSource = fs.readFileSync(path.join(components, second), "utf8");
  expectViolation(
    "duplicate symbol across modules",
    "dual-export",
    () => write(second, `export function ${symbolOf(moduleNames[0])}() { return null; }`),
    () => fs.writeFileSync(path.join(components, second), secondSource),
  );

  // 3. barrel lists a module that no longer exists / misses a module.
  const barrelSource = fs.readFileSync(path.join(components, "index.ts"), "utf8");
  expectViolation(
    "barrel missing module",
    "barrel-missing-module",
    () => barrel(moduleNames.filter((name) => name !== moduleNames[0]).concat("styles")),
    () => fs.writeFileSync(path.join(components, "index.ts"), barrelSource),
  );

  // 4. export * is refused.
  const consumedSlug = moduleNames.find((name) => !retainedNames.includes(name) && !waitingNames.includes(name) && !legacyNames.includes(name));
  const first = `${consumedSlug}.tsx`;
  const firstSource = fs.readFileSync(path.join(components, first), "utf8");
  expectViolation(
    "export star",
    "export-star",
    () => write(first, 'export * from "../../solid-glass";'),
    () => fs.writeFileSync(path.join(components, first), firstSource),
  );

  // 5. a consumed module may not keep a legacy compound export.
  const compp = "collapsible";
  const comppSource = fs.readFileSync(path.join(components, `${compp}.tsx`), "utf8");
  expectViolation(
    "migrated module with stale compound",
    "stale-compound-export",
    () => {
      fs.writeFileSync(
        path.join(components, `${compp}.tsx`),
        'import { Collapsible } from "../../solid-glass";\nexport { Collapsible };\nexport function CollapsibleTrigger() { return null; }\n',
      );
    },
    () => fs.writeFileSync(path.join(components, `${compp}.tsx`), comppSource),
  );

  // 6. clean fixture with one consumed module is still accepted (no frozen counts).
  const consumedAfter = analyze(dir);
  if (consumedAfter.violations.length > 0) problems.push(`restored fixture reports ${JSON.stringify(consumedAfter.violations)}`);
  fs.writeFileSync(path.join(components, first), 'import { Button } from "../../solid-glass";\nexport function Custom() { return Button; }\n');
  const consumedClean = analyze(dir);
  if (consumedClean.violations.length > 0) problems.push(`a consumed module fixture reports ${JSON.stringify(consumedClean.violations)}`);
  if (consumedClean.modules.find((module) => module.slug === consumedSlug)?.disposition !== "consumed") {
    problems.push("a module importing the Solid Glass barrel was not classified consumed");
  }
  fs.writeFileSync(path.join(components, first), firstSource);

  fs.rmSync(dir, { recursive: true, force: true });
  if (problems.length > 0) {
    console.error("kit-disposition: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  console.log("kit-disposition: self-test PASS — 47-module fixture accepted; module-count, dual-export, barrel, export-star, stale-compound and consumed-disposition controls behave");
  return 0;
}

// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const args = { web: DEFAULT_WEB, webExplicit: false, selfTest: false, print: false };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--web") {
      const next = argv[++i];
      if (!next) throw new Error("--web needs a directory");
      args.web = path.resolve(next);
      args.webExplicit = true;
    } else if (arg === "--self-test") args.selfTest = true;
    else if (arg === "--print") args.print = true;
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
    console.error(`kit-disposition: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/kit-disposition.mjs [--web <dir>] [--self-test] [--print]");
    return 0;
  }
  let failed = 0;
  if (args.selfTest) failed = runSelfTest() || failed;
  if (args.selfTest && !args.webExplicit) return failed;

  let result;
  try {
    result = analyze(args.web);
  } catch (error) {
    console.error(`kit-disposition: ${error.message}`);
    return 2;
  }
  if (args.print) {
    for (const module of result.modules) console.log(`${module.slug}\t${module.disposition}\t${module.exports.join(",")}`);
  }
  for (const violation of result.violations) console.log(`${violation.file}:${violation.line} [${violation.rule}] ${violation.reason}`);
  if (result.violations.length > 0) {
    console.log(`kit-disposition: ${result.violations.length} violation(s) across ${result.total} module(s)`);
    return 1;
  }
  const counts = Object.entries(result.dispositions).map(([name, count]) => `${name}=${count}`).join(" ");
  console.log(`kit-disposition: clean — ${result.total} component modules; every module has a disposition (${counts}); no dual export, stale compound export or barrel drift`);
  return failed;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) process.exit(main());
