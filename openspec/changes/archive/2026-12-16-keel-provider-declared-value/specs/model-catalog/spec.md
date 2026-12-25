# Delta: model-catalog — a stated fact includes zero, and only the operative key states it

> Change `keel-provider-declared-value` (issue #106). Modifies the requirement
> added by `keel-provider-exact-declaration`: the probe's `user` layer is the
> rule set that would execute. It keeps every rule of that requirement and adds
> the reading of a nested option group's operative key, the reporting of a
> declared zero, and the classification of a nested `null` clear.

## MODIFIED Requirements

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
MUST fall through to the lower layers. A clear exists only where the fact key is
explicitly `null`: a rule that touches nothing but a group's request-patch map or
level map addresses neither the fact nor a clear, so that group falls through to
the lower layers and the row reports the executed value those layers supply.

A nested option group states its fact only through its operative key, and the
merged config MUST be read at that key: `options.maxOutputTokens` states the
output limit only when `max` carries a value, and `options.reasoningLevel` states
the level set only when `values` is present. The same operative key MUST decide
whether the group is addressed: `max` or `values` present (with a value or with
`null`) addresses the group, while a container carrying only the request-patch
map (`maxOutputTokens.map`, `reasoningLevel.map`) neither states nor clears it.
A `values: []` array is a stated "no level vocabulary" and MUST NOT be read as a
clear; an absent or `null` `values` is a clear. The same reading applies to the
`null` a clear leaves behind: a rule whose only statement for a nested group is
`max: null` or `values: null` clears that group and MUST NOT credit it to the
`user` layer.

A stated value of `0` is a declaration, not a gap. A `user`-sourced row MUST
report the declared zero of a group the declaration states (`contextWindow: 0`,
`max: 0`) instead of a lower layer's number. The group still falls through for
the layers that publish no such claim: upstream, catalog and heuristic answer a
group only when they carry a positive fact. The zero-is-a-fact reading applies
to the groups whose fact is the number itself; a claimed group the caller
supplies no fact for (a pointer- or slice-shaped group such as the reasoning
vocabulary) MUST keep falling through rather than be blanked by the user layer's
zero.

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

#### Scenario: a nested null clear is a clear

- **WHEN** an exact rule declares `properties.contextWindow` and writes
  `options.maxOutputTokens: {max: null}` (the editor's clear path)
- **THEN** the output-limit group is reported cleared, not declared
- **AND** the row stays `source: user` through the declared window and reports
  the executed `0` output limit, never the catalog's `8192`

#### Scenario: an empty level array is a statement

- **WHEN** an exact rule writes `options.reasoningLevel: {values: []}` and
  another exact rule writes `{values: null}`
- **THEN** the empty array is a declared group with no level vocabulary
- **AND** the `null` is a cleared group, and only a sibling declared group can
  keep the row `source: user`

#### Scenario: a patch-only container is neither a statement nor a clear

- **WHEN** an exact rule declares `properties.contextWindow` and writes
  `options.maxOutputTokens: {map: …}` — the request-patch map without `max`
- **THEN** the output-limit group is neither declared nor cleared, so the row
  reports the catalog's `8192` and its level vocabulary, exactly what the
  resolved view executes
- **AND** the declared window still keeps the row `source: user`

#### Scenario: a declared zero is reported

- **WHEN** an exact rule states `properties.contextWindow: 0` or
  `options.maxOutputTokens.max: 0` and the catalog names the model
- **THEN** the `user` row reports the declared `0`, not the catalog's `128000`
  or `8192`
- **AND** the groups the rule does not state still fall through to the catalog

#### Scenario: a claimed group without a fact falls through

- **WHEN** the declaration claims a group whose fact the caller supplies nothing
  for (the reasoning vocabulary is pointer-shaped, not a number)
- **THEN** the row reports the catalog's vocabulary for that group instead of
  the user layer's zero fact
- **AND** the row stays `source: user` because another group is declared

#### Scenario: a clear-only nested max falls back

- **WHEN** the document's only statement for the model is
  `options.maxOutputTokens: {max: null}`
- **THEN** the row is not `user` and reports the catalog's `8192` fallback
  (issue #100's second example)
- **AND** the resolved view still executes the cleared `0`
