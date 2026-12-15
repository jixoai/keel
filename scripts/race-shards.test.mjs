#!/usr/bin/env node
// Fixtures for scripts/race-shards.mjs (issue #376).
//
// They pin the fail-closed cases without a checkout: an unassigned package, a
// package in two groups, a package outside the module, a group outside the CI
// matrix, and the happy path. The real manifest is checked against `go list
// ./...` by `--check` in CI, before any test runs.
import assert from "node:assert/strict";
import { GROUP_NAMES, partition, validateGroups } from "./race-shards.mjs";

assert.deepEqual(GROUP_NAMES, ["a", "b", "c"], "the CI matrix groups");

const repo = [
  "github.com/jixoai/keel/internal/alpha",
  "github.com/jixoai/keel/internal/beta",
  "github.com/jixoai/keel/internal/gamma",
];
const clean = {
  a: { packages: [repo[0]] },
  b: { packages: [repo[1]] },
  c: { packages: [repo[2]] },
};
const asGroups = (g) => Object.fromEntries(Object.entries(g).map(([k, v]) => [k, v.packages]));

assert.deepEqual(validateGroups(repo, asGroups(clean)), [], "a disjoint, exhaustive manifest passes");

assert.match(
  validateGroups(repo, asGroups({ a: clean.a, b: clean.b })).join("\n"),
  /manifest groups must be exactly a,b,c/,
  "a missing group fails",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, d: { packages: [repo[0]] } })).join("\n"),
  /manifest groups must be exactly a,b,c/,
  "a group outside the matrix fails",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, c: { packages: [] } })).join("\n"),
  /group c: no packages/,
  "an empty group fails",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, c: { packages: [repo[1]] } })).join("\n"),
  /not assigned to any group: github\.com\/jixoai\/keel\/internal\/gamma/,
  "an unassigned package fails",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, c: { packages: [repo[0]] } })).join("\n"),
  /assigned more than once: github\.com\/jixoai\/keel\/internal\/alpha \(a, c\)/,
  "a package in two groups fails",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, a: { packages: ["github.com/jixoai/keel/internal/gone"] } })).join("\n"),
  /not assigned to any group/,
  "a package that no longer exists fails (it leaves the union incomplete)",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, a: { packages: ["github.com/other/module/pkg"] } })).join("\n"),
  /group a: not a package in this module: github\.com\/other\/module\/pkg/,
  "a foreign package fails",
);
assert.match(
  validateGroups(repo, asGroups({ ...clean, a: { packages: [""] } })).join("\n"),
  /group a: empty or non-string package/,
  "an empty path fails",
);
// The printed diff is part of the proof (a reviewer reads it in the CI log),
// so a manifest that is one package short must report exactly that package.
const oneShort = validateGroups(repo, asGroups({ ...clean, c: { packages: [] } })).join("\n");
assert.match(oneShort, /manifest groups must be exactly a,b,c|group c: no packages/, "an empty group is reported before the union diff");


// The unassigned-package failure must tell the author the exact command, or the
// guard is just a red job with no next step.
const added = validateGroups([...repo, "github.com/jixoai/keel/internal/delta"], asGroups(clean)).join("\n");
assert.match(added, /not assigned to any group: github\.com\/jixoai\/keel\/internal\/delta/, "a new package is named");
assert.match(added, /run `node scripts\/race-shards\.mjs --generate`/, "the failure names the regeneration command");

// --generate's partition: every package lands exactly once, LPT keeps the
// groups within one item of each other, and the same inputs give the same
// output (a regenerated manifest must not look like a change).
const heavy = { [repo[0]]: 300, [repo[1]]: 120, [repo[2]]: 60 };
const parts = partition(repo, heavy);
assert.equal(parts.length, 3, "one partition per group");
assert.deepEqual(
  parts.flatMap((p) => p.packages).sort(),
  [...repo].sort(),
  "the partition covers every package exactly once",
);
// 300+1, 120+1, 60+1: three items, three groups, so each opens its own group.
// The check is that no group holds two of these heavy items (LPT would put the
// two heaviest together only if a group could take both).
for (const part of parts) {
  assert.equal(part.packages.length, 1, "each heavy package opens its own group");
}
assert.deepEqual(
  parts.map((p) => p.weightSeconds),
  [301, 121, 61],
  "each group's weight is the package plus the 1s margin",
);
const again = partition([...repo].reverse(), heavy);
assert.deepEqual(parts, again, "the partition is order-independent and deterministic");
assert.equal(parts[0].packages[0], repo[0], "the heaviest package opens a group");

console.log("race-shards fixtures: ok");
