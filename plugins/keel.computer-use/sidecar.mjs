#!/usr/bin/env node
// keel.computer-use sidecar: drives the local computer-use execution core.
//
// Wire protocol: the Keel external-provider gateway (internal/gateway), stdio
// newline-delimited JSON-RPC 2.0. One JSON frame per line on stdin/stdout;
// diagnostics go to stderr only, so the protocol stream stays clean.
//
// Methods:
//   initialize   -> protocol 2026-11-07, provider tool_provider, capabilities.tools
//   tools/list   -> computer_use + computer_capabilities + computer_status + computer_grant
//   tools/call   -> run one CU command through `<CU CLI> exec -`
//   ping         -> liveness probe (the gateway does not send it; manual/ops only)
//   close        -> notification; kill the in-flight CU process groups, then
//                   exit 0. The host's shutdown ladder (stdin EOF -> SIGTERM
//                   group -> SIGKILL group) is the backstop, never the relied-on
//                   path: a detached CU child outlives the sidecar otherwise.
//   notifications/cancelled -> kills the matching in-flight CU child
//
// Boundary: this sidecar is a transport. It writes ONE command object as ONE
// JSON document to the CU CLI's stdin (never shell-spliced), waits for the
// process, and returns the complete stdout JSON (the CU `ActionReply`) verbatim.
// It does NOT re-derive `ok`, `verified`, `effect`, `escalation`, `retryable`
// or error codes: those are the execution core's judgement. The only envelopes
// this file synthesizes are bridge failures (spawn/timeout/limit/parse/exit),
// and they carry `source: "keel.computer-use-bridge"` so they can never be
// mistaken for a CU core verdict.
//
// Runtime: Node >= 20. Plain ESM, no dependencies.

import process from "node:process";
import { spawn } from "node:child_process";
import { StringDecoder } from "node:string_decoder";

const PROTOCOL_VERSION = "2026-11-07";
const SERVER_NAME = "keel-computer-use-sidecar";
const SERVER_VERSION = "1.0.0";

const PLUGIN_ID = process.env.KEEL_PLUGIN_ID || "keel.computer-use";

const DEFAULT_TIMEOUT_MS = 60_000;
const MAX_TIMEOUT_MS = 300_000;
const MIN_TIMEOUT_MS = 1;
const DEFAULT_MAX_OUTPUT_BYTES = 2 * 1024 * 1024;
//: The stderr ring buffer keeps the last 4 KiB internally (a longer tail is
//: occasionally useful while debugging a wedged CLI); only a 1 KiB, scrubbed
//: slice ever reaches `detail.stderr`, because that detail is model-visible.
const STDERR_TAIL_BYTES = 4_096;
const STDERR_DETAIL_BYTES = 1_024;
//: The executable tried when KEEL_CU_BIN is unset. It is the reference
//: implementation, not a dependency of this package: the first launch failure
//: says so explicitly.
const DEFAULT_CU_BIN = "fde2e-cu";
const EOF_DRAIN_MS = 30_000;
const MAX_PENDING_CANCELS = 256;
const TEXT_BUDGET_CHARS = 8_000;
const TEXT_INLINE_STRING_CHARS = 1_200;
const TEXT_MAX_ARRAY_ITEMS = 50;

//: Process basics a CU CLI needs to run (interpreter lookup, locale, temp
//: files). Deliberately NOT the host environment: no database URL, no model
//: key, no tunnel token. Additional names are opt-in via KEEL_CU_ENV_ALLOW.
const CHILD_ENV_BASICS = ["PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "USER", "LOGNAME", "SHELL", "XDG_STATE_HOME", "XDG_CONFIG_HOME"];
//: The shared Desk ↔ Keel CU contract's own adapter configuration (contract
//: §11.1). These carry an endpoint, a token *file path* (the file content is the
//: raw Bearer secret) and task identity — never the token value — so they belong
//: to the CU boundary rather than the host-secret allowlist. A host that injects
//: them must also declare them in the manifest entry.env, which Keel's sidecar
//: loader enforces. DESK_CU_TOKEN (the direct, test-only token) is deliberately
//: NOT here: Keel's host filters the sidecar environment by the manifest, so a
//: production deployment cannot forward it; only a directly launched sidecar
//: test can, by naming it in KEEL_CU_ENV_ALLOW for that process.
const CHILD_ENV_DESK_CU = ["DESK_CU_ENDPOINT", "DESK_CU_TOKEN_FILE", "DESK_CU_TASK_ID", "DESK_CU_REQUEST_TIMEOUT_MS"];
const ENV_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/;

//: CU replies carry their own `protocol`; a bridge-synthesized failure has no
//: CU reply to copy, so it uses the same adapter id and marks itself with
//: `source` instead of inventing a new protocol identity.
const ADAPTER_PROTOCOL = "computer-adapter/0.1";
const BRIDGE_SOURCE = "keel.computer-use-bridge";

const log = (...args) => console.error(`[${PLUGIN_ID}]`, ...args);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// --- configuration ---------------------------------------------------------

function intEnv(name, fallback) {
  const raw = process.env[name];
  if (!raw || !raw.trim()) return fallback;
  const value = Number.parseInt(raw, 10);
  return Number.isFinite(value) && value > 0 ? value : fallback;
}

function listEnv(name) {
  const raw = process.env[name];
  if (raw === undefined) return [];
  return raw
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
}

function parseArgvEnv(raw) {
  if (raw === undefined || raw.trim() === "") return [];
  let value;
  try {
    value = JSON.parse(raw);
  } catch (error) {
    throw new Error(`KEEL_CU_ARGS must be a JSON array of strings: ${error.message}`);
  }
  if (!Array.isArray(value) || value.some((item) => typeof item !== "string")) {
    throw new Error("KEEL_CU_ARGS must be a JSON array of strings");
  }
  return value;
}

// configuredBin separates "the operator named a CLI" from "the reference
// default was used": only the latter gets the install hint on a launch failure.
function configuredBin() {
  const raw = (process.env.KEEL_CU_BIN || "").trim();
  return { bin: raw || DEFAULT_CU_BIN, binConfigured: raw !== "" };
}

function loadConfig() {
  const extraEnv = listEnv("KEEL_CU_ENV_ALLOW");
  for (const name of extraEnv) {
    if (!ENV_NAME_PATTERN.test(name)) throw new Error(`KEEL_CU_ENV_ALLOW contains an invalid variable name: ${name}`);
  }
  const launch = configuredBin();
  return {
    bin: launch.bin,
    binConfigured: launch.binConfigured,
    args: parseArgvEnv(process.env.KEEL_CU_ARGS),
    defaultTimeoutMs: Math.min(intEnv("KEEL_CU_TIMEOUT_MS", DEFAULT_TIMEOUT_MS), MAX_TIMEOUT_MS),
    maxOutputBytes: intEnv("KEEL_CU_MAX_OUTPUT_BYTES", DEFAULT_MAX_OUTPUT_BYTES),
    extraEnv,
  };
}

// A broken environment (bad KEEL_CU_ARGS, bad KEEL_CU_ENV_ALLOW) must not take
// the sidecar down: the protocol stays answerable and every CU call returns a
// structured spawn failure naming the configuration error.
let CONFIG = null;
let CONFIG_ERROR = null;
try {
  CONFIG = loadConfig();
} catch (error) {
  CONFIG_ERROR = error.message;
  const launch = configuredBin();
  CONFIG = {
    bin: launch.bin,
    binConfigured: launch.binConfigured,
    args: [],
    defaultTimeoutMs: DEFAULT_TIMEOUT_MS,
    maxOutputBytes: DEFAULT_MAX_OUTPUT_BYTES,
    extraEnv: [],
  };
  log(`configuration error: ${CONFIG_ERROR}`);
}

function childEnvironment() {
  const env = {};
  for (const name of [...CHILD_ENV_BASICS, ...CHILD_ENV_DESK_CU, ...CONFIG.extraEnv]) {
    const value = process.env[name];
    if (typeof value === "string" && value !== "") env[name] = value;
  }
  // A GUI-launched host may carry a minimal PATH; the CLI still needs one to
  // find its interpreter, so give the platform default rather than nothing.
  if (!env.PATH) env.PATH = process.platform === "win32" ? "" : "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin";
  return env;
}

// --- child process plumbing -------------------------------------------------

const activeChildren = new Set();

function killTree(child) {
  if (!child || child.pid === undefined || child.exitCode !== null) return;
  if (process.platform === "win32") {
    try {
      const killer = spawn("taskkill", ["/pid", String(child.pid), "/T", "/F"], {
        stdio: "ignore",
        windowsHide: true,
        env: childEnvironment(),
      });
      killer.on("error", () => {
        try {
          child.kill("SIGKILL");
        } catch {
          /* already gone */
        }
      });
    } catch {
      try {
        child.kill("SIGKILL");
      } catch {
        /* already gone */
      }
    }
    return;
  }
  // POSIX: the child was spawned detached, so it leads its own process group;
  // the negative pid kills the whole tree (wrapper scripts included).
  try {
    process.kill(-child.pid, "SIGKILL");
  } catch {
    try {
      child.kill("SIGKILL");
    } catch {
      /* already gone */
    }
  }
}

for (const signal of ["SIGTERM", "SIGINT"]) {
  process.on(signal, () => {
    for (const child of activeChildren) killTree(child);
    process.exit(0);
  });
}

// --- receipt helpers --------------------------------------------------------

function randomId() {
  return `bridge-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

const FAILURE_DISPOSITIONS = {
  E_TIMEOUT: { delivery: "delivery_uncertain", retry: "unsafe" },
  E_BRIDGE_SPAWN: { delivery: "not_delivered", retry: "safe" },
  E_BRIDGE_OUTPUT_LIMIT: { delivery: "delivery_uncertain", retry: "unsafe" },
  E_BRIDGE_INVALID_OUTPUT: { delivery: "delivery_uncertain", retry: "unsafe" },
  E_BRIDGE_EXIT: { delivery: "delivery_uncertain", retry: "unsafe" },
  E_BRIDGE_CANCELED: { delivery: "delivery_uncertain", retry: "unsafe" },
  // The bridge's own last-resort handler: an exception the transport did not
  // classify. It says nothing about whether the core ran, so it is settled as
  // uncertain and never silently retried.
  E_BRIDGE_INTERNAL: { delivery: "delivery_uncertain", retry: "unsafe" },
  // Read-only probes: the CLI is missing, does not implement the read-only
  // command, or answered with something other than JSON. All three mean "no
  // local fact was obtained" — never a guess.
  E_CU_CLI_UNAVAILABLE: { delivery: "not_delivered", retry: "safe" },
  E_CU_CLI_UNSUPPORTED: { delivery: "not_delivered", retry: "safe" },
  E_CU_CLI_REFUSED: { delivery: "not_delivered", retry: "safe" },
  E_CU_CLI_OUTPUT: { delivery: "not_delivered", retry: "safe" },
};

// bridgeFailure synthesizes a structured receipt shaped like the CU
// ActionReply so a consumer has one failure parser. `source` marks it as the
// bridge's own verdict, never the execution core's.
function bridgeFailure(code, message, detail = {}) {
  const disposition = FAILURE_DISPOSITIONS[code] || { delivery: "not_delivered", retry: "safe" };
  return {
    id: randomId(),
    protocol: ADAPTER_PROTOCOL,
    ok: false,
    action: "",
    message,
    code,
    retryable: false,
    disposition: { ...disposition },
    detail: { ...detail, bridge: { plugin: PLUGIN_ID, version: SERVER_VERSION } },
    source: BRIDGE_SOURCE,
  };
}

function stripAnsi(text) {
  // eslint-disable-next-line no-control-regex
  return text.replace(/\u001b\[[0-9;?]*[ -/]*[@-~]/g, "").replace(/\u001b\][^\u0007]*\u0007/g, "");
}

function isReceipt(value) {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value) && typeof value.ok === "boolean";
}

// parseStdout tolerates what a CU CLI can legitimately produce: multi-line,
// indented JSON (never wrapped inside a string), and a launcher or shell
// profile may add a banner line. A single object is
// extracted from the first `{` to the last `}`, so an unrelated preamble does
// not turn a good receipt into a bridge failure.
function parseStdout(stdout) {
  const text = stripAnsi(stdout).trim();
  if (!text) return { ok: false, reason: "stdout was empty" };
  try {
    return { ok: true, value: JSON.parse(text) };
  } catch {
    /* fall through to the outermost-object fallback */
  }
  const start = text.indexOf("{");
  const end = text.lastIndexOf("}");
  if (start >= 0 && end > start) {
    try {
      return { ok: true, value: JSON.parse(text.slice(start, end + 1)) };
    } catch {
      /* still not JSON */
    }
  }
  return { ok: false, reason: "stdout is not a JSON document" };
}

function truncateTail(text, max = STDERR_TAIL_BYTES) {
  const clean = stripAnsi(String(text ?? ""));
  if (clean.length <= max) return clean;
  return `…${clean.slice(-(max - 1))}`;
}

// The stderr tail ends up in `detail.stderr`, which is returned to the model in
// `structuredContent`. Credentials a CLI prints in a diagnostic ("token=...",
// "Authorization: Bearer ...") must not be replayed to the model, so the
// obvious spellings are scrubbed and the exposed slice is capped at 1 KiB.
// This is a hygiene filter, not a guarantee: a CLI should not log secrets.
const SECRET_PATTERNS = [
  [
    /(\bauthorization\b\s*[:=]\s*)(?:bearer\s+)?(?:"[^"]*"|'[^']*'|[^\s,;]+)/gi,
    "$1[redacted]",
  ],
  [/(\bbearer\s+)[A-Za-z0-9._~+/=-]+/gi, "$1[redacted]"],
  [
    /(\b(?:access[_-]?token|refresh[_-]?token|id[_-]?token|api[_-]?key|apikey|token|password|passwd|secret|client[_-]?secret)\b\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;]+)/gi,
    "$1[redacted]",
  ],
];

function redactSecrets(text) {
  let out = String(text ?? "");
  for (const [pattern, replacement] of SECRET_PATTERNS) out = out.replace(pattern, replacement);
  return out;
}

function stderrDetail(text) {
  return truncateTail(redactSecrets(text), STDERR_DETAIL_BYTES);
}

// --- one CU process ---------------------------------------------------------

// spawnCu starts one CU CLI process, settles exactly once, and never rejects:
// every failure is a value. Two callers share it because the transport is
// identical and only the answer's shape differs:
//
// - `expect: "receipt"` — `<CU CLI> exec -`; stdout must be a CU ActionReply
//   (an object with a boolean `ok`). Bridge failures use the E_BRIDGE_* codes.
// - `expect: "json"` — the read-only status/grant probes (`status --json`,
//   `grant <resource> --json`); stdout must be a JSON
//   document. Failures use E_CU_CLI_* codes, because "the local CLI could not
//   answer" is not the same fact as "the execution core refused a command".
//
// `opts.spawnCode` overrides only the launch-phase code (bad configuration,
// spawn error, unreadable stdin). `computer_capabilities` is the case in
// between: it is a read-only probe carried through `exec -` (so its answer
// stays an ActionReply and `expect` stays "receipt"), but a launch failure is
// still "the local CLI is unavailable", never "the execution core refused".
//
// `register` receives the cancellation hook right after the process is spawned.
// Resolves `{ reply }` / `{ value }` (the CLI's own answer, verbatim) or
// `{ failure }` (a bridge receipt).
function spawnCu(argv, stdinText, timeoutMs, register, opts) {
  const expect = opts?.expect === "json" ? "json" : "receipt";
  // What a consumer sees in `detail.argv`: the real attempted command line,
  // binary included (the exec tests freeze that shape).
  const attempted = [CONFIG.bin, ...argv];
  // Where a spawn failure lands. exec keeps the historical E_BRIDGE_SPAWN (its
  // consumers already branch on it); read-only probes say "CLI unavailable".
  // A caller-provided override wins (see opts.spawnCode above).
  const spawnCode = opts?.spawnCode || (expect === "receipt" ? "E_BRIDGE_SPAWN" : "E_CU_CLI_UNAVAILABLE");
  const parseCode = expect === "receipt" ? "E_BRIDGE_INVALID_OUTPUT" : "E_CU_CLI_OUTPUT";
  const exitCode = expect === "receipt" ? "E_BRIDGE_EXIT" : "E_CU_CLI_REFUSED";

  return new Promise((resolve) => {
    let settled = false;
    let child = null;
    let timer = null;
    let stdoutBytes = 0;
    let stderrTail = "";
    let phase = "running"; // running | timeout | limit | canceled
    const chunks = [];
    const decoder = new StringDecoder("utf8");

    const settle = (payload) => {
      if (settled) return;
      settled = true;
      if (timer) clearTimeout(timer);
      resolve(payload);
    };

    const fail = (code, message, detail) => settle({ failure: bridgeFailure(code, message, detail) });

    const stderrSnapshot = () => stderrDetail(stderrTail);

    // A first-run failure must explain where the attempted name came from. The
    // default is only a reference implementation, never something this package
    // installs.
    const launchHint = () =>
      CONFIG.binConfigured
        ? ""
        : ` — KEEL_CU_BIN is unset; ${DEFAULT_CU_BIN} is only the reference implementation, so install it or point KEEL_CU_BIN at a computer-adapter/0.1 CLI`;

    if (CONFIG_ERROR) {
      fail(spawnCode, `the sidecar's CU launch configuration is invalid: ${CONFIG_ERROR}${launchHint()}`, {
        bin: CONFIG.bin,
        configurationError: CONFIG_ERROR,
      });
      return;
    }

    try {
      child = spawn(CONFIG.bin, argv, {
        env: childEnvironment(),
        stdio: ["pipe", "pipe", "pipe"],
        detached: process.platform !== "win32",
        windowsHide: true,
      });
    } catch (error) {
      fail(spawnCode, `could not start the CU CLI (${CONFIG.bin}): ${error.message}${launchHint()}`, {
        bin: CONFIG.bin,
        argv: attempted,
        errno: error.code || null,
      });
      return;
    }

    activeChildren.add(child);

    const hooks = {
      cancel: () => {
        if (settled) return;
        phase = "canceled";
        killTree(child);
        fail("E_BRIDGE_CANCELED", "the request was canceled; the CU process group was killed", {
          timeoutMs,
          killed: true,
          stderr: stderrSnapshot(),
        });
      },
    };
    if (register) register(hooks);

    child.on("error", (error) => {
      activeChildren.delete(child);
      // ENOENT on the CLI path is a missing local install, not a transport
      // glitch; the read-only probes name that fact so the BFF can say
      // "CUA not installed here" instead of "the bridge broke".
      const code = expect === "json" && (error.code === "ENOENT" || error.code === "EACCES") ? "E_CU_CLI_UNAVAILABLE" : spawnCode;
      fail(code, `could not start the CU CLI (${CONFIG.bin}): ${error.message}${launchHint()}`, {
        bin: CONFIG.bin,
        argv: attempted,
        errno: error.code || null,
      });
    });

    child.on("close", (code, signal) => {
      activeChildren.delete(child);
      if (settled) return;
      const stdout = decoder.end() + Buffer.concat(chunks).toString("utf8");
      chunks.length = 0;
      if (phase === "timeout") {
        fail("E_TIMEOUT", `the CU CLI did not finish within ${timeoutMs}ms; the process group was killed`, {
          timeoutMs,
          exitCode: code,
          signal,
          killed: true,
          stderr: stderrSnapshot(),
        });
        return;
      }
      if (phase === "canceled") {
        fail("E_BRIDGE_CANCELED", "the request was canceled; the CU process group was killed", {
          exitCode: code,
          signal,
          killed: true,
          stderr: stderrSnapshot(),
        });
        return;
      }
      if (phase === "limit") {
        fail(
          "E_BRIDGE_OUTPUT_LIMIT",
          `the CU CLI wrote more than ${CONFIG.maxOutputBytes} bytes to stdout; the process group was killed and no receipt was read`,
          { maxOutputBytes: CONFIG.maxOutputBytes, stdoutBytes, killed: true, stderr: stderrSnapshot() },
        );
        return;
      }

      const parsed = parseStdout(stdout);
      // `detail.stdoutHead` is model-visible and capped at 512 characters.
      // Redaction can lengthen the text ("token=x" -> "token=[redacted]"), so
      // redact first and truncate second; slicing first would break the cap.
      const head = stripAnsi(stdout).trim();

      if (expect === "receipt") {
        if (parsed.ok && isReceipt(parsed.value)) {
          // The receipt is the execution core's own answer, returned as-is. The
          // exit code is deliberately NOT mapped onto `ok`: `<CU CLI> exec`
          // exits 1 for a structured ok:false receipt (and 2 for a structured
          // INVALID_ARGS receipt), and those receipts are authoritative.
          settle({ reply: parsed.value });
          return;
        }
        if (code !== 0) {
          fail(
            exitCode,
            `the CU CLI exited with code ${code}${signal ? ` (signal ${signal})` : ""} without printing a CU receipt`,
            {
              exitCode: code,
              signal,
              stderr: stderrSnapshot(),
              stdoutBytes,
              stdoutHead: redactSecrets(head).slice(0, 512),
              parseReason: parsed.ok ? "stdout JSON is not an ActionReply" : parsed.reason,
            },
          );
          return;
        }
        fail(
          parseCode,
          `the CU CLI exited cleanly but its stdout was not a CU receipt: ${parsed.ok ? "the JSON object has no boolean `ok` field, so it is not an ActionReply" : parsed.reason}`,
          {
            exitCode: code,
            signal,
            stderr: stderrSnapshot(),
            stdoutBytes,
            stdoutHead: redactSecrets(head).slice(0, 512),
            parseReason: parsed.ok ? "not an ActionReply" : parsed.reason,
          },
        );
        return;
      }

      // Read-only probe: any JSON object is the answer. A CLI that does not
      // know the subcommand prints a structured INVALID_ARGS receipt (exit 2)
      // — that is "unsupported here", never "no data", so it is named as such.
      if (parsed.ok && parsed.value !== null && typeof parsed.value === "object" && !Array.isArray(parsed.value)) {
        const refused = parsed.value.ok === false;
        if (refused) {
          const refusalCode = typeof parsed.value.code === "string" ? parsed.value.code : "";
          const unsupported = refusalCode === "INVALID_ARGS" || refusalCode === "E_UNKNOWN_COMMAND";
          fail(
            unsupported ? "E_CU_CLI_UNSUPPORTED" : "E_CU_CLI_REFUSED",
            `the CU CLI ${argv.slice(CONFIG.args.length).join(" ")} ${unsupported ? "is not implemented by this CLI build" : "refused the read-only request"}: ${String(parsed.value.message ?? refusalCode)}`,
            {
              argv: attempted,
              exitCode: code,
              signal,
              cliCode: refusalCode || null,
              stderr: stderrSnapshot(),
              stdoutBytes,
            },
          );
          return;
        }
        if (code !== 0) {
          fail(
            exitCode,
            `the CU CLI ${argv.slice(CONFIG.args.length).join(" ")} exited with code ${code}${signal ? ` (signal ${signal})` : ""} but printed a JSON object; treating it as unreliable`,
            { argv: attempted, exitCode: code, signal, stderr: stderrSnapshot(), stdoutBytes, stdoutHead: redactSecrets(head).slice(0, 512) },
          );
          return;
        }
        settle({ value: parsed.value });
        return;
      }
      fail(
        parseCode,
        `the CU CLI ${argv.slice(CONFIG.args.length).join(" ")} did not print a JSON document (exit ${code}${signal ? `, signal ${signal}` : ""}): ${parsed.ok ? "top-level JSON is not an object" : parsed.reason}`,
        {
          argv: attempted,
          exitCode: code,
          signal,
          stderr: stderrSnapshot(),
          stdoutBytes,
          stdoutHead: redactSecrets(head).slice(0, 512),
          parseReason: parsed.ok ? "not a JSON object" : parsed.reason,
        },
      );
    });

    child.stdout.on("data", (chunk) => {
      if (settled) return;
      stdoutBytes += chunk.length;
      if (stdoutBytes > CONFIG.maxOutputBytes) {
        phase = "limit";
        killTree(child);
        fail(
          "E_BRIDGE_OUTPUT_LIMIT",
          `the CU CLI wrote more than ${CONFIG.maxOutputBytes} bytes to stdout; the process group was killed and no receipt was read`,
          { maxOutputBytes: CONFIG.maxOutputBytes, stdoutBytes, killed: true, stderr: stderrSnapshot() },
        );
        return;
      }
      chunks.push(chunk);
    });

    child.stdout.on("error", (error) => {
      // A broken stdout pipe is a transport failure, not a CU verdict.
      log(`stdout read failed: ${error.code || error.message}`);
    });

    child.stderr.on("data", (chunk) => {
      stderrTail = (stderrTail + chunk).slice(-STDERR_TAIL_BYTES * 2);
    });

    child.stderr.on("error", () => {
      // Diagnostics are best-effort; losing them must not fail the call.
    });

    child.stdin.on("error", (error) => {
      // EPIPE means the CLI exited before reading its payload; the close
      // handler still reports the real failure.
      log(`stdin write failed: ${error.code || error.message}`);
    });
    try {
      // Read-only probes never send a payload; `end()` closes the pipe so the
      // CLI cannot wait on a stdin that nobody will write.
      child.stdin.end(stdinText === null ? undefined : `${JSON.stringify(stdinText)}\n`);
    } catch (error) {
      fail(spawnCode, `could not write the command to ${CONFIG.bin}: ${error.message}${launchHint()}`, {
        bin: CONFIG.bin,
        argv: attempted,
        errno: error.code || null,
      });
      return;
    }

    timer = setTimeout(() => {
      if (settled) return;
      phase = "timeout";
      killTree(child);
      // Do not wait for the kill to be observed: a wedged child must not hold
      // the request hostage. A late `close` is ignored (settled already set).
      fail("E_TIMEOUT", `the CU CLI did not finish within ${timeoutMs}ms; the process group was killed`, {
        timeoutMs,
        killed: true,
        stderr: stderrSnapshot(),
      });
    }, timeoutMs);
    // Deliberately referenced: while a CU process is in flight the sidecar has
    // real work left, so the process must stay alive until the deadline fires.
  });
}

// execCu writes one command object to the CLI's stdin.
function execCu(command, timeoutMs, register, opts) {
  return spawnCu([...CONFIG.args, "exec", "-"], command, timeoutMs, register, opts);
}

// readCu runs one read-only CLI subcommand. `sub` is the closed set of shapes
// this sidecar knows how to ask for; nothing else is forwarded, so a model
// cannot turn this into an arbitrary CU CLI invocation.
function readCu(argvTail, timeoutMs, register) {
  return spawnCu([...CONFIG.args, ...argvTail], null, timeoutMs, register, { expect: "json" });
}

// --- tool surface -----------------------------------------------------------
//
// Deliberately no capability-shape helper here: `computer_capabilities` returns
// the core's ActionReply verbatim, and carrier precedence (`detail.mux` >
// `meta.capabilities` > absence) belongs to the consumer. A local copy in this
// sidecar would be dead weight and could drift from the consumer's
// null-on-absence rule.

const TOOLS = [
  {
    name: "computer_use",
    title: "Computer use",
    description:
      "Send ONE command object to the local computer-use execution core (the configured CU CLI, `exec -`). The object's `name` selects a command from the core's closed set (for the reference `computer-adapter/0.1` core: observe.* / act.ax.* / act.vision.* / meta.* / batch_run / intent_run, plus that core's own extension namespace); every other field is passed through verbatim and is never re-typed, re-validated or re-mapped here. For the Desk adapter the host fills a stable `task_id` (task + application/segment) and, for each logical act, a stable `idempotency_key` when the deployment provides identity; reuse the same pair when retrying the same logical action. Do not add these fields for a legacy core: the host strips them before dispatch. This transport never invents either field, and a core that requires it fails closed when it is missing. The reply is the core's own ActionReply JSON, unchanged: `ok:true` only means the command was accepted, so judge the real outcome by `verified`, `effect`, `escalation` and `disposition`; `ok:false` is returned as a tool error with the envelope intact. Screenshots stay on disk — the receipt carries the path, never the image bytes.",
    inputSchema: {
      type: "object",
      properties: {
        command: {
          type: "object",
          description:
            "The CU command object, written as one JSON document to the CLI's stdin. Its shape belongs to the CU execution core (`computer-adapter/0.1`); this sidecar neither copies nor enforces that parameter schema.",
          additionalProperties: true,
        },
        timeoutMs: {
          type: "integer",
          minimum: MIN_TIMEOUT_MS,
          maximum: MAX_TIMEOUT_MS,
          description: `Wall-clock budget for this one CU process (default ${CONFIG.defaultTimeoutMs}ms, hard ceiling ${MAX_TIMEOUT_MS}ms; higher values are clamped). On expiry the process group is killed and the call returns E_TIMEOUT.`,
        },
      },
      required: ["command"],
      additionalProperties: false,
    },
  },
  {
    name: "computer_capabilities",
    title: "Computer capabilities",
    description:
      "Ask the local computer-use execution core for its capability matrix by running the read-only `meta.capabilities` command (no TCC prompts, no side effects). Returns the core's ActionReply unchanged. A missing or unlaunchable CLI is reported as `E_CU_CLI_UNAVAILABLE` (a read-only-probe fact), not as the core refusing a command. The authoritative app-scope mark, when the core carries one, lives at `detail.mux.app_scope` (the `serve` bridge adds it); `meta.capabilities.app_scope` is the historical carrier. Neither present means no mark was carried — do not read that as 'scope unsupported'.",
    inputSchema: {
      type: "object",
      properties: {},
      additionalProperties: false,
    },
  },
  {
    name: "computer_status",
    title: "Computer status",
    description:
      "Read the local computer-use execution core's status by running the read-only `status --json` command on the configured CU CLI: binding state (bound/unbound, profile id, endpoint), TCC authorization state, the machine-wide stop flag and the version pair (`version.package` + `version.protocol`, the adapter's version probe). Zero side effects and zero TCC prompts. This is the only source of truth for 'is the local CUA ready' — it never starts a listener, never connects to a remote executor and never resumes a stop. A CLI that is missing, does not implement `status`, or prints non-JSON answers with a structured failure (E_CU_CLI_UNAVAILABLE / E_CU_CLI_UNSUPPORTED / E_CU_CLI_REFUSED / E_CU_CLI_OUTPUT) instead of a guessed value.",
    inputSchema: {
      type: "object",
      properties: {},
      additionalProperties: false,
    },
  },
  {
    name: "computer_grant",
    title: "Computer grants",
    description:
      "Read the local execution core's grant facts by running one of the read-only `grant <resource> --json` commands on the configured CU CLI. `resource: \"show\"` returns the binding×scope overview (app_scope mirror + app-list-view fact + pending count), `\"requests\"` the permission-request ledger, `\"apps\"` the platform app catalogue (installed/running apps and windows). All three are reads: nothing is decided, approved, revoked or delivered here. A CLI that is missing or does not implement the resource answers a structured failure instead of an empty object.",
    inputSchema: {
      type: "object",
      properties: {
        resource: {
          type: "string",
          enum: ["show", "requests", "apps"],
          description:
            "Which read-only ledger to fetch. Closed set: show | requests | apps. Any other value is rejected with -32602 rather than forwarded to the CLI.",
        },
      },
      required: ["resource"],
      additionalProperties: false,
    },
  },
];

const TOOL_NAMES = new Set(TOOLS.map((tool) => tool.name));
const CAPABILITIES_COMMAND = Object.freeze({ name: "meta.capabilities" });

//: The only read-only CLI invocations this sidecar will ever run. A closed set
//: keeps `computer_grant` from becoming an arbitrary CU CLI escape hatch.
const GRANT_ARGV = Object.freeze({
  show: Object.freeze(["grant", "show", "--json"]),
  requests: Object.freeze(["grant", "requests", "--json"]),
  apps: Object.freeze(["grant", "apps", "--json"]),
});
const STATUS_ARGV = Object.freeze(["status", "--json"]);

function invalidArguments(message) {
  return Object.assign(new Error(message), { code: -32602 });
}

// prepareCall turns a tool call into an execution plan. Three kinds:
// - `exec`   : one CU command object through `<CU CLI> exec -` (receipt shape);
// - `status` : the read-only `status --json` probe (JSON shape);
// - `grant`  : a member of the closed `grant <resource> --json` set (JSON shape).
//
// `computer_capabilities` is an `exec` plan (its answer is an ActionReply) with
// `spawnCode: E_CU_CLI_UNAVAILABLE`: it is a read-only probe, so "the CLI is
// not installed here" is a probe fact even though the transport is `exec -`.
function prepareCall(toolName, args) {
  if (!args || typeof args !== "object" || Array.isArray(args)) throw invalidArguments("arguments must be an object");
  if (toolName === "computer_capabilities") {
    const extra = Object.keys(args);
    if (extra.length) throw invalidArguments(`computer_capabilities takes no arguments (got ${extra.join(", ")})`);
    return {
      kind: "exec",
      command: { ...CAPABILITIES_COMMAND },
      timeoutMs: CONFIG.defaultTimeoutMs,
      spawnCode: "E_CU_CLI_UNAVAILABLE",
    };
  }
  if (toolName === "computer_status") {
    const extra = Object.keys(args);
    if (extra.length) throw invalidArguments(`computer_status takes no arguments (got ${extra.join(", ")})`);
    return { kind: "status", argv: [...STATUS_ARGV], timeoutMs: CONFIG.defaultTimeoutMs };
  }
  if (toolName === "computer_grant") {
    const extra = Object.keys(args).filter((key) => key !== "resource");
    if (extra.length) throw invalidArguments(`unknown argument(s): ${extra.join(", ")}`);
    const resource = args.resource;
    if (typeof resource !== "string" || !Object.prototype.hasOwnProperty.call(GRANT_ARGV, resource)) {
      throw invalidArguments(`resource must be one of ${Object.keys(GRANT_ARGV).join(", ")} (got ${JSON.stringify(resource)})`);
    }
    return { kind: "grant", resource, argv: [...GRANT_ARGV[resource]], timeoutMs: CONFIG.defaultTimeoutMs };
  }
  const extra = Object.keys(args).filter((key) => key !== "command" && key !== "timeoutMs");
  if (extra.length) throw invalidArguments(`unknown argument(s): ${extra.join(", ")}`);
  const command = args.command;
  if (!command || typeof command !== "object" || Array.isArray(command)) {
    throw invalidArguments("command is required and must be a single command object");
  }
  let timeoutMs = CONFIG.defaultTimeoutMs;
  if (args.timeoutMs !== undefined) {
    if (!Number.isInteger(args.timeoutMs) || args.timeoutMs < MIN_TIMEOUT_MS) {
      throw invalidArguments(`timeoutMs must be an integer of at least ${MIN_TIMEOUT_MS}`);
    }
    if (args.timeoutMs > MAX_TIMEOUT_MS) {
      log(`timeoutMs ${args.timeoutMs} exceeds the ${MAX_TIMEOUT_MS}ms ceiling; clamped`);
      timeoutMs = MAX_TIMEOUT_MS;
    } else {
      timeoutMs = args.timeoutMs;
    }
  }
  return { kind: "exec", command, timeoutMs };
}

// One CU execution core per machine: calls are serialized in-process so two
// model calls cannot race the core's machine-level write lock or interleave
// their stdin payloads.
let cuChain = Promise.resolve();

function enqueue(task) {
  const next = cuChain.then(task, task);
  cuChain = next.then(
    () => undefined,
    () => undefined,
  );
  return next;
}

const inflight = new Map(); // request key -> { cancel() }
const cancelledWhileQueued = new Set(); // bound: MAX_PENDING_CANCELS

function requestKey(id) {
  return typeof id === "string" ? `s:${id}` : `n:${JSON.stringify(id)}`;
}

function rememberCancel(key) {
  if (cancelledWhileQueued.size >= MAX_PENDING_CANCELS) {
    const oldest = cancelledWhileQueued.values().next().value;
    cancelledWhileQueued.delete(oldest);
  }
  cancelledWhileQueued.add(key);
}

async function callTool(name, args, requestId) {
  const plan = prepareCall(name, args);
  const key = requestKey(requestId);
  return enqueue(async () => {
    if (cancelledWhileQueued.delete(key)) {
      return { reply: bridgeFailure("E_BRIDGE_CANCELED", "the request was canceled before it started", {}), isError: true };
    }
    const outcome = await (plan.kind === "exec"
      ? execCu(
          plan.command,
          plan.timeoutMs,
          (hooks) => {
            inflight.set(key, hooks);
          },
          plan.spawnCode ? { spawnCode: plan.spawnCode } : undefined,
        )
      : readCu(plan.argv, plan.timeoutMs, (hooks) => {
          inflight.set(key, hooks);
        }));
    inflight.delete(key);
    if (outcome.reply) return { reply: outcome.reply, isError: outcome.reply.ok !== true };
    if (outcome.value !== undefined) {
      // A read-only answer is the CLI's own JSON document, carried verbatim —
      // no envelope, no re-typing. It has no `ok` field, which is exactly why
      // the BFF can tell it apart from a bridge failure receipt (those always
      // carry `ok:false` plus `source`).
      return { reply: outcome.value, isError: false, readOnly: true };
    }
    return { reply: outcome.failure, isError: true };
  });
}

// renderable clones a receipt for the model-facing text. Long strings (a
// screenshot base64 payload a future CU revision might inline) are elided in
// the text only; `structuredContent` keeps the receipt byte-for-byte, and the
// receipt's own `capture.image.path` stays visible.
function renderable(value, depth = 0) {
  if (depth > 12) return "…<nested too deep; see structuredContent>";
  if (typeof value === "string") {
    return value.length <= TEXT_INLINE_STRING_CHARS
      ? value
      : `${value.slice(0, TEXT_INLINE_STRING_CHARS)}…<${value.length - TEXT_INLINE_STRING_CHARS} chars omitted; see structuredContent>`;
  }
  if (Array.isArray(value)) {
    const head = value.slice(0, TEXT_MAX_ARRAY_ITEMS).map((item) => renderable(item, depth + 1));
    if (value.length > TEXT_MAX_ARRAY_ITEMS) head.push(`…<${value.length - TEXT_MAX_ARRAY_ITEMS} more items; see structuredContent>`);
    return head;
  }
  if (value && typeof value === "object") {
    const out = {};
    for (const [key, item] of Object.entries(value)) out[key] = renderable(item, depth + 1);
    return out;
  }
  return value;
}

function renderText(reply) {
  const text = JSON.stringify(renderable(reply));
  return text.length <= TEXT_BUDGET_CHARS
    ? text
    : `${text.slice(0, TEXT_BUDGET_CHARS)}…<${text.length - TEXT_BUDGET_CHARS} chars omitted; the full envelope is in structuredContent>`;
}

// --- protocol loop ----------------------------------------------------------

let pending = 0;

function writeFrame(message) {
  if (!process.stdout.writable) return;
  process.stdout.write(`${JSON.stringify(message)}\n`);
}

function reply(id, result) {
  writeFrame({ jsonrpc: "2.0", id, result });
}

function replyError(id, code, message) {
  writeFrame({ jsonrpc: "2.0", id, error: { code, message } });
}

function initializeResult(params) {
  const requested = typeof params?.protocolVersion === "string" ? params.protocolVersion : "";
  if (requested && requested !== PROTOCOL_VERSION) {
    log(`initialize asked for protocol ${requested}; answering ${PROTOCOL_VERSION}`);
  }
  return {
    protocolVersion: PROTOCOL_VERSION,
    capabilities: { tools: { listChanged: false } },
    serverInfo: { name: SERVER_NAME, version: SERVER_VERSION },
    provider: { type: "tool_provider" },
    instructions:
      "computer_use forwards one command object to the local computer-use execution core and returns its ActionReply verbatim. The sidecar never decides whether an action succeeded: read `verified`, `effect`, `escalation` and `disposition` from the receipt. A machine-level stop, ownership denial, or TCC/permission failure arrives as the core's own ok:false code — do not retry a denied or stopped action.",
  };
}

async function routeRequest(message) {
  const { id, method, params } = message;
  if (method === "initialize") {
    reply(id, initializeResult(params));
    return;
  }
  if (method === "tools/list") {
    reply(id, { tools: TOOLS });
    return;
  }
  if (method === "ping") {
    reply(id, { pong: true, plugin: PLUGIN_ID, version: SERVER_VERSION, uptimeMs: Math.round(process.uptime() * 1000) });
    return;
  }
  if (method === "tools/call") {
    const call = params && typeof params === "object" ? params : {};
    if (typeof call.name !== "string" || !call.name) {
      replyError(id, -32602, "tools/call params.name is required");
      return;
    }
    if (!TOOL_NAMES.has(call.name)) {
      replyError(id, -32602, `no such tool: ${call.name}`);
      return;
    }
    let outcome;
    try {
      outcome = await callTool(call.name, call.arguments ?? {}, id);
    } catch (error) {
      if (error?.code === -32602) {
        replyError(id, -32602, error.message);
        return;
      }
      log("tool call failed:", error?.stack || String(error));
      const failure = bridgeFailure("E_BRIDGE_INTERNAL", `bridge internal error: ${error?.message || String(error)}`);
      reply(id, {
        content: [{ type: "text", text: `computer-use bridge failed: ${failure.message}` }],
        structuredContent: failure,
        isError: true,
      });
      return;
    }
    reply(id, {
      content: [{ type: "text", text: renderText(outcome.reply) }],
      structuredContent: outcome.reply,
      ...(outcome.isError ? { isError: true } : {}),
    });
    return;
  }
  replyError(id, -32601, `no such method: ${method}`);
}

function handleNotification(message) {
  if (message.method === "notifications/cancelled") {
    const key = requestKey(message.params?.requestId);
    const hooks = inflight.get(key);
    if (hooks) hooks.cancel();
    else rememberCancel(key);
    return;
  }
  if (message.method === "close") {
    // The host's close notice is a best-effort courtesy: exit promptly, but
    // never leave a detached CU process group behind. The host's ladder
    // (stdin EOF -> SIGTERM group -> SIGKILL group) is not this process's
    // parent, so an orphaned child would survive it on POSIX.
    for (const child of activeChildren) killTree(child);
    setTimeout(() => process.exit(0), 20).unref?.();
  }
}

function dispatch(line) {
  let message;
  try {
    message = JSON.parse(line);
  } catch (error) {
    log("discarding a non-JSON frame:", error.message);
    return;
  }
  if (!message || typeof message !== "object") return;
  if (message.id === undefined || message.id === null) {
    handleNotification(message);
    return;
  }
  pending += 1;
  routeRequest(message)
    .catch((error) => {
      log("request failed:", error?.stack || String(error));
      replyError(message.id, -32603, error?.message || String(error));
    })
    .finally(() => {
      pending -= 1;
    });
}

async function main() {
  // KEEL_CU_ARGS may carry a credential (an interpreter flag, a profile
  // selector); the ready line names the bin and the argument *count* only.
  log(
    `ready: bin=${CONFIG.bin}${CONFIG.binConfigured ? "" : " (reference default; KEEL_CU_BIN unset)"} args=${CONFIG.args.length} item(s) defaultTimeout=${CONFIG.defaultTimeoutMs}ms maxOutput=${CONFIG.maxOutputBytes}B${CONFIG_ERROR ? " (configuration error)" : ""}`,
  );
  let buffer = "";
  process.stdin.setEncoding("utf8");
  for await (const chunk of process.stdin) {
    buffer += chunk;
    let newline = buffer.indexOf("\n");
    while (newline >= 0) {
      const line = buffer.slice(0, newline).replace(/\r$/, "").trim();
      buffer = buffer.slice(newline + 1);
      if (line) dispatch(line);
      newline = buffer.indexOf("\n");
    }
  }
  if (buffer.trim()) dispatch(buffer.trim());
  // stdin EOF: the first rung of the host's orphan-defence ladder. Give an
  // in-flight CU call a bounded grace (a standalone pipe closes stdin right
  // after the frames), then kill whatever remains and exit on our own.
  const deadline = Date.now() + EOF_DRAIN_MS;
  while (pending > 0 && Date.now() < deadline) await sleep(25);
  for (const child of activeChildren) killTree(child);
  await sleep(20);
  process.exit(0);
}

process.on("uncaughtException", (error) => {
  log("uncaught exception:", error?.stack || String(error));
  for (const child of activeChildren) killTree(child);
  process.exit(1);
});
process.on("unhandledRejection", (error) => {
  log("unhandled rejection:", error?.stack || String(error));
});

main().catch((error) => {
  log("fatal:", error?.stack || String(error));
  for (const child of activeChildren) killTree(child);
  process.exit(1);
});
