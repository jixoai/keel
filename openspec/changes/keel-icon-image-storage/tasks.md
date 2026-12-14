# Tasks: keel-icon-image-storage

## 1. Contract and design

- [x] 1.1 Write the design decision: client-side render (PNG via NSH
      `OffscreenCanvas`, self-contained SVG where the host has no offscreen
      canvas), upload, persist `{fileId}` only. Evidence: `design.md`.
- [x] 1.2 Add the `icon-image-storage` spec delta and modify the
      `identity-access` Bot avatar requirement. Evidence: `specs/`.

## 2. Renderer and blob helpers

- [x] 2.1 Add `web/src/data/icon-image.ts`: `renderIconImage(recipe, palette)`
      draws shape/gradient/pattern/text on a 128×128 offscreen canvas and returns
      a PNG blob; on `ERR_FEATURE_UNAVAILABLE_ON_PLATFORM` it returns a
      self-contained SVG blob (`image/svg+xml`). Add pure SVG-string helpers for
      fixtures.
- [x] 2.2 Add `web/src/data/blob-image.ts`: upload a rendered icon through the
      existing `upload(file: Blob)` path, resolve a `fileId` to a fixture blob
      URL or the live `/v1/files/<id>` path, and register the fixture uploader /
      blob registry.
- [x] 2.3 Add `web/src/ui/stored-icon.tsx`: render a stored `fileId` as an
      `<Image>` (fixture data URL or live blob + `file:` web ticket), with a
      caller-provided fallback.

## 3. Project logo: image reference end-to-end

- [x] 3.1 Store: validate `projects.logo` shape strictly (`{}` or
      `{"fileId":"<uuid>"}`; unknown/recipe keys refused) on create and update.
- [x] 3.2 API: validate the logo `fileId` as this tenant's complete `image/*`
      upload (mirror `validateBotAvatar`); refuse missing/incomplete/foreign/
      non-image blobs with 400. Evidence: API tests.
- [x] 3.3 Client contract: make `ProjectLogoRef = {fileId?}` the persisted/wire
      shape; keep the recipe only as an editor draft type; parser ignores
      retired keys.
- [x] 3.4 Create sheet: keep the text/emoji + style controls and local preview;
      on submit render → upload → send `{fileId}`, surfacing render/upload
      failures. Evidence: browser flow.
- [x] 3.5 Consumers (`ProjectLogo`, project chips, project detail) render the
      stored image; a row without an image shows the letter fallback. Evidence:
      screenshots.

## 4. Bot avatar: text input, image storage

- [x] 4.1 Server write edge refuses `avatar.kind="text"` (create/PATCH) with a
      field error that names the replacement; reads keep projecting legacy text
      rows. Evidence: API tests.
- [x] 4.2 Add `botAccess.saveBotAvatar` (updateBot + local projections).
- [x] 4.3 Bot identity section: keep a text/emoji input, preview the stored
      image (or legacy text/mascot), and on save render → upload → PATCH
      `{kind:"image", fileId}`. Evidence: browser flow.
- [x] 4.4 Bot list/table/cards show the stored image when present.

## 5. Fixtures

- [x] 5.1 Seed fixture blobs as real image data URLs; project logo and Bot
      avatars reference them by `fileId`; `?fixture=1` shows stored images.
- [x] 5.2 Fixture create/upload path records the rendered blob and returns the
      fileId so a newly created project keeps showing its image.

## 6. Tests

- [x] 6.1 Server: project logo complete / incomplete / foreign / non-image /
      recipe shape; Bot text write refused; legacy text read projected; DB row
      holds only `{"fileId":…}`.
- [x] 6.2 Client: project logo parsing, Bot avatar legacy text read, renderer
      fallback to SVG in headless, text-input save path uploads an image and
      PATCHes an image, fixture blob resolution.
- [x] 6.3 Add new test files to `scripts/web-tests-shards.json` and run
      `node scripts/web-tests-shards.mjs --check`.

## 7. Evidence and delivery

- [x] 7.1 Script-generated evidence under
      `openspec/changes/keel-icon-image-storage/evidence/`: API JSON + DB row,
      negative upload cases, screenshots 1280/390 × light/dark for project
      create, Projects/Sessions display and Bot avatar save; HTML report with
      UNCOVERED=0.
- [x] 7.2 Run `go test` for the touched packages, `nsh check`, the relevant TUI
      tests, and `scripts/kit-gate.sh` where applicable.
- [x] 7.3 Commit on `task/keel-320-icon-image`, push, open one PR with the
      required subject/body, and reclaim every server/daemon started for
      evidence.
