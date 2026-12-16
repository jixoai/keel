#!/usr/bin/env node
// Temporary workaround for longbridge/nsh#5348, fixed upstream by #5115.
//
// nsh 0.9.0 pins nsh-testing =0.9.0. Building the web test host compiles
// nsh-testing for wasm32 (the `dev` feature pulls its `agent` module), but
// 0.9.0 gates `Screen::chain` off wasm32 (`src/screen.rs:3128`) while
// `hit_pointer_for` calls it unconditionally (`src/screen.rs:2789`):
//
//   error[E0599]: `&screen::Screen` is not an iterator
//     --> nsh-testing-0.9.0/src/screen.rs:2789:14
//     |             .chain(target)
//
// A warm cache can hide this; a cold cargo registry fails the web build.
// Upstream removed the cfg in longbridge/nsh#5115; it ships in the next nsh
// release (nsh-testing 0.10.0). Remove this script and its CI/local call once
// the pinned nsh CLI resolves nsh-testing >= 0.10.0 (a released CLI with
// assets, not nightly).
//
// The script pre-fetches the crate into CARGO_HOME's registry if needed, then
// removes exactly the single `#[cfg(not(target_arch = "wasm32"))]` line on
// `Screen::chain` in nsh-testing 0.9.0. It fails closed: the source must match
// the exact 0.9.0 sha256 and expected function block, and the patched bytes
// must match the expected patched sha256.
import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";

const CRATE = "nsh-testing";
const VERSION = "0.9.0";
const UPSTREAM_ISSUE = "https://github.com/longbridge/nsh/issues/5348";
const UPSTREAM_FIX = "https://github.com/longbridge/nsh/pull/5115";

const ORIGINAL_SHA256 = "4f231039d19be55924b4c342980500f2deb3f316a250dea52ec158b624354657";
const PATCHED_SHA256 = "63ec3d7769df25d9571f2cf65f953f7ae876b4139f50f2ed3e52ed95c68a2466";

const DOC = "    /// `id` and the views around it, innermost first: what a finger on it\n    /// lands on.\n";
const CFG = '    #[cfg(not(target_arch = "wasm32"))]\n';
const SIGNATURE = "    pub(crate) fn chain(&self, id: NodeId) -> Vec<NodeId> {\n";
const NEEDLE = DOC + CFG + SIGNATURE;
const REPLACEMENT = DOC + SIGNATURE;

function sha256(text) {
  return createHash("sha256").update(text).digest("hex");
}

function cargoHome() {
  const fromEnv = process.env.CARGO_HOME;
  return fromEnv && fromEnv.length > 0 ? path.resolve(fromEnv) : path.join(os.homedir(), ".cargo");
}

function registryScreenFiles(home) {
  const srcRoot = path.join(home, "registry", "src");
  if (!existsSync(srcRoot)) return [];
  const found = [];
  for (const entry of readdirSync(srcRoot, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const crateDir = path.join(srcRoot, entry.name, `${CRATE}-${VERSION}`);
    const file = path.join(crateDir, "src", "screen.rs");
    if (existsSync(file)) found.push({ crateDir, file });
  }
  return found.sort((a, b) => a.file.localeCompare(b.file));
}

function prefetch(home) {
  const tmp = mkdtempSync(path.join(os.tmpdir(), "nsh-testing-wasm-prefetch-"));
  try {
    writeFileSync(
      path.join(tmp, "Cargo.toml"),
      [
        "[package]",
        'name = "nsh-testing-wasm-prefetch"',
        'version = "0.0.0"',
        'edition = "2021"',
        "publish = false",
        "",
        "[lib]",
        'path = "lib.rs"',
        "",
        "[dependencies]",
        `${CRATE} = "=${VERSION}"`,
        "",
      ].join("\n"),
    );
    writeFileSync(path.join(tmp, "lib.rs"), "// Prefetch only; never compiled.\n");
    const cargo = process.env.CARGO || "cargo";
    const result = spawnSync(
      cargo,
      [
        "fetch",
        "--manifest-path",
        path.join(tmp, "Cargo.toml"),
        "--target",
        "wasm32-unknown-unknown",
      ],
      {
        env: { ...process.env, CARGO_HOME: home },
        stdio: "inherit",
      },
    );
    if (result.error) {
      throw new Error(`could not run ${cargo}: ${result.error.message}`);
    }
    if (result.status !== 0) {
      throw new Error(`${cargo} fetch exited with ${result.status ?? `signal ${result.signal}`}`);
    }
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
}

function patchOne({ crateDir, file }) {
  if (!existsSync(path.join(crateDir, ".cargo-ok"))) {
    throw new Error(
      `${crateDir} has no .cargo-ok; refusing to patch an incomplete registry extraction`,
    );
  }
  const text = readFileSync(file, "utf8");
  const hash = sha256(text);
  if (hash === PATCHED_SHA256) {
    console.log(`[${CRATE} ${VERSION}] already patched: ${file}`);
    return false;
  }
  if (hash !== ORIGINAL_SHA256) {
    throw new Error(
      `unexpected ${CRATE} ${VERSION} screen.rs sha256 ${hash} at ${file}; ` +
        `expected ${ORIGINAL_SHA256} (or patched ${PATCHED_SHA256}); refusing to patch`,
    );
  }
  const guardCount = text.split(NEEDLE).length - 1;
  if (guardCount !== 1) {
    throw new Error(
      `expected exactly one Screen::chain cfg guard in ${file}, found ${guardCount}; refusing to patch`,
    );
  }
  const signatureCount = text.split(SIGNATURE).length - 1;
  if (signatureCount !== 1) {
    throw new Error(
      `expected exactly one Screen::chain definition in ${file}, found ${signatureCount}; refusing to patch`,
    );
  }
  if (!text.includes("            .chain(target)\n")) {
    throw new Error(`expected .chain(target) caller missing from ${file}; refusing to patch`);
  }
  const patched = text.replace(NEEDLE, REPLACEMENT);
  if (sha256(patched) !== PATCHED_SHA256) {
    throw new Error(`patched ${file} did not produce the expected sha256; refusing to write`);
  }
  writeFileSync(file, patched, "utf8");
  if (sha256(readFileSync(file, "utf8")) !== PATCHED_SHA256) {
    throw new Error(`verification after patching ${file} failed`);
  }
  console.log(`[${CRATE} ${VERSION}] removed cfg(not(target_arch = "wasm32")) from Screen::chain in ${file}`);
  console.log(`  workaround for ${UPSTREAM_ISSUE} (fixed by ${UPSTREAM_FIX}); remove when nsh CLI ships ${CRATE} >= 0.10.0`);
  return true;
}

function main() {
  const home = cargoHome();
  let sources = registryScreenFiles(home);
  if (sources.length === 0) {
    console.log(
      `[${CRATE} ${VERSION}] no crate source under ${path.join(home, "registry", "src")}; prefetching (${UPSTREAM_ISSUE})`,
    );
    prefetch(home);
    sources = registryScreenFiles(home);
  }
  if (sources.length === 0) {
    throw new Error(
      `expected ${CRATE}-${VERSION}/src/screen.rs under ${path.join(home, "registry", "src")} after prefetch; refusing to continue`,
    );
  }
  let changed = 0;
  for (const source of sources) {
    if (patchOne(source)) changed += 1;
  }
  console.log(
    `[${CRATE} ${VERSION}] wasm32 workaround ready: ${changed} patched, ${sources.length} source tree${sources.length === 1 ? "" : "s"} checked`,
  );
}

try {
  main();
} catch (error) {
  console.error(`[${CRATE} ${VERSION}] ${error instanceof Error ? error.message : String(error)}`);
  process.exit(1);
}
