# model-catalog — 共享数字字面量上界（delta）

> Change keel-number-bound-shared（issue #258，PR #255 的 out-of-scope 收尾）。
> `model-catalog` 是 provider / 工具 schema 的既有能力；本 delta 只追加一条数值
> 资源边界要求，其余能力面（逐模型事实词汇、合并语义、价格、probe）不变。
> #255 已在 `modelkind` 内建立同一组界限；本 delta 把它作为共享包
> `internal/numbound` 施加到另外四个直接调用 `santhosh-tekuri/jsonschema` 的入口。

## ADDED Requirements

### Requirement: 进入精确有理数比较前数字字面量必有界

任何把插件声明或模型/工具产出的 JSON 交给 `santhosh-tekuri/jsonschema` 的入口，
MUST 在调用该库之前对**待校验实例**与**schema 文档本身**同时施加以下界限：

- 有效十进制指数绝对值 MUST ≤ 400（`numbound.MaxExponent`）；
- 数学展开后的整数位数 MUST ≤ 20 位（`numbound.MaxIntegralDigits`）；
- 上述判断 MUST 只做 O(len) 字符串扫描，MUST NOT 在此之前构造 `big.Int` /
  `big.Rat` 展开。

理由：该库的 `objCompiler.numVal`（编译期）与 `validator.numValidate`（校验期）
对 `const`/`minimum`/`maximum`/`multipleOf` 调用 `big.Rat.SetString`，指数被逐字
展开（`1e999999` 约 330 万位）。schema 文档里的 `const`/`minimum` 与实例里的
`1e999999` 是同一放大的两个方向，只限一侧另一侧仍可达。

超出界限 MUST 以错误拒绝，MUST NOT 以原始拼写透传；错误文本 MUST 有界（不随输入
长度增长），MUST 点名被拒字面量与原因。

#### Scenario: 插件 schema 携带放大字面量

- **WHEN** 一个 213 字节的插件声明 schema 在 `minimum` 写 `1e999999`
- **THEN** `agenttool` 注册、`durable` 参数编译、`modelprovider` 内联/`SchemaSet`
  编译都 MUST 拒绝
- **AND** 拒绝 MUST 分配 <64KB、错误文本 MUST <1KB（修复前实测 3.87–4.29MB）

#### Scenario: 实例值携带放大字面量

- **WHEN** 一个 213 字节的模型参数或工具 `structuredOutput` 含 `1e999999`
- **THEN** `agenttool.Validate`、`durable.validateAgainst`、
  `durable.structuredOutputError` 都 MUST 拒绝
- **AND** 拒绝 MUST 分配 <64KB、错误文本 MUST <1KB（修复前实测 3.18–11.91MB）

#### Scenario: 合法数值不受影响

- **WHEN** schema 或实例使用真实数值约束（`multipleOf: 0.5`、`minimum: 1e-9`、
  `maximum: 1000`）
- **THEN** 四个入口 MUST 接受，且越界值 MUST 仍由 schema 自身规则拒绝
  （MUST NOT 报成数值上界错误）

#### Scenario: 共享界限不扩散不透明豁免

- **WHEN** 工具参数或 provider schema 里出现超限字面量
- **THEN** MUST 拒绝
- **AND** `modelkind` 对 `models[].parameters` 的不透明豁免 MUST NOT 应用于这些
  入口（它们是校验输入，不是不透明值内容）

#### Scenario: modelkind 行为不漂移

- **WHEN** `modelkind` 的内部界限改为委托 `numbound`
- **THEN** 全部既有 modelkind 测试（62 个，含错误文本断言、分配预算与负向对照）
  MUST 原样通过，错误文本 MUST 逐字节不变
