# ui-kit delta (keel-motion-batch2)

## ADDED Requirements

### Requirement: 列表增删/排序不跳变

任务卡、会话项、成员行在增删或排序时 MUST 从旧位连续过渡到新位（FLIP 或
NSH shared-element），MUST NOT 整帧跳变。动画 MUST 只改变 `transform`/`opacity`；
动画结束后该行的布局盒 MUST 与「不做动画、直接布局」的结果逐值相同。
减弱动态下 MUST 直接落到新位（无位移过渡），交互与排序结果 MUST 不变。

#### Scenario: 删除中间一行

- **WHEN** 从会话列表或任务队列中删除中间一行
- **THEN** 其下方的行从旧位平滑移到新位，布局盒最终与直接布局一致
- **AND** 减弱动态下直接落位，无过渡

#### Scenario: 新行插入

- **WHEN** 一条新任务卡/会话项插入列表
- **THEN** 它从插入位置展开（opacity/transform），不把相邻行整帧推走

### Requirement: kit 目录内的过渡字面量收编

`web/src/ui/kit` 与 `web/src/screens` 中的交互面 MUST 通过 `useMotion()` 取得
过渡；本批收编 `openspec/changes/archive/2026-12-11-keel-motion-batch1/design.md`
§D8 列出的 8 处字面量。收编后
kit 目录内的 `transitionProperty` 字面量 MUST 为零，或在 `design.md` 的豁免表里
逐条说明理由（例如侧栏 `width` 折叠）。新增字面量 MUST 被门禁拦下。

#### Scenario: 新增字面量被拦

- **WHEN** 某组件直接写 `transitionProperty: "transform"`
- **THEN** 门禁脚本报出该文件与行号，除非它在豁免表里

#### Scenario: 侧栏折叠

- **WHEN** 侧栏折叠/展开
- **THEN** 200ms `width`/`opacity` 仍生效，且 `width` 的使用范围被显式记录
