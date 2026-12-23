// TUI harness · P1 Batch 3 (#433; retained migration #528) — the sg Listbox
// kit export, driving readouts the TUI gate asserts on. Not a product screen:
// it exists so the listbox has stable testIDs and live values to read back.
// `@sg-v2.2.0 Listbox` takes a data `items: ListboxItem[]` array and owns its
// keyboard (clamped arrows, Home/End, Enter/Space) and groups (`item.group`).
import { mount, signal, Text, View } from "nsh";
import { Listbox, type ListboxItem } from "../index";

const single = signal<string | string[] | null>("recent");
const multi = signal<string | string[] | null>(["logs"]);
const dynamic = signal(["alpha", "bravo", "charlie"]);
const dynamicValue = signal<string | string[] | null>(["alpha"]);
const disabledValue = signal<string | string[] | null>("recent");

const singleItems: ListboxItem[] = [
  { id: "recent", label: "最近使用", description: "按最后活动时间排序", group: "排序" },
  { id: "unread", label: "未读", description: "只看还没有读的会话", group: "排序" },
  { id: "archive", label: "已归档", description: "归档的会话", group: "筛选" },
  { id: "blocked", label: "受限", description: "不可选择", group: "筛选", disabled: true },
];

const multiItems: ListboxItem[] = [
  { id: "logs", label: "日志" },
  { id: "traces", label: "追踪" },
  { id: "metrics", label: "指标", disabled: true },
  { id: "alerts", label: "告警" },
];

const dynamicLabels: Record<string, string> = {
  alpha: "Alpha",
  bravo: "Bravo",
  charlie: "Charlie",
  delta: "Delta",
};

const singleText = (value: string | string[] | null): string => (Array.isArray(value) ? value.join("+") : value ?? "null");
const multiText = (value: string | string[] | null): string => (Array.isArray(value) ? [...value].sort().join("+") || "none" : value ?? "null");

function readout(testID: string, value: string) {
  return <Text testID={testID} style={{ fontSize: 12 }}>{value}</Text>;
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <Listbox
        testID="listbox-single"
        accessibilityLabel="排序方式"
        items={singleItems}
        value={single()}
        onChange={(next) => single.set(next)}
      />
      {readout("single-readout", `single=${singleText(single())}`)}

      <Listbox
        testID="listbox-multi"
        accessibilityLabel="多选标签"
        multiple
        items={multiItems}
        value={multi()}
        onChange={(next) => multi.set(next)}
      />
      {readout("multi-readout", `multi=${multiText(multi())}`)}

      <Listbox
        testID="listbox-disabled"
        accessibilityLabel="禁用列表"
        disabled
        items={singleItems.slice(0, 2)}
        value={disabledValue()}
        onChange={(next) => disabledValue.set(next)}
      />
      {readout("disabled-readout", `disabled=${singleText(disabledValue())}`)}

      <Listbox
        testID="listbox-empty"
        accessibilityLabel="空列表"
        items={[]}
        value={null}
        onChange={() => {}}
        empty={readout("listbox-empty-text", "没有可选项")}
      />

      <Listbox
        testID="listbox-dynamic"
        accessibilityLabel="动态列表"
        multiple
        items={dynamic().map((id) => ({ id, label: dynamicLabels[id] }))}
        value={dynamicValue()}
        onChange={(next) => dynamicValue.set(next)}
      />
      {readout("dynamic-readout", `dynamic=${multiText(dynamicValue())}`)}
      {readout("dynamic-items", `items=${dynamic().join("+")}`)}
    </View>
  );
}

mount(Harness);
