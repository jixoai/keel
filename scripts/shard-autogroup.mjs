#!/usr/bin/env node
// Deterministic auto-placement for the CI shard manifests (issue #400).
//
// `scripts/race-shards.json` and `scripts/web-tests-shards.json` partition two
// moving sets: every package `go list ./...` reports, and every tracked
// `web/**/*.test.ts(x)` file. Both manifests are checked into the repository,
// so a branch cut from an older main sees a manifest that predates another
// session's new package or test file. Before this module the only fix was to
// edit JSON by hand, and `--check` reported the new entry as unassigned — the
// correct fail-closed verdict, but in a multi-session repository it blocked a
// pull request every time a sibling branch merged first (#392 red on
// `internal/webpush`, #399 red on `internal/fetchurl`).
//
// The rule removes the hand edit without lowering the proof. Placement MUST be
// a pure function of the entry plus the DECLARED baseline: it must not depend
// on which other undeclared entries exist, or on the order they appear. The
// first implementation got that wrong — it re-balanced a running load after
// each placement, so adding one unknown could move another unknown already
// placed (review P1, reproduced as a sweep: 435 of 870 ordered pairs moved).
// The rule below has no state between entries.
//
// The rule, stated exactly:
//
//   1. digest(entry) = sha256 of the entry path as UTF-8, lowercase hex.
//   2. For the DECLARED baseline only, each group gets a weight equal to its
//      free room below the heaviest declared group: `cap = max(load) + 1`
//      (one entry's cost for race, one file for web) and
//      `weight_g = cap - load_g`. Loads are scaled to integers in tenths and
//      the weights are divided by their gcd, so equal loads give one unit each
//      and an unbalanced baseline gives the lighter group proportionally more.
//   3. x = digest mod sum(weights). Walk the group names in sorted order and
//      take the first group whose cumulative weight exceeds x. With equal
//      loads this is exactly `groupNames[digest mod groupCount]`; with a heavy
//      group it routes the entry toward the light side.
//   4. Nothing else: no clock, no randomness, no locale-dependent comparison,
//      no dependence on the order `go list`/`git ls-files` returned the entries,
//      and no dependence on JSON object key order.
//
// `--generate` writes that same placement into the manifest, so the effective
// split a job runs is byte-identical to the one a regeneration would commit,
// and a regeneration never moves a member it did not just add.
import { createHash } from "node:crypto";

/** The one command that repairs either manifest. Every `--check` failure ends
 * with this line, so a human or an agent has the next step in the log. */
export const REGENERATE_COMMAND =
  "node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate";

/** The rule in one sentence, printed next to an auto-assignment in CI logs. */
export const AUTO_RULE =
  "x = sha256(path) mod sum(weight), weight = (max declared load + 1) - declared load, " +
  "walked over the group names in sorted order (a pure function of the entry and the declared manifest)";

/** sha256 of the entry path, lowercase hex. */
export function digestOf(entry) {
  return createHash("sha256").update(entry, "utf8").digest("hex");
}

/** The digest mapped into [0, length) — a 256-bit integer, so the mapping is
 * uniform and platform-independent (BigInt, not a double). */
export function digestIndex(digest, length) {
  return Number(BigInt(`0x${digest}`) % BigInt(length));
}

/** New entries in the one order logs and diffs use: digest ascending, path as
 * the collision tie-break. Placement itself does not depend on this order. */
export function sortPending(entries) {
  const pairs = entries.map((entry) => ({ entry, digest: digestOf(entry) }));
  return pairs.sort((left, right) => {
    if (left.digest !== right.digest) return left.digest < right.digest ? -1 : 1;
    if (left.entry !== right.entry) return left.entry < right.entry ? -1 : 1;
    return 0;
  });
}

function gcd(left, right) {
  let a = Math.abs(left);
  let b = Math.abs(right);
  while (b !== 0) [a, b] = [b, a % b];
  return a === 0 ? 1 : a;
}

/**
 * The declared-baseline weights and their cumulative boundaries. Pure in
 * (names, loadOf): the undeclared entries are not an argument. Loads are
 * handled in integer tenths, then the weights are divided by their gcd, so a
 * balanced baseline always becomes one unit per group.
 *
 * Returns { names: sorted names, weights, total, bounds } where bounds[i] is
 * the last index (exclusive) of names in the cumulative walk.
 */
export function placementWeights(names, loadOf) {
  const sorted = [...names].sort();
  if (sorted.length === 0) return { names: [], weights: [], total: 0n, bounds: [] };
  const scaled = sorted.map((name) => Math.round(loadOf(name) * 10));
  const maxScaled = Math.max(...scaled);
  const cap = maxScaled + 10; // one entry's cost (1s / 1 file) above the heaviest
  const raw = scaled.map((load) => Math.max(10, cap - load));
  const divisor = raw.reduce((acc, weight) => gcd(acc, weight), 0) || 1;
  const weights = raw.map((weight) => weight / divisor);
  const total = weights.reduce((acc, weight) => acc + weight, 0);
  const bounds = [];
  let running = 0;
  for (const weight of weights) {
    running += weight;
    bounds.push(running);
  }
  return { names: sorted, weights, total: BigInt(total), bounds };
}

/**
 * Map a digest to a group under the declared baseline. The single placement
 * decision of the whole module: no state, no sibling entries, no clock.
 */
export function placeDigest(digest, baseline) {
  if (baseline.names.length === 0) return undefined;
  const x = BigInt(`0x${digest}`) % baseline.total;
  for (let index = 0; index < baseline.names.length; index += 1) {
    if (x < BigInt(baseline.bounds[index])) return baseline.names[index];
  }
  return baseline.names[baseline.names.length - 1];
}

/**
 * Place every pending entry in exactly one group.
 *
 * Each entry is resolved independently from the declared baseline: no running
 * total, no mutation. A mutating load is exactly the review-P1 bug (adding one
 * unknown moved another).
 */
export function autoAssign(entries, names, loadOf) {
  const baseline = placementWeights(names, loadOf);
  if (baseline.names.length === 0) return { assignments: [], baseline };
  const assignments = sortPending(entries).map(({ entry, digest }) => ({
    entry,
    group: placeDigest(digest, baseline),
    digest,
  }));
  return { assignments, baseline };
}

/**
 * The effective split for one check: declared members stay exactly where the
 * manifest put them, and only entries absent from the declared list are placed
 * by `autoAssign`. `declared` maps group name -> entry array.
 *
 * This is a pure function of (declared manifest, repository entry list): each
 * undeclared entry's group depends on its own path and the declared baseline,
 * never on the other undeclared entries. It never moves a declared entry, so a
 * regeneration is additive: its diff is the placement of the new entries and
 * nothing else.
 */
export function planAssignments(repoEntries, declared, options = {}) {
  const names = [...(options.names ?? Object.keys(declared ?? {}).sort())];
  const loadOf = options.loadOf ?? ((name) => declared[name]?.length ?? 0);
  const groups = {};
  const placed = new Set();
  for (const name of names) {
    groups[name] = [...(declared?.[name] ?? [])];
    for (const entry of groups[name]) placed.add(entry);
    groups[name].sort();
  }
  const pending = repoEntries.filter((entry) => !placed.has(entry));
  const auto = autoAssign(pending, names, loadOf);
  for (const { entry, group } of auto.assignments) groups[group].push(entry);
  for (const name of names) groups[name].sort();
  return { groups, auto: auto.assignments };
}

/** The exact lines a failing `--check` prints: every error, then the one
 * command that repairs it, last so a log tail is actionable. */
export function failureLines(prefix, errors) {
  return [...errors.map((error) => `${prefix}: ${error}`), `${prefix}: fix: ${REGENERATE_COMMAND}`];
}

/** The repair line alone, for a failure path that already printed its own
 * errors (a run-time error, an unknown group). */
export function fixLine(prefix) {
  return `${prefix}: fix: ${REGENERATE_COMMAND}`;
}

/** Print the failure block. */
export function printFailure(prefix, errors) {
  for (const line of failureLines(prefix, errors)) console.error(line);
}
