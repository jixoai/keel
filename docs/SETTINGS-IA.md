# Settings information architecture

> Issues #145 and #161 (one UI line). Source of truth for the table:
> `web/src/screens/settings-nav.ts`; the frame: `web/src/screens/settings-frame.tsx`.
> Routes: `web/src/data/route.ts`.

## 1. Groups → sections

The settings home is the secondary navigation: six groups, each opening its
first section. Nothing is stacked in one scroll page; every section has one job
and the writes stay in the section's own dialogs.

| Group | Sections (in rail order) | Permission key (page-level) |
|---|---|---|
| 账号与安全 | 当前账号 · 密钥 | `secret.read.metadata` on 密钥 |
| 模型与 Provider | 模型接入 | `model.read` |
| 技能与插件 | 技能（已安装 / 可添加）· 插件 | `skill.read` · `plugin.read` |
| 团队与权限 | 团队管理（身份/记录/员工/团队入口；分组行即目的地，不重复子项） | — |
| 外观与动画 | 外观 · 通用 · 快捷键 | — |
| 部署与诊断 | 存储 · 检查点 · 设备 · 能力 · 关于 | `device.read` · `session.read` on 检查点 · `model.read` on 能力 |

「能力」 is not a first-level destination. It is the read-only deployment
diagnostics page under 部署与诊断: it answers a deployment operator's question
(which LLM/image/video/decision/realtime capability exists, and the environment
variable NAMES to set), not a daily setting. It is gated by `model.read`, the
same key the models read uses; it never exposes URLs, keys or raw runtime
errors.

## 2. Routes and deep links

| Path | Page |
|---|---|
| `/settings` | settings home (the six group cards) |
| `/settings/<section>` | one section (`about`, `models`, `skills`, `plugins`, `storage`, `checkpoints`, `devices`, `capabilities`, `secrets`, `account`, `team`, `appearance`, `general`, `shortcuts`) |

`resolveRoute` parses the section segment; `routePath` writes it back, so a
deep link and the browser back button land on the page they name. Unknown
segments render the home, never a guessed section. The workspace's settings
entry lands on the last section the reader opened (`store.settingsLandingSection`,
default 模型接入), preserving the pre-#145 behavior; the URL alone can still say
"the home".

## 3. Layout and navigation (S2-B, #528)

| Viewport | Layout |
|---|---|
| ≥1024 | global primary sidebar · NativeShell `secondaryNav` groups · breadcrumb + content tabs + max-w-4xl content |
| 768–1023 | same secondary column + content tabs; compact icon back action and no redundant group crumb (the group is selected in the column) |
| <768 (390) | one content column: home cards, or a section page with a back path; no `secondaryNav` |

The old #147 `ResizablePane` group rail / section rail / glass content card are
deleted. `settings-nav.ts` stays the one table; the shell column only reflects
it. Multi-section groups keep the content tab strip (existing Keel tabs until
S3); one-section groups show no single-pill row. Deep links, permission faces,
the module-scoped section selection and the device memory
(`zcode-settings-last-section`) are unchanged.

## 4. Provider custom logo

`模型接入` → a provider card → `配置` → `Logo`.

- The picker accepts PNG/JPEG/WebP/GIF up to 2 MB (`Picker.pickFiles`).
- The bytes go through the existing identity-image pipeline
  (`uploadIconBlob` → `StoredIcon`), the same one a project logo and a Bot
  avatar use; the document persists only `logo: { fileId }`.
- The preview is `StoredIcon` reading that same reference. A load failure
  falls back to the builtin vendor mark; an absent/malformed `logo` also uses
  the builtin mark (never a broken tile).
- The terminal host draws no image and says file selection is unavailable; the
  provider list keeps the vendor/lucide mark.
- The server validates the reference on `PUT /v1/settings/models`: the blob
  must be this tenant's complete raster upload (PNG/JPEG/WebP/GIF), using the
  same `BlobMetaOf` + `identityRasterMime` check as a project logo / Bot
  avatar. A foreign, incomplete, unknown or SVG `fileId` is a 400 field issue
  and nothing is written or applied.
- No schema migration: `logo` is an optional provider-document field that the
  existing tenant overlay preserves; v1 documents that never carry it are
  unchanged.

## 5. Five states

Every moved page draws:

- **loading** — the page-level permission probe (`SettingsSectionGate`) or the
  section's own skeleton/spinner;
- **empty** — the section's own empty face with the next action;
- **error** — the section's readable error with retry (server text, never a
  raw transport dump);
- **permission** — `SettingsSectionGate` names the missing key
  (`permissionHint`), and the section body is not mounted;
- **success** — the section.

The permission face is a gate, not a backdrop: while the answer is pending or
the section's key from `settings-nav.ts` is not held, `SettingsScreen` sends no
read for that section at all. A page that draws the face and a page that
requested into the void are the same picture from the reader's side, so the
fetch precondition is asserted directly (`settings-page-gate.test.tsx`) rather
than inferred from the face.

## 6. A page's state belongs to the principal

A page that remembers "its reads are already requested" keys that memory on the
principal, not on a module flag: 团队与权限's guard is keyed on
`botAccess.sessionGeneration` (bumped by every session teardown), the permission
answer and the held Bot/Team doors. The teardown also unloads the permission
answer before the chapter clearers run, so a page still mounted when the
generation bumps requests nothing with the ending account's keys; the next
sign-in — a same-account re-sign-in with the same doors included — re-reads
instead of drawing the previous account's cleared rows as a false empty. A
same-session whoami that adds a door reads that door's index, and the error face
shows only this page's own read outcomes, recorded under the guard key that
produced them: an error another surface wrote to the shared Bot/Team store, and
a previous principal's failure (even when the successor's ensure is a no-op that
writes nothing), are not this page's failure. Regression:
`settings-team-switch.test.tsx` (unmounted switch, mounted switch, stale failure
across principals, grant change, shared-store error, retry re-read).

Evidence: `openspec/changes/keel-settings-ia/evidence/report.html` (1280/390 ×
dark/light, script-generated).
