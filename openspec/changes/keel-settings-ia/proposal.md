# Proposal: keel-settings-ia

## Why

Issues #145 and #161 are one UI line: the settings page stacks every component
in one scroll page, the provider list has no way to carry a reader's own mark,
and the #147 resizable three columns are not used by settings. The workflow
(`docs/workflow.md` §5.2) says the two issues merge, not split into three PRs,
so one change owns the information architecture, the resizable frame and the
provider mark together.

## What Changes

1. **Settings IA** — six groups (账号与安全 / 模型与 Provider / 技能与插件 /
   团队与权限 / 外观与动画 / 部署与诊断), one section per page. The settings
   home is the secondary navigation; `/settings/<section>` is each page's own
   address, and `/settings` is the home. Existing reads/writes and permissions
   are preserved.
2. **「能力」** moves out of the first level into 部署与诊断 as a read-only
   diagnostics page, gated by `model.read`. The decision and the page's purpose
   are documented in `docs/SETTINGS-IA.md`.
3. **Skills** splits into 已安装 / 可添加; the forms and sources live in the
   second level.
4. **Provider logo upload** — a raster image (PNG/JPEG/WebP/GIF ≤ 2 MB) uploads
   through the existing identity-image pipeline (`uploadIconBlob` +
   `StoredIcon`); the provider document stores only `logo: { fileId }`; the
   builtin vendor mark is the fallback.
5. **Three-column resize** — the #147 `ResizablePane` at ≥1280 (group rail ·
   section rail · content), keyboard/pointer/reset/persistence, a visible
   hover/high-contrast splitter (Owner v0.17 feedback), 768–1279 as group rail +
   content tabs, 390 as one column.
6. **Five states** — loading/empty/error/permission/success on every moved
   data-backed page; the page-level permission face names the missing key.

## Capabilities

### New Capabilities

- `settings-ia`: group/section table, routes and deep links, the capability
  page's placement, the responsive frame and the five-state contract.

### Modified Capabilities

None at the wire level. The provider document gains one optional `logo` field;
documents without it are unchanged (alpha zero-migration).

## Impact

- `web/src/screens/settings.tsx` and the new `settings-nav.ts`, `settings-frame.tsx`
- `web/src/data/route.ts`, `store.ts`, `provider-logo.ts`, fixture
- `web/src/ui/provider-logo.tsx`, `stored-icon.tsx`, kit `resizable.tsx`
- `web/locales/*`, `docs/SETTINGS-IA.md`, `docs/PROVIDER-LOGOS.md`
- `scripts/settings-ia-evidence.mjs` + `openspec/changes/keel-settings-ia/evidence/`
