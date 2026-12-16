#!/usr/bin/env node
// Fixtures for scripts/shard-autogroup.mjs (issue #400).
//
// The rule is the contract: a package or test file that a manifest does not
// declare is placed by sha256 of its path, not by a hand edit, and the same
// declared manifest plus the same entry set must produce the same split on
// every run, in any input order. These fixtures pin the arithmetic (fixed
// digests, so a change to the rule fails here rather than in a PR), the
// order-independence (shuffled and reversed inputs), the monotonicity (a
// declared entry never moves), and the failure text (the exact regenerate
// command).
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import {
  AUTO_RULE,
  REGENERATE_COMMAND,
  autoAssign,
  digestIndex,
  digestOf,
  failureLines,
  fixLine,
  planAssignments,
  printFailure,
  sortPending,
} from "./shard-autogroup.mjs";

assert.equal(
  REGENERATE_COMMAND,
  "node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate",
  "the repair command is the exact pair of -generate invocations",
);
assert.match(AUTO_RULE, /sha256\(path\)/, "the printed rule names the hash");
assert.match(AUTO_RULE, /ascending digest order/, "the printed rule states the ordering");
assert.match(AUTO_RULE, /least-loaded group/, "the printed rule states the target group");
assert.match(AUTO_RULE, /digest mod the tied group count/, "the printed rule states the tie-break");

// sha256 as UTF-8, lowercase hex, and a fixed digest so the rule cannot drift
// silently: changing the hash algorithm or the encoding changes this literal.
const known = digestOf("github.com/jixoai/keel/internal/webpush");
assert.equal(
  known,
  "ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7",
  "the digest is sha256 of the UTF-8 path, lowercase hex",
);
assert.equal(digestOf(known), createHash("sha256").update(known, "utf8").digest("hex"), "the digest helper is plain sha256-utf8");
assert.equal(digestIndex(known, 3), 2, "digest mod the group count picks a group");
assert.equal(digestIndex("00", 3), 0, "an all-zero digest maps to group 0");
assert.equal(digestIndex("0f", 3), 0, "a small digest maps by integer value");
assert.equal(digestIndex("10", 5), 1, "0x10 mod 5 is 1 (BigInt, not a float)");

// Ascending digest, path as the collision break: the only order the rule uses.
const sorted = sortPending(["b", "a", "c"]);
assert.deepEqual(
  sorted.map(({ entry }) => entry),
  ["b", "a", "c"].sort((left, right) => digestOf(left).localeCompare(digestOf(right))),
  "entries sort by digest, not by their input order",
);
assert.deepEqual(sortPending(["b", "a"]), sortPending(["a", "b"]), "the pending order is input-order independent");

// Equal loads: the tie is digest mod 3 over the sorted names, so the mapping
// is the plain hash mapping. Two fixed digests pin both branches: webpush
// (ac84..) sorts before fetchurl (c9ef..), so webpush is placed first and
// fetchurl then sees two actions still tied.
const equal = { a: 0, b: 0, c: 0 };
const placement = autoAssign(
  ["github.com/jixoai/keel/internal/webpush", "github.com/jixoai/keel/internal/fetchurl"],
  ["a", "b", "c"],
  (name) => equal[name],
);
assert.deepEqual(
  placement.assignments.map(({ entry, group, digest }) => [entry.split("/").pop(), group, digest]),
  [
    ["webpush", "c", digestOf("github.com/jixoai/keel/internal/webpush")],
    ["fetchurl", "b", digestOf("github.com/jixoai/keel/internal/fetchurl")],
  ],
  "ascending digest order, then digest mod the tied names for each step",
);
assert.equal(digestIndex(digestOf("github.com/jixoai/keel/internal/webpush"), 3), 2, "webpush's digest maps to the third group");
assert.equal(digestIndex(digestOf("github.com/jixoai/keel/internal/fetchurl"), 2), 1, "fetchurl's digest maps to the second of the two tied groups");
assert.equal(
  placement.assignments[0].entry < placement.assignments[1].entry,
  false,
  "the placement order follows digest, not the path's lexical order",
);

// The least-loaded rule with real loads: the heavier group never takes the new
// entry while a lighter one exists, and the load grows exactly by its cost.
const loaded = { a: 0, b: 5, c: 5 };
const one = autoAssign(["x"], ["a", "b", "c"], (name) => loaded[name], () => 2);
assert.equal(one.assignments[0].group, "a", "the lightest group takes the first new entry");
assert.equal(one.loads.get("a"), 2, "the chosen group's load grows by the entry cost");
assert.equal(one.loads.get("b"), 5, "the other loads are untouched");

// Ties are broken by digest, not by name order or insertion order: with b and
// c equally light and both below a, the digest decides.
const tie = { a: 4, b: 0, c: 0 };
const tied = autoAssign(["x"], ["c", "b", "a"], (name) => tie[name], () => 1);
assert.equal(tied.assignments[0].group, ["b", "c"][digestIndex(digestOf("x"), 2)], "among tied shards the digest picks, over sorted names");
assert.equal(tied.loads.get(tied.assignments[0].group), 1, "only the chosen tied group grows");

// The manifest is add-only: declared members keep their group even when they
// are in the heaviest group, and only the undeclared entry is placed.
const declared = { a: ["zzz-heavy", "zzz-heavier"], b: ["aaa-light"], c: [] };
const plan = planAssignments(["zzz-heavy", "zzz-heavier", "aaa-light", "newcomer"], declared, {
  names: ["a", "b", "c"],
  loadOf: (name) => declared[name].length,
});
assert.deepEqual(plan.groups.a.toSorted(), ["zzz-heavy", "zzz-heavier"].toSorted(), "declared members never move out of the heaviest group");
assert.deepEqual(plan.groups.b, ["aaa-light"], "a declared member keeps its group");
assert.deepEqual(plan.auto.map(({ entry }) => entry), ["newcomer"], "only the undeclared entry is auto-assigned");
assert.deepEqual(
  [...plan.groups.a, ...plan.groups.b, ...plan.groups.c].sort(),
  ["zzz-heavy", "zzz-heavier", "aaa-light", "newcomer"].sort(),
  "the union is exactly the declared plus the new entry",
);
assert.equal(plan.groups.c.length, 1, "the new entry opens the empty shard first");

// Reproducibility: the same inputs give the same split across repeated calls,
// across a shuffled input order, and across an input that is a superset whose
// declared part did not change.
const repo = ["alpha", "beta", "gamma", "delta", "epsilon"];
const base = { a: ["alpha"], b: ["beta"], c: ["gamma"] };
const first = planAssignments(repo, base, { names: ["a", "b", "c"] });
for (let run = 0; run < 3; run += 1) {
  assert.deepEqual(planAssignments(repo, base, { names: ["a", "b", "c"] }), first, `run ${run + 1} is identical`);
}
const shuffled = ["epsilon", "gamma", "delta", "alpha", "beta"];
assert.deepEqual(planAssignments(shuffled, base, { names: ["a", "b", "c"] }), first, "a shuffled input gives the same split");
const reversed = ["epsilon", "delta", "gamma", "beta", "alpha"];
assert.deepEqual(planAssignments(reversed, base, { names: ["a", "b", "c"] }), first, "a reversed input gives the same split");
assert.deepEqual(
  planAssignments([...repo, "zeta", "eta"], base, { names: ["a", "b", "c"] }),
  planAssignments(["zeta", "eta", "gamma", "beta", "epsilon", "alpha", "delta"], base, { names: ["a", "b", "c"] }),
  "adding two entries is order-independent too",
);

// Declared-only manifests regenerate unchanged: byte-stability is what keeps a
// regenerated manifest from looking like a membership change.
assert.deepEqual(
  planAssignments(repo, { a: ["alpha"], b: ["beta"], c: ["gamma", "delta", "epsilon"] }, { names: ["a", "b", "c"] }).groups,
  { a: ["alpha"], b: ["beta"], c: ["delta", "epsilon", "gamma"] },
  "an already complete declaration keeps every membership, sorted",
);

// The failure block: every error first, then the exact command, last.
const lines = failureLines("race-shards", ["group a: not a package in this module: x", "group c: no packages"]);
assert.deepEqual(lines.slice(0, 2), [
  "race-shards: group a: not a package in this module: x",
  "race-shards: group c: no packages",
], "each error is prefixed with the tool name");
assert.equal(lines.at(-1), `race-shards: fix: ${REGENERATE_COMMAND}`, "the last line is the exact regenerate command");
assert.match(lines.at(-1), /node scripts\/race-shards\.mjs --generate && node scripts\/web-tests-shards\.mjs --generate/, "the command is copy-pasteable");
assert.equal(failureLines("web-tests shards", []).length, 1, "even an empty error list still prints the command");
assert.equal(fixLine("web-tests shards"), `web-tests shards: fix: ${REGENERATE_COMMAND}`, "fixLine is the same last line on its own");

// printFailure writes the same block to stderr, so a caller cannot print a
// failure without the repair step next to it.
const written = [];
const original = console.error;
console.error = (line) => written.push(line);
try {
  printFailure("race-shards", ["group c: no packages"]);
} finally {
  console.error = original;
}
assert.deepEqual(written, failureLines("race-shards", ["group c: no packages"]), "printFailure writes exactly the action line plus the command");

console.log("shard-autogroup fixtures: ok");
