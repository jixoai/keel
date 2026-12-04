# Proposal: keel-provider-add-ux

## Why

Adding a model provider is the first configuration a reader faces, and today it
is the hardest screen in the product. `web/src/screens/settings.tsx` opens the
same long `ProviderConfigDialog` for add and edit: provider id, name, protocol,
endpoint, credential reference, model list and the advanced document all sit in
one form. There is no first step that says "pick a service"; no preset, search,
region/endpoint variant or key link; no separate probe/select-models step; no
duplicate endpoint check; no copy / add-another; and no designed empty, error,
denied or success state beyond a toast. A reader who does not already know a
provider's protocol, endpoint and model ids cannot get started.

Magpie solves the same problem with an **Add provider** sheet (commit
`a436878`, MIT): a searchable preset grid, a custom-provider entry beside it,
an import entry, region/endpoint choices, a keys link, a credential step, a
live model probe and a model picker. This change reproduces that **flow** on
Keel's shadcn-nsh kit and theme tokens. It does not copy Magpie's HTML, CSS or
JavaScript.

## What Changes

### 1. A dedicated Add Provider surface

The provider list keeps its cards and opens a separate Add Provider dialog (the
kit's fixed header / scrollable body / fixed footer frame) from the list header
and the empty state. The first screen is a searchable grid of presets grouped
by kind (服务商 / 第三方中转 / 本机), each tile carrying a monochrome icon, the
name, a one-line description and an "已添加" marker when that provider already
exists. The sheet tools are **自定义 Provider** and **导入…**. Selecting a preset
that is already added opens its configuration instead of adding a duplicate.

### 2. A bundled preset catalog with regions

`web/src/data/provider-presets.ts` defines the catalog: id, name, kind, icon,
one-line note, website, keys URL, recommended model ids and one or more regions
(`id`, `name`, `apiType`, `baseUrl`, optional `keysUrl`/`website`/`note`). The
first region is the default. Local presets (Ollama, LM Studio) declare
`noKey: true` and use the document's `access.type: "none"`. The catalog is
bundled data, not a network feed: partner/sponsor sync and the paid listing
schema are deferred work, and the UI never claims a live or sponsored listing.

### 3. Preset and custom step flows

- **Preset**: choose service → choose region/endpoint (editable base URL,
  protocol from the preset) → provider id/name and credential (write-only
  service key or `env:`/`secret:` reference, keys link, secret-store
  availability) → connection test → choose models from the live line-up →
  save → success.
- **Custom**: the same flow without a preset; protocol and a blank endpoint are
  chosen in the first step, and a seed model id is required before the first
  connection test.
- **Import**: the first slice accepts pasted provider JSON (one object, an
  array, or a document with `providers`) and appends validated rows in one
  save. File import and importing another app's configuration are follow-up
  tasks.

### 4. Probe with the existing contract, no server change

`POST /v1/providers/{id}/test` only probes a provider that is already saved and
complete, and `modelIds` non-empty is part of complete. The flow therefore
saves the provider as a **draft** (endpoint, credential, and the preset's
recommended model or a seed model the reader typed) before probing. The model
step replaces the seed with the reader's choices and saves the final document.
Leaving the flow removes the draft provider and any secret this flow wrote;
entering the success step keeps both. The UI explains the temporary save. No
server contract is changed. A zero-write inline probe endpoint remains an
optional follow-up if the Owner wants it.

### 5. Validation, copy and add-another

Provider id is validated in place (format and uniqueness, ignoring the current
draft). Endpoint collisions are detected by normalized URL and naming the
provider that already uses it; the reader must explicitly acknowledge an
intentional collision (copy does so by default). Editing an existing provider's
copy is offered from the card; the copy keeps endpoint/protocol/reference and
never copies a key value. The success step offers **完成**, **再添加一个** and
**查看配置**.

### 6. Five states and accessibility

The add surface renders loading (settings/presets not ready), empty (search no
match; no probe models), error (probe or save failure with retry), denied
(settings write/read refused, with the reason and a retry) and success (saved
summary). Every input has a label, every action has an accessible name, the
dialog keeps Escape/backdrop closing, the search field is focused on open, and
the preset grid and model list are keyboard reachable through the kit's native
buttons/checkboxes. Credentials are never echoed: a pasted key is cleared after
the write and only a masked preview remains.

## Capabilities

### New Capabilities

- `provider-add-flow`: the dedicated add surface, preset/custom/import paths,
  region/endpoint and credential steps, draft probe, model selection, duplicate
  validation, copy/add-another, five states and accessibility.
- `provider-preset-catalog`: the bundled preset schema, grouped/searchable
  catalog, region resolution and the explicit boundary to future partner sync.

### Modified Capabilities

None. The stored model document, `POST /v1/providers/{id}/test`,
`PUT /v1/settings/providers/{id}/credential` and all wire payloads stay as they
are.

## Impact

- `openspec/changes/keel-provider-add-ux/**` (this change).
- new `web/src/data/provider-presets.ts` (catalog and pure validation/search
  helpers) + `provider-presets.test.ts`.
- new `web/src/screens/provider-add.tsx` (Add Provider dialog and its state) if
  the component cannot stay inside `settings.tsx` without duplicating private
  helpers; `web/src/screens/settings.tsx` wires it to the existing document
  save/probe/credential paths and adds the card's 复制 action.
- `web/src/screens/settings-models.test.tsx` (or a new add-flow harness/test)
  for the sheet, search, region switch, probe failure/success, duplicate id and
  endpoint, copy and success.
- `web/scripts/provider-add-evidence.mjs` + change `evidence/` (web screenshots
  at 1440/390 and, if feasible, the macOS native package).

## Reference and attribution

Magpie commit `a436878` (MIT, https://github.com/yetone/magpie): the add sheet
(`internal/gui/assets/app.js:7184`), preset schema
(`internal/provider/presets.go`, `site/partners.js`) and model sheet
(`internal/gui/assets/modelsheet.js`) were read as behaviour references. No
Magpie HTML/CSS/JS is copied; Keel uses its own kit components and theme tokens.
