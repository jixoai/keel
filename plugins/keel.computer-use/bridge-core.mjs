#!/usr/bin/env node
// Shared sidecar core for the official FDE2E Browser Use (BU) and Computer Use
// (CU) plugins (change keel-fde2e-bu-cu-plugins).
//
// Wire protocol: the Keel external-provider gateway (internal/gateway), stdio
// newline-delimited JSON-RPC 2.0. The host is the client; this process is a
// stateless tool_provider. Diagnostics go to stderr only.
//
// Transport: the documented Omni HTTP surface, not a second executor protocol.
// The BU extension and the CU bridge connect outbound to Omni; Keel only sends
// commands to Omni and never accepts an executor connection.
//
//   POST /api/cmd             command dispatch (browser union / CU 19-command set)
//   GET  /api/bridge/status   bound profile + executor truth
//   POST /api/freeze          browser-window ownership freeze
//   POST /api/unfreeze        freeze release
//   GET  /api/cu/scope        CU app-scope read projection
//
// CU emergency stop is local by contract: Omni exposes no remote stop. The
// plugin runs an operator-provided stopctl wrapper (fixed arguments, no shell).
//
// Secrets: the internal token and caller session key are read from the host
// environment, sent only to a loopback Omni (Keel and Omni MUST share
// loopback), and never logged or returned. Tool arguments cannot set a URL,
// token, session or profile binding. A non-loopback Omni needs a real
// service-auth mode, which this plugin does not implement.

import process from "node:process";
import path from "node:path";
import { spawn } from "node:child_process";

export const PROTOCOL_VERSION = "2026-11-07";
export const DEFAULT_OMNI_URL = "http://127.0.0.1:8788";
export const DEFAULT_TIMEOUT_MS = 30_000;
export const DEFAULT_STOP_TIMEOUT_MS = 35_000;
export const MAX_TIMEOUT_MS = 300_000;
// Host `tools/call` deadline is 320s (harnessext.DefaultSidecarRequestTimeout).
// Keep the plugin's own budget below it with a 15s margin so a slow receipt is
// never cut off by the host.
export const MAX_PLUGIN_BUDGET_MS = 305_000;
export const MAX_STOP_TIMEOUT_MS = 120_000;
export const MAX_REPLY_BYTES = 256 * 1024;
export const MAX_UPSTREAM_BYTES = 8 * 1024 * 1024;
export const MAX_STRING_BYTES = 32 * 1024;
export const MAX_IMAGE_BYTES = 4 * 1024;
export const MAX_STOPCTL_OUTPUT_BYTES = 128 * 1024;
export const EOF_DRAIN_MS = 8_000;

const CODE_SHAPE = /^E_[A-Z0-9_]+$/;
const LOOPBACK_HOSTS = new Set(["127.0.0.1", "localhost"]);
const RETRYABLE_CODES = new Set(["E_OFFLINE", "E_TIMEOUT"]);

// The CUA closed error set has six codes without the E_ prefix. They are
// protocol codes, not unknown failures, and must survive unchanged. An outcome
// of ACTION_OUTCOME_UNKNOWN means the action may have happened: it must never
// invite a blind replay, regardless of what an upstream says.
export const CUA_NON_ERROR_CODES = Object.freeze([
  "STALE_TARGET",
  "GEOMETRY_CHANGED",
  "INPUT_REFUSED",
  "FOREGROUND_TAKEOVER_REQUIRED",
  "ACTION_OUTCOME_UNKNOWN",
  "UNSUPPORTED_CAPABILITY",
]);
const CUA_NON_ERROR_SET = new Set(CUA_NON_ERROR_CODES);
const NON_REPLAYABLE_CODES = new Set(["ACTION_OUTCOME_UNKNOWN"]);

/** The sidecar uses fetch/AbortController; Node 20 is the documented floor. */
export function isSupportedNodeVersion(version) {
  const major = Number.parseInt(String(version || "").split(".")[0], 10);
  return Number.isInteger(major) && major >= 20;
}

const NODE_SUPPORTED = isSupportedNodeVersion(process.versions.node);

const IMAGE_KEYS = new Set([
  "image", "screenshot", "image_base64", "imageBase64", "dataBase64",
  "data_base64", "base64", "capture", "png", "jpeg",
]);

/** Browser commands accepted by the MVP allowlist. */
export const BROWSER_COMMAND_ALLOWLIST = Object.freeze([
  "open", "read", "snapshot", "click", "fill", "paste", "insertText",
  "press", "scroll", "upload", "waitFor", "screenshot", "getState", "batch",
  "windowList", "windowCreate", "windowClose",
  "readNotifications", "waitNotifications", "getNotifications",
  "handleDialog", "watchDom", "unwatchDom", "listWatches",
]);

/** CU commands accepted by the MVP allowlist (19-command closed set). */
export const COMPUTER_COMMAND_ALLOWLIST = Object.freeze([
  "observe.capture", "observe.ax_read", "observe.ax_poll", "observe.ax_query",
  "observe.diff_start", "observe.diff_stop",
  "act.ax.click", "act.ax.set_text", "act.ax.perform",
  "act.vision.click", "act.vision.type", "act.vision.key",
  "act.vision.drag", "act.vision.scroll",
  "fde2e.request_control", "fde2e.release_control",
  "meta.wait", "meta.capabilities",
  "batch_run",
]);

const BROWSER_COMMANDS = new Set(BROWSER_COMMAND_ALLOWLIST);
const COMPUTER_COMMANDS = new Set(COMPUTER_COMMAND_ALLOWLIST);

// Commands whose post-send connection failure must not invite a replay: the
// action may already have happened. Read-only observations stay retryable.
const BROWSER_MUTATING = new Set([
  "open", "click", "fill", "paste", "insertText", "press", "scroll", "upload",
  "batch", "windowCreate", "windowClose", "handleDialog", "watchDom", "unwatchDom",
  "readNotifications",
]);
const COMPUTER_MUTATING = new Set([
  "act.ax.click", "act.ax.set_text", "act.ax.perform",
  "act.vision.click", "act.vision.type", "act.vision.key",
  "act.vision.drag", "act.vision.scroll",
  "batch_run", "fde2e.request_control", "fde2e.release_control",
]);

/** Closed action sets, in declaration order, for tool schemas and errors. */
export const BROWSER_ACTIONS = Object.freeze([
  "bind", "status", "targets", "run", "stop", "resume",
]);
export const COMPUTER_ACTIONS = Object.freeze([
  "bind", "status", "targets", "run", "stop",
]);

/** One typed sidecar failure. Its payload is the model-visible envelope. */
export class BridgeError extends Error {
  constructor(code, message, options = {}) {
    super(message);
    this.name = "BridgeError";
    this.code = code;
    this.retryable = NON_REPLAYABLE_CODES.has(code)
      ? false
      : options.retryable === undefined
        ? RETRYABLE_CODES.has(code)
        : options.retryable === true;
    this.missing = Array.isArray(options.missing) ? options.missing : undefined;
    this.detail = options.detail;
    this.status = options.status;
  }

  toPayload() {
    const payload = {
      ok: false,
      code: this.code,
      message: this.message,
      retryable: this.retryable,
    };
    if (this.missing && this.missing.length > 0) payload.missing = this.missing;
    if (this.status !== undefined) payload.status = this.status;
    if (this.detail !== undefined) payload.detail = this.detail;
    return payload;
  }
}

/** Map any thrown value to a bounded, model-readable failure envelope. */
export function errorPayload(error, log = () => {}) {
  if (error instanceof BridgeError) return error.toPayload();
  log(`unexpected error: ${error?.stack || String(error)}`);
  return {
    ok: false,
    code: "E_PROTOCOL",
    message: "unexpected sidecar error (details are on stderr)",
    retryable: false,
  };
}

function parsePositiveInt(raw, fallback, min, max) {
  if (raw === undefined || raw === null || String(raw).trim() === "") return fallback;
  const value = Number(raw);
  if (!Number.isFinite(value)) return fallback;
  return Math.min(max, Math.max(min, Math.trunc(value)));
}

/**
 * Hosts the token-bearing bridge may talk to. Only IPv4 loopback
 * (`127.0.0.1` or `localhost`): Omni's internal auth is loopback-only and a
 * reverse proxy strips the internal header, so a token sent to a remote host
 * would be both useless and a leak. Literal `::1`/`[::1]` is refused (IPv4-only
 * in this change); `localhost` may still resolve to either family. A future
 * service-auth mode must add its own host policy plus HTTPS.
 */
export function isAllowedHost(hostname) {
  return LOOPBACK_HOSTS.has(String(hostname || "").toLowerCase());
}

/**
 * Read the bridge configuration from the host environment.
 *
 * The values are fixed by the operator; no tool argument reaches this function.
 * A malformed URL is recorded instead of thrown so `bind`/`status` can return a
 * typed configuration error without touching the network.
 */
export function readConfig(env = process.env) {
  const rawURL = String(env.KEEL_FDE2E_OMNI_URL || DEFAULT_OMNI_URL).trim();
  let url = null;
  let urlError = null;
  try {
    url = new URL(rawURL);
    if (url.protocol !== "http:" && url.protocol !== "https:") {
      urlError = `KEEL_FDE2E_OMNI_URL must be http or https (got ${url.protocol})`;
    } else if (url.username || url.password) {
      urlError = "KEEL_FDE2E_OMNI_URL must not embed credentials; use KEEL_FDE2E_INTERNAL_TOKEN";
    } else {
      url.search = "";
      url.hash = "";
    }
  } catch {
    urlError = `KEEL_FDE2E_OMNI_URL is not a valid URL`;
  }
  let omniBase = rawURL.replace(/\/+$/, "");
  let host = "";
  let port = "";
  if (url && !urlError) {
    omniBase = url.toString().replace(/\/+$/, "");
    host = url.hostname;
    port = url.port;
  }
  const profileId = String(env.KEEL_FDE2E_PROFILE_ID || "").trim();
  const boundProfileId = String(env.KEEL_FDE2E_BOUND_PROFILE_ID || "").trim() || profileId;
  const internalToken = String(env.KEEL_FDE2E_INTERNAL_TOKEN || "").trim();
  return {
    omniBase,
    host,
    port,
    urlError,
    profileId,
    boundProfileId,
    internalToken,
    sessionKey: String(env.KEEL_FDE2E_SESSION_KEY || "").trim(),
    timeoutMs: parsePositiveInt(env.KEEL_FDE2E_TIMEOUT_MS, DEFAULT_TIMEOUT_MS, 1_000, MAX_PLUGIN_BUDGET_MS),
    cuStopctl: String(env.KEEL_FDE2E_CU_STOPCTL || "").trim(),
    cuStopTimeoutMs: parsePositiveInt(
      env.KEEL_FDE2E_CU_STOP_TIMEOUT_MS,
      DEFAULT_STOP_TIMEOUT_MS,
      1_000,
      MAX_STOP_TIMEOUT_MS,
    ),
  };
}

/** Throw the typed configuration/policy failure for an unusable bridge. */
export function ensureBridgeConfigured(config) {
  if (config.urlError) {
    throw new BridgeError("E_NOT_CONFIGURED", config.urlError, {
      missing: ["KEEL_FDE2E_OMNI_URL"],
    });
  }
  if (!isAllowedHost(config.host)) {
    throw new BridgeError(
      "E_POLICY",
      `Omni host ${JSON.stringify(config.host)} is not loopback; ` +
        "Keel and Omni MUST share IPv4 loopback (127.0.0.1 or localhost; literal ::1 is not accepted) " +
        "because Omni's internal auth is loopback-only (a remote deployment needs a service-auth mode this plugin does not implement)",
    );
  }
  const missing = [];
  if (!config.profileId) missing.push("KEEL_FDE2E_PROFILE_ID");
  if (!config.internalToken) missing.push("KEEL_FDE2E_INTERNAL_TOKEN");
  if (missing.length > 0) {
    throw new BridgeError(
      "E_NOT_CONFIGURED",
      `FDE2E bridge is not configured; missing ${missing.join(", ")}`,
      { missing },
    );
  }
  if (config.boundProfileId && config.profileId && config.boundProfileId !== config.profileId) {
    throw new BridgeError(
      "E_NOT_CONFIGURED",
      "KEEL_FDE2E_BOUND_PROFILE_ID must equal KEEL_FDE2E_PROFILE_ID; " +
        "Omni refuses a cross-profile internal command with E_BOUND_MISMATCH",
      { missing: ["KEEL_FDE2E_BOUND_PROFILE_ID"] },
    );
  }
}

function requestHeaders(config) {
  const headers = { accept: "application/json" };
  if (config.internalToken) headers["x-omni-internal"] = config.internalToken;
  if (config.boundProfileId) headers["x-omni-bound-profile"] = config.boundProfileId;
  if (config.sessionKey) headers["x-omni-session"] = config.sessionKey;
  return headers;
}

export function normalizeUpstreamCode(raw) {
  return typeof raw === "string" && (CODE_SHAPE.test(raw) || CUA_NON_ERROR_SET.has(raw))
    ? raw
    : "E_PROTOCOL";
}

/**
 * Read a response body with a hard byte cap. The check happens while streaming,
 * so a misbehaving upstream cannot force an unbounded allocation before the
 * size is known.
 */
async function readBoundedBody(response, maxBytes) {
  if (!response.body) return "";
  const reader = response.body.getReader();
  const chunks = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > maxBytes) {
      await reader.cancel().catch(() => {});
      throw new BridgeError(
        "E_PROTOCOL",
        `Omni response exceeds ${maxBytes} bytes; refusing to parse it`,
        { status: response.status },
      );
    }
    chunks.push(Buffer.from(value));
  }
  return Buffer.concat(chunks).toString("utf8");
}

/**
 * One Omni HTTP request with typed errors, a hard deadline and cancellation.
 *
 * A timeout means the request was sent but no receipt arrived: the outcome is
 * unknown, so it is not marked retryable. A connection failure before the
 * request was accepted is E_OFFLINE and is retryable.
 */
export async function omniRequest(config, pathname, options = {}) {
  ensureBridgeConfigured(config);
  const { method = "GET", body, signal, mutation = false } = options;
  const timeoutMs = parsePositiveInt(options.timeoutMs, config.timeoutMs, 1_000, MAX_PLUGIN_BUDGET_MS);
  const url = new URL(config.omniBase + pathname);
  if (!isAllowedHost(url.hostname)) {
    throw new BridgeError("E_POLICY", `refusing to send the bridge credential to ${url.hostname}`);
  }
  const headers = requestHeaders(config);
  // Never follow a redirect with the credential attached. A reverse proxy or a
  // hostile loopback listener must not be able to move the request to another
  // origin; a 3xx is a definite refusal, not a transparent hop.
  const init = { method, headers, redirect: "manual", signal: undefined };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    headers["content-type"] = "application/json";
  }
  const controller = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, timeoutMs);
  const onAbort = () => controller.abort();
  if (signal) {
    if (signal.aborted) controller.abort();
    else signal.addEventListener("abort", onAbort, { once: true });
  }
  init.signal = controller.signal;
  try {
    const response = await fetch(url, init);
    if (response.status >= 300 && response.status < 400) {
      throw new BridgeError(
        "E_POLICY",
        `Omni returned HTTP ${response.status} with a redirect; redirects are refused to prevent credential leakage`,
        { status: response.status, retryable: false },
      );
    }
    const raw = await readBoundedBody(response, MAX_UPSTREAM_BYTES);
    let payload = {};
    if (raw.trim() !== "") {
      try {
        payload = JSON.parse(raw);
      } catch {
        throw new BridgeError(
          "E_PROTOCOL",
          `Omni returned a non-JSON response (HTTP ${response.status})`,
          { status: response.status },
        );
      }
    }
    if (!response.ok) {
      const code = normalizeUpstreamCode(payload?.code);
      const message =
        typeof payload?.message === "string" && payload.message !== ""
          ? payload.message
          : `Omni HTTP ${response.status} for ${method} ${pathname}`;
      throw new BridgeError(code, message, {
        status: response.status,
        retryable: !mutation && (response.status >= 500 || RETRYABLE_CODES.has(code)),
      });
    }
    return payload;
  } catch (error) {
    if (error instanceof BridgeError) throw error;
    if (timedOut) {
      throw new BridgeError(
        "E_TIMEOUT",
        `Omni did not answer within ${timeoutMs}ms; the command may have executed (outcome unknown, do not blindly replay)`,
        { retryable: false },
      );
    }
    if (signal?.aborted) {
      throw new BridgeError("E_CANCELLED", "the request was cancelled", { retryable: false });
    }
    throw new BridgeError(
      "E_OFFLINE",
      mutation
        ? `Omni connection failed after a mutation may have been sent: ${error?.message || String(error)} (outcome unknown; do not blindly replay)`
        : `Omni is unreachable at ${config.omniBase}: ${error?.message || String(error)}`,
      { retryable: !mutation },
    );
  } finally {
    clearTimeout(timer);
    if (signal) signal.removeEventListener("abort", onAbort);
  }
}

/** Read the bound profile and executor truth. */
export async function bridgeStatus(config, signal) {
  ensureBridgeConfigured(config);
  const body = await omniRequest(config, "/api/bridge/status", {
    timeoutMs: Math.min(config.timeoutMs, 15_000),
    signal,
  });
  if (body && typeof body === "object" && body.ok === false) {
    const code = normalizeUpstreamCode(body.code);
    throw new BridgeError(code, typeof body.message === "string" ? body.message : `bridge status refused (${code})`, {
      retryable: body.retryable === true,
    });
  }
  if (!body || typeof body.bound !== "object" || body.bound === null) {
    throw new BridgeError("E_PROTOCOL", "Omni /api/bridge/status did not return a bound profile");
  }
  return {
    ok: true,
    source: "/api/bridge/status",
    bound: body.bound,
    executor: body.executor ?? null,
    totalExecutors: body.totalExecutors ?? null,
  };
}

/**
 * targetTabId is a browser tab id: a non-negative integer only. Opaque strings
 * are rejected locally so a caller cannot smuggle a routing key the executor
 * would interpret differently.
 */
export function parseTargetTabId(value) {
  if (value === undefined || value === null || String(value).trim() === "") return undefined;
  const text = typeof value === "number" ? String(value) : String(value).trim();
  if (!/^[0-9]+$/.test(text)) {
    throw new BridgeError("E_INVALID_ARGUMENT", "targetTabId must be a non-negative integer", {
      detail: { field: "targetTabId" },
    });
  }
  const parsed = Number(text);
  if (!Number.isSafeInteger(parsed) || parsed < 0) {
    throw new BridgeError("E_INVALID_ARGUMENT", "targetTabId is out of range", {
      detail: { field: "targetTabId" },
    });
  }
  return parsed;
}

function validateCommand(command) {
  if (!command || typeof command !== "object" || Array.isArray(command)) {
    throw new BridgeError("E_INVALID_ARGUMENT", "command must be an object with a cmd field");
  }
  if (typeof command.cmd !== "string" || command.cmd.trim() === "") {
    throw new BridgeError("E_INVALID_ARGUMENT", "command.cmd is required");
  }
  return command.cmd.trim();
}

/** Per-command HTTP budget, matching the Omni server's own waiting lines. */
export function commandBudgetMs(config, command) {
  const wanted = Number(command?.timeoutMs);
  const explicit = Number.isFinite(wanted) && wanted > 0 ? Math.min(Math.max(wanted, 1_000), MAX_TIMEOUT_MS) : null;
  const floor = Math.max(config.timeoutMs, 32_000);
  const clamp = (value) => Math.min(MAX_PLUGIN_BUDGET_MS, Math.max(1_000, value));
  switch (command?.cmd) {
    case "waitNotifications": {
      const wait = Number(command?.timeout);
      const bounded = Number.isFinite(wait) ? Math.min(Math.max(wait, 0), 30_000) : 15_000;
      return clamp(Math.max(floor, bounded + 10_000));
    }
    case "batch":
    case "batch_run":
    case "waitHandle":
      return explicit === null ? clamp(Math.max(floor, MAX_PLUGIN_BUDGET_MS)) : clamp(Math.max(floor, explicit + 5_000));
    case "download":
      return clamp(Math.max(floor, Math.max(30_000, explicit ?? 30_000) + 5_000));
    case "film_inject":
      return clamp(Math.max(floor, Math.max(6_000, explicit ?? 30_000) + 6_000));
    default:
      return explicit === null ? clamp(floor) : clamp(Math.max(floor, explicit + 15_000));
  }
}

function unwrapReply(data) {
  if (!data || typeof data !== "object") return data;
  let reply = data;
  if (data.ok === true && Object.prototype.hasOwnProperty.call(data, "reply")) {
    reply = data.reply;
  }
  if (reply && typeof reply === "object" && reply.ok === false) {
    const code = normalizeUpstreamCode(reply.code);
    throw new BridgeError(
      code,
      typeof reply.message === "string" && reply.message !== "" ? reply.message : `executor refused (${code})`,
      { retryable: reply.retryable === true, detail: { reply: boundValue(reply) } },
    );
  }
  return reply;
}

/**
 * Dispatch one command to the bound executor.
 *
 * The command name is validated against the kind's closed allowlist before any
 * HTTP request. Argument validation stays with Omni/the executor, as the
 * cross-repo contracts require a single schema source.
 */
export async function dispatchCommand(config, kind, command, options = {}, signal) {
  ensureBridgeConfigured(config);
  const cmd = validateCommand(command);
  const allowlist = kind === "browser" ? BROWSER_COMMANDS : COMPUTER_COMMANDS;
  if (!allowlist.has(cmd)) {
    throw new BridgeError(
      "E_INVALID_COMMAND",
      `${JSON.stringify(cmd)} is not in the ${kind === "browser" ? "browser" : "computer"} command allowlist`,
      { detail: { kind, cmd } },
    );
  }
  const profileId = config.profileId;
  const body = { profileId, command };
  if (typeof options.taskCardId === "string" && options.taskCardId.trim() !== "") {
    body.taskCardId = options.taskCardId.trim();
  }
  if (typeof options.stepId === "string" && options.stepId.trim() !== "") {
    body.stepId = options.stepId.trim();
  }
  if (kind === "browser") {
    const targetTabId = parseTargetTabId(options.targetTabId);
    if (targetTabId !== undefined) body.targetTabId = targetTabId;
  }
  const data = await omniRequest(config, "/api/cmd", {
    method: "POST",
    body,
    timeoutMs: commandBudgetMs(config, command),
    signal,
    mutation: kind === "browser" ? BROWSER_MUTATING.has(cmd) : COMPUTER_MUTATING.has(cmd),
  });
  const reply = unwrapReply(data);
  if (reply === undefined) {
    throw new BridgeError("E_PROTOCOL", "Omni returned no executor reply");
  }
  return { ok: true, reply: boundValue(reply) };
}

function requiredString(value, field, max) {
  if (typeof value !== "string" || value.trim() === "") {
    throw new BridgeError("E_INVALID_ARGUMENT", `${field} is required`, {
      detail: { field },
    });
  }
  const text = value.trim();
  if (text.length > max) {
    throw new BridgeError("E_INVALID_ARGUMENT", `${field} must be at most ${max} characters`, {
      detail: { field, max },
    });
  }
  return text;
}

function optionalString(value, field, max) {
  if (value === undefined || value === null || String(value).trim() === "") return "";
  if (typeof value !== "string") {
    throw new BridgeError("E_INVALID_ARGUMENT", `${field} must be a string`, { detail: { field } });
  }
  const text = value.trim();
  if (text.length > max) {
    throw new BridgeError("E_INVALID_ARGUMENT", `${field} must be at most ${max} characters`, {
      detail: { field, max },
    });
  }
  return text;
}

function optionalStringArray(value, field, maxItems, maxLength) {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) {
    throw new BridgeError("E_INVALID_ARGUMENT", `${field} must be an array of strings`, {
      detail: { field },
    });
  }
  if (value.length > maxItems) {
    throw new BridgeError("E_INVALID_ARGUMENT", `${field} must have at most ${maxItems} entries`, {
      detail: { field, maxItems },
    });
  }
  return value.map((item, index) => {
    if (typeof item !== "string" || item.trim() === "" || item.length > maxLength) {
      throw new BridgeError("E_INVALID_ARGUMENT", `${field}[${index}] must be a non-empty string of at most ${maxLength} characters`, {
        detail: { field, index },
      });
    }
    return item.trim();
  });
}

/** Freeze the session's browser windows (BU stop). */
export async function browserFreeze(config, args, signal) {
  const reason = requiredString(args.reason, "reason", 300);
  const note = optionalString(args.note, "note", 500);
  const taskId = optionalString(args.taskId, "taskId", 128);
  const windowIds = optionalStringArray(args.windowIds, "windowIds", 50, 200);
  if (windowIds.length === 0 && !config.sessionKey) {
    throw new BridgeError(
      "E_INVALID_ARGUMENT",
      "browser.stop needs KEEL_FDE2E_SESSION_KEY (the Omni caller session) or explicit windowIds",
      { detail: { missing: ["KEEL_FDE2E_SESSION_KEY", "windowIds"] } },
    );
  }
  const body = { profileId: config.profileId, reason };
  if (config.sessionKey) body.sessionId = config.sessionKey;
  if (windowIds.length > 0) body.windowIds = windowIds;
  if (note) body.note = note;
  if (taskId) body.taskId = taskId;
  const data = await omniRequest(config, "/api/freeze", {
    method: "POST",
    body,
    timeoutMs: Math.min(config.timeoutMs, 30_000),
    signal,
    mutation: true,
  });
  if (!data || data.ok !== true) {
    if (data && typeof data === "object" && data.ok === false) {
      const code = normalizeUpstreamCode(data.code);
      throw new BridgeError(code, typeof data.message === "string" ? data.message : `freeze refused (${code})`, {
        retryable: data.retryable === true,
      });
    }
    throw new BridgeError("E_PROTOCOL", "Omni /api/freeze did not return ok:true");
  }
  return {
    ok: true,
    freeze: boundValue(data.freeze ?? null),
    snapshot: boundValue(data.snapshot ?? null),
    reused: data.reused === true,
    snapshotFailed: data.snapshotFailed === true,
  };
}

/** Release a browser freeze (BU resume). */
export async function browserUnfreeze(config, args, signal) {
  const reason = optionalString(args.reason, "reason", 300);
  const windowIds = optionalStringArray(args.windowIds, "windowIds", 50, 200);
  if (windowIds.length === 0 && !config.sessionKey) {
    throw new BridgeError(
      "E_INVALID_ARGUMENT",
      "browser.resume needs KEEL_FDE2E_SESSION_KEY or explicit windowIds",
      { detail: { missing: ["KEEL_FDE2E_SESSION_KEY", "windowIds"] } },
    );
  }
  const body = { profileId: config.profileId };
  if (config.sessionKey) body.sessionId = config.sessionKey;
  if (windowIds.length > 0) body.windowIds = windowIds;
  const data = await omniRequest(config, "/api/unfreeze", {
    method: "POST",
    body,
    timeoutMs: Math.min(config.timeoutMs, 30_000),
    signal,
    mutation: true,
  });
  if (!data || data.ok !== true) {
    if (data && typeof data === "object" && data.ok === false) {
      const code = normalizeUpstreamCode(data.code);
      throw new BridgeError(code, typeof data.message === "string" ? data.message : `unfreeze refused (${code})`, {
        retryable: data.retryable === true,
      });
    }
    throw new BridgeError("E_PROTOCOL", "Omni /api/unfreeze did not return ok:true");
  }
  const out = { ok: true, unfrozen: data.unfrozen === true };
  for (const key of ["freezeId", "durationMs", "reason"]) {
    if (data[key] !== undefined) out[key] = data[key];
  }
  return out;
}

/**
 * Extract every top-level JSON object from a stream.
 *
 * stopctl prints one pretty-printed object for `status`, and several one-line
 * objects followed by a pretty-printed receipt for `stop`. A line-by-line
 * parser would lose the receipt, so this scanner tracks strings and braces.
 */
export function parseJSONObjects(text) {
  const out = [];
  let depth = 0;
  let start = -1;
  let inString = false;
  let escaped = false;
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index];
    if (inString) {
      if (escaped) escaped = false;
      else if (char === "\\") escaped = true;
      else if (char === '"') inString = false;
      continue;
    }
    if (char === '"') {
      inString = true;
      continue;
    }
    if (char === "{") {
      if (depth === 0) start = index;
      depth += 1;
      continue;
    }
    if (char === "}" && depth > 0) {
      depth -= 1;
      if (depth === 0 && start >= 0) {
        try {
          out.push(JSON.parse(text.slice(start, index + 1)));
        } catch {
          // A partial or malformed object is ignored; a later whole object can
          // still be the receipt.
        }
        start = -1;
      }
    }
  }
  return out;
}

function stopctlEnv() {
  const env = { ...process.env };
  // The wrapper needs no bridge credential. Keeping it out of the child's
  // environment limits what a local helper can accidentally log or leak.
  delete env.KEEL_FDE2E_INTERNAL_TOKEN;
  delete env.KEEL_FDE2E_SESSION_KEY;
  delete env.OMNI_INTERNAL_TOKEN;
  return env;
}

/**
 * Run the operator-provided local stopctl wrapper.
 *
 * Fixed argv, no shell. `command` is stop|status; `extraArgs` are appended.
 * stdout/stderr are bounded. A stop receipt must carry a string `result`.
 */
export async function runStopctl(config, command, extraArgs = [], options = {}) {
  if (!config.cuStopctl) {
    throw new BridgeError(
      "E_NOT_CONFIGURED",
      "computer.stop needs the local stopctl wrapper; set KEEL_FDE2E_CU_STOPCTL to an executable on the controlled machine",
      { missing: ["KEEL_FDE2E_CU_STOPCTL"] },
    );
  }
  if (!path.isAbsolute(config.cuStopctl)) {
    throw new BridgeError(
      "E_NOT_CONFIGURED",
      "KEEL_FDE2E_CU_STOPCTL must be an absolute path (the plugin does not resolve executables from PATH)",
      { missing: ["KEEL_FDE2E_CU_STOPCTL"] },
    );
  }
  if (options.signal?.aborted) {
    throw new BridgeError("E_CANCELLED", "stopctl was cancelled before it started", { retryable: false });
  }
  const timeoutMs = parsePositiveInt(options.timeoutMs, config.cuStopTimeoutMs, 1_000, MAX_STOP_TIMEOUT_MS);
  const args = [command, ...extraArgs];
  const child = spawn(config.cuStopctl, args, {
    shell: false,
    windowsHide: true,
    stdio: ["ignore", "pipe", "pipe"],
    env: stopctlEnv(),
  });
  let stdout = "";
  let stderr = "";
  let overflow = false;
  const append = (current, chunk) => {
    const next = current + chunk.toString("utf8");
    if (Buffer.byteLength(next, "utf8") > MAX_STOPCTL_OUTPUT_BYTES) {
      overflow = true;
      return current;
    }
    return next;
  };
  child.stdout.on("data", (chunk) => {
    stdout = append(stdout, chunk);
  });
  child.stderr.on("data", (chunk) => {
    stderr = append(stderr, chunk);
  });
  let timedOut = false;
  let cancelled = false;
  const timer = setTimeout(() => {
    timedOut = true;
    child.kill("SIGKILL");
  }, timeoutMs);
  const onAbort = () => {
    cancelled = true;
    child.kill("SIGKILL");
  };
  if (options.signal) {
    if (options.signal.aborted) onAbort();
    else options.signal.addEventListener("abort", onAbort, { once: true });
  }
  const exit = await new Promise((resolve) => {
    child.once("error", (error) => resolve({ error }));
    child.once("exit", (code, signal) => resolve({ code, signal }));
  });
  clearTimeout(timer);
  if (options.signal) options.signal.removeEventListener("abort", onAbort);
  if (exit.error) {
    throw new BridgeError("E_STOPCTL_FAILED", `stopctl could not start: ${exit.error.message}`);
  }
  if (timedOut) {
    throw new BridgeError("E_TIMEOUT", `stopctl did not finish within ${timeoutMs}ms`, {
      retryable: false,
    });
  }
  if (cancelled) {
    throw new BridgeError("E_CANCELLED", "stopctl was cancelled", { retryable: false });
  }
  const objects = parseJSONObjects(stdout);
  const last = objects.length > 0 ? objects[objects.length - 1] : null;
  const excerpts = {
    stdout: stdout.slice(0, 2_000),
    stderr: stderr.slice(0, 2_000),
    overflow,
  };
  if (command === "stop") {
    // The receipt is authoritative for stop: stopctl exits 1 when the flag is
    // set but cancellation has not converged, and that run still carries a
    // valid STOPPED_UNCONFIRMED receipt. Parse it before mapping the exit code.
    // The receipt is the last object that actually names a result, so trailing
    // diagnostic objects cannot hide it.
    const receipt = [...objects].reverse().find((item) => item && typeof item.result === "string");
    if (receipt) {
      if (receipt.result !== "STOPPED_CONFIRMED") {
        throw new BridgeError(
          "E_STOP_UNCONFIRMED",
          `stopctl reported ${receipt.result}; the stop flag may be set but cancellation has not converged`,
          {
            retryable: false,
            detail: {
              result: receipt.result,
              residuals: receipt.residuals,
              state: boundValue(receipt),
              exitCode: exit.code,
              signal: exit.signal,
              stdoutLines: objects.length,
            },
          },
        );
      }
      return {
        ok: true,
        confirmed: true,
        result: receipt.result,
        state: boundValue(receipt),
        stdoutLines: objects.length,
      };
    }
    if (exit.code !== 0) {
      throw new BridgeError(
        "E_STOP_FAILED",
        `stopctl stop exited with ${exit.code ?? exit.signal} and returned no valid receipt`,
        { detail: { exitCode: exit.code, signal: exit.signal, ...excerpts } },
      );
    }
    throw new BridgeError("E_STOPCTL_FAILED", "stopctl stop returned no result object", {
      detail: excerpts,
    });
  }
  if (exit.code !== 0) {
    throw new BridgeError(
      "E_STOP_FAILED",
      `stopctl ${command} exited with ${exit.code ?? exit.signal}`,
      { detail: { exitCode: exit.code, signal: exit.signal, ...excerpts } },
    );
  }
  if (!last || typeof last !== "object") {
    throw new BridgeError("E_STOPCTL_FAILED", `stopctl ${command} returned no JSON object`, {
      detail: excerpts,
    });
  }
  return { ok: true, state: boundValue(last), stdoutLines: objects.length };
}

/** Redact the bridge token and caller session key from one result. */
export function redactSecrets(value, config) {
  return redactSecret(redactSecret(value, config.internalToken), config.sessionKey);
}

/** Replace an accidental echo of a secret anywhere in a result. */
export function redactSecret(value, secret) {
  if (typeof secret !== "string" || secret.length < 8) return value;
  if (typeof value === "string") {
    return value.split(secret).join("[redacted]");
  }
  if (Array.isArray(value)) return value.map((item) => redactSecret(item, secret));
  if (value && typeof value === "object") {
    const out = {};
    for (const [key, child] of Object.entries(value)) out[key] = redactSecret(child, secret);
    return out;
  }
  return value;
}

/**
 * Bound one value before it reaches the model:
 *   - image/base64 payloads over 4 KiB are elided with their byte count;
 *   - individual strings over 32 KiB are truncated;
 *   - the caller applies the whole-reply cap with boundPayload.
 */
export function boundValue(value, key = "") {
  if (typeof value === "string") {
    const bytes = Buffer.byteLength(value, "utf8");
    const imageKey = IMAGE_KEYS.has(key);
    if (bytes > MAX_IMAGE_BYTES && (imageKey || value.startsWith("data:image/"))) {
      return { elided: true, bytes };
    }
    if (bytes > MAX_IMAGE_BYTES && /^[A-Za-z0-9+/=\s]+$/.test(value)) {
      return { elided: true, bytes };
    }
    if (bytes > MAX_STRING_BYTES) {
      const head = Buffer.from(value, "utf8").subarray(0, MAX_STRING_BYTES).toString("utf8");
      return head + `…[truncated ${bytes - MAX_STRING_BYTES} bytes]`;
    }
    return value;
  }
  if (Array.isArray(value)) {
    return value.map((item) => boundValue(item));
  }
  if (value && typeof value === "object") {
    const seen = new WeakSet();
    const walk = (node) => {
      if (node === null || typeof node !== "object") return boundValue(node);
      if (seen.has(node)) return { elided: true, reason: "cycle" };
      seen.add(node);
      if (Array.isArray(node)) return node.map((item) => walk(item));
      const out = {};
      for (const [childKey, child] of Object.entries(node)) {
        out[childKey] = typeof child === "string" ? boundValue(child, childKey) : walk(child);
      }
      return out;
    };
    return walk(value);
  }
  return value;
}

/** Apply the whole-reply cap. */
export function boundPayload(payload) {
  const bounded = boundValue(payload);
  const encoded = JSON.stringify(bounded);
  const bytes = Buffer.byteLength(encoded, "utf8");
  if (bytes <= MAX_REPLY_BYTES) return bounded;
  const fallback = {
    ok: !(bounded && typeof bounded === "object" && bounded.ok === false),
    truncated: true,
    byteLength: bytes,
    preview: Buffer.from(encoded, "utf8")
      .subarray(0, Math.floor(MAX_REPLY_BYTES / 8))
      .toString("utf8"),
  };
  if (bounded && typeof bounded === "object" && bounded.ok === false) {
    fallback.code = bounded.code;
    fallback.message = bounded.message;
    fallback.retryable = bounded.retryable;
  }
  return fallback;
}

function callArguments(raw) {
  if (raw === undefined || raw === null) return {};
  if (typeof raw === "string") {
    try {
      const parsed = JSON.parse(raw);
      return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : null;
    } catch {
      return null;
    }
  }
  return typeof raw === "object" && !Array.isArray(raw) ? raw : null;
}

function toolEnvelope(tool) {
  return {
    tools: [
      {
        name: tool.name,
        title: tool.title,
        description: tool.description,
        inputSchema: tool.inputSchema,
      },
    ],
  };
}

function initializeResult(serverName, version, instructions) {
  return {
    protocolVersion: PROTOCOL_VERSION,
    capabilities: { tools: { listChanged: false } },
    serverInfo: { name: serverName, version },
    provider: { type: "tool_provider" },
    instructions,
  };
}

function resultMessage(payload) {
  const isError = Boolean(payload && typeof payload === "object" && payload.ok === false);
  return {
    content: [{ type: "text", text: JSON.stringify(payload) }],
    structuredContent: payload,
    ...(isError ? { isError: true } : {}),
  };
}

/** Run one tool_provider sidecar over stdio. */
export function runSidecar(options) {
  const {
    pluginId,
    serverName,
    version,
    tool,
    handlers,
    instructions,
  } = options;
  const log = (...args) => console.error(`[${pluginId}]`, ...args);
  let pending = 0;
  let closing = false;
  const inflight = new Map();

  const writeFrame = (frame) => {
    process.stdout.write(`${JSON.stringify(frame)}\n`);
  };
  const reply = (id, result) => writeFrame({ jsonrpc: "2.0", id, result });
  const replyError = (id, code, message) => {
    writeFrame({ jsonrpc: "2.0", id, error: { code, message } });
  };
  const idKey = (id) => (typeof id === "string" ? `s:${id}` : `n:${String(id)}`);

  const invoke = async (call, controller) => {
    if (call.name !== tool.name) {
      return {
        ok: false,
        code: "unknown_tool",
        message: `unknown tool ${JSON.stringify(call.name)}; this sidecar publishes ${JSON.stringify(tool.name)}`,
        retryable: false,
      };
    }
    if (!NODE_SUPPORTED) {
      return {
        ok: false,
        code: "E_RUNTIME_UNSUPPORTED",
        message: `Node >= 20 is required (found ${process.versions.node || "unknown"})`,
        retryable: false,
      };
    }
    const args = callArguments(call.arguments);
    if (args === null) {
      return {
        ok: false,
        code: "E_INVALID_ARGUMENT",
        message: "arguments must be a JSON object",
        retryable: false,
      };
    }
    const action = typeof args.action === "string" ? args.action.trim() : "";
    if (!action) {
      return {
        ok: false,
        code: "unknown_action",
        message: "action is required",
        availableActions: [...BROWSER_ACTIONS, ...COMPUTER_ACTIONS].filter((name) =>
          Object.prototype.hasOwnProperty.call(handlers, name)),
        retryable: false,
      };
    }
    const handler = handlers[action];
    if (typeof handler !== "function") {
      return {
        ok: false,
        code: "unknown_action",
        message: `unknown action ${JSON.stringify(action)}`,
        availableActions: Object.keys(handlers),
        retryable: false,
      };
    }
    const config = readConfig(process.env);
    try {
      const result = await handler({ config, args, signal: controller.signal });
      if (result === undefined) {
        throw new BridgeError("E_PROTOCOL", `action ${action} returned no result`);
      }
      return boundPayload(redactSecrets(result, config));
    } catch (error) {
      const payload = errorPayload(error, log);
      log(`action ${action} failed: ${payload.code}`);
      return boundPayload(redactSecrets(payload, config));
    }
  };

  const handleRequest = async (message) => {
    const { id, method, params } = message;
    switch (method) {
      case "initialize":
        reply(id, initializeResult(serverName, version, instructions));
        return;
      case "tools/list":
        reply(id, toolEnvelope(tool));
        return;
      case "tools/call": {
        const call = params && typeof params === "object" ? params : {};
        if (typeof call.name !== "string" || call.name === "") {
          replyError(id, -32602, "tools/call params.name is required");
          return;
        }
        const controller = new AbortController();
        inflight.set(idKey(id), controller);
        pending += 1;
        try {
          reply(id, resultMessage(await invoke(call, controller)));
        } catch (error) {
          replyError(id, -32603, error?.message || String(error));
        } finally {
          inflight.delete(idKey(id));
          pending -= 1;
        }
        return;
      }
      default:
        replyError(id, -32601, `method ${JSON.stringify(method)} is not supported`);
    }
  };

  const handleNotification = (message) => {
    if (message.method === "notifications/cancelled") {
      const key = idKey(message.params?.requestId);
      const controller = inflight.get(key);
      if (controller) controller.abort();
      return;
    }
    if (message.method === "close") {
      closing = true;
      for (const controller of inflight.values()) controller.abort();
      setTimeout(() => process.exit(0), 20).unref?.();
    }
  };

  const dispatchLine = (line) => {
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
    handleRequest(message).catch((error) => {
      log("request failed:", error?.stack || String(error));
      replyError(message.id, -32603, error?.message || String(error));
    });
  };

  const main = async () => {
    let buffer = "";
    process.stdin.setEncoding("utf8");
    for await (const chunk of process.stdin) {
      buffer += chunk;
      let newline = buffer.indexOf("\n");
      while (newline >= 0) {
        const line = buffer.slice(0, newline).replace(/\r$/, "").trim();
        buffer = buffer.slice(newline + 1);
        if (line && !closing) dispatchLine(line);
        newline = buffer.indexOf("\n");
      }
    }
    if (buffer.trim() && !closing) dispatchLine(buffer.trim());
    const deadline = Date.now() + EOF_DRAIN_MS;
    while (pending > 0 && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 25));
    }
    for (const controller of inflight.values()) controller.abort();
    await new Promise((resolve) => setTimeout(resolve, 25));
    process.exit(0);
  };

  process.on("SIGTERM", () => process.exit(0));
  process.on("SIGINT", () => process.exit(0));
  process.on("uncaughtException", (error) => {
    log("uncaught exception:", error?.stack || String(error));
    process.exit(1);
  });
  process.on("unhandledRejection", (error) => {
    log("unhandled rejection:", error?.stack || String(error));
  });

  main().catch((error) => {
    log("fatal:", error?.stack || String(error));
    process.exit(1);
  });
}

const BROWSER_TOOL = Object.freeze({
  name: "browser",
  title: "FDE2E Browser Use",
  description:
    "Drive a browser bound to an FDE2E Omni profile through Browser Use. " +
    "Actions: bind/status (configuration and executor truth), targets (list windows via windowList), " +
    "run {command} (one browser command from the allowlist; Omni enforces ownership and approvals), " +
    "stop {reason, windowIds?} (freeze the caller session's windows; requires KEEL_FDE2E_SESSION_KEY or windowIds), " +
    "resume {windowIds?} (unfreeze). Credentials and the profile binding are host configuration; never pass them as arguments.",
  inputSchema: {
    type: "object",
    properties: {
      action: { type: "string", enum: BROWSER_ACTIONS },
      command: {
        type: "object",
        additionalProperties: true,
        description: "A complete om-adapter browser command object with a cmd field.",
      },
      targetTabId: {
        type: "integer",
        minimum: 0,
        description: "Optional non-negative browser tab id (a decimal string is also accepted by the sidecar).",
      },
      taskCardId: { type: "string", description: "Optional Omni task-card attribution." },
      stepId: { type: "string", description: "Optional Omni task step id." },
      windowIds: {
        type: "array",
        items: { type: "string" },
        maxItems: 50,
        description: "Optional window ids for stop/resume; defaults to the caller session's windows.",
      },
      taskId: { type: "string", description: "Optional Omni task id for freeze attribution." },
      reason: { type: "string", maxLength: 300, description: "Required for stop; audit reason." },
      note: { type: "string", maxLength: 500, description: "Optional operator note for freeze." },
    },
    required: ["action"],
    additionalProperties: false,
  },
});

const COMPUTER_TOOL = Object.freeze({
  name: "computer",
  title: "FDE2E Computer Use",
  description:
    "Drive a computer bound to an FDE2E Omni profile through Computer Use (CUA). " +
    "Actions: bind/status (configuration, executor truth, and the local stop state when configured), " +
    "targets (meta.capabilities plus the CU app-scope projection), " +
    "run {command} (one CU 19-command closed-set command; Omni enforces ownership and approvals; intent_run is not exposed), " +
    "stop {reason?} (local emergency stop through the operator-configured stopctl wrapper; Omni has no remote stop). " +
    "Credentials and the profile binding are host configuration; never pass them as arguments.",
  inputSchema: {
    type: "object",
    properties: {
      action: { type: "string", enum: COMPUTER_ACTIONS },
      command: {
        type: "object",
        additionalProperties: true,
        description: "A complete computer-adapter command object with a cmd field.",
      },
      taskCardId: { type: "string", description: "Optional Omni task-card attribution." },
      stepId: { type: "string", description: "Optional Omni task step id." },
      reason: { type: "string", maxLength: 300, description: "Optional audit reason for stop." },
    },
    required: ["action"],
    additionalProperties: false,
  },
});

function browserHandlers() {
  return {
    bind: async ({ config, signal }) => ({ ...(await bridgeStatus(config, signal)), tool: "browser" }),
    status: async ({ config, signal }) => ({ ...(await bridgeStatus(config, signal)), tool: "browser" }),
    targets: async ({ config, signal }) => {
      const result = await dispatchCommand(config, "browser", { cmd: "windowList" }, {}, signal);
      const reply = result.reply;
      const windows = Array.isArray(reply?.windows)
        ? reply.windows
        : Array.isArray(reply)
          ? reply
          : [];
      return { ok: true, windows };
    },
    run: async ({ config, args, signal }) => {
      const command = args.command;
      return dispatchCommand(config, "browser", command, {
        targetTabId: args.targetTabId,
        taskCardId: args.taskCardId,
        stepId: args.stepId,
      }, signal);
    },
    stop: async ({ config, args, signal }) => browserFreeze(config, args, signal),
    resume: async ({ config, args, signal }) => browserUnfreeze(config, args, signal),
  };
}

function computerHandlers() {
  return {
    bind: async ({ config, signal }) => ({
      ...(await bridgeStatus(config, signal)),
      tool: "computer",
      stopctlConfigured: Boolean(config.cuStopctl),
    }),
    status: async ({ config, signal }) => {
      const status = { ...(await bridgeStatus(config, signal)), tool: "computer" };
      status.stopctlConfigured = Boolean(config.cuStopctl);
      if (config.cuStopctl) {
        try {
          const state = await runStopctl(config, "status", [], {
            timeoutMs: Math.min(config.cuStopTimeoutMs, 15_000),
            signal,
          });
          status.stopState = state.state;
        } catch (error) {
          status.stopStateError = errorPayload(error);
        }
      }
      return status;
    },
    targets: async ({ config, signal }) => {
      const result = await dispatchCommand(config, "computer", { cmd: "meta.capabilities" }, {}, signal);
      let appScope = null;
      let scopeError;
      try {
        const scope = await omniRequest(
          config,
          `/api/cu/scope?profileId=${encodeURIComponent(config.profileId)}`,
          { timeoutMs: Math.min(config.timeoutMs, 15_000), signal },
        );
        const scopes = Array.isArray(scope?.scopes) ? scope.scopes : [];
        appScope = scopes.find((entry) => entry?.profileId === config.profileId) ?? scopes[0] ?? null;
      } catch (error) {
        scopeError = errorPayload(error);
      }
      return {
        ok: true,
        capabilities: result.reply,
        appScope,
        ...(scopeError ? { scopeError } : {}),
      };
    },
    run: async ({ config, args, signal }) =>
      dispatchCommand(config, "computer", args.command, {
        taskCardId: args.taskCardId,
        stepId: args.stepId,
      }, signal),
    stop: async ({ config, args, signal }) => {
      const reason = optionalString(args.reason, "reason", 300) || "keel emergency stop";
      const result = await runStopctl(config, "stop", [`--reason=${reason}`, "--wait=0"], {
        timeoutMs: config.cuStopTimeoutMs,
        signal,
      });
      return { ok: true, ...result };
    },
  };
}

/** Test/embedding surface: the browser action handlers. */
export function createBrowserHandlers() {
  return browserHandlers();
}

/** Test/embedding surface: the computer action handlers. */
export function createComputerHandlers() {
  return computerHandlers();
}

/** Entry point for plugins/keel.browser-use/sidecar.mjs. */
export function runBrowserSidecar({ pluginId, version }) {
  runSidecar({
    pluginId,
    serverName: "keel-fde2e-browser-use",
    version,
    tool: BROWSER_TOOL,
    handlers: browserHandlers(),
    instructions:
      "The browser tool talks to the FDE2E Omni server configured by the host. " +
      "bind/status are read-only; run forwards one browser command; stop freezes the caller session's windows. " +
      "Omni owns executor routing, ownership and approval; a failure is returned verbatim, never as a fake success.",
  });
}

/** Entry point for plugins/keel.computer-use/sidecar.mjs. */
export function runComputerSidecar({ pluginId, version }) {
  runSidecar({
    pluginId,
    serverName: "keel-fde2e-computer-use",
    version,
    tool: COMPUTER_TOOL,
    handlers: computerHandlers(),
    instructions:
      "The computer tool talks to the FDE2E Omni server configured by the host. " +
      "run forwards one CU command from the closed 19-command set; stop is a LOCAL stopctl wrapper on the controlled machine. " +
      "Omni has no remote emergency stop; when the wrapper is not configured the tool refuses rather than claiming a stop.",
  });
}
