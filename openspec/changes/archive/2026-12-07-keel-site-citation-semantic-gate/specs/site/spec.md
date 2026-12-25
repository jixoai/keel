# Spec delta: site（keel-site-citation-semantic-gate）

## ADDED Requirements

### Requirement: 语义引用锁

站点中每条 `path:line` citation MUST 被 `site/citations.lock.json` 固定：锁 MUST 记录目标路径、
行号、目标行规范化文本的 SHA-256，以及每个页面的 citation 多重集。站点构建 MUST 在以下任一
条件成立时失败：

- 页面 citation 多重集与锁不一致（新增、删除或改指行号）；
- 任一目标行不存在、越界、为空，或其规范化文本哈希与锁不同；
- 锁缺失、版本未知或不是合法 JSON。

锁的 `documents` 中每个 citation key MUST 在 `targets` 中存在对应条目，且哈希 MUST 是
64 位小写十六进制；`targets` 中未被任何页面引用的孤儿条目 MUST 视为锁损坏。

刷新命令 MUST 是显式的（`--update` / `citations:update`），且 MUST 拒绝写入缺失、越界或空行
目标。锁文件 MUST 是确定性的：排序稳定，不写时间戳或绝对路径。贡献者修改被引源码行号后
MUST 先在 en/zh 两个页面核验并更新锚点，再刷新锁；MUST NOT 用 `--update` 掩盖语义错误的
重指向。

#### Scenario: 源码行移动后构建失败
- **WHEN** 被 citation 使用的源码行被移动或文本被编辑，而锁未刷新
- **THEN** `pnpm --dir site build` 在 citation gate 失败，并指出 `path:line` 与变化后的行文本

#### Scenario: citation 改到非空但无关的行
- **WHEN** 页面 citation 从 `internal/harnessapi/api.go:483` 改为同文件另一个非空声明
- **THEN** citation gate 以「citation set differs from the lock」失败

#### Scenario: 锁被裁剪后失败
- **WHEN** 锁的 `documents` 引用了一个已被删除的 target，或 `targets` 整段缺失
- **THEN** citation gate 失败并指出缺失的 target 或 targets map

#### Scenario: 刷新拒绝坏锚点
- **WHEN** 页面 citation 指向空行、越界行或不存在的文件时运行刷新命令
- **THEN** 命令拒绝写锁并列出每个坏锚点

#### Scenario: 锁 diff 可 review
- **WHEN** 贡献者只更新一个页面的 citation 并刷新锁
- **THEN** 锁 diff 只包含该页面列表与对应目标行的变化，不出现无关路径、时间戳或绝对路径

#### Scenario: 双语同批
- **WHEN** 一个被引源码行移动
- **THEN** 英文与中文页面在同一次提交内更新为同一新锚点，且两页的 citation 多重集与锁一致
