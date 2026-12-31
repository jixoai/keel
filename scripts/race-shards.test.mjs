#!/usr/bin/env node
// Fixtures for scripts/race-shards.mjs (issue #376 manifest, issue #400
// auto-placement).
//
// They pin the fail-closed cases without a checkout: a package in two groups,
// a package outside the module, a group outside the CI matrix, an empty group,
// and the happy path. They also pin what #400 adds: a package `go list ./...`
// reports but the manifest does not declare is placed by the shared hash rule
// (deterministically, across three runs and across a shuffled input), the real
// packages that blocked #392 and #399 get a fixed group, a declared member
// never moves, and every `--check` failure ends with the exact regenerate
// command. The real manifest is checked against `go list ./...` by `--check` in
// CI, before any test runs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import { fileURLToPath } from "node:url";
import { GO_BIN_ENV, GROUP_NAMES, check, goBinary, resolveGroups, validateGroups } from "./race-shards.mjs";
import { REGENERATE_COMMAND, digestIndex, digestOf } from "./shard-autogroup.mjs";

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

// A declared package that no longer builds still fails: the union would be
// wrong, and silently dropping it would hide a rename or a deletion.
assert.match(
  validateGroups(repo, asGroups({ ...clean, a: { packages: ["github.com/jixoai/keel/internal/gone"] } })).join("\n"),
  /group a: not a package in this module: github\.com\/jixoai\/keel\/internal\/gone/,
  "a declared package that no longer exists fails",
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
assert.match(
  validateGroups(repo, asGroups({ ...clean, a: { packages: "not-an-array" } })).join("\n"),
  /group a: packages must be an array/,
  "a non-array group fails",
);

// An unassigned package is no longer an error: it is placed. The check must
// still be a proof, so the union, disjointness and the group set are asserted.
const extended = [...repo, "github.com/jixoai/keel/internal/delta"];
const placed = resolveGroups(extended, asGroups(clean));
assert.deepEqual(placed.errors, [], "a new package does not fail the check");
assert.equal(placed.auto.length, 1, "exactly the new package is auto-assigned");
assert.equal(placed.auto[0].entry, "github.com/jixoai/keel/internal/delta", "the new package is the one placed");
assert.equal(placed.auto[0].digest, digestOf("github.com/jixoai/keel/internal/delta"), "the placement reports its digest");
assert.deepEqual(
  [...placed.groups.a, ...placed.groups.b, ...placed.groups.c].sort(),
  [...extended].sort(),
  "the union is exactly go list ./...",
);
assert.equal(new Set([...placed.groups.a, ...placed.groups.b, ...placed.groups.c]).size, extended.length, "the groups stay disjoint");
assert.deepEqual(placed.groups.a, [repo[0]], "a declared member keeps its group");
assert.deepEqual(placed.groups.b, [repo[1]], "a declared member keeps its group");
assert.deepEqual(placed.groups.c, [repo[2], "github.com/jixoai/keel/internal/delta"].sort(), "the new package follows the digest, not a hand edit (equal declared costs -> digest mod 3)");

// The fixture's unknown package gets a hash-derived group, and the same group
// on three runs and on a shuffled input: no clock, no randomness, no order.
const known = "github.com/jixoai/keel/internal/delta";
const expectedGroup = ["a", "b", "c"][digestIndex(digestOf(known), 3)];
assert.ok(resolveGroups(extended, asGroups(clean)).groups[expectedGroup].includes(known), "the fixture's group follows the digest, not a hand edit");
const threeRuns = [0, 1, 2].map(() => resolveGroups(extended, asGroups(clean)));
assert.deepEqual(threeRuns[1], threeRuns[0], "run 2 equals run 1");
assert.deepEqual(threeRuns[2], threeRuns[0], "run 3 equals run 1");
const shuffled = [extended[3], extended[2], extended[0], extended[1]];
assert.deepEqual(resolveGroups(shuffled, asGroups(clean)), threeRuns[0], "a shuffled go list gives the same split");

// The declared side of the input can be shuffled too (JSON object order is not
// meaningful), and the split must not change.
const reordered = asGroups({ c: clean.c, a: clean.a, b: clean.b });
assert.deepEqual(resolveGroups(extended, reordered), threeRuns[0], "the manifest's group key order does not matter");

// An empty group is still reported when the repo cannot fill it: a job that
// runs nothing would report a false pass. With three repo packages and three
// groups the auto rule fills it, so that is not an error; with only the two
// declared packages there is nothing left to place.
const emptyC = { a: { packages: [repo[0]] }, b: { packages: [repo[1]] }, c: { packages: [] } };
assert.match(
  validateGroups(repo.slice(0, 2), asGroups(emptyC)).join("\n"),
  /group c: no packages/,
  "an unfillable empty group fails",
);
assert.match(
  validateGroups([repo[0]], asGroups(emptyC)).join("\n"),
  /group b: not a package in this module: github\.com\/jixoai\/keel\/internal\/beta/,
  "a declared package outside go list still fails",
);
assert.deepEqual(
  validateGroups(repo, asGroups(emptyC)),
  [],
  "an empty declared group filled by the auto rule is not an error",
);

// The two real packages that blocked #392 and #399: with the manifest that
// predates them, both are auto-assigned, deterministically, and the split
// still covers the whole module. This is the regression the issue asks for.
const real = JSON.parse(fs.readFileSync(new URL("./race-shards.json", import.meta.url), "utf8"));
const realWeights = JSON.parse(fs.readFileSync(new URL("./race-shards-weights.json", import.meta.url), "utf8")).packages;
const realDeclared = Object.fromEntries(
  Object.entries(real.groups).map(([name, group]) => [name, group.packages.filter((pkg) => !/\/internal\/(webpush|fetchurl)$/.test(pkg))]),
);
const realRepo = [...Object.values(realDeclared).flat(), "github.com/jixoai/keel/internal/webpush", "github.com/jixoai/keel/internal/fetchurl"];
const realFirst = resolveGroups(realRepo, realDeclared, { weights: realWeights });
assert.deepEqual(realFirst.errors, [], "the real pre-#400 manifest plus the two new packages passes");
assert.deepEqual(
  realFirst.auto.map(({ entry, group }) => [entry.replace("github.com/jixoai/keel/", ""), group]),
  [
    ["internal/webpush", "c"],
    ["internal/fetchurl", "c"],
  ],
  "internal/webpush and internal/fetchurl land in a fixed group (regression for #392/#399; after #749 removed internal/store/pgadapter the declared loads shifted both to c)",
);
// Independence from the sibling: each one alone lands in the same group as it
// does next to the other, and in either input order.
const webpushOnly = resolveGroups(realRepo.filter((pkg) => !pkg.endsWith("internal/fetchurl")), realDeclared, { weights: realWeights });
const fetchurlOnly = resolveGroups(realRepo.filter((pkg) => !pkg.endsWith("internal/webpush")), realDeclared, { weights: realWeights });
assert.deepEqual(webpushOnly.auto.map(({ entry, group }) => [entry.replace("github.com/jixoai/keel/", ""), group]), [["internal/webpush", "c"]], "webpush alone takes the same group (c) it takes next to fetchurl");
assert.deepEqual(fetchurlOnly.auto.map(({ entry, group }) => [entry.replace("github.com/jixoai/keel/", ""), group]), [["internal/fetchurl", "c"]], "fetchurl alone takes the same group (c) it takes next to webpush");
assert.deepEqual(
  resolveGroups([...realRepo].reverse(), realDeclared, { weights: realWeights }).auto.map(({ entry, group }) => [entry, group]),
  realFirst.auto.map(({ entry, group }) => [entry, group]),
  "reversing the input changes neither group",
);
assert.equal(realFirst.auto.find(({ entry }) => entry.endsWith("webpush")).digest, "ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7", "webpush's digest is pinned");
assert.equal(realFirst.auto.find(({ entry }) => entry.endsWith("fetchurl")).digest, "c9efdbf8baef9c3c6173f8f724d0bdf64b31c3d16612c49678a7b21fdb7d0563", "fetchurl's digest is pinned");
for (let run = 0; run < 3; run += 1) {
  const again = resolveGroups([...realRepo].reverse(), realDeclared, { weights: realWeights });
  assert.deepEqual(again.auto.map(({ entry, group }) => [entry, group]), realFirst.auto.map(({ entry, group }) => [entry, group]), `real placement is stable, run ${run + 1}`);
  assert.deepEqual(again.groups, realFirst.groups, `real groups are stable, run ${run + 1}`);
}
assert.equal(
  realFirst.groups.a.length + realFirst.groups.b.length + realFirst.groups.c.length,
  realRepo.length,
  "the real split covers every package exactly once",
);

// Every --check failure ends with the exact regenerate command. Drive the
// production check() with a manifest placement cannot repair.
const badManifest = { groups: { a: { packages: [repo[0]] }, b: { packages: [repo[1], repo[0]] }, c: { packages: [repo[2]] } } };
const bad = check("/tmp", { manifest: badManifest, packages: repo, weights: {}, quiet: true });
assert.deepEqual(bad.errors, ["assigned more than once: github.com/jixoai/keel/internal/alpha (a, b)"], "the duplicate is reported");
const stderr = [];
const originalError = console.error;
console.error = (line) => stderr.push(line);
try {
  check("/tmp", { manifest: badManifest, packages: repo, weights: {}, log: () => {} });
} finally {
  console.error = originalError;
}
assert.equal(stderr.at(-1), `race-shards: fix: ${REGENERATE_COMMAND}`, "the failing check prints the exact regenerate command last");
assert.equal(stderr.at(-2), "race-shards: assigned more than once: github.com/jixoai/keel/internal/alpha (a, b)", "the failing check prints the error before the command");

// The happy-path check returns the effective groups, so `run` and `--print`
// execute exactly what `--check` proved, including the auto placements.
const ok = check("/tmp", { manifest: { groups: clean }, packages: extended, weights: {}, quiet: true });
assert.deepEqual(ok.errors, [], "the happy path has no errors");
assert.deepEqual(ok.groups.a, [repo[0]], "the effective group a is what --check returned");
assert.equal(ok.auto.length, 1, "the happy path reports its auto placement");

// A missing toolchain must fail the check, not silently auto-group nothing.
// Trimming PATH cannot prove that: a runner resolves `go` through GOROOT or an
// absolute link even with a stripped PATH (the first #400 CI run failed here —
// the trimmed-PATH fixture passed on the laptop and exited 0 on the runner).
// `KEEL_GO_BIN` is the script's own seam, so a path that cannot exist is
// unbypassable on every machine.
const cli = fileURLToPath(new URL("./race-shards.mjs", import.meta.url));
const runCheck = (env) =>
  spawnSync(process.execPath, [cli, "--check"], { encoding: "utf8", env: { ...process.env, ...env } });

// The seam's own resolution: unset and empty both mean `go` on PATH, so an
// empty CI env cannot silently point at something else.
assert.equal(GO_BIN_ENV, "KEEL_GO_BIN", "the seam variable's name is pinned");
assert.equal(goBinary({}), "go", "an unset seam uses go on PATH");
assert.equal(goBinary({ [GO_BIN_ENV]: "" }), "go", "an empty seam uses go on PATH");
assert.equal(goBinary({ [GO_BIN_ENV]: "/x/go" }), "/x/go", "a set seam is used verbatim");

// The positive control: the CLI passes with the real toolchain, so the exit 1
// below comes from the bogus binary and not from the check being broken.
const baseline = runCheck({});
assert.equal(baseline.status, 0, "the check passes with the real toolchain");
assert.match(baseline.stdout, /union equals go list \.\/\.\.\./, "the baseline reaches the real proof");

// The failure itself: a bogus KEEL_GO_BIN is a path that cannot exist on any
// machine, so this cannot be bypassed by GOROOT, an absolute link, or a
// runner-provided PATH — the three ways a stripped PATH fixture passed locally
// and exited 0 in the first #400 CI run.
const noGo = runCheck({ KEEL_GO_BIN: "/nonexistent/keel-400-no-go/keel-400-no-go" });
assert.equal(noGo.status, 1, "a missing go binary fails the check");
assert.match(noGo.stderr, /could not run the check/, "the failure is a failed check");
assert.match(noGo.stderr, /go list \.\/\.\.\./, "the failure names the command it could not run");
assert.match(noGo.stderr, /KEEL_GO_BIN/, "the failure names the seam it honoured");
assert.match(noGo.stderr, /ENOENT/, "the spawn error is named");
assert.equal(noGo.stderr.trim().split("\n").at(-1), `race-shards: fix: ${REGENERATE_COMMAND}`, "the missing-tool failure ends with the command");

// The seam honours a real binary too, so the failure above is the bogus path
// and not "KEEL_GO_BIN breaks the check".
const withGo = runCheck({ KEEL_GO_BIN: process.env.KEEL_GO_BIN_FOR_TEST ?? "go" });
assert.equal(withGo.status, 0, "an explicit go binary is used and the check passes");

console.log("race-shards fixtures: ok");
