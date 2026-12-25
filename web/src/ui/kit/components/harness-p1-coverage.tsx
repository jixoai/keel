// TUI harness · P1 coverage (#433) — the NumberInput, PasswordInput and Status
// kit exports, each driving a readout the TUI gate asserts on. Not a product
// screen: it exists so the extracted controls have stable testIDs and live
// values to read back. NumberInput is the S3 B2 sg re-export: it is addressed
// by its required `label` (accessible name) and has one framed layout.
import { mount, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import { NumberInput, PasswordInput, Status } from "../index";

const number = signal<number | null>(2);
const splitNumber = signal<number | null>(5);
const password = signal("");

function readout(testID: string, value: string) {
  return <Text testID={testID} style={{ fontSize: typeScale.sm }}>{value}</Text>;
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <NumberInput
        value={number()}
        onChange={(value) => number.set(value)}
        min={0}
        max={4}
        step={1}
        label="数量"
      />
      {readout("number-readout", `number=${number()}`)}
      <NumberInput
        value={splitNumber()}
        onChange={(value) => splitNumber.set(value)}
        min={0}
        max={10}
        label="拆分数量"
        width={64}
      />
      {readout("number-split-readout", `split=${splitNumber()}`)}
      <NumberInput value={1} onChange={() => {}} disabled label="禁用数量" />

      <PasswordInput
        testID="password"
        value={password()}
        onChange={(value) => password.set(value)}
        placeholder="密码"
        accessibilityLabel="密码"
        labels={{ reveal: "显示密码", hide: "隐藏密码" }}
      />
      {readout("password-readout", `password=${password()}`)}

      <PasswordInput
        testID="password-disabled"
        value="secret"
        onChange={() => {}}
        disabled
        accessibilityLabel="禁用密码"
      />
      <PasswordInput
        testID="password-invalid"
        value="bad"
        onChange={() => {}}
        invalid
        error="密码太短"
        accessibilityLabel="无效密码"
      />

      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        <Status testID="status-ok" label="在线" tone="ok" detail="刚刚检查" />
        <Status testID="status-busy" label="同步中" tone="busy" />
        <Status testID="status-warn" label="降级" tone="warn" />
        <Status testID="status-bad" label="失败" tone="bad" />
        <Status testID="status-muted" label="空闲" tone="muted" />
        <Status testID="status-empty" label="" />
      </View>
    </View>
  );
}

mount(Harness);
