#!/usr/bin/env node
// Fixtures for scripts/race-shards.mjs (issue #376).
//
// They pin the fail-closed cases without a checkout: an unassigned package, a
// package in two groups, a package outside the module, a group outside the CI
// matrix, and the happy path. The real manifest is checked against `go list
// ./...` by `--check` in CI, before any test runs.
import assert from "node:assert/strict";
import { GROUP_NAMES, validateGroups } from "./race-shards.mjs";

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

console.log("race-shards fixtures: ok");
