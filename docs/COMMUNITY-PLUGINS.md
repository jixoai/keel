# 社区插件列表与贡献路径

> 状态：**implemented**（change `keel-plugin-ecosystem`）。本文件定义第三方插件如何被
> **单独列出**、如何提交、审查什么、以及为什么「列出 ≠ 官方支持」。
> 官方包作者标准见 [`PLUGIN-AUTHORING.md`](PLUGIN-AUTHORING.md)；目录真源见
> [`PLUGIN-CATALOG.md`](PLUGIN-CATALOG.md)。

## 1. 两个层级，一个目录文件

`plugins/catalog.json` 是唯一的插件目录文件，形状：

```json
{
  "schema": "keel.plugin-catalog/1",
  "official": [ /* 由 plugins/*/plugin.yaml 生成，禁止手写 */ ],
  "community": [ /* 第三方条目，策展；不生成 */ ]
}
```

- **official**：本仓库 `plugins/<id>/` 里的包；由 `keel plugin catalog --write` 从清单生成，
  CI `--check` 对账；受 Keel 发布门、版本门、权限与审批约束。
- **community**：作者自己仓库里的项目；条目由维护者按本文件审查后加入。它是**目录条目**，
  不是仓库内的代码。Keel 不为它做安全审计、兼容承诺或功能背书。

这个分层是硬约束：

- 社区条目 `support: "community"`、显式 `endorsed: false`，且 `id` 不得等于 `keel`
  或以 `keel.` 开头
  （官方命名空间保留）。
- 社区条目 MUST 有 `source.repo`、`source.commit`（完整 40 位 SHA）、`license`、`author`、
  `artifact {url,name,size}` 和发布者自报的 SHA-256；Keel 不下载/独立验证该产物。
- 社区条目不会被官方工具自动安装；用户仍按显式本地路径安装，走同一 durable 审批。
- 两个列表在 API（`GET /v1/plugins/catalog` 的 `official[]` / `community[]`）和 CLI
  （`keel plugin list` / `--community` / `--all`）里分开呈现；社区横幅明确写
  「listed, not endorsed, not supported by Keel」。

## 2. 推荐的项目布局

社区插件放在**作者自己的公开仓库**，不把代码提交进 Keel 主仓。推荐：

```
keel-<name>/                     # 或任意仓库名
├─ plugin.yaml                   # 标准清单，见 PLUGIN-AUTHORING.md
├─ README.md                     # 装了什么、工具参数、权限、已知边界
├─ LICENSE                       # 必须是 OSI 认可的许可证
├─ src/ 或 sidecar.mjs           # 实现
├─ extensibility.json            # 可选；想让创造模式可发现时提供
├─ EXTENSIBILITY.md              # 可选；与 JSON 同步
└─ test/                         # 至少覆盖清单、工具和失败路径
```

`plugin.yaml` 的 `id` 用作者自己的命名空间（如 `acme.analytics`），不要用 `keel.`。
sidecar 入口、环境变量白名单、权限声明按作者标准执行。

## 3. 社区条目格式

条目加在 `plugins/catalog.json` 的 `community` 数组（`keel plugin catalog --write` 会原样
保留该数组，仅校验）。示例：

```json
{
  "id": "acme.analytics",
  "name": "Acme Analytics",
  "version": "0.3.0",
  "description": "Read-only usage summary for a team's sessions.",
  "capabilities": {
    "tools": ["acme_analytics_summary"],
    "hooks": [],
    "triggers": [],
    "commands": [],
    "cli": [],
    "providers": [],
    "slots": []
  },
  "permissions": { "net": ["api.acme.example"] },
  "source": {
    "kind": "external-repository",
    "repo": "https://github.com/acme/keel-analytics",
    "commit": "0123456789abcdef0123456789abcdef01234567",
    "url": "https://github.com/acme/keel-analytics/tree/0123456789abcdef0123456789abcdef01234567"
  },
  "license": "Apache-2.0",
  "author": "Acme",
  "artifact": {
    "url": "https://github.com/acme/keel-analytics/releases/download/v0.3.0/keel-analytics-0.3.0.tgz",
    "name": "keel-analytics-0.3.0.tgz",
    "size": 48213
  },
  "integrity": {
    "algorithm": "sha256",
    "digest": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
    "scope": "release-archive"
  },
  "status": "listed",
  "support": "community",
  "endorsed": false
}
```

字段规则由 `internal/plugincatalog` 强制：

- `id` 合法且不以 `keel.` 开头；不得与 official/其他社区条目重复。
- `version` 是 semver；`name`、`description`、`license`、`author` 非空。
- `source.kind` 固定 `external-repository`；`source.repo`/`source.url` 必须是可解析的
  https URL（不得带 userinfo）；`source.url` 必须指向 `source.repo` 中 `source.commit`
  的 tree/commit；`source.commit` 是完整 40 位小写 SHA。
- `artifact.url` 必须是可解析的 https URL；`artifact.name` 非空；`artifact.size` 为正数。
- `integrity.scope` 固定 `release-archive`；`digest` 是 64 位小写 hex。它是发布者自报值，
  Keel 不下载产物、不独立验证、不验证签名。
- `status ∈ listed|reviewed|delisted`；`support` 固定 `community`；`endorsed` 必须**出现**
  且为 `false`（缺失或 true 都是硬拒绝）。
- `capabilities.tools` 必须是 wire-safe 发布名，且以 `<归一后的 id>_` 开头且后缀非空；
  `commands` 必须是 `<id>:<name>`（name 匹配 `^[a-z][a-z0-9-]{0,31}$`）；`slots` 必须
  以 `<id>.` 开头且后缀非空；`triggers` 必须以 `<id>.` 开头且后缀非空；`hooks` 必须在
  闭集内。这样社区条目不能冒充其他插件或内建工具名。
- 所有文本字段拒绝 C0/C1 控制字符、bidi 覆盖/标记、零宽字符与其它不可见格式字符。

## 4. 提交流程

1. **先按作者标准自检**：`keel plugin validate ./your-plugin --json` 通过；sidecar 跑过
   `go run ./plugins/tools/verifypkg -root <你的 packages 根>`（`-official=false` 表示不套
   官方 name/扩展面文档门）或等价握手。
2. 在作者仓库打 tag / 固定 commit，产出可下载的发布产物，计算 SHA-256。
3. 向 Keel 仓库提 PR，只改两处：
   - `plugins/catalog.json` 的 `community` 数组（加/改/下架条目）；
   - 如需要，更新本文件/`docs/PLUGIN-CATALOG.md` 的说明。
   不要把第三方代码、二进制或大文件带进主仓。
4. PR 描述必须包含：插件做什么、安装命令、工具/权限面、上游服务、许可证、固定 commit、
   产物 SHA-256、与已列同 channel 条目的差异（见 §5）。
5. CI 必须绿：`go test ./internal/plugincatalog ./cmd/keel`、
   `keel plugin catalog --check`（在 `go build` 后）、文档链接/引用检查（如适用）。
6. 至少一名维护者按 §6 审查并批准后合并。合并即出现在 `keel plugin list --community` 和
   API 的 `community[]`；不会进入 `official[]`，也不会被标为 endorsed。

## 5. 同一 channel 的重复

判断重复按**渠道**（供应商服务/API），不按包形状。一个 channel 已被任何条目（包括聚合包）
列出时，新条目必须在三处说明差异：PR 描述、条目 `description`、项目 README：

- 登录/凭据方式；
- 调用的 endpoint/协议；
- 支持的能力与限制；
- 相比已有条目的实际增量。

说不清差异的条目不合并。两个都保留的条目必须在 README 与目录描述里说明共享关系
（例如同一账号额度池）。

## 6. 审查要求

维护者审查的是**列表声明与最低安全卫生**，不是代码质量背书：

- **功能**：作者能给出可复现的安装/调用路径；工具名、版本、权限与 `plugin.yaml` 一致。
- **权限**：`permissions` 是最小集合；`net` 只列实际 host；无硬编码密钥；sidecar env 只
  声明名字。
- **安全**：不要求代码审计，但 MUST 拒绝明显危险项（窃取宿主凭据、绕过审批、未声明的
  破坏性写、下载并执行远程代码作为安装步骤）。
- **许可证**：必须有明确 OSI 许可证；仓库里必须可见 `LICENSE`。
- **来源**：公开仓库 + 固定 commit；条目 `commit` 与审查时的代码一致。
- **完整性**：发布产物的 SHA-256 是发布者自报值；维护者只核对字段，不下载或独立验证。
  不接受「latest」或分支等浮动引用。
- **命名**：不得冒充官方（精确的 `keel`、`keel.*`、官方图标/名称）；`name` 不暗示
  Keel 背书。
- **变更**：新版本 = 新 commit + 新 digest；旧条目不得静默改指向。

`status: reviewed` 只表示列表审查完成；它不表示 Keel 审计了代码，也不改变
`endorsed: false`。

## 7. CI 门

社区 PR 与官方改动共用这些门：

```bash
go test ./internal/plugincatalog ./cmd/keel
go run ./cmd/keel plugin catalog --check
go run ./cmd/keel plugin list --json        # 嵌入目录可解析
```

`--check` 失败意味着目录与包/条目规则不一致；`--write` 会重生成 official 并保留
community。CI 不执行社区代码、不联网、不安装插件。

## 8. 来源与签名期望

- **官方**：包树 SHA-256（`scope: package-tree`）由 `keel plugin catalog --write` 记录；
  安装审批绑定同一 hash；发布二进制有 `SHA256SUMS`。当前没有作者密钥签名，不要声称有。
- **社区**：条目记录 `artifact {url,name,size}` 与发布者自报的 SHA-256
  （`scope: release-archive`）。Keel 不下载、不重打包、不独立验证、不代签名；作者可以自行
  发布 GPG/Sigstore 签名，但目录不验证，也不因此获得官方身份。
- 任何人不得把社区条目的 `support` 改成 `official`，或省略/改成 `endorsed: true`；这是
  字段级拒绝。

## 9. 更新与下架

- **更新**：作者发新版本后提 PR 改同一 `id` 的 `version`/`source.commit`/`integrity`；
  保留 `id` 稳定。
- **下架**：作者要求、仓库消失、许可证变更、发现恶意行为或长期不可用时，维护者把
  `status` 改为 `delisted` 并保留条目（不删除历史），在 PR/commit 里写原因。
- **官方化**：社区插件不会自动变成 official；要进官方目录必须按
  [`PLUGIN-AUTHORING.md`](PLUGIN-AUTHORING.md) 把代码放进本仓 `plugins/<id>/`，通过官方
  门，并由维护者按官方流程审查。官方化后从 community 数组移除并加入 official 生成结果。
