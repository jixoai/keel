# Tasks: keel-owner-list-sessions

> Refs `jixoai/keel#716`. Branch `feat/owner-list-sessions`, baseline
> `origin/main` @ `5a416cc54`.

## 1. Implementation

- [x] 1.1 `internal/store/session_list.go`: bounded tenant-scoped
  `ListSessionBriefs(ctx, tenantID, botID, includeArchived, limit)` over the
  session row + first `user.message` title; dialect seam shared with
  `projects.go`; `internal/store/session_list_sqlite_test.go` covers bot filter,
  archive flag, limit, ordering, title derivation and cross-tenant isolation.
- [x] 1.2 `internal/toolsurface/surface.go` + `owner.go`: add
  `ActionListSessions = "list_sessions"` to the closed `owner` action set,
  schema (`botId` description already present) and description; update
  `owner_test.go` closed-set assertion (11 actions) and `permissions_test.go`.
- [x] 1.3 `internal/toolsurface/permissions.go`: declare
  `(owner, list_sessions) -> session.read`; keep builtin count at 11.
- [x] 1.4 `cmd/keel/owner_tool.go`: dispatch `list_sessions`; backend filters
  candidates through `bridge.Visible(principal, KeySessionRead, "session", ids)`;
  missing key or no relation returns typed `permission_denied`; bounded
  `limit` (default 50, max 200) + `truncated`; `includeArchived` default false.
  `owner_feedback.go` carries the visibility refusal hint and next action.
- [x] 1.5 `cmd/keel/owner_list_sessions_test.go`: visible-only rows, bot filter,
  includeArchived, relation refusal without leaking id/title, missing key
  refusal, limit bound/truncation, malformed JSON.

## 2. Specs and evidence

- [x] 2.1 OpenSpec change `keel-owner-list-sessions` (this change):
  proposal + tasks + `tool-surface` / `identity-access` spec deltas;
  `openspec validate keel-owner-list-sessions --strict` valid.
- [x] 2.2 Sync main specs: `openspec/specs/identity-access/spec.md` closed
  action list (add `configure_cu` and `list_sessions`, permission mapping) and
  the session visibility requirement; `openspec/specs/tool-surface/spec.md`
  owner boundary requirement names `list_sessions` and keeps 11 builtins.
- [x] 2.3 Negative control: temporarily bypassing the `bridge.Visible` filter in
  `ownerToolBackend.listSessions` makes the visibility/refusal/limit tests fail
  (invisible row leaked; no-relation call accepted; missing-key call accepted);
  restored before commit.

## 3. Gates

- [x] 3.1 `gofmt -l` on changed Go files empty; `go build ./...`;
  `go test ./internal/toolsurface ./internal/harnessext ./internal/store
  ./cmd/keel -run '<relevant>' -count=1`; `git diff --check`;
  `node site/scripts/check-citations.mjs`; `openspec validate
  keel-owner-list-sessions --strict`.
- [x] 3.2 Local commit on `feat/owner-list-sessions` with explicit paths and
  the bot alias trailer; no push, no PR.

## Not covered

- No Owner Bot live transcript E2E (model tool-call loop) is added; the
  acceptance is pinned at the tool backend/store/visibility boundary.
- PostgreSQL runtime is not exercised locally (SQLite fixture + the shared
  dialect seam query); PG parity is covered by CI with `KEEL_TEST_DSN`.
