# error-surface delta (keel-ui-overhaul-slice2)

## ADDED Requirements

### Requirement: 503 用户文案不重复前缀

当服务器 503 详情已经包含「Service unavailable / 服务暂不可用 / the service is
temporarily unavailable」等同一语义时，用户可见文案 MUST 只保留一层前缀，
MUST NOT 出现 `Service unavailable: The service is temporarily unavailable...` 或
`服务暂不可用：服务暂不可用…` 这类重复。

#### Scenario: 英文 503
- **WHEN** 服务器 503 详情为 "The service is temporarily unavailable."
- **THEN** 用户文案只显示该句一次，不再套 "Service unavailable:"

#### Scenario: 中文 503
- **WHEN** 中文 locale 收到同一 503 详情
- **THEN** 文案只保留一层中文前缀，不重复「服务暂不可用」
