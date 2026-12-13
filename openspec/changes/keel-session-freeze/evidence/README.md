# keel-session-freeze — evidence (issue #243)

Date: 2026-12-13. Change: `keel-session-freeze`.

## What is here

| File | What it proves |
|---|---|
| `evidence-before.json` | the pre-change build (`4362a68c`) driven through the same script: no lock, composer still present |
| `evidence-after.json` | this change's packaged web build: frozen read-only surface, wire statuses, lower-authority 403, unfreeze recovery |
| `screens/*.png` | real screenshots at 1280×900 and 390×844, dark and light |
| `index.html` | the HTML report generated from the JSON (screens + DOM/wire assertions) |

## How it was produced

```bash
# before (pristine base commit, packaged)
git worktree add /tmp/keel-before 4362a68c --detach
(cd /tmp/keel-before && bash scripts/package-web.sh /tmp/keel-before-out)

# after (this branch, packaged)
bash scripts/package-web.sh

PLAYWRIGHT_CORE=<playwright-core>/index.mjs \
  node web/scripts/session-freeze-evidence.mjs \
    --dist <packaged web root>/Keel --label <before|after> --port <13698|13699>
```

The script serves the packaged client plus a stub Harness API on the same
origin, then drives the real page with playwright-core. It records:

- **wire**: the page's own same-origin requests — send while frozen →
  `409 session_frozen`; lower-authority unfreeze → `403
  freeze_authority_insufficient`; same-scope unfreeze → `200`; re-freeze →
  `200` with `frozen: true`;
- **frozen**: composer absent, lock banner present with actor + reason,
  transcript scrollable;
- **denied**: the permission face string `无权限读取会话` absent **and** the
  `session-frozen-banner` testID present (a screenshot alone cannot catch the
  two faces being swapped);
- **unfreeze-denied**: inline 403 keeps the readable transcript;
- **unfrozen**: same-scope unfreeze returns the composer without a reload.

Both runs end with the evidence server closed; `nc -z 127.0.0.1 <port>` fails
after the run.

## Findings

The before build has `composerGone=false`, no `session-frozen-banner` and no
`unfreeze` affordance: the frozen state simply did not exist in the client.
The after build shows all of them, and the wire statuses are exactly the ones
the spec names.
