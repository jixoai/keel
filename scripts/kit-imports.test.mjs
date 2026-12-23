// Pins the `kit-imports: allow-layout-primitive` marker (issue #573 P2):
// the workspace content split (web/src/screens/workspace-columns.tsx) is the
// one screen allowed to use the layout primitive through the kept
// `resizable.tsx` content utility. Reverting/removing the marker must make the
// gate fail; a fixture without the marker must report the layout rule.
import assert from "node:assert/strict";
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const gate = join(root, "scripts", "kit-imports.mjs");
const target = join(root, "web", "src", "screens", "workspace-columns.tsx");
const source = readFileSync(target, "utf8");
const marker = /kit-imports:\s*allow-layout-primitive/;

assert.ok(marker.test(source), "workspace-columns.tsx must carry the allow-layout-primitive marker");

const run = (webDir) => spawnSync(process.execPath, [gate, "--web", webDir], { encoding: "utf8" });

// The real tree is clean with its marker in place.
const clean = run(join(root, "web"));
assert.equal(clean.status, 0, clean.stdout + clean.stderr);

// A fixture copy with the marker removed must fail on the layout-primitive rule;
// the same copy with the marker restored must pass.
const dir = mkdtempSync(join(tmpdir(), "kit-imports-marker-"));
try {
  const screens = join(dir, "web", "src", "screens");
  const kit = join(dir, "web", "src", "ui", "kit");
  cpSync(join(root, "web", "src", "ui", "kit"), kit, { recursive: true });
  cpSync(join(root, "web", "App.tsx"), join(dir, "web", "App.tsx"));
  cpSync(dirname(target), screens, { recursive: true });
  const copy = join(screens, "workspace-columns.tsx");

  writeFileSync(copy, source.replace(/\/\/ kit-imports:\s*allow-layout-primitive[^\n]*\n?/g, ""));
  const missing = run(join(dir, "web"));
  assert.equal(missing.status, 1, `removing the marker must fail the gate:\n${missing.stdout}`);
  assert.match(missing.stdout, /workspace-columns\.tsx:\d+ .*layout primitive/i);

  writeFileSync(copy, source);
  const restored = run(join(dir, "web"));
  assert.equal(restored.status, 0, `restoring the marker must pass:\n${restored.stdout}${restored.stderr}`);
} finally {
  rmSync(dir, { recursive: true, force: true });
}

console.log("kit-imports marker test: ok");
