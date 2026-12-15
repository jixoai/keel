# Tasks: keel-icon-image-storage

## 1. Contract and design

- [x] 1.1 Write the design decision: client-side render (PNG via NSH
      `OffscreenCanvas`; a host without one disables the save with a reason),
      upload, persist `{fileId}` only. Evidence: `design.md`.
- [x] 1.2 Add the `icon-image-storage` spec delta and modify the
      `identity-access` Bot avatar requirement. Evidence: `specs/`.

## 2. Renderer and blob helpers

- [x] 2.1 Add `web/src/data/icon-image.ts`: `renderIconImage(recipe, palette)`
      draws shape/gradient/pattern/text on a 128×128 offscreen canvas and returns
      a PNG blob; a host without one gets `IconRenderUnavailableError` (no SVG
      fallback). Keep pure SVG-string helpers for fixtures only.
- [x] 2.2 Add `web/src/data/blob-image.ts`: upload a rendered icon through the
      existing `upload(file: Blob)` path, resolve a `fileId` to a fixture blob
      URL or the live `/v1/files/<id>` path (relative on web, absolute on
      native), and register the fixture uploader / blob registry.
- [x] 2.3 Add `web/src/ui/stored-icon.tsx`: render a stored `fileId` as an
      `<Image>` (fixture data URL or live blob + `file:` web ticket), with a
      caller-provided fallback.
- [x] 2.4 Harden the blob route: `X-Content-Type-Options: nosniff` and
      `Content-Disposition: attachment` for `/v1/files/{id}`, so user content is
      never rendered inline on a top-level navigation. Evidence: HTTP tests.
- [x] 2.5 Add `web/src/ui/icon-preview.tsx`: the project/Bot editor previews run
      the same renderer as the save and keep the last image while re-rendering.
- [x] 2.6 Make the identity palette theme-neutral and contrast-aware (#327):
      preview and save share one recipe-derived palette (no appearance tokens);
      the light/dark glyph is chosen by midpoint WCAG contrast. Evidence:
      `web/src/data/icon-image.ts`, `evidence/theme-neutral/`.

## 3. Project logo: image reference end-to-end

- [x] 3.1 Store: validate `projects.logo` shape strictly (`{}` or
      `{"fileId":"<uuid>"}`; unknown/recipe keys refused) on create and update.
- [x] 3.2 API: validate the logo `fileId` as this tenant's complete raster
      image upload (mirror `validateBotAvatar`); refuse missing/incomplete/
      foreign/non-image/SVG blobs with 400. Evidence: API tests.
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
      SVG / recipe shape; Bot text write refused on create and PATCH; legacy
      text read projected; legacy project recipe update refused explicitly;
      trailing JSON tokens refused; DB row holds only `{"fileId":…}`.
- [x] 6.2 Client: project logo parsing, Bot avatar legacy text read, a
      canvas-less host refuses the renderer (no SVG write), text-input save path
      uploads an image and PATCHes an image, fixture blob resolution, web/native
      URL resolution.
- [x] 6.3 Add new test files to `scripts/web-tests-shards.json` and run
      `node scripts/web-tests-shards.mjs --check`.
- [x] 6.4 Client: light/dark render bytes are identical, preview and save bytes
      match, and contrast checks cover adversarial gradients (#327). Evidence:
      `web/src/data/icon-image.test.ts`, `web/src/data/icon-save.test.ts`.
- [x] 6.5 Board actor marks (#325): a Bot caller's image avatar projects into
      the actor document's one `avatar` string as `/v1/files/<fileId>`; task and
      thread marks render it through `StoredIcon` and keep the BookAvatar `sm`
      fallback otherwise. Evidence:
      `internal/boardintegration/actor_avatar_pg_test.go`,
      `web/src/screens/board/board.tui.test.tsx`, `evidence/board-actors/`.

## 7. Evidence and delivery

- [x] 7.1 Script-generated evidence under
      `openspec/changes/keel-icon-image-storage/evidence/`: API JSON + DB row,
      negative upload cases, screenshots 1280/390 × light/dark for project
      create, Projects/Sessions display, Bot avatar input/save and Bot
      list/cards; HTML report with UNCOVERED=0, bound to an explicit
      `E2E_CODE_HEAD` (worktree HEAD must equal it).
- [x] 7.2 Run `go test` for the touched packages, `nsh check`, the relevant TUI
      tests, and `scripts/kit-gate.sh` where applicable.
- [x] 7.3 Commit on `task/keel-320-icon-image`, push, open one PR with the
      required subject/body, and reclaim every server/daemon started for
      evidence.
