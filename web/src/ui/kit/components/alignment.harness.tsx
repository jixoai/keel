// TUI harness · field alignment — the controls a credential row combines:
// the mode Segmented and the frozen Keel Combobox with its `kind` ToggleGroup
// in the prefix slot (the composition settings-credential.tsx uses after the
// B2 Select migration — sg Select has no ghost mode).
// Not a product screen: it gives the alignment test stable testIDs and a
// realistic width so the geometry assertion is meaningful.
//
// The touch variant is the phone row: the 44px Combobox shell the call site
// passes through `fieldHeightProp()`.
import { mount, signal, Text, View } from "nsh";
import { Combobox, Field, Segmented, ToggleGroup } from "../index";

const mode = signal<"service-key" | "reference">("reference");
const reference = signal<string[]>([]);
const kind = signal<"env" | "secret">("secret");
const query = signal("");

const items = [
  { value: "secret:provider_magpie", title: "provider_magpie" },
  { value: "env:A6API_KEY", title: "A6API_KEY" },
];
const kinds = [
  { value: "env", label: "env" },
  { value: "secret", label: "secret" },
];

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 16 }}>
      <Field label="凭据" hint="模式、复合引用控件与输入在同一字段高度上">
        <View style={{ flexDirection: "column", gap: 8 }}>
          <Segmented
            testID="align-segmented"
            accessibilityLabel="凭据模式"
            style={{ alignSelf: "stretch" }}
            items={[
              { id: "service-key", label: "服务密钥", testID: "align-segmented-service-key" },
              { id: "reference", label: "凭据引用", testID: "align-segmented-reference" },
            ]}
            value={mode()}
            onChange={(next) => mode.set(next as "service-key" | "reference")}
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
              <ToggleGroup
                testID="align-kind"
                accessibilityLabel="凭据类型"
                options={kinds}
                value={kind()}
                onChange={(value) => kind.set(value === "env" ? "env" : "secret")}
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
            <View style={{ height: "100%", justifyContent: "center" }}>
              <ToggleGroup
                testID="align-touch-kind"
                accessibilityLabel="凭据类型"
                options={kinds}
                value={kind()}
                onChange={(value) => kind.set(value === "env" ? "env" : "secret")}
              />
            </View>
          }
        />
      </Field>
      <Text testID="align-mode-readout">{`模式=${mode()}`}</Text>
      <Text testID="align-kind-readout">{`类型=${kind()}`}</Text>
    </View>
  );
}

mount(Harness);
