// C2 · Listbox — shadcn-nsh v0.20.0 `Listbox` / `ListboxItem` /
// `ListboxItemIndicator` / `ListboxGroup` / `ListboxGroupLabel` /
// `ListboxSeparator` on Keel tokens (solid-glass selected/highlight fills,
// the 4px space ladder, the type scale). The list is one tab stop: the root
// takes the keyboard, the arrows walk the rows, Home/End jump, Page Up/Down
// move ten rows, Space/Return choose, typing jumps by title, Shift extends a
// multiple selection from its anchor, and Ctrl/Cmd+A toggles every enabled
// row. With `activation="automatic"` a single-select list chooses the row its
// keys land on; `activation="manual"` only moves the highlight.
//
// Upstream's `class`/`classList` look is expressed as token styles here; its
// private collection/selection/state helpers are ported into this file so the
// public API stays the shadcn-nsh one. A row is an `Item` marked
// `role="option"` (a `div`, not the `li` of a list group), so `ItemContent`,
// `ItemTitle`, `ItemDescription`, `ItemMedia` and `ItemActions` compose
// inside it exactly as they do upstream.
//
// Props — Listbox
// | prop | type | default | notes |
// |---|---|---|---|
// | value | string \| string[] \| null? | – | chosen value(s), app-owned |
// | defaultValue | string \| string[] \| null? | null | first value while `value` is unset |
// | onValueChange | (value, details) => void? | – | a press or key asks for the next value |
// | multiple | boolean? | false | several values; Shift extends, Ctrl/Cmd+A toggles all |
// | deselectable | boolean? | false | pressing the chosen single row clears it to null |
// | readOnly | boolean? | false | keys move the highlight; no value ever changes |
// | loop | boolean? | true | arrows wrap; Shift ranges never wrap |
// | orientation | "vertical" \| "horizontal" | "vertical" | column with Up/Down, row with Left/Right |
// | activation | "manual" \| "automatic" | "manual" | automatic chooses the row the keys land on |
// | disabled | boolean? | false | rows take no presses and the keys are off |
// | children | JSX.Element? | – | ListboxGroup sections of ListboxItem rows |
// | testID / style / …view props | – | – | every `View` prop passes through |
//
// Props — ListboxItem
// | prop | type | default | notes |
// |---|---|---|---|
// | value | string | – | the value the list holds while the row is chosen |
// | textValue | string? | value | the row's name to AT and to typeahead |
// | disabled | boolean? | false | the row takes no presses and is skipped by the keys |
// | children | JSX.Element? | – | Item parts + a ListboxItemIndicator |
// | testID / style / …view props | – | – | every `Item` prop passes through |
//
// Props — ListboxItemIndicator: `View` props (a 16px check box).
// Props — ListboxGroup: `View` props (`role="group"`, named by its label).
// Props — ListboxGroupLabel: `Text` props; `children` is the group's name.
// Props — ListboxSeparator: `View` props (a hairline between sections).
//
// States: unchosen · chosen (selected fill + check) · highlighted (the keys'
// cursor: glass fill + edge) · disabled (dimmed, rejects presses) · empty (no
// rows; the listbox role remains). TUI: each row reads its title and
// `accessibilityState.selected`; the terminal marks the keys' row.
import type { JSX, KeyEvent, TextStyle, TextProps, ViewProps, ViewRef, ViewStyle } from "nsh";
import { cleanup, context, effect, inputModality, keymap, signal, split, Text, View, type Signal } from "nsh";
import { Haptics, isAvailable } from "nsh/mobile";
import { Icon } from "../../icons";
import { color, iconSize, space, typeScale, weight } from "../tokens";
import { disabledOpacity, glassState, hairline } from "./styles";
import { Item, type ItemProps } from "./item";

/** Why the list's value changed: a press (or Space/Return) chose a row, or the
 * keys' navigation did (an automatic list, a Shift range, Ctrl/Cmd+A). */
export type ListboxChangeReason = "itemPress" | "listNavigation";

/** How a list's rows run: a column walked with Up/Down, or a row walked with
 * Left/Right. */
export type ListboxOrientation = "vertical" | "horizontal";

/** Whether the keys' highlight only moves (`"manual"`) or also chooses the row
 * it lands on (`"automatic"`, a single-select source list). */
export type ListboxActivation = "automatic" | "manual";

/** How a change was caused, from NSH's input modality. */
export type ListboxChangeSource =
  | "mouse"
  | "touch"
  | "pen"
  | "pointer"
  | "keyboard"
  | "virtual"
  | "programmatic"
  | "agent";

/** What `onValueChange` receives besides the next value. */
export type ListboxChangeDetails = {
  /** Why it changed; `"none"` when only a native part reported it. */
  reason: ListboxChangeReason | "none";
  /** How the user caused it. */
  source?: ListboxChangeSource;
  /** The event behind it, when one caused it. */
  event?: Event;
  /** Refuse the change: the uncontrolled list keeps its value. */
  cancel: () => void;
};

/** The part of a change a caller states. */
type ChangeReport = Partial<Pick<ListboxChangeDetails, "reason" | "source" | "event">>;

/** The value a single- or multiple-select list holds. */
type SelectionValue = string | string[] | null;

/** A row as the list registers it. */
type ListboxEntry = {
  value: string;
  title: string;
  disabled?: boolean;
};

/** A row as the private selection model sees it. */
type RegisteredItem = ListboxEntry;

/** The rows a list's `ListboxItem` parts register. */
type ListboxRegistry = {
  items: Signal<ListboxEntry[]>;
  register: (item: ListboxEntry) => void;
  unregister: (value: string) => void;
};

/** What a row reads from its list. */
type ListboxValue = {
  readonly items: ListboxRegistry;
  readonly disabled: () => boolean;
  readonly chosen: () => string[];
  readonly orientation: () => ListboxOrientation;
  readonly press: (
    value: string,
    details: ChangeReport & { extend?: boolean },
  ) => void;
  readonly highlighted: () => string | null;
};

const ListboxContext = context<ListboxValue | null>(null);
const ListboxItemContext = context<{ chosen: () => boolean; disabled: () => boolean } | null>(null);
const ListboxGroupContext = context<{ readonly label: Signal<string> } | null>(null);

/** A list of rows to choose from, in `ListboxGroup` sections. */
export type ListboxProps = Omit<ViewProps, "children" | "role"> & {
  /** The chosen row's `value` (controlled), or `null` for none; a `multiple`
   * list's values (`[]` for none). Leave it out and the list keeps the value,
   * from `defaultValue`. */
  value?: string | string[] | null;
  /** The row chosen at first, while `value` is not set. */
  defaultValue?: string | string[] | null;
  /** The chosen value changed: the new value and its details. */
  onValueChange?: (value: string | string[] | null, details: ListboxChangeDetails) => void;
  /** A press or key toggles the row in the value; Shift extends a range from
   * the anchor, and Ctrl/Cmd+A toggles every enabled row. @default false */
  multiple?: boolean;
  /** Pressing the chosen row of a single-select list clears it to `null`. @default false */
  deselectable?: boolean;
  /** The list takes focus and its keys move the highlight, but presses and
   * keys never change the value. @default false */
  readOnly?: boolean;
  /** The arrows wrap past the ends; Shift ranges never wrap. @default true */
  loop?: boolean;
  /** A column walked with Up/Down (default) or a row walked with Left/Right. */
  orientation?: ListboxOrientation;
  /** Whether the keys' highlight also chooses the row it lands on. @default "manual" */
  activation?: ListboxActivation;
  /** The rows. A function child is resolved where the list's provider is
   * mounted, so a preview gallery's composed children still see the list. */
  children?: JSX.Element | (() => JSX.Element);
};

/** One row of a listbox: an `Item` that names its `value`. */
export type ListboxItemProps = ItemProps & {
  /** The row's value: what the list's `value` holds while the row is chosen. */
  value: string;
  /** The row's words when it draws none a reader would say: its name to AT and
   * the title the list records for typeahead. */
  textValue?: string;
  /** The Item parts and the indicator. A function child is resolved where the
   * row's provider is mounted. */
  children?: JSX.Element | (() => JSX.Element);
};

/** The check a chosen row wears. */
export type ListboxItemIndicatorProps = ViewProps;

/** A section of a list's rows, named by a `ListboxGroupLabel`. */
export type ListboxGroupProps = ViewProps & {
  /** The section's label and rows. A function child is resolved where the
   * section's provider is mounted. */
  children?: JSX.Element | (() => JSX.Element);
};

/** A section's name: drawn above its rows and registered as its AT name. */
export type ListboxGroupLabelProps = Omit<TextProps, "children"> & {
  /** The section's name, a string: it is drawn and names the section to AT. */
  children?: string;
};

/** A divider between a list's rows or sections. */
export type ListboxSeparatorProps = ViewProps;

/** A listbox: `ListboxItem` rows, in `ListboxGroup` sections. */
export function Listbox(props: ListboxProps) {
  const [own, rest] = split(props, [
    "value",
    "defaultValue",
    "onValueChange",
    "multiple",
    "deselectable",
    "readOnly",
    "loop",
    "orientation",
    "activation",
    "disabled",
    "children",
    "ref",
    "class",
    "classList",
    "style",
    "onFocusIn",
    "onFocusOut",
    "onKeyDown",
  ]);
  const state = createControllable({
    get value() {
      return props.value;
    },
    defaultValue: own.defaultValue ?? null,
    get onValueChange() {
      return props.onValueChange;
    },
  });
  let root: ViewRef | null = null;
  const disabled = () => !!props.disabled;
  const multiple = () => !!props.multiple;
  const deselectable = () => !!props.deselectable;
  const readOnly = () => !!props.readOnly;
  const collection = createCollection({
    disabled,
    multiple,
    loop: () => props.loop ?? true,
    orientation: () => props.orientation ?? "vertical",
    activation: () => props.activation ?? "manual",
    selected: () => selection.keys(),
    onActivate: (value, { extend }) => {
      if (readOnly()) return;
      if (!multiple()) {
        if (deselectable() && selection.keys().includes(value)) {
          selection.toggle(value, { reason: "itemPress", source: "keyboard" });
        } else {
          selection.choose(value, { reason: "itemPress", source: "keyboard" });
        }
        return;
      }
      if (extend) {
        selection.extend(value, {
          additive: true,
          reason: "itemPress",
          source: "keyboard",
        });
      } else {
        selection.toggle(value, { reason: "itemPress", source: "keyboard" });
      }
    },
    onNavigate: (value) => {
      if (readOnly()) return;
      selection.choose(value, { reason: "listNavigation", source: "keyboard" });
    },
    onExtend: (value, { from }) => {
      if (readOnly()) return;
      selection.extend(value, {
        from,
        additive: true,
        reason: "listNavigation",
        source: "keyboard",
      });
    },
    onSelectAll: () => {
      if (readOnly()) return;
      selection.toggleAll({ reason: "listNavigation", source: "keyboard" });
    },
  });
  const selection: SelectionModel = createSelection({
    value: () => state.value(),
    multiple,
    order: () => collection.items.items().map((entry) => entry.value),
    selectable: (value) =>
      !collection.items.items().some((entry) => entry.value === value && entry.disabled),
    set: (next, details) => {
      selectionHaptic();
      state.setValue(next, details);
      // `createControllable` reports whether its own value was written; a
      // controlled list still accepted the gesture, so the selection model
      // keeps its anchor either way.
      return true;
    },
  });
  const press = (value: string, details: ChangeReport & { extend?: boolean }) => {
    if (disabled()) return;
    if (!readOnly()) {
      if (multiple()) {
        if (details.extend) {
          selection.extend(value, {
            additive: true,
            reason: details.reason,
            source: details.source,
          });
        } else {
          selection.toggle(value, { reason: details.reason, source: details.source });
        }
      } else if (deselectable() && selection.keys().includes(value)) {
        selection.toggle(value, { reason: details.reason, source: details.source });
      } else {
        selection.choose(value, { reason: details.reason, source: details.source });
      }
    }
    // The press took the focus from the list; the keys are the list's, so it
    // takes it back.
    root?.focus();
  };
  const keyDown = (event: KeyEvent) => {
    if (disabled()) return;
    const modifiers = event.modifiers;
    if (
      (modifiers.altGraph ||
        (!modifiers.control && !modifiers.platform && !modifiers.alt)) &&
      event.key.length === 1
    ) {
      collection.typeahead(event.key);
    }
  };
  const look = () => listLook(props.orientation ?? "vertical");
  return (
    <ListboxContext.Provider
      value={{
        items: collection.items,
        disabled,
        chosen: selection.keys,
        orientation: () => props.orientation ?? "vertical",
        press,
        highlighted: collection.highlighted,
      }}
    >
      <View
        {...rest}
        role="listbox"
        disabled={disabled()}
        focusable={!disabled()}
        ref={(view) => {
          root = view;
          if (typeof own.ref === "function") own.ref(view);
        }}
        onFocusIn={() => {
          collection.focusIn();
          own.onFocusIn?.();
        }}
        onFocusOut={() => {
          collection.focusOut();
          own.onFocusOut?.();
        }}
        onKeyDown={(event) => {
          keyDown(event);
          own.onKeyDown?.(event);
        }}
        class={own.class}
        classList={own.classList}
        style={[look(), own.style ?? null]}
      >
        {typeof props.children === "function" ? (
          <ListboxChildren render={props.children} />
        ) : (
          props.children
        )}
      </View>
    </ListboxContext.Provider>
  );
}

/** One row of a listbox: an `Item` that says its `value` and whether the list
 * chose it. Presses, the pointer wash and the keys' highlight are the list's. */
export function ListboxItem(props: ListboxItemProps) {
  const [own, rest] = split(props, [
    "value",
    "textValue",
    "selectable",
    "web",
    "class",
    "classList",
    "style",
    "onPress",
    "children",
  ]);
  const owner = ListboxContext();
  if (!owner) throw new Error("Listbox parts must be used within <Listbox>");
  const value = own.value;
  const title = own.textValue ?? value;
  // Registered in the order the app writes the rows; the effect below keeps
  // the row's `disabled` current.
  owner.items.register({ value, title, disabled: props.disabled });
  cleanup(() => owner.items.unregister(value));
  effect(() => owner.items.register({ value, title, disabled: !!props.disabled }));
  const disabled = () => !!props.disabled || owner.disabled();
  const chosen = () => owner.chosen().includes(value);
  const highlighted = () => owner.highlighted() === value;
  return (
    <Item
      {...rest}
      disabled={disabled()}
      // The list is the tab stop; its rows are walked by its keys.
      focusable={false}
      role="option"
      accessibilityLabel={props.accessibilityLabel ?? props.textValue}
      // A `div[role="option"]` rather than the `Item`'s `li`: the list is a
      // `div` too, and an `li` outside a list is not markup.
      web={{ element: undefined, ...own.web }}
      accessibilityState={{ selected: chosen(), disabled: disabled() }}
      selectable={props.selectable ?? false}
      class={own.class}
      classList={own.classList}
      style={[rowLook(highlighted(), chosen()), own.style ?? null]}
      hoverStyle={disabled() || chosen() ? undefined : { backgroundColor: color.hover }}
      selectedStyle={{ backgroundColor: color.selected }}
      activeStyle={disabled() ? undefined : { opacity: 0.92 }}
      disabledStyle={{ opacity: disabledOpacity }}
      onPress={(event) => {
        if (disabled()) return;
        owner.press(value, {
          reason: "itemPress",
          source: inputSource(),
          extend: event?.modifiers?.shift ?? false,
        });
      }}
    >
      <ListboxItemContext.Provider value={{ chosen, disabled }}>
        {typeof props.children === "function" ? (
          <ListboxItemChildren render={props.children} />
        ) : (
          props.children
        )}
      </ListboxItemContext.Provider>
    </Item>
  );
}

/** The check a chosen `ListboxItem` wears; put it where the row's gesture
 * ends (an `ItemActions`, or an `ItemMedia` before the words). */
export function ListboxItemIndicator(props: ListboxItemIndicatorProps) {
  const [own, rest] = split(props, ["class", "classList", "style"]);
  const item = ListboxItemContext();
  const chosen = () => item?.chosen() ?? false;
  return (
    <View
      {...rest}
      accessibilityElementsHidden
      class={own.class}
      classList={own.classList}
      style={[indicatorLook(chosen()), own.style ?? null]}
    >
      <Icon name="check" size={iconSize.sm} tint={color.foreground} />
    </View>
  );
}

/** A section of a listbox: its rows, under its name. */
export function ListboxGroup(props: ListboxGroupProps) {
  const [own, rest] = split(props, ["children", "class", "classList", "style"]);
  const owner = ListboxContext();
  const label = signal("");
  const horizontal = () => owner?.orientation() === "horizontal";
  return (
    <ListboxGroupContext.Provider value={{ label }}>
      <View
        {...rest}
        role="group"
        accessibilityLabel={label() === "" ? undefined : label()}
        class={own.class}
        classList={own.classList}
        style={[groupLook(horizontal()), own.style ?? null]}
      >
        {typeof props.children === "function" ? (
          <ListboxGroupChildren render={props.children} />
        ) : (
          props.children
        )}
      </View>
    </ListboxGroupContext.Provider>
  );
}

/** Resolves a deferred `children` function where the list's provider is
 * mounted, so a composed preview still sees the list context. */
function ListboxChildren(props: { render: () => JSX.Element }) {
  return props.render();
}

/** Resolves a deferred row's children where the row's provider is mounted. */
function ListboxItemChildren(props: { render: () => JSX.Element }) {
  return props.render();
}

/** Resolves a deferred section's children where the section's provider is
 * mounted. */
function ListboxGroupChildren(props: { render: () => JSX.Element }) {
  return props.render();
}

/** The name of a `ListboxGroup`: drawn above its rows and registered with the
 * section as its AT name. */
export function ListboxGroupLabel(props: ListboxGroupLabelProps) {
  const group = ListboxGroupContext();
  if (!group) throw new Error("ListboxGroupLabel must be used within <ListboxGroup>");
  const name = props.children ?? "";
  effect(() => group.label.set(name));
  const [own, rest] = split(props, ["class", "style"]);
  return (
    <Text
      {...rest}
      class={own.class}
      style={[labelLook(), own.style ?? null]}
    >
      {name}
    </Text>
  );
}

/** A divider between a list's rows or sections. */
export function ListboxSeparator(props: ListboxSeparatorProps) {
  const [own, rest] = split(props, ["class", "classList", "style"]);
  const owner = ListboxContext();
  const horizontal = () => owner?.orientation() === "horizontal";
  return (
    <View
      {...rest}
      role="none"
      accessibilityElementsHidden
      class={own.class}
      classList={own.classList}
      style={[separatorLook(horizontal()), own.style ?? null]}
    />
  );
}

// ---------------------------------------------------------------------------
// Private models
//
// These are the shadcn-nsh v0.20.0 listbox's collection, selection and
// controlled-state helpers, ported onto NSH signals without their class-based
// look. They stay private: the public surface is the components and types.

/** The details of one change, from what the part that raised it knows. */
function changeDetails(report: ChangeReport = {}, cancel: () => void = noCancel): ListboxChangeDetails {
  const reason = report.reason ?? "none";
  const source = report.source ?? (reason === "none" ? undefined : "programmatic");
  return {
    reason,
    ...(source ? { source } : {}),
    ...(report.event ? { event: report.event } : {}),
    cancel,
  };
}

const noCancel = () => {};

/** How the user just acted, from NSH's input modality. */
function inputSource(): ListboxChangeSource {
  const modality = inputModality();
  return modality === "keyboard" ? "keyboard" : modality === "pointer" ? "pointer" : "programmatic";
}

/** The platform's selection-change haptic, silent where unavailable. */
function selectionHaptic(): void {
  if (!isAvailable) return;
  Haptics.selection();
}

/** A controlled/uncontrolled value and its change callback. */
function createControllable(own: {
  value?: string | string[] | null;
  defaultValue?: string | string[] | null;
  onValueChange?: (value: string | string[] | null, details: ListboxChangeDetails) => void;
}) {
  const value = signal<SelectionValue>(own.defaultValue ?? null);
  return {
    value: (): SelectionValue => (own.value !== undefined ? own.value : value()),
    setValue: (next: SelectionValue, details: ChangeReport = {}): boolean => {
      let cancelled = false;
      const reported = changeDetails(details, () => {
        cancelled = true;
      });
      // Report first: the app may refuse the change, or hand its own value in
      // the callback.
      own.onValueChange?.(next, reported);
      const applied = own.value === undefined && !cancelled;
      if (applied) value.set(next);
      return applied;
    },
  };
}

/** The selection a single or multiple list holds, with range anchors. */
type SelectionModel = {
  isSelected: (key: string) => boolean;
  keys: () => string[];
  choose: (key: string, details: ChangeReport) => void;
  toggle: (key: string, details: ChangeReport) => void;
  extend: (
    key: string,
    details: ChangeReport & { from?: string | null; additive?: boolean },
  ) => void;
  toggleAll: (details: ChangeReport) => void;
  anchor: () => string | null;
  setAnchor: (key: string | null) => void;
  resetAnchor: () => void;
};

/** Every key from `from` to `to` in list order, both included. */
function keysBetween(order: readonly string[], from: string, to: string): string[] {
  const start = order.indexOf(from);
  const end = order.indexOf(to);
  if (start === -1 || end === -1) return [];
  return order.slice(Math.min(start, end), Math.max(start, end) + 1);
}

/** The selection a Shift range makes, keeping the anchor's base when additive. */
function rangeSelection(
  order: readonly string[],
  anchor: { key: string; base: readonly string[] },
  to: string,
  options: { additive: boolean; selectable: (key: string) => boolean },
): string[] {
  const range = keysBetween(order, anchor.key, to).filter(options.selectable);
  const base = options.additive ? anchor.base : [];
  const kept = new Set(base);
  return [...base, ...range.filter((key) => !kept.has(key))];
}

/** The selection with `key` added, or removed when it is there. */
function toggledKeys(selected: readonly string[], key: string): string[] {
  return selected.includes(key) ? selected.filter((item) => item !== key) : [...selected, key];
}

/** Every selectable key selected, or none once they all are. */
function allToggled(selected: readonly string[], selectable: readonly string[]): string[] {
  const current = new Set(selected);
  if (selectable.length && selectable.every((key) => current.has(key))) {
    const removed = new Set(selectable);
    return selected.filter((key) => !removed.has(key));
  }
  return [...selected, ...selectable.filter((key) => !current.has(key))];
}

/** Whether two key lists hold the same keys in the same order. */
function isSameKeys(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((key, index) => key === b[index]);
}

/** Whether two key lists hold the same keys in any order. */
function sameMembers(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  const members = new Set(b);
  return a.every((key) => members.has(key));
}

/** The selection model a list holds: choose, toggle, extend and select all. */
function createSelection(options: {
  value: () => SelectionValue;
  set: (value: SelectionValue, details: ChangeReport) => boolean;
  order: () => readonly string[];
  multiple?: () => boolean;
  selectable?: (key: string) => boolean;
}): SelectionModel {
  const multiple = () => options.multiple?.() ?? false;
  const selectable = (key: string) => options.selectable?.(key) ?? true;
  const held = (): string[] => {
    const value = options.value();
    return Array.isArray(value) ? value : value === null ? [] : [value];
  };
  let requested: string[] | null = null;
  let previous = held();
  let anchor: { key: string; base: readonly string[] } | null = null;

  // Controlled values may change from outside between actions: compare lazily
  // so a value the model itself asked for keeps its anchor, while a new
  // selection from the app starts over.
  const sync = () => {
    const current = held();
    if (isSameKeys(current, previous)) return;
    const kept = sameMembers(current, previous);
    previous = current;
    if (kept) return;
    const own = requested !== null && sameMembers(requested, current);
    requested = null;
    if (!own || current.length === 0) anchor = null;
  };

  const write = (keys: string[], details: ChangeReport): boolean => {
    const value: SelectionValue = multiple() ? keys : (keys[0] ?? null);
    requested = keys;
    const accepted = options.set(value, details);
    if (!accepted) {
      requested = null;
      return false;
    }
    return true;
  };

  const model: SelectionModel = {
    isSelected(key) {
      sync();
      return held().includes(key);
    },
    keys() {
      sync();
      return held();
    },
    choose(key, details) {
      sync();
      if (!selectable(key)) return;
      if (!isSameKeys(held(), [key]) && !write([key], details)) return;
      anchor = { key, base: [key] };
    },
    toggle(key, details) {
      sync();
      if (!selectable(key)) return;
      if (!multiple()) {
        if (!held().includes(key)) {
          model.choose(key, details);
          return;
        }
        if (write([], details)) anchor = null;
        return;
      }
      const next = toggledKeys(held(), key);
      if (write(next, details)) anchor = { key, base: next };
    },
    extend(key, details) {
      sync();
      if (!multiple()) {
        const { from: _from, additive: _additive, ...why } = details;
        model.choose(key, why);
        return;
      }
      const order = options.order();
      if (!anchor || !order.includes(anchor.key)) {
        anchor = { key: details.from ?? key, base: held() };
      }
      const next = rangeSelection(order, anchor, key, {
        additive: details.additive ?? true,
        selectable,
      });
      if (isSameKeys(next, held())) return;
      const { from: _from, additive: _additive, ...why } = details;
      if (!write(next, why)) return;
    },
    toggleAll(details) {
      sync();
      if (!multiple()) return;
      const next = allToggled(held(), options.order().filter(selectable));
      if (isSameKeys(next, held())) return;
      write(next, details);
    },
    anchor() {
      sync();
      return anchor?.key ?? null;
    },
    setAnchor(key) {
      sync();
      anchor = key === null ? null : { key, base: [...held()] };
    },
    resetAnchor() {
      anchor = null;
    },
  };
  return model;
}

/** The rows a list's parts register, kept in registration order. */
function createRegistry(): ListboxRegistry {
  const items = signal<ListboxEntry[]>([]);
  const same = (a: ListboxEntry, b: ListboxEntry) =>
    a.value === b.value && a.title === b.title && a.disabled === b.disabled;
  return {
    items,
    register: (item) => {
      items.update((list) => {
        const at = list.findIndex((found) => found.value === item.value);
        if (at >= 0 && same(list[at]!, item)) return list;
        const next = list.slice();
        if (at >= 0) next[at] = item;
        else next.push(item);
        return next;
      });
    },
    unregister: (value) => {
      items.update((list) => {
        const at = list.findIndex((found) => found.value === value);
        if (at < 0) return list;
        const next = list.slice();
        next.splice(at, 1);
        return next;
      });
    },
  };
}

/** What the collection's callbacks are told when a key acts on a row. */
type CollectionKeyDetails = {
  /** The row the highlight was on before the key moved it, if any. */
  from: string | null;
  /** Whether Shift asked to extend the selection. */
  extend: boolean;
};

/** A collection's rows, highlight and key walk. */
type Collection = {
  items: ListboxRegistry;
  highlighted: () => string | null;
  current: () => string | null;
  focused: () => boolean;
  focusIn: () => void;
  focusOut: () => void;
  move: (step: number, extend?: boolean) => void;
  jump: (edge: "first" | "last", extend?: boolean) => void;
  typeahead: (key: string) => boolean;
  resetTypeahead: () => void;
  activate: (shift: boolean) => void;
  selectAll: () => void;
};

/** Creates a collection's row registry, highlight and key walk. */
function createCollection(options: {
  disabled?: () => boolean;
  orientation?: () => ListboxOrientation;
  multiple?: () => boolean;
  selected?: () => readonly string[];
  activation?: () => ListboxActivation;
  loop?: () => boolean;
  onActivate?: (value: string, details: CollectionKeyDetails) => void;
  onNavigate?: (value: string) => void;
  onExtend?: (value: string, details: CollectionKeyDetails) => void;
  onSelectAll?: () => void;
}): Collection {
  const items = createRegistry();
  const highlightValue = signal<string | null>(null);
  const within = signal(false);
  const disabled = options.disabled ?? (() => false);
  const orientation = options.orientation ?? (() => "vertical" as const);
  const multiple = options.multiple ?? (() => false);
  const selected = options.selected ?? (() => []);
  const activation = options.activation ?? (() => "manual" as const);
  const loop = options.loop ?? (() => true);
  const TYPEAHEAD_TIMEOUT = 500;
  const PAGE = 10;
  let typed = "";
  let lastKey = "";
  let stepping = false;
  let typedTimer: ReturnType<typeof setTimeout> | undefined;

  const resetTypeahead = () => {
    typed = "";
    lastKey = "";
    stepping = false;
    if (typedTimer !== undefined) {
      clearTimeout(typedTimer);
      typedTimer = undefined;
    }
  };
  cleanup(resetTypeahead);

  /** The enabled rows the keys walk, in the order the app wrote them. */
  const rows = () => items.items().filter((entry) => !entry.disabled);
  /** Where the keys are: the highlighted row while it is enabled, else
   * chosen, else the first. */
  const current = (): string | null => {
    const list = rows();
    const at = highlightValue();
    if (at !== null && list.some((entry) => entry.value === at)) return at;
    const chosen = selected();
    return list.find((entry) => chosen.includes(entry.value))?.value ?? list[0]?.value ?? null;
  };
  const move = (step: number, extend = false) => {
    if (disabled()) return;
    const list = rows();
    if (list.length === 0) return;
    const from = current();
    const at = list.findIndex((entry) => entry.value === from);
    const wraps = !extend && Math.abs(step) === 1 && loop();
    const index = wraps
      ? (((at + step) % list.length) + list.length) % list.length
      : Math.min(Math.max(at + step, 0), list.length - 1);
    const next = list[index]?.value;
    if (next === undefined) return;
    highlightValue.set(next);
    if (extend) {
      options.onExtend?.(next, { from, extend: true });
    } else if (!multiple() && activation() === "automatic") {
      options.onNavigate?.(next);
    }
  };
  const jump = (edge: "first" | "last", extend = false) => {
    if (disabled()) return;
    const list = rows();
    if (list.length === 0) return;
    const from = current();
    const next = list[edge === "first" ? 0 : list.length - 1]!.value;
    highlightValue.set(next);
    if (extend) {
      options.onExtend?.(next, { from, extend: true });
    } else if (!multiple() && activation() === "automatic") {
      options.onNavigate?.(next);
    }
  };
  const scan = (list: RegisteredItem[], prefix: string, start: number) => {
    for (let offset = 0; offset < list.length; offset++) {
      const index = (((start + offset) % list.length) + list.length) % list.length;
      const label = (list[index]!.title || list[index]!.value).toLowerCase();
      if (label.startsWith(prefix)) return index;
    }
    return -1;
  };
  const typeahead = (key: string) => {
    if (disabled() || !within() || key.length !== 1) return false;
    const char = key.toLowerCase();
    if (typed === "" && char === " ") return false;
    if (typedTimer !== undefined) clearTimeout(typedTimer);
    typedTimer = setTimeout(() => {
      resetTypeahead();
    }, TYPEAHEAD_TIMEOUT);
    const step = char === lastKey && (stepping || typed.length === 1);
    lastKey = char;
    typed += char;
    stepping = step;
    const list = rows();
    if (list.length === 0) return true;
    const at = list.findIndex((entry) => entry.value === current());
    let index = step
      ? scan(list, typed, at + 1)
      : scan(list, typed, typed.length === 1 ? at + 1 : Math.max(at, 0));
    if (step && index === -1) index = scan(list, char, at + 1);
    if (index >= 0) {
      const value = list[index]!.value;
      highlightValue.set(value);
      if (!multiple() && activation() === "automatic") options.onNavigate?.(value);
    }
    return true;
  };
  const activate = (shift: boolean) => {
    if (disabled()) return;
    const value = current();
    if (value === null) return;
    const extend = shift && multiple();
    options.onActivate?.(value, { from: value, extend });
  };
  const selectAll = () => {
    if (disabled() || !multiple()) return;
    options.onSelectAll?.();
  };
  // Bound while the focus is inside and the list is enabled; unbound the
  // moment either changes, so a neighbouring list never hears this one's keys.
  // `forFocus` takes the keys of the view that has the focus (the list root).
  effect(() => {
    if (disabled() || !within()) return;
    const many = multiple();
    const vertical = orientation() === "vertical";
    const forward = vertical ? "down" : "right";
    const backward = vertical ? "up" : "left";
    const bindings: Record<string, () => void> = {
      enter: () => {
        resetTypeahead();
        activate(false);
      },
      "shift+enter": () => {
        resetTypeahead();
        activate(true);
      },
      home: () => jump("first", false),
      end: () => jump("last", false),
      "shift+home": () => jump("first", many),
      "shift+end": () => jump("last", many),
      space: () => {
        if (typeahead(" ")) return;
        activate(false);
      },
      "shift+space": () => activate(true),
    };
    bindings[backward] = () => move(-1, false);
    bindings[forward] = () => move(1, false);
    bindings[`shift+${backward}`] = () => move(-1, many);
    bindings[`shift+${forward}`] = () => move(1, many);
    bindings.pageup = () => move(-PAGE, false);
    bindings.pagedown = () => move(PAGE, false);
    bindings["shift+pageup"] = () => move(-PAGE, many);
    bindings["shift+pagedown"] = () => move(PAGE, many);
    if (many) bindings["mod+a"] = () => options.onSelectAll?.();
    return keymap.bind(bindings, { forFocus: true });
  });
  return {
    items,
    highlighted: () => (within() ? current() : null),
    current,
    focused: () => within(),
    focusIn: () => within.set(true),
    focusOut: () => {
      resetTypeahead();
      within.set(false);
    },
    move,
    jump,
    typeahead,
    resetTypeahead,
    activate,
    selectAll,
  };
}

// ---------------------------------------------------------------------------
// Private look

/** The list's frame: a column (a row when its keys run left and right), one
 * 8px step apart. */
function listLook(orientation: ListboxOrientation): ViewStyle {
  return {
    flexDirection: orientation === "horizontal" ? "row" : "column",
    alignItems: orientation === "horizontal" ? "center" : "stretch",
    gap: space.md,
    width: "100%",
  };
}

/** A section's frame: its name and its rows, one 8px step apart. A row list's
 * section fills the list; a horizontal list's section sizes to its content so
 * two sections sit side by side. */
function groupLook(horizontal: boolean): ViewStyle {
  return {
    flexDirection: "column",
    gap: space.md,
    width: horizontal ? "auto" : "100%",
  };
}

/** A row's surface: the list's chosen fill is a state style; the keys'
 * highlight adds the one glass cursor state (and a focus edge on a chosen
 * row so the cursor stays visible over the selected fill). */
function rowLook(highlighted: boolean, chosen: boolean): ViewStyle {
  if (!highlighted) return {};
  return chosen ? { borderColor: color.ring } : (glassState() as ViewStyle);
}

/** A section's name: quiet, medium weight, inset as the rows are. */
function labelLook(): TextStyle {
  return {
    fontSize: typeScale.sm,
    fontWeight: weight.medium,
    color: color.mutedForeground,
    paddingHorizontal: space.md,
    paddingTop: space.md,
    paddingBottom: space.xs,
  };
}

/** A divider between sections: the theme's hairline, 4 points above and below
 * in a column, and a vertical hairline stretched between sections in a row. */
function separatorLook(horizontal: boolean): ViewStyle {
  if (horizontal) {
    return {
      width: 1,
      alignSelf: "stretch",
      flexShrink: 0,
      backgroundColor: color.border,
      marginHorizontal: space.xs,
    };
  }
  return {
    ...(hairline() as ViewStyle),
    marginVertical: space.xs,
  };
}

/** The check's box: a 16px square the icon centers in. */
function indicatorLook(chosen: boolean): ViewStyle {
  return {
    width: iconSize.md,
    alignItems: "center",
    justifyContent: "center",
    opacity: chosen ? 1 : 0,
  };
}
