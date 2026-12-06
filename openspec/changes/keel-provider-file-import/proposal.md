# Proposal: keel-provider-file-import

## Why

Issue #39 tracks the import follow-ups left by the Add Provider core (#25). The first is
file import: the 导入… step only accepts pasted JSON, and its own footer says file import
is future work. A reader who already has a provider JSON — a backup, a colleague's
export, a gateway's sample — must open the file elsewhere, copy its text and paste it
back into the sheet.

NSH 0.8.1 already provides the cross-platform picker (`Picker.pickFiles`: the desktop open
dialog, the mobile document picker, a file input on the web) and `onFileDrop`;
`web/nsh.json` already grants `picker`. Reusing those keeps one information architecture
on native, web and mobile without a web-only implementation. A terminal has no system
picker, so it must keep the paste path and say so.

## What Changes

- The 导入… step gains **选择 JSON 文件…** on GUI hosts. The file is read through
  `Picker.pickFiles` (one file, a JSON filter, a 2 MiB read cap) — never by reading a path
  and never through a UI-level `<input type="file">`.
- A successful read only replaces the textarea's text, then runs the existing
  `parseProviderAddImport` pipeline: preview, duplicate-id validation against the live
  document, current-draft replacement and the one-save append all stay one code path.
- A web file drop (the host hands over the file bytes) feeds the same intake. NSH 0.8.1
  gives native desktop drops only `file:` URIs and no bytes: the native hint does not
  promise a drop, and if such a drop arrives the step shows a visible reason naming the
  file action instead of ignoring it.
- Outcomes are visible: too large (picker or drop, including a host-marked `read` file over
  the cap), empty, invalid JSON (the existing import-errors notice), a picker without
  permission and a host without one. Cancelling the picker is a normal state: no error,
  nothing changes, the paste path remains usable. A native picker that cannot read the
  chosen file reports no file (NSH omits it), so that case is treated as a cancel.
- The terminal face keeps the textarea and states that system file selection is
  unavailable; it never renders a file action.
- Tests: pure intake tests (UTF-8/BOM/UTF-16, empty, too large on both picker and drop
  intake, denial mapping) and the Add Provider file flow (success, cancel, parse failure,
  duplicate id, denied picker, native URI-only drop, terminal face). `nsh check` stays
  clean.
- No server change. Importing another application's configuration and the
  partner/third-party directory remain issue #39 follow-ups, not this change. This
  change closes the file-import half of `keel-provider-add-ux` task 8.2 (that task is
  split and its spec wording updated in the same commit).

## Impact

- Frontend only: `web/src/data/provider-import-file.ts` (new intake), the import step in
  `web/src/screens/settings.tsx`, and tests. `web/nsh.json` is unchanged: `picker` is
  already granted.
- The parsed document shape and every wire endpoint are unchanged; the existing
  `parseProviderImport` remains the only provider-config parser.
