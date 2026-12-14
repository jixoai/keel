# Proposal: keel-icon-image-storage

## Why

A text/emoji icon is currently persisted as a recipe, not as an image. A project
logo is the JSON document `{text, fontSize, pattern, gradientStart, gradientEnd,
gradientAngle, shape}` in `projects.logo`, and every client re-draws it. A Bot
text avatar is the document `{kind:"text", text, preset}`. The icon therefore
only exists as long as a client implements the same recipe: export, a second
client, a future server consumer, or a share target has no icon resource to
show.

Issue #320 (Owner): 文字图标必须渲染成图片存储，不能只存元数据.

## What Changes

### 1. A rendered image is the stored artifact

- Saving a text/emoji icon renders it to a PNG through NSH's
  `OffscreenCanvas` (web, native shells). A host without an offscreen canvas
  (TUI, headless test runs) keeps the text input but disables saving and says
  why; it never persists an SVG. Self-contained SVG remains fixture/offline art
  only.
- The image is uploaded through the platform blob endpoint (`POST /v1/files`);
  only its `fileId` is persisted. No recipe JSON is written for a new icon.
- Identity images accept raster MIME only (`image/png`, `image/jpeg`,
  `image/webp`, `image/gif`); SVG is a 400 because a blob served on the app
  origin must not carry script.
- Consumers render the stored blob (`/v1/files/<id>` with a file ticket, or a
  fixture data URL); they do not re-run the recipe. The blob route is
  `nosniff` and attachment-dispositioned so top-level navigation never renders
  user content inline.

### 2. Project logo is an image reference

- `projects.logo` becomes `{"fileId":"<uuid>"}` (or `{}` for a project without
  a logo). The API and store reject any other shape, including the retired
  `text/pattern/gradient` keys.
- The create/update API validates the reference exactly like the Bot image
  avatar: an existing, complete, `image/*` blob of this tenant. A missing,
  incomplete, non-image or foreign blob is a 400 and the project is not
  written.
- The editor keeps the text/emoji input and style controls as a draft; the
  preview is a local approximation. On 创建项目 the draft is rendered, uploaded
  and only the image reference is sent.

### 3. Bot text avatar is rendered on save

- `POST /v1/bots` and `PATCH /v1/bots/{id}` no longer accept a `kind:"text"`
  avatar document (alpha zero-compat); the field error tells the caller to
  render the glyph and send `kind:"image"`.
- The Bot editor keeps a text/emoji input. Saving renders that input to an
  image, uploads it and PATCHes `{kind:"image", fileId}`. No `{kind:"text"}`
  row is produced by this repository.
- Reads stay honest for a legacy row: a stored `kind:"text"` avatar is still
  projected and parsed, and the UI shows its glyph. It is read-only legacy data;
  any rewrite must become an image.

### 4. Fixtures and tests carry real images

- The development fixture seeds files that are real image bytes (data URLs) and
  projects/logos/bot avatars reference them by `fileId`; `?fixture=1` therefore
  shows the same stored-image path, not a recipe.
- Server API tests cover complete / incomplete / foreign / non-image uploads and
  the retired recipe shape. Client tests cover logo parsing, fixture resolution
  and the text-input-to-image save path.

## Impact

- Affected specs: new `icon-image-storage`; `identity-access` (avatar write
  contract).
- Affected code: `internal/harnessapi/projects.go`, `internal/store/projects.go`,
  `internal/harnessapi/bots.go`, `web/src/data/work-contract.ts`,
  `web/src/data/icon-image.ts` (new), `web/src/data/blob-image.ts` (new),
  `web/src/ui/stored-icon.tsx` (new), `web/src/screens/work-navigation.tsx`,
  `web/src/screens/books/bots.tsx`, `web/src/data/bots.ts`,
  `web/src/data/fixture-identity.ts`, `web/src/data/fixture.ts`.
- Not a data migration: alpha zero-compat. Legacy recipe rows and legacy text
  avatars are displayed through their honest fallback, never rewritten by a
  reader.
