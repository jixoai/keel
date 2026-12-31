# model-catalog delta (keel-native-web-search)

## ADDED Requirements

### Requirement: Native web search evidence inference and manual override

`supportsNativeWebSearch` MUST be derived from evidence: CSV `webSearch=true`;
CSV `supportedParameters` naming a web search control; CSV OpenRouter
`pricing.raw.openrouter.web_search>0`; and protocol/model families (Anthropic,
OpenAI Responses, Perplexity, OpenRouter). Exact user rules MUST override. A
wire with no native encoding (first-party OpenAI Chat non-search model) MUST
stay false even when CSV says true.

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
