# Proposal: keel-ui-form-contracts

## Why

The model-provider settings form shows two credential inputs at once. When the
server has no `KEEL_SECRET_KEY`, the tenant secret store is disabled, yet the
"直接粘贴密钥" field stays visible; saving fails and the error is rendered under
the "凭据引用" field. The reader sees two red errors that appear to contradict
each other. The failure is not a data bug: it is a state/UX contract bug.

Long dialogs have the same class of problem. The kit `Dialog` puts the whole
card inside one `Scroll`, so the header and footer scroll away with a long form.
The product needs one predictable frame: fixed header, scrollable body, fixed
footer; with a left navigation, only the right body scrolls.

These are cross-cutting details, not one screen's polish. Composite inputs
(credential references, env/secret names, provider fields, MCP headers) are
hand-built in several places and drift in affordance, error placement and
autocomplete.

## What Changes

### 1. Dialog frame contract

- `Dialog` renders a fixed header (title/description/close), one body region,
  and a fixed footer. Only the body scrolls.
- The body may declare a left navigation; the left navigation stays fixed and
  only the right body scrolls.
- Preserve existing `maxHeight`, `fill`, safe-area and close semantics. Existing
  call sites keep working because `children` becomes the body.
- Migrate long-form dialogs (provider config, secrets, plugin detail, settings)
  to the contract and remove nested whole-card scrolls.

### 2. Credential input contract

- One mode switch replaces the two simultaneous fields. Default mode is
  **服务密钥** (paste a key once; stored as a tenant secret); the alternative is
  **凭据引用** (`env:NAME` / `secret:NAME`).
- In reference mode the field has an inline-start `env`/`secret` selector and
  autocomplete for known names; the stored document always carries one
  canonical reference string.
- Secret-storage availability is a first-class state: when disabled, the
  service-key mode is disabled (or not the default), the reason is explained
  before interaction, and the server's internal configuration key is presented
  as setup guidance, never as a failed save under an unrelated field.
- Editing an existing provider derives the mode and reference kind from its
  stored credential; saving a pasted key is one explicit action and leaves only
  `secret:provider_<id>` in the document.

### 3. Shared composite controls

- Add the shadcn-nsh `InputGroup` vocabulary (frame + inline-start/end addons)
  to the kit; extend `Combobox` with an inline-start slot so env/secret plus
  completion are one field, not two.
- Sweep credential-like and composite inputs across the product; replace
  one-off shells with the shared controls, and record any intentional exception.

## Capabilities

### New Capabilities

- `dialog-layout`: fixed header/body/footer, body-only scrolling and the
  optional left-nav/right-body split.
- `credential-input`: credential mode switch, inline reference kind,
  autocomplete, secret-storage availability and error placement.
- `composite-input`: shared input-group/combobox composition for addons and
  inline controls.

### Modified Capabilities

None. The wire API and stored model document are unchanged; `secret:NAME` and
`env:NAME` remain the canonical references.

## Impact

- `web/src/ui/kit/components/dialog.tsx`
- new `web/src/ui/kit/components/input-group.tsx`
- `web/src/ui/kit/components/combobox.tsx` (inline-start prefix slot)
- new `web/src/ui/kit/components/credential-input.tsx`
- `web/src/screens/settings.tsx` (provider editor, secrets, MCP)
- other composite-input call sites found by the audit
- `web/src/screens/settings-models.test.tsx` and kit form tests
- no Go API or schema change unless the audit proves a missing suggestion source
