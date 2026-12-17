// TUI harness · P1 Batch 3 (#433) — the long automatic Listbox: twelve rows,
// so Page Up/Down, Home/End, typeahead and the wrap behaviour can be driven
// against a real collection. Not a product screen.
import { mount, signal, Text, View } from "nsh";
import { ItemContent, ItemTitle, Listbox, ListboxItem } from "../index";

const auto = signal<string | null>("Alpha");

const AUTO_ITEMS = [
  "Alpha",
  "Bravo",
  "Charlie",
  "Delta",
  "Echo",
  "Foxtrot",
  "Golf",
  "Hotel",
  "India",
  "Juliet",
  "Kilo",
  "Lima",
];

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <Listbox
        testID="listbox-auto"
        accessibilityLabel="自动选择"
        activation="automatic"
        value={auto()}
        onValueChange={(next) => auto.set(typeof next === "string" ? next : null)}
      >
        <Each of={AUTO_ITEMS} key={(value) => value}>
          {(value) => (
            <ListboxItem value={value()} textValue={value()} testID={`auto-${value()}`}>
              <ItemContent>
                <ItemTitle>{value()}</ItemTitle>
              </ItemContent>
            </ListboxItem>
          )}
        </Each>
      </Listbox>
      <Text testID="auto-readout" style={{ fontSize: 12 }}>{`auto=${auto() ?? "null"}`}</Text>
    </View>
  );
}

mount(Harness);
