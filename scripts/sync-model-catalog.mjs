#!/usr/bin/env node
// sync-model-catalog.mjs — produce Keel's embedded jixoai/models-json snapshot.
//
// The public catalog repository (github.com/jixoai/models-json) is a build-time
// data producer, never a runtime dependency. This script pins one commit's
// `dist/models.json`, verifies its SHA-256, wraps the exact upstream bytes in a
// deterministic gzip stream, and writes the artifact plus its provenance
// manifest under `internal/modelcfg/catalog/`. Keel's Go code embeds those two
// files; startup never performs network I/O.
//
// Why gzip the exact upstream bytes rather than a reserialized subset:
//   - the decompressed artifact is byte-identical to the pinned dist/models.json
//     (sha256 proves it), so snapshot equivalence is mechanical;
//   - the artifact is deterministic (fixed gzip header, level 9, mtime 0, OS
//     255) — two runs are byte-identical;
//   - it keeps the binary small (~560 KB instead of ~14 MB) while preserving
//     every field, including raw upstream pricing provenance.
//
// Usage (cwd-independent):
//   node scripts/sync-model-catalog.mjs                 # fetch pinned commit, regenerate
//   node scripts/sync-model-catalog.mjs --source <file> # regenerate from a local dist/models.json
//   node scripts/sync-model-catalog.mjs --check         # fail if working tree is stale
//   node scripts/sync-model-catalog.mjs --check --source <file>
//   node scripts/sync-model-catalog.mjs --repin --source <file> --commit <sha>
//
// `--check` verifies against `--source` when supplied; otherwise it verifies
// the committed artifact self-consistently: the artifact decompresses to bytes
// whose SHA-256 equals the manifest's pinned source digest, its own digest
// matches the manifest artifact hash, and the deterministic gzip/manifest
// regeneration is byte-identical. No network is required for that check.
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { deflateRawSync, gunzipSync } from "node:zlib";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const REPO_ROOT = join(ROOT, "internal", "modelcfg", "catalog");
const ARTIFACT_REL = "internal/modelcfg/catalog/models-json.snapshot.json.gz";
const MANIFEST_REL = "internal/modelcfg/catalog/models-json.manifest.json";
const ARTIFACT_PATH = join(ROOT, ARTIFACT_REL);
const MANIFEST_PATH = join(ROOT, MANIFEST_REL);
const SOURCE_REPOSITORY = "https://github.com/jixoai/models-json";
const SOURCE_PATH = "dist/models.json";
const DEFAULT_COMMIT = "738a1da72b0e2793fb9228814681eb6286908b4b";

const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");

// CRC-32 (IEEE 802.3), kept local so the script has no Node-version-specific
// zlib.crc32 dependency.
const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let n = 0; n < 256; n += 1) {
    let c = n;
    for (let k = 0; k < 8; k += 1) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[n] = c >>> 0;
  }
  return table;
})();

function crc32(bytes) {
  let crc = 0xffffffff;
  for (let i = 0; i < bytes.length; i += 1) {
    crc = CRC_TABLE[(crc ^ bytes[i]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

/** Deterministic gzip: fixed 10-byte header (mtime=0, XFL=9, OS=255) + raw
 * deflate level 9 + CRC-32/ISIZE trailer. */
export function gzipDeterministic(bytes) {
  const header = Buffer.from([0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x02, 0xff]);
  const body = deflateRawSync(bytes, { level: 9, memLevel: 9, strategy: 0 });
  const trailer = Buffer.alloc(8);
  trailer.writeUInt32LE(crc32(bytes), 0);
  trailer.writeUInt32LE(bytes.length >>> 0, 4);
  return Buffer.concat([header, body, trailer]);
}

function readManifest() {
  if (!existsSync(MANIFEST_PATH)) return null;
  return JSON.parse(readFileSync(MANIFEST_PATH, "utf8"));
}

function sourceURL(commit) {
  return `https://raw.githubusercontent.com/jixoai/models-json/${commit}/${SOURCE_PATH}`;
}

function parseArgs(argv) {
  const args = { check: false, repin: false, source: "", commit: "" };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--check") args.check = true;
    else if (arg === "--repin") args.repin = true;
    else if (arg === "--source" || arg === "--commit") {
      i += 1;
      if (!argv[i]) throw new Error(arg + " requires a value");
      args[arg === "--source" ? "source" : "commit"] = argv[i];
    } else if (arg === "--help" || arg === "-h") {
      args.help = true;
    } else {
      throw new Error("unknown argument: " + arg);
    }
  }
  return args;
}

async function fetchPinned(commit) {
  const url = sourceURL(commit);
  const response = await fetch(url, { signal: AbortSignal.timeout(60000) });
  if (!response.ok) {
    throw new Error(`GET ${url} -> HTTP ${response.status}`);
  }
  return Buffer.from(await response.arrayBuffer());
}

function snapshotSummary(bytes) {
  const doc = JSON.parse(bytes.toString("utf8"));
  if (doc.schemaVersion !== "1") throw new Error(`snapshot schemaVersion = ${JSON.stringify(doc.schemaVersion)}, want "1"`);
  if (!Array.isArray(doc.providers) || !Array.isArray(doc.models)) {
    throw new Error("snapshot must carry providers[] and models[]");
  }
  if (!doc.taxonomy || !Array.isArray(doc.taxonomy.kinds) || doc.taxonomy.kinds.length !== 7) {
    throw new Error("snapshot must carry the seven-kind taxonomy");
  }
  return {
    schemaVersion: doc.schemaVersion,
    providers: doc.providers.length,
    models: doc.models.length,
    kinds: doc.taxonomy.kinds.map((entry) => entry.kind),
  };
}

function buildManifest(sourceBytes, artifactBytes, commit) {
  const summary = snapshotSummary(sourceBytes);
  return {
    manifestVersion: 1,
    source: {
      repository: SOURCE_REPOSITORY,
      commit,
      path: SOURCE_PATH,
      url: sourceURL(commit),
      sha256: sha256(sourceBytes),
      bytes: sourceBytes.length,
    },
    artifact: {
      path: ARTIFACT_REL,
      sha256: sha256(artifactBytes),
      bytes: artifactBytes.length,
    },
    snapshot: summary,
    generatedBy: "scripts/sync-model-catalog.mjs",
  };
}

function renderManifest(manifest) {
  // Insertion order is fixed by buildManifest; no timestamps or host paths.
  return `${JSON.stringify(manifest, null, 2)}\n`;
}

function compareWorkingTree(artifactBytes, manifestText) {
  const problems = [];
  const currentArtifact = existsSync(ARTIFACT_PATH) ? readFileSync(ARTIFACT_PATH) : null;
  if (!currentArtifact) {
    problems.push(`missing ${ARTIFACT_REL}`);
  } else if (!currentArtifact.equals(artifactBytes)) {
    problems.push(`${ARTIFACT_REL} differs from the pinned snapshot (run node scripts/sync-model-catalog.mjs)`);
  }
  const currentManifest = existsSync(MANIFEST_PATH) ? readFileSync(MANIFEST_PATH, "utf8") : null;
  if (currentManifest === null) {
    problems.push(`missing ${MANIFEST_REL}`);
  } else if (currentManifest !== manifestText) {
    problems.push(`${MANIFEST_REL} differs from the generated manifest (run node scripts/sync-model-catalog.mjs)`);
  }
  return problems;
}

function verifyTrackedArtifact(manifest) {
  const problems = [];
  if (!existsSync(ARTIFACT_PATH)) {
    problems.push(`missing ${ARTIFACT_REL}`);
    return { problems, bytes: null };
  }
  const bytes = readFileSync(ARTIFACT_PATH);
  if (bytes.length !== manifest.artifact.bytes || sha256(bytes) !== manifest.artifact.sha256) {
    problems.push(`${ARTIFACT_REL} differs from the pinned snapshot (run node scripts/sync-model-catalog.mjs)`);
  }
  return { problems, bytes };
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  if (args.help) {
    process.stdout.write(
      "Usage: node scripts/sync-model-catalog.mjs [--check] [--source <path>] [--commit <sha>] [--repin]\n",
    );
    return 0;
  }
  const manifest = readManifest();
  const commit = args.commit || DEFAULT_COMMIT;
  if (manifest && !args.repin && manifest.source.commit !== commit) {
    console.error(
      `sync-model-catalog: manifest pins commit ${manifest.source.commit}, but this script pins ${commit}; ` +
        "pass --repin --source <path> --commit <sha> to move the pin",
    );
    return 1;
  }
  const pinnedSourceSha = manifest?.source?.sha256 || "";

  if (args.check && !args.source && !manifest) {
    console.error("sync-model-catalog: --check needs an existing manifest or --source <path>");
    return 1;
  }

  let source = null;
  let origin = "";
  let offline = false;
  if (args.source || process.env.KEEL_MODELS_JSON_SOURCE) {
    const path = args.source || process.env.KEEL_MODELS_JSON_SOURCE;
    source = readFileSync(resolve(path));
    origin = path;
  } else if (manifest && !args.repin) {
    // The pinned artifact is itself the exact source bytes: verify its envelope
    // against the manifest, then decompress it. This makes both --check and a
    // plain rebuild deterministic and offline-safe.
    const { problems, bytes } = verifyTrackedArtifact(manifest);
    if (problems.length > 0) {
      console.error("sync-model-catalog: stale working tree:");
      for (const problem of problems) console.error("  - " + problem);
      console.error("sync-model-catalog: fix: node scripts/sync-model-catalog.mjs [--source <path>]");
      return 1;
    }
    try {
      source = gunzipSync(bytes);
    } catch (error) {
      console.error(`sync-model-catalog: ${ARTIFACT_REL} is not a valid gzip snapshot: ${error.message}`);
      return 1;
    }
    origin = "artifact";
    offline = true;
  } else {
    try {
      source = await fetchPinned(commit);
      origin = sourceURL(commit);
    } catch (error) {
      console.error(`sync-model-catalog: could not fetch ${sourceURL(commit)}: ${error.message}`);
      console.error("sync-model-catalog: pass --source <path to dist/models.json> for an offline build");
      return 1;
    }
  }

  if (!source) {
    console.error("sync-model-catalog: no source could be read; pass --source <path to dist/models.json>");
    return 1;
  }

  if (pinnedSourceSha && !args.repin) {
    const got = sha256(source);
    if (got !== pinnedSourceSha) {
      const where = origin === "artifact" ? "embedded artifact" : origin;
      console.error(
        `sync-model-catalog: source sha256 ${got} (${where}) does not match pinned ${pinnedSourceSha} ` +
          `from ${MANIFEST_REL}; refusing to drift`,
      );
      return 1;
    }
  }

  const artifactBytes = gzipDeterministic(source);
  const manifestDoc = buildManifest(source, artifactBytes, commit);
  const manifestText = renderManifest(manifestDoc);

  if (args.check) {
    const problems = compareWorkingTree(artifactBytes, manifestText);
    if (problems.length > 0) {
      console.error("sync-model-catalog: stale working tree:");
      for (const problem of problems) console.error("  - " + problem);
      console.error("sync-model-catalog: fix: node scripts/sync-model-catalog.mjs [--source <path>]");
      return 1;
    }
    const { providers, models, kinds } = manifestDoc.snapshot;
    console.log(
      `sync-model-catalog: current (${providers} providers / ${models} models / ${kinds.length} kinds; ` +
        `source ${manifestDoc.source.sha256.slice(0, 12)}…, artifact ${manifestDoc.artifact.sha256.slice(0, 12)}…; ` +
        `${offline ? "verified artifact" : origin})`,
    );
    return 0;
  }

  if (manifest && !args.repin && sha256(source) !== manifest.source.sha256) {
    console.error(
      `sync-model-catalog: local source does not match the pinned commit ${manifest.source.commit}; ` +
        "pass --repin --commit <sha> to move the pin",
    );
    return 1;
  }

  mkdirSync(REPO_ROOT, { recursive: true });
  writeFileSync(ARTIFACT_PATH, artifactBytes);
  writeFileSync(MANIFEST_PATH, manifestText);
  const { providers, models, kinds } = manifestDoc.snapshot;
  console.log(
    `sync-model-catalog: wrote ${ARTIFACT_REL} (${artifactBytes.length} bytes, sha256 ${manifestDoc.artifact.sha256}) ` +
      `for ${providers} providers / ${models} models / ${kinds.length} kinds from commit ${commit}`,
  );
  return 0;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().then(
    (code) => {
      process.exitCode = code;
    },
    (error) => {
      console.error("sync-model-catalog: " + (error && error.stack ? error.stack : error));
      process.exitCode = 1;
    },
  );
}
