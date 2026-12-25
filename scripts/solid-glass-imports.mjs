#!/usr/bin/env node
// solid-glass-imports.mjs — the one door to the vendored Solid Glass layer.
//
// `third_party/nsh-solid-glass` is a git submodule at the repo root, pinned to a
// public tag (see INTEGRATION.md §2). Its public entry is `src/sg/index.ts`, and
// `web/src/ui/solid-glass.ts` is the consumer's only barrel. Two rules:
//
//   1. Only `web/src/ui/solid-glass.ts` may import `third_party/nsh-solid-glass/src/sg/**`.
//      A screen, kit file, embed or test that reaches into the submodule creates
//      a second door and a second upgrade surface.
//   2. That barrel must export the public index exactly. Exporting `src/sg/ui`
//      or a demo file would make the barrel a private shortcut.
//
// `src/pages/**`, `src/shell/**`, `src/preview/**` and the demo `App.tsx`
// inside the submodule are specimens, not the public layer; rule 1's path match
// is scoped to `src/sg/**` and the barrel's own check pins the index.
//
// Usage (cwd-independent; the automation calls this shape):
//   node <repo>/scripts/solid-glass-imports.mjs --web <repo>/web
//   node <repo>/scripts/solid-glass-imports.mjs --self-test
//   node <repo>/scripts/solid-glass-imports.mjs --self-test --web <repo>/web
//
// Exit codes: 0 clean, 1 violations (or a failed --self-test), 2 usage/setup.
// Violations are `path:line reason` on stdout, one per line.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");

const BARREL = path.join("src", "ui", "solid-glass.ts");
const BARREL_SPECIFIER = "../../../third_party/nsh-solid-glass/src/sg/index";
const VENDOR_SG = "third_party/nsh-solid-glass/src/sg";

/** Static import, side-effect import, dynamic import and require, as the
 * specifier text only. `export … from` is covered by `from`. */
const SPECIFIER = /\b(?:from\s*|import\s*\(\s*|require\s*\(\s*|import\s+)["']([^"']+)["']/g;

const SKIP_DIRS = new Set([".nsh", "node_modules", "dist", ".git", "vendor"]);

function walk(dir, files = []) {
  let entries;
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    return files;
  }
  for (const entry of entries) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!SKIP_DIRS.has(entry.name) && !entry.name.startsWith(".")) walk(full, files);
    } else if (/\.(ts|tsx)$/.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/** Blank block comments and strip `//` tails while keeping line numbers. */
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

/** Whether a specifier reaches the vendored public layer, however it is spelled
 * (`../../../third_party/…`, `vendor/…`, `/abs/web/vendor/…`). */
function reachesVendorSg(specifier) {
  return specifier.split("?")[0].replaceAll("\\", "/").includes(VENDOR_SG);
}

function specifiersOf(file) {
  const source = stripComments(fs.readFileSync(file, "utf8"));
  const found = [];
  const lines = source.split("\n");
  for (let index = 0; index < lines.length; index++) {
    for (const match of lines[index].matchAll(SPECIFIER)) {
      found.push({ specifier: match[1], line: index + 1 });
    }
  }
  return found;
}

/** The violations for one web root. `displayRoot` is what the caller prints. */
function scan(webDir) {
  const srcRoot = path.join(webDir, "src");
  if (!fs.existsSync(srcRoot)) throw new Error(`no src directory at ${srcRoot} (pass --web <dir>)`);
  const files = walk(srcRoot);
  const appEntry = path.join(webDir, "App.tsx");
  if (fs.existsSync(appEntry)) files.push(appEntry);
  const displayRoot = path.join(path.basename(webDir), "src");
  const violations = [];

  const barrelPath = path.join(webDir, BARREL);
  if (!fs.existsSync(barrelPath)) {
    violations.push({ file: path.join(path.basename(webDir), BARREL), line: 1, reason: "the Solid Glass barrel is missing" });
  }

  for (const file of files) {
    const relative = path.relative(srcRoot, file);
    const display = relative.startsWith("..")
      ? path.join(path.basename(webDir), "App.tsx")
      : path.join(displayRoot, relative);
    const isBarrel = path.resolve(file) === path.resolve(barrelPath);
    const specs = specifiersOf(file);
    for (const { specifier, line } of specs) {
      if (!reachesVendorSg(specifier)) continue;
      if (!isBarrel) {
        violations.push({
          file: display,
          line,
          reason: `imports "${specifier}" — the vendored Solid Glass layer is reachable only through ${path.join("web", BARREL)}`,
        });
        continue;
      }
      if (specifier !== BARREL_SPECIFIER) {
        violations.push({
          file: display,
          line,
          reason: `the barrel must export "${BARREL_SPECIFIER}" (the public src/sg/index), not "${specifier}"`,
        });
      }
    }
  }
  return violations;
}

// ---------------------------------------------------------------------------
// --self-test: the negative control. A fixture with two violating importers and
// a drifted barrel must be rejected; the clean twin must pass.

function runSelfTest() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "solid-glass-imports-"));
  const web = path.join(dir, "web");
  const ui = path.join(web, "src", "ui");
  const screens = path.join(web, "src", "screens");
  fs.mkdirSync(ui, { recursive: true });
  fs.mkdirSync(screens, { recursive: true });
  const write = (file, text) => fs.writeFileSync(file, `${text}\n`);
  const writeBarrel = (specifier) => write(path.join(ui, "solid-glass.ts"), `export * from "${specifier}";`);

  writeBarrel(BARREL_SPECIFIER);
  write(path.join(ui, "good.ts"), 'import { Btn } from "./solid-glass";\nexport const ok = Btn;');

  const problems = [];
  const clean = scan(web);
  if (clean.length > 0) problems.push(`the clean fixture reports ${clean.length} violation(s): ${JSON.stringify(clean)}`);

  write(path.join(screens, "bad.tsx"), 'import { Btn } from "../../../third_party/nsh-solid-glass/src/sg/ui";\nexport const bad = Btn;');
  write(path.join(screens, "bad-dynamic.ts"), 'export const load = () => import("../../../third_party/nsh-solid-glass/src/sg/materials");');
  const bad = scan(web);
  if (bad.length !== 2) problems.push(`the violating fixture produced ${bad.length} violation(s), want 2`);
  if (!bad.every((violation) => violation.file.includes("web/src/screens/") && violation.line > 0)) {
    problems.push("violations lack a web/src/screens path or a line number");
  }
  for (const file of ["bad.tsx", "bad-dynamic.ts"]) fs.rmSync(path.join(screens, file));
  const cleanAgain = scan(web);
  if (cleanAgain.length > 0) problems.push(`the clean twin still reports ${cleanAgain.length} violation(s)`);

  writeBarrel("../../../third_party/nsh-solid-glass/src/sg/ui");
  const drifted = scan(web);
  if (drifted.length === 0) problems.push("a barrel exporting src/sg/ui instead of src/sg/index produced no violation");
  writeBarrel(BARREL_SPECIFIER);

  fs.rmSync(dir, { recursive: true, force: true });

  if (problems.length > 0) {
    console.error("solid-glass-imports: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  console.log("solid-glass-imports: self-test PASS — direct vendor imports and a drifted barrel are rejected; the barrel and its consumers pass");
  return 0;
}

// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const args = { web: DEFAULT_WEB, webExplicit: false, selfTest: false };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--web") {
      const next = argv[++i];
      if (!next) throw new Error("--web needs a directory");
      args.web = path.resolve(next);
      args.webExplicit = true;
    } else if (arg === "--self-test") args.selfTest = true;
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
    console.error(`solid-glass-imports: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/solid-glass-imports.mjs [--web <dir>] [--self-test]");
    return 0;
  }

  let failed = 0;
  if (args.selfTest) failed = runSelfTest() || failed;
  if (args.selfTest && !args.webExplicit) return failed;

  let violations;
  try {
    violations = scan(args.web);
  } catch (error) {
    console.error(`solid-glass-imports: ${error.message}`);
    return 2;
  }
  for (const violation of violations) console.log(`${violation.file}:${violation.line} ${violation.reason}`);
  if (violations.length > 0) {
    console.log(`solid-glass-imports: ${violations.length} violation(s) — the vendored Solid Glass layer has one door: web/src/ui/solid-glass.ts`);
    return 1;
  }
  console.log(`solid-glass-imports: clean — only web/src/ui/solid-glass.ts imports ${VENDOR_SG}/**, and it exports the public index`);
  return failed;
}

process.exit(main());
