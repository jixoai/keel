# embedding-port

## Purpose

Keel 的 embedding 能力端口：以批量的 `embedding.create` 契约为插件与工具提供本地/云端向量生成，返回模型/维度/版本元数据并以专用表计量用量，同时不把向量或输入正文持久化进 Keel。

## ADDED Requirements

### Requirement: `embedding.create` has a stable batched contract

Keel MUST expose an `embedding.create` port that accepts a provider/model identity, an
ordered batch of input strings, an optional requested dimension, an optional expected model
version and a required `requestId` (the tool supplies a host-generated one). The result MUST
return vectors in the same order, the actual serving provider/model id/dimension/version and
usage counts. The port MUST enforce bounded batch size and total input bytes and MUST fail
the whole request on a partial batch rather than returning a shorter list. A replay with
the same `requestId` MUST record at most one usage row.

#### Scenario: ordered batch
- **WHEN** a caller sends three inputs
- **THEN** the result contains three vectors in the same order with matching model/dimension metadata

#### Scenario: oversized batch
- **WHEN** a request exceeds the input count or byte bound
- **THEN** it is refused with a typed `batch_too_large` error before any provider call

#### Scenario: replay does not double-meter
- **WHEN** the same `requestId` is submitted twice
- **THEN** the usage ledger still has one entry for that request

### Requirement: v1 adapters are host code; feature ports are declarations

`embedding.create` MUST be served by host code selected by a configured `embedding` provider
instance: local is a host-supervised `llama-server` child; cloud is a host OpenAI-compatible
client. A provider plugin MAY declare the `embedding` type and `embedding.create` in
`provides.feature_ports`/`provides.provider.feature_ports`, but the declaration is metadata
only; v1 MUST NOT require a plugin process to serve the port and MUST NOT expose a
feature-port RPC. The sidecar method set remains
initialize/tools/list/tools/call/health/close. An instance whose declaring plugin is not a
host adapter MUST fail with typed `feature_port_not_served` (`embedding_unavailable`
subtype), never fall back. The local adapter MUST use explicitly configured `binaryPath` and
`modelPath`; Keel core MUST NOT bundle or auto-download the `llama-server` binary or model
weights, and an absent path MUST fail closed. A distribution MAY ship both, but Keel core
never fetches them. The v1 local runtime choice is recorded in design (llama.cpp). The cloud
adapter MUST use an OpenAI-compatible `/v1/embeddings` endpoint with a credential reference,
never a credential value in configuration. ONNX Runtime is not the v1 runtime.

#### Scenario: local model missing
- **WHEN** the local adapter is configured without a model file or binary
- **THEN** the call fails with `embedding_unavailable`/`model_not_found` and does not download anything

#### Scenario: sidecar claims embedding.create
- **WHEN** a configured instance is declared only by a sidecar plugin, not a host adapter
- **THEN** the call fails with `feature_port_not_served` and no feature-port RPC is attempted

#### Scenario: cloud credential
- **WHEN** a cloud embedding provider is configured with a secret reference
- **THEN** the adapter resolves the credential from the existing secret seam and never serializes it

### Requirement: Dimension and model version are explicit, not assumed

The result MUST carry the actual model id, dimension and version. A requested dimension
that the model cannot produce MUST fail with `dimension_mismatch`; padding or truncating a
vector MUST NOT happen. An expected model/version mismatch MUST fail with
`model_version_mismatch`. Two models with the same name MUST NOT be assumed to share a
dimension.

#### Scenario: dimension mismatch
- **WHEN** a caller requests 512 dimensions from a model that only produces 1024
- **THEN** the call is refused and no vector is returned

#### Scenario: version change
- **WHEN** the expected model version differs from the adapter's actual version
- **THEN** the call is refused so the caller can build a new index instead of mixing vectors

### Requirement: No silent local-to-cloud fallback

A failed local embedding call MUST NOT be retried on a cloud provider unless the provider
instance explicitly configures a fallback provider and the request allows it. A fallback
MUST set the result's serving provider and record `fallback.fromProviderId`; usage MUST be
attributed to the serving provider and the fallback MUST be audited. Input text MUST NOT
leave the host on an implicit retry.

#### Scenario: local failure
- **WHEN** the local provider is down and no fallback is configured
- **THEN** the call fails with `embedding_unavailable` and no cloud request is made

#### Scenario: explicit fallback
- **WHEN** the provider instance explicitly allows cloud fallback and the request opts in
- **THEN** the result identifies the provider that served the vectors and the fallback is audited

### Requirement: Exposure is a product surface, not a builtin tool

The port MUST be exposed as a product tool `embedding` with the closed action `create`,
plus a trusted `POST /v1/embeddings` API for service callers. It MUST NOT be one of the 11
builtin tools. It MUST be registered only when an embedding provider is configured, MUST
require `model.invoke`, and MUST reach a Bot only when its harness whitelist includes it.
An unconfigured provider MUST return a typed refusal, not a fabricated vector.

#### Scenario: tool not in the builtin set
- **WHEN** the tool surface is counted with an embedding provider configured
- **THEN** the 11 builtin names are unchanged and `embedding` appears as an extra product tool

#### Scenario: unconfigured deployment
- **WHEN** a caller asks for an embedding with no provider configured
- **THEN** the call fails with a typed `embedding_unavailable`/`policy_denied` error and no vector is returned

### Requirement: Usage is metered in a dedicated table without storing content

Every call MUST record one row in `embedding_usage` with provider, model, model version,
dimension, input count, input tokens, tenant, Bot, session, tool-call/request correlation,
and MUST emit a provider telemetry span. Keel MUST NOT persist the input text or the
vectors. There is no existing model quota dimension to apply; v1 MUST enforce the batch/byte
bounds as the hard limit and MUST record usage for future quota work. Cost MUST be visible
through the ledger/telemetry without inventing a price.

#### Scenario: usage row
- **WHEN** a batch of inputs is embedded
- **THEN** `embedding_usage` has one row with provider/model/version/dimension/input count/tokens and no input text or vector is stored

#### Scenario: hard bound is the only refusal
- **WHEN** a request is within the batch/byte bounds and a provider is configured
- **THEN** it is not refused for lack of a model quota because no such quota exists in v1
