# plugin-architecture delta (keel-durable-triggers-embedding)

## MODIFIED Requirements

### Requirement: 可逆副作用与热重载

插件装载 MUST 注册可逆副作用（工具、hook、UI、服务）；卸载 MUST 反序撤销且无残留。触发器
MUST NOT 是注册副作用：trigger definition 的唯一来源是数据库，插件清单的
`provides.triggers` 只是库存，v1 MUST NOT 在 enable/disable 时创建、改写、启停或删除
definition。HMR MUST 只重载插件代码，MUST NOT 重启会话或丢弃进行中的 run；重载失败 MUST
回滚到上一个 generation，并把失败暴露为可查询状态。

#### Scenario: 卸载无残留
- **WHEN** 停用一个提供工具与 hook 的插件
- **THEN** 其工具、hook、UI 注册全部撤销，模型面与面板不再出现它；既有 trigger definition
  不变

#### Scenario: 热重载不打断 run
- **WHEN** 在会话运行中热重载一个非内核插件
- **THEN** 当前 run 继续完成；下一次工具调用使用新版本；失败则回滚并记录
