# Builds and normalization for the sg-v1.5.3 evidence

Both sides use nsh 0.10.1 and the same `web/evidence/button-icon-matrix.harness.tsx`.
The checked-in report is produced in two steps: `capture.mjs` writes the raw
capture, then `normalize.mjs` turns it into `report.json`/`report.html` with the
changed-file coverage table and commit labels. `chunks.mjs` records the chunk
hashes.

```sh
WORK=$(mktemp -d)

# before: origin/main base e8ce5957 (sg-v1.4.0, 3 fallbacks)
git worktree add --detach "$WORK/before" e8ce5957
git -C "$WORK/before" submodule update --init
(cd "$WORK/before" && scripts/package-web.sh "$WORK/before-app")
(cd "$WORK/before/web/kit" && nsh package --target web -o "$WORK/before-kit")
(cd "$WORK/before/web" && nsh package evidence/button-icon-matrix.harness.tsx \
  --target web --id com.fde2e.keel.iconmatrix --name IconMatrix -o "$WORK/before-icons")

# after: explicit code head 9f98166c (sg-v1.5.3, zero fallbacks); do not use
# whatever happens to be checked out.
git worktree add --detach "$WORK/after" 9f98166c
git -C "$WORK/after" submodule update --init
(cd "$WORK/after" && scripts/package-web.sh "$WORK/after-app")
(cd "$WORK/after/web/kit" && nsh package --target web -o "$WORK/after-kit")
(cd "$WORK/after/web" && nsh package evidence/button-icon-matrix.harness.tsx \
  --target web --id com.fde2e.keel.iconmatrix --name IconMatrix -o "$WORK/after-icons")

# raw capture (env is required; capture.mjs has no build-path defaults).
# Its report.json/html contain absolute paths and the capture-row UNCOVERED and
# are normalize.mjs input only, not a deliverable report.
BEFORE_APP="$WORK/before-app/Keel" BEFORE_KIT="$WORK/before-kit/KitGallery" \
BEFORE_ICONS="$WORK/before-icons/IconMatrix" AFTER_APP="$WORK/after-app/Keel" \
AFTER_KIT="$WORK/after-kit/KitGallery" AFTER_ICONS="$WORK/after-icons/IconMatrix" \
OUT="$WORK/raw" node capture.mjs

# chunk hashes + report normalization (run in this evidence directory)
BEFORE_APP="$WORK/before-app/Keel" AFTER_APP="$WORK/after-app/Keel" \
BEFORE_KIT="$WORK/before-kit/KitGallery" AFTER_KIT="$WORK/after-kit/KitGallery" \
BEFORE_ICONS="$WORK/before-icons/IconMatrix" AFTER_ICONS="$WORK/after-icons/IconMatrix" \
node chunks.mjs > "$WORK/chunks.json"

mkdir -p shots && cp -R "$WORK/raw/before" "$WORK/raw/after" shots/
node normalize.mjs --raw "$WORK/raw/report.json" \
  --changed-files changed-files.json --chunks "$WORK/chunks.json" --out . \
  --base-commit e8ce5957 --head-commit 9f98166c \
  --captured-build-commit 67fe5bb8 \
  --evidence-commit PENDING_BACKFILL --pr-head PENDING_BACKFILL

sha256sum -c report.sha256
```

`changed-files.json` is the reviewed changed-file coverage list (path, status,
exemption, screens, proof). Update it whenever the PR diff changes; evidence
outputs are excluded per `visual-audit.md`.

## Commit labels (backfill)

Commit the evidence, then backfill the labels to that evidence commit and amend
the report in one follow-up commit:

```sh
E=$(git rev-parse HEAD)
node normalize.mjs --raw "$WORK/raw/report.json" \
  --changed-files changed-files.json --chunks "$WORK/chunks.json" --out . \
  --base-commit e8ce5957 --head-commit 9f98166c \
  --captured-build-commit 67fe5bb8 \
  --evidence-commit "$E" --pr-head "$E"
sha256sum -c report.sha256
git add report.json report.html report.sha256
git commit -m "docs(evidence): backfill sg-v1.5.3 evidence labels"
```

`--evidence-commit` and `--pr-head` are both the evidence commit that contains
the shots and raw inputs; the label-backfill commit on top is the current PR head
and cannot name itself inside the file it commits. The after worktree is pinned
to `9f98166c`, so the build does not depend on the caller's checkout.
