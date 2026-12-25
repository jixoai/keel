# Migration / cutover note：`keel-work-ia-reduction`

> 本文只说「哪些东西被退场、哪些留下、谁先归档」。它是**设计期**的迁移计划；
> 实现在第 1–5 切片里执行（`../tasks.md`）。所有条目都以 alpha 零兼容为前提：
> 不留兼容层、不做双读、不做重定向垫片、不留别名 testID。

## 1. 被退场的路由与页面

| 地址 / 路由 | 今天 | 之后 | 退场方式 |
|---|---|---|---|
| `Route` 的 `"bots"` 成员 | 独立章节 | 删除 | 从 `web/src/data/route.ts` 的联合类型移除；`openChapter` 的入参联合同步收窄 |
| `/bots` | 章节索引页（`BotsChapter` → `BotsIndex`） | 工作 · 员工名单态 | `resolveRoute` 返回 `workspace`（名单）；**不**保留旧页面、**不**重定向 |
| `/bots/:id` | 章节详情页（`BotPage`） | 工作 · 员工详情态（主面板） | `resolveRoute` 返回 `workspace` + `objectId`；`routePath` 仍输出 `/bots/:id` |
| `/bots/:id` 的章节外壳 | rail + 226px 窄栏 + 纸面 | — | 外壳随 `BotsChapter` 删除 |
| 章节 rail 的 `bots` 格 | 日常导航第 3 格 | — | `books/shell.tsx` 的 `CHAPTERS` 去掉该项；桌面 rail 与 390 底栏同表 |

地址家族**没有消失**，只是语义变成「工作名单」与「工作详情」。这是地址语义变更，不是兼容层：
`/bots` 不再有独立页面外壳，`/bots/:id` 不再有独立章节页外壳。

## 2. 被退场的组件、动作与文案

| 对象 | 位置 | 处置 |
|---|---|---|
| `BotsChapter` / `BotsIndex` | `web/src/screens/books/bots.tsx:246,273` | 删除 |
| `BotsTable` / `BotsCards` | `bots.tsx:443,532` | 删除 |
| `ObjectSpine` 在员工页的使用 | `bots.tsx:612-676` | 删除（组件本身仍被「团队」等页使用，不删组件） |
| `BotSummary` 的窄屏段 | `bots.tsx:805` | 保留（390 顶部摘要仍需要） |
| `BotSessionsSection` 占位 | `bots.tsx:1682-1706` | 替换为真列表 |
| `bots-create-sprite`（新建精灵账号） | `bots.tsx:299-311`，`openCreateAccount("bot")` | 删除；能力仍在 身份·账号 → 新建账号（类型 精灵） |
| `identity.account.create.fixedSprite` | `web/locales/{zh-CN,en}.json` | 删除（死文案） |
| `session-new`（头部新建会话） | `web/src/screens/work-navigation.tsx:1019` | 删除 |
| `createSessionFromWorkspace` / `resolveWorkspaceBot` | `web/src/data/session-create.ts` | 即时建会话路径退场；Bot 解析改由草稿携带的 `botId` |
| `bots-kind-filter` / `bots-status-filter` | `bots.tsx:341,357` | 删除 |
| `bots-head` / `bots-index` / `bots-table` / `bots-index-empty` / `bots-index-error` / `bots-search` | `bots.tsx` | 删除，不设别名 |
| `botActivityAt` 作为一级排序键 | `web/src/data/work-navigation.ts:65` | 排序用途退场（若其它面仍读，再决定是否保留函数） |
| `bots-chapter` / `books-chapter-bots` / `books-tab-bots` | 测试与 chapters 路由 | 删除 |

## 3. 测试与证据的退场（每一条都点名替代）

### 3.1 测试

| 文件 / 用例 | 处置 | 替代 |
|---|---|---|
| `web/src/screens/books/books.tui.test.tsx` 中 `books-chapter-bots` 与 `bots-head` 断言（69/87/361/812/842/876 行附近） | 删除章节断言 | 工作名单：`work-roster` + 名单五态用例 |
| 同上 `bots-create-sprite` 用例（363/814/878 附近） | 删除 | 「身份·账号 可创建精灵」已在 `books.tui.test.tsx:355` 的账号对话框用例覆盖 |
| `web/src/screens/books/bots-teams.tui.test.tsx` 的精灵四键门控段（658-681） | 改成「员工面无精灵入口」+ 账号页保留 | 同文件账号段落 |
| `web/src/screens/books/i18n-english.tui.test.tsx`（187/220） | 改到工作名单 | 英文词表：`Identity / Behavior / Capabilities / Keys / Sessions` 五 tab |
| `web/src/screens/share.tui.test.tsx:71`（借员工章节做共享宿主） | 改借工作详情 | 共享 sheet 本身不动 |
| `web/src/screens/books/table-geometry.tui.test.tsx:83` | 删除（表被名单取代） | 名单行几何用例（64 行高、44 触控） |
| `web/src/data/route.test.ts:26,39,74`（`/bots` 映射） | 改写断言：`/bots` → workspace、`/bots/:id` → workspace+id | 同文件 |
| `web/src/data/session-create.test.ts:38-43`（`resolveWorkspaceBot`） | 删除 | 草稿生命周期用例（首次发送才 POST） |
| `web/src/screens/work-navigation.test.tsx` 的 Bots 用例 | 改写：一级来自员工索引 | `work-roster` 场景 |

**注意**：`web/src/screens/work-navigation.tsx` 与 `web/src/data/work-navigation.ts` 正被另一条 lane 编辑。
本 change 不碰它们；上面两条的改写属于实现切片，不在这里提交。

### 3.2 证据脚本

| 脚本 | 处置 |
|---|---|
| `web/scripts/identity-evidence.mjs:431,576,1016`（打开 `/bots` 与 `bots-create*`） | 改打开工作名单 + 工作详情；精灵入口改从身份·账号 |
| `web/scripts/table-column-geometry.mjs:127,267`（`/bots?fixture=1` 的表几何） | 删除该表行；名单不是表格，另设行几何检查 |
| `openspec/changes/keel-work-ia/evidence/**`（三模式证据） | 保留为历史（归档时随 change 走），**不**再作为当前行为的证据 |
| 本 change 的 `design/shots/**` + `evidence/report.{json,html}` | 设计期证据，绑定设计提交 |

### 3.3 深链（什么留下）

| 深链 | 处置 |
|---|---|
| `keel://session/<uuid>` | 留下，语义不变 |
| `keel://session/<uuid>/decision/<id>` | 留下，语义不变 |
| `keel://settings` | 留下 |
| 聊天面 `navigate({kind:"bot", botId})` | 留下；落点改为工作详情（不再 `openBot` 到章节） |
| 记录页 `打开 Bot` | 留下；落点改为工作详情 |
| `/board`、`/teams`、`/settings/*` | 留下，不受影响 |

**不新增** `?bot=` / `?panel=` 之类的 URL 参数。选中员工、草稿、打开的会话是视图状态——与今天 `store.activeId()` 不进地址栏同一条纪律。提案 §5 已写明，避免被「顺手修成」URL。

## 4. 本地视图状态

| 键 | 处置 |
|---|---|
| `keel.work-navigation.mode.v1` | 留下（三模式偏好），默认仍是 `bots` |
| 新增草稿 | 只在内存；账号级 session clearer 清空；**不**写 Storage |

## 5. 归档顺序（谁先走）

1. **`keel-work-ia` 先归档。** 它是 #293 已交付行为的记录（三模式、Bots = 会话投影）。本次的 `work-roster` 要求**取代**它的一条一级列表规则；OpenSpec 的 MODIFIED 语义要求被改写的 spec 已经存在于 `openspec/specs/`，而 `work-navigation` 这条 spec 目前只活在 change 目录里（尚未归档，`openspec validate keel-work-ia --strict` 也提示 delta 结构问题）。所以：先让 `keel-work-ia` 落进 `openspec/specs/work-navigation/`，本次的 `work-roster` 才有一个可被取代的前身。
2. 本 change 的 `client-shell` / `identity-ux` 是**对已存在 spec** 的 MODIFIED，可直接归档。
3. 本 change 归档时：`work-roster` 作为新能力落进 `openspec/specs/work-roster/`；`client-shell` 与 `identity-ux` 的被改条目替换旧条目。
4. 归档后如果需要保留 `keel-work-ia` 的三模式结论，仍可在 `openspec/specs/work-navigation/` 读到；本次不删该能力，只改它的 Bots 一级定义。

## 6. Alpha 零兼容的六条（这次被执行的部分）

1. 不为 `/bots` 保留旧页面、旧外壳或重定向。
2. 不为旧 testID 设别名（`bots-head` 等直接消失）。
3. 不为「新建精灵账号」保留固定类型的第二入口；文案同步删除。
4. 不为即时建会话保留「先建后补」的兼容路径；空「新会话」行不再产生。
5. 不双读：名单读员工索引，二级读同一份 `SessionSummary`，没有第二份名单。
6. 旧证据（`keel-work-ia/evidence`）冻结，不当作本次行为的证据。

## 7. 回滚

- 本次是设计 change：回滚 = revert 该提交，工作区回到 `dc15c0b4` 的设计基线，无数据面影响。
- 实现切片若需回滚：路由与页面是纯前端，回滚提交即可；`POST /v1/sessions` 形状未变，服务端无迁移、无 schema 递增。
