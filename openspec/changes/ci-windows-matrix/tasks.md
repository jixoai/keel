# Tasks: ci-windows-matrix

## 1. Audit

- [x] 1.1 `GOOS=windows go build ./...` / `go vet ./...`: enumerate blockers
- [x] 1.2 Separate Unix-only harnesses from shipping commands; keep Windows job
      a compile/unit gate (no PostgreSQL service)

## 2. Implement

- [x] 2.1 `.github/workflows/ci.yml`: add `test-windows` on `windows-latest`
      with gofmt, go vet, `go test -p 1 ./...`, go build
- [x] 2.2 Tag Unix-only harnesses `//go:build !windows`: cmd/chaos, cmd/e2e,
      cmd/r1diff, cmd/mcpappload
- [x] 2.3 Tag Unix-only tests `//go:build !windows` (producte2e process test,
      harnessext sidecar/creation/tool-wire/permission tests); move neutral
      helpers to `helpers_test.go`
- [x] 2.4 Local `GOOS=windows go build/vet` pass; Linux affected packages pass

## 3. Verify and close

- [x] 3.1 `openspec validate ci-windows-matrix --strict` passes
- [ ] 3.2 Commit/push; the Windows CI job passes on the pushed commit
- [ ] 3.3 Record CI run and evidence; archive this change; `openspec validate --specs`

## Evidence

- `evidence/windows-cross-build.txt` — GOOS=windows build/vet output
- `evidence/linux-affected-tests.txt` — harnessext/producte2e/cmd/keel tests
- `evidence/ci-run.md` — workflow run id, job conclusion, commands
