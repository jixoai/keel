// Shared helpers for the keel.memory sidecar suite: a process harness that
// speaks the stdio line JSON-RPC protocol exactly like the gateway does (one
// JSON frame per line, stdout only) and a few small assertions on the frames.
//
// The suite is deliberately host-free: every test spawns the real sidecar as a
// child process with its own temporary KEEL_MEMORY_DIR, so restarts, kills and
// concurrent processes are exercised against the real filesystem, not a mock.

import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
export const SIDECAR = path.join(HERE, "..", "sidecar.mjs");

// tempDir returns a fresh directory that the caller must remove.
export function tempDir(prefix = "keel-memory-test-") {
  return fs.mkdtempSync(path.join(os.tmpdir(), prefix));
}

// removeDir tolerates a missing directory (a test may have cleaned it).
export function removeDir(dir) {
  try {
    fs.rmSync(dir, { recursive: true, force: true });
  } catch {
    // best effort: a leftover temp dir must not fail the suite
  }
}

// Sidecar is one spawned sidecar process speaking line JSON-RPC.
//
// `dir` is the KEEL_MEMORY_DIR value; pass null to leave it unset (the data-dir
// resolution tests do that). `options.cwd` sets the child's working directory,
// which is what the final fallback (<cwd>/.data) resolves against.
export class Sidecar {
  constructor(dir, env = {}, options = {}) {
    this.dir = dir;
    this.env = env;
    this.frames = [];
    this.stderr = "";
    this.waiters = new Map();
    this.exited = false;
    this.exitCode = null;
    this.child = spawn(process.execPath, [SIDECAR], {
      cwd: options.cwd,
      env: {
        PATH: process.env.PATH ?? "/usr/bin:/bin",
        HOME: process.env.HOME ?? "/tmp",
        ...(dir === null ? {} : { KEEL_MEMORY_DIR: dir }),
        ...env,
      },
      stdio: ["pipe", "pipe", "pipe"],
    });
    this.buffer = "";
    this.child.stdout.setEncoding("utf8");
    this.child.stdout.on("data", (chunk) => this.onStdout(chunk));
    this.child.stderr.setEncoding("utf8");
    this.child.stderr.on("data", (chunk) => {
      this.stderr += chunk;
    });
    this.child.on("exit", (code) => {
      this.exited = true;
      this.exitCode = code;
      for (const waiter of this.waiters.values()) waiter.reject(new Error(`sidecar exited (${code}) before answering`));
      this.waiters.clear();
    });
  }

  onStdout(chunk) {
    this.buffer += chunk;
    let newline = this.buffer.indexOf("\n");
    while (newline >= 0) {
      const line = this.buffer.slice(0, newline);
      this.buffer = this.buffer.slice(newline + 1);
      newline = this.buffer.indexOf("\n");
      if (!line.trim()) continue;
      let frame;
      try {
        frame = JSON.parse(line);
      } catch {
        throw new Error(`sidecar wrote a non-JSON frame on stdout: ${line}`);
      }
      const key = frame.id;
      const waiter = this.waiters.get(key);
      if (waiter) {
        this.waiters.delete(key);
        waiter.resolve(frame);
      } else {
        this.frames.push(frame);
      }
    }
  }

  send(message) {
    this.child.stdin.write(`${JSON.stringify(message)}\n`);
  }

  request(id, method, params) {
    return new Promise((resolve, reject) => {
      this.waiters.set(id, { resolve, reject });
      this.send({ jsonrpc: "2.0", id, method, ...(params === undefined ? {} : { params }) });
    });
  }

  notify(method, params) {
    this.send({ jsonrpc: "2.0", method, ...(params === undefined ? {} : { params }) });
  }

  async initialize(id = 1, protocolVersion = "2026-11-29") {
    const frame = await this.request(id, "initialize", {
      protocolVersion,
      clientInfo: { name: "keel-memory-tests", version: "1.0.0" },
      acceptProviders: ["tool_provider"],
    });
    return frame.result;
  }

  async call(id, name, args) {
    const frame = await this.request(id, "tools/call", { name, arguments: args });
    return frame.result;
  }

  // memory is a convenience: it asserts the call is a tool result (never a
  // protocol error) and returns structuredContent plus isError.
  async memory(id, args) {
    const result = await this.call(id, "memory", args);
    return { result, structured: result.structuredContent, isError: result.isError === true };
  }

  async recall(id, args) {
    const result = await this.call(id, "recall", args);
    return { result, structured: result.structuredContent, isError: result.isError === true };
  }

  closeViaProtocol() {
    this.notify("close");
  }

  waitExit(timeoutMs = 5000) {
    if (this.exited) return Promise.resolve(this.exitCode);
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("sidecar did not exit in time")), timeoutMs);
      this.child.on("exit", (code) => {
        clearTimeout(timer);
        resolve(code);
      });
    });
  }

  async endStdin() {
    this.child.stdin.end();
  }

  async stop() {
    this.child.stdin.end();
    if (!this.exited) {
      await this.waitExit(5000).catch(() => {
        this.child.kill("SIGKILL");
      });
    }
  }
}

// runOnce runs one sidecar to completion from a fixed stdin script and returns
// its parsed frames. Used by the protocol tests (EOF, close, malformed input).
export async function runOnce(lines, env = {}, timeoutMs = 10000) {
  const dir = env.KEEL_MEMORY_DIR ?? tempDir();
  const sidecar = new Sidecar(dir, env);
  for (const line of lines) sidecar.child.stdin.write(typeof line === "string" ? line : `${JSON.stringify(line)}\n`);
  sidecar.child.stdin.end();
  const code = await sidecar.waitExit(timeoutMs);
  return { code, frames: sidecar.frames, stderr: sidecar.stderr, dir };
}

// journalLines returns the non-empty lines of a journal.
export function journalLines(dir, target = "memory") {
  const file = path.join(dir, `${target}.ndjson`);
  if (!fs.existsSync(file)) return [];
  return fs.readFileSync(file, "utf8").split("\n").filter((line) => line.trim());
}

export function journalBytes(dir, target = "memory") {
  const file = path.join(dir, `${target}.ndjson`);
  return fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "";
}
