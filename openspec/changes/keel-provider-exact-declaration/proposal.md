# Proposal: keel-provider-exact-declaration

## Why

Issue #100 P1-1 found that the provider probe's `ExactModelDeclaration` scanned
only `providerModelRules`, while the executor merges four rule layers. PR #102
fixed that scan but left a semantic fork on `siteRules`: the probe counted every
matching site rule (including globs) as an exact declaration, while the resolver
never let a site rule clear `Baseline`. A row could therefore say
`source: user contextWindow: 52000` while an attempt received
`ContextWindow: 0`; a wildcard site rule labeled every model `user` even though
the executor treated the model as a family baseline and withheld its window from
compaction.

The probe contract is "an exact declaration is what would execute". A site rule
is no more specific about the model than a global rule: a glob names a family at
any layer, and a rule that names the model is exact at any layer. Making the
declaration and `Baseline` agree is a semantic decision, so it needs a spec
delta, not just an implementation fix.

## What Changes

- **One rule-merge pass.** `mergeModelRules` is shared by resolution and the
  declaration view, and the merge is identical in both views (glob entries
  included). A group is declared only when an exact rule addresses it and the
  merged config states it, so a glob never credits a group on its own, while a
  later family rule that clears an exact group is classified as a clear instead
  of a stale declaration. A non-glob `siteRules` entry names the model at that
  normalized base URL: it declares its groups and also clears `Baseline` in the
  execution view, so the attempt may use the window it states. Glob-matched
  models stay baseline-derived and are never labeled `user` by the probe.
- **Cleared groups are reported.** `null` is a JSON Merge Patch clear, not a
  declaration. A clear never makes a row `user` on its own; once the row is
  `user` because another group is declared, the cleared group reports the
  executed value (context/output `0`, capability `false`) instead of borrowing
  the catalog's guess. A document whose only statement is a clear declares
  nothing, so the whole row falls through the normal chain.
- **Tests pin the contract end to end.** The probe row is compared with the
  attempt the runtime resolves (`modelsService.Resolve`), not only with a copy
  of the merge logic; glob site rules are asserted not to be `user`; cleared
  groups are asserted to report the executed zero values.
- `docs/MODEL-CATALOG.md` states the exact-layer set, the glob exclusion and the
  cleared-group boundary (including issue #100's second example).

## Capabilities

### New Capabilities

<!-- None: this clarifies an existing capability. -->

### Modified Capabilities

- `model-catalog`: the probe's `user` layer is defined as the rules that would
  execute, with the glob exclusion and the cleared-group reporting boundary.

## Impact

- `internal/modelcfg/resolver.go`: `mergeModelRules` returns the merged config,
  the baseline flag and the cleared groups; a non-glob site rule is exact.
- `internal/modelcfg/probe.go`: the declaration view, cleared-group vocabulary
  and probe row merge.
- `internal/servicehost/probe.go`: declaration wiring only (no request shape
  change).
- No storage, API wire shape or web change. `internal/provider/modelfetch.go`
  (#91) is untouched.
- Out of scope, documented in the PR: tenant glob family rules (for example
  `modelRules: {"deepseek-*"}` that set a context window) stay invisible to the
  probe by the issue's own scope, and issue #100's second example (a document
  containing only `providerModelRules: {contextWindow: null}`) keeps its
  `catalog` fallback while executing `0`.
