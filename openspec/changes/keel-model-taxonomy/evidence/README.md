# Evidence: keel-model-taxonomy (slice 1)

Field matrix and design decisions: `design/model-taxonomy.md` (repo root).

| File | What it pins |
|---|---|
| `modelkind-test.txt` | `go test ./internal/modelkind/ -v`: every kind round-trips, v1 rejection, unknown kind, per-kind capability validation, reference matching (exact/alias/family/token, miss = no facts), reference confidence marking, table validation |
| `model-reference-http-test.txt` | `go test ./internal/harnessapi/ -run ModelReference -v`: GET /v1/models/reference hit/miss/batch/errors/tenant gate |
| `route-matrix-test.txt` | `go test ./internal/httpapi/ -run TestEveryV1Route...` + `go test ./internal/accessgate/ -run TestModelReferenceUsesModelRead`: the new route is declared (`model.read`) and covered |
| `gates.txt` | `gofmt -l`, `go vet ./...`, `openspec validate --strict`, `node site/scripts/check-citations.mjs`, race tests for affected packages |

No UI screenshots: this slice adds no UI (Owner's T0 is data-first; the UI follows in
the Provider/model editor slices).
