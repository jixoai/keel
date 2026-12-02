// TUI harness · C2 input group — the InputGroup frame/addons beside the kit
// Combobox's prefix/suffix slots, each driving a readout the TUI gate asserts
// on. Not a product screen: it exists so the shared composite control has
// stable testIDs and live values to read back.
import { mount, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import {
  Combobox,
  Field,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  InputGroupText,
  InputGroupTextarea,
} from "../index";

const query = signal("");
const action = signal("");
const actionPresses = signal(0);
const note = signal("");
const picked = signal<string[]>([]);
const pickedCustom = signal<string[]>([]);

const models = [
  { value: "flash", title: "deepseek-flash" },
  { value: "pro", title: "deepseek-pro" },
];

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 10, padding: 8 }}>
      <Field label="搜索" hint="按下文字或图标也会聚焦输入">
        <InputGroup testID="group-search" accessibilityLabel="搜索输入组" size="field">
          <InputGroupAddon align="inline-start" testID="group-search-addon">
            <InputGroupText testID="group-search-text">搜</InputGroupText>
          </InputGroupAddon>
          <InputGroupInput
            testID="group-search-input"
            placeholder="搜索插件"
            value={query()}
            onChange={(value) => query.set(value)}
          />
          <InputGroupAddon align="inline-end">
            <InputGroupText>个</InputGroupText>
          </InputGroupAddon>
        </InputGroup>
      </Field>
      <Text testID="readout-query" style={{ fontSize: typeScale.sm }}>{`查询=${query() || "空"}`}</Text>

      <Field label="带操作的字段">
        <InputGroup testID="group-action" size="field">
          <InputGroupInput
            testID="group-action-input"
            placeholder="输入内容"
            value={action()}
            onChange={(value) => action.set(value)}
          />
          <InputGroupAddon align="inline-end" testID="group-action-addon">
            <InputGroupButton
              testID="group-action-button"
              size="xs"
              label="清除"
              onPress={() => actionPresses.update((n) => n + 1)}
            />
          </InputGroupAddon>
        </InputGroup>
      </Field>
      <Text testID="readout-action" style={{ fontSize: typeScale.sm }}>
        {`操作=${action() || "空"} 按钮=${actionPresses()}`}
      </Text>

      <Field label="备注">
        <InputGroup testID="group-note" size="field">
          <InputGroupTextarea
            testID="group-note-input"
            rows={2}
            placeholder="补充备注"
            value={note()}
            onChange={(value) => note.set(value)}
          />
          <InputGroupAddon align="block-end" testID="group-note-addon">
            <InputGroupText>最多 200 字</InputGroupText>
          </InputGroupAddon>
        </InputGroup>
      </Field>
      <Text testID="readout-note" style={{ fontSize: typeScale.sm }}>{`备注=${note() || "空"}`}</Text>

      <Field label="无效字段" error="不能为空">
        <InputGroup testID="group-invalid" accessibilityLabel="无效字段组" invalid size="field">
          <InputGroupInput testID="group-invalid-input" placeholder="必填内容" />
        </InputGroup>
      </Field>

      <Field label="禁用字段">
        <InputGroup testID="group-disabled" size="field" disabled>
          <InputGroupInput testID="group-disabled-input" placeholder="不可用" />
          <InputGroupAddon align="inline-end">
            <InputGroupButton testID="group-disabled-button" size="xs" label="操作" onPress={() => {}} />
          </InputGroupAddon>
        </InputGroup>
      </Field>

      <Field label="默认前缀">
        <Combobox
          testID="combo-default"
          accessibilityLabel="默认前缀搜索"
          items={models}
          value={picked()}
          onChange={(values) => picked.set(values)}
          placeholder="搜索模型"
        />
      </Field>
      <Text testID="readout-combo" style={{ fontSize: typeScale.sm }}>
        {`默认=${picked().join("/") || "无"}`}
      </Text>

      <Field label="自定义前缀">
        <Combobox
          testID="combo-prefix"
          accessibilityLabel="自定义前缀搜索"
          items={models}
          value={pickedCustom()}
          onChange={(values) => pickedCustom.set(values)}
          placeholder="筛选模型"
          prefix={<View testID="combo-prefix-slot"><Text>型号</Text></View>}
          suffix={<View testID="combo-suffix-slot"><Text>单位</Text></View>}
        />
      </Field>
      <Text testID="readout-combo-prefix" style={{ fontSize: typeScale.sm }}>
        {`自定义=${pickedCustom().join("/") || "无"}`}
      </Text>
    </View>
  );
}

mount(Harness);
