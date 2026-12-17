// TUI harness · P1 coverage (#433) — the NumberInput, PasswordInput and Status
// kit exports, each driving a readout the TUI gate asserts on. Not a product
// screen: it exists so the extracted controls have stable testIDs and live
// values to read back.
import { mount, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import { NumberInput, PasswordInput, Status } from "../index";

const number = signal<number | null>(2);
const splitNumber = signal<number | null>(5);
const password = signal("");
const visible = signal(false);
const visibleChanges = signal(0);

function readout(testID: string, value: string) {
  return <Text testID={testID} style={{ fontSize: typeScale.sm }}>{value}</Text>;
}

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <NumberInput
        testID="number-pair"
        value={number()}
        onValueChange={(value) => number.set(value)}
        min={0}
        max={4}
        step={1}
        placeholder="数量"
        accessibilityLabel="数量"
      />
      {readout("number-readout", `number=${number()}`)}
      <NumberInput
        testID="number-split"
        steps="split"
        defaultValue={5}
        onValueChange={(value) => splitNumber.set(value)}
        min={0}
        max={10}
        accessibilityLabel="拆分数量"
      />
      {readout("number-split-readout", `split=${splitNumber()}`)}
      <NumberInput testID="number-disabled" defaultValue={1} disabled accessibilityLabel="禁用数量" />
      <NumberInput testID="number-invalid" defaultValue={9} invalid accessibilityLabel="无效数量" />

      <PasswordInput
        testID="password"
        inputTestID="password-field"
        toggleTestID="password-toggle"
        value={password()}
        onValueChange={(value) => password.set(value)}
        placeholder="密码"
        accessibilityLabel="密码"
      />
      {readout("password-readout", `password=${password()}`)}

      <PasswordInput
        testID="password-visible"
        inputTestID="password-visible-field"
        toggleTestID="password-visible-toggle"
        defaultValue="revealed"
        visible={visible()}
        onVisibleChange={(next) => {
          visible.set(next);
          visibleChanges.update((count) => count + 1);
        }}
        accessibilityLabel="可见密码"
      />
      {readout("password-visible-readout", `visible=${visible()} changes=${visibleChanges()}`)}

      <PasswordInput
        testID="password-disabled"
        inputTestID="password-disabled-field"
        toggleTestID="password-disabled-toggle"
        defaultValue="secret"
        disabled
        accessibilityLabel="禁用密码"
      />
      <PasswordInput
        testID="password-invalid"
        inputTestID="password-invalid-field"
        toggleTestID="password-invalid-toggle"
        defaultValue="bad"
        invalid
        accessibilityLabel="无效密码"
      />

      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        <Status testID="status-success" label="在线" tone="success" />
        <Status testID="status-primary" label="同步中" tone="primary" />
        <Status testID="status-warning" label="降级" tone="warning" />
        <Status testID="status-destructive" label="失败" tone="destructive" />
        <Status testID="status-info" label="说明" tone="info" />
        <Status testID="status-neutral" label="空闲" tone="neutral" />
        <Status testID="status-empty" label="" />
      </View>
    </View>
  );
}

mount(Harness);
