# local-secrets delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: The key does not leak through child environments

The key MUST be passed to the auth layer and tenant secret box through `serveOptions`; `keel start` MUST NOT export it process-wide. Browser helpers, MCP stdio servers, command hooks and update helpers MUST NOT inherit the deployment secret. PostgreSQL was removed in issue #749, so there is no longer a database child process that could inherit it.

#### Scenario: native client and sidecars

- **WHEN** `keel start` launches the native client or any sidecar
- **THEN** its environment contains `KEEL_AGENT_URL` but not `KEEL_SECRET_KEY`
