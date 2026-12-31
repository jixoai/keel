# session-list-refresh Specification

## Purpose
Define the session list's data-binding and refresh contract: a background list
read and a live patch MUST preserve row object identity for unchanged rows, a
no-op patch MUST NOT write the list signal, opening a session MUST NOT schedule
a list refresh for snapshot-replayed control events, and clicking a session
MUST NOT show a list loading face.

## ADDED Requirements

### Requirement: Unchanged session rows keep their object identity

A session-list merge (`GET /v1/sessions` fold into the visible list) MUST
reuse the existing row object for every row whose merged content is unchanged
and MUST NOT write the `sessions` signal when no row was added, replaced or
dropped.

#### Scenario: an identical refresh changes nothing

- **WHEN** a listing answer equals the current rows (the parser re-created
  nested `bot`, `projectChips` and `queue` objects with equal content)
- **THEN** every row keeps the same object reference
- **AND** the `sessions` signal is not written

#### Scenario: an empty account refreshes an empty listing

- **WHEN** the visible list is empty and the listing is empty
- **THEN** the `sessions` signal is not written

#### Scenario: client-enriched fields survive a listing that omits them

- **WHEN** a row carries a tail-enriched `lastMessage`/`pendingDecision` and
  the server listing has no such field
- **THEN** the merge keeps the enriched value
- **AND** a server row that explicitly carries the field (including `false`)
  wins over the client copy

#### Scenario: one changed row is replaced, the rest stay

- **WHEN** a listing answer changes only one row's `runStatus` or `updatedAt`
- **THEN** that row gets a new object with the new value
- **AND** every other row keeps its previous object reference

#### Scenario: a new row is added at the top

- **WHEN** the listing adds a session not yet in the list
- **THEN** it is prepended newest first and every existing row keeps its object

### Requirement: A no-op row patch does not write the list

`patchSession` MUST NOT write the `sessions` signal when every patched field
already equals the row's value (`pendingDecision` compares as a boolean: an
unset `undefined` and `false` are the same not-waiting fact). When a field
changed, it MUST replace only the patched row (new object) with every other
row object and its position kept.

#### Scenario: the active engine notifies with an unchanged badge

- **WHEN** the open session's engine notifies and `pendingDecision` already
  equals the derived value
- **THEN** the `sessions` signal is not written

#### Scenario: a live event flips one row's status

- **WHEN** a live `run.finished` patches one session's `runStatus`
- **THEN** only that row's object is replaced; other rows keep their references

### Requirement: Snapshot control facts apply without a list refresh

Control events from the newest snapshot tail page (`decision`, `session.frozen`,
`session.unfrozen`) MUST update the local facts and MUST NOT schedule a
background session-list refresh. A live stream frame keeps the existing refresh
schedule.

#### Scenario: snapshot control facts apply locally

- **WHEN** the newest snapshot page carries a decision or freeze event
- **THEN** the open surface's freeze/decision state and the active row's badge
  reflect it
- **AND** no list refresh is scheduled by that replay

### Requirement: History pages do not apply control facts

Control events from an older/newer scrolled page (`loadOlder`/`loadNewer`) MUST
NOT be applied: an older page's freeze is superseded by the tail and a historic
open decision is already resolved.

#### Scenario: scrolling back to an older page with a stale freeze

- **WHEN** a session's tail is unfrozen and `loadOlder` loads an older page
  holding the superseded `session.frozen`
- **THEN** the session stays unfrozen (the open surface, the row and `send()`
  are not re-locked)
- **AND** a historic open `decision` in that page is not announced or applied

#### Scenario: opening a session whose snapshot holds a decision

- **WHEN** the user opens a session whose window contains a decision or freeze
  event
- **THEN** the list is not re-read because of the snapshot replay
- **AND** the active row's freeze/badge reflects the snapshot fact
- **AND** the row object keeps its identity (a badge already derived from the
  listing is not written false then true)

#### Scenario: opening an idle session

- **WHEN** the user clicks a different session row
- **THEN** no `/v1/sessions` request is issued by opening it
- **AND** no list loading skeleton is shown

#### Scenario: a frozen session's snapshot freeze fact matches the listing

- **WHEN** the session is already frozen in the listing (microsecond
  `frozenAt`, display name, actor A) and the snapshot's `session.frozen`
  carries the RFC3339Nano `at`, actor A and no display name
- **THEN** the listing's spelling and display name are kept
- **AND** the row is not rebuilt and `sessionFreeze` is not rewritten
- **AND** when the snapshot's freeze names a different actor B, the listing's
  display name/reason from A are NOT inherited (the new actor and the event's
  own reason are applied; the stale display name is cleared)

### Requirement: Background refresh does not re-enrich unchanged tails

`enrich()` MUST NOT re-read a session's tail when the row's enrichment input
(`lastSeq`/tail-relevant fields) did not move since the last enrichment, and
MUST re-read a row that left the listing and returned (its memo entry is
pruned with the row) so its client-derived preview/title/badge are restored.
The memo MUST hold at most one entry per listed session (keyed by session and
the `lastSeq` it covered; a moved `lastSeq` replaces the entry).

#### Scenario: two refreshes with no committed event

- **WHEN** two consecutive background refreshes carry the same `lastSeq` for a
  row that was already enriched
- **THEN** the second refresh issues no tail read for that row

#### Scenario: a row leaves the listing and returns unchanged

- **WHEN** a row disappears from one listing page and a later page lists it
  with the same `lastSeq`
- **THEN** the tail is read again and its preview/title/badge are applied

### Requirement: Active freeze projection is not rewritten when equal

Syncing the active session's freeze state from the list MUST NOT write the
`sessionFreeze` signal when the derived state equals the current one.

#### Scenario: a refresh carries the same freeze fields

- **WHEN** a list merge finds the active row's freeze state unchanged
- **THEN** `sessionFreeze` is not written
