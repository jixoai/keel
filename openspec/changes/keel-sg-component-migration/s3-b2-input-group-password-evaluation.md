# S3 B2.10/B2.11 — input-group evaluation and password-input dependency (no implementation change)

Recorded 2026-12-21 in the B2 worktree (`feat/s3-b2-forms`, base `origin/main`
`7bcdd846`, pinned `sg-v1.11.1`; the current pin is `sg-v2.9.13` — the
evaluation's form-component conclusions are unchanged by
v2.0.0/v2.1.0/v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.4.3/v2.5.0/v2.6.0/v2.7.0/v2.8.0/v2.9.0/v2.9.1/v2.9.2/v2.9.3/v2.9.4/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0/v2.11.0, except that **`sg-v2.2.0` now ships
`InputGroup` `orientation: "inline"` (single-line form frame) and
`PasswordInput` (masked `Input` + reveal toggle) — available upstream; the
separate migration PR evaluates adoption**). B2 evaluates the Keel form `InputGroup` against
the pinned sg surface; **no implementation change** is made to `input-group` or
`password-input`, both stay frozen, and no upstream issue/PR/session message is
opened by this batch (Owner action).

## 1. Contracts compared (audited on pinned `sg-v1.11.1`; `sg-v2.0.0`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`/`sg-v2.3.0`/`sg-v2.4.0`/`sg-v2.4.1`/`sg-v2.4.2`/`sg-v2.4.3`/`sg-v2.5.0`/`sg-v2.6.0`/`sg-v2.7.0`/`sg-v2.8.0`/`sg-v2.9.0`/`sg-v2.9.1`/`sg-v2.9.2`/`sg-v2.9.3`/`sg-v2.9.4`/`sg-v2.9.5`/`sg-v2.9.6`/`sg-v2.9.7`/`sg-v2.9.8`/`sg-v2.9.9`/`sg-v2.9.10`/`sg-v2.9.11`/`sg-v2.9.12`/`sg-v2.9.13`/`sg-v2.10.0` unchanged for form components; `sg-v2.2.0` adds `InputGroup` inline orientation and `PasswordInput`, evaluated in the separate migration PR)

| Surface | Keel form `InputGroup` (`web/src/ui/kit/components/input-group.tsx`) | sg `InputGroup` (`third_party/nsh-solid-glass/src/sg/kit/ai.tsx`) |
|---|---|---|
| Family | `InputGroup`, `InputGroupAddon` (`align: inline-start\|inline-end\|block-start\|block-end`), `InputGroupInput`, `InputGroupTextarea`, `InputGroupText`, `InputGroupButton` | `InputGroup`, `InputGroupAddon` (`align` same four), `InputGroupInput`, `InputGroupTextarea`, `InputGroupText`, `InputGroupButton` — the same six names and shapes |
| Frame | One field frame: `size` ladder (`sm`/`default`/`lg`/`field`), `height` override, `invalid`, `disabled`, `accessibilityLabel`, `testID`, layout-only `style`; focus-within ring; form-field look | **AI composer frame only**: fixed padding 8, gap 7, one radius/paint recipe, `disabled` only; **no `size`/`height`/`invalid`/`testID`/`accessibilityLabel`**; focus-within ring fixed |
| Input | `InputGroupInput` wraps the form Input contract: controlled/uncontrolled (`value`/`defaultValue`), `placeholder`, `invalid`, `disabled`, `size`/`height` inherited from the frame, `accessibilityLabel`, `testID`, html/maxLength/readonly/autoFocus/submitBehavior | `InputGroupInput` is strict: `value: string` **required** (no `defaultValue`), `onChange`, `placeholder`, `disabled`, `accessibilityLabel`, `testID`, `onSubmit`; **no `invalid`/`size`/frame integration**; internal `InputSurface` assumes composer layout (13.5px text, 30/180px growth) |
| Textarea | `InputGroupTextarea` with the form Textarea contract (`defaultValue`, `rows`, `invalid`, `disabled`, `maxLength`, `autoGrow`) | `InputGroupTextarea` strict controlled `value`, `maxHeight` 180, auto-grows; no `defaultValue`/`invalid`/`rows`/`maxLength` |
| Button | `InputGroupButton` with `size: xs\|sm\|default`, `variant`, `icon`/`label`, `disabled`, `testID` | `InputGroupButton` requires `icon` + `label`, fixed `sm` size, `variant`/`disabled`/`loading`/`testID` |
| Composer coupling | none (form screens use it in settings/accounts/bots/credentials) | its padding/gap/input metrics are tuned for the AI composer; changing them for form parity would affect composer consumers |

Product call sites (frozen): settings (`secrets`, `credential`), `settings-devices`,
`settings-skills`, `settings-storage`, `settings-checkpoints`, `books/bots`,
`books/teams`, `books/accounts`, `books/groups`, `sandbox-grants`, surfaces
(`speech`, `image`, `realtime`). `password-input` is built on it
(`InputGroup` + `InputGroupInput` + `InputGroupAddon`/`InputGroupButton` eye
toggle) and is used by the login/credential flows.

## 2. Recommendation

- **Do not** replace the Keel form `InputGroup` with the AI composer `InputGroup`
  (forced substitute would break form fields: no `size`/`invalid`/`defaultValue`,
  composer padding, `InputGroupButton` requires an icon).
- **Upstream generic form parity** is the right long-term direction (same six
  names, form frame with `size sm|md`, `invalid`, `disabled`, focus-within,
  `defaultValue` on input/textarea, composer behaviour preserved through a mode
  or separate frame recipe). This is a **waiting/upstream candidate**, not a B2
  migration: keep `input-group` and `password-input` **frozen** with no local
  restyle/fork and no new variants.
- Record “等上游版本/标签后再接，不 pin 未发布 commit”. A separate pin-bump PR
  consumes any tagged release.

### Draft upstream issue/PR (for Owner to open; not opened by B2)

- **Title:** `[P2][sg] InputGroup: generic form parity (size/invalid/defaultValue, textarea/button)`
- **Contract:** form-framed `InputGroup` mode (or sibling) with `size: sm|md`,
  `invalid`, `disabled`, `focus-within` ring, optional `accessibilityLabel`/
  `testID`; `InputGroupInput`/`InputGroupTextarea` controlled **and**
  uncontrolled (`defaultValue`), `invalid`, `rows`/`maxLength`; `InputGroupButton`
  optional icon (label-only allowed) and small/default size; addon alignment
  `inline-start|inline-end|block-start|block-end`; **must not break the AI
  composer consumers** (defaults stay composer-tuned).
- **Acceptance:** unit/TUI tests for focus/invalid/disabled/addons, controlled
  and uncontrolled values, textarea rows/autoGrow, button sizes; Keel form call
  sites migrate by pinned tag only; no visual change to composer.
- **Keel usage:** `openspec/changes/keel-ui-form-contracts` (form-field spec);
  `web/src/ui/kit/components/input-group.tsx`; settings/books/credentials forms.

### Session brief (`#NSH-Solid-Glass`)

> Keel S3 B2 evaluation: the pinned sg `InputGroup` (`src/sg/kit/ai.tsx`) is
> still the AI composer frame (fixed padding/gap, input `value` required, no
> `defaultValue`/`invalid`/`size`, button requires `icon`). Keel's form
> `InputGroup` (six same-named parts, form `size`/`invalid`/`disabled`, controlled
> + uncontrolled inputs) stays frozen pending a tagged upstream form-parity mode
> that does not break composer consumers. Is this in the upstream roadmap? If
> yes, we will consume it on a tagged release (no unreleased pin).

## 3. PasswordInput dependency (B2.11)

- `password-input` stays **retained/frozen** pending the InputGroup decision
  (it is built from `InputGroup`/`InputGroupInput`/`InputGroupAddon`/
  `InputGroupButton`). No implementation change, no local restyle/fork.
- Upstream generic candidate remains `feat(kit): add PasswordInput (masked
  field + reveal toggle)` (register §4 / design §9.1): controlled/uncontrolled
  visibility, `onVisibleChange`, `autoComplete` default current-password,
  `invalid`/`disabled`, accessible toggle label switching show/hide, optional
  trailing child; acceptance masked/shown typing + focus + AT state tests + TUI
  label.
- No B3 retained/waiting interface note changes needed beyond the 5 retained
  unchanged statement.
