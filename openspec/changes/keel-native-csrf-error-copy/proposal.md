# Proposal: keel-native-csrf-error-copy

## Why

The Windows NSH native client now opens its AppKit-equivalent window, but the
first write (`POST /v1/sessions`) answers `403 csrf_failed`: the native shell's
document origin is the NSH bundle, not the loopback API, so `KeelHttp`'s fixed
`credentials: "same-origin"` drops the session and CSRF cookies. The server
then correctly refuses the double-submit header. The same transport also
serves media, attachments and event streams, so the omission affects more than
one write.

A second reported gap: an error toast on a native window cannot be copied, so
the reader had to OCR the server message.

## What Changes

- Add `requestCredentials(base)`: an absolute native base uses
  `credentials: "include"`; a browser page with a relative base keeps
  `same-origin`.
- Route every absolute API fetch through it: `KeelHttp` requests, board/session
  event streams, media, attachments and the identity invalidation stream.
- `Toast` gains a copy button for danger toasts (title + description), with an
  explicit "已复制错误" state; the toast stays readable.
- Tests pin both credentials modes and the danger-toast copy affordance.
- Document the native cookie requirement in `docs/WEBUI.md`/`docs/RELEASE.md`
  where the native launch is described.

## Impact

- `web/src/data/native-origin.ts`, `http.ts`, `media.ts`, `attachments.ts`,
  `identity-stream.ts`
- `web/src/ui/kit/components/toast.tsx` and its TUI harness/test
- No server route, schema or auth-policy change; the browser remains
  same-origin.
