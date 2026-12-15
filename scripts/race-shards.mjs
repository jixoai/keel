#!/usr/bin/env node
// Deterministic package groups for the Linux `go test -race` lane (issue #376).
//
// The race lane is the CI critical path: run 49585655706 measured a 30m52s
// `go test -race -p 1 ./...` step against a 25.9-minute sum of per-package
// durations, and `-p 1` is required (integration packages share one PostgreSQL
// service and must not run concurrently). Splitting by package is therefore the
// only way to shorten that lane without raising timeouts, filtering tests or
// dropping coverage.
//
// The manifest is the coverage truth. `--check` proves the three groups are
// disjoint and that their union is exactly `go list ./...`; `run <group>` runs
// the group's packages with the same flags as the former single job. Every
// package runs with `-race`, `-p 1` and its own fresh PostgreSQL database, so a
// group cannot depend on another group's migrations.
//
// Usage:
//   node scripts/race-shards.mjs --check
//   node scripts/race-shards.mjs --print a
//   node scripts/race-shards.mjs run a
//
// Fail-closed: a missing group, an unknown package, a duplicate package or a
// package that no longer exists fails before any test runs; a non-zero `go test`
// exit fails the job (no retry, no allowed-failure list).
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "..");
const MANIFEST = path.join(HERE, "race-shards.json");

/** The groups the CI matrix runs. Change this and `.github/workflows/ci.yml`
 * together: `--check` fails if the manifest has any other set. */
export const GROUP_NAMES = ["a", "b", "c"];

/** Every package the module builds, sorted. */
export function packagesInRepo(root = ROOT) {
  const out = execFileSync("go", ["list", "./..."], { cwd: root, encoding: "utf8" });
  return out.split("\n").map((line) => line.trim()).filter(Boolean).sort();
}

export function readManifest(file = MANIFEST) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

/** Structural and coverage errors; empty means disjoint and exhaustive. */
export function validateGroups(repoPackages, groups, names = GROUP_NAMES) {
  const errors = [];
  const known = new Set(repoPackages);
  const assigned = new Map(); // package -> group
  const present = Object.keys(groups ?? {});
  const expected = [...names].sort().join(",");
  const actual = [...present].sort().join(",");
  if (actual !== expected) {
    errors.push(`manifest groups must be exactly ${expected} (the CI matrix); got ${actual || "(none)"}`);
  }
  for (const name of present) {
    const packages = groups[name]?.packages ?? groups[name];
    if (!Array.isArray(packages)) {
      errors.push(`group ${name}: packages must be an array`);
      continue;
    }
    if (packages.length === 0) errors.push(`group ${name}: no packages`);
    for (const pkg of packages) {
      if (typeof pkg !== "string" || pkg.length === 0) {
        errors.push(`group ${name}: empty or non-string package`);
        continue;
      }
      if (!known.has(pkg)) errors.push(`group ${name}: not a package in this module: ${pkg}`);
      const previous = assigned.get(pkg);
      if (previous !== undefined) errors.push(`assigned more than once: ${pkg} (${previous}, ${name})`);
      else assigned.set(pkg, name);
    }
  }
  for (const pkg of repoPackages) {
    if (!assigned.has(pkg)) errors.push(`not assigned to any group: ${pkg}`);
  }
  return errors;
}

function groupsOf(manifest) {
  const out = {};
  for (const name of Object.keys(manifest.groups ?? {})) out[name] = manifest.groups[name].packages;
  return out;
}

function check(root = ROOT) {
  const manifest = readManifest(path.join(root, "scripts/race-shards.json"));
  const repo = packagesInRepo(root);
  const errors = validateGroups(repo, groupsOf(manifest));
  if (errors.length > 0) {
    for (const error of errors) console.error(`race-shards: ${error}`);
    return false;
  }
  const counts = GROUP_NAMES.map((n) => `${n}=${manifest.groups[n].packages.length}`);
  console.log(`race-shards: ${repo.length} packages (${counts.join(", ")}); union equals go list ./... and no package is duplicated`);
  return true;
}

/** Print the three lists and a real diff against `go list ./...`, so a reviewer
 * reads the proof instead of trusting an assertion (issue #376 reviewer ask). */
function diff(root = ROOT) {
  const manifest = readManifest(path.join(root, "scripts/race-shards.json"));
  const repo = packagesInRepo(root);
  const grouped = new Set();
  for (const name of GROUP_NAMES) {
    const packages = manifest.groups?.[name]?.packages ?? [];
    console.log(`\n## group ${name} (${packages.length} packages, weight ${manifest.groups?.[name]?.weightSeconds}s)`);
    for (const pkg of packages) console.log(pkg);
    for (const pkg of packages) grouped.add(pkg);
  }
  console.log(`\n## go list ./... (${repo.length} packages)`);
  for (const pkg of repo) console.log(pkg);
  const missing = repo.filter((pkg) => !grouped.has(pkg));
  const extra = [...grouped].filter((pkg) => !repo.includes(pkg));
  console.log(`\n## diff: go list minus groups (must be empty)`);
  for (const pkg of missing) console.log(`- ${pkg}`);
  console.log(`## diff: groups minus go list (must be empty)`);
  for (const pkg of extra) console.log(`+ ${pkg}`);
  const ok = missing.length === 0 && extra.length === 0;
  console.log(`\nrace-shards: ${ok ? "union equals go list ./... exactly (0 missing, 0 extra)" : `DIFF REPORTED (${missing.length} missing, ${extra.length} extra)`}`);
  return ok;
}

async function main() {
  const [command, argument] = process.argv.slice(2);
  if (command === "--check") process.exit(check() ? 0 : 1);
  if (command === "--diff") process.exit(diff() ? 0 : 1);
  if (command === "--print") {
    if (!check()) process.exit(1);
    const manifest = readManifest();
    process.stdout.write(`${manifest.groups[argument]?.packages.join(" ")}\n`);
    return;
  }
  if (command === "run") {
    if (!check()) process.exit(1);
    const manifest = readManifest();
    const packages = manifest.groups[argument]?.packages;
    if (!packages) {
      console.error(`race-shards: unknown group ${argument ?? "(missing)"}; expected one of ${GROUP_NAMES.join(", ")}`);
      process.exit(2);
    }
    // Same flags as the former single lane: -race, -p 1, -timeout 30m. No
    // filter, no retry, no continue-on-error; the child's exit status is ours.
    const started = Date.now();
    const child = spawn("go", ["test", "-race", "-p", "1", "-timeout", "30m", ...packages], {
      cwd: ROOT,
      stdio: "inherit",
    });
    child.on("error", (error) => {
      console.error(`race-shards: could not run go test: ${error.message}`);
      process.exit(127);
    });
    child.on("close", (status) => {
      const wall = Math.round((Date.now() - started) / 1000);
      console.log(`\nRACE GROUP ${argument}: ${packages.length} packages, weight ${manifest.groups[argument].weightSeconds}s, wall ${Math.floor(wall / 60)}m${wall % 60}s, exit ${status}`);
      process.exit(status === 0 ? 0 : 1);
    });
    return;
  }
  console.error("race-shards: usage: --check | --diff | --print <group> | run <group>");
  process.exit(2);
}

// Only act when invoked as a program: `race-shards.test.mjs` imports the pure
// validators, and importing must not run `go list` or exit the importing process.
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) main();
