# Tasks: keel-decision-sensitive

## 1. Server contract

- [x] 1.1 `harnessext.OpenDecisionRequest` / `Decision` / `DecisionRow` gain
  `Sensitive bool` (wire `sensitive`, default false); `rowToDecision` and the
  `Open` conflict identity carry it.
- [x] 1.2 `decisionDoc` persists `sensitive`; encode/decode round-trips it with
  no schema migration.
- [x] 1.3 HTTP `POST /v1/sessions/{id}/decisions` accepts `sensitive` and the
  generic `Decision` JSON carries it on open/get/list/deadline.
- [x] 1.4 The decision stream repeats `sensitive` top-level on every
  `decision.*` frame; the snapshot carries it through the embedded decision.

## 2. Sources

- [x] 2.1 `approve` accepts optional `sensitive: true` (schema + argument) and
  writes it onto the opened decision without touching `allowFreeText`.
- [x] 2.2 MCP elicitation reads `format` / `writeOnly` from the projected
  free-text property only; `format: "password"` or `writeOnly: true` sets the
  marker, nothing else does (never kind/name/prompt).
- [x] 2.3 Elicitation URL mode and enum-only schemas stay non-sensitive.

## 3. Client contract

- [x] 3.1 `packages/chat-surface`: `DecisionView.sensitive?` and
  `ParsedDecision.sensitive?`; parse only an explicit `true`; the projection
  preserves it on the open row and row updates.
- [x] 3.2 `web/src/data/http.ts` maps `sensitive` from the wire row;
  `web/src/data/store.ts` includes it in the synthesized decision payload.
- [x] 3.3 A missing/false marker behaves as false (plain input); no client
  kind/name/prompt heuristics anywhere.

## 4. Masked input and leak prevention

- [x] 4.1 `ApprovalCard` renders a masked input when `sensitive === true` and
  a plain input otherwise.
- [x] 4.2 An accessible show/hide toggle (stable test id, `显示输入` /
  `隐藏输入`) controls the mask.
- [x] 4.3 A sensitive answer body never enters DOM/terminal text, a notice, a
  log or localStorage; the answered chip omits it.
- [x] 4.4 Submit clears the local draft and re-arms the mask.

## 5. Tests

- [x] 5.1 SQLite: sensitive marker survives a broker restart; default stays
  false.
- [x] 5.2 PostgreSQL: same round-trip on the real store (skips without
  `KEEL_TEST_DSN`).
- [x] 5.3 HTTP: open/get/list carry the marker; default false.
- [x] 5.4 SSE: snapshot and frames carry the marker top-level and embedded.
- [x] 5.5 Approve tool: `sensitive: true` lands on the decision.
- [x] 5.6 MCP elicitation: password format and writeOnly set the marker;
  a password-named plain property and an enum-only schema do not.
- [x] 5.7 chat-surface: sensitive is projected, absent means false, and a
  kind containing "password" does not imply it.
- [x] 5.8 TUI: sensitive card masks, toggle reveals/hides, the secret never
  appears in the rendered cells (screenshot cell dump, not `texts()`); a
  password-kind plain card offers no toggle. Mutation `masked={false}` fails.
- [x] 5.9 Coverage disclosure: TUI screenshot evidence PASS; browser password
  field UNCOVERED because `nsh test --target web` is blocked by the
  nsh-testing 0.9.0 defect (`web/README.md`), named in the spec and PR body.

## 6. Verification

- [x] 6.1 `go test` on the touched Go packages (SQLite; PG when
  `KEEL_TEST_DSN` or local docker is available).
- [x] 6.2 `nsh test --target tui` on the approval tests, `nsh check`,
  `node scripts/web-tests-shards.mjs --check`, `gofmt -l`, `go vet`.
- [x] 6.3 PR with file:line evidence, exact commands/results, `Closes #307`,
  and "A/B/C independent review required, not claimed".
