// TUI harness · P1 Batch 3 (#433) — the Listbox boundary contracts: a list
// without wrapping stops at its ends, and a disabled row among enabled ones is
// skipped by the keys and rejects its press. Not a product screen.
import { mount, signal, Text, View } from "nsh";
import { ItemContent, ItemTitle, Listbox, ListboxItem } from "../index";

const noLoop = signal<string | null>("one");
const skip = signal<string | null>("alpha");

function row(prefix: string, value: string, title: string, disabled = false) {
  return (
    <ListboxItem value={value} textValue={title} disabled={disabled} testID={`item-${prefix}-${value}`}>
      <ItemContent>
        <ItemTitle>{title}</ItemTitle>
      </ItemContent>
    </ListboxItem>
  );
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <Listbox
        testID="listbox-noloop"
        accessibilityLabel="不循环列表"
        loop={false}
        value={noLoop()}
        onValueChange={(next) => noLoop.set(typeof next === "string" ? next : null)}
      >
        {row("noloop", "one", "One")}
        {row("noloop", "two", "Two")}
        {row("noloop", "three", "Three")}
      </Listbox>
      <Text testID="noloop-readout" style={{ fontSize: 12 }}>{`noLoop=${noLoop() ?? "null"}`}</Text>

      <Listbox
        testID="listbox-skip"
        accessibilityLabel="隔过禁用行"
        value={skip()}
        onValueChange={(next) => skip.set(typeof next === "string" ? next : null)}
      >
        {row("skip", "alpha", "Alpha")}
        {row("skip", "blocked", "Blocked", true)}
        {row("skip", "charlie", "Charlie")}
      </Listbox>
      <Text testID="skip-readout" style={{ fontSize: 12 }}>{`skip=${skip() ?? "null"}`}</Text>
    </View>
  );
}

mount(Harness);
