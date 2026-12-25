# Tasks: keel-provider-add-ux

> Scope of this change: the Add Provider sheet + bundled preset catalog +
> preset/custom paths + duplicate/copy/success states. Partner sync, file
> import and other-app import stay as explicit follow-ups (section 8).

## 1. Audit and contract

- [x] 1.1 Audit the existing provider card/editor and record why the add flow
      is a separate surface (no preset/region/search/probe step; one long form).
      Evidence: proposal.md §Why; issue #25 audit comment.
- [x] 1.2 Confirm the probe contract cannot run before a saved complete
      provider exists; choose the draft-save flow and document it, without
      changing the server. Evidence: proposal.md §4; `ProbeProvider` checks
      `view.Executable`; `providerIssues` marks zero models incomplete.

## 2. Preset catalog

- [x] 2.1 Add `web/src/data/provider-presets.ts`: typed preset/region schema,
      bundled vendor/relay/local entries, icon/name/note/keysUrl/website,
      recommended models, `noKey` local entries; first region is the default.
- [x] 2.2 Add pure helpers: preset lookup, section grouping, query matching
      (name/id/note/host/model), region resolution, normalized endpoint
      collision, unique provider id, and pasted-import parsing/validation.
- [x] 2.3 Unit tests for search, region switch, endpoint normalization,
      duplicate id/address, import parsing and local/no-key entries.
      Evidence: `nsh test --target tui src/data/provider-presets.test.ts`
      (8/8 passed).

## 3. Add Provider surface

- [x] 3.1 Add the dedicated Add Provider dialog with the kit's fixed
      header/body/footer frame: title, step description, back/next/cancel
      actions, Escape/backdrop close.
- [x] 3.2 Build the browse step: search field (focused on open), grouped
      preset grid (icon/name/one-line note/已添加 marker), 自定义 Provider and
      导入… entries, loading/empty/error/denied states.
- [x] 3.3 Wire the list header and the empty state to open the sheet; selecting
      an already-added preset opens its existing configuration.
- [x] 3.4 Add the card's 复制 action: open the sheet in copy mode with a unique
      id, copied name/endpoint/protocol/reference, no key value, intentional
      endpoint collision acknowledged.

## 4. Preset/custom step flow

- [x] 4.1 Step endpoint: region/endpoint choices, editable base URL, preset
      protocol, URL validation, keys/website links, duplicate endpoint check
      with explicit acknowledgement.
- [x] 4.2 Step credential: provider id (format + duplicate validation), display
      name, credential mode (service key / `env:` / `secret:`), secret-store
      availability, keysUrl link, one-shot key field, masked preview, never
      echo a value; local/no-key declaration.
- [x] 4.3 Step probe: save the draft provider (seed model required for custom),
      call the existing probe, render running/ready/failed states with latency,
      count and reason; retry and manual-model fallbacks.
- [x] 4.4 Step models: searchable checklist of the live line-up, 全选/清空,
      preset recommendations preselected, manual model ids, empty state; require
      at least one model before finishing.
- [x] 4.5 Final save: replace the draft provider, keep an existing valid default
      selection, show the saved revision/summary; success step with 完成 /
      再添加一个 / 查看配置.
- [x] 4.6 Cancel/back cleanup: leave the flow before success removes the draft
      provider and the secret this flow created; explain the temporary save.

## 5. Import (first slice)

- [x] 5.1 Import step: paste one provider object, an array, or a document with
      `providers`; validate ids/format/duplicates/access; preview the rows.
- [x] 5.2 Save imported rows in one document write and show a success summary.
      File import and other-app import are follow-up tasks (section 8).

## 6. States, accessibility, safety

- [x] 6.1 Five states for the add flow: loading, empty, error (retry), denied
      (reason + retry), success.
- [x] 6.2 Keyboard/AT: labeled inputs and actions, focus on search, native
      press/checkbox semantics, no horizontal overflow at 390 px.
- [x] 6.3 Credential hygiene: no literal key in signals after save, no echo in
      previews/tests/logs; tests assert the typed key never appears.

## 7. Validation and evidence

- [x] 7.1 `cd web && nsh check`.
      Evidence: exit 0 (2026-12-04, this worktree).
- [x] 7.2 `nsh test --target tui` for the provider add flow, model settings,
      credential reference helpers and pure catalog tests.
      Evidence (head with the independent-review fixes):
      `settings-provider-add.test.tsx` 20/20; `settings-credential.test.ts`
      2/2; `settings-models.test.tsx` 18/18; `provider-presets.test.ts` 9/9.
      Full suite: 646/655 before the review fixes; the 9 failures are in
      untouched i18n/share/open-intelligent/plugin-slot tests (not provider-add
      or model settings).
- [x] 7.3 `openspec validate keel-provider-add-ux --strict`.
      Evidence: `Change 'keel-provider-add-ux' is valid` (re-run on the
      independent-review head).
- [ ] 7.4 Web screenshots before/after at 1440 and 390: provider list, add
      sheet, search, region switch, credential, probe success, selected models,
      success. Scripted report under
      `openspec/changes/keel-provider-add-ux/evidence/`.
      Status: the script produced 20 files on the fixture transport, but that
      is not acceptance evidence yet: the "before" list shot was captured from
      the changed code (it already shows the new 复制 action), the 390 browse
      pair contains one duplicate state, and no real provider was used. These
      are evidence-scope items for the Owner; they are not claimed complete
      here. Probe failure, duplicate id/address, no-secret and denied faces are
      covered by the TUI gate.
- [ ] 7.5 Native: package the macOS app if the toolchain is available and
      capture the same flow; otherwise record the blocker and keep the web
      evidence.
      Status: not captured in this worktree. The native app needs a live
      tenant/server and an interactive launch; the same TSX is exercised by the
      TUI gate, and the web evidence covers the visual layout at 1440/390. This
      remains the one acceptance item to close with an Owner-provided
      tenant/server (or a scripted native host harness).

## 8. Follow-ups (not this change)

- [ ] 8.1 Partner/sponsor catalog sync with an owned data source and the paid
      listing boundary.
- [x] 8.2 File import: delivered by the `keel-provider-file-import` change
      (picked provider JSON file; web drop; terminal keeps the paste path).
- [ ] 8.2a Importing providers from other applications' config files.
- [ ] 8.3 Optional zero-write inline probe endpoint (endpoint + credential in
      one request) to remove the temporary draft save.
- [ ] 8.4 Provider icon assets/brand marks, if the Owner wants more than the
      monochrome icon vocabulary.

## 9. Independent review fixes (head `b2df4c6f`)

- [x] 9.1 Cleanup ordering: the draft row is deleted and saved first; only then
      are this flow's secrets deleted. A failed draft delete (409/transport/
      unreadable document) keeps every secret and exposes a list-level
      「重试清理」 entry instead of leaving "card in, key gone".
- [x] 9.2 Created-secret tracking: an array tracks every secret this flow
      created (not one slot), final save compares exact `secret:<name>`
      references from the saved document, and a key write first awaits a
      secrets-list read that completed before it (created vs overwritten is
      reliable, not the fire-and-forget list).
- [x] 9.3 In-flight key write: cancel/close/backdrop/Escape are disabled while
      the write is in flight; a write that still settles after its flow closed
      is treated as stale and its newly created secret is removed.
- [x] 9.4 The flow's own probe draft is excluded from the preset grid's
      「已添加」 marker and from the open-existing-configuration branch; picking
      the same preset starts a new flow and the old draft is cleaned on cancel.
- [x] 9.5 `access.type: "none"` reaches `providerStatusOf`/the card footer and
      the provider editor (no-key checkbox, save path), so local Ollama/
      LM Studio providers show 已配置/无需密钥 and can be re-saved.
- [x] 9.6 P2: reference fields accept only document-legal env/secret names
      (pasted values are rejected and masked in summaries/cards), pasted-import
      duplicate checks exclude this flow's draft, base URLs require http(s) and
      are trimmed into the saved row, and probe/save/import reserve their busy
      state synchronously (no double-click window).
- [x] 9.7 Tests: cleanup success/failure/retry with secret-list assertions,
      changed-id multi-secret cancellation, overwrite protection, in-flight
      cancel, same-preset draft click, no-key status + editor save, reference
      grammar/masking, draft-excluded import, and import base-URL/trim rules.
- [x] 9.8 Stale-cleanup guard: a pending cleanup records the draft row's
      canonical fingerprint and the document revision at close. Retry deletes
      only an unchanged draft; a draft the reader saved or edited into a formal
      Provider cancels the cleanup without deleting the row or its secret.
      Test: cleanup failure → configure/save the leftover card → retry →
      provider and `secret:provider_openai` both still exist; the normal retry
      still removes an untouched draft and its secret.
