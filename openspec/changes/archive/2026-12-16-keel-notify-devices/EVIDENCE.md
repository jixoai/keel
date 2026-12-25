# 验收证据（6.2–6.4）

本 change 的验收证据由 follow-up change `keel-notify-evidence` 产生并持有：

- 目录：`openspec/changes/keel-notify-evidence/evidence/`
- 报告：`report.html`（脚本 `scripts/keel-notify-e2e/report.mjs` 生成）
- 断言：`steps.json`（浏览器/HTTP 42/42）、`delivery/*.json`（投递 33 条）
- PostgreSQL：`pg-dual-implementation.txt`（987 PASS / 0 FAIL / 0 个 DSN 门控 SKIP；
  本分支 rebase 到 `2878dc0e` 后同一命令重跑，main 在同包新增用例使计数由
  981 升到 987，无跳过、无阈值放宽）
- 安全负控：`grep.json`（用本次运行真实生成的材料值——设备 `p256dh`/`auth`、
  VAPID 公私钥、完整 endpoint——逐字节搜索 16 份响应体 + 整份 `serve.log`，
  合计 17 个文本目标、28,623 字节；`leaks=0`、`endpointPathLeaks=0`；仅
  `GET /v1/notifications/vapid` 按契约返回公钥单列为 `allowedPublicKeyExposure=1`；
  `grep.json` 只记 sha256 与计数，不落原值）
- 进程与端口回收：`receipt.json`（commit/tree、各进程 PID 与退出状态、
  SIGKILL holder、13797/13798/13799 均已释放、二进制 sha256）
- 截图：`shots/`（4 张，真实 web 客户端打真实 `keel serve`；03/04 为不同帧，
  sha256 已断言不等）

豁免（每条在报告第 5 节写明理由，2 条，已去重）：浏览器 service-worker `push` 事件；
设置-设备页渲染推送订阅行（该页是 SSH 设备面）。

复跑：

```bash
bash scripts/keel-notify-e2e/run.sh            # 需要 go/node/nsh/web 构建
KEEL_NOTIFY_SKIP_PG=1 bash scripts/keel-notify-e2e/run.sh   # 只跑浏览器/投递腿
```
