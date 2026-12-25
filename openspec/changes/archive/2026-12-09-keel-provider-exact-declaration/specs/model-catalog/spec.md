# Delta: model-catalog — exact declarations are the rules that execute

> Change `keel-provider-exact-declaration` (issue #100 P1-1 follow-up).
> Defines what "an exact declaration" means for the provider probe: the document
> rules that would execute for the model, across all four layers, including the
> `siteRules` baseline and cleared-group semantics.

## ADDED Requirements

### Requirement: The probe's user layer is the rule set that would execute

For a probed `(providerId, modelId)`, the probe's `user` layer MUST be exactly
the capability groups the models document's rules state for that model, computed
by the same merge the resolver executes: `modelRules`, `modelApiRules`,
`siteRules`, `providerModelRules`, in that order, later matches patching over
earlier ones. An entry whose `match` contains a glob names a family, not the
model, and MUST NOT be treated as an exact declaration at any layer. A
`siteRules` entry without a glob is exact only for the model it names and only
when its `baseUrl` equals the provider's normalized base URL.

The merge itself MUST include glob entries, and the declaration MUST be the
groups an exact rule addresses intersected with the merged config: a group an
exact rule addresses and the merge states is declared (the row reports the
executed value); a group it addresses but the merge no longer states is cleared
(even when a later glob rule clears it); a group only glob rules mention is
neither.

A matching exact rule MUST also clear the resolver's baseline flag, so the model
is not baseline-derived and an attempt uses the context window the rule states.
A model matched only by glob rules remains baseline-derived, and the probe MUST
NOT label it `user`.

A `null` value is a JSON Merge Patch clear, not a declaration of a fact. A
cleared group MUST NOT make a row `user` on its own and MUST NOT borrow a lower
layer's guess when the row is `user` because another group is declared: it MUST
report the executed value (context/output `0`, capability `false`). A document
whose only statement for the model is a clear declares no group; the whole row
MUST fall through to the lower layers.

#### Scenario: a site rule names the model

- **WHEN** the document has a `siteRules` entry whose `match` is the exact model
  id and whose `baseUrl` normalizes to the provider's base URL
- **THEN** the probe row carries the stated groups with `source: user`
- **AND** an attempt resolves the same context window, because the model is not
  baseline-derived

#### Scenario: a glob site rule names a family

- **WHEN** the only matching `siteRules` entry has a glob `match` (for example
  `*` or `deepseek-*`)
- **THEN** the probe row is not labeled `user`
- **AND** the model stays baseline-derived, so an attempt withholds the
  family-derived context window from the compaction path

#### Scenario: a cleared group on a user-sourced row

- **WHEN** one exact rule states `properties.supportsToolCall` and a later exact
  rule clears `properties.contextWindow` with `null`
- **THEN** the row is `source: user` with the stated tool-calling fact
- **AND** its context window is the executed `0`, never the catalog's `128000`

#### Scenario: a family rule clears an exact group

- **WHEN** an exact `modelRules` entry states `properties.contextWindow` and a
  later glob-`match` `siteRules` entry clears it with `null`
- **THEN** the declared group set does not include the context window
- **AND** the surviving declared group keeps the row `user`, reporting the
  executed `0` rather than the exact rule's stale value

#### Scenario: a clear-only document is not a declaration

- **WHEN** the document's only statement for the model is a `providerModelRules`
  entry clearing `properties.contextWindow`
- **THEN** the row is not `user` and falls through the normal chain (`catalog`
  for a catalog-named model, otherwise `heuristic`)
