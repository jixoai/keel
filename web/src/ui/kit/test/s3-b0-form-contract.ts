// S3 B0.4 form contract matrix (keel-sg-component-migration B0.4) as data.
//
// One row per B2 form component: the Keel legacy API, the pinned sg-v2.14.1
// target (audited on sg-v1.8.1; sg-v1.10.1/sg-v1.11.0/sg-v1.11.1/sg-v2.1.0/sg-v2.1.1/sg-v2.2.0/sg-v2.3.0/sg-v2.4.0/sg-v2.4.1/sg-v2.4.2/sg-v2.9.1/sg-v2.9.3/sg-v2.9.5/sg-v2.9.6/sg-v2.9.7/sg-v2.9.8/sg-v2.9.9/sg-v2.9.10/sg-v2.9.11/sg-v2.9.12/sg-v2.9.13/sg-v2.10.0/sg-v2.11.0/sg-v2.12.0/sg-v2.13.0/sg-v2.13.1/sg-v2.13.2/sg-v2.14.0/sg-v2.14.1 keep these contracts and narrow
// Input/Textarea host props), the disposition, the product call-site count, and a decision for
// every prop/behaviour that cannot be forwarded unchanged. The decisions are
// the machine-checkable half of the matrix (rendered by
// `harness-s3-b0-forms.tsx` and reviewed by B2); they do not change any
// implementation here.
//
// Kinds:
//   map      — a name/shape translation the thin adapter performs (no delta)
//   forward  — passed straight through to sg (no delta)
//   migrate  — call sites move to sg's native API/prop; the legacy prop is dropped
//   delta    — accepted visual/behaviour change, recorded (no Keel restyle)
//   residual — Owner decision / non-blocking gap recorded (no local fork)
//
// Call-site counts were audited on origin/main 82616bbc (2026-12-20) over
// web/src product files excluding ui/kit and open-intelligent (tests/harnesses
// excluded): `number-input` has 0 product call sites; `combobox` has 1 (the
// settings credential reference field).
//
// B2 (2026-12-21) outcome: `combobox` moved to the WAITING disposition on
// upstream jixoai/nsh-solid-glass#115 (controlled query/filterable, free-text
// commit, prefix/suffix slot). sg-v2.1.0 has now shipped those upstream
// additions (query/defaultQuery/onQueryChange/filterable/loading/open/
// onOpenChange/autoFocus/commitQuery/onEnter/prefix/suffix/renderItem/
// renderGroup/groupStyle, selectable group/detail/icon in SelectItem), so the
// waiting rationale is resolved; Keel's `Combobox` adapter is still frozen
// unchanged (lint opt-out remains) and NOT migrated in this bump — no
// migration is claimed. The other 8 components migrated (Field/Input/
// Textarea/Select/Checkbox/Switch/RadioGroup/NumberInput); the decision rows
// below keep the B0 contract audit as the decision record and are updated for
// the sg-v2.1.0 pin. B2 outcomes:
// Checkbox/Switch visible label is the accessible name; custom
// accessibilityLabel names were dropped (no wrapper a11y; testID-only
// wrapper; upstream accessibilityLabel parity request recorded); label-less
// Switch product sites gained visible labels + `first` (no 46px divider stub);
// Textarea's work-navigation omitted-rows site now passes `rows={3}`
// explicitly while surfaces/speech/index.tsx TTS text keeps the accepted 3→4
// rows height delta (recorded in evidence residuals); Select
// invalid-only maps to an edge-only space sentinel (no hardcoded English
// text; sg Select renders no error row); upstream jixoai/nsh-solid-glass#118
// (disabled visuals invisible on Checkbox/Radio/RadioGroup/NumberInput;
// Switch disabled label full brightness; label-less Switch divider) is fixed
// and shipped in sg-v2.1.0 — the B2 blocking residual is resolved by this
// pin; Keel's Select adapter still drops `group` although sg-v2.1.0
// SelectItem has it (accepted delta; no Keel paint).
export type FormDecisionKind = "map" | "forward" | "migrate" | "delta" | "residual";
export type FormDisposition = "TA" | "DR" | "TA/DR";

export type FormDecision = {
  prop: string;
  kind: FormDecisionKind;
  note: string;
};

export type FormContractRow = {
  component: string;
  keel: string;
  sg: string;
  disposition: FormDisposition;
  callSites: number;
  callSiteFiles: string;
  decisions: FormDecision[];
};

export const FORM_COMPONENTS = [
  "Field",
  "FieldGroup",
  "Input",
  "Textarea",
  "Select",
  "Combobox",
  "Checkbox",
  "Switch",
  "RadioGroup",
  "NumberInput",
] as const;

export const FORM_CONTRACT_ROWS: FormContractRow[] = [
  {
    component: "Field",
    keel: "Field({label,hint,error,required,disabled,children,orientation,a11y,testID,style})",
    sg: "FormField({label?, required?, hint?, error?, disabled?, children?, style?, testID?})",
    disposition: "TA",
    callSites: 96,
    callSiteFiles: "15 product files (all form screens + settings)",
    decisions: [
      { prop: "label", kind: "forward", note: "FormField renders sg Label; same label string, no paint" },
      { prop: "hint", kind: "forward", note: "forwarded; sg shows it only while error is empty (same as Keel)" },
      { prop: "error", kind: "forward", note: "forwarded; sg error row carries its own icon/ink/role; the old custom error row is deleted" },
      { prop: "required", kind: "forward", note: "forwarded to sg Label required marker" },
      { prop: "disabled", kind: "forward", note: "forwarded; sg dims the label, the control owns its disabled state" },
      { prop: "orientation", kind: "migrate", note: '2 product call sites (settings.tsx:870, settings-devices.tsx:724) use orientation="horizontal"; sg FormField is column-only — migrate those rows to a plain row layout or the control\'s own row; Keel drops the prop (no wrapper paint)' },
      { prop: "accessibilityLabel", kind: "delta", note: "sg FormField has no accessibilityLabel prop; the field's accessible name comes from the control + sg Label; the legacy group label is dropped (record accepted delta or a no-paint wrapper only if A11y review requires it)" },
      { prop: "testID", kind: "forward", note: "sg FormField accepts testID on the field wrapper" },
      { prop: "FieldGroup", kind: "migrate", note: "sg has no FieldGroup; keep only a gap-only layout wrapper (gap 16, no paint) and export it unchanged, or migrate to caller View gaps (11 call sites / 4 files)" },
    ],
  },
  {
    component: "FieldGroup",
    keel: "FieldGroup({children,style,testID}) — vertical gap stack",
    sg: "no counterpart (layout-only helper)",
    disposition: "TA",
    callSites: 11,
    callSiteFiles: "4 product files",
    decisions: [
      { prop: "children/style/testID", kind: "forward", note: "kept as a gap-only layout wrapper around FormFields; no colour/surface/geometry override beyond vertical gap (space.lg)" },
    ],
  },
  {
    component: "Input",
    keel: "Input({size,height,value,defaultValue,placeholder,masked,invalid,disabled,multiline,maxLength,readonly,autoFocus,submitBehavior,onChange,onSubmit,onBlur,a11y,testID,focusStyle,style})",
    sg: "Input({value?, defaultValue?, onChange?, onFocus?, onBlur?, placeholder?, icon?, trailing?, error?, invalid?, disabled?, size?: sm|md, masked?, maxLength?, accessibilityLabel?, onSubmit?, testID?, style?} + nsh/base host props)",
    disposition: "TA",
    callSites: 87,
    callSiteFiles: "22 product files",
    decisions: [
      { prop: "size", kind: "map", note: '65 sites: field(63)/sm(2). Map default|field|lg -> sg md, sm -> sm; sg heights 30/36 replace Keel 24/28/32/34' },
      { prop: "height", kind: "migrate", note: "59 sites (58 fieldHeightProp(), 1 mobile search height) pass the 44px touch floor; sg Input has no height prop. Migrate to sg's own touch behavior/phone check or record the touch delta (accepted, verified on phone); never pass a Keel height override" },
      { prop: "multiline", kind: "migrate", note: "1 site (composer.tsx:894) uses multiline on Input; migrate to the Textarea component (sg Textarea)" },
      { prop: "readonly", kind: "forward", note: "sg v1.10.1/v1.11.0/v1.11.1/v2.1.0/v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.9.1/v2.9.3/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0 forward readonly through nsh/base host props via split() (v1.8.0 added host passthrough, v1.10.1 keeps it; v1.11.0–v2.10.0 unchanged; no product call site on Input)" },
      { prop: "autoFocus", kind: "forward", note: "sg v1.10.1/v1.11.0/v1.11.1/v2.1.0/v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.9.1/v2.9.3/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0 forward autoFocus (host props via split()); no product Input autoFocus found in plain Input tags (focus lives on Command/palettes)" },
      { prop: "submitBehavior", kind: "migrate", note: '6 sites (4 files): "submit" x5 and submitOnEnter() ? "submit" : "newline" (composer.tsx:894). sg Input forwards submitBehavior since v1.8.0, but the single-line contract accepts submit only; migrate the ternary site and keep "submit" on Enter-submit forms' },
      { prop: "focusStyle", kind: "migrate", note: "1 site (session-list.tsx:578 borderless search field); sg owns its focus ring. Migrate the call site to sg's native look or record the residual; never pass focusStyle to sg" },
      { prop: "masked", kind: "forward", note: "8 sites; sg Input has masked" },
      { prop: "invalid", kind: "map", note: "8 sites (boolean); sg merges invalid/error into its destructive edge + accessibilityState.invalid" },
      { prop: "maxLength", kind: "forward", note: "13 sites; forwarded" },
      { prop: "onSubmit/onChange/onBlur", kind: "map", note: "sg callbacks are value-shaped / () => void; adapter narrows event shapes" },
      { prop: "icon/trailing", kind: "forward", note: "sg additions (not gaps); use them for leading/trailing slots when call sites need them" },
      { prop: "accessibilityLabel", kind: "forward", note: "85 sites; forwarded as-is (default placeholder fallback stays in the adapter)" },
      { prop: "testID", kind: "forward", note: "87 sites; sg Input testID lands on the inner control and `${testID}-field` on the wrapper (tests keep id selectors)" },
      { prop: "style", kind: "migrate", note: "14 sites pass layout style (flex/width/minWidth); sg Input forwards style to the frame; keep layout-only and never pass Keel paint (the no-style-override guard enforces this)" },
    ],
  },
  {
    component: "Textarea",
    keel: "Textarea({value,defaultValue,placeholder,rows,autoGrow,maxLength,invalid,disabled,onChange,a11y,testID,style})",
    sg: "Textarea({value?, defaultValue?, onChange?, placeholder?, rows?, height?, autoGrow?, maxHeight?, error?, invalid?, disabled?, maxLength?, accessibilityLabel?, testID?, style?} + host props)",
    disposition: "DR",
    callSites: 20,
    callSiteFiles: "11 product files",
    decisions: [
      { prop: "rows", kind: "forward", note: "18 sites (3/4/5/6/8 and responsive 2-3); forwarded. B2: work-navigation.tsx project description omitted rows and now passes rows={3} explicitly (legacy 3-row height preserved); surfaces/speech/index.tsx TTS text still omits rows, accepting the 3→4 rows height delta (sg default is 4; recorded in evidence residuals)" },
      { prop: "maxLength", kind: "forward", note: "11 sites; forwarded" },
      { prop: "invalid", kind: "map", note: "3 sites; sg merges invalid/error" },
      { prop: "disabled", kind: "forward", note: "6 sites; forwarded" },
      { prop: "autoGrow/maxHeight", kind: "forward", note: "sg has both (0 product call sites today); keep in the type" },
      { prop: "accessibilityLabel", kind: "forward", note: "20 sites; forwarded" },
      { prop: "testID", kind: "forward", note: "20 sites; sg lands on the input and `${testID}-field`" },
      { prop: "style", kind: "migrate", note: "0 product style calls; drop the Keel field frame; layout-only style only" },
    ],
  },
  {
    component: "Select",
    keel: "Select({items,value,defaultValue,open/defaultOpen/onOpenChange(event),onChange,placeholder,size,variant,height,searchable/searchPlaceholder,disabled,invalid,placement/align,triggerLeading,renderItemLeading,a11y,testID,style})",
    sg: "Select({items: SelectItem{item includes group?, detail?, icon?}, value, onChange, placeholder?, accessibilityLabel: string, error?, disabled?, size?: sm|md, width?, open?, onOpenChange(bool), testID?, style?, empty?})",
    disposition: "TA",
    callSites: 54,
    callSiteFiles: "17 product files",
    decisions: [
      { prop: "group", kind: "delta", note: "sg-v2.1.0 SelectItem has `group?: string | null` and sg Select draws the muted section heading; Keel's Select adapter currently drops group (accepted delta — only searchable model selectors carried group headings and those still use the frozen Keel Combobox). Upstream provides it; wire group through in a follow-up, no Keel paint" },
      { prop: "size", kind: "map", note: '47 sites: field(45)/sm(2); map field/default/lg -> md, sm -> sm (sg 30/36)' },
      { prop: "height", kind: "migrate", note: "39 sites pass fieldHeightProp() (44px touch floor); sg Select has no height prop — record accepted touch delta + phone verification, never a Keel height override" },
      { prop: "defaultValue/defaultOpen", kind: "migrate", note: "0 product call sites; drop (sg Select is controlled with optional open)" },
      { prop: "onOpenChange", kind: "map", note: "event {open,reason} -> sg boolean (same residual as menus: reason is unrecoverable); product call sites that read reason move to boolean" },
      { prop: "searchable/searchPlaceholder", kind: "migrate", note: "7 sites (5 files) + 2 searchPlaceholder; sg Select has no search — migrate those to Combobox (sg's searchable list) or accept the delta" },
      { prop: "variant", kind: "migrate", note: '1 site (settings-credential.tsx:308 ghost prefix Select inside a Combobox shell); sg Select has no ghost mode — migrate that slot to the sg Combobox/InputGroup composition or record a residual; do not paint a ghost Select' },
      { prop: "placement/align", kind: "delta", note: "0 product sites; sg Select fixes placement bottom/start; record delta" },
      { prop: "triggerLeading/renderItemLeading", kind: "residual", note: "2 sites / 1 file (books/bots.tsx) render ProviderLogo marks. sg Select has no leading-slot/renderItem prop; record an upstream request (generic leading slot) or migrate call sites to a plain title/icon; non-blocking residual, no Keel fork" },
      { prop: "invalid", kind: "map", note: "1 site (composer-commands.tsx:306) -> sg error (string). B2: invalid-only maps to the edge-only space sentinel (error=\" \") so sg paints its error edge without rendering any error text; no hardcoded English string (sg Select renders no error text row)" },
      { prop: "accessibilityLabel", kind: "forward", note: "54 sites; sg requires it (all sites pass one)" },
      { prop: "testID/style", kind: "forward", note: "54 testIDs; layout-only style (width/flex) forwarded, no Keel paint" },
    ],
  },
  {
    component: "Combobox",
    keel: "Combobox({items,value[],onChange,open/defaultOpen/onOpenChange(event),multiple,query/onQueryChange,placeholder,size,height,disabled,invalid,cleanable,prefix/suffix,a11y,testID,inputTestID,empty})",
    sg: "Combobox({items: SelectItem{item includes group?, detail?, icon?}, value: string[], onChange, placeholder?, accessibilityLabel: string, multiple?, cleanable?, error?, disabled?, size?: sm|md, width?, emptyLabel?, query?, defaultQuery?, onQueryChange?, filterable?, loading?, open?, onOpenChange(bool)?, autoFocus?, commitQuery?, onEnter?, prefix?, suffix?, renderItem?, renderGroup?, groupStyle?, testID?, inputTestID?, style?})",
    disposition: "TA",
    callSites: 1,
    callSiteFiles: "screens/settings-credential.tsx (reference field); upstream jixoai/nsh-solid-glass#115 shipped in sg-v2.1.0 — Keel Combobox still frozen/not migrated (lint opt-out, no migration claimed in this bump)",
    decisions: [
      { prop: "query/onQueryChange", kind: "forward", note: "1 site (settings-credential.tsx:293-294) holds a controlled query; sg-v2.1.0 Combobox now supports controlled query/onQueryChange/defaultQuery + filterable. Forward when the frozen Keel Combobox is migrated; not migrated in this bump" },
      { prop: "height", kind: "migrate", note: "1 site passes fieldHeightProp(); sg has no height prop — accepted touch delta" },
      { prop: "invalid", kind: "map", note: "1 site (props.invalid boolean) -> sg error string (pass the message or drop invalid; sg Combobox error is string)" },
      { prop: "prefix", kind: "forward", note: "1 site mounts a ghost Select kind picker in prefix; sg-v2.1.0 Combobox now has prefix/suffix slots. Forward when the frozen Keel Combobox is migrated; not migrated in this bump" },
      { prop: "suffix", kind: "forward", note: "0 product sites; sg-v2.1.0 Combobox has suffix slot; drop/forward when migrated" },
      { prop: "empty", kind: "map", note: "0 product sites; sg has emptyLabel (string); map JSX empty to emptyLabel or renderItem when migrated" },
      { prop: "defaultOpen/open/onOpenChange", kind: "forward", note: "0 product sites; sg-v2.1.0 Combobox supports controlled open/onOpenChange. Forward when migrated; not migrated in this bump" },
      { prop: "multiple/cleanable", kind: "forward", note: "1 site sets cleanable={false}; multiple forwarded" },
      { prop: "accessibilityLabel/testID/inputTestID", kind: "forward", note: "1 site; sg testID wraps, inputTestID names the input (combobox role)" },
      { prop: "group/detail/icon", kind: "forward", note: "sg-v2.1.0 Combobox items carry group/detail/icon and render section headings; the frozen Keel Combobox still renders its own group titles" },
    ],
  },
  {
    component: "Checkbox",
    keel: "Checkbox({checked,indeterminate,onChange,disabled,label,children,a11y,testID,style})",
    sg: "Checkbox = GlassCheckbox({label: string, detail?, checked: boolean, indeterminate?, onChange(bool), disabled?, first?})",
    disposition: "TA",
    callSites: 12,
    callSiteFiles: "7 product files",
    decisions: [
      { prop: "label", kind: "forward", note: "12 sites; mapped as sg row label (row layout 34px accepted)" },
      { prop: "detail", kind: "forward", note: "sg addition (not a Keel gap); use for secondary text" },
      { prop: "indeterminate", kind: "forward", note: "sg supports indeterminate" },
      { prop: "children", kind: "migrate", note: "0 product call sites; drop rich children or map to detail/text" },
      { prop: "accessibilityLabel", kind: "migrate", note: "9 sites / 4 files; 8 differ from the visible label (board/page, board/task, settings, work-navigation). B2 migrated all to the visible label as the accessible name; custom a11y names dropped because sg GlassCheckbox has no accessibilityLabel prop (upstream parity request recorded; no wrapper a11y — no duplicate announcement; testID-only no-paint wrapper)" },
      { prop: "testID", kind: "migrate", note: "12 sites; sg Checkbox has no testID prop. Use a no-paint wrapper carrying testID or migrate selectors to role:checkbox[label]; a11y must not silently disappear" },
      { prop: "disabled", kind: "forward", note: "4 sites; forwarded to GlassCheckbox" },
      { prop: "style", kind: "migrate", note: "8 sites pass layout/touch style (minHeight, touchStyle(), touchTargetStyle()); sg Checkbox accepts no style prop — migrate to the row's own 34px / phone-verified touch delta or a no-paint wrapper (layout only). Never paint the box" },
    ],
  },
  {
    component: "Switch",
    keel: "Switch({checked,onChange,disabled,size,label,children,a11y,testID,style})",
    sg: "Switch = GlassSwitch({label: string, detail?, checked: boolean, onChange(bool), disabled?, first?})",
    disposition: "TA",
    callSites: 10,
    callSiteFiles: "7 product files",
    decisions: [
      { prop: "label", kind: "forward", note: "6 sites; mapped as sg row label (34x20 track, divider accepted)" },
      { prop: "detail", kind: "forward", note: "sg addition (not a Keel gap)" },
      { prop: "size", kind: "migrate", note: '2 sites (settings.tsx:5346,5534) pass size="sm"; sg has one row size — drop and accept the 34x20 delta' },
      { prop: "children", kind: "migrate", note: "0 product call sites; drop" },
      { prop: "accessibilityLabel", kind: "migrate", note: "9 sites / 6 files; 8 differ from the visible label (board/automation, board/sync, composer-commands, settings-skills, settings, system-bar). B2 migrated all to the visible label as the accessible name (custom a11y names dropped; sg GlassSwitch has no accessibilityLabel prop — upstream parity request recorded; no wrapper a11y, testID-only wrapper). Label-less board automation/sync sites gained visible labels + first (no divider stub)" },
      { prop: "testID", kind: "migrate", note: "10 sites; sg Switch has no testID — no-paint wrapper or role:switch[name] selector migration" },
      { prop: "disabled", kind: "forward", note: "5 sites; forwarded" },
      { prop: "style", kind: "migrate", note: "5 sites (touchStyle()); sg row has fixed geometry — record phone touch delta, no style prop on sg Switch" },
    ],
  },
  {
    component: "RadioGroup",
    keel: "RadioGroup({value,options,onChange,disabled,orientation,optionStyle,a11y,testID,style})",
    sg: "RadioGroup({accessibilityLabel?, axis?: horizontal|vertical, children?}) + Radio = GlassRadio({label, detail?, checked, onChange, disabled?, current?})",
    disposition: "TA",
    callSites: 4,
    callSiteFiles: "3 product files",
    decisions: [
      { prop: "options", kind: "map", note: "4 sites; adapter composes sg RadioGroup + one sg Radio per option" },
      { prop: "orientation", kind: "map", note: "1 site (model-picker.tsx:304 horizontal); map to sg axis" },
      { prop: "optionStyle", kind: "migrate", note: "3 sites pass touchTargetStyle/touchStyle(); sg Radio has fixed 34pt rows — accept the touch delta or a layout-only wrapper; drop optionStyle" },
      { prop: "accessibilityLabel", kind: "forward", note: "4 sites; sg RadioGroup carries accessibilityLabel" },
      { prop: "testID", kind: "migrate", note: "3 sites; sg RadioGroup has no testID — no-paint wrapper carrying testID (the old wrapper already exists) or selector migration" },
      { prop: "disabled", kind: "map", note: "adapter applies group disabled to each sg Radio (sg Radio takes disabled per option)" },
    ],
  },
  {
    component: "NumberInput",
    keel: "NumberInput({value,defaultValue,min/max,step,steps,size,height,placeholder,invalid,disabled,readOnly,prefix/suffix,onValueChange,onSubmit,onFocus,onBlur,a11y,testID,style})",
    sg: "NumberInput = GlassNumberInput({value: number|null, onChange(number|null), label: string, decrementLabel?, incrementLabel?, min?, max?, step?, disabled?, width?, style?})",
    disposition: "DR",
    callSites: 0,
    callSiteFiles: "none (gallery/harness only: harness-p1-coverage.tsx, basic tests)",
    decisions: [
      { prop: "defaultValue", kind: "migrate", note: "0 product sites; sg NumberInput is controlled (value: number|null) — migrate gallery/harness to app-owned signals" },
      { prop: "steps", kind: "migrate", note: "0 product sites; sg has one pair layout (minus/plus inside the frame); drop split/pair" },
      { prop: "size/height", kind: "migrate", note: "0 product sites; sg fixed 36 frame; drop" },
      { prop: "placeholder", kind: "migrate", note: "0 product sites; sg NumberInput has no placeholder prop; drop (gallery/harness)" },
      { prop: "invalid/readOnly", kind: "residual", note: "sg NumberInput has no invalid/readOnly; drop for product (0 sites); record residual for harness/gallery cases" },
      { prop: "prefix/suffix", kind: "migrate", note: "0 product sites; drop" },
      { prop: "onSubmit/onFocus/onBlur", kind: "migrate", note: "0 product sites; drop (sg onChange only)" },
      { prop: "accessibilityLabel", kind: "map", note: "map to sg label (required string)" },
      { prop: "testID", kind: "migrate", note: "sg NumberInput has no testID; harness selectors migrate to label (数量 etc.)" },
      { prop: "onValueChange", kind: "map", note: "map to sg onChange(number|null)" },
    ],
  },
];

export const formContractFor = (component: string): FormContractRow | undefined =>
  FORM_CONTRACT_ROWS.find((row) => row.component === component);
