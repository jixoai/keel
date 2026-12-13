# Proposal: keel-number-bound-shared

> Issue: jixoai/keel#258（PR #255 的子代理在收尾时发现的 out-of-scope 项）。
> Base: `origin/main` @ `d6be3a93`.

## Why

`internal/modelkind` 在 #255 里被限界了，但同一类 `big.Rat` 放大在另外四个包仍
然成立：`santhosh-tekuri/jsonschema` 的 `objCompiler.numVal`（编译期）与
`validator.numValidate`（校验期）都会对 `const`/`minimum`/`maximum`/
`multipleOf` 调用 `big.Rat.SetString`，而下面四个包**直接**调这个库、输入**不是**
keel 构造的：

| 入口 | 不可信来源 | 实测（213 字节输入，本次修复前） |
|---|---|---|
| `internal/agenttool/registry.go` | 插件声明的工具参数 schema + 模型给出的参数 | 编译 schema 3.87MB；校验实例 3.18MB |
| `internal/durable/structured.go` | 工具返回的 `structuredOutput` | 校验实例 10.84MB |
| `internal/durable/tool.go` | 工具 `Parameters` schema + 模型给出的参数 | 编译 schema 4.29MB；校验实例 11.91MB |
| `internal/modelprovider/validate.go` | 插件内联/`SchemaSet` 里的 provider schema | 编译 schema 3.85MB（`multipleOf` 变体 7.00MB） |

#255 实测的参考数字是 213 字节 → 1,000,118 字节错误文本 + 32.6MB 分配（解码
路径）、270 字节 → 7.4MB（jsonschema 路径）。本 issue 的输入比模型文档那条更
接近真实攻击面：安装一个声明恶意 schema 的插件、或让工具返回带 `1e999999` 的
结构化负载，就能触发同样的放大。

## What Changes

- **抽出共享限界包** `internal/numbound`：把 #255 已经推导好的三条界限
  （`MaxExponent = 400`、`MaxIntegralDigits = 20`，值尺度而非拼写长度）从
  `modelkind` 抽成包，配 `CheckLiteral` / `Inspect` / `CheckValue`。
  `modelkind` 改为委托它（`maxNumberExponent = numbound.MaxExponent` 等），
  **行为与错误文本一字不改**，62 个既有 modelkind 测试原样通过。
- **四个调用点在做 jsonschema 之前限界**，且**每处都覆盖两个方向**：
  - `agenttool/registry.go`：`compileSchema`（插件 schema 文档）+
    `ToolRegistry.Validate`（模型参数实例）；
  - `durable/tool.go`：`compileJSONSchema`（`Parameters`/`StructuredOutputSchema`）
    + `validateAgainst`（模型参数实例）；
  - `durable/structured.go`：`structuredOutputError`（工具返回的实例值）；
  - `modelprovider/validate.go`：`compileInlineSchema`（内联文档 +
    `SchemaSet.Validate`，两个入口共用一个编译函数）。
- **没有 trust 豁免**：四处输入全部来自插件/模型/工具，无可信子树。模型文档的
  `parameters` 不透明豁免仍只存在于 `modelkind`（`refuseUnboundedNumbers`），
  不进共享包，所以不会把「文档不透明子树」的例外错误地扩散到工具参数。
- **超限即拒绝**，错误文本有界（`TruncateLiteral`：前 32 字节 + 原始字节数），
  拒绝路径实测 5–15KB 分配、154–255 字节错误文本。
- **alpha 零兼容**：无 feature flag、无 legacy 路径、无「先接受后修补」。

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `model-catalog`：JSON 数字字面量在进入精确有理数比较之前 MUST 有界。四个
  校验入口（agenttool / durable×2 / modelprovider）MUST 在调用
  `santhosh-tekuri/jsonschema` 之前对待校验实例**和** schema 文档本身施加同一
  组界限（`|指数| ≤ 400`、展开整数 ≤ 20 位）；超限 MUST 拒绝并返回 <1KB 错误
  文本，MUST NOT 透传原始拼写。`modelkind` 的 `parameters` 不透明豁免 MUST NOT
  扩散到这些入口。

## Impact

- 代码：新增 `internal/numbound/{numbound.go,numbound_test.go}`；修改
  `internal/modelkind/document.go`（委托）、`internal/agenttool/registry.go`、
  `internal/durable/{structured.go,tool.go}`、`internal/modelprovider/validate.go`。
- API：无新端点、无签名变化。四个入口对超限字面量从「接受并展开」变为「拒绝」。
- 兼容：alpha 零兼容。合法输入行为不变——既有 4 个包的全部测试通过，且新增
  反向用例（真实数值约束 `multipleOf: 0.5`、`minimum: 1e-9`）证明不误伤。
- 引用锁：`site/citations.lock.json` 不含这五个文件的任何锚点（已核对），本 PR
  不动它。
- 冲突面：不触碰 `internal/modelkind` 行为、`site/citations.lock.json`、
  `scripts/web-tests-shards.json`、`.github/workflows/`、session-freeze / device
  文件（属于 #260/#261/#262）。
