# Proposal: keel-memory-official-plugin

## Why

Keel's delivered `keel.context-memory` sidecar only offers `remember` + `recall`. It is
useful for a flat note log, but it lacks the durable-fact tool design that HarnessAgent
has proven in production:

- two scopes (`memory` = the agent's notes, `user` = who the user is);
- one atomic `memory` call with `add` / `patch` / `remove` or a batch `operations` list;
- a character budget checked on the FINAL result, so a batch can prune stale entries
  and add new facts in one call;
- exact-entry pinning for `patch`/`remove` (old text selects one entry; no ambiguous
  rewrites);
- structured overflow responses that show the current entries so the model can fix
  the call instead of retrying blindly.

Keel's architecture requires the implementation to stay stateless (the process can be
killed and restarted), low-memory (bounded journals, no whole-store growth), and
durable (facts survive restarts). A sidecar with a bounded append-only journal and
atomic rewrite meets those constraints without touching the kernel.

## What Changes

- Add `plugins/keel.memory/` as a new official `kind: sidecar` plugin (zero-dependency
  Node ESM, same stdio JSON-RPC protocol as `keel.context-memory`).
- Tools:
  - `memory`: `{target:"memory"|"user", action?:add|patch|remove, content?, old_text?,
    operations?}` with batch atomicity and final-budget checking.
  - `recall`: keyword/tag/time-window retrieval (reuses the context-memory semantics,
    but over the two stores).
- Storage:
  - `<datadir>/memory.ndjson` and `<datadir>/user.ndjson` (append-only; atomic rewrite
    for patch/remove; fsync; count/isolate corrupt lines).
  - Data dir resolution: `KEEL_MEMORY_DIR` > `<plugins root>/.data/keel.memory` > `<cwd>/.data`.
  - Default budgets: 2200 chars for `memory`, 1375 for `user` (HarnessAgent defaults),
    overridable by env; hard cap 64 KiB/store.
- Concurrency: in-process request chain + cross-process `mkdir` lock + `O_APPEND`
  single-line writes, same pattern as `keel.context-memory`.
- Documentation and machine-readable extensibility (`README.md`, `EXTENSIBILITY.md`,
  `extensibility.json`) and a `node:test` sidecar suite (add/patch/remove/batch,
  overflow, ambiguity, corruption, concurrent writes, restart).
- Catalog: add `keel.memory` as delivered with tools `memory`/`recall`; keep
  `keel.context-memory` for the simple remember/recall surface.

Non-goals: vector/semantic recall, automatic system-prompt injection from a sidecar
(the host prompt-injection capability is a separate contract), deletion/compaction
policy beyond the configured budget, encryption at rest.

## Capabilities

### New Capabilities

- `memory-plugin`: the official memory tool surface, budget/atomicity semantics and
  durable journal contract.

### Modified Capabilities

None.

## Impact

- New plugin package `plugins/keel.memory/`; catalog/COVERAGE updates; no Go kernel,
  host protocol or schema change.
- Omni v2 pins the contribution branch and enables `keel.memory` in its pack.
- The plugin deliberately does not read host secrets, does not use the network, and
  only writes its own data directory.
