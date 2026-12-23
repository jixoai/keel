// C2 · InputGroup — issue #528 S3 retained migration: Solid Glass `InputGroup`
// family (sg-v2.2.0 `kit/ai.tsx`, issue #135 `orientation: "inline"`),
// direct re-export.
//
// sg's contract:
// - `InputGroup({ children?, orientation?: "stacked" | "inline", disabled?,
//   style?, testID? })` — `stacked` (default) is the AI composer frame
//   (padding 8, gap 7, column); `inline` is the single-line form frame (one
//   row, 36pt height, horizontal padding 11, gap 8, borderless 34pt input via
//   the group's orientation context). The frame dims once when `disabled`
//   (it does NOT propagate to the parts — call sites pass `disabled` to the
//   input/addon/button they disable; recorded gap).
// - `InputGroupInput({ value: string, onChange: (value: string) => void,
//   placeholder?, disabled?, accessibilityLabel?, testID?, onSubmit?, style? })`
//   — strict controlled; `style` is the input text style (caller text only,
//   never a paint override).
// - `InputGroupTextarea({ value: string, onChange, placeholder?, disabled?,
//   accessibilityLabel?, testID?, onSubmit?, maxHeight?, style? })` — controlled
//   multiline that grows with the text.
// - `InputGroupAddon({ align?: "inline-start" | "inline-end" | "block-start" |
//   "block-end", children?, style? })` — `inline-start`/`inline-end` are the
//   inline prefix/suffix slots; `block-start`/`block-end` keep the stacked
//   strip.
// - `InputGroupButton({ icon: IconName, label: string, onPress?, disabled?,
//   loading?, variant?, testID? })` — an icon-only `IconButton` (the `label`
//   is its accessible name, not visible text; use sg `Button` inside an addon
//   where a call site needs a visible label).
// - `InputGroupText({ children?: JSX.Element, style? })` — a muted hint/counter.
//
// Deleted with the Keel implementation (alpha zero-compat, no facade):
// - the Keel frame ladder (`size` sm/default/lg/field, `height`), `invalid`
//   frame edge/ring, group `accessibilityLabel`/role=group, hover/focus rings
//   and `glassField` paint;
// - `InputGroupButtonSize` and the Keel visible-label group button;
// - `InputGroupInput` `defaultValue`/`masked`/`maxLength`/`readonly`/
//   `autoFocus`/`submitBehavior`/`autoComplete`/per-control `invalid`/`size`,
//   `InputGroupTextarea` `rows`/`defaultValue`/`maxLength`/`autoFocus`, the
//   `nsh/base` ghost shell and all Keel token text/padding/height geometry.
//
// Recorded gaps (migrated at call sites to the sg-backed kit `Input`/`Button`
// or accepted, never re-added as paint): form framework size/height/invalid/
// group label; masked/maxLength/readonly/autoFocus/submitBehavior inputs;
// icon-only group button; disabled propagation to parts; addon press-to-focus.
export {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  InputGroupText,
  InputGroupTextarea,
} from "../../solid-glass";
export type {
  InputGroupAddonAlign,
  InputGroupAddonProps,
  InputGroupButtonProps,
  InputGroupInputProps,
  InputGroupOrientation,
  InputGroupProps,
  InputGroupTextareaProps,
} from "../../solid-glass";
