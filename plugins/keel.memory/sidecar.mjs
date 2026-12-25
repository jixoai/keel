#!/usr/bin/env node
// keel.memory sidecar: HarnessAgent-style memory tools over two durable,
// budgeted NDJSON journals.
//
// Wire protocol: the Keel external-provider gateway (internal/gateway), stdio
// newline-delimited JSON-RPC 2.0 — the same shape as keel.context-memory
// (`initialize`, `tools/list`, `tools/call`, notifications/cancelled, `close`),
// plus `ping`. One JSON frame per line on stdin/stdout; diagnostics go to
// stderr only, so the protocol stream stays clean.
//
// Storage (the process holds no session state: the journals are the only
// truth):
//
//   <datadir>/memory.ndjson   the agent's notes   (default budget 2200 chars)
//   <datadir>/user.ndjson     who the user is     (default budget 1375 chars)
//
// Each is an append-only NDJSON journal: an `add` appends one line with
// O_APPEND and fsync; a `patch`/`remove` rewrites the whole journal through a
// temp file + rename (atomic). A torn or corrupt line is ignored and counted on
// replay, never allowed to hide healthy entries.
//
// Data directory resolution (the journal never lives inside the package, so
// upgrading or uninstalling the package does not destroy the memory):
//
//   $KEEL_MEMORY_DIR                          (explicit override)
//   else <plugins root>/.data/keel.memory     (sibling of KEEL_PLUGIN_DIR)
//   else <cwd>/.data                          (standalone runs / README checks)
//
// Concurrency: requests are answered in arrival order (requestChain), writes
// are additionally serialized through a writeChain, and cross-process writers
// take an atomic `mkdir` lock (5s acquire timeout, >10s stale lock reclaimed).
// Every write refreshes the journal under that lock, so two sidecars appending
// to the same data directory cannot lose or overwrite each other's records.
//
// Runtime: Node >= 20. No dependencies. No network. No host secrets.

import process from "node:process";
import path from "node:path";
import fs from "node:fs/promises";
import { constants as fsConstants } from "node:fs";

const PROTOCOL_VERSION = "2026-11-29";
// Both gateway revisions are served: the older one predates trusted context and
// is otherwise identical for a tool provider, so a host pinned to it still
// activates. The handshake echoes the revision the client asked for when it is
// one we know, and answers with our latest otherwise (gateway rule: a provider
// that does not know the requested revision answers with its own latest).
const SUPPORTED_PROTOCOL_VERSIONS = ["2026-11-29", "2026-11-07"];
const SERVER_NAME = "keel-memory-sidecar";
const SERVER_VERSION = "1.0.0";

const PLUGIN_ID = process.env.KEEL_PLUGIN_ID || "keel.memory";
const PLUGIN_DIR = process.env.KEEL_PLUGIN_DIR || "";

const TARGETS = ["memory", "user"];
const DEFAULT_LIMITS = { memory: 2200, user: 1375 };
const HARD_STORE_CHARS = 64 * 1024; // one store's hard character ceiling
const HARD_STORE_BYTES = 64 * 1024; // one journal file's hard byte ceiling
const MAX_OPS = 32;
const MAX_TAGS = 32;
const MAX_TAG_LEN = 64;
const MAX_QUERY_LEN = 1000;
const DEFAULT_LIMIT = 10;
const MAX_LIMIT = 50;
const MAX_CONTENT = HARD_STORE_CHARS;
const LOCK_TIMEOUT_MS = 5000;
const LOCK_STALE_MS = 10000;
const EOF_DRAIN_MS = 8000;
const EPOCH = new Date(0).toISOString();

const log = (...args) => console.error(`[${PLUGIN_ID}]`, ...args);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// --- configuration ---------------------------------------------------------

function positiveIntEnv(name, fallback) {
  const raw = process.env[name];
  if (raw === undefined || raw === "") return fallback;
  const value = Number.parseInt(raw, 10);
  if (!Number.isFinite(value) || value <= 0) {
    log(`ignoring ${name}=${JSON.stringify(raw)} (want a positive integer); using ${fallback}`);
    return fallback;
  }
  if (value > HARD_STORE_CHARS) {
    log(`${name}=${value} exceeds the ${HARD_STORE_CHARS}-char hard ceiling; clamping`);
    return HARD_STORE_CHARS;
  }
  return value;
}

const LIMITS = {
  memory: positiveIntEnv("KEEL_MEMORY_MAX_CHARS", DEFAULT_LIMITS.memory),
  user: positiveIntEnv("KEEL_MEMORY_USER_MAX_CHARS", DEFAULT_LIMITS.user),
};

// --- storage ---------------------------------------------------------------

function resolveDataDir() {
  if (process.env.KEEL_MEMORY_DIR) return path.resolve(process.env.KEEL_MEMORY_DIR);
  if (PLUGIN_DIR) return path.join(path.dirname(path.resolve(PLUGIN_DIR)), ".data", PLUGIN_ID);
  return path.join(process.cwd(), ".data");
}

const DATA_DIR = resolveDataDir();
const LOCK = path.join(DATA_DIR, "write.lock");

function newStore(target) {
  return {
    target,
    file: path.join(DATA_DIR, `${target}.ndjson`),
    limit: LIMITS[target],
    entries: [],
    corruptLines: 0,
    sig: "unloaded",
  };
}

const STORES = { memory: newStore("memory"), user: newStore("user") };

let readyPromise = null;
let writeChain = Promise.resolve();

function ensureReady() {
  if (!readyPromise) readyPromise = loadStores();
  return readyPromise;
}

async function loadStores() {
  await fs.mkdir(DATA_DIR, { recursive: true });
  for (const store of Object.values(STORES)) await loadStore(store);
  log(
    `memory ready: ` +
      `memory ${STORES.memory.entries.length} entries (${usageOf(STORES.memory).chars}/${STORES.memory.limit} chars, ${STORES.memory.corruptLines} corrupt line(s)); ` +
      `user ${STORES.user.entries.length} entries (${usageOf(STORES.user).chars}/${STORES.user.limit} chars, ${STORES.user.corruptLines} corrupt line(s)); ` +
      `dir=${DATA_DIR}`,
  );
}

// readIfExists returns the journal bytes, or "" when no journal exists yet.
async function readIfExists(file) {
  try {
    return await fs.readFile(file, "utf8");
  } catch (error) {
    if (error.code === "ENOENT") return "";
    throw error;
  }
}

// signatureOf is the cheap change detector used to decide whether a journal
// must be re-read (another process appended or rewrote it).
async function signatureOf(file) {
  try {
    const info = await fs.stat(file);
    return `${info.mtimeMs}:${info.size}`;
  } catch (error) {
    if (error.code === "ENOENT") return "missing";
    throw error;
  }
}

// parseJournal turns one journal's bytes into live entries. A truncated line, a
// foreign record and a non-object all count as corrupt and are skipped; a
// duplicate id keeps the later record (the same rule a rewrite relies on).
function parseJournal(raw) {
  const entries = [];
  const indexById = new Map();
  let corruptLines = 0;
  for (const line of raw.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    let record;
    try {
      record = JSON.parse(trimmed);
    } catch {
      corruptLines += 1;
      continue;
    }
    if (!record || typeof record !== "object" || Array.isArray(record)) {
      corruptLines += 1;
      continue;
    }
    if (typeof record.id !== "string" || !record.id || typeof record.content !== "string") {
      corruptLines += 1;
      continue;
    }
    const entry = {
      id: record.id,
      content: record.content,
      tags: Array.isArray(record.tags) ? record.tags.filter((tag) => typeof tag === "string" && tag) : [],
      createdAt: typeof record.createdAt === "string" ? record.createdAt : EPOCH,
      updatedAt: typeof record.updatedAt === "string" ? record.updatedAt : typeof record.createdAt === "string" ? record.createdAt : EPOCH,
    };
    const at = indexById.get(entry.id);
    if (at !== undefined) entries[at] = entry;
    else {
      indexById.set(entry.id, entries.length);
      entries.push(entry);
    }
  }
  return { entries, corruptLines };
}

async function loadStore(store) {
  const sig = await signatureOf(store.file);
  const raw = await readIfExists(store.file);
  const parsed = parseJournal(raw);
  store.entries = parsed.entries;
  store.corruptLines = parsed.corruptLines;
  store.sig = sig;
}

// refreshStore re-reads one journal when its signature changed. Called before
// every write (under the cross-process lock) and before every read, so the
// in-memory copy never becomes the truth.
async function refreshStore(store) {
  const sig = await signatureOf(store.file);
  if (sig === store.sig) return false;
  const raw = await readIfExists(store.file);
  const parsed = parseJournal(raw);
  store.entries = parsed.entries;
  store.corruptLines = parsed.corruptLines;
  store.sig = sig;
  return true;
}

async function refreshAll() {
  await ensureReady();
  await Promise.all(Object.values(STORES).map((store) => refreshStore(store)));
}

function charCount(value) {
  return [...value].length;
}

function usageOf(store) {
  let chars = 0;
  for (const entry of store.entries) chars += charCount(entry.content);
  return { chars, limit: store.limit, percent: percentOf(chars, store.limit) };
}

function percentOf(chars, limit) {
  if (!limit) return 0;
  return Math.round((chars / limit) * 1000) / 10;
}

// --- cross-process lock ----------------------------------------------------

async function acquireLock() {
  const deadline = Date.now() + LOCK_TIMEOUT_MS;
  for (;;) {
    try {
      await fs.mkdir(LOCK);
      return;
    } catch (error) {
      if (error.code !== "EEXIST") throw error;
      // A crashed writer leaves the directory behind; break only a stale one.
      try {
        const info = await fs.stat(LOCK);
        if (Date.now() - info.mtimeMs > LOCK_STALE_MS) {
          await fs.rmdir(LOCK).catch(() => {});
          continue;
        }
      } catch {
        continue;
      }
      if (Date.now() > deadline) {
        throw Object.assign(new Error(`timed out waiting for the memory write lock at ${LOCK}`), {
          code: "storage_busy",
        });
      }
      await sleep(20);
    }
  }
}

async function releaseLock() {
  await fs.rmdir(LOCK).catch(() => {});
}

function serializeWrites(operation) {
  const next = writeChain.then(operation, operation);
  writeChain = next.catch(() => {});
  return next;
}

// --- journal writes -----------------------------------------------------

// needsLeadingNewline reports whether the journal ends with a byte that is not
// a newline (a torn crash line). The next append then starts on its own line,
// leaving the torn line to be counted as corrupt on replay.
async function needsLeadingNewline(file) {
  let handle;
  try {
    handle = await fs.open(file, "r");
    const info = await handle.stat();
    if (info.size === 0) return false;
    const { buffer } = await handle.read({ length: 1, position: info.size - 1 });
    return buffer.length > 0 && buffer[0] !== 0x0a;
  } catch (error) {
    if (error.code === "ENOENT") return false;
    throw error;
  } finally {
    if (handle) await handle.close().catch(() => {});
  }
}

function recordOf(entry) {
  return { v: 1, id: entry.id, content: entry.content, tags: entry.tags, createdAt: entry.createdAt, updatedAt: entry.updatedAt };
}

// appendNewEntries writes every new record in one O_APPEND write followed by
// fsync. A batch of adds is therefore one journal line run, not N round trips.
async function appendNewEntries(store, entries) {
  if (!entries.length) return;
  const lead = (await needsLeadingNewline(store.file)) ? "\n" : "";
  const payload = lead + entries.map((entry) => `${JSON.stringify(recordOf(entry))}\n`).join("");
  let handle;
  try {
    handle = await fs.open(store.file, fsConstants.O_WRONLY | fsConstants.O_APPEND | fsConstants.O_CREAT, 0o600);
    await handle.write(payload);
    await handle.sync();
  } finally {
    if (handle) await handle.close().catch(() => {});
  }
}

// rewriteStore atomically replaces the journal with the live entry set: write a
// temp file, fsync it, rename over the journal, fsync the directory. A crash
// leaves either the old journal or the new one, never a mix.
async function rewriteStore(store, entries) {
  const tmp = `${store.file}.${process.pid}.${Math.random().toString(36).slice(2, 8)}.tmp`;
  const content = entries.length ? `${entries.map((entry) => JSON.stringify(recordOf(entry))).join("\n")}\n` : "";
  let handle;
  try {
    handle = await fs.open(tmp, fsConstants.O_WRONLY | fsConstants.O_CREAT | fsConstants.O_EXCL, 0o600);
    if (content) await handle.write(content);
    await handle.sync();
  } catch (error) {
    if (handle) await handle.close().catch(() => {});
    await fs.rm(tmp, { force: true }).catch(() => {});
    throw error;
  }
  await handle.close();
  try {
    await fs.rename(tmp, store.file);
  } catch (error) {
    await fs.rm(tmp, { force: true }).catch(() => {});
    throw error;
  }
  await syncDir(DATA_DIR);
}

async function syncDir(dir) {
  let handle;
  try {
    handle = await fs.open(dir, "r");
    await handle.sync();
  } catch {
    // Directory fsync is best-effort: some platforms refuse to sync a directory
    // handle; the rename itself is still atomic.
  } finally {
    if (handle) await handle.close().catch(() => {});
  }
}

// --- typed errors ----------------------------------------------------------

function invalidArguments(message) {
  return Object.assign(new Error(message), { code: -32602 });
}

// ToolError is a semantic tool failure (ambiguous old_text, over budget, a
// storage problem). It becomes a tools/call result with isError: true and a
// structured body, not a JSON-RPC protocol error: the model must be able to
// read current_entries and fix its next call.
class ToolError extends Error {
  constructor(code, message, details = {}) {
    super(message);
    this.toolErrorCode = code;
    this.details = details;
  }
}

// --- argument validation ---------------------------------------------------

function requireObject(args) {
  if (!args || typeof args !== "object" || Array.isArray(args)) throw invalidArguments("arguments must be an object");
}

function validateTags(value, field) {
  if (value === undefined) return null;
  if (!Array.isArray(value)) throw invalidArguments(`${field} must be an array of strings`);
  if (value.length > MAX_TAGS) throw invalidArguments(`${field} must have at most ${MAX_TAGS} entries`);
  return [...new Set(value.map(normalizeTag).filter(Boolean))];
}

function normalizeTag(tag) {
  if (typeof tag !== "string") throw invalidArguments("each tag must be a string");
  return tag.trim().toLowerCase().slice(0, MAX_TAG_LEN);
}

function validateTimestamp(name, value) {
  if (value === undefined || value === null || value === "") return null;
  if (typeof value === "number") {
    if (!Number.isFinite(value)) throw invalidArguments(`${name} must be a finite epoch-millisecond number`);
    return new Date(value).toISOString();
  }
  if (typeof value === "string") {
    const parsed = Date.parse(value);
    if (!Number.isFinite(parsed)) throw invalidArguments(`${name} is not a parsable date: ${value}`);
    return new Date(parsed).toISOString();
  }
  throw invalidArguments(`${name} must be an ISO date string or epoch milliseconds`);
}

function validateLimit(value) {
  if (value === undefined) return DEFAULT_LIMIT;
  if (!Number.isInteger(value) || value < 1 || value > MAX_LIMIT) {
    throw invalidArguments(`limit must be an integer between 1 and ${MAX_LIMIT}`);
  }
  return value;
}

function validateTarget(value, { optional = false } = {}) {
  if (value === undefined || value === null) {
    if (optional) return "all";
    throw invalidArguments(`target is required ("memory" or "user")`);
  }
  if (value !== "memory" && value !== "user" && !(optional && value === "all")) {
    throw invalidArguments(`target must be "memory" or "user"${optional ? ' (or "all")' : ""}`);
  }
  return value;
}

function validateContent(value, action) {
  if (typeof value !== "string" || !value.trim()) {
    throw invalidArguments(`${action} requires content to be a non-empty string`);
  }
  if (charCount(value) > MAX_CONTENT) throw invalidArguments(`content must be at most ${MAX_CONTENT} characters`);
  return value;
}

function validateOldText(value, action) {
  if (typeof value !== "string" || !value) {
    throw invalidArguments(`${action} requires old_text to be a non-empty string`);
  }
  if (charCount(value) > MAX_CONTENT) throw invalidArguments(`old_text must be at most ${MAX_CONTENT} characters`);
  return value;
}

function normalizeOperation(raw, field) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw invalidArguments(`${field} must be an object`);
  const action = raw.action;
  if (action !== "add" && action !== "patch" && action !== "remove") {
    throw invalidArguments(`${field}.action must be "add", "patch" or "remove"`);
  }
  if (action === "add") {
    if (raw.old_text !== undefined) throw invalidArguments(`${field}.old_text is only for patch/remove`);
    return { action, content: validateContent(raw.content, "add"), tags: validateTags(raw.tags ?? [], `${field}.tags`) };
  }
  if (action === "patch") {
    return {
      action,
      content: validateContent(raw.content, "patch"),
      old_text: validateOldText(raw.old_text, "patch"),
      tags: validateTags(raw.tags, `${field}.tags`),
    };
  }
  if (raw.content !== undefined) throw invalidArguments(`${field}.content is not accepted by remove (it deletes the whole entry containing old_text)`);
  if (raw.tags !== undefined) throw invalidArguments(`${field}.tags is not accepted by remove`);
  return { action, old_text: validateOldText(raw.old_text, "remove") };
}

function memoryArguments(args) {
  requireObject(args);
  const target = validateTarget(args.target);
  if (args.operations !== undefined) {
    if (args.action !== undefined) throw invalidArguments("provide either action or operations, not both");
    if (!Array.isArray(args.operations)) throw invalidArguments("operations must be an array");
    if (!args.operations.length) throw invalidArguments("operations must not be empty");
    if (args.operations.length > MAX_OPS) throw invalidArguments(`operations must have at most ${MAX_OPS} entries`);
    return { target, operations: args.operations.map((operation, index) => normalizeOperation(operation, `operations[${index}]`)) };
  }
  if (args.operation !== undefined) throw invalidArguments("use operations (plural) for a batch");
  if (args.action === undefined) throw invalidArguments("action or operations is required");
  return { target, operations: [normalizeOperation(args, "arguments")] };
}

function recallArguments(args) {
  requireObject(args);
  const query = typeof args.query === "string" ? args.query.trim() : "";
  if (query.length > MAX_QUERY_LEN) throw invalidArguments(`query must be at most ${MAX_QUERY_LEN} characters`);
  const tags = validateTags(args.tags ?? [], "tags") ?? [];
  const since = validateTimestamp("since", args.since);
  const until = validateTimestamp("until", args.until);
  if (since && until && since > until) throw invalidArguments("since must not be after until");
  const mode = args.mode === undefined ? "keyword" : args.mode;
  if (mode !== "keyword" && mode !== "recent") throw invalidArguments('mode must be "keyword" or "recent"');
  return {
    query,
    tags,
    since,
    until,
    mode,
    limit: validateLimit(args.limit),
    target: validateTarget(args.target, { optional: true }),
  };
}

// --- the memory store operations -----------------------------------------

function newID(target, now) {
  const prefix = target === "user" ? "usr" : "mem";
  const random = Math.random().toString(36).slice(2, 8);
  return `${prefix}_${now.getTime().toString(36)}_${random}`;
}

function countOccurrences(haystack, needle) {
  let count = 0;
  let at = 0;
  for (;;) {
    at = haystack.indexOf(needle, at);
    if (at === -1) return count;
    count += 1;
    at += needle.length;
  }
}

// locateEntry pins exactly one entry by old_text. Zero matches is `not_found`;
// more than one matching entry, or more than one occurrence inside one entry,
// is `ambiguous_old_text`. Both are refused with the current entries.
function locateEntry(entries, oldText) {
  const matches = [];
  let total = 0;
  entries.forEach((entry, index) => {
    const occurrences = countOccurrences(entry.content, oldText);
    if (occurrences > 0) {
      matches.push({ index, id: entry.id, occurrences });
      total += occurrences;
    }
  });
  if (!matches.length) return { ok: false, reason: "old_text_not_found" };
  if (matches.length > 1) return { ok: false, reason: "ambiguous_old_text", matches, total };
  if (matches[0].occurrences > 1) return { ok: false, reason: "ambiguous_old_text", matches, total };
  return { ok: true, index: matches[0].index };
}

function replaceFirst(haystack, needle, replacement) {
  const at = haystack.indexOf(needle);
  return haystack.slice(0, at) + replacement + haystack.slice(at + needle.length);
}

// applyOperations works on a copy of the store's entries. A batch sees its own
// earlier operations, so add→patch and add→remove compose in one call.
function applyOperations(store, operations) {
  const entries = store.entries.slice();
  const applied = [];
  const newEntries = [];
  let destructive = false;
  const now = new Date();
  const nowISO = now.toISOString();

  for (const operation of operations) {
    if (operation.action === "add") {
      const entry = {
        id: newID(store.target, now),
        content: operation.content,
        tags: operation.tags ?? [],
        createdAt: nowISO,
        updatedAt: nowISO,
      };
      entries.push(entry);
      newEntries.push(entry);
      applied.push({ action: "add", id: entry.id });
      continue;
    }
    const located = locateEntry(entries, operation.old_text);
    if (!located.ok) {
      throw new ToolError(located.reason, describeLocateFailure(located, operation.old_text), {
        old_text: operation.old_text,
        entries: store.entries,
        usage: usageOf(store),
        ...(located.matches ? { matches: located.matches, occurrences: located.total } : {}),
      });
    }
    if (operation.action === "patch") {
      const entry = entries[located.index];
      const next = {
        ...entry,
        content: replaceFirst(entry.content, operation.old_text, operation.content),
        tags: operation.tags ?? entry.tags,
        updatedAt: nowISO,
      };
      entries[located.index] = next;
      destructive = true;
      applied.push({ action: "patch", id: entry.id });
      continue;
    }
    // remove: the whole entry that contains old_text goes away.
    const [removed] = entries.splice(located.index, 1);
    destructive = true;
    applied.push({ action: "remove", id: removed.id });
  }
  return { entries, newEntries, applied, destructive };
}

function describeLocateFailure(located, oldText) {
  const quoted = JSON.stringify(oldText.length > 160 ? `${oldText.slice(0, 159)}…` : oldText);
  if (located.reason === "old_text_not_found") {
    return `old_text ${quoted} does not occur in any entry; nothing was written.`;
  }
  return `old_text ${quoted} is ambiguous (${located.matches.length} matching entr${located.matches.length === 1 ? "y" : "ies"}, ${located.total} occurrence(s)); make it unique or use a longer span. Nothing was written.`;
}

function checkStoreLimits(store, entries) {
  let chars = 0;
  for (const entry of entries) chars += charCount(entry.content);
  if (chars > store.limit) {
    throw new ToolError("budget_exceeded", `the target "${store.target}" would use ${chars}/${store.limit} characters; nothing was written.`, {
      entries: store.entries,
      usage: usageOf(store),
      projected_usage: { chars, limit: store.limit, percent: percentOf(chars, store.limit) },
    });
  }
  const bytes = entries.length ? Buffer.byteLength(`${entries.map((entry) => JSON.stringify(recordOf(entry))).join("\n")}\n`, "utf8") : 0;
  if (bytes > HARD_STORE_BYTES) {
    throw new ToolError("store_full", `the target "${store.target}" would store ${bytes} bytes, above the ${HARD_STORE_BYTES}-byte hard ceiling; nothing was written`, {
      entries: store.entries,
      usage: usageOf(store),
      projected_bytes: bytes,
      hard_limit_bytes: HARD_STORE_BYTES,
    });
  }
}

// memory applies one atomic call: validate (done by the caller), refresh the
// journal under the lock, apply the whole batch to the final result, enforce
// the budget on that result, then persist once.
async function memory(args) {
  const { target, operations } = memoryArguments(args);
  const store = STORES[target];
  await ensureReady();

  return serializeWrites(async () => {
    try {
      await acquireLock();
    } catch (error) {
      // A live writer holds the lock: the call cannot be applied safely, so it
      // is refused as a fixable tool error (the model sees the current store),
      // never allowed to proceed without the lock. The unlocked read is safe
      // because the journal is only ever replaced by an atomic rename.
      await refreshStore(store).catch(() => {});
      throw new ToolError(error?.code ?? "storage_error", error?.message || String(error), {
        entries: store.entries,
        usage: usageOf(store),
      });
    }
    try {
      await refreshStore(store);
      const outcome = applyOperations(store, operations);
      checkStoreLimits(store, outcome.entries);
      if (outcome.destructive) await rewriteStore(store, outcome.entries);
      else if (outcome.newEntries.length) await appendNewEntries(store, outcome.newEntries);
      store.entries = outcome.entries;
      store.sig = await signatureOf(store.file);
      const usage = usageOf(store);
      return {
        success: true,
        target,
        applied: outcome.applied,
        entries: outcome.entries.map(publicEntry),
        usage,
        total: outcome.entries.length,
        store: { path: store.file, entries: outcome.entries.length, corruptLines: store.corruptLines },
      };
    } finally {
      await releaseLock();
    }
  });
}

function publicEntry(entry) {
  return { id: entry.id, content: entry.content, tags: entry.tags, createdAt: entry.createdAt, updatedAt: entry.updatedAt };
}

// --- recall ----------------------------------------------------------------

function tokenize(value) {
  return [...new Set((value.toLowerCase().match(/[\p{L}\p{N}][\p{L}\p{N}_-]*/gu) || []).filter((token) => token.length > 1))];
}

function matchesFilters(entry, { tags, since, until }) {
  if (since && entry.createdAt < since) return false;
  if (until && entry.createdAt > until) return false;
  if (tags.length) {
    const have = new Set(entry.tags);
    for (const tag of tags) if (!have.has(tag)) return false;
  }
  return true;
}

function scoreEntry(entry, tokens) {
  if (!tokens.length) return 0;
  const body = entry.content.toLowerCase();
  const tags = new Set(entry.tags);
  let score = 0;
  for (const token of tokens) {
    if (tags.has(token)) score += 3; // a tag hit outweighs a body hit
    if (body.includes(token)) score += 1;
  }
  return score;
}

async function recall(args) {
  const parsed = recallArguments(args);
  await refreshAll();
  const scopedTargets = parsed.target === "all" ? TARGETS : [parsed.target];
  const tokens = parsed.mode === "recent" ? [] : tokenize(parsed.query);
  const scored = [];
  for (const target of scopedTargets) {
    const store = STORES[target];
    for (const entry of store.entries) {
      if (!matchesFilters(entry, parsed)) continue;
      const score = scoreEntry(entry, tokens);
      if (tokens.length && score === 0) continue;
      scored.push({ target, entry, score });
    }
  }
  scored.sort((left, right) => {
    if (right.score !== left.score) return right.score - left.score;
    return right.entry.createdAt.localeCompare(left.entry.createdAt);
  });
  const matches = scored.slice(0, parsed.limit).map(({ target, entry, score }) => ({ target, ...publicEntry(entry), score }));
  const stores = {};
  for (const target of TARGETS) {
    const store = STORES[target];
    stores[target] = { path: store.file, entries: store.entries.length, corruptLines: store.corruptLines, usage: usageOf(store) };
  }
  return {
    query: parsed.query,
    mode: parsed.mode,
    tokens,
    filters: { tags: parsed.tags, since: parsed.since, until: parsed.until, target: parsed.target },
    count: matches.length,
    totalMatches: scored.length,
    totalEntries: STORES.memory.entries.length + STORES.user.entries.length,
    entries: matches,
    stores,
  };
}

// --- rendering -------------------------------------------------------------

function renderEntryLine(entry) {
  const tags = entry.tags && entry.tags.length ? ` [${entry.tags.join(", ")}]` : "";
  const text = entry.content.length > 240 ? `${entry.content.slice(0, 239)}…` : entry.content;
  return `- ${entry.createdAt} ${entry.id}${tags}: ${text}`;
}

function renderMemory(result) {
  const applied = result.applied.map((item) => `${item.action} ${item.id}`).join(", ");
  const percent = `${result.usage.percent}%`;
  const head = `memory (${result.target}) updated: ${applied}; ${result.total} entr${result.total === 1 ? "y" : "ies"}, ${result.usage.chars}/${result.usage.limit} chars (${percent}).`;
  return [head, ...result.entries.map(renderEntryLine)].join("\n");
}

function renderMemoryError(target, error, details) {
  const current = details && Array.isArray(details.entries) ? details.entries : [];
  const usage = details && details.usage ? ` (${details.usage.chars}/${details.usage.limit} chars, ${details.usage.percent}%)` : "";
  const head = `memory (${target}) rejected (${error.code}): ${error.message} Current entries${usage}:`;
  return [head, ...current.map(renderEntryLine)].join("\n");
}

function renderRecall(result) {
  if (!result.count) {
    return `no memory matched (query=${JSON.stringify(result.query)}, mode=${result.mode}, target=${result.filters.target}); the stores hold ${result.totalEntries} entr${result.totalEntries === 1 ? "y" : "ies"}.`;
  }
  const lines = [`${result.count} of ${result.totalMatches} matching memories (stores hold ${result.totalEntries}):`];
  for (const entry of result.entries) {
    lines.push(`- [${entry.target}] ${entry.createdAt} ${entry.id}${entry.tags.length ? ` [${entry.tags.join(", ")}]` : ""} score=${entry.score}: ${entry.content.length > 240 ? `${entry.content.slice(0, 239)}…` : entry.content}`);
  }
  return lines.join("\n");
}

async function callTool(name, args) {
  if (name === "memory") {
    const result = await memory(args);
    return { text: renderMemory(result), structuredContent: result };
  }
  if (name === "recall") {
    const result = await recall(args);
    return { text: renderRecall(result), structuredContent: result };
  }
  throw invalidArguments(`no such tool: ${name}`);
}

// --- protocol loop ---------------------------------------------------------

const TOOLS = [
  {
    name: "memory",
    title: "Memory",
    description:
      "Add, patch or remove durable facts. target=memory holds the agent's own notes, target=user holds who the user is. One call is atomic: a batch is checked against the character budget on the final result, so it can prune stale entries and add new ones together. patch/remove pin exactly one entry by old_text; an ambiguous span is refused with the current entries and no write.",
    inputSchema: {
      type: "object",
      properties: {
        target: { type: "string", enum: ["memory", "user"], description: "Which journal: the agent's notes (memory) or the user profile (user)." },
        action: { type: "string", enum: ["add", "patch", "remove"], description: "Single operation; use operations for a batch (not both)." },
        content: { type: "string", description: "add/patch: the new text (non-empty)." },
        old_text: { type: "string", description: "patch/remove: the exact span that selects one entry (must occur exactly once in that entry and in no other entry)." },
        tags: {
          type: "array",
          items: { type: "string", maxLength: MAX_TAG_LEN },
          maxItems: MAX_TAGS,
          description: "Optional tags for add (and replacement tags for patch), lowercase-normalized; recall scores tag hits above body hits.",
        },
        operations: {
          type: "array",
          maxItems: MAX_OPS,
          description: "Batch applied atomically in order against the final budget.",
          items: {
            type: "object",
            properties: {
              action: { type: "string", enum: ["add", "patch", "remove"] },
              content: { type: "string" },
              old_text: { type: "string" },
              tags: { type: "array", items: { type: "string" } },
            },
            required: ["action"],
            additionalProperties: false,
          },
        },
      },
      required: ["target"],
      additionalProperties: false,
    },
  },
  {
    name: "recall",
    title: "Recall",
    description:
      "Search the memory and/or user journals by keyword, tags and time window. Keyword mode scores token hits (a tag hit weighs 3x a body hit); recent mode returns the newest entries. No match is count: 0, not an error.",
    inputSchema: {
      type: "object",
      properties: {
        query: { type: "string", description: "Keyword query; empty matches everything (use mode=recent for newest first)." },
        tags: { type: "array", items: { type: "string" }, description: "Only entries carrying all of these tags." },
        since: { type: ["string", "number"], description: "Inclusive lower bound (ISO 8601 or epoch ms)." },
        until: { type: ["string", "number"], description: "Inclusive upper bound (ISO 8601 or epoch ms)." },
        mode: { type: "string", enum: ["keyword", "recent"], description: "keyword (default) or recent." },
        limit: { type: "integer", minimum: 1, maximum: MAX_LIMIT, description: `Max entries (default ${DEFAULT_LIMIT}, max ${MAX_LIMIT}).` },
        target: { type: "string", enum: ["memory", "user", "all"], description: "Search one journal or both (default all)." },
      },
      additionalProperties: false,
    },
  },
];

const inflight = new Map();
const cancelled = new Set();
let pending = 0;
let requestChain = Promise.resolve();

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

function idKey(id) {
  return typeof id === "string" ? `s:${id}` : `n:${JSON.stringify(id)}`;
}

function initializeResult(message) {
  const requested = message?.params?.protocolVersion;
  const negotiated = SUPPORTED_PROTOCOL_VERSIONS.includes(requested) ? requested : PROTOCOL_VERSION;
  return {
    protocolVersion: negotiated,
    capabilities: { tools: { listChanged: false } },
    serverInfo: { name: SERVER_NAME, version: SERVER_VERSION },
    provider: { type: "tool_provider" },
    instructions:
      "memory/recall keep durable facts in two local journals (the agent's notes and the user profile). Nothing leaves this machine. One memory call is atomic and budgeted on the final result; patch/remove pin exactly one entry by old_text.",
  };
}

async function routeRequest(message) {
  const { id, method, params } = message;
  // Cancellation is the MCP request-lifecycle notification and applies to any
  // request kind, not just tools/call (the gateway cancels by JSON-RPC id).
  if (cancelled.delete(idKey(id))) {
    replyError(id, -32002, "the request was canceled");
    return;
  }
  if (method === "initialize") {
    reply(id, initializeResult(message));
    return;
  }
  if (method === "tools/list") {
    reply(id, { tools: TOOLS });
    return;
  }
  if (method === "ping") {
    reply(id, {});
    return;
  }
  if (method === "tools/call") {
    const call = params && typeof params === "object" ? params : {};
    if (typeof call.name !== "string" || !call.name) {
      replyError(id, -32602, "tools/call params.name is required");
      return;
    }
    if (cancelled.delete(idKey(id))) {
      replyError(id, -32002, "the request was canceled");
      return;
    }
    const controller = new AbortController();
    inflight.set(idKey(id), controller);
    try {
      const result = await callTool(call.name, call.arguments ?? {});
      reply(id, { content: [{ type: "text", text: result.text }], structuredContent: result.structuredContent });
    } catch (error) {
      if (error?.code === -32602) {
        replyError(id, -32602, error.message);
      } else if (error?.toolErrorCode) {
        // A semantic failure the model can fix: entries and usage travel with
        // the error so the next call is informed, not a blind retry.
        const target = call.arguments?.target ?? "memory";
        const payload = {
          success: false,
          target,
          error: {
            code: error.toolErrorCode,
            message: error.message,
            ...(error.details?.old_text !== undefined ? { old_text: error.details.old_text } : {}),
          },
          current_entries: error.details?.entries ?? [],
          usage: error.details?.usage ?? null,
          ...(error.details?.projected_usage ? { projected_usage: error.details.projected_usage } : {}),
          ...(error.details?.matches ? { matches: error.details.matches } : {}),
          ...(error.details?.projected_bytes ? { projected_bytes: error.details.projected_bytes, hard_limit_bytes: error.details.hard_limit_bytes } : {}),
        };
        reply(id, {
          content: [{ type: "text", text: renderMemoryError(payload.target, payload.error, error.details) }],
          structuredContent: payload,
          isError: true,
        });
      } else {
        reply(id, {
          content: [{ type: "text", text: `memory failed: ${error?.message || String(error)}` }],
          structuredContent: { success: false, error: { code: error?.code ?? "storage_error", message: error?.message || String(error) } },
          isError: true,
        });
      }
    } finally {
      inflight.delete(idKey(id));
    }
    return;
  }
  replyError(id, -32601, `no such method: ${method}`);
}

function handleNotification(message) {
  if (message.method === "notifications/cancelled") {
    const target = message.params?.requestId;
    const key = idKey(target);
    const controller = inflight.get(key);
    if (controller) controller.abort();
    else cancelled.add(key); // queued but not started yet
    return;
  }
  if (message.method === "close") {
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
  // Requests are answered in arrival order: a memory write must be visible to
  // a recall the caller sent after it, even when the connection pipelines.
  pending += 1;
  const run = () =>
    routeRequest(message)
      .catch((error) => {
        log("request failed:", error?.stack || String(error));
        replyError(message.id, -32603, error?.message || String(error));
      })
      .finally(() => {
        pending -= 1;
      });
  requestChain = requestChain.then(run, run);
}

async function main() {
  await ensureReady();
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
  const deadline = Date.now() + EOF_DRAIN_MS;
  while (pending > 0 && Date.now() < deadline) await sleep(25);
  process.exit(0);
}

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
