# Tasks: keel-native-csrf-error-copy

## 1. Native credentials

- [x] 1.1 Add `requestCredentials(base)` in `web/src/data/native-origin.ts`:
      absolute native base → `include`; relative browser base → `same-origin`.
- [x] 1.2 Use it in `KeelHttp.request`, capability probe, bootstrap, board
      events, session event stream, media, attachments and identity stream.
- [x] 1.3 `http.credentials.test.ts`: absolute base sends `include`; relative
      base stays `same-origin`.

## 2. Error copy

- [x] 2.1 `Toast` danger tone renders a copy button for title + description;
      label becomes `已复制错误` only after `Clipboard.writeText` resolves.
- [x] 2.2 Overlay TUI harness/test covers the danger toast and copy entry.

## 3. Verification

- [x] 3.1 `nsh check` and the targeted TUI/data tests are green.
      Evidence: `nsh check` exit 0; `http.credentials.test.ts` 2/2;
      `overlay.test.tsx` 9/9 (including the danger-toast copy case).
- [ ] 3.2 Package a macOS native app from this branch and complete
      login → new session → send a message with the Magpie free model.
- [ ] 3.3 Package a Windows native archive and hand it to the Owner for the
      same CSRF flow.
- [ ] 3.4 Record the command, screenshots/toast evidence and SHA.
