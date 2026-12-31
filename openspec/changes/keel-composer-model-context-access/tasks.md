# Tasks: keel-composer-model-context-access (#745)

## 0. Investigation (done before implementation)

- [x] Read issue #745; verify header chip (`web/App.tsx:355-370`), composer
      dock (`composer-weight.tsx` `ComposerFooter`), picker
      (`model-picker-weight.tsx`), `ModelView.properties.contextWindow`.
- [x] Trace real context usage: `internal/agent/runner.go` `RunSummary.Context`
      (`tokens` = last provider request's input size at `:1574`), emitted in
      `run.finished` (`worker.go:540-552`), validation in
      `internal/kernel/validate.go:483-560`; chat-surface `parseRunFinished`
      does not carry it yet.
- [x] Trace approval surfaces: decision broker / `approve` plugin, MCP
      destructive approval (`cmd/keel/mcp_approval.go`), sandbox guardian
      (`internal/sandboxguardian`), session bash host-exec guardian
      (`internal/hostexecguardian`). No per-session mode exists today.

## 1. OpenSpec

- [x] Create this change (proposal + tasks + specs deltas) and validate
      `openspec validate keel-composer-model-context-access --strict`.

## 2. Backend: session access mode contract

- [x] 2.1 Store: `sessions.access_mode` column (`ask|auto|full`, default
      `ask`) in `internal/store/schema.sql` (PG `ADD COLUMN IF NOT EXISTS`) and
      SQLite tenant migration v35 (`internal/store/sqliteadapter/schema_v35.go`,
      `tenantSpec.version = 35`). Add `requiredColumns` entry if the readiness
      contract lists session columns.
- [x] 2.2 Store API: `GetSessionAccessMode`, `SetSessionAccessMode` (returns
      changed); inheritance in `CreateSessionLikeParent` / `CreateSpawnedSession`
      (child starts at the parent's mode); `internal/accessmode` leaf package
      owns the vocabulary + `ModeOf` safe default.
- [x] 2.3 HTTP: `PATCH /v1/sessions/{id}/access-mode` (session.write, session
      resource) in `internal/httpapi`; `accessgate` matrix row + session
      metadata classification (frozen session keeps its policy); `GET
      /v1/sessions/{id}` returns `accessMode`; audit `session.access_mode`.
- [x] 2.4 Enforcement: `hostexecguardian.Transport.Decide` consults the
      authority session's access mode (`full` → allow; `auto` → auto-allow
      non-destructive file actions only; `ask` → today); `sandboxguardian`
      (`full` / `auto` non-destructive file read); MCP approval gate
      (`cmd/keel/mcp_approval.go`) consults the run session's mode (`full` →
      allow without a question; `auto`/`ask` → human decision). Audit every
      auto-allow with `Actor="access_mode"` and `Channel="mode"`.
- [x] 2.5 Tests: store SQLite round-trip + inheritance + tenant boundary;
      httpapi PATCH/session view round-trip + invalid value 400 + frozen/unfrozen;
      hostexecguardian mode tests (full allows without a decision, auto asks);
      sandboxguardian mode tests (full allows command, auto allows read but asks
      for write); mcpApprovalGate mode tests (`full` allows, `ask`/`auto` asks).
      `gofmt`, `go vet`, targeted `go test`.

## 3. Chat-surface: carry real context tokens

- [x] 3.1 `packages/chat-surface/src/events.ts` `ParsedRunFinished.contextTokens`
      (from `p.context.tokens`, fallback `tokens.context`); `types.ts`
      `RunSummary.contextTokens?: number`; `projection.ts` copies it; also the
      completed answer's own usage context tokens (`WorkSegment.contextTokens`,
      input + output + cache read + cache write, error/aborted excluded) as the
      honest fallback.
- [x] 3.2 Tests in `packages/chat-surface/test`.

## 4. Frontend: composer dock controls

- [x] 4.1 Header: remove `SessionModelChip` from `WorkspaceHeaderActions`
      (`web/App.tsx`); single-column subtitle keeps the model line.
- [x] 4.2 Composer model control (`composer-model-chip`, `ComposerModelControl`
      in `model-picker-weight.tsx`) opened from `composer-dock-controls-weight.tsx`
      (`openModelPicker()`); picker dialog unchanged; palette entry stays.
- [x] 4.3 Context capacity readout (`composer-context`, `composer-context-meter`,
      `composer-context-value`, `composer-context-percent`, `composer-context-remaining`):
      used = latest turn `runSummary.contextTokens` (else the answer's usage
      tokens), window = effective model `contextWindow`; `—` when unknown; kit
      `Progress`.
- [x] 4.4 Access-mode control (`composer-access-mode` + `composer-access-mode-{full,auto,ask}`)
      driven by a new pure machine + `createDerivedController`;
      `store.sessionAccessMode()` loaded from `GET /v1/sessions/{id}`, written
      via `PATCH`; fixture transport mirrors the write; read-only, loading,
      saving, error and unsupported faces.
- [x] 4.5 New Weight machines + manifest entries + tests (`manifest.test.ts`,
      `per-weight.machine.test.ts`, `weights.tui.test.tsx`,
      `weights.harness.tsx`); `gen-weight-registry` / renderers checks.
- [x] 4.6 i18n zh-CN + en keys with parity; update TUI/web tests that asserted
      the header chip; `store.access-mode.test.ts` pins the store contract.
- [x] 4.7 Gates: `nsh check`, targeted `nsh test --target tui`,
      `nsh test --target web src/screens/conversation.web.test.tsx`, node lints
      (composition/doctrine/size/icon/imports/alignment/table/i18n/registry/
      renderers/pages-coverage/citations), `git diff --check`.

## 5. Evidence and delivery

- [x] 5.1 Packaged web build; `evidence/capture.mjs` + `summary.json` +
      `report.html` + `shots/` (1280 dark/light, 390 dark, 768 busy, picker
      from composer, access menu open + 完全访问 selected); server closed and
      port free after; Chromium closed.
- [x] 5.2 Commit explicit paths, push branch, open PR (Refs #745), no merge.
- [x] 5.3 Independent review required (project forbids Codex; reviewer subagent).

## Review gates

- [ ] P0/P1 clear in this change's own scope; residuals named in the PR.
