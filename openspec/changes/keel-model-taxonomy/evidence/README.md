# Evidence: keel-model-taxonomy (slice 1)

Field matrix and design decisions: `design/model-taxonomy.md` (repo root).

| File | What it pins |
|---|---|
| `modelkind-test.txt` | `go test ./internal/modelkind/ -v`: every kind round-trips; the real v1 catalog is rejected with the exact rebuild message; per-kind capability validation (including `channels: 0`); reference matching (exact/alias/family/Jaccard token-overlap, kind agreement, miss = no facts); reference confidence marking; table validation; schema rules and the schema/decoder agreement direction; the vocabulary pins |
| `model-reference-http-test.txt` | `go test ./internal/harnessapi/ -run ModelReference -v`: GET /v1/models/reference hit/miss/batch/errors (`code: invalid_request`)/`kind=` disambiguation/trimmed echo/tenant gate |
| `route-matrix-test.txt` | `go test ./internal/httpapi/ -run TestEveryV1Route...` + `go test ./internal/accessgate/ -run TestModelReferenceUsesModelRead`: the new route is declared (`model.read`) and covered |
| `gates.txt` | `gofmt -l`, `go vet ./...`, `openspec validate --strict`, `node site/scripts/check-citations.mjs`, race tests for affected packages |

The corrected commit adds the regressions the first review found: the readable v1
rejection is reachable for the repo's own `internal/modelcfg/catalog/builtin.json`
(`TestLoadDocumentRejectsTheRealLegacyCatalog`), the schema's `parameters` and
`headers` rules were inverted/over-restrictive and now agree with the decoder
(`TestSchemaParametersCredentialRule`, `TestSchemaHeadersRule`), the reference lookup
uses the documented Jaccard metric and refuses cross-kind/numeric-only candidates
(`TestReferenceTokenOverlapIsJaccard`, `TestReferenceLookupRefusesCrossKindCandidates`),
and `channels: 0` is refused (`TestCapabilityValidationPerKind`).

The contract-alignment commit closes the schema/decoder asymmetries a probe found by
making the decoder strict where the schema was strict, not by loosening the schema:

| Direction | Cases | Guard |
|---|---|---|
| decoder accepted, schema rejected | explicit `null` on a declared member; padded `kind`/wire `type`/`access.type`; padded or NBSP voice; whitespace-only credential header | `TestSchemaAndDecoderAgree` grows these; `normalizeJSONForms`/enum and name rules tightened in the decoder |
| schema accepted, decoder rejected | `2.0`/`2e0`/`1e6` integer spellings | `normalizeJSONForms` rewrites integral literals; `TestSchemaNeverRejectsADecoderAcceptedDocument` pins the direction |
| `?kind=` silently ignored | blank, whitespace-only, padded, repeated | 400 + `code:"invalid_request"` (`TestModelReferenceRejectsMalformedRequests`) |

The seven rules plain JSON Schema cannot express are enumerated in
`design/model-taxonomy.md` §5, in the change spec, in the schema `description`, and
pinned by `TestSchemaAgreementGaps` + `TestDocContractEnumeratesTheGaps`.

No UI screenshots: this slice adds no UI (Owner's T0 is data-first; the UI follows in
the Provider/model editor slices).
