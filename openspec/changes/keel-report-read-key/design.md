# Design: keel-report-read-key

## Context

See `proposal.md` — Why. Current state (unchanged by this change):

- `internal/access/keys.go` is the single registry; a `KeySpec` carries key, domain, display
  name, risk, relation and the closed allowed-scope set. A key with `RelationNone` may only
  allow `tenant | all` (enforced by the package self-check).
- `Authorize` order: key exists → principal valid → **super admin short-circuit** (every
  registry key at `ScopeAll`) → effective grants → bot harness narrowing → relation check.
  There is no `is_super_admin` permission key.
- `access.CheckCoverage` reports registered keys with no declaring endpoint as warnings
  (`UnusedKeys`); only issues fail the gate.
- `web/src/data/permission-catalog.ts` mirrors the registry for display (label, domain, risk,
  scope set). It grants nothing; the server validates every write.
- The registry already carries `report.signoff` (high) and `report.publish` (critical) from
  change `keel-report-signoff-publish-permissions` (merged #58, archived #64).

## Goals / Non-Goals

- Goal: a third report key so "may see a report" is grantable without implying approval or
  publication, using the existing grant pipeline unchanged.
- Goal: no new identity type, no reviewer preset, no storage schema change.
- Non-goal: implementing Lens report reads; Keel never stores a report.
- Non-goal: adding Keel HTTP routes for the key.

## Decisions

1. **A separate key, not a broader `report.manage`.** Read is visibility; sign-off and publish
   are authority over the report's lifecycle. Merging them would make "read-only report access"
   inexpressible and would silently hand every reader approval power.

2. **Risk `normal`.** A read action. The existing registry maps reads to `normal` (e.g.
   `board.read`, `account.read`), and the UI's friction is reserved for high/critical writes.

3. **`RelationNone` + `tenant | all` scopes.** Keel has no `report` resource type and no
   relation tuples for it; declaring `viewer` would force a relation evaluation that can only
   fail closed. Per-report ACL stays in the consuming product.

4. **Super-admin coverage is automatic.** The short-circuit precedes grant reads, and
   `accesswire.Bridge.Effective` / `cmd/keel/owner_bot.go` both enumerate `access.Keys()/All()`,
   so the seeded `super-admin` preset and the Owner Bot harness pick the key up with no edit.
   Built-in `tenant-admin` (`allKeysAt(ScopeTenant)`) also gains it, consistent with its
   documented "every tenant-scope key" promise.

5. **Independence is asserted, not assumed.** A dedicated subtest grants only `report.read` and
   asserts `report.signoff` / `report.publish` stay `missing_grant`, and extends the
   "one key only" case to cover read as well. This is the anti-implication contract.

6. **Coverage gate stays honest.** No Keel route exists for the key, so it appears in
   `UnusedKeys`; the gate already defines those as warnings, and the existing test that pins
   that behavior is extended to the new key. No fake route, no suppression.

7. **Web display catalog updated in the same change.** Otherwise the permission matrix cannot
   render or grant the key. Label `查看报告` / "Read reports", sharing the existing `report`
   domain heading, and the TUI catalogue-size assertion moves 60 → 61.

## Risks / Trade-offs

- [A reader is also granted signoff by a careless group edit] → Not possible through the key:
  each grant is a separate `(key, scope)` tuple and `CanGrant` checks each tuple; the tests pin
  that a read-only grant does not authorize the other two.
- [Consumers want per-report granularity] → Keel answers only "is this account granted this
  action class"; per-report ACL stays in the product. Documented in HARNESS.
- [Unused-key warning noise grows to three] → Expected and pinned by test; a future change that
  turns warnings into failures fails loudly instead of silently.

## Migration Plan

Pure additive registry data; no schema, seed, or API change. Existing deployments keep their
grants; built-in presets converge on the next boot (`EnsureBuiltinGroups` replaces the preset
grant set). Rollback is removing the catalog entry and its tests.

## Open Questions

None.
