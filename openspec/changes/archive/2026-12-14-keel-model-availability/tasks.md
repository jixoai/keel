# Tasks: keel-model-availability

> Scope: issue #126 的两个 P1（凭据不可解析仍显示 可执行；英文 issue 成为主行）
> 与一个 P2（高级触发器 32px）。规则放纯函数模块，夹具改为服务端真实形状。

## 1. 纯函数规则

- [x] 1.1 新增 `web/src/data/model-availability.ts`：`credentialIssueOf`
      只按 `access` / `access.env` / `access.ref` 字段识别；`credentialIssueCopy`
      把「未设置 / 空值 / 无租户密钥存储 / 引用格式错 / 无引用」译成中文，
      未识别消息原样透传；`issueCopy` 供 IssueLine 统一取词。
      Evidence: `web/src/data/model-availability.ts`。
- [x] 1.2 `modelAvailability(model, provider)`：禁用/配置不完整 → `不可执行`；
      Provider 或行级凭据 issue → `不可执行` 且原因 `缺少可用凭据：…`；
      完整且启用 → `可执行`；未知 → `未验证`。`decision` 端点仍是 `可执行`
      （可执行但不可选）。`providerAvailability` 让 Provider 徽标同源判定。
      Evidence: `model-availability.test.ts`（5/5）。
- [x] 1.3 服务端消息样本逐条固定：env 未设置/空值/无租户存储、ref 无存储/
      格式错、access 缺引用，以及未知凭据消息不翻译、非凭据 issue 保留原句。
      Evidence: 同上。

## 2. 设置面接入

- [x] 2.1 `settings.tsx` 删除本地 `modelAvailability`；模型徽标传入
      `(model, provider)`，Provider 徽标改 `providerAvailability`；对话框摘要
      按 `access.*` 字段找凭据 issue 并给出中文原因。
      Evidence: `web/src/screens/settings.tsx`（`ProviderCard`、
      `ModelMetadataDialog`）。
- [x] 2.2 `IssueLine` 主行 `不可用：{issueCopy(issue)}`，服务端原文进
      `{testID}-raw` 次级 mono 行；`不可用：` 后不再直接出现英文。
      Evidence: 同上。
- [x] 2.3 触摸宿主（`isMobile()`）的 `高级` 与 `诊断` 触发器传
      `height=BOOK_TOUCH_PX`（44）；kit `CollapsibleTrigger` 支持 `height`，
      扩大的是按钮本体而非外层包装。
      Evidence: `web/src/ui/kit/components/collapsible.tsx`、
      `settings.tsx`（`ModelMetadataDialog` / `AdvancedCard` / `ModelsDiagnostics`）。

## 3. 夹具与服务端同形

- [x] 3.1 `fixture.ts`：凭据可解析与否只影响 `selectable`；Provider 保持
      `executable:true` 并追加 `access.env` / `access.ref` / `access` issue；
      `models()` 过滤凭据不可用 Provider；`testProvider`、`providersExecutable`
      与默认选择校验都拒绝该类目标。Provider 完整性按服务端规则独立判定
      （缺 `api.baseUrl` / 不支持的 access type → `executable:false` + 配置
      issue），`ProviderViews()` 保留其完整模型；新增 `fixtureRegistryUnavailable`
      与 `fixtureIncompleteProvider` 两个测试/证据开关。
      Evidence: `web/src/data/fixture.ts`、`web/src/data/store.ts`。

## 4. 测试与证据

- [x] 4.1 TUI 回归：完整配置 + 凭据缺失的模型行不渲染 `可执行`
      （恰好 2 个 `可执行` / 2 个 `不可执行`，人类主行 + 原始 mono 行）。
      Evidence: `settings-models.test.tsx` 的 `#126` 用例。
- [x] 4.2 Web 几何：390 下 Anthropic 凭据行渲染人类主行与原始行；模型参数
      对话框 `id:model-advanced` 高度 ≥44 且未裁切；诊断触发器
      `id:settings-models-diagnostics` 同样 ≥44。
      Evidence: `settings-models.web.test.tsx`。
- [x] 4.3b 评审回归（同一分支补测）：`api.baseUrl` 非 access 字段中文主行；
      `providerAvailability(undefined)` → `不可用`（注册表失败态夹具 + TUI）；
      `access.ref` 的 `env:FOO` / `${FOO}` 与 secret「未存储」消息；
      `access` 只翻译已知形态（未知原样透传）；Provider 不完整时其完整模型
      也不可执行（夹具 + TUI + 参数对话框原因）。
      Evidence: `model-availability.test.ts`（8/8）、`settings-models.test.tsx`。
- [x] 4.3 旧红新绿：以旧规则（只读 `enabled`/`executable`）跑同一
      服务端形状样本 → `expected "可执行" to be "不可执行"`（0 passed /
      1 failed）；删除探针后新模块 5/5。
- [x] 4.4 证据脚本重跑：凭据缺失模型行 before/after、IssueLine 中文主行、
      高级 44px；coverage/exemption 表、UNCOVERED=0、构建提交标注。
      Evidence: `openspec/changes/keel-model-availability/evidence/`。
      评审追加：注册表失败态、Provider 不完整态、api-key 缺凭据来源的卡片与
      探测类别（after-only，各自带夹具开关）、`settings-models-diagnostics`
      44px 测量；报告注明 44px 是按钮盒子几何，不是 hover 截图。

## 5. 收口

- [x] 5.1 跑 `nsh check`、settings web/TUI、provider-add、about、
      model-catalog、permissions、ui-alignment、`openspec validate --strict`、
      citations（1490）。`nsh check` 被本机 nsh 0.9.0 的既有
      `composer.tsx:826 listMarker` 错误阻塞（pristine origin/main 同样失败，
      非本 change 引入）；`nsh test --target web` 同样被 nsh-testing 0.9.0 的
      `&screen::Screen is not an iterator` 阻塞；两者之外的套件全绿。
- [x] 5.2 提交带 bot marker，推送 `fix/keel-model-availability`，开 PR 关联
      #126（不合并）。
