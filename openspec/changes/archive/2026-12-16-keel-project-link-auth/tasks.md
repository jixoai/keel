# Tasks: keel-project-link-auth

> 来源 #305 A 轴复核。基线 `origin/main` @ `cfe7d758`。切片顺序即 PR 顺序；本 change 只改
> project-side 写入口的授权，不改 store schema 与公开 API 形状。

## 1. Fail-closed 写前校验

- [x] 1.1 `POST /v1/projects`：解析 source Session 后、`CreateProjectBundle` 前调用
      `authorizeSessionResource(..., KeySessionRead)`；拒绝时不创建 Project。
- [x] 1.2 `POST /v1/projects/{id}/sessions`：解析 `sessionId` 后、store 写入前校验
      `KeySessionRead`；拒绝时不写 `project_sessions` / `project_members`。
- [x] 1.3 `DELETE /v1/projects/{id}/sessions/{sessionId}`：删除前校验 `KeySessionRead`；
      拒绝时原关联保留。
- [x] 1.4 复用 Session 侧路由的同一 helper 与 403 语义；不存在与不可读统一 fail-closed，
      不新增暴露存在性的分支。

## 2. 注释与规格

- [x] 2.1 `internal/accessgate/matrix.go` Work IA 注释改为准确描述所有 project↔session
      写入口（含 create 的 source Session）额外校验 `session.read` 可见性。
- [x] 2.2 OpenSpec delta：`work-navigation` 增加“关联/解除/从 Session 新建被拒且无副作用”
      与“可读路径不变”的场景。

## 3. 测试（真实 SQLite store）

- [x] 3.1 不可读 Session 的 link / unlink / create-with-source 均被拒；link 后
      `project_sessions` 与 `project_members` 不变、unlink 后原行仍在、create 后 Project
      行数不变。
- [x] 3.2 同一 fixture 下可读 Session 的 link / unlink / create-with-source 仍成功，
      成功响应形状未变。
- [x] 3.3 fakeAccess 增加按 Session id 拒绝的测试缝（与既有 `deniedBotIDs` 同构），
      并断言不可读与不存在返回同一 403 形状。

## 4. Verification gates

- [x] 4.1 `go test ./internal/harnessapi -run 'Project|WorkIA' -count=1` 通过。
- [x] 4.2 `go test ./internal/store -run Project -count=1` 通过。
- [x] 4.3 `go vet ./...` 通过；`gofmt -l .` 无输出。
- [x] 4.4 `pnpm exec openspec validate keel-project-link-auth --strict` 通过。
- [x] 4.5 `node site/scripts/check-citations.mjs` 通过（若行号引用受影响）。
