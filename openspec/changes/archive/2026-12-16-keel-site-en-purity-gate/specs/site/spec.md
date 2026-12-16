# Spec delta: site（keel-site-en-purity-gate）

## MODIFIED Requirements

### Requirement: 质量门

站点 MUST 通过：构建零错误、双语页面集合相等、死链检查、代码块 lint（Go/TS 可编译或可解析）、
部署后 smoke（首页/两条主线入口/插件标准页/语言切换均 200）。英文树 MUST NOT 出现 CJK 字符：
**源扫描**（`site/docs/**` 的英文 markdown，排除 `zh/` 与 `public/`）与**渲染扫描**（构建出的
英文页面正文）MUST 使用同一份字符规则，任一输入命中即失败。渲染扫描是权威判据（它看的是读者
看到的文本）；源扫描 MUST 能在 PR 阶段独立运行，不依赖 vitepress 构建产物，命中时 MUST 报告
`docs/<page>.md:<line>`。两道门 MUST 由单测以正负控证明退出码（命中为 1、干净为 0），且单测
MUST 在 PR CI 中运行。

#### Scenario: 死链被拦
- **WHEN** 页面引用不存在的路径
- **THEN** 构建/检查失败并指出来源页与目标

#### Scenario: 英文页引用中文小节标题
- **WHEN** 英文页把 `docs/RUNBOOK.md` 的中文标题「决策面（审批/问句）」原样写进句子
- **THEN** 源扫描以 `docs/<page>.md:<line>` 失败，渲染扫描以命中页失败，`pnpm --dir site build`
  两份输入都拦截

#### Scenario: 中文页不受影响
- **WHEN** `site/docs/zh/` 下的页面使用中文（含引用同一中文小节标题）
- **THEN** 两道 EN 门都不报错，双语对等门照常检查页面集合

#### Scenario: 源扫描早于构建
- **WHEN** PR 作者只改了 `site/docs/harness/<page>.md` 且引入了 CJK，未运行构建
- **THEN** PR CI 的 `site EN purity` step 直接以源行失败，不等待 vitepress，也不等到合并后的部署
