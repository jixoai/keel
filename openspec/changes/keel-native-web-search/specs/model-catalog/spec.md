# model-catalog delta (keel-native-web-search)

## ADDED Requirements

### Requirement: Native web search evidence inference and manual override

`supportsNativeWebSearch` MUST be derived from evidence (CSV webSearch cell,
supportedParameters, OpenRouter web_search price, Anthropic/OpenAI/Perplexity/
OpenRouter families) under a per-wire whitelist. Exact user rules MUST override;
a manual `true` on an unsupported wire/model MUST surface a resolver issue and
fail closed at the driver.

#### Scenario: CSV cell missing but family known

- **WHEN** the catalog row for `anthropic/claude-sonnet-4-5` has no
  `capabilities.webSearch` value
- **THEN** an `anthropic-messages` provider resolving that model reports
  `supportsNativeWebSearch=true` with family evidence
- **AND** a model from a non-native family (for example `openai/gpt-oss-120b`)
  stays `false`

#### Scenario: manual override wins

- **WHEN** a user `providerModelRules` entry sets
  `properties.supportsNativeWebSearch=false` (or `true`) for a catalog model
- **THEN** the resolved model reports the user value, not the inference
