# icon-image-storage Specification

## Purpose

Defines how a user-authored text/emoji icon becomes a real image artifact:
rendered on the client, uploaded to the platform blob store, and referenced by
id. Recipes may describe an editor draft; they are never the persisted icon.

## ADDED Requirements

### Requirement: A saved icon is a rendered image blob

Saving a text/emoji icon (a project logo or a Bot avatar) MUST render the
composed icon to an image and upload it through `POST /v1/files`. Only the
returned `fileId` MUST be persisted. The persisted document MUST NOT contain the
composition recipe (`text`, `fontSize`, `pattern`, `gradient*`, `preset`).

The renderer MUST attempt a PNG through NSH's `OffscreenCanvas` where the host
renders one. Where `convertToBlob` rejects with
`ERR_FEATURE_UNAVAILABLE_ON_PLATFORM` (TUI, headless test runs), it MUST
produce a self-contained SVG document (gradient, pattern, shape clip and text;
no external font, image or script) and upload it as `image/svg+xml`.

#### Scenario: web/native save
- **WHEN** the user saves an icon with text `🚀发`, dots, a gradient and a circle
- **THEN** a PNG blob is rendered and uploaded
- **AND** the write carries only the returned `fileId`

#### Scenario: host without an offscreen canvas
- **WHEN** `OffscreenCanvas.convertToBlob` rejects with
  `ERR_FEATURE_UNAVAILABLE_ON_PLATFORM`
- **THEN** the save path produces a self-contained `image/svg+xml` blob and
  uploads it instead of failing

### Requirement: Project logo references a complete image upload

`projects.logo` MUST be `{}` or `{"fileId":"<uuid>"}`. Create and update MUST
refuse any other member (including the retired `text`, `pattern`, `gradient*`
and `shape` keys) with a 400.

When `fileId` is present, the API MUST prove it names an existing, complete,
`image/*` blob of the same tenant. A missing, incomplete, non-image or
cross-tenant blob MUST be a 400 and MUST NOT write the project.

#### Scenario: image logo round-trip
- **GIVEN** this tenant completed an image upload
- **WHEN** `POST /v1/projects` or `PATCH /v1/projects/{id}` sends
  `{"logo":{"fileId":"<id>"}}`
- **THEN** the response and every later read carry the same reference
- **AND** the stored JSON holds no recipe keys

#### Scenario: incomplete / foreign / non-image upload
- **WHEN** the logo names a metadata-only upload, another tenant's blob, or a
  `text/plain` blob
- **THEN** the API answers 400 and no project row is created or changed

#### Scenario: recipe document refused
- **WHEN** a create/update sends `{"logo":{"text":"售","shape":"square"}}`
- **THEN** the API answers 400 and the store does not accept the document

### Requirement: Bot text avatar is an input, not a stored kind

The Bot editor MAY accept a text/emoji avatar input. Saving it MUST render that
input to an image, upload it, and write `{"kind":"image","fileId":"<id>"}`.
`POST /v1/bots` and `PATCH /v1/bots/{id}` MUST refuse a `kind:"text"` avatar
with a field-level 400.

A stored legacy `kind:"text"` row MUST still be projected and displayed as its
glyph (honest read); no reader may invent a different avatar for it, and no
write path in this repository may produce a new one.

#### Scenario: text input save
- **WHEN** the user types `售` in the Bot avatar field and saves
- **THEN** the client uploads a rendered image and PATCHes
  `{"avatar":{"kind":"image","fileId":"…"}}`
- **AND** the Bot read returns the image avatar

#### Scenario: text write refused
- **WHEN** a client PATCHes `{"avatar":{"kind":"text","text":"K"}}`
- **THEN** the API answers 400 with a field error, and the stored avatar is
  unchanged

#### Scenario: legacy text row read
- **GIVEN** a Bot row already stores `{"kind":"text","text":"K"}`
- **WHEN** the Bot is read or listed
- **THEN** the projection returns that text avatar unchanged
- **AND** the UI renders `K`

### Requirement: Consumers render the stored image

A consumer MUST display the icon through the platform blob path:
`/v1/files/<fileId>` with a `file:<id>` web ticket, or a fixture-provided image
URL under the development transport. It MUST NOT re-run the composition recipe
from a persisted document.

#### Scenario: live blob image
- **WHEN** a project chip or Bot avatar references a stored image
- **THEN** it renders the blob bytes

#### Scenario: fixture transport
- **WHEN** the app runs with `?fixture=1`
- **THEN** seeded projects and Bots resolve their `fileId` to real image bytes
  and the rendered markup contains an `<Image>`, not a recipe-drawn mark

### Requirement: Fixture blobs are real image sources

The development fixture MUST register image URLs for each seeded icon `fileId`
and MUST record a rendered blob's URL when the fixture save path uploads one, so
a newly created project keeps showing its image without a live server.

#### Scenario: fixture create then read
- **WHEN** a project is created under `?fixture=1` with a rendered logo
- **THEN** the fixture returns a `fileId` whose URL resolves to the rendered
  image bytes on the next read
