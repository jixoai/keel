#!/usr/bin/env node
// Deterministic shards for the full web/TUI suite (issue #199).
//
// The first single-job CI run measured 33m09s of job wall time (29m35s in the
// runner's totals) for `cd web && nsh test --target tui`, past the change's
// 25-minute budget. `nsh test` takes one PATH and a directory PATH must be an
// app root (`no App.tsx in <dir>`), and `web/kit` is a nested app root whose
// own TUI component would be installed per file, so a shard does not invoke
// files one by one. It moves every test file that belongs to the other shard
// out of `web/`, runs the same no-path `nsh test --target tui` invocation as
// the single-job gate, then moves the files back. The suite keeps its own
// discovery, order and app roots; each shard simply sees its half of the tree.
//
// The manifest is the coverage truth. `--check` compares its union with every
// tracked test file under `web/`: an unassigned file (a new test nobody put in a
// shard), a file assigned twice, or a stale path fails the gate. `run` also
// verifies the disk before and after the move, so an untracked test file or a
// move bug cannot silently add or drop coverage. CI runs `--check` in both
// shard jobs, before any test.
//
// A NEW TEST FILE NO LONGER BLOCKS A PULL REQUEST (issue #400). A branch cut
// from an older main meets test files another branch added first, and hand-
// merging the JSON blocked pull requests. A file that `git ls-files` reports
// and the manifest does not declare is placed by the shared rule in
// `scripts/shard-autogroup.mjs`:
//
//   1. digest(file) = sha256 of the file's `web/`-relative path, lowercase hex;
//   2. for the DECLARED baseline only, a shard's weight is its free room
//      below the largest declared shard: cap = max(files) + 1, weight = cap
//      - files; integer tenths, divided by their gcd, so equal counts weigh
//      one unit each;
//   3. x = digest mod sum(weights); walking the shard names in sorted order,
//      the first shard whose cumulative weight exceeds x takes the file;
//   4. consider nothing else: no sibling unknown, no input order, no clock.
//
// Placement is a pure function of the file path and the declared manifest:
// with equal declared counts it is shardNames[digest mod shardCount], and an
// unbalanced declared baseline gives the smaller shards proportionally more
// room. Declared files keep their declared shard, so the measured split does
// not churn, and adding one unknown never moves another. `--check` proves the
// effective split (declared + auto) against
// `git ls-files`, `run <shard>` moves exactly the complement of that same
// effective shard, and `--generate` records the placement. A declared path that
// is no longer tracked still fails `--check` (it would break the union), and
// the failure ends with the exact regeneration command, which drops it.
//
// Usage:
//   node scripts/web-tests-shards.mjs --check      # union == git ls-files
//   node scripts/web-tests-shards.mjs --generate   # record the effective split
//   node scripts/web-tests-shards.mjs run <shard>
//
// Fail-closed in the same way as the single-job gate: no `--filter`, no retry,
// no allowed-failure list, no `continue-on-error`. A failing suite exits
// non-zero; the moved files are restored in `finally` (and on SIGINT/SIGTERM).
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { AUTO_RULE, fixLine, planAssignments, printFailure } from "./shard-autogroup.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "..");
const WEB = path.join(ROOT, "web");
const MANIFEST = path.join(HERE, "web-tests-shards.json");
const PREFIX = "web-tests shards";
// The shards the CI matrix runs. Change this and `.github/workflows/ci.yml`
// together: `--check` fails if the manifest has any other set, so a new shard
// cannot exist outside the matrix (and a matrix shard cannot go missing).
//
// Issue #212: two shards left every job waiting ~13-14 minutes for the same
// NSH Rust/host build before the first test (run 48976643418: shard a took
// 23m52.8s wall for a 20m22.0s suite). A third shard cuts the parallel test
// work from ~10m to ~6.3m each while keeping that one-time build unchanged.
export const SHARD_NAMES = ["a", "b", "c"];
const TEST_GLOBS = ["web/*.test.ts", "web/*.test.tsx", "web/**/*.test.ts", "web/**/*.test.tsx"];
const TEST_SUFFIXES = [".test.ts", ".test.tsx"];
const SKIP_DIRS = new Set(["node_modules", ".nsh", "target", "dist"]);
const ANSI = /\x1b\[[0-9;]*m/g;

/** The `web-tests` matrix's shard names, read from the workflow. The workflow
 * is the other half of the manifest's promise: a shard that exists only in the
 * manifest is never run, so `--check` compares both directions. */
export function workflowShards(workflowFile = path.join(ROOT, ".github/workflows/ci.yml")) {
  const text = fs.readFileSync(workflowFile, "utf8");
  const match = /web-tests:[\s\S]*?\n\s*shard:\s*\[([^\]]+)\]/.exec(text);
  if (!match) return [];
  return match[1]
    .split(",")
    .map((name) => name.trim().replace(/^["']|["']$/g, ""))
    .filter(Boolean)
    .sort();
}

/** Every tracked test file, as a path relative to `web/`, sorted. */
export function testFilesInRepo() {
  const out = execFileSync("git", ["ls-files", ...TEST_GLOBS], { cwd: ROOT, encoding: "utf8" });
  return [...new Set(out.split("\n").filter(Boolean).map((file) => file.slice("web/".length)))].sort();
}

/** Every test file on disk under `web/` (the set `nsh test` discovers), as a
 * path relative to `web/`, sorted. Hidden/generated trees are skipped. */
export function testFilesOnDisk(root = ROOT) {
  const web = path.join(root, "web");
  const found = [];
  const walk = (dir) => {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory()) {
        if (SKIP_DIRS.has(entry.name)) continue;
        walk(path.join(dir, entry.name));
      } else if (entry.isFile() && TEST_SUFFIXES.some((suffix) => entry.name.endsWith(suffix))) {
        found.push(path.relative(web, path.join(dir, entry.name)).split(path.sep).join("/"));
      }
    }
  };
  walk(web);
  return found.sort();
}

export function readManifest(file = MANIFEST) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

/**
 * The effective split: declared files stay exactly in their declared shard,
 * files absent from the declaration are auto-assigned by the shared rule
 * (declared-baseline interval mapping, pure per entry), and a declared path
 * that is no longer tracked is an error unless `dropStale` is set (which
 * `--generate` uses, so one command repairs the manifest).
 *
 * Returns { shards, auto, stale, errors }. `shards` has exactly SHARD_NAMES
 * keys, is disjoint, and covers every tracked file. Pure and order-independent,
 * so `--check` and `run` compute the same split from the same checkout.
 */
export function resolveShards(repoFiles, declaredShards, options = {}) {
  const names = [...(options.names ?? SHARD_NAMES)];
  const dropStale = options.dropStale === true;
  const errors = [];
  const known = new Set(repoFiles);
  const declaredNames = Object.keys(declaredShards ?? {});
  const expected = [...names].sort().join(",");
  const actual = [...declaredNames].sort().join(",");
  if (actual !== expected) {
    errors.push(`manifest shards must be exactly ${expected} (the CI matrix); got ${actual || "(none)"}`);
  }
  if (names.length === 0) errors.push("manifest has no shards");

  const live = {};
  const seen = new Map(); // file -> declared shard
  const stale = [];
  for (const name of names) {
    const files = declaredShards?.[name];
    live[name] = [];
    if (!Array.isArray(files)) {
      errors.push(files === undefined ? `shard ${name}: no test files` : `shard ${name}: files must be an array`);
      continue;
    }
    for (const file of files) {
      if (typeof file !== "string" || file.length === 0) {
        errors.push(`shard ${name}: empty or non-string path`);
        continue;
      }
      if (path.isAbsolute(file) || file.split("/").includes("..")) {
        errors.push(`shard ${name}: path must stay under web/: ${file}`);
        continue;
      }
      if (!TEST_SUFFIXES.some((suffix) => file.endsWith(suffix))) {
        errors.push(`shard ${name}: not a *.test.ts(x) file: ${file}`);
        continue;
      }
      const previous = seen.get(file);
      if (previous !== undefined) {
        errors.push(`assigned more than once: ${file} (${previous}, ${name})`);
        continue;
      }
      seen.set(file, name);
      if (!known.has(file)) {
        stale.push({ entry: file, group: name });
        if (dropStale) continue;
        errors.push(`not a tracked test file under web/: ${file}`);
        continue;
      }
      live[name].push(file);
    }
  }
  const placed = planAssignments(repoFiles, live, { names, loadOf: (name) => live[name].length });
  const shards = placed.groups;
  for (const name of names) {
    if (Array.isArray(shards[name]) && shards[name].length === 0) errors.push(`shard ${name}: no test files`);
  }
  const unassigned = repoFiles.filter((file) => !Object.values(shards).some((list) => list.includes(file)));
  for (const file of unassigned) errors.push(`not assigned to any shard: ${file}`);
  return { shards, auto: placed.auto, stale, errors };
}

/** The manifest's structural and coverage errors; empty means the effective
 * split is exhaustive and disjoint. The fixture entry point. */
export function validateShards(repoFiles, declaredShards, names = SHARD_NAMES) {
  return resolveShards(repoFiles, declaredShards, { names }).errors;
}

/** Place the unassigned files only, never rebalancing what is already assigned.
 *
 * The checked-in split is duration-balanced from measured per-file runtimes, and
 * those weights are not a machine-readable file: re-deriving the whole split
 * would silently move files between shards. A generator that moved files would
 * be an unreviewable membership change, so `--generate` is deliberately
 * additive: it drops stale paths, keeps every existing assignment, and places
 * each unassigned file by the shared hash rule. A merge conflict on the JSON is
 * then resolved by running one command, and its output is only the new files'
 * placement. Moving *existing* files stays a deliberate, reviewed edit (the
 * `basis` field records the measured source of a rebalance). */
export function generateShards(repoFiles, declaredShards, names = SHARD_NAMES) {
  return resolveShards(repoFiles, declaredShards, { names, dropStale: true }).shards;
}

/** The suite's totals line, e.g. `✓ 986 tests: 984 passed, 0 failed, 2 skipped
 * (29m 35s)` or `(73ms)`. */
export function parseTotals(output) {
  const clean = output.replace(ANSI, "");
  let last;
  const re = /(?:^|\n)\s*[✓✗]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?(?: \(([^)]+)\))?/g;
  for (const match of clean.matchAll(re)) last = match;
  if (!last) return undefined;
  return {
    tests: Number(last[1]),
    passed: Number(last[2]),
    failed: Number(last[3]),
    skipped: Number(last[4] ?? 0),
    durationMs: parseDuration(last[5]),
  };
}

export function parseDuration(text) {
  if (!text) return undefined;
  const minutes = /(\d+)m\s+([\d.]+)s/.exec(text);
  if (minutes) return (Number(minutes[1]) * 60 + Number(minutes[2])) * 1000;
  const seconds = /([\d.]+)s/.exec(text);
  if (seconds) return Number(seconds[1]) * 1000;
  const millis = /(\d+)ms/.exec(text);
  if (millis) return Number(millis[1]);
  return undefined;
}

function formatDuration(ms) {
  if (ms === undefined) return "?";
  const seconds = ms / 1000;
  if (seconds < 60) return `${seconds.toFixed(1)}s`;
  const minutes = Math.floor(seconds / 60);
  return `${minutes}m ${(seconds - minutes * 60).toFixed(1)}s`;
}

function sameSet(left, right) {
  return left.length === right.length && left.every((file, index) => file === right[index]);
}

/**
 * Resolve the manifest against the checkout, log every auto placement, and
 * print the failure block (which always ends with the regeneration command)
 * when the split does not hold. Returns { manifest, resolution, repo } or
 * undefined. `--check` and `run` share this exact function, so they cannot
 * disagree about which files a shard holds.
 */
export function checkManifest(manifest, options = {}) {
  const repo = options.repo ?? testFilesInRepo();
  const dropStale = options.dropStale === true;
  const log = options.log ?? (options.quiet === true ? () => {} : (line) => console.log(line));
  const resolution = resolveShards(repo, manifest.shards ?? {}, { dropStale });
  for (const { entry, group, digest } of resolution.auto) {
    log(`${PREFIX}: auto-assigned ${entry} -> ${group} (sha256 ${digest}; ${AUTO_RULE})`);
  }
  const errors = [...resolution.errors];
  if (options.requireWorkflow !== false) {
    const expected = [...SHARD_NAMES].sort().join(",");
    const workflow = workflowShards(options.workflowFile).join(",");
    if (workflow !== expected) {
      errors.push(`ci.yml web-tests matrix must be exactly [${SHARD_NAMES.join(", ")}]; got [${workflow || "(none)"}]`);
    }
  }
  const disk = options.disk ?? testFilesOnDisk();
  if (!sameSet(disk, repo)) {
    const untracked = disk.filter((file) => !repo.includes(file));
    const missing = repo.filter((file) => !disk.includes(file));
    if (untracked.length > 0) errors.push(`test file on disk but not tracked: ${untracked.join(", ")}`);
    if (missing.length > 0) errors.push(`tracked test file missing on disk: ${missing.join(", ")}`);
  }
  if (errors.length > 0) {
    if (options.quiet !== true) printFailure(PREFIX, errors);
    return { errors, resolution };
  }
  const counts = SHARD_NAMES.map((name) => `${name}=${resolution.shards[name].length}`);
  const auto = resolution.auto.length > 0 ? `, ${resolution.auto.length} auto-assigned` : "";
  log(`${PREFIX}: ${repo.length} files (${counts.join(", ")}); union matches git ls-files and the tree; no duplicates${auto}`);
  return { errors: [], resolution, repo };
}

/** Move the complement out of `web/` (into a repo-root hold dir, so rename is
 * same-device) and return the moves for restoration. */
function holdComplement(shardFiles) {
  const all = testFilesOnDisk();
  const keep = new Set(shardFiles);
  const hold = fs.mkdtempSync(path.join(ROOT, ".shard-hold-"));
  const moves = [];
  try {
    for (const file of all) {
      if (keep.has(file)) continue;
      const from = path.join(WEB, file);
      const to = path.join(hold, file);
      fs.mkdirSync(path.dirname(to), { recursive: true });
      fs.renameSync(from, to);
      moves.push({ from, to });
    }
  } catch (error) {
    // A half-moved tree must not survive a failed setup: put back what moved.
    restore({ hold, moves });
    throw error;
  }
  return { hold, moves, moved: moves.length };
}

function restore({ hold, moves }) {
  for (const { from, to } of moves) {
    fs.mkdirSync(path.dirname(from), { recursive: true });
    fs.renameSync(to, from);
  }
  fs.rmSync(hold, { recursive: true, force: true });
  return moves.length;
}

function runSuite() {
  return new Promise((resolve) => {
    const child = spawn("nsh", ["test", "--target", "tui"], { cwd: WEB });
    let output = "";
    child.stdout.on("data", (chunk) => {
      output += chunk;
      process.stdout.write(chunk);
    });
    child.stderr.on("data", (chunk) => {
      output += chunk;
      process.stderr.write(chunk);
    });
    child.on("error", (error) => resolve({ status: 127, output: `${output}\n${error.message}` }));
    child.on("close", (status) => resolve({ status, output }));
  });
}

async function main() {
  const [command, argument] = process.argv.slice(2);
  if (command === "--check") {
    const checked = checkManifest(readManifest());
    process.exit(checked.errors.length > 0 ? 1 : 0);
  }
  if (command === "--generate") {
    const manifest = readManifest();
    const repo = testFilesInRepo();
    const before = Object.values(manifest.shards ?? {}).flat().length;
    const resolution = resolveShards(repo, manifest.shards ?? {}, { dropStale: true });
    for (const { entry, group, digest } of resolution.auto) {
      console.log(`${PREFIX}: auto-assigned ${entry} -> ${group} (sha256 ${digest}; ${AUTO_RULE})`);
    }
    if (resolution.errors.length > 0) {
      printFailure(PREFIX, resolution.errors);
      process.exit(1);
    }
    const moved = SHARD_NAMES.map((name) => `${name}=${resolution.shards[name].length}`);
    // `basis` is the reviewed provenance of a measured rebalance and --generate
    // never rebalances, so it is written back verbatim: regenerating an already
    // complete manifest must produce a byte-identical file (no date stamp, no
    // note), or the command would create a diff where there is no change.
    fs.writeFileSync(MANIFEST, `${JSON.stringify({ basis: manifest.basis ?? "", shards: resolution.shards }, null, 2)}\n`);
    for (const { entry, group } of resolution.stale) {
      console.log(`${PREFIX}: dropped stale declaration ${entry} (was in ${group}; not tracked under web/)`);
    }
    console.log(`${PREFIX}: wrote scripts/web-tests-shards.json (${before} -> ${Object.values(resolution.shards).flat().length} files; ${moved.join(", ")})`);
    const checked = checkManifest(readManifest());
    process.exit(checked.errors.length > 0 ? 1 : 0);
  }
  if (command === "run") {
    const manifest = readManifest();
    if (!SHARD_NAMES.includes(argument)) {
      console.error(`${PREFIX}: unknown shard ${argument ?? "(missing)"}; expected one of ${SHARD_NAMES.join(", ")}`);
      console.error(fixLine(PREFIX));
      process.exit(2);
    }
    const checked = checkManifest(manifest);
    if (checked.errors.length > 0) process.exit(1);
    const files = checked.resolution.shards[argument];

    const started = Date.now();
    let held;
    let restoring = false;
    let code = 1;
    const restoreHeld = () => {
      if (restoring || !held) return 0;
      restoring = true;
      const restored = restore(held);
      held = undefined;
      return restored;
    };
    for (const signal of ["SIGINT", "SIGTERM"]) {
      process.once(signal, () => {
        try {
          restoreHeld();
        } catch (error) {
          console.error(`${PREFIX}: RESTORE FAILED: ${error instanceof Error ? error.message : String(error)}`);
          process.exit(1);
        }
        process.exit(signal === "SIGINT" ? 130 : 143);
      });
    }

    const runShard = async () => {
      held = holdComplement(files);
      const onDisk = testFilesOnDisk();
      if (!sameSet(onDisk, [...files].sort())) {
        printFailure(PREFIX, [`after moving the other shard out, the tree does not equal shard ${argument}`]);
        return 1;
      }
      console.log(`${PREFIX}: shard ${argument} keeps ${files.length} files; moved ${held.moved} to ${path.basename(held.hold)}`);
      const totalFiles = files.length + held.moved;

      const result = await runSuite();
      const totals = parseTotals(result.output);
      if (totals === undefined) {
        console.error(`${PREFIX}: shard ${argument} produced no totals line (nsh exited ${result.status})`);
        return 1;
      }
      const restored = restoreHeld();
      console.log(
        `\nSHARD ${argument}: ${files.length}/${totalFiles} files, ${totals.tests} tests: ${totals.passed} passed, ${totals.failed} failed, ${totals.skipped} skipped (${formatDuration(totals.durationMs)} suite, ${formatDuration(Date.now() - started)} wall, ${restored} restored)`,
      );
      return result.status === 0 && totals.failed === 0 ? 0 : 1;
    };

    try {
      code = await runShard();
    } catch (error) {
      console.error(`${PREFIX}: ${error instanceof Error ? error.message : String(error)}`);
      code = 1;
    } finally {
      try {
        restoreHeld();
      } catch (error) {
        console.error(`${PREFIX}: RESTORE FAILED: ${error instanceof Error ? error.message : String(error)}`);
        code = 1;
      }
    }
    process.exit(code);
  }
  console.error("usage: node scripts/web-tests-shards.mjs --check | --generate | run <shard>");
  process.exit(2);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    printFailure(PREFIX, [`could not run the check: ${error instanceof Error ? error.message : String(error)}`]);
    process.exit(1);
  });
}
