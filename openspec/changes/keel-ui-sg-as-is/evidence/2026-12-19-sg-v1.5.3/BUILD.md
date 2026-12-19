# Builds for the sg-v1.5.3 evidence

Both sides use nsh 0.10.1 and the same `web/evidence/button-icon-matrix.harness.tsx`.
The checked-in shots are produced by `capture.mjs` from these packaged builds.

```sh
WORK=$(mktemp -d)

# before: origin/main base e8ce5957 (sg-v1.4.0, 3 fallbacks)
git worktree add --detach "$WORK/before" e8ce5957
git -C "$WORK/before" submodule update --init
(cd "$WORK/before" && scripts/package-web.sh "$WORK/before-app")
(cd "$WORK/before/web/kit" && nsh package --target web -o "$WORK/before-kit")
(cd "$WORK/before/web" && nsh package evidence/button-icon-matrix.harness.tsx \
  --target web --id com.fde2e.keel.iconmatrix --name IconMatrix -o "$WORK/before-icons")

# after: code head 9f98166c (sg-v1.5.3, zero fallbacks)
(cd web && scripts/package-web.sh "$WORK/after-app")
(cd web/kit && nsh package --target web -o "$WORK/after-kit")
(cd web && nsh package evidence/button-icon-matrix.harness.tsx \
  --target web --id com.fde2e.keel.iconmatrix --name IconMatrix -o "$WORK/after-icons")

BEFORE_APP="$WORK/before-app/Keel" BEFORE_KIT="$WORK/before-kit/KitGallery" \
BEFORE_ICONS="$WORK/before-icons/IconMatrix" AFTER_APP="$WORK/after-app/Keel" \
AFTER_KIT="$WORK/after-kit/KitGallery" AFTER_ICONS="$WORK/after-icons/IconMatrix" \
OUT="$WORK/evidence" node capture.mjs
```

The app entry chunk is byte-identical between the two builds; only the kit chunk
changes (`kit.29a952ca2f…` -> `kit.3bcb851d12…`). The after build from 9f98166c
was verified chunk-identical to the captured 67fe5bb8 build.
