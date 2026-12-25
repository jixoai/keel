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

The renderer MUST produce a PNG through NSH's `OffscreenCanvas`. Where the host
has no offscreen canvas (`ERR_FEATURE_UNAVAILABLE_ON_PLATFORM`: TUI, headless
test runs), the editor MUST keep the text/emoji input but disable saving and
explain that the host cannot render an image; it MUST NOT persist an SVG or a
recipe. Self-contained SVG helpers MAY exist for fixture/offline art only, and
MUST NOT enter the identity-image write path.

Only raster MIME types MUST be accepted as identity images: `image/png`,
`image/jpeg`, `image/webp`, `image/gif`. An `image/svg+xml` reference MUST be a
400, because a blob served on the app origin can carry script.

#### Scenario: web/native save
- **WHEN** the user saves an icon with text `🚀发`, dots, a gradient and a circle
- **THEN** a PNG blob is rendered and uploaded
- **AND** the write carries only the returned `fileId`

#### Scenario: host without an offscreen canvas
- **WHEN** `OffscreenCanvas.convertToBlob` rejects with
  `ERR_FEATURE_UNAVAILABLE_ON_PLATFORM`
- **THEN** the save action is unavailable with an honest reason
- **AND** no SVG blob and no recipe document is written

#### Scenario: an SVG reference is refused
- **WHEN** a project logo or Bot avatar names a complete `image/svg+xml` upload
- **THEN** the API answers 400 and does not write the mark

### Requirement: Identity images use a theme-neutral palette

A saved identity image (project logo or Bot text avatar) MUST be rendered with a
theme-neutral palette shared by the editor preview and the save path. The
palette MUST NOT read the current appearance tokens (`brandMuted`,
`foreground`, `mutedForeground` or equivalent), so the same recipe produces the
same stored pixels in light and dark. Preview and save MUST call the same
palette/renderer; there MUST NOT be a second colour constant set.

The palette MUST be contrast-aware: the glyph MUST use the light or dark ink
with the higher WCAG contrast against the background it sits on (the gradient
midpoint for a gradient; the fixed solid palette otherwise). Shapes, gradients
and patterns are unchanged.

Alpha zero compatibility: already saved images MUST NOT be migrated; they keep
their existing pixels until the owner re-saves, which creates the new artifact.

#### Scenario: same bytes under both appearances
- **WHEN** the editor renders the same recipe in light and in dark appearance
- **THEN** the preview bytes are identical
- **AND** saving it produces the same bytes in both appearances

#### Scenario: preview equals save
- **WHEN** the editor previews a recipe and then saves it
- **THEN** the preview image bytes and the stored blob bytes are identical

#### Scenario: old image is not migrated
- **WHEN** an icon was saved before this requirement
- **THEN** readers keep displaying its existing bytes
- **AND** only a re-save writes the theme-neutral artifact

### Requirement: Project logo references a complete image upload

`projects.logo` MUST be `{}` or `{"fileId":"<uuid>"}`. Create and update MUST
refuse any other member (including the retired `text`, `pattern`, `gradient*`
and `shape` keys) with a 400.

When `fileId` is present, the API MUST prove it names an existing, complete,
raster image blob of the same tenant. A missing, incomplete, non-image, SVG or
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
URL under the development transport. On the web page the path MAY stay relative
to the page origin; on a native shell whose Image/fetch accepts absolute URLs
only, it MUST carry the launch's API origin. A consumer MUST NOT re-run the
composition recipe from a persisted document.

#### Scenario: live blob image
- **WHEN** a project chip or Bot avatar references a stored image
- **THEN** it renders the blob bytes

#### Scenario: native absolute URL
- **WHEN** the app runs in the native shell (an API origin is configured)
- **THEN** the image source is `http(s)://<api-origin>/v1/files/<fileId>` with
  the file ticket, not a bare path

#### Scenario: fixture transport
- **WHEN** the app runs with `?fixture=1`
- **THEN** seeded projects and Bots resolve their `fileId` to real image bytes
  and the rendered markup contains an `<Image>`, not a recipe-drawn mark

### Requirement: Board actor marks render the stored Bot image

The board actor document carries one plain `avatar` string (a synced platform's
URL, or a reference this deployment resolves); the projection MUST use that
field for a Bot's stored image and MUST NOT add a second avatar field or encode
the `{kind:"image",fileId}` document into the string. The projected value MUST
be the platform blob route `/v1/files/<fileId>`; the blob route re-checks the
tenant and the file ticket on every read, so the actor reference exposes no
bytes the reader could not already fetch through the Bot's tenant.

Board task/thread actor marks MUST render the reference through the
stored-image consumer (absolute API base + `file:<id>` ticket, or the fixture's
data URL). An actor without an image reference — a human, a legacy text avatar,
a mascot or a malformed row — MUST keep the existing one-letter fallback. The
mark MUST keep the BookAvatar `sm` footprint, so a row's metrics and hit
targets do not change when the image mounts (alpha zero compatibility: no
migration of existing actor rows).

#### Scenario: Bot posts to the board
- **WHEN** a Bot whose avatar is `{kind:"image", fileId:"<id>"}` posts or
  replies
- **THEN** its board actor view carries `avatar: "/v1/files/<id>"`
- **AND** the task/thread mark draws the stored image

#### Scenario: actor without an image
- **WHEN** the actor is a human, carries a legacy text avatar, or the stored
  document is malformed
- **THEN** the mark keeps the one-letter fallback and no image request is made

#### Scenario: mark footprint unchanged
- **WHEN** the image mounts beside the letter fallback in the same thread
- **THEN** both marks occupy the same BookAvatar `sm` box

### Requirement: Blob responses cannot execute on the app origin

`GET /v1/files/{id}` MUST answer with `X-Content-Type-Options: nosniff` and
`Content-Disposition: attachment`, so a top-level navigation downloads user
content instead of rendering it inline. Image subresources MUST still paint
(they ignore the attachment disposition).

#### Scenario: SVG attachment navigation
- **WHEN** a caller navigates directly to `/v1/files/{id}` for an SVG upload
- **THEN** the response is an attachment with nosniff
- **AND** the bytes are not executed as a document on the app origin

### Requirement: Fixture blobs are real image sources

The development fixture MUST register image URLs for each seeded icon `fileId`
and MUST record a rendered blob's URL when the fixture save path uploads one, so
a newly created project keeps showing its image without a live server.

#### Scenario: fixture create then read
- **WHEN** a project is created under `?fixture=1` with a rendered logo
- **THEN** the fixture returns a `fileId` whose URL resolves to the rendered
  image bytes on the next read
