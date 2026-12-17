// TUI harness · P1 Batch 3 (#433) — dynamic Listbox rows (added and removed
// while the list holds the keys), the horizontal orientation and the
// ListboxGroup/ListboxGroupLabel/ListboxSeparator parts. Not a product screen.
import { mount, signal, Text, View, type ViewRef } from "nsh";
import {
  Button,
  ItemContent,
  ItemTitle,
  Listbox,
  ListboxGroup,
  ListboxGroupLabel,
  ListboxItem,
  ListboxSeparator,
} from "../index";

const dynamic = signal(["alpha", "bravo", "charlie"]);
const dynamicValue = signal<string[]>(["alpha"]);
let dynamicRoot: ViewRef | null = null;
const horizontal = signal<string | null>("left");

const dynamicLabels: Record<string, string> = {
  alpha: "Alpha",
  bravo: "Bravo",
  charlie: "Charlie",
  delta: "Delta",
};

function row(prefix: string, value: string, title: string) {
  return (
    <ListboxItem value={value} textValue={title} testID={`item-${prefix}-${value}`}>
      <ItemContent>
        <ItemTitle>{title}</ItemTitle>
      </ItemContent>
    </ListboxItem>
  );
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <View style={{ flexDirection: "row", gap: 8 }}>
        <Button
          testID="dynamic-add"
          label="添加 Delta"
          size="sm"
          onPress={() => {
            if (!dynamic().includes("delta")) dynamic.update((list) => [...list, "delta"]);
          }}
        />
        <Button
          testID="dynamic-remove"
          label="移除 Bravo"
          size="sm"
          onPress={() => dynamic.update((list) => list.filter((value) => value !== "bravo"))}
        />
      </View>
      <Button testID="dynamic-focus" label="聚焦动态列表" size="sm" onPress={() => dynamicRoot?.focus()} />
      <Listbox
        testID="listbox-dynamic"
        accessibilityLabel="动态列表"
        multiple
        value={dynamicValue()}
        ref={(view) => {
          dynamicRoot = view;
        }}
        onValueChange={(next) => dynamicValue.set(Array.isArray(next) ? next : [])}
      >
        <Each of={dynamic()} key={(value) => value}>
          {(value) => (
            <ListboxItem value={value()} textValue={dynamicLabels[value()]} testID={`dynamic-${value()}`}>
              <ItemContent>
                <ItemTitle>{dynamicLabels[value()]}</ItemTitle>
              </ItemContent>
            </ListboxItem>
          )}
        </Each>
      </Listbox>
      <Text testID="dynamic-readout" style={{ fontSize: 12 }}>{`dynamic=${[...dynamicValue()].sort().join("+") || "none"}`}</Text>
      <Text testID="dynamic-items" style={{ fontSize: 12 }}>{`items=${dynamic().join("+")}`}</Text>

      <Listbox
        testID="listbox-horizontal"
        accessibilityLabel="横向列表"
        orientation="horizontal"
        activation="automatic"
        value={horizontal()}
        onValueChange={(next) => horizontal.set(typeof next === "string" ? next : null)}
      >
        {row("horizontal", "left", "左侧")}
        {row("horizontal", "middle", "中间")}
        {row("horizontal", "right", "右侧")}
      </Listbox>
      <Text testID="horizontal-readout" style={{ fontSize: 12 }}>{`horizontal=${horizontal() ?? "null"}`}</Text>

      <Listbox testID="listbox-grouped" accessibilityLabel="分组列表" defaultValue="recent">
        <ListboxGroup testID="group-sort">
          <ListboxGroupLabel>排序</ListboxGroupLabel>
          {row("grouped", "recent", "最近使用")}
          {row("grouped", "unread", "未读")}
        </ListboxGroup>
        <ListboxSeparator testID="group-separator" />
        <ListboxGroup testID="group-filter">
          <ListboxGroupLabel>筛选</ListboxGroupLabel>
          {row("grouped", "archive", "已归档")}
        </ListboxGroup>
      </Listbox>
    </View>
  );
}

mount(Harness);
