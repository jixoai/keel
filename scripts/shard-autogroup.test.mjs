#!/usr/bin/env node
// Fixtures for scripts/shard-autogroup.mjs (issue #400).
//
// The rule is the contract: a package or test file that a manifest does not
// declare is placed by a pure function of its own path plus the DECLARED
// baseline — not of any sibling unknown, and not of input order. These fixtures
// pin the arithmetic (fixed digests), the reviewer's pair sweep (adding one
// unknown must never move another: zero moves over all ordered pairs), the
// real `internal/webpush` / `internal/fetchurl` case, the add-only property
// (declared members never move), and the failure text.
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
  placeDigest,
  placementWeights,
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
assert.match(AUTO_RULE, /mod sum\(weight\)/, "the printed rule states the slot arithmetic");
assert.match(AUTO_RULE, /declared load/, "the printed rule states the declared baseline");

// sha256 as UTF-8, lowercase hex, and a fixed digest so the rule cannot drift
// silently: changing the hash algorithm or the encoding changes this literal.
const known = digestOf("github.com/jixoai/keel/internal/webpush");
assert.equal(known, "ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7", "the digest is sha256 of the UTF-8 path, lowercase hex");
assert.equal(digestOf(known), createHash("sha256").update(known, "utf8").digest("hex"), "the digest helper is plain sha256-utf8");
assert.equal(digestIndex(known, 3), 2, "digest mod the group count picks a slot");
assert.equal(digestIndex("00", 3), 0, "an all-zero digest maps to slot 0");
assert.equal(digestIndex("0f", 3), 0, "a small digest maps by integer value");
assert.equal(digestIndex("10", 5), 1, "0x10 mod 5 is 1 (BigInt, not a double)");

// Equal declared loads: every group gets weight 1, so x = digest mod 3 and the
// sorted names select the group. The weights are in tenths and divided by
// their gcd, so an exactly balanced baseline is the plain hash mapping.
const balanced = placementWeights(["a", "b", "c"], () => 0);
assert.deepEqual(balanced.names, ["a", "b", "c"], "names are sorted, independent of the input order");
assert.deepEqual(balanced.weights, [1, 1, 1], "equal declared loads give one unit each");
assert.equal(balanced.total, 3n, "the total is the group count");
assert.deepEqual(balanced.bounds, [1, 2, 3], "each group owns one unit");
assert.deepEqual(placementWeights(["c", "a", "b"], () => 0).names, ["a", "b", "c"], "the baseline depends on names and loads, not array order");
assert.equal(placeDigest(known, balanced), "c", "webpush's digest maps to c on a balanced baseline");
assert.equal(placeDigest(digestOf("github.com/jixoai/keel/internal/fetchurl"), balanced), "a", "fetchurl's digest maps to a on a balanced baseline");

// An unbalanced declared baseline gives the lighter groups proportionally more
// room: a=100, b=50, c=0 -> weights 1, 51, 101 (gcd 10, tenths) over 153.
const heavy = placementWeights(["a", "b", "c"], (name) => ({ a: 100, b: 50, c: 0 })[name]);
assert.deepEqual(heavy.weights, [1, 51, 101], "weights are the room below max+1, gcd-reduced");
assert.equal(heavy.total, 153n, "the total is the sum of the weights");
assert.deepEqual(heavy.bounds, [1, 52, 153], "the cumulative walk is built from those weights");
assert.equal(placeDigest(known, heavy), "c", "webpush routes to the lightest group c under the heavy baseline");
assert.equal(placeDigest(digestOf("github.com/jixoai/keel/internal/fetchurl"), heavy), "c", "fetchurl routes to the lightest group c under the heavy baseline");

// Equal serialized loads regardless of scale (seconds vs tenths): 575.8/575.8/574.8
// gives a,b one unit and c two, a stable mapping.
const near = placementWeights(["a", "b", "c"], (name) => ({ a: 575.8, b: 575.8, c: 574.8 })[name]);
assert.deepEqual(near.weights, [1, 1, 2], "a 1s deficit gives the light group double room");
assert.equal(near.total, 4n, "total 4");

// The rule is a pure function of the entry: on a balanced baseline, slot =
// digest % 3 and the group is the slot. Two fixed digests pin both the digest
// and the mapping.
const placements = autoAssign(
  ["github.com/jixoai/keel/internal/webpush", "github.com/jixoai/keel/internal/fetchurl"],
  ["a", "b", "c"],
  () => 0,
);
assert.deepEqual(
  placements.assignments.map(({ entry, group, digest }) => [entry.split("/").pop(), group, digest]),
  [
    ["webpush", "c", "ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7"],
    ["fetchurl", "a", "c9efdbf8baef9c3c6173f8f724d0bdf64b31c3d16612c49678a7b21fdb7d0563"],
  ],
  "ascending digest order (webpush ac84.. before fetchurl c9ef..), each group = digest mod 3",
);

// The reviewer's acceptance test: for any ordered pair of unknown entries,
// adding the later-sorted one must not move the earlier one. A mutating load
// (the first implementation) fails this; zero moves over all ordered pairs.
const synthetic = Array.from({ length: 200 }, (_, index) => `example.com/generated/pkg-${String(index).padStart(3, "0")}`);
const declared = { a: ["d-alpha"], b: ["d-beta"], c: ["d-gamma"] };
const base = [...declared.a, ...declared.b, ...declared.c];
const groupOf = (repoEntries, entry) => {
  const { auto } = planAssignments(repoEntries, declared, { names: ["a", "b", "c"] });
  return auto.find(({ entry: candidate }) => candidate === entry).group;
};
const alone = new Map(synthetic.map((entry) => [entry, groupOf([...base, entry], entry)]));
let pairs = 0;
let moves = 0;
for (const first of synthetic) {
  for (const second of synthetic) {
    if (first === second) continue;
    for (const [ordered, other] of [
      [first, second],
      [second, first],
    ]) {
      const after = groupOf([...base, ordered, other], ordered);
      pairs += 1;
      if (after !== alone.get(ordered)) moves += 1;
    }
  }
}
assert.equal(pairs, 200 * 199 * 2, "the sweep covers every ordered pair in both orders");
assert.equal(moves, 0, "no unknown entry ever moves when another unknown is added (review P1)");

// The real case the issue names: with the pre-#400 baseline, `webpush` and
// `fetchurl` each land where they land alone, in either input order.
const realWebpush = "github.com/jixoai/keel/internal/webpush";
const realFetchurl = "github.com/jixoai/keel/internal/fetchurl";
const realGroups = (entries) => planAssignments([...base, ...entries], declared, { names: ["a", "b", "c"] }).auto.map(({ entry, group }) => [entry, group]);
const together = realGroups([realFetchurl, realWebpush]).sort();
assert.deepEqual(
  together,
  [
    [realFetchurl, "a"],
    [realWebpush, "c"],
  ].sort(),
  "webpush and fetchurl each take their own slot (c and a) when declared together",
);
assert.deepEqual(realGroups([realWebpush]), [[realWebpush, "c"]], "webpush alone takes the same group (c)");
assert.deepEqual(realGroups([realFetchurl]), [[realFetchurl, "a"]], "fetchurl alone takes the same group (a)");
assert.deepEqual(realGroups([realWebpush, realFetchurl]).sort(), together, "input order does not change either group");

// Declared members never move, and the union is exact.
const declaredWithHeavy = { a: ["pkg/heavy-1", "pkg/heavy-2"], b: ["pkg/light"], c: [] };
const plan = planAssignments(["pkg/heavy-1", "pkg/heavy-2", "pkg/light", "pkg/newcomer"], declaredWithHeavy, {
  names: ["a", "b", "c"],
  loadOf: (name) => declaredWithHeavy[name].length,
});
assert.deepEqual(plan.groups.a.toSorted(), ["pkg/heavy-1", "pkg/heavy-2"], "declared members stay in the heaviest group");
assert.deepEqual(plan.groups.b, ["pkg/light"], "a declared member keeps its group");
assert.deepEqual(plan.auto.map(({ entry }) => entry), ["pkg/newcomer"], "only the undeclared entry is auto-assigned");
assert.deepEqual(
  [...plan.groups.a, ...plan.groups.b, ...plan.groups.c].sort(),
  ["pkg/heavy-1", "pkg/heavy-2", "pkg/light", "pkg/newcomer"].sort(),
  "the union is exactly the declared plus the new entry",
);
assert.equal(plan.groups.c.length, 1, "the newcomer lands in the empty group");

// Reproducibility: the same inputs give the same split across repeated calls,
// a shuffled input order, and a reversed one.
const repo = ["alpha", "beta", "gamma", "delta", "epsilon"];
const simple = { a: ["alpha"], b: ["beta"], c: ["gamma"] };
const first = planAssignments(repo, simple, { names: ["a", "b", "c"] });
for (let run = 0; run < 3; run += 1) {
  assert.deepEqual(planAssignments(repo, simple, { names: ["a", "b", "c"] }), first, `run ${run + 1} is identical`);
}
assert.deepEqual(planAssignments(["epsilon", "gamma", "delta", "alpha", "beta"], simple, { names: ["a", "b", "c"] }), first, "a shuffled input gives the same split");
assert.deepEqual(planAssignments(["epsilon", "delta", "gamma", "beta", "alpha"], simple, { names: ["a", "b", "c"] }), first, "a reversed input gives the same split");

// Declared-only manifests regenerate unchanged: byte-stability is what keeps a
// regenerated manifest from looking like a membership change.
assert.deepEqual(
  planAssignments(repo, { a: ["alpha"], b: ["beta"], c: ["gamma", "delta", "epsilon"] }, { names: ["a", "b", "c"] }).groups,
  { a: ["alpha"], b: ["beta"], c: ["delta", "epsilon", "gamma"] },
  "an already complete declaration keeps every membership, sorted",
);

// Log order: ascending digest, path as the tie-break.
const ordered = sortPending(["b", "a", "c"]).map(({ entry }) => entry);
assert.deepEqual(ordered, ["a", "b", "c"].sort((left, right) => (digestOf(left) < digestOf(right) ? -1 : 1)), "entries sort by digest");
assert.deepEqual(sortPending(["b", "a"]), sortPending(["a", "b"]), "the pending order is input-order independent");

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
