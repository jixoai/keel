#!/usr/bin/env node
// Deterministic package groups for the Linux `go test -race` lane (issue #376).
//
// The race lane is the CI critical path: run 49585655706 measured a 30m52s
// `go test -race -p 1 ./...` step against a 25.9-minute sum of per-package
// durations, and `-p 1` keeps package output deterministic and loopback ports
// from racing (SQLite is the only engine since issue #749). Splitting by
// package is therefore the only way to shorten that lane without raising
// timeouts, filtering tests or dropping coverage.
//
// The manifest is the coverage truth. `--check` proves the three groups are
// disjoint and that their union is exactly `go list ./...`; `run <group>` runs
// the group's packages with the same flags as the former single job. Every
// package runs with `-race` and `-p 1`; each test opens its own temporary
// SQLite control file, so no group shares state with another.
//
// A NEW GO PACKAGE NO LONGER BLOCKS A PULL REQUEST (issue #400). In a
// multi-session repository a branch cut from an older main meets packages
// another branch added first; #392 and #399 both went red on exactly that
// (`internal/webpush`, then `internal/fetchurl`) because the static manifest
// had no group for them and the failure only named the package.
//
// A package that `go list ./...` reports and the manifest does not declare is
// now placed by `scripts/shard-autogroup.mjs`, a pure function of its path:
//
//   1. digest(pkg) = sha256 of the package path as UTF-8, lowercase hex;
//   2. for the DECLARED baseline only, a group's weight is its free room
//      below the heaviest declared group: cap = max(load) + 1 (one package's
//      cost, measured `-race` duration + 1s margin), weight = cap - load;
//      loads are integer tenths and weights are divided by their gcd, so
//      equal loads weigh one unit each;
//   3. x = digest mod sum(weights); walking the group names in sorted order,
//      the first group whose cumulative weight exceeds x takes the package;
//   4. consider nothing else: no sibling unknown, no input order, no clock.
//
// Placement is a pure function of the package path and the declared manifest:
// with equal declared loads it is groupNames[digest mod groupCount], and an
// unbalanced declared baseline gives the lighter groups proportionally more
// room. Declared packages keep their declared group, so the existing measured
// split does not churn: only new entries move, and adding one unknown never
// moves another. `--check` proves the effective split
// (declared + auto) is disjoint and equals `go list ./...`, `run <group>` runs
// that same effective split, and `--generate` records it. A declared package
// that is no longer in `go list ./...` still fails `--check` (the union would
// be wrong); the failure ends with the exact regeneration command, which drops
// it.
//
// Usage:
//   node scripts/race-shards.mjs --check      # disjoint + exhaustive vs go list
//   node scripts/race-shards.mjs --generate   # record the effective split
//   node scripts/race-shards.mjs --diff       # print the lists and the diff
//   node scripts/race-shards.mjs --print a
//   node scripts/race-shards.mjs run a
//
// `--generate` uses `scripts/race-shards-weights.json` (the per-package `-race`
// durations of one measured run) as a new package's cost when that file exists,
// and 2s (1s duration + 1s margin) otherwise. The weights are evidence, not
// configuration: a package missing from them costs 2s, and a weight naming a
// package that no longer exists is ignored. To refresh them, take the
// `ok  <package>  <duration>` lines from the race job log of a recent run and
// rewrite the file.
//
// Fail-closed: a missing group, an unknown group, a duplicate package, an
// empty group that placement cannot fill, a declaration outside the module, or
// a toolchain that cannot be executed fails before any test runs, and every
// failure block ends with the regeneration command. A non-zero `go test` exit
// fails the job (no retry, no allowed-failure list).
//
// `KEEL_GO_BIN` overrides the `go` executable. It exists so the missing-
// toolchain failure is testable on any machine: a fixture points it at a path
// that cannot exist and asserts exit 1 with the command that failed. Trimming
// PATH cannot prove that, because a CI runner still resolves `go` through
// GOROOT or an absolute link — which is how the first #400 run fooled a
// PATH-only fixture.
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath, pathToFileURL } from "node:url";
import { AUTO_RULE, fixLine, planAssignments, printFailure } from "./shard-autogroup.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "..");
const MANIFEST = path.join(HERE, "race-shards.json");
const WEIGHTS = path.join(HERE, "race-shards-weights.json");
const PREFIX = "race-shards";

/** The groups the CI matrix runs. Change this and `.github/workflows/ci.yml`
 * together: `--check` fails if the manifest has any other set. */
export const GROUP_NAMES = ["a", "b", "c"];

/** The environment seam for the `go` executable. CI and developers leave it
 * unset, so the default is plain `go` on PATH. A fixture sets it to a path that
 * cannot exist to prove the missing-toolchain failure: trimming PATH cannot
 * stand in for that, because a runner may still resolve `go` through its own
 * GOROOT or an absolute link (the first #400 CI run showed exactly that — the
 * trimmed-PATH fixture passed locally and exited 0 on the runner). */
export const GO_BIN_ENV = "KEEL_GO_BIN";

/** The `go` executable to invoke: `KEEL_GO_BIN` when set, `go` otherwise. */
export function goBinary(env = process.env) {
  const bin = env[GO_BIN_ENV];
  return bin && bin.length > 0 ? bin : "go";
}

/** Every package the module builds, sorted. The error names the executable it
 * tried, so a runner without a toolchain reads which binary is missing instead
 * of a bare ENOENT. */
export function packagesInRepo(root = ROOT) {
  const bin = goBinary();
  let out;
  try {
    out = execFileSync(bin, ["list", "./..."], { cwd: root, encoding: "utf8" });
  } catch (error) {
    throw new Error(`could not run \`${bin} list ./...\` (${GO_BIN_ENV} or PATH): ${error instanceof Error ? error.message : String(error)}`);
  }
  return out.split("\n").map((line) => line.trim()).filter(Boolean).sort();
}

export function readManifest(file = MANIFEST) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

/** Package -> measured `-race` seconds, or undefined when the file is absent. */
export function readWeights(file = WEIGHTS) {
  if (!fs.existsSync(file)) return undefined;
  return JSON.parse(fs.readFileSync(file, "utf8")).packages ?? {};
}

/** One package's cost in the auto placement: the measured duration (1s when
 * unknown) plus the 1s margin, exactly as the LPT split charged it. */
export function costOf(packagePath, weights) {
  return (weights?.[packagePath] ?? 1) + 1;
}

/** The declared split, as a group name -> package array map. Both shapes are
 * accepted (`{ packages: [...] }` and a bare array); a non-array value is
 * passed through unchanged so `resolveGroups` reports it as a structural
 * defect instead of silently treating it as an empty group. */
export function groupsOf(manifest) {
  const out = {};
  for (const name of Object.keys(manifest.groups ?? {})) out[name] = manifest.groups[name]?.packages ?? manifest.groups[name];
  return out;
}

/** The declared split with paths that are no longer in this module removed.
 * `--generate` uses this so a package renamed or deleted on main can be
 * dropped; `--check` resolves the manifest as-is and reports the same path as
 * a failure, so a stale declaration is never silently ignored. */
export function withoutStale(declaredGroups, repoPackages) {
  const known = new Set(repoPackages);
  const out = {};
  const dropped = [];
  for (const name of Object.keys(declaredGroups ?? {})) {
    out[name] = [];
    for (const pkg of declaredGroups[name] ?? []) {
      if (known.has(pkg)) out[name].push(pkg);
      else dropped.push({ entry: pkg, group: name });
    }
  }
  return { groups: out, dropped };
}

/**
 * The effective split: declared members stay where the manifest put them,
 * packages absent from the declaration are auto-assigned by the shared rule,
 * and a declaration absent from `go list ./...` is an error (it would make the
 * union wrong, so the pre-#400 fail-closed behaviour stays).
 *
 * Pure and order-independent (the shared rule sorts pending entries by digest),
 * so `--check`, `--diff` and `run` in three separate jobs compute the same
 * split from the same checkout. Returns:
 *   { groups, auto, stale, errors, loads }
 * where `groups` has exactly GROUP_NAMES keys, is disjoint, and its union is
 * `go list ./...` whenever `errors` is empty.
 */
export function resolveGroups(repoPackages, declaredGroups, options = {}) {
  const names = [...(options.names ?? GROUP_NAMES)];
  const weights = options.weights;
  const cost = options.costOf ?? ((pkg) => costOf(pkg, weights));
  const errors = [];
  const known = new Set(repoPackages);
  const declaredNames = Object.keys(declaredGroups ?? {});
  const expected = [...names].sort().join(",");
  const actual = [...declaredNames].sort().join(",");
  if (actual !== expected) {
    errors.push(`manifest groups must be exactly ${expected} (the CI matrix); got ${actual || "(none)"}`);
  }
  if (names.length === 0) errors.push("manifest has no groups");

  const live = {};
  const seen = new Map(); // package -> declared group
  const stale = [];
  for (const name of names) {
    const packages = declaredGroups?.[name];
    live[name] = [];
    if (!Array.isArray(packages)) {
      errors.push(packages === undefined ? `group ${name}: no packages` : `group ${name}: packages must be an array`);
      continue;
    }
    for (const pkg of packages) {
      if (typeof pkg !== "string" || pkg.length === 0) {
        errors.push(`group ${name}: empty or non-string package`);
        continue;
      }
      const previous = seen.get(pkg);
      if (previous !== undefined) {
        errors.push(`assigned more than once: ${pkg} (${previous}, ${name})`);
        continue;
      }
      seen.set(pkg, name);
      if (!known.has(pkg)) {
        stale.push({ entry: pkg, group: name });
        errors.push(`group ${name}: not a package in this module: ${pkg}`);
        continue;
      }
      live[name].push(pkg);
    }
  }
  const loads = {};
  for (const name of names) loads[name] = live[name].reduce((sum, pkg) => sum + cost(pkg), 0);
  const placed = planAssignments(repoPackages, live, { names, loadOf: (name) => loads[name] });
  const groups = placed.groups;
  for (const name of names) {
    if (groups[name].length === 0) errors.push(`group ${name}: no packages`);
  }
  const unassigned = repoPackages.filter((pkg) => !Object.values(groups).some((list) => list.includes(pkg)));
  for (const pkg of unassigned) errors.push(`not assigned to any group: ${pkg}`);
  return { groups, auto: placed.auto, stale, errors, loads };
}

/** Structural and coverage errors; empty means the effective split is
 * disjoint and exhaustive. The fixture entry point. */
export function validateGroups(repoPackages, declaredGroups, names = GROUP_NAMES, weights = undefined) {
  return resolveGroups(repoPackages, declaredGroups, { names, weights }).errors;
}

/** Resolve, log the auto placements, and print the failure block (which always
 * ends with the regeneration command) when the split does not hold. Returns the
 * effective groups or undefined. Exported so the fixture drives the same code
 * path `--check` runs. */
export function check(root = ROOT, options = {}) {
  const manifest = options.manifest ?? readManifest(path.join(root, "scripts/race-shards.json"));
  const repo = options.packages ?? packagesInRepo(root);
  const weights = options.weights ?? readWeights(path.join(root, "scripts/race-shards-weights.json"));
  const names = options.names ?? GROUP_NAMES;
  const prefix = options.prefix ?? PREFIX;
  const log = options.log ?? (options.quiet === true ? () => {} : (line) => console.log(line));
  const resolution = resolveGroups(repo, groupsOf(manifest), { weights, names });
  for (const { entry, group, digest } of resolution.auto) {
    log(`${prefix}: auto-assigned ${entry} -> ${group} (sha256 ${digest}; ${AUTO_RULE})`);
  }
  if (resolution.errors.length > 0) {
    if (options.quiet !== true) printFailure(prefix, resolution.errors);
    return { groups: undefined, errors: resolution.errors };
  }
  const counts = names.map((name) => `${name}=${resolution.groups[name].length}`);
  const auto = resolution.auto.length > 0 ? `, ${resolution.auto.length} auto-assigned` : "";
  log(`${prefix}: ${repo.length} packages (${counts.join(", ")}); union equals go list ./... and no package is duplicated${auto}`);
  return { groups: resolution.groups, errors: [], auto: resolution.auto };
}

/** Rewrite the manifest from the effective split; declared members never move.
 * Paths no longer in the module are dropped (and named), so one command leaves
 * the file complete. A structural defect refuses to write: placement cannot fix
 * a broken manifest, and the failure still ends with the command. */
export function generate(root = ROOT, options = {}) {
  const manifestFile = path.join(root, "scripts/race-shards.json");
  const manifest = options.manifest ?? readManifest(manifestFile);
  const repo = options.packages ?? packagesInRepo(root);
  const weights = options.weights ?? readWeights(path.join(root, "scripts/race-shards-weights.json"));
  const log = options.log ?? (options.quiet === true ? () => {} : (line) => console.log(line));
  const { groups: declared, dropped } = withoutStale(groupsOf(manifest), repo);
  const resolution = resolveGroups(repo, declared, { weights });
  if (resolution.errors.length > 0) {
    if (options.quiet !== true) printFailure(PREFIX, resolution.errors);
    return { ok: false, errors: resolution.errors };
  }
  const groups = GROUP_NAMES.map((name) => {
    const packages = resolution.groups[name];
    return {
      name,
      weightSeconds: Math.round(packages.reduce((sum, pkg) => sum + costOf(pkg, weights), 0) * 10) / 10,
      packages,
    };
  });
  const weightsFile = path.join(root, "scripts/race-shards-weights.json");
  const sourceRun = fs.existsSync(weightsFile) ? JSON.parse(fs.readFileSync(weightsFile, "utf8")).sourceRun : undefined;
  const manifestOut = {
    basis:
      `Generated by \`node scripts/race-shards.mjs --generate\` (issue #376; #400 auto-placement): ` +
      `the declared split is preserved; a package absent from it is placed by a pure function of ` +
      `its path and the declared manifest: x = sha256(path) mod sum(weight), ` +
      `weight = (max declared load + 1) - declared load, walked over the sorted group names ` +
      `(load = measured per-package \`go test -race\` duration from scripts/race-shards-weights.json ` +
      `plus a 1s margin, tenths and gcd-reduced; equal declared loads reduce to digest mod 3). ` +
      `--check resolves the same way from \`go list ./...\`, so a new package is covered without ` +
      `a regeneration; run --generate to record it.`,
    // `sourceRun` sits beside `basis` so the file's key order stays the one the
    // weights file uses: regenerating a complete manifest is then byte-identical.
    ...(sourceRun === undefined ? {} : { sourceRun }),
    groups: Object.fromEntries(groups.map((g) => [g.name, { weightSeconds: g.weightSeconds, packages: g.packages }])),
  };
  if (options.write !== false) fs.writeFileSync(manifestFile, `${JSON.stringify(manifestOut, null, 1)}\n`);
  for (const g of groups) log(`group ${g.name}: ${g.packages.length} packages, weight ${g.weightSeconds}s`);
  for (const { entry, group, digest } of resolution.auto) {
    log(`${PREFIX}: auto-assigned ${entry} -> ${group} (sha256 ${digest}; ${AUTO_RULE})`);
  }
  for (const { entry, group } of dropped) log(`${PREFIX}: dropped stale declaration ${entry} (was in ${group}; not in go list ./...)`);
  log(`${PREFIX}: wrote scripts/race-shards.json (${repo.length} packages)`);
  return { ok: true, groups: resolution.groups, auto: resolution.auto, dropped };
}

/** Print the lists and a real diff against `go list ./...`, so a reviewer
 * reads the proof instead of trusting an assertion (issue #376 reviewer ask).
 * The diff is against the effective split (declared + auto), so a package that
 * only needed the auto rule shows its digest next to its name. */
function diff(root = ROOT) {
  const manifest = readManifest(path.join(root, "scripts/race-shards.json"));
  const repo = packagesInRepo(root);
  const weights = readWeights(path.join(root, "scripts/race-shards-weights.json"));
  const resolution = resolveGroups(repo, groupsOf(manifest), { weights });
  const autoOf = new Map(resolution.auto.map(({ entry, digest }) => [entry, digest]));
  for (const name of GROUP_NAMES) {
    const packages = resolution.groups[name] ?? [];
    const weight = Math.round(packages.reduce((sum, pkg) => sum + costOf(pkg, weights), 0) * 10) / 10;
    console.log(`\n## group ${name} (${packages.length} packages, weight ${weight}s)`);
    for (const pkg of packages) console.log(`${pkg}${autoOf.has(pkg) ? `  (auto sha256 ${autoOf.get(pkg)})` : ""}`);
  }
  console.log(`\n## go list ./... (${repo.length} packages)`);
  for (const pkg of repo) console.log(pkg);
  const grouped = new Set(Object.values(resolution.groups).flat());
  const missing = repo.filter((pkg) => !grouped.has(pkg));
  console.log(`\n## diff: go list minus the effective split (must be empty)`);
  for (const pkg of missing) console.log(`- ${pkg}`);
  console.log(`## diff: effective split minus go list (must be empty)`);
  for (const { entry, group } of resolution.stale) console.log(`~ ${entry} (declared in ${group})`);
  const ok = missing.length === 0 && resolution.errors.length === 0;
  console.log(
    `\n${PREFIX}: ${
      ok
        ? `union equals go list ./... exactly (0 missing, 0 extra; ${resolution.auto.length} auto-assigned)`
        : `DIFF REPORTED (${missing.length} missing, ${resolution.errors.length} error(s))`
    }`,
  );
  if (!ok) {
    const more = missing.length > 0 ? [`not assigned to any group: ${missing.join(", ")}`] : [];
    printFailure(PREFIX, [...resolution.errors, ...more]);
  }
  return ok;
}

async function main() {
  const [command, argument] = process.argv.slice(2);
  if (command === "--check") {
    const result = check();
    process.exit(result.groups === undefined ? 1 : 0);
  }
  if (command === "--diff") process.exit(diff() ? 0 : 1);
  if (command === "--generate") process.exit(generate().ok ? 0 : 1);
  if (command === "--print") {
    const result = check();
    if (result.groups === undefined) process.exit(1);
    const packages = result.groups[argument];
    if (packages === undefined) {
      console.error(`${PREFIX}: unknown group ${argument ?? "(missing)"}; expected one of ${GROUP_NAMES.join(", ")}`);
      console.error(fixLine(PREFIX));
      process.exit(2);
    }
    process.stdout.write(`${packages.join(" ")}\n`);
    return;
  }
  if (command === "run") {
    const result = check();
    if (result.groups === undefined) process.exit(1);
    const packages = result.groups[argument];
    if (packages === undefined) {
      console.error(`${PREFIX}: unknown group ${argument ?? "(missing)"}; expected one of ${GROUP_NAMES.join(", ")}`);
      console.error(fixLine(PREFIX));
      process.exit(2);
    }
    // Same flags as the former single lane: -race, -p 1, -timeout 30m. No
    // filter, no retry, no continue-on-error; the child's exit status is ours.
    const weights = readWeights();
    const weightSeconds = Math.round(packages.reduce((sum, pkg) => sum + costOf(pkg, weights), 0) * 10) / 10;
    const started = Date.now();
    const child = spawn(goBinary(), ["test", "-race", "-p", "1", "-timeout", "30m", ...packages], {
      cwd: ROOT,
      stdio: "inherit",
    });
    child.on("error", (error) => {
      printFailure(PREFIX, [`could not run go test: ${error.message}`]);
      process.exit(127);
    });
    child.on("close", (status) => {
      const wall = Math.round((Date.now() - started) / 1000);
      console.log(`\nRACE GROUP ${argument}: ${packages.length} packages, weight ${weightSeconds}s, wall ${Math.floor(wall / 60)}m${wall % 60}s, exit ${status}`);
      process.exit(status === 0 ? 0 : 1);
    });
    return;
  }
  console.error(`${PREFIX}: usage: --generate | --check | --diff | --print <group> | run <group>`);
  process.exit(2);
}

// Only act when invoked as a program: `race-shards.test.mjs` imports the pure
// validators, and importing must not run `go list` or exit the importing process.
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  main().catch((error) => {
    printFailure(PREFIX, [`could not run the check: ${error instanceof Error ? error.message : String(error)}`]);
    process.exit(1);
  });
}
