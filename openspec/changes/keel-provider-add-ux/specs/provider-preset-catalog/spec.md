# provider-preset-catalog Specification

## Purpose

Defines the bundled provider preset catalog the Add Provider surface reads: a
typed schema for vendors, third-party relays and local servers, region/endpoint
resolution, search, and the explicit boundary between bundled data and a future
partner/sponsor feed. The catalog contains no credentials and performs no IO.

## ADDED Requirements

### Requirement: A preset names a service, regions and the key page

Every preset MUST carry a stable `id`, a display `name`, a `kind`
(`vendor` | `relay` | `local`), a monochrome icon name, a one-line `note`, and
at least one region. A region MUST carry an `id`, a display `name`, an
`apiType` from the document's protocol vocabulary and an https (or loopback
http for local) `baseUrl`; it MAY carry its own `keysUrl`, `website`, note and
recommended model ids. The first region MUST be the default. A preset MUST NOT
carry a credential value or a credential reference.

#### Scenario: preset selection resolves the first region
- **WHEN** the reader selects a preset without choosing a region
- **THEN** the endpoint step is prefilled with the first region's `apiType` and
  `baseUrl`
- **AND** the keys link uses that region's `keysUrl` when it has one, otherwise
  the preset's

#### Scenario: region switch swaps the endpoint
- **WHEN** the reader chooses another region of the same preset
- **THEN** the endpoint and protocol fields are replaced by that region's pair
- **AND** a region-specific keys link follows when it declares one

#### Scenario: local preset needs no key
- **WHEN** the reader selects a local preset marked `noKey`
- **THEN** the credential step offers the document's `access.type: "none"`
- **AND** no service-key or reference input is required to continue

### Requirement: The catalog is bundled and searchable

The catalog MUST be static client data in this change; it MUST NOT be fetched
from a partner endpoint. Search MUST match, case-insensitively, the preset
`name`, `id`, one-line note, endpoint host and recommended model ids, and MUST
group matching presets by kind. A query with no match MUST produce an empty
state that offers the custom-provider path; it MUST NOT render a fabricated
result.

#### Scenario: search by host
- **WHEN** the reader types a host fragment such as `openrouter.ai`
- **THEN** the matching relay preset is shown
- **AND** presets whose name/note/model do not match are hidden

#### Scenario: no match
- **WHEN** the query matches no preset
- **THEN** the sheet shows an empty state naming the query
- **AND** offers 自定义 Provider as the way forward

### Requirement: Bundled presets are not presented as sponsored

Because this change has no partner feed, the UI MUST label the third-party
group as 第三方中转 (or an equivalent neutral term) and MUST NOT claim that a
preset is a sponsor, a partner, or live-fetched. Partner/sponsor sync MUST be a
follow-up change with an owned data source.

#### Scenario: third-party group label
- **WHEN** a preset has `kind: "relay"`
- **THEN** it is grouped under the neutral third-party heading
- **AND** no sponsored/partner badge is rendered

### Requirement: Endpoint comparison is normalized

Duplicate endpoint detection MUST compare the protocol's base URL after
trimming whitespace, lower-casing the scheme and host, removing a trailing
slash, and removing a default port. It MUST ignore query strings and fragments.
The comparison MUST be able to exclude the provider being edited.

#### Scenario: trailing slash is the same endpoint
- **WHEN** one provider declares `https://api.example.com/v1/` and another
  declares `https://api.example.com/v1`
- **THEN** they are reported as the same endpoint

#### Scenario: different paths are different endpoints
- **WHEN** one provider declares `https://api.example.com/v1` and another
  declares `https://api.example.com/v2`
- **THEN** they are not reported as the same endpoint
