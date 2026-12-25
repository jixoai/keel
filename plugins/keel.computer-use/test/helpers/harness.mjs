// Test harness: runs the sidecar as a real child process and speaks the
// gateway's stdio line-JSON-RPC protocol to it. No dependencies.

import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
export const TEST_DIR = path.resolve(HERE, "..");
export const PLUGIN_DIR = path.resolve(HERE, "..", "..");
export const SIDECAR = path.join(PLUGIN_DIR, "sidecar.mjs");
export const FIXTURES = path.join(TEST_DIR, "fixtures");
export const FAKE_CU = path.join(FIXTURES, "fake-cu.mjs");

// Somewhere outside the package: the tests must not create files in the repo.
export function tempDir(prefix = "keel-cu-test-") {
  return fs.mkdtempSync(path.join(os.tmpdir(), prefix));
}

// startSidecar launches the sidecar with an explicit environment. `env` is the
// complete sidecar environment (PATH is added), so a test can prove that an
// unrelated variable never reaches the CU child.
export function startSidecar({ env = {}, cwd = PLUGIN_DIR } = {}) {
  const child = spawn(process.execPath, [SIDECAR], {
    cwd,
    stdio: ["pipe", "pipe", "pipe"],
    env: { PATH: process.env.PATH, ...env },
  });
  const frames = [];
  const stderrLines = [];
  const waiters = new Map();

  let buffer = "";
  child.stdout.setEncoding("utf8");
  child.stdout.on("data", (chunk) => {
    buffer += chunk;
    let newline = buffer.indexOf("\n");
    while (newline >= 0) {
      const line = buffer.slice(0, newline).trim();
      buffer = buffer.slice(newline + 1);
      if (line) {
        const message = JSON.parse(line);
        frames.push(message);
        const waiter = waiters.get(String(message.id));
        if (waiter) {
          waiters.delete(String(message.id));
          waiter.resolve(message);
        }
      }
      newline = buffer.indexOf("\n");
    }
  });

  child.stderr.setEncoding("utf8");
  child.stderr.on("data", (chunk) => {
    for (const line of chunk.split("\n")) if (line.trim()) stderrLines.push(line.trim());
  });

  const exited = new Promise((resolve) => child.on("exit", (code, signal) => resolve({ code, signal })));

  function request(method, params, id) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`no reply for ${method} within 30s; stderr: ${stderrLines.join(" | ")}`)), 30_000);
      waiters.set(String(id), {
        resolve: (message) => {
          clearTimeout(timer);
          resolve(message);
        },
      });
      child.stdin.write(`${JSON.stringify({ jsonrpc: "2.0", id, method, ...(params === undefined ? {} : { params }) })}\n`);
    });
  }

  function notify(method, params) {
    child.stdin.write(`${JSON.stringify({ jsonrpc: "2.0", method, ...(params === undefined ? {} : { params }) })}\n`);
  }

  function closeStdin() {
    child.stdin.end();
    return exited;
  }

  return { child, request, notify, closeStdin, frames, stderrLines, exited };
}
