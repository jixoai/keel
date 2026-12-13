# Tasks: keel-number-bound-shared

> Issue: jixoai/keel#258. Base: `origin/main` @ `d6be3a93`.
> 门禁：`go build ./... && go vet ./...`；
> `go test ./internal/numbound ./internal/modelkind ./internal/agenttool ./internal/durable ./internal/modelprovider`；
> `gofmt -l .` 空、`node site/scripts/check-citations.mjs` 通过。

## 1. 复现与定位

- [x] 1.1 逐入口复现放大（修复前，`runtime.MemStats` 前后差，213 字节输入）：
      agenttool 编译 schema 3.87MB / 校验实例 3.18MB；durable `structuredOutput`
      10.84MB、工具参数 11.91MB、schema 4.29MB；modelprovider 内联 schema 3.85MB
      （`multipleOf` 变体 7.00MB）。数字见 `evidence/before-after.txt`。
- [x] 1.2 确认放大发生在库内部两处：`objCompiler.numVal`（编译期，
      `const`/`minimum`/`maximum`/`multipleOf`）与 `validator.numValidate`
      （校验期）。因此每处都要覆盖「schema 文档」与「实例」两个方向。
- [x] 1.3 确认四处输入全部不可信：插件声明的工具 schema、模型给出的参数、工具
      返回的 `structuredOutput`、插件声明的 provider schema。无一处是 keel 构造，
      故不需要 issue 的 option 3（trusted 标注），也没有为任一处静默跳过。

## 2. 共享包 `internal/numbound`

- [x] 2.1 抽 `MaxExponent = 400` / `MaxIntegralDigits = 20` 与 O(len) 解析
      （`parseNumberValue`/`shiftExponent`/`parseNumberExponent`），值与推导沿用
      #255，未重写推导。
- [x] 2.2 `Inspect(literal) Violation` 汇报被触发的界限与测量值，供有自己的错误
      措辞的调用者（`modelkind` 写「model document integer」）使用。
- [x] 2.3 `CheckLiteral` / `CheckValue` 渲染通用拒绝文本，走
      `TruncateLiteral`（前 32 字节 + 原始字节数），文本不随输入增长。
- [x] 2.4 不把 `modelkind` 的 `parameters` 不透明豁免带进共享包：那是模型文档
      自己的例外，工具参数/schema 里没有等价的不透明子树。
- [x] 2.5 `modelkind` 改为委托：`maxNumberExponent = numbound.MaxExponent`、
      `checkNumberLiteralBounds` 读 `numbound.Inspect` 并保留原措辞，
      `truncateNumberLiteral = numbound.TruncateLiteral`。删除重复的解析实现。

## 3. 四个调用点（每处两个方向）

- [x] 3.1 `agenttool/registry.go`：`compileSchema` 前置 `CheckValue(doc)`（插件
      schema）；`ToolRegistry.Validate` 在 `sch.Validate(inst)` 前
      `CheckValue(inst)`（模型参数）。
- [x] 3.2 `durable/tool.go`：`compileJSONSchema` 前置 `CheckValue(doc)`（
      `Parameters`/`StructuredOutputSchema`，缓存只存通过限界的文档）；
      `validateAgainst` 在 `schema.Validate(inst)` 前 `CheckValue(inst)`。
- [x] 3.3 `durable/structured.go`：`structuredOutputError` 在
      `sch.Validate(inst)` 前 `CheckValue(inst)`（工具返回的实例值）。
- [x] 3.4 `modelprovider/validate.go`：`compileInlineSchema` 前置
      `CheckValue(document)`——内联文档与 `SchemaSet.Validate` 两个入口共用它。
      该包**只有**这一个 jsonschema 入口（已核对：全包只有
      `UnmarshalJSON`+`NewCompiler`+`Compile`，从不调 `Schema.Validate`），
      所以此处没有实例侧对应点，已在函数注释里写明「本包校验声明不校验实例，
      将来若有实例值进入编译后的 schema，必须在该调用点自行限界」。
- [x] 3.5 其余三个包均无 `jsonschema.Compile`/`Validate` 绕过点：
      `rg -n "jsonschema\." internal/{agenttool,durable,modelprovider}` 的每一处
      编译/校验调用都在限界之后。

## 4. 证据（每个包一个可失败断言）

- [x] 4.1 每个包一份 213 字节载荷（`padToPayload` 补齐到精确 213 字节并在测试里
      断言，不靠注释猜字节数），含 `1e999999` 指数或 21 位整数变体。
- [x] 4.2 每个包断言：拒绝非空、错误文本 <1KB、拒绝路径分配 <64KB、错误点名
      字面量。所有断言都在移除限界后实测失败（见 §5）。
- [x] 4.3 每个包一条反向用例：真实数值约束（`multipleOf: 0.5`、`minimum: 1e-9`、
      `maximum: 1000`）仍通过，越界值仍由 schema 自身规则拒绝而非数值上界。
- [x] 4.4 `internal/numbound` 自身测试：值尺度（10KB 拼写 1 通过、72 字节 1 通过、
      302 字节 1e-300 通过）、常见恶意拼写、嵌套遍历、O(len) 时间预算、
      `Violation` 字段。

## 5. 负向对照（必须实测，粘贴 transcript）

- [x] 5.1 对每个包移除该包的 `CheckValue` 调用 → 对应断言 FAIL（分配爆到 MB 级，
      或错误文本超过 1KB）→ 恢复 → PASS。transcript 见
      `evidence/negative-control.txt`，每个包一段。
- [x] 5.2 对照必须是「移除限界后失败」的那条断言，不是移除后仍然通过的断言：
      `agenttool` 用分配预算（3.87MB→13KB）、`durable` 用分配预算
      （10.84MB/11.91MB→12KB）、`modelprovider` 用分配预算（3.85MB→12KB）、
      `numbound` 用值尺度拒绝对照。

## 6. 收尾

- [x] 6.0 `modelkind` 行为不漂移的实证：把委托后的错误文本表在
      `origin/main @ ebb48920`（改动前）上跑一遍，与改动后逐字节对比——6 条解码
      路径 + 2 条 schema 路径全部 PASS（`internal/modelkind/numbound_delegation_test.go`
      就是这张表）。另做 38 个字面量 × 2 入口 = 96 条判决的 dump-diff，两棵树
      逐字节相同。
- [x] 6.1 `go build ./... && go vet ./...` 通过。
- [x] 6.2 五个包测试全绿，`gofmt -l .` 空。
- [x] 6.3 不触碰 `site/citations.lock.json`（已核对无这五个文件的锚点）、
      `scripts/web-tests-shards.json`、`.github/workflows/`、session-freeze /
      device 文件。
- [x] 6.4 PR 正文写四个调用点的 file:line、修复前后实测、负向对照 transcript、
      `Closes #258`。
