# Spec delta: trigger-crud (keel-skills-projection)

## MODIFIED Requirements

### Requirement: The create body is a TriggerSpec with a server-owned identity

The create body MUST be a `TriggerSpec` object and MUST reject unknown fields with 400. `id`,
`kind` (interval/cron/webhook), `prompt` and `botId` MUST be required. `skills` is an optional
array of skill names; an unresolvable name MUST answer 400. The server MUST override `tenantId`
with the caller's tenant and MUST set `owner` to the stable non-plugin token `api`; a body value
for either field MUST be ignored, never honored.

#### Scenario: forged tenant or owner
- **WHEN** a create body carries another tenant's `tenantId` or `owner: "plugin:x"`
- **THEN** the created trigger reports the caller's tenant and `owner: "api"`

#### Scenario: duplicate id
- **WHEN** a second create names an id already registered in this tenant
- **THEN** the server answers 409 and the original registration is unchanged

#### Scenario: unknown skill name
- **WHEN** a create body names a skill that is not in the owner tenant's skill registry
- **THEN** the server answers 400 and nothing is registered

### Requirement: PATCH accepts exactly the mutable fields

The PATCH body MUST be exactly `enabled` (bool), `schedule` (string), `prompt` (string),
`skills` (array of strings), `catchUpLimit`, `maxAttempts` and `maxConcurrent` (int). Any other
field MUST answer 400, and a body naming no field MUST answer 400. A non-positive
attempt/concurrency bound MUST answer 400. `schedule` MUST NOT be writable on a webhook trigger.

#### Scenario: unknown patch field
- **WHEN** a PATCH body carries `tenantId` or an empty object
- **THEN** the server answers 400 and the trigger is unchanged

#### Scenario: patch replaces the declared skills
- **WHEN** a PATCH body carries `skills: ["a", "b"]`
- **THEN** the stored trigger reports `skills: ["a", "b"]` and the previous list is replaced,
  not merged

## ADDED Requirements

### Requirement: A trigger may declare the skills its turn uses

The engine MUST accept an optional `skills` list on a `TriggerSpec`. Each name MUST be trimmed
and deduplicated and MUST resolve in the owner tenant's skill registry at registration. A
tenantless trigger (manual/webhook) resolves the names at fire time in the caller's tenant.

#### Scenario: a declared skill is stored and reported

- **WHEN** a trigger is created with `skills: ["scheduled-ops"]` and that skill exists
- **THEN** `GET /v1/triggers/{id}` reports `skills: ["scheduled-ops"]`

#### Scenario: duplicate and blank names are normalized

- **WHEN** a create body carries `skills: [" a ", "a", ""]`
- **THEN** the stored declaration is exactly `["a"]`

#### Scenario: trigger status reports declared skills

- **WHEN** any trigger is read, created or patched
- **THEN** the response carries the trigger's declared `skills` (empty when none declared)

### Requirement: A fire pins declared skills through durable skill.loaded events

On fire the engine MUST resolve each declared skill from the same tenant skill registry and
persist one durable `skill.loaded` event per skill carrying name, description, hash, location,
bounded body and allowed tools, deduplicated against the fire idempotency key, before the turn
is committed. The fired `user.message` text MUST remain the trigger prompt.

#### Scenario: the fired turn carries the skill body

- **WHEN** a trigger declaring a skill fires
- **THEN** the session has a `skill.loaded` event for that skill before the `user.message`,
  the attempt's system prompt contains the `<loaded_skills>` section with the skill's name and
  hash, and the `user.message` text equals the trigger prompt

#### Scenario: retried fire writes one pin per skill

- **WHEN** the same fire is retried with the same idempotency key
- **THEN** each declared skill has exactly one `skill.loaded` event and the turn is deduped

#### Scenario: body and tool policy match the skill command path

- **WHEN** a trigger declares a skill with a large body or `allowed-tools`
- **THEN** the injected body is bounded by the same cap as `/skill:<name>` and the declared
  allowed tools restrict the fired attempt the same way

### Requirement: A declared skill that no longer resolves fails the fire closed

If a declared skill cannot be resolved at fire time the engine MUST refuse the fire with a
typed error and record an audit entry naming the missing skill; no `user.message` is committed.

#### Scenario: skill removed after registration

- **WHEN** a skill is removed after a trigger declared it and the trigger fires
- **THEN** the fire is refused, the audit names the missing skill and the session has no new
  `user.message`
