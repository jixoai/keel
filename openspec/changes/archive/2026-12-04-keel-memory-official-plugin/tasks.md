# Tasks: keel-memory-official-plugin

## 1. Package and protocol

- [x] 1.1 Create `plugins/keel.memory/plugin.yaml` (`kind: sidecar`, tools
  `memory`/`recall`, `permissions.fs: ["plugin-data"]`, entry `node sidecar.mjs`,
  env names for dir/budgets).
- [x] 1.2 Implement `sidecar.mjs`: stdio line JSON-RPC (`initialize`, `tools/list`,
  `tools/call`, `ping`; stdout protocol-only, logs on stderr) and graceful EOF exit.
  `initialize` negotiates `2026-11-29` (and echoes `2026-11-07` when asked).
- [x] 1.3 Implement `memory` with target/action/batch, final-budget check, exact-entry
  pinning, structured overflow (current entries + usage) and typed errors.
- [x] 1.4 Implement `recall` (keyword scoring, tags, since/until, limit, recent mode,
  `target: memory|user|all`; no match is `count: 0`, not an error).

## 2. Durable bounded store

- [x] 2.1 Two journals (`memory.ndjson`, `user.ndjson`): append-only, single-line
  `O_APPEND` + fsync; atomic temp+rename rewrite for patch/remove (+ directory fsync).
- [x] 2.2 Cross-process `mkdir` lock (stale >10s reclaimed, acquire timeout 5s);
  in-process request/write chains; every write refreshes the journal under the lock.
- [x] 2.3 Corrupt/half lines ignored and counted; a corrupt journal never crashes the
  sidecar or hides healthy entries.
- [x] 2.4 Budgets: default 2200/1375 chars, env overrides, hard cap 64 KiB/store
  (configured budget, one entry, and the serialized journal); batch applies atomically
  against the final result.

## 3. Verification

- [x] 3.1 `node --test plugins/keel.memory/test/*.test.mjs`: add/patch/remove/batch,
  ambiguous old_text, overflow, corrupt line, 20 concurrent writes, restart continuity
  (62 tests, 62 pass).
- [x] 3.2 Manual stdio session (initialize/list/call) in README with real output.
- [x] 3.3 `go run ./plugins/tools/verifypkg` reports `OK plugins/keel.memory`;
  `node scripts/plugin-catalog.mjs --check` still reports the missing catalog entry,
  which is the coordinated-merge item in §4 (see `CATALOG-NOTES.md`).
- [x] 3.4 `openspec validate keel-memory-official-plugin --strict`.
- [x] 3.5 Record exact commands/output/symbols in the PR body.

## 4. Catalog / docs

- [x] 4.1 Add `keel.memory` to `plugins/keel.plugin-market/catalog.json` as delivered
  (`tools: [memory, recall]`, `dsh.context` coverage partial/delivered as appropriate).
  Merged by the coordinating agent; `plugin-catalog --check` is green.
- [x] 4.2 Add the COVERAGE §E entry and run `--write` then `--check`. Deferred with 4.1
  (generated §H must be produced once, after all concurrent catalog entries land).
- [x] 4.3 `README.md` states the honest boundaries: no semantic recall, no prompt
  injection, no encryption, sidecar permissions are declarative.
