// TUI harness · S3 B2 form adapters — mounts the 8 migrated adapters plus the
// frozen Combobox (waiting on jixoai/nsh-solid-glass#115) through the kit's
// public barrel, so `b2-forms.test.tsx` pins the state matrix through the same
// surface product screens import.
import { mount, Scroll, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import {
  Checkbox,
  Combobox,
  Field,
  FieldGroup,
  Input,
  NumberInput,
  RadioGroup,
  Select,
  Switch,
  Textarea,
} from "../index";

const typed = signal("");
const note = signal("");
const checked = signal(false);
const switched = signal(false);
const standalone = signal(false);
const effort = signal("high");
const model = signal<string | null>(null);
const number = signal<number | null>(2);
const picks = signal<string[]>([]);

const models = [
  { value: "a", title: "模型甲" },
  { value: "b", title: "模型乙" },
  { value: "pro", title: "deepseek-pro" },
];

function Harness() {
  return (
    <Scroll testID="b2-scroll" style={{ flex: 1 }} contentStyle={{ gap: 8, padding: 8 }}>
      <Text testID="b2-readouts" style={{ fontSize: typeScale.sm }}>
        {`输入=${typed() || "空"} 多行=${note() || "空"} 勾选=${checked() ? "开" : "关"} 开关=${switched() ? "开" : "关"} 独立=${standalone() ? "开" : "关"} 档位=${effort()} 选择=${model() ?? "无"} 数量=${number() ?? "空"} 多选=${picks().join("/") || "无"}`}
      </Text>
      <Field label="会话标题" hint="用于列表显示" required testID="b2-field">
        <Input
          testID="b2-input"
          placeholder="输入标题"
          value={typed()}
          onChange={(value) => typed.set(value)}
          accessibilityLabel="会话标题"
        />
      </Field>
      <Field label="备注" error="备注过长" testID="b2-field-error">
        <Input testID="b2-input-invalid" placeholder="备注" invalid accessibilityLabel="备注" />
      </Field>
      <Field label="不可用的字段" disabled testID="b2-field-disabled">
        <Input testID="b2-input-disabled" placeholder="不可用" disabled accessibilityLabel="不可用" />
      </Field>
      <Input testID="b2-input-readonly" value="已锁定" readonly accessibilityLabel="只读字段" />
      <FieldGroup testID="b2-group">
        <Field label="描述">
          <Textarea
            testID="b2-textarea"
            rows={2}
            placeholder="补充描述"
            value={note()}
            onChange={(value) => note.set(value)}
            accessibilityLabel="描述"
          />
        </Field>
        <Textarea testID="b2-textarea-disabled" rows={2} placeholder="不可用" disabled accessibilityLabel="禁用描述" />
        {/* No `rows`: sg's 4-row default (the 3→4 accepted delta at speech). */}
        <Textarea testID="b2-textarea-default" placeholder="默认多行" value="" onChange={() => {}} accessibilityLabel="默认多行" />
      </FieldGroup>

      <Checkbox testID="b2-check" label="记住选择" checked={checked()} onChange={(next) => checked.set(next)} />
      <Checkbox testID="b2-check-disabled" label="不可勾选" disabled />
      <Checkbox testID="b2-check-mixed" label="部分选中" indeterminate onChange={() => {}} />
      {/* Labeled first row: `first` suppresses the 1pt divider (40 vs 41 high). */}
      <Switch testID="b2-switch-first" label="首行开关" checked={switched()} onChange={(next) => switched.set(next)} first />
      <Switch testID="b2-switch" label="自动重试" checked={switched()} onChange={(next) => switched.set(next)} />
      <Switch testID="b2-switch-disabled" label="禁用开关" disabled />
      {/* Label-less standalone probe: no visible label; `first` suppresses the row divider. */}
      <Switch testID="b2-switch-standalone" checked={standalone()} onChange={(next) => standalone.set(next)} first />

      <RadioGroup
        testID="b2-radio"
        accessibilityLabel="思考档"
        options={[
          { value: "high", label: "高" },
          { value: "one", label: "中" },
          { value: "low", label: "低" },
          { value: "off", label: "禁用项", disabled: true },
        ]}
        value={effort()}
        onChange={(value) => effort.set(value)}
      />

      <Field label="模型">
        <Select
          testID="b2-select"
          accessibilityLabel="选择模型"
          items={models}
          value={model()}
          onChange={(value) => model.set(value)}
          placeholder="请选择模型"
        />
      </Field>
      <Select
        testID="b2-select-disabled"
        accessibilityLabel="禁用选择"
        items={models}
        value={null}
        disabled
        placeholder="不可选"
      />
      {/* Invalid-only with no error string: the adapter's edge-only space sentinel
          (sg renders no error row; no English text). */}
      <Select
        testID="b2-select-invalid"
        accessibilityLabel="无效选择"
        items={models}
        value={null}
        invalid
        placeholder="请选择协议"
      />

      <Field label="数量">
        <NumberInput value={number()} onChange={(value) => number.set(value)} label="数量" min={0} max={4} step={1} />
      </Field>
      <NumberInput value={1} onChange={() => {}} disabled label="禁用数量" />

      <Field label="多选模型">
        <Combobox
          testID="b2-combobox"
          inputTestID="b2-combobox-input"
          accessibilityLabel="多选模型"
          items={models}
          multiple
          value={picks()}
          onChange={(values) => picks.set(values)}
          placeholder="搜索模型"
        />
      </Field>

    </Scroll>
  );
}

mount(Harness);
