# Tasks: keel-board-owner-inheritance

## 1. Reproduction (issue #203)

- [x] 1.1 Resolve parent `frontdesk` + child `frontdesk/night` through the real
      board surface and prove the old management view returned no child owners.
- [x] 1.2 Pin the old last-owner guard against the direct row count.

## 2. Backend

- [x] 2.1 `ChannelOwners.ListEffectiveOwners`: direct owner tuples plus the
      nearest ancestor grant per account, most-specific-wins, over one bounded
      `ListResourceRelationsForResources` read.
- [x] 2.2 Channel management view emits `inheritedFrom` on inherited owner
      rows; direct rows keep the field empty.
- [x] 2.3 `action:"remove"` guard counts the effective owner set.

## 3. Web

- [x] 3.1 `BoardChannelOwnerView.inheritedFrom` plus parser passthrough.
- [x] 3.2 Owner sheet labels 「继承自 <path>」 and disables remove for inherited
      rows; channel row shows effective/inherited counts.
- [x] 3.3 Fixture transport resolves inherited owners so TUI/evidence screens
      exercise the same shape.

## 4. Tests

- [x] 4.1 Go integration: parent/child inherited view, add/remove direct child
      owner, sole effective owner `last_owner`, grandchild nearest-ancestor
      resolution, explicit viewer narrowing, cross-tenant isolation.
- [x] 4.2 Lite HTTP acceptance (`TestLiteBoardActionsHTTP`, SQLite) covers the
      same child inheritance and guard journey.
- [x] 4.3 Web data tests: inherited fixture rows, direct add/remove while
      inherited remains, `inheritedFrom` parser.
- [x] 4.4 TUI: nested channel owners sheet shows 「继承自 work」.

## 5. Evidence and gates

- [x] 5.1 API transcript for parent/child/grandchild with `inheritedFrom`,
      guard responses, no secrets (`evidence/api/transcript.txt`).
- [x] 5.2 UI owner sheet at 1440 and 390 with inherited labels
      (`evidence/ui/shots/`, generated `evidence/ui/index.html`).
- [x] 5.3 `go test ./internal/boardintegration -count=1`,
      `go test ./cmd/keel -run TestLiteBoardActionsHTTP -count=1`,
      targeted web data/TUI tests, `nsh check`, kit lints,
      `openspec validate ... --strict`.
