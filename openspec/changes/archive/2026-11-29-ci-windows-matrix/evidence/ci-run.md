# Windows CI run

- date: 2026-11-29 (Asia/Shanghai)
- branch: `ci/windows-matrix`
- commit: `1a34bba0433764fbd42bec905f5a68a30cc66705`
- workflow: CI run `46221115569`
- job: `test-windows` (`141215805294`)

## Result

`test-windows` conclusion: **success**. Steps:

- gofmt: success
- go vet: success
- go test (`go test -p 1 ./...`): success
- go build: success

The same commit was also run natively on Windows 11 with Go 1.27.3:
`go test -count=1 -p 1 ./...` exited 0 (see `windows-native-test.txt`).

The Linux `test` job remains the authority for `-race`, the PostgreSQL
integration suites, the binary size gate and the plugin catalog. A green
Windows job is not published-asset verification.
