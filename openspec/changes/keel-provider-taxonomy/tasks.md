# Tasks: keel-provider-taxonomy

> Issue #372, lane = provider/model taxonomy core. A task is checked only when its
> evidence exists in the tree and its gate was run. The model-settings UI is another
> lane's; tasks 6.x are recorded gaps, not claims.

## 1. Audit (evidence for the design, not code)

- [x] 1.1 Record where type vocabulary lives and how it is validated: modelcfg's
      open family token (`validateProviderType` shape-only, `providerTypePattern`),
      modelprovider's `BuiltinTypeIDs`, mediaadapter/mediawiring's `Family*`,
      modelkind's strict v2 `Kind`, and the client dialect in
      `web/src/surfaces/registry.ts`.
      Evidence: `proposal.md` "Why"; `docs/PROVIDER-TAXONOMY.md` §1, §3.
- [x] 1.2 Record the abbreviations/dialects in use (`tts`/`stt`/`asr`/`decision`/
      `systemone`, the client's `chat`/`voice`/`t2i`/`t2v`) and decide which are
      server tokens.
      Evidence: `docs/PROVIDER-TAXONOMY.md` §3 alias table.

## 2. Vocabulary (internal/modelcfg/taxonomy.go)

- [x] 2.1 `ProviderKind` with exactly seven tokens; `ProviderKinds`/
      `ProviderKindTokens` publish a fresh display-ordered slice;
      `ParseProviderKind` refuses unknown/missing/padded/mixed-case tokens.
      Evidence: `internal/modelcfg/taxonomy.go`; `taxonomy_test.go:
      TestProviderKindsAreTheSevenOwnedKinds`, `TestParseProviderKindRejectsUnknownTokens`.
- [x] 2.2 `Subcategory` with the per-kind closed sets; `Subcategories`,
      `SubcategoryTokens`, `Subcategory.Kind`, `ParseSubcategory`,
      `DeclaredSubcategory`.
      Evidence: `taxonomy.go`; `taxonomy_test.go:
      TestSubcategoriesArePartitionedByKind`, `TestDeclaredSubcategoryIsKindAndImplementationChecked`.
- [x] 2.3 First-class/deferred split as data (`FirstClass()`/`Deferred()`,
      `FirstClassSubcategories`, `DeferredSubcategories`).
      Evidence: `taxonomy.go`; `taxonomy_test.go:
      TestEveryDeclaredSubcategoryIsFirstClassOrDeferred`.
- [x] 2.4 Derivation table `ClassifyFamily` with only existing tokens; absent
      family derives `llm`; `generic`/plugin families derive nothing.
      Evidence: `taxonomy_test.go: TestClassifyFamilyIsTheAliasTable`,
      `TestTaxonomyDerivationIsDocumented`.
- [x] 2.5 `ProviderKindForModelKind` bridges the v2 model-kind vocabulary without
      importing it.
      Evidence: `taxonomy_test.go: TestProviderKindForModelKindCoversTheModelVocabularies`.

## 3. Document and resolution

- [x] 3.1 Optional `taxonomy` block on `ProviderConfig` and `ModelConfig`, strictly
      decoded; absent means derive.
      Evidence: `types.go`; `taxonomy_test.go: TestTaxonomyDeclarationIsStrictlyDecoded`,
      `TestModelTaxonomyInRulesIsStrictlyDecoded`.
- [x] 3.2 Tenant provider patch validates the block on the same rules.
      Evidence: `tenant.go` (`validateProviderPatch`); `taxonomy_test.go:
      TestTenantTaxonomyPatchIsValidated` (invalid refused, legal applied to the
      resolved view).
- [x] 3.3 Resolution publishes `ProviderView.Taxonomy` / `ModelView.Taxonomy` with
      source declared/derived/unclassified; inheritance and per-model family
      override are explicit.
      Evidence: `resolver.go`; `taxonomy_test.go:
      TestDeclaredTaxonomySurvivesResolution`, `TestTaxonomySurvivesTheJSONProjection`.
- [x] 3.4 A contradiction is an issue at `taxonomy.kind` and never clears
      `Executable`/`Selectable`, at both levels.
      Evidence: `taxonomy_test.go: TestTaxonomyConflictKeepsTheEntryExecutable`
      (provider), `TestModelTaxonomyConflictKeepsTheModelExecutable` (model rule).
- [x] 3.5 Every shipped provider/model stays executable (embedded catalog + demo).
      Evidence: `taxonomy_test.go: TestBuiltinAndDemoCatalogsStayExecutable`,
      `TestUnclassifiedFamilyKeepsEveryProviderExecutable`.
- [x] 3.6 Clone helpers deep-copy the taxonomy (a settings read cannot mutate the
      resolution).
      Evidence: `resolver.go` (`cloneProviderView`/`cloneModelView`);
      `taxonomy_test.go: TestTaxonomySurvivesTheJSONProjection`.

## 4. Published vocabulary

- [x] 4.1 `PublishTaxonomy()` renders the seven kinds, per-subcategory
      `firstClass` flags and the deterministic (kind, then family) derivation
      table.
      Evidence: `taxonomy.go`; `taxonomy_test.go:
      TestPublishTaxonomyIsDeterministicallySorted`; `harnessapi/taxonomy_test.go`
      (exact published order pinned).
- [x] 4.2 `GET /v1/models` publishes the block on the existing `model.read`
      surface; no new route or key.
      Evidence: `internal/harnessapi/models.go`; `harnessapi/taxonomy_test.go:
      TestModelListPublishesTheTaxonomyVocabulary`.

## 5. Pins across sibling packages

- [x] 5.1 `internal/modelkind` pins every model kind to a provider kind and every
      family token to a classification.
      Evidence: `internal/modelkind/vocabulary_test.go:
      TestProviderKindCoversEveryModelKind`, `TestModelcfgFamilyTokensAllClassify`.
- [x] 5.2 `internal/mediaadapter` pins every `Family*` and refuses a deferred
      family.
      Evidence: `internal/mediaadapter/taxonomy_test.go`.
- [x] 5.3 `internal/modelprovider` pins every `BuiltinTypeIDs()` entry and keeps
      tts/stt distinguishable.
      Evidence: `internal/modelprovider/taxonomy_test.go`.

## 6. Recorded gaps (not this lane)

- [ ] 6.1 Settings UI reads the published `taxonomy` block and drops the client
      alias map (`web/src/surfaces/registry.ts`, `web/src/screens/settings*`).
      Owner: UI lane (different lane holds those paths right now).
      Evidence (until done): `docs/PROVIDER-TAXONOMY.md` §5.
- [ ] 6.2 First shapes for the deferred subcategories (OCR wire/mode, mask for
      inpaint, scale for upscale, a cloning endpoint, a music/SFX wire, image
      input for embeddings, V2V input, lip-sync parameters).
      Evidence (until done): `docs/PROVIDER-TAXONOMY.md` §4 deferred table.
- [ ] 6.3 v2 model document (`internal/modelkind`) gains an explicit taxonomy
      position if the Owner wants the taxonomy and the model `kind` to converge;
      today they are bridged, not merged.

## 7. Gates

- [x] 7.1 `go build ./...`; `gofmt -l` empty; `go vet` clean.
- [x] 7.2 `go test ./internal/modelcfg/... ./internal/mediaadapter/...
      ./internal/harnessapi/... -count=1`.
- [x] 7.3 `openspec validate keel-provider-taxonomy --strict` exits 0 (checked
      against both the repo-pinned 1.14.1 and the current 2.4.1; the spec delta
      carries no text above its first `##` section).
- [x] 7.4 No web change in this lane.
- [x] 7.5 The two new guarantees are mutation-checked: removing the model-level
      issue append fails `TestModelTaxonomyConflictKeepsTheModelExecutable`,
      no-op'ing the family sort fails both order pins, and removing the tenant
      check fails `TestTenantTaxonomyPatchIsValidated`.
