# owner-bot

## MODIFIED Requirements

### Requirement: The local desktop always has an Owner Bot

本地部署无完整默认模型时 `keel start` MUST 仍以占位 `fake/fake` seed 可见的 Owner Bot，并在配置完整模型后 reconcile；`auth=required` 仍延迟创建。Owner Bot 同时是 CU 配置初始化基线：**真实 CU 初始化基线** MUST 为文本模型 Bot（`modelKind: text`、provider family `llm`）；`fake/fake` 仅作可见占位（`modelKind: text` 即可），不得执行 CU 初始化，需返回可读状态直至真实文本模型 reconcile。

#### Scenario: fresh local install

- **WHEN** `keel start` runs on a fresh `KEEL_HOME` with no provider configured
- **THEN** `GET /v1/bots` includes the Owner Bot
- **AND** its default model is the placeholder, not an absent model

#### Scenario: model configured later

- **WHEN** a complete default model is configured and the kernel restarts
- **THEN** the deterministic Owner Bot's default model becomes the real model

#### Scenario: placeholder is not a CU initialization baseline

- **WHEN** the Owner Bot still uses the zero-config `fake/fake` placeholder
- **THEN** CU configuration initialization returns a readable "real text model required" status
- **AND** no Keel or Desk configuration is written through CU initialization
- **AND** the placeholder may remain `modelKind=text`; the `family=llm` requirement applies to the reconciled real CU text model
