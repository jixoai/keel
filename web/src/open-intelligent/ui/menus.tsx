// solid-glass-lint-ignore standard-select — the OpenDesign UI Kit's own wrapper
// sets the solid-glass faces on nsh/base selection/popup behavior.
// Menus and searchable selection: Select, Combobox, Autocomplete, Command,
// Menu, Menubar and TriggerMenu. nsh/base supplies the selection, typeahead,
// keyboard and popup behavior; the wrappers supply the solid-glass faces.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { signal, Text, View } from "nsh";
import {
  Select as NativeSelect,
  Combobox as NativeCombobox,
  Command as NativeCommand,
  Menu as NativeMenu,
  MenuItem as NativeMenuItem,
  MenuSeparator as NativeMenuSeparator,
  Popover as NativePopover,
} from "nsh/base";
import { Icon, type IconName } from "./icons";
import { Input, Kbd } from "./primitives";
import { alpha, color, radius, space, typeScale, weight } from "./tokens";
import { glassControl, glassField, glassPopover, glassStateFill, menuRow } from "./styles";

export type Option = { value: string; label: string; icon?: IconName; description?: string; disabled?: boolean };

const itemStyle = () => ({
  color: color.foreground,
  fontSize: typeScale.base,
});

const popupStyle = (): ViewStyle => ({
  ...glassPopover(),
  borderRadius: radius.lg,
  padding: space.xs,
  minWidth: 220,
});

// ---------------------------------------------------------------------------
// Select

export function Select(props: {
  options: Option[];
  value?: string | null;
  defaultValue?: string | null;
  onChange?: (value: string | null) => void;
  placeholder?: string;
  disabled?: boolean;
  label?: string;
  searchable?: boolean;
  cleanable?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const value = () => (props.value !== undefined ? props.value : props.defaultValue ?? null);
  const chosen = () => props.options.find((option) => option.value === value());
  return (
    <NativeSelect
      items={props.options.map((option) => ({
        value: option.value,
        title: option.label,
        disabled: option.disabled,
        group: option.description,
      }))}
      value={props.value}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      disabled={props.disabled}
      accessibilityLabel={props.label ?? props.placeholder}
      searchable={props.searchable}
      cleanable={props.cleanable}
      onChange={(event: { value: string | null }) => props.onChange?.(event.value)}
      popupStyle={popupStyle()}
      listStyle={{ maxHeight: 280 }}
      itemStyle={itemStyle()}
      itemClass="focus:bg-accent"
      searchStyle={{
        ...glassField(),
        height: 28,
        borderRadius: radius.sm,
        paddingHorizontal: space.sm,
        fontSize: typeScale.sm,
        color: color.foreground,
        placeholderColor: color.mutedForeground,
      }}
      groupStyle={{ paddingHorizontal: space.sm, paddingTop: space.sm }}
      clearButton={<Icon name="x" size={12} tint={color.mutedForeground} />}
      clearButtonStyle={{ position: "absolute", right: 30, top: 10, width: 18, height: 14, alignItems: "center", justifyContent: "center" }}
      trigger={
        <View
          style={[
            {
              flexDirection: "row",
              alignItems: "center",
              gap: space.sm,
              height: 34,
              paddingLeft: space.lg,
              paddingRight: props.cleanable ? 52 : space.lg,
              borderRadius: radius.md,
              ...glassField(),
              opacity: props.disabled ? 0.5 : 1,
            },
            props.style ?? null,
          ]}
          hoverStyle={{ borderColor: color.ring }}
        >
          {chosen()?.icon !== undefined ? <Icon name={chosen()!.icon!} size={14} tint={color.mutedForeground} /> : null}
          <Text
            style={{ flex: 1, fontSize: typeScale.base, color: chosen() ? color.foreground : color.mutedForeground, numberOfLines: 1 }}
          >
            {chosen()?.label ?? props.placeholder ?? "Select an option"}
          </Text>
          <Icon name="chevron-down" size={14} tint={color.mutedForeground} />
        </View>
      }
    />
  );
}

// ---------------------------------------------------------------------------
// Combobox

export function Combobox(props: {
  options: Option[];
  value?: string[];
  defaultValue?: string[];
  onChange?: (value: string[]) => void;
  placeholder?: string;
  disabled?: boolean;
  multiple?: boolean;
  label?: string;
  cleanable?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const value = () => props.value ?? props.defaultValue ?? [];
  const selectedLabels = () => props.options.filter((option) => value().includes(option.value)).map((option) => option.label);
  return (
    <NativeCombobox
      items={props.options.map((option) => ({ value: option.value, title: option.label, disabled: option.disabled }))}
      value={props.value}
      defaultValue={props.defaultValue}
      multiple={props.multiple}
      placeholder={props.placeholder}
      disabled={props.disabled}
      accessibilityLabel={props.label ?? props.placeholder}
      cleanable={props.cleanable}
      onChange={(event: { value: string[] }) => props.onChange?.(event.value)}
      popupStyle={popupStyle()}
      listStyle={{ maxHeight: 260 }}
      itemStyle={itemStyle()}
      itemClass="focus:bg-accent"
      style={{
        flexDirection: "row",
        alignItems: "center",
        height: 34,
        borderRadius: radius.md,
        paddingHorizontal: space.xs,
        ...glassField(),
        ...props.style,
      }}
      inputStyle={{
        flex: 1,
        height: 30,
        backgroundColor: "transparent",
        borderWidth: 0,
        paddingHorizontal: space.sm,
        fontSize: typeScale.base,
        color: color.foreground,
        placeholderColor: color.mutedForeground,
      }}
      clearButton={<Icon name="x" size={12} tint={color.mutedForeground} />}
      clearButtonStyle={{ width: 18, height: 22, alignItems: "center", justifyContent: "center" }}
      triggerButton={
        <View style={{ width: 20, height: 22, alignItems: "center", justifyContent: "center" }}>
          <Icon name="chevron-down" size={14} tint={color.mutedForeground} />
        </View>
      }
      prefix={
        props.multiple && selectedLabels().length > 0 ? (
          <View style={{ flexDirection: "row", gap: space.xs, paddingLeft: space.sm }}>
            {selectedLabels().slice(0, 2).map((label) => (
              <View
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  height: 20,
                  paddingHorizontal: space.sm,
                  borderRadius: radius.sm,
                  backgroundColor: color.secondary,
                }}
              >
                <Text style={{ fontSize: typeScale.xs, color: color.foreground }}>{label}</Text>
              </View>
            ))}
            {selectedLabels().length > 2 ? (
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, alignSelf: "center" }}>
                +{selectedLabels().length - 2}
              </Text>
            ) : null}
          </View>
        ) : null
      }
    />
  );
}

// ---------------------------------------------------------------------------
// Autocomplete: free text with suggestions

export function Autocomplete(props: {
  suggestions: Option[];
  value?: string;
  defaultValue?: string;
  onChange?: (value: string) => void;
  onSelect?: (option: Option) => void;
  placeholder?: string;
  disabled?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultValue ?? "");
  const text = () => props.value ?? internal();
  const open = signal(false);
  const filtered = () => props.suggestions.filter((option) => option.label.toLowerCase().includes(text().toLowerCase()));
  return (
    <View style={[{ flexDirection: "column", gap: space.xs }, props.style ?? null]}>
      <Input
        value={text()}
        placeholder={props.placeholder}
        disabled={props.disabled}
        accessibilityLabel={props.label ?? props.placeholder}
        onChange={(value) => {
          if (props.value === undefined) internal.set(value);
          props.onChange?.(value);
          open.set(value.length > 0);
        }}
        onSubmit={() => open.set(false)}
      />
      {open() && filtered().length > 0 ? (
        <View
          style={{
            ...glassPopover(),
            borderRadius: radius.lg,
            padding: space.xs,
            flexDirection: "column",
            gap: 1,
          }}
        >
          {filtered().slice(0, 6).map((option) => (
            <View
              role="button"
              onPress={() => {
                if (props.value === undefined) internal.set(option.label);
                props.onChange?.(option.label);
                props.onSelect?.(option);
                open.set(false);
              }}
              hoverStyle={{ backgroundColor: color.hover }}
              style={{ ...menuRow() }}
            >
              {option.icon !== undefined ? <Icon name={option.icon} size={14} tint={color.mutedForeground} /> : null}
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.foreground }}>{option.label}</Text>
              {option.description !== undefined ? (
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{option.description}</Text>
              ) : null}
            </View>
          ))}
        </View>
      ) : null}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Command

export type CommandEntryData = { id: string; label: string; group?: string; shortcut?: string; icon?: IconName; disabled?: boolean; checked?: boolean };

export function Command(props: {
  items: CommandEntryData[];
  placeholder?: string;
  onSelect?: (id: string) => void;
  empty?: string;
  label?: string;
  autoFocus?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeCommand
      items={props.items.map((item) => ({
        id: item.id,
        label: item.label,
        group: item.group,
        shortcut: item.shortcut,
        disabled: item.disabled,
        checked: item.checked,
      }))}
      placeholder={props.placeholder ?? "Search commands…"}
      accessibilityLabel={props.label}
      autoFocus={props.autoFocus}
      onSelect={(event: { id: string }) => props.onSelect?.(event.id)}
      empty={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, padding: space.md }}>{props.empty ?? "No commands found."}</Text>}
      style={[
        {
          flexDirection: "column",
          borderRadius: radius.lg,
          ...glassStateFill(),
          overflow: "hidden",
          ...props.style,
        },
      ]}
      searchBarStyle={{
        flexDirection: "row",
        alignItems: "center",
        paddingHorizontal: space.md,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
        gap: space.sm,
      }}
      searchPrefix={<Icon name="search" size={14} tint={color.mutedForeground} />}
      searchStyle={{
        height: 36,
        fontSize: typeScale.base,
        color: color.foreground,
        placeholderColor: color.mutedForeground,
        backgroundColor: "transparent",
      }}
      listStyle={{ maxHeight: 280, padding: space.xs }}
      itemStyle={{ ...menuRow() }}
      itemClass="focus:bg-accent"
      groupStyle={{ paddingHorizontal: space.sm, paddingTop: space.sm }}
      separatorStyle={{ height: 1, backgroundColor: color.border, marginVertical: space.xs }}
      renderItem={(entry: { id: string; label: string; shortcut?: string | null; checked?: boolean; disabled?: boolean }) => {
        const item = props.items.find((candidate) => candidate.id === entry.id);
        return (
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1 }}>
            <Icon name={item?.icon ?? "circle"} size={14} tint={color.mutedForeground} />
            <Text style={{ flex: 1, fontSize: typeScale.sm, color: entry.disabled ? color.mutedForeground : color.foreground }}>{entry.label}</Text>
            {entry.checked ? <Icon name="check" size={13} tint={color.foreground} /> : null}
            {entry.shortcut !== undefined && entry.shortcut !== null ? <Kbd>{entry.shortcut}</Kbd> : null}
          </View>
        );
      }}
    />
  );
}

// ---------------------------------------------------------------------------
// Menu

export type MenuEntryData = {
  value: string;
  label: string;
  icon?: IconName;
  shortcut?: string;
  checked?: boolean;
  destructive?: boolean;
  disabled?: boolean;
  separatorBefore?: boolean;
  onSelect?: () => void;
};

export function Menu(props: {
  trigger: JSX.Element;
  items: MenuEntryData[];
  placement?: "top" | "bottom" | "left" | "right";
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeMenu
      trigger={props.trigger}
      placement={props.placement ?? "bottom"}
      popupStyle={[
        {
          ...popupStyle(),
          minWidth: 220,
          flexDirection: "column",
        },
        props.style ?? null,
      ]}
    >
      {props.items.map((item) => (
        <>
          {item.separatorBefore ? <NativeMenuSeparator style={{ height: 1, backgroundColor: color.border, marginVertical: space.xs }} /> : null}
          <NativeMenuItem
            disabled={item.disabled}
            destructive={item.destructive}
            checked={item.checked}
            onSelect={item.onSelect}
            accessibilityLabel={item.label}
            indicator={item.checked ? <Icon name="check" size={13} tint={color.foreground} /> : undefined}
            style={{ ...menuRow() }}
            hoverStyle={{ backgroundColor: color.hover }}
            focusStyle={{ backgroundColor: color.hover }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1 }}>
              {item.icon !== undefined ? <Icon name={item.icon} size={14} tint={item.destructive ? color.destructive : color.mutedForeground} /> : null}
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: item.destructive ? color.destructive : color.foreground }}>{item.label}</Text>
              {item.shortcut !== undefined ? <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{item.shortcut}</Text> : null}
            </View>
          </NativeMenuItem>
        </>
      ))}
    </NativeMenu>
  );
}

// ---------------------------------------------------------------------------
// Menubar: a row of menus (the app menu bar look on every platform)

export function Menubar(props: {
  menus: { value: string; label: string; items: MenuEntryData[] }[];
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      role="menubar"
      accessibilityLabel={props.label ?? "Application"}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          padding: 3,
          borderRadius: radius.lg,
          ...glassStateFill(),
        },
        props.style ?? null,
      ]}
    >
      {props.menus.map((entry) => (
        <Menu
          trigger={
            <View
              role="button"
              style={{
                flexDirection: "row",
                alignItems: "center",
                height: 26,
                paddingHorizontal: space.md,
                borderRadius: radius.sm,
              }}
              hoverStyle={{ backgroundColor: color.hover }}
            >
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{entry.label}</Text>
            </View>
          }
          items={entry.items}
        />
      ))}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Trigger menu (@ / # / / suggestions)

export function TriggerMenu(props: {
  triggers?: string[];
  suggestions: { value: string; label: string; description?: string; icon?: IconName }[];
  onSelect?: (value: string) => void;
  placeholder?: string;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const triggers = () => props.triggers ?? ["@"];
  const text = signal("");
  const open = signal(false);
  const query = () => {
    const value = text();
    const index = Math.max(...triggers().map((trigger) => value.lastIndexOf(trigger)));
    return index >= 0 ? value.slice(index + 1) : "";
  };
  const filtered = () =>
    open()
      ? props.suggestions.filter((suggestion) => suggestion.label.toLowerCase().includes(query().toLowerCase()))
      : [];
  return (
    <View style={[{ flexDirection: "column", gap: space.xs }, props.style ?? null]}>
      <NativePopover
        open={open()}
        placement="bottom"
        onOpenChange={(event: { open: boolean }) => {
          if (!event.open) open.set(false);
        }}
        trigger={
          <Input
            value={text()}
            placeholder={props.placeholder ?? "Type @ to mention someone…"}
            accessibilityLabel={props.label ?? "Message"}
            onChange={(value) => {
              text.set(value);
              const index = Math.max(...triggers().map((trigger) => value.lastIndexOf(trigger)));
              open.set(index >= 0);
            }}
          />
        }
        popupStyle={{
          ...popupStyle(),
          minWidth: 260,
          flexDirection: "column",
        }}
      >
        {filtered().length === 0 ? (
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, padding: space.sm }}>No matches</Text>
        ) : (
          filtered().slice(0, 6).map((suggestion) => (
            <View
              role="button"
              onPress={() => {
                const value = text();
                const index = Math.max(...triggers().map((trigger) => value.lastIndexOf(trigger)));
                const next = index >= 0 ? `${value.slice(0, index)}${suggestion.label} ` : `${value}${suggestion.label} `;
                text.set(next);
                open.set(false);
                props.onSelect?.(suggestion.value);
              }}
              hoverStyle={{ backgroundColor: color.hover }}
              style={{ ...menuRow() }}
            >
              {suggestion.icon !== undefined ? <Icon name={suggestion.icon} size={14} tint={color.mutedForeground} /> : null}
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.foreground }}>{suggestion.label}</Text>
              {suggestion.description !== undefined ? (
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{suggestion.description}</Text>
              ) : null}
            </View>
          ))
        )}
      </NativePopover>
    </View>
  );
}
