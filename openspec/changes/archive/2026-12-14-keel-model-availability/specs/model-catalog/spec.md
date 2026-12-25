# Delta: model-catalog — 凭据感知的执行状态与问题文案

> Change keel-model-availability (issue #126). The server keeps a complete
> provider `Executable: true` when its credential cannot be resolved, so the
> settings surface MUST read the credential issue, not only the flag.

## ADDED Requirements

### Requirement: 模型执行状态以服务端凭据判定为准

模型行的执行徽标 MUST 由服务端返回的 `enabled`、`executable`、`selectable`
与 `issues` 共同判定，MUST NOT 只读 `executable`：`enabled === false` 或
`executable === false` MUST 判为 `不可执行`；凭据问题（字段为 `access.env`、
`access.ref` 或 `access` 的 issue）MUST 判为 `不可执行`，并向读屏与提示提供原因
`缺少可用凭据：{中文说明}`，即使服务端仍返回 `executable: true`。Provider 自身
`executable === false` 而其模型仍 `executable === true` 时，模型 MUST 判为 `不可执行`，
原因是 `Provider 的配置不完整`；`enabled === true` 且 `executable === true` 且无凭据
issue 时 MUST 判为 `可执行`。服务端未给出该模型或未给出执行事实时 MUST 判为 `未验证`。

#### Scenario: 配置完整但凭据不可解析

- **WHEN** 服务端返回 `executable: true`、`selectable: false` 的模型，
  其 Provider 在 `access.env` 上带
  `access.env (S2API_KEY) is not set in this process …` 的 issue
- **THEN** 模型行渲染 `不可执行`，不渲染 `可执行`
- **AND** 原因包含环境变量名 `S2API_KEY`
- **AND** Provider 徽标渲染 `不可用`

#### Scenario: Provider 不完整而模型完整

- **WHEN** Provider 缺 `api.baseUrl`（`executable: false`），其模型声明完整
  （`executable: true`）且没有 `access.*` issue
- **THEN** Provider 徽标渲染 `不可用`
- **AND** 模型行渲染 `不可执行`，原因提到 `Provider 的配置不完整`
- **AND** 模型参数对话框给出可用的原因，而不是返回 null
- **AND** Provider 徽标 `不可用` 时模型行不渲染 `可执行`

#### Scenario: 识别按字段而不是英文单词

- **WHEN** issue 字段为 `providers.anthropic.access` 或消息里恰好含
  `credential` 但字段不属于 `access` 族
- **THEN** 不按凭据问题处理

### Requirement: Provider 徽标同源判定且 selectable 不是可执行性

`decision` 端点可执行但按设计不可选，因此 `selectable === false` 本身 MUST NOT 判为
`不可执行`。Provider 徽标 MUST 同源判定：带凭据 issue 或 `executable === false` MUST
判为 `不可用`，否则 `已配置`；注册表没有返回该 Provider 行（`/v1/providers` 失败而
设置文档已载入）MUST 判为 `不可用`，MUST NOT 在没有解析事实时声称 `已配置`。

#### Scenario: 注册表缺少 Provider 行

- **WHEN** 设置文档载入成功、Provider 卡片渲染，但 `/v1/providers` 失败且没有
  该 Provider 的解析行
- **THEN** Provider 徽标渲染 `不可用`
- **AND** 不编造凭据原因（`reason` 为空）

#### Scenario: 未知与决策端点

- **WHEN** 页面拿不到模型或执行事实
- **THEN** 徽标渲染 `未验证`
- **WHEN** 模型 `providerType` 为 `decision`、`executable: true`、
  `selectable: false` 且无凭据 issue
- **THEN** 徽标渲染 `可执行`

### Requirement: 服务端问题的主行是中文，原文留在详情

设置页的 `不可用：` 主行 MUST 使用面向读者的中文；凭据 issue MUST 按字段与
已知消息形态给出中文说明。非 `access` 字段的端点问题 MUST 同样给出中文主行：
字段 `api.baseUrl` / 消息 `base URL is required` MUST 显示
`Provider 的接口地址没有通过校验。`，该翻译 MUST NOT 依赖凭据分支（凭据分支只处理
`access.*` 字段）。未识别的消息 MUST 原样呈现，MUST NOT 编造翻译；`access` 字段也只
翻译其唯一已知的服务端句子，其它消息原样透传。服务端原始消息 MUST 保留在次级 mono 行
（`{testID}-raw`），不得丢弃。

#### Scenario: 真实服务端消息

- **WHEN** issue 为 `{field:"access.env", message:"access.env (ANTHROPIC_API_KEY) is not set in this process, no secret named \"ANTHROPIC_API_KEY\" is stored for this tenant, and no API key is configured"}`
- **THEN** 主行包含 `没有找到环境变量 ANTHROPIC_API_KEY`，不含
  `is not set in this process`
- **AND** 原始英文仍出现在次级 mono 行

#### Scenario: 凭据问题的中文说明

- **WHEN** issue 分别为 `access.env` + `is set but empty`、`access.env` + `is not set`、
  `access.ref` + 格式错误、`access.ref` + 无法解析、`access`
- **THEN** 主行分别为环境变量已设置为空值、没有找到环境变量（区分是否启用租户密钥存储）、
  凭据引用格式不对、密钥引用无法解析（区分是否启用租户密钥存储，以及引用是否指向未设置
  的环境变量 `env:NAME` / `${NAME}`）、Provider 没有写凭据引用也没有配置全局 API Key

#### Scenario: 端点问题与未知消息

- **WHEN** issue 为 `{field:"api.baseUrl", message:"base URL is required"}`
- **THEN** `issueCopy` 返回 `Provider 的接口地址没有通过校验。`
- **WHEN** issue 为 `{field:"access", message:"something the server invented"}`
- **THEN** `issueCopy` 原样返回该消息

### Requirement: 触摸宿主上的折叠触发器命中区不小于 44px

触摸宿主（视口宽度 ≤767）上，模型参数对话框的 `高级` 与设置页的 `诊断`
折叠触发器按钮本体 MUST 至少 44×44px；仅给外层包装加 `style` 不算满足。

#### Scenario: 390 打开模型参数

- **WHEN** 视口 390 打开模型参数对话框
- **THEN** `id:model-advanced` 的布局高度 ≥44，且未被裁切
- **AND** 按下后高级字段展开
