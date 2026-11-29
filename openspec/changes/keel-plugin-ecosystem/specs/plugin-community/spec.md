# plugin-community

## ADDED Requirements

### Requirement: 社区条目与官方条目严格分离

`plugins/catalog.json` MUST 把第三方项目放在 `community[]`，与 `official[]` 分开。
每个社区条目 MUST 显式声明 `support: "community"` 与 `endorsed: false`；缺失
`endorsed` 或写成 `true` MUST 被拒绝。社区 `id` MUST 合法且 MUST NOT 等于 `keel`
或以 `keel.` 开头（官方命名空间保留），MUST NOT 与 official 或其他社区条目重复。
社区 `capabilities.tools` MUST 以归一后的条目 id 为前缀且后缀非空，`commands` MUST 是
`<id>:<name>`（name 匹配命令文法），`slots`/`triggers` MUST 带 `<id>.` 命名空间且后缀
非空，`hooks` MUST 在闭集内。
CLI 与 API MUST 分开呈现两个数组，社区展示 MUST 明确「listed, not endorsed, not
supported by Keel」。

#### Scenario: 冒充官方被拒
- **WHEN** 一个社区条目使用 `id: keel.demo`
- **THEN** 目录校验失败并指出 `community[i].id` 使用了保留命名空间

#### Scenario: 背书标志被拒
- **WHEN** 一个社区条目写 `endorsed: true`
- **THEN** 目录校验失败，条目不进入目录

#### Scenario: 列表不会自动安装
- **WHEN** 用户看到 `keel plugin list --community` 的条目
- **THEN** 安装仍需要显式本地路径与 durable 审批，目录不提供下载/安装动作

### Requirement: 社区条目的来源与完整性

每个社区条目 MUST 包含 `source.kind: "external-repository"`、可解析的 https
`source.repo`/`source.url`（不得带 userinfo）、完整 40 位小写 `source.commit`、
`license`、`author`、`artifact {url,name,size}`（url 为 https、name 非空、size 为正），
以及 `integrity`（`algorithm: sha256`，`scope: release-archive`，64 位小写 hex）。
`source.url` MUST 精确等于 `source.repo` 中 `source.commit` 的 tree 或 commit URL。
`version` MUST 是 semver。所有文本字段 MUST 拒绝 C0/C1 控制字符、bidi 覆盖/标记、
零宽字符与其它不可见格式字符。
更新 MUST 表现为新版本/新 commit/新 digest，MUST NOT 静默改写已发布条目的来源。

#### Scenario: 浮动引用被拒
- **WHEN** 条目的 `source.commit` 是短 SHA 或分支名
- **THEN** 校验失败并指出 `source.commit`

#### Scenario: 缺失许可证被拒
- **WHEN** 条目没有 `license`
- **THEN** 校验失败并指出 `license`

### Requirement: 贡献、审查与 CI 路径

仓库 MUST 在 `docs/COMMUNITY-PLUGINS.md` 与 `CONTRIBUTING.md` 定义第三方路径：
代码在作者独立仓库、主仓只接受 `community[]` 条目与文档；PR 描述 MUST 包含用途、
安装/调用方式、权限面、来源 commit、产物 SHA-256、许可证与同 channel 差异说明。
审查 MUST 覆盖功能可复现性、最小权限、明显的凭据窃取/审批绕过/未声明破坏性写、
许可证、来源固定与命名不冒充官方。CI MUST 运行目录校验与相关 Go 测试，
MUST NOT 执行社区代码、联网或安装插件。

#### Scenario: PR 只加目录条目
- **WHEN** 第三方作者提交社区 PR
- **THEN** diff 只包含 `community[]` 条目（及必要的文档），不把第三方代码或二进制提交进主仓

#### Scenario: CI 不执行社区代码
- **WHEN** 社区 PR 在 CI 中运行
- **THEN** 只做静态目录/文档/Go 测试校验，不执行作者代码，也不访问其服务

### Requirement: 安全与签名期望必须如实陈述

文档 MUST 区分官方包树 SHA-256 与社区发布产物 SHA-256；MUST 明确当前没有作者密钥
签名基础设施，checksum 不是签名，MUST NOT 声称 Keel 已审计、签名或支持社区代码。
`status: reviewed` MUST 只表示列表审查完成。

#### Scenario: 不冒充审计
- **WHEN** 一个社区条目为 `status: reviewed`
- **THEN** 文档与 CLI 仍声明 Keel 未审计代码、未背书、未提供官方支持

#### Scenario: 不冒充签名
- **WHEN** 条目只有 `artifact` 与 `integrity.digest`
- **THEN** 展示/文档称其为发布者自报校验和，不称签名、认证或独立验证

### Requirement: 更新与下架保留历史

社区条目更新 MUST 保留稳定 `id` 并更新 version/commit/digest。下架 MUST 把
`status` 改为 `delisted` 并保留条目与原因，MUST NOT 静默删除历史；官方化 MUST 走
本仓 `plugins/<id>/` 与官方门，完成后从 community 移除并进入 official 生成结果。

#### Scenario: 下架保留可追溯
- **WHEN** 维护者下架一个社区条目
- **THEN** 条目仍在 `community[]`，`status: delisted`，提交说明原因

#### Scenario: 社区不会自动官方化
- **WHEN** 一个社区插件想成为官方插件
- **THEN** 必须把代码迁入本仓 `plugins/<id>/`、通过 `--official` 与官方目录门，并由维护者按官方流程审查
