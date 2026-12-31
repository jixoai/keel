# Tasks: keel-approval-card-header-layout (#760)

- [x] 1.1 在基线 `983849172` → rebase 后 `a7db4bac4` 的打包 web 构建（1280×800 / 390×844 × dark/light）复现
      审批卡与 header 缺陷并量测：card inset=0、question 20px semibold、risk 整段 warning、
      paused 控件堆叠、cancelled 正文 12px、app-chrome-location 面包屑重复、长标题
      1280 title 140px / 1024·768 title 0px、全局动作不在 toolbar 胶囊。
- [x] 1.2 OpenSpec change proposal/tasks/specs；`openspec validate --strict` 通过。
- [x] 1.3 ApprovalCard 重做（`messages-weight.tsx`）：sg `Card`+`CardHeader`+
      `CardContent` 构框；状态标记/标题/徽标；15px body 问题；风险行 muted+warning 图标；
      暂停控件与说明单行；中性 cancelled/timedOut；批问 `Separator`；kit `Button` 选项
      （推荐 default，其余 outline；只传布局/间距/圆角 style，不覆盖 surface/border）；保留 `approval-*` testID 与
      Enter/箭头/暂停契约。
- [x] 1.4 Header 布局：删除 `DesktopLocation`/`app-chrome-location`；桌面全局动作经
      `NativeShell` 官方 `toolbarActions` 胶囊；手机保留「更多」内 `headerMeta`；
      `AppHeaderMeta` 无内容时不渲染空 `books-top`；无 sg 样式覆盖。
- [x] 1.5 更新 TUI 测试：`conversation.tui.test.tsx` 问题 15px 与推荐徽标墨色；
      `app-shell-s2a.tui.test.tsx` / `books.tui.test.tsx` 无面包屑、胶囊内动作、
      桌面 `books-top` 空态。定向 `nsh test --target tui` 通过。
- [x] 1.6 新增可失败几何测试：`approval-card-geometry.test.tsx`（headless，TUI skip）
      与 `header-layout` 断言；记录在基线失败、在分支通过的输出。
- [x] 1.7 Gates：`nsh check`、定向 TUI 测试（approval* + conversation.tui + App.tui +
      app-shell-s2a + books.tui 等 151 passed / 9 skipped（geometry 5 + header-layout 4），
      headless 9/9）、
      kit-size-lint、ui-alignment、kit-imports、kit-icon-lint、sg-no-style-override、
      ui-doctrine、ui-composition、i18n-lint、check-test-practice、
      web-tests-shards --check、site citations（CITATIONS OK (1660)）、
      `git diff --check`；恢复 `web/nsh.lock` / `web/kit/nsh.lock`。新增
      `web-extras` CI 两个 headless 步骤（approval-card-geometry / header-layout）。
- [x] 1.8 Evidence：`evidence/capture.mjs` + `evidence/<run-id>/{report.json,report.html,
      shots}` + `README.md`（1280×800/390×844 × dark/light，审批 open/answered/cancelled/
      expired/timeout/batch/narrow + header session/long/teams/settings）；
      before = 基线 `a7db4bac4` 打包（原 983849172 基线随 rebase 前移），after = 本分支最终代码提交；重新绑定
      code commit 后提交证据。
      （运行 20261231-approval-header：before = a7db4bac4，after = 代码提交 4140a3185；
      122 captures / 182 checks 全过（103 after-only），1 skip（BEFORE harness 无
      expired 分支，expired 由 weights harness 覆盖）；sourceDirty []，consoleErrors 0/0。）
- [x] 1.9 收尾：cleanup lockfiles/servers/browsers；commit(s)、push、PR（`Refs #760`）。
