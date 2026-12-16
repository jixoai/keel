#!/usr/bin/env node
// Deterministic-import checks for scripts/sync-model-catalog.mjs.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { gunzipSync } from "node:zlib";
import { gzipDeterministic } from "./sync-model-catalog.mjs";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");

// Deterministic gzip envelope: fixed header + level 9 + crc32/isize.
const fixture = Buffer.from('{"schemaVersion":"1","providers":[],"models":[]}\n', "utf8");
const first = gzipDeterministic(fixture);
const second = gzipDeterministic(fixture);
assert.ok(first.equals(second), "gzipDeterministic must be byte-identical across runs");
assert.deepEqual([...first.subarray(0, 10)], [0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x02, 0xff], "fixed gzip header");
assert.ok(gunzipSync(first).equals(fixture), "gzip roundtrip must preserve source bytes");

// The committed artifact is the pinned source bytes and matches its manifest.
const manifest = JSON.parse(readFileSync(join(root, "internal/modelcfg/catalog/models-json.manifest.json"), "utf8"));
const artifact = readFileSync(join(root, "internal/modelcfg/catalog/models-json.snapshot.json.gz"));
assert.equal(artifact.length, manifest.artifact.bytes);
assert.equal(sha256(artifact), manifest.artifact.sha256);
const source = gunzipSync(artifact);
assert.equal(source.length, manifest.source.bytes);
assert.equal(sha256(source), manifest.source.sha256);
assert.equal(manifest.source.commit, "738a1da72b0e2793fb9228814681eb6286908b4b");
assert.equal(manifest.snapshot.providers, 332);
assert.equal(manifest.snapshot.models, 10381);

// --check verifies the working tree offline and fails closed when stale.
const check = spawnSync(process.execPath, ["scripts/sync-model-catalog.mjs", "--check"], {
  cwd: root,
  encoding: "utf8",
});
assert.equal(check.status, 0, check.stderr || check.stdout);
assert.match(check.stdout, /current \(332 providers \/ 10381 models \/ 7 kinds/);

console.log("sync-model-catalog test: ok");
