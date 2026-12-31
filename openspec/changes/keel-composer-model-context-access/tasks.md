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
      `ask`) in SQLite tenant migration v35
      (`internal/store/sqliteadapter/schema_v35.go`, `tenantSpec.version = 35`,
      `requiredColumns` in `internal/store/ready.go`); SQLite is the only engine
      (#749), so no PostgreSQL DDL.
- [x] 2.2 Store API: `GetSessionAccessMode`, `SetSessionAccessMode`,
      `TransitionSessionAccessMode` (returns the exact before/after pair read
      and written in one transaction); inheritance in
      `CreateSessionLikeParent` / `CreateSpawnedSession` written in the same
      INSERT as the child row (never a separate inheriting write);
      `internal/accessmode` leaf package owns the vocabulary + `ModeOf` safe
      default (with fail-closed tests).
- [x] 2.3 HTTP: `PATCH /v1/sessions/{id}/access-mode` (session.write, session
      resource) in `internal/httpapi`; **human-only** (bot/service key → 403
      `machine_principal_forbidden`, anonymous → 401, unwired access surface →
      503 `access_unwired`); `accessgate` matrix row + session metadata
      classification (frozen session keeps its policy); `GET /v1/sessions/{id}`
      returns `accessMode`; audit `session.access_mode` is fail-closed (write
      failure rolls the mode back → 500 `audit_failed`) and records actor
      kind/bot id/key id.
- [x] 2.4 Enforcement: `hostexecguardian.Transport.Decide` consults the
      authority session's access mode (`full` → allow; `auto` → auto-allow
      non-destructive file actions only; `ask` → today); `sandboxguardian`
      (`full` / `auto` non-destructive file read); MCP approval gate
      (`cmd/keel/mcp_approval.go`) consults the run session's mode (`full` →
      allow without a question; `auto`/`ask` → human decision). Every
      auto-allow is recorded as a completed allow provenance row
      (`RecordAutoAllow`, `Status=answered`, `OptionID=allow`,
      `Actor="access_mode"`, `Channel="mode"`, no open decision row), listed by
      `GET /v1/sessions/{id}/approvals` with `autoAllowed:true`, and the
      auto-allow is fail-closed when the provenance seam is missing or its
      write fails.
- [x] 2.5 Tests: store SQLite round-trip + inheritance (spawned/fork) +
      transition before/after + tenant boundary; httpapi tests through the real
      accessgate + principal context (human 200, bot/service 403
      machine_principal_forbidden, zero-grant human 403 forbidden, foreign
      tenant refused, missing/unwired access surface, audit-failure rollback,
      frozen session); hostexecguardian/sandboxguardian mode tests (full allows
      without a decision, deny rule wins in full, auto asks, provenance
      fail-closed); mcpApprovalGate mode tests (`full` allows with completed
      provenance, fail-closed without provenance, `ask`/`auto` asks); approvals
      API lists/gets auto-allow provenance; `gofmt`, `go vet`, targeted
      `go test`.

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
      port free after; Chromium closed. The summary pins the commit, dirty
      state, built asset hashes and notes the fixture-only transport.
- [x] 5.2 Commit explicit paths, push branch, open PR (Refs #745), no merge.
- [x] 5.3 Independent review required (project forbids Codex; reviewer subagent).

## Review gates

- [x] P0/P1 clear in this change's own scope; residuals named in the PR.
      Review 1 (verdict on 76c41855d): P0-1 human-only PATCH, P1-1 true context
      tokens, P1-2 completed auto-allow provenance + fail-closed, P2/P3 fixed in
      57fb0e1da/4a599b08f/42d819dee/a99c28d92.
      Review 2 (delta on a99c28d92): P1 summary expectation fixed in 5e199e93b;
      P2 atomic mode+audit transition (one tenant transaction, no compensating
      rollback); P3 MCP open-human-question fail-closed in RecordAutoAllow;
      P2 preview-canvas registry load guarded + in-flight deduped; evidence
      recaptured on a clean committed tree; #757 rebase pending reviewer's
      go-ahead.
