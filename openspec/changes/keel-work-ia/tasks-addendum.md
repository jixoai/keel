# 实施切片（T0，补 schema/API/投影；视觉由 #228 v2 消费）

> 2026-12-13。设计与原 tasks 不变；本文件补「先于视觉完成的数据层」顺序。

- [x] S.1 Schema：`projects`、`project_members`（显式）、`project_sessions`（M2M + created_at）、
      `session_pins`（账号级 sort_key/sort_version）；PG + SQLite 双实现、索引、RLS；只加不删。
- [x] S.2 API/CLI-first：Project CRUD、成员增删、Session 关联/解除、pin/unpin/reorder（409）、
      投影补 `bot` 摘要、`last_user_message_at`、`latest_session_created_at`、`projectChips`；
      先 `keel project …` / `keel session pin …` 跑通再写 UI。
- [x] S.3 事件与排序：session 列表事件携带 project/pin 变更；Bots 按 Owner 最近消息、
      Sessions 按 updated_at、Projects L2 按会话 create_time（服务端权威）。
- [ ] S.4 视觉（#228/DESIGN-LANGUAGE-V2）：顶栏、索引、命令面板 EntityRef、通知中心、会话卡片
      统一消费 S.2 字段，禁止客户端猜 Bot/Project。
