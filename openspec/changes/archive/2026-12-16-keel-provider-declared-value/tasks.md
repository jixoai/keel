# Tasks: keel-provider-declared-value

> Issue jixoai/keel#106. Base: `origin/main` @ `02e0d784`.

## 1. Implementation

- [x] 1.1 Read a nested option group through its operative key in
      `declaredGroups`: `options.maxOutputTokens.max` (non-null) states the
      output limit; `options.reasoningLevel.values` (present, including `[]`)
      states the level set. A container with only its request-patch map states
      nothing.
- [x] 1.2 Answer a claimed group from the user layer whether or not its value is
      non-zero (`probeLayer.supplies`): the declaration accepted the group, so
      an explicit `0` is the executed fact. The unfiltered layers keep the
      `hasProbeFact` publication check, and the row-assignment `> 0` guards are
      unchanged.
- [x] 1.2b Keep the zero-is-a-fact reading to the number-shaped groups. A
      claimed group the caller supplies no fact for (a pointer- or slice-shaped
      group: the reasoning vocabulary, the modality set, the tool flag) keeps
      falling through rather than being blanked by the user layer's zero.
- [x] 1.3 Address a nested option group through the same operative key
      `declaredGroups` reads, so the "addressed but not stated" rule can only
      mean an explicit `null`: a container carrying only the request-patch map
      is neither stated nor cleared, and the group falls through to the catalog
      (the resolved view keeps the catalog's limit, so the row must report it).

## 2. Verification

- [x] 2.1 `internal/modelcfg/probe_test.go`: `{max:null}` is a clear and reports
      the executed `0`; `values:null` is a clear while `values:[]` is stated;
      `declaredGroups` ignores containers without their operative key; a declared
      zero beats the catalog on a `user` row; a claimed group without a fact
      falls through; a clear-only nested max keeps the conservative fallback.
- [x] 2.2 `internal/servicehost/probe_exact_decl_test.go`: the same cases
      end to end through `ProbeProvider` and `resolution.Find`, including
      `contextWindow: 0`, `max: 0`, a nested max clear beside a declared window,
      the patch-only container falling through, and the clear-only nested max
      falling back to `8192` while the view executes `0`.
- [x] 2.3 Mutation check: reverting 1.1 turns the nested-clear and empty-array
      tests red; reverting 1.2 turns the declared-zero tests red; reading
      `values: []` as absent turns the stated-empty tests red; dropping 1.2b
      (answering every claimed group) turns the claimed-without-fact test red
      with a blanked reasoning vocabulary; reverting 1.3 (shape-only addressing)
      turns the patch-only tests red with a row of 0 against an executed 8192.
- [x] 2.4 `go test ./internal/modelcfg/... ./internal/harnessapi/...
      ./internal/servicehost/... -count=1`, plus the touched parity tests with
      `-count=3`; `go vet`, `gofmt -l`, `go build ./...`.
- [x] 2.5 `openspec validate keel-provider-declared-value --strict`.

## 3. Documentation

- [x] 3.1 `docs/MODEL-CATALOG.md` §4.1 states the operative-key rule, the
      declared-zero reporting rule and the nested-null clear classification
      beside the existing cleared-group paragraph.
