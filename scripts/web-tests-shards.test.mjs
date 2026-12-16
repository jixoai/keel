#!/usr/bin/env node
// Fixtures for scripts/web-tests-shards.mjs (the #199 shard coverage proof and
// the #400 auto-placement rule).
//
// They pin the fail-closed cases without NSH or a checkout: a file assigned
// twice, an unknown/deleted path, a path outside web/, a non-test path, an
// empty shard, and the totals parser the shard summary depends on. They also
// pin what #400 adds: a file `git ls-files` reports but the manifest does not
// declare is placed by the shared hash rule (fewest files first, digest
// tie-break), deterministically across three runs and across a shuffled input;
// an existing assignment never moves; and every failure that can be repaired
// ends with the exact regenerate command.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import {
  checkManifest,
  generateShards,
  parseTotals,
  resolveShards,
  validateShards,
  workflowShards,
} from "./web-tests-shards.mjs";
import { REGENERATE_COMMAND, AUTO_RULE, digestIndex, digestOf, failureLines } from "./shard-autogroup.mjs";

const repo = ["src/data/a.test.ts", "src/screens/b.tui.test.tsx", "speech.test.tsx"];
const clean = { a: repo.slice(0, 1), b: repo.slice(1, 2), c: repo.slice(2) };

assert.deepEqual(workflowShards(), ["a", "b", "c"], "ci.yml web-tests matrix matches SHARD_NAMES");
assert.deepEqual(validateShards(repo, clean), [], "a disjoint, exhaustive manifest passes");
assert.match(
  validateShards(repo, { a: repo.slice(0, 2), b: repo.slice(2), c: [], d: [] }).join("\n"),
  /manifest shards must be exactly a,b,c/,
  "a shard outside the CI matrix fails",
);
assert.match(validateShards(repo, { a: repo, b: [] }).join("\n"), /manifest shards must be exactly a,b,c/, "a missing matrix shard fails");
assert.match(
  validateShards(repo, { a: [repo[0]], b: [repo[1], repo[2]], c: [] }).join("\n"),
  /shard c: no test files/,
  "an empty shard the repo cannot fill is rejected",
);
assert.deepEqual(
  validateShards([...repo, "src/data/zzz.test.ts"], { a: repo.slice(0, 1), b: repo.slice(1, 2), c: [] }),
  [],
  "an empty shard the auto rule fills (zzz lands in c) is not an error",
);
// speech.test.tsx's digest mod 4 is 0 (weights a=1, b=1, c=2 -> total 4), so it
// lands in a; c stays empty and is still an error. A digest never reaches a
// shard just because that shard is empty.
assert.match(
  validateShards(repo, { a: [repo[0]], b: [repo[1]], c: [] }).join("\n"),
  /shard c: no test files/,
  "an empty shard the picked digest does not reach is still an error",
);
assert.match(validateShards(repo, { a: repo, b: [repo[0]], c: [] }).join("\n"), /assigned more than once: src\/data\/a\.test\.ts \(a, b\)/, "a file in two shards fails the proof");
assert.match(validateShards(repo, { a: repo, b: ["src/old.test.ts"], c: [] }).join("\n"), /not a tracked test file under web\/: src\/old\.test\.ts/, "a stale path fails the proof");
assert.match(validateShards(repo, { a: repo, b: ["../outside.test.ts"], c: [] }).join("\n"), /path must stay under web/, "a traversal path fails the proof");
assert.match(validateShards(repo, { a: repo, b: ["src/data/a.ts"], c: [] }).join("\n"), /not a \*\.test\.ts\(x\) file/, "a non-test path fails the proof");
assert.match(validateShards(repo, { a: repo, b: "not-an-array", c: [] }).join("\n"), /shard b: files must be an array/, "a non-array shard fails");

// An unassigned file is now placed, not an error: the proof still holds.
const extended = [...repo, "src/data/new.test.ts", "src/screens/new.tui.test.tsx"];
const resolved = resolveShards(extended, clean);
assert.deepEqual(resolved.errors, [], "new files do not fail the proof");
assert.deepEqual(
  resolved.auto.map(({ entry }) => entry),
  ["src/data/new.test.ts", "src/screens/new.tui.test.tsx"],
  "both new files are placed, whether they are in the input first or last",
);
assert.deepEqual(
  Object.values(resolved.shards).flat().sort(),
  [...extended].sort(),
  "the union is exactly git ls-files",
);
assert.equal(new Set(Object.values(resolved.shards).flat()).size, extended.length, "no file appears twice");
assert.deepEqual(
  Object.values(clean).flat().sort(),
  Object.values(resolved.shards).flat().filter((file) => repo.includes(file)).sort(),
  "every declared file keeps its declared shard",
);

// The declared baseline is one file per shard, so the weights are 1/1/1 and a
// new file's group is simply `shards[digest mod 3]` in sorted name order.
// src/data/new.test.ts  5ff43abf.. -> digest mod 3 = 2 -> c
// src/screens/new.tui.test.tsx 8c63d0c7.. -> digest mod 3 = 0 -> a
assert.equal(resolved.shards.a.length, 2, "a declared shard gains the second new file");
assert.equal(resolved.shards.b.length, 1, "b receives neither new file");
assert.equal(resolved.shards.c.length, 2, "the first new file goes to the group its digest picks");
assert.deepEqual(resolved.shards.c.toSorted(), ["speech.test.tsx", "src/data/new.test.ts"].toSorted(), "the digest picks c for new.test.ts");
assert.deepEqual(
  resolved.shards.a.toSorted(),
  ["src/data/a.test.ts", "src/screens/new.tui.test.tsx"].toSorted(),
  "new.tui.test.tsx maps to a (digest mod 3 = 0)",
);
assert.equal(digestIndex(digestOf("src/data/new.test.ts"), 3), 2, "new.test.ts's digest maps to the third shard");
assert.equal(digestIndex(digestOf("src/screens/new.tui.test.tsx"), 3), 0, "new.tui.test.tsx maps to the first shard");

// Deterministic across three runs and across a shuffled input: no clock, no
// randomness, no dependence on the order ls-files returned the files.
const threeRuns = [0, 1, 2].map(() => resolveShards(extended, clean));
assert.deepEqual(threeRuns[1], threeRuns[0], "run 2 equals run 1");
assert.deepEqual(threeRuns[2], threeRuns[0], "run 3 equals run 1");
const shuffled = [extended[4], extended[2], extended[0], extended[3], extended[1]];
assert.deepEqual(resolveShards(shuffled, clean), threeRuns[0], "a shuffled input gives the same split");
const declaredReordered = { c: clean.c, a: clean.a, b: clean.b };
assert.deepEqual(resolveShards(extended, declaredReordered), threeRuns[0], "the manifest's shard key order does not matter");

// --generate is additive: it drops only stale paths, keeps every existing
// assignment, and places the new file by the same rule as --check. A complete
// manifest regenerates unchanged (byte-stability keeps a regen out of a diff).
const sized = { a: ["src/data/a.test.ts", "src/data/b.test.ts"], b: ["src/screens/b.tui.test.tsx"], c: [] };
const sizedRepo = [...repo, "src/data/b.test.ts", "src/data/zzz.test.ts"];
const generated = generateShards(sizedRepo, sized);
assert.deepEqual(generated.a, ["src/data/a.test.ts", "src/data/b.test.ts"], "an existing assignment survives untouched even though a is the largest shard");
assert.deepEqual(
  generated.b,
  ["src/screens/b.tui.test.tsx", "speech.test.tsx"].sort(),
  "the second existing assignment is untouched, and speech's digest (2 mod 6, bounds 1/3/6) lands in b",
);
// Declared counts are a=2, b=1, c=0 -> weights 1,2,3 over 6; zzz's digest is 5 mod 6,
// the last unit, which belongs to c.
assert.deepEqual(generated.c, ["src/data/zzz.test.ts"], "the unassigned file lands in c (the lightest, widest interval)");
assert.equal(generated.a.length + generated.b.length + generated.c.length, 5, "nothing is lost or duplicated");
assert.deepEqual(
  Object.values(generated).flat().sort(),
  [...sizedRepo].sort(),
  "regeneration covers exactly the tracked set",
);
const dropped = generateShards(repo, { a: [repo[0], "src/gone.test.ts"], b: [repo[1]], c: [repo[2]] });
assert.ok(!dropped.a.includes("src/gone.test.ts"), "a stale path is dropped rather than carried forward");
assert.deepEqual(dropped.a, [repo[0]], "dropping a stale path does not move a live one");
assert.deepEqual(
  generateShards(repo, clean),
  { a: ["src/data/a.test.ts"], b: ["src/screens/b.tui.test.tsx"], c: ["speech.test.tsx"] },
  "an already complete manifest regenerates unchanged",
);

// The totals parser the shard summary depends on.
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

// The failure text: the stale path cannot be placed, so the message must name
// it and end with the exact command that drops it.
const stale = validateShards(repo, { a: [repo[0], "src/gone.test.ts"], b: [repo[0]], c: [repo[2]] });
assert.match(stale.join("\n"), /not a tracked test file under web\/: src\/gone\.test\.ts/, "the stale path is named");
const staleLines = failureLines("web-tests shards", stale);
assert.equal(staleLines.at(-1), `web-tests shards: fix: ${REGENERATE_COMMAND}`, "every failure block ends with the exact regenerate command");
assert.match(staleLines.at(-1), /node scripts\/race-shards\.mjs --generate && node scripts\/web-tests-shards\.mjs --generate/, "the command is copy-pasteable");
assert.equal(staleLines.length, stale.length + 1, "the command is one line after the errors");
assert.match(AUTO_RULE, /sha256\(path\)/, "the printed auto rule names the hash");
assert.equal(
  createHash("sha256").update("src/data/new.test.ts", "utf8").digest("hex"),
  digestOf("src/data/new.test.ts"),
  "the digest is sha256 of the web/-relative path, UTF-8",
);

// --check's own failure block: drive checkManifest with a duplicate (not
// repairable by placement) and assert the printed tail is the command.
const duplicate = { shards: { a: [repo[0]], b: [repo[0]], c: [repo[2]] } };
const stderr = [];
const originalError = console.error;
console.error = (line) => stderr.push(line);
let failed;
try {
  failed = checkManifest(duplicate, { repo, disk: repo, requireWorkflow: false, log: () => {} });
} finally {
  console.error = originalError;
}
assert.deepEqual(failed.errors, ["assigned more than once: src/data/a.test.ts (a, b)"], "the duplicate is the reported error");
assert.equal(stderr.at(-1), `web-tests shards: fix: ${REGENERATE_COMMAND}`, "--check's last line is the exact regenerate command");
assert.equal(stderr.at(-2), "web-tests shards: assigned more than once: src/data/a.test.ts (a, b)", "the error precedes the command");

// A missing test file on disk is also unrepairable by placement, and carries
// the same tail: the command is how a human learns what to run.
const missingDisk = [...repo, "src/data/untracked.test.ts"];
const stderr2 = [];
console.error = (line) => stderr2.push(line);
try {
  checkManifest({ shards: clean }, { repo: missingDisk, disk: repo, requireWorkflow: false, log: () => {} });
} finally {
  console.error = originalError;
}
assert.equal(stderr2.at(-1), `web-tests shards: fix: ${REGENERATE_COMMAND}`, "a disk/manifest mismatch also ends with the command");

console.log("web-tests shards fixtures: ok");
