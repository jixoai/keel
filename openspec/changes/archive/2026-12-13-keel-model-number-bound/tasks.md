# Tasks: keel-model-number-bound

> Issue: jixoai/keel#169. Base: `origin/main` @ `4362a68c`.
> 门禁：`go test ./internal/modelkind/... -count=1`、
> `go test ./internal/harnessapi ./internal/httpapi -count=1`、`go build ./...`、
> `go vet ./internal/modelkind`、`gofmt -l .` 空。

## 1. 复现与定位

- [x] 1.1 复现 #169 的数字：213 字节文档（`contextWindow:1e999999`）经
      `LoadDocument` 产生 1,000,118 字节错误文本、32.6MB 分配（`-count=1` 实测，
      见 evidence/negative-control.txt 第 2 段）。根因是 `integralLiteral` 把字面量
      直接交给 `big.Rat.SetString` 后渲染完整展开。
- [x] 1.2 发现同类缺陷的第二个入口：`ValidateSchemaDocument` 经
      `santhosh-tekuri/jsonschema` 的 `numValidate`（const/minimum/maximum 都用
      `big.Rat.SetString`）对 270 字节文档分配 7.4MB。仅修 `LoadDocument` 会让
      编辑器半边仍在放大，故两个入口一起修。

## 2. 限界（先于任何大数运算）

- [x] 2.1 `checkNumberLiteralBounds`：字面量 ≤64 字节、`|exponent| ≤ 400`，
      在 `big.Rat.SetString` 之前调用。两个上限缺一不可——只限字节仍放行
      `1e999999`（7 字节），只限指数仍放行 1MB 尾数。
- [x] 2.2 展开后 ≤20 位（`maxIntegralDigits`），在 `rational.Num()` 之后立刻检查，
      超限拒绝而不渲染。三条上限下最大可能整数 449 位，渲染成本有界。
- [x] 2.3 上限取值理由写进代码注释：64 字节覆盖 int64 全程拼写（23 字节）与
      float64 全精度（≤17 位有效数字）；指数 400 覆盖 float64 有限范围
      （约 5e-324..1.8e308，64 字节尾数最多再平移 63 位）；20 位已超 int64。
      不为「够大」而选 1e6。

## 3. 语义：拒绝而非透传

- [x] 3.1 超限字面量返回错误（`LoadDocument`/`ValidateSchemaDocument` 均失败），
      不以原拼写透传。理由：透传会把 1MB 字面量交给下游消费者，只是移动放大器。
- [x] 3.2 `parameters` 不透明子树豁免：`refuseUnboundedNumbers` 与
      `marshalCanonicalValue` 用同一 `opaque` 语义，子树内任意长度数字逐字节保留。
      既有 `TestOpaqueParametersAreNotReinterpreted` 保持通过。

## 4. 错误文本有界

- [x] 4.1 所有嵌入字面量的错误走 `truncateNumberLiteral`：前 32 字节 + `…` +
      原始字节数。超长字面量不再把内容写进日志/响应。
- [x] 4.2 测试断言错误文本 ≤300 字节、点名问题（`exponent`/`byte limit`/`digit`）、
      且不含超过 40 位的数字串（展开泄漏的特征）。

## 5. 测试（含负控）

- [x] 5.1 `TestExponentLiteralIsRefusedWithAShortError`：`1e999999`、`1e400000`、
      `1e800000`、`-1e999999`、`1.0e999999`、`10e-999999` 均被拒且错误短。
- [x] 5.2 `TestOversizedLiteralIsRefused`：4096 位尾数按字节上限拒绝。
- [x] 5.3 `TestExpandedIntegerIsRefused`：40 位无指数整数按展开位数拒绝。
- [x] 5.4 `TestUnboundedExponentIsRefusedOnTheSchemaPath`：同一输入在 schema 入口
      也被拒，且单次分配 ≤64KB（不限界时实测 7.4MB）。
- [x] 5.5 `TestSaneNumbersStillNormalize`：`1e6`/`2e0`/`2.0`/`1e8`/`1e5`/`0`/
      `1000000`/`1.5e2` 仍归一为整数，两个入口都接受。
- [x] 5.6 `TestFloatSpellingsStayAccepted`：`1e-21`/`1e-300`/`1.5e-3`/`0.5`/`1e2`
      作为 float 字段写法仍被两边接受（上限不误伤合法小数）。
- [x] 5.7 `TestInt64WideLiteralIsRefusedByRangeNotByTheBound`：int64 全程字面量
      触发的是字段范围错误，不是新的成本上限，证明上限没有窄到误伤。
- [x] 5.8 `TestOpaqueParametersKeepUnboundedNumbers`：60 位整数写在
      `parameters`（含嵌套）里逐字节透传，两个入口都接受。
- [x] 5.9 `TestOpaqueParametersKeepAnExponentLiteral`：`parameters.scale = 1e999999`
      同样透传。
- [x] 5.10 `TestNonIntegralNumbersKeepTheirSpelling`：`2.5` 仍由整数解码器拒绝，
      不是新的上限拒绝。
- [x] 5.11 `TestRefusedNumberAllocationsAreBounded`：拒绝 `1e999999` 的最大单次
      分配 17,024 字节（预算 64KB；未修复时 32.6MB）。
- [x] 5.12 负控：`evidence/negative-control.sh` 移除上限跑拒绝测试（全部 FAIL，
      错误 1,000,118 字节、分配 32.6MB、schema 路径 7.4MB），恢复后同一组测试
      PASS。转录见 `evidence/negative-control.txt`。

## 6. 门禁与证据

- [x] 6.1 `go test ./internal/modelkind/... -count=1` 绿（57 个顶层测试 / 166 个
      含子测试）。
- [x] 6.2 `go test ./internal/harnessapi ./internal/httpapi -count=1` 绿
      （消费模型文档的两个包）。
- [x] 6.3 `go build ./...` 绿；`go vet ./internal/modelkind` 绿；`gofmt -l
      internal/modelkind` 空。
- [x] 6.4 PR 打开后 CI 绿（#255 的 9 项检查全绿后合并，commit `50790f13`）。

## 7. 不在本 PR

- `internal/modelprovider`/`internal/agenttool`/`internal/durable` 也直接调用
  `santhosh-tekuri/jsonschema`，理论上共享同一放大面；它们校验的是插件声明的
  schema/工具参数，输入来源与 #169 不同，留给各自 issue 评估，本 PR 不扩大改动面。
