# task-log Specification

## Purpose
Keel 的任务账本：任务卡是数据库行，一切变化以追加事件表达，当前状态是事件投影；每次工具调用必须归属任务卡，任务树可跨会话拼接，fork 以 eventSeq 为原点，资源关联只记引用可解绑，bash 只追加执行事实。

## Requirements

### Requirement: 任务卡是数据库行加追加事件

任务卡 MUST 是 DB 行（`task_cards`），其一切变化 MUST 通过追加事件
（`task.created` / `task.updated` / `task.attached` / `task.detached` / `task.closed` / `task.note`）完成，
MUST NOT 就地覆盖历史。任务卡的当前状态 MUST 是事件投影。

#### Scenario: 改标题留痕
- **WHEN** 任务标题从 A 改为 B
- **THEN** 追加一条 `task.updated` 事件；面板显示 B，历史仍可查回 A 与修改时间

#### Scenario: 关闭后可回看
- **WHEN** 任务被关闭
- **THEN** 其全部事件、资源引用与关联工具调用仍可读取，不随关闭删除

### Requirement: 任务事件是账本投影

`task_events` MUST 是从所属会话账本重建的**物化投影**，MUST NOT 直接写入；重建 MUST 幂等，
且与账本中的 `task.created/updated/attached/detached/closed/note` 事件逐条一致。任务树与面板 MUST 只读该投影。

投影 MUST 在落后于账本时从同一账本重建，MUST NOT 引入第二账本、第二事件存储或投影水位表：

- 判定 MUST 比较会话级「账本最新 `task.*` seq」与「投影最新 seq」，两侧 MUST 是索引查询；
- `requireCard`（按卡校验的写与 `Resolve`）、`EnsureCard`、`Panel` 读 MUST 在返回前完成该判定，
  落后即重建该会话投影再读；
- 写路径 MUST 在 commit 之后、把事件写入投影之前，以 `beforeSeq = 该事件 seq` 判定连续性，
  使更早的缺口不会被新事件抬起 head 而永久不可见；
- 重建 MUST 只替换该会话的投影行（一个事务），MUST NOT 重写其他会话或整表；
- 事件行与其卡行 MUST 在同一事务写入：崩溃只允许「两行都没有」，MUST NOT 留下「事件在、卡旧」。

#### Scenario: 重建一致
- **WHEN** 从账本重建 `task_events`
- **THEN** 行数与上述六类 `task.*` 事件数一致，payload 逐条相等；重复重建不产生重复行

#### Scenario: 直接写入被拒
- **WHEN** 任何代码绕过账本直接写 `task_events`
- **THEN** 被拒绝（或在一致性测试中被判失败）

#### Scenario: 崩溃窗口后下一次读自愈
- **WHEN** 一条 `task.*` 已 commit 而进程在投影写入前消失，随后面板读该会话
- **THEN** 面板返回账本已提交的标题/状态与事件，投影最新 seq 等于账本最新 `task.*` seq

#### Scenario: 崩溃窗口后下一次写先修复再校验
- **WHEN** 一条 `task.closed` 已 commit 但未进投影，随后对同一张卡 `Update`
- **THEN** 写路径先重建该会话投影，再以 `ErrCardClosed` 拒绝，账本不追加事件

#### Scenario: 中间缺口不被后续写掩埋
- **WHEN** 投影缺 seq N，随后同一会话成功写入 seq N+1
- **THEN** 写前判定发现 N 未投影并重建，投影含 N 与 N+1 各一次

#### Scenario: 重建只影响落后会话
- **WHEN** 会话 A 的投影落后并触发重建
- **THEN** 同租户会话 B 的 `task_cards` / `task_events` 行数不变

### Requirement: 每次工具调用必须归属任务卡

Harness MUST 为每一次工具调用确定 `taskId`：调用显式携带则用之；未携带时 MUST 归属会话的
初始任务卡（会话启动时自动创建）。无法归属 MUST 拒绝执行并返回类型化错误 `task_id_required`；
指向不存在的卡 MUST 拒绝并返回 `task_not_found`。被拒事实 MUST 记入事件流（tool.result），
模型可读到可解释的错误。内部子代理 MUST 拥有自己的任务卡，并以 `parentTaskId` 指向派生它的卡。

（2026-11-19 B 轴复核裁决：本 requirement 由「模型未带即拒绝」修订为「Harness 先归属、无法归属才
拒绝」。理由：各工具 schema 未把 taskId 声明为 required，字面拒绝会使模型每次调用被卡死；而「每次
调用可归因 + 账本留痕」的保证完整成立，且与下方「会话起步即有卡」自洽。）

归属 MUST NOT 基于落后于账本的投影：初始卡在账本已存在而投影缺失时，归属 MUST 先重建投影并
复用该卡，MUST NOT 再提交第二条 `task.created`。

#### Scenario: 缺省归属初始卡
- **WHEN** 一次工具调用未携带 `taskId`，而会话已有初始任务卡
- **THEN** Harness 把调用归属到该卡（事件携带 taskId），调用正常执行

#### Scenario: 无可归属被拒
- **WHEN** 一次工具调用既未携带 `taskId`、也无法归属到任何任务卡
- **THEN** 调用被拒绝，事件流中记录一次被拒的调用事实，模型看到 `task_id_required`

#### Scenario: 未知卡被拒
- **WHEN** 一次工具调用携带的 `taskId` 在租户内不存在
- **THEN** 调用被拒绝并返回 `task_not_found`，事件流记录被拒事实

#### Scenario: 会话起步即有卡
- **WHEN** 新建一个会话并提交第一条输入
- **THEN** 已存在一张初始任务卡，第一条工具调用即挂在它下面

#### Scenario: 崩溃过的初始卡不重复创建
- **WHEN** 初始卡的 `task.created` 已 commit 但未进投影，随后 `EnsureCard`
- **THEN** 先重建投影并返回账本里的初始卡；账本仍只有一条 `task.created`

### Requirement: 任务树是投影，跨会话可拼接

任务树 MUST 由 `parentTaskId` 关系投影得到；跨会话的子任务（子代理）MUST 通过
`parentTaskId` 拼接进同一棵树。任务事件 MUST 写入所属会话的账本并携带 `taskId`，
MUST NOT 引入第二套全局账本。

#### Scenario: 子代理挂上父卡
- **WHEN** 一个子代理在独立会话中创建自己的卡
- **THEN** 面板把它显示为父卡的孩子，父卡的会话与子卡的会话各自的 seq 仍独立连续

#### Scenario: 迁移后树不变
- **WHEN** 一个会话被迁移到另一个 Group
- **THEN** 任务树的父子关系不变（关系在 DB，不在进程）

### Requirement: fork 以 eventSeq 为原点

fork MUST 只接受一个 `eventSeq` 作为原点，创建新会话并继承该点之前的账本与文件视图；
MUST NOT 要求额外的文件系统版本号。文件视图 MUST 由 `session_snapshot(session_id, eventSeq)` 的
tree hash 解析（O(1)），MUST NOT 复制 manifest 行或字节。fork MUST 创建新的任务卡并以
`parentTaskId` 指向原点所在卡。

#### Scenario: 并行子代理从同一点岔出
- **WHEN** 从 `eventSeq=100` 连续 fork 出三个子代理
- **THEN** 三者看到相同的文件视图，各自的后续写入互不可见，字节与 manifest 行都不重复存储

#### Scenario: 技能版本 A/B 对比
- **GIVEN** 两个技能版本在同一 `eventSeq` 处 fork
- **WHEN** 两个分支执行同一任务
- **THEN** 两条分支的账本可逐事件对比，文件差异可归因到各自分支

### Requirement: 资源关联只记引用，可解绑

任务关联的文件 MUST 以 `(path, hash)` 形式记录（`task.attached`），MUST NOT 复制字节。
解绑 MUST 通过 `task.detached` 事件表达；引用归零后由 GC 回收。MUST NOT 对任务关联的资源承诺
版本语义之外的东西（例如「资源永不变」）；变化通过新事件表达。

#### Scenario: 挂载构建产物
- **WHEN** 一个任务执行完 `pnpm build` 并把 `dist/` 挂到卡上
- **THEN** 卡上出现 `(path, hash)` 引用集合，layerfs 按内容去重，不复制已有字节

#### Scenario: 替换与解绑
- **WHEN** 同一路径被重新挂载为新内容，或资源被显式解绑
- **THEN** 追加新的 `task.attached` / `task.detached` 事件；旧 hash 仍可回看，直到引用归零被 GC

### Requirement: bash 只追加执行事实

bash 调用 MUST 只向任务日志追加：命令、开始/结束时间、耗时、退出码、输出引用
（blob hash + head/tail）。MUST NOT 让 bash 承担任务语义（例如判断「这一步是否完成」）。

#### Scenario: 长命令输出
- **WHEN** 一条命令产生 200MB 输出
- **THEN** 任务日志记录 blob 引用与 head/tail，不内联全文

#### Scenario: 超时转后台
- **WHEN** 一条命令超时被转入后台
- **THEN** 任务日志记录超时事件、后台 pid 与后续可查询的作业引用
