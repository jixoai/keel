# Tasks: keel-motion-batch2

> 批次 2 路线（#149）。全部未开始；本 change 只登记范围，不与批次 1 混做。

## 1. 既有过渡收编（先做，风险最低）

- [ ] 1.1 `web/src/ui/kit/components/switch.tsx:63-65`：拇指过渡改走
      `useMotion()`；`transform` 非玻璃面可保留位移，时长/曲线只读 `motion`。
- [ ] 1.2 `web/src/ui/kit/layout/composer-dock.tsx:222-224`：颜色面收编；
      记录「颜色过渡是否属于本契约」的决定（当前契约只写 transform/opacity）。
- [ ] 1.3 `web/src/ui/kit/layout/settings-shell.tsx:291-292`：rail 选中面。
- [ ] 1.4 `web/src/ui/kit/layout/resizable.tsx:157-159`：手柄线 opacity。
- [ ] 1.5 `web/src/ui/kit/layout/sidebar.tsx:194-196`：折叠/展开；先决定
      `MotionProperty` 是否扩 `"width"`，或写进豁免表。
- [ ] 1.6 `web/src/ui/primitives.tsx:370-372`（`pressTransition`）与
      `web/src/screens/messages.tsx:1080-1081`：收编或记录豁免。
- [ ] 1.7 `web/src/open-intelligent/ui/selection.tsx:161-163`：选区面收编。
- [ ] 1.8 收编后，kit 目录内 `transitionProperty` 字面量扫描为零（或只剩
      逐条豁免）；门禁脚本在本批新增。

## 2. 列表增删/排序

- [ ] 2.1 任务卡（`board/task.tsx`）与队列行：新增/删除/排序用 FLIP 或共享元素，
      从旧位到新位；布局盒在动画结束后与直接布局一致。
- [ ] 2.2 会话项（`session-list.tsx`）：同上。
- [ ] 2.3 books 成员/团队行：同上。
- [ ] 2.4 证据：每个面的 before/after 帧 + 布局盒断言（脚本生成，
      `design/motion-evidence/batch2/`）。

## 3. 覆盖层与页面级

- [ ] 3.1 Popover / DropdownMenu 开合：若 `nsh/base` 提供 `animation` 入口则统一；
      否则记录平台边界（同批次 1 的 Sheet）。
- [ ] 3.2 `Sheet`：上游新增 `animation` 时接到 `overlayAnimation()`。
- [ ] 3.3 页面级：首页↔会话、设置二级页使用 NSH shared-element；排在 1、2 之后。

## 4. 验收

- [ ] 4.1 每批一个 PR；证据脚本 before/after + reduced-motion，布局盒不变。
- [ ] 4.2 无长任务：`PerformanceObserver` 或等价状态证据。
- [ ] 4.3 `nsh test` 受影响文件逐条绿、`nsh check` 通过、
      `openspec validate keel-motion-batch2 --strict`。
