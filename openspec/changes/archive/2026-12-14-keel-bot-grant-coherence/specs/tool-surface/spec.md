# tool-surface delta: keel-bot-grant-coherence

## MODIFIED Requirements

### Requirement: read/write/edit 是薄接口

`read`/`write`/`edit` MUST 只是 file-plugin 的薄接口：解析 `file_manifest`（**会话作用域**）、
调用 layerfs、追加 `fs.write` 事件、并**写穿到执行空间**（若已物化）。它们 MUST NOT 引入第二套
写路径，MUST NOT 在工具层做版本合并或冲突策略（冲突语义属于 file-plugin 契约）。
bash 执行空间的 layerfs MUST 挂在**非根挂载点**（`MountableFileSystem`）：gbash 在 session
初始化时向根 FS 写约 263 次虚拟命令桩（`/bin/*`、`/usr/bin/*`），直接把 layerfs 作为根会让
这些桩污染内容寻址层（`docs/GBASH-CONTRACT.md` §4.2，实测）。

`read` MUST 接受可选 `sessionId`，用于按会话 id 取回另一个会话（例如子代理）的 layerfs
产物。该参数存在且不等于 ambient session 时，调用 MUST 同时满足两条权限要求：
`file.read`（ambient session）与目标会话的 `session.read` 关系；仅有粗粒度 file.read
MUST NOT 读取其他会话。返回的 `hash` MUST 是目标会话 `file_manifest` 中该 path 的 hash
（MUST NOT 重算），分页仍受默认 200 行 / 最大 2000 行边界约束，路径 MUST 先规范化并拒绝
穿越。未提供 `sessionId` 时，权限要求与会话作用域 MUST 与变更前完全一致；
`write`/`edit` MUST 继续只作用于 ambient session。

#### Scenario: write 后 bash 立即可读
- **WHEN** 先 `write a.txt`，再 `bash cat a.txt`
- **THEN** 能读到新内容（写穿生效），不需要重新物化，且 layerfs 中不出现 gbash 的命令桩

#### Scenario: read 支持分页
- **WHEN** 读取一个超大文本文件
- **THEN** 支持 offset/limit 分页，默认返回有界片段并标注总行数

#### Scenario: 按子会话 id 取回产物
- **WHEN** 父会话调用 `read {path:"artifacts/a.html", sessionId:"<子会话>"}`
- **THEN** 返回子会话 manifest 中该 path 的内容与完全相同的 hash
- **AND** 权限判定要求 ambient `file.read` 与目标会话 `session.read` 同时通过
- **AND** 缺少目标会话关系时回答 permission denied，不返回任何字节
