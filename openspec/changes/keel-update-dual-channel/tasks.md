# Tasks: keel-update-dual-channel

> Owner 2027-01-01：「应用升级 应该支持 双 channel：stable channel 和 alpha channel」。
> Base: `origin/main` @ `718dc3771`.

## 1. OpenSpec

- [ ] 1.1 Create `openspec/changes/keel-update-dual-channel/` (proposal,
      tasks, `app-updater` delta).
- [ ] 1.2 `pnpm exec openspec validate keel-update-dual-channel --strict` passes.

## 2. Visible channel control (update card)

- [ ] 2.1 `web/src/weights/settings/update-panel.tsx`: show the active channel
      and a Stable/Alpha control in the card body (outside the advanced
      `Collapsible`), gated by `update.manage`; read-only accounts see the
      active channel without a switch.
- [ ] 2.2 Switching the channel persists `channel` and re-checks immediately
      through the existing `save-settings` machine event / port.
- [ ] 2.3 Keep the advanced disclosure (`settings-update-advanced`, bare
      `Collapsible`) for mirror/manifest with one source of truth for the
      channel draft; no duplicate channel field.
- [ ] 2.4 Locales: add the visible-channel copy keys in both `zh-CN.json` and
      `en.json`; no new hardcoded Chinese/English product strings (i18n-lint).

## 3. Native adapter, fixture and data model

- [ ] 3.1 `web/src/data/update-nsh.ts`: `checkForUpdate` accepts `channel`;
      `baseStatus(current, channel)` no longer hardcodes stable; `prerelease`
      derived from the returned version; `nshCheckForUpdate(channel)` /
      `nshUpdateStatus(channel)` forward it.
- [ ] 3.2 `web/src/data/update-card.ts`: native path forwards the selected
      channel on load/check/save instead of swallowing channel changes.
- [ ] 3.3 `web/src/data/fixture.ts`: channel-aware `fixtureUpdateStatus(channel)`
      and `saveUpdateSettings(settings)` accepting `channel` so the demo answers
      the selected lane.
- [ ] 3.4 `web/src/data/update.ts`: keep `updateChannelDraft` / parse shape; the
      native path records the persisted channel in `setUpdateStatus`.

## 4. Tests

- [ ] 4.1 `web/src/data/update.test.ts`: channel parse/save/draft assertions
      stay green; cover the fixture channel behavior if added there.
- [ ] 4.2 TUI test: the channel control is visible without expanding the
      advanced disclosure; switching persists + rechecks; read-only shows the
      active channel without a switch; the 4 bare `Collapsible` assertions in
      `settings-ia.tui.test.tsx` still hold.
- [ ] 4.3 Negative control: the old collapsed-only placement (or wrong channel
      wiring) fails the new assertion.

## 5. Evidence and gates

- [ ] 5.1 `cd web && nsh check` (clean); `cd web && nsh test src/data/update.test.ts`
      and the settings TUI tests pass; `node scripts/i18n-lint.mjs --web web`
      no new findings; `check-test-practice.mjs --root .` clean;
      `web-tests-shards --check` up to date (if test files added).
- [ ] 5.2 Packaged web build (`nsh package --target web`) + Playwright
      screenshots (1280/390 × dark/light) of Settings › 关于 › 更新 showing the
      visible channel control, alpha selected state with prerelease badge, and
      the read-only account face; before/after committed under
      `openspec/changes/keel-update-dual-channel/evidence/` with a README.
- [ ] 5.3 `pnpm exec openspec validate keel-update-dual-channel --strict` valid;
      `git diff --check` clean; `node site/scripts/check-citations.mjs` OK if
      any cited doc lines moved.
