# Design: keel-lens-domain-keys

## Context

See `proposal.md` — Why. Current state (unchanged by this change):

- `internal/access/keys.go` is the single registry; a `KeySpec` carries key, domain, display
  name, risk, relation and the closed allowed-scope set. A key with `RelationNone` may only
  allow `tenant | all` (enforced by the package self-check).
- `Authorize` order: key exists → principal valid → **super admin short-circuit** (every
  registry key at `ScopeAll`) → effective grants → bot harness narrowing → relation check.
  There is no `is_super_admin` permission key, and there are no implicit transitions between
  keys.
- `access.CheckCoverage` reports registered keys with no declaring endpoint as warnings
  (`UnusedKeys`); only issues fail the gate.
- `web/src/data/permission-catalog.ts` mirrors the registry for display (label, domain, risk,
  scope set). It grants nothing; the server validates every write.
- The registry already carries `report.read` (normal), `report.signoff` (high) and
  `report.publish` (critical) from earlier changes (#69 and #58). Lens's write routes are
  session- and tenant-checked but do not yet name a domain permission key; Lens's own specs
  record that vocabulary as an open Owner decision (`lens-bid`, `lens-source-account`,
  `lens-investigation`).

## Goals / Non-Goals

- Goal: grantable read/manage pairs for the source and bid domains, plus a separate handoff
  key for reports, using the existing grant pipeline unchanged.
- Goal: no new identity type, no reviewer preset, no storage schema change, no Keel route.
- Non-goal: implementing Lens's route checks; that is a Lens change that maps these keys.
- Non-goal: per-source or per-project ACL in Keel — the product keeps that.

## Decisions

1. **Two keys per domain, read separate from manage** (Owner D1=1a, D2=2a). A read-only
   viewer (a Lens dashboard, an auditor) must be expressible without also handing over
   creation, credential routing or state mutation. Merging would make "can look but not
   change" inexpressible and silently grant every reader write power.

2. **`source.manage` is `high`, `bid.manage` is `normal`.** Source management includes
   `probe`, `verify`, `revoke`, `collect`, `use` and `health`: `revoke` cuts a data source's
   credential route and `collect` pulls external data into the tenant, so it carries the same
   friction class as `file.write` / `secret.write`. Bid management creates and mutates product
   project rows (create, analyze, review, response draft) without touching credentials or
   crossing the organization boundary, so it stays at the `board.write`-style normal class.
   The read keys are `normal`, matching every other read in the registry.

3. **`report.handoff` is its own `high` key** (Owner D3=3a). Publish (`signed → published`)
   and handoff (giving the report to an external or other system) are different actions with
   different blast radii; granting one must never imply the other. Handoff is `high` — same
   class as sign-off — because it moves a finished conclusion out of the product's own
   surface, but it is not `critical`: it neither publishes nor destroys data.

4. **`bid.read` must be side-effect free; export does not analyze.** Lens's current
   `GET /api/lens/bid/projects/:id/export` computes `analyzeBid(project)` and `putAnalysis` when
   no analysis exists, then renders the document — a write behind a GET. That makes a
   read-only grant able to create analysis rows, which contradicts the read/manage split
   (D2=2a). The contract is therefore: export and analysis GETs are pure reads; an
   unanalyzed project's export is unavailable (404/409) and analysis is created only through
   `bid.manage`'s `POST /analyze`. The consumer (Lens) owns the route change; Keel pins the
   key's meaning and the spec delta states it, so the two halves cannot drift silently.

5. **`RelationNone` + `tenant | all` scopes for all five.** Keel has no `source`, `bid` or
   `report` resource type and no relation tuples for them; declaring `viewer`/`editor` would
   force a relation evaluation that can only fail closed. Per-object ACL stays in Lens.

6. **Super-admin coverage is automatic.** The short-circuit precedes grant reads, and both
   `accesswire.Bridge.Effective` and `cmd/keel/owner_bot.go` enumerate `access.Keys()/All()`,
   so the seeded `super-admin` preset, the built-in `tenant-admin` (`allKeysAt(ScopeTenant)`)
   and the Owner Bot harness pick the five keys up with no edit.

7. **Independence is asserted in both directions.** A dedicated subtest grants each of the five
   keys in turn and asserts the other four — and the three earlier report keys — stay
   `missing_grant`; a second table grants `session.read` / `report.read` / `report.signoff` /
   `report.publish` in turn and asserts all five Lens keys stay `missing_grant`. Handoff is
   also pinned against `report.publish` in both directions to keep D3=3a honest.

8. **Coverage gate stays honest.** No Keel route exists for any of the five keys, so they
   appear in `UnusedKeys`; the gate already defines those as warnings, and the existing test
   that pins that behavior names all five (plus the four report keys). No fake route, no
   suppression.

9. **Web display catalog updated in the same change.** Otherwise the permission matrix cannot
   render or grant the keys. Labels `查看数据源` / `View data sources`, `管理数据源` /
   `Manage data sources`, `查看标书` / `View bid projects`, `管理标书` / `Manage bid projects`,
   `交接报告` / `Hand off reports`; two new domain headings (`数据源`, `标书`) so the matrix
   groups them; the TUI catalogue-size assertion moves 61 → 66.

## Risks / Trade-offs

- [A reader is also granted manage by a careless group edit] → Not possible through the key:
  each grant is a separate `(key, scope)` tuple and `CanGrant` checks each tuple; the tests pin
  that a read-only grant authorizes nothing else.
- [Consumers want per-source granularity] → Keel answers only "is this account granted this
  action class"; per-source ACL stays in the product. Documented in HARNESS.
- [Unused-key warning noise grows to five more keys] → Expected and pinned by test; a future
  change that turns warnings into failures fails loudly instead of silently.
- [`bid.manage` at normal is too permissive] → The Owner chose the single-manage shape
  (D2=2a); bids are tenant-local product rows with no credential or external-send path, and
  `report.handoff` remains the high-risk outward act. If Lens later grows an export/send verb
  of its own, that verb must take a new key rather than reuse `bid.manage`.

## Migration Plan

Pure additive registry data; no schema, seed, or API change. Existing deployments keep their
grants; built-in presets converge on the next boot (`EnsureBuiltinGroups` replaces the preset
grant set). Rollback is removing the catalog entries and their tests.

## Open Questions

None.
