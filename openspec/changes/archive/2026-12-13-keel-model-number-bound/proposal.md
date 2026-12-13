# Proposal: keel-model-number-bound

> Issue: jixoai/keel#169（PR #153 终审发现、标记为「写面接入前必须修」的潜在 DoS）。
> Base: `origin/main` @ `4362a68c`。

## Why

`internal/modelkind` 的规范化把无界的 JSON 数字字面量交给 `big.Rat.SetString`，
再把数学上取整的结果渲染成完整十进制展开。`big.Rat` 按字面量精确展开指数：

```
1e999999 -> 97.5ms, alloc 33.8MB, amp 158,627x, errMsgLen 1,000,118
```

213 字节的输入产生 34MB 分配与 1MB 错误文本。根因在 `SetString` 本身（约 330 万位
分子），`logsafe.Redact` 不做长度限界，所以错误文本同样无界。schema 入口
（`ValidateSchemaDocument`）走 `santhosh-tekuri/jsonschema`，同一缺陷经
`numValidate` 的 `big.Rat` 复现：270 字节输入分配 7.1MB。

## What Changes

- **先限界，再碰大数**：`checkNumberLiteralBounds` 在 `SetString` 之前执行，三条上限
  互相独立、缺一不可：
  - 字面量 ≤64 字节 —— 64 位整数全程拼写 23 字节，float64 最多 17 位有效数字，
    64 字节覆盖两者且留足符号/前导零/大写指数的余量；
  - `|exponent| ≤ 400` —— 数值字段是 Go `int`（schema 上限 1e8）或 `float64`
    （`durationsSeconds` 上限 600）；float64 的有限范围约 5e-324..1.8e308，
    64 字节尾数最多再平移 63 个十进制位，400 覆盖所有能四舍五入成有限 float64
    的写法，再大就只能放大，没有取值含义；
  - 展开后 ≤20 位 —— 20 位已超过 int64，不可能是本文档的整数。以上两条上限下
    最大的可能整数是 449 位（实测 64 字节尾数 +e400），所以渲染成本从 MB 级
    降到几百字节。
- **超限即拒绝**，不以原拼写透传：透传 `1e999999` 只是把放大器交给下游消费者
  （564 字节文档变 1MB 字面量）。错误文本带截断（前 32 字节 + `…` + 原始字节数），
  消息独立于输入长度。
- **`parameters` 不透明子树豁免**：它是逐模型请求旋钮，schema 只约束属性名，
  两个入口都不转换它，所以 1e999999 与超长整数在那里继续逐字节透传。
- **schema 入口同步限界**：`ValidateSchemaDocument` 在编译校验前调用
  `refuseUnboundedNumbers`，否则编辑器半边仍可被同样的输入放大 7MB。
- **不引入兼容垫片**：超限字面量没有「先接受、后修补」路径，直接拒绝（alpha
  零兼容）。

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `model-taxonomy`：v2 模型文档的数字字面量新增上界（字节、指数、展开位数），
  schema 与解码器两侧 MUST 用同一组上界拒绝超限字面量并返回有界错误文本；
  `parameters` 子树 MUST 不受该上界约束。

## Impact

- 代码：`internal/modelkind/document.go`（`integralLiteral` 签名改为三返回值、
  `checkNumberLiteralBounds`、`refuseUnboundedNumbers`、`truncateNumberLiteral`）、
  `internal/modelkind/schema.go`（`ValidateSchemaDocument` 前置限界）。
- API：无新端点、无签名变化。两个入口对超限字面量从「接受并展开」变为「拒绝」。
- 兼容：alpha 零兼容，无迁移垫片。64 字节 / 指数 400 / 20 位这三条上限覆盖
  文档自身的全部取值面（int64 整数、float64 小数、schema 上限 1e8），所以合法
  文档行为不变。
- 可达性：`LoadDocument`/`ValidateSchemaDocument` 在 `origin/main` 上仍无生产调用方
  （唯一非测试导入是 `internal/harnessapi/model_reference.go`，只用 `Kind`/
  `ReferenceMatch`）。本次按 #169 的要求在写面接入前先修。
