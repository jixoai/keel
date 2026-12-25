# Real-server credential verification (2.5)

Date: 2026-12-04. Baseline: main `84ae4228` (keel-lite: `-tags "sqlite keel_board_sqlite keel_lite"`,
web: `nsh package --target web`).

Two real `keel serve` instances, same tenant model document (provider `s2api`,
`access.env = S2API_KEY`, dummy process key), `auth = "local-only"`, SQLite:

| Case | `KEEL_SECRET_KEY` | Result |
|---|---|---|
| no-key | unset | `provider-config-credential-unavailable` visible; service-key mode not rendered; reference mode usable; copy never mentions `KEEL_SECRET_KEY` |
| with-key | 32-byte hex | service-key mode switches in and the paste field renders (`provider-config-credential-service-key`) |

Both 1440×1000 and 390×844: 0 page/console errors, no horizontal overflow in the
dialog. The dialog opened from Settings → 模型接入 → 配置 S2API on the packaged
web build; the server log confirms `provider: s2api / model: deepseek-v4.1-flash`.

Commands (keys are per-run throwaways; the process key is a dummy):

```bash
# no-key
keel-lite serve -project proj-a -web-dir webdist/Keel \
  -models-config models.json -plugins-root plugins-a
# with-key
KEEL_SECRET_KEY=$(openssl rand -hex 32) keel-lite serve -project proj-b \
  -web-dir webdist/Keel -models-config models.json -plugins-root plugins-b
```

Result per case (from the script's JSON): `serviceKey=0`, `unavailable=1`,
`reference=1`, `leaksKeyName=false` (no-key); after switching,
`serviceKeyAfter=1`, `unavailable=0` (with-key).

## Screenshots

- `screens/uf-real-no-key-1440.png` — no secret storage: explanation + reference mode
- `screens/uf-real-no-key-390.png` — the same at 390
- `screens/uf-real-with-key-1440.png` — secret storage enabled: service-key paste field
- `screens/uf-real-with-key-390.png` — the same at 390
