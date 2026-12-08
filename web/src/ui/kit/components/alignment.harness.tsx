// TUI harness · field alignment — the three controls a form row combines:
// the mode Segmented, the Combobox's single shell, and its ghost prefix Select.
// Not a product screen: it gives the alignment test stable testIDs and a
// realistic width so the geometry assertion is meaningful.
//
// The touch variant is the phone row: the same composition with the 44px
// height the call site passes through `fieldHeightProp()`/`touchStyle()`.
import { mount, signal, Text, View } from "nsh";
import { Combobox, Field, Segmented, Select } from "../index";

const mode = signal<"service-key" | "reference">("reference");
const reference = signal<string[]>([]);
const kind = signal<string | null>("secret");
const query = signal("");

const items = [
  { value: "secret:provider_magpie", title: "provider_magpie" },
  { value: "env:A6API_KEY", title: "A6API_KEY" },
];
const kinds = [
  { value: "env", title: "env" },
  { value: "secret", title: "secret" },
];

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 16 }}>
      <Field label="凭据" hint="模式、复合引用控件与输入在同一字段高度上">
        <View style={{ flexDirection: "column", gap: 8 }}>
          <Segmented<"service-key" | "reference">
            testID="align-segmented"
            accessibilityLabel="凭据模式"
            size="field"
            fullWidth
            items={[
              { id: "service-key", label: "服务密钥", accessibilityLabel: "服务密钥，2 条" },
              { id: "reference", label: "凭据引用" },
            ]}
            value={mode()}
            onSelect={(next) => mode.set(next)}
          />
          <Combobox
            testID="align-combobox"
            inputTestID="align-combobox-input"
            accessibilityLabel="凭据引用"
            size="field"
            items={items}
            value={reference()}
            query={query()}
            onQueryChange={(next) => query.set(next)}
            onChange={(values) => reference.set(values)}
            placeholder="选择或输入名称"
            prefix={
              <Select
                testID="align-kind"
                accessibilityLabel="凭据类型"
                items={kinds}
                value={kind()}
                size="field"
                variant="ghost"
                onChange={(value) => kind.set(value)}
              />
            }
          />
        </View>
      </Field>
      <Field label="凭据（触屏）" hint="手机 44px 外壳，prefix 与输入仍同一中心">
        <Combobox
          testID="align-touch-combobox"
          inputTestID="align-touch-combobox-input"
          accessibilityLabel="凭据引用（触屏）"
          size="field"
          height={44}
          items={items}
          value={reference()}
          query={query()}
          onQueryChange={(next) => query.set(next)}
          onChange={(values) => reference.set(values)}
          placeholder="选择或输入名称"
          prefix={
            <Select
              testID="align-touch-kind"
              accessibilityLabel="凭据类型"
              items={kinds}
              value={kind()}
              size="field"
              variant="ghost"
              onChange={(value) => kind.set(value)}
            />
          }
        />
      </Field>
      <Text testID="align-mode-readout">{`模式=${mode()}`}</Text>
    </View>
  );
}

mount(Harness);
