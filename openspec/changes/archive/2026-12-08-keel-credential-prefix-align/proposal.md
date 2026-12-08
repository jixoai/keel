# Proposal: keel-credential-prefix-align

> 立项：2026-12-08。基线：`main` @ `9b8a3f05`（v0.11.0）。修复 GitHub issue #77。
> 来源：Owner 在 #8 的 Windows 真机验收截图（2026-12-08）。

## Why

凭据控件里前缀下拉 `secret ▾` 与后面的 `provider_aiweb` 输入不在同一基线：prefix 的文字与
chevron 明显高于输入行，看起来是两套基线。

上一轮 `keel-ui-alignment`（#60）统一了 `settings-credential.tsx` 的组合（Segmented、Combobox、
prefix 都换成 `size="field"`），但**只改了页面组合，没修组件的通用行为**：`Select variant="ghost"`
写了 `alignSelf: "stretch"`，注释假设它会撑满复合外壳。实测并非如此。

根因（实测，不是推断）：`nsh/base` 的 `Select` 把 `trigger` 放在自己的 band 里、对其
**绝对定位**。`alignSelf` 属于 flex 交叉轴对齐，对绝对定位的子项无效，所以 ghost trigger
按内容高度（14px 文字行）落在 band 的顶部，而输入是 32px 居中。同一外壳内两套基线。

在 packaged v0.11.0（`/tmp/keel-credential-before`）里量到的 before：

| viewport | prefix row | input | ΔcenterY | Δheight |
|---|---|---:|---:|---:|
| 1280×900 | 14px, centerY 634 | 32px, centerY 643 | **9px** | **18px** |
| 390×844 | 14px, centerY 669 | 42px, centerY 683 | **14px** | **28px** |

（触点 44 外壳让 390 的偏差更大，因为 prefix 仍是 14px 文字行。）

同时，lint 只检查 `Combobox size` / `Segmented size`，没有任何规则覆盖「prefix 是
Select 时必须 ghost」或「同一 Field 内复合控件的外壳高度一致」，所以这个组合可以再次
漂移而不被门禁拦住。

## What Changes

### 1. 组件修，不是页面补

`web/src/ui/kit/components/select.tsx` 的 ghost trigger：

- 加 `height: "100%"`：在绝对定位的 band 里显式撑满（`alignSelf` 不生效）；
- 加 `minHeight: controlFieldHeight(size, height) - 2`：单独用时（不在复合外壳里）
  仍保留 field 级按压目标，而不是塌成 14px 文字行；在 34px 外壳里正好等于内框 32px；
- 保留 `alignItems: "center"` 与 `justifyContent: "space-between"`，文字与 chevron 都居中。

`web/src/ui/kit/components/combobox.tsx` 不改外壳：它已经是唯一外壳（fill/edge/focus ring/
34px/44px 高度），`prefix` 槽由 `flexDirection: "row"` + `alignItems: "center"` 居中，
ghost Select 撑满后自然同轴。页面 `settings-credential.tsx` 没有任何 margin/padding 改动。

### 2. Lint 扩组合规则（`scripts/ui-alignment.mjs`）

新增三条规则，全部有正/反 fixture：

- `combobox-prefix-ghost`：`prefix` 槽里的 `Select` 必须 `variant="ghost"`，且不得自带
  数字 `height`/`minHeight`（直接 prop 或 style）。
- `field-segmented-size`：`<Field>` 内的 `<Segmented>` 必须 `size="field"`（承接 #63）。
- `field-shell-consistency`：同一 `<Field>` 内的外壳控件必须在触屏 helper 上一致——
  全部走 `fieldHeight()`/`fieldHeightProp()`/`touchStyle()`，或全都不走；混用会在手机上
  出现 44/34 两套基线。只报「跳过 helper」的那些控件。

`RULES` 的原因文本改为按 rule id 查表（`ruleReason`），新增规则插在任意位置不再需要重排索引。

### 3. 测试：真实几何断言

`web/src/ui/kit/components/alignment.test.tsx` + harness：

- 1280 与 390 各跑一遍，断言 prefix 盒、prefix 按行（`>> role:combobox`）、输入三者的
  centerY 差为 0、高度差 ≤1px；
- 新增 44px 触屏用例（`height={44}`）：外壳 44、内框 42，prefix 仍同轴；
- 反向对照：把组件修复撤掉后，4 个用例全部失败（14px 行、Δcenter 9/14），修复后全绿。

TUI target 按字符格上报（34px → 48），所以绝对像素高度只在非格子上报的目标断言；
centerY 与等高断言在所有目标（headless / tui / web）都跑。

### 4. 证据（脚本生成，禁手写 HTML）

`scripts/credential-align-evidence.mjs`（归档后按 archive 目录寻址）：

- 自己起 loopback 静态服务（13661–13679 里取空闲端口，`finally` 关闭）；
- 用 packaged build + `?fixture=1` 走真实 Settings › 模型接入 › Provider 配置 › 凭据，
  选 `凭据引用`、prefix 切到 `secret`、输入 `provider_aiweb`（Owner 截图同一状态）；
- 每档 1280×900 / 390×844 输出截图 + `geometry.json`（prefix/input 的 top/height/centerY、
  以及 ΔcenterY / Δheight 与 pass 判定）。

before 用 v0.11.0 打包（`/tmp/keel-credential-before`），after 用本分支打包。
归档后的数据：`evidence/before/geometry.json` 与 `evidence/after/geometry.json`。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `ui-alignment`：新增「composite slot 的 prefix 必须共享外壳中心轴」与三条 lint 规则的
  可验证要求；把「同一 Field 内复合控件外壳一致」从建议升为门禁。

## Impact

- 代码：`web/src/ui/kit/components/select.tsx`（ghost trigger 高度）、
  `web/src/ui/kit/components/alignment.test.tsx`、`alignment.harness.tsx`。
- 门禁：`scripts/ui-alignment.mjs`（10 条规则、自测 18 处违规）、`docs/UI-ALIGNMENT.md`。
- 新增脚本：`scripts/credential-align-evidence.mjs`。
- 无 API、无存储格式、无权限变更；页面组合零改动。
