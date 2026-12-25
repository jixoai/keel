# Tasks: keel-provider-file-import

> Scope: file import inside the existing 导入… step (issue #39, first item). Partner
> directory/live sync and other-application configuration import are the remaining issue
> items and stay out of this change.

## 1. Contract and seam

- [x] 1.1 Confirm NSH 0.8.1 provides the cross-platform chooser and drop payload
      (`Picker.pickFiles`, `onFileDrop`) and that `web/nsh.json` grants `picker`; record
      that the terminal platform has no system chooser and that native desktop drops
      carry only `file:` URIs (no bytes).
- [x] 1.2 Confirm the import semantics stay on `parseProviderImport` /
      `parseProviderAddImport`; reusing them is the requirement, not a second parser.

## 2. File intake

- [x] 2.1 Add `web/src/data/provider-import-file.ts`: one-file JSON filter, a 2 MiB cap
      enforced for every source (picker `tooLarge` and drop `read` files alike),
      UTF-8/BOM/UTF-16 decoding, empty/too-large/no-bytes reasons, and the picker
      failure copy (denied, host without a picker, other).
- [x] 2.2 Unit-test decoding, the guards (including a read-status file over the cap) and
      the error mapping (`src/data/provider-import-file.test.ts`).

## 3. Import step

- [x] 3.1 Add the 选择 JSON 文件… action on GUI hosts; a successful read replaces only
      the textarea text and automatically runs the existing parse/preview/duplicate
      pipeline.
- [x] 3.2 Accept a web file drop through the same intake; a native drop that carries only
      URIs shows a visible reason naming the file action, and the native hint never
      promises a drop it cannot read.
- [x] 3.3 Show file failures as a visible notice; treat a cancelled pick as a normal
      state (no error, no content change); keep the paste path usable.
- [x] 3.4 Terminal face: hide the file action, state that system file selection is
      unavailable, keep the textarea path.

## 4. Verification

- [x] 4.1 Add the file-flow tests: success and save, cancel, invalid JSON, duplicate id,
      denied picker, native URI-only drop, terminal face
      (`src/screens/settings-provider-add.test.tsx`).
- [x] 4.2 `nsh check` in `web/`.
- [x] 4.3 `nsh test src/data/provider-import-file.test.ts` and the provider-add file
      tests headless, with `--target tui` and with `--target web`.
- [x] 4.4 `openspec validate keel-provider-file-import --strict`.
