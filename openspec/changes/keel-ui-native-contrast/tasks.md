# Tasks: keel-ui-native-contrast

## 1. Platform-aware glass finish

- [x] 1.1 Add `glassBlur()` to the kit styles: on `platform.os === "web"` it
      returns the requested blur; on native it returns `undefined`. Export it
      as the only way components ask for a backdrop blur.
- [x] 1.2 Switch every glass helper (`glassPanel`, `glassCard`, `glassPopover`,
      `glassControl`, `glassField`, `glassPrimary`) and direct call site
      (`system-bar`, `settings-shell`, `sidebar`, `workspace-shell`,
      `books/shell`, dialog/alert-dialog backdrops) to `glassBlur()`.
- [x] 1.3 Keep the web visual result byte-for-byte equivalent: `glassBlur()`
      returns the same `GLASS_BLUR` / `GLASS_BLUR_CONTROL` strings there.

## 2. Verification

- [x] 2.1 Add a headless regression test under `web/src/screens/` that opens a
      probe harness with `platform: "macos"` and `"web"` and asserts the kit
      asks for no blur on native and the configured blur on web.
- [x] 2.2 Capture before/after screenshots of the packaged macOS app and
      measure the card/text contrast; record both in the change evidence.
- [ ] 2.3 Run `nsh check` (passed), the login TUI tests and the web target;
      independent review P0/P1 = 0.
