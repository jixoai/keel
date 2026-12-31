# Tool-surface delta (keel-composer-model-context-access)

## ADDED Requirements

### Requirement: Destructive MCP approval honours the session access mode

The destructive MCP approval gate (`cmd/keel/mcp_approval.go`) MUST read the
run session's access mode before opening a human decision: `full` allows the
destructive call without a decision row and records the auto-allow (the
`mcp.use` authorization gate still runs before the tool call); `ask` and `auto`
open the durable human decision exactly as before. Non-destructive MCP tools
were never gated and MUST stay ungated.

#### Scenario: full mode allows a destructive tool

- **WHEN** the session mode is `full` and the model calls a destructive MCP tool
- **THEN** the call proceeds without a human decision and the auto-allow is
  audited

#### Scenario: ask mode still asks

- **WHEN** the session mode is `ask`
- **THEN** the durable decision and its Allow/Deny semantics are unchanged
