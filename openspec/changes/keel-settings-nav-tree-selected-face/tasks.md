# Tasks: keel-settings-nav-tree-selected-face (#748)

- [x] 1.1 Reproduce BEFORE on packaged web build (1280/390 × dark/light, flows:
      展开组行、点当前子项、深链 about、收起再展开组行) + DOM 证据；
      定位根因：sg Tree pointer press 切换 cursor 到组行 + renderItem 自绘第二层底色
      + renderItem 根 View 只有内容高度（16/18px）+ rail 条件插入位移 + 缩进线随内容高度。
- [x] 1.2 OpenSpec change proposal/spec/tasks；`openspec validate --strict`。
- [x] 1.3 `weights/settings/nav-tree.tsx`：去掉 renderItem 自绘底色；行内容满 44px 居中；
      固定 rail 槽位 + 分组 disclosure 槽 + 子项 24px 缩进槽（1px 线贯穿行高）；
      `settingsDestinationTreeId`；pointer 按下折叠分组后 cursor 复位到目的地行。
- [x] 1.4 Tests: `settings-nav.test.ts` pure destination id；`settings-ia.tui.test.tsx`
      单一选中面/组行不抢选中/行高与槽位；`settings-nav-floating.web.test.tsx`
      row 内容高度与唯一 selected 断言。
- [x] 1.5 Gates: `nsh check`、TUI tests、node lints、openspec validate strict、
      `git diff --check`。
- [x] 1.6 Evidence: `evidence/capture.mjs` + `evidence/report.json/html` + shots
      (1280/390 × dark/light, before/after) + README。
- [x] 1.7 Cleanup lockfiles/servers; commit/push; PR (`Refs #748`, `Refs #741`).
