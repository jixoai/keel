# model-taxonomy — 数字字面量上界（delta）

> Change keel-model-number-bound（issue #169）。`model-taxonomy` 能力由仍在途的
> change `keel-model-taxonomy` 引入（尚未归档到 `openspec/specs/`），本 delta 在它
> 之上追加一条数值资源边界要求：v2 文档的数字字面量在进入 `big.Rat` 之前必须有界，
> 两侧入口（解码器与 schema 校验器）用同一组上限。
> 其余能力面（kind、能力表、wire、参考表、查询接口）不变。

## ADDED Requirements

### Requirement: 数字字面量在展开前有界

v2 模型文档中落在非 `parameters` 位置的每个 JSON 数字字面量 MUST 在任何大数
展开（`big.Rat` 或等价的精确有理数运算）之前通过三条相互独立的上界：

- 字面量长度 MUST ≤64 字节；
- 指数绝对值 MUST ≤400；
- 数学展开后的整数位数 MUST ≤20 位。

超出任一条 MUST 以错误拒绝整份文档，MUST NOT 以原始拼写透传。理由：指数在
精确有理数中被逐字展开（`1e999999` 约 330 万位），透传只会把放大器交给下游
消费者。上限取值 MUST 覆盖该文档自身的取值面（Go `int` 字段、`float64` 字段与
发布 schema 的数值上界），使得任何合法文档不受影响；上限 MUST NOT 取「足够大」
的量级（如 1e6 字符）。

MUST `parameters` 子树豁免：它是不透明的逐模型请求旋钮，schema 只约束属性名，
两个入口都不转换其数值，任意长度数字 MUST 逐字节保留。

#### Scenario: 指数展开放大被拒

- **WHEN** 一个 213 字节文档在 `capabilities.contextWindow` 写 `1e999999`
- **THEN** 文档载入失败，错误文本 MUST ≤几百字节且点名该数字与超限原因
- **AND** MUST NOT 分配 MB 级内存、MUST NOT 在错误中输出十进制展开

#### Scenario: 两侧入口一致

- **WHEN** 同一份带超限字面量的文档分别交给解码器与 schema 校验器
- **THEN** 两者都拒绝，且都用同一组上界；schema 校验器 MUST NOT 因内部
  `big.Rat` 比较而放大

#### Scenario: 合法大值仍接受

- **WHEN** 文档写 `1e6`、`2e0`、`2.0`、`1e8` 或 float 字段的 `1e-21`/`1e-300`
- **THEN** 解码器与 schema 校验器都接受，整数字面量 MUST 归一并按原语义解码

#### Scenario: 不透明参数透传

- **WHEN** `models[].parameters` 写入任意长度整数或 `1e999999`
- **THEN** 两个入口都接受，MUST 逐字节保留原拼写
