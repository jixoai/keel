# Proposal: keel-provider-declared-value

> Issue #106 (P2, `track:infra`): "declared zero / nested null clear 在探测行回落
> 目录值". Source: the independent review P2-1 of PR #102 (`6a60f34f`). Baseline:
> `origin/main` @ `02e0d784`.
>
> Not a rollback of #100/#102. The behaviour is wrong only on rows whose model
> cannot execute anyway, but it contradicts the requirement those PRs wrote
> ("声明组报执行值 / null clear 不是声明") at the letter, and the nested
> `{max:null}` shape is the editor's normal clear path
> (`web/src/data/probe-capabilities.ts` `capabilityPatch`).

## Why

Three declaration-reading defects, all in `internal/modelcfg/probe.go`:

1. **A container is not a fact.** `declaredGroups` (`:505-532` before this change)
   counted `options.maxOutputTokens` and `options.reasoningLevel` as stated
   whenever the container was non-nil. The output limit's fact is `max` and the
   level set's fact is `values`, so a rule that writes only a request-patch map
   (`maxOutputTokens: {map: …}`) declared nothing yet was credited with a group.
   The editor's clear path writes `maxOutputTokens: {max: null}`, which JSON
   Merge Patch reduces to a container with no `max` — stated by the old check,
   cleared in fact.
2. **A declared zero is a fact, not a gap.** `pick` (`:249-267` before this
   change) used `hasProbeFact` (`contextWindow > 0` / `maxOutputTokens > 0`) to
   decide whether a layer published a group, and applied it to the user layer
   too. A document that states `contextWindow: 0` (or `max: 0`) therefore lost
   its declaration to the catalog: the row reported `128000` / `8192` while the
   view executed `0`. The row-assignment order already keeps an accepted zero
   (`if facts.ContextWindow > 0 { row.ContextWindow = … }` leaves the zero
   field), so the guard belongs only to the layers that have no claim to honor.
3. **A nested null is a clear.** `{max: null}` and `values: null` are merge-patch
   clears of the nested fact. They must be reported in `Cleared` (so the row is
   `user` only through a sibling group and reports the executed zero), while
   `values: []` stays a statement: an empty level array is the resolver's
   "no level vocabulary", which the document can say on purpose.

The boundary from #100's second example stays: a document whose only statement
for the model is a clear declares nothing, so the report falls through to the
catalog (`8192`) while execution carries the cleared `0`.

## What Changes

- **`declaredGroups`** reads each nested option group through its operative key:
  `maxOutputTokens.max` (non-null) states the output limit,
  `reasoningLevel.values` (present, including `[]`) states the level set.
- **`pick`** answers a claimed group from the user layer whether or not its
  value is non-zero; the unfiltered layers (upstream, catalog, heuristic) keep
  the `hasProbeFact` publication check. This is the `probeLayer.supplies`
  predicate; the row-assignment `> 0` guards are unchanged, so an accepted zero
  is still reported as zero on a band that is not JSON-nullable.
- **`addressedGroups`** keeps its shape check (a rule touching only a limit's
  patch map still addresses the output group): the merged config keeps the
  lower layer's `max`, and the row must report that executed number. Its doc
  comment now says why.
- Tests pin all of it in `internal/modelcfg/probe_test.go` (unit) and
  `internal/servicehost/probe_exact_decl_test.go` (probe seam end to end, with
  the real resolver).

## Capabilities

### New Capabilities

<!-- None: this corrects an existing capability's reading of a stated fact. -->

### Modified Capabilities

- `model-catalog`: "The probe's user layer is the rule set that would execute"
  gains the operative-key rule for nested option groups, the declared-zero
  reporting rule and the nested-null clear classification.

## Impact

- `internal/modelcfg/probe.go`: `declaredGroups` nested-key precision, the
  `probeLayer.supplies` predicate replacing the unconditional `hasProbeFact`
  gate in `pick`, and doc comments on `addressedGroups`.
- Tests only elsewhere: `internal/modelcfg/probe_test.go`,
  `internal/servicehost/probe_exact_decl_test.go`.
- `docs/MODEL-CATALOG.md` §4.1 states the operative-key and declared-zero rules
  beside the existing cleared-group paragraph.
- No document schema, API wire shape, storage or web change. The editor's
  `{max:null}` output is accepted unchanged; only the probe's reading of it
  changes.
