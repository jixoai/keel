#!/usr/bin/env node
// Fixtures for scripts/web-tests-shards.mjs (the #199 shard coverage proof).
//
// These pin the fail-closed cases: a test file missing from every shard, a file
// assigned twice, an unknown/deleted path, a path outside web/, and the totals
// parser the shard summary depends on. They run before the manifests are used
// in CI, without NSH or a checkout of the suite.
import assert from "node:assert/strict";
import { generateShards, parseTotals, validateShards, workflowShards } from "./web-tests-shards.mjs";

const repo = ["src/data/a.test.ts", "src/screens/b.tui.test.tsx", "speech.test.tsx"];
const clean = { a: repo.slice(0, 1), b: repo.slice(1, 2), c: repo.slice(2) };

assert.deepEqual(workflowShards(), ["a", "b", "c"], "ci.yml web-tests matrix matches SHARD_NAMES");
assert.deepEqual(validateShards(repo, clean), [], "a disjoint, exhaustive manifest passes");
assert.match(validateShards(repo, { a: repo.slice(0, 2), b: repo.slice(2), c: [], d: [] }).join("\n"), /manifest shards must be exactly a,b,c/, "a shard outside the CI matrix fails");
assert.match(validateShards(repo, { a: repo, b: [] }).join("\n"), /manifest shards must be exactly a,b,c/, "a missing matrix shard fails");

const unassigned = validateShards(repo, { a: repo, b: [], c: [] }).join("\n");
assert.match(unassigned, /shard b: no test files/, "an empty shard is rejected");
assert.match(validateShards(repo, { a: repo.slice(0, 1), b: repo.slice(1, 2), c: [] }).join("\n"), /not assigned to any shard: speech\.test\.tsx/, "a file in no shard fails the proof");
assert.match(validateShards(repo, { a: repo, b: [repo[0]], c: [] }).join("\n"), /assigned more than once: src\/data\/a\.test\.ts \(a, b\)/, "a file in both shards fails the proof");
assert.match(validateShards(repo, { a: repo, b: ["src/old.test.ts"], c: [] }).join("\n"), /not a tracked test file under web\/: src\/old\.test\.ts/, "a stale path fails the proof");
assert.match(validateShards(repo, { a: repo, b: ["../outside.test.ts"], c: [] }).join("\n"), /path must stay under web/, "a traversal path fails the proof");
assert.match(validateShards(repo, { a: repo, b: ["src/data/a.ts"], c: [] }).join("\n"), /not a \*\.test\.ts\(x\) file/, "a non-test path fails the proof");

assert.deepEqual(parseTotals("✓ 986 tests: 984 passed, 0 failed, 2 skipped (29m 35s)"), {
  tests: 986,
  passed: 984,
  failed: 0,
  skipped: 2,
  durationMs: 1_775_000,
});
assert.deepEqual(parseTotals("✓ 1 test: 1 passed, 0 failed (73ms)"), {
  tests: 1,
  passed: 1,
  failed: 0,
  skipped: 0,
  durationMs: 73,
});
assert.deepEqual(parseTotals("\u001b[32m✓\u001b[0m 3 tests: 2 passed, 1 failed (1m 2.5s)"), {
  tests: 3,
  passed: 2,
  failed: 1,
  skipped: 0,
  durationMs: 62_500,
});
assert.equal(parseTotals("built the app"), undefined, "a missing totals line is not a pass");


// --generate must place new files without rebalancing what is already assigned:
// the checked-in split is duration-balanced, so a generator that moved files
// would be an unreviewable membership change (issue #376 reviewer ask).
function asShards(shards) {
  return Object.fromEntries(Object.entries(shards).map(([k, v]) => [k, [...v].sort()]));
}
const sized = { a: [...repo].slice(0, 2), b: [repo[2]], c: [] };
const regenerated = generateShards([...repo, "src/data/new.test.ts", "src/screens/new.tui.test.tsx"], sized);
assert.deepEqual(
  regenerated.a,
  [...sized.a].sort(),
  "an existing assignment survives untouched even though a is the largest shard",
);
assert.deepEqual(
  [repo[0], repo[1]].sort(),
  regenerated.a,
  "every previously assigned file keeps its shard",
);
// Two new files, shard sizes 2/1/0: the first goes to the empty shard, the
// second to the next lightest — the placement rule is fewest files first.
assert.deepEqual(regenerated.c, ["src/data/new.test.ts"], "the first new file fills the empty shard");
assert.deepEqual(regenerated.b, [repo[2], "src/screens/new.tui.test.tsx"].sort(), "the second new file goes to the next lightest");
assert.equal(regenerated.a.length + regenerated.b.length + regenerated.c.length, 5, "nothing is lost or duplicated");
assert.deepEqual(
  Object.values(regenerated).flat().sort(),
  [...repo, "src/data/new.test.ts", "src/screens/new.tui.test.tsx"].sort(),
  "regeneration covers exactly the tracked set plus the new files",
);
const dropped = generateShards(repo, { a: [repo[0], "src/gone.test.ts"], b: [repo[1]], c: [repo[2]] });
assert.ok(!dropped.a.includes("src/gone.test.ts"), "a stale path is dropped rather than carried forward");
assert.deepEqual(dropped.a, [repo[0]], "dropping a stale path does not move a live one");
assert.deepEqual(
  generateShards(repo, clean),
  asShards({ a: clean.a, b: clean.b, c: clean.c }),
  "an already complete manifest regenerates unchanged",
);

console.log("web-tests shards self-test: ok");
