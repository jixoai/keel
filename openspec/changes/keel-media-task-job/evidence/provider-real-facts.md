# provider-side real facts (Owner-verified, NOT produced by this change's automated E2E)

> Source: jixoai/keel#133 comments by the Owner (`Gaubee`), 2026-12-12, against the
> base `apib.ai/v1`. These are **external facts attested by the Owner**, not output of
> any automated run in this change. No credential value was ever printed, logged or
> committed.

## Image

| Fact | Value |
|---|---|
| Submit | `POST /v1/images/generations` (OpenAI-images shape; `model`+`prompt`+`size` accepted) |
| Submit response | `200 {"code":200,"data":[{"status":"submitted","task_id":"task_..."}]}` |
| Poll | `GET /v1/tasks/{task_id}` → `status:"completed"` |
| Result path | `result.images[0].url[]` |
| Artifact | real PNG, `1024×1024`, **852,835 bytes**, `file` = `PNG image data` |
| Content | matches the prompt (not a placeholder) |

## Video

| Fact | Value |
|---|---|
| Submit | `POST /v1/videos/generations`, `model:kling-v2-6`, `duration:5`, `aspect_ratio:16:9` |
| Submit response | `200 {"status":"submitted","task_id":"task_..."}` |
| Poll | `GET /v1/tasks/{id}` → `processing` (progress 50→99) → `completed` |
| Result path | `result.videos[0].url[]` |
| Artifact | real MP4, **2,144,339 bytes**, `file` = `ISO Media, MP4 Base Media v1` |
| SHA-256 | `d3e1c3ed7c6f35f4e8108970e5c57108f444275832d5e7176498ecf981310874` |
| Duration/resolution | not measured on the Owner host (no ffprobe); to be probed by the Keel run |

## What this change's automated E2E produced

**Nothing.** The automatic real E2E is BLOCKED: the workspace has no usable credential.

| Checked location | Result |
|---|---|
| `keel/.env` | 5 keys: `KEEL_AITEST_BASE_URL` (= `https://magpie.aiweb.xin`), `KEEL_AITEST_ANTHROPIC_MODEL`, `KEEL_AITEST_IMAGE_MODEL`, `KEEL_AITEST_VIDEO_MODEL`, `KEEL_AITEST_API_KEY`. **No** `KEEL_AITEST_MEDIA_*`. |
| `fde2e/.env.team`, `.env.personal`, `.env.omni2` | no `KEEL_AITEST_MEDIA_*` |
| `~/.keel` secret store | only `config.toml`/`secret.key`/tenant DBs; no such key |
| macOS keychain | no `apib`/`apimart` item |
| Owner's issue comment | `KEEL_AITEST_MEDIA_BASE_URL=https://...` / `KEEL_AITEST_MEDIA_API_KEY=...` are **literal placeholders** (11 and 3 characters) |

The one `KEEL_AITEST_API_KEY` present is the Magpie key. Probing `https://apib.ai/v1/models`
and `https://api.apib.ai/v1/models` with it returns `401 invalid API key`. The key was
**not** reused for any generation call and no Magpie credential was sent anywhere new.

## What is required to run it

```env
# keel/.env (or the deployment secret store; never committed)
KEEL_AITEST_MEDIA_BASE_URL=https://<real-base>/v1
KEEL_AITEST_MEDIA_API_KEY=<real-key>
```

With those present, the runner submits exactly one image and one video (no retries),
records the task id, usage, downloaded sha256, byte size, dimensions (PNG header parse)
and duration (MP4 `mvhd` parse), and writes them back here. If the Owner-supplied task
ids/URLs from the original probe are still retrievable, that run reuses them instead of
submitting again.
