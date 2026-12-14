# Design: keel-icon-image-storage

## Decision: render on the client; PNG is the only identity-image artifact

No server-side rasterizer (no headless browser, no font/emoji pack) is
introduced. The client owns the composition because the editor already owns the
font, pattern, gradient and shape controls.

| Host | OffscreenCanvas | Identity-image save |
|---|---|---|
| Web page (browser) | yes (`canvas.convertToBlob`) | `image/png` |
| NSH native (macOS/Windows/Android) | yes (native CGContext/Android Canvas) | `image/png` |
| TUI | no offscreen canvas | disabled, with an honest reason |
| `nsh test` headless | no offscreen canvas | disabled / renderer refuses |

The renderer runs `new OffscreenCanvas(128,128)` + `convertToBlob({type:
"image/png", scale: 1})`. If the host rejects with
`ERR_FEATURE_UNAVAILABLE_ON_PLATFORM` (the documented no-canvas error), it throws
`IconRenderUnavailableError`; the editor keeps the text/emoji input but disables
saving and says the host cannot render an image. It never writes an SVG.

An SVG served from `/v1/files/{id}` on the app origin can carry script; making
SVG a persisted identity image would turn a file upload into a same-origin XSS
primitive. Identity images therefore accept raster MIME only (`image/png`,
`image/jpeg`, `image/webp`, `image/gif`), and the blob route sends
`X-Content-Type-Options: nosniff` plus `Content-Disposition: attachment`, so a
top-level navigation downloads user content instead of rendering it.
Self-contained SVG remains fixture/offline art only (seeded demo icons); it never
enters the identity-image write path.

## Storage shape

Before (project):

```json
{"text":"🚀发","fontSize":20,"pattern":"dots","gradientStart":"#2563eb",
 "gradientEnd":"#14b8a6","gradientAngle":135,"shape":"circle"}
```

After (project):

```json
{"fileId":"0f0f…"}
```

Before (Bot avatar):

```json
{"kind":"text","text":"K","preset":0}
```

After (Bot avatar):

```json
{"kind":"image","fileId":"0f0f…"}
```

`{}` remains a valid empty project logo. `kind:"mascot"` remains a Bot avatar
kind (it is a built-in drawing, not user text). `kind:"text"` is read-only
legacy: the read projection still returns a stored text row, but every write
edge in this repository refuses it.

## Validation mirror

Project logo validation is the same three store facts the Bot avatar check
uses (`internal/harnessapi/bots.go` `validateBotAvatar`):

1. `BlobMetaOf(ctx, tenantID, fileID)` exists (a foreign id is `ErrNoBlob`);
2. `meta.Complete`;
3. `strings.HasPrefix(strings.ToLower(meta.Mime), "image/")`.

The store additionally validates the reference's shape (`{"fileId":"<uuid>"}`
or `{}`, strict unknown-field rejection) so no API path can persist a recipe.

## Consumer path

`web/src/data/blob-image.ts` resolves a `fileId` to a URL:

- a fixture-registered `blob:`/`data:` URL (the development transport), or
- `/v1/files/<fileId>` (live), to which `StoredIcon` appends a `file:` web
  ticket minted through the existing `fileWebTicket` / `store.webTicket`
  helpers. Fixture (`?fixture=1`) demos therefore show real image bytes, not a
  recipe, and a live image uses the platform blob route.

## Legacy read behavior

- Project rows written before this change contain a recipe. The client parser
  no longer reads those keys, so such a project renders its letter fallback
  (honest "no image stored"). No dual-read shim and no background migration.
- Bot rows written before this change contain `{kind:"text"}`. The parser keeps
  the text branch so the row is not converted into "no avatar"; the UI renders
  its glyph. A save from that UI produces an image and replaces the legacy row.
