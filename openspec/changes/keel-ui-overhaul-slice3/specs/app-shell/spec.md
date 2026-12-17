# app-shell delta (keel-ui-overhaul-slice3)

## ADDED Requirements

### Requirement: 登录门五态与 390 触控

登录门 MUST 在 required / bootstrap / must-change / offline / denied / success 六个面上
使用同一标题+说明+动作结构；loading MUST 是探针态而非空白；error/permission MUST 说明
原因与下一步。390 下登录门的输入与按钮 MUST 是 ≥44×44 的命中目标，MUST NOT 横向溢出。

#### Scenario: 390 登录
- **WHEN** 390×844 打开 required 登录门
- **THEN** 用户名/密码/进入按钮可完整操作，命中区 ≥44px，无横向溢出

#### Scenario: 错误与权限
- **WHEN** 凭据被拒或账号被 403 拒绝
- **THEN** 页面显示人话原因与重试/联系管理员的下一步，不显示不可执行的表单
