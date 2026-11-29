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
- [x] 2.5 `.gitattributes`: pin text files to LF so Windows `gofmt -l` is meaningful
- [x] 2.6 Fix Windows defects exposed by the suite: CAS fsync on a read-only
      handle, unsupported directory fsync, stdio write deadline fallback
- [x] 2.7 Windows-only test guards: helper `.exe`, process-group/deadline
      assertions, path/mode assertions; bashbridge tests are Unix-only

## 3. Verify and close

- [x] 3.1 `openspec validate ci-windows-matrix --strict` passes
- [x] 3.2 Commit/push; the Windows CI job passes on the pushed commit
- [x] 3.3 Record CI run and evidence; archive this change; `openspec validate --specs`

## Evidence

- `evidence/windows-cross-build.txt` — native gofmt/build/vet output
- `evidence/windows-native-test.txt` — full `go test -p 1 ./...` on Windows (exit 0)
- `evidence/linux-affected-tests.txt` — harnessext/producte2e/cmd/keel tests
- `evidence/ci-run.md` — workflow run id, job conclusion, commands
