# Design: keel-icon-image-storage

## Decision: render on the client, PNG first, SVG fallback

No server-side rasterizer (no headless browser, no font/emoji pack) is
introduced. The client owns the composition because the editor already owns the
font, pattern, gradient and shape controls.

| Host | OffscreenCanvas | Stored artifact |
|---|---|---|
| Web page (browser) | yes (`canvas.convertToBlob`) | `image/png` |
| NSH native (macOS/Windows/Android) | yes (native CGContext/Android Canvas) | `image/png` |
| TUI | no offscreen canvas | `image/svg+xml` |
| `nsh test` headless | no offscreen canvas | `image/svg+xml` |

The renderer attempts `new OffscreenCanvas(128,128)` + `convertToBlob({type:
"image/png", scale: 1})`. If the host rejects with
`ERR_FEATURE_UNAVAILABLE_ON_PLATFORM` (the documented no-canvas error), it
returns a self-contained SVG document instead: a `<linearGradient>`, a
`<pattern>` for dots/lines, a clip path for rounded/circle/square, and one
`<text>` element with a system font/emoji stack. No external image, font or
script reference is embedded. The SVG is uploaded as `image/svg+xml`, which the
existing blob/avatar validation already accepts as `image/*`.

Why not always SVG: the Owner's primary surfaces are the web and native shells,
where a PNG is a fixed raster every consumer can display without an SVG text
stack, and emoji rasterization is native. Why not always PNG: a TUI user can
create a project; refusing the save because a terminal has no canvas would make
the feature host-dependent. The SVG is the honest degraded artifact, and it is
still a real image file, not metadata.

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
