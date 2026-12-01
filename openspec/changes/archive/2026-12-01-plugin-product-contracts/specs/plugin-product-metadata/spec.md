# plugin-product-metadata Specification

## Purpose

Defines the opaque, namespaced metadata a product may attach to a plugin manifest and read back verbatim from the plugin API without Keel interpreting product semantics.

## ADDED Requirements

### Requirement: Plugin packages carry namespaced product metadata

`plugin.yaml` MUST accept an optional `metadata` map whose keys are product
namespaces (`<reverse-domain>/<name>`) and whose values are JSON-compatible
documents. Keel MUST preserve unknown namespaces verbatim and MUST NOT
interpret product values. The field MUST be optional; a manifest without it
keeps today's behavior.

#### Scenario: product namespace accepted
- **WHEN** a manifest declares `metadata.lens.fde2e.com/apps`
- **THEN** the manifest parses and the value round-trips as canonical JSON
- **AND** Keel does not reject the field merely because it does not know Lens

#### Scenario: unknown namespace preserved
- **WHEN** a manifest declares `metadata.acme.example/panel`
- **THEN** the value is returned unchanged by the plugin API
- **AND** Keel does not validate the product's inner schema

### Requirement: Metadata validation is bounded and field-level

Keel MUST validate the namespace grammar, JSON compatibility, total bytes,
per-key bytes, nesting depth and namespace count. Violations MUST fail with a
field-level error identifying `metadata` and the offending key. YAML tags,
binary values and duplicate keys MUST be rejected.

#### Scenario: invalid namespace key
- **WHEN** a metadata key is not `<reverse-domain>/<name>`
- **THEN** the manifest is rejected with a field-level error
- **AND** the package is not installed

#### Scenario: oversized metadata
- **WHEN** canonical metadata exceeds the total or per-value limit
- **THEN** validation fails before the package is accepted
- **AND** the error names `metadata`

### Requirement: Metadata participates in content identity and lifecycle

Canonical metadata MUST be part of the package content hash and pack revision.
Install, enable/disable and update MUST preserve it; uninstall MUST remove it
with the package. A metadata change MUST change the hash.

#### Scenario: metadata-only change
- **WHEN** a package changes only its metadata
- **THEN** its content hash/pack revision changes
- **AND** an update cannot silently drop the metadata

#### Scenario: disable and update
- **WHEN** a plugin is disabled or updated
- **THEN** its metadata remains readable
- **AND** uninstall removes the package and metadata together

### Requirement: Metadata is read-only API data

`GET /v1/plugins` and `GET /v1/plugins/{id}` MUST expose the raw metadata on
`PluginView`. Keel MUST NOT use metadata for scheduling, tool discovery,
permissions, quota or execution. Products MUST treat it as untrusted display
data and validate their own schema.

#### Scenario: product reads plugin metadata
- **WHEN** a product lists plugins
- **THEN** it receives each enabled/installed plugin's metadata verbatim
- **AND** it does not need to read the package directory

#### Scenario: metadata cannot grant capabilities
- **WHEN** metadata names a tool or permission
- **THEN** Keel does not register that tool or grant that permission
- **AND** execution still follows `provides.tools` and tenant ACLs

### Requirement: Secrets and executable semantics are out of bounds

Metadata MUST NOT be used to carry secrets or executable code. Keel MUST NOT
evaluate, render or execute metadata. Products MUST NOT inject it as HTML/JS;
icon/asset references MUST be resolved through a product allowlist.

#### Scenario: metadata contains a token-like value
- **WHEN** a product places a secret in metadata
- **THEN** Keel still returns it as plain data
- **AND** the contract documents that secrets belong in the secret store, not
  plugin metadata