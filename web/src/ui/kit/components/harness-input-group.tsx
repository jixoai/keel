// TUI harness · C2 input group (#433; retained migration #528) — the
// sg-v2.2.0 `InputGroup` family beside the kit Combobox's prefix/suffix slots,
// each driving a readout the TUI gate asserts on. Not a product screen: it
// exists so the composite control has stable testIDs and live values to read.
// `@sg-v2.2.0 InputGroup` has two orientations: `stacked` (composer frame,
// default) and `inline` (36pt one-row form frame); the input is controlled.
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
const submitted = signal(0);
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
      <Field label="搜索" hint="内联单行框：前缀、控件与后缀同排">
        <InputGroup orientation="inline" testID="group-search">
          <InputGroupAddon align="inline-start">
            <InputGroupText>搜</InputGroupText>
          </InputGroupAddon>
          <InputGroupInput
            testID="group-search-input"
            placeholder="搜索插件"
            accessibilityLabel="搜索输入组"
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
        <InputGroup orientation="inline" testID="group-action">
          <InputGroupInput
            testID="group-action-input"
            placeholder="输入内容"
            accessibilityLabel="带操作的输入"
            value={action()}
            onChange={(value) => action.set(value)}
            onSubmit={() => submitted.update((count) => count + 1)}
          />
          <InputGroupAddon align="inline-end">
            <InputGroupButton
              testID="group-action-button"
              icon="search"
              label="检查"
              onPress={() => actionPresses.update((n) => n + 1)}
            />
          </InputGroupAddon>
        </InputGroup>
      </Field>
      <Text testID="readout-action" style={{ fontSize: typeScale.sm }}>
        {`操作=${action() || "空"} 按钮=${actionPresses()} 提交=${submitted()}`}
      </Text>

      <Field label="备注">
        <InputGroup testID="group-note">
          <InputGroupTextarea
            testID="group-note-input"
            placeholder="补充备注"
            accessibilityLabel="补充备注"
            value={note()}
            onChange={(value) => note.set(value)}
          />
          <InputGroupAddon align="block-end">
            <InputGroupText>最多 200 字</InputGroupText>
          </InputGroupAddon>
        </InputGroup>
      </Field>
      <Text testID="readout-note" style={{ fontSize: typeScale.sm }}>{`备注=${note() || "空"}`}</Text>

      <Field label="禁用字段">
        <InputGroup orientation="inline" testID="group-disabled" disabled>
          <InputGroupInput testID="group-disabled-input" placeholder="不可用" accessibilityLabel="不可用" value="" onChange={() => {}} disabled />
          <InputGroupAddon align="inline-end">
            <InputGroupButton testID="group-disabled-button" icon="search" label="操作" disabled onPress={() => {}} />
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
