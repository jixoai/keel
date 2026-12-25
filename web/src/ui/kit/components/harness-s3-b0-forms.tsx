// TUI harness · S3 B0.4 shared form contract fixture — mounts the pinned Solid
// Glass form primitives directly (no Keel wrapper yet), so B2 has one fixture
// that already reads back every field's value/state through sg's own API.
//
// It carries NO paint: no glass* helpers, no raw style tables, no palette.
// The only View styles are layout (gap/flex); everything visual is sg's.
// B2 can extend this harness for the migrated adapters or delete it once the
// real form harnesses cover sg's API; until then it is the shared contract
// proof for the matrix in `s3-b0-form-contract.ts`.
import { mount, signal, Text, View } from "nsh";
import {
  Checkbox as GlassCheckbox,
  Combobox as GlassCombobox,
  FormField as GlassFormField,
  Input as GlassInput,
  Label as GlassLabel,
  NumberInput as GlassNumberInput,
  Radio as GlassRadio,
  RadioGroup as GlassRadioGroup,
  Select as GlassSelect,
  Switch as GlassSwitch,
  Textarea as GlassTextarea,
} from "../../solid-glass";

const title = signal("");
const note = signal("");
const choice = signal<string | null>("a");
const refs = signal<string[]>(["a"]);
const checked = signal(false);
const switched = signal(false);
const effort = signal("one");
const count = signal<number | null>(2);

mount(() => (
  <View style={{ flex: 1, flexDirection: "column", gap: 10, padding: 8 }}>
    <View testID="b0f-field">
      <GlassFormField label="会话标题" required hint="用于列表显示" testID="b0f-field-box">
        <GlassInput
          testID="b0f-title"
          accessibilityLabel="会话标题"
          placeholder="输入标题"
          value={title()}
          onChange={(value) => title.set(value)}
        />
      </GlassFormField>
    </View>
    <View testID="b0f-field-error">
      <GlassFormField label="备注" error="备注过长" testID="b0f-field-error-box">
        <GlassInput
          testID="b0f-note-err"
          accessibilityLabel="备注"
          placeholder="备注"
          value={note()}
          invalid
          onChange={(value) => note.set(value)}
        />
      </GlassFormField>
    </View>
    <GlassTextarea
      testID="b0f-desc"
      accessibilityLabel="描述"
      rows={2}
      placeholder="补充描述"
      value={note()}
      onChange={(value) => note.set(value)}
    />
    <View testID="b0f-select-wrap">
      <GlassSelect
        testID="b0f-select"
        accessibilityLabel="选择模型"
        placeholder="请选择模型"
        items={[
          { value: "a", title: "模型甲" },
          { value: "b", title: "模型乙" },
        ]}
        value={choice()}
        onChange={(value) => choice.set(value)}
      />
    </View>
    <View testID="b0f-combobox-wrap">
      <GlassCombobox
        testID="b0f-combobox"
        inputTestID="b0f-combobox-input"
        accessibilityLabel="多选模型"
        multiple
        items={[
          { value: "a", title: "模型甲" },
          { value: "b", title: "模型乙" },
        ]}
        value={refs()}
        onChange={(value) => refs.set(value)}
        placeholder="搜索模型"
      />
    </View>
    <View testID="b0f-choice-row">
      <GlassCheckbox
        label="记住选择"
        checked={checked()}
        onChange={(next) => checked.set(next)}
      />
      <GlassSwitch
        label="自动重试"
        checked={switched()}
        onChange={(next) => switched.set(next)}
      />
    </View>
    <GlassRadioGroup accessibilityLabel="思考档" axis="horizontal">
      <GlassRadio label="高" checked={effort() === "high"} onChange={() => effort.set("high")} />
      <GlassRadio label="中" checked={effort() === "one"} onChange={() => effort.set("one")} />
      <GlassRadio label="低" checked={effort() === "two"} onChange={() => effort.set("two")} />
    </GlassRadioGroup>
    <View testID="b0f-number-wrap">
      <GlassNumberInput label="数量" value={count()} onChange={(value) => count.set(value)} min={0} max={9} />
    </View>
    <View testID="b0f-label-wrap">
      <GlassLabel text="只读标签" required />
    </View>
    <GlassInput testID="b0f-disabled" accessibilityLabel="不可用" placeholder="不可用" disabled />
    <Text testID="b0f-readout">
      {`标题=${title() || "空"} 描述=${note() || "空"} 选择=${choice() ?? "无"} 多选=${refs().join("/") || "无"} 勾选=${checked() ? "开" : "关"} 开关=${switched() ? "开" : "关"} 档位=${effort()} 数量=${count() ?? "空"}`}
    </Text>
  </View>
));
