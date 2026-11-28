# Tasks: fix-windows-nonascii-runtime

## 1. Reproduce and isolate

- [x] 1.1 v0.6.1 真实资产 + 中文 exe + 中文 `KEEL_HOME`：initdb FATAL `invalid byte sequence`
- [x] 1.2 中文 exe + ASCII `KEEL_HOME`：PASS
- [x] 1.3 ASCII exe + 中文 `KEEL_HOME`：FAIL
- [x] 1.4 中文 `KEEL_HOME` + ASCII `KEEL_PG_DIR`：PASS → 数据路径没问题，runtime 路径是根因
- [x] 1.5 证据：`../../keel-windows-verification/evidence/release-v0.6.1/27*.txt`

## 2. Fix

- [x] 2.1 `runtimeRoot()`：Windows + 非 ASCII 路径 → `%LOCALAPPDATA%\Keel\runtime\<version>`
- [x] 2.2 ASCII home/非 Windows 行为不变；数据/tenant 仍在 `$KEEL_HOME`
- [x] 2.3 Windows-only 单元测试（非 ASCII home → ASCII fallback；ASCII home → 原路径）
- [x] 2.4 `gofmt`、`go vet ./...`、`go test ./cmd/keel`、Windows 测试二进制通过

## 3. Release v0.6.2

- [ ] 3.1 `cmd/keel/main.go` version → `0.6.2`；RUNBOOK/站点说明 fallback
- [ ] 3.2 `openspec validate fix-windows-nonascii-runtime --strict` 通过
- [ ] 3.3 提交/推送 main；tag `v0.6.2`；CI release workflow 成功
- [ ] 3.4 下载 v0.6.2 Windows 资产并校验 SHA-256
- [ ] 3.5 真实资产：中文 exe + 中文 `KEEL_HOME` 首启 health/ready 200，runtime 在 ASCII 缓存，
      数据在中文 home
- [ ] 3.6 真实资产：普通路径 smoke（version/start/ready）+ 会话/重启 + 看板 + 系统集成 +
      `update --check`
- [ ] 3.7 v0.6.1 发布页加 known-issue 说明（含中文 home 请用 v0.6.2），不改 v0.6.1 资产

## 4. Close

- [ ] 4.1 更新 `keel-windows-verification` 的验收矩阵：v0.6.1 partial / v0.6.2 PASS
- [ ] 4.2 归档本 change；`openspec validate --specs`（记录既有警告基线）
- [ ] 4.3 提交/推送归档与最终报告

## Evidence

- `evidence/repro.md` — 三组隔离测试与 initdb 错误
- `evidence/preview-embedded.md` — 0.6.2 内嵌预览在中文 home 的解压/首启/重启（发布前）
- `evidence/fixed.txt` — 0.6.2 构建/Windows 测试/真实资产中文路径结果
- `evidence/release-v0.6.2.md` — tag/CI/SHA/资产复验
