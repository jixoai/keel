# Proposal: keel-ui-native-contrast

## Why

The macOS/Windows native client renders the dark login gate with a mid-grey
card (`#717171`) and header (`#999`) and muted text (`#b5b5b5`): roughly 1.6:1
contrast, effectively unreadable. The web build of the same bundle is correct
(card `#2d2d2d`, body `#161616`). The difference is the native renderer's
`backdropFilter`: it samples the window's light material instead of the app
background, so every glass surface (card, header, sidebar, dialogs) is washed
toward light grey while the ink stays dark-theme.

This has been reported repeatedly as "白字灰底看不清". It is a rendering
contract bug, not a palette preference.

## What Changes

- Add one platform gate to the glass finish: `backdropFilter` is applied only
  on the web (`platform.os === "web"`). Native surfaces keep their existing
  translucent fill and rim/shadow, so they composite over the app background
  (`#161616`) and land on the intended dark values.
- Route every direct `GLASS_BLUR` / `GLASS_BLUR_CONTROL` / dialog backdrop use
  through the gate; no component keeps its own blur.
- Keep the web appearance unchanged; light appearance remains locked.
- Add a native regression test: the login gate's card/header must not carry a
  `backdropFilter` on a native target, and the captured window must be readable
  (before/after screenshots in the evidence).

## Impact

- Affected specs: `app-shell` (appearance/readability requirement).
- Affected code: `web/src/ui/kit/components/styles.tsx`, direct glass call
  sites (`system-bar`, `settings-shell`, `sidebar`, `workspace-shell`,
  `books/shell`, dialog backdrops) and one new test under `web/src/screens/`.
- No server, wire, storage or dependency change.
