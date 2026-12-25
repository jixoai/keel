# Design: keel-ui-form-contracts

## 1. Dialog frame

The card becomes a flex column with three regions:

```
Dialog (native modal)
└── card View (flexDirection: column, bounded height)
    ├── header View (flexShrink: 0): title, description, close
    ├── body View (flex: 1, minHeight: 0, flexDirection: row)
    │   ├── nav View (optional, flexShrink: 0): left navigation
    │   └── Scroll (flex: 1, minHeight: 0): the only scrolling region
    └── footer View (flexShrink: 0): action row
```

- Existing call sites keep passing `children`; it becomes the scrollable body,
  so no call-site rewrite is required for the common case.
- `maxHeight` (and the window cap) bounds the card when supplied. A dialog
  without `maxHeight` is content-sized and does not scroll; any long dialog the
  audit finds gets an explicit `maxHeight` or `fill`.
- `fill` keeps the body growing to the card; the body Scroll still owns
  scrolling.
- `nav` is a new optional prop (`nav?: JSX.Element`, `navWidth?: number`,
  default 200). When present, only the right body Scroll scrolls. The nav is
  flat, not wrapped in a Scroll.
- Safe-area bottom padding moves to the footer/card edge so the last action
  stays above the home indicator without scrolling away.
- The outer centering wrapper stays transparent and `box-none`; it no longer
  owns a Scroll.

## 2. Credential input

### State

```ts
type CredentialMode = "service-key" | "reference";
type ReferenceKind = "env" | "secret";
```

- New provider: default `service-key` when secret storage is available;
  otherwise `reference`.
- Existing provider: derive from the stored credential:
  - `secret:provider_<id>` with a known preview → `service-key`;
  - any other `secret:NAME` / `env:NAME` / `${NAME}` → `reference`, with the
    matching kind and name;
  - empty → default.
- The document always stores one canonical reference. The service-key path
  writes the tenant secret first and then stores `secret:provider_<id>`; it
  never stores the key in the document.
- Switching mode does not erase the other draft; it only changes which control
  is visible. Saving validates only the active mode.

### Component

`CredentialInput` is presentational; the screen owns state.

```tsx
<CredentialInput
  mode={mode()} onModeChange={setMode}
  referenceKind={kind()} onReferenceKindChange={setKind}
  referenceName={name()} onReferenceNameChange={setName}
  keyValue={key()} onKeyValueChange={setKey}
  keyPreview={preview()} keySaved={saved()} keySaving={saving()}
  onSaveKey={saveKey}
  secretStorage={{ available, reason }}
  suggestions={{ env: [...], secret: [...] }}
  invalid={...} error={...}
/>
```

- Mode switch: the product `Segmented` primitive, labels `服务密钥` and
  `凭据引用`.
- Service-key mode: masked `Input` + `保存密钥` button; saved state shows the
  masked preview and `已保存`. When storage is unavailable, the option is
  disabled and a neutral info line explains: `服务端未启用密钥存储，设置
  KEEL_SECRET_KEY 并重启后可用。` It is not an error and does not appear under
  another field.
- Reference mode: one `Combobox` (the existing native-backed kit component)
  with an inline-start slot containing a compact `env`/`secret` `Select`.
  Typing filters names; choosing an item commits `env:NAME`/`secret:NAME`.
  Free text is accepted for env names that cannot be enumerated.
- Suggestions: secret names from `/v1/settings/secrets`; env names from
  credentials already present in the document plus a small built-in list. The
  server is the source of truth; the component never invents a saved secret.
- Errors render once, inside the credential block, with field-level copy:
  missing name, invalid characters, save failure. A server `KEEL_SECRET_KEY`
  failure is mapped to the availability explanation, not repeated verbatim.

## 3. InputGroup and Combobox slot

- Add `InputGroup`, `InputGroupInput`, `InputGroupAddon`,
  `InputGroupText`, `InputGroupButton` to the kit, following the shadcn-nsh
  API: one frame, addons at `inline-start`/`inline-end`/`block-start`/
  `block-end`, addon presses focus the input, buttons keep their own press.
- Extend `Combobox` with `prefix?: JSX.Element` (default search icon) and
  `suffix?: JSX.Element` so a compact select can sit inline-start. The existing
  `prefix` icon becomes the default, preserving all current call sites.
- Do not nest a bordered `Input` inside `InputGroup`; use
  `InputGroupInput` (ghost control) so there is exactly one frame and one focus
  ring.

## 4. Sweep rules

The audit classifies every composite input:

1. Credential reference → `CredentialInput`.
2. Field plus a leading unit/icon/select or trailing action → `InputGroup`.
3. Searchable choice with free text → `Combobox` with `prefix`/`suffix`.
4. Plain text → `Input` inside `Field`.
5. Intentional exception → comment with the reason and a test.

The sweep must not change wire formats, stored documents or permission gates.
It is a UI contract change only.

## 5. Verification

- Kit tests for Dialog: header/footer stay fixed while body scrolls; nav stays
  fixed; short dialog remains compact; fill/maxHeight.
- Credential tests: default mode by availability, mode switch, env/secret
  prefix, autocomplete commit, free-text env, saved preview, unavailable state
  has no red error, error placement.
- Existing settings-models tests updated, not deleted.
- `nsh check`, `nsh test --target tui`, and `nsh package --target web`.
- Visual check of the provider dialog at 390 px and desktop width.
