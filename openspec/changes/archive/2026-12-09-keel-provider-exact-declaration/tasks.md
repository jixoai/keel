# Tasks: keel-provider-exact-declaration

## 1. Implementation

- [x] 1.1 Share one rule-merge pass (`mergeModelRules`) between resolution and
  `ExactModelDeclaration`; never credit a glob entry as a declaration in the
  declaration view (it still contributes to the merged effective config).
- [x] 1.2 Let a matching non-glob `siteRules` entry clear `Baseline` in the
  execution view (it names the model at that site), symmetric with
  `modelRules` / `modelApiRules`.
- [x] 1.3 Report explicitly cleared groups; a `user`-sourced row reports their
  executed zero value, while a clear-only document still declares nothing and
  falls through.
- [x] 1.4 Keep `servicehost.ProbeProvider` on the shared merge; the declaration
  and the resolved attempt cannot diverge.

## 2. Verification

- [x] 2.1 `go test ./internal/modelcfg ./internal/servicehost ./internal/provider`.
- [x] 2.2 `go vet` and `gofmt -l` clean on the touched packages.
- [x] 2.3 Mutation check: removing the site-rule exact flag makes the resolver
  and attempt-parity tests red; re-counting glob site rules in the declaration
  view makes the glob tests red.
- [x] 2.4 `openspec validate keel-provider-exact-declaration --strict`.

## 3. Documentation

- [x] 3.1 `docs/MODEL-CATALOG.md` documents the exact-layer set, the glob
  exclusion, cleared-group reporting and the second-example boundary.
