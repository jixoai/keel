# site Specification

## Purpose
Keel 官网与文档站契约：site/ 静态构建并部署到 GitHub Pages 自定义域 keel.jixoai.com，构建失败即不发布；EN/ZH 双语对等，Core 与 Harness 两条主线齐备，每条路径/行号引用必须可解析，架构事实保持新鲜并由质量门兜底。

## Requirements

### Requirement: 站点与部署

站点 MUST 是静态构建（`site/`），构建产物 MUST 部署到 GitHub Pages 的自定义域
`https://keel.jixoai.com`（CNAME 已指向 `jixoai.github.io`），部署 MUST 由 GitHub Actions 自动完成
（push 到 main 触发，构建失败即不部署）。

#### Scenario: 构建成功
- **WHEN** 推送文档改动到 main
- **THEN** Actions 构建通过并发布；`https://keel.jixoai.com/` 返回 200 且页面为新内容

#### Scenario: 构建失败不发布
- **WHEN** 站点构建失败（断链/坏代码块/缺失页面）
- **THEN** 工作流失败且线上保持上一版（不留半成品）

### Requirement: 双语对等

站点 MUST 提供中文与英文两套完整导航与页面，两者 MUST 一一对应（同一路径、同一章节结构），
顶部 MUST 可切换语言且保持当前页面。

#### Scenario: 语言切换保位
- **GIVEN** 位于 `/zh/harness/plugins/lifecycle`
- **WHEN** 切换到 English
- **THEN** 落到 `/harness/plugins/lifecycle`（对应页），而不是首页

### Requirement: Core 主线（原理 + 二次开发）

Core 文档 MUST 覆盖：架构总览、事件账本与提交分类、内核与 PI loop、服务图与 loadout、handoff 与
背压、事件种类与 Harness API 契约、存储（PG/CAS/溢出）、以及**二次开发**：嵌入 runtime、写服务描述符、
接外部 backend、写 provider 适配器、测试与验收（含 `acceptance-all` 口径）。

#### Scenario: 二次开发可照做
- **WHEN** 开发者按「写一个服务描述符并接入 runtime」一页操作
- **THEN** 能跑通示例（命令与代码可复制），并在本地看到该服务被 ACTIVE

### Requirement: Harness 主线（架构 + 插件标准）

Harness 文档 MUST 覆盖：一次输入的完整路径（账本→claim→loop→工具→提交→投影）、流式与部分提交、
审批/问句、恢复与压缩、插件宿主；以及**插件开发标准**：清单 schema、三种 kind（in-process/sidecar/
webview）、生命周期与可逆副作用、权限与审计、UI 承载（webview+react+solid-glass）、测试与 conformance、
创造模式。

#### Scenario: 插件从零到可用
- **WHEN** 开发者按插件标准写一个 `webview` 插件
- **THEN** 文档给出的脚手架可直接安装并启用，插件 UI 在宿主中打开

### Requirement: 严谨性与可验证性

文档 MUST 与代码事实一致（关键断言带 `path:line` 或命令）；MUST NOT 出现已实现但不存在的说法
（如 `plugin.yaml` 若未实现则不得写成已实现）；术语 MUST 统一为 Harness（`AgentAPI`/`AgentBackend`
保留并注别名）。

#### Scenario: 事实对表
- **WHEN** 审查任一页的技术断言
- **THEN** 都能在仓库中找到对应实现或命令证据

### Requirement: 质量门

站点 MUST 通过：构建零错误、双语页面集合相等、死链检查、代码块 lint（Go/TS 可编译或可解析）、
部署后 smoke（首页/两条主线入口/插件标准页/语言切换均 200）。英文树 MUST NOT 出现 CJK 字符：
**源扫描**（`site/docs/**` 的英文 markdown，排除 `zh/` 与 `public/`）与**渲染扫描**（构建出的
英文页面正文）MUST 使用同一份字符规则，任一输入命中即失败。渲染扫描是权威判据（它看的是读者
看到的文本）；源扫描 MUST 能在 PR 阶段独立运行，不依赖 vitepress 构建产物，命中时 MUST 报告
`docs/<page>.md:<line>`。两道门 MUST 由单测以正负控证明退出码（命中为 1、干净为 0），且单测
MUST 在 PR CI 中运行。

#### Scenario: 死链被拦
- **WHEN** 页面引用不存在的路径
- **THEN** 构建/检查失败并指出来源页与目标

#### Scenario: 英文页引用中文小节标题
- **WHEN** 英文页把 `docs/RUNBOOK.md` 的中文标题「决策面（审批/问句）」原样写进句子
- **THEN** 源扫描以 `docs/<page>.md:<line>` 失败，渲染扫描以命中页失败，`pnpm --dir site build`
  两份输入都拦截

#### Scenario: 中文页不受影响
- **WHEN** `site/docs/zh/` 下的页面使用中文（含引用同一中文小节标题）
- **THEN** 两道 EN 门都不报错，双语对等门照常检查页面集合

#### Scenario: 源扫描早于构建
- **WHEN** PR 作者只改了 `site/docs/harness/<page>.md` 且引入了 CJK，未运行构建
- **THEN** PR CI 的 `site EN purity` step 直接以源行失败，不等待 vitepress，也不等到合并后的部署

### Requirement: 架构事实新鲜度

站点的架构/插件/恢复类页面 MUST 与当前主线的事实一致：每条关键技术断言 MUST 带
`path:line` 或可复制命令；主线 change 归档或产品大版本发布后 MUST 在同一轮交付内
对表这些页面（旧架构叙述不得继续在线）。

#### Scenario: 主线归档后的对表
- **WHEN** 一个主线 change 归档（或发布新的产品 tag）
- **THEN** 架构类页面的叙述、术语、命令与版本号与该主线/版本一致；旧架构说法已删除或改写

#### Scenario: 引用可验
- **WHEN** 页面断言某代码位置
- **THEN** `path:line` 指向当前仓库的真实位置（引用门 100% 命中），不指向空行或已删除文件

#### Scenario: 下载与版本一致
- **WHEN** 站点发布新的下载版本
- **THEN** 首页 CTA、下载页资产名与链接、SHA256SUMS 链接均指向该版本，且全部 200

#### Scenario: 双语同批
- **WHEN** 一个页面被改写
- **THEN** 英文与中文同路径页面在同一次提交内同步（`parity` 门通过），不出现单边旧内容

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

### Requirement: Install scripts are published at the site root

The site MUST publish `install.sh` and `install.ps1` as root-level static
assets from `site/docs/public/`, and the build MUST fail when either is missing
from `dist/` or `install.sh` is not executable, so the previous Pages revision
stays online.

#### Scenario: Build output contains root scripts
- **WHEN** `pnpm --dir site build` completes
- **THEN** `site/dist/install.sh` (executable) and `site/dist/install.ps1` exist
  as files at the output root
- **AND** a missing script or a non-executable `install.sh` fails the build

### Requirement: Both locale download pages document the one-line installers

The English and Chinese download pages MUST show the one-line commands at the
top, the explicit root URLs and the static-host `User-Agent` limitation,
install locations, mirror/override variables, dry-run and uninstall notes.

#### Scenario: Bilingual download pages
- **WHEN** the English (`/downloads`) and Chinese (`/zh/downloads`) pages are
  built
- **THEN** both show `curl -fsSL https://keel.jixoai.com/install.sh | sh` and
  the 5.1 one-liner
  `irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex`
- **AND** both state that `/install.sh` and `https://keel.jixoai.com/install.ps1` are explicit
  because GitHub Pages cannot route by `User-Agent`, and note that GitHub
  Pages serves `.ps1` as octet-stream (byte[]) on 5.1, hence the raw text/plain
  source
- **AND** parity, dead-link, citation and English-purity gates still pass
