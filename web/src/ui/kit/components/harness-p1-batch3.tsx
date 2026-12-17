// TUI harness · P1 Batch 3 (#433) — the Listbox kit exports, each driving a
// readout the TUI gate asserts on. Not a product screen: it exists so the
// extracted listbox has stable testIDs and live values to read back.
//
// The harnesses are split by what the terminal can show at once: this one
// carries single/multiple selection, the uncontrolled contract, the disabled
// state and the deselectable/readOnly contracts; `harness-p1-batch3-nav.tsx`
// carries the long automatic list and `harness-p1-batch3-dynamic.tsx` the
// dynamic rows, horizontal orientation and group sections.
import { mount, signal, Text, View } from "nsh";
import {
  ItemContent,
  ItemDescription,
  ItemTitle,
  Listbox,
  ListboxItem,
  ListboxItemIndicator,
} from "../index";

const single = signal<string | null>("recent");
const uncontrolledChanges = signal(0);
const multi = signal<string[]>(["recent"]);
const deselectable = signal<string | null>("unread");
const readOnlyValue = signal<string | null>("recent");
const readOnlyChanges = signal(0);

function readout(testID: string, value: string) {
  return <Text testID={testID} style={{ fontSize: 12 }}>{value}</Text>;
}

function row(prefix: string, value: string, title: string, description?: string) {
  return (
    <ListboxItem value={value} textValue={title} testID={`item-${prefix}-${value}`}>
      <ItemContent>
        <ItemTitle>{title}</ItemTitle>
        {description !== undefined ? <ItemDescription>{description}</ItemDescription> : null}
      </ItemContent>
      <ListboxItemIndicator />
    </ListboxItem>
  );
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <Listbox
        testID="listbox-single"
        accessibilityLabel="排序方式"
        value={single()}
        onValueChange={(next) => single.set(typeof next === "string" ? next : null)}
      >
        {row("single", "recent", "最近使用", "按最后活动时间排序")}
        {row("single", "unread", "未读", "只看还没有读的会话")}
        {row("single", "archive", "已归档", "归档的会话")}
      </Listbox>
      {readout("single-readout", `single=${single() ?? "null"}`)}

      <Listbox
        testID="listbox-uncontrolled"
        accessibilityLabel="默认排序"
        defaultValue="recent"
        onValueChange={() => uncontrolledChanges.update((count) => count + 1)}
      >
        {row("uncontrolled", "recent", "最近使用")}
        {row("uncontrolled", "unread", "未读")}
      </Listbox>
      {readout("uncontrolled-readout", `uncontrolledChanges=${uncontrolledChanges()}`)}

      <Listbox
        testID="listbox-multi"
        accessibilityLabel="多选标签"
        multiple
        value={multi()}
        onValueChange={(next) => multi.set(Array.isArray(next) ? next : [])}
      >
        {row("multi", "recent", "最近使用")}
        {row("multi", "unread", "未读")}
        {row("multi", "archive", "已归档")}
      </Listbox>
      {readout("multi-readout", `multi=${[...multi()].sort().join("+") || "none"}`)}

      <Listbox
        testID="listbox-deselectable"
        accessibilityLabel="可清除"
        deselectable
        value={deselectable()}
        onValueChange={(next) => deselectable.set(typeof next === "string" ? next : null)}
      >
        {row("deselectable", "recent", "最近使用")}
        {row("deselectable", "unread", "未读")}
      </Listbox>
      {readout("deselectable-readout", `deselectable=${deselectable() ?? "null"}`)}

      <Listbox
        testID="listbox-readonly"
        accessibilityLabel="只读列表"
        readOnly
        value={readOnlyValue()}
        onValueChange={() => readOnlyChanges.update((count) => count + 1)}
      >
        {row("readonly", "recent", "最近使用")}
        {row("readonly", "unread", "未读")}
      </Listbox>
      {readout(
        "readonly-readout",
        `readonly=${readOnlyValue() ?? "null"} readonlyChanges=${readOnlyChanges()}`,
      )}

      <Listbox
        testID="listbox-disabled"
        accessibilityLabel="禁用列表"
        disabled
        defaultValue="recent"
      >
        {row("disabled", "recent", "最近使用")}
        {row("disabled", "unread", "未读")}
      </Listbox>
    </View>
  );
}

mount(Harness);
