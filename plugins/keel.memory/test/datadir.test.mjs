// Data directory resolution: KEEL_MEMORY_DIR > <plugins root>/.data/keel.memory
// (derived from KEEL_PLUGIN_DIR) > <cwd>/.data. The plugin must never write
// inside its own package directory, so a package upgrade cannot destroy facts.

import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { Sidecar, tempDir, removeDir } from "./harness.mjs";

test("KEEL_MEMORY_DIR wins over everything", async () => {
  const pluginsRoot = tempDir();
  const dataDir = tempDir();
  const sidecar = new Sidecar(dataDir, { KEEL_PLUGIN_DIR: path.join(pluginsRoot, "keel.memory") });
  try {
    await sidecar.initialize(1);
    await sidecar.memory(2, { target: "memory", action: "add", content: "explicit dir test" });
    assert.equal(fs.existsSync(path.join(dataDir, "memory.ndjson")), true);
    assert.equal(fs.existsSync(path.join(pluginsRoot, ".data")), false, "the plugins-root fallback must not be used");
  } finally {
    await sidecar.stop();
    removeDir(pluginsRoot);
    removeDir(dataDir);
  }
});

test("without KEEL_MEMORY_DIR, KEEL_PLUGIN_DIR derives <root>/.data/<id> (never the package dir)", async () => {
  const pluginsRoot = tempDir();
  const packageDir = path.join(pluginsRoot, "keel.memory");
  fs.mkdirSync(packageDir, { recursive: true });
  const sidecar = new Sidecar(null, { KEEL_PLUGIN_DIR: packageDir });
  try {
    await sidecar.initialize(1);
    await sidecar.memory(2, { target: "memory", action: "add", content: "derived dir test" });
    const expected = path.join(pluginsRoot, ".data", "keel.memory", "memory.ndjson");
    assert.equal(fs.existsSync(expected), true);
    assert.equal(fs.existsSync(path.join(packageDir, "memory.ndjson")), false, "the package dir must stay clean");
    // The startup banner names the resolved directory.
    assert.ok(sidecar.stderr.includes(`dir=${path.join(pluginsRoot, ".data", "keel.memory")}`));
  } finally {
    await sidecar.stop();
    removeDir(pluginsRoot);
  }
});

test("with neither variable set, <cwd>/.data is the last resort (standalone run)", async () => {
  const cwd = tempDir();
  // macOS resolves /var to /private/var: process.cwd() returns the real path,
  // so the assertion compares against it too.
  const realCwd = fs.realpathSync(cwd);
  const sidecar = new Sidecar(null, {}, { cwd });
  try {
    await sidecar.initialize(1);
    await sidecar.memory(2, { target: "user", action: "add", content: "cwd fallback test" });
    assert.equal(fs.existsSync(path.join(realCwd, ".data", "user.ndjson")), true);
    assert.ok(sidecar.stderr.includes(`dir=${path.join(realCwd, ".data")}`), sidecar.stderr);
  } finally {
    await sidecar.stop();
    removeDir(cwd);
  }
});
